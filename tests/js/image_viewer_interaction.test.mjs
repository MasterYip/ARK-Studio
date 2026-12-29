// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/image_viewer_interaction.test.mjs
// DOM-level interaction checks for createImageViewer / openMediaLightbox:
// desktop mouse-wheel zoom, left-drag pan, trackpad scroll + gesture lock,
// Windows/Chromium coupled pinch+pan, cached image load, and overlay wheel guard.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";
import * as viewerModel from "../../ark_studio/web/js/image-viewer-model.js";

class FakeClassList {
  constructor(el) { this.el = el; }
  _parts() { return String(this.el.className || "").split(/\s+/).filter(Boolean); }
  _write(parts) { this.el.className = [...new Set(parts)].join(" "); }
  add(...names) { this._write([...this._parts(), ...names.filter(Boolean)]); }
  remove(...names) { this._write(this._parts().filter((n) => !names.includes(n))); }
  contains(name) { return this._parts().includes(name); }
  toggle(name, force) {
    const on = force === undefined ? !this.contains(name) : Boolean(force);
    if (on) this.add(name); else this.remove(name);
    return on;
  }
}

class FakeEl {
  constructor(tag) {
    this.tagName = String(tag).toUpperCase();
    this.nodeType = 1;
    this.children = [];
    this.parentNode = null;
    this.listeners = new Map();
    this.attrs = new Map();
    this.dataset = {};
    this._className = "";
    this.classList = new FakeClassList(this);
    this.textContent = "";
    this.clientWidth = 1000;
    this.clientHeight = 700;
    this.naturalWidth = 0;
    this.naturalHeight = 0;
    this.complete = false;
    this.style = {};
    this.captured = new Set();
  }
  get className() { return this._className; }
  set className(v) { this._className = String(v ?? ""); }
  setAttribute(name, value) {
    const text = String(value);
    this.attrs.set(name, text);
    if (name === "class") this.className = text;
    if (name === "src") this.src = text;
  }
  addEventListener(type, fn, opts) {
    const capture = typeof opts === "boolean" ? opts : Boolean(opts?.capture);
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push({ fn, capture });
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type);
    if (list) this.listeners.set(type, list.filter((e) => e.fn !== fn));
  }
  appendChild(child) {
    if (child && typeof child === "object" && child.nodeType === 1) {
      if (child.parentNode) child.parentNode.removeChild(child);
      child.parentNode = this;
      this.children.push(child);
    }
    return child;
  }
  append(...children) { for (const c of children) this.appendChild(c); }
  removeChild(child) {
    const i = this.children.indexOf(child);
    if (i >= 0) this.children.splice(i, 1);
    if (child) child.parentNode = null;
  }
  remove() { if (this.parentNode) this.parentNode.removeChild(this); }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  contains(node) {
    let cur = node;
    while (cur) { if (cur === this) return true; cur = cur.parentNode; }
    return false;
  }
  matches(sel) {
    return sel.split(",").map((s) => s.trim()).some((part) => {
      if (!part.startsWith(".")) return this.tagName === part.toUpperCase();
      return part.slice(1).split(".").every((cls) => this.classList.contains(cls));
    });
  }
  closest(sel) {
    let cur = this;
    while (cur) { if (cur.matches?.(sel)) return cur; cur = cur.parentNode; }
    return null;
  }
  querySelector(sel) {
    for (const c of this.children) {
      if (c.matches?.(sel)) return c;
      const found = c.querySelector?.(sel);
      if (found) return found;
    }
    return null;
  }
  querySelectorAll(sel) {
    const out = [];
    const walk = (el) => {
      for (const c of el.children) {
        if (c.matches?.(sel)) out.push(c);
        walk(c);
      }
    };
    walk(this);
    return out;
  }
  getBoundingClientRect() { return { left: 0, top: 0, width: this.clientWidth, height: this.clientHeight }; }
  focus() { if (this._doc) this._doc.activeElement = this; }
  setPointerCapture(id) { this.captured.add(id); }
  dispatch(type, init = {}) {
    const event = {
      type,
      target: init.target || this,
      defaultPrevented: false,
      propagationStopped: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
      ...init,
    };
    const path = [];
    for (let cur = event.target; cur; cur = cur.parentNode) path.push(cur);
    for (const node of [...path].reverse()) {
      for (const h of node.listeners.get(type) || []) if (h.capture) h.fn(event);
    }
    for (const node of path) {
      if (event.propagationStopped) break;
      for (const h of node.listeners.get(type) || []) if (!h.capture) h.fn(event);
    }
    return event;
  }
}

async function loadImageViewerHarness() {
  const body = new FakeEl("body");
  const doc = {
    body,
    activeElement: body,
    _listeners: new Map(),
    getElementById: () => null,
    querySelector: (sel) => body.querySelector(sel),
    addEventListener(type, fn, opts) {
      const capture = typeof opts === "boolean" ? opts : Boolean(opts?.capture);
      if (!this._listeners.has(type)) this._listeners.set(type, []);
      this._listeners.get(type).push({ fn, capture });
    },
    removeEventListener(type, fn) {
      const list = this._listeners.get(type);
      if (list) this._listeners.set(type, list.filter((e) => e.fn !== fn));
    },
  };
  body._doc = doc;
  const makeH = (tag, attrs = null, ...children) => {
    const el = new FakeEl(tag);
    el._doc = doc;
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v == null || v === false) continue;
        if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
        else if (k === "dataset" && typeof v === "object") Object.assign(el.dataset, v);
        else el.setAttribute(k, v === true ? "" : v);
      }
    }
    for (const c of children.flat()) {
      if (c && typeof c === "object" && c.nodeType === 1) el.appendChild(c);
      else if (c != null && c !== false) el.textContent += String(c);
    }
    return el;
  };
  let now = 10_000;
  const ctx = vm.createContext({
    document: doc,
    window: { addEventListener() {}, removeEventListener() {} },
    Date: { now: () => now },
    setTimeout,
    clearTimeout,
    Math,
    Number,
    String,
    Boolean,
    Array,
    Object,
    Map,
    Set,
    RegExp,
    URL,
  });
  const stubs = {
    "./dom-core.js": { h: makeH },
    "./dom.js": { registerImageLightbox() {}, richText: (s) => makeH("div", null, s) },
    "./i18n.js": { t: (k) => k },
    "./icons.js": { icon: (name) => makeH("span", { class: `icon-${name}` }) },
    "./context-menu.js": { contextMenuOpen: () => false, openContextMenu() {} },
    "./image-copy.js": { attachImageContextMenu() {}, copyImageLink() {}, openImageInNewTab() {} },
    "./download-link.js": { nameFromUrl: () => "demo.png", saveDownload() {}, saveDownloadAs() {} },
    "./media-ext.js": { fileExtensionInfo: () => ({ kind: "file", label: "FILE" }) },
    "./pdf-preview.js": { isSameOriginRawMediaUrl: () => false, probePdfHead() {}, renderPdfLightboxStage() {} },
    "./xmind-preview.js": { isXmindItem: () => false, renderXmindLightboxStage() {} },
    "./image-viewer-model.js": viewerModel,
  };
  const src = await readFile(new URL("../../ark_studio/web/js/image-viewer.js", import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(src, { identifier: "image-viewer.js", context: ctx });
  await mod.link(async (spec) => {
    const exports = stubs[spec];
    if (!exports) throw new Error(`unexpected import ${spec}`);
    const syn = new vm.SyntheticModule(Object.keys(exports), function () {
      for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
    }, { context: ctx, identifier: spec });
    await syn.link(() => {});
    await syn.evaluate();
    return syn;
  });
  await mod.evaluate();
  return {
    ...mod.namespace,
    doc,
    advance(ms) { now += ms; },
  };
}

const near = (a, b, eps = 1e-6) => assert.ok(Math.abs(a - b) < eps, `${a} != ${b}`);

test("lightbox: desktop mouse wheel zooms immediately at fit scale and left-drag pans", async () => {
  const env = await loadImageViewerHarness();
  const viewer = env.createImageViewer({ src: "chart.png", mode: "lightbox" });
  viewer.img.naturalWidth = 2000;
  viewer.img.naturalHeight = 1400;
  viewer.img.dispatch("load");

  const fit = viewer.view();
  assert.equal(fit.fit, true);
  assert.ok(fit.scale < 0.5, `expected fit scale < 0.5, got ${fit.scale}`);

  // Plain desktop mouse wheel (no Ctrl, standard 100px notch) zooms in around cursor.
  const cursor = { x: 400, y: 260 };
  const imgX = (cursor.x - fit.x) / fit.scale;
  const imgY = (cursor.y - fit.y) / fit.scale;
  const wheelEv = viewer.el.dispatch("wheel", { deltaY: -100, deltaX: 0, deltaMode: 0, clientX: cursor.x, clientY: cursor.y });
  assert.equal(wheelEv.defaultPrevented, true);
  const zoomed = viewer.view();
  assert.ok(zoomed.scale > fit.scale * 1.1, "mouse wheel notch should zoom in");
  near(zoomed.x + imgX * zoomed.scale, cursor.x, 1e-4);
  near(zoomed.y + imgY * zoomed.scale, cursor.y, 1e-4);

  // Firefox line-mode mouse wheel (deltaMode=1) zooms out smoothly.
  viewer.el.dispatch("wheel", { deltaY: 3, deltaX: 0, deltaMode: 1, clientX: cursor.x, clientY: cursor.y });
  assert.ok(viewer.view().scale < zoomed.scale, "line-mode positive delta should zoom out");

  // Left-button drag pans the image.
  const beforeDrag = viewer.view();
  viewer.el.dispatch("pointerdown", { pointerId: 1, pointerType: "mouse", button: 0, clientX: 300, clientY: 300 });
  viewer.el.dispatch("pointermove", { pointerId: 1, pointerType: "mouse", button: 0, clientX: 380, clientY: 250 });
  viewer.el.dispatch("pointerup", { pointerId: 1, pointerType: "mouse", button: 0, clientX: 380, clientY: 250 });
  const afterDrag = viewer.view();
  near(afterDrag.x, beforeDrag.x + 80);
  near(afterDrag.y, beforeDrag.y - 50);
  near(afterDrag.scale, beforeDrag.scale);

  // Right-click drag is ignored for panning.
  viewer.el.dispatch("pointerdown", { pointerId: 2, pointerType: "mouse", button: 2, clientX: 300, clientY: 300 });
  viewer.el.dispatch("pointermove", { pointerId: 2, pointerType: "mouse", button: 2, clientX: 400, clientY: 300 });
  near(viewer.view().x, afterDrag.x);
});

test("Windows/Chromium trackpad pinch zooms and pans simultaneously (coupled gesture)", async () => {
  const env = await loadImageViewerHarness();
  const viewer = env.createImageViewer({ src: "chart.png", mode: "lightbox" });
  viewer.img.naturalWidth = 2000;
  viewer.img.naturalHeight = 1400;
  viewer.img.dispatch("load");

  // 1) Chromium GesturePinchBegin synthetic wheel (ctrlKey=true, deltaY=0) prevents default & anchors pointer.
  const begin = viewer.el.dispatch("wheel", { ctrlKey: true, deltaY: 0, deltaX: 0, deltaMode: 0, clientX: 400, clientY: 300 });
  assert.equal(begin.defaultPrevented, true);
  const start = viewer.view();

  // 2) Pinch-out while moving cursor (+30, -20): image scales up AND follows pointer without drift.
  env.advance(16);
  const imgX = (400 - start.x) / start.scale;
  const imgY = (300 - start.y) / start.scale;
  viewer.el.dispatch("wheel", { ctrlKey: true, deltaY: -12, deltaX: 0, deltaMode: 0, clientX: 430, clientY: 280 });
  const mid = viewer.view();
  assert.ok(mid.scale > start.scale * 1.1, "trackpad pinch should zoom in");
  near(mid.x + imgX * mid.scale, 430, 1e-4);
  near(mid.y + imgY * mid.scale, 280, 1e-4);

  // 3) Interleaved plain wheel event from Windows DirectManipulation during pinch pans instead of mouse-zooming.
  env.advance(16);
  viewer.el.dispatch("wheel", { ctrlKey: false, deltaY: 60, deltaX: 15, deltaMode: 0, clientX: 430, clientY: 280 });
  const afterInterleaved = viewer.view();
  near(afterInterleaved.scale, mid.scale);
  near(afterInterleaved.x, mid.x - 15);
  near(afterInterleaved.y, mid.y - 60);

  // 4) Pinch-in zooms back down.
  env.advance(16);
  viewer.el.dispatch("wheel", { ctrlKey: true, deltaY: 12, deltaX: 0, deltaMode: 0, clientX: 430, clientY: 280 });
  assert.ok(viewer.view().scale < afterInterleaved.scale, "positive ctrl+wheel delta should zoom out");
});

test("trackpad two-finger scroll pans when zoomed and locks out mid-fling mouse zoom", async () => {
  const env = await loadImageViewerHarness();
  const viewer = env.createImageViewer({ src: "chart.png", mode: "lightbox" });
  viewer.img.naturalWidth = 2000;
  viewer.img.naturalHeight = 1400;
  viewer.img.dispatch("load");
  viewer.actual(); // 100% -> overflows 1000x700 stage

  const s0 = viewer.view();
  // Small pixel delta starts a trackpad pan gesture.
  viewer.el.dispatch("wheel", { deltaY: 18, deltaX: 0, deltaMode: 0, clientX: 500, clientY: 350 });
  const s1 = viewer.view();
  near(s1.scale, s0.scale);
  near(s1.y, s0.y - 18);

  // Fast vertical fling (deltaY=75 >= 50) 20ms later stays pan instead of zooming.
  env.advance(20);
  viewer.el.dispatch("wheel", { deltaY: 75, deltaX: 0, deltaMode: 0, clientX: 500, clientY: 350 });
  const s2 = viewer.view();
  near(s2.scale, s0.scale);
  near(s2.y, s1.y - 75);

  // After lock window expires, a desktop mouse wheel notch zooms normally.
  env.advance(viewerModel.TRACKPAD_PAN_LOCK_MS + 50);
  viewer.el.dispatch("wheel", { deltaY: -100, deltaX: 0, deltaMode: 0, clientX: 500, clientY: 350 });
  assert.ok(viewer.view().scale > s2.scale, "mouse wheel after trackpad pause should zoom");
});

test("embedded viewer lets page scroll while unfocused, and lightbox overlay guards stray pinch/wheel", async () => {
  const env = await loadImageViewerHarness();
  const embedded = env.createImageViewer({ src: "inline.png", mode: "embedded" });
  embedded.img.naturalWidth = 1200;
  embedded.img.naturalHeight = 800;
  embedded.img.dispatch("load");

  // Unfocused embedded viewer ignores plain wheel so page scrolls normally.
  const plainEv = embedded.el.dispatch("wheel", { deltaY: -100, deltaMode: 0, clientX: 200, clientY: 200 });
  assert.equal(plainEv.defaultPrevented, false);

  // Pinch still works on unfocused embedded viewer.
  const pinchEv = embedded.el.dispatch("wheel", { ctrlKey: true, deltaY: -10, deltaMode: 0, clientX: 200, clientY: 200 });
  assert.equal(pinchEv.defaultPrevented, true);

  // Lightbox overlay blocks stray pinch/wheel over header and backdrop.
  const box = env.openMediaLightbox({ items: [{ url: "pic.png", kind: "image", caption: "pic" }] });
  const head = box.el.querySelector(".iv-head");
  const headPinch = box.el.dispatch("wheel", { target: head, ctrlKey: true, deltaY: -10, deltaMode: 0 });
  assert.equal(headPinch.defaultPrevented, true);
  const backdropWheel = box.el.dispatch("wheel", { target: box.el, deltaY: 100, deltaMode: 0 });
  assert.equal(backdropWheel.defaultPrevented, true);
  box.close();
});
