// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/auto_research_session_ui.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import {
  AUTO_RESEARCH_POLL_MS,
  isAutoResearchNonTerminal,
  sessionOwnsAutoResearch,
} from "../../ark_studio/web/js/auto-research-model.js";

const web = (p) => new URL(`../../ark_studio/web/${p}`, import.meta.url);

function makeElement(tag, attrs = {}, children = []) {
  const listeners = new Map();
  const el = {
    tagName: String(tag || "div").toUpperCase(),
    attrs: { ...attrs },
    dataset: {},
    children: [],
    style: {},
    hidden: Boolean(attrs.hidden),
    value: attrs.value != null ? String(attrs.value) : "",
    checked: Boolean(attrs.checked),
    textContent: "",
    isConnected: false,
    className: attrs.class || attrs.className || "",
    disabled: Boolean(attrs.disabled),
    selected: Boolean(attrs.selected),
    setAttribute(k, v) { this.attrs[k] = String(v); if (k === "class") this.className = String(v); },
    getAttribute(k) { return this.attrs[k]; },
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const list = listeners.get(type) || [];
      listeners.set(type, list.filter((f) => f !== fn));
    },
    dispatchEvent(ev) {
      const type = ev?.type || "";
      for (const fn of [...(listeners.get(type) || [])]) fn(ev);
      if (typeof this[`on${type}`] === "function") this[`on${type}`](ev);
    },
    appendChild(child) {
      if (child != null && child !== false) this.children.push(child);
      return child;
    },
    replaceChildren(...items) {
      this.children = items.flat().filter((x) => x != null && x !== false);
    },
    querySelectorAll(pred) {
      const out = [];
      const walk = (node) => {
        if (!node || typeof node !== "object") return;
        if (pred(node)) out.push(node);
        for (const ch of node.children || []) walk(ch);
      };
      walk(this);
      return out;
    },
  };
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith("on") && typeof v === "function") el[k] = v;
    else if (k === "style" && typeof v === "object") Object.assign(el.style, v);
    else if (k === "hidden") el.hidden = Boolean(v);
    else if (k === "value") el.value = String(v);
    else if (k === "checked") el.checked = Boolean(v);
    else if (k === "disabled") el.disabled = Boolean(v);
    else if (k === "selected") el.selected = Boolean(v);
  }
  const flat = children.flat(Infinity).filter((c) => c != null && c !== false);
  for (const c of flat) {
    if (typeof c === "string" || typeof c === "number") {
      el.textContent += String(c);
      el.children.push({ textContent: String(c) });
    } else {
      el.children.push(c);
    }
  }
  return el;
}

async function createUiHarness({ apiImpl = {}, initialStorage = {} } = {}) {
  const store = new Map(Object.entries(initialStorage));
  const winListeners = new Map();
  const dispatchedEvents = [];
  const modals = [];
  const toasts = [];
  const timers = new Map();
  let nextTimerId = 1;

  class FakeCustomEvent {
    constructor(type, init = {}) {
      this.type = type;
      this.detail = init.detail;
    }
  }

  const fakeWindow = {
    addEventListener(type, fn) {
      if (!winListeners.has(type)) winListeners.set(type, []);
      winListeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      winListeners.set(type, (winListeners.get(type) || []).filter((f) => f !== fn));
    },
    dispatchEvent(ev) {
      dispatchedEvents.push(ev);
      for (const fn of [...(winListeners.get(ev.type) || [])]) fn(ev);
    },
  };

  const context = vm.createContext({
    console,
    Date,
    Math,
    JSON,
    Number,
    String,
    Boolean,
    Array,
    Object,
    Set,
    Map,
    Promise,
    Error,
    RegExp,
    CustomEvent: FakeCustomEvent,
    window: fakeWindow,
    document: { createElementNS: (_ns, tag) => makeElement(tag) },
    sessionStorage: {
      getItem: (k) => (store.has(k) ? store.get(k) : null),
      setItem: (k, v) => { store.set(k, String(v)); },
      removeItem: (k) => { store.delete(k); },
    },
    setInterval: (fn, ms) => {
      const id = nextTimerId++;
      timers.set(id, { fn, ms, cleared: false });
      return id;
    },
    clearInterval: (id) => {
      const t = timers.get(id);
      if (t) t.cleared = true;
      timers.delete(id);
    },
  });

  const modelMod = new vm.SourceTextModule(await readFile(web("js/auto-research-model.js"), "utf8"), {
    context,
    identifier: web("js/auto-research-model.js").href,
  });
  await modelMod.link(async () => { throw new Error("unexpected import"); });
  await modelMod.evaluate();

  const stubs = {
    "./dom.js": { h: (tag, attrs, ...children) => makeElement(tag, attrs || {}, children) },
    "./i18n.js": { t: (k, vars) => (vars ? `${k}:${JSON.stringify(vars)}` : k) },
    "./icons.js": { icon: (name) => makeElement("i", { "data-icon": name }) },
    "./api.js": {
      api: {
        autoResearchGet: async () => ({ enabled: false, run: null, rounds: [], metrics: [] }),
        autoResearchStart: async () => ({ ok: true, run: null }),
        autoResearchUpdateConfig: async () => ({ ok: true, run: null }),
        autoResearchAction: async () => ({ ok: true }),
        createUnit: async (body) => ({ unit: { uid: "T-9001", type: body.type, title: body.title, status: body.status } }),
        units: async () => ({ units: [] }),
        ...apiImpl,
      },
    },
    "./components.js": {
      toast: (msg, kind) => toasts.push({ msg, kind }),
      openModal: (opts) => {
        const entry = { ...opts, closed: false, close() { this.closed = true; } };
        modals.push(entry);
        return entry;
      },
    },
  };

  const cfgMod = new vm.SourceTextModule(await readFile(web("js/plugin-configs.js"), "utf8"), {
    context,
    identifier: web("js/plugin-configs.js").href,
  });
  await cfgMod.link(async () => { throw new Error("unexpected import"); });
  await cfgMod.evaluate();

  const modalMod = new vm.SourceTextModule(await readFile(web("js/auto-research-setup-modal.js"), "utf8"), {
    context,
    identifier: web("js/auto-research-setup-modal.js").href,
  });
  await modalMod.link(async (spec) => {
    if (spec === "./auto-research-model.js") return modelMod;
    if (spec === "./plugin-configs.js") return cfgMod;
    const exp = stubs[spec];
    if (!exp) throw new Error(`No stub for ${spec}`);
    return new vm.SyntheticModule(Object.keys(exp), function () {
      for (const [k, v] of Object.entries(exp)) this.setExport(k, v);
    }, { context });
  });
  await modalMod.evaluate();

  const uiMod = new vm.SourceTextModule(await readFile(web("js/auto-research-ui.js"), "utf8"), {
    context,
    identifier: web("js/auto-research-ui.js").href,
  });
  await uiMod.link(async (spec) => {
    if (spec === "./auto-research-model.js") return modelMod;
    if (spec === "./auto-research-setup-modal.js") return modalMod;
    const exp = stubs[spec];
    if (!exp) throw new Error(`No stub for ${spec}`);
    return new vm.SyntheticModule(Object.keys(exp), function () {
      for (const [k, v] of Object.entries(exp)) this.setExport(k, v);
    }, { context });
  });
  await uiMod.evaluate();

  const flush = () => new Promise((r) => setImmediate(r));
  return { ui: uiMod.namespace, modals, toasts, dispatchedEvents, timers, fakeWindow, CustomEvent: FakeCustomEvent, flush, store };
}

test("sessionOwnsAutoResearch matches active_session_id and round session/judge ids only", () => {
  assert.equal(sessionOwnsAutoResearch(null, { active_session_id: "s1" }, []), false);
  assert.equal(sessionOwnsAutoResearch({ id: "s1" }, null, [{ session_id: "s1" }]), false);
  assert.equal(sessionOwnsAutoResearch({ id: "s1" }, { active_session_id: "s1" }, []), true);
  assert.equal(sessionOwnsAutoResearch({ id: "s2" }, { active_session_id: "s1" }, [{ round_index: 1, session_id: "s2" }]), true);
  assert.equal(sessionOwnsAutoResearch({ id: "s3" }, { active_session_id: "s1" }, [{ round_index: 1, judge_session_id: "s3" }]), true);
  assert.equal(sessionOwnsAutoResearch({ id: "s4" }, { active_session_id: "s1" }, [{ round_index: 1, session_id: "s2", judge_session_id: "s3" }]), false);
});

test("isAutoResearchNonTerminal covers all active/waiting/paused states", () => {
  for (const status of ["proposing", "screening", "evaluating", "judging", "waiting_human", "paused"]) {
    assert.equal(isAutoResearchNonTerminal({ status }), true, status);
  }
  for (const status of ["completed", "stopped", "idle", ""]) {
    assert.equal(isAutoResearchNonTerminal({ status }), false, status);
  }
  assert.equal(isAutoResearchNonTerminal(null), false);
});

test("buildSessionAutoResearchStrip hides with zero calls when unbound and shows only when session owns loop", async () => {
  const calls = [];
  const sampleRun = {
    run_id: "ar_1",
    status: "evaluating",
    current_round: 2,
    incumbent_score: 1.2,
    best_score: 1.18,
    active_session_id: "s_owner",
    config: { metric: "val_bpb", direction: "lower_is_better", baseline_score: 1.25, target_score: 1.1, budget: { max_rounds: 8 } },
  };
  const h = await createUiHarness({
    apiImpl: {
      autoResearchGet: async (uid) => {
        calls.push(uid);
        return {
          enabled: true,
          run: sampleRun,
          rounds: [{ round_index: 1, variant: "v1", verdict: "keep", prev_score: 1.25, score: 1.2, session_id: "s_worker", judge_session_id: "s_judge" }],
          metrics: [{ round: 1, metric: "val_bpb", direction: "lower_is_better", score: 1.2, verdict: "keep" }],
        };
      },
    },
  });
  const ctx = { S: { project: { id: "p1" }, units: [] } };

  const unbound = h.ui.buildSessionAutoResearchStrip(ctx, { id: "s_plain", task_ref: "" });
  assert.equal(unbound.hidden, true);
  await h.flush();
  assert.equal(calls.length, 0);

  const other = h.ui.buildSessionAutoResearchStrip(ctx, { id: "s_unrelated", task_ref: "T-0001" });
  other.isConnected = true;
  await h.flush();
  assert.equal(other.hidden, true);
  assert.equal(other.children.length, 0);
  assert.equal(h.timers.size, 0);

  const judge = h.ui.buildSessionAutoResearchStrip(ctx, { id: "s_judge", task_ref: "T-0001" });
  judge.isConnected = true;
  await h.flush();
  assert.equal(judge.hidden, false);
  const progressBars = judge.querySelectorAll((n) => n.attrs?.role === "progressbar");
  assert.equal(progressBars.length, 1);
  assert.equal(h.timers.size, 1);
  const [timer] = [...h.timers.values()];
  assert.equal(timer.ms, AUTO_RESEARCH_POLL_MS);

  // Disconnecting the host clears its polling interval on the next tick.
  judge.isConnected = false;
  timer.fn();
  assert.equal(h.timers.size, 0);
});

test("buildAutoResearchStrip polls only non-terminal runs while connected", async () => {
  let status = "proposing";
  const h = await createUiHarness({
    apiImpl: {
      autoResearchGet: async () => ({
        enabled: true,
        run: { run_id: "ar_2", status, current_round: 1, incumbent_score: 0.7, config: { metric: "acc", budget: { max_rounds: 5 } } },
        rounds: [],
        metrics: [],
      }),
    },
  });
  const strip = h.ui.buildAutoResearchStrip({ S: { project: { id: "p1" }, units: [] } }, { uid: "T-0100", type: "task" });
  strip.isConnected = true;
  await h.flush();
  assert.equal(strip.hidden, false);
  assert.equal(h.timers.size, 1);

  status = "completed";
  h.fakeWindow.dispatchEvent(new h.CustomEvent("ark:auto-research-changed", { detail: { uid: "T-0100" } }));
  await h.flush();
  assert.equal(h.timers.size, 0);
});

test("openSessionAutoResearchFlow hot-updates existing runs via /config and starts new runs via /auto-research", async () => {
  const getCalls = [];
  const startCalls = [];
  const updateCalls = [];
  const createCalls = [];
  const actionCalls = [];
  const existingRun = {
    run_id: "ar_9",
    status: "paused",
    current_round: 3,
    config: {
      metric: "p95_ms",
      direction: "lower_is_better",
      eval_command: "bash bench.sh",
      baseline_score: 50,
      target_score: 25,
      editable_paths: ["internal/"],
      readonly_paths: ["bench.sh"],
      eval_timeout_sec: 90,
      budget: { max_rounds: 6, max_gpu_hours: 2, max_tokens: 500000, stall_window: 3, delta: 0.01, beta0: 0, beta1: 0.5, b_min: 1, b_max: 2 },
    },
  };
  const h = await createUiHarness({
    apiImpl: {
      autoResearchGet: async (uid) => {
        getCalls.push(uid);
        return { enabled: true, run: existingRun, rounds: [], metrics: [] };
      },
      autoResearchStart: async (uid, payload) => {
        startCalls.push({ uid, payload });
        return { ok: true, run: { run_id: "ar_new", status: "proposing", active_session_id: payload.session_id || "", config: payload } };
      },
      autoResearchUpdateConfig: async (uid, payload) => {
        updateCalls.push({ uid, payload });
        return { ok: true, run: { ...existingRun, config: { ...existingRun.config, ...payload } } };
      },
      autoResearchAction: async (uid, action, body) => {
        actionCalls.push({ uid, action, body });
        return { ok: true };
      },
      createUnit: async (body) => {
        createCalls.push(body);
        return { unit: { uid: "T-7777", type: body.type, title: body.title, status: body.status } };
      },
    },
  });
  const ctx = { S: { project: { id: "p1" }, units: [{ uid: "T-0002", type: "task", title: "Existing task" }] } };

  // 1) Bound session with existing run opens setup modal in hot-update mode (calls /config, NOT /auto-research).
  await h.ui.openSessionAutoResearchFlow(ctx, { id: "s_bound", task_ref: "T-0002" });
  assert.deepEqual(getCalls, ["T-0002"]);
  assert.equal(h.modals.length, 1);
  assert.equal(h.modals[0].title, "auto_research.setup.title");
  const m0 = h.modals[0].body;
  assert.equal(m0.querySelectorAll((n) => n.attrs?.["data-ar-update-note"] === "ar_9").length, 1);
  assert.equal(m0.querySelectorAll((n) => n.tagName === "INPUT" && n.disabled).length, 2); // metric & editable_paths
  assert.equal(m0.querySelectorAll((n) => n.tagName === "SELECT" && n.disabled).length, 1); // direction
  assert.equal(m0.querySelectorAll((n) => n.attrs?.["data-ar-advanced"] === "1").length, 1);
  const stallIn = m0.querySelectorAll((n) => n.attrs?.["data-ar-field"] === "stall_window")[0];
  const maxTokField = m0.querySelectorAll((n) => n.className === "ar-field" && n.children[0]?.textContent === "auto_research.setup.max_tokens")[0];
  assert.ok(maxTokField);
  const maxTokIn = maxTokField.children[1];
  assert.equal(maxTokIn.value, "0.5");
  assert.equal(maxTokIn.attrs?.min, "0");
  assert.equal(maxTokIn.attrs?.step, "0.5");
  assert.equal(maxTokField.children[2]?.textContent, "auto_research.setup.max_tokens_hint");
  stallIn.value = "0";
  const allowTune = m0.querySelectorAll((n) => n.attrs?.["data-ar-field"] === "allow_stall_and_tuning")[0];
  allowTune.checked = true;
  // Clicking a preset must NOT clear agent_permissions checkboxes and resets max_tokens to "0".
  const presetBtn = m0.querySelectorAll((n) => String(n.className || "").includes("btn sm ghost"))[0];
  presetBtn.onclick();
  assert.equal(allowTune.checked, true);
  assert.equal(maxTokIn.value, "0");
  // Negative M value is rejected without calling API.
  maxTokIn.value = "-1";
  await h.modals[0].actions[1].onClick();
  assert.equal(updateCalls.length, 0);
  // Restore stall_window=0, enter 1.5M, and clear target_score before saving.
  stallIn.value = "0";
  maxTokIn.value = "1.5";
  const targetIn = m0.querySelectorAll((n) => n.attrs?.placeholder === "auto_research.setup.optional")[0];
  targetIn.value = "";
  await h.modals[0].actions[1].onClick();
  assert.equal(startCalls.length, 0);
  assert.equal(updateCalls.length, 1);
  assert.equal(updateCalls[0].uid, "T-0002");
  assert.equal(updateCalls[0].payload.run_id, "ar_9");
  assert.equal(updateCalls[0].payload.budget.max_tokens, 1500000);
  assert.equal(updateCalls[0].payload.budget.stall_window, 0);
  assert.equal(updateCalls[0].payload.target_score, null);
  assert.equal("metric" in updateCalls[0].payload, false);
  assert.equal("create_worktree" in updateCalls[0].payload, false);
  assert.deepEqual(JSON.parse(JSON.stringify(updateCalls[0].payload.agent_permissions)), {
    allow_stall_and_tuning: true,
    allow_budget_and_target: false,
  });
  assert.equal(h.toasts[0].msg, "auto_research.toast.updated");
  assert.ok(h.dispatchedEvents.some((e) => e.type === "ark:auto-research-changed" && e.detail.uid === "T-0002"));

  // Hot-updating a paused run preserves its paused status (does not silently unpause to proposing).
  const pausedModeSel = h.ui.buildSessionModeSelect(ctx, { id: "s_bound", task_ref: "T-0002" });
  assert.equal(pausedModeSel.children[0].selected, true);

  // 2) Unbound session opens guide modal; typing a new title creates a task then opens create setup modal (calls /auto-research).
  await h.ui.openSessionAutoResearchFlow(ctx, { id: "s_free", task_ref: "" });
  assert.equal(h.modals.length, 2);
  assert.equal(h.modals[1].title, "auto_research.bind.title");
  const titleIn = h.modals[1].body.querySelectorAll((n) => n.attrs?.type === "text")[0];
  titleIn.value = "Latency experiment";
  await h.modals[1].actions[1].onClick();
  assert.deepEqual(JSON.parse(JSON.stringify(createCalls)), [{ type: "task", title: "Latency experiment", status: "active" }]);
  assert.equal(h.modals.length, 3);
  assert.equal(h.modals[2].title, "auto_research.setup.title");
  const newTokField = h.modals[2].body.querySelectorAll((n) => n.className === "ar-field" && n.children[0]?.textContent === "auto_research.setup.max_tokens")[0];
  assert.equal(newTokField.children[1].value, "0");
  await h.modals[2].actions[1].onClick();
  assert.equal(startCalls.length, 1);
  assert.equal(startCalls[0].uid, "T-7777");
  assert.equal(startCalls[0].payload.session_id, "s_free");
  assert.equal(startCalls[0].payload.budget.max_tokens, 0);
  assert.deepEqual(JSON.parse(JSON.stringify(startCalls[0].payload.agent_permissions)), {
    allow_stall_and_tuning: false,
    allow_budget_and_target: false,
  });

  // Mode select now shows RRSI for s_free (status=proposing); switching to normal pauses it.
  const modeSel = h.ui.buildSessionModeSelect(ctx, { id: "s_free", task_ref: "T-7777" });
  assert.equal(modeSel.children[1].selected, true);
  modeSel.value = "normal";
  await modeSel.onchange({ target: { value: "normal" } });
  assert.deepEqual(JSON.parse(JSON.stringify(actionCalls)), [{ uid: "T-7777", action: "pause", body: {} }]);

  // 3) Cross-project session disables RRSI option and ignores flow invocation.
  const crossSel = h.ui.buildSessionModeSelect(ctx, { id: "s_other_proj", project_id: "p2", task_ref: "T-0099" }, { crossProject: true });
  assert.equal(crossSel.children[1].disabled, true);
  await h.ui.openSessionAutoResearchFlow(ctx, { id: "s_other_proj", project_id: "p2", task_ref: "T-0099" });
  assert.equal(h.modals.length, 3);
});

test("session-sidebar.js, session-workspace.js, app.css, and sw.js wire T-1109 cleanly", async () => {
  const [sidebar, workspace, appCss, sw] = await Promise.all([
    readFile(web("js/session-sidebar.js"), "utf8"),
    readFile(web("js/session-workspace.js"), "utf8"),
    readFile(web("css/app.css"), "utf8"),
    readFile(web("sw.js"), "utf8"),
  ]);

  assert.match(sidebar, /import\s*\{\s*pluginSessionComposerModeControl\s*\}\s*from\s*"\.\/plugin-host\.js"/);
  assert.match(sidebar, /\["session\.composer\.sel_access",\s*accessSel\]/);
  assert.match(sidebar, /modeSel \? \["auto_research\.mode\.label",\s*modeSel\] : null/);
  assert.match(sidebar, /"data-ssb-active-legacy-worker":\s*""[\s\S]*?workerSel/);
  assert.match(appCss, /\.sw-config-grid\.compact\{grid-template-columns:repeat\(2,minmax\(0,1fr\)\)\}/);

  assert.match(workspace, /pluginSessionComposerModeControl,\s*pluginSessionDetailsSlots/);
  assert.match(workspace, /configField\("auto_research\.mode\.label",\s*modeEl\)/);
  assert.match(workspace, /pluginSessionDetailsSlots\(session,\s*ctx\)/);

  const ver = sw.match(/const CACHE_VERSION = "ark-shell-v(\d+)";/);
  assert.ok(ver && Number(ver[1]) >= 870, `expected sw.js >= v870, got ${ver?.[0]}`);
  assert.match(sw, /"\.\/js\/auto-research-setup-modal\.js"/);
  assert.match(sw, /"\.\/js\/plugin-auto-research\.js"/);
});

test("renderConvergenceChart toggles discarded points in place and handles all-discarded empty state", async () => {
  const apiCalls = [];
  const h = await createUiHarness({
    apiImpl: { autoResearchGet: async (uid) => { apiCalls.push(uid); return { enabled: false }; } },
  });
  const cleanCard = h.ui.renderConvergenceChart([{ round: 1, metric: "val_bpb", score: 1.2, verdict: "keep" }]);
  assert.equal(cleanCard.querySelectorAll((n) => n.attrs?.["data-ar-chart-toggle"] === "1").length, 0);

  const mixedEntries = [
    { round: 5, metric: "val_bpb", direction: "lower_is_better", score: 1.19, verdict: "keep" },
    { round: 9, metric: "val_bpb", direction: "lower_is_better", score: 999, verdict: "discard" },
    { round: 1, metric: "val_bpb", direction: "lower_is_better", score: 1.24, verdict: "keep" },
  ];
  const card = h.ui.renderConvergenceChart(mixedEntries);
  assert.deepEqual(card.querySelectorAll((n) => n.tagName === "TITLE").map((n) => n.textContent), [
    "R1: 1.24 (keep)",
    "R5: 1.19 (keep)",
  ]);
  let toggle = card.querySelectorAll((n) => n.attrs?.["data-ar-chart-toggle"] === "1")[0];
  assert.ok(toggle);
  assert.equal(toggle.textContent, 'auto_research.chart.hidden_discarded:{"n":1}');
  assert.equal(toggle.attrs["aria-pressed"], "false");

  toggle.onclick();
  assert.deepEqual(card.querySelectorAll((n) => n.tagName === "TITLE").map((n) => n.textContent), [
    "R1: 1.24 (keep)",
    "R5: 1.19 (keep)",
    "R9: 999.0 (discard)",
  ]);
  toggle = card.querySelectorAll((n) => n.attrs?.["data-ar-chart-toggle"] === "1")[0];
  assert.equal(toggle.textContent, 'auto_research.chart.hide_discarded:{"n":1}');
  assert.equal(toggle.attrs["aria-pressed"], "true");

  toggle.onclick();
  assert.equal(card.querySelectorAll((n) => n.tagName === "CIRCLE").length, 2);
  assert.equal(apiCalls.length, 0);

  const allDiscardCard = h.ui.renderConvergenceChart([
    { round: 1, metric: "val_bpb", direction: "lower_is_better", score: 999, verdict: "discard" },
    { round: 2, metric: "val_bpb", direction: "lower_is_better", score: 500, verdict: "rejected" },
  ]);
  assert.equal(allDiscardCard.querySelectorAll((n) => n.className === "ar-chart-empty").length, 1);
  assert.equal(allDiscardCard.querySelectorAll((n) => n.tagName === "CIRCLE").length, 0);
  toggle = allDiscardCard.querySelectorAll((n) => n.attrs?.["data-ar-chart-toggle"] === "1")[0];
  assert.ok(toggle);
  assert.equal(toggle.textContent, 'auto_research.chart.hidden_discarded:{"n":2}');

  toggle.onclick();
  assert.equal(allDiscardCard.querySelectorAll((n) => n.className === "ar-chart-empty").length, 0);
  assert.equal(allDiscardCard.querySelectorAll((n) => n.tagName === "CIRCLE").length, 2);
  assert.equal(apiCalls.length, 0);
});

test("expanded round card renders rich metadata and legacy hint shows only on markdown fallback", async () => {
  const mkResp = (metricsSource, legacyCount) => ({
    enabled: true,
    metrics_source: metricsSource,
    legacy_metrics_count: legacyCount,
    run: {
      run_id: "ar_ui",
      status: "completed",
      current_round: 1,
      incumbent_score: 1.2,
      best_score: 1.2,
      config: { metric: "val_bpb", direction: "lower_is_better", baseline_score: 1.25, budget: { max_rounds: 5 } },
    },
    rounds: [{
      round_index: 1,
      variant: "r1_rich",
      verdict: "keep",
      prev_score: 1.25,
      score: 1.2,
      gpu_job_id: "gpu_99",
      changed_files: ["a.py", "b.py", "c.py"],
      hypothesis: "Warmup schedule",
      diff_summary: "linear warmup 200 steps",
      gpu_hours: 0.75,
      tokens_spent: 42000,
      stop_reason: "target_reached",
      stderr_tail: "minor warning line",
    }],
    metrics: [{ round: 1, metric: "val_bpb", direction: "lower_is_better", score: 1.2, verdict: "keep" }],
  });

  let resp = mkResp("markdown", 4);
  const h = await createUiHarness({ apiImpl: { autoResearchGet: async () => resp } });
  const ctx = { S: { project: { id: "p1" }, units: [] } };
  const strip = h.ui.buildAutoResearchStrip(ctx, { uid: "T-1116", type: "task" });
  strip.isConnected = true;
  await h.flush();

  const legacyHints = strip.querySelectorAll((n) => n.attrs?.["data-ar-legacy-hint"] === "1");
  assert.equal(legacyHints.length, 1);
  assert.equal(legacyHints[0].textContent, 'auto_research.chart.legacy_filtered:{"n":4}');

  const toggleRounds = strip.querySelectorAll((n) => String(n.className || "").includes("ar-rounds-toggle"))[0];
  toggleRounds.onclick();
  const chips = strip.querySelectorAll((n) => String(n.className || "").includes("ar-round-chip")).map((n) => n.textContent);
  assert.ok(chips.includes("gpu_99"));
  assert.ok(chips.includes('auto_research.rounds.files_changed:{"n":3}'));
  assert.ok(chips.some((c) => c.includes("0.75 GPUh")));
  assert.ok(chips.some((c) => c.includes("tok")));
  const descs = strip.querySelectorAll((n) => String(n.className || "").includes("ar-round-desc")).map((n) => n.textContent);
  assert.deepEqual(descs, ["Warmup schedule", "linear warmup 200 steps"]);
  assert.equal(strip.querySelectorAll((n) => String(n.className || "").includes("ar-round-stop"))[0].textContent, "target_reached");
  const details = strip.querySelectorAll((n) => n.tagName === "DETAILS");
  assert.equal(details.length, 1);
  assert.equal(details[0].querySelectorAll((n) => n.tagName === "PRE")[0].textContent, "minor warning line");

  resp = mkResp("rounds", 4);
  h.fakeWindow.dispatchEvent(new h.CustomEvent("ark:auto-research-changed", { detail: { uid: "T-1116" } }));
  await h.flush();
  assert.equal(strip.querySelectorAll((n) => n.attrs?.["data-ar-legacy-hint"] === "1").length, 0);
});
