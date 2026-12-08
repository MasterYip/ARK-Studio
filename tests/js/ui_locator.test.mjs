// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "../..");

// Minimal DOM + browser globals so ui-locator.js and i18n.js import cleanly in Node.
class FakeClassList {
  constructor(el) { this._set = new Set(); this._el = el; }
  add(...names) { for (const n of names) if (n) this._set.add(n); }
  remove(...names) { for (const n of names) this._set.delete(n); }
  contains(n) { return this._set.has(n); }
  toggle(n, force) {
    const on = force === undefined ? !this._set.has(n) : Boolean(force);
    if (on) this._set.add(n); else this._set.delete(n);
    return on;
  }
}

class FakeNode {}

class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag || "div").toUpperCase();
    this.children = [];
    this.parentElement = null;
    this.attributes = new Map();
    this.dataset = {};
    this.style = { setProperty: () => {} };
    this.classList = new FakeClassList(this);
    this.listeners = new Map();
    this.scrolled = 0;
    this._textContent = "";
    this._className = "";
  }
  get className() { return this._className; }
  set className(val) {
    this._className = String(val || "");
    this.classList = new FakeClassList(this);
    for (const part of this._className.split(/\s+/).filter(Boolean)) this.classList.add(part);
  }
  get textContent() {
    if (this.children.length) return this.children.map((c) => c.textContent ?? c.nodeValue ?? "").join("");
    return this._textContent;
  }
  set textContent(v) { this._textContent = String(v ?? ""); this.children = []; }
  setAttribute(k, v) {
    this.attributes.set(k, String(v));
    if (k === "class") this.className = v;
  }
  getAttribute(k) { return this.attributes.has(k) ? this.attributes.get(k) : null; }
  appendChild(child) {
    if (!child) return child;
    child.parentElement = this;
    this.children.push(child);
    return child;
  }
  append(...items) {
    for (const it of items) {
      if (it == null || it === false) continue;
      if (typeof it === "string" || typeof it === "number") {
        this.appendChild({ nodeValue: String(it), textContent: String(it) });
      } else {
        this.appendChild(it);
      }
    }
  }
  addEventListener(ev, fn) {
    if (!this.listeners.has(ev)) this.listeners.set(ev, []);
    this.listeners.get(ev).push(fn);
  }
  click() {
    if (typeof this.onclick === "function") this.onclick();
    for (const fn of this.listeners.get("click") || []) fn();
  }
  scrollIntoView() { this.scrolled += 1; }
  closest(sel) {
    const parts = sel.split(",").map((s) => s.trim()).filter(Boolean);
    let cur = this;
    while (cur) {
      if (parts.some((p) => {
        if (p.startsWith(".")) return cur.classList?.contains(p.slice(1));
        const bareAttr = /^\[([a-zA-Z0-9_-]+)\]$/.exec(p);
        if (bareAttr) return cur.attributes?.has(bareAttr[1]) || (bareAttr[1] === "hidden" && cur.hidden === true);
        return cur.matchesSelector?.(p);
      })) return cur;
      cur = cur.parentElement;
    }
    return null;
  }
  matchesSelector(sel) {
    const attr = /^\[([a-zA-Z0-9_-]+)="([^"]+)"\]$/.exec(sel);
    if (attr) return this.getAttribute(attr[1]) === attr[2];
    if (sel.startsWith("#")) return this.getAttribute("id") === sel.slice(1);
    if (sel.startsWith(".")) return this.classList.contains(sel.slice(1));
    return false;
  }
  querySelectorAll(sel) {
    const out = [];
    const walk = (node) => {
      for (const ch of node.children || []) {
        if (ch instanceof FakeElement) {
          if (ch.matchesSelector(sel)) out.push(ch);
          walk(ch);
        }
      }
    };
    walk(this);
    return out;
  }
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
}

const memStore = new Map();
globalThis.Node = FakeNode;
globalThis.location = { search: "", hash: "", pathname: "/" };
globalThis.localStorage = {
  getItem: (k) => (memStore.has(k) ? memStore.get(k) : null),
  setItem: (k, v) => { memStore.set(k, String(v)); },
  removeItem: (k) => { memStore.delete(k); },
};
const body = new FakeElement("body");
globalThis.document = {
  body,
  documentElement: new FakeElement("html"),
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (v) => ({ nodeValue: String(v), textContent: String(v) }),
  querySelector: (sel) => body.querySelector(sel),
  querySelectorAll: (sel) => body.querySelectorAll(sel),
};
globalThis.window = {
  dispatchEvent: () => {},
  matchMedia: () => ({ matches: false }),
};
globalThis.CustomEvent = class CustomEvent {
  constructor(type, init = {}) { this.type = type; this.detail = init.detail; }
};

const {
  isSafeSelector,
  isValidUiAction,
  resolveActionLabel,
  resolveActionBreadcrumb,
  highlightUiElement,
  clearUiSpotlight,
  waitForSelector,
  locateUiTarget,
  renderUiActionChips,
} = await import("../../ark_studio/web/js/ui-locator.js");
const { setUiMode, isSimpleMode } = await import("../../ark_studio/web/js/ui-mode.js");
const { resolveSettingsTab, isTabVisibleInMode } = await import("../../ark_studio/web/js/settings-tabs.js");

test("isSafeSelector and isValidUiAction enforce strict whitelist", () => {
  assert.equal(isSafeSelector('[data-ui-target="settings.personal.mobile"]'), true);
  assert.equal(isSafeSelector('[data-settings-section="mobile"]'), true);
  assert.equal(isSafeSelector("#my-panel"), true);
  assert.equal(isSafeSelector(".my-panel"), true);
  assert.equal(isSafeSelector(""), true);

  assert.equal(isSafeSelector('[onclick="alert(1)"]'), false);
  assert.equal(isSafeSelector('div > span, body'), false);
  assert.equal(isSafeSelector('[data-ui-target="a"][href^="javascript:"]'), false);

  assert.equal(isValidUiAction({
    target_id: "settings.personal.mobile",
    kind: "settings",
    settings_tab: "mobile",
    selector: '[data-ui-target="settings.personal.mobile"]',
  }), true);
  assert.equal(isValidUiAction({
    target_id: "settings.personal.mobile",
    kind: "settings",
    settings_tab: "mobile",
    selector: "body * :not(x)",
  }), false);
  assert.equal(isValidUiAction({
    target_id: "bad id!",
    kind: "workspace",
    workspace: "home",
  }), false);
});

test("renderUiActionChips renders localized breadcrumbs, badges and deduplicates", () => {
  const clicked = [];
  const actions = [
    {
      target_id: "settings.personal.mobile",
      label_en: "Mobile",
      label_zh: "手机配对",
      breadcrumb_en: "Settings › Personal › Mobile",
      breadcrumb_zh: "设置 › 个人 › 手机配对",
      kind: "settings",
      settings_tab: "mobile",
      selector: '[data-ui-target="settings.personal.mobile"]',
      full_mode_only: false,
      requires_admin: false,
    },
    {
      target_id: "settings.personal.mobile",
      kind: "settings",
      settings_tab: "mobile",
    },
    {
      target_id: "settings.admin.tunnel",
      label_en: "Tunnel",
      label_zh: "隧道",
      breadcrumb_en: "Settings › Admin › Tunnel",
      breadcrumb_zh: "设置 › 管理 › 隧道",
      kind: "settings",
      settings_tab: "tunnel",
      selector: '[data-ui-target="settings.admin.tunnel"]',
      full_mode_only: true,
      requires_admin: true,
    },
  ];
  assert.equal(resolveActionLabel(actions[0], "zh"), "手机配对");
  assert.equal(resolveActionLabel(actions[0], "en"), "Mobile");
  assert.equal(resolveActionBreadcrumb(actions[0], "zh"), "设置 › 个人 › 手机配对");

  const wrap = renderUiActionChips(actions, {}, { lang: "zh", onLocate: (a) => clicked.push(a.target_id) });
  assert.ok(wrap);
  assert.equal(wrap.children.length, 2, "duplicate target_id must be deduplicated");
  assert.match(wrap.children[0].textContent, /设置 › 个人 › 手机配对/);
  assert.equal(wrap.children[0].querySelectorAll(".chat-ui-action-badge").length, 0);
  assert.equal(wrap.children[1].querySelectorAll(".chat-ui-action-badge").length, 2);

  wrap.children[0].click();
  assert.deepEqual(clicked, ["settings.personal.mobile"]);
});

test("locateUiTarget routes settings/workspace/tab, highlights & clears spotlight, and enforces admin/simple guards", async () => {
  body.children = [];
  const targetEl = new FakeElement("div");
  targetEl.setAttribute("data-ui-target", "settings.personal.mobile");
  body.appendChild(targetEl);

  const calls = [];
  const toasts = [];
  const ctx = {
    S: { session: { user: "alice", role: "admin", is_admin: true, local: false } },
    openSettingsAt: (id) => calls.push(["settings", id]),
    navigateWorkspace: (ws, detail) => calls.push(["workspace", ws, detail]),
    navigate: (tab, detail) => calls.push(["tab", tab, detail]),
    toast: (msg, kind) => toasts.push([msg, kind]),
  };

  // 1. Settings locate + spotlight auto-clears cleanly
  const r1 = await locateUiTarget(ctx, {
    target_id: "settings.personal.mobile",
    kind: "settings",
    settings_tab: "mobile",
    selector: '[data-ui-target="settings.personal.mobile"]',
  }, { root: body, durationMs: 30, timeoutMs: 50 });
  assert.equal(r1.ok, true);
  assert.equal(r1.highlighted, true);
  assert.deepEqual(calls, [["settings", "mobile"]]);
  assert.equal(targetEl.scrolled, 1);
  assert.equal(targetEl.classList.contains("ark-ui-spotlight"), true);
  await new Promise((res) => setTimeout(res, 50));
  assert.equal(targetEl.classList.contains("ark-ui-spotlight"), false);

  // 2. Non-admin blocked on requires_admin
  const memberCtx = {
    ...ctx,
    S: { session: { user: "bob", role: "member", is_admin: false, local: false } },
  };
  const r2 = await locateUiTarget(memberCtx, {
    target_id: "settings.admin.tunnel",
    kind: "settings",
    settings_tab: "tunnel",
    requires_admin: true,
    full_mode_only: true,
  }, { root: body });
  assert.equal(r2.ok, false);
  assert.equal(r2.reason, "admin_required");
  assert.equal(toasts.length, 1);
  assert.equal(toasts[0][1], "err");

  // 3. Simple mode prompts on full_mode_only: cancel aborts, confirm switches to full and navigates
  const st = new Map();
  const storage = { getItem: (k) => st.get(k) ?? null, setItem: (k, v) => st.set(k, String(v)) };
  setUiMode("simple", "alice", storage);
  assert.equal(isSimpleMode("alice", storage), true);

  const reviewAction = {
    target_id: "view.review",
    kind: "workspace",
    workspace: "research",
    detail: "review",
    full_mode_only: true,
  };
  const rCancel = await locateUiTarget(ctx, reviewAction, {
    storage,
    confirm: async () => false,
    root: body,
  });
  assert.equal(rCancel.ok, false);
  assert.equal(rCancel.reason, "cancelled_simple_mode");
  assert.equal(isSimpleMode("alice", storage), true);

  calls.length = 0;
  const rConfirm = await locateUiTarget(ctx, reviewAction, {
    storage,
    confirm: async () => true,
    root: body,
  });
  assert.equal(rConfirm.ok, true);
  assert.equal(isSimpleMode("alice", storage), false);
  assert.deepEqual(calls, [["workspace", "research", "review"]]);

  // 4. Tab navigation
  calls.length = 0;
  const rTab = await locateUiTarget(ctx, { target_id: "view.myboard", kind: "tab", tab: "myboard" }, { root: body });
  assert.equal(rTab.ok, true);
  assert.deepEqual(calls, [["tab", "myboard", null]]);

  // 5. waitForSelector skips .hidden, .search-hidden, and [hidden] elements, picking visible matches
  body.children = [];
  const hiddenPane = new FakeElement("div");
  hiddenPane.classList.add("hidden");
  const hiddenChild = new FakeElement("div");
  hiddenChild.setAttribute("data-ui-target", "settings.personal.mobile");
  hiddenPane.appendChild(hiddenChild);
  body.appendChild(hiddenPane);
  assert.equal(await waitForSelector('[data-ui-target="settings.personal.mobile"]', { root: body, timeoutMs: 0 }), null);

  const searchHiddenWrap = new FakeElement("div");
  searchHiddenWrap.classList.add("search-hidden");
  const searchHiddenChild = new FakeElement("div");
  searchHiddenChild.setAttribute("data-ui-target", "settings.personal.mobile");
  searchHiddenWrap.appendChild(searchHiddenChild);
  body.appendChild(searchHiddenWrap);
  assert.equal(await waitForSelector('[data-ui-target="settings.personal.mobile"]', { root: body, timeoutMs: 0 }), null);

  const hiddenAttrWrap = new FakeElement("div");
  hiddenAttrWrap.setAttribute("hidden", "");
  const hiddenAttrChild = new FakeElement("div");
  hiddenAttrChild.setAttribute("data-ui-target", "settings.personal.mobile");
  hiddenAttrWrap.appendChild(hiddenAttrChild);
  body.appendChild(hiddenAttrWrap);
  assert.equal(await waitForSelector('[data-ui-target="settings.personal.mobile"]', { root: body, timeoutMs: 0 }), null);

  const hiddenPropEl = new FakeElement("div");
  hiddenPropEl.hidden = true;
  hiddenPropEl.setAttribute("data-ui-target", "settings.personal.mobile");
  body.appendChild(hiddenPropEl);
  assert.equal(await waitForSelector('[data-ui-target="settings.personal.mobile"]', { root: body, timeoutMs: 0 }), null);

  const visibleMatch = new FakeElement("div");
  visibleMatch.setAttribute("data-ui-target", "settings.personal.mobile");
  body.appendChild(visibleMatch);
  assert.equal(await waitForSelector('[data-ui-target="settings.personal.mobile"]', { root: body, timeoutMs: 0 }), visibleMatch);

  highlightUiElement(targetEl, { durationMs: 5000 });
  assert.equal(targetEl.classList.contains("ark-ui-spotlight"), true);
  clearUiSpotlight();
  assert.equal(targetEl.classList.contains("ark-ui-spotlight"), false);
});

test("locateUiTarget handles concurrent superseded clicks and emits ui_locator.not_found toast", async () => {
  body.children = [];
  const toasts = [];
  const navCalls = [];
  const ctx = {
    S: { session: { user: "alice", role: "admin", is_admin: true, local: false } },
    openSettingsAt: (id) => navCalls.push(["settings", id]),
    navigateWorkspace: (ws, detail) => navCalls.push(["workspace", ws, detail]),
    navigate: (tab, detail) => navCalls.push(["tab", tab, detail]),
    toast: (msg, kind) => toasts.push([msg, kind]),
  };

  // 1. Missing selector emits ui_locator.not_found info toast unless silent: true
  const missingAction = {
    target_id: "settings.personal.mobile",
    kind: "settings",
    settings_tab: "mobile",
    selector: '[data-ui-target="settings.personal.mobile"]',
  };
  const rMissing = await locateUiTarget(ctx, missingAction, { root: body, timeoutMs: 0 });
  assert.equal(rMissing.ok, true);
  assert.equal(rMissing.highlighted, false);
  assert.equal(toasts.length, 1);
  assert.equal(toasts[0][1], "info");
  assert.ok(toasts[0][0].length > 0);

  toasts.length = 0;
  const rSilent = await locateUiTarget(ctx, missingAction, { root: body, timeoutMs: 0, silent: true });
  assert.equal(rSilent.ok, true);
  assert.equal(rSilent.highlighted, false);
  assert.equal(toasts.length, 0, "silent option must suppress ui_locator.not_found toast");

  // 2. Concurrent click supersedes an in-flight Simple Mode confirm dialog
  const st = new Map();
  const storage = { getItem: (k) => st.get(k) ?? null, setItem: (k, v) => st.set(k, String(v)) };
  setUiMode("simple", "alice", storage);
  navCalls.length = 0;
  toasts.length = 0;

  let resolveConfirm = null;
  const firstPromise = locateUiTarget(ctx, {
    target_id: "view.review",
    kind: "workspace",
    workspace: "research",
    detail: "review",
    full_mode_only: true,
  }, {
    storage,
    root: body,
    confirm: () => new Promise((res) => { resolveConfirm = res; }),
  });

  const secondEl = new FakeElement("div");
  secondEl.setAttribute("data-ui-target", "view.myboard");
  body.appendChild(secondEl);

  const secondRes = await locateUiTarget(ctx, {
    target_id: "view.myboard",
    kind: "tab",
    tab: "myboard",
    selector: '[data-ui-target="view.myboard"]',
  }, { root: body, durationMs: 20, timeoutMs: 50 });

  assert.equal(secondRes.ok, true);
  assert.equal(secondRes.highlighted, true);
  assert.equal(secondEl.classList.contains("ark-ui-spotlight"), true);

  resolveConfirm(true);
  const firstRes = await firstPromise;
  assert.deepEqual(firstRes, { ok: false, reason: "superseded" });
  assert.equal(isSimpleMode("alice", storage), true, "superseded confirm must not mutate UI mode");
  assert.deepEqual(navCalls, [["tab", "myboard", null]]);

  // 3. Concurrent click immediately cancels an active waitForSelector MutationObserver
  let disconnectedCount = 0;
  const prevMO = globalThis.MutationObserver;
  globalThis.MutationObserver = class FakeMutationObserver {
    constructor(cb) { this.cb = cb; }
    observe() {}
    disconnect() { disconnectedCount += 1; }
  };
  try {
    toasts.length = 0;
    navCalls.length = 0;
    const waitFirst = locateUiTarget(ctx, missingAction, { root: body, timeoutMs: 5000 });
    const waitSecond = await locateUiTarget(ctx, {
      target_id: "view.myboard",
      kind: "tab",
      tab: "myboard",
      selector: '[data-ui-target="view.myboard"]',
    }, { root: body, durationMs: 20, timeoutMs: 50 });
    const firstWaitRes = await waitFirst;
    assert.deepEqual(firstWaitRes, { ok: false, reason: "superseded" });
    assert.equal(waitSecond.ok, true);
    assert.equal(waitSecond.highlighted, true);
    assert.equal(disconnectedCount, 1, "active MutationObserver must be disconnected immediately");
    assert.equal(toasts.length, 0, "superseded wait must not show ui_locator.not_found toast");
  } finally {
    globalThis.MutationObserver = prevMO;
    clearUiSpotlight();
  }
});

test("tasks.js maps classic sessions view to view.sessions and app.js openSettingsAt strips settings/scope query params", () => {
  const tasksSrc = readFileSync(path.join(ROOT, "ark_studio/web/js/views/tasks.js"), "utf8");
  const targetMatch = tasksSrc.match(/const taskViewTarget =[\s\S]*?;/);
  assert.ok(targetMatch, "taskViewTarget assignment not found in tasks.js");
  assert.match(targetMatch[0], /S\.taskView === "sessions" \? "view\.sessions"/);

  const appSrc = readFileSync(path.join(ROOT, "ark_studio/web/js/app.js"), "utf8");
  const openFn = appSrc.match(/function openSettingsAt\(id\)\s*\{[\s\S]*?\n\}/);
  assert.ok(openFn, "openSettingsAt not found in app.js");
  assert.match(openFn[0], /new URLSearchParams\(location\.search\)/);
  assert.match(openFn[0], /searchParams\.delete\("settings"\)/);
  assert.match(openFn[0], /searchParams\.delete\("scope"\)/);
  assert.equal((openFn[0].match(/history\.replaceState/g) || []).length >= 2, true,
    "openSettingsAt should clean URL params for both non-settings and already-on-settings branches");
});

test("Go ui_targets.go stays 100% synced with web settings-tabs.js and data-ui-target anchors", () => {
  const goSrc = readFileSync(path.join(ROOT, "ark_studio/server/internal/chat/ui_targets.go"), "utf8");
  const webJsDir = path.join(ROOT, "ark_studio/web/js");
  const allWebSources = [];
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) walk(full);
      else if (entry.name.endsWith(".js")) allWebSources.push(readFileSync(full, "utf8"));
    }
  };
  walk(webJsDir);
  const webCorpus = allWebSources.join("\n");

  // Parse each struct literal entry from UITargets slice in ui_targets.go.
  const sliceMatch = goSrc.match(/var UITargets = \[\]UITarget\{([\s\S]*?)\n\}/);
  assert.ok(sliceMatch, "UITargets slice not found in ui_targets.go");
  const entries = [...sliceMatch[1].matchAll(/\{[\s\S]*?ID:\s*"([^"]+)"[\s\S]*?\n\t\},/g)];
  assert.ok(entries.length >= 30, `expected >= 30 UITargets entries, parsed ${entries.length}`);

  for (const [block, id] of entries) {
    const kind = block.match(/Kind:\s*"([^"]+)"/)?.[1];
    const settingsTab = block.match(/SettingsTab:\s*"([^"]+)"/)?.[1] || "";
    const selector = block.match(/Selector:\s*`([^`]+)`/)?.[1] || "";
    const fullModeOnly = /FullModeOnly:\s*true/.test(block);

    assert.ok(isSafeSelector(selector), `unsafe selector for ${id}: ${selector}`);
    const anchor = selector.match(/^\[data-ui-target="([^"]+)"\]$/)?.[1];
    assert.ok(anchor, `expected data-ui-target selector for ${id}, got ${selector}`);
    assert.ok(
      webCorpus.includes(`"${anchor}"`),
      `missing data-ui-target="${anchor}" in ark_studio/web/js/ for ${id}`,
    );

    if (kind === "settings") {
      const resolved = resolveSettingsTab(settingsTab);
      assert.ok(resolved, `SettingsTab "${settingsTab}" for ${id} did not resolve in settings-tabs.js`);
      const expectedFullOnly = !isTabVisibleInMode(resolved.tab, true);
      assert.equal(
        fullModeOnly,
        expectedFullOnly,
        `FullModeOnly mismatch for ${id} (tab=${resolved.tab}): Go=${fullModeOnly}, settings-tabs.js=${expectedFullOnly}`,
      );
    }
  }
});
