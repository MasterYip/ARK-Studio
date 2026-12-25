/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import com.masteryip.arkstudio.ui.TabletSplit;

import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class TabletSplitTest {
    @Test
    public void splitStartsAt720dpAndPhonesStaySinglePage() {
        assertFalse(TabletSplit.isSplit(599));
        assertFalse(TabletSplit.isSplit(719));
        assertTrue(TabletSplit.isSplit(720));
        assertTrue(TabletSplit.isSplit(1200));
    }

    @Test
    public void splitOnlyShowsWhenTwoPanesOfContentExist() {
        assertFalse(TabletSplit.shouldShowSplit(true, true, false));
        assertFalse(TabletSplit.shouldShowSplit(true, false, true));
        assertFalse(TabletSplit.shouldShowSplit(false, true, true));
        assertTrue(TabletSplit.shouldShowSplit(true, true, true));
    }

    @Test
    public void defaultSplitIsHalfAndHalf() {
        assertEquals(0.5f, TabletSplit.DEFAULT_RATIO, 0.0001f);
        assertEquals(360, TabletSplit.leftWidthDp(720));
        assertEquals(450, TabletSplit.leftWidthDp(900));
        assertEquals(640, TabletSplit.leftWidthDp(1280));
        assertEquals(800, TabletSplit.leftWidthDp(1600));
    }

    @Test
    public void ratioClampProtectsMinPaneWidthAndOuterBounds() {
        // On a 1280dp tablet, 280/1280 = 0.21875 < 0.30, so outer [0.30, 0.70] bounds apply.
        assertEquals(0.30f, TabletSplit.clampRatio(0.10f, 1280), 0.001f);
        assertEquals(0.70f, TabletSplit.clampRatio(0.95f, 1280), 0.001f);
        assertEquals(0.42f, TabletSplit.clampRatio(0.42f, 1280), 0.001f);

        // On a 720dp tablet, min pane width 280dp tightens bounds to [280/720, 440/720].
        assertEquals(280, TabletSplit.leftWidthDp(720, 0.15f));
        assertEquals(440, TabletSplit.leftWidthDp(720, 0.85f));

        // Guard against invalid numbers.
        assertEquals(0.5f, TabletSplit.clampRatio(Float.NaN, 1200), 0.0001f);
        assertEquals(0.5f, TabletSplit.clampRatio(Float.POSITIVE_INFINITY, 1200), 0.0001f);
        assertEquals(0.5f, TabletSplit.clampRatio(0.2f, 500), 0.0001f);
    }

    @Test
    public void dragPositionAndPixelWidthStayClamped() {
        assertEquals(600, TabletSplit.leftWidthPx(1200, 1200, 0.5f));
        assertEquals(360, TabletSplit.leftWidthPx(1200, 1200, 0.1f));
        assertEquals(840, TabletSplit.leftWidthPx(1200, 1200, 0.9f));
        assertEquals(0, TabletSplit.leftWidthPx(0, 1200, 0.5f));

        assertEquals(0.30f, TabletSplit.ratioForPositionPx(100f, 1200, 1200), 0.001f);
        assertEquals(0.60f, TabletSplit.ratioForPositionPx(720f, 1200, 1200), 0.001f);
        assertEquals(0.70f, TabletSplit.ratioForPositionPx(1100f, 1200, 1200), 0.001f);
        assertEquals(0.50f, TabletSplit.ratioForPositionPx(500f, 0, 1200), 0.001f);
    }

    @Test
    public void backClosesRightPaneBeforeLeavingShell() {
        assertTrue(TabletSplit.closesRightOnBack(true, true));
        assertFalse(TabletSplit.closesRightOnBack(true, false));
        assertFalse(TabletSplit.closesRightOnBack(false, true));
    }

    @Test
    public void onlyHomeAndSessionsTabsUseTheTwoPaneLayout() {
        assertTrue(TabletSplit.keepsListAndDetail(true, false));
        assertTrue(TabletSplit.keepsListAndDetail(false, true));
        assertFalse(TabletSplit.keepsListAndDetail(false, false));
    }
}
