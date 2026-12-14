// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

func testIdemConfig(t *testing.T, stateDir string) string {
	t.Helper()
	return `enabled: true
servers:
  - name: gpu-node-1
    host: 10.0.0.10
    tags: [gpu]
  - name: local-cpu
    backend: local_exec
    backend_config:
      state_dir: ` + stateDir + `
queue:
  enabled: true
  state_dir: ` + stateDir + `
  poll_seconds: 60
  min_free_memory_mb: 0
  max_utilization_pct: 100
`
}

func countJobsInDB(t *testing.T, q *Queue) int64 {
	t.Helper()
	rows, err := q.query("SELECT COUNT(*) AS c FROM gpu_jobs")
	if err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	return rows[0].Int("c")
}

func TestDuplicateSubmissionIdempotencyKeyExplicitJobIDAndWorkflow(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	cfgPath, _ := writeTempConfig(t, testIdemConfig(t, stateDir))
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	var launchCount atomic.Int32
	q.ProbeRunner = func(_ *pyjson.Object, _ int) CommandResult {
		return CommandResult{Stdout: "__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX 4090, 24576, 100, 1\n"}
	}
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "setsid -f bash") {
			n := launchCount.Add(1)
			return CommandResult{Stdout: "__ARK_PID__:" + strconv.Itoa(4000+int(n)) + "\n"}
		}
		if strings.Contains(cmd, "kill -0") {
			return CommandResult{Stdout: "__ARK_POLL__:RUNNING:4001\n"}
		}
		return CommandResult{Stdout: "__ARK_KILLED__\n"}
	}

	// 1. Same idempotency_key (and reordered env) -> idempotent replay, strictly 1 DB row & 1 launch.
	j1, err := q.Submit(pyjson.NewObject(
		"project", "prj-a",
		"server", "gpu-node-1",
		"job", "train-run",
		"command", "python train.py --lr 1e-4",
		"env", pyjson.NewObject("A", "1", "B", "2"),
		"idempotency_key", "req-train-001",
	), false)
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	if j1.Value("idempotency_key") != "req-train-001" || j1.Has("idempotent_replay") {
		t.Fatalf("unexpected first submit result: %s", pyjson.Dumps(j1))
	}

	j2, err := q.Submit(pyjson.NewObject(
		"project", "prj-a",
		"server", "gpu-node-1",
		"job", "train-run",
		"command", "python train.py --lr 1e-4",
		"env", pyjson.NewObject("B", "2", "A", "1"),
		"client_request_id", "req-train-001",
	), false)
	if err != nil {
		t.Fatalf("replay submit: %v", err)
	}
	if j2.Value("id") != j1.Value("id") || j2.Value("idempotent_replay") != true {
		t.Fatalf("expected idempotent replay of %v, got %s", j1.Value("id"), pyjson.Dumps(j2))
	}
	if got := countJobsInDB(t, q); got != 1 {
		t.Fatalf("expected strictly 1 DB row, got %d", got)
	}

	// 2. Same idempotency_key with conflicting payload -> 409 GPU_IDEMPOTENCY_CONFLICT.
	_, err = q.Submit(pyjson.NewObject(
		"project", "prj-a",
		"server", "gpu-node-1",
		"job", "train-run",
		"command", "python train.py --lr 9e-4",
		"idempotency_key", "req-train-001",
	), false)
	var qe *QueueError
	if !errors.As(err, &qe) || qe.Status != 409 || QueueErrorCode(qe, "") != CodeIdempotencyConflict {
		t.Fatalf("expected 409 GPU_IDEMPOTENCY_CONFLICT, got %v", err)
	}

	// Tick launches strictly 1 instance.
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	if launchCount.Load() != 1 {
		t.Fatalf("expected strictly 1 launch, got %d", launchCount.Load())
	}

	// 3. Explicit client-supplied job_id: valid replay, conflicting payload, cross-project conflict, invalid format.
	exp1, err := q.Submit(pyjson.NewObject(
		"project", "prj-a",
		"server", "gpu-node-1",
		"job", "explicit-job",
		"job_id", "gpu_client_job_0001",
		"command", "echo explicit",
	), false)
	if err != nil {
		t.Fatalf("explicit job_id submit: %v", err)
	}
	if exp1.Value("id") != "gpu_client_job_0001" {
		t.Fatalf("expected id gpu_client_job_0001, got %v", exp1.Value("id"))
	}
	exp2, err := q.Submit(pyjson.NewObject(
		"project", "prj-a",
		"server", "gpu-node-1",
		"job", "explicit-job",
		"job_id", "gpu_client_job_0001",
		"command", "echo explicit",
	), false)
	if err != nil || exp2.Value("id") != "gpu_client_job_0001" || exp2.Value("idempotent_replay") != true {
		t.Fatalf("expected explicit job_id replay, got %v %v", exp2, err)
	}
	_, err = q.Submit(pyjson.NewObject(
		"project", "prj-a",
		"server", "gpu-node-1",
		"job", "explicit-job",
		"job_id", "gpu_client_job_0001",
		"command", "echo different",
	), false)
	if !errors.As(err, &qe) || qe.Status != 409 || QueueErrorCode(qe, "") != CodeIdempotencyConflict {
		t.Fatalf("expected 409 conflict on explicit job_id payload mismatch, got %v", err)
	}
	_, err = q.Submit(pyjson.NewObject(
		"project", "prj-other",
		"server", "gpu-node-1",
		"job", "explicit-job",
		"job_id", "gpu_client_job_0001",
		"command", "echo explicit",
	), false)
	if !errors.As(err, &qe) || qe.Status != 409 || QueueErrorCode(qe, "") != CodeIdempotencyConflict {
		t.Fatalf("expected 409 conflict on cross-project explicit job_id, got %v", err)
	}
	_, err = q.Submit(pyjson.NewObject(
		"project", "prj-a",
		"server", "gpu-node-1",
		"job_id", "gpu_short",
		"command", "echo bad",
	), false)
	if !errors.As(err, &qe) || qe.Status != 400 {
		t.Fatalf("expected 400 on short explicit job_id, got %v", err)
	}

	// 4. Workflow idempotency replay and conflict.
	wfBody := func(step2Cmd string) *pyjson.Object {
		return pyjson.NewObject(
			"project", "prj-wf",
			"idempotency_key", "wf-key-001",
			"steps", []any{
				pyjson.NewObject("step_id", "prep", "server", "gpu-node-1", "command", "echo prep"),
				pyjson.NewObject("step_id", "run", "server", "gpu-node-1", "command", step2Cmd, "depends_on", []any{"prep"}),
			},
		)
	}
	wf1, err := q.SubmitWorkflow(wfBody("echo run"), false)
	if err != nil {
		t.Fatalf("wf1: %v", err)
	}
	beforeWFCount := countJobsInDB(t, q)
	wf2, err := q.SubmitWorkflow(wfBody("echo run"), false)
	if err != nil {
		t.Fatalf("wf2 replay: %v", err)
	}
	if wf2.Value("idempotent_replay") != true || wf2.Value("group_id") != wf1.Value("group_id") {
		t.Fatalf("expected workflow replay of %v, got %s", wf1.Value("group_id"), pyjson.Dumps(wf2))
	}
	if countJobsInDB(t, q) != beforeWFCount {
		t.Fatalf("workflow replay inserted extra rows: before=%d after=%d", beforeWFCount, countJobsInDB(t, q))
	}
	_, err = q.SubmitWorkflow(wfBody("echo mutated"), false)
	if !errors.As(err, &qe) || qe.Status != 409 || QueueErrorCode(qe, "") != CodeIdempotencyConflict {
		t.Fatalf("expected 409 conflict on mutated workflow replay, got %v", err)
	}
}

func TestConcurrentSubmissionIdempotencyAndActiveNameDedupe(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	cfgPath, _ := writeTempConfig(t, testIdemConfig(t, stateDir))
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	var launchCount atomic.Int32
	q.ProbeRunner = func(_ *pyjson.Object, _ int) CommandResult {
		return CommandResult{Stdout: "__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX 4090, 24576, 100, 1\n"}
	}
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "setsid -f bash") {
			n := launchCount.Add(1)
			return CommandResult{Stdout: "__ARK_PID__:" + strconv.Itoa(5000+int(n)) + "\n"}
		}
		if strings.Contains(cmd, "kill -0") {
			return CommandResult{Stdout: "__ARK_POLL__:RUNNING:5001\n"}
		}
		return CommandResult{Stdout: "__ARK_KILLED__\n"}
	}

	// 1. 20 concurrent goroutines submitting identical idempotency_key -> strictly 1 DB row & 1 running instance.
	const nIdem = 20
	var wg sync.WaitGroup
	startCh := make(chan struct{})
	ids := make([]string, nIdem)
	errs := make([]error, nIdem)
	var replayCount atomic.Int32
	for i := 0; i < nIdem; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh
			j, err := q.Submit(pyjson.NewObject(
				"project", "prj-race",
				"server", "gpu-node-1",
				"job", "concurrent-idem",
				"command", "python train.py",
				"idempotency_key", "burst-key-42",
			), false)
			errs[idx] = err
			if j != nil {
				ids[idx] = pyjson.Str(j.Value("id"))
				if j.Value("idempotent_replay") == true {
					replayCount.Add(1)
				}
			}
		}(i)
	}
	close(startCh)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d failed: %v", i, err)
		}
		if ids[i] == "" || ids[i] != ids[0] {
			t.Fatalf("goroutine %d got id %q, want %q", i, ids[i], ids[0])
		}
	}
	if replayCount.Load() != nIdem-1 {
		t.Fatalf("expected %d replays, got %d", nIdem-1, replayCount.Load())
	}
	if got := countJobsInDB(t, q); got != 1 {
		t.Fatalf("expected strictly 1 DB row after 20 concurrent submits, got %d", got)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	if launchCount.Load() != 1 {
		t.Fatalf("expected strictly 1 running instance, got %d launches", launchCount.Load())
	}

	// 2. 10 concurrent goroutines submitting same job name with dedupe_active_name=true -> 1 succeeds, 9 get 409.
	const nName = 10
	startCh2 := make(chan struct{})
	var okCount, conflictCount atomic.Int32
	var activeID atomic.Value
	for i := 0; i < nName; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh2
			j, err := q.Submit(pyjson.NewObject(
				"project", "prj-dedupe",
				"server", "gpu-node-1",
				"job", "unique-trainer",
				"command", "python train.py",
				"dedupe_active_name", true,
			), false)
			if err == nil {
				okCount.Add(1)
				activeID.Store(pyjson.Str(j.Value("id")))
				return
			}
			var qe *QueueError
			if errors.As(err, &qe) && qe.Status == 409 && QueueErrorCode(qe, "") == CodeActiveJobNameConflict &&
				strings.Contains(qe.Msg, "gpu_") {
				conflictCount.Add(1)
				return
			}
			t.Errorf("unexpected error from dedupe_active_name race: %v", err)
		}()
	}
	close(startCh2)
	wg.Wait()

	if okCount.Load() != 1 || conflictCount.Load() != nName-1 {
		t.Fatalf("dedupe_active_name race: ok=%d conflict=%d, want 1 and %d", okCount.Load(), conflictCount.Load(), nName-1)
	}
	// Once that job is canceled (no longer active), submitting same name with dedupe_active_name=true succeeds.
	if _, err := q.Cancel(activeID.Load().(string)); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Submit(pyjson.NewObject(
		"project", "prj-dedupe",
		"server", "gpu-node-1",
		"job", "unique-trainer",
		"command", "python train.py",
		"dedupe_active_name", true,
	), false); err != nil {
		t.Fatalf("resubmit after cancel should succeed: %v", err)
	}
}

func TestMultiDispatcherLeaseAndCASPreventsDuplicateLaunch(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	cfgPath, _ := writeTempConfig(t, testIdemConfig(t, stateDir))
	q1, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q1.Close()
	q2, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q2.Close()

	var launchCount atomic.Int32
	probeFn := func(_ *pyjson.Object, _ int) CommandResult {
		return CommandResult{Stdout: "__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX 4090, 24576, 100, 1\n"}
	}
	cmdFn := func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "setsid -f bash") {
			time.Sleep(40 * time.Millisecond)
			n := launchCount.Add(1)
			return CommandResult{Stdout: "__ARK_PID__:" + strconv.Itoa(6000+int(n)) + "\n"}
		}
		if strings.Contains(cmd, "kill -0") {
			return CommandResult{Stdout: "__ARK_POLL__:RUNNING:6001\n"}
		}
		return CommandResult{Stdout: "__ARK_KILLED__\n"}
	}
	q1.ProbeRunner, q2.ProbeRunner = probeFn, probeFn
	q1.CommandRunner, q2.CommandRunner = cmdFn, cmdFn

	job, err := q1.Submit(pyjson.NewObject(
		"project", "prj-lease",
		"server", "gpu-node-1",
		"job", "single-launch",
		"command", "python run.py",
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))

	// Both Queue instances tick concurrently against the exact same SQLite DB.
	var wg sync.WaitGroup
	startCh := make(chan struct{})
	for _, q := range []*Queue{q1, q2, q1, q2} {
		wg.Add(1)
		go func(disp *Queue) {
			defer wg.Done()
			<-startCh
			for k := 0; k < 5; k++ {
				if err := disp.Tick(); err != nil {
					t.Errorf("concurrent Tick: %v", err)
				}
			}
		}(q)
	}
	close(startCh)
	wg.Wait()

	if launchCount.Load() != 1 {
		t.Fatalf("multi-dispatcher contention launched job %d times, want strictly 1", launchCount.Load())
	}
	got, err := q1.Get(jid)
	if err != nil || got.Value("status") != "running" || got.Value("attempt") != int64(1) {
		t.Fatalf("unexpected job state after multi-dispatcher tick: %v %s", err, pyjson.Dumps(got))
	}

	// Graceful failover: closing leader releases lease + flock so standby takes over immediately.
	q1.Close()
	q2.Close()

	// Re-open fresh qLeader and qStandby to verify clean takeover after qLeader.Close().
	qLeader, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	qStandby, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer qStandby.Close()
	qLeader.ProbeRunner, qStandby.ProbeRunner = probeFn, probeFn
	qLeader.CommandRunner, qStandby.CommandRunner = cmdFn, cmdFn

	if err := qLeader.Tick(); err != nil {
		t.Fatal(err)
	}
	// Standby cannot acquire lease while qLeader is alive.
	held, err := qStandby.acquireOrRenewLease()
	if err != nil || held {
		t.Fatalf("standby acquired lease while leader was alive: held=%v err=%v", held, err)
	}
	// Close leader -> standby takes over immediately and launches a new job.
	qLeader.Close()
	job2, err := qStandby.Submit(pyjson.NewObject(
		"project", "prj-lease",
		"server", "gpu-node-1",
		"job", "after-failover",
		"command", "python run2.py",
	), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := qStandby.Tick(); err != nil {
		t.Fatal(err)
	}
	got2, _ := qStandby.Get(pyjson.Str(job2.Value("id")))
	if got2.Value("status") != "running" {
		t.Fatalf("standby did not take over after leader Close(): %s", pyjson.Dumps(got2))
	}

	// Simulate crashed holder leaving a SQLite lease row (flock dropped by OS on crash):
	// standby cannot steal before expires_at, and steals cleanly once expires_at passes.
	qStandby.releaseLease()
	base := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	now := base
	clock.SetReplay(&now)
	t.Cleanup(func() { clock.SetReplay(nil) })
	if err := qStandby.exec(
		`INSERT OR REPLACE INTO gpu_queue_leases(name,holder_id,pid,host,acquired_at,expires_at) VALUES(?,?,?,?,?,?)`,
		dispatcherLeaseName, "crashed-host:99999:deadbeef", int64(99999), "crashed-host",
		clock.Format(base), clock.Format(base.Add(30*time.Second)),
	); err != nil {
		t.Fatal(err)
	}
	if held, err := qStandby.acquireOrRenewLease(); err != nil || held {
		t.Fatalf("must not steal unexpired SQLite lease: held=%v err=%v", held, err)
	}
	now = base.Add(31 * time.Second)
	if held, err := qStandby.acquireOrRenewLease(); err != nil || !held {
		t.Fatalf("must steal expired SQLite lease after TTL: held=%v err=%v", held, err)
	}
}

func TestCancelVsLaunchRaceNeverResurrectsAndKillsOrphan(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	cfgPath, _ := writeTempConfig(t, testIdemConfig(t, stateDir))
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	launchEntered := make(chan struct{})
	releaseLaunch := make(chan struct{})
	var killedPID atomic.Int64

	q.ProbeRunner = func(_ *pyjson.Object, _ int) CommandResult {
		return CommandResult{Stdout: "__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX 4090, 24576, 100, 1\n"}
	}
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "setsid -f bash") {
			close(launchEntered)
			<-releaseLaunch
			return CommandResult{Stdout: "__ARK_PID__:91234\n"}
		}
		if strings.Contains(cmd, "kill -TERM") && strings.Contains(cmd, "91234") {
			killedPID.Store(91234)
			return CommandResult{Stdout: "__ARK_KILLED__\n"}
		}
		return CommandResult{Stdout: "__ARK_KILLED__\n"}
	}

	job, err := q.Submit(pyjson.NewObject(
		"project", "prj-cancel",
		"server", "gpu-node-1",
		"job", "race-cancel",
		"command", "sleep 60",
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))

	tickDone := make(chan error, 1)
	go func() {
		tickDone <- q.Tick()
	}()

	<-launchEntered
	canceled, err := q.Cancel(jid)
	if err != nil {
		t.Fatalf("Cancel during in-flight launch: %v", err)
	}
	if canceled.Value("status") != "canceled" {
		t.Fatalf("expected status canceled, got %v", canceled.Value("status"))
	}

	close(releaseLaunch)
	if err := <-tickDone; err != nil {
		t.Fatalf("Tick failed: %v", err)
	}

	after, err := q.Get(jid)
	if err != nil {
		t.Fatal(err)
	}
	if after.Value("status") != "canceled" {
		t.Fatalf("canceled job was resurrected to %v!", after.Value("status"))
	}
	if killedPID.Load() != 91234 {
		t.Fatalf("expected newly launched PID 91234 to be killed immediately after Cancel-vs-Launch race, got %d", killedPID.Load())
	}

	// Verify Cancel() NEVER overwrites a completed job.
	now := clock.UTCNow()
	if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,server,gpu_indices,job,project,owner,session,command,work_dir,env_json,timeout_minutes,ended_at,exit_code)
		VALUES('gpu_done_immutable','completed',?,?,'gpu-node-1','[0]','done','prj-cancel','ana','','echo ok','','{}',60,?,0)`,
		now, now, now); err != nil {
		t.Fatal(err)
	}
	stillDone, err := q.Cancel("gpu_done_immutable")
	if err != nil || stillDone.Value("status") != "completed" {
		t.Fatalf("Cancel overwrote completed job: %v %s", err, pyjson.Dumps(stillDone))
	}
}

func TestLaunchReconcilePendingCancelSweepAndPollFailureTolerance(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	cfgPath, _ := writeTempConfig(t, testIdemConfig(t, stateDir))
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	now := base
	clock.SetReplay(&now)
	t.Cleanup(func() { clock.SetReplay(nil) })

	hostReachable := atomic.Bool{}
	hostReachable.Store(true)
	var cancelDelivered atomic.Int32

	q.ProbeRunner = func(_ *pyjson.Object, _ int) CommandResult {
		return CommandResult{Stdout: "__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX 4090, 24576, 100, 1\n"}
	}
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "setsid -f bash") {
			// Ambiguous launch timeout (remote actually spawned PID 7777 before SSH dropped).
			return CommandResult{ReturnCode: -1, ErrorKind: "timeout", Message: "SSH timed out"}
		}
		if strings.Contains(cmd, "kill -TERM") {
			if !hostReachable.Load() {
				return CommandResult{ReturnCode: 255, ErrorKind: "unreachable", Message: "connection refused"}
			}
			cancelDelivered.Add(1)
			return CommandResult{Stdout: "__ARK_KILLED__\n"}
		}
		if strings.Contains(cmd, "kill -0") {
			if !hostReachable.Load() {
				return CommandResult{ReturnCode: 255, ErrorKind: "unreachable", Message: "connection refused"}
			}
			return CommandResult{Stdout: "__ARK_POLL__:RUNNING:7777\n"}
		}
		return CommandResult{}
	}

	// 1. Ambiguous launch timeout reconciles via Poll and adopts PID 7777 cleanly.
	job, err := q.Submit(pyjson.NewObject(
		"project", "prj-rec",
		"server", "gpu-node-1",
		"job", "reconcile-me",
		"command", "sleep 60",
		"timeout_minutes", int64(5),
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	got, _ := q.Get(jid)
	if got.Value("status") != "running" || got.Value("pid") != int64(7777) || got.Value("pgid") != int64(7777) {
		t.Fatalf("ambiguous launch did not reconcile to running pid/pgid 7777: %s", pyjson.Dumps(got))
	}

	// 2. Host disconnects -> Cancel() sets cancel_requested_at; reconnect sweep delivers kill and clears it.
	hostReachable.Store(false)
	canceled, err := q.Cancel(jid)
	if err != nil {
		t.Fatal(err)
	}
	if canceled.Value("status") != "canceled" || !pyjson.Truthy(canceled.Value("cancel_requested_at")) {
		t.Fatalf("expected cancel_requested_at while unreachable, got %s", pyjson.Dumps(canceled))
	}
	if cancelDelivered.Load() != 0 {
		t.Fatalf("expected 0 delivered cancels while offline, got %d", cancelDelivered.Load())
	}
	// Reconnect -> Tick() sweeps pending cancel and clears cancel_requested_at.
	hostReachable.Store(true)
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	afterSweep, _ := q.Get(jid)
	if cancelDelivered.Load() != 1 || afterSweep.Has("cancel_requested_at") {
		t.Fatalf("pending cancel sweep failed: delivered=%d job=%s", cancelDelivered.Load(), pyjson.Dumps(afterSweep))
	}

	// 3. Stale starting job tolerates 2 transient Unknown polls before marking errored on 3rd.
	staleStamp := clock.Format(base.Add(-3 * time.Minute))
	if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,server,gpu_indices,job,project,owner,session,command,work_dir,env_json,timeout_minutes)
		VALUES('gpu_transient_start','starting',?,?,'gpu-node-1','[0]','ts','prj-rec','ana','','echo hi','','{}',5)`,
		staleStamp, staleStamp); err != nil {
		t.Fatal(err)
	}
	hostReachable.Store(false)
	for tick := 1; tick <= 2; tick++ {
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		st, _ := q.Get("gpu_transient_start")
		if st.Value("status") != "starting" {
			t.Fatalf("tick %d: transient unknown poll should keep starting, got %v", tick, st.Value("status"))
		}
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	st3, _ := q.Get("gpu_transient_start")
	if st3.Value("status") != "errored" {
		t.Fatalf("tick 3: expected errored after 3 unknown polls, got %v", st3.Value("status"))
	}

	// 4. Unreachable running job stays running before timeout, then errors after timeout + 3 poll failures.
	startedAt := clock.Format(base)
	if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,started_at,server,gpu_indices,pid,pgid,job,project,owner,session,command,work_dir,env_json,timeout_minutes)
		VALUES('gpu_dead_host_run','running',?,?,?,'gpu-node-1','[0]',8888,8888,'deadrun','prj-rec','ana','','sleep 999','','{}',5)`,
		startedAt, startedAt, startedAt); err != nil {
		t.Fatal(err)
	}
	// Still within 5m timeout -> stays running across 3 unknown polls.
	now = base.Add(2 * time.Minute)
	for i := 0; i < 3; i++ {
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
	}
	dr1, _ := q.Get("gpu_dead_host_run")
	if dr1.Value("status") != "running" {
		t.Fatalf("unreachable job before timeout should stay running, got %v", dr1.Value("status"))
	}
	// Past 5m timeout with >= 3 failures -> transitions to errored.
	now = base.Add(6 * time.Minute)
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	dr2, _ := q.Get("gpu_dead_host_run")
	if dr2.Value("status") != "errored" || !strings.Contains(pyjson.Str(dr2.Value("error")), "unreachable") {
		t.Fatalf("expected timeout+unreachable errored status, got %s", pyjson.Dumps(dr2))
	}
}

func TestLocalExecSigtermTrapSigkillPGIDAndPreRetryGate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX process-group SIGTERM/SIGKILL test")
	}
	savedGrace := killGraceDecisec
	killGraceDecisec = 5 // 0.5s grace in tests so SIGKILL escalation runs quickly
	t.Cleanup(func() { killGraceDecisec = savedGrace })

	stateDir := filepath.Join(t.TempDir(), "local-pgid-state")
	localOnlyCfg := `enabled: true
servers:
  - name: local-cpu
    backend: local_exec
    backend_config:
      state_dir: ` + stateDir + `
queue:
  enabled: true
  state_dir: ` + stateDir + `
  poll_seconds: 60
`
	cfgPath, _ := writeTempConfig(t, localOnlyCfg)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	// 1. Launch a real local_exec job that traps/ignores SIGTERM and spawns a background child in the same PGID.
	childMarker := filepath.Join(t.TempDir(), "child.pid")
	cmd := `trap '' TERM; (sleep 60 & echo $! > ` + ShlexQuote(childMarker) + `); sleep 60`
	job, err := q.Submit(pyjson.NewObject(
		"project", "prj-pgid",
		"server", "local-cpu",
		"job", "sigterm-trap",
		"command", cmd,
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	running, err := q.Get(jid)
	if err != nil || running.Value("status") != "running" {
		t.Fatalf("expected running local job, got %v %s", err, pyjson.Dumps(running))
	}
	pgid, hasPGID := pgidOf(running)
	if !hasPGID || pgid <= 0 {
		t.Fatalf("expected positive pgid on launched local_exec job: %s", pyjson.Dumps(running))
	}
	// Wait briefly for child PID file so we know child process is running inside PGID.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(childMarker); err == nil && strings.TrimSpace(string(b)) != "" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err := syscall.Kill(-int(pgid), 0); err != nil {
		t.Fatalf("expected PGID %d to be alive before Cancel: %v", pgid, err)
	}

	// Retry MUST refuse a running job with 409.
	if _, err := q.Retry(jid, Unscoped()); err == nil {
		t.Fatal("expected Retry on running job to fail with 409")
	} else {
		var qe *QueueError
		if !errors.As(err, &qe) || qe.Status != 409 {
			t.Fatalf("Retry on running job err = %v, want 409", err)
		}
	}

	// Cancel() MUST escalate SIGTERM -> SIGKILL -pgid and kill the ENTIRE process group.
	canceled, err := q.Cancel(jid)
	if err != nil || canceled.Value("status") != "canceled" {
		t.Fatalf("Cancel failed: %v %s", err, pyjson.Dumps(canceled))
	}
	if err := syscall.Kill(-int(pgid), 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("expected entire PGID %d to be dead (ESRCH) after Cancel, got err=%v", pgid, err)
	}

	// Retry() succeeds now that old PGID is confirmed dead.
	retried, err := q.Retry(jid, Unscoped())
	if err != nil {
		t.Fatalf("Retry after confirmed dead PGID failed: %v", err)
	}
	if retried.Value("retry_of") != jid || retried.Value("attempt") != int64(2) || retried.Value("status") != "queued" {
		t.Fatalf("unexpected retried job: %s", pyjson.Dumps(retried))
	}

	// 2. Launch a second SIGTERM-trapping process, mark it errored in DB while STILL ALIVE,
	//    and verify: (a) unreachable host refuses Retry with 409 GPU_OLD_INSTANCE_ALIVE;
	//    (b) reachable host kills live PGID via VerifyDeadOrKill and ONLY THEN creates retry.
	job2, err := q.Submit(pyjson.NewObject(
		"project", "prj-pgid",
		"server", "local-cpu",
		"job", "sigterm-trap-retry",
		"command", `trap '' TERM; sleep 60`,
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid2 := pyjson.Str(job2.Value("id"))
	// Cancel retried job from step 1 first so Tick only runs job2 cleanly.
	_, _ = q.Cancel(pyjson.Str(retried.Value("id")))
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	run2, _ := q.Get(jid2)
	pgid2, ok := pgidOf(run2)
	if !ok || pgid2 <= 0 {
		t.Fatalf("expected live pgid2: %s", pyjson.Dumps(run2))
	}
	t.Cleanup(func() { _ = syscall.Kill(-int(pgid2), syscall.SIGKILL) })

	// Simulate host disconnect marking job2 errored while process group is still alive.
	if err := q.exec("UPDATE gpu_jobs SET status='errored', ended_at=?, error='simulated drop' WHERE id=?", clock.UTCNow(), jid2); err != nil {
		t.Fatal(err)
	}

	// (a) While LocalRunner cannot reach host -> Retry refuses with 409 GPU_OLD_INSTANCE_ALIVE.
	q.LocalRunner = func(_ context.Context, _ string, _ int) CommandResult {
		return CommandResult{ReturnCode: 255, ErrorKind: "unreachable", Message: "host unreachable"}
	}
	beforeCount := countJobsInDB(t, q)
	_, err = q.Retry(jid2, Unscoped())
	var qe *QueueError
	if !errors.As(err, &qe) || qe.Status != 409 || QueueErrorCode(qe, "") != CodeOldInstanceAlive {
		t.Fatalf("expected 409 GPU_OLD_INSTANCE_ALIVE when unverifiable, got %v", err)
	}
	if countJobsInDB(t, q) != beforeCount {
		t.Fatalf("refused retry must not insert a new row")
	}

	// (b) Restore real local execution -> Retry runs VerifyDeadOrKill (SIGKILL -pgid2) and then succeeds!
	q.LocalRunner = nil
	retried2, err := q.Retry(jid2, Unscoped())
	if err != nil {
		t.Fatalf("Retry with reachable live PGID failed: %v", err)
	}
	if err := syscall.Kill(-int(pgid2), 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("old PGID %d still alive after Retry succeeded: %v", pgid2, err)
	}
	if retried2.Value("retry_of") != jid2 || retried2.Value("attempt") != int64(2) {
		t.Fatalf("unexpected retried2 metadata: %s", pyjson.Dumps(retried2))
	}
}

func TestHostSideLaunchShellProcessIdempotent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX flock host-side idempotency test")
	}
	savedGrace := killGraceDecisec
	killGraceDecisec = 5
	t.Cleanup(func() { killGraceDecisec = savedGrace })

	stateDir := filepath.Join(t.TempDir(), "host-idem")
	marker := filepath.Join(t.TempDir(), "starts.txt")
	cfg := pyjson.NewObject("queue", pyjson.NewObject("state_dir", stateDir))
	server := pyjson.NewObject("name", "local-box", "backend", "local_exec")
	job := pyjson.NewObject(
		"id", "gpu_host_idem_0001",
		"job", "host-idem",
		"command", "echo STARTED >> "+ShlexQuote(marker)+"; echo LOG_LINE; sleep 30",
		"execution_mode", "managed",
	)
	runLocal := func(ctx context.Context, cmd string, timeout int) CommandResult {
		return RunLocalCommandContext(ctx, cmd, timeout)
	}

	res1, err := launchShellProcess(context.Background(), server, job, cfg, nil, "process", runLocal)
	if err != nil || res1.Status != "running" || res1.PID <= 0 {
		t.Fatalf("first launch failed: %+v %v", res1, err)
	}
	t.Cleanup(func() {
		j := job.Copy().Set("pid", res1.PID).Set("pgid", res1.PID)
		_ = cancelShellProcess(context.Background(), server, j, cfg, runLocal)
		_ = syscall.Kill(-int(res1.PID), syscall.SIGKILL)
	})

	// Wait until marker has been written by the first launch.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(marker); err == nil && strings.Contains(string(b), "STARTED") {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	// Second launchShellProcess for the EXACT same job ID must idempotently return the existing PID!
	res2, err := launchShellProcess(context.Background(), server, job, cfg, nil, "process", runLocal)
	if err != nil || res2.Status != "running" || res2.PID != res1.PID {
		t.Fatalf("second launchShellProcess spawned a new process or failed: first=%+v second=%+v err=%v", res1, res2, err)
	}
	time.Sleep(150 * time.Millisecond)
	markerData, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(string(markerData)), "\n"); len(lines) != 1 {
		t.Fatalf("expected strictly 1 STARTED entry, got %d: %q", len(lines), string(markerData))
	}
	logData, err := os.ReadFile(res1.LogPath)
	if err != nil || !strings.Contains(string(logData), "LOG_LINE") {
		t.Fatalf("expected existing job.log preserved without truncation, got %q (%v)", string(logData), err)
	}
}

type fakeWorkerBridge struct {
	nodes       []WorkerNode
	launchReq   WorkerJobLaunch
	launchErr   error
	pollState   WorkerJobState
	pollErr     error
	pollCalls   atomic.Int32
	cancelCalls atomic.Int32
}

func (f *fakeWorkerBridge) ListComputeNodes() []WorkerNode { return f.nodes }
func (f *fakeWorkerBridge) GetComputeNode(wid string) (WorkerNode, bool) {
	for _, n := range f.nodes {
		if n.WorkerID == wid {
			return n, true
		}
	}
	return WorkerNode{}, false
}
func (f *fakeWorkerBridge) ProbeComputeNode(_ context.Context, _ string) (WorkerTelemetry, error) {
	return WorkerTelemetry{}, nil
}
func (f *fakeWorkerBridge) LaunchComputeJob(_ context.Context, _ string, req WorkerJobLaunch) (WorkerJobLaunched, error) {
	f.launchReq = req
	if f.launchErr != nil {
		return WorkerJobLaunched{}, f.launchErr
	}
	return WorkerJobLaunched{JobID: req.JobID, Status: "running", PID: 4321, PGID: 4321, LogPath: "/tmp/w.log"}, nil
}
func (f *fakeWorkerBridge) PollComputeJob(_ context.Context, _, _ string) (WorkerJobState, error) {
	f.pollCalls.Add(1)
	return f.pollState, f.pollErr
}
func (f *fakeWorkerBridge) CancelComputeJob(_ context.Context, _, _ string, _ int) error {
	f.cancelCalls.Add(1)
	return nil
}
func (f *fakeWorkerBridge) ComputeJobLogs(_ context.Context, _, _ string, _ int) (WorkerJobLogs, error) {
	return WorkerJobLogs{}, nil
}

func TestWorkerTunnelDeterministicNamingZeroGPUAndDirectModeOfflineSkip(t *testing.T) {
	// 1. Offline/online flipping must NEVER allow Worker B to steal Worker A's canonical name.
	bridge1 := &fakeWorkerBridge{
		nodes: []WorkerNode{
			{WorkerID: "wid-2", Name: "shared-box", Online: true},
			{WorkerID: "wid-1", Name: "shared-box", Online: false},
		},
	}
	cfg1, ok := mergeWorkerNodesIntoConfig(nil, bridge1)
	if !ok {
		t.Fatal("expected merged config")
	}
	nameFor := func(cfg *pyjson.Object, wid string) string {
		for _, item := range cfg.Value("servers").([]any) {
			o := item.(*pyjson.Object)
			if workerIDOf(o) == wid {
				return pyjson.Str(o.Value("name"))
			}
		}
		return ""
	}
	if nameFor(cfg1, "wid-1") != "shared-box" || nameFor(cfg1, "wid-2") != "shared-box-wid-2" {
		t.Fatalf("unexpected names when wid-1 offline: wid-1=%q wid-2=%q", nameFor(cfg1, "wid-1"), nameFor(cfg1, "wid-2"))
	}
	bridge1.nodes[0].Online = false
	bridge1.nodes[1].Online = true
	cfg2, _ := mergeWorkerNodesIntoConfig(nil, bridge1)
	if nameFor(cfg2, "wid-1") != "shared-box" || nameFor(cfg2, "wid-2") != "shared-box-wid-2" {
		t.Fatalf("names shifted after online flip: wid-1=%q wid-2=%q", nameFor(cfg2, "wid-1"), nameFor(cfg2, "wid-2"))
	}

	// 2. Managed 0-GPU job passes explicit non-nil empty GPUIndices and CUDA_VISIBLE_DEVICES="".
	srv := findServer(cfg2, "shared-box")
	wb := &workerTunnelBackend{deps: BackendDeps{WorkerBridge: bridge1}}
	job := pyjson.NewObject("id", "gpu_w0", "command", "echo cpu", "execution_mode", "managed")
	res, err := wb.Launch(context.Background(), srv, job, cfg2, nil)
	if err != nil || res.Status != "running" || res.PGID != 4321 {
		t.Fatalf("worker launch failed: %+v %v", res, err)
	}
	if bridge1.launchReq.GPUIndices == nil || len(bridge1.launchReq.GPUIndices) != 0 {
		t.Fatalf("expected non-nil empty GPUIndices for 0-GPU managed job, got %#v", bridge1.launchReq.GPUIndices)
	}
	if v, exists := bridge1.launchReq.Env["CUDA_VISIBLE_DEVICES"]; !exists || v != "" {
		t.Fatalf("expected explicit CUDA_VISIBLE_DEVICES=\"\" for 0-GPU managed job, got %#v", bridge1.launchReq.Env)
	}

	// 3. Launch RPC timeout/disconnect reconciles via PollComputeJob and adopts running job.
	bridge1.launchErr = errors.New("rpc timeout")
	bridge1.pollState = WorkerJobState{JobID: "gpu_w1", Status: "running", PID: 5555, LogPath: "/tmp/rec.log"}
	recRes, err := wb.Launch(context.Background(), srv, pyjson.NewObject("id", "gpu_w1", "command", "sleep 10"), cfg2, []int{0})
	if err != nil || recRes.Status != "running" || recRes.PID != 5555 || bridge1.pollCalls.Load() != 1 {
		t.Fatalf("worker launch reconcile failed: res=%+v err=%v polls=%d", recRes, err, bridge1.pollCalls.Load())
	}

	// 4. Direct mode skips worker_offline and worker_unavailable probe errors in selectPlacement.
	results := []*pyjson.Object{
		pyjson.NewObject("server", "shared-box", "ok", false,
			"error", pyjson.NewObject("kind", "worker_offline", "message", "compute worker is offline")),
		pyjson.NewObject("server", "shared-box-wid-2", "ok", false,
			"error", pyjson.NewObject("kind", "worker_unavailable", "message", "bridge missing")),
	}
	directJob := pyjson.NewObject("execution_mode", "direct", "gpu_count", int64(0))
	if sel := selectPlacement(directJob, cfg2, results, nil, nil, nil, nil); sel != nil {
		t.Fatalf("direct mode must skip worker_offline and worker_unavailable, got %#v", sel)
	}
}
