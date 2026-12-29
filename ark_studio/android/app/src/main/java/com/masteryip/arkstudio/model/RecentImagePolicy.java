/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

/**
 * Pure policy rules for WeChat-style recent-image auto-preview bubbles across mobile and tablet
 * composers (T-1180). Zero Android imports so JVM tests cover both direct and store flavors.
 */
public final class RecentImagePolicy {
    public static final long RECENT_WINDOW_MS = 120_000L;
    public static final long AUTO_HIDE_MS = 12_000L;
    public static final long FUTURE_SKEW_TOLERANCE_MS = 60_000L;
    private static final long MILLIS_THRESHOLD = 1_000_000_000_000L;

    public static final class Candidate {
        public final String key;
        public final String uriString;
        public final long timestampMs;
        public final boolean fromClipboard;

        public Candidate(String key, String uriString, long timestampMs, boolean fromClipboard) {
            this.key = key == null ? "" : key.trim();
            this.uriString = uriString == null ? "" : uriString.trim();
            this.timestampMs = normalizeEpochMs(timestampMs);
            this.fromClipboard = fromClipboard;
        }
    }

    private RecentImagePolicy() {}

    /** Converts Unix seconds (e.g. MediaStore {@code DATE_ADDED}) to epoch milliseconds. */
    public static long normalizeEpochMs(long rawTimestamp) {
        if (rawTimestamp <= 0L) return 0L;
        return rawTimestamp < MILLIS_THRESHOLD ? rawTimestamp * 1000L : rawTimestamp;
    }

    /** Returns true when a timestamp falls within the recent window (tolerating minor clock skew). */
    public static boolean isFresh(long timestampMs, long nowMs, long windowMs) {
        long ts = normalizeEpochMs(timestampMs);
        if (ts <= 0L || nowMs <= 0L || windowMs <= 0L) return false;
        long age = nowMs - ts;
        return age <= windowMs && age >= -FUTURE_SKEW_TOLERANCE_MS;
    }

    /**
     * Picks the best eligible recent image from clipboard and MediaStore candidates.
     * Clipboard images without a reliable timestamp are treated as eligible when present;
     * MediaStore images must be inside {@code windowMs}.
     */
    public static Candidate pickNewest(
            Candidate clipboard, Candidate mediaStore, long nowMs, long windowMs) {
        Candidate validClip = null;
        if (clipboard != null && !clipboard.key.isEmpty() && !clipboard.uriString.isEmpty()) {
            if (clipboard.timestampMs <= 0L || isFresh(clipboard.timestampMs, nowMs, windowMs)) {
                validClip = clipboard;
            }
        }
        Candidate validMedia = null;
        if (mediaStore != null && !mediaStore.key.isEmpty() && !mediaStore.uriString.isEmpty()) {
            if (isFresh(mediaStore.timestampMs, nowMs, windowMs)) {
                validMedia = mediaStore;
            }
        }
        if (validClip == null) return validMedia;
        if (validMedia == null) return validClip;
        if (validClip.timestampMs > 0L && validMedia.timestampMs > 0L) {
            return validClip.timestampMs >= validMedia.timestampMs ? validClip : validMedia;
        }
        return validClip;
    }

    /** Shows the preview once per new image key while enabled and not already displayed. */
    public static boolean shouldShow(
            Candidate candidate, String dismissedKey, String visibleKey, boolean enabled) {
        if (!enabled || candidate == null || candidate.key.isEmpty() || candidate.uriString.isEmpty()) {
            return false;
        }
        if (candidate.key.equals(dismissedKey)) return false;
        if (candidate.key.equals(visibleKey)) return false;
        return true;
    }

    /** Keeps jump-to-bottom pill mutually exclusive with the floating image preview bubble. */
    public static boolean shouldSuppressJumpButton(boolean previewVisible) {
        return previewVisible;
    }
}
