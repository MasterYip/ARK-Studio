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
import android.text.Layout;
import android.text.StaticLayout;
import android.text.TextPaint;
import android.text.TextUtils;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewConfiguration;

import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Native hardware-accelerated portrait vertical Roadmap canvas (time flows top-to-bottom).
 * Draws colored lane tracks, smooth fork/merge/cross-lane curves (confirmed solid vs inferred
 * faint dashed), semantic markers ({@code start / ok / fail / turn}), wrapped step cards, and
 * downward arrowheads leading into the "Now → Next" summary cards.
 */
final class RoadmapCanvasView extends View {
    interface Listener {
        void onSelectPoint(RoadmapModel.Point point);
    }

    // Harmonious ARK lane accent hues (aligned with web TIMELINE_FAMILY_HUES, contrast-tuned per theme).
    private static final int[] LIGHT_HUES = {
            0xFF2563EB, // blue
            0xFF0D9488, // teal
            0xFF7C3AED, // violet
            0xFFD97706, // amber
            0xFFE11D48, // rose
            0xFF0284C7, // sky
            0xFF059669  // emerald
    };
    private static final int[] DARK_HUES = {
            0xFF60A5FA, // blue
            0xFF2DD4BF, // teal
            0xFFA78BFA, // violet
            0xFFFBBF24, // amber
            0xFFFB7185, // rose
            0xFF38BDF8, // sky
            0xFF34D399  // emerald
    };

    private static final class RowGeometry {
        final RoadmapModel.PlacedPoint placed;
        final float nodeX;
        final float nodeY;
        final RectF cardRect;
        final StaticLayout labelLayout;
        final String laneBadge;
        final String dateText;
        final String kindText;
        final String branchText;

        RowGeometry(
                RoadmapModel.PlacedPoint placed,
                float nodeX,
                float nodeY,
                RectF cardRect,
                StaticLayout labelLayout,
                String laneBadge,
                String dateText,
                String kindText,
                String branchText) {
            this.placed = placed;
            this.nodeX = nodeX;
            this.nodeY = nodeY;
            this.cardRect = cardRect;
            this.labelLayout = labelLayout;
            this.laneBadge = laneBadge;
            this.dateText = dateText;
            this.kindText = kindText;
            this.branchText = branchText;
        }
    }

    private static final class BandHeaderGeom {
        final float y;
        final String label;

        BandHeaderGeom(float y, String label) {
            this.y = y;
            this.label = label;
        }
    }

    private final float density;
    private final float touchSlop;
    private final Listener listener;

    private final Paint fillPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint strokePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint edgePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint dashedEdgePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint guidePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint labelPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint metaPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint badgePaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint bandPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint chevronPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final Path sharedPath = new Path();
    private final RectF sharedRect = new RectF();

    private RoadmapModel.PortraitLayout layout;
    private String selectedId = "";
    private int measuredWidthPx;
    private int totalHeightPx;
    private float railStartX;
    private float trackStepPx;
    private float gutterWidthPx;
    private final List<RowGeometry> rows = new ArrayList<>();
    private final Map<String, RowGeometry> rowById = new HashMap<>();
    private final List<BandHeaderGeom> bandHeaders = new ArrayList<>();

    private float downX;
    private float downY;
    private boolean moved;

    RoadmapCanvasView(Context context, Listener listener) {
        super(context);
        this.listener = listener;
        density = context.getResources().getDisplayMetrics().density;
        touchSlop = ViewConfiguration.get(context).getScaledTouchSlop();
        setFocusable(true);
        setClickable(true);

        fillPaint.setStyle(Paint.Style.FILL);
        strokePaint.setStyle(Paint.Style.STROKE);
        strokePaint.setStrokeCap(Paint.Cap.ROUND);
        strokePaint.setStrokeJoin(Paint.Join.ROUND);

        edgePaint.setStyle(Paint.Style.STROKE);
        edgePaint.setStrokeCap(Paint.Cap.ROUND);
        edgePaint.setStrokeJoin(Paint.Join.ROUND);

        dashedEdgePaint.setStyle(Paint.Style.STROKE);
        dashedEdgePaint.setStrokeCap(Paint.Cap.ROUND);
        dashedEdgePaint.setStrokeJoin(Paint.Join.ROUND);
        dashedEdgePaint.setPathEffect(new DashPathEffect(new float[]{dp(5f), dp(4f)}, 0f));

        guidePaint.setStyle(Paint.Style.STROKE);
        guidePaint.setStrokeWidth(dp(1f));

        labelPaint.setTypeface(Ui.medium(context));
        labelPaint.setTextSize(sp(13.5f));
        metaPaint.setTypeface(Ui.regular(context));
        metaPaint.setTextSize(sp(11f));
        badgePaint.setTypeface(Ui.bold(context));
        badgePaint.setTextSize(sp(10f));
        bandPaint.setTypeface(Ui.bold(context));
        bandPaint.setTextSize(sp(11f));
        chevronPaint.setTypeface(Ui.regular(context));
        chevronPaint.setTextSize(sp(18f));
    }

    static int laneColor(Context context, int colorIndex) {
        int[] hues = Ui.isDark(context) ? DARK_HUES : LIGHT_HUES;
        int idx = Math.abs(colorIndex) % hues.length;
        return hues[idx];
    }

    static int withAlpha(int color, int alpha) {
        return (color & 0x00FFFFFF) | ((alpha & 0xFF) << 24);
    }

    void setLayoutData(RoadmapModel.PortraitLayout nextLayout, String nextSelectedId) {
        this.layout = nextLayout;
        this.selectedId = nextSelectedId == null ? "" : nextSelectedId;
        measuredWidthPx = 0;
        requestLayout();
        invalidate();
    }

    void setSelectedPointId(String nextSelectedId) {
        String clean = nextSelectedId == null ? "" : nextSelectedId;
        if (clean.equals(selectedId)) return;
        selectedId = clean;
        invalidate();
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int width = MeasureSpec.getSize(widthMeasureSpec);
        if (width <= 0) {
            width = getResources().getDisplayMetrics().widthPixels;
        }
        if (width != measuredWidthPx || rows.isEmpty()) {
            rebuildGeometry(width);
        }
        setMeasuredDimension(width, Math.max(dpInt(96f), totalHeightPx));
    }

    private void rebuildGeometry(int width) {
        measuredWidthPx = width;
        rows.clear();
        rowById.clear();
        bandHeaders.clear();
        if (layout == null || layout.points.isEmpty()) {
            totalHeightPx = dpInt(64f);
            return;
        }

        int tracks = Math.max(1, layout.trackCount);
        float leftPad = dp(14f);
        float rightPad = dp(12f);
        if (layout.singleLaneMode) {
            trackStepPx = dp(22f);
        } else if (tracks <= 4) {
            trackStepPx = dp(17f);
        } else if (tracks <= 6) {
            trackStepPx = dp(13.5f);
        } else {
            trackStepPx = dp(11.5f);
        }
        railStartX = leftPad + dp(8f);
        float branchPad = layout.singleLaneMode ? dp(10f) : dp(14f);
        gutterWidthPx = railStartX + Math.max(0, tracks - 1) * trackStepPx + branchPad + dp(10f);
        float maxGutter = width * 0.34f;
        if (gutterWidthPx > maxGutter && tracks > 1) {
            float avail = Math.max(dp(44f), maxGutter - railStartX - dp(16f));
            trackStepPx = avail / Math.max(1, tracks - 1);
            gutterWidthPx = maxGutter;
        }

        float cardLeft = gutterWidthPx;
        float cardRight = Math.max(cardLeft + dp(120f), width - rightPad);
        float cardInnerPadH = dp(10f);
        float cardInnerPadV = dp(8f);
        float chevronSpace = dp(16f);
        int textWidth = Math.max(dpInt(80f), Math.round(cardRight - cardLeft - cardInnerPadH * 2f - chevronSpace));

        float y = dp(6f);
        int prevBand = -1;
        float metaRowH = dp(18f);
        float rowGap = dp(9f);
        float bandHeaderH = dp(26f);

        for (RoadmapModel.PlacedPoint pp : layout.points) {
            if (pp.bandIndex != prevBand && pp.bandIndex >= 0 && pp.bandIndex < layout.bands.size()) {
                if (prevBand != -1) y += dp(4f);
                bandHeaders.add(new BandHeaderGeom(y, layout.bands.get(pp.bandIndex).label()));
                y += bandHeaderH;
                prevBand = pp.bandIndex;
            }
            StaticLayout textLayout = StaticLayout.Builder
                    .obtain(pp.point.label, 0, pp.point.label.length(), labelPaint, textWidth)
                    .setAlignment(Layout.Alignment.ALIGN_NORMAL)
                    .setLineSpacing(0f, 1.24f)
                    .setIncludePad(false)
                    .build();
            float cardH = cardInnerPadV * 2f + metaRowH + dp(4f) + textLayout.getHeight();
            RectF rect = new RectF(cardLeft, y, cardRight, y + cardH);

            float nodeX = railStartX + pp.trackIndex * trackStepPx;
            if (!layout.singleLaneMode && pp.branchOffset > 0) {
                nodeX += Math.min(dp(11f), pp.branchOffset * dp(5.5f));
            }
            float nodeY = rect.top + Math.min(dp(22f), cardH * 0.45f);

            String laneBadge = (!layout.singleLaneMode && pp.lane != null) ? pp.lane.name : "";
            String dateText = RoadmapModel.shortDate(pp.point.date);
            String kindText = kindLabel(pp.point.kind);
            String branchText = pp.point.branch > 0
                    ? getContext().getString(R.string.roadmap_branch_n, pp.point.branch)
                    : "";

            RowGeometry geom = new RowGeometry(pp, nodeX, nodeY, rect, textLayout, laneBadge, dateText, kindText, branchText);
            rows.add(geom);
            rowById.put(pp.point.id, geom);
            y += cardH + rowGap;
        }
        totalHeightPx = Math.round(y + dp(24f));
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (layout == null || rows.isEmpty()) return;

        Context ctx = getContext();
        boolean dark = Ui.isDark(ctx);
        int bgColor = ZhihuReviewCardView.zhihuCanvas(ctx);
        int cardBg = Ui.cardColor(ctx);
        int borderColor = Ui.border(ctx);
        int textColor = Ui.text(ctx);
        int mutedColor = Ui.muted(ctx);
        int accentColor = Ui.accent(ctx);
        int accentSoft = Ui.accentSoft(ctx);
        int errColor = Ui.semError(ctx);
        int ownerFg = Ui.semComment(ctx);
        int ownerBg = Ui.semCommentBg(ctx);

        float topY = dp(8f);
        float bottomArrowTipY = totalHeightPx - dp(6f);

        // 1. Subtle vertical guide rails for visible lanes
        int guideTracks = layout.singleLaneMode ? 1 : layout.visibleLanes.size();
        for (int i = 0; i < guideTracks; i++) {
            float tx = railStartX + i * trackStepPx;
            int hue = laneColor(ctx, layout.visibleLanes.get(Math.min(i, layout.visibleLanes.size() - 1)).colorIndex);
            guidePaint.setColor(withAlpha(hue, dark ? 42 : 30));
            canvas.drawLine(tx, topY, tx, bottomArrowTipY - dp(10f), guidePaint);
        }

        // 2. Date band headers + horizontal rules
        float width = getWidth();
        for (BandHeaderGeom bh : bandHeaders) {
            float lineY = bh.y + dp(12f);
            guidePaint.setColor(withAlpha(borderColor, dark ? 180 : 210));
            canvas.drawLine(dp(8f), lineY, width - dp(12f), lineY, guidePaint);

            float textW = bandPaint.measureText(bh.label);
            float pillLeft = gutterWidthPx;
            float pillTop = bh.y + dp(3f);
            float pillH = dp(18f);
            sharedRect.set(pillLeft, pillTop, pillLeft + textW + dp(14f), pillTop + pillH);
            fillPaint.setColor(dark ? 0xFF1A2331 : 0xFFE9EEF5);
            canvas.drawRoundRect(sharedRect, dp(9f), dp(9f), fillPaint);
            bandPaint.setColor(mutedColor);
            canvas.drawText(bh.label, pillLeft + dp(7f), pillTop + dp(12.5f), bandPaint);
        }

        // 3. Tail arrows from each lane's last main-line step down to "Now → Next"
        for (RoadmapModel.PlacedPoint tail : layout.tails) {
            RowGeometry lastGeom = rowById.get(tail.point.id);
            if (lastGeom == null) continue;
            int hue = laneColor(ctx, tail.colorIndex);
            edgePaint.setColor(withAlpha(hue, 220));
            edgePaint.setStrokeWidth(dp(3.4f));
            float arrowBaseY = bottomArrowTipY - dp(7f);
            canvas.drawLine(lastGeom.nodeX, lastGeom.nodeY, lastGeom.nodeX, arrowBaseY, edgePaint);

            sharedPath.reset();
            sharedPath.moveTo(lastGeom.nodeX, bottomArrowTipY);
            sharedPath.lineTo(lastGeom.nodeX - dp(4.8f), arrowBaseY - dp(1f));
            sharedPath.lineTo(lastGeom.nodeX + dp(4.8f), arrowBaseY - dp(1f));
            sharedPath.close();
            fillPaint.setColor(hue);
            canvas.drawPath(sharedPath, fillPaint);
        }

        // 4. Causal DAG edges (unlinked/inferred drawn first, confirmed solid on top)
        for (RoadmapModel.PlacedEdge edge : layout.edges) {
            RowGeometry from = rowById.get(edge.from.point.id);
            RowGeometry to = rowById.get(edge.to.point.id);
            if (from == null || to == null) continue;
            int hue = laneColor(ctx, edge.colorIndex);
            Paint p = edge.linked ? edgePaint : dashedEdgePaint;
            p.setColor(withAlpha(hue, edge.linked ? 235 : (dark ? 115 : 100)));
            p.setStrokeWidth(dp(edge.main ? 3.5f : 2.2f));
            drawVerticalCurve(canvas, from.nodeX, from.nodeY, to.nodeX, to.nodeY, p);
        }

        // 5. Step cards & connector ticks
        float radius = dp(10f);
        for (RowGeometry geom : rows) {
            int hue = laneColor(ctx, geom.placed.colorIndex);
            boolean isSelected = geom.placed.point.id.equals(selectedId);

            // Connector tick from metro dot to step card
            strokePaint.setColor(withAlpha(hue, isSelected ? 220 : 88));
            strokePaint.setStrokeWidth(dp(isSelected ? 1.8f : 1.1f));
            canvas.drawLine(geom.nodeX + dp(7.5f), geom.nodeY, geom.cardRect.left, geom.nodeY, strokePaint);

            // Card surface
            fillPaint.setColor(isSelected ? accentSoft : cardBg);
            canvas.drawRoundRect(geom.cardRect, radius, radius, fillPaint);

            strokePaint.setColor(isSelected ? accentColor : borderColor);
            strokePaint.setStrokeWidth(dp(isSelected ? 1.6f : 0.9f));
            canvas.drawRoundRect(geom.cardRect, radius, radius, strokePaint);

            // Subtle left accent strip on card
            sharedRect.set(geom.cardRect.left, geom.cardRect.top + dp(6f),
                    geom.cardRect.left + dp(3f), geom.cardRect.bottom - dp(6f));
            fillPaint.setColor(hue);
            canvas.drawRoundRect(sharedRect, dp(1.5f), dp(1.5f), fillPaint);

            // Meta row inside card
            float cx = geom.cardRect.left + dp(10f);
            float metaBaseline = geom.cardRect.top + dp(19f);
            float maxMetaRight = geom.cardRect.right - dp(22f);

            if (!geom.laneBadge.isEmpty()) {
                String badge = TextUtils.ellipsize(geom.laneBadge, badgePaint, dp(96f), TextUtils.TruncateAt.END).toString();
                float bw = badgePaint.measureText(badge);
                sharedRect.set(cx, geom.cardRect.top + dp(7.5f), cx + bw + dp(10f), geom.cardRect.top + dp(22.5f));
                fillPaint.setColor(withAlpha(hue, dark ? 44 : 26));
                canvas.drawRoundRect(sharedRect, dp(7.5f), dp(7.5f), fillPaint);
                badgePaint.setColor(hue);
                canvas.drawText(badge, cx + dp(5f), metaBaseline - dp(0.5f), badgePaint);
                cx = sharedRect.right + dp(6f);
            }

            // Date
            metaPaint.setColor(mutedColor);
            canvas.drawText(geom.dateText, cx, metaBaseline, metaPaint);
            cx += metaPaint.measureText(geom.dateText) + dp(6f);

            // Kind pill
            if (cx + dp(30f) < maxMetaRight) {
                int kindFg = kindColor(ctx, geom.placed.point.kind, hue, errColor, mutedColor);
                float kw = badgePaint.measureText(geom.kindText);
                if (cx + kw + dp(10f) <= maxMetaRight) {
                    sharedRect.set(cx, geom.cardRect.top + dp(7.5f), cx + kw + dp(10f), geom.cardRect.top + dp(22.5f));
                    fillPaint.setColor(withAlpha(kindFg, dark ? 40 : 22));
                    canvas.drawRoundRect(sharedRect, dp(7.5f), dp(7.5f), fillPaint);
                    badgePaint.setColor(kindFg);
                    canvas.drawText(geom.kindText, cx + dp(5f), metaBaseline - dp(0.5f), badgePaint);
                    cx = sharedRect.right + dp(5f);
                }
            }

            // Owner badge (decided/requested by project owner)
            if (geom.placed.point.owner) {
                String ownerShort = ctx.getString(R.string.roadmap_owner_short);
                float ow = badgePaint.measureText(ownerShort);
                if (cx + ow + dp(10f) <= maxMetaRight) {
                    sharedRect.set(cx, geom.cardRect.top + dp(7.5f), cx + ow + dp(10f), geom.cardRect.top + dp(22.5f));
                    fillPaint.setColor(ownerBg);
                    canvas.drawRoundRect(sharedRect, dp(7.5f), dp(7.5f), fillPaint);
                    badgePaint.setColor(ownerFg);
                    canvas.drawText(ownerShort, cx + dp(5f), metaBaseline - dp(0.5f), badgePaint);
                    cx = sharedRect.right + dp(5f);
                }
            }

            // Optional side-branch indicator
            if (!geom.branchText.isEmpty()) {
                float brw = metaPaint.measureText(geom.branchText);
                if (cx + brw <= maxMetaRight) {
                    metaPaint.setColor(mutedColor);
                    canvas.drawText(geom.branchText, cx, metaBaseline, metaPaint);
                }
            }

            // Main wrapped label
            labelPaint.setColor(textColor);
            canvas.save();
            canvas.translate(geom.cardRect.left + dp(10f), geom.cardRect.top + dp(28f));
            geom.labelLayout.draw(canvas);
            canvas.restore();

            // Subtle right chevron affordance
            chevronPaint.setColor(isSelected ? accentColor : withAlpha(mutedColor, 145));
            canvas.drawText("›", geom.cardRect.right - dp(14f),
                    geom.cardRect.centerY() + dp(5.5f), chevronPaint);
        }

        // 6. Semantic markers on top of all edges
        for (RowGeometry geom : rows) {
            int hue = laneColor(ctx, geom.placed.colorIndex);
            boolean isSelected = geom.placed.point.id.equals(selectedId);
            if (isSelected) {
                fillPaint.setColor(withAlpha(accentColor, dark ? 70 : 48));
                canvas.drawCircle(geom.nodeX, geom.nodeY, dp(11.5f), fillPaint);
            }
            drawMarker(canvas, fillPaint, strokePaint, sharedPath,
                    geom.placed.point.kind, geom.nodeX, geom.nodeY, density, 1f, hue, bgColor, errColor);
        }
    }

    private void drawVerticalCurve(Canvas canvas, float x1, float y1, float x2, float y2, Paint paint) {
        if (Math.abs(x1 - x2) < 1f) {
            canvas.drawLine(x1, y1, x2, y2, paint);
            return;
        }
        float dy = y2 - y1;
        float bend = Math.min(dp(34f), Math.max(dp(14f), Math.abs(dy) * 0.45f));
        float midY = y2 - (dy >= 0 ? bend : -bend);
        sharedPath.reset();
        sharedPath.moveTo(x1, y1);
        sharedPath.cubicTo(x1, midY, x2, midY, x2, y2);
        canvas.drawPath(sharedPath, paint);
    }

    static void drawMarker(
            Canvas canvas, Paint fill, Paint stroke, Path path,
            String kind, float x, float y, float d, float scale, int hue, int bgColor, int errColor) {
        float s = d * scale;
        if ("turn".equals(kind)) {
            float r = 7.6f * s;
            path.reset();
            path.moveTo(x, y - r);
            path.lineTo(x + r, y);
            path.lineTo(x, y + r);
            path.lineTo(x - r, y);
            path.close();
            fill.setColor(hue);
            canvas.drawPath(path, fill);
            if (scale >= 0.9f) {
                stroke.setColor(bgColor);
                stroke.setStrokeWidth(1.8f * s);
                canvas.drawPath(path, stroke);
            }
            return;
        }
        if ("start".equals(kind)) {
            float r = 6.2f * s;
            fill.setColor(bgColor);
            canvas.drawCircle(x, y, r, fill);
            stroke.setColor(hue);
            stroke.setStrokeWidth(2.6f * s);
            canvas.drawCircle(x, y, r, stroke);
            return;
        }
        if ("fail".equals(kind)) {
            float r = 6.8f * s;
            fill.setColor(bgColor);
            canvas.drawCircle(x, y, r, fill);
            stroke.setColor(errColor);
            stroke.setStrokeWidth(1.9f * s);
            canvas.drawCircle(x, y, r, stroke);
            float c = 2.8f * s;
            canvas.drawLine(x - c, y - c, x + c, y + c, stroke);
            canvas.drawLine(x + c, y - c, x - c, y + c, stroke);
            return;
        }
        float r = 6.4f * s;
        fill.setColor(hue);
        canvas.drawCircle(x, y, r, fill);
        if (scale >= 0.9f) {
            stroke.setColor(bgColor);
            stroke.setStrokeWidth(1.8f * s);
            canvas.drawCircle(x, y, r, stroke);
        }
    }

    @Override
    public boolean onTouchEvent(MotionEvent event) {
        switch (event.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                downX = event.getX();
                downY = event.getY();
                moved = false;
                return true;
            case MotionEvent.ACTION_MOVE:
                if (Math.hypot(event.getX() - downX, event.getY() - downY) > touchSlop) {
                    moved = true;
                }
                return true;
            case MotionEvent.ACTION_UP:
                if (!moved) {
                    RowGeometry hit = hitTest(event.getX(), event.getY());
                    if (hit != null) {
                        performClick();
                        if (listener != null) listener.onSelectPoint(hit.placed.point);
                    }
                }
                return true;
            default:
                return super.onTouchEvent(event);
        }
    }

    @Override
    public boolean performClick() {
        return super.performClick();
    }

    private RowGeometry hitTest(float x, float y) {
        float dotHitR = dp(20f);
        for (RowGeometry geom : rows) {
            if (geom.cardRect.contains(x, y)) return geom;
            if (Math.abs(x - geom.nodeX) <= dotHitR && Math.abs(y - geom.nodeY) <= dotHitR) {
                return geom;
            }
        }
        return null;
    }

    private String kindLabel(String kind) {
        Context ctx = getContext();
        if ("start".equals(kind)) return ctx.getString(R.string.roadmap_kind_start);
        if ("fail".equals(kind)) return ctx.getString(R.string.roadmap_kind_fail);
        if ("turn".equals(kind)) return ctx.getString(R.string.roadmap_kind_turn);
        return ctx.getString(R.string.roadmap_kind_ok);
    }

    private int kindColor(Context ctx, String kind, int laneHue, int errColor, int mutedColor) {
        if ("fail".equals(kind)) return errColor;
        if ("turn".equals(kind)) return laneHue;
        if ("ok".equals(kind)) return Ui.semOk(ctx);
        return mutedColor;
    }

    private float dp(float v) {
        return v * density;
    }

    private int dpInt(float v) {
        return Math.round(v * density);
    }

    private float sp(float v) {
        return v * getResources().getDisplayMetrics().scaledDensity;
    }
}
