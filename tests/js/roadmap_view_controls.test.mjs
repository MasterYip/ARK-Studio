// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/roadmap_view_controls.test.mjs
// DOM-level checks for the roadmap panel's fullscreen, wheel zoom, right-drag
// pan and touch gestures, using a tiny fake DOM (no browser, no network).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";
import * as roadmapView from "../../ark_studio/web/js/roadmap-view-model.js";

class FakeClassList {
  constructor(el) { this.el = el; }
  _parts() { return String(this.el.className || "").split(/\s+/).filter(Boolean); }
  _write(parts) { this.el.className = [...new Set(parts)].join(" "); }
  add(...names) { this._write([...this._parts(), ...names.filter(Boolean)]); }
  remove(...names) { this._write(this._parts().filter((name) => !names.includes(name))); }
  contains(name) { return this._parts().includes(name); }
  toggle(name, force) {
    const on = force === undefined ? !this.contains(name) : Boolean(force);
    if (on) this.add(name); else this.remove(name);
    return on;
  }
}

class FakeText {
  constructor(text) { this.nodeType = 3; this.textContent = String(text); this.parentNode = null; }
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
    this._scrollLeft = 0;
    this._scrollTop = 0;
    this.clientWidth = 0;
    this.clientHeight = 0;
    this.scrollWidth = 0;
    this.scrollHeight = 0;
    this.offsetWidth = 0;
    this.style = { setProperty(key, value) { this[key] = value; }, removeProperty(key) { delete this[key]; } };
  }
  get className() { return this._className; }
  set className(value) { this._className = String(value ?? ""); }
  get title() { return this.attrs.get("title") || ""; }
  set title(value) { this.setAttribute("title", value); }
  get scrollLeft() { return this._scrollLeft; }
  set scrollLeft(value) {
    const max = Math.max(0, (this.scrollWidth || 0) - (this.clientWidth || 0));
    this._scrollLeft = Math.min(max, Math.max(0, Number(value) || 0));
  }
  get scrollTop() { return this._scrollTop; }
  set scrollTop(value) {
    const max = Math.max(0, (this.scrollHeight || 0) - (this.clientHeight || 0));
    this._scrollTop = Math.min(max, Math.max(0, Number(value) || 0));
  }
  get firstElementChild() { return this.children.find((child) => child.nodeType === 1) || null; }
  get isConnected() {
    let node = this;
    while (node) { if (node._attached) return true; node = node.parentNode; }
    return false;
  }
  setAttribute(name, value) {
    const text = String(value);
    this.attrs.set(name, text);
    if (name === "class") this.className = text;
    if (name === "id") this.id = text;
    if (name.startsWith("data-")) {
      const key = name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[key] = text;
    }
  }
  getAttribute(name) {
    if (name === "class") return this.className;
    return this.attrs.has(name) ? this.attrs.get(name) : null;
  }
  addEventListener(type, fn, options) {
    const capture = typeof options === "boolean" ? options : Boolean(options?.capture);
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push({ fn, capture });
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type);
    if (!list) return;
    this.listeners.set(type, list.filter((entry) => entry.fn !== fn));
  }
  appendChild(child) {
    if (child.parentNode) child.parentNode.removeChild(child);
    child.parentNode = this;
    this.children.push(child);
    return child;
  }
  append(...children) { for (const child of children) this.appendChild(typeof child === "string" ? new FakeText(child) : child); }
  removeChild(child) {
    const index = this.children.indexOf(child);
    if (index >= 0) this.children.splice(index, 1);
    child.parentNode = null;
  }
  remove() { if (this.parentNode) this.parentNode.removeChild(this); }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  matches(selector) {
    if (!selector.startsWith(".")) return this.tagName === selector.toUpperCase();
    const classes = selector.slice(1).split(".").filter(Boolean);
    return classes.length > 0 && classes.every((name) => this.classList.contains(name));
  }
  querySelectorAll(selector) {
    const out = [];
    const walk = (el) => {
      for (const child of el.children) {
        if (child.nodeType !== 1) continue;
        if (child.matches(selector)) out.push(child);
        walk(child);
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  getBoundingClientRect() { return { left: 0, top: 0, right: this.clientWidth, bottom: this.clientHeight, width: this.clientWidth, height: this.clientHeight }; }
  setPointerCapture() {}
  releasePointerCapture() {}
  focus() {}
  find(className) { return this.querySelector("." + className); }
  text() {
    return this.children.map((child) => child.nodeType === 3 ? child.textContent : child.text()).join("");
  }
  emit(type, props = {}) { return dispatch(this, type, props); }
}

function makeEvent(type, target, props) {
  return {
    type, target, currentTarget: null, defaultPrevented: false, propagationStopped: false,
    preventDefault() { this.defaultPrevented = true; },
    stopPropagation() { this.propagationStopped = true; },
    stopImmediatePropagation() { this.propagationStopped = true; },
    ...props,
  };
}

function dispatch(target, type, props = {}) {
  const event = makeEvent(type, target, props);
  const path = [];
  for (let node = target; node; node = node.parentNode) path.push(node);
  for (const node of [...path].reverse()) {
    const list = node.listeners?.get(type) || [];
    for (const entry of [...list]) {
      if (!entry.capture || event.propagationStopped) continue;
      event.currentTarget = node;
      entry.fn(event);
    }
    if (event.propagationStopped) return event;
  }
  for (const node of path) {
    const list = node.listeners?.get(type) || [];
    for (const entry of [...list]) {
      if (entry.capture || event.propagationStopped) continue;
      event.currentTarget = node;
      entry.fn(event);
    }
    if (event.propagationStopped) return event;
  }
  return event;
}

class FakeTarget {
  constructor() { this.listeners = new Map(); }
  addEventListener(type, fn, options) {
    const capture = typeof options === "boolean" ? options : Boolean(options?.capture);
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push({ fn, capture });
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type);
    if (list) this.listeners.set(type, list.filter((entry) => entry.fn !== fn));
  }
  emit(type, props = {}) {
    const event = makeEvent(type, this, props);
    for (const entry of [...(this.listeners.get(type) || [])]) {
      event.currentTarget = this;
      entry.fn(event);
    }
    return event;
  }
}

class FakeDocument extends FakeTarget {
  constructor() {
    super();
    this.body = new FakeEl("body");
    this.body._attached = true;
    this.hidden = false;
    this.fullscreenElement = null;
    this.fullscreenEnabled = true;
  }
  createElement(tag) { return new FakeEl(tag); }
  createElementNS(_ns, tag) { return new FakeEl(tag); }
  createTextNode(text) { return new FakeText(text); }
}

class FakeWindow extends FakeTarget {}

const sampleDoc = { goal: "Ship roadmap", lanes: [{ id: "main", name: "Main", question: "Why?" }], points: [] };
const previewDoc = { goal: "Preview goal", lanes: [{ id: "main", name: "Main", question: "Why?" }], points: [] };

function fakeLayout(doc) {
  const label = `Step for ${doc?.goal || ""}`;
  return {
    width: 600, height: 300, nowX: 500,
    bands: [{ x: 0, from: "2026-12-01", to: "2026-12-01" }],
    lanes: [{ id: "main", name: "Main", question: "Why?", color: "#f00", y: 0, h: 300, now: "now", next: "next", last: { x: 400, y: 100 } }],
    points: [{ id: "p1", lane: "main", date: "2026-12-01", kind: "ok", label, from: [], linked: [], x: 400, y: 100, lines: [label], color: "#f00", branch: 0 }],
    edges: [],
  };
}

async function fixture({ fullscreenEnabled = true } = {}) {
  const document = new FakeDocument();
  const window = new FakeWindow();
  document.fullscreenEnabled = fullscreenEnabled;
  const raf = [];
  const context = vm.createContext({
    window, document, requestAnimationFrame: (fn) => { raf.push(fn); return raf.length; },
    cancelAnimationFrame() {}, setTimeout, clearTimeout, console,
  });

  const h = (tag, props, ...children) => {
    const el = document.createElement(tag);
    if (props && typeof props === "object" && !(props instanceof FakeEl) && !Array.isArray(props)) {
      for (const [key, value] of Object.entries(props)) {
        if (value === undefined || value === null || value === false) continue;
        if (key === "class" || key === "className") el.className = value;
        else if (key === "text") el.textContent = value;
        else if (key === "style") {
          if (typeof value === "string") el.setAttribute("style", value);
          else for (const [prop, raw] of Object.entries(value)) {
            if (raw === null || raw === undefined) continue;
            if (prop.startsWith("--")) el.style.setProperty(prop, String(raw));
            else el.style[prop] = raw;
          }
        } else if (key === "dataset") Object.assign(el.dataset, value);
        else if (key.startsWith("on") && typeof value === "function") el.addEventListener(key.slice(2).toLowerCase(), value);
        else if (key === "disabled") el.disabled = Boolean(value);
        else if (value === true) el.setAttribute(key, "");
        else el.setAttribute(key, value);
      }
    } else if (props !== undefined) children.unshift(props);
    for (const child of children.flat(Infinity)) {
      if (child === null || child === undefined || child === false) continue;
      el.appendChild(child instanceof FakeEl || child instanceof FakeText ? child : document.createTextNode(String(child)));
    }
    return el;
  };
  const clear = (el) => { el.children = []; el.textContent = ""; return el; };
  const svgEl = (tag, attrs = {}, ...children) => {
    const el = document.createElementNS("http://www.w3.org/2000/svg", tag);
    for (const [key, value] of Object.entries(attrs || {})) if (value != null) el.setAttribute(key, String(value));
    for (const child of children.flat()) if (child != null) el.appendChild(child);
    return el;
  };
  const synthetic = (exports) => new vm.SyntheticModule(Object.keys(exports), function () {
    for (const [name, value] of Object.entries(exports)) this.setExport(name, value);
  }, { context });
  const modules = {
    "./api.js": synthetic({ api: { roadmap: async () => ({ revision: 1, roadmap: sampleDoc }) } }),
    "./dom.js": synthetic({ h, clear }),
    "./i18n.js": synthetic({ t: (key) => key }),
    "./icons.js": synthetic({ icon: (name) => { const el = document.createElementNS("http://www.w3.org/2000/svg", "svg"); el.setAttribute("data-icon", name); return el; } }),
    "./graph-roadmap-model.js": synthetic({ layoutRoadmap: fakeLayout, NOW_W: 250 }),
    "./roadmap-view-model.js": synthetic(Object.fromEntries([
      "clampScale", "clampScroll", "dragScroll", "fitWidthScale", "panScroll", "pinchScrollView",
      "pinchWheelFactor", "wheelFactor", "wheelIntent", "wheelPanDelta", "zoomScrollAt",
    ].map((name) => [name, roadmapView[name]]))),
    "./widgets/widget-shared.js": synthetic({ svgEl }),
  };
  const roadmapModule = new vm.SourceTextModule(
    await readFile(new URL("../../ark_studio/web/js/graph-roadmap.js", import.meta.url), "utf8"), { context },
  );
  await roadmapModule.link((specifier) => {
    if (!modules[specifier]) throw new Error(`unexpected import: ${specifier}`);
    return modules[specifier];
  });
  await roadmapModule.evaluate();
  const roadmap = roadmapModule.namespace.roadmapPanel({
    onSelect() {}, onError() {}, onOpenSettings() {}, roadmapScope: "",
  });
  document.body.appendChild(roadmap.panel);
  const scroll = roadmap.panel.find("graph-roadmap-scroll");
  scroll.clientWidth = 400; scroll.clientHeight = 300;
  scroll.scrollWidth = 5000; scroll.scrollHeight = 5000;
  roadmap.show(true);
  await new Promise((resolve) => setTimeout(resolve, 0));
  const flushRaf = () => { while (raf.length) raf.shift()(); };
  const tool = (name) => roadmap.panel.querySelectorAll("button").find((el) => el.getAttribute("data-roadmap-tool") === name);
  return { document, window, roadmap, panel: roadmap.panel, scroll, tool, flushRaf };
}

const canvasOf = (panel) => panel.find("graph-roadmap-canvas");
const near = (a, b, eps = 1e-6) => assert.ok(Math.abs(a - b) < eps, `${a} != ${b}`);

test("panel exposes zoom/fit/fullscreen tools and wheel zooms around the cursor", async () => {
  const { roadmap, panel, scroll, tool } = await fixture();
  assert.equal(tool("zoom-in").getAttribute("title"), "graph.zoom_in");
  assert.equal(tool("zoom-out").getAttribute("title"), "graph.zoom_out");
  assert.equal(tool("fit").getAttribute("title"), "graph.fit");
  assert.equal(tool("fullscreen").getAttribute("title"), "graph.fullscreen");
  assert.ok(tool("fullscreen").classList.contains("graph-fullscreen-btn"));
  const canvas = canvasOf(panel);
  assert.ok(canvas, "roadmap canvas rendered");
  assert.equal(canvas.style.zoom, "1");

  scroll.scrollLeft = 100; scroll.scrollTop = 50;
  const beforeX = (100 + 200) / 1, beforeY = (50 + 150) / 1;
  const wheel = scroll.emit("wheel", { deltaY: -120, deltaX: 0, deltaMode: 0, clientX: 200, clientY: 150 });
  assert.equal(wheel.defaultPrevented, true);
  const scale = Number(canvas.style.zoom);
  assert.ok(scale > 1, "wheel up zooms in");
  near((scroll.scrollLeft + 200) / scale, beforeX);
  near((scroll.scrollTop + 150) / scale, beforeY);

  const left = scroll.scrollLeft, top = scroll.scrollTop;
  const pan = scroll.emit("wheel", { deltaY: 25, deltaX: 10, deltaMode: 0, clientX: 100, clientY: 100 });
  assert.equal(pan.defaultPrevented, true);
  near(scroll.scrollLeft, left + 10);
  near(scroll.scrollTop, top + 25);

  const beforePinch = Number(canvas.style.zoom);
  const pinch = scroll.emit("wheel", { deltaY: -10, deltaX: 0, deltaMode: 0, ctrlKey: true, clientX: 300, clientY: 200 });
  assert.equal(pinch.defaultPrevented, true);
  assert.ok(Number(canvas.style.zoom) > beforePinch);
  roadmap.destroy();
});

test("right-drag pans, suppresses the context menu, and left click still opens a step", async () => {
  const { roadmap, panel, scroll, window } = await fixture();
  const detail = panel.find("graph-roadmap-detail");
  scroll.scrollLeft = 200; scroll.scrollTop = 100;
  scroll.emit("pointerdown", { pointerType: "mouse", button: 2, pointerId: 1, clientX: 50, clientY: 50 });
  assert.ok(scroll.classList.contains("is-panning"));
  scroll.emit("pointermove", { pointerType: "mouse", button: 2, pointerId: 1, clientX: 100, clientY: 70 });
  near(scroll.scrollLeft, 150);
  near(scroll.scrollTop, 80);
  scroll.emit("pointerup", { pointerType: "mouse", button: 2, pointerId: 1, clientX: 100, clientY: 70 });
  assert.equal(scroll.classList.contains("is-panning"), false);
  assert.equal(detail.classList.contains("hidden"), true, "right drag is not a step click");
  assert.equal(scroll.emit("contextmenu", { button: 2 }).defaultPrevented, true);

  // Left mouse button never starts a drag.
  scroll.scrollLeft = 200; scroll.scrollTop = 100;
  scroll.emit("pointerdown", { pointerType: "mouse", button: 0, pointerId: 2, clientX: 50, clientY: 50 });
  scroll.emit("pointermove", { pointerType: "mouse", button: 0, pointerId: 2, clientX: 120, clientY: 90 });
  scroll.emit("pointerup", { pointerType: "mouse", button: 0, pointerId: 2, clientX: 120, clientY: 90 });
  near(scroll.scrollLeft, 200);
  near(scroll.scrollTop, 100);

  // Left click on a step still opens its detail panel.
  const point = panel.querySelector(".rm-point");
  point.emit("click");
  assert.equal(detail.classList.contains("hidden"), false);
  assert.match(detail.text(), /Step for Ship roadmap/);

  // Mouse-event fallback for right drag (browsers that eat right-button pointermove).
  scroll.scrollLeft = 200; scroll.scrollTop = 100;
  scroll.emit("mousedown", { button: 2, clientX: 50, clientY: 50 });
  window.emit("mousemove", { clientX: 90, clientY: 60 });
  near(scroll.scrollLeft, 160);
  near(scroll.scrollTop, 90);
  window.emit("mouseup", { button: 2, clientX: 90, clientY: 60 });
  assert.equal(scroll.classList.contains("is-panning"), false);
  roadmap.destroy();
});

test("zoom buttons and fit/reset work at any zoom", async () => {
  const { roadmap, panel, scroll, tool } = await fixture();
  const canvas = canvasOf(panel);
  tool("zoom-in").emit("click");
  near(Number(canvas.style.zoom), 1.2);
  tool("zoom-out").emit("click");
  near(Number(canvas.style.zoom), 1);
  tool("zoom-in").emit("click");
  assert.ok(Number(canvas.style.zoom) > 1);
  // Fit uses the unscaled content width (600 plot + 182 lanes = 782) against
  // the 400px viewport; pressing it again returns to 100%.
  tool("fit").emit("click");
  const fit = 400 / 782;
  near(Number(canvas.style.zoom), fit, 1e-6);
  tool("fit").emit("click");
  near(Number(canvas.style.zoom), 1);
  // Scroll state is clamped inside the content bounds.
  for (let i = 0; i < 20; i++) tool("zoom-out").emit("click");
  near(Number(canvas.style.zoom), 0.2);
  scroll.scrollLeft = 99999; scroll.scrollTop = 99999;
  near(scroll.scrollLeft, 4600);
  near(scroll.scrollTop, 4700);
  roadmap.destroy();
});

test("fullscreen switches the Fullscreen API element and falls back to CSS", async () => {
  const { document, roadmap, panel, tool, flushRaf } = await fixture();
  panel.requestFullscreen = async () => {
    document.fullscreenElement = panel;
    document.emit("fullscreenchange");
  };
  document.exitFullscreen = async () => {
    document.fullscreenElement = null;
    document.emit("fullscreenchange");
  };
  const button = tool("fullscreen");
  await roadmap.toggleFullscreen();
  flushRaf();
  assert.equal(document.fullscreenElement, panel);
  assert.ok(panel.classList.contains("roadmap-is-fullscreen"));
  assert.equal(roadmap.isFullscreen(), true);
  assert.equal(button.getAttribute("title"), "graph.exit_fullscreen");
  assert.equal(button.getAttribute("aria-pressed"), "true");
  assert.equal(button.children[0].getAttribute("data-icon"), "shrink");
  await roadmap.toggleFullscreen();
  flushRaf();
  assert.equal(document.fullscreenElement, null);
  assert.equal(panel.classList.contains("roadmap-is-fullscreen"), false);
  assert.equal(button.getAttribute("title"), "graph.fullscreen");
  assert.equal(button.children[0].getAttribute("data-icon"), "expand");
  roadmap.destroy();

  const fallbackFixture = await fixture({ fullscreenEnabled: false });
  const f = fallbackFixture;
  await f.roadmap.toggleFullscreen();
  f.flushRaf();
  assert.ok(f.panel.classList.contains("roadmap-is-fullscreen"));
  assert.ok(f.panel.classList.contains("roadmap-fullscreen-fallback"));
  assert.equal(f.roadmap.isFullscreen(), true);
  assert.equal(f.tool("fullscreen").getAttribute("title"), "graph.exit_fullscreen");
  f.document.emit("keydown", { key: "Escape" });
  f.flushRaf();
  assert.equal(f.roadmap.isFullscreen(), false);
  assert.equal(f.panel.classList.contains("roadmap-is-fullscreen"), false);
  assert.equal(f.panel.classList.contains("roadmap-fullscreen-fallback"), false);
  f.roadmap.destroy();
});

test("preview document keeps zoom and pan and touch drag/pinch work", async () => {
  const { roadmap, panel, scroll } = await fixture();
  const canvas = canvasOf(panel);
  scroll.emit("wheel", { deltaY: -120, deltaX: 0, deltaMode: 0, clientX: 200, clientY: 150 });
  const zoom = canvas.style.zoom;
  assert.ok(Number(zoom) > 1);
  scroll.scrollLeft = 120; scroll.scrollTop = 60;
  roadmap.setDocument(previewDoc);
  const previewCanvas = canvasOf(panel);
  assert.notEqual(previewCanvas, canvas, "canvas re-rendered for the preview document");
  assert.equal(previewCanvas.style.zoom, zoom);
  near(scroll.scrollLeft, 120);
  near(scroll.scrollTop, 60);
  assert.match(panel.find("graph-roadmap-head").text(), /Preview goal/);
  roadmap.setDocument(null);
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.match(panel.find("graph-roadmap-head").text(), /Ship roadmap/);
  roadmap.destroy();

  const touch = await fixture();
  const t = touch;
  const tCanvas = canvasOf(t.panel);
  t.scroll.scrollLeft = 200; t.scroll.scrollTop = 100;
  t.scroll.emit("pointerdown", { pointerType: "touch", button: 0, pointerId: 11, clientX: 50, clientY: 50 });
  t.scroll.emit("pointermove", { pointerType: "touch", button: 0, pointerId: 11, clientX: 100, clientY: 70 });
  near(t.scroll.scrollLeft, 150);
  near(t.scroll.scrollTop, 80);
  t.scroll.emit("pointerup", { pointerType: "touch", button: 0, pointerId: 11, clientX: 100, clientY: 70 });
  // A click synthesized after a touch pan is swallowed.
  const detail = t.panel.find("graph-roadmap-detail");
  t.panel.querySelector(".rm-point").emit("click");
  assert.equal(detail.classList.contains("hidden"), true);
  // A plain tap still opens the step.
  t.scroll.emit("pointerdown", { pointerType: "touch", button: 0, pointerId: 12, clientX: 50, clientY: 50 });
  t.scroll.emit("pointerup", { pointerType: "touch", button: 0, pointerId: 12, clientX: 50, clientY: 50 });
  t.panel.querySelector(".rm-point").emit("click");
  assert.equal(detail.classList.contains("hidden"), false);

  // Two-finger pinch zooms around the fingers.
  t.scroll.emit("wheel", { deltaY: 100, deltaX: 0, deltaMode: 0, clientX: 0, clientY: 0 });
  t.scroll.scrollLeft = 100; t.scroll.scrollTop = 100;
  const startZoom = Number(tCanvas.style.zoom);
  t.scroll.emit("pointerdown", { pointerType: "touch", button: 0, pointerId: 21, clientX: 100, clientY: 100 });
  t.scroll.emit("pointerdown", { pointerType: "touch", button: 0, pointerId: 22, clientX: 200, clientY: 100 });
  t.scroll.emit("pointermove", { pointerType: "touch", button: 0, pointerId: 22, clientX: 300, clientY: 100 });
  assert.ok(Number(tCanvas.style.zoom) > startZoom * 1.5, "pinch out zooms in");
  t.scroll.emit("pointerup", { pointerType: "touch", button: 0, pointerId: 21, clientX: 100, clientY: 100 });
  t.scroll.emit("pointerup", { pointerType: "touch", button: 0, pointerId: 22, clientX: 300, clientY: 100 });
  t.roadmap.destroy();
});
