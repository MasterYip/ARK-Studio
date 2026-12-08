// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure parts of image-paste.js (D-0062): the Markdown a pasted image
// becomes, the placeholder shown while it uploads, and the split of a text
// into words and images for the plain-text message bubbles.

/** Upload limits of POST /api/media/upload and /api/media/project/upload. */
export const MAX_UPLOAD_BYTES = 12 * 1024 * 1024;
export const UPLOAD_TYPES = /^image\/(png|jpe?g|gif|webp|svg\+xml)$/i;

const EXT = { "image/png": "png", "image/jpeg": "jpg", "image/jpg": "jpg", "image/gif": "gif", "image/webp": "webp", "image/svg+xml": "svg" };

/** A file name the server accepts (it checks the extension). */
export function uploadName(name, type) {
  const base = String(name || "").split(/[\\/]/).pop().trim();
  const ext = EXT[String(type || "").toLowerCase()] || "png";
  if (/\.(png|jpe?g|gif|webp|svg)$/i.test(base)) return base;
  const stem = base.replace(/\.[^.]*$/, "") || "image";
  return `${stem}.${ext}`;
}

/** Alt text for Markdown: one line, no brackets. */
export function altText(name) {
  return String(name || "").replace(/[[\]()\r\n]+/g, " ").replace(/\s+/g, " ").trim().slice(0, 120) || "image";
}

export function imageMarkdown(name, ref) {
  return `![${altText(name)}](${ref})`;
}

/** The reference an upload result gets: media:N for a unit, the raw URL for project media. */
export function uploadRef(result, unit) {
  const id = Number(result?.id);
  if (!Number.isFinite(id) || id <= 0) return "";
  if (unit) return `media:${id}`;
  return result?.raw_url || `/api/media/project/${id}/raw`;
}

/** The text shown while an image uploads (unique per upload). */
export function placeholderMarkdown(label, key) {
  return `![${altText(label)}](#upload-${key})`;
}

/** text with the placeholder of `key` replaced (removed when replacement is ""). */
export function replacePlaceholder(text, key, replacement) {
  const source = String(text || "");
  const re = new RegExp(`!\\[[^\\]\\n]*\\]\\(#upload-${String(key).replace(/[^\w-]/g, "")}\\)`);
  return source.replace(re, replacement);
}

/** Whether text still holds an upload placeholder. */
export function hasPlaceholder(text) {
  return /!\[[^\]\n]*\]\(#upload-[\w-]+\)/.test(String(text || ""));
}

/** Text with spacing around an inserted block: the image on its own line. */
export function spaced(before, insert, after) {
  const lead = before && !/\n$/.test(before) ? "\n" : "";
  const tail = after && !/^\n/.test(after) ? "\n" : "";
  return `${lead}${insert}${tail}`;
}

const IMAGE_RE = /!\[([^\]\n]*)\]\(\s*(media:\d+|\/api\/(?:agent\/v1\/)?media\/(?:project\/)?\d+\/raw)\s*\)/g;

/** The browser URL of a media reference (null when it is not one). */
export function mediaHref(ref) {
  const value = String(ref || "").trim();
  let m = /^media:(\d+)$/.exec(value);
  if (m) return `/api/media/${m[1]}/raw`;
  m = /^\/api\/(?:agent\/v1\/)?media\/(project\/)?(\d+)\/raw$/.exec(value);
  if (m) return `/api/media/${m[1] || ""}${m[2]}/raw`;
  return null;
}

/**
 * The parts of a plain message: [{ text }] and [{ image: { alt, href } }]
 * for the ARK images it embeds, in order.
 */
export function splitImages(text) {
  const source = String(text || "");
  const parts = [];
  let last = 0;
  for (const match of source.matchAll(IMAGE_RE)) {
    const href = mediaHref(match[2]);
    if (!href) continue;
    if (match.index > last) parts.push({ text: source.slice(last, match.index) });
    parts.push({ image: { alt: match[1], href } });
    last = match.index + match[0].length;
  }
  if (last < source.length) parts.push({ text: source.slice(last) });
  return parts;
}
