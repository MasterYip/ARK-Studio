// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnifiedQueueExternalWatchWebhookAndIsolation(t *testing.T) {
	isolateTestEnv(t)
	root := t.TempDir()
	// Intentionally point GPUConfigPath to a non-existent YAML file to verify
	// external_watch works with zero local GPU servers configured.
	missingCfg := filepath.Join(root, "no_gpu_servers.yaml")
	app, err := NewApp(Config{
		Root:          filepath.Join(root, "projects"),
		NoDemo:        true,
		SessionsRoot:  filepath.Join(root, "sessions"),
		GPUConfigPath: missingCfg,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	t.Cleanup(func() { app.gpu().Close() })
	app.Bind("127.0.0.1", 8765)
	app.gpu().Replay = true

	// Create a project.
	if r := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "Unified Queue"}, nil); r.code != 200 {
		t.Fatalf("create project: %d %s", r.code, r.raw)
	}
	p, err := (&reqCtx{app: app, ctx: context.Background()}).currentProject()
	if err != nil || p == nil {
		t.Fatalf("current project: %v", err)
	}
	agentHdr := map[string]string{
		"Authorization": "Bearer " + app.AgentToken(),
		"X-ARK-Project": p.ID(),
	}

	// Register an external job via canonical /api/agent/v1/queue/jobs/watch.
	watchRes := gpuCall(t, app, "POST", "/api/agent/v1/queue/jobs/watch", map[string]any{
		"job":             "inspire-h200-01",
		"provider":        "inspire",
		"external_id":     "insp-run-01",
		"external_status": "QUEUING",
		"status_detail":   "Pending ApplyPodQuota",
		"notify_on":       []any{"started", "terminal"},
		"external_ref":    map[string]any{"workspace": "dist-train", "compute_group": "h200"},
	}, agentHdr)
	if watchRes.code != 200 {
		t.Fatalf("watch external: %d %s", watchRes.code, watchRes.raw)
	}
	jobObj, _ := watchRes.body["job"].(map[string]any)
	jobID, _ := jobObj["id"].(string)
	cbToken, _ := watchRes.body["callback_token"].(string)
	cbPath, _ := watchRes.body["callback_path"].(string)
	if jobID == "" || !strings.HasPrefix(cbToken, "cbsec_") || cbPath != "/api/callbacks/queue/"+jobID {
		t.Fatalf("unexpected watch response: %s", watchRes.raw)
	}

	// GET /api/agent/v1/queue/jobs/<id> must NEVER expose callback_token or callback_token_hash.
	getRes := gpuCall(t, app, "GET", "/api/agent/v1/queue/jobs/"+jobID, nil, agentHdr)
	if getRes.code != 200 {
		t.Fatalf("get queue job: %d %s", getRes.code, getRes.raw)
	}
	if strings.Contains(getRes.raw, cbToken) || strings.Contains(getRes.raw, "callback_token_hash") {
		t.Fatalf("GET queue job leaked callback secret/hash: %s", getRes.raw)
	}

	// Least-privilege check: cbsec_* token MUST NOT access regular ARK endpoints.
	rawReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:8765"+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	// Record update cursor before triggering callback events.
	initUpd := gpuCall(t, app, "GET", "/api/agent/v1/updates", nil, agentHdr)
	cursor, _ := initUpd.body["cursor"].(string)

	// Calling callback endpoint with $ARKT (not cbsec_*) must be rejected with 403.
	if rec := rawReq("POST", cbPath, app.AgentToken(), map[string]any{"status": "running"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when calling callback with $ARKT, got %d %s", rec.Code, rec.Body.String())
	}

	// Calling callback endpoint with valid cbsec_* without Origin/cookies succeeds and emits queue_job_event.
	if rec := rawReq("POST", cbPath, cbToken, map[string]any{
		"status":          "running",
		"external_status": "RUNNING",
		"status_detail":   "Started on 4xH200",
		"log_tail":        "epoch=1 loss=0.5",
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid running callback, got %d %s", rec.Code, rec.Body.String())
	}

	// Check update feed has queue_job_event for started.
	updEv := gpuCall(t, app, "GET", "/api/agent/v1/updates?kinds=queue_job_event&since="+cursor, nil, agentHdr)
	if updEv.code != 200 || !strings.Contains(updEv.raw, `"kind": "queue_job_event"`) || !strings.Contains(updEv.raw, "Started on 4xH200") {
		t.Fatalf("expected queue_job_event update, got %d %s", updEv.code, updEv.raw)
	}

	// Filter by execution_mode & provider via canonical /api/queue/jobs.
	listRes := gpuCall(t, app, "GET", "/api/queue/jobs?execution_mode=external_watch&provider=inspire", nil, nil)
	if listRes.code != 200 || !strings.Contains(listRes.raw, jobID) {
		t.Fatalf("expected filtered queue list to include %s: %d %s", jobID, listRes.code, listRes.raw)
	}

	// Unified dashboard succeeds with zero gpu_servers.yaml when external_watch jobs exist.
	dashRes := gpuCall(t, app, "GET", "/api/queue/dashboard", nil, nil)
	if dashRes.code != 200 || !strings.Contains(dashRes.raw, jobID) {
		t.Fatalf("expected /api/queue/dashboard fallback to return %s: %d %s", jobID, dashRes.code, dashRes.raw)
	}

	// Terminal callback via backwards-compatible /api/callbacks/gpu/<id> alias completes job and emits gpu_job_done.
	if rec := rawReq("POST", "/api/callbacks/gpu/"+jobID, cbToken, map[string]any{
		"status":          "completed",
		"external_status": "SUCCEEDED",
		"exit_code":       0,
		"log_tail":        "done!",
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on terminal callback alias, got %d %s", rec.Code, rec.Body.String())
	}

	// Updates feed accepts unified alias kinds=queue_job_done.
	updDone := gpuCall(t, app, "GET", "/api/agent/v1/updates?kinds=queue_job_done&since="+cursor, nil, agentHdr)
	if updDone.code != 200 || !strings.Contains(updDone.raw, `"kind": "gpu_job_done"`) || !strings.Contains(updDone.raw, jobID) {
		t.Fatalf("expected queue_job_done alias to return terminal item, got %d %s", updDone.code, updDone.raw)
	}

	// Reusing revoked token after terminal state fails with 403.
	if rec := rawReq("POST", cbPath, cbToken, map[string]any{"status": "errored"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 after terminal revocation, got %d %s", rec.Code, rec.Body.String())
	}
}
