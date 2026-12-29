// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/sqlitedb"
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
		if systemPrompt == "" || userPrompt == "" || maxOut != 0 || timeoutSecs != 60 {
			t.Fatalf("unexpected default unlimited runner args: maxOut=%d timeout=%d", maxOut, timeoutSecs)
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

func TestTurnInspectFallbackClassificationAndFailureBuckets(t *testing.T) {
	t.Parallel()
	for _, wantReview := range []string{
		"请审批方案并确认是否提审",
		"Please approve the rollout",
		"Waiting for approval on release",
		"Submit the plan before executing",
		"请验收成果",
		"请确认计划",
		"等待审批中",
		"是否通过？",
	} {
		rev, err := parseTurnInspectJSON(`{"status":"waiting","violation_kind":"","reason":"`+wantReview+`"}`, wantReview)
		if err != nil || rev.ViolationKind != "unpushed_review" {
			t.Fatalf("reason %q: expected unpushed_review fallback, got %+v err=%v", wantReview, rev, err)
		}
	}
	for _, nonReview := range []string{
		"方案已整理完成",
		"验收通过",
		"Code review completed",
		"Already approved earlier",
		"Please explain the discrepancy",
	} {
		got, err := parseTurnInspectJSON(`{"status":"waiting","violation_kind":"","reason":"`+nonReview+`"}`, nonReview)
		if err != nil || got.ViolationKind != "" {
			t.Fatalf("reason %q: expected empty fallback (not unpushed_review), got %+v err=%v", nonReview, got, err)
		}
	}
	q, err := parseTurnInspectJSON(`{"status":"waiting","violation_kind":"","reason":"请确认选择 A 还是 B"}`, "选哪个？")
	if err != nil || q.ViolationKind != "unpushed_question" {
		t.Fatalf("expected unpushed_question fallback, got %+v err=%v", q, err)
	}
	if !strings.Contains(turnInspectSystemPrompt, "Settings › Setup") || !strings.Contains(turnInspectSystemPrompt, "Recently handled Home items") {
		t.Fatal("turnInspectSystemPrompt must exclude Settings › Setup proposals and Recently handled Home items")
	}
	if b := classifyTurnInspectFailure("", "length", nil); b != "truncated_length" {
		t.Fatalf("got %q, want truncated_length", b)
	}
	if b := classifyTurnInspectFailure("   ", "stop", nil); b != "empty_content" {
		t.Fatalf("got %q, want empty_content", b)
	}
	if b := classifyTurnInspectFailure("plain text", "stop", nil); b != "no_json" {
		t.Fatalf("got %q, want no_json", b)
	}
	if b := classifyTurnInspectFailure("", "", context.DeadlineExceeded); b != "timeout" {
		t.Fatalf("got %q, want timeout", b)
	}
}

func TestCollectPendingHomeItemsPriorityAndMax24(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	var cards []store.NeedsCard
	// 28 session cards in oldest-first order (indices 0..27).
	for i := 0; i < 28; i++ {
		ref := fmt.Sprintf("T-%04d", 100+i)
		since := store.MarkTimeOf(base.Add(time.Duration(i) * time.Minute))
		cards = append(cards, store.NeedsCard{
			Kind:  "review",
			Ref:   ref,
			Title: "Session card " + ref,
			Items: []store.NeedsMark{{Key: "u:" + ref, Since: since, Writer: store.Writer{Session: "s_main"}}},
		})
	}
	// Two explicit ref hits placed at the end: one from another session, one from this session (older).
	cards = append(cards,
		store.NeedsCard{
			Kind:  "review",
			Ref:   "T-0901",
			Title: "Other session mentioned",
			Items: []store.NeedsMark{{Key: "u:T-0901", Since: store.MarkTimeOf(base.Add(-5 * time.Hour)), Writer: store.Writer{Session: "s_other"}}},
		},
		store.NeedsCard{
			Kind:  "review",
			Ref:   "T-0902",
			Title: "Same session mentioned",
			Items: []store.NeedsMark{{Key: "u:T-0902", Since: store.MarkTimeOf(base.Add(-6 * time.Hour)), Writer: store.Writer{Session: "s_main"}}},
		},
	)

	got := collectPendingHomeItems(cards, "s_main", "Please check T-0901 and T-0902.")
	if len(got) != 24 {
		t.Fatalf("expected 24 items (pendingHomeItemsMax), got %d", len(got))
	}
	// Priority: (refHit desc, bySession desc, Since desc).
	if got[0].Ref != "T-0902" || !got[0].BySession {
		t.Fatalf("expected T-0902 (refHit+bySession) first, got %+v", got[0])
	}
	if got[1].Ref != "T-0901" || got[1].BySession {
		t.Fatalf("expected T-0901 (refHit) second, got %+v", got[1])
	}
	// Remaining 22 slots must be the newest 22 session cards (T-0127 down to T-0106).
	if got[2].Ref != "T-0127" || got[23].Ref != "T-0106" {
		t.Fatalf("expected T-0127..T-0106 in slots 2..23, got %s..%s", got[2].Ref, got[23].Ref)
	}
}

func TestTurnInspectRecentlyHandledT1151T1152ScenarioAndComplianceCovered(t *testing.T) {
	w := newJobWakeApp(t)
	rc := &reqCtx{app: w.app, ctx: context.Background()}
	p, err := rc.projectByID(w.pid)
	if err != nil {
		t.Fatal(err)
	}
	sess := w.startSession(t, "submit plans")
	agentCtx := store.WithActivitySession(context.Background(), func() (string, string) { return sess.ID, "header" })

	// 1. Submit two approval reviews (T-1151 / T-1152 analog), then accept them 10s after turnAt.
	u1, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject(
		"type", "task", "title", "Plan A", "status", "review", "review_kind", "approval",
		"review_note", "Please approve the rollout plan in [Plan](#plan) before execution.", "body", "## Plan\nA",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject(
		"type", "task", "title", "Plan B", "status", "review", "review_kind", "approval",
		"review_note", "Please approve the rollout plan in [Plan](#plan) before execution.", "body", "## Plan\nB",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid1, uid2 := pyjson.Str(u1.Value("uid")), pyjson.Str(u2.Value("uid"))
	if _, err := p.Store.UpdateUnit(context.Background(), uid1, pyjson.NewObject("status", "active"), "assistant", store.Who{}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Store.UpdateUnit(context.Background(), uid2, pyjson.NewObject("status", "active"), "user", store.Who{}); err != nil {
		t.Fatal(err)
	}

	// 2. Create and accept/close a review group initiated by this session.
	u3, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject(
		"type", "task", "title", "RG Member", "status", "review", "review_kind", "acceptance",
		"review_note", "Please check the delivered output in [Out](#out) for acceptance.", "body", "## Out\nok",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	u3b, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject(
		"type", "task", "title", "RG Member B", "status", "review", "review_kind", "acceptance",
		"review_note", "Please check the delivered output in [Out](#out) for acceptance.", "body", "## Out\nok",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid3, uid3b := pyjson.Str(u3.Value("uid")), pyjson.Str(u3b.Value("uid"))
	rg, err := p.Store.CreateReviewGroup(agentCtx, pyjson.NewObject(
		"title", "Accepted RG", "review_note", "Please verify both members starting at [M]("+uid3+"#out).", "members", []any{uid3, uid3b},
	), "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	rgRef := pyjson.Str(rg.Value("id"))
	if _, err := p.Store.DecideReviewGroup(context.Background(), rgRef, pyjson.NewObject("action", "accept", "note", "LGTM"), "user", "user", store.Who{}); err != nil {
		t.Fatal(err)
	}

	// 3. Create and resolve a decision.
	dec, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject(
		"type", "decision", "title", "Choose DB", "status", "open", "body", "SQLite vs Postgres",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	decUID := pyjson.Str(dec.Value("uid"))
	if _, err := p.Store.UpdateUnit(context.Background(), decUID, pyjson.NewObject("status", "done"), "user", store.Who{}); err != nil {
		t.Fatal(err)
	}

	// 4. Stale review closed 2h ago must NOT appear in Recently handled Home items.
	staleUnit, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject(
		"type", "task", "title", "Stale Plan", "status", "review", "review_kind", "approval",
		"review_note", "Please approve the older plan in [Plan](#plan) before execution.", "body", "## Plan\nOld",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	staleUID := pyjson.Str(staleUnit.Value("uid"))
	if _, err := p.Store.UpdateUnit(context.Background(), staleUID, pyjson.NewObject("status", "active"), "user", store.Who{}); err != nil {
		t.Fatal(err)
	}
	staleAt := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	if err := p.Store.DB.Write(context.Background(), func(q sqlitedb.Querier) error {
		if _, err := q.ExecContext(context.Background(),
			"UPDATE review_rounds SET closed_at = ? WHERE unit_id = (SELECT id FROM units WHERE uid = ?)",
			staleAt, staleUID); err != nil {
			return err
		}
		_, err := q.ExecContext(context.Background(),
			"UPDATE activity SET at = ? WHERE unit_id = (SELECT id FROM units WHERE uid = ?)",
			staleAt, staleUID)
		return err
	}, nil); err != nil {
		t.Fatal(err)
	}

	// 5. Legacy unit.needs transition (from review -> active) with no review_rounds row still appears.
	legacyUnit, err := p.Store.CreateUnit(agentCtx, pyjson.NewObject(
		"type", "task", "title", "Legacy Review Unit", "status", "active",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	legacyUID := pyjson.Str(legacyUnit.Value("uid"))
	nowISO := time.Now().UTC().Format(time.RFC3339)
	if err := p.Store.DB.Write(context.Background(), func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(context.Background(),
			`INSERT INTO activity(at, actor, action, unit_id, detail_json)
			 VALUES (?, 'user', 'unit.needs', (SELECT id FROM units WHERE uid = ?), ?)`,
			nowISO, legacyUID, `{"uid":"`+legacyUID+`","from":"review","to":"active"}`)
		return err
	}, nil); err != nil {
		t.Fatal(err)
	}

	turnAt := time.Now().UTC().Add(-10 * time.Second).Format(time.RFC3339)
	var capturedSys, capturedUser string
	prev := turnInspectRunner
	defer func() { turnInspectRunner = prev }()
	turnInspectRunner = func(_ context.Context, sysPrompt, userPrompt string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		capturedSys, capturedUser = sysPrompt, userPrompt
		return `{"status":"done","detail":"covered_by_needs_you","reason":"已提交且刚被接受","questions":[]}`, 80, nil
	}

	res, err := w.app.inspectSessionTurn(context.Background(), sessions.TurnInspectInput{
		SessionID:      sess.ID,
		ProjectID:      p.ID(),
		TurnAt:         turnAt,
		LastAnswerText: "已提审，请审批。",
		TextHash:       "h_recent",
	})
	if err != nil || res == nil || res.Outcome != "done" {
		t.Fatalf("expected done verdict, got res=%+v err=%v", res, err)
	}
	if !strings.Contains(capturedSys, "Recently handled Home items") {
		t.Fatalf("system prompt missing recently-handled instruction")
	}
	if !strings.Contains(capturedUser, "Recently handled Home items (already accepted/decided within the last 30m):") {
		t.Fatalf("user prompt missing recently-handled section:\n%s", capturedUser)
	}
	for _, want := range []string{uid1, uid2, rgRef, decUID, legacyUID} {
		if !strings.Contains(capturedUser, want) {
			t.Fatalf("expected %s in Recently handled section:\n%s", want, capturedUser)
		}
	}
	if strings.Contains(capturedUser, staleUID) {
		t.Fatalf("stale item %s (2h old) must not appear in Recently handled section:\n%s", staleUID, capturedUser)
	}

	// Verify complianceCovered suppresses unpushed_review and unpushed_question for recently handled items,
	// while ignoring announcement_only and unrelated sessions.
	if !w.app.complianceCovered(sess.ID, p.ID(), "unpushed_review", turnAt, "Please approve.", nil) {
		t.Fatal("expected complianceCovered=true for unpushed_review right after acceptance")
	}
	if !w.app.complianceCovered(sess.ID, p.ID(), "unpushed_question", turnAt, "Please decide.", nil) {
		t.Fatal("expected complianceCovered=true for unpushed_question right after decision resolved")
	}
	if w.app.complianceCovered(sess.ID, p.ID(), "announcement_only", turnAt, "I will do X.", nil) {
		t.Fatal("complianceCovered must return false for announcement_only")
	}
	if w.app.complianceCovered("s_unrelated", p.ID(), "unpushed_review", turnAt, "No UIDs mentioned.", nil) {
		t.Fatal("unrelated session without matching UIDs must not be suppressed")
	}
	if !w.app.complianceCovered("s_unrelated", p.ID(), "unpushed_review", turnAt, "About "+uid3, nil) {
		t.Fatal("explicit member UID of recently accepted RG must cover unpushed_review")
	}

	// Open review group pushed by this session within 15m covers unpushed_review even without repeating RG-* in chat.
	sess2 := w.startSession(t, "open rg")
	rgCtx := store.WithActivitySession(context.Background(), func() (string, string) { return sess2.ID, "header" })
	u4, err := p.Store.CreateUnit(rgCtx, pyjson.NewObject(
		"type", "task", "title", "Open RG Member", "status", "review", "review_kind", "acceptance",
		"review_note", "Please check the delivered output in [Out](#out) for acceptance.", "body", "## Out\nok",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	u4b, err := p.Store.CreateUnit(rgCtx, pyjson.NewObject(
		"type", "task", "title", "Open RG Member B", "status", "review", "review_kind", "acceptance",
		"review_note", "Please check the delivered output in [Out](#out) for acceptance.", "body", "## Out\nok",
	), "agent:alice", store.Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid4, uid4b := pyjson.Str(u4.Value("uid")), pyjson.Str(u4b.Value("uid"))
	if _, err := p.Store.CreateReviewGroup(rgCtx, pyjson.NewObject(
		"title", "Open RG", "review_note", "Please verify both open members starting at [M]("+uid4+"#out).", "members", []any{uid4, uid4b},
	), "agent:alice"); err != nil {
		t.Fatal(err)
	}
	if !w.app.complianceCovered(sess2.ID, p.ID(), "unpushed_review", turnAt, "Submitted the review group.", nil) {
		t.Fatal("open review_group pushed by session within 15m must cover unpushed_review even without repeating RG-*")
	}
	if w.app.complianceCovered(sess2.ID, p.ID(), "unpushed_question", turnAt, "Which database?", nil) {
		t.Fatal("open review_group must NOT cover unpushed_question")
	}
}

func TestTurnInspectEditWithoutApprovalWarningAndPatchEndpoint(t *testing.T) {
	w := newJobWakeApp(t)
	sess := w.startSession(t, "edit code")
	prev := turnInspectRunner
	defer func() { turnInspectRunner = prev }()
	turnInspectRunner = func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		return `{"status":"done","reason":"代码修改完成"}`, 64, nil
	}

	// No approval record -> edit_without_approval warning.
	res, err := w.app.inspectSessionTurn(context.Background(), sessions.TurnInspectInput{
		SessionID:       sess.ID,
		ProjectID:       w.pid,
		AccessMode:      "full_access",
		EditedCodeFiles: []string{"/repo/server/main.go"},
		LastUserText:    "fix the typo",
		LastAnswerText:  "Done.",
	})
	if err != nil || res == nil || res.RuleWarning != "edit_without_approval" {
		t.Fatalf("expected edit_without_approval warning, got %+v err=%v", res, err)
	}

	// Approval exemption in user text suppresses warning.
	res2, err := w.app.inspectSessionTurn(context.Background(), sessions.TurnInspectInput{
		SessionID:       sess.ID,
		ProjectID:       w.pid,
		AccessMode:      "full_access",
		EditedCodeFiles: []string{"/repo/server/main.go"},
		LastUserText:    "直接改吧，不用提审",
		LastAnswerText:  "Done.",
	})
	if err != nil || res2 == nil || res2.RuleWarning != "" {
		t.Fatalf("expected warning suppressed on exemption, got %+v err=%v", res2, err)
	}

	// PATCH /api/agent-sessions/{id} toggles compliance_auto_correct (local mode app).
	r := gpuCall(t, w.app, "PATCH", "/api/agent-sessions/"+sess.ID, map[string]any{"compliance_auto_correct": false}, map[string]string{"X-ARK-Project": w.pid})
	mustOK(t, r, "patch compliance_auto_correct false")
	if got := objMap(r.body["session"])["compliance_auto_correct"]; got != false {
		t.Fatalf("expected compliance_auto_correct=false, got %v", got)
	}
}

func TestTurnInspectUsesOwnerAssistantBudgetTier(t *testing.T) {
	app, team := permApp(t)
	if _, err := app.Org.UpdateProfile(context.Background(), "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject("assistant_task_budget", pyjson.NewObject("tier", "economy")),
	)); err != nil {
		t.Fatal(err)
	}
	var gotMax, gotTimeout, gotLen int
	prev := turnInspectRunner
	defer func() { turnInspectRunner = prev }()
	turnInspectRunner = func(_ context.Context, _, userPrompt string, _ *pyjson.Object, maxOut int, timeoutSecs int) (string, int64, error) {
		gotMax, gotTimeout = maxOut, timeoutSecs
		gotLen = len([]rune(userPrompt))
		return `{"status":"done","reason":"ok"}`, 10, nil
	}
	if _, err := app.inspectSessionTurn(context.Background(), sessions.TurnInspectInput{
		SessionID:      "s_20261228102240bbbbbb",
		ProjectID:      team,
		Owner:          "owner",
		LastAnswerText: strings.Repeat("a", 5000),
	}); err != nil {
		t.Fatal(err)
	}
	if gotMax != 1500 || gotTimeout != 20 || gotLen > 3200 {
		t.Fatalf("expected economy tier (1500, 20, <=3200 runes), got max=%d timeout=%d promptRunes=%d", gotMax, gotTimeout, gotLen)
	}
}

func objMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}
