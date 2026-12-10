// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// UnitContentHash computes a deterministic SHA-256 content hash over a unit's
// title and body for optimistic concurrency control (`expected_hash`).
func UnitContentHash(title, body string) string {
	sum := sha256.Sum256([]byte(title + "\n---\n" + body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// checkUnitOptimisticLock enforces expected_title, expected_body, and
// expected_hash guards inside updateUnitTx before mutating a unit row.
func checkUnitOptimisticLock(patch *pyjson.Object, row sqlitedb.Row) error {
	for _, field := range []string{"title", "body"} {
		if expected, ok := patch.Get("expected_" + field); ok && patch.Has(field) && expected != row.Str(field) {
			return ErrUnitTextConflict
		}
	}
	if rawExpected, ok := patch.Get("expected_hash"); ok {
		expected := strings.ToLower(strings.TrimSpace(pyjson.Str(rawExpected)))
		if expected != "" {
			actual := UnitContentHash(row.Str("title"), row.Str("body"))
			actualBare := strings.TrimPrefix(actual, "sha256:")
			expectedBare := strings.TrimPrefix(expected, "sha256:")
			if expected != actual && expectedBare != actualBare {
				return ErrUnitTextConflict
			}
		}
	}
	return nil
}
