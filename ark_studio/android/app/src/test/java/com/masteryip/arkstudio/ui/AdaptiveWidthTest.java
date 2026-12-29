/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

public class AdaptiveWidthTest {
    private static final AdaptiveWidth.Column READING = AdaptiveWidth.Column.READING;
    private static final AdaptiveWidth.Column DETAIL = AdaptiveWidth.Column.DETAIL;
    private static final AdaptiveWidth.Column GRID = AdaptiveWidth.Column.GRID;

    @Test
    public void breakpointsSplitPhoneTabletAndWideWindows() {
        assertFalse(AdaptiveWidth.isTablet(599));
        assertTrue(AdaptiveWidth.isTablet(600));
        assertFalse(AdaptiveWidth.isWide(899));
        assertTrue(AdaptiveWidth.isWide(900));
        assertEquals(1, AdaptiveWidth.columns(599));
        assertEquals(1, AdaptiveWidth.columns(899));
        assertEquals(2, AdaptiveWidth.columns(900));
        assertEquals(2, AdaptiveWidth.columns(1280));
    }

    @Test
    public void phonesKeepTheFullWidth() {
        assertEquals(411, AdaptiveWidth.maxContentDp(411, READING));
        assertEquals(599, AdaptiveWidth.maxContentDp(599, GRID));
        // 1080 px at 2.625 is 411 dp: no inset, not even a rounding pixel.
        assertEquals(1080, AdaptiveWidth.contentWidthPx(1080, 2.625f, READING));
        assertEquals(0, AdaptiveWidth.sideInsetPx(1080, 2.625f, GRID));
        assertEquals(0, AdaptiveWidth.sideInsetPx(1199, 2f, READING));
    }

    @Test
    public void tabletPortraitCapsBothKindsAtReadingWidth() {
        assertEquals(600, AdaptiveWidth.maxContentDp(600, READING));
        assertEquals(720, AdaptiveWidth.maxContentDp(800, READING));
        assertEquals(720, AdaptiveWidth.maxContentDp(899, GRID));
        // 1600 px at 2.0 is 800 dp; 720 dp column leaves 40 dp (80 px) per side.
        assertEquals(1440, AdaptiveWidth.contentWidthPx(1600, 2f, READING));
        assertEquals(80, AdaptiveWidth.sideInsetPx(1600, 2f, GRID));
    }

    @Test
    public void wideWindowsLetGridsGrowButKeepReadingNarrow() {
        assertEquals(900, AdaptiveWidth.maxContentDp(900, GRID));
        assertEquals(1200, AdaptiveWidth.maxContentDp(1280, GRID));
        assertEquals(720, AdaptiveWidth.maxContentDp(1280, READING));
        // 2560 px at 2.0 is 1280 dp.
        assertEquals(2400, AdaptiveWidth.contentWidthPx(2560, 2f, GRID));
        assertEquals(80, AdaptiveWidth.sideInsetPx(2560, 2f, GRID));
        assertEquals(560, AdaptiveWidth.sideInsetPx(2560, 2f, READING));
    }

    @Test
    public void tabletDetailUsesAWiderColumnWithoutChangingPhoneReading() {
        assertEquals(600, AdaptiveWidth.maxContentDp(600, DETAIL));
        assertEquals(1080, AdaptiveWidth.maxContentDp(1280, DETAIL));
        assertEquals(1080, AdaptiveWidth.contentWidthPx(1440, 1f, DETAIL));
        assertEquals(180, AdaptiveWidth.sideInsetPx(1440, 1f, DETAIL));
        assertEquals(411, AdaptiveWidth.maxContentDp(411, DETAIL));
    }

    @Test
    public void conversionTruncatesLikeScreenWidthDp() {
        assertEquals(599, AdaptiveWidth.toDp(1199, 2f));
        assertEquals(600, AdaptiveWidth.toDp(1200, 2f));
        assertEquals(0, AdaptiveWidth.toDp(0, 2f));
        assertEquals(0, AdaptiveWidth.contentWidthPx(0, 2f, GRID));
    }
}
