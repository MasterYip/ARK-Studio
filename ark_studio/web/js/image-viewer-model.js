// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure maths for the shared zoom/pan image viewer (web/js/image-viewer.js).
// No DOM access, so `node --test tests/js/image_viewer_model.test.mjs` covers it.
//
// A view is { scale, x, y }: the image's top-left corner sits at (x, y) in
// stage pixels and every image pixel is drawn `scale` stage pixels wide, i.e.
// CSS `transform: translate(x, y) scale(scale)` with transform-origin 0 0.

export const MIN_SCALE = 0.1;
export const MAX_SCALE = 20;
export const STEP = 1.25;
// Wheel deltas are turned into a zoom factor exp(-delta * WHEEL_RATE), so a
// classic 100px mouse-wheel notch zooms ~14% and trackpads zoom continuously.
export const WHEEL_RATE = 0.0015;
// Per-event clamp so one fast flick cannot jump straight to the limits.
const MAX_WHEEL_FACTOR = 2;
// Trackpad pinch (sent as Ctrl/Cmd + wheel) arrives as many small deltas; its
// rate is larger than a mouse notch so the gesture follows the fingers.
export const PINCH_RATE = 0.01;
const MAX_PINCH_FACTOR = 1.35;
// A classic mouse-wheel notch is ~100px (or deltaMode 1/2); trackpad scroll
// gestures arrive as small pixel deltas or carry a horizontal component.
export const WHEEL_ZOOM_NOTCH = 50;
// Keep fast vertical trackpad flings or interleaved pinch+pan translations
// from flipping mid-gesture into mouse-wheel zoom.
export const TRACKPAD_PAN_LOCK_MS = 180;
export const PINCH_COMPOUND_MS = 250;

const finite = (value, fallback = 0) => (Number.isFinite(value) ? value : fallback);

export function clampScale(scale, min = MIN_SCALE, max = MAX_SCALE) {
  return Math.min(max, Math.max(min, finite(scale, 1)));
}

/** Scale that fits the whole image in the stage; never upscales past 1:1. */
export function fitScale(imageW, imageH, stageW, stageH, { padding = 0, upscale = false } = {}) {
  const w = finite(imageW), hgt = finite(imageH);
  const sw = Math.max(1, finite(stageW) - 2 * padding), sh = Math.max(1, finite(stageH) - 2 * padding);
  if (w <= 0 || hgt <= 0) return 1;
  const fit = Math.min(sw / w, sh / hgt);
  return clampScale(upscale ? fit : Math.min(1, fit));
}

/** View with the image centred in the stage at `scale`. */
export function centeredView(imageW, imageH, stageW, stageH, scale) {
  const s = clampScale(scale);
  return { scale: s, x: (stageW - imageW * s) / 2, y: (stageH - imageH * s) / 2 };
}

export function fitView(imageW, imageH, stageW, stageH, options) {
  return centeredView(imageW, imageH, stageW, stageH, fitScale(imageW, imageH, stageW, stageH, options));
}

/**
 * Zoom to `scale` keeping the image point under stage point (px, py) fixed.
 * That is what makes wheel zoom follow the cursor.
 */
export function zoomAt(view, scale, px, py) {
  const next = clampScale(scale);
  const ratio = next / view.scale;
  return { scale: next, x: px - (px - view.x) * ratio, y: py - (py - view.y) * ratio };
}

/** Zoom factor for one wheel event (deltaMode 0 = px, 1 = lines, 2 = pages). */
export function wheelFactor(deltaY, deltaMode = 0, pageHeight = 800) {
  const unit = deltaMode === 1 ? 16 : deltaMode === 2 ? pageHeight : 1;
  const factor = Math.exp(-finite(deltaY) * unit * WHEEL_RATE);
  return Math.min(MAX_WHEEL_FACTOR, Math.max(1 / MAX_WHEEL_FACTOR, factor));
}

/** Zoom factor for one trackpad-pinch / Ctrl+wheel event. */
export function pinchWheelFactor(deltaY, deltaMode = 0, pageHeight = 800) {
  const unit = deltaMode === 1 ? 16 : deltaMode === 2 ? pageHeight : 1;
  const factor = Math.exp(-finite(deltaY) * unit * PINCH_RATE);
  return Math.min(MAX_PINCH_FACTOR, Math.max(1 / MAX_PINCH_FACTOR, factor));
}

/** Pixels to pan for a plain two-finger scroll / wheel event. */
export function wheelPanDelta(deltaX, deltaY, deltaMode = 0, pageHeight = 800) {
  const unit = deltaMode === 1 ? 16 : deltaMode === 2 ? pageHeight : 1;
  return { x: finite(deltaX) * unit, y: finite(deltaY) * unit };
}

/**
 * Classify a wheel event for the image viewer:
 *  - "pinch": trackpad two-finger pinch or Ctrl/Cmd+wheel
 *  - "zoom":  desktop mouse wheel (line/page mode, or a vertical notch outside
 *             an active trackpad pan/pinch gesture)
 *  - "pan":   trackpad two-finger scroll (horizontal delta, small pixel deltas,
 *             or continuation within TRACKPAD_PAN_LOCK_MS of a trackpad pan/pinch)
 *  - "none":  zero delta without pinch modifier
 */
export function imageWheelIntent(event = {}, state = null, nowMs = 0) {
  if (event.ctrlKey || event.metaKey) return "pinch";
  const dx = Math.abs(finite(event.deltaX));
  const dy = Math.abs(finite(event.deltaY));
  if (!dx && !dy) return "none";
  if (event.deltaMode) return "zoom";
  if (dx > 0) return "pan";
  const inWindow = (at) => Number.isFinite(at) && nowMs - at >= 0 && nowMs - at < TRACKPAD_PAN_LOCK_MS;
  if (state && (inWindow(state.lastPanAt) || inWindow(state.lastPinchAt))) return "pan";
  if (dy >= WHEEL_ZOOM_NOTCH) return "zoom";
  return "pan";
}

/**
 * One Ctrl/Cmd+wheel (trackpad pinch) step: zooms around the previous pointer
 * position (or current pointer on the first frame) and translates by both the
 * horizontal wheel component and cursor movement so a single pinch gesture can
 * zoom and pan simultaneously without anchor drift.
 */
export function applyPinchWheelStep(view, event, p, prevPointer = null, pageHeight = 800) {
  const factor = pinchWheelFactor(event?.deltaY, event?.deltaMode, pageHeight);
  const pan = wheelPanDelta(event?.deltaX, 0, event?.deltaMode, pageHeight);
  const moveX = prevPointer ? finite(p?.x) - finite(prevPointer.x) : 0;
  const moveY = prevPointer ? finite(p?.y) - finite(prevPointer.y) : 0;
  const dx = -pan.x + moveX;
  const dy = moveY;
  if (factor === 1 && !dx && !dy) return null;
  const anchor = prevPointer || p;
  let next = view;
  if (factor !== 1) next = zoomAt(next, next.scale * factor, finite(anchor?.x), finite(anchor?.y));
  if (dx || dy) next = panBy(next, dx, dy);
  return next;
}

export function stepScale(scale, direction) {
  return clampScale(direction > 0 ? scale * STEP : scale / STEP);
}

export function panBy(view, dx, dy) {
  return { scale: view.scale, x: view.x + finite(dx), y: view.y + finite(dy) };
}

/**
 * Keep at least `keep` stage pixels of the image inside the stage (or the
 * whole image when it is smaller than that), so it can never be lost off-screen.
 */
export function clampPan(view, imageW, imageH, stageW, stageH, keep = 48) {
  const w = imageW * view.scale, hgt = imageH * view.scale;
  const kx = Math.min(keep, w), ky = Math.min(keep, hgt);
  const x = Math.min(stageW - kx, Math.max(kx - w, view.x));
  const y = Math.min(stageH - ky, Math.max(ky - hgt, view.y));
  return { scale: view.scale, x, y };
}

/**
 * Two-finger pinch: scale by the change in finger distance around the start
 * midpoint, then follow the midpoint as it moves (pan while pinching).
 */
export function pinchView(start, startDist, dist, startMid, mid) {
  const zoomed = zoomAt(start, start.scale * (finite(dist, 1) / Math.max(1, finite(startDist, 1))), startMid.x, startMid.y);
  return panBy(zoomed, mid.x - startMid.x, mid.y - startMid.y);
}

export function distance(a, b) {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

export function midpoint(a, b) {
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
}

export function formatZoom(scale) {
  const pct = finite(scale, 1) * 100;
  return `${pct < 10 ? pct.toFixed(1).replace(/\.0$/, "") : Math.round(pct)}%`;
}

export function sameView(a, b, epsilon = 0.01) {
  return Boolean(a && b) && Math.abs(a.scale - b.scale) < epsilon / 100
    && Math.abs(a.x - b.x) < epsilon && Math.abs(a.y - b.y) < epsilon;
}

// ------------------------------------------------------------ document preview
// Attachments that the media lightbox renders as a document instead of a bare
// file card: Markdown (rendered with dom.js richText), HTML (rendered inside an
// isolated sandboxed iframe, T-0900), and plain text/code (shown preformatted).
// Extensions are read from the item's original URL, filename, caption/title or
// a ?path= / ?filename= query parameter; the server's /api/media/N/raw endpoint
// has no extension of its own.
const MARKDOWN_DOC_EXT = new Set(["md", "markdown", "mdx", "mdown", "mkd"]);
const HTML_DOC_EXT = new Set(["html", "htm"]);
const TEXT_DOC_EXT = new Set([
  "txt", "text", "log", "json", "jsonl", "ndjson", "csv", "tsv", "yaml", "yml", "toml",
  "xml", "ini", "cfg", "conf", "env", "properties", "tex", "bib", "rst", "srt", "vtt",
  "js", "mjs", "cjs", "jsx", "ts", "mts", "cts", "tsx", "py", "pyi", "go", "rs", "java",
  "kt", "swift", "scala", "c", "h", "cc", "cpp", "cxx", "hpp", "cs", "sh", "bash", "zsh",
  "ps1", "bat", "cmd", "sql", "css", "scss", "less", "vue", "svelte",
  "rb", "php", "pl", "lua", "r", "jl", "gradle", "dockerfile", "makefile", "cmake",
]);
const DOC_EXT_RE = /\.([a-z][a-z0-9]{0,9})$/i;
const DOC_CAPTION_EXT_RE = /(?:^|[\s([{"'`/])[^\s/[\]{}"'`]+\.([a-z][a-z0-9]{0,9})(?=$|[\s)\]}"'`,;:])/i;
const MEDIA_RAW_ENDPOINT_RE = /\/api\/media\/\d+\/(?:raw|thumb|poster)$/i;
const VIDEO_LIGHTBOX_EXT = new Set(["mp4", "webm", "mov", "m4v", "ogv"]);
const AUDIO_LIGHTBOX_EXT = new Set(["mp3", "wav", "ogg", "oga", "m4a", "aac", "flac", "opus"]);
const IMAGE_LIGHTBOX_EXT = new Set(["png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "avif"]);

function docExtFromPath(raw) {
  const text = String(raw || "").trim();
  if (!text || /^(?:data:|blob:)/i.test(text)) return "";
  const hash = text.indexOf("#");
  let pathText = hash >= 0 ? text.slice(0, hash) : text;
  let search = "";
  const q = pathText.indexOf("?");
  if (q >= 0) { search = pathText.slice(q + 1); pathText = pathText.slice(0, q); }
  const candidates = [];
  if (search) {
    for (const part of search.split("&")) {
      const idx = part.indexOf("=");
      if (idx < 0) continue;
      const key = part.slice(0, idx).toLowerCase();
      if (!["path", "filename", "name", "file"].includes(key)) continue;
      let value = part.slice(idx + 1).replace(/\+/g, " ");
      try { value = decodeURIComponent(value); } catch { /* keep raw */ }
      if (value) { candidates.push(value); break; }
    }
  }
  candidates.push(pathText);
  for (const candidate of candidates) {
    if (!candidate || MEDIA_RAW_ENDPOINT_RE.test(candidate)) continue;
    const base = candidate.replace(/\\/g, "/").split("/").pop() || "";
    const match = DOC_EXT_RE.exec(base);
    if (match) return match[1].toLowerCase();
  }
  return "";
}

function pathExtFromItem(item = {}, filename = "") {
  const pathCandidates = [item.sourceUrl, item.source_url, item.filename, filename, item.url, item.raw_url];
  for (const candidate of pathCandidates) {
    const ext = docExtFromPath(candidate);
    if (ext) return ext;
  }
  return "";
}

function captionExtFromItem(item = {}) {
  for (const candidate of [item.caption, item.title]) {
    const match = DOC_CAPTION_EXT_RE.exec(String(candidate || ""));
    if (match) return match[1].toLowerCase();
  }
  return "";
}

function itemMime(item = {}) {
  return String(item.mime || item.mime_type || item.contentType || item.content_type || "")
    .split(";")[0].trim().toLowerCase();
}

/** What the media lightbox shows for an attachment: "video" | "audio" | "pdf" | "image" | "file". */
export function mediaLightboxKind(item = {}, filename = "") {
  const pathExt = pathExtFromItem(item, filename);
  const mime = itemMime(item);
  const kind = String(item.kind || item.mediaKind || "").toLowerCase();
  if (kind === "video" || mime.startsWith("video/") || VIDEO_LIGHTBOX_EXT.has(pathExt)) return "video";
  if (kind === "audio" || mime.startsWith("audio/") || AUDIO_LIGHTBOX_EXT.has(pathExt)) return "audio";
  if (kind === "pdf" || mime === "application/pdf" || pathExt === "pdf") return "pdf";
  const explicitImage = Boolean(item.is_image) || kind === "image" || mime.startsWith("image/")
    || /^data:image\//i.test(item.url || "") || IMAGE_LIGHTBOX_EXT.has(pathExt);
  if (!pathExt && !explicitImage) {
    const capExt = captionExtFromItem(item);
    if (VIDEO_LIGHTBOX_EXT.has(capExt)) return "video";
    if (AUDIO_LIGHTBOX_EXT.has(capExt)) return "audio";
    if (capExt === "pdf") return "pdf";
  }
  if (kind === "file" || item.is_image === false) return "file";
  if (explicitImage) return "image";
  return "file";
}

/**
 * "markdown" | "html" | "text" | "" for a lightbox attachment.  Uses the
 * original filename/URL first, then the caption/title (which may carry
 * " · from T-1"), then the MIME type or kind.
 */
export function mediaDocKind(item = {}, filename = "") {
  const kind = String(item.kind || item.mediaKind || "").toLowerCase();
  if (["image", "video", "audio", "pdf"].includes(kind)) return "";
  if (kind === "markdown") return "markdown";
  if (kind === "html") return "html";
  const ext = pathExtFromItem(item, filename) || captionExtFromItem(item);
  if (MARKDOWN_DOC_EXT.has(ext)) return "markdown";
  if (HTML_DOC_EXT.has(ext)) return "html";
  const mime = itemMime(item);
  if (mime === "text/markdown" || mime === "text/x-markdown") return "markdown";
  if (mime === "text/html" || mime === "application/xhtml+xml") return "html";
  if (TEXT_DOC_EXT.has(ext)) return "text";
  if (/^(?:text\/(?:plain|csv)|application\/(?:json|xml|x-yaml|x-sh))$/.test(mime)) return "text";
  return "";
}
