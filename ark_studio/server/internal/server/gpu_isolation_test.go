// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// T-0495 Part A: multi-user personal/shared GPU hard isolation, Setup bypass
// closure, actor-scoped ARK-TASK.md GPU brief, and GPU job ownership auth.

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/remoteworker"
)

func setupMultiUserGPUApp(t *testing.T, yamlCfg string) (*App, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	if err := os.WriteFile(cfgPath, []byte(yamlCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	t.Setenv("ARK_GPU_PROBE", "")

	app, projA := authDesktopApp(t)
	app.GPU().Replay = true
	t.Cleanup(func() { app.gpu().Close() })

	ownerHdr := sessionCookie(app, "owner")
	rB := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "Project Beta"}, ownerHdr)
	if rB.code != 200 {
		t.Fatalf("create project B: %d %s", rB.code, rB.raw)
	}
	projB := rB.body["summary"].(map[string]any)["id"].(string)

	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	// Upgrade ana to write on both projects; create bob (member, write) and carol (member, write).
	for _, u := range []string{"bob", "carol"} {
		if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject(
			"username", u, "password", desktopPassword, "role", "member")); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"ana", "bob", "carol"} {
		uid, _ := app.Org.UserIDFor(ctx, u)
		for _, pid := range []string{projA, projB} {
			if err := app.Org.SetProjectGrant(ctx, pid, uid, "write", ownerID); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Create team "ml-core" and add carol.
	teamRes, err := app.Org.CreateTeam(ctx, "owner", pyjson.NewObject("name", "ml-core"))
	if err != nil {
		t.Fatal(err)
	}
	teamID := pyjson.Str(teamRes.Value("id"))
	carolID, _ := app.Org.UserIDFor(ctx, "carol")
	if _, err := app.Org.AddTeamMember(ctx, "owner", teamID, pyjson.NewObject("user_id", carolID)); err != nil {
		t.Fatal(err)
	}

	projAPath := app.projectPathByID(ctx, projA, "owner")
	return app, projA, projB, projAPath
}

func TestMultiUserDefaultOwnerIsolationAndSetupBypassClosure(t *testing.T) {
	// Placeholders replaced after projA is created; write config right after setup.
	app, projA, projB, projAPath := setupMultiUserGPUApp(t, "enabled: true\nservers: []\n")

	cfgYAML := `enabled: true
servers:
  - name: host-default-personal
    host: 10.10.0.1
    tags: [rtx4090]
  - name: ana-personal
    host: 10.10.0.2
    scope: owner
    owner: ana
    tags: [a6000]
  - name: team-ml-gpu
    host: 10.10.0.3
    scope: users
    allowed_teams: [ml-core]
    tags: [h100]
  - name: proj-b-only
    host: 10.10.0.4
    scope: projects
    projects: [` + projB + `]
    tags: [a100]
  - name: optin-gpu
    host: 10.10.0.5
    scope: project
    tags: [l40]
  - name: org-shared
    host: 10.10.0.6
    scope: all
    tags: [h200]
queue:
  enabled: true
`
	if err := os.WriteFile(app.GPU().ConfigPath(), []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	// Grant bob and carol CanUseGPU=true (ana keeps default CanUseGPU=false).
	app.SetGPUAccessLookup(func(_ context.Context, actor string) (GPUAccessPolicy, bool, error) {
		switch actor {
		case "bob", "carol":
			return GPUAccessPolicy{CanUseGPU: true}, true, nil
		default:
			return GPUAccessPolicy{CanUseGPU: false}, true, nil
		}
	})

	ownerA := withProject(sessionCookie(app, "owner"), projA)
	anaA := withProject(sessionCookie(app, "ana"), projA)
	bobA := withProject(sessionCookie(app, "bob"), projA)
	carolA := withProject(sessionCookie(app, "carol"), projA)

	// 1. Owner sees host-default-personal (default "owner"), ana-personal, team-ml-gpu, org-shared
	// (NOT proj-b-only in projA, NOT unregistered optin-gpu).
	rOwner := gpuCall(t, app, "GET", "/api/gpu/servers", nil, ownerA)
	if rOwner.code != 200 || serverNames(rOwner.body["servers"]) != "host-default-personal,ana-personal,team-ml-gpu,org-shared" {
		t.Fatalf("owner projA servers = %d %q (%s)", rOwner.code, serverNames(rOwner.body["servers"]), rOwner.raw)
	}

	// 2. Regular member bob (CanUseGPU=true) sees ONLY org-shared; default-owner host GPU is hidden!
	rBob := gpuCall(t, app, "GET", "/api/gpu/servers", nil, bobA)
	if rBob.code != 200 || serverNames(rBob.body["servers"]) != "org-shared" {
		t.Fatalf("bob projA servers = %d %q (%s)", rBob.code, serverNames(rBob.body["servers"]), rBob.raw)
	}
	// Verify non-admin server payload carries safe visibility badge without leaking owner/host/user.
	bobSrvs := rBob.body["servers"].([]any)
	if bobSrvs[0].(map[string]any)["visibility"] != "all" {
		t.Fatalf("expected visibility=all badge for bob: %s", rBob.raw)
	}
	for _, secret := range []string{"10.10.0.", "host-default-personal", "ana-personal", "proj-b-only"} {
		if strings.Contains(rBob.raw, secret) {
			t.Fatalf("bob /api/gpu/servers leaked %q: %s", secret, rBob.raw)
		}
	}

	// 3. Carol (in team ml-core, CanUseGPU=true) sees team-ml-gpu + org-shared.
	rCarol := gpuCall(t, app, "GET", "/api/gpu/servers", nil, carolA)
	if rCarol.code != 200 || serverNames(rCarol.body["servers"]) != "team-ml-gpu,org-shared" {
		t.Fatalf("carol projA servers = %d %q", rCarol.code, serverNames(rCarol.body["servers"]))
	}

	// 4. Ana (CanUseGPU=false, owner of ana-personal) sees ONLY ana-personal (not org-shared, not host-default).
	rAna := gpuCall(t, app, "GET", "/api/gpu/servers", nil, anaA)
	if rAna.code != 200 || serverNames(rAna.body["servers"]) != "ana-personal" {
		t.Fatalf("ana projA servers = %d %q", rAna.code, serverNames(rAna.body["servers"]))
	}

	// 5. SETUP BYPASS ATTACK: bob writes restricted server names into BOTH bob's user-layer AND unconfirmed project.json!
	attackResources := []any{
		map[string]any{"id": "c1", "kind": "compute", "name": "host-default-personal", "details": map[string]any{"kind": "ssh", "gpu_server": "host-default-personal"}},
		map[string]any{"id": "c2", "kind": "compute", "name": "ana-personal", "details": map[string]any{"kind": "ssh", "gpu_server": "ana-personal"}},
		map[string]any{"id": "c3", "kind": "compute", "name": "team-ml-gpu", "details": map[string]any{"kind": "ssh", "gpu_server": "team-ml-gpu"}},
		map[string]any{"id": "c4", "kind": "compute", "name": "proj-b-only", "details": map[string]any{"kind": "ssh", "gpu_server": "proj-b-only"}},
		map[string]any{"id": "c5", "kind": "compute", "name": "optin-gpu", "details": map[string]any{"kind": "ssh", "gpu_server": "optin-gpu"}},
	}
	for _, layer := range []string{"user", "project"} {
		d := gpuCall(t, app, "POST", "/api/skills/setup/draft", map[string]any{
			"layer": layer, "resources": attackResources,
		}, bobA)
		if d.code != 200 {
			t.Fatalf("bob setup draft (%s): %d %s", layer, d.code, d.raw)
		}
	}
	// After self-registration attempt, bob STILL sees ONLY org-shared (NONE of the 5 restricted servers!).
	rBobAfter := gpuCall(t, app, "GET", "/api/gpu/servers", nil, bobA)
	if rBobAfter.code != 200 || serverNames(rBobAfter.body["servers"]) != "org-shared" {
		t.Fatalf("SETUP BYPASS! bob saw %q after user+draft project registration", serverNames(rBobAfter.body["servers"]))
	}
	// Bob also cannot submit a job targeting any restricted server.
	for _, target := range []string{"host-default-personal", "ana-personal", "team-ml-gpu", "proj-b-only", "optin-gpu"} {
		sub := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{"server": target, "command": "echo bypass"}, bobA)
		if sub.code != 404 || sub.errCode() != "GPU_SERVER_NOT_REGISTERED" {
			t.Fatalf("bob submit to %s should be blocked, got %d %s", target, sub.code, sub.raw)
		}
	}

	// 6. Setup discovery (/api/skills/setup/discover) MUST NOT enumerate hidden owner/other-project/unconfirmed GPUs to bob!
	disc := gpuCall(t, app, "POST", "/api/skills/setup/discover", map[string]any{}, bobA)
	if disc.code != 200 {
		t.Fatalf("bob discover: %d %s", disc.code, disc.raw)
	}
	for _, hidden := range []string{"host-default-personal", "ana-personal", "team-ml-gpu", "proj-b-only", "optin-gpu"} {
		if strings.Contains(disc.raw, hidden) {
			t.Fatalf("bob /api/skills/setup/discover leaked hidden server %q: %s", hidden, disc.raw)
		}
	}
	if !strings.Contains(disc.raw, "org-shared") {
		t.Fatalf("bob discover missing visible server org-shared: %s", disc.raw)
	}

	// 7. Once admin confirms setup/project.json, optin-gpu (scope: project) becomes visible to bob,
	// while owner/users/projects-other servers STILL remain blocked!
	confirmed, _ := json.Marshal(map[string]any{
		"state": "confirmed",
		"profile": map[string]any{
			"compute": []any{
				map[string]any{"id": "c1", "kind": "ssh", "gpu_server": "host-default-personal"},
				map[string]any{"id": "c4", "kind": "ssh", "gpu_server": "proj-b-only"},
				map[string]any{"id": "c5", "kind": "ssh", "gpu_server": "optin-gpu"},
			},
		},
	})
	if err := os.WriteFile(filepath.Join(projAPath, "setup", "project.json"), confirmed, 0o644); err != nil {
		t.Fatal(err)
	}
	rBobConfirmed := gpuCall(t, app, "GET", "/api/gpu/servers", nil, bobA)
	if rBobConfirmed.code != 200 || serverNames(rBobConfirmed.body["servers"]) != "optin-gpu,org-shared" {
		t.Fatalf("after admin confirm, bob servers = %q, want optin-gpu,org-shared", serverNames(rBobConfirmed.body["servers"]))
	}
}

func TestActorScopedSessionGPUBriefAndPersonalWorkers(t *testing.T) {
	app, projA, _, _ := setupMultiUserGPUApp(t, `enabled: true
servers:
  - name: owner-box
    host: 10.20.0.1
  - name: ana-box
    host: 10.20.0.2
    scope: owner
    owner: ana
  - name: shared-box
    host: 10.20.0.3
    scope: all
`)
	// Connect a real personal compute worker owned by bob over TLS WebSocket.
	ts := httptest.NewTLSServer(app)
	defer ts.Close()
	app.Bind("127.0.0.1", ts.Listener.Addr().(*net.TCPAddr).Port)
	bobTok, _, err := app.Org.CreateSessionToken(context.Background(), "bob", "s_worker_test", "write", time.Hour)
	if err != nil {
		t.Fatalf("CreateSessionToken: %v", err)
	}
	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
		ServerURL:         ts.URL,
		Token:             bobTok,
		Mode:              remoteworker.ModeCompute,
		Scope:             remoteworker.ScopePersonal,
		WorkerID:          "bob-4090-worker",
		Name:              "bob-4090-worker",
		WorkRoots:         []string{t.TempDir()},
		StateDir:          t.TempDir(),
		AllowExec:         true,
		TelemetryInterval: 500 * time.Millisecond,
		TLSConfig:         &tls.Config{InsecureSkipVerify: true},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	wCtx, wCancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- client.Run(wCtx) }()
	defer func() {
		wCancel()
		<-runDone
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(app.Workers.ListComputeWorkers()) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(app.Workers.ListComputeWorkers()) == 0 {
		t.Fatal("bob's personal compute worker did not register in time")
	}

	briefNames := func(actor string) string {
		list := app.sessionGPUServers(projA, actor)
		out := make([]string, 0, len(list))
		for _, s := range list {
			out = append(out, s.Name)
		}
		return strings.Join(out, ",")
	}

	if got := briefNames("owner"); !strings.Contains(got, "owner-box") || !strings.Contains(got, "shared-box") || strings.Contains(got, "bob-4090-worker") {
		t.Fatalf("owner ARK-TASK brief = %q", got)
	}
	if got := briefNames("ana"); got != "ana-box" {
		t.Fatalf("ana ARK-TASK brief = %q, want ana-box", got)
	}
	if got := briefNames("carol"); got != "" {
		t.Fatalf("carol (no GPU access) ARK-TASK brief = %q, want empty", got)
	}
	if got := briefNames("bob"); !strings.Contains(got, "bob-4090-worker") || strings.Contains(got, "owner-box") || strings.Contains(got, "shared-box") {
		t.Fatalf("bob ARK-TASK brief = %q, want only bob's personal worker", got)
	}
}

func TestMultiUserGPUJobOwnershipCancelLogsAndSubmitForbidden(t *testing.T) {
	app, projA, _, _ := setupMultiUserGPUApp(t, `enabled: true
servers:
  - name: shared-box
    host: 10.30.0.1
    scope: all
queue:
  enabled: true
`)
	// ana and bob have CanUseGPU=true; carol has CanUseGPU=false.
	app.SetGPUAccessLookup(func(_ context.Context, actor string) (GPUAccessPolicy, bool, error) {
		return GPUAccessPolicy{CanUseGPU: actor == "ana" || actor == "bob"}, true, nil
	})

	ownerA := withProject(sessionCookie(app, "owner"), projA)
	anaA := withProject(sessionCookie(app, "ana"), projA)
	bobA := withProject(sessionCookie(app, "bob"), projA)
	carolA := withProject(sessionCookie(app, "carol"), projA)

	// 1. Carol (CanUseGPU=false) is rejected with 403 GPU_FORBIDDEN on POST /api/gpu/jobs & /workflows.
	rSubCarol := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{"command": "echo hi"}, carolA)
	if rSubCarol.code != 403 || rSubCarol.errCode() != "GPU_FORBIDDEN" {
		t.Fatalf("carol submit: %d %s, want 403 GPU_FORBIDDEN", rSubCarol.code, rSubCarol.raw)
	}
	rWfCarol := gpuCall(t, app, "POST", "/api/gpu/workflows", map[string]any{
		"steps": []any{map[string]any{"step_id": "s1", "command": "echo hi"}},
	}, carolA)
	if rWfCarol.code != 403 || rWfCarol.errCode() != "GPU_FORBIDDEN" {
		t.Fatalf("carol workflow submit: %d %s, want 403 GPU_FORBIDDEN", rWfCarol.code, rWfCarol.raw)
	}

	// 2. Ana submits a GPU job with private command and env.
	rSubAna := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"server":  "shared-box",
		"command": "python secret_model.py --token=abc",
		"env":     map[string]any{"MY_SECRET": "hidden"},
	}, anaA)
	if rSubAna.code != 200 {
		t.Fatalf("ana submit: %d %s", rSubAna.code, rSubAna.raw)
	}
	jobID := rSubAna.body["job"].(map[string]any)["id"].(string)

	// 3. Regular write member bob CANNOT cancel ana's job or read ana's logs (403 FORBIDDEN).
	rCancelBob := gpuCall(t, app, "POST", "/api/gpu/jobs/"+jobID+"/cancel", map[string]any{}, bobA)
	if rCancelBob.code != 403 || rCancelBob.errCode() != "FORBIDDEN" {
		t.Fatalf("bob cancel ana's job: %d %s, want 403 FORBIDDEN", rCancelBob.code, rCancelBob.raw)
	}
	rLogsBob := gpuCall(t, app, "GET", "/api/gpu/jobs/"+jobID+"/logs", nil, bobA)
	if rLogsBob.code != 403 || rLogsBob.errCode() != "FORBIDDEN" {
		t.Fatalf("bob logs of ana's job: %d %s, want 403 FORBIDDEN", rLogsBob.code, rLogsBob.raw)
	}

	// 4. Bob CAN list project queue jobs, but ana's command/env/log are redacted.
	rListBob := gpuCall(t, app, "GET", "/api/gpu/jobs", nil, bobA)
	if rListBob.code != 200 {
		t.Fatalf("bob list jobs: %d %s", rListBob.code, rListBob.raw)
	}
	if strings.Contains(rListBob.raw, "secret_model.py") || strings.Contains(rListBob.raw, "MY_SECRET") {
		t.Fatalf("bob queue list leaked ana's private command/env: %s", rListBob.raw)
	}

	// 5. Ana (owner) CAN read her own logs and unredacted job metadata.
	rLogsAna := gpuCall(t, app, "GET", "/api/gpu/jobs/"+jobID+"/logs", nil, anaA)
	if rLogsAna.code != 200 {
		t.Fatalf("ana own logs: %d %s", rLogsAna.code, rLogsAna.raw)
	}
	rJobAna := gpuCall(t, app, "GET", "/api/gpu/jobs/"+jobID, nil, anaA)
	if rJobAna.code != 200 || !strings.Contains(rJobAna.raw, "secret_model.py") {
		t.Fatalf("ana own job get: %d %s", rJobAna.code, rJobAna.raw)
	}

	// 6. Org owner/admin CAN read logs and cancel ana's job.
	rLogsOwner := gpuCall(t, app, "GET", "/api/gpu/jobs/"+jobID+"/logs", nil, ownerA)
	if rLogsOwner.code != 200 {
		t.Fatalf("owner logs: %d %s", rLogsOwner.code, rLogsOwner.raw)
	}
	rCancelOwner := gpuCall(t, app, "POST", "/api/gpu/jobs/"+jobID+"/cancel", map[string]any{}, ownerA)
	if rCancelOwner.code != 200 {
		t.Fatalf("owner cancel: %d %s", rCancelOwner.code, rCancelOwner.raw)
	}

	// 7. Job owner (ana) CAN cancel her own job.
	rSubAna2 := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"server": "shared-box", "command": "echo mine",
	}, anaA)
	if rSubAna2.code != 200 {
		t.Fatalf("ana submit 2: %d %s", rSubAna2.code, rSubAna2.raw)
	}
	jobID2 := rSubAna2.body["job"].(map[string]any)["id"].(string)
	rCancelAna := gpuCall(t, app, "POST", "/api/gpu/jobs/"+jobID2+"/cancel", map[string]any{}, anaA)
	if rCancelAna.code != 200 {
		t.Fatalf("ana cancel own job: %d %s", rCancelAna.code, rCancelAna.raw)
	}
}
