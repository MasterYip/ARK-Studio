/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * Pure-Java policy for computing and synchronizing home-screen app icon unread badges
 * ("桌面应用图标角标") without Android framework dependencies (T-0360).
 *
 * <p>Prevents background widget refreshes or stale caches from overwriting the OEM launcher badge
 * to {@code 0} while real ARK alert notifications are still active in the status bar, and avoids
 * spurious {@code NotificationManager.cancel()} calls that can cause Huawei HarmonyOS / EMUI
 * launchers to reset {@code change_badge} counts.</p>
 */
public final class LauncherBadgePolicy {
    public static final int MAX_BADGE_COUNT = 999;

    private LauncherBadgePolicy() {}

    /** Minimal immutable projection of an active {@code StatusBarNotification}. */
    public static final class ActiveNotice {
        public final int id;
        public final String groupKey;
        public final boolean groupSummary;
        public final int number;

        public ActiveNotice(int id, String groupKey, boolean groupSummary, int number) {
            this.id = id;
            this.groupKey = groupKey == null ? "" : groupKey;
            this.groupSummary = groupSummary;
            this.number = Math.max(0, number);
        }
    }

    /** Clamps a raw badge count to {@code [0, 999]}. */
    public static int clamp(int raw) {
        if (raw <= 0) return 0;
        return Math.min(MAX_BADGE_COUNT, raw);
    }

    /**
     * Counts active non-synthetic ARK alert notifications currently visible in the status bar.
     *
     * <p>Excludes the synthetic silent badge carrier ({@code syntheticBadgeId}) so it never locks
     * the badge above zero, and excludes {@code FLAG_GROUP_SUMMARY} notifications whose group
     * already has active child notifications so grouped alerts are never double-counted.</p>
     */
    public static int countActiveAlerts(List<ActiveNotice> active, int syntheticBadgeId) {
        if (active == null || active.isEmpty()) return 0;
        int total = 0;
        Set<String> groupsWithChildren = new HashSet<>();
        for (ActiveNotice n : active) {
            if (n == null || n.id == syntheticBadgeId) continue;
            if (!n.groupSummary) {
                total += Math.max(1, n.number);
                if (!n.groupKey.isEmpty()) {
                    groupsWithChildren.add(n.groupKey);
                }
            }
        }
        for (ActiveNotice n : active) {
            if (n == null || n.id == syntheticBadgeId || !n.groupSummary) continue;
            if (n.groupKey.isEmpty() || !groupsWithChildren.contains(n.groupKey)) {
                total += Math.max(1, n.number);
            }
        }
        return clamp(total);
    }

    /**
     * Computes the effective launcher badge count by flooring {@code requestedCount} with the
     * number of active status-bar alert notifications ({@code activeAlertCount}).
     */
    public static int effectiveCount(int requestedCount, int activeAlertCount) {
        return clamp(Math.max(Math.max(0, requestedCount), Math.max(0, activeAlertCount)));
    }

    /**
     * Returns {@code true} only when the synthetic silent badge notification is currently present
     * in the status bar and should be cancelled (avoids redundant {@code cancel()} calls that
     * trigger HarmonyOS launcher badge resets).
     */
    public static boolean shouldCancelSyntheticBadge(
            int effectiveCount,
            boolean hasOtherActiveAlerts,
            boolean forceRepost,
            boolean syntheticBadgeActive) {
        if (!syntheticBadgeActive) return false;
        if (effectiveCount <= 0) return true;
        return hasOtherActiveAlerts && !forceRepost;
    }

    /**
     * Returns {@code true} when the synthetic silent badge notification should be posted to carry
     * the unread count for notification-driven launchers.
     */
    public static boolean shouldPostSyntheticBadge(
            int effectiveCount,
            boolean hasOtherActiveAlerts,
            boolean forceRepost) {
        if (effectiveCount <= 0) return false;
        return !hasOtherActiveAlerts || forceRepost;
    }
}
