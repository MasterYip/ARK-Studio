/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.text.TextUtils;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

import com.masteryip.arkstudio.model.feed.FeedResearchLines;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;

/**
 * T-0583 / T-0999: research-line pill shown on reading-feed cards, decision/history/bookmark/needs
 * cards, and the article meta strip. Accent colours follow the day/night palette; long-press
 * lists every line, a tap behaves like tapping the card.
 */
final class FeedLinePill {
    private FeedLinePill() {}

    /** Compact card pill, or {@code null} when the item has no research line. */
    static TextView card(Context c, List<String> lines, Runnable onTap) {
        TextView tv = build(c, lines, 10.5f, 4, 5.5f, 1.5f);
        if (tv != null && onTap != null) Ui.clickable(tv, com.masteryip.arkstudio.ui.Async.click(onTap));
        return tv;
    }

    /** Attaches a compact card pill to {@code row} when {@code lines} is non-empty. */
    static TextView attachCard(Context c, LinearLayout row, List<String> lines,
                               Runnable onTap, int marginStartDp, int marginEndDp) {
        TextView tv = card(c, lines, onTap);
        if (tv != null && row != null) {
            row.addView(tv, Ui.margins(c, Ui.WRAP, Ui.WRAP, marginStartDp, 0, marginEndDp, 0));
        }
        return tv;
    }

    /** Article meta-strip chip (same metrics as the detail page's other meta chips). */
    static TextView detail(Context c, List<String> lines) {
        return build(c, lines, 11.5f, 6, 7f, 2.5f);
    }

    private static TextView build(Context c, List<String> lines, float sp, int radius, float padH, float padV) {
        String label = FeedResearchLines.pillLabel(lines);
        if (label.isEmpty()) return null;
        TextView tv = Ui.oneLine(Ui.label(c, label, sp, Ui.accent(c), true));
        tv.setMaxWidth(Ui.dp(c, 180));
        tv.setEllipsize(TextUtils.TruncateAt.MIDDLE);
        tv.setBackground(Ui.rounded(Ui.accentSoft(c), 0, c, radius));
        tv.setPadding(Ui.dp(c, padH), Ui.dp(c, padV), Ui.dp(c, padH), Ui.dp(c, padV));
        String all = TextUtils.join("\n", lines);
        tv.setContentDescription(c.getString(R.string.feed_line_pill_desc, all));
        tv.setOnLongClickListener(v -> {
            Toast.makeText(c, c.getString(R.string.feed_line_pill_all, all), Toast.LENGTH_LONG).show();
            return true;
        });
        return tv;
    }
}
