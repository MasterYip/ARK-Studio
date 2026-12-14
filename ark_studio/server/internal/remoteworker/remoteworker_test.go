// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/wsock"
)

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for: %s", timeout, desc)
}

func TestSafeRelPathAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape_dir")); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{"", ".", "..", "../a.txt", "/etc/passwd", "a/../../b", "escape_dir/secret.txt", "a\x00b"} {
		if _, _, err := SafeRelPath(root, bad); err == nil {
			t.Errorf("expected SafeRelPath(%q) to fail", bad)
		}
	}
	rel, full, err := SafeRelPath(root, "src/main.go")
	if err != nil || rel != "src/main.go" || !strings.HasSuffix(full, filepath.Join("src", "main.go")) {
		t.Fatalf("unexpected SafeRelPath result: rel=%q full=%q err=%v", rel, full, err)
	}
}

func TestEndToEndMirrorAndNonBlockingJobsOverHTTPS(t *testing.T) {
	localDir := t.TempDir()
	mirrorRoot := t.TempDir()

	// Seed local PC directory with an existing file + an ignored folder.
	if err := os.MkdirAll(filepath.Join(localDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(localDir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "src", "hello.txt"), []byte("from-laptop-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "node_modules", "pkg", "junk.js"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}

	hub := NewHub(mirrorRoot)
	hub.SetSyncInterval(60 * time.Millisecond)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/v1/workers/ws" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer arka_dev_token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := wsock.Accept(w, r)
		if err != nil {
			return
		}
		_ = hub.ServeConn(r.Context(), conn, "MasterYip")
	}))
	defer srv.Close()

	client, err := NewClient(ClientConfig{
		ServerURL:    srv.URL,
		Token:        "arka_dev_token",
		Dir:          localDir,
		WorkerID:     "macbook-pro",
		Name:         "MyMacBook",
		AllowExec:    true,
		SyncInterval: 60 * time.Millisecond,
		TLSConfig:    &tls.Config{InsecureSkipVerify: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	clientDone := make(chan error, 1)
	go func() { clientDone <- client.RunOnce(ctx) }()
	defer func() {
		cancel()
		<-clientDone
	}()

	// 1. Wait for worker online and initial file mirrored to server.
	var info WorkerInfo
	waitUntil(t, 4*time.Second, "worker online and initial file synced", func() bool {
		var ok bool
		info, ok = hub.GetWorker("MasterYip", "macbook-pro")
		if !ok || !info.Online {
			return false
		}
		b, err := os.ReadFile(filepath.Join(info.MirrorDir, "src", "hello.txt"))
		return err == nil && string(b) == "from-laptop-v1"
	})

	// Ignored directory must NOT be mirrored.
	if _, err := os.Stat(filepath.Join(info.MirrorDir, "node_modules")); !os.IsNotExist(err) {
		t.Fatalf("node_modules should be ignored, got err=%v", err)
	}

	// 2. Server-side agent writes directly on server mirror_dir (0ms native I/O) -> appears on laptop!
	agentFile := filepath.Join(info.MirrorDir, "src", "agent_patch.txt")
	if err := os.WriteFile(agentFile, []byte("written-by-server-agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, "server edit mirrored to local PC", func() bool {
		b, err := os.ReadFile(filepath.Join(localDir, "src", "agent_patch.txt"))
		return err == nil && string(b) == "written-by-server-agent"
	})

	// 3. Local PC edits file -> mirrored back to server mirror_dir!
	if err := os.WriteFile(filepath.Join(localDir, "src", "hello.txt"), []byte("from-laptop-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, "local PC edit mirrored to server", func() bool {
		b, err := os.ReadFile(filepath.Join(info.MirrorDir, "src", "hello.txt"))
		return err == nil && string(b) == "from-laptop-v2"
	})

	// 4. Server-side agent deletes file -> deleted on local PC!
	if err := os.Remove(agentFile); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, "server delete mirrored to local PC", func() bool {
		_, err := os.Stat(filepath.Join(localDir, "src", "agent_patch.txt"))
		return os.IsNotExist(err)
	})

	// 5. Non-blocking concurrent async jobs: start slow job + fast job; StartJob returns immediately!
	t0 := time.Now()
	slowJob, err := hub.StartJob("MasterYip", "macbook-pro", StartJobRequest{
		Cmd: "echo slow-started && sleep 30",
	})
	if err != nil {
		t.Fatalf("StartJob slow failed: %v", err)
	}
	if time.Since(t0) > 500*time.Millisecond {
		t.Fatalf("StartJob blocked for %s", time.Since(t0))
	}
	if slowJob.Status != JobStatusRunning {
		t.Fatalf("expected running slow job, got %s", slowJob.Status)
	}

	fastJob, err := hub.StartJob("MasterYip", "macbook-pro", StartJobRequest{
		Cmd:    "cat hello.txt",
		CwdRel: "src",
	})
	if err != nil {
		t.Fatalf("StartJob fast failed: %v", err)
	}

	// Fast job completes while slow job is STILL running (proves multiplexed non-blocking exec!).
	var fastSnap JobSnapshot
	waitUntil(t, 4*time.Second, "fast job completes while slow job runs", func() bool {
		var gerr error
		fastSnap, gerr = hub.GetJob("MasterYip", "macbook-pro", fastJob.ID, 0)
		return gerr == nil && fastSnap.Status == JobStatusDone
	})
	if strings.TrimSpace(fastSnap.Output) != "from-laptop-v2" || fastSnap.ExitCode == nil || *fastSnap.ExitCode != 0 {
		t.Fatalf("unexpected fast job output=%q exit=%v", fastSnap.Output, fastSnap.ExitCode)
	}

	// Verify slow job streamed initial line and can be killed cleanly.
	waitUntil(t, 3*time.Second, "slow job streams output", func() bool {
		s, gerr := hub.GetJob("MasterYip", "macbook-pro", slowJob.ID, 0)
		return gerr == nil && strings.Contains(s.Output, "slow-started")
	})
	if err := hub.KillJob("MasterYip", "macbook-pro", slowJob.ID); err != nil {
		t.Fatalf("KillJob failed: %v", err)
	}
	waitUntil(t, 4*time.Second, "slow job marked killed", func() bool {
		s, gerr := hub.GetJob("MasterYip", "macbook-pro", slowJob.ID, 0)
		return gerr == nil && s.Status == JobStatusKilled
	})
}

func TestMirrorIgnoresDemoDirectories(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{
		"src/app.go",
		".demo/cache.bin",
		".demo-template/seed.json",
		".demo-build-3782881870/assets/big.png",
		"nested/.demo-build-99/out.txt",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("payload"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := NewMirrorEngine(root)
	found, _, err := m.Scan()
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found["src/app.go"].Path != "src/app.go" {
		t.Fatalf("expected only src/app.go after ignoring .demo* dirs, got %v", found)
	}
}

func TestMirrorScanCooldownForceAndIdleBackoff(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewMirrorEngine(root)
	m.MinScanInterval = 5 * time.Second

	first, _, err := m.Scan()
	if err != nil || len(first) != 1 {
		t.Fatalf("first scan: %v len=%d", err, len(first))
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Within MinScanInterval, Scan() returns cached manifest without re-walking disk.
	cached, _, err := m.Scan()
	if err != nil || len(cached) != 1 {
		t.Fatalf("expected cached scan len=1 within cooldown, got %d err=%v", len(cached), err)
	}
	// ScanForce() bypasses cooldown and sees b.txt immediately.
	forced, _, err := m.ScanForce()
	if err != nil || len(forced) != 2 {
		t.Fatalf("expected forced scan len=2, got %d err=%v", len(forced), err)
	}

	// Idle watch interval doubles up to cap and resets on changes.
	base := 2 * time.Second
	if got := nextWatchInterval(base, base, false); got != 4*time.Second {
		t.Fatalf("idle step 1 = %v, want 4s", got)
	}
	if got := nextWatchInterval(base, 4*time.Second, false); got != 8*time.Second {
		t.Fatalf("idle step 2 = %v, want 8s", got)
	}
	if got := nextWatchInterval(base, 8*time.Second, false); got != 8*time.Second {
		t.Fatalf("idle cap = %v, want 8s", got)
	}
	if got := nextWatchInterval(base, 8*time.Second, true); got != base {
		t.Fatalf("active reset = %v, want %v", got, base)
	}
	if got := nextWatchInterval(50*time.Millisecond, 50*time.Millisecond, false); got != 50*time.Millisecond {
		t.Fatalf("fast test interval should not back off, got %v", got)
	}
}
