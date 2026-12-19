// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";

import {
  AUTO_RESEARCH_PRESETS,
  buildConvergenceSeries,
  fmtScore,
  parseArkMetricsBlocks,
  statusTone,
  validateAutoResearchForm,
} from "../../ark_studio/web/js/auto-research-model.js";

test("parseArkMetricsBlocks extracts single and array fenced JSON blocks and ignores regular json", () => {
  const md = [
    "# Experiment",
    "```json",
    "{\"score\": 999, \"ignored\": true}",
    "```",
    "```ark-metrics",
    "{\"round\":1,\"metric\":\"val_bpb\",\"direction\":\"lower_is_better\",\"score\":1.22,\"verdict\":\"keep\",\"gpu_job_id\":\"gpu_1\"}",
    "```",
    "```ark_metrics",
    "[{\"round\":2,\"metric\":\"val_bpb\",\"direction\":\"lower_is_better\",\"score\":1.24,\"verdict\":\"discard\"},{\"round\":3,\"metric\":\"val_bpb\",\"direction\":\"lower_is_better\",\"score\":1.19,\"verdict\":\"keep\"}]",
    "```",
  ].join("\n");

  const entries = parseArkMetricsBlocks(md);
  assert.equal(entries.length, 3);
  assert.equal(entries[0].score, 1.22);
  assert.equal(entries[0].verdict, "keep");
  assert.equal(entries[1].score, 1.24);
  assert.equal(entries[2].score, 1.19);
});

test("buildConvergenceSeries computes running best envelope S* for lower_is_better and higher_is_better", () => {
  const lowSeries = buildConvergenceSeries(
    [
      { round: 1, metric: "val_bpb", direction: "lower_is_better", score: 1.22, verdict: "keep" },
      { round: 2, metric: "val_bpb", direction: "lower_is_better", score: 1.25, verdict: "discard" },
      { round: 3, metric: "val_bpb", direction: "lower_is_better", score: 1.18, verdict: "keep" },
    ],
    { baselineScore: 1.25, targetScore: 1.15 },
  );
  assert.equal(lowSeries.direction, "lower_is_better");
  assert.equal(lowSeries.bestScore, 1.18);
  assert.deepEqual(lowSeries.points.map((p) => p.best), [1.22, 1.22, 1.18]);
  assert.ok(lowSeries.minY < 1.15 && lowSeries.maxY > 1.25);

  const highSeries = buildConvergenceSeries(
    [
      { round: 1, metric: "acc", direction: "higher_is_better", score: 0.72, verdict: "keep" },
      { round: 2, metric: "acc", direction: "higher_is_better", score: 0.99, verdict: "escalate" },
      { round: 3, metric: "acc", direction: "higher_is_better", score: 0.78, verdict: "keep" },
    ],
    { baselineScore: 0.70 },
  );
  // Escalated/discarded round must NOT advance running best envelope S*
  assert.equal(highSeries.bestScore, 0.78);
  assert.deepEqual(highSeries.points.map((p) => p.best), [0.72, 0.72, 0.78]);
});

test("validateAutoResearchForm validates 4 elements and normalizes presets", () => {
  assert.ok(AUTO_RESEARCH_PRESETS.length >= 3);
  const bad = validateAutoResearchForm({ metric: "", eval_command: "", baseline_score: "nan", max_rounds: 0, max_gpu_hours: 0, max_tokens: 0 });
  assert.equal(bad.ok, false);
  assert.ok(bad.errors.includes("metric"));
  assert.ok(bad.errors.includes("eval_command"));

  const ok = validateAutoResearchForm({
    metric: "val_bpb",
    direction: "lower_is_better",
    eval_command: "bash autoresearch/eval.sh",
    baseline_score: "1.25",
    target_score: "1.15",
    editable_paths: "train.py, model/",
    readonly_paths: "autoresearch/eval.sh\ndata/heldout/",
    max_rounds: "10",
    max_gpu_hours: "8",
    max_tokens: "2000000",
    auto_approve_rounds: true,
    create_worktree: true,
    launch_session: false,
  });
  assert.equal(ok.ok, true);
  assert.deepEqual(ok.payload.editable_paths, ["train.py", "model/"]);
  assert.deepEqual(ok.payload.readonly_paths, ["autoresearch/eval.sh", "data/heldout/"]);
  assert.equal(ok.payload.target_score, 1.15);
  assert.equal(statusTone("waiting_human"), "warn");
  assert.equal(fmtScore(1.2300), "1.23");
});
