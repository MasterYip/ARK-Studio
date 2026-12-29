// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for PDF preview in openMediaLightbox and caller preservation (T-0993).
// Run: node --experimental-vm-modules --test tests/js/preview_pdf_lightbox.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

class FakeNode {
  constructor(nodeType = 1) {
    this.nodeType = nodeType;
    this.parentNode = null;
    this.parentElement = null;
    this.childNodes = [];
  }
  get firstChild() { return this.childNodes[0] || null; }
  appendChild(child) {
    if (!child) return child;
    if (child.parentNode) child.parentNode.removeChild(child);
    child.parentNode = this;
    child.parentElement = this.nodeType === 1 ? this : null;
    this.childNodes.push(child);
    return child;
  }
  append(...kids) {
    for (const kid of kids) {
      if (kid == null || kid === false) continue;
      this.appendChild(kid instanceof FakeNode ? kid : new FakeText(String(kid)));
    }
  }
  removeChild(child) {
    const index = this.childNodes.indexOf(child);
    if (index >= 0) {
      this.childNodes.splice(index, 1);
      child.parentNode = null;
      child.parentElement = null;
    }
    return child;
  }
  remove() { this.parentNode?.removeChild(this); }
  replaceChildren(...kids) {
    while (this.childNodes.length) this.removeChild(this.childNodes[0]);
    this.append(...kids);
  }
}

class FakeText extends FakeNode {
  constructor(text) { super(3); this.nodeValue = String(text); }
  get textContent() { return this.nodeValue; }
  set textContent(value) { this.nodeValue = String(value); }
}

class FakeClassList {
  constructor(el) { this.el = el; }
  _set() { return new Set(String(this.el._className || "").split(/\s+/).filter(Boolean)); }
  _save(set) { this.el._className = [...set].join(" "); }
  add(...names) { const set = this._set(); names.forEach((n) => set.add(n)); this._save(set); }
  remove(...names) { const set = this._set(); names.forEach((n) => set.delete(n)); this._save(set); }
  contains(name) { return this._set().has(name); }
  toggle(name, force) {
    const set = this._set();
    const on = force === undefined ? !set.has(name) : Boolean(force);
    if (on) set.add(name); else set.delete(name);
    this._save(set);
    return on;
  }
}

function matchesSimple(el, selector) {
  if (!el || el.nodeType !== 1) return false;
  return selector.split(",").some((part) => {
    const tokens = part.trim().split(/\s+/).filter(Boolean);
    if (!tokens.length) return false;
    const matchOne = (node, token) => {
      if (!node || node.nodeType !== 1) return false;
      let rest = token;
      const tag = /^[a-z0-9-]+/i.exec(rest);
      if (tag) {
        if (node.localName !== tag[0].toLowerCase()) return false;
        rest = rest.slice(tag[0].length);
      }
      let match;
      const classRe = /\.([a-z0-9_-]+)/gi;
      while ((match = classRe.exec(rest))) if (!node.classList.contains(match[1])) return false;
      const attrRe = /\[([a-z0-9_-]+)(?:="([^"]*)")?\]/gi;
      while ((match = attrRe.exec(rest))) {
        const value = node.getAttribute(match[1]);
        if (match[2] !== undefined ? value !== match[2] : value === null) return false;
      }
      return true;
    };
    if (!matchOne(el, tokens[tokens.length - 1])) return false;
    let cur = el.parentElement;
    for (let i = tokens.length - 2; i >= 0; i -= 1) {
      while (cur && !matchOne(cur, tokens[i])) cur = cur.parentElement;
      if (!cur) return false;
      cur = cur.parentElement;
    }
    return true;
  });
}

class FakeElement extends FakeNode {
  constructor(tag) {
    super(1);
    this.localName = String(tag).toLowerCase();
    this.tagName = this.localName.toUpperCase();
    this._className = "";
    this.classList = new FakeClassList(this);
    this.attrs = {};
    this.dataset = {};
    this.style = { setProperty: (k, v) => { this.style[k] = v; }, removeProperty: (k) => { delete this.style[k]; } };
    this.listeners = {};
    this.hidden = false;
    this.disabled = false;
  }
  get className() { return this._className; }
  set className(value) { this._className = String(value || ""); }
  get textContent() { return this.childNodes.map((node) => node.textContent).join(""); }
  set textContent(value) { this.replaceChildren(new FakeText(String(value ?? ""))); }
  setAttribute(key, value) {
    const k = String(key);
    this.attrs[k] = String(value);
    if (k === "class") this._className = String(value);
    if (k === "id") this.id = String(value);
    if (k.startsWith("data-")) this.dataset[k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase())] = String(value);
  }
  getAttribute(key) {
    const k = String(key);
    if (k === "class") return this._className;
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
      if (camel in this.dataset) return String(this.dataset[camel]);
    }
    return k in this.attrs ? this.attrs[k] : null;
  }
  hasAttribute(key) { return this.getAttribute(key) !== null; }
  removeAttribute(key) { delete this.attrs[key]; }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  removeEventListener(type, fn) { this.listeners[type] = (this.listeners[type] || []).filter((x) => x !== fn); }
  dispatchEvent(event) {
    for (const fn of [...(this.listeners[event.type] || [])]) fn.call(this, event);
    return true;
  }
  matches(selector) { return matchesSimple(this, selector); }
  closest(selector) {
    let cur = this;
    while (cur) {
      if (cur.matches?.(selector)) return cur;
      cur = cur.parentElement;
    }
    return null;
  }
  querySelectorAll(selector) {
    const out = [];
    const walk = (node) => {
      for (const child of node.childNodes) {
        if (child.nodeType === 1) {
          if (child.matches(selector)) out.push(child);
          walk(child);
        }
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  focus() {}
  contains(other) {
    let cur = other;
    while (cur) {
      if (cur === this) return true;
      cur = cur.parentElement;
    }
    return false;
  }
}

const docListeners = {};
const htmlEl = new FakeElement("html");
const bodyEl = new FakeElement("body");
const overlayRoot = new FakeElement("div");
overlayRoot.id = "overlay-root";
htmlEl.appendChild(bodyEl);
bodyEl.appendChild(overlayRoot);
const doc = {
  baseURI: "http://127.0.0.1:8891/",
  documentElement: htmlEl,
  body: bodyEl,
  activeElement: null,
  createElement: (tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
  getElementById: (id) => (id === "overlay-root" ? overlayRoot : null),
  querySelector: (selector) => htmlEl.querySelector(selector),
  querySelectorAll: (selector) => htmlEl.querySelectorAll(selector),
  addEventListener: (type, fn) => { (docListeners[type] ||= []).push(fn); },
  removeEventListener: (type, fn) => { docListeners[type] = (docListeners[type] || []).filter((x) => x !== fn); },
};
const openedTabs = [];
const nav = { pdfViewerEnabled: true };
const win = {
  location: { origin: "http://127.0.0.1:8891", href: "http://127.0.0.1:8891/#/home" },
  addEventListener() {}, removeEventListener() {},
  open(url) { openedTabs.push(url); return null; },
};
let fetchImpl = async () => { throw new Error("unexpected fetch"); };
const context = vm.createContext({
  document: doc,
  window: win,
  navigator: nav,
  location: win.location,
  URL,
  AbortController,
  fetch: (...args) => fetchImpl(...args),
  setTimeout,
  clearTimeout,
  console,
  Node: FakeNode,
});

const JS_DIR = new URL("../../ark_studio/web/js/", import.meta.url);
const STUBS = {
  "./dom-core.js": `
    export function h(tag, attrs, ...children) {
      const el = document.createElement(tag);
      if (attrs) {
        for (const [k, v] of Object.entries(attrs)) {
          if (v === undefined || v === null || v === false) continue;
          if (k === "dataset") Object.assign(el.dataset, v);
          else if (k === "style") Object.assign(el.style, v);
          else if (k === "hidden") el.hidden = Boolean(v);
          else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
          else if (k === "class") el.className = v;
          else el.setAttribute(k, v);
        }
      }
      for (const child of children.flat(Infinity)) {
        if (child == null || child === false) continue;
        el.appendChild(child && child.nodeType ? child : document.createTextNode(String(child)));
      }
      return el;
    }
  `,
  "./dom.js": "export function registerImageLightbox() {} export function richText() { return document.createElement('div'); }",
  "./i18n.js": `export const t = (key) => ({
    "action.loading": "Loading…",
    "action.download": "Download",
    "download.save_as": "Save As…",
    "media.open_tab": "Open in new tab",
    "editor.pdf_note": "Shown with the browser's built-in PDF viewer.",
    "editor.pdf_large": "Pages appear once the whole file has downloaded.",
    "media.pdf_no_inline": "This browser cannot display PDFs inline.",
    "media.pdf_cross_origin": "External PDF links are not embedded here.",
    "media.pdf_open_native": "Open PDF",
    "media.error_forbidden": "Forbidden",
    "media.error_not_found": "Not found",
    "editor.load_failed": "Load failed",
  }[key] || key);`,
  "./icons.js": "export const icon = () => null;",
  "./context-menu.js": "export const contextMenuOpen = () => false; export function openContextMenu() {}",
  "./image-copy.js": "export function attachImageContextMenu() {} export function copyImageLink() {} export function openImageInNewTab(u) { window.open(u, '_blank'); }",
  "./download-link.js": 'export function nameFromUrl() { return ""; } export function saveDownload() {} export function saveDownloadAs() {}',
  "./xmind-preview.js": "export const isXmindItem = () => false; export function renderXmindLightboxStage() {}",
};
const cache = new Map();
async function loadModule(spec) {
  const key = STUBS[spec] ? `stub:${spec}` : spec;
  if (cache.has(key)) return cache.get(key);
  const source = STUBS[spec]
    ?? await readFile(new URL(spec.replace(/^\.\//, ""), JS_DIR), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: key, context });
  cache.set(key, module);
  await module.link((next) => loadModule(next));
  return module;
}
const viewerMod = await loadModule("./image-viewer.js");
await viewerMod.evaluate();
const { openMediaLightbox } = viewerMod.namespace;

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));
const query = (selector) => doc.querySelector(selector);
const reset = () => {
  overlayRoot.replaceChildren();
  openedTabs.length = 0;
  nav.pdfViewerEnabled = true;
  delete win.ARKAndroidPdf;
};

const headResp = ({ ok = true, status = ok ? 200 : 404, headers = {} } = {}) => ({
  ok,
  status,
  headers: {
    get: (name) => {
      const lower = String(name).toLowerCase();
      for (const [k, v] of Object.entries(headers)) if (k.toLowerCase() === lower) return v;
      return null;
    },
  },
});

test("PDF lightbox runs HEAD pre-check, mounts .iv-pdf-stage with size/large notice, and releases iframe src on close", async () => {
  reset();
  const requests = [];
  fetchImpl = async (url, init) => {
    requests.push({ url: String(url), method: init?.method, credentials: init?.credentials });
    return headResp({
      ok: true,
      headers: {
        "Content-Type": "application/pdf",
        "Content-Disposition": 'inline; filename="paper.pdf"',
        "Content-Length": String(25 * 1024 * 1024),
      },
    });
  };
  const lb = openMediaLightbox({
    items: [{ id: 1, kind: "file", url: "/api/media/1/raw", sourceUrl: "docs/paper.pdf", caption: "paper.pdf" }],
    index: 0,
    srcOf: (m) => m.url,
  });
  assert.ok(query(".iv-doc-loading"), "loading spinner shown before HEAD completes");
  assert.equal(requests.length, 1);
  assert.equal(requests[0].method, "HEAD");
  assert.equal(requests[0].credentials, "same-origin");

  await tick();
  assert.equal(query(".iv-media-stage").getAttribute("data-kind"), "pdf");
  const pdfStage = query(".iv-pdf-stage");
  assert.ok(pdfStage, "mounts .iv-pdf-stage container");
  const frame = query("iframe.iv-pdf");
  assert.ok(frame, "mounts iframe.iv-pdf");
  assert.equal(frame.getAttribute("src"), "/api/media/1/raw");
  assert.equal(frame.getAttribute("title"), "paper.pdf");
  assert.equal(query(".iv-pdf-size").textContent, "25.0 MB");
  assert.ok(query(".iv-pdf-large").textContent.includes("whole file has downloaded"));
  assert.ok(query(".iv-pdf-bar .iv-pdf-open-tab"), "footer includes Open in new tab button");

  lb.close();
  assert.equal(frame.getAttribute("src"), null, "releaseMedia clears iframe.iv-pdf src on close");
});

test("PDF lightbox falls back cleanly on HEAD 403, 404, attachment disposition, and network failure", async () => {
  for (const [name, stub] of [
    ["403", async () => headResp({ ok: false, status: 403 })],
    ["404", async () => headResp({ ok: false, status: 404 })],
    ["attachment", async () => headResp({ ok: true, headers: { "Content-Type": "application/pdf", "Content-Disposition": 'attachment; filename="a.pdf"' } })],
    ["network", async () => { throw new Error("offline"); }],
  ]) {
    reset();
    fetchImpl = stub;
    const lb = openMediaLightbox({
      items: [{ id: 2, kind: "pdf", url: "/api/media/2/raw", caption: "report.pdf" }],
      index: 0,
      srcOf: (m) => m.url,
    });
    await tick();
    assert.equal(query("iframe.iv-pdf"), null, `${name}: must not mount broken iframe`);
    assert.ok(query(".iv-file.iv-pdf-fallback"), `${name}: mounts clean fallback card`);
    assert.ok(query(".iv-pdf-fallback .iv-pdf-open-tab"), `${name}: provides open-in-new-tab`);
    lb.close();
  }
});

test("PDF lightbox falls back on cross-origin URL, pdfViewerEnabled=false, and Android WebView bridge", async () => {
  // Cross-origin URL: no HEAD fetch, no CSP-blocked iframe.
  reset();
  let calls = 0;
  fetchImpl = async () => { calls += 1; return headResp({ ok: true }); };
  let lb = openMediaLightbox({
    items: [{ id: 3, kind: "pdf", url: "https://cdn.example.org/docs/paper.pdf", caption: "paper.pdf" }],
    index: 0,
    srcOf: (m) => m.url,
  });
  await tick();
  assert.equal(calls, 0, "cross-origin PDF skips same-origin HEAD");
  assert.equal(query("iframe.iv-pdf"), null);
  assert.ok(query(".iv-pdf-fallback"));
  lb.close();

  // Browser with inline PDF viewer disabled (non-Chromium or mobile UA).
  reset();
  nav.pdfViewerEnabled = false;
  nav.userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15";
  lb = openMediaLightbox({
    items: [{ id: 4, kind: "pdf", url: "/api/media/4/raw", caption: "local.pdf" }],
    index: 0,
    srcOf: (m) => m.url,
  });
  await tick();
  assert.equal(calls, 0, "no inline PDF viewer skips HEAD");
  assert.equal(query("iframe.iv-pdf"), null);
  assert.ok(query(".iv-pdf-fallback"));
  lb.close();

  // Windows Tauri WebView2 (Edge/Chromium) reports pdfViewerEnabled=false yet renders <iframe> PDFs natively (T-1020).
  reset();
  nav.pdfViewerEnabled = false;
  nav.userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36 Edg/131.0";
  fetchImpl = async () => headResp({
    ok: true,
    headers: { "Content-Type": "application/pdf", "Content-Disposition": 'inline; filename="notes.pdf"', "Content-Length": "12345" },
  });
  lb = openMediaLightbox({
    items: [{ id: 41, kind: "pdf", url: "/api/media/41/raw", caption: "notes.pdf" }],
    index: 0,
    srcOf: (m) => m.url,
  });
  await tick();
  assert.ok(query("iframe.iv-pdf"), "Windows WebView2 mounts inline PDF iframe despite pdfViewerEnabled=false");
  assert.equal(query(".iv-pdf-fallback"), null);
  lb.close();
  nav.userAgent = "";

  // Android WebView native bridge exposes one-tap open button.
  reset();
  const nativeCalls = [];
  win.ARKAndroidPdf = { open: (u, title) => nativeCalls.push([u, title]) };
  lb = openMediaLightbox({
    items: [{ id: 5, kind: "pdf", url: "/api/media/5/raw", caption: "android.pdf" }],
    index: 0,
    srcOf: (m) => m.url,
  });
  await tick();
  assert.equal(query("iframe.iv-pdf"), null);
  const nativeBtn = query(".iv-pdf-open-native");
  assert.ok(nativeBtn, "Android bridge renders native Open PDF button");
  nativeBtn.dispatchEvent({ type: "click" });
  assert.deepEqual(nativeCalls, [["http://127.0.0.1:8891/api/media/5/raw", "android.pdf"]]);
  lb.close();
});

test("inferred image error and extensionless /api/media/N/raw file probe HEAD and promote application/pdf to PDF preview", async () => {
  // 1. Bare `media:77` inferred as image fails <img> load -> HEAD application/pdf promotes to PDF preview.
  reset();
  fetchImpl = async () => headResp({
    ok: true,
    headers: { "Content-Type": "application/pdf", "Content-Disposition": 'inline; filename="paper.pdf"', "Content-Length": "4096" },
  });
  let lb = openMediaLightbox({
    items: [{ id: 77, kind: "image", is_image: true, inferred: true, url: "/api/media/77/raw" }],
    index: 0,
    srcOf: (m) => m.url,
  });
  const img = query("img.iv-img");
  assert.ok(img, "inferred item starts as image");
  img.dispatchEvent({ type: "error" });
  await tick();
  assert.ok(query("iframe.iv-pdf"), "promoted to PDF iframe after HEAD application/pdf");
  assert.equal(query(".iv-pdf-size").textContent, "4.0 KB");
  lb.close();

  // 2. Extensionless /api/media/88/raw with kind="file" probes HEAD and promotes application/pdf.
  reset();
  lb = openMediaLightbox({
    items: [{ id: 88, kind: "file", is_image: false, url: "/api/media/88/raw", raw_url: "/api/media/88/raw", caption: "Attachment" }],
    index: 0,
    srcOf: (m) => m.raw_url,
  });
  assert.ok(query(".iv-doc-loading"));
  await tick();
  assert.ok(query("iframe.iv-pdf"), "extensionless /api/media/N/raw promotes to PDF iframe");
  lb.close();

  // 3. Stale HEAD response is ignored if the user switches items or closes.
  reset();
  let resolveHead;
  fetchImpl = () => new Promise((resolve) => { resolveHead = resolve; });
  lb = openMediaLightbox({
    items: [
      { id: 91, kind: "pdf", url: "/api/media/91/raw", caption: "slow.pdf" },
      { id: 92, kind: "file", url: "assets/app.apk", raw_url: "/api/media/92/raw", caption: "app.apk" },
    ],
    index: 0,
    srcOf: (m) => m.raw_url || m.url,
  });
  lb.show(1);
  assert.ok(query(".iv-file"), "switched to plain file card");
  resolveHead(headResp({ ok: true, headers: { "Content-Type": "application/pdf", "Content-Disposition": "inline" } }));
  await tick();
  assert.equal(query("iframe.iv-pdf"), null, "stale PDF HEAD never overwrites active slide");
  lb.close();
});

test("callers preserve PDF kind across feed-media, simple-home, inspector, needs-ui, and session-workspace", async () => {
  const read = (rel) => readFile(new URL(`../../ark_studio/web/js/${rel}`, import.meta.url), "utf8");
  const feedMedia = await read("feed/feed-media.js");
  assert.match(feedMedia, /const PDF_EXT_RE = \/\\\.pdf/);
  assert.match(feedMedia, /isPdf \? "pdf" : "file"/);
  assert.match(await read("views/simple-home.js"), /m\.isPdf \? "pdf" : mediaLightboxKind\(m\)/);
  assert.match(await read("inspector.js"), /isImageItem\(m\) \? "image" : mediaLightboxKind\(m\)/);
  assert.match(await read("needs-ui.js"), /previewKind\(item\) \|\| mediaLightboxKind\(item\)/);
  const sw = await read("session-workspace.js");
  assert.match(sw, /if \(kind === "pdf"\)/);
  assert.match(sw, /sessionArtifactUrl\(selectedId, entry\.path, true, \{ inline: true \}\)/);
  assert.match(sw, /openMediaLightbox\(\{/);
});
