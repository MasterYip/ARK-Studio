// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/t0981_v250_audit_fixes.test.mjs
// Regression tests for T-0981 (v2.5.0 pre-release cross-stack audit Web fixes):
// #1 Simple Mode session workspace keeps accessSelect inside configPanel (does not steal into discarded accessChip)
// #2 Mobile Web (<=760px) Simple Mode preserves Assistant & Settings in mobileMenuSheet
// #3 .concept-info-popover z-index sits above .modal-backdrop.raised (1950) and below .iv-overlay (2020)
// #6 Map › Roadmap reuses runCtrl on re-entry AND refreshes schedules so Settings changes show immediately
// #7 Simple Mode unstarred .sf-star-btn hover-hide is scoped to @media (hover: hover) for touch devices

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

import { filterMobileMenuItems, simpleSessionUiOptions } from "../../ark_studio/web/js/simple-mode-ui.js";
import { MOBILE_PRIMARY_TABS, MOBILE_SECONDARY_TABS } from "../../ark_studio/web/js/mobile-core.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const read = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

/** Minimal DOM node that faithfully enforces single-parent reparenting on appendChild (like browser DOM). */
class ReparentingNode {
  constructor(tag) {
    this.tag = tag;
    this.attrs = {};
    this.parentNode = null;
    this.children = [];
    this.options = [];
    this.selectedOptions = [];
    this.title = "";
    this.isConnected = true;
  }
  appendChild(child) {
    if (!child) return child;
    if (child.parentNode && child.parentNode !== this) {
      child.parentNode.removeChild(child);
    }
    child.parentNode = this;
    this.children.push(child);
    return child;
  }
  removeChild(child) {
    const idx = this.children.indexOf(child);
    if (idx >= 0) {
      this.children.splice(idx, 1);
      child.parentNode = null;
    }
    return child;
  }
  contains(target) {
    if (target === this) return true;
    return this.children.some((c) => c instanceof ReparentingNode && c.contains(target));
  }
}

function makeH() {
  const h = (tag, props, ...children) => {
    const el = new ReparentingNode(tag);
    if (props) {
      for (const [k, v] of Object.entries(props)) {
        if (v != null && v !== false) el.attrs[k] = v;
      }
    }
    const add = (item) => {
      if (item == null || item === false) return;
      if (Array.isArray(item)) { for (const x of item) add(x); return; }
      if (item instanceof ReparentingNode) el.appendChild(item);
      else el.children.push(String(item));
    };
    for (const c of children) add(c);
    return el;
  };
  return h;
}

test("T-0981 #1: Simple Mode composer keeps accessSelect inside configPanel instead of stealing it into a discarded accessChip", () => {
  const src = read("ark_studio/web/js/session-workspace.js");
  // Static guard: accessChip must be built conditionally on composerUi.inlineAccessChip.
  const blockStart = src.indexOf("const configPanel = composerConfigOpen");
  const blockEnd = src.indexOf("const selectedAccountOpt =", blockStart);
  assert.ok(blockStart > 0 && blockEnd > blockStart, "expected composer configPanel/accessChip block");
  const snippet = src.slice(blockStart, blockEnd);
  assert.match(
    snippet,
    /const accessChip = composerUi\.inlineAccessChip \? h\("label",[\s\S]*?accessSelect\) : null;/,
    "accessChip must only wrap accessSelect when composerUi.inlineAccessChip is true",
  );

  // Behavioral DOM-reparenting check executing the exact extracted composer wiring in both Simple and Full modes.
  const evalComposerAccess = (simpleMode) => {
    const h = makeH();
    const composerUi = simpleSessionUiOptions(simpleMode, { id: "s1" });
    const accessSelect = new ReparentingNode("select");
    accessSelect.options = [{ textContent: "full access" }];
    accessSelect.selectedOptions = accessSelect.options;
    const providerSelect = new ReparentingNode("select");
    const effortSelect = new ReparentingNode("select");
    const configField = (key, control) => h("label", { class: "sw-config-field", "data-key": key }, control);
    const fn = new Function(
      "h", "t", "icon", "capFirst", "configField",
      "composerConfigOpen", "active", "nextTurnPending", "presetsLoading",
      "providerSelect", "accountSelect", "modelPicker", "efforts", "effortSelect",
      "accessSelect", "compactNote", "composerUi", "choices", "renderWorkerConfigSection",
      "resetChoices", "loadPresets", "refreshWorkers", "session",
      `${snippet}\nreturn { configPanel, accessChip, composerUi };`,
    );
    return {
      accessSelect,
      ...fn(
        h, (k) => k, (n) => h("svg", { "data-icon": n }), (s) => s, configField,
        true, false, false, false,
        providerSelect, null, { control: h("select"), status: null }, [], effortSelect,
        accessSelect, null, composerUi, { access_mode: "full_access" }, () => null,
        () => {}, () => {}, () => {}, { id: "s1" },
      ),
    };
  };

  const simple = evalComposerAccess(true);
  assert.equal(simple.composerUi.inlineAccessChip, false);
  assert.equal(simple.accessChip, null, "Simple Mode must not allocate accessChip");
  assert.ok(
    simple.configPanel.contains(simple.accessSelect),
    "Simple Mode configPanel must retain accessSelect as a live DOM descendant",
  );

  const full = evalComposerAccess(false);
  assert.equal(full.composerUi.inlineAccessChip, true);
  assert.ok(full.accessChip, "Full Mode must allocate inline accessChip");
  assert.ok(full.accessChip.contains(full.accessSelect), "Full Mode accessChip must host accessSelect");
  assert.equal(full.configPanel.contains(full.accessSelect), false, "Full Mode configPanel should not duplicate accessSelect");
});

test("T-0981 #2: Mobile Web Simple Mode filterMobileMenuItems retains assistant & settings from real mobile tabs", () => {
  const allTabs = [...MOBILE_PRIMARY_TABS, ...MOBILE_SECONDARY_TABS];
  const simpleItems = filterMobileMenuItems(allTabs, true);
  assert.deepEqual(
    simpleItems.map((i) => i.workspace || i.id),
    ["home", "map", "execute", "assistant", "settings"],
  );
  assert.ok(simpleItems.some((i) => i.id === "settings"), "mobile Simple Mode must keep settings reachable");
  assert.ok(simpleItems.some((i) => i.id === "assistant"), "mobile Simple Mode must keep assistant reachable");
  assert.equal(simpleItems.some((i) => i.id === "research" || i.id === "production" || i.id === "editor"), false);

  const fullItems = filterMobileMenuItems(allTabs, false);
  assert.equal(fullItems.length, allTabs.length);
});

test("T-0981 #3: .concept-info-popover z-index sits above raised modal backdrop and below image lightbox", () => {
  const helpCss = read("ark_studio/web/css/concept-help.css");
  const appCss = read("ark_studio/web/css/app.css");

  const popMatch = helpCss.match(/\.concept-info-popover\s*\{[^}]*z-index\s*:\s*(\d+)/);
  assert.ok(popMatch, "concept-help.css must declare z-index on .concept-info-popover");
  const popZ = Number(popMatch[1]);

  const raisedMatch = appCss.match(/\.modal-backdrop\.raised\s*\{[^}]*z-index\s*:\s*(\d+)/);
  assert.ok(raisedMatch, "app.css must declare z-index on .modal-backdrop.raised");
  const raisedZ = Number(raisedMatch[1]);

  const ivMatch = appCss.match(/\.iv-overlay\s*\{[^}]*z-index\s*:\s*(\d+)/);
  assert.ok(ivMatch, "app.css must declare z-index on .iv-overlay");
  const ivZ = Number(ivMatch[1]);

  assert.ok(popZ > raisedZ, `expected .concept-info-popover (${popZ}) > .modal-backdrop.raised (${raisedZ})`);
  assert.ok(popZ < ivZ, `expected .concept-info-popover (${popZ}) < .iv-overlay (${ivZ})`);
  assert.ok(popZ >= 2010, `expected .concept-info-popover z-index >= 2010, got ${popZ}`);
});

test("T-0981 #6: renderMap refreshes reused runCtrl when returning to Map › Roadmap", async () => {
  let createCount = 0;
  const setHostCalls = [];
  const refreshCalls = [];
  const runCtrlStub = {
    el: new ReparentingNode("button"),
    projectId: "proj-1",
    ctx: null,
    getState: () => ({ disposed: false }),
    createTrigger: () => new ReparentingNode("button"),
    removeTrigger: () => {},
    setHost: (el) => { setHostCalls.push(el); },
    refresh: (opts) => { refreshCalls.push(opts); },
    stateForProposal: () => ({ visible: true, running: false, disabled: false, title: "" }),
    triggerForProposal: () => {},
    destroy: () => {},
  };

  const mapUrl = new URL("../../ark_studio/web/js/views/map.js", import.meta.url);
  const mapSource = read("ark_studio/web/js/views/map.js");
  const ctxObj = vm.createContext({
    location: { hash: "#/map" },
    console,
    Promise,
    Set,
    Map,
  });

  const stubs = new Map();
  const makeStub = (spec, exportsObj) => {
    const mod = new vm.SyntheticModule(Object.keys(exportsObj), function init() {
      for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
    }, { context: ctxObj, identifier: spec });
    stubs.set(spec, mod);
  };

  const h = makeH();
  makeStub("../api.js", { api: { branches: async () => ({ items: [] }), topics: async () => ({ items: [] }) } });
  makeStub("../dom.js", { h, clear: (el) => { el.children = []; }, emptyState: () => h("div") });
  makeStub("../i18n.js", { t: (k) => k });
  makeStub("../icons.js", { icon: () => h("svg") });
  makeStub("../gantt.js", { GanttView: class {} });
  makeStub("../components.js", { attachGraphHeight: (el) => el });
  makeStub("../state.js", { filtersActive: () => false });
  makeStub("../graph-roadmap.js", {
    roadmapPanel: () => ({ el: h("div"), panel: h("div"), show: () => {}, load: () => {}, destroy: () => {} }),
  });
  makeStub("../schedules-model.js", { parseMapQuery: () => ({ roadmap: false, proposal: "" }) });
  makeStub("../roadmap-proposal.js", {
    createRoadmapProposalReview: () => ({ panel: h("div"), sync: () => {}, reload: () => {}, refreshRunAction: () => {}, destroy: () => {} }),
  });
  makeStub("../roadmap-run-ui.js", {
    createRoadmapRunController: (ctxArg, opts) => {
      createCount += 1;
      runCtrlStub.ctx = ctxArg;
      runCtrlStub.projectId = opts.projectId;
      return runCtrlStub;
    },
  });
  makeStub("../concept-help.js", { buildMapViewsHelpCapsule: () => null });
  makeStub("../demo-preview-guard.js", { isDemoPreviewActive: () => false });
  makeStub("../ui-mode.js", { isSimpleMode: () => false });
  makeStub("../topic-explorer.js", { topicsExplorer: () => null });
  makeStub("../map-scope-ui.js", {
    collectScopeLines: () => [],
    collectScopeTopics: () => [],
    denseGraphBanner: () => null,
    emptyRoadmapCard: () => h("div"),
    filterGraphByScope: (n, e) => ({ nodes: n, edges: e }),
    mapScopePill: () => h("div"),
    mapScopeToTopicRef: () => "",
    parseMapScope: () => ({ kind: "" }),
    scopeDisplayLabel: () => "",
  });
  makeStub("../roadmap-dispatch-ui.js", { openRoadmapGenerateDispatch: () => {} });
  makeStub("./map-page.js", { mapPage: (_ctx, body) => h("div", { class: "map-page" }, body) });
  makeStub("./plan.js", { graphPanel: () => h("div") });

  const mod = new vm.SourceTextModule(mapSource, { context: ctxObj, identifier: mapUrl.href });
  await mod.link((spec) => {
    const found = stubs.get(spec);
    if (!found) throw new Error(`unexpected import: ${spec}`);
    return found;
  });
  await mod.evaluate();

  const ctx = {
    S: { tab: "map", view: "roadmap", project: { id: "proj-1", name: "P1" }, units: [] },
    readOnly: false,
  };
  const host1 = new ReparentingNode("div");
  const host2 = new ReparentingNode("div");

  mod.namespace.renderMap(host1, ctx);
  assert.equal(createCount, 1, "first renderMap creates runCtrl");
  assert.equal(refreshCalls.length, 0, "first creation auto-loads via controller constructor");

  // Simulate returning from Settings › Scheduled tasks back to Map › Roadmap on the same project.
  mod.namespace.renderMap(host2, ctx);
  assert.equal(createCount, 1, "re-entering Map › Roadmap reuses existing runCtrl");
  assert.equal(refreshCalls.length, 1, "reused runCtrl must trigger a silent refresh on re-entry");
  assert.equal(refreshCalls[0]?.silent, true);
  assert.ok(setHostCalls.includes(host2), "reused runCtrl must update host before refreshing");
});

test("T-0981 #7: Simple Mode unstarred .sf-star-btn opacity:0 rule is guarded by @media (hover: hover) and respects line ceiling", () => {
  const css = read("ark_studio/web/css/app.css");
  const lines = css.split("\n").length - (css.endsWith("\n") ? 1 : 0);
  assert.ok(lines <= 9776, `app.css line count (${lines}) must stay within arch ratchet ceiling (9776)`);

  const hoverWrapped = /@media\s*\(\s*hover\s*:\s*hover\s*\)\s*\{\s*\[data-ui-mode="simple"\]\s+\.sf-card\s+\.sf-star-btn:not\(\.is-starred\)\s*\{\s*opacity\s*:\s*0/;
  assert.match(
    css,
    hoverWrapped,
    "Simple Mode unstarred .sf-star-btn opacity:0 hover-reveal must be wrapped inside @media (hover: hover)",
  );

  // Ensure no bare top-level (non-media-wrapped) opacity:0 rule hides .sf-star-btn on touch devices.
  const withoutMedia = css.replace(/@media\s*\(\s*hover\s*:\s*hover\s*\)\s*\{[^}]*\}[^}]*\}\s*\}/g, "");
  assert.doesNotMatch(
    withoutMedia,
    /\[data-ui-mode="simple"\]\s+\.sf-card\s+\.sf-star-btn:not\(\.is-starred\)\s*\{\s*opacity\s*:\s*0/,
    "no bare unguarded opacity:0 rule may remain for Simple Mode .sf-star-btn",
  );
});
