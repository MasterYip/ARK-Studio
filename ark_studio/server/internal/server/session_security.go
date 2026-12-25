// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

const (
	codeShellPresetAdminOnly        = "SHELL_PRESET_ADMIN_ONLY"
	codePersonalAgentCmdAdminOnly   = "PERSONAL_AGENT_COMMAND_ADMIN_ONLY"
	codePersonalAgentEnvForbidden   = "PERSONAL_AGENT_ENV_FORBIDDEN"
	msgShellPresetAdminOnly         = "Only organization admins can launch or control local shell sessions."
	msgPersonalAgentCommandAdminLog = "Only organization admins can customize personal agent commands."
)

// isOrgAdmin reports whether actor holds the org owner/admin role (or local
// single-user mode is active).
func (a *App) isOrgAdmin(ctx context.Context, actor string) (bool, error) {
	if a.Auth() == nil {
		return true, nil
	}
	actor = strings.TrimSpace(actor)
	if actor == "" || a.Org == nil {
		return false, nil
	}
	role, ok, err := a.Org.RoleFor(ctx, actor)
	if err != nil || !ok {
		return false, err
	}
	rank, known := org.RoleRank[role]
	return known && rank >= org.RoleRank["admin"], nil
}

func (c *reqCtx) isOrgAdmin() (bool, error) {
	return c.app.isOrgAdmin(c.ctx, c.actor())
}

// requireShellPresetAllowed enforces that the unsandboxed built-in "shell"
// preset is restricted to organization admins when auth is enabled (T-0985).
func (c *reqCtx) requireShellPresetAllowed(platform string) error {
	if strings.ToLower(strings.TrimSpace(platform)) != "shell" {
		return nil
	}
	if c.app.Auth() == nil {
		return nil
	}
	admin, err := c.isOrgAdmin()
	if err != nil {
		return err
	}
	if !admin {
		return apiErr(403, msgShellPresetAdminOnly, codeShellPresetAdminOnly)
	}
	return nil
}

// requireExistingSessionShellAllowed blocks non-orgAdmin callers in auth mode
// from feeding, continuing, or relaunching an existing "shell" session.
func (c *reqCtx) requireExistingSessionShellAllowed(sessionID string) error {
	if c.app.Auth() == nil || c.app.Sessions == nil {
		return nil
	}
	s, err := c.app.Sessions.Get(sessionID)
	if err != nil || s == nil {
		return nil
	}
	platform := strings.ToLower(strings.TrimSpace(strOrEmpty(c.app.Sessions.MetaValue(s, "platform"))))
	return c.requireShellPresetAllowed(platform)
}

// filterShellPresetPublic marks the built-in "shell" preset unavailable for
// non-orgAdmin callers in auth mode on GET /api/agent-sessions/presets.
func (c *reqCtx) filterShellPresetPublic(presets []*pyjson.Object) {
	if c.app.Auth() == nil {
		return
	}
	admin, err := c.isOrgAdmin()
	if err == nil && admin {
		return
	}
	for _, p := range presets {
		if p != nil && strings.EqualFold(strOrEmpty(p.Value("id")), "shell") {
			p.Set("available", false).Set("enabled", false).Set("disabled", "admin_only")
		}
	}
}

// guardSessionWriteCaller rejects task read tokens and read-only mobile
// sessions on all non-read session operations (defense-in-depth for T-0985).
func (c *reqCtx) guardSessionWriteCaller(level string) error {
	if level == "read" {
		return nil
	}
	if c.task != nil || (c.mobileSession != nil && c.mobileSession.Permission == "read_only") {
		return apiErr(403, msgSessionWrite, codeSessionWrite)
	}
	return nil
}

// checkPersonalAgentsSavePolicy blocks non-orgAdmin users in auth mode from
// saving personal providers.<id>.command overrides (T-0985).
func (c *reqCtx) checkPersonalAgentsSavePolicy(body *pyjson.Object) error {
	if c.app.Auth() == nil {
		return nil
	}
	if !org.HasPersonalAgentCommand(body) {
		return nil
	}
	admin, err := c.isOrgAdmin()
	if err != nil {
		return err
	}
	if !admin {
		return apiErr(403, msgPersonalAgentCommandAdminLog, codePersonalAgentCmdAdminOnly)
	}
	return nil
}

// resolvePersonalCommandAllowed reports whether username's stored personal
// provider command overrides may take effect in resolveAgents (defense-in-depth).
func (c *reqCtx) resolvePersonalCommandAllowed(username string) bool {
	if c.app.Auth() == nil {
		return true
	}
	admin, err := c.app.isOrgAdmin(c.ctx, username)
	return err == nil && admin
}

func isForbiddenPersonalAgentEnv(name string) bool {
	return org.IsForbiddenPersonalAgentEnv(name)
}

// mergePersonalSecretEnv copies allowed personal secret env vars for a provider
// into env while defensively stripping forbidden injection variables (T-0985).
func mergePersonalSecretEnv(se *pyjson.Object, envNames, personalEnvKeys *[]any, env *pyjson.Object, has func(string) bool) {
	if se == nil {
		return
	}
	for _, name := range se.Keys() {
		if org.IsForbiddenPersonalAgentEnv(name) {
			continue
		}
		if !has(name) {
			*envNames = append(*envNames, name)
		}
		*personalEnvKeys = append(*personalEnvKeys, name)
		env.Set(name, se.Value(name))
	}
}
