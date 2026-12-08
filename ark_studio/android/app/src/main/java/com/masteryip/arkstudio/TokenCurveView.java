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
import android.view.View;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;

/**
 * Custom Canvas chart drawing multi-session colored token curves with a subtle dashed aggregate
 * reference line and endpoint/peak dots (T-0257 Phase 2).
 */
final class TokenCurveView extends View {
    private final HomePulseModel.TokenSeries series;
    private final Paint gridPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint totalPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint linePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint fillPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint dotPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path path = new Path();
    private final Path area = new Path();
    private final boolean dark;

    TokenCurveView(Context c, HomePulseModel.TokenSeries series) {
        super(c);
        this.series = series;
        this.dark = Ui.isDark(c);

        gridPaint.setColor(ColorUtils.setAlphaComponent(Ui.border(c), dark ? 150 : 180));
        gridPaint.setStrokeWidth(Math.max(1f, Ui.dp(c, 0.7f)));
        gridPaint.setStyle(Paint.Style.STROKE);

        totalPaint.setColor(ColorUtils.setAlphaComponent(Ui.muted(c), dark ? 140 : 120));
        totalPaint.setStrokeWidth(Ui.dp(c, 1.3f));
        totalPaint.setStyle(Paint.Style.STROKE);
        totalPaint.setPathEffect(new DashPathEffect(new float[]{Ui.dp(c, 4), Ui.dp(c, 3)}, 0));

        linePaint.setStrokeWidth(Ui.dp(c, 2));
        linePaint.setStyle(Paint.Style.STROKE);
        linePaint.setStrokeCap(Paint.Cap.ROUND);
        linePaint.setStrokeJoin(Paint.Join.ROUND);

        fillPaint.setStyle(Paint.Style.FILL);
        dotPaint.setStyle(Paint.Style.FILL);
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int desiredH = Ui.dp(getContext(), 92);
        int w = resolveSize(Ui.dp(getContext(), 280), widthMeasureSpec);
        int h = resolveSize(desiredH, heightMeasureSpec);
        setMeasuredDimension(w, h);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (series == null) return;
        float w = getWidth();
        float h = getHeight();
        float padX = Ui.dp(getContext(), 8);
        float padY = Ui.dp(getContext(), 10);
        float innerW = Math.max(1f, w - padX * 2f);
        float innerH = Math.max(1f, h - padY * 2f);
        float bottom = h - padY;

        // Subtle horizontal grid lines (25%, 50%, 75%, bottom)
        for (int i = 0; i <= 3; i++) {
            float y = padY + (innerH * i / 3f);
            canvas.drawLine(padX, y, w - padX, y, gridPaint);
        }

        long peak = Math.max(1L, series.peakBucket());

        // Subtle dashed aggregate reference curve when total buckets exist
        if (series.buckets.length > 0) {
            drawSeries(canvas, series.buckets, peak, padX, padY, innerW, innerH, bottom, totalPaint, false, 0);
        }

        List<HomePulseModel.TokenSessionSeries> sessions = series.sessions;
        int limit = Math.min(6, sessions.size());
        if (limit == 0 && series.buckets.length > 0) {
            int color = HomePulseModel.seriesColor(0, dark);
            linePaint.setColor(color);
            drawSeries(canvas, series.buckets, peak, padX, padY, innerW, innerH, bottom, linePaint, true, color);
            return;
        }
        boolean showArea = limit == 1;
        for (int i = limit - 1; i >= 0; i--) {
            HomePulseModel.TokenSessionSeries s = sessions.get(i);
            if (s.buckets.length == 0) continue;
            int color = HomePulseModel.seriesColor(s.colorIndex, dark);
            linePaint.setColor(color);
            drawSeries(canvas, s.buckets, peak, padX, padY, innerW, innerH, bottom, linePaint, showArea, color);
        }
    }

    private void drawSeries(
            Canvas canvas, long[] buckets, long peak,
            float padX, float padY, float innerW, float innerH, float bottom,
            Paint stroke, boolean fillArea, int dotColor) {
        int n = buckets.length;
        if (n == 0) return;
        path.reset();
        area.reset();

        float step = n > 1 ? innerW / (n - 1) : 0f;
        float lastX = padX;
        float lastY = bottom;
        int peakIdx = -1;
        long peakVal = 0L;

        for (int i = 0; i < n; i++) {
            float x = n == 1 ? (padX + innerW * 0.5f) : (padX + i * step);
            float y = bottom - (buckets[i] / (float) peak) * innerH;
            if (i == 0) {
                path.moveTo(x, y);
                area.moveTo(x, bottom);
                area.lineTo(x, y);
            } else {
                float prevX = padX + (i - 1) * step;
                float prevY = bottom - (buckets[i - 1] / (float) peak) * innerH;
                float midX = (prevX + x) * 0.5f;
                path.cubicTo(midX, prevY, midX, y, x, y);
                area.cubicTo(midX, prevY, midX, y, x, y);
            }
            if (buckets[i] > peakVal) {
                peakVal = buckets[i];
                peakIdx = i;
            }
            lastX = x;
            lastY = y;
        }
        if (n == 1) {
            path.moveTo(padX, lastY);
            path.lineTo(padX + innerW, lastY);
        }
        if (fillArea && n > 1) {
            area.lineTo(lastX, bottom);
            area.close();
            fillPaint.setColor(ColorUtils.setAlphaComponent(dotColor, dark ? 44 : 30));
            canvas.drawPath(area, fillPaint);
        }
        canvas.drawPath(path, stroke);

        if (dotColor != 0) {
            dotPaint.setColor(dotColor);
            float r = Ui.dp(getContext(), 2.8f);
            if (peakIdx >= 0 && peakVal > 0L) {
                float px = n == 1 ? (padX + innerW * 0.5f) : (padX + peakIdx * step);
                float py = bottom - (peakVal / (float) peak) * innerH;
                canvas.drawCircle(px, py, r, dotPaint);
            }
            if (buckets[n - 1] > 0L) {
                canvas.drawCircle(lastX, lastY, r, dotPaint);
            }
        }
    }
}
