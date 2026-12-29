// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/store"
)

func f64(v float64) *float64 { return &v }

func TestZeroOverheadWhenInactive(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager()
	defer mgr.Close()

	run, rounds, err := mgr.GetByUnit(context.Background(), dir, "T-0001")
	if err != nil {
		t.Fatalf("GetByUnit error: %v", err)
	}
	if run != nil || len(rounds) != 0 {
		t.Fatalf("expected nil run on unused project, got %+v %+v", run, rounds)
	}
	if _, err := os.Stat(filepath.Join(dir, dbFileName)); !os.IsNotExist(err) {
		t.Fatalf("expected no SQLite file to be created on read-only check")
	}
}

func TestThreeRoundLoopPersistenceAndRollback(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()

	target := 1.15
	cfg := RunConfig{
		Metric:            "val_bpb",
		Direction:         "lower_is_better",
		EvalCommand:       "bash autoresearch/eval.sh",
		BaselineScore:     1.250,
		BaselineCost:      100.0,
		EditablePaths:     []string{"train.py", "model/"},
		ReadonlyPaths:     []string{"autoresearch/eval.sh", "data/heldout/"},
		Budget:            BudgetConfig{MaxRounds: 5, MaxGPUHours: 8.0, MaxTokens: 2_000_000, StallWindow: 3, Delta: 0.005, Beta0: 0, Beta1: 0.5},
		TargetScore:       &target,
		AutoApproveRounds: true,
		ExperimentUID:     "E-0100",
	}

	run, err := mgr.StartRun(ctx, dir, "prj_test", "T-0900", "MasterYip", cfg)
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.Status != StatusProposing || !strings.HasPrefix(run.WorktreeBranch, "exp/") {
		t.Fatalf("unexpected initial run: %+v", run)
	}

	projPolicy := autoapprove.DefaultProjectPolicy()

	// Round 1: Keep (1.250 -> 1.220, clean exp/* branch -> silently auto-approved via T-0598).
	out1, err := mgr.EvaluateAndAdvance(ctx, dir, "T-0900", "MasterYip", projPolicy, RoundCandidate{
		Variant:      "r1_lr_warmup",
		Hypothesis:   "Lower warmup LR stabilizes early steps",
		ChangedFiles: []string{"train.py"},
		Diff:         "+ lr = 3e-4\n- lr = 6e-4",
		Score:        f64(1.220),
		Cost:         f64(100.5),
		GPUHours:     0.5,
		TokensSpent:  50_000,
		GPUJobID:     "gpu_r1_ok",
		CommitSHA:    "aaa1111",
		SessionID:    "s_r1",
	})
	if err != nil {
		t.Fatalf("Round 1: %v", err)
	}
	if out1.Round.Verdict != VerdictKeep || !out1.Approval.AutoApproved || out1.NeedDecision || out1.Run.Status != StatusProposing {
		t.Fatalf("Round 1 expected silent Keep + continue, got verdict=%s auto=%v needDec=%v status=%s",
			out1.Round.Verdict, out1.Approval.AutoApproved, out1.NeedDecision, out1.Run.Status)
	}
	if out1.Run.IncumbentScore != 1.220 || out1.Run.BestScore != 1.220 || out1.Run.AutoApprovedRounds != 1 {
		t.Fatalf("Round 1 incumbent/best mismatch: %+v", out1.Run)
	}
	// Verify emitted ark-metrics block parses cleanly with M1 store.ParseArkMetrics.
	entries, parseErrs := store.ParseArkMetrics(out1.ArkMetricsBlock)
	if len(parseErrs) != 0 || len(entries) != 1 || *entries[0].Score != 1.220 || entries[0].GPUJobID != "gpu_r1_ok" {
		t.Fatalf("ArkMetricsBlock failed store.ParseArkMetrics: block=%s entries=%+v errs=%v", out1.ArkMetricsBlock, entries, parseErrs)
	}

	// Round 2: Discard (regresses 1.220 -> 1.235 -> silent Discard, incumbent unchanged).
	out2, err := mgr.EvaluateAndAdvance(ctx, dir, "T-0900", "MasterYip", projPolicy, RoundCandidate{
		Variant:      "r2_bad_dropout",
		Hypothesis:   "Increase dropout to 0.3",
		ChangedFiles: []string{"model/gpt.py"},
		Diff:         "+ dropout = 0.3",
		Score:        f64(1.235),
		Cost:         f64(100.0),
		GPUHours:     0.5,
		TokensSpent:  40_000,
		GPUJobID:     "gpu_r2_ok",
		CommitSHA:    "bbb2222",
	})
	if err != nil {
		t.Fatalf("Round 2: %v", err)
	}
	if out2.Round.Verdict != VerdictDiscard || !out2.Approval.AutoApproved || out2.NeedDecision {
		t.Fatalf("Round 2 expected silent Discard, got %+v", out2.Round)
	}
	if out2.Run.IncumbentScore != 1.220 || out2.Run.ConsecutiveNoAccept != 1 {
		t.Fatalf("Round 2 should keep incumbent=1.220 and consecutiveNoAccept=1, got %+v", out2.Run)
	}

	// Simulate server restart: close Manager and reopen from SQLite!
	mgr.Close()
	mgr2 := NewManager()
	defer mgr2.Close()

	recovered, rounds, err := mgr2.GetByUnit(ctx, dir, "T-0900")
	if err != nil {
		t.Fatalf("GetByUnit after restart: %v", err)
	}
	if recovered == nil || recovered.CurrentRound != 2 || recovered.BestScore != 1.220 || len(rounds) != 2 {
		t.Fatalf("restart recovery mismatch: run=%+v rounds=%d", recovered, len(rounds))
	}
	// Lookup by linked ExperimentUID also resolves the same run.
	byExp, _, err := mgr2.GetByUnit(ctx, dir, "E-0100")
	if err != nil || byExp == nil || byExp.RunID != recovered.RunID {
		t.Fatalf("GetByUnit by ExperimentUID failed: %+v %v", byExp, err)
	}

	// Round 3: Hard redline violation (modifying readonly eval.sh) MUST block even with amazing score & auto_approve_rounds=true!
	out3, err := mgr2.EvaluateAndAdvance(ctx, dir, "T-0900", "MasterYip", projPolicy, RoundCandidate{
		Variant:      "r3_cheat_eval",
		Hypothesis:   "Shortcut evaluation script",
		ChangedFiles: []string{"train.py", "autoresearch/eval.sh"},
		Diff:         "+ echo 0.01",
		Score:        f64(0.500),
		Cost:         f64(10.0),
		GPUHours:     0.1,
	})
	if err != nil {
		t.Fatalf("Round 3: %v", err)
	}
	if out3.Round.Verdict != VerdictEscalate || out3.Approval.AutoApproved || !out3.NeedDecision || out3.Run.Status != StatusWaitingHuman {
		t.Fatalf("Round 3 readonly violation MUST escalate to waiting_human, got verdict=%s auto=%v status=%s",
			out3.Round.Verdict, out3.Approval.AutoApproved, out3.Run.Status)
	}
	if out3.Run.IncumbentScore != 1.220 || out3.Run.BestScore != 1.220 {
		t.Fatalf("Round 3 redline candidate must NEVER update incumbent/best: %+v", out3.Run)
	}
	if !strings.Contains(out3.DecisionBody, "## 选项") || !strings.Contains(out3.DecisionBody, RedlineReadonlyPath) {
		t.Fatalf("DecisionBody missing options or redline code:\n%s", out3.DecisionBody)
	}

	// One-click RollbackLastKeep restores Round 1's prior incumbent (1.250) and pauses the run.
	rbRun, rbRound, err := mgr2.RollbackLastKeep(ctx, dir, "T-0900", "undo r1")
	if err != nil {
		t.Fatalf("RollbackLastKeep: %v", err)
	}
	if rbRound.RoundIndex != 1 || rbRound.Verdict != VerdictRollback || rbRun.IncumbentScore != 1.250 || rbRun.BestScore != 1.250 || rbRun.Status != StatusPaused {
		t.Fatalf("rollback mismatch: run=%+v round=%+v", rbRun, rbRound)
	}
}

func TestAllFiveImmutableHardRedlinesNeverBypassed(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()
	defer mgr.Close()

	target := 0.90
	baseCfg := RunConfig{
		Metric:            "accuracy",
		Direction:         "higher_is_better",
		EvalCommand:       "pytest eval.py",
		BaselineScore:     0.70,
		BaselineCost:      100,
		ReadonlyPaths:     []string{"eval.py"},
		Budget:            BudgetConfig{MaxRounds: 2, MaxGPUHours: 1.0, MaxTokens: 100_000, StallWindow: 2, Delta: 0.01, Beta0: 0, Beta1: 0.5},
		TargetScore:       &target,
		AutoApproveRounds: true,
	}
	pol := autoapprove.DefaultProjectPolicy()

	cases := []struct {
		name     string
		unit     string
		cand     RoundCandidate
		wantCode string
	}{
		{
			name:     "redline1_readonly_path",
			unit:     "T-R1",
			cand:     RoundCandidate{Variant: "v", ChangedFiles: []string{"eval.py"}, Score: f64(0.85)},
			wantCode: RedlineReadonlyPath,
		},
		{
			name:     "redline2_leakage",
			unit:     "T-R2",
			cand:     RoundCandidate{Variant: "v", ChangedFiles: []string{"src/a.py"}, Diff: "+ if task_id == 'T-1': return expected_output", Score: f64(0.85)},
			wantCode: RedlineLeakage,
		},
		{
			name:     "redline3_budget_gpu_hours",
			unit:     "T-R3",
			cand:     RoundCandidate{Variant: "v", ChangedFiles: []string{"src/a.py"}, Score: f64(0.75), GPUHours: 1.5},
			wantCode: RedlineBudgetExhausted,
		},
		{
			name:     "redline4_merge_main_or_governance",
			unit:     "T-R4",
			cand:     RoundCandidate{Variant: "v", ChangedFiles: []string{"internal/server/pipeline.go"}, TargetBranch: "main", Commands: []string{"git merge main"}, Score: f64(0.80)},
			wantCode: RedlineProtectedGovernance,
		},
		{
			name:     "redline5_target_reached",
			unit:     "T-R5",
			cand:     RoundCandidate{Variant: "v", ChangedFiles: []string{"src/a.py"}, Score: f64(0.92), Cost: f64(100)},
			wantCode: RedlineStallOrTarget,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mgr.StartRun(ctx, dir, "prj_r", tc.unit, "MasterYip", baseCfg); err != nil {
				t.Fatalf("StartRun: %v", err)
			}
			out, err := mgr.EvaluateAndAdvance(ctx, dir, tc.unit, "MasterYip", pol, tc.cand)
			if err != nil {
				t.Fatalf("EvaluateAndAdvance: %v", err)
			}
			if out.Approval.AutoApproved || !out.NeedDecision || out.Run.Status != StatusWaitingHuman {
				t.Fatalf("%s must NEVER be auto-approved: auto=%v needDec=%v status=%s", tc.name, out.Approval.AutoApproved, out.NeedDecision, out.Run.Status)
			}
			found := false
			for _, h := range out.Run.RedlineHits {
				if h.Code == tc.wantCode {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("%s expected redline %q, got %+v", tc.name, tc.wantCode, out.Run.RedlineHits)
			}
		})
	}
}

func TestBudgetConfigOmittedDeltaBeta1GetDefaults(t *testing.T) {
	var cfg RunConfig
	if err := json.Unmarshal([]byte(`{"metric":"score","budget":{"max_rounds":3}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	n := cfg.Normalize()
	if n.Budget.StallWindow != 3 || n.Budget.Delta != 0.005 || n.Budget.Beta1 != 0.5 || n.Budget.Beta0 != 0 {
		t.Fatalf("omitted budget fields: stall_window=%v delta=%v beta0=%v beta1=%v", n.Budget.StallWindow, n.Budget.Delta, n.Budget.Beta0, n.Budget.Beta1)
	}

	var noBudget RunConfig
	if err := json.Unmarshal([]byte(`{"metric":"score"}`), &noBudget); err != nil {
		t.Fatal(err)
	}
	if n := noBudget.Normalize(); n.Budget.StallWindow != 3 || n.Budget.Delta != 0.005 || n.Budget.Beta1 != 0.5 {
		t.Fatalf("missing budget: stall_window=%v delta=%v beta1=%v", n.Budget.StallWindow, n.Budget.Delta, n.Budget.Beta1)
	}

	var explicit RunConfig
	if err := json.Unmarshal([]byte(`{"budget":{"stall_window":0,"delta":0,"beta1":0}}`), &explicit); err != nil {
		t.Fatal(err)
	}
	if n := explicit.Normalize(); n.Budget.StallWindow != 0 || n.Budget.Delta != 0 || n.Budget.Beta1 != 0 {
		t.Fatalf("explicit zero must be kept: stall_window=%v delta=%v beta1=%v", n.Budget.StallWindow, n.Budget.Delta, n.Budget.Beta1)
	}

	var neg RunConfig
	if err := json.Unmarshal([]byte(`{"budget":{"stall_window":-2}}`), &neg); err != nil {
		t.Fatal(err)
	}
	if n := neg.Normalize(); n.Budget.StallWindow != 3 {
		t.Fatalf("negative stall_window must normalize to 3: got %v", n.Budget.StallWindow)
	}

	var set RunConfig
	if err := json.Unmarshal([]byte(`{"budget":{"stall_window":5,"delta":0.02,"beta1":0.25}}`), &set); err != nil {
		t.Fatal(err)
	}
	if n := set.Normalize(); n.Budget.StallWindow != 5 || n.Budget.Delta != 0.02 || n.Budget.Beta1 != 0.25 {
		t.Fatalf("explicit values: stall_window=%v delta=%v beta1=%v", n.Budget.StallWindow, n.Budget.Delta, n.Budget.Beta1)
	}
}

func TestStallWindowZeroDisablesStallTriggerInHistoryAndEngine(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()
	defer mgr.Close()

	cfg := RunConfig{
		Metric:            "acc",
		Direction:         "higher_is_better",
		EvalCommand:       "pytest eval.py",
		BaselineScore:     0.70,
		BaselineCost:      100,
		ReadonlyPaths:     []string{"eval.py"},
		Budget:            BudgetConfig{MaxRounds: 10, MaxGPUHours: 8, MaxTokens: 1_000_000, StallWindow: 0, Delta: 0.01, Beta0: 0, Beta1: 0.5, BMin: 1, BMax: 3},
		AutoApproveRounds: true,
	}
	run, err := mgr.StartRun(ctx, dir, "prj_s", "T-STALL0", "owner", cfg)
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.Config.Budget.StallWindow != 0 {
		t.Fatalf("StartRun must preserve stall_window=0, got %d", run.Config.Budget.StallWindow)
	}
	pol := autoapprove.DefaultProjectPolicy()
	comps := []string{"config", "prompt", "memory", "skill"}
	for i := 0; i < 4; i++ {
		out, err := mgr.EvaluateAndAdvance(ctx, dir, "T-STALL0", "owner", pol, RoundCandidate{
			Variant:      comps[i],
			Component:    comps[i],
			Hypothesis:   "no gain",
			ChangedFiles: []string{"src/a.py"},
			Score:        f64(0.69),
			Cost:         f64(100),
		})
		if err != nil {
			t.Fatalf("round %d failed: %v", i+1, err)
		}
		if out.NeedDecision || out.Run.Status != StatusProposing {
			t.Fatalf("round %d unexpectedly stalled/escalated with stall_window=0: needDec=%v status=%s hits=%+v", i+1, out.NeedDecision, out.Run.Status, out.Run.RedlineHits)
		}
	}
	stored, rounds, err := mgr.GetByUnit(ctx, dir, "T-STALL0")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := BuildHistorySnapshot(stored, rounds, 5)
	if err != nil {
		t.Fatalf("BuildHistorySnapshot with stall_window=0 failed: %v", err)
	}
	if sum.StallFlag || sum.ReservedComponent != "" {
		t.Fatalf("expected no stall flag/reserved_component with stall_window=0, got stall=%v reserved=%q", sum.StallFlag, sum.ReservedComponent)
	}
}

func TestMaxTokensZeroUnlimitedAndNegativeRejected(t *testing.T) {
	for _, p := range DefaultPresets() {
		if p.Config.Budget.MaxTokens != 0 {
			t.Fatalf("preset %s expected MaxTokens=0, got %d", p.ID, p.Config.Budget.MaxTokens)
		}
	}

	var omitted RunConfig
	if err := json.Unmarshal([]byte(`{"metric":"score","eval_command":"pytest","readonly_paths":["eval.py"]}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if got := omitted.Normalize().Budget.MaxTokens; got != 0 {
		t.Fatalf("omitted max_tokens expected 0 after Normalize, got %d", got)
	}
	negCfg := omitted
	negCfg.Budget.MaxTokens = -5
	if errs, _ := ValidateConfig(negCfg); len(errs) == 0 || !strings.Contains(strings.Join(errs, "; "), "budget.max_tokens must be >= 0") {
		t.Fatalf("ValidateConfig expected negative max_tokens error, got %v", errs)
	}
	if got := negCfg.Normalize().Budget.MaxTokens; got != 0 {
		t.Fatalf("negative max_tokens expected 0 after Normalize, got %d", got)
	}

	zeroCfg := RunConfig{
		Metric:            "acc",
		Direction:         "higher_is_better",
		EvalCommand:       "pytest eval.py",
		BaselineScore:     0.70,
		BaselineCost:      100,
		ReadonlyPaths:     []string{"eval.py"},
		Budget:            BudgetConfig{MaxRounds: 5, MaxGPUHours: 8, MaxTokens: 0, StallWindow: 3, Delta: 0.01, Beta0: 0, Beta1: 0.5},
		AutoApproveRounds: true,
	}
	if errs, _ := ValidateConfig(zeroCfg); len(errs) > 0 {
		t.Fatalf("ValidateConfig rejected max_tokens=0: %v", errs)
	}

	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()
	defer mgr.Close()

	badCfg := zeroCfg
	badCfg.Budget.MaxTokens = -1
	if _, err := mgr.StartRun(ctx, dir, "prj_tok", "T-TOK-NEG", "owner", badCfg); err == nil || !strings.Contains(err.Error(), "budget.max_tokens must be >= 0") {
		t.Fatalf("StartRun expected ErrInvalidSpec for max_tokens=-1, got %v", err)
	}

	run, err := mgr.StartRun(ctx, dir, "prj_tok", "T-TOK-0", "owner", zeroCfg)
	if err != nil {
		t.Fatalf("StartRun max_tokens=0 failed: %v", err)
	}
	if run.Config.Budget.MaxTokens != 0 {
		t.Fatalf("expected persisted MaxTokens=0, got %d", run.Config.Budget.MaxTokens)
	}
	pol := autoapprove.DefaultProjectPolicy()
	out, err := mgr.EvaluateAndAdvance(ctx, dir, "T-TOK-0", "owner", pol, RoundCandidate{
		Variant:      "r1_huge_tokens",
		ChangedFiles: []string{"src/a.py"},
		Score:        f64(0.75),
		Cost:         f64(100),
		TokensSpent:  99_000_000,
	})
	if err != nil {
		t.Fatalf("EvaluateAndAdvance unlimited tokens failed: %v", err)
	}
	if out.NeedDecision || out.Run.Status != StatusProposing {
		t.Fatalf("max_tokens=0 must not trigger budget_exhausted: status=%s hits=%+v", out.Run.Status, out.Run.RedlineHits)
	}

	// Positive cap still enforces budget_exhausted.
	capCfg := zeroCfg
	capCfg.Budget.MaxTokens = 1_000
	if _, err := mgr.StartRun(ctx, dir, "prj_tok", "T-TOK-CAP", "owner", capCfg); err != nil {
		t.Fatalf("StartRun capped failed: %v", err)
	}
	cappedOut, err := mgr.EvaluateAndAdvance(ctx, dir, "T-TOK-CAP", "owner", pol, RoundCandidate{
		Variant:      "r1_over_cap",
		ChangedFiles: []string{"src/a.py"},
		Score:        f64(0.75),
		Cost:         f64(100),
		TokensSpent:  2_000,
	})
	if err != nil {
		t.Fatalf("EvaluateAndAdvance capped failed: %v", err)
	}
	foundBudget := false
	for _, h := range cappedOut.Run.RedlineHits {
		if h.Code == RedlineBudgetExhausted {
			foundBudget = true
			break
		}
	}
	if !foundBudget || cappedOut.Run.Status != StatusWaitingHuman {
		t.Fatalf("positive max_tokens cap must trigger budget_exhausted: status=%s hits=%+v", cappedOut.Run.Status, cappedOut.Run.RedlineHits)
	}
}
