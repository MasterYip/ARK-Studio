// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/session_jump_pill.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadPure(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  await mod.link(() => { throw new Error(`${name} must stay dependency-free`); });
  await mod.evaluate();
  return mod.namespace;
}

function makeEl(tag, attrs = {}, children = []) {
  const classes = new Set(String(attrs.class || "").split(/\s+/).filter(Boolean));
  const listeners = new Map();
  const attributes = new Map();
  const el = {
    tagName: tag.toUpperCase(),
    hidden: Boolean(attrs.hidden),
    type: attrs.type || "",
    title: attrs.title || "",
    dataset: { ...(attrs.dataset || {}) },
    textContent: "",
    children: [],
    onclick: attrs.onclick || null,
    classList: {
      add(...names) { for (const n of names) if (n) classes.add(n); },
      remove(...names) { for (const n of names) classes.delete(n); },
      contains(name) { return classes.has(name); },
      toggle(name, force) {
        const next = force === undefined ? !classes.has(name) : Boolean(force);
        if (next) classes.add(name);
        else classes.delete(name);
        return next;
      },
    },
    setAttribute(k, v) { attributes.set(k, String(v)); },
    getAttribute(k) { return attributes.get(k) ?? null; },
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, new Set());
      listeners.get(type).add(fn);
    },
    removeEventListener(type, fn) { listeners.get(type)?.delete(fn); },
    dispatch(type, event = {}) {
      for (const fn of [...(listeners.get(type) || [])]) fn(event);
    },
    listenerCount(type) { return listeners.get(type)?.size || 0; },
  };
  for (const child of children.flat()) {
    if (child == null || child === false) continue;
    if (typeof child === "string") el.textContent += child;
    else el.children.push(child);
  }
  return el;
}

async function loadDomModule(modelMod) {
  const source = await readFile(new URL("../../ark_studio/web/js/session-jump-pill.js", import.meta.url), "utf8");
  const labels = {
    "tasks.thread.jump_latest": "Jump to latest",
    "tasks.thread.new_messages": "New messages",
  };
  const stubs = {
    "./dom.js": new vm.SyntheticModule(["h"], function () {
      this.setExport("h", (tag, attrs, ...children) => makeEl(tag, attrs || {}, children));
    }),
    "./i18n.js": new vm.SyntheticModule(["t"], function () {
      this.setExport("t", (key) => labels[key] || key);
    }),
    "./icons.js": new vm.SyntheticModule(["icon"], function () {
      this.setExport("icon", (name, size) => makeEl("svg", { class: `icon ${size || ""}`, dataset: { icon: name } }));
    }),
    "./session-jump-pill-model.js": new vm.SyntheticModule(Object.keys(modelMod), function () {
      for (const [k, v] of Object.entries(modelMod)) this.setExport(k, v);
    }),
  };
  const mod = new vm.SourceTextModule(source, { identifier: "session-jump-pill.js" });
  await mod.link(async (specifier) => {
    const stub = stubs[specifier];
    if (!stub) throw new Error(`Unexpected import: ${specifier}`);
    return stub;
  });
  await mod.evaluate();
  return mod.namespace;
}

const model = await loadPure("session-jump-pill-model.js");
const domMod = await loadDomModule(model);

test("isNearBottom checks the 60px threshold and treats non-overflowing threads as near bottom", () => {
  assert.equal(model.JUMP_NEAR_BOTTOM_PX, 60);
  assert.equal(model.isNearBottom({ scrollHeight: 1000, scrollTop: 540, clientHeight: 400 }), true);   // 60px left
  assert.equal(model.isNearBottom({ scrollHeight: 1000, scrollTop: 539, clientHeight: 400 }), false);  // 61px left
  assert.equal(model.isNearBottom({ scrollHeight: 1000, scrollTop: 600, clientHeight: 400 }), true);   // at bottom
  assert.equal(model.isNearBottom({ scrollHeight: 300, scrollTop: 0, clientHeight: 400 }), true);      // short/empty
  assert.equal(model.isNearBottom({ scrollHeight: 0, scrollTop: 0, clientHeight: 0 }), true);          // empty
  assert.equal(model.isNearBottom({ scrollHeight: 1000, scrollTop: 500, clientHeight: 400 }, 100), true);
});

test("computeJumpPillState derives hidden, unseen, and labelKey", () => {
  assert.deepEqual(model.computeJumpPillState({ disabled: false, stickToBottom: true, nearBottom: true, unseen: false }), {
    hidden: true, unseen: false, labelKey: "tasks.thread.jump_latest",
  });
  assert.deepEqual(model.computeJumpPillState({ disabled: false, stickToBottom: false, nearBottom: false, unseen: false }), {
    hidden: false, unseen: false, labelKey: "tasks.thread.jump_latest",
  });
  assert.deepEqual(model.computeJumpPillState({ disabled: false, stickToBottom: false, nearBottom: false, unseen: true }), {
    hidden: false, unseen: true, labelKey: "tasks.thread.new_messages",
  });
  assert.deepEqual(model.computeJumpPillState({ disabled: true, stickToBottom: false, nearBottom: false, unseen: true }), {
    hidden: true, unseen: false, labelKey: "tasks.thread.jump_latest",
  });
});

test("model state transitions: scroll up/down, unseen new messages, jump click, raw mode & session switch reset", () => {
  const pill = model.createJumpPillModel();
  assert.equal(pill.view().hidden, true);

  // Scroll up beyond 60px -> pill appears with "jump_latest"
  let v = pill.onScroll({ scrollHeight: 2000, scrollTop: 800, clientHeight: 500 });
  assert.equal(v.hidden, false);
  assert.equal(v.unseen, false);
  assert.equal(v.labelKey, "tasks.thread.jump_latest");
  assert.equal(pill.stickToBottom, false);

  // New message arrives while scrolled up -> unseen = true & label switches
  v = pill.onNewContent({ metrics: { scrollHeight: 2200, scrollTop: 800, clientHeight: 500 }, grew: true });
  assert.equal(v.hidden, false);
  assert.equal(v.unseen, true);
  assert.equal(v.labelKey, "tasks.thread.new_messages");

  // Clicking the pill re-enables stickToBottom, clears unseen, hides pill
  v = pill.onJump();
  assert.equal(v.hidden, true);
  assert.equal(v.unseen, false);
  assert.equal(v.labelKey, "tasks.thread.jump_latest");
  assert.equal(pill.stickToBottom, true);

  // Scroll up again, get unseen, then manually scroll back near bottom -> clears unseen & hides
  pill.onScroll({ scrollHeight: 2200, scrollTop: 500, clientHeight: 500 });
  pill.onNewContent({ metrics: { scrollHeight: 2400, scrollTop: 500, clientHeight: 500 }, grew: true });
  assert.equal(pill.unseen, true);
  v = pill.onScroll({ scrollHeight: 2400, scrollTop: 1850, clientHeight: 500 }); // 50px left <= 60
  assert.equal(v.hidden, true);
  assert.equal(v.unseen, false);
  assert.equal(pill.stickToBottom, true);

  // Raw mode / empty session disables and clears unseen
  pill.onScroll({ scrollHeight: 2400, scrollTop: 200, clientHeight: 500 });
  pill.onNewContent({ metrics: { scrollHeight: 2600, scrollTop: 200, clientHeight: 500 }, grew: true });
  v = pill.setDisabled(true);
  assert.equal(v.hidden, true);
  assert.equal(v.unseen, false);

  // Session switch reset restores clean default
  pill.setDisabled(false);
  pill.onScroll({ scrollHeight: 2600, scrollTop: 200, clientHeight: 500 });
  pill.onNewContent({ metrics: { scrollHeight: 2800, scrollTop: 200, clientHeight: 500 }, grew: true });
  v = pill.reset();
  assert.equal(v.hidden, true);
  assert.equal(v.unseen, false);
  assert.equal(pill.stickToBottom, true);
  assert.equal(pill.disabled, false);
});

test("DOM controller: smooth scroll click, unseen on tail updates, no false unseen on earlier history, and cleanup", () => {
  const scrollCalls = [];
  const thread = makeEl("div", { class: "ssb-thread" });
  thread.scrollHeight = 1600;
  thread.clientHeight = 500;
  thread.scrollTop = 1100;
  thread.scrollTo = (opts) => {
    scrollCalls.push(opts);
  };

  const pill = domMod.createSessionJumpPill({ thread, className: "ssb-jump" });
  assert.equal(pill.el.hidden, true);
  assert.equal(pill.el.classList.contains("hidden"), true);
  assert.equal(pill.el.children[0].dataset.icon, "arrowDown");

  // Initial tail seeded while following bottom
  pill.observeTail("b1:sig1", { follow: true, disabled: false });
  assert.equal(pill.el.hidden, true);

  // User scrolls up
  thread.scrollTop = 300;
  thread.dispatch("scroll");
  assert.equal(pill.el.hidden, false);
  assert.equal(pill.el.classList.contains("hidden"), false);
  assert.equal(pill.el.classList.contains("unseen"), false);
  assert.equal(pill.el.children[1].textContent, "Jump to latest");

  // Prepending earlier history keeps the same tail signature -> NO false unseen!
  thread.scrollHeight = 2400;
  thread.scrollTop = 1100;
  pill.observeTail("b1:sig1", { follow: false, disabled: false });
  assert.equal(pill.el.hidden, false);
  assert.equal(pill.el.classList.contains("unseen"), false);
  assert.equal(pill.el.children[1].textContent, "Jump to latest");

  // Streaming / new message changes tail signature -> marks unseen & updates label
  thread.scrollHeight = 2600;
  pill.observeTail("b2:sig2", { follow: false, disabled: false });
  assert.equal(pill.el.hidden, false);
  assert.equal(pill.el.classList.contains("unseen"), true);
  assert.equal(pill.el.classList.contains("is-unseen"), true);
  assert.equal(pill.el.children[1].textContent, "New messages");

  // Click pill -> smooth scroll to bottom, hides pill, clears unseen
  pill.el.onclick();
  assert.deepEqual(scrollCalls.at(-1), { top: 2600, behavior: "smooth" });
  assert.equal(pill.stickToBottom, true);
  assert.equal(pill.unseen, false);
  assert.equal(pill.el.hidden, true);

  // Intermediate smooth-scroll frame descending downward does NOT flash pill back on
  thread.scrollTop = 1600;
  thread.dispatch("scroll");
  assert.equal(pill.el.hidden, true);
  assert.equal(pill.stickToBottom, true);

  // User actively scrolls back UP mid-animation -> yields immediately and shows pill
  thread.scrollTop = 900;
  thread.dispatch("scroll");
  assert.equal(pill.el.hidden, false);
  assert.equal(pill.stickToBottom, false);

  // Session switch reset hides pill and clears tail tracking
  pill.reset();
  assert.equal(pill.el.hidden, true);
  assert.equal(pill.stickToBottom, true);

  // Destroy removes scroll listener
  assert.equal(thread.listenerCount("scroll"), 1);
  pill.destroy();
  assert.equal(thread.listenerCount("scroll"), 0);
});

test("CSS & wiring: .ssb-jump and .sw-jump anchor right-above-composer and SW precaches modules", async () => {
  const [css, sidebarSrc, workspaceSrc, extSrc, swSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/session-sidebar.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/session-workspace.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/agent-conversation.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8"),
  ]);

  // .sw-jump aligned right-above-composer with transform:none
  assert.match(css, /\.sw-jump\{[^}]*right:16px;[^}]*left:auto;[^}]*bottom:12px;[^}]*transform:none;/);
  // .ssb-jump anchored right:12px; bottom:8px; inside relative .ssb-thread-wrap (opposite left .sa-bar)
  assert.match(css, /\.ssb-thread-wrap\{[^}]*position:relative;/);
  assert.match(css, /\.ssb-jump\{[^}]*position:absolute;[^}]*right:12px;[^}]*bottom:8px;[^}]*left:auto;[^}]*transform:none;/);
  // Unseen accent styling covers both .sw-jump and .ssb-jump
  assert.match(css, /\.sw-jump\.unseen,\.sw-jump\.is-unseen,\.ssb-jump\.unseen,\.ssb-jump\.is-unseen\{[^}]*color:var\(--accent-2\)/);
  // .sa-bar stays left-aligned while jump pill sits on the right
  assert.match(css, /\.sa-bar\{[^}]*justify-content:flex-start;/);
  // Sidebar external mode hides .ssb-thread-wrap so sidebar jump pill never leaks
  assert.match(css, /\.ssb\.ext-mode>\.ssb-thread-wrap,/);

  // All three conversation surfaces wire createSessionJumpPill
  assert.match(sidebarSrc, /createSessionJumpPill\(\{\s*thread,\s*className:\s*"ssb-jump"\s*\}\)/);
  assert.match(workspaceSrc, /createSessionJumpPill\(\{\s*thread,\s*className:\s*"sw-jump"\s*\}\)/);
  assert.match(extSrc, /createSessionJumpPill\(\{\s*thread,\s*className:\s*"ssb-jump"\s*\}\)/);

  // Service worker precaches both new modules and keeps a valid shell cache version >= 721
  const cacheMatch = swSrc.match(/const CACHE_VERSION = "ark-shell-v(\d+)";/);
  assert.ok(cacheMatch && Number(cacheMatch[1]) >= 721, "sw.js CACHE_VERSION must be ark-shell-v721 or newer");
  assert.match(swSrc, /"\.\/js\/session-jump-pill\.js"/);
  assert.match(swSrc, /"\.\/js\/session-jump-pill-model\.js"/);
});
