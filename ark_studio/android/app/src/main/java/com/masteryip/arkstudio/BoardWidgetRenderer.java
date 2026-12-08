/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.DashPathEffect;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.graphics.Shader;

import com.masteryip.arkstudio.model.BoardWidgetModel;
import com.masteryip.arkstudio.ui.Ui;
import com.masteryip.arkstudio.model.HomePulseModel;

/**
 * High-DPI native {@link Canvas} renderer for the Home Screen Board AppWidget:
 * <ul>
 *   <li>Adaptive Fritsch-Carlson monotone Hermite cubic spline curve with dynamic safe insets
 *       and +12% top headroom (zero clipping, zero occlusion).</li>
 *   <li>15-cell capsule segmented swimlane bars.</li>
 *   <li>Rounded progress bars for GPU compute &amp; VRAM telemetry.</li>
 * </ul>
 * Dark palette follows {@code D-0145} (#631): lowered-luminance V8 sapphire-obsidian glass with
 * blue saturation scaled to ~60% ({@code #7FA8DB} primary curve, {@code #A9C7EA} grid/rim).
 */
final class BoardWidgetRenderer {
    // Original R1 V8 Frosted Glass luminous palette & Light ARK Porcelain
    private static final int CURVE_PRIMARY_DARK = 0xFF60A5FA;
    private static final int CURVE_PRIMARY_LIGHT = 0xFF2563EB;
    private static final int CURVE_PEAK_CORE_DARK = 0xFFEFF6FF;
    private static final int CURVE_SECONDARY_DARK = 0xFF34D399;
    private static final int CURVE_SECONDARY_LIGHT = 0xFF059669;
    private static final int CURVE_TERTIARY_DARK = 0xFFC4B5FD;
    private static final int CURVE_TERTIARY_LIGHT = 0xFF7C3AED;
    private static final int CURVE_END_FILL_DARK = 0xFF0F172A;

    private BoardWidgetRenderer() {}

    static boolean isDarkMode(Context c) {
        if (c == null) return false;
        int mask = c.getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK;
        return mask == Configuration.UI_MODE_NIGHT_YES;
    }

    static Bitmap renderAdaptiveCurve(
            Context c,
            BoardWidgetModel.Snapshot snap,
            int widthDp,
            int heightDp,
            boolean multiSeries,
            boolean showGrid) {
        boolean dark = isDarkMode(c);
        float d = Math.max(1.5f, Math.min(3.0f, c.getResources().getDisplayMetrics().density));
        int w = Math.max(60, Math.round(widthDp * d));
        int h = Math.max(24, Math.round(heightDp * d));
        Bitmap bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888);
        Canvas canvas = new Canvas(bmp);

        float padX = Math.max(5f * d, w * 0.032f);
        float padTop = Math.max(7f * d, h * 0.13f);
        boolean drawAxisLabels = showGrid && heightDp >= 58;
        float padBottom = drawAxisLabels
                ? Math.max(13f * d, h * 0.17f)
                : Math.max(5f * d, h * 0.12f);
        float innerW = Math.max(10f, w - padX * 2f);
        float innerH = Math.max(10f, h - padTop - padBottom);

        if (showGrid) {
            Paint gridPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
            gridPaint.setStyle(Paint.Style.STROKE);
            gridPaint.setStrokeWidth(0.8f * d);
            gridPaint.setColor(dark ? 0x20A9C7EA : 0x2264748B);
            gridPaint.setPathEffect(new DashPathEffect(new float[]{2.5f * d, 3.5f * d}, 0f));
            float y1 = padTop + innerH * 0.28f;
            float y2 = padTop + innerH * 0.64f;
            canvas.drawLine(padX, y1, w - padX, y1, gridPaint);
            canvas.drawLine(padX, y2, w - padX, y2, gridPaint);

            Paint basePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
            basePaint.setStyle(Paint.Style.STROKE);
            basePaint.setStrokeWidth(0.85f * d);
            basePaint.setColor(dark ? 0x34A9C7EA : 0x3664748B);
            float base = padTop + innerH;
            canvas.drawLine(padX, base, w - padX, base, basePaint);

            if (drawAxisLabels) {
                Paint axisPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
                axisPaint.setColor(dark ? 0x8C94A3B8 : 0x9964748B);
                axisPaint.setTextSize(7.5f * d);
                float labelY = h - 2.2f * d;
                axisPaint.setTextAlign(Paint.Align.LEFT);
                canvas.drawText("-60m", padX, labelY, axisPaint);
                axisPaint.setTextAlign(Paint.Align.CENTER);
                canvas.drawText("-30m", padX + innerW * 0.5f, labelY, axisPaint);
                axisPaint.setTextAlign(Paint.Align.RIGHT);
                String nowLabel = c.getString(R.string.widget_curve_now);
                canvas.drawText(nowLabel, w - padX, labelY, axisPaint);
            }
        }

        long[] primary = (snap != null && snap.tokenBuckets.length > 0)
                ? snap.tokenBuckets : new long[0];
        if (primary.length == 0 && snap != null && !snap.topAgents.isEmpty()
                && snap.topAgents.get(0).buckets.length > 0) {
            primary = snap.topAgents.get(0).buckets;
        }

        long maxVal = 0L;
        for (long v : primary) if (v > maxVal) maxVal = v;
        if (multiSeries && snap != null) {
            for (int i = 0; i < Math.min(2, snap.topAgents.size()); i++) {
                for (long v : snap.topAgents.get(i).buckets) if (v > maxVal) maxVal = v;
            }
        }

        int primaryColor = dark ? CURVE_PRIMARY_DARK : CURVE_PRIMARY_LIGHT;
        if (primary.length < 2 || maxVal <= 0L) {
            // Flat calm baseline when idle/no recent traffic
            Paint idlePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
            idlePaint.setStyle(Paint.Style.STROKE);
            idlePaint.setStrokeWidth(1.6f * d);
            idlePaint.setStrokeCap(Paint.Cap.ROUND);
            idlePaint.setColor(dark ? 0x557FA8DB : 0x44436EC0);
            float y = padTop + innerH - 1.5f * d;
            canvas.drawLine(padX, y, w - padX, y, idlePaint);
            return bmp;
        }

        float yMax = Math.max(1f, maxVal * 1.12f);

        // Optional secondary/tertiary session curves underneath primary
        if (multiSeries && snap != null) {
            if (snap.topAgents.size() >= 2 && heightDp >= 48) {
                long[] s3 = snap.topAgents.get(1).buckets;
                if (hasAnyTraffic(s3)) {
                    drawSeriesStroke(canvas, s3, padX, padTop, innerW, innerH, yMax,
                            dark ? CURVE_TERTIARY_DARK : CURVE_TERTIARY_LIGHT, 1.05f * d, 165);
                }
            }
            if (snap.topAgents.size() >= 1) {
                long[] s2 = snap.topAgents.get(0).buckets;
                if (hasAnyTraffic(s2) && !sameValues(s2, primary)) {
                    drawSeriesStroke(canvas, s2, padX, padTop, innerW, innerH, yMax,
                            dark ? CURVE_SECONDARY_DARK : CURVE_SECONDARY_LIGHT, 1.25f * d, 200);
                }
            }
        }

        // Primary curve + vertical area gradient
        float[] xs = new float[primary.length];
        float[] ys = new float[primary.length];
        int peakIdx = 0;
        for (int i = 0; i < primary.length; i++) {
            xs[i] = padX + (i / (float) (primary.length - 1)) * innerW;
            ys[i] = padTop + innerH - (Math.max(0L, primary[i]) / yMax) * innerH;
            if (primary[i] > primary[peakIdx]) peakIdx = i;
        }
        Path linePath = buildSplinePath(xs, ys, padTop, padTop + innerH);
        Path areaPath = new Path(linePath);
        areaPath.lineTo(xs[xs.length - 1], padTop + innerH);
        areaPath.lineTo(xs[0], padTop + innerH);
        areaPath.close();

        int fillTop = (dark ? 0x52000000 : 0x33000000) | (primaryColor & 0x00FFFFFF);
        int fillBot = 0x04000000 | (primaryColor & 0x00FFFFFF);
        Paint areaPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        areaPaint.setStyle(Paint.Style.FILL);
        areaPaint.setShader(new LinearGradient(0f, padTop, 0f, padTop + innerH,
                fillTop, fillBot, Shader.TileMode.CLAMP));
        canvas.drawPath(areaPath, areaPaint);

        Paint strokePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        strokePaint.setStyle(Paint.Style.STROKE);
        strokePaint.setStrokeCap(Paint.Cap.ROUND);
        strokePaint.setStrokeJoin(Paint.Join.ROUND);
        strokePaint.setStrokeWidth((heightDp >= 58 ? 1.85f : 1.65f) * d);
        strokePaint.setColor(primaryColor);
        canvas.drawPath(linePath, strokePaint);

        // Peak glowing halo + dot
        Paint haloPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        haloPaint.setStyle(Paint.Style.FILL);
        haloPaint.setColor(0x3D000000 | (primaryColor & 0x00FFFFFF));
        canvas.drawCircle(xs[peakIdx], ys[peakIdx], 4.4f * d, haloPaint);

        Paint dotPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        dotPaint.setStyle(Paint.Style.FILL);
        dotPaint.setColor(dark ? CURVE_PEAK_CORE_DARK : primaryColor);
        canvas.drawCircle(xs[peakIdx], ys[peakIdx], 2.2f * d, dotPaint);

        // Current endpoint ring
        int last = xs.length - 1;
        Paint endFill = new Paint(Paint.ANTI_ALIAS_FLAG);
        endFill.setStyle(Paint.Style.FILL);
        endFill.setColor(dark ? CURVE_END_FILL_DARK : 0xFFFFFFFF);
        canvas.drawCircle(xs[last], ys[last], 2.0f * d, endFill);

        Paint endRing = new Paint(Paint.ANTI_ALIAS_FLAG);
        endRing.setStyle(Paint.Style.STROKE);
        endRing.setStrokeWidth(1.35f * d);
        endRing.setColor(primaryColor);
        canvas.drawCircle(xs[last], ys[last], 2.0f * d, endRing);

        return bmp;
    }

    static Bitmap renderSwimlane(
            Context c, long[] rawBuckets, int color, int widthDp, int heightDp) {
        boolean dark = isDarkMode(c);
        float d = Math.max(1.5f, Math.min(3.0f, c.getResources().getDisplayMetrics().density));
        int w = Math.max(48, Math.round(widthDp * d));
        int h = Math.max(10, Math.round(heightDp * d));
        Bitmap bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888);
        Canvas canvas = new Canvas(bmp);

        long[] cells = HomePulseModel.downsampleBuckets(rawBuckets, BoardWidgetModel.SWIMLANE_CELLS);
        int count = BoardWidgetModel.SWIMLANE_CELLS;
        long peak = 0L;
        for (long v : cells) if (v > peak) peak = v;

        float gap = 2.0f * d;
        float cellW = Math.max(2f, (w - gap * (count - 1)) / count);
        float radius = Math.min(cellW * 0.45f, h * 0.4f);

        Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        paint.setStyle(Paint.Style.FILL);
        int emptyColor = dark ? 0x1AFFFFFF : 0xFFE5EBF3;
        RectF rect = new RectF();

        for (int i = 0; i < count; i++) {
            long val = i < cells.length ? cells[i] : 0L;
            if (val <= 0L || peak <= 0L) {
                paint.setColor(emptyColor);
            } else {
                float ratio = Math.min(1f, (float) val / (float) peak);
                int alpha = Math.round((0.30f + ratio * 0.70f) * 255f);
                paint.setColor((alpha << 24) | (color & 0x00FFFFFF));
            }
            float left = i * (cellW + gap);
            rect.set(left, 0f, left + cellW, h);
            canvas.drawRoundRect(rect, radius, radius, paint);
        }
        return bmp;
    }

    static Bitmap renderProgressBar(
            Context c, int pct, int fillColor, int widthDp, int heightDp) {
        return renderOwnedProgressBar(c, pct, 0, fillColor, widthDp, heightDp);
    }

    /**
     * Renders a pill-shaped dual-segment utilization bar matching {@link Ui#bar}:
     * left segment highlighted in ARK semantic blue ({@link Ui#accent}) for our owned share
     * (with {@link Ui#visibleOwnedBarWeight} 2% minimum visible guard), followed by the
     * remaining share in {@code restColor} (green for Util, amber for VRAM).
     */
    static Bitmap renderOwnedProgressBar(
            Context c, int totalPct, int ownedPct, int restColor, int widthDp, int heightDp) {
        boolean dark = isDarkMode(c);
        float d = Math.max(1.5f, Math.min(3.0f, c.getResources().getDisplayMetrics().density));
        int w = Math.max(36, Math.round(widthDp * d));
        int h = Math.max(6, Math.round(heightDp * d));
        Bitmap bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888);
        Canvas canvas = new Canvas(bmp);
        float r = h * 0.5f;

        Paint track = new Paint(Paint.ANTI_ALIAS_FLAG);
        track.setStyle(Paint.Style.FILL);
        track.setColor(dark ? 0x1EFFFFFF : 0xFFE2E8F0);
        canvas.drawRoundRect(new RectF(0f, 0f, w, h), r, r, track);

        int total = Math.max(0, Math.min(100, totalPct));
        if (total > 0) {
            float fillW = Math.min(w, Math.max(h, w * (total / 100f)));
            Path clip = new Path();
            clip.addRoundRect(new RectF(0f, 0f, fillW, h), r, r, Path.Direction.CW);
            canvas.save();
            canvas.clipPath(clip);

            Paint restPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
            restPaint.setStyle(Paint.Style.FILL);
            restPaint.setColor(restColor);
            canvas.drawRect(0f, 0f, fillW, h, restPaint);

            float owned = Ui.visibleOwnedBarWeight(total, ownedPct);
            if (owned > 0f) {
                float ownedW = owned >= total - 0.01f
                        ? fillW
                        : Math.min(fillW, Math.max(h * 0.65f, fillW * (owned / total)));
                Paint ownedPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
                ownedPaint.setStyle(Paint.Style.FILL);
                ownedPaint.setColor(Ui.accent(c));
                canvas.drawRect(0f, 0f, ownedW, h, ownedPaint);
            }
            canvas.restore();
        }
        return bmp;
    }

    static int swimlaneColor(boolean dark, int idx) {
        int m = Math.floorMod(idx, 3);
        if (m == 0) return dark ? 0xFF38BDF8 : CURVE_PRIMARY_LIGHT;
        if (m == 1) return dark ? CURVE_SECONDARY_DARK : CURVE_SECONDARY_LIGHT;
        return dark ? 0xFFFBBF24 : 0xFFD97706;
    }

    private static void drawSeriesStroke(
            Canvas canvas, long[] values,
            float padX, float padTop, float innerW, float innerH, float yMax,
            int color, float strokePx, int alpha) {
        if (values == null || values.length < 2) return;
        float[] xs = new float[values.length];
        float[] ys = new float[values.length];
        for (int i = 0; i < values.length; i++) {
            xs[i] = padX + (i / (float) (values.length - 1)) * innerW;
            ys[i] = padTop + innerH - (Math.max(0L, values[i]) / yMax) * innerH;
        }
        Path p = buildSplinePath(xs, ys, padTop, padTop + innerH);
        Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeCap(Paint.Cap.ROUND);
        paint.setStrokeJoin(Paint.Join.ROUND);
        paint.setStrokeWidth(strokePx);
        paint.setColor((alpha << 24) | (color & 0x00FFFFFF));
        canvas.drawPath(p, paint);
    }

    private static Path buildSplinePath(float[] xs, float[] ys, float minY, float maxY) {
        Path p = new Path();
        if (xs.length == 0) return p;
        p.moveTo(xs[0], ys[0]);
        if (xs.length == 1) return p;
        float[] t = BoardWidgetModel.computeMonotoneTangents(xs, ys);
        for (int i = 0; i < xs.length - 1; i++) {
            float step = (xs[i + 1] - xs[i]) / 3f;
            float c1x = xs[i] + step;
            float c1y = clamp(ys[i] + t[i] * step, minY, maxY);
            float c2x = xs[i + 1] - step;
            float c2y = clamp(ys[i + 1] - t[i + 1] * step, minY, maxY);
            p.cubicTo(c1x, c1y, c2x, c2y, xs[i + 1], ys[i + 1]);
        }
        return p;
    }

    private static float clamp(float v, float lo, float hi) {
        return Math.max(lo, Math.min(hi, v));
    }

    private static boolean hasAnyTraffic(long[] arr) {
        if (arr == null || arr.length < 2) return false;
        for (long v : arr) if (v > 0L) return true;
        return false;
    }

    private static boolean sameValues(long[] a, long[] b) {
        if (a == null || b == null || a.length != b.length) return false;
        for (int i = 0; i < a.length; i++) if (a[i] != b[i]) return false;
        return true;
    }
}
