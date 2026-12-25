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

func TestExternalWatchWithoutServerConfigAndCallbackLifecycle(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "missing_gpu_servers.yaml")
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))

	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatalf("NewQueue: %v", err)
	}
	defer func() { q.Close(); _ = q.db.Close() }()

	var (
		mu       sync.Mutex
		events   []JobEvent
		finished []*pyjson.Object
	)
	q.OnEvent = func(job *pyjson.Object, wake Wake, ev JobEvent) error {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		return nil
	}
	q.OnFinished = func(job *pyjson.Object, wake Wake) error {
		mu.Lock()
		finished = append(finished, job)
		mu.Unlock()
		return nil
	}

	wake := Wake{Session: "s_test123", Agent: true}
	body := pyjson.NewObject(
		"execution_mode", "external_watch",
		"job", "convex-run015",
		"project", "prj_test",
		"provider", "inspire",
		"external_id", "insp-9988",
		"external_status", "QUEUING",
		"status_detail", "Waiting for H200 quota",
		"external_ref", pyjson.NewObject("workspace", "dist-train", "compute_group", "h200-r3"),
		"notify_on", []any{"started", "status_change", "terminal", "queue_stall:300"},
		"idempotency_key", "idem-insp-9988",
	)
	job, err := q.SubmitWake(body, false, nil, wake)
	if err != nil {
		t.Fatalf("SubmitWake external_watch without gpu_servers.yaml: %v", err)
	}
	jobID := pyjson.Str(job.Value("id"))
	cbTok := pyjson.Str(job.Value("callback_token"))
	if !strings.HasPrefix(cbTok, CallbackTokenPrefix) {
		t.Fatalf("expected cbsec_ token on first create, got %q", cbTok)
	}
	if !pyjson.Truthy(job.Value("callback_enabled")) {
		t.Fatalf("expected callback_enabled=true")
	}
	if job.Has("callback_token_hash") {
		t.Fatalf("callback_token_hash must never be exposed in public view")
	}
	if job.Value("timeout_minutes") != int64(0) {
		t.Fatalf("expected unlimited timeout_minutes=0, got %v", job.Value("timeout_minutes"))
	}

	// Idempotent replay returns existing job without leaking a fresh raw token.
	replay, err := q.SubmitWake(body, false, nil, wake)
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	if pyjson.Str(replay.Value("id")) != jobID || !pyjson.Truthy(replay.Value("idempotent_replay")) {
		t.Fatalf("expected idempotent replay of %s, got %v", jobID, replay)
	}
	if replay.Has("callback_token") {
		t.Fatalf("idempotent replay must not re-emit raw callback_token")
	}

	// Wrong token rejected with 403.
	if _, err := q.ApplyExternalCallback(jobID, CallbackTokenPrefix+"00000000000000000000000000000000", pyjson.NewObject("status", "running")); err == nil {
		t.Fatalf("expected 403 on wrong callback token")
	}

	// Secret fields rejected in metrics.
	if _, err := q.ApplyExternalCallback(jobID, cbTok, pyjson.NewObject("metrics", pyjson.NewObject("api_key", "leaked"))); err == nil {
		t.Fatalf("expected secret field in metrics to be rejected")
	}

	// Restart resilience: reopen DB from disk and verify callback token still works & stall fires once.
	q.Close()
	_ = q.db.Close()
	q2, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatalf("reopen NewQueue: %v", err)
	}
	defer func() { q2.Close(); _ = q2.db.Close() }()
	q2.OnEvent = q.OnEvent
	q2.OnFinished = q.OnFinished

	// Backdate created_at by 10 minutes to trigger queue_stall:300 on Tick().
	tenMinAgo := clock.Format(clock.Now().Add(-10 * time.Minute))
	if err := q2.exec("UPDATE gpu_jobs SET created_at=? WHERE id=?", tenMinAgo, jobID); err != nil {
		t.Fatal(err)
	}
	if err := q2.Tick(); err != nil {
		t.Fatalf("Tick 1: %v", err)
	}
	if err := q2.Tick(); err != nil {
		t.Fatalf("Tick 2 (dedupe): %v", err)
	}
	mu.Lock()
	if len(events) != 1 || events[0].Event != "queue_stall" {
		t.Fatalf("expected exactly 1 deduplicated queue_stall event, got %+v", events)
	}
	mu.Unlock()

	// Callback transitions queued -> running (triggers started + status_change once).
	res, err := q2.ApplyExternalCallback(jobID, cbTok, pyjson.NewObject(
		"status", "running",
		"external_status", "RUNNING",
		"status_detail", "Allocated 4xH200 on node-07",
		"metrics", pyjson.NewObject("step", int64(10), "loss", 0.42),
		"log_tail", "step=10 loss=0.42",
	))
	if err != nil {
		t.Fatalf("running callback: %v", err)
	}
	gotJob := res.Value("job").(*pyjson.Object)
	if gotJob.Value("status") != "running" || gotJob.Value("external_state") != "RUNNING" {
		t.Fatalf("unexpected running job: %v", gotJob)
	}
	mu.Lock()
	if len(events) != 3 { // queue_stall + started + status_change
		t.Fatalf("expected 3 events (queue_stall, started, status_change), got %+v", events)
	}
	mu.Unlock()

	// Terminal callback completes job, revokes token immediately, and fires OnFinished once.
	res, err = q2.ApplyExternalCallback(jobID, cbTok, pyjson.NewObject(
		"status", "completed",
		"external_status", "SUCCEEDED",
		"exit_code", int64(0),
		"log_tail", "final loss=0.11",
	))
	if err != nil {
		t.Fatalf("completed callback: %v", err)
	}
	doneJob := res.Value("job").(*pyjson.Object)
	if doneJob.Value("status") != "completed" || pyjson.Truthy(doneJob.Value("callback_enabled")) {
		t.Fatalf("expected completed and callback revoked, got %v", doneJob)
	}
	mu.Lock()
	if len(finished) != 1 || pyjson.Str(finished[0].Value("id")) != jobID {
		t.Fatalf("expected 1 OnFinished call, got %d", len(finished))
	}
	mu.Unlock()

	// Any subsequent callback after terminal revocation must be rejected (403).
	if _, err := q2.ApplyExternalCallback(jobID, cbTok, pyjson.NewObject("status", "errored")); err == nil {
		t.Fatalf("expected revoked callback token to be rejected after terminal state")
	}
}

func TestExternalWatchPullModeAndUnwatchOnly(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "fake_adapter.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "gpu_servers.yaml")
	cfgYAML := "enabled: true\nservers:\n  - name: inspire-hub\n    host: localhost\n    backend: external_script\n    backend_config:\n      script: " + scriptPath + "\nqueue:\n  enabled: true\n  poll_seconds: 5\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(dir, "queue.sqlite3"))

	q, err := NewQueue(cfgPath)
	if err != nil {
		t.Fatalf("NewQueue: %v", err)
	}
	defer func() { q.Close(); _ = q.db.Close() }()

	var (
		mu          sync.Mutex
		pollCalls   int
		cancelCalls int
		sawWatch    bool
	)
	q.ExecEnvRunner = func(_ context.Context, _ string, args []string, stdin []byte, _ []string, _ int) CommandResult {
		action := ""
		if len(args) > 0 {
			action = args[0]
		}
		mu.Lock()
		defer mu.Unlock()
		switch action {
		case "poll":
			pollCalls++
			if obj, ok := pyjson.LoadsObject(string(stdin)); ok && pyjson.Truthy(obj.Value("watch_only")) {
				sawWatch = true
			}
			return CommandResult{
				ReturnCode: 0,
				Stdout:     `{"status":"running","external_state":"RUNNING","status_detail":"Running on 4xH200","log_tail":"epoch 1"}`,
			}
		case "cancel":
			cancelCalls++
			return CommandResult{ReturnCode: 0, Stdout: `{"ok":true}`}
		default:
			return CommandResult{ReturnCode: 0, Stdout: `{"ok":true}`}
		}
	}

	job, err := q.SubmitWake(pyjson.NewObject(
		"execution_mode", "external_watch",
		"job", "insp-pull-1",
		"project", "prj_test",
		"provider", "inspire",
		"server", "inspire-hub",
		"external_id", "job-ext-777",
		"poll_interval_s", int64(60),
		"enable_callback", true,
	), false, nil, Wake{Session: "s_pull", Agent: true})
	if err != nil {
		t.Fatalf("SubmitWake pull external_watch: %v", err)
	}
	id := pyjson.Str(job.Value("id"))
	cbTok := pyjson.Str(job.Value("callback_token"))

	// First Tick polls external_script with watch_only=true; immediate second Tick is throttled by poll_interval_s=60.
	if err := q.Tick(); err != nil {
		t.Fatalf("Tick 1: %v", err)
	}
	if err := q.Tick(); err != nil {
		t.Fatalf("Tick 2: %v", err)
	}
	mu.Lock()
	if pollCalls != 1 || !sawWatch {
		t.Fatalf("expected 1 throttled watch_only poll call, got pollCalls=%d sawWatch=%v", pollCalls, sawWatch)
	}
	mu.Unlock()

	cur, err := q.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Value("status") != "running" || cur.Value("status_detail") != "Running on 4xH200" {
		t.Fatalf("unexpected polled state: %v", cur)
	}

	// CancelWithOptions(unwatchOnly=true) stops watching without invoking adapter cancel and revokes cbsec token.
	unwatched, err := q.CancelWithOptions(id, true)
	if err != nil {
		t.Fatalf("CancelWithOptions unwatch: %v", err)
	}
	if unwatched.Value("status") != "canceled" || pyjson.Truthy(unwatched.Value("callback_enabled")) {
		t.Fatalf("unexpected unwatched job: %v", unwatched)
	}
	mu.Lock()
	if cancelCalls != 0 {
		t.Fatalf("unwatch_only must not invoke external adapter cancel, got %d", cancelCalls)
	}
	mu.Unlock()
	if _, err := q.ApplyExternalCallback(id, cbTok, pyjson.NewObject("status", "completed")); err == nil {
		t.Fatalf("expected revoked callback token after unwatch")
	}
}
