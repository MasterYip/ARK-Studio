// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/plugin_context_menus.test.mjs
// T-1017: Unified site-wide plugin context menu extension points and official
// Git Graph "Open in Git Graph" integration from the Resources view.

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const WEB = new URL("../../ark_studio/web/js/", import.meta.url);
const PURE = ["workbench-model.js", "plugin-api.js", "view-plugins.js", "plugin-core.js", "git-graph-model.js"];
const pureCache = new Map();

async function loadPure(name) {
  if (pureCache.has(name)) return pureCache.get(name);
  const source = await readFile(new URL(name, WEB), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  pureCache.set(name, mod);
  await mod.link((specifier) => loadPure(specifier.replace(/^\.\//, "")));
  return mod;
}

async function nsPure(name) {
  const mod = await loadPure(name);
  if (mod.status !== "evaluated") await mod.evaluate();
  return mod.namespace;
}

const vp = await nsPure("view-plugins.js");
const pc = await nsPure("plugin-core.js");
const gm = await nsPure("git-graph-model.js");

const HTML_NS = "http://www.w3.org/1999/xhtml";
const SVG_NS = "http://www.w3.org/2000/svg";

class FakeEl {
  constructor(tag, ns = HTML_NS) {
    this.tagName = ns === SVG_NS ? String(tag) : String(tag).toUpperCase();
    this.namespaceURI = ns;
    this.children = [];
    this.attrs = {};
    this.style = {};
    this.dataset = {};
    this.listeners = new Map();
    this._className = "";
    this.textContent = "";
    this.value = "";
    this.checked = false;
    const el = this;
    this.classList = {
      add(...names) { el._className = [...new Set([...el._className.split(" ").filter(Boolean), ...names])].join(" "); },
      remove(...names) { el._className = el._className.split(" ").filter((n) => n && !names.includes(n)).join(" "); },
      toggle(name, on) { if (on ?? !this.contains(name)) this.add(name); else this.remove(name); },
      contains(name) { return el._className.split(" ").includes(name); },
    };
  }
  get className() { return this._className; }
  set className(v) { this._className = String(v); }
  appendChild(c) { if (c !== null && c !== undefined && c !== false) this.children.push(c); return c; }
  append(...cs) { for (const c of cs) this.appendChild(c); }
  replaceChildren(...cs) { this.children = []; this.append(...cs); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === "class") this._className = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(type, fn) { if (!this.listeners.has(type)) this.listeners.set(type, []); this.listeners.get(type).push(fn); }
  removeEventListener() {}
  emit(type, props = {}) {
    const ev = { type, target: this, preventDefault() { this.defaultPrevented = true; }, ...props };
    for (const fn of this.listeners.get(type) || []) fn(ev);
    return ev;
  }
  contains(node) { return node === this || this.children.some((c) => c instanceof FakeEl && c.contains(node)); }
  focus() { this.focused = true; }
  get isConnected() { return true; }
  get text() { return [this.textContent, ...this.children.map((c) => (c instanceof FakeEl ? c.text : String(c)))].join(" "); }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) if (c instanceof FakeEl) c.findAll(pred, out);
    return out;
  }
}

function makeH() {
  return (tag, props, ...children) => {
    const el = new FakeEl(tag);
    for (const [key, value] of Object.entries(props || {})) {
      if (value === undefined || value === null || value === false) continue;
      if (key === "class") el.className = value;
      else if (key === "style") Object.assign(el.style, value);
      else if (key === "dataset") Object.assign(el.dataset, value);
      else if (key.startsWith("on") && typeof value === "function") el.addEventListener(key.slice(2), value);
      else if (key === "checked") el.checked = Boolean(value);
      else if (key === "selected") el.selected = Boolean(value);
      else if (key === "value") el.value = value;
      else el.setAttribute(key, value);
    }
    for (const child of children.flat(Infinity)) {
      if (child === null || child === undefined || child === false) continue;
      el.appendChild(child instanceof FakeEl ? child : String(child));
    }
    return el;
  };
}

async function loadPluginMenus() {
  const context = vm.createContext({
    console, Object, Array, Map, Set, Number, String, Boolean, Math, JSON, Promise, Error,
  });
  const domCore = new vm.SyntheticModule(["h"], function () {
    this.setExport("h", makeH());
  }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () {
    this.setExport("icon", (name, size) => {
      const svg = new FakeEl("svg", SVG_NS);
      svg.dataset.icon = name;
      svg.dataset.size = size || "";
      return svg;
    });
  }, { context });
  const coreMod = new vm.SourceTextModule(await readFile(new URL("plugin-core.js", WEB), "utf8"), { context });
  await coreMod.link(() => { throw new Error("unexpected plugin-core import"); });
  await coreMod.evaluate();

  const menusMod = new vm.SourceTextModule(await readFile(new URL("plugin-menus.js", WEB), "utf8"), { context });
  await menusMod.link((specifier) => {
    if (specifier === "./dom.js") return domCore;
    if (specifier === "./icons.js") return icons;
    if (specifier === "./plugin-core.js") return coreMod;
    throw new Error(`unexpected plugin-menus import: ${specifier}`);
  });
  await menusMod.evaluate();
  return { menus: menusMod.namespace, core: coreMod.namespace };
}

async function loadGitGraphPluginHarness({ shellOn = true, viewDisplayed = true } = {}) {
  const calls = {
    showView: [],
    focusRepo: [],
    openFullscreen: 0,
    registeredViews: new Set(),
  };
  const context = vm.createContext({
    console, Object, Array, Map, Set, Number, String, Boolean, Math, JSON, Promise, Error,
  });
  const coreMod = new vm.SourceTextModule(await readFile(new URL("plugin-core.js", WEB), "utf8"), { context });
  await coreMod.link(() => { throw new Error("unexpected core import"); });
  await coreMod.evaluate();
  const modelMod = new vm.SourceTextModule(await readFile(new URL("git-graph-model.js", WEB), "utf8"), { context });
  await modelMod.link(() => { throw new Error("unexpected model import"); });
  await modelMod.evaluate();

  const i18nMod = new vm.SyntheticModule(["t"], function () {
    this.setExport("t", (k) => k);
  }, { context });
  const cfgMod = new vm.SyntheticModule(["OFFICIAL_PLUGINS_CHANGED", "PLUGIN_CONFIG_CHANGED", "getOfficialPluginSchema", "resolvePluginConfig"], function () {
    this.setExport("OFFICIAL_PLUGINS_CHANGED", "ark:official-plugins-changed");
    this.setExport("PLUGIN_CONFIG_CHANGED", "ark:plugin-config-changed");
    this.setExport("getOfficialPluginSchema", () => null);
    this.setExport("resolvePluginConfig", () => ({ defaultCommitLimit: 120, showRemoteBranches: true }));
  }, { context });
  const hostMod = new vm.SyntheticModule(["registerBuiltinView", "unregisterViewPlugin", "registry"], function () {
    this.setExport("registerBuiltinView", (id) => { calls.registeredViews.add(id); });
    this.setExport("unregisterViewPlugin", (id) => { calls.registeredViews.delete(id); });
    this.setExport("registry", { has: (id) => calls.registeredViews.has(id) });
  }, { context });
  const wbMod = new vm.SyntheticModule(["showView", "isViewDisplayed", "shellActive"], function () {
    this.setExport("showView", (id, vis) => { calls.showView.push({ id, vis }); });
    this.setExport("isViewDisplayed", () => viewDisplayed);
    this.setExport("shellActive", () => shellOn);
  }, { context });
  const viewMod = new vm.SyntheticModule(["createGitGraphPanel"], function () {
    this.setExport("createGitGraphPanel", () => ({
      el: new FakeEl("div"),
      shown: () => Promise.resolve(),
      refresh: () => Promise.resolve(),
      focusRepo: (target) => { calls.focusRepo.push(target); return Promise.resolve(); },
      openFullscreen: () => { calls.openFullscreen += 1; },
    }));
  }, { context });

  const pluginMod = new vm.SourceTextModule(await readFile(new URL("git-graph-plugin.js", WEB), "utf8"), { context });
  await pluginMod.link((specifier) => {
    if (specifier === "./i18n.js") return i18nMod;
    if (specifier === "./plugin-host.js") return hostMod;
    if (specifier === "./plugin-core.js") return coreMod;
    if (specifier === "./plugin-configs.js") return cfgMod;
    if (specifier === "./workbench.js") return wbMod;
    if (specifier === "./git-graph-view.js") return viewMod;
    if (specifier === "./git-graph-model.js") return modelMod;
    throw new Error(`unexpected git-graph-plugin import: ${specifier}`);
  });
  await pluginMod.evaluate();

  const domCore = new vm.SyntheticModule(["h"], function () { this.setExport("h", makeH()); }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () { this.setExport("icon", () => new FakeEl("svg", SVG_NS)); }, { context });
  const menusMod = new vm.SourceTextModule(await readFile(new URL("plugin-menus.js", WEB), "utf8"), { context });
  await menusMod.link((specifier) => {
    if (specifier === "./dom.js") return domCore;
    if (specifier === "./icons.js") return icons;
    if (specifier === "./plugin-core.js") return coreMod;
    throw new Error(`unexpected plugin-menus import: ${specifier}`);
  });
  await menusMod.evaluate();

  return { plugin: pluginMod.namespace, menus: menusMod.namespace, core: coreMod.namespace, calls };
}

async function createGitGraphViewPanel(payload, options = {}) {
  const body = new FakeEl("body");
  const context = vm.createContext({
    document: {
      body,
      activeElement: null,
      createElement: (tag) => new FakeEl(tag, HTML_NS),
      createElementNS: (ns, tag) => new FakeEl(tag, ns),
      addEventListener() {},
      removeEventListener() {},
    },
    console, Date, Math, JSON, Number, String, Array, Object, Set, Map, Promise, Error, Intl,
  });
  const dom = new vm.SyntheticModule(["h", "clear", "fmtDateTime"], function () {
    this.setExport("h", makeH());
    this.setExport("clear", (el) => { el.children = []; });
    this.setExport("fmtDateTime", (v) => v || "—");
  }, { context });
  const i18n = new vm.SyntheticModule(["t"], function () { this.setExport("t", (k) => k); }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () { this.setExport("icon", () => new FakeEl("svg", SVG_NS)); }, { context });
  const api = new vm.SyntheticModule(["api"], function () {
    this.setExport("api", { gitGraph: async () => payload, gitGraphCommit: async () => null });
  }, { context });
  const model = new vm.SourceTextModule(await readFile(new URL("git-graph-model.js", WEB), "utf8"), { context });
  await model.link(() => { throw new Error("unexpected model import"); });
  await model.evaluate();
  const detail = new vm.SourceTextModule(await readFile(new URL("git-graph-detail.js", WEB), "utf8"), { context });
  await detail.link((s) => ({ "./dom.js": dom, "./i18n.js": i18n, "./icons.js": icons, "./git-graph-model.js": model }[s]));
  await detail.evaluate();
  const diff = new vm.SyntheticModule(["openGitGraphDiffModal"], function () {
    this.setExport("openGitGraphDiffModal", () => ({ close() {} }));
  }, { context });
  const view = new vm.SourceTextModule(await readFile(new URL("git-graph-view.js", WEB), "utf8"), { context });
  await view.link((s) => ({ "./dom.js": dom, "./i18n.js": i18n, "./icons.js": icons, "./api.js": api, "./git-graph-model.js": model, "./git-graph-detail.js": detail, "./git-graph-diff.js": diff }[s]));
  await view.evaluate();
  return { panel: view.namespace.createGitGraphPanel({ fetchGraph: async () => payload, ...options }), body };
}

test("all 9 menu locations are allowed in JS validateManifest and mirror Go AllowedMenuLocations", async () => {
  const want = [
    "node/context",
    "inspector/title",
    "editor/title",
    "statusBar/menu",
    "resource/context",
    "session/context",
    "explorer/context",
    "topic/context",
    "home/widget/context",
  ];
  assert.deepEqual([...vp.PLUGIN_MENU_LOCATIONS], want);

  const goSrc = await readFile(new URL("../../ark_studio/server/internal/plugins/manifest.go", import.meta.url), "utf8");
  for (const loc of want) {
    assert.ok(goSrc.includes(`"${loc}"`), `Go AllowedMenuLocations must include ${loc}`);
  }

  const menus = Object.fromEntries(want.map((loc) => [loc, [{ command: "demo.run", group: "navigation@1" }]]));
  const res = vp.validateManifest({
    manifest_version: 2,
    id: "menu-demo",
    name: "Menu Demo",
    version: "1.0.0",
    titles: { en: "Menu Demo" },
    entry: "index.html",
    contributes: {
      commands: [{ id: "demo.run", title: "Demo Run", icon: "git" }],
      menus,
    },
  });
  assert.equal(res.ok, true, JSON.stringify(res.errors));
  assert.equal(Object.keys(res.manifest.contributes.menus).length, 9);

  for (const bad of ["topbar/hack", "resource/unknown", "home/context", "session/title"]) {
    const out = vp.validateManifest({
      manifest_version: 2,
      id: "menu-bad",
      name: "Bad",
      version: "1.0.0",
      titles: "Bad",
      contributes: { menus: { [bad]: [{ command: "demo.run" }] } },
    });
    assert.equal(out.ok, false, `must reject unknown menu location ${bad}`);
  }
});

test("pluginMenuItems & pluginTitleActions evaluate when clauses, group separators, command fallbacks and payloads", async () => {
  const { menus, core } = await loadPluginMenus();
  const reg = core.createPluginRegistry();
  menus.setPluginMenuContextProvider(() => ({ tab: "resources", theme: "dark", layoutMode: "workbench" }));

  const invoked = [];
  const scope = reg.createScope("demo-menus");
  scope.registerCommand({
    id: "demo.open",
    title: "Open Resource",
    icon: "git",
    handler: (payload) => { invoked.push({ cmd: "demo.open", payload }); return "opened"; },
  });
  scope.registerCommand({
    id: "demo.inspect",
    title: "Inspect File",
    icon: "eye",
    handler: (payload) => { invoked.push({ cmd: "demo.inspect", payload }); },
  });
  scope.registerCommand({
    id: "demo.session",
    title: "Session Tool",
    icon: "terminal",
    handler: (payload) => { invoked.push({ cmd: "demo.session", payload }); },
  });

  // Two groups ("navigation@1" and "tools@1") + an entry that fails `when`.
  scope.registerMenu("resource/context", { command: "demo.inspect", group: "tools@2", title: "Secondary Tool", when: "deviceOnline" });
  scope.registerMenu("resource/context", { command: "demo.open", group: "navigation@1", when: "resourceKind == 'repository' && resourceReachable" });
  scope.registerMenu("resource/context", { command: "demo.session", group: "tools@1", when: "resourceKind == 'gpu'" });
  scope.registerMenu("explorer/context", { command: "demo.inspect", when: "!isDir && fileExt == 'md'" });
  scope.registerMenu("session/context", { command: "demo.session", when: "sessionPlatform == 'claude'" });
  scope.registerMenu("topic/context", { command: "demo.inspect", when: "topicId == 'T-1'" });
  scope.registerMenu("home/widget/context", { command: "demo.inspect", when: "widgetId == 'quota_health'" });
  scope.registerMenu("editor/title", { command: "demo.inspect", when: "fileExt == 'md'" });
  scope.registerMenu("node/context", { command: "demo.inspect", when: "unitType == 'task'" });

  const { context: rCtx, payload: rPayload } = menus.resourceMenuContext(
    { id: "host:gpu1", label: "GPU-1", kind: "host", status: { state: "online" } },
    { id: "r1", kind: "repository", label: "ARK", path: "/work/ark", setup_key: "project/ark" },
  );
  const resItems = menus.pluginMenuItems("resource/context", rCtx, rPayload, { registry: reg });
  // Expect: navigation@1 item ("Open Resource"), separator, tools@2 item ("Secondary Tool").
  assert.equal(resItems.length, 3);
  assert.equal(resItems[0].label, "Open Resource");
  assert.equal(resItems[0].icon, "git");
  assert.equal(resItems[1].separator, true);
  assert.equal(resItems[2].label, "Secondary Tool");
  assert.equal(resItems[2].icon, "eye");

  // Click executes command with payload
  assert.equal(resItems[0].onClick(), "opened");
  assert.equal(invoked.length, 1);
  assert.equal(invoked[0].payload.repoKey, "project/ark");
  assert.equal(invoked[0].payload.hostId, "gpu1");
  assert.equal(invoked[0].payload.path, "/work/ark");

  // Explorer context: .md file matches, dir does not
  const mdEx = menus.explorerMenuContext({ type: "file", path: "docs/README.md", name: "README.md" });
  assert.equal(menus.pluginMenuItems("explorer/context", mdEx.context, mdEx.payload, { registry: reg }).length, 1);
  const dirEx = menus.explorerMenuContext({ type: "dir", path: "docs", name: "docs" });
  assert.equal(menus.pluginMenuItems("explorer/context", dirEx.context, dirEx.payload, { registry: reg }).length, 0);

  // Session, topic, home widget, node/context
  const sess = menus.sessionMenuContext({ id: "s1", platform: "claude", status: "running" });
  assert.equal(menus.pluginMenuItems("session/context", sess.context, sess.payload, { registry: reg }).length, 1);
  const top = menus.topicMenuContext({ topic: { uid: "T-1", title: "Topic" } });
  assert.equal(menus.pluginMenuItems("topic/context", top.context, top.payload, { registry: reg }).length, 1);
  const hw = menus.homeWidgetMenuContext("quota_health", { id: "quota_health" }, "upper");
  assert.equal(menus.pluginMenuItems("home/widget/context", hw.context, hw.payload, { registry: reg }).length, 1);
  assert.equal(menus.pluginUnitMenuItems({ uid: "T-9", type: "task" }, { registry: reg }).length, 1);
  assert.equal(menus.pluginUnitMenuItems({ uid: "N-9", type: "note" }, { registry: reg }).length, 0);

  // pluginTitleActions for editor/title
  const et = menus.editorTitleContext({ kind: "ws", path: "notes/plan.md" }, "g1");
  const btns = menus.pluginTitleActions("editor/title", et.context, et.payload, { registry: reg });
  assert.equal(btns.length, 1);
  assert.equal(btns[0].dataset.command, "demo.inspect");
  assert.equal(btns[0].dataset.menuLocation, "editor/title");
  btns[0].emit("click");
  assert.equal(invoked[invoked.length - 1].payload.path, "notes/plan.md");

  // Unload completely removes all menu items and commands
  scope.dispose();
  assert.equal(menus.pluginMenuItems("resource/context", rCtx, rPayload, { registry: reg }).length, 0);
  assert.equal(menus.pluginTitleActions("editor/title", et.context, et.payload, { registry: reg }).length, 0);
  assert.equal(reg.hasActiveExtensions(), false);
});

test("Git Graph official plugin registers resource/context only for repository/task_space, passes target payload, and cleans up on disable", async () => {
  const { plugin, menus, core, calls } = await loadGitGraphPluginHarness({ shellOn: true, viewDisplayed: true });
  const dev = { id: "host:ws-local", label: "Lab-Workstation", kind: "host", status: { state: "online" } };
  const repoRes = { id: "r1", kind: "repository", label: "ARK Studio", path: "/data/ark", setup_key: "project/ark" };
  const tsRes = { id: "r2", kind: "task_space", label: "Task Worktree", path: "/data/wt", setup_key: "project/wt" };
  const gpuRes = { id: "r3", kind: "gpu", label: "GPU 0" };
  const storageRes = { id: "r4", kind: "storage", label: "/data", path: "/data" };

  // Disabled by default -> no Git Graph menu item
  const rcRepo = menus.resourceMenuContext(dev, repoRes);
  assert.equal(menus.pluginMenuItems("resource/context", rcRepo.context, rcRepo.payload).length, 0);

  // Enable Git Graph plugin
  plugin.registerGitGraphView();
  assert.equal(plugin.isGitGraphViewRegistered(), true);

  // Repository shows "Open in Git Graph"
  const repoMenu = menus.pluginMenuItems("resource/context", rcRepo.context, rcRepo.payload);
  assert.equal(repoMenu.length, 1);
  assert.equal(repoMenu[0].label, "gitgraph.open_in_git_graph");
  assert.equal(repoMenu[0].icon, "git");

  // Task space also shows "Open in Git Graph"
  const rcTs = menus.resourceMenuContext(dev, tsRes);
  assert.equal(menus.pluginMenuItems("resource/context", rcTs.context, rcTs.payload).length, 1);

  // Non-repo resources (GPU, storage, device header) do NOT show Git Graph
  for (const nonRepo of [gpuRes, storageRes, null]) {
    const rc = menus.resourceMenuContext(dev, nonRepo);
    assert.equal(menus.pluginMenuItems("resource/context", rc.context, rc.payload).length, 0);
  }

  // Clicking menu item focuses repo/device & shows workbench Git Graph view
  repoMenu[0].onClick();
  assert.equal(calls.focusRepo.length, 1);
  assert.deepEqual({ ...calls.focusRepo[0] }, { repoKey: "project/ark", path: "/data/ark", hostId: "ws-local" });
  assert.deepEqual(calls.showView.map((x) => ({ ...x })), [{ id: "gitgraph", vis: true }]);
  assert.equal(calls.openFullscreen, 0);

  // Disabling Git Graph completely removes command and menu item with zero residue
  plugin.unregisterGitGraphView();
  assert.equal(plugin.isGitGraphViewRegistered(), false);
  assert.equal(menus.pluginMenuItems("resource/context", rcRepo.context, rcRepo.payload).length, 0);
  assert.equal(core.pluginRegistry.hasActiveExtensions(), false);
  assert.deepEqual({ ...core.pluginRegistry.snapshot() }, {
    commands: 0, menus: 0, keybindings: 0, statusBar: 0,
    slots: 0, navTabs: 0, homeWidgets: 0, views: 0, viewsContainers: 0, configs: 0, scopes: 0,
  });
});

test("Git Graph opens fullscreen fallback when workbench shell is inactive", async () => {
  const { plugin, menus, calls } = await loadGitGraphPluginHarness({ shellOn: false, viewDisplayed: false });
  plugin.registerGitGraphView();
  const rc = menus.resourceMenuContext(
    { id: "ark", label: "ARK Server", kind: "ark", status: { state: "online" } },
    { id: "r1", kind: "repository", label: "Repo", path: "/srv/repo", setup_key: "project/repo" },
  );
  const items = menus.pluginMenuItems("resource/context", rc.context, rc.payload);
  items[0].onClick();
  assert.deepEqual({ ...calls.focusRepo[0] }, { repoKey: "project/repo", path: "/srv/repo", hostId: "" });
  assert.equal(calls.openFullscreen, 1);
  plugin.unregisterGitGraphView();
});

test("Git Graph panel focusRepo auto-selects matching repoKey/path and hostId device copy", async () => {
  const payload = {
    limit: 100,
    repos: [
      {
        name: "Alpha", path: "/work/alpha", root: "/work/alpha",
        resource: "project/alpha", repo_key: "project/alpha",
        host_id: "ws-local", host_label: "Lab-Workstation", is_local: true, ok: true,
        branch: "main", branches: [{ name: "main", tip: "a1", current: true }],
        commits: [{ hash: "a1", short: "a1", parents: [], author: "Ann", date: "2026-01-01T00:00:00Z", subject: "Alpha local", refs: [] }],
      },
      {
        name: "Alpha", path: "C:\\work\\alpha", root: "C:\\work\\alpha",
        resource: "project/alpha", repo_key: "project/alpha",
        host_id: "remote-box", host_label: "Remote-Box", is_local: false, ok: true,
        branch: "dev", branches: [{ name: "dev", tip: "a2", current: true }],
        commits: [{ hash: "a2", short: "a2", parents: [], author: "Bob", date: "2026-01-02T00:00:00Z", subject: "Alpha Remote-Box", refs: [] }],
      },
      {
        name: "Beta", path: "/work/beta", root: "/work/beta",
        resource: "project/beta", repo_key: "project/beta",
        host_id: "ws-local", host_label: "Lab-Workstation", is_local: true, ok: true,
        branch: "main", branches: [{ name: "main", tip: "b1", current: true }],
        commits: [{ hash: "b1", short: "b1", parents: [], author: "Ann", date: "2026-01-01T00:00:00Z", subject: "Beta local", refs: [] }],
      },
    ],
  };

  // Focus before initial load
  const { panel } = await createGitGraphViewPanel(payload);
  await panel.focusRepo({ repoKey: "project/alpha", path: "C:\\work\\alpha", hostId: "remote-box" });
  assert.equal(panel.state.repoKey, "project/alpha");
  assert.equal(panel.state.selectedDevices["project/alpha"], "remote-box::C:\\work\\alpha");
  assert.match(panel.el.text, /Alpha Remote-Box/);
  assert.doesNotMatch(panel.el.text, /Beta local/);

  // Re-focus to Beta by path after already loaded
  await panel.focusRepo({ repoKey: "", path: "/work/beta/", hostId: "ws-local" });
  assert.equal(panel.state.repoKey, "project/beta");
  assert.equal(panel.state.selectedDevices["project/beta"], "ws-local::/work/beta");
  assert.match(panel.el.text, /Beta local/);

  // Pure resolveGitGraphTarget handles unmatched gracefully
  const groups = gm.unifyRepoGroups(gm.normalizeGitGraph(payload));
  assert.equal(gm.resolveGitGraphTarget(groups, { repoKey: "project/missing", path: "/none" }), null);
});

test("host exports, surface wiring, sw.js manifest, and context menu z-index/clamping invariants", async () => {
  const [hostSrc, resSrc, sessMenuSrc, sessWsSrc, edSrc, topicExSrc, topicMenuSrc, hwChromeSrc, swSrc, cssSrc, ctxMenuSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/plugin-host.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/resources-view.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/session-menu.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/session-workspace.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/views/editor.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/topic-explorer.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/topic-menu.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/home-widget-board-chrome.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/context-menu.js", import.meta.url), "utf8"),
  ]);

  assert.match(hostSrc, /export\s*\{[^}]*pluginMenuItems[^}]*pluginTitleActions/);
  assert.match(resSrc, /pluginMenuItems\("resource\/context"/);
  assert.match(sessMenuSrc, /"session\/context"/);
  assert.match(sessWsSrc, /appendSessionPluginMenuItems/);
  assert.match(edSrc, /"explorer\/context"/);
  assert.match(edSrc, /pluginTitleActions\("editor\/title"/);
  assert.match(topicExSrc, /"topic\/context"/);
  assert.match(topicMenuSrc, /"topic\/context"/);
  assert.match(hwChromeSrc, /"home\/widget\/context"/);
  assert.match(swSrc, /CACHE_VERSION\s*=\s*"ark-shell-v\d+"/);
  assert.ok(swSrc.includes('"./js/plugin-menus.js"'), "sw.js must precache plugin-menus.js");

  // Layout/z-index safety: .graph-menu sits strictly above .resources-details and clamps to viewport.
  const menuZ = Number(cssSrc.match(/\.graph-menu\{[^}]*z-index:(\d+)/)?.[1] || 0);
  const detailsZ = Number(cssSrc.match(/\.resources-details\{[^}]*z-index:(\d+)/)?.[1] || 0);
  assert.ok(menuZ >= 4000 && menuZ > detailsZ, `graph-menu z-index (${menuZ}) must exceed resources-details (${detailsZ})`);
  assert.match(ctxMenuSrc, /rect\.bottom\s*>\s*window\.innerHeight/);
  assert.match(ctxMenuSrc, /rect\.right\s*>\s*window\.innerWidth/);
});
