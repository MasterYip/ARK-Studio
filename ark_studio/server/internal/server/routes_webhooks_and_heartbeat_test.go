// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/heartbeat"
	"arkstudio/go/internal/platform/netguard"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

func postSignedWebhook(t *testing.T, app *App, projectID, provider, eventType, secret string, payload any, tamperSig bool) (int, map[string]any, string) {
	t.Helper()
	rawBytes, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	sig := computeHMACSHA256Hex(secret, rawBytes)
	if tamperSig {
		sig = "0000" + sig[4:]
	}
	req := httptest.NewRequest("POST", webhookInboundPrefix+projectID+"/"+provider, bytes.NewReader(rawBytes))
	req.Host = "127.0.0.1:8765"
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	if provider == "github" {
		req.Header.Set("X-GitHub-Event", eventType)
		req.Header.Set("X-GitHub-Delivery", "deliv-gh-1")
		if secret != "" {
			req.Header.Set("X-Hub-Signature-256", "sha256="+sig)
		}
	} else {
		req.Header.Set("X-Gitea-Event", eventType)
		req.Header.Set("X-Gitea-Delivery", "deliv-gt-1")
		if secret != "" {
			req.Header.Set("X-Gitea-Signature", sig)
		}
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	raw := w.Body.String()
	var parsed map[string]any
	_ = json.Unmarshal([]byte(raw), &parsed)
	return w.Code, parsed, raw
}

func TestWebhooksSecurityMultiPRNoAutoDoneAndPersistentRetry(t *testing.T) {
	app, p := wave2TestApp(t)

	// Create task unit.
	u, err := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
		"type", "task", "title", "Webhook linked task", "status", "open",
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	taskUID := pyjson.Str(u.Value("uid"))

	// 1. Governance red line: action_mode="done" MUST be rejected.
	code, _, raw := wave2JSONReq(t, app, "POST", projectWebhookRulesPath, map[string]any{
		"provider": "github", "event_type": "pull_request", "action_mode": "done", "secret": "whsec_super_secret_123456",
	}, nil)
	if code != 400 || !strings.Contains(raw, "WEBHOOK_FORBIDDEN_DONE") {
		t.Fatalf("expected 400 WEBHOOK_FORBIDDEN_DONE, got %d %s", code, raw)
	}

	// 2. SSRF red line: private/metadata target_url MUST be rejected.
	code, _, raw = wave2JSONReq(t, app, "POST", projectWebhookRulesPath, map[string]any{
		"provider": "github", "event_type": "pull_request", "action_mode": "move_to_review",
		"secret": "whsec_super_secret_123456", "target_url": "http://169.254.169.254/latest/meta-data",
	}, nil)
	if code != 400 || !strings.Contains(raw, "WEBHOOK_SSRF_BLOCKED") {
		t.Fatalf("expected 400 WEBHOOK_SSRF_BLOCKED, got %d %s", code, raw)
	}

	// 3. Create valid GitHub PR rule + Gitea wildcard rule with encrypted secrets.
	ghSecret := "whsec_github_very_secret_987654321"
	gtSecret := "whsec_gitea_very_secret_123456789"
	code, _, raw = wave2JSONReq(t, app, "POST", projectWebhookRulesPath, map[string]any{
		"provider": "github", "event_type": "pull_request", "action_mode": "move_to_review", "secret": ghSecret,
	}, nil)
	if code != 200 || strings.Contains(raw, ghSecret) {
		t.Fatalf("create github rule failed or leaked plaintext secret: %d %s", code, raw)
	}

	// 4. UNIQUE(project_id, provider, event_type) prevents duplicate rules (409).
	code, _, raw = wave2JSONReq(t, app, "POST", projectWebhookRulesPath, map[string]any{
		"provider": "github", "event_type": "pull_request", "action_mode": "link_only", "secret": "another_secret_value",
	}, nil)
	if code != 409 || !strings.Contains(raw, "WEBHOOK_RULE_EXISTS") {
		t.Fatalf("duplicate rule must return 409 WEBHOOK_RULE_EXISTS, got %d %s", code, raw)
	}

	// 5. Inspect raw SQLite file bytes + GET /api/project/webhooks: ZERO plaintext secret!
	dbRaw, err := os.ReadFile(filepath.Join(p.Path, "ark.sqlite3"))
	if err != nil {
		t.Fatalf("read sqlite db: %v", err)
	}
	if bytes.Contains(dbRaw, []byte(ghSecret)) {
		t.Fatal("SECURITY FAILURE: plaintext webhook secret found inside ark.sqlite3")
	}
	code, _, listRaw := wave2JSONReq(t, app, "GET", projectWebhooksPath, nil, nil)
	if code != 200 || strings.Contains(listRaw, ghSecret) {
		t.Fatalf("GET /api/project/webhooks failed or leaked plaintext: %d %s", code, listRaw)
	}

	// 6. Tampered or missing HMAC signature MUST be rejected with 401.
	pr101Open := map[string]any{
		"action": "opened", "number": 101,
		"repository": map[string]any{"full_name": "org/repo"},
		"pull_request": map[string]any{
			"number": 101, "title": "feat: implement " + taskUID + " part 1",
			"state": "open", "merged": false, "html_url": "https://github.com/org/repo/pull/101",
			"head": map[string]any{"ref": "feat/" + taskUID + "-part1"},
			"user": map[string]any{"login": "alice"},
		},
	}
	if code, _, raw = postSignedWebhook(t, app, p.ID(), "github", "pull_request", ghSecret, pr101Open, true); code != 401 {
		t.Fatalf("tampered GitHub signature must return 401, got %d %s", code, raw)
	}
	if code, _, raw = postSignedWebhook(t, app, p.ID(), "github", "pull_request", "", pr101Open, false); code != 401 {
		t.Fatalf("missing GitHub signature must return 401, got %d %s", code, raw)
	}

	// 7. Valid signed PR #101 open -> attaches badge & moves open -> active (Priority 1 match).
	code, res, raw := postSignedWebhook(t, app, p.ID(), "github", "pull_request", ghSecret, pr101Open, false)
	if code != 200 || res["unit_uid"] != taskUID || res["status"] != "active" {
		t.Fatalf("valid PR #101 open: %d %s", code, raw)
	}

	// Open second PR #102 on the same unit.
	pr102Open := map[string]any{
		"action": "opened", "number": 102,
		"repository": map[string]any{"full_name": "org/repo"},
		"pull_request": map[string]any{
			"number": 102, "title": "feat: " + taskUID + " part 2",
			"state": "open", "merged": false, "html_url": "https://github.com/org/repo/pull/102",
			"head": map[string]any{"ref": "feat/" + taskUID + "-part2"},
			"user": map[string]any{"login": "bob"},
		},
	}
	if code, _, raw = postSignedWebhook(t, app, p.ID(), "github", "pull_request", ghSecret, pr102Open, false); code != 200 {
		t.Fatalf("PR #102 open: %d %s", code, raw)
	}

	// 8. Merge ONLY PR #101 -> multi-PR check MUST keep unit active (1/2 merged, all_prs_merged=false)!
	pr101Merged := map[string]any{
		"action": "closed", "number": 101,
		"repository": map[string]any{"full_name": "org/repo"},
		"pull_request": map[string]any{
			"number": 101, "title": "feat: implement " + taskUID + " part 1",
			"state": "closed", "merged": true, "html_url": "https://github.com/org/repo/pull/101",
			"head": map[string]any{"ref": "feat/" + taskUID + "-part1"},
		},
	}
	code, res, raw = postSignedWebhook(t, app, p.ID(), "github", "pull_request", ghSecret, pr101Merged, false)
	if code != 200 || res["all_prs_merged"] != false || res["status"] != "active" {
		t.Fatalf("merging 1 of 2 PRs must stay active: %d %s", code, raw)
	}

	// 9. Merge PR #102 (matched by Priority 3 existing link — omit UID from title/branch!) -> ALL PRs merged -> moves active -> review (NEVER done!).
	pr102Merged := map[string]any{
		"action": "closed", "number": 102,
		"repository": map[string]any{"full_name": "org/repo"},
		"pull_request": map[string]any{
			"number": 102, "title": "part 2 cleanup",
			"state": "closed", "merged": true, "html_url": "https://github.com/org/repo/pull/102",
			"head": map[string]any{"ref": "cleanup-branch"},
		},
	}
	code, res, raw = postSignedWebhook(t, app, p.ID(), "github", "pull_request", ghSecret, pr102Merged, false)
	if code != 200 || res["all_prs_merged"] != true || res["status"] != "review" || res["match_priority"] != float64(3) {
		t.Fatalf("merging final PR must move active -> review via Priority 3: %d %s", code, raw)
	}

	// Verify unit hydrated with BOTH PR badges and status == "review" (NEVER "done").
	code, uResp, raw := wave2JSONReq(t, app, "GET", "/api/units/"+taskUID, nil, nil)
	if code != 200 {
		t.Fatalf("GET unit: %d %s", code, raw)
	}
	uMap := uResp["unit"].(map[string]any)
	if uMap["status"] != "review" {
		t.Fatalf("HARD RED LINE: unit status=%v, want review (never done)", uMap["status"])
	}
	extLinks, _ := uMap["external_links"].([]any)
	if len(extLinks) != 2 {
		t.Fatalf("want 2 hydrated external_links, got %d", len(extLinks))
	}

	// 10. Gitea HMAC signature + outbound persistent retry test.
	var mu sync.Mutex
	outCalls := 0
	failFirst := true
	outSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		outCalls++
		fail := failFirst
		failFirst = false
		mu.Unlock()
		if fail {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer outSrv.Close()
	app.webhooks.mu.Lock()
	app.webhooks.outboundOpts = &netguard.Options{AllowHTTP: true, AllowLoopback: true}
	app.webhooks.mu.Unlock()

	code, _, raw = wave2JSONReq(t, app, "POST", projectWebhookRulesPath, map[string]any{
		"provider": "gitea", "event_type": "push", "action_mode": "link_only",
		"secret": gtSecret, "target_url": outSrv.URL,
	}, nil)
	if code != 200 {
		t.Fatalf("create gitea rule: %d %s", code, raw)
	}
	pushPayload := map[string]any{
		"ref":         "refs/heads/feat/" + taskUID,
		"repository":  map[string]any{"full_name": "org/repo"},
		"commits":     []any{map[string]any{"id": "abcdef123456", "message": "update " + taskUID}},
		"head_commit": map[string]any{"id": "abcdef123456"},
	}
	code, pushRes, raw := postSignedWebhook(t, app, p.ID(), "gitea", "push", gtSecret, pushPayload, false)
	if code != 200 || pushRes["unit_uid"] != taskUID || pushRes["status"] != "review" {
		t.Fatalf("gitea signed push on review unit must keep review (never done): %d %s", code, raw)
	}
	outID, _ := pushRes["outbound_delivery_id"].(string)
	if outID == "" {
		t.Fatalf("expected outbound_delivery_id in %s", raw)
	}
	// First attempt got 503 -> retry_pending. Manual retry hits 200 -> ok!
	code, retryRes, raw := wave2JSONReq(t, app, "POST", "/api/project/webhooks/deliveries/"+outID+"/retry", map[string]any{}, nil)
	if code != 200 || retryRes["ok"] != true {
		t.Fatalf("persistent webhook retry failed: %d %s", code, raw)
	}
	mu.Lock()
	if outCalls != 2 {
		t.Errorf("expected 2 outbound attempts (initial 503 + retry 200), got %d", outCalls)
	}
	mu.Unlock()
}

func TestCodingSessionHeartbeatGuardrailsCoalesceAndGates(t *testing.T) {
	app, p := wave2TestApp(t)

	// Verify coding-session heartbeat saves & runs WITHOUT a project Assistant API key!
	u, err := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
		"type", "task", "title", "Heartbeat guarded task", "status", "active",
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	taskUID := pyjson.Str(u.Value("uid"))

	var mu sync.Mutex
	var delivered []string
	app.heartbeatDeliverOverride = func(_ context.Context, _ heartbeat.WakeEntry, merged string) error {
		mu.Lock()
		delivered = append(delivered, merged)
		mu.Unlock()
		return nil
	}

	// 1. Save coding-session heartbeat task with skip_when_idle + max_daily_runs=2 + max_daily_usd=1.00.
	code, resp, raw := wave2JSONReq(t, app, "POST", schedulesPath, map[string]any{
		"action": "save",
		"task": map[string]any{
			"name": "Roadmap Session Heartbeat", "prompt": "Check roadmap updates",
			"template":    schedules.RoadmapHeartbeatTemplate,
			"target_kind": schedules.TargetSession, "session_id": "s_hb_1", "task_ref": taskUID,
			"skip_when_idle": true, "max_daily_runs": 2, "max_daily_usd": 1.0,
			"coalesce_window_sec": 15, "mode": "suggest", "enabled": true,
			"schedule": map[string]any{"kind": "hours", "every": 6, "tz_offset": 0},
		},
	}, nil)
	if code != 200 {
		t.Fatalf("save coding-session heartbeat without Assistant key failed: %d %s", code, raw)
	}
	tasks := resp["tasks"].([]any)
	taskID := tasks[0].(map[string]any)["id"].(string)

	// 2. First run executes cleanly (no prior activity marker yet).
	f, _ := schedules.Load(p.Path)
	_, task := f.Find(taskID)
	run1, started, err := app.beginSchedule(p, *task, "schedule")
	if err != nil || !started {
		t.Fatalf("beginSchedule 1: started=%v err=%v", started, err)
	}
	app.runSessionSchedule(context.Background(), p, *task, run1)
	mu.Lock()
	if len(delivered) != 1 {
		t.Fatalf("expected 1st run delivered, got %d", len(delivered))
	}
	mu.Unlock()

	// 3. Second run immediately with NO new non-schedule activity -> skip_when_idle skips with 0 tokens / 0 wakes!
	// (Even though run 1 wrote a schedule.run activity log!)
	run2, _, _ := app.beginSchedule(p, *task, "schedule")
	app.runSessionSchedule(context.Background(), p, *task, run2)
	mu.Lock()
	if len(delivered) != 1 {
		t.Fatalf("skip_when_idle must skip with 0 wakes when only schedule.run was logged, got %d", len(delivered))
	}
	mu.Unlock()
	f2, _ := schedules.Load(p.Path)
	if f2.State[taskID].LastStatus != "skipped" || f2.State[taskID].LastSkipReason != "idle" {
		t.Fatalf("expected skipped/idle state, got %+v", f2.State[taskID])
	}

	// 4. Create real project activity -> now skip_when_idle allows run #2!
	_, _ = p.Store.AddComment(context.Background(), taskUID, "New experiment result ready", "comment", nil, "human", "human")
	run3, _, _ := app.beginSchedule(p, *task, "schedule")
	app.runSessionSchedule(context.Background(), p, *task, run3)
	mu.Lock()
	if len(delivered) != 2 {
		t.Fatalf("expected delivery after real activity, got %d", len(delivered))
	}
	mu.Unlock()

	// 5. Third run hits max_daily_runs (2/2) -> skipped automatically!
	_, _ = p.Store.AddComment(context.Background(), taskUID, "Another event", "comment", nil, "human", "human")
	run4, _, _ := app.beginSchedule(p, *task, "schedule")
	app.runSessionSchedule(context.Background(), p, *task, run4)
	f3, _ := schedules.Load(p.Path)
	if f3.State[taskID].LastSkipReason != "max_daily_runs" {
		t.Fatalf("expected max_daily_runs skip after 2 runs, got %+v", f3.State[taskID])
	}

	// 6. Burst 5 wake calls for (s_hb_burst, taskUID) -> coalesce into 1 pending wake!
	for i := 1; i <= 5; i++ {
		code, _, raw = wave2JSONReq(t, app, "POST", schedulesPath, map[string]any{
			"action": "wake", "session_id": "s_hb_burst", "unit_uid": taskUID,
			"summary": "Burst update", "prompt": "Process burst", "coalesce_window_sec": 60,
		}, nil)
		if code != 200 {
			t.Fatalf("wake #%d failed: %d %s", i, code, raw)
		}
	}
	pend := app.heartbeatQueue().Pending(p.ID())
	if len(pend) != 1 || pend[0].CoalescedCount != 5 {
		t.Fatalf("5 burst wakes must coalesce into 1 entry with count=5, got %+v", pend)
	}

	// 7. P0-1 checkout lock held by another live session defers heartbeat delivery!
	_, err = p.Store.CheckoutUnit(context.Background(), taskUID, store.CheckoutReq{
		SessionID: "s_other_agent", Actor: "agent-other", TTL: 10 * time.Minute,
	}, nil)
	if err != nil {
		t.Fatalf("CheckoutUnit: %v", err)
	}
	res := app.checkHeartbeatCheckout(context.Background(), heartbeat.WakeEntry{
		ProjectID: p.ID(), SessionID: "s_hb_burst", UnitUID: taskUID,
	})
	if res.Allowed || !res.Defer || !strings.Contains(res.Reason, "unit_checked_out") {
		t.Fatalf("expected checkout conflict defer, got %+v", res)
	}

	// 8. Verify webhook GoOnlyRoutes are registered.
	for _, want := range []string{
		"goonly:exact:" + projectWebhooksPath,
		"goonly:exact:" + projectWebhookRulesPath,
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

func TestWebhooksPriority2IssueMatchFiltersUpdateDeleteAndLongUTF8Retry(t *testing.T) {
	app, p := wave2TestApp(t)
	u, err := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
		"type", "task", "title", "Issue linked task", "status", "open",
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	taskUID := pyjson.Str(u.Value("uid"))

	// Outbound receiver asserting every retried body is valid UTF-8 JSON.
	var mu sync.Mutex
	var receivedBodies [][]byte
	failFirst := true
	outSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		mu.Lock()
		receivedBodies = append(receivedBodies, append([]byte(nil), buf.Bytes()...))
		fail := failFirst
		failFirst = false
		mu.Unlock()
		if fail {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer outSrv.Close()
	app.webhooks.mu.Lock()
	app.webhooks.outboundOpts = &netguard.Options{AllowHTTP: true, AllowLoopback: true}
	app.webhooks.mu.Unlock()

	secret := "whsec_prio2_secret_xyz"
	code, created, raw := wave2JSONReq(t, app, "POST", projectWebhookRulesPath, map[string]any{
		"provider": "github", "event_type": "*", "action_mode": "move_to_active",
		"repo_filter": "org/target", "secret": secret, "target_url": outSrv.URL,
	}, nil)
	if code != 200 {
		t.Fatalf("create wildcard rule: %d %s", code, raw)
	}
	ruleID := created["rule"].(map[string]any)["id"].(string)

	// Update rule without resending secret -> sealed secret must be preserved!
	code, _, raw = wave2JSONReq(t, app, "POST", projectWebhookRulesPath, map[string]any{
		"id": ruleID, "provider": "github", "event_type": "*", "action_mode": "move_to_active",
		"repo_filter": "org/target", "target_url": outSrv.URL,
	}, nil)
	if code != 200 {
		t.Fatalf("update rule preserving secret: %d %s", code, raw)
	}

	// Ping event verified cleanly.
	if code, res, raw := postSignedWebhook(t, app, p.ID(), "github", "ping", secret, map[string]any{"zen": "keep it simple"}, false); code != 200 || res["event"] != "ping" {
		t.Fatalf("ping failed: %d %s", code, raw)
	}

	// Repo filter mismatch is ignored safely.
	code, res, raw := postSignedWebhook(t, app, p.ID(), "github", "issues", secret, map[string]any{
		"action": "opened", "repository": map[string]any{"full_name": "org/other"},
		"issue": map[string]any{"number": 42, "title": taskUID + " wrong repo", "state": "open"},
	}, false)
	if code != 200 || res["ignored"] != true || res["reason"] != "repo_filter_mismatch" {
		t.Fatalf("repo_filter mismatch should be ignored: %d %s", code, raw)
	}

	// Bind Issue #42 to taskUID via issues event (Priority 1).
	longTitle := strings.Repeat("中文长标题测试多字节安全截断", 35) // > 1200 bytes UTF-8
	code, res, raw = postSignedWebhook(t, app, p.ID(), "github", "issues", secret, map[string]any{
		"action": "opened", "repository": map[string]any{"full_name": "org/target"},
		"issue": map[string]any{
			"number": 42, "title": taskUID + " " + longTitle, "state": "open",
			"html_url": "https://github.com/org/target/issues/42",
		},
	}, false)
	if code != 200 || res["unit_uid"] != taskUID || res["match_priority"] != float64(1) {
		t.Fatalf("issues event bind failed: %d %s", code, raw)
	}
	outID, _ := res["outbound_delivery_id"].(string)
	if outID == "" {
		t.Fatalf("expected outbound_delivery_id on issues event: %s", raw)
	}

	// Manual retry of long UTF-8 outbound payload must deliver valid JSON!
	code, retryRes, raw := wave2JSONReq(t, app, "POST", "/api/project/webhooks/deliveries/"+outID+"/retry", map[string]any{}, nil)
	if code != 200 || retryRes["ok"] != true {
		t.Fatalf("retry long UTF-8 outbound failed: %d %s", code, raw)
	}
	mu.Lock()
	if len(receivedBodies) != 2 {
		t.Fatalf("expected 2 outbound deliveries, got %d", len(receivedBodies))
	}
	var parsedOut map[string]any
	if err := json.Unmarshal(receivedBodies[1], &parsedOut); err != nil {
		t.Fatalf("retried outbound body is NOT valid JSON (%v): %q", err, string(receivedBodies[1]))
	}
	mu.Unlock()

	// Priority 2 match: PR omits ARK UID everywhere, only references "Fixes #42".
	code, res, raw = postSignedWebhook(t, app, p.ID(), "github", "pull_request", secret, map[string]any{
		"action": "opened", "repository": map[string]any{"full_name": "org/target"},
		"pull_request": map[string]any{
			"number": 77, "title": "Fix bug without uid", "body": "Fixes #42 cleanly",
			"state": "open", "merged": false, "html_url": "https://github.com/org/target/pull/77",
			"head": map[string]any{"ref": "fix/issue-42"},
		},
	}, false)
	if code != 200 || res["unit_uid"] != taskUID || res["match_priority"] != float64(2) || res["status"] != "active" {
		t.Fatalf("expected Priority 2 match via Fixes #42 -> active: %d %s", code, raw)
	}

	// Delete rule cleanly.
	code, _, raw = wave2JSONReq(t, app, "DELETE", "/api/project/webhooks/rules/"+ruleID, nil, nil)
	if code != 200 {
		t.Fatalf("DELETE webhook rule failed: %d %s", code, raw)
	}
}

func TestHeartbeatBudgetDropMaxDailyUSDCancelWakeAndExactEntryStatus(t *testing.T) {
	app, p := wave2TestApp(t)
	u, err := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
		"type", "task", "title", "Heartbeat budget & exact status", "status", "active",
	), "tester", store.Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	taskUID := pyjson.Str(u.Value("uid"))

	// 1. Cancel wake + cross-project isolation.
	q := app.heartbeatQueue()
	wOther, _ := q.Enqueue(heartbeat.WakeRequest{
		ProjectID: "prj_foreign", SessionID: "s_f", UnitUID: "T-9", Prompt: "foreign", CoalesceWindow: time.Minute,
	})
	code, _, raw := wave2JSONReq(t, app, "POST", schedulesPath, map[string]any{
		"action": "cancel_wake", "id": wOther.ID,
	}, nil)
	if code != 404 {
		t.Fatalf("cancel_wake across projects must return 404, got %d %s", code, raw)
	}
	wMine, _ := q.Enqueue(heartbeat.WakeRequest{
		ProjectID: p.ID(), SessionID: "s_m", UnitUID: taskUID, Prompt: "mine", CoalesceWindow: time.Minute,
	})
	code, _, raw = wave2JSONReq(t, app, "POST", schedulesPath, map[string]any{
		"action": "cancel_wake", "id": wMine.ID,
	}, nil)
	if code != 200 {
		t.Fatalf("cancel_wake own entry failed: %d %s", code, raw)
	}
	_ = q.Cancel(wOther.ID)

	// 2. Exact entry status when an unrelated queue entry succeeds while our task's entry is deferred by checkout lock!
	_, err = p.Store.CheckoutUnit(context.Background(), taskUID, store.CheckoutReq{
		SessionID: "s_lock_holder", Actor: "other", TTL: 10 * time.Minute,
	}, nil)
	if err != nil {
		t.Fatalf("CheckoutUnit: %v", err)
	}
	deliveredOther := 0
	app.heartbeatDeliverOverride = func(_ context.Context, entry heartbeat.WakeEntry, _ string) error {
		if entry.SessionID == "s_unrelated" {
			deliveredOther++
		}
		return nil
	}
	// Enqueue an unrelated immediate wake that WILL be delivered during the same Drain.
	q.Enqueue(heartbeat.WakeRequest{
		ProjectID: p.ID(), SessionID: "s_unrelated", Prompt: "unrelated", CoalesceWindow: -1,
	})
	code, resp, raw := wave2JSONReq(t, app, "POST", schedulesPath, map[string]any{
		"action": "save",
		"task": map[string]any{
			"name": "Locked Task Heartbeat", "prompt": "Check locked task",
			"target_kind": schedules.TargetSession, "session_id": "s_hb_blocked", "task_ref": taskUID,
			"max_daily_runs": 5, "max_daily_usd": 1.0, "enabled": true,
			"schedule": map[string]any{"kind": "hours", "every": 6, "tz_offset": 0},
		},
	}, nil)
	if code != 200 {
		t.Fatalf("save schedule: %d %s", code, raw)
	}
	taskID := resp["tasks"].([]any)[0].(map[string]any)["id"].(string)
	f, _ := schedules.Load(p.Path)
	_, task := f.Find(taskID)
	run1, _, _ := app.beginSchedule(p, *task, "schedule")
	app.runSessionSchedule(context.Background(), p, *task, run1)
	if deliveredOther != 1 {
		t.Fatalf("expected unrelated entry delivered, got %d", deliveredOther)
	}
	fAfter, _ := schedules.Load(p.Path)
	if fAfter.State[taskID].LastStatus != "skipped" || fAfter.State[taskID].DailyRuns != 0 {
		t.Fatalf("deferred entry must NOT be misreported as ok when unrelated entry delivered: %+v", fAfter.State[taskID])
	}

	// 3. Record $1.50 spend on project -> max_daily_usd ($1.00) skips schedule & hard budget drops heartbeat wake!
	code, _, raw = wave2JSONReq(t, app, "POST", costBudgetsPath, map[string]any{
		"action": "upsert", "scope": "unit", "unit_uid": taskUID,
		"period": "total", "usd_warn": 0.5, "usd_hard_limit": 1.0, "enabled": true,
	}, nil)
	if code != 200 {
		t.Fatalf("upsert budget: %d %s", code, raw)
	}
	code, _, raw = wave2JSONReq(t, app, "POST", costEventsPath, map[string]any{
		"event_key": "ev_hb_over", "unit_uid": taskUID, "model": "claude-sonnet-4",
		"input_tokens": 1000, "native_cost_usd": 1.5,
	}, nil)
	if code != 200 {
		t.Fatalf("record cost event: %d %s", code, raw)
	}
	run2, _, _ := app.beginSchedule(p, *task, "schedule")
	app.runSessionSchedule(context.Background(), p, *task, run2)
	fBudget, _ := schedules.Load(p.Path)
	if fBudget.State[taskID].LastSkipReason != "max_daily_usd" {
		t.Fatalf("expected max_daily_usd skip, got %+v", fBudget.State[taskID])
	}
	dropRes := app.checkHeartbeatBudget(context.Background(), heartbeat.WakeEntry{
		ProjectID: p.ID(), SessionID: "s_hb_blocked", UnitUID: taskUID,
	})
	if dropRes.Allowed || !dropRes.Drop || !strings.Contains(dropRes.Reason, "budget_hard_limit") {
		t.Fatalf("expected budget hard limit drop on heartbeat, got %+v", dropRes)
	}
}
