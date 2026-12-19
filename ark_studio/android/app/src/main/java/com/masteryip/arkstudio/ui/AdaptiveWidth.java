/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

/**
 * Window-width breakpoints shared by every screen that adapts to tablets.
 *
 * <p>Decisions use the current window width (not the device type) so split screen and free-form
 * windows on a tablet fall back to the phone layout when they get narrow.</p>
 */
public final class AdaptiveWidth {
    public static final int TABLET_MIN_DP = 600;
    public static final int WIDE_MIN_DP = 900;
    /** Comfortable reading line length for article text, comments and lists. */
    public static final int READING_MAX_DP = 720;
    /** Card grids and side-by-side panes may use more of a landscape tablet. */
    public static final int GRID_MAX_DP = 1200;

    public enum Column { READING, GRID }

    private AdaptiveWidth() {
    }

    public static boolean isTablet(int windowDp) {
        return windowDp >= TABLET_MIN_DP;
    }

    public static boolean isWide(int windowDp) {
        return windowDp >= WIDE_MIN_DP;
    }

    /** Widest the content column may grow inside a window {@code windowDp} wide; phones keep the full width. */
    public static int maxContentDp(int windowDp, Column kind) {
        if (windowDp < TABLET_MIN_DP) return Math.max(0, windowDp);
        int cap = kind == Column.GRID && windowDp >= WIDE_MIN_DP ? GRID_MAX_DP : READING_MAX_DP;
        return Math.min(windowDp, cap);
    }

    /** Columns for card grids and side-by-side panes. */
    public static int columns(int windowDp) {
        return windowDp >= WIDE_MIN_DP ? 2 : 1;
    }

    /** Window width in dp, truncated like {@code Configuration.screenWidthDp}. */
    public static int toDp(int px, float density) {
        if (px <= 0 || density <= 0f) return 0;
        return (int) (px / density);
    }

    public static int contentWidthPx(int windowPx, float density, Column kind) {
        if (windowPx <= 0 || density <= 0f) return Math.max(0, windowPx);
        int windowDp = toDp(windowPx, density);
        if (windowDp < TABLET_MIN_DP) return windowPx;
        return Math.min(windowPx, Math.round(maxContentDp(windowDp, kind) * density));
    }

    /** Margin on each side that centers the content column. */
    public static int sideInsetPx(int windowPx, float density, Column kind) {
        return Math.max(0, (windowPx - contentWidthPx(windowPx, density, kind)) / 2);
    }
}
