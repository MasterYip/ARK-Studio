// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, dependency-free models for seamless project switching (T-0237 / T-0241 / T-0242):
//   - ProjectLRUPool: bounded in-memory project snapshot cache (cap 3)
//   - createPrefetchScheduler: 150ms hover debounce, 30s cooldown, Top-3 idle prefetch
//   - mergeBootstrapWithGlobal: rehydrates slim POST /api/projects/open replies (global_unchanged: true)

export const DEFAULT_PROJECT_LRU_LIMIT = 3;
export const DEFAULT_HOVER_PREFETCH_MS = 150;
export const DEFAULT_PREFETCH_COOLDOWN_MS = 30000;
export const DEFAULT_IDLE_PREFETCH_MAX = 3;

/** Bounded LRU cache for decoded per-project snapshots (prevents unbounded RAM growth). */
export class ProjectLRUPool {
  constructor(limit = DEFAULT_PROJECT_LRU_LIMIT) {
    this.limit = Math.max(1, Number(limit) || DEFAULT_PROJECT_LRU_LIMIT);
    this._map = new Map();
  }

  get size() {
    return this._map.size;
  }

  has(id) {
    return Boolean(id) && this._map.has(String(id));
  }

  get(id) {
    const key = String(id || "");
    if (!key || !this._map.has(key)) return null;
    const val = this._map.get(key);
    this._map.delete(key);
    this._map.set(key, val);
    return val;
  }

  set(id, snapshot) {
    const key = String(id || "");
    if (!key || !snapshot) return [];
    if (this._map.has(key)) this._map.delete(key);
    this._map.set(key, snapshot);
    const evicted = [];
    while (this._map.size > this.limit) {
      const oldest = this._map.keys().next().value;
      this._map.delete(oldest);
      evicted.push(oldest);
    }
    return evicted;
  }

  delete(id) {
    return this._map.delete(String(id || ""));
  }

  keys() {
    return [...this._map.keys()];
  }

  clear() {
    this._map.clear();
  }
}

/**
 * Coordinates hover-intent and Top-N idle prefetching with debounce, cooldown,
 * AbortController cancellation, and slow-connection guardrails.
 */
export function createPrefetchScheduler({
  hoverMs = DEFAULT_HOVER_PREFETCH_MS,
  cooldownMs = DEFAULT_PREFETCH_COOLDOWN_MS,
  maxIdle = DEFAULT_IDLE_PREFETCH_MAX,
  isSlow = () => false,
  now = () => Date.now(),
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (id) => clearTimeout(id),
  fetchFn = async () => {},
} = {}) {
  const lastAt = new Map();
  const hoverTimers = new Map();
  const inflight = new Map();

  const eligible = (id) => {
    const key = String(id || "");
    if (!key || isSlow()) return false;
    if (inflight.has(key)) return false;
    const prev = lastAt.get(key);
    return prev == null || (now() - prev >= cooldownMs);
  };

  const run = (id) => {
    const key = String(id || "");
    if (!eligible(key)) return null;
    const ctrl = typeof AbortController === "function" ? new AbortController() : { signal: null, abort() {} };
    lastAt.set(key, now());
    const p = Promise.resolve()
      .then(() => fetchFn(key, ctrl.signal))
      .catch(() => {})
      .finally(() => {
        if (inflight.get(key)?.ctrl === ctrl) inflight.delete(key);
      });
    inflight.set(key, { ctrl, promise: p });
    return p;
  };

  return {
    scheduleHover(id) {
      const key = String(id || "");
      if (!eligible(key)) return false;
      this.cancelHover(key);
      const timer = setTimer(() => {
        hoverTimers.delete(key);
        run(key);
      }, hoverMs);
      hoverTimers.set(key, timer);
      return true;
    },
    cancelHover(id) {
      const key = String(id || "");
      const timer = hoverTimers.get(key);
      if (timer != null) {
        clearTimer(timer);
        hoverTimers.delete(key);
      }
    },
    abort(id) {
      const key = String(id || "");
      this.cancelHover(key);
      const entry = inflight.get(key);
      if (entry) {
        try { entry.ctrl.abort(); } catch { /* noop */ }
        inflight.delete(key);
      }
    },
    prefetchTop(ids = [], { exclude = "" } = {}) {
      if (isSlow()) return [];
      const started = [];
      for (const raw of ids) {
        if (started.length >= maxIdle) break;
        const key = String(raw || "");
        if (!key || key === String(exclude || "") || !eligible(key)) continue;
        if (run(key)) started.push(key);
      }
      return started;
    },
    markFresh(id) {
      const key = String(id || "");
      if (key) lastAt.set(key, now());
    },
    invalidate(id) {
      const key = String(id || "");
      lastAt.delete(key);
    },
    isInflight(id) {
      return inflight.has(String(id || ""));
    },
  };
}

/** Extracts cross-project global fields cached alongside global_etag. */
export function extractGlobalBootstrap(data) {
  if (!data || !data.global_etag) return null;
  const out = { global_etag: data.global_etag };
  for (const key of ["vocabulary", "palette_presets", "users", "org", "profile"]) {
    if (key in data && data[key] !== undefined) out[key] = data[key];
  }
  if (Array.isArray(data.server?.hosts)) out.hosts = data.server.hosts;
  return out;
}

/** Rehydrates a slim POST /api/projects/open response (`global_unchanged: true`) using cached globals. */
export function mergeBootstrapWithGlobal(data, cachedGlobal) {
  if (!data || !data.global_unchanged || !cachedGlobal) return data;
  const merged = { ...data };
  for (const key of ["vocabulary", "palette_presets", "users", "org", "profile"]) {
    if (!(key in merged) && key in cachedGlobal) merged[key] = cachedGlobal[key];
  }
  if (cachedGlobal.hosts && (!merged.server || !Array.isArray(merged.server.hosts))) {
    merged.server = { ...(merged.server || {}), hosts: cachedGlobal.hosts };
  }
  return merged;
}
