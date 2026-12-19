// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
)

func TestGPUHTTPIdempotencyDedupeAndRetryEndpoints(t *testing.T) {
	t.Parallel()
	app, projectPath := localGPUApp(t)
	app.GPU().Replay = true
	stateDir := filepath.Join(t.TempDir(), "http-gpu-state")
	cfgYAML := `enabled: true
default_scope: project
servers:
  - name: a
    host: a.example.internal
    tags: [a100]
queue:
  enabled: true
  state_dir: ` + stateDir + `
`
	if err := os.WriteFile(app.GPU().ConfigPath(), []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	registerGPU(t, projectPath, "a")

	// 1. Idempotency-Key HTTP header replay returns HTTP 200 with idempotent_replay=true & identical job ID.
	r1 := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"job":     "http-idem",
		"server":  "a",
		"command": "echo hello",
	}, map[string]string{"Idempotency-Key": "hdr-key-1"})
	if r1.code != 200 {
		t.Fatalf("first submit failed: %d %s", r1.code, r1.raw)
	}
	job1 := r1.body["job"].(map[string]any)
	jobID1 := job1["id"].(string)
	if r1.body["idempotent_replay"] != nil {
		t.Fatalf("first submit should not set idempotent_replay: %s", r1.raw)
	}

	r2 := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"job":     "http-idem",
		"server":  "a",
		"command": "echo hello",
	}, map[string]string{"Idempotency-Key": "hdr-key-1"})
	if r2.code != 200 || r2.body["idempotent_replay"] != true {
		t.Fatalf("replay failed: %d %s", r2.code, r2.raw)
	}
	if r2.body["job"].(map[string]any)["id"] != jobID1 {
		t.Fatalf("replay returned different job ID: %s vs %s", r2.raw, jobID1)
	}

	// Conflicting payload with same Idempotency-Key -> HTTP 409 GPU_IDEMPOTENCY_CONFLICT.
	rConflict := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"job":     "http-idem",
		"server":  "a",
		"command": "echo DIFFERENT",
	}, map[string]string{"Idempotency-Key": "hdr-key-1"})
	if rConflict.code != 409 || rConflict.errCode() != gpu.CodeIdempotencyConflict {
		t.Fatalf("expected 409 %s, got %d %s", gpu.CodeIdempotencyConflict, rConflict.code, rConflict.raw)
	}

	// 2. Workflow Idempotency-Key header replay & conflict.
	wfReq := map[string]any{
		"steps": []any{
			map[string]any{"step_id": "s1", "server": "a", "command": "echo s1"},
			map[string]any{"step_id": "s2", "server": "a", "command": "echo s2", "depends_on": []any{"s1"}},
		},
	}
	wf1 := gpuCall(t, app, "POST", "/api/gpu/workflows", wfReq, map[string]string{"Idempotency-Key": "wf-hdr-1"})
	if wf1.code != 200 {
		t.Fatalf("wf1 failed: %d %s", wf1.code, wf1.raw)
	}
	wf2 := gpuCall(t, app, "POST", "/api/gpu/workflows", wfReq, map[string]string{"Idempotency-Key": "wf-hdr-1"})
	if wf2.code != 200 || wf2.body["idempotent_replay"] != true || wf2.body["group_id"] != wf1.body["group_id"] {
		t.Fatalf("wf replay failed: %d %s", wf2.code, wf2.raw)
	}

	// 3. Concurrent HTTP dedupe_active_name -> strictly 1 succeeds, rest get 409 GPU_ACTIVE_JOB_NAME_CONFLICT.
	const nConc = 8
	var wg sync.WaitGroup
	var okCnt, conflictCnt atomic.Int32
	startCh := make(chan struct{})
	for i := 0; i < nConc; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			resp := gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
				"job":                "active-unique",
				"server":             "a",
				"command":            "echo unique",
				"dedupe_active_name": true,
			}, nil)
			if resp.code == 200 {
				okCnt.Add(1)
			} else if resp.code == 409 && resp.errCode() == gpu.CodeActiveJobNameConflict {
				conflictCnt.Add(1)
			} else {
				t.Errorf("unexpected response in dedupe race: %d %s", resp.code, resp.raw)
			}
		}()
	}
	close(startCh)
	wg.Wait()
	if okCnt.Load() != 1 || conflictCnt.Load() != nConc-1 {
		t.Fatalf("concurrent HTTP dedupe_active_name: ok=%d conflict=%d", okCnt.Load(), conflictCnt.Load())
	}

	// 4. Retry endpoints: POST /api/gpu/jobs/<id>/retry and POST /api/agent/v1/gpu/jobs/<id>/retry.
	// Refuses retrying a queued job (409).
	badRetry := gpuCall(t, app, "POST", "/api/gpu/jobs/"+jobID1+"/retry", map[string]any{}, nil)
	if badRetry.code != 409 {
		t.Fatalf("expected 409 retrying queued job, got %d %s", badRetry.code, badRetry.raw)
	}

	// Cancel queued job1 -> now retryable via /api/gpu/jobs/<id>/retry (unreachable host NOT needed because never dispatched).
	q := app.GPU().QueueIfStarted()
	if q == nil {
		t.Fatal("queue not initialized")
	}
	q.CommandRunner = func(_ *pyjson.Object, _ string, _ int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "__ARK_POLL__:LOST\n"}
	}
	if c := gpuCall(t, app, "POST", "/api/gpu/jobs/"+jobID1+"/cancel", map[string]any{}, nil); c.code != 200 {
		t.Fatalf("cancel failed: %d %s", c.code, c.raw)
	}
	rt1 := gpuCall(t, app, "POST", "/api/gpu/jobs/"+jobID1+"/retry", map[string]any{}, nil)
	if rt1.code != 200 {
		t.Fatalf("POST /api/gpu/jobs/<id>/retry failed: %d %s", rt1.code, rt1.raw)
	}
	rtJob := rt1.body["job"].(map[string]any)
	if rtJob["retry_of"] != jobID1 || rtJob["status"] != "queued" {
		t.Fatalf("unexpected retry response: %s", rt1.raw)
	}
	// Cancel rtJob and retry via agent endpoint when host is unreachable -> 409 GPU_OLD_INSTANCE_ALIVE!
	rtID := rtJob["id"].(string)
	if c := gpuCall(t, app, "POST", "/api/gpu/jobs/"+rtID+"/cancel", map[string]any{}, nil); c.code != 200 {
		t.Fatalf("cancel rtJob failed: %d %s", c.code, c.raw)
	}
	q.CommandRunner = func(_ *pyjson.Object, _ string, _ int) gpu.CommandResult {
		return gpu.CommandResult{ReturnCode: 255, ErrorKind: "unreachable", Message: "ssh down"}
	}
	agentHeaders := map[string]string{"Authorization": "Bearer " + app.AgentToken()}
	rtUnreach := gpuCall(t, app, "POST", "/api/agent/v1/gpu/jobs/"+rtID+"/retry", map[string]any{}, agentHeaders)
	if rtUnreach.code != 409 || rtUnreach.errCode() != gpu.CodeOldInstanceAlive {
		t.Fatalf("expected 409 %s on unreachable retry, got %d %s", gpu.CodeOldInstanceAlive, rtUnreach.code, rtUnreach.raw)
	}
	// Restore reachable LOST poll -> agent retry succeeds!
	q.CommandRunner = func(_ *pyjson.Object, _ string, _ int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "__ARK_POLL__:LOST\n"}
	}
	rtAgent := gpuCall(t, app, "POST", "/api/agent/v1/gpu/jobs/"+rtID+"/retry", map[string]any{}, agentHeaders)
	if rtAgent.code != 200 || rtAgent.body["job"].(map[string]any)["retry_of"] != rtID {
		t.Fatalf("agent retry failed: %d %s", rtAgent.code, rtAgent.raw)
	}
}
