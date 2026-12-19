// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Redacted cross-project / project-scoped model account quota health summary
// (T-0634 Module 2):
//
//   GET /api/model-accounts/quota-summary[?project=<pid>]
//
// Non-blocking read of cached upstream quota snapshots, cooldowns, rollout
// limits, and local token budgets for every model account the caller is
// authorized to see (strict AUD-04 isolation: personal accounts are strictly
// owner-only and never visible to org admins; no secrets or server env hints
// are ever returned).

import (
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/sessions"
)

const modelAccountsQuotaSummaryPath = "/api/model-accounts/quota-summary"

var modelAccountsQuotaSummaryGoOnly = []PortedRoute{
	{"goonly:exact:" + modelAccountsQuotaSummaryPath, "GET,HEAD"},
}

func init() {
	GoOnlyRoutes = append(GoOnlyRoutes, modelAccountsQuotaSummaryGoOnly...)
	globalAPIPaths[modelAccountsQuotaSummaryPath] = true
	publicAuthPaths[modelAccountsQuotaSummaryPath] = true
}

func quotaHealthRank(h string) int {
	switch h {
	case modelaccounts.QuotaHealthExhausted:
		return 4
	case modelaccounts.QuotaHealthLow:
		return 3
	case modelaccounts.QuotaHealthWarn:
		return 2
	case modelaccounts.QuotaHealthOK:
		return 1
	default:
		return 0
	}
}

// authorizeQuotaSummary enforces browser session (or settings:write / admin PAT)
// and rejects anonymous callers (401), task read tokens (403), and
// session-scoped / regular agent tokens (403).
func (c *reqCtx) authorizeQuotaSummary() error {
	if c.header("X-ARK-Read-Token") != "" || c.taskReadSession() != nil || c.rejectTaskReadToken("access model account quota summary") != nil {
		return apiErr(403, "Task read tokens cannot access model account quota summary.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.token != nil {
		label := pyjson.Str(c.token.row.Get("label"))
		scope := strings.ToLower(strings.TrimSpace(pyjson.Str(c.token.row.Get("scope"))))
		if strings.HasPrefix(label, org.SessionTokenLabel) {
			return apiErr(403, "Session-scoped agent tokens cannot access model account quota summary.", "AGENT_TOKEN_FORBIDDEN")
		}
		if scope != "settings:write" && scope != "admin" {
			return apiErr(403, "Model account quota summary requires a browser session or a PAT with settings:write or admin scope.", "AGENT_TOKEN_SCOPE")
		}
	} else if secret := c.agentToken(); secret != "" || c.header("X-ARK-Agent-Token") != "" {
		if strings.HasPrefix(secret, "arka_") && c.app.Org != nil {
			row, user, ok, err := c.app.authenticatePersonalToken(c.ctx, secret)
			if err != nil {
				return err
			}
			if !ok {
				return apiErr(403, "Agent tokens cannot access model account quota summary.", "AGENT_TOKEN_FORBIDDEN")
			}
			label := pyjson.Str(row.Get("label"))
			scope := strings.ToLower(strings.TrimSpace(pyjson.Str(row.Get("scope"))))
			if strings.HasPrefix(label, org.SessionTokenLabel) {
				return apiErr(403, "Session-scoped agent tokens cannot access model account quota summary.", "AGENT_TOKEN_FORBIDDEN")
			}
			if scope != "settings:write" && scope != "admin" {
				return apiErr(403, "Model account quota summary requires a browser session or a PAT with settings:write or admin scope.", "AGENT_TOKEN_SCOPE")
			}
			c.user = pyjson.Str(user.Get("username"))
			c.token = &personalToken{row: row, user: user}
		} else {
			return apiErr(403, "Agent tokens cannot access model account quota summary.", "AGENT_TOKEN_FORBIDDEN")
		}
	}
	if c.app.Auth() != nil && c.session == nil && c.token == nil && c.mobileSession == nil && c.actor() == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	return nil
}

// collectQuotaSummaryAccounts returns the deduplicated list of accounts visible
// to actor under either project-scoped (?project=<pid>) or global MyBoard scope.
func (c *reqCtx) collectQuotaSummaryAccounts(d modelaccounts.Data, rawProj string) ([]modelaccounts.Account, string, error) {
	actor := c.actor()
	ownerID := c.personalOwnerID(actor)
	admin := c.app.orgAdmin(c.ctx, actor)
	local := c.app.Auth() == nil

	seen := map[string]bool{}
	var out []modelaccounts.Account
	add := func(a modelaccounts.Account) {
		if a.ID == "" || seen[a.ID] {
			return
		}
		seen[a.ID] = true
		out = append(out, a)
	}

	if rawProj != "" {
		p, err := c.projectByID(rawProj)
		if err != nil {
			return nil, "", err
		}
		if p == nil {
			return nil, "", apiErr(404, "Project not found.", "PROJECT_NOT_FOUND")
		}
		if !local && p.ID() != demoID {
			perm, err := c.app.Org.ProjectPermission(c.ctx, actor, p.ID())
			if err != nil {
				return nil, "", err
			}
			if perm == "" {
				return nil, "", apiErr(403, "You do not have access to that project.", "PROJECT_FORBIDDEN")
			}
		}
		if c.mobileSession != nil {
			if r := c.app.Mobile.PairingFor(c.mobileSession); r != nil && r.Source == mobile.SourceDesktop && c.mobileSession.ProjectID != p.ID() {
				return nil, "", apiErr(403, "You do not have access to that project.", "PROJECT_FORBIDDEN")
			}
		}
		pid := p.ID()
		for _, a := range c.usableAccounts(d, actor, pid, "") {
			add(a)
		}
		return out, pid, nil
	}

	// Global MyBoard: caller's own personal accounts + allowed server accounts +
	// project-scoped accounts for projects the caller can read.
	projects, _, err := c.notifyProjects()
	if err != nil {
		return nil, "", err
	}
	accessibleProjects := map[string]bool{}
	for _, p := range projects {
		accessibleProjects[p.id] = true
	}
	for _, a := range d.Accounts {
		switch a.EffectiveScope() {
		case modelaccounts.ScopePersonal:
			// AUD-04: strictly owner-only, never visible to org admins.
			if modelaccounts.AllowedFor(a, ownerID, actor, "", false, local) {
				add(a)
			}
		case modelaccounts.ScopeProject:
			if accessibleProjects[a.ProjectID] {
				add(a)
			}
		default: // ScopeServer
			if d.AllowedFor(a, ownerID, actor, "", admin, local) {
				add(a)
				continue
			}
			for _, p := range projects {
				if d.AllowedFor(a, ownerID, actor, p.id, admin, local) {
					add(a)
					break
				}
			}
		}
	}
	return out, "", nil
}

// handleModelAccountsQuotaSummary answers GET /api/model-accounts/quota-summary.
func (c *reqCtx) handleModelAccountsQuotaSummary() error {
	if err := c.authorizeQuotaSummary(); err != nil {
		return err
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return err
	}
	rawProj := ""
	if c.query != nil {
		rawProj = strings.TrimSpace(c.query.First("project", ""))
	}
	accounts, pid, err := c.collectQuotaSummaryAccounts(d, rawProj)
	if err != nil {
		return err
	}

	usage := map[string]*sessions.AccountUsage{}
	if c.app.Sessions != nil {
		usage = c.app.Sessions.AccountUsage()
	}
	root := modelaccounts.Root()

	var (
		totalCount     int64
		monitoredCount int64
		okCount        int64
		warnCount      int64
		lowCount       int64
		exhaustedCount int64
		unknownCount   int64
		coolingCount   int64
		worstHealth    = modelaccounts.QuotaHealthUnknown
		items          = []any{}
	)

	for _, a := range accounts {
		scope := a.EffectiveScope()
		var login modelaccounts.Login
		if scope == modelaccounts.ScopePersonal {
			// AUD-04: never consult server environment for personal accounts.
			login = personalAccountLogin(root, a)
		} else {
			login = modelaccounts.LoginOf(root, a, modelAccountEnv)
		}
		ready := login.Ready(a)
		caps := modelaccounts.QuotaCapabilities(a)
		key := modelaccounts.QuotaKey(a.Harness, a.ID)
		cool := modelaccounts.CooldownUntil(key)
		coolStr := ""
		if !cool.IsZero() {
			coolStr = cool.UTC().Format(time.RFC3339)
		}

		u := usage[a.ID]
		q, ok := modelaccounts.CachedQuota(key)
		if (!ok || q.Limits == nil) && q.Credit == nil {
			if rl, isObj := accountRateLimits(root, a, u).(*pyjson.Object); isObj && rl != nil {
				q.Kind = modelaccounts.QuotaKindWindow
				q.Limits = rl
				if q.Source == "" {
					q.Source = modelaccounts.QuotaSourceRollout
				}
				if q.ProbeState == "" {
					q.ProbeState = modelaccounts.ProbeStateOK
				}
				if q.At.IsZero() {
					if t, err := time.Parse(time.RFC3339Nano, pyjson.Str(rl.Value("at"))); err == nil {
						q.At = t.UTC()
					}
				}
				ok = true
			}
		}

		var budgetQuota *modelaccounts.BudgetQuota
		if a.Budget != nil && a.Budget.LimitTokens > 0 {
			var daily, monthly, total int64
			if u != nil {
				daily, monthly, total = u.DailyTokens, u.MonthlyTokens, u.Total
			}
			budgetQuota = modelaccounts.ComputeBudgetQuota(a.Budget, daily, monthly, total)
		}

		qo := modelaccounts.QuotaPublicFor(a, q, ok, budgetQuota, cool)
		var (
			health     string
			sumObj     *pyjson.Object
			probeState string
			source     string
			kind       string
			checkedAt  string
		)
		if qo != nil {
			probeState = pyjson.Str(qo.Value("probe_state"))
			source = pyjson.Str(qo.Value("source"))
			kind = pyjson.Str(qo.Value("kind"))
			checkedAt = pyjson.Str(qo.Value("checked_at"))
			if s, isObj := qo.Value("summary").(*pyjson.Object); isObj && s != nil {
				sumObj = s
				health = pyjson.Str(s.Value("health"))
			}
		}
		if sumObj == nil {
			sum := modelaccounts.SummarizeQuota(modelaccounts.Quota{}, cool)
			health = sum.Health
			sumObj = sum.Public()
		}
		if health == "" {
			health = modelaccounts.QuotaHealthUnknown
		}

		totalCount++
		// T-0740: an account counts as monitored only with a real remaining value or a cooldown.
		if show, _ := sumObj.Value("show_remaining").(bool); show || coolStr != "" {
			monitoredCount++
		}
		if coolStr != "" {
			coolingCount++
		}
		switch health {
		case modelaccounts.QuotaHealthOK:
			okCount++
		case modelaccounts.QuotaHealthWarn:
			warnCount++
		case modelaccounts.QuotaHealthLow:
			lowCount++
		case modelaccounts.QuotaHealthExhausted:
			exhaustedCount++
		default:
			unknownCount++
		}
		if quotaHealthRank(health) > quotaHealthRank(worstHealth) {
			worstHealth = health
		}

		items = append(items, pyjson.NewObject(
			"id", a.ID,
			"label", a.Label,
			"harness", a.Harness,
			"method", a.Method,
			"scope", scope,
			"project_id", a.ProjectID,
			"host", a.Host,
			"ready", ready,
			"cooldown_until", coolStr,
			"quota_capabilities", caps.Public(),
			"quota_summary", sumObj,
			"probe_state", probeState,
			"source", source,
			"kind", kind,
			"checked_at", checkedAt,
		))
	}

	summary := pyjson.NewObject(
		"total", totalCount,
		"monitored", monitoredCount,
		"ok", okCount,
		"warn", warnCount,
		"low", lowCount,
		"exhausted", exhaustedCount,
		"unknown", unknownCount,
		"cooling", coolingCount,
		"worst_health", worstHealth,
	)

	c.ok(pyjson.NewObject(
		"project", pid,
		"summary", summary,
		"accounts", items,
	))
	return nil
}
