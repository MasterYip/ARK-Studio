package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.Instant;
import java.time.LocalDateTime;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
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

    private static final String[] MEDIA_ARRAY_KEYS = {
            "media", "attachments", "images", "preview_media", "previews", "files"
    };

    private static final Pattern MD_IMAGE =
            Pattern.compile("!\\[([^\\]\\n]*)\\]\\(\\s*([^)\\s]+)\\s*\\)");
    private static final Pattern MD_LINK =
            Pattern.compile("\\[([^\\]\\n]+)\\]\\(([^)\\s]+)\\)");
    private static final Pattern CODE_FENCE =
            Pattern.compile("(?s)```[^\\n]*\\n?(.*?)```");
    private static final Pattern UNCLOSED_CODE_FENCE =
            Pattern.compile("(?s)```[^\\n]*\\n?.*$");
    private static final Pattern HTML_TAG =
            Pattern.compile("</?[A-Za-z][A-Za-z0-9-]*(?:\\s[^<>]{0,200})?/?>");
    private static final Pattern LATEX_BLOCK =
            Pattern.compile("(?s)\\$\\$.*?\\$\\$|\\\\\\[.*?\\\\\\]");
    private static final Pattern FILE_URI_OR_ABS_PATH =
            Pattern.compile("(?:file://)?/(?:data|home|usr|var|tmp|etc|opt)/[^\\s)\\]\"'<>]+");
    private static final Pattern HEX_HASH =
            Pattern.compile("\\b[0-9a-fA-F]{24,64}\\b");
    private static final Pattern EXPLICIT_ANCHOR_ID =
            Pattern.compile("\\s*\\{#[A-Za-z0-9_-]+\\}");
    private static final Pattern REVIEW_ANCHOR =
            Pattern.compile("\\b(?:unit:[A-Z]{1,6}-\\d+|media:\\d+(?:@[0-9:.-]+)?)");
    private static final Pattern STANDALONE_VIDEO_ANCHOR =
            Pattern.compile("(?<![A-Za-z0-9_])media:([0-9]{1,18})(@[0-9:.]+(?:-[0-9:.]+)?)");
    private static final Pattern RAW_MEDIA_API_URL =
            Pattern.compile("/api/(?:agent/v1/)?media/(?:project/)?[0-9]{1,18}/raw(?:\\?[^\\s)\\]\"'<>]*)?");
    private static final Pattern NON_MEDIA_EXT =
            Pattern.compile(".*\\.(?:apk|pdf|zip|tar|gz|tgz|bz2|xz|7z|rar|json|jsonl|xml|yaml|yml|toml|ini|cfg|conf|log|txt|md|csv|tsv|py|java|kt|go|rs|js|jsx|ts|tsx|css|html|sh|bash|c|cpp|h|hpp|sql|db|sqlite|bin|exe|dmg|whl|jar|aar)$");
    private static final Pattern UNIT_UID_PATTERN =
            Pattern.compile("^[A-Za-z]{1,8}-\\d{1,10}$");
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

        public MediaRef(String url, String caption, boolean isVideo) {
            this(url, caption, isVideo, "");
        }

        public MediaRef(String url, String caption, boolean isVideo, String posterUrl) {
            this.url = url == null ? "" : url.trim();
            this.caption = caption == null ? "" : caption.trim();
            this.isVideo = isVideo;
            this.posterUrl = posterUrl == null ? "" : posterUrl.trim();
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
                    updatedAt, commentCount, round, "", false, false, 0, "",
                    rawItem, rawProject);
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
                    projectId, projectName, title, reviewNote, bodyText, excerpt,
                    kind, rawBoardKind, unitType, status, unread, mediaUrls, authorLabel,
                    updatedAt, commentCount, round, importance, blocked, overdue,
                    pendingCount, reviewKind, "", rawItem, rawProject);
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
            List<MediaRef> nextMedia = rich.mediaCount() > mediaCount() ? rich.mediaUrls : mediaUrls;
            String nextNote = !reviewNote.isEmpty() ? reviewNote : rich.reviewNote;
            String nextBody = bodyText.length() >= rich.bodyText.length() ? bodyText : rich.bodyText;
            String nextExcerpt = excerpt.length() >= rich.excerpt.length() ? excerpt : rich.excerpt;
            String nextStatus = !status.isEmpty() ? status : rich.status;
            String nextReviewKind = !reviewKind.isEmpty() ? reviewKind : rich.reviewKind;
            String nextAuthor = !authorLabel.isEmpty() ? authorLabel : rich.authorLabel;
            String nextUpdated = !updatedAt.isEmpty() ? updatedAt : rich.updatedAt;
            int nextComments = Math.max(commentCount, rich.commentCount);
            int nextRound = Math.max(round, rich.round);
            String nextImportance = !importance.isEmpty() ? importance : rich.importance;
            int nextPending = Math.max(pendingCount, rich.pendingCount);
            String nextAssignee = !effectiveAssignee.isEmpty() ? effectiveAssignee : rich.effectiveAssignee;
            JSONObject nextRaw = rawItem;
            if (targetKind == TargetKind.AUTO_GROUP && rich.rawItem != null) {
                nextRaw = mergeAutoGroupRaw(rawItem, rich.rawItem, groupMemberUids, rich.groupMemberUids);
                nextPending = Math.max(nextPending, extractAutoGroupMemberUids(nextRaw, unitUid).size());
            }
            return new FeedItem(
                    uid, targetKind, unitUid, sessionId, reviewGroupId,
                    projectId, projectName, title, nextNote, nextBody, nextExcerpt,
                    kind, rawBoardKind, !unitType.isEmpty() ? unitType : rich.unitType,
                    nextStatus, unread, nextMedia, nextAuthor, nextUpdated,
                    nextComments, nextRound, nextImportance,
                    blocked || rich.blocked, overdue || rich.overdue,
                    nextPending, nextReviewKind, nextAssignee, nextRaw, rawProject);
        }
    }

    /** Single message entry for Simple Mode Tab 3 (Messages: replies, mentions, waiting, errors). */
    private static final Pattern REVIEW_GROUP_TAG_RE =
            Pattern.compile("(?i)\\[review\\s+group\\s+(RG-\\d+)");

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

        List<MediaRef> media = extractMedia(item, bodyText, reviewNote);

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

    /**
     * Resolves the authoring identity (display label, raw actor, session ID, and Agent flag) for
     * a unit or review group, matching Desktop's {@code agent_labels.go} semantics:
     * <ol>
     *   <li>{@code owner_session} + matching {@code worked_by[]} writer (ignoring passive {@code writes=0} readers)</li>
     *   <li>{@code activity[]} Agent write rows (always present on {@code GET /api/units/{uid}}, prioritizing
     *       {@code unit.needs}/{@code unit.update}/{@code unit.create} before comment/link actions)</li>
     *   <li>Explicit top-level Agent labels &amp; session keys ({@code author_label}/{@code by_label}/{@code session})</li>
     *   <li>Agent {@code comments[]} (newest Agent comment carrying {@code author_label}/{@code session})</li>
     *   <li>Review-group / AutoGroup {@code members[]}</li>
     *   <li>Human fallback (only when no Agent author exists)</li>
     * </ol>
     */
    /**
     * Returns {@code true} when {@code label} is only a generic Agent fallback (e.g. {@code "Agent"},
     * {@code "MasterYip/Agent"}, or short session id {@code "MasterYip/s_…658bb8"}) rather than a
     * real session title like {@code "MasterYip/ARK_Android_A…"}.
     */
    public static boolean isGenericAgentLabel(String label) {
        String s = label == null ? "" : label.trim();
        if (s.isEmpty()) return true;
        String lower = s.toLowerCase(Locale.ROOT);
        if ("agent".equals(lower) || lower.endsWith("/agent")) return true;
        int slash = lower.indexOf('/');
        if (slash >= 0 && slash + 1 < lower.length()) {
            String tail = lower.substring(slash + 1).trim();
            if (tail.startsWith("s_…") || tail.startsWith("s_...")) return true;
        }
        return false;
    }

    /**
     * Extracts genuine author metadata from a {@code GET /api/units} summary row without ever
     * misinterpreting {@code assignee} / {@code assignee_effective} as the submitting author.
     */
    public static String extractListRowAuthor(JSONObject unit) {
        if (unit == null) return "";
        AuthorInfo agent = extractAgentAuthorFromObject(unit);
        if (agent != null && !agent.label.isEmpty() && !isGenericAgentLabel(agent.label)) {
            return agent.label;
        }
        String lbl = firstNonEmpty(
                str(unit, "author_label"),
                str(unit, "by_label"),
                str(unit, "updated_by_label"),
                str(unit, "created_by_label"),
                str(unit, "author_name"),
                str(unit, "by_name"),
                str(unit, "author"),
                str(unit, "by"),
                str(unit, "created_by"));
        if (lbl.isEmpty()) return "";
        String cleaned = cleanAuthorLabel(lbl);
        return isGenericAgentLabel(cleaned) ? "" : cleaned;
    }

    public static AuthorInfo resolveUnitAuthor(
            JSONObject unit,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String fallbackAuthor,
            String fallbackSessionId) {
        return resolveUnitAuthor(unit, reviewGroup, fallbackRaw, fallbackAuthor, fallbackSessionId, true);
    }

    public static AuthorInfo resolveUnitAuthor(
            JSONObject unit,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String fallbackAuthor,
            String fallbackSessionId,
            boolean allowAssigneeFallback) {
        JSONObject[] sources = {unit, reviewGroup, fallbackRaw};
        String bestSession = "";
        String bestLabel = "";
        String bestRawActor = "";

        // Pass 1: Authoritative Agent identity across sources — never let a generic fallback label
        // like "MasterYip/Agent" (from GET /api/reviews/{id} created_by) shadow a real session label
        // like "MasterYip/ARK_Android_A…" from /api/me/board or a member unit's activity[].
        for (JSONObject src : sources) {
            if (src == null) continue;
            AuthorInfo fromSrc = extractAgentAuthorFromObject(src);
            if (fromSrc != null) {
                if (bestSession.isEmpty() && !fromSrc.sessionId.isEmpty()) bestSession = fromSrc.sessionId;
                if (!fromSrc.label.isEmpty()
                        && (bestLabel.isEmpty()
                        || (isGenericAgentLabel(bestLabel) && !isGenericAgentLabel(fromSrc.label)))) {
                    bestLabel = fromSrc.label;
                }
                if (bestRawActor.isEmpty() && !fromSrc.rawActor.isEmpty()) bestRawActor = fromSrc.rawActor;
                if (!isGenericAgentLabel(bestLabel) && !bestSession.isEmpty()) {
                    return new AuthorInfo(bestLabel, bestRawActor, bestSession, true);
                }
            }
        }
        String fbAuthor = fallbackAuthor == null ? "" : fallbackAuthor.trim();
        String fbSid = fallbackSessionId == null ? "" : fallbackSessionId.trim();
        if (bestSession.isEmpty() && !fbSid.isEmpty()) bestSession = fbSid;
        if (!fbAuthor.isEmpty() && fbAuthor.contains("/") && isGenericAgentLabel(bestLabel) && !isGenericAgentLabel(fbAuthor)) {
            bestLabel = fbAuthor;
        }
        if (!bestLabel.isEmpty() || !bestSession.isEmpty() || bestRawActor.startsWith("agent:")) {
            String label = bestLabel;
            if (label.isEmpty() || (isGenericAgentLabel(label) && !bestSession.isEmpty())) {
                String formatted = AvatarFormat.formatAgentLabel(bestRawActor, isGenericAgentLabel(label) ? "" : label, bestSession);
                if (!formatted.isEmpty()) label = formatted;
            }
            if (!label.contains("/") && (!bestSession.isEmpty() || bestRawActor.startsWith("agent:"))) {
                label = AvatarFormat.formatAgentLabel(
                        bestRawActor.isEmpty() ? label : bestRawActor, label, bestSession);
            }
            return new AuthorInfo(label, bestRawActor, bestSession, true);
        }

        // Pass 2: Genuine human author fallback (never confuses assignee with an Agent writer;
        // during preview frames before GET /api/units/{uid} returns, allowAssigneeFallback=false
        // suppresses assignee fallback so History/Bookmarks never flash the reviewer's human photo).
        for (JSONObject src : sources) {
            if (src == null) continue;
            JSONArray activity = src.optJSONArray("activity");
            if (activity != null) {
                for (int i = 0; i < activity.length(); i++) {
                    JSONObject row = activity.optJSONObject(i);
                    if (row == null) continue;
                    String actor = str(row, "actor");
                    if (actor.isEmpty() || actor.startsWith("agent:") || "human:ui".equalsIgnoreCase(actor)
                            || actor.startsWith("system")) {
                        continue;
                    }
                    String humanName = AvatarFormat.humanUsername(actor, str(row, "actor_label"));
                    if (!humanName.isEmpty()) {
                        return new AuthorInfo(humanName, actor, "", false);
                    }
                }
            }
            String raw = allowAssigneeFallback
                    ? firstNonEmpty(
                            str(src, "author"), str(src, "by"), str(src, "updated_by"),
                            str(src, "created_by"), str(src, "assignee_effective"), str(src, "assignee"))
                    : firstNonEmpty(
                            str(src, "author"), str(src, "by"), str(src, "updated_by"),
                            str(src, "created_by"));
            String lbl = firstNonEmpty(
                    str(src, "author_label"), str(src, "by_label"),
                    str(src, "updated_by_label"), str(src, "created_by_label"),
                    str(src, "author_name"), str(src, "by_name"), raw);
            if (!lbl.isEmpty()) {
                boolean isAg = AvatarFormat.isAgentAuthor(raw, str(src, "author_kind"), "", lbl, "");
                return new AuthorInfo(cleanAuthorLabel(lbl), raw, "", isAg);
            }
        }
        String fb = fallbackAuthor == null ? "" : fallbackAuthor.trim();
        boolean fbAg = AvatarFormat.isAgentAuthor(fb, "", "", fb, "");
        return new AuthorInfo(fb, fb, "", fbAg);
    }

    private static AuthorInfo extractAgentAuthorFromObject(JSONObject src) {
        if (src == null) return null;
        String ownerSid = firstNonEmpty(
                str(src, "owner_session"), str(src, "session"),
                str(src, "session_id"), str(src, "run_id"), str(src, "writer_session"));

        // 1. worked_by[] — prefer entry matching owner_session, else entry with writes > 0 (skip passive readers)
        JSONArray worked = src.optJSONArray("worked_by");
        if (worked != null && worked.length() > 0) {
            JSONObject bestW = pickBestWorkedByEntry(worked, ownerSid);
            if (bestW != null) {
                String wSid = firstNonEmpty(str(bestW, "session"), str(bestW, "session_id"), ownerSid);
                String wActor = str(bestW, "actor");
                String wLabel = str(bestW, "label");
                if (wLabel.isEmpty() && (!wSid.isEmpty() || wActor.startsWith("agent:"))) {
                    wLabel = AvatarFormat.formatAgentLabel(wActor, "", wSid);
                }
                if (!wLabel.isEmpty() || !wSid.isEmpty()) {
                    return new AuthorInfo(wLabel, wActor, wSid, true);
                }
            }
        }

        // 2. activity[] — ALWAYS populated by GET /api/units/{uid} via labelActivity()!
        //    Prioritize primary unit-authoring actions (unit.needs / unit.update / unit.create)
        //    before secondary actions (comment.create / link.create / comment.resolve).
        JSONArray activity = src.optJSONArray("activity");
        if (activity != null && activity.length() > 0) {
            AuthorInfo primary = null;
            AuthorInfo secondary = null;
            for (int i = 0; i < activity.length(); i++) {
                JSONObject row = activity.optJSONObject(i);
                if (row == null) continue;
                String actor = str(row, "actor");
                String actorLabel = str(row, "actor_label");
                String rowSid = extractSessionFromActivityRow(row);
                boolean isAgentRow = actor.startsWith("agent:")
                        || !rowSid.isEmpty()
                        || (!actorLabel.isEmpty() && actorLabel.contains("/"));
                if (!isAgentRow) continue;
                String label = !actorLabel.isEmpty()
                        ? actorLabel
                        : AvatarFormat.formatAgentLabel(actor, "", rowSid);
                AuthorInfo cand = new AuthorInfo(label, actor, rowSid, true);
                String action = str(row, "action").toLowerCase(Locale.ROOT);
                boolean isPrimaryAction = "unit.needs".equals(action)
                        || "unit.update".equals(action)
                        || "unit.create".equals(action)
                        || "review.create".equals(action);
                if (isPrimaryAction) {
                    if (primary == null || (primary.sessionId.isEmpty() && !cand.sessionId.isEmpty())) {
                        primary = cand;
                    }
                    if (!primary.label.isEmpty() && !primary.sessionId.isEmpty()) break;
                } else if (secondary == null || (secondary.sessionId.isEmpty() && !cand.sessionId.isEmpty())) {
                    secondary = cand;
                }
            }
            if (primary != null) {
                if (primary.sessionId.isEmpty() && !ownerSid.isEmpty()) {
                    return new AuthorInfo(primary.label, primary.rawActor, ownerSid, true);
                }
                return primary;
            }
            if (secondary != null) {
                if (secondary.sessionId.isEmpty() && !ownerSid.isEmpty()) {
                    return new AuthorInfo(secondary.label, secondary.rawActor, ownerSid, true);
                }
                return secondary;
            }
        }

        // 3. Explicit top-level Agent fields (e.g. /api/me/board items carrying by/by_label/session)
        String topActor = firstNonEmpty(
                str(src, "author"), str(src, "by"), str(src, "actor"),
                str(src, "updated_by"), str(src, "created_by"));
        String topLabel = firstNonEmpty(
                str(src, "author_label"), str(src, "by_label"),
                str(src, "updated_by_label"), str(src, "created_by_label"));
        String topSid = !ownerSid.isEmpty() ? ownerSid : extractHashSession(topActor);
        boolean topIsAgent = topActor.startsWith("agent:")
                || !topSid.isEmpty()
                || "agent".equalsIgnoreCase(str(src, "author_kind"))
                || (!topLabel.isEmpty() && topLabel.contains("/"));
        if (topIsAgent) {
            String lbl = !topLabel.isEmpty()
                    ? topLabel
                    : AvatarFormat.formatAgentLabel(topActor, "", topSid);
            return new AuthorInfo(lbl, topActor, topSid, true);
        }

        // 4. Agent comments[] (newest first)
        JSONArray comments = src.optJSONArray("comments");
        if (comments != null && comments.length() > 0) {
            for (int i = comments.length() - 1; i >= 0; i--) {
                JSONObject c = comments.optJSONObject(i);
                if (c == null) continue;
                String cActor = str(c, "author");
                String cLabel = str(c, "author_label");
                String cSid = firstNonEmpty(str(c, "session"), str(c, "session_id"));
                boolean cIsAgent = "agent".equalsIgnoreCase(str(c, "author_kind"))
                        || "agent_reply".equalsIgnoreCase(str(c, "kind"))
                        || cActor.startsWith("agent:")
                        || !cSid.isEmpty();
                if (!cIsAgent) continue;
                String lbl = !cLabel.isEmpty() ? cLabel : AvatarFormat.formatAgentLabel(cActor, "", cSid);
                return new AuthorInfo(lbl, cActor, cSid, true);
            }
        }

        // 5. Review-group / AutoGroup members[]
        JSONArray members = src.optJSONArray("members");
        if (members != null && members.length() > 0) {
            for (int i = 0; i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                AuthorInfo sub = extractAgentAuthorFromObject(m);
                if (sub != null) return sub;
            }
        }
        return null;
    }

    private static JSONObject pickBestWorkedByEntry(JSONArray worked, String ownerSession) {
        if (worked == null || worked.length() == 0) return null;
        JSONObject ownerMatch = null;
        JSONObject bestWriter = null;
        int bestWrites = 0;
        JSONObject firstAny = null;
        for (int i = 0; i < worked.length(); i++) {
            JSONObject w = worked.optJSONObject(i);
            if (w == null) continue;
            if (firstAny == null) firstAny = w;
            String wSid = firstNonEmpty(str(w, "session"), str(w, "session_id"));
            if (ownerSession != null && !ownerSession.isEmpty() && ownerSession.equals(wSid)) {
                ownerMatch = w;
            }
            int writes = w.optInt("writes", 0);
            String present = str(w, "present").toLowerCase(Locale.ROOT);
            boolean passiveReader = writes <= 0 && "reading".equals(present);
            if (!passiveReader && (writes > bestWrites || (bestWriter == null && writes > 0))) {
                bestWriter = w;
                bestWrites = writes;
            }
        }
        if (ownerMatch != null) return ownerMatch;
        if (bestWriter != null) return bestWriter;
        return firstAny;
    }

    private static String extractSessionFromActivityRow(JSONObject row) {
        if (row == null) return "";
        String direct = firstNonEmpty(str(row, "session"), str(row, "session_id"));
        if (!direct.isEmpty()) return direct;
        JSONObject detail = row.optJSONObject("detail");
        if (detail != null) {
            String dSid = firstNonEmpty(str(detail, "session"), str(detail, "session_id"));
            if (!dSid.isEmpty()) return dSid;
        }
        return extractHashSession(str(row, "actor"));
    }

    private static String extractHashSession(String actor) {
        if (actor == null || actor.isEmpty()) return "";
        int hash = actor.indexOf('#');
        if (hash >= 0 && hash + 1 < actor.length()) {
            return actor.substring(hash + 1).trim();
        }
        return "";
    }

    /** Extracts the primary writing Agent display label ({@code MasterYip/xxx}) from {@code worked_by[]} or {@code activity[]}. */
    public static String extractWorkedByLabel(JSONObject item) {
        if (item == null) return "";
        String ownerSid = str(item, "owner_session");
        JSONObject best = pickBestWorkedByEntry(item.optJSONArray("worked_by"), ownerSid);
        if (best != null) {
            String lbl = str(best, "label");
            if (!lbl.isEmpty()) return lbl;
        }
        AuthorInfo fromObj = extractAgentAuthorFromObject(item);
        return fromObj != null ? fromObj.label : "";
    }

    /**
     * Extracts the authoring/submitting AI session ID (e.g. {@code s_2026...}) from board, unit,
     * review-group, or comment JSON (T-0386): checks {@code owner_session}, direct session keys,
     * {@code worked_by[]} writers (skipping passive readers), {@code activity[]} Agent write rows,
     * Agent {@code comments[]}, actor {@code #<sid>} suffix, and {@code members[]}.
     */
    public static String extractAuthorSessionId(JSONObject item) {
        if (item == null) return "";
        String[] directKeys = {"owner_session", "session", "session_id", "run_id", "writer_session"};
        for (String k : directKeys) {
            String v = str(item, k);
            if (!v.isEmpty()) return v;
        }
        JSONObject bestW = pickBestWorkedByEntry(item.optJSONArray("worked_by"), "");
        if (bestW != null) {
            String s = firstNonEmpty(str(bestW, "session"), str(bestW, "session_id"));
            if (!s.isEmpty()) return s;
        }
        JSONArray activity = item.optJSONArray("activity");
        if (activity != null && activity.length() > 0) {
            String fallbackSid = "";
            for (int i = 0; i < activity.length(); i++) {
                JSONObject row = activity.optJSONObject(i);
                if (row == null) continue;
                String s = extractSessionFromActivityRow(row);
                if (s.isEmpty()) continue;
                String action = str(row, "action").toLowerCase(Locale.ROOT);
                if ("unit.needs".equals(action) || "unit.update".equals(action)
                        || "unit.create".equals(action) || "review.create".equals(action)) {
                    return s;
                }
                if (fallbackSid.isEmpty()) fallbackSid = s;
            }
            if (!fallbackSid.isEmpty()) return fallbackSid;
        }
        JSONArray comments = item.optJSONArray("comments");
        if (comments != null && comments.length() > 0) {
            for (int i = comments.length() - 1; i >= 0; i--) {
                JSONObject c = comments.optJSONObject(i);
                if (c == null) continue;
                String s = firstNonEmpty(str(c, "session"), str(c, "session_id"));
                if (!s.isEmpty()) return s;
            }
        }
        String[] actorKeys = {"actor", "by", "author", "writer"};
        for (String k : actorKeys) {
            String tail = extractHashSession(str(item, k));
            if (!tail.isEmpty()) return tail;
        }
        JSONArray members = item.optJSONArray("members");
        if (members != null && members.length() > 0) {
            for (int i = 0; i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                String s = extractAuthorSessionId(m);
                if (!s.isEmpty()) return s;
            }
        }
        return "";
    }

    public static String extractUnitUid(JSONObject item) {
        if (item == null) return "";
        String[] explicitFields = {"uid", "unit_uid", "unit_id", "unit", "target_uid"};
        for (String field : explicitFields) {
            String candidate = str(item, field);
            if (!candidate.isEmpty() && !PURE_DIGITS.matcher(candidate).matches()) {
                return candidate;
            }
        }
        String fallbackId = str(item, "id");
        if (!fallbackId.isEmpty() && isLikelyUnitUid(fallbackId)) {
            return fallbackId;
        }
        return "";
    }

    public static boolean isLikelyUnitUid(String value) {
        if (value == null || value.trim().isEmpty()) return false;
        return UNIT_UID_PATTERN.matcher(value.trim()).matches();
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
        if (boardJson == null) return true;
        JSONObject sp = boardJson.optJSONObject("session_prefs");
        if (sp == null || !sp.has("done_unread")) return true;
        return sp.optBoolean("done_unread", false);
    }

    /**
     * Parses {@code /api/me/board} directly into partitioned Message queues ({@code replies},
     * {@code mentions}, {@code waiting}, {@code errors}) plus unseen done session IDs and session
     * board states, without being shadowed by Home Feed unit-UID deduplication.
     */
    public static MessageQueues parseMessageQueues(JSONObject boardJson) {
        if (boardJson == null) return MessageQueues.EMPTY;
        JSONArray projects = boardJson.optJSONArray("projects");
        if (projects == null || projects.length() == 0) return MessageQueues.EMPTY;
        boolean allowDoneUnread = isBoardDoneUnreadEnabled(boardJson);

        List<MessageItem> replies = new ArrayList<>();
        List<MessageItem> mentions = new ArrayList<>();
        List<MessageItem> waiting = new ArrayList<>();
        List<MessageItem> errors = new ArrayList<>();
        Set<String> unseenDoneSessionIds = new LinkedHashSet<>();
        Map<String, String> sessionBoardState = new LinkedHashMap<>();

        for (int i = 0; i < projects.length(); i++) {
            JSONObject proj = projects.optJSONObject(i);
            if (proj == null) continue;
            String projectId = firstNonEmpty(str(proj, "id"), str(proj, "project_id"));
            String projectName = str(proj, "name");
            if (projectName.isEmpty()) projectName = projectId;
            JSONObject groups = proj.optJSONObject("groups");
            if (groups == null) continue;

            // 1. groups.reply -> replies & mentions
            JSONArray replyArr = groups.optJSONArray("reply");
            if (replyArr != null) {
                for (int j = 0; j < replyArr.length(); j++) {
                    JSONObject item = replyArr.optJSONObject(j);
                    if (item == null) continue;
                    String itemKind = str(item, "kind").toLowerCase(Locale.ROOT);
                    boolean isMention = "mention".equals(itemKind);
                    String category = isMention ? MSG_CATEGORY_MENTION : MSG_CATEGORY_REPLY;
                    JSONObject parentObj = item.optJSONObject("parent");
                    String parentBody = parentObj != null
                            ? foldExcerpt(extractTextField(parentObj, "body"), 160) : "";
                    String body = firstNonEmpty(
                            extractTextField(item, "body"),
                            extractTextField(item, "excerpt"),
                            extractTextField(item, "preview"));
                    String rawReplyActor = firstNonEmpty(str(item, "author"), str(item, "actor"), str(item, "by"));
                    String explicitReplyLabel = firstNonEmpty(
                            str(item, "author_label"), str(item, "by_label"), extractWorkedByLabel(item));
                    String replySid = extractAuthorSessionId(item);
                    boolean replyIsAgent = AvatarFormat.isAgentAuthor(
                            rawReplyActor, str(item, "author_kind"), itemKind, explicitReplyLabel, replySid);
                    String author = replyIsAgent
                            ? AvatarFormat.formatAgentLabel(rawReplyActor, explicitReplyLabel, replySid)
                            : cleanAuthorLabel(firstNonEmpty(
                                    explicitReplyLabel,
                                    str(item, "author_name"), str(item, "by_name"),
                                    rawReplyActor));
                    String unitUid = extractUnitUid(item);
                    String agentTarget = str(item, "target");
                    String title = cleanTitle(firstNonEmpty(str(item, "title"), unitUid, author));
                    String at = firstNonEmpty(
                            str(item, "at"), str(item, "updated_at"),
                            str(item, "since"), str(item, "created_at"));
                    boolean unread = item.optBoolean("new", false) || item.optBoolean("unread", false);
                    List<MediaRef> media = extractMedia(item, body);
                    String key = firstNonEmpty(
                            str(item, "key"),
                            projectId + ":" + category + ":"
                                    + firstNonEmpty(str(item, "id"), unitUid, agentTarget, String.valueOf(j)));
                    MessageItem msg = new MessageItem(
                            key, category, itemKind, projectId, projectName,
                            unitUid, "", agentTarget, title, author, body, parentBody,
                            at, unread, media, item, proj);
                    if (isMention) {
                        mentions.add(msg);
                    } else {
                        replies.add(msg);
                    }
                }
            }

            // 2. groups.question -> waiting
            JSONArray questionArr = groups.optJSONArray("question");
            if (questionArr != null) {
                for (int j = 0; j < questionArr.length(); j++) {
                    JSONObject item = questionArr.optJSONObject(j);
                    if (item == null) continue;
                    String sid = firstNonEmpty(str(item, "session_id"), str(item, "run_id"));
                    String unitUid = sid.isEmpty() ? extractUnitUid(item) : "";
                    String body = firstNonEmpty(
                            joinQuestionLines(item.optJSONArray("questions")),
                            extractTextField(item, "body"),
                            extractTextField(item, "reason"),
                            extractTextField(item, "excerpt"),
                            extractTextField(item, "preview"));
                    String qActor = firstNonEmpty(str(item, "author"), str(item, "actor"), str(item, "by"));
                    String qLabel = firstNonEmpty(str(item, "author_label"), str(item, "by_label"), extractWorkedByLabel(item));
                    String author = !qLabel.isEmpty() || qActor.startsWith("agent:")
                            ? AvatarFormat.formatAgentLabel(qActor, qLabel, firstNonEmpty(sid, extractAuthorSessionId(item)))
                            : cleanAuthorLabel(firstNonEmpty(
                                    str(item, "author_name"), qActor,
                                    str(item, "agent"), str(item, "platform_label"), str(item, "platform")));
                    String title = cleanTitle(firstNonEmpty(str(item, "title"), unitUid, sid, author));
                    String at = firstNonEmpty(
                            str(item, "at"), str(item, "updated_at"),
                            str(item, "since"), str(item, "last_activity_at"), str(item, "created_at"));
                    boolean unread = item.optBoolean("new", true) || item.optBoolean("unread", false);
                    List<MediaRef> media = extractMedia(item, body);
                    String rawKind = firstNonEmpty(str(item, "kind").toLowerCase(Locale.ROOT), "question");
                    String key = firstNonEmpty(
                            str(item, "key"),
                            projectId + ":waiting:"
                                    + firstNonEmpty(sid, unitUid, str(item, "id"), String.valueOf(j)));
                    waiting.add(new MessageItem(
                            key, MSG_CATEGORY_WAITING, rawKind, projectId, projectName,
                            unitUid, sid, "", title, author, body, "",
                            at, unread, media, item, proj));
                }
            }

            // 3. groups.session -> waiting, errors, unseenDoneSessionIds, sessionBoardState
            JSONArray sessionArr = groups.optJSONArray("session");
            if (sessionArr != null) {
                for (int j = 0; j < sessionArr.length(); j++) {
                    JSONObject item = sessionArr.optJSONObject(j);
                    if (item == null) continue;
                    String sid = firstNonEmpty(str(item, "id"), str(item, "session_id"), str(item, "run_id"));
                    String state = firstNonEmpty(str(item, "state"), str(item, "status")).toLowerCase(Locale.ROOT);
                    if (!sid.isEmpty() && !state.isEmpty()) {
                        sessionBoardState.put(sid, state);
                    }
                    String author = cleanAuthorLabel(firstNonEmpty(
                            str(item, "author_label"), str(item, "author_name"),
                            str(item, "author"), str(item, "actor"),
                            str(item, "agent"), str(item, "platform_label"), str(item, "platform")));
                    String title = cleanTitle(firstNonEmpty(str(item, "title"), sid, author));
                    String at = firstNonEmpty(
                            str(item, "since"), str(item, "last_activity_at"),
                            str(item, "updated_at"), str(item, "at"), str(item, "created_at"));

                    if ("waiting".equals(state) || "waiting_user".equals(state)) {
                        String body = firstNonEmpty(
                                joinQuestionLines(item.optJSONArray("questions")),
                                extractTextField(item, "reason"),
                                extractTextField(item, "preview"),
                                title);
                        boolean unread = item.optBoolean("new", true);
                        List<MediaRef> media = extractMedia(item, body);
                        String key = firstNonEmpty(
                                str(item, "key"),
                                projectId + ":waiting:" + firstNonEmpty(sid, String.valueOf(j)));
                        waiting.add(new MessageItem(
                                key, MSG_CATEGORY_WAITING, "waiting", projectId, projectName,
                                "", sid, "", title, author, body, "",
                                at, unread, media, item, proj));
                    } else if ("error".equals(state) || "failed".equals(state)) {
                        String body = firstNonEmpty(
                                extractTextField(item, "reason"),
                                extractTextField(item, "error"),
                                extractTextField(item, "preview"));
                        boolean unread = item.optBoolean("new", true);
                        List<MediaRef> media = extractMedia(item, body);
                        String key = firstNonEmpty(
                                str(item, "key"),
                                projectId + ":error:" + firstNonEmpty(sid, String.valueOf(j)));
                        errors.add(new MessageItem(
                                key, MSG_CATEGORY_ERROR, "error", projectId, projectName,
                                "", sid, "", title, author, body, "",
                                at, unread, media, item, proj));
                    } else if ("done".equals(state)) {
                        if (allowDoneUnread && !sid.isEmpty() && item.optBoolean("new", true)) {
                            unseenDoneSessionIds.add(sid);
                        }
                    }
                }
            }
        }

        replies = collapseReviewGroupReplies(replies);
        mentions = collapseReviewGroupReplies(mentions);

        sortMessagesUnreadFirst(replies);
        sortMessagesUnreadFirst(mentions);
        sortMessagesByTimeDesc(waiting);
        sortMessagesByTimeDesc(errors);

        return new MessageQueues(replies, mentions, waiting, errors, unseenDoneSessionIds, sessionBoardState);
    }

    private static String extractReviewGroupId(String parentText) {
        if (parentText == null || parentText.isEmpty()) return "";
        Matcher m = REVIEW_GROUP_TAG_RE.matcher(parentText);
        return m.find() ? m.group(1).toUpperCase(Locale.ROOT) : "";
    }

    private static String normalizeBatchBody(String body) {
        if (body == null || body.isEmpty()) return "";
        String trimmed = body.trim();
        if (trimmed.length() > 280) trimmed = trimmed.substring(0, 280);
        return trimmed.replaceAll("\\s+", " ").toLowerCase(Locale.ROOT);
    }

    private static String reviewGroupReplyDedupKey(
            String projectId, String category, String author, String body, String parentText) {
        String rgId = extractReviewGroupId(parentText);
        if (rgId.isEmpty()) return "";
        String normBody = normalizeBatchBody(body);
        if (normBody.isEmpty()) return "";
        String normAuthor = author == null ? "" : author.trim().toLowerCase(Locale.ROOT);
        return (projectId == null ? "" : projectId.trim())
                + "|" + (category == null ? "" : category.trim())
                + "|" + rgId
                + "|" + normAuthor
                + "|" + normBody;
    }

    private static String extractReviewGroupIdFromItem(JSONObject item) {
        if (item == null) return "";
        JSONObject parentObj = item.optJSONObject("parent");
        String parentText = parentObj != null ? parentObj.optString("body", "") : "";
        String fromParent = extractReviewGroupId(parentText);
        if (!fromParent.isEmpty()) return fromParent;
        String direct = firstNonEmpty(str(item, "review_group"), str(item, "group_uid"), str(item, "rg_uid"));
        if (!direct.isEmpty()) {
            String upper = direct.trim().toUpperCase(Locale.ROOT);
            if (upper.startsWith("RG-")) return upper;
            return extractReviewGroupId(upper);
        }
        return "";
    }

    /**
     * Computes the shared Review Group batch-reply deduplication key for a raw {@code groups.reply}
     * JSON object, or {@code ""} if the item is not a review-group batch reply. Shared by Simple
     * Mode and Full Mode ({@link UnreadBadges.BoardBadge}, {@link NeedsInbox}, {@code GlobalBoardView}).
     */
    public static String reviewGroupReplyDedupKeyForJson(String projectId, JSONObject item) {
        if (item == null) return "";
        String rgId = extractReviewGroupIdFromItem(item);
        if (rgId.isEmpty()) return "";
        String kind = str(item, "kind").toLowerCase(Locale.ROOT);
        String cat = "mention".equals(kind) ? MSG_CATEGORY_MENTION : MSG_CATEGORY_REPLY;
        String author = cleanAuthorLabel(firstNonEmpty(
                str(item, "author_name"), str(item, "author"), str(item, "actor")));
        String bodyText = firstNonEmpty(
                extractTextField(item, "body"),
                extractTextField(item, "excerpt"),
                extractTextField(item, "preview"));
        String normBody = normalizeBatchBody(bodyText);
        if (normBody.isEmpty()) return "";
        String normAuthor = author == null ? "" : author.trim().toLowerCase(Locale.ROOT);
        return (projectId == null ? "" : projectId.trim())
                + "|" + cat
                + "|" + rgId
                + "|" + normAuthor
                + "|" + normBody;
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

    /**
     * Collapses identical batch replies posted to multiple member units of the same Review Group
     * (e.g. an agent replying once per member of {@code RG-23} with identical text) into one card
     * while preserving all underlying server comment keys and member unit UIDs for batch mark-read.
     */
    private static List<MessageItem> collapseReviewGroupReplies(List<MessageItem> input) {
        if (input == null || input.size() <= 1) return input;
        List<MessageItem> out = new ArrayList<>(input.size());
        Map<String, Integer> indexByDedupKey = new HashMap<>();
        for (MessageItem cur : input) {
            if (cur == null) continue;
            String rawParent = cur.parentBody;
            if ((rawParent == null || rawParent.isEmpty()) && cur.rawItem != null) {
                JSONObject pObj = cur.rawItem.optJSONObject("parent");
                if (pObj != null) rawParent = pObj.optString("body", "");
            }
            String rgId = extractReviewGroupId(rawParent);
            String dedupKey = reviewGroupReplyDedupKey(
                    cur.projectId, cur.category, cur.authorName, cur.body, rawParent);
            if (dedupKey.isEmpty()) {
                out.add(cur);
                continue;
            }
            Integer existingIdx = indexByDedupKey.get(dedupKey);
            if (existingIdx == null) {
                MessageItem tagged = rgId.equals(cur.reviewGroupId) ? cur : new MessageItem(
                        cur.key, cur.category, cur.rawKind, cur.projectId, cur.projectName,
                        cur.unitUid, cur.sessionId, cur.agentTarget, cur.title, cur.authorName,
                        cur.body, cur.parentBody, cur.updatedAt, cur.unread, cur.mediaUrls,
                        cur.rawItem, cur.rawProject, rgId, cur.mergedKeys, cur.mergedUnitUids);
                indexByDedupKey.put(dedupKey, out.size());
                out.add(tagged);
            } else {
                MessageItem prev = out.get(existingIdx);
                boolean curNewer = parseTimestampMs(cur.updatedAt) > parseTimestampMs(prev.updatedAt);
                MessageItem primary = curNewer ? cur : prev;
                List<String> keys = new ArrayList<>(prev.mergedKeys.size() + cur.mergedKeys.size());
                keys.addAll(prev.mergedKeys);
                keys.addAll(cur.mergedKeys);
                List<String> uids = new ArrayList<>(prev.mergedUnitUids.size() + cur.mergedUnitUids.size());
                uids.addAll(prev.mergedUnitUids);
                uids.addAll(cur.mergedUnitUids);
                MessageItem merged = new MessageItem(
                        primary.key, primary.category, primary.rawKind, primary.projectId, primary.projectName,
                        primary.unitUid, primary.sessionId, primary.agentTarget, primary.title, primary.authorName,
                        primary.body, primary.parentBody, primary.updatedAt,
                        prev.unread || cur.unread,
                        primary.mediaUrls, primary.rawItem, primary.rawProject,
                        rgId, keys, uids);
                out.set(existingIdx, merged);
            }
        }
        return out;
    }

    /**
     * Lightweight O(N) unread badge counter for Simple Mode bottom Messages tab.
     * Avoids allocating {@link MessageItem}s, Markdown excerpt folding, media regex extraction, and
     * list sorting so {@code applyBadges()} runs in &lt;0.2ms on the UI thread.
     */
    public static UnreadBadges.SessionBadge computeMessagesBadgeFast(
            JSONObject boardJson,
            String activeProjectId,
            boolean allProjects,
            UnreadBadges.SessionBadge fallback,
            java.util.function.Predicate<String> isOptimisticallyReadSession) {
        if (boardJson == null) return fallback != null ? fallback : UnreadBadges.SessionBadge.EMPTY;
        JSONArray projects = boardJson.optJSONArray("projects");
        if (projects == null || projects.length() == 0) {
            return fallback != null ? fallback : UnreadBadges.SessionBadge.EMPTY;
        }
        int repliesAndMentionsUnread = 0;
        int waitingCount = 0;
        boolean hasErr = fallback != null && fallback.errors > 0;
        boolean allowDoneUnread = isBoardDoneUnreadEnabled(boardJson);
        Set<String> waitingSessionIds = new LinkedHashSet<>();
        Set<String> extraUnreadSessions = new LinkedHashSet<>();
        Set<String> seenUnreadRgReplies = new LinkedHashSet<>();

        for (int i = 0; i < projects.length(); i++) {
            JSONObject proj = projects.optJSONObject(i);
            if (proj == null) continue;
            String pid = firstNonEmpty(str(proj, "id"), str(proj, "project_id"));
            JSONObject groups = proj.optJSONObject("groups");
            if (groups == null) continue;

            JSONArray replyArr = groups.optJSONArray("reply");
            for (int j = 0; replyArr != null && j < replyArr.length(); j++) {
                JSONObject item = replyArr.optJSONObject(j);
                if (item != null && (item.optBoolean("new", false) || item.optBoolean("unread", false))) {
                    JSONObject parentObj = item.optJSONObject("parent");
                    String parentText = parentObj != null ? parentObj.optString("body", "") : "";
                    String rgId = extractReviewGroupId(parentText);
                    if (!rgId.isEmpty()) {
                        String kind = str(item, "kind").toLowerCase(Locale.ROOT);
                        String cat = "mention".equals(kind) ? MSG_CATEGORY_MENTION : MSG_CATEGORY_REPLY;
                        String author = cleanAuthorLabel(firstNonEmpty(
                                str(item, "author_name"), str(item, "author"), str(item, "actor")));
                        String bodyText = firstNonEmpty(
                                extractTextField(item, "body"),
                                extractTextField(item, "excerpt"),
                                extractTextField(item, "preview"));
                        String dedupKey = reviewGroupReplyDedupKey(pid, cat, author, bodyText, parentText);
                        if (!dedupKey.isEmpty() && !seenUnreadRgReplies.add(dedupKey)) {
                            continue;
                        }
                    }
                    repliesAndMentionsUnread++;
                }
            }

            JSONArray questionArr = groups.optJSONArray("question");
            if (questionArr != null) {
                for (int j = 0; j < questionArr.length(); j++) {
                    JSONObject item = questionArr.optJSONObject(j);
                    if (item == null) continue;
                    waitingCount++;
                    String sid = firstNonEmpty(str(item, "session_id"), str(item, "run_id"));
                    if (!sid.isEmpty()) waitingSessionIds.add(sid);
                }
            }

            boolean sessionInScope = allProjects || pid.isEmpty()
                    || (activeProjectId != null && activeProjectId.equals(pid));
            JSONArray sessionArr = groups.optJSONArray("session");
            for (int j = 0; sessionArr != null && j < sessionArr.length(); j++) {
                JSONObject item = sessionArr.optJSONObject(j);
                if (item == null) continue;
                String sid = firstNonEmpty(str(item, "id"), str(item, "session_id"), str(item, "run_id"));
                String st = firstNonEmpty(str(item, "state"), str(item, "status")).toLowerCase(Locale.ROOT);
                if ("waiting".equals(st) || "waiting_user".equals(st)) {
                    waitingCount++;
                    if (!sid.isEmpty()) waitingSessionIds.add(sid);
                    continue;
                }
                boolean isErr = "error".equals(st) || "failed".equals(st) || "errored".equals(st);
                if (isErr) hasErr = true;
                if (!sessionInScope || sid.isEmpty() || waitingSessionIds.contains(sid)) continue;
                if (isOptimisticallyReadSession != null && isOptimisticallyReadSession.test(sid)) continue;
                boolean isDone = "done".equals(st);
                if (isDone && !allowDoneUnread) continue;
                boolean isDoneUnread = isDone && item.optBoolean("new", true);
                boolean isExplicitNew = !isDone && (item.optBoolean("new", false) || item.optBoolean("unread", false));
                if (isDoneUnread || isErr || isExplicitNew) {
                    extraUnreadSessions.add(sid);
                }
            }
        }
        if (fallback != null && fallback.unseenById != null) {
            for (Map.Entry<String, String> entry : fallback.unseenById.entrySet()) {
                String sid = entry.getKey();
                String outcome = entry.getValue();
                if (!allowDoneUnread && "done".equals(outcome)) continue;
                if (sid != null && !sid.isEmpty()
                        && !waitingSessionIds.contains(sid)
                        && (isOptimisticallyReadSession == null || !isOptimisticallyReadSession.test(sid))) {
                    extraUnreadSessions.add(sid);
                }
            }
        }
        int total = repliesAndMentionsUnread + waitingCount + extraUnreadSessions.size();
        return UnreadBadges.SessionBadge.ofCount(total, hasErr);
    }

    private static String joinQuestionLines(JSONArray arr) {
        if (arr == null || arr.length() == 0) return "";
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < arr.length(); i++) {
            Object el = arr.opt(i);
            String line;
            if (el instanceof JSONObject) {
                line = extractFromTextObject((JSONObject) el);
            } else if (el != null && el != JSONObject.NULL) {
                line = unwrapStructuredText(el.toString());
            } else {
                line = "";
            }
            if (line != null && !line.trim().isEmpty()) {
                if (sb.length() > 0) sb.append('\n');
                sb.append(line.trim());
            }
        }
        return sb.toString();
    }

    private static void sortMessagesUnreadFirst(List<MessageItem> list) {
        if (list == null || list.size() <= 1) return;
        list.sort((a, b) -> {
            if (a.unread != b.unread) return a.unread ? -1 : 1;
            return compareMessageTimeDesc(a, b);
        });
    }

    private static void sortMessagesByTimeDesc(List<MessageItem> list) {
        if (list == null || list.size() <= 1) return;
        list.sort(SimpleFeedModel::compareMessageTimeDesc);
    }

    private static int compareMessageTimeDesc(MessageItem a, MessageItem b) {
        int cmpTs = Long.compare(parseTimestampMs(b.updatedAt), parseTimestampMs(a.updatedAt));
        if (cmpTs != 0) return cmpTs;
        return b.updatedAt.compareTo(a.updatedAt);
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

    private static int priority(String kind) {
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

    // --------------------------------------------------- Excerpt & Markdown

    /**
     * Strips markdown headers, code fences, raw JSON objects, HTML tags, shell/code lines, image
     * tags, links, and formatting into crisp readable prose for Feed cards, capped cleanly at
     * {@code maxChars}.
     */
    public static String foldExcerpt(String text, int maxChars) {
        if (text == null || text.trim().isEmpty()) return "";
        if (maxChars <= 0) return "";
        String unwrapped = unwrapStructuredText(text);
        String cleaned = stripMarkdownLines(unwrapped)
                .replaceAll("\\((?:gpu|s|prj|job)_[0-9a-fA-F]{8,}\\)", "")
                .replaceAll("\\b(?:gpu|s|prj|job)_[0-9a-fA-F]{10,}\\b", "")
                .replace('\r', ' ')
                .replace('\n', ' ')
                .replaceAll("\\s+", " ")
                .trim();
        if (cleaned.length() <= maxChars) return cleaned;
        if (maxChars <= 1) return "…";
        int cut = maxChars - 1;
        int lastSpace = cleaned.lastIndexOf(' ', cut);
        if (lastSpace > cut - 14 && lastSpace > maxChars / 2) {
            cut = lastSpace;
        }
        return cleaned.substring(0, cut).trim() + "…";
    }

    /** Extracts human prose from a JSON field that may be a String or nested JSONObject (e.g. {@code preview: {"text":...}}). */
    public static String extractTextField(JSONObject item, String key) {
        if (item == null || key == null || !item.has(key) || item.isNull(key)) return "";
        Object raw = item.opt(key);
        if (raw == null || raw == JSONObject.NULL) return "";
        if (raw instanceof JSONObject) {
            return extractFromTextObject((JSONObject) raw);
        }
        if (raw instanceof JSONArray) {
            JSONArray arr = (JSONArray) raw;
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < arr.length() && sb.length() < 400; i++) {
                Object el = arr.opt(i);
                String part = (el instanceof JSONObject)
                        ? extractFromTextObject((JSONObject) el)
                        : (el == null ? "" : unwrapStructuredText(el.toString()));
                if (!part.isEmpty()) {
                    if (sb.length() > 0) sb.append('\n');
                    sb.append(part);
                }
            }
            return sb.toString().trim();
        }
        String s = raw.toString().trim();
        if ("null".equals(s)) return "";
        return unwrapStructuredText(s);
    }

    private static String extractFromTextObject(JSONObject obj) {
        if (obj == null) return "";
        String[] keys = {"text", "summary", "excerpt", "body", "message", "content", "reason", "prompt", "title"};
        for (String k : keys) {
            if (!obj.has(k) || obj.isNull(k)) continue;
            Object v = obj.opt(k);
            if (v instanceof JSONObject) {
                String nested = extractFromTextObject((JSONObject) v);
                if (!nested.isEmpty()) return nested;
            } else if (v != null) {
                String s = unwrapStructuredText(v.toString());
                if (!s.isEmpty()) return s;
            }
        }
        return "";
    }

    /** If a string is a serialized JSON payload (e.g. {@code {"text":"..."}}), unwraps its human prose. */
    public static String unwrapStructuredText(String raw) {
        if (raw == null) return "";
        String s = raw.trim();
        if (s.isEmpty() || "null".equals(s)) return "";
        if (s.startsWith("{") && s.contains("\"")) {
            try {
                JSONObject parsed = new JSONObject(s);
                String extracted = extractFromTextObject(parsed);
                if (!extracted.isEmpty()) return extracted;
                return "";
            } catch (Exception ignored) {
                // Truncated JSON blob like {"text":"T-0203 ...
                Matcher m = Pattern.compile("\"(?:text|summary|message|content|title|reason|prompt)\"\\s*:\\s*\"((?:[^\"\\\\]|\\\\.)*)").matcher(s);
                if (m.find()) {
                    return m.group(1)
                            .replace("\\n", "\n")
                            .replace("\\r", " ")
                            .replace("\\t", " ")
                            .replace("\\\"", "\"")
                            .replace("\\\\", "\\")
                            .trim();
                }
                if (s.matches("^\\{\\s*\"[A-Za-z0-9_.-]+\"\\s*:.*")) return "";
            }
        }
        return s;
    }

    static String cleanTitle(String raw) {
        String s = unwrapStructuredText(raw);
        if (s.isEmpty()) return "";
        s = EXPLICIT_ANCHOR_ID.matcher(s).replaceAll("");
        s = HTML_TAG.matcher(s).replaceAll("");
        s = s.replaceAll("\\s+", " ").trim();
        return s;
    }

    static String cleanAuthorLabel(String raw) {
        if (raw == null) return "";
        String s = raw.trim();
        if (s.isEmpty()) return "";
        int hash = s.indexOf('#');
        if (hash > 0) s = s.substring(0, hash);
        if (s.startsWith("agent:") && s.length() > 6) s = s.substring(6);
        else if (s.startsWith("human:") && s.length() > 6) s = s.substring(6);
        if ("ui".equalsIgnoreCase(s)) return "ARK";
        if ("antigravity".equalsIgnoreCase(s)) return "Antigravity";
        if ("codex".equalsIgnoreCase(s)) return "Codex";
        if ("claude".equalsIgnoreCase(s)) return "Claude";
        return s.trim();
    }

    static String stripMarkdownLines(String raw) {
        if (raw == null || raw.trim().isEmpty()) return "";
        String s = CODE_FENCE.matcher(raw).replaceAll(" ");
        s = UNCLOSED_CODE_FENCE.matcher(s).replaceAll(" ");
        s = LATEX_BLOCK.matcher(s).replaceAll(" ");
        s = MD_IMAGE.matcher(s).replaceAll("");
        s = MD_LINK.matcher(s).replaceAll("$1");
        s = HTML_TAG.matcher(s).replaceAll(" ");
        s = EXPLICIT_ANCHOR_ID.matcher(s).replaceAll("");
        s = REVIEW_ANCHOR.matcher(s).replaceAll("");
        s = FILE_URI_OR_ABS_PATH.matcher(s).replaceAll(" ");
        s = HEX_HASH.matcher(s).replaceAll("");

        StringBuilder out = new StringBuilder();
        for (String rawLine : s.split("\\r?\\n")) {
            String line = rawLine.trim();
            if (line.isEmpty()) continue;
            if (line.matches("^[-*_]{3,}$") || line.matches("^\\|?[\\s:-]+\\|?[\\s|:-]*$")) continue;
            if (looksLikeCodeOrJsonLine(line)) continue;
            line = line.replaceFirst("^#{1,6}\\s+", "");
            line = line.replaceFirst("^>+\\s*", "");
            line = line.replaceFirst("^(?:[-*+]|\\d+[.)])\\s+", "");
            line = line.replaceAll("\\*\\*([^*]+)\\*\\*", "$1")
                    .replaceAll("__([^_]+)__", "$1")
                    .replaceAll("\\*([^*]+)\\*", "$1")
                    .replaceAll("_([^_]+)_", "$1")
                    .replaceAll("~~([^~]+)~~", "$1")
                    .replaceAll("`([^`]+)`", "$1")
                    .replace('|', ' ')
                    .replaceAll("\\s+", " ")
                    .trim();
            if (line.isEmpty() || looksLikeCodeOrJsonLine(line)) continue;
            if (out.length() > 0) out.append('\n');
            out.append(line);
        }
        return out.toString();
    }

    /** Returns true for lines that are raw code, JSON, shell commands, stack traces, or logs. */
    static boolean looksLikeCodeOrJsonLine(String line) {
        if (line == null || line.isEmpty()) return true;
        String t = line.trim();
        if ((t.startsWith("{") && t.contains("\":")) || (t.startsWith("[{") && t.contains("\":"))) return true;
        if (t.startsWith("```") || t.startsWith("~~~")) return true;
        if (t.matches("^(?:import|package|public|private|protected|class|interface|enum|func|def|const|let|var|return|from|export|typedef|struct|async|await)\\s+.*")) {
            return true;
        }
        if (t.matches("^(?:\\$\\s+|git\\s+|cd\\s+|python3?\\s+|bash\\s+|sh\\s+|adb\\s+|curl\\s+|npm\\s+|gradle\\s+|./gradlew\\s+|go\\s+test\\s+|pytest\\s+).*")) {
            return true;
        }
        if (t.startsWith("at ") && t.contains("(") && t.endsWith(")")) return true;
        if (t.startsWith("Traceback (most recent call last)")) return true;
        if (t.endsWith(";") && (t.contains("(") || t.contains("="))) return true;
        // High code-punctuation density on non-CJK lines (e.g. "foo.bar(baz, qux) => { ... }")
        boolean hasCjk = false;
        int codePunct = 0;
        for (int i = 0; i < t.length(); i++) {
            char ch = t.charAt(i);
            if (ch >= 0x4E00 && ch <= 0x9FFF) { hasCjk = true; break; }
            if (ch == '{' || ch == '}' || ch == ';' || ch == '<' || ch == '>' || ch == '=' || ch == '[' || ch == ']') {
                codePunct++;
            }
        }
        return !hasCjk && t.length() >= 12 && codePunct >= 4 && (codePunct * 100 / t.length()) >= 18;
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
        boolean filterProjects = selectedProjectIds != null && !selectedProjectIds.isEmpty();
        boolean filterAssignees = selectedAssignees != null && !selectedAssignees.isEmpty();
        String ch = (channel == null || channel.isEmpty()) ? FILTER_RECOMMEND : channel.toLowerCase(Locale.ROOT);
        String needle = searchQuery == null ? "" : searchQuery.trim().toLowerCase(Locale.ROOT);
        boolean searching = !needle.isEmpty();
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
            if (searching) {
                if (smartQueryScore(it, needle) <= 0) continue;
                out.add(it);
                continue;
            }
            if (filterProjects && !selectedProjectIds.contains(it.projectId)) continue;
            if (filterAssignees && !matchesAssignees(it, selectedAssignees, currentUser)) continue;
            if (isHomeChannel) {
                if (FEED_SCOPE_ALL.equals(scope)) {
                    if (!isHomeFeedKind(it.kind)) continue;
                } else if (FEED_SCOPE_UNREAD.equals(scope)) {
                    if (!isActionableHomeItem(it) || !it.unread) continue;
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
        if (searching) {
            out.sort((a, b) -> {
                int cmpRel = Integer.compare(smartQueryScore(b, needle), smartQueryScore(a, needle));
                if (cmpRel != 0) return cmpRel;
                int cmpTs = Long.compare(parseTimestampMs(b.updatedAt), parseTimestampMs(a.updatedAt));
                if (cmpTs != 0) return cmpTs;
                return a.uid.compareTo(b.uid);
            });
        } else if (FILTER_HOT.equals(ch)) {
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

    private static void addAssigneeValue(Set<String> dest, Object raw) {
        String label = parseAssigneeLabel(raw);
        if (!label.isEmpty()) dest.add(label.toLowerCase(Locale.ROOT));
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

    // ----------------------------------------- Smart 推荐 & Authentic 热榜 Ranking

    /**
     * Smart Zhihu 「推荐」 score ("重要的和新的排前面"): combines importance ({@code P0/P1/critical/high},
     * {@code overdue/blocked}, actionable kind), unread boost, recency freshness curve, and
     * discussion/media tie-bonus.
     */
    public static int recommendScore(FeedItem item, long nowMs) {
        if (item == null) return 0;
        int score = 0;

        // 1. Importance score
        if (IMPORTANCE_P0.equals(item.importance) || IMPORTANCE_CRITICAL.equals(item.importance)) {
            score += 50;
        } else if (IMPORTANCE_P1.equals(item.importance) || IMPORTANCE_HIGH.equals(item.importance)) {
            score += 30;
        }
        if (item.overdue || item.blocked) {
            score += 25;
        }
        switch (item.kind) {
            case KIND_DECISION:
                score += 35;
                break;
            case KIND_APPROVAL:
                score += 30;
                break;
            case KIND_ACCEPTANCE:
                score += 28;
                break;
            case KIND_ASSIGNED:
                score += 26;
                break;
            case KIND_QUESTION:
                score += 26;
                break;
            case KIND_SESSION: {
                String st = item.status.toLowerCase(Locale.ROOT);
                if ("running".equals(st) || "waiting".equals(st) || "active".equals(st)
                        || "waiting_user".equals(st)) {
                    score += 22;
                }
                break;
            }
            case KIND_DELIVERY:
                score += 12;
                break;
            default:
                break;
        }

        // 2. Unread boost
        if (item.unread) {
            score += 32;
        }

        // 3. Freshness recency curve
        long ts = parseTimestampMs(item.updatedAt);
        if (ts > 0L) {
            long ageMs = Math.max(0L, nowMs - ts);
            if (ageMs < 3_600_000L) {
                score += 35;
            } else if (ageMs < 6L * 3_600_000L) {
                score += 25;
            } else if (ageMs < 24L * 3_600_000L) {
                score += 16;
            } else if (ageMs < 72L * 3_600_000L) {
                score += 8;
            } else if (ageMs < 7L * 24L * 3_600_000L) {
                score += 3;
            }
        }

        // 4. Richness / engagement tie-bonus
        score += Math.min(item.commentCount * 2, 10);
        if (item.hasMedia()) {
            score += 4;
        }
        return score;
    }

    /** Sorts feed items in-place for the Zhihu 「推荐」 tab (important & newest first). */
    public static void sortForRecommend(List<FeedItem> items) {
        sortForRecommend(items, System.currentTimeMillis());
    }

    /** Deterministic in-place sort for the Zhihu 「推荐」 tab using {@code nowMs}: unread pinned first, then smart score. */
    public static void sortForRecommend(List<FeedItem> items, long nowMs) {
        if (items == null || items.size() <= 1) return;
        items.sort((a, b) -> {
            int cmpUnread = Boolean.compare(b.unread, a.unread);
            if (cmpUnread != 0) return cmpUnread;
            int cmpScore = Integer.compare(recommendScore(b, nowMs), recommendScore(a, nowMs));
            if (cmpScore != 0) return cmpScore;
            int cmpTs = Long.compare(parseTimestampMs(b.updatedAt), parseTimestampMs(a.updatedAt));
            if (cmpTs != 0) return cmpTs;
            int cmpStr = b.updatedAt.compareTo(a.updatedAt);
            if (cmpStr != 0) return cmpStr;
            int cmpKind = Integer.compare(priority(b.kind), priority(a.kind));
            if (cmpKind != 0) return cmpKind;
            return a.uid.compareTo(b.uid);
        });
    }

    /**
     * Authentic Zhihu 「热榜」 ranking score weighing discussion activity, review iteration rounds,
     * actionable urgency, unread freshness, and visual media attachments.
     */
    public static int hotScore(FeedItem item, long nowMs) {
        if (item == null) return 0;
        int score = 0;

        // Active discussion & review iteration intensity
        score += item.commentCount * 14;
        score += item.round * 10;

        // Actionable urgency & importance
        if (item.isReviewable()) {
            score += 30;
        }
        if (item.isHighImportance()) {
            score += 25;
            if (item.isCriticalImportance()) score += 10;
        }

        // Unread freshness + time-decay
        if (item.unread) {
            score += 24;
        }
        long ts = parseTimestampMs(item.updatedAt);
        if (ts > 0L) {
            long ageMs = Math.max(0L, nowMs - ts);
            if (ageMs < 3_600_000L) {
                score += 24;
            } else if (ageMs < 6L * 3_600_000L) {
                score += 18;
            } else if (ageMs < 24L * 3_600_000L) {
                score += 12;
            } else if (ageMs < 72L * 3_600_000L) {
                score += 6;
            } else if (ageMs < 7L * 24L * 3_600_000L) {
                score += 2;
            }
        }

        // Visual / media attachments
        if (item.hasMedia()) {
            score += 10;
        }
        if (item.pendingCount > 1) {
            score += Math.min(item.pendingCount * 3, 12);
        }
        return score;
    }

    /** Human-readable positive heat value for Zhihu Hot-List metric display (e.g. {@code 96 热度}). */
    public static int hotHeatValue(FeedItem item, long nowMs) {
        return Math.max(12, hotScore(item, nowMs));
    }

    /** Sorts feed items in-place for the Zhihu 「热榜」 tab. */
    public static void sortForHotList(List<FeedItem> items) {
        sortForHotList(items, System.currentTimeMillis());
    }

    /** Deterministic in-place sort for the Zhihu 「热榜」 tab using {@code nowMs}. */
    public static void sortForHotList(List<FeedItem> items, long nowMs) {
        if (items == null || items.size() <= 1) return;
        items.sort((a, b) -> {
            int cmpHot = Integer.compare(hotScore(b, nowMs), hotScore(a, nowMs));
            if (cmpHot != 0) return cmpHot;
            int cmpTs = Long.compare(parseTimestampMs(b.updatedAt), parseTimestampMs(a.updatedAt));
            if (cmpTs != 0) return cmpTs;
            int cmpStr = b.updatedAt.compareTo(a.updatedAt);
            if (cmpStr != 0) return cmpStr;
            int cmpComments = Integer.compare(b.commentCount, a.commentCount);
            if (cmpComments != 0) return cmpComments;
            return Integer.compare(priority(b.kind), priority(a.kind));
        });
    }

    /** Parses ISO-8601 timestamps to epoch millis in pure Java (0 if unparseable). */
    public static long parseTimestampMs(String iso) {
        if (iso == null || iso.trim().isEmpty()) return 0L;
        String clean = iso.trim();
        try {
            return OffsetDateTime.parse(clean).toInstant().toEpochMilli();
        } catch (DateTimeParseException ignored) {}
        try {
            return Instant.parse(clean).toEpochMilli();
        } catch (DateTimeParseException ignored) {}
        try {
            return LocalDateTime.parse(clean).toInstant(ZoneOffset.UTC).toEpochMilli();
        } catch (DateTimeParseException ignored) {}
        if (clean.length() >= 19 && clean.charAt(10) == ' ') {
            try {
                return LocalDateTime.parse(clean.substring(0, 19).replace(' ', 'T'))
                        .toInstant(ZoneOffset.UTC).toEpochMilli();
            } catch (DateTimeParseException ignored) {}
        }
        return 0L;
    }

    static String parseImportance(JSONObject item) {
        if (item == null) return "";
        String[] stringKeys = {"importance", "priority", "severity", "urgency", "level"};
        for (String key : stringKeys) {
            if (!item.has(key) || item.isNull(key)) continue;
            Object raw = item.opt(key);
            if (raw instanceof Number) {
                int num = ((Number) raw).intValue();
                if ("priority".equals(key) || "level".equals(key)) {
                    if (num <= 0) return IMPORTANCE_P0;
                    if (num == 1) return IMPORTANCE_P1;
                    if (num == 2) return IMPORTANCE_P2;
                    return IMPORTANCE_LOW;
                }
                if (num >= 80) return IMPORTANCE_CRITICAL;
                if (num >= 50) return IMPORTANCE_HIGH;
                if (num >= 20) return IMPORTANCE_NORMAL;
                return IMPORTANCE_LOW;
            }
            String norm = normalizeImportance(str(item, key));
            if (!norm.isEmpty()) return norm;
        }
        return "";
    }

    static String normalizeImportance(String raw) {
        if (raw == null || raw.trim().isEmpty()) return "";
        String v = raw.trim().toLowerCase(Locale.ROOT);
        switch (v) {
            case "p0":
            case "0":
            case "sev0":
            case "blocker":
                return IMPORTANCE_P0;
            case "critical":
            case "urgent":
            case "highest":
                return IMPORTANCE_CRITICAL;
            case "p1":
            case "1":
            case "sev1":
                return IMPORTANCE_P1;
            case "high":
            case "important":
                return IMPORTANCE_HIGH;
            case "p2":
            case "2":
            case "sev2":
                return IMPORTANCE_P2;
            case "normal":
            case "medium":
            case "default":
                return IMPORTANCE_NORMAL;
            case "p3":
            case "p4":
            case "low":
            case "minor":
                return IMPORTANCE_LOW;
            default:
                return "";
        }
    }

    /**
     * Smart fuzzy + multi-token search matcher (non-rigid): supports multi-word out-of-order
     * queries, separator-insensitive UID matching ({@code t273} -> {@code T-0273}), non-contiguous
     * CJK matching ({@code 评论折叠} -> {@code 评论区的折叠}), kind aliases ({@code 验收/审批/决策/分配}),
     * ordered subsequence matching, and 1-edit-distance Latin typo tolerance.
     */
    public static boolean matchesQuery(FeedItem item, String query) {
        if (item == null || query == null || query.trim().isEmpty()) return true;
        return smartQueryScore(item, query) > 0;
    }

    /** Returns a positive relevance score when {@code item} smartly matches {@code query}, else 0. */
    public static int smartQueryScore(FeedItem item, String query) {
        if (item == null || query == null) return 0;
        String trimmed = query.trim().toLowerCase(Locale.ROOT);
        if (trimmed.isEmpty()) return 1;

        String title = safeLower(item.title);
        String uid = safeLower(item.uid);
        StringBuilder memberUidBuf = new StringBuilder(safeLower(item.unitUid));
        for (String mUid : item.groupMemberUids) {
            if (mUid != null && !mUid.isEmpty()) {
                if (memberUidBuf.length() > 0) memberUidBuf.append(' ');
                memberUidBuf.append(mUid.toLowerCase(Locale.ROOT));
            }
        }
        String unitUid = memberUidBuf.toString();
        String project = safeLower(item.projectName);
        String author = safeLower(item.authorLabel);
        String kindAliases = kindSearchAliases(item.kind);
        String secondary = safeLower(item.excerpt) + " " + safeLower(item.reviewNote) + " " + safeLower(item.bodyText);
        String primaryCombined = title + " " + uid + " " + unitUid + " " + project + " " + author + " " + kindAliases;
        String allCombined = primaryCombined + " " + secondary;

        // Direct full-phrase boost
        int phraseBonus = 0;
        if (uid.equals(trimmed) || unitUid.equals(trimmed) || title.equals(trimmed)) {
            phraseBonus = 180;
        } else if (matchesLooseUid(compactAlnum(trimmed), uid) || matchesLooseUid(compactAlnum(trimmed), unitUid)) {
            phraseBonus = 150;
        } else if (title.contains(trimmed) || uid.contains(trimmed) || unitUid.contains(trimmed)) {
            phraseBonus = 95;
        } else if (project.contains(trimmed) || author.contains(trimmed) || matchesKindAliasWord(trimmed, kindAliases)) {
            phraseBonus = 55;
        } else if (secondary.contains(trimmed)) {
            phraseBonus = 25;
        }

        // Tokenize on whitespace & common punctuation; every token must match precisely
        String[] rawTokens = trimmed.split("[\\s,，、/;:：]+");
        List<String> tokens = new ArrayList<>();
        for (String tok : rawTokens) {
            if (!tok.isEmpty()) tokens.add(tok);
        }
        if (tokens.isEmpty()) return phraseBonus > 0 ? phraseBonus : 1;

        String compactUid = compactAlnum(uid + " " + unitUid);
        String compactTitle = compactAlnum(title);
        String[] titleWords = splitAsciiWords(title);

        int total = phraseBonus;
        for (String tok : tokens) {
            int tokScore = scoreToken(
                    tok, title, uid, unitUid, project, author, kindAliases, secondary,
                    compactUid, compactTitle, titleWords);
            if (tokScore <= 0) {
                return 0;
            }
            total += tokScore;
        }
        return total;
    }

    private static int scoreToken(
            String tok,
            String title,
            String uid,
            String unitUid,
            String project,
            String author,
            String kindAliases,
            String secondary,
            String compactUid,
            String compactTitle,
            String[] titleWords) {
        // 1. Exact & direct substring match with strong UID / title priority
        if (uid.equals(tok) || unitUid.equals(tok)) return 150;
        String compactTok = compactAlnum(tok);
        if (compactTok.length() >= 2
                && (matchesLooseUid(compactTok, uid) || matchesLooseUid(compactTok, unitUid))) {
            return 130;
        }
        if (title.startsWith(tok) || uid.startsWith(tok) || unitUid.startsWith(tok)) return 110;
        if (title.contains(tok)) return 95;
        if (uid.contains(tok) || unitUid.contains(tok)) return 90;
        if (project.contains(tok) || author.contains(tok)) return 65;
        if (matchesKindAliasWord(tok, kindAliases)) return 55;
        if (secondary.contains(tok)) return 35;

        // 2. Separator-insensitive match ONLY against UID or title (never across long body text)
        if (compactTok.length() >= 3) {
            if (compactUid.contains(compactTok)) return 75;
            if (compactTitle.contains(compactTok)) return 55;
        }

        // 3. Controlled CJK ordered subsequence ONLY inside title with tight proximity span
        //    (e.g. "评论折叠" -> "评论区的折叠", never scattered single chars across body text)
        if (containsCjk(tok) && tok.length() >= 2) {
            if (isTightOrderedSubsequence(tok, title)) return 48;
            return 0;
        }

        // 4. 1-edit-distance typo tolerance ONLY on title words of length >= 5 (e.g. "andriod" -> "android")
        if (compactTok.length() >= 5 && isAsciiAlnum(compactTok)) {
            for (String w : titleWords) {
                if (w.length() >= 4 && withinEditDistanceOne(compactTok, w)) return 40;
            }
        }
        return 0;
    }

    private static boolean matchesKindAliasWord(String tok, String kindAliases) {
        if (tok == null || tok.isEmpty() || kindAliases == null || kindAliases.isEmpty()) return false;
        for (String alias : kindAliases.split(" ")) {
            if (alias.equals(tok)) return true;
        }
        return false;
    }

    /**
     * Ordered subsequence matcher restricted to a compact character window inside {@code title},
     * preventing scattered characters from producing false positives.
     */
    private static boolean isTightOrderedSubsequence(String needle, String title) {
        if (needle == null || needle.isEmpty() || title == null || title.isEmpty()) return false;
        int n = needle.length();
        int maxSpan = n * 3 + 4;
        char first = needle.charAt(0);
        for (int start = title.indexOf(first); start >= 0; start = title.indexOf(first, start + 1)) {
            int j = 1;
            int limit = Math.min(title.length(), start + maxSpan);
            for (int i = start + 1; i < limit && j < n; i++) {
                if (title.charAt(i) == needle.charAt(j)) j++;
            }
            if (j == n) return true;
        }
        return false;
    }

    private static String safeLower(String s) {
        return s == null ? "" : s.toLowerCase(Locale.ROOT);
    }

    private static String kindSearchAliases(String kind) {
        if (kind == null) return "";
        switch (kind) {
            case KIND_ACCEPTANCE: return "验收 待验收 acceptance review";
            case KIND_DELIVERY: return "交付 交付包 验收 同批 同批提交 批量 autogroup delivery acceptance";
            case KIND_APPROVAL: return "审批 待审批 approval";
            case KIND_DECISION: return "决策 待决策 拍板 decision";
            case KIND_ASSIGNED: return "分配 分配给你 指派 assigned";
            case KIND_QUESTION: return "提问 等待回答 问题 question waiting";
            case KIND_REPLY: return "评论 回复 评论回复 reply comment";
            case KIND_MENTION: return "@ @我的 提及 mention";
            default: return kind;
        }
    }

    private static String compactAlnum(String s) {
        if (s == null || s.isEmpty()) return "";
        StringBuilder sb = new StringBuilder(s.length());
        for (int i = 0; i < s.length(); i++) {
            char ch = s.charAt(i);
            if (Character.isLetterOrDigit(ch)) sb.append(ch);
        }
        return sb.toString();
    }

    private static boolean matchesLooseUid(String compactTok, String rawUid) {
        if (compactTok.length() < 2 || rawUid == null || rawUid.isEmpty()) return false;
        String normUid = compactAlnum(rawUid);
        if (normUid.equals(compactTok)) return true;
        // Strip leading zeros between prefix letters and digits: "t0273" -> "t273"
        String strippedUid = normUid.replaceFirst("^([a-z]+)0+(\\d+)$", "$1$2");
        String strippedTok = compactTok.replaceFirst("^([a-z]+)0+(\\d+)$", "$1$2");
        return !strippedUid.isEmpty() && strippedUid.equals(strippedTok);
    }

    private static boolean containsCjk(String s) {
        for (int i = 0; i < s.length(); i++) {
            char ch = s.charAt(i);
            if (ch >= 0x4E00 && ch <= 0x9FFF) return true;
        }
        return false;
    }

    private static int cjkFuzzyScore(String tok, String haystack) {
        if (tok.isEmpty() || haystack.isEmpty()) return 0;
        if (isSubsequence(tok, haystack)) return 14;
        int matched = 0;
        int significant = 0;
        for (int i = 0; i < tok.length(); i++) {
            char ch = tok.charAt(i);
            if (Character.isWhitespace(ch)) continue;
            significant++;
            if (haystack.indexOf(ch) >= 0) matched++;
        }
        if (significant == 0) return 0;
        if (matched == significant) return 10;
        if (significant >= 4 && matched * 4 >= significant * 3) return 6;
        return 0;
    }

    private static boolean isSubsequence(String needle, String haystack) {
        if (needle.isEmpty()) return true;
        int j = 0;
        for (int i = 0; i < haystack.length() && j < needle.length(); i++) {
            if (haystack.charAt(i) == needle.charAt(j)) j++;
        }
        return j == needle.length();
    }

    private static boolean isAsciiAlnum(String s) {
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (!((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'))) return false;
        }
        return true;
    }

    private static String[] splitAsciiWords(String s) {
        if (s == null || s.isEmpty()) return new String[0];
        return s.split("[^a-z0-9]+");
    }

    private static boolean withinEditDistanceOne(String a, String b) {
        if (a == null || b == null) return false;
        int la = a.length();
        int lb = b.length();
        if (lb < 3 || Math.abs(la - lb) > 1) return false;
        if (a.equals(b)) return true;
        int i = 0;
        int j = 0;
        int edits = 0;
        while (i < la && j < lb) {
            if (a.charAt(i) == b.charAt(j)) {
                i++;
                j++;
            } else {
                // Allow adjacent transposition (e.g. "andriod" <-> "android") as 1 typo
                if (edits == 0 && i + 1 < la && j + 1 < lb
                        && a.charAt(i) == b.charAt(j + 1)
                        && a.charAt(i + 1) == b.charAt(j)) {
                    edits++;
                    i += 2;
                    j += 2;
                    continue;
                }
                if (++edits > 1) return false;
                if (la > lb) i++;
                else if (lb > la) j++;
                else {
                    i++;
                    j++;
                }
            }
        }
        if (i < la || j < lb) edits++;
        return edits <= 1;
    }

    public static boolean matchesStatusPill(FeedItem item, String pill) {
        if (item == null) return false;
        if (pill == null || pill.isEmpty() || FILTER_ALL.equals(pill)) {
            return isHomeFeedKind(item.kind);
        }
        if (FILTER_ACCEPTANCE.equals(pill)) {
            return KIND_ACCEPTANCE.equals(item.kind) || KIND_DELIVERY.equals(item.kind);
        }
        return pill.equals(item.kind);
    }

    /** Filters items to the focused Review ("审阅") queue requiring human action. */
    public static List<FeedItem> filterReviewQueue(List<FeedItem> items, Set<String> selectedProjectIds) {
        if (items == null || items.isEmpty()) return Collections.emptyList();
        boolean filterProjects = selectedProjectIds != null && !selectedProjectIds.isEmpty();
        List<FeedItem> out = new ArrayList<>();
        for (FeedItem it : items) {
            if (it == null) continue;
            if (filterProjects && !selectedProjectIds.contains(it.projectId)) continue;
            if (it.isReviewable()) out.add(it);
        }
        return out;
    }

    // -------------------------------------------------------- Media helpers

    /**
     * Extracts all image & video references from a JSON board/unit/comment object across all known
     * media array fields ({@code media}, {@code attachments}, {@code images}, {@code preview_media},
     * {@code previews}, {@code files}) plus any inline Markdown {@code ![alt](url)} /
     * {@code media:<id>} references in {@code markdownTexts}, deduplicated by URL.
     */
    public static List<MediaRef> extractMedia(JSONObject item, String... markdownTexts) {
        List<MediaRef> out = new ArrayList<>();
        extractMediaInto(item, out);
        if (markdownTexts != null) {
            for (String md : markdownTexts) {
                extractMarkdownMedia(md, out);
            }
        }
        return out;
    }

    public static boolean isVideoUrl(String kind, String url) {
        return isVideoMedia(kind, "", "", url);
    }

    public static boolean isVideoMedia(String kind, String previewKind, String mime, String url) {
        String k = kind == null ? "" : kind.trim().toLowerCase(Locale.ROOT);
        if ("video".equals(k)) return true;
        String pk = previewKind == null ? "" : previewKind.trim().toLowerCase(Locale.ROOT);
        if ("video".equals(pk)) return true;
        String m = mime == null ? "" : mime.trim().toLowerCase(Locale.ROOT);
        if (m.startsWith("video/")) return true;
        String u = stripUrlQueryAndFragment(url);
        return u.endsWith(".mp4") || u.endsWith(".webm") || u.endsWith(".mov")
                || u.endsWith(".m4v") || u.endsWith(".mkv");
    }

    public static boolean isImageMedia(String kind, String previewKind, String mime, String url) {
        String k = kind == null ? "" : kind.trim().toLowerCase(Locale.ROOT);
        if ("image".equals(k)) return true;
        String pk = previewKind == null ? "" : previewKind.trim().toLowerCase(Locale.ROOT);
        if ("image".equals(pk)) return true;
        String m = mime == null ? "" : mime.trim().toLowerCase(Locale.ROOT);
        if (m.startsWith("image/")) return true;
        String u = stripUrlQueryAndFragment(url);
        return u.endsWith(".png") || u.endsWith(".jpg") || u.endsWith(".jpeg")
                || u.endsWith(".gif") || u.endsWith(".webp") || u.endsWith(".svg")
                || u.endsWith(".bmp") || u.endsWith(".avif");
    }

    private static String stripUrlQueryAndFragment(String url) {
        if (url == null) return "";
        String u = url.trim().toLowerCase(Locale.ROOT);
        int q = u.indexOf('?');
        if (q >= 0) u = u.substring(0, q);
        int h = u.indexOf('#');
        if (h >= 0) u = u.substring(0, h);
        return u;
    }

    private static void extractMediaInto(JSONObject item, List<MediaRef> out) {
        if (item == null) return;
        Set<String> seen = new LinkedHashSet<>();
        for (MediaRef existing : out) seen.add(existing.url);

        for (String arrayKey : MEDIA_ARRAY_KEYS) {
            JSONArray arr = item.optJSONArray(arrayKey);
            if (arr == null || arr.length() == 0) continue;
            boolean strictImageArray = "images".equals(arrayKey);
            for (int i = 0; i < arr.length(); i++) {
                Object entry = arr.opt(i);
                if (entry instanceof String) {
                    String resolved = normalizeMediaHref((String) entry);
                    if (resolved.isEmpty() || !seen.add(resolved)) continue;
                    boolean isVideo = isVideoMedia("", "", "", resolved);
                    boolean isImage = !isVideo && (strictImageArray
                            || isImageMedia("", "", "", resolved)
                            || RAW_MEDIA_API_URL.matcher(resolved).matches());
                    if (!isImage && !isVideo) continue;
                    out.add(new MediaRef(resolved, "", isVideo));
                    continue;
                }
                if (!(entry instanceof JSONObject)) continue;
                JSONObject m = (JSONObject) entry;
                String resolved = resolveMediaObjectUrl(m);
                if (resolved.isEmpty() || !seen.add(resolved)) continue;

                String previewKind = str(m, "preview_kind");
                String kind = str(m, "kind");
                String mime = firstNonEmpty(str(m, "mime"), str(m, "mime_type"), str(m, "content_type"));
                String caption = firstNonEmpty(str(m, "caption"), str(m, "title"),
                        str(m, "filename"), str(m, "name"));
                String poster = firstNonEmpty(
                        str(m, "poster_url"),
                        str(m, "thumbnail_url"),
                        str(m, "thumb_url"),
                        str(m, "cover_url"));

                boolean isVideo = isVideoMedia(kind, previewKind, mime, resolved)
                        || isVideoMedia("", "", "", caption);
                boolean unlabelledMediaApi = previewKind.isEmpty() && kind.isEmpty() && mime.isEmpty()
                        && RAW_MEDIA_API_URL.matcher(resolved).matches();
                boolean isImage = !isVideo && (m.optBoolean("is_image", false)
                        || strictImageArray
                        || unlabelledMediaApi
                        || isImageMedia(kind, previewKind, mime, resolved)
                        || isImageMedia("", "", "", caption));
                if (!isImage && !isVideo) continue;
                out.add(new MediaRef(resolved, caption, isVideo, poster));
            }
        }
    }

    private static String resolveMediaObjectUrl(JSONObject m) {
        if (m == null) return "";
        String candidate = firstNonEmpty(
                str(m, "raw_url"),
                str(m, "url"),
                str(m, "src"),
                str(m, "href"),
                str(m, "preview_url"),
                str(m, "download_url"),
                str(m, "path"));
        if (!candidate.isEmpty()) {
            return normalizeMediaHref(candidate);
        }
        long id = m.optLong("media_id", m.optLong("id", -1L));
        if (id > 0L) {
            return "/api/media/" + id + "/raw";
        }
        return "";
    }

    static String normalizeMediaHref(String rawHref) {
        if (rawHref == null) return "";
        String href = rawHref.trim();
        if (href.isEmpty()) return "";
        if (href.matches("media:[0-9]{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?")) {
            int at = href.indexOf('@');
            String id = at > 0 ? href.substring(6, at) : href.substring(6);
            return "/api/media/" + id + "/raw";
        }
        if (href.startsWith("/") || href.startsWith("http://") || href.startsWith("https://")) {
            return href;
        }
        return "";
    }

    public static void extractMarkdownMedia(String markdown, List<MediaRef> out) {
        if (markdown == null || markdown.isEmpty()) return;
        Set<String> seen = new LinkedHashSet<>();
        for (MediaRef existing : out) seen.add(existing.url);

        // 1. Markdown image tags: ![caption](url)
        Matcher m = MD_IMAGE.matcher(markdown);
        while (m.find()) {
            String caption = m.group(1) == null ? "" : m.group(1).trim();
            String href = m.group(2) == null ? "" : m.group(2).trim();
            if (href.isEmpty()) continue;
            if (isNonVisualFile(href) || isNonVisualFile(caption)) continue;
            boolean timestampedAnchor = href.startsWith("media:") && href.contains("@");
            String resolved = normalizeMediaHref(href);
            if (resolved.isEmpty() || !seen.add(resolved)) continue;
            boolean isVideo = timestampedAnchor
                    || isVideoMedia("", "", "", resolved)
                    || isVideoMedia("", "", "", caption);
            out.add(new MediaRef(resolved, caption, isVideo));
        }

        // 2. Markdown links pointing directly to image/video files or video anchors: [caption](url)
        Matcher linkM = MD_LINK.matcher(markdown);
        while (linkM.find()) {
            String caption = linkM.group(1) == null ? "" : linkM.group(1).trim();
            String href = linkM.group(2) == null ? "" : linkM.group(2).trim();
            if (href.isEmpty()) continue;
            if (isNonVisualFile(href) || isNonVisualFile(caption)) continue;
            boolean timestampedAnchor = href.startsWith("media:") && href.contains("@");
            String resolved = normalizeMediaHref(href);
            if (resolved.isEmpty()) continue;
            boolean isVideo = timestampedAnchor
                    || isVideoMedia("", "", "", resolved)
                    || isVideoMedia("", "", "", caption);
            boolean isImage = !isVideo && (isImageMedia("", "", "", resolved)
                    || isImageMedia("", "", "", caption));
            if (!isImage && !isVideo) continue;
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, caption, isVideo));
        }

        // 3. Standalone timestamped video anchors in prose: media:<id>@0:08-0:12
        // (Bare media:<id> without timestamp may be an .apk/.pdf/.zip document and must NOT become a blank grey cover!)
        Matcher refM = STANDALONE_VIDEO_ANCHOR.matcher(markdown);
        while (refM.find()) {
            String id = refM.group(1);
            String resolved = "/api/media/" + id + "/raw";
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, "media:" + id, true));
        }

        // 4. Bare /api/media/project/{id}/raw references (always uploaded project images)
        Matcher rawM = RAW_MEDIA_API_URL.matcher(markdown);
        while (rawM.find()) {
            String resolved = rawM.group();
            if (!resolved.contains("/project/")) continue;
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, "", isVideoMedia("", "", "", resolved)));
        }
    }

    private static boolean isNonVisualFile(String nameOrUrl) {
        if (nameOrUrl == null || nameOrUrl.trim().isEmpty()) return false;
        String clean = stripUrlQueryAndFragment(nameOrUrl);
        return NON_MEDIA_EXT.matcher(clean).matches();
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
        if (o == null || o.isNull(key)) return "";
        String v = o.optString(key, "");
        return "null".equals(v) ? "" : v.trim();
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.trim().isEmpty()) return v.trim();
        }
        return "";
    }

    /** Returns the candidate with the newest parsed timestamp (falling back to first non-empty). */
    public static String pickNewestTimestamp(String... values) {
        String best = "";
        long bestMs = 0L;
        for (String v : values) {
            if (v == null) continue;
            String clean = v.trim();
            if (clean.isEmpty() || "null".equalsIgnoreCase(clean)) continue;
            long ms = parseTimestampMs(clean);
            if (best.isEmpty()) {
                best = clean;
                bestMs = ms;
            } else if (ms > bestMs) {
                best = clean;
                bestMs = ms;
            }
        }
        return best;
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

    /**
     * Extracts unified article header metadata across unit JSON, {@code /api/units/{uid}/review},
     * review-group JSON, and fallback card JSON so review rounds, revision counts, and latest
     * modification timestamps are always surfaced even after send-back or acceptance.
     */
    public static ArticleMeta extractArticleMeta(
            JSONObject unit,
            JSONObject review,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String initialUpdatedAt) {
        int round = 0;
        String outcome = "";
        String reviewLatestAt = "";

        if (review != null) {
            round = Math.max(round, review.optInt("round", 0));
            JSONObject current = review.optJSONObject("current");
            if (current != null) {
                round = Math.max(round, current.optInt("round", 0));
                reviewLatestAt = pickNewestTimestamp(reviewLatestAt,
                        str(current, "closed_at"), str(current, "opened_at"));
                String curOut = str(current, "outcome");
                if (!curOut.isEmpty()) outcome = curOut;
            }
            JSONArray rounds = review.optJSONArray("rounds");
            if (rounds != null && rounds.length() > 0) {
                round = Math.max(round, rounds.length());
                JSONObject last = null;
                int maxRound = 0;
                for (int i = 0; i < rounds.length(); i++) {
                    JSONObject r = rounds.optJSONObject(i);
                    if (r == null) continue;
                    int rn = r.optInt("round", i + 1);
                    if (rn >= maxRound) {
                        maxRound = rn;
                        last = r;
                    }
                    reviewLatestAt = pickNewestTimestamp(reviewLatestAt,
                            str(r, "closed_at"), str(r, "opened_at"));
                }
                round = Math.max(round, maxRound);
                if (last != null && outcome.isEmpty()) {
                    outcome = str(last, "outcome");
                }
            }
        }
        if (reviewGroup != null) {
            round = Math.max(round, reviewGroup.optInt("round", 0));
            if (outcome.isEmpty()) {
                String rgStatus = str(reviewGroup, "status");
                if ("sent-back".equals(rgStatus) || "sent_back".equals(rgStatus)
                        || "accepted".equals(rgStatus) || "closed".equals(rgStatus)) {
                    outcome = rgStatus;
                }
            }
        }
        if (unit != null) {
            round = Math.max(round, Math.max(unit.optInt("review_round", 0), unit.optInt("round", 0)));
            if (outcome.isEmpty()) {
                JSONArray tags = unit.optJSONArray("tags");
                for (int i = 0; tags != null && i < tags.length(); i++) {
                    String t = tags.optString(i, "").trim().toLowerCase(Locale.ROOT);
                    if ("needs:sent-back".equals(t)) { outcome = "sent-back"; break; }
                    if ("needs:accepted".equals(t)) { outcome = "accepted"; break; }
                    if ("needs:decided".equals(t)) { outcome = "decided"; break; }
                }
            }
        }
        if (fallbackRaw != null) {
            round = Math.max(round, Math.max(fallbackRaw.optInt("round", 0), fallbackRaw.optInt("review_round", 0)));
        }

        int editCount = 0;
        if (unit != null) {
            editCount = Math.max(unit.optInt("revision", 0), unit.optInt("revisions_count", 0));
            JSONArray activity = unit.optJSONArray("activity");
            if (activity != null && activity.length() > 0) {
                int contentEdits = 0;
                int totalUpdates = 0;
                for (int i = 0; i < activity.length(); i++) {
                    JSONObject ev = activity.optJSONObject(i);
                    if (ev == null) continue;
                    String action = str(ev, "action");
                    if ("unit.update".equals(action)) {
                        totalUpdates++;
                        JSONObject detail = ev.optJSONObject("detail");
                        JSONArray fields = detail == null ? null : detail.optJSONArray("fields");
                        boolean touchedContent = false;
                        for (int f = 0; fields != null && f < fields.length(); f++) {
                            String fn = fields.optString(f, "");
                            if ("body".equals(fn) || "title".equals(fn)) {
                                touchedContent = true;
                                break;
                            }
                        }
                        if (touchedContent) contentEdits++;
                    }
                }
                editCount = Math.max(editCount, contentEdits > 0 ? contentEdits : totalUpdates);
            }
        }

        String updatedAt = pickNewestTimestamp(
                unit == null ? "" : str(unit, "updated_at"),
                unit == null ? "" : str(unit, "review_since"),
                reviewLatestAt,
                reviewGroup == null ? "" : str(reviewGroup, "updated_at"),
                reviewGroup == null ? "" : str(reviewGroup, "opened_at"),
                unit == null ? "" : str(unit, "created_at"),
                fallbackRaw == null ? "" : str(fallbackRaw, "updated_at"),
                initialUpdatedAt);
        String createdAt = firstNonEmpty(
                unit == null ? "" : str(unit, "created_at"),
                reviewGroup == null ? "" : str(reviewGroup, "opened_at"),
                fallbackRaw == null ? "" : str(fallbackRaw, "created_at"));
        return new ArticleMeta(round, outcome, editCount, updatedAt, createdAt);
    }
}
