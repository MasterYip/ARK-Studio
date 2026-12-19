// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/platform/clock"
)

func gpuAlignTestApp(t *testing.T, probeRunner gpu.Runner) (*App, string, string) {
	t.Helper()
	isolateTestEnv(t)
	root := t.TempDir()
	cfgPath := filepath.Join(root, "gpu_servers.yaml")
	cfg := `enabled: true
defaults:
  user: alice
servers:
  - name: srv-a
    host: a.example.internal
    tags: [a100]
  - name: srv-b
    host: b.example.internal
    scope: project
queue:
  enabled: true
  poll_seconds: 300
  min_free_memory_mb: 0
  max_utilization_pct: 100
`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(root, "queue.sqlite3"))
	t.Setenv("ARK_GPU_PROBE", "")
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		NoDemo:       true,
		SessionsRoot: filepath.Join(root, "sessions"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	t.Cleanup(func() { app.gpu().Close() })
	app.Bind("127.0.0.1", 8765)

	svc := app.gpu()
	svc.Replay = true
	if probeRunner != nil {
		svc.Runner = probeRunner
	} else {
		svc.Runner = func(server *pyjson.Object, timeout int) gpu.CommandResult {
			return gpu.CommandResult{Stdout: "0, RTX 4090, 24564, 1000, 10\n1, RTX 4090, 24564, 18000, 88\n"}
		}
	}
	svc.SystemRunner = func(server *pyjson.Object, timeout int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "__ARK_LOAD__\n0.5 0.4 0.3\n__ARK_NPROC__\n8\n__ARK_CPU__\n82.0 id\n"}
	}

	created := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "GPU Align"}, nil)
	if created.code != 200 {
		t.Fatalf("create project: %d %s", created.code, created.raw)
	}
	summary, _ := created.body["summary"].(map[string]any)
	pid, _ := summary["id"].(string)
	projectPath, _ := summary["path"].(string)
	if pid == "" || projectPath == "" {
		t.Fatalf("missing project id/path: %s", created.raw)
	}
	registerGPU(t, projectPath, "srv-a")
	return app, pid, projectPath
}

func TestSupportEndpointCountsActiveGPUJobs(t *testing.T) {
	app, pid, _ := gpuAlignTestApp(t, nil)
	svc := app.gpu()
	if !svc.StartConfiguredQueue() {
		t.Fatal("failed to start configured GPU queue")
	}
	q := svc.QueueIfStarted()
	if q == nil {
		t.Fatal("queue not started")
	}
	q.ProbeRunner = func(server *pyjson.Object, timeout int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "0, RTX 4090, 24564, 100, 0\n"}
	}
	q.CommandRunner = func(server *pyjson.Object, command string, timeout int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "4242\n"}
	}

	// Submit 1 running job (via Tick) and 1 queued job on srv-a.
	if _, err := svc.QueueSubmitFor(gpu.Scope{Registered: []string{"srv-a"}, Admin: true},
		pyjson.NewObject("command", "python train.py", "server", "srv-a", "min_free_memory_mb", int64(1)),
		"local", pid, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueSubmitFor(gpu.Scope{Registered: []string{"srv-a"}, Admin: true},
		pyjson.NewObject("command", "python eval.py", "server", "srv-a", "min_free_memory_mb", int64(1)),
		"local", pid, "", ""); err != nil {
		t.Fatal(err)
	}

	supportCache.Range(func(k, _ any) bool { supportCache.Delete(k); return true })
	res := gpuCall(t, app, "GET", "/api/project/support", nil, map[string]string{"X-ARK-Project": pid})
	if res.code != 200 {
		t.Fatalf("support: %d %s", res.code, res.raw)
	}
	hosts, _ := res.body["hosts"].([]any)
	var srvA map[string]any
	for _, raw := range hosts {
		m, _ := raw.(map[string]any)
		if m["kind"] == "gpu-server" && m["label"] == "srv-a" {
			srvA = m
			break
		}
	}
	if srvA == nil {
		t.Fatalf("gpu-server srv-a missing from support hosts: %s", res.raw)
	}
	jobs, _ := srvA["jobs"].(map[string]any)
	if jobs == nil || jobs["running"] != float64(1) || jobs["queued"] != float64(1) {
		t.Fatalf("support host srv-a jobs = %v, want running=1 queued=1 (raw=%s)", jobs, res.raw)
	}
}

func TestRuntimePulseErroredGPUJobsAndNoActiveTruncation(t *testing.T) {
	app, pid, _ := gpuAlignTestApp(t, nil)
	svc := app.gpu()
	if !svc.StartConfiguredQueue() {
		t.Fatal("failed to start configured GPU queue")
	}
	q := svc.QueueIfStarted()
	q.ProbeRunner = func(server *pyjson.Object, timeout int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "0, RTX 4090, 24564, 100, 0\n"}
	}
	q.CommandRunner = func(server *pyjson.Object, command string, timeout int) gpu.CommandResult {
		return gpu.CommandResult{ReturnCode: 1, ErrorKind: "command_failed", Message: "boom"}
	}

	// 1) An errored GPU job must count in pulse.gpu.failed, appear in gpu.items, and set health=alert (gpu_failed).
	if _, err := svc.QueueSubmitFor(gpu.Scope{Registered: []string{"srv-a"}, Admin: true},
		pyjson.NewObject("command", "python crash.py", "server", "srv-a", "min_free_memory_mb", int64(1)),
		"local", pid, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}

	ov := gpuCall(t, app, "GET", "/api/project/overview", nil, map[string]string{"X-ARK-Project": pid})
	if ov.code != 200 {
		t.Fatalf("overview: %d %s", ov.code, ov.raw)
	}
	pulse, _ := ov.body["runtime_pulse"].(map[string]any)
	if pulse["health"] != "alert" || pulse["health_reason"] != "gpu_failed" {
		t.Fatalf("errored GPU job did not trigger alert/gpu_failed: health=%v reason=%v", pulse["health"], pulse["health_reason"])
	}
	gp, _ := pulse["gpu"].(map[string]any)
	if gp["failed"] != float64(1) {
		t.Fatalf("pulse.gpu.failed = %v, want 1", gp["failed"])
	}
	items, _ := gp["items"].([]any)
	if len(items) != 0 {
		t.Fatalf("pulse.gpu.items = %v, want no failed job in the panel", items)
	}

	// 2) Submit a running job, then 55 newer queued/canceled jobs — verify running job is never truncated by Limit:50!
	q.CommandRunner = func(server *pyjson.Object, command string, timeout int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "9001\n"}
	}
	runningJob, err := svc.QueueSubmitFor(gpu.Scope{Registered: []string{"srv-a"}, Admin: true},
		pyjson.NewObject("command", "python long_train.py", "server", "srv-a", "min_free_memory_mb", int64(1)),
		"local", pid, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	runningID := pyjson.Str(runningJob.Value("id"))

	// Create 55 newer canceled jobs so Limit:50 alone would push runningJob out of the top 50.
	base := clock.Now()
	for i := 0; i < 55; i++ {
		ts := base.Add(time.Duration(i+1) * time.Second)
		clock.SetReplay(&ts)
		j, err := svc.QueueSubmitFor(gpu.Scope{Registered: []string{"srv-a"}, Admin: true},
			pyjson.NewObject("command", fmt.Sprintf("echo short-%d", i), "server", "srv-a"),
			"local", pid, "", "")
		if err != nil {
			clock.SetReplay(nil)
			t.Fatal(err)
		}
		if _, err := svc.QueueCancel(pyjson.Str(j.Value("id"))); err != nil {
			clock.SetReplay(nil)
			t.Fatal(err)
		}
	}
	clock.SetReplay(nil)

	ov2 := gpuCall(t, app, "GET", "/api/project/overview", nil, map[string]string{"X-ARK-Project": pid})
	if ov2.code != 200 {
		t.Fatalf("overview2: %d %s", ov2.code, ov2.raw)
	}
	gp2 := ov2.body["runtime_pulse"].(map[string]any)["gpu"].(map[string]any)
	if gp2["running"] != float64(1) {
		t.Fatalf("old running job truncated! pulse.gpu.running = %v, want 1", gp2["running"])
	}
	foundRunning := false
	for _, raw := range gp2["items"].([]any) {
		if m, _ := raw.(map[string]any); m["id"] == runningID {
			foundRunning = true
		}
	}
	if !foundRunning {
		t.Fatalf("running job %s missing from pulse.gpu.items: %v", runningID, gp2["items"])
	}
}

func TestRuntimePulseWarmGPUProbeTriggersOnStaleOrMissing(t *testing.T) {
	var runs atomic.Int32
	app, pid, projectPath := gpuAlignTestApp(t, func(server *pyjson.Object, timeout int) gpu.CommandResult {
		runs.Add(1)
		return gpu.CommandResult{Stdout: "0, RTX 4090, 24564, 1000, 10\n"}
	})

	// Clear warm throttle state for clean test isolation.
	gpuWarmMu.Lock()
	gpuWarmAtBy = map[string]time.Time{}
	gpuWarmInFlight = map[string]bool{}
	gpuWarmMu.Unlock()

	// Initial overview with empty cache triggers async warm probe for srv-a.
	if r := gpuCall(t, app, "GET", "/api/project/overview", nil, map[string]string{"X-ARK-Project": pid}); r.code != 200 {
		t.Fatalf("overview1: %d %s", r.code, r.raw)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runs.Load() != 1 {
		t.Fatalf("expected 1 warm probe run, got %d", runs.Load())
	}

	// Register a second server srv-b: srv-a is cached, srv-b is MISSING -> must trigger warm probe!
	registerGPU(t, projectPath, "srv-a", "srv-b")
	if r := gpuCall(t, app, "GET", "/api/project/overview", nil, map[string]string{"X-ARK-Project": pid}); r.code != 200 {
		t.Fatalf("overview2: %d %s", r.code, r.raw)
	}
	deadline = time.Now().Add(2 * time.Second)
	for runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runs.Load() < 3 {
		t.Fatalf("missing scoped server srv-b did not trigger warm probe (runs=%d)", runs.Load())
	}

	// Advance clock by 30s (>25s): cached servers are now stale -> must trigger warm probe again!
	future := time.Now().Add(30 * time.Second)
	clock.SetReplay(&future)
	defer clock.SetReplay(nil)
	before := runs.Load()
	if r := gpuCall(t, app, "GET", "/api/project/overview", nil, map[string]string{"X-ARK-Project": pid}); r.code != 200 {
		t.Fatalf("overview3: %d %s", r.code, r.raw)
	}
	deadline = time.Now().Add(2 * time.Second)
	for runs.Load() <= before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runs.Load() <= before {
		t.Fatalf("stale (>25s) cached servers did not trigger warm probe (before=%d after=%d)", before, runs.Load())
	}
}
