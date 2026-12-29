// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";

import { createSubagentTracker } from "../../ark_studio/server/internal/sessions/dsh_stream_bridge.mjs";
import { sessionActivity } from "../../ark_studio/web/js/session-activity-model.js";

function recorder() {
  const events = [];
  const tracker = createSubagentTracker(event => events.push(event));
  return { events, tracker };
}

test("DSH subagent tracker forwards catalog and settlement notices without list_agents", () => {
  const { events, tracker } = recorder();
  tracker.onCatalog({
    version: 3,
    childId: "child-alpha",
    name: "alpha",
    label: "Alpha task",
    mode: "continuable",
  });
  assert.deepEqual(events, [{
    type: "subagent",
    phase: "registered",
    childId: "child-alpha",
    name: "alpha",
    label: "Alpha task",
    mode: "continuable",
  }]);

  // The parent's durable subagent-settled user message settles the child even
  // when no Cordis lifecycle edge was observed (e.g. listener attached late).
  tracker.onUserMessage({
    role: "user",
    source: {
      kind: "subagent-settled",
      form: "notice",
      summary: "Background subagent alpha finished and will do no further work unless you send it more.",
      stopReason: "completed",
      senderSessionId: "child-alpha",
    },
    content: [{ type: "text", text: "Background subagent alpha finished." }],
  });
  assert.equal(events.length, 2);
  assert.deepEqual(events[1], {
    type: "subagent",
    phase: "settled",
    childId: "child-alpha",
    name: "alpha",
    stopReason: "completed",
    source: "notice",
    summary: "Background subagent alpha finished and will do no further work unless you send it more.",
  });
});

test("DSH subagent tracker dedupes lifecycle end against its settlement notice and tracks stays-running", () => {
  const { events, tracker } = recorder();
  // The initial subagent/start fires before the catalog append: no start event
  // is emitted because the tool_call/tool_result already marks the task running.
  tracker.onStart({ id: "child-beta", parentSessionId: "root" });
  assert.deepEqual(events, []);
  tracker.onCatalog({ childId: "child-beta", name: "beta", label: "Beta task", mode: "continuable" });
  tracker.onStart({ id: "child-beta" });
  tracker.onCatalog({ childId: "child-gamma", name: "gamma", label: "Gamma task", mode: "continuable" });
  tracker.onEnd({ id: "child-beta", stopReason: "error" });
  // Lifecycle edge gives the immediate finish signal; its notice is the same
  // settlement and must not emit a second event.
  tracker.onUserMessage({ source: { kind: "subagent-settled", senderSessionId: "child-beta", stopReason: "error" } });
  // Unrelated/descendant sessions are ignored.
  tracker.onEnd({ id: "child-nested", stopReason: "completed" });
  assert.deepEqual(events.map(e => `${e.phase}:${e.childId}:${e.source ?? ""}`), [
    "registered:child-beta:",
    "started:child-beta:",
    "registered:child-gamma:",
    "settled:child-beta:lifecycle",
  ]);
  assert.equal(events[3].name, "beta");
  assert.equal(events[3].stopReason, "error");

  // Reactivating a continuable child emits started and clears the dedupe;
  // gamma has never settled and stays active.
  tracker.onStart({ id: "child-beta" });
  tracker.onEnd({ id: "child-beta", stopReason: "completed" });
  tracker.onUserMessage({ source: { kind: "subagent-settled", senderSessionId: "child-beta", stopReason: "completed" } });
  assert.equal(events.filter(e => e.phase === "settled").length, 2);
  assert.equal(events.filter(e => e.childId === "child-gamma" && e.phase === "settled").length, 0);
});

test("DSH subagent tracker teardown settles active children once", () => {
  const { events, tracker } = recorder();
  tracker.onCatalog({ childId: "child-a", name: "alpha", mode: "continuable" });
  tracker.onCatalog({ childId: "child-b", name: "beta", mode: "continuable" });
  tracker.onEnd({ id: "child-b", stopReason: "completed" });
  tracker.onStart({ id: "child-a" });
  const before = events.length;
  tracker.settleActiveTeardown();
  assert.equal(events.length, before + 1);
  assert.deepEqual(events.at(-1), {
    type: "subagent",
    phase: "settled",
    childId: "child-a",
    name: "alpha",
    source: "teardown",
    stopReason: "aborted",
  });
  tracker.settleActiveTeardown();
  assert.equal(events.length, before + 1);
});

test("settled DSH subagent task statuses stop counting as running in activity", () => {
  const items = [
    {
      id: "dsh-call_alpha", type: "tool", name: "subagent", status: "ok", at: "2026-12-19T08:00:00Z",
      input: { name: "alpha", description: "Alpha task" },
      task: { id: "dsh-agent:alpha", type: "agent", status: "completed", started_at: "2026-12-19T08:00:00Z", ended_at: "2026-12-19T08:00:05Z" },
    },
    {
      id: "dsh-call_beta", type: "tool", name: "subagent", status: "ok", at: "2026-12-19T08:00:00Z",
      input: { name: "beta", description: "Beta task" },
      task: { id: "dsh-agent:beta", type: "agent", status: "running", started_at: "2026-12-19T08:00:00Z" },
    },
    {
      id: "dsh-call_gamma", type: "tool", name: "subagent", status: "ok", at: "2026-12-19T08:00:00Z",
      input: { name: "gamma", description: "Gamma task" },
      task: { id: "dsh-agent:gamma", type: "agent", status: "failed", started_at: "2026-12-19T08:00:00Z", ended_at: "2026-12-19T08:00:06Z" },
    },
  ];
  const running = sessionActivity(items, { session: { id: "s_dsh", status: "running" } });
  assert.equal(running.runningSubagents, 1);
  assert.equal(running.subagents.find(e => e.label === "Alpha task").status, "completed");
  assert.equal(running.subagents.find(e => e.label === "Gamma task").status, "failed");
  assert.equal(running.subagents.find(e => e.label === "Beta task").status, "running");

  // Stopping the parent session settles the remaining running child.
  const stopped = sessionActivity(items, { session: { id: "s_dsh", status: "stopped", ended_at: "2026-12-19T08:01:00Z" } });
  assert.equal(stopped.runningSubagents, 0);
  assert.equal(stopped.subagents.find(e => e.label === "Beta task").status, "stopped");
});

test("DSH subagent tracker seedCatalog silently preserves catalog across cold resume", () => {
  const { events, tracker } = recorder();
  tracker.seedCatalog({ childId: "child-cold", name: "alpha", label: "Alpha", mode: "continuable" });
  assert.deepEqual(events, [], "seedCatalog must not emit synthetic registered/running events");
  tracker.onStart({ id: "child-cold" });
  tracker.onEnd({ id: "child-cold", stopReason: "inactive" });
  assert.deepEqual(events, [
    { type: "subagent", phase: "started", childId: "child-cold", name: "alpha" },
    { type: "subagent", phase: "settled", childId: "child-cold", name: "alpha", source: "lifecycle", stopReason: "inactive" },
  ]);
});
