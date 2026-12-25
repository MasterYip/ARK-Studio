// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Simple Feed media extraction/enrichment, author/branch/assignee extractors, and item signatures.
import { fileExtensionInfo } from "../media-ext.js";
import {
  AUDIO_EXT_RE, CODE_FENCE_RE, IMAGE_EXT_RE, MD_IMAGE_RE, MD_LINK_RE,
  NO_ASSIGNEE_VALUE, NO_BRANCH_VALUE, RAW_MEDIA_URL_RE, STANDALONE_MEDIA_RE,
  UNIT_UID_RE, VIDEO_EXT_RE, firstNonEmpty, str,
} from "./feed-storage.js";

export function mediaRawUrl(mediaId, projectId = "", currentProjectId = "") {
  const id = String(mediaId || "").trim();
  if (!id) return "";
  const base = `/api/media/${encodeURIComponent(id)}/raw`;
  if (projectId && projectId !== currentProjectId) {
    return `${base}?ark_project=${encodeURIComponent(projectId)}`;
  }
  return base;
}

const THUMB_SKIP_EXT_RE = /\.(?:svg|webp)(?:[?#\s]|$)/i;
const PDF_EXT_RE = /\.pdf(?:[?#]|$)/i;

/**
 * Returns the server thumbnail URL for an image preview card (/api/media/<id>/thumb)
 * with an optional width bucket (?w=...) so feed cards never flood HTTP/2 with
 * multi-MB /raw PNGs, while click-to-zoom lightbox and downloads still use raw_url.
 */
export function mediaThumbUrl(mediaRef, { width = 0, projectId = "", currentProjectId = "" } = {}) {
  if (!mediaRef || typeof mediaRef !== "object") return "";
  const hint = `${mediaRef.sourceUrl || ""} ${mediaRef.raw_url || ""} ${mediaRef.url || ""}`;
  let base = mediaRef.thumb_url ? scopeProjectApiUrl(mediaRef.thumb_url, projectId, currentProjectId) : "";
  if (!base && mediaRef.isImage && !THUMB_SKIP_EXT_RE.test(hint)) {
    const raw = String(mediaRef.raw_url || mediaRef.url || "").trim();
    const m = /^(\/api\/media\/\d+)\/raw(\?[^#]*)?$/.exec(raw);
    if (m) {
      base = scopeProjectApiUrl(`${m[1]}/thumb${m[2] || ""}`, projectId, currentProjectId);
    }
  }
  if (!base) return "";
  const w = Number(width) || 0;
  if (w > 0 && /\/api\/media\/\d+\/thumb(?:\?|$)/.test(base) && !/[?&]w=/.test(base)) {
    return `${base}${base.includes("?") ? "&" : "?"}w=${Math.round(w)}`;
  }
  return base;
}

export function scopeProjectApiUrl(href, projectId, currentProjectId) {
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
    const isPdf = !isVideo && !isAudio && Boolean(
      meta.isPdf || PDF_EXT_RE.test(hint) || String(meta.mime || "").split(";")[0].trim().toLowerCase() === "application/pdf",
    );
    const isImage = !isVideo && !isAudio && !isPdf && Boolean(meta.isImage || IMAGE_EXT_RE.test(hint));
    const mediaKind = isVideo ? "video" : isImage ? "image" : isAudio ? "audio" : isPdf ? "pdf" : "file";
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
      isPdf,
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
    const isPdf = !isVideo && !isAudio && (
      pkind === "pdf" || kind === "pdf" || mime.split(";")[0].trim() === "application/pdf" || PDF_EXT_RE.test(urlHint)
    );
    const isImage = !isVideo && !isAudio && !isPdf && (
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
      isPdf,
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
      const isPdf = !isVideo && !isAudio && (authoritativeRef ? Boolean(ref.isPdf) : Boolean(m.isPdf || ref.isPdf));
      const isImage = !isVideo && !isAudio && !isPdf && (authoritativeRef ? Boolean(ref.isImage) : Boolean(m.isImage || ref.isImage));
      const mediaKind = isVideo ? "video" : isImage ? "image" : isAudio ? "audio" : isPdf ? "pdf" : (ref.mediaKind || m.mediaKind || "file");
      const sourceUrl = m.sourceUrl || ref.sourceUrl || "";
      const caption = m.caption || ref.caption || "";
      const mime = m.mime || ref.mime || "";
      const extInfo = fileExtensionInfo({ sourceUrl, url: m.url, caption, mime, mediaKind });
      return {
        ...m,
        id,
        inferred: Boolean(m.inferred && ref.inferred),
        sourceUrl,
        isVideo,
        isAudio,
        isPdf,
        isImage,
        mediaKind,
        kind: mediaKind,
        mime,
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

export function extractAuthorUser(rawAuthor = "", authorLabel = "") {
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

export function isAgentAuthor(item, rawAuthor = "", authorLabel = "") {
  if (String(rawAuthor || "").trim().toLowerCase().startsWith("agent:")) return true;
  if (String(authorLabel || "").includes("/")) return true;
  if (item?.agent || item?.agent_session || item?.platform || item?.platform_label) return true;
  return false;
}

export function extractUnitUid(item) {
  for (const key of ["uid", "unit_uid", "unit", "unit_id", "ref_id"]) {
    const v = str(item, key);
    if (UNIT_UID_RE.test(v)) return v;
  }
  const id = str(item, "id");
  if (UNIT_UID_RE.test(id)) return id;
  return "";
}

export function extractBranches(item) {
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

/**
 * Returns deduplicated assignee identities matching an item (T-0730 / D-0589):
 * the unit's effective assignee, plus the comment/reply/waiting-session
 * recipient (`replyToUser`) on comment and waiting_answer/session items so
 * filtering by assignee keeps both "units I own" and "replies to me".
 */
export function itemAssignees(item) {
  const out = [];
  const seen = new Set();
  const add = (raw) => {
    const clean = String(raw || "").trim();
    if (!clean) return;
    const key = clean.toLowerCase();
    if (seen.has(key)) return;
    seen.add(key);
    out.push(clean);
  };
  add(item?.assignee);
  if (item?.kind === "comment" || item?.kind === "waiting_answer" || item?.kind === "session") {
    add(item?.replyToUser);
  }
  return out;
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
    const list = itemAssignees(it);
    if (!list.length) {
      unassignedCount += 1;
      continue;
    }
    for (const a of list) {
      const key = a.toLowerCase();
      const entry = counts.get(key);
      if (entry) {
        entry.count += 1;
        if (entry.name === key && a !== key) entry.name = a;
      } else {
        counts.set(key, { name: a, count: 1 });
      }
    }
  }
  const assignees = [...counts.values()]
    .sort((a, b) => (b.count - a.count) || a.name.localeCompare(b.name));
  return { assignees, unassignedCount, totalCount };
}

export function parseCountField(value) {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? Math.trunc(n) : 0;
}

export function parseCommentCount(obj) {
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
    it.authorSessionId || "",
    it.authorUser || "",
    it.assignee || "",
    it.replyToUser || "",
    it.noticeAction || "",
    it.claimChecks?.summary ? `${it.claimChecks.summary.total || 0}/${it.claimChecks.summary.errors || 0}/${it.claimChecks.summary.warnings || 0}` : "",
  ].join(":");
}

export function matchesBranch(item, branch) {
  if (!branch) return true;
  const list = Array.isArray(item?.branches) ? item.branches.filter(Boolean) : [];
  if (branch === NO_BRANCH_VALUE) return list.length === 0;
  return list.some((b) => b === branch || b.startsWith(`${branch}/`));
}

/**
 * T-0583: what the top pill of a feed card shows. Research lines (`branch:<name>`)
 * win over the `#project` pill: the first line becomes the pill with `extra` more
 * lines (`+N`), and the project stays as muted secondary text unless the feed is
 * scoped to one project. Review groups union their members' lines.
 * Returns `{ kind: "line"|"project"|"none", line, extra, lines, project }`.
 */
export function feedCardTopPill(item, { projectScoped = false, members = null } = {}) {
  const lines = extractBranches(item);
  const memberList = Array.isArray(members) ? members : [];
  for (const m of memberList) {
    for (const b of extractBranches(m)) if (!lines.includes(b)) lines.push(b);
  }
  const project = projectScoped ? "" : String(item?.projectName || "").trim();
  if (lines.length) return { kind: "line", line: lines[0], extra: lines.length - 1, lines, project };
  return { kind: project ? "project" : "none", line: "", extra: 0, lines, project };
}

export function matchesAssignee(item, assignee) {
  if (!assignee) return true;
  const list = itemAssignees(item);
  if (assignee === NO_ASSIGNEE_VALUE) return list.length === 0;
  const target = String(assignee).trim().toLowerCase();
  return list.some((a) => a.toLowerCase() === target);
}


