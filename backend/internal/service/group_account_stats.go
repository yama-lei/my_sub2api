package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// GroupAccountStatsRepository is the optional per-account breakdown of a group's traffic.
type GroupAccountStatsRepository interface {
	GetGroupAccountStats(ctx context.Context, groupID int64, start, end time.Time) ([]usagestats.GroupAccountStat, error)
}

// GetGroupAccountStats returns what each account served for a group in [start, end).
func (s *DashboardService) GetGroupAccountStats(ctx context.Context, groupID int64, start, end time.Time) ([]usagestats.GroupAccountStat, error) {
	repo, ok := s.usageRepo.(GroupAccountStatsRepository)
	if !ok {
		return nil, errors.New("group account stats are not supported")
	}
	stats, err := repo.GetGroupAccountStats(ctx, groupID, start, end)
	if err != nil {
		return nil, fmt.Errorf("get group account stats: %w", err)
	}
	return stats, nil
}
