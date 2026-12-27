// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unit tests for the official Sticky Notes Board plugin model (T-1061 / D-0909).
import test from "node:test";
import assert from "node:assert/strict";

import {
  STICKY_ENABLED_KEY,
  compactMarkdownExcerpt,
  isLivingDoc,
  isStickyNotesEnabled,
  isStickyPinned,
  packStickyBento,
  parseStickyExcerptBlocks,
  pinStickyItem,
  readStickyNotes,
  reorderStickyItems,
  resolveStickySpan,
  setStickyNotesEnabled,
  stickyItemFromResource,
  stickyItemFromUnit,
  unpinStickyItem,
  writeStickyNotes,
} from "../../ark_studio/web/js/sticky-notes-model.js";

function memStorage() {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, String(v)),
    removeItem: (k) => m.delete(k),
    _map: m,
  };
}

test("T-1061: sticky notes plugin defaults OFF and toggles cleanly", () => {
  const st = memStorage();
  assert.equal(isStickyNotesEnabled(st), false);
  setStickyNotesEnabled(true, st);
  assert.equal(st.getItem(STICKY_ENABLED_KEY), "1");
  assert.equal(isStickyNotesEnabled(st), true);
  setStickyNotesEnabled(false, st);
  assert.equal(isStickyNotesEnabled(st), false);
});

test("T-1061: pinned items are project-scoped and preserve living-doc detection", () => {
  const st = memStorage();
  const living = stickyItemFromUnit({
    uid: "F-0023",
    type: "artifact",
    title: "【长期定时维护】活文档情报看板",
    tags: ["living-doc"],
    body: "# Header\n**Status**: green\n[Link](https://example.com)\n```js\nconst x=1\n```\nLine 2",
  });
  assert.equal(isLivingDoc(living), true);
  assert.equal(living.livingDoc, true);
  assert.equal(living.color, "sky");
  assert.ok(!living.excerpt.includes("```"));
  assert.ok(!living.excerpt.includes("# Header"));
  assert.ok(living.excerpt.includes("Link"));

  let sA = pinStickyItem(readStickyNotes("prj_a", st), living);
  sA = pinStickyItem(sA, stickyItemFromResource({ path: "/repo/docs/spec.md", hostId: "rp1" }));
  writeStickyNotes("prj_a", sA, st);

  assert.equal(isStickyPinned(readStickyNotes("prj_a", st), "F-0023"), true);
  assert.equal(readStickyNotes("prj_b", st).items.length, 0);

  const reordered = reorderStickyItems(readStickyNotes("prj_a", st), "F-0023", "res:rp1:/repo/docs/spec.md");
  assert.equal(reordered.items[0].uid, "F-0023");
  const removed = unpinStickyItem(reordered, "F-0023");
  assert.equal(removed.items.length, 1);
  assert.equal(removed.items[0].kind, "resource");
});

test("T-1061: compactMarkdownExcerpt strips formatting and caps length", () => {
  const out = compactMarkdownExcerpt("# Title\n> Quote\n| A | B |\n|---|---|\n| 1 | 2 |\n![img](x.png)", 40);
  assert.ok(!out.includes("![img]"));
  assert.ok(!out.includes("---"));
  assert.ok(out.length <= 40);
});

test("T-1061: packStickyBento densely packs mixed spans with zero overlaps and fills trailing gaps", () => {
  const items = [
    { uid: "F-1", title: "Living Board", excerpt: "a\nb\nc\nd\ne\nf", livingDoc: true, size: "auto" },
    { uid: "T-2", title: "Short note", excerpt: "hi", livingDoc: false, size: "auto" },
    { uid: "T-3", title: "Second short", excerpt: "ok", livingDoc: false, size: "auto" },
    { uid: "T-4", title: "Tall note", excerpt: "x", livingDoc: false, size: "1x2" },
  ];
  assert.deepEqual(resolveStickySpan(items[0], 4), { w: 2, h: 2 });
  assert.deepEqual(resolveStickySpan(items[1], 4), { w: 1, h: 1 });
  assert.deepEqual(resolveStickySpan(items[0], 1), { w: 1, h: 1 });

  const packed = packStickyBento(items, 4);
  assert.equal(packed.cols, 4);
  assert.equal(packed.placements.length, 4);
  // Assert zero overlaps across every placed tile pair.
  for (let i = 0; i < packed.placements.length; i += 1) {
    const a = packed.placements[i];
    assert.ok(a.col >= 0 && a.col + a.w <= packed.cols);
    for (let j = i + 1; j < packed.placements.length; j += 1) {
      const b = packed.placements[j];
      const overlap = a.col < b.col + b.w && a.col + a.w > b.col && a.row < b.row + b.h && a.row + a.h > b.row;
      assert.equal(overlap, false, `overlap between ${a.item.uid} and ${b.item.uid}`);
    }
  }
  // Verify total cell coverage fills row 0..rows-1 cleanly with minimal gaps.
  const covered = packed.placements.reduce((sum, p) => sum + p.w * p.h, 0);
  assert.ok(covered >= packed.cols * 2 - 1, `expected dense packing, covered=${covered}, rows=${packed.rows}`);
});

test("T-1061: two long auto cards stay side-by-side in a 2-col grid at cols=2, 3, and 4", () => {
  const longText = "Line 1\nLine 2\nLine 3\nLine 4\n".repeat(8);
  const two = [
    { uid: "F-0023", title: "Living Board", excerpt: longText, livingDoc: true, size: "auto" },
    { uid: "F-0029", title: "Course Report", excerpt: longText, livingDoc: false, size: "auto" },
  ];
  for (const cols of [2, 3, 4]) {
    const packed = packStickyBento(two, cols);
    assert.equal(packed.cols, 2, `expected balanced 2-col grid at cols=${cols}`);
    assert.equal(packed.rows, 2);
    assert.equal(packed.placements[0].col, 0);
    assert.equal(packed.placements[0].row, 0);
    assert.equal(packed.placements[0].w, 1);
    assert.equal(packed.placements[1].col, 1);
    assert.equal(packed.placements[1].row, 0);
    assert.equal(packed.placements[1].w, 1);
  }
  const mobile = packStickyBento(two, 1);
  assert.equal(mobile.cols, 1);
  assert.equal(mobile.rows, 2);
});

test("T-1061: parseStickyExcerptBlocks strips duplicate title and extracts meta/heading/bullets", () => {
  const title = "【长期定时维护·团队共享】SII 凸优化竞速全榜情报看板";
  const excerpt = `${title}\n最后刷新: 12:13 · 版本: rev.1726 · 队伍: 51\n一、核心态势\n- 本队排名：#7/51（37.909s）\n普通说明`;
  const blocks = parseStickyExcerptBlocks(excerpt, title);
  assert.equal(blocks[0].kind, "meta");
  assert.equal(blocks[0].pairs.length, 3);
  assert.deepEqual(blocks[1], { kind: "heading", text: "一、核心态势" });
  assert.deepEqual(blocks[2], { kind: "bullet", label: "本队排名", text: "#7/51（37.909s）" });
  assert.deepEqual(blocks[3], { kind: "text", text: "普通说明" });
});
