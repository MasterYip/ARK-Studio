// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"errors"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestUnitTextPreconditions(t *testing.T) {
	st := trashStore(t)
	ctx := context.Background()
	uid := trashUnit(t, st, "First")
	update := func(fields ...any) error {
		_, err := st.UpdateUnit(ctx, uid, pyjson.NewObject(fields...), "human:ui", Who{})
		return err
	}
	if err := update("title", "Second", "expected_title", "First"); err != nil {
		t.Fatal(err)
	}
	if err := update("title", "Stale", "expected_title", "First", "body", "stale"); !errors.Is(err, ErrUnitTextConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	if unitField(t, st, uid, "title") != "Second" || unitField(t, st, uid, "body") != "" {
		t.Fatal("stale write changed text")
	}
	if err := update("body", "New body", "expected_body", ""); err != nil {
		t.Fatal(err)
	}
}
