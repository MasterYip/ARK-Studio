/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Set;

/**
 * Analogous kinship color derivation for roadmap side branches, ported directly from
 * Desktop Web {@code deriveBranchColor} in {@code graph-roadmap-model.js} (T-1181):
 * main lines keep their lane color while each child branch shifts hue/lightness/saturation
 * from its parent line or parent branch so parallel tracks read clearly apart.
 */
public final class RoadmapBranchPalette {
    private static final float[] HUE_OFFSETS = {14f, -14f, 24f, -24f, 34f, -34f};

    private RoadmapBranchPalette() {}

    /** Converts an ARGB color int into {@code [h(0..360), s(0..1), l(0..1)]}. */
    static float[] argbToHsl(int argb) {
        float r = ((argb >> 16) & 0xFF) / 255f;
        float g = ((argb >> 8) & 0xFF) / 255f;
        float b = (argb & 0xFF) / 255f;
        float max = Math.max(r, Math.max(g, b));
        float min = Math.min(r, Math.min(g, b));
        float d = max - min;
        float l = (max + min) * 0.5f;
        if (d == 0f) return new float[]{0f, 0f, l};
        float s = l > 0.5f ? d / (2f - max - min) : d / (max + min);
        float h;
        if (max == r) h = ((g - b) / d + (g < b ? 6f : 0f)) / 6f;
        else if (max == g) h = ((b - r) / d + 2f) / 6f;
        else h = ((r - g) / d + 4f) / 6f;
        return new float[]{h * 360f, s, l};
    }

    /** Converts {@code (h, s, l)} back to an opaque ARGB int matching Web clamps. */
    static int hslToArgb(float h, float s, float l, boolean dark) {
        float hue = (((h % 360f) + 360f) % 360f) / 360f;
        float sat = Math.max(0.28f, Math.min(0.88f, s));
        float minL = dark ? 0.50f : 0.36f;
        float maxL = dark ? 0.72f : 0.62f;
        float lig = Math.max(minL, Math.min(maxL, l));
        float q = lig < 0.5f ? lig * (1f + sat) : lig + sat - lig * sat;
        float p = 2f * lig - q;
        int rr = Math.round(Math.max(0f, Math.min(1f, hueChannel(p, q, hue + 1f / 3f))) * 255f);
        int gg = Math.round(Math.max(0f, Math.min(1f, hueChannel(p, q, hue))) * 255f);
        int bb = Math.round(Math.max(0f, Math.min(1f, hueChannel(p, q, hue - 1f / 3f))) * 255f);
        return 0xFF000000 | (rr << 16) | (gg << 8) | bb;
    }

    private static float hueChannel(float p, float q, float t) {
        float x = t;
        if (x < 0f) x += 1f;
        if (x > 1f) x -= 1f;
        if (x < 1f / 6f) return p + (q - p) * 6f * x;
        if (x < 0.5f) return q;
        if (x < 2f / 3f) return p + (q - p) * (2f / 3f - x) * 6f;
        return p;
    }

    /** Exact port of Web {@code deriveBranchColor(baseHex, depth, siblingIndex)}. */
    public static int deriveBranchColor(int baseArgb, int depth, int siblingIndex, boolean dark) {
        float[] hsl = argbToHsl(baseArgb);
        float scale = depth > 1 ? 0.65f : 1f;
        float dh = HUE_OFFSETS[Math.abs(siblingIndex) % HUE_OFFSETS.length] * scale;
        float dl = (siblingIndex % 2 == 0 ? 0.04f : -0.04f) + (depth > 1 ? 0.03f : 0f);
        float ds = depth > 1 ? -0.06f : -0.03f;
        return hslToArgb(hsl[0] + dh, hsl[1] + ds, hsl[2] + dl, dark);
    }

    /** Computes {@code branchId -> ARGB} kinship colors for every branch in {@code laneState}. */
    public static Map<String, Integer> buildBranchColors(
            int laneBaseColor, RoadmapModel.LaneState laneState, boolean dark) {
        Map<String, Integer> out = new LinkedHashMap<>();
        if (laneState == null || laneState.branches.isEmpty()) return out;
        Map<String, RoadmapModel.BranchState> byId = new HashMap<>();
        for (RoadmapModel.BranchState bs : laneState.branches) byId.put(bs.id, bs);
        Map<String, Integer> depths = new HashMap<>();
        Map<String, Integer> siblingCounts = new HashMap<>();
        String laneKey = laneState.lane == null ? "" : laneState.lane.id;
        for (RoadmapModel.BranchState bs : laneState.branches) {
            resolve(bs, laneKey, laneBaseColor, dark, byId, out, depths, siblingCounts, new HashSet<>());
        }
        return out;
    }

    private static int resolve(
            RoadmapModel.BranchState bs, String laneId, int laneBaseColor, boolean dark,
            Map<String, RoadmapModel.BranchState> byId, Map<String, Integer> colors,
            Map<String, Integer> depths, Map<String, Integer> siblingCounts, Set<String> visiting) {
        Integer existing = colors.get(bs.id);
        if (existing != null) return existing;
        String parentId = bs.parentId;
        if (parentId == null || parentId.isEmpty() || parentId.equals(laneId)
                || !byId.containsKey(parentId) || !visiting.add(bs.id)) {
            int idx = siblingCounts.getOrDefault(laneId, 0);
            siblingCounts.put(laneId, idx + 1);
            int c = deriveBranchColor(laneBaseColor, 1, idx, dark);
            depths.put(bs.id, 1);
            colors.put(bs.id, c);
            return c;
        }
        RoadmapModel.BranchState parent = byId.get(parentId);
        int parentColor = resolve(parent, laneId, laneBaseColor, dark, byId, colors, depths, siblingCounts, visiting);
        int idx = siblingCounts.getOrDefault(parent.id, 0);
        siblingCounts.put(parent.id, idx + 1);
        int depth = depths.getOrDefault(parent.id, 1) + 1;
        int c = deriveBranchColor(parentColor, depth, idx, dark);
        depths.put(bs.id, depth);
        colors.put(bs.id, c);
        return c;
    }
}
