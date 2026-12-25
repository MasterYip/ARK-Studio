// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// When a <video> or <audio> cannot be decoded here (no decoder for the
// codec, e.g. H.264 in WebKitGTK without the GStreamer decoders on Linux),
// the player is replaced by a short note and a button that opens the file
// in the system player (the app saves it, then opens it) or, in a browser,
// downloads it. Thumbnails (no controls) are only marked; their lightbox
// shows the note.
//
// One capturing "error" listener on the document covers every player
// (lightbox, editor, inspector, session workspace): media errors do not
// bubble, but they do pass the capture phase.

import { desktopShell, nameFromUrl, saveDownload } from "./download-link.js";

export const LINUX_DECODERS_COMMAND = "sudo apt install gstreamer1.0-libav gstreamer1.0-plugins-good gstreamer1.0-plugins-bad"; // i18n-ignore shell command

const MEDIA_ERR_DECODE = 3;
const MEDIA_ERR_SRC_NOT_SUPPORTED = 4;
const NETWORK_NO_SOURCE = 3;
const activeProbes = new WeakMap();

/** True when `url` is an http(s) URL with the same origin as `win`. */
export function isSameOriginUrl(url, win = globalThis.window) {
  if (!url) return false;
  const origin = win?.location?.origin;
  if (!origin) return false;
  try {
    const parsed = new URL(url, win?.location?.href || undefined);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return false;
    return parsed.origin === origin;
  } catch {
    return false;
  }
}

function shouldProbeStatus(media) {
  if (!media) return false;
  const code = media.error?.code || 0;
  return code === MEDIA_ERR_SRC_NOT_SUPPORTED || (!media.error && media.networkState === NETWORK_NO_SOURCE);
}

function resolveFetch(options) {
  if (options?.fetch !== undefined) return typeof options.fetch === "function" ? options.fetch : null;
  const win = options?.win;
  if (typeof win?.fetch === "function") return (...args) => win.fetch(...args);
  if (win && win === globalThis.window && typeof globalThis.fetch === "function") {
    return (...args) => globalThis.fetch(...args);
  }
  return null;
}

function removeEl(el) {
  if (!el) return;
  if (typeof el.remove === "function") {
    el.remove();
  } else if (el.parentElement && typeof el.parentElement.removeChild === "function") {
    el.parentElement.removeChild(el);
  } else {
    el.hidden = true;
    if (el.style) el.style.display = "none";
  }
}

function findByClass(root, cls) {
  if (!root) return null;
  if (typeof root.querySelector === "function") {
    const found = root.querySelector(`.${cls}`);
    if (found) return found;
  }
  if (typeof root.find === "function") return root.find(cls);
  const stack = [...(root.children || [])];
  while (stack.length) {
    const node = stack.shift();
    if (String(node?.className || "").split(/\s+/).includes(cls)) return node;
    if (node?.children?.length) stack.push(...node.children);
  }
  return null;
}

/**
 * Probes a failing same-origin media URL with a lightweight HEAD request to
 * distinguish HTTP 403/404 server errors from genuine browser codec failures.
 * Updates `panel` (or thumbnail `media.title`) cleanly when still attached
 * and pointing at the same URL.
 */
export async function probeMediaError(media, panel, options = {}) {
  const { win = globalThis.window, t } = options;
  if (!media || !t || !shouldProbeStatus(media)) return null;
  const base = win?.location?.href || "";
  const url = mediaSource(media, base);
  if (!isSameOriginUrl(url, win)) return null;
  const fetchFn = resolveFetch(options);
  if (!fetchFn) return null;
  const probe = { url, panel };
  activeProbes.set(media, probe);
  let status = 0;
  try {
    const res = await fetchFn(url, { method: "HEAD", credentials: "same-origin" });
    status = Number(res?.status || 0);
  } catch {
    return null;
  }
  if (activeProbes.get(media) !== probe) return null;
  if (media.dataset?.mediaFailed !== "1") return null;
  if (mediaSource(media, base) !== url) return null;
  if ("isConnected" in media && !media.isConnected) return null;
  if (panel) {
    if ("isConnected" in panel ? !panel.isConnected : !panel.parentElement) return null;
  } else if (!media.parentElement) {
    return null;
  }
  const msg = status === 403
    ? t("media.error_forbidden")
    : status === 404
      ? t("media.error_not_found")
      : "";
  if (!msg) return status;
  if (panel) {
    if (panel.dataset) panel.dataset.mediaErrorStatus = String(status);
    const note = findByClass(panel, "media-fallback-msg");
    if (note) note.textContent = msg;
    removeEl(findByClass(panel, "media-fallback-open"));
    removeEl(findByClass(panel, "media-fallback-hint"));
  } else {
    media.title = msg;
  }
  return status;
}

/** The <video>/<audio> an error event belongs to, or null. */
export function mediaOf(target) {
  const name = String(target?.localName || "").toLowerCase();
  if (name === "video" || name === "audio") return target;
  if (name === "source") {
    const parent = target.parentElement || target.parentNode;
    const p = String(parent?.localName || "").toLowerCase();
    return p === "video" || p === "audio" ? parent : null;
  }
  return null;
}

/** True when the element failed because this engine cannot decode the file. */
export function undecodable(media) {
  if (!media) return false;
  const code = media.error?.code || 0;
  if (code === MEDIA_ERR_DECODE || code === MEDIA_ERR_SRC_NOT_SUPPORTED) return true;
  // A failing <source> child: no MediaError, but no usable source either.
  return !media.error && media.networkState === NETWORK_NO_SOURCE;
}

/** WebKitGTK (Linux desktop app, Epiphany): video goes through GStreamer. */
export function isLinuxWebKit(ua = "") {
  const s = String(ua);
  return /Linux/.test(s) && !/Android/.test(s) && /AppleWebKit/.test(s) && !/Chrome\/|Chromium\/|Edg\//.test(s);
}

/** The file address of the element (without the #t= fragment), absolute. */
export function mediaSource(media, base = "") {
  const sourceEl = media?.querySelector?.("source[src]");
  const raw = media?.currentSrc || media?.getAttribute?.("src") || media?.dataset?.src || sourceEl?.getAttribute?.("src") || "";
  if (!raw) return "";
  try {
    const url = new URL(raw, base || undefined);
    url.hash = "";
    return url.href;
  } catch {
    return String(raw).split("#")[0];
  }
}

/**
 * Opens `url` outside the page: in the app it is saved (the system "Save as"
 * dialog) and then opened with the default player; files of other sites go
 * to the system browser; a browser downloads the file.
 */
export async function openInSystemPlayer(url, { win = globalThis.window, doc = globalThis.document, save = saveDownload } = {}) {
  const desktop = desktopShell(win);
  let sameOrigin = true;
  try { sameOrigin = new URL(url, win?.location?.href).origin === win?.location?.origin; } catch { /* relative */ }
  if (!sameOrigin) {
    win?.open?.(url, "_blank", "noopener");
    return { state: "external" };
  }
  const result = await save(url, { filename: nameFromUrl(url) || "video.mp4", win, doc });
  if (desktop?.openLocal && result?.state === "saved" && result.path) {
    try {
      await desktop.openLocal(result.path);
      return { ...result, state: "opened" };
    } catch { /* the saved card still offers "Show in folder" */ }
  }
  return result;
}

/** The note shown instead of a player that cannot decode its file. */
export function fallbackPanel(media, { doc, win, t, ua = "", open = openInSystemPlayer }) {
  const video = String(media.localName || "").toLowerCase() !== "audio";
  const url = mediaSource(media, win?.location?.href || "");
  const panel = doc.createElement("div");
  panel.className = "media-fallback";
  panel.setAttribute("role", "status");
  const note = doc.createElement("p");
  note.className = "media-fallback-msg";
  note.textContent = t(video ? "media.video_unplayable" : "media.audio_unplayable");
  panel.append(note);
  if (url) {
    const button = doc.createElement("button");
    button.type = "button";
    button.className = "btn sm media-fallback-open";
    button.textContent = desktopShell(win) ? t("media.open_system_player") : t("action.download");
    button.addEventListener("click", () => { open(url, { win, doc }); });
    panel.append(button);
  }
  if (isLinuxWebKit(ua)) {
    const hint = doc.createElement("p");
    hint.className = "media-fallback-hint";
    hint.textContent = t("media.linux_decoders");
    const code = doc.createElement("code");
    code.textContent = LINUX_DECODERS_COMMAND;
    hint.append(code);
    panel.append(hint);
  }
  return panel;
}

/** Handles one error event; returns the panel it inserted, if any. */
export function handleMediaError(event, options) {
  const media = mediaOf(event?.target);
  if (!media || media.dataset?.mediaFailed || !undecodable(media)) return null;
  media.dataset.mediaFailed = "1";
  const { t } = options;
  // Thumbnails and previews without controls: mark only (CSS, tooltip).
  if (!media.controls && !media.hasAttribute?.("controls")) {
    media.title = t("media.video_unplayable");
    void probeMediaError(media, null, options);
    return null;
  }
  const panel = fallbackPanel(media, options);
  media.hidden = true;
  if (media.style) media.style.display = "none"; // player CSS may set display
  media.pause?.();
  media.after(panel);
  void probeMediaError(media, panel, options);
  return panel;
}

/** Installs the listener once per document (app.js). */
export function installMediaFallback({ doc = globalThis.document, win = globalThis.window, t, ua = globalThis.navigator?.userAgent || "", fetch } = {}) {
  if (!doc || doc.__arkMediaFallback) return false;
  doc.__arkMediaFallback = true;
  doc.addEventListener("error", (event) => { handleMediaError(event, { doc, win, t, ua, fetch }); }, true);
  return true;
}
