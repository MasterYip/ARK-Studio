// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"arkstudio/go/internal/platform/cgroup"
)

func uniqueTermTestPrefix(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("ark-test-t0722-t-%d-%d-", os.Getpid(), time.Now().UnixNano()%1_000_000)
}

func termCgroupEmpty(cgPath string) bool {
	if cgPath == "" {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(cgPath, "cgroup.procs"))
	if err != nil {
		return os.IsNotExist(err)
	}
	return strings.TrimSpace(string(raw)) == ""
}

func TestTerminalDoubleForkSetsidReclaimedOnNaturalExit(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	for _, usePTY := range []bool{false, true} {
		mode := "stdio"
		if usePTY {
			mode = "pty"
		}
		t.Run(mode, func(t *testing.T) {
			prefix := uniqueTermTestPrefix(t)
			m := NewManager()
			m.SetScopePrefixForTest(prefix)
			defer m.Shutdown()

			siblingPath := filepath.Join("/dev/shm", prefix+"sibling.bin")
			siblingFile, err := os.OpenFile(siblingPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
			if err != nil {
				t.Fatalf("create sibling shm: %v", err)
			}
			_, _ = siblingFile.WriteString("keep-sibling")
			t.Cleanup(func() {
				_ = siblingFile.Close()
				_ = os.Remove(siblingPath)
			})

			pidFile := filepath.Join(t.TempDir(), "escape.pid")
			cmd := fmt.Sprintf(
				`printf 'term-shm' > "$ARK_SHM_DIR/t.bin"; setsid sh -c 'echo $$ > %q; exec sleep 300' </dev/null >/dev/null 2>&1 & for i in $(seq 1 40); do [ -s %q ] && break; sleep 0.05; done; exit 0`,
				pidFile, pidFile,
			)
			term, _, err := m.Start(t.TempDir(), StartOptions{Command: cmd, Timeout: int64(15), PTY: usePTY})
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			if term.scope.CgroupPath == "" {
				t.Fatal("expected terminal to launch inside a cgroup v2 scope")
			}
			waitDone(t, term)

			rawPID, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatalf("grandchild pid missing: %v", err)
			}
			grandPID, _ := strconv.Atoi(strings.TrimSpace(string(rawPID)))
			if grandPID <= 1 {
				t.Fatalf("invalid grandchild pid %q", string(rawPID))
			}

			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if syscall.Kill(grandPID, 0) == syscall.ESRCH && termCgroupEmpty(term.scope.CgroupPath) {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
			if err := syscall.Kill(grandPID, 0); err != syscall.ESRCH {
				t.Fatalf("double-fork setsid grandchild %d survived terminal exit (err=%v)", grandPID, err)
			}
			if !termCgroupEmpty(term.scope.CgroupPath) {
				t.Fatalf("terminal cgroup.procs not empty at %s", term.scope.CgroupPath)
			}
			if term.scope.SHMDir != "" {
				if _, err := os.Stat(term.scope.SHMDir); !os.IsNotExist(err) {
					t.Fatalf("terminal ARK_SHM_DIR %s still exists", term.scope.SHMDir)
				}
			}
			if _, err := os.Stat(siblingPath); err != nil {
				t.Fatalf("sibling open /dev/shm file was deleted: %v", err)
			}
		})
	}
}

func TestShellDoubleForkSetsidReclaimedOnNaturalExit(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	prefix := uniqueTermTestPrefix(t)
	m := NewShellManager()
	m.SetScopePrefixForTest(prefix)
	defer m.Shutdown()

	pidFile := filepath.Join(t.TempDir(), "shell-escape.pid")
	script := fmt.Sprintf(
		`printf 'sh-shm' > "$ARK_SHM_DIR/s.bin"; setsid sh -c 'echo $$ > %q; exec sleep 300' </dev/null >/dev/null 2>&1 & for i in $(seq 1 40); do [ -s %q ] && break; sleep 0.05; done; exit 0`,
		pidFile, pidFile,
	)
	s, err := m.Create(ShellSpec{
		ProjectID: "p1",
		Dir:       t.TempDir(),
		Creator:   "alice",
		Command:   []string{"/bin/sh", "-c", script},
	})
	if err != nil {
		t.Fatalf("Create shell: %v", err)
	}
	if s.scope.CgroupPath == "" {
		t.Fatal("expected shell to run inside a cgroup v2 scope")
	}
	select {
	case <-s.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("shell did not finish")
	}

	rawPID, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("grandchild pid missing: %v", err)
	}
	grandPID, _ := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if grandPID <= 1 {
		t.Fatalf("invalid grandchild pid %q", string(rawPID))
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(grandPID, 0) == syscall.ESRCH && termCgroupEmpty(s.scope.CgroupPath) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err := syscall.Kill(grandPID, 0); err != syscall.ESRCH {
		t.Fatalf("double-fork setsid grandchild %d survived shell exit (err=%v)", grandPID, err)
	}
	if !termCgroupEmpty(s.scope.CgroupPath) {
		t.Fatalf("shell cgroup.procs not empty at %s", s.scope.CgroupPath)
	}
	if s.scope.SHMDir != "" {
		if _, err := os.Stat(s.scope.SHMDir); !os.IsNotExist(err) {
			t.Fatalf("shell ARK_SHM_DIR %s still exists", s.scope.SHMDir)
		}
	}
}

func TestUnlimitedConcurrentTerminalsAndZeroResidual(t *testing.T) {
	if MaxTerminals != 0 {
		t.Fatalf("expected default MaxTerminals=0 (unlimited), got %d", MaxTerminals)
	}
	prefix := uniqueTermTestPrefix(t)
	m := NewManager()
	m.SetScopePrefixForTest(prefix)
	defer m.Shutdown()
	root := t.TempDir()

	// Spawn 12 concurrent running terminals (> old MaxTerminals=8 hard cap).
	const count = 12
	terms := make([]*Terminal, 0, count)
	for i := 0; i < count; i++ {
		term, _, err := m.Start(root, StartOptions{
			Command: "sleep 0.6",
			Timeout: int64(15),
		})
		if err != nil {
			t.Fatalf("terminal %d failed under unlimited default: %v", i, err)
		}
		terms = append(terms, term)
	}
	for i, term := range terms {
		waitDone(t, term)
		if term.Status() != "exited" {
			t.Fatalf("terminal %d status=%s", i, term.Status())
		}
		if term.scope.CgroupPath != "" && !termCgroupEmpty(term.scope.CgroupPath) {
			t.Fatalf("terminal %d left residual cgroup processes in %s", i, term.scope.CgroupPath)
		}
	}
	// Verify ARK_MAX_TERMINALS env override helper still allows explicit cap.
	t.Setenv("ARK_MAX_TERMINALS", "5")
	if got := envOptionalLimit("ARK_MAX_TERMINALS", 0); got != 5 {
		t.Fatalf("ARK_MAX_TERMINALS=5 got %d", got)
	}
	t.Setenv("ARK_MAX_TERMINALS", "0")
	if got := envOptionalLimit("ARK_MAX_TERMINALS", 8); got != 0 {
		t.Fatalf("ARK_MAX_TERMINALS=0 got %d", got)
	}
}

func TestShellLimitDefaultsAndEnvOverridesD0567(t *testing.T) {
	// D-0567: 5x defaults (8->40, 64->320).
	if ShellMaxPerUser != 40 || ShellMaxTotal != 320 {
		t.Fatalf("expected D-0567 5x shell defaults (40/320), got %d/%d", ShellMaxPerUser, ShellMaxTotal)
	}
	t.Setenv("ARK_SHELL_MAX_PER_USER", "0")
	if got := envShellLimit("ARK_SHELL_MAX_PER_USER", 40); got != 0 {
		t.Fatalf("ARK_SHELL_MAX_PER_USER=0 got %d", got)
	}
	t.Setenv("ARK_SHELL_MAX_TOTAL", "-1")
	if got := envShellLimit("ARK_SHELL_MAX_TOTAL", 320); got != 0 {
		t.Fatalf("ARK_SHELL_MAX_TOTAL=-1 got %d", got)
	}
	t.Setenv("ARK_SHELL_MAX_PER_USER", "75")
	if got := envShellLimit("ARK_SHELL_MAX_PER_USER", 40); got != 75 {
		t.Fatalf("ARK_SHELL_MAX_PER_USER=75 got %d", got)
	}
	oldPer, oldTotal := ShellMaxPerUser, ShellMaxTotal
	ShellMaxPerUser, ShellMaxTotal = 0, 0
	defer func() { ShellMaxPerUser, ShellMaxTotal = oldPer, oldTotal }()
	if err := checkShellLimits(999, 999); err != nil {
		t.Fatalf("expected unlimited when ShellMax*=0, got %v", err)
	}
}

func TestTerminalSweepOrphanScopesOnlySweepsUnattachedTestPrefix(t *testing.T) {
	if !cgroup.SystemdUserAvailable() {
		t.Skip("user systemd cgroup v2 scopes unavailable")
	}
	prefix := uniqueTermTestPrefix(t)
	root := t.TempDir()
	m := NewManager()
	m.SetScopePrefixForTest(prefix)
	m.SetOwnerRoot(root)
	defer m.Shutdown()

	live, _, err := m.Start(root, StartOptions{Command: "sleep 30", Timeout: int64(30)})
	if err != nil {
		t.Fatalf("start live terminal: %v", err)
	}

	orphanUnit := prefix + "term_orphan1234"
	wrapped, orphanScope, used := cgroup.WrapCommand(cgroup.Spec{
		Slice: cgroup.TerminalsSlice,
		Unit:  orphanUnit,
	}, []string{"/bin/sleep", "300"})
	if !used {
		t.Fatal("expected systemd-run scope")
	}
	cmd := exec.Command(wrapped[0], wrapped[1:]...)
	cmd.Env = cgroup.WithEnvVar(cgroup.EnsureSystemdEnv(os.Environ()), cgroup.OwnerEnvKey, m.scopeOwnerTag())
	if err := cmd.Start(); err != nil {
		t.Fatalf("start orphan terminal scope: %v", err)
	}
	go func() { _ = cmd.Wait() }()
	t.Cleanup(func() { cgroup.Reclaim(context.Background(), orphanScope, 500*time.Millisecond) })
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && termCgroupEmpty(orphanScope.CgroupPath) {
		time.Sleep(25 * time.Millisecond)
	}

	swept, err := m.SweepOrphanScopes(0)
	if err != nil {
		t.Fatalf("SweepOrphanScopes: %v", err)
	}
	if swept != 1 {
		t.Fatalf("expected swept=1, got %d", swept)
	}
	if !termCgroupEmpty(orphanScope.CgroupPath) {
		t.Fatalf("orphan terminal scope %s survived sweep", orphanScope.Unit)
	}
	if !live.running() {
		t.Fatal("active terminal was erroneously killed during orphan sweep")
	}
}
