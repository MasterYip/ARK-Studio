// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Single source of truth for session composer settings shared between the
// Sessions sidebar (`session-sidebar.js`) and the Runs view (`session-workspace.js`).
// Both surfaces bind to the exact same per-session choices object and notify
// each other immediately on every change or reset.

const bySession = new Map();
const listeners = new Set();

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
  return sessionId ? (bySession.get(sessionId) || null) : null;
}

/** Broadcasts that a session's shared choices were mutated in place. */
export function notifySessionChoicesChanged(sessionId) {
  notify(sessionId || "");
}

/** Resets pending overrides for a session and notifies all surfaces. */
export function resetSessionChoices(sessionId) {
  if (!sessionId) return;
  if (bySession.delete(sessionId)) {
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
}
