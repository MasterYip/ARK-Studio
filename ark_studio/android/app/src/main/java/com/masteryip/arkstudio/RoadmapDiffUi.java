/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RectF;
import android.text.TextPaint;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Web-parity proposal diff highlight painting &amp; badge helpers for Android Roadmap (T-0886 / T-0955):
 * green tint for added nodes/lanes in the proposed view; red tint for removed nodes/lanes in the current view.
 */
final class RoadmapDiffUi {
    private RoadmapDiffUi() {}

    static int accentColor(Context c, int diff) {
        return diff == RoadmapProposal.Highlight.ADDED ? Ui.semOk(c) : Ui.semError(c);
    }

    static int pointFill(Context c, int diff) {
        boolean dark = Ui.isDark(c);
        return ColorUtils.blendARGB(Ui.cardColor(c), accentColor(c, diff), dark ? 0.24f : 0.16f);
    }

    static int pointBorder(Context c, int diff) {
        boolean dark = Ui.isDark(c);
        return ColorUtils.setAlphaComponent(accentColor(c, diff), dark ? 190 : 165);
    }

    static int laneFill(Context c, int diff) {
        boolean dark = Ui.isDark(c);
        return ColorUtils.setAlphaComponent(accentColor(c, diff), dark ? 28 : 22);
    }

    static int laneHeaderFill(Context c, int diff) {
        boolean dark = Ui.isDark(c);
        return ColorUtils.setAlphaComponent(accentColor(c, diff), dark ? 44 : 34);
    }

    static int laneHeaderBorder(Context c, int diff) {
        return ColorUtils.setAlphaComponent(accentColor(c, diff), 145);
    }

    static void drawPointHighlight(
            Context c,
            Canvas canvas,
            RectF hit,
            int diff,
            Paint fill,
            Paint stroke,
            TextPaint badgePaint,
            RectF scratch,
            float density) {
        if (diff == RoadmapProposal.Highlight.NONE || hit == null) return;
        float r = 7f * density;
        scratch.set(hit.left + density, hit.top, hit.right - density, hit.bottom);
        fill.setColor(pointFill(c, diff));
        canvas.drawRoundRect(scratch, r, r, fill);
        stroke.setColor(pointBorder(c, diff));
        stroke.setStrokeWidth(1.4f * density);
        canvas.drawRoundRect(scratch, r, r, stroke);

        String glyph = diff == RoadmapProposal.Highlight.ADDED ? "+" : "−";
        float pillR = 6.5f * density;
        float cx = scratch.right - pillR - 2.5f * density;
        float cy = scratch.top + pillR + 2.5f * density;
        fill.setColor(accentColor(c, diff));
        canvas.drawCircle(cx, cy, pillR, fill);
        badgePaint.setColor(android.graphics.Color.WHITE);
        float tw = badgePaint.measureText(glyph);
        float ty = cy - (badgePaint.ascent() + badgePaint.descent()) * 0.5f;
        canvas.drawText(glyph, cx - tw * 0.5f, ty, badgePaint);
    }

    static TextView badgeView(Context c, int diff) {
        if (diff == RoadmapProposal.Highlight.NONE) return null;
        int col = accentColor(c, diff);
        boolean dark = Ui.isDark(c);
        TextView tv = Ui.oneLine(Ui.mediumLabel(
                c,
                c.getString(diff == RoadmapProposal.Highlight.ADDED
                        ? R.string.roadmap_diff_added_badge
                        : R.string.roadmap_diff_removed_badge),
                11f,
                col));
        tv.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(col, dark ? 44 : 26),
                ColorUtils.setAlphaComponent(col, dark ? 140 : 120),
                c,
                999));
        tv.setPadding(Ui.dp(c, 7), Ui.dp(c, 2), Ui.dp(c, 7), Ui.dp(c, 2));
        return tv;
    }

    static void appendLegend(Context c, LinearLayout card, RoadmapProposal.Highlight hl) {
        if (hl == null || hl.isEmpty()) return;
        LinearLayout row = Ui.row(c);
        row.setGravity(Gravity.CENTER_VERTICAL);
        if (hl.hasAdded()) {
            row.addView(legendSwatch(c, RoadmapProposal.Highlight.ADDED, R.string.roadmap_diff_added_legend));
        }
        if (hl.hasRemoved()) {
            row.addView(legendSwatch(c, RoadmapProposal.Highlight.REMOVED, R.string.roadmap_diff_removed_legend));
        }
        card.addView(row, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
    }

    private static LinearLayout legendSwatch(Context c, int diff, int labelRes) {
        LinearLayout item = Ui.row(c);
        item.setGravity(Gravity.CENTER_VERTICAL);
        View box = new View(c);
        box.setBackground(Ui.rounded(pointFill(c, diff), pointBorder(c, diff), c, 3));
        item.addView(box, Ui.margins(c, Ui.dp(c, 13), Ui.dp(c, 10), 0, 0, 5, 0));
        item.addView(
                Ui.oneLine(Ui.label(c, c.getString(labelRes), 11f, accentColor(c, diff), true)),
                Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 0, 10, 0));
        return item;
    }
}
