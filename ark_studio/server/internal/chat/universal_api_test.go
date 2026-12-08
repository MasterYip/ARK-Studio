// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestChatCompletionsURLAndProviderLabel(t *testing.T) {
	cases := [][2]string{
		{"https://api.openai.com/v1", "https://api.openai.com/v1/chat/completions"},
		{"https://api.openai.com/v1/", "https://api.openai.com/v1/chat/completions"},
		{"https://api.openai.com/v1/chat/completions", "https://api.openai.com/v1/chat/completions"},
		{"http://127.0.0.1:11434/v1/", "http://127.0.0.1:11434/v1/chat/completions"},
	}
	for _, tc := range cases {
		if got := chatCompletionsURL(tc[0]); got != tc[1] {
			t.Errorf("chatCompletionsURL(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}

	labels := [][2]string{
		{"https://api.deepseek.com/v1", "DeepSeek API"},
		{"https://api.openai.com/v1", "OpenAI API"},
		{"https://openrouter.ai/api/v1", "OpenRouter API"},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", "DashScope API"},
		{"http://127.0.0.1:11434/v1", "Local OpenAI API"},
		{"https://llm.example.org/v1", "OpenAI-Compatible API"},
	}
	for _, tc := range labels {
		if got := apiProviderLabel(tc[0]); got != tc[1] {
			t.Errorf("apiProviderLabel(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestRequestRetriesWithoutUnsupportedReasoningEffortAndTemperature(t *testing.T) {
	var seenBodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		seenBodies = append(seenBodies, body)
		if _, has := body["reasoning_effort"]; has {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported parameter: 'reasoning_effort' is not supported with this model."}}`))
			return
		}
		if _, has := body["temperature"]; has {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported value: 'temperature' does not support 0.2 with this model."}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	cfg := pyjson.NewObject(
		"base_url", srv.URL+"/v1/",
		"api_key", "sk-test",
		"model", "o3-mini",
		"reasoning_effort", "medium",
	)
	body := requestBody([]any{pyjson.NewObject("role", "user", "content", "hi")}, nil, cfg, false)
	resp, err := request(context.Background(), body, cfg, "application/json")
	if err != nil {
		t.Fatalf("request failed after fallback retries: %v", err)
	}
	_ = resp.Body.Close()
	if len(seenBodies) != 3 {
		t.Fatalf("expected 3 attempts (initial -> strip reasoning_effort -> strip temperature), got %d", len(seenBodies))
	}
	if _, has := seenBodies[1]["reasoning_effort"]; has {
		t.Fatalf("attempt 2 still sent reasoning_effort")
	}
	if _, has := seenBodies[2]["temperature"]; has {
		t.Fatalf("attempt 3 still sent temperature")
	}
}
