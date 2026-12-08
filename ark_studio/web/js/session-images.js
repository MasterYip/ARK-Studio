// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Images and files in a session composer (Sessions page and sidebar): paste,
// drop or pick multiple images or files; thumbnails/chips with a remove button
// before sending. Images are sent as {kind: "image_data"} and other files as
// {kind: "file_data"}; the server saves them under uploads/ in the session
// workspace and passes their paths to the agent.

import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { acceptAttachment, MAX_IMAGE_BYTES, MAX_IMAGES } from "./session-sidebar-model.js";
import { attachImageContextMenu } from "./image-copy.js";

let nextId = 1;
const IMAGE_PATH_RE = /\.(png|jpe?g|gif|webp|bmp|svg)(?:[?#]|$)/i;

function readDataUrl(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ""));
    reader.onerror = () => reject(reader.error || new Error("read failed"));
    reader.readAsDataURL(file);
  });
}

function fmtSize(bytes) {
  const n = Number(bytes) || 0;
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  if (n >= 1024) return `${Math.round(n / 1024)} KB`;
  return `${n} B`;
}

/** Read image/file attachments; returns { images, errors } (errors are toast messages). */
export async function readImages(files, current = 0) {
  const images = [];
  const errors = [];
  for (const file of [...(files || [])]) {
    const check = acceptAttachment(file, current + images.length);
    if (!check.ok) {
      if (check.reason === "size") errors.push(t("session.images.too_large", { name: file.name || "", mb: MAX_IMAGE_BYTES >> 20 }));
      else if (check.reason === "count") errors.push(t("session.images.too_many", { n: MAX_IMAGES }));
      else if (file.type || file.name) errors.push(t("session.images.not_image", { name: file.name || file.type }));
      continue;
    }
    try {
      images.push({
        id: `att${nextId++}`,
        name: check.name,
        size: file.size,
        isImage: Boolean(check.isImage),
        data: await readDataUrl(file),
        url: check.isImage ? URL.createObjectURL(file) : "",
      });
    } catch (err) {
      errors.push(err.message);
    }
  }
  return { images, errors };
}

export function releaseImages(images = []) {
  for (const image of images) if (image.url) URL.revokeObjectURL(image.url);
}

/** Thumbnails and file chips waiting in a composer. */
export function imageTray(images, onRemove) {
  if (!images?.length) return null;
  return h("div", { class: "sw-img-tray" }, images.map((item) => {
    const rmBtn = h("button", {
      class: "sw-img-x", type: "button", title: t("action.remove"), "aria-label": t("session.images.remove", { name: item.name }),
      onclick: () => onRemove(item),
    }, icon("x", "sm"));
    if (item.isImage !== false && item.url) {
      return h("span", { class: "sw-img-thumb", title: `${item.name} (${fmtSize(item.size)})` },
        h("img", { src: item.url, alt: item.name, loading: "lazy" }),
        rmBtn);
    }
    return h("span", { class: "sw-file-chip", title: `${item.name} (${fmtSize(item.size)})` },
      icon("file", "sm"),
      h("span", { class: "sw-file-chip-name" }, item.name),
      h("span", { class: "sw-file-chip-size" }, fmtSize(item.size)),
      rmBtn);
  }));
}

/** Files/images from a paste or drop event (null when it carries none). */
export function eventImageFiles(event) {
  const items = event.clipboardData?.items || event.dataTransfer?.items;
  const files = [];
  if (items) {
    for (const item of items) if (item.kind === "file") files.push(item.getAsFile());
  } else {
    for (const file of event.dataTransfer?.files || []) files.push(file);
  }
  return files.filter(Boolean).length ? files.filter(Boolean) : null;
}

/** A hidden multi-file picker for images & files; returns { input, open }. */
export function imagePicker(onFiles) {
  const input = h("input", { type: "file", multiple: true, hidden: true });
  input.addEventListener("change", () => { onFiles([...input.files]); input.value = ""; });
  return { input, open: () => input.click() };
}

/** Paste and drop of images/files on `target` call onFiles(files). */
export function bindImageInput(target, onFiles) {
  target.addEventListener("paste", (event) => {
    const files = eventImageFiles(event);
    if (!files) return;
    event.preventDefault();
    onFiles(files);
  });
  target.addEventListener("dragover", (event) => {
    if ([...(event.dataTransfer?.items || [])].some((item) => item.kind === "file")) {
      event.preventDefault();
      target.classList.add("sw-drop");
    }
  });
  target.addEventListener("dragleave", () => target.classList.remove("sw-drop"));
  target.addEventListener("drop", (event) => {
    target.classList.remove("sw-drop");
    const files = eventImageFiles(event);
    if (!files) return;
    event.preventDefault();
    onFiles(files);
  });
}

/** Thumbnails and file chips sent with a user turn (workspace paths). */
export function turnImages(paths, urlFor, onOpen) {
  if (!paths?.length) return null;
  const wrap = h("div", { class: "sw-turn-images" });
  for (const path of paths) {
    const src = urlFor(path);
    const name = path.split("/").pop();
    if (IMAGE_PATH_RE.test(name)) {
      const button = h("button", {
        class: "sw-turn-image", type: "button", title: path, onclick: () => onOpen(src, path),
      }, h("img", { src, alt: name, loading: "lazy", decoding: "async" }));
      attachImageContextMenu(button, () => ({ src, kind: "image", caption: name }));
      wrap.appendChild(button);
    } else {
      wrap.appendChild(h("a", {
        class: "sw-turn-file-chip", href: src, target: "_blank", rel: "noopener", title: path,
      }, icon("file", "sm"), h("span", null, name)));
    }
  }
  return wrap;
}

export function clearTray(host) {
  clear(host);
}
