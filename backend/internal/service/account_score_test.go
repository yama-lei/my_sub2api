package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func ptrF(v float64) *float64 { return &v }

func TestAccountScoreNewAccountStartsAtPrior(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	got := computeAccountScore(cfg, accountLoadHealthSnapshot{Health: 1}, AccountScoreComponents{})
	require.Equal(t, accountScorePrior, got.Score)
	require.Nil(t, got.Short)
	require.Equal(t, 1.0, scoreLoadRatio(cfg, got.Score))
}

func TestAccountScoreWeightsAndRedistribution(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	live := accountLoadHealthSnapshot{Active: true, Health: 1, EffectiveSamples: 1e9}
	all := computeAccountScore(cfg, live, AccountScoreComponents{Long: ptrF(0), Relative: ptrF(0.5)})
	// raw = 100*(0.35*1 + 0.50*0 + 0.15*0.5) = 42.5; huge n makes the prior negligible.
	require.InDelta(t, 42.5, all.Score, 0.1)

	noRel := computeAccountScore(cfg, live, AccountScoreComponents{Long: ptrF(0)})
	// raw = 100*(0.35*1 + 0.50*0)/0.85 = 41.2
	require.InDelta(t, 41.2, noRel.Score, 0.1)
}

func TestAccountScoreLongTermGivesConfidenceWhenQuiet(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	got := computeAccountScore(cfg, accountLoadHealthSnapshot{Health: 1}, AccountScoreComponents{Long: ptrF(0.5), LongCalls: 500})
	// n = 20 from long-term calls: (90*20 + 50*20)/40 = 70
	require.InDelta(t, 70, got.Score, 0.1)
}

func TestScoreLoadRatioBounds(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	// High score never boosts above 1.0x (no winner-take-all magnet).
	require.Equal(t, 1.0, scoreLoadRatio(cfg, 100))
	require.Equal(t, cfg.MinRatio, scoreLoadRatio(cfg, 0))
	require.InDelta(t, 0.5, scoreLoadRatio(cfg, 45), 1e-9)
}

func TestLongTermScore(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	v, calls := longTermScore(cfg, &AccountUsageQualityStats{Requests: 5}, nil)
	require.Nil(t, v, "too few calls")
	require.EqualValues(t, 5, calls)

	// 15% failures against a 30% bad rate -> errScore 0.5; fast TTFT -> ttftScore 1.0;
	// error-gated blend = 0.5 * (0.7 + 0.3*1.0) = 0.5.
	v, _ = longTermScore(cfg, &AccountUsageQualityStats{Requests: 85, P50TTFTMs: ptrF(1000)}, &AccountErrorQualityStats{Errors: 15})
	require.InDelta(t, 0.5, *v, 1e-9)

	// No failures (errScore 1.0), TTFT midway between good and bad (ttftScore 0.5)
	// -> 1.0 * (0.7 + 0.3*0.5) = 0.85.
	v, _ = longTermScore(cfg, &AccountUsageQualityStats{Requests: 100, P50TTFTMs: ptrF(9500)}, nil)
	require.InDelta(t, 0.85, *v, 1e-9)
}

func TestRelativeScores(t *testing.T) {
	accounts := []Account{
		{ID: 1, GroupIDs: []int64{10}},
		{ID: 2, GroupIDs: []int64{10}},
		{ID: 3, GroupIDs: []int64{10}},
		{ID: 4, GroupIDs: []int64{20}}, // alone in its group
	}
	live := map[int64]accountLoadHealthSnapshot{
		1: {Active: true, HasTTFT: true, TTFTMs: 2000},
		2: {Active: true, HasTTFT: true, TTFTMs: 2000},
		3: {Active: true, HasTTFT: true, TTFTMs: 6000}, // 3x the peers, 0% errors -> 0.7*1 + 0.3*0 = 0.7
		4: {Active: true, HasTTFT: true, TTFTMs: 9000},
	}
	got := relativeScores(accounts, live)
	require.InDelta(t, 1.0, got[1], 1e-9)
	require.InDelta(t, 0.7, got[3], 1e-9)
	_, ok := got[4]
	require.False(t, ok, "no peers, no relative score")
}

func TestOpenAIQuotaDeratingRatio(t *testing.T) {
	now := time.Now()
	fresh := now.Format(time.RFC3339)
	future := now.Add(2 * time.Hour).Format(time.RFC3339)
	past := now.Add(-time.Minute).Format(time.RFC3339)

	oauth := func(extra map[string]any) *Account {
		return &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: extra}
	}

	// Below 80% used -> no derating.
	require.Equal(t, 1.0, openAIQuotaDeratingRatio(oauth(map[string]any{
		"codex_usage_updated_at": fresh,
		"codex_5h_used_percent":  79.0,
		"codex_7d_used_percent":  50.0,
	}), now))

	// Both 5h and 7d present: takes the tighter (min) window.
	// 5h at 90% -> progress 0.5 -> 1 - 0.5*0.75 = 0.625; 7d at 84% -> 0.85 -> min = 0.625.
	require.InDelta(t, 0.625, openAIQuotaDeratingRatio(oauth(map[string]any{
		"codex_usage_updated_at": fresh,
		"codex_5h_used_percent":  90.0,
		"codex_5h_reset_at":      future,
		"codex_7d_used_percent":  84.0,
		"codex_7d_reset_at":      future,
	}), now), 1e-9)

	// Account without 5h window still derates on 7d (96% -> 0.40).
	require.InDelta(t, 0.40, openAIQuotaDeratingRatio(oauth(map[string]any{
		"codex_usage_updated_at": fresh,
		"codex_7d_used_percent":  96.0,
		"codex_7d_reset_at":      future,
	}), now), 1e-9)

	// 100% used keeps a positive floor (never 0).
	require.InDelta(t, openAIQuotaDerateFloor, openAIQuotaDeratingRatio(oauth(map[string]any{
		"codex_usage_updated_at": fresh,
		"codex_5h_used_percent":  100.0,
		"codex_7d_used_percent":  100.0,
	}), now), 1e-9)

	// Reset window is ignored.
	require.Equal(t, 1.0, openAIQuotaDeratingRatio(oauth(map[string]any{
		"codex_usage_updated_at": fresh,
		"codex_5h_used_percent":  99.0,
		"codex_5h_reset_at":      past,
	}), now))

	// Stale snapshot is ignored.
	require.Equal(t, 1.0, openAIQuotaDeratingRatio(oauth(map[string]any{
		"codex_usage_updated_at": now.Add(-10 * time.Hour).Format(time.RFC3339),
		"codex_7d_used_percent":  99.0,
	}), now))

	// API key accounts are unaffected.
	apiKey := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
		"codex_usage_updated_at": fresh,
		"codex_7d_used_percent":  99.0,
	}}
	require.Equal(t, 1.0, openAIQuotaDeratingRatio(apiKey, now))
}

func TestAccountScoreComponentsExpire(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	now := time.Now()
	accountScoreComponents.Store(int64(9), AccountScoreComponents{Long: ptrF(0), UpdatedAt: now.Add(-time.Hour)})
	require.Nil(t, loadAccountScoreComponents(9, now).Long)
}
