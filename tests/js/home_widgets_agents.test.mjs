// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";

// Minimal DOM shim matching tests/js/home_widgets_gpu.test.mjs with SVG class support.
class FakeNode {
  constructor() { this.children = []; }
}
class FakeText extends FakeNode {
  constructor(data) { super(); this.data = String(data); }
  get textContent() { return this.data; }
}
class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag).toUpperCase();
    this.className = "";
    this.dataset = {};
    this.attrs = {};
    this.style = { setProperty: (k, v) => { this.style[k] = String(v); } };
    this.listeners = new Map();
    this.classList = {
      add: (...cls) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) s.add(c);
        this.className = [...s].join(" ");
        this.attrs.class = this.className;
      },
      toggle: (c, force) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        if (force === undefined ? !s.has(c) : force) s.add(c);
        else s.delete(c);
        this.className = [...s].join(" ");
        this.attrs.class = this.className;
      },
    };
  }
  appendChild(child) { this.children.push(child); return child; }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k === "class") this.className = String(v);
  }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  dispatch(type, evt = {}) {
    for (const fn of this.listeners.get(type) || []) fn(evt);
  }
  set textContent(v) { this.children = v ? [new FakeText(v)] : []; }
  get textContent() { return this.children.map((c) => c.textContent || "").join(""); }
  set innerHTML(v) { this.children = v ? [new FakeText(v)] : []; }
  hasClass(cls) { return this.className.split(/\s+/).includes(cls); }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) {
      if (c instanceof FakeElement) c.findAll(pred, out);
    }
    return out;
  }
}

const memStorage = new Map();
globalThis.Node = FakeNode;
globalThis.localStorage = {
  getItem: (k) => (memStorage.has(k) ? memStorage.get(k) : null),
  setItem: (k, v) => memStorage.set(k, String(v)),
  removeItem: (k) => memStorage.delete(k),
};
globalThis.window = {
  location: { href: "http://127.0.0.1/", origin: "http://127.0.0.1", pathname: "/", search: "" },
  addEventListener() {},
};
globalThis.location = globalThis.window.location;
globalThis.navigator = { language: "en-US" };
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  documentElement: new FakeElement("html"),
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
};

const {
  AGENT_SERIES_COUNT,
  normalizePulse,
  sessionSeriesColor,
} = await import("../../ark_studio/web/js/home-widgets-model.js");
const { runtimeCommandPanel } = await import("../../ark_studio/web/js/home-widgets.js");
const { setLang } = await import("../../ark_studio/web/js/i18n.js");
setLang("en");

function renderAgentsCard(pulse, variant, { compact = false, curveGroup = null, curveSmooth = null, mobileDeck = false, onOpenSession = null } = {}) {
  memStorage.clear();
  const scope = compact ? "myboard:p1" : "p1";
  const key = `ark.homeWidgets:alice:${scope}`;
  memStorage.set(key, JSON.stringify({ agents: variant }));
  if (curveGroup) memStorage.set(`${key}:curveGroup`, curveGroup);
  if (curveSmooth != null) memStorage.set("ark.home.curveSmooth", curveSmooth ? "1" : "0");
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse,
    projectId: "p1",
    compact,
    mobileDeck,
    layout: "monitors",
    onOpenSession,
  });
  const card = root.findAll((el) => el.hasClass("hw-agents-card"))[0];
  assert.ok(card, "expected hw-agents-card");
  return card;
}

test("model exports AGENT_SERIES_COUNT=8, sessionSeriesColor wraps cleanly, and normalizePulse preserves rollup fields", () => {
  assert.equal(AGENT_SERIES_COUNT, 8);
  assert.equal(sessionSeriesColor(0), "var(--hw-series-0)");
  assert.equal(sessionSeriesColor(7), "var(--hw-series-7)");
  assert.equal(sessionSeriesColor(9), "var(--hw-series-1)");
  assert.equal(sessionSeriesColor(-1), "var(--hw-series-7)");

  const p = normalizePulse({
    agents: {
      running: 1,
      total: 1,
      items: [{
        id: "s_main1",
        title: "Alpha",
        state: "running",
        child_sessions: 3,
        child_sessions_running: 2,
        subagents_running: 3,
        bg_tasks_running: 1,
        color_index: 2,
        tokens: 8400,
      }],
    },
    token_series: {
      buckets: Array.from({ length: 12 }, (_, i) => ({ total: i * 100, events: 1 })),
      sessions: [{
        id: "s_main1",
        title: "Alpha",
        state: "running",
        child_sessions: 3,
        total_tokens: 8400,
        tokens_1h: 6600,
        color_index: 2,
        buckets: [0, 100, 200, 300, 400, 500, 600, 700, 800, 900, 1000, 1100],
      }],
    },
  });
  assert.equal(p.agents.items[0].child_sessions, 3);
  assert.equal(p.agents.items[0].child_sessions_running, 2);
  assert.equal(p.agents.items[0].color_index, 2);
  assert.equal(p.token_series.sessions.length, 1);
  assert.equal(p.token_series.sessions[0].color_index, 2);
  assert.equal(p.token_series.sessions[0].child_sessions, 3);
  assert.equal(p.token_series.sessions[0].tokens_1h, 6600);
});

test("token-curve renders multi-session colored curves with total-ref, legend badges, hover highlight, and click-to-open", () => {
  const opened = [];
  const pulse = {
    agents: {
      running: 2,
      waiting: 0,
      errored: 0,
      total: 2,
      items: [
        { id: "s_a", title: "Alpha Main", state: "running", child_sessions: 2, color_index: 0, tokens: 9000 },
        { id: "s_b", title: "Beta Main", state: "running", child_sessions: 0, color_index: 1, tokens: 4500 },
      ],
    },
    token_series: {
      buckets: [0, 500, 1500, 2000, 3000, 2500, 1000, 1000, 500, 500, 500, 500].map((total) => ({ total, events: total > 0 ? 1 : 0 })),
      sessions: [
        { id: "s_a", title: "Alpha Main", state: "running", child_sessions: 2, total_tokens: 9000, tokens_1h: 9000, color_index: 0, buckets: [0, 500, 1000, 1500, 2000, 1500, 500, 500, 500, 500, 500, 0] },
        { id: "s_b", title: "Beta Main", state: "running", child_sessions: 0, total_tokens: 4500, tokens_1h: 4500, color_index: 1, buckets: [0, 0, 500, 500, 1000, 1000, 500, 500, 0, 0, 0, 500] },
      ],
    },
  };
  const card = renderAgentsCard(pulse, "token-curve", { onOpenSession: (id) => opened.push(id) });
  const totalRef = card.findAll((el) => el.hasClass("total-ref"));
  assert.equal(totalRef.length, 1, "expected dashed total-ref line when >=2 sessions");

  const lines = card.findAll((el) => el.hasClass("hw-curve-line") && el.hasClass("is-session"));
  assert.equal(lines.length, 2);
  assert.equal(lines[0].getAttribute("style"), "--series-color:var(--hw-series-0)");
  assert.equal(lines[1].getAttribute("style"), "--series-color:var(--hw-series-1)");

  const chips = card.findAll((el) => el.hasClass("hw-legend-chip"));
  assert.equal(chips.length, 2);
  assert.equal(chips[0].style["--series-color"], "var(--hw-series-0)");
  assert.equal(chips[0].findAll((el) => el.hasClass("hw-legend-swatch")).length, 1);
  assert.equal(chips[0].findAll((el) => el.hasClass("hw-legend-child"))[0]?.textContent, "+2");
  assert.equal(chips[0].findAll((el) => el.hasClass("hw-legend-val"))[0]?.textContent, "9.0k");

  // Hover highlight toggles is-hovering on wrapper and is-active on hovered session line.
  const wrap = card.findAll((el) => el.hasClass("hw-chart-wrap"))[0];
  chips[0].dispatch("mouseenter");
  assert.ok(wrap.hasClass("is-hovering"));
  assert.ok(lines[0].hasClass("is-active"));
  assert.ok(!lines[1].hasClass("is-active"));
  chips[0].dispatch("mouseleave");
  assert.ok(!wrap.hasClass("is-hovering"));

  // Click opens main session.
  chips[1].dispatch("click");
  assert.deepEqual(opened, ["s_b"]);
});

test("token-curve renders single session with colored area fill and legacy fallback when series is empty", () => {
  const single = renderAgentsCard({
    agents: { running: 1, total: 1, items: [{ id: "s_only", title: "Solo", state: "running", color_index: 3, tokens: 1200 }] },
    token_series: {
      buckets: [{ total: 1200, events: 1 }],
      sessions: [{ id: "s_only", title: "Solo", state: "running", color_index: 3, tokens_1h: 1200, buckets: [0, 0, 1200] }],
    },
  }, "token-curve");
  assert.equal(single.findAll((el) => el.hasClass("total-ref")).length, 0);
  assert.equal(single.findAll((el) => el.hasClass("hw-curve-area") && el.hasClass("is-session")).length, 1);
  assert.equal(single.findAll((el) => el.hasClass("hw-curve-line") && el.hasClass("is-session"))[0].getAttribute("style"), "--series-color:var(--hw-series-3)");

  const legacy = renderAgentsCard({
    agents: { running: 0, total: 0, items: [] },
    token_series: {
      buckets: [{ total: 200, cache_read: 50, events: 1 }, { total: 400, cache_read: 80, events: 1 }],
      sessions: [],
    },
  }, "token-curve");
  assert.equal(legacy.findAll((el) => el.hasClass("hw-curve-line") && el.hasClass("primary")).length, 1);
  assert.equal(legacy.findAll((el) => el.hasClass("hw-curve-area") && el.hasClass("primary")).length, 1);
});

test("agent list and swimlane timeline show rolled-up child badge and matching series colors", () => {
  const pulse = {
    agents: {
      running: 1,
      waiting: 0,
      errored: 0,
      total: 1,
      items: [{
        id: "s_root",
        title: "Root Coordinator",
        state: "running",
        model: "claude-opus",
        child_sessions: 4,
        child_sessions_running: 2,
        subagents_running: 3,
        bg_tasks_running: 1,
        color_index: 5,
        tokens: 18500,
      }],
    },
    token_series: { buckets: [], sessions: [] },
  };

  const listCard = renderAgentsCard(pulse, "list");
  const headText = listCard.findAll((el) => el.hasClass("hw-title-row"))[0]?.textContent || "";
  assert.ok(headText.includes("3 sub"), `expected header subagents pill, got ${headText}`);
  assert.ok(headText.includes("1 bg"), `expected header bg_tasks pill, got ${headText}`);
  const row = listCard.findAll((el) => el.hasClass("hw-agent-row"))[0];
  assert.ok(row);
  assert.equal(row.style["--series-color"], "var(--hw-series-5)");
  assert.equal(row.findAll((el) => el.hasClass("hw-agent-swatch")).length, 1);
  assert.equal(row.findAll((el) => el.hasClass("hw-child-badge"))[0]?.textContent, "+4");
  assert.ok(row.textContent.includes("3 sub"));
  assert.ok(row.textContent.includes("1 bg"));

  const laneCard = renderAgentsCard(pulse, "timeline");
  const bar = laneCard.findAll((el) => el.hasClass("hw-lane-bar"))[0];
  assert.ok(bar && bar.hasClass("is-session"));
  assert.equal(bar.style["--series-color"], "var(--hw-series-5)");
  assert.equal(laneCard.findAll((el) => el.hasClass("hw-dot")).length, 1);
});

test("T-0332 high-res 60-bucket token-curve declutters dots and drives crosshair + tooltip hover cleanly", () => {
  const baseMs = Date.parse("2026-12-05T14:00:00Z");
  const buckets60 = Array.from({ length: 60 }, (_, i) => ({
    at: new Date(baseMs + i * 60_000).toISOString(),
    total: i === 20 ? 8000 : (i === 50 ? 2500 : (i % 2 === 0 ? 400 : 0)),
    cache_read: i === 20 ? 1500 : 0,
    events: i % 2 === 0 ? 1 : 0,
  }));
  const pulse = {
    agents: {
      running: 2,
      waiting: 0,
      errored: 0,
      total: 2,
      items: [
        { id: "s_hi1", title: "HighRes A", state: "running", color_index: 0, tokens: 18000 },
        { id: "s_hi2", title: "HighRes B", state: "running", color_index: 2, tokens: 6000 },
      ],
    },
    token_series: {
      window_label: "1h",
      window_min: 60,
      bucket_min: 1,
      buckets: buckets60,
      sessions: [
        {
          id: "s_hi1", title: "HighRes A", state: "running", color_index: 0, tokens_1h: 18000,
          buckets: Array.from({ length: 60 }, (_, i) => (i === 20 ? 6000 : (i === 50 ? 2000 : (i % 2 === 0 ? 300 : 0)))),
        },
        {
          id: "s_hi2", title: "HighRes B", state: "running", color_index: 2, tokens_1h: 6000,
          buckets: Array.from({ length: 60 }, (_, i) => (i === 20 ? 2000 : (i === 50 ? 500 : (i % 2 === 0 ? 100 : 0)))),
        },
      ],
    },
  };
  const card = renderAgentsCard(pulse, "token-curve");
  // Decluttered: 2 series × 2 highlight dots (peak + latest) = 4 static dots, NOT 60+ beads!
  const staticDots = card.findAll((el) => el.hasClass("hw-curve-dot") && el.hasClass("is-session"));
  assert.equal(staticDots.length, 4);

  const svg = card.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  const crosshair = card.findAll((el) => el.hasClass("hw-curve-crosshair"))[0];
  const hoverDots = card.findAll((el) => el.hasClass("hw-curve-hover-dot"));
  const tooltip = card.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];
  assert.ok(crosshair && tooltip && hoverDots.length === 2);
  assert.ok(!crosshair.hasClass("is-visible"));
  assert.ok(!tooltip.hasClass("is-visible"));

  // Hover near bucket 20 (left half of 320px chart: padLeft=38, plotW=272 -> x ≈ 38 + (20/59)*272 ≈ 130).
  svg.dispatch("mousemove", { clientX: 130 });
  assert.ok(crosshair.hasClass("is-visible"));
  assert.ok(hoverDots.every((d) => d.hasClass("is-visible")));
  assert.ok(tooltip.hasClass("is-visible"));
  assert.equal(tooltip.dataset.bucketIndex, "20");
  assert.ok(!tooltip.hasClass("is-flip-left"));
  assert.ok(tooltip.textContent.includes("8.0k"));
  assert.ok(tooltip.textContent.includes("HighRes A"));
  assert.ok(tooltip.textContent.includes("HighRes B"));

  // Hover near bucket 50 (right half -> tooltip flips left).
  svg.dispatch("mousemove", { clientX: 270 });
  assert.ok(tooltip.hasClass("is-flip-left"));

  // Leave hides crosshair, hover dots, and tooltip.
  svg.dispatch("mouseleave");
  assert.ok(!crosshair.hasClass("is-visible"));
  assert.ok(hoverDots.every((d) => !d.hasClass("is-visible")));
  assert.ok(!tooltip.hasClass("is-visible"));

  // Touch pointermove must not stick hover state open.
  svg.dispatch("pointermove", { pointerType: "touch", clientX: 130 });
  assert.ok(!tooltip.hasClass("is-visible"));
});

test("T-0332 renderAgentTimeline renders mobile-style segmented time-cell swimlanes with window pill and axis", () => {
  const opened = [];
  const baseMs = Date.parse("2026-12-05T14:00:00Z");
  const buckets60 = Array.from({ length: 60 }, (_, i) => ({
    at: new Date(baseMs + i * 60_000).toISOString(),
    total: i < 30 ? 0 : 1000,
    events: i < 30 ? 0 : 1,
  }));
  const pulse = {
    agents: {
      running: 1,
      waiting: 0,
      errored: 0,
      total: 2,
      items: [
        { id: "s_lane1", title: "Runner Alpha", state: "running", project_name: "ARK", child_sessions: 2, color_index: 1, tokens: 24000 },
        { id: "s_lane2", title: "Runner Beta", state: "idle", project_name: "Lab", color_index: 4, tokens: 6000 },
      ],
    },
    token_series: {
      window_label: "1h",
      window_min: 60,
      bucket_min: 1,
      buckets: buckets60,
      sessions: [
        {
          id: "s_lane1", title: "Runner Alpha", state: "running", child_sessions: 2, color_index: 1, tokens_1h: 24000,
          buckets: Array.from({ length: 60 }, (_, i) => (i >= 30 ? 800 : 0)),
        },
        {
          id: "s_lane2", title: "Runner Beta", state: "idle", color_index: 4, tokens_1h: 6000,
          buckets: Array.from({ length: 60 }, (_, i) => (i >= 45 ? 400 : 0)),
        },
      ],
    },
  };

  // Desktop: 60 buckets -> 20 cells per lane.
  const desktopCard = renderAgentsCard(pulse, "timeline", { onOpenSession: (id) => opened.push(id) });
  const tl = desktopCard.findAll((el) => el.hasClass("hw-timeline") && el.hasClass("is-segmented"))[0];
  assert.ok(tl, "expected segmented hw-timeline");
  const winBtn = desktopCard.findAll((el) => el.hasClass("hw-curve-win-btn"))[0];
  assert.ok(winBtn && winBtn.textContent === "(1h)");
  const lanes = desktopCard.findAll((el) => el.hasClass("hw-lane-segmented"));
  assert.equal(lanes.length, 2);
  assert.equal(lanes[0].dataset.sessionId, "s_lane1");
  assert.equal(lanes[0].findAll((el) => el.hasClass("hw-lane-dot") && el.hasClass("is-live")).length, 1);
  assert.equal(lanes[0].findAll((el) => el.hasClass("hw-child-badge"))[0]?.textContent, "+2");
  const cells0 = lanes[0].findAll((el) => el.hasClass("hw-lane-cell"));
  assert.equal(cells0.length, 20);
  assert.equal(cells0.filter((c) => c.hasClass("is-empty")).length, 10);
  assert.equal(cells0.filter((c) => c.hasClass("is-active")).length, 10);
  assert.equal(cells0[19].style["--series-color"], "var(--hw-series-1)");
  assert.equal(cells0[19].style["--cell-alpha"], "100%");
  assert.ok(cells0[19].attrs.title.includes("2.4k tokens"));

  // Shared bottom axis row has 3 ticks (-1h, -30m, now).
  const ticks = desktopCard.findAll((el) => el.hasClass("hw-lane-tick")).map((el) => el.textContent);
  assert.deepEqual(ticks, ["-1h", "-30m", "now"]);

  // Click opens session.
  lanes[1].dispatch("click");
  assert.deepEqual(opened, ["s_lane2"]);

  // Compact mode: 60 buckets -> 15 cells per lane.
  const compactCard = renderAgentsCard(pulse, "timeline", { compact: true });
  const compactLanes = compactCard.findAll((el) => el.hasClass("hw-lane-segmented"));
  assert.equal(compactLanes[0].findAll((el) => el.hasClass("hw-lane-cell")).length, 15);
});

test("T-0332 regressions: grouped cache isolation, narrow clamping, short-pane row cap, touch mousemove, ResizeObserver hide, swimlane zero-window", () => {
  const baseMs = Date.parse("2026-12-05T14:00:00Z");
  const buckets60 = Array.from({ length: 60 }, (_, i) => ({
    at: new Date(baseMs + i * 60_000).toISOString(),
    total: i === 20 ? 15000 : 0,
    cache_read: i === 20 ? 9500 : 0,
    events: i === 20 ? 6 : 0,
  }));

  // 1. Grouped single-session pane must NOT leak workspace-wide cache_read into tooltip,
  //    while multi-session short sub-pane (h=92 < 100) caps active rows to 3.
  const groupedPulse = {
    agents: {
      running: 6,
      waiting: 0,
      errored: 0,
      total: 6,
      items: [
        { id: "c1", title: "Claude Solo", state: "running", provider: "claude", color_index: 0, tokens: 5000 },
        ...Array.from({ length: 5 }, (_, k) => ({
          id: `x${k + 1}`,
          title: `Codex ${k + 1}`,
          state: "running",
          provider: "codex",
          color_index: k + 1,
          tokens: (5 - k) * 1000,
        })),
      ],
    },
    token_series: {
      window_label: "1h",
      window_min: 60,
      bucket_min: 1,
      buckets: buckets60,
      sessions: [
        {
          id: "c1", title: "Claude Solo", state: "running", provider: "claude", color_index: 0, tokens_1h: 5000,
          buckets: Array.from({ length: 60 }, (_, i) => (i === 20 ? 5000 : 0)),
        },
        ...Array.from({ length: 5 }, (_, k) => ({
          id: `x${k + 1}`, title: `Codex ${k + 1}`, state: "running", provider: "codex", color_index: k + 1, tokens_1h: (5 - k) * 1000,
          buckets: Array.from({ length: 60 }, (_, i) => (i === 20 ? (5 - k) * 400 : 0)),
        })),
      ],
    },
  };
  const groupedCard = renderAgentsCard(groupedPulse, "token-curve", { curveGroup: "provider" });
  const panes = groupedCard.findAll((el) => el.hasClass("hw-curve-pane"));
  assert.equal(panes.length, 2);
  const claudePane = panes.find((p) => p.dataset.groupKey === "claude");
  const codexPane = panes.find((p) => p.dataset.groupKey === "codex");
  assert.ok(claudePane && codexPane);

  // Single-session grouped pane: hover bucket 20 -> shows 5.0k tok, NO global Cache row (9.5k).
  const claudeSvg = claudePane.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  const claudeTip = claudePane.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];
  claudeSvg.dispatch("mousemove", { clientX: 130 });
  assert.ok(claudeTip.hasClass("is-visible"));
  assert.ok(claudeTip.textContent.includes("5.0k"));
  assert.ok(!claudeTip.textContent.includes("Cache"), `unexpected Cache row in single-session tooltip: ${claudeTip.textContent}`);
  assert.ok(!claudeTip.textContent.includes("9.5k"));
  assert.equal(claudeTip.style.right, "auto");

  // Multi-session short sub-pane (height=92 < 100): caps 5 active sessions to 3 rows.
  const codexSvg = codexPane.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  const codexTip = codexPane.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];
  codexSvg.dispatch("mousemove", { clientX: 130 });
  assert.ok(codexTip.hasClass("is-visible"));
  assert.equal(codexTip.findAll((el) => el.hasClass("hw-tip-row")).length, 3);

  // 2. Narrow width clamping (240px & 320px) + ResizeObserver repaint hides open tooltip.
  const prevRO = globalThis.ResizeObserver;
  const roInstances = [];
  globalThis.ResizeObserver = class FakeRO {
    constructor(cb) { this.cb = cb; roInstances.push(this); }
    observe(target) { this.target = target; }
    disconnect() {}
    trigger(width, height) { this.cb([{ target: this.target, contentRect: { width, height } }]); }
  };
  try {
    const narrowCard = renderAgentsCard(groupedPulse, "token-curve");
    const svg = narrowCard.findAll((el) => el.hasClass("hw-svg-chart"))[0];
    const tip = narrowCard.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];

    // Check 320px default clamping on both edges.
    for (const x of [40, 170, 305]) {
      svg.dispatch("mousemove", { clientX: x });
      const left320 = Number.parseFloat(tip.style.left);
      assert.equal(tip.style.right, "auto");
      assert.ok(left320 >= 4 && left320 <= 320 - 168 - 4, `320px left=${left320} out of bounds for x=${x}`);
    }

    // Resize to narrow 240px -> open tooltip must be hidden by ResizeObserver repaint.
    assert.ok(tip.hasClass("is-visible"));
    roInstances[roInstances.length - 1].trigger(240, 136);
    assert.ok(!tip.hasClass("is-visible"), "ResizeObserver repaint must hide stale tooltip");

    // Hover across 240px width -> tooltip left stays clamped within [4, 240 - 168 - 4 = 68].
    for (const x of [42, 132, 145, 225]) {
      svg.dispatch("mousemove", { clientX: x });
      const left240 = Number.parseFloat(tip.style.left);
      assert.equal(tip.style.right, "auto");
      assert.ok(left240 >= 4 && left240 <= 240 - 168 - 4, `240px left=${left240} out of bounds for x=${x}`);
    }
  } finally {
    globalThis.ResizeObserver = prevRO;
  }

  // 3. Touch pointerdown(touch) + synthesized compatibility mousemove must NOT open tooltip,
  //    and touchCurve (mobileDeck) ignores mousemove entirely.
  const desktopCard = renderAgentsCard(groupedPulse, "token-curve");
  const dSvg = desktopCard.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  const dTip = desktopCard.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];
  dSvg.dispatch("pointerdown", { pointerType: "touch" });
  dSvg.dispatch("mousemove", { clientX: 130 });
  assert.ok(!dTip.hasClass("is-visible"), "synthesized mousemove after touch pointerdown must be ignored");

  const mobileCard = renderAgentsCard(groupedPulse, "token-curve", { mobileDeck: true });
  const mSvg = mobileCard.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  const mTip = mobileCard.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];
  mSvg.dispatch("mousemove", { clientX: 130 });
  assert.ok(!mTip.hasClass("is-visible"), "touchCurve must ignore mousemove");

  // 3b. Legacy aggregate fallback curve (seriesCurves.length === 0) DOES show Cache from g.cached.
  const fallbackPulse = {
    agents: { running: 0, waiting: 0, errored: 0, total: 0, items: [] },
    token_series: { window_label: "1h", window_min: 60, bucket_min: 1, buckets: buckets60, sessions: [] },
  };
  const fallbackCard = renderAgentsCard(fallbackPulse, "token-curve");
  const fSvg = fallbackCard.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  const fTip = fallbackCard.findAll((el) => el.hasClass("hw-curve-tooltip"))[0];
  fSvg.dispatch("mousemove", { clientX: 130 });
  assert.ok(fTip.hasClass("is-visible"));
  assert.ok(fTip.textContent.includes("Cache") && fTip.textContent.includes("9.5k"));

  // 4. Segmented swimlane shows agentStateLabel (not lifetime m.tokens) when active window buckets sum to 0.
  const zeroWindowPulse = {
    agents: {
      running: 1,
      waiting: 0,
      errored: 0,
      total: 1,
      items: [
        { id: "s_zero", title: "Quiet Runner", state: "running", color_index: 0, tokens: 88000 },
      ],
    },
    token_series: {
      window_label: "1h",
      window_min: 60,
      bucket_min: 1,
      buckets: Array.from({ length: 60 }, (_, i) => ({
        at: new Date(baseMs + i * 60_000).toISOString(),
        total: 0,
        events: 0,
      })),
      sessions: [
        {
          id: "s_zero", title: "Quiet Runner", state: "running", color_index: 0,
          tokens_1h: 0, total_tokens: 88000,
          buckets: new Array(60).fill(0),
        },
      ],
    },
  };
  const zeroLaneCard = renderAgentsCard(zeroWindowPulse, "timeline");
  const laneVal = zeroLaneCard.findAll((el) => el.hasClass("hw-lane-val"))[0];
  const lanePeak = zeroLaneCard.findAll((el) => el.hasClass("hw-lane-peak"))[0];
  assert.equal(laneVal?.textContent, "Running");
  assert.ok(!laneVal?.textContent.includes("88"), `should not display lifetime tokens: ${laneVal?.textContent}`);
  assert.equal(lanePeak?.textContent, "Peak 0");

  // 5. CSS guard: hover-dot legend dimming rules must require .is-visible so hidden dots never appear as ghosts.
  const css = fs.readFileSync(path.resolve("ark_studio/web/css/app.css"), "utf8");
  assert.ok(css.includes(".hw-chart-wrap.is-hovering .hw-curve-hover-dot.is-session.is-visible:not(.is-active)"));
  assert.ok(css.includes(".hw-curve-pane.is-hovering .hw-curve-hover-dot.is-session.is-visible:not(.is-active)"));
  assert.ok(!css.includes(".hw-curve-hover-dot.is-session:not(.is-active)"));
});

test("T-0335 curveSmooth toggle switches multi-session, grouped sub-pane, and legacy fallback paths between C and L", () => {
  const multiPulse = {
    agents: {
      running: 2,
      waiting: 0,
      errored: 0,
      total: 2,
      items: [
        { id: "s_a", title: "Alpha", state: "running", provider: "claude", color_index: 0, tokens: 9000 },
        { id: "s_b", title: "Beta", state: "running", provider: "codex", color_index: 1, tokens: 6000 },
      ],
    },
    token_series: {
      buckets: [0, 500, 1800, 1200, 2600, 900, 400, 0].map((total) => ({ total, events: total > 0 ? 1 : 0 })),
      sessions: [
        { id: "s_a", title: "Alpha", provider: "claude", state: "running", color_index: 0, tokens_1h: 4900, buckets: [0, 300, 1200, 700, 1800, 600, 300, 0] },
        { id: "s_b", title: "Beta", provider: "codex", state: "running", color_index: 1, tokens_1h: 2500, buckets: [0, 200, 600, 500, 800, 300, 100, 0] },
      ],
    },
  };

  // 1. Multi-session ungrouped: total-ref + per-session lines.
  const smoothMulti = renderAgentsCard(multiPulse, "token-curve", { curveSmooth: true });
  assert.equal(smoothMulti.findAll((el) => el.hasClass("hw-chart-wrap"))[0].dataset.curveSmooth, "1");
  for (const pathEl of smoothMulti.findAll((el) => el.hasClass("hw-curve-line"))) {
    assert.match(pathEl.getAttribute("d"), /C\d/, "expected C in smooth multi-session curve");
  }
  const linearMulti = renderAgentsCard(multiPulse, "token-curve", { curveSmooth: false });
  assert.equal(linearMulti.findAll((el) => el.hasClass("hw-chart-wrap"))[0].dataset.curveSmooth, "0");
  for (const pathEl of linearMulti.findAll((el) => el.hasClass("hw-curve-line"))) {
    const d = pathEl.getAttribute("d");
    assert.ok(!d.includes("C") && d.includes("L"), `expected polyline L in linear multi-session curve: ${d}`);
  }

  // 2. Grouped sub-panes (provider).
  const smoothGrouped = renderAgentsCard(multiPulse, "token-curve", { curveGroup: "provider", curveSmooth: true });
  assert.equal(smoothGrouped.findAll((el) => el.hasClass("hw-chart-wrap"))[0].dataset.curveSmooth, "1");
  const smoothGroupLines = smoothGrouped.findAll((el) => el.hasClass("hw-curve-line"));
  assert.equal(smoothGroupLines.length, 2);
  for (const pathEl of smoothGroupLines) {
    assert.match(pathEl.getAttribute("d"), /C\d/, "expected C in smooth grouped sub-pane");
  }
  const linearGrouped = renderAgentsCard(multiPulse, "token-curve", { curveGroup: "provider", curveSmooth: false });
  assert.equal(linearGrouped.findAll((el) => el.hasClass("hw-chart-wrap"))[0].dataset.curveSmooth, "0");
  for (const pathEl of linearGrouped.findAll((el) => el.hasClass("hw-curve-line"))) {
    const d = pathEl.getAttribute("d");
    assert.ok(!d.includes("C") && d.includes("L"), `expected polyline L in linear grouped sub-pane: ${d}`);
  }

  // 3. Legacy aggregate fallback (sessions: []).
  const legacyPulse = {
    agents: { running: 0, waiting: 0, errored: 0, total: 0, items: [] },
    token_series: {
      buckets: [
        { total: 0, cache_read: 0, events: 0 },
        { total: 400, cache_read: 100, events: 1 },
        { total: 1200, cache_read: 350, events: 2 },
        { total: 600, cache_read: 150, events: 1 },
        { total: 900, cache_read: 200, events: 1 },
      ],
      sessions: [],
    },
  };
  const smoothLegacy = renderAgentsCard(legacyPulse, "token-curve", { curveSmooth: true });
  assert.equal(smoothLegacy.findAll((el) => el.hasClass("hw-chart-wrap"))[0].dataset.curveSmooth, "1");
  const smoothLegacyLines = smoothLegacy.findAll((el) => el.hasClass("hw-curve-line"));
  assert.equal(smoothLegacyLines.length, 2);
  for (const pathEl of smoothLegacyLines) {
    assert.match(pathEl.getAttribute("d"), /C\d/, "expected C in smooth legacy fallback curve");
  }
  const linearLegacy = renderAgentsCard(legacyPulse, "token-curve", { curveSmooth: false });
  assert.equal(linearLegacy.findAll((el) => el.hasClass("hw-chart-wrap"))[0].dataset.curveSmooth, "0");
  for (const pathEl of linearLegacy.findAll((el) => el.hasClass("hw-curve-line"))) {
    const d = pathEl.getAttribute("d");
    assert.ok(!d.includes("C") && d.includes("L"), `expected polyline L in linear legacy fallback curve: ${d}`);
  }
});

test("app.css defines --hw-series-0..7 in dark, light, and dark-soft themes without using --red", () => {
  const css = fs.readFileSync(path.resolve("ark_studio/web/css/app.css"), "utf8");
  for (let i = 0; i < 8; i++) {
    const matches = css.match(new RegExp(`--hw-series-${i}:[^;]+;`, "g")) || [];
    assert.ok(matches.length >= 3, `expected --hw-series-${i} in dark, light, and dark-soft (found ${matches.length})`);
    for (const m of matches) {
      assert.ok(!m.includes("var(--red)"), `--hw-series-${i} must not use var(--red): ${m}`);
    }
  }
});
