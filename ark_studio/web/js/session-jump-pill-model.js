// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, DOM-free state model for the session "jump to latest" pill button.

export const JUMP_NEAR_BOTTOM_PX = 60;
export const JUMP_LABEL_LATEST = "tasks.thread.jump_latest";
export const JUMP_LABEL_NEW = "tasks.thread.new_messages";

/**
 * Return true when a scrollable thread is within `threshold` px of the bottom.
 * Empty or non-overflowing threads (scrollHeight <= clientHeight) count as near bottom.
 */
export function isNearBottom(metrics = {}, threshold = JUMP_NEAR_BOTTOM_PX) {
  const scrollHeight = Math.max(0, Number(metrics?.scrollHeight) || 0);
  const scrollTop = Math.max(0, Number(metrics?.scrollTop) || 0);
  const clientHeight = Math.max(0, Number(metrics?.clientHeight) || 0);
  const limit = Math.max(0, Number.isFinite(Number(threshold)) ? Number(threshold) : JUMP_NEAR_BOTTOM_PX);
  return scrollHeight - scrollTop - clientHeight <= limit;
}

/**
 * Pure derivation of the jump pill's rendered state:
 * `{ hidden, unseen, labelKey }`.
 */
export function computeJumpPillState({
  disabled = false,
  stickToBottom = true,
  nearBottom = true,
  unseen = false,
} = {}) {
  const hidden = Boolean(disabled) || Boolean(stickToBottom) || Boolean(nearBottom);
  const hasUnseen = !hidden && Boolean(unseen);
  return {
    hidden,
    unseen: hasUnseen,
    labelKey: hasUnseen ? JUMP_LABEL_NEW : JUMP_LABEL_LATEST,
  };
}

/**
 * Stateful, DOM-free controller for a session thread's jump-to-bottom pill.
 */
export function createJumpPillModel({ threshold = JUMP_NEAR_BOTTOM_PX, disabled = false } = {}) {
  let stickToBottom = true;
  let nearBottom = true;
  let unseen = false;
  let isDisabled = Boolean(disabled);

  function view() {
    return {
      ...computeJumpPillState({ disabled: isDisabled, stickToBottom, nearBottom, unseen }),
      stickToBottom,
      nearBottom,
      disabled: isDisabled,
    };
  }

  return {
    get stickToBottom() { return stickToBottom; },
    get unseen() { return unseen; },
    get disabled() { return isDisabled; },
    get nearBottom() { return nearBottom; },
    view,

    /** Update state from a scroll event on the thread container. */
    onScroll(metrics) {
      nearBottom = isNearBottom(metrics, threshold);
      stickToBottom = nearBottom;
      if (stickToBottom) unseen = false;
      return view();
    },

    /** Refresh nearBottom from layout metrics without forcing stickToBottom back on. */
    syncMetrics(metrics) {
      nearBottom = isNearBottom(metrics, threshold);
      if (nearBottom) unseen = false;
      return view();
    },

    /** Explicitly detach or re-attach auto-follow (e.g. Show earlier, revealItem, send). */
    setStickToBottom(next, metrics = null) {
      stickToBottom = Boolean(next);
      if (metrics) nearBottom = isNearBottom(metrics, threshold);
      else if (stickToBottom) nearBottom = true;
      if (stickToBottom) unseen = false;
      return view();
    },

    /** Enable or disable the pill (e.g. raw log mode, empty thread, loading/error). */
    setDisabled(next, metrics = null) {
      isDisabled = Boolean(next);
      if (isDisabled) unseen = false;
      if (metrics) nearBottom = isNearBottom(metrics, threshold);
      return view();
    },

    /**
     * Record that new messages or streaming updates arrived.
     * When scrolled away from the bottom, marks `unseen = true` so the pill highlights.
     */
    onNewContent({ metrics = null, grew = true } = {}) {
      if (metrics) nearBottom = isNearBottom(metrics, threshold);
      if (!isDisabled && !stickToBottom && !nearBottom && grew) {
        unseen = true;
      }
      return view();
    },

    /** User clicked the pill: re-enable auto-follow, clear unseen, hide pill. */
    onJump() {
      stickToBottom = true;
      nearBottom = true;
      unseen = false;
      return view();
    },

    /** Reset state on session/tab switch or cleared thread. */
    reset({ disabled: nextDisabled = false } = {}) {
      stickToBottom = true;
      nearBottom = true;
      unseen = false;
      isDisabled = Boolean(nextDisabled);
      return view();
    },
  };
}
