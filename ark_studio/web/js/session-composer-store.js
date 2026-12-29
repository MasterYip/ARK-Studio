// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Single source of truth for session composer settings shared between the
// Sessions sidebar (`session-sidebar.js`) and the Runs view (`session-workspace.js`).
// Both surfaces bind to the exact same per-session choices object and notify
// each other immediately on every change or reset.

const bySession = new Map();
const listeners = new Set();
const STORAGE_KEY = "ark_session_composer_choices_v1";
const MAX_PERSISTED = 64;
let hydrated = false;

function getStorage() {
  try { return typeof sessionStorage === "undefined" ? null : sessionStorage; } catch { return null; }
}

function hydrate() {
  if (hydrated) return;
  hydrated = true;
  const store = getStorage();
  if (!store) return;
  try {
    const raw = JSON.parse(store.getItem(STORAGE_KEY) || "null");
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return;
    let count = 0;
    for (const [sid, val] of Object.entries(raw)) {
      if (count >= MAX_PERSISTED) break;
      if (!sid || !val || typeof val !== "object" || Array.isArray(val) || !val.dirty) continue;
      if (!bySession.has(sid)) {
        bySession.set(sid, {
          source: typeof val.source === "string" ? val.source : "",
          platform: typeof val.platform === "string" ? val.platform : "",
          model_account: typeof val.model_account === "string" ? val.model_account : "",
          account_explicit: Boolean(val.account_explicit),
          model: typeof val.model === "string" ? val.model : "",
          effort: typeof val.effort === "string" ? val.effort : "",
          access_mode: typeof val.access_mode === "string" ? val.access_mode : "read_only",
          project_manage: val.access_mode === "full_access" && Boolean(val.project_manage),
          worker_id: typeof val.worker_id === "string" ? val.worker_id : "",
          worker_explicit: Boolean(val.worker_explicit),
          dirty: true,
        });
      }
      count += 1;
    }
  } catch { /* ignore invalid JSON or storage errors */ }
}

function persist(touchId = "") {
  hydrate();
  const store = getStorage();
  if (!store) return;
  if (touchId && bySession.has(touchId)) {
    const cur = bySession.get(touchId);
    bySession.delete(touchId);
    bySession.set(touchId, cur);
  }
  const dirtyEntries = [...bySession.entries()].filter(([, val]) => val?.dirty === true);
  if (!dirtyEntries.length) {
    try { store.removeItem(STORAGE_KEY); } catch { /* ignore quota/storage errors */ }
    return;
  }
  const out = {};
  for (const [sid, val] of dirtyEntries.slice(-MAX_PERSISTED)) {
    out[sid] = {
      source: val.source || "",
      platform: val.platform || "",
      model_account: val.model_account || "",
      account_explicit: Boolean(val.account_explicit),
      model: val.model || "",
      effort: val.effort || "",
      access_mode: val.access_mode || "read_only",
      project_manage: val.access_mode === "full_access" && Boolean(val.project_manage),
      worker_id: val.worker_id || "",
      worker_explicit: Boolean(val.worker_explicit),
      dirty: true,
    };
  }
  try { store.setItem(STORAGE_KEY, JSON.stringify(out)); } catch { /* ignore quota/storage errors */ }
}

function notify(sessionId = "") {
  for (const fn of [...listeners]) {
    try { fn(sessionId); } catch { /* isolate listener errors */ }
  }
}

export function sessionChoicesSource(session) {
  const curWorker = session?.remote_worker?.id || "";
  return JSON.stringify([
    session?.platform || "",
    session?.model || "",
    session?.effort || "",
    session?.access_mode || "",
    Boolean(session?.project_manage),
    session?.model_account || "",
    curWorker,
  ]);
}

/**
 * Returns the shared mutable choices object for `session.id`.
 * Re-initializes from the server's session fields only when not yet dirty.
 */
export function getSessionChoices(session) {
  if (!session?.id) return null;
  hydrate();
  let cur = bySession.get(session.id);
  const curWorker = session.remote_worker?.id || "";
  const source = sessionChoicesSource(session);
  if (!cur || (!cur.dirty && cur.source !== source)) {
    cur = {
      source,
      platform: session.platform || "",
      model_account: session.model_account || "",
      account_explicit: false,
      model: session.model || "",
      effort: session.effort || "",
      access_mode: session.access_mode || "read_only",
      project_manage: session.access_mode === "full_access" && Boolean(session.project_manage),
      worker_id: curWorker,
      worker_explicit: false,
      dirty: false,
    };
    bySession.set(session.id, cur);
  }
  return cur;
}

/** Peek without creating/mutating (for render signatures). */
export function peekSessionChoices(sessionId) {
  if (!sessionId) return null;
  hydrate();
  return bySession.get(sessionId) || null;
}

/** Broadcasts that a session's shared choices were mutated in place. */
export function notifySessionChoicesChanged(sessionId) {
  persist(sessionId || "");
  notify(sessionId || "");
}

/**
 * Guarded clamp of shared composer choices against the active provider preset.
 * Never mutates `effort` or `access_mode` while the exact preset is not ready.
 */
export function reconcileSessionChoices({
  choices,
  session,
  allowedAccess = [],
  efforts = [],
  presetReady = false,
  hasPermissionModes = false,
  fallbackAccess = "",
} = {}) {
  if (!choices || !presetReady) return { allowedAccess, efforts };
  if (hasPermissionModes && allowedAccess.length && !allowedAccess.includes(choices.access_mode)) {
    const next = fallbackAccess && allowedAccess.includes(fallbackAccess)
      ? fallbackAccess
      : (allowedAccess.includes(session?.access_mode) ? session.access_mode : allowedAccess[0]);
    choices.access_mode = next;
    if (next !== "full_access" && choices.project_manage) choices.project_manage = false;
  }
  if (choices.effort && !efforts.includes(choices.effort)) choices.effort = "";
  return { allowedAccess, efforts };
}

export const FULL_ACCESS_MANAGE_VALUE = "full_access_manage";

/**
 * Shared option list and value resolver for the session access selector
 * (T-1107 / D-0949), avoiding duplication between sidebar and workspace.
 */
export function accessSelectState(allowedAccess, choices, canManage) {
  const curVal = (choices.access_mode === "full_access" && choices.project_manage)
    ? FULL_ACCESS_MANAGE_VALUE
    : choices.access_mode;
  const showFullManage = allowedAccess.includes("full_access")
    && (canManage || curVal === FULL_ACCESS_MANAGE_VALUE);
  const items = [];
  for (const modeValue of allowedAccess) {
    items.push({ value: modeValue, selected: modeValue === curVal, disabled: false, isManage: false });
    if (modeValue === "full_access" && showFullManage) {
      items.push({
        value: FULL_ACCESS_MANAGE_VALUE,
        selected: curVal === FULL_ACCESS_MANAGE_VALUE,
        disabled: !canManage,
        isManage: true,
      });
    }
  }
  return { curVal, items };
}

export function applyAccessSelectValue(choices, value) {
  if (value === FULL_ACCESS_MANAGE_VALUE) {
    choices.access_mode = "full_access";
    choices.project_manage = true;
  } else {
    choices.access_mode = value;
    choices.project_manage = false;
  }
}

/** Resets pending overrides for a session and notifies all surfaces. */
export function resetSessionChoices(sessionId) {
  if (!sessionId) return;
  hydrate();
  if (bySession.delete(sessionId)) {
    persist();
    notify(sessionId);
  }
}

/** Subscribe to any composer setting change across Sidebar / Runs view. */
export function subscribeSessionChoices(fn) {
  if (typeof fn !== "function") return () => {};
  listeners.add(fn);
  return () => listeners.delete(fn);
}

/** Test helper to clear all in-memory overrides between tests. */
export function _clearSessionChoicesForTest() {
  bySession.clear();
  hydrated = false;
  try { getStorage()?.removeItem(STORAGE_KEY); } catch { /* ignore */ }
}
