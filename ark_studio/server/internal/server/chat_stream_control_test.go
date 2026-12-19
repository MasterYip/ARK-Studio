// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// T-0397: Unlimited Assistant stream duration (no 30s RequestTimeout leak on
// final AddChat or keepalive pings), user Stop (POST /api/chat/stop preserving
// partial progress), and mid-turn Steer (POST /api/chat/steer injecting follow-up
// guidance into the next model round).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	chatapi "arkstudio/go/internal/api/chat"
	"arkstudio/go/internal/auth"
)

func sseWrite(w http.ResponseWriter, fl http.Flusher, payload any) {
	b, _ := json.Marshal(payload)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	if fl != nil {
		fl.Flush()
	}
}

func sseDelta(w http.ResponseWriter, fl http.Flusher, delta map[string]any, finish string) {
	choice := map[string]any{"index": 0, "delta": delta}
	if finish != "" {
		choice["finish_reason"] = finish
	}
	sseWrite(w, fl, map[string]any{"choices": []any{choice}})
}

func newShortTimeoutChatApp(t *testing.T, timeout time.Duration, modelURL string) *App {
	t.Helper()
	isolateTestEnv(t)
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	t.Setenv("ARK_CHAT_MODE", "")
	t.Setenv("ARK_DSH_COMMAND", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("ARK_DEEPSEEK_API_KEY", "")
	root := t.TempDir()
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
	if r := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "StreamControl"}, nil); r.code != 200 {
		t.Fatalf("create project: %d %s", r.code, r.raw)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/assistant/config", map[string]any{
		"base_url": modelURL, "api_key": "test-key", "model": "deepseek-chat",
	}, nil), "assistant config")
	if timeout > 0 {
		app.Cfg.RequestTimeout = timeout
	}
	return app
}

func startChatTestServer(t *testing.T, app *App) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	app.Bind("127.0.0.1", srv.Listener.Addr().(*net.TCPAddr).Port)
	return srv
}

func postChatJSON(t *testing.T, srvURL, path, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srvURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new req %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", srvURL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	return resp
}

func TestChatStreamOutlivesRequestTimeout(t *testing.T) {
	var mu sync.Mutex
	round := 0
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		mu.Lock()
		round++
		cur := round
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		// Sleep longer than App.Cfg.RequestTimeout (100ms) across rounds!
		time.Sleep(160 * time.Millisecond)
		if cur == 1 {
			sseDelta(w, fl, map[string]any{"content": "Checking project..."}, "")
			sseDelta(w, fl, map[string]any{"tool_calls": []any{
				map[string]any{"index": 0, "id": "call_1", "type": "function",
					"function": map[string]any{"name": "list_units", "arguments": `{}`}},
			}}, "tool_calls")
		} else {
			sseDelta(w, fl, map[string]any{"content": "All done after long run!"}, "stop")
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 120*time.Millisecond, model.URL)
	srv := startChatTestServer(t, app)

	resp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Run long workflow"}`)
	defer resp.Body.Close()

	var events []map[string]any
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("bad ndjson %q: %v", line, err)
		}
		events = append(events, ev)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan stream: %v", err)
	}
	var gotDone bool
	for _, ev := range events {
		if ev["type"] == "error" {
			t.Fatalf("unexpected stream error (30s RequestTimeout leaked!): %v", ev)
		}
		if ev["type"] == "done" {
			gotDone = true
			asst, _ := ev["assistant"].(map[string]any)
			content, _ := asst["content"].(string)
			if !strings.Contains(content, "All done after long run!") {
				t.Fatalf("unexpected final assistant content: %q", content)
			}
		}
	}
	if !gotDone {
		t.Fatalf("expected done event, got: %v", events)
	}
	// Restore normal timeout before querying GET /api/chat under -race.
	app.Cfg.RequestTimeout = 10 * time.Second
	// Verify assistant reply was persisted to SQLite (not lost to context deadline exceeded).
	hist := mustOK(t, gpuCall(t, app, "GET", "/api/chat?limit=20", nil, nil), "chat history")
	msgs, _ := hist.body["messages"].([]any)
	found := false
	for _, m := range msgs {
		mo := m.(map[string]any)
		if mo["role"] == "assistant" && strings.Contains(fmt.Sprint(mo["content"]), "All done after long run!") {
			found = true
		}
	}
	if !found {
		t.Fatalf("persisted assistant reply missing from /api/chat: %v", msgs)
	}
}

func TestChatStreamUserStopPreservesPartialProgress(t *testing.T) {
	round2Started := make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		hasTool := false
		for _, m := range body.Messages {
			if m["role"] == "tool" {
				hasTool = true
			}
		}
		if !hasTool {
			sseDelta(w, fl, map[string]any{"content": "Partial answer before stop."}, "")
			sseDelta(w, fl, map[string]any{"tool_calls": []any{
				map[string]any{"index": 0, "id": "call_stop_1", "type": "function",
					"function": map[string]any{"name": "list_units", "arguments": `{}`}},
			}}, "tool_calls")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if fl != nil {
				fl.Flush()
			}
			return
		}
		close(round2Started)
		// Wait until cancelled by POST /api/chat/stop.
		<-r.Context().Done()
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 5*time.Second, model.URL)
	srv := startChatTestServer(t, app)

	resp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Do multi-step work"}`)
	defer resp.Body.Close()

	streamIDCh := make(chan string, 1)
	doneEvCh := make(chan map[string]any, 1)
	errEvCh := make(chan map[string]any, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			var ev map[string]any
			if json.Unmarshal([]byte(sc.Text()), &ev) != nil {
				continue
			}
			switch ev["type"] {
			case "stream_start":
				if id, _ := ev["stream_id"].(string); id != "" {
					select {
					case streamIDCh <- id:
					default:
					}
				}
			case "done":
				doneEvCh <- ev
			case "error":
				errEvCh <- ev
			}
		}
	}()

	var streamID string
	select {
	case streamID = <-streamIDCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for stream_start")
	}
	select {
	case <-round2Started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for round 2")
	}

	stopResp := postChatJSON(t, srv.URL, chatapi.ChatStopPath, fmt.Sprintf(`{"stream_id":%q}`, streamID))
	defer stopResp.Body.Close()
	var stopBody map[string]any
	_ = json.NewDecoder(stopResp.Body).Decode(&stopBody)
	if stopBody["stopped"] != true {
		t.Fatalf("expected stopped=true, got %v", stopBody)
	}

	select {
	case ev := <-errEvCh:
		t.Fatalf("expected clean interrupted done event, got error: %v", ev)
	case ev := <-doneEvCh:
		if ev["interrupted"] != true {
			t.Fatalf("expected interrupted=true on done event, got %v", ev)
		}
		asst, _ := ev["assistant"].(map[string]any)
		if !strings.Contains(fmt.Sprint(asst["content"]), "Partial answer before stop.") {
			t.Fatalf("partial content not preserved: %v", asst)
		}
		meta, _ := asst["meta"].(map[string]any)
		if meta["interrupted"] != true {
			t.Fatalf("expected persisted meta.interrupted=true, got %v", meta)
		}
		tools, _ := asst["tools"].([]any)
		if len(tools) != 1 {
			t.Fatalf("expected 1 completed tool preserved, got %d", len(tools))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for interrupted done event")
	}
}

func TestChatStreamMidTurnSteerPivotsNextRound(t *testing.T) {
	round1ToolsEmitted := make(chan struct{})
	steerSent := make(chan struct{})
	var mu sync.Mutex
	var round2Messages []map[string]any
	round := 0

	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		round++
		cur := round
		if cur == 2 {
			round2Messages = body.Messages
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		if cur == 1 {
			sseDelta(w, fl, map[string]any{"content": "Starting initial plan..."}, "")
			sseDelta(w, fl, map[string]any{"tool_calls": []any{
				map[string]any{"index": 0, "id": "call_s1", "type": "function",
					"function": map[string]any{"name": "list_units", "arguments": `{}`}},
			}}, "tool_calls")
			close(round1ToolsEmitted)
			// Hold briefly until steer arrives before finishing round 1 stream so steer is queued before round 2.
			select {
			case <-steerSent:
			case <-time.After(2 * time.Second):
			}
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if fl != nil {
				fl.Flush()
			}
			return
		}
		sseDelta(w, fl, map[string]any{"content": "Pivoted per your steer!"}, "stop")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 5*time.Second, model.URL)
	srv := startChatTestServer(t, app)

	resp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Initial task"}`)
	defer resp.Body.Close()

	streamIDCh := make(chan string, 1)
	eventsCh := make(chan []map[string]any, 1)
	go func() {
		var all []map[string]any
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			var ev map[string]any
			if json.Unmarshal([]byte(sc.Text()), &ev) != nil {
				continue
			}
			all = append(all, ev)
			if ev["type"] == "stream_start" {
				if id, _ := ev["stream_id"].(string); id != "" {
					select {
					case streamIDCh <- id:
					default:
					}
				}
			}
		}
		eventsCh <- all
	}()

	var streamID string
	select {
	case streamID = <-streamIDCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for stream_start")
	}
	select {
	case <-round1ToolsEmitted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for round 1")
	}

	steerPayload := fmt.Sprintf(`{"stream_id":%q,"message":"Switch focus to T-0001 instead"}`, streamID)
	steerResp := postChatJSON(t, srv.URL, chatapi.ChatSteerPath, steerPayload)
	defer steerResp.Body.Close()
	var steerBody map[string]any
	_ = json.NewDecoder(steerResp.Body).Decode(&steerBody)
	if steerBody["steered"] != true {
		t.Fatalf("expected steered=true, got %v", steerBody)
	}
	close(steerSent)

	var events []map[string]any
	select {
	case events = <-eventsCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for stream completion")
	}

	var sawQueued, sawApplied, sawDone bool
	for _, ev := range events {
		switch ev["type"] {
		case "error":
			t.Fatalf("unexpected error: %v", ev)
		case "steer_queued":
			sawQueued = true
		case "steer_applied":
			sawApplied = true
		case "done":
			sawDone = true
		}
	}
	if !sawQueued || !sawApplied || !sawDone {
		t.Fatalf("expected steer_queued, steer_applied, done; got queued=%v applied=%v done=%v", sawQueued, sawApplied, sawDone)
	}

	mu.Lock()
	msgs := round2Messages
	mu.Unlock()
	foundSteerInPrompt := false
	for _, m := range msgs {
		if m["role"] == "user" && strings.Contains(fmt.Sprint(m["content"]), "Switch focus to T-0001 instead") {
			foundSteerInPrompt = true
		}
	}
	if !foundSteerInPrompt {
		t.Fatalf("round 2 prompt missing user steer message: %v", msgs)
	}
}

func TestChatControlGoOnlyRoutesListed(t *testing.T) {
	want := map[string]bool{
		"goonly:exact:" + chatapi.ChatStopPath:  false,
		"goonly:exact:" + chatapi.ChatSteerPath: false,
	}
	for _, r := range GoOnlyRoutes {
		if _, ok := want[r.ID]; ok {
			want[r.ID] = true
		}
	}
	for id, found := range want {
		if !found {
			t.Fatalf("%s missing from GoOnlyRoutes", id)
		}
	}
}

// TestChatStreamDetachedSurvivesDisconnectAndReattach verifies that leaving the
// Assistant panel (closing the HTTP stream connection) does NOT cancel the model
// run; the user can discover active_run on GET /api/chat and re-attach live via
// GET /api/chat/stream (T-0415).
func TestChatStreamDetachedSurvivesDisconnectAndReattach(t *testing.T) {
	part1Emitted := make(chan struct{})
	releaseFinish := make(chan struct{})

	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		sseDelta(w, fl, map[string]any{"content": "Working detached... "}, "")
		close(part1Emitted)
		select {
		case <-releaseFinish:
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
			return
		}
		sseDelta(w, fl, map[string]any{"content": "Completed after disconnect!"}, "stop")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 5*time.Second, model.URL)
	srv := startChatTestServer(t, app)

	reqCtx, cancelReq := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(reqCtx, "POST", srv.URL+"/api/chat/stream", strings.NewReader(`{"message":"Run in background"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	streamID := ""
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		var ev map[string]any
		if json.Unmarshal([]byte(sc.Text()), &ev) != nil {
			continue
		}
		if ev["type"] == "stream_start" {
			streamID, _ = ev["stream_id"].(string)
		}
		if ev["type"] == "content" {
			break
		}
	}
	<-part1Emitted
	cancelReq()
	resp.Body.Close()

	if streamID == "" {
		t.Fatal("missing stream_id before disconnect")
	}

	hist := mustOK(t, gpuCall(t, app, "GET", "/api/chat?limit=20", nil, nil), "chat active_run")
	activeRun, _ := hist.body["active_run"].(map[string]any)
	if activeRun == nil || activeRun["stream_id"] != streamID {
		t.Fatalf("expected active_run=%q after disconnect, got %v", streamID, activeRun)
	}

	attachResp, err := http.Get(srv.URL + "/api/chat/stream?stream_id=" + streamID)
	if err != nil {
		t.Fatal(err)
	}
	defer attachResp.Body.Close()
	close(releaseFinish)

	var combined strings.Builder
	sawDone := false
	asc := bufio.NewScanner(attachResp.Body)
	for asc.Scan() {
		var ev map[string]any
		if json.Unmarshal([]byte(asc.Text()), &ev) != nil {
			continue
		}
		if ev["type"] == "content" {
			if txt, ok := ev["text"].(string); ok {
				combined.WriteString(txt)
			}
		}
		if ev["type"] == "done" {
			sawDone = true
		}
	}
	if !sawDone || !strings.Contains(combined.String(), "Completed after disconnect!") {
		t.Fatalf("reattach missed replay/completion: sawDone=%v text=%q", sawDone, combined.String())
	}

	hist2 := mustOK(t, gpuCall(t, app, "GET", "/api/chat?limit=20", nil, nil), "chat history after detached done")
	msgs, _ := hist2.body["messages"].([]any)
	found := false
	for _, raw := range msgs {
		if m, _ := raw.(map[string]any); m["role"] == "assistant" && strings.Contains(fmt.Sprint(m["content"]), "Completed after disconnect!") {
			found = true
		}
	}
	if !found {
		t.Fatalf("detached reply not persisted in /api/chat: %v", msgs)
	}
}

// TestChatStreamSteerSupportsImageAttachments verifies POST /api/chat/steer
// forwards multimodal image_url content to the next model round and persists
// attachment metadata on the steered user message (T-0415).
func TestChatStreamSteerSupportsImageAttachments(t *testing.T) {
	var round atomic.Int32
	round1Ready := make(chan struct{})
	steerDone := make(chan struct{})
	var mu sync.Mutex
	var round2Messages []map[string]any

	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2ZkAAAAASUVORK5CYII="

	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody map[string]any
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		cur := round.Add(1)
		if cur == 2 {
			mu.Lock()
			if list, ok := reqBody["messages"].([]any); ok {
				for _, raw := range list {
					if m, ok := raw.(map[string]any); ok {
						round2Messages = append(round2Messages, m)
					}
				}
			}
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		if cur == 1 {
			sseDelta(w, fl, map[string]any{"tool_calls": []any{
				map[string]any{"index": 0, "id": "call_img1", "type": "function",
					"function": map[string]any{"name": "list_units", "arguments": `{}`}},
			}}, "tool_calls")
			close(round1Ready)
			select {
			case <-steerDone:
			case <-time.After(3 * time.Second):
			}
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if fl != nil {
				fl.Flush()
			}
			return
		}
		sseDelta(w, fl, map[string]any{"content": "Analyzed steered screenshot!"}, "stop")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 5*time.Second, model.URL)
	srv := startChatTestServer(t, app)

	resp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Inspect layout"}`)
	defer resp.Body.Close()

	streamIDCh := make(chan string, 1)
	doneCh := make(chan bool, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		gotDone := false
		for sc.Scan() {
			var ev map[string]any
			if json.Unmarshal([]byte(sc.Text()), &ev) != nil {
				continue
			}
			if ev["type"] == "stream_start" {
				if id, _ := ev["stream_id"].(string); id != "" {
					select {
					case streamIDCh <- id:
					default:
					}
				}
			}
			if ev["type"] == "done" {
				gotDone = true
			}
		}
		doneCh <- gotDone
	}()

	var streamID string
	select {
	case streamID = <-streamIDCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for stream_start")
	}
	<-round1Ready

	steerPayload := fmt.Sprintf(`{"stream_id":%q,"message":"Look at this screenshot","attachments":[{"name":"shot.png","mime":"image/png","data_base64":%q}]}`, streamID, pngB64)
	steerResp := postChatJSON(t, srv.URL, chatapi.ChatSteerPath, steerPayload)
	defer steerResp.Body.Close()
	var steerBody map[string]any
	_ = json.NewDecoder(steerResp.Body).Decode(&steerBody)
	if steerBody["steered"] != true {
		t.Fatalf("expected steered=true for image steer, got %v", steerBody)
	}
	close(steerDone)

	if ok := <-doneCh; !ok {
		t.Fatal("stream did not emit done")
	}

	mu.Lock()
	msgs := round2Messages
	mu.Unlock()
	foundImagePart := false
	for _, m := range msgs {
		if m["role"] == "user" {
			if parts, ok := m["content"].([]any); ok {
				for _, p := range parts {
					if pm, _ := p.(map[string]any); pm["type"] == "image_url" {
						foundImagePart = true
					}
				}
			}
		}
	}
	if !foundImagePart {
		t.Fatalf("expected multimodal image_url part in round 2 steer message, got %v", msgs)
	}
}

// TestChatUnifiedUserSessionAcrossProjectsAndEphemeralExclusion verifies that
// each user has one unified Assistant conversation across projects while
// ephemeral AI Search calls never read or pollute the conversation (T-0415).
func TestChatUnifiedUserSessionAcrossProjectsAndEphemeralExclusion(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		sseDelta(w, fl, map[string]any{"content": "Unified reply"}, "stop")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 5*time.Second, model.URL)
	p2Res := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "Second Project"}, nil), "create second project")
	p2ID := p2Res.body["summary"].(map[string]any)["id"].(string)

	srv := startChatTestServer(t, app)
	resp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Hello unified assistant"}`)
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	ephResp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Ephemeral AI search query","ephemeral":true}`)
	_, _ = io.ReadAll(ephResp.Body)
	ephResp.Body.Close()

	histP2 := mustOK(t, gpuCall(t, app, "GET", "/api/chat?limit=20", nil, map[string]string{"X-ARK-Project": p2ID}), "chat history on project 2")
	msgs, _ := histP2.body["messages"].([]any)
	sawUnified, sawEphemeral := false, false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		txt := fmt.Sprint(m["content"])
		if strings.Contains(txt, "Hello unified assistant") {
			sawUnified = true
		}
		if strings.Contains(txt, "Ephemeral AI search query") {
			sawEphemeral = true
		}
	}
	if !sawUnified {
		t.Fatalf("expected unified user chat history on project 2, got %v", msgs)
	}
	if sawEphemeral {
		t.Fatalf("ephemeral AI search leaked into unified chat history: %v", msgs)
	}
}

// TestChatStreamDetachedAuthMultiProjectToolsSurviveDisconnect reproduces the
// T-0432 auth-mode bug: in auth mode with multiple projects, disconnecting the
// original POST /api/chat/stream HTTP request MUST NOT cancel subsequent tool
// calls (which check Org permissions via assistantScope / assistantSessionBridge)
// or falsely persist meta.interrupted=true ("已停止输出"), and persisted tools_json
// MUST preserve structured tool records instead of empty `{}` objects.
func TestChatStreamDetachedAuthMultiProjectToolsSurviveDisconnect(t *testing.T) {
	firstRoundHit := make(chan struct{})
	clientDisconnected := make(chan struct{})
	var round atomic.Int32

	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := round.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		switch n {
		case 1:
			close(firstRoundHit)
			select {
			case <-clientDisconnected:
			case <-time.After(5 * time.Second):
				t.Error("timed out waiting for HTTP client disconnect")
				return
			}
			// After the original HTTP request is canceled, invoke multiple
			// Scope- and SessionBridge-backed tools that query org.sqlite3.
			sseDelta(w, fl, map[string]any{
				"tool_calls": []any{
					map[string]any{
						"index": 0, "id": "call_1", "type": "function",
						"function": map[string]any{"name": "list_projects", "arguments": `{}`},
					},
					map[string]any{
						"index": 1, "id": "call_2", "type": "function",
						"function": map[string]any{"name": "get_context", "arguments": `{}`},
					},
					map[string]any{
						"index": 2, "id": "call_3", "type": "function",
						"function": map[string]any{"name": "list_agent_sessions", "arguments": `{}`},
					},
				},
			}, "tool_calls")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			sseDelta(w, fl, map[string]any{"content": "All post-disconnect tools succeeded!"}, "stop")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		}
		if fl != nil {
			fl.Flush()
		}
	}))
	defer model.Close()

	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	t.Setenv("ARK_CHAT_MODE", "")
	t.Setenv("ARK_DSH_COMMAND", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("ARK_DEEPSEEK_API_KEY", "")

	root := t.TempDir()
	hash, err := auth.HashPassword("secret-pass-1234", 1000)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := auth.NewManager("alice", hash, auth.SessionTTLDefault)
	if err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		NoDemo:       true,
		SessionsRoot: filepath.Join(root, "sessions"),
	}, mgr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	srv := startChatTestServer(t, app)

	cookieHeader := sessionCookie(app, "alice")["Cookie"]
	authDo := func(method, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Cookie", cookieHeader)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// Create two projects and configure Assistant API.
	for _, name := range []string{"ProjA", "ProjB"} {
		r := authDo("POST", "/api/projects", fmt.Sprintf(`{"name":%q}`, name))
		raw, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatalf("create %s: %d %s", name, r.StatusCode, raw)
		}
	}
	cfgResp := authDo("POST", "/api/assistant/config", fmt.Sprintf(`{"base_url":%q,"api_key":"test-key","model":"deepseek-chat"}`, model.URL))
	cfgRaw, _ := io.ReadAll(cfgResp.Body)
	cfgResp.Body.Close()
	if cfgResp.StatusCode != 200 {
		t.Fatalf("assistant config: %d %s", cfgResp.StatusCode, cfgRaw)
	}
	app.Cfg.RequestTimeout = 2 * time.Second

	// Start POST /api/chat/stream, read stream_start, then abruptly cancel the
	// HTTP request while the model is about to invoke Org-backed tools.
	reqCtx, cancelReq := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(reqCtx, "POST", srv.URL+"/api/chat/stream", strings.NewReader(`{"message":"Inspect both projects"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookieHeader)
	streamResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(streamResp.Body)
	streamID := ""
	for sc.Scan() {
		var ev map[string]any
		if json.Unmarshal([]byte(sc.Text()), &ev) == nil && ev["type"] == "stream_start" {
			streamID, _ = ev["stream_id"].(string)
			break
		}
	}
	if streamID == "" {
		t.Fatal("missing stream_id")
	}
	<-firstRoundHit
	cancelReq()
	streamResp.Body.Close()
	// Give the server HTTP handler a moment to observe client disconnect.
	time.Sleep(80 * time.Millisecond)
	close(clientDisconnected)

	// Reattach via GET /api/chat/stream and wait for completion.
	attachResp := authDo("GET", "/api/chat/stream?stream_id="+streamID, "")
	defer attachResp.Body.Close()
	asc := bufio.NewScanner(attachResp.Body)
	sawDone := false
	for asc.Scan() {
		var ev map[string]any
		if json.Unmarshal([]byte(asc.Text()), &ev) == nil && ev["type"] == "done" {
			sawDone = true
			if ev["interrupted"] == true {
				t.Fatalf("detached run was falsely interrupted after HTTP disconnect: %v", ev)
			}
		}
	}
	if !sawDone {
		// In case the run finished just before attach, fall through to history check.
	}

	// Verify persisted unified chat history in org.sqlite3:
	// 1) assistant message has full answer & interrupted != true
	// 2) tools array has all 3 structured tool objects (NOT `{}`!)
	deadline := time.Now().Add(4 * time.Second)
	for {
		hr := authDo("GET", "/api/chat?limit=20", "")
		var body map[string]any
		_ = json.NewDecoder(hr.Body).Decode(&body)
		hr.Body.Close()
		msgs, _ := body["messages"].([]any)
		for _, raw := range msgs {
			m, _ := raw.(map[string]any)
			if m["role"] != "assistant" {
				continue
			}
			meta, _ := m["meta"].(map[string]any)
			if meta["interrupted"] == true {
				t.Fatalf("persisted assistant message was falsely marked interrupted=true: %v", m)
			}
			if !strings.Contains(fmt.Sprint(m["content"]), "All post-disconnect tools succeeded!") {
				t.Fatalf("unexpected assistant content: %q", m["content"])
			}
			tools, _ := m["tools"].([]any)
			if len(tools) != 3 {
				t.Fatalf("expected 3 persisted tools, got %d: %v", len(tools), tools)
			}
			for i, tr := range tools {
				to, ok := tr.(map[string]any)
				if !ok || fmt.Sprint(to["name"]) == "" || to["ok"] != true {
					t.Fatalf("tool[%d] was not serialized properly (empty {} bug?): %v", i, tr)
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for detached assistant message; got %v", msgs)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestChatStreamAPIErrorsArePersistedAndEmittedWithPartialProgress verifies that
// upstream API failures (e.g. HTTP 429 / 502 / timeout) emit a stream error
// event with the persisted assistant message (meta.error) and keep any partial
// tool steps so errors remain visible in the Assistant window across reloads (T-0439).
func TestChatStreamAPIErrorsArePersistedAndEmittedWithPartialProgress(t *testing.T) {
	var round atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := round.Add(1)
		switch n {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			sseDelta(w, fl, map[string]any{
				"tool_calls": []any{
					map[string]any{
						"index": 0, "id": "call_err_1", "type": "function",
						"function": map[string]any{"name": "get_context", "arguments": `{}`},
					},
				},
			}, "tool_calls")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if fl != nil {
				fl.Flush()
			}
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			sseDelta(w, fl, map[string]any{"content": "Recovered on next turn."}, "stop")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if fl != nil {
				fl.Flush()
			}
		}
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 5*time.Second, model.URL)
	srv := startChatTestServer(t, app)

	resp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Trigger API error"}`)
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	var errEvent map[string]any
	for sc.Scan() {
		var ev map[string]any
		if json.Unmarshal([]byte(sc.Text()), &ev) == nil && ev["type"] == "error" {
			errEvent = ev
		}
	}
	if errEvent == nil {
		t.Fatal("expected stream error event on upstream HTTP 429")
	}
	if !strings.Contains(fmt.Sprint(errEvent["message"]), "HTTP 429") {
		t.Fatalf("expected HTTP 429 in error event message, got %v", errEvent["message"])
	}
	evAssistant, _ := errEvent["assistant"].(map[string]any)
	if evAssistant == nil {
		t.Fatalf("expected persisted assistant message on error event, got %v", errEvent)
	}
	if evMeta, _ := evAssistant["meta"].(map[string]any); !strings.Contains(fmt.Sprint(evMeta["error"]), "HTTP 429") {
		t.Fatalf("expected meta.error on error event assistant, got %v", evMeta)
	}

	// Reload /api/chat and verify the API error and partial tool step remain persisted.
	hist := mustOK(t, gpuCall(t, app, "GET", "/api/chat?limit=20", nil, nil), "chat history after api error")
	msgs, _ := hist.body["messages"].([]any)
	foundErr := false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m["role"] != "assistant" {
			continue
		}
		meta, _ := m["meta"].(map[string]any)
		if strings.Contains(fmt.Sprint(meta["error"]), "HTTP 429") {
			foundErr = true
			if tools, _ := m["tools"].([]any); len(tools) != 1 {
				t.Fatalf("expected 1 preserved partial tool step on error message, got %v", tools)
			}
		}
	}
	if !foundErr {
		t.Fatalf("expected persisted assistant error message in /api/chat, got %v", msgs)
	}

	// Next turn still works cleanly without history corruption.
	resp2 := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Try again"}`)
	raw2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if !strings.Contains(string(raw2), "Recovered on next turn.") {
		t.Fatalf("expected recovery on next turn, got %s", raw2)
	}
}
