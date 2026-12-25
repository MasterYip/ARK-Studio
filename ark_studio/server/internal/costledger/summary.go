// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package costledger

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// ProjectDailyUSD returns today's UTC USD spend for a project (used by T-0763).
func (l *Ledger) ProjectDailyUSD(ctx context.Context, projectID string, now time.Time) (float64, error) {
	if l == nil || l.db == nil || strings.TrimSpace(projectID) == "" {
		return 0, nil
	}
	if now.IsZero() {
		now = clock.Now().UTC()
	}
	return l.scopeSpend(ctx, BudgetPolicy{Scope: ScopeProject, ProjectID: projectID, Period: PeriodDaily}, now)
}

// UnitSpendMap returns per-unit USD totals + policy statuses for fast unit hydration.
func (l *Ledger) UnitSpendMap(ctx context.Context, projectID string, now time.Time) (map[string]UnitCostSummary, error) {
	out := map[string]UnitCostSummary{}
	if l == nil || l.db == nil || strings.TrimSpace(projectID) == "" {
		return out, nil
	}
	if now.IsZero() {
		now = clock.Now().UTC()
	}
	err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
		rows, err := q.QueryContext(ctx,
			`SELECT unit_uid,
			        COALESCE(SUM(cost_usd),0),
			        COALESCE(SUM(CASE WHEN pricing_source='reported' THEN cost_usd ELSE 0 END),0),
			        COALESCE(SUM(CASE WHEN pricing_source='estimated' THEN cost_usd ELSE 0 END),0),
			        COALESCE(SUM(CASE WHEN pricing_source='unpriced' THEN input_tokens+output_tokens+cache_read_tokens+cache_write_tokens ELSE 0 END),0),
			        COALESCE(SUM(input_tokens+output_tokens+cache_read_tokens+cache_write_tokens),0)
			 FROM cost_events WHERE project_id = ? AND unit_uid != '' GROUP BY unit_uid`, projectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u UnitCostSummary
			if err := rows.Scan(&u.UnitUID, &u.CostUSD, &u.ReportedUSD, &u.EstimatedUSD, &u.UnpricedTokens, &u.TotalTokens); err != nil {
				return err
			}
			u.CostUSD, u.ReportedUSD, u.EstimatedUSD = RoundUSD(u.CostUSD), RoundUSD(u.ReportedUSD), RoundUSD(u.EstimatedUSD)
			u.PricingSource = classifySource(u.ReportedUSD, u.EstimatedUSD, u.UnpricedTokens)
			u.State = "ok"
			out[u.UnitUID] = u
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	if policies, err := l.ListPolicies(ctx, projectID); err == nil {
		for _, p := range policies {
			if p.Scope != ScopeUnit || !p.Enabled || p.UnitUID == "" {
				continue
			}
			st, err := l.policyStatus(ctx, p, now)
			if err != nil {
				continue
			}
			u := out[p.UnitUID]
			u.UnitUID = p.UnitUID
			if u.CostUSD == 0 && st.SpentUSD > 0 {
				u.CostUSD = st.SpentUSD
			}
			u.WarnUSD, u.HardLimitUSD, u.EffectiveLimit = p.USDWarn, p.USDHardLimit, st.EffectiveLimitUSD
			u.UtilizationPct, u.State, u.OpenDecisionUID = st.UtilizationPct, st.State, st.OpenDecisionUID
			if u.PricingSource == "" {
				u.PricingSource = SourceEstimated
			}
			out[p.UnitUID] = u
		}
	}
	return out, nil
}

func classifySource(reported, estimated float64, unpricedTok int64) string {
	n := 0
	if reported > 0 {
		n++
	}
	if estimated > 0 {
		n++
	}
	if unpricedTok > 0 {
		n++
	}
	if n > 1 {
		return "mixed"
	}
	if reported > 0 {
		return SourceReported
	}
	if estimated > 0 {
		return SourceEstimated
	}
	return SourceUnpriced
}

// Summary aggregates USD costs, token totals, active policies, and open overrides.
func (l *Ledger) Summary(ctx context.Context, q SummaryQuery) (*SummaryReport, error) {
	now := q.Now
	if now.IsZero() {
		now = clock.Now().UTC()
	}
	pid := strings.TrimSpace(q.ProjectID)
	if pid == "" {
		pid = "all"
	}
	win := strings.ToLower(strings.TrimSpace(q.Window))
	if win == "" {
		win = "30d"
	}
	groupBy := strings.ToLower(strings.TrimSpace(q.GroupBy))
	col := "unit_uid"
	switch groupBy {
	case "project":
		col = "project_id"
	case "unit", "":
		groupBy, col = "unit", "unit_uid"
	case "session":
		col = "session_id"
	case "account":
		col = "account_id"
	case "model":
		col = "model"
	default:
		groupBy, col = "unit", "unit_uid"
	}
	where := []string{"1=1"}
	var args []any
	if pid != "all" && pid != "*" {
		where = append(where, "project_id = ?")
		args = append(args, pid)
	}
	if u := strings.TrimSpace(q.UnitUID); u != "" {
		where = append(where, "unit_uid = ?")
		args = append(args, u)
	}
	if s := strings.TrimSpace(q.SessionID); s != "" {
		where = append(where, "session_id = ?")
		args = append(args, s)
	}
	if cut := windowCutoff(win, now); cut != "" {
		where = append(where, "created_at >= ?")
		args = append(args, cut)
	}
	sqlStr := fmt.Sprintf(`
		SELECT COALESCE(NULLIF(%s, ''), '(unassigned)') AS grp, MIN(project_id),
		       COALESCE(SUM(cost_usd),0),
		       COALESCE(SUM(CASE WHEN pricing_source='reported' THEN cost_usd ELSE 0 END),0),
		       COALESCE(SUM(CASE WHEN pricing_source='estimated' THEN cost_usd ELSE 0 END),0),
		       COALESCE(SUM(CASE WHEN pricing_source='unpriced' THEN input_tokens+output_tokens+cache_read_tokens+cache_write_tokens ELSE 0 END),0),
		       COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
		       COALESCE(SUM(cache_read_tokens),0), COALESCE(SUM(cache_write_tokens),0), COUNT(*)
		FROM cost_events WHERE %s GROUP BY grp`, col, strings.Join(where, " AND "))
	rep := &SummaryReport{
		ProjectID: pid, Window: win, GroupBy: groupBy,
		Rows: []SummaryRow{}, Policies: []PolicyStatus{}, OpenOverrides: []Override{},
	}
	err := l.db.Read(ctx, func(qr sqlitedb.Querier) error {
		rows, err := qr.QueryContext(ctx, sqlStr, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r SummaryRow
			if err := rows.Scan(&r.Key, &r.ProjectID, &r.CostUSD, &r.ReportedUSD, &r.EstimatedUSD,
				&r.UnpricedTokens, &r.InputTokens, &r.OutputTokens, &r.CacheReadTokens, &r.CacheWriteToks, &r.Events); err != nil {
				return err
			}
			r.CostUSD, r.ReportedUSD, r.EstimatedUSD = RoundUSD(r.CostUSD), RoundUSD(r.ReportedUSD), RoundUSD(r.EstimatedUSD)
			rep.Rows = append(rep.Rows, r)
			rep.TotalUSD = RoundUSD(rep.TotalUSD + r.CostUSD)
			rep.ReportedUSD = RoundUSD(rep.ReportedUSD + r.ReportedUSD)
			rep.EstimatedUSD = RoundUSD(rep.EstimatedUSD + r.EstimatedUSD)
			rep.UnpricedTokens += r.UnpricedTokens
			rep.InputTokens += r.InputTokens
			rep.OutputTokens += r.OutputTokens
			rep.CacheReadTokens += r.CacheReadTokens
			rep.CacheWriteToks += r.CacheWriteToks
			rep.Events += r.Events
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		if rep.Rows[i].CostUSD != rep.Rows[j].CostUSD {
			return rep.Rows[i].CostUSD > rep.Rows[j].CostUSD
		}
		return rep.Rows[i].Key < rep.Rows[j].Key
	})
	if policies, err := l.ListPolicies(ctx, pid); err == nil {
		for _, p := range policies {
			if st, err := l.policyStatus(ctx, p, now); err == nil {
				rep.Policies = append(rep.Policies, st)
			}
		}
	}
	if ovs, err := l.ListOpenOverrides(ctx, pid); err == nil {
		rep.OpenOverrides = ovs
	}
	return rep, nil
}
