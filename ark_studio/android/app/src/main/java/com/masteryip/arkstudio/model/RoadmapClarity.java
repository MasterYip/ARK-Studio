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
    public static final float MIN_LANE_DP = 92f;
    public static final float MIN_ZOOM = 0.5f;
    public static final float MAX_ZOOM = 2.2f;
    public static final float DEFAULT_ZOOM = 1f;

    private RoadmapClarity() {}

    public static boolean isPhone(int windowDp) {
        return windowDp < PHONE_BREAKPOINT_DP;
    }

    /**
     * Assigns compact per-band vertical slots (exact vertical transpose of Web
     * {@code graph-roadmap-model.js}): points in different tracks inside the same date band
     * share slot 0 side-by-side instead of serialising vertically, while same-track points and
     * intra-band causal dependencies advance strictly downward.
     */
    public static Map<String, Integer> assignBandSlots(RoadmapModel.PortraitLayout layout) {
        Map<String, Integer> slots = new LinkedHashMap<>();
        if (layout == null || layout.points.isEmpty()) return slots;
        Map<String, Integer> nextFree = new HashMap<>();
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            int band = Math.max(0, pp.bandIndex);
            int track = Math.max(0, pp.trackIndex);
            String key = track + ":" + band;
            int slot = nextFree.getOrDefault(key, 0);
            for (String fid : pp.point.from) {
                RoadmapModel.PlacedPoint prev = layout.byId.get(fid);
                if (prev != null && prev.bandIndex == pp.bandIndex) {
                    Integer prevSlot = slots.get(fid);
                    if (prevSlot != null && prevSlot + 1 > slot) slot = prevSlot + 1;
                }
            }
            slots.put(pp.point.id, slot);
            nextFree.put(key, slot + 1);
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
