// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Inbox model (web/js/inbox-model.js).
import test from "node:test";
import assert from "node:assert/strict";

import * as M from "../../ark_studio/web/js/inbox-model.js";

const items = [
  { id: "inb_1", title: "Read LIO-SAM", body: "paper", source: "infohub", status: "proposed", received_at: "2026-11-28T01:00:00+00:00",
    kind: "task", proposal: { project: "prj_a", parent: "T-0001", line: "branch:slam", type: "task", title: "Read LIO-SAM", agent: "mine", confidence: 0.9 } },
  { id: "inb_2", title: "Lunch", body: "", source: "wechat", status: "pending", received_at: "2026-11-28T03:00:00+00:00", kind: "note" },
  { id: "inb_3", title: "Old", source: "infohub", status: "filed", filed_project: "prj_b", received_at: "2026-11-27T00:00:00+00:00" },
  { id: "inb_4", title: "Known project", source: "api", status: "pending", project: "prj_b", received_at: "2026-11-28T02:00:00+00:00", kind: "event" },
];

test("open items and filters", () => {
  assert.equal(M.isOpen(items[0]), true);
  assert.equal(M.isOpen(items[2]), false);
  assert.deepEqual(M.filterItems(items).map((x) => x.id), ["inb_2", "inb_4", "inb_1", "inb_3"]);
  assert.deepEqual(M.filterItems(items, { source: "infohub" }).map((x) => x.id), ["inb_1", "inb_3"]);
  assert.deepEqual(M.filterItems(items, { project: "prj_b" }).map((x) => x.id), ["inb_4", "inb_3"]);
  assert.deepEqual(M.filterItems(items, { query: "PAPER" }).map((x) => x.id), ["inb_1"]);
});

test("only open items with a known project can be accepted as proposed", () => {
  assert.deepEqual(M.acceptable(items).map((x) => x.id), ["inb_1", "inb_4"]);
});

test("the edit form starts from the proposal and sends only changes", () => {
  const d = M.draftFor(items[0]);
  assert.deepEqual(d, { project: "prj_a", parent: "T-0001", line: "branch:slam", type: "task", title: "Read LIO-SAM", agent: "mine",
    session: "", provider: "" });
  assert.deepEqual(M.acceptBody(items[0], d), {});
  assert.deepEqual(M.acceptBody(items[0], { ...d, parent: "", title: " Read it " }), { parent: "", title: "Read it" });
  const plain = M.draftFor(items[3]);
  assert.equal(plain.project, "prj_b");
  assert.equal(plain.type, "milestone");
  assert.deepEqual(M.acceptBody(items[1], { ...M.draftFor(items[1]), project: "prj_a" }), { project: "prj_a" });
});

test("confidence levels, badge and links", () => {
  assert.equal(M.confidenceLevel(0.95), "high");
  assert.equal(M.confidenceLevel(0.6), "medium");
  assert.equal(M.confidenceLevel(0.2), "low");
  assert.equal(M.confidenceLevel("x"), "low");
  assert.equal(M.badgeText(0), "");
  assert.equal(M.badgeText(7), "7");
  assert.equal(M.badgeText(140), "99+");
  assert.equal(M.linkedItem("?inbox=inb_0a1b"), "inb_0a1b");
  assert.equal(M.linkedItem("?inbox=../etc"), "");
  assert.equal(M.linkedItem(""), "");
});

test("source names and counts", () => {
  assert.equal(M.sourceName("infohub"), "InfoHub");
  assert.equal(M.sourceName("feishu"), "Feishu");
  assert.equal(M.sourceName("custom"), "custom");
  assert.equal(M.sourceName(""), "API");
  assert.deepEqual(M.sourceCounts(items), { infohub: 2, wechat: 1, api: 1 });
});

test("confidence as a percent and the threshold slider", () => {
  assert.equal(M.confidencePercent(0.72), 72);
  assert.equal(M.confidencePercent(0.855), 86);
  assert.equal(M.confidencePercent(1.4), 100);
  assert.equal(M.confidencePercent(-1), 0);
  assert.equal(M.confidencePercent(undefined), null);
  assert.equal(M.confidencePercent("x"), null);
  assert.deepEqual(M.THRESHOLD, { min: 40, max: 100, step: 5, default: 80 });
  assert.equal(M.thresholdPercent(0.85), 85);
  assert.equal(M.thresholdPercent(0.4), 40);
  assert.equal(M.thresholdPercent(1), 100);
  assert.equal(M.thresholdPercent("60"), 60);
  assert.equal(M.thresholdPercent(0.2), 40); // the slider starts at 40%
  assert.equal(M.thresholdPercent(0.83), 85); // steps of 5
  assert.equal(M.thresholdPercent(undefined), 80);
});

test("what auto-apply does with a proposal", () => {
  const on = { auto_apply: true, threshold: 0.85 };
  assert.equal(M.autoOutcome({ confidence: 0.9, by: "assistant" }, on), "auto");
  assert.equal(M.autoOutcome({ confidence: 0.85, by: "assistant" }, on), "auto");
  assert.equal(M.autoOutcome({ confidence: 0.849, by: "assistant" }, on), "below");
  assert.equal(M.autoOutcome({ confidence: 1, by: "assistant", session: "new" }, on), "manual");
  assert.equal(M.autoOutcome({ by: "assistant", unrelated: true }, on), "manual");
  assert.deepEqual(M.acceptable([{ status: "proposed", project: "p", proposal: { unrelated: true } }]), []);
  assert.equal(M.autoOutcome({ confidence: 0.72, by: "assistant" }, on), "below");
  assert.equal(M.autoOutcome({ confidence: 0.72, by: "assistant" }, { auto_apply: true, threshold: 0.7 }), "auto");
  assert.equal(M.autoOutcome({ confidence: 0.99, by: "heuristic" }, on), "rule");
  assert.equal(M.autoOutcome({ confidence: 0.99, by: "assistant" }, { auto_apply: false, threshold: 0.4 }), "off");
  assert.equal(M.autoOutcome(null, on), "");
});

test("sessions of a project and the proposed session", () => {
  const sessions = [
    { id: "s_old00001", project: "prj_a", title: "Old", status: "stopped", active: false, last_activity_at: "2026-11-27T00:00:00Z" },
    { id: "s_run00001", project: "prj_a", title: "SandBox", platform: "claude", platform_label: "Claude Code", status: "running", active: true, last_activity_at: "2026-11-26T00:00:00Z" },
    { id: "s_oth00001", project: "prj_b", title: "Other", status: "idle", active: true },
  ];
  assert.deepEqual(M.sessionsFor(sessions, "prj_a").map((s) => s.id), ["s_run00001", "s_old00001"]);
  assert.deepEqual(M.sessionsFor(sessions, "prj_c"), []);
  const live = M.proposedSession({ session: "s_run00001", session_title: "stale title", session_status: "idle" }, sessions);
  assert.equal(live.title, "SandBox");
  assert.equal(live.status, "running");
  assert.equal(live.platform_label, "Claude Code");
  assert.equal(live.gone, false);
  const gone = M.proposedSession({ session: "s_gone0001", session_title: "Closed one", session_platform: "codex" }, sessions);
  assert.equal(gone.title, "Closed one");
  assert.equal(gone.gone, true);
  assert.equal(M.proposedSession({ session: "new" }, sessions), null);
  assert.equal(M.proposedSession({}, sessions), null);
});

test("the session field in the accept form", () => {
  const item = { ...items[0], proposal: { ...items[0].proposal, session: "s_run00001" } };
  const d = M.draftFor(item);
  assert.equal(d.session, "s_run00001");
  assert.deepEqual(M.acceptBody(item, d), {});
  // Another session, a new one with a provider, or none.
  assert.deepEqual(M.acceptBody(item, { ...d, session: "s_old00001" }), { session: "s_old00001" });
  assert.deepEqual(M.acceptBody(item, { ...d, session: "new", provider: "codex" }), { session: "new", provider: "codex" });
  assert.deepEqual(M.acceptBody(item, { ...d, session: "" }), { session: "" });
});

test("badge: coloured while unread, grey once read but still open, hidden when nothing is open", () => {
  assert.deepEqual(M.badgeState(3, 5), { state: "new", n: 3, text: "3" });
  assert.deepEqual(M.badgeState(0, 5), { state: "seen", n: 5, text: "5" });
  assert.deepEqual(M.badgeState(0, 0), { state: "", n: 0, text: "" });
  assert.equal(M.badgeState(0, 120).text, "99+");
});

test("read state of one item", () => {
  assert.equal(M.readState({ status: "pending", seen: false }), "new");
  assert.equal(M.readState({ status: "proposed", seen: true }), "seen");
  assert.equal(M.readState({ status: "filed", seen: false }), "");
  assert.equal(M.readState({ status: "rejected", seen: true }), "");
});

test("a suggestion says why it is not the Assistant's answer", () => {
  assert.equal(M.issueText(null), null);
  assert.equal(M.issueText({ by: "assistant" }), null);
  assert.equal(M.issueText({ issue: { code: "spaceship" } }), null);
  assert.deepEqual(M.issueText({ by: "assistant", issue: { code: "model_error", detail: "timed out", kept: true } }),
    { key: "inbox.issue.model_error", vars: { detail: "timed out" }, kept: true });
  assert.deepEqual(M.issueText({ by: "heuristic", issue: { code: "no_model" } }),
    { key: "inbox.issue.no_model", vars: { detail: "" }, kept: false });
  assert.equal(M.issueText({ issue: { code: "line_missing", detail: "RUA" } }).vars.detail, "RUA");
  assert.equal(M.reasonKey({ reason_code: "note" }), "inbox.reason.note");
  assert.equal(M.reasonKey({ reason: "free text" }), "");
});

test("kept, partial and new-line suggestions are never automatic", () => {
  const on = { auto_apply: true, threshold: 0.5 };
  assert.equal(M.autoOutcome({ confidence: 0.9, by: "assistant", new_line: true }, on), "manual");
  assert.equal(M.autoOutcome({ confidence: 0.9, by: "assistant", issue: { code: "model_error" } }, on), "manual");
  assert.equal(M.autoOutcome({ confidence: 0.9, by: "heuristic", issue: { code: "no_model" } }, on), "rule");
});

test("every issue and reason key has a text in both languages", async () => {
  const { ZH } = await import("../../ark_studio/web/js/i18n-zh.js");
  const { EN } = await import("../../ark_studio/web/js/i18n-en.js");
  const keys = ["no_model", "model_error", "no_answer", "rejected", "line_missing", "parent_missing", "kept"].map((c) => `inbox.issue.${c}`)
    .concat(["words", "only", "note"].map((c) => `inbox.reason.${c}`), ["inbox.new_line", "inbox.marker.manual", "inbox.again_running"]);
  for (const k of keys) {
    assert.ok(ZH[k], `zh ${k}`);
    assert.ok(EN[k], `en ${k}`);
  }
  assert.match(ZH["inbox.issue.line_missing"], /\{detail\}/);
  assert.match(EN["inbox.issue.model_error"], /\{detail\}/);
});
