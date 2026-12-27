// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/map_scope_ui.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import {
  recallMapView,
  rememberMapView,
} from "../../ark_studio/web/js/workspace-subtab-cache.js";

const WEB = (p) => new URL(`../../ark_studio/web/${p}`, import.meta.url);
const eq = (actual, expected, msg) => assert.deepEqual(JSON.parse(JSON.stringify(actual ?? null)), expected, msg);

function memoryStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
  };
}

class FakeEl {
  constructor(tag, props = {}, children = []) {
    this.tagName = String(tag).toUpperCase();
    this.attrs = {};
    this.className = "";
    this.children = [];
    this.parentNode = null;
    this.removed = false;
    this.onclick = null;
    for (const [k, v] of Object.entries(props || {})) {
      if (v === undefined || v === null) continue;
      if (k === "class") this.className = String(v);
      else if (k === "onclick") this.onclick = v;
      else this.attrs[k] = String(v);
    }
    this.append(...children);
  }
  append(...nodes) {
    for (const n of nodes.flat(Infinity)) {
      if (n === null || n === undefined || n === false) continue;
      if (typeof n === "object" && n.tagName) {
        n.parentNode = this;
        this.children.push(n);
      } else {
        this.children.push(String(n));
      }
    }
  }
  appendChild(node) { this.append(node); return node; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  remove() {
    this.removed = true;
    if (this.parentNode) {
      this.parentNode.children = this.parentNode.children.filter((c) => c !== this);
      this.parentNode = null;
    }
  }
  contains(target) {
    if (target === this) return true;
    return this.children.some((c) => typeof c === "object" && c.contains?.(target));
  }
  getBoundingClientRect() { return { left: 20, top: 40, right: 160, bottom: 70 }; }
  findAll(pred) {
    const out = [];
    const walk = (node) => {
      if (!node || typeof node !== "object") return;
      if (pred(node)) out.push(node);
      for (const c of node.children || []) walk(c);
    };
    walk(this);
    return out;
  }
  find(pred) { return this.findAll(pred)[0] || null; }
  text() {
    return this.children.map((c) => (typeof c === "string" ? c : c.text())).join("");
  }
}

function fakeH(tag, props, ...children) {
  return new FakeEl(tag, props, children);
}

async function loadModule(relPath, stubs = {}, globals = {}) {
  const ctx = vm.createContext({
    URLSearchParams,
    console,
    setTimeout,
    clearTimeout,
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

test("state.js defaults VIEW_BY_TAB.map to roadmap and preferredGraphLayout falls back to force when roadmap is disabled", async () => {
  const stateSrc = await readFile(WEB("js/state.js"), "utf8");
  assert.match(stateSrc, /VIEW_BY_TAB\s*=\s*\{[\s\S]*?\bmap:\s*"roadmap"/);

  const storage = memoryStorage({ "ark.graphLayout": "roadmap" });
  const mind = await loadModule("mind.js", {
    "./topic-actions.js": { topicMenuItems: () => [] },
    "./api.js": { api: {} },
    "./i18n.js": { t: tStub, relLabel: (r) => r },
    "./components.js": { confirmDialog: async () => true },
    "./editor-media.js": { mediaSource: () => null },
    "./marker-actions.js": { saveMarkerChange: async () => {} },
  }, {
    localStorage: storage,
    location: { search: "" },
  });
  assert.equal(mind.preferredGraphLayout("force", { roadmap: false }), "force");
  assert.equal(mind.preferredGraphLayout("force", { roadmap: true }), "roadmap");
});

test("rememberMapView and recallMapView persist per project and default to roadmap", () => {
  const store = memoryStorage();
  assert.equal(recallMapView("proj-a", store), "roadmap");
  assert.equal(recallMapView("proj-b", store), "roadmap");

  rememberMapView("proj-a", "graph", store);
  assert.equal(recallMapView("proj-a", store), "graph");
  assert.equal(recallMapView("proj-b", store), "roadmap");

  rememberMapView("proj-b", "gantt", store);
  assert.equal(recallMapView("proj-b", store), "gantt");
  assert.equal(recallMapView("proj-a", store), "graph");

  // Invalid views are ignored.
  rememberMapView("proj-a", "bogus", store);
  assert.equal(recallMapView("proj-a", store), "graph");

  // Switching back to roadmap persists cleanly.
  rememberMapView("proj-a", "roadmap", store);
  assert.equal(recallMapView("proj-a", store), "roadmap");
});

test("mapScopePill renders scope menu and filterGraphByScope filters line and topic subgraphs", async () => {
  const mod = await loadModule("map-scope-ui.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./context-menu.js": { openContextMenu: () => {} },
  });

  const lines = mod.collectScopeLines([
    { name: "alpha", tag: "branch:alpha", units: 12 },
    { name: "alpha/sub", tag: "branch:alpha/sub", units: 4 },
  ]);
  const topics = mod.collectScopeTopics([
    { uid: "TP-1", title: "Ablations", member_count: 5 },
    { uid: "branch:alpha", title: "Virtual", virtual: true },
  ]);
  assert.equal(topics.length, 1);

  let openedMenu = null;
  let picked = null;
  const pill = mod.mapScopePill({ S: { project: {} } }, {
    scope: "",
    lines,
    topics,
    onSelect: (next) => { picked = next; },
    openMenu: (opts) => { openedMenu = opts; },
  });
  assert.equal(pill.attrs["data-map-scope-pill"], "1");
  assert.ok(pill.text().includes("map.scope.all"));
  pill.onclick({ stopPropagation() {} });
  assert.ok(openedMenu);
  const lineItem = openedMenu.items.find((it) => it.id === "line:branch:alpha");
  assert.ok(lineItem);
  lineItem.onClick();
  assert.equal(picked, "line:branch:alpha");

  // Graph subgraph filtering for lines (including sub-lines) + revealed node retention.
  const nodes = [
    { id: 1, uid: "U-1", tags: ["branch:alpha"] },
    { id: 2, uid: "U-2", tags: ["branch:alpha/sub"] },
    { id: 3, uid: "U-3", tags: ["branch:beta"] },
    { id: 4, uid: "U-4", tags: [], revealed: "filter" },
  ];
  const edges = [
    { source: 1, target: 2 },
    { source: 2, target: 3 },
  ];
  const lineFiltered = mod.filterGraphByScope(nodes, edges, "line:branch:alpha");
  eq(lineFiltered.nodes.map((n) => n.id), [1, 2, 4]);
  eq(lineFiltered.edges, [{ source: 1, target: 2 }]);

  const topicFiltered = mod.filterGraphByScope(nodes, edges, "topic:TP-1", {
    topicMemberIds: new Set([2, "U-3"]),
  });
  eq(topicFiltered.nodes.map((n) => n.id), [2, 3, 4]);
  eq(topicFiltered.edges, [{ source: 2, target: 3 }]);
});

test("emptyRoadmapCard shows actions & chips in normal projects and hides generate/settings in Demo or readOnly", async () => {
  const mod = await loadModule("map-scope-ui.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./context-menu.js": { openContextMenu: () => {} },
  });

  const calls = [];
  const lines = Array.from({ length: 10 }, (_, i) => ({ name: `line-${i}`, tag: `branch:line-${i}`, units: i + 1 }));
  const card = mod.emptyRoadmapCard({
    scope: "",
    isDemo: false,
    readOnly: false,
    lines,
    topics: [{ uid: "TP-1", title: "Topic 1", count: 3 }],
    onGenerate: () => calls.push("generate"),
    onSelectScope: (sc) => calls.push(`scope:${sc}`),
    onSwitchGraph: () => calls.push("graph"),
    onOpenSettings: () => calls.push("settings"),
  });

  assert.ok(card.className.includes("graph-roadmap-empty"));
  const genBtn = card.find((el) => el.attrs["data-empty-roadmap-generate"] === "1");
  const graphBtn = card.find((el) => el.attrs["data-empty-roadmap-graph"] === "1");
  const settingsBtn = card.find((el) => el.attrs["data-empty-roadmap-settings"] === "1");
  const chips = card.findAll((el) => Boolean(el.attrs["data-scope-chip"]));
  assert.ok(genBtn && graphBtn && settingsBtn);
  assert.equal(chips.length, 8, "chips are capped at 8");

  genBtn.onclick();
  graphBtn.onclick();
  settingsBtn.onclick();
  chips[0].onclick();
  assert.deepEqual(calls, ["generate", "graph", "settings", "scope:line:branch:line-0"]);

  // Demo mode hides both generate and settings buttons so Demo never hits blocked settings.
  const demoCard = mod.emptyRoadmapCard({
    isDemo: true,
    readOnly: false,
    lines,
    onGenerate: () => calls.push("demo-gen"),
    onSelectScope: () => {},
    onSwitchGraph: () => {},
    onOpenSettings: () => calls.push("demo-settings"),
  });
  assert.equal(demoCard.find((el) => el.attrs["data-empty-roadmap-generate"] === "1"), null);
  assert.equal(demoCard.find((el) => el.attrs["data-empty-roadmap-settings"] === "1"), null);
  assert.ok(demoCard.find((el) => el.attrs["data-empty-roadmap-graph"] === "1"));

  // Read-only mode also hides generate and settings.
  const roCard = mod.emptyRoadmapCard({
    isDemo: false,
    readOnly: true,
    onGenerate: () => {},
    onSwitchGraph: () => {},
    onOpenSettings: () => {},
  });
  assert.equal(roCard.find((el) => el.attrs["data-empty-roadmap-generate"] === "1"), null);
  assert.equal(roCard.find((el) => el.attrs["data-empty-roadmap-settings"] === "1"), null);
});

test("denseGraphBanner enforces >120 threshold, suppresses when scoped/filtered, and persists dismissal", async () => {
  const mod = await loadModule("map-scope-ui.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./context-menu.js": { openContextMenu: () => {} },
  });

  assert.equal(mod.DENSE_GRAPH_THRESHOLD, 120);
  assert.equal(mod.DENSE_BANNER_DISMISSED_KEY, "ark.mapDenseBannerDismissed.v1");

  const store = memoryStorage();
  assert.equal(mod.denseGraphBanner({ nodeCount: 120, storage: store }), null);
  assert.equal(mod.denseGraphBanner({ nodeCount: 250, scope: "line:branch:a", storage: store }), null);
  assert.equal(mod.denseGraphBanner({ nodeCount: 250, hasFilters: true, storage: store }), null);

  const actions = [];
  const banner = mod.denseGraphBanner({
    nodeCount: 185,
    scope: "",
    hasFilters: false,
    storage: store,
    onSwitchRoadmap: () => actions.push("roadmap"),
    onOpenScope: () => actions.push("scope"),
    onDismiss: () => actions.push("dismiss"),
  });
  assert.ok(banner);
  banner.find((el) => el.attrs["data-dense-action"] === "roadmap").onclick();
  banner.find((el) => el.attrs["data-dense-action"] === "scope").onclick({});
  banner.find((el) => el.attrs["data-dense-action"] === "dismiss").onclick();
  assert.deepEqual(actions, ["roadmap", "scope", "dismiss"]);
  assert.equal(banner.removed, true);
  assert.equal(store.getItem(mod.DENSE_BANNER_DISMISSED_KEY), "1");
  assert.equal(mod.denseGraphBanner({ nodeCount: 300, storage: store }), null);
});

test("concept-help exposes map_views entry and buildMapViewsHelpCapsule toggles inline popover", async () => {
  const listeners = new Map();
  const fakeDoc = {
    addEventListener: (ev, fn) => listeners.set(ev, fn),
    removeEventListener: (ev) => listeners.delete(ev),
  };
  const mod = await loadModule("concept-help.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub, hasKey: () => true },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./assistant-store.js": {
      getAssistantState: () => ({ loaded: true }),
      loadAssistantSession: async () => {},
      sendAssistantMessage: async () => {},
      isAssistantUnconfigured: () => false,
    },
  }, { document: fakeDoc });

  const entry = mod.getConceptHelp("map_views");
  assert.ok(entry);
  eq(entry.items.map((i) => i.view), ["roadmap", "graph", "gantt"]);

  const anchor = mod.buildMapViewsHelpCapsule();
  const btn = anchor.find((el) => el.attrs["data-concept-help"] === "map_views");
  assert.ok(btn);
  btn.onclick({ stopPropagation() {} });
  assert.ok(anchor.find((el) => el.attrs["data-concept-help-popover"] === "map_views"));
  assert.equal(btn.getAttribute("aria-expanded"), "true");
  // Clicking again closes the popover.
  btn.onclick({ stopPropagation() {} });
  assert.equal(anchor.find((el) => el.attrs["data-concept-help-popover"] === "map_views"), null);
  assert.equal(btn.getAttribute("aria-expanded"), "false");
});

test("static wiring: sw.js caches map-scope-ui.js at v804, map-page orders roadmap first, and plan.js disables duplicate canvas roadmap", async () => {
  const [sw, mapPageSrc, planSrc, appSrc] = await Promise.all([
    readFile(WEB("sw.js"), "utf8"),
    readFile(WEB("js/views/map-page.js"), "utf8"),
    readFile(WEB("js/views/plan.js"), "utf8"),
    readFile(WEB("js/app.js"), "utf8"),
  ]);
  assert.ok(sw.includes('"./js/map-scope-ui.js"'), "sw.js must precache ./js/map-scope-ui.js");
  const verMatch = sw.match(/const CACHE_VERSION = "ark-shell-v(\d+)"/);
  assert.ok(verMatch && Number(verMatch[1]) >= 804, "sw.js CACHE_VERSION must be >= ark-shell-v804");

  const rmIdx = mapPageSrc.indexOf('["roadmap"');
  const grIdx = mapPageSrc.indexOf('["graph"');
  const gnIdx = mapPageSrc.indexOf('["gantt"');
  assert.ok(rmIdx > 0 && grIdx > rmIdx && gnIdx > grIdx, "map-page view toggle must order roadmap -> graph -> gantt");
  assert.match(planSrc, /roadmap:\s*false/);
  assert.match(appSrc, /recallMapView/);
  assert.match(appSrc, /rememberMapView/);
});

test("T-0962: map header omits create-claim button, keeps assistant check, and aligns map-title-row in column 1", async () => {
  const [mapPageSrc, appCss] = await Promise.all([
    readFile(WEB("js/views/map-page.js"), "utf8"),
    readFile(WEB("css/app.css"), "utf8"),
  ]);

  assert.doesNotMatch(mapPageSrc, /\bnewTypeLabel\b/, "map-page.js must not import or call newTypeLabel");
  assert.doesNotMatch(mapPageSrc, /type:\s*["']claim["']/, "map-page.js must not render a create-claim button");
  assert.doesNotMatch(mapPageSrc, /data-telemetry-variant["']?\s*:\s*["']claim["']/, "map-page.js must not keep claim create telemetry");
  assert.match(mapPageSrc, /ctx\.openAssistant\(\)/, "map-page.js must keep the assistant check button");

  let assistantOpened = 0;
  let createOpened = 0;
  const mod = await loadModule("views/map-page.js", {
    "../dom.js": { h: fakeH },
    "../i18n.js": { t: tStub },
    "../icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "../components.js": { viewToggle: () => fakeH("div", { class: "view-toggle" }) },
  });
  const helpEl = fakeH("span", { class: "map-help-anchor" });
  const compactTree = mod.mapPage({
    S: { view: "roadmap", units: [], filters: {} },
    readOnly: false,
    openAssistant: () => { assistantOpened += 1; },
    openCreate: () => { createOpened += 1; },
    setView: () => {},
  }, fakeH("div", { class: "map-body" }), { roadmap: true, helpEl });

  const compactBar = compactTree.find((el) => el.className.includes("map-toolbar-compact"));
  assert.ok(compactBar, "compact single-row toolbar must render for Web roadmap map");
  const actionBtns = compactBar.findAll((el) => el.tagName === "BUTTON" && el.className.includes("map-assistant-btn"));
  assert.equal(actionBtns.length, 1, "compact toolbar should contain the assistant check button");
  assert.equal(actionBtns[0].attrs["data-telemetry-variant"], undefined);
  actionBtns[0].onclick();
  assert.equal(assistantOpened, 1);
  assert.equal(createOpened, 0);

  // Android offline force-renderer (roadmap: false) still uses .page-head + .map-title-row.
  const legacyTree = mod.mapPage({
    S: { view: "graph", units: [], filters: {} },
    readOnly: false,
    openAssistant: () => {},
    openCreate: () => {},
    setView: () => {},
  }, fakeH("div", { class: "content" }), { roadmap: false, helpEl });
  const pageHead = legacyTree.find((el) => el.className === "page-head");
  assert.ok(pageHead, "legacy page-head must still render when roadmap=false");
  const titleWrap = pageHead.children[0];
  assert.ok(titleWrap && titleWrap.children[0]?.className === "map-title-row", "map-title-row must be direct child of .page-head > div:first-child");
  const headActions = pageHead.find((el) => el.className === "head-actions");
  assert.ok(headActions, "head-actions must render");
  assert.equal(headActions.findAll((el) => el.tagName === "BUTTON").length, 1);

  const desktopMediaMatch = appCss.match(/@media\s*\(min-width:\s*761px\)\s*\{[\s\S]*?\n\}/);
  assert.ok(desktopMediaMatch, "app.css must define the @media (min-width:761px) header grid layout");
  const ruleMatch = desktopMediaMatch[0].match(
    /\.page-head\s*>\s*div:first-child\s*>\s*\.map-title-row\s*\{([^}]*)\}/
  );
  assert.ok(ruleMatch, "app.css must explicitly place .page-head > div:first-child > .map-title-row inside @media (min-width:761px)");
  const decls = ruleMatch[1];
  assert.match(decls, /grid-column:\s*1\s*(?:;|$)/, ".map-title-row must be in grid-column: 1 (not 1 / -1)");
  assert.doesNotMatch(decls, /grid-column:\s*1\s*\/\s*-1/, ".map-title-row must not span 1 / -1");
  assert.match(decls, /grid-row:\s*1\s*\/\s*span\s+2/, ".map-title-row must span rows 1..2 alongside .head-actions");
  assert.match(decls, /align-self:\s*center/, ".map-title-row must align vertically with .head-actions");
});

test("T-0965: topicRefToMapScope, mapScopeToTopicRef, and toggleMapScope round-trip topics, lines, combined refs, and toggle off", async () => {
  const mod = await loadModule("map-scope-ui.js", {
    "./dom.js": { h: fakeH },
    "./i18n.js": { t: tStub },
    "./icons.js": { icon: (name) => fakeH("svg", { "data-icon": name }) },
    "./context-menu.js": { openContextMenu: () => {} },
  });

  // Topic UIDs & pre-prefixed topic scopes
  assert.equal(mod.topicRefToMapScope("TP-0015"), "topic:TP-0015");
  assert.equal(mod.topicRefToMapScope("topic:TP-0015"), "topic:TP-0015");
  assert.equal(mod.mapScopeToTopicRef("topic:TP-0015"), "TP-0015");

  // Research lines, nested lines, custom prefixes, and combined multi-line fallback
  assert.equal(mod.topicRefToMapScope("branch:hoi/stairs"), "line:branch:hoi/stairs");
  assert.equal(mod.topicRefToMapScope("line:branch:hoi/stairs"), "line:branch:hoi/stairs");
  assert.equal(mod.topicRefToMapScope("line:hoi/stairs", "branch"), "line:branch:hoi/stairs");
  assert.equal(mod.topicRefToMapScope("track:alpha", "track"), "line:track:alpha");
  assert.equal(mod.topicRefToMapScope("branch:alpha branch:beta"), "line:branch:alpha");
  assert.equal(mod.mapScopeToTopicRef("line:branch:hoi/stairs"), "branch:hoi/stairs");
  assert.equal(mod.mapScopeToTopicRef("line:alpha", "track"), "track:alpha");

  // Empty / malformed inputs normalize cleanly to ""
  assert.equal(mod.topicRefToMapScope(""), "");
  assert.equal(mod.topicRefToMapScope(null), "");
  assert.equal(mod.topicRefToMapScope("branch:"), "");
  assert.equal(mod.topicRefToMapScope(":broken"), "");
  assert.equal(mod.mapScopeToTopicRef(""), "");
  assert.equal(mod.mapScopeToTopicRef("unknown:foo"), "");

  // Toggle semantics: clicking active scope resets to Whole Project ("")
  assert.equal(mod.toggleMapScope("", "TP-0015"), "topic:TP-0015");
  assert.equal(mod.toggleMapScope("topic:TP-0015", "TP-0015"), "");
  assert.equal(mod.toggleMapScope("topic:TP-0015", "topic:TP-0015"), "");
  assert.equal(mod.toggleMapScope("topic:TP-0015", "branch:hoi/stairs"), "line:branch:hoi/stairs");
  assert.equal(mod.toggleMapScope("line:branch:hoi/stairs", "line:hoi/stairs", "branch"), "");
  assert.equal(mod.toggleMapScope("line:branch:hoi/stairs", ""), "");
});

