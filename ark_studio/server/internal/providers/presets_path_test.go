// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// Regression guard: on systemd-hosted Linux servers PATH omits ~/.local/bin,
// ~/.npm-global/bin, and ~/bin. providers.Available must resolve via providerPath
// (same as Catalog/ResolveProgram) so newly created projects immediately expose
// installed CLIs (e.g. codex/claude) instead of only shell and echo.
func TestAvailableFindsProviderInUserLocalBinOutsidePATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX ~/.local/bin resolution test")
	}
	home := t.TempDir()
	localBin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(localBin, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeCLI := filepath.Join(localBin, "ark-test-codex-cli")
	if err := os.WriteFile(fakeCLI, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")

	preset := pyjson.NewObject("id", "codex", "command", []any{"ark-test-codex-cli", "exec"})
	if !Available(preset) {
		t.Fatalf("expected Available=true for binary in ~/.local/bin even when PATH=%q", os.Getenv("PATH"))
	}
	if got := ResolveProgram("ark-test-codex-cli"); got != fakeCLI {
		t.Fatalf("ResolveProgram = %q, want %q", got, fakeCLI)
	}
}
