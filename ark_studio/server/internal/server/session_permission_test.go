// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// D-0043 / D-0044 (2026-11-28): starting or feeding an agent session needs
// write access and, on a server with sign-in, the member's own Linux
// account; session tokens end with the session; a read token never
// submits GPU jobs (session_isolation.go, sessions/readtoken.go).

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/sqlitedb"
)

// permApp: owner (org owner), ana (write), vic (read) on project "Team".
func permApp(t *testing.T) (*App, string) {
	t.Helper()
	app, team := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	return app, team
}

func as(app *App, user, team string) map[string]string {
	h := sessionCookie(app, user)
	h["X-ARK-Project"] = team
	return h
}

func startEcho(t *testing.T, app *App, headers map[string]string, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"platform": "echo", "title": "t", "prompt": "hello"}
	for k, v := range extra {
		body[k] = v
	}
	r := gpuCall(t, app, "POST", "/api/agent-sessions", body, headers)
	if r.code != 200 {
		t.Fatalf("start: %d %s", r.code, r.raw)
	}
	s := r.body["session"].(map[string]any)
	t.Cleanup(func() { _, _ = app.Sessions.Close(s["id"].(string)) })
	return s
}

func waitEnded(t *testing.T, app *App, id string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		s, _ := app.Sessions.Get(id)
		if s == nil || !app.Sessions.IsActive(s) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s still runs", id)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func setIsolation(t *testing.T, app *App, body map[string]any) map[string]any {
	t.Helper()
	r := gpuCall(t, app, "POST", sessionIsolationPath, body, sessionCookie(app, "owner"))
	if r.code != 200 {
		t.Fatalf("isolation %v: %d %s", body, r.code, r.raw)
	}
	return r.body["isolation"].(map[string]any)
}

func TestSessionViewerCannotLaunchOrFeed(t *testing.T) {
	app, team := permApp(t)
	setIsolation(t, app, map[string]any{"enforced": false}) // write access alone is tested here
	ctx := context.Background()
	owner, reader := as(app, "owner", team), as(app, "ana", team)

	// ana's own session from when ana could write; then ana is downgraded to read.
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	own := startEcho(t, app, reader, nil)["id"].(string)
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "read", ownerID); err != nil {
		t.Fatal(err)
	}
	// A shared session of the owner that reader can see.
	shared := startEcho(t, app, owner, nil)["id"].(string)
	s, _ := app.Sessions.Get(shared)
	app.Sessions.SetMeta(s, "shared", true)

	if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"}, reader); r.code != 403 ||
		r.errCode() != codeSessionWrite {
		t.Fatalf("viewer starts: %d %s", r.code, r.raw)
	}
	// The presets reply tells the UI up front.
	if r := gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, reader); r.code != 200 ||
		r.body["launch"].(map[string]any)["allowed"] != false || r.body["launch"].(map[string]any)["code"] != codeSessionWrite {
		t.Fatalf("presets launch for a viewer: %d %s", r.code, r.raw)
	}
	for _, id := range []string{own, shared} {
		for _, c := range []struct {
			path string
			body map[string]any
		}{
			{"/continue", map[string]any{"text": "go"}},
			{"/input", map[string]any{"text": "go"}},
			{"/steer", map[string]any{"text": "go"}},
			{"/steer/st_x", map[string]any{"action": "send_now"}},
			{"/fork", map[string]any{"prompt": "go"}},
			{"/relaunch", map[string]any{}},
			{"/approvals/ap_x", map[string]any{"decision": "allow"}},
		} {
			r := gpuCall(t, app, "POST", "/api/agent-sessions/"+id+c.path, c.body, reader)
			if r.code != 403 || r.errCode() != codeSessionWrite {
				t.Errorf("viewer %s on %s: %d %s", c.path, id, r.code, r.raw)
			}
		}
		if r := gpuCall(t, app, "POST", "/api/session-contexts/"+id+"/continue", map[string]any{"text": "go"}, reader); r.code != 403 ||
			r.errCode() != codeSessionWrite {
			t.Errorf("viewer session-context continue %s: %d %s", id, r.code, r.raw)
		}
		// Read-only views stay.
		for _, p := range []string{"", "/logs", "/transcript", "/approvals", "/artifacts"} {
			if r := gpuCall(t, app, "GET", "/api/agent-sessions/"+id+p, nil, reader); r.code != 200 {
				t.Errorf("viewer GET %s%s: %d %s", id, p, r.code, r.raw)
			}
		}
	}
	// The shared session's read token is not shown to another viewer.
	if r := gpuCall(t, app, "GET", "/api/agent-sessions/"+shared, nil, reader); r.body["session"].(map[string]any)["read_token"] != nil {
		t.Errorf("viewer sees the read token: %s", r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent-sessions/"+shared, nil, owner); r.body["session"].(map[string]any)["read_token"] == "" {
		t.Errorf("the creator sees the read token of a running session: %s", r.raw)
	}

	// A member with write access launches; a read-scope token of that member does not.
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	ana := as(app, "ana", team)
	startEcho(t, app, ana, nil)
	tok, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("scope", "read"))
	if err != nil {
		t.Fatal(err)
	}
	readTok := map[string]string{"Authorization": "Bearer " + pyjson.Str(tok.Value("token")), "X-ARK-Project": team}
	if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"}, readTok); r.code != 401 && r.code != 403 {
		t.Errorf("read-scope token starts: %d %s", r.code, r.raw)
	}
}

func TestSessionTokensEndWithTheSession(t *testing.T) {
	app, _ := localGPUApp(t)
	s := startEcho(t, app, nil, map[string]any{"access_mode": "full_access"})
	id, token := s["id"].(string), s["read_token"].(string)
	read := map[string]string{"X-ARK-Read-Token": token}
	if token == "" {
		t.Fatal("a running session has a read token")
	}
	if r := gpuCall(t, app, "GET", "/api/task-agent/v1/session", nil, read); r.code != 200 {
		t.Fatalf("live read token: %d %s", r.code, r.raw)
	}
	// A read token never submits or cancels GPU jobs, even of a full-access session.
	if r := gpuCall(t, app, "POST", "/api/task-agent/v1/gpu/jobs", map[string]any{"command": "true"}, read); r.code != 403 ||
		r.errCode() != "GPU_WRITE_TOKEN_REQUIRED" {
		t.Fatalf("read token submits a GPU job: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/task-agent/v1/gpu/jobs/gpu_x/cancel", map[string]any{}, read); r.code != 403 {
		t.Fatalf("read token cancels a GPU job: %d %s", r.code, r.raw)
	}

	if r := gpuCall(t, app, "POST", "/api/agent-sessions/"+id+"/stop", map[string]any{}, nil); r.code != 200 {
		t.Fatalf("stop: %d %s", r.code, r.raw)
	}
	waitEnded(t, app, id)
	if r := gpuCall(t, app, "GET", "/api/task-agent/v1/session", nil, read); r.code != 401 {
		t.Fatalf("read token after stop: %d %s", r.code, r.raw)
	}
	sess, _ := app.Sessions.Get(id)
	if app.Sessions.MetaValue(sess, "read_token") != nil {
		t.Fatal("the stopped session's read token is forgotten")
	}
	if app.Sessions.ForReadToken(token) != nil {
		t.Fatal("the stopped session's read token is refused")
	}
	// Continuing issues a fresh token; the old one stays dead.
	if r := gpuCall(t, app, "POST", "/api/agent-sessions/"+id+"/continue", map[string]any{"text": "again"}, nil); r.code != 200 {
		t.Fatalf("continue: %d %s", r.code, r.raw)
	}
	fresh := pyjson.Str(app.Sessions.MetaValue(sess, "read_token"))
	if fresh == "" || fresh == token {
		t.Fatalf("continued run token %q (old %q)", fresh, token)
	}
	if app.Sessions.ForReadToken(token) != nil || app.Sessions.ForReadToken(fresh) == nil {
		t.Fatal("only the fresh token works")
	}
	// meta.json holds it owner-only.
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(sess.Folder, "meta.json"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("meta.json mode %v %v", fi.Mode().Perm(), err)
		}
	}
}

// Agent tokens issued for runs that ended (while ARK was down, or before
// revocation on end) are revoked when ARK starts.
func TestEndedSessionAgentTokensRevokedAtStart(t *testing.T) {
	app, team := permApp(t)
	s := startEcho(t, app, as(app, "owner", team), nil)
	id := s["id"].(string)
	if _, err := app.Sessions.Close(id); err != nil {
		t.Fatal(err)
	}
	waitEnded(t, app, id)
	ctx := context.Background()
	secret, tokID, err := app.Org.CreateSessionToken(ctx, "owner", id, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	sess, _ := app.Sessions.Get(id)
	app.Sessions.SetMeta(sess, "agent_token_ids", []any{tokID})
	if _, _, ok, _ := app.authenticatePersonalToken(ctx, secret); !ok {
		t.Fatal("the token works before the sweep")
	}
	if n := app.revokeEndedSessionTokens(); n != 1 {
		t.Fatalf("revoked %d", n)
	}
	if _, _, ok, _ := app.authenticatePersonalToken(ctx, secret); ok {
		t.Fatal("an ended session's agent token is revoked")
	}
}

func TestLinuxIsolationEnforcement(t *testing.T) {
	app, team := permApp(t)
	ctx := context.Background()
	ana := as(app, "ana", team)

	// Default on: ana has write access but no Linux account.
	r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"}, ana)
	if r.code != 403 || r.errCode() != codeLinuxRequired {
		t.Fatalf("enforced, no account: %d %s", r.code, r.raw)
	}
	if p := gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, ana); p.body["launch"].(map[string]any)["code"] != codeLinuxRequired {
		t.Fatalf("presets launch: %s", p.raw)
	}
	// The owner keeps launching as the server account.
	startEcho(t, app, as(app, "owner", team), nil)

	iso := setIsolation(t, app, map[string]any{"username": "ana", "server_account": true})
	if iso["enforced"] != true {
		t.Fatalf("still enforced: %v", iso)
	}
	startEcho(t, app, ana, nil) // mapped to the server account by an admin
	setIsolation(t, app, map[string]any{"username": "ana", "server_account": false})
	if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"}, ana); r.code != 403 {
		t.Fatalf("mapping removed: %d %s", r.code, r.raw)
	}

	// Switch off: members without an account run as the server account, as before.
	iso = setIsolation(t, app, map[string]any{"enforced": false})
	if iso["enforced"] != false || iso["server_account_count"].(float64) < 2 {
		t.Fatalf("off: %v", iso)
	}
	startEcho(t, app, ana, nil)
	// Every change is audited.
	var rows []sqlitedb.Row
	err := app.Org.DB.Read(ctx, func(q sqlitedb.Querier) error {
		var err error
		rows, err = sqlitedb.Query(ctx, q, "SELECT action FROM audit WHERE action IN (?,?)",
			org.SessionIsolationAction, org.SessionServerAccountAction)
		return err
	})
	if err != nil || len(rows) != 3 {
		t.Fatalf("audit rows %d %v", len(rows), err)
	}
	// Only an org admin may change it, never a token.
	if r := gpuCall(t, app, "POST", sessionIsolationPath, map[string]any{"enforced": true}, sessionCookie(app, "ana")); r.code != 403 {
		t.Fatalf("member changes isolation: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", sessionIsolationPath, nil, sessionCookie(app, "vic")); r.code != 403 {
		t.Fatalf("viewer reads isolation: %d %s", r.code, r.raw)
	}
}

// A lookup that fails, a stale selection, or an account the host cannot
// switch to refuses the launch; it never runs as the server account.
func TestLinuxAccountFailsClosed(t *testing.T) {
	app, team := permApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	ctx := context.Background()
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	ana := as(app, "ana", team)

	// Selected but no longer assigned.
	if err := app.Org.SaveSettings(ctx, anaID, "environment", pyjson.NewObject("linux_account", "alice"), nil); err != nil {
		t.Fatal(err)
	}
	r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"}, ana)
	if r.code != 409 || r.errCode() != codeLinuxUnusable {
		t.Fatalf("stale selection: %d %s", r.code, r.raw)
	}
	// Assigned and selected, but the switch fails (not Linux here, or no sudo in CI).
	if err := app.Org.DB.Exec("INSERT INTO linux_accounts(user_id,account,assigned_by,created_at) VALUES('" + anaID +
		"','alice','','2026-11-28T00:00:00+00:00')"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_SUDO_BINARY", filepath.Join(t.TempDir(), "no-sudo"))
	r = gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"}, ana)
	if r.code == 200 {
		t.Fatalf("a failed account switch runs as the server account: %s", r.raw)
	}
	for _, item := range app.Sessions.List().Value("sessions").([]any) {
		meta := item.(*pyjson.Object)
		if meta.Value("owner") == "ana" && meta.Value("status") == "running" {
			t.Fatalf("a session of ana runs: %v", meta)
		}
	}
	// A lookup error (the org database is gone) refuses too.
	if err := app.Org.DB.Exec("ALTER TABLE linux_accounts RENAME TO linux_accounts_gone"); err != nil {
		t.Fatal(err)
	}
	r = gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"}, ana)
	if r.code != 503 || r.errCode() != codeLinuxUnusable {
		t.Fatalf("lookup failure: %d %s", r.code, r.raw)
	}
}

func TestLinuxIsolationExemptions(t *testing.T) {
	// Local mode (the desktop app's sidecar): no accounts, no isolation.
	local, _ := localGPUApp(t)
	if got, err := local.sessionLinuxFor(context.Background(), org.LocalUsername); err != nil || got.Reason != "local" {
		t.Fatalf("local: %v %v", got, err)
	}
	startEcho(t, local, nil, nil)

	// A server with a single active member.
	app, _ := permApp(t)
	if err := app.Org.DB.Exec("UPDATE users SET disabled=1 WHERE username IN ('owner','vic')"); err != nil {
		t.Fatal(err)
	}
	if got, err := app.sessionLinuxFor(context.Background(), "ana"); err != nil || got.Reason != "single" {
		t.Fatalf("single member: %v %v", got, err)
	}
}
