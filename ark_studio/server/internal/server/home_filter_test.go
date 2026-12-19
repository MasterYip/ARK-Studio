// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// "Home shows" (prefs.home_filter): GET /api/project/overview draws the
// signed-in person's filter (one for every project), query parameters
// override it, and the default is the newest 500 nodes.  The old
// per-project shape is still read and an old client's patch converted.

import (
	"fmt"
	"testing"
)

func TestOverviewFollowsHomeFilter(t *testing.T) {
	t.Parallel()
	app, p := chatScopeApp(t)
	for i := 0; i < 6; i++ {
		if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": fmt.Sprintf("t%d", i)}, nil); r.code != 200 {
			t.Fatalf("create: %d %s", r.code, r.raw)
		}
	}
	graph := func(target string) map[string]any {
		t.Helper()
		r := gpuCall(t, app, "GET", target, nil, nil)
		if r.code != 200 {
			t.Fatalf("%s: %d %s", target, r.code, r.raw)
		}
		return r.body["graph"].(map[string]any)
	}
	g := graph("/api/project/overview")
	filter := g["filter"].(map[string]any)
	if filter["limit"] != float64(500) || g["limit"] != float64(500) || g["total"] == nil || g["matched"] == nil {
		t.Fatalf("default filter: %v", g)
	}
	total := g["total"].(float64)
	r := gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": map[string]any{"home_filter": map[string]any{
		"limit": 2, "types": []string{"task"}, "statuses": []string{}, "days": 0}}}, nil)
	if r.code != 200 {
		t.Fatalf("save prefs: %d %s", r.code, r.raw)
	}
	prefs := r.body["profile"].(map[string]any)["prefs"].(map[string]any)
	if hf := prefs["home_filter"].(map[string]any); hf["limit"] != float64(2) || hf[p.ID()] != nil {
		t.Fatalf("prefs echoed: %v", prefs)
	}
	g = graph("/api/project/overview")
	if len(g["nodes"].([]any)) != 2 || g["total"] != total || g["matched"] != float64(6) {
		t.Fatalf("saved filter applied: %v", g)
	}
	// graph_limit=0 (all) overrides the saved limit; the saved types stay.
	g = graph("/api/project/overview?graph_limit=0")
	if len(g["nodes"].([]any)) != 6 {
		t.Fatalf("query overrides the limit: %d", len(g["nodes"].([]any)))
	}
	if g = graph("/api/project/overview?graph_limit=0&graph_types=task,note"); len(g["nodes"].([]any)) != int(total) {
		t.Fatalf("and the types: %d of %v", len(g["nodes"].([]any)), total)
	}
	g = graph("/api/project/overview?graph_limit=3")
	if len(g["nodes"].([]any)) != 3 {
		t.Fatalf("graph_limit=3: %d", len(g["nodes"].([]any)))
	}
	for _, bad := range []any{map[string]any{"limit": -4}, map[string]any{p.ID(): map[string]any{"limit": -4}}, "x"} {
		if r := gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": map[string]any{"home_filter": bad}}, nil); r.code != 400 {
			t.Fatalf("invalid filter %v: %d %s", bad, r.code, r.raw)
		}
	}
	// A type this project does not have matches nothing, without an error.
	gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": map[string]any{"home_filter": map[string]any{"types": []string{"no_such_type"}}}}, nil)
	if g = graph("/api/project/overview"); len(g["nodes"].([]any)) != 0 || g["total"] != total {
		t.Fatalf("unknown type: %v", g)
	}
	gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": map[string]any{"home_filter": nil}}, nil)
	if g = graph("/api/project/overview"); g["limit"] != float64(500) {
		t.Fatalf("null restores the default: %v", g["limit"])
	}
}

func TestOverviewReadsOldHomeFilterMap(t *testing.T) {
	t.Parallel()
	app, p := chatScopeApp(t)
	for i := 0; i < 4; i++ {
		if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": fmt.Sprintf("t%d", i)}, nil); r.code != 200 {
			t.Fatalf("create: %d %s", r.code, r.raw)
		}
	}
	me := gpuCall(t, app, "GET", "/api/me", nil, nil)
	user, _ := me.body["profile"].(map[string]any)["username"].(string)
	if user == "" {
		t.Fatalf("no profile: %s", me.raw)
	}
	setStored := func(prefs string) {
		t.Helper()
		if err := app.Org.DB.Exec("UPDATE users SET prefs_json='" + prefs + "' WHERE username='" + user + "'"); err != nil {
			t.Fatal(err)
		}
	}
	limit := func() float64 {
		t.Helper()
		r := gpuCall(t, app, "GET", "/api/project/overview", nil, nil)
		if r.code != 200 {
			t.Fatalf("overview: %d %s", r.code, r.raw)
		}
		return r.body["graph"].(map[string]any)["limit"].(float64)
	}
	// The project's own entry.
	setStored(`{"home_filter": {"aaa_other": {"limit": 1000}, "` + p.ID() + `": {"limit": 3}}}`)
	if l := limit(); l != 3 {
		t.Fatalf("own entry: %v", l)
	}
	// GET /api/me returns the old shape for the client to convert.
	me = gpuCall(t, app, "GET", "/api/me", nil, nil)
	hf := me.body["profile"].(map[string]any)["prefs"].(map[string]any)["home_filter"].(map[string]any)
	if hf[p.ID()] == nil || hf["aaa_other"] == nil {
		t.Fatalf("old shape read: %v", hf)
	}
	// No entry for this project: the first one.
	setStored(`{"home_filter": {"aaa_other": {"limit": 1000}, "zzz_other": {"limit": 200}}}`)
	if l := limit(); l != 1000 {
		t.Fatalf("first entry: %v", l)
	}
	// The next save writes the new shape only.
	r := gpuCall(t, app, "PATCH", "/api/me", map[string]any{"prefs": map[string]any{"home_filter": map[string]any{
		p.ID(): map[string]any{"limit": 2}}}}, nil)
	if r.code != 200 {
		t.Fatalf("old client patch: %d %s", r.code, r.raw)
	}
	hf = r.body["profile"].(map[string]any)["prefs"].(map[string]any)["home_filter"].(map[string]any)
	if hf["limit"] != float64(2) || len(hf) != 4 {
		t.Fatalf("stored as one filter: %v", hf)
	}
	if l := limit(); l != 2 {
		t.Fatalf("after save: %v", l)
	}
}
