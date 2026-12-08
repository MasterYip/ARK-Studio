/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import android.content.res.Configuration;

import androidx.appcompat.app.AppCompatDelegate;

import org.junit.Test;

public class ThemeConsistencyTest {
    @Test
    public void expectedNightMaskRespectsExplicitAndSystemModes() {
        assertEquals(
                Configuration.UI_MODE_NIGHT_NO,
                ThemeGuard.expectedNightMask(
                        AppCompatDelegate.MODE_NIGHT_NO, Configuration.UI_MODE_NIGHT_YES));
        assertEquals(
                Configuration.UI_MODE_NIGHT_YES,
                ThemeGuard.expectedNightMask(
                        AppCompatDelegate.MODE_NIGHT_YES, Configuration.UI_MODE_NIGHT_NO));
        assertEquals(
                Configuration.UI_MODE_NIGHT_YES,
                ThemeGuard.expectedNightMask(
                        AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM,
                        Configuration.UI_MODE_NIGHT_YES));
        assertEquals(
                Configuration.UI_MODE_NIGHT_NO,
                ThemeGuard.expectedNightMask(
                        AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM,
                        Configuration.UI_MODE_NIGHT_NO));
    }

    @Test
    public void webViewDriftRestoresResourcesWithoutUnnecessaryRecreate() {
        int createdPref = AppCompatDelegate.MODE_NIGHT_NO;
        int currentPref = AppCompatDelegate.MODE_NIGHT_NO;
        int createdMask = Configuration.UI_MODE_NIGHT_NO;
        int expectedMask = ThemeGuard.expectedNightMask(currentPref, Configuration.UI_MODE_NIGHT_YES);
        int driftedMask = Configuration.UI_MODE_NIGHT_YES;

        assertFalse(ThemeGuard.shouldRecreate(createdPref, currentPref, createdMask, expectedMask));
        assertTrue(ThemeGuard.shouldRestoreResources(createdMask, driftedMask));
        assertFalse(ThemeGuard.shouldRestoreResources(createdMask, createdMask));
    }

    @Test
    public void themeToggleOrSystemNightSwitchRequiresRecreate() {
        assertTrue(
                ThemeGuard.shouldRecreate(
                        AppCompatDelegate.MODE_NIGHT_NO,
                        AppCompatDelegate.MODE_NIGHT_YES,
                        Configuration.UI_MODE_NIGHT_NO,
                        Configuration.UI_MODE_NIGHT_YES));
        assertTrue(
                ThemeGuard.shouldRecreate(
                        AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM,
                        AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM,
                        Configuration.UI_MODE_NIGHT_NO,
                        Configuration.UI_MODE_NIGHT_YES));
    }
}
