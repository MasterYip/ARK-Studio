// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestRecheckWaiting(t *testing.T) {
	m := &Manager{sessions: map[string]*Session{}}
	add := func(id string, te *pyjson.Object) *Session {
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		s := &Session{ID: id, Folder: dir, Meta: pyjson.NewObject("turn_end", te), m: m}
		m.sessions[id] = s
		m.order = append(m.order, id)
		return s
	}
	te := func(at, outcome string) *pyjson.Object {
		return pyjson.NewObject("at", at, "outcome", outcome, "reason", "")
	}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	asks := add("s_ask", te("2026-11-28T06:00:00+00:00", "done"))
	plain := add("s_plain", te("2026-11-28T06:00:00+00:00", "done"))
	old := add("s_old", te("2026-10-01T06:00:00+00:00", "done"))
	errored := add("s_err", te("2026-11-28T06:00:00+00:00", "error"))
	answers := map[string]string{
		"s_ask":   "Folders are cleaned up.\n\n**Still open:** T-0057: merge the duplicate folder? Recova: add the recovery arm to line A?",
		"s_plain": "Deployed; all tests pass.",
		"s_old":   "**Still open:** keep the cache?",
		"s_err":   "**Still open:** keep the cache?",
	}
	reads := 0
	read := func(id string) string { reads++; return answers[id] }
	if n := m.recheckWaiting(14*24*time.Hour, now, read); n != 1 {
		t.Fatalf("changed %d, want 1", n)
	}
	got := asks.Meta.Value("turn_end").(*pyjson.Object)
	if got.Value("outcome") != "waiting" || got.Value("at") != "2026-11-28T06:00:00+00:00" || len(got.Value("questions").([]any)) != 2 {
		t.Errorf("asking session: %v", got)
	}
	if v := plain.Meta.Value("turn_end").(*pyjson.Object); v.Value("outcome") != "done" || v.Value("checked") != true {
		t.Errorf("plain session: %v", v)
	}
	if v := old.Meta.Value("turn_end").(*pyjson.Object); v.Value("outcome") != "done" || v.Has("checked") {
		t.Errorf("old session: %v", v)
	}
	if v := errored.Meta.Value("turn_end").(*pyjson.Object); v.Value("outcome") != "error" {
		t.Errorf("errored session: %v", v)
	}
	if reads != 2 {
		t.Errorf("read %d answers, want 2", reads)
	}
	// Once per session: the second pass reads nothing.
	reads = 0
	if n := m.recheckWaiting(14*24*time.Hour, now, read); n != 0 || reads != 0 {
		t.Errorf("second pass: changed %d, read %d", n, reads)
	}
}

func TestManagerLastAssistantTextStopsAtUserBoundary(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := makeTestSession(t, m, "s_recheckbound01", map[string]any{"platform": "opencode"})
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.appendEvent(s, "stdout", `{"type":"result","subtype":"success","result":"Old Claude reply. Should I proceed?"}`, "")
	m.appendEvent(s, "stdout", "› 继续", "input")
	m.appendEvent(s, "stdout", `{"type":"step_start","timestamp":1765620000100,"sessionID":"ses_1","part":{"id":"p1","type":"step-start"}}`, "")
	m.appendEvent(s, "stdout", `{"type":"tool_use","timestamp":1765620000200,"sessionID":"ses_1","part":{"id":"c1","tool":"bash","type":"tool","state":{"status":"completed","output":"ok"}}}`, "")
	m.appendEvent(s, "stdout", `{"type":"step_finish","timestamp":1765620000300,"sessionID":"ses_1","part":{"id":"p2","type":"step-finish","reason":"stop"}}`, "")

	if got := m.lastAssistantText(s.ID); got != "" {
		t.Fatalf("Manager.lastAssistantText = %q, want empty when newest turn has no assistant message", got)
	}
}
