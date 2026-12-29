// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestStickyNotesPrefsValidationAndLenient(t *testing.T) {
	t.Parallel()
	// Empty object preserved so unpinning everything syncs cleanly.
	empty, err := StickyNotesPrefs(pyjson.NewObject())
	if err != nil || empty == nil || empty.Len() != 0 {
		t.Fatalf("empty StickyNotesPrefs failed: %v %v", empty, err)
	}
	in := pyjson.NewObject(
		"prj_123", pyjson.NewObject(
			"version", int64(1),
			"items", []any{
				pyjson.NewObject(
					"uid", "F-0381", "kind", "unit", "title", "GA4", "type", "artifact",
					"status", "active", "excerpt", "summary", "color", "sky", "size", "2x1",
					"livingDoc", true, "pinnedAt", int64(100), "updatedAt", int64(200),
				),
				// Duplicate uid ignored; invalid color/size normalized safely.
				pyjson.NewObject("uid", "F-0381", "title", "dup"),
				pyjson.NewObject("uid", "res:pc:a/b", "kind", "resource", "path", "a/b", "color", "purple", "size", "9x9"),
			},
		),
	)
	got, err := StickyNotesPrefs(in)
	if err != nil {
		t.Fatalf("StickyNotesPrefs valid failed: %v", err)
	}
	st := got.Value("prj_123").(*pyjson.Object)
	items := st.Value("items").([]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 deduped items, got %d", len(items))
	}
	res := items[1].(*pyjson.Object)
	if pyjson.Str(res.Value("color")) != "neutral" || pyjson.Str(res.Value("size")) != "auto" {
		t.Fatalf("invalid color/size should normalize to neutral/auto, got %v", res)
	}
	if _, err := StickyNotesPrefs(pyjson.NewObject("bad/id", pyjson.NewObject("items", []any{}))); err == nil {
		t.Fatalf("invalid project id should be rejected")
	}
	if _, err := StickyNotesPrefs(pyjson.NewObject("prj_1", "not-object")); err == nil {
		t.Fatalf("non-object state should be rejected")
	}
	lenient := StickyNotesPrefsLenient(pyjson.NewObject(
		"bad/id", pyjson.NewObject("items", []any{}),
		"prj_ok", pyjson.NewObject("items", []any{pyjson.NewObject("uid", "T-1", "title", "Keep")}),
	))
	if lenient == nil || lenient.Len() != 1 || !lenient.Has("prj_ok") {
		t.Fatalf("StickyNotesPrefsLenient unexpected: %v", lenient)
	}
}

func TestMergeStickyNotesPrefsPreservesUnmentionedProjects(t *testing.T) {
	t.Parallel()
	existing := pyjson.NewObject(
		"prj_a", pyjson.NewObject("version", int64(1), "items", []any{
			pyjson.NewObject("uid", "T-101", "title", "A note"),
		}),
		"prj_b", pyjson.NewObject("version", int64(1), "items", []any{
			pyjson.NewObject("uid", "F-0023", "title", "B note"),
		}),
	)
	// Patch only prj_b: prj_a must stay untouched.
	merged, err := MergeStickyNotesPrefs(existing, pyjson.NewObject(
		"prj_b", pyjson.NewObject("version", int64(1), "items", []any{
			pyjson.NewObject("uid", "F-0023", "title", "B updated"),
		}),
	))
	if err != nil {
		t.Fatalf("MergeStickyNotesPrefs failed: %v", err)
	}
	if !merged.Has("prj_a") || !merged.Has("prj_b") {
		t.Fatalf("expected both prj_a and prj_b, got %s", pyjson.Dumps(merged))
	}
	aItems := merged.Value("prj_a").(*pyjson.Object).Value("items").([]any)
	bItems := merged.Value("prj_b").(*pyjson.Object).Value("items").([]any)
	if pyjson.Str(aItems[0].(*pyjson.Object).Value("title")) != "A note" ||
		pyjson.Str(bItems[0].(*pyjson.Object).Value("title")) != "B updated" {
		t.Fatalf("unexpected merged items: %s", pyjson.Dumps(merged))
	}
	// Empty items array clears items inside prj_b while keeping prj_a.
	clearedItems, err := MergeStickyNotesPrefs(merged, pyjson.NewObject(
		"prj_b", pyjson.NewObject("version", int64(1), "items", []any{}),
	))
	if err != nil || !clearedItems.Has("prj_a") || len(clearedItems.Value("prj_b").(*pyjson.Object).Value("items").([]any)) != 0 {
		t.Fatalf("expected prj_b empty items while keeping prj_a: %v %s", err, pyjson.Dumps(clearedItems))
	}
	// Explicit null deletes only prj_a.
	deleted, err := MergeStickyNotesPrefs(clearedItems, pyjson.NewObject("prj_a", nil))
	if err != nil || deleted.Has("prj_a") || !deleted.Has("prj_b") {
		t.Fatalf("expected prj_a deleted and prj_b kept: %v %s", err, pyjson.Dumps(deleted))
	}
}

func TestOfficialPluginsPrefsAndMerge(t *testing.T) {
	t.Parallel()
	got, err := OfficialPluginsPrefs(pyjson.NewObject("sticky-notes", true, "auto-research", false, "git-graph", nil))
	if err != nil || got.Len() != 2 || got.Value("sticky-notes") != true || got.Value("auto-research") != false {
		t.Fatalf("OfficialPluginsPrefs failed: %v %s", err, pyjson.Dumps(got))
	}
	merged, err := MergeOfficialPluginsPrefs(got, pyjson.NewObject("git-graph", true, "auto-research", nil))
	if err != nil {
		t.Fatalf("MergeOfficialPluginsPrefs failed: %v", err)
	}
	if merged.Value("sticky-notes") != true || merged.Value("git-graph") != true || merged.Has("auto-research") {
		t.Fatalf("unexpected merged official plugins: %s", pyjson.Dumps(merged))
	}
	if _, err := OfficialPluginsPrefs(pyjson.NewObject("BAD_ID", true)); err == nil {
		t.Fatalf("expected invalid plugin id error")
	}
	if _, err := OfficialPluginsPrefs(pyjson.NewObject("sticky-notes", "yes")); err == nil {
		t.Fatalf("expected non-bool value error")
	}
	tooMany := pyjson.NewObject()
	for i := 0; i < 33; i++ {
		tooMany.Set("plugin-a"+string(rune('a'+i/26))+string(rune('a'+i%26)), true)
	}
	if _, err := OfficialPluginsPrefs(tooMany); err == nil {
		t.Fatalf("expected maxOfficialPlugins cap error")
	}
	lenient := OfficialPluginsPrefsLenient(pyjson.NewObject(
		"BAD_ID", true,
		"sticky-notes", "yes",
		"git-graph", true,
	))
	if lenient == nil || lenient.Len() != 1 || lenient.Value("git-graph") != true {
		t.Fatalf("OfficialPluginsPrefsLenient unexpected: %v", lenient)
	}
	if emptyLenient := OfficialPluginsPrefsLenient(pyjson.NewObject()); emptyLenient == nil || emptyLenient.Len() != 0 {
		t.Fatalf("expected empty object preserved, got %v", emptyLenient)
	}
}
