// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

func TestIsSessionManageAllowedPath(t *testing.T) {
	allowed := []struct{ method, path string }{
		{"GET", "/api/project"},
		{"PATCH", "/api/project"},
		{"PATCH", "/api/project/settings"},
		{"GET", "/api/project/branches"},
		{"POST", "/api/project/branches"},
		{"POST", "/api/agent/v1/project/branches"},
		{"POST", "/api/project/branches/rename"},
		{"GET", "/api/project/webhooks"},
		{"POST", "/api/project/webhooks/rules"},
		{"DELETE", "/api/project/webhooks/rules/whr_deadbeef"},
		{"POST", "/api/project/webhooks/deliveries/whd_deadbeef/retry"},
		{"GET", "/api/project/public-shares"},
		{"POST", "/api/project/public-shares"},
		{"POST", "/api/project/public-shares/sh_123/revoke"},
		{"GET", "/api/worktrees"},
		{"POST", "/api/worktrees/create"},
		{"POST", "/api/worktrees/remove"},
		{"GET", "/api/blackbox"},
		{"POST", "/api/blackbox"},
	}
	for _, tc := range allowed {
		if !isSessionManageAllowedPath(tc.method, tc.path) {
			t.Fatalf("expected %s %s to be in A-class session allowlist", tc.method, tc.path)
		}
	}
	denied := []struct{ method, path string }{
		{"POST", "/api/blackbox/snap_1/restore"},
		{"PATCH", "/api/auto-approval/config"},
		{"POST", "/api/agent-rules"},
		{"POST", "/api/prompts"},
		{"POST", "/api/cost/budgets"},
		{"POST", "/api/project/model-accounts"},
		{"GET", "/api/org/users"},
		{"POST", "/api/org/projects/p1/grants"},
		{"POST", "/api/project/archive"},
		{"DELETE", "/api/project"},
		{"POST", "/api/workspace/terminals"},
		{"POST", "/api/personal/agent-tokens"},
	}
	for _, tc := range denied {
		if isSessionManageAllowedPath(tc.method, tc.path) {
			t.Fatalf("security redline: %s %s must NOT be in A-class session allowlist", tc.method, tc.path)
		}
	}
}

func TestSessionTokenPermissionMatrix(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, projectID := authDesktopApp(t)

	// Member without manage_project.
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "alice", "password", desktopPassword, "role", "member")); err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}
	aliceID, err := app.Org.UserIDFor(ctx, "alice")
	if err != nil {
		t.Fatalf("UserIDFor alice: %v", err)
	}
	if err := app.Org.SetProjectGrant(ctx, projectID, aliceID, "write", ""); err != nil {
		t.Fatalf("SetProjectGrant alice: %v", err)
	}

	// write:manage stays rank 2 (never admin=3).
	if got := org.TokenProjectCap(scopeSessionWriteManage); got != 2 {
		t.Fatalf("TokenProjectCap(write:manage) = %d, want 2", got)
	}
	if got := org.TokenSetupRank(scopeSessionWriteManage); got != 2 {
		t.Fatalf("TokenSetupRank(write:manage) = %d, want 2", got)
	}
	// Manual PAT minting must reject write:manage.
	if _, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "manual", "scope", scopeSessionWriteManage)); err == nil {
		t.Fatal("expected manual CreateAgentToken(write:manage) to fail")
	}

	wSecret, _, _, err := app.Org.EnsureSessionToken(ctx, "owner", "s_full", "write", 0)
	if err != nil {
		t.Fatalf("EnsureSessionToken write: %v", err)
	}
	mSecret, _, _, err := app.Org.EnsureSessionToken(ctx, "owner", "s_mgr", scopeSessionWriteManage, 0)
	if err != nil {
		t.Fatalf("EnsureSessionToken write:manage: %v", err)
	}
	aliceMgrSecret, _, _, err := app.Org.EnsureSessionToken(ctx, "alice", "s_alice", scopeSessionWriteManage, 0)
	if err != nil {
		t.Fatalf("EnsureSessionToken alice write:manage: %v", err)
	}
	spoof, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", org.SessionTokenLabel+"fake", "scope", "write"))
	if err != nil {
		t.Fatalf("CreateAgentToken spoof: %v", err)
	}
	spoofSecret := pyjson.Str(spoof.Value("token"))

	call := func(secret, method, path string, body any) int {
		h := map[string]string{
			"X-ARK-Project": projectID,
			"Authorization": "Bearer " + secret,
		}
		return gpuCall(t, app, method, path, body, h).code
	}

	schedSave := map[string]any{
		"action": "save",
		"task": map[string]any{
			"name":     "T-1107 test schedule",
			"enabled":  false,
			"mode":     "suggest",
			"schedule": map[string]any{"kind": "hours", "every": 2},
			"prompt":   "hello",
		},
	}

	// D-0948: verified owner write session token manages schedules, cannot accept roadmap or hit A-class routes.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/schedules", schedSave, map[string]string{"X-ARK-Project": projectID, "Authorization": "Bearer " + wSecret}); r.code != 200 {
		t.Fatalf("verified owner write session token POST schedules = %d (%s), want 200", r.code, r.raw)
	}
	if code := call(wSecret, "POST", "/api/agent/v1/schedules", map[string]any{"action": "accept_roadmap"}); code != 403 {
		t.Fatalf("write session token accept_roadmap = %d, want 403", code)
	}
	if code := call(wSecret, "PATCH", "/api/project", map[string]any{"description": "no"}); code != 403 {
		t.Fatalf("default write session token PATCH /api/project = %d, want 403", code)
	}
	if code := call(wSecret, "POST", "/api/blackbox", map[string]any{"reason": "no"}); code != 403 {
		t.Fatalf("default write session token POST /api/blackbox = %d, want 403", code)
	}

	// Spoofed manual PAT with session label prefix must still be blocked on schedules.
	if code := call(spoofSecret, "POST", "/api/agent/v1/schedules", schedSave); code != 403 {
		t.Fatalf("spoofed manual PAT POST schedules = %d, want 403", code)
	}

	// D-0949: opt-in write:manage unlocks A-class routes while keeping B/C redlines 403.
	if code := call(mSecret, "PATCH", "/api/project", map[string]any{"description": "t1107-ok"}); code != 200 {
		t.Fatalf("write:manage PATCH /api/project = %d, want 200", code)
	}
	if code := call(mSecret, "GET", "/api/project/webhooks", nil); code != 200 {
		t.Fatalf("write:manage GET /api/project/webhooks = %d, want 200", code)
	}
	if code := call(mSecret, "POST", "/api/project/public-shares", map[string]any{"title": "s"}); code == 403 {
		t.Fatalf("write:manage POST /api/project/public-shares unexpectedly returned 403")
	}
	for _, blocked := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/blackbox/snap_1/restore", map[string]any{}},
		{"PATCH", "/api/auto-approval/config", map[string]any{}},
		{"POST", "/api/agent-rules", map[string]any{"scope": "project"}},
		{"GET", "/api/org/users", nil},
		{"POST", "/api/project/archive", map[string]any{}},
		{"POST", "/api/personal/agent-tokens", map[string]any{"label": "x", "scope": "read"}},
		{"POST", "/api/agent/v1/schedules", map[string]any{"action": "accept_roadmap"}},
	} {
		if code := call(mSecret, blocked.method, blocked.path, blocked.body); code != 401 && code != 403 {
			t.Fatalf("redline %s %s with write:manage = %d, want 401 or 403", blocked.method, blocked.path, code)
		}
	}

	// Non-admin user (alice) must never gain manage_project even with write:manage.
	if code := call(aliceMgrSecret, "POST", "/api/agent/v1/schedules", schedSave); code != 403 {
		t.Fatalf("alice write:manage POST schedules = %d, want 403", code)
	}
	if code := call(aliceMgrSecret, "PATCH", "/api/project", map[string]any{"description": "no"}); code != 403 {
		t.Fatalf("alice write:manage PATCH /api/project = %d, want 403", code)
	}
}
