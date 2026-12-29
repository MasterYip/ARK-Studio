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

func TestCompleteJSONDetailedUnlimitedOmitsMaxTokensAndStripsResponseFormat(t *testing.T) {
	var seen []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		seen = append(seen, body)
		if _, has := body["response_format"]; has {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported parameter: response_format json_object"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"status\":\"done\"}"}}],"usage":{"total_tokens":42}}`))
	}))
	defer srv.Close()

	cfg := pyjson.NewObject(
		"base_url", srv.URL+"/v1",
		"api_key", "sk-test",
		"model", "deepseek-chat",
		"reasoning_effort", "high",
		"max_output_tokens", int64(320),
	)
	content, finishReason, tokens, err := CompleteJSONDetailed(context.Background(), "sys", "usr", cfg, 0, 60)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if content != `{"status":"done"}` || finishReason != "stop" || tokens != 42 {
		t.Fatalf("got content=%q finish=%q tokens=%d", content, finishReason, tokens)
	}
	if len(seen) != 2 {
		t.Fatalf("expected 2 requests (initial with response_format + stripped retry), got %d", len(seen))
	}
	if _, has := seen[0]["max_tokens"]; has {
		t.Fatalf("unlimited call must omit max_tokens, got %v", seen[0]["max_tokens"])
	}
	if _, has := seen[0]["reasoning_effort"]; !has {
		t.Fatal("unlimited call must preserve reasoning_effort")
	}
	if _, has := seen[1]["response_format"]; has {
		t.Fatal("retry must strip unsupported response_format")
	}
}

func TestCompleteJSONDetailedRetriesUnlimitedOnLengthTruncation(t *testing.T) {
	var seen []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		seen = append(seen, body)
		w.Header().Set("Content-Type", "application/json")
		if len(seen) == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":""}}],"usage":{"total_tokens":1500}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"status\":\"waiting\",\"violation_kind\":\"unpushed_review\"}"}}],"usage":{"total_tokens":2100}}`))
	}))
	defer srv.Close()

	cfg := pyjson.NewObject(
		"base_url", srv.URL+"/v1",
		"api_key", "sk-test",
		"model", "deepseek-v4.1-flash",
		"reasoning_effort", "high",
	)
	content, finishReason, tokens, err := CompleteJSONDetailed(context.Background(), "sys", "usr", cfg, 1500, 20)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if finishReason != "stop" || tokens != 3600 || content == "" {
		t.Fatalf("unexpected retry outcome: content=%q finish=%q tokens=%d", content, finishReason, tokens)
	}
	if len(seen) != 2 {
		t.Fatalf("expected 2 requests (capped + unlimited retry), got %d", len(seen))
	}
	if got, _ := seen[0]["max_tokens"].(float64); got != 1500 {
		t.Fatalf("attempt 1 max_tokens = %v, want 1500", seen[0]["max_tokens"])
	}
	if _, has := seen[0]["reasoning_effort"]; has {
		t.Fatal("tight cap (<=2000) should drop reasoning_effort")
	}
	if _, has := seen[1]["max_tokens"]; has {
		t.Fatalf("attempt 2 unlimited retry must omit max_tokens, got %v", seen[1]["max_tokens"])
	}
}
