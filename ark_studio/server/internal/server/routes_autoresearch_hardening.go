// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"

	"arkstudio/go/internal/autoresearch"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

func buildAuthoritativeRoundMetrics(run *autoresearch.Run, rounds []autoresearch.Round) []store.ArkMetricEntry {
	sorted := make([]autoresearch.Round, 0, len(rounds))
	for _, rd := range rounds {
		if rd.RunID != run.RunID || rd.Score == nil {
			continue
		}
		sorted = append(sorted, rd)
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].RoundIndex < sorted[j].RoundIndex
	})
	out := make([]store.ArkMetricEntry, 0, len(sorted))
	for _, rd := range sorted {
		rIdx := rd.RoundIndex
		out = append(out, store.ArkMetricEntry{
			RunID:        rd.RunID,
			Round:        &rIdx,
			Metric:       run.Config.Metric,
			Score:        rd.Score,
			Direction:    run.Config.Direction,
			Cost:         rd.Cost,
			Verdict:      rd.Verdict,
			GPUJobID:     rd.GPUJobID,
			ArtifactPath: rd.ArtifactPath,
			LogPath:      rd.LogPath,
			Commit:       rd.CommitSHA,
		})
	}
	return out
}

func countLegacyMarkdownMetrics(raw []store.ArkMetricEntry, activeRunID string) int {
	if len(raw) == 0 {
		return 0
	}
	matched := map[string]bool{}
	for _, e := range raw {
		if e.RunID == activeRunID && e.Round != nil {
			matched[e.RunID+"#"+strconv.Itoa(*e.Round)] = true
		}
	}
	if n := len(raw) - len(matched); n > 0 {
		return n
	}
	return 0
}

func filterAndDedupMarkdownMetrics(raw []store.ArkMetricEntry, run *autoresearch.Run) ([]store.ArkMetricEntry, int) {
	if len(raw) == 0 {
		return nil, 0
	}
	hasAnyRunID := false
	for _, e := range raw {
		if e.RunID != "" {
			hasAnyRunID = true
			break
		}
	}
	filtered := make([]store.ArkMetricEntry, 0, len(raw))
	for _, e := range raw {
		if run != nil && hasAnyRunID && e.RunID != run.RunID {
			continue
		}
		filtered = append(filtered, e)
	}
	dedup := make([]store.ArkMetricEntry, 0, len(filtered))
	seen := map[string]int{}
	for _, e := range filtered {
		if e.Round == nil {
			dedup = append(dedup, e)
			continue
		}
		key := e.RunID + "#" + strconv.Itoa(*e.Round)
		if idx, ok := seen[key]; ok {
			dedup[idx] = e
		} else {
			seen[key] = len(dedup)
			dedup = append(dedup, e)
		}
	}
	sort.SliceStable(dedup, func(i, j int) bool {
		ri, rj := dedup[i].Round, dedup[j].Round
		if ri == nil {
			return false
		}
		if rj == nil {
			return true
		}
		return *ri < *rj
	})
	legacy := len(raw) - len(dedup)
	if legacy < 0 {
		legacy = 0
	}
	return dedup, legacy
}

var agentAlwaysForbiddenConfigKeys = []string{
	"agent_permissions",
	"readonly_paths",
	"redlines",
	"leakage_patterns",
	"server_eval_enabled",
	"auto_approve_rounds",
	"editable_paths",
}

var agentTuningConfigKeys = []string{
	"stall_window",
	"delta",
	"beta0",
	"beta1",
	"b_min",
	"b_max",
}

var agentBudgetTargetConfigKeys = []string{
	"max_rounds",
	"max_gpu_hours",
	"max_tokens",
	"max_usd",
	"target_score",
	"baseline_score",
	"baseline_cost",
}

func checkAgentConfigPermissions(body *pyjson.Object, perms autoresearch.AgentPermissions) error {
	targets := []*pyjson.Object{body}
	var nestedCfg *pyjson.Object
	if nested, ok := body.Value("config").(*pyjson.Object); ok {
		nestedCfg = nested
		targets = append(targets, nested)
	}
	for _, parent := range []*pyjson.Object{body, nestedCfg} {
		if parent == nil {
			continue
		}
		if rawBudget, present := parent.Get("budget"); present {
			bObj, ok := rawBudget.(*pyjson.Object)
			if !ok {
				return apiErr(400, `field "budget" must be an object`, "BAD_REQUEST")
			}
			targets = append(targets, bObj)
		}
	}
	for _, obj := range targets {
		for _, key := range agentAlwaysForbiddenConfigKeys {
			if _, present := obj.Get(key); present {
				return apiErr(403, fmt.Sprintf("agent callers cannot modify protected config field %q", key), "AGENT_REDLINE_FIELD_FORBIDDEN")
			}
		}
		if !perms.AllowStallAndTuning {
			for _, key := range agentTuningConfigKeys {
				if _, present := obj.Get(key); present {
					return apiErr(403, fmt.Sprintf("agent callers cannot modify config field %q without agent_permissions.allow_stall_and_tuning", key), "AGENT_REDLINE_FIELD_FORBIDDEN")
				}
			}
		}
		if !perms.AllowBudgetAndTarget {
			for _, key := range agentBudgetTargetConfigKeys {
				if _, present := obj.Get(key); present {
					return apiErr(403, fmt.Sprintf("agent callers cannot modify config field %q without agent_permissions.allow_budget_and_target", key), "AGENT_REDLINE_FIELD_FORBIDDEN")
				}
			}
		}
	}
	return nil
}

func (c *reqCtx) autoResearchEvalJob(p *project.Project, uid string, body *pyjson.Object) error {
	runID := strOrEmpty(body.Value("run_id"))
	gpuJobID := strings.TrimSpace(strOrEmpty(body.Value("gpu_job_id")))
	if gpuJobID == "" {
		return apiErr(400, "gpu_job_id is required", "BAD_REQUEST")
	}
	run, err := c.app.AutoResearch.BindEvalJob(c.ctx, p.Path, uid, runID, gpuJobID)
	if err != nil {
		return mapAutoResearchErr(err)
	}
	return c.okStruct(map[string]any{"ok": true, "run": run})
}

func (c *reqCtx) autoResearchConfigUpdate(p *project.Project, uid string, body *pyjson.Object) error {
	isAgent := c.isAgentCall() || strings.HasPrefix(c.path, "/api/agent/v1/")
	run, _, err := c.app.AutoResearch.GetByUnit(c.ctx, p.Path, uid)
	if err != nil {
		return err
	}
	if run == nil {
		return apiErr(404, "Auto-Research is not enabled on "+uid, "NOT_FOUND")
	}
	if isAgent {
		if err := checkAgentConfigPermissions(body, run.Config.AgentPermissions); err != nil {
			return err
		}
	}
	runID := strOrEmpty(body.Value("run_id"))
	if strings.TrimSpace(runID) != "" && strings.TrimSpace(runID) != run.RunID {
		return mapAutoResearchErr(autoresearch.ErrRunMismatch)
	}
	patch := body
	if nested, ok := body.Value("config").(*pyjson.Object); ok {
		patch = nested
	}
	next, changedKeys, err := applyConfigPatch(run.Config, patch, isAgent)
	if err != nil {
		return apiErr(400, err.Error(), "BAD_REQUEST")
	}
	updated, err := c.app.AutoResearch.UpdateConfig(c.ctx, p.Path, uid, runID, next)
	if err != nil {
		return mapAutoResearchErr(err)
	}
	log.Printf("[auto-research-config] uid=%s run_id=%s actor=%s is_agent=%t fields=%s",
		uid, updated.RunID, c.actor(), isAgent, strings.Join(changedKeys, ","))
	return c.okStruct(map[string]any{"ok": true, "run": updated})
}

func applyConfigPatch(base autoresearch.RunConfig, patch *pyjson.Object, isAgent bool) (autoresearch.RunConfig, []string, error) {
	next := base
	changed := map[string]bool{}
	allowTuning := !isAgent || base.AgentPermissions.AllowStallAndTuning
	allowBudget := !isAgent || base.AgentPermissions.AllowBudgetAndTarget

	setStr := func(key string, dst *string) error {
		v, ok := patch.Get(key)
		if !ok {
			return nil
		}
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("field %q must be a string", key)
		}
		*dst = s
		changed[key] = true
		return nil
	}
	setInt := func(key string, dst *int) error {
		v, ok := patch.Get(key)
		if !ok {
			return nil
		}
		n, err := jsonNumToInt(key, v)
		if err != nil {
			return err
		}
		*dst = n
		changed[key] = true
		return nil
	}
	setFloat := func(key string, dst *float64) error {
		v, ok := patch.Get(key)
		if !ok {
			return nil
		}
		f, err := jsonNumToFloat(key, v)
		if err != nil {
			return err
		}
		*dst = f
		changed[key] = true
		return nil
	}
	setBool := func(key string, dst *bool) error {
		v, ok := patch.Get(key)
		if !ok {
			return nil
		}
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("field %q must be a boolean", key)
		}
		*dst = b
		changed[key] = true
		return nil
	}
	setStrList := func(key string, dst *[]string) error {
		v, ok := patch.Get(key)
		if !ok {
			return nil
		}
		raw, ok := v.([]any)
		if !ok {
			return fmt.Errorf("field %q must be an array of strings", key)
		}
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			s, ok := item.(string)
			if !ok {
				return fmt.Errorf("field %q must contain only strings", key)
			}
			out = append(out, s)
		}
		*dst = out
		changed[key] = true
		return nil
	}
	for _, fn := range []func() error{
		func() error { return setStr("eval_command", &next.EvalCommand) },
		func() error { return setInt("eval_timeout_sec", &next.EvalTimeoutSec) },
		func() error { return setStr("eval_cwd", &next.EvalCwd) },
		func() error { return setStr("platform", &next.Platform) },
		func() error { return setStr("model", &next.Model) },
		func() error { return setStr("gpu_server", &next.GPUServer) },
		func() error { return setInt("gpu_count", &next.GPUCount) },
		func() error { return setStr("experiment_uid", &next.ExperimentUID) },
	} {
		if err := fn(); err != nil {
			return next, nil, err
		}
	}
	if !isAgent {
		if rawPerms, ok := patch.Get("agent_permissions"); ok {
			pObj, ok := rawPerms.(*pyjson.Object)
			if !ok {
				return next, nil, fmt.Errorf("field %q must be an object", "agent_permissions")
			}
			if pv, ok := pObj.Get("allow_stall_and_tuning"); ok {
				b, ok := pv.(bool)
				if !ok {
					return next, nil, fmt.Errorf("field %q must be a boolean", "agent_permissions.allow_stall_and_tuning")
				}
				next.AgentPermissions.AllowStallAndTuning = b
				changed["agent_permissions.allow_stall_and_tuning"] = true
			}
			if pv, ok := pObj.Get("allow_budget_and_target"); ok {
				b, ok := pv.(bool)
				if !ok {
					return next, nil, fmt.Errorf("field %q must be a boolean", "agent_permissions.allow_budget_and_target")
				}
				next.AgentPermissions.AllowBudgetAndTarget = b
				changed["agent_permissions.allow_budget_and_target"] = true
			}
		}
		for _, fn := range []func() error{
			func() error { return setBool("auto_approve_rounds", &next.AutoApproveRounds) },
			func() error { return setBool("server_eval_enabled", &next.ServerEvalEnabled) },
			func() error { return setStrList("readonly_paths", &next.ReadonlyPaths) },
			func() error { return setStrList("redlines", &next.Redlines) },
			func() error { return setStrList("leakage_patterns", &next.LeakagePatterns) },
		} {
			if err := fn(); err != nil {
				return next, nil, err
			}
		}
	}
	if allowBudget {
		if v, ok := patch.Get("target_score"); ok {
			if v == nil {
				next.TargetScore = nil
			} else {
				f, err := jsonNumToFloat("target_score", v)
				if err != nil {
					return next, nil, err
				}
				next.TargetScore = &f
			}
			changed["target_score"] = true
		}
		for _, fn := range []func() error{
			func() error { return setFloat("baseline_score", &next.BaselineScore) },
			func() error { return setFloat("baseline_cost", &next.BaselineCost) },
		} {
			if err := fn(); err != nil {
				return next, nil, err
			}
		}
		if next.BaselineCost < 0 {
			return next, nil, fmt.Errorf("field %q must be >= 0", "baseline_cost")
		}
	}
	if allowTuning || allowBudget {
		bPatched := false
		if rawBudget, ok := patch.Get("budget"); ok {
			bObj, ok := rawBudget.(*pyjson.Object)
			if !ok {
				return next, nil, fmt.Errorf("field %q must be an object", "budget")
			}
			touched, err := applyBudgetPatch(&next.Budget, bObj, allowTuning, allowBudget, changed)
			if err != nil {
				return next, nil, err
			}
			bPatched = bPatched || touched
		}
		touched, err := applyBudgetPatch(&next.Budget, patch, allowTuning, allowBudget, changed)
		if err != nil {
			return next, nil, err
		}
		bPatched = bPatched || touched
		if bPatched && (changed["budget.b_min"] || changed["budget.b_max"]) {
			if next.Budget.BMin < 1 {
				return next, nil, fmt.Errorf("field %q must be >= 1", "b_min")
			}
			if next.Budget.BMax < next.Budget.BMin {
				return next, nil, fmt.Errorf("field %q must be >= b_min (%d)", "b_max", next.Budget.BMin)
			}
		}
	}
	keys := make([]string, 0, len(changed))
	for k := range changed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return next, keys, nil
}

func applyBudgetPatch(b *autoresearch.BudgetConfig, obj *pyjson.Object, allowTuning, allowBudget bool, changed map[string]bool) (bool, error) {
	touched := false
	if allowBudget {
		if bv, ok := obj.Get("max_rounds"); ok {
			n, err := jsonNumToInt("max_rounds", bv)
			if err != nil {
				return touched, err
			}
			if n < 1 {
				return touched, fmt.Errorf("field %q must be >= 1", "max_rounds")
			}
			b.MaxRounds = n
			changed["budget.max_rounds"] = true
			touched = true
		}
		if bv, ok := obj.Get("max_gpu_hours"); ok {
			f, err := jsonNumToFloat("max_gpu_hours", bv)
			if err != nil {
				return touched, err
			}
			if f <= 0 {
				return touched, fmt.Errorf("field %q must be > 0", "max_gpu_hours")
			}
			b.MaxGPUHours = f
			changed["budget.max_gpu_hours"] = true
			touched = true
		}
		if bv, ok := obj.Get("max_tokens"); ok {
			n, err := jsonNumToInt("max_tokens", bv)
			if err != nil {
				return touched, err
			}
			if n < 0 {
				return touched, fmt.Errorf("field %q must be >= 0", "max_tokens")
			}
			b.MaxTokens = int64(n)
			changed["budget.max_tokens"] = true
			touched = true
		}
		if bv, ok := obj.Get("max_usd"); ok {
			f, err := jsonNumToFloat("max_usd", bv)
			if err != nil {
				return touched, err
			}
			if f < 0 {
				return touched, fmt.Errorf("field %q must be >= 0", "max_usd")
			}
			b.MaxUSD = f
			changed["budget.max_usd"] = true
			touched = true
		}
	}
	if allowTuning {
		if bv, ok := obj.Get("stall_window"); ok {
			n, err := jsonNumToInt("stall_window", bv)
			if err != nil {
				return touched, err
			}
			if n < 0 {
				return touched, fmt.Errorf("field %q must be >= 0", "stall_window")
			}
			b.StallWindow = n
			changed["budget.stall_window"] = true
			touched = true
		}
		if bv, ok := obj.Get("delta"); ok {
			f, err := jsonNumToFloat("delta", bv)
			if err != nil {
				return touched, err
			}
			if f < 0 {
				return touched, fmt.Errorf("field %q must be >= 0", "delta")
			}
			b.Delta = f
			changed["budget.delta"] = true
			touched = true
		}
		if bv, ok := obj.Get("beta0"); ok {
			f, err := jsonNumToFloat("beta0", bv)
			if err != nil {
				return touched, err
			}
			if f < 0 {
				return touched, fmt.Errorf("field %q must be >= 0", "beta0")
			}
			b.Beta0 = f
			changed["budget.beta0"] = true
			touched = true
		}
		if bv, ok := obj.Get("beta1"); ok {
			f, err := jsonNumToFloat("beta1", bv)
			if err != nil {
				return touched, err
			}
			if f < 0 {
				return touched, fmt.Errorf("field %q must be >= 0", "beta1")
			}
			b.Beta1 = f
			changed["budget.beta1"] = true
			touched = true
		}
		if bv, ok := obj.Get("b_min"); ok {
			n, err := jsonNumToInt("b_min", bv)
			if err != nil {
				return touched, err
			}
			if n < 1 {
				return touched, fmt.Errorf("field %q must be >= 1", "b_min")
			}
			b.BMin = n
			changed["budget.b_min"] = true
			touched = true
		}
		if bv, ok := obj.Get("b_max"); ok {
			n, err := jsonNumToInt("b_max", bv)
			if err != nil {
				return touched, err
			}
			if n < 1 {
				return touched, fmt.Errorf("field %q must be >= 1", "b_max")
			}
			b.BMax = n
			changed["budget.b_max"] = true
			touched = true
		}
	}
	return touched, nil
}

func jsonNumToFloat(key string, v any) (float64, error) {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case int64:
		f = float64(n)
	case int:
		f = float64(n)
	case json.Number:
		parsed, err := n.Float64()
		if err != nil {
			return 0, fmt.Errorf("field %q must be a number", key)
		}
		f = parsed
	default:
		return 0, fmt.Errorf("field %q must be a number", key)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("field %q must be a finite number", key)
	}
	return f, nil
}

func jsonNumToInt(key string, v any) (int, error) {
	f, err := jsonNumToFloat(key, v)
	if err != nil {
		return 0, err
	}
	if math.Trunc(f) != f {
		return 0, fmt.Errorf("field %q must be an integer", key)
	}
	return int(f), nil
}

func formatExperimentRoundSection(run *autoresearch.Run, rd *autoresearch.Round, arkMetricsBlock string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("\n\n### Round %d (`%s`) — %s\n\n", rd.RoundIndex, rd.Variant, strings.ToUpper(rd.Verdict)))
	if run != nil && run.RunID != "" {
		sb.WriteString(fmt.Sprintf("- **run_id**: `%s`\n", run.RunID))
	}
	if strings.TrimSpace(rd.Hypothesis) != "" {
		sb.WriteString(fmt.Sprintf("- **hypothesis**: %s\n", strings.TrimSpace(rd.Hypothesis)))
	}
	if strings.TrimSpace(rd.Component) != "" {
		sb.WriteString(fmt.Sprintf("- **component**: `%s`\n", strings.TrimSpace(rd.Component)))
	}
	if len(rd.ChangedFiles) > 0 {
		limit := len(rd.ChangedFiles)
		if limit > 12 {
			limit = 12
		}
		names := make([]string, 0, limit)
		for _, f := range rd.ChangedFiles[:limit] {
			names = append(names, "`"+f+"`")
		}
		extra := ""
		if len(rd.ChangedFiles) > limit {
			extra = fmt.Sprintf(" (+%d more)", len(rd.ChangedFiles)-limit)
		}
		sb.WriteString(fmt.Sprintf("- **changed_files**: %s%s\n", strings.Join(names, ", "), extra))
	}
	if strings.TrimSpace(rd.DiffSummary) != "" {
		sb.WriteString(fmt.Sprintf("- **diff_summary**: %s\n", strings.TrimSpace(rd.DiffSummary)))
	}
	if strings.TrimSpace(rd.Summary) != "" {
		sb.WriteString(fmt.Sprintf("- **summary**: %s\n", strings.TrimSpace(rd.Summary)))
	}
	if rd.GPUJobID != "" {
		sb.WriteString(fmt.Sprintf("- **gpu_job_id**: `%s`\n", rd.GPUJobID))
	}
	if rd.CommitSHA != "" {
		sb.WriteString(fmt.Sprintf("- **commit_sha**: `%s`\n", rd.CommitSHA))
	}
	if rd.GPUHours > 0 {
		sb.WriteString(fmt.Sprintf("- **gpu_hours**: %s\n", strconv.FormatFloat(rd.GPUHours, 'f', -1, 64)))
	}
	if rd.TokensSpent > 0 {
		sb.WriteString(fmt.Sprintf("- **tokens_spent**: %d\n", rd.TokensSpent))
	}
	if rd.LogPath != "" {
		sb.WriteString(fmt.Sprintf("- **log_path**: `%s`\n", rd.LogPath))
	}
	if strings.TrimSpace(rd.StopReason) != "" {
		sb.WriteString(fmt.Sprintf("- **stop_reason**: %s\n", strings.TrimSpace(rd.StopReason)))
	}
	if strings.TrimSpace(rd.StderrTail) != "" {
		fence := "```"
		if strings.Contains(rd.StderrTail, "```") {
			fence = "````"
		}
		sb.WriteString("\n**stderr_tail**:\n" + fence + "text\n" + rd.StderrTail + "\n" + fence + "\n")
	}
	sb.WriteString("\n" + arkMetricsBlock + "\n")
	return sb.String()
}
