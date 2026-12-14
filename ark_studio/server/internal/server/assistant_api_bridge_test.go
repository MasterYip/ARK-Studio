// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mobile"
)

func TestAssistantT0571RBACCapabilitiesAndArchived(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	app.Bind("0.0.0.0", 8765)
	setIsolation(t, app, map[string]any{"enforced": false})

	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "RBAC target"}, ownerHdr)
	if uRes.code != 200 {
		t.Fatalf("seed unit: %d %s", uRes.code, uRes.raw)
	}
	seedUID := uRes.body["unit"].(map[string]any)["uid"].(string)

	createTestUser(t, app, "no_graph", "member")
	createTestUser(t, app, "read_graph", "member")
	createTestUser(t, app, "read_agent", "member")
	createTestUser(t, app, "no_agent", "member")

	// 1. member with write + edit_graph=false -> DENIED graph writes via Assistant & ark_api_call, ALLOWED reads.
	grantUserCaps(t, app, projectID, "no_graph", "write", map[string]any{"edit_graph": false})
	model1, _ := scopeModel(t, []scriptedCall{
		{"create_unit", map[string]any{"type": "idea", "title": "Blocked create"}},
		{"update_unit", map[string]any{"ref": seedUID, "title": "Blocked update"}},
		{"ark_api_call", map[string]any{"method": "PATCH", "path": "/api/units/" + seedUID, "body": map[string]any{"title": "Blocked patch"}}},
		{"get_unit_comments", map[string]any{"ref": seedUID}},
		{"ark_api_list", map[string]any{"domain": "units", "include_write": true}},
	})
	scopeModelEnv(t, model1.URL)
	noGraphHdr := hdrWithProject(sessionCookie(app, "no_graph"), projectID)
	tools1 := chatTools(t, app, noGraphHdr)
	if len(tools1) != 5 {
		t.Fatalf("no_graph tools len=%d: %v", len(tools1), tools1)
	}
	if r := toolResult(tools1[0]); r["error"] == nil || !strings.Contains(r["error"].(string), "edit_graph") {
		t.Errorf("write+edit_graph=false create_unit should be denied with edit_graph: %v", tools1[0])
	}
	if r := toolResult(tools1[1]); r["error"] == nil || !strings.Contains(r["error"].(string), "edit_graph") {
		t.Errorf("write+edit_graph=false update_unit should be denied with edit_graph: %v", tools1[1])
	}
	if r := toolResult(tools1[2]); r["ok"] != false || r["code"] != codeCapabilityForbidden {
		t.Errorf("write+edit_graph=false ark_api_call PATCH unit should be 403 CAPABILITY_FORBIDDEN: %v", tools1[2])
	}
	if r := toolResult(tools1[3]); r["ok"] != true {
		t.Errorf("write+edit_graph=false get_unit_comments read should succeed: %v", tools1[3])
	}
	// ark_api_list must omit edit_graph write endpoints for no_graph.
	for _, rawEp := range toolResult(tools1[4])["endpoints"].([]any) {
		ep := rawEp.(map[string]any)
		if ep["capability"] == "edit_graph" {
			t.Errorf("ark_api_list leaked edit_graph endpoint to edit_graph=false member: %v", ep)
		}
	}

	// 2. member with read + upward override edit_graph=true -> ALLOWED create_unit, update_unit, ark_api_call PATCH!
	grantUserCaps(t, app, projectID, "read_graph", "read", map[string]any{"edit_graph": true})
	model2, _ := scopeModel(t, []scriptedCall{
		{"create_unit", map[string]any{"type": "idea", "title": "Upward override idea"}},
		{"update_unit", map[string]any{"ref": seedUID, "body": "Edited via upward override"}},
		{"ark_api_call", map[string]any{"method": "PATCH", "path": "/api/units/" + seedUID, "body": map[string]any{"title": "Patched via upward override"}}},
	})
	scopeModelEnv(t, model2.URL)
	readGraphHdr := hdrWithProject(sessionCookie(app, "read_graph"), projectID)
	tools2 := chatTools(t, app, readGraphHdr)
	if r := toolResult(tools2[0]); r["error"] != nil || r["uid"] == nil {
		t.Errorf("read+edit_graph=true create_unit should succeed: %v", tools2[0])
	}
	if r := toolResult(tools2[1]); r["error"] != nil || r["uid"] != seedUID {
		t.Errorf("read+edit_graph=true update_unit should succeed: %v", tools2[1])
	}
	if r := toolResult(tools2[2]); r["ok"] != true {
		t.Errorf("read+edit_graph=true ark_api_call PATCH unit should succeed: %v", tools2[2])
	}

	// 3. Session bridge run_agents enforcement: write+run_agents=false DENIED; read+run_agents=true ALLOWED!
	grantUserCaps(t, app, projectID, "no_agent", "write", map[string]any{"run_agents": false})
	grantUserCaps(t, app, projectID, "read_agent", "read", map[string]any{"run_agents": true})
	pObj, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil || pObj == nil {
		t.Fatalf("open project: %v", err)
	}
	w := newJobWakeApp(t)
	sessNoAgent := w.startSession(t, "NA")
	sessReadAgent := w.startSession(t, "RA")
	w.app.Sessions.SetMeta(sessNoAgent, "actor", "no_agent", "shared", false, "project", pyjson.NewObject("id", pObj.ID(), "name", pObj.Name()))
	w.app.Sessions.SetMeta(sessReadAgent, "actor", "read_agent", "shared", false, "project", pyjson.NewObject("id", pObj.ID(), "name", pObj.Name()))
	origSess := app.Sessions
	app.Sessions = w.app.Sessions
	t.Cleanup(func() { app.Sessions = origSess })

	noAgentRC := &reqCtx{app: app, ctx: ctx, user: "no_agent", r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	noAgentBridge := noAgentRC.assistantSessionBridge(ctx, pObj)
	if _, err := noAgentBridge.SendSessionMessage(ctx, chat.SessionMessageReq{
		SessionID: sessNoAgent.ID, Body: "Check in", DryRun: true,
	}); err == nil || !strings.Contains(err.Error(), "run_agents") {
		t.Fatalf("write+run_agents=false SendSessionMessage MUST be denied with run_agents, got %v", err)
	}

	readAgentRC := &reqCtx{app: app, ctx: ctx, user: "read_agent", r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	readAgentBridge := readAgentRC.assistantSessionBridge(ctx, pObj)
	if dry, err := readAgentBridge.SendSessionMessage(ctx, chat.SessionMessageReq{
		SessionID: sessReadAgent.ID, Body: "Check in via upward override", DryRun: true,
	}); err != nil || !pyjson.Truthy(dry.Value("valid")) {
		t.Fatalf("read+run_agents=true SendSessionMessage DryRun MUST succeed, got dry=%v err=%v", dry, err)
	}

	// 4. Org viewer ("vic") even with DB admin grant stays strictly read-only!
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	vicID, _ := app.Org.UserIDFor(ctx, "vic")
	if err := app.Org.SetProjectGrantWithCapabilities(ctx, projectID, vicID, "admin", `{"edit_graph":true,"run_agents":true}`, ownerID); err != nil {
		t.Fatal(err)
	}
	model3, _ := scopeModel(t, []scriptedCall{
		{"get_unit_comments", map[string]any{"ref": seedUID}},
		{"create_unit", map[string]any{"type": "note", "title": "Viewer write"}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/units", "body": map[string]any{"type": "note", "title": "Viewer api write"}}},
		{"ark_api_call", map[string]any{"method": "DELETE", "path": "/api/units/" + seedUID}},
	})
	scopeModelEnv(t, model3.URL)
	vicHdr := hdrWithProject(sessionCookie(app, "vic"), projectID)
	tools3 := chatTools(t, app, vicHdr)
	if r := toolResult(tools3[0]); r["ok"] != true {
		t.Errorf("viewer Tier 0 read should succeed: %v", tools3[0])
	}
	if r := toolResult(tools3[1]); r["error"] == nil {
		t.Errorf("viewer create_unit must be denied: %v", tools3[1])
	}
	if r := toolResult(tools3[2]); r["ok"] != false || r["error"] == nil {
		t.Errorf("viewer Tier 1 write must be denied: %v", tools3[2])
	}
	if r := toolResult(tools3[3]); r["ok"] != false || r["requires_confirmation"] == true || r["error"] == nil {
		t.Errorf("viewer Tier 2 proposal must be denied without staging: %v", tools3[3])
	}

	// 5. Mobile read_only stays strictly read-only via assistantAPIBridge & assistantScope.
	roTok, _ := pairPhone(t, app, "owner", projectID, "read_only")
	roSess := app.Mobile.SessionForToken(roTok)
	roRC := &reqCtx{app: app, ctx: ctx, r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	roRC.bindMobile(roSess.User, roSess)
	roBridge := roRC.assistantAPIBridge(ctx, pObj)
	if res, _, err := roBridge.CallAPI(ctx, chat.APICallReq{Method: "GET", Path: "/api/units"}); err != nil || !pyjson.Truthy(res.Value("ok")) {
		t.Fatalf("mobile read_only Tier 0 read should succeed: res=%v err=%v", res, err)
	}
	if res, _, err := roBridge.CallAPI(ctx, chat.APICallReq{Method: "POST", Path: "/api/units", Body: pyjson.NewObject("type", "note", "title", "ro")}); err != nil || pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != "MOBILE_READ_ONLY" {
		t.Fatalf("mobile read_only Tier 1 write must return MOBILE_READ_ONLY: res=%v err=%v", res, err)
	}
	if res, _, err := roBridge.CallAPI(ctx, chat.APICallReq{Method: "DELETE", Path: "/api/units/" + seedUID}); err != nil || pyjson.Truthy(res.Value("requires_confirmation")) || pyjson.Str(res.Value("code")) != "MOBILE_READ_ONLY" {
		t.Fatalf("mobile read_only Tier 2 must return MOBILE_READ_ONLY: res=%v err=%v", res, err)
	}
	// Verify Desktop Link cannot escape paired project through ark_api_call.
	p2Res := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "OtherProject"}, sessionCookie(app, "owner"))
	if p2Res.code != 200 {
		t.Fatalf("create second project: %d %s", p2Res.code, p2Res.raw)
	}
	p2ID := p2Res.body["summary"].(map[string]any)["id"].(string)
	createdDL, err := app.Mobile.Create(projectID, pObj.Name(), "full", nil, nil, "127.0.0.1", "owner", mobile.SourceDesktop)
	if err != nil {
		t.Fatal(err)
	}
	claimedDL, err := app.Mobile.Claim(pyjson.Str(createdDL.Value("token")), projectID, "127.0.0.1", "LinkedDesk")
	if err != nil {
		t.Fatal(err)
	}
	dlSess := app.Mobile.SessionForToken(pyjson.Str(claimedDL.Value("mobile_token")))
	dlRC := &reqCtx{app: app, ctx: ctx, r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	dlRC.bindMobile(dlSess.User, dlSess)
	if _, _, err := dlRC.assistantAPIBridge(ctx, pObj).CallAPI(ctx, chat.APICallReq{Method: "GET", Path: "/api/units", Project: p2ID}); err == nil || !strings.Contains(err.Error(), "cross-project") {
		t.Fatalf("Desktop Link cross-project ark_api_call must be rejected, got err=%v", err)
	}

	// 6. Archived project: Tier 0 reads allowed, writes refused!
	if r := gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, ownerHdr); r.code != 200 {
		t.Fatalf("archive project: %d %s", r.code, r.raw)
	}
	model4, _ := scopeModel(t, []scriptedCall{
		{"get_unit_comments", map[string]any{"ref": seedUID}},
		{"create_unit", map[string]any{"type": "note", "title": "Archived write"}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/units", "body": map[string]any{"type": "note", "title": "Archived api write"}}},
	})
	scopeModelEnv(t, model4.URL)
	tools4 := chatTools(t, app, ownerHdr)
	if r := toolResult(tools4[0]); r["ok"] != true {
		t.Errorf("archived project Tier 0 read should succeed: %v", tools4[0])
	}
	if r := toolResult(tools4[1]); r["error"] == nil || !strings.Contains(strings.ToLower(r["error"].(string)), "archived") {
		t.Errorf("archived project create_unit must be refused: %v", tools4[1])
	}
	if r := toolResult(tools4[2]); r["ok"] != false || r["code"] != "PROJECT_ARCHIVED" {
		t.Errorf("archived project ark_api_call write must return PROJECT_ARCHIVED: %v", tools4[2])
	}
}

func TestAssistantTier0ReadsRedactionTruncationAndTier1Writes(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Seed unit, review group, secret workspace file, and oversized (>30KB) workspace file.
	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type": "task", "title": "Initial title", "body": "Initial body",
	}, ownerHdr)
	if uRes.code != 200 {
		t.Fatalf("seed unit: %d %s", uRes.code, uRes.raw)
	}
	uid := uRes.body["unit"].(map[string]any)["uid"].(string)
	contentHash := uRes.body["unit"].(map[string]any)["content_hash"].(string)

	uRes2 := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type": "claim", "title": "Supporting claim", "body": "Evidence",
	}, ownerHdr)
	if uRes2.code != 200 {
		t.Fatalf("seed second unit: %d %s", uRes2.code, uRes2.raw)
	}
	uid2 := uRes2.body["unit"].(map[string]any)["uid"].(string)

	rgRes := gpuCall(t, app, "POST", "/api/reviews", map[string]any{
		"title": "Review Pack 1", "summary": "Verify claims", "members": []string{uid, uid2},
	}, ownerHdr)
	if rgRes.code != 200 {
		t.Fatalf("seed review group: %d %s", rgRes.code, rgRes.raw)
	}
	rgID := rgRes.body["review"].(map[string]any)["id"].(string)

	fakeSecret := "sk-proj-abcdefghijklmnopqrstuvwxyz1234567890"
	if r := gpuCall(t, app, "POST", "/api/workspace/create", map[string]any{
		"path": "secrets.env", "kind": "file",
		"content": "OPENAI_API_KEY=" + fakeSecret + "\nSAFE_LINE=hello-world\n",
	}, ownerHdr); r.code != 200 {
		t.Fatalf("seed secrets.env: %d %s", r.code, r.raw)
	}
	bigContent := strings.Repeat("ARK-STUDIO-BIG-LOG-LINE-0123456789\n", 1000) // ~35 KB
	if r := gpuCall(t, app, "POST", "/api/workspace/create", map[string]any{
		"path": "huge.log", "kind": "file", "content": bigContent,
	}, ownerHdr); r.code != 200 {
		t.Fatalf("seed huge.log: %d %s", r.code, r.raw)
	}

	model, _ := scopeModel(t, []scriptedCall{
		{"reply_comment", map[string]any{"ref": uid, "body": "First assistant comment"}},
		{"get_unit_comments", map[string]any{"ref": uid}},
		{"list_reviews", map[string]any{}},
		{"get_review", map[string]any{"id": rgID}},
		{"get_claim_checks", map[string]any{"ref": uid}},
		{"get_gpu_status", map[string]any{"view": "status"}},
		{"get_my_board", map[string]any{}},
		{"read_workspace_file", map[string]any{"path": "secrets.env"}},
		{"read_workspace_file", map[string]any{"path": "huge.log"}},
		{"search_workspace", map[string]any{"query": "SAFE_LINE", "mode": "grep"}},
		{"update_unit", map[string]any{
			"ref":           uid,
			"title":         "Updated via Assistant",
			"body":          "Rich body edited by update_unit",
			"status":        "active",
			"importance":    "p1",
			"tags":          []any{"priority:top"},
			"assignee":      "owner",
			"start_at":      "2026-12-10",
			"end_at":        "2026-12-20",
			"expected_hash": contentHash,
		}},
		// Stale expected_hash must fail cleanly as a tool error!
		{"update_unit", map[string]any{
			"ref":           uid,
			"body":          "Conflicting edit",
			"expected_hash": contentHash,
		}},
		// Tier 1 write via ark_api_call
		{"ark_api_call", map[string]any{
			"method": "POST",
			"path":   "/api/units",
			"body":   map[string]any{"type": "note", "title": "Created via ark_api_call"},
		}},
	})
	scopeModelEnv(t, model.URL)
	tools := chatTools(t, app, ownerHdr)
	if len(tools) != 13 {
		t.Fatalf("expected 13 tool steps, got %d", len(tools))
	}

	// reply_comment + get_unit_comments
	if r := toolResult(tools[0]); r["ok"] != true {
		t.Fatalf("reply_comment failed: %v", tools[0])
	}
	cmts := toolResult(tools[1])["data"].(map[string]any)["comments"].([]any)
	if len(cmts) != 1 || cmts[0].(map[string]any)["body"] != "First assistant comment" {
		t.Errorf("get_unit_comments unexpected: %v", toolResult(tools[1]))
	}
	// list_reviews, get_review, get_claim_checks, get_gpu_status, get_my_board
	if r := toolResult(tools[2]); r["ok"] != true || len(r["data"].(map[string]any)["reviews"].([]any)) != 1 {
		t.Errorf("list_reviews unexpected: %v", r)
	}
	if r := toolResult(tools[3]); r["ok"] != true || r["data"].(map[string]any)["review"].(map[string]any)["id"] != rgID {
		t.Errorf("get_review unexpected: %v", r)
	}
	if r := toolResult(tools[4]); r["ok"] != true || r["data"].(map[string]any)["uid"] != uid {
		t.Errorf("get_claim_checks unexpected: %v", r)
	}
	if r := toolResult(tools[5]); r["ok"] != true {
		t.Errorf("get_gpu_status unexpected: %v", r)
	}
	if r := toolResult(tools[6]); r["ok"] != true || r["data"].(map[string]any)["totals"] == nil {
		t.Errorf("get_my_board unexpected: %v", r)
	}
	// Secret redaction
	secRes := toolResult(tools[7])
	secRaw, _ := json.Marshal(secRes)
	if strings.Contains(string(secRaw), fakeSecret) {
		t.Fatalf("read_workspace_file leaked secret: %s", secRaw)
	}
	if secRes["redacted_secrets"] == nil || secRes["redacted_secrets"].(float64) < 1 {
		t.Errorf("expected redacted_secrets >= 1, got %v", secRes)
	}
	// Oversized response truncation
	bigRes := toolResult(tools[8])
	if bigRes["truncated"] != true {
		t.Fatalf("expected huge.log response truncated=true, got %v", bigRes)
	}
	if rb, _ := bigRes["returned_bytes"].(float64); rb <= 0 || int(rb) > maxAssistantAPIResponseBytes {
		t.Errorf("returned_bytes=%v outside cap %d", rb, maxAssistantAPIResponseBytes)
	}
	// Workspace search
	if r := toolResult(tools[9]); r["ok"] != true {
		t.Errorf("search_workspace failed: %v", r)
	}
	// Upgraded update_unit
	if r := toolResult(tools[10]); r["error"] != nil || r["title"] != "Updated via Assistant" || r["assignee"] != "owner" || r["status"] != "active" || r["importance"] != "p1" {
		t.Errorf("upgraded update_unit failed: %v", tools[10])
	}
	gotU := gpuCall(t, app, "GET", "/api/units/"+uid, nil, ownerHdr)
	uMap := gotU.body["unit"].(map[string]any)
	if uMap["body"] != "Rich body edited by update_unit" || uMap["status"] != "active" || uMap["importance"] != "p1" || uMap["start_at"] != "2026-12-10" || uMap["end_at"] != "2026-12-20" {
		t.Errorf("unit fields not persisted: %v", uMap)
	}
	// Stale expected_hash rejected cleanly
	if r := toolResult(tools[11]); r["error"] == nil {
		t.Errorf("stale expected_hash should fail with conflict error: %v", tools[11])
	}
	// Tier 1 ark_api_call POST /api/units succeeded with assistant actor attribution
	if r := toolResult(tools[12]); r["ok"] != true {
		t.Errorf("ark_api_call POST /api/units failed: %v", r)
	}
	act := gpuCall(t, app, "GET", "/api/activity?limit=10", nil, ownerHdr)
	if !strings.Contains(act.raw, "assistant:owner") {
		t.Errorf("expected assistant:owner audit attribution in activity log: %s", act.raw)
	}
}

func TestAssistantTier2ProposalStreamConfirmCancelAndRevocation(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	grantUserCaps(t, app, projectID, "ana", "write", nil)
	anaHdr := hdrWithProject(sessionCookie(app, "ana"), projectID)

	seedUnit := func(title string) string {
		r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": title}, ownerHdr)
		if r.code != 200 {
			t.Fatalf("seed %s: %d %s", title, r.code, r.raw)
		}
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	uid1 := seedUnit("To delete via confirm")
	uid2 := seedUnit("To cancel")
	uid3 := seedUnit("Revoked before confirm")

	// Streaming fake OpenAI endpoint: round 0 emits Tier 2 DELETE tool call, round 1 finishes with text.
	var mu sync.Mutex
	var reqCount int
	var targetUID = uid1
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		msgs, _ := body["messages"].([]any)
		last, _ := msgs[len(msgs)-1].(map[string]any)
		mu.Lock()
		reqCount++
		uid := targetUID
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		if last["role"] == "tool" {
			sseDelta(w, fl, map[string]any{"content": "I staged a confirmation card for deleting " + uid + "."}, "")
			sseDelta(w, fl, map[string]any{}, "stop")
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			fl.Flush()
			return
		}
		args, _ := json.Marshal(map[string]any{
			"method":  "DELETE",
			"path":    "/api/units/" + uid,
			"summary": "Delete unit " + uid,
		})
		sseDelta(w, fl, map[string]any{
			"tool_calls": []any{map[string]any{
				"index": 0, "id": "call_t2", "type": "function",
				"function": map[string]any{"name": "ark_api_call", "arguments": string(args)},
			}},
		}, "")
		sseDelta(w, fl, map[string]any{}, "tool_calls")
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		fl.Flush()
	}))
	t.Cleanup(modelSrv.Close)
	scopeModelEnv(t, modelSrv.URL)

	srv := startChatTestServer(t, app)
	streamAndCollect := func(hdr map[string]string, msg string) []map[string]any {
		req, err := http.NewRequest("POST", srv.URL+"/api/chat/stream", strings.NewReader(`{"message":"`+msg+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var evs []map[string]any
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var ev map[string]any
			if err := json.Unmarshal([]byte(line), &ev); err == nil {
				evs = append(evs, ev)
			}
		}
		return evs
	}

	// 1. Owner runs streaming turn -> SSE action_proposal emitted, unit NOT deleted yet!
	events := streamAndCollect(ownerHdr, "Please delete "+uid1)
	var proposalID string
	for _, ev := range events {
		if ev["type"] == "action_proposal" {
			prop, _ := ev["proposal"].(map[string]any)
			if prop != nil {
				proposalID, _ = prop["proposal_id"].(string)
				if prop["status"] != "pending" || prop["method"] != "DELETE" || prop["path"] != "/api/units/"+uid1 {
					t.Fatalf("unexpected SSE action_proposal payload: %v", prop)
				}
			}
		}
	}
	if proposalID == "" {
		t.Fatalf("expected action_proposal SSE event in stream, got %v", events)
	}
	// Unit MUST still be active (not archived/deleted) before confirm!
	uBefore := gpuCall(t, app, "GET", "/api/units/"+uid1, nil, ownerHdr)
	if uBefore.code != 200 || uBefore.body["unit"].(map[string]any)["archived"] == true {
		t.Fatalf("Tier 2 executed silently before confirmation: %d %s", uBefore.code, uBefore.raw)
	}
	// Chat history persists action_proposals in meta.
	hist := gpuCall(t, app, "GET", "/api/chat?limit=10", nil, ownerHdr)
	if !strings.Contains(hist.raw, proposalID) || !strings.Contains(hist.raw, `"action_proposals"`) {
		t.Fatalf("persisted chat history missing action_proposals: %s", hist.raw)
	}

	// 2. Another user ("ana") MUST get 403 on inspect, confirm, and cancel!
	if r := gpuCall(t, app, "GET", "/api/chat/proposals/"+proposalID, nil, anaHdr); r.code != 403 {
		t.Fatalf("non-owner GET proposal: want 403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/chat/proposals/"+proposalID+"/confirm", map[string]any{}, anaHdr); r.code != 403 {
		t.Fatalf("non-owner POST confirm: want 403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/chat/proposals/"+proposalID+"/cancel", map[string]any{}, anaHdr); r.code != 403 {
		t.Fatalf("non-owner POST cancel: want 403, got %d %s", r.code, r.raw)
	}

	// 3. Owner confirms -> executes once, unit archived, second confirm returns 409!
	conf1 := gpuCall(t, app, "POST", "/api/chat/proposals/"+proposalID+"/confirm", map[string]any{}, ownerHdr)
	if conf1.code != 200 || conf1.body["ok"] != true {
		t.Fatalf("owner confirm failed: %d %s", conf1.code, conf1.raw)
	}
	if conf1.body["proposal"].(map[string]any)["status"] != "executed" {
		t.Fatalf("expected proposal.status=executed, got %s", conf1.raw)
	}
	uAfter := gpuCall(t, app, "GET", "/api/units/"+uid1, nil, ownerHdr)
	if uAfter.body["unit"].(map[string]any)["archived"] != true {
		t.Fatalf("expected unit archived after confirm, got %s", uAfter.raw)
	}
	// Reloading GET /api/chat refreshes persisted card status to "executed"!
	histAfter := gpuCall(t, app, "GET", "/api/chat?limit=10", nil, ownerHdr)
	if !strings.Contains(histAfter.raw, `"status":"executed"`) && !strings.Contains(histAfter.raw, `"status": "executed"`) {
		t.Fatalf("expected GET /api/chat to refresh proposal status=executed: %s", histAfter.raw)
	}
	// Single-use: second confirm fails with 409 PROPOSAL_ALREADY_RESOLVED!
	conf2 := gpuCall(t, app, "POST", "/api/chat/proposals/"+proposalID+"/confirm", map[string]any{}, ownerHdr)
	if conf2.code != 409 || conf2.errCode() != "PROPOSAL_ALREADY_RESOLVED" {
		t.Fatalf("second confirm: want 409 PROPOSAL_ALREADY_RESOLVED, got %d %s", conf2.code, conf2.raw)
	}

	// 4. Cancel flow: cancel marks cancelled and blocks subsequent confirm.
	mu.Lock()
	targetUID = uid2
	mu.Unlock()
	events2 := streamAndCollect(ownerHdr, "Delete "+uid2)
	var cancelPID string
	for _, ev := range events2 {
		if ev["type"] == "action_proposal" {
			cancelPID, _ = ev["proposal"].(map[string]any)["proposal_id"].(string)
		}
	}
	if cancelPID == "" {
		t.Fatalf("missing cancelPID in stream2")
	}
	canRes := gpuCall(t, app, "POST", "/api/chat/proposals/"+cancelPID+"/cancel", map[string]any{}, ownerHdr)
	if canRes.code != 200 || canRes.body["proposal"].(map[string]any)["status"] != "cancelled" {
		t.Fatalf("cancel failed: %d %s", canRes.code, canRes.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/chat/proposals/"+cancelPID+"/confirm", map[string]any{}, ownerHdr); r.code != 409 {
		t.Fatalf("confirm after cancel: want 409, got %d %s", r.code, r.raw)
	}
	u2After := gpuCall(t, app, "GET", "/api/units/"+uid2, nil, ownerHdr)
	if u2After.body["unit"].(map[string]any)["archived"] == true {
		t.Fatalf("cancelled unit must remain unarchived: %s", u2After.raw)
	}

	// 5. Permission revocation before confirm: ana stages while having write,
	//    owner revokes edit_graph=false, ana confirms -> MUST fail with 403!
	mu.Lock()
	targetUID = uid3
	mu.Unlock()
	events3 := streamAndCollect(anaHdr, "Delete "+uid3)
	var revokePID string
	for _, ev := range events3 {
		if ev["type"] == "action_proposal" {
			revokePID, _ = ev["proposal"].(map[string]any)["proposal_id"].(string)
		}
	}
	if revokePID == "" {
		t.Fatalf("missing revokePID for ana")
	}
	grantUserCaps(t, app, projectID, "ana", "write", map[string]any{"edit_graph": false})
	revRes := gpuCall(t, app, "POST", "/api/chat/proposals/"+revokePID+"/confirm", map[string]any{}, anaHdr)
	if revRes.code != 403 || revRes.errCode() != codeCapabilityForbidden {
		t.Fatalf("confirm after permission revocation: want 403 %s, got %d %s", codeCapabilityForbidden, revRes.code, revRes.raw)
	}
	u3After := gpuCall(t, app, "GET", "/api/units/"+uid3, nil, ownerHdr)
	if u3After.body["unit"].(map[string]any)["archived"] == true {
		t.Fatalf("unit must NOT be deleted after revoked confirm: %s", u3After.raw)
	}
}

func TestAssistantTier3BlockedEvenForOwner(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	model, _ := scopeModel(t, []scriptedCall{
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/workspace/terminals", "body": map[string]any{"command": "id"}}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/open", "body": map[string]any{"path": "."}}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/auth/logout"}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/personal/agent-tokens", "body": map[string]any{"label": "x", "scope": "admin"}}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/org/users", "body": map[string]any{"username": "evil", "password": "Password123!"}}},
		{"ark_api_call", map[string]any{"method": "GET", "path": "/api/server/settings"}},
		{"ark_api_call", map[string]any{"method": "GET", "path": "/api/gpu/admin/servers"}},
		{"ark_api_call", map[string]any{"method": "GET", "path": "/api/assistant/config"}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/chat", "body": map[string]any{"message": "recurse"}}},
		{"ark_api_call", map[string]any{"method": "GET", "path": "/api/unknown-default-deny"}},
	})
	scopeModelEnv(t, model.URL)
	tools := chatTools(t, app, ownerHdr)
	if len(tools) != 10 {
		t.Fatalf("expected 10 tier3 tool attempts, got %d", len(tools))
	}
	for i, step := range tools {
		r := toolResult(step)
		if step["ok"] != false || r["code"] != "FORBIDDEN_TIER3" || r["error"] == nil {
			t.Errorf("tier3 case %d (%v) was NOT blocked with FORBIDDEN_TIER3: %v", i, step["args"], step)
		}
	}
}

func TestAssistantSearchModeAndGoOnlyProposalRoutes(t *testing.T) {
	// 1. GoOnlyRoutes must list all three Tier 2 proposal endpoints.
	wantRoutes := map[string]bool{
		`GET,HEAD goonly:regex:^/api/chat/proposals/([^/]+)$`:          false,
		`POST goonly:regex:^/api/chat/proposals/([^/]+)/confirm$`:      false,
		`POST goonly:regex:^/api/chat/proposals/([^/]+)/cancel$`:       false,
	}
	for _, r := range GoOnlyRoutes {
		key := r.Methods + " " + r.ID
		if _, ok := wantRoutes[key]; ok {
			wantRoutes[key] = true
		}
	}
	for k, seen := range wantRoutes {
		if !seen {
			t.Errorf("GoOnlyRoutes missing %s", k)
		}
	}

	// 2. HTTP POST /api/chat/stream with mode=search (zero-hit fallback) must expose
	//    only read-only search tools and NEVER expose ark_api_call, ark_api_list, or write shortcuts;
	//    meanwhile normal interactive chat DOES expose ark_api_list and ark_api_call.
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	var seenByReq [][]string
	var mu sync.Mutex
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		var names []string
		if ts, ok := body["tools"].([]any); ok {
			for _, it := range ts {
				if fn, _ := it.(map[string]any)["function"].(map[string]any); fn != nil {
					if name, _ := fn["name"].(string); name != "" {
						names = append(names, name)
					}
				}
			}
		}
		mu.Lock()
		seenByReq = append(seenByReq, names)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		sseDelta(w, fl, map[string]any{"content": "Done."}, "stop")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	t.Cleanup(modelSrv.Close)
	scopeModelEnv(t, modelSrv.URL)

	srv := startChatTestServer(t, app)
	runStream := func(payload string) {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/chat/stream", strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", srv.URL)
		for k, v := range ownerHdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("stream status=%d", resp.StatusCode)
		}
	}

	runStream(`{"message":"qqqzzzxxxvvv","mode":"search","query":"qqqzzzxxxvvv"}`)
	runStream(`{"message":"hello interactive assistant"}`)

	mu.Lock()
	defer mu.Unlock()
	if len(seenByReq) != 2 {
		t.Fatalf("expected 2 model requests (search + normal), got %d", len(seenByReq))
	}
	searchTools := seenByReq[0]
	if len(searchTools) == 0 {
		t.Fatalf("expected zero-hit search mode to send read-only fallback tools")
	}
	forbidden := map[string]bool{
		"ark_api_list": true, "ark_api_call": true, "reply_comment": true,
		"create_unit": true, "update_unit": true, "link_units": true,
		"message_agent_session": true,
	}
	for _, name := range searchTools {
		if forbidden[name] {
			t.Errorf("mode=search leaked forbidden tool %q in HTTP stream (all=%v)", name, searchTools)
		}
	}
	normalSet := map[string]bool{}
	for _, name := range seenByReq[1] {
		normalSet[name] = true
	}
	if !normalSet["ark_api_list"] || !normalSet["ark_api_call"] || !normalSet["reply_comment"] {
		t.Errorf("normal interactive stream missing API tools: %v", seenByReq[1])
	}
}

