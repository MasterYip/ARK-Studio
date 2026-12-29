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
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class RoadmapClarityTest {
    @Test
    public void phoneBreakpointMatchesTabletSplit() {
        assertTrue(RoadmapClarity.isPhone(719));
        assertFalse(RoadmapClarity.isPhone(720));
    }

    @Test
    public void useCompactLayoutMatchesPortraitPhoneLandscapeAndTabletRule() {
        assertTrue(RoadmapClarity.useCompactLayout(412, 915, 412));
        assertFalse(RoadmapClarity.useCompactLayout(690, 380, 380));
        assertFalse(RoadmapClarity.useCompactLayout(850, 393, 393));
        assertFalse(RoadmapClarity.useCompactLayout(600, 960, 600));
        assertFalse(RoadmapClarity.useCompactLayout(768, 1024, 768));
        assertFalse(RoadmapClarity.useCompactLayout(1024, 768, 768));
    }

    @Test
    public void tracksSpreadAcrossFullCanvasWidth() {
        assertEquals(200f, RoadmapClarity.trackCenterX(0, 1, 400f, 20f), 0.01f);
        assertEquals(65f, RoadmapClarity.trackCenterX(0, 4, 400f, 20f), 0.01f);
        assertEquals(155f, RoadmapClarity.trackCenterX(1, 4, 400f, 20f), 0.01f);
        assertEquals(245f, RoadmapClarity.trackCenterX(2, 4, 400f, 20f), 0.01f);
        assertEquals(335f, RoadmapClarity.trackCenterX(3, 4, 400f, 20f), 0.01f);
    }

    @Test
    public void zoomClampsToReadableRange() {
        assertEquals(0.5f, RoadmapClarity.clampZoom(0.2f), 0.0001f);
        assertEquals(2.2f, RoadmapClarity.clampZoom(9f), 0.0001f);
        assertEquals(1.6f, RoadmapClarity.clampZoom(1.6f), 0.0001f);
    }

    @Test
    public void bandSlotsPackDifferentLanesInParallelAndOrderSameBandDeps() {
        RoadmapModel.Lane l1 = new RoadmapModel.Lane("l1", "Lane 1", "", "", "", 0);
        RoadmapModel.Lane l2 = new RoadmapModel.Lane("l2", "Lane 2", "", "", "", 1);
        RoadmapModel.Lane l3 = new RoadmapModel.Lane("l3", "Lane 3", "", "", "", 2);
        // Same date band: independent points on l1 and l2 share slot 0;
        // the newer children stay in slot 0 while their older source is placed below in slot 1.
        RoadmapModel.Point p1 = new RoadmapModel.Point("p1", "l1", 0, "2026-12-01", "start", "A1", "", false,
                Collections.emptyList(), Collections.emptyList(), Collections.emptySet());
        RoadmapModel.Point p2 = new RoadmapModel.Point("p2", "l2", 0, "2026-12-01", "start", "B1", "", false,
                Collections.emptyList(), Collections.emptyList(), Collections.emptySet());
        RoadmapModel.Point p3 = new RoadmapModel.Point("p3", "l1", 0, "2026-12-01", "ok", "A2", "", false,
                Collections.emptyList(), Collections.singletonList("p1"), Collections.singleton("p1"));
        RoadmapModel.Point p4 = new RoadmapModel.Point("p4", "l3", 0, "2026-12-01", "turn", "C1", "", false,
                Collections.emptyList(), Collections.singletonList("p1"), Collections.singleton("p1"));
        RoadmapModel.Point p5 = new RoadmapModel.Point("p5", "l1", 0, "2026-12-10", "ok", "A3", "", false,
                Collections.emptyList(), Collections.singletonList("p3"), Collections.singleton("p3"));
        RoadmapModel.RoadmapDocument doc = new RoadmapModel.RoadmapDocument(
                1L, "goal", Arrays.asList(l1, l2, l3), Arrays.asList(p1, p2, p3, p4, p5));
        RoadmapModel.PortraitLayout layout = RoadmapModel.layoutPortrait(doc, "");

        Map<String, Integer> slots = RoadmapClarity.assignBandSlots(layout);
        assertEquals(Integer.valueOf(0), slots.get("p2"));
        assertEquals(Integer.valueOf(0), slots.get("p3"));
        assertEquals(Integer.valueOf(0), slots.get("p4"));
        assertEquals(Integer.valueOf(1), slots.get("p1"));
        assertEquals(Integer.valueOf(0), slots.get("p5"));
    }

    @Test
    public void pinchAndTwoFingerPanKeepsContentUnderFocus() {
        float[] pan = RoadmapClarity.panForZoom(0f, 0f, 1f, 2f, 100f, 100f, 120f, 140f, 400, 600, 400, 800);
        // Content point (100,100) stays under the new focus while zoom doubles and fingers move.
        assertEquals(-80f, pan[0], 0.01f);
        assertEquals(-60f, pan[1], 0.01f);
        // Without moving the focus it only zooms around that point.
        float[] still = RoadmapClarity.panForZoom(0f, 0f, 1f, 1.5f, 100f, 100f, 100f, 100f, 400, 600, 400, 800);
        assertEquals(-50f, still[0], 0.01f);
        assertEquals(-50f, still[1], 0.01f);
    }

    @Test
    public void panStaysWithinScaledCanvas() {
        assertEquals(0f, RoadmapClarity.clampPanX(50f, 1000, 1.5f), 0.0001f);
        assertEquals(-500f, RoadmapClarity.clampPanX(-900f, 1000, 1.5f), 0.0001f);
        assertEquals(-250f, RoadmapClarity.clampPanX(-250f, 1000, 1.5f), 0.0001f);
        assertEquals(0f, RoadmapClarity.clampPanX(-100f, 1000, 1f), 0.0001f);
    }

    @Test
    public void multiBranchColumnsKeepReadableLabelWidth() {
        float w1 = RoadmapClarity.railColumnWidthDp(1);
        float w2 = RoadmapClarity.railColumnWidthDp(2);
        float w4 = RoadmapClarity.railColumnWidthDp(4);
        assertTrue(w4 > w1);
        assertTrue("Branch rail spacing must keep main and side tracks clearly separated",
                RoadmapClarity.BRANCH_RAIL_STEP_DP >= 24f && (w2 - w1) >= 24f);
        assertTrue(RoadmapClarity.labelWrapWidthDp(w1) >= RoadmapClarity.MIN_LABEL_DP);
        assertTrue(RoadmapClarity.labelWrapWidthDp(w4) >= 130f);
    }
}
