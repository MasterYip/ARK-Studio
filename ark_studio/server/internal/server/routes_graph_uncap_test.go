// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"fmt"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestGetGraphRouteUncappedAndExplicitLimitNewestFirst(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	owner := hdrWithProject(sessionCookie(app, "owner"), projectID)
	var projectPath string
	for _, item := range app.Projects.ListProjects() {
		if item.Value("id") == projectID {
			projectPath, _ = item.Value("path").(string)
			break
		}
	}
	p, err := app.Projects.Open(projectPath)
	if err != nil {
		t.Fatalf("open project %s (%s): %v", projectID, projectPath, err)
	}
	ctx := context.Background()

	beforeResp := gpuCall(t, app, "GET", "/api/graph", nil, owner)
	if beforeResp.code != 200 {
		t.Fatalf("GET /api/graph (before): %d %s", beforeResp.code, beforeResp.raw)
	}
	beforeCount := len(beforeResp.body["nodes"].([]any))

	const total = 750
	const branchTotal = 430
	var lastID float64
	for i := 1; i <= total; i++ {
		tags := []any{}
		if i <= branchTotal {
			tags = []any{"branch:scale-line"}
		}
		u, err := p.Store.CreateUnit(ctx, pyjson.NewObject(
			"type", "note",
			"title", fmt.Sprintf("N-%04d", i),
			"tags", tags,
		), "tester", store.Who{})
		if err != nil {
			t.Fatalf("create unit %d: %v", i, err)
		}
		lastID = float64(u.Value("id").(int64))
	}

	// Omitting limit returns all existing + 750 nodes (no 700 cap).
	r := gpuCall(t, app, "GET", "/api/graph", nil, owner)
	if r.code != 200 {
		t.Fatalf("GET /api/graph: %d %s", r.code, r.raw)
	}
	nodes, _ := r.body["nodes"].([]any)
	if len(nodes) != beforeCount+total {
		t.Fatalf("expected %d nodes from GET /api/graph, got %d", beforeCount+total, len(nodes))
	}

	// Research line HTTP route returns all 430 members (no 400 cap).
	rb := gpuCall(t, app, "GET", "/api/project/branch-topic?name=scale-line", nil, owner)
	if rb.code != 200 {
		t.Fatalf("GET /api/project/branch-topic?name=scale-line: %d %s", rb.code, rb.raw)
	}
	members, _ := rb.body["members"].([]any)
	if len(members) != branchTotal {
		t.Fatalf("expected %d members from GET /api/project/branch-topic?name=scale-line, got %d", branchTotal, len(members))
	}

	// Explicit limit=15 with sort=title still returns the 15 newest nodes descending (D-0434).
	r2 := gpuCall(t, app, "GET", "/api/graph?limit=15&sort=title", nil, owner)
	if r2.code != 200 {
		t.Fatalf("GET /api/graph?limit=15&sort=title: %d %s", r2.code, r2.raw)
	}
	capped, _ := r2.body["nodes"].([]any)
	if len(capped) != 15 {
		t.Fatalf("expected 15 nodes from GET /api/graph?limit=15, got %d", len(capped))
	}
	first := capped[0].(map[string]any)["id"].(float64)
	if first != lastID {
		t.Fatalf("expected newest node id=%.0f first, got %.0f", lastID, first)
	}
}
