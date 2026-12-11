/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import android.app.Activity;
import android.content.ContentResolver;
import android.content.Context;
import android.content.res.Resources;
import android.os.Build;
import android.provider.Settings;
import android.view.View;
import android.view.Window;
import android.view.WindowInsets;

import androidx.core.graphics.Insets;
import androidx.core.view.WindowInsetsCompat;

import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.model.BackNavigationPolicy;

/**
 * Runtime detector for the Android device's active system navigation mode
 * (3-button / 2-button Back key vs. edge-swipe gesture navigation).
 */
public final class NavigationMode {
    private NavigationMode() {
    }

    /**
     * Evaluates live WindowInsets, system settings, OEM gesture settings, and framework
     * resources on each call so switching system navigation mode takes effect immediately.
     */
    public static BackNavigationPolicy.Mode detect(Activity activity) {
        if (activity == null) return BackNavigationPolicy.Mode.BUTTONS;

        boolean hasInsets = false;
        int gestureLeft = 0;
        int gestureRight = 0;
        int tappableBottom = 0;

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            Window window = activity.getWindow();
            View decor = window != null ? window.getDecorView() : null;
            WindowInsets raw = decor != null ? decor.getRootWindowInsets() : null;
            if (raw != null) {
                WindowInsetsCompat compat = WindowInsetsCompat.toWindowInsetsCompat(raw, decor);
                Insets gestures = compat.getInsets(WindowInsetsCompat.Type.systemGestures());
                Insets tappable = compat.getInsets(WindowInsetsCompat.Type.tappableElement());
                gestureLeft = Math.max(0, gestures.left);
                gestureRight = Math.max(0, gestures.right);
                tappableBottom = Math.max(0, tappable.bottom);
                hasInsets = gestureLeft > 0 || gestureRight > 0 || tappableBottom > 0;
            }
        }

        ContentResolver resolver = activity.getContentResolver();
        int aospMode = readSecureInt(resolver, "navigation_mode", BackNavigationPolicy.NAV_MODE_UNKNOWN);
        int oemFlag = BackNavigationPolicy.normalizeOemGestureFlag(
                readGlobalInt(resolver, "force_fsg_nav_bar", -1),
                readSecureInt(resolver, "secure_gesture_navigation", -1),
                readSecureInt(resolver, "hide_navigationbar_enable", -1),
                readSecureInt(resolver, "navigation_gesture_on", -1),
                readGlobalInt(resolver, "navigation_bar_gesture_while_hidden", -1)
        );
        int resMode = readFrameworkInteractionMode(activity);

        return BackNavigationPolicy.detect(new BackNavigationPolicy.Signals(
                hasInsets,
                gestureLeft,
                gestureRight,
                tappableBottom,
                aospMode,
                oemFlag,
                resMode
        ));
    }

    /** Returns the localized prompt matching the detected navigation mode. */
    public static String backToServerListPrompt(Context context, BackNavigationPolicy.Mode mode) {
        return context.getString(mode == BackNavigationPolicy.Mode.GESTURE
                ? R.string.back_again_servers_gesture
                : R.string.back_again_servers_button);
    }

    private static int readSecureInt(ContentResolver resolver, String key, int fallback) {
        if (resolver == null) return fallback;
        try {
            return Settings.Secure.getInt(resolver, key, fallback);
        } catch (Throwable ignored) {
            return fallback;
        }
    }

    private static int readGlobalInt(ContentResolver resolver, String key, int fallback) {
        if (resolver == null) return fallback;
        try {
            return Settings.Global.getInt(resolver, key, fallback);
        } catch (Throwable ignored) {
            return fallback;
        }
    }

    private static int readFrameworkInteractionMode(Context context) {
        try {
            Resources res = context.getResources();
            int id = res.getIdentifier("config_navBarInteractionMode", "integer", "android");
            return id > 0 ? res.getInteger(id) : BackNavigationPolicy.NAV_MODE_UNKNOWN;
        } catch (Throwable ignored) {
            return BackNavigationPolicy.NAV_MODE_UNKNOWN;
        }
    }
}
