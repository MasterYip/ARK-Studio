// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// "Run with agent" can hand a task to one of the person's open sessions:
// the list is theirs only and ranks the session on the task's line first;
// sending steers a running session or continues a stopped one, and the
// hand-off is recorded on the task.  Other people's sessions and readers
// are refused.
func TestTaskHandoff(t *testing.T) {
	t.Parallel()
	app, projectID := inboxTestApp(t)
	h := mergeHeaders(sessionCookie(app, "owner"), map[string]string{"X-ARK-Project": projectID, "Origin": "http://127.0.0.1:8765"})
	mk := func(title string, tags []any) string {
		r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": title, "tags": tags}, h)
		uid, _ := r.body["unit"].(map[string]any)["uid"].(string)
		if uid == "" {
			t.Fatalf("unit: %d %s", r.code, r.raw)
		}
		return uid
	}
	other := mk("Loader rewrite", []any{"branch:loader"})
	task := mk("Fix the loader crash", []any{"branch:loader"})
	onLine := inboxFakeSession(t, app, projectID, "owner", "Loader work")
	app.Sessions.SetMeta(onLine, "task_ref", other) // works on the loader line
	recent := inboxFakeSession(t, app, projectID, "owner", "SandBox")
	anas := inboxFakeSession(t, app, projectID, "ana", "Ana's")

	list := gpuCall(t, app, "GET", "/api/task-handoff?unit="+task, nil, h)
	if list.code != 200 {
		t.Fatalf("list: %d %s", list.code, list.raw)
	}
	got := list.body["sessions"].([]any)
	if len(got) != 2 || strings.Contains(list.raw, anas.ID) {
		t.Fatalf("sessions: %s", list.raw)
	}
	first := got[0].(map[string]any)
	if first["id"] != onLine.ID || first["match"] != "line" || first["suggested"] != true || got[1].(map[string]any)["id"] != recent.ID {
		t.Fatalf("ranking: %s", list.raw)
	}

	// Another person's session, an unknown one: refused.
	if r := gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{"unit": task, "session": anas.ID}, h); r.code != 404 || r.errCode() != "HANDOFF_SESSION_INVALID" {
		t.Fatalf("ana's session: %d %s", r.code, r.raw)
	}
	// A reader cannot hand off.
	ana := mergeHeaders(sessionCookie(app, "ana"), map[string]string{"X-ARK-Project": projectID, "Origin": "http://127.0.0.1:8765"})
	if r := gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{"unit": task, "session": anas.ID}, ana); r.code != 403 {
		t.Fatalf("reader: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/task-handoff?unit="+task, nil, ana); r.code != 403 {
		t.Fatalf("reader list: %d %s", r.code, r.raw)
	}

	// The running session gets the task.
	r := gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{"unit": task, "session": recent.ID}, h)
	ho, _ := r.body["handoff"].(map[string]any)
	if r.code != 200 || ho["how"] != "steer" || (ho["status"] != "sent" && ho["status"] != "queued") || ho["session_title"] != "SandBox" {
		t.Fatalf("handoff: %d %s", r.code, r.raw)
	}
	waitUntil(t, "the task in the session", func() bool {
		return strings.Contains(stdoutOf(t, app, recent.ID), "echo: Task from ARK: "+task+" Fix the loader crash")
	})
	if l, _ := app.Sessions.MetaValue(recent, "linked_units").([]any); len(l) != 1 || pyjson.Str(l[0]) != task {
		t.Fatalf("linked units: %v", l)
	}
	act := gpuCall(t, app, "GET", "/api/activity?limit=50", nil, h)
	if !strings.Contains(act.raw, "task.handoff") || !strings.Contains(act.raw, recent.ID) {
		t.Fatalf("activity: %s", act.raw)
	}

	// A stopped session is continued with a new turn.
	waitUntil(t, "rest", func() bool { return app.Sessions.MetaValue(onLine, "turn_state") == "waiting" })
	if _, err := app.Sessions.StopByUser(onLine.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "stopped", func() bool { return !app.Sessions.IsActive(onLine) })
	r = gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{"unit": task, "session": onLine.ID}, h)
	if ho, _ := r.body["handoff"].(map[string]any); r.code != 200 || ho["how"] != "continue" {
		t.Fatalf("continue: %d %s", r.code, r.raw)
	}
	waitUntil(t, "the task in the continued session", func() bool {
		return strings.Contains(stdoutOf(t, app, onLine.ID), "echo: Task from ARK: "+task)
	})
}

func TestTaskHandoffPreCreateAndAtomicIdea(t *testing.T) {
	t.Parallel()
	app, projectID := inboxTestApp(t)
	h := mergeHeaders(sessionCookie(app, "owner"), map[string]string{"X-ARK-Project": projectID, "Origin": "http://127.0.0.1:8765"})

	mk := func(typ, title string, tags []any) string {
		r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": typ, "title": title, "tags": tags}, h)
		uid, _ := r.body["unit"].(map[string]any)["uid"].(string)
		if uid == "" {
			t.Fatalf("unit: %d %s", r.code, r.raw)
		}
		return uid
	}
	uiTask := mk("task", "UI polish", []any{"branch:ui"})
	uiSess := inboxFakeSession(t, app, projectID, "owner", "UI Worker")
	app.Sessions.SetMeta(uiSess, "task_ref", uiTask)
	qSess := inboxFakeSession(t, app, projectID, "owner", "Sparse Retrieval Lab")
	stoppedSess := inboxFakeSession(t, app, projectID, "owner", "Resting Worker")
	closedSess := inboxFakeSession(t, app, projectID, "owner", "Closed Worker")

	waitUntil(t, "stoppedSess rest", func() bool { return app.Sessions.MetaValue(stoppedSess, "turn_state") == "waiting" })
	if _, err := app.Sessions.StopByUser(stoppedSess.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "stoppedSess stopped", func() bool { return !app.Sessions.IsActive(stoppedSess) })
	if _, err := app.Sessions.Close(closedSess.ID); err != nil {
		t.Fatal(err)
	}

	// Pre-create GET without unit: ranks branch:ui line match (3) > query match (2) > stopped (0),
	// includes manually stopped as resumable=true, excludes explicitly closed.
	list := gpuCall(t, app, "GET", "/api/task-handoff?tags=branch:ui&q=retrieval&include_stopped=1", nil, h)
	if list.code != 200 {
		t.Fatalf("pre-create list: %d %s", list.code, list.raw)
	}
	if list.body["unit"] != "" {
		t.Fatalf("expected empty unit for pre-create query, got %v", list.body["unit"])
	}
	if _, ok := list.body["default_launch"].(map[string]any); !ok {
		t.Fatalf("expected default_launch object, got %s", list.raw)
	}
	got := list.body["sessions"].([]any)
	if len(got) != 3 || strings.Contains(list.raw, closedSess.ID) {
		t.Fatalf("expected 3 sessions excluding closed, got %s", list.raw)
	}
	s0, s1, s2 := got[0].(map[string]any), got[1].(map[string]any), got[2].(map[string]any)
	if s0["id"] != uiSess.ID || s0["match"] != "line" || s0["suggested"] != true {
		t.Fatalf("expected uiSess first with line match, got %v", s0)
	}
	if s1["id"] != qSess.ID || s1["match"] != "query" {
		t.Fatalf("expected qSess second with query match, got %v", s1)
	}
	if s2["id"] != stoppedSess.ID || s2["resumable"] != true {
		t.Fatalf("expected stoppedSess third with resumable=true, got %v", s2)
	}

	// Atomic create + handoff for an idea with custom note and mode=now.
	r := gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{
		"create": map[string]any{
			"type":  "idea",
			"title": "Try hybrid cache",
			"body":  "Compare LRU vs S3-FIFO",
			"tags":  []any{"branch:ui"},
		},
		"session": uiSess.ID,
		"note":    "Focus on benchmarks first",
		"mode":    "now",
	}, h)
	if r.code != 200 {
		t.Fatalf("atomic idea handoff: %d %s", r.code, r.raw)
	}
	createdUnit, _ := r.body["unit"].(map[string]any)
	uid, _ := createdUnit["uid"].(string)
	if !strings.HasPrefix(uid, "I-") {
		t.Fatalf("expected created idea uid, got %s", r.raw)
	}
	ho, _ := r.body["handoff"].(map[string]any)
	if ho["uid"] != uid || ho["session"] != uiSess.ID {
		t.Fatalf("unexpected handoff payload: %s", r.raw)
	}
	waitUntil(t, "idea prompt and note delivered", func() bool {
		out := stdoutOf(t, app, uiSess.ID)
		return strings.Contains(out, "New idea from ARK: "+uid+" Try hybrid cache") &&
			strings.Contains(out, "Additional note: Focus on benchmarks first")
	})

	// Question with mode=queue enters steer_queue with status=queued and Question prompt.
	qUID := mk("question", "Why did latency double?", nil)
	r = gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{
		"unit":    qUID,
		"session": qSess.ID,
		"mode":    "queue",
	}, h)
	if r.code != 200 {
		t.Fatalf("question queue handoff: %d %s", r.code, r.raw)
	}
	if qho, _ := r.body["handoff"].(map[string]any); qho["status"] != "queued" {
		t.Fatalf("expected queued status for mode=queue, got %s", r.raw)
	}
	queueRaw, _ := app.Sessions.MetaValue(qSess, "steer_queue").([]any)
	foundQueuedQuestion := false
	for _, entry := range queueRaw {
		if obj, ok := entry.(*pyjson.Object); ok && strings.Contains(pyjson.Str(obj.Value("text")), "Question from ARK: "+qUID+" Why did latency double?") {
			foundQueuedQuestion = true
		}
	}
	if !foundQueuedQuestion {
		t.Fatalf("expected queued question prompt in steer_queue, got %v", queueRaw)
	}

	cUID := mk("claim", "Warm cache cuts p99 by 40%", nil)
	r = gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{
		"unit":    cUID,
		"session": qSess.ID,
	}, h)
	if r.code != 200 {
		t.Fatalf("claim handoff: %d %s", r.code, r.raw)
	}
	waitUntil(t, "claim prompt delivered", func() bool {
		return strings.Contains(stdoutOf(t, app, qSess.ID), "Node from ARK: "+cUID+" Warm cache cuts p99 by 40%")
	})

	// Validation: empty create.title, invalid mode, and bad session do not create units.
	if bad := gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{"create": map[string]any{"title": "  "}, "session": uiSess.ID}, h); bad.code != 400 || bad.errCode() != "HANDOFF_INVALID" {
		t.Fatalf("empty title: %d %s", bad.code, bad.raw)
	}
	if bad := gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{"unit": qUID, "session": uiSess.ID, "mode": "bogus"}, h); bad.code != 400 || bad.errCode() != "HANDOFF_INVALID" {
		t.Fatalf("invalid mode: %d %s", bad.code, bad.raw)
	}
	beforeUnits := gpuCall(t, app, "GET", "/api/units?limit=100", nil, h)
	beforeCount := len(beforeUnits.body["items"].([]any))
	if bad := gpuCall(t, app, "POST", "/api/task-handoff", map[string]any{
		"create":  map[string]any{"type": "idea", "title": "Should not exist"},
		"session": "s_20261211000000abcdef",
	}, h); bad.code != 404 || bad.errCode() != "HANDOFF_SESSION_INVALID" {
		t.Fatalf("invalid session on atomic create: %d %s", bad.code, bad.raw)
	}
	afterUnits := gpuCall(t, app, "GET", "/api/units?limit=100", nil, h)
	if len(afterUnits.body["items"].([]any)) != beforeCount {
		t.Fatalf("atomic create leaked orphan unit on invalid session")
	}
}
