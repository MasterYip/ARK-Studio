/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

/**
 * Pure-Java directional scroll state machine for the Simple Mode Home top bar (T-0357),
 * matching Zhihu Mobile App's {@code enterAlways} sticky-header behavior:
 * <ul>
 *   <li>Near the top ({@code sy <= topAlwaysExpandPx}): always expanded (Search bar + Tabs).</li>
 *   <li>Scrolling downward into the feed ({@code dy > 0}) past {@code minCollapseScrollY} and
 *       hysteresis {@code downThresholdPx}: collapses the search bar into a single compact row
 *       (Channel Tabs + compact search icon).</li>
 *   <li>Scrolling upward ({@code dy < 0}) at ANY scroll depth past hysteresis
 *       {@code upThresholdPx}: immediately re-expands into Search bar + Tabs without requiring
 *       scrolling all the way back to the top.</li>
 * </ul>
 */
public final class FeedHeaderScrollState {
    private final int minCollapseScrollY;
    private final int topAlwaysExpandY;
    private final int downThresholdPx;
    private final int upThresholdPx;

    private boolean collapsed;
    private int downAccum;
    private int upAccum;

    public FeedHeaderScrollState(
            int minCollapseScrollY,
            int topAlwaysExpandY,
            int downThresholdPx,
            int upThresholdPx) {
        this.minCollapseScrollY = Math.max(0, minCollapseScrollY);
        this.topAlwaysExpandY = Math.max(0, topAlwaysExpandY);
        this.downThresholdPx = Math.max(1, downThresholdPx);
        this.upThresholdPx = Math.max(1, upThresholdPx);
    }

    public boolean isCollapsed() {
        return collapsed;
    }

    public void reset(boolean targetCollapsed) {
        this.collapsed = targetCollapsed;
        this.downAccum = 0;
        this.upAccum = 0;
    }

    /**
     * Advances the state machine from a vertical scroll event and returns whether the top search
     * bar should now be collapsed into a single row.
     */
    public boolean onScroll(int sy, int oldSy) {
        int clampedY = Math.max(0, sy);
        if (clampedY <= topAlwaysExpandY) {
            collapsed = false;
            downAccum = 0;
            upAccum = 0;
            return false;
        }
        int dy = sy - oldSy;
        if (dy > 0) {
            downAccum += dy;
            upAccum = 0;
            if (!collapsed && clampedY >= minCollapseScrollY && downAccum >= downThresholdPx) {
                collapsed = true;
                downAccum = 0;
            }
        } else if (dy < 0) {
            upAccum += (-dy);
            downAccum = 0;
            if (collapsed && upAccum >= upThresholdPx) {
                collapsed = false;
                upAccum = 0;
            }
        }
        return collapsed;
    }
}
