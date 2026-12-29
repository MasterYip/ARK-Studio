// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestAutoApprovalDisabledKindShortCircuitsEvaluate(t *testing.T) {
	posPrefs := []autoapprove.Preference{{
		ID:       "pref_ops_always",
		Polarity: autoapprove.PolarityPositive,
		RuleText: "Always approve ops acceptance items",
		Match: autoapprove.PreferenceMatch{
			UnitType:   "task",
			ReviewKind: "acceptance",
			Branches:   []string{"ops"},
		},
		Enabled: true,
	}}
	panicLLM := func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		t.Fatal("LLM runner must never be called when candidate kind is disabled")
		return "", 0, nil
	}

	cfg := autoapprove.Config{
		Mode:      autoapprove.ModeAuto,
		Threshold: 0,
		AllowedKinds: autoapprove.AllowedKinds{
			PlanApproval:        true,
			DecisionRecommended: true,
			DeliveryAcceptance:  false,
		},
		CooldownSec:        0,
		MaxConsecutiveAuto: 10,
	}
	cand := autoapprove.Candidate{
		TargetKind: "unit",
		TargetRef:  "T-9901",
		UnitType:   "task",
		ReviewKind: "acceptance",
		Importance: "p0",
		Title:      "Restart ark-server@prod via systemctl",
		Body:       "Deployment acceptance for ark-server@prod",
		Branches:   []string{"ops"},
		Tags:       []string{"branch:ops", "needs:human"},
	}

	res := autoapprove.Evaluate(context.Background(), cfg, cand, posPrefs, nil, panicLLM)
	if res.Decision != autoapprove.DecisionEscalateHuman || res.Action != "none" {
		t.Fatalf("expected escalate_human/none, got %+v", res)
	}
	if res.Confidence != 0 {
		t.Fatalf("expected confidence 0, got %d (%+v)", res.Confidence, res)
	}
	if len(res.RedlineHits) != 0 {
		t.Fatalf("disabled kind must not run redlines or set RedlineHits, got %v", res.RedlineHits)
	}
	if len(res.MatchedPrefIDs) != 0 {
		t.Fatalf("disabled kind must not match preferences, got %v", res.MatchedPrefIDs)
	}
	if res.UsedLLM {
		t.Fatalf("expected UsedLLM=false, got %+v", res)
	}
	if !strings.Contains(res.Rationale, "当前策略未开启") {
		t.Fatalf("expected disabled-kind rationale, got %q", res.Rationale)
	}

	// Verify RecordKindAllowed and IsShadowRecordActive helpers directly.
	shadowAcc := autoapprove.Record{
		ID:         "aa_shadow_acc",
		TargetKind: "unit",
		UnitType:   "task",
		ReviewKind: "acceptance",
		Status:     autoapprove.StatusShadow,
		Rationale:  "交付验收核验通过。",
	}
	if autoapprove.RecordKindAllowed(cfg, shadowAcc) {
		t.Fatalf("RecordKindAllowed should be false when DeliveryAcceptance=false")
	}
	if autoapprove.IsShadowRecordActive(cfg, autoapprove.ProjectPolicy{Enabled: true}, shadowAcc) {
		t.Fatalf("IsShadowRecordActive should be false for disallowed shadow record")
	}

	enabledCfg := cfg
	enabledCfg.AllowedKinds.DeliveryAcceptance = true
	if !autoapprove.RecordKindAllowed(enabledCfg, shadowAcc) {
		t.Fatalf("RecordKindAllowed should be true when DeliveryAcceptance=true")
	}
	if !autoapprove.IsShadowRecordActive(enabledCfg, autoapprove.ProjectPolicy{Enabled: true}, shadowAcc) {
		t.Fatalf("IsShadowRecordActive should be true for allowed shadow record")
	}
	if autoapprove.IsShadowRecordActive(enabledCfg, autoapprove.ProjectPolicy{Enabled: false}, shadowAcc) {
		t.Fatalf("IsShadowRecordActive should be false when project policy is disabled")
	}
	offCfg := enabledCfg
	offCfg.Mode = autoapprove.ModeOff
	if autoapprove.IsShadowRecordActive(offCfg, autoapprove.ProjectPolicy{Enabled: true}, shadowAcc) {
		t.Fatalf("IsShadowRecordActive should be false when mode is off")
	}

	legacyPlaceholder := shadowAcc
	legacyPlaceholder.Rationale = "当前策略未开启「acceptance」类型的自动审批，保留人工处理。"
	if autoapprove.IsShadowRecordActive(enabledCfg, autoapprove.ProjectPolicy{Enabled: true}, legacyPlaceholder) {
		t.Fatalf("IsShadowRecordActive must suppress legacy placeholder shadow records even when kind is re-enabled")
	}

	for _, status := range []string{
		autoapprove.StatusPendingCooldown,
		autoapprove.StatusExecuted,
		autoapprove.StatusUndone,
		autoapprove.StatusCancelled,
	} {
		rec := shadowAcc
		rec.Status = status
		if !autoapprove.IsShadowRecordActive(offCfg, autoapprove.ProjectPolicy{Enabled: false}, rec) {
			t.Fatalf("non-shadow record status=%s must never be hidden", status)
		}
	}
}

func TestAutoApprovalDisabledKindSkipsTriggerEvaluateAndPrefHits(t *testing.T) {
	for _, mode := range []string{autoapprove.ModeShadow, autoapprove.ModeAuto} {
		t.Run("mode_"+mode, func(t *testing.T) {
			app, projectID := authDesktopApp(t)
			owner := hdrWithProject(sessionCookie(app, "owner"), projectID)

			p, err := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
			if err != nil || p == nil {
				t.Fatalf("projectByID: %v", err)
			}

			// Configure personal policy with delivery_acceptance disabled.
			if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
				"mode":         mode,
				"threshold":    70,
				"cooldown_sec": 0,
				"allowed_kinds": map[string]any{
					"plan_approval":        true,
					"decision_recommended": true,
					"delivery_acceptance":  false,
				},
			}, owner); r.code != 200 {
				t.Fatalf("PATCH config (%s): %d %s", mode, r.code, r.raw)
			}

			// Add a matching positive preference for delivery acceptance to verify Hits stays 0.
			prefResp := gpuCall(t, app, "POST", autoApprovalPrefsPath, map[string]any{
				"polarity":  "positive",
				"rule_text": "Auto-approve ops acceptance items",
				"match": map[string]any{
					"unit_type":   "task",
					"review_kind": "acceptance",
					"branches":    []any{"ops"},
				},
				"enabled": true,
			}, owner)
			if prefResp.code != 200 {
				t.Fatalf("POST preference: %d %s", prefResp.code, prefResp.raw)
			}
			prefID := prefResp.body["preference"].(map[string]any)["id"].(string)

			// 1. Submit a normal delivery acceptance unit.
			uAcc := gpuCall(t, app, "POST", "/api/units", map[string]any{
				"type":        "task",
				"title":       "Deliver ops metrics panel",
				"body":        "# Delivery\nCompleted metrics export.",
				"status":      "review",
				"review_kind": "acceptance",
				"importance":  "p2",
				"tags":        []any{"branch:ops"},
			}, owner)
			if uAcc.code != 200 {
				t.Fatalf("create acceptance unit: %d %s", uAcc.code, uAcc.raw)
			}
			accUID := uAcc.body["unit"].(map[string]any)["uid"].(string)

			// 2. Submit a delivery acceptance review group containing high-risk keywords.
			uRisk := gpuCall(t, app, "POST", "/api/units", map[string]any{
				"type":        "task",
				"title":       "Restart ark-server@prod via systemctl",
				"body":        "Requires systemctl restart ark-server@prod and publish_public.",
				"status":      "review",
				"review_kind": "acceptance",
				"importance":  "p2",
				"tags":        []any{"branch:ops"},
			}, owner)
			if uRisk.code != 200 {
				t.Fatalf("create high-risk member unit: %d %s", uRisk.code, uRisk.raw)
			}
			riskUID := uRisk.body["unit"].(map[string]any)["uid"].(string)

			rgResp := gpuCall(t, app, "POST", "/api/reviews", map[string]any{
				"title":       "Production deployment acceptance",
				"summary":     "Deploy ark-server@prod",
				"review_kind": "acceptance",
				"members":     []any{accUID, riskUID},
			}, owner)
			if rgResp.code != 200 {
				t.Fatalf("create acceptance review group: %d %s", rgResp.code, rgResp.raw)
			}
			rgID := rgResp.body["review"].(map[string]any)["id"].(string)

			// Fail if any LLM call is ever attempted for disabled items; fall back to heuristic for allowed items.
			app.AutoApprove.setRunner(func(_ context.Context, _, userPrompt string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
				if strings.Contains(userPrompt, accUID) || strings.Contains(userPrompt, riskUID) || strings.Contains(userPrompt, rgID) {
					t.Errorf("LLM runner called for disabled delivery_acceptance item: %s", userPrompt)
				}
				return "", 0, errors.New("use heuristic")
			})

			// Wait past autoApproveDebounce (120ms) to confirm 0 auto-triggered records.
			time.Sleep(260 * time.Millisecond)

			checkZeroRecordsAndHits := func(stage string) {
				t.Helper()
				rr := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
				if rr.code != 200 {
					t.Fatalf("%s: GET records: %d %s", stage, rr.code, rr.raw)
				}
				if got := len(rr.body["records"].([]any)); got != 0 {
					t.Fatalf("%s: expected 0 API records, got %d: %+v", stage, got, rr.body["records"])
				}
				st, serr := app.AutoApprove.store.Load(p.Path)
				if serr != nil {
					t.Fatalf("%s: load store: %v", stage, serr)
				}
				if len(st.Records) != 0 {
					t.Fatalf("%s: expected 0 records on disk, got %+v", stage, st.Records)
				}
				prefs := gpuCall(t, app, "GET", autoApprovalPrefsPath, nil, owner)
				if prefs.code != 200 {
					t.Fatalf("%s: GET prefs: %d %s", stage, prefs.code, prefs.raw)
				}
				for _, raw := range prefs.body["preferences"].([]any) {
					pm := raw.(map[string]any)
					if pm["id"] == prefID {
						if hits := int(pm["hits"].(float64)); hits != 0 {
							t.Fatalf("%s: disabled kind must not bump preference hits, got %d", stage, hits)
						}
					}
				}
			}
			checkZeroRecordsAndHits("after_auto_trigger")

			// 3. Explicit POST /api/auto-approval/evaluate (batch + targeted uid + targeted review_id) must return 0 records.
			for _, tc := range []struct {
				name string
				body map[string]any
			}{
				{name: "batch", body: map[string]any{}},
				{name: "targeted_acc_uid", body: map[string]any{"uid": accUID}},
				{name: "targeted_risk_uid", body: map[string]any{"uid": riskUID}},
				{name: "targeted_rg", body: map[string]any{"review_id": rgID}},
			} {
				ev := gpuCall(t, app, "POST", autoApprovalEvaluatePath, tc.body, owner)
				if ev.code != 200 {
					t.Fatalf("evaluate %s: %d %s", tc.name, ev.code, ev.raw)
				}
				if got := int(ev.body["evaluated"].(float64)); got != 0 {
					t.Fatalf("evaluate %s: expected evaluated=0, got %d (%s)", tc.name, got, ev.raw)
				}
				if got := len(ev.body["records"].([]any)); got != 0 {
					t.Fatalf("evaluate %s: expected 0 records, got %+v", tc.name, ev.body["records"])
				}
			}
			checkZeroRecordsAndHits("after_manual_evaluate")

			// 4. Allowed plan_approval and decision items must still evaluate normally.
			uPlan := gpuCall(t, app, "POST", "/api/units", map[string]any{
				"type":        "task",
				"title":       "Refine filter tooltip copy",
				"body":        "# Plan\nClarify tooltip wording.",
				"status":      "review",
				"review_kind": "approval",
				"importance":  "p3",
				"tags":        []any{"branch:ui"},
			}, owner)
			if uPlan.code != 200 {
				t.Fatalf("create plan unit: %d %s", uPlan.code, uPlan.raw)
			}
			planUID := uPlan.body["unit"].(map[string]any)["uid"].(string)

			uDec := gpuCall(t, app, "POST", "/api/units", map[string]any{
				"type":       "decision",
				"title":      "Choose toast duration",
				"body":       "## Options\n- 3 seconds (推荐)\n- 5 seconds\n",
				"status":     "open",
				"importance": "p2",
				"tags":       []any{"branch:ui"},
			}, owner)
			if uDec.code != 200 {
				t.Fatalf("create decision unit: %d %s", uDec.code, uDec.raw)
			}
			decUID := uDec.body["unit"].(map[string]any)["uid"].(string)

			evBatch := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{}, owner)
			if evBatch.code != 200 {
				t.Fatalf("batch evaluate with allowed+disallowed items: %d %s", evBatch.code, evBatch.raw)
			}

			// Verify allowed items got records and disallowed items still have zero records.
			rr := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
			seenPlan, seenDec := false, false
			wantStatus := autoapprove.StatusShadow
			if mode == autoapprove.ModeAuto {
				wantStatus = autoapprove.StatusExecuted
			}
			for _, raw := range rr.body["records"].([]any) {
				rm := raw.(map[string]any)
				ref := rm["target_ref"].(string)
				if ref == accUID || ref == riskUID || ref == rgID {
					t.Fatalf("disallowed target %s unexpectedly evaluated: %+v", ref, rm)
				}
				if ref == planUID && rm["status"] == wantStatus {
					seenPlan = true
				}
				if ref == decUID && rm["status"] == wantStatus {
					seenDec = true
				}
			}
			if !seenPlan || !seenDec {
				t.Fatalf("expected allowed plan(%v) and decision(%v) records with status=%s; got %+v",
					seenPlan, seenDec, wantStatus, rr.body["records"])
			}

			// Disallowed acceptance unit must remain in review even in auto mode.
			uAccAfter := gpuCall(t, app, "GET", "/api/units/"+accUID, nil, owner)
			if uAccAfter.body["unit"].(map[string]any)["status"] != "review" {
				t.Fatalf("disabled acceptance unit must stay in review, got %v", uAccAfter.body["unit"].(map[string]any)["status"])
			}
		})
	}
}

func TestAutoApprovalRecordsFilterAndAuditPreservation(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := hdrWithProject(sessionCookie(app, "owner"), projectID)
	p, err := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
	if err != nil || p == nil {
		t.Fatalf("projectByID: %v", err)
	}

	// Build real executed (x2), undone, and cancelled audit records first.
	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "auto",
		"threshold":    70,
		"cooldown_sec": 0,
		"allowed_kinds": map[string]any{
			"plan_approval":        true,
			"decision_recommended": true,
			"delivery_acceptance":  true,
		},
	}, owner); r.code != 200 {
		t.Fatalf("PATCH auto config: %d %s", r.code, r.raw)
	}

	createApproval := func(title string) string {
		t.Helper()
		resp := gpuCall(t, app, "POST", "/api/units", map[string]any{
			"type":        "task",
			"title":       title,
			"body":        "# Plan\nLow risk adjustment.",
			"status":      "review",
			"review_kind": "approval",
			"importance":  "p3",
		}, owner)
		if resp.code != 200 {
			t.Fatalf("create unit %q: %d %s", title, resp.code, resp.raw)
		}
		return resp.body["unit"].(map[string]any)["uid"].(string)
	}

	execUID1 := createApproval("Executed plan kept for mode-off undo")
	ev1 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": execUID1}, owner)
	execRec1 := ev1.body["records"].([]any)[0].(map[string]any)["id"].(string)

	execUID2 := createApproval("Executed plan kept for project-disabled undo")
	ev2 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": execUID2}, owner)
	execRec2 := ev2.body["records"].([]any)[0].(map[string]any)["id"].(string)

	undoneUID := createApproval("Executed then undone plan")
	ev3 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": undoneUID}, owner)
	undoneRec := ev3.body["records"].([]any)[0].(map[string]any)["id"].(string)

	// Create and cancel a pending_cooldown record BEFORE undo adds a negative preference for task/approval.
	app.AutoApprove.mu.Lock()
	app.AutoApprove.cooldownFn = func(int) time.Duration { return 5 * time.Second }
	app.AutoApprove.mu.Unlock()
	_ = gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{"cooldown_sec": 30}, owner)
	cancelUID := createApproval("Cancelled cooldown plan")
	ev4 := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": cancelUID}, owner)
	cancelRec := ev4.body["records"].([]any)[0].(map[string]any)["id"].(string)
	if c := gpuCall(t, app, "POST", "/api/auto-approval/records/"+cancelRec+"/cancel", map[string]any{}, owner); c.code != 200 {
		t.Fatalf("cancel %s: %d %s", cancelRec, c.code, c.raw)
	}

	// Now undo undoneRec to produce an undone audit record.
	if u := gpuCall(t, app, "POST", "/api/auto-approval/records/"+undoneRec+"/undo", map[string]any{
		"reason": "initial audit check",
	}, owner); u.code != 200 {
		t.Fatalf("undo %s: %d %s", undoneRec, u.code, u.raw)
	}

	// Switch to shadow mode with delivery_acceptance enabled and seed shadow records directly.
	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode": "shadow",
		"allowed_kinds": map[string]any{
			"plan_approval":        true,
			"decision_recommended": true,
			"delivery_acceptance":  true,
		},
	}, owner); r.code != 200 {
		t.Fatalf("PATCH shadow config: %d %s", r.code, r.raw)
	}

	seedShadow := func(id, _ string, reviewKind, rationale string) {
		t.Helper()
		// Create a real live unit matching reviewKind so T-1060 read-time live-target validation matches.
		u, uerr := p.Store.CreateUnit(context.Background(), pyjson.NewObject(
			"type", "task",
			"title", "Seeded "+id,
			"status", "review",
			"review_kind", reviewKind,
		), "owner", store.Who{})
		if uerr != nil {
			t.Fatalf("seed unit for %s: %v", id, uerr)
		}
		ref := pyjson.Str(u.Value("uid"))
		_, merr := app.AutoApprove.store.Mutate(p.Path, func(st *autoapprove.State) error {
			st.Records = append([]autoapprove.Record{{
				ID:         id,
				OwnerUser:  "owner",
				ProjectID:  projectID,
				TargetKind: "unit",
				TargetRef:  ref,
				Title:      "Seeded " + id,
				UnitType:   "task",
				ReviewKind: reviewKind,
				Decision:   autoapprove.DecisionEscalateHuman,
				Action:     "none",
				Confidence: 82,
				Risk:       "low",
				Rationale:  rationale,
				Status:     autoapprove.StatusShadow,
				Mode:       autoapprove.ModeShadow,
				Actor:      autoapprove.ActorForUser("owner"),
			}}, st.Records...)
			return nil
		})
		if merr != nil {
			t.Fatalf("seed shadow %s: %v", id, merr)
		}
	}

	seedShadow("aa_shadow_acc", "T-8001", "acceptance", "交付验收核验通过。")
	seedShadow("aa_shadow_plan", "T-8002", "approval", "低风险方案审批。")
	seedShadow("aa_shadow_legacy", "T-8003", "acceptance", "当前策略未开启「acceptance」类型的自动审批，保留人工处理。")

	recordIDSet := func() map[string]string {
		t.Helper()
		rr := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
		if rr.code != 200 {
			t.Fatalf("GET records: %d %s", rr.code, rr.raw)
		}
		out := map[string]string{}
		for _, raw := range rr.body["records"].([]any) {
			rm := raw.(map[string]any)
			out[rm["id"].(string)] = rm["status"].(string)
		}
		return out
	}

	// Baseline in shadow mode with all kinds enabled: legacy placeholder shadow must ALREADY be hidden.
	ids := recordIDSet()
	if _, ok := ids["aa_shadow_legacy"]; ok {
		t.Fatalf("legacy placeholder shadow record must be hidden even when kind is enabled: %v", ids)
	}
	for _, mustSee := range []string{"aa_shadow_acc", "aa_shadow_plan", execRec1, execRec2, undoneRec, cancelRec} {
		if _, ok := ids[mustSee]; !ok {
			t.Fatalf("expected %s visible in baseline shadow mode, got %v", mustSee, ids)
		}
	}

	// (i) Turn off delivery_acceptance -> hides & prunes acceptance shadow, keeps plan shadow + audit records.
	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"allowed_kinds": map[string]any{
			"plan_approval":        true,
			"decision_recommended": true,
			"delivery_acceptance":  false,
		},
	}, owner); r.code != 200 {
		t.Fatalf("disable delivery_acceptance: %d %s", r.code, r.raw)
	}
	ids = recordIDSet()
	if _, ok := ids["aa_shadow_acc"]; ok {
		t.Fatalf("acceptance shadow must be hidden after disabling delivery_acceptance: %v", ids)
	}
	// Verify disk pruning removed aa_shadow_acc too.
	if st, err := app.AutoApprove.store.Load(p.Path); err == nil {
		for _, rec := range st.Records {
			if rec.ID == "aa_shadow_acc" {
				t.Fatalf("reconcileUserConfigChange should have pruned aa_shadow_acc from disk")
			}
		}
	}
	// Seed a pre-existing acceptance shadow directly (bypassing PATCH) to verify GET read-time filter hides it too.
	seedShadow("aa_shadow_acc_seeded", "T-8004", "acceptance", "历史残留交付验收影子建议。")
	ids = recordIDSet()
	if _, ok := ids["aa_shadow_acc_seeded"]; ok {
		t.Fatalf("GET /records must hide seeded disallowed shadow record without requiring PATCH: %v", ids)
	}
	for _, mustSee := range []string{"aa_shadow_plan", execRec1, execRec2, undoneRec, cancelRec} {
		if _, ok := ids[mustSee]; !ok {
			t.Fatalf("expected %s preserved after disabling delivery_acceptance, got %v", mustSee, ids)
		}
	}

	// (ii) Switch mode to off -> hides all shadow records, preserves executed/undone/cancelled, and Undo still works.
	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{"mode": "off"}, owner); r.code != 200 {
		t.Fatalf("switch mode off: %d %s", r.code, r.raw)
	}
	seedShadow("aa_shadow_plan_seeded", "T-8005", "approval", "关闭模式下的残留影子记录。")
	ids = recordIDSet()
	for _, hidden := range []string{"aa_shadow_plan", "aa_shadow_plan_seeded", "aa_shadow_acc_seeded", "aa_shadow_legacy"} {
		if _, ok := ids[hidden]; ok {
			t.Fatalf("shadow record %s must be hidden when mode=off: %v", hidden, ids)
		}
	}
	for _, mustSee := range []string{execRec1, execRec2, undoneRec, cancelRec} {
		if _, ok := ids[mustSee]; !ok {
			t.Fatalf("audit record %s must remain visible when mode=off: %v", mustSee, ids)
		}
	}
	// Verify Undo still works when mode is off.
	undoOff := gpuCall(t, app, "POST", "/api/auto-approval/records/"+execRec1+"/undo", map[string]any{
		"reason": "undo while mode is off",
	}, owner)
	if undoOff.code != 200 || undoOff.body["record"].(map[string]any)["status"] != autoapprove.StatusUndone {
		t.Fatalf("expected undo to succeed while mode=off, got %d %s", undoOff.code, undoOff.raw)
	}

	// (iii) Re-enable shadow mode, then disable project_policy -> hides shadow records, keeps audit records + Undo works.
	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{"mode": "shadow"}, owner); r.code != 200 {
		t.Fatalf("re-enable shadow mode: %d %s", r.code, r.raw)
	}
	seedShadow("aa_shadow_plan_proj", "T-8006", "approval", "项目禁用前生成的影子建议。")
	if _, ok := recordIDSet()["aa_shadow_plan_proj"]; !ok {
		t.Fatalf("expected aa_shadow_plan_proj visible before project policy disable")
	}
	if r := gpuCall(t, app, "PATCH", autoApprovalProjectPolicyPath, map[string]any{"enabled": false}, owner); r.code != 200 {
		t.Fatalf("disable project policy: %d %s", r.code, r.raw)
	}
	ids = recordIDSet()
	if _, ok := ids["aa_shadow_plan_proj"]; ok {
		t.Fatalf("shadow record must be hidden when project_policy.enabled=false: %v", ids)
	}
	for _, mustSee := range []string{execRec1, execRec2, undoneRec, cancelRec} {
		if _, ok := ids[mustSee]; !ok {
			t.Fatalf("audit record %s must remain visible when project_policy.enabled=false: %v", mustSee, ids)
		}
	}
	undoProjOff := gpuCall(t, app, "POST", "/api/auto-approval/records/"+execRec2+"/undo", map[string]any{
		"reason": "undo while project policy disabled",
	}, owner)
	if undoProjOff.code != 200 || undoProjOff.body["record"].(map[string]any)["status"] != autoapprove.StatusUndone {
		t.Fatalf("expected undo to succeed while project_policy.enabled=false, got %d %s", undoProjOff.code, undoProjOff.raw)
	}
}

func TestAutoApprovalDisableKindInAutoModeCancelsMatchingCooldownOnly(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := hdrWithProject(sessionCookie(app, "owner"), projectID)

	app.AutoApprove.mu.Lock()
	app.AutoApprove.cooldownFn = func(sec int) time.Duration {
		if sec <= 0 {
			return 0
		}
		// Give evPlan + PATCH ample headroom under -race and heavy CPU load so
		// the acceptance cooldown does not fire before PATCH disables the kind.
		return 2 * time.Second
	}
	app.AutoApprove.mu.Unlock()

	if r := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode":         "auto",
		"threshold":    70,
		"cooldown_sec": 60,
		"allowed_kinds": map[string]any{
			"plan_approval":        true,
			"decision_recommended": true,
			"delivery_acceptance":  true,
		},
	}, owner); r.code != 200 {
		t.Fatalf("PATCH auto config: %d %s", r.code, r.raw)
	}

	// Create both a delivery acceptance unit and a plan approval unit.
	uAcc := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Delivery acceptance with active cooldown",
		"body":        "# Delivery\nReady for acceptance.",
		"status":      "review",
		"review_kind": "acceptance",
		"importance":  "p3",
	}, owner)
	if uAcc.code != 200 {
		t.Fatalf("create acceptance unit: %d %s", uAcc.code, uAcc.raw)
	}
	accUID := uAcc.body["unit"].(map[string]any)["uid"].(string)

	uPlan := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":        "task",
		"title":       "Plan approval with active cooldown",
		"body":        "# Plan\nMinor CSS refinement.",
		"status":      "review",
		"review_kind": "approval",
		"importance":  "p3",
	}, owner)
	if uPlan.code != 200 {
		t.Fatalf("create plan unit: %d %s", uPlan.code, uPlan.raw)
	}
	planUID := uPlan.body["unit"].(map[string]any)["uid"].(string)

	// Start pending_cooldown for both.
	evAcc := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": accUID}, owner)
	if evAcc.code != 200 || len(evAcc.body["records"].([]any)) != 1 {
		t.Fatalf("evaluate acceptance unit: %d %s", evAcc.code, evAcc.raw)
	}
	accRec := evAcc.body["records"].([]any)[0].(map[string]any)
	if accRec["status"] != autoapprove.StatusPendingCooldown {
		t.Fatalf("expected acceptance record pending_cooldown, got %+v", accRec)
	}
	accRecID := accRec["id"].(string)

	evPlan := gpuCall(t, app, "POST", autoApprovalEvaluatePath, map[string]any{"uid": planUID}, owner)
	if evPlan.code != 200 || len(evPlan.body["records"].([]any)) != 1 {
		t.Fatalf("evaluate plan unit: %d %s", evPlan.code, evPlan.raw)
	}
	planRec := evPlan.body["records"].([]any)[0].(map[string]any)
	if planRec["status"] != autoapprove.StatusPendingCooldown {
		t.Fatalf("expected plan record pending_cooldown, got %+v", planRec)
	}
	planRecID := planRec["id"].(string)

	// Stay in mode="auto", disable ONLY delivery_acceptance via PATCH.
	patchResp := gpuCall(t, app, "PATCH", autoApprovalConfigPath, map[string]any{
		"mode": "auto",
		"allowed_kinds": map[string]any{
			"plan_approval":        true,
			"decision_recommended": true,
			"delivery_acceptance":  false,
		},
	}, owner)
	if patchResp.code != 200 {
		t.Fatalf("PATCH disable delivery_acceptance in auto mode: %d %s", patchResp.code, patchResp.raw)
	}

	// Immediately after PATCH: acceptance record must be cancelled, while plan record remains pending_cooldown (or executed).
	rr := gpuCall(t, app, "GET", autoApprovalRecordsPath, nil, owner)
	if rr.code != 200 {
		t.Fatalf("GET records after PATCH: %d %s", rr.code, rr.raw)
	}
	foundAccCancelled, foundPlanActive := false, false
	for _, raw := range rr.body["records"].([]any) {
		rm := raw.(map[string]any)
		if rm["id"] == accRecID {
			if rm["status"] != autoapprove.StatusCancelled {
				t.Fatalf("expected acceptance cooldown immediately cancelled, got %+v", rm)
			}
			foundAccCancelled = true
		}
		if rm["id"] == planRecID {
			if rm["status"] == autoapprove.StatusCancelled {
				t.Fatalf("allowed plan cooldown must not be cancelled when disabling delivery_acceptance: %+v", rm)
			}
			foundPlanActive = true
		}
	}
	if !foundAccCancelled || !foundPlanActive {
		t.Fatalf("missing expected records: accCancelled=%v planActive=%v recs=%+v", foundAccCancelled, foundPlanActive, rr.body["records"])
	}

	// Wait past cooldown expiry: acceptance unit must stay in review, while plan unit executes to active.
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		uPlanCur := gpuCall(t, app, "GET", "/api/units/"+planUID, nil, owner)
		if uPlanCur.body["unit"].(map[string]any)["status"] == "active" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	// Give a small extra buffer past cooldown expiry for the cancelled acceptance timer.
	time.Sleep(120 * time.Millisecond)

	uAccAfter := gpuCall(t, app, "GET", "/api/units/"+accUID, nil, owner)
	if uAccAfter.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("cancelled delivery acceptance unit must remain in review after cooldown expiry, got %v",
			uAccAfter.body["unit"].(map[string]any)["status"])
	}
	uPlanAfter := gpuCall(t, app, "GET", "/api/units/"+planUID, nil, owner)
	if uPlanAfter.body["unit"].(map[string]any)["status"] != "active" {
		t.Fatalf("still-allowed plan approval unit should execute to active after cooldown expiry, got %v",
			uPlanAfter.body["unit"].(map[string]any)["status"])
	}
}
