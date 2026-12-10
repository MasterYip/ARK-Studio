// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"io"
	"os"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// steerTestSession is a live stream session with a writable stdin file, so a
// test can see whether Steer wrote to the process without starting one.
func steerTestSession(t *testing.T, turnState string) (*Manager, *Session, *os.File) {
	t.Helper()
	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261205120000abcd"
	stdin, err := os.CreateTemp(t.TempDir(), "stdin-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close() })
	s := &Session{ID: id, Folder: t.TempDir(), m: m, proc: &process{stdin: stdin}, Meta: pyjson.NewObject(
		"id", id, "platform", "claude", "status", "running", "stream_input", true,
		"turn_state", turnState, "followup", true)}
	m.sessions[id] = s
	return m, s, stdin
}

// steerStdinWritten returns everything Steer wrote to the session's stdin.
func steerStdinWritten(t *testing.T, f *os.File) string {
	t.Helper()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// AUD-14: Queue mode on a waiting turn keeps the message in steer_queue, and
// a message for an interrupting turn must not be written to stdin (that would
// mark the turn running again and lose interrupt tracking).
func TestSteerQueuesWaitingAndInterruptingTurns(t *testing.T) {
	for _, tc := range []struct {
		name      string
		turnState string
		queue     bool
	}{
		{"waiting queue mode", "waiting", true},
		{"interrupting live mode", "interrupting", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, stdin := steerTestSession(t, tc.turnState)
			res, err := m.SteerWithOptions(nil, s.ID, "hold this", nil, SteerOptions{Queue: tc.queue})
			if err != nil {
				t.Fatalf("steer: %v", err)
			}
			steer := res.Value("steer").(*pyjson.Object)
			if steer.Value("status") != "queued" || steer.Value("channel") != "next_turn" {
				t.Fatalf("steer = %v, want queued on next_turn", steer)
			}
			m.mu.Lock()
			queue := m.steerQueueLocked(s)
			state := s.Meta.Value("turn_state")
			m.mu.Unlock()
			if len(queue) != 1 {
				t.Fatalf("steer_queue = %d entries, want 1", len(queue))
			}
			item := objects(queue)[0]
			if item.Value("status") != "queued" || item.Value("channel") != "next_turn" || item.Value("text") != "hold this" {
				t.Fatalf("queued item = %v", item)
			}
			if state != tc.turnState {
				t.Fatalf("turn_state = %v, want %q (the turn must not restart)", state, tc.turnState)
			}
			if got := steerStdinWritten(t, stdin); got != "" {
				t.Fatalf("the message was written to stdin: %q", got)
			}
		})
	}
}

// A normal live steer of a running turn is unchanged: immediate stdin delivery.
func TestSteerLiveRunningTurnStillWritesStdin(t *testing.T) {
	m, s, stdin := steerTestSession(t, "running")
	res, err := m.SteerWithOptions(nil, s.ID, "go now", nil, SteerOptions{})
	if err != nil {
		t.Fatalf("steer: %v", err)
	}
	steer := res.Value("steer").(*pyjson.Object)
	if steer.Value("status") != "delivered" || steer.Value("channel") != "stdin" {
		t.Fatalf("steer = %v, want delivered on stdin", steer)
	}
	if got := steerStdinWritten(t, stdin); !strings.Contains(got, `"role": "user"`) || !strings.Contains(got, "go now") {
		t.Fatalf("stdin = %q, want the user message", got)
	}
	m.mu.Lock()
	state := s.Meta.Value("turn_state")
	m.mu.Unlock()
	if state != "running" {
		t.Fatalf("turn_state = %v, want running", state)
	}
}
