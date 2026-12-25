/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

/** Width, ratio, and visibility rules for the tablet master-detail two-pane layout (T-0835 / T-0852). */
public final class TabletSplit {
    public static final int MIN_DP = 720;
    public static final float DEFAULT_RATIO = 0.5f;
    public static final float MIN_RATIO = 0.30f;
    public static final float MAX_RATIO = 0.70f;
    public static final int MIN_PANE_DP = 280;

    private TabletSplit() {}

    public static boolean isSplit(int windowDp) {
        return windowDp >= MIN_DP;
    }

    /** Only split when the window supports two panes, the tab is Home/Sessions, and a right pane is open. */
    public static boolean shouldShowSplit(boolean supportsSplit, boolean listTab, boolean hasRight) {
        return supportsSplit && listTab && hasRight;
    }

    /** Clamps a user split ratio to [MIN_RATIO, MAX_RATIO] while keeping both panes >= MIN_PANE_DP. */
    public static float clampRatio(float ratio, int windowDp) {
        if (Float.isNaN(ratio) || Float.isInfinite(ratio)) ratio = DEFAULT_RATIO;
        float lo = MIN_RATIO;
        float hi = MAX_RATIO;
        if (windowDp > 0) {
            float minForWidth = (float) MIN_PANE_DP / (float) windowDp;
            if (minForWidth >= 0.5f) return DEFAULT_RATIO;
            lo = Math.max(lo, minForWidth);
            hi = Math.min(hi, 1f - minForWidth);
            if (lo > hi) return DEFAULT_RATIO;
        }
        return Math.max(lo, Math.min(hi, ratio));
    }

    /** Default left pane width in dp (50% of window width). */
    public static int leftWidthDp(int windowDp) {
        return leftWidthDp(windowDp, DEFAULT_RATIO);
    }

    /** Left pane width in dp for a given ratio, clamped to safe bounds. */
    public static int leftWidthDp(int windowDp, float ratio) {
        if (windowDp <= 0) return 0;
        return Math.round(windowDp * clampRatio(ratio, windowDp));
    }

    /** Left pane width in px inside an available row of {@code totalPx} (excluding divider). */
    public static int leftWidthPx(int totalPx, int windowDp, float ratio) {
        if (totalPx <= 0) return 0;
        float clamped = clampRatio(ratio, windowDp);
        return Math.max(1, Math.min(totalPx - 1, Math.round(totalPx * clamped)));
    }

    /** Computes a new clamped ratio from a horizontal drag position across {@code totalPx}. */
    public static float ratioForPositionPx(float xPx, int totalPx, int windowDp) {
        if (totalPx <= 0) return DEFAULT_RATIO;
        return clampRatio(xPx / (float) totalPx, windowDp);
    }

    /** On a split screen Back first clears the right pane; otherwise it follows the usual shell rule. */
    public static boolean closesRightOnBack(boolean split, boolean hasRight) {
        return split && hasRight;
    }

    /** Home and Sessions are list tabs that can host a right pane; other tabs use the full width. */
    public static boolean keepsListAndDetail(boolean feedTab, boolean sessionsTab) {
        return feedTab || sessionsTab;
    }
}
