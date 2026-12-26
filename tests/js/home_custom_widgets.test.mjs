// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/home_custom_widgets.test.mjs
// T-1008: Unified dynamic Home widget registration API + third-party plugin
// `contributes.homeWidgets` manifest validation, bundle compilation, Cordis
// scope reversibility, dormant layout persistence, and project/global board mounting.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import zlib from "node:zlib";

// ------------------------------------------------------------------ fake DOM
class FakeNode {
  constructor() { this.childNodes = []; this.parentNode = null; }
  get parentElement() { return this.parentNode instanceof FakeElement ? this.parentNode : null; }
  get children() { return this.childNodes.filter((c) => c instanceof FakeElement); }
  get firstElementChild() { return this.children[0] || null; }
  get isConnected() {
    let cur = this;
    while (cur) { if (cur === docBody || cur === docEl) return true; cur = cur.parentNode; }
    return false;
  }
  appendChild(child) {
    if (!child) return child;
    if (child instanceof FakeFragment) { for (const c of [...child.childNodes]) this.appendChild(c); return child; }
    if (child.parentNode) child.parentNode.removeChild(child);
    child.parentNode = this;
    this.childNodes.push(child);
    return child;
  }
  insertBefore(child, ref) {
    if (!ref) return this.appendChild(child);
    if (child.parentNode) child.parentNode.removeChild(child);
    const idx = this.childNodes.indexOf(ref);
    if (idx < 0) return this.appendChild(child);
    child.parentNode = this;
    this.childNodes.splice(idx, 0, child);
    return child;
  }
  removeChild(child) {
    const idx = this.childNodes.indexOf(child);
    if (idx >= 0) { this.childNodes.splice(idx, 1); child.parentNode = null; }
    return child;
  }
  replaceChildren(...nodes) {
    for (const c of [...this.childNodes]) this.removeChild(c);
    for (const n of nodes) if (n) this.appendChild(n);
  }
  append(...nodes) { for (const n of nodes) if (n) this.appendChild(n); }
  remove() { this.parentNode?.removeChild?.(this); }
}

class FakeText extends FakeNode { constructor(text) { super(); this.textContent = String(text); } }
class FakeFragment extends FakeNode {}

class FakeClassList {
  constructor(el) { this.el = el; this.set = new Set(); }
  add(...names) { for (const n of names) for (const p of String(n).split(/\s+/).filter(Boolean)) this.set.add(p); }
  remove(...names) { for (const n of names) for (const p of String(n).split(/\s+/).filter(Boolean)) this.set.delete(p); }
  toggle(name, force) {
    const on = force === undefined ? !this.set.has(name) : Boolean(force);
    if (on) this.set.add(name); else this.set.delete(name);
    return on;
  }
  contains(name) { return this.set.has(name); }
  toString() { return [...this.set].join(" "); }
}

class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag).toUpperCase();
    this.attrs = new Map();
    this.dataset = {};
    this.classList = new FakeClassList(this);
    this.style = {
      setProperty(k, v) { this[k] = String(v); },
      removeProperty(k) { delete this[k]; },
    };
    this.listeners = new Map();
    this.hidden = false;
    this.disabled = false;
  }
  get className() { return this.classList.toString(); }
  set className(v) { this.classList.set = new Set(String(v || "").split(/\s+/).filter(Boolean)); }
  set textContent(v) { this.replaceChildren(new FakeText(v)); }
  get textContent() { return this.childNodes.map((c) => c.textContent || "").join(""); }
  setAttribute(k, v) {
    this.attrs.set(k, String(v));
    if (k === "class") this.className = v;
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
      this.dataset[camel] = String(v);
    }
  }
  getAttribute(k) { return this.attrs.has(k) ? this.attrs.get(k) : null; }
  removeAttribute(k) { this.attrs.delete(k); }
  addEventListener(type, fn) { if (!this.listeners.has(type)) this.listeners.set(type, new Set()); this.listeners.get(type).add(fn); }
  removeEventListener(type, fn) { this.listeners.get(type)?.delete(fn); }
  dispatchEvent(ev) { for (const fn of [...(this.listeners.get(ev.type) || [])]) fn(ev); }
  click() { if (!this.disabled) { this.onclick?.({ stopPropagation() {}, preventDefault() {}, currentTarget: this }); } }
  getBoundingClientRect() { return { left: 0, top: 0, width: 1200, height: 200, right: 1200, bottom: 200 }; }
  matches(sel) {
    const attrM = /^\[data-([a-z0-9-]+)(?:="([^"]*)")?\]$/.exec(sel);
    if (attrM) {
      const camel = attrM[1].replace(/-([a-z])/g, (_, c) => c.toUpperCase());
      return attrM[2] === undefined ? camel in this.dataset : this.dataset[camel] === attrM[2];
    }
    if (sel.startsWith(".")) return this.classList.contains(sel.slice(1));
    return this.tagName === sel.toUpperCase();
  }
  closest(sel) {
    for (const part of sel.split(",").map((s) => s.trim())) {
      let cur = this;
      while (cur instanceof FakeElement) { if (cur.matches(part)) return cur; cur = cur.parentElement; }
    }
    return null;
  }
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
  querySelectorAll(sel) {
    const out = [];
    const walk = (n) => { for (const c of n.children) { if (c.matches(sel)) out.push(c); walk(c); } };
    walk(this);
    return out;
  }
}

const docEl = new FakeElement("html");
const docBody = new FakeElement("body");
docEl.appendChild(docBody);
const winListeners = new Map();
globalThis.window = {
  innerWidth: 1280,
  addEventListener(type, fn) { if (!winListeners.has(type)) winListeners.set(type, new Set()); winListeners.get(type).add(fn); },
  removeEventListener(type, fn) { winListeners.get(type)?.delete(fn); },
  dispatchEvent(ev) { for (const fn of [...(winListeners.get(ev.type) || [])]) fn(ev); },
  matchMedia: () => ({ matches: false }),
};
globalThis.document = {
  baseURI: "http://127.0.0.1:8890/",
  documentElement: docEl,
  head: new FakeElement("head"),
  body: docBody,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (t) => new FakeText(t),
  createDocumentFragment: () => new FakeFragment(),
  getElementById: () => null,
  querySelector: () => null,
  addEventListener() {},
  removeEventListener() {},
};
globalThis.getComputedStyle = () => ({ getPropertyValue: () => "", columnGap: "12px", gap: "12px" });
globalThis.Node = FakeNode;
globalThis.Element = FakeElement;
globalThis.HTMLElement = FakeElement;
globalThis.CustomEvent = class CustomEvent { constructor(type, opts = {}) { this.type = type; this.detail = opts.detail; } };
globalThis.location = { href: "http://127.0.0.1:8890/", origin: "http://127.0.0.1:8890", search: "", hash: "" };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };

// ------------------------------------------------------------------ imports
const model = await import("../../ark_studio/web/js/home-layout-model.js");
const reg = await import("../../ark_studio/web/js/home-widget-registry.js");
const { createHomeWidgetBoard } = await import("../../ark_studio/web/js/home-widget-board.js");
const { registerPluginHomeWidgets, pluginHomeWidgetId } = await import("../../ark_studio/web/js/plugin-home-widgets.js");
const { createPluginRegistry } = await import("../../ark_studio/web/js/plugin-core.js");

const vp = await import("../../ark_studio/web/js/view-plugins.js");
const pb = await import("../../ark_studio/web/js/plugin-bundle.js");

// Minimal stored-only zip builder for testing plugin-bundle.js secondary entries.
function buildZip(entries) {
  const chunks = [], central = [];
  let offset = 0;
  for (const [name, content] of Object.entries(entries)) {
    const nb = Buffer.from(name, "utf8");
    const db = Buffer.from(content, "utf8");
    const lh = Buffer.alloc(30 + nb.length);
    lh.writeUInt32LE(0x04034b50, 0);
    lh.writeUInt16LE(20, 4);
    lh.writeUInt32LE(db.length, 18);
    lh.writeUInt32LE(db.length, 22);
    lh.writeUInt16LE(nb.length, 26);
    nb.copy(lh, 30);
    chunks.push(lh, db);

    const ch = Buffer.alloc(46 + nb.length);
    ch.writeUInt32LE(0x02014b50, 0);
    ch.writeUInt16LE(20, 4); ch.writeUInt16LE(20, 6);
    ch.writeUInt32LE(db.length, 20); ch.writeUInt32LE(db.length, 24);
    ch.writeUInt16LE(nb.length, 28); ch.writeUInt32LE(offset, 42);
    nb.copy(ch, 46);
    central.push(ch);
    offset += lh.length + db.length;
  }
  const cBuf = Buffer.concat(central);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(central.length, 8);
  eocd.writeUInt16LE(central.length, 10);
  eocd.writeUInt32LE(cBuf.length, 12);
  eocd.writeUInt32LE(offset, 16);
  return new Uint8Array(Buffer.concat([...chunks, cBuf, eocd]));
}

test("dynamic Home widget registry: register/unregister, scope filtering, preset stability & dormant persistence", () => {
  model.clearCustomHomeWidgets();
  try {
    // Reserved built-in id and invalid ids are rejected.
    assert.throws(() => reg.registerHomeWidget({ id: "hero", title: "Hijack" }));
    assert.throws(() => reg.registerHomeWidget({ id: "Bad_ID", title: "Bad" }));

    // Saved layout with a dormant plugin widget (before plugin loads) preserves it across normalize + homeLayoutEntry.
    const savedBeforeLoad = {
      v: 2,
      widgets: [
        { id: "hero", x: 0, y: 0, w: 7, h: 4, hidden: false },
        { id: "plugin:ops-radar:deploy_status", x: 7, y: 0, w: 5, h: 4, hidden: false },
        { id: "feed", x: 0, y: 4, w: 12, h: 6, hidden: false },
      ],
      feed: { simple: "reading", full: "lines" },
      preset: "custom",
    };
    const dormantNorm = model.normalizeHomeLayout(savedBeforeLoad);
    const dormantEntry = dormantNorm.widgets.find((w) => w.id === "plugin:ops-radar:deploy_status");
    assert.deepEqual(dormantEntry, { id: "plugin:ops-radar:deploy_status", x: 7, y: 0, w: 5, h: 4, hidden: false });
    const serializedDormant = model.homeLayoutEntry(dormantNorm);
    assert.ok(serializedDormant.widgets.some((w) => w.id === "plugin:ops-radar:deploy_status"));

    // Register plugin widget: stays hidden by default so default layout/presets are undisturbed.
    const dispose = reg.registerHomeWidget({
      id: "plugin:ops-radar:deploy_status",
      pluginId: "ops-radar",
      pluginName: "Ops Radar",
      titles: { en: "Deploy Status", zh: "部署状态" },
      icon: "layers",
      defaultW: 6, defaultH: 4, minW: 3, maxW: 12, minH: 2, maxH: 8,
      minPxWidth: 240, heightMode: "scroll", scopes: ["project", "global"],
    });
    assert.equal(model.homeLayoutIsDefault(model.defaultHomeLayout()), true);
    assert.equal(model.activePreset(model.defaultHomeLayout()), "original");
    assert.equal(reg.isHomeWidgetInScope("plugin:ops-radar:deploy_status", "project"), true);
    assert.equal(reg.isHomeWidgetInScope("plugin:ops-radar:deploy_status", "global"), true);

    // Re-normalizing saved layout attaches live definition at the exact saved slot.
    const hydrated = model.normalizeHomeLayout(savedBeforeLoad);
    const liveW = hydrated.widgets.find((w) => w.id === "plugin:ops-radar:deploy_status");
    assert.equal(liveW.x, 7);
    assert.equal(liveW.w, 5);
    assert.equal(liveW.hidden, false);

    // Adding & resizing custom widget produces persistable homeLayoutEntry.
    const added = model.addHomeWidget(model.defaultHomeLayout(), "plugin:ops-radar:deploy_status", { x: 0, y: 0, w: 6, h: 4 });
    assert.equal(model.isWidgetVisible(added, "plugin:ops-radar:deploy_status"), true);
    const resized = model.resizeHomeWidget(added, "plugin:ops-radar:deploy_status", 8, 5);
    assert.equal(resized.widgets.find((w) => w.id === "plugin:ops-radar:deploy_status").w, 8);
    assert.equal(model.homeLayoutEntry(resized).widgets.some((w) => w.id === "plugin:ops-radar:deploy_status"), true);

    // Unregistering cleans up custom catalog cleanly.
    dispose();
    assert.equal(reg.homeLayoutWidget("plugin:ops-radar:deploy_status"), null);
  } finally {
    model.clearCustomHomeWidgets();
  }
});

test("manifest validation, zip secondary entry bundling, and Cordis scope for contributes.homeWidgets", async () => {
  const manifest = {
    manifest_version: 2,
    id: "ops-radar",
    name: "Ops Radar",
    version: "1.0.0",
    icon: "layers",
    location: "right",
    titles: { en: "Ops Radar", zh: "运维雷达" },
    entry: "index.html",
    permissions: ["project:read"],
    contributes: {
      homeWidgets: [
        {
          id: "deploy_status",
          titles: { en: "Deploy Status", zh: "部署状态" },
          icon: "layers",
          entry: "widgets/deploy.html",
          defaultW: 6, defaultH: 4, minW: 3, maxW: 12, minH: 2, maxH: 8,
          minPxWidth: 240, heightMode: "scroll", scopes: ["project", "global", "project"],
        },
        {
          id: "compact_note",
          title: "Compact Note",
          minW: 5, maxW: 8,
        },
      ],
    },
  };
  const checked = vp.validateManifest(manifest);
  assert.equal(checked.ok, true, JSON.stringify(checked.errors));
  assert.equal(checked.manifest.contributes.homeWidgets.length, 2);
  assert.deepEqual(checked.manifest.contributes.homeWidgets[0].scopes, ["project", "global"]);
  assert.equal(checked.manifest.contributes.homeWidgets[1].defaultW, 5);
  assert.deepEqual(checked.manifest.contributes.homeWidgets[1].scopes, ["project"]);

  // Reject invalid contributes.homeWidgets entries (parity with Go manifest_home_widgets.go).
  for (const badWidget of [
    { id: "BadID", title: "X" },
    { id: "missing_title" },
    { id: "w1", title: "X", entry: "../escape.html" },
    { id: "w1", title: "X", minW: 8, maxW: 4 },
    { id: "w1", title: "X", minW: 4, maxW: 6, defaultW: 2 },
    { id: "w1", title: "X", minPxWidth: 80 },
    { id: "w1", title: "X", heightMode: "stretch" },
    { id: "w1", title: "X", scopes: ["project", "admin"] },
    { id: "w1", title: "X", scopes: [] },
  ]) {
    const res = vp.validateManifest({ ...manifest, contributes: { homeWidgets: [badWidget] } });
    assert.equal(res.ok, false, `expected rejection for ${JSON.stringify(badWidget)}`);
  }

  // Zip bundle compiles secondary widget entry file into `entries`.
  const zipBytes = buildZip({
    "manifest.json": JSON.stringify(manifest),
    "index.html": "<!doctype html><html><body>main</body></html>",
    "widgets/deploy.html": "<!doctype html><html><body>deploy-widget</body></html>",
  });
  const parsed = await pb.parseZipBundle(zipBytes, (b) => Promise.resolve(zlib.inflateRawSync(b)));
  assert.match(parsed.entries["widgets/deploy.html"], /deploy-widget/);

  // Cordis PluginScope registers & disposes homeWidgets with zero residue.
  const core = createPluginRegistry();
  const scope = core.createScope("ops-radar");
  scope.registerContributions(checked.manifest);
  assert.equal(core.getHomeWidgets().length, 2);
  assert.equal(core.snapshot().homeWidgets, 2);
  scope.dispose();
  assert.equal(core.getHomeWidgets().length, 0);
  assert.equal(core.snapshot().homeWidgets, 0);
  assert.equal(core.hasActiveExtensions(), false);
});

test("plugin-home-widgets mounts sandboxed iframe on project & global boards and cleans up on dispose", async () => {
  model.clearCustomHomeWidgets();
  const core = createPluginRegistry();
  const scope = core.createScope("ops-radar");
  let mountedCount = 0;
  let unmountedCount = 0;
  const seenExtraStates = [];
  const item = {
    manifest: {
      id: "ops-radar",
      name: "Ops Radar",
      icon: "layers",
      contributes: {
        homeWidgets: [
          { id: "deploy_status", titles: { en: "Deploy Status", zh: "部署状态" }, entry: "widgets/deploy.html", defaultW: 6, defaultH: 4, minW: 3, maxW: 12, minH: 2, maxH: 8, minPxWidth: 220, heightMode: "scroll", scopes: ["project", "global"] },
          { id: "project_only", title: "Project Only", defaultW: 4, defaultH: 3, minW: 2, maxW: 12, minH: 2, maxH: 8, minPxWidth: 200, heightMode: "flow", scopes: ["project"] },
        ],
      },
    },
    html: "<html>main</html>",
    entries: { "widgets/deploy.html": "<html>deploy</html>" },
  };

  try {
    const ids = registerPluginHomeWidgets(item, scope, {
      resolvePluginEntryHtml: (it, path) => it.entries?.[path] || it.html,
      mountPluginFrame: (host, _it, opts) => {
        mountedCount += 1;
        seenExtraStates.push(opts.extraState);
        const frame = document.createElement("iframe");
        frame.className = "plugin-frame";
        host.appendChild(frame);
        return { frame, unmount() { unmountedCount += 1; frame.remove(); } };
      },
      safely: (fn) => fn(),
    });
    assert.deepEqual(ids, [pluginHomeWidgetId("ops-radar", "deploy_status"), pluginHomeWidgetId("ops-radar", "project_only")]);

    // Global board (boardScope="global") exposes only scopes:["global"] widgets in Library.
    const globalBoard = createHomeWidgetBoard({}, model.defaultHomeLayout(), {
      supportedWidgets: ["hero", "feed"],
      boardScope: "global",
      buildWidget: (id) => (["hero", "feed"].includes(id) ? document.createElement("div") : null),
      saveLayout: async (l) => l,
      debounceMs: 10,
    });
    docBody.appendChild(globalBoard.element);
    globalBoard.setEditing(true);
    globalBoard.setLibraryOpen(true);
    assert.ok(globalBoard.element.querySelector('[data-home-widget-library-item="plugin:ops-radar:deploy_status"]'));
    assert.equal(globalBoard.element.querySelector('[data-home-widget-library-item="plugin:ops-radar:project_only"]'), null);

    // Adding the plugin widget from the board mounts its sandboxed iframe with scope="global".
    globalBoard.addWidget("plugin:ops-radar:deploy_status");
    assert.equal(mountedCount, 1);
    assert.equal(seenExtraStates[0].homeWidget.scope, "global");
    assert.ok(globalBoard.element.querySelector('[data-home-widget="plugin:ops-radar:deploy_status"]'));

    // Disposing plugin scope cleanly unmounts the iframe and removes the tile without exiting edit mode.
    scope.dispose();
    assert.equal(unmountedCount, 1);
    assert.equal(globalBoard.isEditing(), true);
    assert.equal(globalBoard.element.querySelector('[data-home-widget="plugin:ops-radar:deploy_status"]'), null);
    globalBoard.destroy();
    globalBoard.element.remove();
  } finally {
    scope.dispose();
    model.clearCustomHomeWidgets();
  }
});

test("sw.js caches new home-widget-registry.js and plugin-home-widgets.js modules", async () => {
  const sw = await readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  assert.ok(sw.includes('"./js/home-widget-registry.js"'));
  assert.ok(sw.includes('"./js/plugin-home-widgets.js"'));
});
