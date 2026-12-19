// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Recycle bin routes (Go only, routes_trash.go): GET /api/trash,
// DELETE /api/trash/{ref}, DELETE /api/trash; deleting a node puts it there
// and restore takes it out with its links.

import "testing"

func trashCreate(t *testing.T, app *App, title string) string {
	t.Helper()
	r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "idea", "title": title}, nil)
	if r.code != 200 {
		t.Fatalf("create %s: %d %s", title, r.code, r.raw)
	}
	return r.body["unit"].(map[string]any)["uid"].(string)
}

func trashList(t *testing.T, app *App) []map[string]any {
	t.Helper()
	r := gpuCall(t, app, "GET", "/api/trash", nil, nil)
	if r.code != 200 {
		t.Fatalf("GET /api/trash: %d %s", r.code, r.raw)
	}
	var out []map[string]any
	for _, item := range r.body["units"].([]any) {
		out = append(out, item.(map[string]any))
	}
	return out
}

func TestTrashRoutes(t *testing.T) {
	t.Parallel()
	app, _ := chatScopeApp(t)
	parent, child, other := trashCreate(t, app, "Parent"), trashCreate(t, app, "Child"), trashCreate(t, app, "Other")
	if r := gpuCall(t, app, "POST", "/api/links", map[string]any{"source": child, "target": parent, "relation": "part_of"}, nil); r.code != 200 {
		t.Fatalf("link: %d %s", r.code, r.raw)
	}
	if got := trashList(t, app); len(got) != 0 {
		t.Fatalf("fresh bin: %v", got)
	}
	// Both delete routes put the node in the bin.
	if r := gpuCall(t, app, "DELETE", "/api/units/"+child, nil, nil); r.code != 200 {
		t.Fatalf("DELETE unit: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+other+"/archive", map[string]any{}, nil); r.code != 200 {
		t.Fatalf("archive: %d %s", r.code, r.raw)
	}
	got := trashList(t, app)
	if len(got) != 2 {
		t.Fatalf("bin: %v", got)
	}
	byUID := map[string]map[string]any{}
	for _, item := range got {
		byUID[item["uid"].(string)] = item
	}
	if byUID[child]["title"] != "Child" || byUID[child]["links"] != float64(1) || byUID[child]["deleted_at"] == nil {
		t.Fatalf("child in bin: %v", byUID[child])
	}
	// A live unit cannot be deleted for good.
	if r := gpuCall(t, app, "DELETE", "/api/trash/"+parent, nil, nil); r.code != 400 {
		t.Fatalf("purge live unit: %d %s", r.code, r.raw)
	}
	// Restore brings the part_of link back.
	if r := gpuCall(t, app, "POST", "/api/units/"+child+"/restore", map[string]any{}, nil); r.code != 200 {
		t.Fatalf("restore: %d %s", r.code, r.raw)
	}
	r := gpuCall(t, app, "GET", "/api/units/"+child, nil, nil)
	unit, _ := r.body["unit"].(map[string]any)
	if r.code != 200 || unit == nil {
		t.Fatalf("GET restored unit: %d %s", r.code, r.raw)
	}
	if out, _ := unit["links_out"].([]any); len(out) != 1 {
		t.Fatalf("restored links_out: %v", unit["links_out"])
	}
	if r := gpuCall(t, app, "DELETE", "/api/trash/"+other, nil, nil); r.code != 200 || r.body["deleted"] != true {
		t.Fatalf("purge: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/units/"+other, nil, nil); r.code == 200 {
		t.Fatalf("purged unit still readable: %s", r.raw)
	}
	gpuCall(t, app, "DELETE", "/api/units/"+parent, nil, nil)
	if r := gpuCall(t, app, "DELETE", "/api/trash", nil, nil); r.code != 200 || r.body["deleted"] != float64(1) {
		t.Fatalf("empty: %d %s", r.code, r.raw)
	}
	if got := trashList(t, app); len(got) != 0 {
		t.Fatalf("bin after empty: %v", got)
	}
}

func TestTrashGoOnlyRoutesListed(t *testing.T) {
	t.Parallel()
	ids := map[string]bool{}
	for _, r := range GoOnlyRoutes {
		ids[r.ID] = true
	}
	if !ids["goonly:exact:/api/trash"] || !ids[`goonly:regex:^/api/trash/([^/]+)$`] {
		t.Fatalf("GoOnlyRoutes: %v", GoOnlyRoutes)
	}
	if !mobileDevicePathAllowed("/api/trash", "GET") || !mobileDevicePathAllowed("/api/trash/I-0001", "DELETE") {
		t.Fatal("paired devices cannot reach the recycle bin")
	}
}

func TestTrashPermanentDeleteRequiresBothGraphAndFilesCaps(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	anaHdr := hdrWithProject(sessionCookie(app, "ana"), projectID)

	// Seed two deleted units in the project's recycle bin.
	seedDeleted := func(title string) string {
		t.Helper()
		r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "idea", "title": title}, ownerHdr)
		if r.code != 200 {
			t.Fatalf("create %s: %d %s", title, r.code, r.raw)
		}
		uid := r.body["unit"].(map[string]any)["uid"].(string)
		if d := gpuCall(t, app, "DELETE", "/api/units/"+uid, nil, ownerHdr); d.code != 200 {
			t.Fatalf("delete %s: %d %s", uid, d.code, d.raw)
		}
		return uid
	}
	u1 := seedDeleted("Trash One")
	u2 := seedDeleted("Trash Two")

	// Missing either CapEditGraph or CapEditFiles MUST return 403 on BOTH endpoints.
	for _, tc := range []struct {
		name string
		caps map[string]any
	}{
		{"missing_edit_files", map[string]any{"edit_graph": true, "edit_files": false}},
		{"missing_edit_graph", map[string]any{"edit_graph": false, "edit_files": true}},
		{"missing_both", map[string]any{"edit_graph": false, "edit_files": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			grantUserCaps(t, app, projectID, "ana", "write", tc.caps)
			if r := gpuCall(t, app, "DELETE", "/api/trash/"+u1, nil, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
				t.Fatalf("%s DELETE /api/trash/%s: want 403 %s, got %d %s", tc.name, u1, codeCapabilityForbidden, r.code, r.raw)
			}
			if r := gpuCall(t, app, "DELETE", "/api/trash", nil, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
				t.Fatalf("%s DELETE /api/trash: want 403 %s, got %d %s", tc.name, codeCapabilityForbidden, r.code, r.raw)
			}
			// Bin must still hold both units.
			list := gpuCall(t, app, "GET", "/api/trash", nil, ownerHdr)
			if units, _ := list.body["units"].([]any); len(units) != 2 {
				t.Fatalf("%s denied deletes mutated trash bin: %s", tc.name, list.raw)
			}
		})
	}

	// Granting BOTH edit_graph and edit_files allows both DELETE /api/trash/{ref} and DELETE /api/trash.
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"edit_graph": true, "edit_files": true})
	if r := gpuCall(t, app, "DELETE", "/api/trash/"+u1, nil, anaHdr); r.code != 200 || r.body["deleted"] != true {
		t.Fatalf("both caps DELETE /api/trash/%s: want 200, got %d %s", u1, r.code, r.raw)
	}
	if r := gpuCall(t, app, "DELETE", "/api/trash", nil, anaHdr); r.code != 200 || r.body["deleted"] != float64(1) {
		t.Fatalf("both caps DELETE /api/trash: want 200 (deleted=1 for %s), got %d %s", u2, r.code, r.raw)
	}
	list := gpuCall(t, app, "GET", "/api/trash", nil, ownerHdr)
	if units, _ := list.body["units"].([]any); len(units) != 0 {
		t.Fatalf("bin not empty after authorized empty: %s", list.raw)
	}
}
