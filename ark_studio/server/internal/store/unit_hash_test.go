// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestUnitExpectedHashOptimisticLock(t *testing.T) {
	s := reviewStore(t)
	ctx := context.Background()

	uid := mkUnit(t, s, pyjson.NewObject(
		"type", "task",
		"title", "Concurrent Unit",
		"body", "Initial body v1",
	), "agent:a")

	got, err := s.GetUnit(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	hash1 := pyjson.Str(got.Value("content_hash"))
	if !strings.HasPrefix(hash1, "sha256:") || len(hash1) < 20 {
		t.Fatalf("expected sha256 content_hash on GetUnit, got %q", hash1)
	}

	// Updating with matching expected_hash succeeds.
	if _, err := s.UpdateUnit(ctx, uid, pyjson.NewObject(
		"body", "Updated body v2",
		"expected_hash", hash1,
	), "agent:a", Who{}); err != nil {
		t.Fatalf("update with matching expected_hash failed: %v", err)
	}

	// Updating again with stale hash1 must fail with ErrUnitTextConflict.
	_, err = s.UpdateUnit(ctx, uid, pyjson.NewObject(
		"body", "Stale overwrite attempt",
		"expected_hash", hash1,
	), "agent:b", Who{})
	if !errors.Is(err, ErrUnitTextConflict) {
		t.Fatalf("expected ErrUnitTextConflict for stale expected_hash, got %v", err)
	}
}
