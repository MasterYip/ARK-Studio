// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/session_steer_uptake.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { steerUptakeLabel, steerPanelItems, steerToastKey, steerCanResend, steerRetryKey, isLongSteerText, UPTAKE_SHOWN_MS }
  from "../../ark_studio/web/js/session-steer-uptake.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";

const now = Date.parse("2026-12-16T10:10:00Z");
const iso = (ms) => new Date(ms).toISOString();

test("uptake labels: mid-turn, new turn, pending, inferred; none for other harnesses", () => {
  assert.equal(steerUptakeLabel({ status: "delivered", uptake: "mid_turn", uptake_source: "transcript" }), "received mid-turn");
  assert.equal(steerUptakeLabel({ status: "delivered", uptake: "new_turn", uptake_source: "transcript" }), "received as a new turn");
  assert.equal(steerUptakeLabel({ status: "delivered", uptake: "mid_turn", uptake_source: "stream" }), "received mid-turn (inferred)");
  assert.equal(steerUptakeLabel({ status: "delivered", uptake: "pending" }), "delivered · waiting for the agent to take it in");
  // No uptake (Codex, ACP, one-shot): the caller keeps "delivered".
  assert.equal(steerUptakeLabel({ status: "delivered", channel: "stdin" }), "");
  assert.equal(steerUptakeLabel({ status: "queued", uptake: "pending" }), "");
  // The app translator wins; unknown keys fall back to English.
  const zh = { "session.steer.uptake_mid_turn": "已在本轮中途接收" };
  assert.equal(steerUptakeLabel({ status: "delivered", uptake: "mid_turn", uptake_source: "transcript" }, { t: (k) => zh[k] || k }), "已在本轮中途接收");
});

test("the panel keeps pending and recently settled steers", () => {
  const session = { platform: "claude", steer_queue: [
    { id: "q", status: "queued" },
    { id: "f", status: "failed" },
    { id: "p", status: "delivered", uptake: "pending" },
    { id: "recent", status: "delivered", uptake: "mid_turn", uptake_at: iso(now - 30_000) },
    { id: "old", status: "delivered", uptake: "new_turn", uptake_at: iso(now - UPTAKE_SHOWN_MS - 1) },
    { id: "plain", status: "delivered", channel: "stdin" },
  ] };
  assert.deepEqual(steerPanelItems(session, now).map((s) => s.id), ["q", "f", "p", "recent"]);
  assert.deepEqual(steerPanelItems({}, now), []);
});

test("toast after sending", () => {
  assert.equal(steerToastKey({ status: "delivered", uptake: "pending" }), "session.toast.steer_delivered_pending");
  assert.equal(steerToastKey({ status: "delivered" }), "session.toast.steer_delivered");
  assert.equal(steerToastKey({ status: "queued" }), "session.toast.steer_queued");
  assert.equal(steerToastKey({ status: "failed" }), "session.toast.steer_failed");
});

test("every uptake key is translated in English", () => {
  for (const key of ["session.steer.uptake_pending", "session.steer.uptake_mid_turn", "session.steer.uptake_new_turn",
    "session.steer.uptake_inferred", "session.toast.steer_delivered_pending", "model_accounts.form.steer_hold",
    "session.steer.confirmed", "session.steer.not_confirmed", "session.steer.resend_queued", "session.steer.resend",
    "model_accounts.form.steer_hold_hint"]) {
    assert.ok(EN[key], key);
  }
});

// T-0741 (D-0619): confirmation labels and the Resend button.
test("confirmation: label, panel and the Resend button", () => {
  const base = { status: "delivered", uptake: "mid_turn", uptake_source: "transcript" };
  assert.equal(steerUptakeLabel({ ...base, confirm: "confirmed" }), "received mid-turn · confirmed");
  assert.equal(steerUptakeLabel({ ...base, confirm: "not_confirmed" }), "received mid-turn · not confirmed");
  assert.equal(steerUptakeLabel({ ...base, confirm: "resend_queued" }), "received mid-turn · resend queued for the next turn");
  assert.equal(steerUptakeLabel({ ...base, confirm: "pending" }), "received mid-turn");
  const zh = { "session.steer.uptake_mid_turn": "已在本轮中途接收", "session.steer.not_confirmed": "未确认" };
  assert.equal(steerUptakeLabel({ ...base, confirm: "not_confirmed" }, { t: (k) => zh[k] || k }), "已在本轮中途接收 · 未确认");
  // Resend only for a delivered, not-confirmed steer; Retry for a failed one.
  assert.equal(steerCanResend({ ...base, confirm: "not_confirmed" }), true);
  assert.equal(steerCanResend({ ...base, confirm: "confirmed" }), false);
  assert.equal(steerCanResend({ status: "failed", confirm: "not_confirmed" }), false);
  assert.equal(steerRetryKey({ ...base, confirm: "not_confirmed" }), "session.steer.resend");
  assert.equal(steerRetryKey({ status: "failed" }), "session.steer.retry");
  assert.equal(steerRetryKey({ status: "queued" }), null);
  assert.equal(steerRetryKey({ ...base, confirm: "unknown" }), "session.steer.resend"); // legacy unconfirmed value
  // Unsettled or not-confirmed steers stay in the panel however old.
  const old = iso(now - UPTAKE_SHOWN_MS - 1);
  const session = { platform: "claude", steer_queue: [
    { id: "nc", ...base, uptake_at: old, confirm: "not_confirmed" },
    { id: "wait", ...base, uptake_at: old, confirm: "pending" },
    { id: "rq", ...base, uptake_at: old, confirm: "resend_queued" },
    { id: "ok", ...base, uptake_at: old, confirm: "confirmed" },
    { id: "lost", ...base, uptake_at: old, confirm: "unknown" },
  ] };
  assert.deepEqual(steerPanelItems(session, now).map((s) => s.id), ["nc", "wait", "rq", "lost"]);
  // Confirmation state without uptake still renders ("not confirmed"), never blank.
  assert.equal(steerUptakeLabel({ status: "delivered", confirm: "not_confirmed" }), "not confirmed");
  assert.equal(steerUptakeLabel({ status: "delivered", confirm: "resend_queued" }), "resend queued for the next turn");
});

test("isLongSteerText flags texts over maxChars or maxLines", () => {
  assert.equal(isLongSteerText(null), false);
  assert.equal(isLongSteerText(undefined), false);
  assert.equal(isLongSteerText(""), false);
  assert.equal(isLongSteerText("short follow-up"), false);
  assert.equal(isLongSteerText("a".repeat(160)), false);
  assert.equal(isLongSteerText("a".repeat(161)), true);
  assert.equal(isLongSteerText("one\ntwo\nthree"), false);
  assert.equal(isLongSteerText("one\ntwo\nthree\nfour"), true);
  assert.equal(isLongSteerText("one\r\ntwo\r\nthree"), false);
  assert.equal(isLongSteerText("one\r\ntwo\r\nthree\r\nfour"), true);
  assert.equal(isLongSteerText("123456", { maxChars: 5 }), true);
  assert.equal(isLongSteerText("a\nb", { maxLines: 1 }), true);
});
