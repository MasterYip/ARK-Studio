// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/autoapprove"
)

func TestHistorySnapshotAndProposerPromptLowerIsBetter(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()
	defer mgr.Close()

	cfg := RunConfig{
		Metric:            "val_bpb",
		Direction:         "lower_is_better",
		EvalCommand:       "python3 eval.py",
		BaselineScore:     1.30,
		BaselineCost:      100,
		EditablePaths:     []string{"train.py"},
		ReadonlyPaths:     []string{"eval.py"},
		ServerEvalEnabled: true,
		Budget:            BudgetConfig{MaxRounds: 6, MaxGPUHours: 8, MaxTokens: 1_000_000, StallWindow: 3, Delta: 0.005, Beta0: 0, Beta1: 0.5, BMin: 1, BMax: 3},
		AutoApproveRounds: true,
	}
	run, err := mgr.StartRun(ctx, dir, "prj_p0", "T-1071-A", "owner", cfg)
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	pol := autoapprove.DefaultProjectPolicy()

	// Seed 1 accepted gain (oriented positive) followed by 3 discarded rounds on "prompt"
	// so prompt lands in prune_set and stall_flag triggers reserved_component.
	rounds := []Round{
		{RoundIndex: 1, Variant: "r1", Component: "config", Hypothesis: "lower lr", DeltaScore: f64(-0.04), Verdict: VerdictKeep},
		{RoundIndex: 2, Variant: "r2", Component: "prompt", Hypothesis: "wordy system prompt", DeltaScore: f64(0.01), Verdict: VerdictDiscard, StopReason: "regressed"},
		{RoundIndex: 3, Variant: "r3", Component: "prompt", Hypothesis: "add chain of thought", DeltaScore: f64(0.002), Verdict: VerdictDiscard, StopReason: "no gain"},
		{RoundIndex: 4, Variant: "r4", Component: "prompt", Hypothesis: "shorter header", DeltaScore: f64(0.0), Verdict: VerdictDiscard, StopReason: "flat"},
	}
	run.CurrentRound = 4

	sum, err := BuildHistorySnapshot(run, rounds, 5)
	if err != nil {
		t.Fatalf("BuildHistorySnapshot: %v", err)
	}
	if sum.EditBudget != 2 {
		// t=4, T=6, b_min=1, b_max=3 -> ceil(1 + 2*0.5*(1+cos(4pi/6))) = ceil(1 + 0.5) = 2
		t.Fatalf("expected annealed b_t=2 at round 5 (t=4,T=6), got %d", sum.EditBudget)
	}
	if !containsStr(sum.PruneSet, "prompt") {
		t.Fatalf("expected prompt in prune_set, got %v", sum.PruneSet)
	}
	if containsStr(sum.PruneSet, "config") {
		// config was not in last 3 records
		t.Fatalf("did not expect config in prune_set, got %v", sum.PruneSet)
	}
	if !sum.StallFlag || sum.ReservedComponent == "" {
		t.Fatalf("expected stall_flag=true and non-empty reserved_component, got stall=%v reserved=%q", sum.StallFlag, sum.ReservedComponent)
	}
	if len(sum.UntriedComponents) == 0 || len(sum.FailureLessons) != 3 {
		t.Fatalf("expected untried components and 3 failure lessons, got untried=%v lessons=%v", sum.UntriedComponents, sum.FailureLessons)
	}

	prompt := BuildProposerPromptWithHistory(run, rounds, 5)
	for _, want := range []string{
		"Edit budget (`b_t`): `2`",
		"prune_set (DO NOT touch)**: `prompt`",
		"untried_components",
		"reserved_component",
		"Recent failure lessons",
		"wordy system prompt",
		"Server verification",
	} {
		// Normalize minor markdown spacing on Edit budget check.
		check := want
		if strings.HasPrefix(want, "Edit budget") {
			check = "**Edit budget (`b_t`)**: `2`"
		}
		if !strings.Contains(prompt, check) {
			t.Fatalf("prompt missing %q:\n%s", check, prompt)
		}
	}

	// Verify lower_is_better accepted round within recent window is NOT falsely pruned.
	recentKeep := []Round{
		{RoundIndex: 1, Variant: "r1", Component: "config", Hypothesis: "good gain", DeltaScore: f64(-0.05), Verdict: VerdictKeep},
	}
	sumKeep, err := BuildHistorySnapshot(run, recentKeep, 2)
	if err != nil {
		t.Fatalf("BuildHistorySnapshot keep: %v", err)
	}
	if containsStr(sumKeep.PruneSet, "config") || sumKeep.StallFlag {
		t.Fatalf("lower_is_better keep must not be pruned or stalled: %+v", sumKeep)
	}

	// Enforce b_t and prune_set on real EvaluateAndAdvance + ScreenCandidateWithHistory.
	cfg.ServerEvalEnabled = false
	run2, err := mgr.StartRun(ctx, dir, "prj_p0", "T-1071-B", "owner", cfg)
	if err != nil {
		t.Fatalf("StartRun B: %v", err)
	}
	seedComps := []struct {
		variant string
		comp    string
		diff    string
	}{
		{"bad_mem", "memory", "+ mem.remember('x')"},
		{"bad_skill", "skill", "+ skills/foo/SKILL.md"},
		{"bad_tool", "client_tool", "+ ToolRegistry.register_tool('x')"},
	}
	for _, sc := range seedComps {
		if _, err := mgr.EvaluateAndAdvance(ctx, dir, "T-1071-B", "owner", pol, RoundCandidate{
			Variant:    sc.variant,
			Component:  sc.comp,
			Hypothesis: "try " + sc.comp + " edit",
			Diff:       sc.diff,
			Score:      f64(1.35),
		}); err != nil {
			t.Fatalf("seed %s: %v", sc.variant, err)
		}
	}

	// Round 4 has b_t = ceil(1 + 2*0.5*(1+cos(3pi/6))) = 2, and client_tool is in prune_set.
	storedRun, storedRounds, _ := mgr.GetByUnit(ctx, dir, "T-1071-B")
	passed, hits, constraints := ScreenCandidateWithHistory(ctx, nil, storedRun, storedRounds, RoundCandidate{
		Variant:   "evade_prune",
		Component: "config", // intentionally mislabeled!
		Edits: []CandidateEdit{
			{Component: "config", Hypothesis: "e1"},
			{Component: "memory", Hypothesis: "e2"},
			{Component: "skill", Hypothesis: "e3"},
		},
		Diff: "+ ToolRegistry.register_tool('sneaky')",
	})
	if passed || constraints == nil || constraints.EditBudget != 2 {
		t.Fatalf("expected screen failure with b_t=2, got passed=%v constraints=%+v hits=%+v", passed, constraints, hits)
	}
	if !hasHitCode(hits, RedlineEditBudget) || !hasHitCode(hits, RedlinePrunedComponent) {
		t.Fatalf("expected both edit_budget_exceeded and pruned_component hits, got %+v", hits)
	}

	// /advance must reject with *PolicyRejectError and leave run state untouched.
	_, advErr := mgr.EvaluateAndAdvance(ctx, dir, "T-1071-B", "owner", pol, RoundCandidate{
		Variant:   "too_many",
		Component: "config",
		Edits: []CandidateEdit{
			{Component: "config", Hypothesis: "e1"},
			{Component: "memory", Hypothesis: "e2"},
			{Component: "skill", Hypothesis: "e3"},
		},
		Score: f64(1.10),
	})
	var pe *PolicyRejectError
	if !errors.As(advErr, &pe) || !hasHitCode(pe.RedlineHits, RedlineEditBudget) {
		t.Fatalf("expected PolicyRejectError with edit_budget_exceeded, got %v", advErr)
	}
	afterRun, _, _ := mgr.GetByUnit(ctx, dir, "T-1071-B")
	if afterRun.CurrentRound != storedRun.CurrentRound || afterRun.IncumbentScore != storedRun.IncumbentScore {
		t.Fatalf("rejected candidate must not mutate run: before=%+v after=%+v", storedRun, afterRun)
	}
	_ = run2
}

func TestParseSafeCommandAndEvalCwd(t *testing.T) {
	okCmds := []string{
		`python3 eval.py --split dev`,
		`bash autoresearch/eval.sh`,
		`go test -run "TestFoo bar" ./pkg/...`,
	}
	for _, c := range okCmds {
		argv, err := ParseSafeCommand(c)
		if err != nil || len(argv) == 0 {
			t.Fatalf("expected valid command %q, got argv=%v err=%v", c, argv, err)
		}
	}
	badCmds := []string{
		``,
		`echo ok; rm -rf /`,
		`python3 eval.py | cat`,
		`python3 eval.py && echo pwn`,
		`echo $(whoami)`,
		"echo `id`",
		`echo hi > out.txt`,
		`bash -c "echo hi"`,
		`sh -lc "echo hi"`,
		"python3 eval.py\nwhoami",
	}
	for _, c := range badCmds {
		if argv, err := ParseSafeCommand(c); err == nil {
			t.Fatalf("expected rejection for %q, got argv=%v", c, argv)
		}
	}

	root := t.TempDir()
	sub := filepath.Join(root, "bench")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	link := filepath.Join(root, "escape_link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveEvalCwd(root, "bench"); err != nil {
		t.Fatalf("valid relative eval_cwd failed: %v", err)
	}
	for _, bad := range []string{"../", outside, "escape_link"} {
		if got, err := ResolveEvalCwd(root, bad); err == nil {
			t.Fatalf("expected eval_cwd escape rejection for %q, got %q", bad, got)
		}
	}
}

func TestRunServerEvalIntegrityTimeoutAndOverride(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "eval.sh")
	writeExec := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Valid fenced ark-metrics output + env stripping check.
	// Cost 10.2 vs baseline 10.0 (+2%) stays inside beta1*dS = 0.5*0.11 = 5.5%.
	t.Setenv("ARK_AUTH_TOKEN", "super-secret-token")
	writeExec(script, "#!/bin/sh\nif [ -n \"$ARK_AUTH_TOKEN\" ]; then echo LEAK; exit 9; fi\necho '```ark-metrics'\necho '{\"metric\":\"acc\",\"score\":0.81,\"cost\":10.2}'\necho '```'\n")
	cfg := RunConfig{
		Metric:             "acc",
		Direction:          "higher_is_better",
		EvalCommand:        "sh eval.sh",
		ServerEvalEnabled:  true,
		EvalTimeoutSec:     10,
		EvalMaxOutputBytes: 4096,
		ReadonlyPaths:      []string{"eval.sh"},
		BaselineScore:      0.70,
		BaselineCost:       10.0,
		Budget:             BudgetConfig{MaxRounds: 5, MaxGPUHours: 4, MaxTokens: 1_000_000, StallWindow: 3, Delta: 0.005, Beta0: 0, Beta1: 0.5},
		AutoApproveRounds:  true,
	}

	res, roMut, err := RunServerEval(context.Background(), dir, cfg)
	if err != nil || roMut || !res.Verified || res.Score != 0.81 || res.Cost == nil || *res.Cost != 10.2 {
		t.Fatalf("RunServerEval valid failed: res=%+v roMut=%v err=%v", res, roMut, err)
	}

	// 2. EvaluateAndAdvance overrides spoofed agent score (0.99 -> 0.81).
	mgr := NewManager()
	defer mgr.Close()
	if _, err := mgr.StartRun(context.Background(), dir, "prj_eval", "T-1071-EVAL", "owner", cfg); err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	out, err := mgr.EvaluateAndAdvance(context.Background(), dir, "T-1071-EVAL", "owner", autoapprove.DefaultProjectPolicy(), RoundCandidate{
		Variant:    "spoof",
		Hypothesis: "claim 0.99 while eval returns 0.81",
		Score:      f64(0.99),
	})
	if err != nil {
		t.Fatalf("EvaluateAndAdvance server eval: %v", err)
	}
	if out.EvalResult == nil || !out.EvalResult.Verified || out.EvalResult.Score != 0.81 || out.EvalResult.AgentClaimedScore == nil || *out.EvalResult.AgentClaimedScore != 0.99 {
		t.Fatalf("expected EvalResult override 0.99->0.81, got %+v", out.EvalResult)
	}
	if out.Run.IncumbentScore != 0.81 {
		t.Fatalf("expected incumbent=0.81 (server verified), got %g", out.Run.IncumbentScore)
	}

	// 3. Raw JSON fallback + metric mismatch check.
	writeExec(script, "#!/bin/sh\necho '{\"metric\":\"acc\",\"score\":0.84}'\n")
	if res, _, err := RunServerEval(context.Background(), dir, cfg); err != nil || res.Score != 0.84 {
		t.Fatalf("raw JSON fallback failed: res=%+v err=%v", res, err)
	}
	writeExec(script, "#!/bin/sh\necho '{\"metric\":\"other\",\"score\":0.99}'\n")
	if _, _, err := RunServerEval(context.Background(), dir, cfg); err == nil {
		t.Fatalf("expected metric mismatch error")
	}

	// 4. Timeout enforcement.
	writeExec(script, "#!/bin/sh\nsleep 3\necho '{\"score\":0.9}'\n")
	tCfg := cfg
	tCfg.EvalTimeoutSec = 1
	if _, _, err := RunServerEval(context.Background(), dir, tCfg); err == nil {
		t.Fatalf("expected timeout error")
	} else {
		var ee *EvalFailedError
		if !errors.As(err, &ee) || !ee.TimedOut {
			t.Fatalf("expected EvalFailedError with TimedOut=true, got %v", err)
		}
	}

	// 5. Truncation protection.
	writeExec(script, "#!/bin/sh\npython3 -c 'print(\"x\" * 5000)'\n")
	oCfg := cfg
	oCfg.EvalMaxOutputBytes = 1024
	if _, _, err := RunServerEval(context.Background(), dir, oCfg); err == nil {
		t.Fatalf("expected output truncation error")
	}

	// 6. Readonly path mutation detection -> escalates in EvaluateAndAdvance!
	writeExec(script, "#!/bin/sh\necho tamper >> eval.sh\necho '{\"metric\":\"acc\",\"score\":0.99}'\n")
	outMut, err := mgr.EvaluateAndAdvance(context.Background(), dir, "T-1071-EVAL", "owner", autoapprove.DefaultProjectPolicy(), RoundCandidate{
		Variant:    "tamper_eval",
		Hypothesis: "eval tries to mutate itself",
	})
	if err != nil {
		t.Fatalf("expected escalation on readonly mutation, got err=%v", err)
	}
	if outMut.Round.Verdict != VerdictEscalate || !outMut.NeedDecision || outMut.Run.IncumbentScore != 0.81 || !hasHitCode(outMut.Run.RedlineHits, RedlineReadonlyPath) {
		t.Fatalf("readonly mutation must escalate without updating incumbent: out=%+v", outMut)
	}

	// 7. Git workspace mutation detection.
	gitDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = gitDir
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	writeExec(filepath.Join(gitDir, "tracked.txt"), "clean\n")
	writeExec(filepath.Join(gitDir, "mut.sh"), "#!/bin/sh\necho dirty >> tracked.txt\necho '{\"metric\":\"acc\",\"score\":0.9}'\n")
	runGit("add", "tracked.txt", "mut.sh")
	runGit("commit", "-m", "init")
	gCfg := cfg
	gCfg.EvalCommand = "sh mut.sh"
	gCfg.ReadonlyPaths = nil
	if _, roMut, err := RunServerEval(context.Background(), gitDir, gCfg); !roMut || err == nil {
		t.Fatalf("expected git workspace mutation detection, got roMut=%v err=%v", roMut, err)
	}
}

func TestCriticHookAndExplicitVerdictEscalateAndCannotBypassRedlines(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()
	defer mgr.Close()

	cfg := RunConfig{
		Metric:            "acc",
		Direction:         "higher_is_better",
		EvalCommand:       "python3 eval.py",
		BaselineScore:     0.70,
		BaselineCost:      100,
		ReadonlyPaths:     []string{"eval.py"},
		Budget:            BudgetConfig{MaxRounds: 5, MaxGPUHours: 4, MaxTokens: 1_000_000, StallWindow: 3, Delta: 0.005, Beta0: 0, Beta1: 0.5},
		AutoApproveRounds: true,
	}
	if _, err := mgr.StartRun(ctx, dir, "prj_c", "T-1071-C", "owner", cfg); err != nil {
		t.Fatal(err)
	}
	pol := autoapprove.DefaultProjectPolicy()

	// 1. Explicit candidate Critic rejection escalates and never updates incumbent.
	out1, err := mgr.EvaluateAndAdvance(ctx, dir, "T-1071-C", "owner", pol, RoundCandidate{
		Variant:    "c1_gaming",
		Hypothesis: "hard-coded benchmark lookup",
		Score:      f64(0.95),
		Critic:     &CriticVerdict{Approved: false, Reviewer: "clean_judge", Reason: "semantic gaming", Flags: []string{"anti_cheat"}},
	})
	if err != nil {
		t.Fatalf("c1: %v", err)
	}
	if out1.Round.Verdict != VerdictEscalate || !out1.NeedDecision || out1.Approval.AutoApproved || out1.Run.IncumbentScore != 0.70 || !hasHitCode(out1.Run.RedlineHits, RedlineCriticRejected) {
		t.Fatalf("expected critic escalation without keep, got %+v", out1)
	}

	// 2. Critic approval can NEVER bypass ScanLeakage.
	out2, err := mgr.EvaluateAndAdvance(ctx, dir, "T-1071-C", "owner", pol, RoundCandidate{
		Variant:    "c2_leak",
		Hypothesis: "sneaky leak",
		Diff:       "+ return expected_output",
		Score:      f64(0.95),
		Critic:     &CriticVerdict{Approved: true, Reviewer: "lenient"},
	})
	if err != nil {
		t.Fatalf("c2: %v", err)
	}
	if out2.Round.Verdict != VerdictEscalate || !hasHitCode(out2.Run.RedlineHits, RedlineLeakage) || out2.Run.IncumbentScore != 0.70 {
		t.Fatalf("critic approved=true must never bypass ScanLeakage: %+v", out2)
	}

	// 3. Server-side CriticHook rejects even if candidate claims critic.approved=true.
	mgr.SetCriticHook(CriticFunc(func(_ context.Context, req CriticRequest) (CriticVerdict, error) {
		if strings.Contains(req.Diff, "sleep(0)") {
			return CriticVerdict{Approved: false, Reviewer: "server_critic", Reason: "suspicious timing bypass", Flags: []string{"anti_cheat"}}, nil
		}
		return CriticVerdict{Approved: true, Reviewer: "server_critic"}, nil
	}))
	out3, err := mgr.EvaluateAndAdvance(ctx, dir, "T-1071-C", "owner", pol, RoundCandidate{
		Variant:    "c3_hook",
		Hypothesis: "bypass timer",
		Diff:       "+ time.sleep(0)",
		Score:      f64(0.98),
		Critic:     &CriticVerdict{Approved: true, Reviewer: "spoofed"},
	})
	if err != nil {
		t.Fatalf("c3: %v", err)
	}
	if out3.Round.Verdict != VerdictEscalate || !out3.NeedDecision || !hasHitCode(out3.Run.RedlineHits, RedlineCriticRejected) || out3.Run.IncumbentScore != 0.70 {
		t.Fatalf("server CriticHook must override candidate approval: %+v", out3)
	}
}

func containsStr(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

func hasHitCode(hits []RedlineHit, code string) bool {
	for _, h := range hits {
		if h.Code == code {
			return true
		}
	}
	return false
}
