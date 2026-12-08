// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, dependency-free data model for APK-aligned custom bookmark folders
// (`marker:<folderName>`) and marker/bookmark filtering across Simple & Full modes.

export const MARKER_NS = "marker";
export const MARKER_PREFIX = `${MARKER_NS}:`;
export const CUSTOM_GROUP_ID = "custom";
export const CUSTOM_FOLDER_GLYPH = "📁";
export const CUSTOM_FOLDER_COLOR = "#6366f1";
export const MAX_FOLDER_NAME_LENGTH = 32;
export const BOOKMARK_FOLDERS_STORAGE_PREFIX = "ark.bookmarkFolders.v1:";

const mk = (id, glyph, color) => ({ id, glyph, color, label: "" });
export const DEFAULT_BOOKMARK_GROUPS = [
  { id: "star", name: "", exclusive: true, markers: [
    mk("star-yellow", "★", "#f59e0b"), mk("star-red", "★", "#ef4444"),
    mk("star-blue", "★", "#3b82f6"), mk("star-green", "★", "#22c55e")] },
  { id: "flag", name: "", exclusive: true, markers: [
    mk("flag-red", "⚑", "#ef4444"), mk("flag-orange", "⚑", "#f97316"),
    mk("flag-blue", "⚑", "#3b82f6"), mk("flag-green", "⚑", "#22c55e")] },
  { id: "priority", name: "", exclusive: true, markers: [
    mk("priority-1", "①", "#ef4444"), mk("priority-2", "②", "#f97316"), mk("priority-3", "③", "#3b82f6")] },
  { id: "progress", name: "", exclusive: true, markers: [
    mk("progress-0", "○", "#64748b"), mk("progress-25", "◔", "#0ea5e9"), mk("progress-50", "◑", "#0ea5e9"),
    mk("progress-75", "◕", "#0ea5e9"), mk("progress-100", "●", "#22c55e")] },
  { id: "symbol", name: "", exclusive: false, markers: [
    mk("check-green", "✓", "#22c55e"), mk("question", "?", "#38bdf8"), mk("priority", "!", "#fb923c")] },
];

/**
 * Returns a Set of all built-in marker IDs from `groups` (falling back to DEFAULT_BOOKMARK_GROUPS).
 */
export function builtinMarkerIdSet(groups = null) {
  const src = Array.isArray(groups) && groups.length ? groups : DEFAULT_BOOKMARK_GROUPS;
  const set = new Set();
  for (const group of src) {
    for (const marker of group?.markers || []) {
      const id = String(marker?.id || "").trim();
      if (id) set.add(id);
    }
  }
  return set;
}

/**
 * Maps markerId -> marker descriptor for quick lookups.
 */
export function builtinMarkerIndex(groups = null) {
  const src = Array.isArray(groups) && groups.length ? groups : DEFAULT_BOOKMARK_GROUPS;
  const map = new Map();
  for (const group of src) {
    for (const marker of group?.markers || []) {
      const id = String(marker?.id || "").trim();
      if (id) map.set(id, { ...marker, groupId: group.id, group });
    }
  }
  return map;
}

/**
 * Strips control characters and trims leading/trailing whitespace.
 */
export function sanitizeFolderName(raw) {
  return String(raw ?? "")
    .replace(/[\x00-\x1f\x7f]+/g, " ")
    .trim();
}

/**
 * Validates a custom bookmark folder name under the shared `marker:<name>` protocol
 * (matching APK NodeMarkers.java and server store/tags.go `tagRe`).
 * @returns {{ valid: boolean, name: string, error: "NONE"|"EMPTY"|"CONTAINS_COLON"|"CONTAINS_SPACE"|"TOO_LONG"|"CONFLICTS_BUILTIN" }}
 */
export function validateFolderName(raw, groups = null) {
  const clean = sanitizeFolderName(raw);
  if (!clean) return { valid: false, name: "", error: "EMPTY" };
  if (clean.includes(":")) return { valid: false, name: "", error: "CONTAINS_COLON" };
  if (/\s/.test(clean)) return { valid: false, name: "", error: "CONTAINS_SPACE" };
  if ([...clean].length > MAX_FOLDER_NAME_LENGTH) return { valid: false, name: "", error: "TOO_LONG" };
  const builtIns = builtinMarkerIdSet(groups);
  if (builtIns.has(clean) || builtIns.has(clean.toLowerCase())) {
    return { valid: false, name: "", error: "CONFLICTS_BUILTIN" };
  }
  return { valid: true, name: clean, error: "NONE" };
}

/**
 * Extracts ordered unique marker IDs (without `marker:` prefix) from a tag array.
 */
export function extractMarkerIds(tags) {
  const out = [];
  const seen = new Set();
  for (const raw of Array.isArray(tags) ? tags : []) {
    const tag = String(raw || "").trim();
    if (!tag.startsWith(MARKER_PREFIX) || tag.length <= MARKER_PREFIX.length) continue;
    const id = tag.slice(MARKER_PREFIX.length).trim();
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push(id);
  }
  return out;
}

/**
 * Returns true if `tags` contains at least one `marker:*` tag (custom folder or built-in marker).
 */
export function hasAnyBookmark(tags) {
  return extractMarkerIds(tags).length > 0;
}

/**
 * Resolves a single `marker:*` tag into either a configured built-in marker
 * (via `builtinLookup(tag)`) or a custom bookmark folder descriptor.
 */
export function resolveBookmarkDescriptor(tag, builtinLookup = null) {
  const raw = String(tag || "").trim();
  if (!raw.startsWith(MARKER_PREFIX) || raw.length <= MARKER_PREFIX.length) return null;
  const builtin = typeof builtinLookup === "function" ? builtinLookup(raw) : null;
  if (builtin) return { ...builtin, custom: false };
  const id = raw.slice(MARKER_PREFIX.length).trim();
  if (!id) return null;
  return {
    id,
    tag: raw,
    glyph: CUSTOM_FOLDER_GLYPH,
    color: CUSTOM_FOLDER_COLOR,
    label: id,
    custom: true,
    group: { id: CUSTOM_GROUP_ID, exclusive: false },
  };
}

/**
 * Returns all active markers and custom bookmark folders for a unit's tags.
 * Custom bookmark folders come first (multi-select), followed by built-in markers.
 */
export function activeBookmarksForTags(tags, { builtinMarkers = null, groups = null } = {}) {
  const customFolders = extractCustomFolders(tags, groups).map((name) => ({
    id: name,
    tag: `${MARKER_PREFIX}${name}`,
    glyph: CUSTOM_FOLDER_GLYPH,
    color: CUSTOM_FOLDER_COLOR,
    label: name,
    custom: true,
    group: { id: CUSTOM_GROUP_ID, exclusive: false },
  }));
  const builtins = Array.isArray(builtinMarkers) ? builtinMarkers : [];
  return [...customFolders, ...builtins];
}

/**
 * Extracts ordered unique custom bookmark folder names from `tags`.
 */
export function extractCustomFolders(tags, groups = null) {
  const builtIns = builtinMarkerIdSet(groups);
  return extractMarkerIds(tags).filter((id) => !builtIns.has(id));
}

/**
 * Returns true if `id` is a non-empty custom bookmark folder name (not a built-in marker ID).
 */
export function isCustomFolderId(id, groups = null) {
  const clean = String(id || "").trim();
  if (!clean) return false;
  return !builtinMarkerIdSet(groups).has(clean);
}

/**
 * Returns true if `tags` includes `marker:<folderName>`.
 */
export function hasCustomFolder(tags, folderName) {
  const clean = sanitizeFolderName(folderName);
  if (!clean || !Array.isArray(tags)) return false;
  const target = `${MARKER_PREFIX}${clean}`;
  return tags.includes(target);
}

/**
 * Builds a `{ add, remove }` tag change toggling custom folder `marker:<folderName>`
 * (non-exclusive: a unit may belong to multiple custom bookmark folders simultaneously).
 */
export function toggleCustomFolderChange(tags, folderName, groups = null) {
  const v = validateFolderName(folderName, groups);
  if (!v.valid) return { add: [], remove: [] };
  const target = `${MARKER_PREFIX}${v.name}`;
  const present = Array.isArray(tags) && tags.includes(target);
  return present ? { add: [], remove: [target] } : { add: [target], remove: [] };
}

/**
 * Scans an iterable of units/items (`{ tags }`) and returns ordered unique custom folder names.
 */
export function collectCustomFoldersFromUnits(units, groups = null) {
  const builtIns = builtinMarkerIdSet(groups);
  const out = [];
  const seen = new Set();
  for (const unit of units || []) {
    const tags = Array.isArray(unit?.tags) ? unit.tags : [];
    for (const id of extractMarkerIds(tags)) {
      if (!builtIns.has(id) && !seen.has(id)) {
        seen.add(id);
        out.push(id);
      }
    }
  }
  return out;
}

/**
 * Merges locally remembered custom folders (MRU order) with server-discovered custom folders,
 * deduplicating and excluding built-in marker IDs.
 */
export function mergeCustomFolderCatalog(savedLocal = [], discovered = [], groups = null) {
  const builtIns = builtinMarkerIdSet(groups);
  const out = [];
  const seen = new Set();
  const pushAll = (list) => {
    for (const raw of list || []) {
      const clean = sanitizeFolderName(raw);
      if (!clean || clean.includes(":") || /\s/.test(clean) || builtIns.has(clean) || seen.has(clean)) continue;
      seen.add(clean);
      out.push(clean);
    }
  };
  pushAll(savedLocal);
  pushAll(discovered);
  return out;
}

/**
 * Evaluates a marker/bookmark filter value against a node's `tags`:
 * - "" / "all"           -> matches every item
 * - "any"                -> matches any item with at least one `marker:*` tag
 * - "custom"             -> matches any item in at least one custom bookmark folder
 * - "folder:<name>"      -> matches item with `marker:<name>`
 * - "group:<groupId>"    -> matches item with any built-in marker in `<groupId>`
 * - "marker:<id>"        -> matches item with exact tag `marker:<id>`
 */
export function matchesMarkerFilter(tags, filterValue, groups = null) {
  const raw = String(filterValue || "").trim();
  if (!raw || raw === "all") return true;
  const ids = extractMarkerIds(tags);
  if (!ids.length) return false;
  if (raw === "any") return true;
  if (raw === "custom") return extractCustomFolders(tags, groups).length > 0;
  if (raw.startsWith("folder:")) {
    const name = raw.slice("folder:".length).trim();
    return Boolean(name) && ids.includes(name);
  }
  if (raw.startsWith("group:")) {
    const groupId = raw.slice("group:".length).trim();
    if (!groupId) return true;
    const idx = builtinMarkerIndex(groups);
    return ids.some((id) => idx.get(id)?.groupId === groupId);
  }
  if (raw.startsWith(MARKER_PREFIX)) {
    const id = raw.slice(MARKER_PREFIX.length).trim();
    return Boolean(id) && ids.includes(id);
  }
  return ids.includes(raw);
}

/**
 * Counts items matching each custom folder and built-in marker group for badge displays.
 */
export function summarizeBookmarkCounts(units, catalogFolders = [], groups = null) {
  const srcGroups = Array.isArray(groups) && groups.length ? groups : DEFAULT_BOOKMARK_GROUPS;
  const idx = builtinMarkerIndex(srcGroups);
  const folderCounts = new Map();
  for (const name of catalogFolders || []) folderCounts.set(name, 0);
  const groupCounts = new Map();
  for (const g of srcGroups) groupCounts.set(g.id, 0);
  let totalBookmarked = 0;
  for (const unit of units || []) {
    const tags = Array.isArray(unit?.tags) ? unit.tags : [];
    const ids = extractMarkerIds(tags);
    if (!ids.length) continue;
    totalBookmarked += 1;
    const seenGroups = new Set();
    for (const id of ids) {
      const m = idx.get(id);
      if (m) {
        if (!seenGroups.has(m.groupId)) {
          seenGroups.add(m.groupId);
          groupCounts.set(m.groupId, (groupCounts.get(m.groupId) || 0) + 1);
        }
      } else {
        folderCounts.set(id, (folderCounts.get(id) || 0) + 1);
      }
    }
  }
  return { totalBookmarked, folderCounts, groupCounts };
}

function folderStorageKey(username = "") {
  const user = String(username || "local").trim() || "local";
  return `${BOOKMARK_FOLDERS_STORAGE_PREFIX}${user}`;
}

function getStorage(storageOverride) {
  if (storageOverride) return storageOverride;
  try {
    return typeof localStorage !== "undefined" ? localStorage : null;
  } catch {
    return null;
  }
}

/**
 * Loads locally persisted custom bookmark folders for `username`.
 */
export function loadCustomBookmarkFolders(username = "", storageOverride = null) {
  const store = getStorage(storageOverride);
  if (!store) return [];
  try {
    const raw = store.getItem(folderStorageKey(username));
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? mergeCustomFolderCatalog(parsed, []) : [];
  } catch {
    return [];
  }
}

/**
 * Persists a custom bookmark folder to the front of `username`'s MRU catalog.
 */
export function rememberCustomBookmarkFolder(username = "", folderName, groups = null, storageOverride = null) {
  const v = validateFolderName(folderName, groups);
  if (!v.valid) return loadCustomBookmarkFolders(username, storageOverride);
  const current = loadCustomBookmarkFolders(username, storageOverride).filter((name) => name !== v.name);
  const next = [v.name, ...current].slice(0, 64);
  const store = getStorage(storageOverride);
  if (store) {
    try {
      store.setItem(folderStorageKey(username), JSON.stringify(next));
    } catch { /* ignore storage quota errors */ }
  }
  return next;
}

/**
 * Removes a custom bookmark folder from `username`'s local catalog.
 */
export function removeCustomBookmarkFolder(username = "", folderName, storageOverride = null) {
  const clean = sanitizeFolderName(folderName);
  const current = loadCustomBookmarkFolders(username, storageOverride);
  const next = current.filter((name) => name !== clean);
  const store = getStorage(storageOverride);
  if (store) {
    try {
      store.setItem(folderStorageKey(username), JSON.stringify(next));
    } catch { /* ignore storage quota errors */ }
  }
  return next;
}
