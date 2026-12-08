// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strconv"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// GraphActivity (Go only) feeds the force graph's activity mode
// (GET /api/graph/activity): per live unit the time of its last activity
// row (edits, status changes, comments, links, media: everything
// logActivity records) and how many rows fall in the last `days` days.
//
//	{"now": iso, "days": n, "last": {"<id>": iso}, "count": {"<id>": n}}
//
// Units without activity rows are left out (the client falls back to the
// node's updated_at); "count" only lists units with recent rows.  One
// grouped query over the activity table.
func (s *Store) GraphActivity(ctx context.Context, days int64) (*pyjson.Object, error) {
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	now := clock.Now()
	since := clock.Format(now.Add(-time.Duration(days) * 24 * time.Hour))
	last := pyjson.NewObject()
	count := pyjson.NewObject()
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		rows, err := sqlitedb.Query(ctx, q, `SELECT a.unit_id, MAX(a.at) last, SUM(CASE WHEN a.at >= ? THEN 1 ELSE 0 END) n
                FROM activity a JOIN units u ON u.id=a.unit_id
                WHERE u.archived=0 GROUP BY a.unit_id ORDER BY a.unit_id`, since)
		if err != nil {
			return err
		}
		for _, r := range rows {
			key := strconv.FormatInt(r.Int("unit_id"), 10)
			last.Set(key, r.Get("last"))
			if n := r.Int("n"); n > 0 {
				count.Set(key, n)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pyjson.NewObject("now", clock.Format(now), "days", days, "last", last, "count", count), nil
}
