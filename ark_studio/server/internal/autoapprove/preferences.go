// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoapprove

import (
	"fmt"
	"sort"
	"strings"
)

// MatchedPreference pairs a matched Preference with its match score.
type MatchedPreference struct {
	Pref  Preference
	Score int
}

// MatchPreferences retrieves the Top-K enabled preferences matching candidate c,
// separating positive boost and negative correction penalty.
func MatchPreferences(c Candidate, prefs []Preference, topK int) ([]MatchedPreference, int, int) {
	if topK <= 0 {
		topK = 6
	}
	effKind := EffectiveReviewKind(c)
	cBranches := normSet(c.Branches)
	cTags := normSet(c.Tags)
	haystack := strings.ToLower(c.Title + " " + c.Body + " " + c.ReviewNote)

	var matches []MatchedPreference
	for _, p := range prefs {
		if !p.Enabled {
			continue
		}
		score := scorePreference(p, c.UnitType, effKind, cBranches, cTags, haystack)
		if score > 0 {
			matches = append(matches, MatchedPreference{Pref: p, Score: score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		if matches[i].Pref.Polarity != matches[j].Pref.Polarity {
			return matches[i].Pref.Polarity == PolarityNegative
		}
		return matches[i].Pref.UpdatedAt > matches[j].Pref.UpdatedAt
	})
	if len(matches) > topK {
		matches = matches[:topK]
	}

	posBoost := 0
	negPenalty := 0
	for _, m := range matches {
		if m.Pref.Polarity == PolarityNegative {
			negPenalty += 35
		} else {
			posBoost += 10
		}
	}
	if posBoost > 20 {
		posBoost = 20
	}
	if negPenalty > 70 {
		negPenalty = 70
	}
	return matches, posBoost, negPenalty
}

func scorePreference(p Preference, unitType, effKind string, cBranches, cTags map[string]bool, haystack string) int {
	m := p.Match
	hasStructured := m.UnitType != "" || m.ReviewKind != "" || len(m.Branches) > 0 || len(m.Tags) > 0
	score := 0

	if m.UnitType != "" {
		if !strings.EqualFold(m.UnitType, unitType) {
			return 0
		}
		score += 3
	}
	if m.ReviewKind != "" {
		wantKind := normalizeMatchKind(m.ReviewKind)
		if wantKind != effKind {
			return 0
		}
		score += 3
	}
	if len(m.Branches) > 0 {
		matched := false
		for _, want := range m.Branches {
			w := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(want, "branch:")))
			if w == "" {
				continue
			}
			for b := range cBranches {
				if b == w || strings.HasPrefix(b, w+"/") {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			return 0
		}
		score += 5
	}
	if len(m.Tags) > 0 {
		tagHits := 0
		for _, want := range m.Tags {
			w := strings.ToLower(strings.TrimSpace(want))
			if w != "" && cTags[w] {
				tagHits++
			}
		}
		if tagHits == 0 {
			return 0
		}
		score += tagHits * 4
	}

	if !hasStructured {
		// Keyword overlap fallback when a user wrote a free-text rule with no structured filters.
		tokens := extractRuleTokens(p.RuleText)
		hits := 0
		for _, tok := range tokens {
			if strings.Contains(haystack, tok) {
				hits++
			}
		}
		if hits > 0 {
			score += hits * 2
		}
	}
	return score
}

func normalizeMatchKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "decision", "decision_recommended":
		return "decision"
	case "approval", "approve", "plan", "plan_approval":
		return "approval"
	default:
		return "acceptance"
	}
}

func normSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		s := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(item, "branch:")))
		if s != "" {
			out[s] = true
		}
	}
	return out
}

func extractRuleTokens(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, field := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return r == ' ' || r == ',' || r == '，' || r == '。' || r == '、' || r == '(' || r == ')' || r == '（' || r == '）' || r == '/' || r == ':' || r == '：'
	}) {
		if len([]rune(field)) < 2 || seen[field] {
			continue
		}
		seen[field] = true
		out = append(out, field)
	}
	return out
}

// SuggestPreference deterministically extracts a clean, editable preference
// suggestion and structured match criteria from a candidate card.
func SuggestPreference(c Candidate) (string, PreferenceMatch) {
	effKind := EffectiveReviewKind(c)
	branches := cleanUnique(c.Branches)
	tags := filterSemanticTags(c.Tags)

	match := PreferenceMatch{
		UnitType:   strings.TrimSpace(c.UnitType),
		ReviewKind: effKind,
		Branches:   branches,
		Tags:       tags,
	}

	kindLabel := "交付验收"
	switch effKind {
	case "approval":
		kindLabel = "方案审批"
	case "decision":
		kindLabel = "有明确推荐项的决策"
	}

	var scopeParts []string
	if len(branches) > 0 {
		scopeParts = append(scopeParts, "研究线 "+strings.Join(branches, ", "))
	}
	if len(tags) > 0 {
		limit := len(tags)
		if limit > 3 {
			limit = 3
		}
		scopeParts = append(scopeParts, "标签 "+strings.Join(tags[:limit], ", "))
	}
	if len(scopeParts) == 0 && match.UnitType != "" {
		scopeParts = append(scopeParts, "类型 "+match.UnitType)
	}

	scope := "同类低风险事项"
	if len(scopeParts) > 0 {
		scope = strings.Join(scopeParts, " · ")
	}
	rule := fmt.Sprintf("对「%s」的%s（非 P0 且未触发安全红线）自动审批通过", scope, kindLabel)
	return rule, match
}

// BuildNegativeRule builds an automatic negative correction preference when a
// user undoes an auto-approved record.
func BuildNegativeRule(rec Record, reason string) (string, PreferenceMatch) {
	effKind := normalizeMatchKind(rec.ReviewKind)
	if strings.EqualFold(rec.TargetKind, "decision") || strings.EqualFold(rec.UnitType, "decision") {
		effKind = "decision"
	}
	match := PreferenceMatch{
		UnitType:   strings.TrimSpace(rec.UnitType),
		ReviewKind: effKind,
		Branches:   cleanUnique(rec.Branches),
		Tags:       filterSemanticTags(rec.Tags),
	}
	base := fmt.Sprintf("不要自动审批与 %s（%s）类似的事项，改为人工确认", rec.TargetRef, strings.TrimSpace(rec.Title))
	if r := strings.TrimSpace(reason); r != "" {
		base += "；原因：" + r
	}
	return base, match
}

func filterSemanticTags(tags []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		lower := strings.ToLower(tag)
		if strings.HasPrefix(lower, "needs:") ||
			strings.HasPrefix(lower, "type:") ||
			strings.HasPrefix(lower, "status:") ||
			strings.HasPrefix(lower, "importance:") ||
			strings.HasPrefix(lower, "branch:") ||
			strings.HasPrefix(lower, "auto-approve:") {
			continue
		}
		if !seen[lower] {
			seen[lower] = true
			out = append(out, tag)
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func cleanUnique(items []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range items {
		s := strings.TrimSpace(strings.TrimPrefix(raw, "branch:"))
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if !seen[key] {
			seen[key] = true
			out = append(out, s)
		}
	}
	return out
}
