// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// T-0495 Part A + Part B end-to-end integration test: verifies that
// org.Store.ProjectCapabilities (use_gpu + allowed_gpu_servers) directly drives
// App.gpuAccessContext, /api/gpu/servers, /api/gpu/jobs, and actor-scoped
// ARK-TASK.md GPU briefs without any mock lookup hooks.

import (
	"os"
	"strings"
	"testing"
)

func TestOrgCapabilitiesDriveGPUAccessAndTaskBrief(t *testing.T) {
	app, projA, _, _ := setupMultiUserGPUApp(t, "enabled: true\nservers: []\n")

	cfgYAML := `enabled: true
servers:
  - name: owner-personal
    host: 10.20.0.1
    scope: owner
    owner: owner
  - name: shared-a
    host: 10.20.0.2
    scope: all
  - name: shared-b
    host: 10.20.0.3
    scope: projects
    projects: [` + projA + `]
`
	if err := os.WriteFile(os.Getenv("ARK_GPU_SERVERS_CONFIG"), []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	bobHdr := hdrWithProject(sessionCookie(app, "bob"), projA)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projA)

	listNames := func(hdr map[string]string) []string {
		t.Helper()
		r := gpuCall(t, app, "GET", "/api/gpu/servers", nil, hdr)
		if r.code != 200 {
			t.Fatalf("GET /api/gpu/servers: %d %s", r.code, r.raw)
		}
		raw, _ := r.body["servers"].([]any)
		var names []string
		for _, item := range raw {
			if m, ok := item.(map[string]any); ok {
				names = append(names, m["name"].(string))
			}
		}
		return names
	}
	hasName := func(list []string, want string) bool {
		for _, s := range list {
			if s == want {
				return true
			}
		}
		return false
	}

	// 1. Owner sees all 3 servers.
	ownerServers := listNames(ownerHdr)
	for _, want := range []string{"owner-personal", "shared-a", "shared-b"} {
		if !hasName(ownerServers, want) {
			t.Fatalf("owner missing %s in %v", want, ownerServers)
		}
	}

	// 2. Default multi-user write member (bob, use_gpu: false) sees 0 servers,
	// gets 403 GPU_FORBIDDEN on submit, and gets no GPU servers in ARK-TASK.md brief.
	if got := listNames(bobHdr); len(got) != 0 {
		t.Fatalf("default write bob should see 0 GPUs (use_gpu=false), got %v", got)
	}
	subDenied := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"server": "shared-a", "command": "echo hi",
	}, bobHdr)
	if subDenied.code != 403 {
		t.Fatalf("bob use_gpu=false submit: want 403, got %d %s", subDenied.code, subDenied.raw)
	}
	if brief := app.sessionGPUServers(projA, "bob"); len(brief) != 0 {
		t.Fatalf("bob use_gpu=false ARK-TASK.md servers: want empty, got %v", brief)
	}

	// 3. Grant bob use_gpu=true restricted to ["shared-a"] via org API.
	grantUserCaps(t, app, projA, "bob", "write", map[string]any{
		"use_gpu":             true,
		"allowed_gpu_servers": []string{"shared-a"},
	})
	bobSubset := listNames(bobHdr)
	if len(bobSubset) != 1 || bobSubset[0] != "shared-a" {
		t.Fatalf("bob allowed=[shared-a] visible servers: want [shared-a], got %v", bobSubset)
	}
	// Submit to shared-b or owner-personal must be denied (403/404 non-enumeration).
	for _, target := range []string{"shared-b", "owner-personal"} {
		r := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
			"server": target, "command": "echo hi",
		}, bobHdr)
		if r.code != 403 && r.code != 404 {
			t.Fatalf("bob allowed=[shared-a] submit to %s: want 403/404, got %d %s", target, r.code, r.raw)
		}
	}
	// ARK-TASK.md brief for bob exposes ONLY shared-a.
	briefSubset := app.sessionGPUServers(projA, "bob")
	if len(briefSubset) != 1 || briefSubset[0].Name != "shared-a" {
		t.Fatalf("bob allowed=[shared-a] ARK-TASK.md servers: want [shared-a], got %+v", briefSubset)
	}

	// 4. Expand bob to use_gpu=true with no server subset restriction: unlocks
	// shared-a and shared-b, while NEVER unlocking owner-personal.
	grantUserCaps(t, app, projA, "bob", "write", map[string]any{
		"use_gpu":             true,
		"allowed_gpu_servers": []string{},
	})
	bobAllShared := listNames(bobHdr)
	if !hasName(bobAllShared, "shared-a") || !hasName(bobAllShared, "shared-b") || hasName(bobAllShared, "owner-personal") {
		t.Fatalf("bob use_gpu=true unrestricted servers: got %v", bobAllShared)
	}
	if r := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"server": "owner-personal", "command": "echo hi",
	}, bobHdr); r.code != 403 && r.code != 404 {
		t.Fatalf("bob must NEVER submit to owner-personal: got %d %s", r.code, r.raw)
	}

	// 5. Org viewer ("vic") hard ceiling: even with an explicit grant naming use_gpu=true,
	// vic stays read-only and sees 0 GPUs.
	grantUserCaps(t, app, projA, "vic", "write", map[string]any{"use_gpu": true})
	vicHdr := hdrWithProject(sessionCookie(app, "vic"), projA)
	if got := listNames(vicHdr); len(got) != 0 {
		t.Fatalf("org viewer vic must see 0 shared GPUs, got %v", got)
	}
	rVic := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"server": "shared-a", "command": "echo hi",
	}, vicHdr)
	if rVic.code != 403 || !strings.Contains(strings.ToUpper(rVic.raw), "FORBIDDEN") {
		t.Fatalf("org viewer vic submit: want 403, got %d %s", rVic.code, rVic.raw)
	}
}
