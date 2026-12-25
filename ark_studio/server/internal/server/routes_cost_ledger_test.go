// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

func wave2TestApp(t *testing.T) (*App, *project.Project) {
	t.Helper()
	app, _ := localGPUApp(t)
	p, err := (&reqCtx{app: app, ctx: context.Background()}).currentProject()
	if err != nil || p == nil {
		t.Fatalf("currentProject: %v", err)
	}
	return app, p
}

func wave2JSONReq(t *testing.T, app *App, method, path string, body any, headers map[string]string) (int, map[string]any, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = "127.0.0.1:8765"
	req.RemoteAddr = "127.0.0.1:50000"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Content-Length", strconv.Itoa(buf.Len()))
		req.Header.Set("Origin", "http://127.0.0.1:8765")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	raw := w.Body.String()
	var parsed map[string]any
	_ = json.Unmarshal([]byte(raw), &parsed)
	return w.Code, parsed, raw
}

func TestCostLedgerSynchronousCircuitBreakerAndOverrideResume(t *testing.T) {
	app, p := wave2TestApp(t)

	// Create a task unit carrying a branch tag so budget_override inherits it.
	u, err := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
		"type", "task", "title", "Expensive Wave 2 Task", "status", "active",
		"tags", []any{"branch:成本治理", "line:product"},
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	taskUID := pyjson.Str(u.Value("uid"))

	// 1. Set unit USD budget policy: warn $1.00, hard limit $2.00.
	code, _, raw := wave2JSONReq(t, app, "POST", costBudgetsPath, map[string]any{
		"action": "upsert", "scope": "unit", "project_id": p.ID(), "unit_uid": taskUID,
		"period": "total", "usd_warn": 1.0, "usd_hard_limit": 2.0, "enabled": true,
	}, nil)
	if code != 200 {
		t.Fatalf("POST /api/cost/budgets: %d %s", code, raw)
	}

	// 2. Record estimated usage with cache_read discount + unpriced event.
	code, evRes, raw := wave2JSONReq(t, app, "POST", costEventsPath, map[string]any{
		"event_key": "e-est-1", "project_id": p.ID(), "unit_uid": taskUID,
		"session_id": "s_budget_test", "model": "claude-sonnet-4",
		"input_tokens": 500_000, "output_tokens": 50_000, "cache_read_tokens": 1_000_000,
	}, nil)
	if code != 200 || evRes["pricing_source"] != "estimated" {
		t.Fatalf("POST /api/cost/events (estimated): %d %s", code, raw)
	}
	// Cost = $1.50 (in) + $0.75 (out) + $0.30 (cache_read) = $2.55 > $2.00 hard limit!

	// 3. Verify GET /api/cost/summary, GET /api/units/{uid}, and GET /api/me/board expose USD spend.
	code, sumRes, raw := wave2JSONReq(t, app, "GET", costSummaryPath+"?project="+p.ID()+"&group_by=unit", nil, nil)
	if code != 200 || sumRes["total_usd"].(float64) < 2.5 {
		t.Fatalf("GET /api/cost/summary: %d %s", code, raw)
	}
	code, unitRes, raw := wave2JSONReq(t, app, "GET", "/api/units/"+taskUID, nil, nil)
	if code != 200 {
		t.Fatalf("GET /api/units/%s: %d %s", taskUID, code, raw)
	}
	uObj := unitRes["unit"].(map[string]any)
	costObj, ok := uObj["cost"].(map[string]any)
	if !ok || costObj["state"] != "blocked" {
		t.Fatalf("unit detail should hydrate blocked cost state, got %+v", uObj["cost"])
	}
	code, boardRes, raw := wave2JSONReq(t, app, "GET", "/api/me/board", nil, nil)
	if code != 200 || boardRes["cost_summary"] == nil {
		t.Fatalf("GET /api/me/board missing cost_summary: %d %s", code, raw)
	}

	// 4. Synchronous pre-turn circuit breaker blocks 100% BEFORE any turn starts & creates Needs You budget_override decision!
	denied := app.checkTurnBudgetSync(context.Background(), sessions.PreTurnRequest{
		SessionID: "s_budget_test", ProjectID: p.ID(), UnitUID: taskUID, Actor: "tester", Action: "continue",
	})
	if denied == nil || denied.DecisionUID == "" {
		t.Fatalf("expected synchronous PreTurnDenied with decision_uid, got %+v", denied)
	}
	decUID := denied.DecisionUID

	// Idempotent: second synchronous check reuses the EXACT SAME open decision unit (no duplicate Needs You spam).
	denied2 := app.checkTurnBudgetSync(context.Background(), sessions.PreTurnRequest{
		SessionID: "s_budget_test_2", ProjectID: p.ID(), UnitUID: taskUID, Actor: "tester", Action: "continue",
	})
	if denied2 == nil || denied2.DecisionUID != decUID {
		t.Fatalf("second trip should reuse %s, got %+v", decUID, denied2)
	}

	// Verify the created decision carries budget_override + needs:human + auto-approve:never + inherited branch tag.
	decU, err := p.Store.GetUnit(context.Background(), decUID)
	if err != nil || decU == nil {
		t.Fatalf("GetUnit(%s): %v", decUID, err)
	}
	tagsStr := string(pyjson.Dumps(decU.Value("tags")))
	for _, want := range []string{"budget_override", "auto-approve:never", "branch:成本治理"} {
		if !strings.Contains(tagsStr, want) {
			t.Errorf("decision %s tags %s missing %q", decUID, tagsStr, want)
		}
	}

	// 5. Agent token MUST be refused from approving its own budget override (403).
	code, _, raw = wave2JSONReq(t, app, "POST", "/api/cost/overrides/"+decUID+"/resolve", map[string]any{
		"decision": "approve", "delta_usd": 10.0,
	}, map[string]string{"Authorization": "Bearer " + app.AgentToken()})
	if code != 403 {
		t.Fatalf("agent token must be blocked from resolving budget override: got %d %s", code, raw)
	}

	// 6. Human answers the Needs-You decision (+100% override) via comment kind=decided -> unblocks synchronously!
	code, _, raw = wave2JSONReq(t, app, "POST", "/api/units/"+decUID+"/comments", map[string]any{
		"kind": "decided", "body": "Approve +100% override and resume",
	}, nil)
	if code != 200 && code != 201 {
		t.Fatalf("human decision comment failed: %d %s", code, raw)
	}

	// Immediately after human approval, synchronous pre-turn check allows the next turn!
	if after := app.checkTurnBudgetSync(context.Background(), sessions.PreTurnRequest{
		SessionID: "s_budget_test", ProjectID: p.ID(), UnitUID: taskUID, Actor: "tester", Action: "continue",
	}); after != nil {
		t.Fatalf("expected budget gate to allow turn after human override approval, got %+v", after)
	}

	// 7. Verify all new cost endpoints are listed in GoOnlyRoutes.
	for _, want := range []string{
		"goonly:exact:" + costSummaryPath,
		"goonly:exact:" + costBudgetsPath,
		"goonly:exact:" + costPricingPath,
		"goonly:exact:" + agentCostSummaryPath,
	} {
		found := false
		for _, r := range GoOnlyRoutes {
			if r.ID == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("GoOnlyRoutes missing %s", want)
		}
	}
}

func TestListUnitsAnnotatesCostAndRefreshesCache(t *testing.T) {
	app, p := wave2TestApp(t)
	u, err := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
		"type", "task", "title", "Cached list cost test", "status", "active",
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	taskUID := pyjson.Str(u.Value("uid"))
	hdr := map[string]string{"X-ARK-Project": p.ID()}

	// Prime cached GET /api/units response before any spend exists.
	code, _, raw := wave2JSONReq(t, app, "GET", "/api/units", nil, hdr)
	if code != 200 {
		t.Fatalf("GET /api/units failed: %d %s", code, raw)
	}

	// Record a usage event and verify GET /api/units immediately annotates items with updated cost.
	code, _, raw = wave2JSONReq(t, app, "POST", "/api/cost/events", map[string]any{
		"event_key": "ev_cache_refresh_1", "unit_uid": taskUID, "model": "gpt-4o-mini",
		"input_tokens": 1000, "output_tokens": 500, "native_cost_usd": 1.75,
	}, hdr)
	if code != 200 {
		t.Fatalf("POST /api/cost/events failed: %d %s", code, raw)
	}

	code, body, raw := wave2JSONReq(t, app, "GET", "/api/units", nil, hdr)
	if code != 200 {
		t.Fatalf("GET /api/units after event failed: %d %s", code, raw)
	}
	items, _ := body["items"].([]any)
	var found map[string]any
	for _, it := range items {
		if m, ok := it.(map[string]any); ok && m["uid"] == taskUID {
			found = m
			break
		}
	}
	if found == nil {
		t.Fatalf("unit %s missing from /api/units items: %s", taskUID, raw)
	}
	cost, _ := found["cost"].(map[string]any)
	if cost == nil || cost["cost_usd"] != 1.75 {
		t.Fatalf("expected cost.cost_usd=1.75 on %s, got %#v", taskUID, found["cost"])
	}
}

func TestCostLedgerPricingDeleteCrossProjectAndOverrideRejectFlow(t *testing.T) {
	app, p := wave2TestApp(t)
	u, err := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
		"type", "task", "title", "Pricing and cross-project guard test", "status", "active",
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	taskUID := pyjson.Str(u.Value("uid"))
	hdr := map[string]string{"X-ARK-Project": p.ID()}

	// 1. Custom model pricing set -> estimated usage -> delete reverts to unpriced.
	code, _, raw := wave2JSONReq(t, app, "POST", costPricingPath, map[string]any{
		"action": "set", "model": "custom-lab-llm", "input_per_m": 2.0, "output_per_m": 4.0, "cache_read_per_m": 0.2,
	}, hdr)
	if code != 200 {
		t.Fatalf("POST /api/cost/pricing set: %d %s", code, raw)
	}
	code, ev1, raw := wave2JSONReq(t, app, "POST", costEventsPath, map[string]any{
		"event_key": "ev_custom_1", "unit_uid": taskUID, "model": "custom-lab-llm",
		"input_tokens": 500_000, "output_tokens": 250_000,
	}, hdr)
	if code != 200 || ev1["pricing_source"] != "estimated" || ev1["cost_usd"] != 2.0 {
		t.Fatalf("expected custom estimated $2.00, got %d %s", code, raw)
	}
	code, _, raw = wave2JSONReq(t, app, "POST", costPricingPath, map[string]any{
		"action": "delete", "model": "custom-lab-llm",
	}, hdr)
	if code != 200 {
		t.Fatalf("POST /api/cost/pricing delete: %d %s", code, raw)
	}
	code, ev2, raw := wave2JSONReq(t, app, "POST", costEventsPath, map[string]any{
		"event_key": "ev_custom_2", "unit_uid": taskUID, "model": "custom-lab-llm",
		"input_tokens": 10_000,
	}, hdr)
	if code != 200 || ev2["pricing_source"] != "unpriced" {
		t.Fatalf("after pricing delete expected unpriced, got %d %s", code, raw)
	}

	// 2. Cross-project write/read guard rejects mismatched project_id with 403 PROJECT_FORBIDDEN.
	code, _, raw = wave2JSONReq(t, app, "POST", costBudgetsPath, map[string]any{
		"action": "upsert", "scope": "project", "project_id": "prj_foreign_other",
		"period": "monthly", "usd_hard_limit": 0.01,
	}, hdr)
	if code != 403 || !strings.Contains(raw, "PROJECT_FORBIDDEN") {
		t.Fatalf("cross-project budget upsert must return 403 PROJECT_FORBIDDEN, got %d %s", code, raw)
	}
	code, _, raw = wave2JSONReq(t, app, "POST", costEventsPath, map[string]any{
		"event_key": "ev_foreign", "project_id": "prj_foreign_other", "model": "gpt-4o-mini",
		"input_tokens": 1000, "native_cost_usd": 99.0,
	}, hdr)
	if code != 403 || !strings.Contains(raw, "PROJECT_FORBIDDEN") {
		t.Fatalf("cross-project cost event must return 403 PROJECT_FORBIDDEN, got %d %s", code, raw)
	}
	code, _, raw = wave2JSONReq(t, app, "GET", agentCostSummaryPath+"?project=prj_foreign_other", nil,
		map[string]string{"Authorization": "Bearer " + app.AgentToken(), "X-ARK-Project": p.ID()})
	if code != 403 || !strings.Contains(raw, "PROJECT_FORBIDDEN") {
		t.Fatalf("agent token reading foreign project cost must return 403 PROJECT_FORBIDDEN, got %d %s", code, raw)
	}

	// 3. Rejecting an override keeps the budget gate blocked; deleting the policy unblocks cleanly.
	code, _, raw = wave2JSONReq(t, app, "POST", costBudgetsPath, map[string]any{
		"action": "upsert", "scope": "unit", "unit_uid": taskUID,
		"period": "total", "usd_warn": 0.5, "usd_hard_limit": 1.0, "enabled": true,
	}, hdr)
	if code != 200 {
		t.Fatalf("upsert unit policy: %d %s", code, raw)
	}
	denied := app.checkTurnBudgetSync(context.Background(), sessions.PreTurnRequest{
		SessionID: "s_rej", ProjectID: p.ID(), UnitUID: taskUID, Actor: "tester", Action: "spawn",
	})
	if denied == nil || denied.DecisionUID == "" {
		t.Fatalf("expected budget denial on $2.00/$1.00, got %+v", denied)
	}
	code, _, raw = wave2JSONReq(t, app, "POST", "/api/cost/overrides/"+denied.DecisionUID+"/resolve", map[string]any{
		"decision": "reject", "note": "Keep paused",
	}, hdr)
	if code != 200 {
		t.Fatalf("reject override failed: %d %s", code, raw)
	}
	if still := app.checkTurnBudgetSync(context.Background(), sessions.PreTurnRequest{
		SessionID: "s_rej", ProjectID: p.ID(), UnitUID: taskUID, Actor: "tester", Action: "spawn",
	}); still == nil {
		t.Fatal("budget gate must remain blocked after override rejection")
	}
	code, _, raw = wave2JSONReq(t, app, "POST", costBudgetsPath, map[string]any{
		"action": "delete", "scope": "unit", "unit_uid": taskUID,
	}, hdr)
	if code != 200 {
		t.Fatalf("delete policy failed: %d %s", code, raw)
	}
	if afterDel := app.checkTurnBudgetSync(context.Background(), sessions.PreTurnRequest{
		SessionID: "s_rej", ProjectID: p.ID(), UnitUID: taskUID, Actor: "tester", Action: "spawn",
	}); afterDel != nil {
		t.Fatalf("after policy deletion budget gate must allow turn, got %+v", afterDel)
	}
}
