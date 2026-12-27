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
import android.graphics.Typeface;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.SoundEffectConstants;
import android.view.View;
import android.view.ViewConfiguration;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.HomeBoardCompactFormat;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.model.TokenCurveScale;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;

/**
 * Custom Canvas Token throughput chart aligned with desktop Web {@code widget-curves.js}
 * (T-0257 / T-0584): draws rounded chart frame, Y-axis tight token ticks, X-axis time ticks,
 * horizontal/vertical dashed gridlines, solid baseline, Fritsch–Carlson monotone smooth curves,
 * scope badge pill, and tap-center scope cycling ({@code 6h → 24h → 3d → 7d}).
 */
final class TokenCurveView extends View {
    private final boolean dark;
    private final boolean compact;
    private final Runnable onCycleScope;
    private final float density;
    private final float touchSlop;

    private final Paint frameBgPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint frameBorderPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint hGridPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint vGridPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint baseAxisPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint tickPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint axisTextPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint emptyTextPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint totalPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint linePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint fillPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint dotPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint dotHaloPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint pillBgPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint pillBorderPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint pillTextPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint pillDotPaint = new Paint(Paint.ANTI_ALIAS_FLAG);

    private final Path path = new Path();
    private final Path area = new Path();
    private final RectF frameRect = new RectF();
    private final RectF plotRect = new RectF();
    private final RectF badgeRect = new RectF();

    private HomePulseModel.TokenSeries series;
    private String scope;
    private boolean loading;
    private boolean pressedInTapArea;
    private float downX;
    private float downY;

    TokenCurveView(
            Context c,
            HomePulseModel.TokenSeries series,
            String scope,
            boolean loading,
            boolean compact,
            Runnable onCycleScope) {
        super(c);
        this.series = series;
        this.scope = TokenCurveScale.normalizeMobileScope(scope);
        this.loading = loading;
        this.compact = compact;
        this.onCycleScope = onCycleScope;
        this.dark = Ui.isDark(c);
        this.density = c.getResources().getDisplayMetrics().density;
        this.touchSlop = ViewConfiguration.get(c).getScaledTouchSlop();

        int border = Ui.border(c);
        int muted = Ui.muted(c);
        int codeBg = Ui.codeBg(c);

        frameBgPaint.setStyle(Paint.Style.FILL);
        frameBgPaint.setColor(codeBg);

        frameBorderPaint.setStyle(Paint.Style.STROKE);
        frameBorderPaint.setStrokeWidth(Math.max(1f, dp(0.9f)));
        frameBorderPaint.setColor(ColorUtils.setAlphaComponent(border, dark ? 185 : 225));

        DashPathEffect dash = new DashPathEffect(new float[]{dp(3f), dp(3f)}, 0f);
        hGridPaint.setStyle(Paint.Style.STROKE);
        hGridPaint.setStrokeWidth(Math.max(1f, dp(0.95f)));
        hGridPaint.setPathEffect(dash);
        hGridPaint.setColor(ColorUtils.setAlphaComponent(muted, dark ? 80 : 76));

        vGridPaint.setStyle(Paint.Style.STROKE);
        vGridPaint.setStrokeWidth(Math.max(1f, dp(0.85f)));
        vGridPaint.setPathEffect(dash);
        vGridPaint.setColor(ColorUtils.setAlphaComponent(muted, dark ? 60 : 58));

        baseAxisPaint.setStyle(Paint.Style.STROKE);
        baseAxisPaint.setStrokeWidth(Math.max(1f, dp(1.05f)));
        baseAxisPaint.setColor(ColorUtils.setAlphaComponent(muted, dark ? 135 : 125));

        tickPaint.setStyle(Paint.Style.STROKE);
        tickPaint.setStrokeWidth(Math.max(1f, dp(1.05f)));
        tickPaint.setColor(ColorUtils.setAlphaComponent(muted, dark ? 145 : 135));

        axisTextPaint.setColor(muted);
        axisTextPaint.setTextSize(sp(9.5f));
        axisTextPaint.setTypeface(Typeface.MONOSPACE);

        emptyTextPaint.setColor(muted);
        emptyTextPaint.setTextSize(sp(11f));
        emptyTextPaint.setTextAlign(Paint.Align.CENTER);

        totalPaint.setStyle(Paint.Style.STROKE);
        totalPaint.setStrokeWidth(dp(1.2f));
        totalPaint.setColor(ColorUtils.setAlphaComponent(muted, dark ? 145 : 125));
        totalPaint.setPathEffect(new DashPathEffect(new float[]{dp(3.5f), dp(2.8f)}, 0f));

        linePaint.setStyle(Paint.Style.STROKE);
        linePaint.setStrokeWidth(dp(1.85f));
        linePaint.setStrokeCap(Paint.Cap.ROUND);
        linePaint.setStrokeJoin(Paint.Join.ROUND);

        fillPaint.setStyle(Paint.Style.FILL);
        dotPaint.setStyle(Paint.Style.FILL);

        dotHaloPaint.setStyle(Paint.Style.FILL);
        dotHaloPaint.setColor(codeBg);

        pillBgPaint.setStyle(Paint.Style.FILL);
        pillBorderPaint.setStyle(Paint.Style.STROKE);
        pillBorderPaint.setStrokeWidth(Math.max(1f, dp(0.9f)));

        pillTextPaint.setTextSize(sp(10f));
        pillTextPaint.setTypeface(Typeface.create(Typeface.MONOSPACE, Typeface.BOLD));
        pillTextPaint.setTextAlign(Paint.Align.LEFT);

        pillDotPaint.setStyle(Paint.Style.FILL);

        if (onCycleScope != null) {
            setClickable(true);
            setFocusable(true);
        }
        updateAccessibility();
    }

    void update(HomePulseModel.TokenSeries nextSeries, String nextScope, boolean nextLoading) {
        this.series = nextSeries;
        this.scope = TokenCurveScale.normalizeMobileScope(nextScope);
        this.loading = nextLoading;
        updateAccessibility();
        invalidate();
    }

    private void updateAccessibility() {
        setContentDescription(getContext().getString(R.string.pulse_curve_tap_cd, scope));
    }

    private float dp(float v) {
        return v * density;
    }

    private float sp(float v) {
        return v * getContext().getResources().getDisplayMetrics().scaledDensity;
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int desiredH = Math.round(dp(compact ? 118f : 134f));
        int w = resolveSize(Math.round(dp(300f)), widthMeasureSpec);
        int h = resolveSize(desiredH, heightMeasureSpec);
        setMeasuredDimension(w, h);
    }

    @Override
    public boolean onTouchEvent(MotionEvent event) {
        if (onCycleScope == null || !isEnabled()) {
            return super.onTouchEvent(event);
        }
        int action = event.getActionMasked();
        float x = event.getX();
        float y = event.getY();
        if (action == MotionEvent.ACTION_DOWN) {
            if (isInTapArea(x, y, dp(4f))) {
                PulseWindowStore.markCurveInteraction();
                downX = x;
                downY = y;
                pressedInTapArea = true;
                invalidate();
                return true;
            }
            return false;
        }
        if (action == MotionEvent.ACTION_MOVE) {
            if (pressedInTapArea) {
                float dx = x - downX;
                float dy = y - downY;
                if (dx * dx + dy * dy > touchSlop * touchSlop) {
                    pressedInTapArea = false;
                    invalidate();
                }
            }
            return pressedInTapArea;
        }
        if (action == MotionEvent.ACTION_UP) {
            boolean fire = pressedInTapArea && isInTapArea(x, y, touchSlop);
            pressedInTapArea = false;
            invalidate();
            if (fire) {
                performClick();
                return true;
            }
            return false;
        }
        if (action == MotionEvent.ACTION_CANCEL) {
            if (pressedInTapArea) {
                pressedInTapArea = false;
                invalidate();
            }
            return false;
        }
        return super.onTouchEvent(event);
    }

    @Override
    public boolean performClick() {
        super.performClick();
        if (onCycleScope != null) {
            PulseWindowStore.markCurveInteraction();
            playSoundEffect(SoundEffectConstants.CLICK);
            onCycleScope.run();
            return true;
        }
        return false;
    }

    private boolean isInTapArea(float x, float y, float pad) {
        if (plotRect.width() <= 0f || plotRect.height() <= 0f) {
            return x >= 0f && x <= getWidth() && y >= 0f && y <= getHeight();
        }
        boolean inPlot = x >= plotRect.left - pad && x <= plotRect.right + pad
                && y >= plotRect.top - pad && y <= plotRect.bottom + pad;
        boolean inBadge = badgeRect.width() > 0f
                && x >= badgeRect.left - pad && x <= badgeRect.right + pad
                && y >= badgeRect.top - pad && y <= badgeRect.bottom + pad;
        return inPlot || inBadge;
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        float w = getWidth();
        float h = getHeight();
        if (w <= 2f || h <= 2f) return;

        // 1. Desktop-style rounded chart frame (.hw-svg-chart)
        float strokeHalf = frameBorderPaint.getStrokeWidth() * 0.5f;
        float radius = dp(7f);
        frameRect.set(strokeHalf, strokeHalf, w - strokeHalf, h - strokeHalf);
        canvas.drawRoundRect(frameRect, radius, radius, frameBgPaint);
        canvas.drawRoundRect(frameRect, radius, radius, frameBorderPaint);

        TokenCurveScale.CurvePrefs cp = PulseWindowStore.curvePrefs(getContext());
        long rawPeak = TokenCurveScale.computeRawPeak(series, cp);
        TokenCurveScale.YScale yScale = TokenCurveScale.yAxisTicks(rawPeak, cp.yScale);

        float maxYLabelW = 0f;
        for (TokenCurveScale.YTick tk : yScale.ticks) {
            float lw = axisTextPaint.measureText(tk.label);
            if (lw > maxYLabelW) maxYLabelW = lw;
        }
        float padLeft = Math.min(dp(50f), Math.max(dp(34f), maxYLabelW + dp(11f)));
        float padRight = dp(10f);
        float padTop = dp(14f);
        float padBottom = dp(21f);
        float plotRight = Math.max(padLeft + 1f, w - padRight);
        float bottom = Math.max(padTop + 1f, h - padBottom);
        float innerW = Math.max(1f, plotRight - padLeft);
        float innerH = Math.max(1f, bottom - padTop);
        plotRect.set(padLeft, padTop, plotRight, bottom);

        // 2. X-axis vertical dashed gridlines, ticks & time labels
        boolean compactX = (w / Math.max(0.5f, density)) < 360f;
        String nowLabel = getContext().getString(R.string.pulse_curve_now);
        List<TokenCurveScale.XTick> xTicks = TokenCurveScale.xAxisTicks(scope, nowLabel, compactX);
        Paint.FontMetrics fm = axisTextPaint.getFontMetrics();
        float xLabelY = Math.min(h - dp(4.5f), bottom + dp(3.5f) - fm.ascent);
        float tickLen = dp(3.5f);

        for (TokenCurveScale.XTick xt : xTicks) {
            float x = padLeft + xt.pos * innerW;
            if (xt.pos > 0f && xt.pos < 1f) {
                canvas.drawLine(x, padTop, x, bottom, vGridPaint);
            }
            canvas.drawLine(x, bottom, x, bottom + tickLen, tickPaint);
            if (xt.pos <= 0f) {
                axisTextPaint.setTextAlign(Paint.Align.LEFT);
            } else if (xt.pos >= 1f) {
                axisTextPaint.setTextAlign(Paint.Align.RIGHT);
            } else {
                axisTextPaint.setTextAlign(Paint.Align.CENTER);
            }
            canvas.drawText(xt.label, x, xLabelY, axisTextPaint);
        }

        // 3. Y-axis horizontal dashed gridlines, solid baseline, ticks & token labels
        float yTextMidOffset = -(fm.ascent + fm.descent) * 0.5f;
        axisTextPaint.setTextAlign(Paint.Align.RIGHT);
        for (TokenCurveScale.YTick tk : yScale.ticks) {
            float y = bottom - tk.ratio * innerH;
            canvas.drawLine(padLeft, y, plotRight, y, tk.ratio == 0f ? baseAxisPaint : hGridPaint);
            canvas.drawLine(padLeft - tickLen, y, padLeft, y, tickPaint);
            canvas.drawText(tk.label, padLeft - dp(5f), y + yTextMidOffset, axisTextPaint);
        }

        // 4. Curves (scaled to yScale.scaleMax with monotone cubic smoothing) or empty prompt
        boolean hasTraffic = series != null && series.hasTraffic() && rawPeak > 0L;
        if (hasTraffic) {
            int alphaScale = loading ? 140 : 255;
            long scaleMax = yScale.scaleMax;
            List<HomePulseModel.TokenSessionSeries> sessions = series.sessions;
            int limit = Math.min(cp.maxLines, sessions.size());

            if (cp.showTotal && limit > 1 && series.buckets.length > 0) {
                totalPaint.setAlpha(loading ? 80 : (dark ? 145 : 125));
                drawSeries(canvas, series.buckets, scaleMax, cp, padLeft, innerW, innerH, bottom,
                        totalPaint, false, 0, alphaScale);
            }
            if (limit == 0 && series.buckets.length > 0) {
                int color = HomePulseModel.seriesColor(0, dark);
                linePaint.setColor(ColorUtils.setAlphaComponent(color, alphaScale));
                drawSeries(canvas, series.buckets, scaleMax, cp, padLeft, innerW, innerH, bottom,
                        linePaint, true, color, alphaScale);
            } else {
                boolean showArea = limit == 1;
                for (int i = limit - 1; i >= 0; i--) {
                    HomePulseModel.TokenSessionSeries s = sessions.get(i);
                    if (s.buckets.length == 0) continue;
                    int color = HomePulseModel.seriesColor(s.colorIndex, dark);
                    linePaint.setColor(ColorUtils.setAlphaComponent(color, alphaScale));
                    drawSeries(canvas, s.buckets, scaleMax, cp, padLeft, innerW, innerH, bottom,
                            linePaint, showArea, color, alphaScale);
                }
            }
        } else if (!loading) {
            String msg = getContext().getString(R.string.pulse_token_empty_scope, scope);
            float cy = padTop + innerH * 0.54f;
            canvas.drawText(msg, padLeft + innerW * 0.5f, cy, emptyTextPaint);
        }

        // 5. Top-right scope badge pill ([ 6h  •◦◦◦ ]) showing current scope & cycle progress
        drawScopeBadge(canvas, plotRight, padTop);
    }

    private void drawScopeBadge(Canvas canvas, float plotRight, float padTop) {
        Context c = getContext();
        String label = loading ? (scope + "…") : scope;
        float textW = pillTextPaint.measureText(label);
        Paint.FontMetrics pfm = pillTextPaint.getFontMetrics();

        int count = TokenCurveScale.MOBILE_SCOPES.length;
        int activeIdx = TokenCurveScale.mobileScopeIndex(scope);
        float dotR = dp(1.7f);
        float dotGap = dp(2.4f);
        float dotsW = count * (dotR * 2f) + (count - 1) * dotGap;

        float padH = dp(6f);
        float gapLabelDots = dp(5f);
        float pillW = padH + textW + gapLabelDots + dotsW + padH;
        float pillH = dp(18f);

        float right = plotRight - dp(2f);
        float top = Math.max(dp(4.5f), padTop - dp(8.5f));
        badgeRect.set(right - pillW, top, right, top + pillH);

        int accent = Ui.accent(c);
        int bgBase = pressedInTapArea ? Ui.accentSoft(c) : Ui.cardColor(c);
        pillBgPaint.setColor(ColorUtils.setAlphaComponent(bgBase, dark ? 232 : 240));
        pillBorderPaint.setColor(ColorUtils.setAlphaComponent(
                pressedInTapArea ? accent : Ui.border(c), dark ? 210 : 225));
        float r = pillH * 0.5f;
        canvas.drawRoundRect(badgeRect, r, r, pillBgPaint);
        canvas.drawRoundRect(badgeRect, r, r, pillBorderPaint);

        int textColor = loading
                ? ColorUtils.setAlphaComponent(Ui.muted(c), 210)
                : (pressedInTapArea ? accent : Ui.text(c));
        pillTextPaint.setColor(textColor);
        float textY = badgeRect.centerY() - (pfm.ascent + pfm.descent) * 0.5f;
        canvas.drawText(label, badgeRect.left + padH, textY, pillTextPaint);

        float cx = badgeRect.left + padH + textW + gapLabelDots + dotR;
        float cy = badgeRect.centerY();
        int inactiveDot = ColorUtils.setAlphaComponent(Ui.muted(c), dark ? 105 : 90);
        for (int i = 0; i < count; i++) {
            pillDotPaint.setColor(i == activeIdx ? accent : inactiveDot);
            canvas.drawCircle(cx, cy, i == activeIdx ? dotR * 1.15f : dotR * 0.85f, pillDotPaint);
            cx += dotR * 2f + dotGap;
        }
    }

    private void drawSeries(
            Canvas canvas, long[] buckets, long scaleMax, TokenCurveScale.CurvePrefs cp,
            float padLeft, float innerW, float innerH, float bottom,
            Paint stroke, boolean fillArea, int dotColor, int alphaScale) {
        int n = buckets.length;
        if (n == 0) return;
        path.reset();
        area.reset();

        double[] vals = TokenCurveScale.smoothBuckets(buckets, cp.smoothing);
        float[] xs = new float[n];
        float[] ys = new float[n];
        float step = n > 1 ? innerW / (n - 1) : 0f;
        for (int i = 0; i < n; i++) {
            xs[i] = n == 1 ? (padLeft + innerW * 0.5f) : (padLeft + i * step);
            float ratio = TokenCurveScale.transformY(vals[i], scaleMax, cp.yScale);
            ys[i] = bottom - ratio * innerH;
        }

        if (n == 1) {
            path.moveTo(padLeft, ys[0]);
            path.lineTo(padLeft + innerW, ys[0]);
        } else if (n == 2 || TokenCurveScale.STYLE_LINEAR.equals(cp.curveStyle)) {
            path.moveTo(xs[0], ys[0]);
            area.moveTo(xs[0], bottom);
            area.lineTo(xs[0], ys[0]);
            for (int k = 1; k < n; k++) {
                path.lineTo(xs[k], ys[k]);
                area.lineTo(xs[k], ys[k]);
            }
            area.lineTo(xs[n - 1], bottom);
            area.close();
        } else {
            float[] m = TokenCurveScale.monotoneSlopes(xs, ys);
            path.moveTo(xs[0], ys[0]);
            area.moveTo(xs[0], bottom);
            area.lineTo(xs[0], ys[0]);
            for (int k = 0; k < n - 1; k++) {
                float x0 = xs[k];
                float y0 = ys[k];
                float x1 = xs[k + 1];
                float y1 = ys[k + 1];
                if (y0 == y1 && m[k] == 0f && m[k + 1] == 0f) {
                    path.lineTo(x1, y1);
                    area.lineTo(x1, y1);
                    continue;
                }
                float dx = (x1 - x0) / 3f;
                float loY = Math.min(y0, y1);
                float hiY = Math.max(y0, y1);
                float cp1x = x0 + dx;
                float cp1y = Math.min(hiY, Math.max(loY, y0 + m[k] * dx));
                float cp2x = x1 - dx;
                float cp2y = Math.min(hiY, Math.max(loY, y1 - m[k + 1] * dx));
                path.cubicTo(cp1x, cp1y, cp2x, cp2y, x1, y1);
                area.cubicTo(cp1x, cp1y, cp2x, cp2y, x1, y1);
            }
            area.lineTo(xs[n - 1], bottom);
            area.close();
        }

        if (fillArea && n > 1) {
            int baseAlpha = dark ? 40 : 26;
            fillPaint.setColor(ColorUtils.setAlphaComponent(dotColor, (baseAlpha * alphaScale) / 255));
            canvas.drawPath(area, fillPaint);
        }
        canvas.drawPath(path, stroke);

        if (dotColor != 0) {
            int[] highlights = TokenCurveScale.selectHighlightIndices(buckets);
            float r = dp(compact ? 2.4f : 2.8f);
            float haloR = r + dp(1.1f);
            dotPaint.setColor(ColorUtils.setAlphaComponent(dotColor, alphaScale));
            for (int idx : highlights) {
                canvas.drawCircle(xs[idx], ys[idx], haloR, dotHaloPaint);
                canvas.drawCircle(xs[idx], ys[idx], r, dotPaint);
            }
        }
    }

    /** Builds the clickable per-session legend grid/list below {@link TokenCurveView}. */
    static LinearLayout buildLegend(ShellActivity a, HomePulseModel.TokenSeries ts, boolean embedded) {
        LinearLayout container = Ui.column(a);
        populateLegend(a, container, ts, embedded);
        return container;
    }

    /**
     * Populates a fresh clickable per-session legend container for all selected-window sessions
     * (running + historical, T-0588). Top-{@link TokenCurveScale#MAX_CURVE_LINES} sessions carry
     * their plotted series color dot; running sessions show a subtle live green dot beside their
     * title while historical sessions remain cleanly scannable.
     */
    static void populateLegend(
            ShellActivity a, LinearLayout container, HomePulseModel.TokenSeries ts, boolean embedded) {
        if (container == null || ts == null || ts.sessions.isEmpty()) return;
        boolean dark = Ui.isDark(a);
        int maxLines = PulseWindowStore.curvePrefs(a).maxLines;
        int count = ts.sessions.size();
        int mutedDot = ColorUtils.setAlphaComponent(Ui.muted(a), dark ? 150 : 130);
        if (embedded) {
            LinearLayout row = null;
            for (int i = 0; i < count; i++) {
                if (i % 2 == 0) {
                    row = Ui.row(a);
                    container.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, i == 0 ? 6 : 4, 0, 0));
                }
                HomePulseModel.TokenSessionSeries s = ts.sessions.get(i);
                boolean running = HomeBoardCompactFormat.isRunningAgentState(s.state);
                int seriesDotColor = i < maxLines
                        ? HomePulseModel.seriesColor(s.colorIndex, dark) : mutedDot;
                if (!running && i < maxLines) {
                    seriesDotColor = ColorUtils.setAlphaComponent(seriesDotColor, dark ? 205 : 195);
                }
                LinearLayout tile = Ui.row(a);
                tile.setGravity(Gravity.CENTER_VERTICAL);
                tile.setMinimumHeight(Ui.dp(a, 28));
                tile.setBackground(Ui.rounded(Ui.codeBg(a), 0, a, 7));
                tile.setPadding(Ui.dp(a, 7), Ui.dp(a, 4), Ui.dp(a, 7), Ui.dp(a, 4));

                View dot = Ui.unreadDot(a, seriesDotColor, false);
                if (dot.getLayoutParams() instanceof LinearLayout.LayoutParams) {
                    LinearLayout.LayoutParams dlp = (LinearLayout.LayoutParams) dot.getLayoutParams();
                    dlp.width = Ui.dp(a, 6);
                    dlp.height = Ui.dp(a, 6);
                    dlp.rightMargin = Ui.dp(a, 5);
                }
                tile.addView(dot);

                TextView titleTv = Ui.oneLine(Ui.label(a, s.title, 11.5f,
                        running ? Ui.text(a) : ColorUtils.setAlphaComponent(Ui.text(a), dark ? 215 : 210), running));
                titleTv.setEllipsize(TextUtils.TruncateAt.END);
                tile.addView(titleTv, Ui.lp(0, Ui.WRAP, 1f));

                if (running) {
                    View live = Ui.unreadDot(a, Ui.ok(a), false);
                    if (live.getLayoutParams() instanceof LinearLayout.LayoutParams) {
                        LinearLayout.LayoutParams llp = (LinearLayout.LayoutParams) live.getLayoutParams();
                        llp.width = Ui.dp(a, 4.5f);
                        llp.height = Ui.dp(a, 4.5f);
                        llp.leftMargin = Ui.dp(a, 3);
                        llp.rightMargin = Ui.dp(a, 2);
                    }
                    tile.addView(live);
                }

                TextView tokTv = Ui.oneLine(Ui.label(a, HomePulseModel.fmtTokens(s.tokens1h), 11f, Ui.muted(a), true));
                tile.addView(tokTv, Ui.margins(a, Ui.WRAP, Ui.WRAP, running ? 2 : 4, 0, 0, 0));

                if (!s.id.isEmpty()) {
                    Ui.clickable(tile, com.masteryip.arkstudio.ui.Async.startClick(a, RunActivity.intent(a, s.id, s.title)));
                }
                LinearLayout.LayoutParams lp = Ui.lp(0, Ui.WRAP, 1f);
                lp.rightMargin = (i % 2 == 0) ? Ui.dp(a, 5) : 0;
                row.addView(tile, lp);
            }
            if (count % 2 == 1 && row != null) {
                row.addView(new View(a), Ui.lp(0, 1, 1f));
            }
            return;
        }
        for (int i = 0; i < count; i++) {
            HomePulseModel.TokenSessionSeries s = ts.sessions.get(i);
            boolean running = HomeBoardCompactFormat.isRunningAgentState(s.state);
            int seriesDotColor = i < maxLines
                    ? HomePulseModel.seriesColor(s.colorIndex, dark) : mutedDot;
            LinearLayout leg = Ui.row(a);
            leg.setGravity(Gravity.CENTER_VERTICAL);
            leg.setMinimumHeight(Ui.dp(a, 34));
            leg.setPadding(Ui.dp(a, 2), Ui.dp(a, 3), Ui.dp(a, 2), Ui.dp(a, 3));
            leg.addView(Ui.unreadDot(a, seriesDotColor, false));
            leg.addView(Ui.oneLine(Ui.label(a, s.title, 12.5f, Ui.text(a), running)),
                    Ui.lp(0, Ui.WRAP, 1));
            if (running) {
                View live = Ui.unreadDot(a, Ui.ok(a), false);
                if (live.getLayoutParams() instanceof LinearLayout.LayoutParams) {
                    LinearLayout.LayoutParams llp = (LinearLayout.LayoutParams) live.getLayoutParams();
                    llp.width = Ui.dp(a, 5);
                    llp.height = Ui.dp(a, 5);
                    llp.leftMargin = Ui.dp(a, 4);
                    llp.rightMargin = Ui.dp(a, 5);
                }
                leg.addView(live);
            }
            String suffix = HomePulseModel.fmtTokens(s.tokens1h);
            if (s.childSessions > 0) suffix += " · " + a.getString(R.string.pulse_agents_children, s.childSessions);
            leg.addView(Ui.label(a, suffix, 11.5f, Ui.muted(a), true));
            if (!s.id.isEmpty()) {
                Ui.clickable(leg, com.masteryip.arkstudio.ui.Async.startClick(a, RunActivity.intent(a, s.id, s.title)));
            }
            container.addView(leg);
        }
    }
}
