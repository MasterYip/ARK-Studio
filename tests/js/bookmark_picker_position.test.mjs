// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0578: bookmark & marker picker popover must keep its
// initial position when markers/folders are toggled inside the inspector even
// if the parent re-renders and detaches or shifts the original anchor button.

import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const WEB_JS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../ark_studio/web/js");

class FakeNode {}

function makeFakeElement(tag = "div") {
  const listeners = new Map();
  const children = [];
  const style = {
    setProperty(k, v) { this[k] = String(v); },
    removeProperty(k) { delete this[k]; },
  };
  const el = Object.assign(new FakeNode(), {
    tagName: String(tag).toUpperCase(),
    nodeType: 1,
    style,
    dataset: {},
    attrs: {},
    children,
    parentNode: null,
    className: "",
    textContent: "",
    value: "",
    offsetHeight: 380,
    isConnected: false,
    classList: {
      add() {},
      remove() {},
      toggle() {},
      contains() { return false; },
    },
    setAttribute(k, v) { this.attrs[k] = String(v); },
    getAttribute(k) { return this.attrs[k] ?? null; },
    appendChild(child) {
      if (!child) return child;
      child.parentNode = this;
      setConnected(child, this.isConnected);
      children.push(child);
      return child;
    },
    append(...nodes) {
      for (const n of nodes) if (n && typeof n === "object") this.appendChild(n);
    },
    remove() {
      if (this.parentNode) {
        const idx = this.parentNode.children.indexOf(this);
        if (idx >= 0) this.parentNode.children.splice(idx, 1);
        this.parentNode = null;
      }
      setConnected(this, false);
    },
    replaceChildren() {
      for (const c of children) { c.parentNode = null; setConnected(c, false); }
      children.length = 0;
    },
    contains(target) {
      if (target === this) return true;
      return children.some((c) => typeof c.contains === "function" && c.contains(target));
    },
    querySelector(sel) {
      if (sel.startsWith("[data-bm-marker=")) {
        const id = sel.slice('[data-bm-marker="'.length, -2);
        return findFirst(this, (n) => n.attrs?.["data-bm-marker"] === id);
      }
      if (sel.startsWith(".")) {
        const cls = sel.slice(1);
        return findFirst(this, (n) => String(n.className || "").split(/\s+/).includes(cls));
      }
      return null;
    },
    addEventListener(type, fn) {
      const list = listeners.get(type) || [];
      list.push(fn);
      listeners.set(type, list);
    },
    removeEventListener(type, fn) {
      const list = listeners.get(type) || [];
      listeners.set(type, list.filter((f) => f !== fn));
    },
    async dispatch(type, event = {}) {
      for (const fn of [...(listeners.get(type) || [])]) await fn(event);
    },
    focus() { this.focused = true; },
  });
  return el;
}

function setConnected(node, val) {
  if (!node || typeof node !== "object") return;
  node.isConnected = Boolean(val);
  for (const c of node.children || []) setConnected(c, val);
}

function findFirst(root, pred) {
  for (const c of root.children || []) {
    if (pred(c)) return c;
    const nested = findFirst(c, pred);
    if (nested) return nested;
  }
  return null;
}

function findAll(root, pred, out = []) {
  for (const c of root.children || []) {
    if (pred(c)) out.push(c);
    findAll(c, pred, out);
  }
  return out;
}

function installFakeDom({ width = 1440, height = 900 } = {}) {
  const body = makeFakeElement("body");
  body.isConnected = true;
  const docListeners = new Map();
  const winListeners = new Map();
  const storage = new Map();

  globalThis.Node = FakeNode;
  globalThis.location = { href: "http://127.0.0.1:8443/", origin: "http://127.0.0.1:8443", search: "", pathname: "/", hash: "" };
  globalThis.localStorage = {
    getItem: (k) => (storage.has(k) ? storage.get(k) : null),
    setItem: (k, v) => storage.set(k, String(v)),
    removeItem: (k) => storage.delete(k),
  };
  globalThis.CustomEvent = class CustomEvent {
    constructor(type, init = {}) { this.type = type; this.detail = init.detail; }
  };
  globalThis.document = {
    body,
    baseURI: "http://127.0.0.1:8443/",
    documentElement: { lang: "zh-CN", dataset: {} },
    createElement: (tag) => makeFakeElement(tag),
    createElementNS: (_ns, tag) => makeFakeElement(tag),
    createTextNode: (text) => Object.assign(new FakeNode(), { nodeType: 3, textContent: String(text) }),
    querySelectorAll: (sel) => {
      if (sel === "[data-marker-add]") return findAll(body, (n) => n.attrs && "data-marker-add" in n.attrs);
      if (sel === '[data-sf-action="toggle-marker"]') {
        return findAll(body, (n) => n.attrs?.["data-sf-action"] === "toggle-marker" || n.dataset?.sfAction === "toggle-marker");
      }
      return [];
    },
    addEventListener: (type, fn) => {
      const list = docListeners.get(type) || [];
      list.push(fn);
      docListeners.set(type, list);
    },
    removeEventListener: (type, fn) => {
      const list = docListeners.get(type) || [];
      docListeners.set(type, list.filter((f) => f !== fn));
    },
    _dispatch: (type, event = {}) => {
      for (const fn of [...(docListeners.get(type) || [])]) fn(event);
    },
  };
  globalThis.window = {
    location: globalThis.location,
    innerWidth: width,
    innerHeight: height,
    addEventListener: (type, fn) => {
      const list = winListeners.get(type) || [];
      list.push(fn);
      winListeners.set(type, list);
    },
    removeEventListener: (type, fn) => {
      const list = winListeners.get(type) || [];
      winListeners.set(type, list.filter((f) => f !== fn));
    },
    dispatchEvent: () => true,
    _triggerResize: (w, h) => {
      globalThis.window.innerWidth = w;
      globalThis.window.innerHeight = h;
      for (const fn of [...(winListeners.get("resize") || [])]) fn();
    },
  };
  globalThis.fetch = async () => ({
    ok: true,
    status: 200,
    headers: { get: () => "application/json" },
    json: async () => ({ items: [] }),
    text: async () => '{"items":[]}',
  });
  return { body };
}

test("pure placement helpers lock position on re-render and clamp only on overflow", async () => {
  installFakeDom({ width: 1440, height: 900 });
  const {
    snapshotAnchorRect,
    computePopoverPlacement,
    keepPopoverPlacement,
  } = await import("../../ark_studio/web/js/bookmark-picker.js");

  // Right-side Inspector button near (1260, 620)
  const anchorRect = snapshotAnchorRect({
    isConnected: true,
    getBoundingClientRect: () => ({ left: 1260, top: 620, bottom: 648, right: 1360, width: 100, height: 28 }),
  }, null);
  const initial = computePopoverPlacement(anchorRect, { width: 1440, height: 900 }, 380);
  assert.equal(initial.width, 340);
  assert.equal(initial.left, 1440 - 340 - 8); // 1092 (right edge aligned, NOT 8!)
  assert.equal(initial.top, 620 - 380 - 6);   // 234 (above anchor)

  // Detached anchor snapshot falls back safely instead of returning 0,0
  const detached = snapshotAnchorRect({
    isConnected: false,
    getBoundingClientRect: () => ({ left: 0, top: 0, bottom: 0, right: 0, width: 0, height: 0 }),
  }, { x: 900, y: 400 });
  assert.deepEqual(detached, { left: 900, top: 400, bottom: 400, right: 900 });

  // Normal marker toggle keeps exact (left, top) unchanged
  const kept = keepPopoverPlacement(initial, { width: 1440, height: 900 }, 380);
  assert.deepEqual(kept, initial);

  // If adding a folder grows height past bottom edge, clamp minimally without jumping to top-left
  const nearBottom = { left: 1092, top: 560, width: 340 };
  const clamped = keepPopoverPlacement(nearBottom, { width: 1440, height: 900 }, 400);
  assert.equal(clamped.left, 1092);
  assert.equal(clamped.top, 900 - 400 - 8); // 492
});

test("openBookmarkPicker does not jump to top-left when clicking a marker detaches or shifts anchor", async () => {
  const { body } = installFakeDom({ width: 1440, height: 900 });
  const { openBookmarkPicker, closeBookmarkPicker } = await import("../../ark_studio/web/js/bookmark-picker.js");

  let tags = ["marker:重要报告"];
  const anchor = makeFakeElement("button");
  body.appendChild(anchor);
  let anchorRect = { left: 1250, top: 610, bottom: 638, right: 1350, width: 100, height: 28 };
  anchor.getBoundingClientRect = () => (anchor.isConnected
    ? anchorRect
    : { left: 0, top: 0, bottom: 0, right: 0, width: 0, height: 0 });

  const popHandle = openBookmarkPicker({
    anchor,
    unitUid: "F-0131",
    getTags: () => tags,
    applyChange: async (change) => {
      const removeSet = new Set(change.remove || []);
      tags = [...tags.filter((x) => !removeSet.has(x)), ...(change.add || [])];
      // Simulate Inspector re-rendering markerWrap and detaching the original anchor button!
      anchor.remove();
    },
  });
  assert.ok(popHandle?.el, "popover should open");
  const initialLeft = popHandle.el.style.left;
  const initialTop = popHandle.el.style.top;
  assert.equal(initialLeft, "1092px");
  assert.equal(initialTop, "224px");

  // Click a built-in star marker inside the popover
  const starBtn = popHandle.el.querySelector('[data-bm-marker="star-yellow"]')
    || findFirst(popHandle.el, (n) => n.attrs?.["data-bm-marker"]);
  assert.ok(starBtn, "marker chip button should exist");
  await starBtn.dispatch("click");

  assert.equal(anchor.isConnected, false, "simulated inspector re-render detached anchor");
  assert.equal(popHandle.el.style.left, initialLeft, "popover left must NOT jump to 8px top-left");
  assert.equal(popHandle.el.style.top, initialTop, "popover top must NOT jump to 6px top-left");

  // Even on window resize after anchor detached, popover stays clamped on the right instead of closing or jumping to (8,6)
  globalThis.window._triggerResize(1400, 900);
  assert.equal(popHandle.el.isConnected, true);
  assert.equal(popHandle.el.style.left, "1052px");
  assert.equal(popHandle.el.style.top, initialTop);

  closeBookmarkPicker();

  // Case 2: Anchor stays connected, but shifts position when a new marker chip is inserted before it
  const anchor2 = makeFakeElement("button");
  body.appendChild(anchor2);
  let rect2 = { left: 1120, top: 520, bottom: 548, right: 1220, width: 100, height: 28 };
  anchor2.getBoundingClientRect = () => rect2;
  const pop2 = openBookmarkPicker({
    anchor: anchor2,
    unitUid: "F-0131",
    getTags: () => tags,
    applyChange: async (change) => {
      const removeSet = new Set(change.remove || []);
      tags = [...tags.filter((x) => !removeSet.has(x)), ...(change.add || [])];
      // Simulate new marker chip pushing the "+ 收藏与标记" button to the next line
      rect2 = { left: 1210, top: 556, bottom: 584, right: 1310, width: 100, height: 28 };
    },
  });
  const leftBefore = pop2.el.style.left;
  const topBefore = pop2.el.style.top;
  const chip2 = findFirst(pop2.el, (n) => n.attrs?.["data-bm-marker"]);
  await chip2.dispatch("click");
  assert.equal(pop2.el.style.left, leftBefore, "popover left must stay identical when anchor shifts");
  assert.equal(pop2.el.style.top, topBefore, "popover top must stay identical when anchor shifts");

  closeBookmarkPicker();
});

test("re-clicking trigger button toggles closed (same button or replaced after re-render) and Esc restores focus", async () => {
  const { body } = installFakeDom({ width: 1440, height: 900 });
  const { openBookmarkPicker, closeBookmarkPicker, isBookmarkPickerOpenFor } = await import("../../ark_studio/web/js/bookmark-picker.js");

  // Case 1: Same connected anchor button (normal inspector read/edit mode)
  const drawer = makeFakeElement("aside");
  drawer.className = "drawer docked";
  drawer.dataset.unitUid = "F-0131";
  body.appendChild(drawer);

  const btn1 = makeFakeElement("button");
  btn1.setAttribute("data-marker-add", "");
  btn1.getBoundingClientRect = () => ({ left: 1200, top: 500, bottom: 528, right: 1310, width: 110, height: 28 });
  drawer.appendChild(btn1);

  const pop1 = openBookmarkPicker({
    anchor: btn1,
    unitUid: "F-0131",
    getTags: () => [],
    applyChange: async () => {},
  });
  assert.ok(pop1?.el?.isConnected);
  assert.equal(isBookmarkPickerOpenFor(btn1, "F-0131"), true);

  // Simulate pointerdown on btn1 followed by click calling openBookmarkPicker again
  globalThis.document._dispatch("pointerdown", { target: btn1 });
  assert.equal(pop1.el.isConnected, true, "pointerdown on anchor must not pre-close before click toggle");
  const toggleRes1 = openBookmarkPicker({
    anchor: btn1,
    unitUid: "F-0131",
    getTags: () => [],
    applyChange: async () => {},
  });
  assert.equal(toggleRes1, null, "second click must toggle closed instead of reopening");
  assert.equal(pop1.el.isConnected, false, "popover must be removed from DOM");

  // Case 2: Anchor detached & replaced by a fresh button (e.g. external inspector rebuild)
  const pop2 = openBookmarkPicker({
    anchor: btn1,
    unitUid: "F-0131",
    getTags: () => [],
    applyChange: async () => {
      btn1.remove();
    },
  });
  const chip = findFirst(pop2.el, (n) => n.attrs?.["data-bm-marker"]);
  await chip.dispatch("click");
  assert.equal(btn1.isConnected, false);

  const btn2 = makeFakeElement("button");
  btn2.setAttribute("data-marker-add", "");
  const btn2Icon = makeFakeElement("svg");
  btn2.appendChild(btn2Icon);
  btn2.getBoundingClientRect = () => ({ left: 1200, top: 500, bottom: 528, right: 1310, width: 110, height: 28 });
  drawer.appendChild(btn2);

  // Pointerdown on icon inside replacement button must NOT pre-close
  globalThis.document._dispatch("pointerdown", { target: btn2Icon });
  assert.equal(pop2.el.isConnected, true, "pointerdown on replacement trigger must not pre-close");
  assert.equal(isBookmarkPickerOpenFor(btn2, "F-0131"), true);
  const toggleRes2 = openBookmarkPicker({
    anchor: btn2,
    unitUid: "F-0131",
    getTags: () => [],
    applyChange: async () => {},
  });
  assert.equal(toggleRes2, null, "clicking replacement trigger must cleanly toggle closed");
  assert.equal(pop2.el.isConnected, false);

  // Case 3: Esc closes popover, stops propagation, and restores focus to live replacement button
  const pop3 = openBookmarkPicker({
    anchor: btn2,
    unitUid: "F-0131",
    getTags: () => [],
    applyChange: async () => {},
  });
  btn2.remove();
  const btn3 = makeFakeElement("button");
  btn3.setAttribute("data-marker-add", "");
  drawer.appendChild(btn3);

  let prevented = false;
  let stopped = false;
  globalThis.document._dispatch("keydown", {
    key: "Escape",
    preventDefault: () => { prevented = true; },
    stopPropagation: () => { stopped = true; },
  });
  assert.equal(prevented, true);
  assert.equal(stopped, true);
  assert.equal(pop3.el.isConnected, false);
  assert.equal(btn3.focused, true, "Esc should restore focus to the live replacement trigger button");

  // Case 4: Card star button toggle close even after card re-render replaces button
  const star1 = makeFakeElement("button");
  star1.dataset.sfAction = "toggle-marker";
  star1.dataset.markerUid = "T-0578";
  star1.getBoundingClientRect = () => ({ left: 400, top: 300, bottom: 324, right: 432, width: 32, height: 24 });
  body.appendChild(star1);

  const pop4 = openBookmarkPicker({
    anchor: star1,
    unitUid: "T-0578",
    getTags: () => [],
    applyChange: async () => {},
  });
  star1.remove();
  const star2 = makeFakeElement("button");
  star2.dataset.sfAction = "toggle-marker";
  star2.dataset.markerUid = "T-0578";
  body.appendChild(star2);

  globalThis.document._dispatch("pointerdown", { target: star2 });
  assert.equal(pop4.el.isConnected, true);
  assert.equal(isBookmarkPickerOpenFor(star2, "T-0578"), true);
  assert.equal(openBookmarkPicker({ anchor: star2, unitUid: "T-0578", getTags: () => [], applyChange: async () => {} }), null);
  assert.equal(pop4.el.isConnected, false);

  closeBookmarkPicker();
});

test("floating inspector outside-click/Escape guards and inspector in-place marker saves stay wired", () => {
  const appSrc = fs.readFileSync(path.join(WEB_JS_DIR, "app.js"), "utf8");
  const inspectorSrc = fs.readFileSync(path.join(WEB_JS_DIR, "inspector.js"), "utf8");
  const multiSrc = fs.readFileSync(path.join(WEB_JS_DIR, "inspector-multi.js"), "utf8");

  assert.match(
    appSrc,
    /closest\?\.\([^)]*\.bm-picker-pop[^)]*\)/,
    "app.js floating inspector pointerdown guard must exclude .bm-picker-pop so clicking a marker does not dismiss the floating drawer",
  );
  assert.match(
    appSrc,
    /querySelector\([^)]*\.bm-picker-pop[^)]*\)/,
    "app.js Escape handler must yield while .bm-picker-pop is open",
  );
  assert.match(
    inspectorSrc,
    /saveMarkerChange\(ctx,\s*\[unit\.id\],\s*change,\s*\{\s*origin:\s*"inspector"\s*\}\)/,
    "inspector.js must pass origin: 'inspector' so marker toggles update in-place without rebuilding the drawer",
  );
  assert.match(
    multiSrc,
    /const addMarkerBtn = h\("button",[\s\S]*?"data-marker-add": ""/,
    "inspector-multi.js should reuse addMarkerBtn across paint() calls",
  );
});
