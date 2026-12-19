// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Simple Feed ranking, channel counts, smart fuzzy search, AI markdown helpers, and scroll memory.
import {
  COMMENT_SUB_CHANNELS, KIND_PRIORITY, NO_ASSIGNEE_VALUE, NO_BRANCH_VALUE,
  SIMPLE_FEED_CHANNELS, commentSubKind, firstNonEmpty, foldExcerpt,
  isCriticalImportance, isHighImportance, isReviewableKind, normalizeImportance,
  parseTimestampMs, str,
} from "./feed-storage.js";
import { extractBranches, matchesAssignee, matchesBranch } from "./feed-media.js";
import { matchesMarkerFilter } from "../bookmarks-model.js";

export function recommendScore(item, nowMs = Date.now()) {
  if (!item) return 0;
  let score = 0;

  if (item.importance === "P0" || item.importance === "critical") score += 50;
  else if (item.importance === "P1" || item.importance === "high") score += 30;
  if (item.overdue || item.blocked) score += 25;

  switch (item.kind) {
    case "decision": score += 35; break;
    case "approval": score += 30; break;
    case "acceptance": score += 28; break;
    case "comment": score += 26; break;
    case "assigned": score += 20; break;
    case "session": {
      const st = String(item.status || "").toLowerCase();
      if (["running", "waiting", "active", "waiting_user"].includes(st)) score += 22;
      break;
    }
    case "delivery": score += 12; break;
    default: break;
  }

  if (item.unread) score += 32;

  const ts = parseTimestampMs(item.updatedAt);
  if (ts > 0) {
    const ageMs = Math.max(0, nowMs - ts);
    if (ageMs < 3_600_000) score += 35;
    else if (ageMs < 6 * 3_600_000) score += 25;
    else if (ageMs < 24 * 3_600_000) score += 16;
    else if (ageMs < 72 * 3_600_000) score += 8;
    else if (ageMs < 7 * 24 * 3_600_000) score += 3;
  }

  score += Math.min((Number(item.commentCount) || 0) * 2, 10);
  if (item.media?.length) score += 4;
  return score;
}

/** Authentic Zhihu 「热榜」 ranking score. */
export function hotScore(item, nowMs = Date.now()) {
  if (!item) return 0;
  let score = 0;
  score += (Number(item.commentCount) || 0) * 14;
  score += (Number(item.round) || 0) * 10;
  if (isReviewableKind(item.kind)) score += 30;
  if (isHighImportance(item)) {
    score += 25;
    if (isCriticalImportance(item)) score += 10;
  }
  if (item.unread) score += 24;

  const ts = parseTimestampMs(item.updatedAt);
  if (ts > 0) {
    const ageMs = Math.max(0, nowMs - ts);
    if (ageMs < 3_600_000) score += 24;
    else if (ageMs < 6 * 3_600_000) score += 18;
    else if (ageMs < 24 * 3_600_000) score += 12;
    else if (ageMs < 72 * 3_600_000) score += 6;
    else if (ageMs < 7 * 24 * 3_600_000) score += 2;
  }

  if (item.media?.length) score += 10;
  if ((Number(item.pendingCount) || 0) > 1) score += Math.min(item.pendingCount * 3, 12);
  return score;
}

export function hotHeatValue(item, nowMs = Date.now()) {
  return Math.max(12, hotScore(item, nowMs));
}

export function matchesChannel(item, channel) {
  if (!item) return false;
  // What the person's own Assistant handled stays where it waited (T-0717).
  if (item.byAssistant) {
    return channel === "all" || channel === (item.noticeAction === "decided" ? "decision" : item.reviewKind === "approval" ? "approval" : "acceptance");
  }
  const isComment = Boolean(commentSubKind(item));
  if (channel === "comment") return isComment;
  // Isolate comment items strictly inside the Comment channel.
  if (isComment) return false;
  if (channel === "all") return item.kind !== "session" && item.kind !== "node";
  if (channel === "hot") return isReviewableKind(item.kind);
  if (channel === "acceptance") return item.kind === "acceptance" || item.kind === "delivery";
  if (channel === "assigned") return item.kind === "assigned" || Boolean(item.groups?.includes("assigned"));
  return item.kind === channel;
}

/** Count unread matching items per sub-tab inside the Comment channel. */
export function commentSubUnreadCounts(items, { projectIds = null, branch = "", assignee = "", marker = "", query = "" } = {}) {
  const counts = { all: 0, reply: 0, mention: 0, waiting: 0 };
  if (!Array.isArray(items) || !items.length) return counts;
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const hasQuery = Boolean(String(query || "").trim());
  for (const it of items) {
    if (!it || !it.unread) continue;
    const sub = commentSubKind(it);
    if (!sub) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesBranch(it, branch)) continue;
    if (!matchesAssignee(it, assignee)) continue;
    if (marker && !matchesMarkerFilter(it.tags, marker)) continue;
    if (hasQuery && searchMatchScore(it, query) <= 0) continue;
    counts.all += 1;
    counts[sub] = (counts[sub] || 0) + 1;
  }
  return counts;
}

/** Count matching items per sub-tab inside the Comment channel. */
export function commentSubCounts(items, { projectIds = null, branch = "", assignee = "", marker = "", query = "" } = {}) {
  const counts = { all: 0, reply: 0, mention: 0, waiting: 0 };
  if (!Array.isArray(items) || !items.length) return counts;
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const hasQuery = Boolean(String(query || "").trim());
  for (const it of items) {
    if (!it) continue;
    const sub = commentSubKind(it);
    if (!sub) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesBranch(it, branch)) continue;
    if (!matchesAssignee(it, assignee)) continue;
    if (marker && !matchesMarkerFilter(it.tags, marker)) continue;
    if (hasQuery && searchMatchScore(it, query) <= 0) continue;
    counts.all += 1;
    counts[sub] = (counts[sub] || 0) + 1;
  }
  return counts;
}

/** Returns all unread items matching a channel (and comment sub-tab) under the active filters. */
export function unreadItemsInChannel(items, {
  projectIds = null,
  channel = "all",
  commentSub = "all",
  branch = "",
  assignee = "",
  marker = "",
  query = "",
} = {}) {
  if (!Array.isArray(items) || !items.length) return [];
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const ch = SIMPLE_FEED_CHANNELS.includes(channel) ? channel : "all";
  const sub = COMMENT_SUB_CHANNELS.includes(commentSub) ? commentSub : "all";
  const hasQuery = Boolean(String(query || "").trim());
  return items.filter((it) => {
    if (!it || !it.unread) return false;
    if (projSet && !projSet.has(it.projectId)) return false;
    if (!matchesBranch(it, branch)) return false;
    if (!matchesAssignee(it, assignee)) return false;
    if (marker && !matchesMarkerFilter(it.tags, marker)) return false;
    if (!matchesChannel(it, ch)) return false;
    if (ch === "comment" && sub !== "all" && commentSubKind(it) !== sub) return false;
    if (hasQuery && searchMatchScore(it, query) <= 0) return false;
    return true;
  });
}

/** Count unread matching items per channel for orange vs grey tab bubbles. */
export function channelUnreadCounts(items, { projectIds = null, branch = "", assignee = "", marker = "", query = "" } = {}) {
  const counts = {};
  for (const ch of SIMPLE_FEED_CHANNELS) counts[ch] = 0;
  if (!Array.isArray(items) || !items.length) return counts;
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const hasQuery = Boolean(String(query || "").trim());
  for (const it of items) {
    if (!it || !it.unread) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesBranch(it, branch)) continue;
    if (!matchesAssignee(it, assignee)) continue;
    if (marker && !matchesMarkerFilter(it.tags, marker)) continue;
    if (hasQuery && searchMatchScore(it, query) <= 0) continue;
    for (const ch of SIMPLE_FEED_CHANNELS) {
      if (matchesChannel(it, ch)) counts[ch] += 1;
    }
  }
  return counts;
}

/** Count matching items per channel for tab badges. */
export function channelCounts(items, { projectIds = null, branch = "", assignee = "", marker = "", query = "" } = {}) {
  const counts = {};
  for (const ch of SIMPLE_FEED_CHANNELS) counts[ch] = 0;
  if (!Array.isArray(items) || !items.length) return counts;
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const hasQuery = Boolean(String(query || "").trim());
  for (const it of items) {
    if (!it) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesBranch(it, branch)) continue;
    if (!matchesAssignee(it, assignee)) continue;
    if (marker && !matchesMarkerFilter(it.tags, marker)) continue;
    if (hasQuery && searchMatchScore(it, query) <= 0) continue;
    for (const ch of SIMPLE_FEED_CHANNELS) {
      if (matchesChannel(it, ch)) counts[ch] += 1;
    }
  }
  return counts;
}

// ------------------------------------------------ Smart Fuzzy Search & Ranking
const WORD_BOUNDARY_RE = /[\s/_\-.:,，。、（）()【】[\]·#]/;
const CJK_CHAR_RE = /[\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af]/;
const CJK_TO_ASCII_RE = /([\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af])([a-z0-9])/g;
const ASCII_TO_CJK_RE = /([a-z0-9])([\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uac00-\ud7af])/g;

function foldSearchText(raw) {
  return String(raw || "")
    .replace(/[！-～]/g, (ch) => String.fromCharCode(ch.charCodeAt(0) - 0xFEE0))
    .replace(/　/g, " ")
    .toLowerCase()
    .replace(/\s+/g, " ")
    .trim();
}

/**
 * Splits a user query into deduplicated search terms across whitespace,
 * separator punctuation, and CJK/ASCII script boundaries while preserving
 * single ASCII identifier connectors (e.g. `T-0341`, `branch:search`, `kv_v4`).
 */
export function tokenizeSearchQuery(raw) {
  const folded = foldSearchText(raw);
  if (!folded) return [];
  const separated = folded
    .replace(CJK_TO_ASCII_RE, "$1 $2")
    .replace(ASCII_TO_CJK_RE, "$1 $2")
    .replace(/[^\p{L}\p{N}_.:-]+/gu, " ")
    .replace(/[-_:.]{2,}/g, " ")
    .replace(/(^|[^a-z0-9])[-_:.]+/g, "$1 ")
    .replace(/[-_:.]+($|[^a-z0-9])/g, " $1")
    .trim();
  if (!separated) return [];
  const seen = new Set();
  const out = [];
  for (const tok of separated.split(/\s+/)) {
    if (!tok || seen.has(tok)) continue;
    seen.add(tok);
    out.push(tok);
  }
  return out;
}

function compactSearchText(folded) {
  return folded.replace(/[\s/_\-.:,，。、（）()【】[\]·#]+/g, "");
}

function normalizedUidCompact(raw) {
  const c = compactSearchText(foldSearchText(raw));
  // Normalize "f0003" -> "f3" so both "F-0003" and "f3" align cleanly.
  return c.replace(/^([a-z]+)0+(\d+)$/, "$1$2");
}

function bigramDice(a, b) {
  if (!a || !b || a.length < 2 || b.length < 2) return 0;
  const mapA = new Map();
  for (let i = 0; i < a.length - 1; i += 1) {
    const g = a.slice(i, i + 2);
    mapA.set(g, (mapA.get(g) || 0) + 1);
  }
  let common = 0;
  for (let i = 0; i < b.length - 1; i += 1) {
    const g = b.slice(i, i + 2);
    const n = mapA.get(g) || 0;
    if (n > 0) {
      common += 1;
      mapA.set(g, n - 1);
    }
  }
  return (2 * common) / ((a.length - 1) + (b.length - 1));
}

function editDistanceAtMostOne(a, b) {
  if (Math.abs(a.length - b.length) > 1) return false;
  let i = 0;
  let j = 0;
  let edits = 0;
  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      i += 1;
      j += 1;
      continue;
    }
    edits += 1;
    if (edits > 1) return false;
    // Allow adjacent transposition (e.g. "质材" <-> "材质" or "teh" <-> "the")
    if (i + 1 < a.length && j + 1 < b.length && a[i] === b[j + 1] && a[i + 1] === b[j]) {
      i += 2;
      j += 2;
      continue;
    }
    if (a.length > b.length) i += 1;
    else if (b.length > a.length) j += 1;
    else { i += 1; j += 1; }
  }
  if (i < a.length || j < b.length) edits += 1;
  return edits <= 1;
}

/**
 * Scores how well a single normalized query token matches `rawField` in [0, 1].
 * Supports exact, prefix, substring, compact/UID, ordered subsequence, and
 * 1-edit / bigram typo tolerance for both CJK and Latin queries.
 */
export function fuzzyTextScore(rawField, rawQuery) {
  const field = foldSearchText(rawField);
  const query = foldSearchText(rawQuery);
  if (!field || !query) return 0;
  if (field === query) return 1.0;
  if (field.startsWith(query)) return 0.94;

  const idx = field.indexOf(query);
  if (idx >= 0) {
    const atBoundary = idx === 0 || WORD_BOUNDARY_RE.test(field[idx - 1]);
    const posBonus = Math.max(0, 0.05 * (1 - idx / Math.max(field.length, 1)));
    return (atBoundary ? 0.86 : 0.78) + posBonus;
  }

  const fCompact = compactSearchText(field);
  const qCompact = compactSearchText(query);
  if (!qCompact) return 0;
  if (fCompact === qCompact) return 0.96;
  const cIdx = fCompact.indexOf(qCompact);
  if (cIdx >= 0) {
    return 0.82 + Math.max(0, 0.04 * (1 - cIdx / Math.max(fCompact.length, 1)));
  }

  // Ordered subsequence fuzzy match (requires >= 2 chars so single-letter noise doesn't trigger).
  if (qCompact.length >= 2) {
    let qi = 0;
    let firstPos = -1;
    let lastPos = -1;
    let consecutive = 0;
    let boundaryHits = 0;
    let prevMatch = -2;
    for (let fi = 0; fi < field.length && qi < qCompact.length; fi += 1) {
      if (field[fi] === qCompact[qi]) {
        if (firstPos < 0) firstPos = fi;
        lastPos = fi;
        if (fi === prevMatch + 1) consecutive += 1;
        if (fi === 0 || WORD_BOUNDARY_RE.test(field[fi - 1])) boundaryHits += 1;
        prevMatch = fi;
        qi += 1;
      }
    }
    if (qi === qCompact.length) {
      const span = Math.max(1, lastPos - firstPos + 1);
      const density = qCompact.length / span;
      // Reject overly scattered accidental subsequence matches in long paragraphs.
      const minDensity = qCompact.length <= 2 ? 0.34 : 0.16;
      if (density >= minDensity) {
        const contiguity = consecutive / Math.max(1, qCompact.length - 1);
        const boundaryRatio = boundaryHits / qCompact.length;
        return Math.min(0.74, 0.34 + density * 0.24 + contiguity * 0.12 + boundaryRatio * 0.08);
      }
    }
  }

  // Typo / transposition tolerance for words >= 3 chars (Latin) or >= 2 chars (CJK swap).
  if (qCompact.length >= 3) {
    const words = field.split(/[\s/_\-.:,，。、（）()【】[\]·#]+/).filter(Boolean);
    let bestTypo = 0;
    for (const w of words) {
      if (w.length < 3 || Math.abs(w.length - qCompact.length) > 2) continue;
      if (editDistanceAtMostOne(w, qCompact)) {
        bestTypo = Math.max(bestTypo, 0.64);
      } else if (qCompact.length >= 4 && w.length >= 4) {
        const dice = bigramDice(w, qCompact);
        if (dice >= 0.62) bestTypo = Math.max(bestTypo, 0.42 + dice * 0.22);
      }
    }
    if (bestTypo > 0) return bestTypo;
  } else if (qCompact.length === 2 && /[^\x00-\x7f]/.test(qCompact)) {
    // Adjacent CJK 2-char transposition (e.g. "质材" matches "材质").
    const swapped = qCompact[1] + qCompact[0];
    if (fCompact.includes(swapped)) return 0.56;
  }

  return 0;
}

/**
 * Pure relevance score (>= 0) of a feed item against a user search query.
 * Weighs UID > title > reviewNote > branches > author/assignee/project > excerpt/body,
 * supporting multi-term queries and fuzzy matching.
 */
export function searchMatchScore(item, query) {
  const qFold = foldSearchText(query);
  if (!item || !qFold) return 0;

  const qCompact = compactSearchText(qFold);
  const qUidNorm = normalizedUidCompact(qFold);
  const uidText = [item.unitUid, item.uid].filter(Boolean).join(" ");
  const titleText = String(item.title || "");
  const reviewNoteText = String(item.reviewNote || "");
  const branchText = Array.isArray(item.branches) ? item.branches.join(" ") : "";
  const tagText = Array.isArray(item.tags) ? item.tags.join(" ") : "";
  const peopleText = [item.assignee, item.authorLabel, item.authorUser, item.projectName].filter(Boolean).join(" ");
  const metaText = [item.unitType, item.status].filter(Boolean).join(" ");
  const bodyText = [item.excerpt, item.bodyText, item.searchBody, item.kind].filter(Boolean).join(" ");

  const scoreSingleTerm = (term) => {
    let best = 0;
    if (uidText) {
      const termUid = normalizedUidCompact(term);
      const uNorm = normalizedUidCompact(item.unitUid || item.uid || "");
      const numMatch = /^[a-z]+0*(\d+)$/.exec(uNorm);
      const termNum = /^\d{1,6}$/.test(term) ? String(Number(term)) : "";
      if (termUid && uNorm && uNorm === termUid) {
        best = Math.max(best, 960);
      } else if (termNum && numMatch && numMatch[1] === termNum) {
        best = Math.max(best, 915);
      } else {
        const s = fuzzyTextScore(uidText, term);
        if (s > 0) best = Math.max(best, s * 800);
      }
    }
    const titleScore = fuzzyTextScore(titleText, term);
    if (titleScore > 0) best = Math.max(best, titleScore * 680);

    const noteScore = fuzzyTextScore(reviewNoteText, term);
    if (noteScore > 0) best = Math.max(best, noteScore * 420);

    const branchScore = fuzzyTextScore(branchText, term);
    if (branchScore > 0) best = Math.max(best, branchScore * 380);

    const tagScore = fuzzyTextScore(tagText, term);
    if (tagScore > 0) best = Math.max(best, tagScore * 360);

    const peopleScore = fuzzyTextScore(peopleText, term);
    if (peopleScore > 0) best = Math.max(best, peopleScore * 340);

    const metaScore = fuzzyTextScore(metaText, term);
    if (metaScore > 0) best = Math.max(best, metaScore * 320);

    const bodyScore = fuzzyTextScore(bodyText, term);
    if (bodyScore > 0) best = Math.max(best, bodyScore * 200);

    return best;
  };

  // Full-phrase score first, then multi-term scoring with all-terms priority and partial-term fallback.
  const phraseScore = scoreSingleTerm(qFold);
  const terms = tokenizeSearchQuery(qFold);
  if (terms.length <= 1) {
    // Also allow pure numeric UID lookup like "0003" -> "F-0003"
    if (phraseScore <= 0 && /^\d{1,6}$/.test(qCompact) && qUidNorm) {
      const uNum = String(item.unitUid || item.uid || "").toLowerCase();
      if (uNum.endsWith(`-${qCompact}`) || uNum.includes(qCompact)) return 520;
    }
    return phraseScore;
  }

  let matchedCount = 0;
  let sumScores = 0;
  let hasCleanPartial = false;
  for (const term of terms) {
    const s = scoreSingleTerm(term);
    if (s > 0) {
      matchedCount += 1;
      sumScores += s;
      if (s >= 140 && (term.length >= 2 || CJK_CHAR_RE.test(term))) hasCleanPartial = true;
    }
  }
  if (matchedCount === 0 && phraseScore <= 0) return 0;

  const avg = matchedCount ? (sumScores / terms.length) : 0;
  if (matchedCount === terms.length) {
    const phraseBonus = phraseScore > 0 ? Math.min(120, phraseScore * 0.15) : 0;
    return Math.max(phraseScore + 120, avg + 380 + phraseBonus);
  }

  const majority = Math.ceil(terms.length * 0.65);
  if (matchedCount < majority && !hasCleanPartial && phraseScore <= 0) return 0;
  const coverage = matchedCount / terms.length;
  // Cap partial-term fallback strictly below all-terms-matched items even after max activity boost.
  const partialScore = Math.min(280, avg * (0.4 + 0.4 * coverage));
  return Math.max(phraseScore, partialScore);
}

/**
 * Composite search ranking metric combining text match relevance (primary) with
 * heat / activity / importance / freshness (secondary boost gated by relevance
 * so strong matches always outrank weak fuzzy hits on hot items).
 */
export function searchRankScore(item, query, nowMs = Date.now()) {
  const trimmed = String(query || "").trim();
  if (!item || !trimmed) return 0;
  let relevance = searchMatchScore(item, trimmed);
  const remoteQuery = String(item.remoteMatchedQuery || "").trim();
  const isRemoteMatch = remoteQuery
    ? remoteQuery.toLowerCase() === trimmed.toLowerCase()
    : item.serverMatch === true;
  const heat = hotScore(item, nowMs);
  const rec = recommendScore(item, nowMs);
  const activityBoost = Math.min(140, heat * 0.45 + rec * 0.28);

  // Preserve server relevance order for upgraded /api/units?q= hits whose full body is omitted from slim excerpts.
  if (isRemoteMatch && Number.isFinite(item.serverRank) && item.serverRank >= 0) {
    const serverFloor = 120 + (140 / (1 + item.serverRank * 0.15));
    if (relevance < serverFloor) {
      return serverFloor + Math.min(0.25, (relevance * 0.0004) + (activityBoost * 0.001));
    }
  }

  if (relevance <= 0) {
    if (!isRemoteMatch) return 0;
    relevance = 120;
  }
  const relevanceGate = Math.min(1, relevance / 180);
  return relevance + activityBoost * relevanceGate;
}

export function filterFeedItems(items, {
  projectIds = null,
  channel = "all",
  commentSub = "all",
  branch = "",
  assignee = "",
  marker = "",
  query = "",
  nowMs = Date.now(),
} = {}) {
  if (!Array.isArray(items) || !items.length) return [];
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const ch = SIMPLE_FEED_CHANNELS.includes(channel) ? channel : "all";
  const sub = COMMENT_SUB_CHANNELS.includes(commentSub) ? commentSub : "all";
  const hasQuery = Boolean(String(query || "").trim());

  const out = items.filter((it) => {
    if (!it) return false;
    if (projSet && !projSet.has(it.projectId)) return false;
    if (!matchesBranch(it, branch)) return false;
    if (!matchesAssignee(it, assignee)) return false;
    if (marker && !matchesMarkerFilter(it.tags, marker)) return false;
    if (!matchesChannel(it, ch)) return false;
    if (ch === "comment" && sub !== "all" && commentSubKind(it) !== sub) return false;
    if (hasQuery && searchMatchScore(it, query) <= 0) return false;
    return true;
  });

  if (hasQuery) {
    const scoreMap = new Map(out.map((it) => [it, searchRankScore(it, query, nowMs)]));
    out.sort((a, b) => ((scoreMap.get(b) || 0) - (scoreMap.get(a) || 0))
      || (hotScore(b, nowMs) - hotScore(a, nowMs))
      || (parseTimestampMs(b.updatedAt) - parseTimestampMs(a.updatedAt))
      || a.uid.localeCompare(b.uid));
  } else if (ch === "hot") {
    out.sort((a, b) => (hotScore(b, nowMs) - hotScore(a, nowMs))
      || (parseTimestampMs(b.updatedAt) - parseTimestampMs(a.updatedAt))
      || ((b.commentCount || 0) - (a.commentCount || 0))
      || ((KIND_PRIORITY[b.kind] || 0) - (KIND_PRIORITY[a.kind] || 0)));
  } else if (ch === "all") {
    out.sort((a, b) => (recommendScore(b, nowMs) - recommendScore(a, nowMs))
      || (parseTimestampMs(b.updatedAt) - parseTimestampMs(a.updatedAt))
      || ((KIND_PRIORITY[b.kind] || 0) - (KIND_PRIORITY[a.kind] || 0))
      || a.uid.localeCompare(b.uid));
  } else {
    out.sort((a, b) => (Number(b.unread) - Number(a.unread))
      || (parseTimestampMs(b.updatedAt) - parseTimestampMs(a.updatedAt))
      || ((KIND_PRIORITY[b.kind] || 0) - (KIND_PRIORITY[a.kind] || 0)));
  }
  return out;
}

/**
 * Merges actionable feed items with extra all-nodes unit records, deduplicating
 * by `${projectId}\n${unitUid}` so existing actionable cards in `feedItems`
 * (approval / acceptance / decision / assigned / comment) ALWAYS win over plain
 * `"node"` duplicates while appending all non-duplicate units from `extraNodes`.
 */
export function mergeFeedWithAllNodes(feedItems = [], extraNodes = []) {
  const out = [];
  const seenUnitIndices = new Map();
  const seenStableIndices = new Map();

  const indexPush = (map, key, idx) => {
    const list = map.get(key);
    if (list) list.push(idx);
    else map.set(key, [idx]);
  };

  const carryOverMeta = (indices, node) => {
    if (!indices?.length || !node) return;
    for (const idx of indices) {
      const existing = out[idx];
      if (!existing) continue;
      let patch = null;
      if (!existing.searchBody && node.searchBody) {
        patch = { ...(patch || {}), searchBody: node.searchBody };
      }
      if (!existing.remoteMatchedQuery && node.remoteMatchedQuery) {
        patch = { ...(patch || {}), remoteMatchedQuery: node.remoteMatchedQuery };
      }
      if (existing.serverMatch !== true && node.serverMatch === true) {
        patch = { ...(patch || {}), serverMatch: true };
      }
      if (existing.serverRank == null && Number.isFinite(node.serverRank)) {
        patch = { ...(patch || {}), serverRank: node.serverRank };
      }
      if (patch) out[idx] = { ...existing, ...patch };
    }
  };

  for (const it of feedItems || []) {
    if (!it) continue;
    const idx = out.length;
    out.push(it);
    if (it.unitUid) indexPush(seenUnitIndices, `${it.projectId || ""}\n${it.unitUid}`, idx);
    if (it.stableKey) indexPush(seenStableIndices, it.stableKey, idx);
  }
  for (const node of extraNodes || []) {
    if (!node) continue;
    if (node.unitUid) {
      const uk = `${node.projectId || ""}\n${node.unitUid}`;
      if (seenUnitIndices.has(uk)) {
        carryOverMeta(seenUnitIndices.get(uk), node);
        continue;
      }
      indexPush(seenUnitIndices, uk, out.length);
    }
    if (node.stableKey && seenStableIndices.has(node.stableKey)) {
      carryOverMeta(seenStableIndices.get(node.stableKey), node);
      continue;
    }
    if (node.stableKey) indexPush(seenStableIndices, node.stableKey, out.length);
    out.push(node);
  }
  return out;
}

/**
 * All-nodes search filter & composite ranking: ignores channel, branch,
 * assignee, and commentSub filters; respects `projectIds` only when explicitly
 * provided (e.g. project-scoped Home); filters by `searchMatchScore > 0` and
 * sorts by composite `searchRankScore` -> `hotScore` -> `updatedAt` -> `uid`.
 */
export function filterSearchAllNodes(items, {
  projectIds = null,
  query = "",
  nowMs = Date.now(),
} = {}) {
  if (!Array.isArray(items) || !items.length) return [];
  const trimmed = String(query || "").trim();
  if (!trimmed) return [];
  const projSet = projectIds instanceof Set
    ? (projectIds.size ? projectIds : null)
    : (Array.isArray(projectIds) && projectIds.length ? new Set(projectIds) : null);

  const scored = [];
  for (const it of items) {
    if (!it) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    const rank = searchRankScore(it, trimmed, nowMs);
    if (rank <= 0) continue;
    scored.push({ it, rank });
  }
  scored.sort((a, b) => (b.rank - a.rank)
    || (hotScore(b.it, nowMs) - hotScore(a.it, nowMs))
    || (parseTimestampMs(b.it.updatedAt) - parseTimestampMs(a.it.updatedAt))
    || String(a.it.uid || "").localeCompare(String(b.it.uid || "")));
  return scored.map((x) => x.it);
}

/**
 * Normalizes ARK wikilinks (`[[T-0273]]`, `[[prj_x/C-0059]]`) and `unit:` links
 * into clickable Markdown unit links compatible with Web `richText`.
 */
