// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/plugin_platform_p1.test.mjs
// ARK Plugin Platform v2 — Phase P1 (T-0289, Decision D-0121):
//   1. Safe pure `evaluateWhen` expression evaluator (no eval / new Function)
//   2. Keybinding parser & matcher (Win/Linux vs Mac + modifier guard)
//   3. Cordis reversible microkernel `PluginScope` + `PluginRegistry` zero-residue disposal
//   4. Plugin configuration store persistence & type coercion
//   5. Manifest v2 validation (v1 compat + v2 contributes + activationEvents + P1 permissions + RPC gate)
//   6. Official Showcase Plugin ("VS Code Multi-Pane Review Studio") bundle & default-off check
//   7. Host wiring, Native Widget Bridge, inspector focusSection fix, SW precache & CSS hygiene
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const PURE = ["workbench-model.js", "plugin-api.js", "view-plugins.js", "plugin-bundle.js", "plugin-core.js", "split-layout-model.js"];
const cache = new Map();
async function load(name) {
  if (cache.has(name)) return cache.get(name);
  if (!PURE.includes(name)) throw new Error(`${name} is not a pure module`);
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  cache.set(name, mod);
  await mod.link((specifier) => load(specifier.replace(/^\.\//, "")));
  return mod;
}
async function ns(name) {
  const mod = await load(name);
  if (mod.status !== "evaluated") await mod.evaluate();
  return mod.namespace;
}

const pc = await ns("plugin-core.js");
const vp = await ns("view-plugins.js");
const pb = await ns("plugin-bundle.js");

function fakeStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    map,
  };
}

test("P1.1: evaluateWhen supports &&, ||, !, parens, ==, !=, in, dotted keys without eval", async () => {
  const rawSrc = await readFile(new URL("../../ark_studio/web/js/plugin-core.js", import.meta.url), "utf8");
  const codeOnly = rawSrc.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|\s)\/\/.*$/gm, "");
  assert.doesNotMatch(codeOnly, /\beval\s*\(/, "plugin-core.js must never call eval()");
  assert.doesNotMatch(codeOnly, /new\s+Function\b/, "plugin-core.js must never call new Function()");

  const ctx = {
    inspectorOpen: true,
    unitType: "task",
    unitStatus: "review",
    view: "overview",
    layoutMode: "workbench",
    unit: { type: "task", nested: { score: 3 } },
    tags: ["p1", "review"],
    flags: { beta: true },
  };

  assert.equal(pc.evaluateWhen("", ctx), true);
  assert.equal(pc.evaluateWhen("   ", ctx), true);
  assert.equal(pc.evaluateWhen("inspectorOpen", ctx), true);
  assert.equal(pc.evaluateWhen("!inspectorOpen", ctx), false);
  assert.equal(pc.evaluateWhen("inspectorOpen && unitType == 'task'", ctx), true);
  assert.equal(pc.evaluateWhen("inspectorOpen && unitType != 'note'", ctx), true);
  assert.equal(pc.evaluateWhen("unitType == 'note' || unitStatus == 'review'", ctx), true);
  assert.equal(pc.evaluateWhen("(unitType == 'note' || unitType == 'task') && !false", ctx), true);
  assert.equal(pc.evaluateWhen("unit.type == 'task' && unit.nested.score == 3", ctx), true);
  assert.equal(pc.evaluateWhen("unitType in ['task', 'claim', 'artifact']", ctx), true);
  assert.equal(pc.evaluateWhen("unitType in ['note', 'claim']", ctx), false);
  assert.equal(pc.evaluateWhen("'p1' in tags", ctx), true);
  assert.equal(pc.evaluateWhen("'beta' in flags", ctx), true);

  // Prototype-chain keys and malformed syntax safely evaluate to false.
  assert.equal(pc.evaluateWhen("constructor", ctx), false);
  assert.equal(pc.evaluateWhen("unit.__proto__", ctx), false);
  assert.equal(pc.evaluateWhen("'toString' in flags", ctx), false);
  assert.equal(pc.evaluateWhen("(inspectorOpen &&", ctx), false);
  assert.equal(pc.evaluateWhen("inspectorOpen && 'unterminated", ctx), false);
});

test("P1.1: parseKeybinding & matchesKeybinding handle modifiers and Mac overrides", () => {
  const kb = { command: "review.open", key: "Ctrl+Shift+M", mac: "Cmd+Shift+M" };
  assert.equal(pc.hasModifierShortcut(kb.key), true);
  assert.equal(pc.hasModifierShortcut("m"), false);
  assert.equal(pc.hasModifierShortcut("Shift+M"), false);

  const winEvent = { ctrlKey: true, metaKey: false, altKey: false, shiftKey: true, key: "M", code: "KeyM" };
  const macEvent = { ctrlKey: false, metaKey: true, altKey: false, shiftKey: true, key: "m", code: "KeyM" };
  assert.equal(pc.matchesKeybinding(winEvent, kb, { isMac: false }), true);
  assert.equal(pc.matchesKeybinding(winEvent, kb, { isMac: true }), false);
  assert.equal(pc.matchesKeybinding(macEvent, kb, { isMac: true }), true);
  assert.equal(pc.matchesKeybinding(macEvent, kb, { isMac: false }), false);
});

test("P1.1: Cordis PluginScope disposes 100% of commands, menus, keybindings, statusBar, slots, views, listeners, and effects with zero residue", () => {
  const pendingFlushes = [];
  const reg = pc.createPluginRegistry({ schedule: (fn) => pendingFlushes.push(fn) });
  let changeEvents = 0;
  reg.onChange(() => { changeEvents += 1; });

  const scope = reg.createScope("demo-plugin");
  const lifecycle = [];
  let ranArg = null;

  // Effect + listener cleanup tracking
  const fakeTarget = {
    listeners: new Map(),
    addEventListener(ev, fn) { this.listeners.set(ev, fn); },
    removeEventListener(ev, fn) { if (this.listeners.get(ev) === fn) this.listeners.delete(ev); },
  };
  scope.effect(() => () => lifecycle.push("effect-1"));
  scope.on(fakeTarget, "custom", () => {});
  scope.onDispose(() => lifecycle.push("manual-dispose"));

  scope.registerCommand({
    id: "demo.hello", title: "Say Hello", icon: "sparkles", category: "Demo",
    when: "inspectorOpen", handler: (x) => { ranArg = x; return "ok"; },
  });
  scope.registerMenu("node/context", { command: "demo.hello", title: "Hello Node", when: "unitType == 'task'" });
  scope.registerMenu("inspector/title", { command: "demo.hello", icon: "sparkles" });
  scope.registerKeybinding({ command: "demo.hello", key: "Ctrl+Shift+H", when: "inspectorOpen" });
  scope.registerStatusBar({ id: "demo.sb", text: "Demo Active", command: "demo.hello", alignment: "right", priority: 10 });
  scope.registerSlot({ target: "inspector.header", mode: "after", component: "demo-chip", when: "inspectorOpen" });
  scope.registerNavTab({ id: "studio", title: "Studio", titles: { en: "Studio", zh: "工作台" }, icon: "columns", order: 5 });
  scope.registerViewContainer({ id: "demo-vc", title: "Demo", location: "right" });
  scope.registerView({ id: "demo-v", name: "Demo View", container: "demo-vc" });
  scope.registerConfig({ title: "Demo Config", properties: { enabled: { type: "boolean", default: true } } });

  // Single debounced notification for the entire batch of registrations
  assert.equal(pendingFlushes.length, 1);
  pendingFlushes.pop()();
  assert.equal(changeEvents, 1);

  assert.equal(reg.hasActiveExtensions(), true);
  assert.equal(reg.getCommands({ inspectorOpen: true }).length, 1);
  assert.equal(reg.getCommands({ inspectorOpen: false }).length, 0);
  assert.equal(reg.getMenus("node/context", { unitType: "task" }).length, 1);
  assert.equal(reg.getMenus("node/context", { unitType: "note" }).length, 0);
  assert.equal(reg.getSlots("inspector.header", { inspectorOpen: true }).length, 1);
  assert.equal(reg.getNavTabs().length, 1);
  assert.equal(reg.getNavTabs()[0].id, "studio");
  assert.equal(reg.getStatusBarItems({ inspectorOpen: true }).length, 1);
  assert.equal(reg.executeCommand("demo.hello", "T-0289"), "ok");
  assert.equal(ranArg, "T-0289");
  assert.equal(fakeTarget.listeners.size, 1);

  // Dispose must clean up 100% with LIFO order and fire ONE debounced change event.
  scope.dispose();
  assert.equal(scope.disposed, true);
  assert.equal(pendingFlushes.length, 1, "dispose schedules a single debounced change event");
  pendingFlushes.pop()();
  assert.equal(changeEvents, 2);

  // Idempotent double-dispose does nothing extra.
  scope.dispose();
  assert.equal(pendingFlushes.length, 0);

  // Zero residue verification across every registry map and DOM listener!
  assert.equal(fakeTarget.listeners.size, 0, "event listener removed");
  assert.deepEqual(lifecycle, ["manual-dispose", "effect-1"], "cleanups run in LIFO order");
  assert.equal(reg.hasActiveExtensions(), false);
  assert.deepEqual(reg.snapshot(), {
    commands: 0, menus: 0, keybindings: 0, statusBar: 0,
    slots: 0, navTabs: 0, homeWidgets: 0, views: 0, viewsContainers: 0, configs: 0, scopes: 0,
  });
});

test("P1.1: plugin configuration store persists under ark.pluginConfig.<pluginId> with schema coercion", () => {
  const store = fakeStorage();
  const schema = {
    title: "Test Config",
    properties: {
      ratio: { type: "number", default: 0.55 },
      showMedia: { type: "boolean", default: true },
      mode: { type: "enum", enum: ["compact", "full"], default: "full" },
      label: { type: "string", default: "Studio" },
    },
  };

  assert.equal(pc.pluginConfigStorageKey("my-plugin"), "ark.pluginConfig.my-plugin");
  assert.deepEqual(pc.loadPluginConfig("my-plugin", schema, store), {
    ratio: 0.55, showMedia: true, mode: "full", label: "Studio",
  });

  pc.setPluginConfigValue("my-plugin", "ratio", "0.7", schema, store);
  pc.setPluginConfigValue("my-plugin", "showMedia", false, schema, store);
  pc.setPluginConfigValue("my-plugin", "mode", "invalid-enum", schema, store);
  assert.equal(pc.getPluginConfigValue("my-plugin", "ratio", schema, store), 0.7);
  assert.equal(pc.getPluginConfigValue("my-plugin", "showMedia", schema, store), false);
  assert.equal(pc.getPluginConfigValue("my-plugin", "mode", schema, store), "full");
  assert.ok(store.getItem("ark.pluginConfig.my-plugin"));

  pc.clearPluginConfig("my-plugin", store);
  assert.equal(store.getItem("ark.pluginConfig.my-plugin"), null);
});

test("P1.1: JS validateManifest mirrors Go Manifest v2 schema, v1 compat, and P1 RPC permission gate", () => {
  const base = {
    id: "v2-studio", name: "V2 Studio", version: "1.0.0", icon: "columns",
    location: "right", titles: { en: "V2 Studio", zh: "V2 工作台" }, entry: "index.html",
  };
  // v1 compat
  const v1 = vp.validateManifest(base);
  assert.equal(v1.ok, true);
  assert.equal(v1.manifest.contributes, undefined);

  // v2 full contributes
  const v2 = vp.validateManifest({
    ...base,
    manifest_version: 2,
    permissions: ["commands:register", "ui:split", "ui:statusbar", "config:write"],
    activationEvents: ["onStartupFinished", "onCommand:v2.open", "onUnitType:task"],
    contributes: {
      commands: [{ id: "v2.open", title: "Open V2", icon: "columns", category: "Studio" }],
      menus: { "node/context": [{ command: "v2.open", when: "unitType == 'task'" }] },
      keybindings: [{ command: "v2.open", key: "Ctrl+Shift+M", mac: "Cmd+Shift+M" }],
      viewsContainers: [{ id: "v2-vc", title: "V2", location: "right" }],
      views: [{ id: "v2.pane", name: "Pane", container: "v2-vc", slot: "inspector.body", entry: "pane.html" }],
      statusBar: [{ id: "v2.sb", text: "V2", command: "v2.open", alignment: "right", priority: 20 }],
      configuration: { title: "V2", properties: { ratio: { type: "number", default: 0.5 } } },
      slots: [
        { target: "inspector.header", mode: "after", component: "badge" },
        { target: "main.top", mode: "before", entry: "ribbon.html", height: 64 },
      ],
      navTabs: [
        { id: "studio", title: "Studio", titles: { en: "Studio", zh: "工作台" }, icon: "columns", order: 1 },
      ],
    },
  });
  assert.equal(v2.ok, true, JSON.stringify(v2.errors));
  assert.equal(v2.manifest.manifest_version, 2);
  for (const perm of ["commands:register", "ui:split", "ui:statusbar", "config:write"]) {
    assert.equal(vp.confirmMode(perm), "none", `${perm} must be install-time grant`);
  }

  // Invalid v2 fields rejected
  assert.equal(vp.validateManifest({ ...base, manifest_version: 9 }).ok, false);
  assert.equal(vp.validateManifest({ ...base, activationEvents: ["onBad:x"] }).ok, false);
  assert.equal(vp.validateManifest({ ...base, contributes: { menus: { "bad/loc": [{ command: "a" }] } } }).ok, false);
  assert.equal(vp.validateManifest({ ...base, contributes: { slots: [{ target: "inspector.body", mode: "bogus" }] } }).ok, false);

  // P1 RPC gate enforces permissions (config.get is read-only without config:write; config.set still requires config:write)
  const call = (method, params) => ({ type: "ark-plugin-call", channel: "ch-p1", id: 1, method, params });
  assert.equal(vp.gateRequest(call("config.get", { key: "ratio" }), { granted: [], channel: "ch-p1" }).ok, true);
  const rpcCases = [
    ["commands.register", "commands:register", { id: "v2.open", title: "Open" }],
    ["commands.execute", "commands:register", { id: "v2.open" }],
    ["statusbar.set", "ui:statusbar", { id: "v2.sb", text: "Ready" }],
    ["config.set", "config:write", { key: "ratio", value: 0.6 }],
    ["ui.split.open", "ui:split", { id: "ws", title: "Studio", tree: { type: "pane", id: "p1", widget: { kind: "body" } } }],
    ["ui.split.close", "ui:split", { id: "ws" }],
    ["views.split", "ui:split", { direction: "right" }],
  ];
  for (const [method, perm, params] of rpcCases) {
    assert.equal(vp.gateRequest(call(method, params), { granted: [], channel: "ch-p1" }).code, "permission_denied");
    assert.equal(vp.gateRequest(call(method, params), { granted: [perm], channel: "ch-p1" }).ok, true);
  }
});

test("P1.3: official showcase plugin manifest & HTML bundle validate cleanly and default OFF", async () => {
  const manifestJson = JSON.parse(await readFile(
    new URL("../../ark_studio/web/plugins/multi-pane-review/manifest.json", import.meta.url), "utf8",
  ));
  const res = vp.validateManifest(manifestJson);
  assert.equal(res.ok, true, JSON.stringify(res.errors));
  assert.equal(res.manifest.id, "multi-pane-review");
  assert.equal(res.manifest.manifest_version, 2);

  const html = await readFile(
    new URL("../../ark_studio/web/plugins/multi-pane-review/index.html", import.meta.url), "utf8",
  );
  const bundle = pb.parseHtmlBundle(html);
  assert.equal(bundle.manifest.id, "multi-pane-review");
  assert.match(bundle.html, /openSplitWorkspace/);

  // Registering its declarative contributions into a Cordis scope and disposing leaves zero residue.
  const reg = pc.createPluginRegistry({ schedule: (fn) => fn() });
  const scope = reg.createScope(res.manifest.id);
  scope.registerContributions(res.manifest);
  assert.ok(reg.getCommands().length >= 1);
  assert.ok(reg.getMenus("inspector/title").length >= 1);
  assert.ok(reg.getMenus("node/context").length >= 1);
  assert.ok(reg.getStatusBarItems().length >= 1);
  assert.ok(reg.getConfigSchema("multi-pane-review"));
  scope.dispose();
  assert.equal(reg.hasActiveExtensions(), false);
});

test("P1.2 & D-0121: Native Widget Bridge, host wiring, inspector focusSection fix, SW v578-p1, and CSS hygiene", async () => {
  const splitUiSrc = await readFile(new URL("../../ark_studio/web/js/split-layout-ui.js", import.meta.url), "utf8");
  for (const kind of ['kind === "body"', 'kind === "comments"', 'kind === "media"', 'kind === "review-bar"', 'kind === "outline"']) {
    assert.ok(splitUiSrc.includes(kind), `split-layout-ui.js wires Native Widget Bridge for ${kind}`);
  }
  assert.match(splitUiSrc, /commentsSection/);
  assert.match(splitUiSrc, /reviewPanel/);
  assert.match(splitUiSrc, /openImageLightbox/);

  // Verify v578 inspector bugfix (focusSection / focusCommentId destructured in renderInspector, no ReferenceError `options.focus*`)
  const inspectorSrc = await readFile(new URL("../../ark_studio/web/js/inspector.js", import.meta.url), "utf8");
  const renderInspSrc = inspectorSrc.slice(inspectorSrc.indexOf("function renderInspector"));
  assert.match(renderInspSrc, /focusSection\s*=\s*""/);
  assert.match(renderInspSrc, /focusCommentId\s*=\s*null/);
  assert.doesNotMatch(renderInspSrc, /options\.focusCommentId/);
  assert.doesNotMatch(renderInspSrc, /options\.focusSection/);
  assert.match(inspectorSrc, /pluginInspectorTitleActions/);
  assert.match(inspectorSrc, /pluginInspectorSlots/);

  // Verify host extension point wiring
  const appSrc = await readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  assert.match(appSrc, /pluginPaletteCommands/);
  assert.match(appSrc, /pluginKeyDown/);

  const menuSrc = await readFile(new URL("../../ark_studio/web/js/unit-menu.js", import.meta.url), "utf8");
  assert.match(menuSrc, /pluginUnitMenuItems/);

  const wbSrc = await readFile(new URL("../../ark_studio/web/js/workbench.js", import.meta.url), "utf8");
  assert.match(wbSrc, /pluginRegistry\.getStatusBarItems/);
  assert.match(wbSrc, /splitViewInWorkbench/);

  // Verify Service Worker precache & CACHE_VERSION
  const swSrc = await readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  assert.match(swSrc, /CACHE_VERSION\s*=\s*"ark-shell-v\d+(?:-[a-z0-9]+)*"/);
  for (const asset of [
    "./js/plugin-core.js",
    "./js/split-layout-model.js",
    "./js/split-layout-ui.js",
    "./js/plugin-showcase-review.js",
    "./plugin-frame.html",
    "./plugins/multi-pane-review/manifest.json",
    "./plugins/multi-pane-review/index.html",
  ]) {
    assert.ok(swSrc.includes(`"${asset}"`), `sw.js precaches ${asset}`);
  }

  const cssSrc = await readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  // Verify Round-2 fixes (T-0354):
  // Bug #1: renderMediaWidget uses resolveSplitMediaUrl (never object-returning mediaSource as img src)
  assert.match(splitUiSrc, /export function resolveSplitMediaUrl/);
  assert.doesNotMatch(splitUiSrc, /const src = mediaSource\(item/);
  // Bug #2: plugin-host wires renderSlot + pluginMainSlots
  const hostSrc = await readFile(new URL("../../ark_studio/web/js/plugin-host.js", import.meta.url), "utf8");
  assert.match(hostSrc, /renderSlot,/);
  assert.match(hostSrc, /export function pluginMainSlots/);
  assert.match(hostSrc, /export function mountPluginMainWorkspace/);
  // Bug #3: lazy auto-activation + pending command queue
  assert.match(hostSrc, /flushPendingCommands/);
  assert.match(hostSrc, /activatePluginInBackground/);
  // Bug #4: workbench consumes viewsContainers & views
  assert.match(wbSrc, /pluginRegistry\.getViewContainers/);
  assert.match(wbSrc, /pluginRegistry\.getViews/);
  // Bug #5: Escape bridge from custom & plugin iframes
  assert.match(splitUiSrc, /ark-split-escape/);
  assert.match(splitUiSrc, /ark:split-escape/);
  const frameSrc = await readFile(new URL("../../ark_studio/web/plugin-frame.html", import.meta.url), "utf8");
  assert.match(frameSrc, /ark-plugin-escape/);
  // Bug #6: live config:changed push + inspector .uid protection
  assert.match(hostSrc, /PLUGIN_CONFIG_CHANGED/);
  assert.match(cssSrc, /\.drawer-identity \.uid\{flex-shrink:0;white-space:nowrap\}/);
  // Top-bar plugin nav tabs + center-stage routing
  assert.match(appSrc, /pluginNavTabs/);
  assert.match(appSrc, /mountPluginMainWorkspace/);
  assert.match(appSrc, /plugin-nav-tab/);

  // Verify our new P1 CSS section has zero backdrop-filter: blur and zero raw px/rem font-size
  const p1Block = cssSrc.slice(cssSrc.indexOf("/* Plugin Platform P1"));
  assert.ok(p1Block.length > 200, "P1 CSS section exists");
  assert.doesNotMatch(p1Block, /backdrop-filter\s*:\s*blur/i, "no backdrop-filter blur in P1 CSS");
  assert.doesNotMatch(p1Block, /font-size\s*:\s*[\d.]+(?:px|rem)/i, "no raw px/rem font-size in P1 CSS");
});
