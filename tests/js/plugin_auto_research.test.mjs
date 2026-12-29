// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/plugin_auto_research.test.mjs
// Tests for T-1127 (D-0962): Official built-in Auto-Research (RRSI) Cordis plugin,
// account-synced default config schema (including explicit defaultStallWindow=0),
// setup modal default inheritance vs hot-update isolation, and plugins-panel UI.

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import {
  AUTO_RESEARCH_PLUGIN_ID,
  OFFICIAL_PLUGIN_SCHEMAS,
  computeConfigOverrides,
  getOfficialPluginSchema,
  isDefaultConfigValue,
  normalizeConfigPropValue,
  readPluginConfigOverrides,
  resolvePluginConfig,
  writePluginConfigOverride,
} from "../../ark_studio/web/js/plugin-configs.js";

const WEB = new URL("../../ark_studio/web/js/", import.meta.url);

function memStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    _map: map,
  };
}

class FakeElement {
  constructor(tag) {
    this.tagName = String(tag || "div").toUpperCase();
    this.attrs = {};
    this.dataset = {};
    this.children = [];
    this.style = {};
    this.hidden = false;
    this.value = "";
    this.checked = false;
    this.disabled = false;
    this.selected = false;
    this.textContent = "";
    this.isConnected = true;
    this._className = "";
    this._listeners = new Map();
    const el = this;
    this.classList = {
      add(...names) { el._className = [...new Set([...el._className.split(" ").filter(Boolean), ...names])].join(" "); },
      remove(...names) { el._className = el._className.split(" ").filter((n) => n && !names.includes(n)).join(" "); },
      toggle(name, on) { if (on ?? !this.contains(name)) this.add(name); else this.remove(name); },
      contains(name) { return el._className.split(" ").includes(name); },
    };
  }
  get className() { return this._className; }
  set className(v) { this._className = String(v || ""); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === "class") this._className = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  appendChild(c) { if (c != null && c !== false) this.children.push(c); return c; }
  append(...cs) { for (const c of cs) this.appendChild(c); }
  replaceChildren(...cs) { this.children = cs.flat().filter((c) => c != null && c !== false); }
  closest() { return null; }
  addEventListener(type, fn) {
    if (!this._listeners.has(type)) this._listeners.set(type, []);
    this._listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    this._listeners.set(type, (this._listeners.get(type) || []).filter((f) => f !== fn));
  }
  dispatchEvent(ev) {
    const event = { target: this, stopPropagation() {}, preventDefault() {}, ...ev };
    for (const fn of [...(this._listeners.get(event.type) || [])]) fn(event);
    if (typeof this[`on${event.type}`] === "function") this[`on${event.type}`](event);
    return event;
  }
  get text() {
    return [this.textContent, ...this.children.map((c) => (c instanceof FakeElement ? c.text : String(c?.textContent ?? c ?? "")))].join(" ");
  }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const ch of this.children) if (ch instanceof FakeElement) ch.findAll(pred, out);
    return out;
  }
  findOne(pred) {
    return this.findAll(pred)[0] || null;
  }
}

function makeH() {
  return (tag, props = {}, ...children) => {
    const el = new FakeElement(tag);
    for (const [k, v] of Object.entries(props || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k === "class") el.className = v;
      else if (k === "style" && typeof v === "object") Object.assign(el.style, v);
      else if (k === "dataset" && typeof v === "object") Object.assign(el.dataset, v);
      else if (k === "hidden") el.hidden = Boolean(v);
      else if (k === "checked") el.checked = Boolean(v);
      else if (k === "disabled") el.disabled = Boolean(v);
      else if (k === "selected") el.selected = Boolean(v);
      else if (k === "value") el.value = String(v);
      else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
      else el.setAttribute(k, v);
    }
    for (const c of children.flat(Infinity)) {
      if (c === undefined || c === null || c === false) continue;
      if (typeof c === "string" || typeof c === "number") {
        el.textContent += String(c);
        el.children.push({ textContent: String(c) });
      } else {
        el.children.push(c);
      }
    }
    return el;
  };
}

function synth(context, exportsObj) {
  return new vm.SyntheticModule(Object.keys(exportsObj), function () {
    for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
  }, { context });
}

test("T-1127: OFFICIAL_PLUGIN_SCHEMAS['auto-research'] preserves explicit defaultStallWindow=0 and validates all 8 props", () => {
  const schema = getOfficialPluginSchema(AUTO_RESEARCH_PLUGIN_ID);
  assert.ok(schema);
  assert.equal(schema, OFFICIAL_PLUGIN_SCHEMAS["auto-research"]);
  assert.deepEqual(Object.keys(schema.properties), [
    "defaultStallWindow",
    "defaultMaxRounds",
    "defaultMaxGPUHours",
    "defaultMaxTokensM",
    "defaultDelta",
    "defaultAutoApproveRounds",
    "defaultAllowStallAndTuning",
    "defaultAllowBudgetAndTarget",
  ]);

  const stallProp = schema.properties.defaultStallWindow;
  assert.equal(stallProp.default, 3);
  assert.equal(stallProp.min, 0);
  assert.equal(normalizeConfigPropValue(stallProp, 0), 0);
  assert.equal(normalizeConfigPropValue(stallProp, "0"), 0);
  assert.equal(normalizeConfigPropValue(stallProp, "-0"), 0);
  assert.equal(normalizeConfigPropValue(stallProp, ""), 3);
  assert.equal(normalizeConfigPropValue(stallProp, "   "), 3);
  assert.equal(isDefaultConfigValue(stallProp, 0), false);
  assert.equal(isDefaultConfigValue(stallProp, 3), true);

  const overrides = computeConfigOverrides({
    defaultStallWindow: 0,
    defaultMaxRounds: 10,
    defaultMaxGPUHours: 8,
    defaultMaxTokensM: 0,
    defaultDelta: 0,
    defaultAutoApproveRounds: false,
    defaultAllowStallAndTuning: true,
    defaultAllowBudgetAndTarget: false,
  }, schema);
  assert.deepEqual(overrides, {
    defaultStallWindow: 0,
    defaultDelta: 0,
    defaultAutoApproveRounds: false,
    defaultAllowStallAndTuning: true,
  });

  const store = memStorage();
  writePluginConfigOverride(AUTO_RESEARCH_PLUGIN_ID, "defaultStallWindow", 0, schema, store);
  assert.deepEqual(readPluginConfigOverrides(AUTO_RESEARCH_PLUGIN_ID, store), { defaultStallWindow: 0 });
  assert.equal(resolvePluginConfig(AUTO_RESEARCH_PLUGIN_ID, schema, store).defaultStallWindow, 0);
  writePluginConfigOverride(AUTO_RESEARCH_PLUGIN_ID, "defaultStallWindow", 3, schema, store);
  assert.deepEqual(readPluginConfigOverrides(AUTO_RESEARCH_PLUGIN_ID, store), {});
});

test("T-1127: plugin-auto-research defaults ON, registers all Cordis surfaces, and disposes cleanly when toggled OFF", async () => {
  const store = memStorage();
  const openedModals = [];
  const context = vm.createContext({
    console, Date, Math, JSON, Number, String, Boolean, Array, Object, Set, Map, Promise, Error, RegExp,
    localStorage: store,
  });
  const coreMod = new vm.SourceTextModule(await readFile(new URL("plugin-core.js", WEB), "utf8"), { context });
  await coreMod.link(() => { throw new Error("unexpected"); });
  await coreMod.evaluate();
  const cfgMod = new vm.SourceTextModule(await readFile(new URL("plugin-configs.js", WEB), "utf8"), { context });
  await cfgMod.link(() => { throw new Error("unexpected"); });
  await cfgMod.evaluate();
  const pluginMod = new vm.SourceTextModule(await readFile(new URL("plugin-auto-research.js", WEB), "utf8"), { context });
  const stubs = {
    "./i18n.js": { t: (k) => k },
    "./auto-research-ui.js": {
      autoResearchLaunchAction: (_ctx, getTask) => ({ label: "rrsi-launch", task: getTask?.() }),
      buildAutoResearchStrip: (_ctx, unit) => ({ kind: "inspector-strip", uid: unit?.uid }),
      buildSessionAutoResearchStrip: (_ctx, session) => ({ kind: "session-strip", id: session?.id }),
      buildSessionModeSelect: (_ctx, session) => ({ kind: "mode-select", id: session?.id }),
      openAutoResearchSetupModal: (_ctx, unit) => { openedModals.push(unit); },
    },
  };
  await pluginMod.link((spec) => {
    if (spec === "./plugin-core.js") return coreMod;
    if (spec === "./plugin-configs.js") return cfgMod;
    if (stubs[spec]) return synth(context, stubs[spec]);
    throw new Error(`unexpected import ${spec}`);
  });
  await pluginMod.evaluate();

  const {
    AUTO_RESEARCH_ENABLED_KEY,
    isAutoResearchEnabled,
    setAutoResearchEnabled,
    getAutoResearchDefaults,
    syncAutoResearchPlugin,
  } = pluginMod.namespace;
  const { pluginRegistry } = coreMod.namespace;

  // Defaults ON with no localStorage entry.
  assert.equal(isAutoResearchEnabled(store), true);
  assert.equal(getAutoResearchDefaults(store).defaultStallWindow, 3);

  const scope = syncAutoResearchPlugin({ S: { units: [], detail: null } }, { registry: pluginRegistry, storage: store });
  assert.ok(scope);
  assert.equal(pluginRegistry.getCommands({ unitType: "task" }).length, 1);
  assert.equal(pluginRegistry.getCommand("auto-research.setup").id, "auto-research.setup");
  assert.equal(pluginRegistry.getMenus("node/context", { unitType: "task", crossProject: false }).length, 1);
  assert.equal(pluginRegistry.getMenus("node/context", { unitType: "experiment", crossProject: false }).length, 1);
  assert.equal(pluginRegistry.getMenus("node/context", { unitType: "claim", crossProject: false }).length, 0);
  assert.equal(pluginRegistry.getMenus("node/context", { unitType: "task", crossProject: true }).length, 0);
  assert.equal(pluginRegistry.getMenus("node/context", { unitType: "task", crossProject: false })[0].id, "auto-research-setup");
  assert.equal(pluginRegistry.getSlots("inspector.body", { unitType: "task" }).length, 1);
  assert.equal(pluginRegistry.getSlots("inspector.body", { unitType: "task" })[0].bare, true);
  assert.equal(pluginRegistry.getSlots("inspector.body", { unitType: "note" }).length, 0);
  assert.equal(pluginRegistry.getSlots("session/composerMode").length, 1);
  assert.equal(pluginRegistry.getSlots("session/details").length, 1);
  assert.equal(pluginRegistry.getSlots("tasks/launchAction").length, 1);

  // Menu handler opens setup modal for task.
  pluginRegistry.getMenus("node/context", { unitType: "task", crossProject: false })[0].handler({ uid: "T-1127", type: "task" });
  assert.deepEqual(openedModals.map((u) => u.uid), ["T-1127"]);

  // Toggle OFF persists "0" and disposes Scope with zero residue.
  assert.equal(setAutoResearchEnabled(false, store), false);
  assert.equal(store.getItem(AUTO_RESEARCH_ENABLED_KEY), "0");
  assert.equal(isAutoResearchEnabled(store), false);
  assert.equal(syncAutoResearchPlugin({ S: {} }, { registry: pluginRegistry, storage: store }), null);
  assert.deepEqual(JSON.parse(JSON.stringify(pluginRegistry.snapshot())), {
    commands: 0, menus: 0, keybindings: 0, statusBar: 0, slots: 0,
    navTabs: 0, homeWidgets: 0, views: 0, viewsContainers: 0, configs: 0, scopes: 0,
  });

  // Toggle back ON removes key and restores all registrations.
  assert.equal(setAutoResearchEnabled(true, store), true);
  assert.equal(store.getItem(AUTO_RESEARCH_ENABLED_KEY), null);
  assert.ok(syncAutoResearchPlugin({ S: {} }, { registry: pluginRegistry, storage: store }));
  assert.equal(pluginRegistry.getSlots("session/composerMode").length, 1);
  assert.equal(pluginRegistry.getSlots("session/details").length, 1);
  assert.equal(pluginRegistry.getSlots("tasks/launchAction").length, 1);
});

test("T-1127: setup modal inherits plugin defaults (incl. stall_window=0) for new runs and ignores them on hot-update", async () => {
  const store = memStorage();
  const modals = [];
  const context = vm.createContext({
    console, Date, Math, JSON, Number, String, Boolean, Array, Object, Set, Map, Promise, Error, RegExp,
    localStorage: store,
    Element: FakeElement,
  });
  const modelMod = new vm.SourceTextModule(await readFile(new URL("auto-research-model.js", WEB), "utf8"), { context });
  await modelMod.link(() => { throw new Error("unexpected"); });
  await modelMod.evaluate();
  const cfgMod = new vm.SourceTextModule(await readFile(new URL("plugin-configs.js", WEB), "utf8"), { context });
  await cfgMod.link(() => { throw new Error("unexpected"); });
  await cfgMod.evaluate();
  const modalMod = new vm.SourceTextModule(await readFile(new URL("auto-research-setup-modal.js", WEB), "utf8"), { context });
  const startPayloads = [];
  const stubs = {
    "./dom.js": { h: makeH() },
    "./i18n.js": { t: (k) => k },
    "./api.js": {
      api: {
        autoResearchStart: async (uid, payload) => { startPayloads.push({ uid, payload }); return { ok: true }; },
        autoResearchUpdateConfig: async () => ({ ok: true }),
      },
    },
    "./components.js": {
      toast() {},
      openModal: (opts) => {
        const entry = { ...opts, close() { this.closed = true; } };
        modals.push(entry);
        return entry;
      },
    },
  };
  await modalMod.link((spec) => {
    if (spec === "./auto-research-model.js") return modelMod;
    if (spec === "./plugin-configs.js") return cfgMod;
    if (stubs[spec]) return synth(context, stubs[spec]);
    throw new Error(`unexpected import ${spec}`);
  });
  await modalMod.evaluate();

  const schema = cfgMod.namespace.getOfficialPluginSchema("auto-research");
  assert.equal(schema.properties.defaultMaxTokensM.default, 0);
  assert.equal(schema.properties.defaultMaxTokensM.min, 0);
  assert.equal(schema.properties.defaultMaxTokensM.max, 100000);
  assert.equal(schema.properties.defaultMaxTokensM.step, 0.5);

  const byField = (root, name) => root.findOne((el) => el.getAttribute("data-ar-field") === name);
  const findInputByLabel = (root, labelKey) => root.findOne((el) => el.classList.contains("ar-field") && el.children[0]?.textContent?.trim() === labelKey)?.children[1];

  // Legacy defaultMaxTokens: 2000000 in storage must be ignored (never misread as 2,000,000M).
  store.setItem("ark.pluginConfigs.v1", JSON.stringify({ "auto-research": { defaultMaxTokens: 2000000 } }));
  assert.equal(cfgMod.namespace.resolvePluginConfig("auto-research", schema, store).defaultMaxTokensM, 0);
  modalMod.namespace.openAutoResearchSetupModal({ S: {} }, { uid: "T-2000", type: "task" });
  assert.equal(findInputByLabel(modals[0].body, "auto_research.setup.max_tokens").value, "0");
  await modals[0].actions[1].onClick();
  assert.equal(startPayloads[0].payload.budget.max_tokens, 0);

  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultStallWindow", 0, schema, store);
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultMaxRounds", 24, schema, store);
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultMaxGPUHours", 12.5, schema, store);
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultMaxTokensM", 5, schema, store);
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultDelta", 0.01, schema, store);
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultAutoApproveRounds", false, schema, store);
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultAllowStallAndTuning", true, schema, store);
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultAllowBudgetAndTarget", true, schema, store);

  // 1) New run inherits all 8 configured defaults.
  modalMod.namespace.openAutoResearchSetupModal({ S: {} }, { uid: "T-2001", type: "task" });
  const newBody = modals[1].body;
  assert.equal(byField(newBody, "stall_window").value, "0");
  assert.equal(findInputByLabel(newBody, "auto_research.setup.max_rounds").value, "24");
  assert.equal(findInputByLabel(newBody, "auto_research.setup.max_gpu_hours").value, "12.5");
  assert.equal(findInputByLabel(newBody, "auto_research.setup.max_tokens").value, "5");
  assert.equal(findInputByLabel(newBody, "auto_research.setup.delta").value, "0.01");
  assert.equal(byField(newBody, "allow_stall_and_tuning").checked, true);
  assert.equal(byField(newBody, "allow_budget_and_target").checked, true);
  const autoApproveChk = newBody.findAll((el) => el.tagName === "INPUT" && el.getAttribute("type") === "checkbox").at(-3);
  assert.equal(autoApproveChk.checked, false);

  await modals[1].actions[1].onClick();
  assert.equal(startPayloads[1].payload.budget.max_tokens, 5000000);

  // Clicking a preset updates preset budget fields without clobbering agent_permissions.
  const presetBtn = newBody.findAll((el) => el.tagName === "BUTTON")[1];
  presetBtn.dispatchEvent({ type: "click" });
  assert.equal(findInputByLabel(newBody, "auto_research.setup.max_tokens").value, "0");
  assert.equal(byField(newBody, "allow_stall_and_tuning").checked, true);
  assert.equal(byField(newBody, "allow_budget_and_target").checked, true);

  // 2) Hot-update ignores plugin defaults and uses existingRun.config from SQLite.
  modalMod.namespace.openAutoResearchSetupModal({ S: {} }, { uid: "T-2002", type: "task" }, {
    run_id: "ar_saved",
    current_round: 2,
    config: {
      metric: "acc",
      direction: "higher_is_better",
      eval_command: "pytest",
      baseline_score: 0.7,
      editable_paths: ["src/"],
      readonly_paths: ["tests/"],
      auto_approve_rounds: true,
      budget: { max_rounds: 6, max_gpu_hours: 3, max_tokens: 900000, delta: 0.02, stall_window: 5 },
      agent_permissions: { allow_stall_and_tuning: false, allow_budget_and_target: false },
    },
  });
  const updBody = modals[2].body;
  assert.equal(byField(updBody, "stall_window").value, "5");
  assert.equal(findInputByLabel(updBody, "auto_research.setup.max_rounds").value, "6");
  assert.equal(findInputByLabel(updBody, "auto_research.setup.max_tokens").value, "0.9");
  assert.equal(byField(updBody, "allow_stall_and_tuning").checked, false);
  assert.equal(byField(updBody, "allow_budget_and_target").checked, false);
});

test("T-1127: plugins-panel renders auto-research row, override badge, detail route, and preserves numeric 0", async () => {
  const store = memStorage();
  const winListeners = new Map();
  const fakeLocation = { hash: "#/settings/plugins" };
  const fakeHistory = { pushState: (_s, _t, url) => { fakeLocation.hash = url; } };
  const fakeWindow = {
    addEventListener(type, fn) {
      if (!winListeners.has(type)) winListeners.set(type, []);
      winListeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      winListeners.set(type, (winListeners.get(type) || []).filter((f) => f !== fn));
    },
    dispatchEvent(ev) {
      for (const fn of [...(winListeners.get(ev.type) || [])]) fn(ev);
    },
  };
  class FakeCustomEvent {
    constructor(type, init = {}) { this.type = type; this.detail = init.detail; }
  }
  const context = vm.createContext({
    console, Date, Math, JSON, Number, String, Boolean, Array, Object, Set, Map, Promise, Error, RegExp,
    localStorage: store,
    location: fakeLocation,
    history: fakeHistory,
    window: fakeWindow,
    Element: FakeElement,
    CustomEvent: FakeCustomEvent,
  });

  const cfgMod = new vm.SourceTextModule(await readFile(new URL("plugin-configs.js", WEB), "utf8"), { context });
  await cfgMod.link(() => { throw new Error("unexpected"); });
  await cfgMod.evaluate();
  const coreMod = new vm.SourceTextModule(await readFile(new URL("plugin-core.js", WEB), "utf8"), { context });
  await coreMod.link(() => { throw new Error("unexpected"); });
  await coreMod.evaluate();

  const stubs = {
    "./dom.js": { h: makeH(), clear: (el) => { el.children = []; el.textContent = ""; } },
    "./i18n.js": { t: (k, vars) => (vars ? `${k}:${JSON.stringify(vars)}` : k), getLang: () => "zh", hasKey: () => true },
    "./icons.js": { icon: (name) => makeH()("i", { dataset: { icon: name } }) },
    "./components.js": { toast() {}, openModal: () => ({ close() {} }), confirmDialog: async () => true },
    "./view-plugins.js": {
      BUILTIN_MANIFESTS: [{ id: "gitgraph", location: "right", icon: "git", version: "1", permissions: [] }],
      PLUGIN_PERMISSIONS: ["selection:read", "graph:read", "commands:register"],
      pluginTitle: (m) => m.id,
      pluginViewId: (m) => `u-${m.id}`,
      confirmMode: () => "none",
    },
    "./plugin-bundle.js": { BundleError: class extends Error {}, parseTextBundle() {}, parseZipBundle() {}, browserInflate() {} },
    "./plugin-store.js": {
      listPlugins: async () => [],
      savePlugin: async () => {},
      removePlugin: async () => {},
      userPluginsEnabled: () => false,
      setUserPluginsEnabled() {},
      persistent: async () => true,
    },
    "./plugin-host.js": {
      loadUserPlugins: async () => [],
      unregisterViewPlugin() {},
      forgetPluginData() {},
      writeGrants: { revoke() {} },
      refreshOfficialPlugins() {},
      PLUGINS_CHANGED: "ark:plugins-changed",
    },
    "./profile.js": { syncedToAccount: () => true },
    "./git-graph-model.js": { GIT_GRAPH_VIEW_ID: "gitgraph", isGitGraphEnabled: () => false },
    "./git-graph-plugin.js": { setGitGraphPluginEnabled: () => false },
    "./plugin-sticky-notes.js": { STICKY_PLUGIN_ID: "sticky-notes", isStickyNotesEnabled: () => false, setStickyNotesEnabled() {} },
    "./plugin-auto-research.js": {
      isAutoResearchEnabled: () => store.getItem("ark.plugins.official.auto-research") !== "0",
      setAutoResearchEnabled: (on) => (on ? store.removeItem("ark.plugins.official.auto-research") : store.setItem("ark.plugins.official.auto-research", "0")),
    },
    "./plugin-fallback-chain.js": {
      isFallbackChainEnabled: () => false,
      setFallbackChainEnabled() {},
    },
    "./fallback-chain-editor.js": {
      renderFallbackChainSummaryControl: () => makeH()("div"),
    },
  };

  const settingsMod = new vm.SourceTextModule(await readFile(new URL("plugin-settings-ui.js", WEB), "utf8"), { context });
  await settingsMod.link((spec) => {
    if (spec === "./plugin-configs.js") return cfgMod;
    if (spec === "./plugin-core.js") return coreMod;
    if (stubs[spec]) return synth(context, stubs[spec]);
    throw new Error(`unexpected settings import ${spec}`);
  });
  await settingsMod.evaluate();

  const panelMod = new vm.SourceTextModule(await readFile(new URL("plugins-panel.js", WEB), "utf8"), { context });
  await panelMod.link((spec) => {
    if (spec === "./plugin-configs.js") return cfgMod;
    if (spec === "./plugin-core.js") return coreMod;
    if (spec === "./plugin-settings-ui.js") return settingsMod;
    if (stubs[spec]) return synth(context, stubs[spec]);
    throw new Error(`unexpected panel import ${spec}`);
  });
  await panelMod.evaluate();

  // Seed 1 override (defaultStallWindow: 0) before rendering plugins panel.
  const schema = cfgMod.namespace.getOfficialPluginSchema("auto-research");
  cfgMod.namespace.writePluginConfigOverride("auto-research", "defaultStallWindow", 0, schema, store);

  const root = panelMod.namespace.pluginsPanel({ S: { session: { user: "alice" } } });
  const row = root.findOne((el) => el.dataset.pluginId === "auto-research");
  assert.ok(row, "auto-research row rendered");
  assert.ok(root.findOne((el) => el.dataset.pluginId === "git-graph"), "git-graph row rendered");
  assert.ok(root.findOne((el) => el.dataset.pluginId === "sticky-notes"), "sticky-notes row rendered");
  const badge = row.findOne((el) => el.dataset.pluginOverrideBadge === "auto-research");
  assert.ok(badge, "override count badge shown for explicit 0 override");
  assert.match(badge.text, /"n":1/);

  // Open detail view via chevron button and verify route + numeric 0 input handling.
  const openBtn = row.findOne((el) => el.dataset.pluginOpen === "auto-research");
  openBtn.dispatchEvent({ type: "click" });
  await new Promise((r) => setImmediate(r));
  assert.equal(fakeLocation.hash, "#/settings/plugins/auto-research");
  const detail = root.findOne((el) => el.dataset.pluginDetail === "auto-research");
  assert.ok(detail, "detail sub-view mounted");
  const stallInput = detail.findOne((el) => el.dataset.configInput === "defaultStallWindow");
  assert.equal(stallInput.value, "0");

  // Blank input restores previous committed value (0) without overwriting; setting 5 commits 5.
  stallInput.value = "   ";
  stallInput.dispatchEvent({ type: "change" });
  assert.equal(stallInput.value, "0");
  stallInput.value = "5";
  stallInput.dispatchEvent({ type: "change" });
  assert.equal(cfgMod.namespace.readPluginConfigOverrides("auto-research", store).defaultStallWindow, 5);
  stallInput.value = "0";
  stallInput.dispatchEvent({ type: "change" });
  assert.equal(cfgMod.namespace.readPluginConfigOverrides("auto-research", store).defaultStallWindow, 0);
});
