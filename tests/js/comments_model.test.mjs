// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/comments_model.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadModel() {
  const source = await readFile(new URL("../../ark_studio/web/js/comments-model.js", import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: "comments-model.js" });
  await module.link(() => { throw new Error("comments-model must stay dependency-free"); });
  await module.evaluate();
  return module.namespace;
}

const m = await loadModel();

const c = (id, kind, created_at, extra = {}) => ({ id, kind, created_at, author: "user", ...extra });

test("threadComments orders by time and nests replies under their root", () => {
  const list = [
    c(3, "agent_reply", "2026-11-05T10:00:00+00:00", { reply_to: 1, author: "agent:codex" }),
    c(1, "comment", "2026-11-04T09:00:00+00:00"),
    c(2, "sent_back", "2026-11-04T12:00:00+00:00"),
    c(4, "agent_reply", "2026-11-06T08:00:00+00:00", { reply_to: 3 }),
    c(5, "agent_reply", "2026-11-06T09:00:00+00:00", { reply_to: 99 }),
  ];
  const threads = m.threadComments(list);
  assert.deepEqual(threads.map((t) => t.comment.id), [1, 2, 5]);
  assert.deepEqual(threads[0].replies.map((r) => r.id), [3, 4]);
  assert.deepEqual(threads[1].replies, []);
  assert.deepEqual(m.threadComments(undefined), []);
});

test("same timestamp falls back to id order", () => {
  const list = [c(2, "agent_reply", "2026-11-04T00:00:00+00:00", { reply_to: 1 }), c(1, "comment", "2026-11-04T00:00:00+00:00")];
  const threads = m.threadComments(list);
  assert.equal(threads.length, 1);
  assert.equal(threads[0].replies[0].id, 2);
});

test("openUserCount counts unresolved comments from people only", () => {
  const list = [
    c(1, "comment", "a"), c(2, "decided", "b", { resolved: true, resolved_at: "x" }),
    c(3, "agent_reply", "c"), c(4, "accepted", "d", { author_kind: "user" }),
  ];
  assert.equal(m.openUserCount(list), 2);
  assert.equal(m.openUserCount(null), 0);
});

test("authorKind and authorName", () => {
  assert.equal(m.authorKind({ kind: "agent_reply" }), "agent");
  assert.equal(m.authorKind({ kind: "comment" }), "user");
  assert.equal(m.authorKind({ kind: "comment", author_kind: "agent" }), "agent");
  assert.equal(m.authorName({ author: "agent:claude" }), "claude");
  assert.equal(m.authorName({ author: "alice" }), "alice");
  assert.ok(m.USER_KINDS.includes("sent_back"));
});

test("isLongComment folds many characters or many lines", () => {
  assert.equal(m.isLongComment("short"), false);
  assert.equal(m.isLongComment("x".repeat(m.LONG_COMMENT_CHARS + 1)), true);
  assert.equal(m.isLongComment(Array.from({ length: m.LONG_COMMENT_LINES + 1 }, () => "a").join("\n")), true);
  assert.equal(m.isLongComment(null), false);
});

test("replyPayload threads under the comment it answers", () => {
  assert.deepEqual({ ...m.replyPayload({ id: 7 }, "  **yes**  ") }, { body: "**yes**", kind: "comment", reply_to: 7 });
  assert.equal(m.replyPayload({ id: 7 }, "   "), null);
  assert.equal(m.replyPayload({}, "text"), null);
  // An agent's comment is answered the same way (the server routes it to the agent).
  assert.equal(m.replyPayload({ id: 3, kind: "agent_reply", author: "agent:codex" }, "ok").reply_to, 3);
});

test("plainExcerpt flattens Markdown to one line", () => {
  assert.equal(m.plainExcerpt("Is the **baseline** fixed for [[X-0001]]?\n\n- rerun `--seed 3`"), "Is the baseline fixed for X-0001? rerun --seed 3");
  assert.equal(m.plainExcerpt("see [the doc](https://example.org)\n```\ncode\n```"), "see the doc");
  assert.equal(m.plainExcerpt("x".repeat(20), 10), `${"x".repeat(9)}…`);
});

test("replyNotice is one line: who, node, flattened start of the reply", () => {
  const n = m.replyNotice({ author: "ana", author_name: "Ana Lin", uid: "T-1", title: "Loader",
    body: "Yes, see `run-12`:\n\n- seed **3** fixed\n- curves attached ".repeat(5) });
  assert.equal(n.who, "Ana Lin");
  assert.equal(n.uid, "T-1");
  assert.equal(n.excerpt.includes("\n"), false);
  assert.equal(n.excerpt.includes("**"), false);
  assert.ok(n.excerpt.length <= 90 && n.excerpt.endsWith("…"));
  const a = m.replyNotice({ author: "agent:codex", body: "done" });
  assert.equal(a.who, "codex");
  assert.equal(a.agent, true);
});

test("sortCommentThreads supports default (chronological) and latest (most recent activity first)", () => {
  const list = [
    c(1, "comment", "2026-11-04T09:00:00+00:00"),
    c(2, "comment", "2026-11-04T12:00:00+00:00"),
    c(3, "agent_reply", "2026-11-06T08:00:00+00:00", { reply_to: 1, author: "agent:codex" }),
    c(4, "comment", "2026-11-05T10:00:00+00:00"),
  ];
  const threads = m.threadComments(list);
  assert.deepEqual(m.sortCommentThreads(threads, "default").map((t) => t.comment.id), [1, 2, 4]);
  // Thread 1 has the latest reply (Nov 6), then thread 4 (Nov 5), then thread 2 (Nov 4).
  assert.deepEqual(m.sortCommentThreads(threads, "latest").map((t) => t.comment.id), [1, 4, 2]);
});

test("computeDockedComposerHeight expands when dragging top handle UP and shrinks when dragging DOWN (T-0408)", () => {
  // Dragging UP (negative deltaY) increases height.
  assert.equal(m.computeDockedComposerHeight({ startHeight: 80, deltaY: -40, minHeight: 44, maxHeight: 360 }), 120);
  // Dragging DOWN (positive deltaY) decreases height.
  assert.equal(m.computeDockedComposerHeight({ startHeight: 120, deltaY: 30, minHeight: 44, maxHeight: 360 }), 90);
  // Clamps to minHeight and maxHeight.
  assert.equal(m.computeDockedComposerHeight({ startHeight: 80, deltaY: 200, minHeight: 44, maxHeight: 360 }), 44);
  assert.equal(m.computeDockedComposerHeight({ startHeight: 80, deltaY: -500, minHeight: 44, maxHeight: 360 }), 360);
});
