// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package autoresearch implements the server-managed, SQLite-persisted
// Auto-Research / RRSI loop state machine (T-0711) and immutable hard safety
// redlines integrated with T-0598 auto-approval (T-0712).
package autoresearch

import (
	"encoding/json"
	"errors"
	"strings"
)

// Loop lifecycle states for one task/research-line Auto-Research run.
const (
	StatusIdle         = "idle"
	StatusProposing    = "proposing"
	StatusScreening    = "screening"
	StatusEvaluating   = "evaluating"
	StatusJudging      = "judging"
	StatusPaused       = "paused"
	StatusWaitingHuman = "waiting_human"
	StatusCompleted    = "completed"
	StatusStopped      = "stopped"
)

// Per-round verdict constants.
const (
	VerdictPending  = "pending"
	VerdictKeep     = "keep"
	VerdictDiscard  = "discard"
	VerdictEscalate = "escalate"
	VerdictRollback = "rolled_back"
)

// Common sentinel errors.
var (
	ErrNotFound     = errors.New("autoresearch: run not found")
	ErrInvalidState = errors.New("autoresearch: invalid state transition")
	ErrInvalidSpec  = errors.New("autoresearch: invalid experiment spec")
	ErrRunMismatch  = errors.New("autoresearch: run_id mismatch")
)

// AgentPermissions grants optional per-run permission for agent callers to
// hot-update selected tuning or budget/target fields via POST .../auto-research/config.
// Both flags default to false (human-only) and can never be modified by agents.
type AgentPermissions struct {
	AllowStallAndTuning  bool `json:"allow_stall_and_tuning,omitempty"`
	AllowBudgetAndTarget bool `json:"allow_budget_and_target,omitempty"`
}

// BudgetConfig defines hard upper bounds and RRSI selection parameters.
type BudgetConfig struct {
	MaxRounds   int     `json:"max_rounds"`
	MaxGPUHours float64 `json:"max_gpu_hours"`
	MaxTokens   int64   `json:"max_tokens"`
	MaxUSD      float64 `json:"max_usd,omitempty"`
	StallWindow int     `json:"stall_window"`
	Delta       float64 `json:"delta"`
	Beta0       float64 `json:"beta0"`
	Beta1       float64 `json:"beta1"`
	BMin        int     `json:"b_min,omitempty"`
	BMax        int     `json:"b_max,omitempty"`
}

// UnmarshalJSON marks omitted stall_window, delta, or beta1 as unset (-1) so
// Normalize fills their defaults; an explicit 0 is a valid setting and is kept.
func (b *BudgetConfig) UnmarshalJSON(data []byte) error {
	type plain BudgetConfig
	v := plain{StallWindow: -1, Delta: -1, Beta1: -1}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*b = BudgetConfig(v)
	return nil
}

// RunConfig holds the 4-element Auto-Research specification plus execution
// harness configuration.
type RunConfig struct {
	// 1. Objective metric & read-only evaluation command
	Metric             string  `json:"metric"`
	Direction          string  `json:"direction"` // higher_is_better | lower_is_better
	EvalCommand        string  `json:"eval_command"`
	ServerEvalEnabled  bool    `json:"server_eval_enabled,omitempty"`
	EvalTimeoutSec     int     `json:"eval_timeout_sec,omitempty"`
	EvalMaxOutputBytes int     `json:"eval_max_output_bytes,omitempty"`
	EvalCwd            string  `json:"eval_cwd,omitempty"`
	BaselineScore      float64 `json:"baseline_score"`
	BaselineCost       float64 `json:"baseline_cost"`

	// 2. Boundaries & safety redlines
	EditablePaths   []string `json:"editable_paths"`
	ReadonlyPaths   []string `json:"readonly_paths"`
	Redlines        []string `json:"redlines,omitempty"`
	LeakagePatterns []string `json:"leakage_patterns,omitempty"`

	// 3. Round / compute budgets & RRSI tuning
	Budget BudgetConfig `json:"budget"`

	// 4. Target notification threshold, agent permissions & T-0598 / harness execution options
	TargetScore       *float64         `json:"target_score,omitempty"`
	AutoApproveRounds bool             `json:"auto_approve_rounds"`
	AgentPermissions  AgentPermissions `json:"agent_permissions,omitempty"`
	Platform          string           `json:"platform,omitempty"` // claude | codex | gemini | antigravity
	Model             string           `json:"model,omitempty"`
	GPUServer         string           `json:"gpu_server,omitempty"`
	GPUCount          int              `json:"gpu_count,omitempty"`
	ExperimentUID     string           `json:"experiment_uid,omitempty"`
	WorktreeBase      string           `json:"worktree_base,omitempty"`
}

// UnmarshalJSON applies the BudgetConfig unset markers when "budget" is
// omitted entirely, since BudgetConfig.UnmarshalJSON only runs when it is present.
func (c *RunConfig) UnmarshalJSON(data []byte) error {
	type plain RunConfig
	v := plain{Budget: BudgetConfig{StallWindow: -1, Delta: -1, Beta1: -1}}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*c = RunConfig(v)
	return nil
}

// Normalize fills safe defaults on RunConfig without mutating caller slices.
func (c RunConfig) Normalize() RunConfig {
	out := c
	out.Metric = strings.TrimSpace(out.Metric)
	if out.Metric == "" {
		out.Metric = "score"
	}
	dir := strings.ToLower(strings.TrimSpace(out.Direction))
	if dir != "lower_is_better" {
		dir = "higher_is_better"
	}
	out.Direction = dir
	out.EvalCommand = strings.TrimSpace(out.EvalCommand)
	out.EvalCwd = strings.TrimSpace(out.EvalCwd)
	if out.EvalTimeoutSec <= 0 {
		out.EvalTimeoutSec = defaultEvalTimeoutSec
	} else if out.EvalTimeoutSec > maxEvalTimeoutSec {
		out.EvalTimeoutSec = maxEvalTimeoutSec
	}
	if out.EvalMaxOutputBytes <= 0 {
		out.EvalMaxOutputBytes = defaultEvalMaxOutputBytes
	} else if out.EvalMaxOutputBytes > maxEvalMaxOutputBytes {
		out.EvalMaxOutputBytes = maxEvalMaxOutputBytes
	}
	if out.BaselineCost < 0 {
		out.BaselineCost = 0
	}
	if out.Budget.MaxRounds <= 0 {
		out.Budget.MaxRounds = 10
	}
	if out.Budget.MaxGPUHours <= 0 {
		out.Budget.MaxGPUHours = 8.0
	}
	if out.Budget.MaxTokens < 0 {
		out.Budget.MaxTokens = 0
	}
	if out.Budget.StallWindow < 0 {
		out.Budget.StallWindow = 3
	}
	if out.Budget.Delta < 0 {
		out.Budget.Delta = 0.005
	}
	if out.Budget.Beta0 < 0 {
		out.Budget.Beta0 = 0
	}
	if out.Budget.Beta1 < 0 {
		out.Budget.Beta1 = 0.5
	}
	if out.Budget.BMin <= 0 {
		out.Budget.BMin = 1
	}
	if out.Budget.BMax <= 0 {
		out.Budget.BMax = 3
	}
	if out.Budget.BMax < out.Budget.BMin {
		out.Budget.BMax = out.Budget.BMin
	}
	out.EditablePaths = cloneTrimmed(out.EditablePaths)
	out.ReadonlyPaths = cloneTrimmed(out.ReadonlyPaths)
	out.Redlines = cloneTrimmed(out.Redlines)
	out.LeakagePatterns = cloneTrimmed(out.LeakagePatterns)
	out.Platform = strings.ToLower(strings.TrimSpace(out.Platform))
	out.Model = strings.TrimSpace(out.Model)
	out.GPUServer = strings.TrimSpace(out.GPUServer)
	out.ExperimentUID = strings.TrimSpace(out.ExperimentUID)
	out.WorktreeBase = strings.TrimSpace(out.WorktreeBase)
	return out
}

func cloneTrimmed(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Run is the SQLite-persisted state of one Auto-Research loop attached to a unit.
type Run struct {
	RunID               string       `json:"run_id"`
	ProjectID           string       `json:"project_id"`
	UnitUID             string       `json:"unit_uid"`
	ExperimentUID       string       `json:"experiment_uid,omitempty"`
	Status              string       `json:"status"`
	CurrentRound        int          `json:"current_round"`
	IncumbentScore      float64      `json:"incumbent_score"`
	IncumbentCost       float64      `json:"incumbent_cost"`
	BestScore           float64      `json:"best_score"`
	ConsecutiveNoAccept int          `json:"consecutive_no_accept"`
	ElapsedGPUHours     float64      `json:"elapsed_gpu_hours"`
	SpentTokens         int64        `json:"spent_tokens"`
	WorktreeBranch      string       `json:"worktree_branch,omitempty"`
	WorktreePath        string       `json:"worktree_path,omitempty"`
	ActiveSessionID     string       `json:"active_session_id,omitempty"`
	ActiveGPUJobID      string       `json:"active_gpu_job_id,omitempty"`
	DecisionUID         string       `json:"decision_uid,omitempty"`
	LastVerdict         string       `json:"last_verdict,omitempty"`
	StopReason          string       `json:"stop_reason,omitempty"`
	RedlineHits         []RedlineHit `json:"redline_hits"`
	AccountedGPUJobs    []string     `json:"accounted_gpu_jobs,omitempty"`
	AutoApprovedRounds  int          `json:"auto_approved_rounds"`
	Config              RunConfig    `json:"config"`
	CreatedBy           string       `json:"created_by"`
	CreatedAt           string       `json:"created_at"`
	UpdatedAt           string       `json:"updated_at"`
}

// Round is one persisted Auto-Research iteration record.
type Round struct {
	ID             string       `json:"id"`
	RunID          string       `json:"run_id"`
	RoundIndex     int          `json:"round_index"`
	Phase          string       `json:"phase"`
	Variant        string       `json:"variant"`
	Hypothesis     string       `json:"hypothesis"`
	Component      string       `json:"component,omitempty"`
	SessionID      string       `json:"session_id,omitempty"`
	JudgeSessionID string       `json:"judge_session_id,omitempty"`
	GPUJobID       string       `json:"gpu_job_id,omitempty"`
	IdempotencyKey string       `json:"idempotency_key,omitempty"`
	WorktreeBranch string       `json:"worktree_branch,omitempty"`
	CommitSHA      string       `json:"commit_sha,omitempty"`
	PrevScore      float64      `json:"prev_score"`
	PrevCost       float64      `json:"prev_cost"`
	Score          *float64     `json:"score,omitempty"`
	Cost           *float64     `json:"cost,omitempty"`
	DeltaScore     *float64     `json:"delta_score,omitempty"`
	DeltaCost      *float64     `json:"delta_cost,omitempty"`
	GPUHours       float64      `json:"gpu_hours,omitempty"`
	TokensSpent    int64        `json:"tokens_spent,omitempty"`
	Verdict        string       `json:"verdict"`
	AutoApproved   bool         `json:"auto_approved"`
	EscalateHuman  bool         `json:"escalate_human"`
	StopReason     string       `json:"stop_reason,omitempty"`
	RedlineHits    []RedlineHit `json:"redline_hits"`
	ChangedFiles   []string     `json:"changed_files"`
	DiffSummary    string       `json:"diff_summary,omitempty"`
	Summary        string       `json:"summary,omitempty"`
	StderrTail     string       `json:"stderr_tail,omitempty"`
	ArtifactPath   string       `json:"artifact_path,omitempty"`
	LogPath        string       `json:"log_path,omitempty"`
	DecisionUID    string       `json:"decision_uid,omitempty"`
	CreatedAt      string       `json:"created_at"`
	UpdatedAt      string       `json:"updated_at"`
}

// IsTerminal reports whether the run has permanently stopped or completed.
func (r *Run) IsTerminal() bool {
	if r == nil {
		return true
	}
	return r.Status == StatusCompleted || r.Status == StatusStopped
}

// IsActiveStatus reports whether status represents an in-flight (non-paused, non-terminal) loop.
func IsActiveStatus(status string) bool {
	switch status {
	case StatusProposing, StatusScreening, StatusEvaluating, StatusJudging:
		return true
	}
	return false
}

// PresetSpec describes one reusable 4-element template shown in the Web setup modal.
type PresetSpec struct {
	ID          string    `json:"id"`
	LabelZH     string    `json:"label_zh"`
	LabelEN     string    `json:"label_en"`
	Description string    `json:"description"`
	Config      RunConfig `json:"config"`
}

// DefaultPresets returns curated 4-element templates for quick onboarding.
func DefaultPresets() []PresetSpec {
	tBPB := 1.15
	tAcc := 0.85
	tLat := 25.0
	return []PresetSpec{
		{
			ID:          "ml-val-bpb",
			LabelZH:     "模型训练（val_bpb / Loss 越低越好）",
			LabelEN:     "ML Training (lower val_bpb / loss)",
			Description: "Fixed-budget training iterations optimizing validation BPB or loss with locked eval & heldout splits.",
			Config: RunConfig{
				Metric:            "val_bpb",
				Direction:         "lower_is_better",
				EvalCommand:       "bash autoresearch/eval.sh",
				BaselineScore:     1.25,
				BaselineCost:      100,
				EditablePaths:     []string{"train.py", "model/"},
				ReadonlyPaths:     []string{"autoresearch/eval.sh", "data/heldout/"},
				Budget:            BudgetConfig{MaxRounds: 10, MaxGPUHours: 8, MaxTokens: 0, StallWindow: 3, Delta: 0.005, Beta0: 0, Beta1: 0.5},
				TargetScore:       &tBPB,
				AutoApproveRounds: true,
			},
		},
		{
			ID:          "agent-benchmark",
			LabelZH:     "智能体 / 代码基准（得分越高越好）",
			LabelEN:     "Agent / Code Benchmark (higher score)",
			Description: "Iterative prompt, control-flow, or skill improvements scored against an immutable benchmark suite.",
			Config: RunConfig{
				Metric:            "pass_rate",
				Direction:         "higher_is_better",
				EvalCommand:       "pytest -q benchmarks/eval_suite.py",
				BaselineScore:     0.65,
				BaselineCost:      120000,
				EditablePaths:     []string{"src/", "prompts/"},
				ReadonlyPaths:     []string{"benchmarks/eval_suite.py", "tests/heldout/"},
				Budget:            BudgetConfig{MaxRounds: 8, MaxGPUHours: 4, MaxTokens: 0, StallWindow: 3, Delta: 0.015, Beta0: 0, Beta1: 0.5},
				TargetScore:       &tAcc,
				AutoApproveRounds: true,
			},
		},
		{
			ID:          "systems-latency",
			LabelZH:     "系统性能 / 延迟优化（ms 越低越好）",
			LabelEN:     "Systems / Latency Tuning (lower ms)",
			Description: "Kernel, cache, or query latency optimization with fixed benchmark harness and regression guardrails.",
			Config: RunConfig{
				Metric:            "p95_ms",
				Direction:         "lower_is_better",
				EvalCommand:       "bash scripts/bench_p95.sh",
				BaselineScore:     45.0,
				BaselineCost:      100,
				EditablePaths:     []string{"internal/", "pkg/"},
				ReadonlyPaths:     []string{"scripts/bench_p95.sh", "testdata/"},
				Budget:            BudgetConfig{MaxRounds: 8, MaxGPUHours: 2, MaxTokens: 0, StallWindow: 3, Delta: 0.5, Beta0: 0, Beta1: 0.25},
				TargetScore:       &tLat,
				AutoApproveRounds: true,
			},
		},
	}
}
