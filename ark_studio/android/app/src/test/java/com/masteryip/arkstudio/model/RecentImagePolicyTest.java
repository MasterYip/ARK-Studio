/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

public class RecentImagePolicyTest {
    private static final long NOW_MS = 1_798_530_000_000L;

    @Test
    public void normalizesSecondsAndChecksRecentWindow() {
        long tenSecAgoSec = (NOW_MS - 10_000L) / 1000L;
        assertEquals(tenSecAgoSec * 1000L, RecentImagePolicy.normalizeEpochMs(tenSecAgoSec));
        assertTrue(RecentImagePolicy.isFresh(tenSecAgoSec, NOW_MS, RecentImagePolicy.RECENT_WINDOW_MS));
        assertFalse(RecentImagePolicy.isFresh(NOW_MS - 125_000L, NOW_MS, RecentImagePolicy.RECENT_WINDOW_MS));
        assertFalse(RecentImagePolicy.isFresh(NOW_MS + 90_000L, NOW_MS, RecentImagePolicy.RECENT_WINDOW_MS));
        assertFalse(RecentImagePolicy.isFresh(0L, NOW_MS, RecentImagePolicy.RECENT_WINDOW_MS));
    }

    @Test
    public void picksFreshestValidCandidateBetweenClipboardAndMediaStore() {
        RecentImagePolicy.Candidate oldMedia = new RecentImagePolicy.Candidate(
                "media:1", "content://media/1", NOW_MS - 500_000L, false);
        RecentImagePolicy.Candidate freshMedia = new RecentImagePolicy.Candidate(
                "media:2", "content://media/2", NOW_MS - 8_000L, false);
        RecentImagePolicy.Candidate olderClip = new RecentImagePolicy.Candidate(
                "clip:1", "content://clip/1", NOW_MS - 25_000L, true);
        RecentImagePolicy.Candidate untimedClip = new RecentImagePolicy.Candidate(
                "clip:2", "content://clip/2", 0L, true);

        assertNull(RecentImagePolicy.pickNewest(null, oldMedia, NOW_MS, RecentImagePolicy.RECENT_WINDOW_MS));
        RecentImagePolicy.Candidate chosen = RecentImagePolicy.pickNewest(
                olderClip, freshMedia, NOW_MS, RecentImagePolicy.RECENT_WINDOW_MS);
        assertNotNull(chosen);
        assertEquals("media:2", chosen.key);

        RecentImagePolicy.Candidate fallbackClip = RecentImagePolicy.pickNewest(
                untimedClip, oldMedia, NOW_MS, RecentImagePolicy.RECENT_WINDOW_MS);
        assertNotNull(fallbackClip);
        assertEquals("clip:2", fallbackClip.key);
    }

    @Test
    public void suppressesRepeatDismissAndJumpButtonCollision() {
        RecentImagePolicy.Candidate c = new RecentImagePolicy.Candidate(
                "media:9", "content://media/9", NOW_MS - 2_000L, false);
        assertTrue(RecentImagePolicy.shouldShow(c, "", "", true));
        assertFalse(RecentImagePolicy.shouldShow(c, "media:9", "", true));
        assertFalse(RecentImagePolicy.shouldShow(c, "", "media:9", true));
        assertFalse(RecentImagePolicy.shouldShow(c, "", "", false));
        assertTrue(RecentImagePolicy.shouldShow(c, "media:8", "", true));

        assertTrue(RecentImagePolicy.shouldSuppressJumpButton(true));
        assertFalse(RecentImagePolicy.shouldSuppressJumpButton(false));
    }
}
