// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func findSetupBoardItem(body map[string]any, projectID string) (map[string]any, map[string]any) {
	projects, _ := body["projects"].([]any)
	for _, raw := range projects {
		p, _ := raw.(map[string]any)
		if p == nil || p["id"] != projectID {
			continue
		}
		groups, _ := p["groups"].(map[string]any)
		reviews, _ := groups["review"].([]any)
		for _, r := range reviews {
			item, _ := r.(map[string]any)
			if item != nil && item["kind"] == "setup" {
				return p, item
			}
		}
		return p, nil
	}
	return nil, nil
}

func TestMyBoardSetupDraftStaleProposedAndDirectConfirm(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projectID, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	as := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = projectID
		return h
	}
	owner, ana := as("owner"), as("ana")
	res := func(id, kind string, details map[string]any, path string) map[string]any {
		return map[string]any{"id": id, "kind": kind, "name": id, "details": details, "path_or_ref": path}
	}

	// Project has NO units/reviews/decisions and NO setup yet: not listed on /api/me/board.
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "empty board").body
	if p, _ := findSetupBoardItem(board, projectID); p != nil {
		t.Fatalf("expected empty project excluded from board, got %v", p)
	}

	// 1) Save a valid project draft WITHOUT calling propose.
	r := mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/resource", map[string]any{
		"layer":    "project",
		"resource": res("main-repo", "repository", map[string]any{"role": "primary", "access": "read-write"}, "/src/main"),
	}, owner), "draft project resource")
	ps, pd, _, _ := setupLayerStates(t, r)
	if ps != "draft" {
		t.Fatalf("expected project draft, got %s", ps)
	}

	// Project with ONLY a pending setup draft MUST appear in /api/me/board for admin (even without ?fresh=1 because cache invalidated).
	board = mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, owner), "board after draft").body
	proj, item := findSetupBoardItem(board, projectID)
	if proj == nil || item == nil {
		t.Fatalf("expected setup item for admin after project draft, got %v", board)
	}
	if item["kind"] != "setup" || item["target_kind"] != "setup" || item["review_kind"] != "approval" || item["new"] != true {
		t.Fatalf("unexpected setup item fields: %v", item)
	}
	layers, _ := item["layers"].([]any)
	if len(layers) != 1 || layers[0] != "project" {
		t.Fatalf("expected [project] layers, got %v", layers)
	}
	pulse, _ := proj["pulse"].(map[string]any)
	nb, _ := pulse["needs_breakdown"].(map[string]any)
	if nb["approval"] != float64(1) || nb["approval_unread"] != float64(1) {
		t.Fatalf("expected pulse approval counts 1/1, got %v", nb)
	}

	// Non-admin member (ana) cannot confirm project layer, so she does NOT get the project setup card.
	anaBoard := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, ana), "ana board").body
	if _, anaItem := findSetupBoardItem(anaBoard, projectID); anaItem != nil {
		t.Fatalf("non-admin should not receive project setup confirmation card: %v", anaItem)
	}

	// Host-only rename by ana creates an empty user draft -> must NOT emit a false-positive setup notification.
	mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/host", map[string]any{"label": "Ana Laptop"}, ana), "ana host rename")
	anaBoard = mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, ana), "ana board after host rename").body
	if _, anaItem := findSetupBoardItem(anaBoard, projectID); anaItem != nil {
		t.Fatalf("host-only user draft should not emit setup confirmation card: %v", anaItem)
	}

	// Ana adds her own user resource (draft, no propose) -> she gets a personal setup confirmation card.
	rAna := mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/resource", map[string]any{
		"layer":    "user",
		"resource": res("ana-scratch", "storage", map[string]any{"kind": "artifacts"}, "/tmp/ana"),
	}, ana), "ana user resource")
	_, _, us, ud := setupLayerStates(t, rAna)
	if us != "draft" {
		t.Fatalf("expected user draft, got %s", us)
	}
	anaBoard = mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, ana), "ana board after user draft").body
	_, anaItem := findSetupBoardItem(anaBoard, projectID)
	if anaItem == nil {
		t.Fatalf("expected personal setup item for ana, got %v", anaBoard)
	}
	anaLayers, _ := anaItem["layers"].([]any)
	if len(anaLayers) != 1 || anaLayers[0] != "user" {
		t.Fatalf("expected [user] layer for ana, got %v", anaLayers)
	}

	// 2) Confirm project draft directly (no prior propose call!) -> disappears from board immediately.
	mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/confirm", map[string]any{
		"layers": []any{map[string]any{"layer": "project", "digest": pd}},
	}, owner), "confirm project draft directly")
	board = mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, owner), "board after confirm").body
	if _, itemAfter := findSetupBoardItem(board, projectID); itemAfter != nil {
		t.Fatalf("expected setup item cleared after confirm, got %v", itemAfter)
	}

	// Ana confirms her own draft directly too.
	mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/confirm", map[string]any{
		"layers": []any{map[string]any{"layer": "user", "digest": ud}},
	}, ana), "confirm ana user draft directly")
	anaBoard = mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, ana), "ana board after confirm").body
	if _, anaAfter := findSetupBoardItem(anaBoard, projectID); anaAfter != nil {
		t.Fatalf("expected ana setup item cleared after confirm, got %v", anaAfter)
	}

	// 3) Updating a confirmed setup (adding another resource) emits a fresh notification with change_count > 0.
	mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/resource", map[string]any{
		"layer":    "project",
		"resource": res("dataset", "storage", map[string]any{"kind": "datasets"}, "/data/ds"),
	}, owner), "update confirmed project setup")
	board = mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, owner), "board after update").body
	_, updatedItem := findSetupBoardItem(board, projectID)
	if updatedItem == nil {
		t.Fatalf("expected setup item after updating confirmed project setup, got %v", board)
	}
	if updatedItem["change_count"].(float64) < 1 {
		t.Fatalf("expected change_count >= 1 after updating confirmed setup, got %v", updatedItem)
	}

	// 4) Invalid draft (validation errors) must NOT emit a confirmable setup notification.
	rBad := mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/draft", map[string]any{
		"layer":   "user",
		"profile": map[string]any{"policies": map[string]any{"push": "bogus-value"}},
	}, ana), "invalid user draft")
	if rBad.body["ok"] != false {
		t.Fatalf("expected invalid draft ok=false, got %v", rBad.body)
	}
	anaBoard = mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, ana), "ana board after invalid draft").body
	if _, badItem := findSetupBoardItem(anaBoard, projectID); badItem != nil {
		t.Fatalf("invalid draft should not emit setup confirmation card: %v", badItem)
	}

	// Verify saving a resource/draft did not emit a spurious setup.location activity log.
	actResp := mustOK(t, gpuCall(t, app, "GET", "/api/activity?limit=50", nil, owner), "activity list").body
	items, _ := actResp["items"].([]any)
	for _, raw := range items {
		if m, ok := raw.(map[string]any); ok && m["action"] == "setup.location" {
			t.Fatalf("unexpected spurious setup.location activity logged by draft/resource action: %v", m)
		}
	}
}

func TestMyBoardSetupRejectsMalformedJSONLayers(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projectID, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	as := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = projectID
		return h
	}
	owner, ana := as("owner"), as("ana")

	// Seed a user layer so users/<slug>.json exists, then corrupt both project.json and ana's user file.
	mustOK(t, gpuCall(t, app, "POST", "/api/skills/setup/host", map[string]any{"label": "Ana Desk"}, ana), "seed ana user file")
	projPath := app.projectPathByID(ctx, projectID, "owner")
	if projPath == "" {
		t.Fatalf("failed to resolve project path for %s", projectID)
	}
	setupDir := filepath.Join(projPath, "setup")
	if err := os.WriteFile(filepath.Join(setupDir, "project.json"), []byte("{corrupt project json"), 0o644); err != nil {
		t.Fatal(err)
	}
	userFiles, err := filepath.Glob(filepath.Join(setupDir, "users", "*.json"))
	if err != nil || len(userFiles) == 0 {
		t.Fatalf("expected user setup json file, got %v (err=%v)", userFiles, err)
	}
	for _, uf := range userFiles {
		if err := os.WriteFile(uf, []byte("{corrupt user json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Neither admin nor member gets a confirmable setup card on /api/me/board.
	ownerBoard := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "owner board with corrupt project.json").body
	if _, item := findSetupBoardItem(ownerBoard, projectID); item != nil {
		t.Fatalf("corrupt project.json must not emit a confirmable setup card, got %v", item)
	}
	anaBoard := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, ana), "ana board with corrupt user json").body
	if _, item := findSetupBoardItem(anaBoard, projectID); item != nil {
		t.Fatalf("corrupt user json must not emit a confirmable setup card, got %v", item)
	}

	// Direct confirm attempt against corrupt layers must be rejected with 409 SETUP_INVALID.
	stOwner := mustOK(t, gpuCall(t, app, "GET", "/api/skills/setup/state", nil, owner), "owner setup state").body
	projLayer, _ := stOwner["layers"].(map[string]any)["project"].(map[string]any)
	if projLayer["state"] != "stale" || projLayer["valid"] != false {
		t.Fatalf("expected stale + valid=false for corrupt project.json, got %v", projLayer)
	}
	confResp := gpuCall(t, app, "POST", "/api/skills/setup/confirm", map[string]any{
		"layers": []any{map[string]any{"layer": "project", "digest": projLayer["digest"]}},
	}, owner)
	if confResp.code != 409 {
		t.Fatalf("expected 409 confirming corrupt project.json, got %d: %v", confResp.code, confResp.body)
	}
}
