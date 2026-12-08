// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";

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
  get firstChild() { return this.children[0] || null; }
  appendChild(child) { this.children.push(child); return child; }
  removeChild(child) {
    const idx = this.children.indexOf(child);
    if (idx >= 0) this.children.splice(idx, 1);
    return child;
  }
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
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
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
  defaultMobileDeckTab,
  loadDeckState,
  loadRhythmOpen,
  mobileDeckSummary,
  saveDeckState,
} = await import("../../ark_studio/web/js/home-widgets-model.js");
const { runtimeCommandPanel } = await import("../../ark_studio/web/js/home-widgets.js");
const { setLang } = await import("../../ark_studio/web/js/i18n.js");
setLang("en");

function makeCtx() {
  return { S: { session: { user: "alice" }, project: { id: "p1" }, stats: { total: 12 } } };
}

function makeRichPulse() {
  return {
    health: "healthy",
    agents: {
      running: 2,
      waiting: 1,
      errored: 0,
      total: 6,
      items: Array.from({ length: 6 }, (_, i) => ({
        id: `s_${i + 1}`,
        title: `Session ${i + 1}`,
        state: i < 2 ? "running" : "waiting",
        tokens: (6 - i) * 1500,
        color_index: i,
      })),
    },
    token_series: {
      buckets: [0, 500, 1500, 2000, 3000, 2500].map((total) => ({ total, events: total > 0 ? 1 : 0 })),
      sessions: [
        { id: "s_1", title: "Session 1", state: "running", tokens_1h: 6000, color_index: 0, buckets: [0, 500, 1000, 1500, 2000, 1000] },
        { id: "s_2", title: "Session 2", state: "running", tokens_1h: 3500, color_index: 1, buckets: [0, 0, 500, 500, 1000, 1500] },
      ],
    },
    gpu: {
      configured: true,
      enabled: true,
      running: 1,
      queued: 2,
      failed: 0,
      items: Array.from({ length: 5 }, (_, i) => ({
        id: `gpu_${i + 1}`,
        name: `Train ${i + 1}`,
        status: i === 0 ? "running" : "queued",
        server_name: "node-a",
        gpus: 1,
      })),
    },
    devices: {
      online: 3,
      stale: 0,
      offline: 1,
      total: 4,
      workers: 1,
      items: Array.from({ length: 5 }, (_, i) => ({
        id: `dev_${i + 1}`,
        label: `Host ${i + 1}`,
        kind: i === 0 ? "worker" : "host",
        state: i < 3 ? "online" : "offline",
      })),
    },
  };
}

test("model helpers pick default mobile deck tab, persist deck state, and compute compact counts", () => {
  assert.equal(defaultMobileDeckTab({ agents: { running: 1, errored: 0 }, gpu: { running: 2, queued: 1 } }), "agents");
  assert.equal(defaultMobileDeckTab({ agents: { running: 0, errored: 1 }, gpu: { running: 2 } }), "agents");
  assert.equal(defaultMobileDeckTab({ agents: { running: 0, waiting: 2, errored: 0 }, gpu: { running: 1, queued: 0 } }), "gpu");
  assert.equal(defaultMobileDeckTab({ agents: { running: 0, errored: 0 }, gpu: { running: 0, queued: 1, failed: 0 } }), "gpu");
  assert.equal(defaultMobileDeckTab({ agents: { running: 0, errored: 0 }, gpu: { running: 0, queued: 0, failed: 1 } }), "gpu");
  assert.equal(defaultMobileDeckTab({ agents: { running: 0, errored: 0 }, gpu: { running: 0, queued: 0, failed: 0 } }), "agents");

  memStorage.clear();
  const key = "ark.homeDeckState:alice:p1";
  assert.deepEqual(loadDeckState(globalThis.localStorage, key, { defaultTab: "gpu", defaultOpen: true }), { tab: "gpu", open: true });
  saveDeckState(globalThis.localStorage, key, { tab: "devices", open: false });
  assert.deepEqual(loadDeckState(globalThis.localStorage, key, { defaultTab: "agents", defaultOpen: true }), { tab: "devices", open: false });
  // Compact deck only allows agents|gpu; stored "devices" falls back cleanly.
  assert.deepEqual(loadDeckState(globalThis.localStorage, key, { defaultTab: "agents", defaultOpen: false, allowedTabs: ["agents", "gpu"] }), { tab: "agents", open: false });

  const sum = mobileDeckSummary(makeRichPulse());
  assert.equal(sum.agents.count, "2/1");
  assert.equal(sum.agents.tone, "ok");
  assert.equal(sum.gpu.count, "1/2");
  assert.equal(sum.gpu.tone, "ok");
  assert.equal(sum.devices.count, "3/4");
  assert.equal(sum.devices.tone, "bad");
});

test("mobile Runtime Monitor Deck renders tabbed collapsible deck, persists state, and caps rows with View all", () => {
  memStorage.clear();
  let sessionsOpened = 0;
  let gpuOpened = 0;
  let devicesOpened = 0;
  const pulse = makeRichPulse();
  const root = runtimeCommandPanel(makeCtx(), {
    pulse,
    projectId: "p1",
    layout: "monitors",
    mobileDeck: true,
    onOpenSessions: () => { sessionsOpened += 1; },
    onOpenGpu: () => { gpuOpened += 1; },
    onOpenDevices: () => { devicesOpened += 1; },
  });

  // Single tabbed deck instead of 3-card grid.
  assert.equal(root.findAll((el) => el.hasClass("hw-runtime-grid")).length, 0);
  const deck = root.findAll((el) => el.hasClass("hw-mobile-deck"))[0];
  assert.ok(deck && deck.hasClass("is-open"));
  const tabs = root.findAll((el) => el.hasClass("hw-deck-tab"));
  assert.equal(tabs.length, 3);
  assert.equal(tabs[0].dataset.deckTab, "agents");
  assert.ok(tabs[0].hasClass("is-active"));
  assert.ok(tabs[0].textContent.includes("2/1"));
  assert.ok(tabs[1].textContent.includes("1/2"));
  assert.ok(tabs[2].textContent.includes("3/4"));

  // Only active tab widget renders, capped at 4 rows with View all (6).
  assert.equal(root.findAll((el) => el.hasClass("hw-agents-card")).length, 1);
  assert.equal(root.findAll((el) => el.hasClass("hw-gpu-card")).length, 0);
  assert.equal(root.findAll((el) => el.hasClass("hw-agent-row")).length, 4);
  const moreAgents = root.findAll((el) => el.hasClass("hw-deck-more"))[0];
  assert.ok(moreAgents && moreAgents.textContent.includes("View all (6)"));
  moreAgents.dispatch("click");
  assert.equal(sessionsOpened, 1);

  // Switch to GPU tab -> persists and caps GPU rows at 4.
  tabs[1].dispatch("click");
  assert.equal(root.findAll((el) => el.hasClass("hw-gpu-card")).length, 1);
  assert.equal(root.findAll((el) => el.hasClass("hw-agents-card")).length, 0);
  assert.equal(root.findAll((el) => el.hasClass("hw-gpu-row")).length, 4);
  const moreGpu = root.findAll((el) => el.hasClass("hw-deck-more"))[0];
  assert.ok(moreGpu && moreGpu.textContent.includes("View all (5)"));
  moreGpu.dispatch("click");
  assert.equal(gpuOpened, 1);
  assert.deepEqual(JSON.parse(memStorage.get("ark.homeDeckState:alice:p1")), { tab: "gpu", open: true });

  // Switch to Devices tab -> caps device rows at 4.
  root.findAll((el) => el.hasClass("hw-deck-tab"))[2].dispatch("click");
  assert.equal(root.findAll((el) => el.hasClass("hw-devices-card")).length, 1);
  assert.equal(root.findAll((el) => el.hasClass("hw-dev-row")).length, 4);
  root.findAll((el) => el.hasClass("hw-deck-more"))[0].dispatch("click");
  assert.equal(devicesOpened, 1);

  // Collapse toggle hides body and persists open: false.
  root.findAll((el) => el.hasClass("hw-deck-toggle"))[0].dispatch("click");
  assert.equal(root.findAll((el) => el.hasClass("hw-deck-body")).length, 0);
  assert.deepEqual(JSON.parse(memStorage.get("ark.homeDeckState:alice:p1")), { tab: "devices", open: false });

  // Tapping a tab while collapsed re-opens the deck on that tab.
  root.findAll((el) => el.hasClass("hw-deck-tab"))[0].dispatch("click");
  assert.equal(root.findAll((el) => el.hasClass("hw-deck-body")).length, 1);
  assert.equal(root.findAll((el) => el.hasClass("hw-agents-card")).length, 1);
});

test("mobile deck defaults to gpu tab when agents are idle and gpu jobs are active", () => {
  memStorage.clear();
  const root = runtimeCommandPanel(makeCtx(), {
    pulse: {
      agents: { running: 0, waiting: 0, errored: 0, total: 0, items: [] },
      gpu: { configured: true, running: 1, queued: 0, failed: 0, items: [{ id: "g1", name: "job-1", status: "running" }] },
      devices: { online: 1, total: 1, items: [] },
    },
    projectId: "p1",
    layout: "monitors",
    mobileDeck: true,
  });
  assert.equal(root.findAll((el) => el.hasClass("hw-gpu-card")).length, 1);
  assert.equal(root.findAll((el) => el.hasClass("hw-agents-card")).length, 0);
});

test("14-day rhythm defaults closed on mobile and open on desktop, while honoring saved user preference", () => {
  memStorage.clear();
  const rKey = "ark.homeRhythmOpen:alice:p1";
  assert.equal(loadRhythmOpen(globalThis.localStorage, rKey, { isMobile: true }), false);
  assert.equal(loadRhythmOpen(globalThis.localStorage, rKey, { isMobile: false }), true);

  const ov = { kpis: { active: { now: 3 }, open: { now: 5 } }, days: [{ created: 2, completed: 1 }] };
  const mobileRoot = runtimeCommandPanel(makeCtx(), {
    pulse: makeRichPulse(),
    ov,
    projectId: "p1",
    layout: "summary",
    trendEl: new FakeElement("div"),
    mobileDeck: true,
  });
  assert.equal(mobileRoot.findAll((el) => el.hasClass("hw-rhythm-body")).length, 0);
  const toggle = mobileRoot.findAll((el) => el.hasClass("hw-rhythm-toggle"))[0];
  assert.equal(toggle.getAttribute("aria-expanded"), "false");

  // User opens it on mobile -> persists "1" and survives re-render.
  toggle.dispatch("click");
  assert.equal(memStorage.get(rKey), "1");
  assert.equal(mobileRoot.findAll((el) => el.hasClass("hw-rhythm-body")).length, 1);

  const mobileReopen = runtimeCommandPanel(makeCtx(), {
    pulse: makeRichPulse(),
    ov,
    projectId: "p1",
    layout: "summary",
    trendEl: new FakeElement("div"),
    mobileDeck: true,
  });
  assert.equal(mobileReopen.findAll((el) => el.hasClass("hw-rhythm-body")).length, 1);

  // Desktop without saved preference still defaults open.
  memStorage.clear();
  const desktopRoot = runtimeCommandPanel(makeCtx(), {
    pulse: makeRichPulse(),
    ov,
    projectId: "p1",
    layout: "summary",
    trendEl: new FakeElement("div"),
    mobileDeck: false,
  });
  assert.equal(desktopRoot.findAll((el) => el.hasClass("hw-rhythm-body")).length, 1);
});

test("token-curve legend chips on touch/mobile highlight on first tap and open session on second tap", () => {
  memStorage.clear();
  memStorage.set("ark.homeWidgets:alice:p1", JSON.stringify({ agents: "token-curve" }));
  const opened = [];
  const root = runtimeCommandPanel(makeCtx(), {
    pulse: makeRichPulse(),
    projectId: "p1",
    layout: "monitors",
    mobileDeck: true,
    onOpenSession: (id) => opened.push(id),
  });
  const wrap = root.findAll((el) => el.hasClass("hw-chart-wrap"))[0];
  const chips = root.findAll((el) => el.hasClass("hw-legend-chip"));
  const lines = root.findAll((el) => el.hasClass("hw-curve-line") && el.hasClass("is-session"));
  assert.equal(chips.length, 2);
  assert.equal(chips[0].getAttribute("aria-pressed"), "false");

  // 1st tap highlights without opening.
  chips[0].dispatch("click");
  assert.deepEqual(opened, []);
  assert.ok(wrap.hasClass("is-hovering"));
  assert.ok(chips[0].hasClass("is-active"));
  assert.equal(chips[0].getAttribute("aria-pressed"), "true");
  assert.ok(lines[0].hasClass("is-active"));
  assert.ok(!lines[1].hasClass("is-active"));

  // Tapping another chip switches highlight without opening.
  chips[1].dispatch("click");
  assert.deepEqual(opened, []);
  assert.ok(!chips[0].hasClass("is-active"));
  assert.ok(chips[1].hasClass("is-active"));
  assert.equal(chips[1].getAttribute("aria-pressed"), "true");

  // 2nd tap on already-highlighted chip opens session.
  chips[1].dispatch("click");
  assert.deepEqual(opened, ["s_2"]);

  // Tapping SVG clears highlight.
  const svg = root.findAll((el) => el.hasClass("hw-svg-chart"))[0];
  svg.dispatch("click");
  assert.ok(!wrap.hasClass("is-hovering"));
  assert.equal(chips[1].getAttribute("aria-pressed"), "false");
});

test("compact MyBoard mobile mode renders 1-line summary strip that expands into tabbed compact deck", () => {
  memStorage.clear();
  const root = runtimeCommandPanel(makeCtx(), {
    pulse: makeRichPulse(),
    projectId: "p1",
    compact: true,
    layout: "stacked",
    mobileDeck: true,
  });

  // Collapsed by default: 1-line summary strip only, no expanded deck body.
  const summaryBtn = root.findAll((el) => el.hasClass("hw-deck-summary"))[0];
  assert.ok(summaryBtn, "expected compact 1-line hw-deck-summary");
  assert.equal(summaryBtn.getAttribute("aria-expanded"), "false");
  assert.ok(summaryBtn.textContent.includes("Agents"));
  assert.ok(summaryBtn.textContent.includes("2/1"));
  assert.ok(summaryBtn.textContent.includes("GPU"));
  assert.ok(summaryBtn.textContent.includes("1/2"));
  assert.equal(root.findAll((el) => el.hasClass("hw-deck-body")).length, 0);

  // Tapping expands into compact 2-tab deck (Agents | GPU) with 3-row cap.
  summaryBtn.dispatch("click");
  assert.equal(root.findAll((el) => el.hasClass("hw-deck-body")).length, 1);
  const tabs = root.findAll((el) => el.hasClass("hw-deck-tab"));
  assert.equal(tabs.length, 2);
  assert.equal(root.findAll((el) => el.hasClass("hw-agent-row")).length, 3);
  assert.deepEqual(JSON.parse(memStorage.get("ark.homeDeckState:alice:myboard:p1")), { tab: "agents", open: true });
});

test("window.matchMedia('(max-width: 760px)') automatically enables mobile deck mode", () => {
  memStorage.clear();
  const prev = globalThis.window.matchMedia;
  globalThis.window.matchMedia = (q) => ({
    matches: q === "(max-width: 760px)",
    addEventListener() {},
    removeEventListener() {},
  });
  try {
    const root = runtimeCommandPanel(makeCtx(), {
      pulse: makeRichPulse(),
      projectId: "p1",
      layout: "monitors",
    });
    assert.equal(root.findAll((el) => el.hasClass("hw-mobile-deck")).length, 1);
    assert.equal(root.findAll((el) => el.hasClass("hw-runtime-grid")).length, 0);
  } finally {
    globalThis.window.matchMedia = prev;
  }
});

test("overview.js focusNeedsSection guards against toggling already-active kind chip off", () => {
  const src = fs.readFileSync(path.resolve("ark_studio/web/js/views/overview.js"), "utf8");
  assert.match(src, /if\s*\(\s*btn\s*&&\s*btn\.getAttribute\("aria-pressed"\)\s*!==\s*"true"\s*\)\s*btn\.click\(\)/);
});

test("mobile.css cleans obsolete pre-T-0237 selectors and covers mobile Home/MyBoard widget rules", () => {
  const css = fs.readFileSync(path.resolve("ark_studio/web/css/mobile.css"), "utf8");
  assert.ok(!css.includes(".home-page .ov-pulse"), "obsolete .ov-pulse selector should be removed");
  assert.ok(!css.includes(".home-page .ov-kpi {"), "obsolete .ov-kpi selector should be removed");
  assert.ok(css.includes(".home-page .ov-grid > .ov-runs"), ".ov-runs is still used by support-panel.js");
  assert.ok(css.includes(".home-page .ov-gpu"), ".ov-gpu is still used by support-panel.js");
  assert.ok(css.includes(".hw-action-strip"));
  assert.ok(css.includes(".hw-health-grid"));
  assert.ok(css.includes(".ov-cmd.is-monitors .hw-card"));
  assert.ok(css.includes("height: auto;"));
  assert.ok(css.includes(".hw-row"));
  assert.ok(css.includes("minmax(0, 96px) 1fr auto"));
  assert.ok(css.includes(".hc-chip"));
  assert.ok(css.includes(".hc-tools .hc-mode .seg-btn"));
  assert.ok(css.includes(".mb-project-card .mb-project-head"));
  assert.ok(css.includes("@media (max-width: 480px)"));
  assert.ok(css.includes(".hw-dev-stats"));
  assert.ok(css.includes("@media (max-width: 420px)"));
  assert.ok(css.includes(".hw-gpu-chip-grid"));
});
