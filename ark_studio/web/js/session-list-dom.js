// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Lightweight in-place DOM patchers for the Sessions list (selection highlight
// and unseen-dot sync) so switching sessions updates in frame 1 without
// tearing down and rebuilding the list DOM.

/** Patch `.unseen` and `.sw-unseen-dot` on one session row in-place. */
export function syncSessionRowUnseen(row, id, unseenMap, tr = (k) => k) {
  if (!row || !id) return;
  const unseen = unseenMap?.get?.(id) || "";
  row.classList.toggle("unseen", Boolean(unseen));
  const existing = row.querySelector(".sw-unseen-dot");
  if (!unseen) {
    existing?.remove();
    return;
  }
  const label = tr(`session.notice.unseen_${unseen}`);
  if (existing) {
    existing.className = `sw-unseen-dot ${unseen}`;
    existing.title = label;
    existing.setAttribute("aria-label", label);
  } else if (typeof document !== "undefined") {
    const top = row.querySelector(".sw-session-top");
    const timeEl = top?.querySelector(".sw-session-time") || null;
    const dot = document.createElement("span");
    dot.className = `sw-unseen-dot ${unseen}`;
    dot.title = label;
    dot.setAttribute("aria-label", label);
    top?.insertBefore(dot, timeEl);
  }
}

/** Patch `.unseen` badges across every mounted session row without layout jump. */
export function syncSessionListNotices(listBody, unseenMap, tr = (k) => k) {
  if (!listBody) return;
  for (const row of listBody.querySelectorAll("[data-session-row]")) {
    syncSessionRowUnseen(row, row.dataset.sessionRow, unseenMap, tr);
  }
}

/**
 * Toggle `.on` and `aria-current="true"` in-place across mounted session and
 * external-agent rows. Returns true if the newly selected row is already in
 * the DOM (false when a folded child family needs a full `paintList`).
 */
export function syncSessionListSelection(listBody, { selectedId = "", selectedExternal = "", unseenMap = null, tr = (k) => k } = {}) {
  if (!listBody) return false;
  const rows = listBody.querySelectorAll("[data-session-row], [data-ext-row]");
  if (!rows.length) return false;
  let matched = false;
  for (const row of rows) {
    const isExt = Boolean(row.dataset.extRow);
    const on = isExt
      ? Boolean(selectedExternal) && row.dataset.extRow === selectedExternal
      : !selectedExternal && row.dataset.sessionRow === selectedId;
    row.classList.toggle("on", on);
    if (on) {
      row.setAttribute("aria-current", "true");
      matched = true;
      if (!isExt && unseenMap) syncSessionRowUnseen(row, row.dataset.sessionRow, unseenMap, tr);
    } else {
      row.removeAttribute("aria-current");
    }
  }
  return matched;
}

/** Defer heavy post-switch work to the next paint frame (sync fallback in headless tests). */
export function scheduleNextFrame(fn) {
  if (typeof requestAnimationFrame === "function") requestAnimationFrame(fn);
  else fn();
}
