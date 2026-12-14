// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import { foldChildSessions, hasNextTurnChanges, sessionParentKey } from "../../ark_studio/web/js/session-model.js";
import { composerAccountChoices, policyAccountLabel } from "../../ark_studio/web/js/model-accounts-model.js";
import { formatSessionOptionLabel, recentSessions } from "../../ark_studio/web/js/session-sidebar-model.js";

test("composerAccountChoices defaults to Settings policy and lists server + accounts", () => {
  const t = (key, vars = {}) => {
    if (key === "session.composer.account_policy_named") return `Follow settings (${vars.label})`;
    if (key === "session.composer.account_policy") return "Follow settings policy";
    if (key === "model_accounts.option.server") return "Server default";
    return key;
  };
  const preset = {
    default_account: "ma_team",
    account_options: [
      { id: "ma_team", label: "Team", ready: true, kind: "google", email: "a@b.c" },
      { id: "ma_key", label: "Key", ready: false, reason: "key_missing" },
    ],
  };
  assert.equal(policyAccountLabel(preset, t), "Team");
  const rows = composerAccountChoices(preset, t);
  assert.equal(rows.length, 4);
  assert.equal(rows[0].value, "");
  assert.equal(rows[0].label, "Follow settings (Team)");
  assert.equal(rows[1].value, "server");
  assert.equal(rows[2].value, "ma_team");
  assert.equal(rows[2].disabled, false);
  assert.equal(rows[3].value, "ma_key");
  assert.equal(rows[3].disabled, true);
  assert.deepEqual(composerAccountChoices({ account_options: [] }, t), []);
});

test("foldChildSessions folds stopped children while auto-expanding families with active children (T-0609)", () => {
  const sessions = [
    { id: "main_1", status: "running", last_activity_at: "2026-12-02T01:00:00Z" },
    { id: "sub_1", parent_id: "main_1", status: "running", last_activity_at: "2026-12-02T01:02:00Z" },
    { id: "fork_1", forked_from: "main_1", status: "stopped", last_activity_at: "2026-12-02T01:01:00Z" },
    { id: "nested_fork", forked_from: "fork_1", status: "stopped", last_activity_at: "2026-12-02T01:01:30Z" },
    { id: "orphan_sub", parent_id: "deleted_parent", status: "stopped", last_activity_at: "2026-12-02T00:50:00Z" },
    { id: "main_2", status: "stopped", last_activity_at: "2026-12-02T00:40:00Z" },
    { id: "stopped_sub", parent_id: "main_2", status: "stopped", last_activity_at: "2026-12-02T00:41:00Z" },
  ];
  assert.equal(sessionParentKey(sessions[1]), "main_1");
  assert.equal(sessionParentKey(sessions[2]), "main_1");

  const folded = foldChildSessions(sessions, sessions, { selectedId: "main_1" });
  assert.deepEqual(folded.roots.map((s) => s.id), ["main_1", "orphan_sub", "main_2"]);
  // main_1 has running child sub_1 -> auto-expanded; main_2 only has stopped_sub -> stays folded!
  assert.equal(folded.autoExpanded.has("main_1"), true);
  assert.equal(folded.autoExpanded.has("main_2"), false);
  const kids = folded.childrenByRoot.get("main_1");
  assert.equal(kids.length, 3);
  assert.equal(kids[0].session.id, "sub_1");
  assert.equal(kids[0].relation, "subagent");
  assert.ok(kids.some((k) => k.session.id === "fork_1" && k.relation === "fork"));
  assert.ok(kids.some((k) => k.session.id === "nested_fork" && k.relation === "fork"));

  // Selecting a stopped child auto-expands its root family.
  const selectedChild = foldChildSessions(sessions, sessions, { selectedId: "stopped_sub" });
  assert.equal(selectedChild.autoExpanded.has("main_2"), true);

  // Searching matching a child auto-expands its root and keeps the root present.
  const searched = foldChildSessions([sessions[6]], sessions, { query: "stopped_sub" });
  assert.deepEqual(searched.roots.map((s) => s.id), ["main_2"]);
  assert.equal(searched.autoExpanded.has("main_2"), true);

  // Explicit subagents filter stays flat.
  const subOnly = foldChildSessions([sessions[1], sessions[4]], sessions, { filter: "subagents" });
  assert.equal(subOnly.roots.length, 2);
  assert.equal(subOnly.childrenByRoot.size, 0);
});

test("recentSessions shows active running children under their parent while hiding stopped children unless open (T-0609)", () => {
  const sessions = [
    { id: "m1", status: "running", last_activity_at: "2026-12-02T01:00:00Z" },
    { id: "c1", parent_id: "m1", status: "running", last_activity_at: "2026-12-02T01:05:00Z" },
    { id: "f1", forked_from: "m1", status: "stopped", last_activity_at: "2026-12-02T01:04:00Z" },
    { id: "m2", status: "stopped", last_activity_at: "2026-12-02T00:55:00Z" },
  ];
  assert.deepEqual(recentSessions(sessions, 30, "m1").map((s) => s.id), ["m1", "c1", "m2"]);
  assert.deepEqual(recentSessions(sessions, 30, "f1").map((s) => s.id), ["m1", "c1", "m2", "f1"]);
  assert.equal(formatSessionOptionLabel(sessions[0], "Main", { activeMark: "● " }), "● Main");
  assert.equal(formatSessionOptionLabel(sessions[1], "Child", { activeMark: "● " }), "↳ ● Child");
});

test("hasNextTurnChanges detects provider, account, model, effort and access overrides", () => {
  const base = {
    platform: "antigravity",
    model_account: "ma_1",
    model: "gemini-4-carbon",
    effort: "medium",
    access_mode: "full_access",
  };
  assert.equal(hasNextTurnChanges(base, { ...base }), false);
  assert.equal(hasNextTurnChanges(base, { ...base, platform: "codex" }), true);
  assert.equal(hasNextTurnChanges(base, { ...base, model: "gemini-4-neon" }), true);
  assert.equal(hasNextTurnChanges(base, { ...base, effort: "high" }), true);
  assert.equal(hasNextTurnChanges(base, { ...base, model_account: "ma_2" }), true);
  assert.equal(hasNextTurnChanges(base, { ...base, model_account: "server" }), true);
  assert.equal(hasNextTurnChanges(base, { ...base, model_account: "", account_explicit: true }), true);
  assert.equal(hasNextTurnChanges({ ...base, model_account: "" }, { ...base, model_account: "server" }), false);
});
