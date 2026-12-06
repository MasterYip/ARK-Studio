// Pure, dependency-free data model for Desktop Simple Mode's Zhihu-style Reading Feed,
// Hot List, and Xiaohongshu Visual Waterfall — aligned with ARK's NeedsYou & APK SimpleFeedModel.
import { fileExtensionInfo as _fileExtensionInfo } from "./media-ext.js";
import { isHostOnlyUserDraft } from "./setup-review-model.js";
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

const KIND_PRIORITY = {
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

const VIDEO_EXT_RE = /\.(mp4|webm|mov|m4v|mkv|ogv)(?:[?#]|$)/i;
const IMAGE_EXT_RE = /\.(png|jpe?g|gif|webp|avif|svg|bmp)(?:[?#]|$)/i;
const AUDIO_EXT_RE = /\.(mp3|wav|ogg|m4a|flac|aac|opus)(?:[?#]|$)/i;
const MD_IMAGE_RE = /!\[([^\]\n]*)\]\(\s*([^)\s]+)\s*\)/g;
const MD_LINK_RE = /\[([^\]\n]+)\]\(([^)\s]+)\)/g;
const CODE_FENCE_RE = /```[^\n]*\n?[\s\S]*?```/g;
const EXPLICIT_ANCHOR_RE = /\s*\{#[A-Za-z0-9_-]+\}/g;
const REVIEW_ANCHOR_RE = /\b(?:unit:[A-Z]{1,6}-\d+|media:\d+(?:@[0-9:.-]+)?)/g;
const STANDALONE_MEDIA_RE = /\bmedia:([0-9]{1,18})(?:@[0-9:.]+(?:-[0-9:.]+)?)?/g;
const RAW_MEDIA_URL_RE = /\/api\/(?:p\/[^/\s]+\/)?(?:agent\/v1\/)?media\/(?:project\/)?([0-9]{1,18})\/raw(?:\?[^\s)\]"'<>]*)?/g;
const UNIT_UID_RE = /^[A-Za-z]{1,8}-\d{1,10}$/;

function str(obj, key) {
  const v = obj?.[key];
  return typeof v === "string" ? v.trim() : (typeof v === "number" ? String(v) : "");
}

function firstNonEmpty(...vals) {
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

function parseImportance(item) {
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
  if (!item) return "";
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

export function mediaRawUrl(mediaId, projectId = "", currentProjectId = "") {
  const id = String(mediaId || "").trim();
  if (!id) return "";
  const base = `/api/media/${encodeURIComponent(id)}/raw`;
  if (projectId && projectId !== currentProjectId) {
    return `${base}?ark_project=${encodeURIComponent(projectId)}`;
  }
  return base;
}

function scopeProjectApiUrl(href, projectId, currentProjectId) {
  const raw = String(href || "").trim();
  if (!raw) return "";
  const m = /^media:(\d+)/.exec(raw);
  if (m) return mediaRawUrl(m[1], projectId, currentProjectId);
  if (projectId && projectId !== currentProjectId && raw.startsWith("/api/") && !/[?&]ark_project=/.test(raw)) {
    return `${raw}${raw.includes("?") ? "&" : "?"}ark_project=${encodeURIComponent(projectId)}`;
  }
  return raw;
}

export function extractMediaRefs(item, bodyText = "", reviewNote = "", { projectId = "", currentProjectId = "" } = {}) {
  const seen = new Set();
  const seenIds = new Set();
  const out = [];
  const push = (url, meta = {}) => {
    const resolved = scopeProjectApiUrl(url, projectId, currentProjectId);
    const numId = Number(meta.id);
    if (!resolved || seen.has(resolved)) return;
    if (meta.inferred && Number.isFinite(numId) && numId > 0 && seenIds.has(numId)) return;
    seen.add(resolved);
    if (Number.isFinite(numId) && numId > 0) seenIds.add(numId);
    const sourceUrl = String(meta.sourceUrl || "");
    const hint = sourceUrl || resolved;
    const isVideo = Boolean(meta.isVideo || VIDEO_EXT_RE.test(hint));
    const isAudio = !isVideo && Boolean(meta.isAudio || AUDIO_EXT_RE.test(hint));
    const isImage = !isVideo && !isAudio && Boolean(meta.isImage || IMAGE_EXT_RE.test(hint));
    const mediaKind = isVideo ? "video" : isImage ? "image" : isAudio ? "audio" : "file";
    const thumb = meta.thumb_url ? scopeProjectApiUrl(meta.thumb_url, projectId, currentProjectId) : "";
    const poster = meta.poster_url ? scopeProjectApiUrl(meta.poster_url, projectId, currentProjectId) : "";
    const extInfo = fileExtensionInfo({
      sourceUrl,
      url: resolved,
      caption: meta.caption,
      mime: meta.mime,
      mediaKind,
    });
    out.push({
      id: meta.id ?? null,
      url: resolved,
      raw_url: resolved,
      sourceUrl,
      thumb_url: thumb,
      poster_url: poster,
      caption: String(meta.caption || "").trim(),
      isVideo,
      isImage,
      isAudio,
      inferred: Boolean(meta.inferred),
      mediaKind,
      kind: mediaKind,
      ext: extInfo.label,
      extKind: extInfo.kind,
      mime: String(meta.mime || ""),
      from: meta.from || null,
      isNew: Boolean(meta.new),
      createdAt: String(meta.created_at || meta.updated_at || meta.at || ""),
    });
  };

  const pushStructured = (entry) => {
    if (!entry) return;
    if (typeof entry === "string") {
      push(entry, { sourceUrl: entry });
      return;
    }
    const pkind = String(entry.preview_kind || "").toLowerCase();
    const kind = String(entry.kind || entry.type || "").toLowerCase();
    const mime = String(entry.mime || entry.content_type || "").toLowerCase();
    const sourceUrl = String(entry.sourceUrl || entry.url || entry.filename || "");
    const urlHint = `${sourceUrl} ${String(entry.raw_url || "")}`;
    const isVideo = pkind === "video" || kind === "video" || mime.startsWith("video/") || VIDEO_EXT_RE.test(urlHint);
    const isAudio = !isVideo && (kind === "audio" || mime.startsWith("audio/") || AUDIO_EXT_RE.test(urlHint));
    const isImage = !isVideo && !isAudio && (
      pkind === "image" || kind === "image" || Boolean(entry.is_image) || Boolean(entry.thumb_url)
      || mime.startsWith("image/") || IMAGE_EXT_RE.test(urlHint)
    );
    const u = entry.raw_url
      || (entry.id != null ? mediaRawUrl(entry.id, projectId, currentProjectId) : "")
      || entry.url || "";
    if (!u) return;
    const fallbackName = String(entry.url || entry.filename || "").split("/").pop() || "";
    push(u, {
      id: entry.id ?? null,
      sourceUrl,
      thumb_url: entry.thumb_url || "",
      poster_url: entry.poster_url || "",
      caption: entry.caption || entry.filename || entry.from?.title || fallbackName,
      isVideo,
      isImage,
      isAudio,
      mime,
      from: entry.from || null,
      new: Boolean(entry.new),
      created_at: entry.created_at || entry.updated_at || entry.at || "",
    });
  };

  for (const key of ["media", "attachments", "images", "preview_media", "previews", "files"]) {
    const arr = item?.[key];
    if (!Array.isArray(arr)) continue;
    for (const entry of arr) pushStructured(entry);
  }
  // Structured media anchors (from review_anchors[].media_item) carry authoritative
  // url/kind/is_image/caption even for non-visual attachments such as .apk/.log/.py.
  if (Array.isArray(item?.review_anchors)) {
    for (const anchor of item.review_anchors) {
      if (anchor?.media_item) pushStructured(anchor.media_item);
    }
  }

  const combined = `${reviewNote || ""}\n${bodyText || ""}`;
  for (const m of combined.matchAll(MD_IMAGE_RE)) {
    push(m[2], { sourceUrl: m[2], caption: m[1], isVideo: VIDEO_EXT_RE.test(m[2]), isImage: !VIDEO_EXT_RE.test(m[2]) });
  }
  for (const m of combined.matchAll(STANDALONE_MEDIA_RE)) {
    if (out.length < 8) {
      push(mediaRawUrl(m[1], projectId, currentProjectId), { id: Number(m[1]), isImage: true, inferred: true });
    }
  }
  for (const m of combined.matchAll(RAW_MEDIA_URL_RE)) {
    push(mediaRawUrl(m[1], projectId, currentProjectId), { id: Number(m[1]), isImage: true, inferred: true });
  }
  return out;
}

/**
 * Enriches bare `media:N` text references (e.g. from another card's review_note)
 * with rich metadata (`isVideo`, `isImage`, `sourceUrl`, `ext`, `poster_url`,
 * `thumb_url`, `caption`, `isNew`) known from any item in the same feed/project
 * so sibling acceptance cards render identical video/image/file previews.
 */
export function enrichFeedMediaFromCatalog(items = []) {
  const catalog = new Map();
  const idOf = (m) => {
    const n = Number(m?.id);
    if (Number.isFinite(n) && n > 0) return n;
    const match = /\/api\/media\/(\d+)\/raw\b/.exec(String(m?.raw_url || m?.url || ""));
    return match ? Number(match[1]) : 0;
  };
  const richness = (m) => (!m?.inferred ? 10 : 0) + (m?.isVideo ? 4 : 0) + (m?.sourceUrl ? 3 : 0) + (m?.poster_url ? 2 : 0) + (m?.thumb_url ? 1 : 0) + (m?.caption ? 2 : 0) + (m?.isNew ? 1 : 0);
  for (const item of items) {
    const pid = String(item?.projectId || "");
    for (const m of item?.media || []) {
      const id = idOf(m);
      if (!id) continue;
      const key = `${pid}\n${id}`;
      const prev = catalog.get(key);
      if (!prev || richness(m) > richness(prev)) catalog.set(key, m);
    }
  }
  if (!catalog.size) return items;
  for (const item of items) {
    if (!Array.isArray(item?.media) || !item.media.length) continue;
    const pid = String(item.projectId || "");
    item.media = item.media.map((m) => {
      const id = idOf(m);
      if (!id) return m;
      const ref = catalog.get(`${pid}\n${id}`);
      if (!ref || ref === m) return m;
      const authoritativeRef = Boolean(m.inferred && !ref.inferred);
      const isVideo = authoritativeRef ? Boolean(ref.isVideo) : Boolean(m.isVideo || ref.isVideo);
      const isAudio = !isVideo && (authoritativeRef ? Boolean(ref.isAudio) : Boolean(m.isAudio || ref.isAudio));
      const isImage = !isVideo && !isAudio && (authoritativeRef ? Boolean(ref.isImage) : Boolean(m.isImage || ref.isImage));
      const mediaKind = isVideo ? "video" : isImage ? "image" : isAudio ? "audio" : (ref.mediaKind || m.mediaKind || "file");
      const sourceUrl = m.sourceUrl || ref.sourceUrl || "";
      const caption = m.caption || ref.caption || "";
      const extInfo = fileExtensionInfo({ sourceUrl, url: m.url, caption, mime: m.mime || ref.mime, mediaKind });
      return {
        ...m,
        id,
        inferred: Boolean(m.inferred && ref.inferred),
        sourceUrl,
        isVideo,
        isAudio,
        isImage,
        mediaKind,
        kind: mediaKind,
        ext: extInfo.label,
        extKind: extInfo.kind,
        caption,
        poster_url: m.poster_url || ref.poster_url || "",
        thumb_url: m.thumb_url || ref.thumb_url || "",
        isNew: Boolean(m.isNew || ref.isNew),
      };
    });
  }
  return items;
}

/**
 * Orders extracted media attachments for modal display:
 * - "default": natural extraction / document order.
 * - "latest": newest first (createdAt desc, else isNew first, else numeric id desc, else reverse order).
 */
export function sortMediaAttachments(media, mode = "default") {
  const list = Array.isArray(media) ? media.slice() : [];
  if (mode !== "latest" || list.length <= 1) return list;
  const indexed = list.map((item, idx) => ({ item, idx }));
  const timeOf = (m) => {
    const raw = String(m?.createdAt || m?.created_at || m?.updated_at || m?.at || "").trim();
    if (!raw) return 0;
    const ms = Date.parse(raw);
    return Number.isFinite(ms) ? ms : 0;
  };
  const numIdOf = (m) => {
    const n = Number(m?.id);
    if (Number.isFinite(n) && n > 0) return n;
    const url = String(m?.raw_url || m?.url || "");
    const match = /\/media\/(\d+)\b/.exec(url);
    return match ? Number(match[1]) || 0 : 0;
  };
  indexed.sort((a, b) => {
    const ta = timeOf(a.item), tb = timeOf(b.item);
    if (ta !== tb) return tb - ta;
    const na = a.item?.isNew ? 1 : 0, nb = b.item?.isNew ? 1 : 0;
    if (na !== nb) return nb - na;
    const ia = numIdOf(a.item), ib = numIdOf(b.item);
    if (ia !== ib) return ib - ia;
    return b.idx - a.idx;
  });
  return indexed.map((x) => x.item);
}

function extractAuthorUser(rawAuthor = "", authorLabel = "") {
  const clean = (s) => {
    const t = String(s || "").trim();
    if (!t) return "";
    const noPrefix = t.replace(/^agent:/i, "").trim();
    if (!noPrefix) return "";
    const slash = noPrefix.indexOf("/");
    return (slash > 0 ? noPrefix.slice(0, slash) : noPrefix).trim();
  };
  return clean(rawAuthor) || clean(authorLabel);
}

function isAgentAuthor(item, rawAuthor = "", authorLabel = "") {
  if (String(rawAuthor || "").trim().toLowerCase().startsWith("agent:")) return true;
  if (String(authorLabel || "").includes("/")) return true;
  if (item?.agent || item?.agent_session || item?.platform || item?.platform_label) return true;
  return false;
}

function extractUnitUid(item) {
  for (const key of ["uid", "unit_uid", "unit", "unit_id", "ref_id"]) {
    const v = str(item, key);
    if (UNIT_UID_RE.test(v)) return v;
  }
  const id = str(item, "id");
  if (UNIT_UID_RE.test(id)) return id;
  return "";
}

function extractBranches(item) {
  const out = [];
  const seen = new Set();
  const add = (raw) => {
    const clean = String(raw || "").trim().replace(/^branch:/i, "").trim();
    if (!clean || seen.has(clean)) return;
    seen.add(clean);
    out.push(clean);
  };
  if (Array.isArray(item?.branches)) {
    for (const b of item.branches) add(b);
  }
  if (Array.isArray(item?.tags)) {
    for (const tag of item.tags) {
      if (typeof tag === "string" && /^branch:/i.test(tag.trim())) add(tag);
    }
  }
  return out;
}

export function extractBranchOptions(items, { projectIds = null, assignee = "" } = {}) {
  if (!Array.isArray(items) || !items.length) return [];
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const counts = new Map();
  for (const it of items) {
    if (!it || !Array.isArray(it.branches) || !it.branches.length) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesAssignee(it, assignee)) continue;
    for (const b of it.branches) {
      counts.set(b, (counts.get(b) || 0) + 1);
    }
  }
  return [...counts.entries()]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => (b.count - a.count) || a.name.localeCompare(b.name));
}

/**
 * Builds a multi-level hierarchical research line tree from `item.branches`
 * (e.g. `"art/pbr/metal"` -> `"art"` -> `"art/pbr"` -> `"art/pbr/metal"`),
 * deduplicating subtree counts so an item with multiple child branches under
 * the same parent counts only once for that parent.
 */
export function extractBranchTree(items, { projectIds = null, assignee = "" } = {}) {
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const nodes = new Map();
  const roots = [];
  let unassignedCount = 0;
  let totalCount = 0;

  const ensureNode = (path) => {
    let node = nodes.get(path);
    if (node) return node;
    const segs = path.split("/");
    node = {
      path,
      label: segs[segs.length - 1],
      depth: segs.length - 1,
      ownCount: 0,
      count: 0,
      children: [],
    };
    nodes.set(path, node);
    if (segs.length > 1) {
      const parent = ensureNode(segs.slice(0, -1).join("/"));
      parent.children.push(node);
    } else {
      roots.push(node);
    }
    return node;
  };

  for (const it of items || []) {
    if (!it) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesAssignee(it, assignee)) continue;
    totalCount += 1;
    const branches = Array.isArray(it.branches) ? it.branches.filter(Boolean) : [];
    if (!branches.length) {
      unassignedCount += 1;
      continue;
    }
    const seenAncestors = new Set();
    const seenOwn = new Set();
    for (const raw of branches) {
      const parts = String(raw).split("/").map((s) => s.trim()).filter(Boolean);
      if (!parts.length) continue;
      const fullPath = parts.join("/");
      const leaf = ensureNode(fullPath);
      if (!seenOwn.has(fullPath)) {
        seenOwn.add(fullPath);
        leaf.ownCount += 1;
      }
      let prefix = "";
      for (const seg of parts) {
        prefix = prefix ? `${prefix}/${seg}` : seg;
        const anc = ensureNode(prefix);
        if (!seenAncestors.has(prefix)) {
          seenAncestors.add(prefix);
          anc.count += 1;
        }
      }
    }
  }

  const sortNodes = (list) => {
    list.sort((a, b) => (b.count - a.count) || a.label.localeCompare(b.label));
    for (const n of list) sortNodes(n.children);
  };
  sortNodes(roots);
  return { roots, unassignedCount, totalCount };
}

/** Extracts assignee filter options with counts (plus unassignedCount). */
export function extractAssigneeOptions(items, { projectIds = null, branch = "" } = {}) {
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const counts = new Map();
  let unassignedCount = 0;
  let totalCount = 0;
  for (const it of items || []) {
    if (!it) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesBranch(it, branch)) continue;
    totalCount += 1;
    const a = String(it.assignee || "").trim();
    if (!a) {
      unassignedCount += 1;
      continue;
    }
    counts.set(a, (counts.get(a) || 0) + 1);
  }
  const assignees = [...counts.entries()]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => (b.count - a.count) || a.name.localeCompare(b.name));
  return { assignees, unassignedCount, totalCount };
}

function parseCountField(value) {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? Math.trunc(n) : 0;
}

function parseCommentCount(obj) {
  if (!obj || typeof obj !== "object") return 0;
  return Math.max(
    parseCountField(obj.comment_count),
    parseCountField(obj.comments_open),
    Array.isArray(obj.comments) ? obj.comments.length : parseCountField(obj.comments),
  );
}

/** Returns the authoritative attachment count for a feed card (full unit count when known, else preview refs). */
export function itemMediaCount(item) {
  if (!item || typeof item !== "object") return 0;
  return Math.max(
    parseCountField(item.mediaCount),
    parseCountField(item.media_count),
    parseCountField(item.own_media),
    Array.isArray(item.media) ? item.media.length : 0,
  );
}

/**
 * Computes a card-level render signature so background board hydration always
 * repaints when submitter label/avatar type, assignee, kind, or counts change
 * (e.g. switching projects from /api/project fallback to /api/me/board).
 */
export function buildSimpleFeedItemSig(it, { expanded = false } = {}) {
  if (!it || typeof it !== "object") return "";
  return [
    it.stableKey || "",
    it.kind || "",
    it.reviewKind || "",
    it.unread ? 1 : 0,
    it.commentCount || 0,
    itemMediaCount(it),
    (it.media || []).length,
    (it.members || []).length,
    it.reviewNote ? it.reviewNote.length : 0,
    expanded ? 1 : 0,
    it.updatedAt || "",
    it.authorLabel || "",
    it.authorIsAgent ? 1 : 0,
    it.authorUser || "",
    it.assignee || "",
    it.noticeAction || "",
  ].join(":");
}

export function fromBoardItem(rawProject, item, groupKey, { currentProjectId = "" } = {}) {
  if (!item || typeof item !== "object") return null;
  const projectId = rawProject ? str(rawProject, "id") : str(item, "project_id");
  const projectName = firstNonEmpty(rawProject ? str(rawProject, "name") : str(item, "project_name"), projectId);

  const g = String(groupKey || "").toLowerCase();
  const itemKind = str(item, "kind").toLowerCase();
  let kind = classifyFeedKind(groupKey, item);
  const unitType = str(item, "type");
  const status = firstNonEmpty(str(item, "status"), str(item, "state"), g === "review" ? "review" : "");
  const unread = Boolean(item.new || item.unread);

  let targetKind = "preview_only";
  let unitUid = "";
  let sessionId = "";
  let reviewGroupId = "";
  let uid = "";

  const isPlainUnit = g === "unit";
  const isCommentNotice = !isPlainUnit && (g === "reply" || g === "question"
    || itemKind === "mention" || itemKind === "agent_reply" || itemKind === "reply" || itemKind === "question" || itemKind === "owner_notice");
  const isSetup = !isPlainUnit && !isCommentNotice && (itemKind === "setup" || str(item, "target_kind").toLowerCase() === "setup");
  const looksLikeSession = !isPlainUnit && !isCommentNotice && !isSetup && (g === "session" || itemKind === "session"
    || (Boolean(str(item, "session_id")) && !str(item, "uid")));
  const looksLikeReviewGroup = !isPlainUnit && !isCommentNotice && !isSetup && (itemKind === "review_group"
    || (g === "review" && Array.isArray(item.members) && !extractUnitUid(item)));
  const isAutoGroup = !isPlainUnit && !isCommentNotice && !isSetup && !looksLikeReviewGroup && (
    itemKind === "auto_group"
    || (g === "review" && Array.isArray(item.members) && item.members.length > 1 && Boolean(extractUnitUid(item)))
  );

  if (isCommentNotice) {
    kind = "comment";
    const rawUid = str(item, "uid");
    const isGroupMention = unitType === "review_group" || /^RG-\d+$/.test(rawUid);
    if (isGroupMention && rawUid) {
      reviewGroupId = rawUid;
      unitUid = "";
      targetKind = "comment";
      uid = reviewGroupId;
    } else {
      unitUid = extractUnitUid(item);
      targetKind = "comment";
      uid = unitUid || firstNonEmpty(str(item, "key"), str(item, "target"), str(item, "id"));
    }
  } else if (isSetup) {
    kind = "approval";
    targetKind = "setup";
    uid = firstNonEmpty(str(item, "key"), str(item, "id"), projectId ? `setup:${projectId}` : "setup");
  } else if (looksLikeSession) {
    sessionId = firstNonEmpty(str(item, "session_id"), str(item, "run_id"), str(item, "id"));
    targetKind = sessionId ? "session" : "preview_only";
    uid = sessionId;
    kind = "session";
  } else if (looksLikeReviewGroup) {
    reviewGroupId = firstNonEmpty(str(item, "id"), str(item, "group_id"), str(item, "uid"));
    targetKind = reviewGroupId ? "review_group" : "preview_only";
    uid = reviewGroupId;
  } else {
    unitUid = extractUnitUid(item);
    if (unitUid) {
      targetKind = "unit";
      uid = unitUid;
    } else {
      uid = firstNonEmpty(str(item, "key"), str(item, "target"), str(item, "id"));
    }
  }

  const rawAuthor = firstNonEmpty(
    str(item, "author"),
    str(item, "by"),
    str(item, "review_by"),
    str(item, "created_by"),
    str(item, "actor"),
    str(item, "author_name"),
    str(item, "by_name"),
  );
  const authorLabel = firstNonEmpty(
    str(item, "author_label"),
    str(item, "author_name"),
    str(item, "author"),
    str(item, "by_label"),
    str(item, "by_name"),
    str(item, "by"),
    str(item, "review_by_label"),
    str(item, "review_by"),
    str(item, "created_by"),
    str(item, "actor"),
    str(item, "agent"),
    str(item, "platform_label"),
    str(item, "platform"),
    str(item, "assignee_effective"),
    str(item, "assignee"),
  );
  const authorUser = extractAuthorUser(rawAuthor, authorLabel);
  const authorIsAgent = isAgentAuthor(item, rawAuthor, authorLabel);
  const reviewGroupFallbackAssignee = (mList, byVal) => {
    for (const m of mList || []) {
      const a = String(m?.assignee_effective || m?.assignee || "").trim();
      if (a) return a;
    }
    const rawBy = String(byVal || "").trim();
    const low = rawBy.toLowerCase();
    for (const prefix of ["agent:", "human:"]) {
      if (low.startsWith(prefix)) {
        const cand = rawBy.slice(prefix.length).trim();
        const cl = cand.toLowerCase();
        if (cand && cl !== "api" && cl !== "ui" && cl !== "system" && !cl.startsWith("plugin:")) return cand;
        return "";
      }
    }
    return "";
  };
  let assignee = firstNonEmpty(str(item, "assignee_effective"), str(item, "assignee"));
  if (!assignee && looksLikeReviewGroup) {
    assignee = reviewGroupFallbackAssignee(Array.isArray(item.members) ? item.members : [], firstNonEmpty(str(item, "by"), str(item, "created_by"), str(item, "author")));
  }
  const assigneeFrom = item.assignee_from || null;
  const title = firstNonEmpty(
    str(item, "title"),
    str(item, "unit_title"),
    isCommentNotice ? (authorLabel || uid) : "",
    authorLabel,
    uid,
  );
  if (!uid && !title) return null;

  const reviewNote = firstNonEmpty(str(item, "review_note"), str(item, "note"), str(item, "reason"));
  const summary = str(item, "summary");
  const members = Array.isArray(item.members) ? item.members : [];
  const groupComments = Array.isArray(item.comments) ? item.comments : [];
  const bodyText = firstNonEmpty(
    str(item, "body"),
    str(item, "review_focus"),
    summary,
    str(item, "excerpt_plain"),
    str(item, "excerpt"),
    str(item, "preview"),
    Array.isArray(item.questions) && item.questions.length ? item.questions.join(" ") : "",
    typeof item.preview === "object" && item.preview ? str(item.preview, "text") : "",
    reviewNote,
  );
  const searchBody = str(item, "search_body");
  let media = extractMediaRefs(item, bodyText, reviewNote, { projectId, currentProjectId });
  let memberMediaTotal = 0;
  if ((looksLikeReviewGroup || isAutoGroup) && members.length) {
    const memberItems = [];
    for (const m of members) {
      if (!m || typeof m !== "object") continue;
      memberMediaTotal += Math.max(
        parseCountField(m.media_count),
        parseCountField(m.own_media),
        Array.isArray(m.media) ? m.media.length : 0,
      );
      if (!Array.isArray(m.media) || !m.media.length) continue;
      for (const entry of m.media) {
        if (entry && typeof entry === "object") memberItems.push({ ...entry, from: entry.from || { uid: m.uid, title: m.title } });
      }
    }
    if (memberItems.length) {
      const merged = extractMediaRefs({ media: [...(Array.isArray(item.media) ? item.media : []), ...memberItems] }, bodyText, reviewNote, { projectId, currentProjectId });
      if (merged.length > media.length) media = merged;
    }
  }
  const mediaCount = Math.max(
    parseCountField(item.media_count),
    parseCountField(item.own_media),
    memberMediaTotal,
    media.length,
  );
  const excerptSource = isCommentNotice
    ? firstNonEmpty(bodyText, reviewNote)
    : (reviewNote && bodyText && !bodyText.includes(reviewNote)
      ? `${reviewNote} ${bodyText}`
      : firstNonEmpty(reviewNote, bodyText));
  const excerpt = foldExcerpt(excerptSource, 220);

  const updatedAt = firstNonEmpty(
    str(item, "updated_at"),
    str(item, "last_activity_at"),
    str(item, "review_since"),
    str(item, "since"),
    str(item, "at"),
    str(item, "opened_at"),
    str(item, "created_at"),
  );
  const commentCount = parseCommentCount(item);
  const round = Math.max(Number(item.review_round) || 0, Number(item.round) || 0);
  const importance = parseImportance(item);
  const blocked = Boolean(item.blocked || item.is_blocked || status.toLowerCase() === "blocked");
  const overdue = Boolean(item.overdue || item.is_overdue || item.sla_breached);
  const pendingCount = Math.max(Number(item.pending_count) || 0, Array.isArray(item.members) ? item.members.length : 0);

  const replyKey = isCommentNotice ? firstNonEmpty(str(item, "key"), str(item, "id")) : "";
  const extractReplyId = () => {
    for (const v of [item.id, item.comment_id, item.message_id]) {
      if (v !== undefined && v !== null && String(v).trim() !== "") return v;
    }
    const m = /^[a-z]+:(\d+)$/i.exec(replyKey);
    return m ? Number(m[1]) : null;
  };
  const replyId = isCommentNotice && !item.no_comment ? extractReplyId() : null;
  const noticeAction = isCommentNotice ? str(item, "action").toLowerCase() : "";
  const noticeNoComment = isCommentNotice ? Boolean(item.no_comment) : false;
  const stableKey = isCommentNotice
    ? `${projectId}\ncomment\n${replyKey || uid || title}`
    : `${projectId}\n${targetKind}\n${uid || title}`;

  return {
    uid: uid || title,
    stableKey,
    targetKind,
    unitUid,
    sessionId,
    reviewGroupId,
    projectId,
    projectName,
    title,
    summary,
    reviewNote,
    bodyText,
    searchBody,
    excerpt,
    kind,
    groups: g ? [g] : [],
    unitType,
    status,
    unread,
    media,
    mediaCount,
    members,
    isAutoGroup,
    groupComments,
    authorLabel,
    authorUser,
    authorIsAgent,
    assignee,
    assigneeFrom,
    updatedAt,
    commentCount,
    round,
    importance,
    blocked,
    overdue,
    pendingCount,
    reviewKind: str(item, "review_kind").toLowerCase(),
    reviewAnchors: Array.isArray(item.review_anchors) ? item.review_anchors : (Array.isArray(item.anchors) ? item.anchors : []),
    tags: Array.isArray(item.tags) ? item.tags.filter((x) => typeof x === "string") : [],
    branches: extractBranches(item),
    replyKind: isCommentNotice ? (itemKind || "reply") : "",
    replyId,
    replyKey,
    replyTarget: isCommentNotice ? str(item, "target") : "",
    noticeAction,
    noticeNoComment,
    assignedKey: g === "assigned" ? firstNonEmpty(str(item, "key"), unitUid ? `a:${unitUid}` : "") : "",
    setupLayers: isSetup && Array.isArray(item.layers) ? item.layers.filter((x) => typeof x === "string") : [],
    setupStates: isSetup && Array.isArray(item.states) ? item.states.filter((x) => typeof x === "string") : [],
    setupResources: isSetup && Array.isArray(item.resources) ? item.resources.filter((x) => typeof x === "string") : [],
    setupChangeCount: isSetup ? (Number(item.change_count) || 0) : 0,
    rawItem: item,
  };
}

/** Parses `/api/me/board` into a deduplicated cross-project feed. */
export function parseBoardFeed(boardJson, { currentProjectId = "", unitLookup = null, needsLookup = null } = {}) {
  const projects = Array.isArray(boardJson?.projects) ? boardJson.projects : [];
  const dedup = new Map();
  const groupOrder = ["decision", "review", "reply", "question", "assigned", "session"];

  for (const proj of projects) {
    if (!proj || typeof proj !== "object") continue;
    const groups = proj.groups || {};
    for (const g of groupOrder) {
      const arr = Array.isArray(groups[g]) ? groups[g] : [];
      for (const rawItem of arr) {
        // Match board-model.js: only show unread reply notices in the feed inbox.
        if (g === "reply" && rawItem && rawItem.new === false) continue;
        const parsed = fromBoardItem(proj, rawItem, g, { currentProjectId });
        if (!parsed) continue;
        // Enrich unit cards with rich NeedsYou payload (media thumbnails/posters,
        // review_note, review_round, review_anchors, comments_open) when loaded.
        if (parsed.targetKind === "unit" && parsed.unitUid) {
          const needsRec = needsLookup?.get(`${parsed.projectId}\n${parsed.unitUid}`)
            || (parsed.projectId === currentProjectId ? needsLookup?.get(parsed.unitUid) : null);
          if (needsRec) {
            const richMedia = extractMediaRefs(needsRec, needsRec.body || "", needsRec.review_note || "", {
              projectId: parsed.projectId,
              currentProjectId,
            });
            if (richMedia.length) parsed.media = richMedia;
            parsed.mediaCount = Math.max(
              parsed.mediaCount || 0,
              parseCountField(needsRec.media_count),
              parseCountField(needsRec.own_media),
              parsed.media.length,
            );
            if (!parsed.reviewNote && needsRec.review_note) parsed.reviewNote = String(needsRec.review_note).trim();
            if (!parsed.round && needsRec.review_round) parsed.round = Number(needsRec.review_round) || 0;
            parsed.commentCount = Math.max(parsed.commentCount || 0, parseCommentCount(needsRec));
            if (Array.isArray(needsRec.review_anchors) && needsRec.review_anchors.length) {
              parsed.reviewAnchors = needsRec.review_anchors;
            }
            const needsBranches = extractBranches(needsRec);
            if (needsBranches.length) parsed.branches = [...new Set([...(parsed.branches || []), ...needsBranches])];
            if (Array.isArray(needsRec.tags) && needsRec.tags.length) {
              parsed.tags = [...new Set([...(parsed.tags || []), ...needsRec.tags.filter((x) => typeof x === "string")])];
            }
            const needsAt = firstNonEmpty(str(needsRec, "updated_at"), str(needsRec, "review_since"), str(needsRec, "since"), str(needsRec, "created_at"));
            if (needsAt && (!parsed.updatedAt || parseTimestampMs(needsAt) > parseTimestampMs(parsed.updatedAt))) {
              parsed.updatedAt = needsAt;
            }
            if (needsRec.review_kind) {
              const rk = String(needsRec.review_kind).toLowerCase();
              parsed.reviewKind = rk;
              if (rk === "approval" && parsed.kind === "acceptance") parsed.kind = "approval";
            }
            if (!parsed.assignee && (needsRec.assignee_effective || needsRec.assignee)) {
              parsed.assignee = String(needsRec.assignee_effective || needsRec.assignee).trim();
              parsed.assigneeFrom = needsRec.assignee_from || null;
            }
            const needsRawAuthor = firstNonEmpty(
              str(needsRec, "author"),
              str(needsRec, "by"),
              str(needsRec, "review_by"),
              str(needsRec, "created_by"),
              str(needsRec, "actor"),
            );
            const needsAuthorLabel = firstNonEmpty(
              str(needsRec, "author_label"),
              str(needsRec, "by_label"),
              str(needsRec, "review_by_label"),
              needsRawAuthor,
            );
            const needsIsAgent = isAgentAuthor(needsRec, needsRawAuthor, needsAuthorLabel);
            if ((!parsed.authorLabel && needsAuthorLabel)
              || (!parsed.authorIsAgent && needsIsAgent && needsAuthorLabel)) {
              parsed.authorLabel = needsAuthorLabel;
              parsed.authorUser = extractAuthorUser(needsRawAuthor, parsed.authorLabel);
              parsed.authorIsAgent = needsIsAgent;
            }
            parsed.rawItem = { ...needsRec, ...(parsed.rawItem || {}), media: needsRec.media || parsed.rawItem?.media };
          }
          if (parsed.isAutoGroup && Array.isArray(parsed.members) && parsed.members.length > 1) {
            const hydratedMembers = [];
            const memberMedia = [];
            let memberMediaTotal = 0;
            let memberCommentsTotal = 0;
            for (const m of parsed.members) {
              if (!m || typeof m !== "object") continue;
              const mUid = str(m, "uid");
              const mNeeds = mUid
                ? (needsLookup?.get(`${parsed.projectId}\n${mUid}`)
                  || (parsed.projectId === currentProjectId ? needsLookup?.get(mUid) : null))
                : null;
              const mUnit = (mUid && unitLookup && parsed.projectId === currentProjectId) ? unitLookup.get(mUid) : null;
              const mergedMember = {
                ...(mUnit || {}),
                ...(mNeeds || {}),
                ...m,
                review_note: firstNonEmpty(str(m, "review_note"), str(mNeeds, "review_note"), str(mUnit, "review_note")),
                review_anchors: mNeeds?.review_anchors || m.review_anchors || m.anchors || [],
                media: (Array.isArray(mNeeds?.media) && mNeeds.media.length)
                  ? mNeeds.media
                  : ((Array.isArray(mUnit?.media) && mUnit.media.length) ? mUnit.media : (Array.isArray(m.media) ? m.media : [])),
              };
              hydratedMembers.push(mergedMember);
              memberMediaTotal += Math.max(
                parseCountField(mergedMember.media_count),
                parseCountField(mergedMember.own_media),
                mergedMember.media.length,
              );
              memberCommentsTotal += parseCommentCount(mergedMember);
              for (const entry of mergedMember.media) {
                if (entry && typeof entry === "object") {
                  memberMedia.push({ ...entry, from: entry.from || { uid: mUid, title: mergedMember.title } });
                }
              }
            }
            parsed.members = hydratedMembers;
            parsed.pendingCount = Math.max(parsed.pendingCount || 0, hydratedMembers.length);
            if (memberMedia.length) {
              const combinedMedia = extractMediaRefs(
                { media: [...(Array.isArray(parsed.rawItem?.media) ? parsed.rawItem.media : []), ...memberMedia] },
                parsed.bodyText || "",
                parsed.reviewNote || "",
                { projectId: parsed.projectId, currentProjectId },
              );
              if (combinedMedia.length) parsed.media = combinedMedia;
            }
            parsed.mediaCount = Math.max(parsed.mediaCount || 0, memberMediaTotal, parsed.media.length);
            parsed.commentCount = Math.max(parsed.commentCount || 0, memberCommentsTotal);
            parsed.rawItem = { ...(parsed.rawItem || {}), members: hydratedMembers };
          }
          if (unitLookup && parsed.projectId === currentProjectId) {
            const fullUnit = unitLookup.get(parsed.unitUid);
            if (fullUnit) {
              if (!parsed.media.length) {
                parsed.media = extractMediaRefs(fullUnit, fullUnit.body || "", fullUnit.review_note || "", {
                  projectId: parsed.projectId,
                  currentProjectId,
                });
              }
              parsed.mediaCount = Math.max(
                parsed.mediaCount || 0,
                parseCountField(fullUnit.media_count),
                parseCountField(fullUnit.own_media),
                Array.isArray(fullUnit.media) ? fullUnit.media.length : 0,
                parsed.media.length,
              );
              parsed.commentCount = Math.max(parsed.commentCount || 0, parseCommentCount(fullUnit));
              if (!parsed.excerpt && fullUnit.body) {
                parsed.excerpt = foldExcerpt(fullUnit.body, 220);
              }
              if (!parsed.assignee && (fullUnit.assignee_effective || fullUnit.assignee)) {
                parsed.assignee = String(fullUnit.assignee_effective || fullUnit.assignee).trim();
                parsed.assigneeFrom = fullUnit.assignee_from || null;
              }
              const unitBranches = extractBranches(fullUnit);
              if (unitBranches.length) parsed.branches = [...new Set([...(parsed.branches || []), ...unitBranches])];
              if (Array.isArray(fullUnit.tags) && fullUnit.tags.length) {
                parsed.tags = [...new Set([...(parsed.tags || []), ...fullUnit.tags.filter((x) => typeof x === "string")])];
              }
              const unitAt = firstNonEmpty(str(fullUnit, "updated_at"), str(fullUnit, "review_since"), str(fullUnit, "created_at"));
              if (unitAt && (!parsed.updatedAt || parseTimestampMs(unitAt) > parseTimestampMs(parsed.updatedAt))) {
                parsed.updatedAt = unitAt;
              }
            }
          }
        } else if (parsed.targetKind === "review_group" && parsed.reviewGroupId) {
          const needsRec = needsLookup?.get(`${parsed.projectId}\n${parsed.reviewGroupId}`)
            || (parsed.projectId === currentProjectId ? needsLookup?.get(parsed.reviewGroupId) : null);
          if (needsRec) {
            const members = Array.isArray(needsRec.members) ? needsRec.members : (parsed.members || []);
            parsed.members = members;
            parsed.pendingCount = Math.max(parsed.pendingCount || 0, members.length);
            if (needsRec.summary) parsed.summary = String(needsRec.summary).trim();
            if (!parsed.reviewNote && needsRec.review_note) parsed.reviewNote = String(needsRec.review_note).trim();
            if (!parsed.bodyText && (parsed.summary || parsed.reviewNote)) {
              parsed.bodyText = parsed.summary || parsed.reviewNote;
            }
            if (!parsed.excerpt && (parsed.summary || parsed.reviewNote)) {
              parsed.excerpt = foldExcerpt(parsed.summary || parsed.reviewNote, 220);
            }
            if (!parsed.round && (needsRec.round || needsRec.review_round)) {
              parsed.round = Number(needsRec.round || needsRec.review_round) || 0;
            }
            if (needsRec.review_kind) parsed.reviewKind = String(needsRec.review_kind).toLowerCase();
            if (!parsed.assignee) {
              const rgAssignee = firstNonEmpty(
                str(needsRec, "assignee_effective"),
                str(needsRec, "assignee"),
                ...(members || []).map((m) => firstNonEmpty(str(m, "assignee_effective"), str(m, "assignee"))),
              );
              if (rgAssignee) parsed.assignee = rgAssignee;
            }
            const gComments = Array.isArray(needsRec.comments) ? needsRec.comments : (parsed.groupComments || []);
            parsed.groupComments = gComments;
            parsed.commentCount = Math.max(
              parsed.commentCount || 0,
              parseCommentCount(needsRec),
              gComments.length,
            );
            if (Array.isArray(needsRec.anchors) && needsRec.anchors.length) parsed.reviewAnchors = needsRec.anchors;
            const needsBranches = extractBranches(needsRec);
            if (needsBranches.length) parsed.branches = [...new Set([...(parsed.branches || []), ...needsBranches])];
            const rgAt = firstNonEmpty(str(needsRec, "updated_at"), str(needsRec, "review_since"), str(needsRec, "since"), str(needsRec, "created_at"));
            if (rgAt && (!parsed.updatedAt || parseTimestampMs(rgAt) > parseTimestampMs(parsed.updatedAt))) {
              parsed.updatedAt = rgAt;
            }
            const memberMedia = [];
            let memberMediaTotal = 0;
            for (const m of members) {
              if (!m || typeof m !== "object") continue;
              memberMediaTotal += Math.max(
                parseCountField(m.media_count),
                parseCountField(m.own_media),
                Array.isArray(m.media) ? m.media.length : 0,
              );
              if (!Array.isArray(m.media) || !m.media.length) continue;
              for (const entry of m.media) {
                if (entry && typeof entry === "object") memberMedia.push({ ...entry, from: entry.from || { uid: m.uid, title: m.title } });
              }
            }
            const richMedia = extractMediaRefs(
              { ...needsRec, media: [...(Array.isArray(needsRec.media) ? needsRec.media : []), ...memberMedia] },
              parsed.summary || "",
              parsed.reviewNote || "",
              { projectId: parsed.projectId, currentProjectId },
            );
            if (richMedia.length) parsed.media = richMedia;
            parsed.mediaCount = Math.max(
              parsed.mediaCount || 0,
              parseCountField(needsRec.media_count),
              memberMediaTotal,
              parsed.media.length,
            );
            parsed.rawItem = {
              ...needsRec,
              ...(parsed.rawItem || {}),
              members,
              summary: needsRec.summary ?? parsed.rawItem?.summary,
              review_note: needsRec.review_note ?? parsed.rawItem?.review_note,
              comments: needsRec.comments ?? parsed.rawItem?.comments,
              review_kind: needsRec.review_kind ?? parsed.rawItem?.review_kind,
            };
          }
        }
        const prev = dedup.get(parsed.stableKey);
        if (!prev) {
          dedup.set(parsed.stableKey, parsed);
        } else {
          const mergedGroups = [...new Set([...(prev.groups || []), ...(parsed.groups || [])])];
          const winner = (KIND_PRIORITY[parsed.kind] || 0) > (KIND_PRIORITY[prev.kind] || 0) ? parsed : prev;
          const loser = winner === parsed ? prev : parsed;
          const mergedMedia = winner.media?.length ? winner.media : loser.media;
          dedup.set(parsed.stableKey, {
            ...winner,
            groups: mergedGroups,
            unread: winner.unread || loser.unread,
            assignedKey: winner.assignedKey || loser.assignedKey,
            replyId: winner.replyId ?? loser.replyId ?? null,
            replyKey: winner.replyKey || loser.replyKey || "",
            noticeAction: winner.noticeAction || loser.noticeAction || "",
            noticeNoComment: Boolean(winner.noticeNoComment || loser.noticeNoComment),
            media: mergedMedia,
            mediaCount: Math.max(winner.mediaCount || 0, loser.mediaCount || 0, mergedMedia?.length || 0),
            commentCount: Math.max(winner.commentCount || 0, loser.commentCount || 0),
            isAutoGroup: Boolean(winner.isAutoGroup || loser.isAutoGroup),
            members: (winner.members?.length ? winner.members : loser.members) || [],
            branches: [...new Set([...(winner.branches || []), ...(loser.branches || [])])],
          });
        }
      }
    }
  }
  return enrichFeedMediaFromCatalog([...dedup.values()]);
}

const PENDING_SETUP_STATES = new Set(["draft", "stale", "proposed"]);

/**
 * Builds a board-shaped setup confirmation item from a `/api/skills/setup/state`
 * payload when one or more valid layers ("project", "user") await confirmation
 * by the current viewer. Returns `null` when nothing awaits confirmation.
 */
export function setupBoardItemFromState(project = {}, setupState = null) {
  if (!setupState || typeof setupState !== "object") return null;
  const projectId = project?.id || "local";
  const layers = [];
  const states = [];
  const digests = [];
  const digestParts = [];
  const resources = [];
  const resSeen = new Set();
  const summaries = [];
  let changeCount = 0;
  let latestMs = 0;
  let latestAt = "";
  let by = "";

  const pushRes = (name) => {
    const clean = String(name || "").trim();
    if (!clean || resSeen.has(clean) || resources.length >= 6) return;
    resSeen.add(clean);
    resources.push(clean);
  };

  for (const layerName of ["project", "user"]) {
    const info = layerName === "project"
      ? (setupState.layers?.project || (setupState.state ? { state: setupState.state, digest: setupState.digest } : null))
      : (setupState.layers?.user || null);
    if (!info || !PENDING_SETUP_STATES.has(info.state)) continue;
    if (info.valid === false || info.can_confirm === false) continue;
    if (layerName === "user" && isHostOnlyUserDraft(setupState)) continue;
    const digest = String(info.digest || "");
    layers.push(layerName);
    states.push(info.state);
    digests.push(digest);
    digestParts.push(`${layerName}:${digest}`);
    const ch = info.changes || {};
    const parts = [];
    if (ch.baseline === "confirmed") {
      for (const r of Array.isArray(ch.resources) ? ch.resources : []) {
        changeCount += 1;
        const n = String(r?.name || r?.id || "").trim();
        pushRes(n);
        if (n) parts.push(r.change === "added" ? `+${n}` : r.change === "removed" ? `-${n}` : n);
      }
      for (const f of Array.isArray(ch.fields) ? ch.fields : []) {
        changeCount += 1;
        if (f?.field) parts.push(String(f.field));
      }
      for (const p of Array.isArray(ch.policies) ? ch.policies : []) {
        changeCount += 1;
        if (p?.field) parts.push(`policy:${p.field}`);
      }
      for (const l of Array.isArray(ch.locations) ? ch.locations : []) {
        changeCount += 1;
        const n = String(l?.resource || "").replace(/^(project|u:[^/]+)\//, "");
        pushRes(n);
        if (n) parts.push(n);
      }
    }
    if (!parts.length) {
      const prof = layerName === "project" ? (setupState.project_layer?.profile || setupState.profile || {}) : (setupState.mine?.profile || {});
      for (const r of Array.isArray(prof.resources) ? prof.resources : []) {
        const n = String(r?.name || r?.id || "").trim();
        pushRes(n);
        if (n && parts.length < 6) parts.push(n);
      }
    }
    if (parts.length) summaries.push([...new Set(parts)].slice(0, 6).join(", "));
    const at = String(info.updated_at || "");
    const ms = parseTimestampMs(at);
    if (ms > latestMs || (!latestAt && at)) {
      latestMs = ms;
      latestAt = at;
      by = String(info.updated_by || "");
    } else if (!by && info.updated_by) {
      by = String(info.updated_by);
    }
  }
  if (!layers.length) return null;
  const hasProject = layers.includes("project");
  const hasUser = layers.includes("user");
  const title = hasProject && hasUser
    ? "Confirm project & personal setup"
    : (hasUser ? "Confirm personal setup" : "Confirm project setup");
  const summary = summaries.join(" · ") || "Setup changes waiting for your confirmation";
  const key = `setup:${projectId}:${digestParts.join("+")}`;
  return {
    key,
    keys: [key],
    kind: "setup",
    target_kind: "setup",
    review_kind: "approval",
    layers,
    states,
    digests,
    change_count: changeCount,
    resources,
    title,
    summary,
    excerpt: summary,
    lines: [],
    by,
    updated_by: by,
    since: latestAt,
    updated_at: latestAt,
    count: layers.length,
    new: true,
  };
}

/** Fallback feed built directly from current project's `needsYou`, `needsReplies`, `needsAssigned`, `units`, `sessions`, and `setupState`. */
export function parseProjectFallbackFeed({
  project = {},
  needsYou = [],
  needsReplies = [],
  needsAssigned = [],
  units = [],
  sessions = [],
  setupState = null,
} = {}) {
  const projectId = project?.id || "local";
  const projectName = project?.name || projectId;
  const dedup = new Map();
  const unitMap = new Map((units || []).map((u) => [u.uid || u.id, u]));

  const upsert = (parsed) => {
    if (!parsed) return;
    const prev = dedup.get(parsed.stableKey);
    if (!prev) {
      dedup.set(parsed.stableKey, parsed);
      return;
    }
    const mergedGroups = [...new Set([...(prev.groups || []), ...(parsed.groups || [])])];
    const winner = (KIND_PRIORITY[parsed.kind] || 0) > (KIND_PRIORITY[prev.kind] || 0) ? parsed : prev;
    const loser = winner === parsed ? prev : parsed;
    const mergedMedia = winner.media?.length ? winner.media : loser.media;
    dedup.set(parsed.stableKey, {
      ...winner,
      groups: mergedGroups,
      unread: winner.unread || loser.unread,
      assignedKey: winner.assignedKey || loser.assignedKey,
      replyId: winner.replyId ?? loser.replyId ?? null,
      replyKey: winner.replyKey || loser.replyKey || "",
      noticeAction: winner.noticeAction || loser.noticeAction || "",
      noticeNoComment: Boolean(winner.noticeNoComment || loser.noticeNoComment),
      media: mergedMedia,
      mediaCount: Math.max(winner.mediaCount || 0, loser.mediaCount || 0, mergedMedia?.length || 0),
      commentCount: Math.max(winner.commentCount || 0, loser.commentCount || 0),
    });
  };

  for (const n of needsYou || []) {
    const unit = unitMap.get(n.uid || n.unit_uid || n.id) || {};
    const merged = { ...unit, ...n, media: (n.media && n.media.length) ? n.media : unit.media };
    const g = n.kind === "decision" ? "decision" : n.kind === "reply" || n.kind === "question" ? "reply" : "review";
    upsert(fromBoardItem({ id: projectId, name: projectName }, merged, g, { currentProjectId: projectId }));
  }

  for (const r of needsReplies || []) {
    if (!r || r.new === false) continue;
    upsert(fromBoardItem({ id: projectId, name: projectName }, r, "reply", { currentProjectId: projectId }));
  }

  for (const batch of needsAssigned || []) {
    const batchUnits = Array.isArray(batch?.units) ? batch.units : (batch?.uid ? [batch] : []);
    for (const u of batchUnits) {
      const full = unitMap.get(u.uid) || {};
      const merged = {
        ...full,
        ...u,
        by: u.by || batch.by,
        by_name: u.by_name || batch.by_name,
        by_label: u.by_label || batch.by_label,
        at: u.at || batch.at,
        new: u.new ?? batch.new,
        key: u.key || (u.uid ? `a:${u.uid}` : ""),
      };
      upsert(fromBoardItem({ id: projectId, name: projectName }, merged, "assigned", { currentProjectId: projectId }));
    }
  }

  for (const s of sessions || []) {
    if (!s || !["running", "waiting", "waiting_user", "active"].includes(String(s.state || s.status || "").toLowerCase())) continue;
    upsert(fromBoardItem({ id: projectId, name: projectName }, s, "session", { currentProjectId: projectId }));
  }
  if (setupState) {
    const setupItem = setupBoardItemFromState({ id: projectId, name: projectName }, setupState);
    if (setupItem) {
      upsert(fromBoardItem({ id: projectId, name: projectName }, setupItem, "review", { currentProjectId: projectId }));
    }
  }
  return enrichFeedMediaFromCatalog([...dedup.values()]);
}

export function extractProjectOptions(boardJson, items = []) {
  const names = new Map();
  const counts = new Map();
  const unreads = new Map();
  const running = new Map();

  for (const p of boardJson?.projects || []) {
    if (!p?.id) continue;
    names.set(p.id, p.name || p.id);
    const run = Number(p.pulse?.agents?.running) || 0;
    if (run > 0) running.set(p.id, run);
  }
  for (const it of items || []) {
    if (!it?.projectId) continue;
    if (!names.has(it.projectId)) names.set(it.projectId, it.projectName || it.projectId);
    counts.set(it.projectId, (counts.get(it.projectId) || 0) + 1);
    if (it.unread) unreads.set(it.projectId, (unreads.get(it.projectId) || 0) + 1);
  }
  return [...names.entries()].map(([id, name]) => ({
    id,
    name,
    itemCount: counts.get(id) || 0,
    unreadCount: unreads.get(id) || 0,
    runningAgents: running.get(id) || 0,
  }));
}

/** Smart Zhihu 「推荐」 ranking ("重要的和新的排前面"). */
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
export function commentSubUnreadCounts(items, { projectIds = null, branch = "", assignee = "", query = "" } = {}) {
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
    if (hasQuery && searchMatchScore(it, query) <= 0) continue;
    counts.all += 1;
    counts[sub] = (counts[sub] || 0) + 1;
  }
  return counts;
}

/** Count matching items per sub-tab inside the Comment channel. */
export function commentSubCounts(items, { projectIds = null, branch = "", assignee = "", query = "" } = {}) {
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
    if (!matchesChannel(it, ch)) return false;
    if (ch === "comment" && sub !== "all" && commentSubKind(it) !== sub) return false;
    if (hasQuery && searchMatchScore(it, query) <= 0) return false;
    return true;
  });
}

function matchesBranch(item, branch) {
  if (!branch) return true;
  const list = Array.isArray(item?.branches) ? item.branches.filter(Boolean) : [];
  if (branch === NO_BRANCH_VALUE) return list.length === 0;
  return list.some((b) => b === branch || b.startsWith(`${branch}/`));
}

function matchesAssignee(item, assignee) {
  if (!assignee) return true;
  const cur = String(item?.assignee || "").trim();
  if (assignee === NO_ASSIGNEE_VALUE) return !cur;
  return cur === assignee;
}

/** Count unread matching items per channel for orange vs grey tab bubbles. */
export function channelUnreadCounts(items, { projectIds = null, branch = "", assignee = "", query = "" } = {}) {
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
    if (hasQuery && searchMatchScore(it, query) <= 0) continue;
    for (const ch of SIMPLE_FEED_CHANNELS) {
      if (matchesChannel(it, ch)) counts[ch] += 1;
    }
  }
  return counts;
}

/** Count matching items per channel for tab badges. */
export function channelCounts(items, { projectIds = null, branch = "", assignee = "", query = "" } = {}) {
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
    if (hasQuery && searchMatchScore(it, query) <= 0) continue;
    for (const ch of SIMPLE_FEED_CHANNELS) {
      if (matchesChannel(it, ch)) counts[ch] += 1;
    }
  }
  return counts;
}

// ------------------------------------------------ Smart Fuzzy Search & Ranking
const WORD_BOUNDARY_RE = /[\s/_\-.:,，。、（）()【】[\]·#]/;

function foldSearchText(raw) {
  return String(raw || "")
    .replace(/[！-～]/g, (ch) => String.fromCharCode(ch.charCodeAt(0) - 0xFEE0))
    .replace(/　/g, " ")
    .toLowerCase()
    .replace(/\s+/g, " ")
    .trim();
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

  // Full-phrase bonus first.
  const phraseScore = scoreSingleTerm(qFold);
  const terms = qFold.split(/\s+/).filter(Boolean);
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
  for (const term of terms) {
    const s = scoreSingleTerm(term);
    if (s > 0) {
      matchedCount += 1;
      sumScores += s;
    }
  }
  const required = terms.length === 2 ? 2 : Math.ceil(terms.length * 0.65);
  if (matchedCount < required && phraseScore <= 0) return 0;

  const avg = matchedCount ? (sumScores / terms.length) : 0;
  const coverageBonus = matchedCount === terms.length ? 120 : 0;
  return Math.max(phraseScore, avg + coverageBonus);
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
  if (relevance <= 0) {
    const remoteQuery = String(item.remoteMatchedQuery || "").trim();
    const isRemoteMatch = remoteQuery
      ? remoteQuery.toLowerCase() === trimmed.toLowerCase()
      : item.serverMatch === true;
    if (!isRemoteMatch) return 0;
    relevance = 120;
  }
  const heat = hotScore(item, nowMs);
  const rec = recommendScore(item, nowMs);
  const activityBoost = Math.min(140, heat * 0.45 + rec * 0.28);
  const relevanceGate = Math.min(1, relevance / 180);
  return relevance + activityBoost * relevanceGate;
}

export function filterFeedItems(items, {
  projectIds = null,
  channel = "all",
  commentSub = "all",
  branch = "",
  assignee = "",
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
