// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/roadmap_view_model.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  MAX_SCALE, MIN_SCALE, WHEEL_ZOOM_NOTCH, clampScale, clampScroll, dragScroll,
  fitWidthScale, panScroll, pinchScrollView, pinchWheelFactor, wheelFactor,
  wheelIntent, wheelPanDelta, zoomScrollAt,
} from "../../ark_studio/web/js/roadmap-view-model.js";

const near = (a, b, eps = 1e-9) => assert.ok(Math.abs(a - b) < eps, `${a} != ${b}`);
const contentAt = (view, px) => (view.left + px) / view.scale;

test("clampScale keeps roadmap zoom within its range", () => {
  assert.equal(MIN_SCALE, 0.2);
  assert.equal(MAX_SCALE, 2.5);
  assert.equal(clampScale(0.01), MIN_SCALE);
  assert.equal(clampScale(99), MAX_SCALE);
  assert.equal(clampScale(1.25), 1.25);
  assert.equal(clampScale(Number.NaN), 1);
  assert.equal(clampScale(0), MIN_SCALE);
});

test("fitWidthScale fits the whole width and never upscales past 100%", () => {
  near(fitWidthScale(2000, 1000), 0.5);
  near(fitWidthScale(1000, 1000), 1);
  near(fitWidthScale(500, 1000), 1);
  near(fitWidthScale(100000, 1000), MIN_SCALE);
  assert.equal(fitWidthScale(0, 1000), 1);
  assert.equal(fitWidthScale(2000, 0), 1);
});

test("zoomScrollAt keeps the content point under the cursor fixed", () => {
  const view = { scale: 1, left: 100, top: 50 };
  const px = 400, py = 300;
  const beforeX = contentAt(view, px), beforeY = (view.top + py) / view.scale;
  const next = zoomScrollAt(view, 2.5, px, py);
  near(next.scale, 2.5);
  near((next.left + px) / next.scale, beforeX);
  near((next.top + py) / next.scale, beforeY);
  const out = zoomScrollAt(next, 0.5, px, py);
  near(out.scale, 0.5);
  near((out.left + px) / out.scale, beforeX);
  near((out.top + py) / out.scale, beforeY);
  const capped = zoomScrollAt(view, 100, px, py);
  assert.equal(capped.scale, MAX_SCALE);
  near((capped.left + px) / capped.scale, beforeX);
  assert.equal(zoomScrollAt(view, 0.001, px, py).scale, MIN_SCALE);
});

test("panScroll and dragScroll move the viewport in the right direction", () => {
  const view = { scale: 1.5, left: 20, top: 30 };
  assert.deepEqual(panScroll(view, 12, -8), { scale: 1.5, left: 32, top: 22 });
  assert.deepEqual(dragScroll(view, 12, -8), { scale: 1.5, left: 8, top: 38 });
  assert.deepEqual(panScroll(view, Number.NaN, undefined), { scale: 1.5, left: 20, top: 30 });
});

test("pinchScrollView scales around the midpoint and follows it", () => {
  const start = { scale: 1, left: 20, top: 10 };
  const startMid = { x: 50, y: 60 }, mid = { x: 70, y: 80 };
  const beforeX = contentAt(start, startMid.x), beforeY = (start.top + startMid.y) / start.scale;
  const next = pinchScrollView(start, 100, 200, startMid, mid);
  near(next.scale, 2);
  near((next.left + mid.x) / next.scale, beforeX);
  near((next.top + mid.y) / next.scale, beforeY);
  const degenerate = pinchScrollView(start, 0, 0, startMid, startMid);
  near(degenerate.scale, 1);
  assert.deepEqual(degenerate, { scale: 1, left: 20, top: 10 });
});

test("pinchScrollView zooms out for WebKit normalised scales below 1", () => {
  const start = { scale: 1, left: 20, top: 10 };
  const mid = { x: 120, y: 90 };
  const beforeX = contentAt(start, mid.x), beforeY = (start.top + mid.y) / start.scale;
  const out = pinchScrollView(start, 1, 0.8, mid, mid);
  near(out.scale, 0.8);
  near((out.left + mid.x) / out.scale, beforeX);
  near((out.top + mid.y) / out.scale, beforeY);
  // Repeated pinch-in settles below 1 instead of ratcheting at the start scale.
  const more = pinchScrollView(start, 1, 0.5, mid, mid);
  near(more.scale, 0.5);
});

test("clampScroll keeps the viewport inside the content bounds", () => {
  assert.deepEqual(clampScroll({ scale: 1, left: -10, top: 500 }, 200, 100), { scale: 1, left: 0, top: 100 });
  assert.deepEqual(clampScroll({ scale: 1, left: 50, top: 20 }, 200, 100), { scale: 1, left: 50, top: 20 });
  assert.deepEqual(clampScroll({ scale: 1, left: 50, top: 20 }, -5, -5), { scale: 1, left: 0, top: 0 });
});

test("wheelIntent sends mouse wheel to zoom, pinch to pinch, trackpad scroll to pan", () => {
  assert.equal(wheelIntent({ ctrlKey: true, deltaY: -5 }), "pinch");
  assert.equal(wheelIntent({ metaKey: true, deltaY: 4, deltaX: 2 }), "pinch");
  assert.equal(wheelIntent({ deltaY: -100 }), "zoom");
  assert.equal(wheelIntent({ deltaY: WHEEL_ZOOM_NOTCH }), "zoom");
  assert.equal(wheelIntent({ deltaY: 3, deltaMode: 1 }), "zoom");
  assert.equal(wheelIntent({ deltaY: 2, deltaMode: 2 }), "zoom");
  assert.equal(wheelIntent({ deltaY: 20 }), "pan");
  assert.equal(wheelIntent({ deltaY: 20, deltaX: 4 }), "pan");
  assert.equal(wheelIntent({ deltaY: -100, deltaX: 8 }), "pan");
  assert.equal(wheelIntent({ deltaY: 0, deltaX: 0 }), "none");
  assert.equal(wheelIntent({}), "none");
});

test("shared wheel factors and pan deltas behave for roadmap events", () => {
  assert.ok(wheelFactor(-120) > 1 && wheelFactor(120) < 1);
  assert.ok(pinchWheelFactor(-10) > pinchWheelFactor(-3));
  assert.deepEqual(wheelPanDelta(12, -30), { x: 12, y: -30 });
  assert.deepEqual(wheelPanDelta(1, -1, 1), { x: 16, y: -16 });
});
