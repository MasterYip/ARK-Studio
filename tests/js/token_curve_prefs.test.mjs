// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unit tests for account-synced Token curve preferences, EMA smoothing, and sqrt/log scaling (T-1059).
import test from "node:test";
import assert from "node:assert/strict";

import {
  DEFAULT_TOKEN_CURVE_PREFS,
  adoptTokenCurvePrefs,
  inverseScaledValue,
  normalizeScaledValue,
  normalizeTokenCurvePrefs,
  smoothCurveValues,
} from "../../ark_studio/web/js/token-curve-prefs.js";
import { buildCurvePath, curveYAxisTicks, niceTightScaleMax } from "../../ark_studio/web/js/home-widgets-model.js";

test("T-1065: niceTightScaleMax fits spike peaks tightly and smoothed plottedPeak fills chart height", () => {
  assert.equal(niceTightScaleMax(100_200_000), 105_000_000);
  assert.ok(niceTightScaleMax(100_200_000) <= 110_000_000);
  const raw = [0, 0, 100_200_000, 0, 0];
  const smoothed = smoothCurveValues(raw, 0.4);
  const plottedPeak = Math.max(...smoothed);
  const ys = curveYAxisTicks(plottedPeak, { tight: true, yScale: "linear" });
  assert.ok(plottedPeak > 60_000_000 && plottedPeak < 61_000_000);
  assert.ok(ys.scaleMax >= plottedPeak && ys.scaleMax <= 70_000_000, `expected <= 70M, got ${ys.scaleMax}`);
  const curve = buildCurvePath(raw, { maxValue: ys.scaleMax, smooth: false, smoothing: 0.4 });
  assert.ok(curve.points[2].y < curve.plot.top + curve.plot.height * 0.2, "smoothed peak should fill >=80% height");
});

test("T-1059: normalizeTokenCurvePrefs clamps ranges and fills defaults", () => {
  assert.deepEqual(normalizeTokenCurvePrefs(null), DEFAULT_TOKEN_CURVE_PREFS);
  assert.deepEqual(
    normalizeTokenCurvePrefs({ smoothing: 2.0, y_scale: "bad", max_lines: 1, default_window: "99d", show_total: false }),
    { smoothing: 0.95, y_scale: "linear", curve_style: "monotone", show_total: false, max_lines: 3, default_window: "6h" },
  );
});

test("T-1059: smoothCurveValues applies causal EMA and leaves values untouched at 0", () => {
  const raw = [0, 60, 0, 0];
  assert.deepEqual(smoothCurveValues(raw, 0), raw);
  const s = smoothCurveValues(raw, 0.5);
  assert.deepEqual(s, [0, 30, 15, 7.5]);
});

test("T-1059: sqrt and log1p scaling lift low series against spikes and invert accurately", () => {
  for (const mode of ["linear", "sqrt", "log"]) {
    const mid = inverseScaledValue(0.5, 60, mode);
    assert.ok(Math.abs(normalizeScaledValue(mid, 60, mode) - 0.5) < 1e-9, `roundtrip failed for ${mode}`);
  }
  assert.ok(normalizeScaledValue(3, 60, "sqrt") > normalizeScaledValue(3, 60, "linear"));
  assert.ok(normalizeScaledValue(3, 60, "log") > normalizeScaledValue(3, 60, "sqrt"));
  const tSqrt = curveYAxisTicks(60, { tight: true, yScale: "sqrt" });
  assert.ok(Math.abs(tSqrt.ticks[1].value - 15) < 1e-9, `expected ~15, got ${tSqrt.ticks[1].value}`);
  const pathLin = buildCurvePath([3, 60], { yScale: "linear", smooth: false });
  const pathLog = buildCurvePath([3, 60], { yScale: "log", smooth: false });
  assert.ok(pathLog.points[0].y < pathLin.points[0].y, "log scale lifts small value higher (smaller SVG y)");
});

test("T-1059: adoptTokenCurvePrefs honors account value and clears on null", () => {
  const store = new Map();
  const storage = {
    getItem: (k) => store.has(k) ? store.get(k) : null,
    setItem: (k, v) => store.set(k, String(v)),
    removeItem: (k) => store.delete(k),
  };
  assert.equal(adoptTokenCurvePrefs({ token_curve: { smoothing: 0.4, y_scale: "sqrt" } }, storage), null);
  assert.equal(JSON.parse(storage.getItem("ark.tokenCurvePrefs.v1")).y_scale, "sqrt");
  adoptTokenCurvePrefs({ token_curve: null }, storage);
  assert.equal(storage.getItem("ark.tokenCurvePrefs.v1"), null);
});
