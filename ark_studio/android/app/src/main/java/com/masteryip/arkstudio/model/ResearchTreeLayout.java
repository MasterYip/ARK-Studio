/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Pure geometry and tree-guide layout rules for Research Lines and Topic trees (T-0859).
 *
 * <p>Guarantees two invariants across all Android tree lists:
 * <ol>
 *   <li>Every row reserves a fixed-width disclosure/marker slot ({@link #SLOT_WIDTH_DP}) whether
 *       or not it has children, so same-depth titles always align strictly on the same X axis.
 *   <li>Every nesting level advances by {@link #INDENT_STEP_DP}, so every child title starts
 *       strictly to the right of its parent and vertical guide lines descend cleanly from each
 *       parent's disclosure chevron center.
 * </ol>
 */
public final class ResearchTreeLayout {
    public static final int MAX_VISUAL_DEPTH = 5;
    public static final float BASE_START_DP = 4f;
    public static final float INDENT_STEP_DP = 20f;
    public static final float SLOT_WIDTH_DP = 28f;

    private ResearchTreeLayout() {}

    /** Visible row input passed to {@link #buildVisibleSpecs}. */
    public static final class VisibleInput {
        public final int fullIndex;
        public final int depth;
        public final boolean hasChildren;
        public final boolean folded;

        public VisibleInput(int fullIndex, int depth, boolean hasChildren, boolean folded) {
            this.fullIndex = fullIndex;
            this.depth = Math.max(0, depth);
            this.hasChildren = hasChildren;
            this.folded = folded;
        }
    }

    /** Computed visual and tree-connector spec for a single visible row. */
    public static final class RowSpec {
        public final int visibleIndex;
        public final int fullIndex;
        public final int depth;
        public final int visualDepth;
        public final boolean hasChildren;
        public final boolean folded;
        public final boolean hasVisibleChildren;
        public final boolean isLastSibling;
        public final boolean[] ancestorHasNext;
        public final int directChildCount;
        public final int descendantCount;
        public final boolean isGroupStart;

        RowSpec(
                int visibleIndex,
                int fullIndex,
                int depth,
                int visualDepth,
                boolean hasChildren,
                boolean folded,
                boolean hasVisibleChildren,
                boolean isLastSibling,
                boolean[] ancestorHasNext,
                int directChildCount,
                int descendantCount,
                boolean isGroupStart) {
            this.visibleIndex = visibleIndex;
            this.fullIndex = fullIndex;
            this.depth = depth;
            this.visualDepth = visualDepth;
            this.hasChildren = hasChildren;
            this.folded = folded;
            this.hasVisibleChildren = hasVisibleChildren;
            this.isLastSibling = isLastSibling;
            this.ancestorHasNext = ancestorHasNext;
            this.directChildCount = directChildCount;
            this.descendantCount = descendantCount;
            this.isGroupStart = isGroupStart;
        }
    }

    public static int clampVisualDepth(int depth) {
        if (depth <= 0) return 0;
        return Math.min(depth, MAX_VISUAL_DEPTH);
    }

    /** Left edge of the fixed disclosure/marker slot for a given depth. */
    public static float slotStartDp(int depth) {
        return BASE_START_DP + clampVisualDepth(depth) * INDENT_STEP_DP;
    }

    /** Center X of the disclosure chevron / leaf dot (and of the vertical guide column for this depth). */
    public static float slotCenterDp(int depth) {
        return slotStartDp(depth) + SLOT_WIDTH_DP * 0.5f;
    }

    /** Left edge where row text content starts (strictly identical for parent & leaf at the same depth). */
    public static float contentStartDp(int depth) {
        return slotStartDp(depth) + SLOT_WIDTH_DP;
    }

    /** Total width of the left tree-guide + disclosure rail view for a row at this depth. */
    public static float railWidthDp(int depth) {
        return contentStartDp(depth);
    }

    /** Title font size in sp, tapering gently with depth for visual hierarchy. */
    public static float titleSizeSp(int depth) {
        int d = Math.max(0, depth);
        if (d == 0) return 14.5f;
        if (d == 1) return 13.5f;
        return 13f;
    }

    /** Top-level research lines use medium weight so family headers anchor the eye. */
    public static boolean isTitleMediumWeight(int depth) {
        return depth <= 0;
    }

    /** Vertical row padding in dp. */
    public static int verticalPaddingDp(int depth) {
        int d = Math.max(0, depth);
        if (d == 0) return 7;
        if (d == 1) return 5;
        return 4;
    }

    /** Minimum row height in dp (keeps touch targets comfortable while tightening deep leaves). */
    public static int minRowHeightDp(int depth) {
        int d = Math.max(0, depth);
        if (d == 0) return 48;
        if (d == 1) return 42;
        return 38;
    }

    /**
     * Counts all descendant rows for each entry in a full pre-order depth list (before fold/search filtering).
     */
    public static int[] computeDescendantCounts(int[] fullDepths) {
        if (fullDepths == null || fullDepths.length == 0) return new int[0];
        int n = fullDepths.length;
        int[] counts = new int[n];
        for (int i = 0; i < n; i++) {
            int d = fullDepths[i];
            int desc = 0;
            for (int j = i + 1; j < n && fullDepths[j] > d; j++) {
                desc++;
            }
            counts[i] = desc;
        }
        return counts;
    }

    /**
     * Counts direct children (depth == parent + 1) for each entry in a full pre-order depth list.
     */
    public static int[] computeDirectChildCounts(int[] fullDepths) {
        if (fullDepths == null || fullDepths.length == 0) return new int[0];
        int n = fullDepths.length;
        int[] counts = new int[n];
        for (int i = 0; i < n; i++) {
            int d = fullDepths[i];
            int direct = 0;
            for (int j = i + 1; j < n && fullDepths[j] > d; j++) {
                if (fullDepths[j] == d + 1) direct++;
            }
            counts[i] = direct;
        }
        return counts;
    }

    /**
     * Builds visual tree-guide specs for a filtered/folded list of visible rows.
     *
     * @param visible rows currently displayed in order
     * @param fullDescendantCounts optional precomputed descendant counts indexed by {@code fullIndex}
     * @param fullDirectChildCounts optional precomputed direct-child counts indexed by {@code fullIndex}
     * @param flatSearch true when search filtering may omit intermediate parents (renders flat without dangling guides)
     */
    public static List<RowSpec> buildVisibleSpecs(
            List<VisibleInput> visible,
            int[] fullDescendantCounts,
            int[] fullDirectChildCounts,
            boolean flatSearch) {
        if (visible == null || visible.isEmpty()) return Collections.emptyList();
        int n = visible.size();
        List<RowSpec> out = new ArrayList<>(n);
        for (int i = 0; i < n; i++) {
            VisibleInput cur = visible.get(i);
            int d = flatSearch ? 0 : cur.depth;
            int vd = clampVisualDepth(d);

            boolean hasVisChildren = false;
            if (!flatSearch && cur.hasChildren && !cur.folded && i + 1 < n) {
                hasVisChildren = visible.get(i + 1).depth > cur.depth;
            }

            boolean isLast = true;
            if (!flatSearch && d > 0) {
                for (int j = i + 1; j < n; j++) {
                    int jd = visible.get(j).depth;
                    if (jd < d) break;
                    if (jd == d) {
                        isLast = false;
                        break;
                    }
                }
            }

            // Column col (0 <= col <= vd - 2) carries a vertical pass-through line iff the
            // ancestor at depth (col + 1) has a later sibling before returning to depth <= col.
            boolean[] ancNext = new boolean[Math.max(0, vd - 1)];
            if (!flatSearch && vd >= 2) {
                for (int col = 0; col < vd - 1; col++) {
                    int targetDepth = col + 1;
                    boolean more = false;
                    for (int j = i + 1; j < n; j++) {
                        int jd = visible.get(j).depth;
                        if (jd <= col) break;
                        if (jd == targetDepth) {
                            more = true;
                            break;
                        }
                    }
                    ancNext[col] = more;
                }
            }

            int desc = 0;
            if (fullDescendantCounts != null
                    && cur.fullIndex >= 0
                    && cur.fullIndex < fullDescendantCounts.length) {
                desc = fullDescendantCounts[cur.fullIndex];
            }
            int direct = 0;
            if (fullDirectChildCounts != null
                    && cur.fullIndex >= 0
                    && cur.fullIndex < fullDirectChildCounts.length) {
                direct = fullDirectChildCounts[cur.fullIndex];
            }

            boolean isGroupStart = i > 0 && d == 0;
            out.add(
                    new RowSpec(
                            i,
                            cur.fullIndex,
                            d,
                            vd,
                            cur.hasChildren && !flatSearch,
                            cur.folded,
                            hasVisChildren,
                            isLast,
                            ancNext,
                            direct,
                            desc,
                            isGroupStart));
        }
        return out;
    }
}
