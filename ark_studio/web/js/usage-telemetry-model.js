// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure usage trajectory & behavior analytics model (T-0272).
// DOM-free so unit tests run directly in Node.
// Privacy contract: strictly metadata-only (sanitized route slugs, action slugs,
// bounded dwell_ms, viewport bucket, ui_mode, optional variant slug).
// Never stores project IDs, unit IDs, titles, document bodies, queries, or chat text.

export const TELEMETRY_STORAGE_KEY = "ark.usageTelemetry.v1.events";
export const TELEMETRY_ENABLED_KEY = "ark.usageTelemetry.v1.enabled";
export const TELEMETRY_MAX_EVENTS = 5000;
export const SESSION_GAP_MS = 30 * 60 * 1000;
export const MAX_DWELL_MS = 4 * 60 * 60 * 1000;
export const TELEMETRY_CHANGED = "ark:telemetry-changed";

const VALID_KINDS = new Set(["route_view", "ui_action"]);
const VALID_VIEWPORTS = new Set(["mobile", "tablet", "desktop"]);
const VALID_UI_MODES = new Set(["simple", "full"]);
const TARGET_SLUG_RE = /^[a-z0-9:_-]{1,64}$/;
const VARIANT_SLUG_RE = /^[a-z0-9:_-]{1,48}$/;

export const KNOWN_UI_SURFACES = Object.freeze([
  // Core routes (aligned with actual reachable routes & sub-routes; no unreachable bare route:execute / route:research)
  { target: "route:myboard", kind: "route_view", labelKey: "telemetry.surface.route_myboard" },
  { target: "route:home", kind: "route_view", labelKey: "telemetry.surface.route_home" },
  { target: "route:map", kind: "route_view", labelKey: "telemetry.surface.route_map" },
  { target: "route:execute:gpu", kind: "route_view", labelKey: "telemetry.surface.route_execute_gpu" },
  { target: "route:execute:sessions", kind: "route_view", labelKey: "telemetry.surface.route_execute_sessions" },
  { target: "route:execute:board", kind: "route_view", labelKey: "telemetry.surface.route_execute_board" },
  { target: "route:research:ideas", kind: "route_view", labelKey: "telemetry.surface.route_research_ideas" },
  { target: "route:research:review", kind: "route_view", labelKey: "telemetry.surface.route_research_review" },
  { target: "route:research:topic", kind: "route_view", labelKey: "telemetry.surface.route_research_topic" },
  { target: "route:editor", kind: "route_view", labelKey: "telemetry.surface.route_editor" },
  { target: "route:output", kind: "route_view", labelKey: "telemetry.surface.route_output" },
  { target: "route:assistant", kind: "route_view", labelKey: "telemetry.surface.route_assistant" },
  { target: "route:settings", kind: "route_view", labelKey: "telemetry.surface.route_settings" },
  // Core actions
  { target: "action:myboard:view_mode", kind: "ui_action", labelKey: "telemetry.surface.action_myboard_view_mode" },
  { target: "action:myboard:filter_project", kind: "ui_action", labelKey: "telemetry.surface.action_myboard_filter_project" },
  { target: "action:myboard:open_inspector", kind: "ui_action", labelKey: "telemetry.surface.action_myboard_open_inspector" },
  { target: "action:needs:accept", kind: "ui_action", labelKey: "telemetry.surface.action_needs_accept" },
  { target: "action:needs:send_back", kind: "ui_action", labelKey: "telemetry.surface.action_needs_send_back" },
  { target: "action:needs:decide", kind: "ui_action", labelKey: "telemetry.surface.action_needs_decide" },
  { target: "action:needs:reply", kind: "ui_action", labelKey: "telemetry.surface.action_needs_reply" },
  { target: "action:needs:bulk_accept", kind: "ui_action", labelKey: "telemetry.surface.action_needs_bulk_accept" },
  { target: "action:feed:channel", kind: "ui_action", labelKey: "telemetry.surface.action_feed_channel" },
  { target: "action:feed:layout", kind: "ui_action", labelKey: "telemetry.surface.action_feed_layout" },
  { target: "action:feed:open_detail", kind: "ui_action", labelKey: "telemetry.surface.action_feed_open_detail" },
  { target: "action:feed:open_comments", kind: "ui_action", labelKey: "telemetry.surface.action_feed_open_comments" },
  { target: "action:feed:open_attachments", kind: "ui_action", labelKey: "telemetry.surface.action_feed_open_attachments" },
  { target: "action:feed:toggle_bookmark", kind: "ui_action", labelKey: "telemetry.surface.action_feed_toggle_bookmark" },
  { target: "action:feed:ai_search_toggle", kind: "ui_action", labelKey: "telemetry.surface.action_feed_ai_search_toggle" },
  { target: "action:feed:filter", kind: "ui_action", labelKey: "telemetry.surface.action_feed_filter" },
  { target: "action:feed:mark_read", kind: "ui_action", labelKey: "telemetry.surface.action_feed_mark_read" },
  { target: "action:widget:switch_variant", kind: "ui_action", labelKey: "telemetry.surface.action_widget_switch_variant" },
  { target: "action:widget:curve_group", kind: "ui_action", labelKey: "telemetry.surface.action_widget_curve_group" },
  { target: "action:wb:toggle_pane", kind: "ui_action", labelKey: "telemetry.surface.action_wb_toggle_pane" },
  { target: "action:wb:activity_tab", kind: "ui_action", labelKey: "telemetry.surface.action_wb_activity_tab" },
  { target: "action:nav:settings", kind: "ui_action", labelKey: "telemetry.surface.action_nav_settings" },
  { target: "action:nav:about", kind: "ui_action", labelKey: "telemetry.surface.action_nav_about" },
  { target: "action:nav:account", kind: "ui_action", labelKey: "telemetry.surface.action_nav_account" },
  { target: "action:ui_mode:switch", kind: "ui_action", labelKey: "telemetry.surface.action_ui_mode_switch" },
  { target: "action:palette:open", kind: "ui_action", labelKey: "telemetry.surface.action_palette_open" },
  { target: "action:create:new", kind: "ui_action", labelKey: "telemetry.surface.action_create_new" },
]);

const EXECUTE_SUB_MAP = Object.freeze({
  gpu: "execute:gpu",
  sessions: "execute:sessions",
  runs: "execute:sessions",
  board: "execute:board",
  tasks: "execute:board",
  workers: "execute:workers",
  schedules: "execute:schedules",
  queue: "execute:gpu",
});

const RESEARCH_SUB_MAP = Object.freeze({
  idea: "research:ideas",
  ideas: "research:ideas",
  capture: "research:ideas",
  review: "research:review",
  topic: "research:topic",
  story: "research:story",
  gantt: "research:gantt",
  timeline: "research:timeline",
});

/**
 * Classifies a viewport width (px) into mobile | tablet | desktop.
 */
export function detectViewportBucket(width) {
  const w = Number(width);
  if (!Number.isFinite(w) || w <= 0) return "desktop";
  if (w < 640) return "mobile";
  if (w < 1024) return "tablet";
  return "desktop";
}

/**
 * Normalizes a hash or route string into a strict allowlisted route ID.
 * Never retains project IDs, unit IDs, file paths, topic names, query params, or secrets.
 */
export function sanitizeRouteId(hashOrRoute) {
  let raw = String(hashOrRoute || "").trim();
  const hashIdx = raw.indexOf("#");
  if (hashIdx >= 0) raw = raw.slice(hashIdx + 1);
  const queryIdx = raw.indexOf("?");
  if (queryIdx >= 0) raw = raw.slice(0, queryIdx);
  raw = raw.replace(/^\/+/, "").replace(/\/+$/, "").toLowerCase();
  if (!raw) return "home";

  const parts = raw.split("/").filter(Boolean);
  const head = parts[0] || "";
  const sub = parts[1] || "";

  if (head === "home" || head === "overview") return "home";
  if (head === "myboard") return "myboard";
  if (head === "map") return "map";
  if (head === "editor") return "editor";
  if (head === "settings") return "settings";
  if (head === "assistant" || head === "chat") return "assistant";

  if (head === "execute") {
    if (sub === "files") return "editor";
    if (sub && Object.prototype.hasOwnProperty.call(EXECUTE_SUB_MAP, sub)) {
      return EXECUTE_SUB_MAP[sub];
    }
    return "execute";
  }
  if (head === "tasks") return "execute";

  if (head === "research") {
    if (sub === "graph") return "map";
    if (sub && Object.prototype.hasOwnProperty.call(RESEARCH_SUB_MAP, sub)) {
      return RESEARCH_SUB_MAP[sub];
    }
    return "research";
  }
  if (head === "ideas") return "research:ideas";
  if (head === "plan") {
    if (sub && Object.prototype.hasOwnProperty.call(RESEARCH_SUB_MAP, sub)) {
      return RESEARCH_SUB_MAP[sub];
    }
    return "research";
  }

  if (head === "output") {
    return sub === "distribution" ? "output:distribution" : "output";
  }
  if (head === "production") return "output";
  if (head === "distribution") return "output:distribution";

  return "other";
}

/**
 * Enforces a strict field allowlist and slug validation on a raw event object.
 * Returns null if required fields (kind, target) are invalid.
 * Guarantees zero leakage of arbitrary text, titles, URLs, or unknown fields.
 */
export function sanitizeEvent(raw, { now = Date.now() } = {}) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;

  const kind = typeof raw.kind === "string" ? raw.kind.trim() : "";
  if (!VALID_KINDS.has(kind)) return null;

  if (typeof raw.target !== "string") return null;
  const target = raw.target.trim();
  if (!TARGET_SLUG_RE.test(target)) return null;

  const rawTs = Number(raw.ts);
  const ts = Number.isFinite(rawTs) && rawTs > 0 ? Math.floor(rawTs) : Math.floor(now);

  const rawDwell = Number(raw.dwell_ms);
  const dwell_ms = Number.isFinite(rawDwell) && rawDwell > 0
    ? Math.min(MAX_DWELL_MS, Math.round(rawDwell))
    : 0;

  const viewport = typeof raw.viewport === "string" && VALID_VIEWPORTS.has(raw.viewport)
    ? raw.viewport
    : "desktop";

  const ui_mode = typeof raw.ui_mode === "string" && VALID_UI_MODES.has(raw.ui_mode)
    ? raw.ui_mode
    : "full";

  const clean = { ts, kind, target, dwell_ms, viewport, ui_mode };

  if (typeof raw.variant === "string") {
    const variant = raw.variant.trim().toLowerCase();
    if (variant && VARIANT_SLUG_RE.test(variant)) {
      clean.variant = variant;
    }
  }

  return clean;
}

/**
 * Pure ring-buffer append: sanitizes `raw`, appends to a copy of `events`,
 * and evicts the oldest entries if length exceeds `maxEvents`.
 */
export function appendTelemetryEvent(events, raw, maxEvents = TELEMETRY_MAX_EVENTS) {
  const list = Array.isArray(events) ? events.slice() : [];
  const limit = Math.max(1, Math.floor(Number(maxEvents) || TELEMETRY_MAX_EVENTS));
  const clean = sanitizeEvent(raw);
  if (!clean) {
    return list.length > limit ? list.slice(list.length - limit) : list;
  }
  list.push(clean);
  if (list.length > limit) {
    return list.slice(list.length - limit);
  }
  return list;
}

function normalizeRouteTarget(target) {
  return target.startsWith("route:") ? target : `route:${target}`;
}

/**
 * Computes aggregated behavior analytics from raw or sanitized telemetry events.
 */
export function analyzeTelemetry(events, { now = Date.now(), knownSurfaces = KNOWN_UI_SURFACES } = {}) {
  const clean = [];
  if (Array.isArray(events)) {
    for (let i = 0; i < events.length; i += 1) {
      const ev = sanitizeEvent(events[i], { now });
      if (ev) clean.push({ ev, idx: i });
    }
  }
  clean.sort((a, b) => (a.ev.ts - b.ev.ts) || (a.idx - b.idx));
  const ordered = clean.map((item) => item.ev);

  const viewportMix = { mobile: 0, tablet: 0, desktop: 0 };
  const uiModeMix = { simple: 0, full: 0 };
  let routeViews = 0;
  let uiActions = 0;
  let totalDwellMs = 0;
  let routeDwellTotal = 0;

  const routeMap = new Map();
  const actionMap = new Map();
  const surfaceHits = new Map();

  // Split into sessions by SESSION_GAP_MS
  const sessions = [];
  let currentSession = [];
  let prevTs = null;

  for (const ev of ordered) {
    viewportMix[ev.viewport] = (viewportMix[ev.viewport] || 0) + 1;
    uiModeMix[ev.ui_mode] = (uiModeMix[ev.ui_mode] || 0) + 1;
    totalDwellMs += ev.dwell_ms;

    if (prevTs !== null && ev.ts - prevTs > SESSION_GAP_MS) {
      if (currentSession.length) sessions.push(currentSession);
      currentSession = [];
    }
    currentSession.push(ev);
    prevTs = ev.ts;

    if (ev.kind === "route_view") {
      routeViews += 1;
      routeDwellTotal += ev.dwell_ms;
      const entry = routeMap.get(ev.target) || { target: ev.target, visits: 0, totalDwellMs: 0 };
      entry.visits += 1;
      entry.totalDwellMs += ev.dwell_ms;
      routeMap.set(ev.target, entry);

      surfaceHits.set(ev.target, (surfaceHits.get(ev.target) || 0) + 1);
      const prefixed = normalizeRouteTarget(ev.target);
      if (prefixed !== ev.target) {
        surfaceHits.set(prefixed, (surfaceHits.get(prefixed) || 0) + 1);
      }
    } else if (ev.kind === "ui_action") {
      uiActions += 1;
      const entry = actionMap.get(ev.target) || { target: ev.target, count: 0, variants: {} };
      entry.count += 1;
      if (ev.variant) {
        entry.variants[ev.variant] = (entry.variants[ev.variant] || 0) + 1;
      }
      actionMap.set(ev.target, entry);
      surfaceHits.set(ev.target, (surfaceHits.get(ev.target) || 0) + 1);
    }
  }
  if (currentSession.length) sessions.push(currentSession);

  const firstTs = ordered.length ? ordered[0].ts : null;
  const lastTs = ordered.length ? ordered[ordered.length - 1].ts : null;
  const spanMs = firstTs !== null && lastTs !== null ? Math.max(0, lastTs - firstTs) : 0;

  const topRoutes = [...routeMap.values()]
    .map((r) => ({
      target: r.target,
      visits: r.visits,
      totalDwellMs: r.totalDwellMs,
      avgDwellMs: r.visits > 0 ? Math.round(r.totalDwellMs / r.visits) : 0,
      dwellShare: routeDwellTotal > 0 ? r.totalDwellMs / routeDwellTotal : 0,
    }))
    .sort((a, b) => (b.totalDwellMs - a.totalDwellMs) || (b.visits - a.visits) || a.target.localeCompare(b.target));

  const topActions = [...actionMap.values()]
    .map((a) => ({
      target: a.target,
      count: a.count,
      share: uiActions > 0 ? a.count / uiActions : 0,
      variants: a.variants,
    }))
    .sort((a, b) => (b.count - a.count) || a.target.localeCompare(b.target));

  // Transitions (2-step and 3-step within each session; consecutive identical routes collapsed)
  const pairCounts = new Map();
  const tripleCounts = new Map();

  for (const sess of sessions) {
    const seq = [];
    for (const ev of sess) {
      const prev = seq.length ? seq[seq.length - 1] : null;
      if (ev.kind === "route_view" && prev && prev.kind === "route_view" && prev.target === ev.target) {
        continue;
      }
      seq.push(ev);
    }
    for (let i = 0; i + 1 < seq.length; i += 1) {
      const a = seq[i].target;
      const b = seq[i + 1].target;
      const key2 = `${a} -> ${b}`;
      const existing2 = pairCounts.get(key2) || { path: key2, steps: [a, b], length: 2, count: 0 };
      existing2.count += 1;
      pairCounts.set(key2, existing2);

      if (i + 2 < seq.length) {
        const c = seq[i + 2].target;
        const key3 = `${a} -> ${b} -> ${c}`;
        const existing3 = tripleCounts.get(key3) || { path: key3, steps: [a, b, c], length: 3, count: 0 };
        existing3.count += 1;
        tripleCounts.set(key3, existing3);
      }
    }
  }

  const sortTransitions = (a, b) => (b.count - a.count) || (a.length - b.length) || a.path.localeCompare(b.path);
  const topPairs = [...pairCounts.values()].sort(sortTransitions).slice(0, 12);
  const topTriples = [...tripleCounts.values()].sort(sortTransitions).slice(0, 8);
  const topTransitions = [...topPairs, ...topTriples].sort(sortTransitions);

  // Low-frequency / unused candidates from known surfaces
  const totalEvents = ordered.length;
  const surfaces = Array.isArray(knownSurfaces) ? knownSurfaces : [];
  const lowFreqCandidates = [];
  for (const surface of surfaces) {
    if (!surface || !surface.target) continue;
    const count = surfaceHits.get(surface.target) || 0;
    if (count === 0 || (totalEvents >= 10 && count <= 1)) {
      lowFreqCandidates.push({
        target: surface.target,
        kind: surface.kind || (surface.target.startsWith("route:") ? "route_view" : "ui_action"),
        labelKey: surface.labelKey || "",
        count,
      });
    }
  }
  lowFreqCandidates.sort((a, b) => (a.count - b.count) || a.kind.localeCompare(b.kind) || a.target.localeCompare(b.target));

  return {
    generatedAt: Math.floor(now),
    summary: {
      totalEvents,
      routeViews,
      uiActions,
      sessionCount: sessions.length,
      totalDwellMs,
      firstTs,
      lastTs,
      spanMs,
      viewportMix,
      uiModeMix,
    },
    topRoutes,
    topActions,
    topTransitions,
    lowFreqCandidates,
  };
}

/**
 * Formats a duration in ms into a compact human-readable string (e.g., "12s", "4m 30s", "1h 15m").
 */
export function formatDurationMs(ms, lang = "en") {
  const val = Math.max(0, Math.round(Number(ms) || 0));
  const zh = String(lang || "").startsWith("zh");
  if (val < 1000) return zh ? "0秒" : "0s";
  const totalSec = Math.round(val / 1000);
  if (totalSec < 60) return zh ? `${totalSec}秒` : `${totalSec}s`;
  const totalMin = Math.floor(totalSec / 60);
  const sec = totalSec % 60;
  if (totalMin < 60) {
    if (zh) return sec ? `${totalMin}分${sec}秒` : `${totalMin}分`;
    return sec ? `${totalMin}m ${sec}s` : `${totalMin}m`;
  }
  const hrs = Math.floor(totalMin / 60);
  const min = totalMin % 60;
  if (zh) return min ? `${hrs}小时${min}分` : `${hrs}小时`;
  return min ? `${hrs}h ${min}m` : `${hrs}h`;
}

/**
 * Formats a time span in ms (between first and last recorded event).
 */
export function formatSpanMs(ms, lang = "en") {
  const val = Math.max(0, Math.round(Number(ms) || 0));
  const zh = String(lang || "").startsWith("zh");
  if (val < 60 * 1000) return zh ? "< 1分钟" : "< 1m";
  const mins = Math.round(val / (60 * 1000));
  if (mins < 60) return zh ? `${mins}分钟` : `${mins}m`;
  const hrs = Math.floor(mins / 60);
  const remMin = mins % 60;
  if (hrs < 24) {
    if (zh) return remMin ? `${hrs}小时${remMin}分` : `${hrs}小时`;
    return remMin ? `${hrs}h ${remMin}m` : `${hrs}h`;
  }
  const days = Math.floor(hrs / 24);
  const remHrs = hrs % 24;
  if (zh) return remHrs ? `${days}天${remHrs}小时` : `${days}天`;
  return remHrs ? `${days}d ${remHrs}h` : `${days}d`;
}

function pct(ratio) {
  return `${(Math.max(0, Number(ratio) || 0) * 100).toFixed(1)}%`;
}

function isoDate(ts) {
  if (!Number.isFinite(ts) || ts <= 0) return "-";
  try {
    return new Date(ts).toISOString().replace("T", " ").slice(0, 19) + " UTC";
  } catch {
    return "-";
  }
}

/**
 * Generates a structured Markdown report ready to paste straight into an ARK Agent
 * for UI framework & layout optimization analysis.
 */
export function formatTelemetryMarkdown(report, { lang = "en", resolveLabel = null } = {}) {
  const zh = String(lang || "").startsWith("zh");
  const r = report || analyzeTelemetry([]);
  const s = r.summary || {};
  const labelOf = (target) => {
    const custom = typeof resolveLabel === "function" ? resolveLabel(target) : "";
    return custom && custom !== target ? `${custom} (\`${target}\`)` : `\`${target}\``;
  };
  const vp = s.viewportMix || { mobile: 0, tablet: 0, desktop: 0 };
  const mode = s.uiModeMix || { simple: 0, full: 0 };

  const lines = [];
  if (zh) {
    lines.push("# ARK Studio 使用轨迹分析报告（Debug 元数据）");
    lines.push("");
    lines.push(`> 生成时间：${isoDate(r.generatedAt || Date.now())} · 仅包含页面/按钮交互元数据与停留时长，不含任何正文、标题或聊天内容。`);
    lines.push("");
    lines.push("## 1. 概览指标");
    lines.push("");
    lines.push("| 指标 | 数值 |");
    lines.push("| --- | --- |");
    lines.push(`| 总事件数 | ${s.totalEvents || 0}（页面访问 ${s.routeViews || 0} / 功能操作 ${s.uiActions || 0}） |`);
    lines.push(`| 使用会话数 | ${s.sessionCount || 0}（30 分钟无操作切分） |`);
    lines.push(`| 累计活跃时长 | ${formatDurationMs(s.totalDwellMs || 0, "zh")} |`);
    lines.push(`| 覆盖时间跨度 | ${s.firstTs ? `${formatSpanMs(s.spanMs || 0, "zh")}（${isoDate(s.firstTs)} ~ ${isoDate(s.lastTs)}）` : "-"} |`);
    lines.push(`| 视口分布 | desktop ${vp.desktop || 0} / tablet ${vp.tablet || 0} / mobile ${vp.mobile || 0} |`);
    lines.push(`| 界面模式分布 | full ${mode.full || 0} / simple ${mode.simple || 0} |`);
    lines.push("");
    lines.push("## 2. 高频页面与停留占比（Top Routes）");
    lines.push("");
    if (r.topRoutes?.length) {
      lines.push("| 页面 | 访问次数 | 累计停留 | 平均停留 | 停留占比 |");
      lines.push("| --- | ---: | ---: | ---: | ---: |");
      for (const row of r.topRoutes.slice(0, 15)) {
        lines.push(`| ${labelOf(row.target)} | ${row.visits} | ${formatDurationMs(row.totalDwellMs, "zh")} | ${formatDurationMs(row.avgDwellMs, "zh")} | ${pct(row.dwellShare)} |`);
      }
    } else {
      lines.push("_暂无页面访问记录。_");
    }
    lines.push("");
    lines.push("## 3. 高频功能操作（Top Actions）");
    lines.push("");
    if (r.topActions?.length) {
      lines.push("| 功能操作 | 次数 | 占比 |");
      lines.push("| --- | ---: | ---: |");
      for (const row of r.topActions.slice(0, 20)) {
        lines.push(`| ${labelOf(row.target)} | ${row.count} | ${pct(row.share)} |`);
      }
    } else {
      lines.push("_暂无功能操作记录。_");
    }
    lines.push("");
    lines.push("## 4. 高频操作路径（Top Transitions）");
    lines.push("");
    if (r.topTransitions?.length) {
      lines.push("| 路径 | 步数 | 出现次数 |");
      lines.push("| --- | ---: | ---: |");
      for (const tr of r.topTransitions.slice(0, 15)) {
        const prettyPath = (tr.steps || []).map((st) => `\`${st}\``).join(" → ");
        lines.push(`| ${prettyPath} | ${tr.length} | ${tr.count} |`);
      }
    } else {
      lines.push("_暂无明显连续路径。_");
    }
    lines.push("");
    lines.push("## 5. 低频 / 零触达入口（精简与折叠候选）");
    lines.push("");
    if (r.lowFreqCandidates?.length) {
      for (const cand of r.lowFreqCandidates) {
        lines.push(`- ${labelOf(cand.target)}：${cand.count} 次`);
      }
    } else {
      lines.push("_所有已知核心入口均有稳定触达。_");
    }
    lines.push("");
    lines.push("---");
    lines.push("请基于以上真实使用轨迹，提出 ARK Studio 界面精简、高频路径缩短、低频入口折叠与默认视图优化建议。");
  } else {
    /* i18n-ignore-start: bilingual telemetry markdown report (en branch; zh branch above) */
    lines.push("# ARK Studio Usage Trajectory Report (Debug Metadata)");
    lines.push("");
    lines.push(`> Generated: ${isoDate(r.generatedAt || Date.now())} · Strictly interaction metadata & dwell time; zero document, title, or chat content.`);
    lines.push("");
    lines.push("## 1. Summary");
    lines.push("");
    lines.push("| Metric | Value |");
    lines.push("| --- | --- |");
    lines.push(`| Total Events | ${s.totalEvents || 0} (route views: ${s.routeViews || 0} / UI actions: ${s.uiActions || 0}) |`);
    lines.push(`| Sessions | ${s.sessionCount || 0} (30-min idle split) |`);
    lines.push(`| Total Active Dwell | ${formatDurationMs(s.totalDwellMs || 0, "en")} |`);
    lines.push(`| Time Span | ${s.firstTs ? `${formatSpanMs(s.spanMs || 0, "en")} (${isoDate(s.firstTs)} ~ ${isoDate(s.lastTs)})` : "-"} |`);
    lines.push(`| Viewport Mix | desktop ${vp.desktop || 0} / tablet ${vp.tablet || 0} / mobile ${vp.mobile || 0} |`);
    lines.push(`| UI Mode Mix | full ${mode.full || 0} / simple ${mode.simple || 0} |`);
    lines.push("");
    lines.push("## 2. Top Routes & Dwell Share");
    lines.push("");
    if (r.topRoutes?.length) {
      lines.push("| Route | Visits | Total Dwell | Avg Dwell | Dwell Share |");
      lines.push("| --- | ---: | ---: | ---: | ---: |");
      for (const row of r.topRoutes.slice(0, 15)) {
        lines.push(`| ${labelOf(row.target)} | ${row.visits} | ${formatDurationMs(row.totalDwellMs, "en")} | ${formatDurationMs(row.avgDwellMs, "en")} | ${pct(row.dwellShare)} |`);
      }
    } else {
      lines.push("_No route views recorded yet._");
    }
    lines.push("");
    lines.push("## 3. Top UI Actions");
    lines.push("");
    if (r.topActions?.length) {
      lines.push("| Action | Count | Share |");
      lines.push("| --- | ---: | ---: |");
      for (const row of r.topActions.slice(0, 20)) {
        lines.push(`| ${labelOf(row.target)} | ${row.count} | ${pct(row.share)} |`);
      }
    } else {
      lines.push("_No UI actions recorded yet._");
    }
    lines.push("");
    lines.push("## 4. Top Transitions");
    lines.push("");
    if (r.topTransitions?.length) {
      lines.push("| Transition | Steps | Count |");
      lines.push("| --- | ---: | ---: |");
      for (const tr of r.topTransitions.slice(0, 15)) {
        const prettyPath = (tr.steps || []).map((st) => `\`${st}\``).join(" → ");
        lines.push(`| ${prettyPath} | ${tr.length} | ${tr.count} |`);
      }
    } else {
      lines.push("_No recurring transitions recorded yet._");
    }
    lines.push("");
    lines.push("## 5. Low-Frequency / Unused Surfaces (Simplification Candidates)");
    lines.push("");
    if (r.lowFreqCandidates?.length) {
      for (const cand of r.lowFreqCandidates) {
        lines.push(`- ${labelOf(cand.target)}: ${cand.count} hits`);
      }
    } else {
      lines.push("_All known core surfaces are actively used._");
    }
    lines.push("");
    lines.push("---");
    lines.push("Based on this usage trajectory, please suggest UI simplifications, shortcuts for frequent workflows, folding low-frequency surfaces, and default view improvements for ARK Studio.");
    /* i18n-ignore-end */
  }

  return lines.join("\n");
}

/**
 * Formats events as JSON Lines (one strictly sanitized JSON object per line).
 */
export function formatTelemetryJsonl(events) {
  if (!Array.isArray(events) || !events.length) return "";
  const out = [];
  for (const raw of events) {
    const clean = sanitizeEvent(raw);
    if (clean) out.push(JSON.stringify(clean));
  }
  return out.join("\n");
}
