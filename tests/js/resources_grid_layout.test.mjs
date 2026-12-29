// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/resources_grid_layout.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  AUTO_COLLAPSE_THRESHOLD,
  FOLD_ANIM_MS,
  GRID_LAYOUT_THRESHOLD,
  captureVisualMap,
  createFoldAnimator,
  defaultResourcesLayout,
  easeOutCubic,
  gridLayout,
  interpolateCard,
  linkDrawStyle,
  routeGridEdges,
  shouldAutoCollapse,
} from "../../ark_studio/web/js/resources-grid-layout.js";
import { layeredLayout } from "../../ark_studio/web/js/node-graph-layout.js";
import { desktopTopTabs, isTopTabActive } from "../../ark_studio/web/js/ui-mode.js";

function makeCard(id, kind, { label = id, state = "online", personal = false, w = 280, h = 82, rows = [] } = {}) {
  return { id, w, h, personal, rows, rowTops: rows.map((_, i) => i * 26), rowHeights: rows.map(() => 26),
    device: { id, kind, label, scope: personal ? "personal" : "shared", status: { state } } };
}

function makeCluster({ computes = 35, clients = 7, expanded = false } = {}) {
  const cards = [
    ...Array.from({ length: clients }, (_, i) => makeCard(`client:${i}`, i % 3 === 0 ? "phone" : "host", {
      label: `dev-${i + 1}`, state: i === 6 ? "stale" : "online", personal: true, h: expanded ? 86 : 60,
    })),
    makeCard("ark", "ark", { label: "ARK Hub", state: "online", h: expanded ? 160 : 82 }),
    ...Array.from({ length: computes }, (_, i) => {
      const st = i < 24 ? "online" : i < 31 ? "stale" : "offline";
      const gpus = i % 3 === 0 ? 8 : i % 3 === 1 ? 6 : 4;
      const rows = expanded ? Array.from({ length: gpus + 2 }, (_, j) => ({ id: `g${i}_${j}` })) : [];
      const h = expanded ? 82 + gpus * 50 + 50 + 68 : 82;
      return makeCard(`gpu:${i + 1}`, "gpu-server", { label: `srv-${i + 1}`, state: st, h, rows });
    }),
  ];
  const links = [
    ...Array.from({ length: clients }, (_, i) => ({ id: `c${i}`, source: `client:${i}`, target: "ark", kind: "paired" })),
    ...Array.from({ length: computes }, (_, i) => ({ id: `g${i}`, source: "ark", target: `gpu:${i + 1}`, kind: "ssh" })),
  ];
  return { cards, links };
}

function boundsOf(cards, positions) {
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const c of cards) {
    const p = positions.get(c.id);
    x0 = Math.min(x0, p.x - c.w / 2); x1 = Math.max(x1, p.x + c.w / 2);
    y0 = Math.min(y0, p.y - c.h / 2); y1 = Math.max(y1, p.y + c.h / 2);
  }
  return { x0, y0, x1, y1, w: x1 - x0, h: y1 - y0 };
}

function anyOverlap(cards, positions) {
  const placed = cards.map((c) => ({ id: c.id, w: c.w, h: c.h, ...positions.get(c.id) }));
  for (let i = 0; i < placed.length; i += 1) {
    for (let j = i + 1; j < placed.length; j += 1) {
      const a = placed[i], b = placed[j];
      const ox = Math.abs(a.x - b.x) < (a.w + b.w) / 2;
      const oy = Math.abs(a.y - b.y) < (a.h + b.h) / 2;
      if (ox && oy) return [a.id, b.id];
    }
  }
  return null;
}

test("layout and auto-collapse thresholds match T-1070 / T-1078 policy", () => {
  assert.equal(GRID_LAYOUT_THRESHOLD, 12);
  assert.equal(AUTO_COLLAPSE_THRESHOLD, 12);
  const eleven = Array.from({ length: 11 }, (_, i) => makeCard(`g${i}`, "gpu-server"));
  const twelve = [...eleven, makeCard("g11", "gpu-server")];
  assert.equal(defaultResourcesLayout(eleven), "layered");
  assert.equal(defaultResourcesLayout(twelve), "grid");
  assert.equal(shouldAutoCollapse(Array(11).fill({})), false);
  assert.equal(shouldAutoCollapse(Array(12).fill({})), true);
});

test("3-zone placement, state sorting, natural numeric labels, and zero overlaps", () => {
  const { cards, links } = makeCluster({ computes: 35, clients: 7, expanded: false });
  cards.push(makeCard("git:origin", "git-host", { label: "GitHub", state: "unknown", h: 56 }));
  const { positions, meta, stats } = gridLayout(cards, links, { aspect: 2.2 });

  assert.equal(anyOverlap(cards, positions), null, "no card overlaps");
  assert.equal(stats.clients, 7);
  assert.equal(stats.hubs, 1);
  assert.equal(stats.attaches, 1);
  assert.equal(stats.computes, 35);
  assert.ok(meta.cols >= 4 && meta.cols <= 7, `expected compact cols, got ${meta.cols}`);

  const hubX = positions.get("ark").x;
  for (const id of meta.leftIds) assert.ok(positions.get(id).x < hubX, `${id} left of hub`);
  for (const id of meta.computeIds) assert.ok(positions.get(id).x > hubX, `${id} right of hub`);
  assert.equal(positions.get("git:origin").x, hubX, "attached git-host stacks under hub");
  assert.ok(positions.get("git:origin").y > positions.get("ark").y, "git-host below hub");

  // Online cards appear before stale, which appear before offline (row-major reading order).
  const ordered = [...meta.computeIds].sort((a, b) => {
    const pa = positions.get(a), pb = positions.get(b);
    return (pa.y - pb.y) || (pa.x - pb.x);
  });
  const rank = { online: 0, stale: 1, offline: 2, unknown: 3 };
  const byId = new Map(cards.map((c) => [c.id, c]));
  for (let i = 1; i < ordered.length; i += 1) {
    assert.ok(rank[byId.get(ordered[i - 1]).device.status.state] <= rank[byId.get(ordered[i]).device.status.state]);
  }
  assert.equal(ordered[0], "gpu:1");
  assert.equal(ordered[1], "gpu:2");
  assert.equal(ordered[9], "gpu:10", "numeric sort keeps srv-10 after srv-9");
});

test("35-server grid massively shrinks height vs legacy layeredLayout (collapsed and expanded)", () => {
  for (const expanded of [false, true]) {
    const { cards, links } = makeCluster({ computes: 35, clients: 7, expanded });
    const nodes = cards.map((c) => ({ id: c.id, w: c.w, h: c.h }));
    const before = boundsOf(cards, layeredLayout(nodes, links, { maxLayer: 12, layerGap: 90, aspect: 1.6 }).positions);
    const after = boundsOf(cards, gridLayout(cards, links, { aspect: 1.6 }).positions);
    const reductionPct = (1 - after.h / before.h) * 100;
    assert.equal(anyOverlap(cards, gridLayout(cards, links, { aspect: 1.6 }).positions), null);
    assert.ok(reductionPct > 65, `expected >65% height reduction (expanded=${expanded}), got ${reductionPct.toFixed(1)}%`);
  }
});

test("routeGridEdges produces clean bus routes avoiding all non-endpoint cards", () => {
  const { cards, links } = makeCluster({ computes: 35, clients: 7, expanded: false });
  const { positions, meta } = gridLayout(cards, links, { aspect: 2.2 });
  const placed = cards.map((c) => ({ ...c, ...positions.get(c.id) }));
  const routes = routeGridEdges(placed, links, meta);
  assert.equal(routes.size, links.length);
  for (const link of links) {
    const route = routes.get(link.id);
    assert.ok(route.segments.length >= 1, link.id);
    assert.equal(route.bus, true);
    // Sample every cubic segment and ensure no interior point crosses a non-endpoint card.
    for (const seg of route.segments) {
      for (let step = 1; step < 8; step += 1) {
        const t = step / 8, u = 1 - t;
        const x = u ** 3 * seg[0] + 3 * u ** 2 * t * seg[2] + 3 * u * t ** 2 * seg[4] + t ** 3 * seg[6];
        const y = u ** 3 * seg[1] + 3 * u ** 2 * t * seg[3] + 3 * u * t ** 2 * seg[5] + t ** 3 * seg[7];
        for (const card of placed) {
          if (card.id === link.source || card.id === link.target) continue;
          const inside = x > card.x - card.w / 2 + 1 && x < card.x + card.w / 2 - 1
            && y > card.y - card.h / 2 + 1 && y < card.y + card.h / 2 - 1;
          assert.equal(inside, false, `link ${link.id} crossed card ${card.id} at (${x.toFixed(1)}, ${y.toFixed(1)})`);
        }
      }
    }
  }
  const quiet = linkDrawStyle(links[10], routes.get(links[10].id), { denseBus: true, hoverDevice: null });
  const hovered = linkDrawStyle(links[10], routes.get(links[10].id), { denseBus: true, hoverDevice: links[10].target });
  assert.equal(quiet.quietBus, true);
  assert.equal(hovered.quietBus, false);
  assert.ok(hovered.width > quiet.width);
});

test("fixedCols expansion shifts only cards in the same column", () => {
  const { cards, links } = makeCluster({ computes: 18, clients: 2, expanded: false });
  const initial = gridLayout(cards, links, { aspect: 2.0 });
  const targetId = [...initial.meta.computeColOf.entries()].find(([, col]) => col === 1)[0];
  const expandedCards = cards.map((c) => (c.id === targetId ? { ...c, h: 420 } : c));
  const after = gridLayout(expandedCards, links, { aspect: 2.0, fixedCols: initial.meta.cols, anchorTop: initial.meta.rightTop });
  assert.equal(after.meta.cols, initial.meta.cols);
  for (const [id, col] of initial.meta.computeColOf) {
    assert.equal(after.positions.get(id).x, initial.positions.get(id).x, `${id} x stays locked`);
    if (col !== 1) assert.equal(after.positions.get(id).y, initial.positions.get(id).y, `col ${col} untouched`);
  }
  assert.equal(anyOverlap(expandedCards, after.positions), null);
});

test("fold/expand tween controller smoothly interpolates, reverses rapidly, and cancels cleanly", () => {
  assert.equal(FOLD_ANIM_MS, 180);
  assert.equal(easeOutCubic(0), 0);
  assert.equal(easeOutCubic(1), 1);
  assert.ok(easeOutCubic(0.5) > 0.8);

  const a = makeCard("g1", "gpu-server", { h: 82, rows: [] });
  const b = makeCard("g1", "gpu-server", { h: 320, rows: [{ id: "r0" }] });
  const from = captureVisualMap([{ ...a, x: 100, y: 41 }]);
  const mid = interpolateCard(from.get("g1"), { ...b, x: 100, y: 160 }, 0.5);
  assert.ok(mid.h > 82 && mid.h < 320);
  assert.ok(mid.rowAlpha > 0 && mid.rowAlpha < 1);
  assert.equal(mid.animating, true);

  // Mid-flight reversal snapshot keeps the live height rather than snapping to 320.
  const revSnap = captureVisualMap([{ ...b, x: 100, y: 160 }], { from, progress: 0.5 });
  assert.equal(revSnap.get("g1").h, mid.h);

  let nowMs = 0, nextId = 1, draws = 0, doneCount = 0;
  const scheduled = new Map();
  const animator = createFoldAnimator({
    draw: () => { draws += 1; },
    onDone: () => { doneCount += 1; },
    raf: (fn) => { const id = nextId++; scheduled.set(id, fn); return id; },
    cancelRaf: (id) => { scheduled.delete(id); },
    now: () => nowMs,
    isReducedMotion: () => false,
  });
  animator.start(from);
  assert.ok(animator.active && scheduled.size === 1);
  // Rapid second toggle cancels the first rAF immediately.
  animator.start(revSnap);
  assert.equal(scheduled.size, 1, "only one active rAF frame");
  nowMs = FOLD_ANIM_MS;
  const [[, tick]] = [...scheduled.entries()];
  tick(nowMs);
  assert.equal(animator.active, null);
  assert.equal(doneCount, 1);
  assert.ok(draws >= 3);
});

test("Simple Mode desktop topbar places Resources right after Sessions with exclusive active state", () => {
  const ws = [
    ["home", "nav.home", "home"],
    ["research", "nav.research", "bulb"],
    ["map", "nav.map", "map"],
    ["execute", "nav.execute", "play"],
    ["output", "nav.output", "layers"],
    ["editor", "nav.editor", "edit"],
  ];
  assert.deepEqual(
    desktopTopTabs(ws, "simple").map((x) => x[0]),
    ["home", "map", "execute", "resources"],
  );
  assert.equal(desktopTopTabs(ws, "simple")[3][1], "resources.tab");
  assert.deepEqual(
    desktopTopTabs(ws, "full").map((x) => x[0]),
    ["home", "research", "map", "execute", "output", "editor"],
  );
  assert.equal(isTopTabActive("resources", "execute", "resources", "simple"), true);
  assert.equal(isTopTabActive("execute", "execute", "resources", "simple"), false);
  assert.equal(isTopTabActive("execute", "execute", "sessions", "simple"), true);
  assert.equal(isTopTabActive("resources", "execute", "sessions", "simple"), false);
  assert.equal(isTopTabActive("execute", "execute", "resources", "full"), true);
});
