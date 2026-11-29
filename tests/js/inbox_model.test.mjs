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
  assert.deepEqual(d, { project: "prj_a", parent: "T-0001", line: "branch:slam", type: "task", title: "Read LIO-SAM", agent: "mine" });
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
