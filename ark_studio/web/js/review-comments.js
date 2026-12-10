// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unified Review Group comment panel adapter (T-0529): mounts the standard
// unit `commentsSection` (full Markdown rendering, image paste, @mentions,
// resolve/reopen, no truncation) against the `/api/reviews/:id/comments`
// endpoints for both Needs/Review view and Simple Home.

import { apiFor } from "./api.js";
import { commentsSection } from "./comments.js";
import { openUserCount } from "./comments-model.js";
import { openModal } from "./components.js";
import { t } from "./i18n.js";

/** Extracts the comments list from a review-group API response. */
export function extractReviewGroupComments(data, fallback = []) {
  if (Array.isArray(data?.review?.comments)) return data.review.comments;
  if (Array.isArray(data?.comments)) return data.comments;
  return fallback;
}

/** Keeps a review-group payload's comment array and open count in sync. */
function syncGroupComments(group, fresh) {
  const list = Array.isArray(fresh) ? fresh : [];
  if (group && typeof group === "object") {
    group.comments = list;
    group.comments_open = openUserCount(list);
  }
  return list;
}

/**
 * Builds a `commentsSection` adapter that routes writes and resolves to the
 * review group API endpoints (`/api/reviews/:id/comments` and
 * `/api/reviews/:id/comments/:cid/resolve`).
 */
export function reviewGroupCommentsAdapter(ctx, group, { client = apiFor(ctx) } = {}) {
  const groupId = group?.id || "";
  const project = ctx?.projectId || ctx?.S?.project?.id || group?.project_id || "";
  return {
    id: groupId,
    ref: groupId,
    project,
    draftKey: `review-group-comment:${groupId}`,
    pasteOpts: project ? { project } : {},
    canReply: false,
    canResolve: typeof client?.resolveReviewGroupComment === "function",
    addComment: async (payload) => {
      const data = await client.reviewGroupComment(groupId, { body: payload.body });
      const fresh = extractReviewGroupComments(data, null);
      if (fresh) return syncGroupComments(group, fresh);
      if (typeof client.reviewGroup === "function") {
        const latest = await client.reviewGroup(groupId);
        return syncGroupComments(group, extractReviewGroupComments(latest, group?.comments || []));
      }
      return group?.comments || [];
    },
    resolveComment: async (commentId, resolved) => {
      const data = await client.resolveReviewGroupComment(groupId, commentId, resolved);
      const fresh = extractReviewGroupComments(data, null);
      if (fresh) return syncGroupComments(group, fresh);
      const next = (group?.comments || []).map((c) => (c.id === commentId ? { ...c, resolved: Boolean(resolved) } : c));
      return syncGroupComments(group, next);
    },
    syncNeeds: () => {},
  };
}

/**
 * Renders the unified comment section for one review group using `commentsSection`.
 * Full Markdown rendering, full comment list (no truncation), image paste,
 * `@mentions`, and resolve/reopen are inherited directly from `comments.js`.
 */
export function reviewGroupCommentsSection(ctx, group, {
  heading = "h4",
  className = "review-group-comments-sec",
  hideHeading = true,
  foldThreads = false,
  sort = "default",
  onChange = null,
  onRefresh = null,
  client = apiFor(ctx),
} = {}) {
  const target = group && typeof group === "object" ? group : { id: "", comments: [] };
  if (!Array.isArray(target.comments)) target.comments = [];
  const adapter = reviewGroupCommentsAdapter(ctx, target, { client });
  return commentsSection(target, {
    heading,
    className,
    hideHeading,
    foldThreads,
    sort,
    ctx,
    adapter,
    onChange: (fresh, meta = {}) => {
      syncGroupComments(target, fresh);
      onChange?.(fresh, meta);
      if (meta?.notifyEvent !== false) onRefresh?.();
    },
  });
}

/**
 * Opens the unified wide comments modal for a review group (used by
 * Needs/Review view and as fallback for callers without the dual-tab modal).
 */
export function openReviewGroupCommentsModal(ctx, group, {
  onChange = null,
  onRefresh = null,
  sort = "default",
  client = apiFor(ctx),
} = {}) {
  const target = group && typeof group === "object" ? group : { id: "", title: "", comments: [] };
  const section = reviewGroupCommentsSection(ctx, target, {
    heading: "h4",
    className: "review-group-comments-sec",
    hideHeading: false,
    foldThreads: false,
    sort,
    onChange,
    onRefresh,
    client,
  });
  let closed = false;
  const modal = openModal({
    title: t("review_req.group_comment_title", { title: target.title || target.id }),
    body: section,
    wide: true,
    onClose: () => { closed = true; },
    actions: [{ label: t("action.close"), ghost: true }],
  });
  if (target.id && typeof client?.reviewGroup === "function") {
    Promise.resolve(client.reviewGroup(target.id)).then((data) => {
      if (closed) return;
      const fresh = extractReviewGroupComments(data, null);
      if (fresh) section.setComments(syncGroupComments(target, fresh));
    }).catch(() => { /* keep already-loaded comments */ });
  }
  return { modal, section };
}
