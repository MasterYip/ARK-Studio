// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

import {
  ASSISTANT_INITIAL_VISIBLE,
  ASSISTANT_LOAD_STEP,
  sliceVisibleHistory,
  expandVisibleHistory,
  compensateScrollTop,
} from "../../ark_studio/web/js/assistant-history-model.js";

const ROOT = path.resolve(import.meta.dirname, "../..");
const WEB = path.join(ROOT, "ark_studio/web");

test("T-0377: sliceVisibleHistory windows trailing messages and clamps edge cases safely", () => {
  assert.equal(ASSISTANT_INITIAL_VISIBLE, 12);
  assert.equal(ASSISTANT_LOAD_STEP, 16);

  // Empty / non-array inputs
  assert.deepEqual(sliceVisibleHistory([], 12), { visible: [], hiddenCount: 0, startIndex: 0, total: 0 });
  assert.deepEqual(sliceVisibleHistory(null, 12), { visible: [], hiddenCount: 0, startIndex: 0, total: 0 });

  // Fewer messages than initial window
  const small = Array.from({ length: 5 }, (_, i) => ({ id: i }));
  const resSmall = sliceVisibleHistory(small, ASSISTANT_INITIAL_VISIBLE);
  assert.equal(resSmall.visible.length, 5);
  assert.equal(resSmall.hiddenCount, 0);
  assert.equal(resSmall.startIndex, 0);
  assert.equal(resSmall.total, 5);
  assert.notEqual(resSmall.visible, small, "must not return original array reference");

  // Large history defaults to trailing 12
  const many = Array.from({ length: 50 }, (_, i) => ({ id: i }));
  const resMany = sliceVisibleHistory(many, ASSISTANT_INITIAL_VISIBLE);
  assert.equal(resMany.visible.length, 12);
  assert.equal(resMany.hiddenCount, 38);
  assert.equal(resMany.startIndex, 38);
  assert.equal(resMany.total, 50);
  assert.equal(resMany.visible[0].id, 38);
  assert.equal(resMany.visible[11].id, 49);

  // Clamping edge cases
  assert.equal(sliceVisibleHistory(many, 0).visible.length, 0);
  assert.equal(sliceVisibleHistory(many, 0).hiddenCount, 50);
  assert.equal(sliceVisibleHistory(many, -10).visible.length, 0);
  assert.equal(sliceVisibleHistory(many, 999).visible.length, 50);
  assert.equal(sliceVisibleHistory(many, 999).hiddenCount, 0);
  assert.equal(sliceVisibleHistory(many, undefined).visible.length, ASSISTANT_INITIAL_VISIBLE);
  assert.equal(sliceVisibleHistory(many, Number.NaN).visible.length, ASSISTANT_INITIAL_VISIBLE);
  assert.equal(sliceVisibleHistory(many, 6.8).visible.length, 6);
});

test("T-0377: expandVisibleHistory grows window by step and clamps cleanly at total", () => {
  assert.deepEqual(expandVisibleHistory(50, 12), { nextVisible: 28, added: 16 });
  assert.deepEqual(expandVisibleHistory(50, 28), { nextVisible: 44, added: 16 });
  assert.deepEqual(expandVisibleHistory(50, 44), { nextVisible: 50, added: 6 });
  assert.deepEqual(expandVisibleHistory(50, 50), { nextVisible: 50, added: 0 });
  assert.deepEqual(expandVisibleHistory(50, 12, 8), { nextVisible: 20, added: 8 });

  // Edge cases
  assert.deepEqual(expandVisibleHistory(0, 0), { nextVisible: 0, added: 0 });
  assert.deepEqual(expandVisibleHistory(20, 30), { nextVisible: 20, added: 0 });
  assert.deepEqual(expandVisibleHistory(20, -5), { nextVisible: 16, added: 16 });
  assert.deepEqual(expandVisibleHistory(20, 4, 0), { nextVisible: 20, added: 16 });
});

test("T-0377: compensateScrollTop anchors viewport on prepended history without scroll jump", () => {
  assert.equal(compensateScrollTop({ prevScrollTop: 24, prevScrollHeight: 1000, nextScrollHeight: 2450 }), 1474);
  assert.equal(compensateScrollTop({ prevScrollTop: 0, prevScrollHeight: 800, nextScrollHeight: 1400 }), 600);
  // Zero growth or shrink must not pull scrollTop backward
  assert.equal(compensateScrollTop({ prevScrollTop: 40, prevScrollHeight: 1000, nextScrollHeight: 1000 }), 40);
  assert.equal(compensateScrollTop({ prevScrollTop: 40, prevScrollHeight: 1000, nextScrollHeight: 920 }), 40);
  // Missing / invalid values clamp safely
  assert.equal(compensateScrollTop({ prevScrollTop: -10, prevScrollHeight: 100, nextScrollHeight: 300 }), 200);
  assert.equal(compensateScrollTop({}), 0);
});

test("T-0377: followAssistantThread snaps to bottom across rAF and distinguishes programmatic vs user scroll", async () => {
  // Minimal browser stubs for importing assistant-response.js in Node
  const prevDoc = globalThis.document;
  const prevLoc = globalThis.location;
  const prevLS = globalThis.localStorage;
  const prevNode = globalThis.Node;
  const prevRAF = globalThis.requestAnimationFrame;
  const rafQueue = [];

  const prevWin = globalThis.window;
  const prevGCS = globalThis.getComputedStyle;
  globalThis.Node = class {};
  globalThis.getComputedStyle = () => ({ getPropertyValue: () => "" });
  globalThis.location = { href: "http://127.0.0.1/", search: "", pathname: "/", origin: "http://127.0.0.1" };
  globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} };
  globalThis.window = {
    matchMedia: () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }),
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => {},
  };
  globalThis.document = {
    baseURI: "http://127.0.0.1/",
    documentElement: {
      lang: "en",
      dataset: {},
      style: { setProperty() {}, removeProperty() {} },
      classList: { toggle() {}, add() {}, remove() {} },
    },
    body: { classList: { toggle() {}, add() {}, remove() {} } },
    querySelector: () => null,
    querySelectorAll: () => [],
  };
  globalThis.requestAnimationFrame = (cb) => { rafQueue.push(cb); return rafQueue.length; };

  function flushRafOnce() {
    const batch = rafQueue.splice(0, rafQueue.length);
    for (const cb of batch) cb();
  }

  function createMockThread({ clientHeight = 0, scrollHeight = 0 } = {}) {
    const listeners = new Map();
    let _scrollTop = 0;
    const thread = {
      isConnected: true,
      clientHeight,
      scrollHeight,
      style: { scrollBehavior: "smooth" },
      get scrollTop() { return _scrollTop; },
      set scrollTop(v) {
        const max = Math.max(0, this.scrollHeight - this.clientHeight);
        _scrollTop = Math.max(0, Math.min(max, Number(v) || 0));
      },
      addEventListener(type, fn) {
        if (!listeners.has(type)) listeners.set(type, []);
        listeners.get(type).push(fn);
      },
      dispatch(type) {
        for (const fn of listeners.get(type) || []) fn();
      },
    };
    return thread;
  }

  try {
    const { followAssistantThread, scrollAssistantToBottom, setScrollTopInstant } = await import(
      path.join(WEB, "js/assistant-response.js")
    );

    // 1. setScrollTopInstant restores scrollBehavior after instant jump
    const t0 = createMockThread({ clientHeight: 400, scrollHeight: 1600 });
    setScrollTopInstant(t0, 900);
    assert.equal(t0.scrollTop, 900);
    assert.equal(t0.style.scrollBehavior, "smooth");

    // 2. Hidden container transitions to visible on next frame -> toBottom lands at bottom
    const thread = createMockThread({ clientHeight: 0, scrollHeight: 0 });
    const follow = followAssistantThread(thread);
    follow.toBottom();
    assert.equal(thread.scrollTop, 0);

    // Container becomes visible before rAF fires
    thread.clientHeight = 500;
    thread.scrollHeight = 1500;
    flushRafOnce();
    assert.equal(thread.scrollTop, 1000, "first rAF snaps visible thread to bottom");

    // Layout settles slightly taller on second rAF
    thread.scrollHeight = 1620;
    flushRafOnce();
    assert.equal(thread.scrollTop, 1120, "second rAF snaps settled thread to bottom");

    // Browser async scroll echo of programmatic toBottom is recognized as programmatic
    thread.dispatch("scroll");
    assert.equal(follow.isProgrammaticScroll(), true);
    assert.equal(follow.isPinned(), true);

    // 3. User scrolls up near top -> recognized as non-programmatic & unpins follow
    thread.scrollTop = 24;
    thread.dispatch("scroll");
    assert.equal(follow.isProgrammaticScroll(), false);
    assert.equal(follow.isPinned(), false);

    // 4. Compensated scrollTop after prepending older messages is recognized as programmatic
    thread.scrollHeight = 3000;
    const compensated = compensateScrollTop({ prevScrollTop: 24, prevScrollHeight: 1620, nextScrollHeight: 3000 });
    follow.setScrollTop(compensated);
    assert.equal(thread.scrollTop, 1404);
    thread.dispatch("scroll");
    assert.equal(follow.isProgrammaticScroll(), true);
    assert.equal(follow.isPinned(), false);

    // 5. scrollAssistantToBottom helper snaps across double rAF
    const t2 = createMockThread({ clientHeight: 300, scrollHeight: 900 });
    scrollAssistantToBottom(t2);
    assert.equal(t2.scrollTop, 600);
    t2.scrollHeight = 1100;
    flushRafOnce();
    assert.equal(t2.scrollTop, 800);
  } finally {
    globalThis.window = prevWin;
    globalThis.getComputedStyle = prevGCS;
    globalThis.document = prevDoc;
    globalThis.location = prevLoc;
    globalThis.localStorage = prevLS;
    globalThis.Node = prevNode;
    globalThis.requestAnimationFrame = prevRAF;
  }
});

test("T-0377: session-dock.js and views/chat.js wire windowed history, upward scroll load, and open-to-bottom", async () => {
  const dockSrc = fs.readFileSync(path.join(WEB, "js/session-dock.js"), "utf8");
  const chatSrc = fs.readFileSync(path.join(WEB, "js/views/chat.js"), "utf8");
  const cssSrc = fs.readFileSync(path.join(WEB, "css/app.css"), "utf8");
  const { ZH: zh } = await import(path.join(WEB, "js/i18n-zh.js"));
  const { EN: en } = await import(path.join(WEB, "js/i18n-en.js"));

  // i18n EN/ZH parity for history banner
  assert.equal(typeof zh["chat.history_more"], "string");
  assert.equal(typeof en["chat.history_more"], "string");
  assert.ok(zh["chat.history_more"].includes("{n}"), "zh chat.history_more must interpolate {n}");
  assert.ok(en["chat.history_more"].includes("{n}"), "en chat.history_more must interpolate {n}");

  // session-dock.js checks
  assert.match(dockSrc, /export function scrollSessionDockToBottom\(/);
  assert.match(dockSrc, /showView\("assistant",\s*want\);\s*if\s*\(want\)\s*scrollSessionDockToBottom\(\);/);
  assert.match(dockSrc, /export function focusSessionDock\(\)\s*\{\s*scrollSessionDockToBottom\(\);/);
  assert.match(dockSrc, /new ResizeObserver\(/);
  assert.match(dockSrc, /lastClientHeight === 0 && nextHeight > 0/);
  assert.match(dockSrc, /sliceVisibleHistory\(messages,\s*visibleCount\)/);
  assert.match(dockSrc, /expandVisibleHistory\(messages\.length,\s*visibleCount\)/);
  assert.match(dockSrc, /compensateScrollTop\(/);
  assert.match(dockSrc, /assistant-history-more/);
  assert.match(dockSrc, /thread\.scrollTop > 48/);
  assert.match(dockSrc, /follow\.toBottom\(\)/);
  assert.match(dockSrc, /visibleCount = ASSISTANT_INITIAL_VISIBLE/);

  // views/chat.js checks
  assert.match(chatSrc, /sliceVisibleHistory\(messages,\s*visibleCount\)/);
  assert.match(chatSrc, /expandVisibleHistory\(messages\.length,\s*visibleCount\)/);
  assert.match(chatSrc, /compensateScrollTop\(/);
  assert.match(chatSrc, /assistant-history-more/);
  assert.match(chatSrc, /thread\.scrollTop > 48/);
  assert.match(chatSrc, /renderThread\(\{\s*toBottom:\s*true\s*\}\)/);
  assert.match(chatSrc, /follow\.toBottom\(\)/);
  assert.match(chatSrc, /visibleCount \+= [12]/);

  // CSS checks: no bare hex, no backdrop-filter blur, overflow-anchor: none on threads
  assert.match(cssSrc, /\.chat-thread\{[^}]*overflow-anchor:none/);
  assert.match(cssSrc, /\.assistant-thread\{[^}]*overflow-anchor:none/);
  const moreMatch = cssSrc.match(/\.assistant-history-more[^\n]*\n(?:\.assistant-history-more[^\n]*\n)*/);
  assert.ok(moreMatch, ".assistant-history-more styles exist in app.css");
  assert.doesNotMatch(moreMatch[0], /#[0-9a-fA-F]{3,8}\b/, ".assistant-history-more must not use bare hex colors");
  assert.doesNotMatch(moreMatch[0], /backdrop-filter\s*:\s*blur/i, ".assistant-history-more must not use backdrop-filter: blur");
});
