// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Images in text boxes (D-0062): paste or drop an image into a comment,
// reply, review note or message box and it uploads (large ones are offered
// a JPEG re-encode, unit-edit.js compressImage) and becomes a Markdown image
// at the cursor: `![name](media:N)` when the box belongs to a unit (the
// image is attached to it), `![name](/api/media/project/N/raw)` otherwise
// (an image of the project, server projectmedia.go).  A short placeholder
// stands in while it uploads.  The text changes through an input event, so
// drafts (drafts.js keepDraft) keep it.  Agents get the image as an
// attachment of the comment or message (GET /api/agent/v1/updates).

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { api, authenticatedUrl, projectRequest } from "./api.js";
import { toast } from "./components.js";
import { compressImage, fileToBase64 } from "./unit-edit.js";
import {
  MAX_UPLOAD_BYTES, UPLOAD_TYPES, imageMarkdown, placeholderMarkdown, replacePlaceholder, spaced, splitImages, uploadName, uploadRef,
} from "./image-paste-model.js";

let nextKey = 1;
const value = (v) => (typeof v === "function" ? v() : v) || "";

/** Image files of a paste or drop event ([] when it carries none). */
function imageFiles(event) {
  const items = event.clipboardData?.items || event.dataTransfer?.items;
  const files = [];
  if (items) {
    for (const item of items) if (item.kind === "file" && /^image\//.test(item.type)) files.push(item.getAsFile());
  } else for (const file of event.dataTransfer?.files || []) if (/^image\//.test(file.type)) files.push(file);
  return files.filter(Boolean);
}

function insertAt(area, text) {
  const start = area.selectionStart ?? area.value.length;
  const end = area.selectionEnd ?? start;
  const block = spaced(area.value.slice(0, start), text, area.value.slice(end));
  area.setRangeText(block, start, end, "end");
  area.dispatchEvent(new Event("input", { bubbles: true }));
}

function swap(area, key, replacement) {
  const before = area.value;
  const after = replacePlaceholder(before, key, replacement);
  if (after === before) return false;
  const caret = area.selectionStart ?? after.length;
  area.value = after;
  const moved = Math.max(0, caret + after.length - before.length);
  try { area.setSelectionRange(moved, moved); } catch { /* not focused */ }
  area.dispatchEvent(new Event("input", { bubbles: true }));
  return true;
}

/** Upload one image; returns the reference for the text. */
export async function uploadPastedImage(file, { unit = "", project = "" } = {}) {
  const prepared = await compressImage(file);
  if (!prepared) return "";
  if (prepared.size > MAX_UPLOAD_BYTES) throw new Error(t("image_paste.too_large", { mb: MAX_UPLOAD_BYTES >> 20 }));
  const filename = uploadName(prepared.name || file.name, prepared.type || file.type);
  const body = { filename, mime: prepared.type || "image/png", data: await fileToBase64(prepared), caption: file.name || filename };
  if (unit) body.unit = unit;
  const path = unit ? "/api/media/upload" : "/api/media/project/upload";
  const result = project
    ? await projectRequest(project, path, { method: "POST", body })
    : await (unit ? api.uploadMedia(body) : api.uploadProjectMedia(body));
  return uploadRef(result, unit);
}

/**
 * Paste and drop of images into `area` (a textarea).  `unit` and `project`
 * may be values or functions (read at paste time): the unit the image is
 * attached to ("" = the project), the project id ("" = the tab's).
 * Returns a function that removes the listeners.
 */
export function attachImagePaste(area, { unit = "", project = "" } = {}) {
  if (!area) return () => {};
  area.dataset.imagePaste = "";
  const handle = (files) => {
    for (const file of files) {
      if (!UPLOAD_TYPES.test(file.type || "")) {
        toast(t("image_paste.not_image", { name: file.name || file.type || "" }), "err");
        continue;
      }
      const key = `${Date.now().toString(36)}${nextKey++}`;
      const name = file.name || t("image_paste.pasted");
      insertAt(area, placeholderMarkdown(t("image_paste.uploading", { name }), key));
      uploadPastedImage(file, { unit: value(unit), project: value(project) })
        .then((ref) => { swap(area, key, ref ? imageMarkdown(name, ref) : ""); })
        .catch((err) => {
          swap(area, key, "");
          toast(t("image_paste.failed", { message: err.message || "" }), "err");
        });
    }
  };
  const onPaste = (event) => {
    const files = imageFiles(event);
    if (!files.length) return;
    event.preventDefault();
    handle(files);
  };
  const onDragOver = (event) => {
    if ([...(event.dataTransfer?.items || [])].some((item) => item.kind === "file")) {
      event.preventDefault();
      area.classList.add("image-drop");
    }
  };
  const onDragLeave = () => area.classList.remove("image-drop");
  const onDrop = (event) => {
    area.classList.remove("image-drop");
    const files = imageFiles(event);
    if (!files.length) return;
    event.preventDefault();
    area.focus();
    handle(files);
  };
  area.addEventListener("paste", onPaste);
  area.addEventListener("dragover", onDragOver);
  area.addEventListener("dragleave", onDragLeave);
  area.addEventListener("drop", onDrop);
  return () => {
    area.removeEventListener("paste", onPaste);
    area.removeEventListener("dragover", onDragOver);
    area.removeEventListener("dragleave", onDragLeave);
    area.removeEventListener("drop", onDrop);
  };
}

/**
 * A plain message with its ARK images shown: text parts go through
 * `renderText` (default: as is), images become thumbnails that open the
 * full image.
 */
export function textWithImages(text, renderText = (s) => [s], opts = {}) {
  if (renderText && typeof renderText === "object") { opts = renderText; renderText = (s) => [s]; }
  const project = opts?.project || "";
  const out = [];
  for (const part of splitImages(text)) {
    if (part.image) {
      const src = authenticatedUrl(part.image.href, project ? { project } : undefined);
      out.push(h("a", {
        class: "msg-image", href: src, target: "_blank", rel: "noopener", title: part.image.alt,
        dataset: project ? { project } : undefined,
      },
      h("img", { class: "rich-img", src, alt: part.image.alt, loading: "lazy", decoding: "async" })));
    } else out.push(...renderText(part.text));
  }
  return out;
}
