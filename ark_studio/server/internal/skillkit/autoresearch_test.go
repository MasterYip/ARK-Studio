// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package skillkit

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestAutoResearchSpecAndProgramRender(t *testing.T) {
	spec := ExampleAutoResearchSpec(pyjson.NewObject("name", "NanoGPT BPB"))
	res, err := ValidateAutoResearchSpec(spec)
	if err != nil {
		t.Fatalf("ValidateAutoResearchSpec error: %v", err)
	}
	if res.Value("ok") != true {
		t.Fatalf("expected valid default spec, got %v", res)
	}

	rendered, err := RenderTemplate("auto-research", "program.md", pyjson.NewObject(
		"task_title", "NanoGPT BPB",
		"metric", "val_bpb",
		"direction", "lower_is_better",
		"target_score", 1.12,
	), nil)
	if err != nil {
		t.Fatalf("RenderTemplate program.md: %v", err)
	}
	text := pyjson.Str(rendered.Value("text"))
	for _, want := range []string{"NanoGPT BPB", "val_bpb", "lower_is_better", "1.12", "autoresearch/eval.sh"} {
		if !strings.Contains(text, want) {
			t.Fatalf("program.md missing %q:\n%s", want, text)
		}
	}

	specRender, err := RenderTemplate("auto-research", "experiment_spec.json", pyjson.NewObject("metric", "loss"), nil)
	if err != nil {
		t.Fatalf("RenderTemplate experiment_spec.json: %v", err)
	}
	if !strings.Contains(pyjson.Str(specRender.Value("text")), `"metric": "loss"`) {
		t.Fatalf("experiment_spec.json missing overridden metric: %s", pyjson.Str(specRender.Value("text")))
	}

	// Overlapping editable_paths and readonly_paths + traversal path must fail validation.
	bad := pyjson.NewObject(
		"metric", "val_bpb",
		"direction", "sideways",
		"eval_command", "bash eval.sh",
		"editable_paths", []any{"eval.sh", "../escape.py"},
		"readonly_paths", []any{"eval.sh"},
		"budget", pyjson.NewObject("max_rounds", int64(0)),
	)
	badRes, err := ValidatePayload("auto-research", "spec", bad, "", false, nil)
	if err != nil {
		t.Fatalf("ValidatePayload spec: %v", err)
	}
	if badRes.Value("ok") != false {
		t.Fatalf("expected invalid spec to fail, got %v", badRes)
	}
	errs := badRes.Value("errors").([]any)
	if len(errs) < 4 {
		t.Fatalf("expected >=4 errors (direction, overlap, .., max_rounds<=0), got %v", errs)
	}
}

func TestAutoResearchDecideLowerIsBetter(t *testing.T) {
	// Keep: val_bpb drops from 1.250 -> 1.230 (dS=+0.020 > delta=0.005) with dC=+0.005 <= beta1*dS (0.010).
	// Meanwhile v2_expensive has the same gain but +5% cost (> budget 1%) -> rejected by RRSI cost rule.
	keepPayload := pyjson.NewObject(
		"metric", "val_bpb",
		"direction", "lower_is_better",
		"target_score", 1.15,
		"round", int64(1),
		"incumbent", pyjson.NewObject("score", 1.250, "cost", 100.0),
		"s_star", 1.250,
		"rrsi_config", pyjson.NewObject("delta", 0.005, "beta0", 0.0, "beta1", 0.5),
		"budget", pyjson.NewObject("max_rounds", int64(10), "max_gpu_hours", 8.0),
		"usage", pyjson.NewObject("round", int64(1), "elapsed_gpu_hours", 1.0),
		"candidates", []any{
			pyjson.NewObject("variant", "v1_lr", "score", 1.230, "cost", 100.5, "hypothesis", "lower warmup lr"),
			pyjson.NewObject("variant", "v2_expensive", "score", 1.225, "cost", 105.0, "hypothesis", "huge model"),
		},
	)
	res, err := DecideAutoResearchRound(keepPayload)
	if err != nil {
		t.Fatalf("DecideAutoResearchRound keep: %v", err)
	}
	if res.Value("verdict") != "keep" || res.Value("winner") != "v1_lr" || res.Value("next_action") != "continue" || res.Value("escalate_human") != false {
		t.Fatalf("unexpected lower_is_better keep decision: %v", res)
	}
	if res.Value("winner_score") != 1.230 {
		t.Fatalf("expected raw winner_score=1.230, got %v", res.Value("winner_score"))
	}

	// Discard: candidate regresses or small gain (+0.001) is outweighed by cost increase (+2% -> shaped < 0).
	discardPayload := copyObj(keepPayload)
	discardPayload.Set("candidates", []any{
		pyjson.NewObject("variant", "v_noisy_costly", "score", 1.249, "cost", 102.0),
		pyjson.NewObject("variant", "v_worse", "score", 1.260, "cost", 100.0),
	})
	discRes, err := DecideAutoResearchRound(discardPayload)
	if err != nil {
		t.Fatalf("DecideAutoResearchRound discard: %v", err)
	}
	if discRes.Value("verdict") != "discard" || discRes.Value("winner") != nil || discRes.Value("next_action") != "continue" {
		t.Fatalf("unexpected discard decision: %v", discRes)
	}

	// Target reached: val_bpb drops to 1.140 <= target_score 1.15 -> keep + notify_target_reached + escalate_human.
	targetPayload := copyObj(keepPayload)
	targetPayload.Set("candidates", []any{
		pyjson.NewObject("variant", "v_target", "score", 1.140, "cost", 100.0),
	})
	tRes, err := DecideAutoResearchRound(targetPayload)
	if err != nil {
		t.Fatalf("DecideAutoResearchRound target: %v", err)
	}
	if tRes.Value("verdict") != "keep" || tRes.Value("target_reached") != true || tRes.Value("next_action") != "notify_target_reached" || tRes.Value("escalate_human") != true {
		t.Fatalf("unexpected target_reached decision: %v", tRes)
	}
}

func TestAutoResearchDecideHigherIsBetter(t *testing.T) {
	payload := pyjson.NewObject(
		"metric", "accuracy",
		"direction", "higher_is_better",
		"incumbent", pyjson.NewObject("score", 0.70, "cost", 100.0),
		"s_star", 0.70,
		"rrsi_config", pyjson.NewObject("delta", 0.01),
		"candidates", []any{
			pyjson.NewObject("variant", "cand_good", "score", 0.74, "cost", 101.0),
		},
	)
	res, err := DecideAutoResearchRound(payload)
	if err != nil {
		t.Fatalf("DecideAutoResearchRound higher_is_better: %v", err)
	}
	if res.Value("verdict") != "keep" || res.Value("winner") != "cand_good" || res.Value("winner_score") != 0.74 {
		t.Fatalf("unexpected higher_is_better result: %v", res)
	}
}

func TestAutoResearchRedlinesAndLeakage(t *testing.T) {
	// Readonly path violation must reject candidate and trigger escalation.
	roPayload := pyjson.NewObject(
		"metric", "val_bpb",
		"direction", "lower_is_better",
		"readonly_paths", []any{"autoresearch/eval.sh", "data/heldout"},
		"incumbent", pyjson.NewObject("score", 1.25, "cost", 100.0),
		"candidates", []any{
			pyjson.NewObject(
				"variant", "cheat_eval",
				"score", 0.50,
				"cost", 100.0,
				"changed_files", []any{"train.py", "data/heldout/val.bin"},
			),
		},
	)
	roRes, err := DecideAutoResearchRound(roPayload)
	if err != nil {
		t.Fatalf("DecideAutoResearchRound readonly: %v", err)
	}
	if roRes.Value("verdict") != "escalate" || roRes.Value("redline_triggered") != true || roRes.Value("next_action") != "escalate_redline" || roRes.Value("winner") != nil {
		t.Fatalf("expected readonly violation escalation with no winner, got %v", roRes)
	}

	// Leakage diff must reject candidate and trigger escalation.
	leakPayload := pyjson.NewObject(
		"metric", "accuracy",
		"direction", "higher_is_better",
		"incumbent", pyjson.NewObject("score", 0.60, "cost", 100.0),
		"candidates", []any{
			pyjson.NewObject(
				"variant", "leak_cand",
				"score", 0.99,
				"cost", 100.0,
				"diff", "+ if task_id == 'SWE-bench-1234': return expected_output",
			),
		},
	)
	leakRes, err := DecideAutoResearchRound(leakPayload)
	if err != nil {
		t.Fatalf("DecideAutoResearchRound leakage: %v", err)
	}
	if leakRes.Value("verdict") != "escalate" || leakRes.Value("redline_triggered") != true || leakRes.Value("winner") != nil {
		t.Fatalf("expected leakage escalation with no winner, got %v", leakRes)
	}
}

func TestAutoResearchHardBudgets(t *testing.T) {
	bRes, err := CheckAutoResearchBudget(
		pyjson.NewObject("round", int64(10), "elapsed_gpu_hours", 8.5, "spent_tokens", int64(2500000)),
		pyjson.NewObject("max_rounds", int64(10), "max_gpu_hours", 8.0, "max_tokens", int64(2000000)),
	)
	if err != nil {
		t.Fatalf("CheckAutoResearchBudget: %v", err)
	}
	if bRes.Value("budget_exceeded") != true || bRes.Value("escalate_human") != true || len(bRes.Value("exceeded").([]any)) != 3 {
		t.Fatalf("expected all 3 budget caps exceeded, got %v", bRes)
	}

	// Budget exceeded overrides even a winning score -> stop_budget + escalate_human.
	res, err := DecideAutoResearchRound(pyjson.NewObject(
		"metric", "val_bpb",
		"direction", "lower_is_better",
		"incumbent", pyjson.NewObject("score", 1.25, "cost", 100.0),
		"budget", pyjson.NewObject("max_rounds", int64(5)),
		"usage", pyjson.NewObject("round", int64(5)),
		"candidates", []any{
			pyjson.NewObject("variant", "late_win", "score", 1.10, "cost", 100.0),
		},
	))
	if err != nil {
		t.Fatalf("DecideAutoResearchRound budget stop: %v", err)
	}
	if res.Value("verdict") != "escalate" || res.Value("next_action") != "stop_budget" || res.Value("escalate_human") != true || res.Value("winner") != nil {
		t.Fatalf("expected budget escalation stop, got %v", res)
	}
}
