/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

public class SessionScrollControllerTest {

    private static final int NEAR_BOTTOM = 48;
    private static final int SHOW_JUMP = 180;
    private static final int LOAD_OLDER_TOP = 140;

    private static SessionScrollController.State newState() {
        return new SessionScrollController.State(NEAR_BOTTOM, SHOW_JUMP, LOAD_OLDER_TOP);
    }

    @Test
    public void initialStateIsPinnedToBottomWithJumpButtonHidden() {
        SessionScrollController.State state = newState();
        assertTrue(state.pinnedToBottom);
        assertFalse(state.isJumpButtonVisible());
        assertEquals(SessionScrollController.State.PendingAction.NONE, state.pendingAction);
    }

    @Test
    public void userScrollUpPastThresholdUnpinsAndShowsJumpButton() {
        SessionScrollController.State state = newState();
        // Initial layout: content=3000, viewport=800 -> maxScroll=2200
        assertEquals(2200, state.onLayoutChanged(3000, 800, 0));
        assertTrue(state.pinnedToBottom);
        assertFalse(state.isJumpButtonVisible());

        // User drags up 100px (dist=100: unpins, below 180 show threshold so button still hidden)
        state.onUserTouchDown();
        assertFalse(state.onScrollChanged(2100, 2200, 3000, 800));
        assertFalse(state.pinnedToBottom);
        assertFalse(state.isJumpButtonVisible());

        // User drags further up to y=1900 (dist=300 >= 180 -> jump button shows)
        assertFalse(state.onScrollChanged(1900, 2100, 3000, 800));
        state.onUserTouchUp();
        assertFalse(state.pinnedToBottom);
        assertTrue(state.isJumpButtonVisible());
    }

    @Test
    public void scrollingBackNearBottomRepinsAndHidesJumpButton() {
        SessionScrollController.State state = newState();
        state.onLayoutChanged(3000, 800, 0);

        state.onUserTouchDown();
        state.onScrollChanged(1800, 2200, 3000, 800);
        assertTrue(state.isJumpButtonVisible());
        assertFalse(state.pinnedToBottom);

        // Scroll partway down to dist=100 (between 48 and 180): hysteresis keeps button visible
        state.onScrollChanged(2100, 1800, 3000, 800);
        assertTrue(state.isJumpButtonVisible());
        assertFalse(state.pinnedToBottom);

        // Scroll within nearBottom (dist=40 <= 48): re-pins and hides jump button
        state.onScrollChanged(2160, 2100, 3000, 800);
        state.onUserTouchUp();
        assertTrue(state.pinnedToBottom);
        assertFalse(state.isJumpButtonVisible());
    }

    @Test
    public void composerFocusTypingAndSendRepinAndRequestScrollToBottom() {
        SessionScrollController.State state = newState();
        state.onLayoutChanged(3000, 800, 0);

        // User scrolls far up
        state.onUserTouchDown();
        state.onScrollChanged(1200, 2200, 3000, 800);
        state.onUserTouchUp();
        assertFalse(state.pinnedToBottom);
        assertTrue(state.isJumpButtonVisible());

        // Composer interaction (focus or typing) re-pins and requests bottom scroll
        state.onComposerInteraction();
        assertTrue(state.pinnedToBottom);
        assertFalse(state.isJumpButtonVisible());
        assertEquals(SessionScrollController.State.PendingAction.SCROLL_TO_BOTTOM, state.pendingAction);
        assertEquals(2200, state.onLayoutChanged(3000, 800, 1200));

        // Keyboard opens (adjustResize shrinks viewport 800 -> 460) and multiline composer grows (460 -> 380)
        assertEquals(2540, state.onLayoutChanged(3000, 460, 2200));
        assertEquals(2620, state.onLayoutChanged(3000, 380, 2540));
        assertTrue(state.pinnedToBottom);
        assertFalse(state.isJumpButtonVisible());

        // Sending message while scrolled up also re-pins
        state.onUserTouchDown();
        state.onScrollChanged(1000, 2620, 3000, 380);
        state.onUserTouchUp();
        assertFalse(state.pinnedToBottom);

        state.onMessageSent();
        assertTrue(state.pinnedToBottom);
        assertFalse(state.isJumpButtonVisible());
        assertEquals(SessionScrollController.State.PendingAction.SCROLL_TO_BOTTOM, state.pendingAction);
    }

    @Test
    public void rawModeHidesJumpButtonAndExitingRestoresVisibilityIfScrolledFarUp() {
        SessionScrollController.State state = newState();
        state.onLayoutChanged(3000, 800, 0);

        state.onUserTouchDown();
        state.onScrollChanged(1500, 2200, 3000, 800);
        state.onUserTouchUp();
        assertTrue(state.isJumpButtonVisible());

        // Enter raw mode -> hides button
        state.onRawModeChanged(true);
        assertFalse(state.isJumpButtonVisible());

        // Exit raw mode -> restores button because user is still scrolled far up
        state.onRawModeChanged(false);
        assertTrue(state.isJumpButtonVisible());

        // Clicking jump button hides it immediately even outside raw mode
        state.onJumpToBottomClick();
        assertFalse(state.isJumpButtonVisible());
        assertTrue(state.pinnedToBottom);
        assertTrue(state.smoothScrollingToBottom);
    }

    @Test
    public void programmaticAndLayoutClampsNeverTriggerLoadOlderOrUnpin() {
        SessionScrollController.State state = newState();
        state.onLayoutChanged(4000, 800, 0);
        assertTrue(state.pinnedToBottom);

        // Rebuild clamps scrollY to 0 during removeAllViews -> must NOT trigger loadOlder or unpin
        state.beginRebuild();
        assertFalse(state.onScrollChanged(0, 3200, 0, 800));
        state.endRebuild(false, 3200);
        assertTrue(state.pinnedToBottom);
        // Post-layout scrolls to real bottom of ultra-long rebuilt content (12000 - 800 = 11200)
        assertEquals(11200, state.onLayoutChanged(12000, 800, 0));
        assertTrue(state.pinnedToBottom);

        // Programmatic scroll to near top does NOT trigger loadOlder
        state.programmaticScroll = true;
        assertFalse(state.onScrollChanged(50, 11200, 12000, 800));
        state.programmaticScroll = false;

        // Viewport resize clamp (e.g. keyboard closing grows viewport 460 -> 800) does NOT trigger loadOlder
        assertFalse(state.onScrollChanged(100, 500, 12000, 900));

        // Genuine user upward drag near top (scrollY <= 140) DOES trigger loadOlder
        state.onLayoutChanged(12000, 800, 300);
        state.onUserTouchDown();
        assertTrue(state.onScrollChanged(120, 300, 12000, 800));
        // Content growth at bottom during streaming must NOT block upward loadOlder near top
        assertTrue(state.onScrollChanged(60, 120, 12240, 800));
        state.onUserTouchUp();

        // Pull-down while already at top (scrollY == 0, where onScrollChanged never fires)
        // triggers loadOlder on the very first pull and debounces until touch-up
        state.onUserTouchDown();
        assertFalse(state.onTopPullMove(120f, 100f, 0, 72));
        assertTrue(state.onTopPullMove(180f, 100f, 0, 72));
        assertFalse(state.onTopPullMove(260f, 100f, 0, 72));
        state.onUserTouchUp();
        state.onUserTouchDown();
        assertTrue(state.onTopPullMove(190f, 100f, 0, 72));
        state.onUserTouchUp();
    }

    @Test
    public void loadingOlderPreservesAnchorPositionAfterLayout() {
        SessionScrollController.State state = newState();
        state.onLayoutChanged(3000, 800, 0);

        state.captureOlderAnchor(3000, 120);
        assertFalse(state.pinnedToBottom);
        state.beginRebuild();
        assertFalse(state.onScrollChanged(0, 120, 0, 800));
        state.endRebuild(true, 120);

        // Older messages added 1800px to content (3000 -> 4800), anchor shifts 120 + 1800 = 1920
        assertEquals(1920, state.onLayoutChanged(4800, 800, 0));
        assertFalse(state.pinnedToBottom);
        assertTrue(state.isJumpButtonVisible());
    }

    @Test
    public void errorCardPreviewHandlesShortMultilineLongAndHugePayloads() {
        assertEquals("err:blk-1", SessionErrorCard.expandKey("blk-1"));

        // Null / empty
        SessionErrorCard.Preview empty = SessionErrorCard.analyze(null);
        assertFalse(empty.collapsible);
        assertEquals("", empty.fullText);
        assertEquals(0, empty.totalLines);
        assertEquals(0, empty.totalChars);

        // Short error (<= 8 lines and <= 500 chars) is not collapsed
        String shortErr = "Line 1\nLine 2\nLine 3";
        SessionErrorCard.Preview shortPreview = SessionErrorCard.analyze(shortErr);
        assertFalse(shortPreview.collapsible);
        assertFalse(shortPreview.expandedTruncated);
        assertEquals(3, shortPreview.totalLines);
        assertEquals(shortErr.length(), shortPreview.totalChars);
        assertEquals(shortErr, shortPreview.collapsedText);

        // > 8 lines collapses cleanly at 8 lines
        StringBuilder manyLines = new StringBuilder();
        for (int i = 1; i <= 12; i++) {
            if (i > 1) manyLines.append('\n');
            manyLines.append("Error line ").append(i);
        }
        SessionErrorCard.Preview linePreview = SessionErrorCard.analyze(manyLines.toString());
        assertTrue(linePreview.collapsible);
        assertFalse(linePreview.expandedTruncated);
        assertEquals(12, linePreview.totalLines);
        assertEquals(manyLines.length(), linePreview.totalChars);
        assertTrue(linePreview.collapsedText.endsWith("…"));
        assertTrue(linePreview.collapsedText.contains("Error line 8"));
        assertFalse(linePreview.collapsedText.contains("Error line 9"));
        assertEquals(manyLines.toString(), linePreview.expandedText);

        // > 500 chars single line collapses cleanly at MAX_COLLAPSED_CHARS
        StringBuilder longLine = new StringBuilder();
        for (int i = 0; i < 650; i++) longLine.append('x');
        SessionErrorCard.Preview charPreview = SessionErrorCard.analyze(longLine.toString());
        assertTrue(charPreview.collapsible);
        assertFalse(charPreview.expandedTruncated);
        assertEquals(1, charPreview.totalLines);
        assertEquals(650, charPreview.totalChars);
        assertEquals(SessionErrorCard.MAX_COLLAPSED_CHARS + 1, charPreview.collapsedText.length());
        assertTrue(charPreview.collapsedText.endsWith("…"));

        // > 8000 chars caps expanded render text safely while keeping fullText intact for Copy
        StringBuilder huge = new StringBuilder();
        for (int i = 0; i < 12000; i++) huge.append('E');
        SessionErrorCard.Preview hugePreview = SessionErrorCard.analyze(huge.toString());
        assertTrue(hugePreview.collapsible);
        assertTrue(hugePreview.expandedTruncated);
        assertEquals(12000, hugePreview.totalChars);
        assertEquals(12000, hugePreview.fullText.length());
        assertTrue(hugePreview.expandedText.length() <= SessionErrorCard.MAX_RENDER_CHARS + 2);
        assertTrue(hugePreview.expandedText.endsWith("…"));
    }

    @Test
    public void userTouchDownClearsPendingPreserveY() {
        SessionScrollController.State state = newState();
        state.onLayoutChanged(3000, 800, 0);

        // Enter PRESERVE_Y (e.g. from in-place toggle or unpinned rebuild)
        state.markInPlaceToggle(900);
        assertEquals(SessionScrollController.State.PendingAction.PRESERVE_Y, state.pendingAction);

        // User starts touching/dragging before layout settles -> must clear PRESERVE_Y so drag isn't snapped back
        state.onUserTouchDown();
        assertEquals(SessionScrollController.State.PendingAction.NONE, state.pendingAction);
        assertEquals(-1, state.onLayoutChanged(3400, 800, 1200));
        state.onUserTouchUp();
    }

    @Test
    public void inPlaceTogglePreservesYWithoutPollutingMessageSentOrSubsequentRebuild() {
        SessionScrollController.State state = newState();
        state.onLayoutChanged(3000, 800, 0);
        assertTrue(state.pinnedToBottom);

        // In-place toggle captures current Y and preserves it on the next layout without setting pendingUserToggle
        state.markInPlaceToggle(1400);
        assertFalse(state.pendingUserToggle);
        assertEquals(SessionScrollController.State.PendingAction.PRESERVE_Y, state.pendingAction);
        assertEquals(1400, state.onLayoutChanged(3300, 800, 1400));
        assertEquals(SessionScrollController.State.PendingAction.NONE, state.pendingAction);

        // Subsequent rebuild while still pinned must scroll to bottom (not stay stuck in PRESERVE_Y)
        state.beginRebuild();
        state.endRebuild(false, 1400);
        assertEquals(SessionScrollController.State.PendingAction.SCROLL_TO_BOTTOM, state.pendingAction);
        assertEquals(2800, state.onLayoutChanged(3600, 800, 0));

        // Calling onMessageSent after markInPlaceToggle (or markUserToggle) clears pendingUserToggle and pins bottom
        state.markUserToggle();
        state.onMessageSent();
        assertFalse(state.pendingUserToggle);
        assertEquals(SessionScrollController.State.PendingAction.SCROLL_TO_BOTTOM, state.pendingAction);
        state.beginRebuild();
        state.endRebuild(false, 500);
        assertEquals(SessionScrollController.State.PendingAction.SCROLL_TO_BOTTOM, state.pendingAction);
    }

    @Test
    public void transcriptErrorBlockWithoutIdUsesStableKeyAcrossPrepend() throws Exception {
        org.json.JSONObject errMissingId = new org.json.JSONObject()
                .put("type", "error")
                .put("at", "2026-12-09T08:00:00Z")
                .put("text", "RuntimeError: CUDA out of memory\nstack frame 1");
        org.json.JSONObject errBlankId = new org.json.JSONObject()
                .put("type", "error")
                .put("id", "   ")
                .put("at", "2026-12-09T08:01:00Z")
                .put("text", "Timeout waiting for worker");

        org.json.JSONArray initial = new org.json.JSONArray()
                .put(errMissingId)
                .put(errBlankId);
        java.util.List<com.masteryip.arkstudio.model.Transcript.Block> before =
                com.masteryip.arkstudio.model.Transcript.threadBlocks(initial);

        // Prepend two older messages, shifting array indices of both errors by +2
        org.json.JSONArray prepended = new org.json.JSONArray()
                .put(new org.json.JSONObject().put("type", "message").put("role", "user").put("id", "m0").put("text", "old 1"))
                .put(new org.json.JSONObject().put("type", "message").put("role", "assistant").put("id", "m1").put("text", "old 2"))
                .put(errMissingId)
                .put(errBlankId);
        java.util.List<com.masteryip.arkstudio.model.Transcript.Block> after =
                com.masteryip.arkstudio.model.Transcript.threadBlocks(prepended);

        String beforeKey0 = null, beforeKey1 = null, afterKey0 = null, afterKey1 = null;
        for (com.masteryip.arkstudio.model.Transcript.Block b : before) {
            if ("error".equals(b.kind)) {
                if (beforeKey0 == null) beforeKey0 = b.key; else beforeKey1 = b.key;
            }
        }
        for (com.masteryip.arkstudio.model.Transcript.Block b : after) {
            if ("error".equals(b.kind)) {
                if (afterKey0 == null) afterKey0 = b.key; else afterKey1 = b.key;
            }
        }
        assertTrue(beforeKey0 != null && beforeKey0.startsWith("err-"));
        assertTrue(beforeKey1 != null && beforeKey1.startsWith("err-"));
        assertEquals(beforeKey0, afterKey0);
        assertEquals(beforeKey1, afterKey1);
        assertFalse(beforeKey0.equals(beforeKey1));
    }
}
