// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Simple Feed board/project feed parsers and setup board item normalizer.
import { isHostOnlyUserDraft } from "../setup-review-model.js";
import { extractSubmitterSessionId, extractSubmitterSessionProject } from "../submitter-model.js";
import {
  KIND_PRIORITY, classifyFeedKind, firstNonEmpty, foldExcerpt,
  isReviewableKind, normalizeImportance, parseImportance, parseTimestampMs, str,
} from "./feed-storage.js";
import {
  enrichFeedMediaFromCatalog, extractAuthorUser, extractBranches, extractMediaRefs,
  extractUnitUid, isAgentAuthor, mediaRawUrl, parseCommentCount, parseCountField,
  scopeProjectApiUrl,
} from "./feed-media.js";

export function fromBoardItem(rawProject, item, groupKey, { currentProjectId = "", viewerUser = "" } = {}) {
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
  const authorSessionId = sessionId || extractSubmitterSessionId(item);
  const authorSessionProjectId = extractSubmitterSessionProject(item);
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
  const replyToUser = (isCommentNotice || looksLikeSession) ? firstNonEmpty(str(item, "to"), viewerUser) : "";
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
    authorSessionId,
    authorSessionProjectId,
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
    roadmapProposal: item.roadmap_proposal || item.meta?.roadmap_proposal || null,
    reviewAnchors: Array.isArray(item.review_anchors) ? item.review_anchors : (Array.isArray(item.anchors) ? item.anchors : []),
    tags: Array.isArray(item.tags) ? item.tags.filter((x) => typeof x === "string") : [],
    branches: extractBranches(item),
    replyKind: isCommentNotice ? (itemKind || "reply") : "",
    replyId,
    replyKey,
    replyTarget: isCommentNotice ? str(item, "target") : "", replyToUser,
    noticeAction,
    noticeNoComment, byAssistant: isCommentNotice && item.by_assistant === true,
    assignedKey: g === "assigned" ? firstNonEmpty(str(item, "key"), unitUid ? `a:${unitUid}` : "") : "",
    setupLayers: isSetup && Array.isArray(item.layers) ? item.layers.filter((x) => typeof x === "string") : [],
    setupStates: isSetup && Array.isArray(item.states) ? item.states.filter((x) => typeof x === "string") : [],
    setupResources: isSetup && Array.isArray(item.resources) ? item.resources.filter((x) => typeof x === "string") : [],
    setupChangeCount: isSetup ? (Number(item.change_count) || 0) : 0,
    claimChecks: item.claim_checks || null,
    rawItem: item,
  };
}

/** Parses `/api/me/board` into a deduplicated cross-project feed. */
export function parseBoardFeed(boardJson, { currentProjectId = "", unitLookup = null, needsLookup = null, viewerUser = "" } = {}) {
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
        const parsed = fromBoardItem(proj, rawItem, g, { currentProjectId, viewerUser });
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
            if (!parsed.roadmapProposal && needsRec.roadmap_proposal) parsed.roadmapProposal = needsRec.roadmap_proposal;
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
            if (!parsed.authorSessionId) parsed.authorSessionId = extractSubmitterSessionId(needsRec);
            if (!parsed.authorSessionProjectId) parsed.authorSessionProjectId = extractSubmitterSessionProject(needsRec);
            if (!parsed.claimChecks && needsRec.claim_checks) parsed.claimChecks = needsRec.claim_checks;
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
            if (!parsed.claimChecks && needsRec.claim_checks) parsed.claimChecks = needsRec.claim_checks;
            parsed.rawItem = {
              ...needsRec,
              ...(parsed.rawItem || {}),
              members,
              summary: needsRec.summary ?? parsed.rawItem?.summary,
              review_note: needsRec.review_note ?? parsed.rawItem?.review_note,
              comments: needsRec.comments ?? parsed.rawItem?.comments,
              review_kind: needsRec.review_kind ?? parsed.rawItem?.review_kind,
              claim_checks: parsed.claimChecks ?? needsRec.claim_checks ?? parsed.rawItem?.claim_checks,
            };
          }
        } else if (parsed.targetKind === "comment" && !parsed.assignee && parsed.unitUid && unitLookup && parsed.projectId === currentProjectId) {
          const u = unitLookup.get(parsed.unitUid); if (u) parsed.assignee = firstNonEmpty(str(u, "assignee_effective"), str(u, "assignee"));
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
            replyKey: winner.replyKey || loser.replyKey || "", replyToUser: winner.replyToUser || loser.replyToUser || "",
            noticeAction: winner.noticeAction || loser.noticeAction || "",
            noticeNoComment: Boolean(winner.noticeNoComment || loser.noticeNoComment),
            media: mergedMedia,
            mediaCount: Math.max(winner.mediaCount || 0, loser.mediaCount || 0, mergedMedia?.length || 0),
            commentCount: Math.max(winner.commentCount || 0, loser.commentCount || 0),
            isAutoGroup: Boolean(winner.isAutoGroup || loser.isAutoGroup),
            members: (winner.members?.length ? winner.members : loser.members) || [],
            branches: [...new Set([...(winner.branches || []), ...(loser.branches || [])])],
            claimChecks: winner.claimChecks || loser.claimChecks || null,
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
    ? "Confirm project & personal setup" // i18n-ignore: pure model fallback mirroring Go myboard.go; UI uses feed-labels.js
    : (hasUser ? "Confirm personal setup" : "Confirm project setup"); // i18n-ignore: pure model fallback mirroring Go myboard.go
  const summary = summaries.join(" · ") || "Setup changes waiting for your confirmation"; // i18n-ignore: pure model fallback mirroring Go myboard.go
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
  setupState = null, viewerUser = "",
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
      replyKey: winner.replyKey || loser.replyKey || "", replyToUser: winner.replyToUser || loser.replyToUser || "",
      noticeAction: winner.noticeAction || loser.noticeAction || "",
      noticeNoComment: Boolean(winner.noticeNoComment || loser.noticeNoComment),
      roadmapProposal: winner.roadmapProposal || loser.roadmapProposal || null,
      media: mergedMedia,
      mediaCount: Math.max(winner.mediaCount || 0, loser.mediaCount || 0, mergedMedia?.length || 0),
      commentCount: Math.max(winner.commentCount || 0, loser.commentCount || 0),
      claimChecks: winner.claimChecks || loser.claimChecks || null,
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
    const full = unitMap.get(r.uid); upsert(fromBoardItem({ id: projectId, name: projectName }, (full && !r.assignee_effective && !r.assignee) ? { ...r, assignee_effective: full.assignee_effective || full.assignee || "" } : r, "reply", { currentProjectId: projectId, viewerUser }));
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
    upsert(fromBoardItem({ id: projectId, name: projectName }, s, "session", { currentProjectId: projectId, viewerUser }));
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
