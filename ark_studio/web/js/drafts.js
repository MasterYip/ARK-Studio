// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Drafts: text typed into a reply, comment or review box stays when the box
// is rebuilt (a refresh, another page, a reload). Kept in localStorage per
// account, project and box; sent or older than two weeks, it is dropped.

const PREFIX = "ark.draft.";
const MAX_AGE = 14 * 24 * 3600 * 1000;
const MAX_ITEMS = 200;

const liveDrafts = new Map();
const pendingWrites = new Map();
const keyMeta = new Map();
const listeners = new Set();
const boundElements = new WeakSet();
let storageBound = false;
let visibilityBound = false;

// The open project and the signed-in account (app.js sets them once at
// start).  Drafts of one account never show up for another account that
// signs in or is switched to on the same browser.
let currentProject = () => "";
let currentOwner = () => "";
export function draftProjectFrom(fn) { currentProject = fn; }
export function draftOwnerFrom(fn) { currentOwner = fn; }

function ownerPrefix() {
  const owner = String(currentOwner() || "");
  return owner ? `@${encodeURIComponent(owner)}/` : "";
}

function storageKey(key, project) {
  return `${PREFIX}${ownerPrefix()}${project || currentProject() || "-"}:${key}`;
}

function parseStorageKey(full) {
  if (!full?.startsWith(PREFIX)) return null;
  let rest = full.slice(PREFIX.length);
  const expected = ownerPrefix();
  if (expected) {
    if (!rest.startsWith(expected)) return null;
    rest = rest.slice(expected.length);
  } else if (rest.startsWith("@")) {
    return null;
  }
  const colon = rest.indexOf(":");
  if (colon < 0) return null;
  const proj = rest.slice(0, colon);
  return { project: proj === "-" ? "" : proj, key: rest.slice(colon + 1) };
}

function readRawEntry(raw) {
  try {
    const entry = JSON.parse(raw || "null");
    if (!entry || typeof entry.text !== "string") return { text: "", expired: false };
    if (Date.now() - (entry.at || 0) > MAX_AGE) return { text: "", expired: true };
    return { text: entry.text, expired: false };
  } catch { return { text: "", expired: false }; }
}

function read(full) {
  try {
    const { text, expired } = readRawEntry(localStorage.getItem(full));
    if (expired) localStorage.removeItem(full);
    return text;
  } catch { return ""; }
}

function write(full, text) {
  try {
    if (!text.trim()) { localStorage.removeItem(full); return; }
    localStorage.setItem(full, JSON.stringify({ text, at: Date.now() }));
    prune();
  } catch { /* storage full or blocked: the box still works */ }
}

function notify(payload) {
  for (const fn of [...listeners]) {
    try { fn(payload); } catch { /* isolate listener errors */ }
  }
}

function syncBoxes(full, text, source = null) {
  if (typeof document === "undefined" || typeof document.querySelectorAll !== "function") return;
  for (const other of document.querySelectorAll("[data-draft-key]")) {
    if (other === source || other.dataset?.draftKey !== full) continue;
    if (other.value !== text) other.value = text;
    if (text.trim()) delete other.dataset.draftSent;
  }
}

function clearPending(full) {
  const pending = pendingWrites.get(full);
  if (pending) {
    clearTimeout(pending.timer);
    pendingWrites.delete(full);
  }
}

function scheduleWrite(full, key, project, text) {
  clearPending(full);
  if (!text.trim()) {
    liveDrafts.delete(full);
    write(full, "");
    return 0;
  }
  liveDrafts.set(full, text);
  const timer = setTimeout(() => {
    pendingWrites.delete(full);
    write(full, text);
  }, 250);
  pendingWrites.set(full, { timer, key, project, text });
  return timer;
}

function flushAllPending() {
  for (const [full, pending] of [...pendingWrites.entries()]) {
    clearTimeout(pending.timer);
    pendingWrites.delete(full);
    write(full, pending.text);
  }
}

function ensureStorageSync() {
  if (!storageBound && typeof window !== "undefined" && typeof window.addEventListener === "function") {
    storageBound = true;
    window.addEventListener("storage", (event) => {
      const full = event?.key;
      if (!full?.startsWith(PREFIX)) return;
      const meta = keyMeta.get(full) || parseStorageKey(full);
      if (!meta) return;
      const next = event.newValue ? readRawEntry(event.newValue).text : "";
      clearPending(full);
      if (next.trim()) liveDrafts.set(full, next);
      else liveDrafts.delete(full);
      syncBoxes(full, next, null);
      notify({ key: meta.key, project: meta.project, storageKey: full, text: next, source: null });
    });
    window.addEventListener("pagehide", flushAllPending);
  }
  if (!visibilityBound && typeof document !== "undefined" && typeof document.addEventListener === "function") {
    visibilityBound = true;
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "hidden") flushAllPending();
    });
  }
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

/** Flush any debounced write for an element or draft key immediately. */
export function flushDraft(elOrKey, project = "") {
  if (!elOrKey) return;
  if (typeof elOrKey === "object") {
    const full = elOrKey.dataset?.draftKey;
    if (!full) return;
    clearPending(full);
    if (elOrKey.dataset?.draftSent) return;
    const text = String(elOrKey.value ?? "");
    if (text.trim()) liveDrafts.set(full, text);
    else liveDrafts.delete(full);
    write(full, text);
    return;
  }
  const full = storageKey(elOrKey, project);
  const pending = pendingWrites.get(full);
  if (pending) {
    clearTimeout(pending.timer);
    pendingWrites.delete(full);
    write(full, pending.text);
  }
}

/** Subscribe to live draft updates across mounted surfaces and tabs. */
export function subscribeDraft(fn) {
  if (typeof fn !== "function") return () => {};
  ensureStorageSync();
  listeners.add(fn);
  return () => listeners.delete(fn);
}

/** Set a draft programmatically and broadcast immediately to matching boxes. */
export function setDraft(key, text, { project = "", source = null, immediate = false } = {}) {
  if (!key) return;
  ensureStorageSync();
  const effectiveProject = project || currentProject() || "";
  const full = storageKey(key, project);
  const next = String(text ?? "");
  keyMeta.set(full, { key, project: effectiveProject });
  if (immediate || !next.trim()) {
    clearPending(full);
    if (next.trim()) liveDrafts.set(full, next);
    else liveDrafts.delete(full);
    write(full, next);
  } else {
    scheduleWrite(full, key, effectiveProject, next);
  }
  syncBoxes(full, next, source);
  notify({ key, project: effectiveProject, storageKey: full, text: next, source });
}

/**
 * Keeps the text of `el` (textarea or input) under `key`: restores a saved
 * draft into an empty box and saves/syncs while typing. Safe to re-bind on a
 * reused element when switching keys (attaches listeners only once).
 */
export function keepDraft(el, key, project = "") {
  if (!el || !key) return el;
  ensureStorageSync();
  const prevFull = el.dataset?.draftKey || "";
  const effectiveProject = project || currentProject() || "";
  const full = storageKey(key, project);
  el.dataset.draftKey = full;
  el.dataset.draftRawKey = key;
  el.dataset.draftProject = project || "";
  keyMeta.set(full, { key, project: effectiveProject });
  if (prevFull && prevFull !== full) delete el.dataset.draftSent;
  if (!el.value) {
    const saved = liveDrafts.has(full) ? liveDrafts.get(full) : read(full);
    if (saved) el.value = saved;
  }
  if (!boundElements.has(el)) {
    boundElements.add(el);
    el.addEventListener("input", () => {
      const curFull = el.dataset?.draftKey;
      const curKey = el.dataset?.draftRawKey;
      const curProj = el.dataset?.draftProject || "";
      if (!curFull || !curKey) return;
      delete el.dataset.draftSent;
      const next = String(el.value ?? "");
      const effProj = curProj || currentProject() || "";
      keyMeta.set(curFull, { key: curKey, project: effProj });
      const timer = scheduleWrite(curFull, curKey, effProj, next);
      el.dataset.draftTimer = String(timer || 0);
      syncBoxes(curFull, next, el);
      notify({ key: curKey, project: effProj, storageKey: curFull, text: next, source: el });
    });
    // Leaving the box mid-typing still keeps the latest text.
    el.addEventListener("blur", () => { flushDraft(el); });
  }
  return el;
}

/** The draft of `el` is sent: forget it. */
export function dropDraft(el) {
  clearTimeout(Number(el?.dataset?.draftTimer || 0));
  const full = el?.dataset?.draftKey;
  if (!full) return;
  clearPending(full);
  liveDrafts.delete(full);
  try { localStorage.removeItem(full); } catch { /* blocked storage */ }
  // The page may have redrawn while the answer was on its way (a live
  // refresh after the comment): every box with this draft is emptied.
  const boxes = new Set([el]);
  if (typeof document !== "undefined" && typeof document.querySelectorAll === "function") {
    for (const other of document.querySelectorAll("[data-draft-key]")) {
      if (other.dataset.draftKey === full) boxes.add(other);
    }
  }
  for (const box of boxes) {
    clearTimeout(Number(box.dataset.draftTimer || 0));
    box.dataset.draftSent = "1";
    box.value = "";
  }
  const meta = keyMeta.get(full) || parseStorageKey(full);
  if (meta) notify({ key: meta.key, project: meta.project, storageKey: full, text: "", source: el });
}

/** The saved draft for `key` ("" when none); for boxes that open on demand. */
export function draftText(key, project = "") {
  const full = storageKey(key, project);
  return liveDrafts.has(full) ? liveDrafts.get(full) : read(full);
}
