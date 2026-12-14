// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";
import {
  computeAnchoredScrollTop,
  findScrollContainer,
  preserveLineFoldScroll,
} from "../../ark_studio/web/js/line-fold-scroll.js";

test("computeAnchoredScrollTop pins toggled header across expand, collapse, clamps, and bulk folds", () => {
  // Expand: header doc offset shifted down by +120px -> scrollTop increases by +120px
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 400, beforeTop: 180, afterTop: 300, maxScroll: 2000 }), 520);
  // Expand with no shift above header -> scrollTop unchanged
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 400, beforeTop: 180, afterTop: 180, maxScroll: 2000 }), 400);
  // Collapse: header shifted up by -150px -> scrollTop decreases by -150px
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 400, beforeTop: 180, afterTop: 30, maxScroll: 2000 }), 250);
  // Bottom clamp when collapsing shortens scroll container
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 500, beforeTop: 180, afterTop: 180, maxScroll: 320 }), 320);
  // Negative clamp when header moves above top of scroll range
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 50, beforeTop: 300, afterTop: 100, maxScroll: 1000 }), 0);
  // foldAll / unfoldAll / showLevel (no anchor header) preserves savedScrollTop clamped to [0, maxScroll]
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 540, beforeTop: null, afterTop: null, maxScroll: 1200 }), 540);
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 540, beforeTop: null, afterTop: null, maxScroll: 260 }), 260);
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: -20, beforeTop: null, afterTop: null, maxScroll: 260 }), 0);
  assert.equal(computeAnchoredScrollTop({ savedScrollTop: 540, beforeTop: null, afterTop: null, maxScroll: -10 }), 0);
  // Temporary clamp to scrollTop = 0 during teardown uses currentScrollTop for delta calculation
  assert.equal(
    computeAnchoredScrollTop({ savedScrollTop: 600, currentScrollTop: 0, beforeTop: 120, afterTop: 720, maxScroll: 1000 }),
    600,
  );
});

test("findScrollContainer resolves nearest scrollable ancestor or falls back to document scroller", () => {
  const scrollingElement = { scrollTop: 300, scrollHeight: 2400, clientHeight: 800, style: {} };
  const doc = { body: { style: {} }, documentElement: scrollingElement, scrollingElement };
  const scroller = {
    nodeType: 1,
    ownerDocument: doc,
    parentElement: doc.body,
    style: { overflowY: "auto" },
    scrollTop: 120,
    scrollHeight: 900,
    clientHeight: 300,
  };
  const mid = { nodeType: 1, ownerDocument: doc, parentElement: scroller, style: { overflowY: "visible" } };
  const head = { nodeType: 1, ownerDocument: doc, parentElement: mid, style: {} };

  assert.equal(findScrollContainer(head), scroller);

  const nonScrolling = {
    nodeType: 1,
    ownerDocument: doc,
    parentElement: doc.body,
    style: { overflowY: "visible" },
    scrollTop: 0,
    scrollHeight: 300,
    clientHeight: 300,
  };
  const leaf = { nodeType: 1, ownerDocument: doc, parentElement: nonScrolling, style: {} };
  assert.equal(findScrollContainer(leaf), scrollingElement);
});

test("preserveLineFoldScroll keeps header viewport top delta === 0 across height-0 teardown clamp", () => {
  // Simulates a scrollable .needs-branches container where rerender empties the DOM
  // (temporarily dropping scrollHeight to 0 and clamping scrollTop to 0), then rebuilds.
  let scrollHeight = 2000;
  const clientHeight = 400;
  let scrollTop = 640;
  const doc = { body: { style: {} }, documentElement: { scrollTop: 0, scrollHeight: 400, clientHeight: 400 } };
  doc.scrollingElement = doc.documentElement;

  const scroller = {
    nodeType: 1,
    ownerDocument: doc,
    parentElement: doc.body,
    isConnected: true,
    style: { overflowY: "auto" },
    clientHeight,
    get scrollHeight() { return scrollHeight; },
    get scrollTop() { return scrollTop; },
    set scrollTop(v) { scrollTop = Math.max(0, Math.min(Math.max(0, scrollHeight - clientHeight), v)); },
  };

  let headerDocY = 820; // Viewport top before fold = 820 - 640 = 180
  const makeHeader = (connected = true) => ({
    nodeType: 1,
    ownerDocument: doc,
    parentElement: scroller,
    isConnected: connected,
    style: {},
    closest: () => scroller,
    getBoundingClientRect: () => ({ top: headerDocY - scrollTop, height: 32 }),
  });

  const beforeHeader = makeHeader(true);
  const beforeTop = beforeHeader.getBoundingClientRect().top;
  assert.equal(beforeTop, 180);

  let afterHeader = null;
  const res = preserveLineFoldScroll({
    anchorEl: beforeHeader,
    containerEl: scroller,
    rerender: () => {
      // Teardown collapses height to 0 -> browser clamps scrollTop to 0!
      beforeHeader.isConnected = false;
      scrollHeight = 0;
      scrollTop = 0;
      // Rebuild with a shorter collapsed branch (still scrollable) and slight upstream shift
      scrollHeight = 1400;
      headerDocY = 820;
      afterHeader = makeHeader(true);
    },
    findAnchorAfter: () => afterHeader,
  });

  assert.equal(res.scrollEl, scroller);
  assert.equal(scrollTop, 640);
  assert.equal(afterHeader.getBoundingClientRect().top - beforeTop, 0);
});

test("preserveLineFoldScroll holds and restores parent minHeight around rerender and handles bulk foldAll", () => {
  const scrollingElement = { scrollTop: 500, scrollHeight: 2200, clientHeight: 700, style: {}, isConnected: true };
  const doc = { body: { style: {} }, documentElement: scrollingElement, scrollingElement };
  const wrapper = {
    nodeType: 1,
    ownerDocument: doc,
    parentElement: doc.body,
    isConnected: true,
    style: { minHeight: "12px" },
    getBoundingClientRect: () => ({ top: 100, height: 1800 }),
  };
  const panel = {
    nodeType: 1,
    ownerDocument: doc,
    parentElement: wrapper,
    isConnected: true,
    style: {},
    closest: () => panel,
  };

  let observedMinHeightDuringRerender = "";
  preserveLineFoldScroll({
    anchorEl: null,
    containerEl: panel,
    rerender: () => {
      observedMinHeightDuringRerender = wrapper.style.minHeight;
      // Simulate bulk foldAll shortening the page and browser resetting scrollTop to 0
      scrollingElement.scrollHeight = 1020; // maxScroll = 320
      scrollingElement.scrollTop = 0;
    },
  });

  assert.equal(observedMinHeightDuringRerender, "1800px");
  assert.equal(wrapper.style.minHeight, "12px", "original minHeight must be restored immediately after rerender");
  assert.equal(scrollingElement.scrollTop, 320, "bulk foldAll clamps savedScrollTop (500) to new maxScroll (320)");

  // Ensure minHeight is also restored if rerender throws
  assert.throws(() => {
    preserveLineFoldScroll({
      anchorEl: null,
      containerEl: panel,
      rerender: () => { throw new Error("boom"); },
    });
  }, /boom/);
  assert.equal(wrapper.style.minHeight, "12px");
});

test("preserveLineFoldScroll rAF double-check corrects late layout shift unless user scrolled", () => {
  const prevRaf = globalThis.requestAnimationFrame;
  const rafQueue = [];
  globalThis.requestAnimationFrame = (cb) => { rafQueue.push(cb); return rafQueue.length; };

  try {
    const listeners = new Map();
    const win = {
      addEventListener: (ev, fn) => listeners.set(ev, fn),
      removeEventListener: (ev) => listeners.delete(ev),
    };
    let scrollHeight = 2000;
    const clientHeight = 500;
    let scrollTop = 400;
    const doc = { defaultView: win, body: { style: {} }, documentElement: { scrollTop: 0, scrollHeight: 500, clientHeight: 500 } };
    doc.scrollingElement = doc.documentElement;
    const scroller = {
      nodeType: 1,
      ownerDocument: doc,
      parentElement: doc.body,
      isConnected: true,
      style: { overflowY: "auto" },
      clientHeight,
      get scrollHeight() { return scrollHeight; },
      get scrollTop() { return scrollTop; },
      set scrollTop(v) { scrollTop = Math.max(0, Math.min(Math.max(0, scrollHeight - clientHeight), v)); },
    };

    let headerDocY = 600;
    const makeHead = () => ({
      nodeType: 1,
      ownerDocument: doc,
      parentElement: scroller,
      isConnected: true,
      style: {},
      closest: () => scroller,
      getBoundingClientRect: () => ({ top: headerDocY - scrollTop, height: 30 }),
    });

    // Case 1: Late image/layout shifts header down by +40px before rAF -> rAF corrects scrollTop by +40px
    const h1 = makeHead();
    let h1After = null;
    preserveLineFoldScroll({
      anchorEl: h1,
      containerEl: scroller,
      rerender: () => { h1After = makeHead(); },
      findAnchorAfter: () => h1After,
    });
    assert.equal(scrollTop, 400);
    headerDocY = 640; // late layout shift
    rafQueue.shift()();
    assert.equal(scrollTop, 440);
    assert.equal(h1After.getBoundingClientRect().top, 200);
    assert.equal(listeners.size, 0, "passive user-input listeners must be cleaned up");

    // Case 2: User scrolls with wheel before rAF -> rAF must NOT fight user scroll
    const h2 = makeHead();
    let h2After = null;
    preserveLineFoldScroll({
      anchorEl: h2,
      containerEl: scroller,
      rerender: () => { h2After = makeHead(); },
      findAnchorAfter: () => h2After,
    });
    listeners.get("wheel")?.();
    scrollTop = 900; // user scrolled down
    rafQueue.shift()();
    assert.equal(scrollTop, 900, "rAF must not override user scroll");
  } finally {
    globalThis.requestAnimationFrame = prevRaf;
  }
});
