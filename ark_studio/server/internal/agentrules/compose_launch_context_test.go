// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package agentrules

import (
	"strings"
	"testing"
)

func TestComposeForSessionArkLaunchedTrimsExternalBoilerplate(t *testing.T) {
	cat, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	full := cat.Compose(Settings{}, Settings{})
	slim := cat.ComposeForSession(Settings{}, Settings{}, ComposeOptions{LaunchContext: "ark_launched"})

	fullText := strings.Join(full.Lines.EN, "\n")
	slimText := strings.Join(slim.Lines.EN, "\n")
	if len(slimText) >= len(fullText) {
		t.Fatalf("ark_launched rules should be shorter than full rules (slim=%d, full=%d)", len(slimText), len(fullText))
	}
	if !strings.Contains(slimText, "working-mode-core.md") {
		t.Fatalf("ark_launched rules should reference working-mode-core.md")
	}
	if !strings.Contains(slimText, "ARK_WAKE=ark") {
		t.Fatalf("ark_launched rules should keep ARK_WAKE=ark guidance")
	}
	if slim.Version != full.Version {
		t.Fatalf("ark_launched rules must preserve canonical version hash (got %q want %q)", slim.Version, full.Version)
	}
	for _, mustKeep := range []string{"C1.", "C2.", "C5.", "C7.", "C8.", "C10.", "C12."} {
		if !strings.Contains(slimText, mustKeep) {
			t.Fatalf("ark_launched rules dropped core rule %s", mustKeep)
		}
	}
}
