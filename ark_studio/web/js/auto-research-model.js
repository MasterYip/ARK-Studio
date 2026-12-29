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
      budget: { max_rounds: 10, max_gpu_hours: 8, max_tokens: 0, stall_window: 3, delta: 0.005, beta0: 0, beta1: 0.5 },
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
      budget: { max_rounds: 8, max_gpu_hours: 4, max_tokens: 0, stall_window: 3, delta: 0.015, beta0: 0, beta1: 0.5 },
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
      budget: { max_rounds: 8, max_gpu_hours: 2, max_tokens: 0, stall_window: 3, delta: 0.5, beta0: 0, beta1: 0.25 },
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
 * Discarded/rejected points are hidden by default so outliers do not flatten the axis.
 */
export function buildConvergenceSeries(entries = [], { direction = "", baselineScore = null, targetScore = null, includeDiscarded = false } = {}) {
  const all = (entries || [])
    .filter((e) => e && Number.isFinite(Number(e.score)))
    .map((e, idx) => ({
      _idx: idx,
      round: Number.isInteger(e.round) ? e.round : (Number.isInteger(e.round_index) ? e.round_index : idx + 1),
      score: Number(e.score),
      verdict: String(e.verdict || "").toLowerCase() || "pending",
      metric: String(e.metric || "").trim(),
      direction: String(e.direction || "").toLowerCase(),
      variant: String(e.variant || "").trim(),
    }))
    .sort((a, b) => (a.round - b.round) || (a._idx - b._idx))
    .map(({ _idx, ...rest }) => rest);
  if (!all.length) return null;

  const isDiscarded = (v) => v === "discard" || v === "rejected";
  const discardedCount = all.filter((v) => isDiscarded(v.verdict)).length;
  const showDiscarded = Boolean(includeDiscarded);
  const visible = showDiscarded ? all : all.filter((v) => !isDiscarded(v.verdict));

  const effDir = direction || visible.find((v) => v.direction)?.direction || all.find((v) => v.direction)?.direction || "higher_is_better";
  const metric = visible.find((v) => v.metric)?.metric || all.find((v) => v.metric)?.metric || "score";
  const baseNum = baselineScore != null && baselineScore !== "" && Number.isFinite(Number(baselineScore)) ? Number(baselineScore) : null;
  const targetNum = targetScore != null && targetScore !== "" && Number.isFinite(Number(targetScore)) ? Number(targetScore) : null;

  if (!visible.length) {
    return {
      metric,
      direction: effDir,
      points: [],
      discardedCount,
      includeDiscarded: showDiscarded,
      bestScore: baseNum,
      targetScore: targetNum,
      baselineScore: baseNum,
      minY: 0,
      maxY: 1,
    };
  }

  const lower = effDir === "lower_is_better";
  const isBetter = (a, b) => (lower ? a < b : a > b);

  let best = baseNum != null ? baseNum : visible[0].score;
  const points = [];
  for (const item of visible) {
    const kept = item.verdict === "keep" || item.verdict === "accepted" || item.verdict === "baseline" || item.verdict === "pending";
    if (kept && isBetter(item.score, best)) best = item.score;
    points.push({ ...item, best });
  }

  const allY = points.flatMap((p) => [p.score, p.best]);
  if (baseNum != null) allY.push(baseNum);
  if (targetNum != null) allY.push(targetNum);
  let minY = Math.min(...allY);
  let maxY = Math.max(...allY);
  const pad = maxY === minY ? Math.max(Math.abs(maxY) * 0.05, 0.05) : (maxY - minY) * 0.14;
  minY -= pad;
  maxY += pad;

  return {
    metric,
    direction: effDir,
    points,
    discardedCount,
    includeDiscarded: showDiscarded,
    bestScore: best,
    targetScore: targetNum,
    baselineScore: baseNum,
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
 * Format an integer token budget as millions ("M") for UI display, trimming
 * trailing zeros and float noise. Zero, empty, or invalid inputs render as "0".
 */
export function tokensToMillions(tokens) {
  if (tokens === "" || tokens === null || tokens === undefined) return "0";
  const n = Number(tokens);
  if (!Number.isFinite(n) || n <= 0) return "0";
  return (n / 1_000_000).toFixed(6).replace(/\.?0+$/, "") || "0";
}

/**
 * Convert a UI budget expressed in millions ("M") back to exact integer tokens.
 * Blank/null/undefined returns "" so callers can apply fallback; negative or
 * non-finite values return NaN so form validation flags "max_tokens".
 */
export function millionsToTokens(valM) {
  if (valM === null || valM === undefined) return "";
  if (typeof valM === "string" && !valM.trim()) return "";
  const n = Number(valM);
  if (!Number.isFinite(n) || n < 0) return NaN;
  const out = Math.round(n * 1_000_000);
  return Object.is(out, -0) ? 0 : out;
}

/**
 * Validate 4-element Auto-Research setup/update form and normalize into server payload.
 * When isUpdate is true, emits a /config patch payload (omitting metric, direction,
 * editable_paths, create_worktree, launch_session; sending target_score: null when cleared).
 */
export function validateAutoResearchForm(form = {}, { existingConfig = null, isUpdate = false } = {}) {
  const errors = [];
  const ec = existingConfig && typeof existingConfig === "object" ? existingConfig : null;
  const eb = ec?.budget && typeof ec.budget === "object" ? ec.budget : {};
  const isUnset = (v) => v === "" || v === null || v === undefined;
  const optNum = (v, fallback) => (isUnset(v) ? fallback : Number(v));

  const metric = String(form.metric ?? ec?.metric ?? "").trim();
  const direction = String(form.direction ?? ec?.direction ?? "higher_is_better").trim().toLowerCase();
  const evalCommand = String(form.eval_command === undefined && isUpdate ? (ec?.eval_command ?? "") : (form.eval_command ?? "")).trim();
  const baselineScore = form.baseline_score === undefined && isUpdate
    ? Number(ec?.baseline_score ?? 0)
    : Number(form.baseline_score);
  const baselineCost = optNum(form.baseline_cost, Number(ec?.baseline_cost ?? 0));
  const maxRounds = form.max_rounds === undefined && isUpdate ? Number(eb.max_rounds ?? 10) : Number(form.max_rounds);
  const maxGPUHours = form.max_gpu_hours === undefined && isUpdate ? Number(eb.max_gpu_hours ?? 8) : Number(form.max_gpu_hours);
  const maxTokens = optNum(form.max_tokens, Number(eb.max_tokens ?? 0));
  const maxUSD = optNum(form.max_usd, Number(eb.max_usd ?? 0));
  const stallWindow = optNum(form.stall_window, eb.stall_window ?? 3);
  const delta = optNum(form.delta, eb.delta ?? 0.005);
  const beta0 = optNum(form.beta0, eb.beta0 ?? 0);
  const beta1 = optNum(form.beta1, eb.beta1 ?? 0.5);
  const bMin = optNum(form.b_min, eb.b_min ?? 1);
  const bMax = optNum(form.b_max, eb.b_max ?? 3);
  const hasEvalTimeout = !isUnset(form.eval_timeout_sec);
  const evalTimeoutSec = hasEvalTimeout ? Number(form.eval_timeout_sec) : Number(ec?.eval_timeout_sec ?? 0);
  const gpuCount = optNum(form.gpu_count, Number(ec?.gpu_count ?? 0));
  const hasTarget = !isUnset(form.target_score);
  const targetScore = hasTarget ? Number(form.target_score) : null;

  if (!isUpdate) {
    if (!metric) errors.push("metric");
    if (direction !== "higher_is_better" && direction !== "lower_is_better") errors.push("direction");
  }
  if (!evalCommand) errors.push("eval_command");
  if (!Number.isFinite(baselineScore)) errors.push("baseline_score");
  if (!Number.isFinite(baselineCost) || baselineCost < 0) errors.push("baseline_cost");
  if (!Number.isFinite(maxRounds) || !Number.isInteger(maxRounds) || maxRounds < 1) errors.push("max_rounds");
  if (!Number.isFinite(maxGPUHours) || maxGPUHours <= 0) errors.push("max_gpu_hours");
  if (!Number.isFinite(maxTokens) || maxTokens < 0) errors.push("max_tokens");
  if (!Number.isFinite(maxUSD) || maxUSD < 0) errors.push("max_usd");
  if (!Number.isFinite(stallWindow) || !Number.isInteger(stallWindow) || stallWindow < 0) errors.push("stall_window");
  if (!Number.isFinite(delta) || delta < 0) errors.push("delta");
  if (!Number.isFinite(beta0) || beta0 < 0) errors.push("beta0");
  if (!Number.isFinite(beta1) || beta1 < 0) errors.push("beta1");
  if (!Number.isFinite(bMin) || !Number.isInteger(bMin) || bMin < 1) errors.push("b_min");
  if (!Number.isFinite(bMax) || !Number.isInteger(bMax) || bMax < 1 || (Number.isInteger(bMin) && bMax < bMin)) errors.push("b_max");
  if (hasEvalTimeout && (!Number.isFinite(evalTimeoutSec) || !Number.isInteger(evalTimeoutSec) || evalTimeoutSec < 1 || evalTimeoutSec > 600)) {
    errors.push("eval_timeout_sec");
  }
  if (!Number.isFinite(gpuCount) || !Number.isInteger(gpuCount) || gpuCount < 0) errors.push("gpu_count");
  if (hasTarget && !Number.isFinite(targetScore)) errors.push("target_score");

  const editablePaths = Array.isArray(form.editable_paths) ? form.editable_paths : splitPathList(form.editable_paths);
  const readonlyRaw = form.readonly_paths === undefined && isUpdate ? (ec?.readonly_paths || []) : form.readonly_paths;
  const readonlyPaths = Array.isArray(readonlyRaw) ? readonlyRaw : splitPathList(readonlyRaw);
  const evalCwd = String(form.eval_cwd === undefined && isUpdate ? (ec?.eval_cwd ?? "") : (form.eval_cwd ?? "")).trim();
  const serverEvalEnabled = form.server_eval_enabled === undefined
    ? Boolean(ec?.server_eval_enabled)
    : Boolean(form.server_eval_enabled);
  const autoApproveRounds = form.auto_approve_rounds === undefined
    ? ec?.auto_approve_rounds !== false
    : form.auto_approve_rounds !== false;
  const platform = String(form.platform === undefined && isUpdate ? (ec?.platform ?? "") : (form.platform ?? "")).trim();
  const model = String(form.model === undefined && isUpdate ? (ec?.model ?? "") : (form.model ?? "")).trim();
  const gpuServer = String(form.gpu_server === undefined && isUpdate ? (ec?.gpu_server ?? "") : (form.gpu_server ?? "")).trim();
  const rawPerms = form.agent_permissions && typeof form.agent_permissions === "object"
    ? form.agent_permissions
    : (ec?.agent_permissions && typeof ec.agent_permissions === "object" ? ec.agent_permissions : {});
  const agentPermissions = {
    allow_stall_and_tuning: Boolean(rawPerms.allow_stall_and_tuning),
    allow_budget_and_target: Boolean(rawPerms.allow_budget_and_target),
  };

  const budget = {
    max_rounds: Number.isFinite(maxRounds) ? Math.round(maxRounds) : 10,
    max_gpu_hours: Number.isFinite(maxGPUHours) ? maxGPUHours : 8,
    max_tokens: Number.isFinite(maxTokens) ? Math.round(maxTokens) : 0,
    max_usd: Number.isFinite(maxUSD) ? maxUSD : 0,
    stall_window: Number.isFinite(stallWindow) ? Math.round(stallWindow) : 3,
    delta: Number.isFinite(delta) ? delta : 0.005,
    beta0: Number.isFinite(beta0) ? beta0 : 0,
    beta1: Number.isFinite(beta1) ? beta1 : 0.5,
    b_min: Number.isFinite(bMin) ? Math.round(bMin) : 1,
    b_max: Number.isFinite(bMax) ? Math.round(bMax) : 3,
  };

  const common = {
    eval_command: evalCommand,
    baseline_score: Number.isFinite(baselineScore) ? baselineScore : 0,
    baseline_cost: Number.isFinite(baselineCost) ? baselineCost : 0,
    readonly_paths: readonlyPaths,
    auto_approve_rounds: autoApproveRounds,
    eval_cwd: evalCwd,
    server_eval_enabled: serverEvalEnabled,
    platform,
    model,
    gpu_server: gpuServer,
    gpu_count: Number.isFinite(gpuCount) ? Math.round(gpuCount) : 0,
    agent_permissions: agentPermissions,
    budget,
  };
  if (Number.isInteger(evalTimeoutSec) && evalTimeoutSec >= 1 && evalTimeoutSec <= 600) {
    common.eval_timeout_sec = evalTimeoutSec;
  }

  const payload = isUpdate
    ? {
      ...common,
      target_score: hasTarget && Number.isFinite(targetScore) ? targetScore : null,
    }
    : {
      metric,
      direction,
      editable_paths: editablePaths,
      target_score: hasTarget && Number.isFinite(targetScore) ? targetScore : undefined,
      launch_session: Boolean(form.launch_session),
      create_worktree: Boolean(form.create_worktree),
      ...common,
    };

  return { ok: errors.length === 0, errors, payload };
}

export const AUTO_RESEARCH_POLL_MS = 15000;

const NON_TERMINAL_STATUSES = new Set([
  "proposing",
  "screening",
  "evaluating",
  "judging",
  "waiting_human",
  "paused",
]);

/**
 * Return true when an Auto-Research run is in a non-terminal state that should
 * continue lightweight polling while its strip is mounted in the DOM.
 */
export function isAutoResearchNonTerminal(run) {
  if (!run || typeof run !== "object") return false;
  return NON_TERMINAL_STATUSES.has(String(run.status || "").trim().toLowerCase());
}

/**
 * Determine whether a session owns / participates in a unit's RRSI loop:
 * true only if it is the run's active_session_id or appears as session_id /
 * judge_session_id on any recorded round.
 */
export function sessionOwnsAutoResearch(session, run, rounds = []) {
  const sid = String(session?.id || "").trim();
  if (!sid || !run || typeof run !== "object") return false;
  if (String(run.active_session_id || "").trim() === sid) return true;
  const list = Array.isArray(rounds) ? rounds : [];
  return list.some((r) => {
    if (!r || typeof r !== "object") return false;
    return String(r.session_id || "").trim() === sid || String(r.judge_session_id || "").trim() === sid;
  });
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

/**
 * Extract normalized display metadata for an expanded Auto-Research round card.
 */
export function buildRoundCardDetails(rd = {}) {
  const r = rd && typeof rd === "object" ? rd : {};
  const hypothesis = String(r.hypothesis || "").trim();
  const diffSummary = String(r.diff_summary || "").trim();
  const files = Array.isArray(r.changed_files) ? r.changed_files.filter(Boolean) : [];
  const gpuHours = Number(r.gpu_hours);
  const tokensSpent = Number(r.tokens_spent);
  return {
    gpuJobId: String(r.gpu_job_id || "").trim(),
    changedFilesCount: files.length,
    hypothesis,
    diffSummary: diffSummary && diffSummary !== hypothesis ? diffSummary : "",
    gpuHours: Number.isFinite(gpuHours) && gpuHours > 0 ? `${gpuHours.toFixed(gpuHours >= 1 ? 2 : 3).replace(/0+$/, "").replace(/\.$/, "")} GPUh` : "",
    tokensSpent: Number.isFinite(tokensSpent) && tokensSpent > 0 ? `${Math.round(tokensSpent).toLocaleString()} tok` : "",
    stopReason: String(r.stop_reason || "").trim(),
    stderrTail: String(r.stderr_tail || "").trim(),
  };
}
