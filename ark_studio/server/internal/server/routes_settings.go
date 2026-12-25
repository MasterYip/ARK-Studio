// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Personal and effective settings: GET/POST /api/personal/settings, GET
// /api/settings/effective, GET/POST /api/assistant/config and POST
// /api/assistant/config/test (Handler._api_get / do_POST,
// App.effective_settings_payload, Handler._assistant_config_payload).

import (
	"errors"
	"strings"

	"arkstudio/go/internal/platform/pyerr"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/settings"
)

var settingsPorted = []PortedRoute{
	{"exact:/api/personal/settings", "GET,HEAD"},
	{"exact:/api/personal/settings", "POST"},
	{"exact:/api/settings/effective", "GET,HEAD"},
	{"exact:/api/assistant/config", "GET,HEAD"},
	{"exact:/api/assistant/config", "POST"},
	{"exact:/api/assistant/config/test", "POST"},
}

// uncaughtOrg is an OrgError that no handler converts to ApiError: Python's
// catch-all answers 500 "Internal error: <message>" without a code.
func uncaughtOrg(err error) error {
	var oe *org.Error
	if errors.As(err, &oe) {
		return &pyerr.InternalError{Message: oe.Message}
	}
	return orgInternal(err)
}

// effectiveSettingsPayload is App.effective_settings_payload (its
// OrgErrors are uncaught at every caller).
func (c *reqCtx) effectiveSettingsPayload() (*pyjson.Object, error) {
	out, err := c.effectiveSettings()
	return out, uncaughtOrg(err)
}

func (c *reqCtx) effectiveSettings() (*pyjson.Object, error) {
	p, err := c.currentProject()
	if err != nil {
		return nil, err
	}
	actor := c.actor()
	var role any = "owner"
	if c.app.Auth() != nil {
		r, ok, err := c.app.Org.RoleFor(c.ctx, actor)
		if err != nil {
			return nil, err
		}
		role = nil
		if ok {
			role = r
		}
	}
	var projectInfo any
	if p != nil {
		perm, err := c.projectPermission()
		if err != nil {
			return nil, err
		}
		projectInfo = pyjson.NewObject("id", p.ID(), "name", p.Name(), "permission", perm)
	}
	assistant, err := c.effectiveAssistantPublic()
	if err != nil {
		return nil, err
	}
	agents, err := c.effectiveAgentsPublic()
	if err != nil {
		return nil, err
	}
	personalAssistant, err := c.app.Org.PersonalSettingsPublic(c.ctx, actor, "assistant")
	if err != nil {
		return nil, err
	}
	personalAgents, err := c.app.Org.PersonalSettingsPublic(c.ctx, actor, "agents")
	if err != nil {
		return nil, err
	}
	projectSettings := pyjson.NewObject()
	if p != nil {
		if projectSettings, err = settings.ProjectSettings(p.Manifest.Snapshot()); err != nil {
			return nil, err
		}
	}
	return pyjson.NewObject("user", actor, "role", role, "project", projectInfo,
		"assistant", assistant, "agents", agents,
		"personal", pyjson.NewObject("assistant", personalAssistant, "agents", personalAgents),
		"project_settings", projectSettings), nil
}

// assistantConfigPayload is Handler._assistant_config_payload (uncaught
// OrgErrors, like effectiveSettingsPayload).
func (c *reqCtx) assistantConfigPayload() (*pyjson.Object, error) {
	out, err := c.assistantConfig()
	return out, uncaughtOrg(err)
}

func (c *reqCtx) assistantConfig() (*pyjson.Object, error) {
	resolved, err := c.effectiveAssistant()
	if err != nil {
		return nil, err
	}
	personal, err := c.app.Org.PersonalSettingsPublic(c.ctx, c.actor(), "assistant")
	if err != nil {
		return nil, err
	}
	hasKey := pyjson.Truthy(resolved.Value("api_key"))
	sources, _ := resolved.Value("sources").(*pyjson.Object)
	if sources == nil || sources.Len() == 0 {
		sources = pyjson.NewObject()
	}
	config := pyjson.NewObject("configured", hasKey, "base_url", resolved.Value("base_url"),
		"model", resolved.Value("model"), "reasoning_effort", resolved.Value("reasoning_effort"),
		"timeout", resolved.Value("timeout"), "permission_mode", assistcfg.NormalizePermissionMode(strOrEmpty(resolved.Value("permission_mode"))),
		"has_key", hasKey,
		"key_hint", orAny(resolved.Value("key_hint"), ""),
		"source", orAny(sources.Value("api_key"), "none"), "sources", sources,
		"api_key_env", orAny(resolved.Value("api_key_env"), ""),
		"project_configured", pyjson.Truthy(resolved.Value("project_configured")),
		"personal_config_required", pyjson.Truthy(resolved.Value("personal_config_required")),
		"path", assistcfg.ConfigPath())
	if models, ok := resolved.Value("models").([]any); ok && len(models) > 0 {
		config.Set("models", models)
	}
	effective, err := c.effectiveSettingsPayload()
	if err != nil {
		return nil, err
	}
	return pyjson.NewObject("config", config, "personal", personal, "effective", effective), nil
}

// settingsGet answers the GET routes of this module.
func (c *reqCtx) settingsGet(path string) (bool, error) {
	switch path {
	case "/api/personal/settings":
		scope := c.query.First("scope", "assistant")
		if scope == "environment" {
			out, err := c.app.Org.PersonalEnvironmentPublic(c.ctx, c.actor())
			if err == nil {
				c.ok(pyjson.NewObject("scope", scope, "settings", out))
			}
			return true, err
		}
		out, err := c.app.Org.PersonalSettingsPublic(c.ctx, c.actor(), scope)
		if err != nil {
			return true, err
		}
		effective, err := c.effectiveSettingsPayload()
		if err == nil {
			c.ok(pyjson.NewObject("scope", scope, "settings", out, "effective", effective))
		}
		return true, err
	case "/api/settings/effective":
		out, err := c.effectiveSettingsPayload()
		if err == nil {
			c.ok(out)
		}
		return true, err
	case "/api/assistant/config":
		out, err := c.assistantConfigPayload()
		if err == nil {
			c.ok(out)
		}
		return true, err
	}
	return false, nil
}

// personalSettingsPost is POST /api/personal/settings (in do_POST's org block).
func (c *reqCtx) personalSettingsPost(path string, body *pyjson.Object) (bool, error) {
	if path != "/api/personal/settings" {
		return false, nil
	}
	scope := c.query.First("scope", "assistant")
	if v := body.Value("scope"); pyjson.Truthy(v) {
		scope = pyjson.Str(v)
	}
	scope = pytext.Lower(pytext.Strip(scope))
	var out *pyjson.Object
	var err error
	switch scope {
	case "assistant":
		out, err = c.app.Org.SavePersonalAssistant(c.ctx, c.actor(), body)
	case "agents":
		if err := c.checkPersonalAgentsSavePolicy(body); err != nil {
			return true, err
		}
		out, err = c.app.Org.SavePersonalAgents(c.ctx, c.actor(), body, settings.PresetIDs())
	case "environment":
		out, err = c.app.Org.SavePersonalEnvironment(c.ctx, c.actor(), body)
		if err == nil {
			c.ok(pyjson.NewObject("scope", scope, "settings", out))
		}
		return true, orgInternal(err)
	default:
		return true, apiErr(400, "scope must be assistant, agents or environment", "INVALID_SCOPE")
	}
	if err != nil {
		return true, orgInternal(err)
	}
	effective, err := c.effectiveSettingsPayload()
	if err == nil {
		c.ok(pyjson.NewObject("scope", scope, "settings", out, "effective", effective))
	}
	return true, err
}

// orgInternal maps a Python exception outside OrgError (org.IsInternal) to
// the generic 500 path.
func orgInternal(err error) error {
	if msg, ok := org.IsInternal(err); ok {
		return &pyerr.InternalError{Message: msg}
	}
	return err
}

// assistantConfigPost answers POST /api/assistant/config(/test).
// Personal Assistant settings are account-wide and work even when no project is
// open; POST /api/assistant/config/test also accepts optional draft overrides
// (base_url, model, reasoning_effort, api_key, clear_key) for dry-run testing
// without mutating saved configuration.
func (c *reqCtx) assistantConfigPost(path string, body *pyjson.Object) (bool, error) {
	if path != "/api/assistant/config" && path != "/api/assistant/config/test" {
		return false, nil
	}
	if c.app.Auth() != nil && c.actor() == "" {
		return true, apiErr(401, "Sign in with an ARK account to continue.", "AUTH_REQUIRED")
	}
	if p, err := c.currentProject(); err != nil {
		return true, err
	} else if p != nil {
		if _, err := c.require("read"); err != nil {
			return true, err
		}
	}
	if path == "/api/assistant/config" {
		if _, err := c.app.Org.SavePersonalAssistant(c.ctx, c.actor(), body); err != nil {
			return true, orgInternal(err)
		}
		out, err := c.assistantConfigPayload()
		if err == nil {
			c.ok(out)
		}
		return true, err
	}
	config, err := c.effectiveAssistant()
	if err != nil {
		return true, uncaughtOrg(err)
	}
	if body != nil {
		if v := strings.TrimRight(strings.TrimSpace(pyjson.Str(body.Value("base_url"))), "/"); v != "" {
			if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
				return true, apiErr(400, "base_url must start with http:// or https://", "INVALID_CONFIG")
			}
			config.Set("base_url", v)
		}
		if v := strings.TrimSpace(pyjson.Str(body.Value("model"))); v != "" {
			config.Set("model", v)
		}
		if v := strings.ToLower(strings.TrimSpace(pyjson.Str(body.Value("reasoning_effort")))); v != "" {
			config.Set("reasoning_effort", v)
		}
		if pyjson.Truthy(body.Value("clear_key")) || pyjson.Truthy(body.Value("clear_api_key")) {
			config.Set("api_key", "")
		} else if v := strings.TrimSpace(pyjson.Str(body.Value("api_key"))); v != "" {
			config.Set("api_key", v)
		}
	}
	if !pyjson.Truthy(config.Value("api_key")) {
		return true, apiErr(409, "No ARK assistant credential is configured. Set a personal "+
			"API key in Settings › Personal › My coding agents › My Assistant, or ask a project "+
			"admin to configure the project assistant in Settings › Project › Agents & AI.", "PERSONAL_CONFIG_REQUIRED")
	}
	out, err := chat.TestConnection(c.ctx, config)
	if err != nil {
		var pe *chat.PyError
		if errors.As(err, &pe) && chat.IsValueError(pe) {
			return true, apiErr(400, pe.Message, "")
		}
		return true, err
	}
	c.ok(out)
	return true, nil
}
