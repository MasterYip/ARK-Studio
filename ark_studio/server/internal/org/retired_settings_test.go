// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// D-0055: the Assistant timeout is a server setting only.  Older personal
// rows and project settings that still carry one load, the value is
// ignored, and a PATCH that sends one is accepted and drops it.
func TestRetiredAssistantTimeoutIsIgnored(t *testing.T) {
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := m.Bootstrap(ctx, "owner", hash, false, nil); err != nil {
		t.Fatal(err)
	}
	uid, err := m.personalUser(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := sealedBlob(pyjson.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	old := pyjson.NewObject("model", "old-model", "timeout", int64(17))
	if err := m.SaveSettings(ctx, uid, "assistant", old, &blob); err != nil {
		t.Fatal(err)
	}
	public, err := m.PersonalSettingsPublic(ctx, "owner", "assistant")
	if err != nil {
		t.Fatal(err)
	}
	values := public.Value("values").(*pyjson.Object)
	if values.Has("timeout") || values.Value("model") != "old-model" {
		t.Fatalf("old personal row: %s", pyjson.Dumps(public))
	}
	project := pyjson.NewObject("settings", pyjson.NewObject("assistant", pyjson.NewObject("timeout", int64(9))))
	global := pyjson.NewObject("timeout", int64(45))
	resolved, err := m.ResolveAssistant(ctx, project, "owner", global)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Value("timeout") != int64(45) || resolved.Value("sources").(*pyjson.Object).Value("timeout") != "global" {
		t.Fatalf("timeout must come from the global settings: %s", pyjson.Dumps(resolved))
	}
	resolved, err = m.ResolveAssistant(ctx, project, "owner", pyjson.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Value("sources").(*pyjson.Object).Value("timeout") != "default" {
		t.Fatalf("timeout must fall back to the default: %s", pyjson.Dumps(resolved))
	}
	scheduled, _ := ResolveProjectAssistant(project, global)
	if scheduled.Value("timeout") != int64(45) {
		t.Fatalf("project timeout must be ignored: %s", pyjson.Dumps(scheduled))
	}
	saved, err := m.SavePersonalAssistant(ctx, "owner", pyjson.NewObject("timeout", int64(30), "model", "m2"))
	if err != nil {
		t.Fatalf("an old client sending timeout must still succeed: %v", err)
	}
	values = saved.Value("values").(*pyjson.Object)
	if values.Has("timeout") || values.Value("model") != "m2" {
		t.Fatalf("saved: %s", pyjson.Dumps(saved))
	}
	stored, err := m.PersonalSettings(ctx, "owner", "assistant")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Has("timeout") {
		t.Fatalf("timeout must not be stored: %s", pyjson.Dumps(stored))
	}
	if _, err := m.SavePersonalAssistant(ctx, "owner", pyjson.NewObject("timeout", "nonsense")); err != nil {
		t.Fatalf("an invalid retired timeout is ignored too: %v", err)
	}
}
