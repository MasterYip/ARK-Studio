// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/graph_roadmap.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { COL_W, dateBands, layoutRoadmap, wrapText } from "../../ark_studio/web/js/graph-roadmap-model.js";

const point = (id, lane, date, from = [], extra = {}) => ({ id, lane, date, kind: "ok", label: `Step ${id}`, from, linked: from, ...extra });
const doc = (points, lanes = ["a", "b"]) => ({ goal: "g", lanes: lanes.map((id) => ({ id, name: id, question: "q", now: "n", next: "m" })), points });
const at = (out, id) => out.points.find((p) => p.id === id);

test("time runs left to right and a step stands right of its inputs", () => {
  const out = layoutRoadmap(doc([
    point("a2", "a", "2026-12-01", ["a1"]), point("a1", "a", "2026-12-01"),
    point("b1", "b", "2026-12-01", ["a2"]), point("a3", "a", "2026-12-05", ["a2"]),
  ]));
  assert.ok(at(out, "a1").x < at(out, "a2").x && at(out, "a2").x < at(out, "b1").x && at(out, "b1").x < at(out, "a3").x);
  assert.ok(at(out, "b1").y > at(out, "a1").y);
  assert.ok(out.points.every((p) => p.x < out.nowX));
});

test("a side branch runs below its main line, steps never share a place", () => {
  const points = Array.from({ length: 40 }, (_, i) => point(`p${i}`, i % 2 ? "a" : "b", `2026-12-${String(1 + (i % 15)).padStart(2, "0")}`, [], { branch: i % 3 }));
  const out = layoutRoadmap(doc(points));
  for (const p of out.points) for (const q of out.points) {
    if (p.id < q.id && p.y === q.y) assert.ok(Math.abs(p.x - q.x) >= COL_W, `${p.id} and ${q.id}`);
  }
  for (const p of out.points) {
    const lane = out.lanes.find((l) => l.id === p.lane);
    assert.ok(p.y > lane.y && p.y + 24 + (p.lines.length - 1) * 15 < lane.y + lane.h, "the label stays in its lane");
  }
  assert.ok(out.bands.length <= 8);
});

test("bands: sparse neighbouring dates are merged, every step keeps one", () => {
  const dates = ["2026-11-01", "2026-11-02", "2026-11-03", "2026-12-01", "2026-12-01", "2026-12-01"];
  const bands = dateBands(dates, 2);
  assert.deepEqual(bands.map((b) => [b.from, b.to, b.count]), [["2026-11-01", "2026-11-03", 3], ["2026-12-01", "2026-12-01", 3]]);
});

test("edges the project does not confirm are marked; the longest label fits", () => {
  const out = layoutRoadmap(doc([point("x", "a", "2026-12-01"), point("y", "a", "2026-12-02", ["x"], { linked: [] }), point("z", "a", "2026-12-03", ["y"])]));
  assert.deepEqual(out.edges.map((e) => [e.id, e.linked]), [["x>y", false], ["y>z", true]]);
  assert.ok(wrapText("字".repeat(30), 8.6).length <= 4);
  assert.deepEqual(wrapText("keep whole words", 6), ["keep whole", "words"]);
  assert.equal(wrapText("字".repeat(60), 8, 2).at(-1).at(-1), "…");
});
