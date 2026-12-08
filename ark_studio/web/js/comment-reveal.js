// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Scrolls the node details to one comment (or a heading) and flashes it:
// "Open" on a reply notice in Needs you and on the message boards, and the
// "Review this" anchors.  Comments carry data-comment-id (comments.js); a
// folded long comment and closed <details> around the target are opened.
//
// The node details keep growing after they first render (images without a
// size load, Mermaid draws, a live refresh repaints), so one scroll lands
// short.  revealElement puts the target's top just under the top of its
// scroll box (below any sticky bar), then keeps it there while the layout
// settles; a wheel, touch, key or click of the person ends that at once.
// No imports: unit-tested with stand-in elements (tests/js/comment_reveal.test.mjs).

export const FLASH_CLASS = "comment-flash";
export const FLASH_MS = 1800;
/** Space left above the target, in px. */
export const TOP_GAP = 12;
/** The target is kept in place until the layout was quiet this long... */
export const SETTLE_MS = 1500;
/** ...but no longer than this after it was found. */
export const SETTLE_MAX_MS = 8000;
/** How long to wait for the target to be on the page. */
export const WAIT_MS = 6000;

/** CSS selector of one comment row. */
export function commentSelector(id) {
  return `.comments-section [data-comment-id="${String(id).replace(/["\\]/g, "\\$&")}"]`;
}

/** The comment row in the node details (the drawer), else the last one on the page. */
export function findComment(root, id) {
  if (!root?.querySelectorAll || id === null || id === undefined || id === "") return null;
  const rows = [...root.querySelectorAll(commentSelector(id))];
  return rows.find((el) => el.closest?.(".drawer")) || rows[rows.length - 1] || null;
}

/** Unfolds a folded long comment (its "Show more"); true when it was folded. */
export function unfoldComment(el) {
  const body = el?.querySelector?.(".comment-body.folded");
  if (!body) return false;
  const more = el.querySelector(".comment-more");
  if (more?.click) more.click();
  else body.classList.remove("folded");
  return true;
}

/** Opens what hides the target: closed <details>, folded Markdown body, folded comments/replies. */
export function expandAround(el) {
  for (let up = el?.parentElement; up; up = up.parentElement) {
    if (up.tagName === "DETAILS" && !up.open) up.open = true;
    if (up.classList?.contains("read-body")) {
      if (typeof up.expandFoldedBody === "function") up.expandFoldedBody();
      else up.classList.remove("is-folded");
    }
    if (up.classList?.contains("comments-section") && up.classList.contains("is-collapsed")) {
      up.expandSection?.();
    }
    if (up.hidden && up.dataset?.foldedGroup) {
      const btn = up.previousElementSibling;
      if (btn?.dataset?.foldToggle && btn.click) btn.click();
      else up.hidden = false;
    }
  }
  return unfoldComment(el);
}

/**
 * The scrollTop that puts a target `gap` px under the visible top of its
 * scroll box (`boxTop`, plus `cover` px of sticky bars), clamped to
 * 0..max.  `targetTop` and `boxTop` are viewport coordinates.
 */
export function anchorScrollTop({ scrollTop = 0, targetTop = 0, boxTop = 0, cover = 0, gap = TOP_GAP, max = Infinity }) {
  const want = Math.round(scrollTop + targetTop - boxTop - cover - gap);
  return Math.max(0, Math.min(Number.isFinite(max) ? Math.max(0, Math.round(max)) : want, want));
}

/** True when a re-anchor is due: the target drifted more than `slack` px. */
export function drifted(current, wanted, slack = 2) {
  return Math.abs(Math.round(current) - Math.round(wanted)) > slack;
}

function pageScroller(doc) {
  return doc?.scrollingElement || doc?.documentElement || null;
}

/** The nearest ancestor that scrolls vertically, else the page. */
export function scrollParent(el, view = globalThis) {
  const doc = el?.ownerDocument || view.document;
  for (let up = el?.parentElement; up && up !== doc?.body && up !== doc?.documentElement; up = up.parentElement) {
    const style = view.getComputedStyle?.(up);
    if (style && /(auto|scroll|overlay)/.test(style.overflowY) && up.scrollHeight > up.clientHeight + 1) return up;
  }
  return pageScroller(doc);
}

function boxOf(box, view) {
  const doc = box?.ownerDocument || view.document;
  if (!box || box === pageScroller(doc) || box === doc?.body) return { top: 0, left: 0, width: view.innerWidth || 0, height: view.innerHeight || 0 };
  const r = box.getBoundingClientRect();
  return { top: r.top, left: r.left, width: r.width, height: r.height };
}

/** Px of sticky or fixed bars over the top of the scroll box (not the box's own frame). */
export function coverAt(box, view = globalThis) {
  const doc = box?.ownerDocument || view.document;
  if (!doc?.elementsFromPoint) return 0;
  const b = boxOf(box, view);
  const top = Math.max(b.top, 0);
  let cover = 0;
  for (const el of doc.elementsFromPoint(b.left + b.width / 2, top + 1)) {
    for (let up = el; up && up !== box; up = up.parentElement) {
      if (up.contains?.(box)) break;
      const pos = view.getComputedStyle?.(up)?.position;
      if (pos === "sticky" || pos === "fixed") {
        cover = Math.max(cover, up.getBoundingClientRect().bottom - top);
        break;
      }
    }
  }
  return Math.max(0, Math.round(cover));
}

const restartFlash = (el, cls) => {
  el.classList.remove(cls);
  void el.offsetWidth;
  el.classList.add(cls);
};

/**
 * Waits for `find()` to return the target on the page, opens what hides
 * it, scrolls its scroll box so its top sits just under the box's top,
 * flashes it, and keeps it there while the layout settles (re-finding it
 * when a repaint replaced it).  Resolves to the target, or null when it
 * never showed.  `done` (test hook) is called when the settling ends.
 */
export function revealElement(find, {
  flashClass = FLASH_CLASS, flashMs = FLASH_MS, gap = TOP_GAP,
  waitMs = WAIT_MS, settleMs = SETTLE_MS, settleMaxMs = SETTLE_MAX_MS,
  view = globalThis, now = () => Date.now(),
  frame = (fn) => (view.requestAnimationFrame ? view.requestAnimationFrame(fn) : setTimeout(fn, 16)),
  later = (fn, ms) => setTimeout(fn, ms),
  done = () => {},
} = {}) {
  const shown = (el) => el && el.isConnected !== false && (!el.getClientRects || el.getClientRects().length > 0);
  return new Promise((resolve) => {
    const started = now();
    const wait = () => {
      const el = find();
      if (el && el.isConnected !== false) {
        if (!shown(el)) expandAround(el);
        if (shown(el)) { settle(el); resolve(el); return; }
      }
      if (now() - started > waitMs) { resolve(null); done(null); return; }
      frame(wait);
    };
    const settle = (first) => {
      let el = first;
      let stopped = false;
      const found = now();
      let quietSince = found;
      let flashTimer = null;
      let lastFlash = 0;
      const flash = () => {
        lastFlash = now();
        restartFlash(el, flashClass);
        clearTimeout(flashTimer);
        const mine = el;
        flashTimer = later(() => mine.classList.remove(flashClass), flashMs);
      };
      const wanted = () => {
        const box = scrollParent(el, view);
        const b = boxOf(box, view);
        const max = box ? box.scrollHeight - box.clientHeight : 0;
        return { box, top: anchorScrollTop({
          scrollTop: box?.scrollTop || 0, targetTop: el.getBoundingClientRect().top,
          boxTop: Math.max(b.top, 0), cover: coverAt(box, view), gap, max,
        }) };
      };
      const place = () => {
        const { box, top } = wanted();
        if (box && drifted(box.scrollTop, top)) box.scrollTop = top;
      };
      const events = ["wheel", "touchstart", "pointerdown", "keydown"];
      const stop = () => {
        if (stopped) return;
        stopped = true;
        for (const type of events) view.removeEventListener?.(type, stop, true);
        done(el);
      };
      for (const type of events) view.addEventListener?.(type, stop, { capture: true, passive: true });
      expandAround(el);
      place();
      flash();
      const tick = () => {
        if (stopped) return;
        const t = now();
        if (t - quietSince > settleMs || t - found > settleMaxMs) { stop(); return; }
        if (!shown(el)) {
          // Repainted (a live refresh): follow the new copy.
          const again = find();
          if (again && again.isConnected !== false) expandAround(again);
          if (!shown(again)) { frame(tick); return; }
          el = again;
          quietSince = t;
          place();
          flash();
        } else {
          const { box, top } = wanted();
          if (box && drifted(box.scrollTop, top)) {
            box.scrollTop = top;
            quietSince = t;
            // Flash again when the first one is mostly over: it lands now.
            if (t - lastFlash > flashMs / 2) flash();
          }
        }
        frame(tick);
      };
      frame(tick);
    };
    wait();
  });
}

/** Reveals one comment of the node details (see revealElement). */
export function revealComment(id, { root = globalThis.document, ...options } = {}) {
  return revealElement(() => findComment(root, id), options);
}
