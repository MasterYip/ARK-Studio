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

function renderAgentsCard(pulse, variant, { compact = false, onOpenSession = null } = {}) {
  memStorage.clear();
  const scope = compact ? "myboard:p1" : "p1";
  memStorage.set(`ark.homeWidgets:alice:${scope}`, JSON.stringify({ agents: variant }));
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse,
    projectId: "p1",
    compact,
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
