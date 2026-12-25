// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure maths for the roadmap viewer's pan/zoom (graph-roadmap.js).
//
// The roadmap lives in a scroll container (so its sticky lane column, sticky
// branch badges and native scrollbars keep working) whose inner layers are
// geometrically scaled with CSS `transform: scale(...)` (avoiding CSS `zoom`,
// which triggers browser minimum-font-size clamping on HTML text while
// shrinking line-height).
// A view is { scale, left, top }: `left`/`top` are the scroll offsets in
// viewport pixels and one unscaled content pixel is drawn `scale` viewport
// pixels wide.  No DOM access, so `node --test tests/js/roadmap_view_model.test.mjs`
// covers it.
import { pinchWheelFactor, wheelFactor, wheelPanDelta } from "./image-viewer-model.js";

export const MIN_SCALE = 0.2;
export const MAX_SCALE = 2.5;
// A mouse-wheel notch is ~100px (or deltaMode 1/2); trackpad scroll gestures
// arrive as small pixel deltas (or carry a horizontal component).
export const WHEEL_ZOOM_NOTCH = 50;

export { pinchWheelFactor, wheelFactor, wheelPanDelta };

const finite = (value, fallback = 0) => (Number.isFinite(value) ? value : fallback);

export function clampScale(scale) {
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, finite(scale, 1)));
}

/** Scale that shows the whole roadmap width; never upscales past 100%. */
export function fitWidthScale(contentWidth, viewportWidth) {
  const content = finite(contentWidth), viewport = finite(viewportWidth);
  if (content <= 0 || viewport <= 0) return 1;
  return clampScale(Math.min(1, viewport / content));
}

/**
 * Zoom to `nextScale` keeping the content point under viewport point (px, py)
 * fixed.  This is what makes wheel/pinch zoom follow the cursor.
 */
export function zoomScrollAt(view, nextScale, px, py) {
  const scale = clampScale(nextScale);
  const current = Math.max(MIN_SCALE, finite(view?.scale, 1));
  const x = finite(px), y = finite(py);
  const ratio = scale / current;
  return {
    scale,
    left: (finite(view?.left) + x) * ratio - x,
    top: (finite(view?.top) + y) * ratio - y,
  };
}

/** Move the scroll viewport by (dx, dy) in viewport pixels (wheel pan). */
export function panScroll(view, dx, dy) {
  return { scale: view.scale, left: finite(view.left) + finite(dx), top: finite(view.top) + finite(dy) };
}

/** Drag the content by (dx, dy): the content follows the pointer. */
export function dragScroll(view, dx, dy) {
  return panScroll(view, -finite(dx), -finite(dy));
}

/**
 * Two-finger pinch: scale around the start midpoint, then follow the midpoint
 * as it moves (one gesture can zoom and pan at once).
 */
export function pinchScrollView(start, startDist, dist, startMid, mid) {
  // WebKit GestureEvents pass a normalised scale (startDist=1, dist=event.scale),
  // which is < 1 when pinching in to zoom out: keep positive distances instead
  // of clamping them to 1, so both zooming in and zooming out work.
  const startDistance = Math.max(1e-6, finite(startDist, 1));
  const distance = Math.max(1e-6, finite(dist, startDistance));
  const zoomed = zoomScrollAt(start, start.scale * (distance / startDistance), startMid.x, startMid.y);
  return panScroll(zoomed, -(mid.x - startMid.x), -(mid.y - startMid.y));
}

export function clampScroll(view, maxLeft, maxTop) {
  const maxX = Math.max(0, finite(maxLeft)), maxY = Math.max(0, finite(maxTop));
  return {
    scale: view.scale,
    left: Math.min(maxX, Math.max(0, finite(view.left))),
    top: Math.min(maxY, Math.max(0, finite(view.top))),
  };
}

/** What a wheel event means for the roadmap: zoom, pinch zoom, pan or none. */
export function wheelIntent(event = {}) {
  if (event.ctrlKey || event.metaKey) return "pinch";
  const dx = Math.abs(finite(event.deltaX)), dy = Math.abs(finite(event.deltaY));
  if (!dx && !dy) return "none";
  if (event.deltaMode) return "zoom"; // line/page wheel: a classic mouse wheel
  if (dx > 0) return "pan"; // two-finger scroll (often with a horizontal part)
  if (dy >= WHEEL_ZOOM_NOTCH) return "zoom";
  return "pan";
}
