// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestRequestBodyOmitsDefaultMaxTokensAndHonorsExplicitMaxOutput(t *testing.T) {
	cfg := pyjson.NewObject("model", "deepseek-v4.1-flash", "reasoning_effort", "high")
	body := requestBody([]any{}, nil, cfg, true)
	if body.Has("max_tokens") {
		t.Fatalf("expected no default max_tokens cap, got %v", body.Value("max_tokens"))
	}
	cfgCap := pyjson.NewObject("model", "deepseek-v4.1-flash", "reasoning_effort", "high", "max_output_tokens", int64(7000))
	bodyCap := requestBody([]any{}, nil, cfgCap, false)
	if got, ok := bodyCap.Value("max_tokens").(int64); !ok || got != 7000 {
		t.Fatalf("expected explicit max_tokens=7000, got %v", bodyCap.Value("max_tokens"))
	}
}

func TestDeepseekStreamEmptyFinishReasonDoesNotMaskDrop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"halfway\"},\"finish_reason\":\"\"}]}\n\n")
	}))
	defer srv.Close()

	cfg := pyjson.NewObject("base_url", srv.URL, "api_key", "k", "model", "m", "reasoning_effort", "high", "timeout", int64(10))
	var got strings.Builder
	_, err := deepseekStream(context.Background(), []any{}, nil, cfg, func(delta any) error {
		if o, ok := delta.(*pyjson.Object); ok {
			got.WriteString(pyjson.Str(o.Value("content")))
		}
		return nil
	})
	if err == nil {
		t.Fatalf("expected error on truncated stream with empty finish_reason, got nil (content=%q)", got.String())
	}
	if !strings.Contains(err.Error(), "ended before the assistant finished") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestStreamSafeContentAllowsNonDSMLPipeTags(t *testing.T) {
	in := "Use `<|endoftext|>` or `< |` in markdown without freezing."
	if got := streamSafeContent(in); got != in {
		t.Fatalf("streamSafeContent froze non-DSML text: got %q, want %q", got, in)
	}
	dsml := "Before text <||DSML||invoke name=\"list_units\">"
	if got := streamSafeContent(dsml); got != "Before text " {
		t.Fatalf("streamSafeContent leaked DSML tag: got %q", got)
	}
}

func TestStreamUnlimitedHistoryNoMaxTokensAndAutoContinueOnLength(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	longMsg := strings.Repeat("A", 8500)
	for i := 0; i < 30; i++ {
		body := fmt.Sprintf("turn-%d", i)
		if i == 0 {
			body = longMsg
		}
		if _, err := s.AddChat(context.Background(), "user", body, nil, nil, "alice"); err != nil {
			t.Fatal(err)
		}
	}

	reqCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(400)
			return
		}
		if _, hasMax := payload["max_tokens"]; hasMax {
			t.Errorf("unexpected max_tokens in interactive stream request: %v", payload["max_tokens"])
		}
		msgs, _ := payload["messages"].([]any)
		if reqCount == 0 {
			// system + 30 stored turns + 1 current question = 32
			if len(msgs) < 32 {
				t.Errorf("expected full unlimited history (>=32 msgs), got %d", len(msgs))
			}
			firstUser, _ := msgs[1].(map[string]any)
			if gotLen := len(fmt.Sprint(firstUser["content"])); gotLen != 8500 {
				t.Errorf("expected untruncated 8500-char history message, got %d", gotLen)
			}
		}
		reqCount++
		w.Header().Set("Content-Type", "text/event-stream")
		if reqCount == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Part 1 \"},\"finish_reason\":null}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"length\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Part 2\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	user := "alice"
	cfg := pyjson.NewObject("base_url", srv.URL, "api_key", "k", "model", "m", "reasoning_effort", "high", "timeout", int64(10))
	env := &Env{
		Ctx:         context.Background(),
		Store:       s,
		Config:      cfg,
		Actor:       "alice",
		HistoryUser: &user,
		ProjectName: "Demo",
	}
	var streamed strings.Builder
	res, err := env.Stream("final question", func(ev *pyjson.Object) {
		if ev.Value("type") == "content" {
			streamed.WriteString(pyjson.Str(ev.Value("text")))
		}
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if reqCount != 2 {
		t.Fatalf("expected 2 requests (initial + length continuation), got %d", reqCount)
	}
	if got := pyjson.Str(res.Value("message")); got != "Part 1 Part 2" {
		t.Fatalf("unexpected final message: %q", got)
	}
	if streamed.String() != "Part 1 Part 2" {
		t.Fatalf("unexpected streamed text: %q", streamed.String())
	}
}

// TestDeepSeekStreamUnlimitedLengthContinuationsAndManyToolRounds verifies there
// is no artificial 6-continuation prose cap and no false repeat-loop stop across
// many sequential tool rounds (T-0432).
func TestDeepSeekStreamUnlimitedLengthContinuationsAndManyToolRounds(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var reqCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount++
		w.Header().Set("Content-Type", "text/event-stream")
		// First 10 rounds: tool calls (including 4 consecutive get_context calls
		// whose results change after create_unit) to verify no round cap and no
		// false identical-call stop.
		if reqCount <= 10 {
			toolName := "get_context"
			argsJSON := `{}`
			if reqCount%2 == 1 {
				toolName = "create_unit"
				argsJSON = fmt.Sprintf(`{"type":"note","title":"Step %d"}`, reqCount)
			}
			callJSON, _ := json.Marshal(argsJSON)
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"tc_%d\",\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":%s}}]},\"finish_reason\":null}]}\n\n", reqCount, toolName, string(callJSON))
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		// Next 8 rounds: finish_reason="length" continuations (exceeds old cap of 6).
		contIdx := reqCount - 10
		if contIdx <= 8 {
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"C%d \"},\"finish_reason\":null}]}\n\n", contIdx)
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"length\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"DONE\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	user := "alice"
	cfg := pyjson.NewObject("base_url", srv.URL, "api_key", "k", "model", "m", "timeout", int64(10))
	env := &Env{
		Ctx:         context.Background(),
		Store:       s,
		Config:      cfg,
		Actor:       "alice",
		HistoryUser: &user,
		ProjectName: "Demo",
	}
	res, err := env.Stream("long workflow", func(*pyjson.Object) {})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if reqCount != 19 {
		t.Fatalf("expected 19 model calls (10 tool rounds + 8 length continuations + 1 stop), got %d", reqCount)
	}
	wantMsg := "C1 C2 C3 C4 C5 C6 C7 C8 DONE"
	if got := pyjson.Str(res.Value("message")); got != wantMsg {
		t.Fatalf("unexpected final message: got %q, want %q", got, wantMsg)
	}
	if tools, _ := res.Value("tools").([]any); len(tools) != 10 {
		t.Fatalf("expected 10 executed tools, got %d", len(tools))
	}
}
