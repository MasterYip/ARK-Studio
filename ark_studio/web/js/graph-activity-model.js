// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Activity mode of the Force graph (2D and 3D): recently active nodes stay
// opaque, quiet ones fade towards a minimum opacity.  Pure and DOM-free so
// tests/js/graph_activity.test.mjs can import it.
//
// Settings (per person in this browser, like the 3D view settings):
//   on      the mode is active
//   source  "last": time since the node's last activity (edits, status
//           changes, comments, links; GET /api/graph/activity, else
//           updated_at); "count": activity rows in the last `days` days,
//           scaled against the busiest node and weighted by recency
//   min     opacity of a node without recent activity (0.08 .. 0.6)
//   curve   "exp": halves every `days`; "linear": reaches the minimum
//           after `days`; "step": full inside `days`, the minimum after
//   days    half-life or window in whole days, 1 .. 30 (DAY_RANGE); the
//           menu's slider is logarithmic (daysToSlider / sliderToDays)
//   live    nodes an agent is on right now are always opaque
// Selected, hovered and searched nodes are always opaque (focusAlpha).

export const DAY_RANGE = { min: 1, max: 30 };
// Slider positions 0 .. DAY_SLIDER_STEPS map to days on a log scale: the
// short spans (1, 2, 3 days) get most of the track, 29 -> 30 still about ten
// positions, so every whole day is reachable and a drag stays smooth.
export const DAY_SLIDER_STEPS = 1000;
export const ACTIVITY_CURVES = ["exp", "linear", "step"];
export const ACTIVITY_SOURCES = ["last", "count"];
export const MIN_OPACITY = { min: 0.08, max: 0.6, step: 0.01 };
export const DEFAULT_IGNORED_TAG_PREFIXES = "branch, line, area, seq, pin";
export const ACTIVITY_DEFAULTS = Object.freeze({
  on: false, source: "last", min: 0.15, curve: "exp", days: 7, live: true,
  ignoreMetaTags: true, ignoredTagPrefixes: "",
});

/** Clean a comma-separated list of tag prefixes (lowercase, no trailing ":"). */
export function normalizeIgnoredTagPrefixes(raw) {
  if (typeof raw !== "string") return "";
  const seen = new Set();
  const out = [];
  for (const part of raw.slice(0, 240).split(",")) {
    const clean = part.trim().toLowerCase().replace(/:+$/, "");
    if (!clean || seen.has(clean)) continue;
    seen.add(clean);
    out.push(clean);
  }
  return out.join(", ");
}

/** Query value for GET /api/graph/activity?ignore_tags=... */
export function activityIgnoreTagsParam(settings) {
  const s = normalizeActivitySettings(settings);
  if (!s.ignoreMetaTags) return "0";
  const list = normalizeIgnoredTagPrefixes(s.ignoredTagPrefixes);
  return list ? list.replace(/\s+/g, "") : "1";
}

const DAY_MS = 86400000;
const KEY = "ark.graphActivity.v1";

const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

/**
 * Whole days in DAY_RANGE.  Whole days because the server counts activity in
 * whole days (GET /api/graph/activity?days=N); older saved values above 30
 * (the former 90-day choice) clamp to 30.
 */
export function roundDays(days) {
  const n = Number(days);
  if (!Number.isFinite(n)) return ACTIVITY_DEFAULTS.days;
  return clamp(Math.round(n), DAY_RANGE.min, DAY_RANGE.max);
}

/** Slider position (0 .. DAY_SLIDER_STEPS) -> days, log scale. */
export function sliderToDays(pos) {
  const k = clamp(Number(pos) || 0, 0, DAY_SLIDER_STEPS) / DAY_SLIDER_STEPS;
  return roundDays(DAY_RANGE.min * (DAY_RANGE.max / DAY_RANGE.min) ** k);
}

/** Days -> slider position (0 .. DAY_SLIDER_STEPS), log scale. */
export function daysToSlider(days) {
  const d = roundDays(days);
  return Math.round(DAY_SLIDER_STEPS * Math.log(d / DAY_RANGE.min) / Math.log(DAY_RANGE.max / DAY_RANGE.min));
}

export function normalizeActivitySettings(raw) {
  const v = raw && typeof raw === "object" && !Array.isArray(raw) ? raw : {};
  const d = ACTIVITY_DEFAULTS;
  const min = Number(v.min);
  return {
    on: typeof v.on === "boolean" ? v.on : d.on,
    source: ACTIVITY_SOURCES.includes(v.source) ? v.source : d.source,
    min: Number.isFinite(min) ? Math.round(clamp(min, MIN_OPACITY.min, MIN_OPACITY.max) * 100) / 100 : d.min,
    curve: ACTIVITY_CURVES.includes(v.curve) ? v.curve : d.curve,
    days: v.days === null || v.days === undefined || v.days === "" ? d.days : roundDays(v.days),
    live: typeof v.live === "boolean" ? v.live : d.live,
    ignoreMetaTags: typeof v.ignoreMetaTags === "boolean" ? v.ignoreMetaTags : d.ignoreMetaTags,
    ignoredTagPrefixes: typeof v.ignoredTagPrefixes === "string" ? normalizeIgnoredTagPrefixes(v.ignoredTagPrefixes) : d.ignoredTagPrefixes,
  };
}

export function loadActivitySettings(storage, user) {
  try { return normalizeActivitySettings(JSON.parse(storage?.getItem(`${KEY}:${user || "_"}`) || "null")); }
  catch { return normalizeActivitySettings(null); }
}

export function saveActivitySettings(storage, user, settings) {
  try { storage?.setItem(`${KEY}:${user || "_"}`, JSON.stringify(normalizeActivitySettings(settings))); }
  catch { /* storage can be unavailable */ }
}

/**
 * Opacity for an activity `age` in ms (now - last activity).  A missing
 * time gives the minimum; now or a future time gives 1.
 */
export function decayAlpha(age, settings) {
  const s = normalizeActivitySettings(settings);
  if (age === null || age === undefined || Number.isNaN(age)) return s.min;
  if (age <= 0) return 1;
  if (!Number.isFinite(age)) return s.min;
  const span = s.days * DAY_MS;
  let k;
  if (s.curve === "linear") k = 1 - age / span;
  else if (s.curve === "step") k = age <= span ? 1 : 0;
  else k = 0.5 ** (age / span);
  return s.min + (1 - s.min) * clamp(k, 0, 1);
}

function parseActivityTimeMs(value) {
  if (!value) return null;
  const ms = typeof value === "number" ? value : Date.parse(value);
  return Number.isFinite(ms) ? ms : null;
}

/** Latest of the server's activity time and the node's own timestamps (ms), or null. */
export function lastActivityMs(node, serverAt) {
  let best = null;
  for (const value of [serverAt, node?.last_activity_at, node?.updated_at, node?.created_at]) {
    const ms = parseActivityTimeMs(value);
    if (ms !== null && (best === null || ms > best)) best = ms;
  }
  return best;
}

/**
 * Effective activity timestamp (ms).  When `filtered` is true (the server
 * excluded housekeeping tag-only edits such as branch reorganization), the
 * server's filtered timestamp is authoritative and is NOT overridden by a
 * tag-bumped `node.updated_at`; if a node has no substantive activity rows,
 * fall back to `created_at` before `updated_at`.
 */
export function effectiveActivityMs(node, serverAt, filtered = false) {
  if (!filtered) return lastActivityMs(node, serverAt);
  const srv = parseActivityTimeMs(serverAt);
  if (srv !== null) return srv;
  const created = parseActivityTimeMs(node?.created_at);
  if (created !== null) return created;
  return lastActivityMs(node, null);
}

/**
 * Map id -> opacity for every node.  `data` is the /api/graph/activity
 * reply ({last: {id: iso}, count: {id: n}, filtered?: bool}) or null.  `live`
 * is a Set of ids (as strings) agents are on right now.
 */
export function computeActivityAlphas(nodes, data, settings, now = Date.now(), live = null) {
  const s = normalizeActivitySettings(settings);
  const last = data?.last || {};
  const count = data?.count || {};
  const filtered = Boolean(data?.filtered);
  const out = new Map();
  let busiest = 0;
  if (s.source === "count") for (const node of nodes || []) busiest = Math.max(busiest, Number(count[node.id]) || 0);
  for (const node of nodes || []) {
    const key = String(node.id);
    if (s.live && live?.has(key)) { out.set(node.id, 1); continue; }
    const at = effectiveActivityMs(node, last[key], filtered);
    const recency = decayAlpha(at === null ? null : now - at, s);
    if (s.source !== "count") { out.set(node.id, recency); continue; }
    const n = Number(count[key]) || 0;
    if (!n || !busiest) { out.set(node.id, at !== null && now - at <= 0 ? 1 : s.min); continue; }
    // Busier nodes are brighter (log scale); the busiest one is opaque when
    // it was also active just now.
    const share = Math.log1p(n) / Math.log1p(busiest);
    const weight = (recency - s.min) / (1 - s.min);
    out.set(node.id, s.min + (1 - s.min) * share * (0.5 + 0.5 * weight));
  }
  return out;
}

/** Selected, hovered and searched nodes are always opaque. */
export function focusAlpha(alpha, { selected = false, hovered = false, searched = false } = {}) {
  if (selected || hovered || searched) return 1;
  return Number.isFinite(alpha) ? clamp(alpha, 0, 1) : 1;
}

/** An edge is as visible as its more active end. */
export function edgeActivityAlpha(a, b) {
  return Math.max(Number.isFinite(a) ? a : 1, Number.isFinite(b) ? b : 1);
}

/** Opacity steps of 0.05 (keeps the canvas's batched edge paths few). */
export function quantizeAlpha(alpha) {
  return Math.round(clamp(alpha, 0, 1) * 20) / 20;
}

/** Blend towards 1 while the mode fades in or out (`mix` 0 = off, 1 = on). */
export function mixAlpha(alpha, mix) {
  return 1 - clamp(mix, 0, 1) * (1 - (Number.isFinite(alpha) ? alpha : 1));
}

// ---- Activity filter (filter rail > Time > Activity) ----------------------
// The rail hides nodes whose activity score is below a threshold.  The score
// is the graph opacity's own model without the minimum-opacity floor: 0..1,
// 1 = active just now, using the person's activity settings (source, curve,
// days).  Agents' presence does not count here, so a filter result does not
// change while someone merely looks at a node.

export const ACTIVITY_FILTER = Object.freeze({ min: 0, max: 1, step: 0.05, initial: 0.3 });

/** A threshold in 0..1, in 0.05 steps; anything unreadable is 0 (no filter). */
export function activityFilterValue(value) {
  const n = Number(value);
  if (!Number.isFinite(n) || n <= 0) return 0;
  return Math.round(clamp(n, 0, 1) * 20) / 20;
}

/** Map id -> activity score (0..1) for every node. */
export function activityScores(nodes, data, settings, now = Date.now()) {
  const s = { ...normalizeActivitySettings(settings), live: false };
  const out = new Map();
  for (const [id, alpha] of computeActivityAlphas(nodes, data, s, now, null)) {
    out.set(id, clamp((alpha - s.min) / (1 - s.min), 0, 1));
  }
  return out;
}

/** Nodes whose score reaches `min` (0 keeps every node). */
export function filterByActivity(nodes, scores, min) {
  const threshold = activityFilterValue(min);
  if (!threshold) return [...(nodes || [])];
  return (nodes || []).filter((node) => (scores.get(node.id) ?? 0) >= threshold - 1e-9);
}

/**
 * Roughly how recent the last activity of a node at score `min` is, in
 * days, for the rail's "active within about N days" note.  Only the
 * last-activity source maps to an age; null otherwise.
 */
export function activityAgeDays(min, settings) {
  const s = normalizeActivitySettings(settings);
  const v = activityFilterValue(min);
  if (s.source !== "last" || v <= 0) return null;
  if (s.curve === "step") return s.days;
  const days = s.curve === "linear" ? s.days * (1 - v) : s.days * Math.log2(1 / v);
  return Math.max(0, Math.round(days * 10) / 10);
}

// Where the browser's current activity data and settings come from
// (activity-data.js sets it; tests can too).  Returns {data, settings}.
let activitySource = null;

export function setActivitySource(fn) {
  activitySource = typeof fn === "function" ? fn : null;
}

/** The current {data, settings} (defaults without a source). */
export function currentActivity() {
  let current = null;
  try { current = activitySource?.() || null; } catch { current = null; }
  return { data: current?.data || null, settings: normalizeActivitySettings(current?.settings) };
}
