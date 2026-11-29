// Pure parts of the @ member picker (mention-picker.js), dependency-free
// (tests/js/mention_model.test.mjs).  The server reads "@username" in
// comment bodies (store/mentions.go ParseMentions); the picker only helps
// to type a name that exists.

// "@" at the start or after a space or an opening bracket / punctuation,
// then the name typed so far (the characters of a username).
const QUERY_RE = /(^|[\s([{,;:'"，。、；：（【「])@([A-Za-z0-9._+-]{0,64})$/;

/** `{ start, query }` when the caret ends an "@name" being typed, else null. */
export function mentionQuery(text = "", caret = text.length) {
  const before = String(text).slice(0, Math.max(0, caret));
  const m = before.match(QUERY_RE);
  if (!m) return null;
  return { start: before.length - m[2].length - 1, query: m[2] };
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

/** The text with the "@query" at `start`..`caret` replaced by "@username ", and the caret after it. */
export function insertMention(text = "", start = 0, caret = start, username = "") {
  const before = String(text).slice(0, start);
  let after = String(text).slice(caret);
  // Typed past the name already ("@an|a"): drop the rest of the word.
  after = after.replace(/^[A-Za-z0-9._+-]+/, "");
  const spaced = after.startsWith(" ");
  const piece = `@${username}${spaced ? "" : " "}`;
  return { text: before + piece + after, caret: before.length + piece.length + (spaced ? 1 : 0) };
}

/** Next highlighted index for ArrowDown (+1) / ArrowUp (-1), wrapping. */
export function moveIndex(at, step, n) {
  if (!n) return -1;
  return ((at + step) % n + n) % n;
}
