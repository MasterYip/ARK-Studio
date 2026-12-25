// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/session_type_help.test.mjs
// T-0977: Hover info icon comparing Standard Server Session vs Remote Computer Session.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const web = new URL("../../ark_studio/web/js/", import.meta.url);
const cssUrl = new URL("../../ark_studio/web/css/concept-help.css", import.meta.url);
const plain = (v) => JSON.parse(JSON.stringify(v));

function makeDom({ anchorRect = { left: 100, top: 120, bottom: 138 }, popRect = { width: 380, height: 240 } } = {}) {
  class FakeNode {
    constructor(tag) {
      this.tag = tag;
      this.parentNode = null;
      this.children = [];
      this.attrs = {};
      this.style = {};
      this.dataset = {};
      this.listeners = new Map();
      this.textContent = "";
      this.isConnected = true;
      this._rect = null;
    }
    appendChild(child) {
      if (child == null) return child;
      child.parentNode = this;
      this.children.push(child);
      return child;
    }
    removeChild(child) {
      const idx = this.children.indexOf(child);
      if (idx >= 0) { this.children.splice(idx, 1); child.parentNode = null; }
      return child;
    }
    remove() {
      if (this.parentNode) this.parentNode.removeChild(this);
    }
    contains(target) {
      if (target === this) return true;
      for (const c of this.children) {
        if (c instanceof FakeNode && c.contains(target)) return true;
      }
      return false;
    }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return this.attrs[k] ?? null; }
    addEventListener(type, fn) {
      if (!this.listeners.has(type)) this.listeners.set(type, []);
      this.listeners.get(type).push(fn);
    }
    removeEventListener(type, fn) {
      const list = this.listeners.get(type);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    }
    dispatchEvent(event) {
      const ev = { preventDefault() {}, stopPropagation() {}, ...event, target: event.target || this };
      for (const fn of [...(this.listeners.get(ev.type) || [])]) fn(ev);
      return ev;
    }
    getBoundingClientRect() {
      if (this._rect) return this._rect;
      if (this.attrs["data-concept-help-popover"]) return popRect;
      return anchorRect;
    }
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
    querySelectorAll(sel) {
      const out = [];
      const match = (el) => {
        const attr = sel.match(/^\[([^=\]]+)(?:="([^"]*)")?\]$/);
        if (attr) return attr[2] === undefined ? attr[1] in el.attrs : el.attrs[attr[1]] === attr[2];
        if (sel.startsWith(".")) return String(el.attrs.class || "").split(/\s+/).includes(sel.slice(1));
        return el.tag === sel;
      };
      const visit = (node) => {
        for (const child of node.children) {
          if (child instanceof FakeNode) {
            if (match(child)) out.push(child);
            visit(child);
          }
        }
      };
      visit(this);
      return out;
    }
  }

  class FakeText {
    constructor(text) { this.tag = "#text"; this.nodeType = 3; this.textContent = String(text ?? ""); }
  }

  function h(tag, props, ...children) {
    const el = new FakeNode(tag);
    if (props) {
      for (const [k, v] of Object.entries(props)) {
        if (v == null || v === false) continue;
        if (k === "style" && typeof v === "object") Object.assign(el.style, v);
        else if (k === "dataset" && typeof v === "object") Object.assign(el.dataset, v);
        else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2).toLowerCase(), v);
        else el.setAttribute(k, v === true ? "" : String(v));
      }
    }
    const append = (item) => {
      if (item == null || item === false) return;
      if (Array.isArray(item)) { for (const x of item) append(x); return; }
      el.appendChild(item instanceof FakeNode || item instanceof FakeText ? item : new FakeText(item));
    };
    for (const c of children) append(c);
    return el;
  }

  const body = new FakeNode("body");
  const docListeners = new Map();
  const document = {
    body,
    documentElement: body,
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, []);
      docListeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const list = docListeners.get(type);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    },
    dispatchEvent(event) {
      const ev = { preventDefault() {}, stopPropagation() {}, ...event };
      for (const fn of [...(docListeners.get(ev.type) || [])]) fn(ev);
    },
  };

  const winListeners = new Map();
  const window = {
    innerWidth: 1024,
    innerHeight: 768,
    addEventListener(type, fn) {
      if (!winListeners.has(type)) winListeners.set(type, []);
      winListeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const list = winListeners.get(type);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    },
    dispatchEvent(event) {
      for (const fn of [...(winListeners.get(event.type) || [])]) fn(event);
    },
  };

  return { FakeNode, h, document, window };
}

async function loadConceptHelp(domOpts = {}) {
  const dom = makeDom(domOpts);
  const ctx = vm.createContext({
    console,
    setTimeout,
    clearTimeout,
    document: dom.document,
    window: dom.window,
  });
  const tFn = (key) => EN[key] ?? key;
  const stubs = {
    "./dom.js": { h: dom.h },
    "./i18n.js": { t: tFn, hasKey: (k) => k in EN },
    "./icons.js": { icon: (name) => dom.h("svg", { "data-icon": name }) },
    "./assistant-store.js": {
      getAssistantState: () => ({}),
      loadAssistantSession: async () => {},
      sendAssistantMessage: async () => {},
      isAssistantUnconfigured: () => false,
    },
  };
  const cache = new Map();
  const makeSynthetic = (spec, exportsObj) => {
    const m = new vm.SyntheticModule(Object.keys(exportsObj), function () {
      for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
    }, { context: ctx, identifier: spec });
    cache.set(spec, m);
    return m;
  };
  const code = await readFile(new URL("./concept-help.js", web), "utf8");
  const mod = new vm.SourceTextModule(code, { context: ctx, identifier: "./concept-help.js" });
  await mod.link((spec) => cache.get(spec) || makeSynthetic(spec, stubs[spec]));
  await mod.evaluate();
  return { mod: mod.namespace, dom };
}

test("computeHoverPopoverPos places below by default, flips above near bottom, and clamps horizontally", async () => {
  const { mod } = await loadConceptHelp();

  // Plenty of room below
  assert.deepEqual(
    plain(mod.computeHoverPopoverPos({ left: 100, top: 100, bottom: 118 }, { width: 360, height: 220 }, { width: 1024, height: 768 })),
    { left: 100, top: 126, placement: "bottom" },
  );

  // Near right edge -> clamp left
  assert.deepEqual(
    plain(mod.computeHoverPopoverPos({ left: 900, top: 100, bottom: 118 }, { width: 360, height: 220 }, { width: 1024, height: 768 })),
    { left: 652, top: 126, placement: "bottom" },
  );

  // Near bottom edge -> flip above
  assert.deepEqual(
    plain(mod.computeHoverPopoverPos({ left: 80, top: 680, bottom: 698 }, { width: 360, height: 220 }, { width: 1024, height: 768 })),
    { left: 80, top: 452, placement: "top" },
  );
});

test("buildSessionTypeHelpIcon opens on hover, preserves hover bridge, supports click pin/unpin, Escape, outside click, and disconnect cleanup", async () => {
  const { mod, dom } = await loadConceptHelp();
  const btn = mod.buildSessionTypeHelpIcon({ closeDelayMs: 25 });

  assert.equal(btn.tag, "button");
  assert.equal(btn.getAttribute("data-concept-help"), "session_type");
  assert.equal(btn.getAttribute("aria-expanded"), "false");
  assert.equal(btn.getAttribute("title"), null);
  assert.ok(btn.querySelector('[data-icon="info"]'));

  // 1. Hover opens floating popover mounted on document.body (avoids modal overflow clipping)
  btn.dispatchEvent({ type: "mouseenter" });
  const pop = dom.document.body.querySelector('[data-concept-help-popover="session_type"]');
  assert.ok(pop, "popover should mount to document.body on mouseenter");
  assert.equal(btn.getAttribute("aria-expanded"), "true");
  assert.ok(pop.querySelector('[data-session-type-help-item="standard"]'));
  assert.ok(pop.querySelector('[data-session-type-help-item="remote_worker"]'));
  assert.ok(pop.querySelector(".concept-info-popover-tip"));

  // 2. Moving pointer from button onto popover cancels scheduled close
  btn.dispatchEvent({ type: "mouseleave" });
  pop.dispatchEvent({ type: "mouseenter" });
  await new Promise((r) => setTimeout(r, 40));
  assert.ok(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'), "popover should remain open while hovered");

  // 3. Leaving popover closes it after delay
  pop.dispatchEvent({ type: "mouseleave" });
  await new Promise((r) => setTimeout(r, 45));
  assert.equal(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'), null);
  assert.equal(btn.getAttribute("aria-expanded"), "false");

  // 4. Click pins open (survives mouseleave), second click closes
  btn.dispatchEvent({ type: "click" });
  assert.ok(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'));
  btn.dispatchEvent({ type: "mouseleave" });
  await new Promise((r) => setTimeout(r, 40));
  assert.ok(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'), "pinned popover survives mouseleave");
  btn.dispatchEvent({ type: "click" });
  assert.equal(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'), null);

  // 5. Escape and outside pointerdown close cleanly
  btn.dispatchEvent({ type: "focus" });
  assert.ok(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'));
  dom.document.dispatchEvent({ type: "keydown", key: "Escape" });
  assert.equal(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'), null);

  btn.dispatchEvent({ type: "click" });
  dom.document.dispatchEvent({ type: "pointerdown", target: new dom.FakeNode("div") });
  assert.equal(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'), null);

  // 6. Disconnected trigger closes popover when scroll/resize fires (e.g. parent modal closed)
  btn.dispatchEvent({ type: "click" });
  assert.ok(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'));
  btn.isConnected = false;
  dom.window.dispatchEvent({ type: "scroll" });
  assert.equal(dom.document.body.querySelector('[data-concept-help-popover="session_type"]'), null);
});

test("T-0977 static wiring: tasks/sidebar/workspace mount buildSessionTypeHelpIcon, CSS defines popover, and EN/ZH keys match", async () => {
  const tasksSrc = await readFile(new URL("./views/tasks.js", web), "utf8");
  assert.match(tasksSrc, /import \{ buildSessionTypeHelpIcon \} from "\.\.\/concept-help\.js"/);
  assert.match(tasksSrc, /launch-type-label-row[\s\S]{0,120}buildSessionTypeHelpIcon\(\)/);

  const sidebarSrc = await readFile(new URL("./session-sidebar.js", web), "utf8");
  assert.match(sidebarSrc, /import \{ buildSessionTypeHelpIcon \} from "\.\/concept-help\.js"/);
  assert.match(sidebarSrc, /worker_drawer_title[\s\S]{0,80}buildSessionTypeHelpIcon\(\)/);

  const wsSrc = await readFile(new URL("./session-workspace.js", web), "utf8");
  assert.match(wsSrc, /import \{ buildSessionTypeHelpIcon \} from "\.\/concept-help\.js"/);
  assert.match(wsSrc, /worker_drawer_title[\s\S]{0,80}buildSessionTypeHelpIcon\(\)/);

  const cssSrc = await readFile(cssUrl, "utf8");
  assert.ok(cssSrc.includes(".concept-info-btn"), "concept-help.css must define .concept-info-btn");
  assert.ok(cssSrc.includes(".concept-info-popover"), "concept-help.css must define .concept-info-popover");

  const expectedKeys = [
    "concept_help.session_type.title",
    "concept_help.session_type.summary",
    "concept_help.session_type.standard_title",
    "concept_help.session_type.standard_body",
    "concept_help.session_type.remote_title",
    "concept_help.session_type.remote_body",
    "concept_help.session_type.tip",
  ];
  for (const key of expectedKeys) {
    assert.ok(key in EN && EN[key].trim().length > 0, `EN missing ${key}`);
    assert.ok(key in ZH && ZH[key].trim().length > 0, `ZH missing ${key}`);
  }
  assert.deepEqual(Object.keys(EN).sort(), Object.keys(ZH).sort());
});
