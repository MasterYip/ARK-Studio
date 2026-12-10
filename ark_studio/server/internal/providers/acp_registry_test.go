// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"os"
	"path/filepath"
	"testing"
)

func TestACPEngineRegistryCRUDAndResolve(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", dir)

	// Create a fake executable script on PATH so ResolveProgram finds it.
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fakeCLI := filepath.Join(binDir, "my-custom-acp")
	if err := os.WriteFile(fakeCLI, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// Built-ins should include kiro & qwen-code.
	if _, ok := ResolveACPEngine("acp:kiro"); !ok {
		t.Fatalf("expected built-in acp:kiro engine")
	}

	// Register custom ACP engine.
	saved, err := UpsertCustomACPEngine(ACPEngineSpec{
		ID:           "my-bot",
		Label:        "My Custom ACP Bot",
		Command:      "my-custom-acp",
		Args:         []string{"--stdio"},
		EnvBlocklist: []string{"SECRET_TOKEN"},
		ConfigDirEnv: "MY_BOT_HOME",
		Description:  "Internal lab agent",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID != "my-bot" || saved.Builtin {
		t.Fatalf("unexpected saved spec: %+v", saved)
	}

	resolved, ok := ResolveACPEngine("acp:my-bot")
	if !ok || !resolved.Available || resolved.ResolvedPath == "" {
		t.Fatalf("expected custom engine to resolve as available, got %+v ok=%v", resolved, ok)
	}
	preset := ACPEnginePreset(resolved)
	if preset.Value("protocol") != "acp" || preset.Value("id") != "acp:my-bot" {
		t.Fatalf("unexpected preset: %v", preset)
	}

	// Delete custom engine.
	deleted, err := DeleteCustomACPEngine("my-bot")
	if err != nil || !deleted {
		t.Fatalf("expected deletion to succeed: deleted=%v err=%v", deleted, err)
	}
	if _, ok := ResolveACPEngine("acp:my-bot"); ok {
		t.Fatalf("expected deleted custom engine to be gone")
	}
}
