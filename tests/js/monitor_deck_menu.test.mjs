// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

// DOM shim with context-menu, ResizeObserver, clipboard, and fetch support for T-0275 tests.
class FakeNode {
  constructor() {
    this.children = [];
    this.parentNode = null;
    this._connected = true;
  }
  get isConnected() { return this._connected; }
  contains(node) {
    if (node === this) return true;
    return this.children.some((c) => (c.contains ? c.contains(node) : c === node));
  }
}
class FakeText extends FakeNode {
  constructor(data) { super(); this.data = String(data); }
  get textContent() { return this.data; }
}
class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag).toUpperCase();
    this.className = "";
    this.dataset = {};
    this.attrs = {};
    this.style = { setProperty: (k, v) => { this.style[k] = String(v); } };
    this.listeners = new Map();
    this.clientWidth = 420;
    this.clientHeight = 136;
    this.classList = {
      add: (...cls) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) s.add(c);
        this.className = [...s].join(" ");
        this.attrs.class = this.className;
      },
      toggle: (c, force) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        if (force === undefined ? !s.has(c) : force) s.add(c);
        else s.delete(c);
        this.className = [...s].join(" ");
        this.attrs.class = this.className;
      },
    };
  }
  get firstChild() { return this.children[0] || null; }
  appendChild(child) {
    child.parentNode = this;
    this.children.push(child);
    return child;
  }
  removeChild(child) {
    const idx = this.children.indexOf(child);
    if (idx >= 0) {
      this.children.splice(idx, 1);
      child.parentNode = null;
    }
    return child;
  }
  remove() {
    this.parentNode?.removeChild?.(this);
  }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k === "class") this.className = String(v);
  }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const arr = this.listeners.get(type);
    if (!arr) return;
    const idx = arr.indexOf(fn);
    if (idx >= 0) arr.splice(idx, 1);
  }
  dispatch(type, evt = {}) {
    const event = {
      type,
      currentTarget: this,
      target: this,
      clientX: 40,
      clientY: 60,
      defaultPrevented: false,
      propagationStopped: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
      ...evt,
    };
    for (const fn of this.listeners.get(type) || []) fn(event);
    return event;
  }
  focus() {}
  getBoundingClientRect() { return { left: 0, top: 0, right: 200, bottom: 200, width: 200, height: 200 }; }
  querySelector(sel) {
    if (sel.includes("button")) {
      return this.findAll((el) => el.tagName === "BUTTON" && !el.attrs.disabled)[0] || null;
    }
    return null;
  }
  querySelectorAll(sel) {
    if (sel.includes("button")) return this.findAll((el) => el.tagName === "BUTTON");
    return [];
  }
  set textContent(v) { this.children = v ? [new FakeText(v)] : []; }
  get textContent() { return this.children.map((c) => c.textContent || "").join(""); }
  set innerHTML(v) { this.children = v ? [new FakeText(v)] : []; }
  hasClass(cls) { return this.className.split(/\s+/).includes(cls); }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) {
      if (c instanceof FakeElement) c.findAll(pred, out);
    }
    return out;
  }
}

const memStorage = new Map();
const resizeObservers = [];
const fetchCalls = [];
let promptAnswer = null;
const copiedTexts = [];

globalThis.Node = FakeNode;
globalThis.ResizeObserver = class FakeResizeObserver {
  constructor(cb) {
    this.cb = cb;
    this.targets = [];
    resizeObservers.push(this);
  }
  observe(el) { this.targets.push(el); }
  disconnect() { this.disconnected = true; }
  trigger(width, height) {
    this.cb([{ contentRect: { width, height } }]);
  }
};
globalThis.localStorage = {
  getItem: (k) => (memStorage.has(k) ? memStorage.get(k) : null),
  setItem: (k, v) => memStorage.set(k, String(v)),
  removeItem: (k) => memStorage.delete(k),
};
globalThis.sessionStorage = {
  getItem: () => null,
  setItem() {},
};
globalThis.performance = globalThis.performance || { now: () => Date.now() };
const bodyEl = new FakeElement("body");
const winListeners = new Map();
globalThis.window = {
  innerWidth: 1280,
  innerHeight: 800,
  location: { href: "http://127.0.0.1/", origin: "http://127.0.0.1", pathname: "/", search: "" },
  addEventListener(type, fn) {
    if (!winListeners.has(type)) winListeners.set(type, new Set());
    winListeners.get(type).add(fn);
  },
  removeEventListener(type, fn) {
    winListeners.get(type)?.delete(fn);
  },
  dispatchEvent(evt) {
    for (const fn of [...(winListeners.get(evt?.type) || [])]) fn(evt);
    return true;
  },
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  prompt: () => promptAnswer,
};
globalThis.location = globalThis.window.location;
Object.defineProperty(globalThis, "navigator", {
  configurable: true,
  value: {
    language: "en-US",
    clipboard: {
      writeText: async (text) => { copiedTexts.push(text); },
    },
  },
});
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  body: bodyEl,
  documentElement: new FakeElement("html"),
  fullscreenElement: null,
  activeElement: null,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
  getElementById: () => null,
  addEventListener() {},
  removeEventListener() {},
};
globalThis.fetch = async (url, opts) => {
  fetchCalls.push({ url, opts });
  return {
    ok: true,
    json: async () => ({ aliases: { "phone:1": "MasterYip Pixel" } }),
  };
};

const { runtimeCommandPanel, CURVE_SMOOTH_CHANGED } = await import("../../ark_studio/web/js/home-widgets.js");
const { closeContextMenu } = await import("../../ark_studio/web/js/context-menu.js");
const { setLang } = await import("../../ark_studio/web/js/i18n.js");
setLang("en");

function makePulse() {
  return {
    health: "healthy",
    agents: {
      running: 1,
      waiting: 0,
      errored: 0,
      total: 1,
      items: [{ id: "s_alpha", title: "Alpha Agent", state: "running", model: "claude-opus", provider: "claude", color_index: 0, tokens: 1200000 }],
      token_curve: { window_label: "1h", window_minutes: 60, bucket_min: 5 },
    },
    token_series: {
      window_label: "1h",
      window_minutes: 60,
      window_min: 60,
      bucket_min: 5,
      buckets: [0, 200000, 500000, 900000, 1200000, 600000, 300000, 100000, 0, 0, 0, 0].map((total) => ({ total, events: total > 0 ? 1 : 0 })),
      sessions: [{
        id: "s_alpha",
        title: "Alpha Agent",
        provider: "claude",
        model: "claude-opus",
        state: "running",
        tokens_1h: 3800000,
        color_index: 0,
        buckets: [0, 200000, 500000, 900000, 1200000, 600000, 300000, 100000, 0, 0, 0, 0],
      }],
    },
    gpu: {
      configured: true,
      enabled: true,
      running: 1,
      queued: 0,
      failed: 0,
      ours_gpus: 1,
      free_gpus: 2,
      total_gpus: 4,
      items: [{ id: "j1", name: "train-v1", status: "running", server_name: "gpu-busy", gpus: 1 }],
      servers: [
        {
          id: "gpu-busy",
          name: "gpu-busy",
          occupied_by_us: true,
          ours_gpus: 1,
          free_gpus: 0,
          total_gpus: 2,
          avg_util_pct: 88,
          avg_mem_pct: 72,
          slots: [
            { index: 0, state: "ours", free: false, ours: true, util_pct: 90, own_util_pct: 90, mem_pct: 75, own_mem_pct: 75 },
            { index: 1, state: "busy", free: false, ours: false, util_pct: 86, mem_pct: 69 },
          ],
        },
        {
          id: "gpu-free",
          name: "gpu-free",
          occupied_by_us: false,
          ours_gpus: 0,
          free_gpus: 2,
          total_gpus: 2,
          avg_util_pct: 2,
          avg_mem_pct: 3,
          slots: [
            { index: 0, state: "free", free: true, ours: false, util_pct: 2, mem_pct: 3 },
            { index: 1, state: "free", free: true, ours: false, util_pct: 2, mem_pct: 3 },
          ],
        },
      ],
    },
    devices: {
      online: 1,
      stale: 0,
      offline: 1,
      unknown: 0,
      workers: 0,
      total: 2,
      items: [
        { id: "phone:1", label: "Android phone", default_label: "Android phone", kind: "phone", state: "online" },
        { id: "phone:2", label: "Android phone", default_label: "Android phone", kind: "phone", state: "offline" },
      ],
    },
  };
}

test("Token Curve renders 1:1 true-pixel SVG (no preserveAspectRatio=none), gridlines, Y-units, X-ticks & ResizeObserver redraw", () => {
  memStorage.clear();
  resizeObservers.length = 0;
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ agents: "token-curve" }));
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: () => {},
  });

  const svg = root.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  assert.ok(svg, "expected SVG chart");
  assert.equal(svg.getAttribute("preserveAspectRatio"), null, "must NOT set preserveAspectRatio=none");
  assert.equal(svg.getAttribute("viewBox"), "0 0 320 136");
  assert.equal(svg.getAttribute("width"), "320");
  assert.equal(svg.getAttribute("height"), "136");

  // Y-axis ticks use tight adaptive scaling (T-0411): peak 1.2M -> scaleMax 1.2M -> 0, 600k, 1.2M
  const yLabels = svg.findAll((el) => el.hasClass("hw-axis-y")).map((el) => el.textContent);
  assert.deepEqual(yLabels, ["0", "600k", "1.2M"]);
  const xLabels = svg.findAll((el) => el.hasClass("hw-axis-x")).map((el) => el.textContent);
  assert.deepEqual(xLabels, ["-1h", "-30m", "now"]);
  assert.ok(svg.findAll((el) => el.hasClass("hw-grid-line")).length >= 3);

  // ResizeObserver recomputes 1:1 pixel canvas coordinates dynamically and expands to 5 X-axis ticks on wide desktop.
  assert.ok(resizeObservers.length >= 1);
  resizeObservers[resizeObservers.length - 1].trigger(520, 136);
  assert.equal(svg.getAttribute("viewBox"), "0 0 520 136");
  assert.equal(svg.getAttribute("width"), "520");
  const xLabelsWide = svg.findAll((el) => el.hasClass("hw-axis-x")).map((el) => el.textContent);
  assert.deepEqual(xLabelsWide, ["-1h", "-45m", "-30m", "-15m", "now"]);
});

test("Agent Activity context menu switches time range, toggles grid, and copies session ID", async () => {
  memStorage.clear();
  copiedTexts.length = 0;
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ agents: "token-curve" }));
  const refreshes = [];
  const toasts = [];
  const root = runtimeCommandPanel({
    S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} },
    toast: (msg) => toasts.push(msg),
  }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: (opts) => refreshes.push(opts),
  });

  const card = root.findAll((el) => el.hasClass("hw-agents-card"))[0];
  card.dispatch("contextmenu");
  const menu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  assert.ok(menu, "expected context menu on Agent Activity card");
  assert.equal(menu.findAll((el) => el.attrs["data-menu-id"] === "curve-window:15m").length, 0, "15m must be removed");
  for (const w of ["1h", "6h", "24h", "7d", "30d"]) {
    assert.ok(menu.findAll((el) => el.attrs["data-menu-id"] === `curve-window:${w}`)[0], `expected ${w} option`);
  }

  const win6h = menu.findAll((el) => el.attrs["data-menu-id"] === "curve-window:6h")[0];
  assert.ok(win6h, "expected 6h option");
  win6h.dispatch("click");
  assert.equal(memStorage.get("ark.home.curveWindow"), "6h");
  assert.deepEqual(refreshes, [{ window: "6h" }]);
  // Optimistic immediate UI update: X-axis ticks & button reflect 6h immediately.
  const xAfter6h = root.findAll((el) => el.hasClass("hw-axis-x")).map((el) => el.textContent);
  assert.deepEqual(xAfter6h, ["-6h", "-3h", "now"]);

  // Toggle grid OFF via context menu
  const card2 = root.findAll((el) => el.hasClass("hw-agents-card"))[0];
  card2.dispatch("contextmenu");
  const menu2 = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const gridBtn = menu2.findAll((el) => el.attrs["data-menu-id"] === "curve-grid-toggle")[0];
  assert.equal(gridBtn.getAttribute("aria-checked"), "true");
  gridBtn.dispatch("click");
  assert.equal(memStorage.get("ark.home.curveGrid"), "0");
  assert.equal(root.findAll((el) => el.hasClass("hw-axis-y")).length, 0);

  // Right-click on legend chip offers Copy session ID
  const chip = root.findAll((el) => el.hasClass("hw-legend-chip"))[0];
  chip.dispatch("contextmenu");
  const menu3 = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const copyBtn = menu3.findAll((el) => el.attrs["data-menu-id"] === "agent-copy-id")[0];
  assert.ok(copyBtn);
  copyBtn.dispatch("click");
  await Promise.resolve();
  assert.deepEqual(copiedTexts, ["s_alpha"]);
  closeContextMenu();
});

test("GPU Tasks context menu filters servers (free/running/all) and copies server status", async () => {
  memStorage.clear();
  copiedTexts.length = 0;
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ gpu: "gpu-slots" }));
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: () => {},
  });

  const gpuCard = root.findAll((el) => el.hasClass("hw-gpu-card"))[0];
  gpuCard.dispatch("contextmenu");
  const menu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const freeOnly = menu.findAll((el) => el.attrs["data-menu-id"] === "gpu-filter:free")[0];
  assert.ok(freeOnly);
  freeOnly.dispatch("click");
  assert.equal(memStorage.get("ark.home.gpuFilter"), "free");

  const srvBtns = root.findAll((el) => el.hasClass("hw-slot-server"));
  assert.equal(srvBtns.length, 1);
  assert.equal(srvBtns[0].dataset.serverName, "gpu-free");

  // Right-click GPU server copies server name
  srvBtns[0].dispatch("contextmenu");
  const srvMenu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const copySrv = srvMenu.findAll((el) => el.attrs["data-menu-id"] === "gpu-copy-server")[0];
  assert.ok(copySrv);
  copySrv.dispatch("click");
  await Promise.resolve();
  assert.deepEqual(copiedTexts, ["gpu-free"]);
  closeContextMenu();
});

test("Devices context menu renames device (local + server), restores default, and hides offline devices", async () => {
  memStorage.clear();
  fetchCalls.length = 0;
  promptAnswer = "MasterYip Pixel";
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: () => {},
  });

  // Initially 2 devices named "Android phone", no "Restore default name" item
  let rows = root.findAll((el) => el.hasClass("hw-dev-row"));
  assert.equal(rows.length, 2);
  rows[0].dispatch("contextmenu");
  let menu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  assert.equal(menu.findAll((el) => el.attrs["data-menu-id"] === "device-restore-name").length, 0);
  const renameBtn = menu.findAll((el) => el.attrs["data-menu-id"] === "device-rename")[0];
  assert.ok(renameBtn);
  renameBtn.dispatch("click");
  await new Promise((r) => setTimeout(r, 20));

  // Renamed immediately in DOM + localStorage + POST /api/me/device-aliases
  rows = root.findAll((el) => el.hasClass("hw-dev-row"));
  assert.equal(rows[0].findAll((el) => el.hasClass("hw-row-title"))[0].textContent, "MasterYip Pixel");
  assert.equal(JSON.parse(memStorage.get("ark.deviceAliases"))["phone:1"], "MasterYip Pixel");
  assert.ok(fetchCalls.some((c) => c.url.includes("/api/me/device-aliases") && c.opts?.method === "POST"));

  // Now right-clicking shows "Restore default name" and clicking reverts cleanly
  rows[0].dispatch("contextmenu");
  menu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const restoreBtn = menu.findAll((el) => el.attrs["data-menu-id"] === "device-restore-name")[0];
  assert.ok(restoreBtn, "expected restore default name option when aliased");
  restoreBtn.dispatch("click");
  await new Promise((r) => setTimeout(r, 20));
  rows = root.findAll((el) => el.hasClass("hw-dev-row"));
  assert.equal(rows[0].findAll((el) => el.hasClass("hw-row-title"))[0].textContent, "Android phone");

  // Right-click Devices card toggles "Hide stale / offline devices"
  const devCard = root.findAll((el) => el.hasClass("hw-devices-card"))[0];
  devCard.dispatch("contextmenu");
  menu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const hideBtn = menu.findAll((el) => el.attrs["data-menu-id"] === "devices-hide-offline")[0];
  assert.ok(hideBtn);
  hideBtn.dispatch("click");
  assert.equal(memStorage.get("ark.home.devicesHideOffline"), "1");
  assert.equal(root.findAll((el) => el.hasClass("hw-dev-row")).length, 1);
  closeContextMenu();
});

test("Token Curve time-range pill gives instant optimistic feedback, supports 30d, and shares persistence across projects", async () => {
  memStorage.clear();
  // Legacy 15m value in localStorage normalizes cleanly to 1h.
  memStorage.set("ark.home.curveWindow", "15m");
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ agents: "token-curve" }));
  memStorage.set("ark.homeWidgets:alice:p2", JSON.stringify({ agents: "token-curve" }));

  let resolveRefresh = null;
  const refreshes = [];
  const root1 = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: (opts) => {
      refreshes.push(opts);
      return new Promise((r) => { resolveRefresh = r; });
    },
  });

  const pill1 = root1.findAll((el) => el.hasClass("hw-curve-win-btn"))[0];
  assert.ok(pill1, "expected clickable time-range pill button");
  assert.equal(pill1.textContent, "(1h)");

  // Left-clicking the pill opens the time-range menu and selects 30d.
  pill1.dispatch("click");
  const menu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  assert.ok(menu, "expected time-range menu on pill click");
  const win30d = menu.findAll((el) => el.attrs["data-menu-id"] === "curve-window:30d")[0];
  assert.ok(win30d, "expected 30d option in pill menu");
  win30d.dispatch("click");

  assert.equal(memStorage.get("ark.home.curveWindow"), "30d");
  assert.deepEqual(refreshes, [{ window: "30d" }]);

  // Optimistic zero-latency loading feedback while request is in flight.
  const wrapLoading = root1.findAll((el) => el.hasClass("hw-chart-wrap"))[0];
  const pillLoading = root1.findAll((el) => el.hasClass("hw-curve-win-btn"))[0];
  assert.ok(wrapLoading.hasClass("is-loading"));
  assert.equal(pillLoading.textContent, "(30d)…");
  assert.deepEqual(root1.findAll((el) => el.hasClass("hw-axis-x")).map((el) => el.textContent), ["-30d", "-15d", "now"]);

  resolveRefresh();
  await Promise.resolve();
  await Promise.resolve();
  const wrapDone = root1.findAll((el) => el.hasClass("hw-chart-wrap"))[0];
  assert.ok(!wrapDone.hasClass("is-loading"));
  assert.equal(root1.findAll((el) => el.hasClass("hw-curve-win-btn"))[0].textContent, "(30d)");

  // Switching to project p2 preserves the shared 30d curve window automatically!
  const root2 = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p2" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p2",
    layout: "monitors",
    onRefreshPulse: () => {},
  });
  assert.equal(root2.findAll((el) => el.hasClass("hw-agents-card"))[0].dataset.curveWindow, "30d");
  assert.deepEqual(root2.findAll((el) => el.hasClass("hw-axis-x")).map((el) => el.textContent), ["-30d", "-15d", "now"]);
  closeContextMenu();
});

test("T-0335 Agent Activity context menu toggles smooth curve, persists, updates SVG paths, and syncs sibling panels", () => {
  memStorage.clear();
  winListeners.clear();
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ agents: "token-curve" }));
  memStorage.set("ark.homeWidgets:alice:myboard:p1", JSON.stringify({ agents: "token-curve" }));

  const homeRoot = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: () => {},
  });
  const boardRoot = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    compact: true,
    layout: "monitors",
    onRefreshPulse: () => {},
  });
  const detachedRoot = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: () => {},
  });
  detachedRoot._connected = false;

  const getWrap = (r) => r.findAll((el) => el.hasClass("hw-chart-wrap"))[0];
  const getLineD = (r) => r.findAll((el) => el.hasClass("hw-curve-line") && el.hasClass("is-session"))[0]?.getAttribute("d") || "";

  // Defaults to smooth=true ("1") with cubic Bezier C commands.
  assert.equal(getWrap(homeRoot).dataset.curveSmooth, "1");
  assert.equal(getWrap(boardRoot).dataset.curveSmooth, "1");
  assert.match(getLineD(homeRoot), /C\d/, "expected smooth cubic Bezier C path by default");
  assert.match(getLineD(boardRoot), /C\d/, "expected sibling panel smooth by default");

  // Right-click menu places curve-smooth-toggle immediately after curve-grid-toggle with checked=true.
  const card = homeRoot.findAll((el) => el.hasClass("hw-agents-card"))[0];
  card.dispatch("contextmenu");
  const menu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const menuIds = menu.findAll((el) => Boolean(el.attrs["data-menu-id"])).map((el) => el.attrs["data-menu-id"]);
  const gridIdx = menuIds.indexOf("curve-grid-toggle");
  const smoothIdx = menuIds.indexOf("curve-smooth-toggle");
  assert.ok(gridIdx >= 0 && smoothIdx === gridIdx + 1, `expected curve-smooth-toggle right after curve-grid-toggle: ${menuIds.join(",")}`);
  const smoothBtn = menu.findAll((el) => el.attrs["data-menu-id"] === "curve-smooth-toggle")[0];
  assert.equal(smoothBtn.getAttribute("aria-checked"), "true");

  // Listen for CURVE_SMOOTH_CHANGED event payload.
  const events = [];
  const spy = (e) => events.push(e.detail);
  window.addEventListener(CURVE_SMOOTH_CHANGED, spy);
  const beforeListeners = winListeners.get(CURVE_SMOOTH_CHANGED)?.size || 0;

  // Summary-only panel (showMonitors === false) must not register a CURVE_SMOOTH_CHANGED listener.
  const countBeforeSummary = winListeners.get(CURVE_SMOOTH_CHANGED)?.size || 0;
  runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "summary",
    onRefreshPulse: () => {},
  });
  assert.equal(winListeners.get(CURVE_SMOOTH_CHANGED)?.size || 0, countBeforeSummary, "summary panel must not attach smooth listener");

  // Toggle OFF -> persists "0", updates Home + sibling MyBoard, switches C -> pure L polyline, detaches disconnected panel.
  smoothBtn.dispatch("click");
  assert.equal(memStorage.get("ark.home.curveSmooth"), "0");
  assert.deepEqual(events, [{ smooth: false }]);
  assert.equal(getWrap(homeRoot).dataset.curveSmooth, "0");
  assert.equal(getWrap(boardRoot).dataset.curveSmooth, "0");
  assert.ok(!getLineD(homeRoot).includes("C") && getLineD(homeRoot).includes("L"), `expected linear L polyline, got ${getLineD(homeRoot)}`);
  assert.ok(!getLineD(boardRoot).includes("C") && getLineD(boardRoot).includes("L"), `expected sibling linear L polyline, got ${getLineD(boardRoot)}`);
  assert.equal(getWrap(detachedRoot).dataset.curveSmooth, "1", "detached panel must not repaint");
  assert.equal(winListeners.get(CURVE_SMOOTH_CHANGED)?.size, beforeListeners - 1, "detached panel listener must be removed");

  // Post-toggle hover still drives crosshair & tooltip cleanly on linear polyline.
  const svgAfterToggle = homeRoot.findAll((el) => String(el.tagName || el.tag || "").toLowerCase() === "svg" && el.findAll((c) => c.hasClass("hw-curve-crosshair")).length > 0)[0];
  svgAfterToggle.dispatch("pointermove", { pointerType: "mouse", clientX: 160, clientY: 40 });
  const tipAfterToggle = homeRoot.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];
  assert.ok(tipAfterToggle?.hasClass("is-visible"), "tooltip must stay active after toggling smooth=false");

  // Re-opening menu shows aria-checked="false"; clicking restores smooth=true across both panels.
  homeRoot.findAll((el) => el.hasClass("hw-agents-card"))[0].dispatch("contextmenu");
  const menu2 = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const smoothBtn2 = menu2.findAll((el) => el.attrs["data-menu-id"] === "curve-smooth-toggle")[0];
  assert.equal(smoothBtn2.getAttribute("aria-checked"), "false");
  smoothBtn2.dispatch("click");
  assert.equal(memStorage.get("ark.home.curveSmooth"), "1");
  assert.equal(getWrap(homeRoot).dataset.curveSmooth, "1");
  assert.equal(getWrap(boardRoot).dataset.curveSmooth, "1");
  assert.match(getLineD(homeRoot), /C\d/);
  assert.match(getLineD(boardRoot), /C\d/);

  // Mobile deck menu also wires curve-smooth-toggle cleanly.
  const mobileRoot = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: makePulse(),
    projectId: "p1",
    layout: "monitors",
    mobileDeck: true,
    onRefreshPulse: () => {},
  });
  const mobCard = mobileRoot.findAll((el) => el.hasClass("hw-agents-card"))[0];
  mobCard.dispatch("contextmenu");
  const mobMenu = bodyEl.findAll((el) => el.hasClass("graph-menu"))[0];
  const mobSmoothBtn = mobMenu.findAll((el) => el.attrs["data-menu-id"] === "curve-smooth-toggle")[0];
  assert.ok(mobSmoothBtn, "mobile deck context menu must include curve-smooth-toggle");
  mobSmoothBtn.dispatch("click");
  assert.equal(getWrap(mobileRoot).dataset.curveSmooth, "0");

  window.removeEventListener(CURVE_SMOOTH_CHANGED, spy);
  closeContextMenu();
});
