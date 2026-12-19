// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
)

func TestSessionTokenSurvivesTurnFinishInspectAndRestartUntilClosed(t *testing.T) {
	t.Parallel()
	app, team := permApp(t)
	s := startEcho(t, app, as(app, "owner", team), nil)
	id := s["id"].(string)
	if _, err := app.Sessions.RequestStop(id); err != nil {
		t.Fatal(err)
	}
	waitEnded(t, app, id)

	ctx := context.Background()
	secret, tokID, err := app.sessionAgentToken("owner", id, "full_access")
	if err != nil || secret == "" || tokID == "" {
		t.Fatalf("sessionAgentToken failed: secret=%q tokID=%q err=%v", secret, tokID, err)
	}
	sess, err := app.Sessions.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions.SetMeta(sess, "agent_token_ids", []any{tokID})

	// 1. Session token created with sessionTokenTTL == 0 has no expiry and authenticates cleanly.
	row, _, ok, err := app.authenticatePersonalToken(ctx, secret)
	if err != nil || !ok {
		t.Fatalf("token should authenticate: ok=%v err=%v", ok, err)
	}
	if exp := row.Str("expires_at"); exp != "" {
		t.Fatalf("expected non-expiring session token (empty expires_at), got %q", exp)
	}

	// 2. Process exit, turn_inspect (EventTurnEnded), and update events must NOT revoke the token.
	for _, ev := range []sessions.SessionEvent{sessions.EventProcessExited, sessions.EventTurnEnded, sessions.EventSessionUpdated} {
		app.onSessionChange(sess, ev)
		if _, _, ok, _ := app.authenticatePersonalToken(ctx, secret); !ok {
			t.Fatalf("session token was unexpectedly revoked on event %v", ev)
		}
	}

	// 3. Server restart sweep must preserve tokens of open/idle/stopped (non-closed) sessions.
	if n := app.revokeEndedSessionTokens(); n != 0 {
		t.Fatalf("expected 0 revoked tokens for non-closed session on restart, got %d", n)
	}
	if _, _, ok, _ := app.authenticatePersonalToken(ctx, secret); !ok {
		t.Fatal("open session token must survive server restart")
	}

	// 4. Explicit Close revokes the session's token immediately.
	if _, err := app.Sessions.Close(id); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := app.authenticatePersonalToken(ctx, secret); ok {
		t.Fatal("explicitly closed session token must be revoked")
	}
}

func TestSessionTokenRevokedOnDeleteEvent(t *testing.T) {
	t.Parallel()
	app, team := permApp(t)
	s := startEcho(t, app, as(app, "owner", team), nil)
	id := s["id"].(string)
	if _, err := app.Sessions.RequestStop(id); err != nil {
		t.Fatal(err)
	}
	waitEnded(t, app, id)

	ctx := context.Background()
	secret, tokID, err := app.sessionAgentToken("owner", id, "full_access")
	if err != nil {
		t.Fatal(err)
	}
	sess, _ := app.Sessions.Get(id)
	app.Sessions.SetMeta(sess, "agent_token_ids", []any{tokID})

	// Deleting a session emits EventSessionDeleted and revokes its tokens.
	app.onSessionChange(sess, sessions.EventSessionDeleted)
	if _, _, ok, _ := app.authenticatePersonalToken(ctx, secret); ok {
		t.Fatal("deleted session token must be revoked")
	}
	if app.Sessions.IsClosed((*sessions.Session)(nil)) {
		t.Fatal("nil session must not report closed")
	}
}

// TestTurnInspectEndToEndPreservesTokenAndUpdatesNotices exercises the real
// cross-package chain without mocking onSessionChange:
//
//	Sessions.PatrolTurnEnds -> App.inspectSessionTurn -> EventTurnEnded
//	-> App.onSessionChange -> live token remains valid & Finishes reflects waiting.
func TestTurnInspectEndToEndPreservesTokenAndUpdatesNotices(t *testing.T) {
	app, team := permApp(t)
	s := startEcho(t, app, as(app, "owner", team), nil)
	id := s["id"].(string)
	if _, err := app.Sessions.RequestStop(id); err != nil {
		t.Fatal(err)
	}
	waitEnded(t, app, id)

	ctx := context.Background()
	secret, tokID, err := app.sessionAgentToken("owner", id, "full_access")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := app.Sessions.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions.SetMeta(sess, "agent_token_ids", []any{tokID})
	// Seed an assistant answer containing an implicit question without "?" and an initial regex "done" turn_end.
	stdoutLine := `{"t":"2026-12-08T04:00:00Z","line":"{\"type\":\"result\",\"result\":\"方案已对比完毕，请确认采用方案 A 还是方案 B 我再继续部署。\"}"}` + "\n"
	if err := os.WriteFile(filepath.Join(sess.Folder, "stdout.jsonl"), []byte(stdoutLine), 0o600); err != nil {
		t.Fatal(err)
	}
	nowISO := time.Now().UTC().Format(time.RFC3339Nano)
	app.Sessions.SetMeta(sess, "turn_end", pyjson.NewObject(
		"at", nowISO,
		"outcome", "done",
		"reason", "",
		"inspected_by", "regex_fallback",
	))

	prev := turnInspectRunner
	defer func() { turnInspectRunner = prev }()
	turnInspectRunner = func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		return `{"status":"waiting","reason":"等待确认方案 A 或方案 B","questions":["请确认采用方案 A 还是方案 B"]}`, 88, nil
	}

	if scheduled := app.Sessions.PatrolTurnEnds(24*time.Hour, time.Now()); scheduled != 1 {
		t.Fatalf("expected 1 patrol inspection scheduled, got %d", scheduled)
	}

	deadline := time.Now().Add(3 * time.Second)
	upgraded := false
	for time.Now().Before(deadline) {
		for _, f := range app.Sessions.Finishes() {
			if f.ID == id && f.Outcome == "waiting" && len(f.Questions) == 1 {
				upgraded = true
				break
			}
		}
		if upgraded {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !upgraded {
		t.Fatal("expected TurnInspector to upgrade Finishes() outcome to waiting")
	}
	// Crucial regression check: the real onSessionChange fired by EventTurnEnded must NOT revoke the live token!
	if _, _, ok, err := app.authenticatePersonalToken(ctx, secret); err != nil || !ok {
		t.Fatalf("session token must remain valid after real TurnInspector -> onSessionChange cycle (ok=%v err=%v)", ok, err)
	}
}
