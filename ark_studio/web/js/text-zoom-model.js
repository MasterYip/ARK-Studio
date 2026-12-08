// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Text size of reading and editing surfaces (Ctrl+wheel over them, like an
// editor's zoom): Markdown displays (.rich), the Editor's code/Markdown
// editor and preview, the node body and the comment boxes.  It is a factor
// on their font sizes (CSS --text-zoom), separate from the page zoom
// (Ctrl+= / Ctrl+-) and from Settings › Display text size.  Pure, so Node
// tests cover it; text-zoom.js wires it to the page.

export const TEXT_ZOOM_KEY = "ark.textZoom";
export const TEXT_ZOOM_MIN = 0.7;
export const TEXT_ZOOM_MAX = 2;
// Areas where Ctrl+wheel changes the text size.  Everything else (the graph
// canvas, the image viewer, plain page chrome) keeps its own wheel handling
// or the page zoom.
export const TEXT_ZOOM_TARGETS = ".rich, .ed-code, .ed-markdown, .nd-body, .comments-input, .inspector-body-input";
// One mouse wheel notch (100 px) is about 10 %; a trackpad pinch sends many
// small Ctrl+wheel events and changes the size smoothly.
const PER_PIXEL = 0.001;
const MAX_EVENT_STEP = 0.15;

export function clampTextZoom(value) {
  const n = Number(value);
  if (!Number.isFinite(n) || n <= 0) return 1;
  const clamped = Math.min(TEXT_ZOOM_MAX, Math.max(TEXT_ZOOM_MIN, n));
  // Close to 100 % snaps back to it, so zooming out again ends at the default.
  if (Math.abs(clamped - 1) < 0.02) return 1;
  return Math.round(clamped * 100) / 100;
}

/** A wheel event's vertical distance in pixels (line and page modes converted). */
export function wheelPixels(event = {}, pageHeight = 800) {
  const dy = Number(event.deltaY) || 0;
  if (event.deltaMode === 1) return dy * 33;
  if (event.deltaMode === 2) return dy * pageHeight;
  return dy;
}

/** The next factor after a Ctrl+wheel of `pixels` (negative: larger text). */
export function nextTextZoom(current, pixels) {
  const step = Math.max(-MAX_EVENT_STEP, Math.min(MAX_EVENT_STEP, -Number(pixels || 0) * PER_PIXEL));
  // Unsnapped while zooming so small pinch steps add up near 100 %.
  const raw = (Number(current) || 1) * Math.exp(step);
  return Math.round(Math.min(TEXT_ZOOM_MAX, Math.max(TEXT_ZOOM_MIN, raw)) * 1000) / 1000;
}

/** Ctrl+wheel over a text area changes its text size (not the page zoom). */
export function isTextZoomWheel(event = {}) {
  return Boolean(event.ctrlKey) && !event.defaultPrevented && !event.altKey;
}

/** Ctrl+0 (Cmd+0 on macOS), main row or numpad. */
export function isResetKey(event = {}, mac = false) {
  const mod = mac ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
  if (!mod || event.altKey || event.shiftKey) return false;
  return event.key === "0" || event.code === "Digit0" || event.code === "Numpad0";
}

export function readTextZoom(storage) {
  try { return clampTextZoom(storage?.getItem(TEXT_ZOOM_KEY) ?? 1); } catch { return 1; }
}

export function writeTextZoom(storage, value) {
  const v = clampTextZoom(value);
  try {
    if (v === 1) storage?.removeItem(TEXT_ZOOM_KEY);
    else storage?.setItem(TEXT_ZOOM_KEY, String(v));
  } catch { /* storage unavailable: this page only */ }
  return v;
}
