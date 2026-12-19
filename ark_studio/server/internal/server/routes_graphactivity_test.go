// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strconv"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestGraphActivityRouteIgnoreTagsQueryParam(t *testing.T) {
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
		t.Fatalf("open project: %v", err)
	}
	ctx := context.Background()

	u, err := p.Store.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Reorg Target", "tags", []any{"branch:old"},
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("create unit: %v", err)
	}
	uid := u.Value("uid").(string)
	idKey := strconv.FormatInt(u.Value("id").(int64), 10)

	// Reassign branch tag via API -> writes tags_added/tags_removed.
	ra := gpuCall(t, app, "POST", "/api/project/branches/assign", map[string]any{
		"branch": "new-line", "units": []string{uid}, "mode": "replace",
	}, owner)
	if ra.code != 200 {
		t.Fatalf("branches/assign: %d %s", ra.code, ra.raw)
	}

	// Default GET /api/graph/activity -> filtered=true, count=1 (create only, branch assign excluded).
	rDef := gpuCall(t, app, "GET", "/api/graph/activity?days=7", nil, owner)
	if rDef.code != 200 {
		t.Fatalf("GET /api/graph/activity: %d %s", rDef.code, rDef.raw)
	}
	if rDef.body["filtered"] != true {
		t.Fatalf("expected filtered=true, got %v", rDef.body["filtered"])
	}
	cntDef := rDef.body["count"].(map[string]any)[idKey].(float64)
	if cntDef != 1 {
		t.Fatalf("expected count=1 (branch assign excluded), got %.0f", cntDef)
	}

	// ignore_tags=0 -> filtered=false, count=2 (create + branch assign).
	rAll := gpuCall(t, app, "GET", "/api/graph/activity?days=7&ignore_tags=0", nil, owner)
	if rAll.code != 200 {
		t.Fatalf("GET /api/graph/activity?ignore_tags=0: %d %s", rAll.code, rAll.raw)
	}
	if rAll.body["filtered"] != false {
		t.Fatalf("expected filtered=false, got %v", rAll.body["filtered"])
	}
	cntAll := rAll.body["count"].(map[string]any)[idKey].(float64)
	if cntAll != 2 {
		t.Fatalf("expected count=2 when ignore_tags=0, got %.0f", cntAll)
	}

	// Custom ignore_tags=custom (does NOT exclude branch) -> filtered=true, count=2.
	rCustom := gpuCall(t, app, "GET", "/api/graph/activity?days=7&ignore_tags=custom", nil, owner)
	if rCustom.code != 200 {
		t.Fatalf("GET /api/graph/activity?ignore_tags=custom: %d %s", rCustom.code, rCustom.raw)
	}
	if rCustom.body["filtered"] != true {
		t.Fatalf("expected filtered=true for custom prefix list, got %v", rCustom.body["filtered"])
	}
	cntCustom := rCustom.body["count"].(map[string]any)[idKey].(float64)
	if cntCustom != 2 {
		t.Fatalf("expected count=2 when branch is not in custom ignore_tags, got %.0f", cntCustom)
	}
}
