// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/skillkit"
)

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

// ExpBranchName returns a safe isolated Git branch under exp/ for unitUID.
func ExpBranchName(unitUID string) string {
	slug := strings.Trim(nonSlugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(unitUID)), "-"), "-")
	if slug == "" {
		slug = "task"
	}
	return "exp/" + slug + "-ar"
}

// ValidateConfig checks a RunConfig using the M1 auto-research skillkit spec
// validator plus direction/budget invariants.
func ValidateConfig(cfg RunConfig) ([]string, []string) {
	norm := cfg.Normalize()
	budgetObj := pyjson.NewObject("max_rounds", int64(norm.Budget.MaxRounds), "max_gpu_hours", norm.Budget.MaxGPUHours)
	if norm.Budget.MaxTokens > 0 {
		budgetObj.Set("max_tokens", norm.Budget.MaxTokens)
	}
	payload := pyjson.NewObject(
		"metric", norm.Metric,
		"direction", norm.Direction,
		"eval_command", norm.EvalCommand,
		"readonly_paths", toAnySlice(norm.ReadonlyPaths),
		"editable_paths", toAnySlice(norm.EditablePaths),
		"budget", budgetObj,
	)
	if norm.TargetScore != nil {
		payload.Set("target_score", *norm.TargetScore)
	}
	res, err := skillkit.ValidateAutoResearchSpec(payload)
	if err != nil {
		return []string{err.Error()}, nil
	}
	var errs, warns []string
	if list, ok := res.Value("errors").([]any); ok {
		for _, e := range list {
			errs = append(errs, pyjson.Str(e))
		}
	}
	if list, ok := res.Value("warnings").([]any); ok {
		for _, w := range list {
			warns = append(warns, pyjson.Str(w))
		}
	}
	if cfg.Budget.MaxTokens < 0 {
		errs = append(errs, "budget.max_tokens must be >= 0")
	}
	if norm.Budget.StallWindow < 0 {
		errs = append(errs, "budget.stall_window must be >= 0")
	}
	if norm.Budget.MaxUSD < 0 {
		errs = append(errs, "budget.max_usd must be >= 0")
	}
	if cfg.Budget.BMin < 0 || cfg.Budget.BMax < 0 {
		errs = append(errs, "budget.b_min and budget.b_max must be >= 0")
	} else if cfg.Budget.BMin > 0 && cfg.Budget.BMax > 0 && cfg.Budget.BMax < cfg.Budget.BMin {
		errs = append(errs, "budget.b_max must be >= budget.b_min")
	}
	if norm.Budget.BMin < 1 {
		errs = append(errs, "budget.b_min must be >= 1")
	} else if norm.Budget.BMax < norm.Budget.BMin {
		errs = append(errs, "budget.b_max must be >= budget.b_min")
	}
	if norm.ServerEvalEnabled {
		if _, err := ParseSafeCommand(norm.EvalCommand); err != nil {
			errs = append(errs, err.Error())
		}
		if err := ValidateEvalCwdRel(norm.EvalCwd); err != nil {
			errs = append(errs, err.Error())
		}
	}
	return errs, warns
}

func toAnySlice(ss []string) []any {
	out := make([]any, 0, len(ss))
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

// StartRun creates (or restarts) a persisted Auto-Research run for unitUID.
func (m *Manager) StartRun(ctx context.Context, projectDir, projectID, unitUID, actor string, cfg RunConfig) (*Run, error) {
	if cfg.Budget.MaxTokens < 0 {
		return nil, fmt.Errorf("%w: budget.max_tokens must be >= 0", ErrInvalidSpec)
	}
	cfg = cfg.Normalize()
	if errs, _ := ValidateConfig(cfg); len(errs) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrInvalidSpec, strings.Join(errs, "; "))
	}
	r := &Run{
		RunID:          newID("ar"),
		ProjectID:      projectID,
		UnitUID:        strings.TrimSpace(unitUID),
		ExperimentUID:  cfg.ExperimentUID,
		Status:         StatusProposing,
		CurrentRound:   0,
		IncumbentScore: cfg.BaselineScore,
		IncumbentCost:  cfg.BaselineCost,
		BestScore:      cfg.BaselineScore,
		WorktreeBranch: ExpBranchName(unitUID),
		RedlineHits:    []RedlineHit{},
		Config:         cfg,
		CreatedBy:      strings.TrimSpace(actor),
	}
	if err := m.UpsertRun(ctx, projectDir, r); err != nil {
		return nil, err
	}
	return r, nil
}

// TransitionStatus updates run status cleanly (pause / resume / stop / phase updates).
func (m *Manager) TransitionStatus(ctx context.Context, projectDir, unitUID, nextStatus, reason string) (*Run, error) {
	run, _, err := m.GetByUnit(ctx, projectDir, unitUID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, ErrNotFound
	}
	if run.IsTerminal() && nextStatus != StatusProposing {
		return nil, fmt.Errorf("%w: run is already %s", ErrInvalidState, run.Status)
	}
	run.Status = nextStatus
	if reason != "" {
		run.StopReason = reason
	}
	if nextStatus == StatusProposing {
		// Resuming clears transient waiting_human redline state while keeping counters.
		run.StopReason = ""
		run.RedlineHits = []RedlineHit{}
	}
	if err := m.UpsertRun(ctx, projectDir, run); err != nil {
		return nil, err
	}
	return run, nil
}

// AdvanceOutput bundles the updated state plus structured artifacts emitted by
// one evaluated Auto-Research round.
type AdvanceOutput struct {
	Run              *Run                  `json:"run"`
	Round            *Round                `json:"round"`
	Approval         RoundApprovalDecision `json:"approval"`
	EvalResult       *EvalResult           `json:"eval_result,omitempty"`
	IdempotentReplay bool                  `json:"idempotent_replay,omitempty"`
	ArkMetricsBlock  string                `json:"ark_metrics_block"`
	EditHistoryLine  string                `json:"edit_history_line"`
	NeedDecision     bool                  `json:"need_decision"`
	DecisionTitle    string                `json:"decision_title,omitempty"`
	DecisionBody     string                `json:"decision_body,omitempty"`
}

// ScreenCandidate runs zero-compute pre-flight redline & leakage screening
// before submitting any GPU job.
func ScreenCandidate(run *Run, cand RoundCandidate) (bool, []RedlineHit) {
	if run == nil {
		return false, nil
	}
	hits := CheckHardRedlines(run, cand, run.CurrentRound, run.ElapsedGPUHours, run.SpentTokens, run.ConsecutiveNoAccept, false)
	if cHit := EvaluateCandidateCritic(cand); cHit != nil {
		hits = append(hits, *cHit)
	}
	return len(hits) == 0, hits
}

// ScreenCandidateWithHistory runs zero-compute screening combining the 5 hard
// redlines (including ScanLeakage), HistorySnapshot constraints (annealed b_t
// and prune_set), and optional clean-context Critic checks.
func ScreenCandidateWithHistory(ctx context.Context, hook CriticHook, run *Run, rounds []Round, cand RoundCandidate) (bool, []RedlineHit, *HistorySummary) {
	if run == nil {
		return false, nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	hits := CheckHardRedlines(run, cand, run.CurrentRound, run.ElapsedGPUHours, run.SpentTokens, run.ConsecutiveNoAccept, false)
	summary, histHits, err := CheckHistoryConstraints(run, rounds, cand)
	if err != nil {
		hits = append(hits, RedlineHit{
			Code:   RedlineEditBudget,
			Target: "history_snapshot",
			Hard:   true,
			Detail: "failed to evaluate RRSI history constraints: " + err.Error(),
		})
	} else {
		hits = append(hits, histHits...)
	}
	if cHit := EvaluateCandidateCritic(cand); cHit != nil {
		hits = append(hits, *cHit)
	}
	if hookHit := EvaluateCriticHook(ctx, hook, run, run.CurrentRound+1, cand); hookHit != nil {
		hits = append(hits, *hookHit)
	}
	return len(hits) == 0, hits, summary
}

func isSecurityRedlineCode(code string) bool {
	switch code {
	case RedlineReadonlyPath, RedlineLeakage, RedlineProtectedGovernance, RedlineCriticRejected:
		return true
	}
	return false
}

// EvaluateAndAdvance deterministically evaluates one candidate round through:
// 0. RRSI HistorySnapshot hard constraints (annealed edit budget b_t & prune_set)
// 1. Pre-judge hard redlines (readonly_paths, leakage, protected branch/governance) + candidate Critic
// 1b. Optional server-side read-only eval_command verifier (when server_eval_enabled=true)
// 1c. Optional clean-context CriticHook review (combined with ScanLeakage + hard redlines)
// 2. M1 RRSI/Auto-Research selection kernel (direction + noise floor + cost rule)
// 3. Post-judge hard redlines (budget cap, target_score reached, stall_window)
// 4. T-0598 auto-approval integration (low-risk exp/* Keep/Discard vs human Decision)
// 5. SQLite persistence of Run + Round and generation of ark-metrics & edit_history.jsonl
func (m *Manager) EvaluateAndAdvance(
	ctx context.Context,
	projectDir, unitUID, owner string,
	projPolicy autoapprove.ProjectPolicy,
	cand RoundCandidate,
) (*AdvanceOutput, error) {
	run, rounds, err := m.GetByUnit(ctx, projectDir, unitUID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(cand.RunID) != "" && strings.TrimSpace(cand.RunID) != run.RunID {
		return nil, ErrRunMismatch
	}
	if existing := findIdempotentRound(rounds, cand); existing != nil {
		return &AdvanceOutput{
			Run:              run,
			Round:            existing,
			Approval:         RoundApprovalDecision{AutoApproved: existing.AutoApproved, EscalateHuman: existing.EscalateHuman, Rationale: "idempotent replay", RedlineHits: existing.RedlineHits},
			IdempotentReplay: true,
			ArkMetricsBlock:  FormatArkMetricsBlock(run, existing),
			EditHistoryLine:  BuildEditHistoryLine(run, existing),
		}, nil
	}
	if run.Status == StatusStopped || run.Status == StatusCompleted {
		return nil, fmt.Errorf("%w: run is %s", ErrInvalidState, run.Status)
	}

	nextRound := run.CurrentRound + 1
	candGPUHours := maxFloat(0, cand.GPUHours)
	candTokens := maxInt64(0, cand.TokensSpent)
	gpuJobID := strings.TrimSpace(cand.GPUJobID)
	nextGPUHours := run.ElapsedGPUHours
	if gpuJobID == "" || !run.HasAccountedGPUJob(gpuJobID) {
		nextGPUHours += candGPUHours
	}
	nextTokens := run.SpentTokens + candTokens
	variant := strings.TrimSpace(cand.Variant)
	if variant == "" {
		variant = fmt.Sprintf("r%d", nextRound)
	}
	component := strings.TrimSpace(cand.Component)
	if component == "" {
		component = "config"
	}

	// Step 0: Enforce annealed edit budget b_t and prune_set from prior rounds.
	histSummary, histHits, err := CheckHistoryConstraints(run, rounds, cand)
	if err != nil {
		return nil, err
	}
	if len(histHits) > 0 {
		msgs := make([]string, 0, len(histHits))
		for _, h := range histHits {
			msgs = append(msgs, h.Code+": "+h.Detail)
		}
		return nil, &PolicyRejectError{
			Code:        "RRSI_CONSTRAINT_VIOLATED",
			Message:     strings.Join(msgs, "; "),
			RedlineHits: histHits,
			Constraints: histSummary,
		}
	}

	// Step 1: Pre-check non-score hard redlines (readonly_paths, leakage, governance) + explicit Critic field.
	var extraSecurityHits []RedlineHit
	preHits := CheckHardRedlines(run, cand, run.CurrentRound, nextGPUHours, nextTokens, run.ConsecutiveNoAccept, false)
	if cHit := EvaluateCandidateCritic(cand); cHit != nil {
		extraSecurityHits = append(extraSecurityHits, *cHit)
		preHits = append(preHits, *cHit)
	}
	hasSecurityRedline := false
	for _, h := range preHits {
		if isSecurityRedlineCode(h.Code) {
			hasSecurityRedline = true
			break
		}
	}

	// Step 1b: Optional server-side read-only eval_command verifier.
	var evalRes *EvalResult
	if !hasSecurityRedline && run.Config.ServerEvalEnabled {
		evalRoot := run.WorktreePath
		if strings.TrimSpace(evalRoot) == "" {
			evalRoot = projectDir
		}
		claimed := cand.Score
		res, roMutated, evalErr := RunServerEval(ctx, evalRoot, run.Config)
		if roMutated {
			roHit := RedlineHit{
				Code:    RedlineReadonlyPath,
				Target:  "eval_workspace",
				Hard:    true,
				LabelZH: "只读评测命令修改了受保护文件或工作区",
				Detail:  evalErr.Error(),
			}
			extraSecurityHits = append(extraSecurityHits, roHit)
			hasSecurityRedline = true
			cand.Score = nil
		} else if evalErr != nil {
			return nil, evalErr
		} else {
			res.AgentClaimedScore = claimed
			evalRes = res
			sc := res.Score
			cand.Score = &sc
			if res.Cost != nil {
				co := *res.Cost
				cand.Cost = &co
			}
		}
	}

	// Step 1c: Optional server-side clean-context CriticHook (sees diff & verified score).
	if !hasSecurityRedline {
		if hookHit := EvaluateCriticHook(ctx, m.CriticHook(), run, nextRound, cand); hookHit != nil {
			extraSecurityHits = append(extraSecurityHits, *hookHit)
			hasSecurityRedline = true
		}
	}

	// Step 2: Run M1 skillkit.DecideAutoResearchRound when candidate has a score and no security redline.
	verdict := VerdictDiscard
	var scoreVal, costVal, dScoreVal, dCostVal *float64
	if cand.Score != nil {
		v := *cand.Score
		scoreVal = &v
		ds := v - run.IncumbentScore
		dScoreVal = &ds
	}
	if cand.Cost != nil {
		v := *cand.Cost
		costVal = &v
		dc := v - run.IncumbentCost
		dCostVal = &dc
	}

	targetReached := false
	if !hasSecurityRedline && cand.Score != nil {
		cCost := run.IncumbentCost
		if cand.Cost != nil {
			cCost = *cand.Cost
		}
		candObj := pyjson.NewObject(
			"variant", variant,
			"score", *cand.Score,
			"cost", cCost,
			"component", component,
			"hypothesis", orStr(cand.Hypothesis, "Auto-Research round "+variant),
			"changed_files", toAnySlice(cand.ChangedFiles),
			"diff", cand.Diff,
			"commit", cand.CommitSHA,
		)
		if len(cand.Edits) > 0 {
			edits := make([]any, 0, len(cand.Edits))
			for _, e := range cand.Edits {
				edits = append(edits, pyjson.NewObject(
					"component", orStr(strings.ToLower(strings.TrimSpace(e.Component)), component),
					"hypothesis", orStr(e.Hypothesis, orStr(cand.Hypothesis, "Auto-Research round "+variant)),
				))
			}
			candObj.Set("edits", edits)
		}
		acceptedCounts := pyjson.NewObject()
		if histSummary != nil {
			for k, v := range histSummary.AcceptedCounts {
				acceptedCounts.Set(k, int64(v))
			}
		}
		decPayload := pyjson.NewObject(
			"metric", run.Config.Metric,
			"direction", run.Config.Direction,
			"round", int64(nextRound-1),
			"incumbent", pyjson.NewObject("score", run.IncumbentScore, "cost", run.IncumbentCost),
			"s_star", run.BestScore,
			"accepted_counts", acceptedCounts,
			"rrsi_config", rrsiConfigObj(run.Config),
			"readonly_paths", toAnySlice(run.Config.ReadonlyPaths),
			"candidates", []any{candObj},
		)
		if run.Config.TargetScore != nil {
			decPayload.Set("target_score", *run.Config.TargetScore)
		}
		if len(run.Config.LeakagePatterns) > 0 {
			decPayload.Set("leakage_patterns", toAnySlice(run.Config.LeakagePatterns))
		}
		decRes, err := skillkit.DecideAutoResearchRound(decPayload)
		if err != nil {
			return nil, err
		}
		switch pyjson.Str(decRes.Value("verdict")) {
		case "keep":
			verdict = VerdictKeep
		case "escalate":
			verdict = VerdictEscalate
		default:
			verdict = VerdictDiscard
		}
		targetReached = pyjson.Truthy(decRes.Value("target_reached"))
	} else if hasSecurityRedline {
		verdict = VerdictEscalate
	}

	// Step 3: Compute updated counters & check ALL 5 hard redlines (including post-round budget / stall / target).
	prevScore := run.IncumbentScore
	prevCost := run.IncumbentCost
	nextConsec := run.ConsecutiveNoAccept + 1
	if verdict == VerdictKeep {
		nextConsec = 0
	}
	allHits := CheckHardRedlines(run, cand, nextRound, nextGPUHours, nextTokens, nextConsec, targetReached)
	allHits = append(allHits, extraSecurityHits...)

	// Step 4: T-0598 auto-approval integration.
	approval := EvaluateRoundApproval(owner, projPolicy, run, allHits)

	// If a security redline triggered, NEVER keep the candidate.
	if hasSecurityRedline {
		verdict = VerdictEscalate
	}

	// Apply Keep to incumbent/best only when verdict == keep AND no security redline triggered.
	if verdict == VerdictKeep && cand.Score != nil {
		run.IncumbentScore = *cand.Score
		if cand.Cost != nil {
			run.IncumbentCost = *cand.Cost
		}
		if isBetter(run.Config.Direction, *cand.Score, run.BestScore) {
			run.BestScore = *cand.Score
		}
	}

	run.CurrentRound = nextRound
	run.ConsecutiveNoAccept = nextConsec
	run.ElapsedGPUHours = nextGPUHours
	if gpuJobID != "" && candGPUHours > 0 {
		run.RecordAccountedGPUJob(gpuJobID)
	}
	run.SpentTokens = nextTokens
	run.LastVerdict = verdict
	run.RedlineHits = allHits
	run.ActiveGPUJobID = ""
	if approval.AutoApproved {
		run.AutoApprovedRounds++
	}

	stopReason := ""
	needDecision := false
	if len(allHits) > 0 {
		reasons := make([]string, 0, len(allHits))
		for _, h := range allHits {
			reasons = append(reasons, h.Code+": "+h.Detail)
		}
		stopReason = strings.Join(reasons, "; ")
		run.StopReason = stopReason
		run.Status = StatusWaitingHuman
		needDecision = true
	} else if approval.EscalateHuman {
		stopReason = approval.Rationale
		run.StopReason = stopReason
		run.Status = StatusWaitingHuman
		needDecision = true
	} else {
		run.StopReason = ""
		run.Status = StatusProposing
	}

	rd := &Round{
		ID:             newID("arr"),
		RunID:          run.RunID,
		RoundIndex:     nextRound,
		Phase:          StatusJudging,
		Variant:        variant,
		Hypothesis:     cand.Hypothesis,
		Component:      component,
		SessionID:      orStr(cand.SessionID, run.ActiveSessionID),
		JudgeSessionID: cand.JudgeSession,
		GPUJobID:       gpuJobID,
		IdempotencyKey: strings.TrimSpace(cand.IdempotencyKey),
		WorktreeBranch: run.WorktreeBranch,
		CommitSHA:      cand.CommitSHA,
		PrevScore:      prevScore,
		PrevCost:       prevCost,
		Score:          scoreVal,
		Cost:           costVal,
		DeltaScore:     dScoreVal,
		DeltaCost:      dCostVal,
		GPUHours:       candGPUHours,
		TokensSpent:    candTokens,
		Verdict:        verdict,
		AutoApproved:   approval.AutoApproved,
		EscalateHuman:  needDecision,
		StopReason:     stopReason,
		RedlineHits:    allHits,
		ChangedFiles:   cloneTrimmed(cand.ChangedFiles),
		DiffSummary:    strings.TrimSpace(cand.DiffSummary),
		Summary:        SanitizeSummary(cand.Summary),
		StderrTail:     SanitizeStderrTail(cand.StderrTail),
		ArtifactPath:   strings.TrimSpace(cand.ArtifactPath),
		LogPath:        strings.TrimSpace(cand.LogPath),
	}

	if err := m.UpsertRun(ctx, projectDir, run); err != nil {
		return nil, err
	}
	if err := m.UpsertRound(ctx, projectDir, rd); err != nil {
		return nil, err
	}

	out := &AdvanceOutput{
		Run:             run,
		Round:           rd,
		Approval:        approval,
		EvalResult:      evalRes,
		ArkMetricsBlock: FormatArkMetricsBlock(run, rd),
		EditHistoryLine: BuildEditHistoryLine(run, rd),
		NeedDecision:    needDecision,
	}
	if needDecision {
		out.DecisionTitle, out.DecisionBody = BuildEscalationDecision(run, rd, allHits, approval.Rationale)
	}
	return out, nil
}

// RollbackLastKeep performs one-click undo/rollback of the most recent Keep round.
func (m *Manager) RollbackLastKeep(ctx context.Context, projectDir, unitUID, reason string) (*Run, *Round, error) {
	run, rounds, err := m.GetByUnit(ctx, projectDir, unitUID)
	if err != nil {
		return nil, nil, err
	}
	if run == nil {
		return nil, nil, ErrNotFound
	}
	var target *Round
	for i := len(rounds) - 1; i >= 0; i-- {
		if rounds[i].Verdict == VerdictKeep {
			r := rounds[i]
			target = &r
			break
		}
	}
	if target == nil {
		return nil, nil, fmt.Errorf("%w: no Keep round available to roll back", ErrInvalidState)
	}
	target.Verdict = VerdictRollback
	target.StopReason = orStr(reason, "rolled back by human")
	run.IncumbentScore = target.PrevScore
	run.IncumbentCost = target.PrevCost
	// Recompute BestScore from baseline + remaining kept rounds.
	best := run.Config.BaselineScore
	for _, rd := range rounds {
		if rd.ID == target.ID || rd.Verdict != VerdictKeep || rd.Score == nil {
			continue
		}
		if isBetter(run.Config.Direction, *rd.Score, best) {
			best = *rd.Score
		}
	}
	run.BestScore = best
	run.LastVerdict = VerdictRollback
	run.Status = StatusPaused
	run.StopReason = target.StopReason
	if err := m.UpsertRound(ctx, projectDir, target); err != nil {
		return nil, nil, err
	}
	if err := m.UpsertRun(ctx, projectDir, run); err != nil {
		return nil, nil, err
	}
	return run, target, nil
}

func isBetter(direction string, candidate, incumbent float64) bool {
	if direction == "lower_is_better" {
		return candidate < incumbent
	}
	return candidate > incumbent
}

// FormatArkMetricsBlock emits a fenced ```ark-metrics JSON block compatible
// with store.ParseArkMetrics and deterministic claimcheck verification.
func FormatArkMetricsBlock(run *Run, rd *Round) string {
	obj := map[string]any{
		"run_id":    run.RunID,
		"round":     rd.RoundIndex,
		"metric":    run.Config.Metric,
		"direction": run.Config.Direction,
		"verdict":   rd.Verdict,
	}
	if rd.Score != nil {
		obj["score"] = *rd.Score
	} else {
		obj["score"] = run.IncumbentScore
	}
	if rd.Cost != nil {
		obj["cost"] = *rd.Cost
	}
	if rd.GPUJobID != "" {
		obj["gpu_job_id"] = rd.GPUJobID
	}
	if rd.CommitSHA != "" {
		obj["commit"] = rd.CommitSHA
	}
	if rd.ArtifactPath != "" {
		obj["artifact_path"] = rd.ArtifactPath
	}
	if rd.LogPath != "" {
		obj["log_path"] = rd.LogPath
	}
	b, _ := json.Marshal(obj)
	return "```ark-metrics\n" + string(b) + "\n```"
}

// BuildEditHistoryLine emits one JSONL record compatible with RRSI edit_history.jsonl.
func BuildEditHistoryLine(run *Run, rd *Round) string {
	rec := map[string]any{
		"run_id":        run.RunID,
		"round":         rd.RoundIndex,
		"variant":       rd.Variant,
		"component":     rd.Component,
		"hypothesis":    rd.Hypothesis,
		"accepted":      rd.Verdict == VerdictKeep,
		"verdict":       rd.Verdict,
		"score":         rd.Score,
		"cost":          rd.Cost,
		"commit":        rd.CommitSHA,
		"gpu_job_id":    rd.GPUJobID,
		"session_id":    rd.SessionID,
		"auto_approved": rd.AutoApproved,
		"timestamp":     rd.UpdatedAt,
	}
	b, _ := json.Marshal(rec)
	return string(b)
}

// BuildEscalationDecision constructs a structured human Decision unit when a
// hard redline fires, target is reached, or approval is required.
func BuildEscalationDecision(run *Run, rd *Round, hits []RedlineHit, rationale string) (string, string) {
	title := fmt.Sprintf("[Auto-Research %s] 第 %d 轮需人工拍板（%s）", run.UnitUID, rd.RoundIndex, rd.Verdict)
	var sb strings.Builder
	sb.WriteString("## 触发上下文\n")
	sb.WriteString(fmt.Sprintf("- **关联任务**：[[%s]]（运行 `%s`，隔离分支 `%s`）\n", run.UnitUID, run.RunID, run.WorktreeBranch))
	sb.WriteString(fmt.Sprintf("- **当前轮次**：第 `%d/%d` 轮 · 指标 `%s`（`%s`）· 基准 `%g` → 最优 `%g`\n",
		rd.RoundIndex, run.Config.Budget.MaxRounds, run.Config.Metric, run.Config.Direction, run.IncumbentScore, run.BestScore))
	if rd.Score != nil {
		sb.WriteString(fmt.Sprintf("- **本轮候选** (`%s`)：得分 `%g`，判定 `%s`\n", rd.Variant, *rd.Score, rd.Verdict))
	}
	if rationale != "" {
		sb.WriteString(fmt.Sprintf("- **说明**：%s\n", rationale))
	}
	if len(hits) > 0 {
		sb.WriteString("\n## 命中的硬红线 / 唤醒条件\n")
		for _, h := range hits {
			sb.WriteString(fmt.Sprintf("- `%s`（%s）：%s\n", h.Code, orStr(h.LabelZH, h.Code), h.Detail))
		}
	}
	sb.WriteString("\n## 选项\n")
	sb.WriteString("- A（推荐）：确认本轮状态并在调整预算/红线后继续下一轮自动研究\n")
	sb.WriteString("- B：采纳当前最优成果并结束本次自动研究循环，转入人工代码审阅与合并\n")
	sb.WriteString("- C：回滚本轮变更并停止自动研究循环\n")
	return title, sb.String()
}

// BuildProposerPrompt builds the initial prompt for a standard ARK sub-session
// executing Round k inside the isolated exp/* worktree.
func BuildProposerPrompt(run *Run, nextRound int) string {
	return BuildProposerPromptWithHistory(run, nil, nextRound)
}

// BuildProposerPromptWithHistory builds the proposer prompt enriched with
// HistorySnapshot outputs (annealed edit budget b_t, prune_set,
// untried_components, reserved_component) and concise prior failure lessons.
func BuildProposerPromptWithHistory(run *Run, rounds []Round, nextRound int) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("You are running **Auto-Research Round %d/%d** for ARK task `%s` (run `%s`).\n\n",
		nextRound, run.Config.Budget.MaxRounds, run.UnitUID, run.RunID))
	sb.WriteString(fmt.Sprintf("- **Metric**: `%s` (`%s`), current incumbent = `%g`, best $S^*$ = `%g`\n",
		run.Config.Metric, run.Config.Direction, run.IncumbentScore, run.BestScore))
	if run.Config.TargetScore != nil {
		sb.WriteString(fmt.Sprintf("- **Target threshold**: `%g`\n", *run.Config.TargetScore))
	}
	sb.WriteString(fmt.Sprintf("- **Read-only eval command**: `%s`\n", run.Config.EvalCommand))
	if run.Config.ServerEvalEnabled {
		sb.WriteString("- **Server verification**: enabled (server re-runs `eval_command` read-only and overrides reported score)\n")
	}
	sb.WriteString(fmt.Sprintf("- **Isolated branch**: `%s`\n", run.WorktreeBranch))
	if len(run.Config.EditablePaths) > 0 {
		sb.WriteString("- **Editable paths**: `" + strings.Join(run.Config.EditablePaths, "`, `") + "`\n")
	}
	if len(run.Config.ReadonlyPaths) > 0 {
		sb.WriteString("- **STRICTLY READ-ONLY paths (NEVER modify)**: `" + strings.Join(run.Config.ReadonlyPaths, "`, `") + "`\n")
	}
	if summary, err := BuildHistorySnapshot(run, rounds, nextRound); err == nil && summary != nil {
		sb.WriteString("\n## RRSI Search Constraints (from HistorySnapshot)\n")
		sb.WriteString(fmt.Sprintf("- **Edit budget (`b_t`)**: `%d` max edit(s) this round\n", summary.EditBudget))
		sb.WriteString("- **prune_set (DO NOT touch)**: " + fmtCodeListOrNone(summary.PruneSet) + "\n")
		sb.WriteString("- **untried_components**: " + fmtCodeListOrNone(summary.UntriedComponents) + "\n")
		if summary.ReservedComponent != "" {
			sb.WriteString(fmt.Sprintf("- **reserved_component** (stall_flag=`%v`): `%s`\n", summary.StallFlag, summary.ReservedComponent))
		} else {
			sb.WriteString(fmt.Sprintf("- **reserved_component** (stall_flag=`%v`): _none_\n", summary.StallFlag))
		}
		if len(summary.FailureLessons) > 0 {
			sb.WriteString("\n### Recent failure lessons (avoid repeating)\n")
			for _, lesson := range summary.FailureLessons {
				sb.WriteString("- " + lesson + "\n")
			}
		}
	}
	sb.WriteString("\nWorkflow for this round:\n")
	sb.WriteString("1. Propose ONE clear, falsifiable hypothesis within editable paths and edit budget `b_t` (avoiding `prune_set`), then commit on the isolated `exp/*` branch.\n")
	sb.WriteString("2. Run pre-flight screening (`POST /api/agent/v1/units/" + run.UnitUID + "/auto-research/screen`) before GPU compute.\n")
	sb.WriteString("3. Run the read-only evaluation command (or submit via `ark_gpu_submit` with unique `idempotency_key`).\n")
	sb.WriteString("4. Report candidate score, cost, commit SHA, and `gpu_job_id` to `POST /api/agent/v1/units/" + run.UnitUID + "/auto-research/advance`.\n")
	return sb.String()
}

func fmtCodeListOrNone(items []string) string {
	if len(items) == 0 {
		return "_none_"
	}
	return "`" + strings.Join(items, "`, `") + "`"
}

// BuildJudgePrompt builds a clean, context-free independent review prompt for
// evaluating a finished GPU job or candidate diff before RRSI Keep/Discard.
func BuildJudgePrompt(run *Run, roundIdx int, gpuJobID, logPath string) string {
	return fmt.Sprintf(
		"Independent Auto-Research Judge (clean context) for task `%s` round %d (run `%s`).\n"+
			"Verify GPU job `%s` (log: `%s`), inspect the diff on `%s` against readonly_paths (`%s`), "+
			"confirm no leakage or reward hacking occurred, extract `%s` (`%s`), and call "+
			"`POST /api/agent/v1/units/%s/auto-research/advance` with the verified metric and commit SHA.",
		run.UnitUID, roundIdx, run.RunID, gpuJobID, logPath, run.WorktreeBranch,
		strings.Join(run.Config.ReadonlyPaths, ", "), run.Config.Metric, run.Config.Direction, run.UnitUID,
	)
}

func orStr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
