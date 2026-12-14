// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
)

func TestAutoApprovalHardRedlinesBlockAll(t *testing.T) {
	cfg := autoapprove.Config{
		Mode:      autoapprove.ModeAuto,
		Threshold: 0, // Even at threshold=0, redlines MUST block!
		AllowedKinds: autoapprove.AllowedKinds{
			PlanApproval:        true,
			DecisionRecommended: true,
			DeliveryAcceptance:  true,
		},
		CooldownSec:        0,
		MaxConsecutiveAuto: 10,
	}
	// Matching positive preference must NEVER override a hard redline.
	posPrefs := []autoapprove.Preference{{
		ID:       "pref_always",
		Polarity: autoapprove.PolarityPositive,
		RuleText: "Always approve",
		Match:    autoapprove.PreferenceMatch{Branches: []string{"ops"}},
		Enabled:  true,
	}}
	// Even an optimistic LLM runner must never be called or override redlines.
	optimisticLLM := func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		t.Fatal("LLM must not be called when a hard redline is hit")
		return `{"decision":"auto_act","action":"accept","confidence":99,"risk":"low","rationale":"ok"}`, 0, nil
	}

	cases := []struct {
		name    string
		cand    autoapprove.Candidate
		wantHit string
	}{
		{
			name: "p0_importance",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0001", UnitType: "task", ReviewKind: "approval",
				Importance: "p0", Title: "Minor plan", Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineP0Importance,
		},
		{
			name: "needs_human_tag",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0002", UnitType: "task", ReviewKind: "approval",
				Importance: "p2", Title: "Plan", Tags: []string{"needs:human"}, Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineExplicitHumanTag,
		},
		{
			name: "auto_approve_never_tag",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0003", UnitType: "task", ReviewKind: "approval",
				Importance: "p3", Title: "Plan", Tags: []string{"auto-approve:never"}, Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineExplicitHumanTag,
		},
		{
			name: "high_risk_production_systemctl",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0004", UnitType: "task", ReviewKind: "approval",
				Importance: "p2", Title: "Restart ark-server@prod via systemctl", Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineHighRiskDomain,
		},
		{
			name: "high_risk_publish_public",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0005", UnitType: "task", ReviewKind: "acceptance",
				Importance: "p2", Title: "Run publish_public export", Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineHighRiskDomain,
		},
		{
			name: "decision_no_recommended_option",
			cand: autoapprove.Candidate{
				TargetKind: "decision", TargetRef: "D-0001", UnitType: "decision", Importance: "p2",
				Title: "Choose cache strategy", Body: "## Options\n- Option A: LRU\n- Option B: LFU\n",
				Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineNoRecommendedOption,
		},
		{
			name: "open_human_comments",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0006", UnitType: "task", ReviewKind: "acceptance",
				Importance: "p2", Title: "UI tweak", HasUnresolvedHuman: true, Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineOpenCommentsOrChecks,
		},
		{
			name: "failed_claim_checks",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0007", UnitType: "task", ReviewKind: "acceptance",
				Importance: "p2", Title: "API delivery", HasFailedClaims: true, Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineOpenCommentsOrChecks,
		},
		{
			name: "self_approval_loop",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0008", UnitType: "task", ReviewKind: "approval",
				Importance: "p2", Title: "Plan", Actor: autoapprove.ActorName, Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineConsecutiveLimit,
		},
		{
			name: "consecutive_limit_reached",
			cand: autoapprove.Candidate{
				TargetKind: "unit", TargetRef: "T-0009", UnitType: "task", ReviewKind: "approval",
				Importance: "p2", Title: "Plan", ConsecutiveAuto: 10, MaxConsecutiveAuto: 10, Branches: []string{"ops"},
			},
			wantHit: autoapprove.RedlineConsecutiveLimit,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := autoapprove.Evaluate(context.Background(), cfg, tc.cand, posPrefs, nil, optimisticLLM)
			if res.Decision != autoapprove.DecisionEscalateHuman || res.Action != "none" {
				t.Fatalf("expected escalate_human/none, got %+v", res)
			}
			found := false
			for _, h := range res.RedlineHits {
				if h == tc.wantHit {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected redline hit %q, got %v", tc.wantHit, res.RedlineHits)
			}
		})
	}
}

func TestAutoApprovalShadowModeZeroMutation(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)

	// Default mode is off.
	cfgResp := gpuCall(t, app, "GET", autoApprovalConfigPath, nil, owner)
	if cfgResp.code != 200 {
		t.Fatalf("GET config: %d %s", cfgResp.code, cfgResp.raw)
	}
	cfgMap := cfgResp.body["config"].(map[string]any)
	if cfgMap["mode"] != "off" {
		t.Fatalf("expected default mode off, got %v", cfgMap["mode"])
	}

	// Switch to shadow mode.
	patchResp := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "shadow",
		"threshold":    70,
		"cooldown_sec": 60,
	}, owner)
	if patchResp.code != 200 {
		t.Fatalf("PATCH config shadow: %d %s", patchResp.code, patchResp.raw)
	}

	// Create a plan approval task and a decision with a recommended option.
	uResp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Implement compact sidebar icons",
		"body":        "# Plan\nAdd SVG icons to sidebar.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p2",
		"tags":        []any{"branch:frontend", "topic:ui"},
	}, owner)
	if uResp.code != 200 {
		t.Fatalf("create task: %d %s", uResp.code, uResp.raw)
	}
	taskUID := uResp.body["unit"].(map[string]any)["uid"].(string)

	dResp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":       "decision",
		"title":      "Choose icon stroke width",
		"body":       "## Options\n- 1.5px stroke (推荐)\n- 2.0px stroke\n",
		"status":     "open",
		"importance": "p2",
		"tags":       []any{"branch:frontend"},
	}, owner)
	if dResp.code != 200 {
		t.Fatalf("create decision: %d %s", dResp.code, dResp.raw)
	}
	decUID := dResp.body["unit"].(map[string]any)["uid"].(string)

	// Trigger on-demand evaluation for both.
	evalResp := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{}, owner)
	if evalResp.code != 200 {
		t.Fatalf("evaluate: %d %s", evalResp.code, evalResp.raw)
	}
	recordsResp := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
	if recordsResp.code != 200 {
		t.Fatalf("GET records: %d %s", recordsResp.code, recordsResp.raw)
	}
	recs := recordsResp.body["records"].([]any)
	seenTask, seenDec := false, false
	for _, raw := range recs {
		r := raw.(map[string]any)
		if r["target_ref"] == taskUID {
			seenTask = true
			if r["status"] != "shadow" || r["decision"] != "auto_act" {
				t.Fatalf("expected shadow auto_act for task, got %+v", r)
			}
		}
		if r["target_ref"] == decUID {
			seenDec = true
			if r["status"] != "shadow" || r["decision"] != "auto_act" || !strings.Contains(r["chosen_option"].(string), "1.5px") {
				t.Fatalf("expected shadow auto_act with recommended option for decision, got %+v", r)
			}
		}
	}
	if !seenTask || !seenDec {
		t.Fatalf("missing shadow records: task=%v dec=%v recs=%v", seenTask, seenDec, recs)
	}

	// Verify ZERO state mutation in shadow mode!
	uAfter := gpuCall(t, app, "GET", "/api/units/"+taskUID, nil, owner)
	if uAfter.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("shadow mode must not mutate task status: got %v", uAfter.body["unit"].(map[string]any)["status"])
	}
	dAfter := gpuCall(t, app, "GET", "/api/units/"+decUID, nil, owner)
	if dAfter.body["unit"].(map[string]any)["status"] != "open" {
		t.Fatalf("shadow mode must not mutate decision status: got %v", dAfter.body["unit"].(map[string]any)["status"])
	}
}

func TestAutoApprovalCooldownCancelAndExpire(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)

	// Scale cooldown_sec in test so 60s -> 120ms for fast deterministic race tests.
	app.AutoApprove.mu.Lock()
	app.AutoApprove.cooldownFn = func(sec int) time.Duration {
		if sec <= 0 {
			return 0
		}
		return 150 * time.Millisecond
	}
	app.AutoApprove.mu.Unlock()

	patchResp := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "auto",
		"threshold":    75,
		"cooldown_sec": 60,
		"allowed_kinds": map[string]any{
			"plan_approval":        true,
			"decision_recommended": true,
			"delivery_acceptance":  false,
		},
	}, owner)
	if patchResp.code != 200 {
		t.Fatalf("PATCH config auto: %d %s", patchResp.code, patchResp.raw)
	}

	// Part A: Create unit, evaluate -> pending_cooldown -> cancel before expiry!
	u1Resp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Cancelable plan approval",
		"body":        "# Plan\nWill be cancelled during cooldown.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p2",
	}, owner)
	u1UID := u1Resp.body["unit"].(map[string]any)["uid"].(string)

	ev1 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": u1UID}, owner)
	if ev1.code != 200 {
		t.Fatalf("evaluate u1: %d %s", ev1.code, ev1.raw)
	}
	rec1 := ev1.body["records"].([]any)[0].(map[string]any)
	if rec1["status"] != "pending_cooldown" {
		t.Fatalf("expected pending_cooldown, got %+v", rec1)
	}
	rec1ID := rec1["id"].(string)
	cancelResp := gpuCall(t, app, "POST", "/api/auto-approval/records/"+rec1ID+"/cancel", map[string]any{}, owner)
	if cancelResp.code != 200 {
		t.Fatalf("cancel rec1: %d %s", cancelResp.code, cancelResp.raw)
	}
	if cancelResp.body["record"].(map[string]any)["status"] != "cancelled" {
		t.Fatalf("expected cancelled status, got %+v", cancelResp.body["record"])
	}

	time.Sleep(250 * time.Millisecond)
	u1After := gpuCall(t, app, "GET", "/api/units/"+u1UID, nil, owner)
	if u1After.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("cancelled item must remain in review, got %v", u1After.body["unit"].(map[string]any)["status"])
	}

	// Part B: Let cooldown expire for both a plan approval AND a recommended decision!
	u2Resp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Auto-executed plan approval",
		"body":        "# Plan\nLow-risk documentation polish.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p3",
	}, owner)
	u2UID := u2Resp.body["unit"].(map[string]any)["uid"].(string)

	d2Resp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":       "decision",
		"title":      "Pick default chart palette",
		"body":       "## Options\n- Palette A (Recommended)\n- Palette B\n",
		"status":     "open",
		"importance": "p2",
	}, owner)
	d2UID := d2Resp.body["unit"].(map[string]any)["uid"].(string)

	ev2 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": u2UID}, owner)
	rec2ID := ev2.body["records"].([]any)[0].(map[string]any)["id"].(string)
	ev3 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": d2UID}, owner)
	rec3ID := ev3.body["records"].([]any)[0].(map[string]any)["id"].(string)

	// Wait for cooldown execution to complete.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rr := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
		done2, done3 := false, false
		for _, raw := range rr.body["records"].([]any) {
			m := raw.(map[string]any)
			if m["id"] == rec2ID && m["status"] == "executed" {
				done2 = true
			}
			if m["id"] == rec3ID && m["status"] == "executed" {
				done3 = true
			}
		}
		if done2 && done3 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	u2After := gpuCall(t, app, "GET", "/api/units/"+u2UID, nil, owner)
	if u2After.body["unit"].(map[string]any)["status"] != "active" {
		t.Fatalf("plan approval should transition review -> active, got %v", u2After.body["unit"].(map[string]any)["status"])
	}
	u2Cmts := gpuCall(t, app, "GET", "/api/units/"+u2UID+"/comments", nil, owner)
	foundAutoComment := false
	wantActor := autoapprove.ActorForUser("owner")
	for _, raw := range u2Cmts.body["comments"].([]any) {
		cm := raw.(map[string]any)
		if cm["author"] == wantActor && cm["kind"] == "accepted" {
			foundAutoComment = true
		}
	}
	if !foundAutoComment {
		t.Fatalf("expected accepted comment by %s, got %v", wantActor, u2Cmts.body["comments"])
	}

	d2After := gpuCall(t, app, "GET", "/api/units/"+d2UID, nil, owner)
	if d2After.body["unit"].(map[string]any)["status"] != "done" {
		t.Fatalf("decision should transition open -> done, got %v", d2After.body["unit"].(map[string]any)["status"])
	}
}

func TestAutoApprovalPreferenceLearningAndUndoRoundTrip(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)

	// High threshold (88) + instant execution (cooldown_sec: 0): without positive preference, base plan score (80) is below threshold!
	patchResp := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "auto",
		"threshold":    88,
		"cooldown_sec": 0,
		"allowed_kinds": map[string]any{
			"plan_approval":        true,
			"decision_recommended": true,
			"delivery_acceptance":  true,
		},
	}, owner)
	if patchResp.code != 200 {
		t.Fatalf("PATCH config: %d %s", patchResp.code, patchResp.raw)
	}

	u1Resp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Polish badge spacing",
		"body":        "# Plan\nAdjust CSS padding.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p2",
		"tags":        []any{"branch:frontend", "topic:ui"},
	}, owner)
	u1UID := u1Resp.body["unit"].(map[string]any)["uid"].(string)

	// 1. Before preference: below threshold (80 < 88), so stays in review.
	evBefore := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": u1UID}, owner)
	recBefore := evBefore.body["records"].([]any)[0].(map[string]any)
	if recBefore["decision"] != "escalate_human" {
		t.Fatalf("expected escalate_human before preference, got %+v", recBefore)
	}

	// 2. Suggest preference from this card ("减少类似推送（自动审批）").
	sugResp := gpuCall(t, app, "POST", autoApprovalPrefSuggestPath, map[string]any{"uid": u1UID}, owner)
	if sugResp.code != 200 {
		t.Fatalf("suggest pref: %d %s", sugResp.code, sugResp.raw)
	}
	if sugResp.body["rule_text"] == "" {
		t.Fatalf("expected non-empty suggested rule_text: %+v", sugResp.body)
	}
	matchObj := sugResp.body["match"].(map[string]any)

	// 3. Save positive preference rule -> boosts score by +10 (80 -> 90 >= 88)!
	prefResp := gpuCall(t, app, "POST", autoApprovalPrefsPath, map[string]any{
		"polarity":   "positive",
		"rule_text":  sugResp.body["rule_text"],
		"source_uid": u1UID,
		"match":      matchObj,
		"enabled":    true,
	}, owner)
	if prefResp.code != 200 {
		t.Fatalf("create pref: %d %s", prefResp.code, prefResp.raw)
	}
	posPrefID := prefResp.body["preference"].(map[string]any)["id"].(string)

	// 4. Re-evaluate u1 -> now auto-approves immediately!
	evAfter := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": u1UID}, owner)
	recAfter := evAfter.body["records"].([]any)[0].(map[string]any)
	if recAfter["status"] != "executed" {
		t.Fatalf("expected executed after positive preference boost, got %+v", recAfter)
	}
	execRecID := recAfter["id"].(string)
	u1Mid := gpuCall(t, app, "GET", "/api/units/"+u1UID, nil, owner)
	if u1Mid.body["unit"].(map[string]any)["status"] != "active" {
		t.Fatalf("expected active after auto-approval, got %v", u1Mid.body["unit"].(map[string]any)["status"])
	}

	// 5. Undo auto-approval ("撤回并改判 / 退回")!
	undoResp := gpuCall(t, app, "POST", "/api/auto-approval/records/"+execRecID+"/undo", map[string]any{
		"reason": "前端文案需要人工把关",
	}, owner)
	if undoResp.code != 200 {
		t.Fatalf("undo: %d %s", undoResp.code, undoResp.raw)
	}
	if undoResp.body["record"].(map[string]any)["status"] != "undone" {
		t.Fatalf("expected undone record, got %+v", undoResp.body["record"])
	}
	negPref := undoResp.body["negative_preference"].(map[string]any)
	if negPref["polarity"] != "negative" {
		t.Fatalf("expected negative preference created on undo, got %+v", negPref)
	}
	demoted := undoResp.body["demoted_preference_ids"].([]any)
	if len(demoted) == 0 || demoted[0] != posPrefID {
		t.Fatalf("expected positive preference %s to be demoted, got %v", posPrefID, demoted)
	}

	// Verify unit restored to review with sent_back comment.
	u1Restored := gpuCall(t, app, "GET", "/api/units/"+u1UID, nil, owner)
	if u1Restored.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("expected unit restored to review on undo, got %v", u1Restored.body["unit"].(map[string]any)["status"])
	}
	u1Cmts := gpuCall(t, app, "GET", "/api/units/"+u1UID+"/comments", nil, owner)
	foundSentBack := false
	for _, raw := range u1Cmts.body["comments"].([]any) {
		if raw.(map[string]any)["kind"] == "sent_back" {
			foundSentBack = true
		}
	}
	if !foundSentBack {
		t.Fatalf("expected sent_back comment on undo, got %v", u1Cmts.body["comments"])
	}

	// 6. A new similar unit MUST now escalate to human because of the negative correction preference!
	u2Resp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Polish header badge spacing",
		"body":        "# Plan\nAnother frontend CSS tweak.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p3",
		"tags":        []any{"branch:frontend", "topic:ui"},
	}, owner)
	u2UID := u2Resp.body["unit"].(map[string]any)["uid"].(string)

	// Lower threshold to 50 to prove negative preference blocks even at low threshold.
	_ = gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{"threshold": 50}, owner)
	evSimilar := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": u2UID}, owner)
	recSimilar := evSimilar.body["records"].([]any)[0].(map[string]any)
	if recSimilar["decision"] != "escalate_human" || recSimilar["status"] == "executed" {
		t.Fatalf("negative preference must force escalate_human on similar unit, got %+v", recSimilar)
	}
}

func TestAutoApprovalGoOnlyRoutesListed(t *testing.T) {
	want := map[string]bool{
		"goonly:exact:" + autoApprovalConfigPath:                     true,
		"goonly:exact:" + autoApprovalProjectPolicyPath:              true,
		"goonly:exact:" + autoApprovalPrefsPath:                      true,
		"goonly:exact:" + autoApprovalPrefSuggestPath:                true,
		`goonly:regex:^/api/auto-approval/preferences/([^/]+)$`:      true,
		"goonly:exact:" + autoApprovalRecordsPath:                    true,
		"goonly:exact:" + autoApprovalEvaluatePath:                   true,
		`goonly:regex:^/api/auto-approval/records/([^/]+)/cancel$`:   true,
		`goonly:regex:^/api/auto-approval/records/([^/]+)/undo$`:     true,
	}
	for _, r := range GoOnlyRoutes {
		delete(want, r.ID)
	}
	if len(want) > 0 {
		t.Fatalf("auto-approval routes missing from GoOnlyRoutes: %v", want)
	}
}

func TestAutoApprovalConfigModeChangeCancelsCooldownsAndManageProjectOnlyCap(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// T-0663: Personal config is editable by the caller for themselves, while
	// /api/auto-approval/project-policy requires manage_project.
	createTestUser(t, app, "mgr_only", "member")
	grantUserCaps(t, app, projectID, "mgr_only", "read", map[string]any{"manage_project": true, "edit_graph": false})
	mgrHdr := hdrWithProject(sessionCookie(app, "mgr_only"), projectID)

	rPol := gpuCall(t, app, "PATCH", autoApprovalProjectPolicyPath, map[string]any{"enabled": true}, mgrHdr)
	if rPol.code != 200 || rPol.body["project_policy"].(map[string]any)["enabled"] != true {
		t.Fatalf("manage_project-only member PATCH /api/auto-approval/project-policy: want 200, got %d %s", rPol.code, rPol.raw)
	}

	// Verify routeCapabilities maps /api/auto-approval/project-policy to manage_project.
	caps := routeCapabilities(autoApprovalProjectPolicyPath)
	if len(caps) != 1 || caps[0] != "manage_project" {
		t.Fatalf("routeCapabilities(%q) = %v, want [manage_project]", autoApprovalProjectPolicyPath, caps)
	}

	// Enable owner's personal auto-approval with a long cooldown.
	r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "auto",
		"threshold":    70,
		"cooldown_sec": 30,
	}, owner)
	if r.code != 200 || r.body["config"].(map[string]any)["mode"] != "auto" {
		t.Fatalf("owner PATCH /api/auto-approval/config: want 200, got %d %s", r.code, r.raw)
	}

	// G-P1-2: Schedule a pending cooldown record, then switch owner's mode off -> must cancel pending cooldown!
	app.AutoApprove.mu.Lock()
	app.AutoApprove.cooldownFn = func(int) time.Duration { return 5 * time.Second }
	app.AutoApprove.mu.Unlock()

	uResp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Low risk doc polish",
		"body":        "# Plan\nFix typo in README.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p3",
	}, owner)
	if uResp.code != 200 {
		t.Fatalf("create unit: %d %s", uResp.code, uResp.raw)
	}
	uid := uResp.body["unit"].(map[string]any)["uid"].(string)

	ev := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": uid}, owner)
	if ev.code != 200 {
		t.Fatalf("evaluate: %d %s", ev.code, ev.raw)
	}
	rec := ev.body["records"].([]any)[0].(map[string]any)
	if rec["status"] != autoapprove.StatusPendingCooldown {
		t.Fatalf("expected pending_cooldown, got %+v", rec)
	}

	// Switch owner's personal config mode to shadow via PATCH -> pending cooldown must transition to cancelled.
	off := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{"mode": "shadow"}, owner)
	if off.code != 200 {
		t.Fatalf("switch mode shadow: %d %s", off.code, off.raw)
	}
	recs := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
	gotRec := recs.body["records"].([]any)[0].(map[string]any)
	if gotRec["status"] != autoapprove.StatusCancelled {
		t.Fatalf("expected pending cooldown cancelled on mode change, got %+v", gotRec)
	}

	// G-P1-2: Direct re-check in executeAutoApproveRecordLocked cancels if a negative preference was added during cooldown.
	_ = gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{"mode": "auto"}, owner)
	ev2 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": uid}, owner)
	rec2ID := ev2.body["records"].([]any)[0].(map[string]any)["id"].(string)
	_ = gpuCall(t, app, "POST", autoApprovalPrefsPath, map[string]any{
		"polarity":  "negative",
		"rule_text": "Never auto-approve doc polish",
		"match":     map[string]any{"unit_type": "task", "review_kind": "approval"},
	}, owner)
	p, err := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
	if err != nil || p == nil {
		t.Fatalf("projectByID: %v", err)
	}
	execRec, err := app.executeAutoApproveRecord(context.Background(), p, rec2ID)
	if err != nil {
		t.Fatalf("executeAutoApproveRecord: %v", err)
	}
	if execRec.Status != autoapprove.StatusCancelled {
		t.Fatalf("expected cancelled due to newly added negative preference, got %+v", execRec)
	}
}

func TestAutoApprovalF10DefenseInDepth(t *testing.T) {
	// 1. LLM choosing a non-recommended option on a decision MUST escalate to human.
	cfg := autoapprove.Config{
		Mode:      autoapprove.ModeAuto,
		Threshold: 60,
		AllowedKinds: autoapprove.AllowedKinds{
			PlanApproval:        true,
			DecisionRecommended: true,
			DeliveryAcceptance:  true,
		},
		MaxConsecutiveAuto: 10,
	}
	cand := autoapprove.Candidate{
		TargetKind: "decision",
		TargetRef:  "D-9001",
		UnitType:   "decision",
		Importance: "p2",
		Title:      "Select cache",
		Body:       "## Options\n- Option A (Recommended): LRU\n- Option B: LFU\n",
	}
	rogueLLM := func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		return `{"decision":"auto_act","action":"decide","chosen_option":"Option B: LFU","confidence":98,"risk":"low","rationale":"pick B"}`, 0, nil
	}
	res := autoapprove.Evaluate(context.Background(), cfg, cand, nil, nil, rogueLLM)
	if res.Decision != autoapprove.DecisionEscalateHuman || res.Action != "none" {
		t.Fatalf("LLM picking non-recommended option must escalate_human, got %+v", res)
	}

	// 2. Review group member unit body must be included in redline checks.
	app, projectID := authDesktopApp(t)
	owner := hdrWithProject(sessionCookie(app, "owner"), projectID)
	uResp := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":       "task",
		"title":      "Routine config cleanup",
		"body":       "This change will run systemctl restart ark-server@prod after merge.",
		"status":     "review",
		"importance": "p3",
	}, owner)
	if uResp.code != 200 {
		t.Fatalf("create member unit: %d %s", uResp.code, uResp.raw)
	}
	muid := uResp.body["unit"].(map[string]any)["uid"].(string)
	uResp2 := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":       "task",
		"title":      "Companion doc note",
		"body":       "Safe documentation update.",
		"status":     "review",
		"importance": "p3",
	}, owner)
	if uResp2.code != 200 {
		t.Fatalf("create second member unit: %d %s", uResp2.code, uResp2.raw)
	}
	muid2 := uResp2.body["unit"].(map[string]any)["uid"].(string)
	rgResp := gpuCall(t, app, "POST", "/api/reviews", map[string]any{
		"title":       "Harmless review group title",
		"summary":     "Small cleanup",
		"review_kind": "acceptance",
		"members":     []any{muid, muid2},
	}, owner)
	if rgResp.code != 200 {
		t.Fatalf("create review group: %d %s", rgResp.code, rgResp.raw)
	}
	rgID := rgResp.body["review"].(map[string]any)["id"].(string)
	p, _ := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
	rgCand, waiting, err := app.buildReviewGroupCandidate(context.Background(), p, rgID, cfg)
	if err != nil || !waiting {
		t.Fatalf("buildReviewGroupCandidate: waiting=%v err=%v", waiting, err)
	}
	hits := autoapprove.CheckRedlines(rgCand)
	foundHighRisk := false
	for _, h := range hits {
		if h == autoapprove.RedlineHighRiskDomain {
			foundHighRisk = true
		}
	}
	if !foundHighRisk {
		t.Fatalf("expected review group member body to trigger high_risk_domain redline, got hits=%v body=%q", hits, rgCand.Body)
	}
}

func TestAutoApprovalPersonalIsolationImmediateTriggerAndProjectKillSwitch(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := hdrWithProject(sessionCookie(app, "owner"), projectID)

	createTestUser(t, app, "reviewer_b", "member")
	grantUserCaps(t, app, projectID, "reviewer_b", "write", map[string]any{"edit_graph": true, "manage_project": false})
	ana := hdrWithProject(sessionCookie(app, "reviewer_b"), projectID)

	// Both owner and ana enable their own personal auto-approval settings independently.
	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "shadow",
		"threshold":    70,
		"cooldown_sec": 60,
	}, owner); r.code != 200 {
		t.Fatalf("owner PATCH personal config: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "auto",
		"threshold":    70,
		"cooldown_sec": 0,
		"scope_mode":   autoapprove.ScopeAssignedOnly,
	}, ana); r.code != 200 {
		t.Fatalf("ana PATCH personal config: %d %s", r.code, r.raw)
	}

	// 1. Task explicitly assigned to ana: immediately triggers ana's personal auto-approval (NOT owner's)!
	uAna := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Ana assigned low-risk tweak",
		"body":        "# Plan\nTidy button spacing.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p3",
		"assignee":    "reviewer_b",
	}, owner)
	if uAna.code != 200 {
		t.Fatalf("create ana task: %d %s", uAna.code, uAna.raw)
	}
	anaUID := uAna.body["unit"].(map[string]any)["uid"].(string)

	// Wait for immediate debounced trigger (120ms) to auto-execute for ana without calling /evaluate!
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur := gpuCall(t, app, "GET", "/api/units/"+anaUID, nil, ana)
		if cur.body["unit"].(map[string]any)["status"] == "active" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	curAna := gpuCall(t, app, "GET", "/api/units/"+anaUID, nil, ana)
	if curAna.body["unit"].(map[string]any)["status"] != "active" {
		t.Fatalf("expected immediate trigger to auto-approve ana's task to active, got %v", curAna.body["unit"].(map[string]any)["status"])
	}
	// Owner must NOT see ana's personal record and cannot evaluate ana's assigned item.
	ownerRecs := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
	for _, raw := range ownerRecs.body["records"].([]any) {
		if raw.(map[string]any)["target_ref"] == anaUID {
			t.Fatalf("owner records leaked ana's record: %+v", raw)
		}
	}

	// 2. POST /api/agent/v1/ask creating an open decision with (推荐) MUST immediately trigger owner's shadow evaluation!
	parentTask := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "task",
		"title": "Parent task for ask",
	}, owner)
	parentUID := parentTask.body["unit"].(map[string]any)["uid"].(string)

	// Issue a personal agent token for owner so /api/agent/v1/ask authenticates as owner's agent!
	tokResp := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{
		"label": "owner-agent",
		"scope": "write",
	}, owner)
	if tokResp.code != 200 {
		t.Fatalf("create personal token: %d %s", tokResp.code, tokResp.raw)
	}
	tokVal := tokResp.body["token"].(string)
	ownerAgent := map[string]string{
		"Authorization": "Bearer " + tokVal,
		"X-ARK-Project": projectID,
	}

	askResp := gpuCall(t, app, "POST", "/api/agent/v1/ask", map[string]any{
		"task": parentUID,
		"questions": []any{
			map[string]any{
				"title":   "Choose animation easing",
				"context": "Low risk UI transition timing.",
				"options": []any{"Option A: ease-out (推荐)", "Option B: linear"},
			},
		},
	}, ownerAgent)
	if askResp.code != 200 {
		t.Fatalf("POST /api/agent/v1/ask: %d %s", askResp.code, askResp.raw)
	}
	decUID := askResp.body["decisions"].([]any)[0].(map[string]any)["uid"].(string)

	foundAskRec := false
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		recs := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
		for _, raw := range recs.body["records"].([]any) {
			r := raw.(map[string]any)
			if r["target_ref"] == decUID && r["status"] == autoapprove.StatusShadow && r["decision"] == autoapprove.DecisionAutoAct {
				foundAskRec = true
				break
			}
		}
		if foundAskRec {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !foundAskRec {
		t.Fatalf("expected POST /api/agent/v1/ask to immediately trigger personal shadow decision for %s", decUID)
	}

	// 3. Project admin kill-switch disables personal auto-approval in this project (and non-admin gets 403).
	if r := gpuCall(t, app, "PATCH", autoApprovalProjectPolicyPath, map[string]any{"enabled": false}, ana); r.code != 403 {
		t.Fatalf("non-admin PATCH project-policy: want 403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", autoApprovalProjectPolicyPath, map[string]any{"enabled": false}, owner); r.code != 200 {
		t.Fatalf("admin PATCH project-policy disable: want 200, got %d %s", r.code, r.raw)
	}
	uBlocked := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Blocked by project kill-switch",
		"body":        "# Plan\nMinor tweak.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p3",
		"assignee":    "reviewer_b",
	}, owner)
	bUID := uBlocked.body["unit"].(map[string]any)["uid"].(string)
	time.Sleep(260 * time.Millisecond)
	curBlocked := gpuCall(t, app, "GET", "/api/units/"+bUID, nil, ana)
	if curBlocked.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("project kill-switch must prevent auto-approval, got status=%v", curBlocked.body["unit"].(map[string]any)["status"])
	}
}
