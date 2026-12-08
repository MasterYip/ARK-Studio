// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestSearchModePreInjectionWhitelistAndFastStreaming(t *testing.T) {
	ctx := context.Background()
	curStore, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "prj_cur", "name", "MainProj")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer curStore.Close()
	otherStore, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "prj_other", "name", "InfraProj")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer otherStore.Close()

	uCur, err := curStore.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "配置控制台入口", "body", "支持 DeepSeek 模型与助手 API", "status", "open",
	), "tester", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	uOther, err := otherStore.CreateUnit(ctx, pyjson.NewObject(
		"type", "note", "title", "跨项目 DeepSeek 控制台指南", "body", "集群代理说明", "status", "open",
	), "tester", store.Who{})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var captured []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		captured = append(captured, payload)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"找到 [T-0001] 与 [[prj_other/N-0001]]。\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	scope := &Scope{
		Current: ProjectRef{ID: "prj_cur", Name: "MainProj", Role: "admin"},
		Projects: func() ([]ProjectRef, error) {
			return []ProjectRef{
				{ID: "prj_cur", Name: "MainProj", Role: "admin"},
				{ID: "prj_other", Name: "InfraProj", Role: "read"},
			}, nil
		},
		Open: func(id, level string) (*Target, error) {
			switch id {
			case "prj_cur":
				return &Target{Ref: ProjectRef{ID: "prj_cur", Name: "MainProj", Role: "admin"}, Store: curStore}, nil
			case "prj_other":
				return &Target{Ref: ProjectRef{ID: "prj_other", Name: "InfraProj", Role: "read"}, Store: otherStore}, nil
			}
			return nil, valueErr("unknown project")
		},
	}

	cfg := pyjson.NewObject(
		"base_url", srv.URL, "api_key", "k", "model", "deepseek-v4.1-flash",
		"reasoning_effort", "high", "timeout", int64(10),
	)
	env := &Env{
		Ctx:         ctx,
		Store:       curStore,
		ProjectID:   "prj_cur",
		ProjectName: "MainProj",
		Config:      cfg,
		Scope:       scope,
		Docs:        loadTestDocs(t),
		Ephemeral:   true,
		SearchMode:  true,
	}

	var streamed strings.Builder
	res, err := env.Stream("控制台 deepseek", func(ev *pyjson.Object) {
		if ev.Value("type") == "content" {
			streamed.WriteString(pyjson.Str(ev.Value("text")))
		}
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}

	if len(captured) != 1 {
		t.Fatalf("expected 1 LLM request (0-round cold start), got %d", len(captured))
	}
	req := captured[0]

	// Verify low-latency inference params.
	if got := req["reasoning_effort"]; got != "low" {
		t.Fatalf("expected reasoning_effort=low, got %v", got)
	}
	if got, ok := req["max_tokens"].(float64); !ok || int64(got) != 600 {
		t.Fatalf("expected max_tokens=600, got %v", req["max_tokens"])
	}

	// On direct-hit pre-retrieval, tools are omitted for true 0-round single-pass streaming.
	if rawTools, ok := req["tools"].([]any); ok && len(rawTools) > 0 {
		t.Fatalf("expected 0 tools on direct-hit fast path, got %v", rawTools)
	}
	// Verify SearchModeToolSpecs exposes strictly the 5 read-only tools for zero-hit fallback.
	var toolNames []string
	for _, rt := range SearchModeToolSpecs(true) {
		fn := rt.(*pyjson.Object).Value("function").(*pyjson.Object)
		toolNames = append(toolNames, pyjson.Str(fn.Value("name")))
	}
	sort.Strings(toolNames)
	wantTools := []string{"get_unit", "locate_ui", "search_ark_docs", "search_ui_targets", "search_units"}
	if strings.Join(toolNames, ",") != strings.Join(wantTools, ",") {
		t.Fatalf("unexpected search mode tools: got %v, want %v", toolNames, wantTools)
	}

	// Verify pre-injected retrieval pack in system prompt includes current unit, cross-project unit, UI targets, and ARK docs.
	msgs := req["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("expected [system, user] only in ephemeral search mode, got %d messages", len(msgs))
	}
	sysPrompt := msgs[0].(map[string]any)["content"].(string)
	curUID := pyjson.Str(uCur.Value("uid"))
	otherUID := pyjson.Str(uOther.Value("uid"))
	for _, needle := range []string{
		"### Pre-retrieved Results",
		"[" + curUID + "]",
		"[[prj_other/" + otherUID + "]]",
		"#### Matching UI Locations",
		"#### Matching ARK Docs",
	} {
		if !strings.Contains(sysPrompt, needle) {
			t.Errorf("expected system prompt to contain %q, got:\n%s", needle, sysPrompt)
		}
	}

	if !strings.Contains(streamed.String(), curUID) || pyjson.Str(res.Value("message")) == "" {
		t.Fatalf("unexpected streamed reply: %q / %v", streamed.String(), res.Value("message"))
	}
}

func TestSearchModeMaxOneToolRoundMaxThreeCallsAndRejectsWrites(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "BudgetDemo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u, err := s.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "DeepSeek 控制台配置", "body", "Full body text"), "tester", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid := pyjson.Str(u.Value("uid"))

	var mu sync.Mutex
	var payloads []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		payloads = append(payloads, payload)
		round := len(payloads)
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		if round == 1 {
			// Emit 5 calls in round 0:
			// 0: disallowed write tool (create_unit) -> must be rejected without executing
			// 1..3: 3 allowed read-only calls -> executed (hits cap of 3)
			// 4: 4th allowed call -> skipped due to max 3 cap
			calls := []map[string]any{
				{"index": 0, "id": "tc_write", "type": "function", "function": map[string]any{"name": "create_unit", "arguments": `{"type":"note","title":"ShouldNotExist"}`}},
				{"index": 1, "id": "tc_1", "type": "function", "function": map[string]any{"name": "get_unit", "arguments": fmt.Sprintf(`{"ref":%q}`, uid)}},
				{"index": 2, "id": "tc_2", "type": "function", "function": map[string]any{"name": "search_units", "arguments": `{"query":"DeepSeek"}`}},
				{"index": 3, "id": "tc_3", "type": "function", "function": map[string]any{"name": "locate_ui", "arguments": `{"target_id":"settings.personal.assistant"}`}},
				{"index": 4, "id": "tc_4", "type": "function", "function": map[string]any{"name": "search_ui_targets", "arguments": `{"query":"assistant"}`}},
			}
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"tool_calls": calls}, "finish_reason": nil}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		// Round 2: even if model emits a DSML tool call attempt, loop MUST stop without a 3rd request.
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"最终结论：请查看 [T-0001]。\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := pyjson.NewObject("base_url", srv.URL, "api_key", "k", "model", "m", "reasoning_effort", "high", "timeout", int64(10))
	env := &Env{
		Ctx:         ctx,
		Store:       s,
		ProjectID:   "p1",
		ProjectName: "BudgetDemo",
		Config:      cfg,
		Ephemeral:   true,
		SearchMode:  true,
	}

	var uiActionEvents int
	// Use a zero-direct-hit query so the 1-round read-only tool fallback path is exercised.
	res, err := env.Stream("zzz_unmatched_query_fallback", func(ev *pyjson.Object) {
		if ev.Value("type") == "ui_action" {
			uiActionEvents++
		}
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}

	// Exactly 2 model calls (1 tool round + 1 final answer round with tools omitted).
	if len(payloads) != 2 {
		t.Fatalf("expected exactly 2 LLM requests, got %d", len(payloads))
	}
	if _, hasTools := payloads[0]["tools"]; !hasTools {
		t.Fatalf("expected tools on round 0")
	}
	if _, hasTools := payloads[1]["tools"]; hasTools {
		t.Fatalf("expected tools to be OMITTED after round 1 tool budget, got %v", payloads[1]["tools"])
	}

	// Verify create_unit was NEVER executed in the store.
	listed, err := s.ListUnits(ctx, store.Filters{Q: "ShouldNotExist"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if listed.Value("total") != int64(0) {
		t.Fatalf("disallowed write tool create_unit executed in search mode!")
	}

	// Verify tool records: tc_write error, tc_1..tc_3 ok, tc_4 skipped.
	toolsUsed, _ := res.Value("tools").([]any)
	if len(toolsUsed) != 5 {
		t.Fatalf("expected 5 recorded tool entries, got %d", len(toolsUsed))
	}
	if toolsUsed[0].(*pyjson.Object).Value("ok") != false {
		t.Fatalf("expected create_unit to be denied (ok=false)")
	}
	for i := 1; i <= 3; i++ {
		if toolsUsed[i].(*pyjson.Object).Value("ok") != true {
			t.Fatalf("expected allowed tool %d to succeed, got %s", i, pyjson.Dumps(toolsUsed[i]))
		}
	}
	r4 := toolsUsed[4].(*pyjson.Object).Value("result").(*pyjson.Object)
	if !pyjson.Truthy(r4.Value("skipped")) {
		t.Fatalf("expected 4th allowed tool call to be skipped due to max-3 budget, got %s", pyjson.Dumps(r4))
	}
	if uiActionEvents != 1 {
		t.Fatalf("expected 1 locate_ui ui_action event, got %d", uiActionEvents)
	}
}

func TestSearchModeLocalFallbackIsReadOnly(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p1", "name", "LocalSearch")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CreateUnit(ctx, pyjson.NewObject("type", "note", "title", "DeepSeek 控制台", "body", "local hit"), "tester", store.Who{}); err != nil {
		t.Fatal(err)
	}

	env := &Env{
		Ctx:         ctx,
		Store:       s,
		ProjectID:   "p1",
		ProjectName: "LocalSearch",
		Config:      pyjson.NewObject("api_key", ""),
		Ephemeral:   true,
		SearchMode:  true,
	}
	res, err := env.Stream("create task: deepseek 控制台", func(*pyjson.Object) {})
	if err != nil {
		t.Fatalf("local search fallback failed: %v", err)
	}
	// Must NOT have created any new task!
	all, err := s.ListUnits(ctx, store.Filters{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if all.Value("total") != int64(1) {
		t.Fatalf("expected strictly read-only fallback (1 unit), got total=%v", all.Value("total"))
	}
	if !strings.Contains(pyjson.Str(res.Value("message")), "[N-0001]") {
		t.Fatalf("expected local search summary to cite [N-0001], got %q", pyjson.Str(res.Value("message")))
	}
}

func TestSearchRetrievalPackDeepBodySnippetAndTotalHeader(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "prj_test", "name", "TestProj")), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Create 18 matching units so totalMatched (18) > searchModeMaxUnits (14),
	// and put the critical phrase deep inside the body beyond the first 400 chars.
	padding := strings.Repeat("背景说明与无关前置段落。", 40)
	if _, err := s.CreateUnit(ctx, pyjson.NewObject(
		"type", "task",
		"title", "部署记录",
		"body", padding+"关键配置：DeepSeek 控制台令牌位于 /etc/ark/console.yaml。",
	), "human", store.Who{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 17; i++ {
		if _, err := s.CreateUnit(ctx, pyjson.NewObject(
			"type", "note",
			"title", "DeepSeek 备忘",
			"body", "常规记录",
		), "human", store.Who{}); err != nil {
			t.Fatal(err)
		}
	}

	env := &Env{
		Ctx:         ctx,
		Store:       s,
		ProjectID:   "prj_test",
		ProjectName: "TestProj",
		SearchMode:  true,
		Ephemeral:   true,
	}
	pack := env.buildSearchRetrievalPack("控制台 deepseek")
	if !strings.Contains(pack, "of 18 matches") {
		t.Fatalf("expected total match count header in pack, got:\n%s", pack)
	}
	if !strings.Contains(pack, "/etc/ark/console.yaml") {
		t.Fatalf("expected deep-body query-centered snippet in pack, got:\n%s", pack)
	}
}
