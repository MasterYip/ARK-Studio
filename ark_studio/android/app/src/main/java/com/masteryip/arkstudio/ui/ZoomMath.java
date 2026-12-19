/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

/**
 * Pure-Java zoom, aspect-fit, focal-point anchoring, and pan-boundary clamping math shared by
 * {@link ZoomableVideoView}, {@link ZoomImageController}, and {@link PinchZoomView}.
 */
public final class ZoomMath {
    private ZoomMath() {}

    /** Clamps a scale factor into {@code [minScale, maxScale]}, guarding non-finite inputs. */
    public static float clampScale(float scale, float minScale, float maxScale) {
        if (!Float.isFinite(scale)) return minScale;
        return Math.max(minScale, Math.min(maxScale, scale));
    }

    /**
     * Computes aspect-preserving fit dimensions {@code [baseW, baseH]} for content inside a
     * viewport of size {@code (viewW, viewH)}. Falls back to viewport dimensions if content size
     * is unknown.
     */
    public static float[] computeFitSize(int viewW, int viewH, int contentW, int contentH) {
        if (viewW <= 0 || viewH <= 0) return new float[]{0f, 0f};
        if (contentW <= 0 || contentH <= 0) return new float[]{viewW, viewH};
        float scale = Math.min((float) viewW / contentW, (float) viewH / contentH);
        return new float[]{contentW * scale, contentH * scale};
    }

    /**
     * Computes {@code [scaleX, scaleY]} for a {@link android.view.TextureView} matrix so that a
     * video of size {@code (videoW, videoH)} renders aspect-fitted inside {@code (viewW, viewH)}
     * multiplied by {@code userScale}.
     */
    public static float[] computeTextureScale(
            int viewW, int viewH, int videoW, int videoH, float userScale) {
        if (viewW <= 0 || viewH <= 0) return new float[]{1f, 1f};
        float s = clampScale(userScale, 0.5f, 8f);
        float[] fit = computeFitSize(viewW, viewH, videoW, videoH);
        return new float[]{(fit[0] / viewW) * s, (fit[1] / viewH) * s};
    }

    /**
     * Clamps a center-relative pan offset so the zoomed content never detaches from viewport edges.
     * When {@code baseContentSize * scale <= viewSize}, returns {@code 0f} (centered).
     */
    public static float clampCenteredPan(
            float pan, float viewSize, float baseContentSize, float scale) {
        if (!Float.isFinite(pan) || viewSize <= 0f || baseContentSize <= 0f) return 0f;
        float scaled = baseContentSize * Math.max(0f, scale);
        float maxPan = Math.max(0f, (scaled - viewSize) * 0.5f);
        if (maxPan <= 0.5f) return 0f;
        return Math.max(-maxPan, Math.min(maxPan, pan));
    }

    /**
     * Updates a center-relative pan coordinate when scaling from {@code currentScale} to
     * {@code targetScale} around {@code focusCoord} (in viewport coordinates {@code [0, viewSize]}).
     */
    public static float computeZoomPanAroundFocus(
            float currentPan,
            float currentScale,
            float targetScale,
            float focusCoord,
            float viewSize) {
        if (currentScale <= 0f || !Float.isFinite(targetScale)) return currentPan;
        float rel = focusCoord - viewSize * 0.5f;
        float ratio = targetScale / currentScale;
        return rel - (rel - currentPan) * ratio;
    }

    /**
     * Updates a center-relative pan coordinate when scaling from {@code currentScale} to
     * {@code targetScale} while simultaneously panning the pinch focal point from
     * {@code prevFocusCoord} to {@code currFocusCoord} in viewport coordinates.
     */
    public static float computeCenteredPinchPan(
            float currentPan,
            float currentScale,
            float targetScale,
            float prevFocusCoord,
            float currFocusCoord,
            float viewSize) {
        return computeZoomPanAroundFocus(
                currentPan, currentScale, targetScale, prevFocusCoord, viewSize)
                + (currFocusCoord - prevFocusCoord);
    }

    /**
     * Clamps an origin-relative translation offset for content of size {@code scaledContentSize}
     * inside a viewport of size {@code viewSize}. When content fits inside the viewport, centers it
     * if {@code centerWhenSmaller} is true, otherwise pins to {@code 0f}.
     */
    public static float clampOriginOffset(
            float offset, float viewSize, float scaledContentSize, boolean centerWhenSmaller) {
        if (!Float.isFinite(offset) || viewSize <= 0f) return 0f;
        if (scaledContentSize <= viewSize) {
            return centerWhenSmaller ? (viewSize - scaledContentSize) * 0.5f : 0f;
        }
        float minOffset = viewSize - scaledContentSize;
        return Math.max(minOffset, Math.min(0f, offset));
    }

    /**
     * Updates an origin-relative offset when scaling from {@code currentScale} to
     * {@code targetScale} around {@code focusCoord} in viewport coordinates.
     */
    public static float computeOriginZoomOffset(
            float currentOffset, float currentScale, float targetScale, float focusCoord) {
        if (currentScale <= 0f || !Float.isFinite(targetScale)) return currentOffset;
        float ratio = targetScale / currentScale;
        return focusCoord - (focusCoord - currentOffset) * ratio;
    }

    /**
     * Updates an origin-relative offset when scaling from {@code currentScale} to
     * {@code targetScale} while simultaneously moving the pinch focal point from
     * {@code prevFocusCoord} to {@code currFocusCoord}.
     */
    public static float computeOriginPinchOffset(
            float currentOffset,
            float currentScale,
            float targetScale,
            float prevFocusCoord,
            float currFocusCoord) {
        return computeOriginZoomOffset(currentOffset, currentScale, targetScale, prevFocusCoord)
                + (currFocusCoord - prevFocusCoord);
    }
}
