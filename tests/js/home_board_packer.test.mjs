// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/home_board_packer.test.mjs
// T-0890: Adaptive row packer tests — width-fill ON vs OFF (exact user x/w,
// partial rows, gaps, minPxWidth clamping without overlap, safe wrapping on
// narrow viewports without stretching to 12 columns).
import assert from "node:assert/strict";
import { test } from "node:test";

import { projectAdaptiveZone } from "../../ark_studio/web/js/home-board-packer.js";
import { HOME_WIDGETS, HOME_WIDGET_IDS } from "../../ark_studio/web/js/home-layout-model.js";

const WIDGET_BY_ID = new Map(HOME_WIDGETS.map((widget) => [widget.id, widget]));
const defOf = (id) => WIDGET_BY_ID.get(id);
const orderOf = (id) => HOME_WIDGET_IDS.indexOf(id);

const byId = (res, id) => res.items.find((item) => item.id === id);

test("projectAdaptiveZone autoFillWidth=false keeps single card at exact x and w without stretching to 12", () => {
  const items = [{ id: "hero", x: 3, y: 0, w: 6, h: 3 }];
  const filled = projectAdaptiveZone(items, { containerWidth: 1200, gap: 12, defOf, orderOf, autoFillWidth: true });
  assert.equal(byId(filled, "hero").renderX, 0);
  assert.equal(byId(filled, "hero").renderW, 12);

  const exact = projectAdaptiveZone(items, { containerWidth: 1200, gap: 12, defOf, orderOf, autoFillWidth: false });
  assert.equal(byId(exact, "hero").renderX, 3);
  assert.equal(byId(exact, "hero").renderW, 6);
  assert.equal(exact.adapted, false);
});

test("projectAdaptiveZone autoFillWidth=false preserves partial-width 4+4 rows and gaps", () => {
  const pair = [
    { id: "agents", x: 0, y: 0, w: 4, h: 4 },
    { id: "gpu", x: 4, y: 0, w: 4, h: 4 },
  ];
  const filled = projectAdaptiveZone(pair, { containerWidth: 1200, gap: 12, defOf, orderOf, autoFillWidth: true });
  assert.deepEqual([byId(filled, "agents").renderW, byId(filled, "gpu").renderW], [6, 6]);

  const exact = projectAdaptiveZone(pair, { containerWidth: 1200, gap: 12, defOf, orderOf, autoFillWidth: false });
  assert.deepEqual([byId(exact, "agents").renderX, byId(exact, "agents").renderW], [0, 4]);
  assert.deepEqual([byId(exact, "gpu").renderX, byId(exact, "gpu").renderW], [4, 4]);
  assert.equal(exact.adapted, false);

  // Gap between two widgets on the same row (e.g. middle card removed) stays intact.
  const gapped = [
    { id: "agents", x: 0, y: 0, w: 4, h: 4 },
    { id: "devices", x: 8, y: 0, w: 4, h: 4 },
  ];
  const exactGap = projectAdaptiveZone(gapped, { containerWidth: 1200, gap: 12, defOf, orderOf, autoFillWidth: false });
  assert.deepEqual([byId(exactGap, "agents").renderX, byId(exactGap, "agents").renderW], [0, 4]);
  assert.deepEqual([byId(exactGap, "devices").renderX, byId(exactGap, "devices").renderW], [8, 4]);
});

test("projectAdaptiveZone autoFillWidth=false enforces minCols without overlapping siblings", () => {
  // At 700px containerWidth, agents/gpu (minPxWidth 220) need minCols=4.
  // Two 3-col cards placed at x=0 and x=3 expand to 4+4 without overlap.
  const tight = [
    { id: "agents", x: 0, y: 0, w: 3, h: 4 },
    { id: "gpu", x: 3, y: 0, w: 3, h: 4 },
  ];
  const projected = projectAdaptiveZone(tight, { containerWidth: 700, gap: 12, defOf, orderOf, autoFillWidth: false });
  const a = byId(projected, "agents");
  const g = byId(projected, "gpu");
  assert.equal(a.renderRow, g.renderRow);
  assert.equal(a.renderW, 4);
  assert.equal(g.renderW, 4);
  assert.ok(a.renderX + a.renderW <= g.renderX, "siblings must not overlap");
  assert.ok(g.renderX + g.renderW <= 12, "row must stay within 12 cols");

  // Right-aligned pair that expands beyond 12 pulls left cleanly without overlap.
  const rightAligned = [
    { id: "agents", x: 6, y: 0, w: 3, h: 4 },
    { id: "gpu", x: 9, y: 0, w: 3, h: 4 },
  ];
  const pulled = projectAdaptiveZone(rightAligned, { containerWidth: 700, gap: 12, defOf, orderOf, autoFillWidth: false });
  const ra = byId(pulled, "agents");
  const rg = byId(pulled, "gpu");
  assert.equal(ra.renderRow, rg.renderRow);
  assert.equal(ra.renderX + ra.renderW <= rg.renderX, true);
  assert.equal(rg.renderX + rg.renderW <= 12, true);
});

test("projectAdaptiveZone autoFillWidth=false wraps narrow rows safely without stretching wrapped cards to 12", () => {
  // 3 monitors at 640px (minPxWidth 220+220+210+24 = 674 > 640) wrap into 2+1.
  // Each needs minCols=5 at 640px, so row 0 is 5+5 and wrapped row 1 stays width 5 (not 12).
  const trio = [
    { id: "agents", x: 0, y: 0, w: 4, h: 4 },
    { id: "gpu", x: 4, y: 0, w: 4, h: 4 },
    { id: "devices", x: 8, y: 0, w: 4, h: 4 },
  ];
  const wrapped = projectAdaptiveZone(trio, { containerWidth: 640, gap: 12, defOf, orderOf, autoFillWidth: false });
  const a = byId(wrapped, "agents");
  const g = byId(wrapped, "gpu");
  const d = byId(wrapped, "devices");
  assert.equal(wrapped.adapted, true);
  assert.equal(a.renderRow, g.renderRow);
  assert.equal(d.renderRow, a.renderRow + 1);
  assert.deepEqual([a.renderX, a.renderW], [0, 5]);
  assert.deepEqual([g.renderX, g.renderW], [5, 5]);
  assert.deepEqual([d.renderX, d.renderW], [0, 5]);

  // With autoFillWidth=true, the same 640px row still stretches to 6+6 and 12.
  const wrappedFill = projectAdaptiveZone(trio, { containerWidth: 640, gap: 12, defOf, orderOf, autoFillWidth: true });
  assert.deepEqual(
    [byId(wrappedFill, "agents").renderW, byId(wrappedFill, "gpu").renderW, byId(wrappedFill, "devices").renderW],
    [6, 6, 12],
  );
});
