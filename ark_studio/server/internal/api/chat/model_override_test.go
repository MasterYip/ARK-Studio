// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"errors"
	"strings"
	"testing"

	"arkstudio/go/internal/api"
	"arkstudio/go/internal/compat/pyjson"
)

func TestApplyModelOverrideAndSharedKeyGuard(t *testing.T) {
	// 1. Personal key allows any valid model and shallow-copies without mutating original config.
	personalCfg := pyjson.NewObject(
		"api_key", "sk-personal",
		"base_url", "https://api.openai.com/v1",
		"model", "gpt-4o",
		"models", []any{"gpt-4o", "gpt-4o-mini"},
		"sources", pyjson.NewObject("api_key", "personal"),
	)
	over, err := applyModelOverride(personalCfg, " o3-mini ")
	if err != nil {
		t.Fatalf("personal override failed: %v", err)
	}
	if pyjson.Str(over.Value("model")) != "o3-mini" || pyjson.Str(over.Value(requestedModelKey)) != "o3-mini" {
		t.Fatalf("override config unexpected: %v", over)
	}
	if pyjson.Str(personalCfg.Value("model")) != "gpt-4o" || personalCfg.Has(requestedModelKey) {
		t.Fatalf("original config must not be mutated")
	}

	// assistantMeta records model when requestedModelKey is present, omits when absent.
	metaWith, err := assistantMeta(pyjson.NewObject(), over)
	if err != nil {
		t.Fatalf("assistantMeta with override: %v", err)
	}
	if pyjson.Str(metaWith.Value("model")) != "o3-mini" {
		t.Fatalf("assistantMeta.model=%q, want o3-mini", pyjson.Str(metaWith.Value("model")))
	}
	metaWithout, err := assistantMeta(pyjson.NewObject(), personalCfg)
	if err != nil {
		t.Fatalf("assistantMeta without override: %v", err)
	}
	if metaWithout.Has("model") {
		t.Fatalf("assistantMeta must omit model when no per-turn override was applied")
	}

	// 2. Shared key (global/project) with non-empty models enforces allowlist (default + models).
	sharedCfg := pyjson.NewObject(
		"api_key", "sk-shared",
		"base_url", "https://api.deepseek.com/v1",
		"model", "deepseek-chat",
		"models", []any{"deepseek-chat", "deepseek-reasoner"},
		"sources", pyjson.NewObject("api_key", "global"),
	)
	if okCfg, err := applyModelOverride(sharedCfg, "deepseek-reasoner"); err != nil || pyjson.Str(okCfg.Value("model")) != "deepseek-reasoner" {
		t.Fatalf("listed model on shared key must succeed: %v %v", okCfg, err)
	}
	_, err = applyModelOverride(sharedCfg, "expensive-unlisted-model")
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Status != 400 || ae.Code != "MODEL_NOT_ALLOWED" {
		t.Fatalf("unlisted model on shared key = %v, want 400 MODEL_NOT_ALLOWED", err)
	}

	// 3. Invalid model inputs -> 400 INVALID_MODEL.
	for _, bad := range []any{123, "has space", "bad\nline", strings.Repeat("m", 121)} {
		_, err := applyModelOverride(personalCfg, bad)
		var badErr *api.Error
		if !errors.As(err, &badErr) || badErr.Status != 400 || badErr.Code != "INVALID_MODEL" {
			t.Errorf("bad model %#v -> %v, want 400 INVALID_MODEL", bad, err)
		}
	}

	// 4. Empty string or nil keeps default config untouched.
	for _, noop := range []any{nil, "", "   "} {
		same, err := applyModelOverride(personalCfg, noop)
		if err != nil || same != personalCfg {
			t.Errorf("noop model %#v -> %v, %v", noop, same, err)
		}
	}
}
