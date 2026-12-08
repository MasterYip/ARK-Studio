// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Run with agent": hand a task to an open session or start a new one (web/js/task-handoff-model.js).
import test from "node:test";
import assert from "node:assert/strict";

import * as M from "../../ark_studio/web/js/task-handoff-model.js";

const zh = {
  "tasks.status.running": "运行中", "tasks.status.idle": "空闲", "tasks.handoff.match_task": "正在做这个任务",
  "tasks.handoff.match_line": "同一研究线", "tasks.handoff.new": "新建会话", "tasks.handoff.new_dialog": "新建会话（选择设置）…",
  "tasks.handoff.done": "已交给会话 {title}", "tasks.handoff.queued": "已排入会话 {title}",
};
const t = (key, vars = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), zh[key] ?? key);

const sessions = [
  { id: "s_line00001", title: "Loader work", platform: "claude", platform_label: "Claude Code", status: "running", match: "line", suggested: true },
  { id: "s_sand00001", title: "SandBox", platform: "codex", status: "idle", match: "" },
];

test("a session reads as title, provider and state", () => {
  assert.equal(M.sessionLine(sessions[0], t), "Loader work · Claude Code · 运行中");
  assert.equal(M.sessionLine(sessions[1], t), "SandBox · codex · 空闲");
  assert.equal(M.sessionLine({ id: "s_x0000001" }, t), "s_x0000001");
});

test("the menu lists the sessions in the server's order, then new-session choices", () => {
  const entries = M.handoffEntries(sessions, t);
  assert.deepEqual(entries.map((e) => e.kind), ["session", "session", "new", "new_dialog"]);
  assert.equal(entries[0].id, "s_line00001");
  assert.equal(entries[0].suggested, true);
  assert.equal(entries[0].hint, "同一研究线");
  assert.equal(entries[1].hint, "");
  assert.equal(entries[2].label, "新建会话");
  assert.equal(entries[3].label, "新建会话（选择设置）…");
  assert.equal(M.matchHint({ match: "task" }, t), "正在做这个任务");
});

test("without open sessions the button starts a session as before", () => {
  assert.equal(M.skipMenu([]), true);
  assert.equal(M.skipMenu(undefined), true);
  assert.equal(M.skipMenu([{}]), true);
  assert.equal(M.skipMenu(sessions), false);
});

test("the toast names the session", () => {
  assert.equal(M.handoffToast({ session_title: "SandBox", status: "sent" }, t), "已交给会话 SandBox");
  assert.equal(M.handoffToast({ session: "s_sand00001", status: "queued" }, t), "已排入会话 s_sand00001");
});
