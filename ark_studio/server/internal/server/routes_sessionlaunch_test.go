// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

func closeSessionsAtEnd(t *testing.T, app *App) {
	t.Cleanup(func() {
		for _, s := range app.Sessions.Sessions() {
			gpuCall(t, app, "PATCH", "/api/agent-sessions/"+s.ID, map[string]any{"closed": true}, nil)
		}
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			busy := false
			for _, s := range app.Sessions.Sessions() {
				busy = busy || app.Sessions.IsActive(s)
			}
			if !busy {
				return
			}
		}
	})
}

func startedID(t *testing.T, r gpuReply) string {
	t.Helper()
	if r.code != 200 {
		t.Fatalf("start session: %d %s", r.code, r.raw)
	}
	return r.body["session"].(map[string]any)["id"].(string)
}

// Two clicks of 启动会话 (the same client_request_id) start one session,
// also when the second arrives while the first is still starting.
func TestSessionLaunchDeduplicatesClientRequestID(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)
	closeSessionsAtEnd(t, app)
	body := map[string]any{"platform": "echo", "title": "Twice", "prompt": "hello", "client_request_id": "launch-0123456789"}
	ids := make([]string, 4)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i] = startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions", body, nil))
		}(i)
	}
	wg.Wait()
	for _, id := range ids[1:] {
		if id != ids[0] {
			t.Fatalf("one request id started several sessions: %v", ids)
		}
	}
	again := gpuCall(t, app, "POST", "/api/agent-sessions", body, nil)
	if startedID(t, again) != ids[0] || again.body["deduplicated"] != true {
		t.Fatalf("repeat: %s", again.raw)
	}
	other := startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "Twice", "prompt": "hello", "client_request_id": "launch-9876543210"}, nil))
	plain := startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "Twice", "prompt": "hello"}, nil))
	if other == ids[0] || plain == ids[0] || plain == other {
		t.Fatalf("distinct launches merged: %s %s %s", ids[0], other, plain)
	}
	if n := len(app.Sessions.Sessions()); n != 3 {
		t.Fatalf("sessions: %d, want 3", n)
	}
}

// A failed start frees the request id: the retry starts the session.
func TestLaunchOnceFailureFreesKey(t *testing.T) {
	t.Parallel()
	var l launchOnce
	now := time.Now()
	e, first := l.claim("k", now)
	if !first {
		t.Fatal("first claim")
	}
	if _, again := l.claim("k", now); again {
		t.Fatal("a second claim while starting must wait")
	}
	l.finish("k", e, "", now)
	if _, retry := l.claim("k", now); !retry {
		t.Fatal("the key stays taken after a failure")
	}
	e2, _ := l.claim("j", now)
	l.finish("j", e2, "s_abcdefgh", now)
	if got, first := l.claim("j", now.Add(time.Minute)); first || got.id != "s_abcdefgh" {
		t.Fatal("a started session is not returned")
	}
	if _, first := l.claim("j", now.Add(launchOnceWindow+time.Minute)); !first {
		t.Fatal("the entry outlives the window")
	}
}

// D-0067: an ARK session's agent starts a child with its own token; the
// child is linked to it and never gets more access.  An external agent's
// token starts a top-level session.
func TestAgentStartsChildSession(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)
	closeSessionsAtEnd(t, app)
	ctx := context.Background()
	parent := startedID(t, gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "Parent", "prompt": "hello", "access_mode": "plan"}, nil))
	secret, _, err := app.Org.CreateSessionToken(ctx, org.LocalUsername, parent, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + secret}
	r := gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "Child", "prompt": "work", "access_mode": "full_access"}, bearer)
	child := startedID(t, r)
	s := r.body["session"].(map[string]any)
	if s["parent_id"] != parent || s["access_mode"] != "plan" {
		t.Fatalf("child: parent %v access %v", s["parent_id"], s["access_mode"])
	}
	r = gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "title": "Inherit", "prompt": "work"}, bearer)
	startedID(t, r)
	if s := r.body["session"].(map[string]any); s["parent_id"] != parent || s["access_mode"] != "plan" {
		t.Fatalf("default child: %s", r.raw)
	}
	r = gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "title": "Grandchild", "prompt": "work", "parent_id": child, "access_mode": "read_only"}, bearer)
	startedID(t, r)
	if s := r.body["session"].(map[string]any); s["parent_id"] != child || s["access_mode"] != "read_only" {
		t.Fatalf("explicit parent: %s", r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent-sessions",
		map[string]any{"platform": "echo", "prompt": "x", "parent_id": "s_doesnotexist01"}, bearer); r.code != 404 {
		t.Fatalf("unknown parent: %d %s", r.code, r.raw)
	}

	tok, err := app.Org.CreateAgentToken(ctx, org.LocalUsername, pyjson.NewObject("label", "laptop", "expires_days", int64(30)))
	if err != nil {
		t.Fatal(err)
	}
	r = gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "title": "External", "prompt": "work"},
		map[string]string{"Authorization": "Bearer " + pyjson.Str(tok.Value("token"))})
	startedID(t, r)
	if s := r.body["session"].(map[string]any); s["parent_id"] != "" {
		t.Fatalf("external agent got a parent: %s", r.raw)
	}
	readTok, err := app.Org.CreateAgentToken(ctx, org.LocalUsername, pyjson.NewObject("label", "reader", "scope", "read", "expires_days", int64(30)))
	if err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "echo", "prompt": "x"},
		map[string]string{"Authorization": "Bearer " + pyjson.Str(readTok.Value("token"))}); r.code != 403 {
		t.Fatalf("read token started a session: %d %s", r.code, r.raw)
	}
}

func TestDefaultSessionAccessPreference(t *testing.T) {
	t.Parallel()
	app, team := permApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	closeSessionsAtEnd(t, app)
	owner := as(app, "owner", team)

	// Invalid preference value must be rejected.
	if r := gpuCall(t, app, "PATCH", "/api/me",
		map[string]any{"prefs": map[string]any{"default_session_access": "admin"}}, owner); r.code != 400 {
		t.Fatalf("invalid default_session_access: %d %s", r.code, r.raw)
	}
	// Save full_access to account prefs.
	r := gpuCall(t, app, "PATCH", "/api/me",
		map[string]any{"prefs": map[string]any{"default_session_access": "full_access"}}, owner)
	if r.code != 200 {
		t.Fatalf("save default_session_access: %d %s", r.code, r.raw)
	}
	profile, _ := r.body["profile"].(map[string]any)
	prefs, _ := profile["prefs"].(map[string]any)
	if prefs["default_session_access"] != "full_access" {
		t.Fatalf("expected persisted full_access, got %v", prefs)
	}
	// Launching a session without explicit access_mode applies the user's preference.
	s := startEcho(t, app, owner, nil)
	if s["access_mode"] != "full_access" {
		t.Fatalf("omitted access_mode = %v, want full_access", s["access_mode"])
	}
	// Explicit access_mode still overrides the preference.
	s2 := startEcho(t, app, owner, map[string]any{"access_mode": "read_only"})
	if s2["access_mode"] != "read_only" {
		t.Fatalf("explicit access_mode = %v, want read_only", s2["access_mode"])
	}
	// T-0530: session_steer_mode preference validates and persists on PATCH /api/me.
	if r := gpuCall(t, app, "PATCH", "/api/me",
		map[string]any{"prefs": map[string]any{"session_steer_mode": "bogus"}}, owner); r.code != 400 {
		t.Fatalf("invalid session_steer_mode: %d %s", r.code, r.raw)
	}
	rSteer := gpuCall(t, app, "PATCH", "/api/me",
		map[string]any{"prefs": map[string]any{"session_steer_mode": "queue"}}, owner)
	if rSteer.code != 200 {
		t.Fatalf("save session_steer_mode: %d %s", rSteer.code, rSteer.raw)
	}
	steerPrefs, _ := rSteer.body["profile"].(map[string]any)["prefs"].(map[string]any)
	if steerPrefs["session_steer_mode"] != "queue" {
		t.Fatalf("expected persisted session_steer_mode=queue, got %v", steerPrefs)
	}
}
