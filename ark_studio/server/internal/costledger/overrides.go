// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package costledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

// Override statuses.
const (
	OverrideOpen     = "open"
	OverrideApproved = "approved"
	OverrideRejected = "rejected"
)

// Override tracks one Needs-You budget_override decision created when a
// synchronous hard USD budget limit trips, along with every session paused by it.
type Override struct {
	ID              string   `json:"id"`
	ProjectID       string   `json:"project_id"`
	Scope           string   `json:"scope"`
	ScopeID         string   `json:"scope_id"`
	DecisionUID     string   `json:"decision_uid"`
	Status          string   `json:"status"` // open | approved | rejected
	LimitUSDAtTrip  float64  `json:"limit_usd_at_trip"`
	SpentUSDAtTrip  float64  `json:"spent_usd_at_trip"`
	GrantedDeltaUSD float64  `json:"granted_delta_usd"`
	Unlimited       bool     `json:"unlimited"`
	PausedSessions  []string `json:"paused_sessions"`
	DecidedBy       string   `json:"decided_by,omitempty"`
	DecidedAt       string   `json:"decided_at,omitempty"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
}

func decodeSessions(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		return []string{}
	}
	return out
}

func encodeSessions(list []string) string {
	seen := map[string]bool{}
	clean := make([]string, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		clean = append(clean, s)
	}
	b, _ := json.Marshal(clean)
	return string(b)
}

func scanOverride(scan func(dest ...any) error) (Override, error) {
	var o Override
	var unlim int
	var rawSess string
	err := scan(&o.ID, &o.ProjectID, &o.Scope, &o.ScopeID, &o.DecisionUID, &o.Status,
		&o.LimitUSDAtTrip, &o.SpentUSDAtTrip, &o.GrantedDeltaUSD, &unlim, &rawSess,
		&o.DecidedBy, &o.DecidedAt, &o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		return o, err
	}
	o.Unlimited = unlim != 0
	o.PausedSessions = decodeSessions(rawSess)
	return o, nil
}

// OpenOverrideForScope returns an open override for (scope, scopeID), if one already exists.
func (l *Ledger) OpenOverrideForScope(ctx context.Context, scope, scopeID string) (*Override, error) {
	var out *Override
	err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
		row := q.QueryRowContext(ctx,
			`SELECT id, project_id, scope, scope_id, decision_uid, status, limit_usd_at_trip, spent_usd_at_trip,
			        granted_delta_usd, unlimited, paused_sessions_json, decided_by, decided_at, created_at, updated_at
			 FROM budget_overrides WHERE scope = ? AND scope_id = ? AND status = 'open' ORDER BY created_at DESC LIMIT 1`,
			strings.ToLower(strings.TrimSpace(scope)), strings.TrimSpace(scopeID))
		o, err := scanOverride(row.Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = &o
		return nil
	})
	return out, err
}

// OverrideByDecision returns the override linked to (projectID, decisionUID), or nil if none.
func (l *Ledger) OverrideByDecision(ctx context.Context, projectID, decisionUID string) (*Override, error) {
	var out *Override
	pid := strings.TrimSpace(projectID)
	duid := strings.TrimSpace(decisionUID)
	err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
		var row *sql.Row
		if pid != "" {
			row = q.QueryRowContext(ctx,
				`SELECT id, project_id, scope, scope_id, decision_uid, status, limit_usd_at_trip, spent_usd_at_trip,
				        granted_delta_usd, unlimited, paused_sessions_json, decided_by, decided_at, created_at, updated_at
				 FROM budget_overrides WHERE project_id = ? AND decision_uid = ? LIMIT 1`, pid, duid)
		} else {
			row = q.QueryRowContext(ctx,
				`SELECT id, project_id, scope, scope_id, decision_uid, status, limit_usd_at_trip, spent_usd_at_trip,
				        granted_delta_usd, unlimited, paused_sessions_json, decided_by, decided_at, created_at, updated_at
				 FROM budget_overrides WHERE decision_uid = ? LIMIT 1`, duid)
		}
		o, err := scanOverride(row.Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = &o
		return nil
	})
	return out, err
}

// ListOpenOverrides returns open budget_override records for a project (or all when projectID is "" or "all").
func (l *Ledger) ListOpenOverrides(ctx context.Context, projectID string) ([]Override, error) {
	pid := strings.TrimSpace(projectID)
	out := []Override{}
	err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
		var rows *sql.Rows
		var err error
		if pid == "" || pid == "all" || pid == "*" {
			rows, err = q.QueryContext(ctx,
				`SELECT id, project_id, scope, scope_id, decision_uid, status, limit_usd_at_trip, spent_usd_at_trip,
				        granted_delta_usd, unlimited, paused_sessions_json, decided_by, decided_at, created_at, updated_at
				 FROM budget_overrides WHERE status = 'open' ORDER BY created_at DESC`)
		} else {
			rows, err = q.QueryContext(ctx,
				`SELECT id, project_id, scope, scope_id, decision_uid, status, limit_usd_at_trip, spent_usd_at_trip,
				        granted_delta_usd, unlimited, paused_sessions_json, decided_by, decided_at, created_at, updated_at
				 FROM budget_overrides WHERE project_id = ? AND status = 'open' ORDER BY created_at DESC`, pid)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			o, err := scanOverride(rows.Scan)
			if err != nil {
				return err
			}
			out = append(out, o)
		}
		return rows.Err()
	})
	return out, err
}

// RecordOpenOverride inserts a newly created open budget_override decision or
// appends sessionID to an existing open override for the same (scope, scopeID).
func (l *Ledger) RecordOpenOverride(ctx context.Context, projectID, scope, scopeID, decisionUID string, limitUSD, spentUSD float64, sessionID string) (Override, error) {
	existing, err := l.OpenOverrideForScope(ctx, scope, scopeID)
	if err != nil {
		return Override{}, err
	}
	if existing != nil {
		return l.AttachPausedSession(ctx, existing.ProjectID, existing.DecisionUID, sessionID)
	}
	now := clock.Now().UTC().Format(time.RFC3339)
	id := "bov_" + rnd.Hex("budget-override", 6)
	sessions := []string{}
	if strings.TrimSpace(sessionID) != "" {
		sessions = append(sessions, strings.TrimSpace(sessionID))
	}
	err = l.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`INSERT INTO budget_overrides(
				id, project_id, scope, scope_id, decision_uid, status,
				limit_usd_at_trip, spent_usd_at_trip, granted_delta_usd, unlimited,
				paused_sessions_json, decided_by, decided_at, created_at, updated_at
			) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, strings.TrimSpace(projectID), strings.ToLower(strings.TrimSpace(scope)), strings.TrimSpace(scopeID),
			strings.TrimSpace(decisionUID), OverrideOpen, RoundUSD(limitUSD), RoundUSD(spentUSD), 0.0, 0,
			encodeSessions(sessions), "", "", now, now)
		return err
	}, nil)
	if err != nil {
		return Override{}, err
	}
	return Override{
		ID: id, ProjectID: strings.TrimSpace(projectID), Scope: strings.ToLower(strings.TrimSpace(scope)),
		ScopeID: strings.TrimSpace(scopeID), DecisionUID: strings.TrimSpace(decisionUID), Status: OverrideOpen,
		LimitUSDAtTrip: RoundUSD(limitUSD), SpentUSDAtTrip: RoundUSD(spentUSD),
		PausedSessions: sessions, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// AttachPausedSession records an additional paused session onto an open override.
func (l *Ledger) AttachPausedSession(ctx context.Context, projectID, decisionUID, sessionID string) (Override, error) {
	cur, err := l.OverrideByDecision(ctx, projectID, decisionUID)
	if err != nil {
		return Override{}, err
	}
	if cur == nil {
		return Override{}, errors.New("override not found")
	}
	if sid := strings.TrimSpace(sessionID); sid != "" {
		cur.PausedSessions = append(cur.PausedSessions, sid)
	}
	cur.UpdatedAt = clock.Now().UTC().Format(time.RFC3339)
	enc := encodeSessions(cur.PausedSessions)
	err = l.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`UPDATE budget_overrides SET paused_sessions_json = ?, updated_at = ? WHERE project_id = ? AND decision_uid = ?`,
			enc, cur.UpdatedAt, cur.ProjectID, cur.DecisionUID)
		return err
	}, nil)
	cur.PausedSessions = decodeSessions(enc)
	return *cur, err
}

func (l *Ledger) overrideSummary(ctx context.Context, scope, scopeID, cutoff string) (deltaUSD float64, unlimited bool, openDecisionUID string, err error) {
	err = l.db.Read(ctx, func(q sqlitedb.Querier) error {
		rows, err := q.QueryContext(ctx,
			`SELECT status, granted_delta_usd, unlimited, decision_uid, decided_at FROM budget_overrides WHERE scope = ? AND scope_id = ?`,
			scope, scopeID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var status, decUID, decidedAt string
			var delta float64
			var unlim int
			if err := rows.Scan(&status, &delta, &unlim, &decUID, &decidedAt); err != nil {
				return err
			}
			if status == OverrideOpen && openDecisionUID == "" {
				openDecisionUID = decUID
			}
			if status == OverrideApproved {
				if cutoff != "" && decidedAt != "" && decidedAt < cutoff {
					continue
				}
				deltaUSD = RoundUSD(deltaUSD + delta)
				if unlim != 0 {
					unlimited = true
				}
			}
		}
		return rows.Err()
	})
	return deltaUSD, unlimited, openDecisionUID, err
}

var (
	rePlusUSD = regexp.MustCompile(`\+\s*\$\s*([0-9]+(?:\.[0-9]+)?)`)
	rePlusPct = regexp.MustCompile(`\+\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
)

// ParseOverrideDecision interprets a human's Needs-You answer on a budget_override
// decision unit into (approved, deltaUSD, unlimited).
func ParseOverrideDecision(answer string, limitAtTrip, spentAtTrip float64) (approved bool, deltaUSD float64, unlimited bool) {
	low := strings.ToLower(strings.TrimSpace(answer))
	overshoot := mathMax(0, spentAtTrip-limitAtTrip)
	if low == "" {
		base := mathMax(limitAtTrip, spentAtTrip)
		if base <= 0 {
			base = 5.0
		}
		return true, RoundUSD(overshoot + base*0.5), false
	}
	for _, reject := range []string{"keep paused", "do not increase", "reject", "deny", "保持暂停", "拒绝", "不提高", "维持上限"} {
		if strings.Contains(low, reject) {
			return false, 0, false
		}
	}
	for _, unl := range []string{"unlimited", "remove cap", "no limit", "解除上限", "不限额", "无限"} {
		if strings.Contains(low, unl) {
			return true, 0, true
		}
	}
	if m := rePlusUSD.FindStringSubmatch(low); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 {
			return true, RoundUSD(overshoot + v), false
		}
	}
	if m := rePlusPct.FindStringSubmatch(low); len(m) == 2 {
		if pct, err := strconv.ParseFloat(m[1], 64); err == nil && pct > 0 {
			base := mathMax(limitAtTrip, spentAtTrip)
			if base <= 0 {
				base = 1.0
			}
			return true, RoundUSD(overshoot + base*(pct/100.0)), false
		}
	}
	base := mathMax(limitAtTrip, spentAtTrip)
	if base <= 0 {
		base = 1.0
	}
	return true, RoundUSD(overshoot + base*0.5), false
}

func mathMax(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// ResolveOverride marks a budget_override decision as approved or rejected and persists
// the granted USD delta / unlimited flag so subsequent synchronous EvaluateBudget calls unblock.
func (l *Ledger) ResolveOverride(ctx context.Context, projectID, decisionUID, answerText, decidedBy string, explicitDelta *float64, explicitUnlimited *bool, explicitReject bool) (*Override, error) {
	cur, err := l.OverrideByDecision(ctx, projectID, decisionUID)
	if err != nil || cur == nil {
		return cur, err
	}
	if cur.Status != OverrideOpen {
		return cur, nil
	}
	approved, delta, unlim := ParseOverrideDecision(answerText, cur.LimitUSDAtTrip, cur.SpentUSDAtTrip)
	if explicitReject {
		approved, delta, unlim = false, 0, false
	} else {
		if explicitDelta != nil && *explicitDelta > 0 {
			approved = true
			delta = RoundUSD(*explicitDelta)
		}
		if explicitUnlimited != nil && *explicitUnlimited {
			approved = true
			unlim = true
		}
	}
	now := clock.Now().UTC().Format(time.RFC3339)
	status := OverrideRejected
	if approved {
		status = OverrideApproved
	}
	unlimInt := 0
	if unlim {
		unlimInt = 1
	}
	err = l.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`UPDATE budget_overrides
			 SET status = ?, granted_delta_usd = ?, unlimited = ?, decided_by = ?, decided_at = ?, updated_at = ?
			 WHERE project_id = ? AND decision_uid = ?`,
			status, RoundUSD(delta), unlimInt, strings.TrimSpace(decidedBy), now, now, cur.ProjectID, cur.DecisionUID)
		return err
	}, nil)
	if err != nil {
		return nil, err
	}
	cur.Status = status
	cur.GrantedDeltaUSD = RoundUSD(delta)
	cur.Unlimited = unlim
	cur.DecidedBy = strings.TrimSpace(decidedBy)
	cur.DecidedAt = now
	cur.UpdatedAt = now
	return cur, nil
}
