// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/map_tab_viewport.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const WEB = (p) => new URL(`../../ark_studio/web/${p}`, import.meta.url);

class FakeEl {
  constructor(tag, props = {}, children = []) {
    this.tagName = String(tag).toUpperCase();
    this.attrs = {};
    this.className = "";
    this.children = [];
    this.parentNode = null;
    this.onclick = null;
    for (const [k, v] of Object.entries(props || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k === "class" || k === "className") this.className = String(v);
      else if (k === "onclick") this.onclick = v;
      else if (k === "style") continue;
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
  appendChild(n) { this.append(n); return n; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  remove() {
    if (!this.parentNode) return;
    this.parentNode.children = this.parentNode.children.filter((c) => c !== this);
    this.parentNode = null;
  }
  contains(target) {
    return target === this || this.children.some((c) => typeof c === "object" && c.contains?.(target));
  }
  findAll(pred) {
    const out = [];
    const walk = (n) => {
      if (!n || typeof n !== "object") return;
      if (pred(n)) out.push(n);
      for (const c of n.children || []) walk(c);
    };
    walk(this);
    return out;
  }
  find(pred) { return this.findAll(pred)[0] || null; }
  text() {
    return this.children.map((c) => (typeof c === "string" ? c : c.text())).join("");
  }
}

async function loadMapPageModule() {
  const ctx = vm.createContext({
    document: { addEventListener() {}, removeEventListener() {} },
    console,
  });
  const stubs = {
    "../dom.js": `
      export const h = (tag, props, ...children) => globalThis.__h(tag, props, children);
    `,
    "../i18n.js": `
      export const t = (k) => k;
    `,
    "../icons.js": `
      export const icon = (name) => globalThis.__h("svg", { "data-icon": name }, []);
    `,
    "../components.js": `
      export const viewToggle = (active, items, onPick) =>
        globalThis.__h("div", { class: "view-toggle" }, items.map(([id, label]) =>
          globalThis.__h("button", { class: id === active ? "on" : "", onclick: () => onPick(id) }, [label])));
    `,
  };
  ctx.__h = (tag, props, children) => new FakeEl(tag, props, children);
  const src = await readFile(WEB("js/views/map-page.js"), "utf8");
  const mod = new vm.SourceTextModule(src, { context: ctx, identifier: "map-page.js" });
  await mod.link(async (spec) => {
    const body = stubs[spec];
    assert.ok(body, `unexpected import ${spec}`);
    return new vm.SourceTextModule(body, { context: ctx, identifier: spec });
  });
  await mod.evaluate();
  return mod.namespace;
}

async function loadConceptHelpModule() {
  const ctx = vm.createContext({
    document: { addEventListener() {}, removeEventListener() {} },
    console,
  });
  ctx.__h = (tag, props, children) => new FakeEl(tag, props, children);
  const stubs = {
    "./dom.js": `export const h = (tag, props, ...children) => globalThis.__h(tag, props, children);`,
    "./i18n.js": `export const t = (k) => k; export const hasKey = () => true;`,
    "./icons.js": `export const icon = (name) => globalThis.__h("svg", { "data-icon": name }, []);`,
    "./assistant-store.js": `
      export const getAssistantState = () => ({ loaded: true });
      export const loadAssistantSession = async () => {};
      export const sendAssistantMessage = async () => {};
      export const isAssistantUnconfigured = () => false;
    `,
  };
  const src = await readFile(WEB("js/concept-help.js"), "utf8");
  const mod = new vm.SourceTextModule(src, { context: ctx, identifier: "concept-help.js" });
  await mod.link(async (spec) => {
    const body = stubs[spec] || "export default {};";
    return new vm.SourceTextModule(body, { context: ctx, identifier: spec });
  });
  await mod.evaluate();
  return mod.namespace;
}

test("mapPage(roadmap: true) merges header and toolbar into a single compact row", async () => {
  const { mapPage } = await loadMapPageModule();
  const helpEl = new FakeEl("span", { class: "map-help-anchor" });
  const scopeEl = new FakeEl("button", { class: "map-scope-pill" }, ["scope"]);
  const extraRight = new FakeEl("button", { class: "roadmap-run-btn" }, ["refresh"]);
  const body = new FakeEl("div", { class: "map-body" });
  const ctx = {
    S: { view: "roadmap", filters: {}, total: 42, units: [] },
    setView() {},
    openAssistant() {},
  };

  const root = mapPage(ctx, body, { roadmap: true, scopeEl, helpEl, extraRight });
  assert.equal(root.className, "page map-page is-compact");
  assert.equal(root.find((n) => n.className.includes("page-head")), null, "compact map omits separate page-head row");
  assert.equal(root.find((n) => n.className.includes("page-sub")), null, "compact map omits redundant subtitle");
  const bar = root.find((n) => n.className.includes("map-toolbar-compact"));
  assert.ok(bar, "renders single compact toolbar");
  assert.equal(bar.getAttribute("data-ui-target"), "view.map", "preserves onboarding target on toolbar");
  assert.ok(bar.find((n) => n.className.includes("map-compact-title")));
  assert.ok(bar.contains(helpEl));
  assert.ok(bar.find((n) => n.className.includes("view-toggle")));
  assert.ok(bar.contains(scopeEl));
  assert.ok(bar.contains(extraRight));
  const assistantBtn = bar.find((n) => n.className.includes("map-assistant-btn"));
  assert.ok(assistantBtn);
  assert.match(assistantBtn.className, /\bbtn\b.*\bsm\b/, "assistant button matches roadmap-run-btn style");
  assert.equal(root.children.length, 2, "only toolbar + map body sit inside .page");
});

test("mapPage(roadmap: false) preserves legacy Android force-renderer header markup", async () => {
  const { mapPage } = await loadMapPageModule();
  const body = new FakeEl("div", { class: "graph-panel" });
  const ctx = {
    S: { view: "graph", filters: {}, total: 10, units: [] },
    setView() {},
    openAssistant() {},
  };
  const root = mapPage(ctx, body, { roadmap: false });
  assert.ok(root.find((n) => n.className === "page-head"), "Android offline graph keeps page-head");
  assert.ok(root.find((n) => n.className === "page-sub"), "Android offline graph keeps subtitle");
  assert.equal(root.find((n) => n.className.includes("map-toolbar-compact")), null);
});

test("buildMapViewsHelpCapsule compact mode uses icon-only trigger with accessible label and popover", async () => {
  const { buildMapViewsHelpCapsule } = await loadConceptHelpModule();
  const full = buildMapViewsHelpCapsule();
  const fullBtn = full.find((n) => n.tagName === "BUTTON");
  assert.equal(fullBtn.className, "concept-capsule map-help-capsule");
  assert.equal(fullBtn.text(), "concept_help.map_views.pill");

  const compact = buildMapViewsHelpCapsule({ compact: true });
  const btn = compact.find((n) => n.tagName === "BUTTON");
  assert.equal(btn.className, "concept-capsule map-help-capsule is-compact");
  assert.equal(btn.text(), "", "compact button hides pill text");
  assert.equal(btn.getAttribute("aria-label"), "concept_help.map_views.pill");
  assert.equal(btn.getAttribute("title"), "concept_help.map_views.pill");
  btn.onclick({ stopPropagation() {} });
  assert.ok(compact.find((n) => n.className === "map-help-popover"), "click still opens help popover");
});

test("map.js and graph-roadmap.css lock map tab to viewport height without page scroll", async () => {
  const [mapSrc, roadmapCss] = await Promise.all([
    readFile(WEB("js/views/map.js"), "utf8"),
    readFile(WEB("css/graph-roadmap.css"), "utf8"),
  ]);
  assert.doesNotMatch(mapSrc, /attachGraphHeight/, "map.js must not attach drag resize height handle");
  assert.match(mapSrc, /buildMapViewsHelpCapsule\(\)/, "desktop map header keeps the full Info guidance pill");
  assert.match(mapSrc, /class:\s*"map-body"/);
  assert.match(mapSrc, /class:\s*"map-body map-gantt-body"/);
  assert.match(roadmapCss, /body\[data-tab="map"\] \.map-toolbar-compact \.map-help-capsule > span \{ display: none; \}/);

  assert.match(roadmapCss, /body\[data-tab="map"\]\s*\{\s*overflow:\s*hidden;\s*\}/);
  assert.match(roadmapCss, /body\[data-tab="map"\] \.map-body > \.graph-panel\s*\{\s*flex:\s*1 1 0;\s*height:\s*auto;\s*min-height:\s*0;\s*\}/);
  assert.match(roadmapCss, /body\[data-tab="map"\] \.map-body > \.map-dense-banner/);
  assert.match(roadmapCss, /body\[data-tab="map"\] \.map-body > \.roadmap-proposal-host\s*\{[\s\S]*max-height:\s*45%;[\s\S]*overflow-y:\s*auto;/);
  assert.match(roadmapCss, /body\[data-tab="map"\] \.graph-resize-handle\s*\{\s*display:\s*none;\s*\}/);
  assert.match(roadmapCss, /@media \(max-width:\s*760px\)[\s\S]*100dvh - var\(--topbar, 48px\) - var\(--mobile-tabbar, 0px\)/);
  assert.match(roadmapCss, /body\[data-tab="map"\] \.map-body > \.graph-panel\s*\{[\s\S]*flex:\s*1 1 0;[\s\S]*height:\s*auto !important;/);
});
