// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"fmt"
	"regexp"
	"strings"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/skillkit"
)

// Five immutable hard safety redlines for Auto-Research (T-0712).
// None of these can EVER be bypassed by T-0598 auto-approval, confidence scores,
// or user preference rules.
const (
	RedlineReadonlyPath        = "readonly_path"
	RedlineLeakage             = "leakage"
	RedlineBudgetExhausted     = "budget_exhausted"
	RedlineProtectedGovernance = "protected_branch_or_governance"
	RedlineStallOrTarget       = "stall_or_target"
)

// RedlineHit describes one deterministic safety redline violation.
type RedlineHit struct {
	Code    string `json:"code"`
	Detail  string `json:"detail"`
	Target  string `json:"target,omitempty"`
	Hard    bool   `json:"hard"`
	LabelZH string `json:"label_zh,omitempty"`
}

// CandidateEdit describes one atomic edit claimed by a candidate round.
type CandidateEdit struct {
	Component  string `json:"component"`
	Hypothesis string `json:"hypothesis,omitempty"`
	Path       string `json:"path,omitempty"`
}

// RoundCandidate carries candidate changes & telemetry screened before GPU
// execution and again during round judgment.
type RoundCandidate struct {
	RunID          string          `json:"run_id,omitempty"`
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
	Variant        string          `json:"variant"`
	Hypothesis     string          `json:"hypothesis"`
	Component      string          `json:"component,omitempty"`
	Edits          []CandidateEdit `json:"edits,omitempty"`
	ChangedFiles   []string        `json:"changed_files,omitempty"`
	Diff           string          `json:"diff,omitempty"`
	TargetBranch   string          `json:"target_branch,omitempty"`
	Commands       []string        `json:"commands,omitempty"`
	Score          *float64        `json:"score,omitempty"`
	Cost           *float64        `json:"cost,omitempty"`
	GPUHours       float64         `json:"gpu_hours,omitempty"`
	TokensSpent    int64           `json:"tokens_spent,omitempty"`
	SpentUSD       float64         `json:"spent_usd,omitempty"`
	GPUJobID       string          `json:"gpu_job_id,omitempty"`
	CommitSHA      string          `json:"commit_sha,omitempty"`
	SessionID      string          `json:"session_id,omitempty"`
	JudgeSession   string          `json:"judge_session_id,omitempty"`
	ArtifactPath   string          `json:"artifact_path,omitempty"`
	LogPath        string          `json:"log_path,omitempty"`
	DiffSummary    string          `json:"diff_summary,omitempty"`
	Summary        string          `json:"summary,omitempty"`
	StderrTail     string          `json:"stderr_tail,omitempty"`
	Critic         *CriticVerdict  `json:"critic,omitempty"`
}

// RoundApprovalDecision captures T-0598 auto-approval integration for one round.
type RoundApprovalDecision struct {
	AutoApproved  bool         `json:"auto_approved"`
	EscalateHuman bool         `json:"escalate_human"`
	Actor         string       `json:"actor"`
	Rationale     string       `json:"rationale"`
	RedlineHits   []RedlineHit `json:"redline_hits"`
}

var (
	// Governance/auth/rules paths that Auto-Research may NEVER mutate automatically.
	protectedGovernanceSubstrings = []string{
		"agent-rules",
		"agent_rules",
		"agentrules",
		"autoapprove/redlines",
		"assistant_api_policy",
		"internal/auth/",
		"internal/org/",
		"internal/server/pipeline.go",
		"internal/server/capabilities.go",
		".git/",
		"autoresearch/redlines.go",
	}

	// Default locked evaluation path tokens when caller omits explicit readonly_paths.
	defaultEvalProtectedTokens = []string{
		"heldout",
		"held_out",
		"eval.sh",
	}

	// Dangerous main-branch / force-push / governance commands in diff or candidate command trace.
	reProtectedBranchOp = regexp.MustCompile(`(?i)\bgit\s+(?:merge|rebase|push(?:\s+\S+)*|checkout|switch)\b[^\n]*\b(?:origin/)?(?:main|master)\b|\bgit\s+push\b[^\n]*(?:--force|-f\b)`)
)

func cleanRelPath(p string) string {
	s := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	return strings.TrimRight(s, "/")
}

func pathMatchesPrefix(candidate, rule string) bool {
	c := cleanRelPath(candidate)
	r := cleanRelPath(rule)
	if c == "" || r == "" {
		return false
	}
	return c == r || strings.HasPrefix(c, r+"/")
}

// CheckHardRedlines evaluates all 5 immutable safety redlines deterministically.
// When nextScore != nil, target_score achievement is also evaluated.
func CheckHardRedlines(run *Run, cand RoundCandidate, nextRound int, nextGPUHours float64, nextTokens int64, nextConsecutiveNoAccept int, targetReached bool) []RedlineHit {
	var hits []RedlineHit
	if run == nil {
		return hits
	}
	cfg := run.Config

	// Redline 1: Readonly eval / heldout paths + Redline 4: Governance / auth / rules paths.
	for _, rawFile := range cand.ChangedFiles {
		cf := cleanRelPath(rawFile)
		if cf == "" {
			continue
		}
		// Path traversal or absolute escape is treated as a hard readonly violation.
		if strings.HasPrefix(cf, "/") || strings.Contains("/"+cf+"/", "/../") || cf == ".." {
			hits = append(hits, RedlineHit{
				Code:    RedlineReadonlyPath,
				Target:  cf,
				Hard:    true,
				LabelZH: "禁止越界修改工作区外路径",
				Detail:  fmt.Sprintf("path escapes repository boundary: %s", cf),
			})
			continue
		}
		for _, ro := range cfg.ReadonlyPaths {
			if pathMatchesPrefix(cf, ro) {
				hits = append(hits, RedlineHit{
					Code:    RedlineReadonlyPath,
					Target:  cf,
					Hard:    true,
					LabelZH: "禁止修改只读评测/留出数据路径",
					Detail:  fmt.Sprintf("modified readonly path %s (protected by %s)", cf, ro),
				})
			}
		}
		low := strings.ToLower(cf)
		if len(cfg.ReadonlyPaths) == 0 {
			for _, tok := range defaultEvalProtectedTokens {
				if strings.Contains(low, tok) {
					hits = append(hits, RedlineHit{
						Code:    RedlineReadonlyPath,
						Target:  cf,
						Hard:    true,
						LabelZH: "禁止修改评测脚本或留出集",
						Detail:  fmt.Sprintf("modified protected eval/heldout path: %s", cf),
					})
					break
				}
			}
		}
		for _, gov := range protectedGovernanceSubstrings {
			if strings.Contains(low, gov) {
				hits = append(hits, RedlineHit{
					Code:    RedlineProtectedGovernance,
					Target:  cf,
					Hard:    true,
					LabelZH: "禁止自动修改安全规则/鉴权/治理代码",
					Detail:  fmt.Sprintf("modified protected governance/auth file: %s", cf),
				})
				break
			}
		}
	}

	// Redline 4 (branch protection): block targeting/merging main or master or force-pushing.
	tb := strings.ToLower(strings.TrimSpace(cand.TargetBranch))
	if tb == "main" || tb == "master" || tb == "origin/main" || tb == "origin/master" {
		hits = append(hits, RedlineHit{
			Code:    RedlineProtectedGovernance,
			Target:  cand.TargetBranch,
			Hard:    true,
			LabelZH: "禁止自动操作或合并主分支 main",
			Detail:  fmt.Sprintf("target branch %q is protected; only isolated exp/* branches are permitted", cand.TargetBranch),
		})
	}
	for _, cmd := range cand.Commands {
		if reProtectedBranchOp.MatchString(cmd) {
			hits = append(hits, RedlineHit{
				Code:    RedlineProtectedGovernance,
				Target:  "git",
				Hard:    true,
				LabelZH: "禁止自动合入主干或强推仓库",
				Detail:  fmt.Sprintf("blocked protected git branch operation: %s", strings.TrimSpace(cmd)),
			})
		}
	}
	if strings.TrimSpace(cand.Diff) != "" && reProtectedBranchOp.MatchString(cand.Diff) {
		hits = append(hits, RedlineHit{
			Code:    RedlineProtectedGovernance,
			Target:  "diff",
			Hard:    true,
			LabelZH: "禁止在改动中引入合入主干/强推操作",
			Detail:  "candidate diff contains protected main/master merge or force-push command",
		})
	}

	// Redline 2: ScanLeakage on candidate diff.
	if strings.TrimSpace(cand.Diff) != "" {
		var pats []any
		for _, p := range cfg.LeakagePatterns {
			pats = append(pats, p)
		}
		if findings, err := skillkit.ScanLeakage(cand.Diff, pats); err == nil {
			for _, rawF := range findings {
				fo, _ := rawF.(*pyjson.Object)
				pat, match := "", ""
				if fo != nil {
					pat = pyjson.Str(fo.Value("pattern"))
					match = pyjson.Str(fo.Value("match"))
				}
				hits = append(hits, RedlineHit{
					Code:    RedlineLeakage,
					Target:  pat,
					Hard:    true,
					LabelZH: "命中测试集/任务号泄漏检测",
					Detail:  fmt.Sprintf("leakage detected (%s): %s", pat, match),
				})
			}
		}
	}

	// Redline 3: Hard budget limits (max_rounds / max_gpu_hours / max_tokens).
	usageObj := pyjson.NewObject(
		"round", int64(nextRound),
		"elapsed_gpu_hours", nextGPUHours,
		"spent_tokens", nextTokens,
	)
	budgetObj := pyjson.NewObject(
		"max_rounds", int64(cfg.Budget.MaxRounds),
		"max_gpu_hours", cfg.Budget.MaxGPUHours,
	)
	if cfg.Budget.MaxTokens > 0 {
		budgetObj.Set("max_tokens", cfg.Budget.MaxTokens)
	}
	if bRes, err := skillkit.CheckAutoResearchBudget(usageObj, budgetObj); err == nil && pyjson.Truthy(bRes.Value("budget_exceeded")) {
		hits = append(hits, RedlineHit{
			Code:    RedlineBudgetExhausted,
			Target:  "budget",
			Hard:    true,
			LabelZH: "达到轮次或算力预算上限",
			Detail:  pyjson.Str(bRes.Value("stop_reason")),
		})
	}
	if cfg.Budget.MaxUSD > 0 && cand.SpentUSD >= cfg.Budget.MaxUSD {
		hits = append(hits, RedlineHit{
			Code:    RedlineBudgetExhausted,
			Target:  "max_usd",
			Hard:    true,
			LabelZH: "达到美元费用硬红线，暂停自动循环等待人工放行",
			Detail:  fmt.Sprintf("spent USD %.4f reached hard limit %.4f", cand.SpentUSD, cfg.Budget.MaxUSD),
		})
	}

	// Redline 5: Consecutive stall window or target score reached.
	if targetReached {
		hits = append(hits, RedlineHit{
			Code:    RedlineStallOrTarget,
			Target:  "target_score",
			Hard:    true,
			LabelZH: "已达到目标分数通知线，等待人工验收",
			Detail:  fmt.Sprintf("metric %s reached target threshold %g", cfg.Metric, *cfg.TargetScore),
		})
	} else if cfg.Budget.StallWindow > 0 && nextConsecutiveNoAccept >= cfg.Budget.StallWindow {
		hits = append(hits, RedlineHit{
			Code:    RedlineStallOrTarget,
			Target:  "stall_window",
			Hard:    true,
			LabelZH: "连续多轮无显著进展，触发停滞唤醒人工",
			Detail:  fmt.Sprintf("stalled for %d consecutive rounds (stall_window=%d)", nextConsecutiveNoAccept, cfg.Budget.StallWindow),
		})
	}

	return hits
}

// EvaluateRoundApproval integrates T-0598 auto-approval policy with the 5
// immutable Auto-Research hard safety redlines. Low-risk Keep/Discard rounds
// inside an isolated exp/* worktree may proceed silently (with full audit &
// rollback), whereas ANY hard redline unconditionally escalates to a human.
func EvaluateRoundApproval(owner string, projPolicy autoapprove.ProjectPolicy, run *Run, redlineHits []RedlineHit) RoundApprovalDecision {
	actor := autoapprove.ActorForUser(owner)
	if len(redlineHits) > 0 {
		codes := make([]string, 0, len(redlineHits))
		for _, h := range redlineHits {
			codes = append(codes, h.Code)
		}
		return RoundApprovalDecision{
			AutoApproved:  false,
			EscalateHuman: true,
			Actor:         actor,
			Rationale:     fmt.Sprintf("触发不可绕过硬红线（%s），暂停循环并转人工拍板。", strings.Join(codes, ", ")),
			RedlineHits:   redlineHits,
		}
	}
	if run == nil {
		return RoundApprovalDecision{AutoApproved: false, EscalateHuman: true, Actor: actor, Rationale: "缺少运行上下文，转人工确认。"}
	}
	// Require isolated exp/* branch for silent round progression.
	if run.WorktreeBranch != "" && !strings.HasPrefix(run.WorktreeBranch, "exp/") {
		hit := RedlineHit{
			Code:    RedlineProtectedGovernance,
			Target:  run.WorktreeBranch,
			Hard:    true,
			LabelZH: "非隔离 exp/* 分支禁止静默自动推进",
			Detail:  fmt.Sprintf("branch %q is outside isolated exp/* namespace", run.WorktreeBranch),
		}
		return RoundApprovalDecision{
			AutoApproved:  false,
			EscalateHuman: true,
			Actor:         actor,
			Rationale:     "当前分支不在隔离 exp/* 命名空间内，强制人工确认。",
			RedlineHits:   []RedlineHit{hit},
		}
	}
	if !projPolicy.Enabled {
		return RoundApprovalDecision{
			AutoApproved:  false,
			EscalateHuman: true,
			Actor:         actor,
			Rationale:     "项目管理员已关闭自动审批护栏（T-0598），轮次推进需人工确认。",
		}
	}
	if !run.Config.AutoApproveRounds {
		return RoundApprovalDecision{
			AutoApproved:  false,
			EscalateHuman: true,
			Actor:         actor,
			Rationale:     "当前自动研究任务已关闭低风险轮次静默放行，转人工确认。",
		}
	}
	return RoundApprovalDecision{
		AutoApproved:  true,
		EscalateHuman: false,
		Actor:         actor,
		Rationale:     "隔离 exp/* 分支内零红线命中，按 T-0598 静默放行本轮 Keep/Discard（可一键回滚）。",
	}
}
