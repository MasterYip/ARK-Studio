// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestPluginConfigPrefsValidateAndLenient(t *testing.T) {
	input := pyjson.NewObject(
		"sticky-notes", pyjson.NewObject(
			"refreshIntervalSec", int64(300),
			"defaultColor", "amber",
			"maxDesktopCols", int64(3),
			"droppedNull", nil,
		),
		"git-graph", pyjson.NewObject(
			"defaultCommitLimit", int64(200),
			"showRemoteBranches", false,
			"opacity", 0.75,
		),
		"empty-plugin", pyjson.NewObject(),
		"cleared-plugin", nil,
	)
	got, err := PluginConfigPrefs(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Len() != 2 || got.Has("empty-plugin") || got.Has("cleared-plugin") {
		t.Fatalf("expected empty/null plugin entries dropped, got %s", pyjson.Dumps(got))
	}
	sn, _ := got.Value("sticky-notes").(*pyjson.Object)
	if sn == nil || sn.Value("refreshIntervalSec") != int64(300) || sn.Value("defaultColor") != "amber" || sn.Has("droppedNull") {
		t.Fatalf("unexpected sticky-notes entry: %s", pyjson.Dumps(got))
	}
	gg, _ := got.Value("git-graph").(*pyjson.Object)
	if gg == nil || gg.Value("showRemoteBranches") != false || gg.Value("opacity") != 0.75 {
		t.Fatalf("unexpected git-graph entry: %s", pyjson.Dumps(got))
	}

	// Explicit empty object is kept to record "all defaults" across devices.
	empty, err := PluginConfigPrefs(pyjson.NewObject())
	if err != nil || empty.Len() != 0 {
		t.Fatalf("expected empty object preserved, got %v %v", empty, err)
	}

	// Reject invalid shapes, ids, keys, non-scalars, NaN/Inf, control chars, over-long strings.
	badCases := []struct {
		name string
		val  any
	}{
		{"not-object", "bad"},
		{"bad-plugin-id", pyjson.NewObject("Bad_ID", pyjson.NewObject("a", true))},
		{"short-plugin-id", pyjson.NewObject("ab", pyjson.NewObject("a", true))},
		{"bad-key", pyjson.NewObject("sticky-notes", pyjson.NewObject("bad key!", true))},
		{"nested-object", pyjson.NewObject("sticky-notes", pyjson.NewObject("nested", pyjson.NewObject("x", 1)))},
		{"array-val", pyjson.NewObject("sticky-notes", pyjson.NewObject("list", []any{"a"}))},
		{"nan", pyjson.NewObject("sticky-notes", pyjson.NewObject("num", math.NaN()))},
		{"inf", pyjson.NewObject("sticky-notes", pyjson.NewObject("num", math.Inf(1)))},
		{"ctrl-char", pyjson.NewObject("sticky-notes", pyjson.NewObject("txt", "a\x00b"))},
		{"long-str", pyjson.NewObject("sticky-notes", pyjson.NewObject("txt", strings.Repeat("a", maxPluginConfigStrLen+1)))},
		{"not-object-entry", pyjson.NewObject("sticky-notes", true)},
	}
	for _, tc := range badCases {
		if _, err := PluginConfigPrefs(tc.val); err == nil {
			t.Fatalf("expected error for %s", tc.name)
		}
	}

	// Plugin count cap.
	tooMany := pyjson.NewObject()
	for i := 0; i <= maxPluginConfigs; i++ {
		tooMany.Set(fmt.Sprintf("plugin-%03d", i), pyjson.NewObject("k", true))
	}
	if _, err := PluginConfigPrefs(tooMany); err == nil {
		t.Fatalf("expected error exceeding maxPluginConfigs")
	}

	// Byte size cap.
	huge := pyjson.NewObject()
	bigVal := strings.Repeat("x", maxPluginConfigStrLen)
	for i := 0; i < 40; i++ {
		huge.Set(fmt.Sprintf("plugin-%02d", i), pyjson.NewObject("big", bigVal))
	}
	if _, err := PluginConfigPrefs(huge); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size cap error, got %v", err)
	}

	// Lenient read cleans bad entries and returns nil when all invalid or non-object.
	if PluginConfigPrefsLenient("nope") != nil {
		t.Fatalf("expected nil for non-object")
	}
	if PluginConfigPrefsLenient(pyjson.NewObject("BAD", pyjson.NewObject("a", 1))) != nil {
		t.Fatalf("expected nil when all entries invalid")
	}
	if v := PluginConfigPrefsLenient(pyjson.NewObject()); v == nil || v.Len() != 0 {
		t.Fatalf("expected explicit empty object preserved on lenient read, got %v", v)
	}
	lenient := PluginConfigPrefsLenient(pyjson.NewObject(
		"sticky-notes", pyjson.NewObject("defaultColor", "mint", "nested", pyjson.NewObject("x", 1)),
		"INVALID!", pyjson.NewObject("a", true),
	))
	if lenient == nil || lenient.Len() != 1 {
		t.Fatalf("expected 1 valid plugin in lenient result, got %s", pyjson.Dumps(lenient))
	}
	lsn, _ := lenient.Value("sticky-notes").(*pyjson.Object)
	if lsn == nil || lsn.Len() != 1 || lsn.Value("defaultColor") != "mint" {
		t.Fatalf("unexpected lenient plugin values: %s", pyjson.Dumps(lenient))
	}

	// fallback-chain.chain allows pretty-printed multiline JSON up to 4096 runes,
	// while still rejecting control chars and keeping other plugins/keys at 1000 single-line.
	multiChain := "[\n\t{\"platform\": \"codex\", \"model\": \"gpt-6.3-astra\"}\r\n]"
	if _, err := PluginConfigPrefs(pyjson.NewObject("fallback-chain", pyjson.NewObject("chain", multiChain))); err != nil {
		t.Fatalf("expected multiline fallback-chain.chain accepted, got %v", err)
	}
	if _, err := PluginConfigPrefs(pyjson.NewObject("fallback-chain", pyjson.NewObject("chain", strings.Repeat("a", maxFallbackChainStrLen)))); err != nil {
		t.Fatalf("expected 4096-rune fallback-chain.chain accepted, got %v", err)
	}
	for _, tc := range []struct {
		name string
		val  any
	}{
		{"fb-chain-nul", pyjson.NewObject("fallback-chain", pyjson.NewObject("chain", "[\x00]"))},
		{"fb-chain-over-cap", pyjson.NewObject("fallback-chain", pyjson.NewObject("chain", strings.Repeat("a", maxFallbackChainStrLen+1)))},
		{"fb-other-key-newline", pyjson.NewObject("fallback-chain", pyjson.NewObject("resume_prompt", "line1\nline2"))},
		{"fb-other-key-over-1000", pyjson.NewObject("fallback-chain", pyjson.NewObject("resume_prompt", strings.Repeat("a", maxPluginConfigStrLen+1)))},
		{"other-plugin-newline", pyjson.NewObject("sticky-notes", pyjson.NewObject("chain", "[\n]"))},
	} {
		if _, err := PluginConfigPrefs(tc.val); err == nil {
			t.Fatalf("expected error for %s", tc.name)
		}
	}
}
