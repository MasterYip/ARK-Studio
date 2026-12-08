// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Simple Feed AI search markdown helpers, view-state memory across repaints, scroll anchors, and needs keys.
import { str } from "./feed-storage.js";

export function normalizeAiSearchMarkdown(raw) {
  if (!raw) return "";
  const transformSegment = (seg) => seg
    // Convert [[prj_xxx/C-0059]] or [[T-0273]] into [C-0059](prj_xxx/C-0059) / [T-0273](T-0273).
    .replace(/\[\[(?:([A-Za-z0-9_.-]+)\/)?([A-Za-z]{1,6}-\d{1,8})\]\]/g, (_m, proj, uid) => {
      const upperUid = uid.toUpperCase();
      const ref = proj && /^prj_[A-Za-z0-9]+$/.test(proj) ? `${proj}/${upperUid}` : upperUid;
      return `[${upperUid}](${ref})`;
    })
    // Convert [label](unit:T-0273) or [label](unit:prj_xxx/C-0059) into Web-compatible unit hrefs.
    .replace(/\[([^\]\n]+)\]\(unit:(?:([A-Za-z0-9_.-]+)\/)?([A-Za-z]{1,6}-\d{1,8})\)/gi, (_m, label, proj, uid) => {
      const upperUid = uid.toUpperCase();
      const ref = proj && /^prj_[A-Za-z0-9]+$/.test(proj) ? `${proj}/${upperUid}` : upperUid;
      return `[${label}](${ref})`;
    });
  return String(raw)
    .split(/(```[\s\S]*?(?:```|$)|`[^`\n]+`)/g)
    .map((part, idx) => ((idx & 1) === 1 ? part : transformSegment(part)))
    .join("");
}

/**
 * Clamps long AI markdown answers cleanly on a line/sentence/word boundary
 * while closing odd code fences, inline backticks, or `**` bold markers.
 */
export function clampAiMarkdown(md, maxChars = 360) {
  if (!md) return "";
  const text = String(md);
  if (maxChars <= 0 || text.length <= maxChars) return text;
  let cut = text.lastIndexOf("\n", maxChars);
  if (cut < maxChars / 2) {
    let sentCut = -1;
    for (const mark of ["。", "！", "？", ". "]) {
      const idx = text.lastIndexOf(mark, maxChars);
      if (idx > sentCut) sentCut = idx + mark.length;
    }
    if (sentCut > maxChars / 2 && sentCut <= maxChars + 1) cut = sentCut;
  }
  if (cut < maxChars / 2) {
    cut = text.lastIndexOf(" ", maxChars);
  }
  if (cut < maxChars / 3) {
    cut = maxChars;
  }
  if (cut > 0 && cut < text.length) {
    const prev = text.charCodeAt(cut - 1);
    if (prev >= 0xd800 && prev <= 0xdbff) cut -= 1;
  }
  let sub = text.slice(0, cut).trimEnd();
  const fenceMatches = sub.match(/```/g);
  const inFence = Boolean(fenceMatches && (fenceMatches.length & 1) === 1);
  if (inFence) {
    sub = `${sub}\n\`\`\``;
  } else {
    const outsideFences = sub.replace(/```[\s\S]*?```/g, "");
    let backticks = 0;
    for (let i = 0; i < outsideFences.length; i += 1) {
      if (outsideFences[i] === "`") backticks += 1;
    }
    if ((backticks & 1) === 1) sub = `${sub}\``;

    const proseOnly = sub
      .replace(/```[\s\S]*?```/g, "")
      .replace(/`[^`]*`/g, "");
    let boldCount = 0;
    for (let idx = 0; (idx = proseOnly.indexOf("**", idx)) >= 0; idx += 2) boldCount += 1;
    if ((boldCount & 1) === 1) sub = `${sub}**`;
  }
  return inFence ? `${sub}\n…` : `${sub}…`;
}

// ------------------------------------------------- view memory across a repaint
// The feed survives live updates: a card the person expanded stays expanded and
// the card at the top of the feed stays at the top, even when rows appear above
// it (a new Needs you card) or an expanded card grows.  All of it is pure so the
// layout arithmetic is testable without a DOM.

/** Key of a feed's remembered view state: one per layout file + scope + project. */
export function simpleFeedViewStateKey({ layoutKey = "", scope = "project", projectId = "" } = {}) {
  return `${layoutKey || ""}|${scope === "project" ? "project" : "all"}|${projectId || ""}`;
}

/**
 * The state of a feed view, kept in a bounded module-level registry so a
 * recreated feed (renderRoute clears the page) opens as the person left it:
 * expanded cards, fetched units, pinned channel order and waterfall columns.
 * Least recently used entries fall out once `limit` is reached.
 */
export function rememberSimpleFeedViewState(registry, key, create, { limit = 8 } = {}) {
  if (!registry || typeof registry.get !== "function") throw new TypeError("registry must be a Map");
  let state = registry.get(key);
  if (state) registry.delete(key);
  else state = typeof create === "function" ? create() : {};
  registry.set(key, state);
  const max = Math.max(1, Number(limit) || 8);
  while (registry.size > max) {
    const oldest = registry.keys().next().value;
    if (oldest === key) break;
    registry.delete(oldest);
  }
  return state;
}

/**
 * The card at the top of the feed before a repaint: the first row that is
 * visible inside the scroller, with its offset from the scroller's top.
 * rows: [{ key, top, height }] in document order (absolute viewport tops are
 * fine — `boxTop` is the scroller's own top, 0 for the window).
 */
export function captureFeedAnchor(rows, { boxTop = 0 } = {}) {
  if (!Array.isArray(rows)) return null;
  const base = Number(boxTop) || 0;
  for (const row of rows) {
    if (!row || !row.key) continue;
    const top = Number(row.top);
    const height = Number(row.height);
    if (!Number.isFinite(top) || !Number.isFinite(height) || height <= 0) continue;
    if (top + height <= base + 1) continue; // scrolled past
    return { key: String(row.key), offset: top - base };
  }
  return null;
}

/** How far scrollTop must move to put the anchor card back at its offset. */
export function feedAnchorDelta(anchor, rect, { boxTop = 0, tolerance = 1 } = {}) {
  if (!anchor || !anchor.key || !rect) return null;
  const top = Number(rect.top);
  if (!Number.isFinite(top)) return null;
  const delta = top - (Number(boxTop) || 0) - (Number(anchor.offset) || 0);
  return Math.abs(delta) < (Number(tolerance) || 0) ? 0 : delta;
}

/**
 * scrollTop after a repaint: the remembered card moved back into place, or —
 * when that card is gone — the position the scroller had before the repaint.
 * null means "leave the scroller alone".
 */
export function restoreFeedScrollTop({ anchor = null, rect = null, boxTop = 0, currentTop = 0, fallbackTop = null } = {}) {
  const delta = feedAnchorDelta(anchor, rect, { boxTop });
  if (delta != null) {
    const cur = Number(currentTop);
    return (Number.isFinite(cur) ? cur : 0) + delta;
  }
  const fallback = Number(fallbackTop);
  return fallbackTop == null || !Number.isFinite(fallback) ? null : fallback;
}

const VALID_NEEDS_KEY_RE = /^(?:u:.+|a:.+|c:\d+|m:\d+|am:\d+|rgm:\d+|op:\d+|rg:RG-\d+)$/;

/** Mirrors server store.ValidNeedsKey: `u:<uid>`, `a:<uid>`, `c:<id>`, `m:<id>`, `am:<id>`, `rgm:<id>`, `op:<id>`, or `rg:RG-<n>` (<= 120 chars). */
export function isValidNeedsKey(key) {
  return typeof key === "string" && key.length <= 120 && VALID_NEEDS_KEY_RE.test(key);
}

/**
 * Returns server-valid Needs-you seen keys (`u:`, `a:`, `c:`, `rg:`) for a parsed
 * Simple Feed item. Non-Needs-you cards (`setup`, `session`, `preview_only`) return `[]`.
 */
export function needsKeysForFeedItem(item, { cardKeysFn = null } = {}) {
  if (!item) return [];
  if (item.kind === "node" || item.targetKind === "setup" || item.targetKind === "session" || item.targetKind === "preview_only") {
    return [];
  }
  const out = [];
  const push = (k) => {
    if (isValidNeedsKey(k) && !out.includes(k)) out.push(k);
  };
  if (item.targetKind === "review_group") {
    const raw = item.rawItem || { kind: "review_group", id: item.reviewGroupId, members: item.members || [] };
    if (typeof cardKeysFn === "function") {
      for (const k of cardKeysFn(raw) || []) push(k);
    }
    if (!out.length) {
      const rg = String(item.reviewGroupId || "").trim();
      if (rg) push(rg.startsWith("rg:") ? rg : `rg:${rg}`);
      for (const m of item.members || []) {
        const muid = String(m?.uid || "").trim();
        if (muid) push(muid.startsWith("u:") ? muid : `u:${muid}`);
      }
    }
    return out;
  }
  if (item.kind === "comment") {
    const rk = String(item.replyKey || "").trim();
    if (isValidNeedsKey(rk)) {
      push(rk);
    } else if (/^\d+$/.test(rk)) {
      push(`c:${rk}`);
    } else if (item.replyId != null && /^\d+$/.test(String(item.replyId).trim())) {
      push(`c:${String(item.replyId).trim()}`);
    }
    return out;
  }
  if (item.kind === "assigned") {
    const ak = String(item.assignedKey || "").trim();
    if (isValidNeedsKey(ak)) {
      push(ak);
    } else if (item.unitUid) {
      const uid = String(item.unitUid).trim();
      push(uid.startsWith("a:") ? uid : `a:${uid}`);
    }
    return out;
  }
  const uid = String(item.unitUid || "").trim();
  if (uid) push(uid.startsWith("u:") ? uid : `u:${uid}`);
  return out;
}
