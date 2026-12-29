// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";

import {
  AUTO_RESEARCH_PRESETS,
  buildConvergenceSeries,
  fmtScore,
  millionsToTokens,
  parseArkMetricsBlocks,
  statusTone,
  tokensToMillions,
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
  assert.equal(lowSeries.discardedCount, 1);
  assert.equal(lowSeries.includeDiscarded, false);
  assert.deepEqual(lowSeries.points.map((p) => p.round), [1, 3]);
  assert.deepEqual(lowSeries.points.map((p) => p.best), [1.22, 1.18]);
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

test("buildConvergenceSeries hides discard/rejected outliers by default, sorts rounds stably, and handles all-discarded empty state", () => {
  assert.equal(buildConvergenceSeries([]), null);
  assert.equal(buildConvergenceSeries([{ round: 1, score: "bad" }]), null);

  const entries = [
    { round: 5, metric: "val_bpb", direction: "lower_is_better", score: 1.19, verdict: "keep" },
    { round: 9, metric: "val_bpb", direction: "lower_is_better", score: 999, verdict: "discard" },
    { round: 1, metric: "val_bpb", direction: "lower_is_better", score: 1.24, verdict: "keep" },
    { round: 3, metric: "val_bpb", direction: "lower_is_better", score: 1.21, verdict: "keep" },
    { round: 4, metric: "val_bpb", direction: "lower_is_better", score: 888, verdict: "rejected" },
  ];

  const hidden = buildConvergenceSeries(entries);
  assert.equal(hidden.discardedCount, 2);
  assert.equal(hidden.includeDiscarded, false);
  assert.deepEqual(hidden.points.map((p) => p.round), [1, 3, 5]);
  assert.equal(hidden.bestScore, 1.19);
  assert.equal(hidden.baselineScore, null);
  assert.equal(hidden.targetScore, null);
  assert.ok(hidden.maxY < 2 && hidden.minY > 1, `outlier polluted Y axis: [${hidden.minY}, ${hidden.maxY}]`);

  const shown = buildConvergenceSeries(entries, { includeDiscarded: true });
  assert.equal(shown.discardedCount, 2);
  assert.equal(shown.includeDiscarded, true);
  assert.deepEqual(shown.points.map((p) => p.round), [1, 3, 4, 5, 9]);
  assert.equal(shown.bestScore, 1.19);
  assert.ok(shown.maxY > 999);

  const allDiscarded = buildConvergenceSeries([
    { round: 2, metric: "p95_ms", direction: "lower_is_better", score: 999, verdict: "discard" },
    { round: 1, metric: "p95_ms", direction: "lower_is_better", score: 500, verdict: "rejected" },
  ]);
  assert.ok(allDiscarded);
  assert.deepEqual(allDiscarded.points, []);
  assert.equal(allDiscarded.discardedCount, 2);
  assert.equal(allDiscarded.includeDiscarded, false);
  assert.equal(allDiscarded.metric, "p95_ms");
  assert.equal(allDiscarded.direction, "lower_is_better");
  assert.equal(allDiscarded.bestScore, null);
  assert.equal(allDiscarded.minY, 0);
  assert.equal(allDiscarded.maxY, 1);

  const allDiscardedWithBase = buildConvergenceSeries(
    [{ round: 1, metric: "p95_ms", score: 999, verdict: "discard" }],
    { baselineScore: 42 },
  );
  assert.equal(allDiscardedWithBase.bestScore, 42);
  assert.equal(allDiscardedWithBase.baselineScore, 42);
});

test("validateAutoResearchForm validates 4 elements and normalizes presets", () => {
  assert.ok(AUTO_RESEARCH_PRESETS.length >= 3);
  const bad = validateAutoResearchForm({ metric: "", eval_command: "", baseline_score: "nan", max_rounds: 0, max_gpu_hours: 0, max_tokens: -1 });
  assert.equal(bad.ok, false);
  assert.ok(bad.errors.includes("metric"));
  assert.ok(bad.errors.includes("eval_command"));
  assert.ok(bad.errors.includes("max_tokens"));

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
  assert.equal(ok.payload.budget.stall_window, 3);
  assert.deepEqual(ok.payload.agent_permissions, {
    allow_stall_and_tuning: false,
    allow_budget_and_target: false,
  });
  assert.equal(statusTone("waiting_human"), "warn");
  assert.equal(fmtScore(1.2300), "1.23");
});

test("validateAutoResearchForm handles stall_window=0, advanced bounds, and update patch payloads", () => {
  const baseForm = {
    metric: "val_bpb",
    direction: "lower_is_better",
    eval_command: "bash eval.sh",
    baseline_score: "1.25",
    max_rounds: "10",
    max_gpu_hours: "8",
    max_tokens: "2000000",
  };

  for (const zero of [0, "0"]) {
    const res = validateAutoResearchForm({ ...baseForm, stall_window: zero });
    assert.equal(res.ok, true);
    assert.equal(res.payload.budget.stall_window, 0);
  }
  assert.equal(validateAutoResearchForm({ ...baseForm, stall_window: "" }).payload.budget.stall_window, 3);

  const badBounds = validateAutoResearchForm({
    ...baseForm,
    stall_window: "-1",
    max_usd: "-5",
    b_min: "0",
    b_max: "2",
    eval_timeout_sec: "999",
    gpu_count: "-1",
  });
  assert.equal(badBounds.ok, false);
  for (const f of ["stall_window", "max_usd", "b_min", "eval_timeout_sec", "gpu_count"]) {
    assert.ok(badBounds.errors.includes(f), `missing error ${f}: ${badBounds.errors}`);
  }
  assert.ok(validateAutoResearchForm({ ...baseForm, b_min: "4", b_max: "2" }).errors.includes("b_max"));
  assert.ok(validateAutoResearchForm({ ...baseForm, stall_window: "1.5" }).errors.includes("stall_window"));

  const existingConfig = {
    metric: "val_bpb",
    direction: "lower_is_better",
    eval_command: "bash eval.sh",
    eval_timeout_sec: 120,
    eval_cwd: "exp/",
    server_eval_enabled: true,
    baseline_score: 1.25,
    baseline_cost: 42,
    readonly_paths: ["eval.sh"],
    target_score: 1.1,
    platform: "codex",
    model: "o3",
    gpu_server: "h200-a",
    gpu_count: 4,
    agent_permissions: { allow_stall_and_tuning: true, allow_budget_and_target: false },
    budget: { max_rounds: 6, max_gpu_hours: 4, max_tokens: 500000, max_usd: 12, stall_window: 0, delta: 0.01, beta0: 0.2, beta1: 0.3, b_min: 2, b_max: 4 },
  };
  const upd = validateAutoResearchForm({ target_score: "" }, { existingConfig, isUpdate: true });
  assert.equal(upd.ok, true);
  assert.equal("metric" in upd.payload, false);
  assert.equal("direction" in upd.payload, false);
  assert.equal("editable_paths" in upd.payload, false);
  assert.equal("create_worktree" in upd.payload, false);
  assert.equal("launch_session" in upd.payload, false);
  assert.equal(upd.payload.target_score, null);
  assert.equal(upd.payload.eval_timeout_sec, 120);
  assert.equal(upd.payload.eval_cwd, "exp/");
  assert.equal(upd.payload.server_eval_enabled, true);
  assert.equal(upd.payload.gpu_count, 4);
  assert.deepEqual(upd.payload.readonly_paths, ["eval.sh"]);
  assert.equal(upd.payload.budget.stall_window, 0);
  assert.equal(upd.payload.budget.max_usd, 12);
  assert.equal(upd.payload.budget.b_min, 2);
  assert.equal(upd.payload.budget.b_max, 4);
  assert.deepEqual(upd.payload.agent_permissions, {
    allow_stall_and_tuning: true,
    allow_budget_and_target: false,
  });
});

test("T-1128: presets default max_tokens to 0, M helpers round-trip cleanly, and form accepts 0 while rejecting negatives", () => {
  for (const preset of AUTO_RESEARCH_PRESETS) {
    assert.equal(preset.config.budget.max_tokens, 0, preset.id);
  }

  assert.equal(tokensToMillions(0), "0");
  assert.equal(tokensToMillions(null), "0");
  assert.equal(tokensToMillions(undefined), "0");
  assert.equal(tokensToMillions(""), "0");
  assert.equal(tokensToMillions(500000), "0.5");
  assert.equal(tokensToMillions(1250000), "1.25");
  assert.equal(tokensToMillions(1500000), "1.5");
  assert.equal(tokensToMillions(2000000), "2");
  assert.equal(tokensToMillions(2500000.0000004), "2.5");

  assert.equal(millionsToTokens(""), "");
  assert.equal(millionsToTokens("   "), "");
  assert.equal(millionsToTokens(null), "");
  assert.equal(millionsToTokens(undefined), "");
  assert.equal(Object.is(millionsToTokens(0), 0), true);
  assert.equal(Object.is(millionsToTokens("0"), 0), true);
  assert.equal(Object.is(millionsToTokens("-0"), 0), true);
  assert.equal(millionsToTokens("0.5"), 500000);
  assert.equal(millionsToTokens("1.25"), 1250000);
  assert.equal(millionsToTokens("1.5"), 1500000);
  assert.equal(millionsToTokens("2"), 2000000);
  assert.equal(millionsToTokens("1.15"), 1150000);
  assert.equal(Number.isNaN(millionsToTokens("-1")), true);
  assert.equal(Number.isNaN(millionsToTokens("abc")), true);

  const baseForm = {
    metric: "val_bpb",
    direction: "lower_is_better",
    eval_command: "bash eval.sh",
    baseline_score: "1.25",
    max_rounds: "10",
    max_gpu_hours: "8",
  };
  for (const val of [0, "0", "", undefined]) {
    const res = validateAutoResearchForm({ ...baseForm, max_tokens: val });
    assert.equal(res.ok, true);
    assert.equal(res.payload.budget.max_tokens, 0);
  }
  const negRes = validateAutoResearchForm({ ...baseForm, max_tokens: -1 });
  assert.equal(negRes.ok, false);
  assert.ok(negRes.errors.includes("max_tokens"));
  const nanRes = validateAutoResearchForm({ ...baseForm, max_tokens: millionsToTokens("-0.5") });
  assert.equal(nanRes.ok, false);
  assert.ok(nanRes.errors.includes("max_tokens"));

  const fallbackUpd = validateAutoResearchForm({ max_tokens: "" }, {
    existingConfig: { eval_command: "bash eval.sh", budget: { max_tokens: 1500000 } },
    isUpdate: true,
  });
  assert.equal(fallbackUpd.ok, true);
  assert.equal(fallbackUpd.payload.budget.max_tokens, 1500000);
});
