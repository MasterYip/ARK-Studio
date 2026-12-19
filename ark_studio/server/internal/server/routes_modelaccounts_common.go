// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Shared enrichment, effective-resolution, and scoped PTY login helpers used by
// the server, project-owned, and personal model-account routes (T-0590).

import (
	"os"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/providers"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/workspace"
	"arkstudio/go/internal/wsock"
)

// accountWho returns a concise, non-secret identity line for an account DTO.
func accountWho(a modelaccounts.Account, login modelaccounts.Login) string {
	if a.Subscription() || (a.Host && login.SignedIn()) {
		if login.Email != "" {
			if login.Plan != "" {
				return login.Email + " · " + login.Plan
			}
			return login.Email
		}
		if login.Organization != "" {
			return login.Organization
		}
		if login.Provider != "" {
			return login.Provider
		}
		if login.SignedIn() {
			return "Signed in"
		}
		return ""
	}
	var parts []string
	if a.APIKeyHint != "" {
		parts = append(parts, a.APIKeyHint)
	} else if a.KeyEnv != "" {
		parts = append(parts, a.KeyEnv)
	}
	if a.BaseURL != "" {
		parts = append(parts, a.BaseURL)
	}
	return strings.Join(parts, " · ")
}

// parseBudgetFromBody extracts an optional budget object from a create/update body.
func parseBudgetFromBody(body *pyjson.Object) (*modelaccounts.Budget, bool) {
	if body == nil {
		return nil, false
	}
	raw, ok := body.Get("budget")
	if !ok {
		return nil, false
	}
	if raw == nil {
		return nil, true
	}
	obj, ok := raw.(*pyjson.Object)
	if !ok || obj == nil {
		return nil, true
	}
	period := strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("period"))))
	limitF, _ := pytext.FloatValue(obj.Value("limit_tokens"))
	warnF, _ := pytext.FloatValue(obj.Value("warn_percent"))
	limit, warn := int64(limitF), int(warnF)
	if period == "" && limit <= 0 {
		return nil, true
	}
	return &modelaccounts.Budget{
		Period:      period,
		LimitTokens: limit,
		WarnPercent: warn,
	}, true
}

// accountQuotaPayload computes unified quota, rate_limits, quota_capabilities,
// and quota_summary for an account row, triggering background EnsureAccountQuota
// when supported and ready.
func accountQuotaPayload(
	d modelaccounts.Data,
	a modelaccounts.Account,
	root string,
	u *sessions.AccountUsage,
	login modelaccounts.Login,
	getenv func(string) string,
) (quotaVal any, rateLimits any, capsObj *pyjson.Object, summaryVal any) {
	caps := modelaccounts.QuotaCapabilities(a)
	capsObj = caps.Public()
	if a.EffectiveScope() == modelaccounts.ScopePersonal {
		getenv = func(string) string { return "" }
	}
	if caps.CanRefresh && login.Ready(a) {
		modelaccounts.EnsureAccountQuota(d, a, root, getenv)
	}
	key := modelaccounts.QuotaKey(a.Harness, a.ID)
	cool := modelaccounts.CooldownUntil(key)
	rateLimits = accountRateLimits(root, a, u)
	q, ok := modelaccounts.CachedQuota(key)
	if (!ok || q.Limits == nil) && rateLimits != nil {
		if rl, isObj := rateLimits.(*pyjson.Object); isObj && rl != nil && q.Credit == nil {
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
	if qo != nil {
		quotaVal = qo
		summaryVal = qo.Value("summary")
		if ql, isObj := qo.Value("limits").(*pyjson.Object); isObj && ql != nil {
			if existing, isObj2 := rateLimits.(*pyjson.Object); isObj2 && existing != nil {
				rateLimits = providers.MergeRateLimits(existing, ql)
			} else {
				rateLimits = ql
			}
		}
	} else if !cool.IsZero() {
		summaryVal = modelaccounts.SummarizeQuota(modelaccounts.Quota{}, cool).Public()
	}
	apiType := modelaccounts.Kind(a, login) == modelaccounts.KindAPIKey
	summaryVal = modelaccounts.WithRemainingNote(summaryVal, apiType, cool)
	return quotaVal, rateLimits, capsObj, summaryVal
}

// enrichAccountDTO builds the unified rich account DTO shared across server,
// project-owned, and personal model-account endpoints.
func (c *reqCtx) enrichAccountDTO(
	d modelaccounts.Data,
	a modelaccounts.Account,
	root string,
	usage map[string]*sessions.AccountUsage,
	getenv func(string) string,
	stripKeyEnv bool,
) *pyjson.Object {
	var login modelaccounts.Login
	if stripKeyEnv {
		login = personalAccountLogin(root, a)
		getenv = func(string) string { return "" }
	} else {
		login = modelaccounts.LoginOf(root, a, getenv)
	}
	ml, ok := modelaccounts.CachedModels(a)
	if !ok {
		modelaccounts.EnsureModels(d, a, getenv)
	}
	var sessionProblem *modelaccounts.Problem
	if u := usage[a.ID]; u != nil {
		sessionProblem = u.Problem
	}
	problem := modelaccounts.Newest(sessionProblem, modelaccounts.NotedProblem(a.ID), modelaccounts.ModelsProblem(ml))
	quotaVal, rateLimits, capsObj, summaryVal := accountQuotaPayload(d, a, root, usage[a.ID], login, getenv)
	item := a.Public()
	if stripKeyEnv {
		item.Set("key_env", "")
	}
	return item.
		Set("login", login.Public(a)).
		Set("signed_in", login.Ready(a)).
		Set("who", accountWho(a, login)).
		Set("key_hint", a.APIKeyHint).
		Set("usage", usagePublic(usage[a.ID])).
		Set("rate_limits", rateLimits).
		Set("quota", quotaVal).
		Set("quota_capabilities", capsObj).
		Set("quota_summary", summaryVal).
		Set("kind", modelaccounts.Kind(a, login)).
		Set("effective_proxy", modelaccounts.EffectiveProxy(d, a)).
		Set("models_info", modelaccounts.ModelsPublic(a, ml)).
		Set("problem", problem.Public()).
		Set("cooldown_until", cooldownPublic(a.Harness, a.ID))
}

// accountUsableInProject is like accountUsable for an explicit projectID.
func (c *reqCtx) accountUsableInProject(d modelaccounts.Data, actor, projectID, harness string, isolated bool) func(id string) bool {
	allowed := map[string]modelaccounts.Account{}
	for _, a := range c.usableAccounts(d, actor, projectID, harness) {
		allowed[a.ID] = a
	}
	root := modelaccounts.Root()
	return func(id string) bool {
		if modelaccounts.CoolingDown(modelaccounts.CooldownKey(harness, id)) {
			return false
		}
		if id == modelaccounts.AccountServer {
			return !modelaccounts.HostHarness(harness) && serverSetupReady(harness)
		}
		a, ok := allowed[id]
		if !ok || (isolated && a.Subscription() && !a.Host) {
			return false
		}
		if a.EffectiveScope() == modelaccounts.ScopePersonal {
			return personalAccountLogin(root, a).Ready(a)
		}
		return modelaccounts.LoginOf(root, a, modelAccountEnv).Ready(a)
	}
}

// peekAutoPick previews which non-server account switching.new_sessions would
// pick without mutating the round-robin cursor.
func (c *reqCtx) peekAutoPick(d modelaccounts.Data, actor, projectID, harness string, isolated bool) (modelaccounts.Account, bool) {
	p := d.SwitchFor(harness)
	if p.NewSessions == "" {
		return modelaccounts.Account{}, false
	}
	candidates := d.Candidates(harness)
	anyUsable := c.accountUsableInProject(d, actor, projectID, harness, isolated)
	usable := func(id string) bool {
		if id == modelaccounts.AccountServer {
			return false
		}
		if a, ok := d.Find(id); !ok || a.EffectiveScope() == modelaccounts.ScopeServer {
			return false
		}
		return anyUsable(id)
	}
	usable = modelaccounts.PreferHealthyCandidates(harness, candidates, usable, p.AvoidLowQuota, modelaccounts.EffectiveLowQuotaThreshold(p))
	var pickedID string
	switch p.NewSessions {
	case modelaccounts.PickLeastUsed:
		usage := map[string]int64{}
		if c.app.Sessions != nil {
			for id, u := range c.app.Sessions.AccountUsage() {
				usage[id] = u.Total
			}
		}
		pickedID = modelaccounts.PickLeastUsedOf(candidates, usable, func(id string) int64 { return usage[id] })
	case modelaccounts.PickRoundRobin:
		for _, id := range candidates {
			if usable(id) {
				pickedID = id
				break
			}
		}
	}
	if pickedID == "" {
		return modelaccounts.Account{}, false
	}
	return d.Find(pickedID)
}

// effectiveResolutionPublic computes harness -> {account_id, label, scope, reason}
// mirroring session launch resolution for actor in projectID.
func (c *reqCtx) effectiveResolutionPublic(d modelaccounts.Data, actor, projectID string) *pyjson.Object {
	if actor == "" {
		actor = c.actor()
	}
	ownerID := c.personalOwnerID(actor)
	local := c.app.Auth() == nil
	isolated := false
	if got, err := c.app.sessionLinuxFor(c.ctx, actor); err == nil && got.Account != "" {
		isolated = true
	}
	res := func(id, label, scope, reason string) *pyjson.Object {
		return pyjson.NewObject("account_id", id, "label", label, "scope", scope, "reason", reason)
	}
	out := pyjson.NewObject()
	for _, h := range modelaccounts.Harnesses {
		usable := c.usableAccounts(d, actor, projectID, h)
		byID := map[string]modelaccounts.Account{}
		for _, a := range usable {
			byID[a.ID] = a
		}
		id, reason := d.ResolveDefaultReason(ownerID, projectID, h)
		if id == modelaccounts.AccountServer {
			if !modelaccounts.HostHarness(h) {
				out.Set(h, res("", "", modelaccounts.ScopeServer, modelaccounts.ReasonServerEnv))
				continue
			}
			if host, ok := d.HostAccountOf(h); ok {
				if a, ok := byID[host.ID]; ok {
					out.Set(h, res(a.ID, a.Label, a.EffectiveScope(), reason))
					continue
				}
			}
			id = ""
		}
		if id != "" {
			if a, ok := byID[id]; ok {
				out.Set(h, res(a.ID, a.Label, a.EffectiveScope(), reason))
				continue
			}
		}
		if a, ok := c.peekAutoPick(d, actor, projectID, h, isolated); ok {
			out.Set(h, res(a.ID, a.Label, a.EffectiveScope(), modelaccounts.ReasonAutoPick))
			continue
		}
		if !modelaccounts.HostHarness(h) {
			out.Set(h, res("", "", modelaccounts.ScopeServer, modelaccounts.ReasonServerEnv))
			continue
		}
		if isolated {
			out.Set(h, res("", "", "", modelaccounts.ReasonServerEnv))
			continue
		}
		if local {
			if host, ok := d.HostAccountOf(h); ok {
				if a, ok := byID[host.ID]; ok {
					out.Set(h, res(a.ID, a.Label, a.EffectiveScope(), modelaccounts.ReasonServerEnv))
					continue
				}
			}
			out.Set(h, res("", "", modelaccounts.ScopeServer, modelaccounts.ReasonServerEnv))
			continue
		}
		out.Set(h, res("", "", "", modelaccounts.ReasonNone))
	}
	return out
}

// ---------------------------------------------------------------- scoped login PTY

func (c *reqCtx) closeScopedLoginShells(shellProjectID string) {
	if c.app.Shells == nil || shellProjectID == "" {
		return
	}
	for _, item := range objectList(c.app.Shells.List(shellProjectID, c.actor()).Value("terminals")) {
		if s := c.app.Shells.Lookup(pyjson.Str(item.Value("id"))); s != nil {
			c.app.Shells.Close(s)
		}
	}
}

func (c *reqCtx) spawnScopedAccountLogin(
	d modelaccounts.Data,
	a modelaccounts.Account,
	body *pyjson.Object,
	shellProjectID, wsBasePath, auditAction, auditProjectID string,
) error {
	if a.Host {
		return modelAccountErr(modelaccounts.ErrHostSignIn(a))
	}
	if !a.Subscription() {
		return apiErr(400, "API-key accounts do not sign in.", "MODEL_ACCOUNT_METHOD")
	}
	if c.app.Shells == nil {
		return apiErr(503, "Terminals are not available on this server.", "")
	}
	if serverIsRoot() {
		return apiErr(403, "This server runs as root; ARK does not open a login terminal as root.", "TERMINAL_ROOT")
	}
	dir := a.ConfigDir
	if dir == "" {
		var err error
		if dir, err = modelaccounts.EnsureDir(modelaccounts.Root(), a.ID); err != nil {
			return apiErr(500, "Could not create the account's folder: "+err.Error(), "")
		}
	} else if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return apiErr(409, "The account's folder "+dir+" is missing.", "MODEL_ACCOUNT_DIR")
	}
	program := providers.ResolveProgram(modelaccounts.ProgramOf(a.Harness))
	if program == "" {
		return apiErr(409, a.Harness+" is not installed on the server.", "MODEL_ACCOUNT_CLI_MISSING")
	}
	if err := modelaccounts.PrepareLogin(a, dir); err != nil {
		return apiErr(500, "Could not prepare the account's folder: "+err.Error(), "")
	}
	if body == nil {
		body = pyjson.NewObject()
	}
	mode := pyjson.Str(orEmpty(body.Value("mode")))
	args, env, unset, err := modelaccounts.LoginCommand(a, dir, mode, modelaccounts.EffectiveProxy(d, a))
	if err != nil {
		return modelAccountErr(err)
	}
	argv := loginArgv(program, args)
	c.closeScopedLoginShells(shellProjectID)
	s, err := c.app.Shells.Create(workspace.ShellSpec{
		ProjectID: shellProjectID,
		Creator:   c.actor(),
		Command:   argv,
		Dir:       dir,
		Env:       env,
		Unset:     unset,
		Cols:      body.Value("cols"),
		Rows:      body.Value("rows"),
		Title:     a.Label,
	})
	if err != nil {
		return err
	}
	modelaccounts.NoteProblem(a.ID, nil)
	go watchLoginProblem(a.ID, s)
	c.app.auditModelAccount(c.ctx, auditAction, c.actor(), auditProjectID,
		accountDetail(a).Set("scope", a.EffectiveScope()).Set("mode", mode).Set("terminal", s.ID).Set("ip", c.clientIP()))
	ticket := c.app.shellTickets.issue(s.ID, c.actor())
	wsPath := wsBasePath + "/login/" + s.ID + "/ws"
	c.ok(pyjson.NewObject(
		"id", s.ID,
		"command", strings.Join(argv, " "),
		"terminal", s.Public(),
		"ticket", ticket,
		"expires_in", int64(shellTicketTTL/time.Second),
		"url", wsPath,
		"ws_path", wsPath,
	))
	return nil
}

func (c *reqCtx) scopedLoginShell(tid, requiredPrefix string) (*workspace.Shell, error) {
	if c.app.Shells == nil {
		return nil, apiErr(503, "Terminals are not available on this server.", "")
	}
	s := c.app.Shells.Lookup(tid)
	if s == nil || !strings.HasPrefix(s.ProjectID, requiredPrefix) || !strings.EqualFold(s.Creator, c.actor()) {
		return nil, apiErr(404, "terminal not found", "")
	}
	return s, nil
}

func (c *reqCtx) handleScopedLoginControl(tid, action, requiredPrefix, wsBasePath string) error {
	s, err := c.scopedLoginShell(tid, requiredPrefix)
	if err != nil {
		return err
	}
	if action == "kill" {
		c.app.Shells.Close(s)
		c.ok(pyjson.NewObject("id", s.ID, "terminal", s.Public(), "closed", true))
		return nil
	}
	ticket := c.app.shellTickets.issue(s.ID, c.actor())
	wsPath := wsBasePath + "/login/" + s.ID + "/ws"
	c.ok(pyjson.NewObject(
		"id", s.ID,
		"terminal", s.Public(),
		"ticket", ticket,
		"expires_in", int64(shellTicketTTL/time.Second),
		"url", wsPath,
		"ws_path", wsPath,
	))
	return nil
}

func (c *reqCtx) handleScopedLoginSocket(tid, requiredPrefix string) error {
	if !c.sameOrigin() || c.header("Origin") == "" {
		return apiErr(403, "Cross-origin terminal connections are rejected", "")
	}
	s, err := c.scopedLoginShell(tid, requiredPrefix)
	if err != nil {
		return err
	}
	ticket, ok := c.app.shellTickets.take(c.query.First("ticket", ""))
	if !ok || ticket.shellID != tid || !strings.EqualFold(ticket.actor, c.actor()) {
		return apiErr(403, "The terminal ticket is missing, used or expired. Reconnect.", "TERMINAL_TICKET")
	}
	if !wsock.IsUpgrade(c.r) {
		return apiErr(426, "a WebSocket handshake is required", "")
	}
	offset := c.qInt("offset", 0, 0, 1<<62)
	c.detachFromRequestLimits()
	conn, err := wsock.Accept(c.w, c.r)
	if err != nil {
		return nil
	}
	c.app.serveShell(conn, s, offset)
	return nil
}

// resolveProviderEnabled returns whether a provider is allowed by project
// settings (default true unless project sets enabled: false) and whether the
// user explicitly disabled it in personal settings.
func resolveProviderEnabled(projectItem, personalItem *pyjson.Object) (projectEnabled, personalDisabled bool) {
	projectEnabled = true
	if v, ok := projectItem.Get("enabled"); ok && v != nil {
		projectEnabled = pyjson.Truthy(v)
	}
	if v, ok := personalItem.Get("enabled"); ok && v != nil {
		personalDisabled = !pyjson.Truthy(v)
	}
	return projectEnabled, personalDisabled
}

// projectHarnessEnabled reports whether the current project enables platform
// (false iff project settings explicitly set agents.providers.<platform>.enabled = false).
func (c *reqCtx) projectHarnessEnabled(platform string) bool {
	if platform == "" {
		return true
	}
	projectSettings := objectOf(c.projectSummaryForSettings().Value("settings"))
	projectProviders := objectOf(objectOf(projectSettings.Value("agents")).Value("providers"))
	projectEnabled, _ := resolveProviderEnabled(objectOf(projectProviders.Value(platform)), pyjson.NewObject())
	return projectEnabled
}
