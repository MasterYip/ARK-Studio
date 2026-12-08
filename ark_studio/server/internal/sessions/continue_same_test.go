// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// A reply to a running session that repeats its own provider and access is
// a message, not a change; a different access mode is still refused.
func TestContinueRunningWithItsOwnSettings(t *testing.T) {
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "slow start"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "first turn", func() bool { return strings.Contains(logText(m, s), "echo: slow start") })
	access := metaOf(m, s, "access_mode")
	if _, err := m.ContinueSession(nil, s.ID, "an answer", ContinueOptions{Actor: "alice", Platform: "claude", AccessMode: access}); err != nil {
		t.Fatalf("same settings refused: %v", err)
	}
	other := "full_access"
	if access == other {
		other = "read_only"
	}
	if _, err := m.ContinueSession(nil, s.ID, "x", ContinueOptions{Actor: "alice", AccessMode: other}); err == nil {
		t.Fatal("a running session accepted a new access mode")
	}
}
