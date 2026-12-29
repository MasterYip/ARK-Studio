// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import { sessionActivity, toolActivityKind, isWatcherEntry, partitionActivityRows } from "../../ark_studio/web/js/session-activity-model.js";

test("antigravity invoke_subagent stays running until manage_subagents or task update completes it", () => {
  const items = [
    {
      id: "agy-parent-71",
      type: "tool",
      name: "invoke_subagent",
      status: "ok",
      at: "2026-12-02T00:47:00Z",
      input: {
        description: "GPU & Resource Graph Engineer",
        subagent_type: "apk-engineer",
        role: "GPU & Resource Graph Engineer",
        conversation_id: "a4c4d84a-f235-4c80-82f2-bbacf7113761",
      },
      task: {
        id: "a4c4d84a-f235-4c80-82f2-bbacf7113761",
        type: "agent",
        background: true,
        status: "running",
        description: "GPU & Resource Graph Engineer",
        subagent_type: "apk-engineer",
        started_at: "2026-12-02T00:47:00Z",
      },
    },
  ];
  assert.equal(toolActivityKind(items[0]), "subagent");
  const act = sessionActivity(items, { session: { id: "s_1", status: "running" } });
  assert.equal(act.subagents.length, 1);
  assert.equal(act.runningSubagents, 1);
  assert.equal(act.subagents[0].label, "GPU & Resource Graph Engineer");
  assert.equal(act.subagents[0].detail, "apk-engineer");
  assert.equal(act.subagents[0].status, "running");

  const killed = sessionActivity([
    ...items,
    {
      id: "agy-parent-88",
      type: "tool",
      name: "manage_subagents",
      status: "ok",
      at: "2026-12-02T00:50:00Z",
      input: { Action: "kill", ConversationIds: ["a4c4d84a-f235-4c80-82f2-bbacf7113761"] },
    },
  ], { session: { id: "s_1", status: "running" } });
  assert.equal(killed.runningSubagents, 0);
  assert.equal(killed.subagents[0].status, "stopped");
});

test("antigravity run_command background / IsDaemon and manage_task status & kill", () => {
  const daemon = {
    id: "agy-p-14",
    type: "tool",
    name: "run_command",
    status: "running",
    at: "2026-12-02T00:10:00Z",
    input: { CommandLine: "npm run dev", toolSummary: "Dev server startup", IsDaemon: true },
    task: {
      id: "conv1/task-14",
      type: "command",
      background: true,
      status: "running",
      description: "Dev server startup",
    },
  };
  assert.equal(toolActivityKind(daemon), "background");
  const running = sessionActivity([
    daemon,
    {
      id: "agy-p-15",
      type: "tool",
      name: "manage_task",
      status: "ok",
      at: "2026-12-02T00:10:10Z",
      input: { Action: "status", TaskId: "conv1/task-14" },
      output: "Task: conv1/task-14\nStatus: RUNNING\nLog output:\nListening on :3000",
    },
  ], { session: { id: "s_1", status: "running" } });
  assert.equal(running.background.length, 1);
  assert.equal(running.runningBackground, 1);
  assert.equal(running.busyBackground, 1);
  assert.equal(running.background[0].lastOutput, "Listening on :3000");

  const stopped = sessionActivity([
    daemon,
    {
      id: "agy-p-16",
      type: "tool",
      name: "manage_task",
      status: "ok",
      at: "2026-12-02T00:11:00Z",
      input: { Action: "kill", TaskId: "conv1/task-14" },
      output: 'Task "conv1/task-14" cancelled.',
    },
  ], { session: { id: "s_1", status: "running" } });
  assert.equal(stopped.runningBackground, 0);
  assert.equal(stopped.background[0].status, "stopped");
});

test("antigravity watcher run_command does not keep session busy", () => {
  const watcher = {
    id: "agy-p-20",
    type: "tool",
    name: "run_command",
    status: "running",
    at: "2026-12-02T00:12:00Z",
    input: { CommandLine: "ark-server agent watch --until-update", IsDaemon: true },
    task: { id: "conv1/task-20", type: "command", background: true, status: "running" },
  };
  const act = sessionActivity([watcher], { session: { id: "s_1", status: "running" } });
  assert.equal(act.runningBackground, 1);
  assert.equal(act.busyBackground, 0);
  assert.equal(isWatcherEntry(act.background[0]), true);
});

test("antigravity backgroundId extracts quoted JSON conversationId and manage_subagents list/kill_all settle states", () => {
  const c1 = "22d73086-1111-4222-8333-444444440001";
  const c2 = "22d73086-1111-4222-8333-444444440002";
  const c3 = "22d73086-1111-4222-8333-444444440003";
  const c4 = "22d73086-1111-4222-8333-444444440004";

  const launch = (id, cid, role) => ({
    id,
    type: "tool",
    name: "invoke_subagent",
    status: "ok",
    at: "2026-12-03T10:00:00Z",
    input: { Role: role, TypeName: "self" },
    task: { type: "agent", background: true, status: "running", description: role },
    output: `Created the following subagent:\n{\n  "conversationId": "${cid}",\n  "logAbsoluteUri": "file:///tmp/${cid}.jsonl"\n}`,
  });

  const launches = [
    launch("agy-p-1", c1, "Crashed"),
    launch("agy-p-2", c2, "Finished"),
    launch("agy-p-3", c3, "Killed"),
    launch("agy-p-4", c4, "Still Running"),
  ];

  const listPayload = JSON.stringify([
    { conversationId: c1, state: "errored", stateDetail: "execution error: transport error (NotFound, HTTP 404)" },
    { conversationId: c2, state: "idle", stateDetail: "done" },
    { conversationId: c3, state: "killed" },
    { conversationId: c4, state: "running", stateDetail: "running go test" },
  ]);

  const listed = sessionActivity([
    ...launches,
    {
      id: "agy-p-5",
      type: "tool",
      name: "manage_subagents",
      status: "ok",
      at: "2026-12-03T10:01:00Z",
      input: { Action: "list" },
      output: `Created At: 2026-12-03T10:01:00Z\n${listPayload}`,
    },
  ], { session: { id: "s_1", status: "running" } });

  const byId = new Map(listed.subagents.map((e) => [e.id, e]));
  assert.equal(byId.get(c1).status, "failed");
  assert.match(byId.get(c1).lastOutput, /HTTP 404/);
  assert.equal(byId.get(c2).status, "completed");
  assert.equal(byId.get(c3).status, "stopped");
  assert.equal(byId.get(c4).status, "running");
  assert.equal(byId.get(c4).lastOutput, "running go test");
  assert.equal(listed.runningSubagents, 1);

  const killedAll = sessionActivity([
    ...launches,
    {
      id: "agy-p-5",
      type: "tool",
      name: "manage_subagents",
      status: "ok",
      at: "2026-12-03T10:01:00Z",
      input: { Action: "list" },
      output: listPayload,
    },
    {
      id: "agy-p-6",
      type: "tool",
      name: "manage_subagents",
      status: "ok",
      at: "2026-12-03T10:02:00Z",
      input: { Action: "kill_all" },
    },
  ], { session: { id: "s_1", status: "running" } });

  const byIdAfter = new Map(killedAll.subagents.map((e) => [e.id, e]));
  assert.equal(killedAll.runningSubagents, 0);
  assert.equal(byIdAfter.get(c1).status, "failed");
  assert.equal(byIdAfter.get(c2).status, "completed");
  assert.equal(byIdAfter.get(c4).status, "stopped");
});

test("manage_task kill error with 'task is not running (status: ...)' settles finished tasks", () => {
  const mkTask = (step, tid) => ({
    id: `agy-p-${step}`,
    type: "tool",
    name: "run_command",
    status: "ok",
    at: "2026-12-03T10:00:00Z",
    input: { CommandLine: "sleep 10", IsDaemon: true },
    task: { id: tid, type: "command", background: true, status: "running" },
  });

  const act = sessionActivity([
    mkTask(1, "conv1/task-1"),
    mkTask(2, "conv1/task-2"),
    mkTask(3, "conv1/task-3"),
    mkTask(4, "conv1/task-4"),
    {
      id: "agy-p-10",
      type: "tool",
      name: "manage_task",
      status: "error",
      at: "2026-12-03T10:01:00Z",
      input: { Action: "kill", TaskId: "conv1/task-1" },
      output: "Error: task is not running (status: DONE)",
    },
    {
      id: "agy-p-11",
      type: "tool",
      name: "manage_task",
      status: "error",
      at: "2026-12-03T10:01:01Z",
      input: { Action: "kill", TaskId: "conv1/task-2" },
      output: "Error: task is not running (status: FAILED)",
    },
    {
      id: "agy-p-12",
      type: "tool",
      name: "manage_task",
      status: "error",
      at: "2026-12-03T10:01:02Z",
      input: { Action: "kill", TaskId: "conv1/task-3" },
      output: "Error: task is not running (status: CANCELED)",
    },
    {
      id: "agy-p-13",
      type: "tool",
      name: "manage_task",
      status: "error",
      at: "2026-12-03T10:01:03Z",
      input: { Action: "kill", TaskId: "conv1/task-4" },
      output: "Error: permission denied",
    },
  ], { session: { id: "s_1", status: "running" } });

  const byId = new Map(act.background.map((e) => [e.id, e]));
  assert.equal(byId.get("conv1/task-1").status, "completed");
  assert.equal(byId.get("conv1/task-2").status, "failed");
  assert.equal(byId.get("conv1/task-3").status, "stopped");
  assert.equal(byId.get("conv1/task-4").status, "running");
  assert.equal(act.runningBackground, 1);
});

test("Antigravity SYSTEM_MESSAGE task completion and cancellation notices settle background tasks", () => {
  const mkTask = (step, tid) => ({
    id: `agy-p-${step}`,
    type: "tool",
    name: "run_command",
    status: "ok",
    at: "2026-12-03T10:00:00Z",
    input: { CommandLine: "run", toolSummary: `Task ${step}` },
    output: `Tool is running as a background task with task id: ${tid}`,
  });

  const act = sessionActivity([
    mkTask(1, "conv1/task-1"),
    mkTask(2, "conv1/task-2"),
    mkTask(3, "conv1/task-3"),
    {
      id: "m-1",
      type: "user",
      at: "2026-12-03T10:01:00Z",
      text: [
        "<SYSTEM_MESSAGE>",
        '[Message] sender=conv1/task-1 content=Task id "conv1/task-1" finished with result:',
        "Command exited with code 0.",
        "All green",
        '[Message] sender=conv1/task-2 content=Task id "conv1/task-2" finished with result:',
        "Command exited with code 1.",
        "FAIL pkg/x",
        "</SYSTEM_MESSAGE>",
      ].join("\n"),
    },
    {
      id: "n-1",
      type: "notice",
      at: "2026-12-03T10:02:00Z",
      text: 'Task id "conv1/task-3" was canceled with result:\nStopped by user',
    },
  ], { session: { id: "s_1", status: "running" } });

  const byId = new Map(act.background.map((e) => [e.id, e]));
  assert.equal(byId.get("conv1/task-1").status, "completed");
  assert.equal(byId.get("conv1/task-2").status, "failed");
  assert.equal(byId.get("conv1/task-3").status, "stopped");
  assert.equal(act.runningBackground, 0);
});

test("read_file and foreground run_command mentioning background task id never false-positive", () => {
  const items = [
    {
      id: "agy-p-10",
      type: "tool",
      name: "read_file",
      status: "ok",
      at: "2026-12-05T08:00:00Z",
      input: { Path: "antigravity_tasks.go" },
      output: '// "Tool is running as a background task with task id: conv/task-14"',
    },
    {
      id: "agy-p-11",
      type: "tool",
      name: "run_command",
      status: "ok",
      at: "2026-12-05T08:00:01Z",
      input: { CommandLine: "grep background antigravity_tasks.go" },
      output: "Command exited with code 0.\nline 12: Tool is running as a background task with task id: conv/task-14",
    },
    {
      id: "agy-p-12",
      type: "tool",
      name: "run_command",
      status: "ok",
      at: "2026-12-05T08:00:02Z",
      input: { CommandLine: "go test ./..." },
      output: "Created At: 2026-12-05T08:00:02Z\nTool is running as a background task with task id: conv/task-12",
    },
  ];
  assert.equal(toolActivityKind(items[0]), "");
  assert.equal(toolActivityKind(items[1]), "");
  assert.equal(toolActivityKind(items[2]), "background");
  const act = sessionActivity(items, { session: { id: "s_1", status: "running" } });
  assert.equal(act.background.length, 1);
  assert.equal(act.runningBackground, 1);
  assert.equal(act.background[0].id, "conv/task-12");
});

test("historical manage_task(status) or manage_subagents(list) RUNNING never downgrades a completed task", () => {
  const items = [
    {
      id: "agy-p-554",
      type: "tool",
      name: "run_command",
      status: "ok",
      at: "2026-12-02T02:01:05Z",
      input: { CommandLine: "go test ./...", IsDaemon: true },
      task: { id: "conv/task-554", type: "command", background: true, status: "completed", ended_at: "2026-12-02T02:02:14Z", summary: "ok" },
    },
    {
      id: "agy-p-555",
      type: "tool",
      name: "manage_task",
      status: "ok",
      at: "2026-12-02T02:01:30Z",
      input: { Action: "status", TaskId: "conv/task-554" },
      output: "Task: conv/task-554\nStatus: RUNNING\nLog output:\nstill running",
    },
    {
      id: "agy-p-600",
      type: "tool",
      name: "invoke_subagent",
      status: "ok",
      at: "2026-12-02T02:01:00Z",
      input: { Role: "Auditor", conversation_id: "sub-1" },
      task: { id: "sub-1", type: "agent", background: true, status: "completed", ended_at: "2026-12-02T02:03:00Z" },
    },
    {
      id: "agy-p-601",
      type: "tool",
      name: "manage_subagents",
      status: "ok",
      at: "2026-12-02T02:02:00Z",
      input: { Action: "list" },
      output: JSON.stringify([{ conversationId: "sub-1", state: "running", stateDetail: "reading" }]),
    },
  ];
  const act = sessionActivity(items, { session: { id: "s_1", status: "running" } });
  assert.equal(act.runningBackground, 0);
  assert.equal(act.runningSubagents, 0);
  assert.equal(act.background[0].status, "completed");
  assert.equal(act.subagents[0].status, "completed");
});

test("Gemini CLI subagents/background and Antigravity swarm/run_workflow classify cleanly", () => {
  const items = [
    { id: "g-1", type: "tool", name: "codebase_investigator", status: "running", at: "2026-12-05T08:00:00Z", input: { objective: "Map router" } },
    { id: "g-2", type: "tool", name: "generalist", status: "ok", at: "2026-12-05T08:00:01Z", input: { prompt: "Clean up" } },
    { id: "g-3", type: "tool", name: "run_shell_command", status: "ok", at: "2026-12-05T08:00:02Z", input: { command: "vite", is_background: true } },
    { id: "g-4", type: "tool", name: "run_shell_command", status: "ok", at: "2026-12-05T08:00:03Z", input: { command: "git status" }, output: "Exit Code: 0\nBackground PIDs: (none)" },
    { id: "g-5", type: "tool", name: "run_shell_command", status: "ok", at: "2026-12-05T08:00:04Z", input: { command: "python s.py &" }, output: "Exit Code: 0\nBackground PIDs: 4321" },
    { id: "a-1", type: "tool", name: "run_workflow", status: "running", at: "2026-12-05T08:00:05Z", input: { Description: "Parallel audit" } },
    { id: "a-2", type: "tool", name: "swarm", status: "ok", at: "2026-12-05T08:00:06Z", input: { action: "add", name: "worker-a", brief: "Check UI" } },
    { id: "a-3", type: "tool", name: "swarm", status: "ok", at: "2026-12-05T08:00:07Z", input: { action: "add", name: "worker-b", brief: "Check API" } },
    { id: "a-4", type: "tool", name: "swarm", status: "ok", at: "2026-12-05T08:00:08Z", input: { action: "kill", name: "worker-b" } },
    { id: "a-5", type: "tool", name: "swarm", status: "ok", at: "2026-12-05T08:00:09Z", input: { action: "status" } },
    { id: "a-6", type: "tool", name: "define_subagent", status: "ok", at: "2026-12-05T08:00:10Z", input: { Name: "helper" } },
  ];
  assert.equal(toolActivityKind(items[0]), "subagent");
  assert.equal(toolActivityKind(items[2]), "background");
  assert.equal(toolActivityKind(items[3]), "");
  assert.equal(toolActivityKind(items[4]), "background");
  assert.equal(toolActivityKind(items[5]), "subagent");
  assert.equal(toolActivityKind(items[6]), "subagent");
  assert.equal(toolActivityKind(items[9]), "");
  assert.equal(toolActivityKind(items[10]), "");

  const act = sessionActivity(items, { session: { id: "s_1", status: "running" } });
  assert.equal(act.subagents.length, 5);
  assert.equal(act.runningSubagents, 3); // g-1, a-1, worker-a
  assert.equal(act.background.length, 2); // g-3, g-5 (not g-4)
  assert.equal(act.runningBackground, 2);
});

test("codex.close_agent settles spawned receiver threads and foreground Bash task.background=false is ignored", () => {
  const items = [
    {
      id: "c-fg", type: "tool", name: "Bash", status: "ok", at: "2026-12-06T00:00:00Z",
      input: { command: "echo hi" },
      task: { id: "fg-1", type: "command", background: false, status: "running" },
    },
    {
      id: "x-spawn", type: "tool", name: "spawn_agent", status: "ok", at: "2026-12-06T00:00:01Z",
      input: { description: "Codex Analyst" },
      task: { id: "thr_99", type: "agent", status: "running" },
    },
    {
      id: "x-close", type: "tool", name: "codex.close_agent", status: "ok", at: "2026-12-06T00:00:05Z",
      input: { receivers: ["thr_99"] },
    },
  ];
  assert.equal(toolActivityKind(items[0]), "");
  const act = sessionActivity(items, { session: { id: "s_1", status: "running" } });
  assert.equal(act.background.length, 0);
  assert.equal(act.subagents.length, 1);
  assert.equal(act.runningSubagents, 0);
  assert.equal(act.subagents[0].status, "stopped");
});

test("partitionActivityRows folds settled items when active items exist or settled list is long (T-0409)", () => {
  const rows = [
    { key: "r1", status: "running" },
    { key: "r2", status: "running" },
    { key: "s1", status: "stopped" },
    { key: "s2", status: "completed" },
    { key: "s3", status: "failed" },
  ];
  const withRunning = partitionActivityRows(rows);
  assert.deepEqual(withRunning.visible.map((r) => r.key), ["r1", "r2"]);
  assert.deepEqual(withRunning.folded.map((r) => r.key), ["s1", "s2", "s3"]);

  const manySettled = partitionActivityRows([
    { key: "s1", status: "stopped" },
    { key: "s2", status: "stopped" },
    { key: "s3", status: "stopped" },
    { key: "s4", status: "completed" },
    { key: "s5", status: "completed" },
  ]);
  assert.deepEqual(manySettled.visible.map((r) => r.key), ["s1", "s2", "s3"]);
  assert.deepEqual(manySettled.folded.map((r) => r.key), ["s4", "s5"]);

  const fewSettled = partitionActivityRows([
    { key: "s1", status: "stopped" },
    { key: "s2", status: "completed" },
  ]);
  assert.deepEqual(fewSettled.visible.map((r) => r.key), ["s1", "s2"]);
  assert.deepEqual(fewSettled.folded, []);
});

test("manage_subagents(list) empty/authoritative snapshot, Killed roles fallback, and uppercase SYSTEM_MESSAGE tag stripping (T-0413)", () => {
  const items = [
    {
      id: "inv-1", type: "tool", name: "invoke_subagent", status: "ok", at: "2026-12-06T15:11:39Z",
      input: { Role: "Token Telemetry Engineer", TypeName: "self" },
      task: { id: "agy-parent-713", type: "agent", background: true, status: "running" },
    },
    {
      id: "inv-2", type: "tool", name: "invoke_subagent", status: "ok", at: "2026-12-06T15:11:39Z",
      input: { Role: "Cross-Owner Notify Engineer", TypeName: "self" },
      task: { id: "agy-parent-714", type: "agent", background: true, status: "running" },
    },
    {
      id: "kill-1", type: "tool", name: "manage_subagents", status: "ok", at: "2026-12-06T15:28:22Z",
      input: { Action: "kill", ConversationIds: ["2fd73f44-2feb-4039-9cd1-eeb5e5ff954f"] },
      output: "Successfully killed 1 subagent(s) and their descendants.\nKilled roles: Cross-Owner Notify Engineer",
    },
    {
      id: "list-0", type: "tool", name: "manage_subagents", status: "ok", at: "2026-12-07T05:09:00Z",
      input: { Action: "list" },
      output: "You have 0 active subagent(s):\n[]",
    },
    {
      id: "inv-3", type: "tool", name: "invoke_subagent", status: "ok", at: "2026-12-07T05:10:00Z",
      input: { Role: "Fresh Researcher", TypeName: "research" },
      task: { id: "fresh-conv-3", type: "agent", background: true, status: "running" },
    },
    {
      id: "bg-fail", type: "tool", name: "run_command", status: "ok", at: "2026-12-07T05:00:00Z",
      input: { CommandLine: "go test ./...", toolSummary: "Run tests" },
      task: { id: "conv/task-9", type: "command", background: true, status: "failed", summary: "Command exited with code 1.\n</SYSTEM_MESSAGE>" },
    },
  ];
  const act = sessionActivity(items, { session: { id: "s_1", status: "running" } });
  assert.equal(act.runningSubagents, 1, "only inv-3 launched after list-0 remains running");
  assert.equal(act.subagents.find((e) => e.label === "Cross-Owner Notify Engineer")?.status, "stopped");
  assert.equal(act.subagents.find((e) => e.label === "Token Telemetry Engineer")?.status, "stopped");
  assert.equal(act.subagents.find((e) => e.label === "Fresh Researcher")?.status, "running");
  assert.equal(act.background[0].lastOutput, "Command exited with code 1.");
});

test("antigravity send_message wakes completed/not_active subagent without double counting", () => {
  const cid = "55555555-1111-4222-8333-444444440001";
  const parentId = "55555555-0000-4222-8333-444444440000";
  const items = [
    {
      id: "inv-1", type: "tool", name: "invoke_subagent", status: "ok", at: "2026-12-28T01:00:00Z",
      input: { Role: "Worker", TypeName: "self", conversation_id: cid },
      task: { id: cid, type: "agent", background: true, status: "running", description: "Worker" },
    },
    {
      id: "kill-1", type: "tool", name: "manage_subagents", status: "ok", at: "2026-12-28T01:01:00Z",
      input: { Action: "kill", ConversationIds: [cid] },
    },
    {
      id: "send-self", type: "tool", name: "send_message", status: "ok", at: "2026-12-28T01:02:00Z",
      input: { Recipient: parentId, Message: "ignore self" },
    },
    {
      id: "send-1", type: "tool", name: "send_message", status: "ok", at: "2026-12-28T01:02:05Z",
      input: { Recipient: cid, Message: "continue" },
    },
  ];
  const act = sessionActivity(items, { session: { id: "s_1", status: "running", native_session_id: parentId } });
  assert.equal(act.subagents.length, 1);
  assert.equal(act.runningSubagents, 1);
  assert.equal(act.subagents[0].status, "running");

  // Unmatched send_message without task must never create a standalone subagent.
  const noTask = sessionActivity([
    { id: "send-orphan", type: "tool", name: "send_message", status: "ok", input: { Recipient: "99999999-1111-4222-8333-444444440000" } },
  ], { session: { id: "s_1", status: "running" } });
  assert.equal(noTask.subagents.length, 0);
  assert.equal(noTask.runningSubagents, 0);
});

test("manage_subagents(list=0) does not suppress subsequent send_message wake", () => {
  const cid = "66666666-1111-4222-8333-444444440001";
  const base = [
    {
      id: "inv-1", type: "tool", name: "invoke_subagent", status: "ok", at: "2026-12-28T01:00:00Z",
      input: { Role: "Auditor", TypeName: "self", conversation_id: cid },
      task: { id: cid, type: "agent", background: true, status: "running", description: "Auditor" },
    },
    {
      id: "list-0", type: "tool", name: "manage_subagents", status: "ok", at: "2026-12-28T01:01:00Z",
      input: { Action: "list" },
      output: "You have 0 active subagent(s):\n[]",
    },
    {
      id: "send-1", type: "tool", name: "send_message", status: "ok", at: "2026-12-28T01:02:00Z",
      input: { Recipient: cid, Message: "second pass" },
    },
  ];
  const woken = sessionActivity(base, { session: { id: "s_1", status: "running" } });
  assert.equal(woken.subagents.length, 1);
  assert.equal(woken.runningSubagents, 1);

  const settledAgain = sessionActivity([
    ...base,
    {
      id: "list-1", type: "tool", name: "manage_subagents", status: "ok", at: "2026-12-28T01:03:00Z",
      input: { Action: "list" },
      output: "You have 0 active subagent(s):\n[]",
    },
  ], { session: { id: "s_1", status: "running" } });
  assert.equal(settledAgain.subagents.length, 1);
  assert.equal(settledAgain.runningSubagents, 0);
  assert.equal(settledAgain.subagents[0].status, "stopped");
});

test("DSH inactive task item settles instead of defaulting to running", () => {
  const act = sessionActivity([
    {
      id: "k1", type: "task", at: "2026-12-28T02:00:00Z",
      task: { id: "dsh-agent:alpha", type: "agent", background: true, status: "inactive", description: "alpha" },
    },
  ], { session: { id: "s_dsh", status: "running" } });
  assert.equal(act.subagents.length, 1);
  assert.equal(act.subagents[0].status, "stopped");
  assert.equal(act.runningSubagents, 0);
});

test("Claude SendMessage and Codex send_input do not count as standalone subagents", () => {
  const items = [
    { id: "c-send", type: "tool", name: "SendMessage", status: "ok", input: { to: "ag_missing" } },
    { id: "x-send", type: "tool", name: "codex.send_input", status: "ok", input: { receivers: ["thr_missing"] } },
    { id: "x-resume", type: "tool", name: "resume_agent", status: "ok", input: { resume: "thr_missing" } },
  ];
  for (const it of items) assert.equal(toolActivityKind(it), "");
  const act = sessionActivity(items, { session: { id: "s_1", status: "running" } });
  assert.equal(act.subagents.length, 0);
  assert.equal(act.runningSubagents, 0);
});

test("all providers dispatch and wake matrix parity", () => {
  const agyId = "77777777-1111-4222-8333-444444440001";
  const items = [
    { id: "agy-1", type: "tool", name: "invoke_subagent", status: "ok", input: { Role: "Agy", conversation_id: agyId }, task: { id: agyId, type: "agent", status: "running" } },
    { id: "agy-kill", type: "tool", name: "manage_subagents", status: "ok", input: { Action: "kill_all" } },
    { id: "agy-wake", type: "tool", name: "send_message", status: "ok", input: { Recipient: agyId } },
    { id: "agy-wf", type: "tool", name: "run_workflow", status: "running", input: { Description: "WF" } },
    { id: "agy-sw", type: "tool", name: "swarm", status: "ok", input: { action: "add", name: "sw1" } },
    { id: "agy-def", type: "tool", name: "define_subagent", status: "ok", input: { Name: "def" } },
    { id: "cl-1", type: "tool", name: "Agent", status: "ok", input: { description: "Cl" }, task: { id: "ag_1", type: "agent", status: "running" } },
    { id: "cl-wake", type: "tool", name: "SendMessage", status: "ok", input: { to: "ag_1" } },
    { id: "cx-1", type: "tool", name: "spawn_agent", status: "ok", input: { description: "Cx" }, task: { id: "thr_1", type: "agent", status: "running" } },
    { id: "cx-wake", type: "tool", name: "codex.send_input", status: "ok", input: { receivers: ["thr_1"] } },
    { id: "dsh-inact", type: "task", task: { id: "dsh-agent:old", type: "agent", status: "inactive" } },
  ];
  const act = sessionActivity(items, { session: { id: "s_mix", status: "running" } });
  assert.equal(act.subagents.length, 6); // agy-1, agy-wf, sw1, cl-1, cx-1, dsh-inact
  assert.equal(act.runningSubagents, 5); // all except dsh-inact
});
