// Pure, dependency-free data model for Desktop Simple Mode's Zhihu-style Reading Feed,
// Hot List, and Xiaohongshu Visual Waterfall — aligned with ARK's NeedsYou & APK SimpleFeedModel.

export const SIMPLE_FEED_CHANNELS = [
  "all",        // 推荐
  "hot",        // 热榜
  "approval",   // 审批
  "acceptance", // 验收
  "decision",   // 决策
  "comment",    // 评论（包括 @、评论回复、agent 评论回复）
  "assigned",   // 分配给我
];

export const SIMPLE_FEED_LAYOUTS = ["reading", "waterfall", "lines"];
const LAYOUT_STORAGE_KEY = "ark.simpleFeed.layout.v1";

const KIND_PRIORITY = {
  decision: 6,
  approval: 5,
  acceptance: 4,
  delivery: 4,
  comment: 3,
  assigned: 2,
  session: 2,
  other: 1,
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

export function loadSimpleFeedLayout(storage = typeof localStorage !== "undefined" ? localStorage : null) {
  try {
    const v = storage?.getItem?.(LAYOUT_STORAGE_KEY);
    return SIMPLE_FEED_LAYOUTS.includes(v) ? v : "reading";
  } catch {
    return "reading";
  }
}

export function saveSimpleFeedLayout(layout, storage = typeof localStorage !== "undefined" ? localStorage : null) {
  const next = SIMPLE_FEED_LAYOUTS.includes(layout) ? layout : "reading";
  try {
    storage?.setItem?.(LAYOUT_STORAGE_KEY, next);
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
  const itemKind = str(item, "kind").toLowerCase();
  const reviewKind = str(item, "review_kind").toLowerCase();
  const type = str(item, "type").toLowerCase();

  if (g === "session" || itemKind === "session") return "session";
  if (g === "reply" || itemKind === "reply" || itemKind === "mention" || itemKind === "agent_reply"
      || g === "comment" || g === "question" || itemKind === "question" || itemKind.includes("reply")) {
    return "comment";
  }
  if (g === "decision" || itemKind === "decision" || type === "decision") return "decision";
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
  return ["acceptance", "approval", "decision", "comment", "delivery"].includes(kind);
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
  const out = [];
  const push = (url, meta = {}) => {
    const resolved = scopeProjectApiUrl(url, projectId, currentProjectId);
    if (!resolved || seen.has(resolved)) return;
    seen.add(resolved);
    const isVideo = Boolean(meta.isVideo || VIDEO_EXT_RE.test(resolved));
    const isAudio = !isVideo && Boolean(meta.isAudio || AUDIO_EXT_RE.test(resolved));
    const isImage = !isVideo && !isAudio && Boolean(meta.isImage || IMAGE_EXT_RE.test(resolved));
    const mediaKind = isVideo ? "video" : isImage ? "image" : isAudio ? "audio" : "file";
    const thumb = meta.thumb_url ? scopeProjectApiUrl(meta.thumb_url, projectId, currentProjectId) : "";
    const poster = meta.poster_url ? scopeProjectApiUrl(meta.poster_url, projectId, currentProjectId) : "";
    out.push({
      id: meta.id ?? null,
      url: resolved,
      raw_url: resolved,
      thumb_url: thumb,
      poster_url: poster,
      caption: String(meta.caption || "").trim(),
      isVideo,
      isImage,
      isAudio,
      mediaKind,
      kind: mediaKind,
      mime: String(meta.mime || ""),
      from: meta.from || null,
      isNew: Boolean(meta.new),
    });
  };

  for (const key of ["media", "attachments", "images", "preview_media", "previews", "files"]) {
    const arr = item?.[key];
    if (!Array.isArray(arr)) continue;
    for (const entry of arr) {
      if (!entry) continue;
      if (typeof entry === "string") {
        push(entry);
        continue;
      }
      const pkind = String(entry.preview_kind || "").toLowerCase();
      const kind = String(entry.kind || entry.type || "").toLowerCase();
      const mime = String(entry.mime || entry.content_type || "").toLowerCase();
      const urlHint = String(entry.url || entry.filename || entry.raw_url || "");
      const isVideo = pkind === "video" || kind === "video" || mime.startsWith("video/") || VIDEO_EXT_RE.test(urlHint);
      const isAudio = !isVideo && (kind === "audio" || mime.startsWith("audio/") || AUDIO_EXT_RE.test(urlHint));
      const isImage = !isVideo && !isAudio && (
        pkind === "image" || kind === "image" || Boolean(entry.is_image) || Boolean(entry.thumb_url)
        || mime.startsWith("image/") || IMAGE_EXT_RE.test(urlHint)
      );
      const u = entry.raw_url
        || (entry.id != null ? mediaRawUrl(entry.id, projectId, currentProjectId) : "")
        || entry.url || "";
      if (!u) continue;
      const fallbackName = String(entry.url || entry.filename || "").split("/").pop() || "";
      push(u, {
        id: entry.id ?? null,
        thumb_url: entry.thumb_url || "",
        poster_url: entry.poster_url || "",
        caption: entry.caption || entry.filename || entry.from?.title || fallbackName,
        isVideo,
        isImage,
        isAudio,
        mime,
        from: entry.from || null,
        new: Boolean(entry.new),
      });
    }
  }

  const combined = `${reviewNote || ""}\n${bodyText || ""}`;
  for (const m of combined.matchAll(MD_IMAGE_RE)) {
    push(m[2], { caption: m[1], isVideo: VIDEO_EXT_RE.test(m[2]), isImage: !VIDEO_EXT_RE.test(m[2]) });
  }
  for (const m of combined.matchAll(STANDALONE_MEDIA_RE)) {
    if (out.length < 8) {
      push(mediaRawUrl(m[1], projectId, currentProjectId), { isImage: true });
    }
  }
  for (const m of combined.matchAll(RAW_MEDIA_URL_RE)) {
    push(mediaRawUrl(m[1], projectId, currentProjectId), { isImage: true });
  }
  return out;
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

export function extractBranchOptions(items, { projectIds = null } = {}) {
  if (!Array.isArray(items) || !items.length) return [];
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const counts = new Map();
  for (const it of items) {
    if (!it || !Array.isArray(it.branches) || !it.branches.length) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    for (const b of it.branches) {
      counts.set(b, (counts.get(b) || 0) + 1);
    }
  }
  return [...counts.entries()]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => (b.count - a.count) || a.name.localeCompare(b.name));
}

export function fromBoardItem(rawProject, item, groupKey, { currentProjectId = "" } = {}) {
  if (!item || typeof item !== "object") return null;
  const projectId = rawProject ? str(rawProject, "id") : str(item, "project_id");
  const projectName = firstNonEmpty(rawProject ? str(rawProject, "name") : str(item, "project_name"), projectId);

  const g = String(groupKey || "").toLowerCase();
  const itemKind = str(item, "kind").toLowerCase();
  let kind = classifyFeedKind(groupKey, item);
  const unitType = str(item, "type");
  const status = firstNonEmpty(str(item, "status"), g === "review" ? "review" : "");
  const unread = Boolean(item.new || item.unread);

  let targetKind = "preview_only";
  let unitUid = "";
  let sessionId = "";
  let reviewGroupId = "";
  let uid = "";

  const isCommentNotice = g === "reply" || itemKind === "mention" || itemKind === "agent_reply" || itemKind === "reply";
  const looksLikeSession = !isCommentNotice && (g === "session" || itemKind === "session"
    || (Boolean(str(item, "session_id")) && !str(item, "uid")));
  const looksLikeReviewGroup = !isCommentNotice && (itemKind === "review_group"
    || (g === "review" && Array.isArray(item.members) && !extractUnitUid(item)));

  if (isCommentNotice) {
    kind = "comment";
    unitUid = extractUnitUid(item);
    targetKind = "comment";
    uid = unitUid || firstNonEmpty(str(item, "key"), str(item, "target"), str(item, "id"));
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
    str(item, "actor"),
    str(item, "agent"),
    str(item, "platform_label"),
    str(item, "platform"),
    str(item, "assignee_effective"),
    str(item, "assignee"),
  );
  const authorUser = extractAuthorUser(rawAuthor, authorLabel);
  const authorIsAgent = isAgentAuthor(item, rawAuthor, authorLabel);
  const assignee = firstNonEmpty(str(item, "assignee_effective"), str(item, "assignee"));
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
    reviewNote,
  );
  let media = extractMediaRefs(item, bodyText, reviewNote, { projectId, currentProjectId });
  if (looksLikeReviewGroup && members.length) {
    const memberItems = [];
    for (const m of members) {
      if (!m || !Array.isArray(m.media) || !m.media.length) continue;
      for (const entry of m.media) {
        if (entry && typeof entry === "object") memberItems.push({ ...entry, from: entry.from || { uid: m.uid, title: m.title } });
      }
    }
    if (memberItems.length) {
      const merged = extractMediaRefs({ media: [...(Array.isArray(item.media) ? item.media : []), ...memberItems] }, bodyText, reviewNote, { projectId, currentProjectId });
      if (merged.length > media.length) media = merged;
    }
  }
  const excerptSource = isCommentNotice
    ? firstNonEmpty(bodyText, reviewNote)
    : (reviewNote && bodyText && !bodyText.includes(reviewNote)
      ? `${reviewNote} ${bodyText}`
      : firstNonEmpty(reviewNote, bodyText));
  const excerpt = foldExcerpt(excerptSource, 220);

  const updatedAt = firstNonEmpty(
    str(item, "review_since"),
    str(item, "last_activity_at"),
    str(item, "at"),
    str(item, "updated_at"),
    str(item, "opened_at"),
    str(item, "created_at"),
  );
  const commentCount = Math.max(
    Number(item.comment_count) || 0,
    Number(item.comments_open) || 0,
    Array.isArray(item.comments) ? item.comments.length : 0,
  );
  const round = Math.max(Number(item.review_round) || 0, Number(item.round) || 0);
  const importance = parseImportance(item);
  const blocked = Boolean(item.blocked || item.is_blocked || status.toLowerCase() === "blocked");
  const overdue = Boolean(item.overdue || item.is_overdue || item.sla_breached);
  const pendingCount = Math.max(Number(item.pending_count) || 0, Array.isArray(item.members) ? item.members.length : 0);

  const replyKey = isCommentNotice ? firstNonEmpty(str(item, "key"), str(item, "id")) : "";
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
    excerpt,
    kind,
    groups: g ? [g] : [],
    unitType,
    status,
    unread,
    media,
    members,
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
    branches: extractBranches(item),
    replyKind: isCommentNotice ? (itemKind || "reply") : "",
    replyId: isCommentNotice ? (item.id ?? null) : null,
    replyKey,
    replyTarget: isCommentNotice ? str(item, "target") : "",
    assignedKey: g === "assigned" ? firstNonEmpty(str(item, "key"), unitUid ? `a:${unitUid}` : "") : "",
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
            if (!parsed.reviewNote && needsRec.review_note) parsed.reviewNote = String(needsRec.review_note).trim();
            if (!parsed.round && needsRec.review_round) parsed.round = Number(needsRec.review_round) || 0;
            if (needsRec.comments_open) parsed.commentCount = Math.max(parsed.commentCount, Number(needsRec.comments_open) || 0);
            if (Array.isArray(needsRec.review_anchors) && needsRec.review_anchors.length) {
              parsed.reviewAnchors = needsRec.review_anchors;
            }
            const needsBranches = extractBranches(needsRec);
            if (needsBranches.length) parsed.branches = [...new Set([...(parsed.branches || []), ...needsBranches])];
            if (needsRec.review_kind) {
              const rk = String(needsRec.review_kind).toLowerCase();
              parsed.reviewKind = rk;
              if (rk === "approval" && parsed.kind === "acceptance") parsed.kind = "approval";
            }
            if (!parsed.assignee && (needsRec.assignee_effective || needsRec.assignee)) {
              parsed.assignee = String(needsRec.assignee_effective || needsRec.assignee).trim();
              parsed.assigneeFrom = needsRec.assignee_from || null;
            }
            if (!parsed.authorLabel && (needsRec.author_label || needsRec.author || needsRec.by_label || needsRec.by)) {
              const rawA = firstNonEmpty(str(needsRec, "author"), str(needsRec, "by"), str(needsRec, "actor"));
              parsed.authorLabel = firstNonEmpty(str(needsRec, "author_label"), str(needsRec, "by_label"), rawA);
              parsed.authorUser = extractAuthorUser(rawA, parsed.authorLabel);
              parsed.authorIsAgent = isAgentAuthor(needsRec, rawA, parsed.authorLabel);
            }
            parsed.rawItem = { ...needsRec, ...(parsed.rawItem || {}), media: needsRec.media || parsed.rawItem?.media };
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
              if (!parsed.excerpt && fullUnit.body) {
                parsed.excerpt = foldExcerpt(fullUnit.body, 220);
              }
              if (!parsed.assignee && (fullUnit.assignee_effective || fullUnit.assignee)) {
                parsed.assignee = String(fullUnit.assignee_effective || fullUnit.assignee).trim();
                parsed.assigneeFrom = fullUnit.assignee_from || null;
              }
              const unitBranches = extractBranches(fullUnit);
              if (unitBranches.length) parsed.branches = [...new Set([...(parsed.branches || []), ...unitBranches])];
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
            const gComments = Array.isArray(needsRec.comments) ? needsRec.comments : (parsed.groupComments || []);
            parsed.groupComments = gComments;
            parsed.commentCount = Math.max(
              parsed.commentCount || 0,
              Number(needsRec.comments_open) || 0,
              gComments.length,
            );
            if (Array.isArray(needsRec.anchors) && needsRec.anchors.length) parsed.reviewAnchors = needsRec.anchors;
            const needsBranches = extractBranches(needsRec);
            if (needsBranches.length) parsed.branches = [...new Set([...(parsed.branches || []), ...needsBranches])];
            const memberMedia = [];
            for (const m of members) {
              if (!m || !Array.isArray(m.media) || !m.media.length) continue;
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
          dedup.set(parsed.stableKey, {
            ...winner,
            groups: mergedGroups,
            unread: winner.unread || loser.unread,
            assignedKey: winner.assignedKey || loser.assignedKey,
            media: winner.media?.length ? winner.media : loser.media,
            branches: [...new Set([...(winner.branches || []), ...(loser.branches || [])])],
          });
        }
      }
    }
  }
  return [...dedup.values()];
}

/** Fallback feed built directly from current project's `needsYou`, `needsReplies`, `needsAssigned`, `units`, and `sessions`. */
export function parseProjectFallbackFeed({
  project = {},
  needsYou = [],
  needsReplies = [],
  needsAssigned = [],
  units = [],
  sessions = [],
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
    dedup.set(parsed.stableKey, {
      ...winner,
      groups: mergedGroups,
      unread: winner.unread || loser.unread,
      assignedKey: winner.assignedKey || loser.assignedKey,
      media: winner.media?.length ? winner.media : loser.media,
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
  return [...dedup.values()];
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
  if (channel === "all") return true;
  if (channel === "hot") return isReviewableKind(item.kind);
  if (channel === "acceptance") return item.kind === "acceptance" || item.kind === "delivery";
  if (channel === "assigned") return item.kind === "assigned" || Boolean(item.groups?.includes("assigned"));
  return item.kind === channel;
}

function matchesBranch(item, branch) {
  if (!branch) return true;
  const list = Array.isArray(item?.branches) ? item.branches : [];
  return list.some((b) => b === branch || b.startsWith(`${branch}/`));
}

/** Count matching items per channel for tab badges. */
export function channelCounts(items, { projectIds = null, branch = "", query = "" } = {}) {
  const counts = {};
  for (const ch of SIMPLE_FEED_CHANNELS) counts[ch] = 0;
  if (!Array.isArray(items) || !items.length) return counts;
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const needle = String(query || "").trim().toLowerCase();
  for (const it of items) {
    if (!it) continue;
    if (projSet && !projSet.has(it.projectId)) continue;
    if (!matchesBranch(it, branch)) continue;
    if (!matchesQuery(it, needle)) continue;
    for (const ch of SIMPLE_FEED_CHANNELS) {
      if (matchesChannel(it, ch)) counts[ch] += 1;
    }
  }
  return counts;
}

function matchesQuery(item, needle) {
  if (!needle) return true;
  const hay = [
    item.title, item.uid, item.excerpt, item.bodyText, item.projectName, item.authorLabel, item.kind,
    ...(Array.isArray(item.branches) ? item.branches : []),
  ]
    .join(" ")
    .toLowerCase();
  return hay.includes(needle);
}

export function filterFeedItems(items, { projectIds = null, channel = "all", branch = "", query = "", nowMs = Date.now() } = {}) {
  if (!Array.isArray(items) || !items.length) return [];
  const projSet = projectIds && projectIds.size ? projectIds : null;
  const ch = SIMPLE_FEED_CHANNELS.includes(channel) ? channel : "all";
  const needle = String(query || "").trim().toLowerCase();

  const out = items.filter((it) => {
    if (!it) return false;
    if (projSet && !projSet.has(it.projectId)) return false;
    if (!matchesBranch(it, branch)) return false;
    if (!matchesChannel(it, ch)) return false;
    if (!matchesQuery(it, needle)) return false;
    return true;
  });

  if (ch === "hot") {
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
