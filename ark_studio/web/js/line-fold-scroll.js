// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Scroll-position anchoring for Research-Line tree fold/expand redraws.
// Pure, dependency-free helpers shared by needs-ui.js, overview.js, board-ui.js,
// and tag-tree.js so collapsing or expanding a research line never jumps the scrollbar.

const SCROLL_OVERFLOW_RE = /^(auto|scroll|overlay)$/;

function cssEscape(value) {
  const str = String(value ?? "");
  if (typeof CSS !== "undefined" && typeof CSS.escape === "function") return CSS.escape(str);
  return str.replace(/["\\]/g, "\\$&");
}

function overflowYOf(node) {
  if (!node) return "";
  if (typeof getComputedStyle === "function" && node.nodeType === 1) {
    try {
      const style = getComputedStyle(node);
      if (style?.overflowY) return String(style.overflowY).toLowerCase();
    } catch { /* fallback to inline style in non-DOM test mocks */ }
  }
  const inline = node.style?.overflowY || node.style?.overflow || "";
  return String(inline).toLowerCase().split(/\s+/)[0] || "";
}

/**
 * Walks `el` and its ancestors to find the nearest vertically scrollable container
 * (`overflow-y: auto|scroll|overlay` with `scrollHeight > clientHeight` or active
 * `scrollTop`, or an explicit scroll container), falling back to the document scroller.
 */
export function findScrollContainer(el) {
  const doc = el?.ownerDocument || (typeof document !== "undefined" ? document : null);
  const body = doc?.body || null;
  const docEl = doc?.documentElement || null;
  let explicit = null;
  let node = el || null;
  while (node && node !== body && node !== docEl) {
    const ov = overflowYOf(node);
    if (SCROLL_OVERFLOW_RE.test(ov)) {
      const sh = Number(node.scrollHeight) || 0;
      const ch = Number(node.clientHeight) || 0;
      const st = Number(node.scrollTop) || 0;
      if (sh > ch || st > 0) return node;
      if (!explicit) explicit = node;
    }
    node = node.parentElement || null;
  }
  return doc?.scrollingElement || docEl || explicit || null;
}

/**
 * Computes the post-rerender `scrollTop` clamped to `[0, Math.max(0, maxScroll)]`.
 * When both `beforeTop` and `afterTop` are finite numbers, shifts scroll by
 * `afterTop - beforeTop` (relative to `currentScrollTop` if provided, else
 * `savedScrollTop`) so the toggled header stays pinned at the same screen Y.
 * Otherwise preserves `savedScrollTop` clamped to the new scroll bounds.
 */
export function computeAnchoredScrollTop({
  savedScrollTop = 0,
  currentScrollTop = null,
  beforeTop = null,
  afterTop = null,
  maxScroll = 0,
} = {}) {
  const limit = Number.isFinite(maxScroll) ? Math.max(0, maxScroll) : 0;
  const clamp = (value) => Math.max(0, Math.min(limit, Math.round(value)));
  const saved = Number.isFinite(savedScrollTop) ? savedScrollTop : 0;
  if (beforeTop != null && afterTop != null && Number.isFinite(beforeTop) && Number.isFinite(afterTop)) {
    const base = (currentScrollTop != null && Number.isFinite(currentScrollTop)) ? currentScrollTop : saved;
    return clamp(base + (afterTop - beforeTop));
  }
  return clamp(saved);
}

function pickHoldElement(hintEl, scrollEl, doc) {
  const panel = hintEl?.closest?.(".hc-panel, .needs-panel, .mb-unified-panel, .needs-branches") || hintEl || null;
  const parent = panel?.parentElement || null;
  if (parent && parent !== scrollEl && parent !== doc?.documentElement && parent.style && typeof parent.getBoundingClientRect === "function") {
    const height = Math.ceil(parent.getBoundingClientRect().height || 0);
    if (height > 0) return { el: parent, height };
  }
  const isDocScroller = scrollEl && (scrollEl === doc?.scrollingElement || scrollEl === doc?.documentElement);
  if (isDocScroller && doc?.body?.style) {
    const height = Math.ceil(Number(scrollEl.scrollHeight) || 0);
    if (height > 0) return { el: doc.body, height };
  }
  return null;
}

/**
 * Wraps a synchronous `rerender()` triggered by a research-line fold/expand toggle:
 * 1. Captures the scroll container, its `scrollTop`, and the toggled header's viewport `top`.
 * 2. Temporarily holds `minHeight` on the enclosing container during DOM teardown/rebuild
 *    to prevent browser scroll-clamp collapse, restoring it immediately after `rerender()`.
 * 3. Synchronously locates the rebuilt anchor and applies `computeAnchoredScrollTop(...)`.
 * 4. Runs a single passive-guarded `requestAnimationFrame` check to correct any late
 *    layout shift without ever fighting user scroll/wheel input.
 */
export function preserveLineFoldScroll({
  anchorEl = null,
  anchorSelector = "",
  containerEl = null,
  containerSelector = "",
  focusBranchKey = null,
  focusSelector = "",
  rerender,
  findAnchorAfter = null,
} = {}) {
  const doc = anchorEl?.ownerDocument || containerEl?.ownerDocument || (typeof document !== "undefined" ? document : null);
  const resolveScope = () => (containerSelector && doc ? doc.querySelector(containerSelector) : null)
    || (containerEl && containerEl.isConnected !== false ? containerEl : null)
    || doc;

  const branchSelector = focusBranchKey != null
    ? `.needs-branch-head[data-branch="${cssEscape(focusBranchKey)}"]`
    : "";
  const effectiveAnchorSel = anchorSelector || branchSelector;

  const beforeAnchor = anchorEl
    || (effectiveAnchorSel ? resolveScope()?.querySelector?.(effectiveAnchorSel) || null : null);
  const hintEl = beforeAnchor
    || containerEl
    || (containerSelector && doc ? doc.querySelector(containerSelector) : null);
  const scrollEl = findScrollContainer(hintEl);

  if (!scrollEl) {
    rerender?.();
    return { scrollEl: null, scrollTop: 0, afterAnchor: null };
  }

  const savedScrollTop = Number(scrollEl.scrollTop) || 0;
  const beforeTop = (beforeAnchor && typeof beforeAnchor.getBoundingClientRect === "function")
    ? beforeAnchor.getBoundingClientRect().top
    : null;

  const hold = pickHoldElement(hintEl, scrollEl, doc);
  const prevMinHeight = hold ? hold.el.style.minHeight : "";
  if (hold) hold.el.style.minHeight = `${hold.height}px`;

  try {
    rerender?.();
  } finally {
    if (hold) hold.el.style.minHeight = prevMinHeight;
  }

  const locateAfter = () => {
    if (typeof findAnchorAfter === "function") return findAnchorAfter();
    if (effectiveAnchorSel) return resolveScope()?.querySelector?.(effectiveAnchorSel) || null;
    if (beforeAnchor && beforeAnchor.isConnected !== false) return beforeAnchor;
    return null;
  };

  const applyAnchor = (anchor) => {
    const afterTop = (anchor && typeof anchor.getBoundingClientRect === "function")
      ? anchor.getBoundingClientRect().top
      : null;
    const currentScrollTop = Number(scrollEl.scrollTop) || 0;
    const maxScroll = Math.max(0, (Number(scrollEl.scrollHeight) || 0) - (Number(scrollEl.clientHeight) || 0));
    const target = computeAnchoredScrollTop({ savedScrollTop, currentScrollTop, beforeTop, afterTop, maxScroll });
    scrollEl.scrollTop = target;
    return target;
  };

  const afterAnchor = locateAfter();
  const target = applyAnchor(afterAnchor);

  if (typeof requestAnimationFrame === "function") {
    const win = doc?.defaultView || (typeof window !== "undefined" ? window : null);
    let userMoved = false;
    const onUserInput = () => { userMoved = true; };
    const events = ["wheel", "touchstart", "pointerdown", "keydown"];
    if (win?.addEventListener) {
      for (const ev of events) win.addEventListener(ev, onUserInput, { passive: true, capture: true });
    }
    requestAnimationFrame(() => {
      if (win?.removeEventListener) {
        for (const ev of events) win.removeEventListener(ev, onUserInput, { capture: true });
      }
      if (userMoved || scrollEl.isConnected === false) return;
      if (focusSelector) {
        resolveScope()?.querySelector?.(focusSelector)?.focus?.({ preventScroll: true });
      }
      if (beforeTop != null) {
        const nextAnchor = (afterAnchor && afterAnchor.isConnected !== false) ? afterAnchor : locateAfter();
        if (nextAnchor && typeof nextAnchor.getBoundingClientRect === "function") {
          const curTop = nextAnchor.getBoundingClientRect().top;
          if (Math.abs(curTop - beforeTop) > 1) applyAnchor(nextAnchor);
        }
      } else if (Math.abs((Number(scrollEl.scrollTop) || 0) - target) > 1) {
        applyAnchor(null);
      }
    });
  }

  return { scrollEl, scrollTop: target, afterAnchor };
}
