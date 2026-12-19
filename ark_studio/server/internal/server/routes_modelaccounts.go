// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Model accounts (Go only, D-0064; internal/modelaccounts): more than one
// account per agent CLI (Codex, Claude Code, Gemini CLI, OpenCode, Cursor,
// DSH) on one server, chosen per session.
//
//   GET  /api/server/model-accounts                  the accounts, who they are signed in as, their use;
//                                                    the server's own setup per harness; members and projects
//   POST /api/server/model-accounts                  {label, harness, method, key_env?, base_url?, key_kind?,
//                                                    config_dir?, proxy?, models?, all_members, members,
//                                                    all_projects, projects} -> a new account
//   POST /api/server/model-accounts/settings         {proxy?, defaults?: {codex: id|"", claude: id|""}}: the
//                                                    accounts' default proxy; the server-wide default account
//                                                    per harness ("" = the server's own setup)
//   POST /api/server/model-accounts/{id}             change label, key settings or who may use it
//   POST /api/server/model-accounts/{id}/delete      remove it (and its sign-in folder)
//   POST /api/server/model-accounts/{id}/signout     remove its sign-in
//   POST /api/server/model-accounts/{id}/login       {mode: device|browser, cols, rows} -> a login terminal
//   POST /api/server/model-accounts/{id}/models      ask the account's relay for its models again
//   POST /api/server/model-accounts/{id}/personal    {owner}: make it owner's personal account (T-0586)
//   POST /api/server/model-accounts/login/{tid}/ticket|kill
//   GET  /api/server/model-accounts/login/{tid}/ws?ticket=&offset=   the login terminal's WebSocket
//   GET  /api/project/model-accounts                 the accounts I may use here and the project's defaults
//   POST /api/project/model-accounts                 {defaults: {codex: id|"server"|"", ...}} (project admin;
//                                                    "" = the server-wide default, "server" = the server's own setup)
//
// The /api/server routes are for organization admins (the person at the
// computer in local mode), never an agent, task or paired-device token.  No
// reply holds a secret: API-key accounts show the variable name and whether
// the server has it, subscription accounts the e-mail and plan the CLI
// recorded.  Adding, changing, removing, signing in or out of an account
// and starting a session with one go to the audit log.
//
// config_dir registers a folder that is already signed in (an existing
// CODEX_HOME or CLAUDE_CONFIG_DIR inside the server account's home) instead
// of a new one; ARK makes it private (0700) and never deletes it.  proxy is
// set as HTTPS_PROXY / HTTP_PROXY (NO_PROXY for this machine) for the
// account's sessions and its login ("direct" = none even when the accounts
// have a default proxy).
//
// The login terminal runs the CLI's own sign-in (`codex login
// --device-auth`, `codex login`, `claude /login`, `gemini` with
// NO_BROWSER=true, `opencode auth login`) as the server's account with
// CODEX_HOME / CLAUDE_CONFIG_DIR / GEMINI_CLI_HOME / XDG_DATA_HOME set to
// the account's folder, on the
// pseudo-terminal of the Terminal panel (routes_shells.go), so the person
// sees the link or code and types what the CLI asks for.  It does not need
// the terminal switch: it runs only that command, and ends with it.  Its
// output is watched for answers that say the account cannot be used
// (modelaccounts.ProblemOf), which the account's row then shows.
//
// Every account row carries its models (modelaccounts.ModelsPublic): the
// list its relay answered (read when first shown, on POST .../models and
// when the providers are refreshed) and the extra ones named for it.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/providers"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/workspace"
	"arkstudio/go/internal/wsock"
)

const (
	modelAccountsPath         = "/api/server/model-accounts"
	modelAccountsSettingsPath = "/api/server/model-accounts/settings"
	projectModelAccountsPath  = "/api/project/model-accounts"
	modelAccountShellPrefix   = "model-account:"
)

var (
	reModelAccount       = pyRe(`^/api/server/model-accounts/(ma_[0-9a-f]{6,20})(?:/(delete|signout|login|models|quota|personal))?$`, false)
	reModelAccountLogin  = pyRe(`^/api/server/model-accounts/login/(sh_[0-9a-f]{16})/(ticket|kill)$`, false)
	reModelAccountSocket = pyRe(`^/api/server/model-accounts/login/(sh_[0-9a-f]{16})/ws$`, false)
)

var modelAccountsGoOnly = []PortedRoute{
	{"goonly:exact:" + modelAccountsPath, "GET,HEAD,POST"},
	{"goonly:exact:" + modelAccountsSettingsPath, "POST"},
	{`goonly:regex:^/api/server/model-accounts/(ma_[0-9a-f]{6,20})(?:/(delete|signout|login|models|quota|personal))?$`, "POST"},
	{`goonly:regex:^/api/server/model-accounts/login/(sh_[0-9a-f]{16})/(ticket|kill)$`, "POST"},
	{`goonly:regex:^/api/server/model-accounts/login/(sh_[0-9a-f]{16})/ws$`, "GET"},
	{"goonly:exact:" + projectModelAccountsPath, "GET,HEAD,POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, modelAccountsGoOnly...) }

// Audit actions.
const (
	auditModelAccountAdd      = "model_account.add"
	auditModelAccountUpdate   = "model_account.update"
	auditModelAccountRemove   = "model_account.remove"
	auditModelAccountLogin    = "model_account.login"
	auditModelAccountSignout  = "model_account.signout"
	auditModelAccountDefault  = "model_account.default"
	auditModelAccountUse      = "model_account.use"
	auditModelAccountProxy    = "model_account.proxy"
	auditModelAccountSettings = "model_account.settings"
)

// modelAccountEnv reads the server's environment (tests replace it).
var modelAccountEnv = os.Getenv

func (a *App) modelAccountStore() *modelaccounts.Store {
	a.modelAccountsOnce.Do(func() {
		a.modelAccounts = &modelaccounts.Store{}
		if a.Org != nil {
			a.modelAccounts.Opts = a.Org
		}
	})
	return a.modelAccounts
}

func modelAccountErr(err error) error {
	var me *modelaccounts.Error
	if errors.As(err, &me) {
		return apiErr(me.Status, me.Message, me.Code)
	}
	return orgErr(err)
}

// canManageModelAccounts: an organization admin with sign-in; the person
// at the computer in local mode.  Never an agent, task or paired-device
// token.
func (c *reqCtx) canManageModelAccounts() error {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" || c.taskReadSession() != nil {
		return apiErr(403, "Agent and task tokens cannot manage model accounts.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return apiErr(403, "A paired device cannot manage model accounts.", "MOBILE_ADMIN_BLOCKED")
	}
	if c.app.Auth() == nil {
		if !c.trustedLocal() {
			return apiErr(403, "Only the person at this computer can manage model accounts.", "MODEL_ACCOUNTS_LOCAL_ONLY")
		}
		return nil
	}
	if c.session == nil || c.actor() == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	if err := c.app.Org.RequireOrgAdmin(c.ctx, c.actor()); err != nil {
		return orgErr(err)
	}
	return nil
}

// orgAdmin reports an organization admin or owner (everyone in local mode).
func (a *App) orgAdmin(ctx context.Context, user string) bool {
	if a.Auth() == nil {
		return true
	}
	if a.Org == nil || user == "" {
		return false
	}
	role, ok, err := a.Org.RoleFor(ctx, user)
	return err == nil && ok && org.RoleRank[role] >= org.RoleRank["admin"]
}

func (a *App) auditModelAccount(ctx context.Context, action, actor, projectID string, detail *pyjson.Object) {
	a.auditShell(ctx, action, actor, projectID, detail)
}

// ---------------------------------------------------------------- admin list

func usagePublic(u *sessions.AccountUsage) *pyjson.Object {
	if u == nil {
		u = &sessions.AccountUsage{}
	}
	var limits any
	if u.RateLimits != nil {
		limits = u.RateLimits
	}
	return pyjson.NewObject("sessions", int64(u.Sessions), "recent_sessions", int64(u.RecentSessions), "input_tokens", u.InputTokens,
		"output_tokens", u.OutputTokens, "total_tokens", u.Total, "last_used", u.LastUsed, "rate_limits", limits)
}

// accountRateLimits is the newest usage-limit snapshot of an account.
func accountRateLimits(root string, a modelaccounts.Account, u *sessions.AccountUsage) any {
	var best *pyjson.Object
	if u != nil {
		best = u.RateLimits
	}
	if a.Subscription() && a.Harness == modelaccounts.HarnessCodex && !modelaccounts.IsKeyFolder(a) { // T-0732: no ChatGPT rollouts
		if dir := modelaccounts.AccountDir(root, a); dir != "" {
			if rl := providers.CodexHomeRateLimits(dir); rl != nil &&
				(best == nil || pyjson.Str(rl.Value("at")) > pyjson.Str(best.Value("at"))) {
				best = rl
			}
		}
	}
	if best = modelaccounts.NewestQuotaLimits(best, modelaccounts.QuotaKey(a.Harness, a.ID)); best == nil {
		return nil
	}
	return best
}

// defaultSetups is the server's own (unmanaged) setup per harness: who
// its CLI is signed in as, which key variables are set (names only), and a
// problem its newest session hit.
func (c *reqCtx) defaultSetups(d modelaccounts.Data, usage map[string]*sessions.AccountUsage) []any {
	byID := map[string]*pyjson.Object{}
	if c.app.Providers != nil {
		func() {
			defer func() { _ = recover() }()
			for _, x := range objectList(c.app.Providers.Snapshot(false).Value("providers")) {
				byID[pyjson.Str(x.Value("id"))] = x
			}
		}()
	}
	out := []any{}
	for _, harness := range modelaccounts.Harnesses {
		login, _ := providers.DefaultLogin(harness, pyos.Home())
		keys := []any{}
		spec, _ := modelaccounts.SpecOf(harness)
		for _, name := range spec.SetupKeys {
			keys = append(keys, pyjson.NewObject("name", name, "set", strings.TrimSpace(modelAccountEnv(name)) != ""))
		}
		lp := login.Public().Set("kind", modelaccounts.LoginKind(harness, "", login)).Set("ready", login.SignedIn())
		var sessionProblem *modelaccounts.Problem
		if u := usage[sessions.ServerUsageKey(harness)]; u != nil {
			sessionProblem = u.Problem
		}
		item := pyjson.NewObject("harness", harness, "login", lp, "key_envs", keys,
			"config_dir", providers.DefaultConfigDir(harness, pyos.Home()),
			"problem", modelaccounts.Newest(sessionProblem, modelaccounts.NotedProblem(sessions.ServerUsageKey(harness))).Public())
		var rl *pyjson.Object
		if harness == modelaccounts.HarnessCodex {
			rl = providers.CodexHomeRateLimits(providers.CodexHome(pyos.Home()))
		} else if u := usage[sessions.ServerUsageKey(harness)]; u != nil {
			rl = u.RateLimits
		}
		if rl = modelaccounts.NewestQuotaLimits(rl, modelaccounts.QuotaKey(harness, "")); rl != nil {
			item.Set("rate_limits", rl)
		}
		hostAcct := modelaccounts.Account{
			Harness: harness, Method: modelaccounts.MethodSubscription, Host: true,
			Proxy: modelaccounts.ServerProxy(d, harness),
		}
		hostCaps := modelaccounts.QuotaCapabilities(hostAcct)
		item.Set("quota_capabilities", hostCaps.Public())
		if hostCaps.CanRefresh && login.SignedIn() {
			modelaccounts.EnsureAccountQuota(d, hostAcct, "", modelAccountEnv)
			if q, ok := modelaccounts.CachedQuota(modelaccounts.QuotaKey(harness, "")); ok {
				cool := modelaccounts.CooldownUntil(modelaccounts.QuotaKey(harness, ""))
				if qo := modelaccounts.QuotaPublicFor(hostAcct, q, true, nil, cool); qo != nil {
					item.Set("quota", qo).Set("quota_summary", qo.Value("summary"))
					if qo.Value("limits") != nil {
						item.Set("rate_limits", qo.Value("limits"))
					}
				}
			}
		}
		item.Set("proxy", modelaccounts.ServerProxy(d, harness)).Set("cooldown_until", cooldownPublic(harness, "")).
			Set("usage", usagePublic(usage[sessions.ServerUsageKey(harness)]))
		if a, ok := d.HostAccountOf(harness); ok {
			item.Set("host_account", a.ID).Set("host_scope", a.EffectiveScope())
		}
		if p := byID[harness]; p != nil {
			auth := objectOf(p.Value("auth"))
			item.Set("label", p.Value("label")).Set("installed", p.Value("installed")).
				Set("auth_state", orAny(auth.Value("state"), "unknown")).Set("auth_method", auth.Value("method")).
				Set("auth_sources", orAny(auth.Value("sources"), []any{})).Set("detail", orAny(auth.Value("detail"), ""))
		}
		out = append(out, item)
	}
	return out
}

func (c *reqCtx) modelAccountsPayload() (*pyjson.Object, error) {
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return nil, err
	}
	usage := map[string]*sessions.AccountUsage{}
	if c.app.Sessions != nil {
		usage = c.app.Sessions.AccountUsage()
	}
	root := modelaccounts.Root()
	accounts := []any{}
	for _, a := range d.Accounts {
		if a.EffectiveScope() == modelaccounts.ScopePersonal {
			continue
		}
		login := modelaccounts.LoginOf(root, a, modelAccountEnv)
		ml, ok := modelaccounts.CachedModels(a)
		if !ok {
			modelaccounts.EnsureModels(d, a, modelAccountEnv) // read in the background; shown on the next load
		}
		var sessionProblem *modelaccounts.Problem
		if u := usage[a.ID]; u != nil {
			sessionProblem = u.Problem
		}
		problem := modelaccounts.Newest(sessionProblem, modelaccounts.NotedProblem(a.ID), modelaccounts.ModelsProblem(ml))
		defaults := []any{}
		for pid, byHarness := range d.Defaults {
			if byHarness[a.Harness] == a.ID {
				defaults = append(defaults, pid)
			}
		}
		quotaVal, rateLimits, capsObj, summaryVal := accountQuotaPayload(d, a, root, usage[a.ID], login, modelAccountEnv)
		accounts = append(accounts, a.Public().Set("login", login.Public(a)).Set("signed_in", login.Ready(a)).
			Set("who", accountWho(a, login)).Set("key_hint", a.APIKeyHint).
			Set("usage", usagePublic(usage[a.ID])).
			Set("rate_limits", rateLimits).
			Set("quota", quotaVal).
			Set("quota_capabilities", capsObj).
			Set("quota_summary", summaryVal).
			Set("default_in", defaults).Set("default_in_count", int64(len(defaults))).
			Set("kind", modelaccounts.Kind(a, login)).
			Set("effective_proxy", modelaccounts.EffectiveProxy(d, a)).
			Set("models_info", modelaccounts.ModelsPublic(a, ml)).Set("problem", problem.Public()).
			Set("cooldown_until", cooldownPublic(a.Harness, a.ID)))
	}
	harnesses, info := []any{}, []any{}
	for _, h := range modelaccounts.Harnesses {
		harnesses = append(harnesses, h)
		info = append(info, modelaccounts.SpecPublic(h))
	}
	members, projects := []any{}, []any{}
	if c.app.Auth() != nil && c.app.Org != nil {
		users, err := c.app.Org.ListUsers(c.ctx)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			if !pyjson.Truthy(u.Get("disabled")) {
				members = append(members, u.Str("username"))
			}
		}
	}
	if c.app.Org != nil {
		rows, err := c.app.Org.ListProjects(c.ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			projects = append(projects, pyjson.NewObject("id", r.Str("id"), "name", r.Str("name")))
		}
	}
	mode := "server"
	if c.app.Auth() == nil {
		mode = "local"
	}
	return pyjson.NewObject("accounts", accounts, "default_setup", c.defaultSetups(d, usage), "members", members,
		"projects", projects, "harnesses", harnesses, "harness_info", info, "mode", mode, "platform", runtime.GOOS,
		"proxy", d.Proxy, "home", pyos.Home(),
		"max_accounts", int64(modelaccounts.MaxAccounts), "switching", switchingPublic(d),
		"project", c.accountsProject(d), "users", c.usersPublic()), nil
}

func (c *reqCtx) modelAccountsGet() error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	out, err := c.modelAccountsPayload()
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

func stringsFrom(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	case string:
		for _, s := range strings.Split(x, ",") {
			out = append(out, s)
		}
	}
	return out
}

// accountFromBody applies the fields present in body to a.
func accountFromBody(a modelaccounts.Account, body *pyjson.Object) modelaccounts.Account {
	str := func(key string, into *string) {
		if v, ok := body.Get(key); ok {
			*into = strings.TrimSpace(pyjson.Str(orEmpty(v)))
		}
	}
	str("label", &a.Label)
	str("key_env", &a.KeyEnv)
	str("base_url", &a.BaseURL)
	str("key_kind", &a.KeyKind)
	str("proxy", &a.Proxy)
	str("scope", &a.Scope)
	str("project_id", &a.ProjectID)
	if v, ok := body.Get("all_members"); ok {
		a.AllMembers = pyBoolArg(v)
	}
	if v, ok := body.Get("all_projects"); ok {
		a.AllProjects = pyBoolArg(v)
	}
	if v, ok := body.Get("members"); ok {
		a.Members = stringsFrom(v)
	}
	if v, ok := body.Get("projects"); ok {
		a.Projects = stringsFrom(v)
	}
	if v, ok := body.Get("models"); ok {
		a.Models = stringsFrom(v)
	}
	return accountExtrasFromBody(a, body) // budget, steer_hold (routes_modelaccounts_extras.go)
}

func accountDetail(a modelaccounts.Account) *pyjson.Object {
	return pyjson.NewObject("account", a.ID, "label", a.Label, "harness", a.Harness, "method", a.Method,
		"key_env", a.KeyEnv, "base_url", a.BaseURL, "config_dir", a.ConfigDir, "proxy", a.Proxy,
		"all_members", a.AllMembers, "members", int64(len(a.Members)),
		"all_projects", a.AllProjects, "projects", int64(len(a.Projects)))
}

func (c *reqCtx) modelAccountsCreate() error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	a := modelaccounts.Account{Harness: pyjson.Str(orEmpty(body.Value("harness"))),
		Method: pyjson.Str(orEmpty(body.Value("method"))), AllMembers: true, AllProjects: true}
	a = accountFromBody(a, body)
	a, err := modelaccounts.Normalize(a)
	if err != nil {
		return modelAccountErr(err)
	}
	if raw := strings.TrimSpace(pyjson.Str(orEmpty(body.Value("config_dir")))); raw != "" {
		if !a.Subscription() {
			return apiErr(400, "Only subscription accounts use a configuration folder.", "MODEL_ACCOUNT_DIR")
		}
		if a.ConfigDir, err = modelaccounts.CheckImportDir(raw, pyos.Home(), a.Harness); err != nil {
			return modelAccountErr(err)
		}
	}
	a.ID = modelaccounts.NewID()
	a.CreatedAt = modelaccounts.Now().Format(time.RFC3339)
	a.CreatedBy = c.actor()
	if a.Subscription() && a.ConfigDir == "" {
		if _, err := modelaccounts.EnsureDir(modelaccounts.Root(), a.ID); err != nil {
			return apiErr(500, "Could not create the account's folder: "+err.Error(), "")
		}
	}
	_, err = c.app.modelAccountStore().Update(c.ctx, c.actor(), auditModelAccountAdd, accountDetail(a), func(d *modelaccounts.Data) error {
		if len(d.Accounts) >= modelaccounts.MaxAccounts {
			return &modelaccounts.Error{Message: "This server already has the most model accounts it keeps.", Status: 409, Code: "MODEL_ACCOUNTS_FULL"}
		}
		for _, x := range d.Accounts {
			if a.ConfigDir != "" && x.ConfigDir == a.ConfigDir {
				return &modelaccounts.Error{Message: x.Label + " already uses this folder.", Status: 409, Code: "MODEL_ACCOUNT_DIR"}
			}
		}
		d.Accounts = append(d.Accounts, a)
		return nil
	})
	if err != nil {
		if a.Subscription() && a.ConfigDir == "" {
			_ = modelaccounts.RemoveDir(modelaccounts.Root(), a.ID)
		}
		return modelAccountErr(err)
	}
	return c.okModelAccount(a.ID)
}

// okModelAccount answers with one account and the whole list.
func (c *reqCtx) okModelAccount(id string) error {
	out, err := c.modelAccountsPayload()
	if err != nil {
		return err
	}
	for _, item := range objectList(out.Value("accounts")) {
		if pyjson.Str(item.Value("id")) == id {
			out.Set("account", item)
		}
	}
	c.ok(out)
	return nil
}

func (c *reqCtx) modelAccountPost(m []string) error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	id, action := m[1], m[2]
	store := c.app.modelAccountStore()
	d, err := store.Load(c.ctx)
	if err != nil {
		return err
	}
	a, ok := d.Find(id)
	if !ok {
		return apiErr(404, "That model account no longer exists.", "MODEL_ACCOUNT_NOT_FOUND")
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	root := modelaccounts.Root()
	switch action {
	case "":
		changed, err := modelaccounts.Normalize(accountFromBody(a, body))
		if err != nil {
			return modelAccountErr(err)
		}
		if _, err := store.Update(c.ctx, c.actor(), auditModelAccountUpdate, accountDetail(changed), func(d *modelaccounts.Data) error {
			for i := range d.Accounts {
				if d.Accounts[i].ID == id {
					d.Accounts[i] = changed
					return nil
				}
			}
			return &modelaccounts.Error{Message: "That model account no longer exists.", Status: 404, Code: "MODEL_ACCOUNT_NOT_FOUND"}
		}); err != nil {
			return modelAccountErr(err)
		}
		if changed.BaseURL != a.BaseURL || changed.KeyEnv != a.KeyEnv || changed.KeyKind != a.KeyKind || changed.APIKeyHint != a.APIKeyHint {
			modelaccounts.ForgetQuota(modelaccounts.QuotaKey(a.Harness, a.ID))
		}
		return c.okModelAccount(id)
	case "delete":
		if _, err := store.Update(c.ctx, c.actor(), auditModelAccountRemove, accountDetail(a), func(d *modelaccounts.Data) error {
			kept := d.Accounts[:0]
			for _, x := range d.Accounts {
				if x.ID != id {
					kept = append(kept, x)
				}
			}
			d.Accounts = kept
			d.Forget(id)
			return nil
		}); err != nil {
			return modelAccountErr(err)
		}
		c.closeLoginShells(id)
		modelaccounts.ForgetModels(id)
		modelaccounts.ForgetQuota(id)
		modelaccounts.NoteCooldown(id, time.Time{})
		modelaccounts.NoteProblem(id, nil)
		if a.ConfigDir != "" {
			// An imported folder is the admin's own: ARK only forgets it.
		} else if err := modelaccounts.RemoveDir(root, id); err != nil {
			return apiErr(500, "The account was removed, but its folder could not be deleted: "+err.Error(), "")
		}
		out, err := c.modelAccountsPayload()
		if err != nil {
			return err
		}
		c.ok(out.Set("removed", id))
		return nil
	case "signout", "login":
		if a.Host {
			return modelAccountErr(modelaccounts.ErrHostSignIn(a))
		}
		if action == "login" {
			return c.modelAccountLogin(a, body)
		}
		c.closeLoginShells(id)
		if err := modelaccounts.SignOut(root, a); err != nil {
			return apiErr(500, "Could not remove the sign-in: "+err.Error(), "")
		}
		modelaccounts.NoteProblem(id, nil)
		c.app.auditModelAccount(c.ctx, auditModelAccountSignout, c.actor(), "", accountDetail(a))
		return c.okModelAccount(id)
	case "personal":
		return c.modelAccountToPersonal(a, body)
	case "models":
		modelaccounts.RefreshModels(d, a, modelAccountEnv)
		return c.okModelAccount(id)
	case "quota":
		if !modelaccounts.QuotaCapabilities(a).CanRefresh {
			return apiErr(400, "Quota refresh is not supported for this account.", "MODEL_ACCOUNT_QUOTA")
		}
		modelaccounts.RefreshAccountQuota(d, a, root, modelAccountEnv)
		return c.okModelAccount(id)
	}
	return apiErr(404, "Unknown model account action.", "")
}

// modelAccountsSettingsPost sets the default proxy of the accounts and the
// server-wide default account per harness (each only when sent).
func (c *reqCtx) modelAccountsSettingsPost() error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	if raw, ok := body.Get("proxy"); ok {
		proxy, err := modelaccounts.CheckProxy(pyjson.Str(orEmpty(raw)), false)
		if err != nil {
			return modelAccountErr(err)
		}
		if _, err := c.app.modelAccountStore().Update(c.ctx, c.actor(), auditModelAccountProxy,
			pyjson.NewObject("proxy", proxy), func(d *modelaccounts.Data) error {
				d.Proxy = proxy
				return nil
			}); err != nil {
			return modelAccountErr(err)
		}
	}
	if _, ok := body.Get("defaults"); ok {
		return apiErr(400, "There is no server-wide default account any more: set a project default, or each member their personal default.",
			"MODEL_ACCOUNT_SERVER_DEFAULT")
	}
	for _, item := range []struct {
		key   string
		apply func(*modelaccounts.Data, *pyjson.Object) error
	}{{"switching", applySwitching}, {"server_proxies", applyServerProxies}} {
		raw, ok := body.Get(item.key)
		if !ok {
			continue
		}
		wanted, ok := raw.(*pyjson.Object)
		if !ok {
			return apiErr(400, item.key+" must be an object keyed by agent.", "")
		}
		apply := item.apply
		if _, err := c.app.modelAccountStore().Update(c.ctx, c.actor(), auditModelAccountSettings,
			pyjson.NewObject(item.key, wanted), func(d *modelaccounts.Data) error { return apply(d, wanted) }); err != nil {
			return modelAccountErr(err)
		}
	}
	if raw, ok := body.Get("host_accounts"); ok {
		if err := c.applyHostAccounts(raw); err != nil {
			return err
		}
	}
	if raw, ok := body.Get("refresh_quota"); ok {
		d, err := c.app.modelAccountStore().Load(c.ctx)
		if err != nil {
			return err
		}
		refreshServerQuota(d, pyjson.Str(orEmpty(raw)))
	}
	if raw, ok := body.Get("clear_cooldown"); ok {
		// {harness, id}: use this account again before its reset time.
		if obj, ok := raw.(*pyjson.Object); ok {
			modelaccounts.NoteCooldown(modelaccounts.CooldownKey(pyjson.Str(orEmpty(obj.Value("harness"))),
				pyjson.Str(orEmpty(obj.Value("id")))), time.Time{})
		}
	}
	return c.modelAccountsGet()
}

// accountsProject is the current project and its default accounts, for
// "set as this project's default" on the account rows (nil without one).
func (c *reqCtx) accountsProject(d modelaccounts.Data) any {
	p, err := c.currentProject()
	if err != nil || p == nil {
		return nil
	}
	defaults := pyjson.NewObject()
	for _, h := range modelaccounts.Harnesses {
		if v := d.Defaults[p.ID()][h]; v != "" {
			defaults.Set(h, v)
		}
	}
	name := p.ID()
	if summary, err := p.Summary(); err == nil {
		if n := pyjson.Str(orEmpty(summary.Value("name"))); n != "" {
			name = n
		}
	}
	return pyjson.NewObject("id", p.ID(), "name", name, "defaults", defaults)
}

// ---------------------------------------------------------------- login terminal

func (c *reqCtx) closeLoginShells(id string) {
	if c.app.Shells == nil {
		return
	}
	for _, item := range objectList(c.app.Shells.List(modelAccountShellPrefix+id, c.actor()).Value("terminals")) {
		if s := c.app.Shells.Lookup(pyjson.Str(item.Value("id"))); s != nil {
			c.app.Shells.Close(s)
		}
	}
}

// loginArgv is the program and its arguments; a Windows npm shim (.cmd)
// runs through cmd.exe.
func loginArgv(program string, args []string) []string {
	ext := strings.ToLower(filepath.Ext(program))
	if runtime.GOOS == "windows" && (ext == ".cmd" || ext == ".bat") {
		return append([]string{"cmd.exe", "/d", "/c", program}, args...)
	}
	return append([]string{program}, args...)
}

func (c *reqCtx) modelAccountLogin(a modelaccounts.Account, body *pyjson.Object) error {
	if !a.Subscription() {
		return apiErr(400, "API-key accounts do not sign in; set the key variable on the server.", "MODEL_ACCOUNT_METHOD")
	}
	if c.app.Shells == nil {
		return apiErr(503, "Terminals are not available on this server.", "")
	}
	if c.app.Auth() != nil && serverIsRoot() {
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
	mode := pyjson.Str(orEmpty(body.Value("mode")))
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return err
	}
	args, env, unset, err := modelaccounts.LoginCommand(a, dir, mode, modelaccounts.EffectiveProxy(d, a))
	if err != nil {
		return modelAccountErr(err)
	}
	c.closeLoginShells(a.ID) // one login at a time
	s, err := c.app.Shells.Create(workspace.ShellSpec{ProjectID: modelAccountShellPrefix + a.ID, Creator: c.actor(),
		Command: loginArgv(program, args), Dir: dir, Env: env, Unset: unset,
		Cols: body.Value("cols"), Rows: body.Value("rows"), Title: a.Label})
	if err != nil {
		return err
	}
	modelaccounts.NoteProblem(a.ID, nil)
	go watchLoginProblem(a.ID, s)
	c.app.auditModelAccount(c.ctx, auditModelAccountLogin, c.actor(), "", accountDetail(a).Set("mode", mode).
		Set("terminal", s.ID).Set("ip", c.clientIP()))
	ticket := c.app.shellTickets.issue(s.ID, c.actor())
	c.ok(pyjson.NewObject("terminal", s.Public(), "ticket", ticket, "expires_in", int64(shellTicketTTL/time.Second),
		"url", modelAccountsPath+"/login/"+s.ID+"/ws"))
	return nil
}

// watchLoginProblem reads a login terminal's output while it runs and
// keeps a problem it shows for the account (Gemini's "no longer supported
// for individuals", a relay's refusal).
func watchLoginProblem(id string, s *workspace.Shell) {
	var offset int64
	tail := ""
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		done := false
		select {
		case <-s.Done():
			done = true
		case <-tick.C:
		}
		for i := 0; i < 64; i++ {
			data, next, _ := s.ReadFrom(offset, 64<<10)
			if len(data) == 0 {
				break
			}
			offset = next
			tail += string(data)
			if len(tail) > 16<<10 {
				tail = tail[len(tail)-16<<10:]
			}
		}
		if p := modelaccounts.ProblemOf(tail, "login"); p != nil {
			modelaccounts.NoteProblem(id, p)
			return
		}
		if done {
			return
		}
	}
}

// refreshAccountModels asks every account's relay for its models again
// (with the providers' refresh).
func (c *reqCtx) refreshAccountModels() {
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil || len(d.Accounts) == 0 {
		return
	}
	modelaccounts.RefreshAllModels(d, modelAccountEnv)
}

// loginShell is the caller's login terminal with id.
func (c *reqCtx) loginShell(id string) (*workspace.Shell, error) {
	s := c.app.Shells.Lookup(id)
	if s == nil || !strings.HasPrefix(s.ProjectID, modelAccountShellPrefix) || !strings.EqualFold(s.Creator, c.actor()) {
		return nil, apiErr(404, "terminal not found", "")
	}
	return s, nil
}

func (c *reqCtx) modelAccountLoginPost(m []string) error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	s, err := c.loginShell(m[1])
	if err != nil {
		return err
	}
	if m[2] == "kill" {
		c.app.Shells.Close(s)
		c.ok(pyjson.NewObject("terminal", s.Public(), "closed", true))
		return nil
	}
	ticket := c.app.shellTickets.issue(s.ID, c.actor())
	c.ok(pyjson.NewObject("ticket", ticket, "expires_in", int64(shellTicketTTL/time.Second),
		"url", modelAccountsPath+"/login/"+s.ID+"/ws", "terminal", s.Public()))
	return nil
}

func (c *reqCtx) modelAccountLoginSocket(m []string) error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	ticket, ok := c.app.shellTickets.take(c.query.First("ticket", ""))
	if !c.sameOrigin() || c.header("Origin") == "" {
		return apiErr(403, "Cross-origin terminal connections are rejected", "")
	}
	if !ok || ticket.shellID != m[1] || !strings.EqualFold(ticket.actor, c.actor()) {
		return apiErr(403, "The terminal ticket is missing, used or expired. Reconnect.", "TERMINAL_TICKET")
	}
	s, err := c.loginShell(m[1])
	if err != nil {
		return err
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

// ---------------------------------------------------------------- sessions

// projectIDForAccounts is the current project's id ("" when none).
func (c *reqCtx) projectIDForAccounts() string {
	p, err := c.currentProject()
	if err != nil || p == nil {
		return ""
	}
	return p.ID()
}

// usableAccounts are the accounts user may use in projectID on harness
// ("" = every harness).
func (c *reqCtx) usableAccounts(d modelaccounts.Data, user, projectID, harness string) []modelaccounts.Account {
	return c.usableAccountsFor(d, user, projectID, harness)
}

// modelAccountLaunch is Hooks.ModelAccount.
func (c *reqCtx) modelAccountLaunch(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
	if actor == "" {
		actor = c.actor()
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return nil, err
	}
	a, ok := d.Find(id)
	if !ok {
		return nil, &modelaccounts.Error{Message: "The session's model account no longer exists. Start a new session with another account.",
			Status: 409, Code: "MODEL_ACCOUNT_NOT_FOUND"}
	}
	if a.Harness != platform {
		return nil, &modelaccounts.Error{Message: a.Label + " is an account for " + a.Harness + ", not " + platform + ".",
			Status: 400, Code: "MODEL_ACCOUNT_PLATFORM"}
	}
	if !d.AllowedFor(a, c.personalOwnerID(actor), actor, c.projectIDForAccounts(), c.app.orgAdmin(c.ctx, actor), c.app.Auth() == nil) {
		return nil, &modelaccounts.Error{Message: "You may not use the model account " + a.Label + " in this project.",
			Status: 403, Code: "MODEL_ACCOUNT_FORBIDDEN"}
	}
	if !c.projectHarnessEnabled(platform) && a.EffectiveScope() != modelaccounts.ScopePersonal {
		return nil, &modelaccounts.Error{Message: "This agent is disabled in project settings; only your personal model accounts may be used.",
			Status: 403, Code: "MODEL_ACCOUNT_PERSONAL_REQUIRED"}
	}
	// Personal accounts may only use their sealed key.  A legacy row that still
	// names a server environment variable must never reach ResolveAPIKey /
	// os.Getenv, which would hand that secret to the account's base_url (AUD-04
	// defense in depth).
	if a.EffectiveScope() == modelaccounts.ScopePersonal && strings.TrimSpace(a.KeyEnv) != "" {
		return nil, &modelaccounts.Error{Message: "This personal model account names a server environment variable, which personal accounts cannot use. Replace it with an API key.",
			Status: 409, Code: "MODEL_ACCOUNT_KEY_ENV_PERSONAL"}
	}
	return modelaccounts.LaunchFor(modelaccounts.Root(), a, modelaccounts.EffectiveProxy(d, a), isolated, modelAccountEnv)
}

// modelAccountDefault is Hooks.ModelAccountDefault.
func (c *reqCtx) modelAccountDefault(actor, platform string) string {
	return c.resolveModelAccountDefault(actor, platform)
}

// modelAccountOptions is Hooks.ModelAccountOptions.
func (c *reqCtx) modelAccountOptions(actor, platform string) ([]any, string) {
	if actor == "" {
		actor = c.actor()
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil || len(d.Accounts) == 0 {
		return nil, ""
	}
	isolated := false
	if got, err := c.app.sessionLinuxFor(c.ctx, actor); err == nil && got.Account != "" {
		isolated = true
	}
	projectEnabled := c.projectHarnessEnabled(platform)
	root := modelaccounts.Root()
	usable := c.usableAccounts(d, actor, c.projectIDForAccounts(), platform)
	var usage map[string]*sessions.AccountUsage
	for _, a := range usable {
		if a.Budget != nil && a.Budget.LimitTokens > 0 {
			if c.app.Sessions != nil {
				usage = c.app.Sessions.AccountUsage()
			}
			break
		}
	}
	out := []any{}
	firstReadyPersonal := ""
	readyPersonal := map[string]bool{}
	for _, a := range usable {
		isPersonal := a.EffectiveScope() == modelaccounts.ScopePersonal
		if !projectEnabled && !isPersonal {
			continue
		}
		var login modelaccounts.Login
		if isPersonal {
			login = personalAccountLogin(root, a)
		} else {
			login = modelaccounts.LoginOf(root, a, modelAccountEnv)
		}
		opt := a.Option(login, isolated)
		if a.Budget != nil && a.Budget.LimitTokens > 0 {
			var daily, monthly, total int64
			if u := usage[a.ID]; u != nil {
				daily, monthly, total = u.DailyTokens, u.MonthlyTokens, u.Total
			}
			modelaccounts.AttachOptionBudget(opt, a, daily, monthly, total)
		}
		out = append(out, opt)
		if isPersonal && pyjson.Truthy(opt.Value("ready")) {
			readyPersonal[a.ID] = true
			if firstReadyPersonal == "" {
				firstReadyPersonal = a.ID
			}
		}
	}
	if !projectEnabled {
		def := d.PersonalDefault(c.personalOwnerID(actor), platform)
		if !readyPersonal[def] {
			def = firstReadyPersonal
		}
		return out, def
	}
	return out, c.modelAccountDefault(actor, platform)
}

// modelAccountUsed is Hooks.OnModelAccountUse (audit).
func (c *reqCtx) modelAccountUsed(actor, sessionID, accountID, platform string) {
	c.app.auditModelAccount(c.ctx, auditModelAccountUse, actor, c.projectIDForAccounts(),
		pyjson.NewObject("account", accountID, "session", sessionID, "platform", platform))
}

// ---------------------------------------------------------------- project

func (c *reqCtx) projectModelAccountsGet() error {
	out, err := c.projectModelAccountsPayload()
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

func (c *reqCtx) projectModelAccountsPost() error {
	if err := c.rejectProjectAccountTokens(); err != nil {
		return err
	}
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	wanted, ok := body.Value("defaults").(*pyjson.Object)
	rawAccounts, hasAccounts := body.Get("accounts")
	if !hasAccounts {
		rawAccounts, hasAccounts = body.Get("project_accounts")
	}
	if !ok && (body.Value("defaults") != nil || !hasAccounts) {
		return apiErr(400, "defaults must be an object of harness to account id.", "")
	}
	if wanted == nil {
		wanted = pyjson.NewObject()
	}
	pid := p.ID()
	detail := pyjson.NewObject("project", pid, "defaults", wanted)
	if hasAccounts {
		detail.Set("accounts", rawAccounts)
	}
	if _, err := c.app.modelAccountStore().Update(c.ctx, c.actor(), auditModelAccountDefault,
		detail, func(d *modelaccounts.Data) error {
			if hasAccounts { // the server accounts added to the project (D-0391)
				if err := c.applyProjectAccounts(d, pid, rawAccounts); err != nil {
					return err
				}
			}
			if d.Defaults == nil {
				d.Defaults = map[string]map[string]string{}
			}
			byHarness := d.Defaults[pid]
			if byHarness == nil {
				byHarness = map[string]string{}
			}
			for _, h := range wanted.Keys() {
				if !modelaccounts.Supports(h) {
					return &modelaccounts.Error{Message: "This agent has no model accounts.", Status: 400, Code: "MODEL_ACCOUNT_HARNESS"}
				}
				id := strings.TrimSpace(pyjson.Str(orEmpty(wanted.Value(h))))
				if id == "" {
					delete(byHarness, h)
					continue
				}
				if id == modelaccounts.AccountServer {
					// A sign-in harness: its host entry (D-0390).
					if a, ok := d.HostAccountOf(h); ok && modelaccounts.HostHarness(h) {
						id = a.ID
					} else {
						byHarness[h] = id
						continue
					}
				}
				a, ok := d.Find(id)
				if !ok || a.Harness != h || !d.AllowedFor(a, "", "", pid, true, false) {
					return &modelaccounts.Error{Message: "That account cannot be this project's default.", Status: 400, Code: "MODEL_ACCOUNT_DEFAULT"}
				}
				byHarness[h] = id
			}
			if len(byHarness) == 0 {
				delete(d.Defaults, pid)
			} else {
				d.Defaults[pid] = byHarness
			}
			return nil
		}); err != nil {
		return modelAccountErr(err)
	}
	return c.projectModelAccountsGet()
}
