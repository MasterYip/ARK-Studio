// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/schedules_model.test.mjs
// Settings › Lines and Settings › Scheduled tasks (schedules-model.js).
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  validPrefix, suggestionRows, applyBatches, scheduleLabel, taskFromForm, formFor, runStatus, runSuggestionState, projectKeyState, enableToggle, taskBlocked, parseTokenLimit, MAX_SCHEDULE_TOKENS,
  TARGET_KINDS, needsProjectKey, roadmapProposalSourceKind, roadmapProposalCopyKeys,
  roadmapProposalDiff, roadmapHighlightForView,
  ROADMAP_SCHEDULE_TEMPLATES, configuredRoadmapTasks, pickPrimaryRoadmapTask,
  isAnyRoadmapTaskRunning, findLatestRoadmapRun,
} from "../../ark_studio/web/js/schedules-model.js";
import { resolveSettingsTab, settingsTabScope } from "../../ark_studio/web/js/settings-tabs.js";

test("line prefix", () => {
  for (const ok of ["branch", "line", "track_2", "a-b"]) assert.equal(validPrefix(ok), true, ok);
  for (const bad of ["", "Line", "1line", "needs", "marker", "a b", "x".repeat(25)]) assert.equal(validPrefix(bad), false, bad);
});

const answer = {
  inherit: [
    { uid: "T-0001", title: "Task", status: "done", tags: ["line:frontend"], via: ["TP-0005"] },
    { uid: "D-0011", title: "Both", tags: ["line:graph", "line:ops"], via: ["TP-0015", "TP-0007"] },
    { uid: "X-1", tags: [] },
  ],
  new_lines: [{ root: { uid: "Q-1", title: "Goal" }, name: "goal", tag: "line:goal", units: ["T-2", "T-3"], include_root: ["Q-1"] }],
};

test("suggestions become reviewable rows", () => {
  const rows = suggestionRows(answer);
  assert.deepEqual(rows.map((r) => [r.key, r.units, r.tags, r.count]), [
    ["i:T-0001", ["T-0001"], ["line:frontend"], 1],
    ["i:D-0011", ["D-0011"], ["line:graph", "line:ops"], 1],
    ["n:line:goal", ["Q-1", "T-2", "T-3"], ["line:goal"], 3],
  ]);
  assert.equal(rows[0].reason, "TP-0005");
  assert.deepEqual(suggestionRows({}), []);
});

test("applying rows: one update per unit, batched", () => {
  const rows = suggestionRows(answer);
  const one = applyBatches(rows);
  assert.equal(one.length, 1);
  assert.deepEqual(one[0].updates.find((u) => u.unit === "D-0011").tags_add, ["line:graph", "line:ops"]);
  assert.equal(one[0].updates.length, 5);
  assert.equal(applyBatches(rows, 2).length, 3);
  assert.deepEqual(applyBatches([]), []);
});

test("task form: defaults, validation, templates and saved tasks", () => {
  const tpl = { id: "branch-tags", name: "维护线标签", prompt: "p", mode: "suggest", schedule: { kind: "daily", at: "07:00", tz_offset: 480 } };
  const fresh = formFor(tpl, 60);
  assert.equal(fresh.id, "");
  assert.equal(fresh.template, "branch-tags");
  assert.equal(fresh.tz_offset, 60); // a new task uses this browser's zone
  assert.equal(fresh.mode, "suggest");
  const { task, errors } = taskFromForm(fresh);
  assert.deepEqual(errors, []);
  assert.deepEqual(task.schedule, { kind: "daily", tz_offset: 60, at: "07:00" });
  assert.equal(task.max_tokens, 0); // blank means unlimited
  const saved = formFor({ ...tpl, id: "st_1", owner: "ana", enabled: false });
  assert.equal(saved.id, "st_1");
  assert.equal(saved.tz_offset, 480);
  assert.equal(taskFromForm(saved).task.id, "st_1");
  assert.deepEqual(taskFromForm({ kind: "hours", every: 0 }).errors, ["name", "prompt", "every"]);
  assert.deepEqual(taskFromForm({ name: "n", prompt: "p", kind: "weekly", at: "7:00" }).errors, ["at"]);
  assert.equal(taskFromForm({ name: "n", prompt: "p", kind: "weekly", at: "08:00", weekday: 9 }).task.schedule.weekday, 6);
});

test("token limits accept compact M units, blank means unlimited, and malformed/over-cap inputs fail closed", () => {
  assert.equal(parseTokenLimit("2M"), 2000000);
  assert.equal(parseTokenLimit("1.5 M"), 1500000);
  assert.equal(parseTokenLimit("500K"), 500000);
  assert.equal(parseTokenLimit("0"), 0);
  assert.equal(parseTokenLimit(""), 0);
  assert.equal(MAX_SCHEDULE_TOKENS, 5_000_000);
  const ok = taskFromForm({ name: "x", prompt: "p", at: "07:00", max_tokens: "2M" });
  assert.deepEqual(ok.errors, []);
  assert.equal(ok.task.max_tokens, 2000000);
  for (const bad of ["100,000", "50k tokens", "-5000", "1e5", "abc", "2MM", "0.4"]) {
    assert.equal(parseTokenLimit(bad), null, bad);
    const res = taskFromForm({ name: "x", prompt: "p", at: "07:00", max_tokens: bad });
    assert.deepEqual(res.errors, ["max_tokens"], bad);
  }
  assert.deepEqual(taskFromForm({ name: "x", prompt: "p", at: "07:00", max_tokens: "10M" }).errors, ["max_tokens"]);
  assert.deepEqual(taskFromForm({ name: "x", prompt: "p", at: "07:00", max_tokens: "2M" }, { max_tokens: 400000 }).errors, ["max_tokens"]);
  assert.deepEqual(taskFromForm({ name: "x", prompt: "p", at: "07:00", max_steps: "-1" }).errors, ["max_steps"]);
  assert.deepEqual(taskFromForm({ name: "x", prompt: "p", at: "07:00", max_steps: "1.5" }).errors, ["max_steps"]);
  assert.deepEqual(taskFromForm({ name: "x", prompt: "p", at: "07:00", max_writes: "-5" }).errors, ["max_writes"]);
  assert.deepEqual(taskFromForm({ name: "x", prompt: "p", at: "07:00", max_writes: "999" }).errors, ["max_writes"]);
});

test("schedule labels and statuses", () => {
  const t = (key, vars) => `${key}|${JSON.stringify(vars || {})}`;
  assert.match(scheduleLabel({ kind: "daily", at: "07:00", tz_offset: 480 }, t), /UTC\+8/);
  assert.match(scheduleLabel({ kind: "daily", at: "07:00", tz_offset: -330 }, t), /UTC-5:30/);
  assert.match(scheduleLabel({ kind: "hours", every: 6 }, t), /"n":6/);
  assert.equal(runStatus({}), "never");
  assert.equal(runStatus({ last_status: "failed" }), "failed");
  assert.equal(runStatus({ last_status: "ok", running_since: "x" }), "running");
  assert.equal(runSuggestionState({ mode: "suggest", status: "ok", can_apply_roadmap: true, proposal_summary: "建议更新路线图：2 行、4 个点", review: "F-1" }).kind, "roadmap_ready");
  assert.equal(runSuggestionState({ mode: "suggest", status: "ok", can_apply_roadmap: true, applied_at: "2026-12-19T06:00:00Z", applied_revision: 3 }).kind, "roadmap_applied");
  assert.equal(runSuggestionState({ mode: "suggest", status: "stopped", stopped: "steps", proposals: 0 }).kind, "empty_stopped");
  assert.equal(runSuggestionState({ mode: "suggest", status: "ok", proposals: 0 }).kind, "empty");
  assert.equal(runSuggestionState({ mode: "apply", status: "ok", proposals: 0 }).kind, "none");
});

test("Settings tabs for lines and scheduled tasks", () => {
  assert.deepEqual(resolveSettingsTab("lines"), { tab: "lines", section: "", view: "" });
  assert.deepEqual(resolveSettingsTab("schedules"), { tab: "schedules", section: "", view: "" });
  assert.equal(settingsTabScope("schedules"), "project");
});

test("the On switch is disabled without a project Assistant key", () => {
  assert.deepEqual(enableToggle({ ready: true, reason: "", env: "DEEPSEEK_API_KEY" }, true), { disabled: false, checked: true, hint: "" });
  assert.deepEqual(enableToggle({ ready: true }, false), { disabled: false, checked: false, hint: "" });
  // No usable key: disabled and off, even for a task saved as on.
  for (const reason of ["no_env", "not_allowed", "unset"]) {
    assert.deepEqual(enableToggle({ ready: false, reason, env: "X" }, true), { disabled: true, checked: false, hint: `schedule.needs_key.${reason}` });
  }
  assert.equal(enableToggle({ ready: false, reason: "odd" }, true).hint, "schedule.needs_key.no_env");
  const state = projectKeyState({ ready: false, reason: "unset", env: "DEEPSEEK_API_KEY" });
  assert.deepEqual(state, { ready: false, reason: "unset", env: "DEEPSEEK_API_KEY", hint: "schedule.needs_key.unset" });
  assert.equal(projectKeyState(undefined).ready, true);
  // A task that is on waits for the key; one that is off is just off.
  assert.equal(taskBlocked({ enabled: true, blocked: "no_project_key" }), true);
  assert.equal(taskBlocked({ enabled: false, blocked: "no_project_key" }), false);
  assert.equal(taskBlocked({ enabled: true }), false);
});

test("coding-session heartbeat targets bypass project Assistant key and preserve guardrails", () => {
  assert.deepEqual(TARGET_KINDS, ["assistant", "session"]);
  assert.equal(needsProjectKey("assistant"), true);
  assert.equal(needsProjectKey("session"), false);
  assert.deepEqual(enableToggle({ ready: false, reason: "no_env" }, true, "session"), { disabled: false, checked: true, hint: "" });
  assert.deepEqual(enableToggle({ ready: false, reason: "no_env" }, false, "session"), { disabled: false, checked: false, hint: "" });
  assert.equal(taskBlocked({ enabled: true, target_kind: "session", blocked: "no_project_key" }), false);
  assert.equal(runStatus({ last_status: "skipped" }), "skipped");
  assert.equal(runStatus({ last_status: "queued" }), "queued");
  assert.equal(runSuggestionState({ mode: "suggest", status: "skipped" }).kind, "none");
  assert.equal(runSuggestionState({ mode: "suggest", status: "queued" }).kind, "none");
  const f = formFor({
    id: "roadmap-heartbeat", name: "Roadmap heartbeat", prompt: "check",
    target_kind: "session", platform: "codex", session_id: "s_1", task_ref: "T-0758",
    skip_when_idle: true, max_daily_runs: 4, max_daily_usd: 2.5, coalesce_window_sec: 30,
    schedule: { kind: "hours", every: 12 },
  }, 480);
  const { task, errors } = taskFromForm(f);
  assert.deepEqual(errors, []);
  assert.equal(task.target_kind, "session");
  assert.equal(task.platform, "codex");
  assert.equal(task.session_id, "s_1");
  assert.equal(task.task_ref, "T-0758");
  assert.equal(task.skip_when_idle, true);
  assert.equal(task.max_daily_runs, 4);
  assert.equal(task.max_daily_usd, 2.5);
  assert.equal(task.coalesce_window_sec, 30);
});

test("the schedules panel wires the switch and the way to Assistant (project)", async () => {
  const { readFile } = await import("node:fs/promises");
  const src = await readFile(new URL("../../ark_studio/web/js/views/settings-lines.js", import.meta.url), "utf8");
  assert.match(src, /enableToggle\(projectKey, form\.enabled, form\.target_kind\)/);
  assert.match(src, /disabled: toggle\.disabled \? true : undefined/);
  assert.match(src, /openSettingsAt\?\.\(PROJECT_ASSISTANT_SECTION\)/);
  assert.match(src, /PROJECT_ASSISTANT_SECTION = "projectAssistant"/);
  assert.deepEqual(resolveSettingsTab("projectAssistant"), { tab: "agents", section: "projectAssistant", view: "" });
  assert.equal(settingsTabScope("budgets"), "project");
  assert.equal(settingsTabScope("webhooks"), "project");
  for (const lang of ["en", "zh"]) {
    const dict = await readFile(new URL(`../../ark_studio/web/js/i18n-${lang}.js`, import.meta.url), "utf8");
    for (const key of ["schedule.status.blocked", "schedule.status.skipped", "schedule.status.queued", "schedule.saved_by",
      "schedule.needs_key.no_env", "schedule.needs_key.not_allowed", "schedule.needs_key.unset", "schedule.needs_key.admin",
      "schedule.open_project_assistant", "schedule.target.session", "schedule.guard.skip_idle"]) {
      assert.ok(dict.includes(`"${key}":`), `${lang}: ${key}`);
    }
    assert.ok(!dict.includes('"schedule.runs_as":'), lang);
  }
});

test("roadmapProposalSourceKind and copy keys classify schedule, agent, assistant and legacy payloads", () => {
  assert.equal(roadmapProposalSourceKind({ source_kind: "schedule", task: "st_1" }), "schedule");
  assert.equal(roadmapProposalSourceKind({ source_kind: "agent", task: "s_abc" }), "agent");
  assert.equal(roadmapProposalSourceKind({ source_kind: "assistant", task: "owner" }), "assistant");
  assert.equal(roadmapProposalSourceKind({ source_kind: " AGENT " }), "agent");
  // Legacy fallback without source_kind.
  assert.equal(roadmapProposalSourceKind({ task: "s_20261221abc" }), "agent");
  assert.equal(roadmapProposalSourceKind({ task: "st_roadmap" }), "schedule");
  assert.equal(roadmapProposalSourceKind({}), "schedule");
  assert.equal(roadmapProposalSourceKind(null), "schedule");

  assert.deepEqual(roadmapProposalCopyKeys({ source_kind: "schedule" }), {
    sourceKind: "schedule",
    subtitle: "schedule.roadmap_review_subtitle",
    staleWarning: "schedule.roadmap_stale_warning",
    rerunHint: "schedule.roadmap_rerun_hint",
    retired: "schedule.roadmap_retired",
  });
  assert.deepEqual(roadmapProposalCopyKeys({ source_kind: "agent" }), {
    sourceKind: "agent",
    subtitle: "schedule.roadmap_review_subtitle_agent",
    staleWarning: "schedule.roadmap_stale_warning_agent",
    rerunHint: "schedule.roadmap_rerun_hint_agent",
    retired: "schedule.roadmap_retired_agent",
  });
  assert.deepEqual(roadmapProposalCopyKeys({ source_kind: "assistant" }), {
    sourceKind: "assistant",
    subtitle: "schedule.roadmap_review_subtitle_assistant",
    staleWarning: "schedule.roadmap_stale_warning_assistant",
    rerunHint: "schedule.roadmap_rerun_hint_assistant",
    retired: "schedule.roadmap_retired_assistant",
  });
});

test("roadmapProposalDiff and roadmapHighlightForView isolate added vs removed points and lanes per view", () => {
  const both = {
    current: {
      roadmap: {
        goal: "Old",
        lanes: [{ id: "l1", name: "Main" }, { id: "l_old", name: "Old lane" }],
        points: [{ id: "p1", lane: "l1" }, { id: "p_old", lane: "l_old" }],
      },
    },
    proposed: {
      roadmap: {
        goal: "New",
        lanes: [{ id: "l1", name: "Main" }, { id: "l_new", name: "New lane" }],
        points: [{ id: "p1", lane: "l1" }, { id: "p_new", lane: "l_new" }],
      },
    },
  };
  const diff = roadmapProposalDiff(both);
  assert.equal(diff.hasChanges, true);
  assert.deepEqual([...diff.addedPointIds], ["p_new"]);
  assert.deepEqual([...diff.removedPointIds], ["p_old"]);
  assert.deepEqual([...diff.addedLaneIds], ["l_new"]);
  assert.deepEqual([...diff.removedLaneIds], ["l_old"]);

  const propHl = roadmapHighlightForView(both, "proposed");
  assert.deepEqual([...propHl.addedPointIds], ["p_new"]);
  assert.deepEqual([...propHl.addedLaneIds], ["l_new"]);
  assert.equal(propHl.removedPointIds, undefined);

  const curHl = roadmapHighlightForView(both, "current");
  assert.deepEqual([...curHl.removedPointIds], ["p_old"]);
  assert.deepEqual([...curHl.removedLaneIds], ["l_old"]);
  assert.equal(curHl.addedPointIds, undefined);

  // Add-only proposal: proposed highlights additions, current has no removals.
  const addOnly = {
    current: { roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
    proposed: { roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }, { id: "p2" }] } },
  };
  assert.deepEqual([...roadmapHighlightForView(addOnly, "proposed").addedPointIds], ["p2"]);
  assert.equal(roadmapHighlightForView(addOnly, "current"), null);

  // Remove-only proposal: current highlights removals, proposed has no additions.
  const removeOnly = {
    current: { roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }, { id: "p2" }] } },
    proposed: { roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
  };
  assert.deepEqual([...roadmapHighlightForView(removeOnly, "current").removedPointIds], ["p2"]);
  assert.equal(roadmapHighlightForView(removeOnly, "proposed"), null);

  // Identical points and lanes (even with goal wording change): no highlights.
  const noDiff = {
    current: { roadmap: { goal: "Old goal", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
    proposed: { roadmap: { goal: "New goal", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
  };
  assert.equal(roadmapProposalDiff(noDiff).hasChanges, false);
  assert.equal(roadmapHighlightForView(noDiff, "current"), null);
  assert.equal(roadmapHighlightForView(noDiff, "proposed"), null);

  // Missing current roadmap (first-time proposal): all proposed items are added.
  const fresh = {
    current: { roadmap: null },
    proposed: { roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ id: "p1" }] } },
  };
  assert.deepEqual([...roadmapHighlightForView(fresh, "proposed").addedPointIds], ["p1"]);
  assert.deepEqual([...roadmapHighlightForView(fresh, "proposed").addedLaneIds], ["l1"]);
  assert.equal(roadmapHighlightForView(fresh, "current"), null);

  // Fallback key when points lack explicit id.
  const noId = {
    current: { roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ lane: "l1", date: "2026-12-01", label: "Keep" }, { lane: "l1", date: "2026-12-02", label: "Drop" }] } },
    proposed: { roadmap: { goal: "G", lanes: [{ id: "l1" }], points: [{ lane: "l1", date: "2026-12-01", label: "Keep" }, { lane: "l1", date: "2026-12-03", label: "Add" }] } },
  };
  assert.deepEqual([...roadmapProposalDiff(noId).addedPointIds], ["l1|2026-12-03|Add"]);
  assert.deepEqual([...roadmapProposalDiff(noId).removedPointIds], ["l1|2026-12-02|Drop"]);
  assert.equal(roadmapProposalDiff(null).hasChanges, false);
  assert.equal(roadmapHighlightForView({}, "proposed"), null);
});

test("configuredRoadmapTasks matches templates case-insensitively, sorts stably, detects running, and gates project key", () => {
  assert.deepEqual(ROADMAP_SCHEDULE_TEMPLATES, ["roadmap", "roadmap-heartbeat", "line-roadmaps"]);
  assert.deepEqual(configuredRoadmapTasks(null), []);
  assert.deepEqual(configuredRoadmapTasks({ tasks: [{ id: "st_1", template: "branch-tags", enabled: true }] }), []);
  assert.equal(pickPrimaryRoadmapTask({ tasks: [] }), null);

  // Template matching (trimmed & lowercased), disabled-but-runnable when key is ready, and stable sort.
  const readyPayload = {
    project_key: { ready: true, reason: "", env: "DEEPSEEK_API_KEY" },
    tasks: [
      { id: "st_off1", name: "Off roadmap", template: " ROADMAP ", enabled: false, target_kind: "assistant" },
      { id: "st_other", name: "Orphans", template: "orphans", enabled: true },
      { id: "st_off2", name: "Off legacy", template: "Line-Roadmaps", enabled: false, target_kind: "assistant" },
      { id: "st_on1", name: "Heartbeat", template: " Roadmap-Heartbeat ", enabled: true, target_kind: "session" },
      { id: "st_on2", name: "Main roadmap", template: "roadmap", enabled: true, target_kind: "assistant" },
    ],
    runs: [],
  };
  const readyList = configuredRoadmapTasks(readyPayload);
  assert.deepEqual(readyList.map((item) => item.id), ["st_on1", "st_on2", "st_off1", "st_off2"]);
  assert.deepEqual(readyList.map((item) => item.template), ["roadmap-heartbeat", "roadmap", "roadmap", "line-roadmaps"]);
  assert.deepEqual(readyList.map((item) => item.canRun), [true, true, true, true]);
  assert.equal(pickPrimaryRoadmapTask(readyPayload).id, "st_on1");

  // Missing project key: enabled+runnable (session) sorts before enabled+blocked (assistant), then disabled.
  const missingKeyPayload = {
    project_key: { ready: false, reason: "unset", env: "DEEPSEEK_API_KEY" },
    tasks: [
      { id: "st_off_asst", name: "Off assistant", template: "roadmap", enabled: false, target_kind: "assistant" },
      { id: "st_on_asst", name: "On assistant", template: "roadmap", enabled: true, target_kind: "assistant" },
      { id: "st_off_sess", name: "Off session", template: "roadmap-heartbeat", enabled: false, target_kind: "session" },
      { id: "st_on_sess", name: "On session", template: "roadmap-heartbeat", enabled: true, target_kind: "session" },
    ],
    runs: [],
  };
  const gated = configuredRoadmapTasks(missingKeyPayload);
  assert.deepEqual(gated.map((item) => item.id), ["st_on_sess", "st_on_asst", "st_off_asst", "st_off_sess"]);
  assert.equal(gated[0].canRun, true);
  assert.equal(gated[0].targetKind, "session");
  assert.equal(gated[0].blockedReason, "");
  assert.equal(gated[0].blockedHint, "");
  assert.equal(gated[1].canRun, false);
  assert.equal(gated[1].blockedReason, "unset");
  assert.equal(gated[1].blockedHint, "schedule.needs_key.unset");
  assert.equal(gated[1].blockedEnv, "DEEPSEEK_API_KEY");
  assert.equal(gated[2].canRun, false);
  assert.equal(gated[3].canRun, true, "disabled session heartbeat task still bypasses project key");

  // Running detection: task.running_since, task.state.running_since (Go payload), and schedules.runs.
  const runningByTop = configuredRoadmapTasks({
    tasks: [{ id: "st_a", template: "roadmap", enabled: true, running_since: "2026-12-24T09:00:00Z" }],
  });
  assert.equal(runningByTop[0].running, true);
  assert.equal(isAnyRoadmapTaskRunning(runningByTop), true);

  const runningByState = configuredRoadmapTasks({
    tasks: [{ id: "st_b", template: "roadmap", enabled: true, state: { running_since: "2026-12-24T09:00:00Z" } }],
  });
  assert.equal(runningByState[0].running, true);

  const runningByRuns = configuredRoadmapTasks({
    tasks: [{ id: "st_c", template: "roadmap", enabled: true, state: {} }],
    runs: [{ id: "sr_9", task: "st_c", status: "running", started_at: "2026-12-24T09:05:00Z" }],
  });
  assert.equal(runningByRuns[0].running, true);
  assert.equal(isAnyRoadmapTaskRunning({ tasks: [{ id: "st_c", template: "roadmap", enabled: true }], runs: [{ id: "sr_9", task: "st_c", status: "running" }] }), true);
  assert.equal(isAnyRoadmapTaskRunning(readyList), false);
});

test("findLatestRoadmapRun selects newest timestamp even when older pending proposal is prepended", () => {
  const payload = {
    tasks: [
      { id: "st_rm", template: "roadmap", enabled: true },
      { id: "st_other", template: "orphans", enabled: true },
    ],
    runs: [
      // Synthetic pending proposal prepended first by server (older started_at).
      { id: "sr_old_pending", task: "st_rm", status: "ok", started_at: "2026-12-20T08:00:00Z", can_apply_roadmap: true },
      { id: "sr_other_newest", task: "st_other", status: "ok", started_at: "2026-12-24T12:00:00Z" },
      { id: "sr_new_run", task: "st_rm", status: "failed", error: "timeout", started_at: "2026-12-24T10:00:00Z" },
    ],
  };
  assert.equal(findLatestRoadmapRun(payload, "st_rm").id, "sr_new_run");
  assert.equal(findLatestRoadmapRun(payload).id, "sr_new_run");
  assert.equal(findLatestRoadmapRun(payload, "st_missing"), null);
  assert.equal(findLatestRoadmapRun({ tasks: [], runs: [] }), null);
});
