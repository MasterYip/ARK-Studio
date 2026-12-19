// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

// The GPU tab's Refresh (2026-11-27, "slower than the Resources tab"): the
// system query no longer waits for the GPU query, and probes of the same
// server that overlap share one run.

func TestProbeServerRunsSystemQueryAlongside(t *testing.T) {
	server := pyjson.NewObject("name", "box", "host", "box.example", "port", int64(22), "user", "u")
	const each = 300 * time.Millisecond
	gpuRunner := func(*pyjson.Object, int) CommandResult {
		time.Sleep(each)
		return CommandResult{Stdout: "0, RTX 4090, 24564, 1200, 3\n"}
	}
	sysRunner := func(*pyjson.Object, int) CommandResult {
		time.Sleep(each)
		return CommandResult{Stdout: "__ARK_LOAD__\n0.1 0.2 0.3\n__ARK_NPROC__\n8\n"}
	}
	started := time.Now()
	out, err := ProbeServer(server, gpuRunner, 5, sysRunner)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took >= 2*each-50*time.Millisecond {
		t.Fatalf("GPU and system queries ran one after the other: %v", took)
	}
	if !pyjson.Truthy(out.Value("ok")) || out.Value("system") == nil {
		t.Fatalf("probe: %s", pyjson.Dumps(out))
	}
	// A failed GPU query returns at once and drops the system result.
	fail := func(*pyjson.Object, int) CommandResult {
		return CommandResult{ReturnCode: 255, ErrorKind: "unreachable", Message: "no route"}
	}
	out, err = ProbeServer(server, fail, 5, sysRunner)
	if err != nil || pyjson.Truthy(out.Value("ok")) || out.Value("system") != nil {
		t.Fatalf("failed probe: %v %s", err, pyjson.Dumps(out))
	}
}

func TestProbeSharedJoinsAProbeInFlight(t *testing.T) {
	var s Service
	server := pyjson.NewObject("name", "box", "host", "box.example", "port", int64(22), "user", "u")
	var runs atomic.Int32
	release := make(chan struct{})
	runner := func(*pyjson.Object, int) CommandResult {
		runs.Add(1)
		<-release
		return CommandResult{Stdout: "0, RTX 4090, 24564, 1200, 3\n"}
	}
	var wg sync.WaitGroup
	results := make([]*pyjson.Object, 3)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], _ = s.probeShared(server, runner, 5, nil, nil)
		}(i)
	}
	// Let the three callers meet the first probe, then finish it.
	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := runs.Load(); n != 1 {
		t.Fatalf("overlapping probes of one server ran %d times", n)
	}
	for i, r := range results {
		if r == nil || !pyjson.Truthy(r.Value("ok")) {
			t.Fatalf("caller %d: %v", i, r)
		}
	}
	// Once it finished, the next probe runs again (no stale cache).
	if _, err := s.probeShared(server, func(*pyjson.Object, int) CommandResult {
		runs.Add(1)
		return CommandResult{Stdout: "0, RTX 4090, 24564, 1200, 3\n"}
	}, 5, nil, nil); err != nil || runs.Load() != 2 {
		t.Fatalf("later probe: %v runs=%d", err, runs.Load())
	}
	// Another timeout is another probe.
	if s.probing != nil && len(s.probing) != 0 {
		t.Fatalf("probes left in flight: %d", len(s.probing))
	}
}

func TestSSHArgvSharesConnections(t *testing.T) {
	server := pyjson.NewObject("name", "box", "host", "box.example", "port", int64(2222), "user", "u")
	saved := muxDir
	defer func() { muxDir = saved }()

	muxDir = t.TempDir()
	argv := strings.Join(BuildCommandArgv(server, "ssh", 8, "true"), " ")
	for _, want := range []string{"ControlMaster=auto", "ControlPersist=60", "ControlPath=", "-p 2222 -- u@box.example"} {
		if !strings.Contains(argv, want) {
			t.Fatalf("argv lacks %q: %s", want, argv)
		}
	}
	muxDir = ""
	if argv := strings.Join(BuildSSHArgv(server, "ssh", 8), " "); strings.Contains(argv, "ControlMaster") {
		t.Fatalf("sharing off: %s", argv)
	}
	if runtime.GOOS == "windows" && sshMuxDir() != "" {
		t.Fatal("Windows OpenSSH has no ControlMaster")
	}
	t.Setenv("ARK_GPU_SSH_MUX", "0")
	if sshMuxDir() != "" {
		t.Fatal("ARK_GPU_SSH_MUX=0 must turn sharing off")
	}
}

func TestSSHMuxDirRespectsUnixSocketLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Unix domain socket path test")
	}
	longTmp := "/var/lib/ark-studio/runtime/sys-cache/tmp"
	// With a deep TMPDIR in production, pickSSHMuxDir must skip it and return a short
	// private directory whose "<dir>/<40-byte %C>.<16-byte tmp>" fits <= 103 bytes.
	got := pickSSHMuxDir(longTmp, "", os.Getuid())
	if got == "" {
		t.Fatal("expected short fallback mux dir when TMPDIR is too long")
	}
	if strings.HasPrefix(got, longTmp) {
		t.Fatalf("pickSSHMuxDir must not choose over-long TMPDIR %q, got %q", longTmp, got)
	}
	if len(got) > maxSSHMuxDirLen {
		t.Fatalf("mux dir %q too long (%d > %d)", got, len(got), maxSSHMuxDirLen)
	}
	// Verify worst-case OpenSSH ControlPath temp bind path fits both macOS (103) and Linux (107).
	worstPath := got + "/" + strings.Repeat("a", 40) + "." + strings.Repeat("x", 16)
	if len(worstPath) > 103 {
		t.Fatalf("worst-case ControlPath %q exceeds 103-byte Unix socket limit: %d", worstPath, len(worstPath))
	}
	// When both TMPDIR and XDG_RUNTIME_DIR are over-long, still falls back to /tmp/ark-gpu-<uid>.
	got2 := pickSSHMuxDir(longTmp, longTmp+"/xdg-runtime-very-long", os.Getuid())
	if len(got2) == 0 || len(got2) > maxSSHMuxDirLen {
		t.Fatalf("expected /tmp fallback under %d bytes, got %q (%d)", maxSSHMuxDirLen, got2, len(got2))
	}
}

func TestSSHOptimizationsAndSystemParsing(t *testing.T) {
	server := pyjson.NewObject("name", "box", "host", "box.example", "port", int64(2222), "user", "u")
	argv := BuildCommandArgv(server, "ssh", 30, "echo hi")
	joined := strings.Join(argv, " ")
	if strings.Contains(joined, "bash -lc") {
		t.Fatalf("BuildCommandArgv must not use slow login shell bash -lc: %s", joined)
	}
	if !strings.Contains(joined, "bash -c ") || !strings.Contains(joined, `PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:$PATH"`) {
		t.Fatalf("BuildCommandArgv must use bash -c with safe PATH fallback: %s", joined)
	}
	if !strings.Contains(joined, "ConnectTimeout=5") {
		t.Fatalf("ConnectTimeout must be capped at 5s for 30s timeout: %s", joined)
	}
	if strings.Contains(SystemCommand, "--query-compute-apps=pid ") {
		t.Fatalf("SystemCommand must reuse $apps instead of running a duplicate compute-apps query")
	}
	if !strings.Contains(SystemCommand, "timeout -k 1 -s KILL 2 nvidia-smi pmon") {
		t.Fatalf("SystemCommand must cap pmon with timeout -k 1 -s KILL 2 and gate on non-empty apps")
	}
	if !strings.Contains(SystemCommand, "/proc/stat") {
		t.Fatalf("SystemCommand must use fast /proc/stat CPU sample")
	}
	// ParseSystem accepts both fast /proc/stat output and legacy top output.
	for name, cpuLine := range map[string]string{
		"proc_stat": "80.4 id",
		"top":       "%Cpu(s):  5.0 us,  2.0 sy,  0.0 ni, 80.4 id,  0.1 wa",
	} {
		sys, err := ParseSystem("__ARK_LOAD__\n0.5 0.4 0.3\n__ARK_NPROC__\n8\n__ARK_CPU__\n" + cpuLine + "\n")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := sys.Value("cpu_percent"); got != 19.6 {
			t.Errorf("%s: cpu_percent = %v, want 19.6", name, got)
		}
	}
}

func TestProbeServerContextCancelsSystemOnFastFail(t *testing.T) {
	server := pyjson.NewObject("name", "box", "host", "box.example", "port", int64(22), "user", "u")
	canceled := make(chan struct{})
	sysRunner := func(ctx context.Context, _ *pyjson.Object, _ int) CommandResult {
		<-ctx.Done()
		close(canceled)
		return CommandResult{ReturnCode: -1, ErrorKind: "canceled"}
	}
	failRunner := func(*pyjson.Object, int) CommandResult {
		return CommandResult{ReturnCode: 255, ErrorKind: "unreachable", Message: "refused", DurationMS: 12}
	}
	out, err := ProbeServerContext(context.Background(), server, failRunner, 5, sysRunner)
	if err != nil || pyjson.Truthy(out.Value("ok")) {
		t.Fatalf("expected fast fail: %v %s", err, pyjson.Dumps(out))
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("sysDone context was not canceled when primary runner failed fast")
	}
	// When primary succeeds fast and system takes longer, duration_ms reflects full wall time.
	okRunner := func(*pyjson.Object, int) CommandResult {
		return CommandResult{Stdout: "0, RTX 4090, 24564, 1200, 3\n", DurationMS: 5}
	}
	slowSys := func(_ context.Context, _ *pyjson.Object, _ int) CommandResult {
		time.Sleep(120 * time.Millisecond)
		return CommandResult{Stdout: "__ARK_LOAD__\n0.1 0.2 0.3\n__ARK_NPROC__\n8\n", DurationMS: 120}
	}
	out, err = ProbeServerContext(context.Background(), server, okRunner, 5, slowSys)
	if err != nil || !pyjson.Truthy(out.Value("ok")) {
		t.Fatalf("expected ok probe: %v %s", err, pyjson.Dumps(out))
	}
	if d, _ := out.Value("duration_ms").(int64); d < 100 {
		t.Fatalf("duration_ms = %d, want >= 100 reflecting sysDone wall time", d)
	}
}

func TestPerServerCacheMultiProjectOverviewAndSWR(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	cfg := `enabled: true
servers:
  - name: srv-a
    host: a.example.internal
  - name: srv-b
    host: b.example.internal
queue:
  enabled: true
  poll_seconds: 300
`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	t.Setenv("ARK_GPU_PROBE", "")

	var probeCalls atomic.Int32
	svc := &Service{
		ConfigPathOverride: cfgPath,
		Replay:             true,
		Runner: func(server *pyjson.Object, timeout int) CommandResult {
			probeCalls.Add(1)
			return CommandResult{Stdout: "0, RTX 4090, 24564, 100, 5\n"}
		},
		SystemRunner: func(server *pyjson.Object, timeout int) CommandResult {
			return CommandResult{Stdout: "__ARK_LOAD__\n0.5 0.4 0.3\n__ARK_NPROC__\n8\n__ARK_DF__\n/dev/sda1 1000000 100000 900000 10% /\n"}
		},
	}
	defer svc.Close()

	scA := Scope{Registered: []string{"srv-a"}, Admin: true}
	scB := Scope{Registered: []string{"srv-b"}, Admin: true}

	// Probe A, then probe B: per-server cache keeps BOTH without wiping A.
	if _, err := svc.ProbeFor(scA, nil, "pA"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProbeFor(scB, nil, "pB"); err != nil {
		t.Fatal(err)
	}
	if probeCalls.Load() != 2 {
		t.Fatalf("probeCalls = %d, want 2", probeCalls.Load())
	}
	ovA := svc.OverviewFor(scA, "pA")
	ovB := svc.OverviewFor(scB, "pB")
	if ovA.Value("gpus") != int64(1) || ovA.Value("free_gpus") != int64(1) || ovA.Value("probed_at") == nil {
		t.Fatalf("overview A wiped by B: %s", pyjson.Dumps(ovA))
	}
	if ovB.Value("gpus") != int64(1) || ovB.Value("free_gpus") != int64(1) || ovB.Value("probed_at") == nil {
		t.Fatalf("overview B missing summary: %s", pyjson.Dumps(ovB))
	}

	// DashboardFor uses SWR fresh cache (<15s) with ZERO extra probes.
	if _, err := svc.DashboardFor(scA, "pA"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProbeFor(scA, pyjson.NewObject("fresh", false), "pA"); err != nil {
		t.Fatal(err)
	}
	if probeCalls.Load() != 2 {
		t.Fatalf("fresh SWR hit should not re-probe, got %d calls", probeCalls.Load())
	}

	// Age srv-a to 30s (stale < 5m): DashboardFor returns cached immediately and triggers async refresh.
	svc.summaryMu.Lock()
	e := svc.serverCache["srv-a"]
	e.probedAt = clock.Now().Add(-30 * time.Second)
	svc.serverCache["srv-a"] = e
	svc.summaryMu.Unlock()

	if !svc.NeedsProbeRefresh(scA, 25*time.Second) {
		t.Fatal("NeedsProbeRefresh should be true for 30s-old cached server")
	}
	if svc.NeedsProbeRefresh(scB, 25*time.Second) {
		t.Fatal("NeedsProbeRefresh should be false for fresh srv-b")
	}

	if _, err := svc.DashboardFor(scA, "pA"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for probeCalls.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if probeCalls.Load() < 3 {
		t.Fatalf("stale SWR hit did not trigger background refresh (calls=%d)", probeCalls.Load())
	}
}

func TestQueueProbeConcurrentFeedsCacheAndReapsStaleStarting(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	cfg := `enabled: true
servers:
  - name: s1
    host: s1.example.internal
  - name: s2
    host: s2.example.internal
  - name: s3
    host: s3.example.internal
  - name: s4
    host: s4.example.internal
queue:
  enabled: true
  poll_seconds: 300
  min_free_memory_mb: 0
  max_utilization_pct: 100
`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	t.Setenv("ARK_GPU_PROBE", "")

	svc := &Service{
		ConfigPathOverride: cfgPath,
		Replay:             true,
		Runner: func(server *pyjson.Object, timeout int) CommandResult {
			return CommandResult{Stdout: "0, RTX 4090, 24564, 100, 5\n"}
		},
		SystemRunner: func(server *pyjson.Object, timeout int) CommandResult {
			return CommandResult{Stdout: "__ARK_LOAD__\n0.5 0.4 0.3\n__ARK_NPROC__\n16\n__ARK_DF__\n/dev/sda1 1000000 100000 900000 10% /\n"}
		},
	}
	defer svc.Close()

	// Seed full probe for s1 so we can verify Queue.probe preserves storage/cores.
	if _, err := svc.ProbeFor(Scope{Registered: []string{"s1"}, Admin: true}, nil, "p1"); err != nil {
		t.Fatal(err)
	}

	q, err := svc.queueService()
	if err != nil {
		t.Fatal(err)
	}
	var inFlight, peak atomic.Int32
	q.ProbeRunner = func(server *pyjson.Object, timeout int) CommandResult {
		cur := inFlight.Add(1)
		for {
			old := peak.Load()
			if cur <= old || peak.CompareAndSwap(old, cur) {
				break
			}
		}
		time.Sleep(60 * time.Millisecond)
		inFlight.Add(-1)
		return CommandResult{Stdout: "__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX 4090, 24564, 200, 10\n"}
	}
	q.CommandRunner = func(server *pyjson.Object, command string, timeout int) CommandResult {
		if strings.Contains(command, "stale-recover") {
			return CommandResult{Stdout: "RUNNING:5555\n"}
		}
		return CommandResult{Stdout: "LOST\n"}
	}

	// Insert three starting jobs: 2 stale (>90s) and 1 fresh (<90s).
	staleTime := clock.Format(clock.Now().Add(-3 * time.Minute))
	freshTime := clock.Format(clock.Now().Add(-10 * time.Second))
	insertJob := func(id, status, srv, updated string) {
		if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,server,gpu_indices,job,project,owner,session,command,work_dir,env_json,timeout_minutes,started_at)
			VALUES(?,?,?,?,?,'[0]',?,'p1','ana','','echo hi','','{}',60,?)`,
			id, status, updated, updated, srv, id, updated); err != nil {
			t.Fatal(err)
		}
	}
	insertJob("gpu_stale-lost", "starting", "s1", staleTime)
	insertJob("gpu_stale-recover", "starting", "s2", staleTime)
	insertJob("gpu_fresh-start", "starting", "s3", freshTime)

	// Submit a queued job so Tick runs q.probe across all 4 servers concurrently.
	if _, err := q.Submit(pyjson.NewObject("command", "echo queued", "project", "p1", "owner", "ana"), false); err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	if peak.Load() < 2 {
		t.Fatalf("Queue.probe did not run concurrently: peak=%d", peak.Load())
	}
	// Verify Queue.probe populated s2 in Service cache and preserved s1's storage/cores.
	last := svc.LastProbe()
	if last == nil || len(last.Value("servers").([]any)) < 4 {
		t.Fatalf("Queue.probe did not feed Service cache: %v", last)
	}
	s1 := svc.LastProbeFor(Scope{Registered: []string{"s1"}, Admin: true}).Value("servers").([]any)[0].(*pyjson.Object)
	if !s1.Has("storage") || s1.Value("system").(*pyjson.Object).Value("cores") != int64(16) {
		t.Fatalf("Queue.probe wiped full probe storage/cores on s1: %s", pyjson.Dumps(s1))
	}
	// Verify stale starting reconciliation.
	lostJob, _ := q.Get("gpu_stale-lost")
	if lostJob.Value("status") != "errored" {
		t.Fatalf("stale lost starting job status = %v, want errored", lostJob.Value("status"))
	}
	recJob, _ := q.Get("gpu_stale-recover")
	if recJob.Value("status") != "running" || recJob.Value("pid") != int64(5555) {
		t.Fatalf("stale recovered starting job = %s, want running pid 5555", pyjson.Dumps(recJob))
	}
	freshJob, _ := q.Get("gpu_fresh-start")
	if freshJob.Value("status") != "starting" {
		t.Fatalf("fresh starting job should stay starting, got %v", freshJob.Value("status"))
	}
}

func TestQueueListWithActiveNeverTruncatesRunningJobs(t *testing.T) {
	svc, _ := scopeService(t, scopeConfig)
	q, err := svc.queueService()
	if err != nil {
		t.Fatal(err)
	}
	oldTime := clock.Format(clock.Now().Add(-2 * time.Hour))
	if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,server,gpu_indices,job,project,owner,session,command,work_dir,env_json,timeout_minutes,started_at)
		VALUES('gpu_old_running','running',?,?,'a100-box','[0]','long-train','p1','ana','','python train.py','','{}',600,?)`,
		oldTime, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		ts := clock.Format(clock.Now().Add(time.Duration(i) * time.Second))
		id := "gpu_done_" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,server,gpu_indices,job,project,owner,session,command,work_dir,env_json,timeout_minutes)
			VALUES(?,'completed',?,?,'a100-box','[0]',?,'p1','ana','','echo ok','','{}',60)`,
			id, ts, ts, id); err != nil {
			t.Fatal(err)
		}
	}
	out, err := svc.QueueListWithActive("p1", 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	seen := map[string]bool{}
	for _, raw := range out.Value("jobs").([]any) {
		j := raw.(*pyjson.Object)
		id := pyjson.Str(j.Value("id"))
		if seen[id] {
			t.Fatalf("duplicate job id %s in QueueListWithActive", id)
		}
		seen[id] = true
		if id == "gpu_old_running" {
			found = true
		}
	}
	if !found {
		t.Fatal("old running job was truncated by 60 newer completed jobs")
	}
}
