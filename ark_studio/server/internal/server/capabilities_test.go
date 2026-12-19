// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

func grantUserCaps(t *testing.T, app *App, projectID, username, perm string, caps map[string]any) {
	t.Helper()
	body := map[string]any{"user": username, "permission": perm}
	if caps != nil {
		body["capabilities"] = caps
	}
	r := gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/grants", body, sessionCookie(app, "owner"))
	if r.code != 200 {
		t.Fatalf("grant %s %s: %d %s", username, perm, r.code, r.raw)
	}
}

func hdrWithProject(base map[string]string, projectID string) map[string]string {
	out := map[string]string{"X-ARK-Project": projectID}
	for k, v := range base {
		out[k] = v
	}
	return out
}

func TestCapabilitiesAuthSessionAndBootstrapExposure(t *testing.T) {
	// 1. Local no-auth mode: all 6 capabilities true in /api/auth/session and /api/bootstrap.
	localApp, _ := localGPUApp(t)
	sLocal := gpuCall(t, localApp, "GET", "/api/auth/session", nil, nil)
	if sLocal.code != 200 {
		t.Fatalf("local /api/auth/session: %d %s", sLocal.code, sLocal.raw)
	}
	lCaps, _ := sLocal.body["project_capabilities"].(map[string]any)
	for _, k := range org.KnownCapabilities {
		if lCaps[k] != true {
			t.Fatalf("local auth/session cap %s = %v, want true", k, lCaps[k])
		}
	}
	bLocal := gpuCall(t, localApp, "GET", "/api/bootstrap", nil, nil)
	if bLocal.code != 200 {
		t.Fatalf("local /api/bootstrap: %d %s", bLocal.code, bLocal.raw)
	}
	bCaps, _ := bLocal.body["project_capabilities"].(map[string]any)
	for _, k := range org.KnownCapabilities {
		if bCaps[k] != true {
			t.Fatalf("local bootstrap cap %s = %v, want true", k, bCaps[k])
		}
	}

	// 2. Multi-user mode: write defaults (use_gpu: false, edit_*/run_agents: true, manage_*: false).
	app, projectID := authDesktopApp(t)
	grantUserCaps(t, app, projectID, "ana", "write", nil)
	anaHdr := hdrWithProject(sessionCookie(app, "ana"), projectID)

	for _, endpoint := range []string{"/api/auth/session", "/api/bootstrap"} {
		r := gpuCall(t, app, "GET", endpoint, nil, anaHdr)
		if r.code != 200 {
			t.Fatalf("%s: %d %s", endpoint, r.code, r.raw)
		}
		caps, _ := r.body["project_capabilities"].(map[string]any)
		if caps == nil {
			t.Fatalf("%s missing project_capabilities: %s", endpoint, r.raw)
		}
		if caps["edit_graph"] != true || caps["edit_files"] != true || caps["run_agents"] != true ||
			caps["use_gpu"] != false || caps["manage_project"] != false || caps["manage_members"] != false {
			t.Fatalf("%s write default caps = %v", endpoint, caps)
		}
		if endpoint == "/api/bootstrap" {
			sess, _ := r.body["session"].(map[string]any)
			sCaps, _ := sess["project_capabilities"].(map[string]any)
			if sCaps == nil || sCaps["use_gpu"] != false || sCaps["edit_graph"] != true {
				t.Fatalf("bootstrap.session.project_capabilities = %v", sCaps)
			}
		}
	}
}

func TestCapabilitiesRouteEnforcement(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	setIsolation(t, app, map[string]any{"enforced": false})

	anaHdr := hdrWithProject(sessionCookie(app, "ana"), projectID)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Case A: edit_files=false blocks workspace file writes & DELETE /api/trash, while allowing graph edits.
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"edit_files": false})

	for _, req := range []struct {
		method, path string
		body         map[string]any
	}{
		{"POST", "/api/workspace/file", map[string]any{"path": "notes.txt", "content": "hi"}},
		{"POST", "/api/workspace/create", map[string]any{"path": "new.txt", "kind": "file"}},
		{"DELETE", "/api/trash", nil},
	} {
		r := gpuCall(t, app, req.method, req.path, req.body, anaHdr)
		if r.code != 403 || r.errCode() != codeCapabilityForbidden {
			t.Fatalf("edit_files=false %s %s: want 403 %s, got %d %s", req.method, req.path, codeCapabilityForbidden, r.code, r.raw)
		}
	}
	// Graph edits still allowed!
	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "note", "title": "Allowed graph node"}, anaHdr)
	if uRes.code != 200 {
		t.Fatalf("edit_files=false POST /api/units should succeed: %d %s", uRes.code, uRes.raw)
	}
	uid := uRes.body["unit"].(map[string]any)["uid"].(string)
	if cRes := gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": "ok"}, anaHdr); cRes.code != 200 {
		t.Fatalf("edit_files=false POST comment should succeed: %d %s", cRes.code, cRes.raw)
	}

	// Case B: edit_graph=false blocks unit/comment writes, while allowing workspace file writes.
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"edit_graph": false, "edit_files": true})
	if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "note", "title": "Blocked"}, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("edit_graph=false POST /api/units: want 403 %s, got %d %s", codeCapabilityForbidden, r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", "/api/units/"+uid, map[string]any{"title": "Blocked"}, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("edit_graph=false PATCH /api/units: want 403 %s, got %d %s", codeCapabilityForbidden, r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": "blocked"}, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("edit_graph=false POST comment: want 403 %s, got %d %s", codeCapabilityForbidden, r.code, r.raw)
	}
	cRes := gpuCall(t, app, "POST", "/api/workspace/create", map[string]any{"path": "ok.txt", "kind": "file", "content": "hello"}, anaHdr)
	if cRes.code != 200 {
		t.Fatalf("edit_graph=false POST /api/workspace/create should succeed: %d %s", cRes.code, cRes.raw)
	}
	fRes := gpuCall(t, app, "GET", "/api/workspace/file?path=ok.txt", nil, anaHdr)
	if fRes.code != 200 {
		t.Fatalf("GET /api/workspace/file: %d %s", fRes.code, fRes.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/workspace/file", map[string]any{"path": "ok.txt", "content": "hello2", "base_hash": fRes.body["hash"]}, anaHdr); r.code != 200 {
		t.Fatalf("edit_graph=false POST /api/workspace/file should succeed: %d %s", r.code, r.raw)
	}

	// Case C: run_agents=false blocks session launch and reports blocked in presets.
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"run_agents": false})
	if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "hi"}, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("run_agents=false launch: want 403 %s, got %d %s", codeCapabilityForbidden, r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, anaHdr); r.code != 200 ||
		r.body["launch"].(map[string]any)["allowed"] != false ||
		r.body["launch"].(map[string]any)["code"] != codeCapabilityForbidden {
		t.Fatalf("run_agents=false presets: %d %s", r.code, r.raw)
	}

	// Case D: manage_project defaults false on write (blocked on PATCH /api/project), true allows PATCH /api/project.
	if r := gpuCall(t, app, "PATCH", "/api/project", map[string]any{"description": "denied"}, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("manage_project=false PATCH /api/project: want 403 %s, got %d %s", codeCapabilityForbidden, r.code, r.raw)
	}
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"manage_project": true})
	if r := gpuCall(t, app, "PATCH", "/api/project", map[string]any{"description": "updated by ana"}, anaHdr); r.code != 200 {
		t.Fatalf("manage_project=true PATCH /api/project: %d %s", r.code, r.raw)
	}

	// Case E: manage_members allows grants/invites up to own permission; agent token & mobile device blocked on routes_org.go.
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "carl", "password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/grants", map[string]any{"user": "carl", "permission": "read"}, anaHdr); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("manage_members=false grant: want 403 %s, got %d %s", codeCapabilityForbidden, r.code, r.raw)
	}
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"manage_members": true})
	if r := gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/grants", map[string]any{"user": "carl", "permission": "write"}, anaHdr); r.code != 200 {
		t.Fatalf("manage_members=true grant write: %d %s", r.code, r.raw)
	}
	// Agent token must be blocked from org/project grant routes (both alone and with session cookie).
	tokRes, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "bot", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	tokHdr := map[string]string{"Authorization": "Bearer " + pyjson.Str(tokRes.Value("token")), "X-ARK-Project": projectID}
	if r := gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/grants", map[string]any{"user": "carl", "permission": "read"}, tokHdr); r.code != 401 && r.code != 403 {
		t.Fatalf("agent token on /api/org/projects/.../grants: want 401/403, got %d %s", r.code, r.raw)
	}
	tokWithCookie := hdrWithProject(sessionCookie(app, "owner"), projectID)
	tokWithCookie["Authorization"] = "Bearer " + pyjson.Str(tokRes.Value("token"))
	if r := gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/grants", map[string]any{"user": "carl", "permission": "read"}, tokWithCookie); r.code != 403 || r.errCode() != "AGENT_TOKEN_FORBIDDEN" {
		t.Fatalf("agent token+cookie on /api/org/projects/.../grants: want 403 AGENT_TOKEN_FORBIDDEN, got %d %s", r.code, r.raw)
	}
	// Paired mobile device must also be blocked from org/project grant routes.
	app.Bind("0.0.0.0", 8765)
	pairToken, _ := pairPhone(t, app, "owner", projectID, "full")
	if r := gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/grants", map[string]any{"user": "carl", "permission": "read"}, mobileHeader(pairToken)); r.code != 403 {
		t.Fatalf("mobile device on /api/org/projects/.../grants: want 403, got %d %s", r.code, r.raw)
	}
	// Also test read-only mobile pairing has all capabilities false.
	roToken, _ := pairPhone(t, app, "owner", projectID, "read_only")
	if r := gpuCall(t, app, "GET", "/api/bootstrap", nil, mobileHeader(roToken)); r.code == 200 {
		roCaps, _ := r.body["project_capabilities"].(map[string]any)
		for _, k := range org.KnownCapabilities {
			if roCaps[k] != false {
				t.Fatalf("read_only mobile cap %s = %v, want false", k, roCaps[k])
			}
		}
	}

	// Case F: Org admin assignable to a unit without a manual project_grants row.
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "adm", "password", desktopPassword, "role", "admin")); err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "PATCH", "/api/units/"+uid, map[string]any{"assignee": "adm"}, ownerHdr); r.code != 200 {
		t.Fatalf("assign unit to org admin without manual grant: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/project/assignees", nil, ownerHdr); r.code != 200 || !strings.Contains(r.raw, `"adm"`) {
		t.Fatalf("org admin missing from /api/project/assignees: %d %s", r.code, r.raw)
	}
}

func TestViewerHardCeilingAndEnumerationClosureHTTP(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerHdr := sessionCookie(app, "owner")

	// Create a second project and an unrelated member + team granted only on project2.
	p2Res := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "SecretTwo"}, ownerHdr)
	if p2Res.code != 200 {
		t.Fatalf("create second project: %d %s", p2Res.code, p2Res.raw)
	}
	secretID := p2Res.body["summary"].(map[string]any)["id"].(string)
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "outsider", "password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	teamObj, err := app.Org.CreateTeam(ctx, "owner", pyjson.NewObject("name", "secret-squad"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Org.GrantTeam(ctx, "owner", secretID, pyjson.NewObject("team_id", teamObj.Value("id"), "permission", "write")); err != nil {
		t.Fatal(err)
	}

	// 1. Org viewer hard ceiling over HTTP: even with explicit admin grant, stays read-only.
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	vicID, _ := app.Org.UserIDFor(ctx, "vic")
	if err := app.Org.SetProjectGrantWithCapabilities(ctx, projectID, vicID, "admin", `{"edit_graph":true,"use_gpu":true}`, ownerID); err != nil {
		t.Fatal(err)
	}
	vicHdr := hdrWithProject(sessionCookie(app, "vic"), projectID)
	bootVic := gpuCall(t, app, "GET", "/api/bootstrap", nil, vicHdr)
	if bootVic.code != 200 {
		t.Fatalf("vic bootstrap: %d %s", bootVic.code, bootVic.raw)
	}
	vCaps, _ := bootVic.body["project_capabilities"].(map[string]any)
	for _, k := range org.KnownCapabilities {
		if vCaps[k] != false {
			t.Fatalf("org viewer cap %s = %v, want false", k, vCaps[k])
		}
	}
	if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "note", "title": "blocked"}, vicHdr); r.code != 403 {
		t.Fatalf("org viewer POST /api/units: want 403, got %d %s", r.code, r.raw)
	}

	// 2. Enumeration closure: non-admin ana on projectID must not see outsider or secretID grants.
	grantUserCaps(t, app, projectID, "ana", "write", nil)
	anaHdr := hdrWithProject(sessionCookie(app, "ana"), projectID)

	projDetail := gpuCall(t, app, "GET", "/api/org/projects/"+projectID, nil, anaHdr)
	if projDetail.code != 200 {
		t.Fatalf("GET /api/org/projects/%s: %d %s", projectID, projDetail.code, projDetail.raw)
	}
	if strings.Contains(projDetail.raw, `"outsider"`) || strings.Contains(projDetail.raw, `"secret-squad"`) {
		t.Fatalf("GET /api/org/projects/%s leaked org directory to non-admin: %s", projectID, projDetail.raw)
	}

	teamsRes := gpuCall(t, app, "GET", "/api/org/teams", nil, anaHdr)
	if teamsRes.code != 200 {
		t.Fatalf("GET /api/org/teams: %d %s", teamsRes.code, teamsRes.raw)
	}
	if strings.Contains(teamsRes.raw, secretID) {
		t.Fatalf("GET /api/org/teams leaked inaccessible project id %s: %s", secretID, teamsRes.raw)
	}

	orgRes := gpuCall(t, app, "GET", "/api/org", nil, anaHdr)
	if orgRes.code != 200 {
		t.Fatalf("GET /api/org: %d %s", orgRes.code, orgRes.raw)
	}
	if strings.Contains(orgRes.raw, secretID) {
		t.Fatalf("GET /api/org leaked inaccessible project id %s: %s", secretID, orgRes.raw)
	}

	// 3. Pipeline fixes:
	// (a) Read-only user can POST personal /api/agent-rules without blanket write denial.
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	if r := gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{
		"scope": "personal", "settings": map[string]any{},
	}, vicHdr); r.code != 200 {
		t.Fatalf("read-only viewer POST personal /api/agent-rules: want 200, got %d %s", r.code, r.raw)
	}
	// (b) Org admin can access /api/gpu/admin/servers even if the current project is archived.
	if r := gpuCall(t, app, "POST", "/api/project/archive", map[string]any{}, hdrWithProject(ownerHdr, projectID)); r.code != 200 {
		t.Fatalf("archive project: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/gpu/admin/servers", nil, hdrWithProject(ownerHdr, projectID)); r.code != 200 {
		t.Fatalf("org admin GET /api/gpu/admin/servers on archived project: want 200, got %d %s", r.code, r.raw)
	}
}

func TestGrantHTTPPreservesCapabilitiesWhenOmitted(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerHdr := sessionCookie(app, "owner")
	grantPath := "/api/org/projects/" + projectID + "/grants"

	// Create a team containing ana for team grant regression coverage.
	teamObj, err := app.Org.CreateTeam(ctx, "owner", pyjson.NewObject("name", "core-team"))
	if err != nil {
		t.Fatal(err)
	}
	teamID := pyjson.Str(teamObj.Value("id"))
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "carl", "password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Org.AddTeamMember(ctx, "owner", teamID, pyjson.NewObject("user", "carl")); err != nil {
		t.Fatal(err)
	}

	// --- User grant via HTTP ---
	// (d) Brand-new grant without capabilities defaults to permission defaults.
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{"user": "ana", "permission": "write"}, ownerHdr); r.code != 200 {
		t.Fatalf("brand-new user grant: %d %s", r.code, r.raw)
	}
	caps0, _ := app.Org.ProjectCapabilities(ctx, "ana", projectID)
	if !caps0.EditGraph || !caps0.EditFiles || caps0.UseGPU {
		t.Fatalf("brand-new write grant caps = %+v", caps0)
	}

	// (c) Explicit capabilities map updates overrides.
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{
		"user":       "ana",
		"permission": "write",
		"capabilities": map[string]any{
			"use_gpu":             true,
			"edit_files":          false,
			"allowed_gpu_servers": []string{"gpu-a", "gpu-b"},
		},
	}, ownerHdr); r.code != 200 {
		t.Fatalf("explicit user caps: %d %s", r.code, r.raw)
	}

	// (a) Changing permission with capabilities key omitted preserves overrides & GPU allowlist.
	rPreserved := gpuCall(t, app, "POST", grantPath, map[string]any{"user": "ana", "permission": "admin"}, ownerHdr)
	if rPreserved.code != 200 {
		t.Fatalf("omitted-caps permission update: %d %s", rPreserved.code, rPreserved.raw)
	}
	grantCaps, _ := rPreserved.body["grant"].(map[string]any)["capabilities"].(map[string]any)
	if grantCaps["use_gpu"] != true || grantCaps["edit_files"] != false || grantCaps["manage_project"] != true {
		t.Fatalf("HTTP grant response capabilities lost overrides: %v", grantCaps)
	}
	capsAfter, _ := app.Org.ProjectCapabilities(ctx, "ana", projectID)
	if !capsAfter.UseGPU || capsAfter.EditFiles || !capsAfter.ManageProject ||
		len(capsAfter.AllowedGPUServers) != 2 || capsAfter.AllowedGPUServers[0] != "gpu-a" || capsAfter.AllowedGPUServers[1] != "gpu-b" {
		t.Fatalf("persisted user caps after omitted-caps update = %+v", capsAfter)
	}

	// (b) Explicit {} resets overrides back to permission defaults.
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{
		"user": "ana", "permission": "write", "capabilities": map[string]any{},
	}, ownerHdr); r.code != 200 {
		t.Fatalf("explicit {} reset: %d %s", r.code, r.raw)
	}
	capsReset, _ := app.Org.ProjectCapabilities(ctx, "ana", projectID)
	if capsReset.UseGPU || !capsReset.EditFiles || len(capsReset.AllowedGPUServers) != 0 {
		t.Fatalf("user caps after explicit {} reset = %+v", capsReset)
	}

	// --- Team grant via HTTP ---
	// (d) Brand-new team grant without capabilities defaults to "{}".
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{"team_id": teamID, "permission": "write"}, ownerHdr); r.code != 200 {
		t.Fatalf("brand-new team grant: %d %s", r.code, r.raw)
	}
	// (c) Explicit team capabilities updates overrides.
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{
		"team_id":    teamID,
		"permission": "write",
		"capabilities": map[string]any{
			"use_gpu":             true,
			"edit_files":          false,
			"allowed_gpu_servers": []string{"gpu-c"},
		},
	}, ownerHdr); r.code != 200 {
		t.Fatalf("explicit team caps: %d %s", r.code, r.raw)
	}
	// (a) Changing team permission with capabilities omitted preserves overrides.
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{"team_id": teamID, "permission": "read"}, ownerHdr); r.code != 200 {
		t.Fatalf("omitted-caps team permission update: %d %s", r.code, r.raw)
	}
	carlCaps, _ := app.Org.ProjectCapabilities(ctx, "carl", projectID)
	if !carlCaps.UseGPU || carlCaps.EditFiles || len(carlCaps.AllowedGPUServers) != 1 || carlCaps.AllowedGPUServers[0] != "gpu-c" {
		t.Fatalf("team member caps after omitted-caps update = %+v", carlCaps)
	}
	// (b) Explicit {} resets team overrides.
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{
		"team_id": teamID, "permission": "write", "capabilities": map[string]any{},
	}, ownerHdr); r.code != 200 {
		t.Fatalf("explicit {} team reset: %d %s", r.code, r.raw)
	}
	carlReset, _ := app.Org.ProjectCapabilities(ctx, "carl", projectID)
	if carlReset.UseGPU || !carlReset.EditFiles || len(carlReset.AllowedGPUServers) != 0 {
		t.Fatalf("team member caps after explicit {} reset = %+v", carlReset)
	}

	// Non-admin manager without use_gpu cannot update a member whose preserved grant holds use_gpu.
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"manage_members": true})
	grantUserCaps(t, app, projectID, "carl", "write", map[string]any{"use_gpu": true, "allowed_gpu_servers": []string{"gpu-a"}})
	anaHdr := hdrWithProject(sessionCookie(app, "ana"), projectID)
	if r := gpuCall(t, app, "POST", grantPath, map[string]any{"user": "carl", "permission": "read"}, anaHdr); r.code != 403 || r.errCode() != "GRANT_ABOVE_OWN" {
		t.Fatalf("manager without use_gpu omitted-caps update: want 403 GRANT_ABOVE_OWN, got %d %s", r.code, r.raw)
	}
}
