// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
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
