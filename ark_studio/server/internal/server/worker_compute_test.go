// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/remoteworker"
)

func TestWorkerComputeTunnelZeroConfigGPUQueueAndDisconnectResilience(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX detached compute worker end-to-end test")
	}
	root := t.TempDir()
	workRoot := filepath.Join(root, "work")
	stateDir := filepath.Join(root, "worker-state")
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		SessionsRoot: filepath.Join(root, "sessions"),
		NoDemo:       true,
	}, nil)
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	// Point GPU config to a non-existent file to verify zero-config worker_tunnel mode.
	app.GPU().ConfigPathOverride = filepath.Join(root, "private", "gpu_servers.yaml")
	app.GPU().Replay = true // drive ticks deterministically in tests

	ts := httptest.NewTLSServer(app)
	defer ts.Close()
	app.Bind("127.0.0.1", ts.Listener.Addr().(*net.TCPAddr).Port)

	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
		ServerURL:         ts.URL,
		Token:             app.AgentToken(),
		Mode:              remoteworker.ModeCompute,
		Scope:             remoteworker.ScopePersonal,
		WorkerID:          "gpu-node-1",
		Name:              "gpu-node-1",
		WorkRoots:         []string{workRoot},
		Labels:            []string{"rtx", "office"},
		StateDir:          stateDir,
		AllowExec:         true,
		TelemetryInterval: 500 * time.Millisecond,
		TLSConfig:         &tls.Config{InsecureSkipVerify: true},
		GPUProbeFn: func(_ context.Context) ([]remoteworker.GPUDeviceTelemetry, bool, error) {
			return []remoteworker.GPUDeviceTelemetry{
				{Index: 0, Name: "Test RTX GPU", MemoryTotalMB: 24576, MemoryUsedMB: 512, MemoryFreeMB: 24064, UtilizationPct: 1, TemperatureC: 38},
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

	// Wait for worker connect & initial telemetry.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if snap, ok := app.Workers.GetComputeWorker("gpu-node-1"); ok && snap.Info.Online && snap.Telemetry != nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	httpClient := ts.Client()
	doJSON := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, err := http.NewRequest(method, ts.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", ts.URL)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 1. Zero-config /api/gpu/status reports enabled via worker_tunnel.
	code, status := doJSON("GET", "/api/gpu/status", nil)
	if code != 200 || status["enabled"] != true || status["enabled_source"] != "worker_tunnel" {
		t.Fatalf("unexpected /api/gpu/status (%d): %+v", code, status)
	}

	// 2. /api/gpu/servers auto-discovers gpu-node-1 with backend=worker_tunnel.
	code, serversResp := doJSON("GET", "/api/gpu/servers", nil)
	if code != 200 {
		t.Fatalf("/api/gpu/servers failed (%d): %+v", code, serversResp)
	}
	svs, _ := serversResp["servers"].([]any)
	if len(svs) != 1 {
		t.Fatalf("expected 1 auto-discovered server, got %+v", serversResp)
	}
	srv0 := svs[0].(map[string]any)
	if srv0["name"] != "gpu-node-1" || srv0["backend"] != "worker_tunnel" || srv0["gpu"] != true {
		t.Fatalf("unexpected server entry: %+v", srv0)
	}

	// 3. /api/gpu/dashboard probes the compute tunnel node and returns rich GPU telemetry.
	code, dash := doJSON("GET", "/api/gpu/dashboard?fresh=1", nil)
	if code != 200 {
		t.Fatalf("/api/gpu/dashboard failed (%d): %+v", code, dash)
	}
	probeObj, _ := dash["probe"].(map[string]any)
	probeServers, _ := probeObj["servers"].([]any)
	if len(probeServers) != 1 {
		t.Fatalf("expected 1 probed server, got %+v", probeObj)
	}
	ps0 := probeServers[0].(map[string]any)
	if ps0["ok"] != true || ps0["via"] != "tunnel" || ps0["telemetry_level"] != "rich" {
		t.Fatalf("unexpected probe server payload: %+v", ps0)
	}
	gpus, _ := ps0["gpus"].([]any)
	if len(gpus) != 1 {
		t.Fatalf("expected 1 GPU in dashboard probe, got %+v", ps0)
	}

	// 4. Submit a real GPU job via POST /api/gpu/jobs, tick queue, stream logs, verify completion.
	code, sub := doJSON("POST", "/api/gpu/jobs", map[string]any{
		"job":       "tunnel-smoke",
		"server":    "gpu-node-1",
		"work_dir":  workRoot,
		"command":   `echo "HELLO_WORKER_TUNNEL_GPU=$CUDA_VISIBLE_DEVICES"`,
		"gpu_count": 1,
	})
	if code != 201 && code != 200 {
		t.Fatalf("POST /api/gpu/jobs failed (%d): %+v", code, sub)
	}
	jobObj := sub["job"].(map[string]any)
	jobID := jobObj["id"].(string)

	q := app.GPU().QueueIfStarted()
	if q == nil {
		t.Fatal("queue should be initialized after submit")
	}
	// Tick 1 launches the job; subsequent ticks poll until completion.
	var finalJob map[string]any
	doneDeadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(doneDeadline) {
		if err := q.Tick(); err != nil {
			t.Fatalf("q.Tick: %v", err)
		}
		_, jr := doJSON("GET", "/api/gpu/jobs/"+jobID, nil)
		j, _ := jr["job"].(map[string]any)
		if j != nil && (j["status"] == "completed" || j["status"] == "errored") {
			finalJob = j
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if finalJob == nil || finalJob["status"] != "completed" {
		t.Fatalf("expected completed job, got %+v", finalJob)
	}
	code, logResp := doJSON("GET", "/api/gpu/jobs/"+jobID+"/logs?tail=50", nil)
	if code != 200 {
		t.Fatalf("GET logs failed (%d): %+v", code, logResp)
	}
	logText, _ := logResp["log"].(string)
	if !strings.Contains(logText, "HELLO_WORKER_TUNNEL_GPU=0") {
		t.Fatalf("unexpected job logs: %+v", logResp)
	}

	// 5. Submit a long job, force WebSocket disconnect mid-run -> queue tick MUST keep job running (not errored!),
	// then after reconnect cancel it cleanly.
	code, sub2 := doJSON("POST", "/api/gpu/jobs", map[string]any{
		"job":       "tunnel-disconnect-cancel",
		"server":    "gpu-node-1",
		"work_dir":  workRoot,
		"command":   "echo RUNNING_LONG; sleep 30",
		"gpu_count": 1,
	})
	if code != 201 && code != 200 {
		t.Fatalf("POST slow job failed (%d): %+v", code, sub2)
	}
	jobID2 := sub2["job"].(map[string]any)["id"].(string)
	if err := q.Tick(); err != nil {
		t.Fatalf("q.Tick launch slow job: %v", err)
	}
	// Confirm running.
	_, jr2 := doJSON("GET", "/api/gpu/jobs/"+jobID2, nil)
	if jr2["job"].(map[string]any)["status"] != "running" {
		t.Fatalf("expected slow job running, got %+v", jr2)
	}

	// Force disconnect and tick queue while offline: status MUST remain running!
	app.Workers.ForceDisconnect("gpu-node-1")
	time.Sleep(100 * time.Millisecond)
	if err := q.Tick(); err != nil {
		t.Fatalf("q.Tick while offline: %v", err)
	}
	_, jrOffline := doJSON("GET", "/api/gpu/jobs/"+jobID2, nil)
	if jrOffline["job"].(map[string]any)["status"] != "running" {
		t.Fatalf("job should stay running during transient disconnect, got %+v", jrOffline)
	}

	// Wait for reconnect, then cancel via REST API.
	reconnDeadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(reconnDeadline) {
		if snap, ok := app.Workers.GetComputeWorker("gpu-node-1"); ok && snap.Info.Online {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	code, cancelResp := doJSON("POST", "/api/gpu/jobs/"+jobID2+"/cancel", nil)
	if code != 200 {
		t.Fatalf("POST cancel failed (%d): %+v", code, cancelResp)
	}
	if cancelResp["job"].(map[string]any)["status"] != "canceled" {
		t.Fatalf("expected canceled status, got %+v", cancelResp)
	}
}
