// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

// Minimal DOM & browser globals so web/js modules can be imported and exercised in Node.
function installBrowserEnv() {
  const store = new Map();
  const sessStore = new Map();
  const makeStorage = (map) => ({
    getItem: (k) => (map.has(String(k)) ? map.get(String(k)) : null),
    setItem: (k, v) => map.set(String(k), String(v)),
    removeItem: (k) => map.delete(String(k)),
    clear: () => map.clear(),
  });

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
      for (const k of kids) {
        if (k == null || k === false) continue;
        this.appendChild(k instanceof FakeNode ? k : new FakeText(String(k)));
      }
    }
    removeChild(child) {
      const i = this.childNodes.indexOf(child);
      if (i >= 0) {
        this.childNodes.splice(i, 1);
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
    set textContent(v) { this.nodeValue = String(v); }
  }

  class FakeClassList {
    constructor(el) { this.el = el; }
    _set() { return new Set(String(this.el._className || "").split(/\s+/).filter(Boolean)); }
    _save(s) { this.el._className = [...s].join(" "); }
    add(...xs) { const s = this._set(); xs.forEach((x) => s.add(x)); this._save(s); }
    remove(...xs) { const s = this._set(); xs.forEach((x) => s.delete(x)); this._save(s); }
    contains(x) { return this._set().has(x); }
    toggle(x, force) {
      const s = this._set();
      const on = force === undefined ? !s.has(x) : Boolean(force);
      if (on) s.add(x); else s.delete(x);
      this._save(s);
      return on;
    }
  }

  function matchesSimple(el, sel) {
    if (el.nodeType !== 1) return false;
    return sel.split(",").some((part) => {
      const tokens = part.trim().split(/\s+/).filter(Boolean);
      if (!tokens.length) return false;
      const matchOne = (node, tok) => {
        if (!node || node.nodeType !== 1) return false;
        let rest = tok;
        const tagMatch = /^[a-z0-9-]+/i.exec(rest);
        if (tagMatch) {
          if (node.localName !== tagMatch[0].toLowerCase()) return false;
          rest = rest.slice(tagMatch[0].length);
        }
        const clsRe = /\.([a-z0-9_-]+)/gi;
        let m;
        while ((m = clsRe.exec(rest))) {
          if (!node.classList.contains(m[1])) return false;
        }
        const attrRe = /\[([a-z0-9_-]+)(?:="([^"]*)")?\]/gi;
        while ((m = attrRe.exec(rest))) {
          const val = node.getAttribute(m[1]);
          if (m[2] !== undefined ? val !== m[2] : val === null) return false;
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
      this.style = { setProperty: (k, v) => { this[k] = v; }, removeProperty: (k) => { delete this[k]; } };
      this.listeners = {};
      this.hidden = false;
      this.disabled = false;
      this.tabIndex = 0;
      this.readyState = 0;
      this.currentTime = 0;
      this.paused = false;
      this.loadedCalls = 0;
      this.pausedCalls = 0;
      this.playCalls = 0;
    }
    get className() { return this._className; }
    set className(v) { this._className = String(v || ""); }
    get children() { return this.childNodes.filter((n) => n.nodeType === 1); }
    get textContent() { return this.childNodes.map((n) => n.textContent).join(""); }
    set textContent(v) { this.replaceChildren(new FakeText(String(v ?? ""))); }
    setAttribute(k, v) {
      const key = String(k);
      this.attrs[key] = String(v);
      if (key === "class") this._className = String(v);
      if (key === "id") this.id = String(v);
      if (key.startsWith("data-")) {
        const camel = key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
        this.dataset[camel] = String(v);
      }
    }
    getAttribute(k) {
      const key = String(k);
      if (key === "class") return this._className;
      if (key.startsWith("data-")) {
        const camel = key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
        if (camel in this.dataset) return String(this.dataset[camel]);
      }
      return key in this.attrs ? this.attrs[key] : null;
    }
    hasAttribute(k) { return this.getAttribute(k) !== null; }
    removeAttribute(k) {
      const key = String(k);
      delete this.attrs[key];
      if (key.startsWith("data-")) {
        const camel = key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
        delete this.dataset[camel];
      }
    }
    addEventListener(type, fn, opts) {
      (this.listeners[type] ||= []).push({ fn, once: Boolean(opts?.once) });
    }
    removeEventListener(type, fn) {
      if (!this.listeners[type]) return;
      this.listeners[type] = this.listeners[type].filter((x) => x.fn !== fn);
    }
    dispatchEvent(event) {
      const list = [...(this.listeners[event.type] || [])];
      for (const entry of list) {
        if (entry.once) this.removeEventListener(event.type, entry.fn);
        entry.fn.call(this, event);
      }
      return true;
    }
    matches(sel) { return matchesSimple(this, sel); }
    closest(sel) {
      let cur = this;
      while (cur) {
        if (cur.matches?.(sel)) return cur;
        cur = cur.parentElement;
      }
      return null;
    }
    querySelectorAll(sel) {
      const out = [];
      const walk = (node) => {
        for (const child of node.childNodes) {
          if (child.nodeType === 1) {
            if (child.matches(sel)) out.push(child);
            walk(child);
          }
        }
      };
      walk(this);
      return out;
    }
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
    pause() { this.paused = true; this.pausedCalls += 1; }
    play() { this.paused = false; this.playCalls += 1; return Promise.resolve(); }
    load() { this.loadedCalls += 1; }
    focus() {}
    blur() {}
    getBoundingClientRect() { return { left: 0, top: 0, right: 200, bottom: 200, width: 200, height: 200 }; }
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
  const winListeners = {};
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
    createElementNS: (_ns, tag) => new FakeElement(tag),
    createTextNode: (text) => new FakeText(text),
    getElementById: (id) => (id === "overlay-root" ? overlayRoot : htmlEl.querySelectorAll("*").find((e) => e.id === id) || null),
    querySelector: (sel) => htmlEl.querySelector(sel),
    querySelectorAll: (sel) => htmlEl.querySelectorAll(sel),
    addEventListener: (type, fn) => { (docListeners[type] ||= []).push(fn); },
    removeEventListener: (type, fn) => { if (docListeners[type]) docListeners[type] = docListeners[type].filter((x) => x !== fn); },
    dispatchEvent: (ev) => { for (const fn of [...(docListeners[ev.type] || [])]) fn(ev); return true; },
  };

  const win = {
    location: { origin: "http://127.0.0.1:8891", href: "http://127.0.0.1:8891/#/myboard", hash: "#/myboard" },
    addEventListener: (type, fn) => { (winListeners[type] ||= []).push(fn); },
    removeEventListener: (type, fn) => { if (winListeners[type]) winListeners[type] = winListeners[type].filter((x) => x !== fn); },
    dispatchEvent: (ev) => { for (const fn of [...(winListeners[ev.type] || [])]) fn(ev); return true; },
    open: () => null,
    innerWidth: 1440,
    innerHeight: 900,
  };

  globalThis.Node = FakeNode;
  globalThis.Element = FakeElement;
  globalThis.document = doc;
  globalThis.window = win;
  globalThis.location = win.location;
  globalThis.localStorage = makeStorage(store);
  globalThis.sessionStorage = makeStorage(sessStore);
  globalThis.addEventListener = win.addEventListener;
  globalThis.removeEventListener = win.removeEventListener;
  globalThis.getComputedStyle = () => ({ getPropertyValue: () => "" });
  globalThis.matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} });
  globalThis.requestAnimationFrame = (fn) => setTimeout(fn, 0);
  globalThis.CSS = { escape: (s) => String(s).replace(/([^a-zA-Z0-9_-])/g, "\\$1") };
  globalThis.CustomEvent ||= class CustomEvent {
    constructor(type, init = {}) { this.type = type; this.detail = init.detail; this.cancelable = Boolean(init.cancelable); }
  };
  globalThis.Event ||= class Event {
    constructor(type) { this.type = type; }
  };

  return { doc, win, overlayRoot, store, sessStore };
}

const env = installBrowserEnv();

const apiMod = await import("../../ark_studio/web/js/api.js");
const domMod = await import("../../ark_studio/web/js/dom.js");
const imageViewerMod = await import("../../ark_studio/web/js/image-viewer.js");
const needsUiMod = await import("../../ark_studio/web/js/needs-ui.js");
const boardUiMod = await import("../../ark_studio/web/js/board-ui.js");
const { MOBILE_TOKEN_STORAGE_KEY, MOBILE_PERMISSION_STORAGE_KEY } = await import("../../ark_studio/web/js/mobile-core.js");

test("mediaUrl handles Windows drive paths, file://, media:id, raw_url with ?ark_project=, and external URLs", () => {
  apiMod.clearMobileToken();
  apiMod.setTabProject("prj_active");

  // Windows path with scoped raw_url must use raw_url and preserve ?ark_project=
  assert.equal(
    apiMod.mediaUrl({ url: "E:\\repo\\video.mp4", raw_url: "/api/media/7/raw?ark_project=prj_other" }),
    "http://127.0.0.1:8891/api/media/7/raw?ark_project=prj_other",
  );
  // file:// URL with scoped raw_url must use raw_url
  assert.equal(
    apiMod.mediaUrl({ url: "file:///E:/runs/demo.mp4", raw_url: "/api/media/8/raw?ark_project=prj_other" }),
    "http://127.0.0.1:8891/api/media/8/raw?ark_project=prj_other",
  );
  // media:42 shorthand with raw_url must use raw_url
  assert.equal(
    apiMod.mediaUrl({ url: "media:42", raw_url: "/api/media/42/raw?ark_project=prj_other" }),
    "http://127.0.0.1:8891/api/media/42/raw?ark_project=prj_other",
  );
  // External https:// URL stays untouched
  assert.equal(
    apiMod.mediaUrl({ url: "https://cdn.example.com/clip.mp4", raw_url: "/api/media/9/raw" }),
    "https://cdn.example.com/clip.mp4",
  );
  // data: and blob: stay untouched
  assert.equal(apiMod.mediaUrl({ url: "data:image/png;base64,AAA" }), "data:image/png;base64,AAA");
  assert.equal(apiMod.mediaUrl({ url: "blob:http://127.0.0.1:8891/abc" }), "blob:http://127.0.0.1:8891/abc");
});

test("authenticatedUrl always sets ark_project when explicit project or paired mobile_token is present", () => {
  apiMod.setTabProject("prj_tab");
  apiMod.setMobileToken("mob_tok_123");

  // Explicit { project } overrides tabProject even with mobile_token
  const u1 = new URL(apiMod.authenticatedUrl("/api/media/5/raw", { project: "prj_card" }));
  assert.equal(u1.searchParams.get("mobile_token"), "mob_tok_123");
  assert.equal(u1.searchParams.get("ark_project"), "prj_card");

  // Omitting project still sets tabProject even when mobile_token is present
  const u2 = new URL(apiMod.authenticatedUrl("/api/media/5/raw"));
  assert.equal(u2.searchParams.get("mobile_token"), "mob_tok_123");
  assert.equal(u2.searchParams.get("ark_project"), "prj_tab");

  // Existing ?ark_project= is preserved when project option is omitted
  const u3 = new URL(apiMod.authenticatedUrl("/api/media/5/raw?ark_project=prj_other"));
  assert.equal(u3.searchParams.get("mobile_token"), "mob_tok_123");
  assert.equal(u3.searchParams.get("ark_project"), "prj_other");

  apiMod.clearMobileToken();
});

test("projectApi(pid).unit and .unitReview scope nested media URLs to pid", async () => {
  apiMod.clearMobileToken();
  apiMod.setTabProject("prj_tab");
  const seenHeaders = [];
  const origFetch = globalThis.fetch;
  globalThis.fetch = async (url, init = {}) => {
    seenHeaders.push({ url: String(url), project: init.headers?.["X-ARK-Project"] });
    const body = String(url).endsWith("/review")
      ? {
        uid: "T-1",
        media_new: [{ id: 11, raw_url: "/api/media/11/raw", thumb_url: "/api/media/11/thumb", poster_url: "/api/media/11/thumb" }],
        anchors: [{ kind: "media", media_item: { id: 12, raw_url: "/api/media/12/raw" } }],
      }
      : {
        unit: {
          uid: "T-1",
          media: [{ id: 9, raw_url: "/api/media/9/raw", poster_url: "/api/media/9/thumb" }],
        },
      };
    return {
      ok: true,
      status: 200,
      headers: { get: () => "application/json" },
      text: async () => JSON.stringify(body),
    };
  };
  try {
    const pApi = apiMod.projectApi("prj_other");
    const u = await pApi.unit("T-1");
    assert.equal(u.unit.media[0].raw_url, "/api/media/9/raw?ark_project=prj_other");
    assert.equal(u.unit.media[0].poster_url, "/api/media/9/thumb?ark_project=prj_other");

    const r = await pApi.unitReview("T-1");
    assert.equal(r.media_new[0].raw_url, "/api/media/11/raw?ark_project=prj_other");
    assert.equal(r.media_new[0].thumb_url, "/api/media/11/thumb?ark_project=prj_other");
    assert.equal(r.anchors[0].media_item.raw_url, "/api/media/12/raw?ark_project=prj_other");
    assert.deepEqual(seenHeaders.map((h) => h.project), ["prj_other", "prj_other"]);
  } finally {
    globalThis.fetch = origFetch;
  }
});

test("openMediaLightbox releases <video> streams on switch and close; openMediaAnchor seeks & stops", () => {
  env.overlayRoot.replaceChildren();
  const openedUrls = [];
  const origOpen = env.win.open;
  env.win.open = (url) => { openedUrls.push(url); };

  try {
    // 1. Lightbox video cleanup on show() and close()
    const lb = imageViewerMod.openMediaLightbox({
      items: [
        { kind: "video", url: "http://127.0.0.1:8891/api/media/1/raw", caption: "first" },
        { kind: "video", url: "http://127.0.0.1:8891/api/media/2/raw", caption: "second" },
      ],
      index: 0,
      title: "Demo",
      srcOf: (it) => it.url,
    });
    const v1 = env.doc.querySelector(".iv-media-overlay video.iv-video");
    assert.ok(v1, "first video is queryable via .iv-media-overlay video.iv-video");
    assert.equal(v1.getAttribute("src"), "http://127.0.0.1:8891/api/media/1/raw");

    // Switching item must pause, strip src, and call load() on v1
    lb.show(1);
    assert.equal(v1.pausedCalls >= 1, true);
    assert.equal(v1.getAttribute("src"), null);
    assert.equal(v1.loadedCalls >= 1, true);

    const v2 = env.doc.querySelector(".iv-media-overlay video.iv-video");
    assert.ok(v2 && v2 !== v1);
    // Closing must release v2 too
    lb.close();
    assert.equal(v2.pausedCalls >= 1, true);
    assert.equal(v2.getAttribute("src"), null);
    assert.equal(v2.loadedCalls >= 1, true);

    // 2. openMediaAnchor matches .iv-media-overlay video, seeks to start, pauses at end, and wires onOpen
    needsUiMod.openMediaAnchor({
      kind: "media",
      start: 12.5,
      end: 18.0,
      media_item: {
        kind: "video",
        url: "C:\\clip.mp4",
        raw_url: "/api/media/33/raw?ark_project=prj_v",
        caption: "Anchor clip",
      },
    });
    const anchorVideo = env.doc.querySelector(".iv-media-overlay video.iv-video");
    assert.ok(anchorVideo, "openMediaAnchor opens video inside .iv-media-overlay");
    assert.equal(anchorVideo.getAttribute("src"), "http://127.0.0.1:8891/api/media/33/raw?ark_project=prj_v");

    // Simulate metadata loaded -> seeks to 12.5 and plays
    anchorVideo.readyState = 1;
    anchorVideo.dispatchEvent({ type: "loadedmetadata" });
    assert.equal(anchorVideo.currentTime, 12.5);
    assert.equal(anchorVideo.playCalls >= 1, true);

    // Simulate playback reaching end -> pauses
    anchorVideo.currentTime = 18.2;
    anchorVideo.dispatchEvent({ type: "timeupdate" });
    assert.equal(anchorVideo.paused, true);

    // Lightbox Open, Download, and Save As buttons exist and work
    const openBtn = env.doc.querySelector(".iv-media-overlay .iv-open");
    const dlBtn = env.doc.querySelector(".iv-media-overlay .iv-dl");
    const saveAsBtn = env.doc.querySelector(".iv-media-overlay .iv-save-as");
    assert.ok(openBtn, "openMediaAnchor wires onOpen button");
    assert.ok(dlBtn, "openMediaLightbox renders Download button");
    assert.ok(saveAsBtn, "openMediaLightbox renders Save as button");
    openBtn.dispatchEvent({ type: "click" });
    assert.deepEqual(openedUrls, ["http://127.0.0.1:8891/api/media/33/raw?ark_project=prj_v"]);

    // mediaFilename extracts clean extension-bearing names and sanitizes edge cases
    assert.equal(imageViewerMod.mediaFilename({ kind: "video", url: "C:\\clip.mp4", raw_url: "/api/media/33/raw", caption: "Anchor clip" }), "clip.mp4");
    assert.equal(imageViewerMod.mediaFilename({ kind: "video", url: "/api/media/33/raw", caption: "Demo Clip" }), "Demo Clip.mp4");
    assert.equal(imageViewerMod.mediaFilename({ kind: "video", url: "/api/media/33/raw", caption: "Demo v1.0" }), "Demo v1.0.mp4");
    assert.equal(imageViewerMod.mediaFilename({ kind: "pdf", url: "/api/media/33/raw", caption: "report 2026.12" }), "report 2026.12.pdf");
    assert.equal(imageViewerMod.mediaFilename({ kind: "file", url: "/api/media/5/raw", caption: "app-release.apk" }), "app-release.apk");
    assert.equal(imageViewerMod.mediaFilename({ kind: "file", url: "https://example.com" }), "download");
    assert.equal(imageViewerMod.mediaFilename({ kind: "file", url: "https://example.com", caption: "Bookmark" }), "Bookmark");
    assert.equal(imageViewerMod.mediaFilename({ kind: "file", url: "https://ark.test/files/foo%2Fbar%3Abaz.pdf" }), "foo_bar_baz.pdf");
    assert.equal(imageViewerMod.mediaFilename({ kind: "image", url: "data:image/svg+xml;charset=utf-8,%3Csvg%3E%3C/svg%3E", caption: "Diagram v2.0" }), "Diagram v2.0.svg");
    assert.equal(imageViewerMod.mediaFilename({ kind: "image", url: "data:image/jpeg;base64,/9j/4AAQ" }), "media.jpg");
    assert.equal(imageViewerMod.mediaFilename({ kind: "image", url: "data:image/webp;base64,UklG", caption: "Preview" }), "Preview.webp");

    // Right-clicking <video> inside lightbox opens custom ARK context menu with Direct download, Save as, and Loop
    let ctxPrevented = false;
    anchorVideo.dispatchEvent({
      type: "contextmenu",
      clientX: 100,
      clientY: 120,
      preventDefault() { ctxPrevented = true; },
      stopPropagation() {},
    });
    assert.equal(ctxPrevented, true, "video right-click prevents default native WebView menu");
    const menu = env.doc.querySelector(".media-context-menu");
    assert.ok(menu, "video right-click opens ARK media context menu");
    const menuIds = menu.querySelectorAll("button").map((b) => b.getAttribute("data-menu-id"));
    assert.ok(menuIds.includes("media-download") && menuIds.includes("media-save-as") && menuIds.includes("media-loop"),
      `unexpected video context menu items: ${JSON.stringify(menuIds)}`);
    // Toggling loop updates video.loop
    const loopBtn = menu.querySelectorAll("button").find((b) => b.getAttribute("data-menu-id") === "media-loop");
    assert.equal(Boolean(anchorVideo.loop), false);
    loopBtn.dispatchEvent({ type: "click", stopPropagation() {} });
    assert.equal(Boolean(anchorVideo.loop), true);

    env.doc.querySelector(".iv-overlay")?.__ivClose?.();
  } finally {
    env.win.open = origOpen;
  }
});

test("projectCtx opens same-project units with revealPane:true, refreshes permission & read_only, and forwards afterOpen", async () => {
  boardUiMod.clearProjectCtxs();
  apiMod.clearMobileToken();

  const openUnitCalls = [];
  const switchCalls = [];
  const baseCtx = {
    S: {
      project: { id: "prj_a", name: "Project A" },
      projects: [{ id: "prj_a", name: "Project A" }, { id: "prj_b", name: "Project B" }],
      session: { user: "alice" },
    },
    toast: () => {},
    syncNeedsBadge: () => {},
    openUnit: (uid, anchor, opts) => openUnitCalls.push({ uid, anchor, opts }),
    switchProject: async (project, opts) => switchCalls.push({ project, opts }),
  };

  // Same-project openUnit must pass revealPane: true so immersive #/myboard reveals the Inspector
  const pA = boardUiMod.projectCtx(baseCtx, { id: "prj_a", name: "Project A", may_review: true });
  assert.equal(pA.S.session.project_permission, "write");
  pA.openUnit("T-0001", { x: 10, y: 20 }, { readOnly: true });
  assert.deepEqual(openUnitCalls, [{ uid: "T-0001", anchor: { x: 10, y: 20 }, opts: { revealPane: true, readOnly: true } }]);

  // Refresh permission on subsequent projectCtx() calls
  const pA2 = boardUiMod.projectCtx(baseCtx, { id: "prj_a", name: "Project A", may_review: false });
  assert.equal(pA2, pA);
  assert.equal(pA2.S.session.project_permission, "read");

  // Mobile read_only forces project_permission = "read" even when may_review !== false
  localStorage.setItem(MOBILE_TOKEN_STORAGE_KEY, "tok");
  localStorage.setItem(MOBILE_PERMISSION_STORAGE_KEY, "read_only");
  const pAReadOnly = boardUiMod.projectCtx(baseCtx, { id: "prj_a", name: "Project A", may_review: true });
  assert.equal(pAReadOnly.S.session.project_permission, "read");
  apiMod.clearMobileToken();

  // Cross-project openProject forwards opts (including afterOpen) and resolves project name
  const afterOpen = () => {};
  const pB = boardUiMod.projectCtx(baseCtx, { id: "prj_b", name: "Project B", may_review: true });
  await pB.openProject("prj_b", "#/execute/sessions", { afterOpen });
  assert.equal(switchCalls.length, 1);
  assert.deepEqual(switchCalls[0].project, { id: "prj_b", name: "Project B" });
  assert.equal(switchCalls[0].opts.targetHash, "#/execute/sessions");
  assert.equal(switchCalls[0].opts.afterOpen, afterOpen);

  // Account switch clears cached projectCtxs
  const baseBob = { ...baseCtx, S: { ...baseCtx.S, session: { user: "bob" } } };
  const pABob = boardUiMod.projectCtx(baseBob, { id: "prj_a", name: "Project A", may_review: true });
  assert.notEqual(pABob, pA);
});

test("h() sets muted and playsInline as DOM properties on video elements", () => {
  const v = domMod.h("video", { muted: true, playsInline: true, src: "/api/media/1/raw" });
  assert.equal(v.muted, true);
  assert.equal(v.playsInline, true);
  assert.equal(v.getAttribute("muted"), "");
  assert.equal(v.getAttribute("playsinline"), "");
});

test("completeness checks: app.js myboard fast path, non-destructive refresh, and backend detach/concurrency", () => {
  const appSrc = readFileSync(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  const mediaGo = readFileSync(new URL("../../ark_studio/server/internal/server/media.go", import.meta.url), "utf8");
  const thumbGo = readFileSync(new URL("../../ark_studio/server/internal/server/media_thumb.go", import.meta.url), "utf8");
  const needsSrc = readFileSync(new URL("../../ark_studio/web/js/needs-ui.js", import.meta.url), "utf8");

  assert.match(appSrc, /S\.tab === "chat" \|\| S\.tab === "editor" \|\| S\.tab === "myboard"/);
  assert.match(appSrc, /else if \(S\.tab === "myboard"\)/);
  assert.match(needsSrc, /onOpen: openLightboxMedia/);
  assert.doesNotMatch(needsSrc, /v\.closest\("\[class\*='lightbox'\]"\)/);
  assert.match(mediaGo, /c\.detachFromRequestLimits\(\)/);
  assert.match(thumbGo, /thumbConcurrency\s*=\s*4/);
  assert.match(thumbGo, /thumbSlotWait\s*=/);
});

test("openMediaLightbox prefers onEdit over onOpen for the header and file-card Open buttons and closes first", () => {
  env.overlayRoot.replaceChildren();
  const opened = [];
  const edited = [];
  const item = { id: 5, kind: "file", url: "assets/files/app-release.apk", raw_url: "/api/media/5/raw", caption: "app-release.apk" };
  const openBox = (onEdit) => imageViewerMod.openMediaLightbox({
    items: [item], index: 0, srcOf: (m) => m.raw_url,
    onOpen: (m) => opened.push(m),
    onEdit,
  });

  const lb = openBox((m) => edited.push(m));
  const headerBtn = env.doc.querySelector(".iv-media-overlay .iv-open");
  assert.ok(headerBtn, "header Open button is rendered when onEdit is given");
  assert.ok(env.doc.querySelector(".iv-media-overlay .iv-file"), "unknown file keeps the file card");
  headerBtn.dispatchEvent({ type: "click" });
  assert.equal(edited.length, 1, "header Open calls onEdit");
  assert.equal(edited[0].id, 5);
  assert.equal(opened.length, 0, "onOpen is not called when onEdit is present");
  assert.equal(env.doc.querySelector(".iv-media-overlay"), null, "lightbox closes before opening the editor");
  lb.close();

  openBox((m) => edited.push(m));
  const cardBtn = env.doc.querySelector(".iv-media-overlay .iv-file-open");
  assert.ok(cardBtn, "file-card Open button is rendered when onEdit is given");
  cardBtn.dispatchEvent({ type: "click" });
  assert.equal(edited.length, 2, "file-card Open calls onEdit");
  assert.equal(opened.length, 0);
  assert.equal(env.doc.querySelector(".iv-media-overlay"), null, "file-card Open closes the lightbox");
});
