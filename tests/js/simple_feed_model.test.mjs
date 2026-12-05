import assert from "node:assert/strict";
import test from "node:test";

import {
  SIMPLE_FEED_CHANNELS,
  COMMENT_SUB_CHANNELS,
  NO_BRANCH_VALUE,
  NO_ASSIGNEE_VALUE,
  parseBoardFeed,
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
  foldExcerpt,
  extractMediaRefs,
  fileExtensionInfo,
  loadSimpleFeedFilters,
  saveSimpleFeedFilters,
  sortMediaAttachments,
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
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true, local: true }), ["personal", "project", "admin", "device"]);
  assert.equal(isTabVisibleInMode("display", true), true);
  assert.equal(isTabVisibleInMode("resources", true), true);
  assert.equal(isTabVisibleInMode("tunnel", true), true);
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
      ],
    },
    "See ![shot](media:77)",
    "",
    { projectId: "prj_other", currentProjectId: "prj_a" },
  );
  assert.equal(refs.length, 5);
  assert.equal(refs[0].mediaKind, "image");
  assert.equal(refs[0].raw_url, "/api/media/10/raw?ark_project=prj_other");
  assert.equal(refs[0].thumb_url, "/api/media/10/thumb?ark_project=prj_other");
  assert.equal(refs[1].mediaKind, "video");
  assert.equal(refs[1].poster_url, "/api/media/11/poster?ark_project=prj_other");
  assert.equal(refs[2].mediaKind, "audio");
  assert.equal(refs[3].mediaKind, "file");
  assert.equal(refs[4].url, "/api/media/77/raw?ark_project=prj_other");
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
