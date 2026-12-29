// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package sessions

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/cgroup"
)

func uniqueSessionTestPrefix(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("ark-test-t0722-s-%d-%d-", os.Getpid(), time.Now().UnixNano()%1_000_000)
}

func cgroupProcsEmpty(cgPath string) bool {
	if cgPath == "" {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(cgPath, "cgroup.procs"))
	if err != nil {
		return os.IsNotExist(err)
	}
	return strings.TrimSpace(string(raw)) == ""
}

// startSetsidSession starts a session whose agent leaves a setsid background
// job running and exits on its own; it returns the job's pid and scope.
func startSetsidSession(t *testing.T, m *Manager) (*Session, int, string, string) {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "escape.pid")
	script := fmt.Sprintf(
		`printf 'session-shm' > "$ARK_SHM_DIR/item.bin"; `+
			`setsid sh -c 'echo $$ > %q; exec sleep 300' </dev/null >/dev/null 2>&1 & `+
			`for i in $(seq 1 40); do [ -s %q ] && break; sleep 0.05; done; `+
			`echo "leader-exiting"; exit 0`,
		pidFile, pidFile,
	)
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "sh", "label", "Shell", "available", true,
		"command", []any{"/bin/sh", "-c", script}, "prompt_mode", "none", "followup", false,
	)}
	s, err := m.Start(nil, pyjson.NewObject("platform", "sh", "prompt", "run"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	cgPath, shmDir := "", ""
	if s.proc != nil {
		cgPath, shmDir = s.proc.scope.CgroupPath, s.proc.scope.SHMDir
	}
	m.mu.Unlock()
	if cgPath == "" {
		t.Fatal("expected session to run inside a cgroup v2 scope")
	}
	waitFor(t, "session exited", func() bool { return !m.IsActive(s) })
	rawPID, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("escape pid file not written: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if pid <= 1 {
		t.Fatalf("invalid grandchild pid %q", string(rawPID))
	}
	t.Cleanup(func() {
		cgroup.Reclaim(context.Background(), cgroup.Scope{Slice: cgroup.SessionsSlice, CgroupPath: cgPath, SHMDir: shmDir}, 500*time.Millisecond)
	})
	return s, pid, cgPath, shmDir
}

func waitGone(t *testing.T, pid int, cgPath string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(pid) && cgroupProcsEmpty(cgPath) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	if alive(pid) { // a zombie counts as gone (T-0736)
		t.Fatalf("background job %d survived", pid)
	}
	if !cgroupProcsEmpty(cgPath) {
		t.Fatalf("cgroup.procs not empty at %s", cgPath)
	}
}

// D-0651: a background job the agent started survives the agent's own exit,
// a server restart and the orphan sweep; a person's Stop or Close ends it.
func TestSessionSetsidJobKeptOnNaturalExitReclaimedOnStop(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	for _, relayed := range []bool{true, false} {
		name := "non-relayed-close"
		if relayed {
			name = "relayed-stop"
		}
		t.Run(name, func(t *testing.T) {
			prefix := uniqueSessionTestPrefix(t)
			root := t.TempDir()
			m, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			m.Relay = relayed
			m.SetScopePrefixForTest(prefix)
			t.Cleanup(func() { reapTestManagerRelays(m) })

			// Sibling open /dev/shm file MUST be preserved across session reclaim.
			siblingPath := filepath.Join("/dev/shm", prefix+"sibling.bin")
			siblingFile, err := os.OpenFile(siblingPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
			if err != nil {
				t.Fatalf("create sibling shm: %v", err)
			}
			_, _ = siblingFile.WriteString("keep-me")
			t.Cleanup(func() {
				_ = siblingFile.Close()
				_ = os.Remove(siblingPath)
			})

			s, pid, cgPath, shmDir := startSetsidSession(t, m)
			time.Sleep(postExitReclaimGrace + 500*time.Millisecond)
			if !alive(pid) || cgroupProcsEmpty(cgPath) {
				t.Fatalf("background job %d was stopped when the agent exited on its own", pid)
			}
			if n := len(retainedScopeList(s.Meta)); n != 1 {
				t.Fatalf("expected 1 retained scope, got %d", n)
			}
			if swept, err := m.SweepOrphanScopes(0); err != nil || swept != 0 {
				t.Fatalf("SweepOrphanScopes swept=%d err=%v", swept, err)
			}
			if !alive(pid) {
				t.Fatal("orphan sweep stopped a retained background job")
			}

			// A server restart keeps it too.
			next, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			next.Relay = relayed
			next.SetScopePrefixForTest(prefix)
			t.Cleanup(func() { reapTestManagerRelays(next) })
			next.Resume()
			time.Sleep(300 * time.Millisecond)
			if !alive(pid) {
				t.Fatal("background job stopped by the restart clean-up")
			}

			again, err := next.Get(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if relayed {
				_, err = next.StopByUser(again.ID)
			} else {
				_, err = next.Close(again.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			waitGone(t, pid, cgPath)
			if shmDir != "" {
				if _, err := os.Stat(shmDir); !os.IsNotExist(err) {
					t.Fatalf("session ARK_SHM_DIR %s was not removed", shmDir)
				}
			}
			if _, err := os.Stat(siblingPath); err != nil {
				t.Fatalf("sibling open /dev/shm file was deleted: %v", err)
			}
			if n := len(retainedScopeList(again.Meta)); n != 0 {
				t.Fatalf("retained scopes not cleared: %d", n)
			}
		})
	}
}

// D-0651: deleting a session ends the background jobs its agent left running.
func TestSessionDeleteReclaimsRetainedScopes(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	root := t.TempDir()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	m.Relay = true
	m.SetScopePrefixForTest(uniqueSessionTestPrefix(t))
	t.Cleanup(func() { reapTestManagerRelays(m) })
	s, pid, cgPath, _ := startSetsidSession(t, m)
	if !alive(pid) {
		t.Fatal("background job should outlive the agent")
	}
	if _, err := m.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	waitGone(t, pid, cgPath)
}

func TestSessionOptionBRestartSurvivalAndReclaim(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	t.Setenv("ARK_FAKE_CLAUDE", "1")
	prefix := uniqueSessionTestPrefix(t)
	root := t.TempDir()

	old := relayManager(t, root)
	old.SetScopePrefixForTest(prefix)
	s, err := old.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return metaOf(old, s, "turn_state") == "waiting" })

	info, ok := readRelayInfo(s.Folder)
	if !ok {
		t.Fatal("relay.json missing")
	}
	if info.V != 2 || !strings.HasPrefix(info.ScopeUnit, prefix) || info.CgroupPath == "" || info.SHMDir == "" {
		t.Fatalf("expected v2 relay.json with test-prefixed scope and shm_dir, got %+v", info)
	}
	if cgroupProcsEmpty(info.CgroupPath) {
		t.Fatalf("expected running session processes inside %s", info.CgroupPath)
	}
	if _, err := old.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn started", func() bool { return strings.Contains(logText(old, s), "echo: slow work") })
	pid := info.ChildPID

	// Detach old manager (simulating ARK server restart): independent scope stays alive.
	old.Detach()
	if !alive(pid) || cgroupProcsEmpty(info.CgroupPath) {
		t.Fatalf("independent session scope must survive Detach: pid=%d cg=%s", pid, info.CgroupPath)
	}
	time.Sleep(250 * time.Millisecond)

	// New manager on same root reattaches cleanly with zero lost/duplicate lines.
	next := relayManager(t, root)
	next.SetScopePrefixForTest(prefix)
	again, err := next.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if attached, ended := next.Resume(); attached != 1 || ended != 0 {
		t.Fatalf("Resume: attached=%d ended=%d", attached, ended)
	}
	waitFor(t, "slow turn done", func() bool { return strings.Contains(logText(next, again), "slow turn done") })
	waitFor(t, "waiting", func() bool { return metaOf(next, again, "turn_state") == "waiting" })
	for _, want := range []string{"echo: hello", "echo: slow work", "slow turn done"} {
		if n := lineCount(next, again, want); n != 1 {
			t.Fatalf("%q logged %d times", want, n)
		}
	}

	// RequestStop empties cgroup.procs and removes SHMDir.
	if _, err := next.RequestStop(again.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return !next.IsActive(again) })
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cgroupProcsEmpty(info.CgroupPath) && !alive(pid) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !cgroupProcsEmpty(info.CgroupPath) || alive(pid) {
		t.Fatalf("scope %s / pid %d not reclaimed after RequestStop", info.CgroupPath, pid)
	}
	if _, err := os.Stat(info.SHMDir); !os.IsNotExist(err) {
		t.Fatalf("shm_dir %s still exists after RequestStop", info.SHMDir)
	}
}

func TestSessionSweepOrphanScopesOnlySweepsUnattachedTestPrefix(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	t.Setenv("ARK_FAKE_CLAUDE", "1")
	prefix := uniqueSessionTestPrefix(t)
	root := t.TempDir()

	m := relayManager(t, root)
	m.SetScopePrefixForTest(prefix)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "stay"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "attached waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	liveInfo, ok := readRelayInfo(s.Folder)
	if !ok {
		t.Fatal("live relay.json missing")
	}

	// Spawn an unreferenced orphan scope under the same unique test prefix.
	orphanUnit := prefix + "s_orphan1234-1"
	wrapped, orphanScope, used := cgroup.WrapCommand(cgroup.Spec{
		Slice: cgroup.SessionsSlice,
		Unit:  orphanUnit,
	}, []string{"/bin/sleep", "300"})
	if !used {
		t.Fatal("expected systemd-run scope")
	}
	orphanCmd := exec.Command(wrapped[0], wrapped[1:]...)
	orphanCmd.Env = cgroup.WithEnvVar(cgroup.EnsureSystemdEnv(os.Environ()), cgroup.OwnerEnvKey, m.scopeOwnerTag())
	if err := orphanCmd.Start(); err != nil {
		t.Fatalf("start orphan: %v", err)
	}
	go func() { _ = orphanCmd.Wait() }()
	t.Cleanup(func() { cgroup.Reclaim(context.Background(), orphanScope, 500*time.Millisecond) })
	waitFor(t, "orphan scope active", func() bool { return !cgroupProcsEmpty(orphanScope.CgroupPath) })

	swept, err := m.SweepOrphanScopes(0)
	if err != nil {
		t.Fatalf("SweepOrphanScopes: %v", err)
	}
	if swept != 1 {
		t.Fatalf("expected swept=1, got %d", swept)
	}
	if !cgroupProcsEmpty(orphanScope.CgroupPath) {
		t.Fatalf("orphan scope %s survived SweepOrphanScopes", orphanScope.Unit)
	}
	if cgroupProcsEmpty(liveInfo.CgroupPath) {
		t.Fatalf("attached session scope %s was erroneously swept", liveInfo.ScopeUnit)
	}
}

func TestRequestStopReclaimsStaleScopeWhenLeaderNotRunning(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	prefix := uniqueSessionTestPrefix(t)
	root := t.TempDir()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	m.SetScopePrefixForTest(prefix)

	// Launch a stray child in a test scope and bind it to a stopped session's meta.
	unit := prefix + "s_stale9999-1"
	wrapped, sc, used := cgroup.WrapCommand(cgroup.Spec{Slice: cgroup.SessionsSlice, Unit: unit}, []string{"/bin/sleep", "300"})
	if !used {
		t.Fatal("expected systemd-run scope")
	}
	cmd := exec.Command(wrapped[0], wrapped[1:]...)
	cmd.Env = cgroup.EnsureSystemdEnv(os.Environ())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	t.Cleanup(func() { cgroup.Reclaim(context.Background(), sc, 500*time.Millisecond) })
	waitFor(t, "stale scope active", func() bool { return !cgroupProcsEmpty(sc.CgroupPath) })

	sid := "s_stale9999"
	folder := filepath.Join(root, sid)
	meta := pyjson.NewObject("id", sid, "status", "stopped", "scope_unit", sc.Unit, "cgroup_path", sc.CgroupPath)
	if err := writeJSON(filepath.Join(folder, "meta.json"), meta); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.sessions[sid] = &Session{ID: sid, Folder: folder, Meta: meta, m: m}
	m.order = append(m.order, sid)
	m.mu.Unlock()

	if _, err := m.RequestStop(sid); err != nil {
		t.Fatalf("RequestStop: %v", err)
	}
	if !cgroupProcsEmpty(sc.CgroupPath) {
		t.Fatalf("stale scope %s survived RequestStop when !p.running()", sc.Unit)
	}
	if strOr(metaOf(m, m.sessions[sid], "scope_unit")) != "" {
		t.Fatal("expected scope_unit cleared from meta after reclaim")
	}
}

func TestDetachReclaimsNonRelayedSessions(t *testing.T) {
	root := t.TempDir()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	m.Relay = false
	m.SetScopePrefixForTest(uniqueSessionTestPrefix(t))
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "sh", "label", "Shell", "available", true,
		"command", []any{"/bin/sleep", "300"}, "prompt_mode", "none", "followup", false,
	)}
	s, err := m.Start(nil, pyjson.NewObject("platform", "sh", "prompt", "wait"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	pid := int(intOr(metaOf(m, s, "pid"), 0))
	if !alive(pid) {
		t.Fatalf("expected non-relayed pid %d alive before Detach", pid)
	}
	m.Detach()
	waitFor(t, "non-relayed child gone after Detach", func() bool { return !alive(pid) })
}

func TestStreamLimitDefaultsAndEnvOverridesD0567(t *testing.T) {
	// D-0567: 5x defaults (64->320, 32->160).
	if StreamMax != 320 || StreamMaxPerUser != 160 {
		t.Fatalf("expected D-0567 5x stream defaults (320/160), got StreamMax=%d StreamMaxPerUser=%d", StreamMax, StreamMaxPerUser)
	}
	t.Setenv("ARK_STREAM_MAX", "0")
	if got := envLimitInt("ARK_STREAM_MAX", "ARK_CLAUDE_STREAM_MAX", 320); got != 0 {
		t.Fatalf("ARK_STREAM_MAX=0 should mean unlimited (0), got %d", got)
	}
	t.Setenv("ARK_STREAM_MAX", "-5")
	if got := envLimitInt("ARK_STREAM_MAX", "ARK_CLAUDE_STREAM_MAX", 320); got != 0 {
		t.Fatalf("ARK_STREAM_MAX=-5 should mean unlimited (0), got %d", got)
	}
	t.Setenv("ARK_STREAM_MAX", "")
	t.Setenv("ARK_CLAUDE_STREAM_MAX", "99")
	if got := envLimitInt("ARK_STREAM_MAX", "ARK_CLAUDE_STREAM_MAX", 320); got != 99 {
		t.Fatalf("legacy ARK_CLAUDE_STREAM_MAX fallback failed, got %d", got)
	}
	t.Setenv("ARK_STREAM_MAX", "420")
	if got := envLimitInt("ARK_STREAM_MAX", "ARK_CLAUDE_STREAM_MAX", 320); got != 420 {
		t.Fatalf("primary ARK_STREAM_MAX should win over legacy, got %d", got)
	}
	// Verify makeRoom honors unlimited (<= 0).
	oldMax, oldPer := StreamMax, StreamMaxPerUser
	StreamMax, StreamMaxPerUser = 0, 0
	defer func() { StreamMax, StreamMaxPerUser = oldMax, oldPer }()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !m.makeRoom("alice", nil) {
		t.Fatal("makeRoom must return true when limits are disabled (0)")
	}
}
