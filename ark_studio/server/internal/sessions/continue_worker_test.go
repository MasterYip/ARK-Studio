// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

type fakeCwdReport struct {
	Cwd      string `json:"cwd"`
	WorkerID string `json:"worker_id"`
	PID      int    `json:"pid"`
}

func readFakeCwdReport(t *testing.T, path string) fakeCwdReport {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fake cwd report: %v", err)
	}
	var out fakeCwdReport
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal fake cwd report: %v (%s)", err, string(b))
	}
	return out
}

func sameDir(t *testing.T, got, want string) {
	t.Helper()
	rg, err := filepath.EvalSymlinks(got)
	if err != nil {
		rg = filepath.Clean(got)
	}
	rw, err := filepath.EvalSymlinks(want)
	if err != nil {
		rw = filepath.Clean(want)
	}
	if rg != rw {
		t.Fatalf("cwd = %q (resolved %q), want %q (resolved %q)", got, rg, want, rw)
	}
}

func workerTestManager(t *testing.T) (*Manager, string) {
	t.Helper()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killAll(m) })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cwdFile := filepath.Join(t.TempDir(), "claude-cwd.json")
	t.Setenv("ARK_FAKE_CLAUDE", "1")
	t.Setenv("ARK_FAKE_CWD_FILE", cwdFile)
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "claude", "label", "Claude Code", "available", true,
		"command", []any{exe, "-p", "{prompt}", "--output-format", "stream-json", "--verbose"},
		"prompt_mode", "arg", "followup", false,
		"permission_modes", []any{"read_only", "full_access"},
	)}
	return m, cwdFile
}

func TestContinueAttachRemoteWorker(t *testing.T) {
	m, cwdFile := workerTestManager(t)
	mirrorDir := t.TempDir()
	h := &Hooks{
		ResolveWorker: func(actor, workerID string) (string, string, string, bool, bool) {
			if workerID == "pc-1" {
				return mirrorDir, "Workstation 1", "linux", true, true
			}
			return "", "", "", false, false
		},
	}

	s, err := m.Start(h, pyjson.NewObject(
		"platform", "claude", "prompt", "turn 1 in standard workspace", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	r1 := readFakeCwdReport(t, cwdFile)
	defaultWS := filepath.Join(m.Root, s.ID, "workspace")
	sameDir(t, r1.Cwd, defaultWS)
	if r1.WorkerID != "" {
		t.Fatalf("turn 1 worker_id = %q, want empty", r1.WorkerID)
	}

	// Attach remote worker pc-1 on the next turn (recycling the waiting stream cleanly).
	pub, err := m.ContinueSession(h, s.ID, "turn 2 on pc-1", ContinueOptions{
		Actor:          "alice",
		WorkerExplicit: true,
		WorkerID:       "pc-1",
	})
	if err != nil {
		t.Fatalf("ContinueSession attach worker: %v", err)
	}
	waitFor(t, "turn 2 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting" && strOr(metaOf(m, s, "session_type")) == "remote_worker"
	})
	r2 := readFakeCwdReport(t, cwdFile)
	sameDir(t, r2.Cwd, mirrorDir)
	if r2.WorkerID != "pc-1" {
		t.Fatalf("turn 2 ARK_WORKER_ID = %q, want pc-1", r2.WorkerID)
	}
	if r2.PID == r1.PID {
		t.Fatalf("expected recycled process with new PID, got same pid %d", r2.PID)
	}

	// Verify meta + public payload + persisted meta.json.
	rw, _ := metaOf(m, s, "remote_worker").(*pyjson.Object)
	if rw == nil || strOr(rw.Value("id")) != "pc-1" || strOr(rw.Value("mirror_dir")) != mirrorDir {
		t.Fatalf("meta remote_worker = %v, want id=pc-1 mirror_dir=%q", rw, mirrorDir)
	}
	if got := strOr(pub.Value("session_type")); got != "remote_worker" {
		t.Fatalf("public session_type = %q, want remote_worker", got)
	}
	pubRW, _ := pub.Value("remote_worker").(*pyjson.Object)
	if pubRW == nil || strOr(pubRW.Value("id")) != "pc-1" || strOr(pubRW.Value("mirror_dir")) != mirrorDir {
		t.Fatalf("public remote_worker = %v, want id=pc-1 mirror_dir=%q", pubRW, mirrorDir)
	}
	persisted, ok := readJSON(filepath.Join(s.Folder, "meta.json"))
	if !ok {
		t.Fatalf("failed to read persisted meta.json")
	}
	if strOr(persisted.Value("session_type")) != "remote_worker" {
		t.Fatalf("persisted session_type = %q, want remote_worker", strOr(persisted.Value("session_type")))
	}
	prw, _ := persisted.Value("remote_worker").(*pyjson.Object)
	if prw == nil || strOr(prw.Value("id")) != "pc-1" || strOr(prw.Value("mirror_dir")) != mirrorDir {
		t.Fatalf("persisted remote_worker = %v", prw)
	}
}

func TestContinueDetachRemoteWorker(t *testing.T) {
	m, cwdFile := workerTestManager(t)
	mirrorDir := t.TempDir()
	h := &Hooks{
		ResolveWorker: func(actor, workerID string) (string, string, string, bool, bool) {
			if workerID == "pc-1" {
				return mirrorDir, "Workstation 1", "darwin", true, true
			}
			return "", "", "", false, false
		},
	}

	// Start directly on pc-1.
	s, err := m.Start(h, pyjson.NewObject(
		"platform", "claude", "prompt", "turn 1 on pc-1", "access_mode", "full_access", "worker_id", "pc-1",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	r1 := readFakeCwdReport(t, cwdFile)
	sameDir(t, r1.Cwd, mirrorDir)
	if r1.WorkerID != "pc-1" {
		t.Fatalf("turn 1 ARK_WORKER_ID = %q, want pc-1", r1.WorkerID)
	}

	// Explicitly detach (WorkerExplicit: true, WorkerID: "") -> back to default workspace.
	pub, err := m.ContinueSession(h, s.ID, "turn 2 back on server", ContinueOptions{
		Actor:          "alice",
		WorkerExplicit: true,
		WorkerID:       "",
	})
	if err != nil {
		t.Fatalf("ContinueSession detach worker: %v", err)
	}
	waitFor(t, "turn 2 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting" && strOr(metaOf(m, s, "session_type")) == "standard"
	})
	r2 := readFakeCwdReport(t, cwdFile)
	defaultWS := filepath.Join(m.Root, s.ID, "workspace")
	sameDir(t, r2.Cwd, defaultWS)
	if r2.WorkerID != "" {
		t.Fatalf("turn 2 ARK_WORKER_ID = %q, want empty", r2.WorkerID)
	}
	if r2.PID == r1.PID {
		t.Fatalf("expected recycled process with new PID, got same pid %d", r2.PID)
	}

	if metaOf(m, s, "remote_worker") != nil {
		t.Fatalf("meta remote_worker = %v, want nil", metaOf(m, s, "remote_worker"))
	}
	if got := strOr(pub.Value("session_type")); got != "standard" {
		t.Fatalf("public session_type = %q, want standard", got)
	}
	if pub.Value("remote_worker") != nil {
		t.Fatalf("public remote_worker = %v, want nil", pub.Value("remote_worker"))
	}
	persisted, ok := readJSON(filepath.Join(s.Folder, "meta.json"))
	if !ok {
		t.Fatalf("failed to read persisted meta.json")
	}
	if strOr(persisted.Value("session_type")) != "standard" || persisted.Value("remote_worker") != nil {
		t.Fatalf("persisted meta not detached: session_type=%v remote_worker=%v",
			persisted.Value("session_type"), persisted.Value("remote_worker"))
	}
}

func TestContinueOfflineWorkerLeavesMetaAndStreamUntouched(t *testing.T) {
	m, cwdFile := workerTestManager(t)
	mirrorDir := t.TempDir()
	h := &Hooks{
		ResolveWorker: func(actor, workerID string) (string, string, string, bool, bool) {
			if workerID == "pc-online" {
				return mirrorDir, "Online PC", "linux", true, true
			}
			return "", "", "", false, false
		},
	}

	// Start a session on pc-online and wait for the parked stream.
	s, err := m.Start(h, pyjson.NewObject(
		"platform", "claude", "prompt", "turn 1", "access_mode", "full_access", "worker_id", "pc-online",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	r1 := readFakeCwdReport(t, cwdFile)

	// Attempt to switch to an offline/unknown worker -> must return 409 WORKER_OFFLINE.
	_, err = m.ContinueSession(h, s.ID, "switch to missing worker", ContinueOptions{
		Actor:          "alice",
		WorkerExplicit: true,
		WorkerID:       "pc-offline",
	})
	if err == nil {
		t.Fatalf("expected error for offline worker, got nil")
	}
	var se *Error
	if !errors.As(err, &se) {
		t.Fatalf("expected *sessions.Error, got %T (%v)", err, err)
	}
	if se.Status != 409 || se.Code != "WORKER_OFFLINE" {
		t.Fatalf("got status=%d code=%q, want 409 WORKER_OFFLINE", se.Status, se.Code)
	}

	// Existing waiting stream must still be alive with the exact same PID, and meta must be untouched!
	if !m.IsActive(s) || m.streamTurnState(s) != "waiting" {
		t.Fatalf("waiting stream was killed by failed worker switch: active=%v turn_state=%q",
			m.IsActive(s), m.streamTurnState(s))
	}
	if pid := int(intOr(metaOf(m, s, "pid"), 0)); pid != r1.PID {
		t.Fatalf("stream pid changed from %d to %d", r1.PID, pid)
	}
	rw, _ := metaOf(m, s, "remote_worker").(*pyjson.Object)
	if rw == nil || strOr(rw.Value("id")) != "pc-online" || strOr(rw.Value("mirror_dir")) != mirrorDir {
		t.Fatalf("meta remote_worker mutated on offline error: %v", rw)
	}
	if got := strOr(metaOf(m, s, "session_type")); got != "remote_worker" {
		t.Fatalf("meta session_type = %q, want remote_worker", got)
	}
}

func TestContinueKeepExistingRemoteWorkerWhenNotExplicit(t *testing.T) {
	m, cwdFile := workerTestManager(t)
	mirrorDir := t.TempDir()
	h := &Hooks{
		ResolveWorker: func(actor, workerID string) (string, string, string, bool, bool) {
			if workerID == "pc-1" {
				return mirrorDir, "Workstation 1", "linux", true, true
			}
			return "", "", "", false, false
		},
	}

	s, err := m.Start(h, pyjson.NewObject(
		"platform", "claude", "prompt", "turn 1", "access_mode", "full_access", "worker_id", "pc-1",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	// Stop the parked stream so turn 2 spawns a fresh process from meta.
	m.stopStream(s)
	waitFor(t, "stream stopped", func() bool { return !m.IsActive(s) })

	// Continue without WorkerExplicit -> must keep pc-1 and spawn in mirrorDir.
	if _, err := m.ContinueSession(h, s.ID, "turn 2 keep pc-1", ContinueOptions{
		Actor: "alice",
	}); err != nil {
		t.Fatalf("ContinueSession keep worker: %v", err)
	}
	waitFor(t, "turn 2 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	r2 := readFakeCwdReport(t, cwdFile)
	sameDir(t, r2.Cwd, mirrorDir)
	if r2.WorkerID != "pc-1" {
		t.Fatalf("turn 2 ARK_WORKER_ID = %q, want pc-1", r2.WorkerID)
	}
}
