// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/needs_replies.test.mjs
// Needs you › Replies to my comments (needs-model.js, server: store/replies.go).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadModel() {
  const source = await readFile(new URL("../../ark_studio/web/js/needs-model.js", import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: "needs-model.js" });
  await module.link(() => { throw new Error("needs-model must stay dependency-free"); });
  await module.evaluate();
  return module.namespace;
}

const m = await loadModel();
const plain = (v) => JSON.parse(JSON.stringify(v));

const replies = [
  { key: "c:12", id: 12, uid: "T-1", author: "ana", new: true },
  { key: "c:14", id: 14, uid: "T-2", author: "agent:codex", new: false },
];

test("a unit with a reply counts as seen when opened", () => {
  assert.equal(m.needsUnitKey({ uid: "T-1", type: "task", status: "active" }, [], replies), "u:T-1");
  assert.equal(m.needsUnitKey({ uid: "T-9", type: "task", status: "active" }, [], replies), "");
  assert.equal(m.hasReplyOn(replies, "T-2"), true);
  assert.equal(m.hasReplyOn(replies, ""), false);
});

test("markRepliesRead reads the replies on one unit, else keeps the array", () => {
  const read = m.markRepliesRead(replies, "T-1");
  assert.deepEqual(plain(read.map((r) => r.new)), [false, false]);
  assert.equal(m.markRepliesRead(replies, "T-2"), replies);
  assert.equal(m.markRepliesRead(replies, ""), replies);
});

test("dropReply and unreadReplies", () => {
  assert.deepEqual(plain(m.dropReply(replies, "c:12").map((r) => r.key)), ["c:14"]);
  assert.equal(m.unreadReplies(replies), 1);
  assert.equal(m.unreadReplies(null), 0);
});

test("only unread reply notices are listed; read leaves, unread comes back", () => {
  assert.deepEqual(plain(m.visibleReplies(replies).map((r) => r.key)), ["c:12"]);
  const read = m.setReplyRead(replies, "c:12", true);
  assert.equal(m.visibleReplies(read).length, 0);
  const back = m.setReplyRead(read, "c:14", false);
  assert.deepEqual(plain(m.visibleReplies(back).map((r) => r.key)), ["c:14"]);
  assert.equal(m.visibleReplies(null).length, 0);
});
