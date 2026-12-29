// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/prompt_picker_model.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const source = await readFile(new URL("../../ark_studio/web/js/prompt-picker-model.js", import.meta.url), "utf8");
const mod = new vm.SourceTextModule(source, { identifier: "prompt-picker-model.js" });
await mod.link(() => { throw new Error("prompt-picker-model must stay dependency-free"); });
await mod.evaluate();
const m = mod.namespace;
const plain = (v) => JSON.parse(JSON.stringify(v));

test("promptSlashQuery triggers at start or after whitespace, ignores URLs/paths/code", () => {
  assert.deepEqual(plain(m.promptSlashQuery("/")), { start: 0, query: "" });
  assert.deepEqual(plain(m.promptSlashQuery("/team")), { start: 0, query: "team" });
  assert.deepEqual(plain(m.promptSlashQuery("hello /rev")), { start: 6, query: "rev" });
  assert.deepEqual(plain(m.promptSlashQuery("line1\n/继续")), { start: 6, query: "继续" });
  assert.deepEqual(plain(m.promptSlashQuery("hi /st more", 6)), { start: 3, query: "st" });

  // Paths, URLs, mid-word slashes, and code spans do not trigger.
  assert.equal(m.promptSlashQuery("https://example.com"), null);
  assert.equal(m.promptSlashQuery("src/foo"), null);
  assert.equal(m.promptSlashQuery("/data/example-user"), null);
  assert.equal(m.promptSlashQuery("foo/bar"), null);
  assert.equal(m.promptSlashQuery("`/team"), null);
  assert.equal(m.promptSlashQuery("```\n/team"), null);
  assert.equal(m.promptSlashQuery("done ```\n/team"), null);
  assert.deepEqual(plain(m.promptSlashQuery("```\ncode\n```\n/team")), { start: 13, query: "team" });
  assert.equal(m.promptSlashQuery("`x` /team") !== null, true);
  assert.equal(m.promptSlashQuery("hello "), null);
});

test("buildPromptCandidates & filterPromptCandidates prioritize pinned, personal, project, built-in and match EN/ZH", () => {
  const builtin = [
    { id: "setup", title: { en: "Set up this project", zh: "配置此项目" }, desc: { en: "Configure ARK", zh: "配置项目" }, sections: { a: [{ en: "Run setup flow", zh: "执行配置流程" }] } },
    { id: "team", title: { en: "Start research team", zh: "启动研究团队" }, desc: { en: "Coordinate work", zh: "协调团队任务" }, sections: { a: [{ en: "Load context", zh: "加载上下文" }] } },
    { id: "status", title: { en: "Check status", zh: "检查项目状态" }, desc: { en: "Summarize progress", zh: "汇总进展" }, sections: { a: [{ en: "Inspect queue", zh: "检查队列" }] } },
  ];
  const personal = [
    { id: "p1", title: "Daily standup 汇总", description: "总结昨日提交", body: "请帮我汇总今天的 status" },
  ];
  const project = [
    { id: "j1", title: "Release checklist", description: "发版前自查", body: "检查版本号和 {unit}" },
  ];

  const zh = m.buildPromptCandidates({ builtin, personal, project, pins: ["team"], defaultPins: ["setup"], lang: "zh" });
  const empty = m.filterPromptCandidates(zh, "");
  assert.deepEqual(plain(empty.map((x) => x.id)), ["team", "p1", "j1", "setup", "status"]);
  assert.equal(empty[0].pinned, true);
  assert.equal(empty[1].scope, "personal");
  assert.equal(empty[2].scope, "project");
  assert.equal(empty[3].scope, "builtin");

  // Prefix / exact match beats description / body match.
  const statusHits = m.filterPromptCandidates(zh, "status");
  assert.equal(statusHits[0].id, "status");
  assert.ok(statusHits.some((x) => x.id === "p1"));

  // Chinese match on title and description.
  assert.equal(m.filterPromptCandidates(zh, "发版")[0].id, "j1");
  assert.equal(m.filterPromptCandidates(zh, "启动")[0].id, "team");
  assert.equal(m.filterPromptCandidates(zh, "zzzz-no-match").length, 0);
});

test("insertPromptText replaces only the /query slice and preserves surrounding text", () => {
  assert.deepEqual(
    plain(m.insertPromptText("hello /te world", 6, 9, "Start the team")),
    { text: "hello Start the team world", caret: 20 },
  );
  assert.deepEqual(
    plain(m.insertPromptText("/setup", 0, 6, "Line 1\nLine 2")),
    { text: "Line 1\nLine 2", caret: 13 },
  );
  assert.equal(m.movePromptIndex(0, -1, 3), 2);
  assert.equal(m.movePromptIndex(2, 1, 3), 0);
  assert.equal(m.movePromptIndex(0, 1, 0), -1);
});
