// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Own writes vs. changes from elsewhere (web/js/live-sync-model.js).
import test from "node:test";
import assert from "node:assert/strict";

import * as M from "../../ark_studio/web/js/live-sync-model.js";

test("the units a write names", () => {
  assert.deepEqual(M.writtenUnitIds("/api/units/12", { unit: { id: 12 } }), ["12"]);
  assert.deepEqual(M.writtenUnitIds("/api/units/T-0003", { unit: { id: 7, uid: "T-0003" } }), ["7"]);
  assert.deepEqual(M.writtenUnitIds("/api/links", { link: { source: 3, target: 4 } }).sort(), ["3", "4"]);
  assert.deepEqual(M.writtenUnitIds("/api/units/9/comments", { comment: { unit_id: 9 } }), ["9"]);
  assert.deepEqual(M.writtenUnitIds("/api/needs/seen", { ok: true }), []);
});

test("a delta is own only when it holds nothing but this tab's recent writes", () => {
  const own = M.rememberWrites(new Map(), ["5"], 1000);
  const topic = { id: 1, type: "topic" };
  assert.equal(M.deltaIsOwn({ units: [{ id: 5, type: "task" }, topic], deleted: [] }, own, 2000), true);
  // Another device created unit 6 in the same moment: not own.
  assert.equal(M.deltaIsOwn({ units: [{ id: 5, type: "task" }, { id: 6, type: "decision" }, topic] }, own, 2000), false);
  // Too long ago.
  assert.equal(M.deltaIsOwn({ units: [{ id: 5, type: "task" }] }, own, 1000 + M.OWN_WRITE_MS + 1), false);
  // A reset, or topics only, always repaints.
  assert.equal(M.deltaIsOwn({ reset: true }, own, 2000), false);
  assert.equal(M.deltaIsOwn({ units: [topic] }, own, 2000), false);
  assert.equal(M.deltaIsOwn({ units: [], deleted: [5] }, own, 2000), true);
  assert.equal(M.deltaIsOwn(null, own, 2000), false);
});

test("old writes are forgotten", () => {
  const own = M.rememberWrites(new Map(), ["1"], 0);
  M.rememberWrites(own, ["2"], M.OWN_WRITE_MS + 10);
  assert.deepEqual([...own.keys()], ["2"]);
});
