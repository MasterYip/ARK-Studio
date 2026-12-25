// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/roadmap_run_ui.test.mjs
// One-click "Update roadmap" trigger button, polling closed loop, multi-task menu,
// 409 SCHEDULE_RUNNING handling, empty card & stale proposal bar reuse (T-0964).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";
import * as schedulesModel from "../../ark_studio/web/js/schedules-model.js";

const WEB = (rel) => new URL(`../../ark_studio/web/${rel}`, import.meta.url);
const eq = (actual, expected, msg) => assert.deepEqual(JSON.parse(JSON.stringify(actual ?? null)), expected, msg);

class FakeEl {
  constructor(tag, props = {}, children = []) {
    this.tagName = String(tag).toUpperCase();
    this.attrs = new Map();
    this.className = "";
    this.children = [];
    this.parentNode = null;
    this.hidden = false;
    this.disabled = false;
    this.title = "";
    this.listeners = new Map();
    this.isConnected = true;
    this.classList = {
      add: (...names) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const n of names) if (n) set.add(n);
        this.className = [...set].join(" ");
      },
      remove: (...names) => {
        const drop = new Set(names);
        this.className = this.className.split(/\s+/).filter((c) => c && !drop.has(c)).join(" ");
      },
      contains: (name) => this.className.split(/\s+/).includes(name),
      toggle: (name, force) => {
        const has = this.classList.contains(name);
        const want = force === undefined ? !has : Boolean(force);
        if (want) this.classList.add(name);
        else this.classList.remove(name);
        return want;
      },
    };
    if (props && typeof props === "object" && !(props instanceof FakeEl) && !Array.isArray(props)) {
      for (const [k, v] of Object.entries(props)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class" || k === "className") this.className = String(v);
        else if (k === "hidden") { this.hidden = Boolean(v); if (v) this.attrs.set("hidden", ""); }
        else if (k === "disabled") { this.disabled = Boolean(v); if (v) this.attrs.set("disabled", ""); }
        else if (k === "title") { this.title = String(v); this.attrs.set("title", String(v)); }
        else if (k.startsWith("on") && typeof v === "function") this.addEventListener(k.slice(2).toLowerCase(), v);
        else this.attrs.set(k, v === true ? "" : String(v));
      }
    }
    for (const n of children.flat(Infinity)) {
      if (n === null || n === undefined || n === false) continue;
      this.append(n);
    }
  }
  setAttribute(k, v) {
    const s = String(v);
    this.attrs.set(k, s);
    if (k === "hidden") this.hidden = true;
    if (k === "disabled") this.disabled = true;
    if (k === "title") this.title = s;
  }
  removeAttribute(k) {
    this.attrs.delete(k);
    if (k === "hidden") this.hidden = false;
    if (k === "disabled") this.disabled = false;
    if (k === "title") this.title = "";
  }
  getAttribute(k) { return this.attrs.has(k) ? this.attrs.get(k) : null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type);
    if (list) this.listeners.set(type, list.filter((f) => f !== fn));
  }
  click(event = { stopPropagation() {} }) {
    if (this.disabled) return;
    for (const fn of [...(this.listeners.get("click") || [])]) fn({ currentTarget: this, ...event });
  }
  append(...nodes) {
    // Match real browser Element.prototype.append(): non-Node values (including
    // null, undefined, false) are stringified into Text nodes (T-0990).
    for (const n of nodes) {
      if (n instanceof FakeEl) { n.parentNode = this; this.children.push(n); }
      else this.children.push(String(n));
    }
  }
  appendChild(n) { this.append(n); return n; }
  remove() {
    this.isConnected = false;
    if (this.parentNode) {
      this.parentNode.children = this.parentNode.children.filter((c) => c !== this);
      this.parentNode = null;
    }
  }
  getBoundingClientRect() { return { left: 40, top: 20, right: 160, bottom: 52 }; }
  text() { return this.children.map((c) => (typeof c === "string" ? c : c.text())).join(""); }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) if (c instanceof FakeEl) c.findAll(pred, out);
    return out;
  }
  find(pred) { return this.findAll(pred)[0] || null; }
}

const fakeH = (tag, props, ...children) => {
  if (props !== undefined && (props === null || typeof props !== "object" || props instanceof FakeEl || Array.isArray(props))) {
    return new FakeEl(tag, {}, [props, ...children]);
  }
  return new FakeEl(tag, props || {}, children);
};
const fakeClear = (el) => { el.children = []; return el; };
const tStub = (key, vars = null) => {
  if (!vars || !Object.keys(vars).length) return key;
  const pairs = Object.entries(vars).map(([k, v]) => `${k}=${v}`).join(",");
  return `${key}(${pairs})`;
};

function createFakeTimers() {
  let seq = 0;
  const active = new Map();
  return {
    setInterval: (fn, ms) => {
      const id = ++seq;
      active.set(id, { id, fn, ms });
      return id;
    },
    clearInterval: (id) => { active.delete(id); },
    count: () => active.size,
    async tickAll() {
      for (const entry of [...active.values()]) entry.fn();
      await flushMicrotasks();
    },
  };
}

function createEventBus(extra = {}) {
  const map = new Map();
  return {
    ...extra,
    addEventListener(type, fn) {
      if (!map.has(type)) map.set(type, new Set());
      map.get(type).add(fn);
    },
    removeEventListener(type, fn) {
      map.get(type)?.delete(fn);
    },
    dispatch(type, detail = null) {
      for (const fn of [...(map.get(type) || [])]) fn({ type, detail });
    },
    listenerCount(type) {
      if (type) return map.get(type)?.size || 0;
      let total = 0;
      for (const s of map.values()) total += s.size;
      return total;
    },
  };
}

async function flushMicrotasks(n = 6) {
  for (let i = 0; i < n; i += 1) await Promise.resolve();
}

async function loadModule(relPath, stubs = {}, globals = {}) {
  const context = vm.createContext({
    URLSearchParams,
    console,
    setTimeout,
    clearTimeout,
    ...globals,
  });
  const src = await readFile(WEB(`js/${relPath}`), "utf8");
  const mod = new vm.SourceTextModule(src, { context, identifier: WEB(`js/${relPath}`).href });
  await mod.link(async (specifier) => {
    const exports = stubs[specifier];
    if (!exports) throw new Error(`${relPath}: missing stub for ${specifier}`);
    return new vm.SyntheticModule(Object.keys(exports), function () {
      for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
    }, { context });
  });
  await mod.evaluate();
  return mod.namespace;
}

const runUiMod = await loadModule("roadmap-run-ui.js", {
  "./api.js": { api: { schedules: async () => ({}), schedulesPost: async () => ({}) } },
  "./dom.js": { h: fakeH, clear: fakeClear },
  "./i18n.js": { t: tStub },
  "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
  "./context-menu.js": { openContextMenu: () => {} },
  "./components.js": { toast: () => {} },
  "./schedules-model.js": schedulesModel,
});
const { createRoadmapRunController } = runUiMod;

function baseEnv(overrides = {}) {
  const timers = createFakeTimers();
  const win = createEventBus();
  const doc = createEventBus({ visibilityState: "visible", hidden: false });
  const toasts = [];
  const menus = [];
  const ctx = {
    S: { tab: "map", view: "roadmap", project: { id: "prj_1" } },
    readOnly: false,
    toast: (message, kind) => toasts.push({ message, kind }),
    ...(overrides.ctx || {}),
  };
  return { timers, win, doc, toasts, menus, ctx };
}

test("unconfigured project and initial silent fetch failure keep button hidden without error toast", async () => {
  const env1 = baseEnv();
  const ctrl1 = createRoadmapRunController(env1.ctx, {
    api: {
      schedules: async () => ({
        can_edit: true,
        project_key: { ready: true },
        builtin: [{ id: "roadmap", name: "维护路线图" }],
        tasks: [{ id: "st_tags", name: "Tags", template: "branch-tags", enabled: true }],
        runs: [],
      }),
      schedulesPost: async () => { throw new Error("should not post"); },
    },
    window: env1.win,
    document: env1.doc,
    setInterval: env1.timers.setInterval,
    clearInterval: env1.timers.clearInterval,
  });
  await ctrl1.ready;
  assert.equal(ctrl1.el.hidden, true);
  assert.equal(env1.toasts.length, 0);
  ctrl1.destroy();

  // Initial fetch failure: silent, no error toast, button stays hidden.
  const env2 = baseEnv();
  const ctrl2 = createRoadmapRunController(env2.ctx, {
    api: {
      schedules: async () => { throw new Error("network down"); },
      schedulesPost: async () => ({}),
    },
    window: env2.win,
    document: env2.doc,
    setInterval: env2.timers.setInterval,
    clearInterval: env2.timers.clearInterval,
  });
  await ctrl2.ready;
  assert.equal(ctrl2.el.hidden, true);
  assert.equal(env2.toasts.length, 0);
  ctrl2.destroy();
});

test("single configured task: click posts run, polls while visible, completes, refreshes proposal & roadmap, toasts", async () => {
  const env = baseEnv();
  const posts = [];
  const reloads = [];
  let pollStep = 0;

  const idlePayload = {
    can_edit: true,
    project_key: { ready: true, reason: "", env: "" },
    tasks: [{ id: "st_rm", name: "维护路线图", template: "roadmap", mode: "suggest", enabled: true, state: { last_run_id: "sr_0" } }],
    runs: [{ id: "sr_0", task: "st_rm", status: "ok", started_at: "2026-12-20T08:00:00Z" }],
  };
  const runningPayload = {
    can_edit: true,
    project_key: { ready: true, reason: "", env: "" },
    tasks: [{ id: "st_rm", name: "维护路线图", template: "roadmap", mode: "suggest", enabled: true, state: { running_since: "2026-12-24T10:00:00Z", last_run_id: "sr_0" } }],
    runs: [
      { id: "sr_1", task: "st_rm", name: "维护路线图", status: "running", mode: "suggest", started_at: "2026-12-24T10:00:00Z" },
      { id: "sr_0", task: "st_rm", status: "ok", started_at: "2026-12-20T08:00:00Z" },
    ],
  };
  const finishedPayload = {
    can_edit: true,
    project_key: { ready: true, reason: "", env: "" },
    tasks: [{ id: "st_rm", name: "维护路线图", template: "roadmap", mode: "suggest", enabled: true, state: { last_status: "ok", last_run_id: "sr_1" } }],
    runs: [
      { id: "sr_1", task: "st_rm", name: "维护路线图", status: "ok", mode: "suggest", can_apply_roadmap: true, review: "F-99", proposals: 1, started_at: "2026-12-24T10:00:00Z", finished_at: "2026-12-24T10:00:25Z" },
    ],
  };

  let schedulesCalls = 0;
  const ctrl = createRoadmapRunController(env.ctx, {
    api: {
      schedules: async () => {
        schedulesCalls += 1;
        if (schedulesCalls === 1) return idlePayload;
        pollStep += 1;
        return pollStep === 1 ? runningPayload : finishedPayload;
      },
      schedulesPost: async (body) => {
        posts.push(body);
        return runningPayload;
      },
    },
    onCompleted: () => {
      reloads.push("proposal.reload");
      reloads.push("roadmap.load");
    },
    window: env.win,
    document: env.doc,
    setInterval: env.timers.setInterval,
    clearInterval: env.timers.clearInterval,
  });

  await ctrl.ready;
  assert.equal(ctrl.el.hidden, false);
  assert.equal(ctrl.el.disabled, false);
  assert.equal(ctrl.el.text(), "schedule.roadmap_update_btn");
  assert.equal(env.timers.count(), 0);

  // Click starts the single task immediately.
  ctrl.el.click();
  await flushMicrotasks();
  eq(posts, [{ action: "run", id: "st_rm" }]);
  assert.equal(env.toasts.length, 1);
  assert.deepEqual(env.toasts[0], { message: "schedule.started(name=维护路线图)", kind: "ok" });
  assert.equal(ctrl.el.disabled, true);
  assert.equal(ctrl.el.classList.contains("is-running"), true);
  assert.equal(ctrl.el.text(), "schedule.roadmap_updating_btn");
  assert.equal(env.timers.count(), 1);

  // Hidden tab skips polling tick.
  env.doc.visibilityState = "hidden";
  env.doc.hidden = true;
  await env.timers.tickAll();
  assert.equal(schedulesCalls, 1, "hidden tab must not poll");

  // Visible tick #1: still running.
  env.doc.visibilityState = "visible";
  env.doc.hidden = false;
  await env.timers.tickAll();
  assert.equal(schedulesCalls, 2);
  assert.equal(ctrl.el.disabled, true);
  assert.equal(reloads.length, 0);

  // ark:revision triggers immediate check and observes completion.
  env.win.dispatch("ark:revision");
  await flushMicrotasks();
  assert.equal(schedulesCalls, 3);
  assert.equal(env.timers.count(), 0, "polling stops once completed");
  assert.equal(ctrl.el.disabled, false);
  assert.equal(ctrl.el.classList.contains("is-running"), false);
  assert.equal(ctrl.el.text(), "schedule.roadmap_update_btn");
  assert.deepEqual(reloads, ["proposal.reload", "roadmap.load"]);
  assert.equal(env.toasts.length, 2);
  assert.deepEqual(env.toasts[1], { message: "schedule.roadmap_done_proposal", kind: "ok" });
  ctrl.destroy();
});

test("completion feedback handles failed, stopped, no-changes, session heartbeat, and disabled-but-runnable tasks", async () => {
  const cases = [
    {
      name: "failed with error",
      task: { id: "st_1", name: "Roadmap", template: "roadmap", enabled: false, mode: "suggest" },
      doneRun: { id: "sr_2", task: "st_1", status: "failed", error: "model timeout", started_at: "2026-12-24T10:00:00Z" },
      expectedToast: { message: "schedule.roadmap_done_failed(error=model timeout)", kind: "err" },
    },
    {
      name: "stopped by limit",
      task: { id: "st_1", name: "Roadmap", template: "roadmap", enabled: true, mode: "suggest" },
      doneRun: { id: "sr_2", task: "st_1", status: "stopped", stopped: "steps", started_at: "2026-12-24T10:00:00Z" },
      expectedToast: { message: "schedule.roadmap_done_stopped", kind: "warn" },
    },
    {
      name: "suggest run with 0 proposals",
      task: { id: "st_1", name: "Roadmap", template: "roadmap", enabled: true, mode: "suggest" },
      doneRun: { id: "sr_2", task: "st_1", status: "ok", mode: "suggest", proposals: 0, started_at: "2026-12-24T10:00:00Z" },
      expectedToast: { message: "schedule.roadmap_done_no_changes", kind: "ok" },
    },
    {
      name: "session heartbeat dispatched",
      task: { id: "st_hb", name: "Heartbeat", template: "roadmap-heartbeat", target_kind: "session", enabled: true, mode: "suggest" },
      doneRun: { id: "sr_2", task: "st_hb", status: "ok", target_kind: "session", proposals: 0, started_at: "2026-12-24T10:00:00Z" },
      expectedToast: { message: "schedule.roadmap_done_session(name=Heartbeat)", kind: "ok" },
    },
  ];

  for (const tc of cases) {
    const env = baseEnv();
    let completed = 0;
    const idle = { can_edit: true, project_key: { ready: true }, tasks: [{ ...tc.task, state: {} }], runs: [] };
    const running = {
      can_edit: true, project_key: { ready: true },
      tasks: [{ ...tc.task, state: { running_since: "2026-12-24T10:00:00Z" } }],
      runs: [{ id: "sr_2", task: tc.task.id, status: "running", started_at: "2026-12-24T10:00:00Z" }],
    };
    const done = {
      can_edit: true, project_key: { ready: true },
      tasks: [{ ...tc.task, state: { last_status: tc.doneRun.status, last_error: tc.doneRun.error || "", last_run_id: "sr_2" } }],
      runs: [tc.doneRun],
    };
    let getCount = 0;
    const ctrl = createRoadmapRunController(env.ctx, {
      api: {
        schedules: async () => (++getCount === 1 ? idle : done),
        schedulesPost: async () => running,
      },
      onCompleted: () => { completed += 1; },
      window: env.win,
      document: env.doc,
      setInterval: env.timers.setInterval,
      clearInterval: env.timers.clearInterval,
    });
    await ctrl.ready;
    assert.equal(ctrl.el.hidden, false, tc.name);
    assert.equal(ctrl.el.disabled, false, `${tc.name}: disabled saved task remains runnable`);
    ctrl.el.click();
    await flushMicrotasks();
    await env.timers.tickAll();
    assert.equal(completed, 1, tc.name);
    assert.deepEqual(env.toasts.at(-1), tc.expectedToast, tc.name);
    ctrl.destroy();
  }
});

test("multi-task config opens context menu with both tasks and runs the selected task", async () => {
  const env = baseEnv();
  const posts = [];
  const payload = {
    can_edit: true,
    project_key: { ready: true },
    tasks: [
      { id: "st_rm", name: "维护路线图", template: "roadmap", target_kind: "assistant", enabled: true },
      { id: "st_hb", name: "路线图心跳", template: "roadmap-heartbeat", target_kind: "session", enabled: true },
    ],
    runs: [],
  };
  const ctrl = createRoadmapRunController(env.ctx, {
    api: {
      schedules: async () => payload,
      schedulesPost: async (body) => {
        posts.push(body);
        return {
          ...payload,
          tasks: payload.tasks.map((t) => (t.id === body.id ? { ...t, state: { running_since: "2026-12-24T10:00:00Z" } } : t)),
          runs: [{ id: "sr_pick", task: body.id, status: "running", started_at: "2026-12-24T10:00:00Z" }],
        };
      },
    },
    openContextMenu: (opts) => env.menus.push(opts),
    window: env.win,
    document: env.doc,
    setInterval: env.timers.setInterval,
    clearInterval: env.timers.clearInterval,
  });
  await ctrl.ready;
  assert.equal(ctrl.el.hidden, false);
  assert.equal(ctrl.el.getAttribute("aria-haspopup"), "menu");

  ctrl.el.click();
  assert.equal(posts.length, 0, "multi-task click opens menu instead of immediately posting");
  assert.equal(env.menus.length, 1);
  const items = env.menus[0].items.filter((it) => it.id);
  eq(items.map((it) => it.id), ["roadmap-run:st_rm", "roadmap-run:st_hb"]);
  assert.equal(items[0].disabled, false);
  assert.equal(items[1].disabled, false);

  items[1].onClick();
  await flushMicrotasks();
  eq(posts, [{ action: "run", id: "st_hb" }]);
  assert.equal(ctrl.el.disabled, true);
  assert.equal(ctrl.el.classList.contains("is-running"), true);
  ctrl.destroy();
});

test("409 SCHEDULE_RUNNING smoothly enters running state with info toast (no error toast) and polls to completion", async () => {
  const env = baseEnv();
  const baseTasks = [{ id: "st_rm", name: "维护路线图", template: "roadmap", enabled: true, state: { last_run_id: "sr_0" } }];
  let polls = 0;
  let completed = 0;
  const ctrl = createRoadmapRunController(env.ctx, {
    api: {
      schedules: async () => {
        polls += 1;
        if (polls === 1) return { can_edit: true, project_key: { ready: true }, tasks: baseTasks, runs: [] };
        if (polls === 2) {
          return {
            can_edit: true,
            project_key: { ready: true },
            tasks: [{ ...baseTasks[0], state: { running_since: "2026-12-24T10:00:00Z", last_run_id: "sr_0" } }],
            runs: [{ id: "sr_live", task: "st_rm", status: "running", started_at: "2026-12-24T10:00:00Z" }],
          };
        }
        return {
          can_edit: true,
          project_key: { ready: true },
          tasks: [{ ...baseTasks[0], state: { last_status: "ok", last_run_id: "sr_live" } }],
          runs: [{ id: "sr_live", task: "st_rm", status: "ok", can_apply_roadmap: true, review: "F-1", started_at: "2026-12-24T10:00:00Z" }],
        };
      },
      schedulesPost: async () => {
        const err = new Error("this task is running already");
        err.status = 409;
        err.code = "SCHEDULE_RUNNING";
        throw err;
      },
    },
    onCompleted: () => { completed += 1; },
    window: env.win,
    document: env.doc,
    setInterval: env.timers.setInterval,
    clearInterval: env.timers.clearInterval,
  });

  await ctrl.ready;
  ctrl.el.click();
  await flushMicrotasks();
  assert.equal(ctrl.el.disabled, true);
  assert.equal(ctrl.el.classList.contains("is-running"), true);
  assert.equal(env.timers.count(), 1);
  assert.equal(env.toasts.length, 1);
  assert.equal(env.toasts[0].kind, "info", "must not show err toast on 409 SCHEDULE_RUNNING");
  assert.equal(env.toasts[0].message, "schedule.roadmap_already_running(name=维护路线图)");

  // Poll observes live run, then completion.
  await env.timers.tickAll();
  assert.equal(completed, 0);
  await env.timers.tickAll();
  assert.equal(completed, 1);
  assert.equal(ctrl.el.disabled, false);
  assert.equal(env.timers.count(), 0);
  ctrl.destroy();

  // Generic POST failure shows err toast and recovers button to idle without polling.
  const envErr = baseEnv();
  const ctrlErr = createRoadmapRunController(envErr.ctx, {
    api: {
      schedules: async () => ({ can_edit: true, project_key: { ready: true }, tasks: baseTasks, runs: [] }),
      schedulesPost: async () => { throw new Error("server boom"); },
    },
    window: envErr.win,
    document: envErr.doc,
    setInterval: envErr.timers.setInterval,
    clearInterval: envErr.timers.clearInterval,
  });
  await ctrlErr.ready;
  ctrlErr.el.click();
  await flushMicrotasks();
  assert.equal(ctrlErr.el.disabled, false);
  assert.equal(ctrlErr.el.classList.contains("is-running"), false);
  assert.equal(envErr.timers.count(), 0);
  assert.deepEqual(envErr.toasts, [{ message: "server boom", kind: "err" }]);
  ctrlErr.destroy();
});

test("missing project Assistant key disables assistant task with title hint while session heartbeat stays runnable", async () => {
  // Assistant-only project with missing key -> disabled with hint title.
  const env1 = baseEnv();
  const ctrl1 = createRoadmapRunController(env1.ctx, {
    api: {
      schedules: async () => ({
        can_edit: true,
        project_key: { ready: false, reason: "unset", env: "DEEPSEEK_API_KEY" },
        tasks: [{ id: "st_rm", name: "维护路线图", template: "roadmap", target_kind: "assistant", enabled: true }],
        runs: [],
      }),
      schedulesPost: async () => { throw new Error("should not run"); },
    },
    window: env1.win,
    document: env1.doc,
    setInterval: env1.timers.setInterval,
    clearInterval: env1.timers.clearInterval,
  });
  await ctrl1.ready;
  assert.equal(ctrl1.el.hidden, false);
  assert.equal(ctrl1.el.disabled, true);
  assert.equal(ctrl1.el.title, "schedule.needs_key.unset(env=DEEPSEEK_API_KEY)");
  ctrl1.destroy();

  // Session heartbeat task with missing Assistant key -> remains enabled & runnable.
  const env2 = baseEnv();
  const posts = [];
  const ctrl2 = createRoadmapRunController(env2.ctx, {
    api: {
      schedules: async () => ({
        can_edit: true,
        project_key: { ready: false, reason: "no_env", env: "" },
        tasks: [{ id: "st_hb", name: "心跳维护", template: "roadmap-heartbeat", target_kind: "session", enabled: true }],
        runs: [],
      }),
      schedulesPost: async (body) => { posts.push(body); return { ok: true }; },
    },
    window: env2.win,
    document: env2.doc,
    setInterval: env2.timers.setInterval,
    clearInterval: env2.timers.clearInterval,
  });
  await ctrl2.ready;
  assert.equal(ctrl2.el.hidden, false);
  assert.equal(ctrl2.el.disabled, false);
  ctrl2.el.click();
  await flushMicrotasks();
  eq(posts, [{ action: "run", id: "st_hb" }]);
  ctrl2.destroy();

  // Mixed assistant (blocked) + session (runnable): button enabled, menu disables only assistant item.
  const env3 = baseEnv();
  const ctrl3 = createRoadmapRunController(env3.ctx, {
    api: {
      schedules: async () => ({
        can_edit: true,
        project_key: { ready: false, reason: "not_allowed", env: "CUSTOM_KEY" },
        tasks: [
          { id: "st_rm", name: "维护路线图", template: "roadmap", target_kind: "assistant", enabled: true },
          { id: "st_hb", name: "心跳维护", template: "roadmap-heartbeat", target_kind: "session", enabled: true },
        ],
        runs: [],
      }),
      schedulesPost: async () => ({ ok: true }),
    },
    openContextMenu: (opts) => env3.menus.push(opts),
    window: env3.win,
    document: env3.doc,
    setInterval: env3.timers.setInterval,
    clearInterval: env3.timers.clearInterval,
  });
  await ctrl3.ready;
  assert.equal(ctrl3.el.disabled, false);
  ctrl3.el.click();
  const menuItems = env3.menus[0].items.filter((it) => it.id);
  // Session heartbeat sorts first because enabled + runnable > enabled + blocked.
  assert.equal(menuItems[0].id, "roadmap-run:st_hb");
  assert.equal(menuItems[0].disabled, false);
  assert.equal(menuItems[1].id, "roadmap-run:st_rm");
  assert.equal(menuItems[1].disabled, true);
  assert.equal(menuItems[1].title, "schedule.needs_key.not_allowed(env=CUSTOM_KEY)");
  ctrl3.destroy();
});

test("visibility gating hides button in demo, readOnly, can_edit: false, and non-roadmap views", async () => {
  const configured = {
    can_edit: true,
    project_key: { ready: true },
    tasks: [{ id: "st_rm", name: "维护路线图", template: "roadmap", enabled: true }],
    runs: [],
  };

  for (const [label, cfg] of [
    ["demo mode", { isDemo: true, payload: configured, expectFetch: 0 }],
    ["readOnly mode", { readOnly: true, payload: configured, expectFetch: 0 }],
    ["non-roadmap graph view", { ctx: { S: { tab: "map", view: "graph", project: { id: "prj_1" } } }, payload: configured, expectFetch: 0 }],
    ["non-map tab", { ctx: { S: { tab: "tasks", view: "roadmap", project: { id: "prj_1" } } }, payload: configured, expectFetch: 0 }],
    ["can_edit false", { payload: { ...configured, can_edit: false }, expectFetch: 1 }],
  ]) {
    const env = baseEnv({ ctx: cfg.ctx });
    let fetches = 0;
    const ctrl = createRoadmapRunController(env.ctx, {
      isDemo: Boolean(cfg.isDemo),
      readOnly: Boolean(cfg.readOnly),
      api: {
        schedules: async () => { fetches += 1; return cfg.payload; },
        schedulesPost: async () => ({}),
      },
      window: env.win,
      document: env.doc,
      setInterval: env.timers.setInterval,
      clearInterval: env.timers.clearInterval,
    });
    await ctrl.ready;
    assert.equal(ctrl.el.hidden, true, `${label}: button must be hidden`);
    assert.equal(fetches, cfg.expectFetch, `${label}: fetch count`);
    ctrl.destroy();
  }
});

test("destroy() and disconnected host clean up timers and event listeners", async () => {
  const env = baseEnv();
  const host = fakeH("div");
  const runningPayload = {
    can_edit: true,
    project_key: { ready: true },
    tasks: [{ id: "st_rm", name: "维护路线图", template: "roadmap", enabled: true, state: { running_since: "2026-12-24T10:00:00Z" } }],
    runs: [{ id: "sr_1", task: "st_rm", status: "running", started_at: "2026-12-24T10:00:00Z" }],
  };
  const ctrl = createRoadmapRunController(env.ctx, {
    host,
    api: { schedules: async () => runningPayload, schedulesPost: async () => runningPayload },
    window: env.win,
    document: env.doc,
    setInterval: env.timers.setInterval,
    clearInterval: env.timers.clearInterval,
  });
  await ctrl.ready;
  assert.equal(env.timers.count(), 1, "already-running task starts polling on load");
  assert.equal(env.win.listenerCount("ark:revision"), 1);
  assert.equal(env.doc.listenerCount("visibilitychange"), 1);

  ctrl.destroy();
  assert.equal(env.timers.count(), 0, "destroy clears poll interval");
  assert.equal(env.win.listenerCount("ark:revision"), 0, "destroy removes ark:revision listener");
  assert.equal(env.doc.listenerCount("visibilitychange"), 0, "destroy removes visibilitychange listener");
  assert.equal(ctrl.el.hidden, true);

  // Disconnected host auto-destroys on poll tick.
  const env2 = baseEnv();
  const host2 = fakeH("div");
  const ctrl2 = createRoadmapRunController(env2.ctx, {
    host: host2,
    api: { schedules: async () => runningPayload, schedulesPost: async () => runningPayload },
    window: env2.win,
    document: env2.doc,
    setInterval: env2.timers.setInterval,
    clearInterval: env2.timers.clearInterval,
  });
  await ctrl2.ready;
  assert.equal(env2.timers.count(), 1);
  host2.isConnected = false;
  await env2.timers.tickAll();
  assert.equal(env2.timers.count(), 0, "disconnected host stops polling");
  assert.equal(env2.win.listenerCount("ark:revision"), 0, "disconnected host removes listeners");
  assert.equal(ctrl2.getState().disposed, true);
});

test("emptyRoadmapCard, stale proposal bar, and mapPage extraRight reuse the roadmap run trigger", async () => {
  const scopeMod = await loadModule("map-scope-ui.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./context-menu.js": { openContextMenu: () => {} },
  });
  const mapPageMod = await loadModule("views/map-page.js", {
    "../dom.js": { h: fakeH },
    "../i18n.js": { t: tStub },
    "../icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "../components.js": { viewToggle: () => fakeH("div", { class: "view-toggle" }) },
  });

  // 1. Live trigger element synced into emptyRoadmapCard + mapPage extraRight.
  const env = baseEnv();
  const posts = [];
  const ctrl = createRoadmapRunController(env.ctx, {
    api: {
      schedules: async () => ({
        can_edit: true,
        project_key: { ready: true },
        tasks: [{ id: "st_rm", name: "维护路线图", template: "roadmap", enabled: true }],
        runs: [],
      }),
      schedulesPost: async (body) => { posts.push(body); return { ok: true }; },
    },
    window: env.win,
    document: env.doc,
    setInterval: env.timers.setInterval,
    clearInterval: env.timers.clearInterval,
  });
  const emptyTrigger = ctrl.createTrigger({ className: "btn sm primary roadmap-run-btn", dataAttr: "data-empty-roadmap-run" });
  const card = scopeMod.emptyRoadmapCard({
    isDemo: false,
    readOnly: false,
    runScheduleEl: emptyTrigger,
    onGenerate: () => {},
    onSwitchGraph: () => {},
    onOpenSettings: () => {},
  });
  assert.equal(emptyTrigger.hidden, true, "hidden before schedules load");
  await ctrl.ready;
  assert.equal(emptyTrigger.hidden, false, "visible once schedules load");
  const foundEmptyBtn = card.find((el) => el.getAttribute("data-empty-roadmap-run") === "1");
  assert.equal(foundEmptyBtn, emptyTrigger);

  // Direct onRunSchedule callback is also supported and hidden in demo/readOnly.
  let directRuns = 0;
  const directCard = scopeMod.emptyRoadmapCard({
    isDemo: false, readOnly: false, onRunSchedule: () => { directRuns += 1; }, onSwitchGraph: () => {},
  });
  directCard.find((el) => el.getAttribute("data-empty-roadmap-run") === "1").click();
  assert.equal(directRuns, 1);
  const demoCard = scopeMod.emptyRoadmapCard({
    isDemo: true, readOnly: false, runScheduleEl: emptyTrigger, onRunSchedule: () => {}, onSwitchGraph: () => {},
  });
  assert.equal(demoCard.find((el) => el.getAttribute("data-empty-roadmap-run") === "1"), null);

  // mapPage mounts extraRight after .spacer in .map-toolbar.
  const page = mapPageMod.mapPage(
    { S: { view: "roadmap", units: [], filters: {} }, openAssistant: () => {}, setView: () => {} },
    fakeH("div", { class: "content" }),
    { roadmap: true, extraRight: ctrl.el },
  );
  const toolbar = page.find((el) => el.className.includes("map-toolbar"));
  assert.ok(toolbar.find((el) => el === ctrl.el), "toolbar must include extraRight button");

  // 2. Stale scheduled proposal bar renders re-run button and triggers exact task.
  const stalePreview = {
    run: "sr_stale", task: "st_rm", task_name: "维护路线图", source_kind: "schedule",
    scope: "", base_revision: 1, current_revision: 3, stale: true,
    review_unit: "F-1", review_status: "review",
    current: { revision: 3, roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
    proposed: { base_revision: 1, roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }, { id: "p2" }] } },
  };
  let activePreview = stalePreview;
  const proposalMod = await loadModule("roadmap-proposal.js", {
    "./api.js": {
      api: {
        schedules: async () => ({ runs: [{ id: activePreview.run, mode: "suggest", status: "ok", can_apply_roadmap: true, review: "F-1" }] }),
        scheduleRoadmapPreview: async () => activePreview,
        schedulesPost: async () => ({}),
      },
    },
    "./dom.js": { h: fakeH, clear: fakeClear },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./schedules-model.js": schedulesModel,
  }, { window: env.win, location: { hash: "#/map?roadmap=1" } });

  const proposal = proposalMod.createRoadmapProposalReview(
    { S: {}, openSettingsAt() {}, openUnit() {}, toast() {} },
    { setDocument() {} },
    {
      onRunRoadmapSchedule: (pv, anchorEl) => ctrl.triggerForProposal(pv, anchorEl),
      getRunScheduleState: (pv) => ctrl.stateForProposal(pv),
    },
  );
  await proposal.reload();
  const rerunBtn = proposal.panel.find((el) => el.getAttribute("data-roadmap-rerun-schedule") === "sr_stale");
  assert.ok(rerunBtn, "stale schedule proposal renders one-click re-run button");
  assert.equal(rerunBtn.disabled, false);
  rerunBtn.click();
  await flushMicrotasks();
  eq(posts, [{ action: "run", id: "st_rm" }]);

  // Agent stale proposal must NOT render the scheduled re-run button.
  activePreview = { ...stalePreview, run: "sr_agent", task: "s_abc", source_kind: "agent" };
  await proposal.reload();
  assert.equal(proposal.panel.find((el) => Boolean(el.getAttribute("data-roadmap-rerun-schedule"))), null);

  // Fresh schedule proposal must NOT render the stale re-run button.
  activePreview = { ...stalePreview, run: "sr_fresh", stale: false, base_revision: 3, current_revision: 3 };
  await proposal.reload();
  assert.equal(proposal.panel.find((el) => Boolean(el.getAttribute("data-roadmap-rerun-schedule"))), null);

  proposal.destroy();
  ctrl.destroy();
});

test("static wiring: sw.js registers roadmap-run-ui.js, map.js wires controller, and i18n keys match", async () => {
  const [sw, mapSrc, en, zh] = await Promise.all([
    readFile(WEB("sw.js"), "utf8"),
    readFile(WEB("js/views/map.js"), "utf8"),
    readFile(WEB("js/i18n-en.js"), "utf8"),
    readFile(WEB("js/i18n-zh.js"), "utf8"),
  ]);
  assert.match(sw, /const CACHE_VERSION = "ark-shell-v\d+"/, "CACHE_VERSION must be a valid ark-shell-vN token");
  assert.ok(sw.includes('"./js/roadmap-run-ui.js"'), "sw.js SHELL_ASSETS must include ./js/roadmap-run-ui.js");
  assert.match(mapSrc, /createRoadmapRunController/);
  assert.match(mapSrc, /extraRight:/);
  assert.match(mapSrc, /runScheduleEl:/);
  assert.match(mapSrc, /onRunRoadmapSchedule:/);
  for (const key of [
    "schedule.roadmap_update_btn",
    "schedule.roadmap_updating_btn",
    "schedule.roadmap_update_title_single",
    "schedule.roadmap_update_title_multi",
    "schedule.roadmap_update_running_title",
    "schedule.roadmap_update_menu_heading",
    "schedule.roadmap_rerun_now",
    "schedule.roadmap_already_running",
    "schedule.roadmap_done_proposal",
    "schedule.roadmap_done_applied",
    "schedule.roadmap_done_no_changes",
    "schedule.roadmap_done_session",
    "schedule.roadmap_done_queued",
    "schedule.roadmap_done_failed",
    "schedule.roadmap_done_failed_generic",
    "schedule.roadmap_done_stopped",
    "schedule.roadmap_done_skipped",
  ]) {
    assert.ok(en.includes(`"${key}":`), `i18n-en missing ${key}`);
    assert.ok(zh.includes(`"${key}":`), `i18n-zh missing ${key}`);
  }
});

test("T-0990: trigger button text never renders literal 'null' in single-task, running, or multi-task states", async () => {
  const env = baseEnv();
  const singleTask = { id: "st_1", name: "Maintain roadmap", template: "roadmap", enabled: true, state: {} };
  const secondTask = { id: "st_2", name: "Weekly roadmap", template: "roadmap", enabled: true, state: {} };
  let payload = { can_edit: true, project_key: { ready: true }, tasks: [singleTask], runs: [] };
  const ctrl = createRoadmapRunController(env.ctx, {
    api: { schedules: async () => payload, schedulesPost: async () => ({ run: { id: "r1", status: "running" } }) },
    document: env.doc,
    window: env.win,
    setInterval: env.timers.setInterval,
    clearInterval: env.timers.clearInterval,
  });
  await ctrl.ready;
  assert.equal(ctrl.el.hidden, false);
  assert.equal(ctrl.el.text(), "schedule.roadmap_update_btn");
  assert.equal(ctrl.el.text().includes("null"), false);

  // Running state (single or multiple tasks): must render updating label without "null"
  payload = {
    can_edit: true,
    project_key: { ready: true },
    tasks: [{ ...singleTask, state: { running: true } }, secondTask],
    runs: [{ id: "r1", task: "st_1", status: "running" }],
  };
  await ctrl.refresh();
  assert.equal(ctrl.el.text(), "schedule.roadmap_updating_btn");
  assert.equal(ctrl.el.text().includes("null"), false);

  // Multi-task idle state: must append chevron icon, still no "null"
  payload = { can_edit: true, project_key: { ready: true }, tasks: [singleTask, secondTask], runs: [] };
  await ctrl.refresh();
  assert.equal(ctrl.el.text(), "schedule.roadmap_update_btn");
  assert.equal(ctrl.el.text().includes("null"), false);
  assert.equal(ctrl.el.findAll((el) => el.attrs.get("data-icon") === "chevron").length, 1);
  ctrl.destroy();
});
