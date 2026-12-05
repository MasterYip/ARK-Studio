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
