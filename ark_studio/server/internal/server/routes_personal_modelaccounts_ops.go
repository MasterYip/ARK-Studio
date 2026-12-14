// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Personal model-account action and login-terminal routes (T-0590, D-0402):
//
//   POST /api/personal/model-accounts/{id}/login         spawn PTY login terminal for personal subscription account
//   POST /api/personal/model-accounts/login/{tid}/ticket reissue WebSocket ticket for caller's personal login terminal
//   POST /api/personal/model-accounts/login/{tid}/kill   close caller's personal login terminal
//   GET  /api/personal/model-accounts/login/{tid}/ws     WebSocket attachment to caller's personal login terminal
//   POST /api/personal/model-accounts/{id}/signout       clear sign-in files of caller's personal subscription folder
//   POST /api/personal/model-accounts/{id}/models        refresh relay model list for caller's personal account
//   POST /api/personal/model-accounts/{id}/quota         probe provider quota (e.g. Antigravity) for caller's personal account
//
// Security: every route enforces canManagePersonalModelAccounts (browser session
// or settings:write/admin PAT, never agent/mobile tokens), verifies ownerID,
// enforces serverIsRoot on PTY login, and scopes login shell IDs to ownerID.

import (
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

const (
	personalModelAccountShellPrefix = "personal-model-account:"

	auditPersonalModelAccountLogin   = "personal.model_account.login"
	auditPersonalModelAccountSignout = "personal.model_account.signout"
)

var (
	rePersonalModelAccountAction = pyRe(`^/api/personal/model-accounts/(ma_[0-9a-f]{6,20})/(login|signout|models|quota)$`, false)
	rePersonalModelAccountLogin  = pyRe(`^/api/personal/model-accounts/login/(sh_[0-9a-f]{16})/(ticket|kill)$`, false)
	rePersonalModelAccountSocket = pyRe(`^/api/personal/model-accounts/login/(sh_[0-9a-f]{16})/ws$`, false)
)

var personalModelAccountsOpsGoOnly = []PortedRoute{
	{`goonly:regex:^/api/personal/model-accounts/(ma_[0-9a-f]{6,20})/(login|signout|models|quota)$`, "POST"},
	{`goonly:regex:^/api/personal/model-accounts/login/(sh_[0-9a-f]{16})/(ticket|kill)$`, "POST"},
	{`goonly:regex:^/api/personal/model-accounts/login/(sh_[0-9a-f]{16})/ws$`, "GET"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, personalModelAccountsOpsGoOnly...) }

func personalModelAccountShellOwnerPrefix(ownerID string) string {
	return personalModelAccountShellPrefix + ownerID + ":"
}

func personalModelAccountShellID(ownerID, accountID string) string {
	return personalModelAccountShellOwnerPrefix(ownerID) + accountID
}

func (c *reqCtx) personalModelAccountActionPost(m []string) error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	id, action := m[1], m[2]
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return err
	}
	a, ok := d.Find(id)
	if !ok || a.EffectiveScope() != modelaccounts.ScopePersonal || a.OwnerUserID != ownerID {
		return apiErr(404, "That personal model account was not found.", "MODEL_ACCOUNT_NOT_FOUND")
	}
	root := modelaccounts.Root()
	switch action {
	case "login":
		return c.spawnScopedAccountLogin(d, a, c.body,
			personalModelAccountShellID(ownerID, a.ID),
			personalModelAccountsPath,
			auditPersonalModelAccountLogin, "")
	case "signout":
		if a.Host {
			return modelAccountErr(modelaccounts.ErrHostSignIn(a))
		}
		c.closeScopedLoginShells(personalModelAccountShellID(ownerID, id))
		if err := modelaccounts.SignOut(root, a); err != nil {
			return apiErr(500, "Could not remove the sign-in: "+err.Error(), "")
		}
		modelaccounts.NoteProblem(id, nil)
		c.app.auditModelAccount(c.ctx, auditPersonalModelAccountSignout, c.actor(), "",
			accountDetail(a).Set("scope", a.EffectiveScope()))
		return c.okPersonalModelAccount(ownerID, id)
	case "models":
		// AUD-04: personal accounts never consult server environment variables.
		ml := modelaccounts.RefreshModels(d, a, func(string) string { return "" })
		out, err := c.personalModelAccountsPayload(ownerID)
		if err != nil {
			return err
		}
		for _, item := range objectList(out.Value("accounts")) {
			if pyjson.Str(item.Value("id")) == id {
				out.Set("account", item)
			}
		}
		out.Set("models", modelaccounts.ModelsPublic(a, ml))
		c.ok(out)
		return nil
	case "quota":
		if !modelaccounts.QuotaCapabilities(a).CanRefresh {
			return apiErr(400, "Quota refresh is not supported for this account.", "MODEL_ACCOUNT_QUOTA")
		}
		// AUD-04: personal accounts never consult server environment variables.
		q, _ := modelaccounts.RefreshAccountQuota(d, a, root, func(string) string { return "" })
		out, err := c.personalModelAccountsPayload(ownerID)
		if err != nil {
			return err
		}
		for _, item := range objectList(out.Value("accounts")) {
			if pyjson.Str(item.Value("id")) == id {
				out.Set("account", item)
			}
		}
		cool := modelaccounts.CooldownUntil(modelaccounts.QuotaKey(a.Harness, a.ID))
		out.Set("quota", modelaccounts.QuotaPublicFor(a, q, true, nil, cool))
		c.ok(out)
		return nil
	}
	return apiErr(404, "Unknown personal model account action.", "")
}

func (c *reqCtx) personalModelAccountLoginPost(m []string) error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	return c.handleScopedLoginControl(m[1], m[2], personalModelAccountShellOwnerPrefix(ownerID), personalModelAccountsPath)
}

func (c *reqCtx) personalModelAccountLoginSocket(m []string) error {
	ownerID, err := c.canManagePersonalModelAccounts()
	if err != nil {
		return err
	}
	return c.handleScopedLoginSocket(m[1], personalModelAccountShellOwnerPrefix(ownerID))
}
