/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import static org.junit.Assert.assertEquals;

import org.junit.Test;

/** Unit tests for {@link ZoomMath} zoom clamping, aspect fitting, focal anchoring, and pan limits. */
public final class ZoomMathTest {

    @Test
    public void clampScaleBoundsAndNonFinite() {
        assertEquals(1.0f, ZoomMath.clampScale(0.2f, 1.0f, 5.0f), 1e-4f);
        assertEquals(5.0f, ZoomMath.clampScale(9.5f, 1.0f, 5.0f), 1e-4f);
        assertEquals(2.5f, ZoomMath.clampScale(2.5f, 1.0f, 5.0f), 1e-4f);
        assertEquals(1.0f, ZoomMath.clampScale(Float.NaN, 1.0f, 5.0f), 1e-4f);
        assertEquals(1.0f, ZoomMath.clampScale(Float.POSITIVE_INFINITY, 1.0f, 5.0f), 1e-4f);
    }

    @Test
    public void computeFitSizePreservesAspectRatioForLandscapePortraitAndSquare() {
        // 16:9 landscape video inside 1000x2000 portrait viewport
        float[] fitLandscape = ZoomMath.computeFitSize(1000, 2000, 1920, 1080);
        assertEquals(1000f, fitLandscape[0], 0.5f);
        assertEquals(562.5f, fitLandscape[1], 0.5f);

        // 9:16 portrait video inside 1000x2000 portrait viewport
        float[] fitPortrait = ZoomMath.computeFitSize(1000, 2000, 1080, 1920);
        assertEquals(1000f, fitPortrait[0], 0.5f);
        assertEquals(1777.78f, fitPortrait[1], 0.5f);

        // 1:1 square video inside 1920x1080 landscape viewport
        float[] fitSquare = ZoomMath.computeFitSize(1920, 1080, 720, 720);
        assertEquals(1080f, fitSquare[0], 0.5f);
        assertEquals(1080f, fitSquare[1], 0.5f);

        // Unknown dimensions fall back to viewport
        float[] fallback = ZoomMath.computeFitSize(1080, 1920, 0, 0);
        assertEquals(1080f, fallback[0], 1e-4f);
        assertEquals(1920f, fallback[1], 1e-4f);
    }

    @Test
    public void computeTextureScaleMatchesVideoAspectAndUserZoom() {
        // 16:9 video in 1000x2000 portrait TextureView at 1x and 2.5x
        float[] s1 = ZoomMath.computeTextureScale(1000, 2000, 1600, 900, 1.0f);
        assertEquals(1.0f, s1[0], 1e-4f);
        assertEquals(562.5f / 2000f, s1[1], 1e-4f);

        float[] s25 = ZoomMath.computeTextureScale(1000, 2000, 1600, 900, 2.5f);
        assertEquals(2.5f, s25[0], 1e-4f);
        assertEquals((562.5f / 2000f) * 2.5f, s25[1], 1e-4f);
    }

    @Test
    public void clampCenteredPanLocksWhenContentFitsAndClampsWhenOverflowing() {
        // 16:9 video (base 1000x562.5) at 2.5x inside 1000x2000:
        // scaledW=2500 -> maxPanX=750; scaledH=1406.25 <= 2000 -> maxPanY=0
        assertEquals(750f, ZoomMath.clampCenteredPan(1200f, 1000f, 1000f, 2.5f), 0.1f);
        assertEquals(-750f, ZoomMath.clampCenteredPan(-999f, 1000f, 1000f, 2.5f), 0.1f);
        assertEquals(300f, ZoomMath.clampCenteredPan(300f, 1000f, 1000f, 2.5f), 0.1f);
        assertEquals(0f, ZoomMath.clampCenteredPan(400f, 2000f, 562.5f, 2.5f), 0.1f);

        // At 4x, scaledH=2250 > 2000 -> maxPanY=125
        assertEquals(125f, ZoomMath.clampCenteredPan(500f, 2000f, 562.5f, 4.0f), 0.1f);
    }

    @Test
    public void computeZoomPanAroundFocusKeepsFocusedPointStationary() {
        // View [0, 1000], center=500, pan=0, scale=1 -> 2 around focus=700 (rel=+200)
        // Content point +200 from center becomes +400 from center, so center shifts by -200.
        float nextPan = ZoomMath.computeZoomPanAroundFocus(0f, 1.0f, 2.0f, 700f, 1000f);
        assertEquals(-200f, nextPan, 1e-3f);
        // Verify invariant: (center + nextPan) + (focus - center) * 2 == focus
        assertEquals(700f, (500f + nextPan) + 200f * 2.0f, 1e-3f);
    }

    @Test
    public void originOffsetClampingAndFocalAnchorForScrollableDocuments() {
        // Document 1000x3000 inside 1000x2000 viewport at 2x -> scaled 2000x6000
        assertEquals(0f, ZoomMath.clampOriginOffset(150f, 1000f, 2000f, false), 1e-3f);
        assertEquals(-1000f, ZoomMath.clampOriginOffset(-1800f, 1000f, 2000f, false), 1e-3f);
        assertEquals(-4000f, ZoomMath.clampOriginOffset(-5000f, 2000f, 6000f, false), 1e-3f);

        // Smaller content: center vs pin-to-zero
        assertEquals(250f, ZoomMath.clampOriginOffset(999f, 1000f, 500f, true), 1e-3f);
        assertEquals(0f, ZoomMath.clampOriginOffset(999f, 1000f, 500f, false), 1e-3f);

        // Origin focal zoom: offset=-100, scale=1 -> 2 around focus=300 => content point=400 -> new offset=300 - 800 = -500
        float nextOffset = ZoomMath.computeOriginZoomOffset(-100f, 1.0f, 2.0f, 300f);
        assertEquals(-500f, nextOffset, 1e-3f);
    }

    @Test
    public void simultaneousPinchAndTwoFingerPanTracksFocusTranslation() {
        // Pure 2-finger pan at constant 2x scale: focus moves +120px -> centered pan shifts +120px
        float panned = ZoomMath.computeCenteredPinchPan(50f, 2.0f, 2.0f, 400f, 520f, 1000f);
        assertEquals(170f, panned, 1e-3f);

        // Simultaneous pinch (1x -> 2x) while shifting focus from 700 to 620 (-80px):
        // Focal zoom gives -200, plus focus shift -80 => -280; content point originally at 700 lands at 620.
        float combined = ZoomMath.computeCenteredPinchPan(0f, 1.0f, 2.0f, 700f, 620f, 1000f);
        assertEquals(-280f, combined, 1e-3f);
        assertEquals(620f, (500f + combined) + (700f - 500f) * 2.0f, 1e-3f);

        // Origin-relative simultaneous pinch (1x -> 2x) + focus move (300 -> 360):
        // Content point 400 (from offset -100 at focus 300) moves to 360 => offset = 360 - 800 = -440.
        float originCombined = ZoomMath.computeOriginPinchOffset(-100f, 1.0f, 2.0f, 300f, 360f);
        assertEquals(-440f, originCombined, 1e-3f);
        assertEquals(360f, originCombined + 400f * 2.0f, 1e-3f);

        // Clamped centered pan preserves horizontal pan after finger lift (never snaps back to 0)
        float clampedRight = ZoomMath.clampCenteredPan(240f, 1000f, 1000f, 2.24f);
        assertEquals(240f, clampedRight, 1e-3f);
        float clampedLeft = ZoomMath.clampCenteredPan(-240f, 1000f, 1000f, 2.24f);
        assertEquals(-240f, clampedLeft, 1e-3f);
    }
}
