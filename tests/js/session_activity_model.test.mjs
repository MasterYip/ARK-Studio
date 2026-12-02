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
