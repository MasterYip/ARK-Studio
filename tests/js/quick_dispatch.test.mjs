// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/quick_dispatch.test.mjs
// T-0912: Quick Dispatch UI controller, atomic handoff, branch tag re-query,
// menu item, inspector button, and topbar quick-dispatch button.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const web = new URL("../../ark_studio/web/js/", import.meta.url);

function makeDom() {
  class FakeClassList {
    constructor(el) { this.el = el; this.set = new Set(); }
    _syncFrom(str) { this.set = new Set(String(str || "").split(/\s+/).filter(Boolean)); }
    add(...names) { for (const n of names) if (n) this.set.add(n); this.el._className = [...this.set].join(" "); }
    remove(...names) { for (const n of names) this.set.delete(n); this.el._className = [...this.set].join(" "); }
    toggle(name, force) {
      const next = force === undefined ? !this.set.has(name) : Boolean(force);
      if (next) this.set.add(name); else this.set.delete(name);
      this.el._className = [...this.set].join(" ");
      return next;
    }
    contains(name) { return this.set.has(name); }
  }

  class FakeNode {
    constructor(tag) {
      this.tag = tag;
      this.parentNode = null;
      this.children = [];
      this.attrs = {};
      this.style = {};
      this.dataset = {};
      this.listeners = new Map();
      this.classList = new FakeClassList(this);
      this._className = "";
      this.textContent = "";
      this.value = "";
      this.disabled = false;
      this.hidden = false;
    }
    get className() { return this._className; }
    set className(v) { this._className = String(v || ""); this.classList._syncFrom(this._className); }
    get firstChild() { return this.children[0] || null; }
    appendChild(child) {
      if (child == null) return child;
      child.parentNode = this;
      this.children.push(child);
      return child;
    }
    removeChild(child) {
      const idx = this.children.indexOf(child);
      if (idx >= 0) { this.children.splice(idx, 1); child.parentNode = null; }
      return child;
    }
    setAttribute(k, v) { this.attrs[k] = String(v); if (k === "hidden") this.hidden = true; }
    getAttribute(k) { return this.attrs[k] ?? null; }
    addEventListener(type, fn) {
      if (!this.listeners.has(type)) this.listeners.set(type, []);
      this.listeners.get(type).push(fn);
    }
    removeEventListener(type, fn) {
      const list = this.listeners.get(type);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    }
    dispatchEvent(event) {
      event.target = event.target || this;
      for (const fn of [...(this.listeners.get(event.type) || [])]) fn(event);
      return !event.defaultPrevented;
    }
    click() { this.dispatchEvent({ type: "click" }); }
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
    querySelectorAll(sel) {
      const out = [];
      const match = (el) => {
        const attr = sel.match(/^\[([^=\]]+)(?:="([^"]*)")?\]$/);
        if (attr) return attr[2] === undefined ? attr[1] in el.attrs : el.attrs[attr[1]] === attr[2];
        if (sel.startsWith(".")) return el.classList.contains(sel.slice(1));
        return el.tag === sel;
      };
      const visit = (node) => {
        for (const child of node.children) {
          if (child instanceof FakeNode) {
            if (match(child)) out.push(child);
            visit(child);
          }
        }
      };
      visit(this);
      return out;
    }
  }

  const events = [];
  const document = {
    createElement: (tag) => new FakeNode(tag),
    createTextNode: (text) => { const n = new FakeNode("#text"); n.textContent = String(text); return n; },
  };
  const window = {
    dispatchEvent(evt) { events.push(evt); return true; },
  };
  return { FakeNode, document, window, events };
}

async function loadQuickDispatch() {
  const dom = makeDom();
  const calls = { handoffs: [], handoff: [], createUnit: [] };
  let handoffsImpl = async () => ({ sessions: [] });
  let handoffImpl = async (body) => ({
    unit: { uid: "I-0912", title: body.create?.title || "Idea", type: body.create?.type || "idea" },
    handoff: { uid: "I-0912", session: body.session, session_title: "UI Worker", status: body.mode === "queue" ? "queued" : "sent" },
  });
  let createUnitImpl = async (payload) => ({ unit: { uid: "I-0999", title: payload.title, type: payload.type } });
  let apiMode = "full";

  const context = vm.createContext({
    console,
    document: dom.document,
    window: dom.window,
    Node: dom.FakeNode,
    CustomEvent: class CustomEvent {
      constructor(type, init) { this.type = type; this.detail = init?.detail; this.cancelable = Boolean(init?.cancelable); }
    },
    setTimeout: (fn) => { fn(); return 1; },
    clearTimeout() {},
    __api: {
      get taskHandoffs() {
        return apiMode === "no_handoff" ? undefined : (params) => { calls.handoffs.push(params); return handoffsImpl(params); };
      },
      get taskHandoff() {
        return apiMode === "no_handoff" ? undefined : (body) => { calls.handoff.push(body); return handoffImpl(body); };
      },
      createUnit: (payload) => { calls.createUnit.push(payload); return createUnitImpl(payload); },
    },
  });

  const STUBS = {
    "./i18n.js": `export const t = (k, p) => p ? \`\${k}:\${JSON.stringify(p)}\` : k; export const getLang = () => "en"; export const locale = () => "en-US"; export const typeLabel = (id) => id;`,
    "./icons.js": `export const icon = (name) => { const el = document.createElement("svg"); el.setAttribute("data-icon", name); return el; };`,
    "./api.js": `export const api = __api;`,
    "./dark-soft.js": `export const displayColor = (c) => c;`,
    "./graph-core.js": `export const TYPE_COLORS = {}; export const typeColor = () => "#888";`,
  };

  const cache = new Map();
  async function load(spec) {
    if (cache.has(spec)) return cache.get(spec);
    const source = STUBS[spec] ?? await readFile(new URL(spec.replace(/^\.\//, ""), web), "utf8");
    const mod = new vm.SourceTextModule(source, { identifier: spec, context });
    cache.set(spec, mod);
    await mod.link((child) => load(child));
    return mod;
  }

  const root = await load("./quick-dispatch.js");
  await root.evaluate();

  return {
    ns: root.namespace,
    dom,
    calls,
    setHandoffs: (fn) => { handoffsImpl = fn; },
    setHandoff: (fn) => { handoffImpl = fn; },
    setCreateUnit: (fn) => { createUnitImpl = fn; },
    setApiMode: (m) => { apiMode = m; },
    reset() {
      calls.handoffs.length = 0;
      calls.handoff.length = 0;
      calls.createUnit.length = 0;
      dom.events.length = 0;
      apiMode = "full";
    },
  };
}

const env = await loadQuickDispatch();
const {
  QUICK_CREATE_TYPES,
  quickCreatePlaceholder,
  mountQuickTypeBar,
  mountCreateDispatch,
  dispatchMenuItem,
  inspectorDispatchBtn,
  quickDispatchTopBtn,
} = env.ns;
const flush = () => new Promise((r) => setTimeout(r, 0));
const same = (actual, expected, msg) => assert.deepEqual(JSON.parse(JSON.stringify(actual)), expected, msg);

function makeInputs() {
  const typeSel = env.dom.document.createElement("select");
  typeSel.value = "idea";
  const tagsInput = env.dom.document.createElement("input");
  const titleInput = env.dom.document.createElement("input");
  const bodyInput = env.dom.document.createElement("textarea");
  const startBtn = env.dom.document.createElement("button");
  startBtn.appendChild(env.dom.document.createElement("svg"));
  startBtn.appendChild(env.dom.document.createTextNode("create.create_and_start_session"));
  return { typeSel, tagsInput, titleInput, bodyInput, startBtn };
}

test("mountCreateDispatch auto-selects suggested running session, toggles mode, and dispatches atomically", async () => {
  env.reset();
  env.setHandoffs(async () => ({
    sessions: [
      { id: "s_run1", title: "UI Worker", platform: "claude", status: "running", active: true, match: "line", suggested: true },
      { id: "s_stop1", title: "Resting", platform: "codex", status: "stopped", active: false, resumable: true },
    ],
  }));
  const toasts = [];
  const navs = [];
  let refreshed = 0;
  const ctx = {
    S: { project: { id: "p1", demo: false } },
    toast: (msg, kind, opts) => toasts.push({ msg, kind, opts }),
    refresh: async () => { refreshed += 1; },
    navigateWorkspace: (ws, sub) => navs.push([ws, sub]),
  };
  const inputs = makeInputs();
  const ctrl = mountCreateDispatch({ ctx, ...inputs });
  ctrl.sync(true);
  await flush();

  assert.equal(env.calls.handoffs.length, 1);
  assert.equal(env.calls.handoffs[0].include_stopped, 1);
  same(ctrl.getTarget(), { kind: "session", id: "s_run1" });
  assert.equal(ctrl.getMode(), "queue");
  assert.equal(ctrl.el.querySelector('[data-qd-mode-row="1"]').hidden, false);
  assert.equal(inputs.startBtn.children[1].textContent, "dispatch.create_and_send");

  // Switch to Send now
  ctrl.el.querySelector('[data-qd-mode="now"]').click();
  assert.equal(ctrl.getMode(), "now");

  let closed = false;
  const res = await ctrl.dispatch({
    createPayload: { type: "idea", title: "Fast cache", body: "Use S3-FIFO" },
    onCreated: () => { closed = true; },
    fallbackLaunch: () => { throw new Error("should not open launch dialog"); },
  });
  assert.equal(closed, true);
  assert.equal(res.handled, true);
  assert.equal(res.uid, "I-0912");
  assert.equal(refreshed, 1);
  assert.equal(env.calls.createUnit.length, 0);
  assert.equal(env.calls.handoff.length, 1);
  assert.equal(env.calls.handoff[0].session, "s_run1");
  assert.equal(env.calls.handoff[0].mode, "now");
  assert.equal(env.calls.handoff[0].create.title, "Fast cache");

  // Clicking toast action reveals the session
  assert.equal(toasts[0].opts.action.label, "tasks.handoff.open");
  toasts[0].opts.action.onClick();
  assert.equal(env.dom.events[0].type, "ark:open-agent-conversation");
  assert.equal(env.dom.events[0].detail.id, "s_run1");
  assert.deepEqual(navs, [["execute", "sessions"]]);
});

test("mountCreateDispatch handles resumable session, branch tag re-query, new, and save-only", async () => {
  env.reset();
  env.setHandoffs(async () => ({
    sessions: [
      { id: "s_stop1", title: "Resting", platform: "codex", status: "stopped", active: false, resumable: true, suggested: true },
    ],
  }));
  const opened = [];
  const quickStarted = [];
  const ctx = {
    S: { project: { id: "p1", demo: false } },
    toast: () => {},
    refresh: async () => {},
    openUnit: (uid) => opened.push(uid),
    startQuickSession: async (u) => quickStarted.push(u),
  };
  const inputs = makeInputs();
  const ctrl = mountCreateDispatch({ ctx, ...inputs });
  ctrl.sync(true);
  await flush();

  // Stopped session hides mode toggle and omits mode from POST body
  assert.equal(ctrl.el.querySelector('[data-qd-mode-row="1"]').hidden, true);
  await ctrl.dispatch({ createPayload: { type: "idea", title: "Wake up" } });
  assert.equal(env.calls.handoff[0].session, "s_stop1");
  assert.equal("mode" in env.calls.handoff[0], false);

  // Branch tag edit triggers re-query with branch tag
  inputs.tagsInput.value = "topic:x, branch:ui";
  inputs.tagsInput.dispatchEvent({ type: "input" });
  await flush();
  assert.equal(env.calls.handoffs[env.calls.handoffs.length - 1].tags, "branch:ui");

  // Picking "new" uses ctx.startQuickSession
  const sel = ctrl.el.querySelector('[data-qd-target="1"]');
  sel.value = "new";
  sel.dispatchEvent({ type: "change" });
  await ctrl.dispatch({ createPayload: { type: "idea", title: "Quick new", body: "Body" } });
  assert.equal(quickStarted.length, 1);
  assert.equal(quickStarted[0].uid, "I-0999");

  // Picking "none" saves only and opens unit
  sel.value = "none";
  sel.dispatchEvent({ type: "change" });
  await ctrl.dispatch({ createPayload: { type: "idea", title: "Just save" } });
  assert.deepEqual(opened, ["I-0999"]);
});

test("mountCreateDispatch degrades cleanly when api.taskHandoffs is missing", async () => {
  env.reset();
  env.setApiMode("no_handoff");
  const launched = [];
  const ctx = { S: { project: { id: "p1" } }, toast: () => {}, refresh: async () => {} };
  const inputs = makeInputs();
  const ctrl = mountCreateDispatch({ ctx, ...inputs });
  ctrl.sync(true);
  await flush();
  same(ctrl.getTarget(), { kind: "new_dialog" });
  await ctrl.dispatch({
    createPayload: { type: "idea", title: "Fallback" },
    fallbackLaunch: (u) => launched.push(u),
  });
  assert.equal(launched.length, 1);
  assert.equal(launched[0].uid, "I-0999");
});

test("dispatchMenuItem, inspectorDispatchBtn, and quickDispatchTopBtn enforce permissions and types", () => {
  const dispatched = [];
  const created = [];
  const ctx = {
    S: { project: { id: "p1", demo: false }, units: [{ uid: "I-0010", type: "idea", status: "open", title: "Idea" }] },
    readOnly: false,
    dispatchTaskSession: (u, a) => dispatched.push([u, a]),
    openCreate: (opts) => created.push(opts),
  };

  // Menu item works for typed units and UID-inferred partial rows
  const item = dispatchMenuItem(ctx, { uid: "I-0010", title: "Idea" });
  assert.ok(item);
  assert.equal(item.id, "quick-dispatch");
  assert.equal(item.label, "dispatch.menu_item");
  item.onClick();
  assert.equal(dispatched[0][0].uid, "I-0010");
  assert.ok(dispatchMenuItem(ctx, { uid: "Q-0002", title: "Question" }));
  // Active / review / live-owner units switch overflow menu item to reassign label (D-0786 Option A)
  const reassignItem = dispatchMenuItem(ctx, { uid: "T-0936", type: "task", status: "active", owner_session_alive: true });
  assert.ok(reassignItem);
  assert.equal(reassignItem.label, "dispatch.reassign_menu_item");
  const reviewItem = dispatchMenuItem(ctx, { uid: "T-0937", type: "task", status: "review" });
  assert.ok(reviewItem);
  assert.equal(reviewItem.label, "dispatch.reassign_menu_item");
  // Terminal statuses hide menu item completely
  assert.equal(dispatchMenuItem(ctx, { uid: "T-0009", type: "task", status: "done" }), null);
  assert.equal(dispatchMenuItem(ctx, { uid: "T-0010", type: "task", status: "abandoned" }), null);
  assert.equal(dispatchMenuItem(ctx, { uid: "N-0001", type: "note", status: "open" }), null);
  assert.equal(dispatchMenuItem(ctx, { uid: "I-0003", type: "idea", status: "archived" }), null);
  assert.equal(dispatchMenuItem({ ...ctx, readOnly: true }, { uid: "I-0010", type: "idea" }), null);
  assert.equal(dispatchMenuItem({ ...ctx, S: { project: { id: "ark-demo", demo: true } } }, { uid: "I-0010", type: "idea" }), null);

  // Inspector top-bar dispatch button: shown only for unclaimed inbox/open/blocked units
  const btn = inspectorDispatchBtn(ctx, { uid: "I-0010", type: "idea", status: "open" }, false);
  assert.ok(btn);
  assert.equal(btn.getAttribute("data-inspector-dispatch"), "1");
  btn.click();
  assert.equal(dispatched.length, 2);
  assert.equal(inspectorDispatchBtn(ctx, { uid: "T-0936", type: "task", status: "active" }, false), null);
  assert.equal(inspectorDispatchBtn(ctx, { uid: "T-0937", type: "task", status: "review" }, false), null);
  assert.equal(inspectorDispatchBtn(ctx, { uid: "T-0938", type: "task", status: "open", owner_session_alive: true }, false), null);
  assert.equal(inspectorDispatchBtn(ctx, { uid: "T-0939", type: "task", status: "done" }, false), null);
  assert.equal(inspectorDispatchBtn(ctx, { uid: "I-0010", type: "idea", status: "open" }, true), null);
  assert.equal(inspectorDispatchBtn(ctx, { uid: "N-0001", type: "note", status: "open" }, false), null);

  // Topbar quick-dispatch button
  const topBtn = quickDispatchTopBtn(ctx, { compact: true });
  assert.ok(topBtn);
  assert.equal(topBtn.getAttribute("data-quick-dispatch-btn"), "1");
  topBtn.click();
  same(created, [{ type: "idea", quick: true }]);
  assert.equal(quickDispatchTopBtn({ ...ctx, readOnly: true }), null);
  assert.equal(quickDispatchTopBtn({ ...ctx, S: { project: { id: "demo", demo: true } } }), null);
});

test("T-0961: mountQuickTypeBar, quickCreatePlaceholder, and mountCreateDispatch type-change session refresh", async () => {
  same(QUICK_CREATE_TYPES, ["idea", "task", "question"]);
  assert.equal(quickCreatePlaceholder("idea"), "create.quick_placeholder");
  assert.equal(quickCreatePlaceholder("task"), "create.quick_placeholder_task");
  assert.equal(quickCreatePlaceholder("question"), "create.quick_placeholder_question");
  assert.equal(quickCreatePlaceholder("claim"), "common.title");
  assert.equal(quickCreatePlaceholder("note"), "common.title");

  env.reset();
  env.setHandoffs(async (params) => {
    if (params.type === "task") {
      return { sessions: [{ id: "s_task", title: "Task Worker", platform: "claude", status: "running", active: true, suggested: true }] };
    }
    if (params.type === "question") {
      return { sessions: [{ id: "s_q", title: "Researcher", platform: "codex", status: "running", active: true, suggested: true }] };
    }
    return { sessions: [{ id: "s_idea", title: "Idea Worker", platform: "claude", status: "running", active: true, suggested: true }] };
  });
  const ctx = { S: { project: { id: "p1", demo: false } }, toast: () => {}, refresh: async () => {} };
  const inputs = makeInputs();
  const picked = [];
  const bar = mountQuickTypeBar({ typeSel: inputs.typeSel, initialType: "idea", onSelect: (t) => picked.push(t) });
  assert.equal(bar.el.getAttribute("data-quick-type-bar"), "1");
  assert.equal(bar.buttons.get("idea").classList.contains("is-active"), true);
  assert.equal(bar.buttons.get("idea").getAttribute("aria-pressed"), "true");

  const ctrl = mountCreateDispatch({ ctx, ...inputs });
  ctrl.sync(true);
  await flush();
  assert.equal(env.calls.handoffs.length, 1);
  assert.equal(env.calls.handoffs[0].type, "idea");
  same(ctrl.getTarget(), { kind: "session", id: "s_idea" });

  // Clicking "task" pill updates typeSel, dispatches change, and refreshes recommended session
  bar.buttons.get("task").click();
  await flush();
  assert.equal(inputs.typeSel.value, "task");
  assert.deepEqual(picked, ["task"]);
  assert.equal(env.calls.handoffs.length, 2);
  assert.equal(env.calls.handoffs[1].type, "task");
  same(ctrl.getTarget(), { kind: "session", id: "s_task" });

  // Once user manually picks a target, switching type refreshes sessions while respecting userPicked
  const sel = ctrl.el.querySelector('[data-qd-target="1"]');
  sel.value = "new";
  sel.dispatchEvent({ type: "change" });
  bar.buttons.get("question").click();
  await flush();
  assert.equal(env.calls.handoffs.length, 3);
  assert.equal(env.calls.handoffs[2].type, "question");
  same(ctrl.getTarget(), { kind: "new" });

  // Switching to non-quick type does not fire redundant handoff fetch; destroy() cleans up listener
  inputs.typeSel.value = "note";
  inputs.typeSel.dispatchEvent({ type: "change" });
  await flush();
  assert.equal(env.calls.handoffs.length, 3);

  ctrl.destroy();
  inputs.typeSel.value = "idea";
  inputs.typeSel.dispatchEvent({ type: "change" });
  await flush();
  assert.equal(env.calls.handoffs.length, 3, "destroy removes typeSel change listener");

  // CSS includes segmented switcher classes and EN/ZH i18n keys match
  const css = await readFile(new URL("../../ark_studio/web/css/quick-dispatch.css", import.meta.url), "utf8");
  assert.match(css, /\.qd-type-bar\s*\{/);
  assert.match(css, /\.qd-type-btn\.is-active\s*\{/);
  const { EN } = await import("../../ark_studio/web/js/i18n-en.js");
  const { ZH } = await import("../../ark_studio/web/js/i18n-zh.js");
  for (const key of [
    "create.quick_type_label",
    "create.quick_placeholder",
    "create.quick_placeholder_task",
    "create.quick_placeholder_question",
    "dispatch.top_btn_title",
  ]) {
    assert.equal(typeof EN[key], "string", `missing EN key: ${key}`);
    assert.equal(typeof ZH[key], "string", `missing ZH key: ${key}`);
    assert.ok(EN[key].length > 0 && ZH[key].length > 0, `empty i18n key: ${key}`);
  }
});

test("T-0967: desktop topbar and home feed toolbar omit duplicate quickDispatchTopBtn while preserving overview capture & node dispatch", async () => {
  const [appSrc, simpleHomeSrc, overviewSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/views/overview.js", import.meta.url), "utf8"),
  ]);
  assert.doesNotMatch(appSrc, /\bquickDispatchTopBtn\b/, "app.js must not import or mount quickDispatchTopBtn");
  assert.doesNotMatch(simpleHomeSrc, /\bquickDispatchTopBtn\b/, "views/simple-home.js must not import or mount quickDispatchTopBtn");
  assert.match(overviewSrc, /ideas\.capture/, "overview.js must keep the primary idea capture button");
});

