package admin

import (
	"context"
	"sort"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Sort keys computed outside the database: the account score lives in memory
// and today's usage is aggregated from usage logs.
const (
	accountSortScore         = "score"
	accountSortTodayCost     = "today_cost"
	accountSortTodayRequests = "today_requests"
	// todayStatsBatchChunk matches the per-call limit for restricted admins.
	todayStatsBatchChunk = 100
)

func isComputedAccountSort(sortBy string) bool {
	switch sortBy {
	case accountSortScore, accountSortTodayCost, accountSortTodayRequests:
		return true
	}
	return false
}

// listAccountsByComputedSort loads every account matching the filters, sorts
// them by a computed key and returns the requested page.
func (h *AccountHandler) listAccountsByComputedSort(ctx context.Context, page, pageSize int, platform, accountType, status, search string, groupID int64, privacyMode, sortBy, sortOrder string) ([]service.Account, int64, error) {
	all, err := h.adminService.ListAccountsForSchedulerScoreFilter(ctx, platform, accountType, status, search, groupID, privacyMode)
	if err != nil {
		return nil, 0, err
	}
	keys := make(map[int64]float64, len(all))
	switch sortBy {
	case accountSortScore:
		for i := range all {
			keys[all[i].ID] = all[i].Score().Score
		}
	default:
		h.fillTodayUsageSortKeys(ctx, all, sortBy, keys)
	}
	desc := sortOrder == pagination.SortOrderDesc
	sort.SliceStable(all, func(i, j int) bool {
		a, b := keys[all[i].ID], keys[all[j].ID]
		if a != b {
			if desc {
				return a > b
			}
			return a < b
		}
		return all[i].ID < all[j].ID
	})
	total := int64(len(all))
	params := pagination.PaginationParams{Page: page, PageSize: pageSize}
	start := min(params.Offset(), len(all))
	end := min(start+params.Limit(), len(all))
	return all[start:end], total, nil
}

// fillTodayUsageSortKeys is best effort: accounts whose stats fail to load sort as zero.
func (h *AccountHandler) fillTodayUsageSortKeys(ctx context.Context, accounts []service.Account, sortBy string, keys map[int64]float64) {
	if h.accountUsageService == nil {
		return
	}
	for start := 0; start < len(accounts); start += todayStatsBatchChunk {
		end := min(start+todayStatsBatchChunk, len(accounts))
		ids := make([]int64, 0, end-start)
		for i := start; i < end; i++ {
			ids = append(ids, accounts[i].ID)
		}
		stats, err := h.accountUsageService.GetTodayStatsBatch(ctx, ids)
		if err != nil {
			continue
		}
		for id, st := range stats {
			if st == nil {
				continue
			}
			if sortBy == accountSortTodayRequests {
				keys[id] = float64(st.Requests)
			} else {
				keys[id] = st.Cost
			}
		}
	}
}
