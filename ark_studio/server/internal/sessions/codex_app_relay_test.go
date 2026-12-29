// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// A server restart while a Codex turn runs: the app server keeps running
// under its relay, the next server takes it over (the protocol state is in
// meta.codex_app), steers into the same turn and sees it end.
func TestCodexAppSurvivesRestart(t *testing.T) {
	root := t.TempDir()
	old, log, gate := codexAppManager(t, root)
	old.Relay = true
	old.SetScopePrefixForTest(testRelayPrefix(root))
	t.Cleanup(func() { reapTestManagerRelays(old) })
	s, err := old.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "slow work"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn", func() bool { return strings.Contains(fileText(log), "turn/start slow work") })
	waitFor(t, "turn id", func() bool {
		old.mu.Lock()
		defer old.mu.Unlock()
		return strOr(codexStateLocked(s).Value("turn")) != ""
	})
	pid := int(intOr(metaOf(old, s, "pid"), 0))
	old.Detach()
	if !alive(pid) {
		t.Fatal("shutdown must not end the app server")
	}

	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	m.Presets, m.Relay = old.Presets, true
	m.SetScopePrefixForTest(testRelayPrefix(root))
	t.Cleanup(func() { reapTestManagerRelays(m) })
	again, err := m.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if attached, ended := m.Resume(); attached != 1 || ended != 0 {
		t.Fatalf("resume: attached=%d ended=%d", attached, ended)
	}
	res, err := m.Steer(nil, again.ID, "after restart", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := res.Value("steer").(*pyjson.Object).Value("status"); st != "delivered" {
		t.Fatalf("steer after the restart: %v", st)
	}
	waitFor(t, "steered", func() bool { return strings.Contains(logText(m, again), "steered: after restart") })
	touchFile(t, gate)
	waitFor(t, "slow done", func() bool { return strings.Contains(logText(m, again), "slow done (steers: 1)") })
	waitFor(t, "waiting", func() bool { return metaOf(m, again, "turn_state") == "waiting" })
	if !alive(pid) || int(intOr(metaOf(m, again, "pid"), 0)) != pid {
		t.Fatal("the same app server continues")
	}
	for _, line := range []string{`"thread.started"`, "slow done", "steered: after restart"} {
		if n := lineCount(m, again, line); n != 1 {
			t.Errorf("%q recorded %d times:\n%s", line, n, logText(m, again))
		}
	}
	if _, err := m.RequestStop(again.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return !m.IsActive(again) })
	if st := metaOf(m, again, "status"); st != "stopped" {
		t.Fatalf("after stop: %v", st)
	}
}
