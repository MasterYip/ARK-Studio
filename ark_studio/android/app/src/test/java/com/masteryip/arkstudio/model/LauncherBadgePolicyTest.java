/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public final class LauncherBadgePolicyTest {
    private static final int SYNTH_ID = 0x41524B01;

    @Test
    public void effectiveCountFloorsWithActiveStatusBarAlerts() {
        // Widget refresh reporting 0 must never wipe badge when 2 alerts sit in status bar.
        assertEquals(2, LauncherBadgePolicy.effectiveCount(0, 2));
        // Higher unread board count wins over status bar count.
        assertEquals(7, LauncherBadgePolicy.effectiveCount(7, 2));
        // Zero everywhere clears cleanly.
        assertEquals(0, LauncherBadgePolicy.effectiveCount(0, 0));
        // Negative inputs and overflow clamp cleanly to [0, 999].
        assertEquals(0, LauncherBadgePolicy.effectiveCount(-5, -1));
        assertEquals(999, LauncherBadgePolicy.effectiveCount(1200, 3));
    }

    @Test
    public void countActiveAlertsExcludesSyntheticAndAvoidsGroupDoubleCount() {
        int count = LauncherBadgePolicy.countActiveAlerts(Arrays.asList(
                new LauncherBadgePolicy.ActiveNotice(SYNTH_ID, "", false, 5),
                new LauncherBadgePolicy.ActiveNotice(101, "ark:srv|p1", false, 1),
                new LauncherBadgePolicy.ActiveNotice(102, "ark:srv|p1", false, 1),
                new LauncherBadgePolicy.ActiveNotice(200, "ark:srv|p1", true, 2)
        ), SYNTH_ID);
        assertEquals(2, count);

        // Orphan summary (no child notices present) falls back to its own count.
        int summaryOnly = LauncherBadgePolicy.countActiveAlerts(Collections.singletonList(
                new LauncherBadgePolicy.ActiveNotice(200, "ark:srv|p1", true, 3)
        ), SYNTH_ID);
        assertEquals(3, summaryOnly);

        // Only synthetic badge active yields 0 real alerts so badge can clear to 0.
        int synthOnly = LauncherBadgePolicy.countActiveAlerts(Collections.singletonList(
                new LauncherBadgePolicy.ActiveNotice(SYNTH_ID, "", false, 4)
        ), SYNTH_ID);
        assertEquals(0, synthOnly);
    }

    @Test
    public void syntheticNotificationGuardPreventsSpuriousCancel() {
        // Never issue cancel when synthetic badge isn't actually active (critical for HarmonyOS).
        assertFalse(LauncherBadgePolicy.shouldCancelSyntheticBadge(2, true, false, false));
        assertFalse(LauncherBadgePolicy.shouldCancelSyntheticBadge(0, false, false, false));

        // Cancel when synthetic badge IS active and either count hit 0 or real alerts took over.
        assertTrue(LauncherBadgePolicy.shouldCancelSyntheticBadge(0, false, false, true));
        assertTrue(LauncherBadgePolicy.shouldCancelSyntheticBadge(2, true, false, true));
        assertFalse(LauncherBadgePolicy.shouldCancelSyntheticBadge(2, true, true, true));

        // Post synthetic badge when count > 0 and either no real alerts exist or forceRepost is set.
        assertTrue(LauncherBadgePolicy.shouldPostSyntheticBadge(2, false, false));
        assertFalse(LauncherBadgePolicy.shouldPostSyntheticBadge(2, true, false));
        assertTrue(LauncherBadgePolicy.shouldPostSyntheticBadge(2, true, true));
        assertFalse(LauncherBadgePolicy.shouldPostSyntheticBadge(0, false, true));
    }
}
