package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// GetGroupAccountStats aggregates a group's successful requests and upstream
// failures per account. Accounts with only failures are included.
func (r *usageLogRepository) GetGroupAccountStats(ctx context.Context, groupID int64, start, end time.Time) ([]usagestats.GroupAccountStat, error) {
	rows, err := r.sql.QueryContext(ctx, `
		WITH used AS (
			SELECT account_id,
				COUNT(*) AS requests,
				COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0) AS tokens,
				COALESCE(SUM(actual_cost), 0) AS actual_cost,
				percentile_cont(0.5) WITHIN GROUP (ORDER BY first_token_ms) FILTER (WHERE stream AND first_token_ms > 0) AS p50_ttft,
				percentile_cont(0.5) WITHIN GROUP (ORDER BY output_tokens * 1000.0 / duration_ms) FILTER (WHERE output_tokens > 0 AND duration_ms > 0) AS output_tps
			FROM usage_logs
			WHERE group_id = $1 AND created_at >= $2 AND created_at < $3
			GROUP BY account_id
		), failed AS (
			SELECT account_id, COUNT(*) AS errors
			FROM ops_error_logs
			WHERE group_id = $1 AND created_at >= $2 AND created_at < $3
				AND account_id IS NOT NULL AND error_owner = 'provider' AND NOT is_business_limited
			GROUP BY account_id
		)
		SELECT ids.account_id, COALESCE(a.name, ''),
			COALESCE(u.requests, 0), COALESCE(u.tokens, 0), COALESCE(u.actual_cost, 0),
			COALESCE(f.errors, 0), u.p50_ttft, u.output_tps
		FROM (SELECT account_id FROM used UNION SELECT account_id FROM failed) ids
		LEFT JOIN used u ON u.account_id = ids.account_id
		LEFT JOIN failed f ON f.account_id = ids.account_id
		LEFT JOIN accounts a ON a.id = ids.account_id
		ORDER BY COALESCE(u.requests, 0) DESC, ids.account_id
	`, groupID, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []usagestats.GroupAccountStat{}
	for rows.Next() {
		var st usagestats.GroupAccountStat
		var ttft, tps sql.NullFloat64
		if err := rows.Scan(&st.AccountID, &st.AccountName, &st.Requests, &st.TotalTokens, &st.ActualCost, &st.Errors, &ttft, &tps); err != nil {
			return nil, err
		}
		st.P50TTFTMs = nullFloatPtr(ttft)
		st.OutputTPS = nullFloatPtr(tps)
		out = append(out, st)
	}
	return out, rows.Err()
}
