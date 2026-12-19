// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package assistcfg

import (
	"fmt"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestCleanModelsValidation(t *testing.T) {
	got, err := CleanModels([]string{"  gpt-4o ", "deepseek-chat", "gpt-4o", "o3-mini"})
	if err != nil {
		t.Fatalf("CleanModels valid: %v", err)
	}
	want := []string{"gpt-4o", "deepseek-chat", "o3-mini"}
	if len(got) != len(want) {
		t.Fatalf("len=%d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d]=%q, want %q", i, got[i], want[i])
		}
	}

	if got, err := CleanModels(nil); err != nil || len(got) != 0 {
		t.Fatalf("CleanModels(nil) = %v, %v", got, err)
	}

	badCases := [][]string{
		{""},
		{"   "},
		{"has space"},
		{"has\ttab"},
		{"ctrl\x01char"},
		{strings.Repeat("a", MaxModelNameLen+1)},
	}
	for _, tc := range badCases {
		if _, err := CleanModels(tc); err == nil {
			t.Errorf("CleanModels(%q) succeeded, expected error", tc)
		}
	}

	tooMany := make([]string, MaxModelsCount+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("model-%03d", i)
	}
	if _, err := CleanModels(tooMany); err == nil {
		t.Fatalf("CleanModels(>100) succeeded, expected error")
	}
}

func TestModelsLoadSaveDescribeOmitWhenEmpty(t *testing.T) {
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())

	// Initially omitted when empty.
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load initial: %v", err)
	}
	if cfg.Has("models") {
		t.Fatalf("initial Load must omit models when empty, got %v", cfg.Value("models"))
	}
	layer, err := Describe()
	if err != nil {
		t.Fatalf("Describe initial: %v", err)
	}
	if layer.Values.Has("models") || layer.Sources["models"] != "" || len(layer.Models) != 0 {
		t.Fatalf("initial Describe must omit models when empty: %+v", layer)
	}

	// Save models list.
	if err := Save(pyjson.NewObject("models", []any{" deepseek-chat ", "deepseek-reasoner", "deepseek-chat"})); err != nil {
		t.Fatalf("Save models: %v", err)
	}
	cfg2, err := Load()
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	got := ReadModels(cfg2.Value("models"))
	if len(got) != 2 || got[0] != "deepseek-chat" || got[1] != "deepseek-reasoner" {
		t.Fatalf("loaded models=%v", got)
	}
	layer2, err := Describe()
	if err != nil {
		t.Fatalf("Describe after save: %v", err)
	}
	if layer2.Sources["models"] != "file" || len(layer2.Models) != 2 {
		t.Fatalf("Describe models unexpected: %+v", layer2)
	}

	// Omitting models in a subsequent Save preserves existing models.
	if err := Save(pyjson.NewObject("model", "deepseek-reasoner")); err != nil {
		t.Fatalf("Save without models: %v", err)
	}
	cfg3, err := Load()
	if err != nil {
		t.Fatalf("Load after preserve: %v", err)
	}
	if got3 := ReadModels(cfg3.Value("models")); len(got3) != 2 {
		t.Fatalf("models must be preserved when omitted, got %v", got3)
	}

	// Explicit null clears models and omits them again.
	if err := Save(pyjson.NewObject("models", nil)); err != nil {
		t.Fatalf("Save null models: %v", err)
	}
	cfg4, err := Load()
	if err != nil {
		t.Fatalf("Load after null clear: %v", err)
	}
	if cfg4.Has("models") {
		t.Fatalf("models must be omitted after null clear, got %v", cfg4.Value("models"))
	}

	// Empty array also clears models cleanly.
	if err := Save(pyjson.NewObject("models", []any{"m1"})); err != nil {
		t.Fatalf("Save m1: %v", err)
	}
	if err := Save(pyjson.NewObject("models", []any{})); err != nil {
		t.Fatalf("Save empty array: %v", err)
	}
	cfg5, err := Load()
	if err != nil {
		t.Fatalf("Load after empty clear: %v", err)
	}
	if cfg5.Has("models") {
		t.Fatalf("models must be omitted after empty clear, got %v", cfg5.Value("models"))
	}

	// Non-string item rejected.
	if err := Save(pyjson.NewObject("models", []any{123})); err == nil {
		t.Fatalf("expected error for non-string models item")
	}
}
