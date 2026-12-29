// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"reflect"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestAssistantTaskBudgetTiersAndDefaultUnlimited(t *testing.T) {
	t.Parallel()
	wantTiers := []string{"economy", "balanced", "high", "unlimited"}
	if got := AssistantTaskBudgetTiers(); !reflect.DeepEqual(got, wantTiers) {
		t.Fatalf("AssistantTaskBudgetTiers() = %v, want %v", got, wantTiers)
	}

	def := ResolveAssistantTaskBudget("")
	if def.Tier != "unlimited" || def.MaxOutput != 0 || def.TimeoutSecs != 60 || def.AnswerRunes != 10000 {
		t.Fatalf("unexpected default tier: %+v", def)
	}
	if unk := ResolveAssistantTaskBudget("unknown-tier"); unk != def {
		t.Fatalf("unknown tier should fall back to unlimited, got %+v", unk)
	}

	cases := []struct {
		tier        string
		maxOutput   int
		timeoutSecs int
		answerRunes int
	}{
		{"economy", 1500, 20, 3000},
		{"balanced", 4000, 30, 6000},
		{"high", 8000, 45, 8000},
		{"unlimited", 0, 60, 10000},
	}
	for _, tc := range cases {
		got := ResolveAssistantTaskBudget(tc.tier)
		if got.Tier != tc.tier || got.MaxOutput != tc.maxOutput || got.TimeoutSecs != tc.timeoutSecs || got.AnswerRunes != tc.answerRunes {
			t.Fatalf("tier %q = %+v, want max=%d timeout=%d runes=%d", tc.tier, got, tc.maxOutput, tc.timeoutSecs, tc.answerRunes)
		}
	}
}

func TestAssistantTaskBudgetPrefsValidationAndLenient(t *testing.T) {
	t.Parallel()
	obj, err := AssistantTaskBudgetPrefs(pyjson.NewObject("tier", "balanced"))
	if err != nil || obj.Value("tier") != "balanced" {
		t.Fatalf("object tier failed: obj=%v err=%v", obj, err)
	}
	objStr, err := AssistantTaskBudgetPrefs(" HIGH ")
	if err != nil || objStr.Value("tier") != "high" {
		t.Fatalf("string tier failed: obj=%v err=%v", objStr, err)
	}
	for _, bad := range []any{
		"",
		"turbo",
		123,
		pyjson.NewObject(),
		pyjson.NewObject("tier", "invalid"),
		pyjson.NewObject("tier", "economy", "extra", true),
	} {
		if _, err := AssistantTaskBudgetPrefs(bad); err == nil {
			t.Fatalf("expected error for invalid input %#v", bad)
		}
		if got := AssistantTaskBudgetPrefsLenient(bad); got != nil {
			t.Fatalf("expected nil lenient result for %#v, got %v", bad, got)
		}
	}

	if got := ResolveAssistantTaskBudgetFromPrefs(nil); got.Tier != "unlimited" {
		t.Fatalf("nil prefs should resolve unlimited, got %+v", got)
	}
	if got := ResolveAssistantTaskBudgetFromPrefs(pyjson.NewObject("assistant_task_budget", pyjson.NewObject("tier", "economy"))); got.Tier != "economy" {
		t.Fatalf("object prefs should resolve economy, got %+v", got)
	}
	if got := ResolveAssistantTaskBudgetFromPrefs(pyjson.NewObject("assistant_task_budget", "balanced")); got.Tier != "balanced" {
		t.Fatalf("string prefs should resolve balanced, got %+v", got)
	}
}
