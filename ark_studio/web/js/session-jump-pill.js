// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Floating "Jump to latest" / "New messages" pill anchored at top-right above a session composer.

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { JUMP_NEAR_BOTTOM_PX, createJumpPillModel, isNearBottom } from "./session-jump-pill-model.js";

const SMOOTH_GUARD_MS = 650;

function readMetrics(thread) {
  return {
    scrollHeight: thread?.scrollHeight || 0,
    scrollTop: thread?.scrollTop || 0,
    clientHeight: thread?.clientHeight || 0,
  };
}

/**
 * Create a self-contained jump-to-bottom pill button wired to a scrollable thread.
 */
export function createSessionJumpPill({
  thread,
  className = "ssb-jump",
  threshold = JUMP_NEAR_BOTTOM_PX,
  onJump = null,
} = {}) {
  const model = createJumpPillModel({ threshold });
  const label = h("span", { class: "sjp-label" }, "");
  const el = h("button", {
    class: className,
    type: "button",
    hidden: true,
    dataset: { jumpPill: "" },
    onclick: () => jumpToBottom(true),
  }, icon("arrowDown", "sm"), label);
  el.classList.add("hidden");

  let tailSig = "";
  let smoothGuard = null;

  function clearSmoothGuard() {
    if (!smoothGuard) return;
    clearTimeout(smoothGuard.timer);
    smoothGuard = null;
  }

  function apply(view = model.view()) {
    el.hidden = view.hidden;
    el.classList.toggle("hidden", view.hidden);
    el.classList.toggle("unseen", view.unseen);
    el.classList.toggle("is-unseen", view.unseen);
    const text = t(view.labelKey);
    label.textContent = text;
    el.setAttribute("aria-label", text);
    el.title = text;
    return view;
  }

  function scrollToEnd(smooth) {
    if (!thread) return;
    if (smooth && typeof thread.scrollTo === "function") {
      clearSmoothGuard();
      const timer = setTimeout(() => {
        smoothGuard = null;
        if (thread) apply(model.onScroll(readMetrics(thread)));
      }, SMOOTH_GUARD_MS);
      smoothGuard = { lastTop: thread.scrollTop || 0, timer };
      thread.scrollTo({ top: thread.scrollHeight, behavior: "smooth" });
    } else {
      clearSmoothGuard();
      thread.scrollTop = thread.scrollHeight;
    }
  }

  function jumpToBottom(smooth = true) {
    const view = apply(model.onJump());
    scrollToEnd(smooth);
    onJump?.(view);
    return view;
  }

  function handleScroll() {
    const metrics = readMetrics(thread);
    if (smoothGuard) {
      if (isNearBottom(metrics, threshold)) {
        clearSmoothGuard();
        return apply(model.onScroll(metrics));
      }
      if (metrics.scrollTop < smoothGuard.lastTop - 4) {
        clearSmoothGuard();
        return apply(model.onScroll(metrics));
      }
      smoothGuard.lastTop = metrics.scrollTop;
      return model.view();
    }
    return apply(model.onScroll(metrics));
  }

  if (thread && typeof thread.addEventListener === "function") {
    thread.addEventListener("scroll", handleScroll, { passive: true });
  }

  apply();

  return {
    el,
    get stickToBottom() { return model.stickToBottom; },
    get unseen() { return model.unseen; },
    isNearBottom: () => isNearBottom(readMetrics(thread), threshold),
    sync() {
      return apply(model.syncMetrics(readMetrics(thread)));
    },
    setStickToBottom(next) {
      clearSmoothGuard();
      return apply(model.setStickToBottom(next, thread ? readMetrics(thread) : null));
    },
    setDisabled(next) {
      if (next) clearSmoothGuard();
      return apply(model.setDisabled(next, thread ? readMetrics(thread) : null));
    },
    markUnseen(grew = true) {
      return apply(model.onNewContent({ metrics: thread ? readMetrics(thread) : null, grew }));
    },
    /**
     * Track the tail signature of a rendered thread: when the newest message/block
     * changes while scrolled up, flags unseen without false positives on prepended history.
     */
    observeTail(sig, { follow = model.stickToBottom, disabled = false, grew = false } = {}) {
      const next = String(sig || "");
      const changed = Boolean(tailSig && next && next !== tailSig);
      tailSig = next;
      model.setDisabled(disabled, thread ? readMetrics(thread) : null);
      if (disabled) return apply();
      if (follow) {
        if (thread) scrollToEnd(false);
        return apply(model.onJump());
      }
      if (changed || grew) {
        return apply(model.onNewContent({ metrics: thread ? readMetrics(thread) : null, grew: true }));
      }
      return apply(model.syncMetrics(readMetrics(thread)));
    },
    jumpToBottom,
    reset({ disabled = false } = {}) {
      clearSmoothGuard();
      tailSig = "";
      return apply(model.reset({ disabled }));
    },
    destroy() {
      clearSmoothGuard();
      if (thread && typeof thread.removeEventListener === "function") {
        thread.removeEventListener("scroll", handleScroll);
      }
    },
  };
}
