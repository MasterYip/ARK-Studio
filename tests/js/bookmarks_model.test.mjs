// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/bookmarks_model.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";

import {
  CUSTOM_FOLDER_GLYPH,
  validateFolderName,
  extractMarkerIds,
  extractCustomFolders,
  hasAnyBookmark,
  toggleCustomFolderChange,
  collectCustomFoldersFromUnits,
  mergeCustomFolderCatalog,
  matchesMarkerFilter,
  summarizeBookmarkCounts,
  activeBookmarksForTags,
  loadCustomBookmarkFolders,
  rememberCustomBookmarkFolder,
  removeCustomBookmarkFolder,
} from "../../ark_studio/web/js/bookmarks-model.js";
import { filterFeedItems } from "../../ark_studio/web/js/feed/feed-search.js";

function memStorage() {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, String(v)),
    removeItem: (k) => m.delete(k),
  };
}

test("validateFolderName enforces APK + server tagRe constraints", () => {
  assert.deepEqual(validateFolderName("待深读"), { valid: true, name: "待深读", error: "NONE" });
  assert.deepEqual(validateFolderName("  Weekly-Report  "), { valid: true, name: "Weekly-Report", error: "NONE" });
  assert.equal(validateFolderName("").error, "EMPTY");
  assert.equal(validateFolderName("   ").error, "EMPTY");
  assert.equal(validateFolderName("a:b").error, "CONTAINS_COLON");
  assert.equal(validateFolderName("my folder").error, "CONTAINS_SPACE");
  assert.equal(validateFolderName("a".repeat(33)).error, "TOO_LONG");
  assert.equal(validateFolderName("a".repeat(32)).valid, true);
  assert.equal(validateFolderName("star-yellow").error, "CONFLICTS_BUILTIN");
  assert.equal(validateFolderName("STAR-YELLOW").error, "CONFLICTS_BUILTIN");
  assert.equal(validateFolderName("check-green").error, "CONFLICTS_BUILTIN");
});

test("custom folders are multi-select non-exclusive and coexist with built-in markers", () => {
  const tags = ["branch:ui", "marker:star-yellow", "marker:待深读"];
  assert.equal(hasAnyBookmark(tags), true);
  assert.deepEqual(extractMarkerIds(tags), ["star-yellow", "待深读"]);
  assert.deepEqual(extractCustomFolders(tags), ["待深读"]);

  // Adding a second folder does not remove the first folder or built-in markers.
  assert.deepEqual(toggleCustomFolderChange(tags, "周报"), { add: ["marker:周报"], remove: [] });
  // Toggling an already-present folder removes only that folder.
  assert.deepEqual(toggleCustomFolderChange(tags, "待深读"), { add: [], remove: ["marker:待深读"] });

  const active = activeBookmarksForTags(tags, {
    builtinMarkers: [{ id: "star-yellow", tag: "marker:star-yellow", glyph: "★", color: "#f59e0b", label: "Yellow star" }],
  });
  assert.equal(active.length, 2);
  assert.equal(active[0].custom, true);
  assert.equal(active[0].glyph, CUSTOM_FOLDER_GLYPH);
  assert.equal(active[0].label, "待深读");
  assert.equal(active[1].id, "star-yellow");
});

test("matchesMarkerFilter supports all, any, custom, folder:<name>, group:<id>, and marker:<id>", () => {
  const tagsA = ["marker:star-yellow", "marker:待深读"];
  const tagsB = ["marker:flag-red"];
  const tagsNone = ["branch:ui", "needs:review"];

  assert.equal(matchesMarkerFilter(tagsNone, ""), true);
  assert.equal(matchesMarkerFilter(tagsNone, "all"), true);
  assert.equal(matchesMarkerFilter(tagsNone, "any"), false);
  assert.equal(matchesMarkerFilter(tagsA, "any"), true);
  assert.equal(matchesMarkerFilter(tagsB, "any"), true);

  assert.equal(matchesMarkerFilter(tagsA, "custom"), true);
  assert.equal(matchesMarkerFilter(tagsB, "custom"), false);

  assert.equal(matchesMarkerFilter(tagsA, "folder:待深读"), true);
  assert.equal(matchesMarkerFilter(tagsB, "folder:待深读"), false);

  assert.equal(matchesMarkerFilter(tagsA, "group:star"), true);
  assert.equal(matchesMarkerFilter(tagsA, "group:flag"), false);
  assert.equal(matchesMarkerFilter(tagsB, "group:flag"), true);

  assert.equal(matchesMarkerFilter(tagsA, "marker:star-yellow"), true);
  assert.equal(matchesMarkerFilter(tagsA, "marker:star-red"), false);
});

test("folder catalog persistence, merging, and bookmark count summary", () => {
  const store = memStorage();
  rememberCustomBookmarkFolder("MasterYip", "待深读", null, store);
  rememberCustomBookmarkFolder("MasterYip", "周报", null, store);
  assert.deepEqual(loadCustomBookmarkFolders("MasterYip", store), ["周报", "待深读"]);

  const units = [
    { uid: "T-0001", tags: ["marker:待深读", "marker:star-yellow"] },
    { uid: "T-0002", tags: ["marker:灵感", "marker:flag-red"] },
    { uid: "T-0003", tags: ["branch:core"] },
  ];
  const discovered = collectCustomFoldersFromUnits(units);
  assert.deepEqual(discovered, ["待深读", "灵感"]);
  const catalog = mergeCustomFolderCatalog(loadCustomBookmarkFolders("MasterYip", store), discovered);
  assert.deepEqual(catalog, ["周报", "待深读", "灵感"]);

  const summary = summarizeBookmarkCounts(units, catalog);
  assert.equal(summary.totalBookmarked, 2);
  assert.equal(summary.folderCounts.get("周报"), 0);
  assert.equal(summary.folderCounts.get("待深读"), 1);
  assert.equal(summary.folderCounts.get("灵感"), 1);
  assert.equal(summary.groupCounts.get("star"), 1);
  assert.equal(summary.groupCounts.get("flag"), 1);

  removeCustomBookmarkFolder("MasterYip", "周报", store);
  assert.deepEqual(loadCustomBookmarkFolders("MasterYip", store), ["待深读"]);
});

test("filterFeedItems applies dedicated marker filter cleanly", () => {
  const feed = [
    { uid: "T-1", kind: "acceptance", projectId: "p1", tags: ["marker:待深读", "marker:star-yellow"], updatedAt: "2026-12-08T10:00:00Z" },
    { uid: "T-2", kind: "acceptance", projectId: "p1", tags: ["marker:flag-red"], updatedAt: "2026-12-08T09:00:00Z" },
    { uid: "T-3", kind: "acceptance", projectId: "p1", tags: ["branch:ui"], updatedAt: "2026-12-08T08:00:00Z" },
  ];
  assert.deepEqual(filterFeedItems(feed, { marker: "any" }).map((x) => x.uid), ["T-1", "T-2"]);
  assert.deepEqual(filterFeedItems(feed, { marker: "folder:待深读" }).map((x) => x.uid), ["T-1"]);
  assert.deepEqual(filterFeedItems(feed, { marker: "group:flag" }).map((x) => x.uid), ["T-2"]);
  assert.deepEqual(filterFeedItems(feed, { marker: "marker:star-yellow" }).map((x) => x.uid), ["T-1"]);
  assert.deepEqual(filterFeedItems(feed, { marker: "" }).map((x) => x.uid), ["T-1", "T-2", "T-3"]);
});

test("units API response parsing supports server `items` key and mergeHistory separates reviews, decisions, assigned, and replies", async () => {
  const { mergeHistory, historyCounts } = await import("../../ark_studio/web/js/needs-model.js");
  // Simulate GET /api/units response shape `{ ok: true, items: [...], total: 516 }`
  const unitsResp = {
    ok: true,
    total: 516,
    items: [
      { uid: "T-0503", type: "task", status: "done", title: "Capsules", tags: ["needs:accepted"], updated_at: "2026-12-08T12:28:16Z" },
      { uid: "D-0309", type: "decision", status: "done", title: "Bookmarks", tags: ["needs:decided"], updated_at: "2026-12-08T12:20:00Z" },
      { uid: "T-0457", type: "task", status: "active", title: "Rework", tags: ["needs:sent-back"], updated_at: "2026-12-08T11:50:20Z" },
    ],
  };
  const noticesResp = {
    ok: true,
    items: [
      { kind: "reply", key: "c:932", uid: "T-0502", title: "Bookmarks", state: "resolved", at: "2026-12-08T12:15:00Z", body: "Done" },
      { kind: "assigned", key: "a:T-0501", uid: "T-0501", title: "Step 1", state: "done", at: "2026-12-08T12:00:00Z" },
    ],
  };
  const list = Array.isArray(unitsResp?.items) ? unitsResp.items : (unitsResp?.units || []);
  const merged = mergeHistory(list, noticesResp.items);
  const counts = historyCounts(merged);
  assert.equal(counts.all, 5);
  assert.equal(counts.review, 2);
  assert.equal(counts.decision, 1);
  assert.equal(counts.assigned, 1);
  assert.equal(counts.reply, 1);
  assert.equal(merged[0].uid, "T-0503");
  assert.equal(merged[0].kind, "review");
  assert.equal(merged[1].uid, "D-0309");
  assert.equal(merged[1].kind, "decision");
});
