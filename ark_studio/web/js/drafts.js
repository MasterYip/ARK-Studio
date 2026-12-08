// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Drafts: text typed into a reply, comment or review box stays when the box
// is rebuilt (a refresh, another page, a reload). Kept in localStorage per
// account, project and box; sent or older than two weeks, it is dropped.

const PREFIX = "ark.draft.";
const MAX_AGE = 14 * 24 * 3600 * 1000;
const MAX_ITEMS = 200;

// The open project and the signed-in account (app.js sets them once at
// start).  Drafts of one account never show up for another account that
// signs in or is switched to on the same browser.
let currentProject = () => "";
let currentOwner = () => "";
export function draftProjectFrom(fn) { currentProject = fn; }
export function draftOwnerFrom(fn) { currentOwner = fn; }

function storageKey(key, project) {
  const owner = String(currentOwner() || "");
  return `${PREFIX}${owner ? `@${encodeURIComponent(owner)}/` : ""}${project || currentProject() || "-"}:${key}`;
}

function read(full) {
  try {
    const entry = JSON.parse(localStorage.getItem(full) || "null");
    if (!entry || typeof entry.text !== "string") return "";
    if (Date.now() - (entry.at || 0) > MAX_AGE) { localStorage.removeItem(full); return ""; }
    return entry.text;
  } catch { return ""; }
}

function write(full, text) {
  try {
    if (!text.trim()) { localStorage.removeItem(full); return; }
    localStorage.setItem(full, JSON.stringify({ text, at: Date.now() }));
    prune();
  } catch { /* storage full or blocked: the box still works */ }
}

let pruned = 0;
function prune() {
  if (Date.now() - pruned < 60_000) return;
  pruned = Date.now();
  const items = [];
  for (let i = 0; i < localStorage.length; i += 1) {
    const k = localStorage.key(i);
    if (!k?.startsWith(PREFIX)) continue;
    let at = 0;
    try { at = JSON.parse(localStorage.getItem(k) || "{}").at || 0; } catch { /* unreadable: oldest */ }
    items.push([k, at]);
  }
  items.sort((a, b) => b[1] - a[1]);
  for (const [k, at] of items) {
    if (Date.now() - at > MAX_AGE) localStorage.removeItem(k);
  }
  for (const [k] of items.slice(MAX_ITEMS)) localStorage.removeItem(k);
}

/**
 * Keeps the text of `el` (textarea or input) under `key`: restores a saved
 * draft into an empty box and saves while typing. `project` defaults to the
 * open project. Returns the element.
 */
export function keepDraft(el, key, project = "") {
  if (!el || !key) return el;
  const full = storageKey(key, project);
  el.dataset.draftKey = full;
  if (!el.value) {
    const saved = read(full);
    if (saved) el.value = saved;
  }
  let timer = 0;
  el.addEventListener("input", () => {
    delete el.dataset.draftSent;
    clearTimeout(timer);
    timer = setTimeout(() => write(full, el.value), 250);
    el.dataset.draftTimer = String(timer);
  });
  // Leaving the page mid-typing still keeps the latest text.
  el.addEventListener("blur", () => {
    clearTimeout(timer);
    if (!el.dataset.draftSent) write(full, el.value);
  });
  return el;
}

/** The draft of `el` is sent: forget it. */
export function dropDraft(el) {
  clearTimeout(Number(el?.dataset?.draftTimer || 0));
  const full = el?.dataset?.draftKey;
  if (!full) return;
  try { localStorage.removeItem(full); } catch { /* blocked storage */ }
  // The page may have redrawn while the answer was on its way (a live
  // refresh after the comment): every box with this draft is emptied.
  const boxes = new Set([el]);
  if (typeof document !== "undefined") {
    for (const other of document.querySelectorAll("[data-draft-key]")) {
      if (other.dataset.draftKey === full) boxes.add(other);
    }
  }
  for (const box of boxes) {
    clearTimeout(Number(box.dataset.draftTimer || 0));
    box.dataset.draftSent = "1";
    box.value = "";
  }
}

/** The saved draft for `key` ("" when none); for boxes that open on demand. */
export function draftText(key, project = "") {
  return read(storageKey(key, project));
}
