/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.LinearGradient;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.RectF;
import android.graphics.Shader;
import android.os.SystemClock;
import android.view.View;

import java.util.ArrayList;
import java.util.List;

/**
 * Lightweight, zero-GC Zhihu-style shimmer skeleton placeholder drawn on a single {@link View}
 * canvas (avoiding hundreds of nested placeholder views).
 *
 * <p>Sweeps a soft diagonal highlight across rounded bone rectangles at 60fps and automatically
 * stops animating whenever detached, hidden, or unfocused.
 */
public final class ShimmerSkeletonView extends View {
    public enum Preset {
        FEED_CARDS,
        DETAIL_BODY,
        LIST_ROWS
    }

    private static final long CYCLE_MS = 1250L;

    private final Preset preset;
    private final int count;
    private final float density;
    private final Paint basePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint shimmerPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Matrix shaderMatrix = new Matrix();
    private final List<Bone> bones = new ArrayList<>();

    private Shader cachedShader;
    private int cachedW = -1;
    private int cachedH = -1;
    private long startUptimeMs;
    private boolean attached;
    private boolean windowFocused = true;
    private boolean running;

    private static final class Bone {
        final RectF rect;
        final float radius;

        Bone(float l, float t, float r, float b, float radius) {
            this.rect = new RectF(l, t, r, b);
            this.radius = radius;
        }
    }

    private final Runnable tick = new Runnable() {
        @Override
        public void run() {
            if (!shouldAnimate()) {
                running = false;
                return;
            }
            invalidate();
            postOnAnimation(this);
        }
    };

    private ShimmerSkeletonView(Context context, Preset preset, int count) {
        super(context);
        this.preset = preset;
        this.count = Math.max(1, count);
        this.density = context.getResources().getDisplayMetrics().density;
        boolean dark = Ui.isDark(context);
        int baseColor = dark ? 0xFF1F2937 : 0xFFECEFF4;
        basePaint.setStyle(Paint.Style.FILL);
        basePaint.setColor(baseColor);
        shimmerPaint.setStyle(Paint.Style.FILL);
        startUptimeMs = SystemClock.uptimeMillis();
    }

    public static ShimmerSkeletonView feedCards(Context c, int count) {
        return new ShimmerSkeletonView(c, Preset.FEED_CARDS, count);
    }

    public static ShimmerSkeletonView detailBody(Context c) {
        return new ShimmerSkeletonView(c, Preset.DETAIL_BODY, 1);
    }

    public static ShimmerSkeletonView listRows(Context c, int count) {
        return new ShimmerSkeletonView(c, Preset.LIST_ROWS, count);
    }

    private float dp(float v) {
        return v * density;
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int w = MeasureSpec.getSize(widthMeasureSpec);
        if (w <= 0) w = getResources().getDisplayMetrics().widthPixels;
        int desiredH;
        if (preset == Preset.FEED_CARDS) {
            desiredH = Math.round(dp(172f * count + 12f));
        } else if (preset == Preset.DETAIL_BODY) {
            desiredH = Math.round(dp(420f));
        } else {
            desiredH = Math.round(dp(86f * count + 12f));
        }
        setMeasuredDimension(w, resolveSize(desiredH, heightMeasureSpec));
    }

    private void rebuildBones(int w) {
        bones.clear();
        float pad = dp(16f);
        float usable = Math.max(dp(120f), w - pad * 2f);
        float rSm = dp(5f);
        float rMd = dp(8f);

        if (preset == Preset.FEED_CARDS) {
            float y = dp(14f);
            for (int i = 0; i < count; i++) {
                // Title line 1 & 2
                bones.add(new Bone(pad, y, pad + usable * 0.84f, y + dp(17f), rSm));
                y += dp(24f);
                bones.add(new Bone(pad, y, pad + usable * 0.52f, y + dp(15f), rSm));
                y += dp(24f);
                // Author avatar circle + author name
                bones.add(new Bone(pad, y, pad + dp(20f), y + dp(20f), dp(10f)));
                bones.add(new Bone(pad + dp(28f), y + dp(4f), pad + dp(116f), y + dp(16f), rSm));
                y += dp(28f);
                // Excerpt lines + right thumbnail box
                float thumbW = dp(96f);
                float textW = Math.max(dp(80f), usable - thumbW - dp(14f));
                bones.add(new Bone(pad, y, pad + textW, y + dp(12f), rSm));
                bones.add(new Bone(pad, y + dp(19f), pad + textW * 0.92f, y + dp(31f), rSm));
                bones.add(new Bone(pad, y + dp(38f), pad + textW * 0.68f, y + dp(50f), rSm));
                bones.add(new Bone(pad + usable - thumbW, y - dp(2f), pad + usable, y + dp(62f), rMd));
                y += dp(68f);
                // Footer action pills
                bones.add(new Bone(pad, y, pad + dp(66f), y + dp(18f), dp(9f)));
                bones.add(new Bone(pad + dp(76f), y + dp(2f), pad + dp(122f), y + dp(16f), rSm));
                y += dp(36f);
            }
        } else if (preset == Preset.DETAIL_BODY) {
            float y = dp(10f);
            // Paragraph 1
            bones.add(new Bone(pad, y, pad + usable, y + dp(13f), rSm));
            y += dp(22f);
            bones.add(new Bone(pad, y, pad + usable * 0.94f, y + dp(13f), rSm));
            y += dp(22f);
            bones.add(new Bone(pad, y, pad + usable * 0.78f, y + dp(13f), rSm));
            y += dp(30f);
            // Media / chart card placeholder
            bones.add(new Bone(pad, y, pad + usable, y + dp(146f), dp(12f)));
            y += dp(164f);
            // Paragraph 2
            bones.add(new Bone(pad, y, pad + usable * 0.96f, y + dp(13f), rSm));
            y += dp(22f);
            bones.add(new Bone(pad, y, pad + usable * 0.88f, y + dp(13f), rSm));
            y += dp(22f);
            bones.add(new Bone(pad, y, pad + usable * 0.56f, y + dp(13f), rSm));
            y += dp(34f);
            // Comments header + 1 comment row skeleton
            bones.add(new Bone(pad, y, pad + dp(96f), y + dp(16f), rSm));
            y += dp(28f);
            bones.add(new Bone(pad, y, pad + dp(28f), y + dp(28f), dp(14f)));
            bones.add(new Bone(pad + dp(38f), y + dp(2f), pad + dp(128f), y + dp(14f), rSm));
            bones.add(new Bone(pad + dp(38f), y + dp(20f), pad + usable * 0.85f, y + dp(32f), rSm));
        } else {
            float y = dp(12f);
            for (int i = 0; i < count; i++) {
                // Tag chip + timestamp
                bones.add(new Bone(pad, y, pad + dp(52f), y + dp(18f), dp(9f)));
                bones.add(new Bone(pad + dp(60f), y, pad + dp(112f), y + dp(18f), dp(9f)));
                bones.add(new Bone(pad + usable - dp(48f), y + dp(3f), pad + usable, y + dp(15f), rSm));
                y += dp(26f);
                // Headline
                bones.add(new Bone(pad, y, pad + usable * (i % 2 == 0 ? 0.82f : 0.72f), y + dp(15f), rSm));
                y += dp(22f);
                // Secondary line
                bones.add(new Bone(pad, y, pad + usable * 0.58f, y + dp(12f), rSm));
                y += dp(36f);
            }
        }
    }

    private boolean shouldAnimate() {
        return attached && windowFocused && getVisibility() == VISIBLE;
    }

    private void syncAnim() {
        if (shouldAnimate()) {
            if (!running) {
                running = true;
                postOnAnimation(tick);
            }
        } else {
            running = false;
            removeCallbacks(tick);
        }
    }

    @Override
    protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        attached = true;
        startUptimeMs = SystemClock.uptimeMillis();
        syncAnim();
    }

    @Override
    protected void onDetachedFromWindow() {
        attached = false;
        running = false;
        removeCallbacks(tick);
        super.onDetachedFromWindow();
    }

    @Override
    protected void onVisibilityChanged(View changedView, int visibility) {
        super.onVisibilityChanged(changedView, visibility);
        syncAnim();
    }

    @Override
    public void onWindowFocusChanged(boolean hasWindowFocus) {
        super.onWindowFocusChanged(hasWindowFocus);
        windowFocused = hasWindowFocus;
        syncAnim();
    }

    @Override
    protected void onDraw(Canvas canvas) {
        int w = getWidth();
        int h = getHeight();
        if (w <= 0 || h <= 0) return;

        if (cachedW != w || cachedH != h || cachedShader == null) {
            cachedW = w;
            cachedH = h;
            rebuildBones(w);
            boolean dark = Ui.isDark(getContext());
            int hi = dark ? 0x26E2E8F0 : 0xA8FFFFFF;
            float bandW = Math.max(dp(140f), w * 0.55f);
            cachedShader = new LinearGradient(
                    0f, 0f, bandW, bandW * 0.25f,
                    new int[] {0x00000000, hi, 0x00000000},
                    new float[] {0f, 0.5f, 1f},
                    Shader.TileMode.CLAMP);
            shimmerPaint.setShader(cachedShader);
        }

        long elapsed = SystemClock.uptimeMillis() - startUptimeMs;
        float progress = (elapsed % CYCLE_MS) / (float) CYCLE_MS;
        float span = w * 1.9f;
        float tx = -w * 0.55f + progress * span;
        shaderMatrix.setTranslate(tx, 0f);
        cachedShader.setLocalMatrix(shaderMatrix);

        for (int i = 0; i < bones.size(); i++) {
            Bone b = bones.get(i);
            canvas.drawRoundRect(b.rect, b.radius, b.radius, basePaint);
            canvas.drawRoundRect(b.rect, b.radius, b.radius, shimmerPaint);
        }
    }
}
