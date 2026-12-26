// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go-only (T-0865): profile prefs.home_layout (Home widget layout, hidden
// widgets and feed modes) round-trips through PATCH /api/me, GET /api/me and
// GET /api/bootstrap; null or {} clears it and invalid input is refused.

import "testing"

func TestProfileHomeLayoutPrefs(t *testing.T) {
	t.Parallel()
	app, _ := activityApp(t, "Home Layout")
	patch := func(prefs map[string]any) gpuReply {
		return gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": prefs}, nil)
	}
	profilePrefs := func(r gpuReply) map[string]any {
		t.Helper()
		profile, ok := r.body["profile"].(map[string]any)
		if !ok {
			t.Fatalf("no profile in %d %s", r.code, r.raw)
		}
		prefs, ok := profile["prefs"].(map[string]any)
		if !ok {
			t.Fatalf("no profile.prefs in %s", r.raw)
		}
		return prefs
	}

	// Absence of prefs.home_layout is the client default.
	me := gpuCall(t, app, "GET", "/api/me", nil, nil)
	if me.code != 200 {
		t.Fatalf("GET /api/me: %d %s", me.code, me.raw)
	}
	if _, has := profilePrefs(me)["home_layout"]; has {
		t.Fatalf("default profile should not store home_layout: %s", me.raw)
	}

	layout := map[string]any{
		"v":      1,
		"order":  []any{"hero", "pulse", "starter", "monitors", "agents", "gpu", "devices", "quota_health", "cost_budget", "checklist", "feed", "pipeline", "team", "due", "research", "support", "activity"},
		"hidden": []any{},
		"feed":   map[string]any{"simple": "waterfall", "full": "lines"},
	}
	r := patch(map[string]any{"lang": "zh", "theme": "dark", "home_layout": layout})
	if r.code != 200 {
		t.Fatalf("save home_layout: %d %s", r.code, r.raw)
	}
	prefs := profilePrefs(r)
	saved, ok := prefs["home_layout"].(map[string]any)
	if !ok {
		t.Fatalf("home_layout not echoed: %s", r.raw)
	}
	if saved["v"] != float64(1) || len(saved["order"].([]any)) != 17 || len(saved["hidden"].([]any)) != 0 {
		t.Fatalf("echoed home_layout = %v", saved)
	}
	feed := saved["feed"].(map[string]any)
	if feed["simple"] != "waterfall" || feed["full"] != "lines" {
		t.Fatalf("echoed feed = %v", feed)
	}
	if prefs["lang"] != "zh" || prefs["theme"] != "dark" {
		t.Fatalf("other prefs lost: %v", prefs)
	}

	// v2 free-form widget board (T-0873): overlapping widgets are normalized
	// deterministically and preset/feed survive the round-trip.
	layoutV2 := map[string]any{
		"v": 2,
		"widgets": []any{
			map[string]any{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": false},
			map[string]any{"id": "pulse", "x": 7, "y": 0, "w": 5, "h": 3, "hidden": false},
			map[string]any{"id": "plugin:ops-radar:deploy_status", "x": 0, "y": 3, "w": 6, "h": 4, "hidden": false},
			map[string]any{"id": "feed", "x": 0, "y": 7, "w": 12, "h": 6, "hidden": false},
			map[string]any{"id": "cost_budget", "x": 0, "y": 13, "w": 12, "h": 2, "hidden": true},
		},
		"feed":           map[string]any{"simple": "reading", "full": "lines"},
		"preset":         "current",
		"autoFillWidth":  false,
		"autoFillHeight": false,
	}
	r = patch(map[string]any{"home_layout": layoutV2})
	if r.code != 200 {
		t.Fatalf("save home_layout v2: %d %s", r.code, r.raw)
	}
	saved, ok = profilePrefs(r)["home_layout"].(map[string]any)
	if !ok {
		t.Fatalf("v2 home_layout not echoed: %s", r.raw)
	}
	if saved["v"] != float64(2) || len(saved["widgets"].([]any)) != 5 || saved["preset"] != "current" ||
		saved["autoFillWidth"] != false || saved["autoFillHeight"] != false {
		t.Fatalf("echoed v2 home_layout = %v", saved)
	}
	feed = saved["feed"].(map[string]any)
	if feed["simple"] != "reading" || feed["full"] != "lines" {
		t.Fatalf("echoed v2 feed = %v", feed)
	}

	// A later unrelated PATCH keeps the layout.
	r = patch(map[string]any{"theme": "light"})
	if r.code != 200 {
		t.Fatalf("theme patch: %d %s", r.code, r.raw)
	}
	if _, ok := profilePrefs(r)["home_layout"].(map[string]any); !ok || profilePrefs(r)["theme"] != "light" {
		t.Fatalf("layout not preserved on unrelated patch: %s", r.raw)
	}

	// Invalid values are 400 PROFILE_INVALID and leave the saved layout.
	bad := []any{
		map[string]any{"v": 2, "order": []any{"hero"}, "hidden": []any{}},
		map[string]any{"v": 3, "widgets": []any{}},
		map[string]any{"v": 2, "widgets": []any{map[string]any{"id": "nope", "x": 0, "y": 0, "w": 4, "h": 3}}},
		map[string]any{"v": 2, "widgets": []any{map[string]any{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": true, "extra": 1}}},
		map[string]any{"v": 2, "widgets": []any{map[string]any{"id": "feed", "x": 0, "y": 0, "w": 12, "h": 6, "hidden": true}}},
		map[string]any{"v": 2, "widgets": []any{map[string]any{"id": "hero", "x": 8, "y": 0, "w": 7, "h": 3}}},
		map[string]any{"v": 2, "widgets": []any{}, "preset": "fancy"},
		map[string]any{"v": 2, "widgets": []any{}, "autoFillWidth": "no"},
		map[string]any{"v": 2, "widgets": []any{}, "autoFillHeight": 0},
		map[string]any{"v": 1, "order": []any{"hero", "hero"}, "hidden": []any{}},
		map[string]any{"v": 1, "order": []any{"hero"}, "hidden": []any{"feed"}},
		map[string]any{"v": 1, "order": []any{"Bad Id"}, "hidden": []any{}},
		map[string]any{"v": 1, "order": []any{"hero"}, "hidden": []any{}, "feed": map[string]any{"simple": "reading", "full": "grid"}},
		"home layout",
	}
	for _, value := range bad {
		r := patch(map[string]any{"home_layout": value})
		if r.code != 400 || r.errCode() != "PROFILE_INVALID" {
			t.Fatalf("invalid home_layout %v: %d %s", value, r.code, r.raw)
		}
	}
	me = gpuCall(t, app, "GET", "/api/me", nil, nil)
	if _, ok := profilePrefs(me)["home_layout"].(map[string]any); !ok {
		t.Fatalf("invalid patch changed saved home_layout: %s", me.raw)
	}

	// GET /api/bootstrap carries profile.prefs.home_layout.
	boot := gpuCall(t, app, "GET", "/api/bootstrap", nil, nil)
	if boot.code != 200 {
		t.Fatalf("GET /api/bootstrap: %d %s", boot.code, boot.raw)
	}
	bootProfile, ok := boot.body["profile"].(map[string]any)
	if !ok {
		t.Fatalf("no profile in bootstrap: %.200s", boot.raw)
	}
	bootPrefs := bootProfile["prefs"].(map[string]any)
	bootLayout, ok := bootPrefs["home_layout"].(map[string]any)
	if !ok || bootLayout["v"] != float64(2) {
		t.Fatalf("bootstrap profile.prefs.home_layout = %v", bootPrefs)
	}

	// null clears it; other preferences stay.
	r = patch(map[string]any{"home_layout": nil})
	if r.code != 200 {
		t.Fatalf("clear home_layout: %d %s", r.code, r.raw)
	}
	prefs = profilePrefs(r)
	if _, has := prefs["home_layout"]; has {
		t.Fatalf("null did not clear home_layout: %s", r.raw)
	}
	if prefs["lang"] != "zh" || prefs["theme"] != "light" {
		t.Fatalf("clearing home_layout changed other prefs: %v", prefs)
	}
	me = gpuCall(t, app, "GET", "/api/me", nil, nil)
	if _, has := profilePrefs(me)["home_layout"]; has {
		t.Fatalf("GET /api/me still has cleared home_layout: %s", me.raw)
	}

	// An empty object clears too.
	if r = patch(map[string]any{"home_layout": layout}); r.code != 200 {
		t.Fatalf("save again: %d %s", r.code, r.raw)
	}
	r = patch(map[string]any{"home_layout": map[string]any{}})
	if r.code != 200 {
		t.Fatalf("clear with {}: %d %s", r.code, r.raw)
	}
	if _, has := profilePrefs(r)["home_layout"]; has {
		t.Fatalf("{} did not clear home_layout: %s", r.raw)
	}
}
