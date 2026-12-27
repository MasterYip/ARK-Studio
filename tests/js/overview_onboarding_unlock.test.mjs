// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

// Lightweight DOM & browser-global harness so real overview.js +
// onboarding-walkthrough.js + simple-home.js execute directly in Node ESM.
const noop = () => {};

class FakeNode {
  constructor() {
    this.childNodes = [];
    this.parentNode = null;
  }
  get parentElement() { return this.parentNode instanceof FakeElement ? this.parentNode : null; }
  get children() { return this.childNodes.filter((c) => c instanceof FakeElement); }
  get firstChild() { return this.childNodes[0] || null; }
  get firstElementChild() { return this.children[0] || null; }
  get isConnected() {
    let cur = this;
    while (cur) {
      if (cur === docBody || cur === docEl) return true;
      cur = cur.parentNode;
    }
    return false;
  }
  appendChild(child) {
    if (!child) return child;
    if (child instanceof FakeFragment) {
      for (const c of [...child.childNodes]) this.appendChild(c);
      return child;
    }
    if (child.parentNode) child.parentNode.removeChild(child);
    child.parentNode = this;
    this.childNodes.push(child);
    return child;
  }
  removeChild(child) {
    const idx = this.childNodes.indexOf(child);
    if (idx >= 0) {
      this.childNodes.splice(idx, 1);
      child.parentNode = null;
    }
    return child;
  }
  replaceChild(nextChild, oldChild) {
    const idx = this.childNodes.indexOf(oldChild);
    if (idx === -1) return this.appendChild(nextChild);
    if (nextChild.parentNode) nextChild.parentNode.removeChild(nextChild);
    oldChild.parentNode = null;
    nextChild.parentNode = this;
    this.childNodes[idx] = nextChild;
    return oldChild;
  }
  insertBefore(nextChild, refChild) {
    const idx = refChild ? this.childNodes.indexOf(refChild) : -1;
    if (idx === -1) return this.appendChild(nextChild);
    if (nextChild.parentNode) nextChild.parentNode.removeChild(nextChild);
    nextChild.parentNode = this;
    this.childNodes.splice(idx, 0, nextChild);
    return nextChild;
  }
  append(...items) {
    for (const item of items) {
      if (item === null || item === undefined || item === false) continue;
      this.appendChild(item instanceof FakeNode ? item : new FakeText(String(item)));
    }
  }
  replaceChildren(...items) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    this.append(...items);
  }
  remove() {
    if (this.parentNode) this.parentNode.removeChild(this);
  }
  contains(node) {
    let cur = node;
    while (cur) {
      if (cur === this) return true;
      cur = cur.parentNode;
    }
    return false;
  }
  get textContent() { return this.childNodes.map((c) => c.textContent).join(""); }
  set textContent(value) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    if (value !== "" && value !== null && value !== undefined) this.appendChild(new FakeText(String(value)));
  }
}

class FakeText extends FakeNode {
  constructor(text) {
    super();
    this.data = String(text);
  }
  get textContent() { return this.data; }
  set textContent(v) { this.data = String(v); }
}

class FakeFragment extends FakeNode {}

class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag).toUpperCase();
    this.attrs = {};
    this.dataset = {};
    this.hidden = false;
    this.disabled = false;
    this.value = "";
    this.innerHTML = "";
    this.style = { setProperty: noop, removeProperty: noop };
    this.listeners = new Map();
    this.classList = {
      add: (...cls) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) set.add(c);
        this.className = [...set].join(" ");
      },
      remove: (...cls) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) set.delete(c);
        this.className = [...set].join(" ");
      },
      contains: (c) => this.className.split(/\s+/).includes(c),
      toggle: (c, force) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean));
        if (force === undefined ? !set.has(c) : Boolean(force)) set.add(c);
        else set.delete(c);
        this.className = [...set].join(" ");
      },
    };
  }
  get className() { return this.attrs.class || ""; }
  set className(v) { this.attrs.class = String(v); }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[camel] = String(v);
    }
  }
  getAttribute(k) { return Object.hasOwn(this.attrs, k) ? this.attrs[k] : null; }
  hasAttribute(k) { return Object.hasOwn(this.attrs, k); }
  removeAttribute(k) {
    delete this.attrs[k];
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      delete this.dataset[camel];
    }
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type);
    if (!list) return;
    this.listeners.set(type, list.filter((f) => f !== fn));
  }
  focus() {}
  blur() {}
  scrollIntoView() {}
  getBoundingClientRect() { return { top: 0, left: 0, right: 400, bottom: 200, width: 400, height: 200 }; }
  getContext() { return null; }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  querySelectorAll(selector) {
    const out = [];
    const attrEq = /^\[([a-z0-9-]+)(?:=["']?([^"'\]]*)["']?)?\]$/i.exec(selector.trim());
    const classSel = /^\.([a-z0-9_-]+)$/i.exec(selector.trim());
    const walk = (node) => {
      for (const child of node.childNodes || []) {
        if (child instanceof FakeElement) {
          if (attrEq) {
            const [, attr, val] = attrEq;
            if (Object.hasOwn(child.attrs, attr) && (val === undefined || child.attrs[attr] === val)) out.push(child);
          } else if (classSel) {
            if (child.classList.contains(classSel[1])) out.push(child);
          }
          walk(child);
        }
      }
    };
    walk(this);
    return out;
  }
  click() {
    const ev = { currentTarget: this, target: this, preventDefault: noop, stopPropagation: noop };
    if (typeof this.onclick === "function") this.onclick(ev);
    for (const fn of this.listeners.get("click") || []) fn(ev);
  }
}

function makeStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    clear: () => { map.clear(); },
  };
}

const docEl = new FakeElement("html");
const docBody = new FakeElement("body");
const docHead = new FakeElement("head");
const storage = makeStorage();

globalThis.Node = FakeNode;
globalThis.HTMLElement = FakeElement;
globalThis.CustomEvent = class CustomEvent {
  constructor(type, init = {}) {
    this.type = type;
    this.detail = init.detail;
  }
};
globalThis.localStorage = storage;
globalThis.sessionStorage = makeStorage();
globalThis.location = { origin: "http://127.0.0.1", href: "http://127.0.0.1/", pathname: "/", search: "", hash: "" };
globalThis.getComputedStyle = () => ({ getPropertyValue: () => "" });
globalThis.addEventListener = noop;
globalThis.removeEventListener = noop;
globalThis.matchMedia = () => ({ matches: false, addEventListener: noop, removeEventListener: noop });
globalThis.requestAnimationFrame = () => 0;
globalThis.cancelAnimationFrame = noop;
globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
globalThis.IntersectionObserver = class { observe() {} unobserve() {} disconnect() {} };
globalThis.fetch = async () => ({
  ok: true,
  status: 200,
  headers: new Headers({ "content-type": "application/json" }),
  json: async () => ({}),
  text: async () => "{}",
});
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  documentElement: docEl,
  body: docBody,
  head: docHead,
  hidden: false,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
  createDocumentFragment: () => new FakeFragment(),
  addEventListener: noop,
  removeEventListener: noop,
  querySelector: (sel) => docBody.querySelector(sel),
  querySelectorAll: (sel) => docBody.querySelectorAll(sel),
};
globalThis.window = {
  addEventListener: noop,
  removeEventListener: noop,
  dispatchEvent: noop,
  matchMedia: globalThis.matchMedia,
  innerWidth: 1280,
  innerHeight: 800,
  location: globalThis.location,
  localStorage: globalThis.localStorage,
  devicePixelRatio: 1,
  getComputedStyle: globalThis.getComputedStyle,
  requestAnimationFrame: globalThis.requestAnimationFrame,
};

const { renderOverview } = await import("../../ark_studio/web/js/views/overview.js");
const { readOnboardingRecord, saveOnboardingRecord } = await import("../../ark_studio/web/js/onboarding-flow-model.js");
const { setUiMode } = await import("../../ark_studio/web/js/ui-mode.js");

function resetEnv(user) {
  storage.clear();
  storage.setItem("ark.lang", "en");
  setUiMode("simple", user, storage);
  docEl.dataset = {};
  docBody.replaceChildren();
}

function makeCtx(user, { setupState = { state: "confirmed" } } = {}) {
  const guidanceStarts = [];
  let topbarRenders = 0;
  let sessionSidebarOpens = 0;
  const project = { id: "proj-1", name: "Test Research", demo: false };
  const ctx = {
    S: {
      session: { user },
      project,
      projects: [project],
      stats: { total: 0, by_type: {}, by_status: {} },
      needsYou: [],
      units: [],
      overview: { kpis: {}, days: [], agents: {} },
      _onboardingArkStatus: { ready: true, mode: "local" },
      _onboardingSetupState: setupState,
    },
    guidance: {
      start: (opts) => { guidanceStarts.push(opts); },
    },
    renderTopbar: () => { topbarRenders += 1; },
    openSessionSidebar: () => { sessionSidebarOpens += 1; },
    refresh: noop,
    navigate: noop,
    navigateWorkspace: noop,
  };
  return {
    ctx,
    guidanceStarts,
    getTopbarRenders: () => topbarRenders,
    getSessionSidebarOpens: () => sessionSidebarOpens,
  };
}

function captureTimers(fn) {
  const origSetTimeout = globalThis.setTimeout;
  const origClearTimeout = globalThis.clearTimeout;
  const origSetInterval = globalThis.setInterval;
  const origClearInterval = globalThis.clearInterval;
  const timeouts = [];
  let nextId = 1;
  globalThis.setTimeout = (cb, ms = 0, ...args) => {
    const entry = { id: nextId++, cb, ms, args, cancelled: false };
    timeouts.push(entry);
    return entry.id;
  };
  globalThis.clearTimeout = (id) => {
    const entry = timeouts.find((t) => t.id === id);
    if (entry) entry.cancelled = true;
  };
  globalThis.setInterval = () => nextId++;
  globalThis.clearInterval = noop;
  try {
    fn();
    return timeouts;
  } finally {
    globalThis.setTimeout = origSetTimeout;
    globalThis.clearTimeout = origClearTimeout;
    globalThis.setInterval = origSetInterval;
    globalThis.clearInterval = origClearInterval;
  }
}

function flushTimeouts(timeouts) {
  for (const entry of timeouts) {
    if (!entry.cancelled && typeof entry.cb === "function") entry.cb(...entry.args);
  }
}

test("Case A: renderOverview with flow.locked=false && flow.tourPending=true clears tourPending and launches tour once without ReferenceError", () => {
  const user = "alice";
  resetEnv(user);
  saveOnboardingRecord(storage, user, {
    completedAt: "2026-12-16T08:00:00.000Z",
    tourPending: true,
  });

  const host = new FakeElement("main");
  docBody.appendChild(host);
  const { ctx, guidanceStarts } = makeCtx(user);

  const timers = captureTimers(() => {
    assert.doesNotThrow(() => renderOverview(host, ctx));
  });

  assert.equal(host.querySelector("[data-onboarding-walkthrough]"), null, "Simple Home should render instead of walkthrough");
  assert.ok(host.childNodes.length > 0, "Simple Home content should be mounted in host");
  assert.equal(readOnboardingRecord(storage, user).tourPending, false, "tourPending must be cleared immediately");
  assert.equal(guidanceStarts.length, 0, "tour start should be deferred via setTimeout");

  flushTimeouts(timers);
  assert.deepEqual(guidanceStarts, [{ restart: true }], "ctx.guidance.start({ restart: true }) must be invoked exactly once");
});

test("Case B: completing Phase 1 walkthrough via onUnlock({ startTour: true }) clears tourPending before re-render and starts Phase 2 tour exactly once", () => {
  const user = "bob";
  resetEnv(user);

  const host = new FakeElement("main");
  docBody.appendChild(host);
  const { ctx, guidanceStarts, getTopbarRenders } = makeCtx(user, { setupState: { state: "confirmed" } });

  captureTimers(() => renderOverview(host, ctx));
  assert.ok(host.querySelector("[data-onboarding-walkthrough='1']"), "walkthrough should mount while locked");
  assert.equal(docEl.dataset.onboardingLock, "1");

  const finishBtn = host.querySelector("[data-wt-finish='1']");
  assert.ok(finishBtn, "Step 4 finish button should be rendered");

  const unlockTimers = captureTimers(() => {
    assert.doesNotThrow(() => finishBtn.click());
  });

  assert.equal(docEl.dataset.onboardingLock, undefined, "onboarding lock attribute must be cleared on unlock");
  assert.equal(host.querySelector("[data-onboarding-walkthrough]"), null, "walkthrough must be replaced by Simple Home");
  assert.ok(host.childNodes.length > 0, "Simple Home must mount after unlock");
  assert.equal(readOnboardingRecord(storage, user).tourPending, false, "tourPending must be cleared before re-rendering overview");
  assert.ok(getTopbarRenders() >= 1, "topbar must re-render on unlock");

  flushTimeouts(unlockTimers);
  assert.deepEqual(guidanceStarts, [{ restart: true }], "Phase 2 tour must start exactly once (never double-launched)");
});

test("Case B2: skipping Phase 1 walkthrough via [data-wt-skip-all] unlocks Simple Home and starts Phase 2 tour exactly once", () => {
  const user = "dave";
  resetEnv(user);

  const host = new FakeElement("main");
  docBody.appendChild(host);
  const { ctx, guidanceStarts } = makeCtx(user, { setupState: { state: "unset" } });

  captureTimers(() => renderOverview(host, ctx));
  const skipAllBtn = host.querySelector("[data-wt-skip-all='1']");
  assert.ok(skipAllBtn, "Step 3 skip-all button should be rendered");

  const unlockTimers = captureTimers(() => {
    assert.doesNotThrow(() => skipAllBtn.click());
  });

  assert.equal(docEl.dataset.onboardingLock, undefined);
  assert.equal(host.querySelector("[data-onboarding-walkthrough]"), null);
  assert.equal(readOnboardingRecord(storage, user).tourPending, false);

  flushTimeouts(unlockTimers);
  assert.deepEqual(guidanceStarts, [{ restart: true }]);
});

test("Case C: completing Phase 1 walkthrough with startTour=false unlocks Simple Home and does NOT start tour", () => {
  const user = "carol";
  resetEnv(user);

  const host = new FakeElement("main");
  docBody.appendChild(host);
  const { ctx, guidanceStarts, getSessionSidebarOpens } = makeCtx(user, { setupState: { state: "confirmed" } });

  captureTimers(() => renderOverview(host, ctx));
  const openSessionBtn = host.querySelector("[data-wt-open-session='1']");
  assert.ok(openSessionBtn, "Step 4 open-session button (startTour: false) should be rendered");

  const unlockTimers = captureTimers(() => {
    assert.doesNotThrow(() => openSessionBtn.click());
  });

  assert.equal(docEl.dataset.onboardingLock, undefined);
  assert.equal(host.querySelector("[data-onboarding-walkthrough]"), null);
  assert.ok(host.childNodes.length > 0, "Simple Home must mount after unlock");
  assert.equal(readOnboardingRecord(storage, user).tourPending, false);

  flushTimeouts(unlockTimers);
  assert.equal(guidanceStarts.length, 0, "ctx.guidance.start must NOT be called when startTour is false");
  assert.equal(getSessionSidebarOpens(), 1, "openSession action should still run");
});

function resetFullEnv(user) {
  storage.clear();
  storage.setItem("ark.lang", "en");
  setUiMode("full", user, storage);
  docEl.dataset = {};
  docBody.replaceChildren();
}

function directHomeBlocks(el, key = "homeBlock") {
  return (el?.children || []).map((child) => child.dataset?.[key]).filter(Boolean);
}

function findWithDataset(el, pred, out = []) {
  if (el?.dataset && pred(el)) out.push(el);
  for (const child of el?.children || []) findWithDataset(child, pred, out);
  return out;
}

function streamFetchLog(urls) {
  const previous = globalThis.fetch;
  globalThis.fetch = async (url) => {
    urls.push(String(url));
    return {
      ok: true,
      status: 200,
      headers: new Headers({ "content-type": "application/json" }),
      json: async () => ({}),
      text: async () => "{}",
    };
  };
  return () => { globalThis.fetch = previous; };
}

function homeWidgetOrder(page) {
  const upper = findWithDataset(page, (el) => el.dataset.homeBoardGrid === "upper")[0];
  const feed = findWithDataset(page, (el) => el.dataset.homeWidget === "feed")[0];
  const lower = findWithDataset(page, (el) => el.dataset.homeBoardGrid === "lower")[0];
  return [
    ...(upper?.children || []).filter((el) => el?.dataset?.homeWidget).map((el) => el.dataset.homeWidget),
    ...(feed ? ["feed"] : []),
    ...(lower?.children || []).filter((el) => el?.dataset?.homeWidget).map((el) => el.dataset.homeWidget),
  ];
}

function homeWidget(page, id) {
  return findWithDataset(page, (el) => el.dataset.homeWidget === id)[0] || null;
}

test("T-0865/T-0873: default Full Home renders the lines feed board with three-column monitors, no cost budget or request, quota kept", () => {
  const user = "erin";
  resetFullEnv(user);
  const host = new FakeElement("main");
  docBody.appendChild(host);
  const { ctx } = makeCtx(user);
  const urls = [];
  const restoreFetch = streamFetchLog(urls);
  try {
    assert.doesNotThrow(() => renderOverview(host, ctx));
  } finally {
    restoreFetch();
  }
  const page = host.querySelector(".ov-page");
  assert.ok(page, "Full Home page mounted");
  const board = findWithDataset(page, (el) => el.dataset.homeBoard === "1")[0];
  assert.ok(board, "free-form widget board mounted");
  assert.equal(board.dataset.homeBoardLayoutVersion, "2");
  const feedRegion = host.querySelector("[data-sf-feed-region]");
  assert.ok(feedRegion, "Full feed mounted");
  assert.equal(feedRegion.dataset.sfLayout, "lines", "default Full Feed layout is lines");
  assert.equal(host.querySelector("[data-cost-budget-widget]"), null, "cost budget widget is not built by default");
  assert.equal(homeWidget(page, "cost_budget"), null, "hidden cost budget card is not built");
  assert.ok(host.querySelector("[data-quota-health-widget]"), "quota health strip stays");
  assert.ok(homeWidget(page, "quota_health"), "quota health card mounted");
  assert.equal(urls.some((url) => url.includes("/api/cost/summary")), false, "no /api/cost/summary request");
  // Every visible default widget has a board card; hidden cost_budget and the
  // legacy monitors container do not.
  for (const id of ["hero", "pulse", "agents", "gpu", "devices", "quota_health", "feed", "pipeline", "team", "due", "research", "support", "activity"]) {
    assert.ok(homeWidget(page, id), `missing widget ${id}`);
  }
  assert.equal(homeWidget(page, "monitors"), null);
  // Three-column monitor deck placement (12 columns).
  const agents = homeWidget(page, "agents");
  const gpu = homeWidget(page, "gpu");
  const devices = homeWidget(page, "devices");
  assert.deepEqual([agents.dataset.widgetX, gpu.dataset.widgetX, devices.dataset.widgetX], ["0", "4", "8"]);
  assert.deepEqual([agents.dataset.widgetY, gpu.dataset.widgetY, devices.dataset.widgetY], ["7", "7", "7"]);
  assert.deepEqual([agents.dataset.widgetW, gpu.dataset.widgetW, devices.dataset.widgetW], ["4", "4", "4"]);
  // Feed band is always an exclusive 12-column single-column row (D-0749).
  assert.equal(homeWidget(page, "feed").dataset.widgetW, "12");
  assert.equal(homeWidget(page, "feed").dataset.widgetY, "18");
  // DOM order follows the board's y/x reading order for narrow fallback.
  const order = homeWidgetOrder(page);
  assert.ok(order.indexOf("hero") < order.indexOf("pulse"));
  assert.ok(order.indexOf("pulse") < order.indexOf("agents"));
  assert.ok(order.indexOf("agents") < order.indexOf("feed"));
  assert.ok(order.indexOf("feed") < order.indexOf("due"));
  // The hero has the Customize Home entry wired to the board edit mode.
  const customize = findWithDataset(page, (el) => el.dataset.homeLayoutOpen === "1");
  assert.equal(customize.length, 1);
  const toolbar = findWithDataset(page, (el) => el.dataset.homeBoardToolbar === "1")[0];
  assert.equal(toolbar.hidden, true);
  customize[0].click();
  assert.equal(board.classList.contains("is-editing"), true, "Customize Home enters edit mode");
  assert.equal(toolbar.hidden, false);
  assert.equal(findWithDataset(page, (el) => el.dataset.homeBoardGrid === "upper")[0].classList.contains("is-editing"), true);
  customize[0].click();
  assert.equal(board.classList.contains("is-editing"), false, "Customize Home toggles edit mode off");
  assert.equal(toolbar.hidden, true);
});

test("T-0865/T-0873: hidden blocks are skipped at build time and v1 order/visibility migrates in Full Home", () => {
  const user = "frank";
  resetFullEnv(user);
  const layout = {
    v: 1,
    order: ["feed", "starter", "checklist", "activity", "research", "hero", "pulse"],
    hidden: ["cost_budget", "quota_health", "agents", "gpu", "devices", "support", "due", "pipeline", "team"],
    feed: { simple: "reading", full: "lines" },
  };
  storage.setItem("ark.homeLayout.v1", JSON.stringify(layout));
  const host = new FakeElement("main");
  docBody.appendChild(host);
  const { ctx } = makeCtx(user);
  const urls = [];
  const restoreFetch = streamFetchLog(urls);
  try {
    assert.doesNotThrow(() => renderOverview(host, ctx));
  } finally {
    restoreFetch();
  }
  const page = host.querySelector(".ov-page");
  assert.ok(page);
  assert.equal(host.querySelector("[data-cost-budget-widget]"), null);
  assert.equal(host.querySelector("[data-quota-health-widget]"), null, "hidden quota health is not built");
  assert.equal(host.querySelector(".ov-due"), null, "hidden due panel is not built");
  assert.equal(host.querySelector("[data-support-card]"), null, "hidden support card is not built");
  for (const id of ["agents", "gpu", "devices", "quota_health", "cost_budget", "support", "due", "pipeline", "team"]) {
    assert.equal(homeWidget(page, id), null, `hidden widget ${id} is not built`);
  }
  // Hidden blocks skipped their data requests too.
  assert.equal(urls.some((url) => url.includes("/api/cost/summary")), false);
  assert.equal(urls.some((url) => url.includes("/api/project/support")), false, "hidden support skips the support request");
  // Visible widgets are built, and the migrated v1 order packs feed first.
  const order = homeWidgetOrder(page);
  for (const id of ["feed", "hero", "pulse", "activity", "research"]) assert.ok(order.includes(id), `missing ${id}`);
  assert.equal(order[0], "feed");
  assert.ok(order.indexOf("feed") < order.indexOf("starter"));
  assert.ok(order.indexOf("activity") < order.indexOf("research"));
  assert.ok(order.indexOf("research") < order.indexOf("hero"));
  // The feed is never hidden.
  assert.ok(homeWidget(page, "feed"));
});

test("T-0865/T-0873: the Settings Home layout panel mounts presets and all 16 v2 widgets (feed fixed, cost hidden by default)", async () => {
  resetFullEnv("gina");
  const { homeLayoutPanel } = await import("../../ark_studio/web/js/home-layout-ui.js");
  const { ctx } = makeCtx("gina");
  const panel = homeLayoutPanel(ctx);
  assert.ok(panel);
  const presets = findWithDataset(panel, (el) => Boolean(el.dataset.homeLayoutPreset));
  assert.equal(presets.length, 3);
  assert.ok(findWithDataset(panel, (el) => el.dataset.homeLayoutPreset === "original").length === 1);
  const rows = findWithDataset(panel, (el) => Boolean(el.dataset.homeLayoutWidget));
  assert.equal(rows.length, 16, "every Home section is a placeable widget");
  const toggles = findWithDataset(panel, (el) => Boolean(el.dataset.homeLayoutToggle));
  assert.equal(toggles.length, 16);
  const feedToggle = findWithDataset(panel, (el) => el.dataset.homeLayoutToggle === "feed")[0];
  assert.equal(feedToggle.checked, true);
  assert.equal(feedToggle.disabled, true, "feed cannot be hidden");
  const costToggle = findWithDataset(panel, (el) => el.dataset.homeLayoutToggle === "cost_budget")[0];
  assert.ok(!costToggle.checked, "cost budget hidden by default");
  const quotaToggle = findWithDataset(panel, (el) => el.dataset.homeLayoutToggle === "quota_health")[0];
  assert.equal(quotaToggle.checked, true, "quota health shown by default");
  // The editor shows the spatial zones (Above feed / Below feed) and points to the free board edit mode.
  assert.match(panel.textContent, /Above feed/);
  assert.match(panel.textContent, /Below feed/);
  assert.match(panel.textContent, /Customize on Home/);
});
