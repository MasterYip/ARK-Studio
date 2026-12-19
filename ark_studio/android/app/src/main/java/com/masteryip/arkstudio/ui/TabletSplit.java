/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

/** Width/state rules for the tablet master-detail two-pane layout (T-0835). */
public final class TabletSplit {
    public static final int MIN_DP = 720;
    public static final int LEFT_MIN_DP = 320;
    public static final int LEFT_MAX_DP = 420;

    private TabletSplit() {}

    public static boolean isSplit(int windowDp) {
        return windowDp >= MIN_DP;
    }

    public static int leftWidthDp(int windowDp) {
        int preferred = Math.round(windowDp * 0.38f);
        return Math.max(LEFT_MIN_DP, Math.min(LEFT_MAX_DP, preferred));
    }

    /** On a split screen Back first clears the right pane; otherwise it follows the usual shell rule. */
    public static boolean closesRightOnBack(boolean split, boolean hasRight) {
        return split && hasRight;
    }

    /** Home and Sessions are list tabs that keep the right pane; other tabs use the full width. */
    public static boolean keepsListAndDetail(boolean feedTab, boolean sessionsTab) {
        return feedTab || sessionsTab;
    }
}
