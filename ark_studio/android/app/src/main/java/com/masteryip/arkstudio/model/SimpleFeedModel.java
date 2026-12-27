/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import com.masteryip.arkstudio.model.feed.FeedAuthorResolver;
import com.masteryip.arkstudio.model.feed.FeedExcerptParser;
import com.masteryip.arkstudio.model.feed.FeedMediaExtractor;
import com.masteryip.arkstudio.model.feed.FeedResearchLines;
import com.masteryip.arkstudio.model.history.ReviewHistoryModel;
import com.masteryip.arkstudio.model.messages.MessageQueueParser;
import com.masteryip.arkstudio.model.search.FeedRankingAndSearch;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

/**
 * Pure-Java data model for Simple Mode's Zhihu-style Feed & Review queues (T-0273):
 * parses {@code GET /api/me/board} and single-project {@code /api/bootstrap} fallback with strict
 * target routing ({@link TargetKind#UNIT}, {@link TargetKind#SESSION},
 * {@link TargetKind#REVIEW_GROUP}, {@link TargetKind#PREVIEW_ONLY}), clean markdown excerpt
 * folding, media extraction, and multi-project/status filtering.
 */
public final class SimpleFeedModel {
    private SimpleFeedModel() {}

    public static final String KIND_ACCEPTANCE = "acceptance";
    public static final String KIND_APPROVAL = "approval";
    public static final String KIND_DECISION = "decision";
    public static final String KIND_ASSIGNED = "assigned";
    public static final String KIND_QUESTION = "question";
    public static final String KIND_REPLY = "reply";
    public static final String KIND_MENTION = "mention";
    public static final String KIND_SESSION = "session";
    public static final String KIND_SESSION_ERROR = "session_error";
    public static final String KIND_DELIVERY = "delivery";
    public static final String KIND_OTHER = "other";

    public static final String FILTER_ALL = "all";
    public static final String FILTER_RECOMMEND = FILTER_ALL;
    public static final String FILTER_FOLLOWING = "following";
    public static final String FILTER_HOT = "hot";
    public static final String FILTER_ACCEPTANCE = KIND_ACCEPTANCE;
    public static final String FILTER_APPROVAL = KIND_APPROVAL;
    public static final String FILTER_DECISION = KIND_DECISION;
    public static final String FILTER_ASSIGNED = KIND_ASSIGNED;
    public static final String FILTER_QUESTION = KIND_QUESTION;
    public static final String FILTER_SESSION = KIND_SESSION;

    public static final String FEED_SCOPE_PENDING = "pending";
    public static final String FEED_SCOPE_UNREAD = "unread";
    public static final String FEED_SCOPE_ALL = "all";
    public static final String UNASSIGNED_ASSIGNEE_KEY = "__unassigned__";

    /** Summary entry for an assignee shown in the Simple Mode quick filter sheet. */
    public static final class AssigneeOption {
        public final String key;
        public final String label;
        public final int count;

        public AssigneeOption(String key, String label, int count) {
            this.key = key == null ? "" : key.trim().toLowerCase(Locale.ROOT);
            this.label = label == null ? "" : label.trim();
            this.count = Math.max(0, count);
        }
    }

    public static final String MSG_CATEGORY_REPLY = "reply";
    public static final String MSG_CATEGORY_MENTION = "mention";
    public static final String MSG_CATEGORY_WAITING = "waiting";
    public static final String MSG_CATEGORY_ERROR = "error";

    public static final String IMPORTANCE_P0 = "P0";
    public static final String IMPORTANCE_P1 = "P1";
    public static final String IMPORTANCE_P2 = "P2";
    public static final String IMPORTANCE_CRITICAL = "critical";
    public static final String IMPORTANCE_HIGH = "high";
    public static final String IMPORTANCE_NORMAL = "normal";
    public static final String IMPORTANCE_LOW = "low";

    private static final Pattern PURE_DIGITS =
            Pattern.compile("^\\d+$");

    /** Explicit click destination category so cards never misroute to unrelated screens/units. */
    public enum TargetKind {
        UNIT,
        SESSION,
        REVIEW_GROUP,
        AUTO_GROUP,
        PREVIEW_ONLY
    }

    public static final class MediaRef {
        public final String url;
        public final String caption;
        public final boolean isVideo;
        public final String posterUrl;
        public final long mediaId;
        public final String createdAt;
        public final boolean isNew;

        public MediaRef(String url, String caption, boolean isVideo) {
            this(url, caption, isVideo, "");
        }

        public MediaRef(String url, String caption, boolean isVideo, String posterUrl) {
            this(url, caption, isVideo, posterUrl, FeedMediaExtractor.parseMediaIdFromUrl(url), "", false);
        }

        public MediaRef(String url, String caption, boolean isVideo, String posterUrl,
                        long mediaId, String createdAt, boolean isNew) {
            this.url = url == null ? "" : url.trim();
            this.caption = caption == null ? "" : caption.trim();
            this.isVideo = isVideo;
            this.posterUrl = posterUrl == null ? "" : posterUrl.trim();
            this.mediaId = mediaId > 0L ? mediaId : FeedMediaExtractor.parseMediaIdFromUrl(this.url);
            this.createdAt = createdAt == null ? "" : createdAt.trim();
            this.isNew = isNew;
        }

        public MediaRef withNew(boolean isNew) {
            return isNew == this.isNew ? this : new MediaRef(url, caption, isVideo, posterUrl, mediaId, createdAt, isNew);
        }
    }

    public static final class ProjectOption {
        public final String id;
        public final String name;
        public final int itemCount;
        public final int unreadCount;
        public final int runningAgents;
        public final long latestActivityMs;

        public ProjectOption(String id, String name, int itemCount, int unreadCount) {
            this(id, name, itemCount, unreadCount, 0, 0L);
        }

        public ProjectOption(String id, String name, int itemCount, int unreadCount, int runningAgents) {
            this(id, name, itemCount, unreadCount, runningAgents, 0L);
        }

        public ProjectOption(String id, String name, int itemCount, int unreadCount,
                             int runningAgents, long latestActivityMs) {
            this.id = id == null ? "" : id;
            this.name = (name == null || name.isEmpty()) ? this.id : name;
            this.itemCount = Math.max(0, itemCount);
            this.unreadCount = Math.max(0, unreadCount);
            this.runningAgents = Math.max(0, runningAgents);
            this.latestActivityMs = Math.max(0L, latestActivityMs);
        }
    }

    public static final class WaterfallColumns {
        public final List<FeedItem> left;
        public final List<FeedItem> right;

        public WaterfallColumns(List<FeedItem> left, List<FeedItem> right) {
            this.left = Collections.unmodifiableList(left);
            this.right = Collections.unmodifiableList(right);
        }
    }

    public static final class FeedItem {
        /** Display/canonical identifier (unitUid, sessionId, reviewGroupId, or fallback id). */
        public final String uid;
        /** Strict click target routing category. */
        public final TargetKind targetKind;
        /** Non-empty only when {@link #targetKind} == {@link TargetKind#UNIT}. */
        public final String unitUid;
        /** Non-empty only when {@link #targetKind} == {@link TargetKind#SESSION}. */
        public final String sessionId;
        /** Non-empty only when {@link #targetKind} == {@link TargetKind#REVIEW_GROUP}. */
        public final String reviewGroupId;
        /** Ordered, deduplicated member unit UIDs for {@link TargetKind#AUTO_GROUP} batches. */
        public final List<String> groupMemberUids;

        public final String projectId;
        public final String projectName;
        public final String title;
        public final String reviewNote;
        public final String bodyText;
        public final String excerpt;
        public final String kind;
        public final String rawBoardKind;
        public final String unitType;
        public final String status;
        public final boolean unread;
        public final List<MediaRef> mediaUrls;
        public final String authorLabel;
        public final String updatedAt;
        public final int commentCount;
        public final int round;
        public final String importance;
        public final boolean blocked;
        public final boolean overdue;
        public final int pendingCount;
        public final String reviewKind;
        /** Optional AI agent session ID that authored this post (for avatar tap -> dialog). */
        public final String authorSessionId;
        /** Raw author actor string (e.g. {@code agent:MasterYip} or {@code MasterYip}) for avatar lookup. */
        public final String rawAuthor;
        /** True when this post/item was authored or submitted by an AI Agent rather than a human user. */
        public final boolean authorIsAgent;
        /** Resolved effective assignee inherited from board/bootstrap enrichment when available. */
        public final String effectiveAssignee;
        public final JSONObject rawItem;
        public final JSONObject rawProject;
        public final List<String> branches; // T-0583 research lines: rawItem.branches, else branch: tags
        /** T-0497 remote search metadata (set on copies from {@code /api/units?q=}). */
        public String remoteMatchedQuery = "";
        public boolean serverMatch;
        public int serverRank = -1;

        public FeedItem(
                String uid,
                TargetKind targetKind,
                String unitUid,
                String sessionId,
                String reviewGroupId,
                String projectId,
                String projectName,
                String title,
                String reviewNote,
                String bodyText,
                String excerpt,
                String kind,
                String rawBoardKind,
                String unitType,
                String status,
                boolean unread,
                List<MediaRef> mediaUrls,
                String authorLabel,
                String updatedAt,
                int commentCount,
                int round,
                JSONObject rawItem,
                JSONObject rawProject) {
            this(uid, targetKind, unitUid, sessionId, reviewGroupId,
                    projectId, projectName, title, reviewNote, bodyText, excerpt,
                    kind, rawBoardKind, unitType, status, unread, mediaUrls, authorLabel,
                    updatedAt, commentCount, round, "", false, false, 0, "", rawItem, rawProject);
        }

        public FeedItem(
                String uid,
                TargetKind targetKind,
                String unitUid,
                String sessionId,
                String reviewGroupId,
                String projectId,
                String projectName,
                String title,
                String reviewNote,
                String bodyText,
                String excerpt,
                String kind,
                String rawBoardKind,
                String unitType,
                String status,
                boolean unread,
                List<MediaRef> mediaUrls,
                String authorLabel,
                String updatedAt,
                int commentCount,
                int round,
                String importance,
                boolean blocked,
                boolean overdue,
                int pendingCount,
                String reviewKind,
                JSONObject rawItem,
                JSONObject rawProject) {
            this(uid, targetKind, unitUid, sessionId, reviewGroupId,
                    projectId, projectName, title, reviewNote, bodyText, excerpt, kind, rawBoardKind,
                    unitType, status, unread, mediaUrls, authorLabel, updatedAt, commentCount, round,
                    importance, blocked, overdue, pendingCount, reviewKind, "", rawItem, rawProject);
        }

        public FeedItem(
                String uid,
                TargetKind targetKind,
                String unitUid,
                String sessionId,
                String reviewGroupId,
                String projectId,
                String projectName,
                String title,
                String reviewNote,
                String bodyText,
                String excerpt,
                String kind,
                String rawBoardKind,
                String unitType,
                String status,
                boolean unread,
                List<MediaRef> mediaUrls,
                String authorLabel,
                String updatedAt,
                int commentCount,
                int round,
                String importance,
                boolean blocked,
                boolean overdue,
                int pendingCount,
                String reviewKind,
                String effectiveAssignee,
                JSONObject rawItem,
                JSONObject rawProject) {
            this.targetKind = targetKind == null ? TargetKind.PREVIEW_ONLY : targetKind;
            this.unitUid = unitUid == null ? "" : unitUid.trim();
            this.sessionId = sessionId == null ? "" : sessionId.trim();
            this.reviewGroupId = reviewGroupId == null ? "" : reviewGroupId.trim();
            this.groupMemberUids = this.targetKind == TargetKind.AUTO_GROUP
                    ? extractAutoGroupMemberUids(rawItem, this.unitUid)
                    : Collections.emptyList();
            String resolvedUid = uid == null ? "" : uid.trim();
            if (resolvedUid.isEmpty()) {
                resolvedUid = firstNonEmpty(this.unitUid, this.sessionId, this.reviewGroupId);
            }
            this.uid = resolvedUid;
            this.projectId = projectId == null ? "" : projectId.trim();
            this.projectName = (projectName == null || projectName.trim().isEmpty())
                    ? this.projectId : projectName.trim();
            this.title = (title == null || title.trim().isEmpty()) ? this.uid : title.trim();
            this.reviewNote = reviewNote == null ? "" : reviewNote.trim();
            this.bodyText = bodyText == null ? "" : bodyText.trim();
            this.excerpt = excerpt == null ? "" : excerpt.trim();
            this.kind = normalizeKind(kind);
            this.rawBoardKind = rawBoardKind == null ? "" : rawBoardKind.trim();
            this.unitType = unitType == null ? "" : unitType.trim();
            this.status = status == null ? "" : status.trim();
            this.unread = unread;
            this.mediaUrls = mediaUrls == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(mediaUrls));
            this.authorLabel = authorLabel == null ? "" : authorLabel.trim();
            this.updatedAt = updatedAt == null ? "" : updatedAt.trim();
            this.commentCount = Math.max(0, commentCount);
            this.round = Math.max(0, round);
            this.importance = normalizeImportance(importance);
            this.blocked = blocked;
            this.overdue = overdue;
            this.pendingCount = Math.max(0, pendingCount);
            this.reviewKind = reviewKind == null ? "" : reviewKind.trim().toLowerCase(Locale.ROOT);
            this.authorSessionId = !this.sessionId.isEmpty()
                    ? this.sessionId
                    : extractAuthorSessionId(rawItem);
            this.rawAuthor = rawItem == null ? "" : firstNonEmpty(
                    str(rawItem, "author"),
                    str(rawItem, "by"),
                    str(rawItem, "actor"),
                    str(rawItem, "created_by"),
                    str(rawItem, "assignee"));
            this.authorIsAgent = this.targetKind == TargetKind.SESSION
                    || AvatarFormat.isAgentAuthor(
                    this.rawAuthor,
                    rawItem == null ? "" : str(rawItem, "author_kind"),
                    rawItem == null ? "" : str(rawItem, "kind"),
                    this.authorLabel,
                    this.authorSessionId);
            String resolvedAssignee = effectiveAssignee == null ? "" : effectiveAssignee.trim();
            if (resolvedAssignee.isEmpty() && rawItem != null) {
                resolvedAssignee = firstNonEmpty(
                        parseAssigneeLabel(rawItem.opt("assignee_effective")),
                        parseAssigneeLabel(rawItem.opt("assignee")),
                        parseAssigneeLabel(rawItem.opt("owner")));
            }
            this.effectiveAssignee = resolvedAssignee;
            this.rawItem = rawItem;
            this.rawProject = rawProject;
            this.branches = FeedResearchLines.fromItem(rawItem);
        }

        public boolean isCriticalImportance() {
            return IMPORTANCE_P0.equals(importance)
                    || IMPORTANCE_CRITICAL.equals(importance)
                    || overdue
                    || blocked;
        }

        public boolean isHighImportance() {
            return isCriticalImportance()
                    || IMPORTANCE_P1.equals(importance)
                    || IMPORTANCE_HIGH.equals(importance);
        }

        public boolean isFresh(long nowMs) {
            long ts = parseTimestampMs(updatedAt);
            if (ts <= 0L) return false;
            long age = nowMs - ts;
            return age >= -60_000L && age < 2L * 3_600_000L;
        }

        public boolean hasMedia() {
            return !mediaUrls.isEmpty();
        }

        public int mediaCount() {
            return mediaUrls.size();
        }

        public MediaRef coverMedia() {
            return mediaUrls.isEmpty() ? null : mediaUrls.get(0);
        }

        public boolean hasVideo() {
            for (MediaRef m : mediaUrls) {
                if (m.isVideo) return true;
            }
            return false;
        }

        public boolean isSession() {
            return targetKind == TargetKind.SESSION && !sessionId.isEmpty();
        }

        public boolean isReviewGroup() {
            return targetKind == TargetKind.REVIEW_GROUP && !reviewGroupId.isEmpty();
        }

        public boolean isAutoGroup() {
            return targetKind == TargetKind.AUTO_GROUP && (!groupMemberUids.isEmpty() || !unitUid.isEmpty());
        }

        public int batchCount() {
            return Math.max(pendingCount, groupMemberUids.size());
        }

        public boolean isUnit() {
            return targetKind == TargetKind.UNIT && !unitUid.isEmpty();
        }

        public boolean isDecision() {
            return KIND_DECISION.equals(kind);
        }

        public boolean isReviewable() {
            return isHomeFeedKind(kind);
        }

        public String stableKey() {
            return projectId + "\n" + targetKind.name() + "\n" + uid;
        }

        /**
         * Enriches this authoritative {@code /api/me/board} item with richer media/excerpt/note/status
         * fields from {@code /api/bootstrap} ({@code needs_you}) while preserving {@code board}'s
         * authoritative {@code unread}, {@code kind}, {@code rawBoardKind}, {@code reviewKind}, and
         * {@code rawItem} ({@code keys}).
         */
        public FeedItem enrichFrom(FeedItem rich) {
            if (rich == null) return this;
            boolean isGroup = targetKind == TargetKind.REVIEW_GROUP || targetKind == TargetKind.AUTO_GROUP;
            List<MediaRef> nextMedia = FeedMediaExtractor.mergeEnrichedMedia(mediaUrls, rich.mediaUrls, isGroup, rawItem, rich.rawItem);
            String nextNote = !reviewNote.isEmpty() ? reviewNote : rich.reviewNote;
            String nextBody = bodyText.length() >= rich.bodyText.length() ? bodyText : rich.bodyText;
            String nextExcerpt = excerpt.length() >= rich.excerpt.length() ? excerpt : rich.excerpt;
            String nextStatus = !status.isEmpty() ? status : rich.status;
            String nextReviewKind = !reviewKind.isEmpty() ? reviewKind : rich.reviewKind;
            String nextAuthor = !authorLabel.isEmpty() ? authorLabel : rich.authorLabel;
            String nextUpdated = pickNewestTimestamp(updatedAt, rich.updatedAt);
            int nextComments = Math.max(commentCount, rich.commentCount);
            int nextRound = Math.max(round, rich.round);
            String nextImportance = !importance.isEmpty() ? importance : rich.importance;
            int nextPending = Math.max(pendingCount, rich.pendingCount);
            String nextAssignee = !effectiveAssignee.isEmpty() ? effectiveAssignee : rich.effectiveAssignee;
            JSONObject nextRaw = rawItem;
            if (targetKind == TargetKind.AUTO_GROUP && rich.rawItem != null) {
                nextRaw = mergeAutoGroupRaw(rawItem, rich.rawItem, groupMemberUids, rich.groupMemberUids);
                nextPending = Math.max(nextPending, extractAutoGroupMemberUids(nextRaw, unitUid).size());
            } else if (targetKind == TargetKind.REVIEW_GROUP && rich.rawItem != null) {
                nextRaw = FeedMediaExtractor.mergeReviewGroupRaw(rawItem, rich.rawItem);
            }
            if (rich.rawItem != null) nextRaw = FeedResearchLines.mergeLinesIntoRaw(nextRaw, rich.rawItem);
            return new FeedItem(uid, targetKind, unitUid, sessionId, reviewGroupId, projectId, projectName, title,
                    nextNote, nextBody, nextExcerpt, kind, rawBoardKind, !unitType.isEmpty() ? unitType : rich.unitType,
                    nextStatus, unread, nextMedia, nextAuthor, nextUpdated, nextComments, nextRound, nextImportance,
                    blocked || rich.blocked, overdue || rich.overdue, nextPending, nextReviewKind, nextAssignee, nextRaw, rawProject);
        }

        public FeedItem withServerMatch(String query, int rank) {
            FeedItem c = new FeedItem(uid, targetKind, unitUid, sessionId, reviewGroupId, projectId,
                    projectName, title, reviewNote, bodyText, excerpt, kind, rawBoardKind, unitType,
                    status, unread, mediaUrls, authorLabel, updatedAt, commentCount, round, importance,
                    blocked, overdue, pendingCount, reviewKind, effectiveAssignee, rawItem, rawProject);
            c.remoteMatchedQuery = query == null ? "" : query.trim();
            c.serverMatch = true;
            c.serverRank = rank;
            return c;
        }
    }

    /** Single message entry for Simple Mode Tab 3 (Messages: replies, mentions, waiting, errors). */
    public static final class MessageItem {
        public final String key;
        public final String category;
        public final String rawKind;
        public final String projectId;
        public final String projectName;
        public final String unitUid;
        public final String sessionId;
        public final String agentTarget;
        public final String title;
        public final String authorName;
        public final String rawAuthor;
        public final boolean isAgent;
        public final String body;
        public final String parentBody;
        public final String updatedAt;
        public final boolean unread;
        public final List<MediaRef> mediaUrls;
        public final JSONObject rawItem;
        public final JSONObject rawProject;
        /** Non-empty when this reply/mention belongs to a review group batch ({@code RG-n}). */
        public final String reviewGroupId;
        /** All underlying server comment keys merged into this card (size >= 1 when key present). */
        public final List<String> mergedKeys;
        /** All member unit UIDs merged into this card when collapsing duplicate RG batch replies. */
        public final List<String> mergedUnitUids;

        public MessageItem(
                String key,
                String category,
                String rawKind,
                String projectId,
                String projectName,
                String unitUid,
                String sessionId,
                String agentTarget,
                String title,
                String authorName,
                String body,
                String parentBody,
                String updatedAt,
                boolean unread,
                List<MediaRef> mediaUrls,
                JSONObject rawItem,
                JSONObject rawProject) {
            this(key, category, rawKind, projectId, projectName, unitUid, sessionId, agentTarget,
                    title, authorName, body, parentBody, updatedAt, unread, mediaUrls, rawItem, rawProject,
                    "", null, null);
        }

        public MessageItem(
                String key,
                String category,
                String rawKind,
                String projectId,
                String projectName,
                String unitUid,
                String sessionId,
                String agentTarget,
                String title,
                String authorName,
                String body,
                String parentBody,
                String updatedAt,
                boolean unread,
                List<MediaRef> mediaUrls,
                JSONObject rawItem,
                JSONObject rawProject,
                String reviewGroupId,
                List<String> mergedKeys,
                List<String> mergedUnitUids) {
            this.key = key == null ? "" : key.trim();
            this.category = category == null ? "" : category.trim();
            this.rawKind = rawKind == null ? "" : rawKind.trim();
            this.projectId = projectId == null ? "" : projectId.trim();
            this.projectName = (projectName == null || projectName.trim().isEmpty())
                    ? this.projectId : projectName.trim();
            this.unitUid = unitUid == null ? "" : unitUid.trim();
            this.sessionId = sessionId == null ? "" : sessionId.trim();
            this.agentTarget = agentTarget == null ? "" : agentTarget.trim();
            this.title = title == null ? "" : title.trim();
            this.authorName = authorName == null ? "" : authorName.trim();
            this.rawAuthor = rawItem == null ? "" : firstNonEmpty(
                    str(rawItem, "author"),
                    str(rawItem, "by"),
                    str(rawItem, "actor"));
            String rawAuthorKind = rawItem == null ? "" : str(rawItem, "author_kind");
            String msgSid = !this.sessionId.isEmpty()
                    ? this.sessionId : extractAuthorSessionId(rawItem);
            this.isAgent = MSG_CATEGORY_WAITING.equals(this.category)
                    || MSG_CATEGORY_ERROR.equals(this.category)
                    || !this.sessionId.isEmpty()
                    || AvatarFormat.isAgentAuthor(
                    this.rawAuthor, rawAuthorKind, this.rawKind, this.authorName, msgSid);
            this.body = body == null ? "" : body.trim();
            this.parentBody = parentBody == null ? "" : parentBody.trim();
            this.updatedAt = updatedAt == null ? "" : updatedAt.trim();
            this.unread = unread;
            this.mediaUrls = mediaUrls == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(mediaUrls));
            this.rawItem = rawItem;
            this.rawProject = rawProject;
            this.reviewGroupId = reviewGroupId == null ? "" : reviewGroupId.trim();
            Set<String> keySet = new LinkedHashSet<>();
            if (mergedKeys != null) {
                for (String k : mergedKeys) {
                    if (k != null && !k.trim().isEmpty()) keySet.add(k.trim());
                }
            }
            if (!this.key.isEmpty()) keySet.add(this.key);
            if (this.rawItem != null) {
                String rk = this.rawItem.optString("key", "").trim();
                if (!rk.isEmpty()) keySet.add(rk);
            }
            this.mergedKeys = Collections.unmodifiableList(new ArrayList<>(keySet));
            Set<String> uidSet = new LinkedHashSet<>();
            if (mergedUnitUids != null) {
                for (String u : mergedUnitUids) {
                    if (u != null && !u.trim().isEmpty()) uidSet.add(u.trim());
                }
            }
            if (!this.unitUid.isEmpty()) uidSet.add(this.unitUid);
            this.mergedUnitUids = Collections.unmodifiableList(new ArrayList<>(uidSet));
        }

        public boolean isSessionTarget() {
            return !sessionId.isEmpty();
        }

        public boolean isAgentReply() {
            return "agent_reply".equals(rawKind) && !agentTarget.isEmpty();
        }

        /** Extracts the underlying numeric unit comment ID for replies and {@code @mentions}, or {@code -1L}. */
        public long commentId() {
            if (isSessionTarget() || isAgentReply()) return -1L;
            long id = SimpleCommentModel.extractCommentId(rawItem, key);
            if (id > 0) return id;
            for (String mk : mergedKeys) {
                id = SimpleCommentModel.extractCommentId(null, mk);
                if (id > 0) return id;
            }
            return -1L;
        }

        public FeedItem toFeedItem() {
            String groupKey;
            if (MSG_CATEGORY_ERROR.equals(category)
                    || (MSG_CATEGORY_WAITING.equals(category) && isSessionTarget())) {
                groupKey = "session";
            } else if (MSG_CATEGORY_WAITING.equals(category)) {
                groupKey = "question";
            } else {
                groupKey = "reply";
            }
            return fromBoardItem(rawProject, rawItem, groupKey);
        }
    }

    /** Partitioned message queues parsed directly from {@code /api/me/board}. */
    public static final class MessageQueues {
        public static final MessageQueues EMPTY = new MessageQueues(
                Collections.emptyList(),
                Collections.emptyList(),
                Collections.emptyList(),
                Collections.emptyList(),
                Collections.emptySet(),
                Collections.emptyMap());

        public final List<MessageItem> replies;
        public final List<MessageItem> mentions;
        public final List<MessageItem> waiting;
        public final List<MessageItem> errors;
        public final Set<String> unseenDoneSessionIds;
        public final Map<String, String> sessionBoardState;

        public MessageQueues(
                List<MessageItem> replies,
                List<MessageItem> mentions,
                List<MessageItem> waiting,
                List<MessageItem> errors,
                Set<String> unseenDoneSessionIds,
                Map<String, String> sessionBoardState) {
            this.replies = replies == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(replies));
            this.mentions = mentions == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(mentions));
            this.waiting = waiting == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(waiting));
            this.errors = errors == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(errors));
            this.unseenDoneSessionIds = unseenDoneSessionIds == null
                    ? Collections.emptySet()
                    : Collections.unmodifiableSet(new LinkedHashSet<>(unseenDoneSessionIds));
            this.sessionBoardState = sessionBoardState == null
                    ? Collections.emptyMap()
                    : Collections.unmodifiableMap(new LinkedHashMap<>(sessionBoardState));
        }

        public int unreadReplyCount() {
            int n = 0;
            for (MessageItem it : replies) {
                if (it.unread) n++;
            }
            return n;
        }

        public int unreadMentionCount() {
            int n = 0;
            for (MessageItem it : mentions) {
                if (it.unread) n++;
            }
            return n;
        }

        public int waitingCount() {
            return waiting.size();
        }

        public int errorCount() {
            return errors.size();
        }

        public List<MessageItem> itemsForCategory(String category) {
            if (MSG_CATEGORY_REPLY.equals(category)) return replies;
            if (MSG_CATEGORY_MENTION.equals(category)) return mentions;
            if (MSG_CATEGORY_WAITING.equals(category)) return waiting;
            if (MSG_CATEGORY_ERROR.equals(category)) return errors;
            return Collections.emptyList();
        }
    }

    /** Returns true only for actionable Home Feed kinds (验收/交付包/审批/决策/分配给你). */
    public static boolean isHomeFeedKind(String kind) {
        if (kind == null) return false;
        switch (kind.toLowerCase(Locale.ROOT)) {
            case KIND_ACCEPTANCE:
            case KIND_DELIVERY:
            case KIND_APPROVAL:
            case KIND_DECISION:
            case KIND_ASSIGNED:
                return true;
            default:
                return false;
        }
    }

    // ------------------------------------------------------------- Parsing

    /** Parses {@code GET /api/me/board} into a flat cross-project feed sorted unread-first then recency. */
    public static List<FeedItem> parseBoard(JSONObject boardJson) {
        if (boardJson == null) return Collections.emptyList();
        JSONArray projects = boardJson.optJSONArray("projects");
        if (projects == null || projects.length() == 0) return Collections.emptyList();

        Map<String, FeedItem> dedup = new LinkedHashMap<>();
        String[] groupOrder = {"decision", "review", "reply", "question", "assigned", "session"};

        for (int i = 0; i < projects.length(); i++) {
            JSONObject proj = projects.optJSONObject(i);
            if (proj == null) continue;
            JSONObject groups = proj.optJSONObject("groups");
            if (groups == null) continue;

            for (String groupKey : groupOrder) {
                JSONArray arr = groups.optJSONArray(groupKey);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject item = arr.optJSONObject(j);
                    if (item == null) continue;
                    FeedItem parsed = fromBoardItem(proj, item, groupKey);
                    if (parsed == null) continue;
                    String key = parsed.stableKey();
                    FeedItem existing = dedup.get(key);
                    if (existing == null || priority(parsed.kind) > priority(existing.kind)) {
                        dedup.put(key, parsed);
                    }
                }
            }
        }
        List<FeedItem> out = new ArrayList<>(dedup.values());
        sortFeed(out);
        return out;
    }

    /**
     * Parses a single {@code /api/me/board} project/item entry with strict {@link TargetKind}
     * identification so unit UIDs, session IDs, review group IDs, and numeric comment IDs never
     * collide or misroute clicks.
     */
    public static FeedItem fromBoardItem(JSONObject rawProject, JSONObject item, String groupKey) {
        if (item == null) return null;
        String projectId = rawProject == null ? str(item, "project_id") : str(rawProject, "id");
        String projectName = rawProject == null ? str(item, "project_name") : str(rawProject, "name");
        if (projectName.isEmpty()) projectName = projectId;

        String g = groupKey == null ? "" : groupKey.toLowerCase(Locale.ROOT);
        String itemKind = str(item, "kind").toLowerCase(Locale.ROOT);
        String kind = classifyKind(groupKey, item);
        String unitType = str(item, "type");
        String status = firstNonEmpty(
                str(item, "state"),
                str(item, "status"),
                "review".equals(g) ? "review" : "");
        boolean unread = item.optBoolean("new", false) || item.optBoolean("unread", false);

        // Strict target routing: never confuse numeric comment/message IDs or project IDs for unit UIDs
        TargetKind targetKind;
        String unitUid = "";
        String sessionId = "";
        String reviewGroupId = "";
        String displayUid;

        boolean looksLikeSession = "session".equals(g) || "session".equals(itemKind)
                || (!str(item, "session_id").isEmpty() && str(item, "uid").isEmpty());
        String extractedUid = extractUnitUid(item);
        boolean isExplicitReviewGroup = "review_group".equals(itemKind)
                || extractedUid.startsWith("RG-")
                || extractedUid.startsWith("rg-");
        boolean looksLikeReviewGroup = isExplicitReviewGroup
                || ("review".equals(g) && item.optJSONArray("members") != null && extractedUid.isEmpty());
        List<String> autoGroupUids = extractAutoGroupMemberUids(item, extractedUid);
        boolean looksLikeAutoGroup = !looksLikeSession && !looksLikeReviewGroup
                && ("auto_group".equals(itemKind)
                || ("review".equals(g) && item.optInt("count", 0) >= 2 && autoGroupUids.size() >= 2));

        if (looksLikeSession) {
            sessionId = firstNonEmpty(str(item, "session_id"), str(item, "run_id"), str(item, "id"));
            targetKind = sessionId.isEmpty() ? TargetKind.PREVIEW_ONLY : TargetKind.SESSION;
            displayUid = sessionId;
            if (KIND_OTHER.equals(kind)) {
                kind = classifyKind("session", item);
            }
        } else if (looksLikeReviewGroup) {
            reviewGroupId = firstNonEmpty(str(item, "id"), str(item, "group_id"), str(item, "uid"));
            targetKind = reviewGroupId.isEmpty() ? TargetKind.PREVIEW_ONLY : TargetKind.REVIEW_GROUP;
            displayUid = reviewGroupId;
        } else if (looksLikeAutoGroup) {
            unitUid = !extractedUid.isEmpty()
                    ? extractedUid
                    : (autoGroupUids.isEmpty() ? "" : autoGroupUids.get(0));
            targetKind = (!unitUid.isEmpty() || !autoGroupUids.isEmpty())
                    ? TargetKind.AUTO_GROUP : TargetKind.PREVIEW_ONLY;
            displayUid = unitUid;
        } else {
            unitUid = extractedUid;
            if (!unitUid.isEmpty()) {
                targetKind = TargetKind.UNIT;
                displayUid = unitUid;
            } else {
                targetKind = TargetKind.PREVIEW_ONLY;
                displayUid = firstNonEmpty(str(item, "key"), str(item, "target"), str(item, "id"));
            }
        }

        String title = cleanTitle(firstNonEmpty(str(item, "title"), str(item, "author_name"), displayUid));
        if (displayUid.isEmpty() && title.isEmpty()) return null;

        String reviewNote = firstNonEmpty(
                extractTextField(item, "review_note"),
                extractTextField(item, "note"),
                extractTextField(item, "reason"));
        String bodyText = firstNonEmpty(
                extractTextField(item, "body"),
                extractTextField(item, "review_focus"),
                extractTextField(item, "summary"),
                extractTextField(item, "excerpt_plain"),
                extractTextField(item, "excerpt"),
                extractTextField(item, "preview"),
                reviewNote);

        List<MediaRef> media = (looksLikeReviewGroup || looksLikeAutoGroup || item.optJSONArray("members") != null)
                ? FeedMediaExtractor.extractGroupMedia(item, bodyText, reviewNote)
                : extractMedia(item, bodyText, reviewNote);

        String excerptSource = !reviewNote.isEmpty() && !bodyText.isEmpty() && !bodyText.contains(reviewNote)
                ? reviewNote + "\n" + bodyText
                : firstNonEmpty(reviewNote, bodyText);
        String excerpt = foldExcerpt(excerptSource, 220);

        String rawAuthorActor = firstNonEmpty(
                str(item, "author"), str(item, "by"), str(item, "actor"), str(item, "created_by"));
        String explicitLabel = firstNonEmpty(
                str(item, "author_label"),
                str(item, "by_label"),
                extractWorkedByLabel(item));
        String fallbackAuthor = firstNonEmpty(
                str(item, "author_name"),
                str(item, "by_name"),
                rawAuthorActor,
                str(item, "agent"),
                str(item, "platform_label"),
                str(item, "platform"),
                str(item, "assignee"));
        String authorSid = !sessionId.isEmpty() ? sessionId : extractAuthorSessionId(item);
        boolean isAgent = targetKind == TargetKind.SESSION
                || AvatarFormat.isAgentAuthor(
                rawAuthorActor, str(item, "author_kind"), itemKind, explicitLabel, authorSid);
        String author = isAgent && (!explicitLabel.isEmpty() || rawAuthorActor.startsWith("agent:"))
                ? AvatarFormat.formatAgentLabel(rawAuthorActor, explicitLabel, authorSid)
                : cleanAuthorLabel(firstNonEmpty(explicitLabel, fallbackAuthor));
        String updatedAt = pickNewestTimestamp(
                str(item, "updated_at"),
                str(item, "last_activity_at"),
                str(item, "review_since"),
                str(item, "opened_at"),
                str(item, "since"),
                str(item, "at"),
                str(item, "created_at"));
        JSONArray rgMembers = item.optJSONArray("members");
        if (rgMembers != null) {
            for (int mi = 0; mi < rgMembers.length(); mi++) {
                JSONObject m = rgMembers.optJSONObject(mi);
                if (m == null) continue;
                updatedAt = pickNewestTimestamp(
                        updatedAt,
                        str(m, "updated_at"),
                        str(m, "review_since"),
                        str(m, "last_activity_at"),
                        str(m, "created_at"));
            }
        }
        int comments = Math.max(
                item.optInt("comment_count", 0),
                Math.max(item.optInt("comments_open", 0),
                        item.optJSONArray("comments") == null ? 0 : item.optJSONArray("comments").length()));
        int round = Math.max(item.optInt("review_round", 0), item.optInt("round", 0));
        String importance = parseImportance(item);
        boolean blocked = item.optBoolean("blocked", false)
                || item.optBoolean("is_blocked", false)
                || "blocked".equalsIgnoreCase(status);
        boolean overdue = item.optBoolean("overdue", false)
                || item.optBoolean("is_overdue", false)
                || item.optBoolean("sla_breached", false);
        int pendingCount = Math.max(
                Math.max(item.optInt("pending_count", 0), item.optInt("count", 0)),
                item.optJSONArray("members") == null ? 0 : item.optJSONArray("members").length());
        if (targetKind == TargetKind.AUTO_GROUP) {
            pendingCount = Math.max(pendingCount, autoGroupUids.size());
        }
        String reviewKind = str(item, "review_kind").toLowerCase(Locale.ROOT);

        return new FeedItem(
                displayUid, targetKind, unitUid, sessionId, reviewGroupId,
                projectId, projectName, title, reviewNote, bodyText, excerpt,
                kind, groupKey, unitType, status, unread, media, author, updatedAt,
                comments, round, importance, blocked, overdue, pendingCount, reviewKind,
                item, rawProject);
    }

    /**
     * Extracts a real ARK unit UID from an item while rejecting numeric message/comment row IDs
     * (e.g. {@code id: 61}) and non-unit identifiers.
     */
    /** Resolved author identity for a unit, review group, or feed card (T-0385 / T-0386). */
    public static final class AuthorInfo {
        public final String label;
        public final String rawActor;
        public final String sessionId;
        public final boolean isAgent;

        public AuthorInfo(String label, String rawActor, String sessionId, boolean isAgent) {
            this.label = label == null ? "" : label.trim();
            this.rawActor = rawActor == null ? "" : rawActor.trim();
            this.sessionId = sessionId == null ? "" : sessionId.trim();
            this.isAgent = isAgent;
        }
    }

    public static boolean isGenericAgentLabel(String label) {
        return FeedAuthorResolver.isGenericAgentLabel(label);
    }

    public static String extractListRowAuthor(JSONObject unit) {
        return FeedAuthorResolver.extractListRowAuthor(unit);
    }

    public static AuthorInfo resolveUnitAuthor(
            JSONObject unit,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String fallbackAuthor,
            String fallbackSessionId) {
        return FeedAuthorResolver.resolveUnitAuthor(
                unit, reviewGroup, fallbackRaw, fallbackAuthor, fallbackSessionId, true);
    }

    public static AuthorInfo resolveUnitAuthor(
            JSONObject unit,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String fallbackAuthor,
            String fallbackSessionId,
            boolean allowAssigneeFallback) {
        return FeedAuthorResolver.resolveUnitAuthor(
                unit, reviewGroup, fallbackRaw, fallbackAuthor, fallbackSessionId, allowAssigneeFallback);
    }

    public static String extractWorkedByLabel(JSONObject item) {
        return FeedAuthorResolver.extractWorkedByLabel(item);
    }

    public static String extractAuthorSessionId(JSONObject item) {
        return FeedAuthorResolver.extractAuthorSessionId(item);
    }

    public static String extractUnitUid(JSONObject item) {
        return FeedAuthorResolver.extractUnitUid(item);
    }

    public static boolean isLikelyUnitUid(String value) {
        return FeedAuthorResolver.isLikelyUnitUid(value);
    }

    /**
     * Extracts ordered, deduplicated member unit UIDs for an AutoGroup ({@code kind: "auto_group"}
     * or {@link NeedsCards#DELIVERY}) entry from {@code keys} ({@code u:<UID>}), {@code auto_group.members},
     * and {@code members}.
     */
    public static List<String> extractAutoGroupMemberUids(JSONObject item, String primaryUid) {
        LinkedHashSet<String> out = new LinkedHashSet<>();
        addUnitUidIfValid(out, primaryUid);
        if (item != null) {
            JSONArray keys = item.optJSONArray("keys");
            for (int i = 0; keys != null && i < keys.length(); i++) {
                String k = keys.optString(i, "").trim();
                if (k.startsWith("u:")) addUnitUidIfValid(out, k.substring(2));
            }
            JSONObject ag = item.optJSONObject("auto_group");
            if (ag != null) {
                addUnitUidIfValid(out, str(ag, "primary"));
                JSONArray agMembers = ag.optJSONArray("members");
                for (int i = 0; agMembers != null && i < agMembers.length(); i++) {
                    Object entry = agMembers.opt(i);
                    if (entry instanceof JSONObject) {
                        addUnitUidIfValid(out, extractUnitUid((JSONObject) entry));
                    } else if (entry != null) {
                        addUnitUidIfValid(out, String.valueOf(entry));
                    }
                }
            }
            JSONArray members = item.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                Object entry = members.opt(i);
                if (entry instanceof JSONObject) {
                    addUnitUidIfValid(out, extractUnitUid((JSONObject) entry));
                } else if (entry != null) {
                    addUnitUidIfValid(out, String.valueOf(entry));
                }
            }
        }
        return out.isEmpty() ? Collections.emptyList() : Collections.unmodifiableList(new ArrayList<>(out));
    }

    private static void addUnitUidIfValid(Set<String> dest, String raw) {
        if (raw == null) return;
        String clean = raw.trim();
        if (clean.isEmpty() || PURE_DIGITS.matcher(clean).matches()) return;
        String upper = clean.toUpperCase(Locale.ROOT);
        if (upper.startsWith("RG-")) return;
        dest.add(clean);
    }

    private static JSONObject mergeAutoGroupRaw(
            JSONObject base, JSONObject rich, List<String> baseUids, List<String> richUids) {
        JSONObject out = new JSONObject();
        try {
            if (base != null) {
                java.util.Iterator<String> it = base.keys();
                while (it.hasNext()) {
                    String k = it.next();
                    out.put(k, base.opt(k));
                }
            }
            if (rich != null) {
                if (!out.has("auto_group") && rich.optJSONObject("auto_group") != null) {
                    out.put("auto_group", rich.optJSONObject("auto_group"));
                }
                if ((out.optJSONArray("members") == null || out.optJSONArray("members").length() == 0)
                        && rich.optJSONArray("members") != null) {
                    out.put("members", rich.optJSONArray("members"));
                }
                if (out.optString("review_kind", "").isEmpty() && !rich.optString("review_kind", "").isEmpty()) {
                    out.put("review_kind", rich.optString("review_kind", ""));
                }
            }
            LinkedHashSet<String> allKeys = new LinkedHashSet<>();
            JSONArray existingKeys = out.optJSONArray("keys");
            for (int i = 0; existingKeys != null && i < existingKeys.length(); i++) {
                String k = existingKeys.optString(i, "").trim();
                if (!k.isEmpty()) allKeys.add(k);
            }
            for (String u : baseUids) {
                if (u != null && !u.isEmpty()) allKeys.add("u:" + u);
            }
            for (String u : richUids) {
                if (u != null && !u.isEmpty()) allKeys.add("u:" + u);
            }
            if (!allKeys.isEmpty()) {
                JSONArray mergedKeys = new JSONArray();
                for (String k : allKeys) mergedKeys.put(k);
                out.put("keys", mergedKeys);
            }
        } catch (org.json.JSONException ignored) {}
        return out;
    }

    /**
     * Fallback parser for single-project {@code /api/bootstrap} ({@code needs_you} array) so Simple
     * Mode degrades gracefully when {@code /api/me/board} is unavailable or empty.
     */
    public static List<FeedItem> parseBootstrapNeeds(JSONObject bootstrapJson, String projectId, String projectName) {
        if (bootstrapJson == null) return Collections.emptyList();
        JSONArray needs = bootstrapJson.optJSONArray("needs_you");
        if (needs == null || needs.length() == 0) return Collections.emptyList();

        String pid = projectId == null ? "" : projectId;
        String pname = (projectName == null || projectName.isEmpty()) ? pid : projectName;
        JSONObject stubProject = new JSONObject();
        try {
            stubProject.put("id", pid).put("name", pname);
        } catch (org.json.JSONException ignored) {}

        List<NeedsCards.Card> cards = NeedsCards.cards(needs);
        List<FeedItem> out = new ArrayList<>();
        for (NeedsCards.Card card : cards) {
            JSONObject item = card.item;
            if (item == null) continue;
            if (card.type == NeedsCards.DELIVERY) {
                String uid = card.parent != null && !str(card.parent, "uid").isEmpty()
                        ? str(card.parent, "uid") : extractUnitUid(item);
                boolean unread = item.optBoolean("new", false);
                List<MediaRef> media = new ArrayList<>();
                StringBuilder summary = new StringBuilder();
                String newest = "";
                int comments = 0;
                boolean allApproval = !card.members.isEmpty();
                JSONArray memberArr = new JSONArray();
                JSONArray keysArr = new JSONArray();
                LinkedHashSet<String> seenKeys = new LinkedHashSet<>();
                for (JSONObject m : card.members) {
                    if (m == null) continue;
                    memberArr.put(m);
                    String mUid = extractUnitUid(m);
                    if (!mUid.isEmpty() && seenKeys.add("u:" + mUid)) {
                        keysArr.put("u:" + mUid);
                    }
                    if (!"approval".equalsIgnoreCase(str(m, "review_kind"))) {
                        allApproval = false;
                    }
                    if (m.optBoolean("new", false)) unread = true;
                    extractMediaInto(m, media);
                    comments += Math.max(0, m.optInt("comments_open", 0));
                    String at = firstNonEmpty(str(m, "review_since"), str(m, "updated_at"));
                    if (at.compareTo(newest) > 0) newest = at;
                    if (summary.length() < 260) {
                        if (summary.length() > 0) summary.append("\n");
                        summary.append("· ").append(firstNonEmpty(str(m, "title"), str(m, "uid")));
                    }
                }
                if (uid.isEmpty() && !card.members.isEmpty()) {
                    uid = extractUnitUid(card.members.get(0));
                }
                String reviewNote = str(item, "review_note");
                String bodyText = summary.toString();
                String excerpt = foldExcerpt(firstNonEmpty(reviewNote, bodyText), 220);
                String rk = allApproval || "approval".equalsIgnoreCase(str(item, "review_kind"))
                        ? "approval" : str(item, "review_kind");
                String resolvedKind = "approval".equalsIgnoreCase(rk) ? KIND_APPROVAL : KIND_DELIVERY;
                JSONObject rawGroup = new JSONObject();
                try {
                    java.util.Iterator<String> itKeys = item.keys();
                    while (itKeys.hasNext()) {
                        String k = itKeys.next();
                        rawGroup.put(k, item.opt(k));
                    }
                    rawGroup.put("kind", "auto_group");
                    rawGroup.put("count", card.members.size());
                    rawGroup.put("keys", keysArr);
                    rawGroup.put("members", memberArr);
                    if (!rk.isEmpty()) rawGroup.put("review_kind", rk);
                } catch (org.json.JSONException ignored) {}
                TargetKind tk = (!uid.isEmpty() || memberArr.length() > 0)
                        ? TargetKind.AUTO_GROUP : TargetKind.PREVIEW_ONLY;
                out.add(new FeedItem(
                        uid, tk, uid, "", "",
                        pid, pname, card.title, reviewNote, bodyText, excerpt,
                        resolvedKind, "review", str(item, "type"), "review", unread, media,
                        firstNonEmpty(str(item, "author"), str(item, "actor")),
                        newest, comments, item.optInt("review_round", 0),
                        parseImportance(item),
                        item.optBoolean("blocked", false),
                        item.optBoolean("overdue", false),
                        card.members.size(),
                        rk,
                        rawGroup, stubProject));
            } else {
                String groupKey = "decision".equals(NeedsCards.kind(item)) ? "decision" : "review";
                FeedItem parsed = fromBoardItem(stubProject, item, groupKey);
                if (parsed != null) out.add(parsed);
            }
        }
        sortFeed(out);
        return out;
    }

    /** Extracts distinct project filter options sorted by latest activity descending. */
    public static List<ProjectOption> extractProjects(JSONObject boardJson, List<FeedItem> items) {
        return extractProjects(boardJson, items, false);
    }

    /**
     * Extracts project filter options counting ONLY actionable pending Home items (Desktop Needs you
     * + Assigned), matching Full Mode / Desktop per-project pending counts.
     */
    public static List<ProjectOption> extractPendingProjects(JSONObject boardJson, List<FeedItem> items) {
        return extractProjects(boardJson, items, true);
    }

    private static List<ProjectOption> extractProjects(
            JSONObject boardJson, List<FeedItem> items, boolean onlyActionableHome) {
        Map<String, String> names = new LinkedHashMap<>();
        Map<String, Integer> counts = new HashMap<>();
        Map<String, Integer> unreads = new HashMap<>();
        Map<String, Integer> running = new HashMap<>();
        Map<String, Long> latestMs = new HashMap<>();

        if (boardJson != null) {
            JSONArray projects = boardJson.optJSONArray("projects");
            String[] groupKeys = {"decision", "review", "reply", "question", "assigned", "session"};
            for (int i = 0; projects != null && i < projects.length(); i++) {
                JSONObject p = projects.optJSONObject(i);
                if (p == null) continue;
                String id = str(p, "id");
                if (id.isEmpty()) continue;
                String name = str(p, "name");
                names.put(id, name.isEmpty() ? id : name);
                JSONObject pulse = p.optJSONObject("pulse");
                JSONObject agents = pulse == null ? null : pulse.optJSONObject("agents");
                if (agents != null) {
                    running.put(id, Math.max(0, agents.optInt("running", 0)));
                }
                long best = Math.max(
                        parseTimestampMs(firstNonEmpty(
                                str(p, "last_activity_at"),
                                str(p, "updated_at"),
                                str(p, "latest_at"))),
                        latestMs.getOrDefault(id, 0L));
                JSONObject groups = p.optJSONObject("groups");
                if (groups != null) {
                    for (String gk : groupKeys) {
                        JSONArray arr = groups.optJSONArray(gk);
                        if (arr == null) continue;
                        for (int j = 0; j < arr.length(); j++) {
                            JSONObject entry = arr.optJSONObject(j);
                            if (entry == null) continue;
                            long ts = parseTimestampMs(firstNonEmpty(
                                    str(entry, "last_activity_at"),
                                    str(entry, "review_since"),
                                    str(entry, "updated_at"),
                                    str(entry, "at"),
                                    str(entry, "since"),
                                    str(entry, "created_at")));
                            if (ts > best) best = ts;
                        }
                    }
                }
                latestMs.put(id, best);
            }
        }
        if (items != null) {
            for (FeedItem it : items) {
                if (it == null || it.projectId.isEmpty()) continue;
                if (!names.containsKey(it.projectId)) names.put(it.projectId, it.projectName);
                long ts = parseTimestampMs(it.updatedAt);
                if (ts > latestMs.getOrDefault(it.projectId, 0L)) {
                    latestMs.put(it.projectId, ts);
                }
                if (onlyActionableHome && !isActionableHomeItem(it)) continue;
                counts.put(it.projectId, counts.getOrDefault(it.projectId, 0) + 1);
                if (it.unread) unreads.put(it.projectId, unreads.getOrDefault(it.projectId, 0) + 1);
            }
        }
        List<ProjectOption> out = new ArrayList<>();
        for (Map.Entry<String, String> e : names.entrySet()) {
            String id = e.getKey();
            out.add(new ProjectOption(id, e.getValue(),
                    counts.getOrDefault(id, 0),
                    unreads.getOrDefault(id, 0),
                    running.getOrDefault(id, 0),
                    latestMs.getOrDefault(id, 0L)));
        }
        out.sort((a, b) -> Long.compare(b.latestActivityMs, a.latestActivityMs));
        return out;
    }

    /**
     * Reports whether cleanly finished ({@code state == "done"}) sessions should count as unread
     * according to {@code /api/me/board}'s {@code session_prefs.done_unread} flag (T-0300, default
     * {@code false} on v581+ servers; falls back to {@code true} only when {@code session_prefs} is
     * absent on pre-v581 servers).
     */
    public static boolean isBoardDoneUnreadEnabled(JSONObject boardJson) {
        return MessageQueueParser.isBoardDoneUnreadEnabled(boardJson);
    }

    public static MessageQueues parseMessageQueues(JSONObject boardJson) {
        return MessageQueueParser.parseMessageQueues(boardJson);
    }

    public static String reviewGroupReplyDedupKeyForJson(String projectId, JSONObject item) {
        return MessageQueueParser.reviewGroupReplyDedupKeyForJson(projectId, item);
    }

    /**
     * Resolves a human assignee display name from a raw unit or review-group JSON object
     * (checking {@code assignee_effective}, {@code assignee}, {@code owner}, review-group
     * {@code members[]}, and opener {@code by}/{@code created_by}/{@code opened_by}), or {@code ""} if unassigned.
     */
    public static String resolveItemAssigneeLabel(JSONObject item) {
        if (item == null) return "";
        String direct = firstNonEmpty(
                parseAssigneeLabel(item.opt("assignee_effective")),
                parseAssigneeLabel(item.opt("assignee")),
                parseAssigneeLabel(item.opt("owner")));
        if (!direct.isEmpty()) return direct;
        boolean isRg = "review_group".equalsIgnoreCase(str(item, "kind"))
                || str(item, "uid").toUpperCase(Locale.ROOT).startsWith("RG-")
                || item.optJSONArray("members") != null;
        if (isRg) {
            JSONArray members = item.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                String mAsg = firstNonEmpty(
                        parseAssigneeLabel(m.opt("assignee_effective")),
                        parseAssigneeLabel(m.opt("assignee")));
                if (!mAsg.isEmpty()) return mAsg;
            }
            Map<String, String> fallback = new LinkedHashMap<>();
            addPersonFallbackAssignee(fallback, item.opt("by"));
            addPersonFallbackAssignee(fallback, item.opt("created_by"));
            addPersonFallbackAssignee(fallback, item.opt("opened_by"));
            addPersonFallbackAssignee(fallback, item.opt("author"));
            if (!fallback.isEmpty()) {
                return fallback.values().iterator().next();
            }
        }
        return "";
    }

    public static UnreadBadges.SessionBadge computeMessagesBadgeFast(
            JSONObject boardJson,
            String activeProjectId,
            boolean allProjects,
            UnreadBadges.SessionBadge fallback,
            java.util.function.Predicate<String> isOptimisticallyReadSession) {
        return MessageQueueParser.computeMessagesBadgeFast(
                boardJson, activeProjectId, allProjects, fallback, isOptimisticallyReadSession);
    }

    // ------------------------------------------------------ Classification

    static String classifyKind(String groupKey, JSONObject item) {
        String g = groupKey == null ? "" : groupKey.toLowerCase(Locale.ROOT);
        String itemKind = str(item, "kind").toLowerCase(Locale.ROOT);
        String reviewKind = str(item, "review_kind").toLowerCase(Locale.ROOT);
        String type = str(item, "type").toLowerCase(Locale.ROOT);

        // Strict board-group precedence (mirrors server/myboard.go & Full Mode Needs breakdown):
        // 1. Messages-tab groups (session / reply / question) NEVER leak into Home decision/approval queues,
        //    even if a reply targets a closed decision node or a session awaits tool approval (智能体).
        if ("session".equals(g) || "session".equals(itemKind)) {
            String state = firstNonEmpty(str(item, "state"), str(item, "status")).toLowerCase(Locale.ROOT);
            if ("waiting".equals(state) || "waiting_user".equals(state)) {
                return KIND_QUESTION;
            }
            if ("error".equals(state) || "failed".equals(state)) {
                return KIND_SESSION_ERROR;
            }
            return KIND_SESSION;
        }
        if ("reply".equals(g)) {
            if (AssistantNoticesModel.isByAssistant(item)) return AssistantNoticesModel.feedKind(item);
            if ("mention".equals(itemKind)) return KIND_MENTION;
            return KIND_REPLY;
        }
        if ("question".equals(g)) {
            return KIND_QUESTION;
        }
        // 2. Home-tab groups (assigned / decision / review)
        if ("assigned".equals(g)) {
            return KIND_ASSIGNED;
        }
        if ("decision".equals(g)) {
            return KIND_DECISION;
        }
        if ("review".equals(g)) {
            if ("approval".equals(reviewKind) || "approval".equals(itemKind)) return KIND_APPROVAL;
            if ("review_group".equals(itemKind) || "auto_group".equals(itemKind)
                    || itemKind.contains("delivery")
                    || (item != null && item.optJSONArray("members") != null)) {
                return KIND_DELIVERY;
            }
            return KIND_ACCEPTANCE;
        }
        if ("unit".equals(g)) {
            if ("decision".equals(type)) return KIND_DECISION;
            if ("approval".equals(reviewKind)) return KIND_APPROVAL;
            return KIND_ACCEPTANCE;
        }
        // 3. Fallback when groupKey is empty (e.g. standalone unit / bootstrap item)
        if ("mention".equals(itemKind)) return KIND_MENTION;
        if (itemKind.contains("reply")) return KIND_REPLY;
        if ("question".equals(type) || "question".equals(itemKind) || itemKind.contains("question")) {
            return KIND_QUESTION;
        }
        if ("decision".equals(itemKind) || "decision".equals(type)) {
            return KIND_DECISION;
        }
        if ("approval".equals(reviewKind) || "approval".equals(itemKind)) return KIND_APPROVAL;
        if ("review_group".equals(itemKind) || "auto_group".equals(itemKind)
                || itemKind.contains("delivery")
                || (item != null && item.optJSONArray("members") != null)) {
            return KIND_DELIVERY;
        }
        if ("review".equals(itemKind) || "review".equals(str(item, "status"))) {
            return KIND_ACCEPTANCE;
        }
        return KIND_OTHER;
    }

    static String normalizeKind(String kind) {
        if (kind == null) return KIND_OTHER;
        switch (kind.toLowerCase(Locale.ROOT)) {
            case KIND_ACCEPTANCE: return KIND_ACCEPTANCE;
            case KIND_APPROVAL: return KIND_APPROVAL;
            case KIND_DECISION: return KIND_DECISION;
            case KIND_ASSIGNED: return KIND_ASSIGNED;
            case KIND_QUESTION: return KIND_QUESTION;
            case KIND_REPLY: return KIND_REPLY;
            case KIND_MENTION: return KIND_MENTION;
            case KIND_SESSION: return KIND_SESSION;
            case KIND_SESSION_ERROR: return KIND_SESSION_ERROR;
            case KIND_DELIVERY: return KIND_DELIVERY;
            default: return KIND_OTHER;
        }
    }

    public static int priority(String kind) {
        switch (normalizeKind(kind)) {
            case KIND_DECISION: return 6;
            case KIND_APPROVAL: return 5;
            case KIND_ACCEPTANCE: return 4;
            case KIND_DELIVERY: return 4;
            case KIND_ASSIGNED: return 4;
            case KIND_QUESTION: return 3;
            case KIND_MENTION: return 3;
            case KIND_REPLY: return 3;
            case KIND_SESSION_ERROR: return 3;
            case KIND_SESSION: return 2;
            default: return 1;
        }
    }

    // --------------------------------------------------- Excerpt & Markdown (delegated to FeedExcerptParser)

    public static String foldExcerpt(String text, int maxChars) {
        return FeedExcerptParser.foldExcerpt(text, maxChars);
    }

    public static String extractTextField(JSONObject item, String key) {
        return FeedExcerptParser.extractTextField(item, key);
    }

    public static String unwrapStructuredText(String raw) {
        return FeedExcerptParser.unwrapStructuredText(raw);
    }

    static String cleanTitle(String raw) {
        return FeedExcerptParser.cleanTitle(raw);
    }

    static String cleanAuthorLabel(String raw) {
        return FeedExcerptParser.cleanAuthorLabel(raw);
    }

    static String stripMarkdownLines(String raw) {
        return FeedExcerptParser.stripMarkdownLines(raw);
    }

    static boolean looksLikeCodeOrJsonLine(String line) {
        return FeedExcerptParser.looksLikeCodeOrJsonLine(line);
    }

    // --------------------------------------------------- Waterfall & Filtering

    /** Splits items into two height-balanced columns for Xiaohongshu 2-column staggered waterfall. */
    public static WaterfallColumns splitWaterfallColumns(List<FeedItem> items) {
        List<FeedItem> left = new ArrayList<>();
        List<FeedItem> right = new ArrayList<>();
        if (items == null || items.isEmpty()) {
            return new WaterfallColumns(left, right);
        }
        int leftHeight = 0;
        int rightHeight = 0;
        for (FeedItem item : items) {
            if (item == null) continue;
            int h = estimateCardHeightDp(item);
            if (leftHeight <= rightHeight) {
                left.add(item);
                leftHeight += h;
            } else {
                right.add(item);
                rightHeight += h;
            }
        }
        return new WaterfallColumns(left, right);
    }

    /** Estimates visual card height in dp for balanced 2-column Xiaohongshu masonry allocation. */
    public static int estimateCardHeightDp(FeedItem item) {
        if (item == null) return 150;
        int coverDp;
        if (item.hasMedia()) {
            MediaRef cover = item.coverMedia();
            if (cover != null && cover.isVideo) {
                coverDp = 154;
            } else {
                int bucket = Math.abs(item.stableKey().hashCode()) % 3;
                coverDp = bucket == 0 ? 216 : bucket == 1 ? 176 : 144;
            }
        } else {
            int len = item.excerpt.length();
            coverDp = len > 70 ? 148 : len > 30 ? 132 : 120;
        }
        int titleLines = item.title.length() > 14 ? 2 : 1;
        return coverDp + 18 + titleLines * 20 + 26;
    }

    /** Filters items by selected project IDs (empty/null = all projects) and status pill. */
    public static List<FeedItem> filter(List<FeedItem> items, Set<String> selectedProjectIds, String statusPill) {
        return filterItems(items, selectedProjectIds, statusPill, "");
    }

    /**
     * Filters items by selected projects, Zhihu channel tab ({@code following} / {@code all}
     * (推荐) / {@code hot} (热榜) / {@code approval} / {@code acceptance} / {@code decision} /
     * {@code question}), and live search query (case-insensitive across title, UID, excerpt, body,
     * project, author).
     */
    public static List<FeedItem> filterItems(
            List<FeedItem> items,
            Set<String> selectedProjectIds,
            String channel,
            String searchQuery) {
        return filterItems(items, selectedProjectIds, channel, searchQuery, System.currentTimeMillis());
    }

    /** Deterministic overload accepting {@code nowMs} for smart 推荐 & 热榜 ranking. */
    public static List<FeedItem> filterItems(
            List<FeedItem> items,
            Set<String> selectedProjectIds,
            String channel,
            String searchQuery,
            long nowMs) {
        return filterItems(items, selectedProjectIds, channel, searchQuery, nowMs, FEED_SCOPE_PENDING);
    }

    /**
     * Full Home-feed filter overload supporting device-local feed scope:
     * {@link #FEED_SCOPE_PENDING} (default — excludes decided decisions and closed items),
     * {@link #FEED_SCOPE_UNREAD} (unread pending items only), or
     * {@link #FEED_SCOPE_ALL} (includes handled/closed items).
     */
    public static List<FeedItem> filterItems(
            List<FeedItem> items,
            Set<String> selectedProjectIds,
            String channel,
            String searchQuery,
            long nowMs,
            String feedScope) {
        return filterItems(items, selectedProjectIds, null, channel, searchQuery, nowMs, feedScope);
    }

    /**
     * Full Home-feed filter overload supporting project filter, assignee filter, channel tab,
     * and feed scope. When {@code searchQuery} is non-empty, searches across ALL nodes without
     * applying project, assignee, scope, or channel filters so any node can be located directly.
     */
    public static List<FeedItem> filterItems(
            List<FeedItem> items,
            Set<String> selectedProjectIds,
            Set<String> selectedAssignees,
            String channel,
            String searchQuery,
            long nowMs,
            String feedScope) {
        return filterItems(items, selectedProjectIds, selectedAssignees, channel, searchQuery, nowMs, feedScope, "");
    }

    /**
     * Full Home-feed filter overload supporting project filter, assignee filter (with signed-in
     * {@code currentUser} fallback for {@code assigned} cards and member/author resolution for
     * {@code review_group} cards), channel tab, and feed scope.
     */
    public static List<FeedItem> filterItems(
            List<FeedItem> items,
            Set<String> selectedProjectIds,
            Set<String> selectedAssignees,
            String channel,
            String searchQuery,
            long nowMs,
            String feedScope,
            String currentUser) {
        if (items == null || items.isEmpty()) return Collections.emptyList();
        String rawQuery = searchQuery == null ? "" : searchQuery.trim();
        if (!rawQuery.isEmpty()) return FeedRankingAndSearch.filterAndSortSearch(items, rawQuery, nowMs);
        boolean filterProjects = selectedProjectIds != null && !selectedProjectIds.isEmpty();
        boolean filterAssignees = selectedAssignees != null && !selectedAssignees.isEmpty();
        String ch = (channel == null || channel.isEmpty()) ? FILTER_RECOMMEND : channel.toLowerCase(Locale.ROOT);
        String scope = (feedScope == null || feedScope.isEmpty()) ? FEED_SCOPE_PENDING : feedScope.toLowerCase(Locale.ROOT);
        boolean isHomeChannel = FILTER_ALL.equals(ch)
                || FILTER_HOT.equals(ch)
                || FILTER_ACCEPTANCE.equals(ch)
                || FILTER_APPROVAL.equals(ch)
                || FILTER_DECISION.equals(ch)
                || FILTER_ASSIGNED.equals(ch);
        List<FeedItem> out = new ArrayList<>();
        for (FeedItem it : items) {
            if (it == null) continue;
            if (filterProjects && !selectedProjectIds.contains(it.projectId)) continue;
            if (filterAssignees && !matchesAssignees(it, selectedAssignees, currentUser)) continue;
            if (isHomeChannel) {
                if (FEED_SCOPE_ALL.equals(scope)) {
                    if (!isHomeFeedKind(it.kind) || (AssistantNoticesModel.isByAssistant(it) && !it.unread && !AssistantNoticesModel.isKept(it))) continue;
                } else if (FEED_SCOPE_UNREAD.equals(scope)) {
                    if (!isActionableHomeItem(it) || (!it.unread && !AssistantNoticesModel.isKept(it))) continue;
                } else {
                    if (!isActionableHomeItem(it)) continue;
                }
            }
            if (FILTER_FOLLOWING.equals(ch)) {
                if (!filterProjects && !it.unread) continue;
            } else if (FILTER_HOT.equals(ch)) {
                if (!it.isReviewable()) continue;
            } else if (!matchesStatusPill(it, ch)) {
                continue;
            }
            out.add(it);
        }
        if (FILTER_HOT.equals(ch)) {
            sortForHotList(out, nowMs);
        } else if (FILTER_RECOMMEND.equals(ch)) {
            sortForRecommend(out, nowMs);
        } else {
            out.sort((a, b) -> {
                int cmpUnread = Boolean.compare(b.unread, a.unread);
                if (cmpUnread != 0) return cmpUnread;
                int cmpTs = Long.compare(parseTimestampMs(b.updatedAt), parseTimestampMs(a.updatedAt));
                if (cmpTs != 0) return cmpTs;
                int cmpStr = b.updatedAt.compareTo(a.updatedAt);
                if (cmpStr != 0) return cmpStr;
                return a.uid.compareTo(b.uid);
            });
        }
        return out;
    }

    /** Extracts normalized assignee keys for a feed item, or {@link #UNASSIGNED_ASSIGNEE_KEY} if none. */
    public static Set<String> extractItemAssigneeKeys(FeedItem item) {
        return extractItemAssigneeKeys(item, "");
    }

    /**
     * Extracts normalized assignee keys for a feed item, resolving inherited {@code effectiveAssignee},
     * review-group member/owner attribution, and {@code currentUser} for {@code groups.assigned}
     * cards (which {@code myboard.go} scopes to the signed-in user without repeating {@code assignee}).
     */
    public static Set<String> extractItemAssigneeKeys(FeedItem item, String currentUser) {
        Map<String, String> map = extractItemAssigneeDisplayMap(item, currentUser);
        Set<String> keys = new LinkedHashSet<>(map.keySet());
        if (keys.isEmpty()) {
            keys.add(UNASSIGNED_ASSIGNEE_KEY);
        }
        return keys;
    }

    /** Extracts sorted assignee filter options from the feed list (all projects, pending scope). */
    public static List<AssigneeOption> extractAssignees(List<FeedItem> items, String unassignedLabel) {
        return extractAssignees(items, null, false, FEED_SCOPE_PENDING, "", unassignedLabel);
    }

    /**
     * Extracts sorted assignee filter options scoped to the currently selected projects and active
     * {@code feedScope} so every count matches the visible Home feed 1:1 (parity with Desktop
     * {@code simple-feed-model.js:extractAssigneeOptions}).
     */
    public static List<AssigneeOption> extractAssignees(
            List<FeedItem> items,
            Set<String> visibleProjectIds,
            boolean allProjectsHidden,
            String feedScope,
            String currentUser,
            String unassignedLabel) {
        if (allProjectsHidden || items == null || items.isEmpty()) return Collections.emptyList();
        boolean filterProjects = visibleProjectIds != null && !visibleProjectIds.isEmpty();
        String scope = (feedScope == null || feedScope.isEmpty())
                ? FEED_SCOPE_PENDING : feedScope.toLowerCase(Locale.ROOT);
        Map<String, String> display = new LinkedHashMap<>();
        Map<String, Integer> counts = new LinkedHashMap<>();
        String fallbackUnassigned = (unassignedLabel == null || unassignedLabel.trim().isEmpty())
                ? "Unassigned" : unassignedLabel.trim();
        for (FeedItem it : items) {
            if (it == null) continue;
            if (filterProjects && !visibleProjectIds.contains(it.projectId)) continue;
            if (FEED_SCOPE_ALL.equals(scope)) {
                if (!isHomeFeedKind(it.kind)) continue;
            } else if (FEED_SCOPE_UNREAD.equals(scope)) {
                if (!isActionableHomeItem(it) || !it.unread) continue;
            } else {
                if (!isActionableHomeItem(it)) continue;
            }
            Map<String, String> itemNames = extractItemAssigneeDisplayMap(it, currentUser);
            if (itemNames.isEmpty()) {
                display.putIfAbsent(UNASSIGNED_ASSIGNEE_KEY, fallbackUnassigned);
                counts.put(UNASSIGNED_ASSIGNEE_KEY, counts.getOrDefault(UNASSIGNED_ASSIGNEE_KEY, 0) + 1);
            } else {
                for (Map.Entry<String, String> e : itemNames.entrySet()) {
                    display.putIfAbsent(e.getKey(), e.getValue());
                    counts.put(e.getKey(), counts.getOrDefault(e.getKey(), 0) + 1);
                }
            }
        }
        List<AssigneeOption> out = new ArrayList<>(counts.size());
        for (Map.Entry<String, Integer> e : counts.entrySet()) {
            out.add(new AssigneeOption(e.getKey(), display.getOrDefault(e.getKey(), e.getKey()), e.getValue()));
        }
        out.sort((a, b) -> {
            boolean aUn = UNASSIGNED_ASSIGNEE_KEY.equals(a.key);
            boolean bUn = UNASSIGNED_ASSIGNEE_KEY.equals(b.key);
            if (aUn != bUn) return aUn ? 1 : -1;
            int cCmp = Integer.compare(b.count, a.count);
            if (cCmp != 0) return cCmp;
            return a.label.compareToIgnoreCase(b.label);
        });
        return out;
    }

    public static boolean matchesAssignees(FeedItem item, Set<String> selectedAssignees) {
        return matchesAssignees(item, selectedAssignees, "");
    }

    public static boolean matchesAssignees(FeedItem item, Set<String> selectedAssignees, String currentUser) {
        if (selectedAssignees == null || selectedAssignees.isEmpty()) return true;
        if (item == null) return false;
        Set<String> itemKeys = extractItemAssigneeKeys(item, currentUser);
        for (String k : itemKeys) {
            if (selectedAssignees.contains(k)) return true;
        }
        return false;
    }

    private static Map<String, String> extractItemAssigneeDisplayMap(FeedItem item, String currentUser) {
        Map<String, String> out = new LinkedHashMap<>();
        if (item == null) return out;
        addAssigneeDisplay(out, item.effectiveAssignee);
        if (item.rawItem != null) {
            addAssigneeDisplay(out, item.rawItem.opt("assignee_effective"));
            addAssigneeDisplay(out, item.rawItem.opt("assignee"));
            JSONArray arr = item.rawItem.optJSONArray("assignees");
            for (int i = 0; arr != null && i < arr.length(); i++) {
                addAssigneeDisplay(out, arr.opt(i));
            }
            addAssigneeDisplay(out, item.rawItem.opt("owner"));
        }
        // Review groups (RG-xx) & AutoGroups omit top-level assignee in /api/me/board; infer from members or opener (e.g. agent:MasterYip -> MasterYip).
        if (out.isEmpty() && (item.isReviewGroup() || item.isAutoGroup()) && item.rawItem != null) {
            JSONArray members = item.rawItem.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                addAssigneeDisplay(out, m.opt("assignee_effective"));
                addAssigneeDisplay(out, m.opt("assignee"));
            }
            if (out.isEmpty()) {
                addPersonFallbackAssignee(out, item.rawItem.opt("by"));
                addPersonFallbackAssignee(out, item.rawItem.opt("created_by"));
                addPersonFallbackAssignee(out, item.rawItem.opt("opened_by"));
                addPersonFallbackAssignee(out, item.rawItem.opt("author"));
            }
        }
        // groups.assigned items in /api/me/board are already filtered to the signed-in user without an assignee field.
        if (out.isEmpty() && KIND_ASSIGNED.equals(item.kind) && currentUser != null && !currentUser.trim().isEmpty()) {
            addPersonFallbackAssignee(out, currentUser);
        }
        return out;
    }

    private static void addPersonFallbackAssignee(Map<String, String> dest, Object raw) {
        String label = parseAssigneeLabel(raw);
        if (label.isEmpty()) return;
        String lower = label.toLowerCase(Locale.ROOT);
        if ("ark".equals(lower) || "antigravity".equals(lower) || "codex".equals(lower)
                || "claude".equals(lower) || "system".equals(lower) || "bot".equals(lower)) {
            return;
        }
        dest.putIfAbsent(lower, label);
    }

    private static void addAssigneeDisplay(Map<String, String> dest, Object raw) {
        String label = parseAssigneeLabel(raw);
        if (!label.isEmpty()) dest.putIfAbsent(label.toLowerCase(Locale.ROOT), label);
    }

    private static String parseAssigneeLabel(Object raw) {
        if (raw == null || raw == JSONObject.NULL) return "";
        if (raw instanceof JSONObject) {
            JSONObject o = (JSONObject) raw;
            return cleanAuthorLabel(firstNonEmpty(
                    str(o, "display_name"), str(o, "name"), str(o, "username"), str(o, "user")));
        }
        String s = String.valueOf(raw).trim();
        if (s.isEmpty() || "null".equalsIgnoreCase(s)) return "";
        return cleanAuthorLabel(s);
    }

    /**
     * Exact Android mirror of Desktop {@code Needs you} ({@code store/needsopen.go}
     * {@code needsYouCond} &amp; {@code web/js/needs-model.js} {@code inNeedsYou}) plus
     * open {@code Assigned to me} ({@code store/assignments.go} {@code AssignedTo}):
     * <ul>
     *   <li>Excludes all Messages-tab groups ({@code reply}, {@code question}, {@code session}).</li>
     *   <li>Excludes archived, closed, decided, or dismissed items ({@code done}, {@code abandoned},
     *       {@code archived}, etc.).</li>
     *   <li><b>Decision</b>: pending iff {@code !archived && !isClosedStatus(status)}
     *       ({@code store.IsOpenDecision}).</li>
     *   <li><b>Acceptance / Approval / Delivery</b>: pending iff {@code status == "review"}
     *       ({@code store.needsYouCond}), or omitted status strictly when sourced from the
     *       server-filtered {@code review} queue. Any unit whose status is {@code active},
     *       {@code open}, {@code blocked}, {@code done}, etc. is strictly excluded.</li>
     *   <li><b>Assigned</b>: pending iff sourced from {@code groups.assigned} and not closed.</li>
     * </ul>
     */
    public static boolean isActionableHomeItem(FeedItem item) {
        if (item == null || !isHomeFeedKind(item.kind)) return false;
        if (AssistantNoticesModel.isByAssistant(item)) return item.unread || AssistantNoticesModel.isKept(item);
        String rawGroup = item.rawBoardKind == null ? "" : item.rawBoardKind.trim().toLowerCase(Locale.ROOT);
        if ("reply".equals(rawGroup) || "question".equals(rawGroup) || "session".equals(rawGroup)) {
            return false;
        }
        String st = item.status == null ? "" : item.status.trim().toLowerCase(Locale.ROOT);
        if (isClosedHomeStatus(st)) return false;
        if (item.rawItem != null) {
            if (item.rawItem.optBoolean("archived", false)
                    || item.rawItem.optBoolean("closed", false)
                    || item.rawItem.optBoolean("decided", false)) {
                return false;
            }
            if (item.rawItem.has("open") && !item.rawItem.isNull("open")
                    && !item.rawItem.optBoolean("open", true)) {
                return false;
            }
            String rawSt = item.rawItem.optString("status", "").trim().toLowerCase(Locale.ROOT);
            if (isClosedHomeStatus(rawSt)) return false;
            if (st.isEmpty()) st = rawSt;
            String rawState = item.rawItem.optString("state", "").trim().toLowerCase(Locale.ROOT);
            if (isClosedHomeStatus(rawState)) return false;
            if (st.isEmpty()) st = rawState;
        }
        if (KIND_DECISION.equals(item.kind)) {
            return true;
        }
        if (KIND_ASSIGNED.equals(item.kind)) {
            return !"unit".equals(rawGroup);
        }
        // Acceptance / Approval / Delivery: Desktop Needs you strictly requires status == "review"
        if (!st.isEmpty()) {
            return "review".equals(st);
        }
        return "review".equals(rawGroup)
                || KIND_ACCEPTANCE.equals(rawGroup)
                || KIND_APPROVAL.equals(rawGroup)
                || KIND_DELIVERY.equals(rawGroup)
                || "review_group".equals(rawGroup)
                || "auto_group".equals(rawGroup);
    }

    private static boolean isClosedHomeStatus(String st) {
        if (st == null || st.isEmpty()) return false;
        switch (st) {
            case "done":
            case "decided":
            case "abandoned":
            case "archived":
            case "closed":
            case "dismissed":
            case "resolved":
            case "completed":
            case "accepted":
            case "sent_back":
            case "sent-back":
            case "answered":
            case "cleared":
                return true;
            default:
                return false;
        }
    }

    /**
     * Computes the Simple Mode Home bottom-bar badge across the currently selected projects:
     * counts ALL pending Home-feed items (acceptance, approval, decision, assigned — excluding
     * Messages-tab items and already-decided/closed items), displaying total pending count
     * in amber ({@link UnreadBadges.NeedsBadge.State#NEW}) when any visible item is unread and
     * grey ({@link UnreadBadges.NeedsBadge.State#SEEN}) when all are read.
     */
    public static UnreadBadges.NeedsBadge computeHomeBadge(
            List<FeedItem> allItems,
            Set<String> visibleProjectIds,
            boolean allProjectsHidden) {
        return computeHomeBadge(allItems, visibleProjectIds, null, allProjectsHidden, FEED_SCOPE_PENDING);
    }

    /**
     * Computes the Simple Mode Home bottom-bar badge respecting ALL active Home filters
     * (visible projects, selected assignees, and feed scope) so the bottom {@code 首页} pill
     * always matches the filtered {@code 推荐} channel count 1:1.
     */
    public static UnreadBadges.NeedsBadge computeHomeBadge(
            List<FeedItem> allItems,
            Set<String> visibleProjectIds,
            Set<String> selectedAssignees,
            boolean allProjectsHidden,
            String feedScope) {
        return computeHomeBadge(allItems, visibleProjectIds, selectedAssignees, allProjectsHidden, feedScope, "");
    }

    public static UnreadBadges.NeedsBadge computeHomeBadge(
            List<FeedItem> allItems,
            Set<String> visibleProjectIds,
            Set<String> selectedAssignees,
            boolean allProjectsHidden,
            String feedScope,
            String currentUser) {
        if (allProjectsHidden || allItems == null || allItems.isEmpty()) {
            return UnreadBadges.NeedsBadge.EMPTY;
        }
        boolean filterProjects = visibleProjectIds != null && !visibleProjectIds.isEmpty();
        boolean filterAssignees = selectedAssignees != null && !selectedAssignees.isEmpty();
        String scope = (feedScope == null || feedScope.isEmpty())
                ? FEED_SCOPE_PENDING : feedScope.toLowerCase(Locale.ROOT);
        int total = 0;
        int unread = 0;
        for (FeedItem it : allItems) {
            if (it == null) continue;
            if (filterProjects && !visibleProjectIds.contains(it.projectId)) continue;
            if (filterAssignees && !matchesAssignees(it, selectedAssignees, currentUser)) continue;
            if (FEED_SCOPE_ALL.equals(scope)) {
                if (!isHomeFeedKind(it.kind)) continue;
            } else if (FEED_SCOPE_UNREAD.equals(scope)) {
                if (!isActionableHomeItem(it) || !it.unread) continue;
            } else {
                if (!isActionableHomeItem(it)) continue;
            }
            total++;
            if (it.unread) unread++;
        }
        return UnreadBadges.NeedsBadge.withTotalLabel(total, unread);
    }

    /**
     * Computes per-channel sub-tab count bubbles ({@link UnreadBadges.NeedsBadge}) in a single
     * pass over {@code sourceItems} using the exact same project, feed-scope, and channel
     * predicates as {@link #filterItems}: amber ({@code NEW}) when any item in the channel is
     * unread, grey ({@code SEEN}) when all items are read, and hidden ({@code NONE}) when empty.
     */
    public static UnreadBadges.NeedsBadge[] computeChannelBadges(
            List<FeedItem> sourceItems,
            Set<String> visibleProjectIds,
            boolean allProjectsHidden,
            String[] channels,
            String feedScope) {
        return computeChannelBadges(sourceItems, visibleProjectIds, null, allProjectsHidden, channels, feedScope);
    }

    public static UnreadBadges.NeedsBadge[] computeChannelBadges(
            List<FeedItem> sourceItems,
            Set<String> visibleProjectIds,
            Set<String> selectedAssignees,
            boolean allProjectsHidden,
            String[] channels,
            String feedScope) {
        return computeChannelBadges(sourceItems, visibleProjectIds, selectedAssignees, allProjectsHidden, channels, feedScope, "");
    }

    public static UnreadBadges.NeedsBadge[] computeChannelBadges(
            List<FeedItem> sourceItems,
            Set<String> visibleProjectIds,
            Set<String> selectedAssignees,
            boolean allProjectsHidden,
            String[] channels,
            String feedScope,
            String currentUser) {
        if (channels == null || channels.length == 0) {
            return new UnreadBadges.NeedsBadge[0];
        }
        UnreadBadges.NeedsBadge[] out = new UnreadBadges.NeedsBadge[channels.length];
        if (allProjectsHidden || sourceItems == null || sourceItems.isEmpty()) {
            for (int i = 0; i < channels.length; i++) out[i] = UnreadBadges.NeedsBadge.EMPTY;
            return out;
        }
        boolean filterProjects = visibleProjectIds != null && !visibleProjectIds.isEmpty();
        boolean filterAssignees = selectedAssignees != null && !selectedAssignees.isEmpty();
        String scope = (feedScope == null || feedScope.isEmpty())
                ? FEED_SCOPE_PENDING : feedScope.toLowerCase(Locale.ROOT);
        int[] totals = new int[channels.length];
        int[] unreads = new int[channels.length];
        for (FeedItem it : sourceItems) {
            if (it == null) continue;
            if (filterProjects && !visibleProjectIds.contains(it.projectId)) continue;
            if (filterAssignees && !matchesAssignees(it, selectedAssignees, currentUser)) continue;
            if (FEED_SCOPE_ALL.equals(scope)) {
                if (!isHomeFeedKind(it.kind)) continue;
            } else if (FEED_SCOPE_UNREAD.equals(scope)) {
                if (!isActionableHomeItem(it) || !it.unread) continue;
            } else {
                if (!isActionableHomeItem(it)) continue;
            }
            for (int i = 0; i < channels.length; i++) {
                String ch = channels[i] == null ? FILTER_ALL : channels[i].toLowerCase(Locale.ROOT);
                boolean matched = FILTER_HOT.equals(ch)
                        ? it.isReviewable()
                        : matchesStatusPill(it, ch);
                if (matched) {
                    totals[i]++;
                    if (it.unread) unreads[i]++;
                }
            }
        }
        for (int i = 0; i < channels.length; i++) {
            out[i] = UnreadBadges.NeedsBadge.withTotalLabel(totals[i], unreads[i]);
        }
        return out;
    }

    // ----------------------------------------- Ranking, Search, Media & History (delegated)

    public static int recommendScore(FeedItem item, long nowMs) {
        return FeedRankingAndSearch.recommendScore(item, nowMs);
    }

    public static void sortForRecommend(List<FeedItem> items) {
        FeedRankingAndSearch.sortForRecommend(items, System.currentTimeMillis());
    }

    public static void sortForRecommend(List<FeedItem> items, long nowMs) {
        FeedRankingAndSearch.sortForRecommend(items, nowMs);
    }

    public static int hotScore(FeedItem item, long nowMs) {
        return FeedRankingAndSearch.hotScore(item, nowMs);
    }

    public static int hotHeatValue(FeedItem item, long nowMs) {
        return FeedRankingAndSearch.hotHeatValue(item, nowMs);
    }

    public static void sortForHotList(List<FeedItem> items) {
        FeedRankingAndSearch.sortForHotList(items, System.currentTimeMillis());
    }

    public static void sortForHotList(List<FeedItem> items, long nowMs) {
        FeedRankingAndSearch.sortForHotList(items, nowMs);
    }

    public static long parseTimestampMs(String iso) {
        return FeedRankingAndSearch.parseTimestampMs(iso);
    }

    static String parseImportance(JSONObject item) {
        return FeedRankingAndSearch.parseImportance(item);
    }

    static String normalizeImportance(String raw) {
        return FeedRankingAndSearch.normalizeImportance(raw);
    }

    public static boolean matchesQuery(FeedItem item, String query) {
        return FeedRankingAndSearch.matchesQuery(item, query);
    }

    public static int smartQueryScore(FeedItem item, String query) {
        return FeedRankingAndSearch.smartQueryScore(item, query);
    }

    public static boolean matchesStatusPill(FeedItem item, String pill) {
        return FeedRankingAndSearch.matchesStatusPill(item, pill);
    }

    public static List<FeedItem> filterReviewQueue(List<FeedItem> items, Set<String> selectedProjectIds) {
        return FeedRankingAndSearch.filterReviewQueue(items, selectedProjectIds);
    }

    public static List<MediaRef> extractMedia(JSONObject item, String... markdownTexts) {
        return FeedMediaExtractor.extractMedia(item, markdownTexts);
    }

    public static boolean isVideoUrl(String kind, String url) {
        return FeedMediaExtractor.isVideoUrl(kind, url);
    }

    public static boolean isVideoMedia(String kind, String previewKind, String mime, String url) {
        return FeedMediaExtractor.isVideoMedia(kind, previewKind, mime, url);
    }

    public static boolean isImageMedia(String kind, String previewKind, String mime, String url) {
        return FeedMediaExtractor.isImageMedia(kind, previewKind, mime, url);
    }

    static String normalizeMediaHref(String rawHref) {
        return FeedMediaExtractor.normalizeMediaHref(rawHref);
    }

    public static void extractMarkdownMedia(String markdown, List<MediaRef> out) {
        FeedMediaExtractor.extractMarkdownMedia(markdown, out);
    }

    private static void extractMediaInto(JSONObject item, List<MediaRef> out) {
        FeedMediaExtractor.extractMediaInto(item, out);
    }

    private static void sortFeed(List<FeedItem> items) {
        items.sort((a, b) -> {
            if (a.unread != b.unread) return a.unread ? -1 : 1;
            int cmpTime = b.updatedAt.compareTo(a.updatedAt);
            if (cmpTime != 0) return cmpTime;
            return Integer.compare(priority(b.kind), priority(a.kind));
        });
    }

    private static String str(JSONObject o, String key) {
        return FeedExcerptParser.str(o, key);
    }

    private static String firstNonEmpty(String... values) {
        return FeedExcerptParser.firstNonEmpty(values);
    }

    public static String pickNewestTimestamp(String... values) {
        return ReviewHistoryModel.pickNewestTimestamp(values);
    }

    /** Complete article header metadata (review round, outcome, edit count, timestamps). */
    public static final class ArticleMeta {
        public final int round;
        public final String roundOutcome;
        public final int editCount;
        public final String updatedAt;
        public final String createdAt;

        public ArticleMeta(int round, String roundOutcome, int editCount, String updatedAt, String createdAt) {
            this.round = Math.max(0, round);
            this.roundOutcome = roundOutcome == null ? "" : roundOutcome.trim();
            this.editCount = Math.max(0, editCount);
            this.updatedAt = updatedAt == null ? "" : updatedAt.trim();
            this.createdAt = createdAt == null ? "" : createdAt.trim();
        }
    }

    public static ArticleMeta extractArticleMeta(
            JSONObject unit,
            JSONObject review,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String initialUpdatedAt) {
        return ReviewHistoryModel.extractArticleMeta(unit, review, reviewGroup, fallbackRaw, initialUpdatedAt);
    }

    public static String resolveHistoryNoticeTimestamp(
            String state, String at, String since, String updatedAt) {
        return ReviewHistoryModel.resolveHistoryNoticeTimestamp(state, at, since, updatedAt);
    }

    public static String extractNeedsOutcomeTag(JSONArray tags) {
        return ReviewHistoryModel.extractNeedsOutcomeTag(tags);
    }
}
