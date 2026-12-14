// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func buildIncident331Text(targetRunes int) string {
	phrase := "后台任务记录已清理，我查一下 ARK 侧的实现逻辑。\n\n\n\n"
	phraseRunes := utf8.RuneCountInString(phrase)
	reps := targetRunes / phraseRunes
	var b strings.Builder
	b.Grow(reps * len(phrase))
	for i := 0; i < reps; i++ {
		b.WriteString(phrase)
	}
	cur := reps * phraseRunes
	if rem := targetRunes - cur; rem > 0 {
		// Pad prefix so the trailing repetition stays pure and total runes match targetRunes exactly.
		prefix := strings.Repeat("序", rem-1) + "\n"
		return prefix + b.String()
	}
	return b.String()
}

func TestStreamSingleRoundRepetitionGuardIncident331(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	phrase := "后台任务记录已清理，我查一下 ARK 侧的实现逻辑。\n\n\n\n"
	deltaJSON, _ := json.Marshal(phrase)
	var writtenChunks atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 500; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			if _, err := fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":null}]}\n\n", string(deltaJSON)); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			writtenChunks.Add(1)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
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

	var streamed strings.Builder
	res, err := env.Stream("check background tasks", func(ev *pyjson.Object) {
		if ev.Value("type") == "content" {
			streamed.WriteString(pyjson.Str(ev.Value("text")))
		}
	})
	if err != nil {
		t.Fatalf("expected nil error on repetition guard abort, got: %v", err)
	}
	if chunks := writtenChunks.Load(); chunks > 20 {
		t.Fatalf("expected server to stop early (<= 20 chunks), got %d chunks", chunks)
	}
	if !pyjson.Truthy(res.Value("repetition_guard")) {
		t.Fatalf("expected repetition_guard=true, got %v", res.Value("repetition_guard"))
	}
	msg := pyjson.Str(res.Value("message"))
	if n := utf8.RuneCountInString(msg); n >= 2000 {
		t.Fatalf("expected cleanly collapsed message (< 2000 runes), got %d runes", n)
	}
	if !strings.Contains(msg, "已自动中断") {
		t.Fatalf("expected repetition guard notice in final message, got %q", msg)
	}
	if !strings.Contains(streamed.String(), "已自动中断") {
		t.Fatalf("expected repetition guard notice emitted in content events, got %q", streamed.String())
	}
}

func TestStreamTrailingPeriodicSubstringRepetitionGuard(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Exactly 30 runes with zero newlines.
	phrase := "我将继续排查后端服务配置并确认当前任务队列执行状态正常完成。"
	if got := utf8.RuneCountInString(phrase); got != 30 {
		t.Fatalf("test phrase must be 30 runes, got %d", got)
	}
	deltaJSON, _ := json.Marshal(phrase)
	var writtenChunks atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 200; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			if _, err := fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":null}]}\n\n", string(deltaJSON)); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			writtenChunks.Add(1)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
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

	res, err := env.Stream("check queue", func(*pyjson.Object) {})
	if err != nil {
		t.Fatalf("expected nil error on periodic repetition abort, got: %v", err)
	}
	if chunks := writtenChunks.Load(); chunks > 30 {
		t.Fatalf("expected server to stop early (<= 30 chunks), got %d chunks", chunks)
	}
	if !pyjson.Truthy(res.Value("repetition_guard")) {
		t.Fatalf("expected repetition_guard=true, got %v", res.Value("repetition_guard"))
	}
	msg := pyjson.Str(res.Value("message"))
	if n := utf8.RuneCountInString(msg); n >= 500 {
		t.Fatalf("expected collapsed periodic message (< 500 runes), got %d runes", n)
	}
	if !strings.Contains(msg, "已自动中断") {
		t.Fatalf("expected repetition guard notice in final message, got %q", msg)
	}
}

func TestInfiniteLengthContinuationsCappedAtMaxProseContinuations(t *testing.T) {
	t.Run("Stream", func(t *testing.T) {
		s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()

		var reqCount atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			n := reqCount.Add(1)
			chunk := fmt.Sprintf("Segment-%d unique narrative block %d. ", n, n*31)
			deltaJSON, _ := json.Marshal(chunk)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":null}]}\n\n", string(deltaJSON))
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"length\"}]}\n\n")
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
		res, err := env.Stream("write forever", func(*pyjson.Object) {})
		if err != nil {
			t.Fatalf("Stream failed: %v", err)
		}
		wantReqs := int64(MaxProseContinuations + 1)
		if got := reqCount.Load(); got != wantReqs {
			t.Fatalf("expected %d total requests (1 initial + %d continuations), got %d", wantReqs, MaxProseContinuations, got)
		}
		if !pyjson.Truthy(res.Value("answer_truncated")) {
			t.Fatalf("expected answer_truncated=true, got %v", res.Value("answer_truncated"))
		}
		if pyjson.Truthy(res.Value("repetition_guard")) {
			t.Fatalf("unexpected repetition_guard=true for distinct chunks")
		}
		msg := pyjson.Str(res.Value("message"))
		if !strings.Contains(msg, "Segment-13") || !strings.Contains(msg, "已自动停止续写") {
			t.Fatalf("unexpected capped stream message: %q", msg)
		}
	})

	t.Run("runDeepseek", func(t *testing.T) {
		s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()

		var reqCount atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			n := reqCount.Add(1)
			chunk := fmt.Sprintf("Block-%d distinct non-streaming output %d. ", n, n*29)
			resp := map[string]any{
				"choices": []any{
					map[string]any{
						"index":         0,
						"finish_reason": "length",
						"message": map[string]any{
							"role":    "assistant",
							"content": chunk,
						},
					},
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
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
		status := pyjson.NewObject("label", "DeepSeek", "mode", "deepseek")
		res, err := env.runDeepseek("write forever", status)
		if err != nil {
			t.Fatalf("runDeepseek failed: %v", err)
		}
		wantReqs := int64(MaxProseContinuations + 1)
		if got := reqCount.Load(); got != wantReqs {
			t.Fatalf("expected %d total requests (1 initial + %d continuations), got %d", wantReqs, MaxProseContinuations, got)
		}
		if !pyjson.Truthy(res.Value("answer_truncated")) {
			t.Fatalf("expected answer_truncated=true, got %v", res.Value("answer_truncated"))
		}
		if pyjson.Truthy(res.Value("repetition_guard")) {
			t.Fatalf("unexpected repetition_guard=true for distinct chunks")
		}
		msg := pyjson.Str(res.Value("message"))
		if !strings.Contains(msg, "Block-13") || !strings.Contains(msg, "已自动停止续写") {
			t.Fatalf("unexpected capped runDeepseek message: %q", msg)
		}
	})
}

func TestNormalLongMarkdownReportZeroFalsePositives(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var rb strings.Builder
	rb.WriteString("# Quarterly Engineering Audit Report\n\n")
	for sec := 1; sec <= 40; sec++ {
		fmt.Fprintf(&rb, "## Section %d: Subsystem Metric Review (%02d)\n\n", sec, sec)
		rb.WriteString("Summary paragraph for subsystem diagnostics, latency distribution, and error budgets.\n\n")
		rb.WriteString("| a | b |\n")
		rb.WriteString("| --- | --- |\n")
		for row := 1; row <= 5; row++ {
			fmt.Fprintf(&rb, "| metric_%d_%d | %.2f ms |\n", sec, row, float64(sec*10+row)/3.0)
		}
		rb.WriteString("\n---\n\n")
		fmt.Fprintf(&rb, "- Bullet point %d.1: verified database index scan plan for partition p_%d.\n", sec, sec)
		fmt.Fprintf(&rb, "- Bullet point %d.2: confirmed streaming heartbeat interval stays within proxy limits.\n\n", sec)
		rb.WriteString("```go\n")
		fmt.Fprintf(&rb, "func checkSubsystem%d(v int) bool {\n", sec)
		fmt.Fprintf(&rb, "\treturn v > %d && v < %d\n", sec, sec*100)
		rb.WriteString("}\n")
		rb.WriteString("```\n\n")
		rb.WriteString("---\n\n")
	}
	report := rb.String()
	if len(report) < 18_000 {
		t.Fatalf("expected ~20KB markdown report, got %d bytes", len(report))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		// Stream in 256-rune chunks.
		rs := []rune(report)
		for i := 0; i < len(rs); i += 256 {
			end := i + 256
			if end > len(rs) {
				end = len(rs)
			}
			deltaJSON, _ := json.Marshal(string(rs[i:end]))
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":null}]}\n\n", string(deltaJSON))
		}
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
	res, err := env.Stream("generate audit report", func(*pyjson.Object) {})
	if err != nil {
		t.Fatalf("Stream failed on normal markdown report: %v", err)
	}
	if pyjson.Truthy(res.Value("repetition_guard")) {
		t.Fatalf("false positive repetition_guard on normal markdown report")
	}
	if pyjson.Truthy(res.Value("answer_truncated")) {
		t.Fatalf("false positive answer_truncated on normal markdown report")
	}
	if got := pyjson.Str(res.Value("message")); got != report {
		t.Fatalf("markdown report altered: got %d bytes, want %d bytes", len(got), len(report))
	}
}

func TestEnvHistorySanitizesOversizedIncident331AndEnforcesTotalBudget(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	// 1. Seed older turns that will exceed MaxHistoryTotalRunes (180K) when combined.
	for i := 0; i < 14; i++ {
		if _, err := s.AddChat(ctx, "user", fmt.Sprintf("old-question-%d", i), nil, nil, "alice"); err != nil {
			t.Fatal(err)
		}
		// Non-repeating 20,000-rune message (> MaxHistoryMsgRunes=16,000).
		var big strings.Builder
		for j := 0; big.Len() < 20_000; j++ {
			fmt.Fprintf(&big, "turn%d-item%04d-data ", i, j)
		}
		bigText := string([]rune(big.String())[:20_000])
		if _, err := s.AddChat(ctx, "assistant", bigText, nil, nil, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	// 2. Seed a 444,038-char #331-style repeating assistant message.
	dirty331 := buildIncident331Text(444_038)
	if got := utf8.RuneCountInString(dirty331); got != 444_038 {
		t.Fatalf("expected 444038 runes, got %d", got)
	}
	if _, err := s.AddChat(ctx, "user", "incident-trigger", nil, nil, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddChat(ctx, "assistant", dirty331, nil, nil, "alice"); err != nil {
		t.Fatal(err)
	}
	// 3. Seed newest intact turn.
	if _, err := s.AddChat(ctx, "user", "recent-question", nil, nil, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddChat(ctx, "assistant", "recent-answer-kept-intact", nil, nil, "alice"); err != nil {
		t.Fatal(err)
	}

	user := "alice"
	env := &Env{
		Ctx:         ctx,
		Store:       s,
		Actor:       "alice",
		HistoryUser: &user,
		ProjectName: "Demo",
	}
	msgs, err := env.history("final-current-question", false)
	if err != nil {
		t.Fatalf("env.history failed: %v", err)
	}
	if len(msgs) < 5 {
		t.Fatalf("expected system + newest history + current question, got %d messages", len(msgs))
	}

	totalRunes := 0
	foundRecent := false
	found331 := false
	foundTruncatedMarker := false
	for i := 1; i < len(msgs); i++ {
		o := msgs[i].(*pyjson.Object)
		content := pyjson.Str(o.Value("content"))
		n := utf8.RuneCountInString(content)
		if n > MaxHistoryMsgRunes {
			t.Fatalf("message %d exceeded MaxHistoryMsgRunes (%d): got %d runes", i, MaxHistoryMsgRunes, n)
		}
		totalRunes += n
		if content == "recent-answer-kept-intact" {
			foundRecent = true
		}
		if strings.Contains(content, "后台任务记录已清理") {
			found331 = true
			if n >= 2000 {
				t.Fatalf("expected #331 history message collapsed tightly, got %d runes", n)
			}
		}
		if strings.Contains(content, "[历史消息过长已截断，原长 20000 字符]") {
			foundTruncatedMarker = true
		}
	}
	if totalRunes > MaxHistoryTotalRunes {
		t.Fatalf("total history runes %d exceeded MaxHistoryTotalRunes %d", totalRunes, MaxHistoryTotalRunes)
	}
	if !foundRecent {
		t.Fatalf("newest history message was dropped")
	}
	if !found331 {
		t.Fatalf("sanitized #331 message missing from newest history")
	}
	if !foundTruncatedMarker {
		t.Fatalf("expected head+tail truncation marker for oversized 20K history message")
	}
	last := msgs[len(msgs)-1].(*pyjson.Object)
	if last.Value("role") != "user" || pyjson.Str(last.Value("content")) != "final-current-question" {
		t.Fatalf("expected current user turn preserved at end, got %v", last)
	}
}

func TestStreamAnswerLengthExceededCap(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 400; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			// ~250 distinct runes per chunk -> 400 chunks = ~100K runes (> 64K cap).
			var b strings.Builder
			for j := 0; j < 10; j++ {
				fmt.Fprintf(&b, "Line-%04d-%02d: payload-%d.\n", i, j, i*100+j)
			}
			deltaJSON, _ := json.Marshal(b.String())
			if _, err := fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":null}]}\n\n", string(deltaJSON)); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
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
	var evCount int
	var totalRunes int
	res, err := env.Stream("dump huge report", func(ev *pyjson.Object) {
		evCount++
		if ev.Value("type") == "content" {
			totalRunes += utf8.RuneCountInString(pyjson.Str(ev.Value("text")))
		}
	})
	if err != nil {
		t.Fatalf("Stream failed on length cap (evCount=%d totalRunes=%d): %v", evCount, totalRunes, err)
	}
	if !pyjson.Truthy(res.Value("answer_truncated")) {
		t.Fatalf("expected answer_truncated=true, got %v", res.Value("answer_truncated"))
	}
	msg := pyjson.Str(res.Value("message"))
	if n := utf8.RuneCountInString(msg); n > MaxAssistantAnswerRunes {
		t.Fatalf("expected capped message <= %d runes, got %d", MaxAssistantAnswerRunes, n)
	}
	if !strings.Contains(msg, "已自动截断") {
		t.Fatalf("expected length cap notice in final message")
	}
}

func TestStreamDistinctToolRoundsWithSameTransitionProseNoFalsePositive(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var reqCount atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		n := reqCount.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n <= 8 {
			proseJSON, _ := json.Marshal("我继续查询下一项项目状态信息。")
			argsJSON, _ := json.Marshal(fmt.Sprintf(`{"query":"q-%d"}`, n))
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":null}]}\n\n", string(proseJSON))
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call-%d\",\"type\":\"function\",\"function\":{\"name\":\"search_units\",\"arguments\":%s}}]},\"finish_reason\":null}]}\n\n", n, string(argsJSON))
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"All 8 checks completed.\"},\"finish_reason\":null}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		}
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
	res, err := env.Stream("run 8 distinct searches", func(*pyjson.Object) {})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if pyjson.Truthy(res.Value("repetition_guard")) {
		t.Fatalf("false positive repetition_guard across distinct tool rounds")
	}
	if got := reqCount.Load(); got != 9 {
		t.Fatalf("expected 9 requests (8 tool rounds + 1 final), got %d", got)
	}
	if !strings.Contains(pyjson.Str(res.Value("message")), "All 8 checks completed.") {
		t.Fatalf("missing final answer: %q", pyjson.Str(res.Value("message")))
	}
}

func TestEnvHistoryPreservesEmptyTextTurnForImageAttachments(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	if _, err := s.AddChat(ctx, "user", "earlier question", nil, nil, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddChat(ctx, "assistant", "earlier answer", nil, nil, "alice"); err != nil {
		t.Fatal(err)
	}

	user := "alice"
	env := &Env{
		Ctx:         ctx,
		Store:       s,
		Actor:       "alice",
		HistoryUser: &user,
		ProjectName: "Demo",
		Attachments: []Attachment{{Name: "shot.png", MIME: "image/png", Kind: "image", Size: 2, DataBase64: "AA=="}},
	}
	msgs, err := env.history("", false)
	if err != nil {
		t.Fatalf("env.history failed: %v", err)
	}
	if len(msgs) != 4 {
		t.Fatalf("expected system + 2 history + 1 image-only user turn (4 total), got %d", len(msgs))
	}
	earlier := msgs[1].(*pyjson.Object)
	if pyjson.Str(earlier.Value("content")) != "earlier question" {
		t.Fatalf("earlier user turn overwritten: %v", earlier.Value("content"))
	}
	last := msgs[3].(*pyjson.Object)
	if last.Value("role") != "user" {
		t.Fatalf("expected last turn role=user, got %v", last.Value("role"))
	}
	if parts, ok := last.Value("content").([]any); !ok || len(parts) == 0 {
		t.Fatalf("expected multimodal attachment content on last user turn, got %T", last.Value("content"))
	}
}
