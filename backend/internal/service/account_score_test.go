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
	// raw = 100*(0.5*1 + 0.3*0 + 0.2*0.5) = 60; huge n makes the prior negligible.
	require.InDelta(t, 60, all.Score, 0.1)

	noRel := computeAccountScore(cfg, live, AccountScoreComponents{Long: ptrF(0)})
	// raw = 100*(0.5*1 + 0.3*0)/0.8 = 62.5
	require.InDelta(t, 62.5, noRel.Score, 0.1)
}

func TestAccountScoreLongTermGivesConfidenceWhenQuiet(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	got := computeAccountScore(cfg, accountLoadHealthSnapshot{Health: 1}, AccountScoreComponents{Long: ptrF(0.5), LongCalls: 500})
	// n = 20 from long-term calls: (90*20 + 50*20)/40 = 70
	require.InDelta(t, 70, got.Score, 0.1)
}

func TestScoreLoadRatioBounds(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	require.Equal(t, accountScoreMaxRatio, scoreLoadRatio(cfg, 100))
	require.Equal(t, cfg.MinRatio, scoreLoadRatio(cfg, 0))
	require.InDelta(t, 0.5, scoreLoadRatio(cfg, 45), 1e-9)
}

func TestLongTermScore(t *testing.T) {
	cfg := (&Account{}).DynamicLoadFactorConfig()
	v, calls := longTermScore(cfg, &AccountUsageQualityStats{Requests: 5}, nil)
	require.Nil(t, v, "too few calls")
	require.EqualValues(t, 5, calls)

	// 15% failures against a 30% bad rate -> 0.5; fast TTFT -> 1; min = 0.5.
	v, _ = longTermScore(cfg, &AccountUsageQualityStats{Requests: 85, P50TTFTMs: ptrF(1000)}, &AccountErrorQualityStats{Errors: 15})
	require.InDelta(t, 0.5, *v, 1e-9)

	// No failures, TTFT midway between good and bad -> 0.5.
	v, _ = longTermScore(cfg, &AccountUsageQualityStats{Requests: 100, P50TTFTMs: ptrF(9500)}, nil)
	require.InDelta(t, 0.5, *v, 1e-9)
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
		3: {Active: true, HasTTFT: true, TTFTMs: 6000}, // 3x the peers
		4: {Active: true, HasTTFT: true, TTFTMs: 9000},
	}
	got := relativeScores(accounts, live)
	require.InDelta(t, 1, got[1], 1e-9)
	require.InDelta(t, 0, got[3], 1e-9)
	_, ok := got[4]
	require.False(t, ok, "no peers, no relative score")
}

func TestAccountScoreComponentsExpire(t *testing.T) {
	resetAccountLoadHealthForTest()
	t.Cleanup(resetAccountLoadHealthForTest)
	now := time.Now()
	accountScoreComponents.Store(int64(9), AccountScoreComponents{Long: ptrF(0), UpdatedAt: now.Add(-time.Hour)})
	require.Nil(t, loadAccountScoreComponents(9, now).Long)
}
