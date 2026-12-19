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
