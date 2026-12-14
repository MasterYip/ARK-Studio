// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package remoteworker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"arkstudio/go/internal/wsock"
)

func TestComputeSupervisorLaunchIdempotentSequentialAndConcurrent(t *testing.T) {
	root := t.TempDir()
	sup, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:  "gpu-idem",
		StateDir:  filepath.Join(root, "state"),
		WorkRoots: []string{root},
		AllowExec: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sup.CancelGrace = 300 * time.Millisecond

	// 1. Sequential duplicate Launch must adopt the live PID without truncating output.log.
	seqMarker := filepath.Join(root, "seq_starts.txt")
	first, err := sup.Launch(JobLaunchPayload{
		JobID:   "job-idem-seq",
		Command: fmt.Sprintf(`echo $$ >> %s; echo "SEQ_FIRST_MARKER"; sleep 10`, shellQuote(seqMarker)),
		WorkDir: root,
	})
	if err != nil {
		t.Fatalf("first Launch failed: %v", err)
	}
	t.Cleanup(func() { _ = sup.Cancel("job-idem-seq", 0) })

	waitUntil(t, 4*time.Second, "first sequential launch writes output.log", func() bool {
		b, err := os.ReadFile(first.LogPath)
		return err == nil && strings.Contains(string(b), "SEQ_FIRST_MARKER")
	})

	second, err := sup.Launch(JobLaunchPayload{
		JobID:   "job-idem-seq",
		Command: fmt.Sprintf(`echo $$ >> %s; echo "SEQ_SECOND_SHOULD_NOT_RUN"; sleep 10`, shellQuote(seqMarker)),
		WorkDir: root,
	})
	if err != nil {
		t.Fatalf("second Launch failed: %v", err)
	}
	if second.PID != first.PID || second.PGID != first.PGID || second.LogPath != first.LogPath || second.StartedAt != first.StartedAt {
		t.Fatalf("duplicate Launch did not return existing running job: first=%+v second=%+v", first, second)
	}
	logRaw, err := os.ReadFile(first.LogPath)
	if err != nil {
		t.Fatalf("read output.log: %v", err)
	}
	if !strings.Contains(string(logRaw), "SEQ_FIRST_MARKER") || strings.Contains(string(logRaw), "SEQ_SECOND_SHOULD_NOT_RUN") {
		t.Fatalf("output.log was truncated or overwritten on duplicate Launch: %q", string(logRaw))
	}
	startsRaw, _ := os.ReadFile(seqMarker)
	if lines := nonEmptyLines(string(startsRaw)); len(lines) != 1 {
		t.Fatalf("expected strictly 1 launch execution, got %d (%v)", len(lines), lines)
	}
	if err := sup.Cancel("job-idem-seq", 0); err != nil {
		t.Fatalf("Cancel seq job: %v", err)
	}

	// 2. 10 concurrent goroutines calling Launch for the same JobID.
	concMarker := filepath.Join(root, "conc_starts.txt")
	const workers = 10
	startCh := make(chan struct{})
	results := make([]JobLaunchedPayload, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh
			results[idx], errs[idx] = sup.Launch(JobLaunchPayload{
				JobID:   "job-idem-conc",
				Command: fmt.Sprintf(`echo $$ >> %s; echo "CONC_MARKER"; sleep 10`, shellQuote(concMarker)),
				WorkDir: root,
			})
		}(i)
	}
	close(startCh)
	wg.Wait()
	t.Cleanup(func() { _ = sup.Cancel("job-idem-conc", 0) })

	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d Launch failed: %v", i, err)
		}
	}
	base := results[0]
	if base.PID <= 0 || base.PGID <= 0 || base.StartedAt == "" {
		t.Fatalf("unexpected base Launch payload: %+v", base)
	}
	for i := 1; i < workers; i++ {
		if results[i].PID != base.PID || results[i].PGID != base.PGID || results[i].LogPath != base.LogPath || results[i].StartedAt != base.StartedAt {
			t.Fatalf("goroutine %d got mismatched launch: want %+v got %+v", i, base, results[i])
		}
	}
	waitUntil(t, 4*time.Second, "concurrent launch writes output.log and marker", func() bool {
		b, err := os.ReadFile(base.LogPath)
		m, merr := os.ReadFile(concMarker)
		return err == nil && merr == nil && strings.Contains(string(b), "CONC_MARKER") && len(nonEmptyLines(string(m))) >= 1
	})
	time.Sleep(150 * time.Millisecond)
	concStarts, _ := os.ReadFile(concMarker)
	if lines := nonEmptyLines(string(concStarts)); len(lines) != 1 {
		t.Fatalf("expected strictly 1 process launched across %d concurrent calls, got %d (%v)", workers, len(lines), lines)
	}
	concLog, _ := os.ReadFile(base.LogPath)
	if count := strings.Count(string(concLog), "CONC_MARKER"); count != 1 {
		t.Fatalf("expected CONC_MARKER once in output.log (not truncated/duplicated), got %d: %q", count, string(concLog))
	}
}

func TestComputeSupervisorCancelKillsTermIgnoringOrphanPGID(t *testing.T) {
	root := t.TempDir()
	sup, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:  "gpu-orphan",
		StateDir:  filepath.Join(root, "state"),
		WorkRoots: []string{root},
		AllowExec: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sup.CancelGrace = 300 * time.Millisecond

	childPIDFile := filepath.Join(root, "grandchild.pid")
	// wrapper.sh + run.sh die immediately on SIGTERM, while grandchild ignores SIGTERM!
	launched, err := sup.Launch(JobLaunchPayload{
		JobID:   "job-orphan-pgid",
		Command: fmt.Sprintf(`(trap '' TERM; exec sleep 60) & echo $! > %s; wait`, shellQuote(childPIDFile)),
		WorkDir: root,
	})
	if err != nil {
		t.Fatalf("Launch failed: %v", err)
	}
	t.Cleanup(func() { _ = killProcessGroup(launched.PGID) })

	var childPID int
	waitUntil(t, 4*time.Second, "grandchild pid written and alive", func() bool {
		b, err := os.ReadFile(childPIDFile)
		if err != nil {
			return false
		}
		p, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || p <= 0 {
			return false
		}
		childPID = p
		return processAlive(childPID)
	})

	if err := sup.Cancel("job-orphan-pgid", 0); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}

	// Entire process group AND grandchild must be completely gone (ESRCH).
	if err := syscall.Kill(-launched.PGID, 0); err != syscall.ESRCH {
		t.Fatalf("expected ESRCH for -pgid %d after Cancel, got err=%v", launched.PGID, err)
	}
	if err := syscall.Kill(childPID, 0); err != syscall.ESRCH {
		t.Fatalf("expected ESRCH for grandchild pid %d after Cancel, got err=%v", childPID, err)
	}

	// Wait briefly to confirm waiter goroutine does not clobber "canceled" back to "errored".
	time.Sleep(150 * time.Millisecond)
	st := sup.Poll("job-orphan-pgid")
	if st.Status != "canceled" {
		t.Fatalf("expected status=canceled (never clobbered to errored), got %+v", st)
	}

	// Recycled-PGID safety: canceling a terminal job pointing at an unrelated live process must NOT signal it.
	unrelated := exec.Command("sleep", "30")
	detachProcessGroup(unrelated)
	if err := unrelated.Start(); err != nil {
		t.Fatalf("start unrelated process: %v", err)
	}
	defer func() {
		_ = unrelated.Process.Kill()
		_ = unrelated.Wait()
	}()
	unrelatedPGID := unrelated.Process.Pid
	_ = sup.writeStatus(ManagedJobState{
		JobID:  "job-terminal-recycled",
		Status: "completed",
		PID:    unrelatedPGID,
		PGID:   unrelatedPGID,
	})
	if err := sup.Cancel("job-terminal-recycled", 0); err != nil {
		t.Fatalf("Cancel on terminal job failed: %v", err)
	}
	if !processAlive(unrelatedPGID) {
		t.Fatalf("Cancel signaled unrelated recycled PGID %d", unrelatedPGID)
	}
}

func TestComputeSupervisorPostExitSweepsOrphanChild(t *testing.T) {
	root := t.TempDir()
	sup, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:  "gpu-sweep",
		StateDir:  filepath.Join(root, "state"),
		WorkRoots: []string{root},
		AllowExec: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sup.PostExitGrace = 250 * time.Millisecond

	bgPIDFile := filepath.Join(root, "bg.pid")
	launched, err := sup.Launch(JobLaunchPayload{
		JobID:   "job-post-exit-sweep",
		Command: fmt.Sprintf(`(trap '' TERM; exec sleep 60) & echo $! > %s; echo "MAIN_DONE"`, shellQuote(bgPIDFile)),
		WorkDir: root,
	})
	if err != nil {
		t.Fatalf("Launch failed: %v", err)
	}
	t.Cleanup(func() { _ = killProcessGroup(launched.PGID) })

	waitUntil(t, 6*time.Second, "job completes and post-exit sweep finishes", func() bool {
		st := sup.Poll("job-post-exit-sweep")
		return st.Status == "completed" && !processGroupAlive(launched.PGID)
	})
	b, err := os.ReadFile(bgPIDFile)
	if err != nil {
		t.Fatalf("read bg.pid: %v", err)
	}
	bgPID, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || bgPID <= 0 {
		t.Fatalf("invalid bg.pid %q", string(b))
	}
	if err := syscall.Kill(-launched.PGID, 0); err != syscall.ESRCH {
		t.Fatalf("expected ESRCH for -pgid %d after post-exit sweep, got %v", launched.PGID, err)
	}
	if err := syscall.Kill(bgPID, 0); err != syscall.ESRCH {
		t.Fatalf("expected ESRCH for lingering bg child %d after post-exit sweep, got %v", bgPID, err)
	}
}

func TestComputeSupervisorGPUIsolation(t *testing.T) {
	root := t.TempDir()
	sup, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:  "gpu-iso",
		StateDir:  filepath.Join(root, "state"),
		WorkRoots: []string{root},
		GPUAllow:  []int{0, 1},
		AllowExec: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		jobID   string
		mode    string
		gpus    []int
		env     map[string]string
		wantOut string
	}{
		{
			jobID:   "job-iso-override",
			mode:    "managed",
			gpus:    []int{1},
			env:     map[string]string{"CUDA_VISIBLE_DEVICES": "0,1,2,3"},
			wantOut: "CUDA=[1]",
		},
		{
			jobID:   "job-iso-empty",
			mode:    "managed",
			gpus:    nil,
			env:     map[string]string{"CUDA_VISIBLE_DEVICES": "0"},
			wantOut: "CUDA=[]",
		},
		{
			jobID:   "job-iso-direct",
			mode:    "direct",
			gpus:    nil,
			env:     map[string]string{"CUDA_VISIBLE_DEVICES": "0"},
			wantOut: "CUDA=[0]",
		},
	}

	for _, tc := range cases {
		_, err := sup.Launch(JobLaunchPayload{
			JobID:      tc.jobID,
			Command:    `echo "CUDA=[$CUDA_VISIBLE_DEVICES]"`,
			WorkDir:    root,
			Mode:       tc.mode,
			GPUIndices: tc.gpus,
			Env:        tc.env,
		})
		if err != nil {
			t.Fatalf("%s Launch failed: %v", tc.jobID, err)
		}
		waitUntil(t, 5*time.Second, tc.jobID+" completes", func() bool {
			return sup.Poll(tc.jobID).Status == "completed"
		})
		logs := sup.Logs(tc.jobID, 20)
		if !strings.Contains(logs.Text, tc.wantOut) {
			t.Fatalf("%s expected %q in logs, got %q", tc.jobID, tc.wantOut, logs.Text)
		}
	}
}

func TestComputeWorkerDisconnectReconnectDuplicateLaunch(t *testing.T) {
	root := t.TempDir()
	workRoot := filepath.Join(root, "work")
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	hub := NewHub(filepath.Join(root, "mirrors"))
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
		WorkerID:          "gpu-reconn-dup",
		Name:              "gpu-reconn-dup",
		WorkRoots:         []string{workRoot},
		StateDir:          filepath.Join(root, "state"),
		AllowExec:         true,
		TelemetryInterval: 300 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	client.Supervisor().CancelGrace = 300 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- client.Run(ctx) }()
	defer func() {
		cancel()
		<-runDone
	}()

	waitUntil(t, 5*time.Second, "worker connects", func() bool {
		s, ok := hub.GetComputeWorker("gpu-reconn-dup")
		return ok && s.Info.Online
	})

	markerFile := filepath.Join(workRoot, "launches.txt")
	first, err := hub.LaunchManagedJob(context.Background(), "gpu-reconn-dup", JobLaunchPayload{
		JobID:   "job-reconn-idem",
		Command: fmt.Sprintf(`echo $$ >> %s; echo "RUN_ONE"; sleep 15`, shellQuote(markerFile)),
		WorkDir: workRoot,
	})
	if err != nil {
		t.Fatalf("first LaunchManagedJob: %v", err)
	}
	t.Cleanup(func() { _ = killProcessGroup(first.PGID) })

	waitUntil(t, 4*time.Second, "first job running and wrote marker", func() bool {
		m, err := os.ReadFile(markerFile)
		l, lerr := os.ReadFile(first.LogPath)
		return err == nil && lerr == nil && len(nonEmptyLines(string(m))) == 1 && strings.Contains(string(l), "RUN_ONE")
	})

	// Sever the WebSocket while job is running and wait for reconnect.
	if !hub.ForceDisconnect("gpu-reconn-dup") {
		t.Fatal("ForceDisconnect returned false")
	}
	time.Sleep(150 * time.Millisecond)
	waitUntil(t, 6*time.Second, "worker reconnects", func() bool {
		s, ok := hub.GetComputeWorker("gpu-reconn-dup")
		return ok && s.Info.Online
	})

	// Send duplicate MsgJobLaunch with same JobID after reconnect.
	second, err := hub.LaunchManagedJob(context.Background(), "gpu-reconn-dup", JobLaunchPayload{
		JobID:   "job-reconn-idem",
		Command: fmt.Sprintf(`echo $$ >> %s; echo "RUN_TWO_FORBIDDEN"; sleep 15`, shellQuote(markerFile)),
		WorkDir: workRoot,
	})
	if err != nil {
		t.Fatalf("duplicate LaunchManagedJob: %v", err)
	}
	if second.PID != first.PID || second.PGID != first.PGID || second.LogPath != first.LogPath {
		t.Fatalf("expected idempotent adoption of PID/PGID after reconnect: first=%+v second=%+v", first, second)
	}
	time.Sleep(150 * time.Millisecond)
	m, _ := os.ReadFile(markerFile)
	if lines := nonEmptyLines(string(m)); len(lines) != 1 {
		t.Fatalf("expected strictly 1 process launched, got %d (%v)", len(lines), lines)
	}
	l, _ := os.ReadFile(first.LogPath)
	if !strings.Contains(string(l), "RUN_ONE") || strings.Contains(string(l), "RUN_TWO_FORBIDDEN") {
		t.Fatalf("unexpected log contents after duplicate launch: %q", string(l))
	}

	if _, err := hub.CancelManagedJob(context.Background(), "gpu-reconn-dup", "job-reconn-idem", 0); err != nil {
		t.Fatalf("CancelManagedJob: %v", err)
	}
	if err := syscall.Kill(-first.PGID, 0); err != syscall.ESRCH {
		t.Fatalf("expected ESRCH for -pgid %d after cancel, got %v", first.PGID, err)
	}
}

func TestHubWatchdogDetachesBlackholedWorkerAndKeepsHealthyAlive(t *testing.T) {
	root := t.TempDir()
	hub := NewHub(filepath.Join(root, "mirrors"))
	hub.ReadTimeout = 250 * time.Millisecond
	hub.PingInterval = 70 * time.Millisecond

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := wsock.Accept(w, r)
		if err != nil {
			return
		}
		_ = hub.ServeConn(r.Context(), conn, "alice")
	}))
	defer srv.Close()

	// 1. Blackholed worker: completes hello/welcome, then never responds to pings or sends frames.
	wsURL, err := WorkerWSURL(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	rawConn, err := wsock.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatalf("dial blackhole worker: %v", err)
	}
	defer rawConn.Close(wsock.CloseNormal, "") //nolint:errcheck

	helloBytes, err := encodeEnvelope(MsgHello, "h1", HelloPayload{
		WorkerID:  "wk-blackhole",
		Name:      "blackhole",
		Mode:      ModeCompute,
		Scope:     ScopePersonal,
		AllowExec: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rawConn.WriteMessage(wsock.OpText, helloBytes); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rawConn.ReadMessage(); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	snap, ok := hub.GetComputeWorker("wk-blackhole")
	if !ok || !snap.Info.Online {
		t.Fatalf("expected wk-blackhole online initially, got ok=%v snap=%+v", ok, snap)
	}

	// Do NOT read from rawConn (so no pongs are ever sent). Watchdog must detach promptly.
	t0 := time.Now()
	waitUntil(t, 2*time.Second, "blackholed worker detached by read watchdog", func() bool {
		s, ok := hub.GetComputeWorker("wk-blackhole")
		return ok && !s.Info.Online
	})
	if elapsed := time.Since(t0); elapsed > 1500*time.Millisecond {
		t.Fatalf("blackholed worker took too long to detach: %s", elapsed)
	}

	// 2. Healthy worker answering pings stays online well past ReadTimeout.
	workRoot := filepath.Join(root, "work")
	_ = os.MkdirAll(workRoot, 0o755)
	client, err := NewClient(ClientConfig{
		ServerURL:         srv.URL,
		Mode:              ModeCompute,
		Scope:             ScopePersonal,
		WorkerID:          "wk-healthy",
		Name:              "healthy",
		WorkRoots:         []string{workRoot},
		StateDir:          filepath.Join(root, "state-healthy"),
		AllowExec:         true,
		TelemetryInterval: 10 * time.Second, // rely on ping/pong, not telemetry frames!
		ReadTimeout:       5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.RunOnce(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	waitUntil(t, 3*time.Second, "healthy worker connects", func() bool {
		s, ok := hub.GetComputeWorker("wk-healthy")
		return ok && s.Info.Online
	})
	time.Sleep(600 * time.Millisecond) // > 2x ReadTimeout
	if s, ok := hub.GetComputeWorker("wk-healthy"); !ok || !s.Info.Online {
		t.Fatalf("healthy worker unexpectedly detached: ok=%v snap=%+v", ok, s)
	}
}

func TestHubListComputeWorkersDeterministicOrder(t *testing.T) {
	root := t.TempDir()
	hub := NewHub(filepath.Join(root, "mirrors"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := wsock.Accept(w, r)
		if err != nil {
			return
		}
		_ = hub.ServeConn(r.Context(), conn, "alice")
	}))
	defer srv.Close()

	startWorker := func(id string) context.CancelFunc {
		wdir := filepath.Join(root, "work-"+id)
		_ = os.MkdirAll(wdir, 0o755)
		cl, err := NewClient(ClientConfig{
			ServerURL:         srv.URL,
			Mode:              ModeCompute,
			Scope:             ScopePersonal,
			WorkerID:          id,
			Name:              "shared-gpu-name",
			WorkRoots:         []string{wdir},
			StateDir:          filepath.Join(root, "state-"+id),
			AllowExec:         true,
			TelemetryInterval: 5 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- cl.RunOnce(ctx) }()
		t.Cleanup(func() {
			cancel()
			<-done
		})
		return cancel
	}

	cancelA := startWorker("wk-a")
	_ = startWorker("wk-b")

	waitUntil(t, 4*time.Second, "both workers online", func() bool {
		list := hub.ListComputeWorkers()
		return len(list) == 2 && list[0].Info.Online && list[1].Info.Online
	})
	before := hub.ListComputeWorkers()
	if before[0].Info.ID != "wk-a" || before[1].Info.ID != "wk-b" {
		t.Fatalf("unexpected initial order: [%s, %s]", before[0].Info.ID, before[1].Info.ID)
	}

	// Take wk-a offline: order MUST remain [wk-a, wk-b] so wk-b cannot steal wk-a's canonical name.
	cancelA()
	waitUntil(t, 4*time.Second, "wk-a goes offline", func() bool {
		s, ok := hub.GetComputeWorker("wk-a")
		return ok && !s.Info.Online
	})
	after := hub.ListComputeWorkers()
	if len(after) != 2 || after[0].Info.ID != "wk-a" || after[1].Info.ID != "wk-b" {
		t.Fatalf("ListComputeWorkers order flipped when wk-a went offline: %+v", []string{after[0].Info.ID, after[1].Info.ID})
	}
	if after[0].Info.Online || !after[1].Info.Online {
		t.Fatalf("expected wk-a offline and wk-b online, got %v / %v", after[0].Info.Online, after[1].Info.Online)
	}
}

func TestComputeSupervisorReconcileJobsBoundedTelemetry(t *testing.T) {
	root := t.TempDir()
	sup, err := NewComputeSupervisor(ComputeSupervisorConfig{
		WorkerID:  "gpu-telemetry-cap",
		StateDir:  filepath.Join(root, "state"),
		WorkRoots: []string{root},
		AllowExec: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sup.CancelGrace = 300 * time.Millisecond

	// Launch 1 active running job.
	active, err := sup.Launch(JobLaunchPayload{
		JobID:   "job-active-0",
		Command: `echo "ACTIVE_OK"; sleep 10`,
		WorkDir: root,
	})
	if err != nil {
		t.Fatalf("launch active job: %v", err)
	}
	t.Cleanup(func() { _ = sup.Cancel("job-active-0", 0) })
	_ = active

	// Create 55 historical terminal job directories with large 64 KiB single-line output logs
	// and distinct status.json mtimes.
	baseTime := time.Now().Add(-2 * time.Hour)
	bigLine := strings.Repeat("X", 64<<10)
	rcZero := 0
	const totalFinished = 55
	for i := 0; i < totalFinished; i++ {
		id := fmt.Sprintf("job-hist-%03d", i)
		dir := sup.jobDir(id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		logPath := filepath.Join(dir, "output.log")
		if err := os.WriteFile(logPath, []byte(bigLine), 0o644); err != nil {
			t.Fatal(err)
		}
		st := ManagedJobState{
			JobID:    id,
			Status:   "completed",
			ExitCode: &rcZero,
			LogPath:  logPath,
			LogTail:  bigLine,
			EndedAt:  baseTime.Add(time.Duration(i) * time.Minute).UTC().Format(time.RFC3339),
		}
		if err := sup.writeStatus(st); err != nil {
			t.Fatal(err)
		}
		ts := baseTime.Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(sup.statusFile(id), ts, ts)
		_ = os.Chtimes(dir, ts, ts)
	}

	jobs := sup.ReconcileJobs()
	wantLen := 1 + maxReconciledTerminalJobs
	if len(jobs) != wantLen {
		t.Fatalf("expected %d reconciled jobs (1 active + %d terminal), got %d", wantLen, maxReconciledTerminalJobs, len(jobs))
	}
	if jobs[0].JobID != "job-active-0" || jobs[0].Status != "running" {
		t.Fatalf("expected active job first, got %+v", jobs[0])
	}
	// Terminal jobs must be the 32 newest (job-hist-054 down to job-hist-023) in mtime desc order.
	for idx := 0; idx < maxReconciledTerminalJobs; idx++ {
		wantID := fmt.Sprintf("job-hist-%03d", totalFinished-1-idx)
		got := jobs[1+idx]
		if got.JobID != wantID {
			t.Fatalf("terminal[%d]: expected %s, got %s", idx, wantID, got.JobID)
		}
		if len(got.LogTail) > maxTelemetryLogTailBytes {
			t.Fatalf("terminal[%d] (%s) LogTail exceeded cap: %d > %d", idx, got.JobID, len(got.LogTail), maxTelemetryLogTailBytes)
		}
	}

	report := sup.ProbeTelemetry(context.Background())
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal telemetry report: %v", err)
	}
	if len(encoded) > 256<<10 {
		t.Fatalf("telemetry report unexpectedly large: %d bytes", len(encoded))
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}
