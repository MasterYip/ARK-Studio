// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
)

func TestProbeModelsOpenAIAndV1Retry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test-openai-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad auth"}`))
			return
		}
		if r.URL.Path == "/models" {
			// Simulate proxy where /models 404s and /v1/models succeeds.
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-4o-mini"},{"id":"gpt-4o"},{"id":"gpt-4o"},{"id":"bad space"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	res, err := ProbeModels(context.Background(), ProbeModelsInput{
		BaseURL:  srv.URL,
		APIKey:   "sk-test-openai-secret",
		Protocol: "openai",
	})
	if err != nil {
		t.Fatalf("ProbeModels openai retry: %v", err)
	}
	if !res.OK || res.Protocol != "openai" || !strings.HasSuffix(res.Endpoint, "/v1/models") {
		t.Fatalf("unexpected result: %+v", res)
	}
	if want := []string{"gpt-4o", "gpt-4o-mini"}; !reflect.DeepEqual(res.Models, want) {
		t.Fatalf("models=%v, want %v", res.Models, want)
	}
}

func TestProbeModelsAnthropicHeadersAndBearerFallback(t *testing.T) {
	var seenXKey, seenBearer bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("anthropic-version") != "2023-06-01" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("x-api-key") == "sk-ant-relay" {
			seenXKey = true
			// Force 401 so Bearer fallback is exercised.
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") == "Bearer sk-ant-relay" {
			seenBearer = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-6"},{"id":"claude-opus-4-6"}]}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	res, err := ProbeModels(context.Background(), ProbeModelsInput{
		BaseURL:  srv.URL,
		APIKey:   "sk-ant-relay",
		Protocol: "anthropic",
	})
	if err != nil {
		t.Fatalf("ProbeModels anthropic: %v", err)
	}
	if !res.OK || res.Protocol != "anthropic" || !seenXKey || !seenBearer {
		t.Fatalf("anthropic fallback unexpected: res=%+v xKey=%v bearer=%v", res, seenXKey, seenBearer)
	}
	if want := []string{"claude-opus-4-6", "claude-sonnet-4-6"}; !reflect.DeepEqual(res.Models, want) {
		t.Fatalf("models=%v, want %v", res.Models, want)
	}
}

func TestProbeModelsOllamaAndRawArrayFormats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ollama/models":
			_, _ = w.Write([]byte(`{"models":[{"name":"qwen2.5:14b"},{"name":"models/gemini-2.5-pro"}]}`))
		case "/raw/models":
			_, _ = w.Write([]byte(`["deepseek-reasoner","deepseek-chat"]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	res1, err := ProbeModels(context.Background(), ProbeModelsInput{BaseURL: srv.URL + "/ollama", Protocol: "openai"})
	if err != nil || !res1.OK {
		t.Fatalf("ollama probe: %+v %v", res1, err)
	}
	if want := []string{"gemini-2.5-pro", "qwen2.5:14b"}; !reflect.DeepEqual(res1.Models, want) {
		t.Fatalf("ollama models=%v, want %v", res1.Models, want)
	}

	res2, err := ProbeModels(context.Background(), ProbeModelsInput{BaseURL: srv.URL + "/raw", Protocol: "openai"})
	if err != nil || !res2.OK {
		t.Fatalf("raw probe: %+v %v", res2, err)
	}
	if want := []string{"deepseek-chat", "deepseek-reasoner"}; !reflect.DeepEqual(res2.Models, want) {
		t.Fatalf("raw models=%v, want %v", res2.Models, want)
	}
}

func TestProbeModelsManualFallbackAndKeyRedaction(t *testing.T) {
	secret := "sk-super-secret-value-987654321"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("denied for key " + secret + " and Bearer sk-leaked-bearer-xyz"))
	}))
	defer srv.Close()

	res, err := ProbeModels(context.Background(), ProbeModelsInput{
		BaseURL:  srv.URL + "/v1",
		APIKey:   secret,
		Protocol: "openai",
	})
	if err != nil {
		t.Fatalf("expected graceful non-error result, got err=%v", err)
	}
	if res.OK || !res.SupportsManual || len(res.Models) != 0 {
		t.Fatalf("expected manual fallback result: %+v", res)
	}
	if strings.Contains(res.Error, secret) || strings.Contains(res.Error, "sk-leaked-bearer-xyz") {
		t.Fatalf("secret leaked in probe error: %q", res.Error)
	}
	if !strings.Contains(res.Error, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] marker in error: %q", res.Error)
	}
}

func TestProbeModelsSSRFAndRedirectBlocks(t *testing.T) {
	blockedURLs := []string{
		"http://169.254.169.254/latest/meta-data",
		"http://100.100.100.200/latest/meta-data",
		"http://[fe80::1]/v1",
		"http://[fd00:ec2::254]/v1",
		"https://user:pass@api.openai.com/v1",
		"ftp://api.openai.com/v1",
	}
	for _, raw := range blockedURLs {
		_, err := ProbeModels(context.Background(), ProbeModelsInput{BaseURL: raw, APIKey: "sk-x"})
		var pe *ProbeInputError
		if !errors.As(err, &pe) || pe.Status != 400 {
			t.Errorf("ProbeModels(%q) = %v, want 400 ProbeInputError", raw, err)
		}
	}

	// Cross-host redirect must be blocked with 400 BLOCKED_TARGET.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"should-not-reach"}]}`))
	}))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/v1/models", http.StatusFound)
	}))
	defer redir.Close()

	_, err := ProbeModels(context.Background(), ProbeModelsInput{
		BaseURL:  redir.URL + "/v1",
		APIKey:   "sk-redirect-secret",
		Protocol: "openai",
	})
	var pe *ProbeInputError
	if !errors.As(err, &pe) || pe.Status != 400 || pe.Code != "BLOCKED_TARGET" {
		t.Fatalf("cross-host redirect: err=%v, want 400 BLOCKED_TARGET", err)
	}
}

func TestHarnessStatusModelsOmitWhenEmpty(t *testing.T) {
	cfgNoModels := pyjson.NewObject("api_key", "sk-x", "base_url", "https://api.openai.com/v1", "model", "gpt-4o")
	st1, err := HarnessStatus(cfgNoModels)
	if err != nil {
		t.Fatalf("HarnessStatus without models: %v", err)
	}
	if st1.Has("models") {
		t.Fatalf("HarnessStatus must omit models when empty")
	}

	cfgWithModels := pyjson.NewObject("api_key", "sk-x", "base_url", "https://api.openai.com/v1", "model", "gpt-4o",
		"models", []any{"gpt-4o", "o3-mini"})
	st2, err := HarnessStatus(cfgWithModels)
	if err != nil {
		t.Fatalf("HarnessStatus with models: %v", err)
	}
	if got := assistcfg.ReadModels(st2.Value("models")); !reflect.DeepEqual(got, []string{"gpt-4o", "o3-mini"}) {
		t.Fatalf("HarnessStatus models=%v", got)
	}
}
