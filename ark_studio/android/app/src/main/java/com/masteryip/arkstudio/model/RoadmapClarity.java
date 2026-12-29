/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.Map;

/** Layout/zoom rules for the phone Roadmap pure-canvas track view (T-0844, D-0717, D-0722). */
public final class RoadmapClarity {
    public static final int PHONE_BREAKPOINT_DP = 720;
    public static final float NODE_LABEL_SP = 10.5f;
    public static final float LANE_NAME_SP = 11f;
    public static final float MIN_LANE_DP = 116f;
    public static final float MIN_LABEL_DP = 82f;
    public static final float BRANCH_RAIL_STEP_DP = 28f;
    public static final float MIN_ZOOM = 0.5f;
    public static final float MAX_ZOOM = 2.2f;
    public static final float DEFAULT_ZOOM = 1f;

    private RoadmapClarity() {}

    public static boolean isPhone(int windowDp) {
        return windowDp < PHONE_BREAKPOINT_DP;
    }

    /**
     * Portrait phones use the vertical newest-at-top canvas; landscape phones (even below 720dp)
     * and tablets ({@code smallestScreenWidthDp >= 600} or width &ge; 720dp) use the horizontal
     * Desktop/Web canvas (D-1007).
     */
    public static boolean useCompactLayout(int screenWidthDp, int screenHeightDp, int smallestScreenWidthDp) {
        if (smallestScreenWidthDp >= 600) return false;
        if (screenHeightDp > 0 && screenWidthDp > screenHeightDp) return false;
        return isPhone(screenWidthDp);
    }

    /** Readable column width for a swimlane hosting {@code routeCount} parallel rails. */
    public static float railColumnWidthDp(int routeCount) {
        return MIN_LANE_DP + Math.max(0, routeCount - 1) * BRANCH_RAIL_STEP_DP;
    }

    /** Horizontal wrap width inside a column — guaranteed never to collapse to single-char stacks. */
    public static float labelWrapWidthDp(float colWidthDp) {
        return Math.max(MIN_LABEL_DP, colWidthDp - 12f);
    }

    /**
     * Assigns compact per-band vertical slots for the newest-first vertical Roadmap:
     * points in different packed swimlane columns inside the same date band share slot 0
     * side-by-side, while points in the same column get distinct slots (never overlapping
     * full-width labels) and every older predecessor is guaranteed strictly below all of
     * its same-band children across both same-column and cross-column edges.
     */
    public static Map<String, Integer> assignBandSlots(RoadmapModel.PortraitLayout layout) {
        Map<String, Integer> slots = new LinkedHashMap<>();
        if (layout == null || layout.points.isEmpty()) return slots;
        Map<String, Integer> nextFree = new HashMap<>();
        Map<String, Integer> minSlotById = new HashMap<>();
        // layout.points is ordered newest-first (children before parents).
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            int band = Math.max(0, pp.bandIndex);
            int track = Math.max(0, pp.trackIndex);
            String key = track + ":" + band;
            int slot = Math.max(nextFree.getOrDefault(key, 0), minSlotById.getOrDefault(pp.point.id, 0));
            slots.put(pp.point.id, slot);
            nextFree.put(key, slot + 1);
            for (String fid : pp.point.from) {
                RoadmapModel.PlacedPoint parent = layout.byId.get(fid);
                if (parent != null && parent.bandIndex == pp.bandIndex) {
                    int required = slot + 1;
                    if (required > minSlotById.getOrDefault(fid, 0)) {
                        minSlotById.put(fid, required);
                    }
                }
            }
        }
        return slots;
    }

    /** Centre x for track {@code index} of {@code count} spread evenly across the canvas. */
    public static float trackCenterX(int index, int count, float width, float padPx) {
        float usable = Math.max(0f, width - padPx * 2f);
        int tracks = Math.max(1, count);
        return padPx + usable * (index + 0.5f) / tracks;
    }

    public static float clampZoom(float zoom) {
        return Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, zoom));
    }

    /** Keep the scaled canvas covering the viewport: contentWidth - viewport <= pan <= 0. */
    public static float clampPanX(float panX, int viewportWidth, float zoom) {
        if (viewportWidth <= 0) return 0f;
        float min = viewportWidth - viewportWidth * zoom;
        return Math.max(min, Math.min(0f, panX));
    }

    public static float clampPan(float pan, int viewport, float content, float zoom) {
        if (viewport <= 0 || content <= 0f || zoom <= 0f) return 0f;
        float min = Math.min(0f, viewport - content * zoom);
        return Math.max(min, Math.min(0f, pan));
    }

    /**
     * Two-finger pinch + pan: keep the content point under {@code lastFocus} under {@code focus}
     * while scaling from {@code oldZoom} to {@code newZoom}. Returns {panX, panY}.
     */
    public static float[] panForZoom(float panX, float panY, float oldZoom, float newZoom,
                                     float lastFocusX, float lastFocusY, float focusX, float focusY,
                                     int viewW, int viewH, float contentW, float contentH) {
        float z = Math.max(0.001f, oldZoom);
        float contentX = (lastFocusX - panX) / z;
        float contentY = (lastFocusY - panY) / z;
        float nextX = clampPan(focusX - contentX * newZoom, viewW, contentW, newZoom);
        float nextY = clampPan(focusY - contentY * newZoom, viewH, contentH, newZoom);
        return new float[]{nextX, nextY};
    }
}
