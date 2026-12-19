// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Simple Feed constants, layout/filter storage, timestamps, importance, and excerpt helpers.
import { fileExtensionInfo as _fileExtensionInfo } from "../media-ext.js";

export const fileExtensionInfo = _fileExtensionInfo;

export const SIMPLE_FEED_CHANNELS = [
  "all",        // 推荐
  "hot",        // 热榜
  "approval",   // 审批
  "acceptance", // 验收
  "decision",   // 决策
  "assigned",   // 分配给我
  "comment",    // 评论（位于最后，与前面内容隔离）
];

export const COMMENT_SUB_CHANNELS = [
  "all",     // 全部
  "reply",   // 评论回复
  "mention", // @我的
  "waiting", // 等待回答
];

export const SIMPLE_FEED_LAYOUTS = ["reading", "waterfall", "lines"];
export const NO_BRANCH_VALUE = "__none__";
export const NO_ASSIGNEE_VALUE = "__unassigned__";
const LAYOUT_STORAGE_KEY = "ark.simpleFeed.layout.v1";
export const AI_SEARCH_STORAGE_KEY = "ark.simpleFeed.aiSearch.v1";

export const KIND_PRIORITY = {
  decision: 6,
  approval: 5,
  acceptance: 4,
  delivery: 4,
  comment: 3,
  assigned: 2,
  session: 2,
  other: 1,
  node: 0,
};

export const VIDEO_EXT_RE = /\.(mp4|webm|mov|m4v|mkv|ogv)(?:[?#]|$)/i;
export const IMAGE_EXT_RE = /\.(png|jpe?g|gif|webp|avif|svg|bmp)(?:[?#]|$)/i;
export const AUDIO_EXT_RE = /\.(mp3|wav|ogg|m4a|flac|aac|opus)(?:[?#]|$)/i;
export const MD_IMAGE_RE = /!\[([^\]\n]*)\]\(\s*([^)\s]+)\s*\)/g;
export const MD_LINK_RE = /\[([^\]\n]+)\]\(([^)\s]+)\)/g;
export const CODE_FENCE_RE = /```[^\n]*\n?[\s\S]*?```/g;
export const EXPLICIT_ANCHOR_RE = /\s*\{#[A-Za-z0-9_-]+\}/g;
export const REVIEW_ANCHOR_RE = /\b(?:unit:[A-Z]{1,6}-\d+|media:\d+(?:@[0-9:.-]+)?)/g;
export const STANDALONE_MEDIA_RE = /\bmedia:([0-9]{1,18})(?:@[0-9:.]+(?:-[0-9:.]+)?)?/g;
export const RAW_MEDIA_URL_RE = /\/api\/(?:p\/[^/\s]+\/)?(?:agent\/v1\/)?media\/(?:project\/)?([0-9]{1,18})\/raw(?:\?[^\s)\]"'<>]*)?/g;
export const UNIT_UID_RE = /^[A-Za-z]{1,8}-\d{1,10}$/;

export function str(obj, key) {
  const v = obj?.[key];
  return typeof v === "string" ? v.trim() : (typeof v === "number" ? String(v) : "");
}

export function firstNonEmpty(...vals) {
  for (const v of vals) {
    const s = String(v ?? "").trim();
    if (s) return s;
  }
  return "";
}

export function loadSimpleFeedLayout(
  storage = typeof localStorage !== "undefined" ? localStorage : null,
  { storageKey = LAYOUT_STORAGE_KEY, defaultLayout = "reading" } = {},
) {
  const fallback = SIMPLE_FEED_LAYOUTS.includes(defaultLayout) ? defaultLayout : "reading";
  try {
    const v = storage?.getItem?.(storageKey);
    return SIMPLE_FEED_LAYOUTS.includes(v) ? v : fallback;
  } catch {
    return fallback;
  }
}

export const SIMPLE_FEED_FILTERS_KEY = "ark.simpleFeed.filters.v1";

export function simpleFeedFiltersKey(scope = "all", projectId = "") {
  return scope === "project"
    ? `${SIMPLE_FEED_FILTERS_KEY}:project:${encodeURIComponent(String(projectId || "local"))}`
    : `${SIMPLE_FEED_FILTERS_KEY}:all`;
}

export function loadSimpleFeedFilters(
  storage = typeof localStorage !== "undefined" ? localStorage : null,
  { scope = "all", projectId = "" } = {},
) {
  const empty = { branch: "", assignee: "" };
  try {
    const raw = storage?.getItem?.(simpleFeedFiltersKey(scope, projectId));
    if (!raw) return empty;
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return empty;
    return {
      branch: typeof parsed.branch === "string" ? parsed.branch.trim() : "",
      assignee: typeof parsed.assignee === "string" ? parsed.assignee.trim() : "",
    };
  } catch {
    return empty;
  }
}

export function saveSimpleFeedFilters(
  { branch = "", assignee = "" } = {},
  storage = typeof localStorage !== "undefined" ? localStorage : null,
  { scope = "all", projectId = "" } = {},
) {
  const next = {
    branch: typeof branch === "string" ? branch.trim() : "",
    assignee: typeof assignee === "string" ? assignee.trim() : "",
  };
  try {
    storage?.setItem?.(simpleFeedFiltersKey(scope, projectId), JSON.stringify(next));
  } catch { /* ignore */ }
  return next;
}

export function saveSimpleFeedLayout(
  layout,
  storage = typeof localStorage !== "undefined" ? localStorage : null,
  { storageKey = LAYOUT_STORAGE_KEY, defaultLayout = "reading" } = {},
) {
  const fallback = SIMPLE_FEED_LAYOUTS.includes(defaultLayout) ? defaultLayout : "reading";
  const next = SIMPLE_FEED_LAYOUTS.includes(layout) ? layout : fallback;
  try {
    storage?.setItem?.(storageKey, next);
  } catch { /* storage unavailable */ }
  return next;
}

/** Loads whether the right-side AI Search capsule toggle is enabled (defaults to false). */
export function loadAiSearchEnabled(
  storage = typeof localStorage !== "undefined" ? localStorage : null,
) {
  try {
    const raw = storage?.getItem?.(AI_SEARCH_STORAGE_KEY);
    return raw === "1" || raw === "true";
  } catch {
    return false;
  }
}

/** Persists the AI Search capsule toggle state and returns the normalized boolean. */
export function saveAiSearchEnabled(
  enabled,
  storage = typeof localStorage !== "undefined" ? localStorage : null,
) {
  const next = Boolean(enabled);
  try {
    storage?.setItem?.(AI_SEARCH_STORAGE_KEY, next ? "1" : "0");
  } catch { /* storage unavailable */ }
  return next;
}

export function parseTimestampMs(iso) {
  if (!iso) return 0;
  const s = String(iso).trim();
  if (!s) return 0;
  const t = Date.parse(s.includes("T") ? s : s.replace(" ", "T"));
  return Number.isFinite(t) ? t : 0;
}

export function normalizeImportance(raw) {
  const v = String(raw ?? "").trim().toLowerCase();
  if (!v) return "";
  if (v === "p0" || v === "0" || v === "sev0" || v === "critical" || v === "urgent") return v === "p0" ? "P0" : "critical";
  if (v === "p1" || v === "1" || v === "sev1" || v === "high") return v === "p1" ? "P1" : "high";
  if (v === "p2" || v === "2" || v === "normal" || v === "medium") return "normal";
  if (v === "p3" || v === "3" || v === "low") return "low";
  return "";
}

export function parseImportance(item) {
  if (!item || typeof item !== "object") return "";
  for (const key of ["importance", "priority", "severity", "urgency", "level"]) {
    const raw = item[key];
    if (raw == null || raw === "") continue;
    if (typeof raw === "number") {
      if (key === "priority" || key === "level") {
        if (raw <= 0) return "P0";
        if (raw === 1) return "P1";
        if (raw === 2) return "P2";
        return "low";
      }
      if (raw >= 80) return "critical";
      if (raw >= 50) return "high";
      if (raw >= 20) return "normal";
      return "low";
    }
    const norm = normalizeImportance(raw);
    if (norm) return norm;
  }
  return "";
}

export function classifyFeedKind(groupKey, item) {
  const g = String(groupKey || "").toLowerCase();
  if (g === "unit") return "node";
  const itemKind = str(item, "kind").toLowerCase();
  const reviewKind = str(item, "review_kind").toLowerCase();
  const type = str(item, "type").toLowerCase();

  if (g === "session" || itemKind === "session") return "session";
  if (g === "reply" || itemKind === "reply" || itemKind === "mention" || itemKind === "agent_reply" || itemKind === "owner_notice"
      || g === "comment" || g === "question" || itemKind === "question" || itemKind.includes("reply")) {
    return "comment";
  }
  if (g === "decision" || itemKind === "decision" || type === "decision") return "decision";
  if (itemKind === "setup" || str(item, "target_kind").toLowerCase() === "setup") return "approval";
  if (g === "assigned") {
    if (reviewKind === "approval") return "approval";
    return "assigned";
  }
  if (reviewKind === "approval" || itemKind === "approval") return "approval";
  if (itemKind.includes("delivery") || itemKind.includes("review_group") || Array.isArray(item?.members)) {
    return "delivery";
  }
  if (g === "review" || itemKind === "review" || str(item, "status").toLowerCase() === "review") {
    return "acceptance";
  }
  return "other";
}

export function isReviewableKind(kind) {
  return ["acceptance", "approval", "decision", "delivery"].includes(kind);
}

/**
 * Classifies an item into one of the isolated Comment channel sub-kinds:
 *  - "reply":   comment replies
 *  - "mention": @mentions
 *  - "waiting": agent_reply, question, or waiting agent sessions needing an answer
 * Returns "" for non-comment items.
 */
export function commentSubKind(item) {
  if (!item || item.byAssistant) return ""; // listed where the item itself was (feed-search.js)
  if (item.kind === "comment") {
    const rk = String(item.replyKind || "").toLowerCase();
    if (rk === "mention") return "mention";
    if (rk === "agent_reply" || rk === "question" || rk === "waiting") return "waiting";
    return "reply";
  }
  if (item.kind === "session" && String(item.status || "").toLowerCase() === "waiting") {
    return "waiting";
  }
  return "";
}

export function isCriticalImportance(item) {
  if (!item) return false;
  return item.importance === "P0" || item.importance === "critical" || Boolean(item.overdue) || Boolean(item.blocked);
}

export function isHighImportance(item) {
  if (!item) return false;
  return isCriticalImportance(item) || item.importance === "P1" || item.importance === "high";
}

export function foldExcerpt(raw, maxChars = 220) {
  if (!raw || maxChars <= 0) return "";
  const s = String(raw)
    .replace(CODE_FENCE_RE, " ")
    .replace(MD_IMAGE_RE, "")
    .replace(MD_LINK_RE, "$1")
    .replace(EXPLICIT_ANCHOR_RE, "")
    .replace(REVIEW_ANCHOR_RE, "");

  const cleaned = s
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line && !/^[-*_]{3,}$/.test(line) && !/^\|?[\s:-]+\|?[\s|:-]*$/.test(line))
    .map((line) => line
      .replace(/^#{1,6}\s+/, "")
      .replace(/^>+\s*/, "")
      .replace(/^(?:[-*+]|\d+[.)])\s+/, "")
      .replace(/\*\*([^*]+)\*\*/g, "$1")
      .replace(/__([^_]+)__/g, "$1")
      .replace(/\*([^*]+)\*/g, "$1")
      .replace(/_([^_]+)_/g, "$1")
      .replace(/~~([^~]+)~~/g, "$1")
      .replace(/`([^`]+)`/g, "$1")
      .replaceAll("|", " ")
      .replace(/\s+/g, " ")
      .trim())
    .filter(Boolean)
    .join(" ")
    .replace(/\s+/g, " ")
    .trim();

  if (cleaned.length <= maxChars) return cleaned;
  if (maxChars <= 1) return "…";
  let cut = maxChars - 1;
  const lastSpace = cleaned.lastIndexOf(" ", cut);
  if (lastSpace > cut - 14 && lastSpace > maxChars / 2) cut = lastSpace;
  return `${cleaned.slice(0, cut).trim()}…`;
}

