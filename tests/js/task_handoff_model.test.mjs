// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Run with agent": hand a task to an open session or start a new one (web/js/task-handoff-model.js).
import test from "node:test";
import assert from "node:assert/strict";

import * as M from "../../ark_studio/web/js/task-handoff-model.js";

const zh = {
  "tasks.status.running": "运行中", "tasks.status.idle": "空闲", "tasks.status.stopped": "已停止",
  "tasks.handoff.match_task": "正在做这个任务", "tasks.handoff.match_line": "同一研究线", "tasks.handoff.match_query": "标题匹配",
  "tasks.handoff.new": "新建会话", "tasks.handoff.new_dialog": "新建会话（选择设置）…",
  "tasks.handoff.done": "已交给会话 {title}", "tasks.handoff.queued": "已排入会话 {title}",
  "dispatch.save_only": "仅保存（不派发）", "dispatch.resumable_hint": "休眠中 · 发送后唤醒",
  "dispatch.mode_hint_queue": "当前这轮结束后自动开始", "dispatch.mode_hint_now": "立即插话到正在进行的轮次",
  "dispatch.mode_hint_wake": "将唤醒该会话并开始新一轮",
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

test("dispatchVisibility, hasActiveAgentOwner, and isDispatchableUnit enforce D-0786 Option A", () => {
  for (const type of ["idea", "question", "task", "claim"]) {
    assert.equal(M.dispatchVisibility({ type, status: "open" }), "primary");
    assert.equal(M.dispatchVisibility({ type, status: "inbox" }), "primary");
    assert.equal(M.dispatchVisibility({ type, status: "blocked" }), "primary");
    assert.equal(M.dispatchVisibility({ type, status: "active" }), "reassign");
    assert.equal(M.dispatchVisibility({ type, status: "review" }), "reassign");
    assert.equal(M.dispatchVisibility({ type, status: "done" }), "hidden");
    assert.equal(M.dispatchVisibility({ type, status: "abandoned" }), "hidden");
    assert.equal(M.dispatchVisibility({ type, status: "archived" }), "hidden");
    assert.equal(M.dispatchVisibility({ type, status: "open", archived: true }), "hidden");

    assert.equal(M.isPrimaryDispatchUnit({ type, status: "open" }), true);
    assert.equal(M.isPrimaryDispatchUnit({ type, status: "active" }), false);
    assert.equal(M.isReassignDispatchUnit({ type, status: "active" }), true);
    assert.equal(M.isReassignDispatchUnit({ type, status: "review" }), true);
    assert.equal(M.isDispatchableUnit({ type, status: "open" }), true);
    assert.equal(M.isDispatchableUnit({ type, status: "active" }), true);
    assert.equal(M.isDispatchableUnit({ type, status: "done" }), false);
    assert.equal(M.isDispatchableUnit({ type, status: "archived" }), false);
  }
  for (const type of ["note", "evidence", "experiment", "topic", ""]) {
    assert.equal(M.isDispatchableUnit({ type, status: "open" }), false);
    assert.equal(M.dispatchVisibility({ type, status: "open" }), "hidden");
  }
  assert.equal(M.isDispatchableUnit(null), false);

  // Live agent ownership shifts open/blocked units from "primary" -> "reassign"
  assert.equal(M.hasActiveAgentOwner({ type: "task", status: "open", owner_session_alive: true }), true);
  assert.equal(M.dispatchVisibility({ type: "task", status: "open", owner_session_alive: true }), "reassign");
  assert.equal(M.hasActiveAgentOwner({ type: "task", status: "open", checkout: { session_id: "s_1", session_alive: true } }), true);
  assert.equal(M.hasActiveAgentOwner({ type: "task", status: "open", checkout: { session_id: "s_1", session_alive: false } }), false);
  assert.equal(M.hasActiveAgentOwner({
    type: "task", status: "open",
    worked_by: [{ session: "s_1", status: "running", writes: 3, present: "reading" }],
  }), true);
  // Passive reader (writes === 0 && present === "reading", not owner) does NOT block primary dispatch
  assert.equal(M.hasActiveAgentOwner({
    type: "task", status: "open",
    worked_by: [{ session: "s_reader", status: "running", writes: 0, present: "reading" }],
  }), false);
  assert.equal(M.dispatchVisibility({
    type: "task", status: "open",
    worked_by: [{ session: "s_reader", status: "running", writes: 0, present: "reading" }],
  }), "primary");
  // Finished writer session no longer blocks primary dispatch
  assert.equal(M.hasActiveAgentOwner({
    type: "task", status: "open",
    worked_by: [{ session: "s_old", status: "finished", writes: 5 }],
  }), false);
});

test("pickDefaultDispatchTarget prefers suggested session, else first valid, else new_dialog or new", () => {
  assert.deepEqual(M.pickDefaultDispatchTarget(sessions), { kind: "session", id: "s_line00001" });
  assert.deepEqual(M.pickDefaultDispatchTarget([
    { id: "s_first" },
    { id: "s_best", suggested: true },
  ]), { kind: "session", id: "s_best" });
  assert.deepEqual(M.pickDefaultDispatchTarget([{ id: "s_only" }]), { kind: "session", id: "s_only" });
  assert.deepEqual(M.pickDefaultDispatchTarget([]), { kind: "new_dialog" });
  assert.deepEqual(M.pickDefaultDispatchTarget([], { canQuickStart: true }), { kind: "new" });
});

test("dispatchTargetOptions and dispatchModeHint surface active, resumable, and fallback options", () => {
  const opts = M.dispatchTargetOptions([
    ...sessions,
    { id: "s_rest00001", title: "Resting", platform: "claude", status: "stopped", active: false, resumable: true },
  ], t);
  assert.deepEqual(opts.map((o) => o.kind), ["session", "session", "session", "new", "new_dialog", "none"]);
  assert.equal(opts[0].value, "session:s_line00001");
  assert.equal(opts[0].running, true);
  assert.equal(opts[0].hint, "同一研究线");
  assert.equal(opts[2].resumable, true);
  assert.equal(opts[2].running, false);
  assert.equal(opts[2].hint, "休眠中 · 发送后唤醒");
  assert.equal(opts[5].label, "仅保存（不派发）");

  assert.equal(M.dispatchModeHint(sessions[0], "queue", t), "当前这轮结束后自动开始");
  assert.equal(M.dispatchModeHint(sessions[0], "now", t), "立即插话到正在进行的轮次");
  assert.equal(M.dispatchModeHint({ id: "s_rest", status: "stopped", active: false }, "queue", t), "将唤醒该会话并开始新一轮");
  assert.equal(M.dispatchModeHint(null, "queue", t), "");
  assert.equal(M.matchHint({ match: "query" }, t), "标题匹配");
});
