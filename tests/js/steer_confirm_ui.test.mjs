// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0784/T-0785: sidebar/workspace steer confirmation visibility and
// cross-project route consistency.
// Run: node --test tests/js/steer_confirm_ui.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { pendingSteerItems, steerUptakeLabel, steerPanelItems, steerCanResend, steerRetryKey, steerCanAct }
  from "../../ark_studio/web/js/session-steer-uptake.js";

const WEB = new URL("../../ark_studio/web/js/", import.meta.url);

test("delivered not_confirmed is visible, labeled and resendable in both views", () => {
  const base = { status: "delivered", uptake: "mid_turn", uptake_source: "stream" };
  const nc = { id: "st_nc", ...base, confirm: "not_confirmed", text: "use the cache" };
  const legacy = { id: "st_old", ...base, confirm: "unknown", text: "legacy steer" };
  assert.equal(steerUptakeLabel(nc), "received mid-turn (inferred) · not confirmed");
  assert.equal(steerUptakeLabel({ status: "delivered", confirm: "not_confirmed" }), "not confirmed");
  assert.equal(steerUptakeLabel(legacy), "received mid-turn (inferred) · not confirmed");
  for (const item of [nc, legacy]) {
    assert.equal(steerCanResend(item), true);
    assert.equal(steerCanAct(item), true);
    assert.equal(steerRetryKey(item), "session.steer.resend");
  }
  const session = { platform: "claude", steer_queue: [
    nc, legacy,
    { id: "st_wait", ...base, confirm: "pending" },
    { id: "st_confirmed", ...base, confirm: "confirmed", uptake_at: "2026-12-16T10:00:00Z" },
  ] };
  assert.deepEqual(pendingSteerItems(session).map((item) => item.id), ["st_nc", "st_old", "st_wait"]);
  assert.deepEqual(steerPanelItems(session, Date.parse("2026-12-19T00:00:00Z")).map((item) => item.id),
    ["st_nc", "st_old", "st_wait"]);
});

test("non-Claude sessions show only queued and failed steers, not delivered confirmation records", () => {
  const session = { platform: "dsh", steer_queue: [
    { id: "st_wait", status: "queued", text: "next" },
    { id: "st_fail", status: "failed", text: "retry" },
    { id: "st_legacy", status: "delivered", confirm: "unknown", uptake: "new_turn", text: "legacy" },
    { id: "st_plain", status: "delivered", channel: "stdin", text: "plain" },
  ] };
  assert.deepEqual(pendingSteerItems(session).map((item) => item.id), ["st_wait", "st_fail"]);
  assert.deepEqual(steerPanelItems(session, Date.parse("2026-12-19T00:00:00Z")).map((item) => item.id), ["st_wait", "st_fail"]);
});

test("sidebar keeps the delivered state label next to Resend; workspace routes steer mutations per project", () => {
  const sidebar = readFileSync(new URL("session-sidebar.js", WEB), "utf8");
  const workspace = readFileSync(new URL("session-workspace.js", WEB), "utf8");
  assert.match(sidebar, /item\.status === "delivered" \? steerUptakeLabel\(item, withT\)/);
  assert.match(sidebar, /sendQueuedNow\(session\.id, item\.id, \{ project: sessionProjectId\(session\) \}\)/);
  assert.match(sidebar, /removeQueuedSteer\(session\.id, item\.id, \{ project: sessionProjectId\(session\) \}\)/);
  // Workspace (all-projects) steer mutations use the session's owning project.
  assert.match(workspace, /sessionApiFor\(sessionProjectId\(session\)\)\.sessionRemoveSteer\(/);
  assert.match(workspace, /sessionApiFor\(sessionProjectId\(session\)\)\.sessionUpdateSteer\(/);
  assert.match(workspace, /sessionApiFor\(sessionProjectId\(session\)\)\.sessionReorderSteer\(/);
  assert.match(workspace, /sendQueuedNow\(session\.id, item\.id, \{ project: sessionProjectId\(session\) \}\)/);
  assert.doesNotMatch(workspace, /api\.session(?:Remove|Update|Reorder)Steer\(/);
});
