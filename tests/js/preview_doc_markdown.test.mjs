// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Markdown / plain-text attachment rendering in openMediaLightbox (T-0819).
// Run: node --experimental-vm-modules --test tests/js/preview_doc_markdown.test.mjs
//
// image-viewer.js renders Markdown with dom.js richText (DOMPurify + marked,
// which need a real browser DOM), so image-viewer.js runs here in a VM with a
// small DOM and a stubbed richText that builds the same .rich container.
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
  get isConnected() {
    let cur = this;
    while (cur) {
      if (cur === doc.body || cur === doc.documentElement) return true;
      cur = cur.parentNode;
    }
    return false;
  }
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
const win = {
  location: { origin: "http://127.0.0.1:8891", href: "http://127.0.0.1:8891/#/home" },
  addEventListener() {}, removeEventListener() {},
  open() { return null; },
};
let fetchImpl = async () => { throw new Error("unexpected fetch"); };
const context = vm.createContext({
  document: doc,
  window: win,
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
  "./dom.js": `
    export function registerImageLightbox() {}
    export function richText(text, opts = {}) {
      const root = document.createElement("div");
      root.className = "rich";
      if (opts.project) root.dataset.project = String(opts.project);
      for (const line of String(text || "").split(/\\n+/).filter((l) => l.trim())) {
        const m = /^(#{1,6})\\s+(.*)$/.exec(line);
        const el = document.createElement(m ? "h" + m[1].length : "p");
        el.textContent = m ? m[2] : line;
        root.appendChild(el);
      }
      return root;
    }
  `,
  "./i18n.js": 'export const t = (key) => ({ "action.loading": "Loading…", "action.open": "Open", "editor.open_in_editor": "Open in Editor" }[key] || key);',
  "./icons.js": "export const icon = () => null;",
  "./context-menu.js": "export const contextMenuOpen = () => false; export function openContextMenu() {}",
  "./image-copy.js": "export function attachImageContextMenu() {} export function copyImageLink() {} export function openImageInNewTab() {}",
  "./download-link.js": 'export function nameFromUrl() { return ""; } export function saveDownload() {} export function saveDownloadAs() {}',
  "./xmind-preview.js": "export const isXmindItem = () => false; export function renderXmindLightboxStage() {}",
  "./media-ext.js": `
    export function fileExtensionInfo(media = {}) {
      const m = /\\.([a-z][a-z0-9]{0,7})$/i.exec(String(media.url || media.caption || "").split(/[?#]/)[0]);
      const ext = m ? m[1].toUpperCase() : "";
      return { ext, label: ext || "FILE", kind: "file" };
    }
  `,
};
const cache = new Map();
async function loadModule(spec) {
  const key = STUBS[spec] ? `stub:${spec}` : spec;
  if (cache.has(key)) return cache.get(key);
  const source = STUBS[spec]
    ?? await readFile(spec === "./image-viewer.js" ? new URL("image-viewer.js", JS_DIR) : new URL(spec.replace(/^\.\//, ""), JS_DIR), "utf8");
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
const reset = () => { overlayRoot.replaceChildren(); };

const response = (body, contentType = "text/markdown; charset=utf-8", { ok = true } = {}) => ({
  ok,
  status: ok ? 200 : 404,
  headers: { get: (name) => (String(name).toLowerCase() === "content-type" ? contentType : null) },
  text: async () => body,
});

test("markdown attachment renders .iv-doc-preview via richText with a relative same-origin fetch", async () => {
  reset();
  const requests = [];
  fetchImpl = async (url, init) => {
    requests.push({ url: String(url), init });
    return response("# Report\n\nBody **bold**");
  };
  const edited = [];
  const opened = [];
  const lb = openMediaLightbox({
    items: [{ id: 7, kind: "file", url: "reports/F-0272 report.md", raw_url: "/api/media/7/raw", caption: "F-0272 report.md", projectId: "prj_1" }],
    index: 0,
    srcOf: (m) => m.raw_url,
    onOpen: (m) => opened.push(m),
    onEdit: (m) => edited.push(m),
  });
  assert.ok(query(".iv-doc-loading"), "loading state is shown before the text arrives");
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, "http://127.0.0.1:8891/api/media/7/raw", "relative srcOf URL resolves to same-origin");
  assert.equal(requests[0].init.credentials, "same-origin");

  await tick();
  const preview = query(".iv-doc-preview");
  assert.ok(preview, "markdown renders .iv-doc-preview instead of the file badge card");
  assert.ok(preview.classList.contains("iv-doc-markdown"));
  assert.equal(query(".iv-media-stage").getAttribute("data-kind"), "doc");
  const heading = query(".iv-doc-preview .rich h1");
  assert.ok(heading, "richText() output is mounted inside the preview");
  assert.equal(heading.textContent, "Report");
  assert.equal(query(".iv-doc-preview .rich").dataset.project, "prj_1");
  assert.equal(query(".iv-file"), null, "the old MD file card is gone");

  const openBtn = query(".iv-media-overlay .iv-open");
  assert.ok(openBtn, "header Open button is present");
  assert.equal(openBtn.getAttribute("title"), "Open in Editor");
  openBtn.dispatchEvent({ type: "click" });
  assert.equal(edited.length, 1, "Open calls onEdit with the item");
  assert.equal(edited[0].id, 7);
  assert.equal(opened.length, 0, "onOpen browser fallback is not called");
  assert.equal(query(".iv-media-overlay"), null, "the lightbox closes before opening the Editor");
  lb.close();
});

test("plain text attachments render preformatted and failures fall back to the file card", async () => {
  reset();
  fetchImpl = async () => response("line one\nline two", "text/plain; charset=utf-8");
  let lb = openMediaLightbox({
    items: [{ id: 8, kind: "file", url: "logs/run.log", raw_url: "/api/media/8/raw", caption: "run.log" }],
    index: 0, srcOf: (m) => m.raw_url, onEdit: () => {},
  });
  await tick();
  const pre = query(".iv-doc-preview.iv-doc-text .iv-doc-pre");
  assert.ok(pre, "text attachment renders inside .iv-doc-preview .iv-doc-pre");
  assert.ok(pre.textContent.includes("line two"));
  lb.close();

  for (const stub of [
    () => response("not found", "text/plain", { ok: false }),
    () => response("", "text/markdown; charset=utf-8"),
    () => response("binary\u0000data", "text/markdown; charset=utf-8"),
    () => response("<html>", "image/png"),
    () => { throw new Error("network down"); },
  ]) {
    reset();
    fetchImpl = async () => stub();
    lb = openMediaLightbox({
      items: [{ id: 9, kind: "file", url: "notes/empty.md", raw_url: "/api/media/9/raw", caption: "empty.md" }],
      index: 0, srcOf: (m) => m.raw_url, onEdit: () => {},
    });
    await tick();
    assert.equal(query(".iv-doc-preview"), null, "no broken preview on failure");
    assert.ok(query(".iv-file"), "falls back to the file card");
    lb.close();
  }
});

test("stale markdown fetches are dropped after switching items or closing", async () => {
  reset();
  const resolvers = [];
  fetchImpl = () => new Promise((resolve) => { resolvers.push(resolve); });
  const lb = openMediaLightbox({
    items: [
      { id: 11, kind: "file", url: "docs/slow.md", raw_url: "/api/media/11/raw", caption: "slow.md" },
      { id: 12, kind: "file", url: "assets/app.apk", raw_url: "/api/media/12/raw", caption: "app.apk" },
    ],
    index: 0, srcOf: (m) => m.raw_url, onEdit: () => {},
  });
  assert.ok(query(".iv-doc-loading"));
  lb.show(1);
  assert.ok(query(".iv-file"), "second item is a plain file card");
  resolvers[0](response("# Stale markdown"));
  await tick();
  assert.equal(query(".iv-doc-preview"), null, "the old item's markdown never overwrites the current stage");
  assert.equal(resolvers.length, 1, "switching did not fetch the non-document item");
  lb.close();

  reset();
  fetchImpl = () => new Promise((resolve) => { resolvers.push(resolve); });
  const closing = openMediaLightbox({
    items: [{ id: 13, kind: "file", url: "docs/closed.md", raw_url: "/api/media/13/raw", caption: "closed.md" }],
    index: 0, srcOf: (m) => m.raw_url, onEdit: () => {},
  });
  closing.close();
  resolvers[1](response("# Late markdown"));
  await tick();
  assert.equal(query(".iv-media-overlay"), null, "a closed lightbox never reappears");
});

test("media lightbox callers with ctx.openInEditor pass onEdit", async () => {
  const read = (rel) => readFile(new URL(`../../ark_studio/web/js/${rel}`, import.meta.url), "utf8");
  assert.match(await read("inspector.js"), /onEdit: ctx\.openInEditor \? \(m\) => openMediaInEditor\(m, \{ preview: true \}\) : undefined/);
  const needs = await read("needs-ui.js");
  assert.match(needs, /import \{ mediaSource \} from "\.\/editor-media\.js";/);
  assert.match(needs, /onEdit: ctx\?\.openInEditor \? \(m\) => ctx\.openInEditor\(mediaSource\(m, null\), \{ preview: true \}\) : undefined/);
  assert.match(needs, /openMediaAnchor\(anchor, ctx\)/);
  assert.match(await read("views/simple-home.js"), /onEdit: pCtx\?\.openInEditor \? \(m\) => pCtx\.openInEditor\(mediaSource\(m, null\), \{ preview: true \}\) : undefined/);
  const split = await read("split-layout-ui.js");
  assert.match(split, /import \{ mediaSource, mediaPreviewable \} from "\.\/editor-media\.js";/);
  assert.match(split, /renderMediaWidget\(container, targetUnit, ctx\)/);
  assert.match(split, /onEdit: ctx\?\.openInEditor \? \(m\) => ctx\.openInEditor\(mediaSource\(m, unit\), \{ preview: true \}\) : undefined/);
  assert.match(await read("graph.js"), /onEdit: this\.opts\.onMediaEditor \? \(item\) => this\.opts\.onMediaEditor\(item, node\) : undefined/);
});

test("HTML attachments render directly in an isolated sandboxed iframe with preview/source toggle (T-0900)", async () => {
  reset();
  const htmlText = "<!doctype html><html><body><h1>Weekly Report</h1><p>Metrics OK</p></body></html>";
  fetchImpl = async () => response(htmlText, "text/html; charset=utf-8");
  const lb = openMediaLightbox({
    items: [{ id: 21, kind: "file", url: "reports/weekly.html", raw_url: "/api/media/21/raw", caption: "周报（HTML）" }],
    index: 0, srcOf: (m) => m.raw_url, onEdit: () => {},
  });
  await tick();

  const wrap = query(".iv-doc-preview.iv-doc-html");
  assert.ok(wrap, "HTML attachment renders inside .iv-doc-preview.iv-doc-html");
  const frame = query("iframe.iv-doc-html-frame");
  assert.ok(frame, "HTML preview uses an iframe by default");
  assert.equal(frame.hidden, false, "iframe preview is visible by default");
  assert.equal(frame.getAttribute("srcdoc"), htmlText, "iframe renders fetched HTML via srcdoc");
  assert.equal(frame.getAttribute("referrerpolicy"), "no-referrer");
  const sandbox = String(frame.getAttribute("sandbox") || "");
  assert.ok(sandbox.includes("allow-scripts"), "sandbox allows interactive scripts");
  assert.ok(!sandbox.includes("allow-same-origin"), "sandbox must NEVER grant allow-same-origin");
  assert.ok(!sandbox.includes("allow-top-navigation"), "sandbox must NEVER grant allow-top-navigation");

  const srcWrap = query(".iv-doc-html-source");
  assert.equal(srcWrap.hidden, true, "raw HTML source is hidden by default");
  const srcBtn = query('[data-iv-html-mode="source"]');
  const previewBtn = query('[data-iv-html-mode="preview"]');
  assert.equal(previewBtn.getAttribute("aria-pressed"), "true");
  assert.equal(srcBtn.getAttribute("aria-pressed"), "false");

  // Toggle to source view and back to rendered preview.
  srcBtn.dispatchEvent({ type: "click" });
  assert.equal(frame.hidden, true);
  assert.equal(srcWrap.hidden, false);
  assert.ok(srcWrap.textContent.includes("<h1>Weekly Report</h1>"));
  assert.equal(srcBtn.getAttribute("aria-pressed"), "true");

  previewBtn.dispatchEvent({ type: "click" });
  assert.equal(frame.hidden, false);
  assert.equal(srcWrap.hidden, true);
  assert.equal(previewBtn.getAttribute("aria-pressed"), "true");

  // Closing the lightbox strips srcdoc to release sandboxed resources.
  lb.close();
  assert.equal(frame.getAttribute("srcdoc"), null, "iframe srcdoc cleared on close");
});

test("text/html response sniffing renders HTML preview even for generic .txt fallback URL", async () => {
  reset();
  const htmlText = "<!doctype html><html><body><p>Sniffed HTML</p></body></html>";
  fetchImpl = async () => response(htmlText, "text/html; charset=utf-8");
  const lb = openMediaLightbox({
    items: [{ id: 22, kind: "file", url: "/api/media/22/raw", raw_url: "/api/media/22/raw", mime: "text/html", caption: "周报（HTML，中文版）" }],
    index: 0, srcOf: (m) => m.raw_url, onEdit: () => {},
  });
  await tick();
  assert.ok(query("iframe.iv-doc-html-frame"), "HTML MIME renders directly in sandboxed iframe");
  assert.equal(query(".iv-doc-preview.iv-doc-text"), null, "must not fall back to raw code pre");
  lb.close();
});
