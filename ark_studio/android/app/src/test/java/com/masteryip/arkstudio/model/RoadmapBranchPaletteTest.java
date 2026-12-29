/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.Map;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNotEquals;
import static org.junit.Assert.assertTrue;

public class RoadmapBranchPaletteTest {
    @Test
    public void siblingAndNestedBranchesDeriveDistinctAnalogousColors() {
        int base = 0xFF2563EB;
        int b1 = RoadmapBranchPalette.deriveBranchColor(base, 1, 0, false);
        int b2 = RoadmapBranchPalette.deriveBranchColor(base, 1, 1, false);
        int child = RoadmapBranchPalette.deriveBranchColor(b1, 2, 0, false);
        assertNotEquals(base, b1);
        assertNotEquals(b1, b2);
        assertNotEquals(b1, child);
        assertEquals(0xFF000000, b1 & 0xFF000000);
        // Dark mode keeps branches brighter than light-mode clamp floor.
        int darkBranch = RoadmapBranchPalette.deriveBranchColor(0xFF60A5FA, 1, 0, true);
        float[] darkHsl = RoadmapBranchPalette.argbToHsl(darkBranch);
        assertTrue("Dark branch lightness should stay legible", darkHsl[2] >= 0.49f);
    }

    @Test
    public void buildBranchColorsAssignsKinshipColorsAcrossHierarchy() {
        RoadmapModel.Lane lane = new RoadmapModel.Lane("l1", "Main", "", "", "", 0);
        RoadmapModel.Point p0 = new RoadmapModel.Point("p0", "l1", 0, "2026-12-01", "start", "Root", "", false,
                Collections.emptyList(), Collections.emptyList(), Collections.emptySet());
        RoadmapModel.Point p1 = new RoadmapModel.Point("p1", "l1", 1, "2026-12-02", "ok", "Branch A", "", false,
                Collections.emptyList(), Collections.singletonList("p0"), Collections.singleton("p0"),
                "ba", "Branch A", "explore A", "active", false);
        RoadmapModel.Point p2 = new RoadmapModel.Point("p2", "l1", 2, "2026-12-03", "ok", "Branch B", "", false,
                Collections.emptyList(), Collections.singletonList("p0"), Collections.singleton("p0"),
                "bb", "Branch B", "explore B", "active", false);
        RoadmapModel.RoadmapDocument doc = new RoadmapModel.RoadmapDocument(
                1L, "goal", Collections.singletonList(lane), Arrays.asList(p0, p1, p2));
        RoadmapModel.PortraitLayout layout = RoadmapModel.layoutPortrait(doc, "");
        int base = 0xFF2563EB;
        Map<String, Integer> colors = RoadmapBranchPalette.buildBranchColors(base, layout.laneStates.get("l1"), false);
        assertEquals(2, colors.size());
        assertNotEquals(base, colors.get("ba").intValue());
        assertNotEquals(colors.get("ba"), colors.get("bb"));
    }
}
