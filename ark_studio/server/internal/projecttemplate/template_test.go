// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package projecttemplate

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/agentrules"
	"arkstudio/go/internal/autoresearch"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/promptlib"
	"arkstudio/go/internal/publicshare"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

func TestTemplateExportScrubZeroHitsAndImportPolicies(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mgr, err := project.NewManager(root, 4)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	src, err := mgr.Create(ctx, "Research Alpha", "Pipeline at /home/alice/secret-repo with key sk-ant-api03-1234567890abcdefghijklmnop", "blank", false, "")
	if err != nil {
		t.Fatalf("create src: %v", err)
	}
	// Seed all 5 skeleton components with injected secrets and local paths.
	_, err = src.Store.CreateUnit(ctx, pyjson.NewObject(
		"type", "topic",
		"title", "Training Line",
		"body", "Inspect /data/private/datasets and token arka_secret_1234567890abcdef",
		"status", "active",
		"importance", "p1",
		"tags", []any{"branch:training"},
		"design", pyjson.NewObject("rule", pyjson.NewObject("tags", []any{"branch:training"})),
	), "human:ui", store.Who{})
	if err != nil {
		t.Fatalf("create topic: %v", err)
	}
	if err := agentrules.Save(agentrules.ProjectFile(src.Path), agentrules.Settings{
		Custom: []agentrules.Custom{{
			ID:      "safety-check",
			Enabled: true,
			Text: agentrules.Text{
				EN: "Never push creds from /home/alice/.env or alice@corp.example",
				ZH: "禁止泄露 /data/secret/keys 下的凭据",
			},
		}},
	}); err != nil {
		t.Fatalf("save agent rules: %v", err)
	}
	if err := schedules.Update(src.Path, func(f *schedules.File) error {
		f.Tasks = append(f.Tasks, schedules.Task{
			ID:         "st_123456",
			Name:       "Nightly Sync",
			Prompt:     "Run digest for /Users/alice/work using Bearer arka_secret_987654321",
			Spec:       schedules.Spec{Kind: "daily", At: "09:00"},
			Mode:       "suggest",
			Enabled:    true,
			Owner:      "alice",
			SessionID:  "s_private_session",
			TaskRef:    "T-0001",
			TargetKind: "assistant",
		})
		return nil
	}); err != nil {
		t.Fatalf("save schedules: %v", err)
	}
	if _, err := promptlib.Update(promptlib.ProjectFile(src.Path), func(f *promptlib.File) error {
		_, err := promptlib.Put(f, promptlib.Input{
			Title:       "Eval Review",
			Description: "Check results on 10.20.30.40",
			Body:        "Compare {uid} against /data/bench/baseline.json",
		}, "alice")
		return err
	}); err != nil {
		t.Fatalf("save prompts: %v", err)
	}
	arMgr := autoresearch.NewManager()
	defer arMgr.Close()
	if err := arMgr.UpsertRun(ctx, src.Path, &autoresearch.Run{
		RunID:     "ar_test1",
		ProjectID: src.ID(),
		UnitUID:   "T-0001",
		Status:    autoresearch.StatusPaused,
		Config: autoresearch.RunConfig{
			Metric:        "val_loss",
			Direction:     "lower_is_better",
			EvalCommand:   "python /home/alice/eval.py --token sk-1234567890abcdefghijklmnop",
			EditablePaths: []string{"src/model.py"},
			ReadonlyPaths: []string{"eval/"},
			GPUServer:     "gpu-private-box.internal",
			WorktreeBase:  "/data/worktrees/secret",
		}.Normalize(),
		CreatedBy: "alice",
	}); err != nil {
		t.Fatalf("upsert autoresearch: %v", err)
	}

	tpl, raw, err := Export(ctx, ExportInput{
		ProjectDir:     src.Path,
		Store:          src.Store,
		AutoResearch:   arMgr,
		ExtraForbidden: []string{"secret-repo"},
	})
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	if tpl.ScrubReport.SecretsRedacted == 0 || tpl.ScrubReport.PathsScrubbed == 0 {
		t.Fatalf("expected non-zero scrub counts, got %+v", tpl.ScrubReport)
	}
	if hits := publicshare.ScanLeaks(string(raw), []string{"secret-repo", filepath.Clean(src.Path)}); len(hits) > 0 {
		t.Fatalf("exported ark-template.json had residual leak hits: %v\n%s", hits, string(raw))
	}
	for _, banned := range []string{"sk-ant-api03", "arka_secret", "/home/alice", "/data/private", "alice@corp.example", "10.20.30.40", "gpu-private-box", "s_private_session"} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("exported template still contains %q:\n%s", banned, string(raw))
		}
	}

	// Import into a blank target project: dry-run first, then real apply, then conflict policies!
	dst, err := mgr.Create(ctx, "Blank Target", "", "blank", false, "")
	if err != nil {
		t.Fatalf("create dst: %v", err)
	}
	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	preview, err := Apply(ctx, ApplyInput{
		ProjectDir:     dst.Path,
		Store:          dst.Store,
		Template:       parsed,
		ConflictPolicy: "rename",
		DryRun:         true,
		Actor:          "admin",
	})
	if err != nil {
		t.Fatalf("Apply dry-run: %v", err)
	}
	if !preview.DryRun || preview.Created < 5 {
		t.Fatalf("expected >=5 created items in preview, got %+v", preview)
	}
	// Verify dry-run wrote nothing to schedules.json.
	if sf, _ := schedules.Load(dst.Path); len(sf.Tasks) != 0 {
		t.Fatalf("dry-run mutated target schedules.json")
	}

	// Real apply.
	applied, err := Apply(ctx, ApplyInput{
		ProjectDir:     dst.Path,
		Store:          dst.Store,
		Template:       parsed,
		ConflictPolicy: "rename",
		DryRun:         false,
		Actor:          "admin",
	})
	if err != nil {
		t.Fatalf("Apply real: %v", err)
	}
	if applied.Created < 5 {
		t.Fatalf("expected >=5 created items, got %+v", applied)
	}
	// Verify schedules imported disabled!
	sf, err := schedules.Load(dst.Path)
	if err != nil || len(sf.Tasks) != 1 || sf.Tasks[0].Enabled {
		t.Fatalf("expected 1 disabled imported schedule, got %+v (err=%v)", sf, err)
	}
	specs, err := LoadAutoResearchSpecs(dst.Path)
	if err != nil || len(specs) != 1 || specs[0].Config.GPUServer != "" {
		t.Fatalf("expected 1 sanitized autoresearch spec, got %+v (err=%v)", specs, err)
	}

	// Re-apply with skip policy -> all skipped.
	skipped, err := Apply(ctx, ApplyInput{
		ProjectDir:     dst.Path,
		Store:          dst.Store,
		Template:       parsed,
		ConflictPolicy: "skip",
		DryRun:         false,
		Actor:          "admin",
	})
	if err != nil {
		t.Fatalf("Apply skip: %v", err)
	}
	if skipped.Created != 0 || skipped.Skipped < 5 {
		t.Fatalf("expected all items skipped on re-import, got %+v", skipped)
	}

	// Re-apply with rename policy -> renames conflicting items.
	renamed, err := Apply(ctx, ApplyInput{
		ProjectDir:     dst.Path,
		Store:          dst.Store,
		Template:       parsed,
		ConflictPolicy: "rename",
		DryRun:         false,
		Actor:          "admin",
	})
	if err != nil {
		t.Fatalf("Apply rename: %v", err)
	}
	if renamed.Renamed < 5 {
		t.Fatalf("expected >=5 renamed items on conflict rename, got %+v", renamed)
	}
}
