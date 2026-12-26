// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/sessionnudge"
)

// The nudger sees a person's comment on a unit they created, through the
// same feed the agents read.  People's replies are not idle reminders: the
// old nudge_idle setting does not stop them (T-0109).
func TestNudgeDepsFeedAndSetting(t *testing.T) {
	app, _ := localGPUApp(t)
	r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Nudge me"}, nil)
	if r.code != 200 {
		t.Fatalf("unit: %d %s", r.code, r.raw)
	}
	p, err := (&reqCtx{app: app, ctx: context.Background()}).currentProject()
	if err != nil || p == nil {
		t.Fatal(err)
	}
	pid := p.ID()
	d := app.NudgeDeps()
	ctx := context.Background()
	if rs := gpuCall(t, app, "PATCH", "/api/project/settings", map[string]any{"sessions": map[string]any{"nudge_idle": false}}, nil); rs.code != 200 {
		t.Fatalf("settings: %d %s", rs.code, rs.raw)
	}
	if !(&reqCtx{app: app, ctx: context.Background()}).sessionHooks().WakesIdle(pid) {
		t.Fatal("sessions launched with nudge_idle off must still be woken by ARK")
	}
	epoch, top, err := d.Top(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	if r = gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": "please add a baseline"}, nil); r.code != 200 {
		t.Fatalf("comment: %d %s", r.code, r.raw)
	}
	b, err := d.Since(ctx, sessionnudge.Session{ProjectID: pid, User: org.LocalUsername}, top)
	if err != nil || b.Epoch != epoch || len(b.Items) == 0 || !strings.Contains(sessionnudge.Text(sessionnudge.Session{ID: "s", ProjectID: pid}, d.ProjectName(pid), b.Items), "Nudge me") {
		t.Fatalf("since: %v %+v", err, b)
	}
}

// stdoutOf is the session's recorded stdout lines, joined.
func stdoutOf(t *testing.T, app *App, id string) string {
	t.Helper()
	logs, err := app.Sessions.Logs(id, "stdout", 0, 5000)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	entries, _ := logs.Value("entries").([]any)
	for _, e := range entries {
		if o, ok := e.(*pyjson.Object); ok {
			b.WriteString(pyjson.Str(o.Value("line")) + "\n")
		}
	}
	return b.String()
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	// Generous deadline: the full -race suite runs many packages and session
	// processes concurrently (T-0827).
	deadline := time.Now().Add(2 * time.Minute)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Regression (2026-11-23): a long-lived Claude Code session ARK started
// rests between turns while a background command (a training run) still
// runs.  A person's review answer reaches it then, and an answer given
// while a turn ran is still delivered after a server restart (the nudger's
// cursor is kept in the session record).
func TestNudgeReachesBusySessionAndSurvivesRestart(t *testing.T) {
	app, _ := localGPUApp(t)
	r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Wake me"}, nil)
	if r.code != 200 {
		t.Fatalf("unit: %d %s", r.code, r.raw)
	}
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	p, err := (&reqCtx{app: app, ctx: context.Background()}).currentProject()
	if err != nil || p == nil {
		t.Fatal(err)
	}
	m := app.Sessions
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", "claude", "label", "Claude Code", "available", true,
		"command", []any{exe, "fake-claude-stream", "-p", "{prompt}"}, "prompt_mode", "arg", "followup", false)}
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "start background"), "http://127.0.0.1:1", org.LocalUsername)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = m.Close(s.ID)
		waitUntil(t, "session ended", func() bool { return !m.IsActive(s) })
	})
	m.SetMeta(s, "project", pyjson.NewObject("id", p.ID(), "name", "Nudge test"))
	waitUntil(t, "busy between turns", func() bool {
		return m.MetaValue(s, "turn_state") == "waiting" && m.Busy(s).Any()
	})

	n := &sessionnudge.Nudger{D: app.NudgeDeps()}
	ctx := context.Background()
	n.Tick(ctx) // first sight
	if r = gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": "please add a baseline"}, nil); r.code != 200 {
		t.Fatalf("comment: %d %s", r.code, r.raw)
	}
	if got := n.Tick(ctx); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("a resting session with a background command is not woken: %v", got)
	}
	waitUntil(t, "the update in the session", func() bool {
		return strings.Contains(stdoutOf(t, app, s.ID), "echo: ARK UPDATE for ARK session "+s.ID)
	})
	waitUntil(t, "rest", func() bool { return m.MetaValue(s, "turn_state") == "waiting" })

	// A person answers, then the server restarts before the nudger looks:
	// the new nudger starts from the saved cursor, not from now.
	if r = gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": "and a second seed"}, nil); r.code != 200 {
		t.Fatalf("comment: %d %s", r.code, r.raw)
	}
	restarted := &sessionnudge.Nudger{D: app.NudgeDeps()}
	if got := restarted.Tick(ctx); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("an answer from before the restart is lost: %v", got)
	}
	waitUntil(t, "the second update", func() bool {
		return strings.Contains(stdoutOf(t, app, s.ID), "and a second seed")
	})
	if got := restarted.Tick(ctx); len(got) != 0 {
		t.Fatalf("delivered twice: %v", got)
	}
}

// T-0339: a stopped DSH headless session with a captured native sessionId is
// picked up by NudgeDeps().Sessions() and automatically woken via
// `--session-id` when a human accepts a task or answers a decision.
func TestNudgeWakesStoppedDSHSessionOnHumanAcceptance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell mock script test runs on POSIX")
	}
	t.Setenv("ARK_DSH_STREAM", "0")
	app, _ := localGPUApp(t)
	r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Ship DSH adapter"}, nil)
	if r.code != 200 {
		t.Fatalf("unit: %d %s", r.code, r.raw)
	}
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	p, err := (&reqCtx{app: app, ctx: context.Background()}).currentProject()
	if err != nil || p == nil {
		t.Fatal(err)
	}

	recordDir := t.TempDir()
	script := filepath.Join(t.TempDir(), "mock-dsh-nudge.sh")
	body := `#!/bin/sh
set -eu
prompt="$(cat)"
sess_id="session-dsh-nudge-1"
prev=""
resumed="0"
for a in "$@"; do
  if [ "$prev" = "--session-id" ]; then
    sess_id="$a"
    resumed="1"
    prev=""
  else
    prev="$a"
  fi
done
if [ "$resumed" = "1" ]; then
  printf '%s' "$prompt" > "` + recordDir + `/turn2.stdin"
  printf '%s\n' "$@" > "` + recordDir + `/turn2.args"
fi
printf '{"type":"session","sessionId":"%s","cwd":"%s"}\n' "$sess_id" "$(pwd)"
printf '{"type":"final","sessionId":"%s","reason":{"kind":"completed"},"text":"dsh ok resumed=%s"}\n' "$sess_id" "$resumed"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	m := app.Sessions
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "dsh", "label", "DeepSeek Harness", "available", true,
		"command", []any{script, "headless", "-"},
		"prompt_mode", "stdin", "followup", false,
		"permission_modes", []any{"read_only", "plan", "full_access"},
	)}
	hooks := (&reqCtx{app: app, ctx: context.Background(), user: org.LocalUsername}).sessionHooks()
	s, err := m.Start(hooks, pyjson.NewObject(
		"platform", "dsh", "prompt", "work on "+uid, "task_ref", uid, "access_mode", "full_access",
	), "http://127.0.0.1:1", org.LocalUsername)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = m.Close(s.ID)
		waitUntil(t, "dsh session closed", func() bool { return !m.IsActive(s) })
	})
	waitUntil(t, "dsh turn 1 stopped", func() bool { return !m.IsActive(s) })
	if !m.Resumable(s) {
		t.Fatalf("expected stopped DSH session to be resumable, native=%v", m.MetaValue(s, "native_session_id"))
	}

	// Verify NudgeDeps().Sessions() picks up the stopped DSH session.
	d := app.NudgeDeps()
	found := false
	for _, ns := range d.Sessions() {
		if ns.ID == s.ID && ns.Stopped {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("NudgeDeps().Sessions() did not include stopped DSH session %s", s.ID)
	}

	// Prime nudger cursor, then submit a human acceptance/comment on the bound task.
	n := &sessionnudge.Nudger{D: d}
	ctx := context.Background()
	n.Tick(ctx)
	if r = gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": "Accepted! Please proceed to next step."}, nil); r.code != 200 {
		t.Fatalf("comment: %d %s", r.code, r.raw)
	}
	if got := n.Tick(ctx); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("nudger did not wake stopped DSH session %s: %v", s.ID, got)
	}
	waitUntil(t, "dsh turn 2 resumed and finished", func() bool {
		_, err := os.Stat(filepath.Join(recordDir, "turn2.stdin"))
		return err == nil && !m.IsActive(s)
	})
	argsBytes, err := os.ReadFile(filepath.Join(recordDir, "turn2.args"))
	if err != nil {
		t.Fatal(err)
	}
	stdinBytes, err := os.ReadFile(filepath.Join(recordDir, "turn2.stdin"))
	if err != nil {
		t.Fatal(err)
	}
	argsStr := string(argsBytes)
	stdinStr := string(stdinBytes)
	if !strings.Contains(argsStr, "--json") || !strings.Contains(argsStr, "--session-id\nsession-dsh-nudge-1") {
		t.Fatalf("turn 2 args missing --json / --session-id:\n%s", argsStr)
	}
	if !strings.Contains(stdinStr, "ARK UPDATE for ARK session "+s.ID) || !strings.Contains(stdinStr, "Accepted! Please proceed to next step.") {
		t.Fatalf("turn 2 stdin missing ARK UPDATE:\n%s", stdinStr)
	}
}

// T-0648: a stopped OpenCode session that emitted its camelCase sessionID in
// turn 1 is picked up by NudgeDeps().Sessions() and automatically woken via
// `--session <ses_...>` when a human posts a comment/批注 on its unit.
func TestNudgeWakesStoppedOpenCodeSessionOnHumanComment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell mock script test runs on POSIX")
	}
	app, _ := localGPUApp(t)
	r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Ship OpenCode resume"}, nil)
	if r.code != 200 {
		t.Fatalf("unit: %d %s", r.code, r.raw)
	}
	uid := r.body["unit"].(map[string]any)["uid"].(string)

	recordDir := t.TempDir()
	script := filepath.Join(t.TempDir(), "mock-opencode-nudge.sh")
	body := `#!/bin/sh
set -eu
sess_id="ses_4d9e8a1b2c3d"
prev=""
resumed="0"
for a in "$@"; do
  if [ "$prev" = "--session" ]; then
    sess_id="$a"
    resumed="1"
    prev=""
  else
    prev="$a"
  fi
done
if [ "$resumed" = "1" ]; then
  printf '%s\n' "$@" > "` + recordDir + `/turn2.args"
  printf 'ARK_WAKE=%s\n' "${ARK_WAKE:-}" > "` + recordDir + `/turn2.env"
else
  printf '%s\n' "$@" > "` + recordDir + `/turn1.args"
  printf 'ARK_WAKE=%s\n' "${ARK_WAKE:-}" > "` + recordDir + `/turn1.env"
fi
printf '{"type":"step_start","timestamp":1765620000100,"sessionID":"%s","part":{"id":"p1","type":"step-start"}}\n' "$sess_id"
printf '{"type":"text","timestamp":1765620000200,"sessionID":"%s","part":{"id":"p2","type":"text","text":"opencode ok resumed=%s"}}\n' "$sess_id" "$resumed"
printf '{"type":"step_finish","timestamp":1765620000300,"sessionID":"%s","part":{"id":"p3","type":"step-finish","reason":"stop"}}\n' "$sess_id"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	m := app.Sessions
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "opencode", "label", "OpenCode", "available", true,
		"command", []any{script, "run", "{prompt}"},
		"prompt_mode", "arg", "followup", false,
		"permission_modes", []any{"read_only", "plan", "full_access"},
	)}
	hooks := (&reqCtx{app: app, ctx: context.Background(), user: org.LocalUsername}).sessionHooks()
	s, err := m.Start(hooks, pyjson.NewObject(
		"platform", "opencode", "prompt", "work on "+uid, "task_ref", uid, "access_mode", "full_access",
	), "http://127.0.0.1:1", org.LocalUsername)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = m.Close(s.ID)
		waitUntil(t, "opencode session closed", func() bool { return !m.IsActive(s) })
	})
	waitUntil(t, "opencode turn 1 stopped", func() bool { return !m.IsActive(s) })

	if got := pyjson.Str(m.MetaValue(s, "native_session_id")); got != "ses_4d9e8a1b2c3d" {
		t.Fatalf("expected captured OpenCode native_session_id=ses_4d9e8a1b2c3d, got %q", got)
	}
	if !m.Resumable(s) {
		t.Fatalf("expected stopped OpenCode session to be resumable")
	}
	if !app.sessionWakeable(s.ID) {
		t.Fatalf("expected stopped OpenCode session to be wakeable")
	}
	env1Bytes, err := os.ReadFile(filepath.Join(recordDir, "turn1.env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env1Bytes), "ARK_WAKE=ark") {
		t.Fatalf("turn 1 missing ARK_WAKE=ark: %q", string(env1Bytes))
	}

	// Verify NudgeDeps().Sessions() picks up the stopped OpenCode session.
	d := app.NudgeDeps()
	found := false
	for _, ns := range d.Sessions() {
		if ns.ID == s.ID && ns.Stopped {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("NudgeDeps().Sessions() did not include stopped OpenCode session %s", s.ID)
	}

	// Prime nudger cursor, then post a human comment/批注 on the unit.
	n := &sessionnudge.Nudger{D: d}
	ctx := context.Background()
	n.Tick(ctx)
	commentText := "批注：请补充 OpenCode 恢复与唤醒回归验证"
	if r = gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": commentText}, nil); r.code != 200 {
		t.Fatalf("comment: %d %s", r.code, r.raw)
	}
	if got := n.Tick(ctx); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("nudger did not wake stopped OpenCode session %s: %v", s.ID, got)
	}
	waitUntil(t, "opencode turn 2 resumed and finished", func() bool {
		_, err := os.Stat(filepath.Join(recordDir, "turn2.args"))
		return err == nil && !m.IsActive(s)
	})
	argsBytes, err := os.ReadFile(filepath.Join(recordDir, "turn2.args"))
	if err != nil {
		t.Fatal(err)
	}
	argsStr := string(argsBytes)
	if !strings.Contains(argsStr, "run\n--format\njson\n--session\nses_4d9e8a1b2c3d\n") {
		t.Fatalf("turn 2 args missing expected --format json --session ses_4d9e8a1b2c3d sequence:\n%s", argsStr)
	}
	if !strings.Contains(argsStr, "ARK UPDATE for ARK session "+s.ID) || !strings.Contains(argsStr, commentText) {
		t.Fatalf("turn 2 prompt missing ARK UPDATE or human comment:\n%s", argsStr)
	}
	if strings.Contains(argsStr, "ARK SESSION (added by ARK") {
		t.Fatalf("resumed OpenCode nudge turn duplicated ARK SESSION preamble:\n%s", argsStr)
	}
}

// T-0366 E2E: multi-user auth mode isolates AnyAgent, routes review group
// actions strictly to the group's owner session, enforces private-session
// @s_<id> privacy, and surfaces RG-n @username mentions to human replies/push.
func TestNudgeT0366CrossUserReviewGroupAndMentions(t *testing.T) {
	app, team := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}

	sOwnerPriv := startAuthFakeSession(t, app, team, "owner", "Owner private", false)
	sOwnerSibling := startAuthFakeSession(t, app, team, "owner", "Owner sibling", false)
	sAna := startAuthFakeSession(t, app, team, "ana", "Ana worker", false)

	ownerWeb := asIn(app, "owner", team)
	anaWeb := asIn(app, "ana", team)
	anaTok := issueTestToken(t, app, "ana")
	anaAgent := map[string]string{
		"Authorization": "Bearer " + anaTok,
		"X-ARK-Project": team,
		"X-ARK-Session": sAna.ID,
	}

	// Ana's session creates two units and a review group RG-1.
	mkUnit := func(title string) string {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
			"type": "task", "title": title, "body": "## Summary\nready",
		}, anaAgent), "create "+title)
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	u1 := mkUnit("Ana task 1")
	u2 := mkUnit("Ana task 2")
	rgRes := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{
		"title":       "Ana delivery group",
		"summary":     "Two units",
		"review_note": "See [Summary](#summary)",
		"members":     []string{u1, u2},
	}, anaAgent), "create review group")
	rgID := rgRes.body["review"].(map[string]any)["id"].(string)

	d := app.NudgeDeps()
	_, top, err := d.Top(ctx, team)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Owner comments on Ana's unit AND comments on RG-1 mentioning @ana.
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+u1+"/comments", map[string]any{"body": "Please double-check u1"}, ownerWeb), "comment u1")
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/comments", map[string]any{"body": "@ana please verify " + rgID}, ownerWeb), "comment rg")

	// Ana's session gets BOTH updates; Owner's sessions get ZERO (no AnyAgent leak, no RG broadcast).
	bAna, err := d.Since(ctx, sessionnudge.Session{ID: sAna.ID, ProjectID: team, User: "ana"}, top)
	if err != nil || len(bAna.Items) < 2 {
		t.Fatalf("ana session should receive unit + RG updates: err=%v items=%d", err, len(bAna.Items))
	}
	for _, sO := range []string{sOwnerPriv.ID, sOwnerSibling.ID} {
		bO, err := d.Since(ctx, sessionnudge.Session{ID: sO, ProjectID: team, User: "owner"}, top)
		if err != nil || len(bO.Items) != 0 {
			t.Fatalf("owner session %s must receive 0 items for ana's unit/RG, got err=%v items=%d", sO, err, len(bO.Items))
		}
	}

	// 2. P1 / T-0997: RG-1 comments land on members[0] (u1), so Ana sees the
	// @ana mention on u1 (key "m:<id>") in /api/needs/replies and /api/notifications,
	// and can mark it seen with HTTP 200.
	rep := mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, anaWeb), "ana replies")
	repItems, _ := rep.body["items"].([]any)
	rgKey := ""
	for _, raw := range repItems {
		it := raw.(map[string]any)
		if it["uid"] == u1 && it["kind"] == "mention" && strings.Contains(it["body"].(string), rgID) {
			rgKey, _ = it["key"].(string)
		}
	}
	if !strings.HasPrefix(rgKey, "m:") {
		t.Fatalf("expected m:<id> mention on members[0] (%s) in /api/needs/replies, got %s", u1, rep.raw)
	}
	feed := readFeed(t, app, "", sessionCookie(app, "ana"))
	foundNotify := false
	for _, it := range feed.Items {
		if it.Kind == "reply" && strings.HasPrefix(it.ID, "reply:") && it.Link["type"] == "unit" && it.Link["ref"] == u1 && strings.Contains(it.Body, rgID) {
			foundNotify = true
		}
	}
	if !foundNotify {
		t.Fatalf("expected mention notification for ana on %s in /api/notifications: %+v", u1, feed.Items)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []string{rgKey}}, anaWeb), "mark rg mention seen")

	// 3. P2: Ana (write member, not admin) hand-typing @<sOwnerPriv> must NOT wake Owner's private session.
	_, top2, err := d.Top(ctx, team)
	if err != nil {
		t.Fatal(err)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+u2+"/comments", map[string]any{"body": "@" + sOwnerPriv.ID + " try waking private"}, anaWeb), "ana private @s")
	bPriv, err := d.Since(ctx, sessionnudge.Session{ID: sOwnerPriv.ID, ProjectID: team, User: "owner"}, top2)
	if err != nil || len(bPriv.Items) != 0 {
		t.Fatalf("private owner session must NOT be woken by non-admin ana's hand-typed @s_: err=%v items=%d", err, len(bPriv.Items))
	}

	// Once Owner marks sOwnerPriv as shared=true, Ana's @<sOwnerPriv> DOES wake it.
	app.Sessions.SetMeta(sOwnerPriv, "shared", true)
	_, top3, err := d.Top(ctx, team)
	if err != nil {
		t.Fatal(err)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+u2+"/comments", map[string]any{"body": "@" + sOwnerPriv.ID + " now shared"}, anaWeb), "ana shared @s")
	bShared, err := d.Since(ctx, sessionnudge.Session{ID: sOwnerPriv.ID, ProjectID: team, User: "owner"}, top3)
	if err != nil || len(bShared.Items) != 1 {
		t.Fatalf("shared owner session should be woken by ana's @s_: err=%v items=%d", err, len(bShared.Items))
	}
}

// T-0894 / D-0759: no 24h auto-resume cap for stopped or errored resumable
// sessions; legacy uncursored home sessions receive send-backs in multi-session
// projects without being dropped as dead owners, while manually closed sessions
// remain excluded.
func TestNudgeWakesOldStoppedAndErroredSessionsWithoutWindowCap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell mock script test runs on POSIX")
	}
	app, projID := authDesktopApp(t)
	ctx := context.Background()
	ownerWeb := asIn(app, "owner", projID)

	// 1. Start a live sibling session so the project is MultiSession=true.
	sSibling := startAuthFakeSession(t, app, projID, "owner", "Live sibling", false)

	// Add a resumable opencode preset alongside claude that records resumed args.
	recordDir := t.TempDir()
	script := filepath.Join(t.TempDir(), "fake-opencode-old.sh")
	scriptBody := `#!/bin/sh
set -eu
for a in "$@"; do
  if [ "$a" = "--session" ]; then
    printf '%s\n' "$@" > "` + recordDir + `/resumed.args"
  fi
done
printf '{"type":"step_start","timestamp":1765620000100,"sessionID":"ses_old_45d","part":{"id":"p1","type":"step-start"}}\n'
printf '{"type":"text","timestamp":1765620000200,"sessionID":"ses_old_45d","part":{"id":"p2","type":"text","text":"ok"}}\n'
printf '{"type":"step_finish","timestamp":1765620000300,"sessionID":"ses_old_45d","part":{"id":"p3","type":"step-finish","reason":"stop"}}\n'
`
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatal(err)
	}
	app.Sessions.Presets = append(app.Sessions.Presets, pyjson.NewObject(
		"id", "opencode", "label", "OpenCode", "available", true,
		"command", []any{script, "run", "--format", "json", "{prompt}"}, "prompt_mode", "arg", "followup", false,
	))

	// 2. Start the old session, let it finish cleanly, then backdate last_activity_at 45 days.
	sOld, err := app.Sessions.Start(nil, pyjson.NewObject(
		"platform", "opencode", "prompt", "initial work",
		"project", pyjson.NewObject("id", projID, "name", "Main"),
	), "http://127.0.0.1:1", "owner")
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "sOld stopped", func() bool { return !app.Sessions.IsActive(sOld) })
	app.Sessions.SetMeta(sOld, "project", pyjson.NewObject("id", projID, "name", "Main"))
	app.Sessions.SetMeta(sOld, "native_session_id", "ses_old_45d")
	app.Sessions.SetMeta(sOld, "last_activity_at", time.Now().UTC().Add(-45*24*time.Hour).Format(time.RFC3339))

	// 3. Start an errored resumable session backdated 60 days.
	sErr, err := app.Sessions.Start(nil, pyjson.NewObject(
		"platform", "opencode", "prompt", "errored work",
		"project", pyjson.NewObject("id", projID, "name", "Main"),
	), "http://127.0.0.1:1", "owner")
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "sErr stopped", func() bool { return !app.Sessions.IsActive(sErr) })
	app.Sessions.SetMeta(sErr, "project", pyjson.NewObject("id", projID, "name", "Main"))
	app.Sessions.SetMeta(sErr, "status", "errored")
	app.Sessions.SetMeta(sErr, "native_session_id", "ses_err_60d")
	app.Sessions.SetMeta(sErr, "last_activity_at", time.Now().UTC().Add(-60*24*time.Hour).Format(time.RFC3339))

	// 4. Start a manually closed session — must stay excluded from wake-ups.
	sClosed, err := app.Sessions.Start(nil, pyjson.NewObject(
		"platform", "opencode", "prompt", "closed work",
		"project", pyjson.NewObject("id", projID, "name", "Main"),
	), "http://127.0.0.1:1", "owner")
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "sClosed stopped", func() bool { return !app.Sessions.IsActive(sClosed) })
	app.Sessions.SetMeta(sClosed, "project", pyjson.NewObject("id", projID, "name", "Main"))
	app.Sessions.SetMeta(sClosed, "native_session_id", "ses_closed")
	mustOK(t, gpuCall(t, app, "PATCH", "/api/agent-sessions/"+sClosed.ID, map[string]any{"closed": true}, ownerWeb), "close sClosed")

	// Verify sessionWakeable and NudgeDeps().Sessions() agree with no 24h cap.
	if !app.sessionWakeable(sOld.ID) {
		t.Fatalf("45-day-old stopped resumable session %s should be wakeable", sOld.ID)
	}
	if !app.sessionWakeable(sErr.ID) {
		t.Fatalf("60-day-old errored resumable session %s should be wakeable", sErr.ID)
	}
	if app.sessionWakeable(sClosed.ID) {
		t.Fatalf("manually closed session %s must NOT be wakeable", sClosed.ID)
	}
	seen := map[string]bool{}
	for _, ns := range app.NudgeDeps().Sessions() {
		seen[ns.ID] = true
	}
	if !seen[sOld.ID] || !seen[sErr.ID] || seen[sClosed.ID] {
		t.Fatalf("NudgeDeps().Sessions() mismatch: old=%v err=%v closed=%v", seen[sOld.ID], seen[sErr.ID], seen[sClosed.ID])
	}

	// sOld creates a review deliverable; simulate legacy session with NO saved nudge_cursor.
	oldTok, _, err := app.Org.CreateSessionToken(ctx, "owner", sOld.ID, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	oldHeaders := map[string]string{
		"Authorization": "Bearer " + oldTok,
		"X-ARK-Project": projID,
		"X-ARK-Session": sOld.ID,
	}
	uid := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":        "artifact",
		"title":       "Old session deliverable",
		"body":        "## Results\nDelivered 45 days ago.",
		"status":      "review",
		"review_note": "Please review [Results](#results).",
	}, oldHeaders), "create deliverable").body["unit"].(map[string]any)["uid"].(string)

	// Clear sOld's nudge_cursor to verify legacy uncursored home backfill.
	app.Sessions.SetMeta(sOld, nudgeCursorKey, nil)
	n := &sessionnudge.Nudger{D: app.NudgeDeps()}

	// Prime sibling's cursor only (do NOT prime sOld before the send-back).
	epoch, top, err := app.NudgeDeps().Top(ctx, projID)
	if err != nil {
		t.Fatal(err)
	}
	app.saveNudgeProjectCursor(sSibling.ID, projID, epoch, top)

	// Human sends back the deliverable.
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{
		"kind": "sent_back",
		"body": "Please fix figure 2",
	}, ownerWeb), "send back comment")
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uid, map[string]any{
		"status": "active",
	}, ownerWeb), "send back status")

	// Tick must wake sOld (and NOT hijack to sSibling!).
	got := n.Tick(ctx)
	wokeOld, wokeSibling := false, false
	for _, id := range got {
		if id == sOld.ID {
			wokeOld = true
		}
		if id == sSibling.ID {
			wokeSibling = true
		}
	}
	if !wokeOld || wokeSibling {
		t.Fatalf("expected send-back to wake 45d old session %s only, got=%v (sibling=%s)", sOld.ID, got, sSibling.ID)
	}
	waitUntil(t, "sOld resumed with send-back", func() bool {
		raw, err := os.ReadFile(filepath.Join(recordDir, "resumed.args"))
		return err == nil && strings.Contains(string(raw), "Please fix figure 2")
	})
}
