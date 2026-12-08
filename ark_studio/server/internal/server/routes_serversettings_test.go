// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Settings › Server: the global Assistant layer and the server environment,
// read-only, for organization admins and owners; never a key.
func TestServerSettings(t *testing.T) {
	private := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", private)
	t.Setenv("DEEPSEEK_API_KEY", "sk-test-global-key-1234")
	t.Setenv("DEEPSEEK_MODEL", "")
	t.Setenv("OPENAI_API_KEY", "sk-openai-test")
	t.Setenv("ARK_PROJECT_ASSISTANT_KEY_ENVS", "")
	if err := os.WriteFile(filepath.Join(private, "assistant.json"), []byte(`{"model": "file-model"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app, _ := authDesktopApp(t)
	r := gpuCall(t, app, "GET", serverSettingsPath, nil, sessionCookie(app, "owner"))
	if r.code != 200 {
		t.Fatalf("owner: %d %s", r.code, r.raw)
	}
	if strings.Contains(r.raw, "sk-test-global-key") || strings.Contains(r.raw, "sk-openai-test") || strings.Contains(r.raw, `"api_key"`) {
		t.Fatalf("a key leaked: %s", r.raw)
	}
	a, _ := r.body["assistant"].(map[string]any)
	src, _ := a["sources"].(map[string]any)
	if a["model"] != "file-model" || src["model"] != "file" || src["base_url"] != "default" ||
		a["has_key"] != true || a["key_source"] != "env" || a["key_env"] != "DEEPSEEK_API_KEY" || a["file_present"] != true {
		t.Fatalf("assistant layer: %+v", a)
	}
	env, _ := r.body["environment"].(map[string]any)
	if env["mode"] != "server" || env["private_dir"] != private {
		t.Fatalf("environment: %+v", env)
	}
	set := map[string]bool{}
	for _, item := range env["key_envs"].([]any) {
		m := item.(map[string]any)
		set[m["name"].(string)] = m["set"] == true
	}
	if !set["OPENAI_API_KEY"] || set["GEMINI_API_KEY"] {
		t.Fatalf("key envs: %+v", set)
	}
	// Members, project admins included, are refused.
	if r := gpuCall(t, app, "GET", serverSettingsPath, nil, sessionCookie(app, "ana")); r.code != 403 {
		t.Fatalf("member: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{"model": "hacked"}, sessionCookie(app, "ana")); r.code != 403 {
		t.Fatalf("member patch: %d %s", r.code, r.raw)
	}

	// Owner can update assistant.json directly from Settings › Server.
	up := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{
		"base_url":         "https://example.invalid/v1/",
		"model":            "custom-global-model",
		"reasoning_effort": "medium",
		"timeout":          120,
		"api_key":          "sk-test-saved-from-ui",
	}, sessionCookie(app, "owner"))
	if up.code != 200 {
		t.Fatalf("owner patch: %d %s", up.code, up.raw)
	}
	if strings.Contains(up.raw, "sk-test-saved-from-ui") {
		t.Fatalf("saved key leaked in response: %s", up.raw)
	}
	ua, _ := up.body["assistant"].(map[string]any)
	usrc, _ := ua["sources"].(map[string]any)
	if ua["base_url"] != "https://example.invalid/v1" || ua["model"] != "custom-global-model" ||
		ua["reasoning_effort"] != "medium" || ua["has_key"] != true || ua["key_source"] != "file" || usrc["model"] != "file" {
		t.Fatalf("updated assistant: %+v", ua)
	}

	// Omitting api_key preserves the saved key; clear_api_key falls back to env.
	keep := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{
		"model": "second-model",
	}, sessionCookie(app, "owner"))
	if keep.code != 200 || keep.body["assistant"].(map[string]any)["key_source"] != "file" {
		t.Fatalf("preserve key failed: %d %s", keep.code, keep.raw)
	}
	cleared := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{
		"clear_api_key": true,
	}, sessionCookie(app, "owner"))
	if cleared.code != 200 || cleared.body["assistant"].(map[string]any)["key_source"] != "env" {
		t.Fatalf("clear key failed: %d %s", cleared.code, cleared.raw)
	}

	// Invalid base_url is rejected with 400.
	bad := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{
		"base_url": "ftp://bad.invalid",
	}, sessionCookie(app, "owner"))
	if bad.code != 400 {
		t.Fatalf("expected 400 for bad base_url, got %d %s", bad.code, bad.raw)
	}
}
