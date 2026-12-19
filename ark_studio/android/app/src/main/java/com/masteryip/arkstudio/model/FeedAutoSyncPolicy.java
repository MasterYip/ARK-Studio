/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Pure policy for Home feed background auto-sync (T-0573, T-0757):
 * detects newly arrived items and resubmitted review groups (same stableKey with bumped round or
 * newer timestamp), auto-applies updates only when resting at scroll top, and preserves scroll
 * continuity mid-feed behind the non-intrusive refresh pill (including after returning from detail).
 */
public final class FeedAutoSyncPolicy {
    public static final long RESUME_MIN_RELOAD_MS = 4_000L;

    private FeedAutoSyncPolicy() {}

    public static final class Decision {
        public final int newOrUpdatedCount;
        public final boolean autoApply;
        public final boolean showNewItemsBanner;
        public final boolean showListUpdatedBanner;

        public Decision(int newOrUpdatedCount, boolean autoApply,
                        boolean showNewItemsBanner, boolean showListUpdatedBanner) {
            this.newOrUpdatedCount = newOrUpdatedCount;
            this.autoApply = autoApply;
            this.showNewItemsBanner = showNewItemsBanner;
            this.showListUpdatedBanner = showListUpdatedBanner;
        }
    }

    /** Compact revision fingerprint capturing round, timestamp, unread state, status, and kind. */
    public static String itemFingerprint(SimpleFeedModel.FeedItem item) {
        if (item == null) return "";
        return item.round + "|" + item.updatedAt + "|" + (item.unread ? "1" : "0")
                + "|" + item.status + "|" + item.kind;
    }

    /** Captures stableKey -> fingerprint for every rendered visible feed item. */
    public static Map<String, String> snapshotFingerprints(List<SimpleFeedModel.FeedItem> items) {
        Map<String, String> out = new HashMap<>();
        if (items == null) return out;
        for (SimpleFeedModel.FeedItem it : items) {
            if (it != null) out.put(it.stableKey(), itemFingerprint(it));
        }
        return out;
    }

    /**
     * Evaluates a freshly fetched visible list against currently rendered fingerprints and
     * scroll/resume context.
     */
    public static Decision evaluate(
            Map<String, String> knownFingerprints,
            List<SimpleFeedModel.FeedItem> currentVisible,
            List<SimpleFeedModel.FeedItem> freshVisible,
            int handledCount,
            int scrollY,
            int topThresholdPx,
            boolean fromResume,
            boolean searching) {
        int newOrUpdated = 0;
        if (freshVisible != null) {
            for (SimpleFeedModel.FeedItem it : freshVisible) {
                if (it == null) continue;
                String prev = knownFingerprints == null ? null : knownFingerprints.get(it.stableKey());
                if (prev == null || hasNewerRevision(prev, it)) {
                    newOrUpdated++;
                }
            }
        }
        boolean topChanged = false;
        int curSize = currentVisible == null ? 0 : currentVisible.size();
        int freshSize = freshVisible == null ? 0 : freshVisible.size();
        int checkN = Math.min(3, Math.min(curSize, freshSize));
        for (int i = 0; i < checkN; i++) {
            if (!freshVisible.get(i).stableKey().equals(currentVisible.get(i).stableKey())) {
                topChanged = true;
                break;
            }
        }
        if (curSize == 0 && freshSize > 0) {
            topChanged = true;
        }
        boolean hasChanges = newOrUpdated > 0 || handledCount > 0 || topChanged;
        boolean atTop = scrollY <= Math.max(0, topThresholdPx);
        boolean autoApply = !searching && hasChanges && atTop;
        boolean showNewBanner = !searching && !autoApply && newOrUpdated > 0;
        boolean showListBanner = !searching && !autoApply && newOrUpdated == 0 && (handledCount > 0 || topChanged);
        return new Decision(newOrUpdated, autoApply, showNewBanner, showListBanner);
    }

    /** Computes how many feed items a scroll-preserving repaint must render to avoid height clamp. */
    public static int preserveRenderTarget(int prevRendered, int initialBatch, int softCap, boolean preserveScroll) {
        int base = Math.max(1, initialBatch);
        if (!preserveScroll || prevRendered <= base) return base;
        return Math.min(prevRendered, Math.max(base, softCap));
    }

    /**
     * Returns true when returning to Home should trigger a background refresh immediately
     * (either because another tab saved a newer board, a pending sync exists, or at least
     * {@code minIntervalMs} elapsed since Home last loaded).
     */
    public static boolean shouldReloadOnHomeShow(
            long nowElapsedMs,
            long lastLoadedAtMs,
            long minIntervalMs,
            boolean hasNewerCachedBoard,
            boolean hasPendingSync) {
        if (lastLoadedAtMs <= 0L || hasNewerCachedBoard || hasPendingSync) return true;
        return (nowElapsedMs - lastLoadedAtMs) >= Math.max(0L, minIntervalMs);
    }

    private static boolean hasNewerRevision(String prevFingerprint, SimpleFeedModel.FeedItem next) {
        if (prevFingerprint == null || prevFingerprint.isEmpty()) return true;
        int firstBar = prevFingerprint.indexOf('|');
        if (firstBar < 0) return false;
        int secondBar = prevFingerprint.indexOf('|', firstBar + 1);
        if (secondBar < 0) return false;
        int prevRound = 0;
        try {
            prevRound = Integer.parseInt(prevFingerprint.substring(0, firstBar));
        } catch (NumberFormatException ignored) {}
        if (next.round > prevRound) return true;
        String prevUpdated = prevFingerprint.substring(firstBar + 1, secondBar);
        if (!next.updatedAt.isEmpty() && !prevUpdated.isEmpty() && next.updatedAt.compareTo(prevUpdated) > 0) {
            return true;
        }
        return false;
    }
}
