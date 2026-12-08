// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/wsock"
)

func TestComputeSupervisorLaunchPollLogsAndWorkRootJail(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX detached process-group test")
	}
	root := t.TempDir()
	allowedRoot := filepath.Join(root, "work")
	outsideRoot := filepath.Join(root, "outside")
	stateDir := filepath.Join(root, "state")
	if err := os.MkdirAll(allowedRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlink inside allowedRoot pointing outside must be rejected.
	escapeLink := filepath.Join(allowedRoot, "escape")
	if err := os.Symlink(outsideRoot, escapeLink); err != nil {
		t.Fatal(err)
	}

	sup, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:  "gpu-node-1",
		StateDir:  stateDir,
		WorkRoots: []string{allowedRoot},
		GPUAllow:  []int{0, 1},
		Labels:    []string{"rtx", "lab"},
		AllowExec: true,
		GPUProbeFn: func(_ context.Context) ([]GPUDeviceTelemetry, bool, error) {
			return []GPUDeviceTelemetry{
				{Index: 0, Name: "Test GPU 0", MemoryTotalMB: 24576, MemoryUsedMB: 1024, MemoryFreeMB: 23552, UtilizationPct: 3},
				{Index: 1, Name: "Test GPU 1", MemoryTotalMB: 24576, MemoryUsedMB: 2048, MemoryFreeMB: 22528, UtilizationPct: 5},
				{Index: 2, Name: "Test GPU 2", MemoryTotalMB: 24576, MemoryUsedMB: 0, MemoryFreeMB: 24576, UtilizationPct: 0},
			}, true, nil
		},
	})
	if err != nil {
		t.Fatalf("NewComputeSupervisor: %v", err)
	}

	// Telemetry must filter GPUs to GPUAllow {0, 1}.
	tel := sup.ProbeTelemetry(context.Background())
	if !tel.HasGPU || len(tel.GPUs) != 2 {
		t.Fatalf("expected 2 allowed GPUs, got hasGPU=%v gpus=%+v", tel.HasGPU, tel.GPUs)
	}

	// Security: outside directory & symlink escape must be rejected.
	for _, badDir := range []string{outsideRoot, escapeLink, filepath.Join(allowedRoot, "..", "outside")} {
		if _, err := sup.ValidateWorkDir(badDir); err == nil {
			t.Fatalf("ValidateWorkDir(%q) should have failed", badDir)
		}
	}

	// Security: disallowed GPU index must be rejected.
	if _, err := sup.Launch(JobLaunchPayload{
		JobID:      "job-bad-gpu",
		Command:    "echo nope",
		WorkDir:    allowedRoot,
		GPUIndices: []int{2},
	}); err == nil {
		t.Fatal("expected launch with disallowed GPU index 2 to fail")
	}

	// Launch valid detached job inside allowedRoot.
	launched, err := sup.Launch(JobLaunchPayload{
		JobID:      "job-ok-1",
		Command:    `echo "CUDA=$CUDA_VISIBLE_DEVICES"; pwd; echo "CUSTOM=$TEST_VAR"`,
		WorkDir:    allowedRoot,
		Env:        map[string]string{"TEST_VAR": "ark_tunnel_ok"},
		GPUIndices: []int{1},
	})
	if err != nil {
		t.Fatalf("Launch failed: %v", err)
	}
	if launched.PID <= 0 || launched.LogPath == "" {
		t.Fatalf("unexpected launch payload: %+v", launched)
	}

	deadline := time.Now().Add(8 * time.Second)
	var st ManagedJobState
	for time.Now().Before(deadline) {
		st = sup.Poll("job-ok-1")
		if st.Status == "completed" || st.Status == "errored" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.Status != "completed" || st.ExitCode == nil || *st.ExitCode != 0 {
		t.Fatalf("expected completed exit=0, got %+v", st)
	}
	logs := sup.Logs("job-ok-1", 50)
	if !strings.Contains(logs.Text, "CUDA=1") || !strings.Contains(logs.Text, "CUSTOM=ark_tunnel_ok") {
		t.Fatalf("unexpected job logs: %q", logs.Text)
	}
}

func TestComputeSupervisorCancelKillsProcessGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX process-group cancel test")
	}
	root := t.TempDir()
	sup, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:  "gpu-node-cancel",
		StateDir:  filepath.Join(root, "state"),
		WorkRoots: []string{root},
		AllowExec: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	childPIDFile := filepath.Join(root, "child.pid")
	_, err = sup.Launch(JobLaunchPayload{
		JobID:   "job-cancel-1",
		Command: "sleep 30 & echo $! > " + shellQuote(childPIDFile) + "; wait",
		WorkDir: root,
	})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}

	// Wait for child.pid to appear.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(childPIDFile); err == nil && strings.TrimSpace(string(b)) != "" {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	if err := sup.Cancel("job-cancel-1", 1); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	st := sup.Poll("job-cancel-1")
	if st.Status != "canceled" {
		t.Fatalf("expected canceled status, got %+v", st)
	}
}

func TestComputeSupervisorEnsureEnvIdempotent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell env test")
	}
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")

	// Disabled by default: must refuse provisioning.
	supOff, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:      "gpu-env-off",
		StateDir:      stateDir,
		WorkRoots:     []string{root},
		AllowExec:     true,
		AllowEnvSetup: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	resOff := supOff.EnsureEnv(context.Background(), EnvEnsurePayload{
		Name:      "py311",
		Kind:      "script",
		SpecHash:  "sha256-abc",
		SetupCmd:  "echo setup",
		VerifyCmd: "true",
		WorkDir:   root,
	})
	if resOff.Ready || !strings.Contains(resOff.Error, "--allow-env-setup") {
		t.Fatalf("expected disabled error, got %+v", resOff)
	}

	// Enabled: first call runs SetupCmd, second call with same SpecHash hits cache.
	supOn, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:      "gpu-env-on",
		StateDir:      stateDir,
		WorkRoots:     []string{root},
		AllowExec:     true,
		AllowEnvSetup: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "setup_count.txt")
	req := EnvEnsurePayload{
		Name:      "py311",
		Kind:      "script",
		SpecHash:  "sha256-v1",
		SetupCmd:  "echo x >> " + shellQuote(marker),
		VerifyCmd: "test -f " + shellQuote(marker),
		WorkDir:   root,
	}
	r1 := supOn.EnsureEnv(context.Background(), req)
	if !r1.Ready || r1.Cached {
		t.Fatalf("expected first EnsureEnv ready=true cached=false, got %+v", r1)
	}
	r2 := supOn.EnsureEnv(context.Background(), req)
	if !r2.Ready || !r2.Cached {
		t.Fatalf("expected second EnsureEnv ready=true cached=true, got %+v", r2)
	}
	raw, _ := os.ReadFile(marker)
	if got := len(strings.Fields(string(raw))); got != 1 {
		t.Fatalf("expected SetupCmd to run exactly once, ran %d times", got)
	}
}

func TestComputeWorkerDisconnectSurvivalAndReconcile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX detached job disconnect-survival test")
	}
	root := t.TempDir()
	mirrorRoot := filepath.Join(root, "mirrors")
	workRoot := filepath.Join(root, "work")
	stateDir := filepath.Join(root, "worker-state")
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	hub := NewHub(mirrorRoot)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := wsock.Accept(w, r)
		if err != nil {
			return
		}
		_ = hub.ServeConn(r.Context(), conn, "alice")
	}))
	defer srv.Close()

	client, err := NewClient(ClientConfig{
		ServerURL:         srv.URL,
		Mode:              ModeCompute,
		Scope:             ScopePersonal,
		WorkerID:          "gpu-node-chaos",
		Name:              "gpu-node-chaos",
		WorkRoots:         []string{workRoot},
		StateDir:          stateDir,
		AllowExec:         true,
		TelemetryInterval: 500 * time.Millisecond,
		GPUProbeFn: func(_ context.Context) ([]GPUDeviceTelemetry, bool, error) {
			return []GPUDeviceTelemetry{
				{Index: 0, Name: "RTX 4090", MemoryTotalMB: 24576, MemoryUsedMB: 512, MemoryFreeMB: 24064, UtilizationPct: 2},
			}, true, nil
		},
		Logf: func(f string, a ...any) { t.Logf("compute-worker: "+f, a...) },
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- client.Run(ctx) }()
	defer func() {
		cancel()
		<-runDone
	}()

	// Wait for worker online + initial telemetry push.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap, ok := hub.GetComputeWorker("gpu-node-chaos")
		if ok && snap.Info.Online && snap.Telemetry != nil && len(snap.Telemetry.GPUs) == 1 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	snap, ok := hub.GetComputeWorker("gpu-node-chaos")
	if !ok || !snap.Info.Online || snap.Telemetry == nil {
		t.Fatalf("compute worker did not connect with telemetry: ok=%v snap=%+v", ok, snap)
	}
	// Pure compute mode must create zero mirror directories on server.
	if snap.Info.MirrorDir != "" {
		t.Fatalf("expected empty MirrorDir in compute mode, got %q", snap.Info.MirrorDir)
	}

	// Launch a 1.5s detached compute job.
	launched, err := hub.LaunchManagedJob(context.Background(), "gpu-node-chaos", JobLaunchPayload{
		JobID:      "job-survive-1",
		Command:    `echo "PHASE_START"; sleep 1.5; echo "PHASE_DONE_AFTER_RECONNECT"`,
		WorkDir:    workRoot,
		GPUIndices: []int{0},
	})
	if err != nil {
		t.Fatalf("LaunchManagedJob: %v", err)
	}
	if launched.PID <= 0 {
		t.Fatalf("expected valid PID, got %+v", launched)
	}

	// Confirm job is running, then SEVER the WebSocket connection mid-flight!
	time.Sleep(200 * time.Millisecond)
	stBefore, err := hub.PollManagedJob(context.Background(), "gpu-node-chaos", "job-survive-1")
	if err != nil || stBefore.Status != "running" {
		t.Fatalf("expected job running before disconnect, got st=%+v err=%v", stBefore, err)
	}
	if !hub.ForceDisconnect("gpu-node-chaos") {
		t.Fatal("ForceDisconnect returned false")
	}

	// Wait briefly for detach, then wait for client automatic reconnect.
	time.Sleep(150 * time.Millisecond)
	reconnectDeadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(reconnectDeadline) {
		if s, ok := hub.GetComputeWorker("gpu-node-chaos"); ok && s.Info.Online {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if s, ok := hub.GetComputeWorker("gpu-node-chaos"); !ok || !s.Info.Online {
		t.Fatalf("worker failed to reconnect: ok=%v snap=%+v", ok, s)
	}

	// Poll until the detached job completes cleanly despite the mid-flight disconnect.
	doneDeadline := time.Now().Add(8 * time.Second)
	var finalSt ManagedJobState
	for time.Now().Before(doneDeadline) {
		st, err := hub.PollManagedJob(context.Background(), "gpu-node-chaos", "job-survive-1")
		if err == nil && (st.Status == "completed" || st.Status == "errored") {
			finalSt = st
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if finalSt.Status != "completed" || finalSt.ExitCode == nil || *finalSt.ExitCode != 0 {
		t.Fatalf("detached job did not survive disconnect cleanly: %+v", finalSt)
	}
	logs, err := hub.ManagedJobLogs(context.Background(), "gpu-node-chaos", "job-survive-1", 50)
	if err != nil {
		t.Fatalf("ManagedJobLogs: %v", err)
	}
	if !strings.Contains(logs.Text, "PHASE_START") || !strings.Contains(logs.Text, "PHASE_DONE_AFTER_RECONNECT") {
		t.Fatalf("missing expected log output after reconnect: %q", logs.Text)
	}
}
