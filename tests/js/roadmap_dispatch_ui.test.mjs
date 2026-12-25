// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/roadmap_dispatch_ui.test.mjs
// T-0975: Lightweight dispatch dialog for empty-roadmap "Generate roadmap with Agent".
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const web = new URL("../../ark_studio/web/js/", import.meta.url);
const plain = (v) => JSON.parse(JSON.stringify(v));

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

  class FakeText {
    constructor(text) { this.tag = "#text"; this.nodeType = 3; this.textContent = String(text ?? ""); }
  }

  function h(tag, props, ...children) {
    const el = new FakeNode(tag);
    if (props) {
      for (const [k, v] of Object.entries(props)) {
        if (v == null || v === false) continue;
        if (k === "class") el.className = v;
        else if (k === "style" && typeof v === "object") Object.assign(el.style, v);
        else if (k === "dataset" && typeof v === "object") Object.assign(el.dataset, v);
        else if (k === "hidden") el.hidden = Boolean(v);
        else if (k === "value") el.value = String(v);
        else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
        else el.setAttribute(k, v === true ? "" : String(v));
      }
    }
    const append = (item) => {
      if (item == null || item === false) return;
      if (Array.isArray(item)) { for (const x of item) append(x); return; }
      el.appendChild(item instanceof FakeNode || item instanceof FakeText ? item : new FakeText(item));
    };
    for (const c of children) append(c);
    return el;
  }

  function clear(el) { el.children = []; }
  return { FakeNode, FakeText, h, clear };
}

async function loadRoadmapDispatch({ apiStub = {}, revealCalls = [] } = {}) {
  const dom = makeDom();
  const ctx = vm.createContext({
    console,
    URL,
    Promise,
    Set,
    Map,
    Array,
    Object,
    String,
    Number,
    Boolean,
    Error,
    setTimeout,
    clearTimeout,
  });

  const tFn = (key, vars = {}) => {
    let text = EN[key] ?? key;
    for (const [k, v] of Object.entries(vars || {})) text = text.replaceAll(`{${k}}`, String(v));
    return text;
  };

  const cache = new Map();
  const makeSynthetic = (spec, exportsObj) => {
    const m = new vm.SyntheticModule(Object.keys(exportsObj), function () {
      for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
    }, { context: ctx, identifier: spec });
    cache.set(spec, m);
    return m;
  };

  const stubs = {
    "./dom-core.js": { h: dom.h, clear: dom.clear },
    "./i18n.js": { t: tFn },
    "./icons.js": { icon: (name) => dom.h("svg", { "data-icon": name }) },
    "./api.js": { api: apiStub },
    "./components.js": { openModal: () => { throw new Error("pass modalOpener in test"); } },
    "./quick-dispatch.js": { revealDispatchedSession: (c, id) => { revealCalls.push({ ctx: c, id }); } },
    "./profile.js": { defaultSessionAccess: () => "full_access" },
    "./single-flight.js": { newRequestId: () => "req_test_001" },
    "./context-menu.js": { openContextMenu: () => {} },
    "./dom.js": { h: dom.h, clear: dom.clear },
  };

  async function resolveModule(spec) {
    if (cache.has(spec)) return cache.get(spec);
    if (spec in stubs) return makeSynthetic(spec, stubs[spec]);
    const fileUrl = new URL(spec, web);
    const code = await readFile(fileUrl, "utf8");
    const mod = new vm.SourceTextModule(code, { context: ctx, identifier: spec });
    cache.set(spec, mod);
    await mod.link((childSpec) => resolveModule(childSpec));
    return mod;
  }

  const mod = await resolveModule("./roadmap-dispatch-ui.js");
  await mod.evaluate();
  return { mod: mod.namespace, dom };
}

function makeFakeModalOpener(dom) {
  const opened = [];
  const opener = ({ title, body, actions = [], onClose = null, wide = false }) => {
    let closed = false;
    for (const act of actions) {
      const btn = dom.h("button", { type: "button", onclick: () => act.onClick?.() }, ...(Array.isArray(act.label) ? act.label : [act.label]));
      act._btn = btn;
    }
    const handle = {
      title,
      body,
      actions,
      wide,
      get closed() { return closed; },
      close: () => { if (!closed) { closed = true; onClose?.(); } },
    };
    opened.push(handle);
    return handle;
  };
  return { opener, opened };
}

test("roadmapScopeBranchTag and target option helpers exclude save-only and default to suggested session or quick new", async () => {
  const { mod } = await loadRoadmapDispatch();

  assert.equal(mod.roadmapScopeBranchTag(""), "");
  assert.equal(mod.roadmapScopeBranchTag("topic:TP-0005"), "");
  assert.equal(mod.roadmapScopeBranchTag("line:branch:arch"), "branch:arch");
  assert.equal(mod.roadmapScopeBranchTag("line:arch", "branch"), "branch:arch");

  const emptyOpts = mod.roadmapDispatchTargetOptions([]);
  assert.deepEqual(plain(emptyOpts.map((o) => o.kind)), ["new", "new_dialog"]);
  assert.deepEqual(plain(mod.pickRoadmapDispatchTarget([])), { kind: "new" });

  const sessions = [
    { id: "s_1", title: "Arch run", platform: "claude", status: "running", active: true, suggested: true, match: "line" },
    { id: "s_2", title: "Paused run", platform: "codex", status: "stopped", active: false, resumable: true },
  ];
  const opts = mod.roadmapDispatchTargetOptions(sessions);
  assert.deepEqual(plain(opts.map((o) => o.kind)), ["session", "session", "new", "new_dialog"]);
  assert.deepEqual(plain(mod.pickRoadmapDispatchTarget(sessions)), { kind: "session", id: "s_1" });
});

test("dispatchRoadmapPromptToSession steers active sessions, wakes stopped sessions, and falls back to continue on 409", async () => {
  const { mod } = await loadRoadmapDispatch();
  const calls = [];
  const apiClient = {
    sessionSteer: async (id, text, context, opts) => {
      calls.push({ fn: "steer", id, text, opts });
      if (id === "s_ended") {
        const err = new Error("session not running");
        err.status = 409;
        throw err;
      }
      return { steer: { status: opts?.queue ? "queued" : "sent" } };
    },
    continueSession: async (id, text) => {
      calls.push({ fn: "continue", id, text });
      return { ok: true };
    },
  };

  const r1 = await mod.dispatchRoadmapPromptToSession(apiClient, {
    session: { id: "s_run", title: "Run 1", status: "running", active: true },
    prompt: "Build roadmap",
    mode: "queue",
  });
  assert.equal(r1.how, "steer");
  assert.equal(r1.status, "queued");
  assert.deepEqual(plain(calls[0]), { fn: "steer", id: "s_run", text: "Build roadmap", opts: { queue: true } });

  const r2 = await mod.dispatchRoadmapPromptToSession(apiClient, {
    session: { id: "s_run", title: "Run 1", status: "running", active: true },
    prompt: "Build now",
    mode: "now",
  });
  assert.equal(r2.how, "steer");
  assert.equal(r2.status, "sent");
  assert.deepEqual(plain(calls[1]), { fn: "steer", id: "s_run", text: "Build now", opts: { now: true } });

  const r3 = await mod.dispatchRoadmapPromptToSession(apiClient, {
    session: { id: "s_stop", title: "Stopped", status: "stopped", active: false, resumable: true },
    prompt: "Wake and build",
  });
  assert.equal(r3.how, "continue");
  assert.deepEqual(plain(calls[2]), { fn: "continue", id: "s_stop", text: "Wake and build" });

  // Active-flag race: sessionSteer returns 409 -> seamlessly falls back to continueSession.
  const r4 = await mod.dispatchRoadmapPromptToSession(apiClient, {
    session: { id: "s_ended", title: "Just ended", status: "running", active: true },
    prompt: "Retry wake",
  });
  assert.equal(r4.how, "continue");
  assert.deepEqual(plain(calls[4]), { fn: "continue", id: "s_ended", text: "Retry wake" });
});

test("openRoadmapGenerateDispatch ranks by scope branch tag, dispatches to existing running/stopped sessions, and supports fallbacks", async () => {
  const revealCalls = [];
  const handoffQueries = [];
  const steerCalls = [];
  const continueCalls = [];
  const createdSessions = [];
  const launchCalls = [];
  const toasts = [];
  let failCreateOnce = false;

  const apiStub = {
    taskHandoffs: async (params) => {
      handoffQueries.push(params);
      return {
        sessions: [
          { id: "s_live", title: "Arch Agent", platform: "claude", status: "running", active: true, suggested: true, match: "line" },
          { id: "s_sleep", title: "Idle Agent", platform: "codex", status: "stopped", active: false, resumable: true },
        ],
      };
    },
    sessionSteer: async (id, text, _ctx, opts) => {
      steerCalls.push({ id, text, opts });
      return { steer: { status: opts?.queue ? "queued" : "sent" } };
    },
    continueSession: async (id, text) => {
      continueCalls.push({ id, text });
      return { ok: true };
    },
    sessionPresets: async () => ({
      presets: [{ id: "claude", label: "Claude Code", available: true, models: ["claude-sonnet-4-6"], default_model: "claude-sonnet-4-6" }],
    }),
    worktrees: async () => ({ worktrees: [] }),
    me: async () => ({ username: "alice" }),
    createSession: async (body) => {
      if (failCreateOnce) {
        failCreateOnce = false;
        throw new Error("create failed");
      }
      createdSessions.push(body);
      return { session: { id: "s_new_99" } };
    },
  };

  const { mod, dom } = await loadRoadmapDispatch({ apiStub, revealCalls });
  const { opener, opened } = makeFakeModalOpener(dom);
  const ctx = {
    S: { project: { id: "prj_1", name: "DemoProj" }, session: { user: "alice", local: true } },
    toast: (msg, kind, opts) => toasts.push({ msg, kind, opts }),
    openSessionLaunch: (prefill) => launchCalls.push(prefill),
    refresh: async () => {},
  };

  // 1. Scoped line dispatch -> passes tags=branch:arch, auto-selects running session, toggles now, dispatches via steer.
  const d1 = mod.openRoadmapGenerateDispatch(ctx, {
    projectName: "DemoProj",
    scope: "line:branch:arch",
    scopeLabel: "arch",
    apiClient: apiStub,
    modalOpener: opener,
    storage: { getItem: () => null, setItem: () => {} },
  });
  await d1.loadPromise;
  assert.deepEqual(plain(handoffQueries[0]), { include_stopped: 1, tags: "branch:arch" });
  assert.deepEqual(plain(d1.getTarget()), { kind: "session", id: "s_live" });
  assert.equal(opened[0].actions[1]._btn.querySelector('[data-rd-submit-label="1"]').textContent, EN["graph.roadmap.dispatch_send"]);
  const modeRow = opened[0].body.querySelector('[data-rd-mode-row="1"]');
  assert.equal(modeRow.hidden, false);
  const nowBtn = opened[0].body.querySelector('[data-rd-mode="now"]');
  nowBtn.click();
  assert.equal(d1.getMode(), "now");
  const ok1 = await d1.submit();
  assert.equal(ok1, true);
  assert.equal(opened[0].closed, true);
  assert.equal(steerCalls.length, 1);
  assert.equal(steerCalls[0].id, "s_live");
  assert.deepEqual(plain(steerCalls[0].opts), { now: true });
  assert.match(steerCalls[0].text, /arch/);
  toasts[0].opts.action.onClick();
  assert.equal(revealCalls[0].id, "s_live");

  // 2. Switch target to stopped session -> calls continueSession.
  const d2 = mod.openRoadmapGenerateDispatch(ctx, {
    projectName: "DemoProj",
    scope: "",
    apiClient: apiStub,
    modalOpener: opener,
    storage: { getItem: () => null, setItem: () => {} },
  });
  await d2.loadPromise;
  d2.targetSel.value = "session:s_sleep";
  d2.targetSel.dispatchEvent({ type: "change" });
  assert.equal(opened[1].body.querySelector('[data-rd-mode-row="1"]').hidden, true);
  await d2.submit();
  assert.equal(continueCalls.length, 1);
  assert.equal(continueCalls[0].id, "s_sleep");

  // 3. Switch target to "new_dialog" -> updates primary label, closes modal and opens full launch dialog with edited prompt.
  const d3 = mod.openRoadmapGenerateDispatch(ctx, {
    projectName: "DemoProj",
    scope: "",
    apiClient: apiStub,
    modalOpener: opener,
    storage: { getItem: () => null, setItem: () => {} },
  });
  await d3.loadPromise;
  d3.promptArea.value = "Custom roadmap prompt";
  d3.targetSel.value = "new_dialog";
  d3.targetSel.dispatchEvent({ type: "change" });
  assert.equal(opened[2].actions[1]._btn.querySelector('[data-rd-submit-label="1"]').textContent, EN["graph.roadmap.dispatch_open_dialog"]);
  await d3.submit();
  assert.equal(opened[2].closed, true);
  assert.equal(launchCalls.length, 1);
  assert.equal(launchCalls[0].prompt, "Custom roadmap prompt");

  // 4. Switch target to "new" -> keeps modal open on create error, then starts quick new session with defaults and reveals it.
  const d4 = mod.openRoadmapGenerateDispatch(ctx, {
    projectName: "DemoProj",
    scope: "",
    apiClient: apiStub,
    modalOpener: opener,
    storage: { getItem: () => null, setItem: () => {} },
  });
  await d4.loadPromise;
  d4.targetSel.value = "new";
  d4.targetSel.dispatchEvent({ type: "change" });
  assert.equal(opened[3].actions[1]._btn.querySelector('[data-rd-submit-label="1"]').textContent, EN["graph.roadmap.dispatch_new"]);
  failCreateOnce = true;
  assert.equal(await d4.submit(), false);
  assert.equal(opened[3].closed, false);
  assert.equal(toasts[toasts.length - 1].kind, "err");
  assert.equal(await d4.submit(), true);
  assert.equal(opened[3].closed, true);
  assert.equal(createdSessions.length, 1);
  assert.equal(createdSessions[0].platform, "claude");
  assert.equal(revealCalls[revealCalls.length - 1].id, "s_new_99");
});

test("T-0975 static wiring: views/map.js uses openRoadmapGenerateDispatch, sw.js precaches it, and EN/ZH keys match", async () => {
  const mapSrc = await readFile(new URL("../../ark_studio/web/js/views/map.js", import.meta.url), "utf8");
  assert.match(mapSrc, /import \{ openRoadmapGenerateDispatch \} from "\.\.\/roadmap-dispatch-ui\.js"/);
  assert.match(mapSrc, /openRoadmapGenerateDispatch\(ctx,/);

  const swSrc = await readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  assert.ok(swSrc.includes('"./js/roadmap-dispatch-ui.js"'), "sw.js SHELL_ASSETS must include roadmap-dispatch-ui.js");

  const uiSrc = await readFile(new URL("../../ark_studio/web/js/roadmap-dispatch-ui.js", import.meta.url), "utf8");
  const keys = new Set([...uiSrc.matchAll(/\bt\("([a-z0-9_.]+)"/g)].map((m) => m[1]));
  for (const key of keys) {
    assert.ok(key in EN, `EN missing ${key}`);
    assert.ok(key in ZH, `ZH missing ${key}`);
  }
  assert.deepEqual(Object.keys(EN).sort(), Object.keys(ZH).sort());
});
