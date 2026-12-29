// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure state, Markdown excerpting, living-doc detection, and smart dense bento
// packer for the official Sticky Notes Board plugin (T-1061 / D-0909).
// Zero DOM or network imports so it runs directly in Node tests.

export const STICKY_PLUGIN_ID = "sticky-notes";
export const STICKY_ENABLED_KEY = "ark.plugins.official.sticky-notes";
export const STICKY_WIDGET_ID = `plugin:${STICKY_PLUGIN_ID}:board`;
export const STICKY_STORAGE_PREFIX = "ark.stickyNotes.v1:";
export const STICKY_SIZES = Object.freeze(["auto", "1x1", "2x1", "1x2", "2x2"]);
export const STICKY_COLORS = Object.freeze(["neutral", "amber", "mint", "sky", "rose"]);
export const STICKY_MAX_ITEMS = 48;

const DEFAULT_STATE = Object.freeze({ version: 1, items: [] });
const HEADING_ANCHOR_RE = /\s*\{#[A-Za-z0-9_.-]+\}\s*/g;
let stickyChangeListener = null;

function safeStorage(storage) {
  if (storage) return storage;
  try { return typeof localStorage !== "undefined" ? localStorage : null; } catch { return null; }
}

export function isStickyNotesEnabled(storage = null) {
  const store = safeStorage(storage);
  if (!store) return false;
  try { return store.getItem(STICKY_ENABLED_KEY) === "1"; } catch { return false; }
}

export function setStickyNotesEnabled(on, storage = null) {
  const store = safeStorage(storage);
  if (!store) return false;
  try {
    if (on) store.setItem(STICKY_ENABLED_KEY, "1");
    else store.removeItem(STICKY_ENABLED_KEY);
    return Boolean(on);
  } catch {
    return false;
  }
}

export function stickyStorageKey(projectId) {
  const pid = String(projectId || "default").trim() || "default";
  return `${STICKY_STORAGE_PREFIX}${pid}`;
}

/** Detect living documents so the board auto-refreshes their latest content. */
export function isLivingDoc(unit) {
  if (!unit || typeof unit !== "object") return false;
  const tags = Array.isArray(unit.tags) ? unit.tags.map((t) => String(t || "").toLowerCase()) : [];
  if (tags.some((t) => t === "living-doc" || t === "living_doc" || t === "livingdoc" || t.includes("活文档"))) {
    return true;
  }
  const title = String(unit.title || "").toLowerCase();
  if (title.includes("活文档") || title.includes("living doc") || title.includes("长期定时维护") || title.includes("看板")) {
    return true;
  }
  return false;
}

/** Strip punctuation/whitespace noise for duplicate leading-title detection. */
function normTitleCmp(s) {
  return String(s || "").toLowerCase().replace(/[\s·•\-—_:|()（）【】[\]《》“”"'.,，。!?！？]/g, "");
}

/** Compact Markdown summary text without raw markup clutter or duplicate H1 title. */
export function compactMarkdownExcerpt(body, maxLen = 220, title = "") {
  const raw = String(body || "").replace(/\r\n/g, "\n");
  if (!raw.trim()) return "";
  const titleNorm = normTitleCmp(title);
  const lines = raw
    .replace(/```[\s\S]*?```/g, " ")
    .replace(/!\[[^\]]*\]\([^)]*\)/g, " ")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/<[^>]+>/g, " ")
    .replace(/^#{1,6}\s+/gm, "")
    .replace(HEADING_ANCHOR_RE, " ")
    .replace(/^>\s?/gm, "")
    .replace(/^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?$/gm, "")
    .replace(/\|/g, " · ")
    .replace(/[*_`~]/g, "")
    .replace(/\n{2,}/g, "\n")
    .split("\n")
    .map((line) => line.replace(/[ \t]+/g, " ").trim())
    .filter(Boolean);
  if (titleNorm && lines.length && normTitleCmp(lines[0]) === titleNorm) {
    lines.shift();
  }
  const cleaned = lines.join("\n");
  if (cleaned.length <= maxLen) return cleaned;
  return `${cleaned.slice(0, Math.max(0, maxLen - 1)).trimEnd()}…`;
}

/**
 * Parse a sticky-note excerpt into safe, structured UI blocks (metadata chips,
 * section headings, labeled bullets, and prose) while dropping any duplicate
 * leading title line from older persisted localStorage entries.
 */
export function parseStickyExcerptBlocks(excerpt, title = "") {
  const rawLines = String(excerpt || "")
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((l) => l.replace(HEADING_ANCHOR_RE, " ").trim())
    .filter(Boolean);
  const titleNorm = normTitleCmp(title);
  while (rawLines.length && titleNorm) {
    const first = normTitleCmp(rawLines[0]);
    if (first === titleNorm || (first.length >= 10 && titleNorm.length >= 10 && (first.startsWith(titleNorm.slice(0, 12)) || titleNorm.startsWith(first.slice(0, 12))) && Math.abs(first.length - titleNorm.length) <= 8)) {
      rawLines.shift();
    } else {
      break;
    }
  }
  const blocks = [];
  for (const line of rawLines) {
    if (/^[-*•]\s+/.test(line)) {
      const text = line.replace(/^[-*•]\s+/, "").trim();
      const kv = text.match(/^([^：:]{1,18})[：:]\s*(.+)$/);
      if (kv) blocks.push({ kind: "bullet", label: kv[1].trim(), text: kv[2].trim() });
      else blocks.push({ kind: "bullet", label: "", text });
      continue;
    }
    if (/^([一二三四五六七八九十]+、|\d+[.、]\s*)\S/.test(line) && line.length <= 42 && !line.includes(" · ")) {
      blocks.push({ kind: "heading", text: line });
      continue;
    }
    if (line.includes(" · ") && /[：:]/.test(line)) {
      const pairs = line.split(/\s*·\s*/).map((p) => p.trim()).filter(Boolean).slice(0, 6);
      if (pairs.length >= 2) {
        blocks.push({ kind: "meta", pairs });
        continue;
      }
    }
    blocks.push({ kind: "text", text: line });
  }
  return blocks;
}

export function normalizeStickyItem(raw) {
  if (!raw || typeof raw !== "object") return null;
  const uid = String(raw.uid || raw.id || "").trim();
  if (!uid) return null;
  const kind = raw.kind === "resource" ? "resource" : "unit";
  const size = STICKY_SIZES.includes(raw.size) ? raw.size : "auto";
  const color = STICKY_COLORS.includes(raw.color) ? raw.color : "neutral";
  const excerpt = raw.excerpt != null
    ? String(raw.excerpt).slice(0, 360)
    : compactMarkdownExcerpt(raw.body || "", 260);
  const pinnedAt = Number.isFinite(Number(raw.pinnedAt)) ? Number(raw.pinnedAt) : Date.now();
  const updatedAt = Number.isFinite(Number(raw.updatedAt)) ? Number(raw.updatedAt) : pinnedAt;
  return {
    uid,
    kind,
    title: String(raw.title || uid).trim().slice(0, 200) || uid,
    type: String(raw.type || (kind === "resource" ? "resource" : "note")).trim().slice(0, 40),
    status: String(raw.status || "").trim().slice(0, 40),
    excerpt,
    color,
    size,
    livingDoc: Boolean(raw.livingDoc ?? isLivingDoc(raw)),
    path: kind === "resource" ? String(raw.path || "").slice(0, 400) : "",
    pinnedAt,
    updatedAt,
  };
}

export function normalizeStickyState(raw) {
  if (!raw || typeof raw !== "object") return { version: 1, items: [] };
  const src = Array.isArray(raw.items) ? raw.items : [];
  const seen = new Set();
  const items = [];
  for (const entry of src) {
    const item = normalizeStickyItem(entry);
    if (!item || seen.has(item.uid)) continue;
    seen.add(item.uid);
    items.push(item);
    if (items.length >= STICKY_MAX_ITEMS) break;
  }
  return { version: 1, items };
}

export function readStickyNotes(projectId, storage = null) {
  const store = safeStorage(storage);
  if (!store) return { ...DEFAULT_STATE, items: [] };
  try {
    const raw = store.getItem(stickyStorageKey(projectId));
    if (!raw) return { version: 1, items: [] };
    return normalizeStickyState(JSON.parse(raw));
  } catch {
    return { version: 1, items: [] };
  }
}

export function readAllStickyNotes(storage = null) {
  const store = safeStorage(storage);
  const out = {};
  if (!store || typeof store.length !== "number" || typeof store.key !== "function") return out;
  for (let i = 0; i < store.length; i += 1) {
    const key = store.key(i);
    if (!key || !key.startsWith(STICKY_STORAGE_PREFIX)) continue;
    const pid = key.slice(STICKY_STORAGE_PREFIX.length).trim();
    if (!pid || !/^[A-Za-z0-9._-]{1,80}$/.test(pid)) continue;
    try {
      const raw = store.getItem(key);
      if (!raw) continue;
      const st = normalizeStickyState(JSON.parse(raw));
      if (st.items.length) out[pid] = st;
    } catch { /* ignore malformed entry */ }
  }
  return out;
}

export function onStickyNotesChange(fn) {
  stickyChangeListener = typeof fn === "function" ? fn : null;
}

/**
 * Adopt account `prefs.sticky_notes` from the server (server wins and syncs
 * deletions across devices), or return non-empty local sticky-note state to
 * upload once when the account has never stored it.
 */
export function adoptStickyNotes(prefs, storage = null) {
  const store = safeStorage(storage);
  if (prefs && Object.hasOwn(prefs, "sticky_notes")) {
    if (!store) return null;
    try {
      const map = prefs.sticky_notes && typeof prefs.sticky_notes === "object" && !Array.isArray(prefs.sticky_notes)
        ? prefs.sticky_notes : {};
      const nextEntries = [];
      for (const [pid, rawState] of Object.entries(map)) {
        if (!/^[A-Za-z0-9._-]{1,80}$/.test(pid)) continue;
        nextEntries.push([stickyStorageKey(pid), JSON.stringify(normalizeStickyState(rawState))]);
      }
      nextEntries.sort(([a], [b]) => a.localeCompare(b));
      let changed = false;
      if (typeof store.length === "number" && typeof store.key === "function") {
        const existingKeys = [];
        const prevEntries = [];
        for (let i = 0; i < store.length; i += 1) {
          const k = store.key(i);
          if (!k || !k.startsWith(STICKY_STORAGE_PREFIX)) continue;
          existingKeys.push(k);
          prevEntries.push([k, store.getItem(k)]);
        }
        prevEntries.sort(([a], [b]) => a.localeCompare(b));
        changed = JSON.stringify(prevEntries) !== JSON.stringify(nextEntries);
        if (changed) {
          for (const k of existingKeys) store.removeItem(k);
          for (const [k, val] of nextEntries) store.setItem(k, val);
        }
      } else {
        for (const [k, val] of nextEntries) {
          if (store.getItem(k) !== val) {
            store.setItem(k, val);
            changed = true;
          }
        }
      }
      if (changed && typeof window !== "undefined" && typeof CustomEvent === "function") {
        window.dispatchEvent(new CustomEvent("ark:sticky-notes-changed", { detail: {} }));
      }
    } catch { /* ignore */ }
    return null;
  }
  const local = readAllStickyNotes(store);
  return Object.keys(local).length ? local : null;
}

export function writeStickyNotes(projectId, state, storage = null, { notify = true } = {}) {
  const pid = String(projectId || "default").trim() || "default";
  const normalized = normalizeStickyState(state);
  const store = safeStorage(storage);
  if (!store) return normalized;
  try {
    store.setItem(stickyStorageKey(pid), JSON.stringify(normalized));
  } catch { /* quota or disabled storage */ }
  if (notify && stickyChangeListener) stickyChangeListener({ [pid]: normalized });
  return normalized;
}

let stickyStorageSyncHandler = null;

/** Relay cross-tab localStorage updates for sticky notes into the active tab. */
export function installStickyStorageSync() {
  if (typeof window === "undefined" || typeof window.addEventListener !== "function") return () => {};
  if (!stickyStorageSyncHandler) {
    stickyStorageSyncHandler = (event) => {
      const key = event?.key;
      if (key !== null && (typeof key !== "string" || !key.startsWith(STICKY_STORAGE_PREFIX))) return;
      const pid = typeof key === "string" ? key.slice(STICKY_STORAGE_PREFIX.length).trim() : "";
      if (typeof CustomEvent !== "function") return;
      window.dispatchEvent(new CustomEvent("ark:sticky-notes-changed", {
        detail: pid ? { projectId: pid, fromStorage: true } : { fromStorage: true },
      }));
    };
    window.addEventListener("storage", stickyStorageSyncHandler);
  }
  return () => {
    if (!stickyStorageSyncHandler) return;
    window.removeEventListener?.("storage", stickyStorageSyncHandler);
    stickyStorageSyncHandler = null;
  };
}

export function isStickyPinned(state, uid) {
  const key = String(uid || "").trim();
  return Boolean(key && state?.items?.some((it) => it.uid === key));
}

export function stickyItemFromUnit(unit, existing = null) {
  if (!unit || typeof unit !== "object") return null;
  const uid = String(unit.uid || unit.id || "").trim();
  if (!uid) return null;
  const living = isLivingDoc(unit);
  const body = unit.body != null ? unit.body : (unit.summary != null ? unit.summary : (existing?.excerpt || ""));
  return normalizeStickyItem({
    uid,
    kind: "unit",
    title: unit.title || existing?.title || uid,
    type: unit.type || existing?.type || "note",
    status: unit.status || existing?.status || "",
    excerpt: body ? compactMarkdownExcerpt(body, living ? 300 : 220, unit.title || existing?.title || "") : (existing?.excerpt || ""),
    color: existing?.color || (living ? "sky" : "neutral"),
    size: existing?.size || "auto",
    livingDoc: living,
    pinnedAt: existing?.pinnedAt || Date.now(),
    updatedAt: Date.now(),
  });
}

export function stickyItemFromResource(payload, existing = null) {
  if (!payload || typeof payload !== "object") return null;
  const path = String(payload.path || payload.resource?.path || "").trim();
  const host = String(payload.hostId || payload.deviceId || "").trim();
  const uid = String(payload.uid || (path ? `res:${host || "local"}:${path}` : "")).trim();
  if (!uid) return null;
  const label = path ? path.replace(/\\/g, "/").split("/").pop() : (payload.title || uid);
  return normalizeStickyItem({
    uid,
    kind: "resource",
    title: label || uid,
    type: "resource",
    status: payload.deviceOnline ? "online" : "",
    excerpt: path || existing?.excerpt || "",
    color: existing?.color || "mint",
    size: existing?.size || "auto",
    livingDoc: false,
    path,
    pinnedAt: existing?.pinnedAt || Date.now(),
    updatedAt: Date.now(),
  });
}

export function pinStickyItem(state, item) {
  const norm = normalizeStickyItem(item);
  if (!norm) return normalizeStickyState(state);
  const cur = normalizeStickyState(state);
  const idx = cur.items.findIndex((it) => it.uid === norm.uid);
  if (idx >= 0) {
    const prev = cur.items[idx];
    const next = [...cur.items];
    next[idx] = normalizeStickyItem({
      ...prev,
      ...norm,
      color: item.color != null ? norm.color : prev.color,
      size: item.size != null ? norm.size : prev.size,
      pinnedAt: prev.pinnedAt,
    });
    return { version: 1, items: next };
  }
  return normalizeStickyState({ version: 1, items: [norm, ...cur.items] });
}

export function unpinStickyItem(state, uid) {
  const key = String(uid || "").trim();
  const cur = normalizeStickyState(state);
  return { version: 1, items: cur.items.filter((it) => it.uid !== key) };
}

export function updateStickyItem(state, uid, patch) {
  const key = String(uid || "").trim();
  const cur = normalizeStickyState(state);
  const idx = cur.items.findIndex((it) => it.uid === key);
  if (idx < 0) return cur;
  const next = [...cur.items];
  next[idx] = normalizeStickyItem({ ...cur.items[idx], ...patch, uid: key });
  return { version: 1, items: next };
}

export function reorderStickyItems(state, fromUid, toUid) {
  const cur = normalizeStickyState(state);
  if (!fromUid || !toUid || fromUid === toUid) return cur;
  const from = cur.items.findIndex((it) => it.uid === fromUid);
  const to = cur.items.findIndex((it) => it.uid === toUid);
  if (from < 0 || to < 0) return cur;
  const next = [...cur.items];
  const [moved] = next.splice(from, 1);
  next.splice(to, 0, moved);
  return { version: 1, items: next };
}

/** Pick an ideal bento span (`w x h`) for an item based on explicit size or content weight. */
export function resolveStickySpan(item, cols = 4) {
  const maxCols = Math.max(1, Math.min(4, Math.round(cols) || 4));
  const explicit = item?.size;
  if (explicit && explicit !== "auto") {
    const [rw, rh] = explicit.split("x").map((n) => Math.max(1, Math.min(2, Number(n) || 1)));
    return { w: Math.min(rw, maxCols), h: maxCols === 1 ? 1 : rh };
  }
  if (maxCols === 1) return { w: 1, h: 1 };
  const len = String(item?.excerpt || "").length + String(item?.title || "").length * 0.6;
  const lines = String(item?.excerpt || "").split("\n").length;
  // On 2-3 col viewports, keep auto cards single-column wide so two long cards sit side-by-side.
  if (maxCols < 4) {
    return { w: 1, h: (item?.livingDoc || len >= 95 || lines >= 3) ? 2 : 1 };
  }
  if (item?.livingDoc && (len >= 130 || lines >= 4)) return { w: 2, h: 2 };
  if (item?.livingDoc || len >= 150 || lines >= 4) return { w: 2, h: 1 };
  if (len >= 95 || lines >= 3) return { w: 1, h: 2 };
  return { w: 1, h: 1 };
}

/**
 * Smart dense bento grid packer.
 * Uses a skyline occupancy grid to place tiles with minimal holes, then widens
 * any lone trailing tile on a row so the bottom/right edges feel intentionally tiled.
 */
export function packStickyBento(items, cols = 4) {
  const list = Array.isArray(items) ? items : [];
  let width = Math.max(1, Math.min(4, Math.round(cols) || 4));
  if (!list.length) return { cols: width, rows: 0, placements: [] };
  const hasExplicitWide = list.some((it) => it?.size === "2x1" || it?.size === "2x2");
  if (width > 1 && list.length < width && !hasExplicitWide) {
    width = Math.max(1, list.length);
  }

  const occ = [];
  const ensureRow = (r) => {
    while (occ.length <= r) occ.push(new Array(width).fill(false));
  };
  const fits = (col, row, w, h) => {
    if (col + w > width) return false;
    for (let dy = 0; dy < h; dy += 1) {
      ensureRow(row + dy);
      for (let dx = 0; dx < w; dx += 1) {
        if (occ[row + dy][col + dx]) return false;
      }
    }
    return true;
  };
  const mark = (col, row, w, h) => {
    for (let dy = 0; dy < h; dy += 1) {
      ensureRow(row + dy);
      for (let dx = 0; dx < w; dx += 1) occ[row + dy][col + dx] = true;
    }
  };

  const placements = [];
  let maxRow = 0;
  for (const item of list) {
    let { w, h } = resolveStickySpan(item, width);
    // Find earliest dense position.
    let placed = null;
    for (let r = 0; !placed; r += 1) {
      for (let c = 0; c <= width - w; c += 1) {
        if (fits(c, r, w, h)) { placed = { col: c, row: r, w, h }; break; }
      }
      // If a wide tile cannot fit in an existing row gap, let it wrap on the next row cleanly.
      if (r > maxRow + 4 && !placed) {
        w = 1;
        h = 1;
        placed = { col: 0, row: maxRow, w: 1, h: 1 };
      }
    }
    mark(placed.col, placed.row, placed.w, placed.h);
    maxRow = Math.max(maxRow, placed.row + placed.h);
    placements.push({ item, ...placed });
  }

  // Dense fill pass: expand tiles rightward, then downward within maxRow so the
  // bento rectangle has zero holes or jagged trailing rows.
  if (width > 1) {
    for (const p of placements) {
      while (p.col + p.w < width && fits(p.col + p.w, p.row, 1, p.h)) {
        mark(p.col + p.w, p.row, 1, p.h);
        p.w += 1;
      }
    }
    for (const p of placements) {
      while (p.row + p.h < maxRow && fits(p.col, p.row + p.h, p.w, 1)) {
        mark(p.col, p.row + p.h, p.w, 1);
        p.h += 1;
      }
    }
  }
  return { cols: width, rows: maxRow, placements };
}
