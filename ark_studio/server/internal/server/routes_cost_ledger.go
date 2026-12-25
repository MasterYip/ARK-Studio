// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0761 / P1-1): per-project / unit / session / account / model USD
// cost ledger, synchronous pre-turn hard budget circuit breaker, and Needs-You
// budget_override creation + human-only resume flow.
//
//   GET  /api/cost/summary[?project=<id|all>&window=<24h|7d|30d|month|all>&group_by=<project|unit|session|account|model>]
//   GET  /api/cost/budgets[?project=<id|all>]
//   POST /api/cost/budgets                 {action: "upsert"|"delete", scope, scope_id, ...}
//   GET  /api/cost/pricing
//   POST /api/cost/pricing                 {action: "set"|"delete", model, input_per_m, ...}
//   POST /api/cost/overrides/{uid}/resolve {decision: "approve"|"reject", delta_usd, unlimited, note}
//   POST /api/cost/events                  record a usage/cost receipt (admin / tests)
//   GET  /api/agent/v1/cost/summary        read-only cost summary for agents

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/costledger"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	costSummaryPath      = "/api/cost/summary"
	costBudgetsPath      = "/api/cost/budgets"
	costPricingPath      = "/api/cost/pricing"
	costEventsPath       = "/api/cost/events"
	agentCostSummaryPath = "/api/agent/v1/cost/summary"
)

var reCostOverrideResolve = regexp.MustCompile(`\A/api/cost/overrides/([A-Za-z0-9_-]{2,40})/resolve\z`)

var costCacheSeq atomic.Uint64

func costCacheTag() string { return "c" + strconv.FormatUint(costCacheSeq.Load(), 10) }

func invalidateCostViews() {
	costCacheSeq.Add(1)
	invalidateBoardCache()
}

var costLedgerGoOnly = []PortedRoute{
	{"goonly:exact:" + costSummaryPath, "GET,HEAD"},
	{"goonly:exact:" + costBudgetsPath, "GET,HEAD,POST"},
	{"goonly:exact:" + costPricingPath, "GET,HEAD,POST"},
	{"goonly:exact:" + costEventsPath, "POST"},
	{"goonly:exact:" + agentCostSummaryPath, "GET,HEAD"},
	{"goonly:regex:^/api/cost/overrides/([^/]+)/resolve$", "POST"},
}

func init() {
	GoOnlyRoutes = append(GoOnlyRoutes, costLedgerGoOnly...)
	agentProjectGets[agentCostSummaryPath] = func(c *reqCtx, _ *project.Project) error { return c.costSummaryGet() }
}

func (a *App) costLedger() *costledger.Ledger {
	if a == nil {
		return nil
	}
	a.costLedgerOnce.Do(func() {
		dbPath := filepath.Join(a.Root, ".cost-ledger.sqlite3")
		l, err := costledger.Open(dbPath)
		if err == nil {
			a.CostLedger = l
		}
	})
	return a.CostLedger
}

func (a *App) closeCostLedger() {
	if a != nil && a.CostLedger != nil {
		_ = a.CostLedger.Close()
	}
}

// configureBudgetGate binds the synchronous pre-turn USD hard circuit breaker
// and real-time usage ledger sink onto App.Sessions.
func (a *App) configureBudgetGate() {
	if a == nil || a.Sessions == nil {
		return
	}
	sessions.SetUsageSink(a.Sessions, func(rep sessions.UsageReport) {
		l := a.costLedger()
		if l == nil {
			return
		}
		_, _, _, _ = l.RecordUsage(context.Background(), costledger.UsageEvent{
			EventKey:      rep.EventKey,
			ProjectID:     rep.ProjectID,
			UnitUID:       rep.UnitUID,
			SessionID:     rep.SessionID,
			AccountID:     rep.AccountID,
			Model:         rep.Model,
			InputTokens:   rep.InputTokens,
			OutputTokens:  rep.OutputTokens,
			CacheRead:     rep.CacheRead,
			CacheWrite:    rep.CacheWrite,
			NativeCostUSD: rep.NativeCostUSD,
			CreatedAt:     rep.At,
		})
		invalidateCostViews()
	})
	sessions.SetPreTurnGate(a.Sessions, func(req sessions.PreTurnRequest) *sessions.PreTurnDenied {
		return a.checkTurnBudgetSync(context.Background(), req)
	})
}

// checkTurnBudgetSync runs synchronously BEFORE any turn starts/continues/steers
// or any heartbeat wakes a session. When a hard USD cap is exceeded, it
// idempotently creates an open Needs-You budget_override decision unit and
// returns a *sessions.PreTurnDenied that blocks execution 100% synchronously.
func (a *App) checkTurnBudgetSync(ctx context.Context, req sessions.PreTurnRequest) *sessions.PreTurnDenied {
	l := a.costLedger()
	if l == nil {
		return nil
	}
	now := clock.Now().UTC()
	eval, err := l.EvaluateBudget(ctx, costledger.EvalRequest{
		ProjectID: req.ProjectID,
		UnitUID:   req.UnitUID,
		SessionID: req.SessionID,
		AccountID: req.AccountID,
		Now:       now,
	})
	if err != nil || eval.Allowed || eval.BlockedBy == nil {
		return nil
	}
	hit := eval.BlockedBy
	decUID := hit.OpenDecisionUID
	projID := hit.Policy.ProjectID
	if projID == "" {
		projID = req.ProjectID
	}
	if decUID != "" {
		if req.SessionID != "" {
			_, _ = l.AttachPausedSession(ctx, projID, decUID, req.SessionID)
		}
	} else if projID != "" {
		if created, err := a.ensureBudgetOverrideDecision(ctx, projID, req, *hit); err == nil && created != "" {
			decUID = created
		}
	}
	msg := fmt.Sprintf("USD hard budget limit reached for %s (%s): $%.4f / $%.4f.",
		hit.Policy.Scope, hit.Policy.ScopeID, hit.SpentUSD, hit.EffectiveLimitUSD)
	if decUID != "" {
		msg += fmt.Sprintf(" Session paused; approve %s in Needs You to resume.", decUID)
	}
	return &sessions.PreTurnDenied{
		Scope:       hit.Policy.Scope,
		ScopeID:     hit.Policy.ScopeID,
		SpentUSD:    hit.SpentUSD,
		LimitUSD:    hit.EffectiveLimitUSD,
		DecisionUID: decUID,
		Message:     msg,
	}
}

func (a *App) ensureBudgetOverrideDecision(ctx context.Context, projectID string, req sessions.PreTurnRequest, hit costledger.PolicyStatus) (string, error) {
	l := a.costLedger()
	if l == nil {
		return "", nil
	}
	a.budgetOverrideMu.Lock()
	defer a.budgetOverrideMu.Unlock()
	if existing, err := l.OpenOverrideForScope(ctx, hit.Policy.Scope, hit.Policy.ScopeID); err == nil && existing != nil {
		if req.SessionID != "" {
			_, _ = l.AttachPausedSession(ctx, existing.ProjectID, existing.DecisionUID, req.SessionID)
		}
		return existing.DecisionUID, nil
	}
	p := a.nudgeProject(ctx, projectID)
	if p == nil {
		if cur, cerr := (&reqCtx{app: a, ctx: ctx}).currentProject(); cerr == nil && cur != nil && cur.ID() == projectID {
			p = cur
		}
	}
	if p == nil || p.Store.Archived() {
		return "", nil
	}
	// Preserve branch tags of the affected unit so the decision stays aligned with the line of work.
	tags := []any{"budget_override", "auto-approve:never"}
	unitUID := strings.TrimSpace(req.UnitUID)
	if unitUID == "" {
		unitUID = strings.TrimSpace(hit.Policy.UnitUID)
	}
	if unitUID != "" {
		if u, err := p.Store.GetUnit(ctx, unitUID); err == nil && u != nil {
			addLineTag := func(s string) {
				if strings.HasPrefix(s, "branch:") || strings.HasPrefix(s, "line:") {
					tags = append(tags, s)
				}
			}
			switch rawTags := u.Value("tags").(type) {
			case []any:
				for _, rt := range rawTags {
					addLineTag(pyjson.Str(rt))
				}
			case []string:
				for _, s := range rawTags {
					addLineTag(s)
				}
			}
		}
	}
	base := hit.EffectiveLimitUSD
	if hit.SpentUSD > base {
		base = hit.SpentUSD
	}
	cap25 := costledger.RoundUSD(base * 1.25)
	cap100 := costledger.RoundUSD(base * 2.0)
	title := fmt.Sprintf("预算超限放行审批（%s：$%.2f / $%.2f）", hit.Policy.Scope, hit.SpentUSD, hit.EffectiveLimitUSD)
	var b strings.Builder
	fmt.Fprintf(&b, "## 触发详情 {#summary}\n\n")
	fmt.Fprintf(&b, "- **预算作用域**：`%s`（`%s`，周期 `%s`）\n", hit.Policy.Scope, hit.Policy.ScopeID, hit.Policy.Period)
	fmt.Fprintf(&b, "- **当前花费 / 硬上限**：`$%.4f / $%.4f`\n", hit.SpentUSD, hit.EffectiveLimitUSD)
	if req.SessionID != "" {
		fmt.Fprintf(&b, "- **已同步暂停会话**：`%s`（新回合已被 100%% 同步阻断）\n", req.SessionID)
	}
	if unitUID != "" {
		fmt.Fprintf(&b, "- **关联任务**：[[%s]]\n", unitUID)
	}
	fmt.Fprintf(&b, "\n## Options\n\n")
	fmt.Fprintf(&b, "- Approve +25%% override (new cap $%.2f) and resume\n", cap25)
	fmt.Fprintf(&b, "- Approve +100%% override (new cap $%.2f) and resume\n", cap100)
	fmt.Fprintf(&b, "- Approve unlimited override for this period and resume\n")
	fmt.Fprintf(&b, "- Keep paused (do not increase budget)\n")

	who := a.scheduleWho(ctx, p)
	payload := pyjson.NewObject(
		"type", "decision",
		"title", title,
		"body", b.String(),
		"status", "open",
		"importance", "p1",
		"tags", tags,
		"origin", "budget_gate",
	)
	if strings.TrimSpace(req.Actor) != "" && !store.IsAgentActor(req.Actor) && who.Resolve != nil {
		if resolved, rerr := who.Resolve(req.Actor); rerr == nil && resolved != "" {
			payload.Set("assignee", resolved)
		}
	}
	decU, err := p.Store.CreateUnit(ctx, payload, "system:budget_gate", who)
	if err != nil {
		return "", err
	}
	decUID := pyjson.Str(decU.Value("uid"))
	if unitUID != "" {
		_, _ = p.Store.CreateLink(ctx, decUID, unitUID, "derived_from", "", "system:budget_gate")
	}
	_, err = l.RecordOpenOverride(ctx, projectID, hit.Policy.Scope, hit.Policy.ScopeID, decUID, hit.EffectiveLimitUSD, hit.SpentUSD, req.SessionID)
	if err != nil {
		return decUID, err
	}
	invalidateCostViews()
	a.onUnitNeedsReview(p, decU, req.Actor)
	return decUID, nil
}

// budgetOverrideAnswered runs when a human answers a Needs-You decision unit
// (via POST /api/units/{uid}/comments kind="decided" or PATCH status="done").
// Agents are strictly barred from approving their own budget overrides.
func (c *reqCtx) budgetOverrideAnswered(p *project.Project, ref string, answer any) {
	if c == nil || p == nil || c.agentToken() != "" || c.token != nil || store.IsAgentActor(c.writeActor()) {
		return
	}
	if c.app.Auth() != nil && !c.projectCapsFor(p.ID()).Has(org.CapManageProject) {
		return
	}
	l := c.app.costLedger()
	if l == nil {
		return
	}
	u, err := p.Store.GetUnit(c.ctx, ref)
	if err != nil || u == nil {
		return
	}
	uid := pyjson.Str(u.Value("uid"))
	ov, err := l.OverrideByDecision(c.ctx, p.ID(), uid)
	if err != nil || ov == nil || ov.Status != costledger.OverrideOpen {
		return
	}
	actor := c.actor()
	if actor == "" {
		actor = "human"
	}
	resolved, err := l.ResolveOverride(c.ctx, p.ID(), uid, pyjson.Str(answer), actor, nil, nil, false)
	if err != nil || resolved == nil {
		return
	}
	c.app.applyResolvedOverride(c.ctx, p, resolved, actor)
}

func (a *App) applyResolvedOverride(ctx context.Context, p *project.Project, ov *costledger.Override, actor string) {
	if ov == nil {
		return
	}
	var note string
	if ov.Status == costledger.OverrideApproved {
		if ov.Unlimited {
			note = fmt.Sprintf("Budget override approved (unlimited for current period) by %s; session unlocked.", actor)
		} else {
			note = fmt.Sprintf("Budget override approved (+$%.2f) by %s; session unlocked.", ov.GrantedDeltaUSD, actor)
		}
		if a.Sessions != nil {
			for _, sid := range ov.PausedSessions {
				a.Sessions.ResumeAfterBudgetOverride(sid, note)
			}
		}
	} else {
		note = fmt.Sprintf("Budget override rejected by %s; paused session(s) remain stopped.", actor)
	}
	if p != nil {
		_ = p.Store.LogActivity(ctx, actor, "budget.override."+ov.Status, nil, pyjson.NewObject(
			"decision_uid", ov.DecisionUID,
			"scope", ov.Scope,
			"scope_id", ov.ScopeID,
			"delta_usd", ov.GrantedDeltaUSD,
			"unlimited", ov.Unlimited,
			"sessions", int64(len(ov.PausedSessions)),
		))
	}
	invalidateCostViews()
}

// ------------------------------------------------------------ HTTP routes

func (c *reqCtx) resolveCostReadProject() (string, *project.Project, error) {
	rawProj := strings.TrimSpace(c.query.First("project", ""))
	if strings.EqualFold(rawProj, "all") || rawProj == "*" {
		if c.agentToken() != "" || c.token != nil {
			p, err := c.require("read")
			if err != nil {
				return "", nil, err
			}
			return p.ID(), p, nil
		}
		if c.app.Auth() != nil && c.actor() == "" {
			return "", nil, apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
		}
		return "all", nil, nil
	}
	p, err := c.require("read")
	if err != nil {
		return "", nil, err
	}
	if rawProj == "" || rawProj == p.ID() {
		return p.ID(), p, nil
	}
	if c.agentToken() != "" || c.token != nil {
		return "", nil, apiErr(403, "Project-scoped token cannot read another project's cost ledger.", "PROJECT_FORBIDDEN")
	}
	if c.app.Auth() != nil {
		if err := c.requireProjectPermission(rawProj, "read"); err != nil {
			return "", nil, err
		}
	}
	return rawProj, p, nil
}

func (c *reqCtx) costSummaryGet() error {
	l := c.app.costLedger()
	if l == nil {
		return apiErr(503, "Cost ledger is not available.", "COST_LEDGER_UNAVAILABLE")
	}
	rawProj, _, err := c.resolveCostReadProject()
	if err != nil {
		return err
	}
	rep, err := l.Summary(c.ctx, costledger.SummaryQuery{
		ProjectID: rawProj,
		UnitUID:   c.query.First("unit", ""),
		SessionID: c.query.First("session", ""),
		Window:    c.query.First("window", "30d"),
		GroupBy:   c.query.First("group_by", "unit"),
		Now:       clock.Now().UTC(),
	})
	if err != nil {
		return err
	}
	obj, _ := toPyJSON(rep).(*pyjson.Object)
	c.ok(obj)
	return nil
}

func (c *reqCtx) costBudgetsGet() error {
	l := c.app.costLedger()
	if l == nil {
		return apiErr(503, "Cost ledger is not available.", "COST_LEDGER_UNAVAILABLE")
	}
	rawProj, p, err := c.resolveCostReadProject()
	if err != nil {
		return err
	}
	canEdit := false
	if p != nil && rawProj == p.ID() {
		canEdit = c.refuseArchivedWrite(p, "write") == nil && c.hasCap(org.CapManageProject)
	}
	rep, err := l.Summary(c.ctx, costledger.SummaryQuery{ProjectID: rawProj, Window: "month", GroupBy: "unit", Now: clock.Now().UTC()})
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject(
		"project_id", rawProj,
		"policies", toPyJSON(rep.Policies),
		"open_overrides", toPyJSON(rep.OpenOverrides),
		"can_edit", canEdit,
	))
	return nil
}

func (c *reqCtx) costBudgetsPost() error {
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	l := c.app.costLedger()
	if l == nil {
		return apiErr(503, "Cost ledger is not available.", "COST_LEDGER_UNAVAILABLE")
	}
	action := strings.ToLower(optStr(c.body, "action"))
	if action == "" {
		action = "upsert"
	}
	switch action {
	case "delete":
		scope := strings.ToLower(optStr(c.body, "scope"))
		scopeID := optStr(c.body, "scope_id")
		if scope == costledger.ScopeProject {
			if scopeID != "" && scopeID != p.ID() {
				return apiErr(403, "Cannot delete budget policy belonging to another project.", "PROJECT_FORBIDDEN")
			}
			scopeID = p.ID()
		}
		if scope == costledger.ScopeUnit {
			if scopeID == "" {
				if uid := optStr(c.body, "unit_uid"); uid != "" {
					scopeID = costledger.ScopeIDForUnit(p.ID(), uid)
				}
			} else if !strings.HasPrefix(scopeID, p.ID()+":") {
				return apiErr(403, "Cannot delete unit budget policy belonging to another project.", "PROJECT_FORBIDDEN")
			}
		}
		if err := l.DeletePolicy(c.ctx, scope, scopeID); err != nil {
			return apiErr(400, err.Error(), "BUDGET_POLICY_INVALID")
		}
		_ = p.Store.LogActivity(c.ctx, c.writeActor(), "budget.policy.delete", nil, pyjson.NewObject("scope", scope, "scope_id", scopeID))
	case "upsert":
		var pol costledger.BudgetPolicy
		raw := pyjson.Dumps(c.body)
		if err := json.Unmarshal(raw, &pol); err != nil {
			return apiErr(400, "invalid budget policy: "+err.Error(), "BUDGET_POLICY_INVALID")
		}
		pol.Scope = strings.ToLower(strings.TrimSpace(pol.Scope))
		if pol.Scope != costledger.ScopeAccount {
			if pol.ProjectID != "" && pol.ProjectID != p.ID() {
				return apiErr(403, "Cannot modify budget policy for another project.", "PROJECT_FORBIDDEN")
			}
			pol.ProjectID = p.ID()
			if pol.Scope == costledger.ScopeProject {
				if pol.ScopeID != "" && pol.ScopeID != p.ID() {
					return apiErr(403, "Cannot modify budget policy for another project.", "PROJECT_FORBIDDEN")
				}
				pol.ScopeID = p.ID()
			} else if pol.Scope == costledger.ScopeUnit && strings.Contains(pol.ScopeID, ":") && !strings.HasPrefix(pol.ScopeID, p.ID()+":") {
				return apiErr(403, "Cannot modify unit budget policy for another project.", "PROJECT_FORBIDDEN")
			}
		}
		if !c.body.Has("enabled") {
			pol.Enabled = true
		}
		pol.UpdatedBy = c.actor()
		saved, err := l.UpsertPolicy(c.ctx, pol)
		if err != nil {
			return apiErr(400, err.Error(), "BUDGET_POLICY_INVALID")
		}
		_ = p.Store.LogActivity(c.ctx, c.writeActor(), "budget.policy.save", nil, pyjson.NewObject(
			"id", saved.ID, "scope", saved.Scope, "usd_warn", saved.USDWarn, "usd_hard_limit", saved.USDHardLimit, "enabled", saved.Enabled))
	default:
		return apiErr(400, `action must be "upsert" or "delete"`, "BUDGET_POLICY_INVALID")
	}
	invalidateCostViews()
	return c.costBudgetsGet()
}

func (c *reqCtx) costPricingGet() error {
	if _, err := c.require("read"); err != nil {
		return err
	}
	l := c.app.costLedger()
	if l == nil {
		return apiErr(503, "Cost ledger is not available.", "COST_LEDGER_UNAVAILABLE")
	}
	c.ok(pyjson.NewObject("pricing", toPyJSON(l.Pricing())))
	return nil
}

func (c *reqCtx) costPricingPost() error {
	if _, err := c.requireManage(); err != nil {
		return err
	}
	if admin, err := c.gpuAdmin(); err != nil {
		return err
	} else if !admin {
		return apiErr(403, "Only server or organization admins may edit global model pricing.", "ADMIN_REQUIRED")
	}
	l := c.app.costLedger()
	if l == nil {
		return apiErr(503, "Cost ledger is not available.", "COST_LEDGER_UNAVAILABLE")
	}
	action := strings.ToLower(optStr(c.body, "action"))
	if action == "delete" {
		if err := l.DeleteModelPrice(c.ctx, optStr(c.body, "model")); err != nil {
			return apiErr(400, err.Error(), "PRICING_INVALID")
		}
	} else {
		var mp costledger.ModelPrice
		if err := json.Unmarshal(pyjson.Dumps(c.body), &mp); err != nil {
			return apiErr(400, err.Error(), "PRICING_INVALID")
		}
		if _, err := l.SetModelPrice(c.ctx, mp); err != nil {
			return apiErr(400, err.Error(), "PRICING_INVALID")
		}
	}
	c.ok(pyjson.NewObject("pricing", toPyJSON(l.Pricing())))
	return nil
}

func (c *reqCtx) costEventsPost() error {
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	l := c.app.costLedger()
	if l == nil {
		return apiErr(503, "Cost ledger is not available.", "COST_LEDGER_UNAVAILABLE")
	}
	var native *float64
	if v, ok := c.body.Get("native_cost_usd"); ok && v != nil {
		if f, ok := asFloat(v); ok {
			native = &f
		}
	}
	if reqProj := optStr(c.body, "project_id"); reqProj != "" && reqProj != p.ID() {
		return apiErr(403, "Cannot record cost events for another project.", "PROJECT_FORBIDDEN")
	}
	ev := costledger.UsageEvent{
		EventKey:      optStr(c.body, "event_key"),
		ProjectID:     p.ID(),
		UnitUID:       optStr(c.body, "unit_uid"),
		SessionID:     optStr(c.body, "session_id"),
		AccountID:     optStr(c.body, "account_id"),
		Model:         optStr(c.body, "model"),
		InputTokens:   int64Of(c.body.Value("input_tokens")),
		OutputTokens:  int64Of(c.body.Value("output_tokens")),
		CacheRead:     int64Of(c.body.Value("cache_read_tokens")),
		CacheWrite:    int64Of(c.body.Value("cache_write_tokens")),
		NativeCostUSD: native,
		CreatedAt:     clock.Now().UTC(),
	}
	rec, usd, src, err := l.RecordUsage(c.ctx, ev)
	if err != nil {
		return err
	}
	invalidateCostViews()
	c.ok(pyjson.NewObject("recorded", rec, "cost_usd", usd, "pricing_source", src))
	return nil
}

func (c *reqCtx) costOverrideResolvePost(m []string) error {
	// Strictly human-only: agent tokens cannot approve their own budget overrides.
	if c.agentToken() != "" || c.token != nil || store.IsAgentActor(c.writeActor()) {
		return apiErr(403, "Only a human reviewer may approve or reject a budget override.", "BUDGET_OVERRIDE_HUMAN_ONLY")
	}
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	l := c.app.costLedger()
	if l == nil {
		return apiErr(503, "Cost ledger is not available.", "COST_LEDGER_UNAVAILABLE")
	}
	decUID := m[1]
	decision := strings.ToLower(optStr(c.body, "decision"))
	reject := decision == "reject" || decision == "deny"
	var deltaPtr *float64
	if v, ok := c.body.Get("delta_usd"); ok && v != nil {
		if f, ok := asFloat(v); ok && f > 0 {
			deltaPtr = &f
		}
	}
	var unlimPtr *bool
	if v, ok := c.body.Get("unlimited"); ok && v != nil {
		b := pyjson.Truthy(v)
		unlimPtr = &b
	}
	note := optStr(c.body, "note")
	actor := c.actor()
	if actor == "" {
		actor = "human"
	}
	ov, err := l.ResolveOverride(c.ctx, p.ID(), decUID, note, actor, deltaPtr, unlimPtr, reject)
	if err != nil {
		return err
	}
	if ov == nil {
		return apiErr(404, "No budget override found for decision "+decUID, "BUDGET_OVERRIDE_NOT_FOUND")
	}
	// Close the underlying Needs-You decision unit cleanly so it leaves Needs You.
	commentText := fmt.Sprintf("Budget override %s by %s", ov.Status, actor)
	if ov.Status == costledger.OverrideApproved {
		if ov.Unlimited {
			commentText = fmt.Sprintf("Approved unlimited override for this period (%s)", actor)
		} else {
			commentText = fmt.Sprintf("Approved +$%.2f override (%s)", ov.GrantedDeltaUSD, actor)
		}
	}
	_, _ = p.Store.AddComment(c.ctx, decUID, commentText, "decided", nil, actor, actor)
	_, _ = p.Store.UpdateUnit(c.ctx, decUID, pyjson.NewObject("status", "done"), actor, c.who(p))
	c.app.applyResolvedOverride(c.ctx, p, ov, actor)
	c.ok(pyjson.NewObject("override", toPyJSON(ov)))
	return nil
}

// annotateUnitsCosts attaches compact unit USD cost & budget summaries onto ListUnits responses.
func (c *reqCtx) annotateUnitsCosts(p *project.Project, listResp *pyjson.Object) {
	if c == nil || p == nil || listResp == nil {
		return
	}
	l := c.app.costLedger()
	if l == nil {
		return
	}
	byUID, err := l.UnitSpendMap(c.ctx, p.ID(), clock.Now().UTC())
	if err != nil || len(byUID) == 0 {
		return
	}
	setCost := func(u *pyjson.Object) {
		if u == nil {
			return
		}
		if cs, ok := byUID[pyjson.Str(u.Value("uid"))]; ok {
			u.Set("cost", toPyJSON(cs))
		}
	}
	switch items := listResp.Value("items").(type) {
	case []*pyjson.Object:
		for _, u := range items {
			setCost(u)
		}
	case []any:
		for _, raw := range items {
			if u, ok := raw.(*pyjson.Object); ok {
				setCost(u)
			}
		}
	}
}

// annotateUnitCost attaches compact USD cost & budget summary onto a single GetUnit response.
func (c *reqCtx) annotateUnitCost(p *project.Project, unit *pyjson.Object) {
	if c == nil || p == nil || unit == nil {
		return
	}
	l := c.app.costLedger()
	if l == nil {
		return
	}
	uid := pyjson.Str(unit.Value("uid"))
	if uid == "" {
		return
	}
	byUID, err := l.UnitSpendMap(c.ctx, p.ID(), clock.Now().UTC())
	if err != nil {
		return
	}
	if cs, ok := byUID[uid]; ok {
		unit.Set("cost", toPyJSON(cs))
	}
}

// attachBoardCosts embeds USD cost ledger summary & active budget statuses onto /api/me/board.
func (c *reqCtx) attachBoardCosts(body *pyjson.Object, onlyProject string, now time.Time) {
	if c == nil || body == nil {
		return
	}
	l := c.app.costLedger()
	if l == nil {
		return
	}
	pid := strings.TrimSpace(onlyProject)
	if pid == "" {
		pid = "all"
	}
	groupBy := "project"
	if pid != "all" {
		groupBy = "unit"
	}
	rep, err := l.Summary(c.ctx, costledger.SummaryQuery{
		ProjectID: pid,
		Window:    "30d",
		GroupBy:   groupBy,
		Now:       now,
	})
	if err != nil || rep == nil {
		return
	}
	body.Set("cost_summary", toPyJSON(rep))
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	}
	return 0, false
}
