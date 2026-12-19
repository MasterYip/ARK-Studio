// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"reflect"
	"testing"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
)

func TestProjectAssistantModelsNormalizeAndUpdate(t *testing.T) {
	// Empty / missing models must be omitted for backward compatibility & contract parity.
	normEmpty, err := NormalizeAssistant(pyjson.NewObject("base_url", "https://api.openai.com/v1"))
	if err != nil {
		t.Fatalf("NormalizeAssistant empty: %v", err)
	}
	if normEmpty.Has("models") {
		t.Fatalf("NormalizeAssistant must omit models when absent, got %v", normEmpty.Value("models"))
	}

	// Valid models saved via UpdateAssistant.
	updated, err := UpdateAssistant(pyjson.NewObject(), pyjson.NewObject(
		"base_url", "https://api.openai.com/v1",
		"model", "gpt-4o",
		"models", []any{" gpt-4o ", "gpt-4o-mini", "gpt-4o"},
	))
	if err != nil {
		t.Fatalf("UpdateAssistant set models: %v", err)
	}
	if got := assistcfg.ReadModels(updated.Value("models")); !reflect.DeepEqual(got, []string{"gpt-4o", "gpt-4o-mini"}) {
		t.Fatalf("updated models=%v", got)
	}

	// Omitting models in a subsequent PATCH preserves existing models.
	preserved, err := UpdateAssistant(updated, pyjson.NewObject("reasoning_effort", "low"))
	if err != nil {
		t.Fatalf("UpdateAssistant preserve models: %v", err)
	}
	if got := assistcfg.ReadModels(preserved.Value("models")); !reflect.DeepEqual(got, []string{"gpt-4o", "gpt-4o-mini"}) {
		t.Fatalf("preserved models=%v", got)
	}

	// Clearing via null or [] removes models and omits key.
	clearedNull, err := UpdateAssistant(preserved, pyjson.NewObject("models", nil))
	if err != nil {
		t.Fatalf("UpdateAssistant clear null: %v", err)
	}
	if clearedNull.Has("models") {
		t.Fatalf("null clear must omit models")
	}
	clearedEmpty, err := UpdateAssistant(preserved, pyjson.NewObject("models", []any{}))
	if err != nil {
		t.Fatalf("UpdateAssistant clear empty: %v", err)
	}
	if clearedEmpty.Has("models") {
		t.Fatalf("empty array clear must omit models")
	}

	// Invalid model name is rejected.
	if _, err := UpdateAssistant(pyjson.NewObject(), pyjson.NewObject("models", []any{"bad model name"})); err == nil {
		t.Fatalf("expected error for invalid model name with space")
	}
}
