// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func noProjectLocalApp(t *testing.T) *App {
	t.Helper()
	isolateTestEnv(t)
	root := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", filepath.Join(root, "private"))
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		NoDemo:       true,
		SessionsRoot: filepath.Join(root, "sessions"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.Bind("127.0.0.1", 8765)
	// Ensure no project is open so personal endpoints are exercised truly project-free.
	app.mu.Lock()
	app.project = nil
	app.mu.Unlock()
	return app
}

// T-0594 (F-02): personal agent rules are account-wide and must read, preview,
// and save cleanly even when no project is open; project-scoped rules still
// require an open project.
func TestPersonalAgentRulesWorkWithoutOpenProject(t *testing.T) {
	app := noProjectLocalApp(t)

	r := gpuCall(t, app, "GET", "/api/agent-rules", nil, nil)
	if r.code != 200 || !strings.Contains(r.raw, `"catalog"`) {
		t.Fatalf("GET /api/agent-rules without project: want 200, got %d %s", r.code, r.raw)
	}
	if canEdit, _ := r.body["can_edit_project"].(bool); canEdit {
		t.Fatalf("expected can_edit_project=false without open project, got true")
	}

	// Dry-run preview for personal scope works without an open project.
	r = gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{
		"scope":   "personal",
		"dry_run": true,
		"settings": map[string]any{
			"rules": map[string]any{"plan-approval": map[string]any{"enabled": false}},
		},
	}, nil)
	if r.code != 200 || !strings.Contains(r.raw, "Plans do not need my approval") {
		t.Fatalf("POST /api/agent-rules personal dry_run without project: want 200, got %d %s", r.code, r.raw)
	}

	// Persisting personal rules works without an open project.
	r = gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{
		"scope": "personal",
		"settings": map[string]any{
			"rules": map[string]any{"plan-approval": map[string]any{"enabled": false}},
			"custom": []any{
				map[string]any{"id": "short-replies", "enabled": true, "text": map[string]any{"en": "Keep summaries concise."}},
			},
		},
	}, nil)
	if r.code != 200 || !strings.Contains(r.raw, "Keep summaries concise.") {
		t.Fatalf("POST /api/agent-rules personal save without project: want 200, got %d %s", r.code, r.raw)
	}

	// Re-reading returns the saved personal rules.
	r = gpuCall(t, app, "GET", "/api/agent-rules", nil, nil)
	if r.code != 200 || !strings.Contains(r.raw, "Keep summaries concise.") {
		t.Fatalf("GET /api/agent-rules reload without project: want saved rule, got %d %s", r.code, r.raw)
	}

	// Project-scoped rules still fail cleanly with 409 when no project is open.
	r = gpuCall(t, app, "POST", "/api/agent-rules", map[string]any{
		"scope":    "project",
		"settings": map[string]any{},
	}, nil)
	if r.code != 409 {
		t.Fatalf("POST /api/agent-rules project without open project: want 409, got %d %s", r.code, r.raw)
	}
}

// T-0594 (F-02 / F-06): personal Assistant config saves and dry-run tests
// without an open project, and dry-run testing uses request-body overrides
// without mutating saved personal configuration.
func TestPersonalAssistantConfigAndDryRunTestWithoutOpenProject(t *testing.T) {
	app := noProjectLocalApp(t)

	var seenAuth atomic.Value
	var seenModel atomic.Value
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth.Store(r.Header.Get("Authorization"))
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if m, ok := payload["model"].(string); ok {
			seenModel.Store(m)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","choices":[{"message":{"role":"assistant","content":"OK"}}]}`))
	}))
	defer fakeLLM.Close()

	// Save initial personal assistant config without an open project.
	r := gpuCall(t, app, "POST", "/api/assistant/config", map[string]any{
		"base_url": "https://saved.example.com/v1",
		"model":    "saved-model",
		"api_key":  "sk-saved-1234",
	}, nil)
	if r.code != 200 {
		t.Fatalf("POST /api/assistant/config without project: want 200, got %d %s", r.code, r.raw)
	}

	// Invalid draft base_url is rejected in dry-run test without mutating saved config.
	r = gpuCall(t, app, "POST", "/api/assistant/config/test", map[string]any{
		"base_url": "ftp://invalid.example.com",
	}, nil)
	if r.code != 400 {
		t.Fatalf("POST /api/assistant/config/test bad base_url: want 400, got %d %s", r.code, r.raw)
	}

	// Valid dry-run test uses the draft URL, model, and API key directly.
	r = gpuCall(t, app, "POST", "/api/assistant/config/test", map[string]any{
		"base_url": fakeLLM.URL + "/v1",
		"model":    "draft-test-model",
		"api_key":  "sk-draft-9999",
	}, nil)
	if r.code != 200 {
		t.Fatalf("POST /api/assistant/config/test dry-run: want 200, got %d %s", r.code, r.raw)
	}
	if got, _ := seenAuth.Load().(string); got != "Bearer sk-draft-9999" {
		t.Fatalf("dry-run Authorization = %q, want Bearer sk-draft-9999", got)
	}
	if got, _ := seenModel.Load().(string); got != "draft-test-model" {
		t.Fatalf("dry-run model = %q, want draft-test-model", got)
	}

	// Confirm saved personal config was NOT mutated by dry-run test.
	r = gpuCall(t, app, "GET", "/api/assistant/config", nil, nil)
	if r.code != 200 {
		t.Fatalf("GET /api/assistant/config: want 200, got %d %s", r.code, r.raw)
	}
	pers, _ := r.body["personal"].(map[string]any)
	vals, _ := pers["values"].(map[string]any)
	if vals["base_url"] != "https://saved.example.com/v1" || vals["model"] != "saved-model" {
		t.Fatalf("saved personal assistant was mutated by dry-run test: %v", vals)
	}
}
