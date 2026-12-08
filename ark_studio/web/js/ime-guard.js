// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared IME composition guard for Enter-to-send composers across Assistant,
// Sessions, Agent Conversations, and Simple Home (T-0474).
//
// macOS Safari / Tauri WKWebView fires `compositionend` immediately before the
// `keydown` (Enter) that confirmed an IME candidate, so `event.isComposing` is
// already false while `event.keyCode === 229` (or within a short grace window
// right after `compositionend`).

const COMPOSITION_END_GRACE_MS = 60;

function nowMs(clock) {
  if (typeof clock === "function") return clock();
  if (typeof performance !== "undefined" && typeof performance.now === "function") return performance.now();
  return Date.now();
}

/**
 * Returns true when `event` belongs to an active or just-committed IME
 * composition and must NOT submit a composer message.
 */
export function isImeComposing(event, imeState = null, { now = null } = {}) {
  if (!event) return false;
  if (event.isComposing || event.keyCode === 229 || event.which === 229) return true;
  if (!imeState) return false;
  if (imeState.composing) return true;
  if (imeState.endedAt > 0 && nowMs(now) - imeState.endedAt < COMPOSITION_END_GRACE_MS) return true;
  return false;
}

/**
 * Attaches compositionstart / compositionend listeners to an input or textarea
 * and returns a mutable state object passed to `isImeComposing`.
 */
export function trackImeComposition(el, { now = null } = {}) {
  const state = { composing: false, endedAt: 0 };
  if (el && typeof el.addEventListener === "function") {
    el.addEventListener("compositionstart", () => {
      state.composing = true;
    });
    el.addEventListener("compositionend", () => {
      state.composing = false;
      state.endedAt = nowMs(now);
    });
  }
  return state;
}
