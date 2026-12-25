// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// A live update never costs the reading feed its state (T-0322): Home reloads
// the feed in place instead of rebuilding the page, so expanded cards stay open
// and the card at the top keeps its place; MyBoard's remote sync keeps the
// pinned order and only repaints what changed.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (path) => readFileSync(new URL(`../../ark_studio/web/js/${path}`, import.meta.url), "utf8");

function refreshFromRemote() {
  const app = read("app.js");
  const start = app.indexOf("async function refreshFromRemote(");
  assert.ok(start > 0, "app.js has refreshFromRemote");
  return app.slice(start, app.indexOf("\n}\n", start));
}

test("a remote change on Home skips reading/waterfall refresh and never rebuilds the page", () => {
  const body = refreshFromRemote();
  const start = body.indexOf('S.tab === "overview" && hasMountedReadingOrWaterfallFeed()');
  assert.ok(start > 0, "refreshFromRemote has an overview branch scoped to reading/waterfall");
  const end = body.indexOf('} else if (S.tab === "myboard")', start);
  assert.ok(end > start, "the overview branch ends before the MyBoard branch");
  const branch = body.slice(start, end);
  // Background project updates leave reading/waterfall DOM & scroll untouched.
  assert.match(branch, /if \(!manual\)/);
  assert.ok(branch.indexOf("if (!manual)") < branch.indexOf("loadRouteData({ fresh: true })"),
    "reading/waterfall skips route reload and summary/feed repaint on background project updates");
  // applyBootstrap passes { remote: !manual } so background NEEDS_CHANGED doesn't repaint reading/waterfall.
  assert.match(body, /applyBootstrap\(boot, false, \{ remote: !manual \}\)/);
  // Manual Sync now still reloads in place without rebuilding.
  assert.match(branch, /loadRouteData\(\{ fresh: true \}\)/);
  assert.match(branch, /interrupted\(\)/, "a route change in flight cancels the in-place reload");
  assert.ok(branch.indexOf("interrupted()") < branch.indexOf("reloadMountedSimpleFeeds({ manual: true })"),
    "it stops before touching the page");
  assert.match(branch, /syncTopbar\(\)/);
  assert.match(branch, /reloadMountedSimpleFeeds\(\{ manual: true \}\)/);
  assert.doesNotMatch(branch, /renderRoute\(/, "the overview page is not rebuilt");
  // And it is reached before the generic rebuild, which would clear the page (used by lines layout).
  assert.ok(body.indexOf('S.tab === "overview" && hasMountedReadingOrWaterfallFeed()')
    < body.indexOf("// Load first, then swap the page in one step"));
  // Background NEEDS_CHANGED (assigned/replies/agentQuestions) is tagged remote and ignored by reading/waterfall.
  const needs = read("needs-ui.js");
  assert.match(needs, /export async function refreshAssigned\(ctx, \{ remote = false \} = \{\}\)/);
  assert.match(needs, /export async function refreshReplies\(ctx, \{ remote = false \} = \{\}\)/);
  assert.match(needs, /new CustomEvent\(NEEDS_CHANGED, \{ detail: \{ ctx, remote \} \}\)/);
  const simple = read("views/simple-home.js");
  assert.match(simple, /if \(event\?\.detail\?\.remote && isReadingOrWaterfall\(\)\) \{\s*notifyRemoteUpdate\(\);\s*return;\s*\}/);
  const ov = read("views/overview.js");
  assert.match(ov, /if \(hasMountedReadingOrWaterfallFeed\(\)\) return;/);
});

test("the feed keeps expanded cards, fetched units and pinned orders per view, bounded", () => {
  const src = read("views/simple-home.js");
  assert.match(src, /export function hasMountedSimpleFeed\(/);
  assert.match(src, /export function reloadMountedSimpleFeeds\(/);
  assert.match(src, /export function clearSimpleFeedViewStates\(/);
  assert.match(src, /rememberSimpleFeedViewState\(feedViewStates, simpleFeedViewStateKey\(\{/);
  assert.match(src, /const FEED_VIEW_STATE_LIMIT = \d+;/);
  assert.match(src, /pinnedOrderByChannel: new Map\(\)[\s\S]{0,200}pinnedWaterfallCols: new Map\(\)/);
  // The sets are shared with the registry, not made again per render.
  assert.doesNotMatch(src, /const expandedKeys = new Set\(\);/);
  assert.doesNotMatch(src, /const pinnedOrderByChannel = new Map\(\);/);
  // A recreated feed is a continuation, not a first visit: its first board read
  // must not wipe the restored pinned order.
  assert.match(src, /hasLoadedBoard: false,\s*\n\s*userInteracted: false,/);
  assert.match(src, /let hasLoadedBoard = Boolean\(viewState\.hasLoadedBoard\);/);
  assert.match(src, /viewState\.hasLoadedBoard = true/);
  // A live update reads the feed again without clearing the pinned order, and
  // skips reading/waterfall DOM refresh & scroll repositioning on background updates.
  assert.match(src, /export function hasMountedReadingOrWaterfallFeed\(/);
  assert.match(src, /page\.isReadingOrWaterfall = isReadingOrWaterfall;/);
  assert.match(src, /page\.refreshInPlace = reloadInPlace;/);
  assert.match(src, /const reloadInPlace = \(\{ manual = false \} = \{\}\) => \{[\s\S]{0,160}if \(!manual && isReadingOrWaterfall\(\)\) return Promise\.resolve\(\);[\s\S]{0,300}loadFeed\(Boolean\(manual\)\)/);
  assert.match(src, /if \(remote && !fresh && isReadingOrWaterfall\(\)\)/);
});

test("a project switch forgets the previous view's remembered feed state", () => {
  const app = read("app.js");
  const start = app.indexOf("const switched = Boolean(reset ||");
  assert.ok(start > 0);
  const body = app.slice(start, app.indexOf("if (switched) {", start));
  assert.match(body, /clearSimpleFeedViewStates\(\)/);
  assert.ok(body.indexOf("clearSimpleFeedViewStates()") < body.indexOf("ark:project-switched"),
    "the state is dropped with the project, before subscribers react");
});

test("the feed restores the card at the top after a repaint, and only one thing moves scrollTop", () => {
  const src = read("views/simple-home.js");
  const bodyStart = src.indexOf("const renderBody = ({ background = false, keepAnchor = true } = {}) => {");
  assert.ok(bodyStart > 0);
  const body = src.slice(bodyStart, src.indexOf("const renderAll = ", bodyStart));
  assert.ok(body.indexOf("captureTopCard(scrollParent)") < body.indexOf("feedHost.replaceChildren("),
    "the anchor is taken before the DOM is replaced");
  assert.match(body, /anchor = \(keepAnchor && scrollParent\) \? captureTopCard\(scrollParent\) : null;/);
  assert.match(body, /return restoreScroll\(\);/);
  assert.match(body, /mountWaterfallMasonry\(filtered, \{ scrollParent, savedScrollTop, anchor, pinKey \}\)/);
  assert.match(src, /captureFeedAnchor\(rows, \{ boxTop \}\)/);
  assert.match(src, /restoreFeedScrollTop\(\{/);
  // Tab, sub-tab, layout, and filter switches keep one shared scroll position without chasing a card from another tab (T-0350).
  assert.match(src, /selectedChannel = ch;[\s\S]{0,120}renderBody\(\{ keepAnchor: false \}\)/);
  assert.match(src, /selectedCommentSub = sub;[\s\S]{0,120}renderBody\(\{ keepAnchor: false \}\)/);
  assert.match(src, /layout = saveSimpleFeedLayout\([\s\S]{0,360}renderBody\(\{ keepAnchor: false \}\)/);
  // toggleExpand's own compensation runs only when the repaint had no anchor.
  const toggle = src.slice(src.indexOf("const toggleExpand = (e) => {"), src.indexOf("const openModal = (tab = \"comments\") => {"));
  assert.match(toggle, /const anchored = renderBody\(\);/);
  assert.match(toggle, /if \(collapsing && !anchored\)/);
});

test("remote sync on MyBoard keeps the pinned order and skips reading/waterfall repaint", () => {
  const src = read("board-ui.js");
  const start = src.indexOf('const reload = async (fresh = false, pulseWindow = "", { remote = false } = {}) => {');
  assert.ok(start > 0, "the global board reload knows a remote sync");
  const body = src.slice(start, src.indexOf("const onPulseWindowChanged", start));
  assert.match(body, /const force = fresh && !remote;/);
  assert.ok(body.indexOf("if (force) {") < body.indexOf("pinnedEntryOrder = null"),
    "only a person's refresh drops the pinned order");
  assert.match(body, /if \(remote && !inFlightReload\.remote && inFlightReload\.fresh\)/);
  assert.match(body, /if \(remote && (?:simpleFeedEl|liveFeed)\?\.isConnected && (?:simpleFeedEl|liveFeed)\.isReadingOrWaterfall\?\.\(\)\)/);
  const guardIdx = body.indexOf(".isReadingOrWaterfall?.()");
  assert.ok(guardIdx > 0 && guardIdx < body.indexOf("data = next;"),
    "background project updates do not mutate board data, paint reading/waterfall, or reposition scroll");
  assert.match(body, /if \(!force && hasView && nextSig === lastSig\)/);
  // The data is still read fresh from the server.
  assert.match(body, /loadBoard\("", \{ fresh: Boolean\(fresh\) \|\| Boolean\(remote\)/);
  assert.match(read("app.js"), /ctx\.refreshMyBoard\?\.\(true, \{ remote: !manual \}\)/);
  // MyBoard's 30s poll also passes { remote: true } so it never bypasses the reading/waterfall guard.
  const mb = read("views/myboard.js");
  assert.doesNotMatch(mb, /board\.reload\(false\)/);
  assert.match(mb, /board\.reload\(false, "", \{ remote: true \}\)/);
  // Unified paint lets simple-home's anchor restore be the sole writer of scrollTop.
  assert.match(src, /if \(!\((?:simpleFeedEl|feed)\?\.isConnected && (?:simpleFeedEl|feed)\.isReadingOrWaterfall\?\.\(\)\)\) restoreScroll\(\);/);
});

test("T-0342: sticky feed header wraps search+channels inside .sf-feed-region and compensates scroll anchor", () => {
  const src = read("views/simple-home.js");
  const css = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  const mobileCss = readFileSync(new URL("../../ark_studio/web/css/mobile.css", import.meta.url), "utf8");
  const ov = read("views/overview.js");

  // DOM structure: .sf-feed-region wraps sentinel, stickyHead (containing projectBar, channelBar, commentSubBar + topBar in reading/waterfall), and feedHost.
  assert.match(src, /class: "sf-sticky-sentinel"/);
  assert.match(src, /class: "sf-sticky-head", "data-sf-sticky-head": "1"/);
  assert.match(src, /class: "sf-feed-region",\s*"data-sf-feed-region": "1",\s*"data-sf-layout": layout/);
  assert.match(src, /const feedShell = h\("section", \{ class: "sf-feed-shell", dataset: \{ homeBlock: "feed" \} \}, feedRegion\);/);
  // Full Home moves topBar into stickyHead in reading/waterfall and back to topBarSlot in lines mode.
  assert.match(src, /const useSlot = Boolean\(topBarSlot\) && layout === "lines";/);
  assert.match(src, /stickyHead\.insertBefore\(topBar, stickyHead\.firstChild\)/);
  assert.match(src, /if \(topBarSlot\) topBarSlot\.hidden = true;/);
  // Full Home keeps the feed in its own board widget (T-0873): bottom
  // sections are other widgets, outside .sf-feed-region, and topBarSlot stays
  // the lines-mode host while reading/waterfall move topBar into stickyHead.
  assert.match(ov, /const topBarSlot = h\("div", \{ class: "ov-feed-topbar-slot", dataset: \{ homeBefore: "feed" \} \}\);/);
  assert.match(ov, /const needsHost = h\("div", \{ class: "ov-needs-host" \}\);/);
  assert.match(ov, /feed: \(\) => h\("div", \{ class: "hw-feed-widget" \}, topBarSlot, buildFeed\(\)\),/);
  assert.match(ov, /needsHost\.appendChild\(fullFeed\);/);
  // Stuck-state observer guards missing IntersectionObserver, re-binds resize/hashchange on re-mount, and tears down cleanly when detached.
  assert.match(src, /typeof IntersectionObserver !== "function"/);
  assert.match(src, /const teardownSticky = \(\) => \{/);
  assert.match(src, /const ensureStickyListeners = \(\) => \{/);
  assert.match(src, /window\.addEventListener\("hashchange", onStickyHashChange\)/);
  assert.match(src, /if \(!page\.isConnected\) \{\s*teardownSticky\(\);/);
  assert.match(src, /feed\.teardownSticky\?\.\(\);/);
  // Scroll anchor compensation accounts for stickyHead bottom when stuck; collapse offset avoids double + 8.
  assert.match(src, /stickyHead\.classList\.contains\("is-stuck"\)/);
  assert.match(src, /Math\.max\(baseTop, headRect\.bottom\)/);
  assert.match(src, /Math\.max\(64, stickyHead\.getBoundingClientRect\(\)\.bottom\)/);
  assert.doesNotMatch(src, /stickyHead\.getBoundingClientRect\(\)\.bottom \+ 8/);
  // CSS defines position:sticky with opaque var(--bg), constant .has-subbar padding (no 4px shift), and zero backdrop-filter blur.
  assert.match(css, /\.sf-feed-region:not\(\[data-sf-layout="lines"\]\)>\.sf-sticky-head\{[^}]*position:sticky;[^}]*top:var\(--topbar,58px\);[^}]*z-index:26;[^}]*background:var\(--bg\)/);
  assert.match(css, /\.sf-feed-region:not\(\[data-sf-layout="lines"\]\)>\.sf-sticky-head\.is-stuck\{/);
  assert.match(css, /\.sf-feed-region:not\(\[data-sf-layout="lines"\]\)>\.sf-sticky-head\.has-subbar\{padding-bottom:4px\}/);
  assert.match(css, /\.wb-view \.sf-feed-region:not\(\[data-sf-layout="lines"\]\)>\.sf-sticky-head/);
  assert.doesNotMatch(css, /sf-sticky-head[^}]*backdrop-filter/);
  assert.match(mobileCss, /\.sf-feed-region:not\(\[data-sf-layout="lines"\]\) > \.sf-sticky-head/);
});
