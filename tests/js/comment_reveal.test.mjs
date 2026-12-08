// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/comment_reveal.test.mjs
// "Open" on a reply notice and the review anchors scroll the node details to
// the target and keep it there while the layout settles (comment-reveal.js).
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  FLASH_CLASS, anchorScrollTop, commentSelector, coverAt, drifted, expandAround, findComment,
  revealComment, revealElement, scrollParent, unfoldComment,
} from "../../ark_studio/web/js/comment-reveal.js";

function classList(initial = []) {
  const set = new Set(initial);
  return { add: (c) => set.add(c), remove: (c) => set.delete(c), contains: (c) => set.has(c), toggle: (c) => (set.has(c) ? (set.delete(c), false) : (set.add(c), true)), set };
}

function row(id, { inDrawer = true, folded = false } = {}) {
  const body = { classList: classList(folded ? ["comment-body", "folded"] : ["comment-body"]) };
  const more = folded ? { clicks: 0, click() { this.clicks += 1; body.classList.toggle("folded"); } } : null;
  return {
    id, body, more,
    classList: classList(["comment"]),
    closest: (sel) => (sel === ".drawer" && inDrawer ? {} : null),
    querySelector(sel) {
      if (sel === ".comment-body.folded") return body.classList.contains("folded") ? body : null;
      if (sel === ".comment-more") return more;
      return null;
    },
  };
}

function page(rows) {
  return { querySelectorAll: (sel) => rows.filter((r) => sel === commentSelector(r.id)) };
}

// A scroll box at y=100, 500 px high, and a target `at` px into its content.
function scene({ at = 3000, height = 6000, folded = false } = {}) {
  const listeners = new Map();
  const doc = { elementsFromPoint: () => [] };
  const view = {
    document: doc, innerWidth: 1200, innerHeight: 900,
    getComputedStyle: (el) => ({ overflowY: el.scroller ? "auto" : "visible", position: "static" }),
    addEventListener: (type, fn) => listeners.set(type, fn),
    removeEventListener: (type) => listeners.delete(type),
  };
  const box = {
    scroller: true, scrollTop: 0, clientHeight: 500, ownerDocument: doc, parentElement: null,
    get scrollHeight() { return height; },
    getBoundingClientRect: () => ({ top: 100, left: 0, width: 400, height: 500, bottom: 600 }),
  };
  const make = () => {
    const el = row(1, { folded });
    Object.assign(el, {
      parentElement: box, ownerDocument: doc, isConnected: true, offsetWidth: 1,
      getClientRects: () => [1],
      getBoundingClientRect: () => ({ top: 100 + s.at - box.scrollTop }),
    });
    return el;
  };
  const s = {
    at, box, view, listeners, el: null, t: 0, frames: [], timers: [],
    grow(px) { s.at += px; height += px; },
    options(extra = {}) {
      return {
        view, now: () => s.t, frame: (fn) => s.frames.push(fn), later: (fn, ms) => s.timers.push([fn, ms]), ...extra,
      };
    },
    // Runs frames 16 ms apart until none are queued or `ms` passed; `each` runs before every frame.
    run(ms, each = () => {}) {
      const end = s.t + ms;
      while (s.frames.length && s.t < end) {
        s.t += 16;
        each(s.t);
        const fn = s.frames.shift();
        fn();
      }
    },
  };
  s.el = make();
  s.make = make;
  return s;
}

test("commentSelector targets data-comment-id inside a comments section", () => {
  assert.equal(commentSelector(42), '.comments-section [data-comment-id="42"]');
  assert.equal(commentSelector('a"b'), '.comments-section [data-comment-id="a\\"b"]');
});

test("findComment prefers the node details over other copies", () => {
  const outside = row(7, { inDrawer: false });
  const inside = row(7);
  assert.equal(findComment(page([outside, inside]), 7), inside);
  assert.equal(findComment(page([outside]), 7), outside);
  assert.equal(findComment(page([inside]), 8), null);
  assert.equal(findComment(null, 7), null);
});

test("unfoldComment opens a folded long comment with its Show more", () => {
  const long = row(3, { folded: true });
  assert.equal(unfoldComment(long), true);
  assert.equal(long.more.clicks, 1);
  assert.equal(long.body.classList.contains("folded"), false);
  assert.equal(unfoldComment(row(4)), false);
});

test("expandAround opens closed details around the target", () => {
  const outer = { tagName: "DETAILS", open: false, parentElement: null };
  const mid = { tagName: "DIV", parentElement: outer };
  const inner = { tagName: "DETAILS", open: false, parentElement: mid };
  const el = { ...row(5, { folded: true }), parentElement: inner };
  assert.equal(expandAround(el), true);
  assert.equal(outer.open, true);
  assert.equal(inner.open, true);
  assert.equal(el.body.classList.contains("folded"), false);
});

test("expandAround expands folded read-body and preempts deferred auto-fold", () => {
  let calls = 0;
  const readBody = {
    tagName: "DIV",
    classList: classList(["read-body"]),
    parentElement: null,
    expandFoldedBody() {
      calls += 1;
      this.classList.remove("is-folded");
    },
  };
  const heading = { tagName: "H2", parentElement: readBody };
  // Even before deferred measure() adds .is-folded, expandAround must lock it expanded.
  expandAround(heading);
  assert.equal(calls, 1);
  // And when already folded, it removes .is-folded via expandFoldedBody.
  readBody.classList.add("is-folded");
  expandAround(heading);
  assert.equal(calls, 2);
  assert.equal(readBody.classList.contains("is-folded"), false);
});

test("anchorScrollTop puts the target just under the box top and below sticky bars", () => {
  // Target 900 px below the box top, scrolled 200: content offset 1100.
  assert.equal(anchorScrollTop({ scrollTop: 200, targetTop: 1000, boxTop: 100, gap: 12 }), 1088);
  assert.equal(anchorScrollTop({ scrollTop: 200, targetTop: 1000, boxTop: 100, cover: 40, gap: 12 }), 1048);
  // Clamped to what the box can scroll.
  assert.equal(anchorScrollTop({ scrollTop: 200, targetTop: 1000, boxTop: 100, max: 700 }), 700);
  assert.equal(anchorScrollTop({ scrollTop: 0, targetTop: 105, boxTop: 100 }), 0);
  assert.equal(drifted(100, 102), false);
  assert.equal(drifted(100, 103), true);
});

test("scrollParent finds the scrolling box; coverAt measures a sticky bar over it", () => {
  const s = scene();
  assert.equal(scrollParent(s.el, s.view), s.box);
  const bar = { parentElement: null, contains: () => false, getBoundingClientRect: () => ({ bottom: 136 }) };
  const view = { ...s.view, getComputedStyle: (el) => ({ position: el === bar ? "sticky" : "static" }) };
  s.box.ownerDocument.elementsFromPoint = () => [bar, s.el];
  s.el.contains = () => false;
  assert.equal(coverAt(s.box, view), 36);
});

test("revealElement waits, unfolds, scrolls the target to the top and flashes it", async () => {
  const s = scene({ folded: true });
  let calls = 0;
  const done = revealElement(() => (++calls > 2 ? s.el : null), s.options());
  s.run(100);
  const el = await done;
  assert.equal(el, s.el);
  assert.equal(s.box.scrollTop, 3000 - 12);
  assert.equal(el.classList.contains(FLASH_CLASS), true);
  assert.equal(el.body.classList.contains("folded"), false);
  s.timers.at(-1)[0]();
  assert.equal(el.classList.contains(FLASH_CLASS), false);
});

test("revealElement re-anchors when images or diagrams above load late", async () => {
  const s = scene();
  let finished = false;
  const done = revealElement(() => s.el, s.options({ done: () => { finished = true; } }));
  await done;
  assert.equal(s.box.scrollTop, 2988);
  // An image above loads at 300 ms, a diagram at 900 ms.
  s.run(5000, (t) => { if (t === 304) s.grow(400); if (t === 912) s.grow(600); });
  assert.equal(s.box.scrollTop, 3000 + 400 + 600 - 12);
  assert.equal(finished, true);
});

test("revealElement leaves the scroll alone once the person scrolls", async () => {
  const s = scene();
  await revealElement(() => s.el, s.options());
  s.run(200);
  s.listeners.get("wheel")();
  s.box.scrollTop = 1234;
  s.grow(500);
  s.run(3000);
  assert.equal(s.box.scrollTop, 1234);
  assert.equal(s.listeners.size, 0);
});

test("revealElement follows a repainted copy of the target", async () => {
  const s = scene();
  let current = s.el;
  await revealElement(() => current, s.options());
  s.run(200);
  s.el.isConnected = false;
  current = s.make();
  s.grow(300);
  s.run(3000);
  assert.equal(s.box.scrollTop, 3300 - 12);
  assert.equal(current.classList.contains(FLASH_CLASS), true);
});

import { readFileSync } from "node:fs";

test("revealComment gives up when the comment never shows", async () => {
  const s = scene();
  const done = revealComment(99, { root: page([]), ...s.options({ waitMs: 200 }) });
  s.run(1000);
  assert.equal(await done, null);
});

test("inspector renderInspector destructures focusSection/focusCommentId and has no undeclared options ref", () => {
  const src = readFileSync(new URL("../../ark_studio/web/js/inspector.js", import.meta.url), "utf8");
  const start = src.indexOf("function renderInspector(");
  assert.ok(start >= 0, "renderInspector not found");
  const end = src.indexOf("\nfunction collapsibleReadBodySection(", start);
  const fnSrc = src.slice(start, end > start ? end : src.length);
  const sig = fnSrc.slice(0, fnSrc.indexOf(") {"));
  assert.match(sig, /\bfocusSection\b/);
  assert.match(sig, /\bfocusCommentId\b/);
  assert.equal(/\boptions\./.test(fnSrc), false, "renderInspector must not reference undeclared `options.*`");
});
