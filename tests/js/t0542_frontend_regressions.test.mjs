// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0542 / AUD-17 + AUD-18 frontend regressions:
//  - the Token Curve legend context menu imports openDeckMenu/buildAgentItemMenuItems
//  - comment-count updates only touch [data-sf-action="open-comments"], never the
//    inline composer's [data-sf-action="comment"] button.
// Run: node --test tests/js/t0542_frontend_regressions.test.mjs

import assert from "node:assert/strict";
import test from "node:test";

// ---------------------------------------------------------------------------
// Minimal DOM shim (same shape as tests/js/review_group_comments_unified.test.mjs).
// ---------------------------------------------------------------------------
class FakeEvent {
  constructor(type, init = {}) {
    this.type = type;
    this.bubbles = Boolean(init.bubbles);
    this.defaultPrevented = false;
    this.propagationStopped = false;
    this.clientX = init.clientX ?? 0;
    this.clientY = init.clientY ?? 0;
  }
  preventDefault() { this.defaultPrevented = true; }
  stopPropagation() { this.propagationStopped = true; }
}

class FakeNode {
  constructor(nodeType) {
    this.nodeType = nodeType;
    this.parentElement = null;
  }
}

class FakeTextNode extends FakeNode {
  constructor(text) {
    super(3);
    this.nodeValue = String(text);
  }
  get textContent() { return this.nodeValue; }
  set textContent(value) { this.nodeValue = String(value); }
}

class FakeClassList {
  constructor(el) { this.el = el; this.set = new Set(); }
  _sync() { this.el._className = [...this.set].join(" "); }
  setFromString(value) {
    this.set = new Set(String(value || "").trim().split(/\s+/).filter(Boolean));
    this._sync();
  }
  add(...names) { for (const name of names) if (name) this.set.add(name); this._sync(); }
  remove(...names) { for (const name of names) this.set.delete(name); this._sync(); }
  contains(name) { return this.set.has(name); }
  toggle(name, force) {
    const next = force === undefined ? !this.set.has(name) : Boolean(force);
    if (next) this.set.add(name); else this.set.delete(name);
    this._sync();
    return next;
  }
}

function splitTopLevel(selector) {
  const parts = [];
  let depth = 0;
  let start = 0;
  for (let i = 0; i < selector.length; i += 1) {
    const ch = selector[i];
    if (ch === "(" || ch === "[") depth += 1;
    else if (ch === ")" || ch === "]") depth -= 1;
    else if (ch === "," && depth === 0) {
      parts.push(selector.slice(start, i).trim());
      start = i + 1;
    }
  }
  parts.push(selector.slice(start).trim());
  return parts.filter(Boolean);
}

class FakeElement extends FakeNode {
  constructor(tag) {
    super(1);
    this.tagName = String(tag).toUpperCase();
    this.children = [];
    this.childNodes = [];
    this.attributes = new Map();
    this.dataset = {};
    this.style = { setProperty(name, value) { this[name] = String(value); } };
    this.listeners = new Map();
    this.classList = new FakeClassList(this);
    this._className = "";
    this.title = "";
    this.value = "";
    this.disabled = false;
    this.hidden = false;
    this.isConnected = true;
  }
  get className() { return this._className; }
  set className(value) { this.classList.setFromString(value); }
  get firstChild() { return this.childNodes[0] || null; }
  setAttribute(name, value) {
    const next = String(value);
    this.attributes.set(name, next);
    if (name === "class") this.className = next;
    if (name.startsWith("data-")) {
      const key = name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[key] = next;
    }
  }
  getAttribute(name) { return this.attributes.has(name) ? this.attributes.get(name) : null; }
  hasAttribute(name) { return this.attributes.has(name); }
  removeAttribute(name) { this.attributes.delete(name); }
  appendChild(node) {
    if (!node) return node;
    node.parentElement = this;
    this.childNodes.push(node);
    if (node.nodeType === 1) this.children.push(node);
    return node;
  }
  append(...nodes) {
    for (const node of nodes) {
      if (node == null || node === false) continue;
      this.appendChild(node);
    }
  }
  remove() {
    if (!this.parentElement) return;
    this.parentElement.childNodes = this.parentElement.childNodes.filter((n) => n !== this);
    this.parentElement.children = this.parentElement.children.filter((n) => n !== this);
    this.parentElement = null;
    this.isConnected = false;
  }
  contains(node) {
    if (node === this) return true;
    return this.children.some((child) => child.contains?.(node));
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const list = this.listeners.get(type) || [];
    this.listeners.set(type, list.filter((item) => item !== fn));
  }
  dispatchEvent(event) {
    event.target = event.target || this;
    event.currentTarget = this;
    const prop = this[`on${event.type}`];
    if (typeof prop === "function") prop(event);
    for (const fn of [...(this.listeners.get(event.type) || [])]) fn(event);
    return !event.defaultPrevented;
  }
  focus() { this.focused = true; }
  getBoundingClientRect() {
    return { top: 0, left: 0, right: 250, bottom: 120, width: 250, height: 120 };
  }
  get textContent() { return this.childNodes.map((node) => node.textContent).join(""); }
  set textContent(value) {
    this.childNodes = [];
    this.children = [];
    if (value !== "" && value != null) this.appendChild(document.createTextNode(value));
  }
  matches(selector) {
    return splitTopLevel(selector).some((part) => this.matchesSingle(part));
  }
  matchesSingle(selector) {
    let rest = selector.trim();
    const negations = [];
    rest = rest.replace(/:not\(([^)]*)\)/g, (_, inner) => {
      negations.push(inner);
      return "";
    });
    const attrRe = /\[([^\]=]+)(?:="([^"]*)")?\]/g;
    let match;
    while ((match = attrRe.exec(rest))) {
      const actual = this.getAttribute(match[1]);
      if (match[2] === undefined) {
        if (actual === null) return false;
      } else if (actual !== match[2]) {
        return false;
      }
    }
    rest = rest.replace(attrRe, "");
    if (negations.some((inner) => this.matches(inner))) return false;
    const classes = [...rest.matchAll(/\.([a-zA-Z0-9_-]+)/g)].map((item) => item[1]);
    const tag = rest.replace(/\.[a-zA-Z0-9_-]+/g, "").trim();
    if (tag && this.tagName !== tag.toUpperCase()) return false;
    return classes.every((name) => this.classList.contains(name));
  }
  querySelectorAll(selector) {
    const found = [];
    const walk = (el) => {
      for (const child of el.children) {
        if (child.matches(selector)) found.push(child);
        walk(child);
      }
    };
    walk(this);
    return found;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
}

const documentBody = new FakeElement("body");
const documentShim = {
  body: documentBody,
  baseURI: "http://localhost/",
  documentElement: new FakeElement("html"),
  activeElement: documentBody,
  fullscreenElement: null,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeTextNode(text),
  addEventListener: () => {},
  removeEventListener: () => {},
  dispatchEvent: () => true,
  querySelector: () => null,
  querySelectorAll: () => [],
  getElementById: () => null,
};


globalThis.Node = FakeNode;
globalThis.document = documentShim;
globalThis.location = { href: "http://localhost/", search: "", pathname: "/", origin: "http://localhost" };
globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} };
globalThis.window = {
  document: documentShim,
  innerWidth: 1280,
  innerHeight: 800,
  addEventListener: () => {},
  removeEventListener: () => {},
  matchMedia: () => ({ matches: false }),
};
globalThis.getComputedStyle = () => ({ getPropertyValue: () => "" });
globalThis.addEventListener = () => {};
globalThis.removeEventListener = () => {};
globalThis.dispatchEvent = () => true;
globalThis.CustomEvent = FakeEvent;
globalThis.requestAnimationFrame = (fn) => setTimeout(fn, 0);
globalThis.CSS = { escape: (value) => String(value).replace(/["\\]/g, "\\$&") };

// ---------------------------------------------------------------------------
// AUD-17: Token Curve legend right-click must not throw a ReferenceError.
// ---------------------------------------------------------------------------
test("AUD-17: Curve legend context menu resolves openDeckMenu/buildAgentItemMenuItems", async () => {
  const curves = await import("../../ark_studio/web/js/widgets/widget-curves.js");
  const menus = await import("../../ark_studio/web/js/widgets/widget-menus.js");
  assert.equal(typeof curves.buildCurveCanvas, "function");
  assert.equal(typeof menus.buildAgentItemMenuItems, "function");

  const built = curves.buildCurveCanvas({
    ctx: { toast() {} },
    series: [{
      id: "session-1",
      title: "Session 1",
      project_name: "ARK",
      buckets: [1, 2, 3],
      color_index: 0,
      tokens_1h: 6,
    }],
    totals: [1, 2, 3],
    bucketsMeta: [],
    bucketMin: 5,
    windowLabel: "1h",
    touchCurve: true,
    agentBoardMenuItems: () => [],
    onOpenSession: () => {},
  });

  const chip = built.legend?.children?.[0];
  assert.ok(chip, "legend chip should be rendered");
  const event = new FakeEvent("contextmenu", { clientX: 24, clientY: 32 });
  assert.doesNotThrow(() => chip.dispatchEvent(event));
  assert.equal(event.defaultPrevented, true, "the deck menu should open (and prevent the native menu)");
  assert.ok(
    documentBody.children.some((el) => el.classList.contains("hw-ctx-menu")),
    "deck menu should be appended to document.body",
  );
});

// ---------------------------------------------------------------------------
// AUD-18: only the real comment-count button is updated.
// ---------------------------------------------------------------------------
test("AUD-18: inline Comment button is untouched while the count badge syncs", async () => {
  const { updateCardCommentButtonInCard } = await import("../../ark_studio/web/js/views/simple-home-comments.js");
  assert.equal(typeof updateCardCommentButtonInCard, "function");

  const card = document.createElement("div");
  const inlineButton = document.createElement("button");
  inlineButton.setAttribute("data-sf-action", "comment");
  inlineButton.className = "ghost-btn sf-act-btn";
  inlineButton.title = "Comment";
  inlineButton.setAttribute("aria-label", "Comment");
  const inlineLabel = document.createElement("span");
  inlineLabel.className = "sf-btn-lbl";
  inlineLabel.textContent = "Comment";
  inlineButton.appendChild(inlineLabel);

  const countButton = document.createElement("button");
  countButton.setAttribute("data-sf-action", "open-comments");
  countButton.className = "sf-util-btn";
  countButton.title = "1 comment";
  countButton.setAttribute("aria-label", "1 comment");
  const initialCount = document.createElement("span");
  initialCount.className = "sf-util-cnt";
  initialCount.textContent = "1";
  countButton.appendChild(initialCount);
  card.appendChild(inlineButton);
  card.appendChild(countButton);

  assert.equal(updateCardCommentButtonInCard(card, 3), true);
  assert.equal(inlineLabel.textContent, "Comment", "inline composer label must stay 'Comment'");
  assert.equal(inlineButton.title, "Comment", "inline composer title must not be rewritten");
  assert.equal(inlineButton.getAttribute("aria-label"), "Comment", "inline composer aria-label must not be rewritten");
  assert.equal(inlineButton.classList.contains("is-empty"), false, "inline composer must not get count state");
  assert.equal(countButton.querySelector(".sf-util-cnt")?.textContent, "3");
  assert.equal(countButton.classList.contains("is-empty"), false);
  assert.match(countButton.title, /3/);

  assert.equal(updateCardCommentButtonInCard(card, 0), true);
  assert.equal(inlineLabel.textContent, "Comment");
  assert.equal(countButton.querySelector(".sf-util-cnt"), null, "count badge removed at zero");
  assert.equal(countButton.classList.contains("is-empty"), true);

  assert.equal(updateCardCommentButtonInCard(card, 2), true);
  assert.equal(inlineLabel.textContent, "Comment");
  assert.equal(countButton.querySelector(".sf-util-cnt")?.textContent, "2", "count badge is recreated after zero");
  assert.equal(countButton.classList.contains("is-empty"), false);

  // A card with only an inline composer button has no count target: leave it alone.
  const composerOnly = document.createElement("div");
  const onlyInline = document.createElement("button");
  onlyInline.setAttribute("data-sf-action", "comment");
  onlyInline.className = "ghost-btn sf-act-btn";
  const onlyLabel = document.createElement("span");
  onlyLabel.className = "sf-btn-lbl";
  onlyLabel.textContent = "Comment";
  onlyInline.appendChild(onlyLabel);
  composerOnly.appendChild(onlyInline);
  assert.equal(updateCardCommentButtonInCard(composerOnly, 5), false);
  assert.equal(onlyLabel.textContent, "Comment");
});
