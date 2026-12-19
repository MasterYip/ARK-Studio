// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestAssistantModelsEndpoints(t *testing.T) {
	private := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", private)
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("DEEPSEEK_BASE_URL", "")
	t.Setenv("DEEPSEEK_MODEL", "")
	t.Setenv("OPENAI_API_KEY", "sk-env-openai-secret")

	var lastAuth string
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"mock-flash"},{"id":"mock-pro"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockUpstream.Close()

	app, _ := authDesktopApp(t)
	ownerCookie := sessionCookie(app, "owner")
	memberCookie := sessionCookie(app, "ana")

	// 1. Unauthenticated caller is refused on /api/assistant/config/models.
	if r := gpuCall(t, app, "POST", assistantConfigModelsPath, map[string]any{"base_url": mockUpstream.URL + "/v1"}, nil); r.code != 401 {
		t.Fatalf("unauthenticated: %d %s", r.code, r.raw)
	}

	// 2. Member can probe loopback draft URL without a key (e.g. Ollama) and with an explicit draft key.
	rLoop := gpuCall(t, app, "POST", assistantConfigModelsPath, map[string]any{
		"base_url": mockUpstream.URL + "/v1",
	}, memberCookie)
	if rLoop.code != 200 || rLoop.body["ok"] != true {
		t.Fatalf("loopback probe failed: %d %s", rLoop.code, rLoop.raw)
	}
	if got := rLoop.body["models"].([]any); !reflect.DeepEqual(got, []any{"mock-flash", "mock-pro"}) {
		t.Fatalf("loopback models=%v", got)
	}

	// 3. Non-loopback without key returns 409; SSRF metadata IP returns 400.
	if r409 := gpuCall(t, app, "POST", assistantConfigModelsPath, map[string]any{
		"base_url": "https://api.example.invalid/v1",
	}, memberCookie); r409.code != 409 {
		t.Fatalf("non-loopback no key: %d %s", r409.code, r409.raw)
	}
	if rSSRF := gpuCall(t, app, "POST", assistantConfigModelsPath, map[string]any{
		"base_url": "http://169.254.169.254/latest",
		"api_key":  "sk-x",
	}, memberCookie); rSSRF.code != 400 {
		t.Fatalf("SSRF metadata IP: %d %s", rSSRF.code, rSSRF.raw)
	}

	// 4. Server operator endpoint: member forbidden (403); owner succeeds with draft and with saved global config.
	if r403 := gpuCall(t, app, "POST", serverSettingsAssistantModelsPath, map[string]any{
		"base_url": mockUpstream.URL + "/v1",
		"api_key":  "sk-op",
	}, memberCookie); r403.code != 403 {
		t.Fatalf("member on server models endpoint: %d %s", r403.code, r403.raw)
	}

	// Save global config with models and key.
	rPatch := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{
		"base_url": mockUpstream.URL + "/v1",
		"model":    "mock-pro",
		"models":   []string{"mock-pro", "mock-flash"},
		"api_key":  "sk-global-shared-key",
	}, ownerCookie)
	if rPatch.code != 200 {
		t.Fatalf("save global models: %d %s", rPatch.code, rPatch.raw)
	}
	ga := rPatch.body["assistant"].(map[string]any)
	if got := ga["models"].([]any); !reflect.DeepEqual(got, []any{"mock-pro", "mock-flash"}) {
		t.Fatalf("saved global models=%v", got)
	}

	// Server models probe falls back to saved global URL + key when body is empty.
	rSrv := gpuCall(t, app, "POST", serverSettingsAssistantModelsPath, map[string]any{}, ownerCookie)
	if rSrv.code != 200 || rSrv.body["ok"] != true || lastAuth != "Bearer sk-global-shared-key" {
		t.Fatalf("server models fallback: code=%d raw=%s auth=%q", rSrv.code, rSrv.raw, lastAuth)
	}

	// 5. Cross-origin shared-key guard: member probing a different non-loopback origin must NOT get the shared global key.
	rExfil := gpuCall(t, app, "POST", assistantConfigModelsPath, map[string]any{
		"base_url": "https://evil.example.invalid/v1",
	}, memberCookie)
	if rExfil.code != 409 {
		t.Fatalf("expected 409 when member probes different origin without personal key, got %d %s", rExfil.code, rExfil.raw)
	}

	// 6. Owner/admin dry-run probe with allowlisted api_key_env works without leaking secret.
	lastAuth = ""
	rEnv := gpuCall(t, app, "POST", assistantConfigModelsPath, map[string]any{
		"base_url":    mockUpstream.URL + "/v1",
		"api_key_env": "OPENAI_API_KEY",
	}, ownerCookie)
	if rEnv.code != 200 || rEnv.body["ok"] != true || lastAuth != "Bearer sk-env-openai-secret" {
		t.Fatalf("api_key_env probe failed: code=%d raw=%s auth=%q", rEnv.code, rEnv.raw, lastAuth)
	}
	if strings.Contains(rEnv.raw, "sk-env-openai-secret") {
		t.Fatalf("env secret leaked in response: %s", rEnv.raw)
	}
	// Non-admin member cannot pass api_key_env.
	if rMemEnv := gpuCall(t, app, "POST", assistantConfigModelsPath, map[string]any{
		"base_url":    mockUpstream.URL + "/v1",
		"api_key_env": "OPENAI_API_KEY",
	}, memberCookie); rMemEnv.code != 403 {
		t.Fatalf("member api_key_env must be 403, got %d %s", rMemEnv.code, rMemEnv.raw)
	}
}
