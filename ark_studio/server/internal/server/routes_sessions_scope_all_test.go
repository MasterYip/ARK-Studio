// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"net/http/httptest"
	"testing"
)

func createNamedProject(t *testing.T, app *App, ownerHeaders map[string]string, name string) string {
	t.Helper()
	r := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": name}, ownerHeaders), "create project "+name)
	for _, key := range []string{"summary", "manifest", "project"} {
		if obj, ok := r.body[key].(map[string]any); ok {
			if id, _ := obj["id"].(string); id != "" {
				return id
			}
		}
	}
	t.Fatalf("create project %s missing id: %v", name, r.body)
	return ""
}

func sessionIDSet(t *testing.T, body map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	raw, _ := body["sessions"].([]any)
	for _, x := range raw {
		m := x.(map[string]any)
		out[m["id"].(string)] = m
	}
	return out
}

func TestAgentSessionsScopeAllAuthPermissionsAndIsolation(t *testing.T) {
	t.Parallel()
	app, projA := authDesktopApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	ctx := context.Background()

	ownerH := sessionCookie(app, "owner")
	projB := createNamedProject(t, app, ownerH, "Beta Lab")
	projC := createNamedProject(t, app, ownerH, "Secret Project")
	projArchived := createNamedProject(t, app, ownerH, "Old Archive")

	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	// ana: admin on projA, write (non-admin) on projB, NO access on projC, write on projArchived.
	for _, g := range []struct {
		pid, perm string
	}{
		{projA, "admin"},
		{projB, "write"},
		{projArchived, "write"},
	} {
		if err := app.Org.SetProjectGrant(ctx, g.pid, anaID, g.perm, ownerID); err != nil {
			t.Fatalf("grant %s: %v", g.pid, err)
		}
	}

	// Start sessions across all four projects:
	// projA: owner private + ana own
	sAOwner := startEcho(t, app, as(app, "owner", projA), map[string]any{"title": "A-owner"})["id"].(string)
	sAAna := startEcho(t, app, as(app, "ana", projA), map[string]any{"title": "A-ana"})["id"].(string)
	// projB: owner private + owner shared + ana own
	sBOwnerPriv := startEcho(t, app, as(app, "owner", projB), map[string]any{"title": "B-owner-priv"})["id"].(string)
	sBOwnerShared := startEcho(t, app, as(app, "owner", projB), map[string]any{"title": "B-owner-shared"})["id"].(string)
	if s, err := app.Sessions.Get(sBOwnerShared); err == nil {
		app.Sessions.SetMeta(s, "shared", true)
	}
	sBAna := startEcho(t, app, as(app, "ana", projB), map[string]any{"title": "B-ana"})["id"].(string)
	// projC: owner private (ana has no access)
	sCOwner := startEcho(t, app, as(app, "owner", projC), map[string]any{"title": "C-owner"})["id"].(string)
	// projArchived: ana own, then archive the project
	sArchAna := startEcho(t, app, as(app, "ana", projArchived), map[string]any{"title": "Arch-ana"})["id"].(string)
	mustOK(t, gpuCall(t, app, "PATCH", "/api/agent-sessions/"+sArchAna, map[string]any{"closed": true}, as(app, "ana", projArchived)), "close archived session")
	mustOK(t, gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, as(app, "owner", projArchived)), "archive project")

	// 1. Default GET /api/agent-sessions (without scope=all) on projA returns ONLY projA sessions.
	defResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions", nil, as(app, "ana", projA)), "default list")
	defSet := sessionIDSet(t, defResp.body)
	if len(defSet) != 2 || defSet[sAOwner] == nil || defSet[sAAna] == nil {
		t.Fatalf("default GET /api/agent-sessions on projA should return only projA sessions, got %v", defSet)
	}
	if defSet[sBAna] != nil || defSet[sCOwner] != nil || defSet[sArchAna] != nil {
		t.Fatalf("default GET leaked other project sessions: %v", defSet)
	}
	if defResp.body["scope"] != nil {
		t.Fatalf("default GET should not set scope=all, got %v", defResp.body["scope"])
	}

	// 2. GET /api/agent-sessions?scope=all for ana (with current project header set to projA):
	//    - projA (ana=admin): sees sAOwner + sAAna
	//    - projB (ana=write, non-admin): sees sBAna + sBOwnerShared, MUST NOT see sBOwnerPriv!
	//    - projC (no grant): MUST NOT see sCOwner!
	//    - projArchived (archived): MUST NOT see sArchAna!
	allResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions?scope=all", nil, as(app, "ana", projA)), "scope=all list")
	if allResp.body["scope"] != "all" {
		t.Fatalf("expected scope=all, got %v", allResp.body["scope"])
	}
	allSet := sessionIDSet(t, allResp.body)
	want := map[string]struct{ pid, pname string }{
		sAOwner:       {projA, "Team"},
		sAAna:         {projA, "Team"},
		sBOwnerShared: {projB, "Beta Lab"},
		sBAna:         {projB, "Beta Lab"},
	}
	if len(allSet) != len(want) {
		t.Fatalf("scope=all expected %d sessions, got %d: %v", len(want), len(allSet), allSet)
	}
	if int(allResp.body["total"].(float64)) != len(want) {
		t.Fatalf("total mismatch: got %v want %d", allResp.body["total"], len(want))
	}
	countSum := 0
	for _, v := range allResp.body["counts"].(map[string]any) {
		countSum += int(v.(float64))
	}
	if countSum != len(want) {
		t.Fatalf("counts sum mismatch: got %d want %d (%v)", countSum, len(want), allResp.body["counts"])
	}
	for sid, exp := range want {
		item := allSet[sid]
		if item == nil {
			t.Fatalf("missing expected session %s", sid)
		}
		if item["project_id"] != exp.pid {
			t.Errorf("session %s project_id = %v, want %s", sid, item["project_id"], exp.pid)
		}
		if item["project_name"] != exp.pname {
			t.Errorf("session %s project_name = %v, want %s", sid, item["project_name"], exp.pname)
		}
	}
	for _, forbidden := range []string{sBOwnerPriv, sCOwner, sArchAna} {
		if allSet[forbidden] != nil {
			t.Fatalf("forbidden session %s leaked in scope=all", forbidden)
		}
	}

	// 3. Cross-project operations using X-ARK-Project: projB succeed for ana's own session,
	//    and remain blocked for owner's private session in projB and projC.
	mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions/"+sBAna+"/transcript", nil, as(app, "ana", projB)), "cross-project transcript")
	mustOK(t, gpuCall(t, app, "PATCH", "/api/agent-sessions/"+sBAna, map[string]any{"title": "Renamed Beta"}, as(app, "ana", projB)), "cross-project rename")
	if r := gpuCall(t, app, "GET", "/api/agent-sessions/"+sBOwnerPriv+"/transcript", nil, as(app, "ana", projB)); r.code != 404 {
		t.Fatalf("ana reading owner private session in projB should be 404, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent-sessions/"+sCOwner+"/transcript", nil, as(app, "ana", projC)); r.code != 404 {
		t.Fatalf("ana reading session in ungranted projC should be 404, got %d %s", r.code, r.raw)
	}

	// 4. Unauthenticated GET /api/agent-sessions?scope=all returns 401.
	if r := gpuCall(t, app, "GET", "/api/agent-sessions?scope=all", nil, nil); r.code != 401 {
		t.Fatalf("unauthenticated scope=all should return 401, got %d %s", r.code, r.raw)
	}

	// 5. QR-paired phone (full) paired on projA sees all account projects on ?scope=all,
	//    not restricted to its paired project, and still isolated from projC / archived / private.
	app.Bind("0.0.0.0", 8765)
	fullPhoneTok, _ := pairPhone(t, app, "ana", projA, "full")
	phoneAllResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions?scope=all", nil, mobileHeader(fullPhoneTok)), "qr phone scope=all")
	phoneSet := sessionIDSet(t, phoneAllResp.body)
	if len(phoneSet) != len(want) || phoneSet[sAOwner] == nil || phoneSet[sAAna] == nil || phoneSet[sBOwnerShared] == nil || phoneSet[sBAna] == nil {
		t.Fatalf("QR phone scope=all expected %d sessions across projA+projB, got %d: %v", len(want), len(phoneSet), phoneSet)
	}
	for _, forbidden := range []string{sBOwnerPriv, sCOwner, sArchAna} {
		if phoneSet[forbidden] != nil {
			t.Fatalf("QR phone scope=all leaked forbidden session %s", forbidden)
		}
	}

	// Read-only QR phone also spans all account projects, but clamps admin->read so owner's private session in projA is hidden.
	roPhoneTok, _ := pairPhone(t, app, "ana", projA, "read_only")
	roPhoneResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions?scope=all", nil, mobileHeader(roPhoneTok)), "read-only qr phone scope=all")
	roSet := sessionIDSet(t, roPhoneResp.body)
	if len(roSet) != 3 || roSet[sAAna] == nil || roSet[sBOwnerShared] == nil || roSet[sBAna] == nil || roSet[sAOwner] != nil {
		t.Fatalf("read-only QR phone scope=all should hide owner private session and span projA+projB, got %v", roSet)
	}

	// 6. forcedProject scoping restricts accessibleAllProjectSessions() to only forcedProject.
	forcedCtx := &reqCtx{
		app:           app,
		r:             httptest.NewRequest("GET", "/api/agent-sessions?scope=all", nil),
		ctx:           ctx,
		user:          "ana",
		forcedProject: projA,
	}
	forcedAllowed, forcedNames, err := forcedCtx.accessibleAllProjectSessions()
	if err != nil {
		t.Fatalf("forcedProject accessibleAllProjectSessions: %v", err)
	}
	if len(forcedAllowed) != 2 || !forcedAllowed[sAOwner] || !forcedAllowed[sAAna] || forcedAllowed[sBAna] || forcedAllowed[sBOwnerShared] {
		t.Fatalf("forcedProject scope=all should return only projA sessions, got %v", forcedAllowed)
	}
	if len(forcedNames) != 1 || forcedNames[projA] == "" || forcedNames[projB] != "" {
		t.Fatalf("forcedProject projectNames should only include projA, got %v", forcedNames)
	}

	// 7. Linked desktop mobileSession stays restricted to its linked project even when user has access to other projects.
	mustOK(t, gpuCall(t, app, "POST", "/api/projects/open", map[string]any{"id": projA}, sessionCookie(app, "owner")), "open projA for owner")
	deskTok, _ := linkDesktop(t, app, "owner")
	deskSess := app.Mobile.SessionForToken(deskTok)
	if deskSess == nil || deskSess.ProjectID != projA {
		t.Fatalf("expected desktop link mobile session on %s, got %+v", projA, deskSess)
	}
	deskCtx := &reqCtx{
		app:           app,
		r:             httptest.NewRequest("GET", "/api/agent-sessions?scope=all", nil),
		ctx:           ctx,
		user:          "owner",
		mobileSession: deskSess,
		forcedProject: deskSess.ProjectID,
	}
	deskAllowed, deskNames, err := deskCtx.accessibleAllProjectSessions()
	if err != nil {
		t.Fatalf("desktop link accessibleAllProjectSessions: %v", err)
	}
	if len(deskNames) != 1 || deskNames[projA] == "" || !deskAllowed[sAOwner] || deskAllowed[sBOwnerPriv] || deskAllowed[sCOwner] {
		t.Fatalf("desktop link scope=all should be restricted to %s, got names=%v allowed=%v", projA, deskNames, deskAllowed)
	}
}

func TestAgentSessionsScopeAllLocalMode(t *testing.T) {
	t.Parallel()
	app, projA := localGPUApp(t)
	projB := createNamedProject(t, app, nil, "Local Second")
	projArchived := createNamedProject(t, app, nil, "Local Archived")

	sA := startEcho(t, app, map[string]string{"X-ARK-Project": projA}, map[string]any{"title": "Local-A"})["id"].(string)
	sB := startEcho(t, app, map[string]string{"X-ARK-Project": projB}, map[string]any{"title": "Local-B"})["id"].(string)
	sArch := startEcho(t, app, map[string]string{"X-ARK-Project": projArchived}, map[string]any{"title": "Local-Arch"})["id"].(string)
	mustOK(t, gpuCall(t, app, "PATCH", "/api/agent-sessions/"+sArch, map[string]any{"closed": true}, map[string]string{"X-ARK-Project": projArchived}), "close local archived session")
	mustOK(t, gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, map[string]string{"X-ARK-Project": projArchived}), "archive local project")

	// Default scope on projA: only sA.
	defSet := sessionIDSet(t, mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions", nil, map[string]string{"X-ARK-Project": projA}), "local default").body)
	if len(defSet) != 1 || defSet[sA] == nil {
		t.Fatalf("local default expected only %s, got %v", sA, defSet)
	}

	// scope=all: sA + sB, excludes archived sArch.
	allResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions?scope=all", nil, map[string]string{"X-ARK-Project": projA}), "local scope=all")
	allSet := sessionIDSet(t, allResp.body)
	if len(allSet) != 2 || allSet[sA] == nil || allSet[sB] == nil || allSet[sArch] != nil {
		t.Fatalf("local scope=all expected sA and sB only, got %v", allSet)
	}
	if allSet[sB]["project_id"] != projB || allSet[sB]["project_name"] != "Local Second" {
		t.Fatalf("local scope=all metadata mismatch for sB: %v", allSet[sB])
	}
}
