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
    public void leftListPaneStaysBetween320And420dp() {
        assertEquals(320, TabletSplit.leftWidthDp(720));
        assertEquals(320, TabletSplit.leftWidthDp(800));
        assertEquals(342, TabletSplit.leftWidthDp(900));
        assertEquals(420, TabletSplit.leftWidthDp(1280));
        assertEquals(420, TabletSplit.leftWidthDp(1600));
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
