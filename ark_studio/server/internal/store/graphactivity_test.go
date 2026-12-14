// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strconv"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestGraphActivityLastAndCount(t *testing.T) {
	st := trashStore(t)
	ctx := context.Background()
	a := trashUnit(t, st, "A")
	b := trashUnit(t, st, "B")
	gone := trashUnit(t, st, "Gone")
	if _, err := st.AddComment(ctx, a, "hello", "comment", nil, "human:ui", "human:ui"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ArchiveUnit(ctx, gone, "human:ui"); err != nil {
		t.Fatal(err)
	}
	idA := strconv.FormatInt(unitField(t, st, a, "id").(int64), 10)
	idB := strconv.FormatInt(unitField(t, st, b, "id").(int64), 10)
	idGone := strconv.FormatInt(unitField(t, st, gone, "id").(int64), 10)
	// An old row on B: outside a 7-day window but still its last activity.
	err := st.write(ctx, func(w *wtx) error {
		_, err := w.q.ExecContext(ctx, "DELETE FROM activity WHERE unit_id=?", unitField(t, st, b, "id"))
		if err != nil {
			return err
		}
		_, err = w.q.ExecContext(ctx, "INSERT INTO activity(at,actor,action,unit_id,detail_json) VALUES(?,?,?,?,?)",
			"2020-01-02T03:04:05+00:00", "human:ui", "unit.update", unitField(t, st, b, "id"), "{}")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := st.GraphActivity(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	last := out.Value("last").(*pyjson.Object)
	count := out.Value("count").(*pyjson.Object)
	if out.Value("days") != int64(7) || pyjson.Str(out.Value("now")) == "" {
		t.Fatalf("header: %s", pyjson.Dumps(out))
	}
	if !pyjson.Truthy(last.Value(idA)) || count.Value(idA) != int64(2) { // create + comment
		t.Fatalf("A: %s", pyjson.Dumps(out))
	}
	if pyjson.Str(last.Value(idB)) != "2020-01-02T03:04:05+00:00" || count.Has(idB) {
		t.Fatalf("B: %s", pyjson.Dumps(out))
	}
	if last.Has(idGone) || count.Has(idGone) {
		t.Fatalf("archived unit listed: %s", pyjson.Dumps(out))
	}
	// The window is clamped.
	if out, err = st.GraphActivity(ctx, 0); err != nil || out.Value("days") != int64(1) {
		t.Fatalf("clamp: %v %v", out, err)
	}
}

func TestGraphActivityExcludesHousekeepingTagsAndPreservesSubstantiveEdits(t *testing.T) {
	st := reviewStore(t)
	ctx := context.Background()

	// Create 4 units backdated 20 days ago.
	oldTime := "2026-11-01T10:00:00+00:00"
	uBranch := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Old Branch Node", "tags", []any{"branch:alpha"}), "human:ui")
	uLegacy := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Legacy Batch Tag Node"), "human:ui")
	uBizTag := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Business Tag Node"), "human:ui")
	uBodyAndBranch := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Body+Branch Node", "tags", []any{"branch:alpha"}), "human:ui")

	idBranch := unitField(t, st, uBranch, "id").(int64)
	idLegacy := unitField(t, st, uLegacy, "id").(int64)
	idBizTag := unitField(t, st, uBizTag, "id").(int64)
	idBody := unitField(t, st, uBodyAndBranch, "id").(int64)

	// Backdate creation activity rows to 20 days ago.
	if err := st.write(ctx, func(w *wtx) error {
		for _, id := range []int64{idBranch, idLegacy, idBizTag, idBody} {
			if _, err := w.q.ExecContext(ctx, "UPDATE activity SET at=? WHERE unit_id=?", oldTime, id); err != nil {
				return err
			}
			if _, err := w.q.ExecContext(ctx, "UPDATE units SET created_at=?, updated_at=? WHERE id=?", oldTime, oldTime, id); err != nil {
				return err
			}
		}
		// Insert a historical pre-T-0606 tag-only batch activity row (no tags_added/tags_removed).
		_, err := w.q.ExecContext(ctx,
			"INSERT INTO activity(at,actor,action,unit_id,detail_json) VALUES(?,?,?,?,?)",
			"2026-12-13T07:00:00+00:00", "human:ui", "unit.update", idLegacy,
			`{"uid":"T-0002","title":"Legacy Batch Tag Node","fields":["tags"],"batch":"b_legacy"}`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Reorganize branch tag on uBranch (via single update + RenameBranch + AssignBranch).
	if _, err := st.UpdateUnit(ctx, uBranch, pyjson.NewObject("tags", []any{"branch:beta", "line:graph", "pin:top"}), "human:ui", Who{}); err != nil {
		t.Fatalf("update branch tag: %v", err)
	}
	if _, err := st.RenameLine(ctx, "beta", "gamma", []string{uBranch}, false, "human:ui", Who{}); err != nil {
		t.Fatalf("RenameLine: %v", err)
	}
	if _, err := st.AssignLine(ctx, AssignLineReq{
		Branch: "delta", Units: []string{uBranch}, Mode: "replace",
	}, "human:ui", Who{}); err != nil {
		t.Fatalf("AssignLine: %v", err)
	}

	// 2. Add a substantive business tag on uBizTag -> MUST count as activity.
	if _, err := st.UpdateUnit(ctx, uBizTag, pyjson.NewObject("tags", []any{"priority:urgent"}), "human:ui", Who{}); err != nil {
		t.Fatalf("update business tag: %v", err)
	}

	// 3. Edit body + branch tag together on uBodyAndBranch -> MUST count as activity.
	if _, err := st.UpdateUnit(ctx, uBodyAndBranch, pyjson.NewObject("body", "Real progress update", "tags", []any{"branch:delta"}), "human:ui", Who{}); err != nil {
		t.Fatalf("update body+branch: %v", err)
	}

	// Default GraphActivity (IgnoreMetaTags=true):
	out, err := st.GraphActivity(ctx, 7)
	if err != nil {
		t.Fatalf("GraphActivity: %v", err)
	}
	if out.Value("filtered") != true {
		t.Fatalf("expected filtered=true, got %v", out.Value("filtered"))
	}
	last := out.Value("last").(*pyjson.Object)
	count := out.Value("count").(*pyjson.Object)
	kBranch := strconv.FormatInt(idBranch, 10)
	kLegacy := strconv.FormatInt(idLegacy, 10)
	kBizTag := strconv.FormatInt(idBizTag, 10)
	kBody := strconv.FormatInt(idBody, 10)

	if got := pyjson.Str(last.Value(kBranch)); got != oldTime {
		t.Fatalf("branch-only reorganizations should NOT bump last activity: got %s, want %s", got, oldTime)
	}
	if count.Has(kBranch) {
		t.Fatalf("branch-only reorganizations should NOT add recent count: got %v", count.Value(kBranch))
	}
	if got := pyjson.Str(last.Value(kLegacy)); got != oldTime {
		t.Fatalf("legacy tag-only batch update should be excluded: got %s, want %s", got, oldTime)
	}
	if count.Has(kLegacy) {
		t.Fatalf("legacy tag-only batch update should NOT add recent count: got %v", count.Value(kLegacy))
	}
	if got := pyjson.Str(last.Value(kBizTag)); got <= oldTime {
		t.Fatalf("substantive business tag edit SHOULD bump last activity: got %s", got)
	}
	if !count.Has(kBizTag) || count.Value(kBizTag).(int64) < 1 {
		t.Fatalf("substantive business tag edit SHOULD increment count: got %v", count.Value(kBizTag))
	}
	if got := pyjson.Str(last.Value(kBody)); got <= oldTime {
		t.Fatalf("body+branch edit SHOULD bump last activity: got %s", got)
	}

	// Unfiltered mode (IgnoreMetaTags=false): branch reorganizations DO show up.
	unfiltered, err := st.GraphActivityWithOptions(ctx, 7, GraphActivityOptions{IgnoreMetaTags: false})
	if err != nil {
		t.Fatalf("GraphActivityWithOptions(false): %v", err)
	}
	if unfiltered.Value("filtered") != false {
		t.Fatalf("expected filtered=false")
	}
	uLast := unfiltered.Value("last").(*pyjson.Object)
	uCount := unfiltered.Value("count").(*pyjson.Object)
	if got := pyjson.Str(uLast.Value(kBranch)); got <= oldTime {
		t.Fatalf("unfiltered mode should include branch tag edits: got %s", got)
	}
	if !uCount.Has(kBranch) || uCount.Value(kBranch).(int64) < 3 {
		t.Fatalf("unfiltered mode should count branch edits: got %v", uCount.Value(kBranch))
	}
	if got := pyjson.Str(uLast.Value(kLegacy)); got != "2026-12-13T07:00:00+00:00" {
		t.Fatalf("unfiltered mode should include legacy tag-only edit: got %s", got)
	}

	// Custom prefix list: exclude priority too -> uBizTag becomes excluded!
	customOut, err := st.GraphActivityWithOptions(ctx, 7, GraphActivityOptions{
		IgnoreMetaTags:     true,
		IgnoredTagPrefixes: []string{"branch", "priority"},
	})
	if err != nil {
		t.Fatalf("GraphActivityWithOptions(custom): %v", err)
	}
	if got := pyjson.Str(customOut.Value("last").(*pyjson.Object).Value(kBizTag)); got != oldTime {
		t.Fatalf("custom ignored prefix priority should exclude uBizTag: got %s, want %s", got, oldTime)
	}
}
