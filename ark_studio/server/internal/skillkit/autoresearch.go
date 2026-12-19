// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package skillkit

import (
	"fmt"
	"math"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// AutoResearchDirections lists the supported metric optimization directions.
var AutoResearchDirections = []string{"higher_is_better", "lower_is_better"}

func arNormalizeDirection(raw any) (string, error) {
	d := pytext.Lower(pytext.Strip(str(or(raw, "higher_is_better"))))
	if d == "" {
		d = "higher_is_better"
	}
	if !inList(d, AutoResearchDirections) {
		return "", errf("direction must be one of higher_is_better, lower_is_better: " + pyjson.Repr(raw))
	}
	return d, nil
}

func arOptNumber(raw any, name string) (float64, bool, error) {
	if raw == nil {
		return 0, false, nil
	}
	if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
		return 0, false, nil
	}
	f, err := rrsiNumber(raw, name)
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false, errf(name + " must be finite")
	}
	return f, true, nil
}

func arCleanRelPath(raw any, field string) (string, error) {
	p := strings.ReplaceAll(strings.TrimSpace(str(raw)), "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "", errf(field + " entries must be non-empty relative paths")
	}
	if strings.HasPrefix(p, "/") || (len(p) >= 2 && p[1] == ':') {
		return "", errf(field + " path must be repo-relative without '..': " + pyjson.Repr(raw))
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", errf(field + " path must be repo-relative without '..': " + pyjson.Repr(raw))
		}
	}
	return p, nil
}

func arPathMatches(candidatePath, rulePath string) bool {
	return candidatePath == rulePath || strings.HasPrefix(candidatePath, rulePath+"/")
}

// ExampleAutoResearchSpec is auto_research.example_spec(project).
func ExampleAutoResearchSpec(project *obj) *obj {
	title := any("ARK Auto-Research Experiment")
	if project != nil && pyjson.Truthy(project.Value("name")) {
		title = project.Value("name")
	}
	return pyjson.NewObject(
		"task_title", title,
		"metric", "val_bpb",
		"direction", "lower_is_better",
		"target_score", 1.15,
		"eval_command", "bash autoresearch/eval.sh",
		"editable_paths", []any{"train.py", "model/"},
		"readonly_paths", []any{"autoresearch/eval.sh", "data/heldout/"},
		"budget", pyjson.NewObject(
			"max_rounds", int64(10),
			"max_gpu_hours", 8.0,
			"max_tokens", int64(2000000),
		),
		"rrsi_config", pyjson.NewObject(
			"delta", 0.005,
			"beta0", 0.0,
			"beta1", 0.5,
			"w_s", 1.0,
			"w_c", 0.25,
			"w_n", 0.1,
			"b_min", int64(1),
			"b_max", int64(3),
			"T", int64(10),
			"stall_window", int64(3),
		),
		"redlines", []any{
			"never modify readonly_paths or eval/heldout splits",
			"never merge into main or alter agent-rules automatically",
			"stop and escalate when any budget limit is reached",
		},
	)
}

func arJoinPaths(val any) string {
	if list, ok := val.([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			s := strings.TrimSpace(str(item))
			if s != "" {
				parts = append(parts, "`"+s+"`")
			}
		}
		if len(parts) == 0 {
			return "_none_"
		}
		return strings.Join(parts, ", ")
	}
	s := strings.TrimSpace(str(val))
	if s == "" {
		return "_none_"
	}
	return s
}

// RenderAutoResearchProgram is auto_research.render_program(context).
func RenderAutoResearchProgram(context *obj) (string, error) {
	tmpl, ok := assets["auto-research/program.md"]
	if !ok {
		return "", &SkillError{"missing asset: auto-research/program.md"}
	}
	merged := ExampleAutoResearchSpec(nil)
	if context != nil {
		for _, k := range context.Keys() {
			merged.Set(k, context.Value(k))
		}
	}
	budget, _ := merged.Value("budget").(*obj)
	getBudget := func(key string, fallback any) string {
		if budget != nil && budget.Has(key) && budget.Value(key) != nil {
			return str(budget.Value(key))
		}
		if merged.Has(key) && merged.Value(key) != nil {
			return str(merged.Value(key))
		}
		return str(fallback)
	}
	targetStr := "_unset_"
	if v := merged.Value("target_score"); v != nil && strings.TrimSpace(str(v)) != "" {
		targetStr = str(v)
	}
	repl := map[string]string{
		"task_title":     str(or(merged.Value("task_title"), "ARK Auto-Research Experiment")),
		"metric":         str(or(merged.Value("metric"), "score")),
		"direction":      str(or(merged.Value("direction"), "higher_is_better")),
		"target_score":   targetStr,
		"eval_command":   str(or(merged.Value("eval_command"), "bash autoresearch/eval.sh")),
		"editable_paths": arJoinPaths(merged.Value("editable_paths")),
		"readonly_paths": arJoinPaths(merged.Value("readonly_paths")),
		"max_rounds":     getBudget("max_rounds", int64(10)),
		"max_gpu_hours":  getBudget("max_gpu_hours", 8.0),
		"max_tokens":     getBudget("max_tokens", int64(2000000)),
	}
	text := tmpl
	for k, v := range repl {
		text = strings.ReplaceAll(text, "{{"+k+"}}", v)
	}
	return text, nil
}

// ValidateAutoResearchSpec is auto_research.validate_spec(payload).
func ValidateAutoResearchSpec(payload *obj) (*obj, error) {
	if payload == nil {
		return nil, errf("spec payload must be an object")
	}
	errors := []any{}
	warnings := []any{}

	metric := strings.TrimSpace(str(payload.Value("metric")))
	if metric == "" {
		errors = append(errors, "metric is required")
	}
	direction, err := arNormalizeDirection(payload.Value("direction"))
	if err != nil {
		errors = append(errors, err.Error())
		direction = "higher_is_better"
	}
	evalCmd := strings.TrimSpace(str(payload.Value("eval_command")))
	if evalCmd == "" {
		errors = append(errors, "eval_command is required")
	}
	var targetScore any = nil
	if payload.Has("target_score") {
		if ts, has, err := arOptNumber(payload.Value("target_score"), "target_score"); err != nil {
			errors = append(errors, err.Error())
		} else if has {
			targetScore = ts
		}
	}

	readonlyClean := []string{}
	if !payload.Has("readonly_paths") || payload.Value("readonly_paths") == nil {
		warnings = append(warnings, "readonly_paths is empty; lock evaluation scripts and held-out data to prevent reward hacking")
	} else if list, ok := payload.Value("readonly_paths").([]any); !ok {
		errors = append(errors, "readonly_paths must be a list of relative paths")
	} else {
		for _, item := range list {
			cp, err := arCleanRelPath(item, "readonly_paths")
			if err != nil {
				errors = append(errors, err.Error())
			} else {
				readonlyClean = append(readonlyClean, cp)
			}
		}
	}

	editableClean := []string{}
	if payload.Has("editable_paths") && payload.Value("editable_paths") != nil {
		if list, ok := payload.Value("editable_paths").([]any); !ok {
			errors = append(errors, "editable_paths must be a list of relative paths")
		} else {
			for _, item := range list {
				cp, err := arCleanRelPath(item, "editable_paths")
				if err != nil {
					errors = append(errors, err.Error())
				} else {
					editableClean = append(editableClean, cp)
				}
			}
		}
	}

	for _, ed := range editableClean {
		for _, ro := range readonlyClean {
			if arPathMatches(ed, ro) || arPathMatches(ro, ed) {
				errors = append(errors, fmt.Sprintf("editable_paths (%s) overlaps readonly_paths (%s)", ed, ro))
			}
		}
	}

	normBudget := pyjson.NewObject()
	if !payload.Has("budget") || payload.Value("budget") == nil {
		warnings = append(warnings, "budget is omitted; specify max_rounds, max_gpu_hours, or max_tokens")
	} else if bObj, ok := payload.Value("budget").(*obj); !ok {
		errors = append(errors, "budget must be an object")
	} else {
		for _, key := range []string{"max_rounds", "max_gpu_hours", "max_tokens"} {
			if !bObj.Has(key) {
				continue
			}
			v, has, err := arOptNumber(bObj.Value(key), "budget."+key)
			if err != nil {
				errors = append(errors, err.Error())
			} else if has {
				if v <= 0 {
					errors = append(errors, "budget."+key+" must be > 0")
				} else if key == "max_rounds" || key == "max_tokens" {
					normBudget.Set(key, int64(v))
				} else {
					normBudget.Set(key, v)
				}
			}
		}
	}

	if payload.Has("rrsi_config") && payload.Value("rrsi_config") != nil {
		if _, err := configFromMapping(payload.Value("rrsi_config")); err != nil {
			errors = append(errors, "rrsi_config invalid: "+err.Error())
		}
	}

	return pyjson.NewObject(
		"ok", len(errors) == 0,
		"errors", errors,
		"warnings", warnings,
		"spec", pyjson.NewObject(
			"metric", metric,
			"direction", direction,
			"target_score", targetScore,
			"eval_command", evalCmd,
			"readonly_paths", strList(readonlyClean),
			"editable_paths", strList(editableClean),
			"budget", normBudget,
		),
	), nil
}

// CheckAutoResearchBudget evaluates hard round/GPU/token limits.
func CheckAutoResearchBudget(usageAny, budgetAny any) (*obj, error) {
	u, _ := usageAny.(*obj)
	b, _ := budgetAny.(*obj)
	if u == nil {
		u = pyjson.NewObject()
	}
	if b == nil {
		b = pyjson.NewObject()
	}
	exceeded := []any{}
	exceededStrs := []string{}

	maxRounds, hasMaxR, err := arOptNumber(b.Value("max_rounds"), "budget.max_rounds")
	if err != nil {
		return nil, err
	}
	curRound, hasCurR, err := arOptNumber(u.Value("round"), "usage.round")
	if err != nil {
		return nil, err
	}
	if !hasCurR {
		curRound, hasCurR, err = arOptNumber(u.Value("rounds_completed"), "usage.rounds_completed")
		if err != nil {
			return nil, err
		}
	}
	if hasMaxR && hasCurR && curRound >= maxRounds {
		msg := fmt.Sprintf("max_rounds reached (%d/%d)", int64(curRound), int64(maxRounds))
		exceeded = append(exceeded, msg)
		exceededStrs = append(exceededStrs, msg)
	}

	maxGPU, hasMaxGPU, err := arOptNumber(b.Value("max_gpu_hours"), "budget.max_gpu_hours")
	if err != nil {
		return nil, err
	}
	usedGPU, hasUsedGPU, err := arOptNumber(u.Value("elapsed_gpu_hours"), "usage.elapsed_gpu_hours")
	if err != nil {
		return nil, err
	}
	if hasMaxGPU && hasUsedGPU && usedGPU >= maxGPU {
		msg := fmt.Sprintf("max_gpu_hours reached (%.2f/%.2fh)", usedGPU, maxGPU)
		exceeded = append(exceeded, msg)
		exceededStrs = append(exceededStrs, msg)
	}

	maxToks, hasMaxToks, err := arOptNumber(b.Value("max_tokens"), "budget.max_tokens")
	if err != nil {
		return nil, err
	}
	usedToks, hasUsedToks, err := arOptNumber(u.Value("spent_tokens"), "usage.spent_tokens")
	if err != nil {
		return nil, err
	}
	if hasMaxToks && hasUsedToks && usedToks >= maxToks {
		msg := fmt.Sprintf("max_tokens reached (%d/%d)", int64(usedToks), int64(maxToks))
		exceeded = append(exceeded, msg)
		exceededStrs = append(exceededStrs, msg)
	}

	over := len(exceeded) > 0
	return pyjson.NewObject(
		"ok", !over,
		"budget_exceeded", over,
		"exceeded", exceeded,
		"escalate_human", over,
		"stop_reason", strings.Join(exceededStrs, "; "),
	), nil
}

// DecideAutoResearchRound runs one-step Auto-Research selection with
// higher_is_better / lower_is_better normalization, readonly-path & leakage
// redlines, and hard budget guards.
func DecideAutoResearchRound(payload *obj) (*obj, error) {
	if payload == nil {
		return nil, errf("decide payload must be an object")
	}
	direction, err := arNormalizeDirection(payload.Value("direction"))
	if err != nil {
		return nil, err
	}
	sign := 1.0
	if direction == "lower_is_better" {
		sign = -1.0
	}
	metric := strings.TrimSpace(str(or(payload.Value("metric"), "score")))
	if metric == "" {
		metric = "score"
	}
	targetVal, hasTarget, err := arOptNumber(payload.Value("target_score"), "target_score")
	if err != nil {
		return nil, err
	}

	// 1. Hard budget check
	usage := pyjson.NewObject()
	if uObj, ok := payload.Value("usage").(*obj); ok && uObj != nil {
		usage = copyObj(uObj)
	}
	if !usage.Has("round") && !usage.Has("rounds_completed") && payload.Has("round") {
		usage.Set("round", payload.Value("round"))
	}
	budgetStatus, err := CheckAutoResearchBudget(usage, payload.Value("budget"))
	if err != nil {
		return nil, err
	}

	// 2. Redline checks: readonly_paths & candidate diff ScanLeakage
	readonlyClean := []string{}
	if roList, ok := payload.Value("readonly_paths").([]any); ok {
		for _, item := range roList {
			cp, err := arCleanRelPath(item, "readonly_paths")
			if err != nil {
				return nil, err
			}
			readonlyClean = append(readonlyClean, cp)
		}
	}
	var leakPatterns []any
	if lp, ok := payload.Value("leakage_patterns").([]any); ok {
		leakPatterns = lp
	}

	redlines := []any{}
	extraGuards := map[string][]any{}
	for _, raw := range asList(payload.Value("candidates")) {
		cand, ok := raw.(*obj)
		if !ok {
			continue
		}
		variant := strings.TrimSpace(str(cand.Value("variant")))
		if variant == "" {
			continue
		}
		if cfList, ok := cand.Value("changed_files").([]any); ok && len(readonlyClean) > 0 {
			for _, f := range cfList {
				cf, err := arCleanRelPath(f, "changed_files")
				if err != nil {
					return nil, err
				}
				for _, ro := range readonlyClean {
					if arPathMatches(cf, ro) {
						msg := fmt.Sprintf("readonly path modified: %s (protected by %s)", cf, ro)
						extraGuards[variant] = append(extraGuards[variant], msg)
						redlines = append(redlines, variant+": "+msg)
					}
				}
			}
		}
		diffText := str(cand.Value("diff"))
		if strings.TrimSpace(diffText) != "" {
			findings, err := ScanLeakage(diffText, leakPatterns)
			if err != nil {
				return nil, err
			}
			for _, f := range findings {
				fo, _ := f.(*obj)
				pat := ""
				match := ""
				if fo != nil {
					pat = str(fo.Value("pattern"))
					match = str(fo.Value("match"))
				}
				msg := fmt.Sprintf("leakage detected (%s): %s", pat, match)
				extraGuards[variant] = append(extraGuards[variant], msg)
				redlines = append(redlines, variant+": "+msg)
			}
		}
	}

	// 3. Transform payload into RRSI higher-is-better coordinates
	incObj, ok := payload.Value("incumbent").(*obj)
	if !ok || incObj == nil {
		return nil, errf("incumbent must be an object")
	}
	incScore, err := rrsiNumber(incObj.Value("score"), "incumbent.score")
	if err != nil {
		return nil, err
	}
	incCost, err := rrsiNumber(get(incObj, "cost", int64(0)), "incumbent.cost")
	if err != nil {
		return nil, err
	}
	sStarRaw := incScore
	if payload.Has("s_star") && payload.Value("s_star") != nil {
		sStarRaw, err = rrsiNumber(payload.Value("s_star"), "s_star")
		if err != nil {
			return nil, err
		}
	}

	mergedGuards := pyjson.NewObject()
	if gIn, ok := payload.Value("guards").(*obj); ok && gIn != nil {
		for _, k := range gIn.Keys() {
			v := gIn.Value(k)
			if list, ok := v.([]any); ok {
				mergedGuards.Set(k, append([]any{}, list...))
			} else if pyjson.Truthy(v) {
				mergedGuards.Set(k, []any{v})
			}
		}
	}
	for variant, vg := range extraGuards {
		existing := []any{}
		if cur, ok := mergedGuards.Value(variant).([]any); ok {
			existing = append(existing, cur...)
		}
		mergedGuards.Set(variant, append(existing, vg...))
	}

	rawScores := map[string]any{}
	normCandidates := []any{}
	for _, raw := range asList(payload.Value("candidates")) {
		cand, ok := raw.(*obj)
		if !ok {
			return nil, errf("candidates must be objects")
		}
		c := copyObj(cand)
		variant := strings.TrimSpace(str(c.Value("variant")))
		if len(asList(c.Value("edits"))) == 0 {
			hyp := strings.TrimSpace(str(or(c.Value("hypothesis"), "Experiment candidate "+variant)))
			comp := strings.TrimSpace(str(or(c.Value("component"), "config")))
			c.Set("edits", []any{pyjson.NewObject("component", comp, "hypothesis", hyp)})
		}
		if c.Has("score") && c.Value("score") != nil {
			scF, err := rrsiNumber(c.Value("score"), "candidates["+variant+"].score")
			if err != nil {
				return nil, err
			}
			rawScores[variant] = scF
			c.Set("score", sign*scF)
		} else {
			rawScores[variant] = nil
		}
		normCandidates = append(normCandidates, c)
	}

	cfgIn := payload.Value("config")
	if cfgIn == nil {
		cfgIn = payload.Value("rrsi_config")
	}
	rrsiPayload := pyjson.NewObject(
		"round", get(payload, "round", int64(0)),
		"incumbent", pyjson.NewObject("score", sign*incScore, "cost", incCost),
		"s_star", sign*sStarRaw,
		"accepted_counts", or(payload.Value("accepted_counts"), pyjson.NewObject()),
		"config", or(cfgIn, pyjson.NewObject()),
		"guards", mergedGuards,
		"candidates", normCandidates,
	)
	res, err := ValidateRound(rrsiPayload)
	if err != nil {
		return nil, err
	}

	winner := res.Value("winner")
	winnerStr := strings.TrimSpace(str(winner))
	var winnerScore any = nil
	decisions := []any{}
	for _, rawD := range asList(res.Value("decisions")) {
		dObj, ok := rawD.(*obj)
		if !ok {
			continue
		}
		item := copyObj(dObj)
		v := strings.TrimSpace(str(item.Value("variant")))
		if rs, ok := rawScores[v]; ok {
			item.Set("score", rs)
		}
		if winnerStr != "" && v == winnerStr {
			winnerScore = rawScores[v]
		}
		decisions = append(decisions, item)
	}

	targetReached := false
	if hasTarget {
		if ws, ok := winnerScore.(float64); ok {
			if direction == "lower_is_better" {
				targetReached = ws <= targetVal
			} else {
				targetReached = ws >= targetVal
			}
		}
	}

	redlineTriggered := len(redlines) > 0
	budgetExceeded := pyjson.Truthy(budgetStatus.Value("budget_exceeded"))
	var verdict, nextAction string
	var escalate bool
	commit := res.Value("commit")

	switch {
	case budgetExceeded:
		verdict = "escalate"
		nextAction = "stop_budget"
		escalate = true
		winner = nil
		winnerScore = nil
		commit = nil
	case redlineTriggered:
		verdict = "escalate"
		nextAction = "escalate_redline"
		escalate = true
		if winnerStr == "" {
			commit = nil
		}
	case targetReached:
		verdict = "keep"
		nextAction = "notify_target_reached"
		escalate = true
	case winner != nil && winnerStr != "":
		verdict = "keep"
		nextAction = "continue"
		escalate = false
	default:
		verdict = "discard"
		nextAction = "continue"
		escalate = false
		commit = nil
	}

	var targetOut any = nil
	if hasTarget {
		targetOut = targetVal
	}
	return pyjson.NewObject(
		"metric", metric,
		"direction", direction,
		"incumbent_score", incScore,
		"s_star", sStarRaw,
		"target_score", targetOut,
		"target_reached", targetReached,
		"verdict", verdict,
		"next_action", nextAction,
		"escalate_human", escalate,
		"winner", winner,
		"winner_score", winnerScore,
		"commit", commit,
		"redline_triggered", redlineTriggered,
		"redlines", redlines,
		"budget_status", budgetStatus,
		"decisions", decisions,
		"config", res.Value("config"),
	), nil
}
