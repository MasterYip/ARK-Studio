// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package costledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

// Budget policy scopes and periods.
const (
	ScopeProject = "project"
	ScopeUnit    = "unit"
	ScopeSession = "session"
	ScopeAccount = "account"

	PeriodDaily   = "daily"
	PeriodMonthly = "monthly"
	PeriodTotal   = "total"
)

// UsageEvent records one token + USD consumption receipt.
type UsageEvent struct {
	EventKey      string
	ProjectID     string
	UnitUID       string
	SessionID     string
	AccountID     string
	Model         string
	InputTokens   int64
	OutputTokens  int64
	CacheRead     int64
	CacheWrite    int64
	NativeCostUSD *float64
	CreatedAt     time.Time
}

// BudgetPolicy configures warn and synchronous hard-stop USD ceilings for a scope.
type BudgetPolicy struct {
	ID           string  `json:"id"`
	Scope        string  `json:"scope"`                // project | unit | session | account
	ScopeID      string  `json:"scope_id"`             // projectID | projectID:unitUID | sessionID | accountID
	ProjectID    string  `json:"project_id,omitempty"` // owning project (empty for global account scope)
	UnitUID      string  `json:"unit_uid,omitempty"`   // convenience field when scope == unit
	Period       string  `json:"period"`               // daily | monthly | total
	USDWarn      float64 `json:"usd_warn"`             // warning threshold (0 = disabled)
	USDHardLimit float64 `json:"usd_hard_limit"`       // synchronous hard stop (0 = disabled)
	Enabled      bool    `json:"enabled"`
	UpdatedBy    string  `json:"updated_by,omitempty"`
	UpdatedAt    string  `json:"updated_at,omitempty"`
}

// PolicyStatus combines a BudgetPolicy with its live spend and approved overrides.
type PolicyStatus struct {
	Policy            BudgetPolicy `json:"policy"`
	SpentUSD          float64      `json:"spent_usd"`
	ApprovedDeltaUSD  float64      `json:"approved_delta_usd,omitempty"`
	UnlimitedOverride bool         `json:"unlimited_override,omitempty"`
	EffectiveLimitUSD float64      `json:"effective_limit_usd"`
	UtilizationPct    float64      `json:"utilization_pct"`
	State             string       `json:"state"` // ok | warn | blocked
	OpenDecisionUID   string       `json:"open_decision_uid,omitempty"`
}

// EvalRequest identifies the candidate turn whose synchronous budget gates are checked.
type EvalRequest struct {
	ProjectID string
	UnitUID   string
	SessionID string
	AccountID string
	Now       time.Time
}

// BudgetEval is the synchronous pre-turn decision.
type BudgetEval struct {
	Allowed   bool           `json:"allowed"`
	Warning   bool           `json:"warning"`
	BlockedBy *PolicyStatus  `json:"blocked_by,omitempty"`
	WarnedBy  *PolicyStatus  `json:"warned_by,omitempty"`
	Evaluated []PolicyStatus `json:"evaluated,omitempty"`
}

// SummaryQuery selects an aggregation window and grouping dimension.
type SummaryQuery struct {
	ProjectID string // "" or "all" for cross-project
	UnitUID   string
	SessionID string
	Window    string // 24h | 7d | 30d | month | all
	GroupBy   string // project | unit | session | account | model
	Now       time.Time
}

// SummaryRow is one grouped ledger bucket.
type SummaryRow struct {
	Key             string  `json:"key"`
	ProjectID       string  `json:"project_id,omitempty"`
	CostUSD         float64 `json:"cost_usd"`
	ReportedUSD     float64 `json:"reported_usd"`
	EstimatedUSD    float64 `json:"estimated_usd"`
	UnpricedTokens  int64   `json:"unpriced_tokens"`
	InputTokens     int64   `json:"input_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	CacheReadTokens int64   `json:"cache_read_tokens"`
	CacheWriteToks  int64   `json:"cache_write_tokens"`
	Events          int64   `json:"events"`
}

// SummaryReport is the API response for GET /api/cost/summary.
type SummaryReport struct {
	ProjectID       string         `json:"project_id"`
	Window          string         `json:"window"`
	GroupBy         string         `json:"group_by"`
	TotalUSD        float64        `json:"total_usd"`
	ReportedUSD     float64        `json:"reported_usd"`
	EstimatedUSD    float64        `json:"estimated_usd"`
	UnpricedTokens  int64          `json:"unpriced_tokens"`
	InputTokens     int64          `json:"input_tokens"`
	OutputTokens    int64          `json:"output_tokens"`
	CacheReadTokens int64          `json:"cache_read_tokens"`
	CacheWriteToks  int64          `json:"cache_write_tokens"`
	Events          int64          `json:"events"`
	Rows            []SummaryRow   `json:"rows"`
	Policies        []PolicyStatus `json:"policies"`
	OpenOverrides   []Override     `json:"open_overrides"`
}

// UnitCostSummary is the compact cost + budget badge hydrated onto unit records.
type UnitCostSummary struct {
	UnitUID         string  `json:"unit_uid"`
	CostUSD         float64 `json:"cost_usd"`
	ReportedUSD     float64 `json:"reported_usd"`
	EstimatedUSD    float64 `json:"estimated_usd"`
	UnpricedTokens  int64   `json:"unpriced_tokens"`
	TotalTokens     int64   `json:"total_tokens"`
	PricingSource   string  `json:"pricing_source"` // reported | estimated | unpriced | mixed
	WarnUSD         float64 `json:"warn_usd,omitempty"`
	HardLimitUSD    float64 `json:"hard_limit_usd,omitempty"`
	EffectiveLimit  float64 `json:"effective_limit_usd,omitempty"`
	UtilizationPct  float64 `json:"utilization_pct,omitempty"`
	State           string  `json:"state"` // ok | warn | blocked
	OpenDecisionUID string  `json:"open_decision_uid,omitempty"`
}

// Ledger persists cost receipts, pricing overrides, budget policies, and overrides in SQLite.
type Ledger struct {
	db      *sqlitedb.DB
	path    string
	mu      sync.RWMutex
	pricing map[string]ModelPrice
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS cost_events (
	id TEXT PRIMARY KEY,
	event_key TEXT NOT NULL UNIQUE,
	project_id TEXT NOT NULL DEFAULT '',
	unit_uid TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL DEFAULT '',
	account_id TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	input_tokens INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens INTEGER NOT NULL DEFAULT 0,
	cache_write_tokens INTEGER NOT NULL DEFAULT 0,
	cost_usd REAL NOT NULL DEFAULT 0,
	pricing_source TEXT NOT NULL DEFAULT 'unpriced',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_cost_events_proj_time ON cost_events(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_cost_events_unit_time ON cost_events(project_id, unit_uid, created_at);
CREATE INDEX IF NOT EXISTS idx_cost_events_sess_time ON cost_events(session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_cost_events_acct_time ON cost_events(account_id, created_at);

CREATE TABLE IF NOT EXISTS budget_policies (
	id TEXT PRIMARY KEY,
	scope TEXT NOT NULL,
	scope_id TEXT NOT NULL,
	project_id TEXT NOT NULL DEFAULT '',
	unit_uid TEXT NOT NULL DEFAULT '',
	period TEXT NOT NULL DEFAULT 'monthly',
	usd_warn REAL NOT NULL DEFAULT 0,
	usd_hard_limit REAL NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	UNIQUE(scope, scope_id)
);
CREATE INDEX IF NOT EXISTS idx_budget_policies_proj ON budget_policies(project_id);

CREATE TABLE IF NOT EXISTS budget_overrides (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	scope TEXT NOT NULL,
	scope_id TEXT NOT NULL,
	decision_uid TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'open',
	limit_usd_at_trip REAL NOT NULL DEFAULT 0,
	spent_usd_at_trip REAL NOT NULL DEFAULT 0,
	granted_delta_usd REAL NOT NULL DEFAULT 0,
	unlimited INTEGER NOT NULL DEFAULT 0,
	paused_sessions_json TEXT NOT NULL DEFAULT '[]',
	decided_by TEXT NOT NULL DEFAULT '',
	decided_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(project_id, decision_uid)
);
CREATE INDEX IF NOT EXISTS idx_budget_overrides_scope ON budget_overrides(scope, scope_id, status);
CREATE INDEX IF NOT EXISTS idx_budget_overrides_proj ON budget_overrides(project_id, status);

CREATE TABLE IF NOT EXISTS model_pricing_overrides (
	model TEXT PRIMARY KEY,
	input_per_m REAL NOT NULL DEFAULT 0,
	output_per_m REAL NOT NULL DEFAULT 0,
	cache_read_per_m REAL NOT NULL DEFAULT 0,
	cache_write_per_m REAL NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);
`

// Open initializes (or opens) the SQLite WAL cost ledger at path.
func Open(path string) (*Ledger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sqlitedb.Open(path, sqlitedb.Options{Journal: "WAL", Readers: 2, BusyTimeoutMS: 10000})
	if err != nil {
		return nil, err
	}
	if err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("costledger schema: %w", err)
	}
	l := &Ledger{db: db, path: path, pricing: map[string]ModelPrice{}}
	if err := l.reloadPricing(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return l, nil
}

// Close closes the underlying SQLite connections.
func (l *Ledger) Close() error {
	if l == nil || l.db == nil {
		return nil
	}
	return l.db.Close()
}

func (l *Ledger) reloadPricing(ctx context.Context) error {
	next := map[string]ModelPrice{}
	err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
		rows, err := q.QueryContext(ctx,
			`SELECT model, input_per_m, output_per_m, cache_read_per_m, cache_write_per_m FROM model_pricing_overrides`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p ModelPrice
			if err := rows.Scan(&p.Model, &p.InputPerM, &p.OutputPerM, &p.CacheReadPerM, &p.CacheWritePerM); err != nil {
				return err
			}
			p.Custom = true
			next[NormalizeModelKey(p.Model)] = p
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.pricing = next
	l.mu.Unlock()
	return nil
}

func (l *Ledger) pricingSnapshot() map[string]ModelPrice {
	l.mu.RLock()
	defer l.mu.RUnlock()
	cp := make(map[string]ModelPrice, len(l.pricing))
	for k, v := range l.pricing {
		cp[k] = v
	}
	return cp
}

// Pricing returns the merged pricing table (defaults + custom overrides).
func (l *Ledger) Pricing() []ModelPrice { return MergedPricing(l.pricingSnapshot()) }

// SetModelPrice inserts or updates a custom model pricing override.
func (l *Ledger) SetModelPrice(ctx context.Context, p ModelPrice) (ModelPrice, error) {
	key := NormalizeModelKey(p.Model)
	if key == "" {
		return ModelPrice{}, errors.New("model is required")
	}
	if p.InputPerM < 0 || p.OutputPerM < 0 || p.CacheReadPerM < 0 || p.CacheWritePerM < 0 {
		return ModelPrice{}, errors.New("pricing rates must be non-negative")
	}
	now := clock.Now().UTC().Format(time.RFC3339Nano)
	err := l.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`INSERT INTO model_pricing_overrides(model, input_per_m, output_per_m, cache_read_per_m, cache_write_per_m, updated_at)
			 VALUES(?,?,?,?,?,?)
			 ON CONFLICT(model) DO UPDATE SET
			   input_per_m=excluded.input_per_m, output_per_m=excluded.output_per_m,
			   cache_read_per_m=excluded.cache_read_per_m, cache_write_per_m=excluded.cache_write_per_m,
			   updated_at=excluded.updated_at`,
			key, p.InputPerM, p.OutputPerM, p.CacheReadPerM, p.CacheWritePerM, now)
		return err
	}, nil)
	if err != nil {
		return ModelPrice{}, err
	}
	p.Model, p.Custom = key, true
	l.mu.Lock()
	l.pricing[key] = p
	l.mu.Unlock()
	return p, nil
}

// DeleteModelPrice removes a custom pricing override (reverting to default if any).
func (l *Ledger) DeleteModelPrice(ctx context.Context, model string) error {
	key := NormalizeModelKey(model)
	if key == "" {
		return errors.New("model is required")
	}
	err := l.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, `DELETE FROM model_pricing_overrides WHERE model = ?`, key)
		return err
	}, nil)
	if err != nil {
		return err
	}
	l.mu.Lock()
	delete(l.pricing, key)
	l.mu.Unlock()
	return nil
}

// RecordUsage persists one idempotent usage & USD cost receipt.
func (l *Ledger) RecordUsage(ctx context.Context, ev UsageEvent) (recorded bool, costUSD float64, source string, err error) {
	if l == nil || l.db == nil {
		return false, 0, SourceUnpriced, nil
	}
	if ev.InputTokens <= 0 && ev.OutputTokens <= 0 && ev.CacheRead <= 0 && ev.CacheWrite <= 0 && (ev.NativeCostUSD == nil || *ev.NativeCostUSD <= 0) {
		return false, 0, SourceUnpriced, nil
	}
	costUSD, source, _ = EstimateCost(ev.Model, ev.InputTokens, ev.OutputTokens, ev.CacheRead, ev.CacheWrite, ev.NativeCostUSD, l.pricingSnapshot())
	at := ev.CreatedAt
	if at.IsZero() {
		at = clock.Now().UTC()
	} else {
		at = at.UTC()
	}
	key := strings.TrimSpace(ev.EventKey)
	if key == "" {
		key = "ce_" + rnd.Hex("cost-event", 8)
	}
	id := "ce_" + rnd.Hex("cost-id", 6)
	err = l.db.Write(ctx, func(q sqlitedb.Querier) error {
		res, err := q.ExecContext(ctx,
			`INSERT OR IGNORE INTO cost_events(
				id, event_key, project_id, unit_uid, session_id, account_id, model,
				input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
				cost_usd, pricing_source, created_at
			) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, key, strings.TrimSpace(ev.ProjectID), strings.TrimSpace(ev.UnitUID),
			strings.TrimSpace(ev.SessionID), strings.TrimSpace(ev.AccountID),
			NormalizeModelKey(ev.Model), ev.InputTokens, ev.OutputTokens, ev.CacheRead, ev.CacheWrite,
			costUSD, source, at.Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		recorded = n > 0
		return nil
	}, nil)
	return recorded, costUSD, source, err
}

// ScopeIDForUnit formats the canonical scope_id for a unit-scoped policy.
func ScopeIDForUnit(projectID, unitUID string) string {
	return strings.TrimSpace(projectID) + ":" + strings.TrimSpace(unitUID)
}

func normalizePolicy(p BudgetPolicy) (BudgetPolicy, error) {
	p.Scope = strings.ToLower(strings.TrimSpace(p.Scope))
	p.ProjectID = strings.TrimSpace(p.ProjectID)
	p.UnitUID = strings.TrimSpace(p.UnitUID)
	p.ScopeID = strings.TrimSpace(p.ScopeID)
	switch p.Scope {
	case ScopeProject:
		if p.ScopeID == "" {
			p.ScopeID = p.ProjectID
		}
		if p.ProjectID == "" {
			p.ProjectID = p.ScopeID
		}
		p.UnitUID = ""
	case ScopeUnit:
		if p.UnitUID == "" && strings.Contains(p.ScopeID, ":") {
			parts := strings.SplitN(p.ScopeID, ":", 2)
			if p.ProjectID == "" {
				p.ProjectID = parts[0]
			}
			p.UnitUID = parts[1]
		}
		if p.ProjectID == "" || p.UnitUID == "" {
			return p, errors.New("unit budget policy requires project_id and unit_uid")
		}
		p.ScopeID = ScopeIDForUnit(p.ProjectID, p.UnitUID)
	case ScopeSession, ScopeAccount:
		if p.ScopeID == "" {
			return p, fmt.Errorf("%s budget policy requires scope_id", p.Scope)
		}
	default:
		return p, errors.New("scope must be project, unit, session, or account")
	}
	if p.ScopeID == "" {
		return p, errors.New("scope_id is required")
	}
	p.Period = strings.ToLower(strings.TrimSpace(p.Period))
	if p.Period == "" {
		if p.Scope == ScopeUnit || p.Scope == ScopeSession {
			p.Period = PeriodTotal
		} else {
			p.Period = PeriodMonthly
		}
	}
	if p.Period != PeriodDaily && p.Period != PeriodMonthly && p.Period != PeriodTotal {
		return p, errors.New("period must be daily, monthly, or total")
	}
	if p.USDWarn < 0 || p.USDHardLimit < 0 || math.IsNaN(p.USDWarn) || math.IsNaN(p.USDHardLimit) {
		return p, errors.New("usd thresholds must be non-negative")
	}
	if p.USDWarn > 0 && p.USDHardLimit > 0 && p.USDWarn > p.USDHardLimit {
		return p, errors.New("usd_warn cannot exceed usd_hard_limit")
	}
	p.USDWarn = RoundUSD(p.USDWarn)
	p.USDHardLimit = RoundUSD(p.USDHardLimit)
	p.ID = p.Scope + ":" + p.ScopeID
	return p, nil
}

// UpsertPolicy creates or updates a USD budget policy.
func (l *Ledger) UpsertPolicy(ctx context.Context, p BudgetPolicy) (BudgetPolicy, error) {
	norm, err := normalizePolicy(p)
	if err != nil {
		return BudgetPolicy{}, err
	}
	norm.UpdatedAt = clock.Now().UTC().Format(time.RFC3339)
	en := 0
	if norm.Enabled {
		en = 1
	}
	err = l.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`INSERT INTO budget_policies(id, scope, scope_id, project_id, unit_uid, period, usd_warn, usd_hard_limit, enabled, updated_by, updated_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?)
			 ON CONFLICT(scope, scope_id) DO UPDATE SET
			   project_id=excluded.project_id, unit_uid=excluded.unit_uid, period=excluded.period,
			   usd_warn=excluded.usd_warn, usd_hard_limit=excluded.usd_hard_limit, enabled=excluded.enabled,
			   updated_by=excluded.updated_by, updated_at=excluded.updated_at`,
			norm.ID, norm.Scope, norm.ScopeID, norm.ProjectID, norm.UnitUID, norm.Period,
			norm.USDWarn, norm.USDHardLimit, en, norm.UpdatedBy, norm.UpdatedAt)
		return err
	}, nil)
	return norm, err
}

// DeletePolicy deletes a budget policy by scope and scope_id.
func (l *Ledger) DeletePolicy(ctx context.Context, scope, scopeID string) error {
	return l.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, `DELETE FROM budget_policies WHERE scope = ? AND scope_id = ?`,
			strings.ToLower(strings.TrimSpace(scope)), strings.TrimSpace(scopeID))
		return err
	}, nil)
}

// ListPolicies lists policies for a project (or all policies when projectID is "" or "all").
func (l *Ledger) ListPolicies(ctx context.Context, projectID string) ([]BudgetPolicy, error) {
	pid := strings.TrimSpace(projectID)
	out := []BudgetPolicy{}
	err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
		var rows *sql.Rows
		var err error
		if pid == "" || pid == "all" || pid == "*" {
			rows, err = q.QueryContext(ctx,
				`SELECT id, scope, scope_id, project_id, unit_uid, period, usd_warn, usd_hard_limit, enabled, updated_by, updated_at
				 FROM budget_policies ORDER BY scope, scope_id`)
		} else {
			rows, err = q.QueryContext(ctx,
				`SELECT id, scope, scope_id, project_id, unit_uid, period, usd_warn, usd_hard_limit, enabled, updated_by, updated_at
				 FROM budget_policies WHERE project_id = ? OR scope = 'account' ORDER BY scope, scope_id`, pid)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p BudgetPolicy
			var en int
			if err := rows.Scan(&p.ID, &p.Scope, &p.ScopeID, &p.ProjectID, &p.UnitUID, &p.Period,
				&p.USDWarn, &p.USDHardLimit, &en, &p.UpdatedBy, &p.UpdatedAt); err != nil {
				return err
			}
			p.Enabled = en != 0
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

func periodCutoff(period string, now time.Time) string {
	u := now.UTC()
	switch period {
	case PeriodDaily:
		return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	case PeriodMonthly:
		return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	default:
		return ""
	}
}

func windowCutoff(window string, now time.Time) string {
	u := now.UTC()
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "24h", "1d", "daily":
		return u.Add(-24 * time.Hour).Format(time.RFC3339Nano)
	case "7d", "week":
		return u.Add(-7 * 24 * time.Hour).Format(time.RFC3339Nano)
	case "30d":
		return u.Add(-30 * 24 * time.Hour).Format(time.RFC3339Nano)
	case "month", "monthly":
		return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	default:
		return ""
	}
}

func (l *Ledger) scopeSpend(ctx context.Context, p BudgetPolicy, now time.Time) (float64, error) {
	cutoff := periodCutoff(p.Period, now)
	var query string
	var args []any
	switch p.Scope {
	case ScopeProject:
		query, args = `SELECT COALESCE(SUM(cost_usd), 0) FROM cost_events WHERE project_id = ?`, []any{p.ProjectID}
	case ScopeUnit:
		query, args = `SELECT COALESCE(SUM(cost_usd), 0) FROM cost_events WHERE project_id = ? AND unit_uid = ?`, []any{p.ProjectID, p.UnitUID}
	case ScopeSession:
		query, args = `SELECT COALESCE(SUM(cost_usd), 0) FROM cost_events WHERE session_id = ?`, []any{p.ScopeID}
	case ScopeAccount:
		query, args = `SELECT COALESCE(SUM(cost_usd), 0) FROM cost_events WHERE account_id = ?`, []any{p.ScopeID}
	default:
		return 0, nil
	}
	if cutoff != "" {
		query += ` AND created_at >= ?`
		args = append(args, cutoff)
	}
	var sum float64
	err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
		return q.QueryRowContext(ctx, query, args...).Scan(&sum)
	})
	return RoundUSD(sum), err
}

func (l *Ledger) policyStatus(ctx context.Context, p BudgetPolicy, now time.Time) (PolicyStatus, error) {
	spent, err := l.scopeSpend(ctx, p, now)
	if err != nil {
		return PolicyStatus{}, err
	}
	cutoff := periodCutoff(p.Period, now)
	delta, unlimited, openDec, err := l.overrideSummary(ctx, p.Scope, p.ScopeID, cutoff)
	if err != nil {
		return PolicyStatus{}, err
	}
	eff := p.USDHardLimit
	if eff > 0 {
		eff = RoundUSD(eff + delta)
	}
	pct := 0.0
	if eff > 0 {
		pct = math.Round((spent/eff)*1000) / 10
	} else if p.USDWarn > 0 {
		pct = math.Round((spent/p.USDWarn)*1000) / 10
	}
	state := "ok"
	if p.Enabled && eff > 0 && !unlimited && spent >= eff {
		state = "blocked"
	} else if p.Enabled && p.USDWarn > 0 && spent >= p.USDWarn {
		state = "warn"
	}
	return PolicyStatus{
		Policy: p, SpentUSD: spent, ApprovedDeltaUSD: delta, UnlimitedOverride: unlimited,
		EffectiveLimitUSD: eff, UtilizationPct: pct, State: state, OpenDecisionUID: openDec,
	}, nil
}

// EvaluateBudget synchronously checks all enabled policies matching req
// (session -> unit -> project -> account) BEFORE starting or continuing a turn.
func (l *Ledger) EvaluateBudget(ctx context.Context, req EvalRequest) (BudgetEval, error) {
	res := BudgetEval{Allowed: true}
	if l == nil || l.db == nil {
		return res, nil
	}
	now := req.Now
	if now.IsZero() {
		now = clock.Now().UTC()
	}
	type target struct{ scope, id string }
	var targets []target
	if s := strings.TrimSpace(req.SessionID); s != "" {
		targets = append(targets, target{ScopeSession, s})
	}
	if p, u := strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.UnitUID); p != "" && u != "" {
		targets = append(targets, target{ScopeUnit, ScopeIDForUnit(p, u)})
	}
	if p := strings.TrimSpace(req.ProjectID); p != "" {
		targets = append(targets, target{ScopeProject, p})
	}
	if a := strings.TrimSpace(req.AccountID); a != "" {
		targets = append(targets, target{ScopeAccount, a})
	}
	for _, tgt := range targets {
		var p BudgetPolicy
		var en int
		var found bool
		err := l.db.Read(ctx, func(q sqlitedb.Querier) error {
			err := q.QueryRowContext(ctx,
				`SELECT id, scope, scope_id, project_id, unit_uid, period, usd_warn, usd_hard_limit, enabled, updated_by, updated_at
				 FROM budget_policies WHERE scope = ? AND scope_id = ?`, tgt.scope, tgt.id).
				Scan(&p.ID, &p.Scope, &p.ScopeID, &p.ProjectID, &p.UnitUID, &p.Period,
					&p.USDWarn, &p.USDHardLimit, &en, &p.UpdatedBy, &p.UpdatedAt)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err == nil {
				found = true
			}
			return err
		})
		if err != nil {
			return res, err
		}
		if !found || en == 0 {
			continue
		}
		p.Enabled = true
		st, err := l.policyStatus(ctx, p, now)
		if err != nil {
			return res, err
		}
		res.Evaluated = append(res.Evaluated, st)
		if st.State == "blocked" && res.BlockedBy == nil {
			cp := st
			res.BlockedBy = &cp
			res.Allowed = false
		}
		if (st.State == "warn" || st.State == "blocked") && res.WarnedBy == nil {
			cp := st
			res.WarnedBy = &cp
			res.Warning = true
		}
	}
	return res, nil
}
