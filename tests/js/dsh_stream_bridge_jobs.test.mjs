// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";

import { createJobTracker } from "../../ark_studio/server/internal/sessions/dsh_stream_bridge.mjs";
import { sessionActivity } from "../../ark_studio/web/js/session-activity-model.js";

function recorder() {
  const events = [];
  const tracker = createJobTracker(event => events.push(event));
  return { events, tracker };
}

test("DSH job tracker forwards only background jobs and settles them", () => {
  const { events, tracker } = recorder();
  // A normal foreground command: DSH registers and settles a job internally,
  // but neither event may reach ARK as a background task.
  tracker.rememberCall("call_fg", { command: "git status", description: "Check tree" });
  tracker.onJobRegistered({
    jobId: "bash-fg",
    kind: "bash",
    label: "git status",
    startedAt: 1000,
    toolCall: { callId: "call_fg", rootCallId: "call_fg" },
  });
  tracker.onJobSettled({ jobId: "bash-fg", status: "completed", detail: "exit code: 0" });
  tracker.onToolResult("call_fg", "?? run.log\n");
  assert.deepEqual(events, []);

  // A run_in_background job surfaces at registration and settles on job/settled.
  tracker.rememberCall("call_bg", {
    command: "python3 verify_e2e.py > run.log 2>&1",
    description: "Start E2E in background",
    run_in_background: true,
  });
  tracker.onJobRegistered({
    jobId: "bash-5b1adc4231da44d5",
    kind: "bash",
    label: "python3 verify_e2e.py > run.log 2>&1",
    startedAt: 2000,
    toolCall: { callId: "call_bg", rootCallId: "call_bg" },
  });
  tracker.onToolResult("call_bg", "started background job bash-5b1adc4231da44d5");
  tracker.onJobSettled({
    jobId: "bash-5b1adc4231da44d5",
    kind: "bash",
    label: "python3 verify_e2e.py > run.log 2>&1",
    startedAt: 2000,
    finishedAt: 2500,
    status: "completed",
    cause: "producer",
    detail: "exit code: 0",
    producerReported: true,
    toolCall: { callId: "call_bg", rootCallId: "call_bg" },
  });
  assert.equal(events.length, 2);
  assert.deepEqual(events[0], {
    type: "job",
    phase: "registered",
    jobId: "bash-5b1adc4231da44d5",
    kind: "bash",
    label: "python3 verify_e2e.py > run.log 2>&1",
    startedAt: 2000,
    toolCall: { callId: "call_bg", rootCallId: "call_bg" },
  });
  assert.deepEqual(events[1], {
    type: "job",
    phase: "settled",
    jobId: "bash-5b1adc4231da44d5",
    kind: "bash",
    label: "python3 verify_e2e.py > run.log 2>&1",
    startedAt: 2000,
    toolCall: { callId: "call_bg", rootCallId: "call_bg" },
    finishedAt: 2500,
    status: "completed",
    cause: "producer",
    detail: "exit code: 0",
    producerReported: true,
  });
});

test("DSH job tracker surfaces a promoted foreground call and its settlement", () => {
  const { events, tracker } = recorder();
  tracker.rememberCall("call_fg2", { command: "sleep 60; tail -25 run.log", description: "Wait" });
  tracker.onJobRegistered({
    jobId: "bash-8e6701cfb026448b",
    kind: "bash",
    label: "sleep 60; tail -25 run.log",
    startedAt: 3000,
    toolCall: { callId: "call_fg2", rootCallId: "call_fg2" },
  });
  assert.equal(events.length, 0, "foreground registration must wait for promotion");
  tracker.onToolResult(
    "call_fg2",
    "[still running after 30000ms; moved to background job bash-8e6701cfb026448b]",
  );
  assert.equal(events.length, 1);
  assert.equal(events[0].phase, "registered");
  assert.equal(events[0].jobId, "bash-8e6701cfb026448b");
  tracker.onJobSettled({ jobId: "bash-8e6701cfb026448b", status: "killed", cause: "kill", detail: "signal: SIGTERM" });
  assert.equal(events.length, 2);
  assert.equal(events[1].phase, "settled");
  assert.equal(events[1].status, "killed");
  assert.equal(events[1].cause, "kill");
});

test("DSH job tracker teardown settles active background jobs once", () => {
  const { events, tracker } = recorder();
  tracker.rememberCall("call_t", { command: "sleep 300", run_in_background: true });
  tracker.onJobRegistered({
    jobId: "bash-71c0311c761a4d36",
    kind: "bash",
    label: "sleep 300",
    startedAt: 4000,
    toolCall: { callId: "call_t", rootCallId: "call_t" },
  });
  tracker.onToolResult("call_t", "started background job bash-71c0311c761a4d36");
  tracker.settleActiveTeardown();
  assert.equal(events.length, 2);
  assert.equal(events[1].phase, "settled");
  assert.equal(events[1].status, "killed");
  assert.equal(events[1].cause, "teardown");
  assert.equal(events[1].jobId, "bash-71c0311c761a4d36");
  tracker.settleActiveTeardown();
  tracker.onJobSettled({ jobId: "bash-71c0311c761a4d36", status: "completed" });
  assert.equal(events.length, 2, "teardown settlement must not be emitted twice");
});

test("DSH job_kill input job_id settles the background activity entry", () => {
  const runningItems = [
    {
      id: "dsh-call_bg_1",
      type: "tool",
      name: "bash",
      status: "ok",
      at: "2026-12-19T08:00:01Z",
      input: { command: "sleep 300", description: "Wait", run_in_background: true },
      task: {
        id: "bash-71c0311c761a4d36",
        type: "command",
        background: true,
        status: "running",
        started_at: "2026-12-19T08:00:01Z",
      },
    },
  ];
  const running = sessionActivity(runningItems, { session: { id: "s_dsh", status: "running" } });
  assert.equal(running.runningBackground, 1);
  const killed = sessionActivity([
    ...runningItems,
    {
      id: "dsh-call_kill",
      type: "tool",
      name: "job_kill",
      status: "ok",
      at: "2026-12-19T08:00:05Z",
      input: { job_id: "bash-71c0311c761a4d36" },
    },
  ], { session: { id: "s_dsh", status: "running" } });
  assert.equal(killed.runningBackground, 0);
  assert.equal(killed.background[0].status, "stopped");
});
