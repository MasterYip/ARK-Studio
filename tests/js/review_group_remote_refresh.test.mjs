// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0573: Remote updates on reading/waterfall Home & MyBoard never silently drop
// newly returned / resubmitted review groups: channel badges update immediately,
// resting at scroll top auto-applies, and mid-scroll shows a non-disruptive pill.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import {
  analyzeFeedRemoteSync,
  feedItemSyncFingerprint,
} from "../../ark_studio/web/js/simple-feed-model.js";

const read = (path) => readFileSync(new URL(`../../ark_studio/web/${path}`, import.meta.url), "utf8");

test("analyzeFeedRemoteSync detects newly arrived review group and auto-applies at top", () => {
  const current = [
    { stableKey: "p1\nunit\nT-0001", kind: "approval", round: 1, since: "2026-12-11T04:00:00Z", unread: false },
  ];
  const next = [
    { stableKey: "p1\nreview_group\nRG-12", kind: "approval", round: 2, since: "2026-12-11T05:10:00Z", unread: true },
    ...current,
  ];
  const atTop = analyzeFeedRemoteSync({ currentItems: current, nextItems: next, scrollTop: 0 });
  assert.equal(atTop.newCount, 1);
  assert.equal(atTop.hasChanges, true);
  assert.equal(atTop.shouldAutoApply, true);
  assert.equal(atTop.showBanner, false);

  const scrolled = analyzeFeedRemoteSync({ currentItems: current, nextItems: next, scrollTop: 320 });
  assert.equal(scrolled.newCount, 1);
  assert.equal(scrolled.hasChanges, true);
  assert.equal(scrolled.shouldAutoApply, false);
  assert.equal(scrolled.showBanner, true);
});

test("analyzeFeedRemoteSync detects resubmitted review group with same stableKey and bumped round/since", () => {
  const r1 = [
    { stableKey: "p1\nreview_group\nRG-12", kind: "approval", round: 1, since: "2026-12-11T04:00:00Z", unread: false },
  ];
  const r2 = [
    { stableKey: "p1\nreview_group\nRG-12", kind: "approval", round: 2, since: "2026-12-11T05:20:00Z", unread: true },
  ];
  assert.notEqual(feedItemSyncFingerprint(r1[0]), feedItemSyncFingerprint(r2[0]));
  const res = analyzeFeedRemoteSync({ currentItems: r1, nextItems: r2, scrollTop: 12 });
  assert.equal(res.newCount, 1);
  assert.equal(res.shouldAutoApply, true);

  const typing = analyzeFeedRemoteSync({ currentItems: r1, nextItems: r2, scrollTop: 0, isTyping: true });
  assert.equal(typing.shouldAutoApply, false);
  assert.equal(typing.showBanner, true);

  const searching = analyzeFeedRemoteSync({ currentItems: r1, nextItems: r2, scrollTop: 0, isSearching: true });
  assert.equal(searching.shouldAutoApply, false);
  assert.equal(searching.showBanner, false);
});

test("Web Home and MyBoard forward background remote updates to simple-home notifyRemoteUpdate", () => {
  const app = read("js/app.js");
  assert.match(app, /notifyMountedSimpleFeedsRemote\(\)/);
  const board = read("js/board-ui.js");
  assert.match(board, /(?:simpleFeedEl|liveFeed)\.notifyRemoteUpdate\?\.\(\{ boardData: next \}\)/);
  const simple = read("js/views/simple-home.js");
  assert.match(simple, /export function notifyMountedSimpleFeedsRemote\(/);
  assert.match(simple, /page\.notifyRemoteUpdate = notifyRemoteUpdate;/);
  assert.match(simple, /data-sf-sync-banner/);
  const zh = read("js/i18n-zh.js");
  const en = read("js/i18n-en.js");
  assert.match(zh, /"simple_feed\.sync_new_items":/);
  assert.match(en, /"simple_feed\.sync_new_items":/);
  const css = read("css/app.css");
  assert.match(css, /\.sf-sync-pill\{/);
});
