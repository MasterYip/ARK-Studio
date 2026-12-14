// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"path/filepath"
	"testing"
)

func installQuickFakeCodexCLI(t *testing.T) {
	t.Helper()
	binDir := t.TempDir()
	script := filepath.Join(binDir, "codex")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func findPreset(t *testing.T, presets []any, id string) map[string]any {
	t.Helper()
	for _, raw := range presets {
		if m, ok := raw.(map[string]any); ok && m["id"] == id {
			return m
		}
	}
	t.Fatalf("preset %q not found in %v", id, presets)
	return nil
}

// T-0626 / T-0627: Project new-session presets default to the union of
// (personal existing accounts ∪ project-activated harnesses), with a strict
// personal-account-only security boundary whenever a harness is disabled in
// project settings.
func TestHarnessUnionPersonalAndProjectBoundary(t *testing.T) {
	modelAccountsTestEnv(t)
	installQuickFakeCodexCLI(t)
	app, projectID := permApp(t)
	owner := as(app, "owner", projectID)
	ana := as(app, "ana", projectID)

	// Create server-wide and project-scoped Codex accounts so we can verify
	// neither leaks nor is usable when the project disables codex.
	r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "Server Codex", "harness": "codex", "method": "api_key",
		"key_env": "RELAY_KEY", "base_url": "https://relay.example/v1",
		"all_members": true, "all_projects": true,
	}, owner)
	if r.code != 200 {
		t.Fatalf("create server account: %d %s", r.code, r.raw)
	}
	serverAcctID := r.body["account"].(map[string]any)["id"].(string)

	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath, map[string]any{
		"label": "Project Codex", "harness": "codex", "method": "api_key",
		"api_key": "sk-proj-SECRET-1111", "base_url": "https://proj.example/v1",
		"set_default": true,
	}, owner)
	if r.code != 200 {
		t.Fatalf("create project account: %d %s", r.code, r.raw)
	}
	projectAcctID := r.body["account"].(map[string]any)["id"].(string)

	// Explicitly disable codex in project settings.
	r = gpuCall(t, app, "PATCH", "/api/project/settings", map[string]any{
		"agents": map[string]any{
			"providers": map[string]any{"codex": map[string]any{"enabled": false}},
		},
	}, owner)
	if r.code != 200 {
		t.Fatalf("disable codex in project: %d %s", r.code, r.raw)
	}

	// (a) Project disables codex, ana has NO personal codex account -> unavailable, disabled: "project".
	r = gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, ana)
	if r.code != 200 {
		t.Fatalf("GET presets (a): %d %s", r.code, r.raw)
	}
	codexA := findPreset(t, r.body["presets"].([]any), "codex")
	if codexA["available"] != false || codexA["disabled"] != "project" ||
		codexA["unavailable_reason"] != "disabled in project settings" ||
		codexA["project_enabled"] != false || codexA["personal_available"] != false ||
		codexA["availability_source"] != "" {
		t.Fatalf("scenario (a) mismatch: %#v", codexA)
	}
	if codexA["account_server_allowed"] != false || len(codexA["account_options"].([]any)) != 0 {
		t.Fatalf("scenario (a) leaked accounts: %#v", codexA)
	}

	// Add a personal codex account for owner (another user) to confirm strict owner isolation.
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Owner Personal Codex", "harness": "codex", "method": "api_key",
		"api_key": "sk-owner-SECRET-9999", "base_url": "https://owner.example/v1",
	}, owner)
	if r.code != 200 {
		t.Fatalf("create owner personal account: %d %s", r.code, r.raw)
	}
	ownerPersonalID := r.body["account"].(map[string]any)["id"].(string)

	// (b) Add a personal codex account for ana -> codex becomes available via personal union,
	// with ONLY ana's personal account, account_server_allowed: false, and default_account = ana's personal account.
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Personal Codex", "harness": "codex", "method": "api_key",
		"api_key": "sk-ana-SECRET-2222", "base_url": "https://ana.example/v1",
	}, ana)
	if r.code != 200 {
		t.Fatalf("create ana personal account: %d %s", r.code, r.raw)
	}
	anaPersonalID := r.body["account"].(map[string]any)["id"].(string)

	r = gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, ana)
	if r.code != 200 {
		t.Fatalf("GET presets (b): %d %s", r.code, r.raw)
	}
	codexB := findPreset(t, r.body["presets"].([]any), "codex")
	if codexB["available"] != true || codexB["project_enabled"] != false ||
		codexB["personal_available"] != true || codexB["availability_source"] != "personal" {
		t.Fatalf("scenario (b) availability mismatch: %#v", codexB)
	}
	if codexB["account_server_allowed"] != false || codexB["default_account"] != anaPersonalID {
		t.Fatalf("scenario (b) default/server mismatch: server_allowed=%v default=%v want=%s",
			codexB["account_server_allowed"], codexB["default_account"], anaPersonalID)
	}
	optsB, _ := codexB["account_options"].([]any)
	if len(optsB) != 1 {
		t.Fatalf("scenario (b) expected exactly 1 personal account option, got %#v", optsB)
	}
	opt0 := optsB[0].(map[string]any)
	if opt0["id"] != anaPersonalID || opt0["scope"] != "personal" || opt0["ready"] != true {
		t.Fatalf("scenario (b) unexpected option: %#v", opt0)
	}

	// (c) Launch enforcement on project-disabled codex:
	// - With ana's personal account -> SUCCEEDS (200)
	// - With no account -> REJECTED (403)
	// - With "server" -> REJECTED (403)
	// - With server account ID -> REJECTED (403)
	// - With project account ID -> REJECTED (403)
	// - With owner's personal account ID -> REJECTED (403)
	for _, tc := range []struct {
		name string
		acct string
	}{
		{"empty account", ""},
		{"server sentinel", "server"},
		{"server account", serverAcctID},
		{"project account", projectAcctID},
		{"other user personal account", ownerPersonalID},
	} {
		body := map[string]any{"platform": "codex", "title": "Reject " + tc.name}
		if tc.acct != "" {
			body["model_account"] = tc.acct
		}
		res := gpuCall(t, app, "POST", "/api/agent-sessions", body, ana)
		if res.code != 403 {
			t.Fatalf("scenario (c) %s: got HTTP %d (%s), want 403", tc.name, res.code, res.raw)
		}
	}
	okLaunch := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{
		"platform":      "codex",
		"title":         "Personal Codex Session",
		"model_account": anaPersonalID,
	}, ana)
	if okLaunch.code != 200 {
		t.Fatalf("scenario (c) personal launch failed: %d %s", okLaunch.code, okLaunch.raw)
	}
	sess := okLaunch.body["session"].(map[string]any)
	if sess["model_account"] != anaPersonalID {
		t.Fatalf("scenario (c) launched session account=%v, want %s", sess["model_account"], anaPersonalID)
	}

	// (d) Project disables codex, ana has personal account AND personal settings sets enabled: false -> stays disabled.
	r = gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{
		"scope":     "agents",
		"providers": map[string]any{"codex": map[string]any{"enabled": false}},
	}, ana)
	if r.code != 200 {
		t.Fatalf("personal disable codex: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, ana)
	if r.code != 200 {
		t.Fatalf("GET presets (d): %d %s", r.code, r.raw)
	}
	codexD := findPreset(t, r.body["presets"].([]any), "codex")
	if codexD["available"] != false || codexD["disabled"] != "personal" ||
		codexD["personal_available"] != false || codexD["availability_source"] != "" {
		t.Fatalf("scenario (d) mismatch: %#v", codexD)
	}
	blockedD := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{
		"platform":      "codex",
		"title":         "Should Be Blocked By Personal Disable",
		"model_account": anaPersonalID,
	}, ana)
	if blockedD.code != 403 {
		t.Fatalf("scenario (d) launch with personal disable: got %d (%s), want 403", blockedD.code, blockedD.raw)
	}

	// Re-enable in both personal & project -> availability_source == "both", and both personal & project accounts show up.
	if r := gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{
		"scope":     "agents",
		"providers": map[string]any{"codex": map[string]any{"enabled": true}},
	}, ana); r.code != 200 {
		t.Fatalf("personal re-enable: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", "/api/project/settings", map[string]any{
		"agents": map[string]any{
			"providers": map[string]any{"codex": map[string]any{"enabled": true}},
		},
	}, owner); r.code != 200 {
		t.Fatalf("project re-enable: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, ana)
	if r.code != 200 {
		t.Fatalf("GET presets (both): %d %s", r.code, r.raw)
	}
	codexBoth := findPreset(t, r.body["presets"].([]any), "codex")
	if codexBoth["available"] != true || codexBoth["project_enabled"] != true ||
		codexBoth["personal_available"] != true || codexBoth["availability_source"] != "both" {
		t.Fatalf("scenario (both) mismatch: %#v", codexBoth)
	}
	if len(codexBoth["account_options"].([]any)) < 2 {
		t.Fatalf("scenario (both) expected personal + project/server accounts, got %#v", codexBoth["account_options"])
	}
}
