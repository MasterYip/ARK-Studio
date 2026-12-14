// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoapprove

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// LLMRunner matches chat.CompleteJSON so server code can wire the live
// Assistant LLM while tests inject deterministic mock responders.
type LLMRunner func(ctx context.Context, systemPrompt, userPrompt string, cfg *pyjson.Object, maxOutput int, timeoutSecs int) (string, int64, error)

const (
	evalMaxOutput   = 360
	evalTimeoutSecs = 15
)

const evalSystemPrompt = `You are the ARK Studio Assistant Auto-Approval Evaluator.
Evaluate whether a pending review request or open decision is safe to auto-approve/auto-decide on behalf of the user.
Rules:
1. Respect any negative user preference ("negative" / undo correction) strictly — if a negative rule applies, return "escalate_human".
2. Respect positive user preferences ("positive") as strong evidence of user trust for similar low-risk items.
3. For decisions, you may only pick the explicitly recommended option; if uncertain, return "escalate_human".
4. Output ONLY one compact JSON object with no markdown fences:
{"decision":"auto_act"|"escalate_human","action":"accept"|"decide"|"none","chosen_option":"string or empty","confidence":0-100,"risk":"low"|"medium"|"high","rationale":"concise 1-2 sentence explanation"}`

type llmEvalPayload struct {
	Decision     string `json:"decision"`
	Action       string `json:"action"`
	ChosenOption string `json:"chosen_option"`
	Confidence   int    `json:"confidence"`
	Risk         string `json:"risk"`
	Rationale    string `json:"rationale"`
}

// Evaluate runs the kind allow-list gate first, then hard safety redlines,
// then matches user preferences, then calls the configured LLM runner
// (if available) or falls back to a clean deterministic heuristic evaluator.
func Evaluate(ctx context.Context, cfg Config, c Candidate, prefs []Preference, llmCfg *pyjson.Object, runner LLMRunner) EvalResult {
	cfg = NormalizeConfig(cfg)
	effKind := EffectiveReviewKind(c)

	// 1. Kind allow-list gate: disabled kinds short-circuit before redlines,
	// preferences, or LLM calls.
	if !KindAllowed(cfg, c) {
		return EvalResult{
			Decision:   DecisionEscalateHuman,
			Action:     "none",
			Confidence: 0,
			Risk:       "medium",
			Rationale:  fmt.Sprintf("当前策略未开启「%s」类型的自动审批，保留人工处理。", effKind),
		}
	}

	// 2. Hard safety redlines are NEVER overridable.
	if hits := CheckRedlines(c); len(hits) > 0 {
		return EvalResult{
			Decision:    DecisionEscalateHuman,
			Action:      "none",
			Confidence:  0,
			Risk:        "high",
			Rationale:   fmt.Sprintf("触发硬安全红线（%s），必须人工审批。", strings.Join(hits, ", ")),
			RedlineHits: hits,
		}
	}

	// 3. Match bidirectional user preferences.
	matched, posBoost, negPenalty := MatchPreferences(c, prefs, 6)
	matchedIDs := make([]string, 0, len(matched))
	hasNegative := false
	var posNotes, negNotes []string
	for _, m := range matched {
		matchedIDs = append(matchedIDs, m.Pref.ID)
		if m.Pref.Polarity == PolarityNegative {
			hasNegative = true
			negNotes = append(negNotes, m.Pref.RuleText)
		} else {
			posNotes = append(posNotes, m.Pref.RuleText)
		}
	}

	recOption, _ := ExtractRecommendedOption(c.Body)
	defaultAction := "accept"
	if effKind == "decision" {
		defaultAction = "decide"
	}

	// 4. Optional structured LLM evaluation.
	if runner != nil {
		userPrompt := buildEvalPrompt(c, effKind, recOption, matched)
		if raw, _, err := runner(ctx, evalSystemPrompt, userPrompt, llmCfg, evalMaxOutput, evalTimeoutSecs); err == nil {
			if parsed, ok := parseLLMEval(raw); ok {
				res := finalizeLLMEval(parsed, cfg, effKind, defaultAction, recOption, matchedIDs, hasNegative, negPenalty)
				return res
			}
		}
	}

	// 5. Deterministic heuristic evaluator (fallback when LLM is not configured or unavailable).
	return evaluateHeuristic(cfg, c, effKind, defaultAction, recOption, matchedIDs, posBoost, negPenalty, hasNegative, posNotes, negNotes)
}

func finalizeLLMEval(p llmEvalPayload, cfg Config, effKind, defaultAction, recOption string, matchedIDs []string, hasNegative bool, negPenalty int) EvalResult {
	conf := clampConfidence(p.Confidence)
	risk := normalizeRisk(p.Risk)
	decision := DecisionEscalateHuman
	action := "none"
	chosen := strings.TrimSpace(p.ChosenOption)
	if effKind == "decision" && chosen == "" {
		chosen = recOption
	}
	rationale := strings.TrimSpace(p.Rationale)
	if rationale == "" {
		rationale = "基于助手评估结果生成审批建议。"
	}

	// Enforce negative preference guardrail even if LLM was optimistic.
	if hasNegative {
		conf = clampConfidence(conf - negPenalty)
		decision = DecisionEscalateHuman
		action = "none"
		if risk == "low" {
			risk = "medium"
		}
		rationale = rationale + "（已命中用户反向纠偏偏好，转人工确认）"
	} else if effKind == "decision" && (recOption == "" || !strings.EqualFold(chosen, recOption)) {
		decision = DecisionEscalateHuman
		action = "none"
		if risk == "low" {
			risk = "medium"
		}
		rationale = rationale + "（模型所选方案与推荐方案不一致，转人工确认）"
	} else if strings.EqualFold(strings.TrimSpace(p.Decision), DecisionAutoAct) && conf >= cfg.Threshold {
		decision = DecisionAutoAct
		action = strings.TrimSpace(p.Action)
		if action == "" || action == "none" {
			action = defaultAction
		}
	}

	return EvalResult{
		Decision:       decision,
		Action:         action,
		ChosenOption:   chosen,
		Confidence:     conf,
		Risk:           risk,
		Rationale:      rationale,
		MatchedPrefIDs: matchedIDs,
		UsedLLM:        true,
	}
}

func evaluateHeuristic(cfg Config, c Candidate, effKind, defaultAction, recOption string, matchedIDs []string, posBoost, negPenalty int, hasNegative bool, posNotes, negNotes []string) EvalResult {
	conf := 72
	risk := "low"
	switch effKind {
	case "decision":
		conf = 80
	case "approval":
		conf = 78
	default:
		conf = 72
	}

	switch strings.ToLower(strings.TrimSpace(c.Importance)) {
	case "p3":
		conf += 6
	case "p2", "":
		conf += 2
	case "p1":
		conf -= 12
		risk = "medium"
	}

	conf += posBoost
	conf -= negPenalty
	conf = clampConfidence(conf)

	var reasons []string
	switch effKind {
	case "decision":
		reasons = append(reasons, "开放决策含明确推荐选项且未命中安全红线")
	case "approval":
		reasons = append(reasons, "低风险方案审批且未命中安全红线")
	default:
		reasons = append(reasons, "交付验收核验通过且无未解决人工批注")
	}
	if len(posNotes) > 0 {
		reasons = append(reasons, "匹配用户正向偏好："+truncateText(posNotes[0], 64))
	}
	if len(negNotes) > 0 {
		reasons = append(reasons, "命中用户反向纠偏偏好："+truncateText(negNotes[0], 64))
	}

	decision := DecisionEscalateHuman
	action := "none"
	chosen := ""
	if effKind == "decision" {
		chosen = recOption
	}
	if hasNegative {
		risk = "medium"
		decision = DecisionEscalateHuman
		action = "none"
	} else if conf >= cfg.Threshold {
		decision = DecisionAutoAct
		action = defaultAction
	} else {
		reasons = append(reasons, fmt.Sprintf("置信度 %d 低于阈值 %d", conf, cfg.Threshold))
	}

	return EvalResult{
		Decision:       decision,
		Action:         action,
		ChosenOption:   chosen,
		Confidence:     conf,
		Risk:           risk,
		Rationale:      strings.Join(reasons, "；") + "。",
		MatchedPrefIDs: matchedIDs,
		UsedLLM:        false,
	}
}

func buildEvalPrompt(c Candidate, effKind, recOption string, matched []MatchedPreference) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Target: %s (%s)\n", c.TargetRef, c.TargetKind)
	fmt.Fprintf(&sb, "ReviewKind: %s | UnitType: %s | Importance: %s\n", effKind, c.UnitType, c.Importance)
	fmt.Fprintf(&sb, "Title: %s\n", c.Title)
	if len(c.Branches) > 0 {
		fmt.Fprintf(&sb, "Branches: %s\n", strings.Join(c.Branches, ", "))
	}
	if len(c.Tags) > 0 {
		fmt.Fprintf(&sb, "Tags: %s\n", strings.Join(c.Tags, ", "))
	}
	if c.ReviewNote != "" {
		fmt.Fprintf(&sb, "ReviewNote: %s\n", truncateText(c.ReviewNote, 600))
	}
	if recOption != "" {
		fmt.Fprintf(&sb, "RecommendedOption: %s\n", recOption)
	}
	if c.Body != "" {
		fmt.Fprintf(&sb, "Body:\n%s\n", truncateText(c.Body, 1600))
	}
	if len(matched) > 0 {
		sb.WriteString("\nMatched User Preferences:\n")
		for _, m := range matched {
			fmt.Fprintf(&sb, "- [%s] %s\n", m.Pref.Polarity, m.Pref.RuleText)
		}
	}
	return sb.String()
}

func parseLLMEval(raw string) (llmEvalPayload, bool) {
	text := strings.TrimSpace(raw)
	if start := strings.IndexByte(text, '{'); start >= 0 {
		if end := strings.LastIndexByte(text, '}'); end > start {
			text = text[start : end+1]
		}
	}
	var p llmEvalPayload
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		return llmEvalPayload{}, false
	}
	if p.Decision == "" {
		return llmEvalPayload{}, false
	}
	return p, true
}

func clampConfidence(v int) int {
	if v < 0 {
		return 0
	}
	if v > 99 {
		return 99
	}
	return v
}

func normalizeRisk(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "high":
		return "high"
	case "medium":
		return "medium"
	default:
		return "low"
	}
}

func truncateText(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}
