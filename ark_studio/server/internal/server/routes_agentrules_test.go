// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"
	"testing"
)

// T-0053: rules are composed from the catalog and the two scopes' settings;
// people change them, agents read them.
func TestAgentRulesSettingsAndAgentRead(t *testing.T) {
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir()) // personal rule files
	app, _ := localGPUApp(t)
	agent := map[string]string{"Authorization": "Bearer " + app.AgentToken()}

	r := gpuCall(t, app, "GET", "/api/agent-rules", nil, nil)
	if r.code != 200 || !strings.Contains(r.raw, `"catalog"`) || !strings.Contains(r.raw, "P1. Plans need my approval") {
		t.Fatalf("GET defaults: %d %s", r.code, r.raw)
	}
	eff, _ := r.body["effective"].(map[string]any)
	v0, _ := eff["version"].(string)

	r = gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{"scope": "personal", "settings": map[string]any{
		"rules": map[string]any{"plan-approval": map[string]any{"enabled": false}}}}, nil)
	if r.code != 200 || !strings.Contains(r.raw, "Plans do not need my approval") {
		t.Fatalf("POST personal: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{"scope": "project", "settings": map[string]any{
		"rules":  map[string]any{"no-kill-by-name": map[string]any{"enabled": true}},
		"custom": []any{map[string]any{"id": "no-periods", "enabled": true, "text": map[string]any{"en": "Promo copy has no full stops."}}}}}, nil)
	if r.code != 200 {
		t.Fatalf("POST project: %d %s", r.code, r.raw)
	}

	r = gpuCall(t, app, "GET", "/api/agent/v1/rules", nil, agent)
	if r.code != 200 {
		t.Fatalf("agent GET: %d %s", r.code, r.raw)
	}
	v1, _ := r.body["version"].(string)
	for _, want := range []string{"Plans do not need my approval", "by PID", "Promo copy has no full stops."} {
		if !strings.Contains(r.raw, want) {
			t.Fatalf("agent rules miss %q: %s", want, r.raw)
		}
	}
	if v1 == "" || v1 == v0 {
		t.Fatalf("version %q did not change from %q", v1, v0)
	}
	if r = gpuCall(t, app, "GET", "/api/agent/v1/rules?lang=zh", nil, agent); !strings.Contains(r.raw, "核心规则") {
		t.Fatalf("zh lines: %s", r.raw)
	}

	// Required rules cannot be switched off, agents cannot change rules,
	// unknown scopes are refused.
	for _, bad := range []struct {
		body    map[string]any
		headers map[string]string
		code    int
	}{
		{map[string]any{"scope": "personal", "settings": map[string]any{"rules": map[string]any{"progress-body": map[string]any{"enabled": false}}}}, nil, 400},
		{map[string]any{"scope": "personal", "settings": map[string]any{}}, agent, 403},
		{map[string]any{"scope": "org", "settings": map[string]any{}}, nil, 400},
	} {
		if r = gpuCall(t, app, "POST", "/api/agent-rules", bad.body, bad.headers); r.code != bad.code {
			t.Fatalf("%v: want %d, got %d %s", bad.body, bad.code, r.code, r.raw)
		}
	}
}

// D-0683: unified preference rules resolve default -> project -> personal
// and both scopes accept any preference rule via POST /api/agent-rules.
func TestAgentRulesProjectBaseAndPersonalOverride(t *testing.T) {
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	app, _ := localGPUApp(t)
	agent := map[string]string{"Authorization": "Bearer " + app.AgentToken()}

	// Project sets baseline for plan-approval (formerly personal-only) and plain-acceptance-summary.
	r := gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{
		"scope": "project",
		"settings": map[string]any{
			"rules": map[string]any{
				"plan-approval":            map[string]any{"enabled": false},
				"plain-acceptance-summary": map[string]any{"enabled": false},
				"taskspace-git-sync":       map[string]any{"params": map[string]any{"sync_days": "7"}},
			},
		},
	}, nil)
	if r.code != 200 {
		t.Fatalf("POST project baseline: %d %s", r.code, r.raw)
	}

	// Agent sees project baseline with source="project".
	r = gpuCall(t, app, "GET", "/api/agent/v1/rules", nil, agent)
	if r.code != 200 {
		t.Fatalf("GET agent rules after project save: %d %s", r.code, r.raw)
	}
	if !strings.Contains(r.raw, "Plans do not need my approval") || !strings.Contains(r.raw, "at least 7 days") {
		t.Fatalf("project baseline missing in agent rules: %s", r.raw)
	}
	findSource := func(resp map[string]any, id string) string {
		rules, _ := resp["rules"].([]any)
		for _, item := range rules {
			m, _ := item.(map[string]any)
			if m["id"] == id {
				s, _ := m["source"].(string)
				return s
			}
		}
		return ""
	}
	if got := findSource(r.body, "plan-approval"); got != "project" {
		t.Fatalf("plan-approval source after project off: want project, got %q", got)
	}
	if got := findSource(r.body, "plain-acceptance-summary"); got != "project" {
		t.Fatalf("plain-acceptance-summary source after project off: want project, got %q", got)
	}

	// Personal overrides plan-approval back to true and sync_days to 5 while leaving plain-acceptance-summary inherited from project.
	r = gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{
		"scope": "personal",
		"settings": map[string]any{
			"rules": map[string]any{
				"plan-approval":      map[string]any{"enabled": true},
				"taskspace-git-sync": map[string]any{"params": map[string]any{"sync_days": "5"}},
			},
		},
	}, nil)
	if r.code != 200 {
		t.Fatalf("POST personal override: %d %s", r.code, r.raw)
	}

	r = gpuCall(t, app, "GET", "/api/agent/v1/rules", nil, agent)
	if r.code != 200 {
		t.Fatalf("GET agent rules after personal override: %d %s", r.code, r.raw)
	}
	if !strings.Contains(r.raw, "Plans need my approval") || !strings.Contains(r.raw, "at least 5 days") || !strings.Contains(r.raw, "concise technical wording") {
		t.Fatalf("expected personal override + inherited project off: %s", r.raw)
	}
	if got := findSource(r.body, "plan-approval"); got != "personal" {
		t.Fatalf("plan-approval source: want personal, got %q", got)
	}
	if got := findSource(r.body, "taskspace-git-sync"); got != "personal" {
		t.Fatalf("taskspace-git-sync source: want personal, got %q", got)
	}
	if got := findSource(r.body, "plain-acceptance-summary"); got != "project" {
		t.Fatalf("plain-acceptance-summary source should stay project: want project, got %q", got)
	}
}
