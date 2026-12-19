// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure data model for Auto-Research / RRSI mode (T-0713):
//   - 4-element preset templates & form validation
//   - fenced ```ark-metrics JSON block parser (mirrors Go store.ParseArkMetrics)
//   - convergence series & running best envelope S* calculation for SVG charts
//   - compact status strip formatting

export const AUTO_RESEARCH_PRESETS = [
  {
    id: "ml-val-bpb",
    labelKey: "auto_research.preset.ml_val_bpb",
    config: {
      metric: "val_bpb",
      direction: "lower_is_better",
      eval_command: "bash autoresearch/eval.sh",
      baseline_score: 1.25,
      baseline_cost: 100,
      editable_paths: ["train.py", "model/"],
      readonly_paths: ["autoresearch/eval.sh", "data/heldout/"],
      target_score: 1.15,
      auto_approve_rounds: true,
      budget: { max_rounds: 10, max_gpu_hours: 8, max_tokens: 2000000, stall_window: 3, delta: 0.005, beta0: 0, beta1: 0.5 },
    },
  },
  {
    id: "agent-benchmark",
    labelKey: "auto_research.preset.agent_benchmark",
    config: {
      metric: "pass_rate",
      direction: "higher_is_better",
      eval_command: "pytest -q benchmarks/eval_suite.py",
      baseline_score: 0.65,
      baseline_cost: 120000,
      editable_paths: ["src/", "prompts/"],
      readonly_paths: ["benchmarks/eval_suite.py", "tests/heldout/"],
      target_score: 0.85,
      auto_approve_rounds: true,
      budget: { max_rounds: 8, max_gpu_hours: 4, max_tokens: 1500000, stall_window: 3, delta: 0.015, beta0: 0, beta1: 0.5 },
    },
  },
  {
    id: "systems-latency",
    labelKey: "auto_research.preset.systems_latency",
    config: {
      metric: "p95_ms",
      direction: "lower_is_better",
      eval_command: "bash scripts/bench_p95.sh",
      baseline_score: 45,
      baseline_cost: 100,
      editable_paths: ["internal/", "pkg/"],
      readonly_paths: ["scripts/bench_p95.sh", "testdata/"],
      target_score: 25,
      auto_approve_rounds: true,
      budget: { max_rounds: 8, max_gpu_hours: 2, max_tokens: 1000000, stall_window: 3, delta: 0.5, beta0: 0, beta1: 0.25 },
    },
  },
];

/**
 * Parse fenced ```ark-metrics (or ```ark_metrics) JSON blocks from markdown body.
 * Returns normalized entries with numeric scores in order of appearance.
 */
export function parseArkMetricsBlocks(markdown = "") {
  const text = String(markdown || "");
  if (!/ark[-_]metrics/i.test(text)) return [];
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  const openRe = /^[ \t]{0,3}(`{3,}|~{3,})[ \t]*([A-Za-z0-9_-]*)(?:[ \t]+.*)?$/;
  let inFence = false;
  let fenceChar = "";
  let fenceLen = 0;
  let capturing = false;
  let buf = [];
  const out = [];

  for (const line of lines) {
    if (!inFence) {
      const m = openRe.exec(line);
      if (!m) continue;
      inFence = true;
      fenceChar = m[1][0];
      fenceLen = m[1].length;
      const lang = String(m[2] || "").trim().toLowerCase();
      capturing = lang === "ark-metrics" || lang === "ark_metrics";
      buf = [];
      continue;
    }
    const trimmed = line.trim();
    if (trimmed.length >= fenceLen && [...trimmed].every((ch) => ch === fenceChar)) {
      if (capturing) {
        const raw = buf.join("\n").trim();
        if (raw) {
          try {
            const parsed = JSON.parse(raw);
            const list = Array.isArray(parsed) ? parsed : (parsed && typeof parsed === "object" ? [parsed] : []);
            for (const item of list) {
              if (!item || typeof item !== "object") continue;
              const score = Number(item.score);
              if (!Number.isFinite(score)) continue;
              out.push({
                round: Number.isInteger(item.round) ? item.round : out.length + 1,
                metric: String(item.metric || "").trim() || "score",
                direction: String(item.direction || "").trim().toLowerCase() === "lower_is_better"
                  ? "lower_is_better" : "higher_is_better",
                score,
                cost: Number.isFinite(Number(item.cost)) ? Number(item.cost) : null,
                verdict: String(item.verdict || "").trim().toLowerCase() || "pending",
                gpu_job_id: String(item.gpu_job_id || "").trim(),
                commit: String(item.commit || "").trim(),
              });
            }
          } catch {
            // Ignore malformed JSON blocks in chart rendering; claimcheck flags them explicitly.
          }
        }
      }
      inFence = false;
      capturing = false;
      buf = [];
      continue;
    }
    if (capturing) buf.push(line);
  }
  return out;
}

/**
 * Compute convergence curve points and running best envelope S* for SVG rendering.
 */
export function buildConvergenceSeries(entries = [], { direction = "", baselineScore = null, targetScore = null } = {}) {
  const valid = (entries || [])
    .filter((e) => e && Number.isFinite(Number(e.score)))
    .map((e, idx) => ({
      round: Number.isInteger(e.round) ? e.round : (Number.isInteger(e.round_index) ? e.round_index : idx + 1),
      score: Number(e.score),
      verdict: String(e.verdict || "").toLowerCase() || "pending",
      metric: String(e.metric || "").trim(),
      direction: String(e.direction || "").toLowerCase(),
      variant: String(e.variant || "").trim(),
    }));
  if (!valid.length) return null;

  const effDir = direction || valid.find((v) => v.direction)?.direction || "higher_is_better";
  const lower = effDir === "lower_is_better";
  const metric = valid.find((v) => v.metric)?.metric || "score";
  const isBetter = (a, b) => (lower ? a < b : a > b);

  let best = Number.isFinite(Number(baselineScore)) ? Number(baselineScore) : valid[0].score;
  const points = [];
  for (const item of valid) {
    const kept = item.verdict === "keep" || item.verdict === "accepted" || item.verdict === "baseline" || item.verdict === "pending";
    if (kept && isBetter(item.score, best)) best = item.score;
    points.push({ ...item, best });
  }

  const allY = points.flatMap((p) => [p.score, p.best]);
  if (Number.isFinite(Number(baselineScore))) allY.push(Number(baselineScore));
  if (Number.isFinite(Number(targetScore))) allY.push(Number(targetScore));
  let minY = Math.min(...allY);
  let maxY = Math.max(...allY);
  const pad = maxY === minY ? Math.max(Math.abs(maxY) * 0.05, 0.05) : (maxY - minY) * 0.14;
  minY -= pad;
  maxY += pad;

  return {
    metric,
    direction: effDir,
    points,
    bestScore: best,
    targetScore: Number.isFinite(Number(targetScore)) ? Number(targetScore) : null,
    baselineScore: Number.isFinite(Number(baselineScore)) ? Number(baselineScore) : null,
    minY,
    maxY,
  };
}

export function splitPathList(raw = "") {
  return String(raw || "")
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

/**
 * Validate 4-element Auto-Research setup form and normalize into server payload.
 */
export function validateAutoResearchForm(form = {}) {
  const errors = [];
  const metric = String(form.metric || "").trim();
  const direction = String(form.direction || "higher_is_better").trim().toLowerCase();
  const evalCommand = String(form.eval_command || "").trim();
  const baselineScore = Number(form.baseline_score);
  const baselineCost = form.baseline_cost === "" || form.baseline_cost == null ? 0 : Number(form.baseline_cost);
  const maxRounds = Number(form.max_rounds);
  const maxGPUHours = Number(form.max_gpu_hours);
  const maxTokens = Number(form.max_tokens);
  const stallWindow = form.stall_window === "" || form.stall_window == null ? 3 : Number(form.stall_window);
  const delta = form.delta === "" || form.delta == null ? 0.005 : Number(form.delta);
  const hasTarget = form.target_score !== "" && form.target_score != null;
  const targetScore = hasTarget ? Number(form.target_score) : null;

  if (!metric) errors.push("metric");
  if (direction !== "higher_is_better" && direction !== "lower_is_better") errors.push("direction");
  if (!evalCommand) errors.push("eval_command");
  if (!Number.isFinite(baselineScore)) errors.push("baseline_score");
  if (!Number.isFinite(maxRounds) || maxRounds < 1) errors.push("max_rounds");
  if (!Number.isFinite(maxGPUHours) || maxGPUHours <= 0) errors.push("max_gpu_hours");
  if (!Number.isFinite(maxTokens) || maxTokens <= 0) errors.push("max_tokens");
  if (hasTarget && !Number.isFinite(targetScore)) errors.push("target_score");

  const editablePaths = Array.isArray(form.editable_paths) ? form.editable_paths : splitPathList(form.editable_paths);
  const readonlyPaths = Array.isArray(form.readonly_paths) ? form.readonly_paths : splitPathList(form.readonly_paths);

  return {
    ok: errors.length === 0,
    errors,
    payload: {
      metric,
      direction,
      eval_command: evalCommand,
      baseline_score: Number.isFinite(baselineScore) ? baselineScore : 0,
      baseline_cost: Number.isFinite(baselineCost) ? baselineCost : 0,
      editable_paths: editablePaths,
      readonly_paths: readonlyPaths,
      target_score: hasTarget && Number.isFinite(targetScore) ? targetScore : undefined,
      auto_approve_rounds: form.auto_approve_rounds !== false,
      platform: String(form.platform || "").trim(),
      launch_session: Boolean(form.launch_session),
      create_worktree: Boolean(form.create_worktree),
      budget: {
        max_rounds: Number.isFinite(maxRounds) ? Math.round(maxRounds) : 10,
        max_gpu_hours: Number.isFinite(maxGPUHours) ? maxGPUHours : 8,
        max_tokens: Number.isFinite(maxTokens) ? Math.round(maxTokens) : 2000000,
        stall_window: Number.isFinite(stallWindow) ? Math.round(stallWindow) : 3,
        delta: Number.isFinite(delta) ? delta : 0.005,
        beta0: 0,
        beta1: 0.5,
      },
    },
  };
}

export function statusTone(status = "") {
  switch (String(status || "").toLowerCase()) {
    case "proposing":
    case "screening":
    case "evaluating":
    case "judging":
      return "active";
    case "waiting_human":
      return "warn";
    case "completed":
      return "ok";
    case "paused":
    case "stopped":
    default:
      return "muted";
  }
}

export function fmtScore(v) {
  if (v == null || !Number.isFinite(Number(v))) return "—";
  const n = Number(v);
  if (Math.abs(n) >= 100) return n.toFixed(1);
  if (Math.abs(n) >= 10) return n.toFixed(2);
  return n.toFixed(4).replace(/0+$/, "").replace(/\.$/, "");
}
