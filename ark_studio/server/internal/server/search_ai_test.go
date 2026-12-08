// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestSearchUnitsAndNodesHTTPMultiTermFuzzy(t *testing.T) {
	app := newShortTimeoutChatApp(t, 0, "http://127.0.0.1:1")

	u1 := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "task",
		"title": "配置控制台",
		"body":  "使用 DeepSeek API 进行快速问答",
		"tags":  []any{"ai"},
	}, nil), "create u1").body["unit"].(map[string]any)["uid"].(string)

	u2 := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "note",
		"title": "DeepSeek 性能说明",
		"body":  "仅包含单个词",
	}, nil), "create u2").body["unit"].(map[string]any)["uid"].(string)

	mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "task",
		"title": "无关任务",
		"body":  "不包含关键词",
	}, nil), "create unrelated")

	// GET /api/units?q=控制台+deepseek
	q := url.QueryEscape("控制台 deepseek")
	res := mustOK(t, gpuCall(t, app, "GET", "/api/units?q="+q, nil, nil), "search units")
	items := res.body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 units (2/2 + 1/2 fallback), got %d: %s", len(items), res.raw)
	}
	if items[0].(map[string]any)["uid"] != u1 || items[1].(map[string]any)["uid"] != u2 {
		t.Fatalf("expected [%s, %s], got [%v, %v]", u1, u2, items[0].(map[string]any)["uid"], items[1].(map[string]any)["uid"])
	}

	// GET /api/search/nodes?q=控制台+deepseek
	nres := mustOK(t, gpuCall(t, app, "GET", "/api/search/nodes?q="+q, nil, nil), "search nodes")
	nodes := nres.body["nodes"].([]any)
	if len(nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d: %s", len(nodes), nres.raw)
	}
	if nodes[0].(map[string]any)["uid"] != u1 || nodes[1].(map[string]any)["uid"] != u2 {
		t.Fatalf("expected node order [%s, %s], got [%v, %v]", u1, u2, nodes[0].(map[string]any)["uid"], nodes[1].(map[string]any)["uid"])
	}
}

func TestAIChatStreamSearchModeHTTP(t *testing.T) {
	var mu sync.Mutex
	var captured []map[string]any
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		mu.Lock()
		captured = append(captured, payload)
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		sseDelta(w, fl, map[string]any{"content": "即时搜索结果：[T-0001]。"}, "stop")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer model.Close()

	app := newShortTimeoutChatApp(t, 0, model.URL)
	srv := startChatTestServer(t, app)

	u1 := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "task",
		"title": "控制台接入指南",
		"body":  "配置 DeepSeek API 密钥与流式模式",
	}, nil), "create u1").body["unit"].(map[string]any)["uid"].(string)

	// 1. POST /api/chat/stream with mode: "search" + raw query alongside wrapped prompt (even without explicit ephemeral: true).
	resp := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"请作为 AI 搜索助手，结合 ARK 工作台中的相关节点与进展，简明分点回答：「控制台 deepseek」，引用节点请标注编号（如 T-xxxx）。","mode":"search","query":"控制台 deepseek"}`)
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

	var doneEv map[string]any
	for _, ev := range events {
		if ev["type"] == "error" {
			t.Fatalf("unexpected error event: %v", ev)
		}
		if ev["type"] == "done" {
			doneEv = ev
		}
	}
	if doneEv == nil {
		t.Fatalf("missing done event in search stream: %v", events)
	}
	asst := doneEv["assistant"].(map[string]any)
	meta := asst["meta"].(map[string]any)
	if meta["mode"] != "search" || meta["ephemeral"] != true {
		t.Fatalf("expected meta mode=search & ephemeral=true, got %v", meta)
	}

	// Verify ephemeral: chat history remains empty!
	hist := mustOK(t, gpuCall(t, app, "GET", "/api/chat", nil, nil), "get chat history")
	if msgs := hist.body["messages"].([]any); len(msgs) != 0 {
		t.Fatalf("search mode must be ephemeral (0 stored messages), got %d", len(msgs))
	}

	// Verify model request carried pre-injected unit + low reasoning + max_tokens=900 + read-only tools.
	mu.Lock()
	if len(captured) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 model request, got %d", len(captured))
	}
	req := captured[0]
	mu.Unlock()

	if req["reasoning_effort"] != "low" {
		t.Fatalf("expected reasoning_effort=low, got %v", req["reasoning_effort"])
	}
	if mt, ok := req["max_tokens"].(float64); !ok || int(mt) != 600 {
		t.Fatalf("expected max_tokens=600, got %v", req["max_tokens"])
	}
	sysMsg := req["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(sysMsg, "["+u1+"]") {
		t.Fatalf("expected pre-injected unit [%s] in system prompt, got:\n%s", u1, sysMsg)
	}
	if rawTools, ok := req["tools"].([]any); ok && len(rawTools) > 0 {
		t.Fatalf("direct-hit search mode must omit tools for 0-round speed, got: %v", rawTools)
	}

	// 2. Normal interactive chat stream (without mode: "search") remains unchanged: no max_tokens, full tools, persisted.
	resp2 := postChatJSON(t, srv.URL, "/api/chat/stream", `{"message":"Normal chat hello"}`)
	defer resp2.Body.Close()
	_, _ = io.ReadAll(resp2.Body)

	mu.Lock()
	if len(captured) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 total model requests, got %d", len(captured))
	}
	normalReq := captured[1]
	mu.Unlock()

	if _, hasMax := normalReq["max_tokens"]; hasMax {
		t.Fatalf("normal chat must NOT have max_tokens cap, got %v", normalReq["max_tokens"])
	}
	normalToolsJSON, _ := json.Marshal(normalReq["tools"])
	if !strings.Contains(string(normalToolsJSON), `"create_unit"`) {
		t.Fatalf("normal chat must retain full toolset including create_unit")
	}
	hist2 := mustOK(t, gpuCall(t, app, "GET", "/api/chat", nil, nil), "get chat history after normal")
	if msgs := hist2.body["messages"].([]any); len(msgs) != 2 {
		t.Fatalf("expected 2 persisted messages after normal chat, got %d", len(msgs))
	}
}
