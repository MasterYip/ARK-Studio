// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// T-0571 / D-0366 full multi-role × multi-channel × route-family permission
// matrix integration test suite.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

func createTestUser(t *testing.T, app *App, username, role string) string {
	t.Helper()
	res, err := app.Org.CreateUser(context.Background(), "owner", pyjson.NewObject(
		"username", username,
		"password", desktopPassword,
		"role", role,
	))
	if err != nil {
		t.Fatalf("create user %s (%s): %v", username, role, err)
	}
	return pyjson.Str(res.Value("id"))
}

func makePersonalTokenHdr(t *testing.T, app *App, username, scope, projectID string) map[string]string {
	t.Helper()
	tok, err := app.Org.CreateAgentToken(context.Background(), username, pyjson.NewObject(
		"label", "matrix-"+scope,
		"scope", scope,
	))
	if err != nil {
		t.Fatalf("create agent token %s/%s: %v", username, scope, err)
	}
	return map[string]string{
		"Authorization": "Bearer " + pyjson.Str(tok.Value("token")),
		"X-ARK-Project": projectID,
	}
}

type matrixExpect struct {
	allow bool   // true -> expect non-auth-error (200 or domain 400/404/409/503, never 401/403)
	code  int    // exact status when !allow (0 = accept 401/403/404 as denied)
	errID string // optional exact error code substring when !allow
}

func deny(code int, errID string) matrixExpect {
	return matrixExpect{allow: false, code: code, errID: errID}
}
func allow() matrixExpect { return matrixExpect{allow: true} }

func assertMatrix(t *testing.T, principal, route string, r gpuReply, want matrixExpect) {
	t.Helper()
	if want.allow {
		if r.code == 401 || r.code == 403 || (r.code == 404 && r.errCode() == "PROJECT_NOT_ACCESSIBLE") {
			t.Errorf("[%s] %s: expected ALLOWED (not 401/403), got %d %s", principal, route, r.code, r.raw)
		}
		return
	}
	if want.code != 0 && r.code != want.code {
		t.Errorf("[%s] %s: expected HTTP %d (%s), got %d %s", principal, route, want.code, want.errID, r.code, r.raw)
		return
	}
	if want.code == 0 && r.code != 401 && r.code != 403 && r.code != 404 {
		t.Errorf("[%s] %s: expected DENIED (401/403/404), got %d %s", principal, route, r.code, r.raw)
		return
	}
	if want.errID != "" && r.errCode() != want.errID {
		t.Errorf("[%s] %s: expected errCode %q, got %q (HTTP %d %s)", principal, route, want.errID, r.errCode(), r.code, r.raw)
	}
}

func TestPermissionMatrixHTTP(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	app.Bind("0.0.0.0", 8765)
	setIsolation(t, app, map[string]any{"enforced": false})

	// Configure GPU servers (shared-a, shared-b, owner-personal) with queue enabled
	// so GPU scope & allowlist authorization is exercised directly.
	gpuCfg := filepath.Join(t.TempDir(), "gpu_servers.yaml")
	cfgYAML := `enabled: true
queue:
  enabled: true
servers:
  - name: owner-personal
    host: 127.0.0.1
    scope: owner
    owner: owner
  - name: shared-a
    host: 127.0.0.1
    scope: all
  - name: shared-b
    host: 127.0.0.1
    scope: projects
    projects: [` + projectID + `]
`
	if err := os.WriteFile(gpuCfg, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_SERVERS_CONFIG", gpuCfg)
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())

	// Seed a file and a unit so workspace/handoff routes have real targets.
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	if r := gpuCall(t, app, "POST", "/api/workspace/create", map[string]any{
		"path": "matrix.txt", "kind": "file", "content": "v0",
	}, ownerHdr); r.code != 200 {
		t.Fatalf("seed workspace file: %d %s", r.code, r.raw)
	}
	uSeed := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Seed Task"}, ownerHdr)
	if uSeed.code != 200 {
		t.Fatalf("seed unit: %d %s", uSeed.code, uSeed.raw)
	}
	seedUID := uSeed.body["unit"].(map[string]any)["uid"].(string)

	// Create all test accounts covering the full role & capability spectrum.
	createTestUser(t, app, "adm", "admin")
	createTestUser(t, app, "outsider", "member")
	createTestUser(t, app, "reader", "member")
	createTestUser(t, app, "reader_up", "member")
	createTestUser(t, app, "writer", "member")
	createTestUser(t, app, "writer_strip", "member")
	createTestUser(t, app, "writer_gpu", "member")
	createTestUser(t, app, "writer_mgr", "member")
	createTestUser(t, app, "padmin", "member")
	createTestUser(t, app, "target_user", "member")

	// Grants & capability overrides.
	grantUserCaps(t, app, projectID, "reader", "read", nil)
	grantUserCaps(t, app, projectID, "reader_up", "read", map[string]any{
		"edit_graph":     true,
		"edit_files":     true,
		"manage_project": true,
	})
	grantUserCaps(t, app, projectID, "writer", "write", nil)
	grantUserCaps(t, app, projectID, "writer_strip", "write", map[string]any{
		"edit_graph": false,
		"edit_files": false,
		"run_agents": false,
	})
	grantUserCaps(t, app, projectID, "writer_gpu", "write", map[string]any{
		"use_gpu":             true,
		"allowed_gpu_servers": []string{"shared-a"},
	})
	grantUserCaps(t, app, projectID, "writer_mgr", "write", map[string]any{
		"manage_project": true,
		"manage_members": true,
	})
	grantUserCaps(t, app, projectID, "padmin", "admin", nil)

	// Org viewer ("vic") granted explicit admin + all caps true in DB -> MUST stay read-only!
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	vicID, _ := app.Org.UserIDFor(ctx, "vic")
	if err := app.Org.SetProjectGrantWithCapabilities(ctx, projectID, vicID, "admin",
		`{"edit_graph":true,"edit_files":true,"run_agents":true,"use_gpu":true,"manage_project":true,"manage_members":true}`,
		ownerID); err != nil {
		t.Fatal(err)
	}

	// Paired mobile devices (owned by owner, pinned to projectID).
	mobROTok, _ := pairPhone(t, app, "owner", projectID, "read_only")
	mobRWTok, _ := pairPhone(t, app, "owner", projectID, "full")

	// Personal agent tokens (owned by owner across all 4 scopes).
	tokRead := makePersonalTokenHdr(t, app, "owner", "read", projectID)
	tokWrite := makePersonalTokenHdr(t, app, "owner", "write", projectID)
	tokSettings := makePersonalTokenHdr(t, app, "owner", "settings:write", projectID)
	tokAdmin := makePersonalTokenHdr(t, app, "owner", "admin", projectID)

	type principalRow struct {
		name           string
		hdr            map[string]string
		readBoot       matrixExpect
		editGraph      matrixExpect
		agentEditGraph matrixExpect
		editFiles      matrixExpect
		taskHandoff    matrixExpect
		gpuSharedA     matrixExpect
		gpuSharedB     matrixExpect
		patchProject   matrixExpect
		postSchedule   matrixExpect
		postBlackbox   matrixExpect
		postModelAccts matrixExpect
		postAgentRules matrixExpect
		manageMembers  matrixExpect
		archiveProject matrixExpect
		orgGPUAdmin    matrixExpect
		orgCreateUser  matrixExpect
	}

	// Note: For routes where allowed execution may hit a non-auth domain error
	// (e.g., task-handoff with unknown session returns 400 INBOX_SESSION_INVALID,
	// schedules with empty body returns 400, GPU submit with unreachable SSH or
	// missing spec returns 400/502/etc.), allow() asserts the auth/capability gate
	// PASSED (no 401/403/PROJECT_NOT_ACCESSIBLE).
	rows := []principalRow{
		{
			name:           "unauthenticated",
			hdr:            map[string]string{"X-ARK-Project": projectID},
			readBoot:       deny(401, "AUTH_REQUIRED"),
			editGraph:      deny(401, "AUTH_REQUIRED"),
			agentEditGraph: deny(401, "AUTH_REQUIRED"),
			editFiles:      deny(401, "AUTH_REQUIRED"),
			taskHandoff:    deny(401, "AUTH_REQUIRED"),
			gpuSharedA:     deny(401, "AUTH_REQUIRED"),
			gpuSharedB:     deny(401, "AUTH_REQUIRED"),
			patchProject:   deny(401, "AUTH_REQUIRED"),
			postSchedule:   deny(401, "AUTH_REQUIRED"),
			postBlackbox:   deny(401, "AUTH_REQUIRED"),
			postModelAccts: deny(401, "AUTH_REQUIRED"),
			postAgentRules: deny(401, "AUTH_REQUIRED"),
			manageMembers:  deny(401, "AUTH_REQUIRED"),
			archiveProject: deny(401, "AUTH_REQUIRED"),
			orgGPUAdmin:    deny(401, "AUTH_REQUIRED"),
			orgCreateUser:  deny(401, "AUTH_REQUIRED"),
		},
		{
			name:           "org_owner",
			hdr:            ownerHdr,
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(401, ""), // /api/agent/v1/* requires an agent token
			editFiles:      allow(),
			taskHandoff:    allow(),
			gpuSharedA:     allow(),
			gpuSharedB:     allow(),
			patchProject:   allow(),
			postSchedule:   allow(),
			postBlackbox:   allow(),
			postModelAccts: allow(),
			postAgentRules: allow(),
			manageMembers:  allow(),
			archiveProject: allow(),
			orgGPUAdmin:    allow(),
			orgCreateUser:  allow(),
		},
		{
			name:           "org_admin_no_manual_grant",
			hdr:            hdrWithProject(sessionCookie(app, "adm"), projectID),
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(401, ""),
			editFiles:      allow(),
			taskHandoff:    allow(),
			gpuSharedA:     allow(),
			gpuSharedB:     allow(),
			patchProject:   allow(),
			postSchedule:   allow(),
			postBlackbox:   allow(),
			postModelAccts: allow(),
			postAgentRules: allow(),
			manageMembers:  allow(),
			archiveProject: allow(),
			orgGPUAdmin:    allow(),
			orgCreateUser:  allow(),
		},
		{
			// Ungranted member cannot open projectID; browser tab preference falls back
			// to Demo (verified explicitly below via /api/projects/{id}/open -> 403 and
			// manifest.id != projectID). On Demo they still cannot manage/archive/GPU.
			name:           "ungranted_member",
			hdr:            hdrWithProject(sessionCookie(app, "outsider"), projectID),
			readBoot:       allow(),
			editGraph:      allow(), // falls back to Demo, never projectID
			agentEditGraph: deny(401, ""),
			editFiles:      allow(), // falls back to Demo
			taskHandoff:    allow(), // falls back to Demo
			gpuSharedA:     deny(403, "GPU_FORBIDDEN"),
			gpuSharedB:     deny(403, "GPU_FORBIDDEN"),
			patchProject:   deny(403, codeCapabilityForbidden),
			postSchedule:   deny(403, codeCapabilityForbidden),
			postBlackbox:   deny(403, codeCapabilityForbidden),
			postModelAccts: deny(403, codeCapabilityForbidden),
			postAgentRules: deny(403, codeCapabilityForbidden),
			manageMembers:  deny(404, ""), // projectID grant route refuses non-accessible project
			archiveProject: deny(403, "PROJECT_FORBIDDEN"),
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "project_read",
			hdr:            hdrWithProject(sessionCookie(app, "reader"), projectID),
			readBoot:       allow(),
			editGraph:      deny(403, "PROJECT_FORBIDDEN"),
			agentEditGraph: deny(403, "PROJECT_FORBIDDEN"),
			editFiles:      deny(403, "PROJECT_FORBIDDEN"),
			taskHandoff:    deny(403, "PROJECT_FORBIDDEN"),
			gpuSharedA:     deny(403, "PROJECT_FORBIDDEN"),
			gpuSharedB:     deny(403, "PROJECT_FORBIDDEN"),
			patchProject:   deny(403, "PROJECT_FORBIDDEN"),
			postSchedule:   deny(403, "PROJECT_FORBIDDEN"),
			postBlackbox:   deny(403, "PROJECT_FORBIDDEN"),
			postModelAccts: deny(403, "PROJECT_FORBIDDEN"),
			postAgentRules: deny(403, codeCapabilityForbidden),
			manageMembers:  deny(403, codeCapabilityForbidden),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"),
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "project_read_upward_overrides",
			hdr:            hdrWithProject(sessionCookie(app, "reader_up"), projectID),
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(401, ""),
			editFiles:      allow(),
			taskHandoff:    deny(403, "PROJECT_FORBIDDEN"), // run_agents stays false
			gpuSharedA:     deny(403, ""),                  // use_gpu stays false
			gpuSharedB:     deny(403, ""),
			patchProject:   allow(),
			postSchedule:   allow(),
			postBlackbox:   allow(),
			postModelAccts: allow(),
			postAgentRules: allow(),
			manageMembers:  deny(403, codeCapabilityForbidden),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"), // archive stays admin-only!
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "project_write_default",
			hdr:            hdrWithProject(sessionCookie(app, "writer"), projectID),
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(401, ""),
			editFiles:      allow(),
			taskHandoff:    allow(),
			gpuSharedA:     deny(403, ""),
			gpuSharedB:     deny(403, ""),
			patchProject:   deny(403, codeCapabilityForbidden),
			postSchedule:   deny(403, codeCapabilityForbidden),
			postBlackbox:   deny(403, codeCapabilityForbidden),
			postModelAccts: deny(403, codeCapabilityForbidden),
			postAgentRules: deny(403, codeCapabilityForbidden),
			manageMembers:  deny(403, codeCapabilityForbidden),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"),
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "project_write_stripped",
			hdr:            hdrWithProject(sessionCookie(app, "writer_strip"), projectID),
			readBoot:       allow(),
			editGraph:      deny(403, codeCapabilityForbidden),
			agentEditGraph: deny(403, codeCapabilityForbidden),
			editFiles:      deny(403, codeCapabilityForbidden),
			taskHandoff:    deny(403, codeCapabilityForbidden),
			gpuSharedA:     deny(403, ""),
			gpuSharedB:     deny(403, ""),
			patchProject:   deny(403, codeCapabilityForbidden),
			postSchedule:   deny(403, codeCapabilityForbidden),
			postBlackbox:   deny(403, codeCapabilityForbidden),
			postModelAccts: deny(403, codeCapabilityForbidden),
			postAgentRules: deny(403, codeCapabilityForbidden),
			manageMembers:  deny(403, codeCapabilityForbidden),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"),
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "project_write_gpu_subset",
			hdr:            hdrWithProject(sessionCookie(app, "writer_gpu"), projectID),
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(401, ""),
			editFiles:      allow(),
			taskHandoff:    allow(),
			gpuSharedA:     allow(),
			gpuSharedB:     deny(0, ""), // 403/404 non-enumeration
			patchProject:   deny(403, codeCapabilityForbidden),
			postSchedule:   deny(403, codeCapabilityForbidden),
			postBlackbox:   deny(403, codeCapabilityForbidden),
			postModelAccts: deny(403, codeCapabilityForbidden),
			postAgentRules: deny(403, codeCapabilityForbidden),
			manageMembers:  deny(403, codeCapabilityForbidden),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"),
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "project_write_managers",
			hdr:            hdrWithProject(sessionCookie(app, "writer_mgr"), projectID),
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(401, ""),
			editFiles:      allow(),
			taskHandoff:    allow(),
			gpuSharedA:     deny(403, ""),
			gpuSharedB:     deny(403, ""),
			patchProject:   allow(),
			postSchedule:   allow(),
			postBlackbox:   allow(),
			postModelAccts: allow(),
			postAgentRules: allow(),
			manageMembers:  allow(),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"), // D-0366: archive stays admin-only
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "project_admin",
			hdr:            hdrWithProject(sessionCookie(app, "padmin"), projectID),
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(401, ""),
			editFiles:      allow(),
			taskHandoff:    allow(),
			gpuSharedA:     allow(),
			gpuSharedB:     allow(),
			patchProject:   allow(),
			postSchedule:   allow(),
			postBlackbox:   allow(),
			postModelAccts: allow(),
			postAgentRules: allow(),
			manageMembers:  allow(),
			archiveProject: allow(),
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			name:           "org_viewer_granted_admin",
			hdr:            hdrWithProject(sessionCookie(app, "vic"), projectID),
			readBoot:       allow(),
			editGraph:      deny(403, "PROJECT_FORBIDDEN"),
			agentEditGraph: deny(403, "PROJECT_FORBIDDEN"),
			editFiles:      deny(403, "PROJECT_FORBIDDEN"),
			taskHandoff:    deny(403, "PROJECT_FORBIDDEN"),
			gpuSharedA:     deny(403, "PROJECT_FORBIDDEN"),
			gpuSharedB:     deny(403, "PROJECT_FORBIDDEN"),
			patchProject:   deny(403, "PROJECT_FORBIDDEN"),
			postSchedule:   deny(403, "PROJECT_FORBIDDEN"),
			postBlackbox:   deny(403, "PROJECT_FORBIDDEN"),
			postModelAccts: deny(403, "PROJECT_FORBIDDEN"),
			postAgentRules: deny(403, codeCapabilityForbidden),
			manageMembers:  deny(403, codeCapabilityForbidden),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"),
			orgGPUAdmin:    deny(403, ""),
			orgCreateUser:  deny(403, ""),
		},
		{
			// T-1107 / D-0949: bindPersonalToken authenticates arka_ tokens on A-class
			// session-manage routes (PATCH /api/project, POST /api/blackbox) so only
			// verified write:manage session tokens pass; all regular PATs are cleared
			// and explicitly rejected with 403 AGENT_TOKEN_SCOPE (no cookie fallback).
			name:           "agent_token_read",
			hdr:            tokRead,
			readBoot:       deny(401, "AUTH_REQUIRED"),
			editGraph:      deny(401, "AUTH_REQUIRED"),
			agentEditGraph: deny(403, "AGENT_TOKEN_SCOPE"),
			editFiles:      deny(401, "AUTH_REQUIRED"),
			taskHandoff:    deny(401, "AUTH_REQUIRED"),
			gpuSharedA:     deny(401, "AUTH_REQUIRED"),
			gpuSharedB:     deny(401, "AUTH_REQUIRED"),
			patchProject:   deny(403, "AGENT_TOKEN_SCOPE"),
			postSchedule:   deny(401, "AUTH_REQUIRED"),
			postBlackbox:   deny(403, "AGENT_TOKEN_SCOPE"),
			postModelAccts: deny(401, "AUTH_REQUIRED"),
			postAgentRules: deny(401, "AUTH_REQUIRED"),
			manageMembers:  deny(401, "AUTH_REQUIRED"),
			archiveProject: deny(401, "AUTH_REQUIRED"),
			orgGPUAdmin:    deny(401, "AUTH_REQUIRED"),
			orgCreateUser:  deny(401, "AUTH_REQUIRED"),
		},
		{
			name:           "agent_token_write",
			hdr:            tokWrite,
			readBoot:       deny(401, "AUTH_REQUIRED"),
			editGraph:      deny(401, "AUTH_REQUIRED"),
			agentEditGraph: allow(),
			editFiles:      deny(401, "AUTH_REQUIRED"),
			taskHandoff:    deny(401, "AUTH_REQUIRED"),
			gpuSharedA:     deny(401, "AUTH_REQUIRED"),
			gpuSharedB:     deny(401, "AUTH_REQUIRED"),
			patchProject:   deny(403, "AGENT_TOKEN_SCOPE"),
			postSchedule:   deny(401, "AUTH_REQUIRED"),
			postBlackbox:   deny(403, "AGENT_TOKEN_SCOPE"),
			postModelAccts: deny(401, "AUTH_REQUIRED"),
			postAgentRules: deny(401, "AUTH_REQUIRED"),
			manageMembers:  deny(401, "AUTH_REQUIRED"),
			archiveProject: deny(401, "AUTH_REQUIRED"),
			orgGPUAdmin:    deny(401, "AUTH_REQUIRED"),
			orgCreateUser:  deny(401, "AUTH_REQUIRED"),
		},
		{
			// settings:write PAT is capped at read on project routes (cannot write units),
			// while allowed on personal model-accounts (checked below).
			name:           "agent_token_settings_write",
			hdr:            tokSettings,
			readBoot:       deny(401, "AUTH_REQUIRED"),
			editGraph:      deny(401, "AUTH_REQUIRED"),
			agentEditGraph: deny(403, "AGENT_TOKEN_SCOPE"),
			editFiles:      deny(401, "AUTH_REQUIRED"),
			taskHandoff:    deny(401, "AUTH_REQUIRED"),
			gpuSharedA:     deny(401, "AUTH_REQUIRED"),
			gpuSharedB:     deny(401, "AUTH_REQUIRED"),
			patchProject:   deny(403, "AGENT_TOKEN_SCOPE"),
			postSchedule:   deny(401, "AUTH_REQUIRED"),
			postBlackbox:   deny(403, "AGENT_TOKEN_SCOPE"),
			postModelAccts: deny(401, "AUTH_REQUIRED"),
			postAgentRules: deny(401, "AUTH_REQUIRED"),
			manageMembers:  deny(401, "AUTH_REQUIRED"),
			archiveProject: deny(401, "AUTH_REQUIRED"),
			orgGPUAdmin:    deny(401, "AUTH_REQUIRED"),
			orgCreateUser:  deny(401, "AUTH_REQUIRED"),
		},
		{
			name:           "agent_token_admin",
			hdr:            tokAdmin,
			readBoot:       deny(401, "AUTH_REQUIRED"),
			editGraph:      deny(401, "AUTH_REQUIRED"),
			agentEditGraph: allow(),
			editFiles:      deny(401, "AUTH_REQUIRED"),
			taskHandoff:    deny(401, "AUTH_REQUIRED"),
			gpuSharedA:     deny(401, "AUTH_REQUIRED"),
			gpuSharedB:     deny(401, "AUTH_REQUIRED"),
			patchProject:   deny(403, "AGENT_TOKEN_SCOPE"),
			postSchedule:   deny(401, "AUTH_REQUIRED"),
			postBlackbox:   deny(403, "AGENT_TOKEN_SCOPE"),
			postModelAccts: deny(401, "AUTH_REQUIRED"),
			postAgentRules: deny(401, "AUTH_REQUIRED"),
			manageMembers:  deny(401, "AUTH_REQUIRED"),
			archiveProject: deny(401, "AUTH_REQUIRED"),
			orgGPUAdmin:    deny(401, "AUTH_REQUIRED"),
			orgCreateUser:  deny(401, "AUTH_REQUIRED"),
		},
		{
			name:           "mobile_read_only",
			hdr:            mobileHeader(mobROTok),
			readBoot:       allow(),
			editGraph:      deny(403, "MOBILE_READ_ONLY"),
			agentEditGraph: deny(403, "MOBILE_READ_ONLY"),
			editFiles:      deny(403, "MOBILE_READ_ONLY"),
			taskHandoff:    deny(403, "MOBILE_READ_ONLY"),
			gpuSharedA:     deny(403, "MOBILE_READ_ONLY"),
			gpuSharedB:     deny(403, "MOBILE_READ_ONLY"),
			patchProject:   deny(403, "MOBILE_READ_ONLY"),
			postSchedule:   deny(403, "MOBILE_READ_ONLY"),
			postBlackbox:   deny(403, "MOBILE_READ_ONLY"),
			postModelAccts: deny(403, "MOBILE_READ_ONLY"),
			postAgentRules: deny(403, "MOBILE_READ_ONLY"),
			manageMembers:  deny(403, "MOBILE_READ_ONLY"),
			archiveProject: deny(403, "MOBILE_READ_ONLY"),
			orgGPUAdmin:    deny(403, "MOBILE_SCOPE"),
			orgCreateUser:  deny(403, "MOBILE_READ_ONLY"),
		},
		{
			name:           "mobile_read_write",
			hdr:            mobileHeader(mobRWTok),
			readBoot:       allow(),
			editGraph:      allow(),
			agentEditGraph: deny(403, "MOBILE_SCOPE"),
			editFiles:      allow(),
			taskHandoff:    allow(),
			gpuSharedA:     deny(403, "MOBILE_SCOPE"),
			gpuSharedB:     deny(403, "MOBILE_SCOPE"),
			patchProject:   deny(403, codeCapabilityForbidden), // D-0366: manage_project stripped on mobile
			postSchedule:   deny(403, "MOBILE_SCOPE"),
			postBlackbox:   deny(403, "MOBILE_SCOPE"),
			postModelAccts: deny(403, codeCapabilityForbidden), // D-0366: manage_project stripped on mobile
			postAgentRules: deny(403, codeCapabilityForbidden), // D-0366: manage_project stripped on mobile
			manageMembers:  deny(403, "MOBILE_SCOPE"),
			archiveProject: deny(403, "PROJECT_FORBIDDEN"), // D-0366: mobile capped at write, cannot archive
			orgGPUAdmin:    deny(403, "MOBILE_SCOPE"),
			orgCreateUser:  deny(403, "MOBILE_SCOPE"),
		},
	}

	// Explicit non-access verification for ungranted_member against projectID.
	outHdr := hdrWithProject(sessionCookie(app, "outsider"), projectID)
	if r := gpuCall(t, app, "POST", "/api/projects/open", map[string]any{"id": projectID}, outHdr); r.code != 403 && r.code != 404 {
		t.Fatalf("ungranted_member open projectID: want 403/404, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/bootstrap", nil, outHdr); r.code == 200 {
		if m, _ := r.body["manifest"].(map[string]any); m != nil && m["id"] == projectID {
			t.Fatalf("ungranted_member GET /api/bootstrap must never open ungranted project %s", projectID)
		}
	}

	// Verify personal agent token scope differentiation on personalModelAccountsPath.
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, tokWrite); r.code != 403 {
		t.Fatalf("write PAT GET %s: want 403, got %d %s", personalModelAccountsPath, r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, tokSettings); r.code != 200 {
		t.Fatalf("settings:write PAT GET %s: want 200, got %d %s", personalModelAccountsPath, r.code, r.raw)
	}

	for _, tc := range rows {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			assertMatrix(t, tc.name, "GET /api/bootstrap",
				gpuCall(t, app, "GET", "/api/bootstrap", nil, tc.hdr), tc.readBoot)

			assertMatrix(t, tc.name, "POST /api/units",
				gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "note", "title": "m-" + tc.name}, tc.hdr), tc.editGraph)

			assertMatrix(t, tc.name, "POST /api/agent/v1/units",
				gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "note", "title": "am-" + tc.name}, tc.hdr), tc.agentEditGraph)

			// Refresh base_hash via owner so file save doesn't fail on hash mismatch when allowed.
			fRes := gpuCall(t, app, "GET", "/api/workspace/file?path=matrix.txt", nil, ownerHdr)
			assertMatrix(t, tc.name, "POST /api/workspace/file",
				gpuCall(t, app, "POST", "/api/workspace/file", map[string]any{
					"path": "matrix.txt", "content": "by-" + tc.name, "base_hash": fRes.body["hash"],
				}, tc.hdr), tc.editFiles)

			// Handoff with nonexistent session id: auth+run_agents runs before session lookup (returns 400 when allowed).
			assertMatrix(t, tc.name, "POST /api/task-handoff",
				gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{"unit": seedUID, "session": "s_20261211000000abcdef"}, tc.hdr), tc.taskHandoff)

			assertMatrix(t, tc.name, "POST /api/gpu/jobs (shared-a)",
				gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{"server": "shared-a", "command": ""}, tc.hdr), tc.gpuSharedA)

			assertMatrix(t, tc.name, "POST /api/gpu/jobs (shared-b)",
				gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{"server": "shared-b", "command": ""}, tc.hdr), tc.gpuSharedB)

			assertMatrix(t, tc.name, "PATCH /api/project",
				gpuCall(t, app, "PATCH", "/api/project", map[string]any{"description": "by-" + tc.name}, tc.hdr), tc.patchProject)

			assertMatrix(t, tc.name, "POST /api/schedules",
				gpuCall(t, app, "POST", "/api/schedules", map[string]any{}, tc.hdr), tc.postSchedule)

			assertMatrix(t, tc.name, "POST /api/blackbox",
				gpuCall(t, app, "POST", "/api/blackbox", map[string]any{"note": "m-" + tc.name}, tc.hdr), tc.postBlackbox)

			assertMatrix(t, tc.name, "POST /api/project/model-accounts",
				gpuCall(t, app, "POST", "/api/project/model-accounts", map[string]any{"defaults": map[string]any{}}, tc.hdr), tc.postModelAccts)

			assertMatrix(t, tc.name, "POST /api/agent-rules (project)",
				gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{"scope": "project", "settings": map[string]any{}}, tc.hdr), tc.postAgentRules)

			assertMatrix(t, tc.name, "POST /api/org/projects/{id}/grants",
				gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/grants", map[string]any{"user": "target_user", "permission": "read"}, tc.hdr), tc.manageMembers)

			// Archive & immediately unarchive when allowed so later subtests see an active project!
			archRes := gpuCall(t, app, "POST", "/api/project/archive", map[string]any{}, tc.hdr)
			assertMatrix(t, tc.name, "POST /api/project/archive", archRes, tc.archiveProject)
			if archRes.code == 200 {
				if u := gpuCall(t, app, "POST", "/api/project/unarchive", map[string]any{}, ownerHdr); u.code != 200 {
					t.Fatalf("restore unarchive after %s: %d %s", tc.name, u.code, u.raw)
				}
			}

			assertMatrix(t, tc.name, "GET /api/gpu/admin/servers",
				gpuCall(t, app, "GET", "/api/gpu/admin/servers", nil, tc.hdr), tc.orgGPUAdmin)

			assertMatrix(t, tc.name, "POST /api/org/users",
				gpuCall(t, app, "POST", "/api/org/users", map[string]any{"username": "", "password": ""}, tc.hdr), tc.orgCreateUser)
		})
	}

	// Extra check on personal agent token write vs admin scope on /api/agent/v1/project/branches (manage_project).
	if r := gpuCall(t, app, "POST", "/api/agent/v1/project/branches", map[string]any{"prefixes": []string{"x"}}, tokWrite); r.code != 403 || r.errCode() != codeCapabilityForbidden {
		t.Fatalf("write-scope agent token POST /api/agent/v1/project/branches: want 403 %s, got %d %s", codeCapabilityForbidden, r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/project/branches", map[string]any{"prefixes": []string{"x"}}, tokAdmin); r.code == 401 || r.code == 403 {
		t.Fatalf("admin-scope agent token POST /api/agent/v1/project/branches: expected allowed, got %d %s", r.code, r.raw)
	}
}

func TestPermissionMatrixOrdinaryTokenIgnoresOwnerCookie(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerCookie := sessionCookie(app, "owner")["Cookie"]
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Confirm the owner cookie alone is authorized on both A-class routes.
	if r := gpuCall(t, app, "PATCH", "/api/project", map[string]any{"description": "cookie-ok"}, ownerHdr); r.code != 200 {
		t.Fatalf("owner cookie PATCH /api/project: want 200, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/blackbox", map[string]any{"note": "cookie-ok"}, ownerHdr); r.code != 200 {
		t.Fatalf("owner cookie POST /api/blackbox: want 200, got %d %s", r.code, r.raw)
	}

	// Pairing any ordinary PAT with a valid owner cookie must still fail with 403 AGENT_TOKEN_SCOPE (no cookie fallback).
	for _, scope := range []string{"read", "write", "settings:write", "admin"} {
		tokHdr := makePersonalTokenHdr(t, app, "owner", scope, projectID)
		tokHdr["Cookie"] = ownerCookie
		for _, tc := range []struct {
			method, path string
			body         map[string]any
		}{
			{"PATCH", "/api/project", map[string]any{"description": "should-fail-" + scope}},
			{"POST", "/api/blackbox", map[string]any{"note": "should-fail-" + scope}},
		} {
			r := gpuCall(t, app, tc.method, tc.path, tc.body, tokHdr)
			assertMatrix(t, "owner_cookie+pat_"+scope, tc.method+" "+tc.path, r, deny(403, "AGENT_TOKEN_SCOPE"))
		}
	}
}

func TestPermissionMatrixDemoViewerHardCeiling(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	hash, err := auth.HashPassword(desktopPassword, 1000)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := auth.NewManager("owner", hash, auth.SessionTTLDefault)
	if err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		NoDemo:       false,
		SessionsRoot: filepath.Join(root, "sessions"),
	}, mgr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.Bind("127.0.0.1", 8765)

	createTestUser(t, app, "demoviewer", "viewer")
	createTestUser(t, app, "demomember", "member")

	// 1. Org viewer on ark-demo MUST have project_permission="read", all caps false, and 403 on writes.
	vHdr := hdrWithProject(sessionCookie(app, "demoviewer"), demoID)
	if r := gpuCall(t, app, "POST", "/api/projects/open", map[string]any{"id": demoID}, vHdr); r.code != 200 {
		t.Fatalf("viewer open Demo: %d %s", r.code, r.raw)
	}
	for _, ep := range []string{"/api/auth/session", "/api/bootstrap"} {
		r := gpuCall(t, app, "GET", ep, nil, vHdr)
		if r.code != 200 {
			t.Fatalf("viewer %s on Demo: %d %s", ep, r.code, r.raw)
		}
		if ep == "/api/bootstrap" {
			sess, _ := r.body["session"].(map[string]any)
			if sess == nil || sess["project_permission"] != "read" {
				t.Fatalf("viewer /api/bootstrap on Demo session.project_permission = %v, want read", sess)
			}
		}
		caps, _ := r.body["project_capabilities"].(map[string]any)
		for _, k := range org.KnownCapabilities {
			if caps[k] != false {
				t.Fatalf("viewer %s on Demo cap %s = %v, want false", ep, k, caps[k])
			}
		}
	}
	if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "note", "title": "blocked"}, vHdr); r.code != 403 {
		t.Fatalf("viewer POST /api/units on Demo: want 403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/workspace/create", map[string]any{"path": "x.txt", "kind": "file"}, vHdr); r.code != 403 {
		t.Fatalf("viewer POST /api/workspace/create on Demo: want 403, got %d %s", r.code, r.raw)
	}

	// 2. Org member on ark-demo has write permission and default write caps (no manage_project/use_gpu).
	mHdr := hdrWithProject(sessionCookie(app, "demomember"), demoID)
	if r := gpuCall(t, app, "POST", "/api/projects/open", map[string]any{"id": demoID}, mHdr); r.code != 200 {
		t.Fatalf("member open Demo: %d %s", r.code, r.raw)
	}
	bMem := gpuCall(t, app, "GET", "/api/bootstrap", nil, mHdr)
	if bMem.code != 200 {
		t.Fatalf("member /api/bootstrap on Demo: %d %s", bMem.code, bMem.raw)
	}
	if mSess, _ := bMem.body["session"].(map[string]any); mSess == nil || mSess["project_permission"] != "write" {
		t.Fatalf("member /api/bootstrap on Demo session.project_permission = %v, want write", mSess)
	}
	mCaps, _ := bMem.body["project_capabilities"].(map[string]any)
	if mCaps["edit_graph"] != true || mCaps["use_gpu"] != false || mCaps["manage_project"] != false {
		t.Fatalf("member Demo caps = %v", mCaps)
	}
	if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "note", "title": "ok"}, mHdr); r.code != 200 {
		t.Fatalf("member POST /api/units on Demo: want 200, got %d %s", r.code, r.raw)
	}
}

func TestPermissionMatrixRevocationLifecycle(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	app.Bind("0.0.0.0", 8765)
	ownerHdr := sessionCookie(app, "owner")

	cases := []struct {
		name   string
		user   string
		revoke func(t *testing.T, uid string)
	}{
		{
			name: "disable_user",
			user: "rev_dis",
			revoke: func(t *testing.T, uid string) {
				r := gpuCall(t, app, "PATCH", "/api/org/users/"+uid, map[string]any{"disabled": true}, ownerHdr)
				if r.code != 200 {
					t.Fatalf("disable user: %d %s", r.code, r.raw)
				}
			},
		},
		{
			name: "reset_password",
			user: "rev_rst",
			revoke: func(t *testing.T, uid string) {
				r := gpuCall(t, app, "POST", "/api/org/users/"+uid+"/password", map[string]any{"new_password": "NewPassword!99"}, ownerHdr)
				if r.code != 200 {
					t.Fatalf("reset password: %d %s", r.code, r.raw)
				}
				if got, _ := r.body["devices_revoked"].(float64); got < 1 {
					t.Fatalf("reset password devices_revoked = %v, want >= 1 (%s)", r.body["devices_revoked"], r.raw)
				}
			},
		},
		{
			name: "delete_user",
			user: "rev_del",
			revoke: func(t *testing.T, uid string) {
				r := gpuCall(t, app, "DELETE", "/api/org/users/"+uid, nil, ownerHdr)
				if r.code != 200 {
					t.Fatalf("delete user: %d %s", r.code, r.raw)
				}
			},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			uid := createTestUser(t, app, tc.user, "member")
			grantUserCaps(t, app, projectID, tc.user, "write", nil)
			webHdr := hdrWithProject(sessionCookie(app, tc.user), projectID)
			mobTok, _ := pairPhone(t, app, tc.user, projectID, "full")
			mobHdr := mobileHeader(mobTok)

			if r := gpuCall(t, app, "GET", "/api/bootstrap", nil, webHdr); r.code != 200 {
				t.Fatalf("pre-revoke web: %d %s", r.code, r.raw)
			}
			if r := gpuCall(t, app, "GET", "/api/bootstrap", nil, mobHdr); r.code != 200 {
				t.Fatalf("pre-revoke mobile: %d %s", r.code, r.raw)
			}

			tc.revoke(t, uid)

			if r := gpuCall(t, app, "GET", "/api/bootstrap", nil, webHdr); r.code != 401 {
				t.Fatalf("post-revoke web: want 401, got %d %s", r.code, r.raw)
			}
			if r := gpuCall(t, app, "GET", "/api/bootstrap", nil, mobHdr); r.code != 401 {
				t.Fatalf("post-revoke mobile: want 401, got %d %s", r.code, r.raw)
			}
		})
	}
}

func TestPermissionMatrixTaskReadTokenAndInviteUpgrade(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// 1. Task read token (X-ARK-Read-Token): only /api/task-agent/* reads allowed; writes & main /api/* blocked.
	sess := startEcho(t, app, ownerHdr, map[string]any{"access_mode": "full_access"})
	readTok, _ := sess["read_token"].(string)
	if readTok == "" {
		t.Fatalf("expected non-empty read_token from session: %v", sess)
	}
	readHdr := map[string]string{"X-ARK-Read-Token": readTok, "X-ARK-Project": projectID}
	if r := gpuCall(t, app, "GET", "/api/task-agent/v1/session", nil, readHdr); r.code != 200 {
		t.Fatalf("task read token GET /api/task-agent/v1/session: want 200, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/task-agent/v1/gpu/jobs", map[string]any{"command": "true"}, readHdr); r.code != 403 || r.errCode() != "GPU_WRITE_TOKEN_REQUIRED" {
		t.Fatalf("task read token POST /api/task-agent/v1/gpu/jobs: want 403 GPU_WRITE_TOKEN_REQUIRED, got %d %s", r.code, r.raw)
	}
	for _, ep := range []string{"/api/bootstrap", "/api/units", "/api/org/projects/" + projectID + "/grants"} {
		if r := gpuCall(t, app, "GET", ep, nil, readHdr); r.code != 401 && r.code != 403 {
			t.Fatalf("task read token GET %s: want 401/403, got %d %s", ep, r.code, r.raw)
		}
	}

	// 2. Invite capability upgrade & allowlist merge (T-0571).
	createTestUser(t, app, "inv_mem", "member")
	grantUserCaps(t, app, projectID, "inv_mem", "write", nil) // default: use_gpu=false
	memHdr := hdrWithProject(sessionCookie(app, "inv_mem"), projectID)

	// Helper to create an invite with specific capabilities and accept it as inv_mem.
	createAndAccept := func(perm string, caps map[string]any) gpuReply {
		t.Helper()
		invBody := map[string]any{"permission": perm}
		if caps != nil {
			invBody["capabilities"] = caps
		}
		cr := gpuCall(t, app, "POST", "/api/org/projects/"+projectID+"/invites", invBody, ownerHdr)
		if cr.code != 200 {
			t.Fatalf("create invite: %d %s", cr.code, cr.raw)
		}
		tok, _ := cr.body["token"].(string)
		if tok == "" {
			if u, _ := cr.body["url"].(string); u != "" {
				if i := strings.LastIndex(u, "/"); i >= 0 {
					tok = u[i+1:]
				}
			}
		}
		if tok == "" {
			t.Fatalf("invite response missing token: %s", cr.raw)
		}
		acc := gpuCall(t, app, "POST", "/api/auth/invite/accept", map[string]any{"token": tok}, memHdr)
		if acc.code != 200 {
			t.Fatalf("accept invite: %d %s", acc.code, acc.raw)
		}
		return acc
	}

	// Step A: Upgrade write(use_gpu=false) -> write(use_gpu=true, allowed=["shared-a"]).
	acc1 := createAndAccept("write", map[string]any{"use_gpu": true, "allowed_gpu_servers": []string{"shared-a"}})
	if acc1.body["already_member"] == true {
		t.Fatalf("capability-upgrading invite must not short-circuit as already_member: %s", acc1.raw)
	}
	caps1, err := app.Org.ProjectCapabilities(context.Background(), "inv_mem", projectID)
	if err != nil || !caps1.UseGPU || len(caps1.AllowedGPUServers) != 1 || caps1.AllowedGPUServers[0] != "shared-a" {
		t.Fatalf("after invite 1 caps = %+v (err=%v)", caps1, err)
	}

	// Step B: Merge second GPU server allowlist ["shared-b"] -> union ["shared-a", "shared-b"].
	acc2 := createAndAccept("write", map[string]any{"use_gpu": true, "allowed_gpu_servers": []string{"shared-b"}})
	if acc2.body["already_member"] == true {
		t.Fatalf("allowlist-expanding invite must not short-circuit as already_member: %s", acc2.raw)
	}
	caps2, err := app.Org.ProjectCapabilities(context.Background(), "inv_mem", projectID)
	if err != nil || !caps2.UseGPU || len(caps2.AllowedGPUServers) != 2 ||
		caps2.AllowedGPUServers[0] != "shared-a" || caps2.AllowedGPUServers[1] != "shared-b" {
		t.Fatalf("after invite 2 caps = %+v (err=%v)", caps2, err)
	}

	// Step C: Lower/redundant invite (plain read) returns already_member=true and preserves existing caps.
	acc3 := createAndAccept("read", nil)
	if acc3.body["already_member"] != true {
		t.Fatalf("redundant invite should report already_member=true: %s", acc3.raw)
	}
	caps3, err := app.Org.ProjectCapabilities(context.Background(), "inv_mem", projectID)
	if err != nil || !caps3.UseGPU || !caps3.EditGraph || len(caps3.AllowedGPUServers) != 2 {
		t.Fatalf("redundant invite must not downgrade caps: %+v (err=%v)", caps3, err)
	}
}
