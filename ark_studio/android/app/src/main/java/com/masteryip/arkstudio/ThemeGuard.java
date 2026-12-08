/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.res.Configuration;
import android.content.res.Resources;

import androidx.appcompat.app.AppCompatDelegate;

/**
 * Keeps an Activity's Resources uiMode consistent with the theme its chrome was built with.
 *
 * <p>Two Android failure modes otherwise produce mixed light/dark screens (light chrome with dark
 * dynamically rendered cards, or invisible text on a light background):
 * <ol>
 *   <li>Chromium WebView initialization calls {@code AssetManager.addAssetPath} on the host
 *       Activity's {@link Resources}, resetting its {@code Configuration.uiMode} back to the
 *       system night mode without recreating the Activity (AndroidX AppCompat / WebView bug).</li>
 *   <li>Toggling {@link AppCompatDelegate#setDefaultNightMode(int)} while another Activity (such
 *       as {@link ShellActivity} or {@link WorkspaceMapActivity}) is stopped in the back stack
 *       can mutate its {@code Resources} or leave it stale when brought forward with
 *       {@code FLAG_ACTIVITY_REORDER_TO_FRONT}.</li>
 * </ol>
 */
public final class ThemeGuard {
    private static final String PREFS = "appearance";
    private static final String KEY_NIGHT = "night";

    private ThemeGuard() {
    }

    public static int savedNightMode(Context context) {
        return context.getSharedPreferences(PREFS, 0)
                .getInt(KEY_NIGHT, AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM);
    }

    public static void applySavedNightMode(Context context) {
        int mode = savedNightMode(context);
        if (AppCompatDelegate.getDefaultNightMode() != mode) {
            AppCompatDelegate.setDefaultNightMode(mode);
        }
    }

    public static int currentNightMask(Context context) {
        return context.getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK;
    }

    public static int systemNightMask(Context context) {
        Context app = context.getApplicationContext();
        int mask = (app != null ? app : context).getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK;
        return mask == Configuration.UI_MODE_NIGHT_YES
                ? Configuration.UI_MODE_NIGHT_YES
                : Configuration.UI_MODE_NIGHT_NO;
    }

    public static int expectedNightMask(int savedMode, int systemNightMask) {
        if (savedMode == AppCompatDelegate.MODE_NIGHT_YES) return Configuration.UI_MODE_NIGHT_YES;
        if (savedMode == AppCompatDelegate.MODE_NIGHT_NO) return Configuration.UI_MODE_NIGHT_NO;
        return systemNightMask == Configuration.UI_MODE_NIGHT_YES
                ? Configuration.UI_MODE_NIGHT_YES
                : Configuration.UI_MODE_NIGHT_NO;
    }

    public static boolean shouldRecreate(
            int createdPref, int currentPref, int createdMask, int expectedMask) {
        return createdPref != currentPref || createdMask != expectedMask;
    }

    static boolean shouldRestoreResources(int createdMask, int actualMask) {
        return actualMask != createdMask;
    }

    @SuppressWarnings("deprecation")
    static void restoreNightMask(Context context, int targetNightMask) {
        Resources resources = context.getResources();
        Configuration current = resources.getConfiguration();
        if ((current.uiMode & Configuration.UI_MODE_NIGHT_MASK) == targetNightMask) return;
        Configuration fixed = new Configuration(current);
        fixed.uiMode = (fixed.uiMode & ~Configuration.UI_MODE_NIGHT_MASK) | targetNightMask;
        resources.updateConfiguration(fixed, resources.getDisplayMetrics());
    }

    /**
     * Call immediately after constructing any {@link android.webkit.WebView} on an Activity
     * context so Chromium's AssetManager reload cannot leave the Activity's night mask drifted.
     */
    static void afterWebViewCreated(Context context) {
        if (context instanceof BaseActivity) {
            ((BaseActivity) context).restoreCreatedThemeAfterWebView();
            return;
        }
        int expected = expectedNightMask(savedNightMode(context), systemNightMask(context));
        restoreNightMask(context, expected);
    }
}
