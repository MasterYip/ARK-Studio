// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package xmind

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLinkNoReplaceAtNeverOverwritesFileOrSymlink(t *testing.T) {
	dir := t.TempDir()
	dirFD, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dirFD)

	src := filepath.Join(dir, "src.tmp")
	if err := os.WriteFile(src, []byte("new-backup-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Existing regular file at dst must fail with EEXIST and keep original bytes.
	existing := filepath.Join(dir, "existing.xmind")
	if err := os.WriteFile(existing, []byte("keep-original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := linkNoReplaceAt(dirFD, "src.tmp", dirFD, "existing.xmind"); !errors.Is(err, unix.EEXIST) {
		t.Fatalf("expected EEXIST on existing regular file, got %v", err)
	}
	if got, _ := os.ReadFile(existing); string(got) != "keep-original" {
		t.Fatalf("linkNoReplaceAt overwrote existing regular file: %q", string(got))
	}

	// 2. Pre-planted symlink at dst must fail with EEXIST and never touch symlink target.
	victim := filepath.Join(dir, "victim.txt")
	if err := os.WriteFile(victim, []byte("untouched-victim"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, "link.xmind")); err != nil {
		t.Fatal(err)
	}
	if err := linkNoReplaceAt(dirFD, "src.tmp", dirFD, "link.xmind"); !errors.Is(err, unix.EEXIST) {
		t.Fatalf("expected EEXIST on existing symlink, got %v", err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "untouched-victim" {
		t.Fatalf("linkNoReplaceAt modified symlink target: %q", string(got))
	}

	// 3. Fresh destination succeeds and unlinks src.tmp.
	if err := linkNoReplaceAt(dirFD, "src.tmp", dirFD, "published.xmind"); err != nil {
		t.Fatalf("linkNoReplaceAt fresh target failed: %v", err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("expected src.tmp unlinked after publish, got err=%v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "published.xmind")); err != nil || string(got) != "new-backup-bytes" {
		t.Fatalf("published backup mismatch: %q %v", string(got), err)
	}
}
