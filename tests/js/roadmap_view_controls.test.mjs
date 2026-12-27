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
import * as roadmapModel from "../../ark_studio/web/js/graph-roadmap-model.js";
import * as laneLabels from "../../ark_studio/web/js/graph-roadmap-lane-labels.js";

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
    branches: [{
      id: "alt", named: true, name: "支线", purpose: "验证几何缩放无最小字号叠字",
      status: "active", color: "#08f", firstPointId: "p1", pointIds: ["p1"],
      spanLeft: 120, spanWidth: 240, tagY: 40,
    }],
    edges: [],
  };
}

async function fixture({ fullscreenEnabled = true, layout = fakeLayout, initialDoc = sampleDoc } = {}) {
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
  const clear = (el) => {
    const hadScroll = el._scrollLeft !== 0 || el._scrollTop !== 0;
    el.children = [];
    el.textContent = "";
    if (hadScroll) {
      el._scrollLeft = 0;
      el._scrollTop = 0;
      el.emit("scroll");
    }
    return el;
  };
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
    "./api.js": synthetic({ api: { roadmap: async () => ({ revision: 1, roadmap: initialDoc }) } }),
    "./dom.js": synthetic({ h, clear }),
    "./i18n.js": synthetic({
      t: (key, vars) => (vars ? `${key}(${Object.entries(vars).map(([k, v]) => `${k}=${v}`).join(",")})` : key),
    }),
    "./icons.js": synthetic({ icon: (name) => { const el = document.createElementNS("http://www.w3.org/2000/svg", "svg"); el.setAttribute("data-icon", name); return el; } }),
    "./graph-roadmap-model.js": synthetic({ layoutRoadmap: layout, NOW_W: 250 }),
    "./graph-roadmap-lane-labels.js": synthetic(laneLabels),
    "./roadmap-view-model.js": synthetic(Object.fromEntries([
      "clampScale", "clampScroll", "dragScroll", "fitWidthScale", "panScroll", "pinchScrollView",
      "pinchWheelFactor", "wheelFactor", "wheelIntent", "wheelPanDelta", "zoomScrollAt",
    ].map((name) => [name, roadmapView[name]]))),
    "./widgets/widget-shared.js": synthetic({ svgEl }),
  };
  const linkStub = (specifier) => {
    if (!modules[specifier]) throw new Error(`unexpected import: ${specifier}`);
    return modules[specifier];
  };
  const popoverModule = new vm.SourceTextModule(
    await readFile(new URL("../../ark_studio/web/js/graph-roadmap-popover.js", import.meta.url), "utf8"), { context },
  );
  await popoverModule.link(linkStub);
  await popoverModule.evaluate();
  modules["./graph-roadmap-popover.js"] = popoverModule;
  const roadmapModule = new vm.SourceTextModule(
    await readFile(new URL("../../ark_studio/web/js/graph-roadmap.js", import.meta.url), "utf8"), { context },
  );
  await roadmapModule.link(linkStub);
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
  return { document, window, roadmap, panel: roadmap.panel, scroll, tool, flushRaf, roadmapModule, popoverModule };
}

const canvasOf = (panel) => panel.find("graph-roadmap-canvas");
const scaleOf = (canvas) => Number(canvas.dataset.scale);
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
  assert.equal(canvas.style.zoom, undefined, "CSS zoom must not be used (triggers WebKit/min-font-size text overlap)");
  assert.equal(canvas.dataset.scale, "1");

  scroll.scrollLeft = 100; scroll.scrollTop = 50;
  const beforeX = (100 + 200) / 1, beforeY = (50 + 150) / 1;
  const wheel = scroll.emit("wheel", { deltaY: -120, deltaX: 0, deltaMode: 0, clientX: 200, clientY: 150 });
  assert.equal(wheel.defaultPrevented, true);
  const scale = scaleOf(canvas);
  assert.ok(scale > 1, "wheel up zooms in");
  near((scroll.scrollLeft + 200) / scale, beforeX);
  near((scroll.scrollTop + 150) / scale, beforeY);

  const left = scroll.scrollLeft, top = scroll.scrollTop;
  const pan = scroll.emit("wheel", { deltaY: 25, deltaX: 10, deltaMode: 0, clientX: 100, clientY: 100 });
  assert.equal(pan.defaultPrevented, true);
  near(scroll.scrollLeft, left + 10);
  near(scroll.scrollTop, top + 25);

  const beforePinch = scaleOf(canvas);
  const pinch = scroll.emit("wheel", { deltaY: -10, deltaX: 0, deltaMode: 0, ctrlKey: true, clientX: 300, clientY: 200 });
  assert.equal(pinch.defaultPrevented, true);
  assert.ok(scaleOf(canvas) > beforePinch);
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
  near(scaleOf(canvas), 1.2);
  tool("zoom-out").emit("click");
  near(scaleOf(canvas), 1);
  tool("zoom-in").emit("click");
  assert.ok(scaleOf(canvas) > 1);
  // Fit uses the unscaled content width (600 plot + 182 lanes = 782) against
  // the 400px viewport; pressing it again returns to 100%.
  tool("fit").emit("click");
  const fit = 400 / 782;
  near(scaleOf(canvas), fit, 1e-6);
  tool("fit").emit("click");
  near(scaleOf(canvas), 1);
  assert.equal(panel.find("graph-roadmap-lanes-inner").style.transform, "");
  assert.equal(panel.find("graph-roadmap-stage").style.transform, "");
  // Zooming all the way out to 20% scales lanes, stage (SVG + NOW), and sticky
  // branch pills via CSS 2D transform: scale(...) instead of CSS zoom (T-0864).
  for (let i = 0; i < 20; i++) tool("zoom-out").emit("click");
  near(scaleOf(canvas), 0.2);
  assert.equal(canvas.style.zoom, undefined);
  assert.equal(panel.find("graph-roadmap-lanes-inner").style.transform, "scale(0.2)");
  assert.equal(panel.find("graph-roadmap-stage").style.transform, "scale(0.2)");
  assert.equal(panel.find("rm-branch-badge").style.transform, "scale(0.2)");
  assert.equal(panel.find("graph-roadmap-lanes").style.width, `${182 * 0.2}px`);
  assert.equal(panel.find("graph-roadmap-plot").style.width, `${600 * 0.2}px`);
  assert.equal(panel.find("rm-branch-span").style.left, `${120 * 0.2}px`);
  assert.equal(panel.find("rm-branch-pin").style.left, `${(182 + 8) * 0.2}px`);
  scroll.scrollLeft = 99999; scroll.scrollTop = 99999;
  near(scroll.scrollLeft, 4600);
  near(scroll.scrollTop, 4700);
  roadmap.destroy();
});

const sharedLayout = (doc) => {
  const base = fakeLayout(doc);
  const lane = base.lanes[0];
  const early = {
    ...lane, id: "early", name: "早期研究线", subtitle: "已合入主线", color: "#08f",
    row: 0, rowCount: 2, shared: true, y: 0, h: 220, contentOffset: 88, labelHeight: 88,
    labelTop: 0, labelLeft: 40, labelWidth: 120, startX: 52, endX: 140, active: false, nowRelevant: false,
    now: "已完成", next: "无", last: { x: 400, y: 120 },
  };
  const current = {
    ...lane, id: "current", name: "极限接触杂技与推力控制研究线", subtitle: "完整展示标题与副标题，不截断且左栏对齐", color: "#f00",
    row: 0, rowCount: 2, shared: true, y: 0, h: 220, contentOffset: 88, labelHeight: 88,
    labelTop: 0, labelLeft: 220, labelWidth: 260, startX: 232, endX: 500, active: true, nowRelevant: true,
    now: "now", next: "next", last: { x: 400, y: 120 },
  };
  return {
    ...base,
    lanes: [early, current],
    laneRows: [{
      index: 0, y: 0, h: 220, shared: true, contentOffset: 88, labelHeight: 88,
      lanes: [early, current], nowLane: current,
    }],
    points: base.points.map((p) => ({ ...p, lane: "current" })),
    branches: [],
  };
};

test("shared-row lane labels align flush with the left rail and scale without CSS zoom (T-0857/D-0738, T-0864, T-0888)", async () => {
  const { roadmap, panel, scroll, tool } = await fixture({ layout: sharedLayout });
  const canvas = canvasOf(panel);
  // Shared rows render no fixed lane cards in the left rail; each lane segment
  // gets a sticky card instead, and only the NOW-relevant lane gets a NOW block.
  assert.equal(panel.find("graph-roadmap-lanes-inner").children.length, 0);
  const spans = panel.querySelectorAll(".rm-lane-span");
  assert.equal(spans.length, 2);
  assert.equal(panel.querySelectorAll(".rm-lane-card").length, 2);
  assert.equal(panel.querySelectorAll(".graph-roadmap-now").length, 1);
  assert.match(panel.find("graph-roadmap-now").text(), /now/);
  assert.doesNotMatch(panel.find("graph-roadmap-now").text(), /已完成/);
  // Both shared lanes share one row with cards aligned at left: 0px and width capped at lanesWidth - 1.
  const cards = panel.querySelectorAll(".rm-lane-card");
  const pins = panel.querySelectorAll(".rm-lane-pin");
  assert.equal(cards[0].getAttribute("data-lane-id"), "early");
  assert.equal(cards[1].getAttribute("data-lane-id"), "current");
  assert.equal(spans[0].style.width, "120px");
  assert.equal(spans[0].style.height, "88px");
  assert.equal(pins[0].style.left, "0px");
  assert.equal(pins[1].style.left, "0px");
  assert.equal(cards[0].style.width, "120px", "narrow segment keeps its own width");
  assert.equal(cards[1].style.width, "181px", "wide segment aligns to lanesWidth - 1");
  near(Number(canvas.dataset.scale), 1);

  for (let i = 0; i < 20; i++) tool("zoom-out").emit("click");
  near(scaleOf(canvas), 0.2);
  assert.equal(canvas.style.zoom, undefined);
  assert.equal(panel.find("graph-roadmap-lanes-inner").style.transform, "scale(0.2)");
  assert.equal(panel.find("graph-roadmap-stage").style.transform, "scale(0.2)");
  assert.equal(pins[0].style.left, "0px");
  assert.equal(pins[1].style.left, "0px");
  assert.equal(pins[0].style.width, `${120 * 0.2}px`);
  assert.equal(pins[1].style.width, `${181 * 0.2}px`);
  assert.equal(pins[0].style.height, `${88 * 0.2}px`);
  assert.equal(spans[0].style.left, `${40 * 0.2}px`);
  assert.equal(spans[0].style.width, `${120 * 0.2}px`);
  assert.equal(spans[0].style.height, `${88 * 0.2}px`);
  assert.equal(spans[1].style.left, `${220 * 0.2}px`);
  assert.equal(cards[0].style.transform, "scale(0.2)");
  assert.equal(cards[1].style.transform, "scale(0.2)");
  assert.equal(cards[0].style.width, "120px");
  assert.equal(cards[1].style.width, "181px");
  // Works at maximum zoom too.
  for (let i = 0; i < 30; i++) tool("zoom-in").emit("click");
  near(scaleOf(canvas), 2.5);
  assert.equal(pins[0].style.left, "0px");
  assert.equal(pins[1].style.left, "0px");
  assert.equal(pins[1].style.height, `${88 * 2.5}px`);
  assert.equal(cards[0].style.transform, "scale(2.5)");
  assert.equal(spans[1].style.left, `${220 * 2.5}px`);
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
  const zoom = canvas.dataset.scale;
  assert.ok(Number(zoom) > 1);
  scroll.scrollLeft = 120; scroll.scrollTop = 60;
  roadmap.setDocument(previewDoc);
  const previewCanvas = canvasOf(panel);
  assert.notEqual(previewCanvas, canvas, "canvas re-rendered for the preview document");
  assert.equal(previewCanvas.dataset.scale, zoom);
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
  const startZoom = scaleOf(tCanvas);
  t.scroll.emit("pointerdown", { pointerType: "touch", button: 0, pointerId: 21, clientX: 100, clientY: 100 });
  t.scroll.emit("pointerdown", { pointerType: "touch", button: 0, pointerId: 22, clientX: 200, clientY: 100 });
  t.scroll.emit("pointermove", { pointerType: "touch", button: 0, pointerId: 22, clientX: 300, clientY: 100 });
  assert.ok(scaleOf(tCanvas) > startZoom * 1.5, "pinch out zooms in");
  t.scroll.emit("pointerup", { pointerType: "touch", button: 0, pointerId: 21, clientX: 100, clientY: 100 });
  t.scroll.emit("pointerup", { pointerType: "touch", button: 0, pointerId: 22, clientX: 300, clientY: 100 });
  t.roadmap.destroy();
});

test("WebKit gesture pinch scales below 1 (zoom out) as well as above 1", async () => {
  const { roadmap, panel, scroll } = await fixture();
  const canvas = canvasOf(panel);
  const base = scaleOf(canvas);
  scroll.emit("gesturestart", { clientX: 200, clientY: 150 });
  scroll.emit("gesturechange", { scale: 1.5, clientX: 200, clientY: 150 });
  assert.ok(scaleOf(canvas) > base, "pinch out zooms in");
  scroll.emit("gesturechange", { scale: 0.7, clientX: 200, clientY: 150 });
  assert.ok(scaleOf(canvas) < base, "pinch in zooms out below the start scale");
  scroll.emit("gestureend", {});
  roadmap.destroy();
});

test("T-0878: identical setDocument skips rebuild; different doc and null preserve scale, scroll and at", async () => {
  const { roadmap, panel, scroll, flushRaf } = await fixture();
  const initialCanvas = canvasOf(panel);
  scroll.emit("wheel", { deltaY: -120, deltaX: 0, deltaMode: 0, clientX: 200, clientY: 150 });
  const zoom = initialCanvas.dataset.scale;
  assert.ok(Number(zoom) > 1);
  scroll.scrollLeft = 320; scroll.scrollTop = 140;
  scroll.emit("scroll");

  // Initial-load race: setDocument with a fresh clone of the already-rendered doc
  // must NOT rebuild the canvas or reset scrollLeft/scrollTop/at.
  roadmap.setDocument(structuredClone(sampleDoc));
  assert.equal(canvasOf(panel), initialCanvas, "same doc clone skips canvas rebuild");
  near(scroll.scrollLeft, 320);
  near(scroll.scrollTop, 140);

  // Repeated setDocument with another clone while override is active is also a no-op.
  roadmap.setDocument(structuredClone(sampleDoc));
  assert.equal(canvasOf(panel), initialCanvas, "repeated identical override skips rebuild");
  near(scroll.scrollLeft, 320);
  near(scroll.scrollTop, 140);

  // Switching to a different doc rebuilds the canvas (clearing scroll to 0 mid-render)
  // while preserving scale, scrollLeft, scrollTop and saved `at`.
  roadmap.setDocument(structuredClone(previewDoc));
  const previewCanvas = canvasOf(panel);
  assert.notEqual(previewCanvas, initialCanvas, "different doc rebuilds canvas");
  assert.equal(previewCanvas.dataset.scale, zoom);
  near(scroll.scrollLeft, 320);
  near(scroll.scrollTop, 140);

  // Returning to stored roadmap via setDocument(null) must NOT jump back to scrollWidth.
  roadmap.setDocument(null);
  await new Promise((resolve) => setTimeout(resolve, 0));
  const storedCanvas = canvasOf(panel);
  assert.notEqual(storedCanvas, previewCanvas, "returning to stored roadmap re-renders");
  assert.equal(storedCanvas.dataset.scale, zoom);
  near(scroll.scrollLeft, 320);
  near(scroll.scrollTop, 140);

  // Re-showing restores the preserved `at` (not clobbered to 0 by clear(scroll)).
  roadmap.show(true);
  flushRaf();
  near(scroll.scrollLeft, 320);
  near(scroll.scrollTop, 140);
  roadmap.destroy();
});

test("T-0878: active pointer pan defers background setDocument rebuild until pointerup", async () => {
  const { roadmap, panel, scroll } = await fixture();
  const beforeCanvas = canvasOf(panel);
  scroll.emit("wheel", { deltaY: -120, deltaX: 0, deltaMode: 0, clientX: 200, clientY: 150 });
  const zoom = beforeCanvas.dataset.scale;
  scroll.scrollLeft = 400; scroll.scrollTop = 200;
  scroll.emit("scroll");

  // Begin right-drag pan.
  scroll.emit("pointerdown", { pointerType: "mouse", button: 2, pointerId: 7, clientX: 100, clientY: 100 });
  scroll.emit("pointermove", { pointerType: "mouse", button: 2, pointerId: 7, clientX: 160, clientY: 130 });
  near(scroll.scrollLeft, 340);
  near(scroll.scrollTop, 170);

  // Background preview update arrives mid-drag: DOM must NOT be torn down yet.
  roadmap.setDocument(structuredClone(previewDoc));
  assert.equal(canvasOf(panel), beforeCanvas, "DOM rebuild deferred during active pan");
  near(scroll.scrollLeft, 340);
  near(scroll.scrollTop, 170);

  // Continue dragging further before releasing pointer.
  scroll.emit("pointermove", { pointerType: "mouse", button: 2, pointerId: 7, clientX: 220, clientY: 150 });
  near(scroll.scrollLeft, 280);
  near(scroll.scrollTop, 150);

  // Releasing pointer flushes the deferred render at the final panned coordinates.
  scroll.emit("pointerup", { pointerType: "mouse", button: 2, pointerId: 7, clientX: 220, clientY: 150 });
  const afterCanvas = canvasOf(panel);
  assert.notEqual(afterCanvas, beforeCanvas, "deferred rebuild runs after pointerup");
  assert.equal(afterCanvas.dataset.scale, zoom);
  assert.match(panel.find("graph-roadmap-head").text(), /Preview goal/);
  near(scroll.scrollLeft, 280);
  near(scroll.scrollTop, 150);
  roadmap.destroy();
});

test("sticky date header and top-left lane cap render aligned ticks, scale with zoom, and clean up on re-render/empty (T-0884)", async () => {
  const multiBandLayout = (doc) => {
    const base = fakeLayout(doc);
    const wide = doc?.goal === previewDoc.goal;
    return {
      ...base,
      width: wide ? 860 : 720,
      nowX: wide ? 610 : 470,
      bands: wide
        ? [
          { x: 0, from: "2026-11-01", to: "2026-11-05" },
          { x: 256, from: "2026-11-08", to: "2026-11-08" },
          { x: 384, from: "2026-12-01", to: "2026-12-10" },
        ]
        : [
          { x: 0, from: "2026-12-01", to: "2026-12-01" },
          { x: 128, from: "2026-12-03", to: "2026-12-09" },
        ],
    };
  };
  const { document, roadmap, panel, tool, roadmapModule } = await fixture({ layout: multiBandLayout });
  const plot = panel.find("graph-roadmap-plot");
  const lanes = panel.find("graph-roadmap-lanes");
  const dates = plot.find("graph-roadmap-dates");
  const datesInner = dates.find("graph-roadmap-dates-inner");
  const cap = lanes.find("graph-roadmap-lanes-cap");
  const svg = plot.querySelector("svg");

  // Sticky header sits inside .graph-roadmap-plot; top-left cap sits inside .graph-roadmap-lanes.
  assert.ok(dates && dates.parentNode === plot);
  assert.ok(datesInner && datesInner.parentNode === dates);
  assert.ok(cap && cap.parentNode === lanes);
  assert.ok(lanes.find("graph-roadmap-lanes-clip")?.find("graph-roadmap-lanes-inner"));
  assert.equal(datesInner.style.width, "720px");
  assert.equal(dates.style.height, "26px");
  assert.equal(cap.style.height, "26px");
  assert.equal(datesInner.style.transform, "");

  // SVG keeps vertical grid rules but no longer draws scrolling <text class="rm-date">.
  assert.equal(svg.querySelectorAll(".rm-date").length, 0);
  assert.equal(svg.querySelectorAll(".rm-rule").length, 3, "2 band rules + 1 now rule");
  assert.equal(svg.querySelectorAll(".rm-now-rule").length, 1);

  // Date ticks + Now/Next header match out.bands and out.nowX pixel-for-pixel.
  const ticks = datesInner.querySelectorAll(".rm-date-tick");
  assert.equal(ticks.length, 3);
  assert.equal(ticks[0].style.left, "0px");
  assert.equal(ticks[0].text(), "12-01");
  assert.equal(ticks[1].style.left, "128px");
  assert.equal(ticks[1].text(), "12-03 – 12-09");
  assert.equal(ticks[2].classList.contains("rm-date-now"), true);
  assert.equal(ticks[2].style.left, "470px");
  assert.equal(ticks[2].text(), "graph.roadmap.now_next");

  // Zoom scaling updates sticky header height, cap height, and inner transform together.
  for (let i = 0; i < 20; i++) tool("zoom-out").emit("click");
  near(scaleOf(canvasOf(panel)), 0.2);
  assert.equal(dates.style.height, `${26 * 0.2}px`);
  assert.equal(cap.style.height, `${26 * 0.2}px`);
  assert.equal(datesInner.style.transform, "scale(0.2)");

  for (let i = 0; i < 30; i++) tool("zoom-in").emit("click");
  near(scaleOf(canvasOf(panel)), 2.5);
  assert.equal(dates.style.height, `${26 * 2.5}px`);
  assert.equal(cap.style.height, `${26 * 2.5}px`);
  assert.equal(datesInner.style.transform, "scale(2.5)");

  // Re-rendering with a preview document replaces headers cleanly with no duplicates.
  roadmap.setDocument(previewDoc);
  assert.equal(panel.querySelectorAll(".graph-roadmap-dates").length, 1);
  assert.equal(panel.querySelectorAll(".graph-roadmap-lanes-cap").length, 1);
  const previewDates = panel.find("graph-roadmap-dates");
  const previewCap = panel.find("graph-roadmap-lanes-cap");
  const previewInner = previewDates.find("graph-roadmap-dates-inner");
  assert.equal(previewDates.style.height, `${26 * 2.5}px`);
  assert.equal(previewCap.style.height, `${26 * 2.5}px`);
  assert.equal(previewInner.style.transform, "scale(2.5)");
  assert.equal(previewInner.style.width, "860px");
  const previewTicks = previewInner.querySelectorAll(".rm-date-tick");
  assert.equal(previewTicks.length, 4);
  assert.equal(previewTicks[0].text(), "11-01 – 11-05");
  assert.equal(previewTicks[1].style.left, "256px");
  assert.equal(previewTicks[1].text(), "11-08");
  assert.equal(previewTicks[3].style.left, "610px");
  assert.equal(previewTicks[3].classList.contains("rm-date-now"), true);

  // Returning from preview restores the original single header cleanly.
  roadmap.setDocument(null);
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(panel.querySelectorAll(".graph-roadmap-dates").length, 1);
  assert.equal(panel.querySelectorAll(".graph-roadmap-lanes-cap").length, 1);

  // Main Graph -> Roadmap view (attachRoadmap) renders the same sticky header & cap.
  const host = document.createElement("div");
  document.body.appendChild(host);
  const attached = roadmapModule.namespace.attachRoadmap({
    host, layout: "roadmap", opts: { onSelect() {}, onError() {}, onOpenSettings() {}, roadmapScope: "" },
  });
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(host.querySelectorAll(".graph-roadmap-dates").length, 1);
  assert.equal(host.querySelectorAll(".graph-roadmap-lanes-cap").length, 1);
  attached.destroy();
  roadmap.destroy();

  // Empty roadmap renders no sticky headers or lane cap.
  const empty = await fixture({ initialDoc: null });
  assert.equal(empty.panel.querySelectorAll(".graph-roadmap-dates").length, 0);
  assert.equal(empty.panel.querySelectorAll(".graph-roadmap-lanes-cap").length, 0);
  assert.ok(empty.panel.find("graph-roadmap-empty"));
  empty.roadmap.destroy();
});

test("graph-roadmap.css keeps date bar and corner cap sticky with theme tokens and non-trapping lane overflow (T-0884)", async () => {
  const css = await readFile(new URL("../../ark_studio/web/css/graph-roadmap.css", import.meta.url), "utf8");
  const block = (selector) => {
    const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const match = css.match(new RegExp(`${escaped}\\s*\\{([^}]*)\\}`));
    assert.ok(match, `missing CSS rule for ${selector}`);
    return match[1];
  };
  const datesRule = block(".graph-roadmap-dates");
  assert.match(datesRule, /position:\s*sticky/);
  assert.match(datesRule, /top:\s*0/);
  assert.match(datesRule, /z-index:\s*5/);
  assert.match(datesRule, /background:\s*var\(--bg\)/);
  assert.match(datesRule, /border-bottom:\s*1px solid var\(--line\)/);
  assert.match(datesRule, /overflow:\s*hidden/);

  const capRule = block(".graph-roadmap-lanes-cap");
  assert.match(capRule, /position:\s*sticky/);
  assert.match(capRule, /top:\s*0/);
  assert.match(capRule, /z-index:\s*6/);
  assert.match(capRule, /background:\s*var\(--bg\)/);
  assert.match(capRule, /border-bottom:\s*1px solid var\(--line\)/);

  const lanesRule = block(".graph-roadmap-lanes");
  assert.doesNotMatch(lanesRule, /overflow:\s*hidden/, ".graph-roadmap-lanes must not trap sticky top cap");
  assert.match(block(".graph-roadmap-lanes-clip"), /overflow:\s*hidden/);

  const tickRule = block(".rm-date-tick");
  assert.match(tickRule, /border-left:\s*1px solid var\(--line\)/);
  const nowTickRule = block(".rm-date-tick.rm-date-now");
  assert.match(nowTickRule, /border-left:\s*1px dashed var\(--mute\)/);
});

test("proposal diff highlights added nodes/lanes in proposed view, removed in current view, and zero classes without diff (T-0886)", async () => {
  const multiLayout = (doc) => {
    const lanes = (doc?.lanes || []).map((lane, i) => ({
      id: lane.id, name: lane.name || lane.id, question: lane.question || "",
      color: i ? "#08f" : "#f00", y: i * 160, h: 160, now: "now", next: "next",
      last: { x: 400, y: i * 160 + 80 },
    }));
    const points = (doc?.points || []).map((pt, i) => ({
      id: pt.id, lane: pt.lane || lanes[0]?.id || "main", date: pt.date || "2026-12-01",
      kind: "ok", label: pt.label || pt.id, from: [], linked: [],
      x: 120 + i * 140, y: (pt.lane === lanes[1]?.id ? 240 : 80),
      lines: [pt.label || pt.id], color: "#f00", branch: 0,
    }));
    return {
      width: 600, height: Math.max(160, lanes.length * 160), nowX: 500,
      bands: [{ x: 0, from: "2026-12-01", to: "2026-12-01" }],
      lanes, points, branches: [], edges: [],
    };
  };
  const currentDoc = {
    goal: "Current roadmap",
    lanes: [{ id: "main", name: "Main" }, { id: "old_lane", name: "Old lane" }],
    points: [{ id: "p1", lane: "main", label: "Keep" }, { id: "p_removed", lane: "old_lane", label: "Removed step" }],
  };
  const proposedDoc = {
    goal: "Proposed roadmap",
    lanes: [{ id: "main", name: "Main" }, { id: "new_lane", name: "New lane" }],
    points: [{ id: "p1", lane: "main", label: "Keep" }, { id: "p_added", lane: "new_lane", label: "Added step" }],
  };
  const { roadmap, panel, scroll } = await fixture({ layout: multiLayout });

  // Normal view (without highlight) has zero diff classes or legend swatches.
  assert.equal(panel.querySelectorAll(".is-diff-added").length, 0);
  assert.equal(panel.querySelectorAll(".is-diff-removed").length, 0);
  assert.equal(panel.querySelectorAll(".rm-diff-bg").length, 0);
  assert.equal(panel.querySelectorAll(".rm-legend-diff").length, 0);

  // Zoom & scroll before switching to proposal views to verify viewport preservation.
  scroll.emit("wheel", { deltaY: -120, deltaX: 0, deltaMode: 0, clientX: 200, clientY: 150 });
  const savedScale = canvasOf(panel).dataset.scale;
  scroll.scrollLeft = 110; scroll.scrollTop = 45;

  // Proposed view: highlights ONLY added points and added lanes with is-diff-added.
  const addedHl = { addedPointIds: new Set(["p_added"]), addedLaneIds: new Set(["new_lane"]) };
  roadmap.setDocument(proposedDoc, { highlight: addedHl });
  const propCanvas = canvasOf(panel);
  assert.equal(propCanvas.dataset.scale, savedScale);
  near(scroll.scrollLeft, 110);
  near(scroll.scrollTop, 45);
  const propPoints = panel.querySelectorAll(".rm-point");
  const keepProp = propPoints.find((el) => el.dataset.id === "p1");
  const addedProp = propPoints.find((el) => el.dataset.id === "p_added");
  assert.equal(keepProp.classList.contains("is-diff-added"), false);
  assert.equal(keepProp.querySelectorAll(".rm-diff-bg").length, 0);
  assert.equal(addedProp.classList.contains("is-diff-added"), true);
  assert.equal(addedProp.classList.contains("is-diff-removed"), false);
  assert.equal(addedProp.querySelectorAll(".rm-diff-bg").length, 1);
  assert.equal(panel.querySelectorAll(".is-diff-removed").length, 0);
  const propRailCards = panel.find("graph-roadmap-lanes-inner").children;
  assert.equal(propRailCards[0].classList.contains("is-diff-added"), false);
  assert.equal(propRailCards[1].classList.contains("is-diff-added"), true);
  assert.equal(panel.querySelectorAll(".rm-lane.is-diff-added").length, 1);
  const propLegend = panel.querySelectorAll(".rm-legend-diff");
  assert.equal(propLegend.length, 1);
  assert.equal(propLegend[0].getAttribute("data-roadmap-diff-legend"), "added");
  // Clicking an added step surfaces the diff badge in the detail drawer.
  addedProp.emit("click");
  assert.equal(panel.find("rm-diff-badge").getAttribute("data-roadmap-diff-badge"), "added");

  // Re-sending the same document + equivalent highlight signature does not rebuild canvas.
  roadmap.setDocument(proposedDoc, { highlight: { addedPointIds: new Set(["p_added"]), addedLaneIds: new Set(["new_lane"]) } });
  assert.equal(canvasOf(panel), propCanvas, "identical doc + highlight signature skips redundant rebuild");

  // Switch to Current view: highlights ONLY removed points and removed lanes with is-diff-removed.
  roadmap.setDocument(currentDoc, { highlight: { removedPointIds: new Set(["p_removed"]), removedLaneIds: new Set(["old_lane"]) } });
  const curCanvas = canvasOf(panel);
  assert.equal(curCanvas.dataset.scale, savedScale);
  near(scroll.scrollLeft, 110);
  near(scroll.scrollTop, 45);
  const curPoints = panel.querySelectorAll(".rm-point");
  const keepCur = curPoints.find((el) => el.dataset.id === "p1");
  const removedCur = curPoints.find((el) => el.dataset.id === "p_removed");
  assert.equal(keepCur.classList.contains("is-diff-removed"), false);
  assert.equal(removedCur.classList.contains("is-diff-removed"), true);
  assert.equal(removedCur.classList.contains("is-diff-added"), false);
  assert.equal(removedCur.querySelectorAll(".rm-diff-bg").length, 1);
  assert.equal(panel.querySelectorAll(".is-diff-added").length, 0);
  const curRailCards = panel.find("graph-roadmap-lanes-inner").children;
  assert.equal(curRailCards[0].classList.contains("is-diff-removed"), false);
  assert.equal(curRailCards[1].classList.contains("is-diff-removed"), true);
  assert.equal(panel.querySelectorAll(".rm-lane.is-diff-removed").length, 1);
  const curLegend = panel.querySelectorAll(".rm-legend-diff");
  assert.equal(curLegend.length, 1);
  assert.equal(curLegend[0].getAttribute("data-roadmap-diff-legend"), "removed");
  removedCur.emit("click");
  assert.equal(panel.find("rm-diff-badge").getAttribute("data-roadmap-diff-badge"), "removed");

  // No-diff highlight (null) removes all diff classes and legend entries.
  roadmap.setDocument(currentDoc, { highlight: null });
  assert.equal(panel.querySelectorAll(".is-diff-added").length, 0);
  assert.equal(panel.querySelectorAll(".is-diff-removed").length, 0);
  assert.equal(panel.querySelectorAll(".rm-diff-bg").length, 0);
  assert.equal(panel.querySelectorAll(".rm-legend-diff").length, 0);

  // Shared-row lanes also receive diff classes on their sticky lane cards.
  roadmap.destroy();
  const shared = await fixture({ layout: sharedLayout });
  shared.roadmap.setDocument(proposedDoc, { highlight: { addedLaneIds: new Set(["current"]) } });
  const sharedCards = shared.panel.querySelectorAll(".rm-lane-card");
  assert.equal(sharedCards[0].classList.contains("is-diff-added"), false);
  assert.equal(sharedCards[1].classList.contains("is-diff-added"), true);
  shared.roadmap.setDocument(currentDoc, { highlight: { removedLaneIds: new Set(["early"]) } });
  const sharedCardsCur = shared.panel.querySelectorAll(".rm-lane-card");
  assert.equal(sharedCardsCur[0].classList.contains("is-diff-removed"), true);
  assert.equal(sharedCardsCur[1].classList.contains("is-diff-removed"), false);
  shared.roadmap.setDocument(null);
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(shared.panel.querySelectorAll(".is-diff-removed").length, 0);
  assert.equal(shared.panel.querySelectorAll(".is-diff-added").length, 0);
  shared.roadmap.destroy();
});

test("stalled unfinished lanes and side branches render badges, paused tails, and legend while active/completed ones do not", async () => {
  const stalledDoc = {
    goal: "Stalled rendering check",
    updated_at: "2026-12-22T00:00:00Z",
    lanes: [
      { id: "stalled-lane", name: "停滞主线", purpose: "很久没动了", now: "停滞", next: "重启" },
      {
        id: "active-lane", name: "推进主线", purpose: "主线活跃但含停滞支线", now: "推进中", next: "继续",
        branches: [
          { id: "stalled-br", name: "停滞支线", purpose: "未合流且超期" },
          { id: "active-br", name: "活跃支线", purpose: "近期刚更新" },
        ],
      },
      { id: "done-lane", name: "已合流旧线", purpose: "两个月前完成", now: "完成", next: "" },
    ],
    points: [
      { id: "d1", lane: "done-lane", date: "2026-10-01", kind: "start", label: "Old start", from: [], linked: [] },
      { id: "d2", lane: "done-lane", date: "2026-10-05", kind: "merge", label: "Old merge", from: ["d1"], linked: ["d1"] },
      { id: "s1", lane: "stalled-lane", date: "2026-10-02", kind: "start", label: "Stalled start", from: [], linked: [] },
      { id: "s2", lane: "stalled-lane", date: "2026-12-01", kind: "ok", label: "Stalled last", from: ["s1"], linked: ["s1"] },
      { id: "a1", lane: "active-lane", date: "2026-10-03", kind: "start", label: "Active start", from: [], linked: [] },
      { id: "sb1", lane: "active-lane", date: "2026-12-02", kind: "ok", label: "Stalled br", from: ["a1"], linked: ["a1"], branch_id: "stalled-br" },
      { id: "ab1", lane: "active-lane", date: "2026-12-18", kind: "ok", label: "Active br", from: ["a1"], linked: ["a1"], branch_id: "active-br" },
      { id: "a2", lane: "active-lane", date: "2026-12-20", kind: "ok", label: "Active last", from: ["a1"], linked: ["a1"] },
    ],
  };
  const { roadmap, panel } = await fixture({
    layout: () => roadmapModel.layoutRoadmap(stalledDoc),
  });
  // Left-rail stalled lane card has .is-stalled and .rm-stalled-badge; active/done do not.
  const railCards = panel.find("graph-roadmap-lanes-inner").children;
  const stalledCards = railCards.filter((el) => el.classList.contains("is-stalled"));
  assert.equal(stalledCards.length, 1);
  assert.match(stalledCards[0].text(), /停滞主线/);
  const laneBadge = stalledCards[0].querySelector(".rm-stalled-badge");
  assert.ok(laneBadge, "stalled lane shows .rm-stalled-badge");
  assert.equal(laneBadge.text(), "graph.roadmap.stalled_badge");
  assert.match(laneBadge.getAttribute("title"), /days=21/);
  assert.match(laneBadge.getAttribute("title"), /date=2026-12-01/);
  assert.equal(panel.querySelectorAll(".rm-stalled-badge").length, 1, "only the stalled unfinished lane gets a lane stalled badge");

  // SVG: stalled main tail & stalled branch tail have .is-stalled and .rm-stalled-bar;
  // active main lane keeps .rm-arrow and active branch keeps .rm-branch-tail-arrow.
  assert.equal(panel.querySelectorAll(".rm-edge.rm-main.is-stalled").length, 1);
  assert.equal(panel.querySelectorAll(".rm-edge.rm-branch-tail.is-stalled").length, 1);
  assert.equal(panel.querySelectorAll(".rm-stalled-bar").length, 2);
  assert.equal(panel.querySelectorAll(".rm-stalled-bar.is-branch").length, 1);
  assert.equal(panel.querySelectorAll(".rm-arrow").length, 1, "active non-stalled main lane keeps its arrow");
  assert.equal(panel.querySelectorAll(".rm-branch-tail-arrow").length, 1, "active non-stalled branch keeps its tail arrow");

  // Branch purpose badges: stalled branch gets .is-stalled + .rm-branch-state.is-stalled.
  const branchBadges = panel.querySelectorAll(".rm-branch-badge");
  const stalledBranchBadge = branchBadges.find((el) => el.getAttribute("data-branch-id") === "stalled-br");
  const activeBranchBadge = branchBadges.find((el) => el.getAttribute("data-branch-id") === "active-br");
  assert.ok(stalledBranchBadge.classList.contains("is-stalled"));
  assert.equal(stalledBranchBadge.querySelector(".rm-branch-state.is-stalled").text(), "graph.roadmap.stalled_badge");
  assert.equal(activeBranchBadge.classList.contains("is-stalled"), false);
  assert.equal(activeBranchBadge.querySelector(".rm-branch-state.is-active").text(), "graph.roadmap.branch_active");

  // Legend renders stalled entry when stalled lines exist.
  assert.ok(panel.querySelector(".rm-legend-stalled-item"), "legend shows stalled entry");
  assert.match(panel.find("graph-roadmap-legend").text(), /graph\.roadmap\.stalled_legend/);
  roadmap.destroy();

  // Baseline fixture without any stalled lane or branch omits the stalled legend and bars.
  const clean = await fixture();
  assert.equal(clean.panel.querySelector(".rm-legend-stalled-item"), null);
  assert.equal(clean.panel.querySelectorAll(".rm-stalled-badge").length, 0);
  assert.equal(clean.panel.querySelectorAll(".rm-stalled-bar").length, 0);
  clean.roadmap.destroy();
});

test("shared-row sticky lane card renders .rm-stalled-badge only for stalled unfinished lanes", async () => {
  const { roadmap, panel } = await fixture({
    layout: (doc) => {
      const out = sharedLayout(doc);
      out.lanes[0] = { ...out.lanes[0], active: false, stalled: false, stalledDays: 0, lastDate: "2026-10-01" };
      out.lanes[1] = { ...out.lanes[1], active: true, stalled: true, stalledDays: 19, lastDate: "2026-12-03" };
      out.laneRows[0].lanes = out.lanes;
      out.laneRows[0].nowLane = out.lanes[1];
      return out;
    },
  });
  const cards = panel.querySelectorAll(".rm-lane-card");
  assert.equal(cards.length, 2);
  assert.equal(cards[0].classList.contains("is-stalled"), false);
  assert.equal(cards[0].querySelector(".rm-stalled-badge"), null);
  assert.equal(cards[1].classList.contains("is-stalled"), true);
  const badge = cards[1].querySelector(".rm-stalled-badge");
  assert.ok(badge, "shared-row stalled lane card renders .rm-stalled-badge");
  assert.equal(badge.text(), "graph.roadmap.stalled_badge");
  assert.match(badge.getAttribute("title"), /days=19/);
  assert.match(badge.getAttribute("title"), /date=2026-12-03/);
  roadmap.destroy();
});

test("floating popover placement flips/clamps, wraps relation chip labels, and Escape closes popover before fullscreen (T-1022)", async () => {
  const { roadmap, panel, document, window, popoverModule } = await fixture({
    initialDoc: {
      goal: "Popover test",
      lanes: [{ id: "main", name: "Main", question: "q" }],
      points: [
        { id: "p1", lane: "main", date: "2026-12-01", kind: "start", label: "Very long predecessor step label that truncates", from: [], linked: [], units: [] },
        { id: "p2", lane: "main", date: "2026-12-05", kind: "ok", label: "Current node", note: "Detailed note", from: ["p1"], linked: ["p1"], units: [{ uid: "T-0001", title: "Linked task", found: true }] },
        { id: "p3", lane: "main", date: "2026-12-09", kind: "turn", label: "Follow-up step", from: ["p2"], linked: ["p2"], units: [] },
      ],
    },
    layout: (doc) => {
      const points = doc.points.map((p, i) => ({
        ...p, x: 100 + i * 160, y: 110, lines: [p.label], color: "#2563eb", displayKind: p.kind,
      }));
      return {
        width: 800, height: 240, nowX: 600,
        lanes: [{ id: "main", name: "Main", question: "q", y: 26, h: 180, color: "#2563eb", last: points.at(-1), active: true }],
        laneRows: [{ row: 0, y: 26, h: 180, shared: false, lanes: [{ id: "main", name: "Main", question: "q", y: 26, h: 180, color: "#2563eb" }], nowLane: null }],
        bands: [{ from: "2026-12-01", to: "2026-12-09", count: 3, x: 60 }],
        edges: [], points, branches: [], tails: [], stops: [],
      };
    },
  });

  // 1. Pure placement geometry: below, top flip, right/left flip, clamping, mobile sheet.
  const { computeRoadmapPopoverPos } = popoverModule.namespace;
  const container = { width: 1000, height: 600 };
  const pop = { width: 420, height: 220 };
  const below = computeRoadmapPopoverPos({ left: 260, top: 120, right: 380, bottom: 180 }, pop, container, { topInset: 60 });
  assert.equal(below.placement, "bottom");
  assert.equal(below.top, 190);
  const above = computeRoadmapPopoverPos({ left: 260, top: 430, right: 380, bottom: 490 }, pop, container, { topInset: 60 });
  assert.equal(above.placement, "top");
  assert.equal(above.top, 200);
  const clampedRight = computeRoadmapPopoverPos({ left: 860, top: 120, right: 980, bottom: 180 }, pop, container, { topInset: 60 });
  assert.ok(clampedRight.left + pop.width <= container.width - 12);
  const rightSide = computeRoadmapPopoverPos({ left: 100, top: 180, right: 220, bottom: 260 }, { width: 320, height: 240 }, { width: 900, height: 340 }, { topInset: 60 });
  assert.equal(rightSide.placement, "right");
  const leftSide = computeRoadmapPopoverPos({ left: 620, top: 180, right: 740, bottom: 260 }, { width: 320, height: 240 }, { width: 900, height: 340 }, { topInset: 60 });
  assert.equal(leftSide.placement, "left");
  const mobile = computeRoadmapPopoverPos({ left: 120, top: 200, right: 240, bottom: 260 }, pop, { width: 390, height: 700 }, { topInset: 60 });
  assert.equal(mobile.mode, "sheet");

  // 2. Popover DOM: floating dialog class, wrapped .rm-rel-label inside .rm-rel-chip, jump switches target.
  const detail = panel.find("graph-roadmap-detail");
  assert.ok(detail.classList.contains("rm-popover"));
  assert.equal(detail.getAttribute("role"), "dialog");
  const pts = panel.querySelectorAll(".rm-point");
  pts[1].emit("click");
  assert.equal(detail.classList.contains("hidden"), false);
  const relChips = detail.querySelectorAll(".rm-rel-chip");
  assert.equal(relChips.length, 2);
  for (const chip of relChips) {
    assert.ok(chip.querySelector(".rm-rel-dot"), "relation chip keeps dot element");
    assert.ok(chip.querySelector(".rm-rel-label"), "relation chip wraps label in .rm-rel-label to avoid left/right clipping");
  }
  relChips[0].emit("click");
  assert.match(detail.text(), /Very long predecessor step label/);

  // 3. Escape closes the popover without exiting CSS fallback fullscreen.
  document.fullscreenEnabled = false;
  await roadmap.toggleFullscreen();
  assert.equal(roadmap.isFullscreen(), true);
  assert.equal(detail.classList.contains("hidden"), false);
  document.emit("keydown", { key: "Escape" });
  assert.equal(detail.classList.contains("hidden"), true);
  assert.equal(roadmap.isFullscreen(), true, "first Escape closes popover only");
  document.emit("keydown", { key: "Escape" });
  assert.equal(roadmap.isFullscreen(), false, "second Escape exits fullscreen");

  // 4. Outside pointerdown, focusout leaving popover, window blur, and source-chip click all auto-dismiss.
  pts[1].emit("click");
  assert.equal(detail.classList.contains("hidden"), false);
  document.emit("pointerdown", { target: document.body });
  assert.equal(detail.classList.contains("hidden"), true);

  pts[1].emit("click");
  assert.equal(detail.classList.contains("hidden"), false);
  document.emit("focusout", { relatedTarget: document.body });
  assert.equal(detail.classList.contains("hidden"), true, "Tab/focus moving outside popover closes it");

  pts[1].emit("click");
  assert.equal(detail.classList.contains("hidden"), false);
  // Focusing another control inside the popover keeps it open.
  document.emit("focusout", { relatedTarget: detail.querySelector(".rm-popover-close") });
  assert.equal(detail.classList.contains("hidden"), false, "focus staying inside popover keeps it open");

  // Window blur auto-dismisses popover.
  window.emit("blur");
  assert.equal(detail.classList.contains("hidden"), true, "window blur closes popover");

  // Clicking a linked source unit chip closes popover after selection.
  pts[1].emit("click");
  const srcBtn = detail.querySelector(".rm-source-chip");
  assert.ok(srcBtn);
  srcBtn.emit("click");
  assert.equal(detail.classList.contains("hidden"), true, "source chip click closes popover");

  roadmap.destroy();
});
