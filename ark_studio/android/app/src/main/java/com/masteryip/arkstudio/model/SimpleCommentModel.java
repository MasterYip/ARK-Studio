package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Pure-Java Zhihu-style threaded comment & folding model for Simple Mode (T-0273 R4).
 *
 * <ul>
 *   <li>Groups nested {@code reply_to} replies (including reply-to-reply) under their root thread
 *       using {@link CommentThreads#threadComments(JSONArray)}.</li>
 *   <li>Resolves direct reply target authors ({@code AuthorA 回复 AuthorB}) when replying to a
 *       nested reply.</li>
 *   <li>Separates active (unresolved) comment threads from resolved threads so resolved items fold
 *       cleanly behind a collapsible bar.</li>
 *   <li>Folds nested replies past {@link #INLINE_REPLY_LIMIT} (2) and long comment bodies past
 *       {@link #LONG_COMMENT_CHARS} (180) chars or {@link #LONG_COMMENT_LINES} (4) lines.</li>
 * </ul>
 */
public final class SimpleCommentModel {
    public static final int INLINE_REPLY_LIMIT = 2;
    /** Only resolved comment threads with at least this many replies fold their replies by default. */
    public static final int RESOLVED_COLLAPSE_REPLY_THRESHOLD = 4;
    public static final int LONG_COMMENT_CHARS = 500;
    public static final int LONG_COMMENT_LINES = 10;

    /** Zhihu comment sort toggle: Default (active/most-replied/newest) vs Latest (reverse chronological). */
    public enum SortMode {
        DEFAULT,
        LATEST
    }

    private SimpleCommentModel() {}

    public static final class CommentNode {
        public final long id;
        public final long replyToId;
        public final String replyToAuthor;
        public final String authorName;
        public final String rawAuthor;
        public final boolean isAgent;
        public final boolean resolved;
        public final String kind;
        public final String body;
        public final String createdAt;
        public final boolean isLong;
        public final List<SimpleFeedModel.MediaRef> media;
        public final JSONObject raw;

        public CommentNode(
                long id,
                long replyToId,
                String replyToAuthor,
                String authorName,
                boolean isAgent,
                boolean resolved,
                String kind,
                String body,
                String createdAt,
                boolean isLong,
                JSONObject raw) {
            this(id, replyToId, replyToAuthor, authorName, isAgent, resolved,
                    kind, body, createdAt, isLong, Collections.emptyList(), raw);
        }

        public CommentNode(
                long id,
                long replyToId,
                String replyToAuthor,
                String authorName,
                boolean isAgent,
                boolean resolved,
                String kind,
                String body,
                String createdAt,
                boolean isLong,
                List<SimpleFeedModel.MediaRef> media,
                JSONObject raw) {
            this.id = id;
            this.replyToId = replyToId;
            this.replyToAuthor = replyToAuthor == null ? "" : replyToAuthor;
            this.authorName = authorName == null ? "" : authorName;
            this.rawAuthor = raw == null ? "" : cleanStr(raw, "author");
            this.isAgent = isAgent;
            this.resolved = resolved;
            this.kind = kind == null ? "" : kind;
            this.body = body == null ? "" : body;
            this.createdAt = createdAt == null ? "" : createdAt;
            this.isLong = isLong;
            this.media = media == null || media.isEmpty()
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(media));
            this.raw = raw;
        }

        public boolean hasMedia() {
            return !media.isEmpty();
        }
    }

    public static final class CommentThread {
        public final CommentNode root;
        public final List<CommentNode> replies;

        public CommentThread(CommentNode root, List<CommentNode> replies) {
            this.root = root;
            this.replies = Collections.unmodifiableList(new ArrayList<>(replies));
        }

        public boolean isResolvedThread() {
            return root.resolved;
        }

        /**
         * Active (unresolved) threads and resolved threads with few replies stay expanded by default;
         * only resolved threads with many replies ({@code >= RESOLVED_COLLAPSE_REPLY_THRESHOLD}) fold.
         */
        public boolean shouldCollapseRepliesByDefault() {
            return isResolvedThread() && replies.size() >= RESOLVED_COLLAPSE_REPLY_THRESHOLD;
        }

        public int hiddenReplyCount() {
            return shouldCollapseRepliesByDefault() ? replies.size() : 0;
        }

        public List<CommentNode> visibleReplies(boolean expanded) {
            if (expanded || !shouldCollapseRepliesByDefault()) return replies;
            return Collections.emptyList();
        }
    }

    public static final class GroupedComments {
        public final List<CommentThread> activeThreads;
        public final List<CommentThread> resolvedThreads;
        public final int totalCount;

        public GroupedComments(
                List<CommentThread> activeThreads,
                List<CommentThread> resolvedThreads,
                int totalCount) {
            this.activeThreads = Collections.unmodifiableList(activeThreads);
            this.resolvedThreads = Collections.unmodifiableList(resolvedThreads);
            this.totalCount = Math.max(0, totalCount);
        }

        public boolean isEmpty() {
            return activeThreads.isEmpty() && resolvedThreads.isEmpty();
        }
    }

    /** Groups raw unit comments into active vs resolved Zhihu threads using {@link SortMode#DEFAULT}. */
    public static GroupedComments group(JSONArray rawComments) {
        return group(rawComments, SortMode.DEFAULT);
    }

    /**
     * Groups raw unit comments into active vs resolved Zhihu threads with nested reply targets,
     * sorted by {@link SortMode#DEFAULT} (most replies + newest first) or {@link SortMode#LATEST}
     * (strictly reverse chronological).
     */
    public static GroupedComments group(JSONArray rawComments, SortMode sortMode) {
        if (rawComments == null || rawComments.length() == 0) {
            return new GroupedComments(Collections.emptyList(), Collections.emptyList(), 0);
        }
        SortMode mode = sortMode == null ? SortMode.DEFAULT : sortMode;

        Map<Long, String> authorById = new HashMap<>();
        int total = 0;
        for (int i = 0; i < rawComments.length(); i++) {
            JSONObject c = rawComments.optJSONObject(i);
            if (c == null) continue;
            total++;
            long id = c.optLong("id", -1);
            if (id > 0) authorById.put(id, CommentThreads.authorName(c));
        }

        List<CommentThreads.Thread> rawThreads = CommentThreads.threadComments(rawComments);
        List<CommentThread> active = new ArrayList<>();
        List<CommentThread> resolved = new ArrayList<>();

        for (CommentThreads.Thread t : rawThreads) {
            long rootId = t.comment.optLong("id", -1);
            CommentNode rootNode = toNode(t.comment, -1, authorById);
            List<CommentNode> replyNodes = new ArrayList<>(t.replies.size());
            for (JSONObject r : t.replies) {
                replyNodes.add(toNode(r, rootId, authorById));
            }
            CommentThread thread = new CommentThread(rootNode, replyNodes);
            if (thread.isResolvedThread()) resolved.add(thread);
            else active.add(thread);
        }

        sortThreads(active, mode);
        sortThreads(resolved, SortMode.LATEST);
        return new GroupedComments(active, resolved, total);
    }

    private static void sortThreads(List<CommentThread> threads, SortMode mode) {
        if (threads.size() <= 1) return;
        if (mode == SortMode.LATEST) {
            threads.sort((a, b) -> {
                int cmpTs = Long.compare(
                        SimpleFeedModel.parseTimestampMs(b.root.createdAt),
                        SimpleFeedModel.parseTimestampMs(a.root.createdAt));
                if (cmpTs != 0) return cmpTs;
                int cmpStr = b.root.createdAt.compareTo(a.root.createdAt);
                if (cmpStr != 0) return cmpStr;
                return Long.compare(b.root.id, a.root.id);
            });
        } else {
            threads.sort((a, b) -> {
                int cmpReplies = Integer.compare(b.replies.size(), a.replies.size());
                if (cmpReplies != 0) return cmpReplies;
                int cmpLatest = Long.compare(latestThreadActivityMs(b), latestThreadActivityMs(a));
                if (cmpLatest != 0) return cmpLatest;
                int cmpStr = b.root.createdAt.compareTo(a.root.createdAt);
                if (cmpStr != 0) return cmpStr;
                return Long.compare(b.root.id, a.root.id);
            });
        }
    }

    private static long latestThreadActivityMs(CommentThread thread) {
        long best = SimpleFeedModel.parseTimestampMs(thread.root.createdAt);
        for (CommentNode r : thread.replies) {
            long ts = SimpleFeedModel.parseTimestampMs(r.createdAt);
            if (ts > best) best = ts;
        }
        return best;
    }

    /** Finds the root thread ID owning {@code commentId} (or {@code commentId} if not found). */
    public static long findRootThreadId(GroupedComments grouped, long commentId) {
        if (grouped == null || commentId <= 0) return commentId;
        for (CommentThread t : grouped.activeThreads) {
            if (matchesThread(t, commentId)) return t.root.id;
        }
        for (CommentThread t : grouped.resolvedThreads) {
            if (matchesThread(t, commentId)) return t.root.id;
        }
        return commentId;
    }

    private static boolean matchesThread(CommentThread thread, long commentId) {
        if (thread.root.id == commentId) return true;
        for (CommentNode r : thread.replies) {
            if (r.id == commentId) return true;
        }
        return false;
    }

    /**
     * Extracts all image & video references from a comment JSON object (its {@code media},
     * {@code attachments}, {@code images}, etc. arrays AND inline Markdown {@code ![...](media:...)}
     * / {@code /api/media/...} references inside {@code body}).
     */
    public static List<SimpleFeedModel.MediaRef> extractCommentMedia(JSONObject commentJson) {
        if (commentJson == null) return Collections.emptyList();
        return extractCommentMedia(commentJson, cleanStr(commentJson, "body"));
    }

    /** Extracts media from optional comment JSON arrays and comment body text, deduplicated by URL. */
    public static List<SimpleFeedModel.MediaRef> extractCommentMedia(JSONObject commentJson, String body) {
        return SimpleFeedModel.extractMedia(commentJson, body);
    }

    private static CommentNode toNode(JSONObject c, long rootId, Map<Long, String> authorById) {
        long id = c.optLong("id", -1);
        long replyTo = c.isNull("reply_to") ? -1 : c.optLong("reply_to", -1);
        String replyToAuthor = "";
        // Show "A 回复 B" when replying directly to another nested reply (not just the root thread)
        if (replyTo > 0 && replyTo != rootId && authorById.containsKey(replyTo)) {
            replyToAuthor = authorById.get(replyTo);
        }
        String authorName = CommentThreads.authorName(c);
        boolean isAgent = "agent".equals(CommentThreads.authorKind(c));
        boolean resolved = CommentThreads.isResolved(c);
        String kind = cleanStr(c, "kind");
        String body = cleanStr(c, "body");
        String createdAt = cleanStr(c, "created_at");
        List<SimpleFeedModel.MediaRef> media = extractCommentMedia(c, body);
        return new CommentNode(
                id, replyTo, replyToAuthor, authorName, isAgent, resolved,
                kind, body, createdAt, isLongBody(body), media, c);
    }

    /** Long-comment threshold: exceeds 500 chars or 10 lines. */
    public static boolean isLongBody(String body) {
        if (body == null || body.trim().isEmpty()) return false;
        String trimmed = body.trim();
        if (trimmed.length() > LONG_COMMENT_CHARS) return true;
        int lines = 1;
        for (int i = 0; i < trimmed.length(); i++) {
            if (trimmed.charAt(i) == '\n' && ++lines > LONG_COMMENT_LINES) return true;
        }
        return false;
    }

    /** Builds a JSON body for posting either a root comment or a threaded reply. */
    public static JSONObject buildReplyPayload(long replyToId, String text) {
        String trimmed = text == null ? "" : text.trim();
        if (trimmed.isEmpty()) return null;
        if (replyToId > 0) {
            return CommentThreads.replyPayload(replyToId, trimmed);
        }
        try {
            return new JSONObject().put("body", trimmed).put("kind", "comment");
        } catch (JSONException ignored) {
            return null;
        }
    }

    private static String cleanStr(JSONObject o, String key) {
        if (o == null || o.isNull(key)) return "";
        String v = o.optString(key, "");
        return "null".equals(v) ? "" : v;
    }
}
