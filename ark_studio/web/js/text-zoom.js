// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Ctrl+wheel (trackpad pinch) over the editor and Markdown displays changes
// their text size; Ctrl+0 there, or Reset in the small indicator, brings it
// back to 100 %.  Elsewhere Ctrl+wheel stays the page zoom (the browser's,
// or the desktop app's shell).  Rules: text-zoom-model.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { getShortcuts, matchChord } from "./shortcuts.js";
import {
  TEXT_ZOOM_KEY, TEXT_ZOOM_TARGETS, clampTextZoom, isResetKey, isTextZoomWheel, nextTextZoom, readTextZoom, wheelPixels, writeTextZoom,
} from "./text-zoom-model.js";

const MAC = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || "");
let zoom = 1;
let pointer = null;
let pill = null;
let hideTimer = 0;
let saveTimer = 0;
// The previous key started a two-key shortcut (Ctrl+K Ctrl+0 folds all in
// the Editor): its second key is not a reset.
let afterPrefix = false;

function apply(value) {
  zoom = value;
  document.documentElement.style.setProperty("--text-zoom", String(value));
}

function save() {
  clearTimeout(saveTimer);
  saveTimer = 0;
  apply(writeTextZoom(localStorage, zoom));
}

function textArea(el) {
  return el instanceof Element ? el.closest(TEXT_ZOOM_TARGETS) : null;
}

function percent() { return Math.round(clampTextZoom(zoom) * 100); }

function showPill(x, y) {
  if (!pill) {
    const label = h("span", { class: "text-zoom-label" });
    const reset = h("button", { type: "button", class: "text-zoom-reset" }, t("textzoom.reset"));
    reset.addEventListener("click", () => { apply(1); save(); showPill(); });
    pill = h("div", { class: "text-zoom-pill", role: "status" }, label, reset);
    pill.addEventListener("pointerenter", () => clearTimeout(hideTimer));
    pill.addEventListener("pointerleave", () => scheduleHide());
    document.body.appendChild(pill);
  }
  pill.querySelector(".text-zoom-label").textContent = t("textzoom.label", { n: percent() });
  pill.querySelector(".text-zoom-reset").hidden = percent() === 100;
  if (Number.isFinite(x) && Number.isFinite(y)) {
    const left = Math.max(8, Math.min(window.innerWidth - 170, x + 14));
    const top = Math.max(8, Math.min(window.innerHeight - 44, y + 14));
    pill.style.left = `${left}px`;
    pill.style.top = `${top}px`;
  }
  pill.classList.add("on");
  scheduleHide();
}

function scheduleHide() {
  clearTimeout(hideTimer);
  hideTimer = setTimeout(() => pill?.classList.remove("on"), 1800);
}

function onWheel(event) {
  if (!isTextZoomWheel(event) || !textArea(event.target)) return;
  event.preventDefault();
  apply(nextTextZoom(zoom, wheelPixels(event, window.innerHeight)));
  showPill(event.clientX, event.clientY);
  clearTimeout(saveTimer);
  saveTimer = setTimeout(save, 400);
}

function onKeyDown(event) {
  if (["Control", "Shift", "Alt", "Meta"].includes(event.key)) return; // i18n-ignore: key names
  const chordKey = afterPrefix;
  afterPrefix = matchChord(event, getShortcuts(), "").type === "prefix";
  if (chordKey || event.defaultPrevented || !isResetKey(event, MAC) || percent() === 100) return;
  const hovered = pointer ? document.elementFromPoint(pointer.x, pointer.y) : null;
  if (!textArea(hovered) && !textArea(document.activeElement)) return;
  // Text size back to 100 %; the page zoom stays as it is.
  event.preventDefault();
  apply(1);
  save();
  showPill(pointer?.x, pointer?.y);
}

export function installTextZoom() {
  if (typeof document === "undefined") return;
  apply(readTextZoom(localStorage));
  document.addEventListener("wheel", onWheel, { passive: false });
  document.addEventListener("keydown", onKeyDown);
  document.addEventListener("pointermove", (event) => { pointer = { x: event.clientX, y: event.clientY }; }, { passive: true });
  // Another tab changed it.
  window.addEventListener("storage", (event) => {
    if (event.key === null || event.key === TEXT_ZOOM_KEY) apply(readTextZoom(localStorage));
  });
}
