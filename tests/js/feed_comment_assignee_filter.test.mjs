// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0730 / D-0589: filtering the Comments channel by
// assignee keeps both items under the assignee's units and replies/mentions/
// waiting sessions directed to the assignee, with matching dropdown counts.
import test from "node:test";
import assert from "node:assert/strict";
import {
  NO_ASSIGNEE_VALUE,
  channelCounts,
  commentSubCounts,
  extractAssigneeOptions,
  filterFeedItems,
  itemAssignees,
  matchesAssignee,
  parseBoardFeed,
  parseProjectFallbackFeed,
} from "../../ark_studio/web/js/simple-feed-model.js";
import { historyFromNotice as needsHistoryFromNotice } from "../../ark_studio/web/js/needs-model.js";
import { historyFromNotice as panelHistoryFromNotice } from "../../ark_studio/web/js/history-model.js";

test("T-0730: comment assignee filter covers all 6 visibility and count invariants", () => {
  const board = {
    projects: [{
      id: "prj_1",
      name: "ARK",
      groups: {
        reply: [
          // 1. Unit assigned to MasterYip, reply to MasterYip -> visible for MasterYip, counted ONCE.
          {
            key: "c:101", kind: "reply", id: 101, uid: "T-0101", title: "Own Unit Done",
            author: "Bob", body: "Done checking.", to: "MasterYip", assignee_effective: "MasterYip",
            at: "2026-12-16T08:00:00Z", new: true,
          },
          // 2. Unit assigned to Bob, reply to MasterYip -> visible for MasterYip AND Bob.
          {
            key: "c:102", kind: "reply", id: 102, uid: "T-0102", title: "Bob Unit Reply To Me",
            author: "Bob", body: "Replied to your comment.", to: "MasterYip", assignee_effective: "Bob",
            at: "2026-12-16T08:05:00Z", new: true,
          },
          // 3. Unassigned unit, reply to MasterYip -> visible for MasterYip, NOT under 未分配.
          {
            key: "c:103", kind: "reply", id: 103, uid: "T-0103", title: "Unassigned Unit Reply",
            author: "Alice", body: "Following up.", to: "MasterYip",
            at: "2026-12-16T08:10:00Z", new: true,
          },
          // 4. Unit assigned to Bob, reply to Charlie -> hidden for MasterYip, visible for Bob & Charlie.
          {
            key: "c:104", kind: "mention", id: 104, uid: "T-0104", title: "Bob Unit Mention Charlie",
            author: "Alice", body: "@Charlie check this.", to: "Charlie", assignee_effective: "Bob",
            at: "2026-12-16T08:15:00Z", new: true,
          },
          // Extra: completely unassigned comment with no recipient -> appears under 未分配.
          {
            key: "c:105", kind: "reply", id: 105, uid: "T-0105", title: "Orphan Comment",
            author: "Alice", body: "No recipient.",
            at: "2026-12-16T08:16:00Z", new: true,
          },
        ],
        session: [
          // 5. Waiting session owned by MasterYip -> visible when filtering MasterYip.
          {
            id: "sess_wait_1", key: "s:sess_wait_1", state: "waiting", title: "Needs answer",
            reason: "Pick option?", to: "MasterYip", at: "2026-12-16T08:20:00Z", new: true,
          },
        ],
      },
    }],
  };

  const items = parseBoardFeed(board, { currentProjectId: "prj_1" });
  const byKey = new Map(items.map((it) => [it.replyKey || it.sessionId, it]));

  // Case 1: MasterYip + MasterYip deduplicated to single identity.
  assert.deepEqual(itemAssignees(byKey.get("c:101")), ["MasterYip"]);
  assert.equal(matchesAssignee(byKey.get("c:101"), "MasterYip"), true);
  assert.equal(matchesAssignee(byKey.get("c:101"), "masteryip"), true);

  // Case 2: Bob unit + MasterYip reply -> visible for both MasterYip and Bob.
  assert.deepEqual(itemAssignees(byKey.get("c:102")), ["Bob", "MasterYip"]);
  assert.equal(matchesAssignee(byKey.get("c:102"), "MasterYip"), true);
  assert.equal(matchesAssignee(byKey.get("c:102"), "Bob"), true);
  assert.equal(matchesAssignee(byKey.get("c:102"), "Charlie"), false);

  // Case 3: Unassigned unit + reply to MasterYip -> visible for MasterYip, NOT 未分配.
  assert.equal(byKey.get("c:103").assignee, "");
  assert.equal(byKey.get("c:103").replyToUser, "MasterYip");
  assert.equal(matchesAssignee(byKey.get("c:103"), "MasterYip"), true);
  assert.equal(matchesAssignee(byKey.get("c:103"), NO_ASSIGNEE_VALUE), false);

  // Case 4: Bob unit + reply to Charlie -> hidden for MasterYip, visible for Bob & Charlie.
  assert.equal(matchesAssignee(byKey.get("c:104"), "MasterYip"), false);
  assert.equal(matchesAssignee(byKey.get("c:104"), "Bob"), true);
  assert.equal(matchesAssignee(byKey.get("c:104"), "Charlie"), true);

  // Case 5: Waiting session owned by MasterYip (and synthetic waiting_answer kind) -> visible for MasterYip.
  const waitSess = byKey.get("sess_wait_1");
  assert.equal(waitSess.kind, "session");
  assert.equal(waitSess.status, "waiting");
  assert.equal(waitSess.replyToUser, "MasterYip");
  assert.equal(matchesAssignee(waitSess, "MasterYip"), true);
  assert.equal(matchesAssignee(waitSess, NO_ASSIGNEE_VALUE), false);
  const syntheticWaiting = { uid: "W-1", kind: "waiting_answer", assignee: "", replyToUser: "MasterYip" };
  assert.equal(matchesAssignee(syntheticWaiting, "MasterYip"), true);
  assert.equal(matchesAssignee(syntheticWaiting, "Bob"), false);

  // Check exact filtered sets in the Comments channel.
  const keysFor = (assignee) => filterFeedItems(items, { channel: "comment", assignee })
    .map((it) => it.replyKey || it.sessionId)
    .sort();
  assert.deepEqual(keysFor("MasterYip"), ["c:101", "c:102", "c:103", "sess_wait_1"]);
  assert.deepEqual(keysFor("Bob"), ["c:102", "c:104"]);
  assert.deepEqual(keysFor("Charlie"), ["c:104"]);
  assert.deepEqual(keysFor(NO_ASSIGNEE_VALUE), ["c:105"]);

  // Case 6: extractAssigneeOptions counts ALWAYS match filterFeedItems lengths for every option!
  const opts = extractAssigneeOptions(items);
  assert.equal(opts.totalCount, items.length);
  assert.equal(opts.unassignedCount, filterFeedItems(items, { channel: "comment", assignee: NO_ASSIGNEE_VALUE }).length);
  assert.equal(opts.unassignedCount, 1);
  for (const opt of opts.assignees) {
    const filtered = filterFeedItems(items, { channel: "comment", assignee: opt.name });
    assert.equal(opt.count, filtered.length, `dropdown count mismatch for ${opt.name}`);
  }
  const byName = new Map(opts.assignees.map((o) => [o.name, o.count]));
  assert.equal(byName.get("MasterYip"), 4, "c:101 counted once + c:102 + c:103 + sess_wait_1");
  assert.equal(byName.get("Bob"), 2);
  assert.equal(byName.get("Charlie"), 1);

  // Channel and comment sub-channel badges match filtered items.
  assert.equal(channelCounts(items, { assignee: "MasterYip" }).comment, 4);
  assert.deepEqual(commentSubCounts(items, { assignee: "MasterYip" }), {
    all: 4, reply: 3, mention: 0, waiting: 1,
  });
});

test("T-0730: viewerUser fallback, case-insensitive dedup, non-comment isolation, and historyFromNotice", () => {
  // Older payload without explicit "to" falls back to viewerUser on comment/session items only,
  // never polluting regular review/decision cards.
  const board = {
    projects: [{
      id: "prj_1",
      name: "ARK",
      groups: {
        review: [
          { key: "u:T-1", kind: "review", uid: "T-1", title: "Unassigned Review", since: "2026-12-16T08:00:00Z", new: true },
        ],
        reply: [
          {
            key: "c:201", kind: "reply", id: 201, uid: "T-2", title: "Lowercase mention",
            author: "Ana", body: "@masteryip ping", to: "masteryip", assignee_effective: "MasterYip",
            at: "2026-12-16T08:01:00Z", new: true,
          },
          {
            key: "c:202", kind: "agent_reply", id: 202, uid: "T-3", title: "Fallback viewer",
            author: "agent:coder", body: "Ready", at: "2026-12-16T08:02:00Z", new: true,
          },
        ],
      },
    }],
  };

  const items = parseBoardFeed(board, { currentProjectId: "prj_1", viewerUser: "MasterYip" });
  const reviewItem = items.find((x) => x.uid === "T-1");
  assert.equal(reviewItem.assignee, "");
  assert.equal(reviewItem.replyToUser, "");
  assert.equal(matchesAssignee(reviewItem, "MasterYip"), false);
  assert.equal(matchesAssignee(reviewItem, NO_ASSIGNEE_VALUE), true);

  const c201 = items.find((x) => x.replyKey === "c:201");
  assert.deepEqual(itemAssignees(c201), ["MasterYip"]);

  const c202 = items.find((x) => x.replyKey === "c:202");
  assert.equal(c202.replyToUser, "MasterYip");
  assert.equal(matchesAssignee(c202, "MasterYip"), true);

  const opts = extractAssigneeOptions(items);
  assert.deepEqual(opts.assignees, [{ name: "MasterYip", count: 2 }]);
  assert.equal(opts.unassignedCount, 1);

  // Fallback project feed preserves assignee_effective & viewerUser fallback.
  const fb = parseProjectFallbackFeed({
    project: { id: "prj_1", name: "ARK" },
    needsReplies: [{ key: "c:301", kind: "reply", id: 301, uid: "T-9", author: "Ana", body: "Hi", new: true }],
    units: [{ uid: "T-9", title: "Done Unit", assignee_effective: "Bob" }],
    viewerUser: "MasterYip",
  });
  assert.equal(fb.length, 1);
  assert.equal(fb[0].assignee, "Bob");
  assert.equal(fb[0].replyToUser, "MasterYip");
  assert.equal(matchesAssignee(fb[0], "Bob"), true);
  assert.equal(matchesAssignee(fb[0], "MasterYip"), true);

  // historyFromNotice preserves assignee_effective in both needs-model.js and history-model.js.
  const rawNotice = { kind: "reply", key: "c:401", uid: "T-401", who: "Ana", state: "read", assignee_effective: "Bob", lines: ["sim"] };
  assert.equal(needsHistoryFromNotice(rawNotice).assignee_effective, "Bob");
  assert.equal(panelHistoryFromNotice(rawNotice).assignee_effective, "Bob");
  assert.equal(needsHistoryFromNotice({ ...rawNotice, assignee_effective: "", assignee: "Alice" }).assignee_effective, "Alice");
});
