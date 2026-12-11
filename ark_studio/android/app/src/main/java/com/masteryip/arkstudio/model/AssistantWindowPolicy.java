/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.regex.Pattern;

/**
 * Pure-Java windowing, post-first-frame entry, incremental reconciliation, and on-demand rich
 * diagram/math detection policy for Android ARK Assistant (T-0575).
 *
 * <p>Kept strictly free of Android framework dependencies so every cold/warm entry state,
 * pagination window, incremental tail/prepend diff, and rich-content guard is deterministically
 * unit-tested on the JVM.
 */
public final class AssistantWindowPolicy {
    /** Lightweight initial {@code GET /api/chat?limit=} window for fast first-screen load. */
    public static final int INITIAL_FETCH_LIMIT = 30;
    /** Expanded {@code GET /api/chat?limit=} window fetched on demand when scrolling older history. */
    public static final int EXPANDED_FETCH_LIMIT = 100;
    /** Initial number of trailing messages mounted natively on entry (aligned with Web T-0377). */
    public static final int INITIAL_VISIBLE_MESSAGES = 12;
    /** Number of older messages incrementally prepended per tap or pull-down step. */
    public static final int OLDER_MESSAGES_PAGE = 15;
    /** Max trailing items replaced in place (e.g., optimistic user -> persisted user) before rebuilding. */
    public static final int TAIL_PATCH_MAX_ITEMS = 2;

    private static final Pattern RICH_FENCE_RE = Pattern.compile(
            "(?im)^\\s*(?:>\\s*)*(?:```+|~~~+)\\s*(?:mermaid|mmd|math|latex|katex)(?:\\s|$)");
    private static final Pattern DISPLAY_MATH_RE = Pattern.compile(
            "(?s)\\$\\$\\s*\\S.*?\\$\\$|\\\\\\[\\s*\\S.*?\\\\\\]");

    private AssistantWindowPolicy() {}

    /** Action taken right after frame 1 (loading spinner) has committed on screen. */
    public enum EntryAction {
        /** Cold start with no in-flight load: keep loading spinner and request lightweight history. */
        FETCH_INITIAL,
        /** Cold start while a load is already in flight: keep loading spinner until it completes. */
        WAIT_LOADING,
        /** Warm cache or active stream available: paint the trailing native window immediately. */
        PAINT_CACHED
    }

    /** Action taken when the user requests older messages via top pill or pull-down gesture. */
    public enum OlderAction {
        NONE,
        PREPEND_LOCAL,
        FETCH_MORE_REMOTE
    }

    /** Incremental DOM/View reconciliation strategy for {@code messagesBox}. */
    public enum ReconcileKind {
        NOOP,
        APPEND_TAIL,
        PATCH_TAIL,
        SHIFT_AND_TAIL,
        FULL_REBUILD
    }

    /** Inclusive-start, exclusive-end message index range. */
    public static final class Range {
        public final int start;
        public final int end;

        public Range(int start, int end) {
            int s = Math.max(0, start);
            int e = Math.max(s, end);
            this.start = s;
            this.end = e;
        }

        public int count() {
            return end - start;
        }

        public boolean isEmpty() {
            return end <= start;
        }
    }

    /** Result of reconciling previously rendered message fingerprints against the latest array. */
    public static final class ReconcilePlan {
        public final ReconcileKind kind;
        public final int newRenderedStart;
        public final int keepPrefixCount;
        public final int removeTailCount;
        public final int appendStartIndex;
        public final int appendEndIndex;

        public ReconcilePlan(
                ReconcileKind kind,
                int newRenderedStart,
                int keepPrefixCount,
                int removeTailCount,
                int appendStartIndex,
                int appendEndIndex) {
            this.kind = kind;
            this.newRenderedStart = newRenderedStart;
            this.keepPrefixCount = keepPrefixCount;
            this.removeTailCount = removeTailCount;
            this.appendStartIndex = appendStartIndex;
            this.appendEndIndex = appendEndIndex;
        }

        public static ReconcilePlan fullRebuild() {
            return new ReconcilePlan(ReconcileKind.FULL_REBUILD, 0, 0, 0, 0, 0);
        }
    }

    /**
     * Resolves what {@code AssistantActivity} should do immediately after Frame 1 (loading state)
     * is submitted to the display.
     */
    public static EntryAction resolvePostFrameEntry(
            boolean loaded, boolean loading, boolean busy, int cachedMessages) {
        if (loaded || busy || cachedMessages > 0) {
            return EntryAction.PAINT_CACHED;
        }
        return loading ? EntryAction.WAIT_LOADING : EntryAction.FETCH_INITIAL;
    }

    /** Whether a background silent sync should fire after painting a cached warm state. */
    public static boolean shouldSilentRefreshOnEnter(boolean loaded, boolean loading, boolean busy) {
        return loaded && !loading && !busy;
    }

    /** Whether {@code onResume()} should pull the latest server history (including retry after load failure). */
    public static boolean shouldRefreshOnResume(boolean loading, boolean busy) {
        return !loading && !busy;
    }

    /** Resolves {@code /api/chat?limit=} preserving expanded 100-item scope once requested. */
    public static int resolveFetchLimit(int previousFetchedLimit, boolean expandedRequested) {
        if (expandedRequested || previousFetchedLimit >= EXPANDED_FETCH_LIMIT) {
            return EXPANDED_FETCH_LIMIT;
        }
        return INITIAL_FETCH_LIMIT;
    }

    /**
     * True when the server returned a full lightweight page ({@code returnedCount >= requestedLimit}
     * while {@code requestedLimit < EXPANDED_FETCH_LIMIT}), indicating older history may exist.
     */
    public static boolean serverMayHaveMore(int returnedCount, int requestedLimit) {
        return requestedLimit > 0
                && requestedLimit < EXPANDED_FETCH_LIMIT
                && returnedCount >= requestedLimit;
    }

    /** Computes the inclusive start index of the trailing visible window. */
    public static int windowStart(int totalMessages, int visibleLimit) {
        if (totalMessages <= 0) return 0;
        int safeLimit = Math.max(0, visibleLimit);
        return Math.max(0, totalMessages - safeLimit);
    }

    /** True if either local hidden messages or potential remote older history remain above top. */
    public static boolean hasOlderAvailable(int renderedStart, boolean serverMayHaveMore) {
        return renderedStart > 0 || serverMayHaveMore;
    }

    /** Decides whether loading older messages can prepend locally or needs a remote {@code limit=100} fetch. */
    public static OlderAction resolveOlderAction(
            int renderedStart, boolean serverMayHaveMore, boolean busy, boolean loading) {
        if (renderedStart > 0) return OlderAction.PREPEND_LOCAL;
        if (serverMayHaveMore && !busy && !loading) return OlderAction.FETCH_MORE_REMOTE;
        return OlderAction.NONE;
    }

    /** Computes the newly revealed index slice {@code [nextStart, currentRenderedStart)} to prepend. */
    public static Range prependRange(int currentRenderedStart, int pageSize) {
        if (currentRenderedStart <= 0) return new Range(0, 0);
        int step = pageSize > 0 ? pageSize : OLDER_MESSAGES_PAGE;
        int nextStart = Math.max(0, currentRenderedStart - step);
        return new Range(nextStart, currentRenderedStart);
    }

    /**
     * Lightweight, single-pass detector for genuine Mermaid diagrams or display math blocks
     * ({@code $$...$$}, {@code \[...\]}, or {@code mermaid}/{@code math}/{@code latex}/{@code katex}
     * fences). Intentionally ignores shell/currency {@code $} tokens and raw HTML tags so ordinary
     * assistant replies stay 100% native with zero WebView creation overhead.
     */
    public static boolean hasRichDiagramOrDisplayMath(String markdown) {
        if (markdown == null || markdown.isEmpty()) return false;
        boolean hasFenceToken = markdown.contains("```") || markdown.contains("~~~");
        if (hasFenceToken && RICH_FENCE_RE.matcher(markdown).find()) {
            return true;
        }
        boolean hasMathToken = markdown.contains("$$") || markdown.contains("\\[");
        if (!hasMathToken) return false;
        String outsideCode = hasFenceToken ? stripFencedCodeBlocks(markdown) : markdown;
        return DISPLAY_MATH_RE.matcher(outsideCode).find();
    }

    private static String stripFencedCodeBlocks(String source) {
        StringBuilder out = new StringBuilder(source.length());
        int len = source.length();
        int i = 0;
        char fenceChar = 0;
        int fenceLen = 0;
        while (i < len) {
            int lineEnd = source.indexOf('\n', i);
            int nextIdx = lineEnd >= 0 ? lineEnd + 1 : len;
            int contentEnd = lineEnd >= 0 ? lineEnd : len;
            if (contentEnd > i && source.charAt(contentEnd - 1) == '\r') contentEnd--;

            int p = i;
            while (p < contentEnd && (source.charAt(p) == ' ' || source.charAt(p) == '\t')) p++;
            if (fenceChar == 0) {
                if (p + 2 < contentEnd && (source.charAt(p) == '`' || source.charAt(p) == '~')) {
                    char ch = source.charAt(p);
                    int run = 0;
                    while (p + run < contentEnd && source.charAt(p + run) == ch) run++;
                    if (run >= 3) {
                        fenceChar = ch;
                        fenceLen = run;
                        i = nextIdx;
                        continue;
                    }
                }
                out.append(source, i, contentEnd);
                if (lineEnd >= 0) out.append('\n');
            } else {
                if (p < contentEnd && source.charAt(p) == fenceChar) {
                    int run = 0;
                    while (p + run < contentEnd && source.charAt(p + run) == fenceChar) run++;
                    int tail = p + run;
                    while (tail < contentEnd && (source.charAt(tail) == ' ' || source.charAt(tail) == '\t')) tail++;
                    if (run >= fenceLen && tail == contentEnd) {
                        fenceChar = 0;
                        fenceLen = 0;
                    }
                }
            }
            i = nextIdx;
        }
        return out.toString();
    }

    /** Computes a fast deterministic structural fingerprint for one persisted or optimistic message. */
    public static String messageFingerprint(JSONObject item) {
        if (item == null) return "null";
        String role = item.optString("role", "");
        String rawId = item.isNull("id") ? "" : item.optString("id", "").trim();
        String at = item.optString("at", "");
        String content = item.optString("content", "");
        JSONObject meta = item.optJSONObject("meta");
        JSONArray tools = item.optJSONArray("tools");

        StringBuilder sb = new StringBuilder(96);
        sb.append(role).append('|').append(rawId).append('|').append(at)
                .append('|').append(content.length()).append(':').append(content.hashCode());
        if (meta != null) {
            String reasoning = meta.optString("reasoning", "");
            String err = meta.optString("error", "");
            String harness = meta.optString("harness", "");
            sb.append("|m:")
                    .append(meta.optBoolean("steer", false) ? '1' : '0')
                    .append(meta.optBoolean("interrupted", false) ? '1' : '0')
                    .append(':').append(reasoning.length()).append(':').append(reasoning.hashCode())
                    .append(':').append(err.length()).append(':').append(err.hashCode())
                    .append(':').append(harness);
            JSONArray atts = meta.optJSONArray("attachments");
            if (atts != null && atts.length() > 0) {
                sb.append("|a:").append(atts.length());
                for (int i = 0; i < atts.length(); i++) {
                    JSONObject a = atts.optJSONObject(i);
                    if (a != null) {
                        sb.append(',').append(a.optString("name", ""))
                                .append('=').append(a.optString("raw_url", ""));
                    }
                }
            }
        }
        if (tools != null && tools.length() > 0) {
            sb.append("|t:").append(tools.length());
            for (int i = 0; i < tools.length(); i++) {
                JSONObject t = tools.optJSONObject(i);
                if (t != null) {
                    sb.append(',').append(t.optString("id", ""))
                            .append(':').append(t.optString("name", ""))
                            .append(':').append(t.optString("state", ""))
                            .append(':').append(t.optBoolean("ok", true) ? '1' : '0');
                }
            }
        }
        return sb.toString();
    }

    /** Computes fingerprints for every message in {@code messages}. */
    public static List<String> fingerprintsOf(JSONArray messages) {
        if (messages == null || messages.length() == 0) return new ArrayList<>(0);
        int n = messages.length();
        List<String> out = new ArrayList<>(n);
        for (int i = 0; i < n; i++) {
            out.add(messageFingerprint(messages.optJSONObject(i)));
        }
        return out;
    }

    /**
     * Reconciles previously mounted message fingerprints {@code prevKeys} (starting at {@code prevStart})
     * against the complete latest {@code nextAllKeys} list to avoid full-tree destruction whenever
     * only the tail grew/patched or older history shifted the window.
     */
    public static ReconcilePlan reconcile(
            List<String> prevKeys, int prevStart, List<String> nextAllKeys) {
        if (prevKeys == null || prevKeys.isEmpty()
                || nextAllKeys == null || nextAllKeys.isEmpty()
                || prevStart < 0) {
            return ReconcilePlan.fullRebuild();
        }
        int m = prevKeys.size();
        int n = nextAllKeys.size();

        // 1. Direct alignment at prevStart (most common: send, steer, stream finish, no-op sync).
        if (prevStart < n) {
            int matched = prefixMatchLength(prevKeys, nextAllKeys, prevStart);
            if (matched == m) {
                if (prevStart + m == n) {
                    return new ReconcilePlan(ReconcileKind.NOOP, prevStart, m, 0, n, n);
                }
                if (prevStart + m < n) {
                    return new ReconcilePlan(ReconcileKind.APPEND_TAIL, prevStart, m, 0, prevStart + m, n);
                }
            } else if (matched > 0 && (m - matched) <= TAIL_PATCH_MAX_ITEMS && prevStart + matched <= n) {
                return new ReconcilePlan(
                        ReconcileKind.PATCH_TAIL, prevStart, matched, m - matched, prevStart + matched, n);
            }
        }

        // 2. Shifted alignment (older history loaded via limit=30->100, or sliding window moved).
        int maxCand = Math.min(n - 1, n - Math.max(1, m - TAIL_PATCH_MAX_ITEMS));
        for (int cand = maxCand; cand >= 0; cand--) {
            if (cand == prevStart) continue;
            int matched = prefixMatchLength(prevKeys, nextAllKeys, cand);
            boolean exactShift = (matched == m && cand + m <= n);
            boolean tailPatchedShift = (m >= 2 && matched >= m - 1 && cand + matched <= n);
            if (exactShift || tailPatchedShift) {
                return new ReconcilePlan(
                        ReconcileKind.SHIFT_AND_TAIL,
                        cand,
                        matched,
                        m - matched,
                        cand + matched,
                        n);
            }
        }

        return ReconcilePlan.fullRebuild();
    }

    private static int prefixMatchLength(List<String> prevKeys, List<String> nextAllKeys, int offset) {
        int m = prevKeys.size();
        int avail = nextAllKeys.size() - offset;
        int limit = Math.min(m, avail);
        int matched = 0;
        while (matched < limit && prevKeys.get(matched).equals(nextAllKeys.get(offset + matched))) {
            matched++;
        }
        return matched;
    }
}
