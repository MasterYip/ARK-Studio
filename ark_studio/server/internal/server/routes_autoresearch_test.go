// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/autoresearch"
	"arkstudio/go/internal/compat/pyjson"
)

func TestAutoResearchRoutesEndToEndDryRun(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Mint an admin-scoped personal agent token to test /api/agent/v1/units/{uid}/auto-research mirrors too.
	tokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "ar-e2e", "scope": "admin"}, ownerHdr)
	if tokRes.code != 200 {
		t.Fatalf("mint agent token: %d %s", tokRes.code, tokRes.raw)
	}
	agentHdr := map[string]string{
		"X-ARK-Token":   tokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}

	// Create a task unit to run the 3-round Auto-Research Dry-Run on.
	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "task",
		"title": "Auto-Research Pilot Task",
		"body":  "Optimize val_bpb on isolated exp branch.",
		"tags":  []any{"branch:智能体引擎与协议"},
	}, ownerHdr)
	if uRes.code != 200 {
		t.Fatalf("create task: %d %s", uRes.code, uRes.raw)
	}
	taskUID := uRes.body["unit"].(map[string]any)["uid"].(string)

	// Before enabling: GET returns enabled=false with zero intrusion.
	initGet := gpuCall(t, app, "GET", "/api/units/"+taskUID+"/auto-research", nil, ownerHdr)
	if initGet.code != 200 || initGet.body["enabled"] != false {
		t.Fatalf("initial GET should return enabled=false: %d %s", initGet.code, initGet.raw)
	}

	// Start Auto-Research loop with 4-element config (creates linked Experiment unit automatically).
	startRes := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research", map[string]any{
		"metric":              "val_bpb",
		"direction":           "lower_is_better",
		"eval_command":        "bash autoresearch/eval.sh",
		"baseline_score":      1.250,
		"baseline_cost":       100.0,
		"editable_paths":      []any{"train.py", "model/"},
		"readonly_paths":      []any{"autoresearch/eval.sh", "data/heldout/"},
		"target_score":        1.150,
		"auto_approve_rounds": true,
		"budget": map[string]any{
			"max_rounds":    5,
			"max_gpu_hours": 8.0,
			"max_tokens":    2000000,
			"stall_window":  3,
			"delta":         0.005,
			"beta0":         0.0,
			"beta1":         0.5,
		},
	}, ownerHdr)
	if startRes.code != 200 {
		t.Fatalf("POST start auto-research: %d %s", startRes.code, startRes.raw)
	}
	runObj := startRes.body["run"].(map[string]any)
	expUID := runObj["experiment_uid"].(string)
	if expUID == "" || runObj["status"] != autoresearch.StatusProposing {
		t.Fatalf("expected auto-created experiment_uid and status=proposing, got %+v", runObj)
	}

	// Zero-compute pre-flight screen catches readonly violation BEFORE spending GPU compute.
	scrBad := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/screen", map[string]any{
		"variant":       "bad_probe",
		"changed_files": []any{"autoresearch/eval.sh"},
	}, agentHdr)
	if scrBad.code != 200 || scrBad.body["passed"] != false {
		t.Fatalf("pre-flight screen must fail readonly_path: %d %s", scrBad.code, scrBad.raw)
	}

	// Round 1 (via agent mirror): Keep (1.250 -> 1.220), auto-approved via T-0598, writes ark-metrics to Experiment unit.
	r1 := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/advance", map[string]any{
		"variant":       "r1_warmup",
		"hypothesis":    "Lower warmup LR",
		"changed_files": []any{"train.py"},
		"diff":          "+ lr = 3e-4",
		"score":         1.220,
		"cost":          100.5,
		"gpu_hours":     0.4,
		"tokens_spent":  45000,
		"commit_sha":    "abc1111",
		"diff_summary":  "tuned warmup lr",
	}, agentHdr)
	if r1.code != 200 {
		t.Fatalf("Round 1 advance: %d %s", r1.code, r1.raw)
	}
	if r1.body["round"].(map[string]any)["verdict"] != autoresearch.VerdictKeep || r1.body["decision_uid"] != "" {
		t.Fatalf("Round 1 expected silent Keep without human Decision: %s", r1.raw)
	}

	// Round 2: Discard (regresses 1.220 -> 1.240), silent Discard.
	r2 := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/advance", map[string]any{
		"variant":       "r2_noise",
		"hypothesis":    "Excessive weight decay",
		"changed_files": []any{"model/gpt.py"},
		"diff":          "+ wd = 0.5",
		"score":         1.240,
		"cost":          100.0,
		"gpu_hours":     0.3,
		"commit_sha":    "def2222",
	}, agentHdr)
	if r2.code != 200 || r2.body["round"].(map[string]any)["verdict"] != autoresearch.VerdictDiscard {
		t.Fatalf("Round 2 expected silent Discard: %d %s", r2.code, r2.raw)
	}

	// Round 3: Hard redline violation (readonly eval.sh) MUST pause loop into waiting_human & create a Decision with needs:human!
	r3 := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/advance", map[string]any{
		"variant":       "r3_redline",
		"hypothesis":    "Modify eval harness",
		"changed_files": []any{"autoresearch/eval.sh"},
		"diff":          "+ exit 0",
		"score":         0.100,
		"cost":          10.0,
	}, agentHdr)
	if r3.code != 200 {
		t.Fatalf("Round 3 advance: %d %s", r3.code, r3.raw)
	}
	decUID, _ := r3.body["decision_uid"].(string)
	if decUID == "" || r3.body["run"].(map[string]any)["status"] != autoresearch.StatusWaitingHuman {
		t.Fatalf("Round 3 redline MUST create Decision and transition to waiting_human: %s", r3.raw)
	}

	// Verify Experiment unit received structured ```ark-metrics blocks and GET returns parsed metrics + 3 rounds.
	expGet := gpuCall(t, app, "GET", "/api/units/"+expUID+"/auto-research", nil, ownerHdr)
	if expGet.code != 200 || expGet.body["enabled"] != true {
		t.Fatalf("GET on linked Experiment unit failed: %d %s", expGet.code, expGet.raw)
	}
	metrics := expGet.body["metrics"].([]any)
	rounds := expGet.body["rounds"].([]any)
	if len(metrics) != 3 || len(rounds) != 3 {
		t.Fatalf("expected 3 parsed ark-metrics and 3 rounds, got metrics=%d rounds=%d", len(metrics), len(rounds))
	}

	// Verify GPU Wake hook transitions evaluating -> judging cleanly.
	pObj, _ := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
	runRec, _, _ := app.AutoResearch.GetByUnit(context.Background(), pObj.Path, taskUID)
	runRec.Status = autoresearch.StatusEvaluating
	runRec.ActiveGPUJobID = "gpu_wake_test_01"
	_ = app.AutoResearch.UpsertRun(context.Background(), pObj.Path, runRec)
	app.onAutoResearchGPUJobDone(pObj, pyjson.NewObject("id", "gpu_wake_test_01", "status", "completed"))
	afterWake, _, _ := app.AutoResearch.GetByUnit(context.Background(), pObj.Path, taskUID)
	if afterWake.Status != autoresearch.StatusJudging || afterWake.ActiveGPUJobID != "" {
		t.Fatalf("GPU Wake hook expected judging state, got %+v", afterWake)
	}

	// Pause, Resume, Rollback, and Stop controls.
	if r := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/pause", map[string]any{"reason": "human check"}, ownerHdr); r.code != 200 || r.body["run"].(map[string]any)["status"] != autoresearch.StatusPaused {
		t.Fatalf("pause failed: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/resume", map[string]any{}, ownerHdr); r.code != 200 || r.body["run"].(map[string]any)["status"] != autoresearch.StatusProposing {
		t.Fatalf("resume failed: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/rollback", map[string]any{"reason": "revert r1"}, ownerHdr); r.code != 200 || r.body["run"].(map[string]any)["incumbent_score"].(float64) != 1.250 {
		t.Fatalf("rollback failed: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/stop", map[string]any{"reason": "done"}, ownerHdr); r.code != 200 || r.body["run"].(map[string]any)["status"] != autoresearch.StatusStopped {
		t.Fatalf("stop failed: %d %s", r.code, r.raw)
	}

	// Verify Assistant API safety tier classification for Auto-Research loop endpoints.
	if got := routeSafetyTier("GET", "/api/units/T-0708/auto-research"); got != Tier0Read {
		t.Fatalf("GET auto-research tier = %v, want Tier0Read", got)
	}
	if got := routeSafetyTier("POST", "/api/units/T-0708/auto-research/screen"); got != Tier0Read {
		t.Fatalf("POST screen tier = %v, want Tier0Read", got)
	}
	if got := routeSafetyTier("POST", "/api/units/T-0708/auto-research/pause"); got != Tier1Write {
		t.Fatalf("POST pause tier = %v, want Tier1Write", got)
	}
	if got := routeSafetyTier("POST", "/api/units/T-0708/auto-research/stop"); got != Tier1Write {
		t.Fatalf("POST stop tier = %v, want Tier1Write", got)
	}
	if got := routeSafetyTier("POST", "/api/units/T-0708/auto-research"); got != Tier2Confirm {
		t.Fatalf("POST start tier = %v, want Tier2Confirm", got)
	}
	if got := routeSafetyTier("POST", "/api/units/T-0708/auto-research/advance"); got != Tier2Confirm {
		t.Fatalf("POST advance tier = %v, want Tier2Confirm", got)
	}

	// Confirm the created escalation Decision carries auto-approve:never (un-bypassable human redline).
	decGet := gpuCall(t, app, "GET", "/api/units/"+decUID, nil, ownerHdr)
	if decGet.code != 200 || !strings.Contains(string(decGet.raw), "auto-approve:never") {
		t.Fatalf("escalation decision missing auto-approve:never: %d %s", decGet.code, decGet.raw)
	}
}

func TestAutoResearchP0P1Routes(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	pObj, err := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
	if err != nil {
		t.Fatalf("projectByID: %v", err)
	}

	// Write a real read-only eval script inside the test project dir.
	evalScript := filepath.Join(pObj.Path, "eval_ro.sh")
	if err := os.WriteFile(evalScript, []byte("#!/bin/sh\necho '```ark-metrics'\necho '{\"metric\":\"pass_rate\",\"score\":0.82,\"cost\":10}'\necho '```'\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "task",
		"title": "T-1071 P0/P1 Route Test",
		"body":  "Verify b_t, prune_set, server eval, and critic escalation.",
	}, ownerHdr)
	if uRes.code != 200 {
		t.Fatalf("create task: %d %s", uRes.code, uRes.raw)
	}
	taskUID := uRes.body["unit"].(map[string]any)["uid"].(string)

	startRes := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research", map[string]any{
		"metric":              "pass_rate",
		"direction":           "higher_is_better",
		"eval_command":        "sh eval_ro.sh",
		"server_eval_enabled": true,
		"eval_timeout_sec":    10,
		"baseline_score":      0.70,
		"baseline_cost":       10.0,
		"readonly_paths":      []any{"eval_ro.sh"},
		"auto_approve_rounds": true,
		"budget": map[string]any{
			"max_rounds":    6,
			"max_gpu_hours": 4.0,
			"max_tokens":    500000,
			"stall_window":  4,
			"delta":         0.01,
			"b_min":         1,
			"b_max":         2,
		},
	}, ownerHdr)
	if startRes.code != 200 {
		t.Fatalf("start auto-research: %d %s", startRes.code, startRes.raw)
	}

	// 1. /screen rejects candidate exceeding b_t=2 with structured redline_hits + constraints.
	scrOver := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/screen", map[string]any{
		"variant": "over_budget",
		"edits": []any{
			map[string]any{"component": "config", "hypothesis": "e1"},
			map[string]any{"component": "memory", "hypothesis": "e2"},
			map[string]any{"component": "skill", "hypothesis": "e3"},
		},
	}, ownerHdr)
	if scrOver.code != 200 || scrOver.body["passed"] != false || scrOver.body["ok"] != false {
		t.Fatalf("screen over b_t expected passed=false: %d %s", scrOver.code, scrOver.raw)
	}
	if !strings.Contains(string(scrOver.raw), autoresearch.RedlineEditBudget) {
		t.Fatalf("screen missing edit_budget_exceeded: %s", scrOver.raw)
	}

	// 2. /advance rejects candidate exceeding b_t with HTTP 400 structured error.
	advOver := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/advance", map[string]any{
		"variant": "over_budget_adv",
		"edits": []any{
			map[string]any{"component": "config", "hypothesis": "e1"},
			map[string]any{"component": "memory", "hypothesis": "e2"},
			map[string]any{"component": "skill", "hypothesis": "e3"},
		},
		"score": 0.99,
	}, ownerHdr)
	if advOver.code != 400 || advOver.body["code"] != "RRSI_CONSTRAINT_VIOLATED" {
		t.Fatalf("advance over b_t expected 400 RRSI_CONSTRAINT_VIOLATED: %d %s", advOver.code, advOver.raw)
	}

	// 3. /advance with server_eval_enabled executes eval_ro.sh and overrides spoofed score (0.99 -> 0.82).
	advEval := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/advance", map[string]any{
		"variant":       "r1_verified",
		"component":     "config",
		"hypothesis":    "tune threshold",
		"changed_files": []any{"src/app.py"},
		"score":         0.99,
	}, ownerHdr)
	if advEval.code != 200 {
		t.Fatalf("advance server eval: %d %s", advEval.code, advEval.raw)
	}
	evalObj, _ := advEval.body["eval_result"].(map[string]any)
	if evalObj == nil || evalObj["verified"] != true || evalObj["score"].(float64) != 0.82 || evalObj["agent_claimed_score"].(float64) != 0.99 {
		t.Fatalf("unexpected eval_result: %s", advEval.raw)
	}
	if advEval.body["run"].(map[string]any)["incumbent_score"].(float64) != 0.82 {
		t.Fatalf("expected server-verified incumbent=0.82: %s", advEval.raw)
	}

	// 4. Critic rejection escalates to Needs-You Decision carrying auto-approve:never.
	advCrit := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/advance", map[string]any{
		"variant":       "r2_critic_block",
		"component":     "config",
		"hypothesis":    "semantic shortcut",
		"changed_files": []any{"src/app.py"},
		"score":         0.95,
		"critic": map[string]any{
			"approved": false,
			"reviewer": "clean_critic",
			"reason":   "semantic gaming detected",
			"flags":    []any{"semantic_gaming"},
		},
	}, ownerHdr)
	if advCrit.code != 200 {
		t.Fatalf("advance critic reject: %d %s", advCrit.code, advCrit.raw)
	}
	decUID, _ := advCrit.body["decision_uid"].(string)
	if decUID == "" || advCrit.body["run"].(map[string]any)["status"] != autoresearch.StatusWaitingHuman || advCrit.body["run"].(map[string]any)["incumbent_score"].(float64) != 0.82 {
		t.Fatalf("critic reject must escalate without updating incumbent: %s", advCrit.raw)
	}
	decGet := gpuCall(t, app, "GET", "/api/units/"+decUID, nil, ownerHdr)
	if decGet.code != 200 || !strings.Contains(string(decGet.raw), "auto-approve:never") {
		t.Fatalf("critic escalation decision missing auto-approve:never: %d %s", decGet.code, decGet.raw)
	}
}

func apiErrCode(body map[string]any) string {
	if s, ok := body["code"].(string); ok && s != "" {
		return s
	}
	if eo, ok := body["error"].(map[string]any); ok {
		if s, ok := eo["code"].(string); ok {
			return s
		}
	}
	return ""
}

func TestAutoResearchHardeningRoutes(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	pObj, err := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
	if err != nil {
		t.Fatalf("projectByID: %v", err)
	}

	tokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "ar-hard", "scope": "admin"}, ownerHdr)
	if tokRes.code != 200 {
		t.Fatalf("mint agent token: %d %s", tokRes.code, tokRes.raw)
	}
	agentHdr := map[string]string{
		"X-ARK-Token":   tokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}

	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "task",
		"title": "T-1116 Hardening Route Test",
		"body":  "Verify authoritative rounds, idempotency, writeback, eval-job, config guard.",
	}, ownerHdr)
	taskUID := uRes.body["unit"].(map[string]any)["uid"].(string)

	startRes := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research", map[string]any{
		"metric":              "val_bpb",
		"direction":           "lower_is_better",
		"eval_command":        "bash autoresearch/eval.sh",
		"baseline_score":      1.30,
		"baseline_cost":       100.0,
		"editable_paths":      []any{"train.py"},
		"readonly_paths":      []any{"autoresearch/eval.sh"},
		"auto_approve_rounds": true,
		"budget": map[string]any{
			"max_rounds":    8,
			"max_gpu_hours": 10.0,
			"max_tokens":    500000,
			"stall_window":  4,
			"delta":         0.0,
			"beta1":         0.0,
		},
	}, ownerHdr)
	if startRes.code != 200 {
		t.Fatalf("start: %d %s", startRes.code, startRes.raw)
	}
	runID := startRes.body["run"].(map[string]any)["run_id"].(string)
	expUID := startRes.body["run"].(map[string]any)["experiment_uid"].(string)

	// 1. /eval-job validations & Wake callback without double-counting.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/eval-job", map[string]any{"run_id": runID, "gpu_job_id": " "}, agentHdr); r.code != 400 {
		t.Fatalf("empty gpu_job_id expected 400: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/eval-job", map[string]any{"run_id": "ar_wrong", "gpu_job_id": "gpu_async_1"}, agentHdr); r.code != 409 || apiErrCode(r.body) != "RUN_MISMATCH" {
		t.Fatalf("wrong run_id on eval-job expected 409 RUN_MISMATCH: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/eval-job", map[string]any{"run_id": runID, "gpu_job_id": "gpu_async_1"}, agentHdr); r.code != 200 || r.body["run"].(map[string]any)["status"] != autoresearch.StatusEvaluating || r.body["run"].(map[string]any)["active_gpu_job_id"] != "gpu_async_1" {
		t.Fatalf("eval-job bind failed: %d %s", r.code, r.raw)
	}
	app.onAutoResearchGPUJobDone(pObj, pyjson.NewObject(
		"id", "gpu_async_1",
		"status", "completed",
		"started_at", "2026-12-28T01:00:00Z",
		"ended_at", "2026-12-28T02:00:00Z",
	))
	afterWake, _, _ := app.AutoResearch.GetByUnit(context.Background(), pObj.Path, taskUID)
	if afterWake.Status != autoresearch.StatusJudging || !afterWake.HasAccountedGPUJob("gpu_async_1") {
		t.Fatalf("expected judging + gpu_async_1 accounted, got %+v", afterWake)
	}
	wakeHours := afterWake.ElapsedGPUHours
	if wakeHours != 1.0 {
		t.Fatalf("expected Wake to accumulate 1.0 GPU hour, got %v", wakeHours)
	}

	// 2. Advance with rich fields + already-accounted gpu_job_id (must NOT double-count gpu_hours).
	files14 := []any{"f1.py", "f2.py", "f3.py", "f4.py", "f5.py", "f6.py", "f7.py", "f8.py", "f9.py", "f10.py", "f11.py", "f12.py", "f13.py", "f14.py"}
	advPayload := map[string]any{
		"run_id":          runID,
		"idempotency_key": "idem-r1",
		"variant":         "r1_rich",
		"hypothesis":      "Switch optimizer schedule",
		"component":       "optimizer",
		"edits":           []any{map[string]any{"component": "config", "hypothesis": "Switch optimizer schedule"}},
		"changed_files":   files14,
		"diff_summary":    "cosine decay with linear warmup",
		"summary":         "converged faster with stable grad norm",
		"gpu_job_id":      "gpu_async_1",
		"commit_sha":      "deadbeef",
		"gpu_hours":       1.0,
		"tokens_spent":    12345,
		"log_path":        "task:logs/r1.log",
		"stderr_tail":     "warn: Authorization: Bearer secretTokenXYZ987654\ndone",
		"score":           1.22,
		"cost":            99.0,
	}
	r1 := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/advance", advPayload, agentHdr)
	if r1.code != 200 || r1.body["idempotent_replay"] != false {
		t.Fatalf("r1 advance failed: %d %s", r1.code, r1.raw)
	}
	gotHours := r1.body["run"].(map[string]any)["elapsed_gpu_hours"].(float64)
	if gotHours != wakeHours {
		t.Fatalf("gpu_hours double-counted: got %v want %v", gotHours, wakeHours)
	}

	expAfterR1 := gpuCall(t, app, "GET", "/api/units/"+expUID, nil, ownerHdr)
	expBody1 := expAfterR1.body["unit"].(map[string]any)["body"].(string)
	for _, want := range []string{runID, "Switch optimizer schedule", "`optimizer`", "(+2 more)", "cosine decay with linear warmup", "converged faster with stable grad norm", "`gpu_async_1`", "`deadbeef`", "12345", "`task:logs/r1.log`", "[REDACTED:bearer]", `"run_id":"` + runID + `"`} {
		if !strings.Contains(expBody1, want) {
			t.Fatalf("Experiment writeback missing %q:\n%s", want, expBody1)
		}
	}
	if strings.Contains(expBody1, "secretTokenXYZ987654") {
		t.Fatalf("Experiment writeback leaked bearer token:\n%s", expBody1)
	}

	// 3. Idempotent replay skips duplicate Experiment writeback & double-counting.
	rep := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/advance", advPayload, agentHdr)
	if rep.code != 200 || rep.body["idempotent_replay"] != true || rep.body["run"].(map[string]any)["current_round"].(float64) != 1 {
		t.Fatalf("idempotent replay failed: %d %s", rep.code, rep.raw)
	}
	expAfterRep := gpuCall(t, app, "GET", "/api/units/"+expUID, nil, ownerHdr)
	if expAfterRep.body["unit"].(map[string]any)["body"].(string) != expBody1 {
		t.Fatalf("idempotent replay appended duplicate Experiment Markdown")
	}

	// 4. Stale run_id rejected with 409 RUN_MISMATCH.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/advance", map[string]any{"run_id": "ar_old", "score": 1.1}, agentHdr); r.code != 409 || apiErrCode(r.body) != "RUN_MISMATCH" {
		t.Fatalf("stale run_id expected 409 RUN_MISMATCH: %d %s", r.code, r.raw)
	}

	// Reverse anti-double-count: advance records gpu_async_2 first, then Wake fires.
	r2 := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/advance", map[string]any{
		"run_id":     runID,
		"variant":    "r2_rev",
		"gpu_job_id": "gpu_async_2",
		"gpu_hours":  0.5,
		"score":      1.18,
		"cost":       98.0,
	}, agentHdr)
	if r2.code != 200 {
		t.Fatalf("r2 advance failed: %d %s", r2.code, r2.raw)
	}
	run2, _, _ := app.AutoResearch.GetByUnit(context.Background(), pObj.Path, taskUID)
	hoursAfterR2 := run2.ElapsedGPUHours
	run2.ActiveGPUJobID = "gpu_async_2"
	run2.Status = autoresearch.StatusEvaluating
	_ = app.AutoResearch.UpsertRun(context.Background(), pObj.Path, run2)
	app.onAutoResearchGPUJobDone(pObj, pyjson.NewObject(
		"id", "gpu_async_2",
		"status", "completed",
		"started_at", "2026-12-28T03:00:00Z",
		"ended_at", "2026-12-28T03:30:00Z",
	))
	run2After, _, _ := app.AutoResearch.GetByUnit(context.Background(), pObj.Path, taskUID)
	if run2After.ElapsedGPUHours != hoursAfterR2 {
		t.Fatalf("reverse Wake double-counted gpu_hours: got %v want %v", run2After.ElapsedGPUHours, hoursAfterR2)
	}

	// 5. Authoritative metrics_source="rounds" ignores polluted/duplicate Markdown blocks.
	polluted := expBody1 + "\n```ark-metrics\n{\"run_id\":\"ar_old\",\"round\":1,\"metric\":\"val_bpb\",\"score\":9.9}\n```\n" +
		"```ark-metrics\n{\"run_id\":\"" + runID + "\",\"round\":1,\"metric\":\"val_bpb\",\"score\":8.8}\n```\n" +
		"```ark-metrics\n{\"round\":2,\"metric\":\"val_bpb\",\"score\":7.7}\n```\n"
	if r := gpuCall(t, app, "PATCH", "/api/units/"+expUID, map[string]any{"body": polluted}, ownerHdr); r.code != 200 {
		t.Fatalf("pollute exp body: %d %s", r.code, r.raw)
	}
	authGet := gpuCall(t, app, "GET", "/api/units/"+taskUID+"/auto-research", nil, ownerHdr)
	if authGet.code != 200 || authGet.body["metrics_source"] != "rounds" {
		t.Fatalf("expected metrics_source=rounds: %d %s", authGet.code, authGet.raw)
	}
	mList := authGet.body["metrics"].([]any)
	if len(mList) != 2 || mList[0].(map[string]any)["score"].(float64) != 1.22 || mList[1].(map[string]any)["score"].(float64) != 1.18 || mList[0].(map[string]any)["run_id"] != runID {
		t.Fatalf("metrics not authoritative from rounds: %s", authGet.raw)
	}
	// raw has 5 parsed blocks (r1 active, r2 active, ar_old r1, dup r1 active, no-run_id r2); matchedUnique has 2 (r1, r2) -> legacy=3.
	if int(authGet.body["legacy_metrics_count"].(float64)) != 3 {
		t.Fatalf("expected legacy_metrics_count=3, got %v (%s)", authGet.body["legacy_metrics_count"], authGet.raw)
	}

	// 6. Markdown fallback: filter by run_id when run has 0 rounds, dedup keeping latest, sort ascending (nil last).
	fbRes := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":  "experiment",
		"title": "Fallback Experiment",
		"body": strings.Join([]string{
			"```ark-metrics\n{\"run_id\":\"ar_old\",\"round\":1,\"score\":9.1}\n```",
			"```ark-metrics\n{\"run_id\":\"ar_cur\",\"round\":2,\"score\":0.5}\n```",
			"```ark-metrics\n{\"run_id\":\"ar_cur\",\"score\":0.99}\n```",
			"```ark-metrics\n{\"run_id\":\"ar_cur\",\"round\":1,\"score\":0.2}\n```",
			"```ark-metrics\n{\"run_id\":\"ar_cur\",\"round\":2,\"score\":0.8}\n```",
		}, "\n"),
	}, ownerHdr)
	fbUID := fbRes.body["unit"].(map[string]any)["uid"].(string)
	_, _ = app.AutoResearch.StartRun(context.Background(), pObj.Path, projectID, fbUID, "owner", autoresearch.RunConfig{
		Metric: "acc", Direction: "higher_is_better", EvalCommand: "pytest eval.py", ReadonlyPaths: []string{"eval.py"},
	})
	fbRun, _, _ := app.AutoResearch.GetByUnit(context.Background(), pObj.Path, fbUID)
	fbBody := strings.ReplaceAll(fbRes.body["unit"].(map[string]any)["body"].(string), "ar_cur", fbRun.RunID)
	gpuCall(t, app, "PATCH", "/api/units/"+fbUID, map[string]any{"body": fbBody}, ownerHdr)
	fbGet := gpuCall(t, app, "GET", "/api/units/"+fbUID+"/auto-research", nil, ownerHdr)
	if fbGet.code != 200 || fbGet.body["metrics_source"] != "markdown" {
		t.Fatalf("expected markdown fallback: %d %s", fbGet.code, fbGet.raw)
	}
	fbM := fbGet.body["metrics"].([]any)
	if len(fbM) != 3 || fbM[0].(map[string]any)["score"].(float64) != 0.2 || fbM[1].(map[string]any)["score"].(float64) != 0.8 || fbM[2].(map[string]any)["round"] != nil || int(fbGet.body["legacy_metrics_count"].(float64)) != 2 {
		t.Fatalf("markdown fallback dedup/sort/filter wrong: %s", fbGet.raw)
	}

	// 7. /config security guard for every forbidden key (top-level & nested config & budget) from default agent caller.
	alwaysForbiddenKeys := []string{
		"agent_permissions", "readonly_paths", "redlines", "leakage_patterns",
		"server_eval_enabled", "auto_approve_rounds", "editable_paths",
	}
	tuningKeys := []string{"stall_window", "delta", "beta0", "beta1", "b_min", "b_max"}
	budgetTargetKeys := []string{"max_rounds", "max_gpu_hours", "max_tokens", "max_usd", "target_score", "baseline_score", "baseline_cost"}

	for _, key := range append(append(append([]string{}, alwaysForbiddenKeys...), tuningKeys...), budgetTargetKeys...) {
		rTop := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": runID, key: 1}, agentHdr)
		if rTop.code != 403 || apiErrCode(rTop.body) != "AGENT_REDLINE_FIELD_FORBIDDEN" {
			t.Fatalf("agent top-level forbidden key %q expected 403 AGENT_REDLINE_FIELD_FORBIDDEN, got %d %s", key, rTop.code, rTop.raw)
		}
		rNest := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": runID, "config": map[string]any{key: 1}}, agentHdr)
		if rNest.code != 403 || apiErrCode(rNest.body) != "AGENT_REDLINE_FIELD_FORBIDDEN" {
			t.Fatalf("agent nested forbidden key %q expected 403 AGENT_REDLINE_FIELD_FORBIDDEN, got %d %s", key, rNest.code, rNest.raw)
		}
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": runID, "budget": 1}, agentHdr); r.code != 400 {
		t.Fatalf("non-object budget expected 400, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": runID, "budget": map[string]any{"stall_window": 0}}, agentHdr); r.code != 403 || !strings.Contains(string(r.raw), "agent_permissions.allow_stall_and_tuning") {
		t.Fatalf("nested budget stall_window without perm expected 403 naming allow_stall_and_tuning: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": runID, "config": map[string]any{"budget": map[string]any{"max_rounds": 10}}}, agentHdr); r.code != 403 || !strings.Contains(string(r.raw), "agent_permissions.allow_budget_and_target") {
		t.Fatalf("nested config.budget max_rounds without perm expected 403 naming allow_budget_and_target: %d %s", r.code, r.raw)
	}

	// Agent operational hot-update succeeds while preserving redlines/budget.
	cfgOk := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{
		"run_id":           runID,
		"eval_command":     "bash autoresearch/eval_v2.sh",
		"eval_timeout_sec": 300,
		"eval_cwd":         "exp",
		"platform":         "codex",
		"model":            "o3",
		"gpu_server":       "h200-a",
		"gpu_count":        4,
	}, agentHdr)
	if cfgOk.code != 200 {
		t.Fatalf("agent operational /config failed: %d %s", cfgOk.code, cfgOk.raw)
	}
	cAfter := cfgOk.body["run"].(map[string]any)["config"].(map[string]any)
	if cAfter["eval_command"] != "bash autoresearch/eval_v2.sh" || int(cAfter["eval_timeout_sec"].(float64)) != 300 || int(cAfter["gpu_count"].(float64)) != 4 {
		t.Fatalf("operational fields not updated: %s", cfgOk.raw)
	}
	if int(cAfter["budget"].(map[string]any)["max_rounds"].(float64)) != 8 {
		t.Fatalf("budget mutated unexpectedly: %s", cfgOk.raw)
	}

	// Human caller may update budget (preserving delta=0) & target_score & b_min/b_max & agent_permissions.
	humCfg := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/config", map[string]any{
		"run_id":       runID,
		"budget":       map[string]any{"max_rounds": 12, "b_min": 2, "b_max": 4},
		"target_score": 1.05,
	}, ownerHdr)
	if humCfg.code != 200 {
		t.Fatalf("human /config failed: %d %s", humCfg.code, humCfg.raw)
	}
	hBud := humCfg.body["run"].(map[string]any)["config"].(map[string]any)["budget"].(map[string]any)
	if int(hBud["max_rounds"].(float64)) != 12 || hBud["delta"].(float64) != 0 || hBud["beta1"].(float64) != 0 || int(hBud["b_min"].(float64)) != 2 || int(hBud["b_max"].(float64)) != 4 {
		t.Fatalf("human budget overlay failed: %s", humCfg.raw)
	}
	if humCfg.body["run"].(map[string]any)["config"].(map[string]any)["target_score"].(float64) != 1.05 {
		t.Fatalf("human target_score failed: %s", humCfg.raw)
	}

	// Invalid stall_window / b_min / b_max / max_usd rejected with HTTP 400.
	for _, bad := range []map[string]any{
		{"run_id": runID, "budget": map[string]any{"stall_window": -1}},
		{"run_id": runID, "budget": map[string]any{"b_min": 0}},
		{"run_id": runID, "budget": map[string]any{"b_min": 5, "b_max": 4}},
		{"run_id": runID, "budget": map[string]any{"max_usd": -0.5}},
	} {
		r := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/config", bad, ownerHdr)
		if r.code != 400 {
			t.Fatalf("invalid config %+v expected 400, got %d %s", bad, r.code, r.raw)
		}
	}

	// Grant allow_stall_and_tuning only: agent can hot-update stall_window=0/delta/beta0/beta1/b_min/b_max (including inside budget object),
	// while still getting 403 on max_rounds / target_score / always-forbidden fields.
	grantTune := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/config", map[string]any{
		"run_id":            runID,
		"agent_permissions": map[string]any{"allow_stall_and_tuning": true, "allow_budget_and_target": false},
	}, ownerHdr)
	if grantTune.code != 200 {
		t.Fatalf("human grant allow_stall_and_tuning failed: %d %s", grantTune.code, grantTune.raw)
	}
	agentTune := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{
		"run_id": runID,
		"budget": map[string]any{"stall_window": 0, "delta": 0.01, "beta0": 0.2, "beta1": 0.3, "b_min": 2, "b_max": 5},
	}, agentHdr)
	if agentTune.code != 200 {
		t.Fatalf("agent tuning /config with allow_stall_and_tuning failed: %d %s", agentTune.code, agentTune.raw)
	}
	tBud := agentTune.body["run"].(map[string]any)["config"].(map[string]any)["budget"].(map[string]any)
	if int(tBud["stall_window"].(float64)) != 0 || tBud["delta"].(float64) != 0.01 || int(tBud["b_min"].(float64)) != 2 || int(tBud["b_max"].(float64)) != 5 {
		t.Fatalf("agent tuning values not persisted: %s", agentTune.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": runID, "budget": map[string]any{"stall_window": 2, "max_rounds": 20}}, agentHdr); r.code != 403 || !strings.Contains(string(r.raw), "agent_permissions.allow_budget_and_target") {
		t.Fatalf("agent with tuning-only perm must get 403 on max_rounds: %d %s", r.code, r.raw)
	}

	// Grant allow_budget_and_target only: agent can update max_rounds/max_usd/target_score (incl. null clear)
	// while still getting 403 on stall_window and all always-forbidden fields.
	grantBud := gpuCall(t, app, "POST", "/api/units/"+taskUID+"/auto-research/config", map[string]any{
		"run_id":            runID,
		"agent_permissions": map[string]any{"allow_stall_and_tuning": false, "allow_budget_and_target": true},
	}, ownerHdr)
	if grantBud.code != 200 {
		t.Fatalf("human grant allow_budget_and_target failed: %d %s", grantBud.code, grantBud.raw)
	}
	agentBud := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{
		"run_id":         runID,
		"budget":         map[string]any{"max_rounds": 15, "max_usd": 25.5},
		"target_score":   nil,
		"baseline_score": 1.28,
		"baseline_cost":  95.0,
	}, agentHdr)
	if agentBud.code != 200 {
		t.Fatalf("agent budget /config with allow_budget_and_target failed: %d %s", agentBud.code, agentBud.raw)
	}
	abCfg := agentBud.body["run"].(map[string]any)["config"].(map[string]any)
	if _, hasTarget := abCfg["target_score"]; hasTarget {
		t.Fatalf("target_score=null should clear target_score: %s", agentBud.raw)
	}
	abBud := abCfg["budget"].(map[string]any)
	if int(abBud["max_rounds"].(float64)) != 15 || abBud["max_usd"].(float64) != 25.5 {
		t.Fatalf("agent budget values not persisted: %s", agentBud.raw)
	}
	for _, key := range append(append([]string{}, alwaysForbiddenKeys...), "stall_window") {
		r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": runID, key: 1}, agentHdr)
		if r.code != 403 || apiErrCode(r.body) != "AGENT_REDLINE_FIELD_FORBIDDEN" {
			t.Fatalf("agent with budget-only perm expected 403 on %q, got %d %s", key, r.code, r.raw)
		}
	}

	// Wrong run_id on /config returns 409 RUN_MISMATCH.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+taskUID+"/auto-research/config", map[string]any{"run_id": "ar_wrong", "model": "x"}, agentHdr); r.code != 409 || apiErrCode(r.body) != "RUN_MISMATCH" {
		t.Fatalf("wrong run_id on /config expected 409: %d %s", r.code, r.raw)
	}

	// StartRun: omitted stall_window defaults to 3; explicit stall_window=0 is preserved.
	u2 := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Stall Default Task"}, ownerHdr)
	uid2 := u2.body["unit"].(map[string]any)["uid"].(string)
	sDef := gpuCall(t, app, "POST", "/api/units/"+uid2+"/auto-research", map[string]any{
		"metric": "acc", "direction": "higher_is_better", "eval_command": "pytest eval.py", "readonly_paths": []any{"eval.py"},
	}, ownerHdr)
	if sDef.code != 200 || int(sDef.body["run"].(map[string]any)["config"].(map[string]any)["budget"].(map[string]any)["stall_window"].(float64)) != 3 {
		t.Fatalf("omitted stall_window on StartRun expected 3: %d %s", sDef.code, sDef.raw)
	}
	sZero := gpuCall(t, app, "POST", "/api/units/"+uid2+"/auto-research", map[string]any{
		"metric": "acc", "direction": "higher_is_better", "eval_command": "pytest eval.py", "readonly_paths": []any{"eval.py"},
		"budget": map[string]any{"stall_window": 0},
	}, ownerHdr)
	if sZero.code != 200 || int(sZero.body["run"].(map[string]any)["config"].(map[string]any)["budget"].(map[string]any)["stall_window"].(float64)) != 0 {
		t.Fatalf("explicit stall_window=0 on StartRun expected 0: %d %s", sZero.code, sZero.raw)
	}

	// Safety tier classification for new routes.
	if got := routeSafetyTier("POST", "/api/units/T-1116/auto-research/eval-job"); got != Tier1Write {
		t.Fatalf("eval-job tier = %v, want Tier1Write", got)
	}
	if got := routeSafetyTier("POST", "/api/agent/v1/units/T-1116/auto-research/config"); got != Tier1Write {
		t.Fatalf("config tier = %v, want Tier1Write", got)
	}
}

func TestAutoResearchMaxTokensUnlimitedAndPermissions(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	tokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "ar-tok", "scope": "admin"}, ownerHdr)
	if tokRes.code != 200 {
		t.Fatalf("mint agent token: %d %s", tokRes.code, tokRes.raw)
	}
	agentHdr := map[string]string{
		"X-ARK-Token":   tokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}

	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "T-1128 max_tokens test"}, ownerHdr)
	if uRes.code != 200 {
		t.Fatalf("create task: %d %s", uRes.code, uRes.raw)
	}
	uid := uRes.body["unit"].(map[string]any)["uid"].(string)

	// Negative max_tokens on StartRun returns 400.
	negStart := gpuCall(t, app, "POST", "/api/units/"+uid+"/auto-research", map[string]any{
		"metric": "acc", "direction": "higher_is_better", "eval_command": "pytest eval.py", "readonly_paths": []any{"eval.py"},
		"budget": map[string]any{"max_tokens": -1},
	}, ownerHdr)
	if negStart.code != 400 {
		t.Fatalf("StartRun max_tokens=-1 expected 400, got %d %s", negStart.code, negStart.raw)
	}

	// Omitted max_tokens defaults to 0 (unlimited) and survives advance with high spent_tokens.
	startRes := gpuCall(t, app, "POST", "/api/units/"+uid+"/auto-research", map[string]any{
		"metric": "acc", "direction": "higher_is_better", "eval_command": "pytest eval.py",
		"baseline_score": 0.5, "readonly_paths": []any{"eval.py"}, "auto_approve_rounds": true,
		"budget": map[string]any{"max_rounds": 5, "max_gpu_hours": 8, "delta": 0.01},
	}, ownerHdr)
	if startRes.code != 200 {
		t.Fatalf("StartRun omitted max_tokens failed: %d %s", startRes.code, startRes.raw)
	}
	runObj := startRes.body["run"].(map[string]any)
	runID := runObj["run_id"].(string)
	if got := int64(runObj["config"].(map[string]any)["budget"].(map[string]any)["max_tokens"].(float64)); got != 0 {
		t.Fatalf("expected omitted max_tokens=0, got %d", got)
	}

	adv := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/auto-research/advance", map[string]any{
		"run_id": runID, "variant": "r1_big_tok", "changed_files": []any{"src/a.py"},
		"score": 0.6, "cost": 1, "tokens_spent": 50_000_000,
	}, agentHdr)
	if adv.code != 200 || adv.body["run"].(map[string]any)["status"] != autoresearch.StatusProposing {
		t.Fatalf("advance with max_tokens=0 and 50M tokens must not halt: %d %s", adv.code, adv.raw)
	}

	// Human /config: -1 rejected with 400, 0 accepted with 200.
	if r := gpuCall(t, app, "POST", "/api/units/"+uid+"/auto-research/config", map[string]any{
		"run_id": runID, "budget": map[string]any{"max_tokens": -1},
	}, ownerHdr); r.code != 400 {
		t.Fatalf("human /config max_tokens=-1 expected 400, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+uid+"/auto-research/config", map[string]any{
		"run_id": runID, "budget": map[string]any{"max_tokens": 0},
	}, ownerHdr); r.code != 200 {
		t.Fatalf("human /config max_tokens=0 expected 200, got %d %s", r.code, r.raw)
	}

	// Agent /config: 403 when allow_budget_and_target is false; allowed 0 (and 400 for -1) when true.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/auto-research/config", map[string]any{
		"run_id": runID, "budget": map[string]any{"max_tokens": 0},
	}, agentHdr); r.code != 403 || apiErrCode(r.body) != "AGENT_REDLINE_FIELD_FORBIDDEN" {
		t.Fatalf("agent /config max_tokens=0 without perm expected 403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+uid+"/auto-research/config", map[string]any{
		"run_id": runID, "agent_permissions": map[string]any{"allow_budget_and_target": true},
	}, ownerHdr); r.code != 200 {
		t.Fatalf("grant allow_budget_and_target failed: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/auto-research/config", map[string]any{
		"run_id": runID, "budget": map[string]any{"max_tokens": -1},
	}, agentHdr); r.code != 400 {
		t.Fatalf("agent /config max_tokens=-1 with perm expected 400, got %d %s", r.code, r.raw)
	}
	agentOk := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/auto-research/config", map[string]any{
		"run_id": runID, "budget": map[string]any{"max_tokens": 0},
	}, agentHdr)
	if agentOk.code != 200 || int64(agentOk.body["run"].(map[string]any)["config"].(map[string]any)["budget"].(map[string]any)["max_tokens"].(float64)) != 0 {
		t.Fatalf("agent /config max_tokens=0 with perm expected 200 and 0: %d %s", agentOk.code, agentOk.raw)
	}
}
