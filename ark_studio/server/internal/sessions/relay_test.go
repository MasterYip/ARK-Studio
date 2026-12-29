// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package sessions

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/cgroup"
)

func testRelayPrefix(root string) string {
	return fmt.Sprintf("ark-test-sess-%d-%s-", os.Getpid(), cgroup.OwnerTag(root))
}

func isTestRelayPID(pid int, folder, sock, root string) bool {
	if pid <= 1 || pid == os.Getpid() || pid == os.Getppid() {
		return false
	}
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return false
	}
	parts := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	hasRelay := false
	for _, a := range parts[1:] {
		if a == "session-relay" {
			hasRelay = true
			break
		}
	}
	if !hasRelay {
		return false
	}
	cleanFolder := filepath.Clean(folder)
	cleanRoot := ""
	if root != "" {
		cleanRoot = filepath.Clean(root)
	}
	for i := 1; i < len(parts); i++ {
		if parts[i] == "--" {
			break
		}
		var flag, val string
		switch {
		case (parts[i] == "--dir" || parts[i] == "--sock") && i+1 < len(parts):
			flag, val = parts[i], parts[i+1]
		case strings.HasPrefix(parts[i], "--dir="):
			flag, val = "--dir", strings.TrimPrefix(parts[i], "--dir=")
		case strings.HasPrefix(parts[i], "--sock="):
			flag, val = "--sock", strings.TrimPrefix(parts[i], "--sock=")
		default:
			continue
		}
		cleanVal := filepath.Clean(val)
		if flag == "--sock" && sock != "" && cleanVal == filepath.Clean(sock) {
			return true
		}
		if flag == "--dir" && (cleanVal == cleanFolder || (cleanRoot != "" && strings.HasPrefix(cleanVal, cleanRoot+string(os.PathSeparator)))) {
			return true
		}
	}
	return false
}

func waitPIDDead(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return !alive(pid)
}

func pidPPID(pid int) int {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(raw)
	rp := strings.LastIndexByte(s, ')')
	if rp < 0 {
		return 0
	}
	fields := strings.Fields(s[rp+1:])
	if len(fields) < 2 {
		return 0
	}
	ppid, _ := strconv.Atoi(fields[1])
	return ppid
}

func reapTestRelayDir(folder string, root string) {
	info, ok := readRelayInfo(folder)
	if !ok {
		return
	}
	// Never touch a non-test cgroup scope.
	if info.ScopeUnit != "" && !strings.HasPrefix(info.ScopeUnit, "ark-test-") {
		return
	}
	isTestScope := strings.HasPrefix(info.ScopeUnit, "ark-test-") || strings.Contains(info.CgroupPath, "/ark-test-")
	if info.Sock != "" {
		c := &relayClient{sock: info.Sock}
		_, _ = c.call(relayRequest{Op: "kill"}, 2*time.Second)
	}
	if isTestScope {
		cgroup.Reclaim(context.Background(), cgroup.Scope{
			Slice:       cgroup.SessionsSlice,
			Unit:        info.ScopeUnit,
			CgroupPath:  info.CgroupPath,
			FallbackPID: info.ChildPID,
			SHMDir:      info.SHMDir,
		}, 500*time.Millisecond)
	}
	if isTestRelayPID(info.RelayPID, folder, info.Sock, root) {
		if info.ChildPID > 1 && pidPPID(info.ChildPID) == info.RelayPID {
			killGroup(info.ChildPID)
		}
		_ = syscall.Kill(info.RelayPID, syscall.SIGTERM)
		if !waitPIDDead(info.RelayPID, 1500*time.Millisecond) {
			_ = syscall.Kill(info.RelayPID, syscall.SIGKILL)
			_ = waitPIDDead(info.RelayPID, 500*time.Millisecond)
		}
	}
}

func reapTestManagerRelays(m *Manager) {
	if m == nil {
		return
	}
	killAll(m)
	if entries, err := os.ReadDir(m.Root); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			folder := filepath.Join(m.Root, e.Name())
			if hasRelay(folder) {
				reapTestRelayDir(folder, m.Root)
			}
		}
	}
	if strings.HasPrefix(m.scopePrefix(), "ark-test-") {
		_, _ = m.SweepOrphanScopes(0)
	}
}

// relayManager is a manager on root that starts relayed processes and reaps
// its test-owned relays and test-prefixed scopes on cleanup.
func relayManager(t *testing.T, root string) *Manager {
	t.Helper()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", "claude", "label", "Claude Code", "available", true,
		"command", []any{exe, "fake-claude", "-p", "{prompt}"}, "prompt_mode", "arg", "followup", false)}
	m.Relay = true
	m.SetScopePrefixForTest(testRelayPrefix(root))
	m.SetScopeOwnerForTest(cgroup.OwnerTag(root))
	t.Cleanup(func() { reapTestManagerRelays(m) }) // ends what is still running and sweeps test scopes
	return m
}

// alive: a zombie counts as gone — under a subreaper that does not reap it
// (an outer ARK session relay before T-0736) it would otherwise stay "alive".
func alive(pid int) bool {
	if pid <= 0 || syscall.Kill(pid, 0) != nil {
		return false
	}
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}
	s := string(raw)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	return len(f) == 0 || (f[0] != "Z" && f[0] != "X")
}

func lineCount(m *Manager, s *Session, line string) int {
	n := 0
	for _, e := range m.allLogEntries(s, "stdout") {
		if strings.Contains(strOr(e.Value("line")), line) {
			n++
		}
	}
	return n
}

// A server restart: the old manager detaches, the agent keeps running (and
// writes while no server reads), a new manager on the same root re-attaches,
// takes in the output it missed exactly once, and talks to the agent.
func TestRelaySessionSurvivesRestart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	old := relayManager(t, root)
	s, err := old.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return metaOf(old, s, "turn_state") == "waiting" })
	if _, err := old.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn", func() bool { return strings.Contains(logText(old, s), "echo: slow work") })
	pid := int(intOr(metaOf(old, s, "pid"), 0))

	old.Detach() // the server shuts down
	if !alive(pid) {
		t.Fatal("shutdown must not end the agent")
	}
	if strings.Contains(logText(old, s), "slow turn done") {
		t.Fatal("the slow turn should still run")
	}
	time.Sleep(300 * time.Millisecond)

	m := relayManager(t, root)
	again, err := m.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st := metaOf(m, again, "status"); st != "running" {
		t.Fatalf("a relayed session stays running across Open: %v", st)
	}
	if attached, ended := m.Resume(); attached != 1 || ended != 0 {
		t.Fatalf("resume: attached=%d ended=%d", attached, ended)
	}
	// The turn that ran through the restart ends; its lines arrive once.
	waitFor(t, "slow turn done", func() bool { return strings.Contains(logText(m, again), "slow turn done") })
	waitFor(t, "waiting", func() bool { return metaOf(m, again, "turn_state") == "waiting" })
	if !alive(pid) || int(intOr(metaOf(m, again, "pid"), 0)) != pid {
		t.Fatal("the same agent process continues")
	}
	if _, err := m.Steer(nil, again.ID, "after restart", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "message after the restart", func() bool { return strings.Contains(logText(m, again), "echo: after restart") })
	for _, line := range []string{"echo: hello", "echo: slow work", "slow turn done", "echo: after restart", `"subtype":"init"`} {
		if n := lineCount(m, again, line); n != 1 {
			t.Errorf("%q recorded %d times:\n%s", line, n, logText(m, again))
		}
	}
	// Stop ends the process cleanly; the relay files go away.
	waitFor(t, "waiting again", func() bool { return metaOf(m, again, "turn_state") == "waiting" })
	if _, err := m.RequestStop(again.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return !m.IsActive(again) })
	if st := metaOf(m, again, "status"); st != "stopped" {
		t.Fatalf("after stop: %v", st)
	}
	for _, name := range []string{relayInfoFile, relayExitFile, "stdout.raw", "stdout.pos", "relay.sock"} {
		if _, err := os.Stat(filepath.Join(again.Folder, name)); err == nil {
			t.Errorf("%s is left after the session ended", name)
		}
	}
	// The next message starts a new relayed process in the same folder.
	if _, err := m.ContinueSession(nil, again.ID, "welcome back", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed turn", func() bool { return strings.Contains(logText(m, again), "echo: welcome back") })
}

// Sessions whose process ended while no server ran are finished on Resume:
// with the exit code when the relay saw it, else stopped with a notice.
func TestRelayDeadSessionsEnded(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	old := relayManager(t, root)
	start := func(actor string) *Session {
		s, err := old.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hi "+actor), "http://127.0.0.1:1", actor)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "first turn", func() bool { return metaOf(old, s, "turn_state") == "waiting" })
		return s
	}
	crashed, vanished := start("ann"), start("ben")
	old.Detach()

	// One agent crashes while the server is down: its relay records the code.
	killGroup(int(intOr(metaOf(old, crashed, "pid"), 0)))
	waitFor(t, "exit recorded", func() bool { _, ok := readRelayExit(crashed.Folder); return ok })
	// The other loses its relay and itself (as after a machine restart).
	info, ok := readRelayInfo(vanished.Folder)
	if !ok {
		t.Fatal("relay.json")
	}
	_ = syscall.Kill(info.RelayPID, syscall.SIGKILL)
	killGroup(info.ChildPID)
	waitFor(t, "agent gone", func() bool { return !alive(info.ChildPID) })
	waitFor(t, "relay gone", func() bool { return !alive(info.RelayPID) })

	m := relayManager(t, root)
	if attached, ended := m.Resume(); attached != 0 || ended != 2 {
		t.Fatalf("resume: attached=%d ended=%d", attached, ended)
	}
	a, _ := m.Get(crashed.ID)
	if metaOf(m, a, "status") != "errored" || intOr(metaOf(m, a, "exit_code"), 0) != -9 {
		t.Errorf("crashed: %v %v", metaOf(m, a, "status"), metaOf(m, a, "exit_code"))
	}
	if lineCount(m, a, "echo: hi ann") != 1 {
		t.Errorf("crashed session log:\n%s", logText(m, a))
	}
	b, _ := m.Get(vanished.ID)
	if metaOf(m, b, "status") != "stopped" || !strings.Contains(strOr(metaOf(m, b, "notice")), "not running") {
		t.Errorf("vanished: %v %v", metaOf(m, b, "status"), metaOf(m, b, "notice"))
	}
	for _, s := range []*Session{a, b} {
		if hasRelay(s.Folder) {
			t.Errorf("%s: relay.json is left", s.ID)
		}
	}
}

// A relay answers for the agent's stdin: a closed stdin is reported, and an
// agent that cannot start reports the same error text as without a relay.
func TestRelayStartErrorAndClosedStdin(t *testing.T) {
	dir := t.TempDir()
	if _, err := startRelay(dir, "s_relaytest1", []string{filepath.Join(dir, "missing-agent")}, dir, os.Environ()); err == nil ||
		!strings.Contains(osErrorText(err, "missing-agent"), "No such file") {
		t.Fatalf("missing program: %v", err)
	}
	t.Setenv("ARK_FAKE_CLAUDE", "1")
	exe, _ := os.Executable()
	p, err := startRelay(dir, "s_relaytest1", []string{exe, "--input-format", "stream-json"}, dir, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reapTestRelayDir(dir, dir) })
	p.closeStdin()
	code, known := p.relay.wait(dir)
	if !known || code == nil || *code != 0 {
		t.Fatalf("EOF on stdin ends the fake agent with 0: %v %v", code, known)
	}
	if err := p.writeStdin([]byte("late\n")); err == nil {
		t.Fatal("a write after the agent ended fails")
	}
}

func TestReapTestManagerRelaysReclaimsOrphanedRelayAndScope(t *testing.T) {
	t.Parallel()
	root1 := t.TempDir()
	root2 := t.TempDir()
	m1 := relayManager(t, root1)
	m2 := relayManager(t, root2)
	sleepPreset := []*pyjson.Object{pyjson.NewObject(
		"id", "sh", "label", "Shell", "available", true,
		"command", []any{"/bin/sh", "-c", "sleep 60"}, "prompt_mode", "none", "followup", false,
	)}
	m1.Presets = sleepPreset
	m2.Presets = sleepPreset

	s1, err := m1.Start(nil, pyjson.NewObject("platform", "sh", "prompt", "one"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := m2.Start(nil, pyjson.NewObject("platform", "sh", "prompt", "two"), "http://127.0.0.1:1", "bob")
	if err != nil {
		t.Fatal(err)
	}
	info1, ok := readRelayInfo(s1.Folder)
	if !ok {
		t.Fatal("missing relay.json for s1")
	}
	info2, ok := readRelayInfo(s2.Folder)
	if !ok {
		t.Fatal("missing relay.json for s2")
	}
	// Detach m1 and open a fresh manager without Resume to simulate an aborted
	// test leaving an unattached relay + scope behind on disk.
	m1.Detach()
	if !alive(info1.RelayPID) || !alive(info1.ChildPID) {
		t.Fatalf("expected s1 relay/child alive after Detach: %+v", info1)
	}
	m1b := relayManager(t, root1)
	reapTestManagerRelays(m1b)
	if !waitPIDDead(info1.RelayPID, 3*time.Second) {
		t.Fatalf("s1 relay %d survived reapTestManagerRelays", info1.RelayPID)
	}
	if !waitPIDDead(info1.ChildPID, 3*time.Second) {
		t.Fatalf("s1 child %d survived reapTestManagerRelays", info1.ChildPID)
	}
	if info1.CgroupPath != "" && !cgroupProcsEmpty(info1.CgroupPath) {
		t.Fatalf("s1 cgroup %s not empty after reapTestManagerRelays", info1.CgroupPath)
	}
	if !alive(info2.RelayPID) || !alive(info2.ChildPID) {
		t.Fatalf("unrelated s2 relay/child was affected by reaping m1: %+v", info2)
	}
}
