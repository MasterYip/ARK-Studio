/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

/** Unit tests for {@link FeedHeaderScrollState} (T-0357 Zhihu directional enterAlways header). */
public class FeedHeaderScrollStateTest {

    @Test
    public void staysExpandedNearTopAndCollapsesOnDownwardScrollPastThreshold() {
        FeedHeaderScrollState s = new FeedHeaderScrollState(48, 16, 18, 20);
        assertFalse(s.isCollapsed());
        // Small downward scroll near top -> stays expanded
        assertFalse(s.onScroll(10, 0));
        assertFalse(s.onScroll(30, 10));
        // Past minCollapseScrollY=48 with small step (< 18 after reset) -> accumulates
        assertFalse(s.onScroll(46, 30));
        // Now sy >= 48 and downAccum = 16 + 10 = 26 >= 18 -> collapses
        assertTrue(s.onScroll(56, 46));
        assertTrue(s.isCollapsed());
    }

    @Test
    public void reExpandsOnUpwardScrollAtAnyDepthWithoutReturningToTop() {
        FeedHeaderScrollState s = new FeedHeaderScrollState(48, 16, 18, 20);
        // Deep down the feed (sy = 2400)
        assertTrue(s.onScroll(2400, 2350));
        // Tiny upward jitter (8px < 20px) does NOT flicker header open
        assertTrue(s.onScroll(2392, 2400));
        // Continued upward scroll (total 22px >= 20px) immediately expands at sy=2378!
        assertFalse(s.onScroll(2378, 2392));
        assertFalse(s.isCollapsed());

        // Tiny downward jitter (10px < 18px) does NOT flicker header closed
        assertFalse(s.onScroll(2388, 2378));
        // Continued downward reading (total 22px >= 18px) collapses again
        assertTrue(s.onScroll(2400, 2388));
    }

    @Test
    public void alwaysExpandsNearTopAndResetsCleanly() {
        FeedHeaderScrollState s = new FeedHeaderScrollState(48, 16, 18, 20);
        assertTrue(s.onScroll(500, 400));
        // Jumping back near top always expands regardless of delta threshold
        assertFalse(s.onScroll(12, 500));
        assertFalse(s.isCollapsed());

        assertTrue(s.onScroll(300, 200));
        s.reset(false);
        assertFalse(s.isCollapsed());
    }
}
