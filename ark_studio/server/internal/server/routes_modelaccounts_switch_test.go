// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"
	"testing"

	"arkstudio/go/internal/modelaccounts"
)

// Switching policy, the server setup's proxy and the quota action.
func TestModelAccountsSwitchingSettings(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	owner["X-ARK-Project"] = projectID
	ana := sessionCookie(app, "ana")

	mk := func(label string) string {
		r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": label, "harness": "codex", "method": "api_key",
			"key_env": "RELAY_KEY", "all_members": true, "all_projects": true}, owner)
		if r.code != 200 {
			t.Fatalf("create: %d %s", r.code, r.raw)
		}
		return r.body["account"].(map[string]any)["id"].(string)
	}
	a, b := mk("A"), mk("B")

	r := gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	sw := r.body["switching"].(map[string]any)
	codex := sw["codex"].(map[string]any)
	if codex["effective_mode"] != "ask" || len(codex["candidates"].([]any)) != 2 { // no host sign-in here: no "server" pseudo-entry for codex (D-0390)
		t.Fatalf("defaults: %s", r.raw)
	}
	if p, _ := r.body["project"].(map[string]any); p == nil || p["id"] != projectID {
		t.Fatalf("current project: %v", r.body["project"])
	}

	body := map[string]any{
		"switching":      map[string]any{"default": map[string]any{"mode": "never", "new_sessions": "round_robin"}, "codex": map[string]any{"mode": "auto", "order": []any{b, "server", a}}},
		"server_proxies": map[string]any{"codex": "http://proxy.example:3128", "claude": "direct"},
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, body, ana); r.code != 403 {
		t.Fatalf("member: %d", r.code)
	}
	r = gpuCall(t, app, "POST", modelAccountsSettingsPath, body, owner)
	if r.code != 200 {
		t.Fatalf("save: %d %s", r.code, r.raw)
	}
	sw = r.body["switching"].(map[string]any)
	codex = sw["codex"].(map[string]any)
	cands := codex["candidates"].([]any)
	if codex["effective_mode"] != "auto" || codex["effective_new_sessions"] != "round_robin" || cands[0] != b || len(cands) != 2 || cands[1] != a ||
		sw["claude"].(map[string]any)["effective_mode"] != "never" {
		t.Fatalf("saved: %s", r.raw)
	}
	for _, x := range r.body["default_setup"].([]any) {
		setup := x.(map[string]any)
		want := map[string]string{"codex": "http://proxy.example:3128", "claude": "direct"}[setup["harness"].(string)]
		if setup["proxy"] != want {
			t.Fatalf("server proxy of %v: %v", setup["harness"], setup["proxy"])
		}
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"switching": map[string]any{"codex": map[string]any{"mode": "maybe"}}}, owner); r.code != 400 {
		t.Fatalf("bad mode: %d", r.code)
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"server_proxies": map[string]any{"codex": "http://u:p@proxy.example:1"}}, owner); r.code != 400 {
		t.Fatalf("proxy with a password: %d", r.code)
	}
	// Quota is read for Antigravity sign-ins only.
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+a+"/quota", nil, owner); r.code != 400 {
		t.Fatalf("quota of a key account: %d %s", r.code, r.raw)
	}
	// Removing an account takes it out of the order; a cooldown can be cleared.
	modelaccounts.NoteCooldown(a, modelaccounts.Now().Add(3600e9))
	r = gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	for _, x := range r.body["accounts"].([]any) {
		acc := x.(map[string]any)
		if acc["id"] == a && acc["cooldown_until"] == "" {
			t.Fatal("cooldown not shown")
		}
	}
	r = gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"clear_cooldown": map[string]any{"harness": "codex", "id": a}}, owner)
	if r.code != 200 || modelaccounts.CoolingDown(a) {
		t.Fatalf("clear cooldown: %d", r.code)
	}
	r = gpuCall(t, app, "POST", modelAccountsPath+"/"+b+"/delete", nil, owner)
	if r.code != 200 || strings.Contains(strings.Join(anyStr(r.body["switching"].(map[string]any)["codex"].(map[string]any)["order"]), ","), b) {
		t.Fatalf("delete: %d %s", r.code, r.raw)
	}
}

func anyStr(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
