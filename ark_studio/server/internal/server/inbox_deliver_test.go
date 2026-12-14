// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/sessionnudge"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

// inboxFakeSession starts a long-lived fake Claude Code session (the
// nudge tests' agent) of actor in the project, resting between turns.
func inboxFakeSession(t *testing.T, app *App, projectID, actor, title string) *sessions.Session {
	t.Helper()
	m := app.Sessions
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", "claude", "label", "Claude Code", "available", true,
		"command", []any{exe, "-p", "{prompt}"}, "prompt_mode", "arg", "followup", false)}
	t.Setenv("ARK_FAKE_CLAUDE_STREAM", "1")
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "title", title, "prompt", "hello"), "http://127.0.0.1:1", actor)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Under a loaded test run a resting fake session can take a while to
		// leave; stop it outright if closing is slow, and never fail the
		// test on cleanup (the assertions are already done).
		_, _ = m.Close(s.ID)
		deadline := time.Now().Add(20 * time.Second)
		for m.IsActive(s) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if m.IsActive(s) {
			_, _ = m.StopByUser(s.ID)
			deadline = time.Now().Add(20 * time.Second)
			for m.IsActive(s) && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
		}
		if m.IsActive(s) {
			t.Logf("fake session %s still active after close and stop", s.ID)
		}
	})
	m.SetMeta(s, "project", pyjson.NewObject("id", projectID, "name", "Team"))
	waitUntil(t, "first turn done", func() bool { return m.MetaValue(s, "turn_state") == "waiting" })
	return s
}

func inboxProposal(t *testing.T, app *App, userID, id string) *pyjson.Object {
	t.Helper()
	row, ok, err := app.Org.InboxItem(context.Background(), userID, id)
	if err != nil || !ok {
		t.Fatalf("item %s: %v", id, err)
	}
	return jsonObj(row.Str("proposal_json"))
}

func inboxDeliveryOf(t *testing.T, app *App, userID, id string) *pyjson.Object {
	t.Helper()
	row, _, _ := app.Org.InboxItem(context.Background(), userID, id)
	return jsonObj(row.Str("delivery_json"))
}

// The threshold is a slider from 40% to 100%; anything else is refused.
func TestInboxPrefsThresholdRange(t *testing.T) {
	app, _ := inboxTestApp(t)
	owner := sessionCookie(app, "owner")
	for _, c := range []struct {
		value any
		code  int
	}{{0.4, 200}, {0.55, 200}, {1, 200}, {0.85, 200}, {0.39, 400}, {0.2, 400}, {1.01, 400}, {"high", 400}} {
		r := gpuCall(t, app, "POST", "/api/inbox/prefs", map[string]any{"auto_apply": true, "threshold": c.value}, owner)
		if r.code != c.code {
			t.Fatalf("threshold %v: %d %s", c.value, r.code, r.raw)
		}
		if c.code == 200 {
			got := r.body["prefs"].(map[string]any)["threshold"].(float64)
			want, _ := c.value.(float64)
			if c.value == 1 {
				want = 1
			}
			if got != want {
				t.Fatalf("threshold saved as %v, want %v", got, want)
			}
		}
	}
	// The last good value stays; GET shows it.
	if r := gpuCall(t, app, "GET", "/api/inbox", nil, owner); r.body["prefs"].(map[string]any)["threshold"].(float64) != 0.85 {
		t.Fatalf("prefs after refused values: %s", r.raw)
	}
	// Auto-apply only: the threshold is kept.
	if r := gpuCall(t, app, "POST", "/api/inbox/prefs", map[string]any{"auto_apply": false}, owner); r.code != 200 ||
		r.body["prefs"].(map[string]any)["threshold"].(float64) != 0.85 {
		t.Fatalf("auto only: %d %s", r.code, r.raw)
	}
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{Threshold: 0.4}); err != nil {
		t.Fatal(err)
	}
	if p, _ := app.Org.GetInboxPrefs(ctx, ownerID); p.Threshold != 0.4 {
		t.Fatalf("0.4 read back as %v", p.Threshold)
	}
}

// The triage sees the person's sessions; a proposed session must be theirs,
// in that project and open, else it is dropped.  Accepting sends the item
// into the session; a resting session is continued.
func TestInboxProposeAndDeliverToSession(t *testing.T) {
	app, projectID := inboxTestApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	owner := sessionCookie(app, "owner")
	mine := inboxFakeSession(t, app, projectID, "owner", "SandBox")
	other := inboxFakeSession(t, app, projectID, "ana", "Ana's work")
	closed := inboxFakeSession(t, app, projectID, "owner", "Old")
	if _, err := app.Sessions.Close(closed.ID); err != nil {
		t.Fatal(err)
	}

	secret, _ := newInboxToken(t, app, "owner", nil)
	push := func(title string) string {
		return pushItem(t, app, secret, map[string]any{"title": title, "body": "Details for " + title}).body["id"].(string)
	}
	a, b, c, d := push("Fix the loader"), push("Ana's thing"), push("Old thing"), push("Bogus")
	var listed string
	fakeTriage(t, func(req chat.ScheduledRequest) []any {
		for _, tool := range req.Extra {
			if tool.Name == "list_projects" {
				out, _ := tool.Run(pyjson.NewObject())
				listed = string(pyjson.Dumps(out))
			}
		}
		return []any{
			filing(a, "project", projectID, "session", mine.ID, "confidence", 0.7),
			filing(b, "project", projectID, "session", other.ID, "confidence", 0.7),
			filing(c, "project", projectID, "session", closed.ID, "confidence", 0.7),
			filing(d, "project", projectID, "session", "s_doesnotexist1", "confidence", 0.7),
		}
	})
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{Threshold: 0.85}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listed, mine.ID) || strings.Contains(listed, other.ID) || strings.Contains(listed, closed.ID) ||
		!strings.Contains(listed, "can_start_session") {
		t.Fatalf("list_projects sessions: %s", listed)
	}
	if p := inboxProposal(t, app, ownerID, a); pyjson.Str(p.Value("session")) != mine.ID || pyjson.Str(p.Value("session_title")) != "SandBox" ||
		pyjson.Str(p.Value("session_platform")) != "claude" {
		t.Fatalf("own session not proposed: %s", pyjson.Dumps(p))
	}
	for _, id := range []string{b, c, d} {
		if p := inboxProposal(t, app, ownerID, id); p == nil || pyjson.Str(p.Value("session")) != "" {
			t.Fatalf("invalid session kept for %s: %s", id, pyjson.Dumps(p))
		}
	}
	// GET /api/inbox lists the person's own sessions only.
	list := gpuCall(t, app, "GET", "/api/inbox", nil, owner)
	if !strings.Contains(list.raw, mine.ID) || strings.Contains(list.raw, `"id":"`+other.ID) {
		t.Fatalf("sessions in GET: %s", list.raw)
	}

	// Explicitly choosing another person's session is refused.
	if r := gpuCall(t, app, "POST", "/api/inbox/items/"+b+"/accept", map[string]any{"session": other.ID}, owner); r.code != 400 || r.errCode() != "INBOX_SESSION_INVALID" {
		t.Fatalf("other's session: %d %s", r.code, r.raw)
	}

	// Accept: the running session gets the item at once (it rests between turns).
	acc := gpuCall(t, app, "POST", "/api/inbox/items/"+a+"/accept", map[string]any{}, owner)
	if acc.code != 200 {
		t.Fatalf("accept: %d %s", acc.code, acc.raw)
	}
	uid := acc.body["unit"].(map[string]any)["uid"].(string)
	item := acc.body["item"].(map[string]any)
	dl, _ := item["delivery"].(map[string]any)
	if dl == nil || dl["mode"] != "session" || dl["session"] != mine.ID || dl["how"] != "steer" || (dl["status"] != "sent" && dl["status"] != "queued") {
		t.Fatalf("delivery: %v", item)
	}
	waitUntil(t, "the item in the session", func() bool {
		return strings.Contains(stdoutOf(t, app, mine.ID), "echo: New from the ARK Inbox: "+uid+" Fix the loader")
	})

	// A stopped session is continued with a new turn.
	waitUntil(t, "rest", func() bool { return app.Sessions.MetaValue(mine, "turn_state") == "waiting" })
	if _, err := app.Sessions.StopByUser(mine.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "stopped", func() bool { return !app.Sessions.IsActive(mine) })
	acc = gpuCall(t, app, "POST", "/api/inbox/items/"+d+"/accept", map[string]any{"session": mine.ID}, owner)
	if acc.code != 200 {
		t.Fatalf("accept 2: %d %s", acc.code, acc.raw)
	}
	uid2 := acc.body["unit"].(map[string]any)["uid"].(string)
	if dl := inboxDeliveryOf(t, app, ownerID, d); pyjson.Str(dl.Value("how")) != "continue" || pyjson.Str(dl.Value("status")) != "sent" {
		t.Fatalf("continue delivery: %s", pyjson.Dumps(dl))
	}
	waitUntil(t, "the second item in the session", func() bool {
		return strings.Contains(stdoutOf(t, app, mine.ID), "echo: New from the ARK Inbox: "+uid2)
	})
}

// Automatic filing above the threshold delivers to the session; below it
// nothing is filed or sent; a word-match proposal is never applied.
func TestInboxAutoApplyDelivers(t *testing.T) {
	app, projectID := inboxTestApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	mine := inboxFakeSession(t, app, projectID, "owner", "SandBox")
	secret, _ := newInboxToken(t, app, "owner", nil)
	sure := pushItem(t, app, secret, map[string]any{"title": "Sure thing"}).body["id"].(string)
	unsure := pushItem(t, app, secret, map[string]any{"title": "Unsure thing"}).body["id"].(string)
	fresh := pushItem(t, app, secret, map[string]any{"title": "Needs a new session"}).body["id"].(string)
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{
			filing(sure, "project", projectID, "session", mine.ID, "confidence", 0.9),
			filing(unsure, "project", projectID, "session", mine.ID, "confidence", 0.6),
			filing(fresh, "project", projectID, "session", "new", "provider", "claude", "confidence", 0.95),
		}
	})
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{AutoApply: true, Threshold: 0.8}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	row, _, _ := app.Org.InboxItem(ctx, ownerID, sure)
	if row.Str("status") != "filed" || row.Str("decided_by") != "assistant:inbox" {
		t.Fatalf("sure: %s", row.Str("status"))
	}
	if dl := inboxDeliveryOf(t, app, ownerID, sure); pyjson.Str(dl.Value("session")) != mine.ID || pyjson.Str(dl.Value("how")) != "steer" {
		t.Fatalf("sure delivery: %s", pyjson.Dumps(dl))
	}
	waitUntil(t, "auto-filed item in the session", func() bool {
		return strings.Contains(stdoutOf(t, app, mine.ID), "echo: New from the ARK Inbox: "+row.Str("filed_uid"))
	})
	if row, _, _ := app.Org.InboxItem(ctx, ownerID, unsure); row.Str("status") != "proposed" || row.Str("delivery_json") != "" {
		t.Fatalf("unsure was applied: %s %s", row.Str("status"), row.Str("delivery_json"))
	}
	if strings.Contains(stdoutOf(t, app, mine.ID), "Unsure thing") {
		t.Fatal("an item below the threshold reached the session")
	}
	// Automatic filing does not start sessions, and leaves no message to
	// all of the person's agents either.
	before := app.Sessions.Count()
	if r, _, _ := app.Org.InboxItem(ctx, ownerID, fresh); r.Str("status") != "proposed" || r.Str("delivery_json") != "" {
		t.Fatalf("new session filed automatically: %s", r.Str("status"))
	}
	if app.Sessions.Count() != before {
		t.Fatal("automatic filing started a session")
	}

	// A word-match proposal (no model) is never applied or sent.
	private := t.TempDir()
	if err := os.WriteFile(private+"/assistant.json", []byte(`{"api_key": ""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_PRIVATE_DIR", private)
	old := inboxRunner
	inboxRunner = nil
	t.Cleanup(func() { inboxRunner = old })
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{AutoApply: true, Threshold: 0.4}); err != nil {
		t.Fatal(err)
	}
	h := pushItem(t, app, secret, map[string]any{"title": "Team heuristic"}).body["id"].(string)
	if _, err := app.triageInbox(ctx, ownerID, []string{h}, ""); err != nil {
		t.Fatal(err)
	}
	p := inboxProposal(t, app, ownerID, h)
	if pyjson.Str(p.Value("by")) != "heuristic" || p.Value("session") != "" {
		t.Fatalf("heuristic proposal: %s", pyjson.Dumps(p))
	}
	if row, _, _ := app.Org.InboxItem(ctx, ownerID, h); row.Str("status") != "proposed" || row.Str("delivery_json") != "" {
		t.Fatalf("heuristic applied: %s", row.Str("status"))
	}
}

// A person who may not write the project gets no sessions and cannot file
// or deliver there; another person's sessions are never offered.
func TestInboxSessionPermissions(t *testing.T) {
	app, projectID := inboxTestApp(t)
	ctx := context.Background()
	ownerSess := inboxFakeSession(t, app, projectID, "owner", "Owner's")
	if got := app.inboxSessionsFor(ctx, "ana", projectID); len(got) != 0 {
		t.Fatalf("ana sees sessions: %v", got)
	}
	if _, ok := app.inboxFindSession(ctx, "ana", projectID, ownerSess.ID); ok {
		t.Fatal("ana may use the owner's session")
	}
	// ana has read access only: the project is not a filing target, no launch.
	if app.inboxCanLaunch(ctx, "ana", projectID, []string{"claude"}) {
		t.Fatal("a reader may launch sessions")
	}
	ana := sessionCookie(app, "ana")
	r := gpuCall(t, app, "POST", "/api/inbox", map[string]any{"title": "x"}, ana)
	id := r.body["item"].(map[string]any)["id"].(string)
	if a := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/accept", map[string]any{"project": projectID, "session": ownerSess.ID}, ana); a.code != 403 {
		t.Fatalf("reader filed into the project: %d %s", a.code, a.raw)
	}
	if strings.Contains(stdoutOf(t, app, ownerSess.ID), "New from the ARK Inbox") {
		t.Fatal("delivered for a reader")
	}
}

// A manual accept with "new" starts a session for the unit.
func TestInboxAcceptStartsNewSession(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectID := inboxTestApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	_ = inboxFakeSession(t, app, projectID, "owner", "Existing") // sets the fake provider
	owner := sessionCookie(app, "owner")
	// A new session needs an account: personal -> project, never the server (D-0390).
	if r := gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{"label": "Mine", "harness": "claude",
		"method": "api_key", "api_key": "sk-ant-owner-0123456789", "set_default": true}, owner); r.code != 200 {
		t.Fatalf("personal account: %d %s", r.code, r.raw)
	}
	secret, _ := newInboxToken(t, app, "owner", nil)
	id := pushItem(t, app, secret, map[string]any{"title": "Start fresh"}).body["id"].(string)
	before := app.Sessions.Count()
	acc := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/accept", map[string]any{"project": projectID, "session": "new"}, owner)
	if acc.code != 200 {
		t.Fatalf("accept: %d %s", acc.code, acc.raw)
	}
	dl := inboxDeliveryOf(t, app, ownerID, id)
	sid := pyjson.Str(dl.Value("session"))
	if pyjson.Str(dl.Value("how")) != "start" || pyjson.Str(dl.Value("status")) != "sent" || sid == "" || app.Sessions.Count() != before+1 {
		t.Fatalf("new session: %s", pyjson.Dumps(dl))
	}
	s, err := app.Sessions.Get(sid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = app.Sessions.Close(sid)
		waitUntil(t, "new session ended", func() bool { return !app.Sessions.IsActive(s) })
	})
	uid := acc.body["unit"].(map[string]any)["uid"].(string)
	if app.Sessions.MetaValue(s, "task_ref") != uid || app.Sessions.ProjectID(s) != projectID {
		t.Fatalf("new session task %v project %v", app.Sessions.MetaValue(s, "task_ref"), app.Sessions.ProjectID(s))
	}
}

// Regression (2026-12-01): a filed Inbox item reached every session of the
// person in the project ("new task … assigned to you" woke them all).  It
// goes to the chosen session only; with none chosen to no session; another
// session that worked on the parent is not woken by the filing, but still
// by a person's comment on the parent.
func TestInboxFilingReachesOnlyTheChosenSession(t *testing.T) {
	app, projectID := inboxTestApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	owner := sessionCookie(app, "owner")
	target := inboxFakeSession(t, app, projectID, "owner", "Target")
	bystander := inboxFakeSession(t, app, projectID, "owner", "Bystander")

	// The bystander session wrote the parent.
	p := app.inboxOpenProject(ctx, projectID)
	if p == nil {
		t.Fatal("project")
	}
	agentCtx := store.WithActivitySession(ctx, func() (string, string) { return bystander.ID, "token" })
	parent, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject("type", "task", "title", "Parent topic"), "agent:owner", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	parentUID := pyjson.Str(parent.Value("uid"))

	n := &sessionnudge.Nudger{D: app.NudgeDeps()}
	n.Tick(ctx) // first sight: the feed starts now

	secret, _ := newInboxToken(t, app, "owner", nil)
	push := func(title string) string {
		return pushItem(t, app, secret, map[string]any{"title": title, "source": "infohub"}).body["id"].(string)
	}
	chosen, nobody := push("For the target"), push("For nobody")
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{
			filing(chosen, "project", projectID, "parent", parentUID, "type", "task", "session", target.ID, "confidence", 0.7),
			filing(nobody, "project", projectID, "parent", parentUID, "type", "task", "confidence", 0.7),
		}
	})
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{Threshold: 0.85}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	accept := func(id string) string {
		acc := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/accept", map[string]any{}, owner)
		if acc.code != 200 {
			t.Fatalf("accept %s: %d %s", id, acc.code, acc.raw)
		}
		return acc.body["unit"].(map[string]any)["uid"].(string)
	}
	uid1 := accept(chosen)
	waitUntil(t, "the item in the chosen session", func() bool {
		return strings.Contains(stdoutOf(t, app, target.ID), "echo: New from the ARK Inbox: "+uid1)
	})
	uid2 := accept(nobody)
	if dl := inboxDeliveryOf(t, app, ownerID, nobody); pyjson.Str(dl.Value("mode")) != "none" || dl.Has("message") {
		t.Fatalf("no session chosen: %s", pyjson.Dumps(dl))
	}
	waitUntil(t, "rest", func() bool {
		return app.Sessions.MetaValue(target, "turn_state") == "waiting" && app.Sessions.MetaValue(bystander, "turn_state") == "waiting"
	})
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("the filing woke sessions: %v", got)
	}
	for _, uid := range []string{uid1, uid2} {
		if strings.Contains(stdoutOf(t, app, bystander.ID), uid) {
			t.Fatalf("%s reached the bystander session", uid)
		}
	}
	if strings.Contains(stdoutOf(t, app, target.ID), uid2) {
		t.Fatal("the item without a session reached a session")
	}

	// A person's comment on the parent still wakes the session that wrote it.
	h := mergeHeaders(owner, map[string]string{"X-ARK-Project": projectID})
	if r := gpuCall(t, app, "POST", "/api/units/"+parentUID+"/comments", map[string]any{"body": "please look again"}, h); r.code != 200 {
		t.Fatalf("comment: %d %s", r.code, r.raw)
	}
	if got := n.Tick(ctx); len(got) != 1 || got[0] != bystander.ID {
		t.Fatalf("the parent's writer not woken by a comment: %v", got)
	}
}
