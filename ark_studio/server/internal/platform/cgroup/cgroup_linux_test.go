// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package cgroup

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func testUnitPrefix(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("ark-test-t0722-%d-%d-", os.Getpid(), time.Now().UnixNano()%1_000_000)
}

func TestLinuxDoubleForkSetsidReclaimAndSHMCleanup(t *testing.T) {
	if !SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	prefix := testUnitPrefix(t)
	unit := prefix + "escape"
	shmDir := EnsureSHMDir(filepath.Join("/dev/shm", prefix+"shm"))
	if shmDir == "" {
		t.Skip("/dev/shm unavailable")
	}
	t.Cleanup(func() { _ = os.RemoveAll(shmDir) })

	// Create a live sibling file in /dev/shm held open by this test process;
	// CleanupSHM MUST preserve it.
	siblingPath := filepath.Join("/dev/shm", prefix+"sibling.bin")
	siblingFile, err := os.OpenFile(siblingPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatalf("create sibling shm file: %v", err)
	}
	_, _ = siblingFile.WriteString("live-sibling")
	t.Cleanup(func() {
		_ = siblingFile.Close()
		_ = os.Remove(siblingPath)
	})

	orphanSHM := filepath.Join("/dev/shm", prefix+"orphan.bin")
	t.Cleanup(func() { _ = os.Remove(orphanSHM) })

	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	script := fmt.Sprintf(
		`printf 'nested' > "$ARK_SHM_DIR/data.bin"; `+
			`printf 'orphan' > %q; `+
			`setsid sh -c 'trap "" TERM; echo $$ > %q; exec sleep 300' </dev/null >/dev/null 2>&1 & `+
			`for i in $(seq 1 40); do [ -s %q ] && break; sleep 0.05; done; `+
			`exit 0`,
		orphanSHM, pidFile, pidFile,
	)

	started := time.Now()
	wrapped, scope, used := WrapCommand(Spec{
		Slice:  SessionsSlice,
		Unit:   unit,
		SHMDir: shmDir,
	}, []string{"/bin/sh", "-c", script})
	if !used || scope.Unit == "" || scope.CgroupPath == "" {
		t.Fatalf("expected systemd-run scope wrap, used=%v scope=%+v", used, scope)
	}
	scope.StartedAt = started
	t.Cleanup(func() {
		Reclaim(context.Background(), scope, 500*time.Millisecond)
	})

	cmd := exec.Command(wrapped[0], wrapped[1:]...)
	cmd.Env = WithEnvVar(EnsureSystemdEnv(os.Environ()), SHMDirEnvKey, shmDir)
	if err := cmd.Run(); err != nil {
		t.Fatalf("leader command failed: %v", err)
	}

	rawPID, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("grandchild pid file missing: %v", err)
	}
	grandPID, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if err != nil || grandPID <= 1 {
		t.Fatalf("invalid grandchild pid %q", string(rawPID))
	}
	if syscall.Kill(grandPID, 0) != nil {
		t.Fatalf("expected double-forked setsid grandchild %d to survive leader exit before reclaim", grandPID)
	}

	res := Reclaim(context.Background(), scope, 300*time.Millisecond)
	if !res.UsedCgroup || !res.Empty {
		t.Fatalf("reclaim did not empty cgroup: %+v", res)
	}
	if err := syscall.Kill(grandPID, 0); err != syscall.ESRCH {
		t.Fatalf("grandchild %d survived reclaim: kill -0 err=%v", grandPID, err)
	}
	if pids, ok := readCgroupProcs(scope.CgroupPath); ok && len(pids) > 0 {
		t.Fatalf("cgroup.procs not empty after reclaim: %v", pids)
	}
	if _, err := os.Stat(shmDir); !os.IsNotExist(err) {
		t.Fatalf("ARK_SHM_DIR %s still exists after reclaim", shmDir)
	}
	if _, err := os.Stat(orphanSHM); !os.IsNotExist(err) {
		t.Fatalf("unreferenced orphan shm file %s still exists after reclaim", orphanSHM)
	}
	if _, err := os.Stat(siblingPath); err != nil {
		t.Fatalf("open sibling shm file %s was erroneously deleted: %v", siblingPath, err)
	}
}

func TestLinuxSweepOrphansRespectsPrefixAndOwner(t *testing.T) {
	if !SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	prefix := testUnitPrefix(t)
	ownerMine := OwnerTag(t.TempDir())
	ownerOther := OwnerTag(t.TempDir())

	startScopedSleep := func(unit, owner string) (*exec.Cmd, Scope) {
		wrapped, scope, used := WrapCommand(Spec{Slice: SessionsSlice, Unit: unit}, []string{"/bin/sleep", "300"})
		if !used {
			t.Fatal("expected scope wrap")
		}
		cmd := exec.Command(wrapped[0], wrapped[1:]...)
		env := EnsureSystemdEnv(os.Environ())
		if owner != "" {
			env = WithEnvVar(env, OwnerEnvKey, owner)
		}
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			t.Fatalf("start %s: %v", unit, err)
		}
		go func() { _ = cmd.Wait() }()
		t.Cleanup(func() { Reclaim(context.Background(), scope, 300*time.Millisecond) })
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if pids, ok := readCgroupProcs(scope.CgroupPath); ok && len(pids) > 0 {
				return cmd, scope
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("scope %s never appeared in cgroupfs", scope.Unit)
		return nil, scope
	}

	_, orphanMine := startScopedSleep(prefix+"orphan", ownerMine)
	_, keptMine := startScopedSleep(prefix+"kept", ownerMine)
	_, foreign := startScopedSleep(prefix+"foreign", ownerOther)

	keep := map[string]bool{keptMine.Unit: true}
	swept, err := SweepOrphans(context.Background(), SessionsSlice, prefix, keep, 0, 500*time.Millisecond, ownerMine)
	if err != nil {
		t.Fatalf("SweepOrphans: %v", err)
	}
	if swept != 1 {
		t.Fatalf("expected swept=1, got %d", swept)
	}
	if pids, ok := readCgroupProcs(orphanMine.CgroupPath); ok && len(pids) > 0 {
		t.Fatalf("orphan scope still has pids: %v", pids)
	}
	if pids, ok := readCgroupProcs(keptMine.CgroupPath); !ok || len(pids) == 0 {
		t.Fatal("kept scope was erroneously reclaimed")
	}
	if pids, ok := readCgroupProcs(foreign.CgroupPath); !ok || len(pids) == 0 {
		t.Fatal("foreign-owner scope was erroneously reclaimed")
	}
}

func TestLinuxFallbackSubtreeAndSudoKillHook(t *testing.T) {
	var mu sync.Mutex
	var recorded [][]string
	orig := sudoKillRunner
	sudoKillRunner = func(_ context.Context, argv []string) error {
		mu.Lock()
		recorded = append(recorded, append([]string(nil), argv...))
		mu.Unlock()
		return nil
	}
	t.Cleanup(func() { sudoKillRunner = orig })

	cmd := exec.Command("/bin/sh", "-c", "sleep 300 & wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start fallback tree: %v", err)
	}
	go func() { _ = cmd.Wait() }()
	pid := cmd.Process.Pid
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })

	// Give the child shell a brief moment to spawn sleep.
	time.Sleep(150 * time.Millisecond)

	res := Reclaim(context.Background(), Scope{
		FallbackPID:  pid,
		LinuxAccount: "alice",
	}, 500*time.Millisecond)
	if !res.UsedSudoKill {
		t.Fatalf("expected A3 sudo kill fallback to run for LinuxAccount, res=%+v", res)
	}
	mu.Lock()
	calls := append([][]string(nil), recorded...)
	mu.Unlock()
	if len(calls) == 0 || !strings.Contains(strings.Join(calls[0], " "), "-u alice -- /bin/kill -TERM -- -") {
		t.Fatalf("unexpected sudo kill calls: %v", calls)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(scanProcTree(pid)) == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("fallback tree pids survived: %v", scanProcTree(pid))
}
