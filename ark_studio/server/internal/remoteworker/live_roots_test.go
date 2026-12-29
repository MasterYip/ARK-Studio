// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/wsock"
)

func startHubServer(t *testing.T, hub *Hub, ownerHeader bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var conns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := wsock.Accept(w, r)
		if err != nil {
			return
		}
		conns.Add(1)
		owner := "alice"
		if ownerHeader {
			if h := strings.TrimSpace(r.Header.Get("X-Test-Owner")); h != "" {
				owner = h
			}
		}
		_ = hub.ServeConn(r.Context(), conn, owner)
	}))
	t.Cleanup(srv.Close)
	return srv, &conns
}

func waitWorkerOnline(t *testing.T, hub *Hub, sc DeviceAccessScope, id string) WorkerInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if info, ok := hub.GetVisibleWorker(sc, id); ok && info.Online {
			return info
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("worker %q did not come online in time", id)
	return WorkerInfo{}
}

func waitCondition(t *testing.T, msg string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", msg)
}

func TestHotUpdateWorkRootsNoReconnect(t *testing.T) {
	mirrorRoot := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirA, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "b.txt"), []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}

	hub := NewHub(mirrorRoot)
	hub.SetSyncInterval(50 * time.Millisecond)
	srv, conns := startHubServer(t, hub, false)
	sc := DeviceAccessScope{Actor: "alice"}

	client, err := NewClient(ClientConfig{
		ServerURL:    srv.URL,
		WorkerID:     "pc-live-1",
		Name:         "Live PC",
		Mode:         ModeHybrid,
		Dir:          dirA,
		WorkRoots:    []string{dirA},
		StateDir:     stateDir,
		AllowExec:    true,
		SyncInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = client.Run(ctx)
		close(done)
	}()

	waitWorkerOnline(t, hub, sc, "pc-live-1")
	if got := conns.Load(); got != 1 {
		t.Fatalf("expected 1 WS connection, got %d", got)
	}

	// dirB must be rejected before hot-add.
	if _, err := hub.FSRead(ctx, sc, "pc-live-1", FSReadPayload{Path: filepath.Join(dirB, "b.txt")}); err == nil {
		t.Fatal("expected dirB read to fail before hot-add")
	}

	// Hot-add dirB while keeping dirA as mirror_dir.
	mirrorA := dirA
	if err := client.ApplyConfigUpdate(ctx, ControlConfigUpdate{
		Type:      "config.update",
		WorkRoots: []string{dirA, dirB},
		MirrorDir: &mirrorA,
	}); err != nil {
		t.Fatalf("ApplyConfigUpdate(add dirB): %v", err)
	}

	waitCondition(t, "dirB advertised in capabilities.work_roots", func() bool {
		info, ok := hub.GetVisibleWorker(sc, "pc-live-1")
		return ok && info.Capabilities != nil && len(info.Capabilities.WorkRoots) == 2
	})
	rd, err := hub.FSRead(ctx, sc, "pc-live-1", FSReadPayload{Path: filepath.Join(dirB, "b.txt")})
	if err != nil || rd.Content != "beta" {
		t.Fatalf("expected hot-added dirB read = beta, got %+v err=%v", rd, err)
	}
	if got := conns.Load(); got != 1 {
		t.Fatalf("hot-add must NOT reconnect WS; got %d connections", got)
	}
	cancel()
	<-done
}

func TestHotUpdateRemovePrimaryDirSwapsMirror(t *testing.T) {
	mirrorRoot := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirA, "only-a.txt"), []byte("from-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "only-b.txt"), []byte("from-b"), 0o644); err != nil {
		t.Fatal(err)
	}

	hub := NewHub(mirrorRoot)
	hub.SetSyncInterval(50 * time.Millisecond)
	srv, conns := startHubServer(t, hub, false)
	sc := DeviceAccessScope{Actor: "alice"}

	client, err := NewClient(ClientConfig{
		ServerURL:    srv.URL,
		WorkerID:     "pc-swap-1",
		Name:         "Swap PC",
		Mode:         ModeHybrid,
		Dir:          dirA,
		WorkRoots:    []string{dirA, dirB},
		StateDir:     stateDir,
		AllowExec:    true,
		SyncInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = client.Run(ctx)
		close(done)
	}()

	info := waitWorkerOnline(t, hub, sc, "pc-swap-1")
	waitCondition(t, "initial mirror synced only-a.txt", func() bool {
		_, err := os.Stat(filepath.Join(info.MirrorDir, "only-a.txt"))
		return err == nil
	})

	// Remove primary dirA; dirB becomes the new mirror_dir without reconnect.
	mirrorB := dirB
	if err := client.ApplyConfigUpdate(ctx, ControlConfigUpdate{
		Type:      "config.update",
		WorkRoots: []string{dirB},
		MirrorDir: &mirrorB,
	}); err != nil {
		t.Fatalf("ApplyConfigUpdate(swap to dirB): %v", err)
	}

	waitCondition(t, "mirror swapped to dirB (only-b.txt present, only-a.txt pruned)", func() bool {
		_, errB := os.Stat(filepath.Join(info.MirrorDir, "only-b.txt"))
		_, errA := os.Stat(filepath.Join(info.MirrorDir, "only-a.txt"))
		cur, ok := hub.GetVisibleWorker(sc, "pc-swap-1")
		return ok && cur.RootName == filepath.Base(dirB) && errB == nil && os.IsNotExist(errA)
	})
	// dirA must now be rejected.
	if _, err := hub.FSRead(ctx, sc, "pc-swap-1", FSReadPayload{Path: filepath.Join(dirA, "only-a.txt")}); err == nil {
		t.Fatal("expected removed dirA read to be rejected")
	}
	if got := conns.Load(); got != 1 {
		t.Fatalf("primary dir swap must NOT reconnect WS; got %d connections", got)
	}
	cancel()
	<-done
}

func TestLegacyIDRedirectAndIsolation(t *testing.T) {
	mirrorRoot := t.TempDir()
	hub := NewHub(mirrorRoot)

	// Seed offline ghost worker for alice (same owner -> allowed to redirect)
	// and offline worker for bob (different owner -> MUST refuse redirect).
	hub.mu.Lock()
	hub.workers["pc-alice-legacy1"] = &workerState{
		id: "pc-alice-legacy1", name: "OldAlice", owner: "alice",
		mode: ModeHybrid, scope: ScopePersonal, online: false,
		jobs: map[string]*jobRecord{}, pendingRPC: map[string]chan Envelope{},
	}
	hub.workers["pc-bob-owned"] = &workerState{
		id: "pc-bob-owned", name: "BobBox", owner: "bob",
		mode: ModeHybrid, scope: ScopePersonal, online: false,
		jobs: map[string]*jobRecord{}, pendingRPC: map[string]chan Envelope{},
	}
	hub.mu.Unlock()

	srv, _ := startHubServer(t, hub, true)
	aliceSC := DeviceAccessScope{Actor: "alice"}
	bobSC := DeviceAccessScope{Actor: "bob"}

	// Start an online worker for alice that must NOT be hijacked either.
	onlineOther, err := NewClient(ClientConfig{
		ServerURL: srv.URL,
		WorkerID:  "pc-alice-online2",
		Mode:      ModeDevice,
		WorkRoots: []string{t.TempDir()},
		StateDir:  t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go onlineOther.Run(ctx)
	waitWorkerOnline(t, hub, aliceSC, "pc-alice-online2")

	// Start primary worker claiming all three IDs as legacy_ids.
	primary, err := NewClient(ClientConfig{
		ServerURL: srv.URL,
		WorkerID:  "pc-alice-main",
		Mode:      ModeDevice,
		WorkRoots: []string{t.TempDir()},
		LegacyIDs: []string{"pc-alice-legacy1", "pc-bob-owned", "pc-alice-online2"},
		StateDir:  t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	go primary.Run(ctx)
	waitWorkerOnline(t, hub, aliceSC, "pc-alice-main")

	// Same-owner offline ghost ID redirects to primary across all lookup APIs.
	if info, ok := hub.GetVisibleWorker(aliceSC, "pc-alice-legacy1"); !ok || info.ID != "pc-alice-main" {
		t.Fatalf("expected legacy redirect to pc-alice-main, got ok=%v info=%+v", ok, info)
	}
	if owner, _, _, ok := hub.WorkerMeta("pc-alice-legacy1"); !ok || owner != "alice" {
		t.Fatalf("WorkerMeta legacy redirect failed: owner=%q ok=%v", owner, ok)
	}
	if _, ok := hub.lookupOwned("alice", "pc-alice-legacy1"); !ok {
		t.Fatal("lookupOwned should resolve legacy ID")
	}
	if _, ok := hub.lookupByID("pc-alice-legacy1"); !ok {
		t.Fatal("lookupByID should resolve legacy ID")
	}

	// Cross-owner legacy ID MUST stay isolated.
	if info, ok := hub.GetVisibleWorker(bobSC, "pc-bob-owned"); !ok || info.ID != "pc-bob-owned" {
		t.Fatalf("bob's device was hijacked: ok=%v info=%+v", ok, info)
	}
	if _, ok := hub.GetVisibleWorker(aliceSC, "pc-bob-owned"); ok {
		t.Fatal("alice must not access bob's ID via legacy_ids")
	}

	// Online same-owner ID MUST NOT be hijacked.
	if info, ok := hub.GetVisibleWorker(aliceSC, "pc-alice-online2"); !ok || info.ID != "pc-alice-online2" {
		t.Fatalf("online device was hijacked: ok=%v info=%+v", ok, info)
	}

	// Registry persistence must survive restart.
	restarted := NewHub(mirrorRoot)
	if info, ok := restarted.GetVisibleWorker(aliceSC, "pc-alice-legacy1"); !ok || info.ID != "pc-alice-main" {
		t.Fatalf("expected persisted legacy redirect after restart, got ok=%v info=%+v", ok, info)
	}
	// ForgetDevice via legacy ID cleans up primary and redirects.
	if err := restarted.ForgetDevice("alice", "pc-alice-legacy1"); err != nil {
		t.Fatalf("ForgetDevice via legacy ID: %v", err)
	}
	if _, ok := restarted.GetVisibleWorker(aliceSC, "pc-alice-main"); ok {
		t.Fatal("expected primary deleted after ForgetDevice via legacy ID")
	}
}

func TestAllowUnrestrictedFSAndSymlinkJail(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlink jail test")
	}
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	danglingTarget := filepath.Join(outside, "does-not-exist-yet.txt")
	if err := os.Symlink(danglingTarget, filepath.Join(root, "dangling-link")); err != nil {
		t.Fatal(err)
	}
	relDanglingDir := filepath.Join(root, "rel-dangling-dir")
	if err := os.Symlink(filepath.Join("..", filepath.Base(outside), "missing-dir"), relDanglingDir); err != nil {
		t.Fatal(err)
	}

	// 1. Default AllowUnrestrictedFS=false strictly jails fs ops.
	mirrorRoot := t.TempDir()
	hub := NewHub(mirrorRoot)
	srv, _ := startHubServer(t, hub, false)
	sc := DeviceAccessScope{Actor: "alice"}

	jailed, err := NewClient(ClientConfig{
		ServerURL: srv.URL,
		WorkerID:  "pc-jailed",
		Mode:      ModeDevice,
		WorkRoots: []string{root},
		StateDir:  t.TempDir(),
		AllowExec: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if jailed.isUnrestrictedFS() {
		t.Fatal("AllowUnrestrictedFS must default to false")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go jailed.Run(ctx)

	info := waitWorkerOnline(t, hub, sc, "pc-jailed")
	if info.AllowUnrestrictedFS || slices.Contains(info.CapabilitiesList, "fs_unrestricted") {
		t.Fatalf("jailed worker must not advertise unrestricted fs: %+v", info)
	}

	// Dangling symlink escape on fs.write and fs.stat must fail!
	if _, err := hub.FSWrite(ctx, sc, "pc-jailed", FSWritePayload{Path: "dangling-link", Content: "pwn"}); err == nil {
		t.Fatal("expected dangling symlink write escape to be rejected")
	}
	if _, err := os.Stat(danglingTarget); !os.IsNotExist(err) {
		t.Fatalf("dangling symlink target must not have been created: err=%v", err)
	}
	if _, err := hub.FSStat(ctx, sc, "pc-jailed", FSStatPayload{Path: "dangling-link"}); err == nil {
		t.Fatal("expected dangling symlink stat escape to be rejected")
	}
	if _, err := hub.FSWrite(ctx, sc, "pc-jailed", FSWritePayload{Path: filepath.Join("rel-dangling-dir", "pwn.txt"), Content: "pwn"}); err == nil {
		t.Fatal("expected relative dangling dir symlink escape to be rejected")
	}
	// NUL byte and .. traversal must fail!
	if _, err := hub.FSRead(ctx, sc, "pc-jailed", FSReadPayload{Path: "ok\x00.txt"}); err == nil {
		t.Fatal("expected NUL byte path to be rejected")
	}
	if _, err := hub.FSRead(ctx, sc, "pc-jailed", FSReadPayload{Path: "../outside/secret.txt"}); err == nil {
		t.Fatal("expected .. traversal to be rejected")
	}
	if _, err := jailed.supervisor.ValidateWorkDir(filepath.Join(root, "dangling-link")); err == nil {
		t.Fatal("expected ComputeSupervisor.ValidateWorkDir to reject dangling symlink")
	}
	if _, err := jailed.supervisor.ValidateWorkDir("ok\x00dir"); err == nil {
		t.Fatal("expected ComputeSupervisor.ValidateWorkDir to reject NUL byte")
	}

	// 2. Explicit AllowUnrestrictedFS=true with empty roots (zero mirror, no "/" in caps or disks).
	full, err := NewClient(ClientConfig{
		ServerURL:           srv.URL,
		WorkerID:            "pc-full-fs",
		Mode:                ModeDevice,
		AllowUnrestrictedFS: true,
		StateDir:            t.TempDir(),
		AllowExec:           false,
	})
	if err != nil {
		t.Fatal(err)
	}
	go full.Run(ctx)
	fullInfo := waitWorkerOnline(t, hub, sc, "pc-full-fs")
	if !fullInfo.AllowUnrestrictedFS || !slices.Contains(fullInfo.CapabilitiesList, "fs_unrestricted") {
		t.Fatalf("expected unrestricted fs metadata, got %+v", fullInfo)
	}
	if fullInfo.MirrorDir != "" {
		t.Fatalf("unrestricted device mode must not mirror: %q", fullInfo.MirrorDir)
	}
	if fullInfo.Capabilities != nil && len(fullInfo.Capabilities.WorkRoots) != 0 {
		t.Fatalf("unrestricted empty roots must not inject '/' or cwd: %+v", fullInfo.Capabilities.WorkRoots)
	}
	tel := full.supervisor.ProbeTelemetry(ctx)
	if len(tel.Disks) != 0 {
		t.Fatalf("unrestricted empty roots must not report '/' disk telemetry: %+v", tel.Disks)
	}
	rd, err := hub.FSRead(ctx, sc, "pc-full-fs", FSReadPayload{Path: outsideFile})
	if err != nil || rd.Content != "outside-data" {
		t.Fatalf("expected unrestricted fs read outside roots, got %+v err=%v", rd, err)
	}
	// NUL byte is STILL rejected even when unrestricted.
	if _, err := hub.FSRead(ctx, sc, "pc-full-fs", FSReadPayload{Path: outsideFile + "\x00"}); err == nil {
		t.Fatal("expected NUL byte rejection even in unrestricted mode")
	}
}

func TestControlStdinConfigUpdate(t *testing.T) {
	mirrorRoot := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirB, "hello.txt"), []byte("from-stdin"), 0o644); err != nil {
		t.Fatal(err)
	}

	hub := NewHub(mirrorRoot)
	hub.SetSyncInterval(50 * time.Millisecond)
	srv, conns := startHubServer(t, hub, false)
	sc := DeviceAccessScope{Actor: "alice"}

	pr, pw := io.Pipe()
	client, err := NewClient(ClientConfig{
		ServerURL:     srv.URL,
		WorkerID:      "pc-stdin-1",
		Mode:          ModeHybrid,
		Dir:           dirA,
		WorkRoots:     []string{dirA},
		StateDir:      t.TempDir(),
		AllowExec:     false,
		ControlReader: pr,
		SyncInterval:  50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = client.Run(ctx)
		close(done)
	}()

	waitWorkerOnline(t, hub, sc, "pc-stdin-1")

	// Send config.update JSON line adding dirB, toggling allow_unrestricted_fs=true, allow_exec=true.
	line := `{"type":"config.update","work_roots":["` + filepath.ToSlash(dirA) + `","` + filepath.ToSlash(dirB) + `"],"mirror_dir":"` + filepath.ToSlash(dirA) + `","allow_unrestricted_fs":true,"allow_exec":true,"read_only":false,"legacy_ids":["pc-stdin-old"]}` + "\n"
	if _, err := io.WriteString(pw, line); err != nil {
		t.Fatal(err)
	}
	// Closing stdin (EOF) must NOT kill the worker!
	_ = pw.Close()

	waitCondition(t, "control-stdin update applied on hub", func() bool {
		info, ok := hub.GetVisibleWorker(sc, "pc-stdin-old")
		return ok && info.ID == "pc-stdin-1" && info.AllowUnrestrictedFS && info.AllowExec &&
			info.Capabilities != nil && len(info.Capabilities.WorkRoots) == 2
	})
	// Still alive after EOF and zero reconnects.
	time.Sleep(80 * time.Millisecond)
	if info, ok := hub.GetVisibleWorker(sc, "pc-stdin-1"); !ok || !info.Online {
		t.Fatalf("worker must stay online after control-stdin EOF: ok=%v info=%+v", ok, info)
	}
	if got := conns.Load(); got != 1 {
		t.Fatalf("expected 1 WS connection, got %d", got)
	}
	rd, err := hub.FSRead(ctx, sc, "pc-stdin-1", FSReadPayload{Path: filepath.Join(dirB, "hello.txt")})
	if err != nil || rd.Content != "from-stdin" {
		t.Fatalf("unexpected read result: %+v err=%v", rd, err)
	}
	cancel()
	<-done
}

func TestCanonicalDirDedupWindows(t *testing.T) {
	deduped := canonicalizeWorkRoots([]string{
		`E:\Repo\`,
		`e:/repo`,
		`C:\`,
		`c:/`,
		`\\Server\Share\Proj\`,
		`\\server\share\proj`,
	})
	if len(deduped) != 3 {
		t.Fatalf("expected 3 deduplicated Windows roots, got %v", deduped)
	}
	if canonicalDirKey(`E:\Repo\`) != canonicalDirKey(`e:/repo`) {
		t.Fatalf("expected identical canonical keys for E:\\Repo\\ and e:/repo")
	}
	if canonicalDirKey(`C:\`) != canonicalDirKey(`c:/`) {
		t.Fatalf("expected identical canonical keys for C:\\ and c:/")
	}
}

func TestInitialMirrorScanAsyncKeepsConnectionAlive(t *testing.T) {
	mirrorRoot := t.TempDir()
	workDir := t.TempDir()
	stateDir := t.TempDir()
	for i := 0; i < 40; i++ {
		name := filepath.Join(workDir, "f_"+string(rune('a'+(i%26)))+string(rune('0'+(i/26)))+".txt")
		if err := os.WriteFile(name, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	hub := NewHub(mirrorRoot)
	hub.SetSyncInterval(50 * time.Millisecond)
	hub.ReadTimeout = 500 * time.Millisecond
	hub.PingInterval = 100 * time.Millisecond
	srv, conns := startHubServer(t, hub, false)
	sc := DeviceAccessScope{Actor: "alice"}

	client, err := NewClient(ClientConfig{
		ServerURL:         srv.URL,
		WorkerID:          "pc-async-scan",
		Name:              "Async Scan PC",
		Mode:              ModeHybrid,
		Dir:               workDir,
		WorkRoots:         []string{workDir},
		StateDir:          stateDir,
		AllowExec:         false,
		SyncInterval:      50 * time.Millisecond,
		TelemetryInterval: 10 * time.Second,
		GPUProbeFn: func(context.Context) ([]GPUDeviceTelemetry, bool, error) {
			return nil, false, nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.RunOnce(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	waitWorkerOnline(t, hub, sc, "pc-async-scan")
	if ls, err := hub.FSList(ctx, sc, "pc-async-scan", FSListPayload{}); err != nil || ls.Error != "" {
		t.Fatalf("FSList failed during async initial scan: ls=%+v err=%v", ls, err)
	}
	waitCondition(t, "initial async manifest synced all 40 files", func() bool {
		info, ok := hub.GetVisibleWorker(sc, "pc-async-scan")
		return ok && info.Online && info.SyncedFiles == 40
	})
	time.Sleep(700 * time.Millisecond)
	if info, ok := hub.GetVisibleWorker(sc, "pc-async-scan"); !ok || !info.Online || conns.Load() != 1 {
		t.Fatalf("expected single persistent online connection, ok=%v info=%+v conns=%d", ok, info, conns.Load())
	}
}
