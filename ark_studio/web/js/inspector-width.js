// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Docked inspector width: one model shared by the selected-unit pane and the
// "No node selected" placeholder so both resize the same --inspector-w.
export const INSPECTOR_MIN_W = 320;
export const INSPECTOR_MAX_W = 1100;
export const INSPECTOR_DEFAULT_W = 430;
export const INSPECTOR_WIDTH_KEY = "ark.inspectorWidth";

// Native Body | Comments side-by-side independent-scroll split mode (T-0287).
export const INSPECTOR_SPLIT_COMMENTS_KEY = "ark.inspector.splitComments.v1";
export const INSPECTOR_SPLIT_MIN_W = 580;
export const INSPECTOR_SPLIT_RECOMMENDED_W = 760;

const limit = (n) => Math.round(Math.max(INSPECTOR_MIN_W, Math.min(INSPECTOR_MAX_W, n)));

/** Stored/state width -> usable width; missing or bogus values use the default. */
export function clampInspectorWidth(value) {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? limit(n) : INSPECTOR_DEFAULT_W;
}

/** The pane is anchored to the right edge: dragging left widens it. */
export function dragInspectorWidth(startWidth, startX, clientX) {
  return limit(clampInspectorWidth(startWidth) + startX - clientX);
}

/** Read persisted Body | Comments split preference (defaults to false). */
export function loadSplitComments(storage = globalThis.localStorage) {
  try {
    return storage?.getItem?.(INSPECTOR_SPLIT_COMMENTS_KEY) === "1";
  } catch {
    return false;
  }
}

/** Persist Body | Comments split preference; returns normalized boolean. */
export function saveSplitComments(enabled, storage = globalThis.localStorage) {
  const on = Boolean(enabled);
  try {
    if (on) storage?.setItem?.(INSPECTOR_SPLIT_COMMENTS_KEY, "1");
    else storage?.removeItem?.(INSPECTOR_SPLIT_COMMENTS_KEY);
  } catch { /* storage may be disabled */ }
  return on;
}

/** Whether split mode should mount side-by-side columns in the inspector. */
export function isSplitCommentsActive({ enabled = false, mobileSheet = false, preview = false, commentsHidden = false } = {}) {
  return Boolean(enabled && !mobileSheet && !preview && !commentsHidden);
}
