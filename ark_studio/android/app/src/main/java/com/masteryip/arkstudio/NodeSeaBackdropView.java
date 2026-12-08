/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RadialGradient;
import android.graphics.Shader;
import android.os.SystemClock;
import android.util.AttributeSet;
import android.view.Gravity;
import android.view.View;
import android.view.animation.DecelerateInterpolator;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.List;
import java.util.Random;

/**
 * 3D perspective "Node-Sea" canvas backdrop for the ARK Studio cold-launch splash screen.
 *
 * <p>Projects a deterministic constellation of 82 nodes arranged in a 3D surrounding shell with a
 * serene central clearing around the ARK Studio prism logo. Uses real perspective depth cueing,
 * soft halos, subtle nearest-neighbor filaments, and low atmospheric opacity in both Dark and
 * Light themes. Automatically pauses animation whenever detached, hidden, or unfocused.
 */
public class NodeSeaBackdropView extends View {
    private static final long SEED = 0xA8C57D10L;
    private static final int NODE_COUNT = 82;
    private static final float CAMERA_DIST = 1.55f;
    private static final float FOCAL_LENGTH = 1.35f;
    private static final float MAX_EDGE_DIST = 0.56f;
    private static final int MAX_EDGES = 132;

    private static final class Node3D {
        final float x;
        final float y;
        final float z;
        final float baseRadiusDp;
        final int colorIndex;
        final float phase;
        final float driftSpeed;
        final float driftAmp;

        Node3D(float x, float y, float z, float baseRadiusDp, int colorIndex,
               float phase, float driftSpeed, float driftAmp) {
            this.x = x;
            this.y = y;
            this.z = z;
            this.baseRadiusDp = baseRadiusDp;
            this.colorIndex = colorIndex;
            this.phase = phase;
            this.driftSpeed = driftSpeed;
            this.driftAmp = driftAmp;
        }
    }

    private static final class Edge3D {
        final int a;
        final int b;
        final float distFactor;

        Edge3D(int a, int b, float distFactor) {
            this.a = a;
            this.b = b;
            this.distFactor = distFactor;
        }
    }

    private final Node3D[] nodes;
    private final Edge3D[] edges;

    // Pre-allocated per-frame projection buffers (zero GC pressure in onDraw).
    private final float[] projX = new float[NODE_COUNT];
    private final float[] projY = new float[NODE_COUNT];
    private final float[] projZ = new float[NODE_COUNT];
    private final float[] projR = new float[NODE_COUNT];
    private final float[] projMask = new float[NODE_COUNT];
    private final float[] projDepth = new float[NODE_COUNT];
    private final int[] sortOrder = new int[NODE_COUNT];

    private final Paint bgPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint edgePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint haloPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint corePaint = new Paint(Paint.ANTI_ALIAS_FLAG);

    private final boolean dark;
    private final int[] palette;
    private final int bgCenterColor;
    private final int bgEdgeColor;
    private final float density;

    private Shader cachedBgShader;
    private int cachedW = -1;
    private int cachedH = -1;

    private long startUptimeMs;
    private boolean attached;
    private boolean windowFocused = true;
    private boolean animRunning;
    private boolean stoppedManually;

    private final Runnable frameTick = new Runnable() {
        @Override
        public void run() {
            if (!shouldAnimate()) {
                animRunning = false;
                return;
            }
            invalidate();
            postOnAnimation(this);
        }
    };

    public NodeSeaBackdropView(Context context) {
        this(context, null);
    }

    public NodeSeaBackdropView(Context context, AttributeSet attrs) {
        super(context, attrs);
        this.density = context.getResources().getDisplayMetrics().density;
        this.dark = Ui.isDark(context);
        if (dark) {
            this.bgCenterColor = 0xFF101829;
            this.bgEdgeColor = 0xFF0B101B;
            this.palette = new int[] {0xFF3B82F6, 0xFF38BDF8, 0xFF818CF8};
        } else {
            this.bgCenterColor = 0xFFFAFBFD;
            this.bgEdgeColor = 0xFFF0F5FC;
            this.palette = new int[] {0xFF2563EB, 0xFF0284C7, 0xFF6366F1};
        }

        edgePaint.setStyle(Paint.Style.STROKE);
        edgePaint.setStrokeCap(Paint.Cap.ROUND);
        haloPaint.setStyle(Paint.Style.FILL);
        corePaint.setStyle(Paint.Style.FILL);

        this.nodes = generateNodes();
        this.edges = buildEdges(this.nodes);
        for (int i = 0; i < NODE_COUNT; i++) {
            sortOrder[i] = i;
        }
        this.startUptimeMs = SystemClock.uptimeMillis();
    }

    private static Node3D[] generateNodes() {
        Random rnd = new Random(SEED);
        Node3D[] arr = new Node3D[NODE_COUNT];
        int idx = 0;

        // Band 1: Inner-mid surrounding ring (32 nodes)
        int band1 = 32;
        for (int i = 0; i < band1; i++) {
            float angle = (float) ((2.0 * Math.PI * i) / band1 + (rnd.nextFloat() - 0.5f) * 0.24f);
            float radius = 0.56f + rnd.nextFloat() * 0.36f;
            float x = (float) Math.cos(angle) * radius;
            float y = (float) Math.sin(angle) * radius;
            float z = -0.52f + rnd.nextFloat() * 1.25f;
            arr[idx++] = new Node3D(
                    x, y, z,
                    2.4f + rnd.nextFloat() * 2.0f,
                    i % 3,
                    rnd.nextFloat() * 6.283185f,
                    0.38f + rnd.nextFloat() * 0.42f,
                    0.025f + rnd.nextFloat() * 0.032f);
        }

        // Band 2: Outer peripheral sweep framing edges & corners (34 nodes)
        int band2 = 34;
        for (int i = 0; i < band2; i++) {
            float angle = (float) ((2.0 * Math.PI * i) / band2 + (rnd.nextFloat() - 0.5f) * 0.28f);
            float radius = 0.88f + rnd.nextFloat() * 0.52f;
            float x = (float) Math.cos(angle) * radius;
            float y = (float) Math.sin(angle) * radius;
            float z = -0.78f + rnd.nextFloat() * 1.72f;
            arr[idx++] = new Node3D(
                    x, y, z,
                    2.6f + rnd.nextFloat() * 2.2f,
                    (i + 1) % 3,
                    rnd.nextFloat() * 6.283185f,
                    0.32f + rnd.nextFloat() * 0.45f,
                    0.030f + rnd.nextFloat() * 0.035f);
        }

        // Band 3: Deep far-field background anchors (16 nodes)
        int band3 = NODE_COUNT - idx;
        for (int i = 0; i < band3; i++) {
            float angle = (float) ((2.0 * Math.PI * i) / band3 + rnd.nextFloat() * 0.45f);
            float radius = 0.46f + rnd.nextFloat() * 0.96f;
            float x = (float) Math.cos(angle) * radius;
            float y = (float) Math.sin(angle) * radius;
            float z = 0.62f + rnd.nextFloat() * 0.72f;
            arr[idx++] = new Node3D(
                    x, y, z,
                    1.9f + rnd.nextFloat() * 1.3f,
                    (i + 2) % 3,
                    rnd.nextFloat() * 6.283185f,
                    0.25f + rnd.nextFloat() * 0.30f,
                    0.020f + rnd.nextFloat() * 0.025f);
        }
        return arr;
    }

    private static Edge3D[] buildEdges(Node3D[] nodes) {
        List<Edge3D> list = new ArrayList<>(MAX_EDGES);
        int[] degree = new int[nodes.length];
        float maxDistSq = MAX_EDGE_DIST * MAX_EDGE_DIST;

        // Collect all valid nearby pairs, then keep the cleanest local neighborhood filaments.
        List<int[]> candidates = new ArrayList<>();
        List<Float> dists = new ArrayList<>();
        for (int i = 0; i < nodes.length; i++) {
            for (int j = i + 1; j < nodes.length; j++) {
                float dx = nodes[i].x - nodes[j].x;
                float dy = nodes[i].y - nodes[j].y;
                float dz = nodes[i].z - nodes[j].z;
                float dSq = dx * dx + dy * dy + dz * dz;
                if (dSq <= maxDistSq) {
                    candidates.add(new int[] {i, j});
                    dists.add((float) Math.sqrt(dSq));
                }
            }
        }

        // Sort candidate pairs by 3D distance ascending so closest structural edges win first.
        Integer[] order = new Integer[candidates.size()];
        for (int i = 0; i < order.length; i++) order[i] = i;
        java.util.Arrays.sort(order, (a, b) -> Float.compare(dists.get(a), dists.get(b)));

        for (int idx : order) {
            if (list.size() >= MAX_EDGES) break;
            int[] pair = candidates.get(idx);
            int a = pair[0];
            int b = pair[1];
            if (degree[a] >= 4 || degree[b] >= 4) continue;
            float d = dists.get(idx);
            float distFactor = 1.0f - (d / MAX_EDGE_DIST);
            list.add(new Edge3D(a, b, distFactor));
            degree[a]++;
            degree[b]++;
        }
        return list.toArray(new Edge3D[0]);
    }

    private boolean shouldAnimate() {
        return attached && !stoppedManually && windowFocused && getVisibility() == VISIBLE;
    }

    public void startAnimation() {
        stoppedManually = false;
        updateAnimationState();
    }

    public void stopAnimation() {
        stoppedManually = true;
        animRunning = false;
        removeCallbacks(frameTick);
    }

    private void updateAnimationState() {
        if (shouldAnimate()) {
            if (!animRunning) {
                animRunning = true;
                postOnAnimation(frameTick);
            }
        } else {
            animRunning = false;
            removeCallbacks(frameTick);
        }
    }

    @Override
    protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        attached = true;
        startUptimeMs = SystemClock.uptimeMillis();
        updateAnimationState();
    }

    @Override
    protected void onDetachedFromWindow() {
        attached = false;
        animRunning = false;
        removeCallbacks(frameTick);
        super.onDetachedFromWindow();
    }

    @Override
    protected void onVisibilityChanged(View changedView, int visibility) {
        super.onVisibilityChanged(changedView, visibility);
        updateAnimationState();
    }

    @Override
    public void onWindowFocusChanged(boolean hasWindowFocus) {
        super.onWindowFocusChanged(hasWindowFocus);
        windowFocused = hasWindowFocus;
        updateAnimationState();
    }

    @Override
    protected void onDraw(Canvas canvas) {
        int w = getWidth();
        int h = getHeight();
        if (w <= 0 || h <= 0) return;

        if (cachedBgShader == null || cachedW != w || cachedH != h) {
            cachedW = w;
            cachedH = h;
            float gradR = Math.max(w, h) * 0.72f;
            cachedBgShader = new RadialGradient(
                    w * 0.5f, h * 0.38f, gradR,
                    bgCenterColor, bgEdgeColor, Shader.TileMode.CLAMP);
            bgPaint.setShader(cachedBgShader);
        }
        canvas.drawRect(0, 0, w, h, bgPaint);

        float cx = w * 0.5f;
        float cy = h * 0.39f;
        float minDim = Math.min(w, h);
        float scale = minDim * 0.56f;
        float aspectY = Math.max(1.0f, Math.min(1.42f, h / (float) w));

        float t = (SystemClock.uptimeMillis() - startUptimeMs) * 0.001f;
        float yaw = 0.22f * (float) Math.sin(t * 0.28f) + t * 0.055f;
        float pitch = 0.14f * (float) Math.sin(t * 0.21f + 0.7f);
        float roll = 0.05f * (float) Math.cos(t * 0.17f);

        float cosY = (float) Math.cos(yaw), sinY = (float) Math.sin(yaw);
        float cosP = (float) Math.cos(pitch), sinP = (float) Math.sin(pitch);
        float cosR = (float) Math.cos(roll), sinR = (float) Math.sin(roll);

        // 1. Project every 3D node through perspective camera.
        for (int i = 0; i < NODE_COUNT; i++) {
            Node3D n = nodes[i];
            float bob = (float) Math.sin(t * n.driftSpeed + n.phase) * n.driftAmp;
            float bx = n.x + bob * 0.6f;
            float by = n.y + (float) Math.cos(t * n.driftSpeed * 0.85f + n.phase) * n.driftAmp;
            float bz = n.z + bob;

            // Rotate yaw (around Y)
            float x1 = bx * cosY + bz * sinY;
            float z1 = -bx * sinY + bz * cosY;
            // Rotate pitch (around X)
            float y2 = by * cosP - z1 * sinP;
            float z2 = by * sinP + z1 * cosP;
            // Rotate roll (around Z)
            float x3 = x1 * cosR - y2 * sinR;
            float y3 = x1 * sinR + y2 * cosR;

            float zCam = z2 + CAMERA_DIST;
            if (zCam < 0.45f) zCam = 0.45f;
            if (zCam > 2.65f) zCam = 2.65f;

            float persp = FOCAL_LENGTH / zCam;
            float sx = cx + x3 * persp * scale;
            float sy = cy + y3 * persp * scale * aspectY;

            projX[i] = sx;
            projY[i] = sy;
            projZ[i] = zCam;
            projR[i] = n.baseRadiusDp * density * persp;

            // Normalized depth strength: nearer = 1.0, far = 0.24
            float depthNorm = 1.0f - ((zCam - 0.45f) / (2.65f - 0.45f));
            projDepth[i] = 0.24f + 0.76f * clamp01(depthNorm);

            // Smooth elliptical clearing mask around the centered horizontal brand lockup + slogan
            float dx = sx - cx;
            float dy = sy - cy;
            float rx = minDim * 0.42f;
            float ry = minDim * 0.23f;
            float ellipDist = (float) Math.hypot(dx / rx, dy / ry);
            projMask[i] = smoothstep(0.72f, 1.28f, ellipDist);
        }

        // 2. Draw subtle perspective edges first (strictly low opacity: 0.04..0.13 => alpha 10..34).
        int edgeColor = palette[0];
        for (Edge3D e : edges) {
            int a = e.a;
            int b = e.b;
            float mask = Math.min(projMask[a], projMask[b]);
            if (mask <= 0.02f) continue;

            // Also check midpoint so edges never slice across the center brand clearing.
            float midX = (projX[a] + projX[b]) * 0.5f - cx;
            float midY = (projY[a] + projY[b]) * 0.5f - cy;
            float midEllip = (float) Math.hypot(midX / (minDim * 0.40f), midY / (minDim * 0.21f));
            float midMask = smoothstep(0.68f, 1.22f, midEllip);
            float combinedMask = mask * midMask;
            if (combinedMask <= 0.02f) continue;

            float avgDepth = (projDepth[a] + projDepth[b]) * 0.5f;
            float weight = clamp01(combinedMask * avgDepth * (0.45f + 0.55f * e.distFactor));
            int alpha = Math.round(10f + weight * 24f); // 10..34 out of 255
            if (alpha <= 6) continue;

            edgePaint.setColor(ColorUtils.setAlphaComponent(edgeColor, alpha));
            edgePaint.setStrokeWidth((0.8f + 0.4f * avgDepth) * density);
            canvas.drawLine(projX[a], projY[a], projX[b], projY[b], edgePaint);
        }

        // 3. Depth-sort nodes back-to-front (insertion sort on 82 items is ~O(n) across frames).
        for (int i = 1; i < NODE_COUNT; i++) {
            int key = sortOrder[i];
            float keyZ = projZ[key];
            int j = i - 1;
            while (j >= 0 && projZ[sortOrder[j]] < keyZ) {
                sortOrder[j + 1] = sortOrder[j];
                j--;
            }
            sortOrder[j + 1] = key;
        }

        // 4. Draw soft halos and tiny crisp cores back-to-front (strictly low opacity).
        for (int k = 0; k < NODE_COUNT; k++) {
            int i = sortOrder[k];
            float mask = projMask[i];
            if (mask <= 0.02f) continue;

            float sx = projX[i];
            float sy = projY[i];
            float r = projR[i];
            if (sx < -r * 4f || sx > w + r * 4f || sy < -r * 4f || sy > h + r * 4f) continue;

            float strength = clamp01(mask * projDepth[i]);
            int baseColor = palette[nodes[i].colorIndex];

            // Outer soft halo: alpha 0.05..0.12 (12..30)
            int haloAlpha = Math.round((12f + 18f * strength) * mask);
            if (haloAlpha > 3) {
                haloPaint.setColor(ColorUtils.setAlphaComponent(baseColor, haloAlpha));
                canvas.drawCircle(sx, sy, r * 2.45f, haloPaint);
            }

            // Crisp core dot: alpha 0.14..0.32 (36..82)
            int coreAlpha = Math.round((36f + 46f * strength) * mask);
            if (coreAlpha > 6) {
                corePaint.setColor(ColorUtils.setAlphaComponent(baseColor, coreAlpha));
                canvas.drawCircle(sx, sy, r, corePaint);
            }
        }
    }

    private static float clamp01(float v) {
        return v < 0f ? 0f : (v > 1f ? 1f : v);
    }

    private static float smoothstep(float edge0, float edge1, float x) {
        float u = clamp01((x - edge0) / (edge1 - edge0));
        return u * u * (3f - 2f * u);
    }

    /**
     * Composes the full-screen cold-launch splash overlay with {@link NodeSeaBackdropView} behind
     * and the official ARK Studio SVG brand lockup plus website slogan centered in front.
     */
    public static SplashOverlay createSplashOverlay(Context c) {
        FrameLayout root = new FrameLayout(c);
        root.setClickable(true);
        root.setFocusable(true);

        NodeSeaBackdropView backdrop = new NodeSeaBackdropView(c);
        root.addView(backdrop, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        LinearLayout center = Ui.column(c);
        center.setGravity(Gravity.CENTER_HORIZONTAL);
        center.setPadding(Ui.dp(c, 28), Ui.dp(c, 16), Ui.dp(c, 28), Ui.dp(c, 24));

        // Official horizontal ARK Studio lockup SVG (227.1584 x 49 aspect ratio -> 248dp x 54dp)
        boolean dark = Ui.isDark(c);
        ImageView lockup = new ImageView(c);
        lockup.setImageResource(dark ? R.drawable.ic_ark_lockup_dark : R.drawable.ic_ark_lockup_light);
        lockup.setScaleType(ImageView.ScaleType.FIT_CENTER);
        lockup.setContentDescription(c.getString(R.string.app_name));
        center.addView(lockup, Ui.lp(Ui.dp(c, 248), Ui.dp(c, 54)));

        // Official website slogan underneath the lockup, matched to the SVG "Studio" ink tone
        TextView slogan = Ui.label(c, c.getString(R.string.splash_slogan), 13.5f,
                dark ? 0xFFA1A8B4 : 0xFF657083, false);
        slogan.setGravity(Gravity.CENTER);
        slogan.setLetterSpacing(0.05f);
        slogan.setMaxWidth(Ui.dp(c, 290));
        center.addView(slogan, Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 14, 0, 0));

        // Gentle entrance fade + scale on brand lockup stack
        center.setAlpha(0f);
        center.setScaleX(0.96f);
        center.setScaleY(0.96f);
        center.animate()
                .alpha(1f)
                .scaleX(1f)
                .scaleY(1f)
                .setDuration(280L)
                .setInterpolator(new DecelerateInterpolator())
                .start();

        // Position centered horizontally and lifted ~10% above optical midpoint
        int liftPx = Math.round(c.getResources().getDisplayMetrics().heightPixels * 0.10f);
        center.setTranslationY(-liftPx);

        FrameLayout.LayoutParams centerLp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.CENTER);
        root.addView(center, centerLp);

        return new SplashOverlay(root, backdrop);
    }

    /** Holder for the composed splash view and its animatable backdrop. */
    public static final class SplashOverlay {
        public final FrameLayout root;
        public final NodeSeaBackdropView backdrop;

        SplashOverlay(FrameLayout root, NodeSeaBackdropView backdrop) {
            this.root = root;
            this.backdrop = backdrop;
        }
    }
}
