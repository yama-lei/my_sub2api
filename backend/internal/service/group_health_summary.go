package service

import (
	"context"
	"fmt"
	"math"
	"time"
)

// GroupHealthSummary is the live account health of one group.
type GroupHealthSummary struct {
	GroupID   int64 `json:"group_id"`
	Available int   `json:"available"`
	// AvgScore averages the scores of the available accounts; nil when none is available.
	AvgScore *float64 `json:"avg_score"`
}

// GetAllGroupHealth returns account availability and average score for all active groups.
func (s *GroupCapacityService) GetAllGroupHealth(ctx context.Context) ([]GroupHealthSummary, error) {
	groupIDs, err := s.listActiveGroupIDs(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := s.accountRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active accounts: %w", err)
	}
	return buildGroupHealth(groupIDs, accounts, time.Now()), nil
}

func buildGroupHealth(groupIDs []int64, accounts []Account, now time.Time) []GroupHealthSummary {
	available := make(map[int64]int, len(groupIDs))
	scores := make(map[int64]float64, len(groupIDs))
	for i := range accounts {
		a := &accounts[i]
		if state, _ := AccountRuntimeState(a, now); state != RelayAccountAvailable {
			continue
		}
		score := a.Score().Score
		for _, gid := range a.GroupIDs {
			available[gid]++
			scores[gid] += score
		}
	}
	out := make([]GroupHealthSummary, 0, len(groupIDs))
	for _, gid := range groupIDs {
		row := GroupHealthSummary{GroupID: gid, Available: available[gid]}
		if row.Available > 0 {
			avg := math.Round(scores[gid]/float64(row.Available)*10) / 10
			row.AvgScore = &avg
		}
		out = append(out, row)
	}
	return out
}
