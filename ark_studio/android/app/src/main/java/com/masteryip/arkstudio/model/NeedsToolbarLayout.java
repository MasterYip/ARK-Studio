/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.List;

/**
 * Width-aware display rules for Needs You toolbars and card actions.
 *
 * <p>When horizontal space is tight (portrait phones), verbose text buttons switch to crisp
 * icon-first controls so the toolbar stays compact and scannable while keeping full labels when
 * width permits.</p>
 */
public final class NeedsToolbarLayout {
    public enum KindDisplayMode {
        /** Show icon, full text label, and count on every tab. */
        FULL,
        /** Show icon + label + count on the selected tab, and icon + count on inactive tabs. */
        ACTIVE_LABEL_ONLY,
        /** Show icon + count on every tab. */
        ICON_ONLY
    }

    public static final class KindTab {
        public final String label;
        public final int count;
        public final boolean selected;

        public KindTab(String label, int count, boolean selected) {
            this.label = label == null ? "" : label;
            this.count = Math.max(0, count);
            this.selected = selected;
        }
    }

    private static final int COMPACT_LINE_ACTION_THRESHOLD_DP = 440;
    private static final int COMPACT_SECTION_HEADER_THRESHOLD_DP = 300;
    private static final int ACTIVE_LABEL_GRACE_DP = 24;

    private NeedsToolbarLayout() {
    }

    /** Estimates usable inner width (dp) for {@code NeedsList} inside Home or Research. */
    public static int availableListWidthDp(int screenWidthDp, boolean homeContext) {
        int width = Math.max(240, screenWidthDp);
        if (homeContext) {
            if (width >= 760) {
                // HomePage splits into a 3:2 two-pane row above 760dp (24dp outer + 12dp gutter,
                // plus 28dp card padding inside the work pane).
                return Math.max(240, (int) Math.floor((width - 36) * 0.6f) - 28);
            }
            // Outer horizontal padding (24dp) + inbox card horizontal padding (28dp).
            return Math.max(240, width - 52);
        }
        return Math.max(240, width - 24);
    }

    /** Estimates usable inner width (dp) inside a Needs card. */
    public static int availableCardWidthDp(int screenWidthDp, boolean homeContext) {
        return Math.max(220, availableListWidthDp(screenWidthDp, homeContext) - 28);
    }

    /** Estimates rendered text width in dp for 12.5-13sp UI labels, accounting for CJK glyphs. */
    public static int estimateTextWidthDp(String text) {
        if (text == null || text.isEmpty()) return 0;
        float width = 0f;
        for (int i = 0; i < text.length(); i++) {
            char ch = text.charAt(i);
            if (isWideGlyph(ch)) {
                width += 13.2f;
            } else if (ch == ' ') {
                width += 4.0f;
            } else if (Character.isDigit(ch)) {
                width += 7.4f;
            } else if (Character.isUpperCase(ch) || ch == 'W' || ch == 'M' || ch == 'm' || ch == 'w') {
                width += 8.2f;
            } else {
                width += 6.8f;
            }
        }
        return (int) Math.ceil(width);
    }

    private static boolean isWideGlyph(char ch) {
        return (ch >= 0x2E80 && ch <= 0x9FFF)
                || (ch >= 0xAC00 && ch <= 0xD7AF)
                || (ch >= 0xF900 && ch <= 0xFAFF)
                || (ch >= 0xFF00 && ch <= 0xFFEF);
    }

    /** Estimates width in dp of one rounded toolbar pill button. */
    public static int estimatePillWidthDp(String text, boolean hasIcon) {
        if (text == null || text.isEmpty()) return 38;
        int iconPart = hasIcon ? 21 : 0; // 16dp icon + 5dp gap
        int horizontalPad = hasIcon ? 16 : 20;
        return Math.max(38, iconPart + estimateTextWidthDp(text) + horizontalPad);
    }

    /** Picks full-text, active-label-only, or icon+count mode for the category kind strip. */
    public static KindDisplayMode kindDisplayMode(int availableWidthDp, List<KindTab> tabs) {
        if (tabs == null || tabs.isEmpty()) return KindDisplayMode.FULL;
        int fullWidth = 0;
        int activeOnlyWidth = 0;
        for (KindTab tab : tabs) {
            String fullText = tab.label + " " + tab.count;
            String countText = String.valueOf(tab.count);
            int fullPill = estimatePillWidthDp(fullText, true) + 4;
            int compactPill = estimatePillWidthDp(countText, true) + 4;
            fullWidth += fullPill;
            activeOnlyWidth += tab.selected ? fullPill : compactPill;
        }
        if (fullWidth <= availableWidthDp) return KindDisplayMode.FULL;
        if (activeOnlyWidth <= availableWidthDp + ACTIVE_LABEL_GRACE_DP) {
            return KindDisplayMode.ACTIVE_LABEL_ONLY;
        }
        return KindDisplayMode.ICON_ONLY;
    }

    /** Returns true when the combined facets/group-mode/fold toolbar should use compact icons. */
    public static boolean useCompactControls(int availableWidthDp, List<String> labels, int dividerCount) {
        if (labels == null || labels.isEmpty()) return false;
        int fullWidth = Math.max(0, dividerCount) * 11;
        for (String label : labels) {
            fullWidth += estimatePillWidthDp(label, true) + 4;
        }
        return fullWidth > availableWidthDp;
    }

    /** Returns true when a research-line heading should replace "View line"/"Sort lines" with an icon. */
    public static boolean useCompactLineAction(int availableWidthDp) {
        return availableWidthDp < COMPACT_LINE_ACTION_THRESHOLD_DP;
    }

    /** Returns true when the top "Needs you" header should replace "View all" with an icon. */
    public static boolean useCompactSectionHeaderAction(int availableWidthDp) {
        return availableWidthDp < COMPACT_SECTION_HEADER_THRESHOLD_DP;
    }

    /**
     * Returns true when card action buttons (e.g. Accept / Send back / Comment / Open) do not fit
     * with full text on a single row and should keep text on the primary action while converting
     * secondary actions to crisp icon buttons.
     */
    public static boolean useCompactCardActions(int cardWidthDp, List<String> actionLabels) {
        if (actionLabels == null || actionLabels.size() <= 1) return false;
        int maxPillWidth = 0;
        for (String label : actionLabels) {
            maxPillWidth = Math.max(maxPillWidth, estimatePillWidthDp(label, true));
        }
        int equalRowWidth = maxPillWidth * actionLabels.size() + (actionLabels.size() - 1) * 6;
        return equalRowWidth > cardWidthDp;
    }
}
