// Run: node --experimental-vm-modules --test tests/js/mention_model.test.mjs
// The @ member picker (mention-model.js; server: store/mentions.go).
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

test("mentionQuery opens on @ at a word start, not in e-mail addresses", () => {
  assert.deepEqual(plain(m.mentionQuery("@")), { start: 0, query: "" });
  assert.deepEqual(plain(m.mentionQuery("hi @al")), { start: 3, query: "al" });
  assert.deepEqual(plain(m.mentionQuery("请（@bo")), { start: 2, query: "bo" });
  assert.deepEqual(plain(m.mentionQuery("hi @al and more", 6)), { start: 3, query: "al" });
  assert.equal(m.mentionQuery("mail ana@ex"), null);
  assert.equal(m.mentionQuery("hi @al "), null);
  assert.equal(m.mentionQuery("plain text"), null);
});

const members = [
  { username: "alice", display_name: "Alice Chen" },
  { username: "bob", display_name: "Bob Li" },
  { username: "carol", display_name: "Carol Wang" },
  { username: "malice", display_name: "" },
];

test("filterMembers ranks prefix matches first, skips the writer", () => {
  assert.deepEqual(m.filterMembers(members, "al").map((x) => x.username), ["alice", "malice"]);
  assert.deepEqual(m.filterMembers(members, "wang").map((x) => x.username), ["carol"]);
  assert.deepEqual(m.filterMembers(members, "", { exclude: "BOB" }).map((x) => x.username), ["alice", "carol", "malice"]);
  assert.deepEqual(m.filterMembers(members, "", { limit: 2 }).map((x) => x.username), ["alice", "bob"]);
  assert.deepEqual(m.filterMembers(members, "zz"), []);
});

test("insertMention replaces the typed name and puts the caret after it", () => {
  assert.deepEqual(plain(m.insertMention("hi @al", 3, 6, "alice")), { text: "hi @alice ", caret: 10 });
  assert.deepEqual(plain(m.insertMention("hi @al please", 3, 6, "alice")), { text: "hi @alice please", caret: 10 });
  assert.deepEqual(plain(m.insertMention("@alxx done", 0, 3, "alice")), { text: "@alice done", caret: 7 });
});

test("moveIndex wraps", () => {
  assert.equal(m.moveIndex(0, -1, 3), 2);
  assert.equal(m.moveIndex(2, 1, 3), 0);
  assert.equal(m.moveIndex(0, 1, 0), -1);
});
