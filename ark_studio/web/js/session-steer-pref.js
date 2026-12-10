// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Personal preference for sending messages while a live-steer agent turn runs:
//   - "immediate" (default): Enter sends directly into the running turn.
//   - "queue": Enter queues until turn end; Ctrl+Enter / Cmd+Enter sends immediately.
// Cached in localStorage for synchronous composer reads and synced with
// prefs.session_steer_mode on signed-in accounts (profile.js).

export const SESSION_STEER_MODE_KEY = "ark.sessionSteerMode";
export const DEFAULT_SESSION_STEER_MODE = "immediate";
export const SESSION_STEER_MODES = Object.freeze(["immediate", "queue"]);

const local = () => (typeof localStorage === "undefined" ? null : localStorage);
let listener = null;

/** Normalize a raw steer-mode value to "immediate" | "queue" | "". */
export function normalizeSessionSteerMode(value) {
  return value === "immediate" || value === "queue" ? value : "";
}

/** Current steer send mode in `storage` (defaults to "immediate"). */
export function sessionSteerMode(storage = local()) {
  try {
    return normalizeSessionSteerMode(storage?.getItem(SESSION_STEER_MODE_KEY)) || DEFAULT_SESSION_STEER_MODE;
  } catch {
    return DEFAULT_SESSION_STEER_MODE;
  }
}

/** Save the steer send mode to `storage` and notify any account sync listener. */
export function writeSessionSteerMode(mode, storage = local()) {
  const value = normalizeSessionSteerMode(mode) || DEFAULT_SESSION_STEER_MODE;
  try { storage?.setItem(SESSION_STEER_MODE_KEY, value); } catch { /* storage unavailable */ }
  listener?.(value);
  return value;
}

/**
 * Adopt the account's `prefs.session_steer_mode` into this browser without
 * echoing back; when the account has none yet, return this browser's stored
 * value so profile.js can upload it once.
 */
export function adoptSessionSteerMode(prefs, storage = local()) {
  if (prefs && Object.hasOwn(prefs, "session_steer_mode")) {
    const remote = normalizeSessionSteerMode(prefs.session_steer_mode);
    try {
      if (remote) storage?.setItem(SESSION_STEER_MODE_KEY, remote);
      else storage?.removeItem(SESSION_STEER_MODE_KEY);
    } catch { /* storage unavailable */ }
    return null;
  }
  try {
    const stored = normalizeSessionSteerMode(storage?.getItem(SESSION_STEER_MODE_KEY));
    if (stored) return { session_steer_mode: stored };
  } catch { /* storage unavailable */ }
  return null;
}

/** Register `fn(mode)` called after local changes (profile.js). */
export function onSessionSteerModeChange(fn) {
  listener = typeof fn === "function" ? fn : null;
}
