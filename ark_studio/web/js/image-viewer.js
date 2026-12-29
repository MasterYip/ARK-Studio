// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared zoom/pan image viewer, used embedded (Editor image tab, inspector
// preview) and as a floating lightbox (node gallery, sessions, reports).
//
//   mouse wheel     zoom centred on the cursor (lightbox: always; embedded:
//                   when focused). Classic line/page wheels and >=50px notches
//                   zoom directly without holding Ctrl.
//   pinch / Ctrl+wheel  zoom centred on the cursor while moving fingers/cursor
//                   or horizontal deltas also pan in one coupled gesture.
//   two-finger scroll  pan the image (with gesture lock against mid-fling zoom)
//   left-drag       pan (grab / grabbing cursor); touch: one-finger pan,
//                   two-finger pinch (pointer events)
//   double-click    toggle fit <-> 100% at the cursor
//   keys            + / - zoom, 0 fit, 1 100%, arrows pan, Esc closes a lightbox
//   right-click     copy image / copy link / open in new tab; Ctrl+C copies
//
// The <img> itself is transformed (translate + scale, origin 0 0) instead of
// being drawn to a canvas, so SVGs are re-rasterised by the browser and stay
// sharp at any zoom. Pure maths lives in image-viewer-model.js.
import { h } from "./dom-core.js";
import { registerImageLightbox, richText } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { contextMenuOpen, openContextMenu } from "./context-menu.js";
import { attachImageContextMenu, copyImageLink, openImageInNewTab } from "./image-copy.js";
import { nameFromUrl, saveDownload, saveDownloadAs } from "./download-link.js";
import { fileExtensionInfo } from "./media-ext.js";
import { isSameOriginRawMediaUrl, probePdfHead, renderPdfLightboxStage } from "./pdf-preview.js";
import { isXmindItem, renderXmindLightboxStage } from "./xmind-preview.js";
import {
  PINCH_COMPOUND_MS, applyPinchWheelStep, clampPan, distance, fitScale, fitView, formatZoom,
  imageWheelIntent, mediaDocKind, mediaLightboxKind, midpoint, panBy, pinchView, stepScale, wheelFactor, wheelPanDelta, zoomAt,
} from "./image-viewer-model.js";
export { mediaLightboxKind };

const PAN_STEP = 48;
const FIT_PADDING = 12;

/**
 * @param {object} opts
 * @param {string} opts.src
 * @param {string} [opts.alt]
 * @param {"embedded"|"lightbox"} [opts.mode]
 * @param {string} [opts.className]  extra class on the root
 * @param {string} [opts.imgClass]   extra class on the <img>
 * @param {boolean} [opts.toolbar]   show the zoom toolbar (default true)
 * @param {(img: HTMLImageElement) => void} [opts.onLoad]
 * @param {() => void} [opts.onError]
 * @param {() => void} [opts.onClose] Esc handler (lightbox)
 */
export function createImageViewer({
  src, alt = "", mode = "embedded", className = "", imgClass = "", toolbar = true, onLoad, onError, onClose,
} = {}) {
  const lightbox = mode === "lightbox";
  const img = h("img", { class: `iv-img ${imgClass}`.trim(), src, alt, draggable: "false" });
  const readout = h("span", { class: "iv-readout", "aria-live": "polite" }, "100%");
  const button = (label, title, action, cls = "") => h("button", {
    class: `iv-btn ${cls}`.trim(), type: "button", title, "aria-label": title,
    onclick: (event) => { event.stopPropagation(); action(); root.focus({ preventScroll: true }); },
    ondblclick: (event) => event.stopPropagation(),
  }, label);
  const bar = toolbar ? h("div", { class: "iv-toolbar", onpointerdown: (event) => event.stopPropagation() },
    button("−", t("viewer.zoom_out"), () => step(-1), "iv-zoom-out"),
    readout,
    button("+", t("viewer.zoom_in"), () => step(1), "iv-zoom-in"),
    button(icon("fit", "sm"), t("viewer.fit"), () => fit(true), "iv-fit"),
    button("1:1", t("viewer.actual"), () => actual(null, true), "iv-actual")) : null;
  const root = h("div", {
    class: `iv iv-${lightbox ? "lightbox" : "embedded"} ${className}`.trim(),
    tabindex: "0", role: "img", "aria-label": alt || t("viewer.image"), title: t(lightbox ? "viewer.hint_lightbox" : "viewer.hint_embedded"),
  }, img, bar);
  // Right-click: copy image / copy link / open in new tab; Ctrl+C copies.
  attachImageContextMenu(root, () => ({ src: img.currentSrc || img.src, kind: "image", caption: alt }), { focusable: false });

  let nat = { w: 0, h: 0 };
  let view = { scale: 1, x: 0, y: 0 };
  let fitMode = true;
  let loaded = false;

  const stageSize = () => ({ w: root.clientWidth, h: root.clientHeight });
  const point = (event) => {
    const rect = root.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  };
  const fitScaleNow = () => {
    const stage = stageSize();
    return fitScale(nat.w, nat.h, stage.w, stage.h, { padding: FIT_PADDING });
  };

  function apply(next, { animate = false, fitted = false } = {}) {
    const stage = stageSize();
    view = loaded ? clampPan(next, nat.w, nat.h, stage.w, stage.h) : next;
    fitMode = fitted;
    root.classList.toggle("iv-animate", animate);
    img.style.transform = `translate(${view.x}px, ${view.y}px) scale(${view.scale})`;
    readout.textContent = formatZoom(view.scale);
    root.classList.toggle("iv-fitted", fitMode);
    root.dataset.scale = String(view.scale);
    root.dataset.x = String(view.x);
    root.dataset.y = String(view.y);
    root.dataset.fit = fitMode ? "1" : "0";
  }
  function fit(animate = false) {
    if (!loaded) return;
    const stage = stageSize();
    apply(fitView(nat.w, nat.h, stage.w, stage.h, { padding: FIT_PADDING }), { animate, fitted: true });
  }
  function centre() {
    const stage = stageSize();
    return { x: stage.w / 2, y: stage.h / 2 };
  }
  function zoomTo(scale, at = null, animate = false) {
    if (!loaded) return;
    const p = at || centre();
    apply(zoomAt(view, scale, p.x, p.y), { animate });
  }
  function actual(at = null, animate = false) {
    if (!loaded) return;
    if (at) { zoomTo(1, at, animate); return; }
    const stage = stageSize();
    apply({ scale: 1, x: (stage.w - nat.w) / 2, y: (stage.h - nat.h) / 2 }, { animate });
  }
  function step(direction) { zoomTo(stepScale(view.scale, direction), null, true); }

  const onImgLoad = () => {
    if (loaded) return;
    nat = { w: img.naturalWidth || img.width || 300, h: img.naturalHeight || img.height || 150 };
    img.style.width = `${nat.w}px`;
    img.style.height = `${nat.h}px`;
    loaded = true;
    root.classList.add("iv-ready");
    fit();
    onLoad?.(img);
  };
  img.addEventListener("load", onImgLoad);
  img.addEventListener("error", () => onError?.());
  if (img.complete && img.naturalWidth > 0) onImgLoad();

  // Wheel / trackpad -------------------------------------------------------
  // Smart intent (imageWheelIntent): desktop mouse wheel zooms directly around
  // the cursor; trackpad two-finger scroll pans (with gesture lock); trackpad
  // pinch / Ctrl+wheel zooms and pans together in one coupled gesture.
  let zoomPointer = null;
  const wheelState = { lastPanAt: -Infinity, lastPinchAt: -Infinity };
  root.addEventListener("wheel", (event) => {
    if (!loaded) {
      if (lightbox && (event.ctrlKey || event.metaKey)) event.preventDefault();
      return;
    }
    if (safariGesture) { event.preventDefault(); return; } // handled by gesturechange
    const nowMs = Date.now();
    const intent = imageWheelIntent(event, wheelState, nowMs);
    if (intent === "none") return;
    const focused = root.contains(document.activeElement);
    if (!lightbox && !focused && intent !== "pinch") return; // let the page scroll
    event.preventDefault();
    if (intent === "pinch") {
      const p = point(event);
      const prev = zoomPointer && nowMs - zoomPointer.t < PINCH_COMPOUND_MS ? zoomPointer : null;
      const next = applyPinchWheelStep(view, event, p, prev, root.clientHeight);
      wheelState.lastPinchAt = nowMs;
      zoomPointer = { x: p.x, y: p.y, t: nowMs };
      if (!next) return;
      root.classList.remove("iv-animate");
      apply(next);
      return;
    }
    if (intent === "zoom") {
      zoomPointer = null;
      const factor = wheelFactor(event.deltaY, event.deltaMode, root.clientHeight);
      if (factor === 1) return;
      root.classList.remove("iv-animate");
      zoomTo(view.scale * factor, point(event));
      return;
    }
    const pan = wheelPanDelta(event.deltaX, event.deltaY, event.deltaMode, root.clientHeight);
    if (!pan.x && !pan.y) return;
    const coupled = nowMs - wheelState.lastPinchAt < PINCH_COMPOUND_MS;
    wheelState.lastPanAt = nowMs;
    if (!coupled) zoomPointer = null;
    const stage = stageSize();
    const dx = coupled || nat.w * view.scale > stage.w + 1 ? -pan.x : 0;
    const dy = coupled || nat.h * view.scale > stage.h + 1 ? -pan.y : 0;
    if (!dx && !dy) return;
    root.classList.remove("iv-animate");
    apply(panBy(view, dx, dy));
  }, { passive: false });

  // WebKit/macOS trackpad GestureEvents carry scale and the gesture's moving
  // midpoint, so a single pinch gesture can zoom around the fingers while the
  // midpoint movement pans (pinchView). Browsers without them use the Ctrl+
  // wheel branch above.
  let safariGesture = null;
  let gestureEndTimer = 0;
  const endSafariGesture = () => {
    safariGesture = null;
    zoomPointer = null;
    clearTimeout(gestureEndTimer);
  };
  root.addEventListener("gesturestart", (event) => {
    if (!loaded) return;
    event.preventDefault();
    clearTimeout(gestureEndTimer);
    root.classList.remove("iv-animate");
    safariGesture = { view: { ...view }, mid: point(event) };
    zoomPointer = null;
  }, { passive: false });
  root.addEventListener("gesturechange", (event) => {
    if (!loaded || !safariGesture) return;
    event.preventDefault();
    const scale = Number.isFinite(event.scale) && event.scale > 0 ? event.scale : 1;
    apply(pinchView(safariGesture.view, 1, scale, safariGesture.mid, point(event)));
  }, { passive: false });
  root.addEventListener("gestureend", (event) => {
    if (!loaded) return;
    event.preventDefault();
    clearTimeout(gestureEndTimer);
    gestureEndTimer = setTimeout(endSafariGesture, 120);
  }, { passive: false });

  // Pointer: pan with one pointer, pinch with two ----------------------------
  const pointers = new Map();
  let gesture = null;
  const startGesture = () => {
    const pts = [...pointers.values()];
    if (pts.length >= 2) {
      gesture = { kind: "pinch", start: { ...view }, dist: distance(pts[0], pts[1]), mid: midpoint(pts[0], pts[1]) };
    } else if (pts.length === 1) {
      gesture = { kind: "pan", start: { ...view }, from: pts[0] };
    } else gesture = null;
  };
  root.addEventListener("pointerdown", (event) => {
    if (!loaded || (event.pointerType === "mouse" && event.button !== 0)) return;
    if (event.target.closest?.(".iv-toolbar")) return;
    event.preventDefault();
    root.focus({ preventScroll: true });
    try { root.setPointerCapture?.(event.pointerId); } catch { /* ignore */ }
    pointers.set(event.pointerId, point(event));
    root.classList.add("iv-grabbing");
    root.classList.remove("iv-animate");
    startGesture();
  });
  root.addEventListener("pointermove", (event) => {
    if (!pointers.has(event.pointerId) || !gesture) return;
    pointers.set(event.pointerId, point(event));
    const pts = [...pointers.values()];
    if (gesture.kind === "pinch" && pts.length >= 2) {
      apply(pinchView(gesture.start, gesture.dist, distance(pts[0], pts[1]), gesture.mid, midpoint(pts[0], pts[1])));
    } else if (gesture.kind === "pan") {
      const p = pts[0];
      if (Math.abs(p.x - gesture.from.x) + Math.abs(p.y - gesture.from.y) < 1) return;
      apply(panBy(gesture.start, p.x - gesture.from.x, p.y - gesture.from.y));
    }
  });
  const endPointer = (event) => {
    if (!pointers.delete(event.pointerId)) return;
    if (!pointers.size) root.classList.remove("iv-grabbing");
    startGesture();
  };
  root.addEventListener("pointerup", endPointer);
  root.addEventListener("pointercancel", endPointer);
  root.addEventListener("lostpointercapture", endPointer);

  root.addEventListener("dblclick", (event) => {
    if (!loaded || event.target.closest?.(".iv-toolbar")) return;
    event.preventDefault();
    if (fitMode) actual(point(event), true);
    else fit(true);
  });

  // Keyboard -----------------------------------------------------------------
  root.addEventListener("keydown", (event) => {
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    const pan = event.shiftKey ? PAN_STEP * 4 : PAN_STEP;
    const moves = { ArrowLeft: [pan, 0], ArrowRight: [-pan, 0], ArrowUp: [0, pan], ArrowDown: [0, -pan] };
    let handled = true;
    if (event.key === "+" || event.key === "=") step(1);
    else if (event.key === "-" || event.key === "_") step(-1);
    else if (event.key === "0") fit(true);
    else if (event.key === "1") actual(null, true);
    else if (moves[event.key]) apply(panBy(view, ...moves[event.key]), { animate: true });
    else if (event.key === "Escape" && onClose) onClose();
    else handled = false;
    if (handled) { event.preventDefault(); event.stopPropagation(); }
  });

  // Re-fit when the stage changes size while in fit mode.
  let observer = null;
  const onResize = () => { if (loaded && fitMode) fit(); };
  if (typeof ResizeObserver === "function") {
    observer = new ResizeObserver(onResize);
    observer.observe(root);
  } else window.addEventListener("resize", onResize);

  return {
    el: root,
    img,
    view: () => ({ ...view, fit: fitMode, naturalWidth: nat.w, naturalHeight: nat.h }),
    fit: () => fit(true),
    actual: () => actual(null, true),
    zoomIn: () => step(1),
    zoomOut: () => step(-1),
    zoomTo,
    focus: () => root.focus({ preventScroll: true }),
    destroy: () => { observer?.disconnect(); window.removeEventListener("resize", onResize); },
  };
}

/**
 * Floating lightbox around a viewer. `actions` are extra header nodes
 * (download / open externally); `meta` is a small caption (e.g. file size).
 */
export function openImageLightbox({ src, alt = "", title = "", meta = "", actions = [], className = "" } = {}) {
  document.querySelector(".iv-overlay")?.__ivClose?.();
  let closed = false;
  const previousFocus = document.activeElement;
  const close = () => {
    if (closed) return;
    closed = true;
    viewer.destroy();
    overlay.remove();
    document.removeEventListener("keydown", onKey, true);
    previousFocus?.focus?.({ preventScroll: true });
  };
  const viewer = createImageViewer({ src, alt, mode: "lightbox", onClose: close });
  // Esc anywhere closes, even if focus moved to a header button.
  const onKey = (event) => {
    if (event.key !== "Escape" || contextMenuOpen()) return; // Esc closes the image menu first
    event.preventDefault();
    event.stopPropagation();
    close();
  };
  const defaultActions = !actions.length && src ? [
    h("button", {
      class: "btn sm ghost iv-dl", type: "button", title: t("download.direct"),
      onclick: () => saveDownload(src, { filename: mediaFilename({ url: src, kind: "image", caption: title || alt }, src) }),
    }, icon("download", "sm"), t("action.download")),
    h("button", {
      class: "btn sm ghost iv-save-as", type: "button", title: t("download.save_as"),
      onclick: () => saveDownloadAs(src, { filename: mediaFilename({ url: src, kind: "image", caption: title || alt }, src) }),
    }, icon("save", "sm"), t("download.save_as")),
  ] : [];
  const dialog = h("div", { class: "iv-dialog", role: "dialog", "aria-modal": "true", "aria-label": title || alt || t("viewer.image") },
    h("div", { class: "iv-head" },
      h("span", { class: "iv-title", title: title || alt }, title || alt),
      meta ? h("span", { class: "iv-meta" }, meta) : null,
      h("span", { class: "iv-spacer" }),
      ...defaultActions,
      ...actions,
      h("button", { class: "icon-btn iv-close", type: "button", title: t("action.close"), "aria-label": t("action.close"), onclick: close }, icon("x", "sm"))),
    viewer.el);
  const overlay = h("div", { class: `iv-overlay ${className}`.trim(), onclick: (event) => {
    if (event.target === overlay) close();
  } }, dialog);
  overlay.addEventListener("wheel", (event) => {
    if (event.defaultPrevented) return;
    if (event.ctrlKey || event.metaKey || event.target === overlay || event.target?.closest?.(".iv-head")) event.preventDefault();
  }, { passive: false });
  overlay.__ivClose = close;
  (document.getElementById("overlay-root") || document.body).appendChild(overlay);
  document.addEventListener("keydown", onKey, true);
  viewer.focus();
  return { close, viewer, el: overlay };
}

/**
 * A lightbox over a list of attachments (a node's media): the zoom/pan
 * image viewer, a video or audio player, or the browser's PDF viewer, with
 * previous/next (buttons, ← / →, PageUp / PageDown) and Esc to close.
 * Markdown and plain text attachments render their content directly; other
 * files show their name and an Open button.  With `onEdit(item)` the Open
 * buttons close the lightbox and open the attachment in the Editor instead
 * of the `onOpen(item)` browser-link fallback.
 * @param {object} opts { items, index, title, srcOf(item) -> url, onOpen(item), onEdit(item) }
 */
// Isolated HTML sandbox for lightbox rendering (matches editor.js HTML_SANDBOX, T-0900):
// opaque origin — never allow-same-origin or allow-top-navigation.
const HTML_DOC_SANDBOX = "allow-scripts allow-popups allow-forms allow-modals allow-pointer-lock allow-downloads";
const HTML_DOC_MAX_BYTES = 10 * 1024 * 1024;
const HTML_MIME_RE = /^(?:text\/html|application\/xhtml\+xml)\b/;

function releaseMedia(root) {
  if (!root?.querySelectorAll) return;
  for (const el of root.querySelectorAll("video, audio")) {
    try { el.pause?.(); } catch { /* noop */ }
    try { el.removeAttribute?.("src"); } catch { /* noop */ }
    try { el.load?.(); } catch { /* noop */ }
  }
  for (const frame of root.querySelectorAll("iframe.iv-doc-html-frame, iframe.iv-pdf")) {
    try { frame.removeAttribute?.("srcdoc"); } catch { /* noop */ }
    try { frame.removeAttribute?.("src"); } catch { /* noop */ }
  }
}

function buildHtmlDocPreview(text, label) {
  const frame = h("iframe", {
    class: "iv-doc-html-frame",
    title: label,
    sandbox: HTML_DOC_SANDBOX,
    referrerpolicy: "no-referrer",
    allow: "fullscreen",
    srcdoc: text,
  });
  const sourceWrap = h("div", { class: "iv-doc-html-source", hidden: true }, h("pre", { class: "iv-doc-pre" }, text));
  let mode = "preview";
  const previewBtn = h("button", {
    class: "iv-doc-mode-btn is-active", type: "button", dataset: { ivHtmlMode: "preview" }, "aria-pressed": "true",
    onclick: () => setMode("preview"),
  }, t("editor.preview"));
  const sourceBtn = h("button", {
    class: "iv-doc-mode-btn", type: "button", dataset: { ivHtmlMode: "source" }, "aria-pressed": "false",
    onclick: () => setMode("source"),
  }, t("editor.source"));
  const setMode = (next) => {
    mode = next === "source" ? "source" : "preview";
    const isSource = mode === "source";
    frame.hidden = isSource;
    sourceWrap.hidden = !isSource;
    previewBtn.classList.toggle("is-active", !isSource);
    sourceBtn.classList.toggle("is-active", isSource);
    previewBtn.setAttribute("aria-pressed", String(!isSource));
    sourceBtn.setAttribute("aria-pressed", String(isSource));
  };
  const bar = h("div", { class: "iv-doc-html-bar" },
    h("span", { class: "iv-doc-sandbox-badge", title: t("viz.sandbox_hint") }, icon("shield", "sm"), t("viz.sandboxed")),
    h("div", { class: "iv-doc-mode-seg", role: "group" }, previewBtn, sourceBtn));
  return h("div", { class: "iv-doc-preview iv-doc-html" }, bar, frame, sourceWrap);
}

const DOC_BINARY_MIME_RE = /^(?:image|video|audio)\/|^application\/(?:pdf|zip|gzip|x-gzip|x-tar|rar|7z)$/;

function looksBinaryText(text) {
  if (!text) return false;
  if (text.includes("\u0000")) return true;
  const sample = text.slice(0, 2048);
  let replacement = 0;
  for (const ch of sample) if (ch === "\uFFFD") replacement += 1;
  return replacement > 0 && replacement / sample.length > 0.02;
}

function resolveDocFetchUrl(src) {
  const raw = String(src || "").trim();
  if (!raw) return "";
  try { return new URL(raw, document.baseURI || location.href).href; } catch { return raw; }
}

const MEDIA_EXT_RE = /\.[A-Za-z][A-Za-z0-9]{0,9}$/;

function sanitizeFilename(raw) {
  return String(raw || "")
    .replace(/[<>:"/\\|?*\x00-\x1f]+/g, "_")
    .replace(/^[\s.]+|[\s.]+$/g, "");
}

function dataUrlImageExt(candidates) {
  for (const raw of candidates) {
    const s = String(raw || "").trim();
    const m = /^data:image\/([a-z0-9+.-]+)(?:[;,]|$)/i.exec(s);
    if (!m) continue;
    const sub = m[1].toLowerCase();
    if (sub === "svg+xml") return ".svg";
    if (sub === "jpeg") return ".jpg";
    if (sub === "x-icon" || sub === "vnd.microsoft.icon") return ".ico";
    const clean = sub.replace(/[^a-z0-9]/g, "");
    if (clean) return `.${clean}`;
  }
  return "";
}

/** Clean download filename (with extension) for a lightbox media item. */
export function mediaFilename(item = {}, src = "") {
  const directName = sanitizeFilename(item?.filename);
  if (directName && MEDIA_EXT_RE.test(directName)) return directName;

  const urlCandidates = [item?.sourceUrl, item?.source_url, item?.url, item?.raw_url, src];
  for (const raw of urlCandidates) {
    const s = String(raw || "").trim();
    if (!s || /^data:/i.test(s) || /^blob:/i.test(s)) continue;
    if (/^[A-Za-z]:[\\/]/.test(s)) {
      const winBase = sanitizeFilename(s.split(/[\\/]/).pop() || "");
      if (winBase && MEDIA_EXT_RE.test(winBase)) return winBase;
      continue;
    }
    let parsed;
    try {
      parsed = new URL(s, "http://x/");
    } catch {
      continue;
    }
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:" && parsed.protocol !== "file:") continue;
    if (/\/api\/media\/\d+\/(raw|thumb|poster)$/i.test(parsed.pathname)) continue;
    const fromPathParam = parsed.searchParams.get("path") || "";
    if (fromPathParam) {
      const paramBase = sanitizeFilename(fromPathParam.split(/[\\/]/).pop() || "");
      if (paramBase && MEDIA_EXT_RE.test(paramBase)) return paramBase;
    }
    const rawLast = parsed.pathname.split("/").pop() || "";
    let decoded = rawLast;
    try { decoded = decodeURIComponent(rawLast); } catch { /* keep raw */ }
    const base = sanitizeFilename(decoded);
    if (base && MEDIA_EXT_RE.test(base)) return base;
    const fromUrl = sanitizeFilename(nameFromUrl(s));
    if (fromUrl && MEDIA_EXT_RE.test(fromUrl)) return fromUrl;
  }

  const extInfo = fileExtensionInfo(item);
  const kind = mediaLightboxKind(item);
  const dataExt = dataUrlImageExt([src, item?.url, item?.raw_url, item?.sourceUrl, item?.source_url]);
  const ext = dataExt
    || (extInfo.ext ? `.${extInfo.ext.toLowerCase()}` : "")
    || (kind === "video" ? ".mp4" : kind === "audio" ? ".mp3" : kind === "pdf" ? ".pdf" : kind === "image" ? ".png" : "");
  const rawLabel = sanitizeFilename(item?.caption || item?.title || "");
  if (rawLabel) {
    if (MEDIA_EXT_RE.test(rawLabel)) return rawLabel;
    return ext ? `${rawLabel}${ext}` : rawLabel;
  }
  return ext ? `media${ext}` : "download";
}

function attachMediaElementContextMenu(el, { src, filename, isVideo = false, onOpenItem = null }) {
  el.addEventListener("contextmenu", (event) => {
    event.preventDefault();
    event.stopPropagation();
    const menuItems = [
      {
        id: "media-download",
        label: t("download.direct"),
        icon: "download",
        onClick: () => saveDownload(src, { filename }),
      },
      {
        id: "media-save-as",
        label: t("download.save_as"),
        icon: "save",
        onClick: () => saveDownloadAs(src, { filename }),
      },
      { separator: true },
      {
        id: "media-copy-link",
        label: t("media.copy_media_link"),
        icon: "link",
        onClick: () => copyImageLink(src),
      },
      {
        id: "media-open-tab",
        label: t("media.open_tab"),
        icon: "external",
        onClick: () => (onOpenItem ? onOpenItem() : openImageInNewTab(src)),
      },
      { separator: true },
      {
        id: "media-loop",
        label: t("media.video_loop"),
        checked: Boolean(el.loop),
        onClick: () => { el.loop = !el.loop; },
      },
    ];
    if (isVideo && document.pictureInPictureEnabled && typeof el.requestPictureInPicture === "function") {
      const inPip = document.pictureInPictureElement === el;
      menuItems.push({
        id: "media-pip",
        label: t("media.pip"),
        checked: inPip,
        onClick: () => {
          if (document.pictureInPictureElement === el) {
            document.exitPictureInPicture?.().catch?.(() => {});
          } else {
            el.requestPictureInPicture().catch?.(() => {});
          }
        },
      });
    }
    openContextMenu({
      x: event.clientX || 0,
      y: event.clientY || 0,
      items: menuItems,
      className: "media-context-menu",
      returnFocus: el,
    });
  });
}

export function openMediaLightbox({ items = [], index = 0, title = "", srcOf = (item) => item.url, onOpen = null, onEdit = null } = {}) {
  if (!items.length) return null;
  document.querySelector(".iv-overlay")?.__ivClose?.();
  let closed = false;
  let current = Math.max(0, Math.min(items.length - 1, index));
  let viewer = null;
  let docSeq = 0;
  let docAbort = null;
  const cancelDocLoad = () => {
    docSeq += 1;
    if (docAbort) { try { docAbort.abort(); } catch { /* noop */ } docAbort = null; }
  };
  const previousFocus = document.activeElement;
  const titleEl = h("span", { class: "iv-title" });
  const metaEl = h("span", { class: "iv-meta" });
  const stage = h("div", { class: "iv-media-stage" });
  const step = (delta) => { if (items.length > 1) show((current + delta + items.length) % items.length); };
  const prev = h("button", { class: "icon-btn iv-prev", type: "button", title: t("viewer.prev"), "aria-label": t("viewer.prev"), onclick: () => step(-1) }, icon("chevronLeft", "sm"));
  const next = h("button", { class: "icon-btn iv-next", type: "button", title: t("viewer.next"), "aria-label": t("viewer.next"), onclick: () => step(1) }, icon("chevronRight", "sm"));
  const currentMedia = () => {
    const item = items[current];
    const src = srcOf(item);
    return { item, src, filename: mediaFilename(item, src) };
  };
  const dlBtn = h("button", {
    class: "btn sm ghost iv-dl", type: "button", title: t("download.direct"),
    onclick: () => { const { src, filename } = currentMedia(); if (src) saveDownload(src, { filename }); },
  }, icon("download", "sm"), t("action.download"));
  const saveAsBtn = h("button", {
    class: "btn sm ghost iv-save-as", type: "button", title: t("download.save_as"),
    onclick: () => { const { src, filename } = currentMedia(); if (src) saveDownloadAs(src, { filename }); },
  }, icon("save", "sm"), t("download.save_as"));
  const openTitle = onEdit ? t("editor.open_in_editor") : t("action.open");
  const openIcon = onEdit ? "edit" : "external";
  const openCurrent = (item) => {
    if (onEdit) { close(); onEdit(item); return; }
    onOpen?.(item);
  };
  const openBtn = (onEdit || onOpen) ? h("button", {
    class: "btn sm ghost iv-open", type: "button", title: openTitle, "aria-label": openTitle,
    onclick: () => openCurrent(items[current]),
  }, icon(openIcon, "sm"), t("action.open")) : null;
  const close = () => {
    if (closed) return;
    closed = true;
    cancelDocLoad();
    viewer?.destroy();
    releaseMedia(stage);
    overlay.remove();
    document.removeEventListener("keydown", onKey, true);
    previousFocus?.focus?.({ preventScroll: true });
  };
  function show(i) {
    cancelDocLoad();
    current = i;
    viewer?.destroy();
    viewer = null;
    releaseMedia(stage);
    stage.replaceChildren();
    const item = items[current];
    const src = srcOf(item);
    const filename = mediaFilename(item, src);
    const fallbackLabel = filename && filename !== "download" ? filename : "";
    const label = item.caption || item.title || fallbackLabel || t("viewer.image");
    titleEl.textContent = title ? `${title} · ${label}` : label;
    titleEl.title = titleEl.textContent;
    metaEl.textContent = items.length > 1 ? `${current + 1} / ${items.length}` : "";
    dlBtn.hidden = !src;
    saveAsBtn.hidden = !src;
    const kind = mediaLightboxKind(item, filename);
    const showToken = docSeq;
    const isStale = () => closed || showToken !== docSeq;
    const setAbort = (ctrl) => { docAbort = ctrl; };
    stage.dataset.kind = kind;
    const renderFileCard = () => {
      const extInfo = fileExtensionInfo(item);
      stage.dataset.kind = "file";
      stage.replaceChildren(
        h("div", { class: "iv-file" },
          h("span", { class: `iv-file-ext is-ext-${extInfo.kind}` }, extInfo.label),
          h("div", { class: "iv-file-name" }, label),
          h("div", { class: "iv-file-actions" },
            src ? h("button", { class: "btn primary sm", type: "button", onclick: () => saveDownload(src, { filename }) }, icon("download", "sm"), t("action.download")) : null,
            src ? h("button", { class: "btn sm ghost", type: "button", onclick: () => saveDownloadAs(src, { filename }) }, icon("save", "sm"), t("download.save_as")) : null,
            (onEdit || onOpen) ? h("button", { class: "btn sm ghost iv-file-open", type: "button", title: openTitle, "aria-label": openTitle, onclick: () => openCurrent(item) }, icon(openIcon, "sm"), t("action.open")) : null)),
      );
    };
    const renderPdfPreview = (prefetchedHead = null) => renderPdfLightboxStage({
      stage, src, label, filename, isStale, setAbort,
      onOpenTab: onOpen ? () => onOpen(item) : null, prefetchedHead,
    });
    const renderDocPreview = (docKind) => {
      stage.dataset.kind = "doc";
      stage.replaceChildren(h("div", { class: "iv-doc-loading", role: "status" }, h("span", { class: "spinner" }), t("action.loading")));
      if (!src || typeof fetch !== "function") { renderFileCard(); return; }
      const token = docSeq;
      const controller = typeof AbortController === "function" ? new AbortController() : null;
      docAbort = controller;
      const url = resolveDocFetchUrl(src);
      fetch(url, { credentials: "same-origin", signal: controller?.signal })
        .then(async (res) => {
          if (closed || token !== docSeq) return;
          if (!res || !res.ok) throw new Error("doc load failed");
          const ctype = String(res.headers?.get?.("content-type") || "").toLowerCase();
          if (DOC_BINARY_MIME_RE.test(ctype)) throw new Error("binary doc");
          const text = await res.text();
          if (closed || token !== docSeq) return;
          docAbort = null;
          if (!text || !text.trim() || looksBinaryText(text)) { renderFileCard(); return; }
          try {
            const isHtml = docKind === "html" || (docKind !== "markdown" && HTML_MIME_RE.test(ctype));
            if (isHtml && text.length > HTML_DOC_MAX_BYTES) { renderFileCard(); return; }
            const body = docKind === "markdown"
              ? h("div", { class: "iv-doc-preview iv-doc-markdown" }, richText(text, item.projectId ? { project: item.projectId } : {}))
              : isHtml
                ? buildHtmlDocPreview(text, label)
                : h("div", { class: "iv-doc-preview iv-doc-text" }, h("pre", { class: "iv-doc-pre" }, text));
            stage.replaceChildren(body);
          } catch {
            renderFileCard();
          }
        })
        .catch(() => {
          if (closed || token !== docSeq) return;
          renderFileCard();
        });
    };
    const docKind = kind === "file" ? mediaDocKind(item, filename) : "";
    if (kind === "image") {
      viewer = createImageViewer({
        src,
        alt: label,
        mode: "lightbox",
        onClose: close,
        onError: () => {
          if (isStale()) return;
          viewer?.destroy();
          viewer = null;
          if (item.inferred && src) {
            probePdfHead({ src, isStale, setAbort, onPdf: renderPdfPreview, onNotPdf: renderFileCard });
            return;
          }
          renderFileCard();
        },
      });
      stage.appendChild(viewer.el);
      viewer.focus();
    } else if (kind === "video") {
      const video = h("video", { class: "iv-video", src, controls: true, autoplay: true, playsinline: true, preload: "metadata" });
      if (src) attachMediaElementContextMenu(video, { src, filename, isVideo: true, onOpenItem: onOpen ? () => onOpen(item) : null });
      if (item.startTime != null) {
        const startAt = Number(item.startTime);
        const endAt = item.endTime != null ? Number(item.endTime) : null;
        if (Number.isFinite(startAt)) {
          video.dataset.anchorSeekBound = "1";
          const start = () => { video.currentTime = startAt; video.play?.()?.catch?.(() => {}); };
          if (video.readyState >= 1) start();
          else video.addEventListener("loadedmetadata", start, { once: true });
          if (endAt != null && Number.isFinite(endAt)) {
            const stop = () => {
              if (video.currentTime >= endAt) { video.pause?.(); video.removeEventListener("timeupdate", stop); }
            };
            video.addEventListener("timeupdate", stop);
          }
          if (item.timeLabel) video.title = item.timeLabel;
        }
      }
      stage.appendChild(video);
    } else if (kind === "audio") {
      const audio = h("audio", { class: "iv-audio", src, controls: true, autoplay: true, preload: "metadata" });
      if (src) attachMediaElementContextMenu(audio, { src, filename, isVideo: false, onOpenItem: onOpen ? () => onOpen(item) : null });
      stage.appendChild(audio);
    } else if (isXmindItem(item, src)) {
      renderXmindLightboxStage({ stage, src, item, label, filename, isStale, setAbort });
    } else if (kind === "pdf") {
      renderPdfPreview();
    } else if (docKind) {
      renderDocPreview(docKind);
    } else if (isSameOriginRawMediaUrl(src) && !fileExtensionInfo(item).ext) {
      stage.replaceChildren(h("div", { class: "iv-doc-loading", role: "status" }, h("span", { class: "spinner" }), t("action.loading")));
      probePdfHead({ src, isStale, setAbort, onPdf: renderPdfPreview, onNotPdf: renderFileCard });
    } else {
      renderFileCard();
    }
    prev.disabled = next.disabled = items.length < 2;
  }
  const onKey = (event) => {
    if (contextMenuOpen()) return; // the image menu has the keys
    if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); close(); return; }
    if (event.target?.closest?.("video, audio, iframe")) return;
    const delta = { ArrowLeft: -1, PageUp: -1, ArrowRight: 1, PageDown: 1 }[event.key];
    if (!delta || items.length < 2) return;
    event.preventDefault();
    event.stopPropagation();
    step(delta);
  };
  const dialog = h("div", { class: "iv-dialog iv-media", role: "dialog", "aria-modal": "true", "aria-label": title || t("viewer.image") },
    h("div", { class: "iv-head" }, prev, next, titleEl, metaEl, h("span", { class: "iv-spacer" }), dlBtn, saveAsBtn, openBtn,
      h("button", { class: "icon-btn iv-close", type: "button", title: t("action.close"), "aria-label": t("action.close"), onclick: close }, icon("x", "sm"))),
    stage);
  const overlay = h("div", { class: "iv-overlay iv-media-overlay", onclick: (event) => { if (event.target === overlay) close(); } }, dialog);
  overlay.addEventListener("wheel", (event) => {
    if (event.defaultPrevented) return;
    if (event.ctrlKey || event.metaKey || event.target === overlay || event.target?.closest?.(".iv-head")) event.preventDefault();
  }, { passive: false });
  overlay.__ivClose = close;
  (document.getElementById("overlay-root") || document.body).appendChild(overlay);
  document.addEventListener("keydown", onKey, true);
  show(current);
  return { close, show, get index() { return current; }, el: overlay };
}

registerImageLightbox(openImageLightbox);
