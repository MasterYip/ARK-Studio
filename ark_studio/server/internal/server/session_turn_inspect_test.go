// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

func TestParseTurnInspectJSON(t *testing.T) {
	t.Parallel()
	// 1. Fenced JSON with blocked status normalizes to waiting + blocked detail + merged D-xxxx.
	raw := "```json\n{\"status\":\"blocked\",\"reason\":\"缺少生产环境 SSH 密钥\",\"questions\":[\"请提供生产环境部署密钥或先在跳板机授权\"]}\n```"
	res, err := parseTurnInspectJSON(raw, "已在 D-0199 记录问题，缺少密钥。")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Outcome != "waiting" || res.Detail != "blocked" || res.InspectedBy != "assistant" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(res.Questions) != 1 || len(res.Decisions) != 1 || res.Decisions[0] != "D-0199" {
		t.Fatalf("unexpected questions/decisions: %+v", res)
	}

	// 2. Done clears questions.
	res2, err := parseTurnInspectJSON(`{"status":"done","reason":"已完成","questions":["ignored"]}`, "完成")
	if err != nil || res2.Outcome != "done" || len(res2.Questions) != 0 {
		t.Fatalf("expected clean done verdict, got %+v err=%v", res2, err)
	}

	// 3. Invalid JSON or unknown status returns error so regex fallback stays intact.
	if _, err := parseTurnInspectJSON("not json at all", "hello"); err == nil {
		t.Fatal("expected error for non-JSON output")
	}
	if _, err := parseTurnInspectJSON(`{"status":"mystery"}`, "hello"); err == nil {
		t.Fatal("expected error for unknown status")
	}
}

func TestInspectSessionTurnWithMockRunnerAndUnconfiguredFallback(t *testing.T) {
	app := &App{}
	in := sessions.TurnInspectInput{
		SessionID:      "s_1",
		Title:          "Deploy check",
		LastUserText:   "帮我检查能否发版",
		LastAnswerText: "检查通过，请确认是否现在发布 v2.3.5。",
		TextHash:       "abc123",
	}

	// Without runner in tests, inspectSessionTurn silently returns (nil, nil) so regex fallback stays active.
	if res, err := app.inspectSessionTurn(context.Background(), in); res != nil || err != nil {
		t.Fatalf("expected silent nil fallback without runner, got res=%+v err=%v", res, err)
	}

	prev := turnInspectRunner
	defer func() { turnInspectRunner = prev }()
	turnInspectRunner = func(_ context.Context, systemPrompt, userPrompt string, _ *pyjson.Object, maxOut int, timeoutSecs int) (string, int64, error) {
		if systemPrompt == "" || userPrompt == "" || maxOut != turnInspectMaxOutput || timeoutSecs != turnInspectTimeoutSecs {
			t.Fatalf("unexpected runner args: maxOut=%d timeout=%d", maxOut, timeoutSecs)
		}
		return `{"status":"waiting","reason":"等待确认是否发布 v2.3.5","questions":["是否现在发布 v2.3.5？"]}`, 120, nil
	}

	res, err := app.inspectSessionTurn(context.Background(), in)
	if err != nil || res == nil {
		t.Fatalf("expected valid result, got res=%+v err=%v", res, err)
	}
	if res.Outcome != "waiting" || res.InspectedBy != "assistant" || len(res.Questions) != 1 {
		t.Fatalf("unexpected verdict: %+v", res)
	}
}

func TestTurnInspectInjectsPendingHomeItemsFromRealApp(t *testing.T) {
	w := newJobWakeApp(t)
	rc := &reqCtx{app: w.app, ctx: context.Background()}
	p, err := rc.projectByID(w.pid)
	if err != nil {
		t.Fatal(err)
	}
	sess := w.startSession(t, "submit plan")
	ctx := store.WithActivitySession(context.Background(), func() (string, string) { return sess.ID, "header" })
	created, err := p.Store.CreateUnit(ctx, pyjson.NewObject(
		"type", "task",
		"title", "Release v2.4 plan",
		"status", "review",
		"review_kind", "approval",
		"review_note", "请审批发布计划 [Plan](#plan)，确认无误后我将开始执行发布流程。",
		"body", "## Plan\nShip it.",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid := pyjson.Str(created.Value("uid"))

	var capturedPrompt string
	prev := turnInspectRunner
	defer func() { turnInspectRunner = prev }()
	turnInspectRunner = func(_ context.Context, _ string, userPrompt string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		capturedPrompt = userPrompt
		return `{"status":"done","detail":"covered_by_needs_you","reason":"计划审批已推送到首页待你处理","questions":[]}`, 95, nil
	}

	res, err := w.app.inspectSessionTurn(context.Background(), sessions.TurnInspectInput{
		SessionID:      sess.ID,
		ProjectID:      p.ID(),
		Title:          "Release",
		LastAnswerText: "已提交计划 " + uid + "，请在待你处理中审批。",
		TextHash:       "h1",
	})
	if err != nil || res == nil {
		t.Fatalf("inspectSessionTurn failed: res=%+v err=%v", res, err)
	}
	if !strings.Contains(capturedPrompt, "Pending Home Needs-you items") || !strings.Contains(capturedPrompt, uid) {
		t.Fatalf("expected Pending Home Needs-you items containing %s in prompt, got:\n%s", uid, capturedPrompt)
	}
	if res.Outcome != "done" || res.Detail != "covered_by_needs_you" || len(res.Questions) != 0 {
		t.Fatalf("expected covered_by_needs_you done verdict, got %+v", res)
	}
}

func TestWaitingCoveredByCardsDedupRules(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 5, 0, 0, 0, time.UTC)
	turnAt := now.Format(time.RFC3339)
	recentSince := now.Add(-3 * time.Minute).Format(time.RFC3339)
	staleSince := now.Add(-2 * time.Hour).Format(time.RFC3339)

	recentReviewCard := store.NeedsCard{
		Kind: "review", Ref: "T-0477", Title: "Patrol dedup",
		Items: []store.NeedsMark{{Key: "u:T-0477", Since: recentSince, Writer: store.Writer{Session: "s_sess1"}}},
	}
	staleReviewCard := store.NeedsCard{
		Kind: "review", Ref: "T-0400", Title: "Yesterday plan",
		Items: []store.NeedsMark{{Key: "u:T-0400", Since: staleSince, Writer: store.Writer{Session: "s_sess2"}}},
	}
	rgCard := store.NeedsCard{
		Kind: "review_group", Ref: "RG-84", Title: "Deliver T-0475 + F-0085",
		Members: []store.NeedsCardMember{{UID: "T-0475"}, {UID: "F-0085"}},
		Items:   []store.NeedsMark{{Key: "rg:RG-84", Since: staleSince, Writer: store.Writer{Session: "s_other"}}},
	}
	cards := []store.NeedsCard{recentReviewCard, staleReviewCard, rgCard}

	// 1. Regex fallback mentioning open RG-84 -> suppressed.
	if !waitingCoveredByCards(sessions.Finish{
		ID: "s_any", Outcome: "waiting", At: turnAt, InspectedBy: "regex_fallback",
		Reason: "请审批 RG-84 吗？", Questions: []string{"请验收 RG-84"},
	}, cards) {
		t.Fatal("expected waiting mentioning open RG-84 to be suppressed")
	}

	// 2. Regex fallback where same session pushed an open review 3m before turn end -> suppressed.
	if !waitingCoveredByCards(sessions.Finish{
		ID: "s_sess1", Outcome: "waiting", At: turnAt, InspectedBy: "regex_fallback",
		Reason: "请确认是否批准计划？", Questions: []string{"请确认是否批准计划？"},
	}, cards) {
		t.Fatal("expected waiting from session that just pushed an open review to be suppressed")
	}

	// 3. Stale review from 2h ago must NOT swallow a fresh direct chat question that doesn't cite it.
	if waitingCoveredByCards(sessions.Finish{
		ID: "s_sess2", Outcome: "waiting", At: turnAt, InspectedBy: "regex_fallback",
		Reason: "顺便问下，是否升级 Node 22？", Questions: []string{"是否升级 Node 22？"},
	}, cards) {
		t.Fatal("stale review from 2h ago must not suppress a fresh direct chat question")
	}

	// 4. Assistant-verified waiting (confirmed uncovered extra chat question) is NEVER suppressed.
	if waitingCoveredByCards(sessions.Finish{
		ID: "s_sess1", Outcome: "waiting", At: turnAt, InspectedBy: "assistant",
		Reason: "对话里额外询问了数据库选型", Questions: []string{"是否改用 SQLite？"},
	}, cards) {
		t.Fatal("assistant-verified uncovered chat waiting must not be suppressed")
	}

	// 5. No open Home cards -> never suppressed.
	if waitingCoveredByCards(sessions.Finish{
		ID: "s_sess3", Outcome: "waiting", At: turnAt, InspectedBy: "regex_fallback",
		Reason: "直接问：要现在发版吗？", Questions: []string{"要现在发版吗？"},
	}, nil) {
		t.Fatal("direct chat question with no Home cards must not be suppressed")
	}
}
