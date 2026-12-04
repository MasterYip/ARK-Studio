import assert from "node:assert/strict";
import test from "node:test";

import {
  SIMPLE_FEED_CHANNELS,
  parseBoardFeed,
  extractProjectOptions,
  recommendScore,
  hotScore,
  filterFeedItems,
  channelCounts,
  foldExcerpt,
  extractMediaRefs,
} from "../../ark_studio/web/js/simple-feed-model.js";
import { isTabVisibleInMode, visibleScopes } from "../../ark_studio/web/js/settings-tabs.js";

test("SIMPLE_FEED_CHANNELS exposes the exact 7 ARK channels without following", () => {
  assert.deepEqual(SIMPLE_FEED_CHANNELS, [
    "all",
    "hot",
    "approval",
    "acceptance",
    "decision",
    "comment",
    "assigned",
  ]);
  assert.ok(!SIMPLE_FEED_CHANNELS.includes("following"));
});

test("comment channel captures replies, @mentions, and agent_reply; assigned channel captures assignments", () => {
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
        },
      },
    ],
  };
  const items = parseBoardFeed(board, { currentProjectId: "prj_a" });
  const counts = channelCounts(items);
  assert.equal(counts.approval, 1);
  assert.equal(counts.acceptance, 1);
  assert.equal(counts.comment, 3);
  assert.equal(counts.assigned, 1);

  const comments = filterFeedItems(items, { channel: "comment" });
  assert.deepEqual(comments.map((c) => c.replyKind).sort(), ["agent_reply", "mention", "reply"]);
  assert.equal(filterFeedItems(items, { channel: "assigned" })[0].uid, "T-14");
});

test("Simple mode hides advanced Settings scopes and tabs", () => {
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true }), ["personal", "project", "device"]);
  assert.equal(isTabVisibleInMode("display", true), true);
  assert.equal(isTabVisibleInMode("resources", true), true);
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
