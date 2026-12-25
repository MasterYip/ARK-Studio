// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessionstart"
)

func TestGoalAncestryInjectedInPreambleReminderAndHandoff(t *testing.T) {
	m := &Manager{}
	h := &Hooks{
		CoreRules:        func(string, string) string { return "C1. Check context first." },
		CoreRulesVersion: func(string, string) string { return "r-test" },
	}
	anc := &sessionstart.Ancestry{
		Project: "ARK_Develop",
		Chain: []sessionstart.AncestryNode{
			{UID: "TP-0009", Type: "topic", Title: "产品演进"},
			{UID: "T-0758", Type: "task", Title: "Wave 1 计划"},
			{UID: "T-0760", Type: "task", Title: "目标血统注入"},
		},
		Decisions: []sessionstart.AncestryDecision{
			{UID: "D-0647", Title: "先批 Wave 1"},
		},
		Summary: "ARK_Develop > TP-0009 产品演进 > T-0758 Wave 1 计划 > T-0760 目标血统注入 | Decisions: D-0647 先批 Wave 1",
	}
	st := &sessionstart.Start{
		Mode:     sessionstart.ModeContinue,
		Title:    "T-0760 目标血统注入",
		Summary:  "continue T-0760",
		Text:     "Start: continue T-0760.\nGoal ancestry: " + anc.Summary,
		Task:     "T-0760",
		Ancestry: anc,
	}

	s := &Session{
		ID: "s_ancestry_test",
		Meta: pyjson.NewObject(
			"access_mode", "full_access",
			"platform", "claude",
			"model", "opus",
			"start", startObject(st),
		),
	}
	proj := pyjson.NewObject("id", "prj_test", "name", "ARK_Develop")
	env := []string{"ARKT=test-token"}

	// 1. Initial sessionPreamble carries Goal ancestry AND atomic checkout guidance.
	preamble := m.sessionPreamble(h, s, pyjson.NewObject("id", "claude"), proj, env, "owner", st)
	if !strings.Contains(preamble, "- Goal ancestry: "+anc.Summary) {
		t.Fatalf("sessionPreamble missing Goal ancestry:\n%s", preamble)
	}
	if !strings.Contains(preamble, "/api/agent/v1/units/<uid>/checkout") {
		t.Fatalf("sessionPreamble missing checkout guidance:\n%s", preamble)
	}

	// 2. rulesReminder (compaction / subsequent turns on Antigravity/Gemini/DSH) keeps Goal ancestry.
	reminder := m.rulesReminder(h, s, pyjson.NewObject("id", PlatformAntigravity), proj, "owner")
	if !strings.Contains(reminder, "- Goal ancestry: "+anc.Summary) {
		t.Fatalf("rulesReminder missing Goal ancestry:\n%s", reminder)
	}

	// 3. handoffRulesAnchor (harness switch / fresh-thread handoff) keeps Goal ancestry.
	handoff := m.handoffRulesAnchor(h, s, pyjson.NewObject("id", "claude"), proj, "owner")
	if !strings.Contains(handoff, "- Goal ancestry: "+anc.Summary) {
		t.Fatalf("handoffRulesAnchor missing Goal ancestry:\n%s", handoff)
	}
}
