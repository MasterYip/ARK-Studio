// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Personal coding agent model accounts (/api/personal/model-accounts, T-0527):
// global across all projects, owned strictly by the authenticated user.
//
//   GET    /api/personal/model-accounts       list caller's personal accounts, defaults, prefer_personal
//   POST   /api/personal/model-accounts       create a personal account (with sealed api_key or key_env)
//   PATCH  /api/personal/model-accounts       update personal defaults and/or prefer_personal
//   PUT    /api/personal/model-accounts       update personal defaults and/or prefer_personal
//   PATCH  /api/personal/model-accounts/{id}  update one of caller's personal accounts
//   PUT    /api/personal/model-accounts/{id}  update one of caller's personal accounts
//   DELETE /api/personal/model-accounts/{id}  delete one of caller's personal accounts
//
// Security: session-scoped agent tokens (ARK_AGENT_TOKEN / ARK_READ_TOKEN) and
// regular read/write agent tokens are strictly denied with 403. Only
// authenticated browser session cookies (or trusted local client in local mode)
// or Personal Access Tokens (PAT) explicitly scoped to "settings:write" or
// "admin" are permitted.

import (
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/sessions"
)

const personalModelAccountsPath = "/api/personal/model-accounts"

var rePersonalModelAccount = pyRe(`^/api/personal/model-accounts/(ma_[0-9a-f]{6,20})$`, false)

var personalModelAccountsGoOnly = []PortedRoute{
	{"goonly:exact:" + personalModelAccountsPath, "GET,HEAD,POST,PATCH,PUT"},
	{`goonly:regex:^/api/personal/model-accounts/(ma_[0-9a-f]{6,20})$`, "PATCH,PUT,DELETE"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, personalModelAccountsGoOnly...) }

const (
	auditPersonalModelAccountAdd     = "personal.model_account.add"
	auditPersonalModelAccountUpdate  = "personal.model_account.update"
	auditPersonalModelAccountRemove  = "personal.model_account.remove"
	auditPersonalModelAccountDefault = "personal.model_account.default"
)

func isPersonalModelAccountsPath(path string) bool {
	return path == personalModelAccountsPath || strings.HasPrefix(path, personalModelAccountsPath+"/")
}

// rejectPersonalModelAccountAgentTokens returns a 403 error before guardPublicAuth
// falls through to 401 when an agent/read token is presented on /api/personal/model-accounts.
func (c *reqCtx) rejectPersonalModelAccountAgentTokens() error {
	if !isPersonalModelAccountsPath(c.path) {
		return nil
	}
	if c.header("X-ARK-Read-Token") != "" || c.taskReadSession() != nil || c.rejectTaskReadToken("access personal model accounts") != nil {
		return apiErr(403, "Task read tokens cannot access personal model accounts.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.token != nil {
		label := pyjson.Str(c.token.row.Get("label"))
		scope := strings.ToLower(strings.TrimSpace(pyjson.Str(c.token.row.Get("scope"))))
		if strings.HasPrefix(label, org.SessionTokenLabel) {
			return apiErr(403, "Session-scoped agent tokens cannot access personal model accounts.", "AGENT_TOKEN_FORBIDDEN")
		}
		if scope != "settings:write" && scope != "admin" {
			return apiErr(403, "Personal model accounts require a browser session or a PAT with settings:write or admin scope.", "AGENT_TOKEN_SCOPE")
		}
		return nil
	}
	if c.agentToken() != "" || c.header("X-ARK-Agent-Token") != "" {
		return apiErr(403, "Agent tokens cannot access personal model accounts.", "AGENT_TOKEN_FORBIDDEN")
	}
	return nil
}

// canManagePersonalModelAccounts enforces browser session OR explicitly scoped
// PAT (settings:write / admin) and strictly denies session/read/legacy tokens.
func (c *reqCtx) canManagePersonalModelAccounts() (string, error) {
	if err := c.rejectPersonalModelAccountAgentTokens(); err != nil {
		return "", err
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return "", apiErr(403, "A paired device cannot manage personal model accounts.", "MOBILE_ADMIN_BLOCKED")
	}
	if c.token != nil {
		actor := c.actor()
		if actor == "" {
			return "", apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
		}
		return c.personalOwnerID(actor), nil
	}
	if c.app.Auth() == nil {
		if !c.trustedLocal() {
			return "", apiErr(403, "Only the person at this computer can manage personal model accounts.", "MODEL_ACCOUNTS_LOCAL_ONLY")
		}
		return c.personalOwnerID(c.actor()), nil
	}
	if c.session == nil || c.actor() == "" {
		return "", apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	return c.personalOwnerID(c.actor()), nil
}

// personalOwnerID maps a username to the stable owner user id stored on personal
// model accounts (org.LocalUsername in local mode).
func (c *reqCtx) personalOwnerID(actor string) string {
	if actor == "" {
		actor = c.actor()
	}
	if c.app.Auth() == nil {
		if actor != "" {
			return actor
		}
		return org.LocalUsername
	}
	if c.app.Org != nil && actor != "" {
		if id, err := c.app.Org.UserIDFor(c.ctx, actor); err == nil && id != "" {
			return id
		}
	}
	return actor
}

// usableAccountsFor returns every account actor may use in projectID on harness.
func (c *reqCtx) usableAccountsFor(d modelaccounts.Data, user, projectID, harness string) []modelaccounts.Account {
	admin := c.app.orgAdmin(c.ctx, user)
	local := c.app.Auth() == nil
	ownerID := c.personalOwnerID(user)
	var out []modelaccounts.Account
	for _, a := range d.Accounts {
		if (harness == "" || a.Harness == harness) && d.AllowedFor(a, ownerID, user, projectID, admin, local) {
			out = append(out, a)
		}
	}
	return out
}

// resolveModelAccountDefault resolves the default model account for actor on
// platform using unified 2-tier precedence:
// personal default (when user prefers personal) > project default > personal fallback; no server level (D-0390).
func (c *reqCtx) resolveModelAccountDefault(actor, platform string) string {
	if actor == "" {
		actor = c.actor()
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return ""
	}
	pid := c.projectIDForAccounts()
	id := d.ResolveDefault(c.personalOwnerID(actor), pid, platform)
	usable := c.usableAccounts(d, actor, pid, platform)
	if id == modelaccounts.AccountServer {
		return id // a project default naming the server's own setup (modelAccountFallback decides)
	}
	for _, a := range usable {
		if a.ID == id {
			return id
		}
	}
	return ""
}

// personalAccountFromBody applies the editable fields of a personal account
// and re-pins the security-relevant ones.  A body may not choose the scope,
// ownership, project or member/project filters of a personal account, and may
// not point it at a server environment variable: personal keys are stored
// sealed only (AUD-03, AUD-04).
func personalAccountFromBody(a modelaccounts.Account, body *pyjson.Object, ownerID string) (modelaccounts.Account, error) {
	if raw, ok := body.Get("key_env"); ok && strings.TrimSpace(pyjson.Str(orEmpty(raw))) != "" {
		return a, apiErr(400, "Personal model accounts store their key encrypted; a server environment variable cannot be used for a personal account. Send api_key instead.", "MODEL_ACCOUNT_KEY_ENV_PERSONAL")
	}
	a = accountFromBody(a, body)
	a.Scope = modelaccounts.ScopePersonal
	a.OwnerUserID = ownerID
	a.ProjectID = ""
	a.AllMembers = false
	a.Members = nil
	a.AllProjects = true
	a.Projects = nil
	a.KeyEnv = ""
	return a, nil
}

// personalAccountLogin reads a personal account's login without consulting the
// server's environment.  A legacy personal row that still names a key_env is
// therefore never "ready", so the list cannot disclose which server secrets
// exist (AUD-04 defense in depth).
func personalAccountLogin(root string, a modelaccounts.Account) modelaccounts.Login {
	login := modelaccounts.LoginOf(root, a, func(string) string { return "" })
	login.KeyEnv = ""
	return login
}

// personalResolutionProjectID picks the project used for effective_resolution
// on GET /api/personal/model-accounts: the optional ?project=<pid> query param
// (when readable by caller), else the currently open project if any.
func (c *reqCtx) personalResolutionProjectID() string {
	if c.query != nil {
		if qpid := strings.TrimSpace(c.query.First("project", "")); qpid != "" {
			if c.app.Auth() == nil {
				if p, err := c.projectByID(qpid); err == nil && p != nil {
					return p.ID()
				}
			} else if p, err := c.readableProject(qpid, c.actor()); err == nil && p != nil {
				return p.ID()
			}
			return ""
		}
	}
	return c.projectIDForAccounts()
}

func (c *reqCtx) personalModelAccountsPayload(ownerID string) (*pyjson.Object, error) {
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
		if a.EffectiveScope() != modelaccounts.ScopePersonal || a.OwnerUserID != ownerID {
			continue
		}
		item := c.enrichAccountDTO(d, a, root, usage, nil, true).
			Set("is_default", d.PersonalDefault(ownerID, a.Harness) == a.ID)
		accounts = append(accounts, item)
	}
	defaults := pyjson.NewObject()
	harnesses, info := []any{}, []any{}
	for _, h := range modelaccounts.Harnesses {
		if id := d.PersonalDefault(ownerID, h); id != "" {
			defaults.Set(h, id)
		}
		harnesses = append(harnesses, h)
		info = append(info, modelaccounts.SpecPublic(h))
	}
	pid := c.personalResolutionProjectID()
	return pyjson.NewObject(
		"accounts", accounts,
		"defaults", defaults,
		"prefer_personal", d.PrefersPersonal(ownerID),
		"effective_resolution", c.effectiveResolutionPublic(d, c.actor(), pid),
		"harnesses", harnesses,
		"harness_info", info,
		"owner_user_id", ownerID,
		"proxy", d.Proxy,
	), nil
}

func (c *reqCtx) personalModelAccountsGet() error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	out, err := c.personalModelAccountsPayload(ownerID)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

func (c *reqCtx) okPersonalModelAccount(ownerID, id string) error {
	out, err := c.personalModelAccountsPayload(ownerID)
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

func (c *reqCtx) personalModelAccountsCreate() error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	method := strings.TrimSpace(pyjson.Str(orEmpty(body.Value("method"))))
	if method == "" {
		method = modelaccounts.MethodAPIKey
	}
	a := modelaccounts.Account{
		ID:          modelaccounts.NewID(),
		Harness:     pyjson.Str(orEmpty(body.Value("harness"))),
		Method:      method,
		Scope:       modelaccounts.ScopePersonal,
		OwnerUserID: ownerID,
		CreatedAt:   modelaccounts.Now().Format(time.RFC3339),
		CreatedBy:   c.actor(),
	}
	a, err = personalAccountFromBody(a, body, ownerID)
	if err != nil {
		return err
	}
	if rawKey, ok := body.Get("api_key"); ok {
		plain := strings.TrimSpace(pyjson.Str(orEmpty(rawKey)))
		if plain != "" {
			sealed, hint, err := modelaccounts.SealAPIKey(a.ID, ownerID, plain)
			if err != nil {
				return modelAccountErr(err)
			}
			a.APIKeySealed = sealed
			a.APIKeyHint = hint
		}
	}
	a, err = modelaccounts.Normalize(a)
	if err != nil {
		return modelAccountErr(err)
	}
	if a.Subscription() {
		if _, err := modelaccounts.EnsureDir(modelaccounts.Root(), a.ID); err != nil {
			return apiErr(500, "Could not create the account's folder: "+err.Error(), "")
		}
	}
	setDefault := false
	if v, ok := body.Get("set_default"); ok {
		setDefault = pyBoolArg(v)
	}
	_, err = c.app.modelAccountStore().Update(c.ctx, c.actor(), auditPersonalModelAccountAdd,
		pyjson.NewObject("account", a.ID, "label", a.Label, "harness", a.Harness, "method", a.Method, "scope", a.Scope),
		func(d *modelaccounts.Data) error {
			if len(d.Accounts) >= modelaccounts.MaxAccounts {
				return &modelaccounts.Error{Message: "This server already has the most model accounts it keeps.", Status: 409, Code: "MODEL_ACCOUNTS_FULL"}
			}
			d.Accounts = append(d.Accounts, a)
			if setDefault {
				if d.PersonalDefaults == nil {
					d.PersonalDefaults = map[string]map[string]string{}
				}
				if d.PersonalDefaults[ownerID] == nil {
					d.PersonalDefaults[ownerID] = map[string]string{}
				}
				d.PersonalDefaults[ownerID][a.Harness] = a.ID
			}
			return nil
		})
	if err != nil {
		if a.Subscription() {
			_ = modelaccounts.RemoveDir(modelaccounts.Root(), a.ID)
		}
		return modelAccountErr(err)
	}
	return c.okPersonalModelAccount(ownerID, a.ID)
}

func (c *reqCtx) personalModelAccountsSettingsPatch() error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	_, err = c.app.modelAccountStore().Update(c.ctx, c.actor(), auditPersonalModelAccountDefault,
		pyjson.NewObject("owner_user_id", ownerID), func(d *modelaccounts.Data) error {
			if raw, ok := body.Get("prefer_personal"); ok {
				if d.PersonalPrefer == nil {
					d.PersonalPrefer = map[string]bool{}
				}
				d.PersonalPrefer[ownerID] = pyBoolArg(raw)
			}
			if raw, ok := body.Get("defaults"); ok {
				wanted, ok := raw.(*pyjson.Object)
				if !ok {
					return &modelaccounts.Error{Message: "defaults must be an object of harness to account id.", Status: 400}
				}
				if d.PersonalDefaults == nil {
					d.PersonalDefaults = map[string]map[string]string{}
				}
				byHarness := d.PersonalDefaults[ownerID]
				if byHarness == nil {
					byHarness = map[string]string{}
				}
				for _, h := range wanted.Keys() {
					if !modelaccounts.Supports(h) {
						return &modelaccounts.Error{Message: "This agent has no model accounts.", Status: 400, Code: "MODEL_ACCOUNT_HARNESS"}
					}
					id := strings.TrimSpace(pyjson.Str(orEmpty(wanted.Value(h))))
					if id == "" || id == modelaccounts.AccountServer {
						delete(byHarness, h)
						continue
					}
					a, found := d.Find(id)
					if !found || a.Harness != h || a.EffectiveScope() != modelaccounts.ScopePersonal || a.OwnerUserID != ownerID {
						return &modelaccounts.Error{Message: "That account cannot be your personal default.", Status: 400, Code: "MODEL_ACCOUNT_DEFAULT"}
					}
					byHarness[h] = id
				}
				if len(byHarness) == 0 {
					delete(d.PersonalDefaults, ownerID)
				} else {
					d.PersonalDefaults[ownerID] = byHarness
				}
			}
			return nil
		})
	if err != nil {
		return modelAccountErr(err)
	}
	return c.personalModelAccountsGet()
}

func (c *reqCtx) personalModelAccountPatch(m []string) error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	id := m[1]
	store := c.app.modelAccountStore()
	d, err := store.Load(c.ctx)
	if err != nil {
		return err
	}
	a, ok := d.Find(id)
	if !ok || a.EffectiveScope() != modelaccounts.ScopePersonal || a.OwnerUserID != ownerID {
		return apiErr(404, "That personal model account was not found.", "MODEL_ACCOUNT_NOT_FOUND")
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	updated, err := personalAccountFromBody(a, body, ownerID)
	if err != nil {
		return err
	}
	if v, ok := body.Get("clear_api_key"); ok && pyBoolArg(v) {
		updated.APIKeySealed = ""
		updated.APIKeyHint = ""
	}
	if rawKey, ok := body.Get("api_key"); ok {
		plain := strings.TrimSpace(pyjson.Str(orEmpty(rawKey)))
		if plain != "" {
			sealed, hint, err := modelaccounts.SealAPIKey(updated.ID, ownerID, plain)
			if err != nil {
				return modelAccountErr(err)
			}
			updated.APIKeySealed = sealed
			updated.APIKeyHint = hint
		}
	}
	updated, err = modelaccounts.Normalize(updated)
	if err != nil {
		return modelAccountErr(err)
	}
	hasSetDefault := false
	setDefault := false
	if v, ok := body.Get("set_default"); ok {
		hasSetDefault = true
		setDefault = pyBoolArg(v)
	}
	_, err = store.Update(c.ctx, c.actor(), auditPersonalModelAccountUpdate,
		pyjson.NewObject("account", updated.ID, "label", updated.Label, "harness", updated.Harness, "scope", updated.Scope),
		func(d *modelaccounts.Data) error {
			for i := range d.Accounts {
				if d.Accounts[i].ID == id && d.Accounts[i].EffectiveScope() == modelaccounts.ScopePersonal && d.Accounts[i].OwnerUserID == ownerID {
					d.Accounts[i] = updated
					if hasSetDefault {
						if setDefault {
							if d.PersonalDefaults == nil {
								d.PersonalDefaults = map[string]map[string]string{}
							}
							if d.PersonalDefaults[ownerID] == nil {
								d.PersonalDefaults[ownerID] = map[string]string{}
							}
							d.PersonalDefaults[ownerID][updated.Harness] = updated.ID
						} else if d.PersonalDefaults[ownerID][updated.Harness] == updated.ID {
							delete(d.PersonalDefaults[ownerID], updated.Harness)
						}
					}
					return nil
				}
			}
			return &modelaccounts.Error{Message: "That personal model account was not found.", Status: 404, Code: "MODEL_ACCOUNT_NOT_FOUND"}
		})
	if err != nil {
		return modelAccountErr(err)
	}
	modelaccounts.ForgetModels(id)
	if updated.BaseURL != a.BaseURL || updated.KeyKind != a.KeyKind || updated.APIKeyHint != a.APIKeyHint {
		modelaccounts.ForgetQuota(modelaccounts.QuotaKey(a.Harness, a.ID))
	}
	return c.okPersonalModelAccount(ownerID, id)
}

func (c *reqCtx) personalModelAccountDelete(m []string) error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	id := m[1]
	store := c.app.modelAccountStore()
	d, err := store.Load(c.ctx)
	if err != nil {
		return err
	}
	a, ok := d.Find(id)
	if !ok || a.EffectiveScope() != modelaccounts.ScopePersonal || a.OwnerUserID != ownerID {
		return apiErr(404, "That personal model account was not found.", "MODEL_ACCOUNT_NOT_FOUND")
	}
	if _, err := store.Update(c.ctx, c.actor(), auditPersonalModelAccountRemove,
		pyjson.NewObject("account", a.ID, "label", a.Label, "harness", a.Harness, "scope", a.Scope),
		func(d *modelaccounts.Data) error {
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
	c.closeScopedLoginShells(personalModelAccountShellID(ownerID, id))
	modelaccounts.ForgetModels(id)
	modelaccounts.ForgetQuota(id)
	modelaccounts.NoteCooldown(id, time.Time{})
	modelaccounts.NoteProblem(id, nil)
	if a.Subscription() && a.ConfigDir == "" {
		_ = modelaccounts.RemoveDir(modelaccounts.Root(), id)
	}
	out, err := c.personalModelAccountsPayload(ownerID)
	if err != nil {
		return err
	}
	c.ok(out.Set("removed", id))
	return nil
}
