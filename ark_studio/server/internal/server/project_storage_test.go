// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMeasureProjectStorage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ark.sqlite3"), make([]byte, 1200), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ark.sqlite3-wal"), make([]byte, 300), 0o644); err != nil {
		t.Fatal(err)
	}
	filesDir := filepath.Join(dir, "assets", "files")
	mediaDir := filepath.Join(dir, "assets", "media")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "demo.apk"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "shot.png"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	dbBytes, attachBytes := measureProjectStorage(dir)
	if dbBytes != 1500 {
		t.Fatalf("dbBytes = %d, want 1500", dbBytes)
	}
	if attachBytes != 6144 {
		t.Fatalf("attachBytes = %d, want 6144", attachBytes)
	}
}
