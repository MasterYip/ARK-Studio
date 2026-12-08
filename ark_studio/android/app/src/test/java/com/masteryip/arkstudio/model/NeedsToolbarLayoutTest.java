/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

public class NeedsToolbarLayoutTest {

    @Test
    public void availableWidthsAccountForHomeCardAndTabletSplitPane() {
        assertEquals(308, NeedsToolbarLayout.availableListWidthDp(360, true));
        assertEquals(280, NeedsToolbarLayout.availableCardWidthDp(360, true));
        assertEquals(336, NeedsToolbarLayout.availableListWidthDp(360, false));
        // Tablet Home uses 3/5 work pane minus outer padding, gutter, and card insets.
        int tabletHome = NeedsToolbarLayout.availableListWidthDp(960, true);
        assertTrue("Expected tablet work pane width around 520dp, got " + tabletHome,
                tabletHome >= 500 && tabletHome <= 560);
    }

    @Test
    public void kindDisplayModeSwitchesToIconsWhenNarrowAndKeepsFullTextWhenFitting() {
        List<NeedsToolbarLayout.KindTab> twoTabs = Arrays.asList(
                new NeedsToolbarLayout.KindTab("All", 3, true),
                new NeedsToolbarLayout.KindTab("Reviews", 3, false)
        );
        assertEquals(NeedsToolbarLayout.KindDisplayMode.FULL,
                NeedsToolbarLayout.kindDisplayMode(308, twoTabs));

        List<NeedsToolbarLayout.KindTab> sixEnglishTabs = Arrays.asList(
                new NeedsToolbarLayout.KindTab("All", 12, true),
                new NeedsToolbarLayout.KindTab("Decisions", 2, false),
                new NeedsToolbarLayout.KindTab("Reviews", 5, false),
                new NeedsToolbarLayout.KindTab("Assigned", 2, false),
                new NeedsToolbarLayout.KindTab("Replies", 1, false),
                new NeedsToolbarLayout.KindTab("Sessions", 2, false)
        );
        assertEquals(NeedsToolbarLayout.KindDisplayMode.ACTIVE_LABEL_ONLY,
                NeedsToolbarLayout.kindDisplayMode(360, sixEnglishTabs));
        assertEquals(NeedsToolbarLayout.KindDisplayMode.FULL,
                NeedsToolbarLayout.kindDisplayMode(720, sixEnglishTabs));

        List<NeedsToolbarLayout.KindTab> longActiveOnNarrow = Arrays.asList(
                new NeedsToolbarLayout.KindTab("All", 12, false),
                new NeedsToolbarLayout.KindTab("Decisions", 12, true),
                new NeedsToolbarLayout.KindTab("Reviews", 5, false),
                new NeedsToolbarLayout.KindTab("Assigned", 2, false),
                new NeedsToolbarLayout.KindTab("Replies", 1, false),
                new NeedsToolbarLayout.KindTab("Sessions", 2, false)
        );
        assertEquals(NeedsToolbarLayout.KindDisplayMode.ICON_ONLY,
                NeedsToolbarLayout.kindDisplayMode(260, longActiveOnNarrow));

        // CJK labels also compress cleanly when 6 tabs exceed narrow phone width.
        List<NeedsToolbarLayout.KindTab> sixChineseTabs = Arrays.asList(
                new NeedsToolbarLayout.KindTab("全部", 12, true),
                new NeedsToolbarLayout.KindTab("决策", 2, false),
                new NeedsToolbarLayout.KindTab("评审", 5, false),
                new NeedsToolbarLayout.KindTab("指派", 2, false),
                new NeedsToolbarLayout.KindTab("回复", 1, false),
                new NeedsToolbarLayout.KindTab("会话", 2, false)
        );
        assertTrue(NeedsToolbarLayout.kindDisplayMode(308, sixChineseTabs)
                != NeedsToolbarLayout.KindDisplayMode.FULL);
    }

    @Test
    public void controlsToolbarCompactsOnPhoneAndExpandsOnWideScreen() {
        List<String> fullControls = Arrays.asList(
                "Types ▾", "Kind ▾", "Assignee ▾", "Research line ▾",
                "By research line", "By kind", "Fold all", "Unfold all");
        assertTrue(NeedsToolbarLayout.useCompactControls(308, fullControls, 2));
        assertTrue(NeedsToolbarLayout.useCompactControls(360, fullControls, 2));
        assertFalse(NeedsToolbarLayout.useCompactControls(900, fullControls, 2));

        List<String> minimalControls = Arrays.asList("By research line", "By kind");
        assertFalse(NeedsToolbarLayout.useCompactControls(360, minimalControls, 0));
    }

    @Test
    public void lineAndSectionHeaderThresholdsBehaveAsExpected() {
        assertTrue(NeedsToolbarLayout.useCompactLineAction(308));
        assertTrue(NeedsToolbarLayout.useCompactLineAction(412));
        assertFalse(NeedsToolbarLayout.useCompactLineAction(500));

        assertTrue(NeedsToolbarLayout.useCompactSectionHeaderAction(280));
        assertFalse(NeedsToolbarLayout.useCompactSectionHeaderAction(308));
    }

    @Test
    public void cardActionsCompactSecondaryButtonsOnPhoneWidth() {
        List<String> reviewActions = Arrays.asList("Accept", "Send back", "Comment", "Open");
        assertTrue(NeedsToolbarLayout.useCompactCardActions(280, reviewActions));
        assertTrue(NeedsToolbarLayout.useCompactCardActions(332, reviewActions));
        assertFalse(NeedsToolbarLayout.useCompactCardActions(520, reviewActions));

        List<String> deliveryActionsZh = Arrays.asList("全部接受", "退回", "逐项查看");
        assertTrue(NeedsToolbarLayout.useCompactCardActions(280, deliveryActionsZh));

        assertFalse(NeedsToolbarLayout.useCompactCardActions(260, Collections.singletonList("Open")));
    }
}
