// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func holdFlock(t *testing.T, path string) func() {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			_ = f.Close()
		}
	}
	t.Cleanup(release)
	return release
}

// TestLocalProbeLockOverrideRunsWithQuotedPath runs a real probe through bash
// with a hostile lock path and checks the lock file is created literally.
func TestLocalProbeLockOverrideRunsWithQuotedPath(t *testing.T) {
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("flock not installed")
	}
	dir := t.TempDir()
	lock := filepath.Join(dir, "it's a $(touch pwned) lock")
	t.Setenv(probeLockEnv, lock)
	res := RunLocalCommand(MountHealthCommand([]string{dir}), 5)
	if !res.OK() {
		t.Fatalf("probe with override failed: %+v", res)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("override lock file not created literally: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Fatal("lock path was shell-evaluated")
	}
	release := holdFlock(t, lock)
	if res := RunLocalCommand(MountHealthCommand([]string{dir}), 5); res.ErrorKind != "probe_busy" {
		t.Fatalf("expected probe_busy while override lock held, got %+v", res)
	}
	release()
}

// TestLocalExecProbeBusyKeepsJobQueuedUntilLockReleased is the T-0734
// reproduction on a per-test lock: while another holder owns the probe lock the
// local_exec probe reports probe_busy and Tick leaves the job queued; the next
// Tick after release launches it.
func TestLocalExecProbeBusyKeepsJobQueuedUntilLockReleased(t *testing.T) {
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("flock not installed")
	}
	lock := useIsolatedProbeLock(t)
	stateDir := filepath.Join(t.TempDir(), "st")
	cfgPath, _ := writeTempConfig(t, "enabled: true\nservers:\n  - name: local-cpu\n    backend: local_exec\nqueue:\n  enabled: true\n  state_dir: "+stateDir+"\n  poll_seconds: 60\n")
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	job, err := q.Submit(pyjson.NewObject("server", "local-cpu", "job", "probe-busy", "command", "sleep 30"), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))
	t.Cleanup(func() { _, _ = q.Cancel(jid) })

	release := holdFlock(t, lock)
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.Get(jid); got.Value("status") != "queued" {
		t.Fatalf("expected queued while probe lock held, got %s", pyjson.Dumps(got))
	}
	release()
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	got, _ := q.Get(jid)
	if got.Value("status") != "running" {
		t.Fatalf("expected running after lock release, got %s", pyjson.Dumps(got))
	}
}
