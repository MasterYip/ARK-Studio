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

const AI_PHASE_KEY_MAP = {
  thinking: "simple_feed.search.ai_phase_thinking",
  think: "simple_feed.search.ai_phase_thinking",
  reasoning: "simple_feed.search.ai_phase_thinking",
  searching: "simple_feed.search.ai_phase_searching",
  search: "simple_feed.search.ai_phase_searching",
  retrieving: "simple_feed.search.ai_phase_searching",
  lookup: "simple_feed.search.ai_phase_searching",
  indexing: "simple_feed.search.ai_phase_searching",
  answering: "simple_feed.search.ai_phase_answering",
  answer: "simple_feed.search.ai_phase_answering",
  streaming: "simple_feed.search.ai_phase_answering",
  writing: "simple_feed.search.ai_phase_answering",
  generating: "simple_feed.search.ai_phase_answering",
  responding: "simple_feed.search.ai_phase_answering",
  working: "simple_feed.search.ai_phase_working",
  running: "simple_feed.search.ai_phase_working",
  processing: "simple_feed.search.ai_phase_working",
  tool: "simple_feed.search.ai_phase_working",
  tools: "simple_feed.search.ai_phase_working",
};

/** Maps raw backend AI stream phases (e.g. "thinking", "searching", "answering", "working") to localized strings. */
export function localizeAiSearchPhase(rawPhase, translate) {
  const tr = typeof translate === "function" ? translate : (k) => k;
  const raw = String(rawPhase || "").trim();
  if (!raw) return tr("simple_feed.search.ai_thinking");
  const norm = raw.toLowerCase().replace(/[.…\s]+$/g, "");
  const key = AI_PHASE_KEY_MAP[norm];
  return key ? tr(key) : raw;
}

/** Formats AI search elapsed time subtly (e.g. `1400` -> `"1.4s"`). */
export function formatAiElapsed(elapsedMs) {
  const ms = Number(elapsedMs);
  if (!Number.isFinite(ms) || ms < 100) return "";
  return `${(ms / 1000).toFixed(1)}s`;
}

/** Builds a concise AI search prompt compatible with both upgraded (`mode: "search"`) and older servers. */
export function buildAiSearchPrompt(query, lang = "en") {
  const q = String(query || "").trim();
  return lang === "zh"
    ? `请作为 AI 搜索助手，结合 ARK 工作台中的相关节点与进展，简明分点回答：「${q}」，引用节点请标注编号（如 T-xxxx）。`
    : `Act as an AI search assistant. Based on relevant ARK workspace nodes and progress, give a concise bulleted answer for "${q}" and cite node IDs (e.g. T-xxxx).`; // i18n-ignore: bilingual LLM prompt (zh/en)
}

/**
 * Compact sync revision key for a feed item so remote updates detect both brand-new
 * cards and resubmitted review groups (e.g. RG-n returning in round 2 with a newer timestamp).
 */
export function feedItemSyncFingerprint(item) {
  if (!item) return "";
  const round = Number(item.reviewRound ?? item.round ?? item.rawItem?.round ?? item.rawItem?.review_round ?? 0) || 0;
  const since = String(item.since || item.updatedAt || item.rawItem?.opened_at || item.rawItem?.since || "").trim();
  const unread = item.unread ? "1" : "0";
  const status = String(item.status || item.rawItem?.status || "").trim();
  const kind = String(item.kind || "").trim();
  return `${round}|${since}|${unread}|${status}|${kind}`;
}

/**
 * Compares currently displayed reading/waterfall items against a freshly fetched board
 * snapshot and decides whether to auto-apply in place (only when resting at top of feed
 * and not actively typing/searching) or surface a non-disruptive refresh banner while
 * leaving cards and scroll position untouched.
 */
export function analyzeFeedRemoteSync({
  currentItems = [],
  nextItems = [],
  scrollTop = 0,
  topThreshold = 48,
  isTyping = false,
  hasOpenPopover = false,
  isSearching = false,
} = {}) {
  const curList = Array.isArray(currentItems) ? currentItems : [];
  const nxtList = Array.isArray(nextItems) ? nextItems : [];
  const curByKey = new Map();
  for (const it of curList) {
    const key = String(it?.stableKey || "").trim();
    if (!key) continue;
    curByKey.set(key, {
      round: Number(it.reviewRound ?? it.round ?? it.rawItem?.round ?? it.rawItem?.review_round ?? 0) || 0,
      since: String(it.since || it.updatedAt || it.rawItem?.opened_at || it.rawItem?.since || "").trim(),
      fp: feedItemSyncFingerprint(it),
    });
  }
  const nxtKeys = new Set();
  let newCount = 0;
  let updatedCount = 0;
  for (const it of nxtList) {
    const key = String(it?.stableKey || "").trim();
    if (!key) continue;
    nxtKeys.add(key);
    const prev = curByKey.get(key);
    if (!prev) {
      newCount += 1;
      continue;
    }
    const nextRound = Number(it.reviewRound ?? it.round ?? it.rawItem?.round ?? it.rawItem?.review_round ?? 0) || 0;
    const nextSince = String(it.since || it.updatedAt || it.rawItem?.opened_at || it.rawItem?.since || "").trim();
    if (nextRound > prev.round || (nextSince && prev.since && nextSince > prev.since)) {
      newCount += 1;
    } else if (feedItemSyncFingerprint(it) !== prev.fp) {
      updatedCount += 1;
    }
  }
  let removedCount = 0;
  for (const key of curByKey.keys()) {
    if (!nxtKeys.has(key)) removedCount += 1;
  }
  let topChanged = false;
  const checkN = Math.min(3, Math.min(curList.length, nxtList.length));
  for (let i = 0; i < checkN; i += 1) {
    if (String(curList[i]?.stableKey || "").trim() !== String(nxtList[i]?.stableKey || "").trim()) {
      topChanged = true;
      break;
    }
  }
  const hasChanges = newCount > 0 || removedCount > 0 || updatedCount > 0 || topChanged;
  const pos = Number(scrollTop);
  const limit = Number(topThreshold);
  const atTop = (!Number.isFinite(pos) || pos <= (Number.isFinite(limit) ? limit : 48));
  const shouldAutoApply = hasChanges && atTop && !isTyping && !hasOpenPopover && !isSearching;
  const showBanner = hasChanges && !shouldAutoApply && !isSearching;
  return { newCount, updatedCount, removedCount, topChanged, hasChanges, atTop, shouldAutoApply, showBanner };
}

/**
 * Aggregates AI tool calls into a compact 1-line summary bar model so streamed
 * answers appear immediately right below the header without multi-line pill clutter.
 */
export function summarizeAiTools(tools, labelFn, translate) {
  const list = tools instanceof Map ? [...tools.values()] : (Array.isArray(tools) ? tools : []);
  const tr = typeof translate === "function" ? translate : (k) => k;
  const labelOf = typeof labelFn === "function" ? labelFn : (n) => String(n || "tool");
  const total = list.length;
  if (!total) {
    return { total: 0, runningCount: 0, errorCount: 0, hasRunning: false, hasError: false, activeLabel: "", summaryText: "" };
  }
  let runningCount = 0;
  let errorCount = 0;
  let latestRunning = null;
  for (const item of list) {
    if (!item) continue;
    if (item.state === "running") {
      runningCount += 1;
      latestRunning = item;
    } else if (item.ok === false) {
      errorCount += 1;
    }
  }
  const active = latestRunning || list[total - 1];
  const activeLabel = active ? labelOf(active.name) : "";
  const summaryText = runningCount > 0 && activeLabel
    ? tr("simple_feed.search.ai_tools_running", { tool: activeLabel, n: total })
    : tr("simple_feed.search.ai_tools_summary", { n: total });
  return {
    total,
    runningCount,
    errorCount,
    hasRunning: runningCount > 0,
    hasError: errorCount > 0,
    activeLabel,
    summaryText,
  };
}
