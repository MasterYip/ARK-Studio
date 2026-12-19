// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

func writeTempConfig(t *testing.T, yamlText string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	if err := os.WriteFile(cfgPath, []byte(yamlText), 0o600); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "queue.sqlite3")
	t.Setenv("ARK_GPU_QUEUE_DB", dbPath)
	return cfgPath, dir
}

func TestConfigUnifiedBackendsAndSecurity(t *testing.T) {
	useIsolatedProbeLock(t)
	yamlCfg := `enabled: true
servers:
  - name: gpu-node-a
    host: 10.0.0.10
  - name: cpu-node-b
    host: 10.0.0.11
    backend: ssh_exec
    tags: [cpu]
  - name: local-host
    backend: local_exec
    tags: [local]
  - name: slurm-hpc
    backend: slurm
    backend_config:
      local: true
      partition: compute
      account: research
      qos: normal
      probe_sinfo: true
      sbatch_args:
        - --exclusive
  - name: custom-sched
    backend: external_script
    backend_config:
      script: /usr/local/bin/ark-sched-adapter
      timeout_seconds: 25
      probe: false
queue:
  enabled: true
  max_cpu_jobs_per_host: 4
`
	parsed, err := ParseYAML(yamlCfg)
	if err != nil {
		t.Fatalf("ParseYAML: %v", err)
	}
	cfg, err := Validate(parsed)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	q := cfg.Value("queue").(*pyjson.Object)
	if QueueMaxCPUJobsPerHost(q) != 4 {
		t.Fatalf("max_cpu_jobs_per_host = %d, want 4", QueueMaxCPUJobsPerHost(q))
	}

	sGPU := findServer(cfg, "gpu-node-a")
	if ServerBackend(sGPU) != "ssh_gpu" || !ServerHasGPU(sGPU) {
		t.Fatalf("gpu-node-a defaults wrong: backend=%s gpu=%v", ServerBackend(sGPU), ServerHasGPU(sGPU))
	}
	sCPU := findServer(cfg, "cpu-node-b")
	if ServerBackend(sCPU) != "ssh_exec" || ServerHasGPU(sCPU) {
		t.Fatalf("cpu-node-b wrong: backend=%s gpu=%v", ServerBackend(sCPU), ServerHasGPU(sCPU))
	}
	sLocal := findServer(cfg, "local-host")
	if pyjson.Str(sLocal.Value("host")) != "localhost" || !ServerIsLocal(sLocal) {
		t.Fatalf("local-host should default host to localhost: %v", sLocal.Value("host"))
	}
	sSlurm := findServer(cfg, "slurm-hpc")
	if pyjson.Str(sSlurm.Value("host")) != "localhost" || !ServerIsLocal(sSlurm) {
		t.Fatalf("local slurm should default host to localhost: %v", sSlurm.Value("host"))
	}
	sExt := findServer(cfg, "custom-sched")
	if pyjson.Str(sExt.Value("host")) != "localhost" {
		t.Fatalf("external_script should default host to localhost")
	}
	// PublicServer MUST NOT expose backend_config (admin script path).
	pub := PublicServer(sExt)
	if pub.Has("backend_config") {
		t.Fatalf("PublicServer leaked backend_config: %s", string(pyjson.Dumps(pub)))
	}
	if pyjson.Str(pub.Value("backend")) != "external_script" {
		t.Fatalf("PublicServer missing backend: %s", string(pyjson.Dumps(pub)))
	}

	// Negative security & validation checks.
	badCases := []struct {
		name string
		src  string
		want string
	}{
		{"unknown backend", "servers:\n  - name: a\n    host: 10.0.0.1\n    backend: magic\n", "backend must be one of"},
		{"external_script missing script", "servers:\n  - name: a\n    backend: external_script\n", "backend_config.script is required"},
		{"external_script relative script", "servers:\n  - name: a\n    backend: external_script\n    backend_config:\n      script: ./adapter.sh\n", "absolute POSIX path"},
		{"external_script dotdot script", "servers:\n  - name: a\n    backend: external_script\n    backend_config:\n      script: /opt/../etc/passwd\n", "absolute POSIX path"},
		{"credential in backend_config", "servers:\n  - name: a\n    backend: slurm\n    backend_config:\n      local: true\n      api_key: nope\n", "credential field"},
		{"injection in slurm sbatch_args", "servers:\n  - name: a\n    backend: slurm\n    backend_config:\n      local: true\n      sbatch_args:\n        - \"--partition=a;rm -rf /\"\n", "not a safe sbatch flag"},
		{"injection in slurm partition", "servers:\n  - name: a\n    backend: slurm\n    backend_config:\n      local: true\n      partition: \"gpu;id\"\n", "invalid characters"},
	}
	for _, tc := range badCases {
		p, err := ParseYAML(tc.src)
		if err != nil {
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: ParseYAML err = %q, want substring %q", tc.name, err.Error(), tc.want)
			}
			continue
		}
		if _, err := Validate(p); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: Validate err = %v, want substring %q", tc.name, err, tc.want)
		}
	}
}

func TestProbeDecouplingNonGPUAndSlurm(t *testing.T) {
	// 1. ssh_exec server should NEVER invoke GPU runner and should return ok: true, telemetry_level: "process".
	gpuCalled := false
	gpuRunner := func(_ *pyjson.Object, _ int) CommandResult {
		gpuCalled = true
		return CommandResult{ReturnCode: 127, ErrorKind: "command_failed", Message: "nvidia-smi: command not found"}
	}
	sysRunner := func(_ context.Context, _ *pyjson.Object, _ int) CommandResult {
		return CommandResult{Stdout: "__ARK_LOAD__\n1.50 1.20 0.90\n__ARK_NPROC__\n16\n__ARK_MEM__\n65536 16384 10000 49152\n__ARK_CPU__\n75.0 id\n"}
	}
	srv := pyjson.NewObject("name", "cpu-box", "host", "10.0.0.20", "port", int64(22), "user", "dev",
		"backend", "ssh_exec", "gpu", false, "timeout_seconds", int64(5))
	res, err := ProbeServerContext(context.Background(), srv, gpuRunner, 5, sysRunner)
	if err != nil {
		t.Fatal(err)
	}
	if gpuCalled {
		t.Fatal("ssh_exec probe must not invoke nvidia-smi GPU runner")
	}
	if !pyjson.Truthy(res.Value("ok")) {
		t.Fatalf("ssh_exec probe not ok: %s", string(pyjson.Dumps(res)))
	}
	if res.Value("telemetry_level") != "process" || res.Value("backend") != "ssh_exec" {
		t.Fatalf("unexpected backend/telemetry_level: %s", string(pyjson.Dumps(res)))
	}
	sys := res.Value("system").(*pyjson.Object)
	if sys.Value("cores") != int64(16) || sys.Value("memory_available_mb") != int64(49152) {
		t.Fatalf("system metrics not parsed: %s", string(pyjson.Dumps(sys)))
	}

	// 2. slurm server without probe_sinfo returns ok: true, telemetry_level: "external".
	slurmSrv := pyjson.NewObject("name", "slurm-box", "host", "localhost", "port", int64(22), "user", "",
		"backend", "slurm", "backend_config", pyjson.NewObject("local", true, "probe_sinfo", false))
	sRes, err := ProbeServerContext(context.Background(), slurmSrv, gpuRunner, 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !pyjson.Truthy(sRes.Value("ok")) || sRes.Value("telemetry_level") != "external" || sRes.Value("backend") != "slurm" {
		t.Fatalf("slurm probe unexpected: %s", string(pyjson.Dumps(sRes)))
	}
}

func TestLocalExecEndToEndLaunchPollLogsAndCancel(t *testing.T) {
	useIsolatedProbeLock(t)
	stateDir := filepath.Join(t.TempDir(), "local-state")
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: local-cpu
    backend: local_exec
    backend_config:
      state_dir: `+stateDir+`
queue:
  enabled: true
  state_dir: `+stateDir+`
  poll_seconds: 60
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	// Submit a local CPU job (gpu_count defaults to 0 for local_exec!).
	job, err := q.Submit(pyjson.NewObject(
		"server", "local-cpu",
		"job", "local-hello",
		"command", "echo hello_from_local_exec && echo CUDA=$CUDA_VISIBLE_DEVICES",
	), false)
	if err != nil {
		t.Fatalf("Submit local job: %v", err)
	}
	if job.Value("gpu_count") != int64(0) || job.Value("backend") != "local_exec" || job.Value("telemetry_level") != "process" {
		t.Fatalf("unexpected local job defaults: %s", string(pyjson.Dumps(job)))
	}
	jid := pyjson.Str(job.Value("id"))

	// Tick launches the local job.
	if err := q.Tick(); err != nil {
		t.Fatalf("Tick 1: %v", err)
	}
	// Wait briefly for the echo command to finish, then Tick to reap.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if err := q.Tick(); err != nil {
			t.Fatalf("Tick poll: %v", err)
		}
		got, err := q.Get(jid)
		if err != nil {
			t.Fatal(err)
		}
		if got.Value("status") == "completed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	doneJob, err := q.Get(jid)
	if err != nil {
		t.Fatal(err)
	}
	if doneJob.Value("status") != "completed" || doneJob.Value("exit_code") != int64(0) {
		t.Fatalf("local job did not complete cleanly: %s", string(pyjson.Dumps(doneJob)))
	}
	logs, err := q.Logs(jid, int64(50))
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	logText := pyjson.Str(logs.Value("log"))
	if !strings.Contains(logText, "hello_from_local_exec") || !strings.Contains(logText, "CUDA=") {
		t.Fatalf("unexpected local logs: %q", logText)
	}

	// Now test Cancel on a running local job.
	sleepJob, err := q.Submit(pyjson.NewObject(
		"server", "local-cpu",
		"job", "local-sleep",
		"command", "sleep 30",
	), false)
	if err != nil {
		t.Fatal(err)
	}
	sid := pyjson.Str(sleepJob.Value("id"))
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	running, _ := q.Get(sid)
	if running.Value("status") != "running" {
		t.Fatalf("expected running sleep job, got %s", string(pyjson.Dumps(running)))
	}
	canceled, err := q.Cancel(sid)
	if err != nil {
		t.Fatal(err)
	}
	if canceled.Value("status") != "canceled" {
		t.Fatalf("expected canceled status, got %v", canceled.Value("status"))
	}
}

func TestCPUPlacementMixedConstraintsAndDirectMode(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: gpu-tight-ram
    host: 10.0.0.30
    tags: [gpu]
  - name: gpu-big-ram
    host: 10.0.0.31
    tags: [gpu]
  - name: cpu-worker
    host: 10.0.0.32
    backend: ssh_exec
    tags: [cpu]
queue:
  enabled: true
  max_cpu_jobs_per_host: 1
  min_free_memory_mb: 1024
  max_utilization_pct: 20
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	// Mock probes:
	// - gpu-tight-ram: 1 free GPU (24GB), 4 cores, 4096 MB free RAM, 10% CPU
	// - gpu-big-ram:   1 free GPU (24GB), 32 cores, 65536 MB free RAM, 20% CPU
	// - cpu-worker:    no GPU, 64 cores, 128000 MB free RAM, 5% CPU
	q.ProbeRunner = func(server *pyjson.Object, _ int) CommandResult {
		switch pyjson.Str(server.Value("name")) {
		case "gpu-tight-ram":
			return CommandResult{Stdout: "__ARK_LOAD__\n0.40 0.40 0.40\n__ARK_NPROC__\n4\n__ARK_MEM__\n8192 4096 1024 4096\n__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX, 24576, 512, 5, 1, 40, 20\n"}
		case "gpu-big-ram":
			return CommandResult{Stdout: "__ARK_LOAD__\n6.40 6.00 5.50\n__ARK_NPROC__\n32\n__ARK_MEM__\n98304 32768 10000 65536\n__ARK_BUS__\n0, 0000:01:00.0\n__ARK_PROC__\n__ARK_ENV__\n__ARK_GPU__\n0, RTX, 24576, 1024, 8, 2, 42, 25\n"}
		}
		return CommandResult{ReturnCode: 1, ErrorKind: "command_failed"}
	}
	var mu sync.Mutex
	launchedScripts := map[string]string{}
	nextPID := int64(5000)
	q.CommandRunner = func(server *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "__ARK_LOAD__") {
			// ssh_exec SystemOnlyCommand for cpu-worker
			return CommandResult{Stdout: "__ARK_LOAD__\n3.20 3.00 2.80\n__ARK_NPROC__\n64\n__ARK_MEM__\n131072 3072 100000 128000\n__ARK_CPU__\n95.0 id\n"}
		}
		if strings.Contains(cmd, "setsid -f bash") {
			mu.Lock()
			nextPID++
			pid := nextPID
			launchedScripts[pyjson.Str(server.Value("name"))+":"+pyjson.Str(pid)] = cmd
			mu.Unlock()
			return CommandResult{Stdout: pyjson.Str(pid) + "\n"}
		}
		if strings.Contains(cmd, "kill -0") {
			return CommandResult{Stdout: "RUNNING\n"}
		}
		return CommandResult{}
	}

	// 1. GPU+CPU mixed job: needs 1 GPU + 16 cores + 32000 MB RAM -> MUST skip gpu-tight-ram & cpu-worker, pick gpu-big-ram!
	mixed, err := q.Submit(pyjson.NewObject(
		"job", "mixed-train",
		"command", "python train.py",
		"gpu_count", int64(1),
		"cpu_cores", int64(16),
		"min_free_ram_mb", int64(32000),
	), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	mixedAfter, _ := q.Get(pyjson.Str(mixed.Value("id")))
	if mixedAfter.Value("status") != "running" || mixedAfter.Value("server") != "gpu-big-ram" {
		t.Fatalf("mixed job placement wrong: %s", string(pyjson.Dumps(mixedAfter)))
	}

	// 2. Managed CPU-only job (gpu_count: 0): should pick cpu-worker (lowest CPU 5%, highest RAM 128GB) and set CUDA_VISIBLE_DEVICES=''.
	cpu1, err := q.Submit(pyjson.NewObject(
		"job", "cpu-prep-1",
		"command", "python preprocess.py",
		"gpu_count", int64(0),
		"cpu_cores", int64(8),
		"min_free_ram_mb", int64(8192),
	), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	cpu1After, _ := q.Get(pyjson.Str(cpu1.Value("id")))
	if cpu1After.Value("status") != "running" || cpu1After.Value("server") != "cpu-worker" {
		t.Fatalf("cpu job 1 placement wrong: %s", string(pyjson.Dumps(cpu1After)))
	}
	mu.Lock()
	cpuScript := launchedScripts["cpu-worker:"+pyjson.Str(cpu1After.Value("pid"))]
	mu.Unlock()
	if !strings.Contains(cpuScript, "CUDA_VISIBLE_DEVICES=") {
		t.Fatalf("managed CPU job should explicitly clear CUDA_VISIBLE_DEVICES, got: %s", cpuScript)
	}

	// 3. Second CPU job targeting cpu-worker must stay queued due to max_cpu_jobs_per_host: 1!
	cpu2, err := q.Submit(pyjson.NewObject(
		"job", "cpu-prep-2",
		"server", "cpu-worker",
		"command", "python preprocess2.py",
		"gpu_count", int64(0),
	), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	cpu2After, _ := q.Get(pyjson.Str(cpu2.Value("id")))
	if cpu2After.Value("status") != "queued" {
		t.Fatalf("expected cpu2 to stay queued under max_cpu_jobs_per_host=1, got %v", cpu2After.Value("status"))
	}

	// 4. Direct arbitrary command mode on gpu-tight-ram: bypasses GPU VRAM check and leaves CUDA_VISIBLE_DEVICES untouched!
	directJob, err := q.Submit(pyjson.NewObject(
		"job", "direct-sync",
		"server", "gpu-tight-ram",
		"execution_mode", "direct",
		"command", "rsync -a /src /dst",
	), false)
	if err != nil {
		t.Fatal(err)
	}
	if directJob.Value("gpu_count") != int64(0) || directJob.Value("execution_mode") != "direct" {
		t.Fatalf("direct job defaults wrong: %s", string(pyjson.Dumps(directJob)))
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	directAfter, _ := q.Get(pyjson.Str(directJob.Value("id")))
	if directAfter.Value("status") != "running" || directAfter.Value("server") != "gpu-tight-ram" {
		t.Fatalf("direct job did not launch: %s", string(pyjson.Dumps(directAfter)))
	}
	mu.Lock()
	directScript := launchedScripts["gpu-tight-ram:"+pyjson.Str(directAfter.Value("pid"))]
	mu.Unlock()
	if strings.Contains(directScript, "CUDA_VISIBLE_DEVICES=") {
		t.Fatalf("direct mode must NOT overwrite CUDA_VISIBLE_DEVICES: %s", directScript)
	}
}

func TestDAGWorkflowExecutionFailureCascadeAndCycleRejection(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: cpu-node
    host: 10.0.0.40
    backend: ssh_exec
queue:
  enabled: true
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	// 1. Cycle detection: must reject 2-step cycle and self-loop with HTTP 400.
	_, err = q.SubmitWorkflow(pyjson.NewObject("steps", []any{
		pyjson.NewObject("step_id", "a", "command", "echo a", "depends_on", []any{"b"}),
		pyjson.NewObject("step_id", "b", "command", "echo b", "depends_on", []any{"a"}),
	}), false)
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got: %v", err)
	}
	_, err = q.SubmitWorkflow(pyjson.NewObject("steps", []any{
		pyjson.NewObject("step_id", "self", "command", "echo s", "depends_on", []any{"self"}),
	}), false)
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected self-cycle error, got: %v", err)
	}

	// Track mock job exit codes by job ID.
	exitCodes := map[string]string{}
	pidCounter := int64(7000)
	pidToJob := map[int64]string{}
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "__ARK_LOAD__") {
			return CommandResult{Stdout: "__ARK_LOAD__\n0.2 0.2 0.2\n__ARK_NPROC__\n8\n__ARK_MEM__\n16384 2048 10000 14336\n__ARK_CPU__\n98.0 id\n"}
		}
		if strings.Contains(cmd, "setsid -f bash") {
			pidCounter++
			for _, tok := range strings.Split(cmd, "/") {
				if strings.HasPrefix(tok, "gpu_") {
					jid := strings.TrimRight(tok, "'\" \n")
					if idx := strings.IndexAny(jid, " '\"/"); idx > 0 {
						jid = jid[:idx]
					}
					pidToJob[pidCounter] = jid
					break
				}
			}
			return CommandResult{Stdout: pyjson.Str(pidCounter) + "\n"}
		}
		if strings.Contains(cmd, "kill -0") {
			for jid, code := range exitCodes {
				if strings.Contains(cmd, jid) {
					if code == "RUNNING" {
						return CommandResult{Stdout: "RUNNING\n"}
					}
					return CommandResult{Stdout: "DONE:" + code + "\n"}
				}
			}
			return CommandResult{Stdout: "RUNNING\n"}
		}
		return CommandResult{}
	}

	// 2. Happy path 3-step DAG: prep -> train -> eval
	wf, err := q.SubmitWorkflow(pyjson.NewObject(
		"group_id", "wf_happy",
		"steps", []any{
			pyjson.NewObject("step_id", "prep", "server", "cpu-node", "command", "echo prep"),
			pyjson.NewObject("step_id", "train", "server", "cpu-node", "command", "echo train", "depends_on", []any{"prep"}),
			pyjson.NewObject("step_id", "eval", "server", "cpu-node", "command", "echo eval", "depends_on", []any{"train"}),
		},
	), false)
	if err != nil {
		t.Fatalf("SubmitWorkflow: %v", err)
	}
	wfJobs := wf.Value("jobs").([]any)
	prepID := pyjson.Str(wfJobs[0].(*pyjson.Object).Value("id"))
	trainID := pyjson.Str(wfJobs[1].(*pyjson.Object).Value("id"))
	evalID := pyjson.Str(wfJobs[2].(*pyjson.Object).Value("id"))
	if waiting := wfJobs[1].(*pyjson.Object).Value("waiting_on").([]any); len(waiting) != 1 || waiting[0] != prepID {
		t.Fatalf("train waiting_on = %v, want [%s]", waiting, prepID)
	}

	exitCodes[prepID] = "RUNNING"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	p1, _ := q.Get(prepID)
	t1, _ := q.Get(trainID)
	e1, _ := q.Get(evalID)
	if p1.Value("status") != "running" || t1.Value("status") != "queued" || e1.Value("status") != "queued" {
		t.Fatalf("step 1 statuses wrong: prep=%v train=%v eval=%v", p1.Value("status"), t1.Value("status"), e1.Value("status"))
	}

	// Complete prep -> train should start, eval still queued.
	exitCodes[prepID] = "0"
	exitCodes[trainID] = "RUNNING"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	p2, _ := q.Get(prepID)
	t2, _ := q.Get(trainID)
	e2, _ := q.Get(evalID)
	if p2.Value("status") != "completed" || t2.Value("status") != "running" || e2.Value("status") != "queued" {
		t.Fatalf("step 2 statuses wrong: prep=%v train=%v eval=%v", p2.Value("status"), t2.Value("status"), e2.Value("status"))
	}

	// Complete train -> eval should start.
	exitCodes[trainID] = "0"
	exitCodes[evalID] = "RUNNING"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	e3, _ := q.Get(evalID)
	if e3.Value("status") != "running" {
		t.Fatalf("expected eval running, got %v", e3.Value("status"))
	}

	// 3. Failure cascade (all_ok) vs all_done policy.
	var woken []string
	q.OnFinished = func(job *pyjson.Object, _ Wake) error {
		woken = append(woken, pyjson.Str(job.Value("job"))+":"+pyjson.Str(job.Value("status")))
		return nil
	}
	wfFail, err := q.SubmitWorkflowWake(pyjson.NewObject(
		"group_id", "wf_fail",
		"steps", []any{
			pyjson.NewObject("step_id", "s1", "server", "cpu-node", "command", "exit 2"),
			pyjson.NewObject("step_id", "s2", "server", "cpu-node", "command", "echo s2", "depends_on", []any{"s1"}, "depend_policy", "all_ok"),
			pyjson.NewObject("step_id", "s3", "server", "cpu-node", "command", "echo s3", "depends_on", []any{"s2"}, "depend_policy", "all_ok"),
			pyjson.NewObject("step_id", "cleanup", "server", "cpu-node", "command", "echo clean", "depends_on", []any{"s1"}, "depend_policy", "all_done"),
		},
	), false, nil, Wake{Session: "sess_test"})
	if err != nil {
		t.Fatal(err)
	}
	fj := wfFail.Value("jobs").([]any)
	s1ID := pyjson.Str(fj[0].(*pyjson.Object).Value("id"))
	s2ID := pyjson.Str(fj[1].(*pyjson.Object).Value("id"))
	s3ID := pyjson.Str(fj[2].(*pyjson.Object).Value("id"))
	cleanID := pyjson.Str(fj[3].(*pyjson.Object).Value("id"))

	exitCodes[s1ID] = "RUNNING"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	// Fail s1 -> next tick should cancel s2 AND s3 (cascade!) AND launch cleanup (all_done)!
	exitCodes[s1ID] = "2"
	exitCodes[cleanID] = "RUNNING"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	g1, _ := q.Get(s1ID)
	g2, _ := q.Get(s2ID)
	g3, _ := q.Get(s3ID)
	gClean, _ := q.Get(cleanID)
	if g1.Value("status") != "errored" {
		t.Fatalf("s1 want errored, got %v", g1.Value("status"))
	}
	if g2.Value("status") != "canceled" || !strings.Contains(pyjson.Str(g2.Value("error")), "upstream job "+s1ID) {
		t.Fatalf("s2 should auto-cancel on s1 failure: %s", string(pyjson.Dumps(g2)))
	}
	if g3.Value("status") != "canceled" || !strings.Contains(pyjson.Str(g3.Value("error")), "upstream job "+s2ID) {
		t.Fatalf("s3 should cascade-cancel on s2 cancel: %s", string(pyjson.Dumps(g3)))
	}
	if gClean.Value("status") != "running" {
		t.Fatalf("cleanup with all_done should still run, got %v", gClean.Value("status"))
	}
	if len(woken) < 3 {
		t.Fatalf("expected OnFinished wake notifications for errored + cascaded canceled jobs, got %v", woken)
	}
}

func TestSlurmBackendLifecycleAndSanitization(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: hpc-slurm
    backend: slurm
    backend_config:
      local: true
      partition: gpu-a100
      account: lab-acct
      qos: high
      probe_sinfo: true
      state_dir: /scratch/ark-slurm
queue:
  enabled: true
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	phase := "pending"
	var seenSbatch, seenScancel string
	q.LocalRunner = func(_ context.Context, cmd string, _ int) CommandResult {
		switch {
		case strings.Contains(cmd, "sinfo -h"):
			return CommandResult{Stdout: "gpu-a100*|up|idle|4|gpu:a100:8\ncpu-std|up|mix|12|(null)\n"}
		case strings.Contains(cmd, "sbatch --parsable"):
			seenSbatch = cmd
			return CommandResult{Stdout: "987654;cluster1\n"}
		case strings.Contains(cmd, "squeue -j"):
			switch phase {
			case "pending":
				return CommandResult{Stdout: "987654|PENDING||Resources\n"}
			case "configuring":
				return CommandResult{Stdout: "987654|CONFIGURING|node01|None\n"}
			case "running":
				return CommandResult{Stdout: "987654|RUNNING|node01|None\n"}
			default:
				return CommandResult{Stdout: ""}
			}
		case strings.Contains(cmd, "sacct -j"):
			if phase == "completed" {
				return CommandResult{Stdout: "987654|COMPLETED|0:0\n987654.batch|COMPLETED|0:0\n"}
			}
			return CommandResult{Stdout: "987654|FAILED|1:0\n"}
		case strings.Contains(cmd, "scancel"):
			seenScancel = cmd
			return CommandResult{Stdout: ""}
		case strings.Contains(cmd, "tail -n"):
			return CommandResult{Stdout: "slurm line 1\nslurm OOM error\n"}
		}
		return CommandResult{}
	}

	// Probe sinfo
	cfg, _ := q.loadConfig()
	srv := findServer(cfg, "hpc-slurm")
	probeRes, err := q.backendFor(srv).Probe(context.Background(), srv, 10)
	if err != nil || !pyjson.Truthy(probeRes.Value("ok")) {
		t.Fatalf("slurm probe failed: %v %v", err, probeRes)
	}
	parts, _ := probeRes.Value("slurm_partitions").([]any)
	if len(parts) != 2 || probeRes.Value("telemetry_level") != "external" {
		t.Fatalf("unexpected slurm probe: %s", string(pyjson.Dumps(probeRes)))
	}

	// Submit job to Slurm with GPU + CPU + RAM + resource_spec.
	job, err := q.Submit(pyjson.NewObject(
		"server", "hpc-slurm",
		"job", "slurm-train",
		"command", "python train_ddp.py",
		"work_dir", "/scratch/project",
		"gpu_count", int64(2),
		"cpu_cores", int64(16),
		"min_free_ram_mb", int64(65536),
		"resource_spec", pyjson.NewObject("nodes", int64(1), "constraint", "a100"),
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))

	// Tick 1: sbatch submits -> status queued, external_id 987654, external_state PENDING
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j1, _ := q.Get(jid)
	if j1.Value("external_id") != "987654" || j1.Value("status") != "queued" || j1.Value("backend") != "slurm" {
		t.Fatalf("after sbatch: %s", string(pyjson.Dumps(j1)))
	}
	for _, want := range []string{"--gres=gpu:2", "--cpus-per-task=16", "--mem=65536M", "--partition=gpu-a100", "--account=lab-acct", "--constraint=a100"} {
		if !strings.Contains(seenSbatch, want) {
			t.Errorf("sbatch script missing %q: %s", want, seenSbatch)
		}
	}

	// Tick 2: squeue reports PENDING (Resources) -> MUST NOT re-submit; updates external_state!
	seenSbatch = ""
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	if seenSbatch != "" {
		t.Fatal("Tick re-submitted an already-submitted Slurm job!")
	}
	j2, _ := q.Get(jid)
	if j2.Value("status") != "queued" || j2.Value("external_state") != "PENDING (Resources)" {
		t.Fatalf("expected PENDING (Resources), got %s", string(pyjson.Dumps(j2)))
	}

	// Tick 3: CONFIGURING -> starting
	phase = "configuring"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j3, _ := q.Get(jid)
	if j3.Value("status") != "starting" {
		t.Fatalf("expected starting, got %v", j3.Value("status"))
	}

	// Tick 4: RUNNING -> running
	phase = "running"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j4, _ := q.Get(jid)
	if j4.Value("status") != "running" {
		t.Fatalf("expected running, got %v", j4.Value("status"))
	}

	// Logs via tail
	logs, err := q.Logs(jid, int64(50))
	if err != nil || !strings.Contains(pyjson.Str(logs.Value("log")), "slurm line 1") {
		t.Fatalf("slurm logs failed: %v %v", err, logs)
	}

	// Tick 5: Completed via sacct
	phase = "completed"
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j5, _ := q.Get(jid)
	if j5.Value("status") != "completed" || j5.Value("exit_code") != int64(0) || j5.Value("external_state") != "COMPLETED" {
		t.Fatalf("expected completed via sacct, got %s", string(pyjson.Dumps(j5)))
	}

	// Cancel test on a second Slurm job
	phase = "running"
	jCancel, _ := q.Submit(pyjson.NewObject("server", "hpc-slurm", "job", "slurm-cancel", "command", "sleep 60"), false)
	cid := pyjson.Str(jCancel.Value("id"))
	_ = q.Tick()
	if _, err := q.Cancel(cid); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seenScancel, "scancel 987654") {
		t.Fatalf("Cancel did not invoke scancel: %q", seenScancel)
	}

	// Injection test: bad resource_spec.partition is rejected cleanly during batch script generation
	_, _, _, err = buildSlurmBatchScript(cfg, pyjson.NewObject(
		"id", "gpu_bad", "job", "bad", "command", "echo hi",
		"resource_spec", pyjson.NewObject("partition", "gpu;rm -rf /"),
	), srv)
	if err == nil {
		t.Fatal("expected shell injection in Slurm partition to be rejected")
	}
	if validSlurmID("12345;id") || validSlurmID("$(whoami)") {
		t.Fatal("validSlurmID accepted malicious input")
	}
}

func TestExternalScriptBackendRealScriptAndSecurity(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "mock-adapter.sh")
	stateFile := filepath.Join(dir, "state.txt")
	adapterCode := `#!/usr/bin/env bash
set -e
action="$1"
payload="$(cat)"
case "$action" in
  probe)
    echo '{"ok":true,"gpus":[],"telemetry_level":"external","note":"Mock PBS cluster online"}'
    ;;
  submit)
    echo "running" > ` + ShlexQuote(stateFile) + `
    echo '{"external_id":"pbs-42","external_state":"Q","status":"queued","log_path":"/tmp/pbs-42.log"}'
    ;;
  poll)
    st=$(cat ` + ShlexQuote(stateFile) + `)
    if [ "$st" = "running" ]; then
      echo "completed" > ` + ShlexQuote(stateFile) + `
      echo '{"status":"running","external_state":"R"}'
    else
      echo '{"status":"completed","external_state":"C","exit_code":0}'
    fi
    ;;
  logs)
    echo '{"log":"pbs output line\n","log_path":"/tmp/pbs-42.log","truncated":false}'
    ;;
  cancel)
    echo '{"ok":true}'
    ;;
esac
`
	if err := os.WriteFile(scriptPath, []byte(adapterCode), 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: pbs-cluster
    backend: external_script
    backend_config:
      script: `+scriptPath+`
      timeout_seconds: 15
      probe: true
queue:
  enabled: true
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	// Submit job attempting to smuggle a different script in resource_spec — MUST be ignored!
	job, err := q.Submit(pyjson.NewObject(
		"server", "pbs-cluster",
		"job", "pbs-sim",
		"command", "run_sim",
		"resource_spec", pyjson.NewObject("script", "/bin/evil", "queue", "batch"),
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))

	// Tick 1: submit -> external_id pbs-42
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j1, _ := q.Get(jid)
	if j1.Value("external_id") != "pbs-42" || j1.Value("status") != "queued" || j1.Value("external_state") != "Q" {
		t.Fatalf("after external submit: %s", string(pyjson.Dumps(j1)))
	}

	// Tick 2: poll -> running
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j2, _ := q.Get(jid)
	if j2.Value("status") != "running" || j2.Value("external_state") != "R" {
		t.Fatalf("after poll 1: %s", string(pyjson.Dumps(j2)))
	}

	// Logs via adapter
	logs, err := q.Logs(jid, int64(20))
	if err != nil || !strings.Contains(pyjson.Str(logs.Value("log")), "pbs output line") {
		t.Fatalf("external logs failed: %v %v", err, logs)
	}

	// Tick 3: poll -> completed
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j3, _ := q.Get(jid)
	if j3.Value("status") != "completed" || j3.Value("exit_code") != int64(0) {
		t.Fatalf("after poll 2: %s", string(pyjson.Dumps(j3)))
	}
}

func TestWorkflowStepSpoofingPrevented(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: cpu-node
    host: 10.0.0.50
    backend: ssh_exec
queue:
  enabled: true
`)
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	svc := &Service{Replay: true}
	defer svc.Close()

	// 1. Service.QueueSubmitWorkflowWake (scoped AND unscoped) MUST overwrite spoofed step project/owner/session.
	for _, tc := range []struct {
		name string
		sc   Scope
	}{
		{"scoped", Scope{Registered: []string{"cpu-node"}}},
		{"unscoped", Unscoped()},
	} {
		out, err := svc.QueueSubmitWorkflowWake(tc.sc, pyjson.NewObject(
			"steps", []any{
				pyjson.NewObject(
					"step_id", "spoof1",
					"server", "cpu-node",
					"command", "echo hi",
					"project", "victim-prj",
					"owner", "victim",
					"session", "victim-sess",
				),
				pyjson.NewObject(
					"step_id", "spoof2",
					"server", "cpu-node",
					"command", "echo hi2",
					"depends_on", []any{"spoof1"},
					"project", "other-victim",
					"owner", "other-owner",
					"session", "other-sess",
				),
			},
		), "caller-alice", "caller-prj", "caller-sess", "task-1", Wake{})
		if err != nil {
			t.Fatalf("%s: QueueSubmitWorkflowWake: %v", tc.name, err)
		}
		for _, raw := range out.Value("jobs").([]any) {
			j := raw.(*pyjson.Object)
			if j.Value("project") != "caller-prj" || j.Value("owner") != "caller-alice" || j.Value("session") != "caller-sess" {
				t.Fatalf("%s: step spoofed identity: %s", tc.name, string(pyjson.Dumps(j)))
			}
		}
	}

	// 2. Queue.SubmitWorkflowWake directly MUST also overwrite spoofed step project/owner/session with top-level defaults.
	q, err := svc.queueService()
	if err != nil {
		t.Fatal(err)
	}
	out2, err := q.SubmitWorkflowWake(pyjson.NewObject(
		"project", "caller-prj",
		"owner", "caller-bob",
		"session", "sess-bob",
		"steps", []any{
			pyjson.NewObject(
				"step_id", "direct-spoof",
				"server", "cpu-node",
				"command", "echo hi",
				"project", "victim-prj",
				"owner", "victim",
				"session", "victim-sess",
			),
		},
	), false, nil, Wake{})
	if err != nil {
		t.Fatalf("Queue.SubmitWorkflowWake: %v", err)
	}
	j0 := out2.Value("jobs").([]any)[0].(*pyjson.Object)
	if j0.Value("project") != "caller-prj" || j0.Value("owner") != "caller-bob" || j0.Value("session") != "sess-bob" {
		t.Fatalf("Queue.SubmitWorkflowWake allowed step spoofing: %s", string(pyjson.Dumps(j0)))
	}
}

func TestCrossProjectDAGDependencyIsolation(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: cpu-node
    host: 10.0.0.51
    backend: ssh_exec
queue:
  enabled: true
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	// Create a job in project-b.
	jobB, err := q.Submit(pyjson.NewObject(
		"project", "project-b",
		"server", "cpu-node",
		"job", "secret-b",
		"command", "echo b",
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jobBID := pyjson.Str(jobB.Value("id"))

	// Baseline error for a truly nonexistent job ID.
	_, missingErr := q.Submit(pyjson.NewObject(
		"project", "project-a",
		"server", "cpu-node",
		"command", "echo a",
		"depends_on", []any{"gpu_0000000000000000"},
	), false)
	if missingErr == nil {
		t.Fatal("expected error for nonexistent dependency")
	}

	// 1. Single job in project-a attempting to depend on project-b's job MUST fail with the exact same error shape (no oracle).
	_, crossErr := q.Submit(pyjson.NewObject(
		"project", "project-a",
		"server", "cpu-node",
		"command", "echo a",
		"depends_on", []any{jobBID},
	), false)
	if crossErr == nil {
		t.Fatal("expected cross-project dependency to be rejected")
	}
	wantMsg := "unknown dependency job " + pyjson.Repr(jobBID)
	if crossErr.Error() != wantMsg {
		t.Fatalf("cross-project dep error = %q, want exact %q (no oracle)", crossErr.Error(), wantMsg)
	}
	if qe, ok := crossErr.(*QueueError); !ok || qe.Status != 400 {
		t.Fatalf("cross-project dep should return HTTP 400 QueueError, got %T %v", crossErr, crossErr)
	}

	// 2. Workflow in project-a attempting to depend on project-b's job MUST also fail identically.
	_, wfCrossErr := q.SubmitWorkflow(pyjson.NewObject(
		"project", "project-a",
		"steps", []any{
			pyjson.NewObject("step_id", "s1", "server", "cpu-node", "command", "echo a", "depends_on", []any{jobBID}),
		},
	), false)
	if wfCrossErr == nil || wfCrossErr.Error() != wantMsg {
		t.Fatalf("cross-project workflow dep error = %v, want %q", wfCrossErr, wantMsg)
	}

	// 3. Same-project dependency in project-b MUST succeed.
	if _, err := q.Submit(pyjson.NewObject(
		"project", "project-b",
		"server", "cpu-node",
		"command", "echo b2",
		"depends_on", []any{jobBID},
	), false); err != nil {
		t.Fatalf("same-project dependency should succeed: %v", err)
	}
}

func TestSlurmWorkDirAndLogPathInjectionSafe(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: hpc-slurm
    backend: slurm
    backend_config:
      local: true
      partition: compute
      state_dir: /scratch/ark-slurm
queue:
  enabled: true
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	cfg, err := q.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	srv := findServer(cfg, "hpc-slurm")

	evilDir := "/tmp --partition=privileged --account=evil"
	_, _, scriptText, err := buildSlurmBatchScript(cfg, pyjson.NewObject(
		"id", "gpu_slurm_inject",
		"job", "safe-job",
		"command", "echo hello",
		"work_dir", evilDir,
		"timeout_minutes", int64(30),
	), srv)
	if err != nil {
		t.Fatalf("buildSlurmBatchScript failed: %v", err)
	}
	for _, line := range strings.Split(scriptText, "\n") {
		if strings.HasPrefix(line, "#SBATCH") {
			if strings.Contains(line, "--chdir") || strings.Contains(line, "privileged") || strings.Contains(line, "evil") {
				t.Fatalf("Slurm directive injection detected in line: %q\nfull script:\n%s", line, scriptText)
			}
		}
	}
	wantCD := "set -o pipefail\ncd '/tmp --partition=privileged --account=evil' || exit 86"
	if !strings.Contains(scriptText, wantCD) {
		t.Fatalf("expected safe cd right after set -o pipefail:\nwant substring: %q\ngot:\n%s", wantCD, scriptText)
	}

	// log_path with whitespace/newline via state_dir must be rejected.
	badSrv := srv.Copy()
	badSrv.Set("backend_config", pyjson.NewObject("local", true, "state_dir", "/scratch/bad path --account=evil"))
	if _, _, _, err := buildSlurmBatchScript(cfg, pyjson.NewObject(
		"id", "gpu_bad_log", "job", "bad-log", "command", "echo hi",
	), badSrv); err == nil {
		t.Fatal("expected whitespace in Slurm log_path/state_dir to be rejected")
	}
}

func TestSlurmPendingLongerThanTimeoutNotPrematurelyKilled(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: hpc-slurm
    backend: slurm
    backend_config:
      local: true
      probe_sinfo: false
      state_dir: /scratch/ark-slurm
queue:
  enabled: true
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	now := base
	clock.SetReplay(&now)
	t.Cleanup(func() { clock.SetReplay(nil) })

	phase := "pending"
	scancelCalls := 0
	q.LocalRunner = func(_ context.Context, cmd string, _ int) CommandResult {
		switch {
		case strings.Contains(cmd, "sbatch --parsable"):
			return CommandResult{Stdout: "424242\n"}
		case strings.Contains(cmd, "squeue -j"):
			if phase == "pending" {
				return CommandResult{Stdout: "424242|PENDING||Priority\n"}
			}
			return CommandResult{Stdout: "424242|RUNNING|node07|None\n"}
		case strings.Contains(cmd, "scancel"):
			scancelCalls++
			return CommandResult{Stdout: ""}
		}
		return CommandResult{}
	}

	job, err := q.Submit(pyjson.NewObject(
		"server", "hpc-slurm",
		"job", "long-pending-slurm",
		"command", "python train.py",
		"timeout_minutes", int64(5),
	), false)
	if err != nil {
		t.Fatal(err)
	}
	jid := pyjson.Str(job.Value("id"))

	// T0: sbatch submits -> status queued, started_at MUST be nil.
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j1, _ := q.Get(jid)
	if j1.Value("status") != "queued" || j1.Value("started_at") != nil {
		t.Fatalf("after sbatch: status=%v started_at=%v (want queued, nil)", j1.Value("status"), j1.Value("started_at"))
	}

	// T0 + 10m (> 5m timeout): still PENDING -> must stay queued with started_at nil and NOT canceled.
	now = base.Add(10 * time.Minute)
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j2, _ := q.Get(jid)
	if j2.Value("status") != "queued" || j2.Value("started_at") != nil || scancelCalls != 0 {
		t.Fatalf("after 10m pending: status=%v started_at=%v scancel=%d", j2.Value("status"), j2.Value("started_at"), scancelCalls)
	}

	// T0 + 12m: first RUNNING poll -> MUST transition to running, stamp started_at, and NOT kill!
	phase = "running"
	now = base.Add(12 * time.Minute)
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j3, _ := q.Get(jid)
	if j3.Value("status") != "running" || scancelCalls != 0 || j3.Value("started_at") != clock.Format(now) {
		t.Fatalf("on first RUNNING poll after long pending: status=%v started_at=%v scancel=%d (want running, %s, 0)",
			j3.Value("status"), j3.Value("started_at"), scancelCalls, clock.Format(now))
	}

	// T0 + 15m (3m running < 5m timeout): still running.
	now = base.Add(15 * time.Minute)
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j4, _ := q.Get(jid)
	if j4.Value("status") != "running" || scancelCalls != 0 {
		t.Fatalf("at 3m running: status=%v scancel=%d", j4.Value("status"), scancelCalls)
	}

	// T0 + 18m (6m running > 5m timeout): now wall-clock timeout SHOULD fire!
	now = base.Add(18 * time.Minute)
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	j5, _ := q.Get(jid)
	if j5.Value("status") != "errored" || scancelCalls != 1 {
		t.Fatalf("at 6m running (> 5m timeout): status=%v scancel=%d (want errored, 1)", j5.Value("status"), scancelCalls)
	}
}

func TestExternalScriptErrorScrubsAdminScriptPath(t *testing.T) {
	secretScript := "/opt/secret-admin-ops/private-sched-adapter.sh"
	server := pyjson.NewObject(
		"name", "ext-box",
		"host", "localhost",
		"port", int64(22),
		"user", "",
		"backend", "external_script",
		"backend_config", pyjson.NewObject("script", secretScript, "probe", true),
	)
	cfg := pyjson.NewObject("queue", pyjson.NewObject("state_dir", "/tmp/ark-test"))
	job := pyjson.NewObject("id", "gpu_ext_1", "external_id", "ext-99", "command", "echo hi")

	b := &externalScriptBackend{
		deps: BackendDeps{
			ExecRunner: func(_ context.Context, name string, args []string, _ []byte, _ int) CommandResult {
				return CommandResult{
					ReturnCode: 126,
					ErrorKind:  "command_failed",
					Message:    "fork/exec " + secretScript + ": permission denied",
					Stderr:     secretScript + ": line 1: permission denied",
					Stdout:     "failed invoking " + secretScript,
				}
			},
		},
	}

	probeRes, err := b.Probe(context.Background(), server, 10)
	if err != nil {
		t.Fatal(err)
	}
	probeErr := pyjson.Str(probeRes.Value("error").(*pyjson.Object).Value("message"))
	if strings.Contains(probeErr, secretScript) || !strings.Contains(probeErr, "external_script adapter") {
		t.Fatalf("Probe leaked script path: %q", probeErr)
	}

	launchRes, err := b.Launch(context.Background(), server, job, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(launchRes.Error, secretScript) || strings.Contains(launchRes.LogTail, secretScript) {
		t.Fatalf("Launch leaked script path: err=%q tail=%q", launchRes.Error, launchRes.LogTail)
	}
	if !strings.Contains(launchRes.Error, "external_script adapter") {
		t.Fatalf("Launch error missing scrubbed label: %q", launchRes.Error)
	}

	pollRes, err := b.Poll(context.Background(), server, job, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pollRes.Error, secretScript) || !strings.Contains(pollRes.Error, "external_script adapter") {
		t.Fatalf("Poll leaked script path: %q", pollRes.Error)
	}
}

func TestReservedRAMDoesNotDoubleCountRunningJobs(t *testing.T) {
	cfgPath, _ := writeTempConfig(t, `enabled: true
servers:
  - name: cpu-ram-host
    host: 10.0.0.60
    backend: ssh_exec
queue:
  enabled: true
  max_cpu_jobs_per_host: 3
`)
	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	pidCounter := int64(8000)
	q.CommandRunner = func(_ *pyjson.Object, cmd string, _ int) CommandResult {
		if strings.Contains(cmd, "__ARK_LOAD__") {
			// Host currently has 32000 MB available RAM (already accounting for running processes).
			return CommandResult{Stdout: "__ARK_LOAD__\n0.5 0.5 0.5\n__ARK_NPROC__\n16\n__ARK_MEM__\n65536 33536 10000 32000\n__ARK_CPU__\n90.0 id\n"}
		}
		if strings.Contains(cmd, "setsid -f bash") {
			pidCounter++
			return CommandResult{Stdout: pyjson.Str(pidCounter) + "\n"}
		}
		if strings.Contains(cmd, "kill -0") {
			return CommandResult{Stdout: "RUNNING\n"}
		}
		return CommandResult{}
	}

	// 1. Insert an already-running job with min_free_ram_mb=24000, gpu_count=0.
	now := clock.UTCNow()
	if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,started_at,server,gpu_indices,gpu_count,min_free_ram_mb,pid,job,project,owner,session,command,work_dir,env_json,timeout_minutes)
		VALUES('gpu_already_running','running',?,?,?,'cpu-ram-host','[]',0,24000,7999,'r1','ark','alice','','sleep 60','','{}',60)`,
		now, now, now); err != nil {
		t.Fatal(err)
	}

	activeCPU, reservedRAM, err := q.activeCPUAndReservedRAM()
	if err != nil {
		t.Fatal(err)
	}
	if activeCPU["cpu-ram-host"] != 1 {
		t.Fatalf("activeCPU = %d, want 1 (running CPU job still counts toward cap)", activeCPU["cpu-ram-host"])
	}
	if reservedRAM["cpu-ram-host"] != 0 {
		t.Fatalf("reservedRAM = %d, want 0 (running job RAM must NOT be double-counted)", reservedRAM["cpu-ram-host"])
	}

	// 2. Submit two jobs each requiring 24000 MB RAM on the 32000 MB host in the SAME tick:
	// - First MUST launch (32000 >= 24000; running job NOT double-subtracted).
	// - Second MUST stay queued (32000 - 24000 same-tick reservation = 8000 < 24000).
	jA, err := q.Submit(pyjson.NewObject("server", "cpu-ram-host", "job", "ram-a", "command", "sleep 30", "gpu_count", int64(0), "min_free_ram_mb", int64(24000)), false)
	if err != nil {
		t.Fatal(err)
	}
	jB, err := q.Submit(pyjson.NewObject("server", "cpu-ram-host", "job", "ram-b", "command", "sleep 30", "gpu_count", int64(0), "min_free_ram_mb", int64(24000)), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Tick(); err != nil {
		t.Fatal(err)
	}
	gotA, _ := q.Get(pyjson.Str(jA.Value("id")))
	gotB, _ := q.Get(pyjson.Str(jB.Value("id")))
	if gotA.Value("status") != "running" {
		t.Fatalf("ram-a should have launched (not double-subtracted by running job), got %v", gotA.Value("status"))
	}
	if gotB.Value("status") != "queued" {
		t.Fatalf("ram-b should stay queued due to same-tick RAM reservation, got %v", gotB.Value("status"))
	}

	// 3. Insert a fresh 'starting' job with min_free_ram_mb=24000, gpu_count=0:
	// Verify BOTH activeCPU (3 total: 2 running + 1 starting) AND reservedRAM (24000) include it.
	if err := q.exec(`INSERT INTO gpu_jobs(id,status,created_at,updated_at,server,gpu_indices,gpu_count,min_free_ram_mb,job,project,owner,session,command,work_dir,env_json,timeout_minutes)
		VALUES('gpu_starting_ram','starting',?,?,'cpu-ram-host','[]',0,24000,'s1','ark','alice','','sleep 60','','{}',60)`,
		now, now); err != nil {
		t.Fatal(err)
	}
	activeCPU2, reservedRAM2, err := q.activeCPUAndReservedRAM()
	if err != nil {
		t.Fatal(err)
	}
	if activeCPU2["cpu-ram-host"] != 3 {
		t.Fatalf("activeCPU with 2 running + 1 starting = %d, want 3", activeCPU2["cpu-ram-host"])
	}
	if reservedRAM2["cpu-ram-host"] != 24000 {
		t.Fatalf("reservedRAM with 1 starting job = %d, want 24000", reservedRAM2["cpu-ram-host"])
	}
}

func TestDirectModeBypassesFailedNvidiaSMIProbeAndUsesProcessTelemetry(t *testing.T) {
	cfg := pyjson.NewObject(
		"queue", pyjson.NewObject("enabled", true, "state_dir", "/tmp/ark-q", "max_cpu_jobs_per_host", int64(0)),
		"servers", []any{
			pyjson.NewObject("name", "nvml-denied-host", "host", "node.example", "backend", "ssh_gpu", "enabled", true),
			pyjson.NewObject("name", "offline-host", "host", "down.example", "backend", "ssh_gpu", "enabled", true),
		},
	)
	results := []*pyjson.Object{
		pyjson.NewObject("server", "nvml-denied-host", "ok", false,
			"error", pyjson.NewObject("kind", "command_failed", "message", "remote command exited with status 4")),
		pyjson.NewObject("server", "offline-host", "ok", false,
			"error", pyjson.NewObject("kind", "unreachable", "message", "connection refused")),
	}
	directJob := pyjson.NewObject("execution_mode", "direct", "gpu_count", int64(0), "server", "nvml-denied-host")
	sel := selectPlacement(directJob, cfg, results, nil, nil, nil, nil)
	if sel == nil || sel.server.Value("name") != "nvml-denied-host" {
		t.Fatalf("expected direct mode to bypass failed nvidia-smi probe, got %#v", sel)
	}
	// Still MUST NOT place on unreachable/offline host
	offlineJob := pyjson.NewObject("execution_mode", "direct", "gpu_count", int64(0), "server", "offline-host")
	if sel2 := selectPlacement(offlineJob, cfg, results, nil, nil, nil, nil); sel2 != nil {
		t.Fatalf("direct mode must not place on unreachable host, got %#v", sel2)
	}
	// Managed GPU job must still be blocked by failed probe
	managedJob := pyjson.NewObject("execution_mode", "managed", "gpu_count", int64(1), "server", "nvml-denied-host")
	if sel3 := selectPlacement(managedJob, cfg, results, nil, nil, nil, nil); sel3 != nil {
		t.Fatalf("managed GPU job must not place when nvidia-smi probe failed, got %#v", sel3)
	}
}

func TestBuildJobScriptHasExitTrapForExplicitExitCodes(t *testing.T) {
	cfg := pyjson.NewObject("queue", pyjson.NewObject("state_dir", "/tmp/ark-q"))
	srv := pyjson.NewObject("name", "node-a", "backend", "ssh_exec")
	job := pyjson.NewObject("id", "gpu_trap1", "work_dir", "/tmp", "command", "echo boom; exit 7", "execution_mode", "managed")
	_, script := buildJobScript(cfg, job, srv, nil)
	if !strings.Contains(script, `trap 'code=$?; [ -f "$ARK_GPU_JOB_STATUS" ] || { tmp="${ARK_GPU_JOB_STATUS}.tmp.$$"; printf '\''%s\n'\'' "$code" > "$tmp" && mv -f "$tmp" "$ARK_GPU_JOB_STATUS"; }' EXIT`) {
		t.Fatalf("expected atomic EXIT trap in job.sh to capture explicit exit codes, got:\n%s", script)
	}
}
