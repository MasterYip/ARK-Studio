// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/split_layout_model.test.mjs
// ARK Plugin Platform P1.2 (T-0289): Recursive Binary-Tree Split Layout Model tests.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadPure(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  await mod.link(() => { throw new Error("unexpected import"); });
  await mod.evaluate();
  return mod.namespace;
}

const sl = await loadPure("split-layout-model.js");

test("splitPane creates arbitrary nested horizontal & vertical splits immutably", () => {
  const root = sl.createPaneNode({ id: "p-body", title: "Body", widget: { kind: "body" } });
  assert.equal(sl.countPanes(root), 1);

  // Split horizontally: Body | Comments
  const two = sl.splitPane(root, "p-body", {
    direction: "horizontal",
    ratio: 0.6,
    splitId: "s-main",
    newPane: { id: "p-comments", title: "Comments", widget: { kind: "comments" } },
  });
  assert.equal(sl.countPanes(root), 1, "original tree stays immutable");
  assert.equal(sl.countPanes(two), 2);
  assert.equal(two.type, "split");
  assert.equal(two.direction, "horizontal");
  assert.equal(two.ratio, 0.6);

  // Nested split: split Body before with Outline, then split Comments vertically with Media
  const three = sl.splitPane(two, "p-body", {
    direction: "horizontal",
    ratio: 0.25,
    position: "before",
    splitId: "s-left",
    newPane: { id: "p-outline", title: "Outline", widget: { kind: "outline" } },
  });
  const four = sl.splitPane(three, "p-comments", {
    direction: "vertical",
    ratio: 0.7,
    splitId: "s-right",
    newPane: { id: "p-media", title: "Media", widget: { kind: "media" } },
  });

  assert.equal(sl.countPanes(four), 4);
  assert.deepEqual(
    sl.listPanes(four).map((p) => p.id),
    ["p-outline", "p-body", "p-comments", "p-media"],
  );
  assert.equal(sl.validateSplitTree(four).ok, true);
});

test("closePane collapses parent split cleanly and respects keepLast", () => {
  const tree = sl.createSplitNode({
    id: "s-root",
    direction: "horizontal",
    ratio: 0.5,
    first: sl.createPaneNode({ id: "a", widget: { kind: "body" } }),
    second: sl.createSplitNode({
      id: "s-sub",
      direction: "vertical",
      ratio: 0.6,
      first: sl.createPaneNode({ id: "b", widget: { kind: "comments" } }),
      second: sl.createPaneNode({ id: "c", widget: { kind: "media" } }),
    }),
  });

  // Closing 'b' replaces s-sub with 'c'
  const afterB = sl.closePane(tree, "b");
  assert.equal(afterB.type, "split");
  assert.equal(afterB.second.type, "pane");
  assert.equal(afterB.second.id, "c");

  // Closing 'c' collapses root split into single pane 'a'
  const afterC = sl.closePane(afterB, "c");
  assert.equal(afterC.type, "pane");
  assert.equal(afterC.id, "a");

  // Closing last pane returns null unless keepLast is true
  assert.equal(sl.closePane(afterC, "a"), null);
  assert.equal(sl.closePane(afterC, "a", { keepLast: true }).id, "a");
});

test("resizeSplit clamps ratio within minRatio and maxRatio", () => {
  const tree = sl.createSplitNode({
    id: "s1",
    direction: "horizontal",
    ratio: 0.5,
    minRatio: 0.2,
    maxRatio: 0.8,
    first: sl.createPaneNode({ id: "p1", widget: { kind: "body" } }),
    second: sl.createPaneNode({ id: "p2", widget: { kind: "comments" } }),
  });

  assert.equal(sl.resizeSplit(tree, "s1", 0.02).ratio, 0.2);
  assert.equal(sl.resizeSplit(tree, "s1", 0.99).ratio, 0.8);
  assert.equal(sl.resizeSplit(tree, "s1", 0.6345).ratio, 0.635);
  assert.equal(sl.resizeSplit(tree, "missing", 0.4), tree);
});

test("swapPanes, toggleCollapsePane, maximizePane, and updatePane", () => {
  let tree = sl.createSplitNode({
    id: "s1",
    direction: "horizontal",
    ratio: 0.5,
    first: sl.createPaneNode({ id: "p1", title: "One", widget: { kind: "body" } }),
    second: sl.createPaneNode({ id: "p2", title: "Two", widget: { kind: "comments" } }),
  });

  // Swap
  const swapped = sl.swapPanes(tree, "p1", "p2");
  assert.deepEqual(sl.listPanes(swapped).map((p) => p.id), ["p2", "p1"]);

  // Collapse
  const collapsed = sl.toggleCollapsePane(tree, "p1");
  assert.equal(sl.findNode(collapsed, "p1").collapsed, true);
  assert.equal(sl.toggleCollapsePane(collapsed, "p1").collapsed, undefined);
  assert.equal(sl.findNode(sl.toggleCollapsePane(collapsed, "p1"), "p1").collapsed, false);

  // Maximize: at most one pane maximized; toggling again restores
  const max1 = sl.maximizePane(collapsed, "p1");
  assert.equal(sl.getMaximizedPane(max1)?.id, "p1");
  assert.equal(sl.findNode(max1, "p1").collapsed, false, "maximizing expands a collapsed pane");

  const max2 = sl.maximizePane(max1, "p2");
  assert.equal(sl.getMaximizedPane(max2)?.id, "p2");
  assert.equal(Boolean(sl.findNode(max2, "p1").maximized), false);

  const restored = sl.maximizePane(max2, "p2");
  assert.equal(sl.getMaximizedPane(restored), null);

  // Update widget kind
  const updated = sl.updatePane(tree, "p2", { widget: { kind: "review-bar" } });
  assert.equal(sl.findNode(updated, "p2").widget.kind, "review-bar");
});

test("validateSplitTree, serializeSplitTree, and deserializeSplitTree", () => {
  const tree = sl.createSplitNode({
    id: "root",
    direction: "vertical",
    ratio: 0.72,
    first: sl.createPaneNode({ id: "top", widget: { kind: "body", unit: "T-0289" } }),
    second: sl.createPaneNode({ id: "bot", widget: { kind: "media" } }),
  });

  const json = sl.serializeSplitTree(tree);
  const restored = sl.deserializeSplitTree(json);
  assert.deepEqual(restored, tree);

  // Invalid trees rejected cleanly
  assert.equal(sl.validateSplitTree(null).ok, false);
  assert.equal(sl.validateSplitTree({ type: "pane", id: "x", widget: { kind: "evil" } }).ok, false);
  assert.equal(sl.validateSplitTree({
    type: "split", id: "dup", direction: "horizontal", ratio: 0.5,
    first: { type: "pane", id: "dup" }, second: { type: "pane", id: "p2" },
  }).ok, false);
  assert.equal(sl.validateSplitTree({
    type: "split", id: "s", direction: "diagonal", ratio: 0.5,
    first: { type: "pane", id: "a" }, second: { type: "pane", id: "b" },
  }).ok, false);

  const fallback = sl.createPaneNode({ id: "fb" });
  assert.equal(sl.deserializeSplitTree("{bad json", fallback), fallback);
  assert.equal(sl.deserializeSplitTree('{"type":"bogus","id":"1"}', fallback), fallback);
});
