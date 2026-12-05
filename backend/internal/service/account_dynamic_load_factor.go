package service

import (
	"log/slog"
	"math"
	"sync"
	"time"
)

// Dynamic load factor: scales an account's scheduling load factor by its score
// (see account_score.go), which combines live health (TTFT and failure rate),
// 24h history and group-relative performance, so a degrading upstream receives
// fewer new sessions, and optionally sheds its sticky sessions, without manual
// edits. The live health below is the score's short-term component.
//
// Configuration lives in account.Extra (all optional except the switch):
//
//	dynamic_load_factor_enabled             bool    master switch (default false)
//	dynamic_load_factor_ttft_good_ms        number  TTFT at or below this is fully healthy (default 4000)
//	dynamic_load_factor_ttft_bad_ms         number  TTFT at or above this is fully unhealthy (default 15000)
//	dynamic_load_factor_error_rate_bad      number  failure rate (0-1) treated as fully unhealthy (default 0.3)
//	dynamic_load_factor_min_ratio           number  floor of the load factor multiplier (default 0.2)
//	dynamic_load_factor_sticky_escape_health number score/100 at or below which sticky sessions move away; 0 disables (default 0.3)
const (
	AccountExtraDynamicLoadFactorEnabled      = "dynamic_load_factor_enabled"
	AccountExtraDynamicLoadFactorTTFTGoodMs   = "dynamic_load_factor_ttft_good_ms"
	AccountExtraDynamicLoadFactorTTFTBadMs    = "dynamic_load_factor_ttft_bad_ms"
	AccountExtraDynamicLoadFactorErrorRateBad = "dynamic_load_factor_error_rate_bad"
	AccountExtraDynamicLoadFactorMinRatio     = "dynamic_load_factor_min_ratio"
	AccountExtraDynamicLoadFactorStickyEscape = "dynamic_load_factor_sticky_escape_health"

	defaultDynamicLoadTTFTGoodMs   = 4000.0
	defaultDynamicLoadTTFTBadMs    = 15000.0
	defaultDynamicLoadErrorRateBad = 0.3
	defaultDynamicLoadMinRatio     = 0.2
	defaultDynamicLoadStickyEscape = 0.3

	// dynamicLoadEWMAAlpha weights each new request result (~20-request smoothing).
	dynamicLoadEWMAAlpha = 0.05
	// dynamicLoadMinSamples avoids reacting to a brief burst of slow/failed requests.
	dynamicLoadMinSamples = 10
	// dynamicLoadRecoveryTau is the time constant over which a quiet account's
	// penalty decays back toward healthy, slow enough to prevent crash/rebound flapping.
	dynamicLoadRecoveryTau = 30 * time.Minute
	// dynamicLoadStickyEscapeCooldown paces sticky-session evictions per degraded
	// account so sessions migrate gradually instead of stampeding onto one peer.
	dynamicLoadStickyEscapeCooldown = 30 * time.Second
)

// DynamicLoadFactorConfig is the parsed per-account configuration.
type DynamicLoadFactorConfig struct {
	Enabled            bool
	TTFTGoodMs         float64
	TTFTBadMs          float64
	ErrorRateBad       float64
	MinRatio           float64
	StickyEscapeHealth float64
}

// DynamicLoadFactorConfig reads the account's dynamic load factor settings,
// filling defaults and clamping invalid values.
func (a *Account) DynamicLoadFactorConfig() DynamicLoadFactorConfig {
	cfg := DynamicLoadFactorConfig{
		TTFTGoodMs:         defaultDynamicLoadTTFTGoodMs,
		TTFTBadMs:          defaultDynamicLoadTTFTBadMs,
		ErrorRateBad:       defaultDynamicLoadErrorRateBad,
		MinRatio:           defaultDynamicLoadMinRatio,
		StickyEscapeHealth: defaultDynamicLoadStickyEscape,
	}
	if a == nil || a.Extra == nil {
		return cfg
	}
	cfg.Enabled = a.getExtraBool(AccountExtraDynamicLoadFactorEnabled)
	readPositive := func(key string, target *float64) {
		if v := a.getExtraFloat64(key); v > 0 {
			*target = v
		}
	}
	readPositive(AccountExtraDynamicLoadFactorTTFTGoodMs, &cfg.TTFTGoodMs)
	readPositive(AccountExtraDynamicLoadFactorTTFTBadMs, &cfg.TTFTBadMs)
	readPositive(AccountExtraDynamicLoadFactorErrorRateBad, &cfg.ErrorRateBad)
	readPositive(AccountExtraDynamicLoadFactorMinRatio, &cfg.MinRatio)
	// Sticky escape accepts an explicit 0 to disable it.
	if raw, ok := a.Extra[AccountExtraDynamicLoadFactorStickyEscape]; ok {
		cfg.StickyEscapeHealth = clamp01(parseExtraFloat64(raw))
	}
	if cfg.TTFTBadMs <= cfg.TTFTGoodMs {
		cfg.TTFTBadMs = cfg.TTFTGoodMs * 2
	}
	cfg.ErrorRateBad = math.Min(cfg.ErrorRateBad, 1)
	cfg.MinRatio = math.Min(cfg.MinRatio, 1)
	return cfg
}

// SchedulingLoadFactor is the load factor used for load-aware scheduling: the
// configured EffectiveLoadFactor, scaled down by recent health when the account
// opts into the dynamic load factor, and gently derated for OpenAI OAuth
// accounts once 5h or 7d quota usage reaches 80% (never dropping to 0).
func (a *Account) SchedulingLoadFactor() int {
	base := a.EffectiveLoadFactor()
	if a == nil {
		return base
	}
	now := time.Now()
	quotaRatio := openAIQuotaDeratingRatio(a, now)
	cfg := a.DynamicLoadFactorConfig()
	if !cfg.Enabled {
		if quotaRatio >= 1.0 {
			return base
		}
		return max(1, int(math.Round(float64(base)*quotaRatio)))
	}
	state := accountLoadHealth.state(a.ID, cfg, now)
	score := computeAccountScore(cfg, state, loadAccountScoreComponents(a.ID, now))
	ratio := scoreLoadRatio(cfg, score.Score)
	if quotaRatio < 1.0 {
		ratio = math.Max(cfg.MinRatio, ratio*quotaRatio)
	}
	effective := max(1, int(math.Round(float64(base)*ratio)))
	accountLoadHealth.noteEffective(a.ID, base, effective, state, score.Score)
	return effective
}

// shouldEscapeStickyForDynamicLoad reports whether a sticky session bound to
// this account should be re-scheduled because the account is degraded.
// Evictions are paced per account to prevent a thundering herd onto a single peer.
func shouldEscapeStickyForDynamicLoad(account *Account) bool {
	if account == nil {
		return false
	}
	cfg := account.DynamicLoadFactorConfig()
	if !cfg.Enabled || cfg.StickyEscapeHealth <= 0 {
		return false
	}
	now := time.Now()
	state := accountLoadHealth.state(account.ID, cfg, now)
	if !state.Active {
		return false
	}
	score := computeAccountScore(cfg, state, loadAccountScoreComponents(account.ID, now))
	if score.Score > cfg.StickyEscapeHealth*100 {
		return false
	}
	if !accountLoadHealth.tryConsumeStickyEscape(account.ID, now) {
		return false
	}
	slog.Info("dynamic_load_factor_sticky_escape",
		"account_id", account.ID,
		"score", score.Score,
		"health", state.Health,
		"ttft_ms", state.TTFTMs,
		"error_rate", state.ErrorRate,
	)
	return true
}

// AccountDynamicLoadState is the live health view of one account.
type AccountDynamicLoadState struct {
	Enabled bool `json:"enabled"`
	// Active is false until enough samples were observed; health is then 1.
	Active          bool     `json:"active"`
	Samples         int64    `json:"samples"`
	TTFTMs          *float64 `json:"ttft_ms"`
	ErrorRate       float64  `json:"error_rate"`
	Health          float64  `json:"health"`
	BaseLoadFactor  int      `json:"base_load_factor"`
	EffectiveFactor int      `json:"effective_load_factor"`
	LastSampleAt    *int64   `json:"last_sample_at,omitempty"`
	// Score is the account score the effective factor is derived from.
	Score AccountScore `json:"score"`
}

// DynamicLoadState returns the account's current dynamic load factor state.
func (a *Account) DynamicLoadState() *AccountDynamicLoadState {
	if a == nil {
		return nil
	}
	cfg := a.DynamicLoadFactorConfig()
	now := time.Now()
	state := accountLoadHealth.state(a.ID, cfg, now)
	score := computeAccountScore(cfg, state, loadAccountScoreComponents(a.ID, now))
	base := a.EffectiveLoadFactor()
	out := &AccountDynamicLoadState{
		Enabled:         cfg.Enabled,
		Active:          state.Active,
		Samples:         state.Samples,
		ErrorRate:       state.ErrorRate,
		Health:          state.Health,
		BaseLoadFactor:  base,
		EffectiveFactor: base,
		Score:           score,
	}
	if state.HasTTFT {
		ttft := state.TTFTMs
		out.TTFTMs = &ttft
	}
	if !state.LastSampleAt.IsZero() {
		ts := state.LastSampleAt.Unix()
		out.LastSampleAt = &ts
	}
	quotaRatio := openAIQuotaDeratingRatio(a, now)
	if cfg.Enabled {
		ratio := scoreLoadRatio(cfg, score.Score)
		if quotaRatio < 1.0 {
			ratio = math.Max(cfg.MinRatio, ratio*quotaRatio)
		}
		out.EffectiveFactor = max(1, int(math.Round(float64(base)*ratio)))
	} else if quotaRatio < 1.0 {
		out.EffectiveFactor = max(1, int(math.Round(float64(base)*quotaRatio)))
	}
	return out
}

// accountLoadHealth is process-wide so every scheduler and the admin API see
// the same observations.
var accountLoadHealth = newAccountLoadHealthTracker()

type accountLoadHealthTracker struct {
	accounts sync.Map // int64 -> *accountLoadHealthStat
}

type accountLoadHealthStat struct {
	mu            sync.Mutex
	ttftMs        float64
	hasTTFT       bool
	errorRate     float64
	samples       int64
	updatedAt     time.Time
	lastEffective int
	lastEscapeAt  time.Time
}

type accountLoadHealthSnapshot struct {
	Active  bool
	Samples int64
	// EffectiveSamples is the sample count capped and decayed by idle time; it
	// is the confidence the score gives the live data.
	EffectiveSamples float64
	TTFTMs           float64
	HasTTFT          bool
	ErrorRate        float64
	Health           float64
	LastSampleAt     time.Time
}

func newAccountLoadHealthTracker() *accountLoadHealthTracker {
	return &accountLoadHealthTracker{}
}

func (t *accountLoadHealthTracker) get(accountID int64) *accountLoadHealthStat {
	if v, ok := t.accounts.Load(accountID); ok {
		return v.(*accountLoadHealthStat)
	}
	v, _ := t.accounts.LoadOrStore(accountID, &accountLoadHealthStat{})
	return v.(*accountLoadHealthStat)
}

// decayedLocked pulls the stored observations toward "healthy" in proportion to
// how long the account has been quiet. Caller holds st.mu.
func (st *accountLoadHealthStat) decayedLocked(now time.Time, ttftGoodMs float64) (ttft float64, errRate float64) {
	ttft, errRate = st.ttftMs, st.errorRate
	if st.updatedAt.IsZero() {
		return ttft, errRate
	}
	elapsed := now.Sub(st.updatedAt)
	if elapsed <= 0 {
		return ttft, errRate
	}
	decay := math.Exp(-float64(elapsed) / float64(dynamicLoadRecoveryTau))
	if st.hasTTFT && ttft > ttftGoodMs {
		ttft = ttftGoodMs + (ttft-ttftGoodMs)*decay
	}
	return ttft, errRate * decay
}

// reportAccountLoadHealth records one scheduling outcome of an account.
func reportAccountLoadHealth(account *Account, success bool, firstTokenMs *int) {
	if account == nil {
		return
	}
	accountLoadHealth.report(account.ID, account.DynamicLoadFactorConfig().TTFTGoodMs, success, firstTokenMs, time.Now())
}

// ReportAccountHealthFailure records a provider failure of an account for its
// score. Used by gateways that only know the account ID at failover time.
func ReportAccountHealthFailure(accountID int64) {
	accountLoadHealth.report(accountID, defaultDynamicLoadTTFTGoodMs, false, nil, time.Now())
}

// report records one request outcome. Failures carry no TTFT.
func (t *accountLoadHealthTracker) report(accountID int64, ttftGoodMs float64, success bool, firstTokenMs *int, now time.Time) {
	if t == nil || accountID <= 0 {
		return
	}
	st := t.get(accountID)
	st.mu.Lock()
	defer st.mu.Unlock()
	ttft, errRate := st.decayedLocked(now, ttftGoodMs)
	sample := 0.0
	if !success {
		sample = 1
	}
	errRate = dynamicLoadEWMAAlpha*sample + (1-dynamicLoadEWMAAlpha)*errRate
	if firstTokenMs != nil && *firstTokenMs > 0 {
		v := float64(*firstTokenMs)
		if st.hasTTFT {
			ttft = dynamicLoadEWMAAlpha*v + (1-dynamicLoadEWMAAlpha)*ttft
		} else {
			ttft = v
			st.hasTTFT = true
		}
	}
	st.ttftMs, st.errorRate = ttft, errRate
	st.samples++
	st.updatedAt = now
}

func (t *accountLoadHealthTracker) state(accountID int64, cfg DynamicLoadFactorConfig, now time.Time) accountLoadHealthSnapshot {
	out := accountLoadHealthSnapshot{Health: 1}
	if t == nil || accountID <= 0 {
		return out
	}
	v, ok := t.accounts.Load(accountID)
	if !ok {
		return out
	}
	st := v.(*accountLoadHealthStat)
	st.mu.Lock()
	defer st.mu.Unlock()
	ttft, errRate := st.decayedLocked(now, cfg.TTFTGoodMs)
	out.Samples = st.samples
	out.TTFTMs, out.HasTTFT = ttft, st.hasTTFT
	out.ErrorRate = errRate
	out.LastSampleAt = st.updatedAt
	out.EffectiveSamples = math.Min(float64(st.samples), accountScoreMaxSamples)
	if !st.updatedAt.IsZero() {
		if idle := now.Sub(st.updatedAt); idle > 0 {
			out.EffectiveSamples *= math.Exp(-float64(idle) / float64(dynamicLoadRecoveryTau))
		}
	}
	if st.samples < dynamicLoadMinSamples {
		return out
	}
	out.Active = true
	out.Health = computeDynamicLoadHealth(cfg, ttft, st.hasTTFT, errRate)
	return out
}

func computeDynamicLoadHealth(cfg DynamicLoadFactorConfig, ttftMs float64, hasTTFT bool, errorRate float64) float64 {
	errorScore := 1.0
	if cfg.ErrorRateBad > 0 {
		errorScore = 1 - clamp01(errorRate/cfg.ErrorRateBad)
	}
	if hasTTFT && cfg.TTFTBadMs > cfg.TTFTGoodMs {
		ttftScore := 1 - clamp01((ttftMs-cfg.TTFTGoodMs)/(cfg.TTFTBadMs-cfg.TTFTGoodMs))
		// Slow TTFT alone lowers health by at most 30%, while severe error rates
		// scale smoothly all the way to 0 without stale TTFT masking failures.
		return errorScore * (accountHealthWeightError + accountHealthWeightTTFT*ttftScore)
	}
	return errorScore
}

func (t *accountLoadHealthTracker) tryConsumeStickyEscape(accountID int64, now time.Time) bool {
	if t == nil || accountID <= 0 {
		return false
	}
	st := t.get(accountID)
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.lastEscapeAt.IsZero() && now.Sub(st.lastEscapeAt) < dynamicLoadStickyEscapeCooldown {
		return false
	}
	st.lastEscapeAt = now
	return true
}

// noteEffective logs when an account's effective load factor changes so the
// adjustment is visible in the system log.
func (t *accountLoadHealthTracker) noteEffective(accountID int64, base, effective int, state accountLoadHealthSnapshot, score float64) {
	if t == nil || accountID <= 0 {
		return
	}
	v, ok := t.accounts.Load(accountID)
	if !ok {
		return
	}
	st := v.(*accountLoadHealthStat)
	st.mu.Lock()
	prev := st.lastEffective
	st.lastEffective = effective
	st.mu.Unlock()
	if prev == effective || (prev == 0 && effective == base) {
		return
	}
	slog.Info("dynamic_load_factor_changed",
		"account_id", accountID,
		"base", base,
		"from", prev,
		"to", effective,
		"score", score,
		"health", state.Health,
		"ttft_ms", state.TTFTMs,
		"error_rate", state.ErrorRate,
	)
}

func resetAccountLoadHealthForTest() {
	accountLoadHealth = newAccountLoadHealthTracker()
	accountScoreComponents.Range(func(k, _ any) bool {
		accountScoreComponents.Delete(k)
		return true
	})
}
