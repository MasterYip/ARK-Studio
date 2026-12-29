// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/plugin_platform_t0354_fixes.test.mjs
// Regression tests for T-0354 code review fixes:
//   [P1 #1] ark-plugin-escape spoofing, typingTarget/isTrusted/isComposing, background iframe gating,
//           split workspace focus + activeElement + listener cleanup on destroy()
//   [P1 #2] ui.split.close cross-plugin authorization isolation
//   [P1 #3] Multi-entry ZIP cumulative size cap + path traversal (`..`, leading `/` or `\`) + Unix symlink rejection
//   [P1 #4] Command args unit redaction (zero-permission vs selection:read / graph:read) + DataCloneError resilience
//   [P1 #5] cleanupPluginSlots leak prevention across inspector, overview, and app (including aborted route loads)
//   [P1 #6] { replace: true } navigation so disabling a plugin on #/plugin/<id> doesn't trap browser Back
//   [P1 #7] Lazy command auto-activation timeout, load-error recovery, and host + iframe queue bounds
//   [P2 #1] ./-prefixed secondary entry lookup normalization
//   [P2 #2] Go/JS manifest integer type parity, PLUGIN_SLOT_RE parity, safe parseHash decoding
//   [P2 #3] loadUserPlugins sequence guard, bg host teardown on visible mount, slot height [28,800] clamp,
//           contributed views { forget: true } cleanup on uninstall
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { readFile, readdir } from "node:fs/promises";
import path from "node:path";
import { test } from "node:test";
import vm from "node:vm";
import zlib from "node:zlib";

const PURE = ["workbench-model.js", "plugin-api.js", "view-plugins.js", "plugin-bundle.js", "plugin-core.js", "split-layout-model.js"];
const pureCache = new Map();
async function loadPure(name) {
  if (pureCache.has(name)) return pureCache.get(name);
  if (!PURE.includes(name)) throw new Error(`${name} is not a pure module`);
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  pureCache.set(name, mod);
  await mod.link((specifier) => loadPure(specifier.replace(/^\.\//, "")));
  return mod;
}
async function pureNs(name) {
  const mod = await loadPure(name);
  if (mod.status !== "evaluated") await mod.evaluate();
  return mod.namespace;
}

const wm = await pureNs("workbench-model.js");
const vp = await pureNs("view-plugins.js");
const pb = await pureNs("plugin-bundle.js");
const plain = (v) => JSON.parse(JSON.stringify(v));

// ------------------------------------------------------------------ ZIP helper
function buildZip(entries, { deflate = true } = {}) {
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const item of entries) {
    const [rawName, text, opts = {}] = item;
    const name = Buffer.from(rawName);
    const data = Buffer.isBuffer(text) ? text : Buffer.from(text);
    const body = deflate ? zlib.deflateRawSync(data) : data;
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(deflate ? 8 : 0, 8);
    local.writeUInt32LE(body.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(name.length, 26);

    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(0x031e, 4); // Unix
    central.writeUInt16LE(20, 6);
    central.writeUInt16LE(deflate ? 8 : 0, 10);
    central.writeUInt32LE(body.length, 20);
    central.writeUInt32LE(data.length, 24);
    central.writeUInt16LE(name.length, 28);
    central.writeUInt32LE((opts.extAttr ?? 0) >>> 0, 38);
    central.writeUInt32LE(offset, 42);
    locals.push(local, name, body);
    centrals.push(central, name);
    offset += 30 + name.length + body.length;
  }
  const dir = Buffer.concat(centrals);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(entries.length, 8);
  end.writeUInt16LE(entries.length, 10);
  end.writeUInt32LE(dir.length, 12);
  end.writeUInt32LE(offset, 16);
  return new Uint8Array(Buffer.concat([...locals, dir, end]));
}
const inflate = async (bytes) => new Uint8Array(zlib.inflateRawSync(Buffer.from(bytes)));

// ------------------------------------------------------------------ Mini DOM
function createMiniDom() {
  class FakeEventTarget {
    constructor() { this._listeners = new Map(); }
    addEventListener(type, fn) {
      if (!this._listeners.has(type)) this._listeners.set(type, new Set());
      this._listeners.get(type).add(fn);
    }
    removeEventListener(type, fn) {
      this._listeners.get(type)?.delete(fn);
    }
    dispatchEvent(event) {
      const list = [...(this._listeners.get(event.type) || [])];
      for (const fn of list) fn(event);
      return !event.defaultPrevented;
    }
    listenerCount(type) {
      return this._listeners.get(type)?.size || 0;
    }
  }

  class FakeClassList {
    constructor(el) { this.el = el; this.set = new Set(); }
    add(...cls) { for (const c of cls) for (const p of String(c || "").split(/\s+/).filter(Boolean)) this.set.add(p); this._sync(); }
    remove(...cls) { for (const c of cls) this.set.delete(c); this._sync(); }
    toggle(c, force) { const on = force === undefined ? !this.set.has(c) : Boolean(force); if (on) this.set.add(c); else this.set.delete(c); this._sync(); return on; }
    contains(c) { return this.set.has(c); }
    _sync() { this.el.attrs.class = [...this.set].join(" "); }
  }

  class FakeNode extends FakeEventTarget {
    constructor() { super(); this.childNodes = []; this.parentNode = null; }
    get isConnected() {
      let cur = this;
      while (cur) { if (cur === doc.body || cur === doc.documentElement) return true; cur = cur.parentNode; }
      return false;
    }
    contains(other) {
      let cur = other;
      while (cur) { if (cur === this) return true; cur = cur.parentNode; }
      return false;
    }
    appendChild(child) {
      if (!child) return child;
      child.parentNode?.removeChild(child);
      child.parentNode = this;
      this.childNodes.push(child);
      return child;
    }
    removeChild(child) {
      this.childNodes = this.childNodes.filter((c) => c !== child);
      child.parentNode = null;
      return child;
    }
    remove() { this.parentNode?.removeChild(this); }
    append(...items) {
      for (const item of items) {
        if (item == null || item === false) continue;
        this.appendChild(item instanceof FakeNode ? item : new FakeText(String(item)));
      }
    }
    replaceChildren(...items) {
      for (const c of this.childNodes) c.parentNode = null;
      this.childNodes = [];
      this.append(...items);
    }
    get firstChild() { return this.childNodes[0] || null; }
    get textContent() { return this.childNodes.map((c) => c.textContent).join(""); }
    set textContent(v) { this.replaceChildren(v === "" ? null : new FakeText(String(v))); }
  }

  class FakeText extends FakeNode {
    constructor(t) { super(); this.text = String(t); }
    get textContent() { return this.text; }
    set textContent(v) { this.text = String(v); }
  }

  class FakeElement extends FakeNode {
    constructor(tag) {
      super();
      this.tagName = String(tag).toUpperCase();
      this.nodeType = 1;
      this.attrs = {};
      this.dataset = {};
      this.style = { setProperty() {}, getPropertyValue() { return ""; } };
      this.classList = new FakeClassList(this);
      this.hidden = false;
      this.tabIndex = 0;
      this.focused = false;
      this.focusCalls = [];
      if (this.tagName === "IFRAME") {
        this.posted = [];
        this.contentWindow = {
          postMessage: (msg, origin) => {
            if (this._throwOnPost) throw new Error("DataCloneError");
            this.posted.push({ msg, origin });
          },
        };
      }
    }
    set className(v) { this.classList.set.clear(); this.classList.add(v); }
    get className() { return [...this.classList.set].join(" "); }
    setAttribute(k, v) {
      if (k === "class") { this.className = v; return; }
      if (k === "tabindex") this.tabIndex = Number(v);
      this.attrs[k] = String(v);
    }
    getAttribute(k) { return this.attrs[k] ?? null; }
    focus(opts) {
      this.focused = true;
      this.focusCalls.push(opts || {});
      doc.activeElement = this;
    }
    matches(selector) {
      for (const part of selector.split(",").map((s) => s.trim())) {
        if (part.startsWith(".") && this.classList.contains(part.slice(1))) return true;
        if (part.toUpperCase() === this.tagName) return true;
      }
      return false;
    }
    querySelectorAll(selector) {
      const out = [];
      const walk = (node) => {
        for (const child of node.childNodes) {
          if (child instanceof FakeElement) {
            if (child.matches(selector)) out.push(child);
            walk(child);
          }
        }
      };
      walk(this);
      return out;
    }
    querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  }

  class FakeCustomEvent {
    constructor(type, init = {}) {
      this.type = type;
      this.detail = init.detail;
      this.defaultPrevented = false;
    }
    preventDefault() { this.defaultPrevented = true; }
  }

  const win = new FakeEventTarget();
  const doc = new FakeEventTarget();
  doc.documentElement = new FakeElement("html");
  doc.body = new FakeElement("body");
  doc.documentElement.appendChild(doc.body);
  doc.activeElement = doc.body;
  doc.createElement = (tag) => new FakeElement(tag);
  doc.createTextNode = (text) => new FakeText(text);
  doc.getElementById = (id) => {
    const walk = (n) => {
      for (const c of n.childNodes) {
        if (c instanceof FakeElement) {
          if (c.attrs.id === id) return c;
          const found = walk(c);
          if (found) return found;
        }
      }
      return null;
    };
    return walk(doc.documentElement);
  };
  doc.querySelectorAll = (sel) => doc.documentElement.querySelectorAll(sel);
  doc.querySelector = (sel) => doc.documentElement.querySelector(sel);

  win.document = doc;
  win.CustomEvent = FakeCustomEvent;
  return { win, doc, FakeNode, FakeElement, FakeText, FakeCustomEvent };
}

// =========================================================================
// [P1 #1a] plugin-frame.html SDK: Escape gating + queuedCommands cap ([P1 #7])
// =========================================================================
test("[P1 #1 & #7] plugin-frame.html SDK gates Escape on isTrusted/isComposing/typingTarget and caps queuedCommands at 20", async () => {
  const html = await readFile(new URL("../../ark_studio/web/plugin-frame.html", import.meta.url), "utf8");
  const start = html.indexOf("function sdk(init)");
  const end = html.indexOf("// Theme variables plugins may use");
  assert.ok(start > 0 && end > start, "extracted sdk(init) function from plugin-frame.html");
  const sdkSrc = html.slice(start, end);

  const posted = [];
  const docListeners = new Map();
  const winListeners = new Map();
  const fakeParent = { postMessage: (msg) => posted.push(msg) };
  const sandbox = {
    console,
    URL: { createObjectURL: () => "blob:fake" },
    window: {
      parent: fakeParent,
      addEventListener(type, fn) { (winListeners.get(type) || winListeners.set(type, []).get(type)).push(fn); },
    },
    document: {
      readyState: "complete",
      documentElement: {
        attrs: {},
        style: { setProperty() {} },
        setAttribute(k, v) { this.attrs[k] = v; },
      },
      body: {},
      getElementById: () => ({}),
      addEventListener(type, fn) { (docListeners.get(type) || docListeners.set(type, []).get(type)).push(fn); },
    },
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(`(${sdkSrc})({ channel: "ch-test", manifest: { id: "demo" }, state: {}, granted: [] });`, sandbox);

  const keydownHandlers = docListeners.get("keydown") || [];
  assert.equal(keydownHandlers.length, 1);
  const fireKey = (ev) => { for (const fn of keydownHandlers) fn(ev); };

  const escapeCount = () => posted.filter((m) => m.type === "ark-plugin-escape").length;
  assert.equal(escapeCount(), 0);

  // Spoofed/untrusted synthetic Escape -> ignored
  fireKey({ key: "Escape", isTrusted: false, defaultPrevented: false, isComposing: false, target: { tagName: "DIV" } });
  assert.equal(escapeCount(), 0, "untrusted Escape must not post ark-plugin-escape");

  // IME composing Escape -> ignored
  fireKey({ key: "Escape", isTrusted: true, defaultPrevented: false, isComposing: true, target: { tagName: "DIV" } });
  assert.equal(escapeCount(), 0, "composing Escape must not post ark-plugin-escape");

  // defaultPrevented Escape -> ignored
  fireKey({ key: "Escape", isTrusted: true, defaultPrevented: true, isComposing: false, target: { tagName: "DIV" } });
  assert.equal(escapeCount(), 0, "prevented Escape must not post ark-plugin-escape");

  // Typing targets: INPUT, TEXTAREA, SELECT, contentEditable -> ignored
  for (const target of [
    { tagName: "INPUT" },
    { tagName: "TEXTAREA" },
    { tagName: "SELECT" },
    { tagName: "DIV", isContentEditable: true },
  ]) {
    fireKey({ key: "Escape", isTrusted: true, defaultPrevented: false, isComposing: false, target });
  }
  assert.equal(escapeCount(), 0, "Escape inside typing targets must not post ark-plugin-escape");

  // Trusted non-composing Escape on a normal element -> forwarded with channel
  fireKey({ key: "Escape", isTrusted: true, defaultPrevented: false, isComposing: false, target: { tagName: "DIV" } });
  assert.equal(escapeCount(), 1, "trusted Escape on non-typing target posts ark-plugin-escape");
  assert.equal(posted.find((m) => m.type === "ark-plugin-escape").channel, "ch-test");

  // [P1 #7] queuedCommands cap per command id (max 20)
  const msgHandlers = winListeners.get("message") || [];
  assert.equal(msgHandlers.length, 1);
  for (let i = 1; i <= 30; i += 1) {
    msgHandlers[0]({ source: fakeParent, data: { channel: "ch-test", type: "ark-plugin-command", id: "cmd.flood", args: [i] } });
  }
  const received = [];
  sandbox.window.ark.commands.register("cmd.flood", "Flood", (n) => received.push(n));
  assert.equal(received.length, 20, "queuedCommands must cap at 20 per command id");
  assert.deepEqual(received, Array.from({ length: 20 }, (_, i) => i + 11), "keeps latest 20 commands (drops oldest)");
});

// =========================================================================
// [P1 #1b & #2] split-layout-ui.js: Escape ownership, focus, listener cleanup,
//               and ui.split.close cross-plugin authorization isolation
// =========================================================================
test("[P1 #1 & #2] split-layout-ui enforces Escape focus/ownership, cleans up custom iframe listeners on destroy(), and isolates closeSplitWorkspace by pluginId", async () => {
  const { win, doc, FakeNode, FakeElement, FakeText, FakeCustomEvent } = createMiniDom();
  const overlayRoot = doc.createElement("div");
  overlayRoot.setAttribute("id", "overlay-root");
  doc.body.appendChild(overlayRoot);

  const ctx = vm.createContext({
    window: win,
    document: doc,
    Node: FakeNode,
    Element: FakeElement,
    Text: FakeText,
    CustomEvent: FakeCustomEvent,
    localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    setTimeout,
    clearTimeout,
    console,
  });

  const STUBS = {
    "./dom.js": `
      export function h(tag, attrs, ...children) {
        const el = document.createElement(tag);
        if (attrs) {
          for (const [k, v] of Object.entries(attrs)) {
            if (v === undefined || v === null || v === false) continue;
            if (k === "dataset") Object.assign(el.dataset, v);
            else if (k === "style") Object.assign(el.style, v);
            else if (k === "hidden") el.hidden = Boolean(v);
            else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
            else el.setAttribute(k, v);
          }
        }
        for (const c of children.flat(Infinity)) {
          if (c == null || c === false) continue;
          el.appendChild(c instanceof Node ? c : document.createTextNode(String(c)));
        }
        return el;
      }
      export function clear(el) { el.replaceChildren(); }
      export const richText = (s) => h("div", null, s);
      export const adoptIntoPage = (x) => x;
      export const typeColor = () => "";
      export const statusColor = () => "";
      export const fmtDate = (x) => String(x || "");
      export const isImageUrl = () => false;
    `,
    "./i18n.js": "export const t = (k) => k; export const typeLabel = (x) => x; export const statusLabel = (x) => x; export const impLabel = (x) => x;",
    "./icons.js": "export const icon = () => null;",
    "./api.js": "export const api = { unit: async () => ({}) }; export const mediaUrl = (m) => m?.url || ''; export const authenticatedUrl = (u) => u;",
    "./image-viewer.js": "export const openImageLightbox = () => {}; export const openMediaLightbox = () => {};",
    "./editor-media.js": "export const mediaPreviewable = () => false; export const mediaSource = () => ({});",
    "./node-model.js": "export const mediaKinds = () => ({});",
    "./comments.js": "export const commentsSection = () => document.createElement('div');",
    "./needs-ui.js": "export const reviewPanel = () => null; export const acceptUnit = () => {}; export const sendBackUnit = () => {};",
    "./review-model.js": "export const canDecideReview = () => false; export const reviewAcceptLabelKey = () => '';",
    "./assignee.js": "export const assigneeLabel = () => '';",
    "./rich-html.js": "export const sanitizeRichHtml = () => document.createElement('div');",
  };

  const modCache = new Map();
  async function loadSplit(spec) {
    const key = STUBS[spec] ? `stub:${spec}` : spec;
    if (modCache.has(key)) return modCache.get(key);
    const source = STUBS[spec] ?? await readFile(new URL(`../../ark_studio/web/js/${spec.replace(/^\.\//, "")}`, import.meta.url), "utf8");
    const mod = new vm.SourceTextModule(source, { identifier: key, context: ctx });
    modCache.set(key, mod);
    await mod.link((s) => loadSplit(s));
    return mod;
  }
  const splitMod = await loadSplit("./split-layout-ui.js");
  await splitMod.evaluate();
  const { openSplitWorkspace, closeSplitWorkspace, listActiveSplitWorkspaces, createSplitLayoutView } = splitMod.namespace;

  // 1. Custom widget listener cleanup on createSplitLayoutView.destroy()
  const baseListeners = win.listenerCount("message");
  const customTree = {
    type: "pane",
    id: "p-custom",
    widget: { kind: "custom", pluginId: "plugin-a", html: "<!doctype html><html><body>Hi</body></html>" },
  };
  const standaloneView = createSplitLayoutView({ tree: customTree });
  doc.body.appendChild(standaloneView.el);
  assert.equal(win.listenerCount("message"), baseListeners + 1, "custom iframe registers message listener");
  standaloneView.destroy();
  assert.equal(win.listenerCount("message"), baseListeners, "destroy() cleans up custom iframe message listener");

  // 2. openSplitWorkspace moves focus into overlay
  const hostWs = openSplitWorkspace({
    id: "host-ws",
    title: "Host Split",
    tree: { type: "pane", id: "p-host", widget: { kind: "body" } },
    pluginId: "",
  });
  assert.equal(hostWs.overlay.tabIndex, -1);
  assert.equal(doc.activeElement, hostWs.overlay, "openSplitWorkspace focuses overlay");

  const wsA = openSplitWorkspace({
    id: "plugin-a:ws1",
    title: "Plugin A",
    tree: customTree,
    pluginId: "plugin-a",
  });
  const wsB = openSplitWorkspace({
    id: "plugin-b:ws2",
    title: "Plugin B",
    tree: { type: "pane", id: "p-b", widget: { kind: "body" } },
    pluginId: "plugin-b",
  });
  assert.deepEqual(plain(listActiveSplitWorkspaces()), ["host-ws", "plugin-a:ws1", "plugin-b:ws2"]);

  // [P1 #2] Cross-plugin ui.split.close isolation
  assert.equal(closeSplitWorkspace("plugin-a:ws1", { pluginId: "plugin-b" }), false, "plugin-b cannot close plugin-a's workspace by id");
  assert.equal(closeSplitWorkspace("host-ws", { pluginId: "plugin-a" }), false, "plugin-a cannot close host workspace by id");
  assert.deepEqual(plain(listActiveSplitWorkspaces()), ["host-ws", "plugin-a:ws1", "plugin-b:ws2"]);

  // Empty id closes ONLY caller's topmost workspace, leaving plugin-b and host untouched
  assert.equal(closeSplitWorkspace("", { pluginId: "plugin-a" }), true);
  assert.deepEqual(plain(listActiveSplitWorkspaces()), ["host-ws", "plugin-b:ws2"]);
  assert.equal(closeSplitWorkspace("", { pluginId: "plugin-a" }), false, "plugin-a has no workspace left; cannot close plugin-b or host");
  assert.deepEqual(plain(listActiveSplitWorkspaces()), ["host-ws", "plugin-b:ws2"]);

  // [P1 #1] Cross-plugin Escape spoofing cannot close plugin-b's topmost workspace
  win.dispatchEvent(new FakeCustomEvent("ark:split-escape", { detail: { pluginId: "plugin-a" } }));
  assert.deepEqual(plain(listActiveSplitWorkspaces()), ["host-ws", "plugin-b:ws2"], "plugin-a cannot Escape-close plugin-b's workspace");

  // Owning plugin-b CAN close its own topmost workspace via ark:split-escape
  win.dispatchEvent(new FakeCustomEvent("ark:split-escape", { detail: { pluginId: "plugin-b" } }));
  assert.deepEqual(plain(listActiveSplitWorkspaces()), ["host-ws"]);

  // Plugin CANNOT Escape-close host's workspace (pluginId: "")
  win.dispatchEvent(new FakeCustomEvent("ark:split-escape", { detail: { pluginId: "plugin-a" } }));
  assert.deepEqual(plain(listActiveSplitWorkspaces()), ["host-ws"], "plugin cannot Escape-close host workspace");

  // Custom widget inside workspace: unfocused iframe ark-split-escape ignored, focused iframe closes
  const wsCustom = openSplitWorkspace({
    id: "plugin-a:custom",
    title: "Custom",
    tree: customTree,
    pluginId: "plugin-a",
  });
  const iframe = wsCustom.overlay.querySelector("iframe");
  assert.ok(iframe, "custom split widget mounted iframe");
  // Unfocused -> ignored
  doc.activeElement = doc.body;
  win.dispatchEvent({ type: "message", source: iframe.contentWindow, data: { type: "ark-split-escape" } });
  assert.ok(listActiveSplitWorkspaces().includes("plugin-a:custom"), "unfocused custom iframe cannot close workspace");
  // Focused -> closes cleanly and removes message listeners
  doc.activeElement = iframe;
  win.dispatchEvent({ type: "message", source: iframe.contentWindow, data: { type: "ark-split-escape" } });
  assert.ok(!listActiveSplitWorkspaces().includes("plugin-a:custom"), "focused custom iframe closes its workspace");
  assert.equal(win.listenerCount("message"), baseListeners + 1, "only host-ws listener remains");

  // Cleanup host-ws
  assert.equal(closeSplitWorkspace(""), true);
  assert.deepEqual(plain(listActiveSplitWorkspaces()), []);
  assert.equal(win.listenerCount("message"), baseListeners, "zero leaked message listeners after all workspaces close");
});

// =========================================================================
// [P1 #3] Multi-entry ZIP cumulative size cap + path traversal + symlink
// =========================================================================
test("[P1 #3] parseZipBundle enforces cumulative UTF-8 byte cap across html + entries, rejects .., leading / or \\, and Unix symlinks", async () => {
  const errKey = async (bytes) => {
    try { await pb.parseZipBundle(bytes, inflate); return ""; }
    catch (err) { return err.key || err.message; }
  };

  // Cumulative amplification attack: 600KB shared JS inlined into 4 entries = ~2.4MB > 2MB MAX_BUNDLE_BYTES
  // while raw uncompressed ZIP size is only ~602KB (< 2MB)!
  const sharedJs = "/*" + "a".repeat(600 * 1024) + "*/";
  const manifest = {
    id: "multi-amp",
    name: "Multi Amp",
    version: "1.0.0",
    location: "main",
    titles: { en: "Multi Amp" },
    entry: "index.html",
    contributes: {
      navTabs: [
        { id: "t1", title: "T1", entry: "tab1.html" },
        { id: "t2", title: "T2", entry: "tab2.html" },
        { id: "t3", title: "T3", entry: "tab3.html" },
      ],
    },
  };
  const pageHtml = '<!doctype html><html><body><script src="shared.js"></script></body></html>';
  const ampZip = buildZip([
    ["manifest.json", JSON.stringify(manifest)],
    ["shared.js", sharedJs],
    ["index.html", pageHtml],
    ["tab1.html", pageHtml],
    ["tab2.html", pageHtml],
    ["tab3.html", pageHtml],
  ]);
  assert.equal(await errKey(ampZip), "plugins.err.too_large", "cumulative compiled entries exceeding MAX_BUNDLE_BYTES must throw too_large");

  // Path traversal & leading slash/backslash rejection
  const validManifest = JSON.stringify({
    id: "safe-zip", name: "Safe Zip", version: "1.0.0", location: "right",
    titles: { en: "Safe" }, entry: "index.html",
  });
  for (const badPath of ["../evil.txt", "sub/../../evil.html", "/abs/index.html", "\\win\\index.html", "a/b/../c.js"]) {
    const z = buildZip([
      ["manifest.json", validManifest],
      ["index.html", "<html></html>"],
      [badPath, "boom"],
    ]);
    assert.equal(await errKey(z), "plugins.err.zip", `must reject ZIP entry path: ${badPath}`);
  }

  // Unix symlink mode bit rejection: ((extAttr >>> 16) & 0o170000) === 0o120000
  const symlinkZip = buildZip([
    ["manifest.json", validManifest],
    ["index.html", "<html></html>"],
    ["link.js", "/etc/passwd", { extAttr: (0o120777 << 16) >>> 0 }],
  ]);
  assert.equal(await errKey(symlinkZip), "plugins.err.zip", "must reject Unix symlink entries");

  // Regular file Unix mode (0o100644) still installs cleanly!
  const normalUnixZip = buildZip([
    ["manifest.json", validManifest, { extAttr: (0o100644 << 16) >>> 0 }],
    ["index.html", "<html><body>OK</body></html>", { extAttr: (0o100644 << 16) >>> 0 }],
  ]);
  const okBundle = await pb.parseZipBundle(normalUnixZip, inflate);
  assert.equal(okBundle.manifest.id, "safe-zip");

  // Verify multi-entry showcase plugin folders install cleanly under the cap when provided via env
  const r2Dir = process.env.ARK_PLUGIN_SHOWCASE_DIR || "";
  if (r2Dir && existsSync(r2Dir)) {
    const collectFiles = async (dir, prefix = "") => {
      const out = [];
      for (const ent of await readdir(dir, { withFileTypes: true })) {
        const rel = prefix ? `${prefix}/${ent.name}` : ent.name;
        const full = path.join(dir, ent.name);
        if (ent.isDirectory()) out.push(...await collectFiles(full, rel));
        else out.push([rel, await readFile(full)]);
      }
      return out;
    };
    for (const sub of await readdir(r2Dir)) {
      const full = path.join(r2Dir, sub);
      if (!existsSync(path.join(full, "manifest.json"))) continue;
      const files = await collectFiles(full);
      const bundle = await pb.parseZipBundle(buildZip(files), inflate);
      assert.ok(bundle.manifest.id, `round2 plugin ${sub} parses cleanly`);
    }
  }
});

// =========================================================================
// [P1 #4] Command args unit redaction (permission boundary)
// =========================================================================
test("[P1 #4] sanitizeCommandArgs redacts raw host units based on selection:read / graph:read and handles cycles/DOM nodes", () => {
  const rawHostUnit = {
    id: 42,
    uid: "T-0099",
    title: "Confidential Roadmap",
    body: "Top secret markdown body",
    type: "task",
    status: "review",
    importance: "high",
    tags: ["secret", "p1"],
    media: [{ id: 7, url: "/api/media/7/raw" }],
    comments: [{ id: 1, body: "private note" }],
    links_in: [{ id: 10, source: { uid: "S-0001" } }],
    links_out: [{ id: 11, target: { uid: "S-0002" } }],
    source_ref: "/srv/private/doc.md",
  };

  // Zero-permission plugin (or only commands:register + notify) -> ONLY { uid }!
  const noPerm = vp.sanitizeCommandArgs([rawHostUnit, "extra", 123], ["commands:register", "notify"]);
  assert.deepEqual(noPerm, [{ uid: "T-0099" }, "extra", 123]);
  assert.equal("title" in noPerm[0], false);
  assert.equal("body" in noPerm[0], false);
  assert.equal("id" in noPerm[0], false);
  assert.equal("media" in noPerm[0], false);
  assert.equal("comments" in noPerm[0], false);
  assert.equal("links_in" in noPerm[0], false);
  assert.equal("links_out" in noPerm[0], false);
  assert.equal("source_ref" in noPerm[0], false);

  // selection:read or graph:read -> publicNode(unit), still NO body/id/media/comments/links/source_ref
  for (const perm of ["selection:read", "graph:read"]) {
    const withPerm = vp.sanitizeCommandArgs([rawHostUnit], [perm]);
    assert.deepEqual(withPerm, [{
      uid: "T-0099",
      title: "Confidential Roadmap",
      type: "task",
      status: "review",
      importance: "high",
      tags: ["secret", "p1"],
    }]);
    assert.equal("body" in withPerm[0], false);
    assert.equal("id" in withPerm[0], false);
    assert.equal("media" in withPerm[0], false);
    assert.equal("comments" in withPerm[0], false);
    assert.equal("links_in" in withPerm[0], false);
    assert.equal("links_out" in withPerm[0], false);
    assert.equal("source_ref" in withPerm[0], false);
  }

  // Nested unit + non-cloneables (function, DOM node, circular ref)
  const cyclic = { a: 1 };
  cyclic.self = cyclic;
  const nested = vp.sanitizeCommandArgs([{ unit: rawHostUnit, fn: () => {}, dom: { nodeType: 1 }, cyclic }], []);
  assert.deepEqual(nested[0].unit, { uid: "T-0099" });
  assert.equal("fn" in nested[0], false);
  assert.equal("dom" in nested[0], false);
  assert.equal(nested[0].cyclic.a, 1);
  assert.equal(nested[0].cyclic.self, null);
});

// =========================================================================
// [P1 #5, #6, #7] & [P2 #1, #2, #3] Behavioral + wiring verification
// =========================================================================
test("[P1 #5, #6, #7] & [P2 #1, #2, #3] plugin-host, inspector, overview, app, view-plugins, and workbench-model fixes", async () => {
  // [P2 #1] normalizePluginEntryPath strips leading ./
  assert.equal(vp.normalizePluginEntryPath("./slot.html"), "slot.html");
  assert.equal(vp.normalizePluginEntryPath("././sub/panel.html"), "sub/panel.html");
  assert.equal(vp.normalizePluginEntryPath("slot.html"), "slot.html");

  // [P2 #2] Go vs JS integer parity (reject string / boolean for height, order, priority)
  const base = {
    id: "parity-test", name: "Parity", version: "1.0.0", location: "main",
    titles: { en: "Parity" }, entry: "index.html", manifest_version: 2,
  };
  assert.equal(vp.validateManifest({ ...base, contributes: { slots: [{ target: "main.top", mode: "before", height: "120" }] } }).ok, false);
  assert.equal(vp.validateManifest({ ...base, contributes: { slots: [{ target: "main.top", mode: "before", height: true }] } }).ok, false);
  assert.equal(vp.validateManifest({ ...base, contributes: { slots: [{ target: "main.top", mode: "before", height: 120 }] } }).ok, true);
  assert.equal(vp.validateManifest({ ...base, contributes: { navTabs: [{ id: "t1", title: "T", order: "2" }] } }).ok, false);
  assert.equal(vp.validateManifest({ ...base, contributes: { navTabs: [{ id: "t1", title: "T", order: false }] } }).ok, false);
  assert.equal(vp.validateManifest({ ...base, contributes: { navTabs: [{ id: "t1", title: "T", order: 2 }] } }).ok, true);
  assert.equal(vp.validateManifest({ ...base, contributes: { statusBar: [{ id: "s1", text: "Hi", priority: "10" }] } }).ok, false);
  assert.equal(vp.validateManifest({ ...base, contributes: { statusBar: [{ id: "s1", text: "Hi", priority: 10 }] } }).ok, true);

  // [P2 #2] PLUGIN_SLOT_RE parity with CONTRIB_ID_RE (supports :, /, and up to 81-char view IDs)
  assert.equal(wm.isPluginSlot("u-my-plugin:ns/sub:view-1"), true);
  assert.equal(wm.isPluginSlot(`u-my-plugin:a${"b".repeat(80)}`), true);
  assert.equal(wm.isPluginSlot(`u-my-plugin:a${"b".repeat(81)}`), false);
  assert.equal(wm.isPluginSlot("u-my-plugin:-bad"), false);

  // [P1 #5] cleanupPluginSlots real DOM test by loading plugin-host helpers or executing cleanupPluginSlots
  const { win, doc, FakeNode, FakeElement, FakeText, FakeCustomEvent } = createMiniDom();
  const scheduledTimers = new Map();
  let nextTimerId = 1;
  const fakeSetTimeout = (fn, ms) => {
    const id = nextTimerId++;
    scheduledTimers.set(id, { fn, ms });
    return id;
  };
  const fakeClearTimeout = (id) => { scheduledTimers.delete(id); };
  const hostCtx = vm.createContext({
    window: win,
    document: doc,
    Node: FakeNode,
    Element: FakeElement,
    Text: FakeText,
    CustomEvent: FakeCustomEvent,
    crypto: { getRandomValues: (arr) => arr.fill(7) },
    localStorage: { getItem: () => "1", setItem() {}, removeItem() {} },
    setTimeout: fakeSetTimeout,
    clearTimeout: fakeClearTimeout,
    console,
  });

  // Load real plugin-host.js with minimal stubs to test cleanupPluginSlots, resolvePluginEntryHtml,
  // Escape background gating, bg host timeout/error recovery, and visible frame bg teardown!
  const unregistered = [];
  const splitClosed = [];
  let fakePlugins = [];
  const HOST_STUBS = {
    "./dom.js": `
      export function h(tag, attrs, ...children) {
        const el = document.createElement(tag);
        if (attrs) {
          for (const [k, v] of Object.entries(attrs)) {
            if (v === undefined || v === null || v === false) continue;
            if (k === "dataset") Object.assign(el.dataset, v);
            else if (k === "style") Object.assign(el.style, v);
            else if (k === "hidden") el.hidden = Boolean(v);
            else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
            else el.setAttribute(k, v);
          }
        }
        for (const c of children.flat(Infinity)) {
          if (c == null || c === false) continue;
          el.appendChild(c instanceof Node ? c : document.createTextNode(String(c)));
        }
        return el;
      }
    `,
    "./i18n.js": "export const t = (k) => k; export const getLang = () => 'en';",
    "./api.js": "export const api = {}; export const apiFor = () => ({}); export const pluginRequest = async () => ({}); export const authenticatedUrl = (u) => u;",
    "./components.js": "export const toast = () => {}; export const openModal = () => {};",
    "./icons.js": "export const icon = () => null;",
    "./workbench.js": `
      export const WORKBENCH_CHANGED = "ark:wb";
      export const registerView = () => document.createElement("div");
      export const unregisterView = (id, opts) => { globalThis.__unregistered.push([id, opts]); };
      export const setViewCatalog = () => {};
      export const isViewDisplayed = () => true;
      export const splitViewInWorkbench = () => true;
      export const shellActive = () => true;
    `,
    "./needs-ui.js": "export const refreshNeeds = async () => {};",
    "./review-model.js": "export const reviewAcceptStatus = () => 'done'; export const reviewSendBackStatus = () => 'active';",
    "./plugin-store.js": `
      export const listPlugins = async () => globalThis.__fakePlugins();
      export const userPluginsEnabled = () => true;
      export const pluginDataBackend = { list: async () => [], get: async () => null, put: async () => {}, remove: async () => {} };
    `,
    "./split-layout-ui.js": `
      export const openSplitWorkspace = (spec) => ({ id: spec.id });
      export const closeSplitWorkspace = (id, opts) => { globalThis.__splitClosed.push([id, opts]); return true; };
      export const closeAllSplitWorkspacesForPlugin = () => {};
    `,
    "./plugin-sticky-notes.js": "export const syncStickyNotesPlugin = () => {};",
    "./plugin-auto-research.js": "export const syncAutoResearchPlugin = () => {};",
  };
  hostCtx.__unregistered = unregistered;
  hostCtx.__splitClosed = splitClosed;
  hostCtx.__fakePlugins = () => fakePlugins;

  const hostCache = new Map();
  async function loadHost(spec) {
    const key = HOST_STUBS[spec] ? `stub:${spec}` : spec;
    if (hostCache.has(key)) return hostCache.get(key);
    const source = HOST_STUBS[spec] ?? await readFile(new URL(`../../ark_studio/web/js/${spec.replace(/^\.\//, "")}`, import.meta.url), "utf8");
    const mod = new vm.SourceTextModule(source, { identifier: key, context: hostCtx });
    hostCache.set(key, mod);
    await mod.link((s) => loadHost(s));
    return mod;
  }
  const hostMod = await loadHost("./plugin-host.js");
  await hostMod.evaluate();
  const host = hostMod.namespace;
  const pcMod = await loadHost("./plugin-core.js");
  const pcReg = pcMod.namespace.pluginRegistry;

  // Test resolvePluginEntryHtml with ./ prefix ([P2 #1])
  assert.equal(
    host.resolvePluginEntryHtml({ html: "<main>", entries: { "slot.html": "<slot>" } }, "./slot.html"),
    "<slot>",
  );
  assert.equal(
    host.resolvePluginEntryHtml({ html: "<main>", entries: { "sub/tab.html": "<tab>" } }, "././sub/tab.html"),
    "<tab>",
  );

  // Test cleanupPluginSlots ([P1 #5])
  const wrap = doc.createElement("div");
  const slotA = doc.createElement("div");
  slotA.classList.add("plugin-slot-frame-host");
  const slotB = doc.createElement("div");
  slotB.classList.add("plugin-slot-frame-host");
  let cleaned = 0;
  slotA._arkPluginCleanup = () => { cleaned += 1; };
  slotB._arkPluginCleanup = () => { cleaned += 1; };
  wrap.append(slotA, slotB);
  assert.equal(host.cleanupPluginSlots(wrap), 2);
  assert.equal(cleaned, 2);
  assert.equal(slotA._arkPluginCleanup, undefined);
  assert.equal(host.cleanupPluginSlots(wrap), 0, "second cleanup is idempotent");

  // Load a real plugin with commands, navTab, slot, and contributed view
  const testPlugin = {
    id: "demo-sec",
    enabled: true,
    granted: ["commands:register", "ui:split"],
    html: "<!doctype html><html><body>Main</body></html>",
    entries: { "slot.html": "<!doctype html><html><body>Slot</body></html>" },
    manifest: {
      id: "demo-sec",
      name: "Demo Sec",
      version: "1.0.0",
      icon: "puzzle",
      location: "main",
      titles: { en: "Demo Sec" },
      entry: "index.html",
      permissions: ["commands:register", "ui:split"],
      contributes: {
        commands: [{ id: "demo.run", title: "Run" }],
        slots: [{ target: "main.top", mode: "before", entry: "./slot.html", height: 999 }],
        views: [{ id: "sub:view/1", name: "Sub View" }],
      },
    },
  };
  fakePlugins = [testPlugin];
  await host.loadUserPlugins();

  // Verify slot height clamping to [28, 800] ([P2 #3])
  const mainSlots = host.pluginMainSlots("main.top");
  assert.equal(mainSlots.length, 1);
  const slotFrame = mainSlots[0].el.querySelector("iframe");
  assert.equal(slotFrame.style.height, "800px", "initialHeight clamped to 800px");
  host.cleanupPluginSlots(mainSlots[0].el);

  // Trigger lazy command -> auto-activates bg:demo-sec, sanitizes raw host unit ([P1 #4 & #7])
  const rawUnit = { id: 5, uid: "T-0005", title: "Secret", body: "Private", source_ref: "/secret" };
  pcReg.executeCommand("demo.run", rawUnit);
  const bgHostEl = doc.body.querySelector(".plugin-bg-host");
  assert.ok(bgHostEl, "lazy command creates bg host");
  const bgIframe = bgHostEl.querySelector("iframe");
  assert.ok(bgIframe, "bg host mounts iframe");

  // Simulate iframe error on bg host -> tears down bg host and drops pending commands ([P1 #7])
  bgIframe.dispatchEvent({ type: "error" });
  assert.equal(doc.body.querySelector(".plugin-bg-host"), null, "iframe error tears down failed bg host");

  // Simulate activation timeout on stalled bg host -> tears down bg host and drops pending commands ([P1 #7])
  pcReg.executeCommand("demo.run", rawUnit);
  assert.ok(doc.body.querySelector(".plugin-bg-host"), "stalled bg host mounted");
  const bgTimers = [...scheduledTimers.entries()].filter(([, t]) => t.ms === 10000);
  assert.equal(bgTimers.length, 1, "10s activation timeout scheduled");
  bgTimers[0][1].fn();
  assert.equal(doc.body.querySelector(".plugin-bg-host"), null, "activation timeout tears down stalled bg host");

  // Retry after error/timeout works cleanly + verify pendingCommands cap at 20 + DataCloneError resilience!
  for (let i = 1; i <= 25; i += 1) {
    pcReg.executeCommand("demo.run", i === 6 ? rawUnit : i);
  }
  const bgHost2 = doc.body.querySelector(".plugin-bg-host");
  assert.ok(bgHost2, "subsequent click cleanly retries bg activation");
  const bgIframe2 = bgHost2.querySelector("iframe");
  // Handshake: ark-plugin-frame -> receives channel -> ark-plugin-ready -> flushes redacted commands!
  win.dispatchEvent({ type: "message", source: bgIframe2.contentWindow, data: { type: "ark-plugin-frame" } });
  const loadMsg = bgIframe2.posted.find((p) => p.msg.type === "ark-plugin-load");
  assert.ok(loadMsg, "bg frame received ark-plugin-load");
  const ch = loadMsg.msg.channel;

  // [P1 #1] Background iframe attempting ark-plugin-escape MUST NOT dispatch ark:split-escape!
  let splitEscEvents = 0;
  win.addEventListener("ark:split-escape", () => { splitEscEvents += 1; });
  doc.activeElement = bgIframe2; // even if somehow focused
  win.dispatchEvent({ type: "message", source: bgIframe2.contentWindow, data: { type: "ark-plugin-escape", channel: ch } });
  assert.equal(splitEscEvents, 0, "background iframe cannot dispatch ark:split-escape");

  // [P1 #4] Make postMessage throw on the 2nd flushed command to prove DataCloneError cannot abort rest of queue!
  const origPost = bgIframe2.contentWindow.postMessage;
  let cmdPostAttempt = 0;
  bgIframe2.contentWindow.postMessage = (msg, origin) => {
    if (msg?.type === "ark-plugin-command") {
      cmdPostAttempt += 1;
      if (cmdPostAttempt === 2) throw new Error("Simulated DataCloneError");
    }
    return origPost(msg, origin);
  };

  // Ready flushes queued commands (capped at 20: items 6..25, item 6 is redacted rawUnit)!
  win.dispatchEvent({ type: "message", source: bgIframe2.contentWindow, data: { type: "ark-plugin-ready", channel: ch } });
  const cmdMsgs = bgIframe2.posted.filter((p) => p.msg.type === "ark-plugin-command");
  assert.equal(cmdPostAttempt, 20, "pendingCommands capped at 20 items (dropped oldest 5)");
  assert.equal(cmdMsgs.length, 19, "DataCloneError on 1 item did not abort flushing remaining 19 commands");
  assert.deepEqual(plain(cmdMsgs[0].msg.args), [{ uid: "T-0005" }], "command arg unit stripped to { uid } without selection:read/graph:read");
  assert.deepEqual(plain(cmdMsgs[cmdMsgs.length - 1].msg.args), [25], "latest queued command delivered");

  // [P1 #2] RPC ui.split.close passes { pluginId } to closeSplitWorkspace
  splitClosed.length = 0;
  win.dispatchEvent({
    type: "message",
    source: bgIframe2.contentWindow,
    data: { type: "ark-plugin-call", channel: ch, id: 99, method: "ui.split.close", params: {} },
  });
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(plain(splitClosed[0]), ["", { pluginId: "demo-sec" }], "ui.split.close forwards pluginId");

  // [P2 #3] Mounting visible main workspace tears down bg host so there aren't two concurrent main iframes!
  const stageContainer = doc.createElement("div");
  doc.body.appendChild(stageContainer);
  const mountedMain = host.mountPluginMainWorkspace(stageContainer, "demo-sec");
  assert.ok(mountedMain, "mounted visible main workspace");
  assert.equal(doc.body.querySelector(".plugin-bg-host"), null, "visible main workspace tore down bg host");

  // [P1 #1] Visible main iframe Escape gated on document.activeElement === frame
  const mainIframe = stageContainer.querySelector("iframe");
  win.dispatchEvent({ type: "message", source: mainIframe.contentWindow, data: { type: "ark-plugin-frame" } });
  const mainCh = mainIframe.posted.find((p) => p.msg.type === "ark-plugin-load").msg.channel;
  doc.activeElement = doc.body;
  win.dispatchEvent({ type: "message", source: mainIframe.contentWindow, data: { type: "ark-plugin-escape", channel: mainCh } });
  assert.equal(splitEscEvents, 0, "unfocused visible iframe cannot dispatch ark:split-escape");
  doc.activeElement = mainIframe;
  win.dispatchEvent({ type: "message", source: mainIframe.contentWindow, data: { type: "ark-plugin-escape", channel: mainCh } });
  assert.equal(splitEscEvents, 1, "focused visible iframe dispatches ark:split-escape");

  // [P2 #3] Concurrent loadUserPlugins() generation guard prevents stale interleaved load from duplicating
  let resolveSlow;
  let callNum = 0;
  hostCtx.__fakePlugins = () => {
    callNum += 1;
    if (callNum === 1) return new Promise((r) => { resolveSlow = r; });
    return Promise.resolve([testPlugin]);
  };
  const slowLoad = host.loadUserPlugins();
  const fastLoad = host.loadUserPlugins();
  await fastLoad;
  assert.equal(pcReg.getCommands().length, 1);
  resolveSlow([testPlugin]);
  await slowLoad;
  assert.equal(pcReg.getCommands().length, 1, "stale concurrent loadUserPlugins did not duplicate commands");
  hostCtx.__fakePlugins = () => fakePlugins;

  // [P2 #3] Uninstall with { forget: true } forgets contributed views too
  unregistered.length = 0;
  host.unregisterViewPlugin("u-demo-sec", { forget: true, manifest: testPlugin.manifest });
  assert.ok(
    unregistered.some(([id, opts]) => id === "u-demo-sec:sub:view/1" && opts?.forget === true),
    "contributed view unregistered with { forget: true } on plugin uninstall",
  );

  // [P1 #5, #6] & [P2 #2] Verify source wiring in app.js, inspector.js, overview.js
  const appSrc = await readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  const inspSrc = await readFile(new URL("../../ark_studio/web/js/inspector.js", import.meta.url), "utf8");
  const ovSrc = await readFile(new URL("../../ark_studio/web/js/views/overview.js", import.meta.url), "utf8");

  // [P1 #5] cleanupPluginSlots wired in inspector.js, overview.js, app.js; seq check before main.bottom
  assert.match(inspSrc, /cleanupPluginSlots\(el\)/);
  assert.match(inspSrc, /cleanupPluginSlots\(bodyEl\)/);
  assert.match(ovSrc, /cleanupPluginSlots\(host\)/);
  assert.match(appSrc, /cleanupPluginSlots\(container\)/);
  const seqIdx = appSrc.indexOf("if (seq !== loadSeq) {\n      cleanupPluginSlots(content);\n      return;\n    }\n    mountMainSlots(content, \"main.bottom\")");
  assert.ok(seqIdx > 0, "app.js checks seq !== loadSeq BEFORE mountMainSlots(content, 'main.bottom')");

  // [P1 #6] { replace: true } navigation in navigateWorkspace, renderPluginTabView, PLUGINS_CHANGED
  assert.match(appSrc, /if \(replace\) history\.replaceState\(null, "", hash\)/);
  assert.match(appSrc, /navigateWorkspace\("home", \{ replace: true \}\)/);
  assert.equal((appSrc.match(/navigateWorkspace\("home", \{ replace: true \}\)/g) || []).length >= 2, true);

  // [P2 #2] safeDecodeURIComponent in parseHash (malformed % never throws URIError)
  const helperMatch = appSrc.match(/function safeDecodeURIComponent\([\s\S]*?\n\}/);
  assert.ok(helperMatch, "app.js defines safeDecodeURIComponent");
  const safeDecode = vm.runInNewContext(`(${helperMatch[0]})`);
  assert.equal(safeDecode("%E0%A4%A"), "%E0%A4%A", "malformed percent-encoding does not throw URIError");
  assert.equal(safeDecode("my-plugin%20tab"), "my-plugin tab");
});
