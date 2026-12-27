// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, dependency-free widget registry and chart geometry helpers for Home
// and Global MyBoard live runtime panels (T-0237 / T-0239 / T-0240 / D-0099).
import { inverseScaledValue, normalizeScaledValue, smoothCurveValues } from "./token-curve-prefs.js";

export const HOME_WIDGET_REGISTRY = [
  {
    id: "action",
    category: "needs",
    labelKey: "home.widget.action",
    defaultVariant: "action-strip",
    variants: [
      { id: "action-strip", labelKey: "home.widget.variant.action_strip", shortLabelKey: "home.widget.variant.action_strip", icon: "tasks" },
      { id: "health-grid", labelKey: "home.widget.variant.health_grid", shortLabelKey: "home.widget.variant.health_grid", icon: "overview" },
    ],
  },
  {
    id: "agents",
    category: "runtime",
    labelKey: "home.widget.agents",
    defaultVariant: "list",
    variants: [
      { id: "list", labelKey: "home.widget.variant.agent_list", shortLabelKey: "home.widget.variant_short.agent_list", icon: "list" },
      { id: "token-curve", labelKey: "home.widget.variant.token_curve", shortLabelKey: "home.widget.variant_short.token_curve", icon: "activity" },
      { id: "timeline", labelKey: "home.widget.variant.agent_timeline", shortLabelKey: "home.widget.variant_short.agent_timeline", icon: "gantt" },
    ],
  },
  {
    id: "gpu",
    category: "runtime",
    labelKey: "home.widget.gpu",
    defaultVariant: "queue-list",
    variants: [
      { id: "queue-list", labelKey: "home.widget.variant.gpu_list", shortLabelKey: "home.widget.variant_short.gpu_list", icon: "list" },
      { id: "gpu-curve", labelKey: "home.widget.variant.gpu_curve", shortLabelKey: "home.widget.variant_short.gpu_curve", icon: "activity" },
      { id: "gpu-slots", labelKey: "home.widget.variant.gpu_slots", shortLabelKey: "home.widget.variant_short.gpu_slots", icon: "overview" },
    ],
  },
  {
    id: "devices",
    category: "runtime",
    labelKey: "home.widget.devices",
    defaultVariant: "device-list",
    variants: [
      { id: "device-list", labelKey: "home.widget.variant.device_list", shortLabelKey: "home.widget.variant_short.device_list", icon: "list" },
      { id: "device-grid", labelKey: "home.widget.variant.device_grid", shortLabelKey: "home.widget.variant_short.device_grid", icon: "overview" },
    ],
  },
];

const BY_ID = new Map(HOME_WIDGET_REGISTRY.map((w) => [w.id, w]));

export function widgetDef(id) {
  return BY_ID.get(id) || null;
}

export function normalizeVariant(widgetId, variant) {
  const def = BY_ID.get(widgetId);
  if (!def) return "";
  if (def.variants.some((v) => v.id === variant)) return variant;
  return def.defaultVariant;
}

export function loadWidgetVariants(storage, key) {
  let raw = {};
  try {
    raw = JSON.parse(storage?.getItem?.(key) || "{}") || {};
  } catch {
    raw = {};
  }
  const out = {};
  for (const w of HOME_WIDGET_REGISTRY) {
    out[w.id] = normalizeVariant(w.id, raw[w.id]);
  }
  return out;
}

export function saveWidgetVariant(storage, key, widgetId, variant) {
  const current = loadWidgetVariants(storage, key);
  const next = normalizeVariant(widgetId, variant);
  if (!next) return current;
  current[widgetId] = next;
  try {
    storage?.setItem?.(key, JSON.stringify(current));
  } catch { /* storage unavailable */ }
  return current;
}

export function healthMeta(health = "idle") {
  switch (String(health || "idle").toLowerCase()) {
    case "alert":
      return { id: "alert", tone: "bad", labelKey: "pulse.health.alert", icon: "alert" };
    case "attention":
      return { id: "attention", tone: "warn", labelKey: "pulse.health.attention", icon: "clock" };
    case "healthy":
      return { id: "healthy", tone: "ok", labelKey: "pulse.health.healthy", icon: "check" };
    default:
      return { id: "idle", tone: "idle", labelKey: "pulse.health.idle", icon: "spark" };
  }
}

export const AGENT_SERIES_COUNT = 8;

export function sessionSeriesColor(index) {
  const n = ((Number(index) || 0) % AGENT_SERIES_COUNT + AGENT_SERIES_COUNT) % AGENT_SERIES_COUNT;
  return `var(--hw-series-${n})`;
}

export function normalizePulse(pulse, fallback = {}) {
  const p = pulse && typeof pulse === "object" ? pulse : {};
  const nb = p.needs_breakdown || {};
  const ag = p.agents || {};
  const gp = p.gpu || {};
  const rawAgentItems = Array.isArray(ag.items) ? ag.items : [];
  const agentItems = rawAgentItems.map((it, idx) => {
    const tokensTotal = Number(it.tokens) || ((Number(it.tokens_in) || 0) + (Number(it.tokens_out) || 0));
    const tokensIn = Number(it.tokens_in) || (tokensTotal > 0 ? Math.round(tokensTotal * 0.75) : 0);
    const tokensOut = Number(it.tokens_out) || Math.max(0, tokensTotal - tokensIn);
    const colorIdx = it.color_index != null
      ? (((Number(it.color_index) || 0) % AGENT_SERIES_COUNT) + AGENT_SERIES_COUNT) % AGENT_SERIES_COUNT
      : (idx % AGENT_SERIES_COUNT);
    return {
      ...it,
      state: it.state || it.status || "idle",
      provider: it.provider || it.platform || it.agent || "",
      last_at: it.last_at || it.last_activity_at || it.created_at || "",
      subagents_running: Number(it.subagents_running ?? it.subagents) || 0,
      bg_tasks_running: Number(it.bg_tasks_running ?? it.bg_tasks) || 0,
      child_sessions: Number(it.child_sessions) || 0,
      child_sessions_running: Number(it.child_sessions_running) || 0,
      color_index: colorIdx,
      tokens_in: tokensIn,
      tokens_out: tokensOut,
      tokens: tokensTotal,
    };
  });
  const rawGpuServers = Array.isArray(gp.servers) ? gp.servers : [];
  const gpuServers = rawGpuServers.map((srv) => {
    const rawSlots = Array.isArray(srv.slots) ? srv.slots : (Array.isArray(srv.gpus) ? srv.gpus : []);
    const slots = rawSlots.map((slot, idx) => {
      const util = Number(slot.util_pct ?? slot.utilization_pct ?? slot.utilization) || 0;
      const ownUtil = Number(slot.own_util_pct) || 0;
      const mem = Number(slot.mem_pct ?? slot.occupancy_pct) || 0;
      const ownMem = Number(slot.own_mem_pct) || 0;
      const ours = Boolean(slot.ours || slot.state === "ours");
      const free = slot.free != null ? Boolean(slot.free) : (!ours && (slot.state ? slot.state === "free" : (util < 15 && mem < 20)));
      return {
        ...slot,
        index: slot.index ?? idx,
        util_pct: Math.max(util, ownUtil),
        own_util_pct: ownUtil,
        util_estimated: Boolean(slot.util_estimated),
        mem_pct: Math.max(mem, ownMem),
        own_mem_pct: ownMem,
        mem_used_mb: Number(slot.mem_used_mb ?? slot.memory_used_mb) || 0,
        mem_total_mb: Number(slot.mem_total_mb ?? slot.memory_total_mb) || 0,
        own_mem_mb: Number(slot.own_mem_mb) || 0,
        ours,
        free,
        tasks: Array.isArray(slot.tasks) ? slot.tasks.filter(Boolean) : [],
      };
    });
    const total = srv.total_gpus != null ? Number(srv.total_gpus) : slots.length;
    const freeN = srv.free_gpus != null ? Number(srv.free_gpus) : slots.filter((s) => s.free).length;
    const oursN = srv.ours_gpus != null ? Number(srv.ours_gpus) : slots.filter((s) => s.ours).length;
    return {
      ...srv,
      name: srv.name || srv.server || srv.id || "GPU",
      occupied_by_us: Boolean(srv.occupied_by_us || oursN > 0),
      ours_gpus: oursN,
      free_gpus: freeN,
      total_gpus: total,
      avg_util_pct: Number(srv.avg_util_pct) || 0,
      own_util_pct: Number(srv.own_util_pct) || 0,
      avg_mem_pct: Number(srv.avg_mem_pct) || 0,
      own_mem_pct: Number(srv.own_mem_pct) || 0,
      slots,
    };
  });
  const rawGpuItems = Array.isArray(gp.items) ? gp.items : [];
  const gpuItems = rawGpuItems.map((job) => ({
    ...job,
    name: job.name || job.job || "",
    task_ref: job.task_ref || job.task || "",
    task_title: job.task_title || "",
    command_summary: job.command_summary || "",
    server_name: job.server_name || job.server || "",
    gpus: Number(job.gpus ?? job.gpu_count) || (Array.isArray(job.gpu_indices) ? job.gpu_indices.length : 0),
    gpu_indices: Array.isArray(job.gpu_indices) ? job.gpu_indices : [],
    updated_at: job.updated_at || job.started_at || job.created_at || "",
  }));
  const dev = p.devices || {};
  const rawDevItems = Array.isArray(dev.items) ? dev.items : [];
  const devItems = rawDevItems.map((d) => ({
    ...d,
    id: d.id || "",
    label: d.label || d.name || d.id || "Device", // i18n-ignore: model fallback identifier
    default_label: d.default_label || d.label || d.name || d.id || "Device", // i18n-ignore: model fallback identifier
    alias: typeof d.alias === "string" ? d.alias : "",
    kind: d.kind || "host",
    state: d.state || "unknown",
    owner: typeof d.owner === "string" ? d.owner : (d.owner?.display_name || d.owner?.username || ""),
    reason: d.reason || "",
    running_jobs: Number(d.running_jobs) || 0,
    cpu_pct: d.cpu_pct != null ? Number(d.cpu_pct) : null,
    ram_pct: d.ram_pct != null ? Number(d.ram_pct) : null,
    disk_pct: d.disk_pct != null ? Number(d.disk_pct) : null,
    load1: d.load1 != null ? Number(d.load1) : null,
    platform: d.platform || d.os || "",
    last_seen_at: d.last_seen_at || "",
  }));
  const devAliases = dev.aliases && typeof dev.aliases === "object" && !Array.isArray(dev.aliases) ? { ...dev.aliases } : {};
  const tsRaw = p.token_series || {};
  const tcRaw = ag.token_curve || {};
  const winMinutes = Number(tsRaw.window_minutes ?? tsRaw.window_min ?? tcRaw.window_minutes) || 60;
  const winLabel = normalizeCurveWindow(tsRaw.window_label || tcRaw.window_label || windowLabelFromMinutes(winMinutes));
  const winMeta = CURVE_WINDOW_META[winLabel] || CURVE_WINDOW_META["1h"];
  const bucketMin = Number(tsRaw.bucket_min ?? tcRaw.bucket_min) || winMeta.bucketMin;
  return {
    health: p.health || "idle",
    health_reason: p.health_reason || "idle",
    generated_at: p.generated_at || "",
    needs_breakdown: {
      approval: Number(nb.approval) || 0,
      approval_unread: Number(nb.approval_unread ?? nb.approval) || 0,
      acceptance: Number(nb.acceptance ?? fallback.review) || 0,
      acceptance_unread: Number(nb.acceptance_unread ?? nb.acceptance ?? fallback.review) || 0,
      decision: Number(nb.decision ?? fallback.decision) || 0,
      decision_unread: Number(nb.decision_unread ?? nb.decision ?? fallback.decision) || 0,
      replies: Number(nb.replies ?? fallback.replies) || 0,
      replies_unread: Number(nb.replies_unread ?? nb.replies ?? fallback.replies) || 0,
      replies_total: Number(nb.replies_total ?? nb.replies ?? fallback.replies) || 0,
      agent: Number(nb.agent ?? 0) || 0,
      agent_unread: Number(nb.agent_unread ?? nb.agent ?? 0) || 0,
      assigned: Number(nb.assigned) || 0,
      assigned_unread: Number(nb.assigned_unread ?? nb.assigned) || 0,
      blocked: Number(nb.blocked ?? fallback.blocked) || 0,
      overdue: Number(nb.overdue ?? fallback.overdue) || 0,
      unread: Number(nb.unread ?? nb.total) || 0,
      total: Number(nb.total) || 0,
    },
    agents: {
      running: Number(ag.running) || 0,
      waiting: Number(ag.waiting) || 0,
      errored: Number(ag.errored) || 0,
      stalled: Number(ag.stalled) || 0,
      subagents_running: Number(ag.subagents_running ?? agentItems.reduce((acc, it) => acc + (Number(it.subagents_running) || 0), 0)) || 0,
      bg_tasks_running: Number(ag.bg_tasks_running ?? agentItems.reduce((acc, it) => acc + (Number(it.bg_tasks_running) || 0), 0)) || 0,
      total: Number(ag.total) || agentItems.length,
      items: agentItems,
      token_curve: {
        window_label: winLabel,
        window_minutes: winMinutes,
        bucket_min: bucketMin,
      },
    },
    token_series: {
      window_label: winLabel,
      window_minutes: winMinutes,
      window_min: winMinutes,
      bucket_min: bucketMin,
      buckets: Array.isArray(tsRaw.buckets) ? tsRaw.buckets : [],
      sessions: (Array.isArray(tsRaw.sessions) ? tsRaw.sessions : []).map((s, idx) => {
        const buckets = Array.isArray(s.buckets) ? s.buckets.map((v) => Math.max(0, Number(v) || 0)) : [];
        const tokens1h = s.tokens_1h != null
          ? Math.max(0, Number(s.tokens_1h) || 0)
          : buckets.reduce((a, b) => a + b, 0);
        const colorIdx = s.color_index != null
          ? (((Number(s.color_index) || 0) % AGENT_SERIES_COUNT) + AGENT_SERIES_COUNT) % AGENT_SERIES_COUNT
          : (idx % AGENT_SERIES_COUNT);
        return {
          ...s,
          id: s.id || "", session_id: s.session_id || s.id || "",
          title: s.title || s.id || "",
          provider: s.provider || s.platform || s.agent || "",
          platform: s.platform || "",
          model: s.model || "",
          project_id: s.project_id || "",
          project_name: s.project_name || "",
          state: s.state || "idle",
          stalled: Boolean(s.stalled),
          child_sessions: Number(s.child_sessions) || 0,
          total_tokens: Number(s.total_tokens) || tokens1h,
          tokens_1h: tokens1h,
          color_index: colorIdx,
          buckets,
        };
      }),
    },
    gpu: {
      configured: Boolean(gp.configured),
      enabled: Boolean(gp.enabled),
      queue_enabled: Boolean(gp.queue_enabled),
      scoped_servers: Number(gp.scoped_servers) || gpuServers.length,
      occupied_servers: Number(gp.occupied_servers) || gpuServers.filter((s) => s.occupied_by_us).length,
      ours_gpus: Number(gp.ours_gpus) || gpuServers.reduce((s, x) => s + (x.ours_gpus || 0), 0),
      running: Number(gp.running) || 0,
      queued: Number(gp.queued) || 0,
      failed: Number(gp.failed) || 0,
      free_gpus: gp.free_gpus ?? null,
      total_gpus: gp.total_gpus ?? null,
      avg_util_pct: Number(gp.avg_util_pct) || 0,
      own_util_pct: Number(gp.own_util_pct) || 0,
      avg_mem_pct: Number(gp.avg_mem_pct) || 0,
      own_mem_pct: Number(gp.own_mem_pct) || 0,
      probed_at: gp.probed_at || null,
      servers: gpuServers,
      items: gpuItems,
    },
    gpu_series: {
      window_min: Number(p.gpu_series?.window_min) || 60,
      buckets: Array.isArray(p.gpu_series?.buckets) ? p.gpu_series.buckets : [],
    },
    devices: {
      online: Number(dev.online) || 0,
      stale: Number(dev.stale) || 0,
      offline: Number(dev.offline) || 0,
      unknown: Number(dev.unknown) || 0,
      workers: Number(dev.workers) || 0,
      total: Number(dev.total) || devItems.length,
      aliases: devAliases,
      items: devItems,
    },
  };
}

/**
 * Generates smooth SVG curve & area paths for time-series monitoring charts.
 * Uses Fritsch–Carlson monotone cubic Hermite interpolation when >= 3 samples
 * are provided (`smooth !== false`) so peaks never overshoot and flat zero
 * stretches sit crisply on the baseline.
 * Handles 0, 1, 2, or N numeric samples gracefully without NaN coordinates.
 * Supports symmetric (`padX`/`padY`) or asymmetric (`padLeft`/`padRight`/`padTop`/`padBottom`) pixel margins.
 */
export function buildCurvePath(values = [], {
  width = 240, height = 74, padX = 6, padY = 8,
  padLeft = null, padRight = null, padTop = null, padBottom = null,
  maxValue = null, smooth = true, smoothing = 0, yScale = "linear",
} = {}) {
  const nums = smoothCurveValues(values, smoothing);
  const left = padLeft != null ? Number(padLeft) : Number(padX);
  const right = padRight != null ? Number(padRight) : Number(padX);
  const top = padTop != null ? Number(padTop) : Number(padY);
  const bottomPad = padBottom != null ? Number(padBottom) : Number(padY);
  const innerW = Math.max(1, width - left - right);
  const innerH = Math.max(1, height - top - bottomPad);
  const bottom = height - bottomPad;
  const plot = { left, right, top, bottom, width: innerW, height: innerH };
  if (!nums.length) return { line: "", area: "", points: [], max: 0, plot };
  const peak = Math.max(1, maxValue != null ? Number(maxValue) || 1 : Math.max(...nums, 1));
  const step = nums.length > 1 ? innerW / (nums.length - 1) : 0;
  const points = nums.map((v, i) => ({
    x: Number((nums.length === 1 ? left + innerW / 2 : left + i * step).toFixed(1)),
    y: Number((bottom - normalizeScaledValue(v, peak, yScale) * innerH).toFixed(1)),
    value: v,
  }));
  if (points.length === 1) {
    const p = points[0];
    const xEnd = Number((left + innerW).toFixed(1));
    return {
      line: `M${left},${p.y} L${xEnd},${p.y}`,
      area: `M${left},${bottom} L${left},${p.y} L${xEnd},${p.y} L${xEnd},${bottom} Z`,
      points,
      max: peak,
      plot,
    };
  }
  const n = points.length;
  let line;
  if (!smooth || n < 3) {
    line = points.map((p, i) => `${i === 0 ? "M" : "L"}${p.x},${p.y}`).join(" ");
  } else {
    const h = new Array(n - 1);
    const d = new Array(n - 1);
    for (let k = 0; k < n - 1; k++) {
      h[k] = points[k + 1].x - points[k].x;
      d[k] = h[k] > 0 ? (points[k + 1].y - points[k].y) / h[k] : 0;
    }
    const m = new Array(n).fill(0);
    m[0] = d[0];
    m[n - 1] = d[n - 2];
    for (let k = 1; k < n - 1; k++) {
      if (d[k - 1] * d[k] <= 0) {
        m[k] = 0;
      } else {
        const w1 = 2 * h[k] + h[k - 1];
        const w2 = h[k] + 2 * h[k - 1];
        m[k] = (w1 + w2) / (w1 / d[k - 1] + w2 / d[k]);
      }
    }
    // Pass 1: flat segments force zero tangent at both ends (zero stretches stay crisp & flat).
    for (let k = 0; k < n - 1; k++) {
      if (d[k] === 0) {
        m[k] = 0;
        m[k + 1] = 0;
      }
    }
    // Pass 2: Fritsch–Carlson monotonicity circle (alpha^2 + beta^2 <= 9) prevents overshoot.
    for (let k = 0; k < n - 1; k++) {
      if (d[k] === 0) continue;
      let a = m[k] / d[k];
      let b = m[k + 1] / d[k];
      if (a < 0) { m[k] = 0; a = 0; }
      if (b < 0) { m[k + 1] = 0; b = 0; }
      const r2 = a * a + b * b;
      if (r2 > 9) {
        const tau = 3 / Math.sqrt(r2);
        m[k] = tau * a * d[k];
        m[k + 1] = tau * b * d[k];
      }
    }
    const fmt = (v) => Number(v.toFixed(1));
    const segs = [`M${points[0].x},${points[0].y}`];
    for (let k = 0; k < n - 1; k++) {
      const p0 = points[k];
      const p1 = points[k + 1];
      if (p0.y === p1.y && m[k] === 0 && m[k + 1] === 0) {
        segs.push(`L${p1.x},${p1.y}`);
        continue;
      }
      const dx = h[k] / 3;
      const loY = Math.min(p0.y, p1.y);
      const hiY = Math.max(p0.y, p1.y);
      const cp1x = fmt(p0.x + dx);
      const cp1y = fmt(Math.min(hiY, Math.max(loY, p0.y + m[k] * dx)));
      const cp2x = fmt(p1.x - dx);
      const cp2y = fmt(Math.min(hiY, Math.max(loY, p1.y - m[k + 1] * dx)));
      segs.push(`C${cp1x},${cp1y} ${cp2x},${cp2y} ${p1.x},${p1.y}`);
    }
    line = segs.join(" ");
  }
  const area = `${line} L${points[n - 1].x},${bottom} L${points[0].x},${bottom} Z`;
  return { line, area, points, max: peak, plot };
}

/**
 * Selects which data points receive static marker dots on a curve.
 * For low-resolution curves (`<= 20` points), every non-zero bucket gets a dot;
 * for high-resolution curves (`> 20` points), only the peak non-zero point and
 * latest non-zero point (if distinct) are highlighted to avoid bead clutter.
 */
export function selectCurveHighlightPoints(points = []) {
  const list = Array.isArray(points) ? points : [];
  if (list.length <= 20) {
    const out = [];
    for (let i = 0; i < list.length; i++) {
      if ((Number(list[i]?.value) || 0) > 0) out.push({ ...list[i], index: i, kind: "point" });
    }
    return out;
  }
  let peakIdx = -1;
  let peakVal = 0;
  let latestIdx = -1;
  for (let i = 0; i < list.length; i++) {
    const v = Number(list[i]?.value) || 0;
    if (v > 0) {
      latestIdx = i;
      if (v > peakVal) {
        peakVal = v;
        peakIdx = i;
      }
    }
  }
  if (peakIdx < 0) return [];
  if (peakIdx === latestIdx) return [{ ...list[peakIdx], index: peakIdx, kind: "peak" }];
  const a = { ...list[peakIdx], index: peakIdx, kind: "peak" };
  const b = { ...list[latestIdx], index: latestIdx, kind: "latest" };
  return peakIdx < latestIdx ? [a, b] : [b, a];
}

/** Maps a local SVG X coordinate to the nearest bucket index `0..count-1`. */
export function curveBucketIndexFromX(x, plot = { left: 0, width: 1 }, count = 0) {
  const n = Math.floor(Number(count) || 0);
  if (n <= 1) return 0;
  const left = Number(plot?.left) || 0;
  const width = Math.max(1, Number(plot?.width) || 1);
  const ratio = Math.max(0, Math.min(1, ((Number(x) || 0) - left) / width));
  return Math.round(ratio * (n - 1));
}

function pad2(n) {
  return String(n).padStart(2, "0");
}

function fmtTimeHM(ms, useUtc = false) {
  const d = new Date(ms);
  const hh = useUtc ? d.getUTCHours() : d.getHours();
  const mm = useUtc ? d.getUTCMinutes() : d.getMinutes();
  return `${pad2(hh)}:${pad2(mm)}`;
}

function fmtTimeMDHM(ms, useUtc = false) {
  const d = new Date(ms);
  const mo = (useUtc ? d.getUTCMonth() : d.getMonth()) + 1;
  const dy = useUtc ? d.getUTCDate() : d.getDate();
  return `${pad2(mo)}/${pad2(dy)} ${fmtTimeHM(ms, useUtc)}`;
}

/**
 * Parses an ISO-8601 string or numeric Unix timestamp (seconds or milliseconds)
 * into epoch milliseconds, returning `NaN` for missing, non-positive, or invalid values.
 */
export function parseTimestampMs(v) {
  if (typeof v === "number") {
    if (!Number.isFinite(v) || v <= 0) return NaN;
    return v < 1e12 ? v * 1000 : v;
  }
  if (typeof v === "string") {
    const trimmed = v.trim();
    if (!trimmed) return NaN;
    if (/^\d+(\.\d+)?$/.test(trimmed)) {
      const num = Number(trimmed);
      if (!Number.isFinite(num) || num <= 0) return NaN;
      return num < 1e12 ? num * 1000 : num;
    }
    const parsed = Date.parse(trimmed);
    return Number.isFinite(parsed) ? parsed : NaN;
  }
  return NaN;
}

/**
 * Formats the exact time range of a bucket or downsampled swimlane cell
 * (e.g. `22:41–22:42` for 1h/6h/24h, `12/04 14:00–16:00` for 7d/30d).
 */
export function formatBucketTimeRange(bucket = null, {
  index = 0,
  count = 1,
  windowLabel = "1h",
  bucketMin = null,
  spanMin = null,
  nowMs = null,
  utc = false,
} = {}) {
  const win = normalizeCurveWindow(windowLabel);
  const meta = CURVE_WINDOW_META[win] || CURVE_WINDOW_META["1h"];
  const stepMin = Math.max(1, Number(spanMin ?? bucketMin) || meta.bucketMin);
  const spanMs = stepMin * 60_000;
  let startMs = parseTimestampMs(bucket?.start ?? bucket?.startAt ?? bucket?.at);
  let endMs = parseTimestampMs(bucket?.end ?? bucket?.endAt);
  if (!Number.isFinite(startMs)) {
    const baseNow = Number.isFinite(nowMs) ? nowMs : Date.now();
    const baseSpan = Math.max(1, Number(bucketMin) || meta.bucketMin) * 60_000;
    const aligned = Math.floor(baseNow / baseSpan) * baseSpan;
    const n = Math.max(1, Math.floor(Number(count) || 1));
    const idx = Math.max(0, Math.min(n - 1, Math.floor(Number(index) || 0)));
    startMs = aligned - (n - 1 - idx) * baseSpan;
  }
  if (!Number.isFinite(endMs) || endMs <= startMs) {
    endMs = startMs + spanMs;
  }
  const multiDay = win === "3d" || win === "7d" || win === "30d" || stepMin >= 120;
  if (!multiDay) {
    return `${fmtTimeHM(startMs, utc)}–${fmtTimeHM(endMs, utc)}`;
  }
  const d0 = new Date(startMs);
  const d1 = new Date(endMs);
  const sameDay = utc
    ? (d0.getUTCFullYear() === d1.getUTCFullYear() && d0.getUTCMonth() === d1.getUTCMonth() && d0.getUTCDate() === d1.getUTCDate())
    : (d0.getFullYear() === d1.getFullYear() && d0.getMonth() === d1.getMonth() && d0.getDate() === d1.getDate());
  if (sameDay) {
    return `${fmtTimeMDHM(startMs, utc)}–${fmtTimeHM(endMs, utc)}`;
  }
  return `${fmtTimeMDHM(startMs, utc)}–${fmtTimeMDHM(endMs, utc)}`;
}

/**
 * Returns a clean rounded ceiling (`1`, `2`, or `5` × 10^n) >= `peak` for
 * human-readable chart Y-axis ticks.
 */
export function niceScaleMax(peak) {
  const v = Number(peak);
  if (!Number.isFinite(v) || v <= 0) return 1;
  const exp = Math.floor(Math.log10(v));
  const pow10 = 10 ** exp;
  const frac = v / pow10;
  const mult = frac <= 1 ? 1 : frac <= 2 ? 2 : frac <= 5 ? 5 : 10;
  return Number((mult * pow10).toPrecision(6));
}

/** Concise token axis tick formatter (e.g. 0 -> "0", 500000 -> "500k", 2500000 -> "2.5M", 5000000 -> "5M"). */
export function fmtAxisTokens(n) {
  const v = Math.max(0, Number(n) || 0);
  if (v === 0) return "0";
  const trim = (num) => {
    const s = num >= 100 ? Math.round(num).toString() : num.toFixed(1);
    return s.endsWith(".0") ? s.slice(0, -2) : s;
  };
  if (v >= 1_000_000_000) return `${trim(v / 1_000_000_000)}G`;
  if (v >= 1_000_000) return `${trim(v / 1_000_000)}M`;
  if (v >= 1_000) return `${trim(v / 1_000)}k`;
  return String(Math.round(v));
}

/**
 * Tighter rounded ceiling (1, 1.05, 1.1, 1.2, 1.3, 1.5, 1.75, 2, 2.5, 3, 4, 5, 6, 7, 8, 9, 10 × 10^n)
 * so peaks like 100.2M scale to 105M instead of wasting headroom at 120M (T-0411, T-1065).
 */
export function niceTightScaleMax(peak) {
  const v = Number(peak);
  if (!Number.isFinite(v) || v <= 0) return 1;
  const exp = Math.floor(Math.log10(v));
  const pow10 = 10 ** exp;
  const frac = v / pow10;
  const steps = [1, 1.05, 1.1, 1.2, 1.3, 1.5, 1.75, 2, 2.5, 3, 4, 5, 6, 7, 8, 9, 10];
  const mult = steps.find((s) => frac <= s) || 10;
  return Number((mult * pow10).toPrecision(6));
}

/** Computes clean 3-level Y-axis ticks (`0`, `mid`, `max`) and ceiling for a token curve. */
export function curveYAxisTicks(peak, { tight = false, yScale = "linear" } = {}) {
  const rawPeak = Math.max(0, Number(peak) || 0);
  if (rawPeak <= 0) {
    return {
      scaleMax: 1,
      ticks: [{ value: 0, ratio: 0, label: "0" }],
    };
  }
  const scaleMax = tight ? niceTightScaleMax(rawPeak) : niceScaleMax(rawPeak);
  const mid = inverseScaledValue(0.5, scaleMax, yScale);
  return {
    scaleMax,
    ticks: [
      { value: 0, ratio: 0, label: "0" },
      { value: mid, ratio: 0.5, label: fmtAxisTokens(mid) },
      { value: scaleMax, ratio: 1, label: fmtAxisTokens(scaleMax) },
    ],
  };
}

export const CURVE_WINDOW_KEY = "ark.home.curveWindow";
export const CURVE_GRID_KEY = "ark.home.curveGrid";
export const CURVE_SMOOTH_KEY = "ark.home.curveSmooth";
export const GPU_FILTER_KEY = "ark.home.gpuFilter";
export const DEVICES_HIDE_OFFLINE_KEY = "ark.home.devicesHideOffline";
export const DEVICE_ALIASES_KEY = "ark.deviceAliases";

export const CURVE_WINDOWS = ["1h", "6h", "24h", "3d", "7d", "30d"];
export const CURVE_WINDOW_META = {
  "1h": {
    id: "1h", minutes: 60, bucketMin: 1, bucketCount: 60,
    ticks: ["-1h", "-30m", "now"],
    ticks5: [
      { pos: 0, label: "-1h" }, { pos: 0.25, label: "-45m" }, { pos: 0.5, label: "-30m" },
      { pos: 0.75, label: "-15m" }, { pos: 1, label: "now" }, // i18n-ignore: fallback tick token replaced by nowLabel
    ],
  },
  "6h": {
    id: "6h", minutes: 360, bucketMin: 5, bucketCount: 72,
    ticks: ["-6h", "-3h", "now"],
    ticks5: [
      { pos: 0, label: "-6h" }, { pos: 0.25, label: "-4.5h" }, { pos: 0.5, label: "-3h" },
      { pos: 0.75, label: "-1.5h" }, { pos: 1, label: "now" }, // i18n-ignore: fallback tick token replaced by nowLabel
    ],
  },
  "24h": {
    id: "24h", minutes: 1440, bucketMin: 15, bucketCount: 96,
    ticks: ["-24h", "-12h", "now"],
    ticks5: [
      { pos: 0, label: "-24h" }, { pos: 0.25, label: "-18h" }, { pos: 0.5, label: "-12h" },
      { pos: 0.75, label: "-6h" }, { pos: 1, label: "now" }, // i18n-ignore: fallback tick token replaced by nowLabel
    ],
  },
  "3d": {
    id: "3d", minutes: 4320, bucketMin: 60, bucketCount: 72,
    ticks: ["-3d", "-1.5d", "now"],
    ticks5: [
      { pos: 0, label: "-3d" }, { pos: 1 / 3, label: "-2d" }, { pos: 2 / 3, label: "-1d" }, { pos: 1, label: "now" }, // i18n-ignore: fallback tick token replaced by nowLabel
    ],
  },
  "7d": {
    id: "7d", minutes: 10080, bucketMin: 120, bucketCount: 84,
    ticks: ["-7d", "-3.5d", "now"],
    ticks5: [
      { pos: 0, label: "-7d" }, { pos: 2 / 7, label: "-5d" }, { pos: 0.5, label: "-3.5d" },
      { pos: 5 / 7, label: "-2d" }, { pos: 1, label: "now" }, // i18n-ignore: fallback tick token replaced by nowLabel
    ],
  },
  "30d": {
    id: "30d", minutes: 43200, bucketMin: 360, bucketCount: 120,
    ticks: ["-30d", "-15d", "now"],
    ticks5: [
      { pos: 0, label: "-30d" }, { pos: 8 / 30, label: "-22d" }, { pos: 0.5, label: "-15d" },
      { pos: 22 / 30, label: "-8d" }, { pos: 1, label: "now" }, // i18n-ignore: fallback tick token replaced by nowLabel
    ],
  },
};

export const SWIMLANE_CELL_TARGETS = {
  desktop: { "1h": 20, "6h": 24, "24h": 24, "3d": 24, "7d": 21, "30d": 24 },
  compact: { "1h": 15, "6h": 18, "24h": 16, "3d": 18, "7d": 14, "30d": 15 },
};

export function swimlaneTargetCells(windowId = "1h", { compact = false } = {}) {
  const win = normalizeCurveWindow(windowId);
  const table = compact ? SWIMLANE_CELL_TARGETS.compact : SWIMLANE_CELL_TARGETS.desktop;
  return table[win] || (compact ? 15 : 20);
}

/**
 * Downsamples a high-resolution per-session token bucket array into `targetCells`
 * contiguous cells by summing values and preserving exact start/end timestamps.
 * When `buckets.length <= targetCells`, keeps 1:1 without merging.
 */
export function downsampleLaneBuckets(buckets = [], targetCells = 20, {
  bucketsMeta = null,
  windowLabel = "1h",
  bucketMin = null,
  nowMs = null,
} = {}) {
  const list = Array.isArray(buckets) ? buckets : [];
  const len = list.length;
  if (len === 0) return [];
  const win = normalizeCurveWindow(windowLabel);
  const meta = CURVE_WINDOW_META[win] || CURVE_WINDOW_META["1h"];
  const baseMin = Math.max(1, Number(bucketMin) || meta.bucketMin);
  const baseMs = baseMin * 60_000;
  const target = Math.max(1, Math.floor(Number(targetCells) || len));
  const cellCount = len <= target ? len : target;
  const metaArr = Array.isArray(bucketsMeta) ? bucketsMeta : null;
  const baseNow = Number.isFinite(nowMs) ? nowMs : Date.now();
  const alignedNow = Math.floor(baseNow / baseMs) * baseMs;

  const startMsAt = (idx) => {
    const parsed = parseTimestampMs(metaArr?.[idx]?.start ?? metaArr?.[idx]?.at);
    if (Number.isFinite(parsed)) return parsed;
    return alignedNow - (len - 1 - idx) * baseMs;
  };

  const cells = [];
  for (let c = 0; c < cellCount; c++) {
    const startIdx = len <= target ? c : Math.floor((c * len) / cellCount);
    const endIdx = len <= target ? c : Math.floor(((c + 1) * len) / cellCount) - 1;
    let sum = 0;
    for (let i = startIdx; i <= endIdx; i++) {
      sum += Math.max(0, Number(list[i]) || 0);
    }
    const spanBuckets = Math.max(1, endIdx - startIdx + 1);
    const spanMin = spanBuckets * baseMin;
    const startAt = startMsAt(startIdx);
    const endAt = startAt + spanMin * 60_000;
    cells.push({
      value: sum,
      startIdx,
      endIdx,
      startAt,
      endAt,
      spanMin,
    });
  }
  return cells;
}

/**
 * Builds mobile-style segmented swimlane cells for a list of token session series,
 * computing a shared `globalPeak` and per-cell `intensityPct` (`0` for idle,
 * `28..100` for active cells matching Android HomeMonitorDeck).
 *
 * Uses a sub-linear square-root curve (`Math.sqrt(cell.value / globalPeak)`)
 * rather than linear scaling so active sub-agent cells (e.g. ~100k tokens/cell)
 * remain clearly visible (~35%+) even alongside multi-million turn-end spikes,
 * while staying scale-invariant, monotonic, and exact at 0 (0%) and peak (100%).
 */
export function buildSwimlaneCells(series = [], {
  bucketsMeta = null,
  windowLabel = "1h",
  bucketMin = null,
  compact = false,
  nowMs = null,
} = {}) {
  const list = Array.isArray(series) ? series : [];
  const win = normalizeCurveWindow(windowLabel);
  const targetCells = swimlaneTargetCells(win, { compact });
  const metaLen = Array.isArray(bucketsMeta) ? bucketsMeta.length : 0;
  let maxSessionLen = 0;
  for (const s of list) {
    if (Array.isArray(s?.buckets) && s.buckets.length > maxSessionLen) {
      maxSessionLen = s.buckets.length;
    }
  }
  const expectedLen = Math.max(metaLen, maxSessionLen) || targetCells;
  const normalizeBuckets = (raw) => {
    const src = Array.isArray(raw) ? raw : [];
    if (src.length === expectedLen) return src;
    if (src.length === 0) return new Array(expectedLen).fill(0);
    if (src.length < expectedLen) {
      return new Array(expectedLen - src.length).fill(0).concat(src);
    }
    return src.slice(src.length - expectedLen);
  };
  const rawLanes = list.map((s) => ({
    session: s,
    cells: downsampleLaneBuckets(normalizeBuckets(s?.buckets), targetCells, {
      bucketsMeta,
      windowLabel: win,
      bucketMin,
      nowMs,
    }),
  }));
  let globalPeak = 0;
  for (const lane of rawLanes) {
    for (const cell of lane.cells) {
      if (cell.value > globalPeak) globalPeak = cell.value;
    }
  }
  const peakDiv = globalPeak || 1;
  const lanes = rawLanes.map((lane) => ({
    session: lane.session,
    cells: lane.cells.map((cell) => ({
      ...cell,
      intensityPct: cell.value <= 0
        ? 0
        : Math.min(100, Math.round(28 + Math.sqrt(cell.value / peakDiv) * 72)),
    })),
  }));
  return { targetCells, globalPeak, lanes };
}

export function windowLabelFromMinutes(min) {
  const m = Number(min) || 60;
  if (m >= 43200) return "30d";
  if (m >= 10080) return "7d";
  if (m >= 4320) return "3d";
  if (m >= 1440) return "24h";
  if (m >= 360) return "6h";
  return "1h";
}

export function normalizeCurveWindow(raw) {
  if (typeof raw === "number") return windowLabelFromMinutes(raw);
  const s = String(raw || "").trim().toLowerCase();
  return CURVE_WINDOWS.includes(s) ? s : "1h";
}

export function loadCurveWindow(storage) {
  try {
    return normalizeCurveWindow(storage?.getItem?.(CURVE_WINDOW_KEY));
  } catch {
    return "1h";
  }
}

export function saveCurveWindow(storage, win) {
  const next = normalizeCurveWindow(win);
  try {
    storage?.setItem?.(CURVE_WINDOW_KEY, next);
  } catch { /* storage unavailable */ }
  return next;
}

export function curveXAxisTicks(windowId = "1h", opts = {}) {
  const meta = CURVE_WINDOW_META[normalizeCurveWindow(windowId)] || CURVE_WINDOW_META["1h"];
  const nowLabel = typeof opts === "string"
    ? (opts.toLowerCase().startsWith("zh") ? "现在" : "now")
    : (opts?.nowLabel || meta.ticks[2]);
  if (opts && typeof opts === "object" && opts.compact === false && Array.isArray(meta.ticks5)) {
    return meta.ticks5.map((tk, i, arr) => (i === arr.length - 1 ? { pos: tk.pos, label: nowLabel } : { pos: tk.pos, label: tk.label }));
  }
  return [
    { pos: 0, label: meta.ticks[0] },
    { pos: 0.5, label: meta.ticks[1] },
    { pos: 1, label: nowLabel },
  ];
}

export function loadCurveGridVisible(storage) {
  try {
    const raw = storage?.getItem?.(CURVE_GRID_KEY);
    if (raw === "0" || raw === "false") return false;
  } catch { /* storage unavailable */ }
  return true;
}

export function saveCurveGridVisible(storage, visible) {
  const next = Boolean(visible);
  try {
    storage?.setItem?.(CURVE_GRID_KEY, next ? "1" : "0");
  } catch { /* storage unavailable */ }
  return next;
}

export function loadCurveSmooth(storage) {
  try {
    const raw = storage?.getItem?.(CURVE_SMOOTH_KEY);
    const norm = typeof raw === "string" ? raw.trim().toLowerCase() : "";
    if (norm === "0" || norm === "false") return false;
  } catch { /* storage unavailable */ }
  return true;
}

export function saveCurveSmooth(storage, enabled) {
  const next = Boolean(enabled);
  try {
    storage?.setItem?.(CURVE_SMOOTH_KEY, next ? "1" : "0");
  } catch { /* storage unavailable */ }
  return next;
}

export const GPU_SERVER_FILTERS = ["all", "free", "running"];

export function normalizeGpuServerFilter(raw) {
  const s = String(raw || "").trim().toLowerCase();
  return GPU_SERVER_FILTERS.includes(s) ? s : "all";
}

export function loadGpuServerFilter(storage) {
  try {
    return normalizeGpuServerFilter(storage?.getItem?.(GPU_FILTER_KEY));
  } catch {
    return "all";
  }
}

export function saveGpuServerFilter(storage, filter) {
  const next = normalizeGpuServerFilter(filter);
  try {
    storage?.setItem?.(GPU_FILTER_KEY, next);
  } catch { /* storage unavailable */ }
  return next;
}

export function filterGpuServers(servers = [], filter = "all", { activeServerNames = null } = {}) {
  const list = Array.isArray(servers) ? servers : [];
  const mode = normalizeGpuServerFilter(filter);
  if (mode === "all") return list;
  if (mode === "free") {
    return list.filter((srv) => {
      const freeN = srv.free_gpus != null
        ? Number(srv.free_gpus)
        : (srv.slots || []).filter((s) => s.free).length;
      return freeN > 0;
    });
  }
  const activeSet = activeServerNames instanceof Set ? activeServerNames : null;
  return list.filter((srv) => {
    if (srv.occupied_by_us || Number(srv.ours_gpus) > 0) return true;
    const nameKey = String(srv.name || srv.id || "").toLowerCase();
    if (activeSet && nameKey && activeSet.has(nameKey)) return true;
    return (srv.slots || []).some((s) => s.ours);
  });
}

export function loadDevicesHideOffline(storage) {
  try {
    const raw = storage?.getItem?.(DEVICES_HIDE_OFFLINE_KEY);
    return raw === "1" || raw === "true";
  } catch {
    return false;
  }
}

export function saveDevicesHideOffline(storage, hide) {
  const next = Boolean(hide);
  try {
    storage?.setItem?.(DEVICES_HIDE_OFFLINE_KEY, next ? "1" : "0");
  } catch { /* storage unavailable */ }
  return next;
}

export function filterDevicesList(items = [], { hideOffline = false } = {}) {
  const list = Array.isArray(items) ? items : [];
  if (!hideOffline) return list;
  return list.filter((d) => String(d?.state || "").toLowerCase() === "online");
}

export function loadDeviceAliases(storage) {
  try {
    const raw = JSON.parse(storage?.getItem?.(DEVICE_ALIASES_KEY) || "{}");
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
    const out = {};
    for (const [k, v] of Object.entries(raw)) {
      const id = String(k || "").trim();
      const val = typeof v === "string" ? v.trim() : "";
      if (id && val) out[id] = val;
    }
    return out;
  } catch {
    return {};
  }
}

export function saveDeviceAliases(storage, aliases = {}) {
  const clean = {};
  if (aliases && typeof aliases === "object") {
    for (const [k, v] of Object.entries(aliases)) {
      const id = String(k || "").trim();
      const val = typeof v === "string" ? v.trim() : "";
      if (id && val) clean[id] = val;
    }
  }
  try {
    storage?.setItem?.(DEVICE_ALIASES_KEY, JSON.stringify(clean));
  } catch { /* storage unavailable */ }
  return clean;
}

export function setDeviceAlias(storage, deviceId, alias) {
  const id = String(deviceId || "").trim();
  const current = loadDeviceAliases(storage);
  if (!id) return current;
  const val = typeof alias === "string" ? alias.trim() : "";
  if (val) current[id] = val;
  else delete current[id];
  return saveDeviceAliases(storage, current);
}

export function resolveDeviceLabel(device, aliases = {}) {
  const id = String(device?.id || "").trim();
  const defaultLabel = String(device?.default_label || device?.label || device?.name || id || "Device").trim(); // i18n-ignore: model fallback identifier
  const localAlias = id && aliases && typeof aliases[id] === "string" ? aliases[id].trim() : "";
  const serverAlias = typeof device?.alias === "string" ? device.alias.trim() : "";
  const effectiveAlias = localAlias || serverAlias;
  if (effectiveAlias) {
    return { label: effectiveAlias, defaultLabel, hasAlias: true, alias: effectiveAlias };
  }
  return { label: defaultLabel, defaultLabel, hasAlias: false, alias: "" };
}

/** Compact human token formatter (e.g. 12450 -> "12.5k", 1420000 -> "1.4M"). */
export function fmtTokens(n) {
  const v = Number(n) || 0;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1)}k`;
  return String(Math.round(v));
}

export const TOKEN_CURVE_GROUPS = ["all", "provider", "model", "project"];

export function normalizeTokenCurveGroup(group, allowProject = false) {
  if (group === "project" && !allowProject) return "all";
  return TOKEN_CURVE_GROUPS.includes(group) ? group : "all";
}

const EMPTY_PROVIDER_VALUES = new Set(["", "none", "null", "nil", "undefined", "unknown"]);

function cleanProviderVal(raw = "") {
  const s = String(raw || "").trim();
  return EMPTY_PROVIDER_VALUES.has(s.toLowerCase()) ? "" : s;
}

function normalizeProviderLabel(raw = "", model = "") {
  const s = cleanProviderVal(raw);
  const low = s.toLowerCase();
  if (low.includes("claude") || low.includes("anthropic")) return "Claude";
  if (low.includes("codex") || low.includes("openai")) return "Codex";
  if (low.includes("antigravity") || low === "agy") return "Antigravity"; // i18n-ignore: product brand name
  if (low.includes("gemini") || low.includes("google")) return "Gemini";
  if (s) return s;
  const m = String(model || "").toLowerCase();
  if (m.includes("claude")) return "Claude";
  if (m.includes("gpt") || m.includes("o1") || m.includes("o3") || m.includes("o4") || m.includes("codex")) return "Codex";
  if (m.includes("gemini")) return "Gemini";
  return "";
}

/**
 * Splits `token_series.sessions` into stacked vertical multi-chart groups
 * (`[{ key, label, sessions, totals, sumTokens, peak }]`), sorted running-first
 * then by 1h token total descending.
 */
export function groupTokenSeries(sessions = [], groupBy = "provider", { fallbackLabel = "Other", bucketLen = 12 } = {}) { // i18n-ignore: pure model default, UI passes t()
  const list = Array.isArray(sessions) ? sessions : [];
  const map = new Map();
  for (const s of list) {
    let key = "";
    let label = "";
    const rawProv = cleanProviderVal(s.provider) || cleanProviderVal(s.platform) || cleanProviderVal(s.agent);
    if (groupBy === "project") {
      key = s.project_id || s.project_name || "_";
      label = s.project_name || s.project_id || fallbackLabel;
    } else if (groupBy === "model") {
      const rawModel = String(s.model || "").trim();
      label = rawModel && !EMPTY_PROVIDER_VALUES.has(rawModel.toLowerCase()) ? rawModel : fallbackLabel; key = label.toLowerCase();
    } else {
      label = normalizeProviderLabel(rawProv, s.model) || fallbackLabel;
      key = label.toLowerCase();
    }
    let g = map.get(key);
    if (!g) {
      g = { key, label, sessions: [] };
      map.set(key, g);
    }
    g.sessions.push(s);
  }
  const groups = [...map.values()].map((g) => {
    const len = Math.max(bucketLen, ...g.sessions.map((s) => (s.buckets || []).length));
    const totals = Array(len).fill(0);
    for (const s of g.sessions) {
      (s.buckets || []).forEach((v, i) => { totals[i] += Math.max(0, Number(v) || 0); });
    }
    const sumTokens = g.sessions.reduce((acc, s) => acc + (Number(s.tokens_1h) || 0), 0);
    const allVals = g.sessions.flatMap((s) => s.buckets || []);
    const peak = Math.max(1, ...(g.sessions.length > 1 ? totals : []), ...allVals);
    const running = g.sessions.filter((s) => String(s.state || "").toLowerCase() === "running").length;
    return { ...g, totals, sumTokens, peak, running };
  });
  return groups.sort((a, b) => (b.sumTokens - a.sumTokens) || (b.running - a.running) || a.label.localeCompare(b.label));
}

export const MOBILE_DECK_TABS = ["agents", "gpu", "devices"];

/**
 * Picks the default active tab for the mobile Runtime Monitor Deck:
 * "agents" when agents are running/errored, else "gpu" when GPU jobs are
 * running/queued/failed, else "agents".
 */
export function defaultMobileDeckTab(pulse) {
  const ag = pulse?.agents || {};
  const gp = pulse?.gpu || {};
  if ((Number(ag.running) || 0) > 0 || (Number(ag.errored) || 0) > 0) return "agents";
  if ((Number(gp.running) || 0) > 0 || (Number(gp.queued) || 0) > 0 || (Number(gp.failed) || 0) > 0) return "gpu";
  return "agents";
}

export function loadDeckState(storage, key, { defaultTab = "agents", defaultOpen = true, allowedTabs = MOBILE_DECK_TABS } = {}) {
  const allowed = Array.isArray(allowedTabs) && allowedTabs.length ? allowedTabs : MOBILE_DECK_TABS;
  const fallbackTab = allowed.includes(defaultTab) ? defaultTab : allowed[0];
  let raw = null;
  try {
    const text = storage?.getItem?.(key);
    if (text) raw = JSON.parse(text);
  } catch {
    raw = null;
  }
  const tab = raw && typeof raw.tab === "string" && allowed.includes(raw.tab) ? raw.tab : fallbackTab;
  const open = raw && typeof raw.open === "boolean" ? raw.open : Boolean(defaultOpen);
  return { tab, open };
}

export function saveDeckState(storage, key, state, { allowedTabs = MOBILE_DECK_TABS } = {}) {
  const allowed = Array.isArray(allowedTabs) && allowedTabs.length ? allowedTabs : MOBILE_DECK_TABS;
  const tab = state && typeof state.tab === "string" && allowed.includes(state.tab) ? state.tab : allowed[0];
  const next = { tab, open: Boolean(state?.open) };
  try {
    storage?.setItem?.(key, JSON.stringify(next));
  } catch { /* storage unavailable */ }
  return next;
}

export function loadRhythmOpen(storage, key, { isMobile = false } = {}) {
  try {
    const saved = storage?.getItem?.(key);
    if (saved === "1") return true;
    if (saved === "0") return false;
  } catch { /* storage unavailable */ }
  return !isMobile;
}

export function mobileDeckSummary(pulse) {
  const ag = pulse?.agents || {};
  const gp = pulse?.gpu || {};
  const dev = pulse?.devices || {};
  const agR = Number(ag.running) || 0;
  const agW = Number(ag.waiting) || 0;
  const agE = Number(ag.errored) || 0;
  const gpR = Number(gp.running) || 0;
  const gpQ = Number(gp.queued) || 0;
  const gpF = Number(gp.failed) || 0;
  const devOn = Number(dev.online) || 0;
  const devOff = Number(dev.offline) || 0;
  const devTot = Number(dev.total) || 0;
  return {
    agents: {
      id: "agents",
      labelKey: "home.widget.deck.tab.agents",
      count: `${agR}/${agW}`,
      tone: agE > 0 ? "bad" : (agR > 0 ? "ok" : (agW > 0 ? "warn" : "idle")),
    },
    gpu: {
      id: "gpu",
      labelKey: "home.widget.deck.tab.gpu",
      count: `${gpR}/${gpQ}`,
      tone: gpF > 0 ? "bad" : (gpR > 0 ? "ok" : (gpQ > 0 ? "warn" : "idle")),
    },
    devices: {
      id: "devices",
      labelKey: "home.widget.deck.tab.devices",
      count: `${devOn}/${devTot}`,
      tone: devOff > 0 ? "bad" : (devOn > 0 ? "ok" : "idle"),
    },
  };
}
