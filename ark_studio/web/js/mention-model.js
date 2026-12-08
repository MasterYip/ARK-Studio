// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure parts of the @ mention picker (mention-picker.js), dependency-free
// (tests/js/mention_model.test.mjs).  The server reads "@username" for people
// (store/mentions.go ParseMentions) and "@agent" / "@s_<id>" / "@<agent>" for
// agents (agentwatch/agentwatch.go); the picker helps type a handle that exists.

// "@" at the start or after any non-email-local char (matching server store/mentions.go),
// then the query typed so far (supports Unicode/CJK session titles and :/- handles,
// while rejecting email addresses like a@b or a.b@ex).
const QUERY_RE = /(^|[^A-Za-z0-9_.+@-])@([\p{L}\p{N}_.:/+-]{0,64})$/u;

// Trailing handle chars after the caret to replace when inserting a mention
// (does not consume trailing sentence punctuation like ", " or ". ").
const TRAILING_HANDLE_RE = /^(?:[\p{L}\p{N}_+:/-]|(?:\.(?=[\p{L}\p{N}_+:/-])))+/u;

function inCodeSpan(before) {
  if (!before.includes("`")) return false;
  const fences = before.match(/```/g);
  if (fences && fences.length % 2 === 1) return true;
  // Remove closed fenced blocks so inline backticks inside them do not affect
  // the current line's inline-code parity.
  const withoutFences = before.replace(/```[\s\S]*?```/g, " ");
  const line = withoutFences.slice(withoutFences.lastIndexOf("\n") + 1);
  const ticks = line.match(/`/g);
  return Boolean(ticks && ticks.length % 2 === 1);
}

/** `{ start, query }` when the caret ends an "@query" being typed outside code, else null. */
export function mentionQuery(text = "", caret = text.length) {
  const before = String(text).slice(0, Math.max(0, caret));
  if (inCodeSpan(before)) return null;
  const m = before.match(QUERY_RE);
  if (!m) return null;
  return { start: before.length - m[2].length - 1, query: m[2] };
}

/** Short display hint for a handle ("@s_…a1b2c3" for long session IDs, else "@handle"). */
export function shortMentionHandle(handle = "") {
  const h = String(handle || "");
  if (!h) return "";
  if (h.startsWith("s_") && h.length > 14) return `@s_…${h.slice(-6)}`;
  return `@${h}`;
}

/**
 * Members matching `query` (case-insensitive), best first: username starts
 * with it, display name starts with it, either contains it; then A-Z.
 * members: `[{ username, display_name }]`; `exclude` (the person writing) left out.
 */
export function filterMembers(members = [], query = "", { limit = 8, exclude = "" } = {}) {
  const q = String(query).toLowerCase();
  const skip = String(exclude).toLowerCase();
  const scored = [];
  for (const m of Array.isArray(members) ? members : []) {
    const user = String(m?.username || "");
    if (!user || user.toLowerCase() === skip) continue;
    const name = String(m.display_name || "").toLowerCase();
    const u = user.toLowerCase();
    let rank = -1;
    if (!q || u.startsWith(q)) rank = 0;
    else if (name.startsWith(q) || name.split(/\s+/).some((w) => w.startsWith(q))) rank = 1;
    else if (u.includes(q) || name.includes(q)) rank = 2;
    if (rank >= 0) scored.push({ m, rank, u });
  }
  scored.sort((a, b) => (a.rank - b.rank) || a.u.localeCompare(b.u));
  return scored.slice(0, limit).map((s) => s.m);
}

const AGENT_KIND_ORDER = { generic: 0, session: 1, external: 2 };

/**
 * Unified people + agents mention candidates matching `query`, normalized to:
 *   `{ kind: "user"|"agent", handle, label, sublabel, platform, online, agentKind }`
 * Strong matches rank first; online agents are prioritized over offline ones.
 */
export function filterMentionCandidates(
  { users = [], agents = [] } = {},
  query = "",
  { limit = 10, exclude = "" } = {},
) {
  const q = String(query || "").trim().toLowerCase();
  const skip = String(exclude || "").toLowerCase();
  const scored = [];
  const seen = new Set();

  for (const u of Array.isArray(users) ? users : []) {
    const handle = String(u?.username || "").trim();
    if (!handle || handle.toLowerCase() === skip) continue;
    const key = `u:${handle.toLowerCase()}`;
    if (seen.has(key)) continue;
    seen.add(key);
    const label = String(u.display_name || handle);
    const h = handle.toLowerCase();
    const l = label.toLowerCase();
    let rank = -1;
    if (!q) rank = 0;
    else if (h === q || l === q) rank = 0;
    else if (h.startsWith(q)) rank = 1;
    else if (l.startsWith(q) || l.split(/\s+/).some((w) => w.startsWith(q))) rank = 2;
    else if (h.includes(q) || l.includes(q)) rank = 3;
    if (rank < 0) continue;
    scored.push({
      rank,
      group: 1, // online agents (0) -> users (1) -> offline agents (2)
      subOrder: 0,
      sortKey: h,
      item: {
        kind: "user",
        handle,
        label,
        sublabel: `@${handle}`,
        platform: "",
        online: Boolean(u.online),
        agentKind: "",
      },
    });
  }

  for (const a of Array.isArray(agents) ? agents : []) {
    const handle = String(a?.handle || a?.session || a?.actor || "").trim();
    if (!handle) continue;
    const key = `a:${handle.toLowerCase()}`;
    if (seen.has(key)) continue;
    seen.add(key);
    const agentKind = String(a?.kind || (a?.session ? "session" : "external"));
    const label = String(a?.label || handle);
    const platform = String(a?.platform || "");
    const hostName = String(a?.host_name || "");
    const actor = String(a?.actor || "");
    const online = Boolean(a?.online);
    const h = handle.toLowerCase();
    const l = label.toLowerCase();
    const p = platform.toLowerCase();
    const hn = hostName.toLowerCase();
    const ac = actor.toLowerCase();
    let rank = -1;
    if (!q) rank = 0;
    else if (h === q || l === q) rank = 0;
    else if (h.startsWith(q)) rank = 1;
    else if (
      l.startsWith(q)
      || l.split(/[\s/_-]+/).some((w) => w.startsWith(q))
      || (p && p.startsWith(q))
      || (hn && hn.startsWith(q))
    ) rank = 2;
    else if (
      h.includes(q)
      || l.includes(q)
      || (p && p.includes(q))
      || (hn && hn.includes(q))
      || (ac && ac.includes(q))
    ) rank = 3;
    if (rank < 0) continue;
    scored.push({
      rank,
      group: online ? 0 : 2,
      subOrder: AGENT_KIND_ORDER[agentKind] ?? 3,
      sortKey: `${l}\0${h}`,
      item: {
        kind: "agent",
        handle,
        label,
        sublabel: shortMentionHandle(handle),
        platform,
        online,
        agentKind,
      },
    });
  }

  scored.sort((a, b) => (a.rank - b.rank)
    || (a.group - b.group)
    || (a.subOrder - b.subOrder)
    || a.sortKey.localeCompare(b.sortKey));
  return scored.slice(0, limit).map((s) => s.item);
}

/** The text with the "@query" at `start`..`caret` replaced by "@handle ", and the caret after it. */
export function insertMention(text = "", start = 0, caret = start, handle = "") {
  const before = String(text).slice(0, start);
  let after = String(text).slice(caret);
  // Typed past the query already ("@an|a" or "@agent:al|ice/bot"): drop the rest of the handle token.
  after = after.replace(TRAILING_HANDLE_RE, "");
  const spaced = after.startsWith(" ");
  const piece = `@${handle}${spaced ? "" : " "}`;
  return { text: before + piece + after, caret: before.length + piece.length + (spaced ? 1 : 0) };
}

/** Next highlighted index for ArrowDown (+1) / ArrowUp (-1), wrapping. */
export function moveIndex(at, step, n) {
  if (!n) return -1;
  return ((at + step) % n + n) % n;
}
