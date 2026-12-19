// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Node attachments as Editor sources.  Kept apart from views/editor.js so the
// inspector and the graph can use them without loading the Editor.
import { baseName, fileExtension, viewerFor } from "./editor-model.js";
import { fileExtensionInfo } from "./media-ext.js";

// Feed media items expose the server's extension-less raw endpoint as url /
// raw_url and keep the uploaded file's original path in sourceUrl (or
// filename).  These API paths must never become the tab title or download
// name; the original name and extension are what users expect.
const MEDIA_API_RE = /\/api\/(?:[^?#]*\/)?media\/\d+\/(?:raw|thumb|poster)(?:\/)?(?:[?#]|$)/i;
const RAW_MEDIA_API_RE = /\/api\/(?:[^?#]*\/)?media\/\d+\/raw(?:\/)?(?:[?#]|$)/i;
const RESERVED_MEDIA_NAME_RE = /^(?:raw|thumb|poster)$/i;

const MIME_EXT = {
  "image/png": "png",
  "image/jpeg": "jpg",
  "image/gif": "gif",
  "image/webp": "webp",
  "image/svg+xml": "svg",
  "image/bmp": "bmp",
  "image/avif": "avif",
  "image/x-icon": "ico",
  "image/vnd.microsoft.icon": "ico",
  "video/mp4": "mp4",
  "video/webm": "webm",
  "video/quicktime": "mov",
  "video/x-m4v": "m4v",
  "video/ogg": "ogv",
  "audio/mpeg": "mp3",
  "audio/mp3": "mp3",
  "audio/wav": "wav",
  "audio/x-wav": "wav",
  "audio/ogg": "ogg",
  "audio/mp4": "m4a",
  "audio/aac": "aac",
  "audio/flac": "flac",
  "audio/opus": "opus",
  "application/pdf": "pdf",
  "text/markdown": "md",
  "text/x-markdown": "md",
  "text/plain": "txt",
  "application/json": "json",
  "text/csv": "csv",
  "text/html": "html",
  "application/vnd.android.package-archive": "apk",
};

const KIND_EXT = { image: "png", video: "mp4", audio: "mp3", pdf: "pdf" };

function isMediaApiPath(value) {
  const text = String(value ?? "").trim();
  if (!text) return false;
  return MEDIA_API_RE.test(text);
}

function pathBaseName(value) {
  const text = String(value ?? "").trim();
  if (!text || /^(?:data:|blob:)/i.test(text) || isMediaApiPath(text)) return "";
  let base = baseName(text);
  try { base = decodeURIComponent(base); } catch { /* keep encoded */ }
  base = base.replace(/[?#].*$/, "").trim();
  if (!base || RESERVED_MEDIA_NAME_RE.test(base)) return "";
  return base;
}

function mediaIdOf(item) {
  const raw = item?.id ?? item?.mediaId ?? item?.media_id;
  if (raw !== undefined && raw !== null && String(raw).trim() !== "") {
    const id = Number(raw);
    if (Number.isInteger(id) && id > 0) return id;
  }
  for (const candidate of [item?.raw_url, item?.url]) {
    const match = /\/api\/(?:[^?#]*\/)?media\/(\d+)\/(?:raw|thumb|poster)(?:[?#]|$)/i.exec(String(candidate || ""));
    if (match) return Number(match[1]);
  }
  return raw ?? null;
}

function originalMediaPath(item) {
  for (const candidate of [item?.sourceUrl, item?.source_url, item?.filename, item?.url]) {
    const text = String(candidate ?? "").trim();
    if (!text || /^(?:data:|blob:)/i.test(text) || isMediaApiPath(text)) continue;
    const base = baseName(text);
    if (!base || RESERVED_MEDIA_NAME_RE.test(base)) continue;
    return text;
  }
  return "";
}

function mediaRawUrlOf(item, mediaId) {
  for (const candidate of [item?.raw_url, item?.url]) {
    const text = String(candidate ?? "").trim();
    if (text && RAW_MEDIA_API_RE.test(text)) return text;
  }
  const id = Number(mediaId);
  return Number.isInteger(id) && id > 0 ? `/api/media/${id}/raw` : "";
}

function mediaMimeOf(item) {
  return String(item?.mime || item?.mime_type || item?.content_type || item?.contentType || "")
    .split(";")[0].trim().toLowerCase();
}

function extensionForMedia(item) {
  const info = fileExtensionInfo(item);
  if (info?.ext && info.ext !== "FILE" && info.ext !== "AUDIO") return info.ext.toLowerCase();
  const mime = mediaMimeOf(item);
  if (mime && MIME_EXT[mime]) return MIME_EXT[mime];
  const kind = String(item?.kind || item?.mediaKind || "").toLowerCase();
  return KIND_EXT[kind] || "";
}

function appendExtension(label, ext) {
  if (!ext) return label;
  const current = fileExtension(label).toLowerCase();
  return current === ext ? label : `${label}.${ext}`;
}

function mediaDisplayName(item, mediaId) {
  const bases = [];
  for (const candidate of [item?.sourceUrl, item?.source_url, item?.filename, item?.url]) {
    const base = pathBaseName(candidate);
    if (base) bases.push(base);
  }
  const withExtension = bases.find((base) => fileExtension(base));
  if (withExtension) return withExtension;
  const ext = extensionForMedia(item);
  if (bases.length) return appendExtension(bases[0], ext);

  let caption = String(item?.caption ?? item?.title ?? "").trim().replace(/[\s.]+$/g, "");
  if (caption && /[\\/]/.test(caption)) caption = baseName(caption);
  if (!caption || RESERVED_MEDIA_NAME_RE.test(caption)) caption = `attachment-${mediaId ?? "media"}`;
  return appendExtension(caption, ext);
}

export function mediaSource(item = {}, unit = null) {
  const mediaId = mediaIdOf(item);
  const rawUrl = mediaRawUrlOf(item, mediaId);
  const sourcePath = originalMediaPath(item);
  const itemUrl = String(item?.url ?? "").trim();
  const mediaUrl = sourcePath || (itemUrl && !isMediaApiPath(itemUrl) ? itemUrl : "") || rawUrl || itemUrl;
  const name = mediaDisplayName(item, mediaId);
  return {
    kind: "media", mediaId, mediaUrl, rawUrl,
    name, title: name, caption: item?.caption || "", unit: unit?.uid || unit?.id || "",
    unitTitle: unit?.title || "", mediaKind: item?.kind || item?.mediaKind || "",
    mime: mediaMimeOf(item),
  };
}

// Attachments the Editor can render (others keep the inspector popover).
export function mediaPreviewable(item = {}) {
  const mediaId = mediaIdOf(item);
  const name = mediaDisplayName(item, mediaId);
  const rawUrl = mediaRawUrlOf(item, mediaId);
  const viewer = viewerFor({
    name,
    url: rawUrl || originalMediaPath(item) || item?.url || "",
    kind: item?.kind,
    mediaKind: item?.kind || item?.mediaKind,
    mime: mediaMimeOf(item),
    source: "media",
  });
  return !["link", "unsupported"].includes(viewer);
}
