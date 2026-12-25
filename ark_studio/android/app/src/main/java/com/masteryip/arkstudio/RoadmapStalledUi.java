/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.DashPathEffect;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.text.TextPaint;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Shared visual primitives for Roadmap stalled markers, branch status chips, pause bars,
 * and legend glyphs (T-0899, aligned with web T-0897 {@code c277e505}).
 */
final class RoadmapStalledUi {
    private RoadmapStalledUi() {}

    static int errorFg(Context c) {
        return Ui.semError(c);
    }

    static int badgeFill(Context c) {
        return RoadmapCanvasView.withAlpha(Ui.semError(c), Ui.isDark(c) ? 44 : 26);
    }

    static int badgeBorder(Context c) {
        return RoadmapCanvasView.withAlpha(Ui.semError(c), Ui.isDark(c) ? 120 : 96);
    }

    static int laneTint(Context c) {
        return RoadmapCanvasView.withAlpha(Ui.semError(c), Ui.isDark(c) ? 24 : 13);
    }

    static int tailStroke(Context c) {
        return RoadmapCanvasView.withAlpha(Ui.semError(c), Ui.isDark(c) ? 175 : 155);
    }

    static int pauseBarColor(Context c) {
        return RoadmapCanvasView.withAlpha(Ui.semError(c), Ui.isDark(c) ? 235 : 225);
    }

    static String stalledHint(Context c, int stalledDays, String lastDate) {
        String date = (lastDate == null || lastDate.trim().isEmpty()) ? "—" : lastDate.trim();
        return c.getString(R.string.roadmap_stalled_hint, Math.max(0, stalledDays), date);
    }

    /** Red-tinted capsule badge matching web {@code .rm-stalled-badge}. */
    static TextView stalledBadgeView(Context c, float textSp) {
        TextView tv = Ui.oneLine(Ui.label(c, c.getString(R.string.status_stalled), textSp, errorFg(c), true));
        tv.setGravity(Gravity.CENTER);
        tv.setBackground(Ui.rounded(badgeFill(c), badgeBorder(c), c, 999));
        tv.setPadding(Ui.dp(c, 6), Ui.dp(c, 1), Ui.dp(c, 6), Ui.dp(c, 1));
        return tv;
    }

    /** Appends branch status and/or stalled badge + days hint to a node detail drawer. */
    static void appendDetailStatus(Context c, LinearLayout body, RoadmapModel.LaneState ls,
                                   RoadmapModel.BranchState bs, int hue) {
        if (bs != null) {
            LinearLayout brRow = Ui.row(c);
            brRow.setGravity(Gravity.CENTER_VERTICAL);
            String brLabel = !bs.name.isEmpty() ? bs.name : c.getString(R.string.roadmap_branch_n, bs.track);
            brRow.addView(Ui.oneLine(Ui.label(c, brLabel, 12f, hue, true)),
                    Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            brRow.addView(branchStateView(c, bs.status, bs.stalled), Ui.lp(Ui.WRAP, Ui.WRAP));
            body.addView(brRow, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
            if (!bs.purpose.isEmpty() && !bs.purpose.equals(bs.name)) {
                body.addView(Ui.label(c, bs.purpose, 11.5f, Ui.muted(c), false),
                        Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
            }
            if (bs.stalled) {
                body.addView(Ui.label(c, stalledHint(c, bs.stalledDays, bs.lastDate),
                                11.5f, errorFg(c), false),
                        Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
            }
        } else if (ls != null && ls.stalled) {
            LinearLayout stRow = Ui.row(c);
            stRow.setGravity(Gravity.CENTER_VERTICAL);
            stRow.addView(stalledBadgeView(c, 10f), Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            stRow.addView(Ui.label(c, stalledHint(c, ls.stalledDays, ls.lastDate),
                            11.5f, errorFg(c), false),
                    Ui.lp(0, Ui.WRAP, 1f));
            body.addView(stRow, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }
    }

    /** Compact branch state pill: stalled (red), dropped (red), merged (muted), or active. */
    static TextView branchStateView(Context c, String status, boolean stalled) {
        if (stalled) return stalledBadgeView(c, 10f);
        int textRes;
        int fg;
        int bg;
        int border = 0;
        if ("dropped".equals(status)) {
            textRes = R.string.roadmap_branch_dropped;
            fg = errorFg(c);
            bg = RoadmapCanvasView.withAlpha(fg, Ui.isDark(c) ? 46 : 34);
        } else if ("merged".equals(status)) {
            textRes = R.string.roadmap_branch_merged;
            fg = Ui.muted(c);
            bg = Ui.codeBg(c);
        } else {
            textRes = R.string.roadmap_branch_active;
            fg = Ui.accent(c);
            bg = Ui.accentSoft(c);
        }
        TextView tv = Ui.oneLine(Ui.label(c, c.getString(textRes), 10f, fg, "dropped".equals(status)));
        tv.setGravity(Gravity.CENTER);
        tv.setBackground(Ui.rounded(bg, border, c, 999));
        tv.setPadding(Ui.dp(c, 6), Ui.dp(c, 1), Ui.dp(c, 6), Ui.dp(c, 1));
        return tv;
    }

    /** Draws a compact red-tinted "已停滞 / Stalled" pill onto a Canvas; returns drawn width. */
    static float drawStalledPill(Context c, Canvas canvas, String text, float left, float top,
                                 float maxWidth, TextPaint textPaint, Paint fill, Paint stroke,
                                 RectF tmp, float d) {
        if (text == null || text.isEmpty() || maxWidth <= 8f * d) return 0f;
        float padX = 5f * d;
        float h = 15f * d;
        float tw = textPaint.measureText(text);
        float w = Math.min(maxWidth, tw + padX * 2f);
        tmp.set(left, top, left + w, top + h);
        float r = h * 0.5f;
        fill.setColor(badgeFill(c));
        canvas.drawRoundRect(tmp, r, r, fill);
        stroke.setPathEffect(null);
        stroke.setColor(badgeBorder(c));
        stroke.setStrokeWidth(1f * d);
        canvas.drawRoundRect(tmp, r, r, stroke);
        textPaint.setColor(errorFg(c));
        float tx = left + Math.max(2f * d, (w - tw) * 0.5f);
        float baseline = top + h * 0.5f - (textPaint.ascent() + textPaint.descent()) * 0.5f;
        canvas.drawText(text, tx, baseline, textPaint);
        return w;
    }

    /** Draws a compact branch label pill (dot + name + optional stalled/status tag) on wide canvas. */
    static void drawBranchPill(Context c, Canvas canvas, String name, String stateText,
                               boolean stalled, boolean dropped, int dotColor,
                               float left, float top, float maxWidth,
                               TextPaint namePaint, TextPaint badgePaint,
                               Paint fill, Paint stroke, RectF tmp, float d) {
        if (maxWidth <= 20f * d) return;
        float h = 16f * d;
        float padX = 5f * d;
        float dotR = 2.6f * d;
        float gap = 4f * d;
        String safeName = name == null ? "" : name;
        String safeState = stateText == null ? "" : stateText;
        float stateW = safeState.isEmpty() ? 0f : badgePaint.measureText(safeState) + 8f * d;
        float fixedW = padX * 2f + dotR * 2f + (safeName.isEmpty() ? 0f : gap)
                + (safeState.isEmpty() ? 0f : gap + stateW);
        float availNameW = Math.max(0f, maxWidth - fixedW);
        String drawnName = safeName;
        if (!drawnName.isEmpty() && namePaint.measureText(drawnName) > availNameW) {
            if (availNameW < 14f * d) drawnName = "";
            else {
                int end = namePaint.breakText(drawnName, true, Math.max(0f, availNameW - namePaint.measureText("…")), null);
                drawnName = end > 0 ? drawnName.substring(0, end) + "…" : "";
            }
        }
        float nameW = drawnName.isEmpty() ? 0f : namePaint.measureText(drawnName);
        float totalW = Math.min(maxWidth, padX * 2f + dotR * 2f
                + (drawnName.isEmpty() ? 0f : gap + nameW)
                + (safeState.isEmpty() ? 0f : gap + stateW));
        tmp.set(left, top, left + totalW, top + h);
        float r = h * 0.5f;
        fill.setColor(Ui.cardColor(c));
        canvas.drawRoundRect(tmp, r, r, fill);
        stroke.setPathEffect(null);
        stroke.setColor(stalled ? badgeBorder(c) : Ui.border(c));
        stroke.setStrokeWidth(1f * d);
        canvas.drawRoundRect(tmp, r, r, stroke);

        float cx = left + padX + dotR;
        float cy = top + h * 0.5f;
        fill.setColor(dotColor);
        canvas.drawCircle(cx, cy, dotR, fill);
        float cursor = cx + dotR;
        if (!drawnName.isEmpty()) {
            cursor += gap;
            namePaint.setColor(Ui.text(c));
            float base = cy - (namePaint.ascent() + namePaint.descent()) * 0.5f;
            canvas.drawText(drawnName, cursor, base, namePaint);
            cursor += nameW;
        }
        if (!safeState.isEmpty()) {
            cursor += gap;
            float sh = 12.5f * d;
            float st = top + (h - sh) * 0.5f;
            tmp.set(cursor, st, cursor + stateW, st + sh);
            int fg = (stalled || dropped) ? errorFg(c) : Ui.muted(c);
            int bg = stalled ? badgeFill(c)
                    : (dropped ? RoadmapCanvasView.withAlpha(fg, Ui.isDark(c) ? 44 : 30) : Ui.codeBg(c));
            fill.setColor(bg);
            canvas.drawRoundRect(tmp, sh * 0.5f, sh * 0.5f, fill);
            if (stalled) {
                stroke.setColor(badgeBorder(c));
                stroke.setStrokeWidth(0.8f * d);
                canvas.drawRoundRect(tmp, sh * 0.5f, sh * 0.5f, stroke);
            }
            badgePaint.setColor(fg);
            float bw = badgePaint.measureText(safeState);
            float base = st + sh * 0.5f - (badgePaint.ascent() + badgePaint.descent()) * 0.5f;
            canvas.drawText(safeState, cursor + (stateW - bw) * 0.5f, base, badgePaint);
        }
    }

    /** Draws double vertical pause bars ({@code ||}) matching web {@code .rm-stalled-bar}. */
    static void drawPauseBars(Context c, Canvas canvas, float cx, float cy, boolean isBranch,
                              Paint stroke, float d) {
        float halfH = (isBranch ? 4.3f : 5.6f) * d;
        float halfGap = (isBranch ? 2.0f : 2.5f) * d;
        stroke.setPathEffect(null);
        stroke.setColor(pauseBarColor(c));
        stroke.setStrokeWidth((isBranch ? 2.0f : 2.4f) * d);
        stroke.setStrokeCap(Paint.Cap.ROUND);
        canvas.drawLine(cx - halfGap, cy - halfH, cx - halfGap, cy + halfH, stroke);
        canvas.drawLine(cx + halfGap, cy - halfH, cx + halfGap, cy + halfH, stroke);
    }

    /** Legend glyph view supporting milestone kinds, faint/branch dashes, and stalled pause bars. */
    static final class MarkerGlyphView extends View {
        private final String kind;
        private final int tint;
        private final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Paint stroke = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Path path = new Path();

        MarkerGlyphView(Context c, String kind, int tint) {
            super(c);
            this.kind = kind;
            this.tint = tint;
            fill.setStyle(Paint.Style.FILL);
            stroke.setStyle(Paint.Style.STROKE);
            stroke.setStrokeCap(Paint.Cap.ROUND);
            stroke.setStrokeJoin(Paint.Join.ROUND);
        }

        @Override
        protected void onDraw(Canvas canvas) {
            float cx = getWidth() * 0.5f, cy = getHeight() * 0.5f;
            float d = getResources().getDisplayMetrics().density;
            stroke.setPathEffect(null);
            if ("faint".equals(kind)) {
                stroke.setColor(RoadmapCanvasView.withAlpha(tint, 130));
                stroke.setStrokeWidth(2.2f * d);
                stroke.setPathEffect(new DashPathEffect(new float[]{3.5f * d, 2.5f * d}, 0f));
                canvas.drawLine(1.5f * d, cy, getWidth() - 1.5f * d, cy, stroke);
                return;
            }
            if ("active_branch".equals(kind)) {
                stroke.setColor(RoadmapCanvasView.withAlpha(tint, 200));
                stroke.setStrokeWidth(2.2f * d);
                stroke.setPathEffect(new DashPathEffect(new float[]{4f * d, 3f * d}, 0f));
                canvas.drawLine(1.5f * d, cy, getWidth() - 1.5f * d, cy, stroke);
                return;
            }
            if ("stalled".equals(kind)) {
                stroke.setColor(tailStroke(getContext()));
                stroke.setStrokeWidth(2.2f * d);
                stroke.setPathEffect(new DashPathEffect(new float[]{3.8f * d, 2.6f * d}, 0f));
                float barCenter = getWidth() - 4.2f * d;
                canvas.drawLine(1.2f * d, cy, Math.max(2f * d, barCenter - 4f * d), cy, stroke);
                drawPauseBars(getContext(), canvas, barCenter, cy, true, stroke, d);
                return;
            }
            RoadmapCanvasView.drawMarker(canvas, fill, stroke, path, kind, cx, cy, d, 0.72f,
                    tint, Ui.cardColor(getContext()), Ui.semError(getContext()));
        }
    }
}
