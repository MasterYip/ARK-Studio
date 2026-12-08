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
