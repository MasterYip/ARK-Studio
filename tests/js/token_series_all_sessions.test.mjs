// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0589 unit tests: all-sessions token curve accounting (historical + running),
// top-level cross-project token_series adoption, TTL cache, lightweight
// GET /api/runtime/token-series fast-switch, idle batch prefetch, and 404 fallback.
import assert from "node:assert/strict";
import test from "node:test";

class FakeNode {
  constructor() { this.children = []; this._connected = true; }
  get isConnected() { return this._connected; }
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
  get firstChild() { return this.children[0] || null; }
  appendChild(child) { child.parentNode = this; this.children.push(child); return child; }
  removeChild(child) { const i = this.children.indexOf(child); if (i >= 0) { this.children.splice(i, 1); child.parentNode = null; } return child; }
  remove() { this.parentNode?.removeChild?.(this); }
  contains(node) { return node === this || this.children.some((c) => (c.contains ? c.contains(node) : c === node)); }
  focus() {}
  getBoundingClientRect() { return { left: 0, top: 0, right: 200, bottom: 200, width: 200, height: 200 }; }
  querySelector(sel) { return sel.includes("button") ? (this.findAll((el) => el.tagName === "BUTTON" && !el.attrs.disabled)[0] || null) : null; }
  querySelectorAll(sel) { return sel.includes("button") ? this.findAll((el) => el.tagName === "BUTTON") : []; }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === "class") this.className = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const arr = this.listeners.get(type);
    if (arr) { const i = arr.indexOf(fn); if (i >= 0) arr.splice(i, 1); }
  }
  dispatch(type, evt = {}) {
    for (const fn of this.listeners.get(type) || []) fn({ stopPropagation() {}, preventDefault() {}, ...evt });
  }
  set textContent(v) { this.children = v ? [new FakeText(v)] : []; }
  get textContent() { return this.children.map((c) => c.textContent || "").join(""); }
  set innerHTML(v) { this.children = v ? [new FakeText(v)] : []; }
  hasClass(cls) { return this.className.split(/\s+/).includes(cls); }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) if (c instanceof FakeElement) c.findAll(pred, out);
    return out;
  }
}

const memStorage = new Map();
const dispatchedEvents = [];
globalThis.Node = FakeNode;
globalThis.CustomEvent = class FakeCustomEvent {
  constructor(type, init = {}) { this.type = type; this.detail = init.detail; }
};
globalThis.localStorage = {
  getItem: (k) => (memStorage.has(k) ? memStorage.get(k) : null),
  setItem: (k, v) => memStorage.set(k, String(v)),
  removeItem: (k) => memStorage.delete(k),
};
globalThis.window = {
  location: { href: "http://127.0.0.1/", origin: "http://127.0.0.1", pathname: "/", search: "" },
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent(evt) { dispatchedEvents.push(evt); return true; },
};
globalThis.location = globalThis.window.location;
globalThis.navigator = { language: "en-US" };
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  body: new FakeElement("body"),
  documentElement: new FakeElement("html"),
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
  addEventListener() {},
  removeEventListener() {},
};

const { aggregateRuntimePulse } = await import("../../ark_studio/web/js/board-model.js");
const { normalizePulse, groupTokenSeries } = await import("../../ark_studio/web/js/home-widgets-model.js");
const { runtimeCommandPanel } = await import("../../ark_studio/web/js/home-widgets.js");
const { setLang } = await import("../../ark_studio/web/js/i18n.js");
const store = await import("../../ark_studio/web/js/token-series-store.js");
setLang("en");

function makeSession(id, {
  title = id, state = "stopped", tokens = 1000, provider = "claude",
  model = "claude-opus-4", project_id = "p1", project_name = "Alpha", bucketIdx = 5,
} = {}) {
  const buckets = Array(12).fill(0);
  buckets[bucketIdx] = tokens;
  return {
    id, title, state, provider, platform: provider, model,
    project_id, project_name, tokens_1h: tokens, total_tokens: tokens, buckets,
  };
}

test("T-0589: stopped high-token historical sessions rank ahead of 7 running low-token sessions in aggregate, curves, legend, timeline, and grouped panes", () => {
  const runningSessions = Array.from({ length: 7 }, (_, i) => makeSession(`s_run_${i + 1}`, {
    title: `Running ${i + 1}`, state: "running", tokens: 2000 + i * 100,
    provider: "claude", model: "claude-opus-4", project_id: "p_live", project_name: "LiveProj",
  }));
  const historicalHeavy = [
    makeSession("s_hist_codex", {
      title: "Historical Heavy Codex", state: "stopped", tokens: 850_000,
      provider: "codex", model: "gpt-5.4", project_id: "p_hist", project_name: "IntactMimic",
    }),
    makeSession("s_hist_gemini", {
      title: "Historical Heavy Gemini", state: "done", tokens: 420_000,
      provider: "gemini", model: "gemini-4-neon", project_id: "p_hist2", project_name: "Envelope",
    }),
    makeSession("s_hist_extra", {
      title: "Historical Extra 10th", state: "stopped", tokens: 150_000,
      provider: "opencode", model: "deepseek-r1", project_id: "p_hist3", project_name: "RoboParty",
    }),
  ];

  // Top-level token_series from /api/me/board includes 0-running historical projects.
  const allSessions = [...runningSessions, ...historicalHeavy];
  const topLevelTS = {
    window_label: "24h",
    window_min: 1440,
    bucket_min: 60,
    buckets: Array.from({ length: 12 }, (_, idx) => ({
      total: allSessions.reduce((acc, s) => acc + (s.buckets[idx] || 0), 0),
      events: idx === 5 ? allSessions.length : 0,
    })),
    sessions: allSessions,
  };

  // Only p_live appears in projects[] (p_hist/p_hist2/p_hist3 have 0 running and 0 messages).
  const agg = aggregateRuntimePulse([{
    id: "p_live",
    name: "LiveProj",
    pulse: {
      health: "healthy",
      agents: {
        running: 7,
        total: 7,
        items: runningSessions.map((s) => ({
          id: s.id, title: s.title, state: "running", provider: s.provider, model: s.model,
          project_id: "p_live", project_name: "LiveProj", tokens: s.tokens_1h,
        })),
      },
      token_series: {
        window_label: "24h", window_min: 1440, bucket_min: 60,
        buckets: Array.from({ length: 12 }, (_, idx) => ({ total: idx === 5 ? 16100 : 0, events: 1 })),
        sessions: runningSessions,
      },
    },
  }], { tokenSeries: topLevelTS });

  // Top 3 sessions MUST be the historical heavy consumers, NOT squeezed out by 7 running sessions!
  assert.deepEqual(
    agg.token_series.sessions.slice(0, 3).map((s) => s.id),
    ["s_hist_codex", "s_hist_gemini", "s_hist_extra"],
  );
  assert.equal(agg.token_series.sessions.length, 10);

  // Render desktop single-chart curve: Top-8 plotted lines + all 10 sessions in legend!
  memStorage.clear();
  memStorage.set("ark.homeWidgets:alice:unified:all", JSON.stringify({ agents: "token-curve" }));
  const rootAll = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p_live" }, stats: {} } }, {
    pulse: agg, projectId: "unified:all", layout: "monitors", onRefreshPulse: () => {},
  });
  const lines = rootAll.findAll((el) => el.hasClass("hw-curve-line") && el.hasClass("is-session"));
  assert.equal(lines.length, 8, "desktop curve plots Top-8 sessions");
  assert.equal(lines[0].getAttribute("data-session-id"), "s_hist_codex");
  const chips = rootAll.findAll((el) => el.hasClass("hw-legend-chip"));
  assert.equal(chips.length, 10, "legend includes all 10 sessions (historical + running)");
  assert.equal(chips[0].dataset.sessionId, "s_hist_codex");
  assert.equal(chips[0].dataset.state, "stopped");
  assert.equal(chips[0].findAll((el) => el.hasClass("hw-legend-live")).length, 0);
  const runningChip = chips.find((c) => c.dataset.sessionId === "s_run_7");
  assert.equal(runningChip.findAll((el) => el.hasClass("hw-legend-live")).length, 1, "running chip keeps live dot");

  // Render grouped by Provider: ALL 4 providers (codex, gemini, opencode, claude) appear without pre-truncation!
  memStorage.set("ark.homeWidgets:alice:unified:all:curveGroup", "provider");
  const rootProv = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p_live" }, stats: {} } }, {
    pulse: agg, projectId: "unified:all", layout: "monitors", onRefreshPulse: () => {},
  });
  const panes = rootProv.findAll((el) => el.hasClass("hw-curve-pane"));
  assert.deepEqual(
    panes.map((p) => p.dataset.groupKey),
    ["codex", "gemini", "opencode", "claude"],
    "provider groups sorted by total window tokens descending, historical providers included",
  );

  // Render grouped by Project: 0-running historical projects IntactMimic / Envelope / RoboParty are present!
  memStorage.set("ark.homeWidgets:alice:unified:all:curveGroup", "project");
  const rootProj = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p_live" }, stats: {} } }, {
    pulse: agg, projectId: "unified:all", layout: "monitors", onRefreshPulse: () => {},
  });
  const projPanes = rootProj.findAll((el) => el.hasClass("hw-curve-pane"));
  assert.equal(projPanes.length, 4, "all 4 projects appear including 0-running historical projects");
  assert.equal(projPanes[0].dataset.groupKey, "p_hist");

  // Render timeline: historical heavy sessions appear at top even when 7 running sessions exist!
  memStorage.set("ark.homeWidgets:alice:unified:all", JSON.stringify({ agents: "timeline" }));
  const rootTl = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p_live" }, stats: {} } }, {
    pulse: agg, projectId: "unified:all", layout: "monitors", onRefreshPulse: () => {},
  });
  const lanes = rootTl.findAll((el) => el.hasClass("hw-lane-segmented"));
  assert.equal(lanes[0].dataset.sessionId, "s_hist_codex");
  assert.equal(lanes[1].dataset.sessionId, "s_hist_gemini");
});

test("T-0589: token-series-store supports lightweight single/batch fetch, 0ms TTL cache hit, multi-project merge, and safe 404 fallback", async () => {
  store.resetTokenSeriesStore();
  const calls = [];
  const makeTS = (win, tok) => ({
    window_label: win, window_min: win === "7d" ? 10080 : 360, bucket_min: 60,
    buckets: [{ at: "2026-12-12T10:00:00Z", total: tok, events: 1 }],
    sessions: [makeSession(`s_${win}`, { tokens: tok, state: "stopped", bucketIdx: 0 })],
  });
  const mockFetch = async (path) => {
    calls.push(path);
    if (path.includes("windows=")) {
      return {
        windows: {
          "6h": makeTS("6h", 6000),
          "24h": makeTS("24h", 24000),
          "7d": makeTS("7d", 70000),
        },
      };
    }
    if (path.includes("project=p_missing")) {
      const err = new Error("Project not found or not shared with you.");
      err.status = 404;
      err.code = "PROJECT_NOT_FOUND";
      throw err;
    }
    if (path.includes("project=p1")) return { token_series: makeTS("6h", 11000) };
    if (path.includes("project=p2")) return { token_series: makeTS("6h", 22000) };
    return { token_series: makeTS("6h", 6000) };
  };

  // 1. Batch prefetch populates multiple windows in a single RTT.
  const ok = await store.prefetchTokenSeriesWindows("unified:all", {
    windows: ["1h", "6h", "24h", "7d"], exclude: "1h", fetchJSON: mockFetch, nowFn: () => 1000,
  });
  assert.equal(ok, true);
  assert.equal(calls.length, 1);
  assert.match(calls[0], /^\/api\/runtime\/token-series\?project=all&windows=/);

  // 2. Subsequent fetchTokenSeriesWindow hits TTL cache with 0 network calls!
  const hit = await store.fetchTokenSeriesWindow("unified:all", "7d", { fetchJSON: mockFetch, nowFn: () => 5000 });
  assert.equal(hit.fromCache, true);
  assert.equal(hit.tokenSeries.sessions[0].tokens_1h, 70000);
  assert.equal(calls.length, 1, "cache hit must make zero network requests");

  // 3. PROJECT_NOT_FOUND 404 must NOT poison endpointSupported!
  const missing = await store.fetchTokenSeriesWindow("p_missing", "6h", { fetchJSON: mockFetch, nowFn: () => 5000 });
  assert.equal(missing.tokenSeries, null);
  assert.equal(store.isTokenSeriesEndpointSupported(), true, "PROJECT_NOT_FOUND must not disable endpoint");

  // 4. Multi-project subset merges two single-project replies cleanly.
  const multi = await store.fetchTokenSeriesWindow("unified:p1,p2", "6h", { fetchJSON: mockFetch, nowFn: () => 5000 });
  assert.equal(multi.supported, true);
  assert.equal(multi.tokenSeries.buckets[0].total, 33000);

  // 5. Old server 404 (route missing) disables endpoint cleanly so no repeat 404s fire.
  store.resetTokenSeriesStore();
  let fourOhFours = 0;
  const oldServerFetch = async () => {
    fourOhFours += 1;
    const err = new Error("HTTP 404 Not Found");
    err.status = 404;
    throw err;
  };
  const r1 = await store.fetchTokenSeriesWindow("p1", "24h", { fetchJSON: oldServerFetch });
  const r2 = await store.fetchTokenSeriesWindow("p1", "7d", { fetchJSON: oldServerFetch });
  assert.equal(r1.supported, false);
  assert.equal(r2.supported, false);
  assert.equal(store.isTokenSeriesEndpointSupported(), false);
  assert.equal(fourOhFours, 1, "404 capability cache prevents repeat 404 probes");
});

test("T-0589: runtimeCommandPanel switches to cached window in 0ms without invoking onRefreshPulse or fresh=1", () => {
  store.resetTokenSeriesStore();
  memStorage.clear();
  dispatchedEvents.length = 0;
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ agents: "token-curve" }));
  memStorage.set("ark.home.curveWindow", "1h");

  // Pre-seed 7d cache for p1.
  store.seedTokenSeries("p1", {
    window_label: "7d", window_min: 10080, bucket_min: 360,
    buckets: Array.from({ length: 12 }, (_, i) => ({ total: i === 11 ? 999_000 : 0, events: 1 })),
    sessions: [makeSession("s_7d_hist", { title: "7d Historic", state: "stopped", tokens: 999_000, bucketIdx: 11 })],
  });

  const refreshes = [];
  const updates = [];
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: {
      health: "healthy",
      agents: { running: 1, total: 1, items: [{ id: "s_1h", title: "Live 1h", state: "running", tokens: 5000 }] },
      token_series: {
        window_label: "1h", window_min: 60, bucket_min: 5,
        buckets: Array.from({ length: 12 }, (_, i) => ({ total: i === 11 ? 5000 : 0, events: 1 })),
        sessions: [makeSession("s_1h", { title: "Live 1h", state: "running", tokens: 5000, bucketIdx: 11 })],
      },
    },
    projectId: "p1",
    layout: "monitors",
    onRefreshPulse: (opts) => refreshes.push(opts),
    onTokenSeriesUpdated: (ts, win) => updates.push({ win, firstId: ts.sessions[0]?.id }),
  });

  // Trigger window switch via internal pill menu or simulated PULSE_WINDOW_CHANGED?
  // Click the pill button -> menu isn't needed if we open the menu via body, or test via window event.
  // Let's click the pill button directly via document.body menu!
  const pill = root.findAll((el) => el.hasClass("hw-curve-win-btn"))[0];
  assert.equal(pill.textContent, "(1h)");
  // Simulate selecting 7d through the menu mounted on document.body:
  globalThis.document.body.children.length = 0;
  pill.dispatch("click", { currentTarget: { getBoundingClientRect: () => ({ left: 10, bottom: 20, right: 50, top: 0 }) } });
  const btn7d = globalThis.document.body.findAll((el) => el.attrs["data-menu-id"] === "curve-window:7d")[0];
  assert.ok(btn7d, "expected 7d menu item");
  btn7d.dispatch("click");

  // 0ms synchronous cache hit: NO onRefreshPulse call, NO loading class, 7d historical session rendered immediately!
  assert.equal(refreshes.length, 0, "cached window switch must NOT call onRefreshPulse");
  assert.deepEqual(updates, [{ win: "7d", firstId: "s_7d_hist" }]);
  const wrap = root.findAll((el) => el.hasClass("hw-chart-wrap"))[0];
  assert.ok(!wrap.hasClass("is-loading"), "cached switch must not show loading state");
  assert.equal(root.findAll((el) => el.hasClass("hw-curve-win-btn"))[0].textContent, "(7d)");
  assert.equal(root.findAll((el) => el.hasClass("hw-legend-chip"))[0].dataset.sessionId, "s_7d_hist");
  const lastEvt = dispatchedEvents.at(-1);
  assert.equal(lastEvt?.detail?.handledInPlace, true);
});

test("T-0789: per-model token series survive A->B switch, keep legacy unknown unlabelled, and open the real session id", () => {
  const buckets = Array.from({ length: 12 }, (_, i) => ({
    total: i === 5 ? 4500 : (i === 6 ? 600 : 0),
    events: i === 5 || i === 6 ? 1 : 0,
  }));
  const seriesA = makeSession("s_sw::model:model-a", {
    title: "Switched Session", state: "stopped", tokens: 1500, provider: "claude",
    model: "model-a", project_id: "p1", project_name: "Alpha", bucketIdx: 5,
  });
  seriesA.session_id = "s_sw";
  seriesA.buckets = Array.from({ length: 12 }, (_, i) => (i === 4 ? 1000 : (i === 5 ? 500 : 0)));
  const seriesB = makeSession("s_sw::model:model-b", {
    title: "Switched Session", state: "stopped", tokens: 3000, provider: "claude",
    model: "model-b", project_id: "p1", project_name: "Alpha", bucketIdx: 5,
  });
  seriesB.session_id = "s_sw";
  const legacy = makeSession("s_legacy", {
    title: "Legacy Session", state: "stopped", tokens: 600, provider: "claude",
    model: "unknown", project_id: "p1", project_name: "Alpha", bucketIdx: 6,
  });
  legacy.session_id = "s_legacy";

  const agg = aggregateRuntimePulse([{
    id: "p1",
    name: "Alpha",
    pulse: {
      health: "healthy",
      agents: {
        running: 1,
        total: 1,
        items: [{
          id: "s_sw", title: "Switched Session", state: "running", provider: "claude",
          model: "model-b", project_id: "p1", project_name: "Alpha", tokens: 4500, color_index: 5,
        }],
      },
      token_series: {
        window_label: "1h", window_min: 60, bucket_min: 1, buckets,
        sessions: [seriesA, seriesB, legacy],
      },
    },
  }]);

  // Both model series remain distinct; the live agent item must not overwrite model attribution
  // nor add a duplicate synthetic series.
  assert.equal(agg.token_series.sessions.length, 3);
  const byId = new Map(agg.token_series.sessions.map((s) => [s.id, s]));
  assert.equal(byId.get("s_sw::model:model-a")?.model, "model-a");
  assert.equal(byId.get("s_sw::model:model-b")?.model, "model-b");
  assert.equal(byId.get("s_sw::model:model-a")?.tokens_1h, 1500);
  assert.equal(byId.get("s_sw::model:model-b")?.tokens_1h, 3000);
  assert.equal(byId.get("s_sw::model:model-a")?.state, "running");
  assert.equal(byId.get("s_sw::model:model-b")?.state, "running");
  assert.equal(byId.get("s_legacy")?.model, "unknown");
  assert.equal(byId.get("s_legacy")?.tokens_1h, 600);

  // Model grouping keeps each model separate and does not relabel legacy unknown as a provider/model.
  const groups = groupTokenSeries(agg.token_series.sessions, "model", { fallbackLabel: "Other", bucketLen: 12 });
  assert.deepEqual(groups.map((g) => g.label), ["model-b", "model-a", "Other"]);
  assert.equal(groups.reduce((sum, g) => sum + g.sumTokens, 0), 5100);

  // normalizePulse keeps the real session_id link.
  const norm = normalizePulse(agg);
  for (const s of norm.token_series.sessions) {
    assert.ok(s.session_id, `missing session_id on ${s.id}`);
  }

  // applyTokenSeriesToPulse enriches split series from the real session metadata without duplicating live items.
  const applied = store.applyTokenSeriesToPulse({
    agents: {
      items: [{ id: "s_sw", title: "Switched Session", state: "running", provider: "claude", model: "model-b", project_id: "p1", project_name: "Alpha", tokens: 4500 }],
    },
    token_series: { window_label: "1h", window_min: 60, bucket_min: 1, buckets, sessions: [] },
  }, { window_label: "1h", window_min: 60, bucket_min: 1, buckets, sessions: [seriesA, seriesB] });
  assert.equal(applied.token_series.sessions.length, 2);
  assert.ok(applied.token_series.sessions.every((s) => s.session_id === "s_sw" && s.state === "running"));
  assert.deepEqual(applied.token_series.sessions.map((s) => s.model).sort(), ["model-a", "model-b"]);

  // Legend click/menu opens the real session id, not the synthetic per-model series id.
  memStorage.clear();
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ agents: "token-curve" }));
  memStorage.set("ark.home.curveWindow", "1h");
  const opened = [];
  const root = runtimeCommandPanel({ S: { session: { user: "alice" }, project: { id: "p1" }, stats: {} } }, {
    pulse: agg, projectId: "p1", layout: "monitors",
    onOpenSession: (id) => opened.push(id),
    onRefreshPulse: () => {},
  });
  const chips = root.findAll((el) => el.hasClass("hw-legend-chip"));
  assert.equal(chips.length, 3);
  const chipA = chips.find((c) => c.dataset.seriesId === "s_sw::model:model-a");
  assert.ok(chipA, "expected legend chip for model-a series");
  assert.equal(chipA.dataset.sessionId, "s_sw");
  assert.ok(chipA.textContent.includes("model-a"));
  chipA.dispatch("click");
  assert.deepEqual(opened, ["s_sw"]);
});
