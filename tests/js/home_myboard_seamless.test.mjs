// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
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
  CURVE_SMOOTH_KEY,
  CURVE_WINDOWS,
  CURVE_WINDOW_META,
  HOME_WIDGET_REGISTRY,
  buildCurvePath,
  buildSwimlaneCells,
  curveBucketIndexFromX,
  curveXAxisTicks,
  curveYAxisTicks,
  downsampleLaneBuckets,
  filterDevicesList,
  filterGpuServers,
  fmtAxisTokens,
  fmtTokens,
  formatBucketTimeRange,
  healthMeta,
  loadCurveSmooth,
  loadCurveWindow,
  loadWidgetVariants,
  niceScaleMax,
  normalizeCurveWindow,
  normalizePulse,
  normalizeVariant,
  parseTimestampMs,
  resolveDeviceLabel,
  saveCurveSmooth,
  saveCurveWindow,
  saveWidgetVariant,
  selectCurveHighlightPoints,
  setDeviceAlias,
  swimlaneTargetCells,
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
  const tightTicks = curveYAxisTicks(63_100_000, { tight: true });
  assert.equal(tightTicks.scaleMax, 70_000_000);
  assert.deepEqual(tightTicks.ticks.map((tk) => tk.label), ["0", "35M", "70M"]);

  assert.deepEqual(CURVE_WINDOWS, ["1h", "6h", "24h", "3d", "7d", "30d"]);
  assert.equal(normalizeCurveWindow("15m"), "1h");
  assert.equal(normalizeCurveWindow(15), "1h");
  assert.equal(normalizeCurveWindow("1h"), "1h");
  assert.equal(normalizeCurveWindow("6h"), "6h");
  assert.equal(normalizeCurveWindow("24h"), "24h");
  assert.equal(normalizeCurveWindow("3d"), "3d");
  assert.equal(normalizeCurveWindow(4320), "3d");
  assert.equal(normalizeCurveWindow("7d"), "7d");
  assert.equal(normalizeCurveWindow(10080), "7d");
  assert.equal(normalizeCurveWindow("30d"), "30d");
  assert.equal(normalizeCurveWindow(43200), "30d");
  assert.equal(normalizeCurveWindow("bogus"), "1h");
  assert.deepEqual(curveXAxisTicks("15m").map((x) => x.label), ["-1h", "-30m", "now"]);
  assert.deepEqual(curveXAxisTicks("1h").map((x) => x.label), ["-1h", "-30m", "now"]);
  assert.deepEqual(curveXAxisTicks("6h").map((x) => x.label), ["-6h", "-3h", "now"]);
  assert.deepEqual(curveXAxisTicks("24h", { nowLabel: "现在" }).map((x) => x.label), ["-24h", "-12h", "现在"]);
  assert.deepEqual(curveXAxisTicks("3d").map((x) => x.label), ["-3d", "-1.5d", "now"]);
  assert.deepEqual(curveXAxisTicks("7d").map((x) => x.label), ["-7d", "-3.5d", "now"]);
  assert.deepEqual(curveXAxisTicks("30d", "zh").map((x) => x.label), ["-30d", "-15d", "现在"]);

  saveCurveWindow(storage, "15m");
  assert.equal(loadCurveWindow(storage), "1h");
  saveCurveWindow(storage, "30d");
  assert.equal(loadCurveWindow(storage), "30d");
  assert.equal(mem.get("ark.home.curveWindow"), "30d");
  assert.equal(EN["home.widget.curve_window.15m"], undefined);
  assert.equal(ZH["home.widget.curve_window.15m"], undefined);
  assert.equal(EN["home.widget.curve_window.3d"], "3 days");
  assert.equal(ZH["home.widget.curve_window.3d"], "3 天");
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

test("T-0332 Fritsch-Carlson monotone cubic curve never overshoots and preserves flat zero stretches", () => {
  // Sharp spike followed by consecutive zeros and second rise.
  const spike = buildCurvePath([0, 100, 0, 0, 50], { width: 240, height: 80, padX: 10, padY: 10, maxValue: 100 });
  assert.equal(spike.points.length, 5);
  assert.ok(!spike.line.includes("NaN"));
  assert.ok(!spike.area.includes("NaN"));
  assert.match(spike.line, /C\d/, "expected cubic Bezier C segments for smooth curve");
  // Flat zero stretch (index 2 -> 3) must emit a crisp flat L along plot.bottom.
  assert.ok(spike.line.includes(`L${spike.points[3].x},${spike.plot.bottom}`), `expected flat zero L segment in ${spike.line}`);
  // Parse every cubic control point and verify strict monotonicity (zero overshoot below baseline or above peak).
  let prevPt = spike.points[0];
  let ptIdx = 0;
  for (const tok of spike.line.split(/(?=[MLC])/)) {
    const t = tok.trim();
    if (t.startsWith("C")) {
      const nums = t.slice(1).trim().split(/[\s,]+/).map(Number);
      assert.equal(nums.length, 6);
      const [, cp1y, , cp2y, , endY] = nums;
      const lo = Math.min(prevPt.y, endY);
      const hi = Math.max(prevPt.y, endY);
      assert.ok(cp1y >= lo - 0.1 && cp1y <= hi + 0.1, `cp1y=${cp1y} outside [${lo}, ${hi}]`);
      assert.ok(cp2y >= lo - 0.1 && cp2y <= hi + 0.1, `cp2y=${cp2y} outside [${lo}, ${hi}]`);
      assert.ok(cp1y <= spike.plot.bottom && cp2y <= spike.plot.bottom, "control point dipped below baseline");
      assert.ok(cp1y >= spike.plot.top && cp2y >= spike.plot.top, "control point overshot above top");
      ptIdx += 1;
      prevPt = spike.points[ptIdx];
    } else if (t.startsWith("L")) {
      ptIdx += 1;
      prevPt = spike.points[ptIdx];
    }
  }

  // 0, 1, 2, and 60 points all render cleanly without NaN; smooth:false emits pure polyline.
  assert.equal(buildCurvePath([]).line, "");
  assert.equal(buildCurvePath([50]).points.length, 1);
  const two = buildCurvePath([10, 90]);
  assert.match(two.line, /^M[\d.,]+ L[\d.,]+$/);
  const hiRes = buildCurvePath(Array.from({ length: 60 }, (_, i) => (i % 10 === 0 ? i * 100 : 0)));
  assert.equal(hiRes.points.length, 60);
  assert.ok(!hiRes.line.includes("NaN") && !hiRes.area.includes("NaN"));
  const linear = buildCurvePath([0, 100, 0, 50], { smooth: false });
  assert.ok(!linear.line.includes("C"), "smooth:false should emit linear polyline");
});

test("T-0335 loadCurveSmooth / saveCurveSmooth persistence & i18n keys", () => {
  assert.equal(CURVE_SMOOTH_KEY, "ark.home.curveSmooth");
  const mem = new Map();
  const storage = {
    getItem: (k) => (mem.has(k) ? mem.get(k) : null),
    setItem: (k, v) => mem.set(k, String(v)),
  };
  // Default true when unset or non-false value.
  assert.equal(loadCurveSmooth(null), true);
  assert.equal(loadCurveSmooth(storage), true);
  mem.set(CURVE_SMOOTH_KEY, "1");
  assert.equal(loadCurveSmooth(storage), true);
  mem.set(CURVE_SMOOTH_KEY, "true");
  assert.equal(loadCurveSmooth(storage), true);
  mem.set(CURVE_SMOOTH_KEY, "anything");
  assert.equal(loadCurveSmooth(storage), true);

  // False when stored value is "0" or "false" (case/whitespace insensitive).
  for (const val of ["0", "false", "FALSE", "False", " false ", " 0 "]) {
    mem.set(CURVE_SMOOTH_KEY, val);
    assert.equal(loadCurveSmooth(storage), false, `expected false for ${JSON.stringify(val)}`);
  }

  // Throwing storage gracefully falls back without raising.
  const brokenStorage = {
    getItem() { throw new Error("blocked"); },
    setItem() { throw new Error("quota"); },
  };
  assert.equal(loadCurveSmooth(brokenStorage), true);
  assert.equal(saveCurveSmooth(brokenStorage, false), false);
  assert.equal(saveCurveSmooth(brokenStorage, true), true);

  // saveCurveSmooth persists "1" / "0" and returns normalized boolean.
  assert.equal(saveCurveSmooth(storage, false), false);
  assert.equal(mem.get(CURVE_SMOOTH_KEY), "0");
  assert.equal(loadCurveSmooth(storage), false);
  assert.equal(saveCurveSmooth(storage, true), true);
  assert.equal(mem.get(CURVE_SMOOTH_KEY), "1");
  assert.equal(loadCurveSmooth(storage), true);

  // Symmetric EN/ZH i18n menu labels.
  assert.equal(EN["home.widget.menu.smooth_curve"], "Smooth curve");
  assert.equal(ZH["home.widget.menu.smooth_curve"], "平滑曲线");
});

test("T-0332 high-res CURVE_WINDOW_META, 5-tick desktop X-axis, dot decluttering, hover math, and swimlane downsampling", () => {
  assert.deepEqual(
    Object.fromEntries(CURVE_WINDOWS.map((w) => [w, [CURVE_WINDOW_META[w].bucketMin, CURVE_WINDOW_META[w].bucketCount]])),
    { "1h": [1, 60], "6h": [5, 72], "24h": [15, 96], "3d": [60, 72], "7d": [120, 84], "30d": [360, 120] },
  );
  // Desktop 5-tick (4-tick 24h spacing for 3d) vs compact 3-tick X-axis.
  assert.deepEqual(curveXAxisTicks("1h", { compact: false }).map((x) => x.label), ["-1h", "-45m", "-30m", "-15m", "now"]);
  assert.deepEqual(curveXAxisTicks("6h", { compact: false }).map((x) => x.label), ["-6h", "-4.5h", "-3h", "-1.5h", "now"]);
  assert.deepEqual(curveXAxisTicks("24h", { compact: false, nowLabel: "现在" }).map((x) => x.label), ["-24h", "-18h", "-12h", "-6h", "现在"]);
  assert.deepEqual(curveXAxisTicks("3d", { compact: false, nowLabel: "现在" }).map((x) => x.label), ["-3d", "-2d", "-1d", "现在"]);
  assert.equal(curveXAxisTicks("7d", { compact: false }).length, 5);
  assert.equal(curveXAxisTicks("30d", { compact: false }).length, 5);
  assert.equal(curveXAxisTicks("1h", { compact: true }).length, 3);

  // Dot decluttering: <= 20 keeps all non-zero; > 20 keeps peak + latest only.
  const pts12 = Array.from({ length: 12 }, (_, i) => ({ x: i * 10, y: 50 - i, value: i > 0 ? i * 10 : 0 }));
  assert.equal(selectCurveHighlightPoints(pts12).length, 11);
  const pts60 = Array.from({ length: 60 }, (_, i) => ({
    x: i * 4,
    y: 50,
    value: i === 20 ? 9000 : (i === 55 ? 1200 : (i < 55 && i % 3 === 0 ? 500 : 0)),
  }));
  const picked = selectCurveHighlightPoints(pts60);
  assert.deepEqual(picked.map((p) => [p.index, p.kind]), [[20, "peak"], [55, "latest"]]);
  assert.deepEqual(selectCurveHighlightPoints(Array.from({ length: 60 }, (_, i) => ({ x: i, y: 50, value: 0 }))), []);

  // Hover bucket index & time range formatting.
  assert.equal(curveBucketIndexFromX(38, { left: 38, width: 272 }, 60), 0);
  assert.equal(curveBucketIndexFromX(310, { left: 38, width: 272 }, 60), 59);
  assert.equal(curveBucketIndexFromX(174, { left: 38, width: 272 }, 60), 30);
  assert.equal(formatBucketTimeRange({ at: "2026-12-05T14:41:00Z" }, { windowLabel: "1h", bucketMin: 1, utc: true }), "14:41–14:42");
  assert.equal(formatBucketTimeRange({ at: "2026-12-05T14:00:00Z" }, { windowLabel: "24h", bucketMin: 15, utc: true }), "14:00–14:15");
  assert.equal(formatBucketTimeRange({ at: "2026-12-04T14:00:00Z" }, { windowLabel: "7d", bucketMin: 120, utc: true }), "12/04 14:00–16:00");
  assert.equal(formatBucketTimeRange({ at: "2026-12-04T20:00:00Z" }, { windowLabel: "30d", bucketMin: 360, utc: true }), "12/04 20:00–12/05 02:00");

  // Swimlane downsampling exact divisors for all windows (desktop & compact) + sum conservation.
  const expectedDesktop = { "1h": 20, "6h": 24, "24h": 24, "3d": 24, "7d": 21, "30d": 24 };
  const expectedCompact = { "1h": 15, "6h": 18, "24h": 16, "3d": 18, "7d": 14, "30d": 15 };
  for (const w of CURVE_WINDOWS) {
    const meta = CURVE_WINDOW_META[w];
    const raw = Array.from({ length: meta.bucketCount }, (_, i) => i + 1);
    const expectedSum = raw.reduce((a, b) => a + b, 0);
    const deskCells = downsampleLaneBuckets(raw, swimlaneTargetCells(w, { compact: false }), { windowLabel: w });
    assert.equal(deskCells.length, expectedDesktop[w], `${w} desktop cell count`);
    assert.equal(deskCells.reduce((a, c) => a + c.value, 0), expectedSum, `${w} desktop sum conserved`);
    const compCells = downsampleLaneBuckets(raw, swimlaneTargetCells(w, { compact: true }), { windowLabel: w });
    assert.equal(compCells.length, expectedCompact[w], `${w} compact cell count`);
    assert.equal(compCells.reduce((a, c) => a + c.value, 0), expectedSum, `${w} compact sum conserved`);
  }
  // Short legacy arrays (<= targetCells) keep 1:1 without merging.
  assert.equal(downsampleLaneBuckets([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12], 20).length, 12);

  // Sub-linear sqrt intensity scaling: 0 -> 0, peak -> 100, small active -> [28..100].
  const built = buildSwimlaneCells([
    { id: "s1", buckets: [0, 100, 1000] },
    { id: "s2", buckets: [500, 0, 0] },
  ], { windowLabel: "1h", compact: false });
  assert.equal(built.globalPeak, 1000);
  assert.deepEqual(built.lanes[0].cells.map((c) => c.intensityPct), [0, 51, 100]);
  assert.deepEqual(built.lanes[1].cells.map((c) => c.intensityPct), [79, 0, 0]);

  // T-0372: active 100k subagent cell next to 11.5M turn-end spike stays clearly visible (~35%-55%),
  // strictly monotonic across intermediate levels, and exact at 0 / peak.
  const spiky = buildSwimlaneCells([
    { id: "sub", buckets: [0, 100_000, 1_000_000, 11_500_000] },
  ], { windowLabel: "1h", compact: false });
  assert.equal(spiky.globalPeak, 11_500_000);
  const [p0, p100k, p1m, pPeak] = spiky.lanes[0].cells.map((c) => c.intensityPct);
  assert.equal(p0, 0);
  assert.ok(p100k >= 35 && p100k <= 55, `100k next to 11.5M should stay visible (~35..55%), got ${p100k}`);
  assert.ok(p1m > p100k && p1m < pPeak, `monotonic scaling expected: ${p100k} < ${p1m} < ${pPeak}`);
  assert.equal(pPeak, 100);
});

test("T-0332 regressions: parseTimestampMs Unix seconds, buildSwimlaneCells alignment & all-zero globalPeak", () => {
  // Unix seconds (1764943200 = 2025-12-05T14:00:00Z) must scale to ms (not 1970).
  assert.equal(parseTimestampMs(1764943200), 1764943200_000);
  assert.equal(parseTimestampMs("1764943200"), 1764943200_000);
  assert.equal(parseTimestampMs(1764943200_000), 1764943200_000);
  assert.equal(parseTimestampMs("2026-12-05T14:41:00Z"), Date.parse("2026-12-05T14:41:00Z"));
  assert.ok(Number.isNaN(parseTimestampMs(0)));
  assert.ok(Number.isNaN(parseTimestampMs(-100)));
  assert.ok(Number.isNaN(parseTimestampMs("")));
  assert.ok(Number.isNaN(parseTimestampMs(null)));

  // formatBucketTimeRange handles Unix seconds cleanly (Dec 2025, not Jan 1970).
  assert.equal(
    formatBucketTimeRange({ at: 1764943200 }, { windowLabel: "7d", bucketMin: 120, utc: true }),
    "12/05 14:00–16:00",
  );
  assert.equal(
    formatBucketTimeRange({ start: 1764943200 }, { windowLabel: "1h", bucketMin: 1, utc: true }),
    "14:00–14:01",
  );
  const unixCells = downsampleLaneBuckets([100, 200], 2, {
    bucketsMeta: [{ at: 1764943200 }, { at: 1764943260 }],
    windowLabel: "1h",
    bucketMin: 1,
  });
  assert.equal(new Date(unixCells[0].startAt).getUTCFullYear(), 2025);
  assert.equal(unixCells[1].startAt - unixCells[0].startAt, 60_000);

  // buildSwimlaneCells aligns sibling lanes when one has buckets: [] or shorter buckets.
  const meta60 = Array.from({ length: 60 }, (_, i) => ({ at: 1764943200 + i * 60 }));
  const aligned = buildSwimlaneCells([
    { id: "full", buckets: Array.from({ length: 60 }, (_, i) => (i === 59 ? 1200 : 0)) },
    { id: "empty", buckets: [] },
    { id: "short", buckets: [300, 600] },
  ], { bucketsMeta: meta60, windowLabel: "1h", compact: false });
  assert.equal(aligned.lanes[0].cells.length, 20);
  assert.equal(aligned.lanes[1].cells.length, 20);
  assert.equal(aligned.lanes[2].cells.length, 20);
  assert.equal(aligned.lanes[1].cells.every((c) => c.value === 0 && c.intensityPct === 0), true);
  // Short lane was right-aligned to `now` so its values land in the final cell.
  assert.equal(aligned.lanes[2].cells[19].value, 900);
  assert.equal(aligned.lanes[2].cells[0].value, 0);

  // All-zero data reports globalPeak === 0 (never inflated to 1).
  const allZero = buildSwimlaneCells([
    { id: "z1", buckets: new Array(60).fill(0) },
    { id: "z2", buckets: [] },
  ], { bucketsMeta: meta60, windowLabel: "1h", compact: false });
  assert.equal(allZero.globalPeak, 0);
  assert.equal(allZero.lanes[0].cells.length, 20);
  assert.equal(allZero.lanes[1].cells.length, 20);
  assert.ok(allZero.lanes.every((l) => l.cells.every((c) => c.intensityPct === 0)));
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
