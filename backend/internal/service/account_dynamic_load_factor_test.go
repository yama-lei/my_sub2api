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

	// Only the short component exists, so raw = 100*health, blended with the
	// prior 90 (weight 20) over 10 samples.
	feedLoadHealth(accountLoadHealth, 3, 10, true, 3000, time.Now())
	// health 1: score (1800+1000)/30 = 93.3 -> ratio 1.037 -> 20.7
	require.Equal(t, 21, acc.SchedulingLoadFactor(), "healthy TTFT earns a small bonus")

	resetAccountLoadHealthForTest()
	// Midway between good (4s) and bad (15s): health 0.5 -> score 76.7 -> ratio 0.852.
	feedLoadHealth(accountLoadHealth, 3, 10, true, 9500, time.Now())
	require.Equal(t, 17, acc.SchedulingLoadFactor())
	require.False(t, shouldEscapeStickyForDynamicLoad(acc))

	resetAccountLoadHealthForTest()
	// health 0 over 10 samples: score 60, the prior still holds it up.
	feedLoadHealth(accountLoadHealth, 3, 10, true, 60000, time.Now())
	require.Equal(t, 13, acc.SchedulingLoadFactor())
	require.False(t, shouldEscapeStickyForDynamicLoad(acc))

	resetAccountLoadHealthForTest()
	// Many slow samples overwhelm the prior: score 1800/220 = 8.2.
	feedLoadHealth(accountLoadHealth, 3, 200, true, 60000, time.Now())
	require.Equal(t, 4, acc.SchedulingLoadFactor(), "floors at min_ratio")
	require.True(t, shouldEscapeStickyForDynamicLoad(acc))
}

func TestDynamicLoadFactorErrorRate(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	acc := dynamicLoadTestAccount(4, map[string]any{AccountExtraDynamicLoadFactorEnabled: true})
	now := time.Now()
	feedLoadHealth(accountLoadHealth, 4, 5, true, 2000, now)
	feedLoadHealth(accountLoadHealth, 4, 10, false, 0, now)
	state := acc.DynamicLoadState()
	require.True(t, state.Active)
	require.Greater(t, state.ErrorRate, 0.3)
	require.True(t, state.Score.Capped)
	require.Equal(t, accountScoreErrorCap, state.Score.Score)
	require.Equal(t, 7, state.EffectiveFactor)
	require.True(t, shouldEscapeStickyForDynamicLoad(acc))
}

func TestDynamicLoadFactorRecoversWhenQuiet(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	cfg := dynamicLoadTestAccount(5, map[string]any{AccountExtraDynamicLoadFactorEnabled: true}).DynamicLoadFactorConfig()
	start := time.Now()
	feedLoadHealth(accountLoadHealth, 5, 10, true, 60000, start)
	require.Less(t, accountLoadHealth.state(5, cfg, start).Health, 0.01)
	later := accountLoadHealth.state(5, cfg, start.Add(time.Hour))
	require.Greater(t, later.Health, 0.95)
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
