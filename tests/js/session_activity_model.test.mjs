import test from "node:test";
import assert from "node:assert/strict";
import { sessionActivity, toolActivityKind, isWatcherEntry } from "../../ark_studio/web/js/session-activity-model.js";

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
