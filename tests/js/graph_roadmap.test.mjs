// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/graph_roadmap.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { COL_W, DEFAULT_ROADMAP_STALLED_DAYS, collectLineage, dateBands, daysBetweenDates, deriveBranchColor, layoutRoadmap, packLaneRows, wrapText } from "../../ark_studio/web/js/graph-roadmap-model.js";
import { laneLabelEntries } from "../../ark_studio/web/js/graph-roadmap-lane-labels.js";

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

test("fork curves leave early, merge curves leave late, and cross-line merges are classified", () => {
  const out = layoutRoadmap({
    goal: "Branch & merge test",
    lanes: [
      { id: "mainline", name: "核心框架", purpose: "验证研究线路分叉与合流", now: "推进中", next: "评测" },
      { id: "infra", name: "底座", question: "底层能力如何汇入？", now: "就绪", next: "维护" },
    ],
    points: [
      point("m1", "mainline", "2026-12-01", [], { kind: "start" }),
      point("b1", "mainline", "2026-12-03", ["m1"], { branch: 1, branch_id: "offline", branch_name: "离线方案", branch_purpose: "弱网本地读写" }),
      point("b2", "mainline", "2026-12-05", ["b1"], { branch: 1, branch_id: "offline" }),
      point("i1", "infra", "2026-12-04", [], { kind: "ok" }),
      point("m2", "mainline", "2026-12-08", ["m1", "b2", "i1"], { kind: "merge" }),
    ],
  });
  const fork = out.edges.find((e) => e.id === "m1>b1");
  const merge = out.edges.find((e) => e.id === "b2>m2");
  const cross = out.edges.find((e) => e.id === "i1>m2");
  assert.equal(fork.kind, "fork");
  assert.equal(merge.kind, "merge");
  assert.equal(cross.kind, "cross");
  assert.equal(cross.cross, true);
  assert.equal(at(out, "m2").isMerge, true);
  assert.equal(at(out, "m2").displayKind, "merge");
  // Fork leaves early (ends with horizontal run H...), merge leaves late (starts with H... before curve).
  assert.match(fork.d, /C.+H\d/);
  assert.match(merge.d, /^M[\d.]+ [\d.]+H[\d.]+C/);
  // Fork edge carries the child branch color from the fork point.
  assert.equal(fork.color, at(out, "b1").color);
});

test("non-overlapping named branches reuse spatial tracks while overlapping branches stack without collision", () => {
  const out = layoutRoadmap({
    goal: "Track packing",
    lanes: [{
      id: "core", name: "研究主线", purpose: "轨道空间复用验证",
      branches: [
        { id: "early", name: "早期探索", purpose: "验证方案一", parent: "core" },
        { id: "sub", name: "并发子分支", purpose: "从早期探索派生", parent: "early" },
        { id: "later", name: "后期探索", purpose: "复用已空出的轨道", parent: "core" },
      ],
    }],
    points: [
      point("p1", "core", "2026-11-01", [], { kind: "start" }),
      point("e1", "core", "2026-11-05", ["p1"], { branch_id: "early" }),
      point("s1", "core", "2026-11-06", ["e1"], { branch_id: "sub", kind: "fail" }),
      point("p2", "core", "2026-11-10", ["p1", "e1"], { kind: "merge" }),
      point("p3", "core", "2026-12-01", ["p2"], { kind: "ok" }),
      point("l1", "core", "2026-12-05", ["p3"], { branch_id: "later" }),
      point("l2", "core", "2026-12-10", ["l1"], { branch_id: "later" }),
    ],
  });
  const early = out.branches.find((b) => b.id === "early");
  const sub = out.branches.find((b) => b.id === "sub");
  const later = out.branches.find((b) => b.id === "later");
  assert.equal(early.track, 1);
  assert.equal(sub.track, 2, "overlapping branch moves to track 2");
  assert.equal(later.track, 1, "later non-overlapping branch reuses track 1");
  assert.equal(early.status, "merged");
  assert.equal(sub.status, "dropped");
  assert.equal(later.status, "active");
  // Active branch gets a dashed tail to nowX; dropped gets a stop bar; merged gets neither.
  assert.equal(out.tails.length, 1);
  assert.equal(out.tails[0].branchId, "later");
  assert.equal(out.tails[0].toX, out.nowX + 6);
  assert.equal(out.stops.length, 1);
  assert.equal(out.stops[0].branchId, "sub");
  // Badges on the same track never horizontally overlap.
  assert.ok(early.spanLeft + early.spanWidth < later.spanLeft);
  // Every branch point stays within lane vertical bounds and has badge headroom above it.
  const lane = out.lanes[0];
  assert.ok(early.tagY >= lane.y && early.tagY < early.y);
  for (const p of out.points) {
    assert.ok(p.y > lane.y && p.y + 24 + (p.lines.length - 1) * 15 < lane.y + lane.h);
  }
});

test("derived branches inherit analogous family colors and lineage traces ancestors and descendants", () => {
  const base = "#3b82f6";
  const child1 = deriveBranchColor(base, 1, 0);
  const child2 = deriveBranchColor(base, 1, 1);
  const grand = deriveBranchColor(child1, 2, 0);
  for (const hex of [child1, child2, grand]) assert.match(hex, /^#[0-9a-f]{6}$/);
  assert.notEqual(child1, base);
  assert.notEqual(child1, child2);

  const out = layoutRoadmap(doc([
    point("a1", "a", "2026-12-01"),
    point("a2", "a", "2026-12-02", ["a1"], { branch_id: "alt", branch_name: "支线A" }),
    point("b1", "b", "2026-12-02"),
    point("a3", "a", "2026-12-04", ["a1", "a2"], { kind: "ok" }), // legacy implicit merge
    point("a4", "a", "2026-12-06", ["a3"]),
  ]));
  assert.equal(at(out, "a3").isMerge, true, "legacy point with >=2 parents is recognized as merge");
  assert.equal(at(out, "a3").displayKind, "merge");
  const lineage = collectLineage("a2", out.points, out.edges);
  assert.deepEqual([...lineage.pointIds].sort(), ["a1", "a2", "a3", "a4"]);
  assert.ok(!lineage.pointIds.has("b1"));
});

test("branch forked directly out of a merge milestone reuses freed track, while ongoing active branch holds track to NOW", () => {
  const out = layoutRoadmap({
    goal: "Direct merge-to-fork reuse vs active tail reservation",
    lanes: [{
      id: "wb", name: "工作台主线",
      branches: [
        { id: "offline", name: "离线方案", purpose: "验证弱网读写" },
        { id: "narrow", name: "窄屏适配", purpose: "合并后立刻分叉新支线" },
        { id: "parallel", name: "并行新支线", purpose: "与仍在推进的窄屏支线并发" },
      ],
    }],
    points: [
      point("w1", "wb", "2026-11-10", [], { kind: "start" }),
      point("b1", "wb", "2026-11-14", ["w1"], { branch_id: "offline" }),
      point("w2", "wb", "2026-11-28", ["w1", "b1"], { kind: "merge" }),
      point("n1", "wb", "2026-12-05", ["w2"], { branch_id: "narrow" }),
      point("p1", "wb", "2026-12-12", ["w2"], { branch_id: "parallel" }),
    ],
  });
  const offline = out.branches.find((b) => b.id === "offline");
  const narrow = out.branches.find((b) => b.id === "narrow");
  const parallel = out.branches.find((b) => b.id === "parallel");
  assert.equal(offline.track, 1);
  assert.equal(narrow.track, 1, "branch forked directly from merge milestone reuses track 1");
  assert.equal(parallel.track, 2, "later branch must not trample ongoing active branch's tail on track 1");
  assert.ok(offline.spanLeft + offline.spanWidth <= at(out, "w2").x, "merged branch badge ends by its merge milestone");
  assert.ok(offline.spanLeft + offline.spanWidth < narrow.spanLeft, "badges on reused track 1 never overlap");
});


test("packLaneRows packs temporal intervals greedily, deterministically, and reserves active lanes to NOW", () => {
  const rows = packLaneRows([
    { startX: 0, endX: 100, active: false },
    { startX: 50, endX: 150, active: false },
    { startX: 120, endX: 200, active: false },
    { startX: 160, endX: 260, active: true },
    { startX: 300, endX: 400, active: false },
  ]);
  assert.deepEqual(rows, [0, 1, 0, 1, 0]);
  // Same start keeps input order; touching intervals do not share a row until strictly after end.
  assert.deepEqual(packLaneRows([
    { startX: 0, endX: 100, active: false },
    { startX: 0, endX: 200, active: false },
  ]), [0, 1]);
  assert.deepEqual(packLaneRows([
    { startX: 0, endX: 100, active: false },
    { startX: 100, endX: 150, active: false },
    { startX: 101, endX: 150, active: false },
  ]), [0, 1, 0]);
  // An active lane holds its row to NOW; a later lane reuses another freed row instead.
  assert.deepEqual(packLaneRows([
    { startX: 0, endX: 500, active: true },
    { startX: 100, endX: 140, active: false },
    { startX: 600, endX: 700, active: false },
  ]), [0, 1, 1]);
});

test("two non-overlapping research lines share one row and an ended lane's row is reused by a later active line", () => {
  const out = layoutRoadmap({
    goal: "Lane row reuse",
    lanes: [
      { id: "early", name: "早期研究线", purpose: "完成并最终合流", now: "已合流", next: "无" },
      { id: "later", name: "后续研究线", purpose: "复用已释放的泳道行", now: "推进中", next: "下一步" },
    ],
    points: [
      point("e1", "early", "2026-11-01", [], { kind: "start" }),
      point("e2", "early", "2026-11-03", ["e1"], { kind: "ok" }),
      point("e3", "early", "2026-11-05", ["e1", "e2"], { kind: "merge" }),
      point("l1", "later", "2026-11-08", [], { kind: "start" }),
      point("l2", "later", "2026-11-10", ["l1"], { kind: "ok" }),
    ],
  });
  const early = out.lanes.find((lane) => lane.id === "early");
  const later = out.lanes.find((lane) => lane.id === "later");
  assert.equal(out.laneRows.length, 1, "one packed row hosts both sequential research lines");
  assert.equal(early.row, later.row);
  assert.equal(early.y, later.y);
  assert.equal(early.h, later.h);
  assert.equal(early.shared, true);
  assert.equal(later.shared, true);
  assert.equal(early.active, false, "final merge ends the research line");
  assert.equal(later.active, true, "line with an ongoing last step runs to NOW");
  assert.equal(early.endX, at(out, "e3").x);
  assert.equal(later.endX, out.nowX);
  assert.equal(early.startX, at(out, "e1").x);
  assert.equal(later.startX, at(out, "l1").x);
  assert.equal(out.laneRows[0].nowLane, later);
  assert.equal(early.nowRelevant, false);
  assert.equal(later.nowRelevant, true);
  // All points stay inside the shared row and never collide.
  for (const p of out.points) {
    const lane = out.lanes.find((entry) => entry.id === p.lane);
    assert.equal(lane.h, out.laneRows[0].h);
    assert.ok(p.y >= lane.y + lane.contentOffset, `${p.id} stays below the segmented label band`);
    assert.ok(p.y + 24 + (p.lines.length - 1) * 15 < lane.y + lane.h, `${p.id} label stays in its lane`);
  }
  assert.ok(Math.abs(at(out, "e3").x - at(out, "l1").x) >= COL_W, "sequential lines never share a column");
});

test("an active lane spanning to NOW keeps its row even when a later line starts after its last node", () => {
  const out = layoutRoadmap({
    goal: "Active lane reserves row",
    lanes: [
      { id: "ongoing", name: "持续推进线", purpose: "仍在推进", now: "推进中", next: "继续" },
      { id: "newline", name: "后起研究线", purpose: "不能占用仍在推进的行", now: "新开", next: "探索" },
    ],
    points: [
      point("a1", "ongoing", "2026-11-01", [], { kind: "start" }),
      point("a2", "ongoing", "2026-11-03", ["a1"], { kind: "ok" }),
      point("b1", "newline", "2026-11-06", [], { kind: "start" }),
      point("b2", "newline", "2026-11-08", ["b1"], { kind: "ok" }),
    ],
  });
  const ongoing = out.lanes.find((lane) => lane.id === "ongoing");
  const newline = out.lanes.find((lane) => lane.id === "newline");
  assert.ok(at(out, "b1").x > at(out, "a2").x, "new line starts after the old line's last node");
  assert.equal(ongoing.active, true);
  assert.equal(ongoing.endX, out.nowX);
  assert.equal(newline.active, true);
  assert.notEqual(ongoing.row, newline.row, "active lane's reserved tail blocks row reuse");
  assert.ok(newline.y >= ongoing.y + ongoing.h, "separate packed rows do not overlap");
  assert.equal(out.laneRows.length, 2);
  assert.equal(newline.shared, false);
  assert.equal(ongoing.shared, false);
  assert.equal(newline.nowRelevant, true);
  assert.equal(ongoing.nowRelevant, true);
});

test("a later research line reuses a final-merged lane's row while overlapping parallel lanes keep their own rows", () => {
  const out = layoutRoadmap({
    goal: "Row reuse after final merge",
    lanes: [
      { id: "ended", name: "已合流研究线", purpose: "最终合流后释放整行", now: "已合流", next: "无" },
      { id: "parallel", name: "并行研究线", purpose: "与早期线重叠", now: "推进中", next: "继续" },
      { id: "reuser", name: "复用行研究线", purpose: "随后复用已释放行", now: "推进中", next: "继续" },
    ],
    points: [
      point("e1", "ended", "2026-11-01", [], { kind: "start" }),
      point("e2", "ended", "2026-11-03", ["e1"], { kind: "merge" }),
      point("p1", "parallel", "2026-11-02", [], { kind: "start" }),
      point("p2", "parallel", "2026-11-07", ["p1"], { kind: "ok" }),
      point("r1", "reuser", "2026-11-09", [], { kind: "start" }),
      point("r2", "reuser", "2026-11-12", ["r1"], { kind: "ok" }),
    ],
  });
  const ended = out.lanes.find((lane) => lane.id === "ended");
  const parallel = out.lanes.find((lane) => lane.id === "parallel");
  const reuser = out.lanes.find((lane) => lane.id === "reuser");
  assert.equal(ended.active, false);
  assert.equal(reuser.active, true);
  assert.equal(ended.row, reuser.row, "later line reuses the row freed by the final merge");
  assert.equal(ended.shared, true);
  assert.equal(reuser.shared, true);
  assert.notEqual(parallel.row, ended.row, "overlapping parallel line stays on another row");
  assert.equal(parallel.shared, false);
  assert.equal(out.laneRows.length, 2);
  assert.equal(out.laneRows[ended.row].nowLane, reuser);
  assert.equal(out.laneRows[parallel.row].nowLane, parallel);
  assert.ok(reuser.startX > ended.endX);
});

test("overlapping research lines always get separate, non-overlapping rows in deterministic order", () => {
  const out = layoutRoadmap({
    goal: "Overlapping lanes",
    lanes: [
      { id: "a", name: "重叠线 A", purpose: "与 B 重叠" },
      { id: "b", name: "重叠线 B", purpose: "与 A 重叠" },
    ],
    points: [
      point("a1", "a", "2026-11-01", [], { kind: "start" }),
      point("a2", "a", "2026-11-09", ["a1"], { kind: "merge" }),
      point("b1", "b", "2026-11-05", [], { kind: "start" }),
      point("b2", "b", "2026-11-12", ["b1"], { kind: "ok" }),
    ],
  });
  const a = out.lanes.find((lane) => lane.id === "a");
  const b = out.lanes.find((lane) => lane.id === "b");
  assert.equal(a.row, 0);
  assert.equal(b.row, 1);
  assert.notEqual(a.row, b.row);
  assert.equal(a.shared, false);
  assert.equal(b.shared, false);
  assert.ok(b.y >= a.y + a.h);
  assert.equal(out.laneRows.length, 2);
  for (let i = 1; i < out.laneRows.length; i += 1) {
    assert.ok(out.laneRows[i].y >= out.laneRows[i - 1].y + out.laneRows[i - 1].h, "packed rows never overlap vertically");
  }
});

test("rows shared by sequential lanes reserve a label band and keep branches, badges and point labels collision-free", () => {
  const out = layoutRoadmap({
    goal: "Shared row geometry",
    lanes: [
      {
        id: "early", name: "早期带支线", purpose: "验证支线与标签带不重叠",
        branches: [{ id: "alt", name: "早期支线", purpose: "合流后释放", parent: "early" }],
      },
      {
        id: "later", name: "后续带支线", purpose: "复用整行继续研究",
        branches: [{ id: "next", name: "后续支线", purpose: "仍在推进", parent: "later", status: "active" }],
      },
    ],
    points: [
      point("e1", "early", "2026-11-01", [], { kind: "start" }),
      point("eb", "early", "2026-11-02", ["e1"], { branch_id: "alt", branch_name: "早期支线", branch_purpose: "合流后释放" }),
      point("em", "early", "2026-11-04", ["e1", "eb"], { kind: "merge" }),
      point("l1", "later", "2026-11-07", [], { kind: "start" }),
      point("lb", "later", "2026-11-09", ["l1"], { branch_id: "next", branch_name: "后续支线", branch_purpose: "仍在推进" }),
    ],
  });
  const early = out.lanes.find((lane) => lane.id === "early");
  const later = out.lanes.find((lane) => lane.id === "later");
  assert.equal(early.row, later.row);
  assert.equal(early.y, later.y);
  assert.ok(early.labelHeight > 0 && early.labelHeight === later.labelHeight);
  assert.equal(early.labelTop, early.y);
  assert.ok(out.laneRows[0].h >= early.labelHeight + 40, "row height includes label band plus content");
  const earlyBranch = out.branches.find((b) => b.id === "alt");
  const laterBranch = out.branches.find((b) => b.id === "next");
  assert.ok(earlyBranch && laterBranch);
  for (const b of [earlyBranch, laterBranch]) {
    const lane = out.lanes.find((entry) => entry.id === b.laneId);
    assert.ok(b.tagY >= lane.y + lane.contentOffset, "branch badge stays below the lane label band");
    assert.ok(b.tagY < b.y, "branch badge sits above its branch track");
  }
  assert.ok(earlyBranch.spanLeft + earlyBranch.spanWidth <= laterBranch.spanLeft, "badges on reused shared row never overlap");
  for (const p of out.points) {
    const lane = out.lanes.find((entry) => entry.id === p.lane);
    assert.ok(p.y > lane.y + lane.contentOffset && p.y + 24 + (p.lines.length - 1) * 15 < lane.y + lane.h);
  }
  for (const p of out.points) for (const q of out.points) {
    if (p.id < q.id && p.y === q.y) assert.ok(Math.abs(p.x - q.x) >= COL_W, `${p.id} and ${q.id} collide`);
  }
});

test("segmented lane label spans follow each lane's time interval without overlap and cover to NOW when active", () => {
  const out = layoutRoadmap({
    goal: "Segmented labels",
    lanes: [
      { id: "first", name: "第一段研究线", purpose: "早期结束", now: "已完成", next: "无" },
      { id: "second", name: "第二段研究线", purpose: "接续推进", now: "推进中", next: "继续" },
      { id: "solo", name: "独立研究线", purpose: "独占一行" },
    ],
    points: [
      point("f1", "first", "2026-11-01", [], { kind: "start" }),
      point("f2", "first", "2026-11-02", ["f1"], { kind: "fail" }),
      point("s1", "second", "2026-11-04", [], { kind: "start" }),
      point("s2", "second", "2026-11-05", ["s1"], { kind: "ok" }),
      point("o1", "solo", "2026-11-01", [], { kind: "start" }),
      point("o2", "solo", "2026-11-09", ["o1"], { kind: "ok" }),
    ],
  });
  const first = out.lanes.find((lane) => lane.id === "first");
  const second = out.lanes.find((lane) => lane.id === "second");
  const solo = out.lanes.find((lane) => lane.id === "solo");
  assert.equal(first.row, second.row);
  assert.notEqual(solo.row, first.row, "overlapping solo line stays on its own row");
  assert.equal(first.shared, true);
  assert.equal(second.shared, true);
  assert.equal(solo.shared, false);
  assert.equal(first.labelLeft, Math.max(4, first.startX - 12));
  assert.ok(first.labelWidth >= 48);
  assert.ok(first.labelLeft + first.labelWidth <= second.labelLeft, "sequential segment labels do not overlap");
  assert.equal(second.labelLeft, Math.max(4, second.startX - 12));
  assert.equal(second.labelLeft + second.labelWidth, out.nowX - 6, "active segment label reaches the NOW rule");
  assert.ok(first.labelTop === first.y && second.labelTop === second.y);
  assert.ok(first.labelHeight > 0);
  // first and second share row 0 while the overlapping solo line keeps row 1.
  for (const lane of out.lanes) {
    const row = out.laneRows[lane.row];
    assert.ok(lane.labelLeft >= 0);
    assert.ok(lane.labelLeft + lane.labelWidth <= out.nowX - 6);
    assert.equal(row.lanes.includes(lane), true);
    assert.equal(lane.nowRelevant, row.nowLane === lane);
  }
  assert.equal(out.laneRows[first.row].nowLane, second);
  assert.equal(out.laneRows[solo.row].nowLane, solo);
});


test("lines ending and starting on different dates inside one merged date band still reuse the row without sharing a column", () => {
  const dates = ["2026-11-01", "2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06", "2026-11-07", "2026-11-08", "2026-11-09", "2026-11-10"];
  const out = layoutRoadmap({
    goal: "Same band reuse",
    lanes: [
      { id: "early", name: "早期线", purpose: "11-03 最终合流" },
      { id: "parallel", name: "并行线", purpose: "覆盖后面的日期" },
      { id: "later", name: "接续线", purpose: "11-04 在合并时间段内启动" },
    ],
    points: [
      point("a1", "early", dates[0], [], { kind: "start" }),
      point("a2", "early", dates[2], ["a1"], { kind: "merge" }),
      point("b1", "parallel", dates[1], [], { kind: "start" }),
      ...dates.slice(4).map((date, i) => point(`b${i + 2}`, "parallel", date, [i ? `b${i + 1}` : "b1"], { kind: "ok" })),
      point("c1", "later", dates[3], [], { kind: "start" }),
      point("c2", "later", dates[8], ["c1"], { kind: "ok" }),
    ],
  });
  assert.equal(out.bands.length, 8, "ten dates are merged down to the band ceiling");
  const band = out.bands.find((b) => b.from <= dates[2] && dates[3] <= b.to);
  assert.ok(band && band.from <= dates[2] && dates[3] <= band.to, "final merge and next line start share one date band");
  const early = out.lanes.find((lane) => lane.id === "early");
  const later = out.lanes.find((lane) => lane.id === "later");
  const parallel = out.lanes.find((lane) => lane.id === "parallel");
  assert.equal(early.row, later.row, "later line reuses the row freed by the final merge");
  assert.notEqual(parallel.row, early.row, "overlapping parallel line keeps its own row");
  assert.ok(later.startX >= early.endX + COL_W, "same-band sequential lines get separate columns");
  assert.ok(early.labelLeft + early.labelWidth <= later.labelLeft, "segmented labels never overlap");
  assert.equal(at(out, "a2").band, at(out, "c1").band);
  assert.ok(Math.abs(at(out, "c1").x - at(out, "a2").x) >= COL_W);
  for (const p of out.points) for (const q of out.points) {
    if (p.id < q.id && p.y === q.y) assert.ok(Math.abs(p.x - q.x) >= COL_W, `${p.id} and ${q.id}`);
  }
});

test("first lane row leaves vertical headroom below the 26px sticky date header", () => {
  const out = layoutRoadmap(doc([
    point("a1", "a", "2026-12-01"),
    point("b1", "b", "2026-12-02"),
  ]));
  assert.ok(out.laneRows.length > 0);
  assert.ok(out.laneRows[0].y >= 30, "first lane starts below the 26px sticky header");
  assert.ok(out.height >= out.laneRows[0].y + out.laneRows[0].h);
});

test("laneLabelEntries tags shared-row lane cards with diff highlight classes only when requested", () => {
  const out = layoutRoadmap({
    goal: "Shared diff lanes",
    lanes: [
      { id: "early", name: "早期线", purpose: "已合流" },
      { id: "later", name: "新接续线", purpose: "新增" },
    ],
    points: [
      point("e1", "early", "2026-11-01", [], { kind: "start" }),
      point("e2", "early", "2026-11-03", ["e1"], { kind: "merge" }),
      point("l1", "later", "2026-11-07", [], { kind: "start" }),
    ],
  });
  const h = (tag, props = {}, ...children) => ({ tag, props: props || {}, children });
  const plain = laneLabelEntries(out, h);
  assert.equal(plain.length, 2);
  assert.equal(plain.every((e) => e.card.props.class === "rm-lane-card"), true);

  const added = laneLabelEntries(out, h, { addedLaneIds: new Set(["later"]) });
  assert.equal(added.find((e) => e.lane.id === "early").card.props.class, "rm-lane-card");
  assert.equal(added.find((e) => e.lane.id === "later").card.props.class, "rm-lane-card is-diff-added");

  const removed = laneLabelEntries(out, h, { removedLaneIds: new Set(["early"]) });
  assert.equal(removed.find((e) => e.lane.id === "early").card.props.class, "rm-lane-card is-diff-removed");
  assert.equal(removed.find((e) => e.lane.id === "later").card.props.class, "rm-lane-card");
});

test("shared rows expand labelHeight dynamically for long wrapped titles/subtitles and narrow segments without node overlap", () => {
  const shortOut = layoutRoadmap({
    goal: "Short shared labels stay compact",
    lanes: [
      { id: "early", name: "早期线", purpose: "短说明" },
      { id: "later", name: "后续线", purpose: "短说明" },
    ],
    points: [
      point("e1", "early", "2026-11-01", [], { kind: "start" }),
      point("e2", "early", "2026-11-03", ["e1"], { kind: "merge" }),
      point("l1", "later", "2026-11-06", [], { kind: "start" }),
      point("l2", "later", "2026-11-09", ["l1"], { kind: "ok" }),
    ],
  });
  const longOut = layoutRoadmap({
    goal: "Long shared labels expand cleanly",
    lanes: [
      {
        id: "early",
        name: "极限接触杂技与推力矢量控制协同优化研究主线",
        purpose: "在强非光滑接触与欠驱动约束下探索多阶段轨迹优化与在线反馈稳定框架",
        branches: [{ id: "alt", name: "早期支线", purpose: "验证动态标题下方不遮挡", parent: "early" }],
      },
      { id: "later", name: "后续研究线", purpose: "复用已释放行继续推进" },
    ],
    points: [
      point("e1", "early", "2026-11-01", [], { kind: "start" }),
      point("eb", "early", "2026-11-02", ["e1"], { branch_id: "alt" }),
      point("e2", "early", "2026-11-04", ["e1", "eb"], { kind: "merge" }),
      point("l1", "later", "2026-11-08", [], { kind: "start" }),
      point("l2", "later", "2026-11-10", ["l1"], { kind: "ok" }),
    ],
  });
  const shortEarly = shortOut.lanes.find((l) => l.id === "early");
  const longEarly = longOut.lanes.find((l) => l.id === "early");
  const longLater = longOut.lanes.find((l) => l.id === "later");
  assert.equal(shortEarly.labelHeight, 52, "short shared labels stay at minimum LANE_TAG_H");
  assert.equal(longEarly.row, longLater.row);
  assert.equal(longEarly.labelHeight, longLater.labelHeight);
  assert.ok(longEarly.labelHeight >= 100, `long title + subtitle expands labelHeight (got ${longEarly.labelHeight})`);
  assert.ok(longEarly.h > shortEarly.h);
  assert.ok(at(longOut, "e1").y > at(shortOut, "e1").y, "points shift down below expanded label band");
  const altBranch = longOut.branches.find((b) => b.id === "alt");
  assert.ok(altBranch.tagY >= longEarly.y + longEarly.labelHeight, "branch badge stays below expanded label band");
  for (const p of longOut.points) {
    const lane = longOut.lanes.find((entry) => entry.id === p.lane);
    assert.ok(p.y >= lane.y + lane.labelHeight, `${p.id} stays below expanded label band`);
    assert.ok(p.y + 24 + (p.lines.length - 1) * 15 < lane.y + lane.h, `${p.id} stays inside row bounds`);
  }

  // A narrow single-column early segment (labelWidth < 181px) wraps earlier and reserves taller labelHeight.
  const narrowOut = layoutRoadmap({
    goal: "Narrow shared segment wraps proportionally",
    lanes: [
      { id: "early", name: "极限接触推力验证线", purpose: "验证窄段下多行折行完整展示" },
      { id: "later", name: "后续线", purpose: "短说明" },
    ],
    points: [
      point("e1", "early", "2026-11-01", [], { kind: "fail" }),
      point("l1", "later", "2026-11-02", [], { kind: "start" }),
      point("l2", "later", "2026-11-05", ["l1"], { kind: "ok" }),
    ],
  });
  const narrowEarly = narrowOut.lanes.find((l) => l.id === "early");
  assert.equal(narrowEarly.shared, true);
  assert.ok(narrowEarly.labelWidth < 181, `early segment is narrower than left rail (got ${narrowEarly.labelWidth})`);
  assert.ok(narrowEarly.labelHeight > 52, `narrow segment expands labelHeight to fit wrapped lines (got ${narrowEarly.labelHeight})`);
  assert.ok(at(narrowOut, "e1").y >= narrowEarly.y + narrowEarly.labelHeight);
});

test("daysBetweenDates computes whole UTC calendar days and rejects invalid inputs", () => {
  assert.equal(DEFAULT_ROADMAP_STALLED_DAYS, 14);
  assert.equal(daysBetweenDates("2026-12-01", "2026-12-15"), 14);
  assert.equal(daysBetweenDates("2026-12-01T08:30:00Z", "2026-12-22T23:59:59Z"), 21);
  assert.equal(daysBetweenDates("2026-12-15", "2026-12-01"), -14);
  assert.equal(daysBetweenDates("2026-12-01", "2026-12-01"), 0);
  assert.equal(daysBetweenDates("not-a-date", "2026-12-15"), 0);
  assert.equal(daysBetweenDates("2026-02-30", "2026-03-01"), 0);
  assert.equal(daysBetweenDates("", "2026-12-15"), 0);
});

test("unfinished lanes and side branches idle >= 14 days are marked stalled while recent or finished ones are not", () => {
  const out = layoutRoadmap({
    goal: "Stalled detection",
    lanes: [
      { id: "stalled-main", name: "停滞主线", purpose: "长期未推进", now: "等待评测", next: "补实验" },
      {
        id: "active-main", name: "活跃主线", purpose: "持续推进，但含停滞支线",
        branches: [
          { id: "stale-branch", name: "停滞支线", purpose: "14天以上无更新" },
          { id: "fresh-branch", name: "活跃支线", purpose: "近期有进展" },
          { id: "merged-branch", name: "已合流旧支线", purpose: "60天前已合流", stalled: true },
          { id: "dropped-branch", name: "已放弃旧支线", purpose: "60天前已放弃", stalled: true },
        ],
      },
      { id: "done-merged", name: "已合流旧主线", purpose: "60天前完成", stalled: true },
      { id: "done-failed", name: "已终止旧主线", purpose: "60天前停止", stalled: true },
    ],
    points: [
      // Finished old lanes (60+ days before refDate 2026-12-22) must never be stalled.
      point("dm1", "done-merged", "2026-10-10", [], { kind: "start" }),
      point("dm2", "done-merged", "2026-10-20", ["dm1"], { kind: "merge" }),
      point("df1", "done-failed", "2026-10-12", [], { kind: "start" }),
      point("df2", "done-failed", "2026-10-22", ["df1"], { kind: "fail" }),
      // Unfinished main lane stalled 20 days before 2026-12-22.
      point("sm1", "stalled-main", "2026-11-20", [], { kind: "start" }),
      point("sm2", "stalled-main", "2026-12-02", ["sm1"], { kind: "ok" }),
      // Active main lane updated 2 days ago, with 4 side branches.
      point("am1", "active-main", "2026-10-01", [], { kind: "start" }),
      point("mb1", "active-main", "2026-10-15", ["am1"], { branch_id: "merged-branch" }),
      point("db1", "active-main", "2026-10-16", ["am1"], { branch_id: "dropped-branch", kind: "fail" }),
      point("am2", "active-main", "2026-10-25", ["am1", "mb1"], { kind: "merge" }),
      point("sb1", "active-main", "2026-12-01", ["am2"], { branch_id: "stale-branch" }),
      point("sb2", "active-main", "2026-12-05", ["sb1"], { branch_id: "stale-branch" }),
      point("fb1", "active-main", "2026-12-15", ["am2"], { branch_id: "fresh-branch" }),
      point("am3", "active-main", "2026-12-20", ["am2"], { kind: "ok" }),
    ],
  }, { referenceDate: "2026-12-22" });

  assert.equal(out.referenceDate, "2026-12-22");
  const stalledMain = out.lanes.find((l) => l.id === "stalled-main");
  const activeMain = out.lanes.find((l) => l.id === "active-main");
  const doneMerged = out.lanes.find((l) => l.id === "done-merged");
  const doneFailed = out.lanes.find((l) => l.id === "done-failed");

  assert.equal(stalledMain.active, true);
  assert.equal(stalledMain.stalled, true);
  assert.equal(stalledMain.stalledDays, 20);
  assert.equal(stalledMain.lastDate, "2026-12-02");

  assert.equal(activeMain.active, true);
  assert.equal(activeMain.stalled, false);
  assert.equal(activeMain.stalledDays, 0);
  assert.equal(activeMain.lastDate, "2026-12-20");

  assert.equal(doneMerged.active, false);
  assert.equal(doneMerged.stalled, false);
  assert.equal(doneMerged.stalledDays, 0);

  assert.equal(doneFailed.active, false);
  assert.equal(doneFailed.stalled, false);
  assert.equal(doneFailed.stalledDays, 0);

  const staleBranch = out.branches.find((b) => b.id === "stale-branch");
  const freshBranch = out.branches.find((b) => b.id === "fresh-branch");
  const mergedBranch = out.branches.find((b) => b.id === "merged-branch");
  const droppedBranch = out.branches.find((b) => b.id === "dropped-branch");

  assert.equal(staleBranch.status, "active");
  assert.equal(staleBranch.stalled, true);
  assert.equal(staleBranch.stalledDays, 17);
  assert.equal(staleBranch.lastDate, "2026-12-05");

  assert.equal(freshBranch.status, "active");
  assert.equal(freshBranch.stalled, false);
  assert.equal(freshBranch.stalledDays, 0);

  assert.equal(mergedBranch.status, "merged");
  assert.equal(mergedBranch.stalled, false);
  assert.equal(mergedBranch.stalledDays, 0);

  assert.equal(droppedBranch.status, "dropped");
  assert.equal(droppedBranch.stalled, false);
  assert.equal(droppedBranch.stalledDays, 0);

  const staleTail = out.tails.find((t) => t.branchId === "stale-branch");
  const freshTail = out.tails.find((t) => t.branchId === "fresh-branch");
  assert.equal(staleTail.stalled, true);
  assert.equal(staleTail.stalledDays, 17);
  assert.equal(staleTail.lastDate, "2026-12-05");
  assert.equal(freshTail.stalled, false);
  assert.equal(freshTail.stalledDays, 0);
});

test("reference date uses max(doc.updated_at, latest point date) when opts.referenceDate is omitted", () => {
  // Static historical fixture without updated_at: both lanes within 5 days of latest point -> neither stalled.
  const historical = layoutRoadmap({
    goal: "Historical snapshot",
    lanes: [{ id: "a", name: "Line A" }, { id: "b", name: "Line B" }],
    points: [
      point("a1", "a", "2025-01-01", [], { kind: "start" }),
      point("b1", "b", "2025-01-06", [], { kind: "start" }),
    ],
  });
  assert.equal(historical.referenceDate, "2025-01-06");
  assert.equal(historical.lanes.find((l) => l.id === "a").stalled, false);
  assert.equal(historical.lanes.find((l) => l.id === "b").stalled, false);

  // Live roadmap with updated_at 20 days later marks old unfinished lanes stalled.
  const live = layoutRoadmap({
    goal: "Live roadmap",
    updated_at: "2025-01-25T10:00:00Z",
    lanes: [{ id: "a", name: "Line A" }, { id: "b", name: "Line B" }],
    points: [
      point("a1", "a", "2025-01-01", [], { kind: "start" }),
      point("b1", "b", "2025-01-18", [], { kind: "start" }),
    ],
  });
  assert.equal(live.referenceDate, "2025-01-25");
  assert.equal(live.lanes.find((l) => l.id === "a").stalled, true);
  assert.equal(live.lanes.find((l) => l.id === "a").stalledDays, 24);
  assert.equal(live.lanes.find((l) => l.id === "b").stalled, false);
});
