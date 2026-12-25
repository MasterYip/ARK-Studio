/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.view.View;

import com.masteryip.arkstudio.model.ResearchTreeLayout;

/**
 * Lightweight custom tree-rail view drawing crisp ancestor vertical guide lines,
 * rounded branch connectors (├ / ╰), a centered disclosure chevron for parent nodes,
 * and aligned node markers for leaf nodes (T-0859).
 */
public final class ResearchTreeGuideView extends View {
    private final ResearchTreeLayout.RowSpec spec;
    private final boolean active;
    private final boolean dark;
    private final float density;

    private final Paint guidePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint chevronPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint badgePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint dotPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path elbowPath = new Path();
    private final Path chevronPath = new Path();
    private final RectF badgeRect = new RectF();

    public ResearchTreeGuideView(
            Context context,
            ResearchTreeLayout.RowSpec spec,
            boolean active,
            Runnable onFold,
            String foldContentDescription) {
        super(context);
        this.spec = spec;
        this.active = active;
        this.dark = Ui.isDark(context);
        this.density = context.getResources().getDisplayMetrics().density;

        int accent = Ui.accent(context);
        int guideColor = dark
                ? Color.argb(122, 148, 163, 184)
                : Color.argb(115, 100, 116, 139);
        guidePaint.setStyle(Paint.Style.STROKE);
        guidePaint.setStrokeWidth(dp(1.25f));
        guidePaint.setStrokeCap(Paint.Cap.ROUND);
        guidePaint.setColor(guideColor);

        chevronPaint.setStyle(Paint.Style.STROKE);
        chevronPaint.setStrokeWidth(dp(1.75f));
        chevronPaint.setStrokeCap(Paint.Cap.ROUND);
        chevronPaint.setStrokeJoin(Paint.Join.ROUND);
        chevronPaint.setColor(
                active
                        ? accent
                        : (dark ? Color.argb(230, 203, 213, 225) : Color.argb(225, 71, 85, 105)));

        badgePaint.setStyle(Paint.Style.FILL);
        badgePaint.setColor(
                active
                        ? Ui.accentSoft(context)
                        : (dark ? Color.argb(24, 255, 255, 255) : Color.argb(16, 15, 23, 42)));

        dotPaint.setColor(
                active
                        ? accent
                        : (spec.visualDepth == 0
                                ? (dark ? Color.argb(175, 148, 163, 184) : Color.argb(165, 100, 116, 139))
                                : (dark ? Color.argb(185, 148, 163, 184) : Color.argb(175, 100, 116, 139))));

        if (spec.hasChildren && onFold != null) {
            setClickable(true);
            setFocusable(true);
            if (foldContentDescription != null && !foldContentDescription.isEmpty()) {
                setContentDescription(foldContentDescription);
            }
            setOnClickListener(Async.click(onFold));
        }
    }

    public int railWidthPx() {
        return Math.round(dp(ResearchTreeLayout.railWidthDp(spec.visualDepth)));
    }

    private float dp(float v) {
        return v * density;
    }

    private float colCenterPx(int depthCol) {
        return dp(ResearchTreeLayout.slotCenterDp(depthCol));
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int w = railWidthPx();
        int minH = Math.round(dp(ResearchTreeLayout.minRowHeightDp(spec.visualDepth)));
        int h = resolveSize(minH, heightMeasureSpec);
        setMeasuredDimension(w, Math.max(h, minH));
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        float h = getHeight();
        if (h <= 0f) return;

        int vd = spec.visualDepth;
        // Anchor marker near the title line on taller rows while staying centered on compact rows.
        float cy = Math.min(h * 0.5f, dp(21f));
        float cx = colCenterPx(vd);

        // 1. Continuous vertical pass-through lines for ancestor levels that have remaining siblings.
        for (int col = 0; col < spec.ancestorHasNext.length; col++) {
            if (spec.ancestorHasNext[col]) {
                float x = colCenterPx(col);
                canvas.drawLine(x, 0f, x, h, guidePaint);
            }
        }

        // 2. Branch connector from parent column (vd - 1) to this row's indicator slot (vd).
        if (vd > 0) {
            float px = colCenterPx(vd - 1);
            float endX = spec.hasChildren ? (cx - dp(10.5f)) : (cx - dp(4.5f));
            float radius = Math.min(dp(5f), Math.max(0f, endX - px));
            if (spec.isLastSibling) {
                elbowPath.reset();
                elbowPath.moveTo(px, 0f);
                elbowPath.lineTo(px, Math.max(0f, cy - radius));
                elbowPath.quadTo(px, cy, px + radius, cy);
                if (endX > px + radius) {
                    elbowPath.lineTo(endX, cy);
                }
                canvas.drawPath(elbowPath, guidePaint);
            } else {
                canvas.drawLine(px, 0f, px, h, guidePaint);
                if (endX > px) {
                    canvas.drawLine(px, cy, endX, cy, guidePaint);
                }
            }
        }

        // 3. Downward stem from an expanded parent's chevron straight to the bottom edge.
        if (spec.hasChildren && spec.hasVisibleChildren && !spec.folded) {
            float stemTop = cy + dp(10.5f);
            if (stemTop < h) {
                canvas.drawLine(cx, stemTop, cx, h, guidePaint);
            }
        }

        // 4. Node indicator: disclosure chevron pill for parent nodes, crisp dot/ring for leaves.
        if (spec.hasChildren) {
            float half = dp(9.5f);
            badgeRect.set(cx - half, cy - half, cx + half, cy + half);
            canvas.drawRoundRect(badgeRect, dp(5.5f), dp(5.5f), badgePaint);

            chevronPath.reset();
            if (spec.folded) {
                chevronPath.moveTo(cx - dp(1.6f), cy - dp(3.5f));
                chevronPath.lineTo(cx + dp(2.2f), cy);
                chevronPath.lineTo(cx - dp(1.6f), cy + dp(3.5f));
            } else {
                chevronPath.moveTo(cx - dp(3.5f), cy - dp(1.5f));
                chevronPath.lineTo(cx, cy + dp(2.2f));
                chevronPath.lineTo(cx + dp(3.5f), cy - dp(1.5f));
            }
            canvas.drawPath(chevronPath, chevronPaint);
        } else if (vd == 0) {
            // Top-level leaf (e.g. standalone line): subtle ring centered at the exact same X as parent chevrons.
            dotPaint.setStyle(active ? Paint.Style.FILL : Paint.Style.STROKE);
            dotPaint.setStrokeWidth(dp(1.5f));
            canvas.drawCircle(cx, cy, dp(3.0f), dotPaint);
        } else {
            // Nested leaf at the end of a branch arm: crisp filled terminal dot.
            dotPaint.setStyle(Paint.Style.FILL);
            canvas.drawCircle(cx, cy, dp(2.4f), dotPaint);
        }
    }

    /** Subtle hierarchy-aware title color: full primary at depth 0–1, slightly softer at depth >= 2. */
    public static int titleColor(Context context, int depth, boolean active) {
        if (active) return Ui.accent(context);
        int text = Ui.text(context);
        if (depth <= 1) return text;
        int muted = Ui.muted(context);
        return blendColor(text, muted, 0.22f);
    }

    private static int blendColor(int a, int b, float ratio) {
        float inv = 1f - ratio;
        int alpha = Math.round(Color.alpha(a) * inv + Color.alpha(b) * ratio);
        int r = Math.round(Color.red(a) * inv + Color.red(b) * ratio);
        int g = Math.round(Color.green(a) * inv + Color.green(b) * ratio);
        int bl = Math.round(Color.blue(a) * inv + Color.blue(b) * ratio);
        return Color.argb(alpha, r, g, bl);
    }
}
