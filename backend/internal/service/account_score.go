package service

import (
	"context"
	"log/slog"
	"math"
	"sort"
	"sync"
	"time"
)

// Account score: a 0-100 quality score that drives the dynamic load factor.
//
//	raw   = 100 * (0.35*short + 0.50*long + 0.15*relative)
//	score = (prior*k + raw*n) / (k + n)
//
// short    is the live EWMA health (weighted error rate and TTFT, slow-moving).
// long     is the 24h success rate and median TTFT from the usage/error logs.
// relative compares the account's live TTFT and failure rate with the median of
//
//	the other accounts in its groups.
//
// n        is the recent sample count, decaying while the account is idle, so new
//
//	and quiet accounts stay near the prior.
//
// A missing component (too little data) is left out and its weight is spread
// over the others; with no component at all raw equals the prior. Score scales
// smoothly with no hard cliff cap and never boosts load factor above 1.0x.
const (
	accountScorePrior        = 90.0
	accountScorePriorWeight  = 20.0
	accountScoreMaxSamples   = 200.0
	accountScoreWeightShort  = 0.35
	accountScoreWeightLong   = 0.50
	accountScoreWeightRel    = 0.15
	accountHealthWeightError = 0.70
	accountHealthWeightTTFT  = 0.30
	accountScoreMaxRatio     = 1.0
	accountScoreLongWindow   = 24 * time.Hour
	accountScoreLongMinCalls = 10
	// OAuth quota derating: smoothly reduce scheduling load factor once either
	// active 5h or 7d usage reaches 80%, keeping a positive floor (never 0).
	openAIQuotaDerateStartUsedPercent = 80.0
	openAIQuotaDerateFloor            = 0.25
	// Relative TTFT: at or below 1.2x the group median is fine, 3x is worst.
	accountScoreRelTTFTGood = 1.2
	accountScoreRelTTFTBad  = 3.0
	// Relative failure rate: excess over the group median tolerated / worst.
	accountScoreRelErrGood = 0.05
	accountScoreRelErrBad  = 0.3
	// accountScoreRelMinPeers is the number of other live accounts a group needs
	// before the relative component is computed.
	accountScoreRelMinPeers  = 2
	accountScoreRefreshEvery = time.Minute
	// accountScoreStaleAfter drops cached long/relative components that the
	// refresher has not renewed, e.g. for a deleted account.
	accountScoreStaleAfter = 10 * time.Minute
)

// AccountScoreComponents are the long-term and group-relative inputs, refreshed
// in the background. Nil fields mean "not enough data".
type AccountScoreComponents struct {
	Long      *float64
	LongCalls int64
	Relative  *float64
	UpdatedAt time.Time
}

// AccountScore is the score breakdown exposed to the admin and relay pages.
type AccountScore struct {
	Score    float64  `json:"score"`
	Short    *float64 `json:"short"`
	Long     *float64 `json:"long"`
	Relative *float64 `json:"relative"`
	Samples  float64  `json:"samples"`
	Capped   bool     `json:"capped"`
}

var accountScoreComponents sync.Map // int64 -> AccountScoreComponents

func loadAccountScoreComponents(accountID int64, now time.Time) AccountScoreComponents {
	v, ok := accountScoreComponents.Load(accountID)
	if !ok {
		return AccountScoreComponents{}
	}
	c := v.(AccountScoreComponents)
	if now.Sub(c.UpdatedAt) > accountScoreStaleAfter {
		return AccountScoreComponents{}
	}
	return c
}

// computeAccountScore combines the live state with the cached components.
func computeAccountScore(cfg DynamicLoadFactorConfig, live accountLoadHealthSnapshot, comp AccountScoreComponents) AccountScore {
	out := AccountScore{Long: comp.Long, Relative: comp.Relative, Samples: live.EffectiveSamples}
	if live.Active {
		v := live.Health
		out.Short = &v
	}
	var sum, weight float64
	for _, part := range []struct {
		value *float64
		w     float64
	}{{out.Short, accountScoreWeightShort}, {comp.Long, accountScoreWeightLong}, {comp.Relative, accountScoreWeightRel}} {
		if part.value != nil {
			sum += part.w * *part.value
			weight += part.w
		}
	}
	raw := accountScorePrior
	if weight > 0 {
		raw = 100 * sum / weight
	}
	n := live.EffectiveSamples
	if comp.Long != nil {
		// Long-term data alone earns some confidence even when the account is
		// quiet on this instance right now.
		n = math.Max(n, math.Min(float64(comp.LongCalls), accountScorePriorWeight))
	}
	score := (accountScorePrior*accountScorePriorWeight + raw*n) / (accountScorePriorWeight + n)
	out.Score = math.Round(clampRange(score, 0, 100)*10) / 10
	return out
}

// openAIQuotaDeratingRatio returns a scheduling load-factor multiplier in
// [openAIQuotaDerateFloor, 1.0] for OpenAI OAuth accounts once 5h or 7d quota
// usage reaches 80% (remaining <= 20%). Both active windows are evaluated and
// the tighter (minimum) multiplier wins, while accounts lacking a 5h window
// still derate on 7d. Never drops to 0.
func openAIQuotaDeratingRatio(account *Account, now time.Time) float64 {
	if account == nil || !account.IsOpenAI() || account.Type != AccountTypeOAuth {
		return 1.0
	}
	if len(account.Extra) == 0 || openAIQuotaHeadroomSnapshotStale(account.Extra, now) {
		return 1.0
	}
	window5h, window7d := openAICanonicalQuotaWindows(account.Extra, now)
	ratio := 1.0
	for _, w := range []openAICanonicalQuotaWindow{window5h, window7d} {
		if !w.hasUsed || w.reset || w.usedPercent < openAIQuotaDerateStartUsedPercent {
			continue
		}
		progress := clamp01((w.usedPercent - openAIQuotaDerateStartUsedPercent) / (100.0 - openAIQuotaDerateStartUsedPercent))
		wr := 1.0 - progress*(1.0-openAIQuotaDerateFloor)
		if wr < ratio {
			ratio = wr
		}
	}
	return ratio
}

// Score returns the account's current score.
func (a *Account) Score() AccountScore {
	if a == nil {
		return AccountScore{Score: accountScorePrior}
	}
	now := time.Now()
	cfg := a.DynamicLoadFactorConfig()
	return computeAccountScore(cfg, accountLoadHealth.state(a.ID, cfg, now), loadAccountScoreComponents(a.ID, now))
}

// scoreLoadRatio maps a score to the load factor multiplier: the prior maps to
// 1, better accounts earn up to accountScoreMaxRatio, worse ones scale down to
// the configured floor.
func scoreLoadRatio(cfg DynamicLoadFactorConfig, score float64) float64 {
	return clampRange(score/accountScorePrior, cfg.MinRatio, accountScoreMaxRatio)
}

func scoreLoadFactorValue(base int, cfg DynamicLoadFactorConfig, score float64) int {
	return max(1, int(math.Round(float64(base)*scoreLoadRatio(cfg, score))))
}

func clampRange(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

// --- background refresh of the long-term and relative components ---

// AccountErrorQualityStats counts provider-attributed failures of one account.
type AccountErrorQualityStats struct {
	AccountID int64
	Errors    int64
}

func longTermScore(cfg DynamicLoadFactorConfig, usage *AccountUsageQualityStats, errs *AccountErrorQualityStats) (*float64, int64) {
	var ok, failed int64
	if usage != nil {
		ok = usage.Requests
	}
	if errs != nil {
		failed = errs.Errors
	}
	calls := ok + failed
	if calls < accountScoreLongMinCalls {
		return nil, calls
	}
	errScore := 1.0
	if cfg.ErrorRateBad > 0 {
		errScore = 1 - clamp01(float64(failed)/float64(calls)/cfg.ErrorRateBad)
	}
	if usage != nil && usage.P50TTFTMs != nil && cfg.TTFTBadMs > cfg.TTFTGoodMs {
		ttftScore := 1 - clamp01((*usage.P50TTFTMs-cfg.TTFTGoodMs)/(cfg.TTFTBadMs-cfg.TTFTGoodMs))
		v := errScore * (accountHealthWeightError + accountHealthWeightTTFT*ttftScore)
		return &v, calls
	}
	return &errScore, calls
}

type relativePeer struct {
	ttft    float64
	hasTTFT bool
	errRate float64
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	s := append([]float64(nil), values...)
	sort.Float64s(s)
	mid := len(s) / 2
	if len(s)%2 == 1 {
		return s[mid]
	}
	return (s[mid-1] + s[mid]) / 2
}

// relativeScores scores each live account against the other live accounts of
// each of its groups and averages over the groups that had enough peers.
func relativeScores(accounts []Account, live map[int64]accountLoadHealthSnapshot) map[int64]float64 {
	members := make(map[int64][]int64)
	for i := range accounts {
		a := &accounts[i]
		if !live[a.ID].Active {
			continue
		}
		for _, gid := range a.GroupIDs {
			members[gid] = append(members[gid], a.ID)
		}
	}
	sums := make(map[int64]float64)
	counts := make(map[int64]int)
	for _, ids := range members {
		if len(ids) < accountScoreRelMinPeers+1 {
			continue
		}
		for _, id := range ids {
			var ttfts, errs []float64
			for _, peer := range ids {
				if peer == id {
					continue
				}
				st := live[peer]
				if st.HasTTFT {
					ttfts = append(ttfts, st.TTFTMs)
				}
				errs = append(errs, st.ErrorRate)
			}
			self := live[id]
			hasPeerTTFT := false
			ttftScore := 1.0
			if self.HasTTFT && len(ttfts) >= accountScoreRelMinPeers {
				if med := median(ttfts); med > 0 {
					ratio := self.TTFTMs / med
					ttftScore = 1 - clamp01((ratio-accountScoreRelTTFTGood)/(accountScoreRelTTFTBad-accountScoreRelTTFTGood))
					hasPeerTTFT = true
				}
			}
			excess := self.ErrorRate - median(errs)
			errScore := 1 - clamp01((excess-accountScoreRelErrGood)/(accountScoreRelErrBad-accountScoreRelErrGood))
			if hasPeerTTFT {
				sums[id] += errScore * (accountHealthWeightError + accountHealthWeightTTFT*ttftScore)
			} else {
				sums[id] += errScore
			}
			counts[id]++
		}
	}
	out := make(map[int64]float64, len(sums))
	for id, sum := range sums {
		out[id] = sum / float64(counts[id])
	}
	return out
}

// refreshAccountScores recomputes the cached components of every active account.
func (s *AccountQualityService) refreshAccountScores(ctx context.Context) {
	if s == nil || s.repo == nil || s.accountRepo == nil {
		return
	}
	accounts, err := s.accountRepo.ListActive(ctx)
	if err != nil {
		slog.Warn("account_score_refresh_list_failed", "error", err)
		return
	}
	if len(accounts) == 0 {
		return
	}
	ids := make([]int64, len(accounts))
	for i := range accounts {
		ids[i] = accounts[i].ID
	}
	since := time.Now().Add(-accountScoreLongWindow)
	usage, err := s.repo.UsageStats(ctx, ids, since)
	if err != nil {
		slog.Warn("account_score_refresh_usage_failed", "error", err)
		return
	}
	errs, err := s.repo.ProviderErrorStats(ctx, ids, since)
	if err != nil {
		slog.Warn("account_score_refresh_errors_failed", "error", err)
		return
	}
	now := time.Now()
	live := make(map[int64]accountLoadHealthSnapshot, len(accounts))
	for i := range accounts {
		live[accounts[i].ID] = accountLoadHealth.state(accounts[i].ID, accounts[i].DynamicLoadFactorConfig(), now)
	}
	rel := relativeScores(accounts, live)
	for i := range accounts {
		a := &accounts[i]
		long, calls := longTermScore(a.DynamicLoadFactorConfig(), usage[a.ID], errs[a.ID])
		comp := AccountScoreComponents{Long: long, LongCalls: calls, UpdatedAt: now}
		if v, ok := rel[a.ID]; ok {
			comp.Relative = &v
		}
		accountScoreComponents.Store(a.ID, comp)
	}
}

func (s *AccountQualityService) scoreLoop() {
	defer s.wg.Done()
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.refreshAccountScores(ctx)
	}
	run()
	ticker := time.NewTicker(accountScoreRefreshEvery)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			run()
		}
	}
}
