// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import {
  SIMPLE_FEED_CHANNELS,
  COMMENT_SUB_CHANNELS,
  NO_BRANCH_VALUE,
  NO_ASSIGNEE_VALUE,
  AI_SEARCH_STORAGE_KEY,
  fromBoardItem,
  parseBoardFeed,
  parseProjectFallbackFeed,
  mergeFeedWithAllNodes,
  filterSearchAllNodes,
  normalizeAiSearchMarkdown,
  clampAiMarkdown,
  loadAiSearchEnabled,
  saveAiSearchEnabled,
  extractProjectOptions,
  extractBranchTree,
  extractAssigneeOptions,
  recommendScore,
  hotScore,
  fuzzyTextScore,
  searchMatchScore,
  searchRankScore,
  filterFeedItems,
  channelCounts,
  channelUnreadCounts,
  commentSubKind,
  commentSubCounts,
  commentSubUnreadCounts,
  unreadItemsInChannel,
  foldExcerpt,
  extractMediaRefs,
  mediaThumbUrl,
  itemMediaCount,
  fileExtensionInfo,
  loadSimpleFeedFilters,
  saveSimpleFeedFilters,
  sortMediaAttachments,
  simpleFeedViewStateKey,
  rememberSimpleFeedViewState,
  captureFeedAnchor,
  feedAnchorDelta,
  restoreFeedScrollTop,
  isValidNeedsKey,
  needsKeysForFeedItem,
} from "../../ark_studio/web/js/simple-feed-model.js";
import { isTabVisibleInMode, visibleScopes } from "../../ark_studio/web/js/settings-tabs.js";

test("SIMPLE_FEED_CHANNELS places comment last after assigned without following", () => {
  assert.deepEqual(SIMPLE_FEED_CHANNELS, [
    "all",
    "hot",
    "approval",
    "acceptance",
    "decision",
    "assigned",
    "comment",
  ]);
  assert.deepEqual(COMMENT_SUB_CHANNELS, ["all", "reply", "mention", "waiting"]);
  assert.ok(!SIMPLE_FEED_CHANNELS.includes("following"));
});

test("comment channel is isolated from earlier channels and splits into reply, mention, and waiting", () => {
  const board = {
    projects: [
      {
        id: "prj_a",
        name: "ARK_Develop",
        groups: {
          review: [
            { uid: "T-10", title: "Plan approval", review_kind: "approval", status: "review", new: true },
            { uid: "T-11", title: "Delivery review", status: "review", new: true },
          ],
          reply: [
            { id: 101, key: "c:101", uid: "T-11", title: "Delivery review", kind: "reply", body: "Please check", new: true },
            { id: 102, key: "m:102", uid: "T-12", title: "Mentioned task", kind: "mention", body: "@MasterYip look here", new: true },
            { id: 103, key: "a:103", uid: "T-13", title: "Agent reply", kind: "agent_reply", target: "s_99", body: "Done!", new: true },
          ],
          assigned: [
            { uid: "T-14", title: "Assigned to me", status: "open", new: true },
          ],
          session: [
            { id: "s_wait", title: "Needs answer", state: "waiting", questions: ["Ship v2?"], at: "2026-12-05T01:00:00Z", new: true },
            { id: "s_done", title: "Finished subagent", state: "done", at: "2026-12-05T00:00:00Z", new: true },
          ],
        },
      },
    ],
  };
  const items = parseBoardFeed(board, { currentProjectId: "prj_a" });
  const counts = channelCounts(items);
  assert.equal(counts.approval, 1);
  assert.equal(counts.acceptance, 1);
  assert.equal(counts.assigned, 1);
  assert.equal(counts.comment, 4);
  // Comments & waiting sessions must NOT leak into recommend ("all") or hot
  assert.equal(counts.all, 3);
  assert.equal(counts.hot, 2);
  assert.ok(filterFeedItems(items, { channel: "all" }).every((it) => !commentSubKind(it)));
  assert.ok(filterFeedItems(items, { channel: "hot" }).every((it) => !commentSubKind(it)));

  const subCounts = commentSubCounts(items);
  assert.deepEqual(subCounts, { all: 4, reply: 1, mention: 1, waiting: 2 });
  assert.equal(filterFeedItems(items, { channel: "comment", commentSub: "reply" }).length, 1);
  assert.equal(filterFeedItems(items, { channel: "comment", commentSub: "mention" }).length, 1);
  assert.equal(filterFeedItems(items, { channel: "comment", commentSub: "waiting" }).length, 2);
  assert.equal(filterFeedItems(items, { channel: "assigned" })[0].uid, "T-14");
});

test("Simple mode hides advanced Settings scopes and tabs", () => {
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true }), ["personal", "project", "device"]);
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true, local: true }), ["personal", "project", "device"]);
  assert.equal(isTabVisibleInMode("display", true), true);
  assert.equal(isTabVisibleInMode("resources", true), true);
  assert.equal(isTabVisibleInMode("mobile", true), true);
  assert.equal(isTabVisibleInMode("tunnel", true), false);
  assert.equal(isTabVisibleInMode("tunnel", false), true);
  assert.equal(isTabVisibleInMode("graphs", true), false);
  assert.equal(isTabVisibleInMode("plugins", true), false);
  assert.equal(isTabVisibleInMode("schedules", true), false);
  assert.equal(isTabVisibleInMode("admin", true), false);
  assert.equal(isTabVisibleInMode("gpu", true), false);
  assert.equal(isTabVisibleInMode("plugins", false), true);
});

test("foldExcerpt strips markdown syntax cleanly into readable prose", () => {
  const md = "## Summary {#sec}\n- **Added** [demo video](media:12) and `ark-server`\n![img](media:9)\n```sh\necho hi\n```";
  const out = foldExcerpt(md, 100);
  assert.ok(out.includes("Summary"));
  assert.ok(out.includes("Added demo video and ark-server"));
  assert.ok(!out.includes("##"));
  assert.ok(!out.includes("{#sec}"));
  assert.ok(!out.includes("media:9"));
});

test("parseBoardFeed extracts cross-project items, media/video refs, and strict targetKind", () => {
  const board = {
    projects: [
      {
        id: "prj_a",
        name: "ARK_Develop",
        pulse: { agents: { running: 2 } },
        groups: {
          review: [
            {
              uid: "T-0199",
              title: "宣传片 v15",
              status: "review",
              review_note: "已补齐 BGM",
              new: true,
              updated_at: "2026-12-04T05:00:00Z",
              media: [
                { id: 1265, kind: "video", url: "assets/files/v15.mp4", caption: "v15 X" },
                { id: 1246, kind: "image", is_image: true, url: "assets/files/sheet.png" },
              ],
            },
          ],
          session: [
            { session_id: "s_1", title: "Live worker", status: "running", updated_at: "2026-12-04T05:10:00Z" },
          ],
        },
      },
      {
        id: "prj_b",
        name: "PredActor",
        groups: {
          decision: [
            {
              uid: "D-0010",
              title: "Choose decoder architecture",
              importance: "P0",
              comment_count: 5,
              new: true,
              updated_at: "2026-12-04T04:50:00Z",
            },
          ],
        },
      },
    ],
  };

  const items = parseBoardFeed(board, { currentProjectId: "prj_a" });
  assert.equal(items.length, 3);
  const v15 = items.find((x) => x.uid === "T-0199");
  assert.equal(v15.targetKind, "unit");
  assert.equal(v15.media.length, 2);
  assert.equal(v15.media[0].isVideo, true);
  assert.equal(v15.media[0].url, "/api/media/1265/raw");

  const sess = items.find((x) => x.uid === "s_1");
  assert.equal(sess.targetKind, "session");
  assert.equal(sess.kind, "session");

  const opts = extractProjectOptions(board, items);
  assert.equal(opts.length, 2);
  assert.equal(opts[0].runningAgents, 2);
  assert.equal(opts[0].itemCount, 2);
});

test("recommendScore puts important + newest first and hotScore ranks high-discussion reviewables", () => {
  const now = Date.parse("2026-12-04T05:30:00Z");
  const p0Fresh = {
    uid: "D-1", projectId: "p1", kind: "decision", importance: "P0", unread: true,
    updatedAt: "2026-12-04T05:15:00Z", commentCount: 4, round: 2, media: [{ url: "/api/media/1/raw" }],
  };
  const oldTask = {
    uid: "T-2", projectId: "p1", kind: "other", importance: "", unread: false,
    updatedAt: "2026-11-20T00:00:00Z", commentCount: 0, round: 0, media: [],
  };
  const hotReview = {
    uid: "T-3", projectId: "p1", kind: "acceptance", importance: "P1", unread: true,
    updatedAt: "2026-12-04T04:00:00Z", commentCount: 8, round: 3, media: [{ url: "/api/media/2/raw" }],
  };

  assert.ok(recommendScore(p0Fresh, now) > recommendScore(oldTask, now));
  assert.ok(hotScore(hotReview, now) > hotScore(oldTask, now));

  const rec = filterFeedItems([oldTask, p0Fresh, hotReview], { channel: "all", nowMs: now });
  assert.equal(rec[0].uid, "D-1");

  const hot = filterFeedItems([oldTask, p0Fresh, hotReview], { channel: "hot", nowMs: now });
  assert.equal(hot.length, 2, "hot list includes reviewable items only");
  assert.equal(hot[0].uid, "T-3");
});

test("extractMediaRefs resolves cross-project media URLs and supports images, videos, audio, and files", () => {
  const refs = extractMediaRefs(
    {
      media: [
        { id: 10, preview_kind: "image", thumb_url: "/api/media/10/thumb", raw_url: "/api/media/10/raw", caption: "Chart" },
        { id: 11, preview_kind: "video", poster_url: "/api/media/11/poster", raw_url: "/api/media/11/raw", caption: "Demo" },
        { id: 12, kind: "audio", url: "assets/bgm.mp3", raw_url: "/api/media/12/raw", caption: "BGM" },
        { id: 13, kind: "file", url: "assets/report.pdf", raw_url: "/api/media/13/raw", caption: "Report PDF" },
        { id: 14, kind: "file", url: "assets/bundle.zip", raw_url: "/api/media/14/raw", caption: "Archive" },
      ],
    },
    "See ![shot](media:77)",
    "",
    { projectId: "prj_other", currentProjectId: "prj_a" },
  );
  assert.equal(refs.length, 6);
  assert.equal(refs[0].mediaKind, "image");
  assert.equal(refs[0].raw_url, "/api/media/10/raw?ark_project=prj_other");
  assert.equal(refs[0].thumb_url, "/api/media/10/thumb?ark_project=prj_other");
  assert.equal(refs[1].mediaKind, "video");
  assert.equal(refs[1].poster_url, "/api/media/11/poster?ark_project=prj_other");
  assert.equal(refs[2].mediaKind, "audio");
  assert.equal(refs[3].mediaKind, "pdf");
  assert.equal(refs[3].isPdf, true);
  assert.equal(refs[4].mediaKind, "file");
  assert.equal(refs[5].url, "/api/media/77/raw?ark_project=prj_other");
});

test("parseBoardFeed hydrates lightweight board items from needsLookup with full media and review notes", () => {
  const board = {
    projects: [{
      id: "prj_a",
      name: "ARK_Develop",
      groups: { review: [{ uid: "T-0199", title: "Promo v15", status: "review", new: true }] },
    }],
  };
  const needsLookup = new Map([
    ["T-0199", {
      uid: "T-0199",
      review_note: "Check BGM",
      review_round: 3,
      comments_open: 2,
      media: [{ id: 1265, preview_kind: "video", poster_url: "/api/media/1265/poster", raw_url: "/api/media/1265/raw", caption: "v15" }],
    }],
  ]);
  const items = parseBoardFeed(board, { currentProjectId: "prj_a", needsLookup });
  assert.equal(items.length, 1);
  assert.equal(items[0].media.length, 1);
  assert.equal(items[0].media[0].isVideo, true);
  assert.equal(items[0].reviewNote, "Check BGM");
  assert.equal(items[0].round, 3);
  assert.equal(items[0].commentCount, 2);
});

test("parseBoardFeed hydrates review_group items with members, summary, review_note, and member media", () => {
  const board = {
    projects: [{
      id: "prj_b",
      name: "BrainStorm",
      groups: {
        review: [{
          id: "rg_lyra",
          kind: "review_group",
          title: "Lyra delivery",
          author: "agent:demo",
          new: true,
        }],
      },
    }],
  };
  const needsLookup = new Map([
    ["prj_b\nrg_lyra", {
      id: "rg_lyra",
      kind: "review_group",
      review_kind: "acceptance",
      round: 2,
      summary: "Completed analysis and three claim checks.",
      review_note: "Focus on memory budget and SFT pipeline",
      comments: [{ id: 1, body: "Added summary table", resolved: false }],
      members: [
        { uid: "C-0001", title: "Compute budget", type: "claim", media: [{ id: 901, preview_kind: "image", raw_url: "/api/media/901/raw", caption: "Memory comparison" }] },
        { uid: "T-0004", title: "Technique breakdown", type: "task" },
      ],
    }],
  ]);
  const items = parseBoardFeed(board, { currentProjectId: "prj_a", needsLookup });
  assert.equal(items.length, 1);
  assert.equal(items[0].targetKind, "review_group");
  assert.equal(items[0].members.length, 2);
  assert.equal(items[0].reviewNote, "Focus on memory budget and SFT pipeline");
  assert.equal(items[0].round, 2);
  assert.equal(items[0].commentCount, 1);
  assert.equal(items[0].media.length, 1);
  assert.equal(items[0].media[0].raw_url, "/api/media/901/raw?ark_project=prj_b");
  assert.equal(items[0].rawItem.members.length, 2);
});

test("extractBranchTree builds multi-level hierarchy with deduplicated subtree counts and unassigned", () => {
  const items = [
    { uid: "F-1", projectId: "p1", branches: ["art/pbr/metal", "art/pbr/wet"], assignee: "alice", kind: "acceptance" },
    { uid: "F-2", projectId: "p1", branches: ["art/lighting"], assignee: "bob", kind: "acceptance" },
    { uid: "F-3", projectId: "p1", branches: ["gameplay/ai"], assignee: "alice", kind: "approval" },
    { uid: "F-4", projectId: "p1", branches: [], assignee: "", kind: "decision" },
  ];
  const tree = extractBranchTree(items);
  assert.equal(tree.totalCount, 4);
  assert.equal(tree.unassignedCount, 1);
  assert.equal(tree.roots.length, 2);
  const art = tree.roots.find((n) => n.path === "art");
  assert.equal(art.count, 2, "F-1 counted once under art despite two child branches");
  assert.equal(art.children.length, 2);
  const pbr = art.children.find((n) => n.path === "art/pbr");
  assert.equal(pbr.depth, 1);
  assert.equal(pbr.count, 1);
  assert.equal(pbr.children.length, 2);
  assert.equal(pbr.children[0].depth, 2);

  // Filter by parent level matches all descendants; NO_BRANCH_VALUE matches unassigned.
  const artFiltered = filterFeedItems(items, { branch: "art" });
  assert.deepEqual(artFiltered.map((x) => x.uid).sort(), ["F-1", "F-2"]);
  const noBranch = filterFeedItems(items, { branch: NO_BRANCH_VALUE });
  assert.deepEqual(noBranch.map((x) => x.uid), ["F-4"]);
});

test("extractAssigneeOptions and assignee filtering work across named and unassigned items", () => {
  const items = [
    { uid: "F-1", projectId: "p1", branches: ["art"], assignee: "alice", kind: "acceptance" },
    { uid: "F-2", projectId: "p1", branches: ["art"], assignee: "bob", kind: "acceptance" },
    { uid: "F-3", projectId: "p1", branches: ["code"], assignee: "alice", kind: "approval" },
    { uid: "F-4", projectId: "p1", branches: [], assignee: "", kind: "decision" },
  ];
  const info = extractAssigneeOptions(items);
  assert.equal(info.totalCount, 4);
  assert.equal(info.unassignedCount, 1);
  assert.deepEqual(info.assignees, [{ name: "alice", count: 2 }, { name: "bob", count: 1 }]);

  assert.deepEqual(filterFeedItems(items, { assignee: "alice" }).map((x) => x.uid).sort(), ["F-1", "F-3"]);
  assert.deepEqual(filterFeedItems(items, { assignee: NO_ASSIGNEE_VALUE }).map((x) => x.uid), ["F-4"]);
  const counts = channelCounts(items, { assignee: "alice" });
  assert.equal(counts.acceptance, 1);
  assert.equal(counts.approval, 1);
  assert.equal(counts.decision, 0);
});

test("smart fuzzy search ranks high match relevance first and breaks ties with heat/activity", () => {
  const now = Date.parse("2026-12-05T10:00:00Z");
  const exactTitle = {
    uid: "F-0003", unitUid: "F-0003", title: "M3 美术渲染：Shader PBR 材质重构",
    reviewNote: "重点看湿润路面反光", excerpt: "60fps 验证通过", bodyText: "",
    branches: ["art/pbr"], assignee: "alice", kind: "acceptance",
    unread: false, commentCount: 0, round: 1, updatedAt: "2026-12-04T10:00:00Z",
  };
  const weakBodyHot = {
    uid: "T-0099", unitUid: "T-0099", title: "服务器部署与监控日志汇总",
    reviewNote: "", excerpt: "顺带提到一次材质资源同步", bodyText: "shader 缓存路径已配置",
    branches: ["ops"], assignee: "bob", kind: "decision", importance: "P0",
    unread: true, commentCount: 15, round: 4, updatedAt: "2026-12-05T09:58:00Z",
  };
  const secondTitleHot = {
    uid: "F-0008", unitUid: "F-0008", title: "M3 材质与光照调优",
    reviewNote: "", excerpt: "材质细节", bodyText: "",
    branches: ["art/lighting"], assignee: "alice", kind: "acceptance", importance: "P0",
    unread: true, commentCount: 8, round: 3, updatedAt: "2026-12-05T09:55:00Z",
  };
  const secondTitleCold = {
    uid: "F-0009", unitUid: "F-0009", title: "M3 材质与光照调优",
    reviewNote: "", excerpt: "材质细节", bodyText: "",
    branches: ["art/lighting"], assignee: "alice", kind: "acceptance",
    unread: false, commentCount: 0, round: 1, updatedAt: "2026-11-20T09:00:00Z",
  };

  // Compact UID fuzzy match ("f3" -> F-0003)
  assert.ok(searchMatchScore(exactTitle, "f3") > 800);
  // Typo tolerance ("shder" -> "Shader")
  assert.ok(fuzzyTextScore("Shader PBR", "shder") > 0.5);
  // Multi-term fuzzy match ("M3 质材" with CJK swap)
  assert.ok(searchMatchScore(exactTitle, "M3 质材") > 0);
  // High title relevance beats weak body hit even when the body hit is very hot
  assert.ok(searchRankScore(exactTitle, "Shader", now) > searchRankScore(weakBodyHot, "Shader", now));
  // Equal title relevance -> hotter/fresher/unread P0 item ranks first
  const ranked = filterFeedItems([secondTitleCold, secondTitleHot, weakBodyHot], { query: "M3 材质", nowMs: now });
  assert.equal(ranked[0].uid, "F-0008");
  assert.equal(ranked[1].uid, "F-0009");
});

test("channelUnreadCounts and commentSubUnreadCounts track unread vs seen counts across all channels including all/hot", () => {
  const items = [
    { uid: "F-1", projectId: "p1", kind: "acceptance", unread: true },
    { uid: "T-2", projectId: "p1", kind: "approval", unread: false },
    { uid: "D-3", projectId: "p1", kind: "decision", unread: false },
    { uid: "C-4", projectId: "p1", kind: "comment", replyKind: "mention", unread: true },
    { uid: "C-5", projectId: "p1", kind: "comment", replyKind: "reply", unread: false },
  ];
  const totals = channelCounts(items);
  const unreads = channelUnreadCounts(items);
  assert.equal(totals.all, 3);
  assert.equal(unreads.all, 1);
  assert.equal(totals.hot, 3);
  assert.equal(unreads.hot, 1);
  assert.equal(totals.approval, 1);
  assert.equal(unreads.approval, 0);
  assert.equal(totals.acceptance, 1);
  assert.equal(unreads.acceptance, 1);
  assert.equal(totals.comment, 2);
  assert.equal(unreads.comment, 1);

  const subUnreads = commentSubUnreadCounts(items);
  assert.deepEqual(subUnreads, { all: 1, reply: 0, mention: 1, waiting: 0 });
});

test("parseBoardFeed extracts since as updatedAt, preserves tags, and sortMediaAttachments supports default/latest", () => {
  const board = {
    projects: [{
      id: "prj_1",
      name: "Demo",
      groups: {
        decision: [{
          key: "n:D-001",
          uid: "D-001",
          title: "Pick model",
          since: "2026-12-05T01:00:00Z",
          new: true,
        }],
      },
    }],
  };
  const unitLookup = new Map([["D-001", {
    uid: "D-001",
    updated_at: "2026-12-05T02:30:00Z",
    tags: ["marker:star-yellow", "branch:eval"],
  }]]);
  const items = parseBoardFeed(board, { currentProjectId: "prj_1", unitLookup });
  assert.equal(items.length, 1);
  assert.equal(items[0].updatedAt, "2026-12-05T02:30:00Z");
  assert.ok(items[0].tags.includes("marker:star-yellow"));

  const rawOnly = parseBoardFeed(board, { currentProjectId: "prj_2" });
  assert.equal(rawOnly[0].updatedAt, "2026-12-05T01:00:00Z");

  const media = [
    { id: 10, url: "/api/media/10", createdAt: "2026-12-01T10:00:00Z" },
    { id: 25, url: "/api/media/25", createdAt: "2026-12-03T10:00:00Z" },
    { id: 18, url: "/api/media/18", createdAt: "2026-12-02T10:00:00Z" },
  ];
  assert.deepEqual(sortMediaAttachments(media, "default").map((x) => x.id), [10, 25, 18]);
  assert.deepEqual(sortMediaAttachments(media, "latest").map((x) => x.id), [25, 18, 10]);

  const noDates = [
    { id: 100, url: "/api/media/100", isNew: false },
    { id: 205, url: "/api/media/205", isNew: true },
    { id: 150, url: "/api/media/150", isNew: false },
  ];
  assert.deepEqual(sortMediaAttachments(noDates, "latest").map((x) => x.id), [205, 150, 100]);
});

test("parseBoardFeed extracts replyId from id, comment_id, or replyKey fallback for comment notices", () => {
  const board = {
    projects: [{
      id: "prj_1",
      name: "Demo",
      groups: {
        reply: [
          { key: "r:546", kind: "reply", id: 546, uid: "T-0288", title: "Plugin API v2", body: "Reply body", new: true },
          { key: "m:789", kind: "mention", uid: "T-0289", title: "P1 plan", body: "@MasterYip", new: true },
          { key: "r:901", kind: "reply", comment_id: 901, uid: "T-0290", title: "Other", body: "Hi", new: true },
        ],
      },
    }],
  };
  const items = parseBoardFeed(board, { currentProjectId: "prj_1" });
  const byKey = new Map(items.map((it) => [it.replyKey, it]));
  assert.equal(byKey.get("r:546")?.replyId, 546);
  assert.equal(byKey.get("m:789")?.replyId, 789);
  assert.equal(byKey.get("r:901")?.replyId, 901);
});

test("parseBoardFeed enriches cross-referenced media:N video refs from sibling items in the same project", () => {
  const board = {
    projects: [{
      id: "prj_1",
      name: "Demo",
      groups: {
        review: [
          {
            key: "u:T-0278", uid: "T-0278", title: "Promo master", review_kind: "acceptance",
            media: [
              { id: 1348, kind: "video", preview_kind: "video", raw_url: "/api/media/1348/raw", poster_url: "/api/media/1348/poster", caption: "ZH 1080p60", new: true },
            ],
          },
          {
            key: "u:T-0279", uid: "T-0279", title: "Promo scenes", review_kind: "acceptance",
            review_note: "Check media:1348 for the updated clip.",
            media: [],
          },
        ],
      },
    }],
  };
  const items = parseBoardFeed(board, { currentProjectId: "prj_1" });
  const t279 = items.find((it) => it.uid === "T-0279");
  assert.equal(t279.media.length, 1);
  assert.equal(t279.media[0].isVideo, true);
  assert.equal(t279.media[0].caption, "ZH 1080p60");
  assert.equal(t279.media[0].poster_url, "/api/media/1348/poster");
  assert.equal(t279.media[0].isNew, true);
});

test("fileExtensionInfo extracts crisp uppercase extension badges for non-media files", () => {
  assert.deepEqual(fileExtensionInfo({ sourceUrl: "assets/files/abc-ark-studio-2.1.15-preview.apk" }), { ext: "APK", label: "APK", kind: "apk" });
  assert.deepEqual(fileExtensionInfo({ url: "assets/files/train_run.log" }), { ext: "LOG", label: "LOG", kind: "log" });
  assert.deepEqual(fileExtensionInfo({ url: "scripts/solver.py" }), { ext: "PY", label: "PY", kind: "code" });
  assert.deepEqual(fileExtensionInfo({ url: "src/main.c" }), { ext: "C", label: "C", kind: "code" });
  assert.deepEqual(fileExtensionInfo({ url: "/api/media/1351/raw", mime: "application/vnd.android.package-archive" }), { ext: "APK", label: "APK", kind: "apk" });
  assert.deepEqual(fileExtensionInfo({ url: "/api/media/1351/raw", caption: "Android Preview APK (T-0302)" }), { ext: "APK", label: "APK", kind: "apk" });
  assert.deepEqual(fileExtensionInfo({ url: "/api/media/999/raw" }), { ext: "", label: "FILE", kind: "file" });
});

test("parseBoardFeed resolves non-image media:N from review_anchors as file extension preview instead of broken image", () => {
  const board = {
    projects: [{
      id: "prj_1",
      name: "Demo",
      groups: {
        review: [
          {
            key: "g:RG-27", uid: "RG-27", kind: "review_group", title: "Android Preview APK",
            review_note: "Install media:1351 to verify.",
            review_anchors: [{
              media: 1351,
              media_item: {
                id: 1351,
                url: "assets/files/ark-studio-2.1.15-preview-r2.apk",
                kind: "document",
                caption: "Android Preview APK (T-0302 R2)",
                is_image: false,
                raw_url: "/api/media/1351/raw",
                preview_kind: null,
              },
            }],
            media: [],
          },
          {
            key: "u:T-0302", uid: "T-0302", title: "Cross-ref APK",
            review_note: "See media:1351",
            media: [],
          },
        ],
      },
    }],
  };
  const items = parseBoardFeed(board, { currentProjectId: "prj_1" });
  const rg = items.find((it) => it.uid === "RG-27");
  assert.equal(rg.media.length, 1);
  assert.equal(rg.media[0].isImage, false);
  assert.equal(rg.media[0].mediaKind, "file");
  assert.equal(rg.media[0].ext, "APK");
  assert.equal(rg.media[0].extKind, "apk");
  const t302 = items.find((it) => it.uid === "T-0302");
  assert.equal(t302.media.length, 1);
  assert.equal(t302.media[0].isImage, false);
  assert.equal(t302.media[0].mediaKind, "file");
  assert.equal(t302.media[0].ext, "APK");
});

test("loadSimpleFeedFilters and saveSimpleFeedFilters persist global My Board and per-project branch/assignee filters", () => {
  const data = new Map();
  const storage = { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => data.set(k, v) };
  assert.deepEqual(loadSimpleFeedFilters(storage, { scope: "all" }), { branch: "", assignee: "" });
  saveSimpleFeedFilters({ branch: "前端 / UI", assignee: "MasterYip" }, storage, { scope: "all" });
  assert.deepEqual(loadSimpleFeedFilters(storage, { scope: "all" }), { branch: "前端 / UI", assignee: "MasterYip" });
  // Project scope is isolated from global My Board scope.
  assert.deepEqual(loadSimpleFeedFilters(storage, { scope: "project", projectId: "prj_1" }), { branch: "", assignee: "" });
  saveSimpleFeedFilters({ branch: "后端", assignee: "__unassigned__" }, storage, { scope: "project", projectId: "prj_1" });
  assert.deepEqual(loadSimpleFeedFilters(storage, { scope: "project", projectId: "prj_1" }), { branch: "后端", assignee: "__unassigned__" });
  assert.deepEqual(loadSimpleFeedFilters(storage, { scope: "all" }), { branch: "前端 / UI", assignee: "MasterYip" });
  // Corrupt storage falls back cleanly.
  assert.deepEqual(loadSimpleFeedFilters({ getItem: () => "{bad" }, { scope: "all" }), { branch: "", assignee: "" });
});

test("a feed view's remembered state is keyed by layout file, scope and project, and is bounded", () => {
  assert.equal(simpleFeedViewStateKey({ layoutKey: "ark.simpleFeed.layout.v1", scope: "project", projectId: "prj_1" }),
    "ark.simpleFeed.layout.v1|project|prj_1");
  assert.equal(simpleFeedViewStateKey({ layoutKey: "ark.fullFeed.layout.v1", scope: "all" }),
    "ark.fullFeed.layout.v1|all|");
  assert.notEqual(
    simpleFeedViewStateKey({ layoutKey: "k", scope: "project", projectId: "prj_1" }),
    simpleFeedViewStateKey({ layoutKey: "k", scope: "project", projectId: "prj_2" }),
    "projects never share expanded cards",
  );

  const registry = new Map();
  const first = rememberSimpleFeedViewState(registry, "k|project|a", () => ({ expandedKeys: new Set(["T-1"]) }));
  assert.deepEqual([...first.expandedKeys], ["T-1"]);
  // The same view gets the same objects back: expanded cards survive a repaint.
  const again = rememberSimpleFeedViewState(registry, "k|project|a", () => ({ expandedKeys: new Set() }));
  assert.equal(again, first);
  assert.deepEqual([...again.expandedKeys], ["T-1"]);
  // A small bound keeps long sessions from pinning every project's feed forever.
  for (let i = 0; i < 12; i += 1) rememberSimpleFeedViewState(registry, `k|project|p${i}`, () => ({}), { limit: 4 });
  assert.equal(registry.size, 4);
  assert.ok(!registry.has("k|project|a"), "the least recently used view is dropped");
  assert.ok(registry.has("k|project|p11"));
  // Touching a view keeps it (and its expanded cards) alive.
  rememberSimpleFeedViewState(registry, "k|project|p8");
  for (let i = 12; i < 15; i += 1) rememberSimpleFeedViewState(registry, `k|project|p${i}`, () => ({}), { limit: 4 });
  assert.ok(registry.has("k|project|p8"));
  assert.ok(!registry.has("k|project|p9"));
});

test("the feed remembers the card at the top, not its pixel offset", () => {
  const rows = [
    { key: "T-1", top: -320, height: 200 },   // scrolled past
    { key: "T-2", top: -40, height: 180 },    // straddles the top edge
    { key: "T-3", top: 150, height: 120 },
  ];
  const anchor = captureFeedAnchor(rows, { boxTop: 0 });
  assert.deepEqual(anchor, { key: "T-2", offset: -40 });

  // A row appears above (a new Needs you card) and the rest shifts down by 90px:
  // the same card is 90px lower, so the scroller moves by the same 90px.
  assert.equal(feedAnchorDelta(anchor, { top: 50 }, { boxTop: 0 }), 90);
  assert.equal(restoreFeedScrollTop({ anchor, rect: { top: 50 }, boxTop: 0, currentTop: 700, fallbackTop: 700 }), 790);
  // Nothing moved: no scroll write at all.
  assert.equal(feedAnchorDelta(anchor, { top: -40 }, { boxTop: 0 }), 0);
  assert.equal(restoreFeedScrollTop({ anchor, rect: { top: -40 }, boxTop: 0, currentTop: 700 }), 700);
  // In a docked scroller the box top is subtracted the same way on both sides.
  assert.equal(feedAnchorDelta(anchor, { top: 120 }, { boxTop: 60 }), 100);
  // When the sticky feed header covers the top 158px of the viewport, cards completely
  // above boxTop=158 are skipped so the anchor remembers the first visible card below it.
  const stickyRows = [
    { key: "T-hidden", top: 20, height: 130 },  // bottom=150 <= 159 (covered by sticky header)
    { key: "T-lead", top: 164, height: 180 },   // first visible card below sticky header
    { key: "T-next", top: 356, height: 140 },
  ];
  const stickyAnchor = captureFeedAnchor(stickyRows, { boxTop: 158 });
  assert.deepEqual(stickyAnchor, { key: "T-lead", offset: 6 });
  // After repaint shifts T-lead down by 70px, restoreFeedScrollTop puts it back at 164 (6px below sticky head).
  assert.equal(
    restoreFeedScrollTop({ anchor: stickyAnchor, rect: { top: 234 }, boxTop: 158, currentTop: 500, fallbackTop: 500 }),
    570,
  );
});

test("a feed with no visible card or a vanished anchor falls back safely", () => {
  assert.equal(captureFeedAnchor([]), null);
  assert.equal(captureFeedAnchor(null), null);
  assert.equal(captureFeedAnchor([{ key: "T-1", top: -200, height: 100 }]), null, "every row is scrolled past");
  assert.equal(captureFeedAnchor([{ key: "", top: 10, height: 20 }, { key: "T-2", top: 40, height: 0 }]), null);
  assert.deepEqual(captureFeedAnchor([{ key: "T-9", top: 12.5, height: 10 }]), { key: "T-9", offset: 12.5 });
  // The remembered card left the list (filter change, done): keep the old top.
  const anchor = captureFeedAnchor([{ key: "gone", top: 30, height: 100 }]);
  assert.equal(feedAnchorDelta(anchor, null), null);
  assert.equal(restoreFeedScrollTop({ anchor, rect: null, currentTop: 400, fallbackTop: 400 }), 400);
  assert.equal(restoreFeedScrollTop({ anchor: null, rect: null, currentTop: 400, fallbackTop: null }), null);
  assert.equal(restoreFeedScrollTop(), null);
});

test("parseBoardFeed parses setup confirmation items into all/hot/approval channels with unread counts", () => {
  const board = {
    projects: [{
      id: "prj_setup",
      name: "Setup Project",
      groups: {
        review: [{
          key: "setup:prj_setup:project:abc123",
          keys: ["setup:prj_setup:project:abc123"],
          kind: "setup",
          target_kind: "setup",
          review_kind: "approval",
          layers: ["project", "user"],
          states: ["draft", "stale"],
          resources: ["Repo", "Tasks"],
          change_count: 2,
          title: "Confirm project & personal setup",
          summary: "+Repo, Tasks",
          excerpt: "+Repo, Tasks",
          by: "agent:codex",
          since: "2026-12-05T12:00:00Z",
          new: true,
        }],
      },
    }],
  };
  const items = parseBoardFeed(board, { currentProjectId: "prj_other" });
  assert.equal(items.length, 1);
  const s = items[0];
  assert.equal(s.kind, "approval");
  assert.equal(s.targetKind, "setup");
  assert.deepEqual(s.setupLayers, ["project", "user"]);
  assert.deepEqual(s.setupStates, ["draft", "stale"]);
  assert.deepEqual(s.setupResources, ["Repo", "Tasks"]);
  assert.equal(s.setupChangeCount, 2);
  assert.equal(s.unread, true);
  assert.equal(s.projectId, "prj_setup");
  assert.equal(s.projectName, "Setup Project");

  const unread = channelUnreadCounts(items);
  assert.equal(unread.all, 1);
  assert.equal(unread.hot, 1);
  assert.equal(unread.approval, 1);
  assert.equal(unread.acceptance, 0);
  assert.equal(unread.comment, 0);

  assert.equal(filterFeedItems(items, { channel: "all" }).length, 1);
  assert.equal(filterFeedItems(items, { channel: "approval" }).length, 1);
});

test("parseProjectFallbackFeed includes setup confirmation for valid draft/stale/proposed and skips invalid or host-only user drafts", () => {
  const withDraft = parseProjectFallbackFeed({
    project: { id: "prj_local", name: "Local Study" },
    setupState: {
      layers: {
        project: {
          state: "draft",
          valid: true,
          can_confirm: true,
          digest: "p1",
          updated_at: "2026-12-05T12:00:00Z",
          updated_by: "agent:claude",
          changes: { baseline: "confirmed", resources: [{ name: "Main Repo", change: "added" }] },
        },
        user: {
          state: "draft",
          valid: true,
          can_confirm: true,
          digest: "u1",
          changes: { baseline: "none" },
        },
      },
      mine: { profile: { resources: [], policies: {}, notes: "", unknowns: [] } },
    },
  });
  assert.equal(withDraft.length, 1);
  assert.equal(withDraft[0].targetKind, "setup");
  assert.equal(withDraft[0].kind, "approval");
  assert.deepEqual(withDraft[0].setupLayers, ["project"], "empty host-only user draft is omitted");
  assert.equal(withDraft[0].setupChangeCount, 1);

  const invalidOnly = parseProjectFallbackFeed({
    project: { id: "prj_local", name: "Local Study" },
    setupState: {
      layers: {
        project: { state: "draft", valid: false, can_confirm: true, digest: "bad" },
        user: { state: "confirmed", valid: true, can_confirm: true, digest: "ok" },
      },
    },
  });
  assert.equal(invalidOnly.length, 0);
});

test("T-0338 needsKeysForFeedItem emits protocol-prefixed keys (u:/a:/c:/rg:) and excludes non-Needs-you items", async () => {
  const { readFileSync } = await import("node:fs");
  const { fileURLToPath } = await import("node:url");
  const { cardKeys } = await import("../../ark_studio/web/js/needs-model.js");

  // Standard unit cards (decision / approval / acceptance) always get u:<uid>.
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "decision", targetKind: "unit", unitUid: "D-0196" }, { cardKeysFn: cardKeys }),
    ["u:D-0196"],
  );
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "acceptance", targetKind: "unit", unitUid: "F-0032" }, { cardKeysFn: cardKeys }),
    ["u:F-0032"],
  );

  // Review groups get rg:RG-<n> + member u:<uid>, including fallback when rawItem is absent.
  assert.deepEqual(
    needsKeysForFeedItem(
      { kind: "acceptance", targetKind: "review_group", reviewGroupId: "RG-31", members: [{ uid: "T-0330" }, { uid: "T-0332" }] },
      { cardKeysFn: cardKeys },
    ),
    ["rg:RG-31", "u:T-0330", "u:T-0332"],
  );
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "acceptance", targetKind: "review_group", reviewGroupId: "RG-31", members: [] }),
    ["rg:RG-31"],
  );

  // Assigned cards get a:<uid>.
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "assigned", targetKind: "unit", unitUid: "T-0308" }),
    ["a:T-0308"],
  );
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "assigned", targetKind: "unit", unitUid: "T-0308", assignedKey: "a:T-0308" }),
    ["a:T-0308"],
  );

  // Comment cards get c:<id> (normalizing bare numeric replyKey/replyId).
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "comment", targetKind: "comment", replyKey: "c:614" }),
    ["c:614"],
  );
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "comment", targetKind: "comment", replyKey: "614" }),
    ["c:614"],
  );
  assert.deepEqual(
    needsKeysForFeedItem({ kind: "comment", targetKind: "comment", replyId: 615 }),
    ["c:615"],
  );

  // Non-Needs-you cards (setup, session, preview_only) return [] so no invalid keys are sent.
  assert.deepEqual(needsKeysForFeedItem({ kind: "approval", targetKind: "setup", uid: "setup:prj_1" }), []);
  assert.deepEqual(needsKeysForFeedItem({ kind: "session", targetKind: "session", sessionId: "s_1" }), []);
  assert.deepEqual(needsKeysForFeedItem({ kind: "decision", targetKind: "preview_only", unitUid: "D-1" }), []);

  // Key validator matches server store.ValidNeedsKey grammar.
  assert.equal(isValidNeedsKey("u:D-0196"), true);
  assert.equal(isValidNeedsKey("a:T-0308"), true);
  assert.equal(isValidNeedsKey("c:614"), true);
  assert.equal(isValidNeedsKey("m:615"), true);
  assert.equal(isValidNeedsKey("am:12"), true);
  assert.equal(isValidNeedsKey("rgm:42"), true);
  assert.equal(isValidNeedsKey("rg:RG-31"), true);
  assert.equal(isValidNeedsKey("D-0196"), false);
  assert.equal(isValidNeedsKey("RG-31"), false);
  assert.equal(isValidNeedsKey("setup:prj_1"), false);

  // T-0366: review group @-mention in reply group preserves reviewGroupId and rgm: seen key.
  const rgMentionFeed = parseBoardFeed({
    projects: [{
      id: "prj_1",
      name: "Demo",
      groups: {
        reply: [{
          key: "rgm:42",
          kind: "mention",
          id: 42,
          uid: "RG-31",
          type: "review_group",
          title: "Release bundle",
          author: "alice",
          author_name: "Alice",
          body: "@bob please inspect RG-31",
          at: "2026-12-06T12:00:00Z",
          new: true,
        }],
      },
    }],
  });
  assert.equal(rgMentionFeed.length, 1);
  assert.equal(rgMentionFeed[0].kind, "comment");
  assert.equal(rgMentionFeed[0].targetKind, "comment");
  assert.equal(rgMentionFeed[0].reviewGroupId, "RG-31");
  assert.equal(rgMentionFeed[0].unitUid, "");
  assert.deepEqual(needsKeysForFeedItem(rgMentionFeed[0]), ["rgm:42"]);

  // Regression guard: simple-home.js never passes bare [item.unitUid] to markOpened / markNeedsSeen.
  const src = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url)), "utf8");
  assert.doesNotMatch(src, /markOpened\(\s*ctx\s*,\s*\[\s*item\.unitUid\s*\]\s*\)/);
  assert.doesNotMatch(src, /markNeedsSeen\(\s*\{\s*items:\s*\[\s*item\.unitUid\s*\]/);
});

test("T-0346: feed preserves full media_count for non-visual attachments (APKs) and numeric total comments", async () => {
  // Reproduces F-0039: 5 APK files (own_media=0, media_count=5, 1 review anchor) + 8 resolved comments (comments=8, comments_open=0).
  const board = {
    projects: [
      {
        id: "prj_dev",
        name: "ARK_Develop",
        groups: {
          review: [
            {
              uid: "F-0039",
              title: "Android 2.2.0-preview (41) APK",
              kind: "review",
              status: "review",
              media_count: 5,
              comments: 8,
              new: true,
            },
          ],
        },
      },
    ],
  };
  const needsLookup = new Map([
    [
      "prj_dev\nF-0039",
      {
        uid: "F-0039",
        media: [],
        own_media: 0,
        media_count: 5,
        comments: 8,
        comments_open: 0,
        review_anchors: [
          {
            media_item: { id: 901, kind: "file", url: "assets/files/app-41.apk", caption: "APK 41" },
          },
        ],
      },
    ],
  ]);

  const [item] = parseBoardFeed(board, { currentProjectId: "prj_dev", needsLookup });
  assert.equal(item.uid, "F-0039");
  assert.equal(item.media.length, 1);
  assert.equal(item.mediaCount, 5);
  assert.equal(itemMediaCount(item), 5);
  assert.equal(item.commentCount, 8);

  // Also works when /api/me/board card omitted counts and only needsLookup carries media_count + numeric comments.
  const minimalBoard = {
    projects: [
      {
        id: "prj_dev",
        name: "ARK_Develop",
        groups: {
          review: [{ uid: "F-0039", title: "APK delivery", kind: "review", status: "review" }],
        },
      },
    ],
  };
  const [hydrated] = parseBoardFeed(minimalBoard, { currentProjectId: "prj_dev", needsLookup });
  assert.equal(hydrated.mediaCount, 5);
  assert.equal(itemMediaCount(hydrated), 5);
  assert.equal(hydrated.commentCount, 8);

  // Also works in project fallback feed and preserves counts across dedup merges.
  const fallback = parseProjectFallbackFeed({
    project: { id: "prj_dev", name: "ARK_Develop" },
    needsYou: [
      {
        uid: "F-0039",
        kind: "review",
        title: "APK delivery",
        media: [],
        own_media: 0,
        media_count: 5,
        comments: 8,
        comments_open: 0,
      },
    ],
    needsAssigned: [{ uid: "F-0039", title: "APK delivery", status: "review" }],
  });
  assert.equal(fallback.length, 1);
  assert.equal(fallback[0].mediaCount, 5);
  assert.equal(fallback[0].commentCount, 8);

  // Review group aggregates member media_count across members.
  const rgBoard = {
    projects: [
      {
        id: "prj_dev",
        name: "ARK_Develop",
        groups: {
          review: [{ uid: "RG-99", kind: "review_group", title: "Batch delivery", media_count: 4, comments: 3 }],
        },
      },
    ],
  };
  const rgNeeds = new Map([
    [
      "prj_dev\nRG-99",
      {
        id: "RG-99",
        uid: "RG-99",
        kind: "review_group",
        members: [
          { uid: "F-1", title: "A", media: [], own_media: 0, media_count: 2 },
          { uid: "F-2", title: "B", media: [], own_media: 0, media_count: 3 },
        ],
        comments: [{ id: 1 }, { id: 2 }, { id: 3 }],
      },
    ],
  ]);
  const [rg] = parseBoardFeed(rgBoard, { currentProjectId: "prj_dev", needsLookup: rgNeeds });
  assert.equal(rg.mediaCount, 5);
  assert.equal(rg.commentCount, 3);

  // Regression guard on simple-home.js card badge sync & cross-project scoping.
  const { readFileSync } = await import("node:fs");
  const { fileURLToPath } = await import("node:url");
  const src = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url)), "utf8");
  assert.match(src, /const mediaCnt = itemMediaCount\(item\);/);
  assert.match(src, /syncItemFromFullUnit\(item,\s*unit\)/);
  assert.match(src, /syncItemFromFullUnit\(item,\s*cached\)/);
  assert.match(src, /if\s*\(loadedUnit\)\s*\{[\s\S]{0,300}updateCardAttachButton\(item,/);
  assert.match(src, /const matchingCardsFor = \(item\) =>/);
});

test("T-0349: unreadItemsInChannel matches channel & comment sub-tab unread items under active filters", async () => {
  const board = {
    projects: [
      {
        id: "prj_a",
        name: "ARK_Develop",
        groups: {
          review: [
            { uid: "T-1", title: "Unread acceptance", status: "review", new: true },
            { uid: "T-2", title: "Read acceptance", status: "review", new: false },
          ],
          reply: [
            { id: 201, key: "c:201", uid: "T-1", title: "Reply 1", kind: "reply", body: "hi", new: true },
            { id: 202, key: "m:202", uid: "T-2", title: "Mention 1", kind: "mention", body: "@me", new: true },
          ],
          session: [
            { id: "s_w1", title: "Wait 1", state: "waiting", questions: ["ok?"], new: true },
          ],
        },
      },
      {
        id: "prj_b",
        name: "OtherProj",
        groups: {
          reply: [
            { id: 301, key: "c:301", uid: "T-9", title: "Reply B", kind: "reply", body: "hey", new: true },
          ],
        },
      },
    ],
  };
  const items = parseBoardFeed(board, { currentProjectId: "prj_a" });

  // Channel "all" only includes non-comment unread items
  assert.deepEqual(unreadItemsInChannel(items, { channel: "all" }).map((x) => x.uid), ["T-1"]);
  // Channel "acceptance" only includes unread acceptance items
  assert.deepEqual(unreadItemsInChannel(items, { channel: "acceptance" }).map((x) => x.uid), ["T-1"]);
  // Channel "comment" + sub "all" includes reply + mention + waiting across projects
  assert.equal(unreadItemsInChannel(items, { channel: "comment", commentSub: "all" }).length, 4);
  // Comment sub-tab "reply" filters only replies; projectIds scopes to prj_a
  assert.equal(unreadItemsInChannel(items, { channel: "comment", commentSub: "reply" }).length, 2);
  assert.equal(unreadItemsInChannel(items, { channel: "comment", commentSub: "reply", projectIds: new Set(["prj_a"]) }).length, 1);
  assert.equal(unreadItemsInChannel(items, { channel: "comment", commentSub: "mention" }).length, 1);
  assert.equal(unreadItemsInChannel(items, { channel: "comment", commentSub: "waiting" }).length, 1);

  // Regression guard on simple-home.js context menu wiring + EN/ZH i18n parity
  const { readFileSync } = await import("node:fs");
  const { fileURLToPath } = await import("node:url");
  const src = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url)), "utf8");
  assert.match(src, /oncontextmenu:\s*\(e\)\s*=>\s*openChannelContextMenu\(e,\s*ch,\s*"all"\)/);
  assert.match(src, /oncontextmenu:\s*\(e\)\s*=>\s*openChannelContextMenu\(e,\s*"comment",\s*sub\)/);
  assert.match(src, /id:\s*"mark-channel-all-read"/);

  const [{ EN }, { ZH }] = await Promise.all([
    import("../../ark_studio/web/js/i18n-en.js"),
    import("../../ark_studio/web/js/i18n-zh.js"),
  ]);
  const enKeys = new Set(Object.keys(EN));
  const zhKeys = new Set(Object.keys(ZH));
  assert.deepEqual([...enKeys].filter((k) => !zhKeys.has(k)), []);
  assert.deepEqual([...zhKeys].filter((k) => !enKeys.has(k)), []);
  for (const k of ["simple_feed.mark_all_read", "simple_feed.mark_all_read_n", "simple_feed.marked_all_read_n", "simple_feed.nothing_unread"]) {
    assert.ok(EN[k] && ZH[k], `missing i18n key ${k}`);
  }
});

test("T-0347: fromBoardItem(..., 'unit') parses plain all-nodes records with full metadata and no NeedsYou keys", () => {
  const unit = {
    uid: "X-0341",
    type: "experiment",
    title: "Ablation on sparse attention",
    status: "done",
    body: "## Result\n- Improved throughput by 18% with `flash-v3`.",
    tags: ["branch:eval/perf", "ablation", "marker:star-yellow"],
    assignee: "alice",
    author: "agent:codex",
    updated_at: "2026-12-05T10:30:00Z",
    comment_count: 3,
    importance: "P1",
    blocked: false,
    overdue: false,
    media: [{ id: 501, kind: "image", is_image: true, raw_url: "/api/media/501/raw", caption: "Curve" }],
  };
  const item = fromBoardItem({ id: "prj_alpha", name: "Alpha" }, unit, "unit", { currentProjectId: "prj_other" });
  assert.equal(item.kind, "node");
  assert.equal(item.targetKind, "unit");
  assert.equal(item.unitUid, "X-0341");
  assert.equal(item.unitType, "experiment");
  assert.equal(item.status, "done");
  assert.deepEqual(item.branches, ["eval/perf"]);
  assert.deepEqual(item.tags, ["branch:eval/perf", "ablation", "marker:star-yellow"]);
  assert.equal(item.assignee, "alice");
  assert.equal(item.authorLabel, "agent:codex");
  assert.equal(item.updatedAt, "2026-12-05T10:30:00Z");
  assert.ok(item.excerpt.includes("Improved throughput"));
  assert.equal(item.commentCount, 3);
  assert.equal(item.importance, "P1");
  assert.equal(item.media.length, 1);
  assert.equal(item.media[0].raw_url, "/api/media/501/raw?ark_project=prj_alpha");
  // Plain nodes never emit Needs-you seen keys and stay out of browsing channels.
  assert.deepEqual(needsKeysForFeedItem(item), []);
  assert.equal(filterFeedItems([item], { channel: "all" }).length, 0);
});

test("T-0347: mergeFeedWithAllNodes preserves actionable feed cards over plain node duplicates and appends unique nodes", () => {
  const actionableReview = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0347", title: "All-nodes search", status: "review", review_kind: "acceptance", new: true },
    "review",
    { currentProjectId: "prj_a" },
  );
  const actionableComment = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { id: 900, key: "c:900", uid: "T-0340", title: "Earlier task", kind: "reply", body: "Looks good", new: true },
    "reply",
    { currentProjectId: "prj_a" },
  );
  const dupNodeReview = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0347", title: "All-nodes search (plain)", status: "review", type: "task" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const dupNodeComment = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0340", title: "Earlier task (plain)", status: "open", type: "task" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const otherProjSameUid = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    { uid: "T-0347", title: "Beta task 347", status: "done", type: "task" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const extraDoneNode = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "X-0100", title: "Completed experiment", status: "done", type: "experiment" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const extraDoneNodeDup = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "X-0100", title: "Completed experiment dup", status: "done", type: "experiment" },
    "unit",
    { currentProjectId: "prj_a" },
  );

  const merged = mergeFeedWithAllNodes(
    [actionableReview, actionableComment],
    [dupNodeReview, dupNodeComment, otherProjSameUid, extraDoneNode, extraDoneNodeDup],
  );
  assert.equal(merged.length, 4);
  const prjA347 = merged.find((x) => x.projectId === "prj_a" && x.unitUid === "T-0347");
  assert.equal(prjA347.kind, "acceptance", "actionable review card must win over plain node duplicate");
  const prjA340 = merged.find((x) => x.projectId === "prj_a" && x.unitUid === "T-0340");
  assert.equal(prjA340.kind, "comment", "actionable comment card must win over plain node duplicate");
  assert.ok(merged.some((x) => x.projectId === "prj_b" && x.unitUid === "T-0347"), "same UID in another project is kept");
  assert.ok(merged.some((x) => x.projectId === "prj_a" && x.unitUid === "X-0100" && x.kind === "node"), "unique extra node appended once");
});

test("T-0347: filterSearchAllNodes ignores channel/branch/assignee filters and ranks by composite relevance + activity", () => {
  const now = Date.parse("2026-12-06T04:00:00Z");
  const uidExact = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0341", type: "task", title: "Misc cleanup", status: "done", updated_at: "2026-11-01T00:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const uidSubstring = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-3410", type: "task", title: "Hot unrelated", status: "review", importance: "P0", comment_count: 10, updated_at: "2026-12-06T03:55:00Z" },
    "review",
    { currentProjectId: "prj_a" },
  );
  const titleMatchHot = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "D-0050", type: "decision", title: "Experiment runner selection", status: "open", importance: "P0", new: true, comment_count: 6, updated_at: "2026-12-06T03:50:00Z" },
    "decision",
    { currentProjectId: "prj_a" },
  );
  const titleMatchCold = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0051", type: "task", title: "Experiment runner selection", status: "done", updated_at: "2026-10-01T00:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const typeAndTagHit = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    { uid: "X-0090", type: "experiment", title: "Latency sweep", status: "done", tags: ["branch:search", "ablation"], body: "Measured p95", updated_at: "2026-12-05T12:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const bodyOnlyHit = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "N-0012", type: "note", title: "Weekly memo", status: "done", body: "Briefly discussed experiment setup", updated_at: "2026-12-06T03:59:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );

  // Numeric UID exact match beats substring UID match.
  const byNum = filterSearchAllNodes([uidSubstring, uidExact], { query: "341", nowMs: now });
  assert.equal(byNum[0].unitUid, "T-0341");

  // Full UID exact match beats everything.
  const byUid = filterSearchAllNodes([uidSubstring, uidExact], { query: "T-0341", nowMs: now });
  assert.equal(byUid[0].unitUid, "T-0341");

  // Title match > type/tag match > body hit; equal title match breaks ties by P0/unread/comments/recency.
  const byExp = filterSearchAllNodes(
    [bodyOnlyHit, titleMatchCold, typeAndTagHit, titleMatchHot],
    { query: "experiment", nowMs: now },
  );
  assert.deepEqual(byExp.map((x) => x.unitUid), ["D-0050", "T-0051", "X-0090", "N-0012"]);

  // Tag / branch search finds plain nodes across projects when projectIds is null (MyBoard).
  const byTag = filterSearchAllNodes([uidExact, typeAndTagHit], { query: "branch:search", nowMs: now });
  assert.deepEqual(byTag.map((x) => x.unitUid), ["X-0090"]);

  // Project-scoped Home respects explicit projectIds while still returning plain nodes.
  const scoped = filterSearchAllNodes([titleMatchCold, typeAndTagHit], {
    projectIds: new Set(["prj_a"]),
    query: "experiment",
    nowMs: now,
  });
  assert.deepEqual(scoped.map((x) => x.unitUid), ["T-0051"]);
});

test("T-0347: AI search markdown normalization, safe clamping, and toggle persistence (default false)", () => {
  // Wikilinks & unit: links convert cleanly into Web richText unit links.
  assert.equal(
    normalizeAiSearchMarkdown("See [[T-0273]] and [[prj_abc123/C-0059]] and [[legacy/D-0010]] and [ref](unit:T-0347)."),
    "See [T-0273](T-0273) and [C-0059](prj_abc123/C-0059) and [D-0010](D-0010) and [ref](T-0347).",
  );
  assert.equal(normalizeAiSearchMarkdown(""), "");

  // Short markdown is unchanged.
  assert.equal(clampAiMarkdown("Short **bold** answer.", 360), "Short **bold** answer.");
  // Long markdown clamps cleanly and closes unclosed ** and inline backticks.
  const unclosedBold = `${"a".repeat(80)} **unclosed bold phrase ${"b".repeat(120)}`;
  const clampedBold = clampAiMarkdown(unclosedBold, 105);
  assert.ok(clampedBold.endsWith("**…"), `expected closed bold marker, got: ${clampedBold}`);
  const unclosedCode = `${"x".repeat(60)} \`inline code token with spaces ${"y ".repeat(60)}`;
  const clampedCode = clampAiMarkdown(unclosedCode, 105);
  assert.ok(clampedCode.endsWith("`…"), `expected closed inline backtick, got: ${clampedCode}`);
  const unclosedFence = `Intro line\n\`\`\`js\nconst a = 1;\n${"console.log(a);\n".repeat(30)}\`\`\``;
  const clampedFence = clampAiMarkdown(unclosedFence, 100);
  assert.equal((clampedFence.match(/```/g) || []).length % 2, 0, "clamped code fence must stay balanced");

  // AI search toggle defaults to false and persists under ark.simpleFeed.aiSearch.v1.
  const store = new Map();
  const storage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v) };
  assert.equal(AI_SEARCH_STORAGE_KEY, "ark.simpleFeed.aiSearch.v1");
  assert.equal(loadAiSearchEnabled(storage), false);
  assert.equal(saveAiSearchEnabled(true, storage), true);
  assert.equal(store.get(AI_SEARCH_STORAGE_KEY), "1");
  assert.equal(loadAiSearchEnabled(storage), true);
  assert.equal(saveAiSearchEnabled(false, storage), false);
  assert.equal(loadAiSearchEnabled(storage), false);
});

test("T-0347: EN/ZH i18n parity and static regression guards for api.js, simple-home.js, and app.css", async () => {
  const { readFileSync } = await import("node:fs");
  const { fileURLToPath } = await import("node:url");
  const { EN } = await import("../../ark_studio/web/js/i18n-en.js");
  const { ZH } = await import("../../ark_studio/web/js/i18n-zh.js");

  const enKeys = Object.keys(EN).sort();
  const zhKeys = Object.keys(ZH).sort();
  assert.deepEqual(enKeys.filter((k) => !(k in ZH)), [], "Keys missing in i18n-zh.js");
  assert.deepEqual(zhKeys.filter((k) => !(k in EN)), [], "Keys missing in i18n-en.js");
  for (const key of [
    "simple_feed.kind.node",
    "simple_feed.search.all_nodes_banner",
    "simple_feed.search.all_nodes_loading",
    "simple_feed.search.all_nodes_loading_partial",
    "simple_feed.search.empty_title",
    "simple_feed.search.empty_hint",
    "simple_feed.search.ai_label",
    "simple_feed.search.ai_toggle_aria",
    "simple_feed.search.ai_toggle_hint",
    "simple_feed.search.ai_header",
    "simple_feed.search.ai_thinking",
    "simple_feed.search.ai_stop",
    "simple_feed.search.ai_retry",
    "simple_feed.search.ai_stopped",
    "simple_feed.search.ai_error",
    "simple_feed.search.ai_expand",
    "simple_feed.search.ai_collapse",
    "simple_feed.search.ai_followup",
  ]) {
    assert.ok(EN[key] && ZH[key], `Missing EN/ZH translation for ${key}`);
  }

  const apiSrc = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/api.js", import.meta.url)), "utf8");
  assert.match(apiSrc, /units:\s*\(params\s*=\s*\{\},\s*options\s*=\s*\{\}\)\s*=>\s*call\(`\/api\/units\$\{qs\(params\)\}`/, "projectApi exposes units()");
  assert.match(apiSrc, /chatStream:\s*\(message,\s*onEvent,\s*extra\s*=\s*\{\},\s*options\s*=\s*\{\}\)\s*=>\s*chatStreamRequest/);
  assert.match(apiSrc, /signal\?\.addEventListener\?\.\("abort"/, "chatStream cancels reader on AbortSignal");

  const homeSrc = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url)), "utf8");
  assert.match(homeSrc, /"data-sf-ai-toggle":\s*"1"/);
  assert.match(homeSrc, /role:\s*"switch"/);
  assert.match(homeSrc, /mergeFeedWithAllNodes\(/);
  assert.match(homeSrc, /filterSearchAllNodes\(/);
  assert.match(homeSrc, /api\.chatStream\(/);
  assert.match(homeSrc, /teardownSearch\(\)/);

  const cssSrc = readFileSync(fileURLToPath(new URL("../../ark_studio/web/css/app.css", import.meta.url)), "utf8");
  const cssNoComments = cssSrc.replace(/\/\*[\s\S]*?\*\//g, "");
  assert.doesNotMatch(cssNoComments, /backdrop-filter\s*:\s*[^;}]*blur/i, "app.css must never use backdrop-filter blur");
  // Every new T-0347 CSS rule must use semantic CSS variables (zero bare hex colors).
  const t347Rules = cssSrc
    .split("\n")
    .filter((line) => /^\.(?:sf-ai-|sf-search-banner|sf-search-hl|sf-status-chip|sf-branch-chip|sf-kind-pill\.node)/.test(line.trim()));
  assert.ok(t347Rules.length >= 15, "expected T-0347 CSS rules in app.css");
  for (const line of t347Rules) {
    assert.doesNotMatch(line, /#[0-9a-fA-F]{3,8}\b/, `bare hex color found in T-0347 CSS rule: ${line}`);
  }
});

test("T-0347 review #1: slim=1 remote body hits and S.units search_body survive filterSearchAllNodes & mergeFeedWithAllNodes", () => {
  const now = Date.parse("2026-12-06T05:00:00Z");

  // 1a. S.units search_body is indexed for search without polluting visible excerpt.
  const localUnit = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    {
      uid: "N-0401",
      type: "note",
      title: "Architecture memo",
      status: "open",
      excerpt: "High-level summary only",
      search_body: "Deep paragraph beyond char 240 mentioning kvcache_quantization_v4",
      updated_at: "2026-12-06T04:00:00Z",
    },
    "unit",
    { currentProjectId: "prj_a" },
  );
  assert.equal(localUnit.searchBody, "Deep paragraph beyond char 240 mentioning kvcache_quantization_v4");
  assert.ok(!localUnit.excerpt.includes("kvcache_quantization_v4"), "search_body must not pollute visible excerpt");
  assert.ok(searchMatchScore(localUnit, "kvcache_quantization_v4") > 0, "searchMatchScore must search searchBody");
  assert.deepEqual(
    filterSearchAllNodes([localUnit], { query: "kvcache_quantization_v4", nowMs: now }).map((x) => x.unitUid),
    ["N-0401"],
  );

  // 1b. Remote slim=1 server body hit (beyond excerpt) gets floor relevance 120 and ranks below title/UID/excerpt hits.
  const titleHit = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0500", type: "task", title: "Quantum_needle pipeline", status: "done", updated_at: "2026-11-01T00:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const remoteBodyHot = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    { uid: "T-0501", type: "task", title: "Unrelated title", excerpt: "Short intro", status: "open", importance: "P0", comment_count: 5, updated_at: "2026-12-06T04:55:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  remoteBodyHot.remoteMatchedQuery = "quantum_needle";
  remoteBodyHot.serverMatch = true;

  const remoteBodyCold = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    { uid: "T-0502", type: "task", title: "Another unrelated title", excerpt: "Short intro", status: "done", updated_at: "2026-10-01T00:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  remoteBodyCold.remoteMatchedQuery = "quantum_needle";
  remoteBodyCold.serverMatch = true;

  const serverMatchOnly = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    { uid: "T-0503", type: "task", title: "Server-only flag", status: "done", updated_at: "2026-09-01T00:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  serverMatchOnly.serverMatch = true;

  assert.equal(searchMatchScore(remoteBodyHot, "quantum_needle"), 0);
  assert.ok(searchRankScore(remoteBodyHot, "QUANTUM_NEEDLE", now) >= 120, "case-insensitive remoteMatchedQuery floor");
  assert.equal(searchRankScore(remoteBodyHot, "different_query", now), 0, "mismatched remoteMatchedQuery must not match");
  assert.ok(searchRankScore(serverMatchOnly, "quantum_needle", now) >= 120, "serverMatch=true fallback floor");
  assert.ok(
    searchRankScore(titleHit, "quantum_needle", now) > searchRankScore(remoteBodyHot, "quantum_needle", now),
    "title hit must outrank server-matched remote body floor",
  );
  const ranked = filterSearchAllNodes([remoteBodyCold, remoteBodyHot, titleHit], {
    query: "quantum_needle",
    nowMs: now,
  });
  assert.deepEqual(ranked.map((x) => x.unitUid), ["T-0500", "T-0501", "T-0502"]);

  // 1c. mergeFeedWithAllNodes carries over remoteMatchedQuery / serverMatch / searchBody onto winning feedItem without mutating original.
  const actionable = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0600", title: "Actionable review card", status: "review", review_kind: "acceptance", new: true },
    "review",
    { currentProjectId: "prj_a" },
  );
  const extraRemote = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0600", title: "Actionable review card", status: "review", type: "task", search_body: "Hidden deep_token_xyz" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  extraRemote.remoteMatchedQuery = "deep_token_xyz";
  extraRemote.serverMatch = true;

  const merged = mergeFeedWithAllNodes([actionable], [extraRemote]);
  assert.equal(merged.length, 1);
  assert.equal(merged[0].kind, "acceptance");
  assert.equal(merged[0].searchBody, "Hidden deep_token_xyz");
  assert.equal(merged[0].remoteMatchedQuery, "deep_token_xyz");
  assert.equal(merged[0].serverMatch, true);
  assert.equal(actionable.remoteMatchedQuery, undefined, "original feedItem must not be mutated");
  assert.deepEqual(
    filterSearchAllNodes(merged, { query: "deep_token_xyz", nowMs: now }).map((x) => x.unitUid),
    ["T-0600"],
  );
});

test("T-0347 review #4: clampAiMarkdown keeps fences valid with 2 ** 8, ignores inline-code **, and never splits UTF-16 surrogates", () => {
  // Cut inside a fenced code block containing `2 ** 8` must end with a valid ``` fence (NOT ```**).
  const fenceWithPower = `Intro summary line\n\`\`\`python\nx = 2 ** 8\n${"print(x)\n".repeat(30)}\`\`\``;
  const clampedInFence = clampAiMarkdown(fenceWithPower, 80);
  assert.ok(!clampedInFence.includes("```**"), `fence closing must not be corrupted: ${clampedInFence}`);
  assert.ok(clampedInFence.endsWith("\n```\n…"), `expected clean fence close + ellipsis, got: ${clampedInFence}`);
  assert.equal((clampedInFence.match(/```/g) || []).length % 2, 0);

  // Closed code fence containing `2 ** 8` or single backtick before the cut must not trigger bogus ** or ` closure.
  const closedFenceThenProse = `\`\`\`py\nx = 2 ** 8\ns = "\`"\n\`\`\`\nPlain prose continues ${"word ".repeat(40)}`;
  const clampedAfterFence = clampAiMarkdown(closedFenceThenProse, 95);
  assert.ok(!clampedAfterFence.endsWith("**…"), `must not append ** for fenced 2 ** 8: ${clampedAfterFence}`);
  assert.ok(!clampedAfterFence.endsWith("`…"), `must not append backtick for fenced backtick: ${clampedAfterFence}`);

  // Inline code span containing `2 ** 8` must not trigger bogus ** closure.
  const inlinePower = `Compute \`2 ** 8\` quickly and then continue with plain prose ${"detail ".repeat(40)}`;
  const clampedInline = clampAiMarkdown(inlinePower, 90);
  assert.ok(!clampedInline.endsWith("**…"), `must not append ** for inline-code 2 ** 8: ${clampedInline}`);

  // UTF-16 surrogate pairs (e.g. emoji) must never be split at any cut boundary.
  const emojis = "🚀".repeat(20); // 40 UTF-16 code units
  for (const maxChars of [1, 2, 3, 7, 15, 16, 21, 39]) {
    const out = clampAiMarkdown(emojis, maxChars);
    for (let i = 0; i < out.length; i += 1) {
      const code = out.charCodeAt(i);
      if (code >= 0xd800 && code <= 0xdbff) {
        const next = out.charCodeAt(i + 1);
        assert.ok(next >= 0xdc00 && next <= 0xdfff, `lone high surrogate at idx ${i} for maxChars=${maxChars}`);
        i += 1;
      } else {
        assert.ok(!(code >= 0xdc00 && code <= 0xdfff), `lone low surrogate at idx ${i} for maxChars=${maxChars}`);
      }
    }
  }
});

test("T-0347 review #6: normalizeAiSearchMarkdown uppercases unit: UIDs for UNIT_REF and leaves code spans/fences untouched", async () => {
  const { UNIT_REF } = await import("../../ark_studio/web/js/rich-model.js");

  const input = [
    "Check [task](unit:prj_x/t-0273) and [[prj_x/c-0059]] and [[t-0010]].",
    "Inline code `[[T-0273]]` and `[keep](unit:prj_x/t-0273)` stay literal.",
    "```md",
    "[[T-0273]]",
    "[keep](unit:prj_x/t-0273)",
    "```",
  ].join("\n");

  const expected = [
    "Check [task](prj_x/T-0273) and [C-0059](prj_x/C-0059) and [T-0010](T-0010).",
    "Inline code `[[T-0273]]` and `[keep](unit:prj_x/t-0273)` stay literal.",
    "```md",
    "[[T-0273]]",
    "[keep](unit:prj_x/t-0273)",
    "```",
  ].join("\n");

  assert.equal(normalizeAiSearchMarkdown(input), expected);
  assert.ok(UNIT_REF.test("prj_x/T-0273"), "normalized cross-project ref must match rich-model UNIT_REF");
  assert.ok(UNIT_REF.test("T-0010"), "normalized local ref must match rich-model UNIT_REF");
});

test("T-0347 review #2/#3/#5/#7: static regression guards on simple-home.js lifecycle, cancellation, error cache, and layout switches", async () => {
  const { readFileSync } = await import("node:fs");
  const { fileURLToPath } = await import("node:url");
  const homeSrc = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url)), "utf8");

  // #1: pushUnits tags remoteMatchedQuery and serverMatch = true.
  assert.match(homeSrc, /item\.remoteMatchedQuery\s*=\s*query\s*;/);
  assert.match(homeSrc, /item\.serverMatch\s*=\s*true\s*;/);

  // #2: handleSearchChange aborts and clears via cancelNodeSearch({ clearResults: true }).
  assert.match(
    homeSrc,
    /if\s*\(\s*trimmed\s*!==\s*remoteSearchQuery\s*\)\s*\{\s*cancelNodeSearch\(\s*\{\s*clearResults:\s*true\s*\}\s*\);\s*\}/,
  );

  // #3: clearSimpleFeedViewStates tears down liveFeeds; !page.isConnected triggers teardownSearch().
  assert.match(
    homeSrc,
    /export function clearSimpleFeedViewStates\(\)\s*\{\s*for\s*\(\s*const\s+feed\s+of\s+liveFeeds\s*\)\s*feed\.teardownSticky\?\.\(\)\s*;/,
  );
  const detachTeardownMatches = homeSrc.match(/if\s*\(\s*!page\.isConnected\s*\)\s*\{\s*teardownSearch\(\)\s*;\s*return\s*;\s*\}/g) || [];
  assert.ok(detachTeardownMatches.length >= 2, "both AI stream onEvent and remote node search workers must call teardownSearch() when detached");

  // #5: layout switch to lines always cancels node + AI timers, and switch back checks aiSearchQuery !== trimmed & remoteSearchQuery !== trimmed.
  assert.match(
    homeSrc,
    /if\s*\(\s*layout\s*===\s*"lines"\s*\)\s*\{\s*cancelNodeSearch\(\s*\{\s*clearResults:\s*false\s*\}\s*\);\s*cancelAiSearch\(\s*\{\s*reset:\s*false\s*\}\s*\);\s*\}\s*else\s*if\s*\(\s*trimmed\s*\)\s*\{\s*if\s*\(\s*remoteSearchQuery\s*!==\s*trimmed\s*\)\s*triggerRemoteAllNodesSearch\(trimmed\);\s*if\s*\(\s*aiSearchEnabled\s*&&\s*\(!aiStarted\s*\|\|\s*aiSearchQuery\s*!==\s*trimmed\)\s*\)\s*triggerAiSearch\(trimmed\);\s*\}/,
  );

  // #7: gatherAccessibleProjects resets cachedProjectsPromise = null on error instead of poisoning cachedProjectsList = [].
  assert.match(homeSrc, /\.catch\(\(\)\s*=>\s*\{\s*cachedProjectsPromise\s*=\s*null;\s*return\s*\[\];\s*\}\)/);
  assert.doesNotMatch(homeSrc, /\.catch\(\(\)\s*=>\s*\{\s*cachedProjectsList\s*=\s*\[\];/);
});

test("T-0376: op:<id> needs key validation and owner_notice parsing into comment channel", () => {
  assert.equal(isValidNeedsKey("op:123"), true);
  assert.equal(isValidNeedsKey("op:1000000001"), true);
  assert.equal(isValidNeedsKey("op:"), false);
  assert.equal(isValidNeedsKey("op:abc"), false);
  assert.equal(isValidNeedsKey("op:12a"), false);

  const board = {
    projects: [
      {
        id: "prj_a",
        name: "ARK_Develop",
        groups: {
          reply: [
            {
              id: 42,
              key: "op:42",
              uid: "T-0100",
              title: "Baseline eval",
              kind: "owner_notice",
              action: "accepted",
              author: "ana",
              author_name: "Ana",
              body: "Looks great!",
              at: "2026-12-06T12:00:00Z",
              new: true,
            },
            {
              id: 1000000001,
              key: "op:1000000001",
              uid: "T-0101",
              title: "Silent accept",
              kind: "owner_notice",
              action: "accepted",
              no_comment: true,
              author: "ana",
              author_name: "Ana",
              body: "",
              at: "2026-12-06T12:01:00Z",
              new: true,
            },
            {
              id: 43,
              key: "op:43",
              uid: "T-0102",
              title: "Needs ablation",
              kind: "owner_notice",
              action: "sent_back",
              author: "ana",
              author_name: "Ana",
              body: "Add baseline",
              at: "2026-12-06T12:02:00Z",
              new: true,
            },
            {
              id: 44,
              key: "op:44",
              uid: "D-0010",
              title: "Pick strategy",
              kind: "owner_notice",
              action: "decided",
              author: "ana",
              author_name: "Ana",
              body: "Option A",
              at: "2026-12-06T12:03:00Z",
              new: true,
            },
          ],
        },
      },
    ],
  };

  const items = parseBoardFeed(board, { currentProjectId: "prj_a" });
  assert.equal(items.length, 4);
  const byKey = new Map(items.map((it) => [it.replyKey, it]));

  const accepted = byKey.get("op:42");
  assert.equal(accepted.kind, "comment");
  assert.equal(accepted.replyKind, "owner_notice");
  assert.equal(accepted.noticeAction, "accepted");
  assert.equal(accepted.noticeNoComment, false);
  assert.equal(accepted.replyId, 42);
  assert.equal(commentSubKind(accepted), "reply");
  assert.deepEqual(needsKeysForFeedItem(accepted), ["op:42"]);

  const silent = byKey.get("op:1000000001");
  assert.equal(silent.kind, "comment");
  assert.equal(silent.replyKind, "owner_notice");
  assert.equal(silent.noticeAction, "accepted");
  assert.equal(silent.noticeNoComment, true);
  assert.equal(silent.replyId, null);
  assert.deepEqual(needsKeysForFeedItem(silent), ["op:1000000001"]);

  assert.equal(byKey.get("op:43").noticeAction, "sent_back");
  assert.equal(byKey.get("op:44").noticeAction, "decided");
  assert.equal(channelCounts(items).comment, 4);
});

test("T-0376: EN/ZH i18n parity for cross-owner action notice keys", async () => {
  const [{ ZH: zh }, { EN: en }] = await Promise.all([
    import("../../ark_studio/web/js/i18n-zh.js"),
    import("../../ark_studio/web/js/i18n-en.js"),
  ]);
  const keys = [
    "mb.badge.owner_accepted",
    "mb.badge.owner_sent_back",
    "mb.badge.owner_decided",
    "mb.owner_accepted_by",
    "mb.owner_sent_back_by",
    "mb.owner_decided_by",
    "needs.replies.owner_accepted_verb",
    "needs.replies.owner_sent_back_verb",
    "needs.replies.owner_decided_verb",
  ];
  for (const k of keys) {
    assert.equal(typeof zh[k], "string", `missing zh key ${k}`);
    assert.equal(typeof en[k], "string", `missing en key ${k}`);
    assert.ok(zh[k].trim().length > 0, `empty zh key ${k}`);
    assert.ok(en[k].trim().length > 0, `empty en key ${k}`);
  }
});

test("media attachments default to newest-first across Home strip, modal, inspector, and Go store hydrate", async () => {
  const fs = await import("node:fs");
  const path = await import("node:path");
  const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), "../..");
  const simpleHome = fs.readFileSync(path.join(root, "ark_studio/web/js/views/simple-home.js"), "utf8");
  const inspector = fs.readFileSync(path.join(root, "ark_studio/web/js/inspector.js"), "utf8");
  const hydrate = fs.readFileSync(path.join(root, "ark_studio/server/internal/store/hydrate.go"), "utf8");
  const reviewrounds = fs.readFileSync(path.join(root, "ark_studio/server/internal/store/reviewrounds.go"), "utf8");

  assert.match(simpleHome, /localStorage\.getItem\(MODAL_SORT_STORAGE_KEY\)\s*===\s*"default"\s*\?\s*"default"\s*:\s*"latest"/);
  assert.match(simpleHome, /renderVisualMediaStrip\s*=\s*\(item,\s*mediaList\)\s*=>\s*\{\s*const list = sortMediaAttachments\(/);
  assert.match(inspector, /const orderMediaLatest = /);
  assert.match(hydrate, /FROM unit_media WHERE unit_id IN \(\{marks\}\) ORDER BY created_at DESC, id DESC/);
  assert.match(hydrate, /FROM unit_media WHERE unit_id IN \("\+live\+"\) ORDER BY unit_id, created_at DESC, id DESC/);
  assert.match(reviewrounds, /FROM unit_media WHERE unit_id=\? AND id>\? ORDER BY created_at DESC, id DESC/);
});

test("mediaThumbUrl derives bounded /thumb?w=... URLs for image cards while skipping SVG/WebP/project media", () => {
  assert.equal(
    mediaThumbUrl({ id: 12, isImage: true, thumb_url: "/api/media/12/thumb", raw_url: "/api/media/12/raw" }, { width: 480 }),
    "/api/media/12/thumb?w=480",
  );
  assert.equal(
    mediaThumbUrl({ id: 12, isImage: true, raw_url: "/api/media/12/raw?ark_project=prj_x" }, { width: 320 }),
    "/api/media/12/thumb?ark_project=prj_x&w=320",
  );
  assert.equal(
    mediaThumbUrl({ id: 12, isImage: true, sourceUrl: "diagram.svg", raw_url: "/api/media/12/raw" }, { width: 480 }),
    "",
  );
  assert.equal(
    mediaThumbUrl({ id: 12, isImage: true, sourceUrl: "shot.webp", raw_url: "/api/media/12/raw" }, { width: 480 }),
    "",
  );
  assert.equal(
    mediaThumbUrl({ id: 12, isImage: true, raw_url: "/api/media/project/12/raw" }, { width: 480 }),
    "",
  );
  assert.equal(
    mediaThumbUrl({ id: 12, isImage: false, isVideo: true, raw_url: "/api/media/12/raw" }, { width: 480 }),
    "",
  );
});
