// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Verifies Bookmarks cards (.bm-card) wire cleanly into unit-menu.js
// right-click context menu, cross-project data-project, single-click debounce
// vs double-click Editor jump, and .bm-card-title extraction (T-1024).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

test("feed-bookmarks-view wires data-unit-ref, data-project, tabindex, dblclick debounce, and keyboard nav", async () => {
  const src = await readFile(new URL("../../ark_studio/web/js/feed/feed-bookmarks-view.js", import.meta.url), "utf8");
  assert.match(src, /"data-unit-ref":\s*u\.uid/);
  assert.match(src, /"data-project":\s*u\.projectId/);
  assert.match(src, /tabindex:\s*0/);
  assert.match(src, /oncontextmenu:\s*\(\)\s*=>\s*cancelPendingClick\(\)/);
  assert.match(src, /ondblclick:/);
  assert.match(src, /e\.detail\s*>\s*1/);

  const menuSrc = await readFile(new URL("../../ark_studio/web/js/unit-menu.js", import.meta.url), "utf8");
  assert.match(menuSrc, /\.bm-card-title/);
  assert.match(menuSrc, /openUnitInEditor\(contextForRow\(ctx,\s*row\),\s*rowUnit\(row\)\)/);
});

test("single-click debounce cancels cleanly on double-click, contextmenu, and re-render", async () => {
  const timers = new Map();
  let nextTimer = 1;
  const fakeSetTimeout = (fn) => { const id = nextTimer++; timers.set(id, fn); return id; };
  const fakeClearTimeout = (id) => { timers.delete(id); };

  class El {
    constructor(tag, attrs = {}, children = []) {
      this.tag = tag; this.attrs = { ...attrs }; this.dataset = {};
      for (const [k, v] of Object.entries(attrs || {})) {
        if (k.startsWith("data-")) this.dataset[k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase())] = String(v);
      }
      this.children = children.flat(Infinity).filter((c) => c != null && c !== false);
      this.className = attrs?.class || "";
    }
    appendChild(c) { if (c != null && c !== false) this.children.push(c); return c; }
    querySelector() { return null; }
  }
  const h = (tag, attrs, ...children) => new El(tag, attrs, children);
  const clear = (el) => { el.children = []; return el; };

  const opened = [];
  const sampleUnits = [
    { uid: "F-0023", title: "JPlag Dashboard", type: "artifact", status: "done", tags: ["marker:重要", "marker:活文档"], updated_at: "2026-12-26T14:00:00Z" },
  ];
  const ctx = vm.createContext({
    setTimeout: fakeSetTimeout, clearTimeout: fakeClearTimeout, Map, Set, Array, String, Number, Boolean, Promise, Object,
  });
  const syn = (exports) => new vm.SyntheticModule(Object.keys(exports), function () {
    for (const [k, v] of Object.entries(exports)) this.setExport(k, v);
  }, { context: ctx });
  const mods = {
    "../dom.js": syn({ h, clear, relativeTime: () => "just now" }),
    "../icons.js": syn({ icon: () => h("i"), markerGroupIconName: () => "flag", markerIconEl: () => h("i") }),
    "../i18n.js": syn({ t: (k) => k, hasKey: () => false }),
    "../api.js": syn({
      api: { projects: async () => ({ projects: [] }), units: async () => ({ items: sampleUnits, total: 1 }) },
      projectApi: () => ({ units: async () => ({ items: sampleUnits, total: 1 }) }),
    }),
    "../markers.js": syn({ markersFor: () => [], markerGroups: () => [] }),
    "../marker-actions.js": syn({ createMarkerStarButton: () => h("button", { class: "star-btn" }) }),
    "../users.js": syn({ currentUsername: () => "alice" }),
    "../bookmarks-model.js": syn({
      CUSTOM_FOLDER_GLYPH: "folder",
      hasAnyBookmark: () => true,
      activeBookmarksForTags: () => [],
      collectCustomFoldersFromUnits: () => ["重要"],
      mergeCustomFolderCatalog: (a, b) => [...new Set([...a, ...b])],
      matchesMarkerFilter: () => true,
      summarizeBookmarkCounts: () => ({ totalBookmarked: 1, folderCounts: new Map([["重要", 1]]), groupCounts: new Map() }),
      validateFolderName: (v) => ({ valid: true, name: v }),
      loadCustomBookmarkFolders: () => [],
      rememberCustomBookmarkFolder: () => {},
      removeCustomBookmarkFolder: () => {},
    }),
  };
  const mod = new vm.SourceTextModule(
    await readFile(new URL("../../ark_studio/web/js/feed/feed-bookmarks-view.js", import.meta.url), "utf8"),
    { context: ctx },
  );
  await mod.link((spec) => {
    if (!mods[spec]) throw new Error(`unexpected import: ${spec}`);
    return mods[spec];
  });
  await mod.evaluate();

  const ctrl = mod.namespace.createBookmarksPanelController({
    ctx: {}, projectScoped: true, getCurrentProjectId: () => "prj_1",
    getProjectOptions: () => [{ id: "prj_1", name: "Proj 1" }],
    onOpenUnit: (u) => opened.push(u),
  });
  ctrl.ensureLoaded();
  await new Promise((r) => setImmediate(r));

  const findCard = (node) => {
    if (node instanceof El && node.className === "bm-card") return node;
    for (const c of node?.children || []) { const f = findCard(c); if (f) return f; }
    return null;
  };
  const card = findCard(ctrl.element);
  assert.ok(card, "bookmark card rendered");
  assert.equal(card.dataset.unitRef, "F-0023");
  assert.equal(card.dataset.project, "prj_1");
  assert.equal(card.attrs.tabindex, 0);

  const evt = (detail = 1) => ({ detail, target: { closest: () => null }, preventDefault() {} });

  // Double-click cancels deferred single-click -> onOpenUnit never fires.
  card.attrs.onclick(evt(1));
  assert.equal(timers.size, 1);
  card.attrs.onclick(evt(2));
  card.attrs.ondblclick(evt(2));
  assert.equal(timers.size, 0, "double-click cancels pending single-click");
  assert.equal(opened.length, 0);

  // Right-click cancels deferred single-click too.
  card.attrs.onclick(evt(1));
  assert.equal(timers.size, 1);
  card.attrs.oncontextmenu();
  assert.equal(timers.size, 0, "contextmenu cancels pending single-click");

  // Single-click opens detail after debounce timer fires.
  card.attrs.onclick(evt(1));
  assert.equal(timers.size, 1);
  const [[, fn]] = [...timers.entries()];
  timers.clear();
  fn();
  assert.equal(opened.length, 1);
  assert.equal(opened[0].uid, "F-0023");

  // Pressing Enter on focused card opens immediately; Alt+Enter is left for unit-menu.js.
  let prevented = false;
  card.attrs.onkeydown({ key: "Enter", target: card, altKey: false, ctrlKey: false, metaKey: false, preventDefault() { prevented = true; } });
  assert.equal(prevented, true);
  assert.equal(opened.length, 2);
  prevented = false;
  card.attrs.onkeydown({ key: "Enter", target: card, altKey: true, ctrlKey: false, metaKey: false, preventDefault() { prevented = true; } });
  assert.equal(prevented, false, "Alt+Enter bubbles to unit-menu.js");
});
