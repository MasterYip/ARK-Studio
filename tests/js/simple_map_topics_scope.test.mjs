// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Tests for T-0965: Simple mode keeps Topics sidebar only on Map and routes
// all clicks/openTopic calls to Map scope (S.mapScope) with bidirectional sync.
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/simple_map_topics_scope.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import {
  explorerSectionLayout,
  lineMenuItems,
  sections,
} from "../../ark_studio/web/js/topic-explorer-model.js";
import * as uiMode from "../../ark_studio/web/js/ui-mode.js";

const WEB = (p) => new URL(`../../ark_studio/web/${p}`, import.meta.url);

function memoryStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
  };
}

function camelToKebab(name) {
  return String(name).replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`);
}

function kebabToCamel(name) {
  return String(name).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
}

class FakeClassList {
  constructor(el) {
    this.el = el;
    this.set = new Set();
  }
  _sync() { this.el._className = [...this.set].join(" "); }
  setFromString(str) {
    this.set = new Set(String(str || "").split(/\s+/).filter(Boolean));
    this._sync();
  }
  add(...names) { for (const n of names) if (n) this.set.add(n); this._sync(); }
  remove(...names) { for (const n of names) this.set.delete(n); this._sync(); }
  toggle(name, force) {
    const on = force === undefined ? !this.set.has(name) : Boolean(force);
    if (on) this.set.add(name); else this.set.delete(name);
    this._sync();
    return on;
  }
  contains(name) { return this.set.has(name); }
}

class FakeEl {
  constructor(tag, props = {}, children = []) {
    this.tagName = String(tag).toUpperCase();
    this.attrs = {};
    this._className = "";
    this.classList = new FakeClassList(this);
    this.style = {};
    this.children = [];
    this.parentNode = null;
    this.parentElement = null;
    this.hidden = false;
    this.scrollTop = 0;
    this.isConnected = true;
    this.listeners = new Map();
    this.dataset = new Proxy({}, {
      get: (_, key) => this.attrs[`data-${camelToKebab(String(key))}`],
      set: (_, key, val) => { this.attrs[`data-${camelToKebab(String(key))}`] = String(val); return true; },
      deleteProperty: (_, key) => { delete this.attrs[`data-${camelToKebab(String(key))}`]; return true; },
    });
    for (const [k, v] of Object.entries(props || {})) {
      if (v === undefined || v === null) continue;
      if (k === "class") this.className = String(v);
      else if (k === "style" && typeof v === "object") Object.assign(this.style, v);
      else if (k === "dataset" && typeof v === "object") {
        for (const [dk, dv] of Object.entries(v)) {
          if (dv !== undefined && dv !== null) this.dataset[dk] = String(dv);
        }
      } else if (k.startsWith("on") && typeof v === "function") {
        this[k] = v;
        this.addEventListener(k.slice(2).toLowerCase(), v);
      } else if (k === "title") {
        this.title = String(v);
        this.attrs.title = String(v);
      } else if (k === "hidden") {
        this.hidden = Boolean(v);
      } else {
        this.attrs[k] = String(v);
      }
    }
    this.append(...children);
  }
  get className() { return this._className; }
  set className(v) { this.classList.setFromString(v); }
  append(...nodes) {
    for (const n of nodes.flat(Infinity)) {
      if (n === null || n === undefined || n === false) continue;
      if (typeof n === "object" && n.tagName) {
        n.parentNode = this;
        n.parentElement = this;
        this.children.push(n);
      } else {
        this.children.push(String(n));
      }
    }
  }
  appendChild(node) { this.append(node); return node; }
  replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === "title") this.title = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type);
    if (!list) return;
    this.listeners.set(type, list.filter((f) => f !== fn));
  }
  dispatchEvent(event) {
    const ev = { type: event.type || "", target: this, currentTarget: this, preventDefault() {}, stopPropagation() {}, ...event };
    for (const fn of [...(this.listeners.get(ev.type) || [])]) fn(ev);
    return true;
  }
  click(event = {}) {
    const ev = { type: "click", target: this, currentTarget: this, preventDefault() {}, stopPropagation() {}, ...event };
    for (const fn of [...(this.listeners.get("click") || [])]) fn(ev);
  }
  focus() {}
  scrollIntoView() {}
  getBoundingClientRect() { return { left: 10, top: 20, right: 180, bottom: 50, height: 30 }; }
  matches(selector) {
    const raw = String(selector || "").trim();
    if (!raw) return false;
    if (raw.includes(",")) return raw.split(",").some((part) => this.matches(part.trim()));
    const tokens = raw.match(/(?:\.[A-Za-z0-9_-]+|\[[^\]]+\])/g) || [];
    if (!tokens.length) return false;
    for (const tok of tokens) {
      if (tok.startsWith(".")) {
        if (!this.classList.contains(tok.slice(1))) return false;
      } else if (tok.startsWith("[")) {
        const m = tok.match(/^\[([^=\]]+)(?:="([^"]*)")?\]$/);
        if (!m) return false;
        const [, attr, expected] = m;
        if (!(attr in this.attrs)) return false;
        if (expected !== undefined && this.attrs[attr] !== expected) return false;
      }
    }
    return true;
  }
  closest(selector) {
    for (let cur = this; cur; cur = cur.parentElement) {
      if (cur.matches?.(selector)) return cur;
    }
    return null;
  }
  querySelectorAll(selector) {
    const raw = String(selector || "").trim();
    if (raw.includes(",")) {
      const seen = new Set();
      const out = [];
      for (const part of raw.split(",")) {
        for (const el of this.querySelectorAll(part.trim())) {
          if (!seen.has(el)) { seen.add(el); out.push(el); }
        }
      }
      return out;
    }
    const directScope = raw.startsWith(":scope > ");
    const clean = directScope ? raw.slice(":scope > ".length).trim() : raw;
    const parts = clean.split(/\s+/).filter(Boolean);
    const out = [];
    const matchChain = (root, idx, directOnly) => {
      const sel = parts[idx];
      const visit = (parent, direct) => {
        for (const child of parent.children || []) {
          if (!child || typeof child !== "object" || !child.tagName) continue;
          if (child.matches(sel)) {
            if (idx === parts.length - 1) out.push(child);
            else matchChain(child, idx + 1, false);
          }
          if (!direct) visit(child, false);
        }
      };
      visit(root, directOnly);
    };
    matchChain(this, 0, directScope);
    return out;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
}

function fakeH(tag, props, ...children) { return new FakeEl(tag, props, children); }
function fakeClear(el) { if (el) el.children = []; }

function makeWindow() {
  const listeners = new Map();
  return {
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const list = listeners.get(type);
      if (!list) return;
      listeners.set(type, list.filter((f) => f !== fn));
    },
    dispatchEvent(event) {
      for (const fn of [...(listeners.get(event.type) || [])]) fn(event);
      return true;
    },
  };
}

class FakeCustomEvent {
  constructor(type, init = {}) {
    this.type = type;
    this.detail = init.detail;
  }
}

async function loadModule(relPath, stubs = {}, globals = {}) {
  const ctx = vm.createContext({
    URLSearchParams,
    console,
    setTimeout,
    clearTimeout,
    requestAnimationFrame: (fn) => fn(),
    CSS: { escape: (s) => String(s) },
    CustomEvent: FakeCustomEvent,
    Event: FakeCustomEvent,
    ...globals,
  });
  const src = await readFile(WEB(`js/${relPath}`), "utf8");
  const mod = new vm.SourceTextModule(src, { context: ctx, identifier: WEB(`js/${relPath}`).href });
  await mod.link(async (specifier) => {
    const exp = stubs[specifier];
    if (!exp) throw new Error(`${relPath}: missing stub for ${specifier}`);
    return new vm.SyntheticModule(Object.keys(exp), function () {
      for (const [k, v] of Object.entries(exp)) this.setExport(k, v);
    }, { context: ctx });
  });
  await mod.evaluate();
  return mod.namespace;
}

const tStub = (key, vars = {}) => {
  let s = key;
  for (const [k, v] of Object.entries(vars || {})) s += `:${k}=${v}`;
  return s;
};

test("explorerSectionLayout hides outline in Simple mode and lineMenuItems omits combine when allowCombine is false", () => {
  const maxOutline = sections.toggleMaximized(sections.normalizeSections({}), "outline");
  const fullLayout = explorerSectionLayout(maxOutline, { simple: false });
  assert.equal(fullLayout.find((s) => s.id === "outline").hidden, false);
  assert.equal(fullLayout.find((s) => s.id === "outline").open, true);
  assert.equal(fullLayout.find((s) => s.id === "topics").open, false);

  const simpleLayout = explorerSectionLayout(maxOutline, { simple: true });
  assert.equal(simpleLayout.find((s) => s.id === "outline").hidden, true);
  assert.equal(simpleLayout.find((s) => s.id === "topics").open, true);
  assert.equal(simpleLayout.find((s) => s.id === "lines").open, true);

  const fullMenu = lineMenuItems({ key: "hoi/stairs" }, { ref: "branch:hoi/stairs", canRename: true, openRefs: ["branch:a"] });
  assert.ok(fullMenu.some((i) => i.id === "combine"), "Full mode menu keeps combine");
  const simpleMenu = lineMenuItems({ key: "hoi/stairs" }, { ref: "branch:hoi/stairs", canRename: true, openRefs: ["branch:a"], allowCombine: false });
  assert.equal(simpleMenu.some((i) => i.id === "combine"), false, "Simple mode menu omits combine");
  assert.ok(simpleMenu.some((i) => i.id === "open"), "Simple mode menu keeps open");
});

test("topic-explorer.js in Simple mode switches S.mapScope, toggles back to Whole Project, hides outline/actions/multi-select, and restores Full mode on UI_MODE_CHANGED", async () => {
  const win = makeWindow();
  const storage = memoryStorage({ [uiMode.uiModeKey("alice")]: "simple" });
  const doc = {
    documentElement: { dataset: {} },
    querySelector: () => null,
  };
  let openedContextMenu = null;
  const mapScopeMod = await loadModule("map-scope-ui.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./context-menu.js": { openContextMenu: (opts) => { openedContextMenu = opts; } },
    "./plugin-menus.js": {
      appendPluginMenuItems: (items) => items,
      pluginMenuItems: () => [],
      topicMenuContext: (x) => ({ context: {}, payload: x }),
    },
  });
  const uiModeMod = await loadModule("ui-mode.js", {
    "./setup-review-model.js": { isHostOnlyUserDraft: () => false },
  }, { window: win, document: doc, localStorage: storage });

  const topicExplorerModel = await import("../../ark_studio/web/js/topic-explorer-model.js");
  const explorerMod = await loadModule("topic-explorer.js", {
    "./dom.js": {
      h: fakeH,
      clear: fakeClear,
      typeColor: () => "#2563eb",
      relativeTime: () => "1m",
      fmtDateTime: (v) => String(v),
      copyText: async () => {},
    },
    "./api.js": { api: { topics: async () => ({ items: [] }), branches: async () => ({ items: [] }) } },
    "./i18n.js": { t: tStub, typeLabel: (x) => x, statusLabel: (x) => x },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./needs-ui.js": { branchBadge: () => fakeH("span", { class: "badge" }) },
    "./context-menu.js": { openContextMenu: (opts) => { openedContextMenu = opts; } },
    "./plugin-menus.js": {
      appendPluginMenuItems: (items) => items,
      pluginMenuItems: () => [],
      topicMenuContext: (x) => ({ context: {}, payload: x }),
    },
    "./components.js": { toast: () => {} },
    "./needs-model.js": { branchTopicEntries: (x) => x },
    "./topic-model.js": { outlineMove: () => null, outlineDrop: () => null, dropPosition: () => "after", foldChord: () => null },
    "./capabilities.js": { canCap: () => true },
    "./topic-actions.js": { openNewTopic: () => {} },
    "./workbench.js": { shellActive: () => true, isViewDisplayed: () => true },
    "./ui-mode.js": uiModeMod,
    "./map-scope-ui.js": mapScopeMod,
    "./topic-explorer-model.js": topicExplorerModel,
  }, { window: win, document: doc, localStorage: storage });

  const openTopicCalls = [];
  const setMapScopeCalls = [];
  const ctx = {
    S: {
      session: { user: "alice" },
      project: { id: "prj_1", settings: { branches: { prefix: "branch" } } },
      tab: "map",
      mapScope: "",
    },
    openTopic: (ref) => openTopicCalls.push(ref),
    setMapScope: (nextScope, opts) => {
      setMapScopeCalls.push({ nextScope, opts });
      ctx.S.mapScope = nextScope || "";
      explorer.setActive(mapScopeMod.mapScopeToTopicRef(ctx.S.mapScope, "branch"));
    },
  };

  const explorer = explorerMod.topicsExplorer(ctx);
  explorer.setTopics(
    [
      { uid: "TP-0015", title: "Map & Graph", member_count: 12 },
      { uid: "TP-0020", title: "Sessions", member_count: 5 },
    ],
    [
      {
        name: "ui/map",
        tag: "branch:ui/map",
        ref: "branch:ui/map",
        units: 8,
        subtree: 8,
        status: "active",
        topic: { uid: "TP-0015", title: "Map & Graph" },
      },
      {
        name: "runtime",
        tag: "branch:runtime",
        ref: "branch:runtime",
        units: 4,
        subtree: 4,
        status: "active",
      },
    ],
  );

  // Simple mode hides outline section, + new topic button, and line settings button.
  const outlineSec = explorer.el.querySelector('[data-sec="outline"]');
  assert.equal(outlineSec.hidden, true);
  assert.equal(outlineSec.classList.contains("hidden"), true);
  assert.equal(explorer.el.querySelector('[data-topic-new="1"]').hidden, true);
  assert.equal(explorer.el.querySelector('[data-settings-lines="1"]').hidden, true);

  // Clicking a topic row sets S.mapScope to topic:TP-0015 and never calls ctx.openTopic.
  const topicRow = explorer.el.querySelector('[data-topic-row="TP-0015"]');
  assert.ok(topicRow);
  topicRow.click();
  assert.equal(openTopicCalls.length, 0);
  assert.equal(ctx.S.mapScope, "topic:TP-0015");
  assert.equal(topicRow.classList.contains("on"), true);

  // Route/selection sync preserves highlight in Simple mode.
  win.dispatchEvent(new FakeCustomEvent("ark:selection"));
  assert.equal(explorer.el.querySelector('[data-topic-row="TP-0015"]').classList.contains("on"), true);

  // Clicking the active topic row a second time toggles back to Whole Project ("").
  topicRow.click();
  assert.equal(ctx.S.mapScope, "");
  assert.equal(topicRow.classList.contains("on"), false);

  // Clicking the linked-line badge on a topic row switches to line:branch:ui/map.
  const linkedLineChip = topicRow.querySelector('[data-topic-line="ui/map"]');
  assert.ok(linkedLineChip);
  linkedLineChip.click();
  assert.equal(openTopicCalls.length, 0);
  assert.equal(ctx.S.mapScope, "line:branch:ui/map");
  assert.equal(explorer.el.querySelector('[data-line-ref="branch:ui/map"]').classList.contains("on"), true);

  // Ctrl+click and Shift+click on another line do NOT combine lines in Simple mode; they switch single scope.
  const runtimeRow = explorer.el.querySelector('[data-line-ref="branch:runtime"]');
  runtimeRow.click({ ctrlKey: true });
  assert.equal(openTopicCalls.length, 0);
  assert.equal(ctx.S.mapScope, "line:branch:runtime");
  explorer.el.querySelector('[data-line-ref="branch:ui/map"]').click({ shiftKey: true });
  assert.equal(ctx.S.mapScope, "line:branch:ui/map");

  // Context menu on a line row omits "combine" in Simple mode.
  openedContextMenu = null;
  explorer.el.querySelector('[data-line-ref="branch:ui/map"]').dispatchEvent({
    type: "contextmenu", pointerType: "mouse", clientX: 50, clientY: 60,
  });
  assert.ok(openedContextMenu);
  assert.equal(openedContextMenu.items.some((i) => i.id === "combine"), false);

  // Clicking the linked-topic badge on a line row switches to topic:TP-0015.
  const linkedTopicChip = explorer.el.querySelector('[data-line-topic="TP-0015"]');
  assert.ok(linkedTopicChip);
  linkedTopicChip.click();
  assert.equal(openTopicCalls.length, 0);
  assert.equal(ctx.S.mapScope, "topic:TP-0015");

  // Switching to Full mode via UI_MODE_CHANGED restores outline, buttons, combine menu, and openTopic navigation.
  uiModeMod.setUiMode("full", "alice", storage);
  assert.equal(outlineSec.hidden, false);
  assert.equal(outlineSec.classList.contains("hidden"), false);
  assert.equal(explorer.el.querySelector('[data-topic-new="1"]').hidden, false);
  assert.equal(explorer.el.querySelector('[data-settings-lines="1"]').hidden, false);

  const prevSetScopeCount = setMapScopeCalls.length;
  explorer.el.querySelector('[data-topic-row="TP-0020"]').click();
  assert.equal(setMapScopeCalls.length, prevSetScopeCount, "Full mode does not route topic click to setMapScope");
  assert.deepEqual(openTopicCalls, ["TP-0020"]);

  // Full mode Ctrl+click combines multiple lines via ctx.openTopic.
  explorer.setActive("branch:ui/map");
  explorer.el.querySelector('[data-line-ref="branch:runtime"]').click({ ctrlKey: true });
  assert.equal(openTopicCalls.at(-1), "branch:ui/map branch:runtime");
});

test("views/map.js bidirectionally syncs S.mapScope with topicsExplorer on pill select, empty chips, and project switches", async () => {
  const win = makeWindow();
  const storage = memoryStorage({ [uiMode.uiModeKey("alice")]: "simple" });
  const doc = { documentElement: { dataset: {} } };
  const activeRefs = [];
  let lastPillOpts = null;
  let lastEmptyOpts = null;

  const mapScopeMod = await loadModule("map-scope-ui.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./context-menu.js": { openContextMenu: () => {} },
  });
  const uiModeMod = await loadModule("ui-mode.js", {
    "./setup-review-model.js": { isHostOnlyUserDraft: () => false },
  }, { window: win, document: doc, localStorage: storage });

  const mapMod = await loadModule("views/map.js", {
    "../api.js": {
      api: {
        branches: async () => ({ items: [{ name: "ui/map", tag: "branch:ui/map", units: 4 }] }),
        topics: async () => ({ items: [{ uid: "TP-0015", title: "Map & Graph", member_count: 9 }] }),
        topic: async () => ({ topic: { uid: "TP-0015" }, members: [] }),
      },
    },
    "../dom.js": { h: fakeH, clear: fakeClear, emptyState: (msg) => fakeH("div", { class: "empty" }, msg) },
    "../i18n.js": { t: tStub },
    "../icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "../gantt.js": { GanttView: class {} },
    "../components.js": { attachGraphHeight: (el) => el },
    "../state.js": { filtersActive: () => false },
    "../graph-roadmap.js": {
      roadmapPanel: (opts) => ({
        panel: opts.renderEmpty(),
        el: fakeH("div"),
        show() {},
        destroy() {},
      }),
    },
    "../schedules-model.js": { parseMapQuery: () => ({ roadmap: false, proposal: "" }) },
    "../roadmap-proposal.js": {
      createRoadmapProposalReview: () => ({ panel: fakeH("div"), sync() {}, destroy() {} }),
    },
    "../roadmap-run-ui.js": {
      createRoadmapRunController: () => ({
        getState: () => ({ disposed: false }),
        setHost() {},
        createTrigger() { return fakeH("button"); },
        runFromExternal() {},
        destroy() {},
      }),
    },
    "../concept-help.js": { buildMapViewsHelpCapsule: () => fakeH("span") },
    "../demo-preview-guard.js": { isDemoPreviewActive: () => false },
    "../ui-mode.js": uiModeMod,
    "../topic-explorer.js": {
      topicsExplorer: () => ({ setActive: (ref) => activeRefs.push(ref) }),
    },
    "../map-scope-ui.js": {
      ...mapScopeMod,
      mapScopePill: (ctx, opts) => { lastPillOpts = opts; return fakeH("button", { class: "pill" }); },
      emptyRoadmapCard: (opts) => { lastEmptyOpts = opts; return fakeH("div", { class: "empty-card" }); },
    },
    "../roadmap-dispatch-ui.js": { openRoadmapGenerateDispatch: () => {} },
    "./map-page.js": { mapPage: (ctx, body) => fakeH("div", { class: "map-page" }, body) },
    "./plan.js": { graphPanel: () => fakeH("div", { class: "graph-panel" }) },
  }, { window: win, document: doc, localStorage: storage, location: { hash: "#/map" } });

  const host = fakeH("div");
  const ctx = {
    S: {
      session: { user: "alice" },
      project: { id: "prj_1", name: "Demo", settings: { branches: { prefix: "branch" } } },
      tab: "map",
      view: "roadmap",
      units: [],
      filters: {},
      mapScope: "topic:TP-0015",
      mapScopeProject: "prj_1",
    },
    setView: (v) => { ctx.S.view = v; },
    openUnit: () => {},
  };

  // Pre-set mapScope from Home for the same project survives initial renderMap and syncs sidebar.
  mapMod.renderMap(host, ctx);
  assert.equal(ctx.S.mapScope, "topic:TP-0015");
  assert.equal(activeRefs.at(-1), "TP-0015");

  // Topbar mapScopePill selection updates S.mapScope and syncs topicsExplorer.setActive.
  lastPillOpts.onSelect("line:branch:ui/map");
  assert.equal(ctx.S.mapScope, "line:branch:ui/map");
  assert.equal(activeRefs.at(-1), "branch:ui/map");

  // Selecting Whole Project via pill clears topicsExplorer highlight.
  lastPillOpts.onSelect("");
  assert.equal(ctx.S.mapScope, "");
  assert.equal(activeRefs.at(-1), "");

  // Empty roadmap quick scope chip syncs topicsExplorer highlight too.
  lastEmptyOpts.onSelectScope("topic:TP-0015");
  assert.equal(ctx.S.mapScope, "topic:TP-0015");
  assert.equal(ctx.S.view, "graph");
  assert.equal(activeRefs.at(-1), "TP-0015");

  // Switching to a different project resets S.mapScope and clears sidebar highlight.
  ctx.S.project = { id: "prj_2", name: "Other", settings: { branches: { prefix: "branch" } } };
  mapMod.renderMap(host, ctx);
  assert.equal(ctx.S.mapScope, "");
  assert.equal(ctx.S.mapScopeProject, "prj_2");
  assert.equal(activeRefs.at(-1), "");

  // Full mode does not push map scope into topicsExplorer.setActive.
  uiModeMod.setUiMode("full", "alice", storage);
  const countBeforeFull = activeRefs.length;
  lastPillOpts.onSelect("topic:TP-0015");
  assert.equal(activeRefs.length, countBeforeFull);
});

test("app.js wiring: topics view applies only on map in Simple mode, hides + action, and openTopic redirects to setMapScope with zero leak", async () => {
  const appSrc = await readFile(WEB("js/app.js"), "utf8");

  // 1. Imports isSimpleMode and map-scope-ui helpers.
  assert.match(appSrc, /import\s*\{[^}]*\bisSimpleMode\b[^}]*\}\s*from\s*"\.\/ui-mode\.js"/);
  assert.match(appSrc, /import\s*\{[^}]*\bmapScopeToTopicRef\b[^}]*\btopicRefToMapScope\b[^}]*\}\s*from\s*"\.\/map-scope-ui\.js"/);

  // 2. Topics workbench registration restricts applies & actions in Simple mode while preserving Full mode.
  const regMatch = appSrc.match(/registerBuiltinView\("topics",[\s\S]*?\n\s*\}\);/);
  assert.ok(regMatch, "registerBuiltinView('topics', ...) must exist in app.js");
  const regBlock = regMatch[0];
  assert.match(regBlock, /applies:\s*\(state\)\s*=>\s*\(isFullWorkbench\(\)\s*\?\s*state\.tab !== "settings"\s*:\s*state\.tab === "map"\)/);
  assert.match(regBlock, /\.\.\.\(isFullWorkbench\(\)\s*\?\s*\[\{\s*icon:\s*"plus"/);

  // Evaluate the exact applies/actions expressions in both modes.
  const evalTopicsReg = (full) => {
    const isFullWorkbench = () => full;
    const applies = (state) => (isFullWorkbench() ? state.tab !== "settings" : state.tab === "map");
    const actions = () => [
      ...(isFullWorkbench() ? [{ icon: "plus" }] : []),
      { icon: "refresh" },
    ];
    return { applies, actions };
  };
  const simpleReg = evalTopicsReg(false);
  assert.equal(simpleReg.applies({ tab: "map" }), true);
  assert.equal(simpleReg.applies({ tab: "overview" }), false);
  assert.equal(simpleReg.applies({ tab: "tasks" }), false);
  assert.equal(simpleReg.applies({ tab: "settings" }), false);
  assert.deepEqual(simpleReg.actions().map((a) => a.icon), ["refresh"]);

  const fullReg = evalTopicsReg(true);
  assert.equal(fullReg.applies({ tab: "overview" }), true);
  assert.equal(fullReg.applies({ tab: "map" }), true);
  assert.equal(fullReg.applies({ tab: "tasks" }), true);
  assert.equal(fullReg.applies({ tab: "settings" }), false);
  assert.deepEqual(fullReg.actions().map((a) => a.icon), ["plus", "refresh"]);

  // 3. ctx.setMapScope & ctx.openTopic zero-leak fallback in Simple mode.
  assert.match(appSrc, /setMapScope:\s*\(nextScope,\s*\{\s*ensureMap\s*=\s*true\s*\}\s*=\s*\{\}\)\s*=>/);
  assert.match(appSrc, /openTopic:\s*\(ref,\s*\{\s*keepTrail\s*=\s*false\s*\}\s*=\s*\{\}\)\s*=>\s*\{\s*if\s*\(!ref\)\s*return;\s*if\s*\(isSimpleMode\(S\.session\?\.user\)\)\s*\{\s*ctx\.setMapScope\(ref,\s*\{\s*ensureMap:\s*true\s*\}\);\s*return;\s*\}/);
});
