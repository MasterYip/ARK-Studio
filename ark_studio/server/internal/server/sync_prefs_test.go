// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// prefs.shortcuts and prefs.guidance (D-0055): keyboard shortcuts and the
// guided tour's progress follow the account; so do prefs.editor and
// prefs.experiments (editor preferences, experimental switches).

import (
	"strings"
	"testing"
)

func TestShortcutAndGuidancePrefs(t *testing.T) {
	t.Parallel()
	app, _ := chatScopeApp(t)
	save := func(prefs map[string]any) gpuReply {
		t.Helper()
		return gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": prefs}, nil)
	}
	prefsOf := func(r gpuReply) map[string]any {
		t.Helper()
		if r.code != 200 {
			t.Fatalf("%d %s", r.code, r.raw)
		}
		return r.body["profile"].(map[string]any)["prefs"].(map[string]any)
	}
	shortcuts := map[string]any{
		"actions": map[string]any{"palette": "Ctrl+Shift+P", "editorFoldAll": "Ctrl+K Ctrl+0"},
		"tags":    map[string]any{" idea ": "Alt+1"},
	}
	p := prefsOf(save(map[string]any{"shortcuts": shortcuts, "guidance": map[string]any{"status": "paused", "step": 3}}))
	got := p["shortcuts"].(map[string]any)
	if got["actions"].(map[string]any)["palette"] != "Ctrl+Shift+P" || got["tags"].(map[string]any)["idea"] != "Alt+1" {
		t.Fatalf("shortcuts: %v", got)
	}
	if g := p["guidance"].(map[string]any); g["status"] != "paused" || g["step"] != float64(3) {
		t.Fatalf("guidance: %v", g)
	}
	// Another preference leaves them in place.
	p = prefsOf(save(map[string]any{"lang": "en"}))
	if p["shortcuts"] == nil || p["guidance"] == nil {
		t.Fatalf("kept: %v", p)
	}
	// An empty object is kept (all defaults); null clears.
	p = prefsOf(save(map[string]any{"shortcuts": map[string]any{"actions": map[string]any{}, "tags": map[string]any{}}}))
	if s, ok := p["shortcuts"].(map[string]any); !ok || len(s) != 0 {
		t.Fatalf("empty: %v", p["shortcuts"])
	}
	p = prefsOf(save(map[string]any{"shortcuts": nil, "guidance": nil}))
	if _, has := p["shortcuts"]; has {
		t.Fatalf("cleared: %v", p)
	}
	if _, has := p["guidance"]; has {
		t.Fatalf("cleared: %v", p)
	}
	tooMany := map[string]any{}
	for i := 0; i < 101; i++ {
		tooMany["a"+strings.Repeat("x", i%5)+string(rune('a'+i%26))+string(rune('a'+i/26))] = "Alt+X"
	}
	for _, bad := range []map[string]any{
		{"shortcuts": "Ctrl+P"},
		{"shortcuts": map[string]any{"other": 1}},
		{"shortcuts": map[string]any{"actions": map[string]any{"bad name": "Alt+X"}}},
		{"shortcuts": map[string]any{"actions": map[string]any{"palette": strings.Repeat("K", 65)}}},
		{"shortcuts": map[string]any{"actions": map[string]any{"palette": "Ctrl+\n"}}},
		{"shortcuts": map[string]any{"actions": tooMany}},
		{"shortcuts": map[string]any{"tags": map[string]any{"  ": "Alt+1"}}},
		{"shortcuts": map[string]any{"tags": map[string]any{"idea": 1}}},
		{"guidance": map[string]any{"status": "done", "step": 0}},
		{"guidance": map[string]any{"status": "paused", "step": 1.5}},
		{"guidance": map[string]any{"status": "paused", "step": 99}},
		{"guidance": map[string]any{"status": "paused", "extra": true}},
	} {
		if r := save(bad); r.code != 400 {
			t.Fatalf("%v: %d %s", bad, r.code, r.raw)
		}
	}
}

func TestEditorAndExperimentSyncPrefs(t *testing.T) {
	t.Parallel()
	app, _ := chatScopeApp(t)
	save := func(prefs map[string]any) gpuReply {
		t.Helper()
		return gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": prefs}, nil)
	}
	r := save(map[string]any{"editor": map[string]any{"view_first": false, "auto_reveal": true},
		"experiments": map[string]any{"agent_messages": false}})
	if r.code != 200 {
		t.Fatalf("%d %s", r.code, r.raw)
	}
	p := r.body["profile"].(map[string]any)["prefs"].(map[string]any)
	if e := p["editor"].(map[string]any); e["view_first"] != false || e["auto_reveal"] != true || len(e) != 2 {
		t.Fatalf("editor: %v", e)
	}
	if x := p["experiments"].(map[string]any); x["agent_messages"] != false {
		t.Fatalf("experiments: %v", x)
	}
	me := gpuCall(t, app, "GET", "/api/me", nil, nil)
	if p := me.body["profile"].(map[string]any)["prefs"].(map[string]any); p["editor"] == nil || p["experiments"] == nil {
		t.Fatalf("read back: %v", p)
	}
	for _, bad := range []map[string]any{
		{"editor": map[string]any{"view_first": 0}},
		{"editor": map[string]any{"unknown": true}},
		{"editor": true},
		{"experiments": map[string]any{"agent_messages": "0"}},
		{"experiments": map[string]any{"other": true}},
	} {
		if r := save(bad); r.code != 400 {
			t.Fatalf("%v: %d %s", bad, r.code, r.raw)
		}
	}
	r = save(map[string]any{"editor": nil, "experiments": nil})
	p = r.body["profile"].(map[string]any)["prefs"].(map[string]any)
	if _, has := p["editor"]; has {
		t.Fatalf("cleared: %v", p)
	}
	if _, has := p["experiments"]; has {
		t.Fatalf("cleared: %v", p)
	}
}

func TestOnboardingSyncPrefsAndProfileCreatedAt(t *testing.T) {
	t.Parallel()
	app, _ := chatScopeApp(t)
	me := gpuCall(t, app, "GET", "/api/me", nil, nil)
	if me.code != 200 {
		t.Fatalf("GET /api/me: %d %s", me.code, me.raw)
	}
	prof := me.body["profile"].(map[string]any)
	if ca, _ := prof["created_at"].(string); strings.TrimSpace(ca) == "" {
		t.Fatalf("expected profile.created_at, got %v", prof)
	}
	save := func(prefs map[string]any) gpuReply {
		t.Helper()
		return gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": prefs}, nil)
	}
	r := save(map[string]any{"onboarding": map[string]any{"completed_at": "2026-12-10T15:40:00Z"}})
	if r.code != 200 {
		t.Fatalf("save onboarding: %d %s", r.code, r.raw)
	}
	ob := r.body["profile"].(map[string]any)["prefs"].(map[string]any)["onboarding"].(map[string]any)
	if ob["completed_at"] != "2026-12-10T15:40:00Z" {
		t.Fatalf("onboarding: %v", ob)
	}
	r = save(map[string]any{"lang": "zh"})
	if r.code != 200 || r.body["profile"].(map[string]any)["prefs"].(map[string]any)["onboarding"] == nil {
		t.Fatalf("kept onboarding: %d %s", r.code, r.raw)
	}
	r = save(map[string]any{"onboarding": nil})
	if r.code != 200 {
		t.Fatalf("clear onboarding: %d %s", r.code, r.raw)
	}
	if _, has := r.body["profile"].(map[string]any)["prefs"].(map[string]any)["onboarding"]; has {
		t.Fatalf("expected onboarding cleared: %v", r.body["profile"])
	}
	for _, bad := range []map[string]any{
		{"onboarding": "yes"},
		{"onboarding": map[string]any{"completed_at": 123}},
		{"onboarding": map[string]any{"completed_at": "2026", "extra": true}},
		{"onboarding": map[string]any{"completed_at": strings.Repeat("x", 65)}},
	} {
		if br := save(bad); br.code != 400 {
			t.Fatalf("%v: %d %s", bad, br.code, br.raw)
		}
	}
}
