// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// Built-in Assistant background-task budget tiers (T-1141 / D-0976).
// Stored at prefs.assistant_task_budget as {"tier": "..."}.
// Default is "unlimited" (max_output=0 omits max_output_tokens so reasoning
// models are never truncated mid-JSON).
const (
	AssistantTaskBudgetEconomy   = "economy"
	AssistantTaskBudgetBalanced  = "balanced"
	AssistantTaskBudgetHigh      = "high"
	AssistantTaskBudgetUnlimited = "unlimited"
)

// AssistantTaskBudgetSpec describes the resolved limits for a budget tier.
type AssistantTaskBudgetSpec struct {
	Tier        string `json:"tier"`
	MaxOutput   int    `json:"max_output"`   // 0 = unlimited (omit max_output_tokens)
	TimeoutSecs int    `json:"timeout_secs"` // HTTP & call timeout in seconds
	AnswerRunes int    `json:"answer_runes"` // trailing assistant reply runes sent
}

var assistantTaskBudgetSpecs = map[string]AssistantTaskBudgetSpec{
	AssistantTaskBudgetEconomy: {
		Tier:        AssistantTaskBudgetEconomy,
		MaxOutput:   1500,
		TimeoutSecs: 20,
		AnswerRunes: 3000,
	},
	AssistantTaskBudgetBalanced: {
		Tier:        AssistantTaskBudgetBalanced,
		MaxOutput:   4000,
		TimeoutSecs: 30,
		AnswerRunes: 6000,
	},
	AssistantTaskBudgetHigh: {
		Tier:        AssistantTaskBudgetHigh,
		MaxOutput:   8000,
		TimeoutSecs: 45,
		AnswerRunes: 8000,
	},
	AssistantTaskBudgetUnlimited: {
		Tier:        AssistantTaskBudgetUnlimited,
		MaxOutput:   0,
		TimeoutSecs: 60,
		AnswerRunes: 10000,
	},
}

// AssistantTaskBudgetTiers returns the supported tier names ordered from
// smallest budget to highest (default: unlimited).
func AssistantTaskBudgetTiers() []string {
	return []string{
		AssistantTaskBudgetEconomy,
		AssistantTaskBudgetBalanced,
		AssistantTaskBudgetHigh,
		AssistantTaskBudgetUnlimited,
	}
}

func normalizeAssistantTaskBudgetTier(raw string) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	if _, ok := assistantTaskBudgetSpecs[t]; ok {
		return t
	}
	return ""
}

// ResolveAssistantTaskBudget maps a tier name to its effective budget spec,
// defaulting to "unlimited" when empty or unrecognized.
func ResolveAssistantTaskBudget(tier string) AssistantTaskBudgetSpec {
	if norm := normalizeAssistantTaskBudgetTier(tier); norm != "" {
		return assistantTaskBudgetSpecs[norm]
	}
	return assistantTaskBudgetSpecs[AssistantTaskBudgetUnlimited]
}

// ResolveAssistantTaskBudgetFromPrefs reads prefs.assistant_task_budget (object
// {"tier": ...} or string tier) and returns the resolved spec, defaulting to
// "unlimited" when absent or invalid.
func ResolveAssistantTaskBudgetFromPrefs(prefs *pyjson.Object) AssistantTaskBudgetSpec {
	if prefs == nil {
		return assistantTaskBudgetSpecs[AssistantTaskBudgetUnlimited]
	}
	switch v := prefs.Value("assistant_task_budget").(type) {
	case string:
		return ResolveAssistantTaskBudget(v)
	case *pyjson.Object:
		if s, ok := v.Value("tier").(string); ok {
			return ResolveAssistantTaskBudget(s)
		}
	}
	return assistantTaskBudgetSpecs[AssistantTaskBudgetUnlimited]
}

// AssistantTaskBudgetPrefs validates prefs.assistant_task_budget for
// PATCH /api/me. It accepts either {"tier": "..."} or a tier string and
// normalizes to {"tier": "..."}.
func AssistantTaskBudgetPrefs(value any) (*pyjson.Object, error) {
	bad := func(msg string) (*pyjson.Object, error) {
		return nil, SyncPrefsError{"assistant_task_budget: " + msg}
	}
	var tierRaw string
	switch v := value.(type) {
	case string:
		tierRaw = v
	case *pyjson.Object:
		for _, k := range v.Keys() {
			if k != "tier" {
				return bad("unknown key " + k)
			}
		}
		s, ok := v.Value("tier").(string)
		if !ok {
			return bad("tier must be economy, balanced, high, or unlimited")
		}
		tierRaw = s
	default:
		return bad("must be an object with tier or a tier string")
	}
	tier := normalizeAssistantTaskBudgetTier(tierRaw)
	if tier == "" {
		return bad("tier must be economy, balanced, high, or unlimited")
	}
	return pyjson.NewObject("tier", tier), nil
}

// AssistantTaskBudgetPrefsLenient cleans a stored prefs.assistant_task_budget
// value, returning nil when absent or invalid.
func AssistantTaskBudgetPrefsLenient(value any) *pyjson.Object {
	out, err := AssistantTaskBudgetPrefs(value)
	if err != nil {
		return nil
	}
	return out
}
