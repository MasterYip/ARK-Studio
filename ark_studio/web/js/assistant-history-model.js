// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure windowed-history model shared by the Assistant sidebar dock and full Assistant page.
// Keeps initial rendering fast and focused on recent turns, expanding older messages on
// upward scroll without scroll jumping.

export const ASSISTANT_INITIAL_VISIBLE = 12;
export const ASSISTANT_LOAD_STEP = 16;

/**
 * Return the trailing visible window of assistant chat messages.
 * Always clamps safely and never mutates the input array.
 */
export function sliceVisibleHistory(messages, visibleCount = ASSISTANT_INITIAL_VISIBLE) {
  const list = Array.isArray(messages) ? messages : [];
  const total = list.length;
  if (total === 0) {
    return { visible: [], hiddenCount: 0, startIndex: 0, total: 0 };
  }
  const raw = visibleCount === undefined || visibleCount === null
    ? ASSISTANT_INITIAL_VISIBLE
    : Number(visibleCount);
  const safeCount = Number.isFinite(raw) ? Math.floor(raw) : ASSISTANT_INITIAL_VISIBLE;
  const clamped = Math.max(0, Math.min(total, safeCount));
  const startIndex = total - clamped;
  return {
    visible: list.slice(startIndex),
    hiddenCount: startIndex,
    startIndex,
    total,
  };
}

/**
 * Compute the next visible window size when the user scrolls up to load older messages.
 */
export function expandVisibleHistory(total, currentVisible, step = ASSISTANT_LOAD_STEP) {
  const safeTotal = Math.max(0, Math.floor(Number(total) || 0));
  const rawCurrent = Number(currentVisible);
  const safeCurrent = Number.isFinite(rawCurrent)
    ? Math.max(0, Math.min(safeTotal, Math.floor(rawCurrent)))
    : 0;
  const rawStep = Number(step);
  const safeStep = Number.isFinite(rawStep) && rawStep > 0
    ? Math.floor(rawStep)
    : ASSISTANT_LOAD_STEP;
  const nextVisible = Math.min(safeTotal, safeCurrent + safeStep);
  return {
    nextVisible,
    added: Math.max(0, nextVisible - safeCurrent),
  };
}

/**
 * Preserve the exact message under the user's viewport after prepending older messages.
 */
export function compensateScrollTop({ prevScrollTop = 0, prevScrollHeight = 0, nextScrollHeight = 0 } = {}) {
  const top = Number.isFinite(Number(prevScrollTop)) ? Math.max(0, Number(prevScrollTop)) : 0;
  const prevH = Number.isFinite(Number(prevScrollHeight)) ? Number(prevScrollHeight) : 0;
  const nextH = Number.isFinite(Number(nextScrollHeight)) ? Number(nextScrollHeight) : 0;
  return top + Math.max(0, nextH - prevH);
}
