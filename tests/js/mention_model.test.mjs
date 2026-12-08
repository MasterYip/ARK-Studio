// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/mention_model.test.mjs
// The @ mention picker (mention-model.js; server: store/mentions.go, agentwatch).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const source = await readFile(new URL("../../ark_studio/web/js/mention-model.js", import.meta.url), "utf8");
const module = new vm.SourceTextModule(source, { identifier: "mention-model.js" });
await module.link(() => { throw new Error("mention-model must stay dependency-free"); });
await module.evaluate();
const m = module.namespace;
const plain = (v) => JSON.parse(JSON.stringify(v));

test("mentionQuery opens on @ at a word start, supports CJK and :/- handles, excludes emails and code", () => {
  assert.deepEqual(plain(m.mentionQuery("@")), { start: 0, query: "" });
  assert.deepEqual(plain(m.mentionQuery("hi @al")), { start: 3, query: "al" });
  assert.deepEqual(plain(m.mentionQuery("请（@bo")), { start: 2, query: "bo" });
  assert.deepEqual(plain(m.mentionQuery("请@agent")), { start: 1, query: "agent" });
  assert.deepEqual(plain(m.mentionQuery("看一下@al")), { start: 3, query: "al" });
  assert.deepEqual(plain(m.mentionQuery("hi @al and more", 6)), { start: 3, query: "al" });
  assert.deepEqual(plain(m.mentionQuery("请 @视频字体")), { start: 2, query: "视频字体" });
  assert.deepEqual(plain(m.mentionQuery("ping @agent:alice/claude-lab")), { start: 5, query: "agent:alice/claude-lab" });
  assert.deepEqual(plain(m.mentionQuery("ping @s_20261205120000abcdef")), { start: 5, query: "s_20261205120000abcdef" });

  // Email addresses and trailing spaces do not trigger.
  assert.equal(m.mentionQuery("mail ana@ex"), null);
  assert.equal(m.mentionQuery("mail a.b@ex"), null);
  assert.equal(m.mentionQuery("hi @al "), null);
  assert.equal(m.mentionQuery("plain text"), null);

  // Inline code and fenced code blocks do not trigger.
  assert.equal(m.mentionQuery("use `@agent"), null);
  assert.equal(m.mentionQuery("use `foo @agent"), null);
  assert.equal(m.mentionQuery("```\n@agent"), null);
  assert.equal(m.mentionQuery("```sh\nfoo @s_2026"), null);

  // Closed code spans before @ still trigger normally.
  assert.deepEqual(plain(m.mentionQuery("use `code` and @agent")), { start: 15, query: "agent" });
  assert.deepEqual(plain(m.mentionQuery("```\n@ignored\n```\n@coder")), { start: 17, query: "coder" });

  // Punctuation (CJK or ASCII) closes the query so the popup never gets stuck open.
  assert.equal(m.mentionQuery("@alice，请看下"), null);
  assert.equal(m.mentionQuery("(@alice)"), null);
});

const members = [
  { username: "alice", display_name: "Alice Chen" },
  { username: "bob", display_name: "Bob Li" },
  { username: "carol", display_name: "Carol Wang" },
  { username: "malice", display_name: "" },
];

const agents = [
  { handle: "agent", label: "Agent", kind: "generic", online: true },
  { handle: "s_20261205120000111111", label: "视频字体优化", session: "s_20261205120000111111", platform: "claude", status: "idle", online: true, kind: "session" },
  { handle: "s_20261205110000222222", label: "视频导出任务", session: "s_20261205110000222222", platform: "codex", status: "stopped", online: false, kind: "session" },
  { handle: "coder", label: "alice/coder", actor: "agent:alice/coder", host_name: "lab-4090", online: true, kind: "external" },
  { handle: "agent:bob/reviewer", label: "bob/reviewer", actor: "agent:bob/reviewer", host_name: "macbook", online: false, kind: "external" },
];

test("filterMembers ranks prefix matches first, skips the writer (backward-compatible)", () => {
  assert.deepEqual(m.filterMembers(members, "al").map((x) => x.username), ["alice", "malice"]);
  assert.deepEqual(m.filterMembers(members, "wang").map((x) => x.username), ["carol"]);
  assert.deepEqual(m.filterMembers(members, "", { exclude: "BOB" }).map((x) => x.username), ["alice", "carol", "malice"]);
  assert.deepEqual(m.filterMembers(members, "", { limit: 2 }).map((x) => x.username), ["alice", "bob"]);
  assert.deepEqual(m.filterMembers(members, "zz"), []);
});

test("filterMentionCandidates returns normalized people + agents, prioritizes strong matches and online agents", () => {
  const empty = plain(m.filterMentionCandidates({ users: members, agents }, "", { exclude: "bob", limit: 12 }));
  // Online agents first (generic, online session, online external), then users (excluding bob), then offline agents.
  assert.equal(empty[0].kind, "agent");
  assert.equal(empty[0].handle, "agent");
  assert.equal(empty[0].agentKind, "generic");
  assert.equal(empty[1].handle, "s_20261205120000111111");
  assert.equal(empty[1].sublabel, "@s_…111111");
  assert.equal(empty[1].online, true);
  assert.equal(empty[2].handle, "coder");
  assert.equal(empty[2].online, true);
  assert.ok(empty.some((x) => x.kind === "user" && x.handle === "alice"));
  assert.ok(!empty.some((x) => x.kind === "user" && x.handle === "bob"));
  const offlineIdx = empty.findIndex((x) => x.handle === "s_20261205110000222222");
  const onlineIdx = empty.findIndex((x) => x.handle === "s_20261205120000111111");
  assert.ok(onlineIdx < offlineIdx, "online session should rank before offline session");

  // CJK title search matches session titles and puts online session first.
  const cjk = plain(m.filterMentionCandidates({ users: members, agents }, "视频"));
  assert.deepEqual(cjk.map((x) => x.handle), ["s_20261205120000111111", "s_20261205110000222222"]);

  // Exact/prefix handle match for external agent with :/- handle.
  const ext = plain(m.filterMentionCandidates({ users: members, agents }, "agent:bob/"));
  assert.deepEqual(ext.map((x) => x.handle), ["agent:bob/reviewer"]);

  // Platform and host_name search work for agents.
  const byPlatform = plain(m.filterMentionCandidates({ users: members, agents }, "claude"));
  assert.deepEqual(byPlatform.map((x) => x.handle), ["s_20261205120000111111"]);
  const byHost = plain(m.filterMentionCandidates({ users: members, agents }, "lab-4090"));
  assert.deepEqual(byHost.map((x) => x.handle), ["coder"]);

  // Person prefix match ranks ahead of substring matches.
  const person = plain(m.filterMentionCandidates({ users: members, agents }, "al"));
  assert.equal(person[0].kind, "user");
  assert.equal(person[0].handle, "alice");
});

test("insertMention replaces typed query (including CJK and :/- handles) and keeps punctuation", () => {
  assert.deepEqual(plain(m.insertMention("hi @al", 3, 6, "alice")), { text: "hi @alice ", caret: 10 });
  assert.deepEqual(plain(m.insertMention("hi @al please", 3, 6, "alice")), { text: "hi @alice please", caret: 10 });
  assert.deepEqual(plain(m.insertMention("@alxx done", 0, 3, "alice")), { text: "@alice done", caret: 7 });
  assert.deepEqual(
    plain(m.insertMention("请 @视频|字体 帮忙".replace("|", ""), 2, 5, "s_20261205120000111111")),
    { text: "请 @s_20261205120000111111 帮忙", caret: 26 },
  );
  assert.deepEqual(
    plain(m.insertMention("ping @agent:bob/rev done", 5, 16, "agent:bob/reviewer")),
    { text: "ping @agent:bob/reviewer done", caret: 25 },
  );
  assert.deepEqual(
    plain(m.insertMention("hi @al, please", 3, 6, "alice")),
    { text: "hi @alice , please", caret: 10 },
  );
});

test("moveIndex wraps", () => {
  assert.equal(m.moveIndex(0, -1, 3), 2);
  assert.equal(m.moveIndex(2, 1, 3), 0);
  assert.equal(m.moveIndex(0, 1, 0), -1);
});
