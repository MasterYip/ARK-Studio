// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Local persistence for 2D & 3D Force-directed graph node coordinates (Plan A).
// Stores compact rounded coordinate arrays per (dim, scopeKey) in localStorage
// with bounded LRU eviction so returning to a graph restores the exact settled
// layout without shaking existing nodes, while incremental new nodes settle
// near their neighbours and "Re-layout" clears the saved snapshot.

const PREFIX = "ark.forcePos.v1:";
const INDEX_KEY = `${PREFIX}__index`;
const MAX_ENTRIES = 24;
const MAX_COORD = 1e5;

function validCoord(v) {
  return Number.isFinite(v) && Math.abs(v) <= MAX_COORD;
}

function defaultStorage() {
  try {
    return typeof localStorage !== "undefined" ? localStorage : null;
  } catch {
    return null;
  }
}

function round1(v) {
  return Math.round(v * 10) / 10;
}

/** Stable per-node key (prefers UID so coordinates survive DB re-indexing). */
export function nodePositionKey(node) {
  if (!node) return "";
  if (node.uid) return String(node.uid);
  if (node.id != null) return String(node.id);
  return "";
}

/** Storage key for a (dim, scopeKey) pair, or "" when disabled. */
export function forceLayoutKey(dim, scopeKey) {
  const cleanDim = dim === "3d" ? "3d" : dim === "2d" ? "2d" : "";
  const cleanScope = String(scopeKey || "").trim();
  if (!cleanDim || !cleanScope) return "";
  return `${PREFIX}${cleanDim}:${cleanScope}`;
}

function readIndex(storage) {
  try {
    const raw = storage.getItem(INDEX_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed)
      ? parsed.filter((e) => e && typeof e.k === "string" && Number.isFinite(e.t))
      : [];
  } catch {
    return [];
  }
}

function writeIndex(storage, entries) {
  try {
    storage.setItem(INDEX_KEY, JSON.stringify(entries));
  } catch { /* ignore quota on index */ }
}

/**
 * Loads saved Force coordinates for `(dim, scopeKey)`.
 * Returns `Map<nodeKey, { x, y, z? }>` (empty if none or corrupted).
 */
export function loadForcePositions(dim, scopeKey, storage = defaultStorage()) {
  const out = new Map();
  const key = forceLayoutKey(dim, scopeKey);
  if (!key || !storage) return out;
  try {
    const raw = storage.getItem(key);
    if (!raw) return out;
    const parsed = JSON.parse(raw);
    const map = parsed?.p && typeof parsed.p === "object" ? parsed.p : null;
    if (!map) return out;
    const is3d = dim === "3d";
    for (const [nk, coords] of Object.entries(map)) {
      if (!Array.isArray(coords)) continue;
      const [x, y, z] = coords;
      if (!validCoord(x) || !validCoord(y)) continue;
      if (is3d) {
        if (!validCoord(z)) continue;
        out.set(nk, { x, y, z });
      } else {
        out.set(nk, { x, y });
      }
    }
  } catch {
    return new Map();
  }
  return out;
}

/**
 * Saves Force coordinates for `(dim, scopeKey)` with LRU eviction.
 * `entries` is an iterable of `[nodeKey, { x, y, z? }]`.
 */
export function saveForcePositions(dim, scopeKey, entries, storage = defaultStorage(), { maxEntries = MAX_ENTRIES, now = Date.now() } = {}) {
  const key = forceLayoutKey(dim, scopeKey);
  if (!key || !storage || !entries) return false;
  const is3d = dim === "3d";
  const packed = {};
  let count = 0;
  for (const [nk, pos] of entries) {
    if (!nk || !pos) continue;
    const { x, y, z } = pos;
    if (!validCoord(x) || !validCoord(y)) continue;
    if (is3d) {
      if (!validCoord(z)) continue;
      packed[nk] = [round1(x), round1(y), round1(z)];
    } else {
      packed[nk] = [round1(x), round1(y)];
    }
    count += 1;
  }
  if (!count) return false;
  const payload = JSON.stringify({ v: 1, t: now, p: packed });

  const index = readIndex(storage).filter((e) => e.k !== key);
  index.push({ k: key, t: now });
  while (index.length > maxEntries) {
    const oldest = index.shift();
    if (oldest?.k) {
      try { storage.removeItem(oldest.k); } catch { /* ignore */ }
    }
  }

  for (let attempt = 0; attempt < 3; attempt += 1) {
    try {
      storage.setItem(key, payload);
      writeIndex(storage, index);
      return true;
    } catch {
      // Quota exceeded: evict oldest cached graphs and retry.
      if (index.length <= 1) return false;
      const evict = index.shift();
      if (evict?.k) {
        try { storage.removeItem(evict.k); } catch { /* ignore */ }
      }
    }
  }
  return false;
}

/** Clears saved Force coordinates for `(dim, scopeKey)` (used on explicit Re-layout). */
export function clearForcePositions(dim, scopeKey, storage = defaultStorage()) {
  const key = forceLayoutKey(dim, scopeKey);
  if (!key || !storage) return;
  try {
    storage.removeItem(key);
    const index = readIndex(storage).filter((e) => e.k !== key);
    writeIndex(storage, index);
  } catch { /* ignore */ }
}
