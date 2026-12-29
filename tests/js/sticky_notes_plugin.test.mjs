// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unit tests for the official Sticky Notes Board plugin model (T-1061 / D-0909).
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import vm from "node:vm";

import {
  STICKY_ENABLED_KEY,
  STICKY_STORAGE_PREFIX,
  adoptStickyNotes,
  compactMarkdownExcerpt,
  installStickyStorageSync,
  isLivingDoc,
  isStickyNotesEnabled,
  isStickyPinned,
  onStickyNotesChange,
  packStickyBento,
  parseStickyExcerptBlocks,
  pinStickyItem,
  readAllStickyNotes,
  readStickyNotes,
  reorderStickyItems,
  resolveStickySpan,
  setStickyNotesEnabled,
  stickyItemFromResource,
  stickyItemFromUnit,
  unpinStickyItem,
  writeStickyNotes,
} from "../../ark_studio/web/js/sticky-notes-model.js";
import {
  OFFICIAL_PLUGINS_CHANGED,
  OFFICIAL_PLUGIN_KEY_PREFIX,
  adoptOfficialPluginStates,
  createAccountPrefsSyncController,
  installAccountPrefsAutoRefresh,
  mergePrefsPatch,
  onOfficialPluginStateChange,
  readAllOfficialPluginStates,
  readOfficialPluginEnabled,
  setOfficialPluginEnabled,
} from "../../ark_studio/web/js/plugin-configs.js";

function memStorage() {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, String(v)),
    removeItem: (k) => m.delete(k),
    _map: m,
  };
}

test("T-1061: sticky notes plugin defaults OFF and toggles cleanly", () => {
  const st = memStorage();
  assert.equal(isStickyNotesEnabled(st), false);
  setStickyNotesEnabled(true, st);
  assert.equal(st.getItem(STICKY_ENABLED_KEY), "1");
  assert.equal(isStickyNotesEnabled(st), true);
  setStickyNotesEnabled(false, st);
  assert.equal(isStickyNotesEnabled(st), false);
});

test("T-1061: pinned items are project-scoped and preserve living-doc detection", () => {
  const st = memStorage();
  const living = stickyItemFromUnit({
    uid: "F-0023",
    type: "artifact",
    title: "【长期定时维护】活文档情报看板",
    tags: ["living-doc"],
    body: "# Header\n**Status**: green\n[Link](https://example.com)\n```js\nconst x=1\n```\nLine 2",
  });
  assert.equal(isLivingDoc(living), true);
  assert.equal(living.livingDoc, true);
  assert.equal(living.color, "sky");
  assert.ok(!living.excerpt.includes("```"));
  assert.ok(!living.excerpt.includes("# Header"));
  assert.ok(living.excerpt.includes("Link"));

  let sA = pinStickyItem(readStickyNotes("prj_a", st), living);
  sA = pinStickyItem(sA, stickyItemFromResource({ path: "/repo/docs/spec.md", hostId: "rp1" }));
  writeStickyNotes("prj_a", sA, st);

  assert.equal(isStickyPinned(readStickyNotes("prj_a", st), "F-0023"), true);
  assert.equal(readStickyNotes("prj_b", st).items.length, 0);

  const reordered = reorderStickyItems(readStickyNotes("prj_a", st), "F-0023", "res:rp1:/repo/docs/spec.md");
  assert.equal(reordered.items[0].uid, "F-0023");
  const removed = unpinStickyItem(reordered, "F-0023");
  assert.equal(removed.items.length, 1);
  assert.equal(removed.items[0].kind, "resource");
});

test("T-1061: compactMarkdownExcerpt strips formatting and caps length", () => {
  const out = compactMarkdownExcerpt("# Title\n> Quote\n| A | B |\n|---|---|\n| 1 | 2 |\n![img](x.png)", 40);
  assert.ok(!out.includes("![img]"));
  assert.ok(!out.includes("---"));
  assert.ok(out.length <= 40);
});

test("T-1061: packStickyBento densely packs mixed spans with zero overlaps and fills trailing gaps", () => {
  const items = [
    { uid: "F-1", title: "Living Board", excerpt: "a\nb\nc\nd\ne\nf", livingDoc: true, size: "auto" },
    { uid: "T-2", title: "Short note", excerpt: "hi", livingDoc: false, size: "auto" },
    { uid: "T-3", title: "Second short", excerpt: "ok", livingDoc: false, size: "auto" },
    { uid: "T-4", title: "Tall note", excerpt: "x", livingDoc: false, size: "1x2" },
  ];
  assert.deepEqual(resolveStickySpan(items[0], 4), { w: 2, h: 2 });
  assert.deepEqual(resolveStickySpan(items[1], 4), { w: 1, h: 1 });
  assert.deepEqual(resolveStickySpan(items[0], 1), { w: 1, h: 1 });

  const packed = packStickyBento(items, 4);
  assert.equal(packed.cols, 4);
  assert.equal(packed.placements.length, 4);
  // Assert zero overlaps across every placed tile pair.
  for (let i = 0; i < packed.placements.length; i += 1) {
    const a = packed.placements[i];
    assert.ok(a.col >= 0 && a.col + a.w <= packed.cols);
    for (let j = i + 1; j < packed.placements.length; j += 1) {
      const b = packed.placements[j];
      const overlap = a.col < b.col + b.w && a.col + a.w > b.col && a.row < b.row + b.h && a.row + a.h > b.row;
      assert.equal(overlap, false, `overlap between ${a.item.uid} and ${b.item.uid}`);
    }
  }
  // Verify total cell coverage fills row 0..rows-1 cleanly with minimal gaps.
  const covered = packed.placements.reduce((sum, p) => sum + p.w * p.h, 0);
  assert.ok(covered >= packed.cols * 2 - 1, `expected dense packing, covered=${covered}, rows=${packed.rows}`);
});

test("T-1061: two long auto cards stay side-by-side in a 2-col grid at cols=2, 3, and 4", () => {
  const longText = "Line 1\nLine 2\nLine 3\nLine 4\n".repeat(8);
  const two = [
    { uid: "F-0023", title: "Living Board", excerpt: longText, livingDoc: true, size: "auto" },
    { uid: "F-0029", title: "Course Report", excerpt: longText, livingDoc: false, size: "auto" },
  ];
  for (const cols of [2, 3, 4]) {
    const packed = packStickyBento(two, cols);
    assert.equal(packed.cols, 2, `expected balanced 2-col grid at cols=${cols}`);
    assert.equal(packed.rows, 2);
    assert.equal(packed.placements[0].col, 0);
    assert.equal(packed.placements[0].row, 0);
    assert.equal(packed.placements[0].w, 1);
    assert.equal(packed.placements[1].col, 1);
    assert.equal(packed.placements[1].row, 0);
    assert.equal(packed.placements[1].w, 1);
  }
  const mobile = packStickyBento(two, 1);
  assert.equal(mobile.cols, 1);
  assert.equal(mobile.rows, 2);
});

test("T-1061: parseStickyExcerptBlocks strips duplicate title and extracts meta/heading/bullets", () => {
  const title = "【长期定时维护·团队共享】SII 凸优化竞速全榜情报看板";
  const excerpt = `${title}\n最后刷新: 12:13 · 版本: rev.1726 · 队伍: 51\n一、核心态势\n- 本队排名：#7/51（37.909s）\n普通说明`;
  const blocks = parseStickyExcerptBlocks(excerpt, title);
  assert.equal(blocks[0].kind, "meta");
  assert.equal(blocks[0].pairs.length, 3);
  assert.deepEqual(blocks[1], { kind: "heading", text: "一、核心态势" });
  assert.deepEqual(blocks[2], { kind: "bullet", label: "本队排名", text: "#7/51（37.909s）" });
  assert.deepEqual(blocks[3], { kind: "text", text: "普通说明" });
});

test("T-1098: sticky notes sync via prefs.sticky_notes and strip markdown {#anchor} ids", () => {
  const map = new Map();
  const storage = {
    get length() { return map.size; },
    key(i) { return [...map.keys()][i] ?? null; },
    getItem(k) { return map.has(k) ? map.get(k) : null; },
    setItem(k, v) { map.set(k, String(v)); },
    removeItem(k) { map.delete(k); },
  };
  let notified = null;
  onStickyNotesChange((val) => { notified = val; });

  // 1. Anchor stripping on both excerpt generation and legacy stored excerpts.
  const ex = compactMarkdownExcerpt("## 核心指标总览 {#summary}\n- 数据：23 人", 200);
  assert.ok(!ex.includes("{#summary}"), ex);
  const blocks = parseStickyExcerptBlocks("核心指标总览 {#summary}\n- 指标：23", "");
  assert.equal(blocks[0].text, "核心指标总览");

  // 2. Local write notifies sync listener with project-keyed map.
  writeStickyNotes("prj_a", { version: 1, items: [{ uid: "F-0381", title: "GA4", color: "sky", size: "2x1", livingDoc: true }] }, storage);
  assert.equal(notified?.prj_a?.items?.[0]?.uid, "F-0381");
  assert.equal(notified?.prj_a?.items?.[0]?.size, "2x1");
  assert.equal(Object.keys(readAllStickyNotes(storage)).length, 1);

  // 3. When server has no sticky_notes yet, adopt returns local copy for one-time upload.
  const upload = adoptStickyNotes({}, storage);
  assert.equal(upload?.prj_a?.items?.[0]?.uid, "F-0381");

  // 4. When server provides sticky_notes, server wins and clears removed projects.
  assert.equal(adoptStickyNotes({ sticky_notes: { prj_b: { version: 1, items: [{ uid: "T-1", title: "Synced", color: "mint", size: "1x2" }] } } }, storage), null);
  assert.equal(readStickyNotes("prj_a", storage).items.length, 0);
  assert.equal(readStickyNotes("prj_b", storage).items[0].uid, "T-1");
  assert.equal(readStickyNotes("prj_b", storage).items[0].size, "1x2");
  onStickyNotesChange(null);
});

function createFakeWindow() {
  const listeners = new Map();
  return {
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, new Set());
      listeners.get(type).add(fn);
    },
    removeEventListener(type, fn) {
      listeners.get(type)?.delete(fn);
    },
    dispatchEvent(event) {
      for (const fn of [...(listeners.get(event.type) || [])]) fn(event);
      return true;
    },
  };
}

function enumerableStorage() {
  const map = new Map();
  return {
    get length() { return map.size; },
    key(i) { return [...map.keys()][i] ?? null; },
    getItem(k) { return map.has(k) ? map.get(k) : null; },
    setItem(k, v) { map.set(k, String(v)); },
    removeItem(k) { map.delete(k); },
  };
}

test("T-1136: writeStickyNotes emits per-project patches, adopt skips no-ops, and storage relays cross-tab", () => {
  const prevWin = globalThis.window;
  const fakeWin = createFakeWindow();
  globalThis.window = fakeWin;
  try {
    const storage = enumerableStorage();
    const patches = [];
    onStickyNotesChange((val) => patches.push(val));

    writeStickyNotes("prj_a", { version: 1, items: [{ uid: "T-101", title: "A" }] }, storage);
    writeStickyNotes("prj_b", { version: 1, items: [{ uid: "F-0023", title: "B" }] }, storage);
    assert.deepEqual(Object.keys(patches[0]), ["prj_a"]);
    assert.deepEqual(Object.keys(patches[1]), ["prj_b"]);

    // mergePrefsPatch preserves both projects within a debounce window and honors explicit null clear.
    const pending = {};
    mergePrefsPatch(pending, { sticky_notes: patches[0] });
    mergePrefsPatch(pending, { sticky_notes: patches[1] });
    assert.deepEqual(Object.keys(pending.sticky_notes).sort(), ["prj_a", "prj_b"]);
    mergePrefsPatch(pending, { sticky_notes: null });
    assert.equal(pending.sticky_notes, null);

    // Adopt identical state -> zero redundant ark:sticky-notes-changed events.
    const events = [];
    fakeWin.addEventListener("ark:sticky-notes-changed", (e) => events.push(e.detail));
    const exact = { sticky_notes: readAllStickyNotes(storage) };
    adoptStickyNotes(exact, storage);
    assert.equal(events.length, 0);

    // Adopt changed/deleted state -> exactly one event.
    adoptStickyNotes({ sticky_notes: { prj_b: exact.sticky_notes.prj_b } }, storage);
    assert.equal(events.length, 1);
    assert.equal(readStickyNotes("prj_a", storage).items.length, 0);

    // Cross-tab storage event relays matching key and ignores unrelated key.
    const uninstall = installStickyStorageSync();
    fakeWin.dispatchEvent({ type: "storage", key: "unrelated.key" });
    assert.equal(events.length, 1);
    fakeWin.dispatchEvent({ type: "storage", key: `${STICKY_STORAGE_PREFIX}prj_b` });
    assert.equal(events.length, 2);
    assert.equal(events[1].projectId, "prj_b");
    assert.equal(events[1].fromStorage, true);
    uninstall();
  } finally {
    onStickyNotesChange(null);
    globalThis.window = prevWin;
  }
});

test("T-1136: official plugin enable state syncs per plugin and auto-refresh throttles foreground pulls", () => {
  const prevWin = globalThis.window;
  const prevDoc = globalThis.document;
  const fakeWin = createFakeWindow();
  const docListeners = new Map();
  const fakeDoc = {
    visibilityState: "visible",
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, new Set());
      docListeners.get(type).add(fn);
    },
    removeEventListener(type, fn) {
      docListeners.get(type)?.delete(fn);
    },
    dispatchEvent(type) {
      for (const fn of [...(docListeners.get(type) || [])]) fn({ type });
    },
  };
  globalThis.window = fakeWin;
  globalThis.document = fakeDoc;
  try {
    const store = enumerableStorage();
    const sent = [];
    onOfficialPluginStateChange((patch) => sent.push(patch));
    const events = [];
    fakeWin.addEventListener(OFFICIAL_PLUGINS_CHANGED, (e) => events.push(e.detail));

    // Defaults: auto-research=true, git-graph=false, sticky-notes=false -> no migration upload needed.
    assert.equal(readOfficialPluginEnabled("auto-research", store), true);
    assert.equal(readOfficialPluginEnabled("sticky-notes", store), false);
    assert.equal(adoptOfficialPluginStates({}, store), null);

    // Local toggle writes expected key and emits per-plugin patch.
    setOfficialPluginEnabled("sticky-notes", true, store);
    setOfficialPluginEnabled("auto-research", false, store);
    assert.equal(store.getItem(`${OFFICIAL_PLUGIN_KEY_PREFIX}sticky-notes`), "1");
    assert.equal(store.getItem(`${OFFICIAL_PLUGIN_KEY_PREFIX}auto-research`), "0");
    assert.deepEqual(sent, [{ "sticky-notes": true }, { "auto-research": false }]);
    assert.deepEqual(readAllOfficialPluginStates(store), { "auto-research": false, "sticky-notes": true });

    // Server without official_plugins gets one-time migration upload of non-default toggles.
    assert.deepEqual(adoptOfficialPluginStates({}, store), { "auto-research": false, "sticky-notes": true });

    // Server with same values emits no change event; differing values update & notify.
    adoptOfficialPluginStates({ official_plugins: { "sticky-notes": true, "auto-research": false } }, store);
    assert.equal(events.length, 0);
    adoptOfficialPluginStates({ official_plugins: { "sticky-notes": false, "git-graph": true } }, store);
    assert.equal(events.length, 1);
    assert.deepEqual(events[0].states, { "sticky-notes": false, "git-graph": true });
    assert.equal(readOfficialPluginEnabled("sticky-notes", store), false);
    assert.equal(readOfficialPluginEnabled("git-graph", store), true);

    // mergePrefsPatch keeps sibling plugin toggles within the debounce window.
    const pending = {};
    mergePrefsPatch(pending, { official_plugins: { "sticky-notes": true } });
    mergePrefsPatch(pending, { official_plugins: { "git-graph": false } });
    assert.deepEqual(pending.official_plugins, { "sticky-notes": true, "git-graph": false });

    // Foreground visibilitychange throttling + cross-tab storage relay.
    let now = 1000;
    let pulls = 0;
    let persist = true;
    const uninstall = installAccountPrefsAutoRefresh({
      shouldRefresh: () => persist,
      refresh: () => { pulls += 1; },
      cooldownMs: 15000,
      now: () => now,
    });
    now = 5000;
    fakeDoc.dispatchEvent("visibilitychange");
    assert.equal(pulls, 0, "throttled before cooldown");
    now = 16000;
    fakeDoc.visibilityState = "hidden";
    fakeDoc.dispatchEvent("visibilitychange");
    assert.equal(pulls, 0, "ignored while hidden");
    fakeDoc.visibilityState = "visible";
    persist = false;
    fakeDoc.dispatchEvent("visibilitychange");
    assert.equal(pulls, 0, "ignored when not persistable");
    persist = true;
    fakeDoc.dispatchEvent("visibilitychange");
    assert.equal(pulls, 1, "pulls once after cooldown while visible");

    fakeWin.dispatchEvent({ type: "storage", key: `${OFFICIAL_PLUGIN_KEY_PREFIX}sticky-notes` });
    assert.equal(events.length, 2);
    assert.equal(events[1].fromStorage, true);
    uninstall();
  } finally {
    onOfficialPluginStateChange(null);
    globalThis.window = prevWin;
    globalThis.document = prevDoc;
  }
});

test("T-1136: plugin-sticky-notes uses projectApi(pid), rejects cross-project responses, and destroys stale timers", async () => {
  const webUrl = new URL("../../ark_studio/web/js/", import.meta.url);
  const store = enumerableStorage();
  const fakeWin = createFakeWindow();
  const calls = [];
  const intervals = [];
  const clearedIntervals = [];
  const state = { project: { id: "prj_a" } };

  const makeEl = (tag, attrs = {}, ...children) => {
    const safeAttrs = attrs || {};
    const el = {
      tag,
      attrs: safeAttrs,
      dataset: { ...(safeAttrs.dataset || {}) },
      style: { setProperty() {} },
      classList: { add() {}, remove() {}, toggle() {} },
      children: children.flat().filter(Boolean),
      isConnected: false,
      textContent: "",
      appendChild(c) { this.children.push(c); return c; },
      querySelectorAll() { return []; },
      getBoundingClientRect() { return { width: 1000 }; },
    };
    return el;
  };

  let nextIntervalId = 1;
  const ctx = vm.createContext({
    window: fakeWin,
    document: { visibilityState: "visible" },
    localStorage: store,
    Element: class {},
    CustomEvent: class CustomEvent { constructor(type, init = {}) { this.type = type; this.detail = init.detail; } },
    setTimeout,
    clearTimeout,
    setInterval(fn, ms) {
      const id = nextIntervalId++;
      intervals.push({ id, fn, ms });
      return id;
    },
    clearInterval(id) {
      clearedIntervals.push(id);
    },
  });

  const synth = (exports) => new vm.SyntheticModule(Object.keys(exports), function () {
    for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
  }, { context: ctx });

  const modelMod = new vm.SourceTextModule(await readFile(new URL("sticky-notes-model.js", webUrl), "utf8"), { context: ctx });
  const cfgMod = new vm.SourceTextModule(await readFile(new URL("plugin-configs.js", webUrl), "utf8"), { context: ctx });
  await modelMod.link(() => { throw new Error("unexpected import"); });
  await cfgMod.link(() => { throw new Error("unexpected import"); });
  await modelMod.evaluate();
  await cfgMod.evaluate();

  const stubs = {
    "./dom.js": { h: makeEl, clear(el) { el.children = []; }, relativeTime: () => "now" },
    "./i18n.js": { t: (k) => k, statusLabel: (s) => s, typeLabel: (t) => t },
    "./icons.js": { icon: () => makeEl("svg") },
    "./api.js": {
      api: {
        async unit(uid) {
          calls.push({ project: null, uid });
          return { unit: { uid, project_id: "prj_b", title: "LEAKED", body: "WRONG PROJECT" } };
        },
      },
      projectApi(pid) {
        return {
          async unit(uid) {
            calls.push({ project: pid, uid });
            if (uid === "F-0023" && pid === "prj_a") {
              return { unit: { uid: "F-0023", project_id: "prj_a", title: "SII Board", body: "Real prj_a body", tags: ["living-doc"] } };
            }
            return { unit: { uid, project_id: "prj_b", title: "WRONG", body: "WRONG" } };
          },
        };
      },
    },
    "./components.js": { toast() {} },
    "./context-menu.js": { openContextMenu() {} },
    "./plugin-core.js": { pluginRegistry: { createScope: () => ({ registerCommand() {}, registerMenu() {}, onDispose() {}, dispose() {} }) } },
    "./home-widget-registry.js": { registerHomeWidget: () => () => {} },
  };

  const mod = new vm.SourceTextModule(await readFile(new URL("plugin-sticky-notes.js", webUrl), "utf8"), { context: ctx });
  await mod.link((spec) => {
    if (spec === "./sticky-notes-model.js") return modelMod;
    if (spec === "./plugin-configs.js") return cfgMod;
    if (stubs[spec]) return synth(stubs[spec]);
    throw new Error(`unexpected import ${spec}`);
  });
  await mod.evaluate();

  // Seed a living doc F-0023 in prj_a.
  modelMod.namespace.writeStickyNotes("prj_a", {
    version: 1,
    items: [{ uid: "F-0023", title: "Old title", excerpt: "Old", livingDoc: true, type: "artifact" }],
  }, store, { notify: false });
  modelMod.namespace.setStickyNotesEnabled(true, store);
  let notifyCount = 0;
  modelMod.namespace.onStickyNotesChange(() => { notifyCount += 1; });

  const hostCtx = { S: state };
  mod.namespace.syncStickyNotesPlugin(hostCtx);
  const widget = mod.namespace.renderStickyNotesWidget(hostCtx);
  await new Promise((r) => setImmediate(r));

  // Must request via projectApi("prj_a"), never un-scoped api.unit().
  assert.deepEqual(calls, [{ project: "prj_a", uid: "F-0023" }]);
  assert.equal(modelMod.namespace.readStickyNotes("prj_a", store).items[0].title, "SII Board");
  assert.equal(notifyCount, 1);

  // Switch active project to prj_b -> old widget timer self-destroys instead of polling prj_b.
  assert.equal(intervals.length, 1);
  state.project = { id: "prj_b" };
  intervals[0].fn();
  assert.ok(clearedIntervals.includes(intervals[0].id), "stale project timer must clear itself");

  // Also verify detached-after-mount auto-destroy.
  state.project = { id: "prj_a" };
  const widget2 = mod.namespace.renderStickyNotesWidget(hostCtx);
  await new Promise((r) => setImmediate(r));
  widget2.element.isConnected = true;
  intervals[1].fn();
  assert.equal(clearedIntervals.includes(intervals[1].id), false, "connected widget stays alive");
  widget2.element.isConnected = false;
  intervals[1].fn();
  assert.ok(clearedIntervals.includes(intervals[1].id), "disconnected widget timer must clear itself");

  // Timestamp-only living-doc refresh must NOT trigger account sync notify.
  const beforeNotify = notifyCount;
  await new Promise((r) => setImmediate(r));
  assert.equal(notifyCount, beforeNotify);

  // Static check: overview.js tears down prior boardController; plugins badge is scoped to user plugins only.
  const overviewSrc = await readFile(new URL("views/overview.js", webUrl), "utf8");
  const settingsSrc = await readFile(new URL("views/settings.js", webUrl), "utf8");
  const panelSrc = await readFile(new URL("plugins-panel.js", webUrl), "utf8");
  assert.match(overviewSrc, /host\.__destroyHomeBoard\?\.\(\);\s*host\.__destroyHomeBoard\s*=\s*null;\s*cleanupPluginSlots\(host\);\s*clear\(host\);/);
  assert.match(overviewSrc, /host\.__destroyHomeBoard\s*=\s*\(\)\s*=>\s*boardController\?\.destroy\?\.\(\);/);
  assert.doesNotMatch(settingsSrc, /if\s*\(id\s*===\s*"plugins"\)\s*pills\.push\(deviceBadge/);
  assert.match(panelSrc, /plugins\.mine_title[\s\S]{0,220}settings\.on_device\.installed/);
});

test("T-1185: plugin-menus resolves dynamic title/icon functions for menu items and title actions", async () => {
  const webUrl = new URL("../../ark_studio/web/js/", import.meta.url);
  const makeEl = (tag, attrs = {}, ...children) => ({
    tag,
    attrs: attrs || {},
    dataset: { ...(attrs?.dataset || {}) },
    children: children.flat().filter(Boolean),
  });
  const ctx = vm.createContext({
    console, Object, Array, Map, Set, Number, String, Boolean, Math, JSON, Promise, Error,
  });
  const synth = (exports) => new vm.SyntheticModule(Object.keys(exports), function () {
    for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
  }, { context: ctx });
  const coreMod = new vm.SourceTextModule(await readFile(new URL("plugin-core.js", webUrl), "utf8"), { context: ctx });
  await coreMod.link(() => { throw new Error("unexpected import"); });
  await coreMod.evaluate();
  const menusMod = new vm.SourceTextModule(await readFile(new URL("plugin-menus.js", webUrl), "utf8"), { context: ctx });
  await menusMod.link((spec) => {
    if (spec === "./dom.js") return synth({ h: makeEl });
    if (spec === "./icons.js") return synth({ icon: (name) => ({ tag: "svg", name }) });
    if (spec === "./plugin-core.js") return coreMod;
    throw new Error(`unexpected import ${spec}`);
  });
  await menusMod.evaluate();

  const reg = coreMod.namespace.createPluginRegistry();
  const scope = reg.createScope("demo-plugin");
  scope.registerCommand({ id: "demo.toggle", title: "Fallback Cmd", icon: "star", handler: () => true });
  scope.registerMenu("node/context", {
    command: "demo.toggle",
    title: (payload, c) => (payload?.pinned ? `Unpin ${c?.env}` : `Pin ${c?.env}`),
    icon: (payload) => (payload?.pinned ? "x" : "pin"),
  });
  scope.registerMenu("node/context", {
    command: "demo.toggle",
    title: () => "   ",
    icon: () => { throw new Error("boom"); },
  });
  scope.registerMenu("node/context", {
    command: "demo.toggle",
    title: "Static Label",
    icon: "edit",
  });
  scope.registerMenu("editor/title", {
    command: "demo.toggle",
    title: (payload) => (payload?.dirty ? "Save Draft" : ""),
    icon: (payload) => (payload?.dirty ? "save" : ""),
  });

  const unpinned = menusMod.namespace.pluginMenuItems("node/context", { env: "prod" }, { pinned: false }, { registry: reg });
  assert.equal(unpinned[0].label, "Pin prod");
  assert.equal(unpinned[0].icon, "pin");
  assert.equal(unpinned[1].label, "Fallback Cmd");
  assert.equal(unpinned[1].icon, "star");
  assert.equal(unpinned[2].label, "Static Label");
  assert.equal(unpinned[2].icon, "edit");

  const pinned = menusMod.namespace.pluginMenuItems("node/context", { env: "stage" }, { pinned: true }, { registry: reg });
  assert.equal(pinned[0].label, "Unpin stage");
  assert.equal(pinned[0].icon, "x");

  const dirtyBtns = menusMod.namespace.pluginTitleActions("editor/title", {}, { dirty: true }, { registry: reg });
  assert.equal(dirtyBtns[0].attrs.title, "Save Draft");
  assert.equal(dirtyBtns[0].attrs["aria-label"], "Save Draft");
  assert.equal(dirtyBtns[0].children[0].name, "save");

  const cleanBtns = menusMod.namespace.pluginTitleActions("editor/title", {}, { dirty: false }, { registry: reg });
  assert.equal(cleanBtns[0].attrs.title, "Fallback Cmd");
  assert.equal(cleanBtns[0].children[0].name, "star");

  // No command icon fallback -> "puzzle", no command title fallback -> item.command.
  scope.registerMenu("topic/context", { command: "demo.bare", title: () => "", icon: () => "" });
  const bare = menusMod.namespace.pluginMenuItems("topic/context", {}, {}, { registry: reg });
  assert.equal(bare[0].label, "demo.bare");
  assert.equal(bare[0].icon, "puzzle");
});

test("T-1185: sticky notes node/context and resource/context labels flip with pin state", async () => {
  const webUrl = new URL("../../ark_studio/web/js/", import.meta.url);
  const store = enumerableStorage();
  const fakeWin = createFakeWindow();
  const makeEl = (tag, attrs = {}, ...children) => ({
    tag, attrs: attrs || {}, dataset: { ...(attrs?.dataset || {}) }, children: children.flat().filter(Boolean),
  });
  const ctx = vm.createContext({
    window: fakeWin,
    document: { visibilityState: "visible" },
    localStorage: store,
    CustomEvent: class CustomEvent { constructor(type, init = {}) { this.type = type; this.detail = init.detail; } },
    console, Object, Array, Map, Set, Number, String, Boolean, Math, JSON, Promise, Error,
  });
  const synth = (exports) => new vm.SyntheticModule(Object.keys(exports), function () {
    for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
  }, { context: ctx });

  const coreMod = new vm.SourceTextModule(await readFile(new URL("plugin-core.js", webUrl), "utf8"), { context: ctx });
  const modelMod = new vm.SourceTextModule(await readFile(new URL("sticky-notes-model.js", webUrl), "utf8"), { context: ctx });
  const cfgMod = new vm.SourceTextModule(await readFile(new URL("plugin-configs.js", webUrl), "utf8"), { context: ctx });
  await coreMod.link(() => { throw new Error("unexpected import"); });
  await modelMod.link(() => { throw new Error("unexpected import"); });
  await cfgMod.link(() => { throw new Error("unexpected import"); });
  await Promise.all([coreMod.evaluate(), modelMod.evaluate(), cfgMod.evaluate()]);

  const menusMod = new vm.SourceTextModule(await readFile(new URL("plugin-menus.js", webUrl), "utf8"), { context: ctx });
  await menusMod.link((spec) => {
    if (spec === "./dom.js") return synth({ h: makeEl });
    if (spec === "./icons.js") return synth({ icon: (name) => ({ name }) });
    if (spec === "./plugin-core.js") return coreMod;
    throw new Error(`unexpected import ${spec}`);
  });
  await menusMod.evaluate();

  const stickyMod = new vm.SourceTextModule(await readFile(new URL("plugin-sticky-notes.js", webUrl), "utf8"), { context: ctx });
  await stickyMod.link((spec) => {
    if (spec === "./sticky-notes-model.js") return modelMod;
    if (spec === "./plugin-configs.js") return cfgMod;
    if (spec === "./plugin-core.js") return coreMod;
    if (spec === "./dom.js") return synth({ h: makeEl, clear() {}, relativeTime: () => "now" });
    if (spec === "./i18n.js") return synth({ t: (k) => k, statusLabel: (s) => s, typeLabel: (t) => t });
    if (spec === "./icons.js") return synth({ icon: () => makeEl("svg") });
    if (spec === "./api.js") return synth({ api: { unit: async () => null }, projectApi: () => ({ unit: async () => null }) });
    if (spec === "./components.js") return synth({ toast() {} });
    if (spec === "./context-menu.js") return synth({ openContextMenu() {} });
    if (spec === "./home-widget-registry.js") return synth({ registerHomeWidget: () => () => {} });
    throw new Error(`unexpected import ${spec}`);
  });
  await stickyMod.evaluate();

  modelMod.namespace.setStickyNotesEnabled(true, store);
  const hostCtx = { S: { project: { id: "prj_x" } } };
  const scope = stickyMod.namespace.syncStickyNotesPlugin(hostCtx, { registry: coreMod.namespace.pluginRegistry });
  try {
    const unitPayload = { uid: "T-1185", title: "Sync", body: "content" };
    const nodeBefore = menusMod.namespace.pluginMenuItems("node/context", {}, unitPayload);
    assert.equal(nodeBefore[0].label, "plugins.sticky_notes.menu_pin_action");

    await nodeBefore[0].onClick();
    const nodeAfter = menusMod.namespace.pluginMenuItems("node/context", {}, unitPayload);
    assert.equal(nodeAfter[0].label, "plugins.sticky_notes.menu_unpin_action");

    await nodeAfter[0].onClick();
    const nodeUnpinned = menusMod.namespace.pluginMenuItems("node/context", {}, unitPayload);
    assert.equal(nodeUnpinned[0].label, "plugins.sticky_notes.menu_pin_action");

    const resPayload = { path: "/repo/README.md", hostId: "rp1", deviceOnline: true };
    const resBefore = menusMod.namespace.pluginMenuItems("resource/context", {}, resPayload);
    assert.equal(resBefore[0].label, "plugins.sticky_notes.menu_pin_action");

    resBefore[0].onClick();
    const resAfter = menusMod.namespace.pluginMenuItems("resource/context", {}, resPayload);
    assert.equal(resAfter[0].label, "plugins.sticky_notes.menu_unpin_action");

    // Project scoping: prj_y still sees pin action.
    hostCtx.S.project.id = "prj_y";
    const otherProj = menusMod.namespace.pluginMenuItems("resource/context", {}, resPayload);
    assert.equal(otherProj[0].label, "plugins.sticky_notes.menu_pin_action");
  } finally {
    scope?.dispose();
  }
});

test("T-1185: installAccountPrefsAutoRefresh shares cooldown across visibilitychange, focus, online and cleans up", () => {
  const prevWin = globalThis.window;
  const prevDoc = globalThis.document;
  const fakeWin = createFakeWindow();
  const docListeners = new Map();
  const fakeDoc = {
    visibilityState: "visible",
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, new Set());
      docListeners.get(type).add(fn);
    },
    removeEventListener(type, fn) {
      docListeners.get(type)?.delete(fn);
    },
    dispatchEvent(type) {
      for (const fn of [...(docListeners.get(type) || [])]) fn({ type });
    },
  };
  globalThis.window = fakeWin;
  globalThis.document = fakeDoc;
  try {
    let now = 0;
    const sources = [];
    const uninstall = installAccountPrefsAutoRefresh({
      shouldRefresh: () => true,
      refresh: (src) => sources.push(src),
      cooldownMs: 15000,
      now: () => now,
    });

    now = 5000;
    fakeWin.dispatchEvent({ type: "focus" });
    fakeWin.dispatchEvent({ type: "online" });
    assert.deepEqual(sources, [], "focus and online share initial cooldown");

    now = 15000;
    fakeWin.dispatchEvent({ type: "focus" });
    assert.deepEqual(sources, ["focus"]);

    now = 20000;
    fakeWin.dispatchEvent({ type: "online" });
    fakeDoc.dispatchEvent("visibilitychange");
    assert.deepEqual(sources, ["focus"], "online and visibilitychange throttled by focus pull");

    now = 30000;
    fakeDoc.visibilityState = "hidden";
    fakeWin.dispatchEvent({ type: "online" });
    assert.deepEqual(sources, ["focus"], "ignored while hidden");

    fakeDoc.visibilityState = "visible";
    fakeWin.dispatchEvent({ type: "online" });
    assert.deepEqual(sources, ["focus", "online"]);

    now = 45000;
    fakeDoc.dispatchEvent("visibilitychange");
    assert.deepEqual(sources, ["focus", "online", "visibilitychange"]);

    // Disposer removes all listeners cleanly.
    uninstall();
    now = 100000;
    fakeWin.dispatchEvent({ type: "focus" });
    fakeWin.dispatchEvent({ type: "online" });
    fakeDoc.dispatchEvent("visibilitychange");
    assert.deepEqual(sources, ["focus", "online", "visibilitychange"]);
  } finally {
    globalThis.window = prevWin;
    globalThis.document = prevDoc;
  }
});

test("T-1185: account prefs sync guards refresh vs pending/in-flight writes and keeps failed patches for retry", async () => {
  const timers = new Map();
  let nextTimerId = 1;
  const persisted = [];
  const errors = [];
  const adopted = [];
  let persistHandler = async (patch) => ({ profile: { prefs: patch } });
  let fetchHandler = async () => ({ profile: { prefs: { sticky_notes: { prj_a: { version: 1, items: [] } } } } });
  let fetchCount = 0;

  const ctrl = createAccountPrefsSyncController({
    canPersist: () => true,
    persist: (patch) => {
      persisted.push(structuredClone(patch));
      return persistHandler(patch);
    },
    fetchFresh: () => {
      fetchCount += 1;
      return fetchHandler();
    },
    onPersistError: (err, patch) => errors.push({ err, patch }),
    onAdopt: (profile) => adopted.push(profile),
    debounceMs: 400,
    setTimer: (fn) => {
      const id = nextTimerId++;
      timers.set(id, fn);
      return id;
    },
    clearTimer: (id) => { timers.delete(id); },
  });

  const runTimer = async () => {
    const first = timers.entries().next();
    if (first.done) return;
    const [id, fn] = first.value;
    timers.delete(id);
    await fn();
  };

  // 1. Refresh while debounce timer is pending skips stale adopt, then refreshes after persist finishes.
  ctrl.queue({ sticky_notes: { prj_a: { version: 1, items: [{ uid: "T-1" }] } } });
  await ctrl.refresh();
  assert.equal(fetchCount, 0);
  assert.equal(adopted.length, 0);
  await runTimer();
  await new Promise((r) => setImmediate(r));
  assert.equal(persisted.length, 1);
  assert.equal(fetchCount, 1, "follow-up refresh runs once persist completes");
  assert.equal(adopted.length, 1);

  // 2. Refresh while persist is in flight does not adopt stale server data.
  let resolvePersist;
  persistHandler = () => new Promise((resolve) => { resolvePersist = resolve; });
  ctrl.queue({ sticky_notes: { prj_a: { version: 1, items: [{ uid: "T-2" }] } } });
  const flushPromise = runTimer();
  const refreshDuringPersist = ctrl.refresh();
  await new Promise((r) => setImmediate(r));
  assert.equal(fetchCount, 1, "no fetch while PATCH in flight");
  resolvePersist({ profile: { prefs: {} } });
  await Promise.all([flushPromise, refreshDuringPersist]);
  await new Promise((r) => setImmediate(r));
  assert.equal(fetchCount, 2, "follow-up refresh fires after in-flight PATCH");
  assert.equal(adopted.length, 2);

  // 3. Edit queued mid-fetch invalidates the stale GET response and refreshes after save.
  let resolveFetch;
  fetchHandler = () => new Promise((resolve) => { resolveFetch = resolve; });
  persistHandler = async (patch) => ({ profile: { prefs: patch } });
  const midFetchRefresh = ctrl.refresh();
  ctrl.queue({ lang: "zh" });
  resolveFetch({ profile: { prefs: { lang: "en" } } });
  await midFetchRefresh;
  assert.equal(adopted.length, 2, "stale mid-fetch snapshot must not be adopted");
  fetchHandler = async () => ({ profile: { prefs: { lang: "zh" } } });
  await runTimer();
  await new Promise((r) => setImmediate(r));
  assert.equal(adopted.length, 3);
  assert.equal(adopted[2].prefs.lang, "zh");

  // 4. Failed persist keeps patch underneath newer edits, reports error, blocks stale refresh, retries on online.
  persistHandler = async () => { throw new Error("network down"); };
  ctrl.queue({ sticky_notes: { prj_a: { version: 1, items: [{ uid: "A1" }] }, prj_b: { version: 1, items: [{ uid: "B1" }] } }, theme: "dark" });
  await runTimer();
  assert.equal(errors.length, 1);
  assert.equal(ctrl.hasPendingOrInFlight(), true);

  // Non-online refresh must NOT adopt stale server state or spam another PATCH.
  const persistedBefore = persisted.length;
  await ctrl.refresh();
  assert.equal(persisted.length, persistedBefore);
  assert.equal(adopted.length, 3);

  // Newer edit overrides prj_a while keeping failed prj_b and theme!
  persistHandler = async (patch) => ({ profile: { prefs: patch } });
  ctrl.queue({ sticky_notes: { prj_a: { version: 1, items: [{ uid: "A2" }] } } });
  await runTimer();
  await new Promise((r) => setImmediate(r));
  const merged = persisted.at(-1);
  assert.equal(merged.theme, "dark");
  assert.equal(merged.sticky_notes.prj_a.items[0].uid, "A2");
  assert.equal(merged.sticky_notes.prj_b.items[0].uid, "B1");
  assert.equal(ctrl.hasPendingOrInFlight(), false);
  assert.equal(adopted.length, 4, "deferred refresh ran once retry succeeded");

  // 5. Failed persist retried directly via refresh({ retryPending: true }) (online event).
  persistHandler = async () => { throw new Error("offline again"); };
  ctrl.queue({ lang: "en" });
  await runTimer();
  assert.equal(errors.length, 2);
  persistHandler = async (patch) => ({ profile: { prefs: patch } });
  await ctrl.refresh({ retryPending: true });
  await new Promise((r) => setImmediate(r));
  assert.equal(persisted.at(-1).lang, "en");
  assert.equal(ctrl.hasPendingOrInFlight(), false);
  assert.equal(adopted.length, 5);
});

test("T-1185: profile.js wires prefs sync controller and surfaces error toast on failed PATCH", async () => {
  const webUrl = new URL("../../ark_studio/web/js/", import.meta.url);
  const store = enumerableStorage();
  const fakeWin = createFakeWindow();
  const toasts = [];
  const adoptedEvents = [];
  let updateCalls = 0;
  let meCalls = 0;
  let failNext = true;
  let resolveMe = null;

  fakeWin.addEventListener("ark:profile-refreshed", (e) => adoptedEvents.push(e.detail));
  const ctx = vm.createContext({
    localStorage: store,
    location: { search: "" },
    window: fakeWin,
    document: { visibilityState: "visible", addEventListener() {}, removeEventListener() {} },
    CustomEvent: class CustomEvent { constructor(type, init = {}) { this.type = type; this.detail = init.detail; } },
    setTimeout,
    clearTimeout,
    URLSearchParams,
    console,
  });
  const stub = (names, values = {}) => function () {
    for (const name of names) this.setExport(name, values[name] || (() => ({})));
  };
  const readWeb = (name) => readFile(new URL(name, webUrl), "utf8");
  const mod = new vm.SourceTextModule(await readWeb("profile.js"), { context: ctx });
  await mod.link(async (spec, parent) => {
    const source = await readWeb(spec.slice(2));
    if (spec === "./plugin-configs.js" || spec === "./sticky-notes-model.js") {
      const real = new vm.SourceTextModule(source, { context: parent.context });
      await real.link(() => { throw new Error("unexpected import"); });
      return real;
    }
    const names = [...new Set([...source.matchAll(/export (?:async )?(?:function\*?|class|const|let) (\w+)/g)].map((m) => m[1]))];
    if (spec === "./api.js") {
      return new vm.SyntheticModule(names, stub(names, {
        api: {
          me: () => {
            meCalls += 1;
            return new Promise((resolve) => { resolveMe = resolve; });
          },
          updateMe: async (body) => {
            updateCalls += 1;
            if (failNext) throw new Error("500");
            return { profile: { permissions: { read_only: false }, prefs: { ...body.prefs } } };
          },
        },
      }), { context: parent.context });
    }
    if (spec === "./components.js") {
      return new vm.SyntheticModule(names, stub(names, {
        toast: (msg, kind) => toasts.push({ msg, kind }),
      }), { context: parent.context });
    }
    if (spec === "./i18n.js") {
      return new vm.SyntheticModule(names, stub(names, { t: (k) => k, getLang: () => "en" }), { context: parent.context });
    }
    if (spec === "./shortcuts.js") return new vm.SyntheticModule(names, stub(names, { hasCustomShortcuts: () => false }), { context: parent.context });
    if (spec === "./guidance-model.js") return new vm.SyntheticModule(names, stub(names, { hasGuidanceProgress: () => false }), { context: parent.context });
    if (spec === "./onboarding-flow-model.js") return new vm.SyntheticModule(names, stub(names, { syncOnboardingPrefs: () => null, reconcileFreshAccountStorage: () => ({ reset: false }) }), { context: parent.context });
    if (spec === "./session-steer-pref.js") return new vm.SyntheticModule(names, stub(names, { adoptSessionSteerMode: () => null }), { context: parent.context });
    if (spec === "./home-filter-model.js") return new vm.SyntheticModule(names, stub(names, { homeFilterMigration: () => null }), { context: parent.context });
    if (spec === "./home-layout-model.js") return new vm.SyntheticModule(names, stub(names, { homeLayoutFromPrefs: () => null, homeLayoutMigration: () => null }), { context: parent.context });
    if (spec === "./token-curve-prefs.js") return new vm.SyntheticModule(names, stub(names, { adoptTokenCurvePrefs: () => null }), { context: parent.context });
    if (spec === "./state.js") return new vm.SyntheticModule(names, stub(names, { S: {} }), { context: parent.context });
    return new vm.SyntheticModule(names, stub(names), { context: parent.context });
  });
  await mod.evaluate();

  const profile = { permissions: { read_only: false }, prefs: { sticky_notes: { prj_a: { version: 1, items: [] } } } };
  mod.namespace.initProfilePrefs(profile);
  assert.equal(meCalls, 1);
  // Queue a local pref edit while initial GET /api/me is still in flight.
  fakeWin.dispatchEvent({ type: "ark:pref-change", detail: { lang: "zh" } });
  // Stale GET resolves with old lang="en" -> must be ignored because local edit is pending!
  resolveMe({ profile: { permissions: { read_only: false }, prefs: { lang: "en", sticky_notes: { prj_a: { version: 1, items: [] } } } } });
  await new Promise((r) => setTimeout(r, 460));
  assert.equal(adoptedEvents.length, 0, "stale GET must not overwrite pending local edit");
  assert.equal(updateCalls, 1);
  assert.deepEqual(toasts, [{ msg: "profile.prefs_sync_failed", kind: "err" }]);

  // Online retry succeeds and triggers deferred refresh.
  failNext = false;
  await mod.namespace.refreshAccountPrefs("online");
  await new Promise((r) => setImmediate(r));
  resolveMe({ profile: { permissions: { read_only: false }, prefs: { lang: "zh", sticky_notes: { prj_a: { version: 1, items: [] } } } } });
  await new Promise((r) => setImmediate(r));
  assert.equal(updateCalls, 2);
  assert.equal(meCalls, 2);
  assert.equal(adoptedEvents.length, 1);
  assert.equal(adoptedEvents[0].prefs.lang, "zh");
});
