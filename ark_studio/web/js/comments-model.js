// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for unit comments (dependency-free; see
// tests/js/comments_model.test.mjs).  Comments are rows on a unit (server:
// Store.comments): user kinds come from people, `agent_reply` from agents.

export const USER_KINDS = ["comment", "sent_back", "decided", "accepted"];

/** "user" | "agent" for one comment. */
export function authorKind(comment = {}) {
  if (comment.author_kind === "agent" || comment.author_kind === "user") return comment.author_kind;
  return comment.kind === "agent_reply" ? "agent" : "user";
}

/** Unresolved comments from people: the ones an agent still has to act on. */
export function openUserCount(comments) {
  return (Array.isArray(comments) ? comments : [])
    .filter((c) => authorKind(c) === "user" && !c.resolved && !c.resolved_at).length;
}

function byTime(a, b) {
  const at = String(a.created_at || ""), bt = String(b.created_at || "");
  if (at !== bt) return at < bt ? -1 : 1;
  return (Number(a.id) || 0) - (Number(b.id) || 0);
}

/**
 * Threads in time order: `[{ comment, replies: [...] }]`.  A comment whose
 * `reply_to` is on the list is shown under its root (one level deep: a reply
 * to a reply joins the same thread); an unknown `reply_to` starts a thread.
 */
export function threadComments(comments) {
  const list = (Array.isArray(comments) ? comments : []).slice().sort(byTime);
  const byId = new Map(list.map((c) => [c.id, c]));
  const rootOf = (c) => {
    let cur = c;
    const seen = new Set();
    while (cur.reply_to != null && byId.has(cur.reply_to) && !seen.has(cur.id)) {
      seen.add(cur.id);
      cur = byId.get(cur.reply_to);
    }
    return cur;
  };
  const threads = [];
  const index = new Map();
  for (const c of list) {
    const root = rootOf(c);
    if (root === c) {
      const thread = { comment: c, replies: [] };
      threads.push(thread);
      index.set(c.id, thread);
    } else {
      index.get(root.id)?.replies.push(c);
    }
  }
  return threads;
}

/**
 * Orders threaded comments for display:
 * - "default": chronological root order (oldest first, natural reading order).
 * - "latest": newest activity first (max timestamp of root or its replies, descending).
 */
export function sortCommentThreads(threads, sort = "default") {
  const list = Array.isArray(threads) ? threads.slice() : [];
  if (sort !== "latest" || list.length <= 1) return list;
  const latestOf = (thread) => {
    let bestTime = String(thread?.comment?.created_at || "");
    let bestId = Number(thread?.comment?.id) || 0;
    for (const r of thread?.replies || []) {
      const rt = String(r?.created_at || "");
      const rid = Number(r?.id) || 0;
      if (rt > bestTime || (rt === bestTime && rid > bestId)) {
        bestTime = rt;
        bestId = rid;
      }
    }
    return { t: bestTime, id: bestId };
  };
  return list.sort((a, b) => {
    const la = latestOf(a);
    const lb = latestOf(b);
    if (la.t !== lb.t) return lb.t < la.t ? -1 : 1;
    return lb.id - la.id;
  });
}

/**
 * Author label: "agent:codex" -> "codex", or the server's
 * "Person/SessionShortName" (author_label); people keep their username.
 */
export function authorName(comment = {}) {
  const author = String(comment.author || "");
  if (author.startsWith("agent:") && comment.author_label) return String(comment.author_label);
  if (author.startsWith("agent:")) return author.slice(6);
  return author;
}

/** Long comments start folded ("展开"): many characters or many lines. */
export const LONG_COMMENT_CHARS = 600;
export const LONG_COMMENT_LINES = 10;
export function isLongComment(body = "") {
  const text = String(body || "");
  return text.length > LONG_COMMENT_CHARS || text.split("\n").length > LONG_COMMENT_LINES;
}

/** The body of a reply sent from the comment box: trimmed, with reply_to. */
export function replyPayload(comment = {}, text = "") {
  const body = String(text || "").trim();
  if (!body || comment.id == null) return null;
  return { body, kind: "comment", reply_to: comment.id };
}

/** A one-line plain-text excerpt of Markdown (for "Your comment: …" quotes). */
export function plainExcerpt(markdown = "", max = 140) {
  const text = String(markdown || "")
    .replace(/```[\s\S]*?(```|$)/g, " ")
    .replace(/\[\[([^\]]+)\]\]/g, "$1")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/^\s{0,3}(#{1,6}\s+|[-*+]\s+|\d+[.)]\s+|>\s?)/gm, "")
    .replace(/(\*\*|__|\*|_|~~|`)/g, "")
    .replace(/\s+/g, " ")
    .trim();
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}

/**
 * A reply notice as one line (Needs you): who replied, on which node, and
 * the start of the reply flattened to one line.
 */
export function replyNotice(reply = {}, max = 90) {
  const author = String(reply.author || "");
  const agent = author.startsWith("agent:");
  const labelled = agent && Boolean(reply.author_label);
  return {
    // An agent by its session label ("ana/Fonts", agent_labels.go).
    who: (labelled && reply.author_label) || reply.author_name || (agent ? author.slice(6) : author),
    // The session ids beside the label (components.js agentNameEl), or null.
    row: labelled ? { session: reply.session || "", agent_session: reply.agent_session || "" } : null,
    agent,
    uid: reply.uid || "",
    title: reply.title || "",
    excerpt: plainExcerpt(reply.body || "", max),
  };
}

/**
 * Computes the next height for a bottom-docked comment textarea whose resize
 * handle sits along its TOP edge (T-0408). Dragging the handle UP (negative
 * deltaY) expands the composer upward; dragging DOWN (positive deltaY) shrinks
 * it downward, matching natural visual direction.
 */
export function computeDockedComposerHeight({
  startHeight = 64,
  deltaY = 0,
  minHeight = 44,
  maxHeight = 420,
} = {}) {
  const lo = Math.max(24, Number.isFinite(minHeight) ? Math.round(minHeight) : 44);
  const hi = Math.max(lo, Number.isFinite(maxHeight) ? Math.round(maxHeight) : 420);
  const base = Number.isFinite(startHeight) ? startHeight : lo;
  const dy = Number.isFinite(deltaY) ? deltaY : 0;
  return Math.max(lo, Math.min(hi, Math.round(base - dy)));
}
