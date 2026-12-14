// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package assistcfg

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestPermissionModeLoadSaveDescribe(t *testing.T) {
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	t.Setenv("ARK_ASSISTANT_PERMISSION_MODE", "")

	// Default is read_write.
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load default: %v", err)
	}
	if got := pyjson.Str(cfg.Value("permission_mode")); got != PermissionReadWrite {
		t.Fatalf("default permission_mode=%q, want %q", got, PermissionReadWrite)
	}
	if NormalizePermissionMode("unknown_val") != PermissionReadWrite {
		t.Fatalf("unrecognized permission_mode must normalize to read_write")
	}

	// Env override.
	t.Setenv("ARK_ASSISTANT_PERMISSION_MODE", "read_only")
	layer, err := Describe()
	if err != nil {
		t.Fatalf("Describe env: %v", err)
	}
	if pyjson.Str(layer.Values.Value("permission_mode")) != PermissionReadOnly || layer.Sources["permission_mode"] != "env" {
		t.Fatalf("env Describe unexpected: val=%v src=%v", layer.Values.Value("permission_mode"), layer.Sources["permission_mode"])
	}

	// Save rejects invalid value.
	if err := Save(pyjson.NewObject("permission_mode", "root_mode")); err == nil {
		t.Fatalf("expected error for invalid permission_mode")
	}

	// Save file override takes precedence over env.
	if err := Save(pyjson.NewObject("permission_mode", "full_access")); err != nil {
		t.Fatalf("Save full_access: %v", err)
	}
	layer2, err := Describe()
	if err != nil {
		t.Fatalf("Describe file: %v", err)
	}
	if pyjson.Str(layer2.Values.Value("permission_mode")) != PermissionFullAccess || layer2.Sources["permission_mode"] != "file" {
		t.Fatalf("file Describe unexpected: val=%v src=%v", layer2.Values.Value("permission_mode"), layer2.Sources["permission_mode"])
	}

	// Empty string clears file override back to env.
	if err := Save(pyjson.NewObject("permission_mode", "")); err != nil {
		t.Fatalf("Save clear: %v", err)
	}
	cfg3, err := Load()
	if err != nil {
		t.Fatalf("Load after clear: %v", err)
	}
	if got := pyjson.Str(cfg3.Value("permission_mode")); got != PermissionReadOnly {
		t.Fatalf("after clear permission_mode=%q, want %q", got, PermissionReadOnly)
	}
}
