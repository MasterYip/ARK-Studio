import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

import {
  ProjectLRUPool,
  createPrefetchScheduler,
  extractGlobalBootstrap,
  mergeBootstrapWithGlobal,
} from "../../ark_studio/web/js/project-switch-model.js";
import {
  CURVE_WINDOWS,
  HOME_WIDGET_REGISTRY,
  buildCurvePath,
  curveXAxisTicks,
  curveYAxisTicks,
  filterDevicesList,
  filterGpuServers,
  fmtAxisTokens,
  fmtTokens,
  healthMeta,
  loadCurveWindow,
  loadWidgetVariants,
  niceScaleMax,
  normalizeCurveWindow,
  normalizePulse,
  normalizeVariant,
  resolveDeviceLabel,
  saveCurveWindow,
  saveWidgetVariant,
  setDeviceAlias,
} from "../../ark_studio/web/js/home-widgets-model.js";
import { createPresenceOverlay } from "../../ark_studio/web/js/graph-presence.js";
import { boardProjects } from "../../ark_studio/web/js/board-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

test("ProjectLRUPool enforces bounded cap=3 and LRU touch order", () => {
  const pool = new ProjectLRUPool(3);
  assert.deepEqual(pool.set("p1", { id: "p1" }), []);
  assert.deepEqual(pool.set("p2", { id: "p2" }), []);
  assert.deepEqual(pool.set("p3", { id: "p3" }), []);
  assert.equal(pool.size, 3);
  // Touch p1 so p2 becomes least-recently used.
  assert.deepEqual(pool.get("p1"), { id: "p1" });
  const evicted = pool.set("p4", { id: "p4" });
  assert.deepEqual(evicted, ["p2"]);
  assert.equal(pool.has("p2"), false);
  assert.deepEqual(pool.keys(), ["p3", "p1", "p4"]);
  assert.equal(pool.delete("p3"), true);
  assert.equal(pool.size, 2);
});

test("createPrefetchScheduler handles hover debounce, cancel, cooldown, Top-3 cap, and slow connection", async () => {
  let clock = 1000;
  let timers = new Map();
  let nextTimer = 1;
  const fetched = [];
  const aborted = [];
  const sched = createPrefetchScheduler({
    hoverMs: 150,
    cooldownMs: 30000,
    maxIdle: 3,
    now: () => clock,
    setTimer: (fn, ms) => {
      const id = nextTimer++;
      timers.set(id, { fn, ms });
      return id;
    },
    clearTimer: (id) => timers.delete(id),
    fetchFn: async (id, signal) => {
      fetched.push(id);
      signal?.addEventListener?.("abort", () => aborted.push(id));
    },
  });

  // Hover + cancel before 150ms fires nothing.
  assert.equal(sched.scheduleHover("pA"), true);
  assert.equal(timers.size, 1);
  sched.cancelHover("pA");
  assert.equal(timers.size, 0);
  assert.deepEqual(fetched, []);

  // Hover fires after debounce, then respects 30s cooldown.
  assert.equal(sched.scheduleHover("pA"), true);
  const entry = [...timers.values()][0];
  assert.equal(entry.ms, 150);
  entry.fn();
  await Promise.resolve();
  assert.deepEqual(fetched, ["pA"]);
  assert.equal(sched.scheduleHover("pA"), false);

  // After cooldown elapses, eligible again.
  clock += 31000;
  const top = sched.prefetchTop(["pCurrent", "p1", "p2", "p3", "p4"], { exclude: "pCurrent" });
  assert.deepEqual(top, ["p1", "p2", "p3"]);
  await Promise.resolve();
  assert.deepEqual(fetched, ["pA", "p1", "p2", "p3"]);

  // Slow connection blocks prefetch.
  const slowSched = createPrefetchScheduler({ isSlow: () => true, fetchFn: () => { throw new Error("should not run"); } });
  assert.equal(slowSched.scheduleHover("pX"), false);
  assert.deepEqual(slowSched.prefetchTop(["pX", "pY"]), []);
});

test("extractGlobalBootstrap & mergeBootstrapWithGlobal rehydrate slim openProject replies", () => {
  const full = {
    global_etag: "g-1234",
    vocabulary: { types: ["task"] },
    palette_presets: { default: {} },
    users: [{ username: "alice" }],
    org: { name: "ARK" },
    profile: { username: "alice" },
    server: { hosts: ["ark.local"] },
  };
  const cached = extractGlobalBootstrap(full);
  assert.equal(cached.global_etag, "g-1234");
  const slim = {
    summary: { id: "prj_2", name: "Second" },
    global_etag: "g-1234",
    global_unchanged: true,
    stats: { total: 42 },
  };
  const merged = mergeBootstrapWithGlobal(slim, cached);
  assert.deepEqual(merged.vocabulary, full.vocabulary);
  assert.deepEqual(merged.users, full.users);
  assert.deepEqual(merged.server.hosts, ["ark.local"]);
  assert.equal(merged.summary.id, "prj_2");
});

test("HOME_WIDGET_REGISTRY, variant persistence, normalizePulse, buildCurvePath & fmtTokens", () => {
  assert.equal(HOME_WIDGET_REGISTRY.length, 4);
  assert.equal(normalizeVariant("agents", "token-curve"), "token-curve");
  assert.equal(normalizeVariant("agents", "bogus"), "list");
  assert.equal(normalizeVariant("devices", "device-grid"), "device-grid");

  const mem = new Map();
  const storage = {
    getItem: (k) => mem.get(k) ?? null,
    setItem: (k, v) => mem.set(k, v),
  };
  const key = "ark.homeWidgets:alice:prj_1";
  assert.deepEqual(loadWidgetVariants(storage, key), {
    action: "action-strip",
    agents: "list",
    gpu: "queue-list",
    devices: "device-list",
  });
  saveWidgetVariant(storage, key, "agents", "token-curve");
  saveWidgetVariant(storage, key, "gpu", "gpu-slots");
  saveWidgetVariant(storage, key, "devices", "device-grid");
  assert.deepEqual(loadWidgetVariants(storage, key), {
    action: "action-strip",
    agents: "token-curve",
    gpu: "gpu-slots",
    devices: "device-grid",
  });

  assert.equal(healthMeta("alert").tone, "bad");
  assert.equal(healthMeta("healthy").tone, "ok");
  assert.equal(healthMeta("unknown").id, "idle");

  const norm = normalizePulse(null, { review: 2, blocked: 1 });
  assert.equal(norm.needs_breakdown.acceptance, 2);
  assert.equal(norm.needs_breakdown.blocked, 1);

  assert.equal(buildCurvePath([]).line, "");
  const single = buildCurvePath([42]);
  assert.match(single.line, /^M6,/);
  assert.equal(single.points.length, 1);
  const multi = buildCurvePath([0, 50, 100, 25]);
  assert.equal(multi.points.length, 4);
  assert.ok(!multi.line.includes("NaN"));
  assert.ok(!multi.area.includes("NaN"));

  assert.equal(fmtTokens(850), "850");
  assert.equal(fmtTokens(12500), "12.5k");
  assert.equal(fmtTokens(2400000), "2.4M");

  // T-0275: niceScaleMax, axis ticks, time windows, filters, and device alias helpers.
  assert.equal(niceScaleMax(0), 1);
  assert.equal(niceScaleMax(42), 50);
  assert.equal(niceScaleMax(120), 200);
  assert.equal(niceScaleMax(850_000), 1_000_000);
  assert.equal(niceScaleMax(2_400_000), 5_000_000);
  assert.equal(fmtAxisTokens(0), "0");
  assert.equal(fmtAxisTokens(500_000), "500k");
  assert.equal(fmtAxisTokens(2_500_000), "2.5M");
  assert.equal(fmtAxisTokens(5_000_000), "5M");

  const yTicks = curveYAxisTicks(2_400_000);
  assert.equal(yTicks.scaleMax, 5_000_000);
  assert.deepEqual(yTicks.ticks.map((tk) => tk.label), ["0", "2.5M", "5M"]);

  assert.deepEqual(CURVE_WINDOWS, ["1h", "6h", "24h", "7d", "30d"]);
  assert.equal(normalizeCurveWindow("15m"), "1h");
  assert.equal(normalizeCurveWindow(15), "1h");
  assert.equal(normalizeCurveWindow("1h"), "1h");
  assert.equal(normalizeCurveWindow("6h"), "6h");
  assert.equal(normalizeCurveWindow("24h"), "24h");
  assert.equal(normalizeCurveWindow("7d"), "7d");
  assert.equal(normalizeCurveWindow(10080), "7d");
  assert.equal(normalizeCurveWindow("30d"), "30d");
  assert.equal(normalizeCurveWindow(43200), "30d");
  assert.equal(normalizeCurveWindow("bogus"), "1h");
  assert.deepEqual(curveXAxisTicks("15m").map((x) => x.label), ["-1h", "-30m", "now"]);
  assert.deepEqual(curveXAxisTicks("1h").map((x) => x.label), ["-1h", "-30m", "now"]);
  assert.deepEqual(curveXAxisTicks("6h").map((x) => x.label), ["-6h", "-3h", "now"]);
  assert.deepEqual(curveXAxisTicks("24h", { nowLabel: "现在" }).map((x) => x.label), ["-24h", "-12h", "现在"]);
  assert.deepEqual(curveXAxisTicks("7d").map((x) => x.label), ["-7d", "-3.5d", "now"]);
  assert.deepEqual(curveXAxisTicks("30d", "zh").map((x) => x.label), ["-30d", "-15d", "现在"]);

  saveCurveWindow(storage, "15m");
  assert.equal(loadCurveWindow(storage), "1h");
  saveCurveWindow(storage, "30d");
  assert.equal(loadCurveWindow(storage), "30d");
  assert.equal(mem.get("ark.home.curveWindow"), "30d");
  assert.equal(EN["home.widget.curve_window.15m"], undefined);
  assert.equal(ZH["home.widget.curve_window.15m"], undefined);
  assert.equal(EN["home.widget.curve_window.7d"], "7 days");
  assert.equal(ZH["home.widget.curve_window.7d"], "7 天");
  assert.equal(EN["home.widget.curve_window.30d"], "30 days");
  assert.equal(ZH["home.widget.curve_window.30d"], "30 天");

  const servers = [
    { id: "s1", name: "gpu-a", free_gpus: 2, occupied_by_us: false, slots: [{ free: true, ours: false }] },
    { id: "s2", name: "gpu-b", free_gpus: 0, occupied_by_us: true, ours_gpus: 1, slots: [{ free: false, ours: true }] },
  ];
  assert.equal(filterGpuServers(servers, "all").length, 2);
  assert.deepEqual(filterGpuServers(servers, "free").map((s) => s.id), ["s1"]);
  assert.deepEqual(filterGpuServers(servers, "running").map((s) => s.id), ["s2"]);

  const devs = [
    { id: "d1", label: "Android phone", state: "online" },
    { id: "d2", label: "Old laptop", state: "offline" },
  ];
  assert.deepEqual(filterDevicesList(devs, { hideOffline: true }).map((d) => d.id), ["d1"]);

  const aliases = setDeviceAlias(storage, "d1", "Pixel 9 Pro");
  const resolved = resolveDeviceLabel(devs[0], aliases);
  assert.equal(resolved.label, "Pixel 9 Pro");
  assert.equal(resolved.defaultLabel, "Android phone");
  assert.equal(resolved.hasAlias, true);
  const restored = setDeviceAlias(storage, "d1", "");
  assert.equal(resolveDeviceLabel(devs[0], restored).hasAlias, false);
});

test("graph-presence simplified mode draws rings + dot without text badges/pills and respects backdropParked", () => {
  let fillTextCalls = 0;
  let arcCalls = 0;
  const ctx2d = {
    setTransform() {},
    clearRect() {},
    beginPath() {},
    arc() { arcCalls += 1; },
    moveTo() {},
    lineTo() {},
    arcTo() {},
    closePath() {},
    stroke() {},
    fill() {},
    fillText() { fillTextCalls += 1; },
    measureText: (s) => ({ width: s.length * 6 }),
  };
  const canvasEl = {
    style: {},
    setAttribute() {},
    getContext: () => ctx2d,
    remove() {},
  };
  const doc = { createElement: () => canvasEl };
  let parked = false;
  const view = {
    width: 600,
    height: 240,
    layout: "force",
    byId: new Map([[1, { id: 1, x: 100, y: 80 }]]),
    hiddenIds: new Set(),
    _transform: () => ({ x: 0, y: 0, z: 1 }),
    _nodeRadius: () => 8,
    _dpr: () => 1,
    backdropParked: () => parked,
    host: { appendChild() {} },
  };
  const entry = {
    actor: "agent:1",
    label: "Codex",
    initials: "CX",
    color: "#3b82f6",
    state: "writing",
    unit: 1,
    at: 1000,
    leaving: false,
  };
  const store = {
    enabled: () => true,
    model: () => ({ entries: new Map([["agent:1", entry]]) }),
    subscribe: () => () => {},
  };

  let rafCb = null;
  let nowMs = 1000;
  const overlay = createPresenceOverlay(view, store, {
    document: doc,
    simplified: true,
    raf: (fn) => { rafCb = fn; return 1; },
    caf: () => { rafCb = null; },
    now: () => nowMs,
    wall: () => 1000,
  });

  // First tick draws rings + simple dot, ZERO badges, ZERO text pills.
  rafCb();
  assert.equal(overlay.stats.frames, 1);
  assert.equal(overlay.stats.rings, 1);
  assert.equal(overlay.stats.badges, 0);
  assert.equal(fillTextCalls, 0);
  assert.ok(arcCalls >= 3); // steady ring + pulsing ring + simpleDot

  // 15fps cap (~66ms): 30ms later should NOT redraw yet.
  nowMs += 30;
  rafCb();
  assert.equal(overlay.stats.frames, 1);

  // 40ms more (total 70ms >= 66ms) DOES redraw.
  nowMs += 40;
  rafCb();
  assert.equal(overlay.stats.frames, 2);

  // When backdropParked() is true, tick stops and does not redraw.
  parked = true;
  nowMs += 100;
  rafCb();
  assert.equal(overlay.stats.frames, 2);

  overlay.destroy();
});

test("boardProjects retains projects with live runtime activity even with 0 messages", () => {
  const result = boardProjects({
    projects: [
      { id: "empty", name: "Empty", groups: {} },
      { id: "running", name: "Running", groups: {}, pulse: { health: "healthy", agents: { running: 1 } } },
      { id: "alert", name: "Alert", groups: {}, pulse: { health: "alert", gpu: { failed: 1 } } },
    ],
  });
  assert.deepEqual(result.map((e) => e.project.id), ["alert", "running"]);
});

test("i18n EN/ZH parity for new pulse & widget keys and sw.js shell assets coverage", () => {
  const prefixes = ["pulse.health.", "home.widget.", "home.rhythm."];
  const enKeys = Object.keys(EN).filter((k) => prefixes.some((p) => k.startsWith(p))).sort();
  const zhKeys = Object.keys(ZH).filter((k) => prefixes.some((p) => k.startsWith(p))).sort();
  assert.ok(enKeys.length >= 40, `expected >= 40 new i18n keys, got ${enKeys.length}`);
  assert.deepEqual(enKeys, zhKeys);

  const sw = fs.readFileSync(path.resolve("ark_studio/web/sw.js"), "utf8");
  for (const asset of ["./js/project-switch-model.js", "./js/home-widgets-model.js", "./js/home-widgets.js"]) {
    assert.ok(sw.includes(asset), `sw.js missing ${asset}`);
  }
});
