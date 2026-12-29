// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestCrossHarnessAgentAPIProvidersSpawnAndLookup(t *testing.T) {
	t.Parallel()
	app, team := permApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	closeSessionsAtEnd(t, app)
	ctx := context.Background()

	// Seed a second user ("bob") and a second project ("other") to verify
	// strict same-project and same-account isolation.
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject(
		"username", "bob", "password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	bobID, _ := app.Org.UserIDFor(ctx, "bob")
	if err := app.Org.SetProjectGrant(ctx, team, bobID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	ownerCookie := as(app, "owner", team)
	otherRes := mustOK(t, gpuCall(t, app, "POST", "/api/projects",
		map[string]any{"name": "OtherProject"}, ownerCookie), "create second project")
	otherProjID := otherRes.body["summary"].(map[string]any)["id"].(string)
	otherHdr := map[string]string{"X-ARK-Project": otherProjID}
	for k, v := range ownerCookie {
		if k != "X-ARK-Project" {
			otherHdr[k] = v
		}
	}

	// Inject a fake personal provider secret env var to verify /api/agent/v1/providers
	// never leaks credentials or configured_env names/values.
	const fakeSecret = "sk-test-supersecret-1234567890abcdef"
	if _, err := app.Org.SavePersonalAgents(ctx, "owner", pyjson.NewObject(
		"providers", pyjson.NewObject(
			"echo", pyjson.NewObject(
				"env", pyjson.NewObject("SECRET_API_KEY", fakeSecret),
			),
		),
	), []string{"echo"}); err != nil {
		t.Fatal(err)
	}

	// Create parent sessions:
	// - ownerPlan (owner, team, plan)
	// - ownerFull (owner, team, full_access)
	// - bobParent (bob, team, full_access)
	// - otherParent (owner, other project, full_access)
	ownerPlan := startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "OwnerPlan", "prompt": "p", "access_mode": "plan"}, ownerCookie))
	ownerFull := startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "OwnerFull", "prompt": "p", "access_mode": "full_access"}, ownerCookie))
	bobHdr := as(app, "bob", team)
	bobParent := startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "BobParent", "prompt": "p", "access_mode": "full_access"}, bobHdr))
	otherParent := startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "OtherParent", "prompt": "p", "access_mode": "full_access"}, otherHdr))

	// Mint personal session tokens for owner (write & read) and bob (write).
	ownerPlanWriteTok, _, err := app.Org.CreateSessionToken(ctx, "owner", ownerPlan, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ownerFullWriteTok, _, err := app.Org.CreateSessionToken(ctx, "owner", ownerFull, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ownerReadTok, _, err := app.Org.CreateSessionToken(ctx, "owner", ownerPlan, "read", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	bobWriteTok, _, err := app.Org.CreateSessionToken(ctx, "bob", bobParent, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentHdr := func(tok string) map[string]string {
		return map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Project": team}
	}

	// 1. GET /api/agent/v1/providers works for read and write tokens, zero secrets leaked.
	provRead := gpuCall(t, app, "GET", "/api/agent/v1/providers", nil, agentHdr(ownerReadTok))
	if provRead.code != 200 {
		t.Fatalf("read token /providers: %d %s", provRead.code, provRead.raw)
	}
	for _, forbidden := range []string{fakeSecret, "SECRET_API_KEY", "configured_env", "agent_options", "auth_detail", "read_token", "read_env"} {
		if strings.Contains(provRead.raw, forbidden) {
			t.Fatalf("/api/agent/v1/providers leaked %q in response: %s", forbidden, provRead.raw)
		}
	}
	if provRead.body["max_running_children"] != float64(maxRunningChildren) {
		t.Fatalf("max_running_children = %v, want %d", provRead.body["max_running_children"], maxRunningChildren)
	}
	if launch, _ := provRead.body["launch"].(map[string]any); launch["allowed"] != false {
		t.Fatalf("read token launch.allowed = %v, want false", launch)
	}

	// Non-orgAdmin ("bob") sees "shell" preset marked admin_only and unavailable.
	provBob := gpuCall(t, app, "GET", "/api/agent/v1/providers", nil, agentHdr(bobWriteTok))
	if provBob.code != 200 {
		t.Fatalf("bob /providers: %d %s", provBob.code, provBob.raw)
	}
	if launch, _ := provBob.body["launch"].(map[string]any); launch["allowed"] != true {
		t.Fatalf("bob write token launch.allowed = %v, want true", launch)
	}
	sawShell := false
	for _, raw := range provBob.body["providers"].([]any) {
		p := raw.(map[string]any)
		if p["id"] == "shell" {
			sawShell = true
			if p["available"] != false || p["disabled"] != "admin_only" {
				t.Fatalf("non-admin shell preset must be admin_only/unavailable: %v", p)
			}
		}
	}
	if sawShell {
		if r := gpuCall(t, app, "POST", "/api/agent/v1/sessions",
			map[string]any{"platform": "shell", "prompt": "id"}, agentHdr(bobWriteTok)); r.code != 403 {
			t.Fatalf("non-admin shell spawn: %d %s", r.code, r.raw)
		}
	}

	// 2. POST /api/agent/v1/sessions security, clamping, idempotency, and response sanitization.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/sessions",
		map[string]any{"platform": "echo", "prompt": "nope"}, agentHdr(ownerReadTok)); r.code != 403 {
		t.Fatalf("read token POST /api/agent/v1/sessions: got %d, want 403 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/sessions",
		map[string]any{"platform": "echo", "prompt": "cross-proj", "parent_id": otherParent}, agentHdr(ownerFullWriteTok)); r.code != 400 {
		t.Fatalf("cross-project parent_id: got %d, want 400 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/sessions",
		map[string]any{"platform": "echo", "prompt": "cross-user", "parent_id": bobParent}, agentHdr(ownerFullWriteTok)); r.code != 403 {
		t.Fatalf("other user parent_id: got %d, want 403 (%s)", r.code, r.raw)
	}

	// Clamping + auto parent_id + task_ref + client_request_id idempotency + stripped detail fields.
	spawnBody := map[string]any{
		"platform":          "echo",
		"title":             "ClampedChild",
		"prompt":            "work",
		"task_ref":          "T-1165",
		"access_mode":       "full_access",
		"client_request_id": "v1-spawn-0123456789",
	}
	rSpawn := gpuCall(t, app, "POST", "/api/agent/v1/sessions", spawnBody, agentHdr(ownerPlanWriteTok))
	childID := startedID(t, rSpawn)
	sObj := rSpawn.body["session"].(map[string]any)
	if sObj["parent_id"] != ownerPlan || sObj["access_mode"] != "plan" || sObj["task_ref"] != "T-1165" {
		t.Fatalf("unexpected child session: %v", sObj)
	}
	for _, stripped := range []string{"read_token", "read_env", "command_preview", "prompt", "workspace"} {
		if _, has := sObj[stripped]; has {
			t.Fatalf("POST /api/agent/v1/sessions must strip %q: %v", stripped, sObj)
		}
	}
	rDup := gpuCall(t, app, "POST", "/api/agent/v1/sessions", spawnBody, agentHdr(ownerPlanWriteTok))
	if startedID(t, rDup) != childID || rDup.body["deduplicated"] != true {
		t.Fatalf("deduplicated spawn mismatch: %s", rDup.raw)
	}
	dupObj := rDup.body["session"].(map[string]any)
	for _, stripped := range []string{"read_token", "read_env", "command_preview", "prompt", "workspace"} {
		if _, has := dupObj[stripped]; has {
			t.Fatalf("deduplicated POST /api/agent/v1/sessions must strip %q: %v", stripped, dupObj)
		}
	}

	// Enforce maxRunningChildren (8) on ownerFull.
	for i := 0; i < maxRunningChildren; i++ {
		r := gpuCall(t, app, "POST", "/api/agent/v1/sessions",
			map[string]any{"platform": "echo", "title": "Child", "prompt": "hold"}, agentHdr(ownerFullWriteTok))
		if r.code != 200 {
			t.Fatalf("child %d failed unexpectedly: %d %s", i+1, r.code, r.raw)
		}
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/sessions",
		map[string]any{"platform": "echo", "title": "Overflow", "prompt": "hold"}, agentHdr(ownerFullWriteTok)); r.code != 429 {
		t.Fatalf("9th child must return 429 TOO_MANY_CHILDREN, got %d %s", r.code, r.raw)
	}

	// 3. GET /api/agent/v1/sessions/{id} accepts s_... IDs with strict project/owner checks.
	got := gpuCall(t, app, "GET", "/api/agent/v1/sessions/"+childID, nil, agentHdr(ownerReadTok))
	if got.code != 200 {
		t.Fatalf("GET s_ session same project/owner: got %d %s", got.code, got.raw)
	}
	gotObj := got.body["session"].(map[string]any)
	if gotObj["id"] != childID || gotObj["parent_id"] != ownerPlan {
		t.Fatalf("GET s_ session mismatch: %v", gotObj)
	}
	for _, stripped := range []string{"read_token", "read_env", "command_preview", "prompt", "workspace"} {
		if _, has := gotObj[stripped]; has {
			t.Fatalf("GET /api/agent/v1/sessions/s_ must not expose %q: %v", stripped, gotObj)
		}
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/sessions/"+otherParent, nil, agentHdr(ownerReadTok)); r.code != 403 {
		t.Fatalf("cross-project GET s_: got %d, want 403 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/sessions/"+bobParent, nil, agentHdr(ownerReadTok)); r.code != 403 {
		t.Fatalf("cross-user GET s_: got %d, want 403 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/sessions/s_doesnotexist99", nil, agentHdr(ownerReadTok)); r.code != 404 {
		t.Fatalf("missing GET s_: got %d, want 404 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/sessions/bad-id", nil, agentHdr(ownerReadTok)); r.code != 400 {
		t.Fatalf("invalid non-s_ session id: got %d, want 400 (%s)", r.code, r.raw)
	}
}
