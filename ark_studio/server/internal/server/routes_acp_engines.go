// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Declarative Generic ACP Engine registry endpoints (Go only; ids in GoOnlyRoutes):
//
//   GET    /api/providers/acp-engines        list built-in + custom ACP engines & PATH availability
//   POST   /api/providers/acp-engines        add or update a custom ACP engine spec
//   DELETE /api/providers/acp-engines/{id}   remove a custom ACP engine spec

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

const acpEnginesPath = "/api/providers/acp-engines"

var reACPEngineDelete = pyRe(`^/api/providers/acp-engines/([^/]+)$`, false)

var acpEnginesGoOnly = []PortedRoute{
	{"goonly:exact:" + acpEnginesPath, "GET,HEAD,POST"},
	{`goonly:regex:^/api/providers/acp-engines/([^/]+)$`, "DELETE"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, acpEnginesGoOnly...) }

func (c *reqCtx) acpEnginesGet() error {
	engines := providers.AllACPEngines()
	items := make([]any, 0, len(engines))
	availCount := 0
	for _, e := range engines {
		if e.Available {
			availCount++
		}
		args := make([]any, 0, len(e.Args))
		for _, a := range e.Args {
			args = append(args, a)
		}
		block := make([]any, 0, len(e.EnvBlocklist))
		for _, k := range e.EnvBlocklist {
			block = append(block, k)
		}
		items = append(items, pyjson.NewObject(
			"id", e.ID,
			"platform_id", e.PlatformID,
			"label", e.Label,
			"command", e.Command,
			"args", args,
			"env_blocklist", block,
			"config_dir_env", e.ConfigDirEnv,
			"login_hint", e.LoginHint,
			"description", e.Description,
			"builtin", e.Builtin,
			"available", e.Available,
			"resolved_path", e.ResolvedPath,
		))
	}
	c.ok(pyjson.NewObject(
		"engines", items,
		"total", int64(len(items)),
		"available_count", int64(availCount),
	))
	return nil
}

func (c *reqCtx) acpEnginesPost() error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	spec := providers.ACPEngineSpec{
		ID:           strings.TrimSpace(pyjson.Str(body.Value("id"))),
		Label:        strings.TrimSpace(pyjson.Str(body.Value("label"))),
		Command:      strings.TrimSpace(pyjson.Str(body.Value("command"))),
		Args:         acpStringList(body.Value("args")),
		EnvBlocklist: acpStringList(body.Value("env_blocklist")),
		ConfigDirEnv: strings.TrimSpace(pyjson.Str(body.Value("config_dir_env"))),
		LoginHint:    strings.TrimSpace(pyjson.Str(body.Value("login_hint"))),
		Description:  strings.TrimSpace(pyjson.Str(body.Value("description"))),
	}
	saved, err := providers.UpsertCustomACPEngine(spec)
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_ACP_ENGINE")
	}
	resolved := providers.ResolveProgram(saved.Command)
	c.ok(pyjson.NewObject(
		"engine", pyjson.NewObject(
			"id", saved.ID,
			"platform_id", "acp:"+saved.ID,
			"label", saved.Label,
			"command", saved.Command,
			"args", body.Value("args"),
			"available", resolved != "",
			"resolved_path", resolved,
			"builtin", false,
		),
	))
	return nil
}

func (c *reqCtx) acpEngineDelete(id string) error {
	if err := c.canManageModelAccounts(); err != nil {
		return err
	}
	removed, err := providers.DeleteCustomACPEngine(id)
	if err != nil {
		return apiErr(500, err.Error(), "")
	}
	if !removed {
		return apiErr(404, "Custom ACP engine not found (built-in engines cannot be deleted): "+id, "ACP_ENGINE_NOT_FOUND")
	}
	c.ok(pyjson.NewObject("deleted", id))
	return nil
}

func acpStringList(v any) []string {
	switch x := v.(type) {
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s := strings.TrimSpace(pyjson.Str(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		var out []string
		for _, part := range strings.Fields(x) {
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	return nil
}
