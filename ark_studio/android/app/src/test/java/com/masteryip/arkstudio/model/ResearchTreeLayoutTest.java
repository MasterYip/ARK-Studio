/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/** Unit tests for {@link ResearchTreeLayout} (T-0859). */
public class ResearchTreeLayoutTest {

    @Test
    public void sameDepthParentAndLeafAlignStrictlyAndDeeperLevelsAdvanceMonotonically() {
        // Depth 0 parent (dex-track) and depth 0 leaf (meta) must share exact contentStartDp.
        float d0 = ResearchTreeLayout.contentStartDp(0);
        float d1 = ResearchTreeLayout.contentStartDp(1);
        float d2 = ResearchTreeLayout.contentStartDp(2);
        float d3 = ResearchTreeLayout.contentStartDp(3);
        float d5 = ResearchTreeLayout.contentStartDp(5);
        float d7 = ResearchTreeLayout.contentStartDp(7);

        assertEquals(ResearchTreeLayout.BASE_START_DP + ResearchTreeLayout.SLOT_WIDTH_DP, d0, 0.001f);
        assertEquals(ResearchTreeLayout.INDENT_STEP_DP, d1 - d0, 0.001f);
        assertEquals(ResearchTreeLayout.INDENT_STEP_DP, d2 - d1, 0.001f);
        assertEquals(ResearchTreeLayout.INDENT_STEP_DP, d3 - d2, 0.001f);
        assertTrue("Child content must start strictly right of parent", d1 > d0 && d2 > d1 && d3 > d2);
        assertEquals("Visual depth caps cleanly at MAX_VISUAL_DEPTH", d5, d7, 0.001f);
        assertTrue(ResearchTreeLayout.titleSizeSp(0) > ResearchTreeLayout.titleSizeSp(1));
        assertTrue(ResearchTreeLayout.titleSizeSp(1) > ResearchTreeLayout.titleSizeSp(2));
        assertTrue(ResearchTreeLayout.isTitleMediumWeight(0));
        assertFalse(ResearchTreeLayout.isTitleMediumWeight(1));
    }

    @Test
    public void multiLevelTreeComputesGuidesLastSiblingAndGroupDividers() {
        // Mirrors user's screenshot tree plus a trailing sibling under misc:
        // 0: dex-track (d0, parent)
        // 1:   dexx-lab (d1, leaf)
        // 2:   literature (d1, leaf)
        // 3:   xhand-force (d1, leaf, last child of dex-track)
        // 4: meta (d0, leaf, group start)
        // 5: misc (d0, parent, group start)
        // 6:   chair-traverse (d1, parent, NOT last child of misc because row 8 follows)
        // 7:     dex3-partymimic (d2, leaf, last child of chair-traverse; col0 must continue to row 8!)
        // 8:   other-branch (d1, leaf, last child of misc)
        int[] fullDepths = {0, 1, 1, 1, 0, 0, 1, 2, 1};
        int[] desc = ResearchTreeLayout.computeDescendantCounts(fullDepths);
        int[] direct = ResearchTreeLayout.computeDirectChildCounts(fullDepths);

        assertEquals(3, desc[0]);
        assertEquals(3, direct[0]);
        assertEquals(0, desc[4]);
        assertEquals(3, desc[5]);
        assertEquals(2, direct[5]);
        assertEquals(1, desc[6]);
        assertEquals(1, direct[6]);

        List<ResearchTreeLayout.VisibleInput> vis =
                Arrays.asList(
                        new ResearchTreeLayout.VisibleInput(0, 0, true, false),
                        new ResearchTreeLayout.VisibleInput(1, 1, false, false),
                        new ResearchTreeLayout.VisibleInput(2, 1, false, false),
                        new ResearchTreeLayout.VisibleInput(3, 1, false, false),
                        new ResearchTreeLayout.VisibleInput(4, 0, false, false),
                        new ResearchTreeLayout.VisibleInput(5, 0, true, false),
                        new ResearchTreeLayout.VisibleInput(6, 1, true, false),
                        new ResearchTreeLayout.VisibleInput(7, 2, false, false),
                        new ResearchTreeLayout.VisibleInput(8, 1, false, false));

        List<ResearchTreeLayout.RowSpec> specs =
                ResearchTreeLayout.buildVisibleSpecs(vis, desc, direct, false);
        assertEquals(9, specs.size());

        // dex-track
        assertFalse(specs.get(0).isGroupStart);
        assertTrue(specs.get(0).hasVisibleChildren);
        assertEquals(3, specs.get(0).descendantCount);

        // dexx-lab, literature, xhand-force
        assertFalse(specs.get(1).isLastSibling);
        assertFalse(specs.get(2).isLastSibling);
        assertTrue(specs.get(3).isLastSibling);
        assertFalse(specs.get(1).isGroupStart);

        // meta (new top-level family)
        assertTrue(specs.get(4).isGroupStart);
        assertFalse(specs.get(4).hasChildren);

        // misc (new top-level family)
        assertTrue(specs.get(5).isGroupStart);
        assertTrue(specs.get(5).hasVisibleChildren);

        // chair-traverse has sibling other-branch -> not last sibling, has visible child
        assertFalse(specs.get(6).isLastSibling);
        assertTrue(specs.get(6).hasVisibleChildren);

        // dex3-partymimic is last under chair-traverse, but col 0 continues to other-branch!
        assertTrue(specs.get(7).isLastSibling);
        assertEquals(1, specs.get(7).ancestorHasNext.length);
        assertTrue("Column 0 guide must continue down to other-branch", specs.get(7).ancestorHasNext[0]);

        // other-branch is last child of misc
        assertTrue(specs.get(8).isLastSibling);
    }

    @Test
    public void foldedParentRetainsDescendantCountAndStopsDownwardStem() {
        int[] fullDepths = {0, 1, 2, 0};
        int[] desc = ResearchTreeLayout.computeDescendantCounts(fullDepths);
        int[] direct = ResearchTreeLayout.computeDirectChildCounts(fullDepths);

        // Only rows 0 (folded) and 3 are visible.
        List<ResearchTreeLayout.VisibleInput> vis =
                Arrays.asList(
                        new ResearchTreeLayout.VisibleInput(0, 0, true, true),
                        new ResearchTreeLayout.VisibleInput(3, 0, false, false));
        List<ResearchTreeLayout.RowSpec> specs =
                ResearchTreeLayout.buildVisibleSpecs(vis, desc, direct, false);

        assertEquals(2, specs.size());
        assertTrue(specs.get(0).hasChildren);
        assertTrue(specs.get(0).folded);
        assertFalse(specs.get(0).hasVisibleChildren);
        assertEquals(2, specs.get(0).descendantCount);
        assertEquals(1, specs.get(0).directChildCount);
        assertTrue(specs.get(1).isGroupStart);
    }

    @Test
    public void grandchildUnderLastChildHasNoDanglingAncestorGuide() {
        // misc (d0) -> chair-traverse (d1, last) -> dex3-partymimic (d2, last)
        int[] fullDepths = {0, 1, 2};
        List<ResearchTreeLayout.VisibleInput> vis =
                Arrays.asList(
                        new ResearchTreeLayout.VisibleInput(0, 0, true, false),
                        new ResearchTreeLayout.VisibleInput(1, 1, true, false),
                        new ResearchTreeLayout.VisibleInput(2, 2, false, false));
        List<ResearchTreeLayout.RowSpec> specs =
                ResearchTreeLayout.buildVisibleSpecs(vis, null, null, false);

        assertTrue(specs.get(1).isLastSibling);
        assertTrue(specs.get(2).isLastSibling);
        assertEquals(1, specs.get(2).ancestorHasNext.length);
        assertFalse("No dangling guide line when depth-1 parent was last child", specs.get(2).ancestorHasNext[0]);
    }

    @Test
    public void flatSearchFlattensVisualDepthAndClearsGuides() {
        List<ResearchTreeLayout.VisibleInput> vis =
                Arrays.asList(
                        new ResearchTreeLayout.VisibleInput(2, 2, false, false),
                        new ResearchTreeLayout.VisibleInput(5, 1, true, false));
        List<ResearchTreeLayout.RowSpec> specs =
                ResearchTreeLayout.buildVisibleSpecs(vis, null, null, true);

        assertEquals(0, specs.get(0).visualDepth);
        assertFalse(specs.get(0).hasChildren);
        assertFalse(specs.get(0).isGroupStart);
        assertEquals(0, specs.get(1).visualDepth);
        assertFalse(specs.get(1).hasChildren);
        assertTrue(specs.get(1).isGroupStart);
        assertTrue(ResearchTreeLayout.buildVisibleSpecs(Collections.emptyList(), null, null, false).isEmpty());
    }
}
