// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// POST /api/agent/v1/ask (routes_agentask.go): open decisions with options,
// linked to the task, in one call.

import (
	"strings"
	"testing"
)

func TestAgentAsk(t *testing.T) {
	t.Parallel()
	app, _ := chatScopeApp(t)
	task := trashCreate(t, app, "Release work")
	auth := map[string]string{"Authorization": "Bearer " + app.AgentToken(), "X-Agent-Name": "asker"}
	r := gpuCall(t, app, "POST", agentAskPath, map[string]any{"task": task, "questions": []any{
		map[string]any{"title": "Release 2.1.10?", "context": "The gate passed on prod.", "options": []any{"Release now", "Wait"}},
		map[string]any{"title": "Merge the duplicate folder?"},
	}}, auth)
	if r.code != 200 {
		t.Fatalf("ask: %d %s", r.code, r.raw)
	}
	ds := r.body["decisions"].([]any)
	if len(ds) != 2 {
		t.Fatalf("decisions: %v", r.body)
	}
	first := ds[0].(map[string]any)["uid"].(string)
	if line := r.body["line"].(string); !strings.HasPrefix(line, "Waiting on you: "+first+", ") {
		t.Fatalf("line %q", line)
	}
	u := gpuCall(t, app, "GET", "/api/agent/v1/units/"+first, nil, auth)
	unit, _ := u.body["unit"].(map[string]any)
	if unit == nil {
		unit = u.body
	}
	if unit["type"] != "decision" || unit["status"] != "open" ||
		unit["body"] != "The gate passed on prod.\n\n## Options\n- Release now\n- Wait" {
		t.Fatalf("decision unit: %v", u.raw)
	}
	// No context, no options: an empty body (not "None").
	second := ds[1].(map[string]any)["uid"].(string)
	u2 := gpuCall(t, app, "GET", "/api/agent/v1/units/"+second, nil, auth)
	unit2, _ := u2.body["unit"].(map[string]any)
	if unit2 == nil {
		unit2 = u2.body
	}
	if unit2["body"] != "" {
		t.Fatalf("decision without context: %q", unit2["body"])
	}
	links := agentLinksOf(t, app, auth, first, "?direction=out")
	rels := map[string]bool{}
	for _, l := range links {
		if l["target"] == task {
			rels[l["relation"].(string)] = true
		}
	}
	if !rels["part_of"] || !rels["derived_from"] {
		t.Fatalf("links: %v", links)
	}
	// Bad requests.
	for _, body := range []map[string]any{
		{"questions": []any{map[string]any{"title": "x"}}},
		{"task": task, "questions": []any{}},
		{"task": task, "questions": []any{map[string]any{"title": ""}}},
		{"task": "X-9999", "questions": []any{map[string]any{"title": "x"}}},
	} {
		if r := gpuCall(t, app, "POST", agentAskPath, body, auth); r.code == 200 {
			t.Errorf("accepted %v", body)
		}
	}
	ids := map[string]bool{}
	for _, r := range GoOnlyRoutes {
		ids[r.ID] = true
	}
	if !ids[agentAskGoOnly[0].ID] {
		t.Error("ask missing from GoOnlyRoutes")
	}
}
