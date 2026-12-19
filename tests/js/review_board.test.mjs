// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Research › Review in the board's look: kind chips, shared Home pieces, styles.
// Run: node --experimental-vm-modules --test tests/js/review_board.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import {
  REVIEW_KINDS, filterReviewKind, normalizeReviewKind, reviewKindCounts,
} from "../../ark_studio/web/js/needs-model.js";

const web = new URL("../../ark_studio/web/", import.meta.url);
const read = (path) => readFile(new URL(path, web), "utf8");

const ITEMS = [
  { uid: "T-1", type: "task", kind: "review" },
  { uid: "D-1", type: "decision", kind: "decision" },
  { uid: "D-2", type: "decision" },
  { id: "RG-1", type: "review_group", kind: "review_group" },
];

test("review kinds: decisions and reviews, review groups count as reviews", () => {
  assert.deepEqual(REVIEW_KINDS, ["decision", "review"]);
  assert.equal(normalizeReviewKind("decision"), "decision");
  assert.equal(normalizeReviewKind("reply"), "all");
  assert.equal(normalizeReviewKind(undefined), "all");
  assert.deepEqual(filterReviewKind(ITEMS, "decision").map((i) => i.uid), ["D-1", "D-2"]);
  assert.deepEqual(filterReviewKind(ITEMS, "review").map((i) => i.uid || i.id), ["T-1", "RG-1"]);
  assert.equal(filterReviewKind(ITEMS, "all").length, 4);
  assert.equal(filterReviewKind(ITEMS, "bogus").length, 4);
});

test("review kind counts carry the unseen counts for the chips' dots", () => {
  const c = reviewKindCounts(ITEMS, (item) => item.uid === "D-1" || item.id === "RG-1");
  assert.deepEqual(c, { all: 4, new: 2, decision: 2, decision_new: 1, review: 2, review_new: 1 });
  assert.deepEqual(reviewKindCounts([]), { all: 0, new: 0, decision: 0, decision_new: 0, review: 0, review_new: 0 });
});

test("the Review page is Home's panel (every kind) with the selection added", async () => {
  const src = await read("js/views/review.js");
  assert.match(src, /import \{ homeCenterPanel, kindChip \} from "\.\.\/home-center\.js"/);
  assert.match(src, /homeCenterPanel\(ctx, \{\s+inReview: true,\s+select,/);
  assert.match(src, /barLead: \(shown\) =>/);
  assert.match(src, /afterTools: \(\) =>/);
  assert.match(src, /headExtra: \(items, head\) =>/);
  // Assignments and replies are read fresh when the page opens.
  assert.match(src, /refreshAssigned\(ctx\);/);
  const home = await read("js/home-center.js");
  for (const name of ["kindChip", "centerItem", "attachKeys"]) assert.ok(home.includes(`export function ${name}(`), name);
  // Every kind: decisions, reviews, replies, assigned, sessions.
  assert.match(home, /CENTER_KINDS/);
  // The selection reaches the decision and review rows, and their cached rows change with it.
  assert.match(home, /needsEntryCard\(ctx, g, \{ lines, plus, inline: true, select \}\)/);
  assert.match(home, /const picked = select \? members\.map\(\(m\) => select\.has\(m\.uid\)\) : null;/);
  // The class stays when Home's code redraws the panel in place.
  assert.match(home, /hc-panel\$\{opts\.inReview \? " review-board" : ""\}/);
  assert.match(home, /opts\.inReview \? null : h\("button", \{ class: "link needs-view-all"/);
});

test("a selected row keeps the note box (inline) with its checkbox", async () => {
  const src = await read("js/needs-ui.js");
  assert.match(src, /lines: shown, plus, inline, select: \{ checked: select\.has\(entry\.item\.uid\)/);
});

test("review board styles: container, compact rows, small one-row previews", async () => {
  const css = await read("css/app.css");
  assert.match(css, /\.hc-panel,\.review-board\{container-type:inline-size\}/);
  assert.doesNotMatch(css, /.mb-project .needs-thumb{width:52px/);
  assert.match(css, /.needs-media{[^}]*scrollbar-width:none/);
  assert.match(css, /\.review-board \.needs-media,\.mb-project \.needs-media\{flex-wrap:nowrap\}/);
  assert.doesNotMatch(css, /\.review-board \.review-list/);
  assert.match(css, /\.review-board \.needs-media-col:not\(:has\(\.needs-media\)\),\.mb-project \.needs-media-col:not\(:has\(\.needs-media\)\)\{display:none\}/);
  assert.match(css, /\.review-board \.needs-actions\{margin-left:0;flex:1 1 100%/);
});

// ------------------------------------------------------------ My Board
import vm from "node:vm";

test("previews of another project name it (scopeMediaUrls)", async () => {
  const src = await read("js/api.js");
  const keys = src.match(/const MEDIA_URL_KEYS = (\[[^\]]+\]);/)[1];
  const fn = src.match(/export function scopeMediaUrls[\s\S]*?\n}\n/)[0].replace("export ", "");
  const scope = vm.runInNewContext(`const MEDIA_URL_KEYS = ${keys};\n${fn}\nscopeMediaUrls`, {});
  const out = scope([{ uid: "T-1", media: [{ raw_url: "/api/media/1/raw", thumb_url: "/api/media/1/thumb?w=96", poster_url: "", url: "https://x.org/a.png" }],
    members: [{ media: [{ raw_url: "/api/media/2/raw?ark_project=keep" }] }] }], "prj 1");
  assert.equal(out[0].media[0].raw_url, "/api/media/1/raw?ark_project=prj%201");
  assert.equal(out[0].media[0].thumb_url, "/api/media/1/thumb?w=96&ark_project=prj%201");
  assert.equal(out[0].media[0].poster_url, "");
  assert.equal(out[0].media[0].url, "https://x.org/a.png");
  assert.equal(out[0].members[0].media[0].raw_url, "/api/media/2/raw?ark_project=keep");
  const same = [{ a: 1 }];
  assert.equal(scope(same, ""), same);
});

test("Needs you's requests go through the view's project (apiFor) and run per project", async () => {
  const needs = await read("js/needs-ui.js");
  assert.doesNotMatch(needs, /[^.\w]api\.(addComment|updateUnit|unit|unitReview|markNeedsSeen|project|branches|needsNew|needsAssigned|needsReplies|decideReviewGroup|reviewGroupComment|schedules)\(/);
  for (const name of ["newRequests", "assignedRequests", "repliesRequests", "branchesRequests", "schedulesRequests"]) {
    assert.match(needs, new RegExp(`const ${name} = new Map\(\)`));
  }
  // Drafts are kept per project of the row.
  assert.match(needs, /keepDraft\(note, `note:\$\{kind\}:\$\{item\.uid\}`, ctx\.S\.project\?\.id \|\| ""\)/);
  const api = await read("js/api.js");
  assert.match(api, /export function projectApi\(project\)/);
  assert.match(api, /export function apiFor\(ctx\) \{\n  return ctx\?\.api \|\| api;/);
});

test("My Board shows each project's Needs you as Home does", async () => {
  const board = await read("js/board-ui.js");
  const global = board.slice(board.indexOf("export function globalBoard"), board.indexOf("// ------------------------------------------------------------- entry points"));
  assert.match(global, /homeCenterPanel\(p, \{\s*onlyUnread\s*\}\)/);
  assert.match(global, /api: projectApi\(id\)/);
  assert.match(global, /ark\.globalBoardFold:/);
  const slotFn = global.slice(global.indexOf("function projectSlot"));
  assert.match(slotFn, /homeCenterPanel\(p, \{\s*onlyUnread\s*\}\)/);
  assert.doesNotMatch(slotFn, /messageCard\(/);
  const home = await read("js/home-center.js");
  assert.match(home, /hcProject: panelKey/);
  assert.match(home, /const panels = new Map\(\)/);
  // Home's change listener leaves other views' panels alone.
  const overview = await read("js/views/overview.js");
  assert.match(overview, /document\.querySelector\("\.ov-grid > \.needs-panel, \.sf-body > \.needs-panel"\)/);
  assert.match(overview, /if \(!panel \|\| !ctx \|\| ctx\.base\) return;/);
});

test("the research-line guide is grey", async () => {
  const css = await read("css/app.css");
  assert.match(css, /\.needs-branch\{[^}]*border-left:2px solid color-mix\(in srgb,var\(--mute\) 40%,transparent\)/);
  assert.doesNotMatch(css, /\.needs-branch\{[^}]*--violet/);
});

// ------------------------------------------------------------ History
import { HISTORY_KINDS, historyCounts, historyFromNotice, historyFromUnit, mergeHistory, normalizeHistoryKind } from "../../ark_studio/web/js/needs-model.js";

test("History: decisions and reviews with replies, mentions and assignments, newest first", () => {
  assert.deepEqual(HISTORY_KINDS, ["decision", "review", "assigned", "reply"]);
  const unit = historyFromUnit({ uid: "D-1", title: "Range", type: "decision", tags: ["needs:decided", "branch:sim/real"], updated_at: "2026-11-02T00:00:00Z", assignee: "ana" });
  assert.equal(unit.kind, "decision");
  assert.equal(unit.state, "decided");
  assert.deepEqual(unit.branches, ["sim/real"]);
  const mention = historyFromNotice({ kind: "mention", key: "m:4", uid: "T-1", state: "read", at: "2026-11-03T00:00:00Z", who: "ana", who_name: "Ana", lines: ["a"] });
  assert.equal(mention.kind, "reply");
  assert.equal(mention.sub, "mention");
  assert.equal(mention.whoName, "Ana");
  const merged = mergeHistory([{ uid: "T-2", type: "task", tags: ["needs:accepted"], updated_at: "2026-11-01T00:00:00Z" }],
    [{ kind: "assigned", key: "a:T-3", uid: "T-3", state: "cleared", at: "2026-11-05T00:00:00Z" }, { kind: "mention", key: "m:4", state: "read", at: "2026-11-03T00:00:00Z" }]);
  assert.deepEqual(merged.map((e) => e.key), ["a:T-3", "m:4", "u:T-2"]);
  assert.deepEqual(historyCounts(merged), { all: 3, mention: 1, decision: 0, review: 1, assigned: 1, reply: 1 });
  assert.equal(normalizeHistoryKind("reply"), "reply");
  assert.equal(normalizeHistoryKind("session"), "all");
});

test("History sorts by user action time (outcome_at, reply time, epoch ms across +00:00/.000000Z) and preserves commentId (T-0653)", async () => {
  // outcome_at beats later post-accept agent edit updated_at
  const accepted = historyFromUnit({
    uid: "T-10", type: "task", tags: ["needs:accepted"],
    outcome_at: "2026-12-13T10:00:00+00:00",
    updated_at: "2026-12-13T18:00:00+00:00",
  });
  assert.equal(accepted.at, "2026-12-13T10:00:00+00:00");

  // read reply uses reply time (since), NOT later bulk mark-all-read seen time (at)
  const readReply = historyFromNotice({
    kind: "reply", id: 421, key: "c:421", uid: "T-11", state: "read",
    since: "2026-12-13T11:00:00+00:00",
    at: "2026-12-13T19:00:00.000000Z",
  });
  assert.equal(readReply.at, "2026-12-13T11:00:00+00:00");
  assert.equal(readReply.commentId, 421);

  // answered reply uses user's reply time (at / action_at)
  const answered = historyFromNotice({
    kind: "reply", id: 422, key: "c:422", uid: "T-12", state: "answered",
    since: "2026-12-13T09:00:00+00:00",
    at: "2026-12-13T12:00:00+00:00",
    action_at: "2026-12-13T12:00:00+00:00",
  });
  assert.equal(answered.at, "2026-12-13T12:00:00+00:00");
  assert.equal(answered.commentId, 422);

  // Mixed +00:00 vs .000000Z timestamps sort chronologically (epoch ms), not lexicographically
  const merged = mergeHistory(
    [
      { uid: "T-10", type: "task", tags: ["needs:accepted"], outcome_at: "2026-12-13T10:00:00+00:00", updated_at: "2026-12-13T18:00:00+00:00" },
      { uid: "D-20", type: "decision", tags: ["needs:decided"], outcome_at: "2026-12-13T12:00:01+00:00", updated_at: "2026-12-13T12:00:01+00:00" },
    ],
    [
      { kind: "reply", id: 421, key: "c:421", uid: "T-11", state: "read", since: "2026-12-13T11:00:00+00:00", at: "2026-12-13T19:00:00.000000Z" },
      { kind: "assigned", key: "a:T-13", uid: "T-13", state: "cleared", at: "2026-12-13T12:00:00.500000Z" },
    ],
  );
  assert.deepEqual(merged.map((e) => e.key), ["u:D-20", "a:T-13", "c:421", "u:T-10"]);

  // Reply click passes focusCommentId across Full Review, Simple Feed History, Simple Home & Home Center
  assert.match(await read("js/views/review.js"), /focusCommentId:\s*e\.commentId/);
  assert.match(await read("js/feed/feed-history-view.js"), /focusCommentId:\s*e\.commentId/);
  assert.match(await read("js/views/simple-home.js"), /item\.focusCommentId\s*!=\s*null/);
  assert.match(await read("js/home-center.js"), /u\.focusCommentId\s*!=\s*null/);
});

test("History view reads both lists and labels every state", async () => {
  const src = await read("js/views/review.js");
  assert.match(src, /api\.needsHistory\(\)\.catch\(/);
  assert.match(src, /mergeHistory\(units, notices\?\.items \|\| \[\], notices\?\.review_groups \|\| \[\]\)/);
  assert.match(src, /sort:\s*"outcome"/);
  assert.match(src, /kindChip\(k, counts, kind,/);
  const feedHist = await read("js/feed/feed-history-view.js");
  assert.match(feedHist, /sort:\s*"outcome"/);
  assert.match(feedHist, /noticeRes\?\.review_groups/);
  assert.match(feedHist, /invalidate,/);
  const simpleHome = await read("js/views/simple-home.js");
  assert.match(simpleHome, /historyPanel\.invalidate\(\)/);
  for (const file of ["js/i18n-zh.js", "js/i18n-en.js"]) {
    const text = await read(file);
    for (const state of ["answered", "resolved", "done", "read", "cleared", "partial"]) assert.match(text, new RegExp(`"review\.hstate\.${state}"`));
    for (const key of ["history.kind.review_group", "history.outcome.partial", "history.group_members_count", "history.group_more_members", "history.group_collapse_members"]) {
      assert.ok(text.includes(`"${key}"`), `${file} missing ${key}`);
    }
  }
});

test("History merges review groups, folds same-decision members, and keeps later standalone reviews & decisions (T-0703)", async () => {
  const { historyFromReviewGroup, mergeHistory: mergeHistoryWithGroups } = await import("../../ark_studio/web/js/history-model.js");
  const rg = historyFromReviewGroup({
    key: "rg:RG-202:99",
    id: "RG-202",
    title: "Delivery acceptance",
    review_kind: "acceptance",
    state: "accepted",
    action_at: "2026-12-15T06:05:05+00:00",
    members: [
      { uid: "T-0694", title: "Adapter", outcome: "accepted" },
      { uid: "F-0206", title: "Report", outcome: "accepted" },
    ],
    lines: ["GPU"],
  });
  assert.equal(rg.kind, "review");
  assert.equal(rg.sub, "review_group");
  assert.equal(rg.reviewGroupId, "RG-202");
  assert.equal(rg.members.length, 2);

  const merged = mergeHistoryWithGroups(
    [
      // Same timestamp as RG-202 -> folded into RG-202 card
      { uid: "T-0694", type: "task", title: "Adapter", tags: ["needs:accepted"], outcome_at: "2026-12-15T06:05:05+00:00" },
      // Later standalone review -> NOT folded
      { uid: "F-0206", type: "artifact", title: "Report", tags: ["needs:accepted"], outcome_at: "2026-12-15T07:00:00+00:00" },
      // Decision unit at same timestamp -> NEVER folded
      { uid: "D-0536", type: "decision", title: "Choice", tags: ["needs:decided"], outcome_at: "2026-12-15T06:05:05+00:00" },
    ],
    [],
    [
      {
        key: "rg:RG-202:99",
        id: "RG-202",
        title: "Delivery acceptance",
        review_kind: "acceptance",
        state: "accepted",
        action_at: "2026-12-15T06:05:05+00:00",
        members: [
          { uid: "T-0694", outcome: "accepted" },
          { uid: "F-0206", outcome: "accepted" },
          { uid: "D-0536", outcome: "accepted" },
        ],
      },
    ],
  );
  assert.deepEqual(merged.map((e) => e.key), ["u:F-0206", "u:D-0536", "rg:RG-202:99"]);
  assert.equal(merged.find((e) => e.key === "rg:RG-202:99").members[0].title, "Adapter");
});

// ------------------------------------------------------------ Bulk read
test("replies, mentions and assignments are selectable and read in bulk", async () => {
  const home = await read("js/home-center.js");
  assert.match(home, /uid: e\.key, kind: "notice", notice: e\.kind/);
  assert.match(home, /class: "needs-select hc-select"/);
  assert.match(home, /onclick: \(\) => markNoticesRead\(ctx, unreadNotices\)/);
  // The cached rows change with the selection.
  assert.match(home, /\["r", e\.key, e\.new, e\.at, d\.body, picked\]/);
  const ui = await read("js/needs-ui.js");
  assert.match(ui, /export async function markNoticesRead\(ctx, keys = \[\]\)/);
  assert.match(ui, /export async function clearNotices\(ctx, keys = \[\]\)/);
  assert.match(ui, /const SEEN_BATCH = 200;/);
  assert.match(ui, /markNeedsSeen\(\{ \[field\]: keys\.slice\(i, i \+ SEEN_BATCH\) \}\)/);
  const review = await read("js/views/review.js");
  assert.match(review, /const notices = chosen\.filter\(\(item\) => item\.kind === "notice"\);/);
  assert.match(review, /dataset: \{ bulk: "read" \}/);
  assert.match(review, /dataset: \{ bulk: "dismiss" \}/);
  // Accept / send back only show with decisions or reviews selected.
  assert.match(review, /units\.length \? h\("button", \{\s+class: "btn sm primary", type: "button", disabled: onlyDecisions, dataset: \{ bulk: "accept" \}/);
  for (const file of ["js/i18n-zh.js", "js/i18n-en.js"]) {
    const text = await read(file);
    for (const key of ["needs.read_all_n", "needs.read_selected", "needs.clear_selected", "needs.read_n", "needs.cleared_n"]) assert.ok(text.includes(`"${key}"`), `${file} ${key}`);
  }
});
