// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestVerifyUnitClaims(t *testing.T) {
	dir := t.TempDir()
	s := reviewStore(t)
	ctx := context.Background()

	// Create a real file in temp dir.
	realFile := filepath.Join(dir, "report.md")
	if err := os.WriteFile(realFile, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	missingFile := filepath.Join(dir, "missing.md")

	// Create target unit with explicit anchor {#results}.
	targetUID := mkUnit(t, s, pyjson.NewObject(
		"type", "artifact",
		"title", "Target Artifact",
		"body", "## Results {#results}\n\nData here.",
	), "agent:test")

	// Create unit under review referencing valid & broken claims plus inline code paths that must be ignored.
	body := "## Summary {#summary}\n\n" +
		"- Valid ref: [[" + targetUID + "#results]]\n" +
		"- Broken unit: [[T-9999]]\n" +
		"- Broken anchor: [[" + targetUID + "#nonexistent]]\n" +
		"- Missing media: ![img](media:99999)\n" +
		"- Real file: [report](file://" + realFile + ")\n" +
		"- Missing file: [gone](file://" + missingFile + ")\n" +
		"- Inline code ignored: `/definitely/not/a/real/path.txt` and `[[T-8888]]`\n" +
		"- Stale runtime: 后台训练正在运行 s_20261209deadbeef 和 gpu_job01\n" +
		"- Live runtime: still running s_20261209live0001\n"

	uid := mkUnit(t, s, pyjson.NewObject(
		"type", "artifact",
		"title", "Delivery Report",
		"body", body,
	), "agent:test")

	rep, err := s.VerifyUnitClaims(ctx, uid, "Check [Summary](#summary) and [Bad](#nope)", ClaimCheckOptions{
		SessionStatus: func(id string) (string, bool) {
			if id == "s_20261209live0001" {
				return "running", true
			}
			if id == "s_20261209deadbeef" {
				return "stopped", true
			}
			return "", false
		},
		GPUJobStatus: func(id string) (string, bool) {
			if id == "gpu_job01" {
				return "failed", true
			}
			return "", false
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Value("ok") != false {
		t.Fatalf("expected ok=false when errors/warnings exist, got %v", rep)
	}
	summary := rep.Value("summary").(*pyjson.Object)
	if summary.Value("errors").(int) < 4 {
		t.Fatalf("expected at least 4 hard errors (T-9999, nonexistent anchor, media:99999, #nope), got %v", summary)
	}
	if summary.Value("warnings").(int) < 3 {
		t.Fatalf("expected at least 3 warnings (missing file, stopped session, failed gpu job), got %v", summary)
	}
	// Ensure inline code [[T-8888]] was ignored.
	for _, raw := range rep.Value("items").([]any) {
		it := raw.(*pyjson.Object)
		if pyjson.Str(it.Value("target")) == "T-8888" {
			t.Fatalf("inline code reference [[T-8888]] should have been ignored")
		}
	}
}
