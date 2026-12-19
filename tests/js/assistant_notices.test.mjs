// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// What the person's own Assistant handled (T-0717): a notice marked read
// stays listed, without counting as unread, until the next page switch.
import assert from "node:assert/strict";
import test from "node:test";

const listeners = {};
globalThis.addEventListener = (name, fn) => { (listeners[name] ||= []).push(fn); };
globalThis.location = { hash: "#/home" };
const { noteNoticesRead, withKeptNotices } = await import("../../ark_studio/web/js/assistant-notices-model.js");
const { centerEntries, entryCounts } = await import("../../ark_studio/web/js/home-center-model.js");
const { matchesChannel, commentSubCounts } = await import("../../ark_studio/web/js/feed/feed-search.js");
const { fromBoardItem } = await import("../../ark_studio/web/js/feed/feed-parse.js");
const { setReplyRead, unreadReplies, visibleReplies } = await import("../../ark_studio/web/js/needs-model.js");

const bot = { key: "op:1", uid: "D-1", kind: "owner_notice", action: "decided", by_assistant: true, new: true };
const ana = { key: "op:2", uid: "T-2", kind: "owner_notice", action: "accepted", new: true };
const go = (hash) => { location.hash = hash; listeners.hashchange.forEach((fn) => fn()); };
const listed = (list) => centerEntries({ replies: withKeptNotices("p", list) }).map((e) => [e.key, e.new]);
const readBoth = () => {
  noteNoticesRead("p", [bot, ana], ["op:1", "op:2"]);
  return setReplyRead(setReplyRead([bot, ana], "op:1"), "op:2");
};

test("a read Assistant notice stays until the page changes; others leave at once", () => {
  assert.deepEqual(listed([bot, ana]), [["op:1", true], ["op:2", true]]);
  const read = readBoth();
  assert.deepEqual(listed(read), [["op:1", false]]);
  assert.equal(unreadReplies(read), 0);
  assert.equal(visibleReplies(withKeptNotices("p", read)).length, 1);
  assert.equal(entryCounts(centerEntries({ replies: withKeptNotices("p", read) })).new, 0);
  go("#/home?unit=D-1"); // a node opened on the same page
  assert.equal(listed(read).length, 1);
  go("#/map");
  assert.deepEqual(listed(read), []);
});

test("unread again and another project", () => {
  const read = readBoth();
  noteNoticesRead("p", [bot], ["op:1"], false);
  assert.deepEqual(listed(read), []);
  readBoth();
  assert.equal(withKeptNotices("other", read).some((r) => r.kept), false);
  listeners["ark:project-switched"].forEach((fn) => fn());
  assert.deepEqual(listed(read), []);
});

test("in the feed it stays in the channel the item waited in, not among the comments", () => {
  const channels = (item) => ["all", "decision", "approval", "acceptance", "comment"]
    .filter((c) => matchesChannel(fromBoardItem({ id: "p", name: "P" }, item, "reply"), c));
  assert.deepEqual(channels(bot), ["all", "decision"]);
  assert.deepEqual(channels({ ...bot, action: "accepted", review_kind: "approval" }), ["all", "approval"]);
  assert.deepEqual(channels({ ...bot, action: "accepted", review_kind: "acceptance" }), ["all", "acceptance"]);
  assert.deepEqual(channels(ana), ["comment"]);
  assert.equal(commentSubCounts([fromBoardItem({ id: "p" }, bot, "reply")]).all, 0);
});
