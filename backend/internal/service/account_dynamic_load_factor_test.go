package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func dynamicLoadTestAccount(id int64, extra map[string]any) *Account {
	lf := 20
	return &Account{ID: id, Concurrency: 10, LoadFactor: &lf, Extra: extra}
}

func feedLoadHealth(t *accountLoadHealthTracker, id int64, n int, success bool, ttftMs int, at time.Time) {
	for i := 0; i < n; i++ {
		var ttft *int
		if success {
			v := ttftMs
			ttft = &v
		}
		t.report(id, defaultDynamicLoadTTFTGoodMs, success, ttft, at)
	}
}

func TestDynamicLoadFactorDisabledKeepsBase(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	acc := dynamicLoadTestAccount(1, nil)
	feedLoadHealth(accountLoadHealth, 1, 20, true, 60000, time.Now())
	require.Equal(t, 20, acc.SchedulingLoadFactor())
}

func TestDynamicLoadFactorNeedsMinSamples(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	acc := dynamicLoadTestAccount(2, map[string]any{AccountExtraDynamicLoadFactorEnabled: true})
	feedLoadHealth(accountLoadHealth, 2, dynamicLoadMinSamples-1, true, 60000, time.Now())
	require.Equal(t, 20, acc.SchedulingLoadFactor())
	require.False(t, shouldEscapeStickyForDynamicLoad(acc))
}

func TestDynamicLoadFactorScalesWithTTFT(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	acc := dynamicLoadTestAccount(3, map[string]any{AccountExtraDynamicLoadFactorEnabled: true})

	// Healthy TTFT keeps full base load factor without boosting above 1.0x.
	feedLoadHealth(accountLoadHealth, 3, 20, true, 3000, time.Now())
	require.Equal(t, 20, acc.SchedulingLoadFactor(), "healthy TTFT stays at 1.0x base without magnet boost")

	resetAccountLoadHealthForTest()
	// Slow TTFT with 0% errors gives a gentle penalty (weighted 0.7*1 + 0.3*0 = 0.7)
	// and does not nuke a healthy reasoning account or trigger sticky escape.
	feedLoadHealth(accountLoadHealth, 3, 200, true, 60000, time.Now())
	require.Equal(t, 16, acc.SchedulingLoadFactor())
	require.False(t, shouldEscapeStickyForDynamicLoad(acc))
}

func TestDynamicLoadFactorErrorRateSmoothNoCliffAndEscapePaced(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	acc := dynamicLoadTestAccount(4, map[string]any{AccountExtraDynamicLoadFactorEnabled: true})
	now := time.Now()

	// A brief burst of 3 failures on a clean account must NOT cliff-drop the score.
	feedLoadHealth(accountLoadHealth, 4, 20, true, 2000, now)
	feedLoadHealth(accountLoadHealth, 4, 3, false, 0, now)
	brief := acc.DynamicLoadState()
	require.True(t, brief.Active)
	require.False(t, brief.Score.Capped)
	require.Greater(t, brief.Score.Score, 65.0, "brief errors must not trigger a cliff drop")
	require.False(t, shouldEscapeStickyForDynamicLoad(acc))

	// Sustained failures smoothly drag score below sticky escape threshold.
	feedLoadHealth(accountLoadHealth, 4, 60, false, 0, now)
	degraded := acc.DynamicLoadState()
	require.True(t, degraded.Active)
	require.False(t, degraded.Score.Capped)
	require.Greater(t, degraded.ErrorRate, 0.3)
	require.LessOrEqual(t, degraded.Score.Score, 30.0)
	require.Less(t, degraded.EffectiveFactor, 10)

	// Sticky escape is paced: first call escapes, immediate second call is throttled.
	require.True(t, shouldEscapeStickyForDynamicLoad(acc))
	require.False(t, shouldEscapeStickyForDynamicLoad(acc), "escape cooldown prevents thundering herd")
}

func TestDynamicLoadFactorOAuthQuotaDerating(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	now := time.Now()
	lf := 20
	acc := &Account{
		ID:          6,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Concurrency: 10,
		LoadFactor:  &lf,
		Extra: map[string]any{
			"codex_usage_updated_at": now.Format(time.RFC3339),
			"codex_7d_used_percent":  96.0,
		},
	}
	// Even with dynamic_load_factor_enabled=false, OAuth quota >= 80% actively derates (0.40 * 20 = 8).
	require.Equal(t, 8, acc.SchedulingLoadFactor())

	// At 100% used, still stays positive (never 0).
	acc.Extra["codex_5h_used_percent"] = 100.0
	require.Equal(t, 5, acc.SchedulingLoadFactor())
}

func TestDynamicLoadFactorRecoversWhenQuiet(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	cfg := dynamicLoadTestAccount(5, map[string]any{AccountExtraDynamicLoadFactorEnabled: true}).DynamicLoadFactorConfig()
	start := time.Now()
	feedLoadHealth(accountLoadHealth, 5, 40, false, 0, start)
	require.Less(t, accountLoadHealth.state(5, cfg, start).Health, 0.1)
	// With tau=30m, after 10 minutes it is still mostly degraded (no rapid flapping),
	// and after 3 hours idle it recovers above 0.95.
	mid := accountLoadHealth.state(5, cfg, start.Add(10*time.Minute))
	require.Less(t, mid.Health, 0.35)
	later := accountLoadHealth.state(5, cfg, start.Add(3*time.Hour))
	require.Greater(t, later.Health, 0.95)
}

func TestAccountLoadInfoEffectiveLoadRatioPrecision(t *testing.T) {
	// High load_factor (300) with 1 active request truncates LoadRate to 0%,
	// but EffectiveLoadRatio preserves 1/300 > 0 so truly idle accounts win.
	busyHighLF := &AccountLoadInfo{AccountID: 24, CurrentConcurrency: 1, LoadRate: 0, LoadRatio: 1.0 / 300.0}
	idlePeer := &AccountLoadInfo{AccountID: 35, CurrentConcurrency: 0, LoadRate: 0, LoadRatio: 0}
	require.True(t, loadRatioLess(idlePeer.EffectiveLoadRatio(), busyHighLF.EffectiveLoadRatio()))

	// Fallback when LoadRatio is unset (legacy mocks).
	legacy := &AccountLoadInfo{AccountID: 1, LoadRate: 50}
	require.InDelta(t, 0.5, legacy.EffectiveLoadRatio(), 1e-9)
}

func TestDynamicLoadFactorConfigParsing(t *testing.T) {
	acc := &Account{Extra: map[string]any{
		AccountExtraDynamicLoadFactorEnabled:      true,
		AccountExtraDynamicLoadFactorTTFTGoodMs:   "3000",
		AccountExtraDynamicLoadFactorTTFTBadMs:    float64(2000), // invalid: <= good
		AccountExtraDynamicLoadFactorMinRatio:     5.0,           // clamped to 1
		AccountExtraDynamicLoadFactorStickyEscape: 0,             // explicit disable
	}}
	cfg := acc.DynamicLoadFactorConfig()
	require.True(t, cfg.Enabled)
	require.Equal(t, 3000.0, cfg.TTFTGoodMs)
	require.Equal(t, 6000.0, cfg.TTFTBadMs)
	require.Equal(t, 1.0, cfg.MinRatio)
	require.Equal(t, 0.0, cfg.StickyEscapeHealth)
	require.Equal(t, defaultDynamicLoadErrorRateBad, cfg.ErrorRateBad)
}
