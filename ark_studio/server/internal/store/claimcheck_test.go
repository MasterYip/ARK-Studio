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

func TestVerifyUnitClaimsArkMetrics(t *testing.T) {
	dir := t.TempDir()
	s := reviewStore(t)
	ctx := context.Background()

	taskArt := filepath.Join(dir, "round1.json")
	logFile := filepath.Join(dir, "train.log")
	if err := os.WriteFile(taskArt, []byte(`{"val_bpb":1.21}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logFile, []byte("done"), 0o600); err != nil {
		t.Fatal(err)
	}
	missingArt := filepath.Join(dir, "missing.json")

	opts := ClaimCheckOptions{
		ResolveTaskPath: func(logical string) (string, bool) {
			if logical == "task:artifacts/round1.json" {
				return taskArt, true
			}
			if logical == "task:artifacts/missing.json" {
				return missingArt, true
			}
			return "", false
		},
		GPUJobStatus: func(id string) (string, bool) {
			switch id {
			case "gpu_done_001":
				return "completed", true
			case "gpu_fail_002":
				return "failed", true
			case "gpu_run_003":
				return "running", true
			default:
				return "", false
			}
		},
	}

	// 1. Valid ark-metrics block with completed GPU job and existing task/file paths.
	okBody := "## Round 1\n\n```ark-metrics\n" +
		`{"round":1,"metric":"val_bpb","score":1.21,"direction":"lower_is_better","verdict":"keep","gpu_job_id":"gpu_done_001","artifact_path":"task:artifacts/round1.json","log_path":"file://` + logFile + `"}` +
		"\n```\n\n```json\n{\"not_an_ark_metrics_block\": \"ignored\"}\n```\n"
	okUID := mkUnit(t, s, pyjson.NewObject("type", "experiment", "title", "Valid Metrics", "body", okBody), "agent:test")
	rep, err := s.VerifyUnitClaims(ctx, okUID, "", opts)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Value("ok") != true {
		t.Fatalf("expected valid ark-metrics unit ok=true, got %v", rep)
	}
	entries, parseErrs := ParseArkMetrics(okBody)
	if len(parseErrs) != 0 || len(entries) != 1 || entries[0].Score == nil || *entries[0].Score != 1.21 {
		t.Fatalf("ParseArkMetrics mismatch: entries=%+v errs=%v", entries, parseErrs)
	}

	// 2. Hallucinated GPU job, failed GPU job, keep-while-running, missing task artifact, malformed JSON, missing score.
	badBody := "## Hallucinated & Broken Rounds\n\n" +
		"```ark-metrics\n" +
		`[{"round":1,"metric":"val_bpb","score":1.10,"direction":"lower_is_better","verdict":"keep","gpu_job_id":"gpu_fake_999","artifact_path":"task:artifacts/missing.json"},` +
		`{"round":2,"metric":"val_bpb","score":1.09,"direction":"lower_is_better","verdict":"keep","gpu_job_id":"gpu_fail_002"},` +
		`{"round":3,"metric":"val_bpb","score":1.08,"direction":"lower_is_better","verdict":"keep","gpu_job_id":"gpu_run_003"},` +
		`{"round":4,"metric":"val_bpb","direction":"bogus"}]` +
		"\n```\n\n```ark-metrics\n{not valid json\n```\n"
	badUID := mkUnit(t, s, pyjson.NewObject("type", "experiment", "title", "Broken Metrics", "body", badBody), "agent:test")
	badRep, err := s.VerifyUnitClaims(ctx, badUID, "", opts)
	if err != nil {
		t.Fatal(err)
	}
	if badRep.Value("ok") != false {
		t.Fatalf("expected broken ark-metrics ok=false, got %v", badRep)
	}
	badSummary := badRep.Value("summary").(*pyjson.Object)
	// Expect hard errors for: gpu_fake_999, missing artifact, gpu_fail_002, gpu_run_003 (keep), missing score, bogus direction, invalid json (>=7 errors).
	if badSummary.Value("errors").(int) < 7 {
		t.Fatalf("expected at least 7 hard errors on broken ark-metrics, got %v\nitems=%v", badSummary, badRep.Value("items"))
	}

	// 3. Running GPU job with verdict="running" emits a warning, not a hard error.
	runBody := "```ark-metrics\n" +
		`{"round":1,"metric":"val_bpb","score":1.20,"direction":"lower_is_better","verdict":"running","gpu_job_id":"gpu_run_003"}` +
		"\n```\n"
	runUID := mkUnit(t, s, pyjson.NewObject("type", "experiment", "title", "In-Progress Metric", "body", runBody), "agent:test")
	runRep, err := s.VerifyUnitClaims(ctx, runUID, "", opts)
	if err != nil {
		t.Fatal(err)
	}
	runSum := runRep.Value("summary").(*pyjson.Object)
	if runSum.Value("errors").(int) != 0 || runSum.Value("warnings").(int) != 1 {
		t.Fatalf("expected 0 errors and 1 warning for running verdict, got %v", runSum)
	}
}
