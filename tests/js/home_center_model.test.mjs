// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/home_center_model.test.mjs
// Home as the message center (home-center-model.js).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const source = await readFile(new URL("../../ark_studio/web/js/home-center-model.js", import.meta.url), "utf8");
const module = new vm.SourceTextModule(source, { identifier: "home-center-model.js" });
await module.link(() => { throw new Error("home-center-model must stay dependency-free"); });
await module.evaluate();
const m = module.namespace;
const plain = (v) => JSON.parse(JSON.stringify(v));

const units = [
  { uid: "T-1", tags: ["branch:grasp/sim2real", "p1"] },
  { uid: "T-2", tags: ["branch:grasp/reward"] },
  { uid: "D-3", tags: [] },
];
const input = {
  needs: [
    { uid: "D-3", type: "decision", status: "open", updated_at: "2026-11-27T10:00:00Z", branches: ["grasp/reward"] },
    { uid: "T-1", type: "task", status: "review", review_since: "2026-11-28T09:00:00Z", branches: [] },
  ],
  assigned: [{ batch: "b1", by: "bob", units: [{ uid: "T-2", title: "Reward shaping", new: true, since: "2026-11-28T08:00:00Z" }, { uid: "T-1" }] }],
  replies: [{ key: "c:9", uid: "T-1", at: "2026-11-28T07:00:00Z", new: true }, { key: "c:8", uid: "T-2", new: false },
    { key: "m:7", kind: "mention", uid: "T-2", at: "2026-11-28T05:00:00Z", new: true }],
  sessions: [{ id: "s1", key: "s:s1", state: "approval", task_ref: "T-2", at: "2026-11-28T06:00:00Z", new: true }],
  linesOf: m.unitLinesIndex(units),
  isNew: (item) => item.uid === "D-3",
};

test("unitLinesIndex reads branch tags", () => {
  assert.deepEqual(plain([...m.unitLinesIndex(units)]), [["T-1", ["grasp/sim2real"]], ["T-2", ["grasp/reward"]]]);
});

test("centerEntries: five kinds, mentions with replies, lines from the unit, read replies left out", () => {
  const list = m.centerEntries(input);
  assert.deepEqual(list.map((e) => [e.key, e.kind, e.sub, e.branches, e.new]), [
    ["n:D-3", "decision", "", ["grasp/reward"], true],
    ["n:T-1", "review", "", ["grasp/sim2real"], false],
    ["a:T-2", "assigned", "", ["grasp/reward"], true],
    ["c:9", "reply", "", ["grasp/sim2real"], true],
    ["m:7", "reply", "mention", ["grasp/reward"], true],
    ["s:s1", "session", "approval", ["grasp/reward"], true],
  ]);
});

test("counts, filter, sort and by-kind groups", () => {
  const list = m.sortEntries(m.centerEntries(input));
  const c = m.entryCounts(list);
  assert.equal(c.all, 6);
  assert.equal(c.review, 1);
  assert.equal(c.assigned, 1);
  assert.equal(c.reply, 2);
  assert.equal(c.mention, 1);
  assert.equal(c.new, 5);
  assert.equal(c.review_new, 0);
  assert.equal(c.assigned_new, 1);
  assert.deepEqual(m.filterEntries(list, "reply").map((e) => e.key), ["c:9", "m:7"]);
  assert.equal(m.filterEntries(list, "bogus").length, 6);
  assert.deepEqual(list.map((e) => e.key), ["n:D-3", "n:T-1", "a:T-2", "c:9", "m:7", "s:s1"]);
  assert.deepEqual(m.groupEntriesByKind(list).map((g) => [g.kind, g.items.length]), [["decision", 1], ["review", 1], ["assigned", 1], ["reply", 2], ["session", 1]]);
});

test("prefs and j / k stepping", () => {
  assert.equal(m.normalizeKind("review"), "review");
  assert.equal(m.normalizeKind("x"), "all");
  assert.equal(m.normalizeMode("kind"), "kind");
  assert.equal(m.normalizeMode(""), "line");
  assert.equal(m.stepIndex(-1, 1, 3), 0);
  assert.equal(m.stepIndex(-1, -1, 3), 2);
  assert.equal(m.stepIndex(2, 1, 3), 2);
  assert.equal(m.stepIndex(0, -1, 3), 0);
  assert.equal(m.stepIndex(0, 1, 0), -1);
});

test("filterByNeedsFilter: all groups for needs, line and type for the rest", () => {
  const list = m.centerEntries(input);
  const needsValues = (item, group) => (group === "branch" ? (item.branches.length ? item.branches : [""]) : group === "kind" ? [item.type === "decision" ? "decision" : "review"] : [item.type || ""]);
  assert.equal(m.filterByNeedsFilter(list, {}, needsValues).length, 6);
  // Hide the reward line: the decision (own line), the assignment, the mention and the session go.
  assert.deepEqual(m.filterByNeedsFilter(list, { branch: ["grasp/reward"] }, needsValues).map((e) => e.key), ["n:T-1", "c:9"]);
  // Hide decisions (种类): only the decision goes; the kind group does not apply to replies.
  assert.deepEqual(m.filterByNeedsFilter(list, { kind: ["decision"] }, needsValues).map((e) => e.key), ["n:T-1", "a:T-2", "c:9", "m:7", "s:s1"]);
});

test("centerEntries hides completed (done/completed) subagent sessions from Research Lines", () => {
  const list = m.centerEntries({
    ...input,
    sessions: [
      { id: "s1", key: "s:s1", state: "approval", task_ref: "T-2", at: "2026-11-28T06:00:00Z", new: true },
      { id: "s2", key: "s:s2", state: "waiting", task_ref: "T-2", at: "2026-11-28T06:30:00Z", new: true },
      { id: "s3", key: "s:s3", state: "done", task_ref: "T-1", at: "2026-11-28T07:00:00Z", new: true },
      { id: "s4", key: "s:s4", state: "completed", task_ref: "T-1", at: "2026-11-28T07:30:00Z", new: true },
    ],
  });
  const sessKeys = list.filter((e) => e.kind === "session").map((e) => e.key);
  assert.deepEqual(sessKeys, ["s:s1", "s:s2"]);
});
