// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	state, _, ok := procStat(pid) // a zombie is dead (T-0736)
	return !ok || !isZombie(state)
}

func waitForFileValue(t *testing.T, path string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			if s := strings.TrimSpace(string(raw)); s != "" {
				return s
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for non-empty file %s", path)
	return ""
}

func assertCgroupEmptyIfUsed(t *testing.T, stateDir string) {
	t.Helper()
	systemdAvailable := false
	if _, err := exec.LookPath("systemd-run"); err == nil {
		if exec.Command("systemctl", "--user", "show-environment").Run() == nil {
			systemdAvailable = true
		}
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, "cgroup"))
	if err != nil {
		if systemdAvailable {
			t.Fatalf("systemd user manager is available, expected %s/cgroup to be recorded: %v", stateDir, err)
		}
		return
	}
	cg := strings.TrimSpace(string(raw))
	if cg == "" || !strings.Contains(cg, "/ark-gpu-job-") {
		if systemdAvailable {
			t.Fatalf("systemd user manager is available, expected ark-gpu-job-* cgroup, got %q", cg)
		}
		return
	}
	if systemdAvailable {
		scopeRaw, scopeErr := os.ReadFile(filepath.Join(stateDir, "scope"))
		if scopeErr != nil || !strings.HasPrefix(strings.TrimSpace(string(scopeRaw)), "ark-gpu-job-") {
			t.Fatalf("expected recorded ark-gpu-job-*.scope in %s/scope, got %q err=%v", stateDir, string(scopeRaw), scopeErr)
		}
	}
	procs, err := os.ReadFile(filepath.Join(cg, "cgroup.procs"))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatalf("read cgroup.procs %s: %v", cg, err)
	}
	if s := strings.TrimSpace(string(procs)); s != "" {
		t.Fatalf("expected empty cgroup.procs for %s, still has PIDs: %q", cg, s)
	}
}

func openSiblingShmFile(t *testing.T, name string) (string, func()) {
	t.Helper()
	if _, err := os.Stat("/dev/shm"); err != nil {
		return "", func() {}
	}
	p := filepath.Join("/dev/shm", name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatalf("create sibling shm file %s: %v", p, err)
	}
	_, _ = f.WriteString("sibling-live-data")
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(p)
	}
	t.Cleanup(cleanup)
	return p, cleanup
}

func TestLocalExecDoubleForkSetsidReclaimOnCancelAndNaturalExit(t *testing.T) {
	useIsolatedProbeLock(t)
	if runtime.GOOS != "linux" {
		t.Skip("Linux scope/setsid/dev-shm live reclaim test")
	}
	savedKillGrace := killGraceDecisec
	savedReclaimGrace := reclaimGraceDecisec
	killGraceDecisec = 5    // 0.5s for snappy test execution
	reclaimGraceDecisec = 5 // 0.5s
	t.Cleanup(func() {
		killGraceDecisec = savedKillGrace
		reclaimGraceDecisec = savedReclaimGrace
	})

	stateRoot := filepath.Join(t.TempDir(), "gpu-state")
	server := pyjson.NewObject("name", "local-box", "host", "localhost", "backend", "local_exec", "gpu", false, "enabled", true)
	cfg := pyjson.NewObject(
		"enabled", true,
		"servers", []any{server},
		"queue", pyjson.NewObject("enabled", true, "state_dir", stateRoot, "state_ttl_days", int64(7)),
	)
	backend := &localExecBackend{}

	// Hold an open file in /dev/shm simulating a live sibling job; reclaim must never delete it.
	siblingPath, _ := openSiblingShmFile(t, "ark_t0722_sibling_"+strconv.Itoa(os.Getpid()))

	// 1. CANCEL PATH: job runs a long main process AND spawns a double-fork setsid sleep 60 descendant.
	cancelJobID := "gpu_reclaim_cancel_" + strconv.Itoa(os.Getpid())
	cancelState := filepath.Join(stateRoot, cancelJobID)
	cancelDescFile := filepath.Join(cancelState, "desc.pid")
	orphanShmCancel := filepath.Join("/dev/shm", "ark_t0722_orphan_cancel_"+strconv.Itoa(os.Getpid()))
	t.Cleanup(func() { _ = os.Remove(orphanShmCancel) })

	cancelCmd := `set -e
printf 'payload' > "$ARK_SHM_DIR/payload.bin"
printf 'orphan' > ` + ShlexQuote(orphanShmCancel) + `
( setsid sh -c 'echo $$ > ` + ShlexQuote(cancelDescFile) + `; exec sleep 60' </dev/null >/dev/null 2>&1 & )
sleep 60`
	cancelJob := pyjson.NewObject("id", cancelJobID, "command", cancelCmd, "work_dir", "", "env", pyjson.NewObject())

	launchRes, err := backend.Launch(context.Background(), server, cancelJob, cfg, nil)
	if err != nil || launchRes.Status != "running" || launchRes.PID <= 0 {
		t.Fatalf("cancel-case launch failed: %+v err=%v", launchRes, err)
	}
	cancelJob.Set("pid", launchRes.PID).Set("pgid", launchRes.PGID)
	descPIDStr := waitForFileValue(t, cancelDescFile, 5*time.Second)
	descPID, err := strconv.Atoi(descPIDStr)
	if err != nil || descPID <= 0 {
		t.Fatalf("invalid descendant pid %q: %v", descPIDStr, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(descPID, syscall.SIGKILL) })
	if !pidAlive(descPID) {
		t.Fatalf("expected double-fork descendant %d to be alive before cancel", descPID)
	}
	shmDirCancel := waitForFileValue(t, filepath.Join(cancelState, "shm_dir"), 2*time.Second)
	if _, err := os.Stat(filepath.Join(shmDirCancel, "payload.bin")); err != nil {
		t.Fatalf("expected payload inside ARK_SHM_DIR %s: %v", shmDirCancel, err)
	}

	if err := backend.Cancel(context.Background(), server, cancelJob, cfg); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	if pidAlive(descPID) {
		t.Fatalf("double-fork setsid descendant %d survived Cancel", descPID)
	}
	assertCgroupEmptyIfUsed(t, cancelState)
	if _, err := os.Stat(shmDirCancel); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected ARK_SHM_DIR %s removed on cancel, stat err=%v", shmDirCancel, err)
	}
	if _, err := os.Stat(orphanShmCancel); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected unreferenced /dev/shm file %s removed on cancel, stat err=%v", orphanShmCancel, err)
	}
	if siblingPath != "" {
		if _, err := os.Stat(siblingPath); err != nil {
			t.Fatalf("sibling open /dev/shm file %s was wrongly removed: %v", siblingPath, err)
		}
	}

	// 2. NATURAL MAIN-PROCESS EXIT PATH: main process spawns double-fork setsid sleep 60, writes shm, then exits 0.
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	yamlText := "enabled: true\nservers:\n  - name: local-box\n    backend: local_exec\n    gpu: false\n    enabled: true\nqueue:\n  enabled: true\n  state_dir: " + stateRoot + "\n"
	if err := os.WriteFile(cfgPath, []byte(yamlText), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close(); _ = q.db.Close() })

	exitDescFile := filepath.Join(dir, "exit_desc.pid")
	exitCmd := `set -e
printf 'exit-payload' > "$ARK_SHM_DIR/payload.bin"
( setsid sh -c 'echo $$ > ` + ShlexQuote(exitDescFile) + `; exec sleep 60' </dev/null >/dev/null 2>&1 & )
for i in $(seq 1 40); do [ -s ` + ShlexQuote(exitDescFile) + ` ] && break; sleep 0.05; done
exit 0`

	submitted, err := q.Submit(pyjson.NewObject(
		"project", "prj-reclaim",
		"server", "local-box",
		"job", "natural-exit-reclaim",
		"command", exitCmd,
		"gpu_count", int64(0),
	), false)
	if err != nil {
		t.Fatalf("submit natural-exit job: %v", err)
	}
	exitJobID := pyjson.Str(submitted.Value("id"))
	exitState := filepath.Join(stateRoot, exitJobID)

	if err := q.Tick(); err != nil {
		t.Fatalf("first Tick (launch): %v", err)
	}
	launchedJob, err := q.Get(exitJobID)
	if err != nil {
		t.Fatalf("Get after launch Tick: %v", err)
	}
	if st := pyjson.Str(launchedJob.Value("status")); st != "running" {
		t.Fatalf("expected job running after first Tick, got status=%q job=%s", st, pyjson.Dumps(launchedJob))
	}
	exitDescPIDStr := waitForFileValue(t, exitDescFile, 5*time.Second)
	exitDescPID, err := strconv.Atoi(exitDescPIDStr)
	if err != nil || exitDescPID <= 0 {
		t.Fatalf("invalid exit descendant pid %q: %v", exitDescPIDStr, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(exitDescPID, syscall.SIGKILL) })
	// Wait for main shell to write status=0 while descendant remains alive.
	_ = waitForFileValue(t, filepath.Join(exitState, "status"), 5*time.Second)
	if !pidAlive(exitDescPID) {
		t.Fatalf("expected detached descendant %d still alive right after main shell exit", exitDescPID)
	}
	shmDirExit := waitForFileValue(t, filepath.Join(exitState, "shm_dir"), 2*time.Second)
	if _, err := os.Stat(filepath.Join(shmDirExit, "payload.bin")); err != nil {
		t.Fatalf("expected payload inside ARK_SHM_DIR %s before reap: %v", shmDirExit, err)
	}

	// Now reap observes DONE:0 and must reclaim the lingering double-fork descendant + ARK_SHM_DIR.
	loadedCfg, err := q.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err := q.reap(loadedCfg); err != nil {
		t.Fatalf("reap after natural exit: %v", err)
	}
	afterJob, err := q.Get(exitJobID)
	if err != nil || pyjson.Str(afterJob.Value("status")) != "completed" {
		t.Fatalf("expected completed status after reap, got %v err=%v", afterJob, err)
	}
	if pidAlive(exitDescPID) {
		t.Fatalf("double-fork setsid descendant %d survived post-exit reap", exitDescPID)
	}
	assertCgroupEmptyIfUsed(t, exitState)
	if _, err := os.Stat(shmDirExit); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected ARK_SHM_DIR %s removed on post-exit reap, stat err=%v", shmDirExit, err)
	}
	if siblingPath != "" {
		if _, err := os.Stat(siblingPath); err != nil {
			t.Fatalf("sibling open /dev/shm file %s was wrongly removed on post-exit reap: %v", siblingPath, err)
		}
	}
}

func TestStateTTLGCDropsOnlyOldTerminalJobs(t *testing.T) {
	useIsolatedProbeLock(t)
	dir := t.TempDir()
	stateRoot := filepath.Join(dir, "state")
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	yamlText := "enabled: true\nservers:\n  - name: local-box\n    backend: local_exec\n    gpu: false\n    enabled: true\nqueue:\n  enabled: true\n  state_dir: " + stateRoot + "\n  state_ttl_days: 7\n"
	if err := os.WriteFile(cfgPath, []byte(yamlText), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close(); _ = q.db.Close() })

	now := clock.Now().UTC()
	oldTS := clock.Format(now.Add(-10 * 24 * time.Hour))
	recentTS := clock.Format(now.Add(-2 * 24 * time.Hour))
	ancientTS := clock.Format(now.Add(-20 * 24 * time.Hour))

	seedJob := func(id, status, ts string) string {
		if err := q.exec(`INSERT INTO gpu_jobs (id, status, created_at, updated_at, ended_at, server, job, project, owner, session, command, work_dir, env_json, timeout_minutes)
			VALUES (?, ?, ?, ?, ?, 'local-box', ?, 'prj-gc', 'u', '', 'true', '', '{}', 60)`,
			id, status, ts, ts, ts, id); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
		p := filepath.Join(stateRoot, id)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "job.log"), []byte("log"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	oldCompleted := seedJob("gpu_old_done", "completed", oldTS)
	oldErrored := seedJob("gpu_old_err", "errored", oldTS)
	recentDone := seedJob("gpu_recent_done", "completed", recentTS)
	activeQueued := seedJob("gpu_act_queued", "queued", ancientTS)
	activeStarting := seedJob("gpu_act_start", "starting", ancientTS)
	activeRunning := seedJob("gpu_act_run", "running", ancientTS)

	cfg, err := q.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := q.RunStateGC(cfg)
	if err != nil {
		t.Fatalf("RunStateGC: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("expected 2 expired terminal folders deleted, got %d", deleted)
	}
	for _, gone := range []string{oldCompleted, oldErrored} {
		if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected expired folder %s deleted, err=%v", gone, err)
		}
	}
	for _, kept := range []string{recentDone, activeQueued, activeStarting, activeRunning} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("expected non-expired or active folder %s preserved, err=%v", kept, err)
		}
	}
}

func TestNoDispatchConfigPlacementAndExplicitSubmitRejection(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	yamlSrc := `enabled: true
servers:
  - name: manager-node
    host: mgr.example
    user: ops
    enabled: true
    no_dispatch: true
    tags: [rtx, manager]
  - name: worker-node
    host: worker.example
    user: ops
    enabled: true
    tags: [rtx]
queue:
  enabled: true
  state_ttl_days: 14
`
	if err := os.WriteFile(cfgPath, []byte(yamlSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	// Verify YAML serialization round-trip preserves no_dispatch and state_ttl_days.
	formatted := FormatConfigYAML(cfg)
	if !strings.Contains(formatted, "no_dispatch: true") || !strings.Contains(formatted, "state_ttl_days: 14") {
		t.Fatalf("FormatConfigYAML missing no_dispatch or state_ttl_days:\n%s", formatted)
	}
	reparsed, err := ParseYAML(formatted)
	if err != nil {
		t.Fatalf("ParseYAML round-trip: %v", err)
	}
	validated, err := Validate(reparsed)
	if err != nil {
		t.Fatalf("Validate round-trip: %v", err)
	}
	if !ServerNoDispatch(findServer(validated, "manager-node")) || ServerNoDispatch(findServer(validated, "worker-node")) {
		t.Fatalf("no_dispatch flags lost across round-trip")
	}
	if QueueStateTTLDays(validated.Value("queue").(*pyjson.Object)) != 14 {
		t.Fatalf("state_ttl_days lost across round-trip")
	}

	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = q.db.Close() })

	var probedMgr, probedWorker atomic.Int32
	q.ProbeRunner = func(srv *pyjson.Object, _ int) CommandResult {
		if pyjson.Str(srv.Value("name")) == "manager-node" {
			probedMgr.Add(1)
			// Even with MORE free VRAM on manager-node, placement must skip it.
			return CommandResult{Stdout: "__ARK_GPU__\n0, GPU-A, 48000, 0, 0\n"}
		}
		probedWorker.Add(1)
		return CommandResult{Stdout: "__ARK_GPU__\n0, GPU-B, 24000, 1000, 5\n"}
	}

	// Probe still visits manager-node for dashboard visibility.
	results, err := q.probe(cfg)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if probedMgr.Load() != 1 || probedWorker.Load() != 1 {
		t.Fatalf("expected both manager-node and worker-node probed, got mgr=%d worker=%d", probedMgr.Load(), probedWorker.Load())
	}

	// selectPlacement skips manager-node and chooses worker-node.
	job := pyjson.NewObject("gpu_count", int64(1), "min_free_memory_mb", int64(1024), "max_utilization_pct", int64(50))
	sel := selectPlacement(job, cfg, results, map[gpuKey]int64{}, map[gpuKey]int64{}, nil, nil)
	if sel == nil || pyjson.Str(sel.server.Value("name")) != "worker-node" {
		t.Fatalf("expected worker-node selected over no_dispatch manager-node, got %+v", sel)
	}
	// If only manager-node is available, placement returns nil.
	onlyMgr := []*pyjson.Object{results[0]}
	if sel := selectPlacement(job, cfg, onlyMgr, map[gpuKey]int64{}, map[gpuKey]int64{}, nil, nil); sel != nil {
		t.Fatalf("expected nil placement when only no_dispatch host is present, got %+v", sel)
	}

	// Explicit submit targeting manager-node is rejected with 409 GPU_SERVER_NO_DISPATCH.
	_, subErr := q.Submit(pyjson.NewObject(
		"project", "prj-nd",
		"server", "manager-node",
		"job", "blocked-job",
		"command", "echo hi",
	), false)
	var qe *QueueError
	if !errors.As(subErr, &qe) || qe.Status != 409 || QueueErrorCode(qe, "") != CodeServerNoDispatch {
		t.Fatalf("expected 409 %s on explicit submit to no_dispatch host, got %T %v", CodeServerNoDispatch, subErr, subErr)
	}
}

func TestParallelReapCompletesConcurrently(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	yamlSrc := "enabled: true\nservers:\n"
	for i := 1; i <= 8; i++ {
		yamlSrc += "  - name: node-" + strconv.Itoa(i) + "\n    host: node" + strconv.Itoa(i) + ".example\n    user: ops\n    enabled: true\n"
	}
	yamlSrc += "queue:\n  enabled: true\n"
	if err := os.WriteFile(cfgPath, []byte(yamlSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = q.db.Close() })

	now := clock.UTCNow()
	for i := 1; i <= 8; i++ {
		id := "gpu_par_" + strconv.Itoa(i)
		srv := "node-" + strconv.Itoa(i)
		if err := q.exec(`INSERT INTO gpu_jobs (id, status, created_at, updated_at, started_at, server, gpu_indices, job, project, owner, session, command, work_dir, env_json, timeout_minutes, pid, pgid)
			VALUES (?, 'running', ?, ?, ?, ?, '[0]', ?, 'prj-par', 'u', '', 'sleep 60', '', '{}', 60, ?, ?)`,
			id, now, now, now, srv, id, int64(1000+i), int64(1000+i)); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}

	var polls atomic.Int32
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "__ARK_POLL__") {
			polls.Add(1)
			time.Sleep(200 * time.Millisecond)
			return CommandResult{Stdout: "__ARK_POLL__:RUNNING:1001\n"}
		}
		return CommandResult{Stdout: "__ARK_KILLED__\n"}
	}

	cfg, err := q.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := q.reap(cfg); err != nil {
		t.Fatalf("reap: %v", err)
	}
	elapsed := time.Since(started)
	if polls.Load() != 8 {
		t.Fatalf("expected 8 polls, got %d", polls.Load())
	}
	if elapsed >= 600*time.Millisecond {
		t.Fatalf("parallel reap of 8x200ms jobs took %v, expected < 600ms (serial would be >= 1.6s)", elapsed)
	}

	// Verify reapPendingCancels also runs concurrently (< 600ms for 8x200ms cancels).
	if err := q.exec(`UPDATE gpu_jobs SET cancel_requested_at=? WHERE project='prj-par'`, now); err != nil {
		t.Fatal(err)
	}
	var cancels atomic.Int32
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "kill -TERM") {
			cancels.Add(1)
			time.Sleep(200 * time.Millisecond)
			return CommandResult{Stdout: "__ARK_KILLED__\n"}
		}
		return CommandResult{Stdout: "__ARK_POLL__:RUNNING:1001\n"}
	}
	started = time.Now()
	if err := q.reapPendingCancels(cfg); err != nil {
		t.Fatalf("reapPendingCancels: %v", err)
	}
	elapsed = time.Since(started)
	if cancels.Load() != 8 {
		t.Fatalf("expected 8 parallel cancels, got %d", cancels.Load())
	}
	if elapsed >= 600*time.Millisecond {
		t.Fatalf("parallel reapPendingCancels of 8x200ms jobs took %v, expected < 600ms", elapsed)
	}
}
