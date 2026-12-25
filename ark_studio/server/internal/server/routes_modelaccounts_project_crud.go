// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Project-owned model account CRUD and OAuth/action routes (T-0590, D-0403):
//
//   POST   /api/project/model-accounts/owned                     create a project-owned account (scope="project")
//   POST   /api/project/model-accounts/owned/{id}                update a project-owned account
//   PATCH  /api/project/model-accounts/owned/{id}                update a project-owned account
//   PUT    /api/project/model-accounts/owned/{id}                update a project-owned account
//   POST   /api/project/model-accounts/owned/{id}/delete         delete a project-owned account
//   DELETE /api/project/model-accounts/owned/{id}                delete a project-owned account
//   POST   /api/project/model-accounts/owned/{id}/login          spawn login PTY for a project-owned subscription account
//   POST   /api/project/model-accounts/owned/{id}/signout        sign out a project-owned subscription account
//   POST   /api/project/model-accounts/owned/{id}/models         refresh relay models for a project-owned account
//   POST   /api/project/model-accounts/owned/{id}/quota          probe provider quota for a project-owned account
//   POST   /api/project/model-accounts/login/{tid}/ticket        reissue WebSocket ticket for project login terminal
//   POST   /api/project/model-accounts/login/{tid}/kill          close project login terminal
//   GET    /api/project/model-accounts/login/{tid}/ws            WebSocket attachment to project login terminal
//
// Security: every route requires project write permission + manage_project
// capability, rejects agent/task/mobile tokens, pins Scope="project" and
// ProjectID=pid, restricts key_env to org admins (sealing raw api_key via
// SealAPIKey), enforces serverIsRoot on PTY login, and scopes login shells to pid.

import (
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
)

const (
	projectModelAccountsOwnedPath  = "/api/project/model-accounts/owned"
	projectModelAccountShellPrefix = "project-model-account:"

	auditProjectModelAccountAdd     = "project.model_account.add"
	auditProjectModelAccountUpdate  = "project.model_account.update"
	auditProjectModelAccountRemove  = "project.model_account.remove"
	auditProjectModelAccountLogin   = "project.model_account.login"
	auditProjectModelAccountSignout = "project.model_account.signout"
)

var (
	reProjectModelAccountOwned   = pyRe(`^/api/project/model-accounts/owned/(ma_[0-9a-f]{6,20})(?:/(delete|signout|login|models|quota))?$`, false)
	reProjectModelAccountOwnedID = pyRe(`^/api/project/model-accounts/owned/(ma_[0-9a-f]{6,20})$`, false)
	reProjectModelAccountLogin   = pyRe(`^/api/project/model-accounts/login/(sh_[0-9a-f]{16})/(ticket|kill)$`, false)
	reProjectModelAccountSocket  = pyRe(`^/api/project/model-accounts/login/(sh_[0-9a-f]{16})/ws$`, false)
)

var projectModelAccountsCrudGoOnly = []PortedRoute{
	{"goonly:exact:" + projectModelAccountsOwnedPath, "POST"},
	{"goonly:exact:" + projectModelAccountsOwnedImportPersonalPath, "POST"},
	{`goonly:regex:^/api/project/model-accounts/owned/(ma_[0-9a-f]{6,20})(?:/(delete|signout|login|models|quota))?$`, "POST"},
	{`goonly:regex:^/api/project/model-accounts/owned/(ma_[0-9a-f]{6,20})$`, "PATCH,PUT,DELETE"},
	{`goonly:regex:^/api/project/model-accounts/login/(sh_[0-9a-f]{16})/(ticket|kill)$`, "POST"},
	{`goonly:regex:^/api/project/model-accounts/login/(sh_[0-9a-f]{16})/ws$`, "GET"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, projectModelAccountsCrudGoOnly...) }

func projectModelAccountShellProjectPrefix(projectID string) string {
	return projectModelAccountShellPrefix + projectID + ":"
}

func projectModelAccountShellID(projectID, accountID string) string {
	return projectModelAccountShellProjectPrefix(projectID) + accountID
}

func (c *reqCtx) rejectProjectAccountTokens() error {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" || c.taskReadSession() != nil {
		return apiErr(403, "Agent and task tokens cannot change the project's model accounts.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return apiErr(403, "A paired device cannot manage project model accounts.", "MOBILE_ADMIN_BLOCKED")
	}
	return nil
}

func (c *reqCtx) canManageProjectModelAccounts() (*project.Project, error) {
	if err := c.rejectProjectAccountTokens(); err != nil {
		return nil, err
	}
	p, err := c.require("write")
	if err != nil {
		return nil, err
	}
	if err := c.requireCap(org.CapManageProject); err != nil {
		return nil, err
	}
	return p, nil
}

// projectOwnedAccountFromBody applies editable fields to a project-owned account,
// re-pins scope/project/visibility fields, and restricts key_env to org admins.
func projectOwnedAccountFromBody(a modelaccounts.Account, body *pyjson.Object, projectID string, allowKeyEnv bool) (modelaccounts.Account, error) {
	origKeyEnv := a.KeyEnv
	origConfigDir := a.ConfigDir
	if raw, ok := body.Get("key_env"); ok {
		val := strings.TrimSpace(pyjson.Str(orEmpty(raw)))
		if val != "" && !allowKeyEnv && val != origKeyEnv {
			return a, apiErr(403, "Only organization admins can reference a server environment variable. Send api_key instead.", "MODEL_ACCOUNT_KEY_ENV_ADMIN")
		}
	}
	a = accountFromBody(a, body)
	a.Scope = modelaccounts.ScopeProject
	a.ProjectID = projectID
	a.OwnerUserID = ""
	a.AllMembers = true
	a.Members = nil
	a.AllProjects = false
	a.Projects = []string{projectID}
	a.ConfigDir = origConfigDir
	a.Host = false
	if !allowKeyEnv && a.KeyEnv != "" && a.KeyEnv != origKeyEnv {
		a.KeyEnv = origKeyEnv
	}
	return a, nil
}

func (c *reqCtx) okProjectOwnedAccount(id string, extra ...any) error {
	out, err := c.projectModelAccountsPayload()
	if err != nil {
		return err
	}
	if id != "" {
		for _, item := range objectList(out.Value("project_owned_accounts")) {
			if pyjson.Str(item.Value("id")) == id {
				out.Set("account", item)
			}
		}
	}
	for i := 0; i+1 < len(extra); i += 2 {
		if k, ok := extra[i].(string); ok {
			out.Set(k, extra[i+1])
		}
	}
	c.ok(out)
	return nil
}

func (c *reqCtx) projectModelAccountOwnedCreate() error {
	p, err := c.canManageProjectModelAccounts()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	pid := p.ID()
	method := strings.TrimSpace(pyjson.Str(orEmpty(body.Value("method"))))
	if method == "" {
		method = modelaccounts.MethodAPIKey
	}
	allowKeyEnv := c.app.orgAdmin(c.ctx, c.actor())
	a := modelaccounts.Account{
		ID:        modelaccounts.NewID(),
		Harness:   pyjson.Str(orEmpty(body.Value("harness"))),
		Method:    method,
		Scope:     modelaccounts.ScopeProject,
		ProjectID: pid,
		CreatedAt: modelaccounts.Now().Format(time.RFC3339),
		CreatedBy: c.actor(),
	}
	a, err = projectOwnedAccountFromBody(a, body, pid, allowKeyEnv)
	if err != nil {
		return err
	}
	if rawKey, ok := body.Get("api_key"); ok {
		plain := strings.TrimSpace(pyjson.Str(orEmpty(rawKey)))
		if plain != "" {
			sealed, hint, err := modelaccounts.SealAPIKey(a.ID, "", plain)
			if err != nil {
				return modelAccountErr(err)
			}
			a.APIKeySealed = sealed
			a.APIKeyHint = hint
			a.KeyEnv = ""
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
	_, err = c.app.modelAccountStore().Update(c.ctx, c.actor(), auditProjectModelAccountAdd,
		pyjson.NewObject("project", pid, "account", a.ID, "label", a.Label, "harness", a.Harness, "method", a.Method, "scope", a.Scope),
		func(d *modelaccounts.Data) error {
			if len(d.Accounts) >= modelaccounts.MaxAccounts {
				return &modelaccounts.Error{Message: "This server already has the most model accounts it keeps.", Status: 409, Code: "MODEL_ACCOUNTS_FULL"}
			}
			d.Accounts = append(d.Accounts, a)
			if setDefault {
				if d.Defaults == nil {
					d.Defaults = map[string]map[string]string{}
				}
				if d.Defaults[pid] == nil {
					d.Defaults[pid] = map[string]string{}
				}
				d.Defaults[pid][a.Harness] = a.ID
			}
			return nil
		})
	if err != nil {
		if a.Subscription() {
			_ = modelaccounts.RemoveDir(modelaccounts.Root(), a.ID)
		}
		return modelAccountErr(err)
	}
	return c.okProjectOwnedAccount(a.ID)
}

func (c *reqCtx) projectModelAccountOwnedUpdate(m []string) error {
	p, err := c.canManageProjectModelAccounts()
	if err != nil {
		return err
	}
	pid, id := p.ID(), m[1]
	store := c.app.modelAccountStore()
	d, err := store.Load(c.ctx)
	if err != nil {
		return err
	}
	a, ok := d.Find(id)
	if !ok || a.EffectiveScope() != modelaccounts.ScopeProject || a.ProjectID != pid {
		return apiErr(404, "That project model account was not found.", "MODEL_ACCOUNT_NOT_FOUND")
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	allowKeyEnv := c.app.orgAdmin(c.ctx, c.actor())
	updated, err := projectOwnedAccountFromBody(a, body, pid, allowKeyEnv)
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
			sealed, hint, err := modelaccounts.SealAPIKey(updated.ID, "", plain)
			if err != nil {
				return modelAccountErr(err)
			}
			updated.APIKeySealed = sealed
			updated.APIKeyHint = hint
			updated.KeyEnv = ""
		}
	}
	updated, err = modelaccounts.Normalize(updated)
	if err != nil {
		return modelAccountErr(err)
	}
	hasSetDefault, setDefault := false, false
	if v, ok := body.Get("set_default"); ok {
		hasSetDefault = true
		setDefault = pyBoolArg(v)
	}
	_, err = store.Update(c.ctx, c.actor(), auditProjectModelAccountUpdate,
		pyjson.NewObject("project", pid, "account", updated.ID, "label", updated.Label, "harness", updated.Harness, "scope", updated.Scope),
		func(d *modelaccounts.Data) error {
			for i := range d.Accounts {
				if d.Accounts[i].ID == id && d.Accounts[i].EffectiveScope() == modelaccounts.ScopeProject && d.Accounts[i].ProjectID == pid {
					d.Accounts[i] = updated
					if hasSetDefault {
						if setDefault {
							if d.Defaults == nil {
								d.Defaults = map[string]map[string]string{}
							}
							if d.Defaults[pid] == nil {
								d.Defaults[pid] = map[string]string{}
							}
							d.Defaults[pid][updated.Harness] = updated.ID
						} else if d.Defaults[pid][updated.Harness] == updated.ID {
							delete(d.Defaults[pid], updated.Harness)
							if len(d.Defaults[pid]) == 0 {
								delete(d.Defaults, pid)
							}
						}
					}
					return nil
				}
			}
			return &modelaccounts.Error{Message: "That project model account was not found.", Status: 404, Code: "MODEL_ACCOUNT_NOT_FOUND"}
		})
	if err != nil {
		return modelAccountErr(err)
	}
	modelaccounts.ForgetModels(id)
	if updated.BaseURL != a.BaseURL || updated.KeyEnv != a.KeyEnv || updated.KeyKind != a.KeyKind || updated.APIKeyHint != a.APIKeyHint {
		modelaccounts.ForgetQuota(modelaccounts.QuotaKey(a.Harness, a.ID))
	}
	return c.okProjectOwnedAccount(id)
}

func (c *reqCtx) projectModelAccountOwnedDelete(m []string) error {
	p, err := c.canManageProjectModelAccounts()
	if err != nil {
		return err
	}
	pid, id := p.ID(), m[1]
	store := c.app.modelAccountStore()
	d, err := store.Load(c.ctx)
	if err != nil {
		return err
	}
	a, ok := d.Find(id)
	if !ok || a.EffectiveScope() != modelaccounts.ScopeProject || a.ProjectID != pid {
		return apiErr(404, "That project model account was not found.", "MODEL_ACCOUNT_NOT_FOUND")
	}
	if _, err := store.Update(c.ctx, c.actor(), auditProjectModelAccountRemove,
		pyjson.NewObject("project", pid, "account", a.ID, "label", a.Label, "harness", a.Harness, "scope", a.Scope),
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
	c.closeScopedLoginShells(projectModelAccountShellID(pid, id))
	modelaccounts.ForgetModels(id)
	modelaccounts.ForgetQuota(id)
	modelaccounts.NoteCooldown(id, time.Time{})
	modelaccounts.NoteProblem(id, nil)
	if a.Subscription() && a.ConfigDir == "" {
		_ = modelaccounts.RemoveDir(modelaccounts.Root(), id)
	}
	return c.okProjectOwnedAccount("", "removed", id)
}

func (c *reqCtx) projectModelAccountOwnedPost(m []string) error {
	id, action := m[1], m[2]
	switch action {
	case "":
		return c.projectModelAccountOwnedUpdate(m)
	case "delete":
		return c.projectModelAccountOwnedDelete(m)
	}
	p, err := c.canManageProjectModelAccounts()
	if err != nil {
		return err
	}
	pid := p.ID()
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return err
	}
	a, ok := d.Find(id)
	if !ok || a.EffectiveScope() != modelaccounts.ScopeProject || a.ProjectID != pid {
		return apiErr(404, "That project model account was not found.", "MODEL_ACCOUNT_NOT_FOUND")
	}
	root := modelaccounts.Root()
	switch action {
	case "login":
		return c.spawnScopedAccountLogin(d, a, c.body,
			projectModelAccountShellID(pid, a.ID),
			projectModelAccountsPath,
			auditProjectModelAccountLogin, pid)
	case "signout":
		if a.Host {
			return modelAccountErr(modelaccounts.ErrHostSignIn(a))
		}
		c.closeScopedLoginShells(projectModelAccountShellID(pid, id))
		if err := modelaccounts.SignOut(root, a); err != nil {
			return apiErr(500, "Could not remove the sign-in: "+err.Error(), "")
		}
		modelaccounts.NoteProblem(id, nil)
		c.app.auditModelAccount(c.ctx, auditProjectModelAccountSignout, c.actor(), pid,
			accountDetail(a).Set("scope", a.EffectiveScope()))
		return c.okProjectOwnedAccount(id)
	case "models":
		getenv := func(string) string { return "" }
		if strings.TrimSpace(a.KeyEnv) != "" {
			getenv = modelAccountEnv
		}
		ml := modelaccounts.RefreshModels(d, a, getenv)
		return c.okProjectOwnedAccount(id, "models", modelaccounts.ModelsPublic(a, ml))
	case "quota":
		if !modelaccounts.QuotaCapabilities(a).CanRefresh {
			return apiErr(400, "Quota refresh is not supported for this account.", "MODEL_ACCOUNT_QUOTA")
		}
		getenv := func(string) string { return "" }
		if strings.TrimSpace(a.KeyEnv) != "" {
			getenv = modelAccountEnv
		}
		q, _ := modelaccounts.RefreshAccountQuota(d, a, root, getenv)
		cool := modelaccounts.CooldownUntil(modelaccounts.QuotaKey(a.Harness, a.ID))
		return c.okProjectOwnedAccount(id, "quota", modelaccounts.QuotaPublicFor(a, q, true, nil, cool))
	}
	return apiErr(404, "Unknown project model account action.", "")
}

func (c *reqCtx) projectModelAccountLoginPost(m []string) error {
	p, err := c.canManageProjectModelAccounts()
	if err != nil {
		return err
	}
	return c.handleScopedLoginControl(m[1], m[2], projectModelAccountShellProjectPrefix(p.ID()), projectModelAccountsPath)
}

func (c *reqCtx) projectModelAccountLoginSocket(m []string) error {
	p, err := c.canManageProjectModelAccounts()
	if err != nil {
		return err
	}
	return c.handleScopedLoginSocket(m[1], projectModelAccountShellProjectPrefix(p.ID()))
}
