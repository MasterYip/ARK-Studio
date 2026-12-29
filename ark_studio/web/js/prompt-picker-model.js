// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure parts of the / prompt candidate picker (prompt-picker.js),
// dependency-free (tests/js/prompt_picker_model.test.mjs).

// "/" at the start of input or immediately after whitespace/newline, followed
// by up to 40 non-whitespace, non-slash characters. Rejects URLs (https://),
// relative paths (a/b), and absolute paths once a second "/" is typed.
const SLASH_QUERY_RE = /(^|[\s\u00a0])\/([^\s/]{0,40})$/u;

function inCodeSpan(before) {
  if (!before.includes("`")) return false;
  const fences = before.match(/```/g);
  if (fences && fences.length % 2 === 1) return true;
  const withoutFences = before.replace(/```[\s\S]*?```/g, " ");
  const line = withoutFences.slice(withoutFences.lastIndexOf("\n") + 1);
  const ticks = line.match(/`/g);
  return Boolean(ticks && ticks.length % 2 === 1);
}

/** `{ start, query }` when the caret ends a "/query" trigger outside code, else null. */
export function promptSlashQuery(text = "", caret = text.length) {
  const before = String(text).slice(0, Math.max(0, caret));
  if (inCodeSpan(before)) return null;
  const m = before.match(SLASH_QUERY_RE);
  if (!m) return null;
  return { start: before.length - m[2].length - 1, query: m[2] };
}

function localizedText(value, lang) {
  if (typeof value === "string") return value;
  if (!value || typeof value !== "object") return "";
  return String(value[lang] ?? value.en ?? value.zh ?? "");
}

function entryBodySearchText(entry, lang) {
  if (!entry) return "";
  if (entry.custom) return String(entry.body || "");
  if (!entry.sections || typeof entry.sections !== "object") return "";
  const parts = [];
  for (const lines of Object.values(entry.sections)) {
    if (!Array.isArray(lines)) continue;
    for (const line of lines) parts.push(localizedText(line, lang));
  }
  return parts.join(" ");
}

/**
 * Normalize built-in + personal + project prompts into candidate items while
 * preserving pin order.
 */
export function buildPromptCandidates({
  builtin = [],
  personal = [],
  project = [],
  pins = null,
  defaultPins = [],
  lang = "en",
} = {}) {
  const effectivePinList = Array.isArray(pins) ? pins : (Array.isArray(defaultPins) ? defaultPins : []);
  const pinOrder = new Map(effectivePinList.map((id, idx) => [String(id), idx]));
  const items = [];
  const seen = new Set();

  const push = (raw, scope) => {
    const id = String(raw?.id || "").trim();
    if (!id) return;
    const key = `${scope}:${id}`;
    if (seen.has(key)) return;
    seen.add(key);
    const custom = scope === "personal" || scope === "project";
    const entry = custom
      ? {
        id,
        custom: true,
        scope,
        icon: "pen",
        title: String(raw?.title || ""),
        desc: String(raw?.description ?? raw?.desc ?? ""),
        body: String(raw?.body || ""),
        unit: /\{unit\}/.test(String(raw?.body || "")),
      }
      : { ...raw, builtin: true };
    const title = custom ? entry.title : localizedText(entry.title, lang);
    const desc = custom ? entry.desc : localizedText(entry.desc, lang);
    const pinned = pinOrder.has(id);
    items.push({
      id,
      custom,
      scope,
      pinned,
      pinRank: pinned ? pinOrder.get(id) : Number.MAX_SAFE_INTEGER,
      title: title || id,
      desc,
      searchBody: entryBodySearchText(entry, lang),
      entry,
    });
  };

  for (const p of Array.isArray(builtin) ? builtin : []) push(p, "builtin");
  for (const p of Array.isArray(personal) ? personal : []) push(p, "personal");
  for (const p of Array.isArray(project) ? project : []) push(p, "project");
  return items;
}

const SCOPE_GROUP = { personal: 1, project: 2, builtin: 3 };

/**
 * Filter and rank prompt candidates against `query` (case-insensitive, EN/ZH):
 * exact id/title (0) > prefix (1) > word/substring in id/title (2) >
 * description match (3) > body match (4). Within the same rank, pinned items
 * come first in pin order, then personal, project, and built-in prompts.
 */
export function filterPromptCandidates(candidates = [], query = "", { limit = 10 } = {}) {
  const q = String(query || "").trim().toLowerCase();
  const scored = [];
  for (let idx = 0; idx < (Array.isArray(candidates) ? candidates.length : 0); idx++) {
    const item = candidates[idx];
    if (!item) continue;
    const id = String(item.id || "").toLowerCase();
    const title = String(item.title || "").toLowerCase();
    const desc = String(item.desc || "").toLowerCase();
    const body = String(item.searchBody || "").toLowerCase();
    let rank = -1;
    if (!q) {
      rank = 0;
    } else if (id === q || title === q) {
      rank = 0;
    } else if (id.startsWith(q) || title.startsWith(q)) {
      rank = 1;
    } else if (
      title.split(/[\s/_-]+/).some((w) => w.startsWith(q))
      || id.includes(q)
      || title.includes(q)
    ) {
      rank = 2;
    } else if (desc.includes(q)) {
      rank = 3;
    } else if (body.includes(q)) {
      rank = 4;
    }
    if (rank < 0) continue;
    scored.push({
      rank,
      group: item.pinned ? 0 : (SCOPE_GROUP[item.scope] ?? 4),
      pinRank: item.pinned ? (item.pinRank ?? 0) : Number.MAX_SAFE_INTEGER,
      idx,
      item,
    });
  }
  scored.sort((a, b) => (a.rank - b.rank)
    || (a.group - b.group)
    || (a.pinRank - b.pinRank)
    || (a.idx - b.idx));
  return scored.slice(0, limit).map((s) => s.item);
}

/** Replace the "/query" slice at `start..caret` with `inserted` and place caret at its end. */
export function insertPromptText(text = "", start = 0, caret = start, inserted = "") {
  const src = String(text);
  const s = Math.max(0, Math.min(start, src.length));
  const e = Math.max(s, Math.min(caret, src.length));
  const before = src.slice(0, s);
  const after = src.slice(e);
  const piece = String(inserted ?? "");
  return { text: before + piece + after, caret: before.length + piece.length };
}

/** Next highlighted index for ArrowDown (+1) / ArrowUp (-1), wrapping. */
export function movePromptIndex(at, step, n) {
  if (!n) return -1;
  return ((at + step) % n + n) % n;
}
