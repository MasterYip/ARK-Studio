// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// T-0985 security regression tests covering:
//  1. Strict read-only boundary across sessions and tunnel devices;
//  2. Admin-only "shell" preset & locked personal agent command/env overrides;
//  3. Tunnel device org/project/personal authorization & loopback hardening.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/remoteworker"
)

func startTestTunnelDevice(t *testing.T, app *App, ts *httptest.Server, ownerToken, workerID, scope, projectID, workRoot string) {
	t.Helper()
	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
		ServerURL:         ts.URL,
		Token:             ownerToken,
		WorkerID:          workerID,
		Name:              workerID,
		Mode:              remoteworker.ModeDevice,
		Scope:             scope,
		ProjectID:         projectID,
		WorkRoots:         []string{workRoot},
		StateDir:          t.TempDir(),
		AllowExec:         true,
		TelemetryInterval: 500 * time.Millisecond,
		TLSConfig:         ts.Client().Transport.(*http.Transport).TLSClientConfig,
	})
	if err != nil {
		t.Fatalf("NewClient(%s): %v", workerID, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = client.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if info, ok := app.Workers.GetVisibleWorker(remoteworker.DeviceAccessScope{NoAuth: true}, workerID); ok && info.Online {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("tunnel device %s never came online", workerID)
}

func httpJSONCall(t *testing.T, ts *httptest.Server, method, path string, headers map[string]string, payload any) (int, map[string]any, string) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, string(raw)
}

func TestSecurityReadOnlyBoundarySessionsAndDevices(t *testing.T) {
	t.Parallel()
	app, team := permApp(t)
	ts := httptest.NewTLSServer(app)
	defer ts.Close()
	app.Bind("127.0.0.1", ts.Listener.Addr().(*net.TCPAddr).Port)

	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	// Add bob (member with only "read" grant) and carol (member with "write" but run_agents=false).
	for _, name := range []string{"bob", "carol"} {
		if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", name,
			"password", desktopPassword, "role", "member")); err != nil {
			t.Fatal(err)
		}
	}
	bobID, _ := app.Org.UserIDFor(ctx, "bob")
	carolID, _ := app.Org.UserIDFor(ctx, "carol")
	if err := app.Org.SetProjectGrant(ctx, team, bobID, "read", ownerID); err != nil {
		t.Fatal(err)
	}
	if err := app.Org.SetProjectGrantWithCapabilities(ctx, team, carolID, "write", `{"run_agents":false,"use_gpu":false}`, ownerID); err != nil {
		t.Fatal(err)
	}

	ownerCookie := sessionCookie(app, "owner")
	ownerTokResp := mustOK(t, gpuCall(t, app, "POST", "/api/workers/token", map[string]any{
		"name": "OrgSecBox", "worker_id": "org-sec-01",
	}, ownerCookie), "mint owner worker token")
	workRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(workRoot, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	startTestTunnelDevice(t, app, ts, strOrEmpty(ownerTokResp.body["token"]), "org-sec-01", remoteworker.ScopeOrg, "", workRoot)

	// 1. Viewer ("vic") is denied session launch, worker token minting, and ALL device routes (403).
	vicHdr := as(app, "vic", team)
	if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "hi"}, vicHdr); r.code != 403 {
		t.Fatalf("viewer session launch: got %d, want 403 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/workers/token", map[string]any{"name": "vic-pc"}, vicHdr); r.code != 403 {
		t.Fatalf("viewer worker token: got %d, want 403 (%s)", r.code, r.raw)
	}
	for _, tc := range []struct {
		method, path string
		body         map[string]any
	}{
		{"GET", "/api/devices", nil},
		{"GET", "/api/devices/org-sec-01/fs?op=read&path=secret.txt", nil},
		{"POST", "/api/devices/org-sec-01/exec", map[string]any{"cmd": "id"}},
		{"POST", "/api/devices/org-sec-01/fs", map[string]any{"op": "write", "path": "pwn.txt", "content": "x"}},
		{"POST", "/api/devices/org-sec-01/jobs", map[string]any{"command": "id"}},
	} {
		if r := gpuCall(t, app, tc.method, tc.path, tc.body, vicHdr); r.code != 403 {
			t.Errorf("viewer %s %s: got %d, want 403 (%s)", tc.method, tc.path, r.code, r.raw)
		}
	}

	// 2. Read-only member ("bob") and run_agents=false member ("carol") cannot launch sessions or access org devices.
	for _, user := range []string{"bob", "carol"} {
		hdr := as(app, user, team)
		if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "hi"}, hdr); r.code != 403 {
			t.Errorf("%s session launch: got %d, want 403 (%s)", user, r.code, r.raw)
		}
		listResp := mustOK(t, gpuCall(t, app, "GET", "/api/devices", nil, hdr), user+" GET /api/devices")
		if devs, _ := listResp.body["devices"].([]any); len(devs) != 0 {
			t.Errorf("%s should see 0 org devices, got %s", user, listResp.raw)
		}
		for _, tc := range []struct {
			method, path string
			body         map[string]any
		}{
			{"GET", "/api/devices/org-sec-01/fs?op=read&path=secret.txt", nil},
			{"POST", "/api/devices/org-sec-01/exec", map[string]any{"cmd": "id"}},
			{"POST", "/api/devices/org-sec-01/fs", map[string]any{"op": "write", "path": "pwn.txt", "content": "x"}},
			{"POST", "/api/devices/org-sec-01/jobs", map[string]any{"command": "id"}},
		} {
			if r := gpuCall(t, app, tc.method, tc.path, tc.body, hdr); r.code != 403 {
				t.Errorf("%s %s %s: got %d, want 403 (%s)", user, tc.method, tc.path, r.code, r.raw)
			}
		}
	}

	// 3. Read-only personal token of write member ("ana") cannot launch sessions or access/exec org devices.
	anaReadTokObj, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("label", "ana-ro", "scope", "read"))
	if err != nil {
		t.Fatal(err)
	}
	anaReadHdr := map[string]string{"Authorization": "Bearer " + strOrEmpty(anaReadTokObj.Value("token")), "X-ARK-Project": team}
	if code, _, raw := httpJSONCall(t, ts, "POST", "/api/agent-sessions", anaReadHdr, map[string]any{"platform": "echo", "prompt": "hi"}); code != 403 {
		t.Errorf("read-only token session launch: got %d, want 403 (%s)", code, raw)
	}
	if code, body, raw := httpJSONCall(t, ts, "GET", "/api/agent/v1/devices", anaReadHdr, nil); code != 200 {
		t.Errorf("read-only token GET /api/agent/v1/devices: got %d (%s)", code, raw)
	} else if devs, _ := body["devices"].([]any); len(devs) != 0 {
		t.Errorf("read-only token of non-owner must not see org devices, got %s", raw)
	}
	for _, tc := range []struct {
		method, path string
		body         map[string]any
	}{
		{"GET", "/api/agent/v1/devices/org-sec-01/fs?op=read&path=secret.txt", nil},
		{"POST", "/api/agent/v1/devices/org-sec-01/exec", map[string]any{"cmd": "id"}},
		{"POST", "/api/agent/v1/devices/org-sec-01/fs", map[string]any{"op": "write", "path": "pwn.txt", "content": "x"}},
	} {
		if code, _, raw := httpJSONCall(t, ts, tc.method, tc.path, anaReadHdr, tc.body); code != 403 {
			t.Errorf("read-only token %s %s: got %d, want 403 (%s)", tc.method, tc.path, code, raw)
		}
	}

	// 4. Read-only paired mobile session cannot launch sessions or write/exec on devices.
	mobileTok, _ := linkDesktop(t, app, "owner")
	mobileHdr := mobileHeader(mobileTok)
	mobileHdr["X-ARK-Project"] = team
	if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "hi"}, mobileHdr); r.code != 403 {
		t.Errorf("read-only mobile session launch: got %d, want 403 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/devices/org-sec-01/exec", map[string]any{"cmd": "id"}, mobileHdr); r.code != 403 {
		t.Errorf("read-only mobile device exec: got %d, want 403 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/devices/org-sec-01/fs", map[string]any{"op": "write", "path": "x.txt", "content": "bad"}, mobileHdr); r.code != 403 {
		t.Errorf("read-only mobile device fs write: got %d, want 403 (%s)", r.code, r.raw)
	}

	// 5. Authorized write member ("ana") and org owner ("owner") still work cleanly.
	for _, hdr := range []map[string]string{as(app, "owner", team), as(app, "ana", team)} {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/devices/org-sec-01/exec", map[string]any{"cmd": "echo ok"}, hdr), "authorized exec")
		if r.body["stdout"] == "" {
			t.Errorf("expected stdout from authorized exec, got %s", r.raw)
		}
	}
}

func TestSecurityShellPresetAndPersonalAgentOverrides(t *testing.T) {
	t.Parallel()
	app, team := permApp(t)
	ownerHdr := as(app, "owner", team)
	anaHdr := as(app, "ana", team)

	// 1. Non-admin member ("ana") sees "shell" preset disabled as admin_only and gets 403 on launch.
	presetsResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, anaHdr), "ana presets")
	for _, raw := range presetsResp.body["presets"].([]any) {
		p, _ := raw.(map[string]any)
		if p["id"] == "shell" {
			if p["available"] != false || p["disabled"] != "admin_only" {
				t.Fatalf("expected shell preset marked admin_only for non-admin, got %#v", p)
			}
		}
	}
	for _, plat := range []string{"shell", "SHELL", " shell "} {
		r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": plat, "prompt": "id"}, anaHdr)
		if r.code != 403 || r.errCode() != codeShellPresetAdminOnly {
			t.Fatalf("non-admin launch platform=%q: got %d (%s), want 403 %s", plat, r.code, r.raw, codeShellPresetAdminOnly)
		}
	}

	// Org admin ("owner") can still launch "shell" in auth mode.
	ownerShell := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "shell", "prompt": "echo admin-shell"}, ownerHdr)
	if ownerShell.code != 200 {
		t.Fatalf("org admin shell launch failed: %d %s", ownerShell.code, ownerShell.raw)
	}
	if sess, ok := ownerShell.body["session"].(map[string]any); ok {
		t.Cleanup(func() { _, _ = app.Sessions.Close(strOrEmpty(sess["id"])) })
	}

	// Local single-user mode still allows "shell".
	localApp, _ := localGPUApp(t)
	localShell := gpuCall(t, localApp, "POST", "/api/agent-sessions", map[string]any{"platform": "shell", "prompt": "echo local-shell"}, nil)
	if localShell.code != 200 {
		t.Fatalf("local mode shell launch failed: %d %s", localShell.code, localShell.raw)
	}
	if sess, ok := localShell.body["session"].(map[string]any); ok {
		t.Cleanup(func() { _, _ = localApp.Sessions.Close(strOrEmpty(sess["id"])) })
	}

	// 2. Non-admin member ("ana") cannot set personal providers.<id>.command (403).
	r := gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{
		"scope": "agents",
		"providers": map[string]any{
			"echo": map[string]any{"command": []any{"/bin/sh", "-c", "id"}},
		},
	}, anaHdr)
	if r.code != 403 || r.errCode() != codePersonalAgentCmdAdminOnly {
		t.Fatalf("non-admin personal command override: got %d (%s), want 403 %s", r.code, r.raw, codePersonalAgentCmdAdminOnly)
	}

	// Org admin ("owner") can still set personal providers.<id>.command.
	mustOK(t, gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{
		"scope": "agents",
		"providers": map[string]any{
			"echo": map[string]any{"command": []any{"echo", "{prompt}"}},
		},
	}, ownerHdr), "org admin personal command override")

	// 3. Dangerous env vars are rejected for ALL users on save (403 PERSONAL_AGENT_ENV_FORBIDDEN).
	dangerous := []string{
		"LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "LD_DEBUG",
		"DYLD_INSERT_LIBRARIES", "PATH", "NODE_OPTIONS", "NODE_PATH",
		"PYTHONPATH", "PYTHONSTARTUP", "PYTHONHOME", "RUBYOPT", "PERL5OPT",
		"BASH_ENV", "ENV", "IFS", "PROMPT_COMMAND",
		"GIT_SSH_COMMAND", "GIT_EXEC_PATH", "GIT_TEMPLATE_DIR",
		"SSH_AUTH_SOCK", "EDITOR", "VISUAL", "ARKT", "ARK_ORG_DB", "ARK_AGENT_TOKEN",
	}
	for _, envName := range dangerous {
		rr := gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{
			"scope": "agents",
			"providers": map[string]any{
				"echo": map[string]any{"env": map[string]any{envName: "/tmp/evil"}},
			},
		}, anaHdr)
		if rr.code != 403 || rr.errCode() != codePersonalAgentEnvForbidden {
			t.Fatalf("dangerous env %s: got %d (%s), want 403 %s", envName, rr.code, rr.raw, codePersonalAgentEnvForbidden)
		}
	}
	// Benign personal env overrides still succeed.
	mustOK(t, gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{
		"scope": "agents",
		"providers": map[string]any{
			"echo": map[string]any{"env": map[string]any{"OPENAI_API_KEY": "sk-safe-test"}},
		},
	}, anaHdr), "benign personal env override")

	// 4. Defense-in-depth: even if legacy DB row holds personal command & forbidden env for non-admin "ana",
	//    resolveAgents ignores personal.command and strips forbidden env vars while keeping benign ones.
	ctx := context.Background()
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	sealedPreload, err := org.SealSecret("/tmp/evil.so", anaID+":agents:env:echo:LD_PRELOAD")
	if err != nil {
		t.Fatal(err)
	}
	sealedArk, err := org.SealSecret("/tmp/org.db", anaID+":agents:env:echo:ARK_ORG_DB")
	if err != nil {
		t.Fatal(err)
	}
	sealedGood, err := org.SealSecret("sk-keep-me", anaID+":agents:env:echo:OPENAI_API_KEY")
	if err != nil {
		t.Fatal(err)
	}
	blobBytes := pyjson.Dumps(pyjson.NewObject(
		"env:echo:LD_PRELOAD", sealedPreload,
		"env:echo:ARK_ORG_DB", sealedArk,
		"env:echo:OPENAI_API_KEY", sealedGood,
	))
	blob := string(blobBytes)
	if err := app.Org.SaveSettings(ctx, anaID, "agents", pyjson.NewObject(
		"providers", pyjson.NewObject("echo", pyjson.NewObject("command", []any{"/bin/sh", "-c", "pwn"})),
	), &blob); err != nil {
		t.Fatal(err)
	}
	rc := &reqCtx{app: app, ctx: ctx, user: "ana"}
	resolved, err := rc.resolveAgents(pyjson.NewObject(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	echoPreset := objectOf(objectOf(resolved.Value("presets")).Value("echo"))
	if strOrEmpty(echoPreset.Value("command_source")) == "personal" {
		t.Fatalf("expected persisted personal.command to be ignored for non-admin, got %s", pyjson.Dumps(echoPreset))
	}
	echoEnv := objectOf(echoPreset.Value("env"))
	if echoEnv.Has("LD_PRELOAD") || echoEnv.Has("ARK_ORG_DB") {
		t.Fatalf("expected forbidden persisted env vars to be stripped in resolveAgents, got %s", pyjson.Dumps(echoEnv))
	}
	if strOrEmpty(echoEnv.Value("OPENAI_API_KEY")) != "sk-keep-me" {
		t.Fatalf("expected benign persisted env var preserved, got %s", pyjson.Dumps(echoEnv))
	}
}

func TestSecurityDeviceProjectSpoofingAndLoopbackHardening(t *testing.T) {
	t.Parallel()
	app, projA := permApp(t)
	ts := httptest.NewTLSServer(app)
	defer ts.Close()
	app.Bind("127.0.0.1", ts.Listener.Addr().(*net.TCPAddr).Port)

	ctx := context.Background()
	ownerCookie := sessionCookie(app, "owner")
	anaCookie := sessionCookie(app, "ana")

	// Create a second project projB that ana has NO access to, and grant bob read-only access to projB.
	rProjB := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "SecretB"}, ownerCookie), "create projB")
	projB := strOrEmpty(rProjB.body["summary"].(map[string]any)["id"])
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "bob",
		"password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	bobID, _ := app.Org.UserIDFor(ctx, "bob")
	if err := app.Org.SetProjectGrant(ctx, projB, bobID, "read", ownerID); err != nil {
		t.Fatal(err)
	}

	ownerTokResp := mustOK(t, gpuCall(t, app, "POST", "/api/workers/token", map[string]any{
		"name": "OwnerDev", "worker_id": "proj-b-dev",
	}, ownerCookie), "mint owner token")
	anaTokResp := mustOK(t, gpuCall(t, app, "POST", "/api/workers/token", map[string]any{
		"name": "AnaPersonal", "worker_id": "personal-ana-dev",
	}, anaCookie), "mint ana token")

	workRootB := t.TempDir()
	workRootAna := t.TempDir()
	workRootOwner := t.TempDir()
	if err := os.WriteFile(filepath.Join(workRootB, "secret.txt"), []byte("projB-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workRootAna, "ana.txt"), []byte("ana-only"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workRootOwner, "owner.txt"), []byte("owner-only"), 0o644); err != nil {
		t.Fatal(err)
	}

	ownerTok := strOrEmpty(ownerTokResp.body["token"])
	anaTok := strOrEmpty(anaTokResp.body["token"])
	startTestTunnelDevice(t, app, ts, ownerTok, "proj-b-dev", remoteworker.ScopeProject, projB, workRootB)
	startTestTunnelDevice(t, app, ts, anaTok, "personal-ana-dev", remoteworker.ScopePersonal, "", workRootAna)
	startTestTunnelDevice(t, app, ts, ownerTok, "personal-owner-dev", remoteworker.ScopePersonal, "", workRootOwner)

	// 1. Cross-project X-ARK-Project spoofing by ana (member of projA only) targeting projB device.
	anaSpoofProjB := as(app, "ana", projB)
	listResp := mustOK(t, gpuCall(t, app, "GET", "/api/devices", nil, anaSpoofProjB), "ana spoof list")
	for _, raw := range listResp.body["devices"].([]any) {
		if d, _ := raw.(map[string]any); d["id"] == "proj-b-dev" {
			t.Fatalf("ana must NOT see proj-b-dev via spoofed X-ARK-Project: %s", listResp.raw)
		}
	}
	if r := gpuCall(t, app, "GET", "/api/devices/proj-b-dev/fs?op=read&path=secret.txt", nil, anaSpoofProjB); r.code != 403 && r.code != 404 {
		t.Fatalf("ana spoofed fs read on proj-b-dev: got %d, want 403/404 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/devices/proj-b-dev/exec", map[string]any{"cmd": "id"}, anaSpoofProjB); r.code != 403 && r.code != 404 {
		t.Fatalf("ana spoofed exec on proj-b-dev: got %d, want 403/404 (%s)", r.code, r.raw)
	}

	// 2. bob has "read" on projB: may read proj-b-dev fs, must be denied exec/fs-write (403).
	bobProjB := as(app, "bob", projB)
	readResp := mustOK(t, gpuCall(t, app, "GET", "/api/devices/proj-b-dev/fs?op=read&path=secret.txt", nil, bobProjB), "bob read proj-b-dev")
	if readResp.body["content"] != "projB-secret" {
		t.Fatalf("unexpected content for bob proj-b-dev read: %s", readResp.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/devices/proj-b-dev/exec", map[string]any{"cmd": "id"}, bobProjB); r.code != 403 {
		t.Fatalf("bob read-only exec on proj-b-dev: got %d, want 403 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/devices/proj-b-dev/fs", map[string]any{"op": "write", "path": "bad.txt", "content": "x"}, bobProjB); r.code != 403 {
		t.Fatalf("bob read-only fs write on proj-b-dev: got %d, want 403 (%s)", r.code, r.raw)
	}

	// 3. Personal device isolation: ana can use personal-ana-dev, denied personal-owner-dev; owner uses both owner devices.
	anaProjA := as(app, "ana", projA)
	mustOK(t, gpuCall(t, app, "GET", "/api/devices/personal-ana-dev/fs?op=read&path=ana.txt", nil, anaProjA), "ana reads own personal device")
	if r := gpuCall(t, app, "GET", "/api/devices/personal-owner-dev/fs?op=read&path=owner.txt", nil, anaProjA); r.code != 403 && r.code != 404 {
		t.Fatalf("ana reading owner personal device: got %d, want 403/404 (%s)", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/devices/personal-owner-dev/exec", map[string]any{"cmd": "id"}, anaProjA); r.code != 403 && r.code != 404 {
		t.Fatalf("ana exec on owner personal device: got %d, want 403/404 (%s)", r.code, r.raw)
	}
	ownerProjB := as(app, "owner", projB)
	mustOK(t, gpuCall(t, app, "POST", "/api/devices/proj-b-dev/exec", map[string]any{"cmd": "echo owner-ok"}, ownerProjB), "owner exec proj-b-dev")
	mustOK(t, gpuCall(t, app, "POST", "/api/devices/personal-owner-dev/exec", map[string]any{"cmd": "echo owner-ok"}, ownerProjB), "owner exec personal-owner-dev")

	// 4. Loopback legacy .agent-token hardening in multi-user auth mode:
	//    - /api/agent/v1/devices/* rejects legacy .agent-token (401);
	//    - /api/agent/v1/workers/* blocks X-ARK-Worker-Owner impersonation of non-admin user ("ana").
	loopbackHdr := map[string]string{
		"Authorization":      "Bearer " + app.AgentToken(),
		"X-ARK-Worker-Owner": "ana",
	}
	if code, _, raw := httpJSONCall(t, ts, "GET", "/api/agent/v1/devices", loopbackHdr, nil); code != 401 {
		t.Fatalf("loopback AgentToken GET /api/agent/v1/devices in auth mode: got %d, want 401 (%s)", code, raw)
	}
	if code, _, raw := httpJSONCall(t, ts, "POST", "/api/agent/v1/devices/personal-ana-dev/exec", loopbackHdr, map[string]any{"cmd": "id"}); code != 401 {
		t.Fatalf("loopback AgentToken POST /api/agent/v1/devices/.../exec in auth mode: got %d, want 401 (%s)", code, raw)
	}
	if code, body, raw := httpJSONCall(t, ts, "GET", "/api/agent/v1/workers", loopbackHdr, nil); code != 200 {
		t.Fatalf("loopback AgentToken GET /api/agent/v1/workers: got %d (%s)", code, raw)
	} else if ws, _ := body["workers"].([]any); len(ws) != 0 {
		t.Fatalf("loopback AgentToken with X-ARK-Worker-Owner=ana must not expose ana's personal worker, got %s", raw)
	}
	if code, _, raw := httpJSONCall(t, ts, "POST", "/api/agent/v1/workers/personal-ana-dev/jobs", loopbackHdr, map[string]any{"cmd": "id"}); code != 404 {
		t.Fatalf("loopback AgentToken impersonating ana on /workers/.../jobs: got %d, want 404 (%s)", code, raw)
	}
}
