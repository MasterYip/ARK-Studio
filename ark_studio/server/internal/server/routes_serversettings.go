// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Settings › Server (Go only): what the machine ARK runs on provides,
// read-only.
//
//   GET /api/server/settings
//
//   {assistant: {base_url, model, reasoning_effort, timeout, sources:
//                {field: "file"|"env"|"default"}, env_names: {field: name},
//                has_key, key_source: "file"|"env"|"none", key_env, file,
//                file_present},
//    environment: {mode, platform, version, private_dir, projects_root,
//                  proxy_var, key_envs: [{name, set}]}}
//
// assistant is the global Assistant layer (assistant.json in the private
// folder and the DEEPSEEK_* variables), the last fallback after a person's
// and a project's settings.  key_envs are the variables a project's
// Assistant may name as its key, and whether this process has each one.
// For the people who run the server (requireServerOperator: local mode,
// organization admins and owners).  No secret value is returned: keys only
// say whether they exist and where they come from.

import (
	"errors"
	"os"
	"runtime"
	"strings"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/settings"
)

const (
	serverSettingsPath              = "/api/server/settings"
	serverSettingsAssistantPath     = "/api/server/settings/assistant"
	serverSettingsAssistantTestPath = "/api/server/settings/assistant/test"
)

var serverSettingsGoOnly = []PortedRoute{
	{"goonly:exact:" + serverSettingsPath, "GET,HEAD"},
	{"goonly:exact:" + serverSettingsAssistantPath, "PATCH"},
	{"goonly:exact:" + serverSettingsAssistantTestPath, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, serverSettingsGoOnly...) }

func (c *reqCtx) serverSettingsPayload() (*pyjson.Object, error) {
	layer, err := assistcfg.Describe()
	if err != nil {
		return nil, err
	}
	sources, envNames := pyjson.NewObject(), pyjson.NewObject()
	for _, key := range []string{"base_url", "model", "reasoning_effort", "timeout", "permission_mode"} {
		sources.Set(key, layer.Sources[key])
		envNames.Set(key, layer.EnvNames[key])
	}
	if src := layer.Sources["models"]; src != "" {
		sources.Set("models", src)
	}
	assistant := pyjson.NewObject()
	for _, key := range layer.Values.Keys() {
		assistant.Set(key, layer.Values.Value(key))
	}
	assistant.Set("sources", sources).Set("env_names", envNames).Set("has_key", layer.HasKey).
		Set("key_source", layer.KeySource).Set("key_env", layer.KeyEnv).
		Set("file", layer.File).Set("file_present", layer.FilePresent)
	keys := []any{}
	for _, name := range settings.ProjectKeyEnvs() {
		keys = append(keys, pyjson.NewObject("name", name, "set", strings.TrimSpace(os.Getenv(name)) != ""))
	}
	mode := "server"
	if c.app.Auth() == nil {
		mode = "local"
	}
	environment := pyjson.NewObject("mode", mode, "platform", runtime.GOOS, "version", c.app.Cfg.ReleaseVersion,
		"private_dir", assistcfg.PrivateDir(), "projects_root", c.app.Root, "proxy_var", setupProxyVar(),
		"key_envs", keys)
	return pyjson.NewObject("assistant", assistant, "environment", environment), nil
}

// serverSettingsGet answers GET /api/server/settings.
func (c *reqCtx) serverSettingsGet() error {
	if err := c.requireServerOperator(); err != nil {
		return err
	}
	payload, err := c.serverSettingsPayload()
	if err != nil {
		return err
	}
	c.ok(payload)
	return nil
}

// serverSettingsAssistantPatch answers PATCH /api/server/settings/assistant.
func (c *reqCtx) serverSettingsAssistantPatch() error {
	if err := c.requireServerOperator(); err != nil {
		return err
	}
	if err := assistcfg.Save(c.body); err != nil {
		var ae *assistcfg.Error
		if errors.As(err, &ae) {
			return apiErr(400, ae.Message, "INVALID_CONFIG")
		}
		return err
	}
	payload, err := c.serverSettingsPayload()
	if err != nil {
		return err
	}
	c.ok(payload)
	return nil
}

// serverSettingsAssistantTest answers POST /api/server/settings/assistant/test.
func (c *reqCtx) serverSettingsAssistantTest() error {
	if err := c.requireServerOperator(); err != nil {
		return err
	}
	cfg, err := assistcfg.Load()
	if err != nil {
		return err
	}
	if c.body != nil {
		if v := strings.TrimRight(strings.TrimSpace(pyjson.Str(c.body.Value("base_url"))), "/"); v != "" {
			if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
				return apiErr(400, "base_url must start with http:// or https://", "INVALID_CONFIG")
			}
			cfg.Set("base_url", v)
		}
		if v := strings.TrimSpace(pyjson.Str(c.body.Value("model"))); v != "" {
			cfg.Set("model", v)
		}
		if v := strings.ToLower(strings.TrimSpace(pyjson.Str(c.body.Value("reasoning_effort")))); v != "" {
			cfg.Set("reasoning_effort", v)
		}
		if raw := c.body.Value("timeout"); raw != nil && strings.TrimSpace(pyjson.Str(raw)) != "" {
			n, err := assistcfg.PyInt(raw)
			if err != nil || n < 5 || n > 600 {
				return apiErr(400, "timeout must be between 5 and 600 seconds", "INVALID_CONFIG")
			}
			cfg.Set("timeout", n)
		}
		if pyjson.Truthy(c.body.Value("clear_api_key")) {
			cfg.Set("api_key", "")
		} else if v := strings.TrimSpace(pyjson.Str(c.body.Value("api_key"))); v != "" {
			cfg.Set("api_key", v)
		}
	}
	if !pyjson.Truthy(cfg.Value("api_key")) {
		return apiErr(409, "No global Assistant API key is configured.", "GLOBAL_CONFIG_REQUIRED")
	}
	out, err := chat.TestConnection(c.ctx, cfg)
	if err != nil {
		var pe *chat.PyError
		if errors.As(err, &pe) && chat.IsValueError(pe) {
			return apiErr(400, pe.Message, "")
		}
		return err
	}
	c.ok(out)
	return nil
}
