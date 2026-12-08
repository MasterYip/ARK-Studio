// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/topic_explorer_model.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  parseExplorer, sections, topicTree, lineTree, visibleRows, searchRows,
  ancestorKeys, outlineRows, foldCommand, lineRowRef, lineAssociations, rowActive,
  isCombinedRef, lineRefs, combinedRef, toggleLineSelection, rangeLineSelection, selectionBase, rowSelected, laneLines,
  lineRowMeta, lineMenuItems, combineLineStatus,
} from "../../ark_studio/web/js/topic-explorer-model.js";
import { branchTopicEntries } from "../../ark_studio/web/js/needs-model.js";

const keys = (rows) => rows.map((row) => row.key);

test("stored view state: defaults and bad input", () => {
  const empty = parseExplorer("");
  assert.deepEqual(sections.sectionLayout(empty.sections).map((item) => item.open), [true, true, true]);
  assert.deepEqual(parseExplorer("{bad"), empty);
  const stored = parseExplorer(JSON.stringify({ open: false, width: 9999, sections: { collapsed: { lines: true }, max: "outline" },
    folded: { topics: ["TP-1", 3], lines: "x" } }));
  assert.equal(stored.sections.collapsed.lines, true);
  assert.equal(stored.sections.max, "outline");
  assert.deepEqual(stored.folded, { topics: ["TP-1"], lines: [] });
  assert.deepEqual(sections.ids, ["topics", "lines", "outline"]);
});

test("topics nest by part_of, keep their order and survive cycles", () => {
  const topics = [
    { uid: "TP-1", title: "Story", default: "story" },
    { uid: "TP-2", title: "Child", parents: [{ uid: "TP-9" }, { uid: "TP-3" }] },
    { uid: "TP-3", title: "Parent" },
    { uid: "TP-4", title: "Grandchild", parents: [{ uid: "TP-2" }] },
    { uid: "TP-5", title: "A", parents: [{ uid: "TP-6" }] },
    { uid: "TP-6", title: "B", parents: [{ uid: "TP-5" }] },
  ];
  const rows = topicTree(topics);
  assert.deepEqual(rows.map((row) => [row.key, row.depth, row.children]), [
    ["TP-1", 0, 0], ["TP-3", 0, 1], ["TP-2", 1, 1], ["TP-4", 2, 0], ["TP-5", 0, 1], ["TP-6", 1, 0],
  ]);
  assert.deepEqual(keys(visibleRows(rows, new Set(["TP-3"]))), ["TP-1", "TP-3", "TP-5", "TP-6"]);
  assert.deepEqual(ancestorKeys(rows, "TP-4"), ["TP-3", "TP-2"]);
});

test("lines form a path tree with parent rows and rolled-up counts", () => {
  const lines = [
    { name: "robot-use/sandbox", ref: "branch:robot-use/sandbox", units: 4, auto: true },
    { name: "paper", ref: "TP-7", units: 5, auto: false },
    { name: "robot-use/benchmark", ref: "branch:robot-use/benchmark", units: 3, auto: true },
    { name: "hoi/pilot/stairs", ref: "branch:hoi/pilot/stairs", units: 2, auto: true },
  ];
  const rows = lineTree(lines);
  assert.deepEqual(rows.map((row) => [row.key, row.depth, row.label, row.count, Boolean(row.line)]), [
    ["hoi", 0, "hoi", 2, false], ["hoi/pilot", 1, "pilot", 2, false], ["hoi/pilot/stairs", 2, "stairs", 2, true],
    ["paper", 0, "paper", 5, true],
    ["robot-use", 0, "robot-use", 7, false], ["robot-use/benchmark", 1, "benchmark", 3, true], ["robot-use/sandbox", 1, "sandbox", 4, true],
  ]);
  assert.equal(rows.find((row) => row.key === "robot-use").children, 2);
  assert.deepEqual(keys(visibleRows(rows, new Set(["hoi", "robot-use"]))), ["hoi", "paper", "robot-use"]);
});

test("search keeps matches and the rows above them", () => {
  const rows = lineTree([{ name: "a/b/target", units: 1 }, { name: "a/other", units: 1 }, { name: "z", units: 1 }]);
  assert.deepEqual(keys(searchRows(rows, "TARGET")), ["a", "a/b", "a/b/target"]);
  assert.deepEqual(keys(searchRows(rows, "")), keys(rows));
  assert.deepEqual(keys(searchRows(rows, "a other")), ["a", "a/other"], "every word must match");
});

const members = [
  { id: 1, member: { depth: 0, parent: null } },
  { id: 2, member: { depth: 1, parent: 1 } },
  { id: 3, member: { depth: 2, parent: 2 } },
  { id: 4, member: { depth: 1, parent: 1 } },
  { id: 5, member: { depth: 0, parent: null } },
];

test("outline rows count direct children", () => {
  const rows = outlineRows(members);
  assert.deepEqual(rows.map((row) => [row.key, row.depth, row.children]), [[1, 0, 2], [2, 1, 1], [3, 2, 0], [4, 1, 0], [5, 0, 0]]);
  assert.deepEqual(keys(visibleRows(rows, new Set([2]))), [1, 2, 4, 5]);
});

test("fold commands follow the Ctrl+K chords", () => {
  const rows = outlineRows(members);
  const sorted = (set) => [...set].sort();
  assert.deepEqual(sorted(foldCommand(rows, new Set(), { cmd: "foldAll" })), [1, 2]);
  assert.deepEqual(sorted(foldCommand(rows, new Set([1, 2]), { cmd: "unfoldAll" })), []);
  assert.deepEqual(sorted(foldCommand(rows, new Set(), { cmd: "foldLevel", level: 2 })), [2], "leaves cannot fold");
  assert.deepEqual(sorted(foldCommand(rows, new Set(), { cmd: "showLevel", level: 1 })), [1, 2]);
  assert.deepEqual(sorted(foldCommand(rows, new Set(), { cmd: "foldRecursive" }, { focus: 1 })), [1, 2]);
  assert.deepEqual(sorted(foldCommand(rows, new Set([1, 2]), { cmd: "unfoldRecursive" }, { focus: 2 })), [1]);
  assert.deepEqual(sorted(foldCommand(rows, new Set(), { cmd: "toggle" }, { focus: 2 })), [2]);
  assert.deepEqual(sorted(foldCommand(rows, new Set([2]), { cmd: "toggle" }, { focus: 2 })), []);
  assert.deepEqual(sorted(foldCommand(rows, new Set(), { cmd: "fold" }, { focus: 4 })), [], "nothing to fold");
  // A custom foldable set (the document view folds bodies too).
  assert.deepEqual(sorted(foldCommand(rows, new Set(), { cmd: "foldAll" }, { foldable: new Set([1, 4, 5]) })), [1, 4, 5]);
});

// The report (2026-11-27): the line wm-hoi carries a hand-curated topic
// (TP-0009 tags itself branch:wm-hoi, no rule).  Clicking the line opened the
// topic, and both rows lit up as one thing.
test("lines and topics: a line opens as itself, only one row lights up", () => {
  const lines = branchTopicEntries([
    { name: "wm-hoi", tag: "branch:wm-hoi", ref: "TP-0009", units: 1,
      topic: { id: 355, uid: "TP-0009", title: "世界模型与人形 HOI（N-0006）", via: "tag" } },
    { name: "wm-hoi/gcrl", tag: "branch:wm-hoi/gcrl", ref: "branch:wm-hoi/gcrl", units: 16, topic: null },
    { name: "hoi/pilot", tag: "branch:hoi/pilot", units: 3, topic: { uid: "TP-0011", title: "Pilot", via: "rule" } },
  ]);
  const rows = lineTree(lines);
  const row = (key) => rows.find((item) => item.key === key);
  // Every line row opens its tag, never the associated topic.
  assert.equal(lineRowRef(row("wm-hoi"), lines), "branch:wm-hoi");
  assert.equal(lineRowRef(row("wm-hoi/gcrl"), lines), "branch:wm-hoi/gcrl");
  assert.equal(lineRowRef(row("hoi/pilot"), lines), "branch:hoi/pilot", "a pinned (rule) topic does not take over either");
  assert.equal(lineRowRef(row("hoi"), lines), "branch:hoi", "a path-only row opens by its tag");
  assert.equal(row("wm-hoi").count, 17, "the line's count covers its sub-lines");

  // The line view is open: only the line row is on, not the topic.
  const topicRow = { key: "TP-0009" };
  assert.equal(rowActive("lines", row("wm-hoi"), "branch:wm-hoi", lines), true);
  assert.equal(rowActive("lines", row("wm-hoi/gcrl"), "branch:wm-hoi", lines), false);
  assert.equal(rowActive("topics", topicRow, "branch:wm-hoi", lines), false);
  // The topic is open: only the topic row is on.
  assert.equal(rowActive("topics", topicRow, "TP-0009", lines), true);
  assert.equal(rows.some((item) => rowActive("lines", item, "TP-0009", lines)), false);
  assert.equal(rowActive("lines", row("wm-hoi"), "", lines), false);

  // The association is kept both ways for the chip and the badge.
  const { topicOf, linesOf } = lineAssociations(lines);
  assert.equal(topicOf.get("wm-hoi").uid, "TP-0009");
  assert.equal(topicOf.has("wm-hoi/gcrl"), false);
  assert.deepEqual(linesOf.get("TP-0009").map((line) => line.name), ["wm-hoi"]);
  assert.deepEqual(linesOf.get("TP-0011").map((line) => line.name), ["hoi/pilot"]);
  assert.equal(linesOf.has("TP-0001"), false, "a topic without a line gets no badge");
});

test("lines and topics: junk input", () => {
  assert.deepEqual([...lineAssociations(null).topicOf], []);
  assert.equal(rowActive("lines", null, "branch:x"), false);
  assert.equal(lineRowRef({ key: "a/b" }, []), "branch:a/b");
  assert.equal(lineRowRef({ key: "a" }, [{ name: "z", tag: "line:z" }]), "line:a", "the project's line prefix");
});

test("several lines: toggle, range, base and highlighted rows", () => {
  assert.deepEqual(toggleLineSelection([], "branch:a"), ["branch:a"]);
  assert.deepEqual(toggleLineSelection(["branch:a", "branch:b"], "branch:c"), ["branch:a", "branch:b", "branch:c"]);
  assert.deepEqual(toggleLineSelection(["branch:a", "branch:b"], "branch:a"), ["branch:b"]);
  assert.deepEqual(toggleLineSelection(["branch:a"], ""), ["branch:a"]);
  // Ctrl+click while one line is open: that line and the new one.
  assert.deepEqual(selectionBase([], "branch:a"), ["branch:a"]);
  assert.deepEqual(selectionBase([], "TP-3"), [], "a topic is not a line");
  assert.deepEqual(selectionBase([], "branch:a branch:b"), ["branch:a", "branch:b"]);
  assert.deepEqual(selectionBase(["branch:c"], "branch:a"), ["branch:c"]);
  // Shift+click: the rows between, in the order shown, added once.
  const shown = ["branch:a", "branch:a/x", "branch:b", "branch:c"];
  assert.deepEqual(rangeLineSelection(shown, "branch:a/x", "branch:c", []), ["branch:a/x", "branch:b", "branch:c"]);
  assert.deepEqual(rangeLineSelection(shown, "branch:c", "branch:a", ["branch:b"]), ["branch:b", "branch:a", "branch:a/x", "branch:c"]);
  assert.deepEqual(rangeLineSelection(shown, "", "branch:b", ["branch:a"]), ["branch:a", "branch:b"], "no anchor: just the row");
  assert.deepEqual(rangeLineSelection(shown, "branch:a", "branch:gone", ["branch:a"]), ["branch:a"]);
  const lines = branchTopicEntries([{ tag: "branch:a", name: "a", units: 1 }, { tag: "branch:a/x", name: "a/x", units: 2 },
    { tag: "branch:b", name: "b", units: 1 }]);
  const rows = lineTree(lines);
  assert.deepEqual(rows.filter((row) => rowSelected(row, ["branch:a/x", "branch:b"], lines)).map((row) => row.key), ["a/x", "b"]);
  assert.equal(rowSelected(rows[0], [], lines), false);
});

test("several lines: the combined ref round-trips through the URL", () => {
  assert.equal(combinedRef([]), "");
  assert.equal(combinedRef(["branch:a"]), "branch:a");
  assert.equal(combinedRef(["branch:b", "branch:a", "branch:b", "", "bad tag"]), "branch:b branch:a");
  const ref = combinedRef(["branch:hoi/pilot", "branch:a,b", "branch:主线"]);
  assert.equal(isCombinedRef(ref), true);
  assert.equal(isCombinedRef("branch:a"), false);
  assert.equal(isCombinedRef(" branch:a "), false);
  // The hash carries the ref encoded (app.js #/research/topic/<ref>).
  const hash = `#/research/topic/${encodeURIComponent(ref)}`;
  const back = decodeURIComponent(hash.split("/")[3]);
  assert.equal(back, ref);
  assert.deepEqual(lineRefs(back), ["branch:hoi/pilot", "branch:a,b", "branch:主线"]);
  assert.deepEqual(lineRefs("branch:a  branch:a TP-1"), ["branch:a"], "only tags, once each");
  assert.deepEqual(laneLines(ref), ["hoi/pilot", "a,b", "主线"]);
  assert.equal(laneLines("branch:a"), null, "one line: lanes as usual");
});

// The report (2026-11-28): wm-hoi showed 已完成 while its sub-lines were
// full of open work.  The server rolls status up over the subtree; every row,
// sub-lines included, shows a badge unless plain active, and the last activity.
test("line rows: rolled-up status badges and last activity on every row", () => {
  const lines = branchTopicEntries([
    { name: "wm-hoi", tag: "branch:wm-hoi", units: 3, subtree_units: 156, status: "active", last_activity: "2026-11-28T08:00:00Z" },
    { name: "wm-hoi/gcrl", tag: "branch:wm-hoi/gcrl", units: 18, subtree_units: 18, status: "quiet", last_activity: "2026-11-01T08:00:00Z" },
    { name: "wm-hoi/plan", tag: "branch:wm-hoi/plan", units: 10, subtree_units: 10, status: "done", last_activity: "2026-11-20T08:00:00Z" },
    { name: "wm-hoi/policy", tag: "branch:wm-hoi/policy", units: 19, subtree_units: 19, status: "stalled", last_activity: "2026-11-22T08:00:00Z" },
    { name: "hoi/a", tag: "branch:hoi/a", units: 2, status: "done", last_activity: "2026-11-02T00:00:00Z" },
    { name: "hoi/b", tag: "branch:hoi/b", units: 1, status: "done", last_activity: "2026-11-05T00:00:00Z" },
  ]);
  const rows = lineTree(lines);
  const row = (key) => rows.find((item) => item.key === key);
  assert.equal(row("wm-hoi").count, 156, "the count is the server's subtree size");
  assert.deepEqual(lineRowMeta(row("wm-hoi")), { badge: null, last: "2026-11-28T08:00:00Z" });
  assert.deepEqual(lineRowMeta(row("wm-hoi/gcrl")), { badge: "quiet", last: "2026-11-01T08:00:00Z" });
  assert.equal(lineRowMeta(row("wm-hoi/plan")).badge, "done");
  assert.equal(lineRowMeta(row("wm-hoi/policy")).badge, "stalled");
  // A path-only row combines its child rows.
  assert.deepEqual(lineRowMeta(row("hoi")), { badge: "done", last: "2026-11-05T00:00:00Z" });
  assert.equal(row("hoi").count, 3);
  assert.equal(combineLineStatus(["done", "stalled", "active"]), "stalled");
  assert.equal(combineLineStatus(["done", "quiet"]), "quiet");
  assert.equal(combineLineStatus(["done", "active", "quiet"]), "active");
  assert.equal(combineLineStatus([]), "active");
});

test("line rows: the last activity gives way before the name in a narrow sidebar", async () => {
  const { readFile } = await import("node:fs/promises");
  const css = await readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  const rule = css.match(/\.topic-ex-last\{([^}]*)\}/)?.[1] || "";
  const shrink = Number(rule.match(/flex:0 (\d+) auto/)?.[1] || 0);
  assert.ok(shrink >= 100, "it shrinks far faster than the name (flex-shrink 1)");
  assert.match(rule, /min-width:0/);
  assert.match(rule, /overflow:hidden/);
  assert.match(rule, /flex-wrap:wrap/, "a time that does not fit wraps to the hidden second line");
  assert.match(css, /\.topic-ex-last>span\{white-space:nowrap\}/);
  assert.match(css, /\.topic-ex-row \.name\{flex:1 1 auto\}/);
});

test("line row menu: copy name and tag, rename only with write access", () => {
  const row = { key: "wm-hoi/gcrl" };
  const items = lineMenuItems(row, { ref: "branch:wm-hoi/gcrl", canRename: true, openRefs: ["branch:wm-hoi"] });
  const real = items.filter((item) => !item.separator);
  assert.deepEqual(real.map((item) => item.id), ["copy-name", "copy-tag", "rename", "open", "combine"]);
  assert.deepEqual(real.map((item) => item.label), ["topic.ex.menu.copy_name", "topic.ex.menu.copy_tag", "lines.rename", "topic.ex.menu.open", "topic.ex.menu.combine"]);
  assert.equal(real[0].copy, "wm-hoi/gcrl");
  assert.equal(real[1].copy, "branch:wm-hoi/gcrl");
  assert.ok(!real[2].disabled);
  assert.ok(!real[4].disabled, "another line is open: it can join");
  // Another prefix carries over.
  assert.equal(lineMenuItems({ key: "x" }, { ref: "line:x" })[1].copy, "line:x");
  const denied = lineMenuItems(row, { ref: "branch:wm-hoi/gcrl", canRename: false, openRefs: ["branch:wm-hoi/gcrl"] });
  const rename = denied.find((item) => item.id === "rename");
  assert.equal(rename.disabled, true);
  assert.equal(rename.title, "topic.ex.menu.rename_denied");
  assert.equal(denied.find((item) => item.id === "combine").disabled, true, "already open");
  assert.equal(lineMenuItems(row, { ref: "branch:wm-hoi/gcrl" }).find((item) => item.id === "combine").disabled, true, "nothing open");
});

test("ancestorKeys terminates cleanly when parent links contain cycles", () => {
  const cyclicRows = [
    { key: "a", parent: "b" },
    { key: "b", parent: "a" },
    { key: "self", parent: "self" },
    { key: "leaf", parent: "a" },
  ];
  assert.deepEqual(ancestorKeys(cyclicRows, "self"), []);
  assert.deepEqual(ancestorKeys(cyclicRows, "a"), ["b"]);
  assert.deepEqual(ancestorKeys(cyclicRows, "leaf"), ["b", "a"]);
});
