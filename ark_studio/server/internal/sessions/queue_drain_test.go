// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// fakeTurn is an agent that runs one process per turn (like `codex exec`):
// it appends the last line of its prompt to ARK_FAKE_TURNS, waits for the
// file ARK_FAKE_GATE when that line says "slow", and exits 0.
func fakeTurn() {
	prompt := ""
	if len(os.Args) > 1 {
		prompt = os.Args[len(os.Args)-1]
	}
	last := fakeLastLine(prompt)
	if acct := os.Getenv("ARK_FAKE_ACCT"); acct != "" { // the model account (account_switch_test.go)
		last = strings.Fields(last + " x")[0] + "@" + acct
	}
	if f, err := os.OpenFile(os.Getenv("ARK_FAKE_TURNS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(last + "\n")
		_ = f.Close()
	}
	if strings.Contains(last, "slow") {
		for i := 0; i < 600; i++ {
			if _, err := os.Stat(os.Getenv("ARK_FAKE_GATE")); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	fmt.Println("done: " + last)
}

func turnManager(t *testing.T) (m *Manager, turns, gate string) {
	t.Helper()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Relay = false
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", "oneturn", "label", "One turn", "available", true,
		"command", []any{exe, "{prompt}"}, "prompt_mode", "arg", "followup", false)}
	dir := t.TempDir()
	turns, gate = filepath.Join(dir, "turns.txt"), filepath.Join(dir, "gate")
	t.Setenv("ARK_FAKE_TURN", "1")
	t.Setenv("ARK_FAKE_TURNS", turns)
	t.Setenv("ARK_FAKE_GATE", gate)
	t.Cleanup(func() { killAll(m) })
	return m, turns, gate
}

func turnLines(path string) []string {
	b, _ := os.ReadFile(path)
	return strings.Fields(strings.TrimSpace(string(b)))
}

func queueStatuses(m *Manager, s *Session) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		out = append(out, strOr(e.Value("text"))+":"+strOr(e.Value("status")))
	}
	return strings.Join(out, " ")
}

// Messages queued while a per-turn agent runs start the next turns by
// themselves, one per turn, in order.
func TestQueuedMessagesRunAsNextTurns(t *testing.T) {
	m, turns, gate := turnManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "oneturn", "prompt", "slow-first"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return len(turnLines(turns)) == 1 })
	for _, text := range []string{"second", "third"} {
		res, err := m.Steer(nil, s.ID, text, nil)
		if err != nil {
			t.Fatal(err)
		}
		if st := res.Value("steer").(*pyjson.Object); st.Value("status") != "queued" || st.Value("channel") != "next_turn" {
			t.Fatalf("queued for the next turn: %v", st)
		}
	}
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the queued turns", func() bool {
		return len(turnLines(turns)) == 3 && !m.IsActive(s) && queueStatuses(m, s) == "second:delivered third:delivered"
	})
	if got := strings.Join(turnLines(turns), " "); got != "slow-first second third" {
		t.Fatalf("turns: %s", got)
	}
	if turn := metaOf(m, s, "turn"); turn != int64(3) {
		t.Errorf("turn counter: %v", turn)
	}
}

// A turn the person stops keeps its queue: they decide what comes next.
func TestStoppedTurnKeepsQueue(t *testing.T) {
	m, turns, _ := turnManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "oneturn", "prompt", "slow-only"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return len(turnLines(turns)) == 1 })
	if _, err := m.Steer(nil, s.ID, "later", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stop", func() bool { return !m.IsActive(s) })
	time.Sleep(300 * time.Millisecond)
	if n := len(turnLines(turns)); n != 1 || m.IsActive(s) || queueStatuses(m, s) != "later:queued" {
		t.Fatalf("a stopped turn started the queue: %d turns, %s", n, queueStatuses(m, s))
	}
}

// After a restart: a turn that ended cleanly after the message was queued
// (no server saw the end) starts the next turn; older, failed or later
// queues are left alone.
func TestDrainEndedQueues(t *testing.T) {
	m, turns, _ := turnManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "oneturn", "prompt", "quick"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return len(turnLines(turns)) == 1 && !m.IsActive(s) })
	now := time.Now().UTC()
	setQueue := func(outcome string, ended, queued time.Time) {
		m.mu.Lock()
		s.Meta.Set("status", "stopped").Set("turn_end", pyjson.NewObject("at", ended.Format(time.RFC3339Nano), "outcome", outcome))
		s.Meta.Set("steer_queue", []any{pyjson.NewObject("id", "st_1", "text", "resumed", "status", "queued",
			"channel", "next_turn", "created_at", queued.Format(time.RFC3339Nano))})
		m.mu.Unlock()
	}
	for _, c := range []struct {
		outcome       string
		ended, queued time.Time
	}{
		{"error", now.Add(-time.Minute), now.Add(-2 * time.Minute)},  // failed turn
		{"done", now.Add(-time.Minute), now.Add(-30 * time.Second)},  // queued after the end
		{"done", now.Add(-72 * time.Hour), now.Add(-73 * time.Hour)}, // too old
	} {
		setQueue(c.outcome, c.ended, c.queued)
		if n := m.DrainEndedQueues(24*time.Hour, now); n != 0 || queueStatuses(m, s) != "resumed:queued" {
			t.Fatalf("%v: started %d, %s", c, n, queueStatuses(m, s))
		}
	}
	setQueue("waiting", now.Add(-time.Minute), now.Add(-2*time.Minute))
	if n := m.DrainEndedQueues(24*time.Hour, now); n != 1 {
		t.Fatalf("started %d", n)
	}
	waitFor(t, "the queued turn", func() bool { return len(turnLines(turns)) == 2 && !m.IsActive(s) })
	if got := strings.Join(turnLines(turns), " "); got != "quick resumed" || queueStatuses(m, s) != "resumed:delivered" {
		t.Fatalf("turns: %s, queue: %s", got, queueStatuses(m, s))
	}
}

// A Codex session continues its own thread (`codex exec resume <id>`) with
// only the new message, as a queued next turn does.
func TestCodexContinueResumesThread(t *testing.T) {
	m, report := echoManager(t, echoPreset("codex", "exec", "{prompt}"))
	s, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "first task"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "the first turn", func() bool { return !m.IsActive(s) })
	_ = os.Remove(report)
	m.mu.Lock()
	s.Meta.Set("native_session_id", "019a-thread")
	m.mu.Unlock()
	if _, err := m.ContinueSession(nil, s.ID, "next step", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	r := readReport(t, report)
	args := strings.Join(r.Args, " ")
	if !strings.Contains(args, "resume 019a-thread") || strings.Contains(args+r.Stdin, "first task") ||
		!strings.Contains(args+r.Stdin, "next step") {
		t.Fatalf("codex continue: args %q stdin %q", r.Args, r.Stdin)
	}
}
