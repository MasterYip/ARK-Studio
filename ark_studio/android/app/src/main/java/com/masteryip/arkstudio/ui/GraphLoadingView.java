/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.animation.ValueAnimator;
import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.view.Gravity;
import android.view.View;
import android.view.animation.AccelerateDecelerateInterpolator;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.R;

/**
 * Clean, modern loading canvas shown while a graph or resource topology initializes.
 * Renders a subtle pulsing graph constellation silhouette behind a floating pill card
 * so the transition into the live canvas never flashes an unstyled box or blank sheet.
 */
public final class GraphLoadingView extends FrameLayout implements Runnable, View.OnClickListener {
    private final SkeletonBackdrop backdrop;
    private final TextView titleView;
    private final TextView hintView;
    private final TextView retryView;
    private Runnable retryAction;
    private int stage;
    private boolean dismissed;

    public GraphLoadingView(Context c, CharSequence title, CharSequence hint) {
        super(c);
        setBackgroundColor(Ui.isDark(c) ? 0xFF0F141C : 0xFFF6F7F9);
        setElevation(Ui.dp(c, 4));
        setClickable(true);

        backdrop = new SkeletonBackdrop(c);
        addView(backdrop, new LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT));

        LinearLayout pill = Ui.row(c);
        pill.setGravity(Gravity.CENTER_VERTICAL);
        pill.setBackground(Ui.rounded(Ui.color(c, R.color.ark_modal), Ui.border(c), c, 18));
        pill.setElevation(Ui.dp(c, 3));
        pill.setPadding(Ui.dp(c, 18), Ui.dp(c, 14), Ui.dp(c, 20), Ui.dp(c, 14));

        ProgressBar spinner = new ProgressBar(c, null, android.R.attr.progressBarStyleSmall);
        spinner.setIndeterminate(true);
        spinner.setIndeterminateTintList(ColorStateList.valueOf(Ui.accent(c)));
        int sp = Ui.dp(c, 22);
        pill.addView(spinner, Ui.margins(c, sp, sp, 0, 0, 12, 0));

        LinearLayout copy = Ui.column(c);
        titleView = Ui.label(c, title == null ? "" : title, 14f, Ui.text(c), true);
        titleView.setSingleLine(true);
        copy.addView(titleView);

        hintView = Ui.label(c, hint == null ? "" : hint, 12f, Ui.muted(c), false);
        hintView.setSingleLine(true);
        hintView.setVisibility(hint != null && hint.length() > 0 ? VISIBLE : GONE);
        copy.addView(hintView, Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 2, 0, 0));

        retryView = Ui.mediumLabel(c, c.getString(R.string.graph_loading_slow_hint),
                11.5f, Ui.accent(c));
        retryView.setSingleLine(true);
        retryView.setBackground(Ui.rounded(Ui.accentSoft(c), 0, c, 999));
        retryView.setPadding(Ui.dp(c, 10), Ui.dp(c, 4), Ui.dp(c, 10), Ui.dp(c, 4));
        retryView.setVisibility(GONE);
        Ui.clickable(retryView, this);
        copy.addView(retryView, Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 6, 0, 0));

        pill.addView(copy, Ui.lp(Ui.WRAP, Ui.WRAP));

        LayoutParams cardLp = new LayoutParams(LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT, Gravity.CENTER);
        int margin = Ui.dp(c, 24);
        cardLp.setMargins(margin, margin, margin, margin);
        addView(pill, cardLp);
        scheduleStage();
    }

    public GraphLoadingView withRetry(Runnable action) {
        this.retryAction = action;
        return this;
    }

    private void scheduleStage() {
        removeCallbacks(this);
        stage = 0;
        postDelayed(this, 1200L);
    }

    @Override
    public void run() {
        if (dismissed || getVisibility() != VISIBLE) return;
        if (stage == 0) {
            stage = 1;
            hintView.setText(R.string.graph_loading_stage_canvas);
            hintView.setVisibility(VISIBLE);
            postDelayed(this, 1800L);
        } else if (retryAction != null) {
            retryView.setVisibility(VISIBLE);
        } else {
            hintView.setText(R.string.graph_loading_slow_hint);
            hintView.setVisibility(VISIBLE);
        }
    }

    @Override
    public void onClick(View v) {
        if (retryAction != null) {
            retryView.setVisibility(GONE);
            hintView.setText(R.string.graph_loading_stage_canvas);
            hintView.setVisibility(VISIBLE);
            retryAction.run();
            scheduleStage();
        }
    }

    public void setStatus(CharSequence title, CharSequence hint) {
        if (title != null) titleView.setText(title);
        if (hint != null && hint.length() > 0) {
            hintView.setText(hint);
            hintView.setVisibility(VISIBLE);
        } else {
            hintView.setVisibility(GONE);
        }
    }

    /** Smoothly fades out and invokes {@code onGone} once hidden. */
    public void dismiss(Runnable onGone) {
        if (dismissed) return;
        dismissed = true;
        removeCallbacks(this);
        backdrop.stop();
        animate().alpha(0f).setDuration(120).withEndAction(() -> {
            setVisibility(GONE);
            if (onGone != null) onGone.run();
        }).start();
    }

    @Override
    protected void onDetachedFromWindow() {
        removeCallbacks(this);
        backdrop.stop();
        super.onDetachedFromWindow();
    }

    /** Subtle pulsing geometric node-link skeleton drawn cleanly on the canvas background. */
    private static final class SkeletonBackdrop extends View {
        private static final float[][] NODES = {
                {0.20f, 0.24f, 6.5f},
                {0.46f, 0.19f, 8.5f},
                {0.76f, 0.26f, 7.0f},
                {0.28f, 0.43f, 7.5f},
                {0.72f, 0.44f, 6.5f},
                {0.18f, 0.68f, 6.0f},
                {0.42f, 0.74f, 8.0f},
                {0.68f, 0.70f, 7.5f},
                {0.84f, 0.58f, 5.5f},
                {0.54f, 0.82f, 5.5f}
        };
        private static final int[][] EDGES = {
                {0, 1}, {1, 2}, {0, 3}, {1, 3}, {1, 4}, {2, 4},
                {3, 5}, {3, 6}, {4, 7}, {4, 8}, {5, 6}, {6, 7}, {6, 9}, {7, 9}
        };

        private final Paint edgePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Paint fillPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Paint ringPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Paint dotGridPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final float density;
        private final int baseEdge;
        private final int baseNode;
        private final int accentColor;
        private float pulse = 0.55f;
        private ValueAnimator animator;

        SkeletonBackdrop(Context c) {
            super(c);
            density = c.getResources().getDisplayMetrics().density;
            int border = Ui.border(c);
            accentColor = Ui.accent(c);
            baseEdge = ColorUtils.setAlphaComponent(border, 130);
            baseNode = ColorUtils.setAlphaComponent(border, 175);
            edgePaint.setStyle(Paint.Style.STROKE);
            edgePaint.setStrokeWidth(Math.max(1f, 1.15f * density));
            fillPaint.setStyle(Paint.Style.FILL);
            ringPaint.setStyle(Paint.Style.STROKE);
            ringPaint.setStrokeWidth(Math.max(1f, 1.5f * density));
            dotGridPaint.setStyle(Paint.Style.FILL);
            dotGridPaint.setColor(ColorUtils.setAlphaComponent(border, 75));
        }

        @Override
        protected void onAttachedToWindow() {
            super.onAttachedToWindow();
            if (animator == null) {
                animator = ValueAnimator.ofFloat(0.45f, 1.0f);
                animator.setDuration(1300);
                animator.setRepeatCount(ValueAnimator.INFINITE);
                animator.setRepeatMode(ValueAnimator.REVERSE);
                animator.setInterpolator(new AccelerateDecelerateInterpolator());
                animator.addUpdateListener(a -> {
                    pulse = (float) a.getAnimatedValue();
                    invalidate();
                });
                animator.start();
            }
        }

        void stop() {
            if (animator != null) {
                animator.cancel();
                animator = null;
            }
        }

        @Override
        protected void onDetachedFromWindow() {
            stop();
            super.onDetachedFromWindow();
        }

        @Override
        protected void onDraw(Canvas canvas) {
            int w = getWidth();
            int h = getHeight();
            if (w <= 0 || h <= 0) return;

            // Subtle dot grid echoing desktop canvas
            float step = 28f * density;
            float dotR = Math.max(1f, 1.0f * density);
            for (float y = step * 0.5f; y < h; y += step) {
                for (float x = step * 0.5f; x < w; x += step) {
                    canvas.drawCircle(x, y, dotR, dotGridPaint);
                }
            }

            edgePaint.setColor(ColorUtils.setAlphaComponent(baseEdge, Math.round(70 + 60 * pulse)));
            for (int[] e : EDGES) {
                float[] a = NODES[e[0]];
                float[] b = NODES[e[1]];
                canvas.drawLine(a[0] * w, a[1] * h, b[0] * w, b[1] * h, edgePaint);
            }

            for (int i = 0; i < NODES.length; i++) {
                float cx = NODES[i][0] * w;
                float cy = NODES[i][1] * h;
                float r = NODES[i][2] * density;
                boolean accent = (i == 1 || i == 3 || i == 6);
                int alphaFill = Math.round((accent ? 45 : 80) * pulse);
                int alphaRing = Math.round((accent ? 130 : 120) * pulse);
                fillPaint.setColor(ColorUtils.setAlphaComponent(accent ? accentColor : baseNode, alphaFill));
                ringPaint.setColor(ColorUtils.setAlphaComponent(accent ? accentColor : baseNode, alphaRing));
                canvas.drawCircle(cx, cy, r, fillPaint);
                canvas.drawCircle(cx, cy, r, ringPaint);
            }
        }
    }
}
