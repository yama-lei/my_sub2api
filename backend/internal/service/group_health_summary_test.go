//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBuildGroupHealth(t *testing.T) {
	now := time.Now()
	later := now.Add(time.Hour)
	accounts := []Account{
		{ID: 910001, Status: StatusActive, Schedulable: true, GroupIDs: []int64{1, 2}},
		{ID: 910002, Status: StatusActive, Schedulable: true, RateLimitResetAt: &later, GroupIDs: []int64{1, 3}},
		{ID: 910003, Status: StatusActive, Schedulable: false, GroupIDs: []int64{1}},
	}
	got := buildGroupHealth([]int64{1, 2, 3}, accounts, now)
	require.Len(t, got, 3)
	require.Equal(t, 1, got[0].Available)
	require.NotNil(t, got[0].AvgScore)
	require.Equal(t, 90.0, *got[0].AvgScore)
	require.Equal(t, 1, got[1].Available)
	require.Equal(t, 0, got[2].Available)
	require.Nil(t, got[2].AvgScore)
}
