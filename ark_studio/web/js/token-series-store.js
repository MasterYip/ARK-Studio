// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Lightweight token-series API client, per-scope multi-window TTL cache, idle prefetch,
// and 404 fallback tracker for instant curve window switching (T-0589 / T-0588).
import { CURVE_WINDOWS, normalizeCurveWindow } from "./home-widgets-model.js";
import { tokenSeriesSessionId } from "./token-series-session.js";
export { tokenSeriesSessionId } from "./token-series-session.js";
import { serverJSON } from "./widgets/widget-shared.js";

const FRESH_TTL_MS = 30_000;
const MAX_AGE_TTL_MS = 180_000;
const AGENT_SERIES_COUNT = 8;

const cache = new Map(); // `${scopeKey}::${win}` -> { tokenSeries, fetchedAt }
const inFlight = new Map(); // key -> Promise
const prefetchedScopes = new Map(); // scopeKey -> fetchedAt
let endpointSupported = null; // null = unknown, true = supported, false = 404/405 old server

/**
 * Sorts window token_series sessions strictly by window token usage descending,
 * using `running` state only as a tie-breaker (never squeezing out historical sessions).
 */
export function sortTokenSeriesSessions(sessions = []) {
  return [...(Array.isArray(sessions) ? sessions : [])].sort((a, b) => {
    const ta = Number(a?.tokens_1h) || 0;
    const tb = Number(b?.tokens_1h) || 0;
    const ra = String(a?.state || "").toLowerCase() === "running" ? 1 : 0;
    const rb = String(b?.state || "").toLowerCase() === "running" ? 1 : 0;
    return (tb - ta)
      || (rb - ra)
      || ((Number(b?.total_tokens) || 0) - (Number(a?.total_tokens) || 0))
      || String(a?.id || "").localeCompare(String(b?.id || ""));
  });
}

/**
 * Resolves a runtimeCommandPanel `projectId` (`"prj_..."`, `"unified:all"`, `"unified:p1,p2"`)
 * into a normalized `{ scopeKey, projectParam, projectIds }` descriptor.
 */
export function resolveTokenSeriesScope(projectId = "", ctx = null) {
  const raw = String(projectId || "").trim();
  if (raw.startsWith("unified:")) {
    const rest = raw.slice("unified:".length).trim();
    if (rest === "none") {
      return { scopeKey: "", projectParam: "", projectIds: null };
    }
    if (!rest || rest === "all") {
      return { scopeKey: "all", projectParam: "all", projectIds: null };
    }
    const ids = rest.split(",").map((s) => s.trim()).filter(Boolean).sort();
    if (ids.length === 1) {
      return { scopeKey: ids[0], projectParam: ids[0], projectIds: ids };
    }
    if (ids.length > 1) {
      return { scopeKey: `multi:${ids.join(",")}`, projectParam: null, projectIds: ids };
    }
    return { scopeKey: "all", projectParam: "all", projectIds: null };
  }
  const pid = raw || String(ctx?.S?.project?.id || "").trim();
  if (!pid) return { scopeKey: "", projectParam: "", projectIds: null };
  return { scopeKey: pid, projectParam: pid, projectIds: [pid] };
}

function cacheKey(scopeKey, win) {
  return `${scopeKey}::${normalizeCurveWindow(win)}`;
}

function isUsableTokenSeries(ts) {
  return Boolean(ts && typeof ts === "object" && (Array.isArray(ts.buckets) || Array.isArray(ts.sessions)));
}

/** Stores a known `token_series` payload in the per-scope TTL cache. */
export function seedTokenSeries(scopeOrKey, tokenSeries, { now = Date.now() } = {}) {
  const scopeKey = typeof scopeOrKey === "string" ? scopeOrKey : (scopeOrKey?.scopeKey || "");
  if (!scopeKey || !isUsableTokenSeries(tokenSeries)) return;
  const win = normalizeCurveWindow(tokenSeries.window_label || "1h");
  cache.set(cacheKey(scopeKey, win), { tokenSeries, fetchedAt: now });
}

/** Reads a cached `token_series` for `(scope, win)` if within TTL, else `null`. */
export function getCachedTokenSeries(scopeOrKey, win, { allowStale = false, now = Date.now() } = {}) {
  const scopeKey = typeof scopeOrKey === "string" ? scopeOrKey : (scopeOrKey?.scopeKey || "");
  if (!scopeKey) return null;
  const entry = cache.get(cacheKey(scopeKey, win));
  if (!entry) return null;
  const age = now - entry.fetchedAt;
  if (age <= (allowStale ? MAX_AGE_TTL_MS : FRESH_TTL_MS)) {
    return entry.tokenSeries;
  }
  if (age > MAX_AGE_TTL_MS) cache.delete(cacheKey(scopeKey, win));
  return null;
}

export function isTokenSeriesEndpointSupported() {
  return endpointSupported;
}

export function resetTokenSeriesStore() {
  cache.clear();
  inFlight.clear();
  prefetchedScopes.clear();
  endpointSupported = null;
}

function isNotFoundError(err) {
  const code = String(err?.code || "").toUpperCase();
  if (code === "PROJECT_NOT_FOUND") return false;
  const msg = String(err?.message || "");
  if (/project not found/i.test(msg)) return false;
  const status = Number(err?.status);
  if (status === 404 || status === 405) return true;
  return /\b(404|405)\b/.test(msg);
}

/**
 * Merges multiple single-project `token_series` payloads into one combined `token_series`
 * (used when MyBoard filters to a multi-project subset `unified:p1,p2`).
 */
export function mergeTokenSeriesList(list = [], windowLabel = "1h") {
  const items = (Array.isArray(list) ? list : []).filter(isUsableTokenSeries);
  if (!items.length) return null;
  if (items.length === 1) return items[0];
  let winLabel = normalizeCurveWindow(windowLabel || items[0].window_label || "1h");
  let winMin = Number(items[0].window_min ?? items[0].window_minutes) || 60;
  let bucketMin = Number(items[0].bucket_min) || 1;
  let bucketLen = 0;
  const bucketMap = new Map();
  const sessionMap = new Map();
  for (const ts of items) {
    if (ts.window_label) winLabel = normalizeCurveWindow(ts.window_label);
    if (ts.window_min || ts.window_minutes) winMin = Number(ts.window_min ?? ts.window_minutes) || winMin;
    if (ts.bucket_min) bucketMin = Number(ts.bucket_min) || bucketMin;
    const pBuckets = Array.isArray(ts.buckets) ? ts.buckets : [];
    if (pBuckets.length > bucketLen) bucketLen = pBuckets.length;
    pBuckets.forEach((b, idx) => {
      const k = b?.at || `idx:${idx}`;
      const acc = bucketMap.get(k) || { at: b?.at || "", idx, input: 0, output: 0, cache_read: 0, total: 0, events: 0 };
      acc.input += Number(b?.input) || 0;
      acc.output += Number(b?.output) || 0;
      acc.cache_read += Number(b?.cache_read) || 0;
      acc.total += Number(b?.total) || 0;
      acc.events += Number(b?.events) || 0;
      bucketMap.set(k, acc);
    });
    for (const s of Array.isArray(ts.sessions) ? ts.sessions : []) {
      if (!s?.id) continue;
      const bVals = Array.isArray(s.buckets) ? s.buckets.map((v) => Math.max(0, Number(v) || 0)) : [];
      if (bVals.length > bucketLen) bucketLen = bVals.length;
      const tokensWin = s.tokens_1h != null ? Math.max(0, Number(s.tokens_1h) || 0) : bVals.reduce((a, v) => a + v, 0);
      const next = { ...s, buckets: bVals, tokens_1h: tokensWin, total_tokens: Number(s.total_tokens) || tokensWin };
      const prev = sessionMap.get(s.id);
      if (!prev || next.tokens_1h > prev.tokens_1h || (next.tokens_1h === prev.tokens_1h && next.state === "running" && prev.state !== "running")) {
        sessionMap.set(s.id, next);
      }
    }
  }
  const buckets = [...bucketMap.values()]
    .sort((a, b) => (a.at && b.at ? Date.parse(a.at) - Date.parse(b.at) : a.idx - b.idx))
    .map(({ at, input, output, cache_read, total, events }) => ({ at, input, output, cache_read, total, events }));
  const sessions = sortTokenSeriesSessions([...sessionMap.values()]);
  return {
    window_label: winLabel,
    window_min: winMin,
    window_minutes: winMin,
    bucket_min: bucketMin,
    buckets,
    sessions,
    session_count: sessions.length,
    running_count: sessions.filter((s) => String(s.state || "").toLowerCase() === "running").length,
  };
}

function ingestResponse(scopeKey, requestedWin, reply, now) {
  let matched = null;
  if (reply?.windows && typeof reply.windows === "object") {
    for (const [wKey, ts] of Object.entries(reply.windows)) {
      if (!isUsableTokenSeries(ts)) continue;
      const cleanW = normalizeCurveWindow(ts.window_label || wKey);
      const normalized = { ...ts, window_label: cleanW };
      seedTokenSeries(scopeKey, normalized, { now });
      if (cleanW === requestedWin) matched = normalized;
    }
  }
  const single = reply?.token_series;
  if (isUsableTokenSeries(single)) {
    const cleanW = normalizeCurveWindow(single.window_label || requestedWin);
    const normalized = { ...single, window_label: cleanW };
    seedTokenSeries(scopeKey, normalized, { now });
    if (!matched && cleanW === requestedWin) matched = normalized;
    if (!matched) matched = normalized;
  }
  return matched;
}

/**
 * Fetches `token_series` for `(scope, win)` using:
 * 1. Fresh in-memory TTL cache (0ms, zero network),
 * 2. Lightweight `GET /api/runtime/token-series` (single-window or multi-window response),
 * 3. Automatic 404/405 capability cache so old servers degrade cleanly without repeat 404s.
 */
export async function fetchTokenSeriesWindow(scopeOrKey, win, {
  force = false,
  fetchJSON = serverJSON,
  nowFn = Date.now,
} = {}) {
  const scope = typeof scopeOrKey === "string"
    ? resolveTokenSeriesScope(scopeOrKey)
    : (scopeOrKey || { scopeKey: "", projectParam: "", projectIds: null });
  const cleanWin = normalizeCurveWindow(win || "1h");
  if (!scope.scopeKey) return { supported: false, fromCache: false, tokenSeries: null };

  if (!force) {
    const cached = getCachedTokenSeries(scope.scopeKey, cleanWin, { now: nowFn() });
    if (cached) return { supported: true, fromCache: true, tokenSeries: cached };
  }
  if (endpointSupported === false) {
    return { supported: false, fromCache: false, tokenSeries: null };
  }

  // If a batch prefetch for this scope is already running, wait on it instead of duplicating.
  const batchKey = `batch::${scope.scopeKey}`;
  if (!force && inFlight.has(batchKey)) {
    try { await inFlight.get(batchKey); } catch { /* fall through */ }
    const afterBatch = getCachedTokenSeries(scope.scopeKey, cleanWin, { now: nowFn() });
    if (afterBatch) return { supported: true, fromCache: true, tokenSeries: afterBatch };
    if (endpointSupported === false) return { supported: false, fromCache: false, tokenSeries: null };
  }

  const reqKey = cacheKey(scope.scopeKey, cleanWin);
  if (!force && inFlight.has(reqKey)) return inFlight.get(reqKey);

  const run = (async () => {
    try {
      if (scope.projectParam) {
        const path = `/api/runtime/token-series?project=${encodeURIComponent(scope.projectParam)}&pulse_window=${encodeURIComponent(cleanWin)}`;
        const reply = await fetchJSON(path);
        endpointSupported = true;
        const ts = ingestResponse(scope.scopeKey, cleanWin, reply, nowFn());
        return { supported: true, fromCache: false, tokenSeries: ts };
      }
      if (Array.isArray(scope.projectIds) && scope.projectIds.length > 1) {
        const replies = await Promise.all(scope.projectIds.map((pid) => (
          fetchJSON(`/api/runtime/token-series?project=${encodeURIComponent(pid)}&pulse_window=${encodeURIComponent(cleanWin)}`)
        )));
        endpointSupported = true;
        const parts = replies.map((r, i) => ingestResponse(scope.projectIds[i], cleanWin, r, nowFn())).filter(Boolean);
        const merged = mergeTokenSeriesList(parts, cleanWin);
        if (merged) seedTokenSeries(scope.scopeKey, merged, { now: nowFn() });
        return { supported: true, fromCache: false, tokenSeries: merged };
      }
      return { supported: false, fromCache: false, tokenSeries: null };
    } catch (err) {
      if (isNotFoundError(err)) {
        endpointSupported = false;
        return { supported: false, fromCache: false, tokenSeries: null };
      }
      return { supported: endpointSupported !== false, fromCache: false, tokenSeries: null, error: err };
    }
  })().finally(() => {
    if (inFlight.get(reqKey) === run) inFlight.delete(reqKey);
  });

  inFlight.set(reqKey, run);
  return run;
}

/**
 * Prefetches remaining time windows for `scope` in a single batch RTT
 * (`GET /api/runtime/token-series?project=...&windows=...`) so every window switch is 0ms.
 */
export async function prefetchTokenSeriesWindows(scopeOrKey, {
  windows = CURVE_WINDOWS,
  exclude = "",
  fetchJSON = serverJSON,
  nowFn = Date.now,
} = {}) {
  const scope = typeof scopeOrKey === "string"
    ? resolveTokenSeriesScope(scopeOrKey)
    : (scopeOrKey || { scopeKey: "", projectParam: "", projectIds: null });
  if (!scope.scopeKey || !scope.projectParam || endpointSupported === false) return false;
  const now = nowFn();
  const lastPrefetch = prefetchedScopes.get(scope.scopeKey);
  if (lastPrefetch != null && now - lastPrefetch < FRESH_TTL_MS) return false;

  const skip = exclude ? normalizeCurveWindow(exclude) : "";
  const missing = (Array.isArray(windows) ? windows : CURVE_WINDOWS)
    .map((w) => normalizeCurveWindow(w))
    .filter((w, i, arr) => w !== skip && arr.indexOf(w) === i && !getCachedTokenSeries(scope.scopeKey, w, { now }));
  if (!missing.length) return false;

  const batchKey = `batch::${scope.scopeKey}`;
  if (inFlight.has(batchKey)) return inFlight.get(batchKey);
  prefetchedScopes.set(scope.scopeKey, now);

  const run = (async () => {
    try {
      const path = `/api/runtime/token-series?project=${encodeURIComponent(scope.projectParam)}&windows=${encodeURIComponent(missing.join(","))}`;
      const reply = await fetchJSON(path);
      endpointSupported = true;
      ingestResponse(scope.scopeKey, missing[0], reply, nowFn());
      return true;
    } catch (err) {
      if (isNotFoundError(err)) endpointSupported = false;
      return false;
    }
  })().finally(() => {
    if (inFlight.get(batchKey) === run) inFlight.delete(batchKey);
  });

  inFlight.set(batchKey, run);
  return run;
}

/**
 * Schedules idle background prefetch only in real browser documents (never during headless Node tests).
 */
export function scheduleTokenSeriesPrefetch(scopeOrKey, opts = {}) {
  if (typeof window === "undefined" || typeof document === "undefined") return;
  if (typeof window.requestAnimationFrame !== "function") return;
  if (!/^https?:\/\//i.test(String(document.baseURI || ""))) return;
  if (document.hidden || endpointSupported === false) return;
  const kick = () => {
    if (!document.hidden) prefetchTokenSeriesWindows(scopeOrKey, opts).catch(() => {});
  };
  if (typeof requestIdleCallback === "function") requestIdleCallback(kick, { timeout: 1200 });
  else setTimeout(kick, 250);
}

/**
 * Applies a newly fetched `token_series` onto an existing pulse object in-place (returning a new object)
 * without disturbing `agents.items`, `gpu`, `devices`, or `needs_breakdown`.
 */
export function applyTokenSeriesToPulse(pulse, tokenSeries) {
  if (!pulse || !isUsableTokenSeries(tokenSeries)) return pulse;
  const agentItems = Array.isArray(pulse.agents?.items) ? pulse.agents.items : [];
  const metaById = new Map(agentItems.map((it) => [it.id, it]));
  const rawSessions = Array.isArray(tokenSeries.sessions) ? tokenSeries.sessions : [];
  const seen = new Set();
  const bucketLen = Math.max(
    Array.isArray(tokenSeries.buckets) ? tokenSeries.buckets.length : 0,
    ...rawSessions.map((s) => (Array.isArray(s?.buckets) ? s.buckets.length : 0)),
    12,
  );
  const enriched = rawSessions.filter((s) => s?.id).map((s) => {
    const sid = tokenSeriesSessionId(s);
    seen.add(sid);
    const m = metaById.get(sid) || metaById.get(s.id);
    const bVals = Array.isArray(s.buckets) ? s.buckets.map((v) => Math.max(0, Number(v) || 0)) : [];
    const tokensWin = s.tokens_1h != null ? Math.max(0, Number(s.tokens_1h) || 0) : bVals.reduce((a, v) => a + v, 0);
    return {
      ...s,
      session_id: sid,
      provider: s.provider || m?.provider || m?.platform || "",
      platform: s.platform || m?.platform || "",
      model: s.model || m?.model || "",
      project_id: s.project_id || m?.project_id || "",
      project_name: s.project_name || m?.project_name || "",
      state: String(m?.state || "").toLowerCase() === "running" ? "running" : (s.state || m?.state || "idle"),
      buckets: bVals,
      tokens_1h: tokensWin,
      total_tokens: Number(s.total_tokens) || tokensWin,
    };
  });
  for (const it of agentItems) {
    if (!it?.id || seen.has(it.id) || String(it.state || "").toLowerCase() !== "running") continue;
    enriched.push({
      id: it.id,
      session_id: it.id,
      title: it.title || it.id,
      provider: it.provider || it.platform || it.agent || "",
      platform: it.platform || "",
      model: it.model || "",
      state: "running",
      stalled: Boolean(it.stalled),
      child_sessions: Number(it.child_sessions) || 0,
      total_tokens: Number(it.tokens) || 0,
      tokens_1h: 0,
      project_id: it.project_id || "",
      project_name: it.project_name || "",
      buckets: Array(bucketLen).fill(0),
    });
  }
  const sorted = sortTokenSeriesSessions(enriched);
  const colorById = new Map();
  let nextColor = 0;
  for (const s of sorted) {
    const existingColor = metaById.get(s.id)?.color_index;
    const ci = s.color_index != null
      ? (((Number(s.color_index) || 0) % AGENT_SERIES_COUNT) + AGENT_SERIES_COUNT) % AGENT_SERIES_COUNT
      : (existingColor != null ? existingColor : (nextColor++ % AGENT_SERIES_COUNT));
    colorById.set(s.id, ci);
    s.color_index = ci;
  }
  const winLabel = normalizeCurveWindow(tokenSeries.window_label || pulse.token_series?.window_label || "1h");
  const winMin = Number(tokenSeries.window_min ?? tokenSeries.window_minutes ?? pulse.token_series?.window_min) || 60;
  const bucketMin = Number(tokenSeries.bucket_min ?? pulse.token_series?.bucket_min) || 1;
  return {
    ...pulse,
    agents: {
      ...(pulse.agents || {}),
      token_curve: {
        ...(pulse.agents?.token_curve || {}),
        window_label: winLabel,
        window_minutes: winMin,
        bucket_min: bucketMin,
      },
    },
    token_series: {
      ...tokenSeries,
      window_label: winLabel,
      window_min: winMin,
      window_minutes: winMin,
      bucket_min: bucketMin,
      buckets: Array.isArray(tokenSeries.buckets) ? tokenSeries.buckets : [],
      sessions: sorted,
    },
  };
}
