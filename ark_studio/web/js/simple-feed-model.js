// Pure, dependency-free data model for Desktop Simple Mode's Zhihu-style Reading Feed,
// Hot List, and Xiaohongshu Visual Waterfall — aligned with ARK's NeedsYou & APK SimpleFeedModel.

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

const FILE_EXT_MIME_MAP = {
  "application/vnd.android.package-archive": "APK",
  "application/pdf": "PDF",
  "application/json": "JSON",
  "application/zip": "ZIP",
  "application/x-zip-compressed": "ZIP",
  "application/gzip": "GZ",
  "application/x-gzip": "GZ",
  "application/x-tar": "TAR",
  "text/plain": "TXT",
  "text/markdown": "MD",
  "text/csv": "CSV",
  "text/html": "HTML",
  "text/css": "CSS",
  "text/javascript": "JS",
  "application/javascript": "JS",
  "text/x-python": "PY",
  "application/xml": "XML",
  "text/xml": "XML",
};

const FILE_EXT_KIND_MAP = {
  APK: "apk", IPA: "apk", AAB: "apk", DMG: "apk", DEB: "apk", RPM: "apk", EXE: "apk", MSI: "apk",
  PY: "code", JS: "code", MJS: "code", CJS: "code", TS: "code", TSX: "code", JSX: "code",
  GO: "code", RS: "code", JAVA: "code", KT: "code", KTS: "code", C: "code", H: "code",
  CC: "code", CPP: "code", HPP: "code", CS: "code", RB: "code", PHP: "code", SWIFT: "code",
  SH: "code", BASH: "code", ZSH: "code", SQL: "code", HTML: "code", CSS: "code", SCSS: "code",
  VUE: "code", SVELTE: "code", DART: "code", LUA: "code", R: "code", M: "code", GRADLE: "code",
  LOG: "log", OUT: "log", ERR: "log", TRACE: "log", DIFF: "log", PATCH: "log",
  JSON: "data", JSONL: "data", YAML: "data", YML: "data", TOML: "data", INI: "data",
  XML: "data", CSV: "data", TSV: "data", PARQUET: "data", DB: "data", SQLITE: "data",
  MD: "doc", TXT: "doc", PDF: "doc", DOC: "doc", DOCX: "doc", XLS: "doc", XLSX: "doc", PPT: "doc", PPTX: "doc",
  ZIP: "archive", TAR: "archive", GZ: "archive", TGZ: "archive", BZ2: "archive", XZ: "archive", "7Z": "archive", RAR: "archive", WHL: "archive",
  MP3: "audio", WAV: "audio", OGG: "audio", OGA: "audio", M4A: "audio", AAC: "audio", FLAC: "audio", OPUS: "audio",
};

/**
 * Extracts a clean uppercase file extension badge (e.g. ".APK", ".PY", ".LOG")
 * and semantic category ("apk" | "code" | "log" | "data" | "doc" | "archive" |
 * "audio" | "file") for non-media attachments so UI cards never show a broken "?".
 */
export function fileExtensionInfo(media = {}) {
  const pathCandidates = [media?.sourceUrl, media?.source_url, media?.filename, media?.url, media?.raw_url];
  let ext = "";
  for (const raw of pathCandidates) {
    const clean = String(raw || "").split(/[?#]/)[0].trim();
    if (!clean || /\/api\/media\/\d+\/(raw|thumb|poster)$/i.test(clean)) continue;
    const base = clean.split("/").pop() || "";
    const match = /\.([a-z][a-z0-9]{0,7}|7z)$/i.exec(base);
    if (match) {
      ext = match[1].toUpperCase();
      break;
    }
  }
  if (!ext && media?.caption) {
    const cap = String(media.caption);
    const match = /(?:^|[\s([{"'`/])[^\s/()[\]{}"'`]+\.([a-z][a-z0-9]{0,7}|7z)(?=$|[\s)\]}"'`,;:])/i.exec(cap);
    if (match) ext = match[1].toUpperCase();
  }
  if (!ext && media?.mime) {
    const mime = String(media.mime).split(";")[0].trim().toLowerCase();
    ext = FILE_EXT_MIME_MAP[mime] || "";
  }
  if (!ext && media?.caption) {
    const cap = String(media.caption);
    if (/\bapk\b/i.test(cap)) ext = "APK";
    else if (/\bpdf\b/i.test(cap)) ext = "PDF";
    else if (/\blog\b/i.test(cap)) ext = "LOG";
  }
  if (!ext) {
    const kind = String(media?.mediaKind || media?.kind || "").toLowerCase();
    if (kind === "audio") return { ext: "AUDIO", label: "AUDIO", kind: "audio" };
    if (kind === "pdf") return { ext: "PDF", label: "PDF", kind: "doc" };
    return { ext: "", label: "FILE", kind: "file" };
  }
  return {
    ext,
    label: ext,
    kind: FILE_EXT_KIND_MAP[ext] || "file",
  };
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

  const isCommentNotice = g === "reply" || g === "question"
    || itemKind === "mention" || itemKind === "agent_reply" || itemKind === "reply" || itemKind === "question";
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
    str(item, "updated_at"),
    str(item, "last_activity_at"),
    str(item, "review_since"),
    str(item, "since"),
    str(item, "at"),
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
  const extractReplyId = () => {
    for (const v of [item.id, item.comment_id, item.message_id]) {
      if (v !== undefined && v !== null && String(v).trim() !== "") return v;
    }
    const m = /^[a-z]+:(\d+)$/i.exec(replyKey);
    return m ? Number(m[1]) : null;
  };
  const replyId = isCommentNotice ? extractReplyId() : null;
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
    tags: Array.isArray(item.tags) ? item.tags.filter((x) => typeof x === "string") : [],
    branches: extractBranches(item),
    replyKind: isCommentNotice ? (itemKind || "reply") : "",
    replyId,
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
              Number(needsRec.comments_open) || 0,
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
            replyId: winner.replyId ?? loser.replyId ?? null,
            replyKey: winner.replyKey || loser.replyKey || "",
            media: winner.media?.length ? winner.media : loser.media,
            branches: [...new Set([...(winner.branches || []), ...(loser.branches || [])])],
          });
        }
      }
    }
  }
  return enrichFeedMediaFromCatalog([...dedup.values()]);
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
      replyId: winner.replyId ?? loser.replyId ?? null,
      replyKey: winner.replyKey || loser.replyKey || "",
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
  if (channel === "all") return item.kind !== "session";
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
  const peopleText = [item.assignee, item.authorLabel, item.authorUser, item.projectName].filter(Boolean).join(" ");
  const bodyText = [item.excerpt, item.bodyText, item.kind].filter(Boolean).join(" ");

  const scoreSingleTerm = (term) => {
    let best = 0;
    if (uidText) {
      const termUid = normalizedUidCompact(term);
      const uNorm = normalizedUidCompact(item.unitUid || item.uid || "");
      if (termUid && uNorm && uNorm === termUid) {
        best = Math.max(best, 920);
      } else {
        const s = fuzzyTextScore(uidText, term);
        if (s > 0) best = Math.max(best, s * 860);
      }
    }
    const titleScore = fuzzyTextScore(titleText, term);
    if (titleScore > 0) best = Math.max(best, titleScore * 680);

    const noteScore = fuzzyTextScore(reviewNoteText, term);
    if (noteScore > 0) best = Math.max(best, noteScore * 420);

    const branchScore = fuzzyTextScore(branchText, term);
    if (branchScore > 0) best = Math.max(best, branchScore * 380);

    const peopleScore = fuzzyTextScore(peopleText, term);
    if (peopleScore > 0) best = Math.max(best, peopleScore * 340);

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
  const relevance = searchMatchScore(item, query);
  if (relevance <= 0) return 0;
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
