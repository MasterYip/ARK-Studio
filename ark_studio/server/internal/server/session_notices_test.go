// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: GET/POST /api/agent-sessions/notices (session_notices.go,
// sessions/finish.go, org/sessionseen.go) and the finish items of the phone
// feed (notifications.go).

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
)

type noticesReply struct {
	Items []struct {
		ID, Title, Outcome, At, Reason string
	} `json:"items"`
	Done   int             `json:"done"`
	Errors int             `json:"errors"`
	Prefs  map[string]bool `json:"prefs"`
}

func TestUnseenFinishes(t *testing.T) {
	f := func(id, owner, outcome, at string) sessions.Finish {
		return sessions.Finish{ID: id, Owner: owner, ProjectID: "p1", Outcome: outcome, At: at, Main: true}
	}
	busy := f("s_busy0001", "ana", "done", "2026-11-26T10:00:00Z")
	busy.Busy = true
	child := f("s_child001", "ana", "done", "2026-11-26T10:00:00Z")
	child.Main = false
	closed := f("s_closed01", "ana", "done", "2026-11-26T10:00:00Z")
	closed.Closed = true
	other := f("s_other001", "ana", "done", "2026-11-26T10:00:00Z")
	other.ProjectID = "p2"
	all := []sessions.Finish{
		f("s_done0001", "ana", "done", "2026-11-26T10:00:00Z"),
		f("s_fail0001", "human:web:ana", "error", "2026-11-26T10:01:00Z"),
		f("s_seen0001", "ana", "done", "2026-11-26T09:00:00Z"),
		f("s_again001", "ana", "done", "2026-11-26T11:00:00Z"),
		f("s_bobs0001", "bob", "done", "2026-11-26T10:00:00Z"),
		f("s_none0001", "ana", "", ""),
		busy, child, closed, other,
	}
	seen := map[string]string{"s_seen0001": "2026-11-26T09:00:00Z", "s_again001": "2026-11-26T10:30:00Z"}
	got := unseenFinishes(all, "p1", "ana", true, seen)
	ids := []string{}
	for _, x := range got {
		ids = append(ids, x.ID)
	}
	want := []string{"s_again001", "s_fail0001", "s_done0001"} // newest first
	if len(ids) != len(want) {
		t.Fatalf("unseen: %v", ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("unseen: %v want %v", ids, want)
		}
	}
	// Without sign-in every session counts; all projects with "".
	if n := len(unseenFinishes(all, "", "", false, nil)); n != 6 {
		t.Errorf("no auth, all projects: %d", n)
	}
}

func TestSessionNoticesPerUser(t *testing.T) {
	app, team := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })
	at := func(d time.Duration) string { return clock.Format(now.Add(d)) }
	in := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = team
		return h
	}
	root := filepath.Join(filepath.Dir(app.Root), "sessions")
	project := map[string]any{"id": team, "name": "Team"}
	turnEnd := func(outcome, when, reason string) map[string]any {
		return map[string]any{"at": when, "outcome": outcome, "reason": reason}
	}
	writeSession(t, root, "s_ownerdone1", map[string]any{"title": "WM-HOI", "actor": "owner", "project": project,
		"status": "stopped", "exit_code": 0, "ended_at": at(-time.Minute), "turn_end": turnEnd("done", at(-time.Minute), "")})
	writeSession(t, root, "s_ownerfail1", map[string]any{"title": "SandBox", "actor": "owner", "project": project,
		"status": "errored", "ended_at": at(-2 * time.Minute), "error": "process exited with code 1",
		"turn_end": turnEnd("error", at(-2*time.Minute), "API Error: 529 overloaded")})
	writeSession(t, root, "s_anadone001", map[string]any{"title": "Hers", "actor": "ana", "project": project,
		"status": "stopped", "exit_code": 0, "ended_at": at(-time.Minute), "turn_end": turnEnd("done", at(-time.Minute), "")})
	// A session an agent started: not the main conversation.
	writeSession(t, root, "s_ownerchild", map[string]any{"title": "Helper", "actor": "owner", "project": project,
		"parent_id": "s_ownerdone1", "relation": "", "status": "stopped", "exit_code": 0, "ended_at": at(-time.Minute),
		"turn_end": turnEnd("done", at(-time.Minute), "")})
	mgr, err := sessions.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	read := func(user string) noticesReply {
		t.Helper()
		r := gpuCall(t, app, "GET", sessionNoticesPath, nil, in(user))
		if r.code != 200 {
			t.Fatalf("notices %s: %d %s", user, r.code, r.raw)
		}
		var out noticesReply
		if err := json.Unmarshal([]byte(r.raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	post := func(user string, body map[string]any) noticesReply {
		t.Helper()
		r := gpuCall(t, app, "POST", sessionNoticesPath, body, in(user))
		if r.code != 200 {
			t.Fatalf("post notices %s: %d %s", user, r.code, r.raw)
		}
		var out noticesReply
		if err := json.Unmarshal([]byte(r.raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// By default done_unread and show_done_unread are off so finished sessions do not create ghost unread counts.
	o0 := read("owner")
	if o0.Done != 0 || o0.Errors != 1 || len(o0.Items) != 1 || o0.Items[0].Reason != "API Error: 529 overloaded" ||
		!o0.Prefs["done"] || !o0.Prefs["error"] || o0.Prefs["done_unread"] || o0.Prefs["show_done_unread"] {
		t.Fatalf("owner default notices (done_unread off): %+v", o0)
	}
	// Turning on show_done_unread automatically enables done_unread as well.
	o := post("owner", map[string]any{"prefs": map[string]any{"show_done_unread": true}})
	if o.Done != 1 || o.Errors != 1 || len(o.Items) != 2 || o.Items[0].ID != "s_ownerdone1" ||
		o.Items[1].Reason != "API Error: 529 overloaded" || !o.Prefs["done"] || !o.Prefs["error"] ||
		!o.Prefs["done_unread"] || !o.Prefs["show_done_unread"] {
		t.Fatalf("owner notices (done_unread+show_done_unread on): %+v", o)
	}
	a := post("ana", map[string]any{"prefs": map[string]any{"done_unread": true}})
	if a.Done != 1 || a.Errors != 0 || a.Items[0].ID != "s_anadone001" || !a.Prefs["done_unread"] || a.Prefs["show_done_unread"] {
		t.Fatalf("ana notices: %+v", a)
	}

	// The phone feed: the owner's finishes after the grace, with the reason.
	if f := readFeed(t, app, "", sessionCookie(app, "owner")); kinds(f.Items)["session_done"] != 1 || kinds(f.Items)["session_error"] != 1 {
		t.Fatalf("owner feed: %+v", f.Items)
	}

	// The owner opens WM-HOI: seen for the owner only.
	o = post("owner", map[string]any{"seen": []any{"s_ownerdone1"}})
	if o.Done != 0 || o.Errors != 1 {
		t.Fatalf("after seen: %+v", o)
	}
	if a := read("ana"); a.Done != 1 {
		t.Fatalf("ana is not affected: %+v", a)
	}
	// ana may not mark the owner's session (not hers to see).
	if r := gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"seen": []any{"s_ownerfail1"}}, in("ana")); r.code == 200 {
		t.Errorf("ana marked the owner's session: %s", r.raw)
	}
	if o := read("owner"); o.Errors != 1 {
		t.Fatalf("owner's error after ana's attempt: %+v", o)
	}
	f := readFeed(t, app, "", sessionCookie(app, "owner"))
	if k := kinds(f.Items); k["session_done"] != 0 || k["session_error"] != 1 {
		t.Fatalf("feed after seen: %+v", f.Items)
	}
	for _, it := range f.Items {
		if it.Kind == "session_error" && (it.Title != "SandBox" || it.Body != "API Error: 529 overloaded" || it.Link["ref"] != "s_ownerfail1") {
			t.Errorf("error item: %+v", it)
		}
	}

	// A later finish of a seen session is new again.
	writeSession(t, root, "s_ownerdone1", map[string]any{"title": "WM-HOI", "actor": "owner", "project": project,
		"status": "stopped", "exit_code": 0, "ended_at": at(time.Minute), "turn_end": turnEnd("done", at(time.Minute), "")})
	if mgr, err = sessions.Open(root); err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr
	if o := read("owner"); o.Done != 1 {
		t.Fatalf("a new finish: %+v", o)
	}
	// Within the grace the phone does not hear of it (the browser may be on it).
	pinned = now.Add(time.Minute + 5*time.Second)
	if k := kinds(readFeed(t, app, "", sessionCookie(app, "owner")).Items); k["session_done"] != 0 {
		t.Fatalf("within the grace: %v", k)
	}
	pinned = now.Add(2 * time.Minute)

	// The switches: per person, saved on the server; they mute the feed, not the bubbles.
	o = post("owner", map[string]any{"prefs": map[string]any{"done": false}})
	if o.Prefs["done"] || !o.Prefs["error"] || o.Done != 1 {
		t.Fatalf("prefs: %+v", o)
	}
	if a := read("ana"); !a.Prefs["done"] {
		t.Fatalf("ana's switches: %+v", a.Prefs)
	}
	if k := kinds(readFeed(t, app, "", sessionCookie(app, "owner")).Items); k["session_done"] != 0 || k["session_error"] != 1 {
		t.Fatalf("done switched off: %v", k)
	}
	post("owner", map[string]any{"prefs": map[string]any{"error": false}})
	if k := kinds(readFeed(t, app, "", sessionCookie(app, "owner")).Items); k["session_error"] != 0 {
		t.Fatalf("error switched off: %v", k)
	}
	if r := gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"seen": "s_x"}, in("owner")); r.code != 400 {
		t.Errorf("bad seen: %d %s", r.code, r.raw)
	}
}

// A turn that ended cleanly but asks the person something (sessions/
// waiting.go): counted as waiting, with its questions and the decision
// units it names; its own switch mutes the phone item.
func TestSessionNoticesWaiting(t *testing.T) {
	app, team := authDesktopApp(t)
	now := time.Now().UTC().Truncate(time.Second)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })
	h := sessionCookie(app, "owner")
	h["X-ARK-Project"] = team
	r := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "decision", "title": "Release 2.1.10?",
		"status": "open"}, h), "create decision")
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	root := filepath.Join(filepath.Dir(app.Root), "sessions")
	at := clock.Format(now.Add(-time.Minute))
	// 1. A regex-fallback waiting turn whose decision is already open on Home
	// Needs you is suppressed so Home and phone feeds never duplicate it (T-0477).
	writeSession(t, root, "s_covered1", map[string]any{"title": "Covered", "actor": "owner",
		"project": map[string]any{"id": team, "name": "Team"}, "status": "stopped", "exit_code": 0, "ended_at": at,
		"turn_end": map[string]any{"at": at, "outcome": "waiting", "inspected_by": "regex_fallback",
			"reason": "should I release 2.1.10?", "questions": []any{"should I release 2.1.10?"},
			"decisions": []any{uid}}})
	// 2. A waiting turn with uncovered direct chat questions (confirmed by
	// assistant, or with no open Home Needs-you card) is surfaced and respects
	// the waiting notification switch.
	writeSession(t, root, "s_ownerwait1", map[string]any{"title": "WM-HOI", "actor": "owner",
		"project": map[string]any{"id": team, "name": "Team"}, "status": "stopped", "exit_code": 0, "ended_at": at,
		"turn_end": map[string]any{"at": at, "outcome": "waiting", "inspected_by": "assistant",
			"reason":    "should I release 2.1.10?",
			"questions": []any{"should I release 2.1.10?", "merge the duplicate folder?"},
			"decisions": []any{uid, "D-9999"}}})
	mgr, err := sessions.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr
	read := func() map[string]any {
		t.Helper()
		return mustOK(t, gpuCall(t, app, "GET", sessionNoticesPath, nil, h), "notices").body
	}
	got := read()
	items := got["items"].([]any)
	if got["waiting"] != float64(1) || got["done"] != float64(0) || len(items) != 1 {
		t.Fatalf("notices: %v", got)
	}
	item := items[0].(map[string]any)
	ds := item["decisions"].([]any)
	if item["outcome"] != "waiting" || len(item["questions"].([]any)) != 2 || len(ds) != 1 ||
		ds[0].(map[string]any)["uid"] != uid || ds[0].(map[string]any)["open"] != true {
		t.Fatalf("waiting item: %v", item)
	}
	if prefs := got["prefs"].(map[string]any); prefs["waiting"] != true {
		t.Fatalf("prefs: %v", prefs)
	}
	// The phone: high priority, the first question.
	f := readFeed(t, app, "", sessionCookie(app, "owner"))
	found := false
	for _, it := range f.Items {
		if it.Kind == "session_waiting" {
			found = it.Body == "等你回复：should I release 2.1.10?" && it.Title == "WM-HOI"
		}
	}
	if !found {
		t.Fatalf("feed: %+v", f.Items)
	}
	// Its own switch, per person.
	mustOK(t, gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"prefs": map[string]any{"waiting": false}}, h), "prefs")
	if k := kinds(readFeed(t, app, "", sessionCookie(app, "owner")).Items); k["session_waiting"] != 0 {
		t.Fatalf("waiting switched off: %v", k)
	}
	if got := read(); got["prefs"].(map[string]any)["waiting"] != false || got["prefs"].(map[string]any)["done"] != true {
		t.Fatalf("prefs after: %v", got["prefs"])
	}
	// Marked handled: gone.
	mustOK(t, gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"seen": []any{"s_ownerwait1"}}, h), "seen")
	if got := read(); got["waiting"] != float64(0) {
		t.Fatalf("after seen: %v", got)
	}
}

// Settings › Personal › Session alerts load and save for an account that
// has no project yet; the list is empty.
func TestSessionNoticesWithoutProject(t *testing.T) {
	app, _ := authDesktopApp(t)
	ctx := context.Background()
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "nia",
		"password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	h := sessionCookie(app, "nia")
	r := gpuCall(t, app, "GET", sessionNoticesPath, nil, h)
	if r.code != 200 {
		t.Fatalf("no project: %d %s", r.code, r.raw)
	}
	var out noticesReply
	if err := json.Unmarshal([]byte(r.raw), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 0 || !out.Prefs["done"] {
		t.Fatalf("no project: %+v", out)
	}
	r = gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"prefs": map[string]any{"waiting": false}}, h)
	if r.code != 200 {
		t.Fatalf("save without project: %d %s", r.code, r.raw)
	}
	if err := json.Unmarshal([]byte(r.raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Prefs["waiting"] || !out.Prefs["done"] {
		t.Fatalf("saved: %+v", out.Prefs)
	}
	// Signed out: still refused.
	if r := gpuCall(t, app, "GET", sessionNoticesPath, nil, nil); r.code == 200 {
		t.Fatalf("signed out: %s", r.raw)
	}
}
