// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Avatar image crop and downscale (Settings › Personal › Profile, extracted
// from profile.js so the profile module stays within its line budget).
import { t } from "./i18n.js";

export const AVATAR_SIZE = 256;
export const AVATAR_MAX_BYTES = 200 * 1024;
export const AVATAR_TYPES = ["image/png", "image/jpeg", "image/webp"];

function readAsDataUrl(blob) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ""));
    reader.onerror = () => reject(reader.error || new Error("read failed"));
    reader.readAsDataURL(blob);
  });
}

function canvasBlob(canvas, type, quality) {
  return new Promise((resolve) => canvas.toBlob(resolve, type, quality));
}

/** Square-crop and downscale an image file; resolves {blob, dataUrl}. */
export async function prepareAvatar(file) {
  const type = String(file?.type || "").toLowerCase();
  if (!type.startsWith("image/") || type.includes("svg")) {
    throw new Error(t("profile.avatar_type_error"));
  }
  const url = URL.createObjectURL(file);
  try {
    const img = await new Promise((resolve, reject) => {
      const el = new Image();
      el.onload = () => resolve(el);
      el.onerror = () => reject(new Error(t("profile.avatar_read_error")));
      el.src = url;
    });
    const side = Math.min(img.naturalWidth, img.naturalHeight);
    if (!side) throw new Error(t("profile.avatar_read_error"));
    const size = Math.min(AVATAR_SIZE, side);
    const canvas = document.createElement("canvas");
    canvas.width = size;
    canvas.height = size;
    const g = canvas.getContext("2d");
    g.imageSmoothingQuality = "high";
    g.drawImage(img, (img.naturalWidth - side) / 2, (img.naturalHeight - side) / 2, side, side,
      0, 0, size, size);
    let blob = null;
    for (const [format, quality] of [["image/webp", 0.9], ["image/webp", 0.75], ["image/jpeg", 0.85],
      ["image/jpeg", 0.7], ["image/jpeg", 0.5]]) {
      const candidate = await canvasBlob(canvas, format, quality);
      if (candidate && AVATAR_TYPES.includes(candidate.type) && candidate.size <= AVATAR_MAX_BYTES) {
        blob = candidate;
        break;
      }
    }
    if (!blob) throw new Error(t("profile.avatar_size_error"));
    return { blob, dataUrl: await readAsDataUrl(blob) };
  } finally {
    URL.revokeObjectURL(url);
  }
}
