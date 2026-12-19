// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
)

func openTestOrgManager(t *testing.T) *Manager {
	t.Helper()
	t.Setenv("ARK_ORG_SECRET_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	secretKeys.Range(func(k, _ any) bool { secretKeys.Delete(k); return true })
	t.Cleanup(func() { secretKeys.Range(func(k, _ any) bool { secretKeys.Delete(k); return true }) })
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatalf("Open org: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	project := pyjson.NewObject("id", "prj_1", "name", "P", "path", "/tmp/p.ark")
	if err := m.Bootstrap(context.Background(), "owner", hash, false, []*pyjson.Object{project}); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return m
}

func TestResolveAssistantModelsHierarchyAndCrossBaseURLIsolation(t *testing.T) {
	m := openTestOrgManager(t)
	ctx := context.Background()

	global := pyjson.NewObject(
		"api_key", "sk-global-key-1234",
		"base_url", "https://global.example/v1",
		"model", "global-default",
		"models", []any{"global-a", "global-b"},
		"reasoning_effort", "high",
		"timeout", int64(90),
	)
	emptyProj := pyjson.NewObject("settings", pyjson.NewObject())

	// 1. Global models inherited when neither project nor personal overrides base_url/models;
	// resolved default model is prepended if missing from models.
	res, err := m.ResolveAssistant(ctx, emptyProj, "owner", global)
	if err != nil {
		t.Fatalf("ResolveAssistant global: %v", err)
	}
	gotModels := assistcfg.ReadModels(res.Value("models"))
	wantGlobal := []string{"global-default", "global-a", "global-b"}
	if !reflect.DeepEqual(gotModels, wantGlobal) {
		t.Fatalf("global models=%v, want %v", gotModels, wantGlobal)
	}
	sources := res.Value("sources").(*pyjson.Object)
	if pyjson.Str(sources.Value("models")) != "global" {
		t.Fatalf("sources.models=%q, want global", pyjson.Str(sources.Value("models")))
	}

	// 2. Project overrides base_url without setting project models -> MUST NOT inherit global models!
	projDiffBase := pyjson.NewObject("settings", pyjson.NewObject("assistant", pyjson.NewObject(
		"base_url", "https://project.example/v1",
		"model", "proj-default",
	)))
	res2, err := m.ResolveAssistant(ctx, projDiffBase, "owner", global)
	if err != nil {
		t.Fatalf("ResolveAssistant projDiffBase: %v", err)
	}
	if res2.Has("models") {
		t.Fatalf("cross-base_url leakage: project overrode base_url without models, got %v", res2.Value("models"))
	}
	if res2.Value("sources").(*pyjson.Object).Has("models") {
		t.Fatalf("sources.models must be omitted when empty")
	}

	// 3. Project sets both base_url and models -> project models resolve with source="project".
	projWithModels := pyjson.NewObject("settings", pyjson.NewObject("assistant", pyjson.NewObject(
		"base_url", "https://project.example/v1",
		"model", "proj-b",
		"models", []any{"proj-a", "proj-b"},
	)))
	res3, err := m.ResolveAssistant(ctx, projWithModels, "owner", global)
	if err != nil {
		t.Fatalf("ResolveAssistant projWithModels: %v", err)
	}
	// proj-b is already in list, so order is preserved without duplicating.
	if got := assistcfg.ReadModels(res3.Value("models")); !reflect.DeepEqual(got, []string{"proj-a", "proj-b"}) {
		t.Fatalf("project models=%v", got)
	}
	if gotSrc := pyjson.Str(res3.Value("sources").(*pyjson.Object).Value("models")); gotSrc != "project" {
		t.Fatalf("sources.models=%q, want project", gotSrc)
	}

	// 4. Personal overrides base_url without personal models -> MUST NOT leak project or global models!
	if _, err := m.SavePersonalAssistant(ctx, "owner", pyjson.NewObject(
		"base_url", "https://personal.example/v1",
		"api_key", "sk-personal-key-5678",
	)); err != nil {
		t.Fatalf("SavePersonalAssistant base_url: %v", err)
	}
	res4, err := m.ResolveAssistant(ctx, projWithModels, "owner", global)
	if err != nil {
		t.Fatalf("ResolveAssistant personal diff base: %v", err)
	}
	if res4.Has("models") {
		t.Fatalf("personal base_url override must block parent models, got %v", res4.Value("models"))
	}

	// 5. Personal saves models -> resolves with source="personal"; omitting models in next save preserves them;
	// explicit null clears them cleanly.
	pub, err := m.SavePersonalAssistant(ctx, "owner", pyjson.NewObject(
		"model", "p-default",
		"models", []any{"p-1", "p-2"},
	))
	if err != nil {
		t.Fatalf("SavePersonalAssistant models: %v", err)
	}
	pubVals := pub.Value("values").(*pyjson.Object)
	if got := assistcfg.ReadModels(pubVals.Value("models")); !reflect.DeepEqual(got, []string{"p-1", "p-2"}) {
		t.Fatalf("PersonalSettingsPublic models=%v", got)
	}
	res5, err := m.ResolveAssistant(ctx, projWithModels, "owner", global)
	if err != nil {
		t.Fatalf("ResolveAssistant personal models: %v", err)
	}
	if got := assistcfg.ReadModels(res5.Value("models")); !reflect.DeepEqual(got, []string{"p-default", "p-1", "p-2"}) {
		t.Fatalf("resolved personal models=%v", got)
	}
	if gotSrc := pyjson.Str(res5.Value("sources").(*pyjson.Object).Value("models")); gotSrc != "personal" {
		t.Fatalf("sources.models=%q, want personal", gotSrc)
	}

	// Omitting models in save preserves existing personal models.
	pubPreserve, err := m.SavePersonalAssistant(ctx, "owner", pyjson.NewObject("reasoning_effort", "medium"))
	if err != nil {
		t.Fatalf("SavePersonalAssistant preserve: %v", err)
	}
	if got := assistcfg.ReadModels(pubPreserve.Value("values").(*pyjson.Object).Value("models")); !reflect.DeepEqual(got, []string{"p-1", "p-2"}) {
		t.Fatalf("omitting models must preserve them, got %v (pub=%s)", got, string(pyjson.Dumps(pubPreserve)))
	}

	// Explicit null clears personal models and omits them from public output.
	pubCleared, err := m.SavePersonalAssistant(ctx, "owner", pyjson.NewObject("models", nil))
	if err != nil {
		t.Fatalf("SavePersonalAssistant clear: %v", err)
	}
	if pubCleared.Value("values").(*pyjson.Object).Has("models") {
		t.Fatalf("cleared personal models must be omitted from public output")
	}

	// ResolveProjectAssistant respects project/global cross-base_url isolation too.
	projRes, _ := ResolveProjectAssistant(projDiffBase, global)
	if projRes.Has("models") {
		t.Fatalf("ResolveProjectAssistant must not leak global models across base_url")
	}
}
