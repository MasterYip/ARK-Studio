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
    public static final String KIND_QUESTION = "question";
    public static final String KIND_SESSION = "session";
    public static final String KIND_DELIVERY = "delivery";
    public static final String KIND_OTHER = "other";

    public static final String FILTER_ALL = "all";
    public static final String FILTER_RECOMMEND = FILTER_ALL;
    public static final String FILTER_FOLLOWING = "following";
    public static final String FILTER_HOT = "hot";
    public static final String FILTER_ACCEPTANCE = KIND_ACCEPTANCE;
    public static final String FILTER_APPROVAL = KIND_APPROVAL;
    public static final String FILTER_DECISION = KIND_DECISION;
    public static final String FILTER_QUESTION = KIND_QUESTION;
    public static final String FILTER_SESSION = KIND_SESSION;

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
    private static final Pattern EXPLICIT_ANCHOR_ID =
            Pattern.compile("\\s*\\{#[A-Za-z0-9_-]+\\}");
    private static final Pattern REVIEW_ANCHOR =
            Pattern.compile("\\b(?:unit:[A-Z]{1,6}-\\d+|media:\\d+(?:@[0-9:.-]+)?)");
    private static final Pattern STANDALONE_MEDIA_REF =
            Pattern.compile("(?<![A-Za-z0-9_])media:([0-9]{1,18})(@[0-9:.]+(?:-[0-9:.]+)?)?");
    private static final Pattern RAW_MEDIA_API_URL =
            Pattern.compile("/api/(?:agent/v1/)?media/(?:project/)?[0-9]{1,18}/raw(?:\\?[^\\s)\\]\"'<>]*)?");
    private static final Pattern UNIT_UID_PATTERN =
            Pattern.compile("^[A-Za-z]{1,8}-\\d{1,10}$");
    private static final Pattern PURE_DIGITS =
            Pattern.compile("^\\d+$");

    /** Explicit click destination category so cards never misroute to unrelated screens/units. */
    public enum TargetKind {
        UNIT,
        SESSION,
        REVIEW_GROUP,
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

        public ProjectOption(String id, String name, int itemCount, int unreadCount) {
            this(id, name, itemCount, unreadCount, 0);
        }

        public ProjectOption(String id, String name, int itemCount, int unreadCount, int runningAgents) {
            this.id = id == null ? "" : id;
            this.name = (name == null || name.isEmpty()) ? this.id : name;
            this.itemCount = Math.max(0, itemCount);
            this.unreadCount = Math.max(0, unreadCount);
            this.runningAgents = Math.max(0, runningAgents);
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
            this.targetKind = targetKind == null ? TargetKind.PREVIEW_ONLY : targetKind;
            this.unitUid = unitUid == null ? "" : unitUid.trim();
            this.sessionId = sessionId == null ? "" : sessionId.trim();
            this.reviewGroupId = reviewGroupId == null ? "" : reviewGroupId.trim();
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

        public boolean isUnit() {
            return targetKind == TargetKind.UNIT && !unitUid.isEmpty();
        }

        public boolean isDecision() {
            return KIND_DECISION.equals(kind);
        }

        public boolean isReviewable() {
            return KIND_ACCEPTANCE.equals(kind)
                    || KIND_APPROVAL.equals(kind)
                    || KIND_DECISION.equals(kind)
                    || KIND_QUESTION.equals(kind)
                    || KIND_DELIVERY.equals(kind);
        }

        public String stableKey() {
            return projectId + "\n" + targetKind.name() + "\n" + uid;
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
        String status = firstNonEmpty(str(item, "status"), "review".equals(g) ? "review" : "");
        boolean unread = item.optBoolean("new", false) || item.optBoolean("unread", false);

        // Strict target routing: never confuse numeric comment/message IDs or project IDs for unit UIDs
        TargetKind targetKind;
        String unitUid = "";
        String sessionId = "";
        String reviewGroupId = "";
        String displayUid;

        boolean looksLikeSession = "session".equals(g) || "session".equals(itemKind)
                || !str(item, "session_id").isEmpty() && str(item, "uid").isEmpty();
        boolean looksLikeReviewGroup = itemKind.contains("group")
                || ("review".equals(g) && item.optJSONArray("members") != null && extractUnitUid(item).isEmpty());

        if (looksLikeSession) {
            sessionId = firstNonEmpty(str(item, "session_id"), str(item, "run_id"), str(item, "id"));
            targetKind = sessionId.isEmpty() ? TargetKind.PREVIEW_ONLY : TargetKind.SESSION;
            displayUid = sessionId;
            kind = KIND_SESSION;
        } else if (looksLikeReviewGroup) {
            reviewGroupId = firstNonEmpty(str(item, "id"), str(item, "group_id"), str(item, "uid"));
            targetKind = reviewGroupId.isEmpty() ? TargetKind.PREVIEW_ONLY : TargetKind.REVIEW_GROUP;
            displayUid = reviewGroupId;
        } else {
            unitUid = extractUnitUid(item);
            if (!unitUid.isEmpty()) {
                targetKind = TargetKind.UNIT;
                displayUid = unitUid;
            } else {
                targetKind = TargetKind.PREVIEW_ONLY;
                displayUid = firstNonEmpty(str(item, "key"), str(item, "target"), str(item, "id"));
            }
        }

        String title = firstNonEmpty(str(item, "title"), str(item, "author_name"), displayUid);
        if (displayUid.isEmpty() && title.isEmpty()) return null;

        String reviewNote = firstNonEmpty(
                str(item, "review_note"),
                str(item, "note"),
                str(item, "reason"));
        String bodyText = firstNonEmpty(
                str(item, "body"),
                str(item, "review_focus"),
                str(item, "summary"),
                str(item, "excerpt_plain"),
                str(item, "excerpt"),
                str(item, "preview"),
                reviewNote);

        List<MediaRef> media = extractMedia(item, bodyText, reviewNote);

        String excerptSource = !reviewNote.isEmpty() && !bodyText.isEmpty() && !bodyText.contains(reviewNote)
                ? reviewNote + " " + bodyText
                : firstNonEmpty(reviewNote, bodyText);
        String excerpt = foldExcerpt(excerptSource, 220);

        String author = firstNonEmpty(
                str(item, "author_label"),
                str(item, "author_name"),
                str(item, "author"),
                str(item, "actor"),
                str(item, "agent"),
                str(item, "platform_label"),
                str(item, "platform"),
                str(item, "assignee"));
        String updatedAt = firstNonEmpty(
                str(item, "review_since"),
                str(item, "last_activity_at"),
                str(item, "updated_at"),
                str(item, "opened_at"),
                str(item, "created_at"),
                str(item, "at"));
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
                item.optInt("pending_count", 0),
                item.optJSONArray("members") == null ? 0 : item.optJSONArray("members").length());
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
                for (JSONObject m : card.members) {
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
                String reviewNote = str(item, "review_note");
                String bodyText = summary.toString();
                String excerpt = foldExcerpt(firstNonEmpty(reviewNote, bodyText), 220);
                TargetKind tk = uid.isEmpty() ? TargetKind.PREVIEW_ONLY : TargetKind.UNIT;
                out.add(new FeedItem(
                        uid, tk, uid, "", "",
                        pid, pname, card.title, reviewNote, bodyText, excerpt,
                        KIND_DELIVERY, "review", str(item, "type"), "review", unread, media,
                        firstNonEmpty(str(item, "author"), str(item, "actor")),
                        newest, comments, item.optInt("review_round", 0),
                        parseImportance(item),
                        item.optBoolean("blocked", false),
                        item.optBoolean("overdue", false),
                        card.members.size(),
                        str(item, "review_kind"),
                        item, stubProject));
            } else {
                String groupKey = "decision".equals(NeedsCards.kind(item)) ? "decision" : "review";
                FeedItem parsed = fromBoardItem(stubProject, item, groupKey);
                if (parsed != null) out.add(parsed);
            }
        }
        sortFeed(out);
        return out;
    }

    /** Extracts distinct project filter options from board JSON and parsed feed items. */
    public static List<ProjectOption> extractProjects(JSONObject boardJson, List<FeedItem> items) {
        Map<String, String> names = new LinkedHashMap<>();
        Map<String, Integer> counts = new HashMap<>();
        Map<String, Integer> unreads = new HashMap<>();
        Map<String, Integer> running = new HashMap<>();

        if (boardJson != null) {
            JSONArray projects = boardJson.optJSONArray("projects");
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
            }
        }
        if (items != null) {
            for (FeedItem it : items) {
                if (it == null || it.projectId.isEmpty()) continue;
                if (!names.containsKey(it.projectId)) names.put(it.projectId, it.projectName);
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
                    running.getOrDefault(id, 0)));
        }
        return out;
    }

    // ------------------------------------------------------ Classification

    static String classifyKind(String groupKey, JSONObject item) {
        String g = groupKey == null ? "" : groupKey.toLowerCase(Locale.ROOT);
        String itemKind = str(item, "kind").toLowerCase(Locale.ROOT);
        String reviewKind = str(item, "review_kind").toLowerCase(Locale.ROOT);
        String type = str(item, "type").toLowerCase(Locale.ROOT);

        if ("session".equals(g) || "session".equals(itemKind)) return KIND_SESSION;
        if ("decision".equals(g) || "decision".equals(itemKind) || "decision".equals(type)) return KIND_DECISION;
        if ("question".equals(g) || "reply".equals(g)
                || "question".equals(type) || "question".equals(itemKind)
                || itemKind.contains("question") || itemKind.contains("reply")) {
            return KIND_QUESTION;
        }
        if ("approval".equals(reviewKind) || "approval".equals(itemKind)) return KIND_APPROVAL;
        if (itemKind.contains("delivery") || itemKind.contains("review_group") || item.optJSONArray("members") != null) {
            return KIND_DELIVERY;
        }
        if ("review".equals(g) || "review".equals(itemKind) || "review".equals(str(item, "status"))) {
            return KIND_ACCEPTANCE;
        }
        if ("assigned".equals(g)) {
            if ("approval".equals(reviewKind)) return KIND_APPROVAL;
            return KIND_OTHER;
        }
        return KIND_OTHER;
    }

    static String normalizeKind(String kind) {
        if (kind == null) return KIND_OTHER;
        switch (kind.toLowerCase(Locale.ROOT)) {
            case KIND_ACCEPTANCE: return KIND_ACCEPTANCE;
            case KIND_APPROVAL: return KIND_APPROVAL;
            case KIND_DECISION: return KIND_DECISION;
            case KIND_QUESTION: return KIND_QUESTION;
            case KIND_SESSION: return KIND_SESSION;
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
            case KIND_QUESTION: return 3;
            case KIND_SESSION: return 2;
            default: return 1;
        }
    }

    // --------------------------------------------------- Excerpt & Markdown

    /**
     * Strips markdown headers, code fences, image tags, links, and formatting into crisp readable
     * prose for Zhihu 3-line folded cards, capped cleanly at {@code maxChars}.
     */
    public static String foldExcerpt(String text, int maxChars) {
        if (text == null || text.trim().isEmpty()) return "";
        if (maxChars <= 0) return "";
        String cleaned = stripMarkdownLines(text)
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

    static String stripMarkdownLines(String raw) {
        if (raw == null || raw.trim().isEmpty()) return "";
        String s = CODE_FENCE.matcher(raw).replaceAll(" ");
        s = MD_IMAGE.matcher(s).replaceAll("");
        s = MD_LINK.matcher(s).replaceAll("$1");
        s = EXPLICIT_ANCHOR_ID.matcher(s).replaceAll("");
        s = REVIEW_ANCHOR.matcher(s).replaceAll("");

        StringBuilder out = new StringBuilder();
        for (String rawLine : s.split("\\r?\\n")) {
            String line = rawLine.trim();
            if (line.isEmpty()) continue;
            if (line.matches("^[-*_]{3,}$") || line.matches("^\\|?[\\s:-]+\\|?[\\s|:-]*$")) continue;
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
            if (line.isEmpty()) continue;
            if (out.length() > 0) out.append('\n');
            out.append(line);
        }
        return out.toString();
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
        if (items == null || items.isEmpty()) return Collections.emptyList();
        boolean filterProjects = selectedProjectIds != null && !selectedProjectIds.isEmpty();
        String ch = (channel == null || channel.isEmpty()) ? FILTER_RECOMMEND : channel.toLowerCase(Locale.ROOT);
        String needle = searchQuery == null ? "" : searchQuery.trim().toLowerCase(Locale.ROOT);
        List<FeedItem> out = new ArrayList<>();
        for (FeedItem it : items) {
            if (it == null) continue;
            if (filterProjects && !selectedProjectIds.contains(it.projectId)) continue;
            if (FILTER_FOLLOWING.equals(ch)) {
                if (!filterProjects && !it.unread) continue;
            } else if (FILTER_HOT.equals(ch)) {
                if (!it.isReviewable()) continue;
            } else if (!matchesStatusPill(it, ch)) {
                continue;
            }
            if (!needle.isEmpty() && !matchesQuery(it, needle)) continue;
            out.add(it);
        }
        if (FILTER_HOT.equals(ch)) {
            sortForHotList(out, nowMs);
        } else if (FILTER_RECOMMEND.equals(ch)) {
            sortForRecommend(out, nowMs);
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

    /** Deterministic in-place sort for the Zhihu 「推荐」 tab using {@code nowMs}. */
    public static void sortForRecommend(List<FeedItem> items, long nowMs) {
        if (items == null || items.size() <= 1) return;
        items.sort((a, b) -> {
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

    public static boolean matchesQuery(FeedItem item, String lowerNeedle) {
        if (item == null || lowerNeedle == null || lowerNeedle.isEmpty()) return true;
        return containsLower(item.title, lowerNeedle)
                || containsLower(item.uid, lowerNeedle)
                || containsLower(item.unitUid, lowerNeedle)
                || containsLower(item.excerpt, lowerNeedle)
                || containsLower(item.reviewNote, lowerNeedle)
                || containsLower(item.bodyText, lowerNeedle)
                || containsLower(item.projectName, lowerNeedle)
                || containsLower(item.authorLabel, lowerNeedle);
    }

    private static boolean containsLower(String haystack, String lowerNeedle) {
        return haystack != null && !haystack.isEmpty()
                && haystack.toLowerCase(Locale.ROOT).contains(lowerNeedle);
    }

    public static boolean matchesStatusPill(FeedItem item, String pill) {
        if (item == null) return false;
        if (pill == null || pill.isEmpty() || FILTER_ALL.equals(pill)) return true;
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
            boolean timestampedAnchor = href.startsWith("media:") && href.contains("@");
            String resolved = normalizeMediaHref(href);
            if (resolved.isEmpty() || !seen.add(resolved)) continue;
            boolean isVideo = timestampedAnchor
                    || isVideoMedia("", "", "", resolved)
                    || isVideoMedia("", "", "", caption);
            out.add(new MediaRef(resolved, caption, isVideo));
        }

        // 2. Markdown links pointing directly to media URLs or video files: [caption](url)
        Matcher linkM = MD_LINK.matcher(markdown);
        while (linkM.find()) {
            String caption = linkM.group(1) == null ? "" : linkM.group(1).trim();
            String href = linkM.group(2) == null ? "" : linkM.group(2).trim();
            if (href.isEmpty()) continue;
            boolean timestampedAnchor = href.startsWith("media:") && href.contains("@");
            String resolved = normalizeMediaHref(href);
            if (resolved.isEmpty()) continue;
            boolean isVideo = timestampedAnchor || isVideoMedia("", "", "", resolved);
            boolean isImage = !isVideo && (isImageMedia("", "", "", resolved)
                    || href.matches("media:[0-9]{1,18}"));
            if (!isImage && !isVideo) continue;
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, caption, isVideo));
        }

        // 3. Standalone media:<id> or media:<id>@0:08-0:12 anchors in prose
        Matcher refM = STANDALONE_MEDIA_REF.matcher(markdown);
        while (refM.find()) {
            String id = refM.group(1);
            boolean hasRange = refM.group(2) != null && !refM.group(2).isEmpty();
            String resolved = "/api/media/" + id + "/raw";
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, "media:" + id, hasRange));
        }

        // 4. Bare /api/media/{id}/raw or /api/media/project/{id}/raw references
        Matcher rawM = RAW_MEDIA_API_URL.matcher(markdown);
        while (rawM.find()) {
            String resolved = rawM.group();
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, "", isVideoMedia("", "", "", resolved)));
        }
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
}
