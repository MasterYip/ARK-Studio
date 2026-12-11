/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

/**
 * Pure-Java navigation mode detection policy for Android back interaction.
 *
 * <p>Distinguishes classic Back-key navigation (3-button / 2-button navigation bar) from
 * edge-swipe gesture navigation (Android 10+ gestural nav and OEM full-screen gestures)
 * so the root-tab "back again for server list" prompt adapts accurately at runtime.
 */
public final class BackNavigationPolicy {
    public enum Mode {
        /** 3-button or 2-button navigation bar with an explicit Back button. */
        BUTTONS,
        /** Full-screen edge-swipe gesture navigation (left/right inward swipe to go back). */
        GESTURE
    }

    /** AOSP {@code Settings.Secure.navigation_mode} values. */
    public static final int NAV_MODE_UNKNOWN = -1;
    public static final int NAV_MODE_THREE_BUTTON = 0;
    public static final int NAV_MODE_TWO_BUTTON = 1;
    public static final int NAV_MODE_GESTURAL = 2;

    /** Normalized OEM gesture flag values. */
    public static final int OEM_UNKNOWN = -1;
    public static final int OEM_BUTTONS = 0;
    public static final int OEM_GESTURE = 1;

    /** Raw signals captured from Android WindowInsets, system settings, OEM keys, and resources. */
    public static final class Signals {
        public final boolean hasWindowInsets;
        public final int systemGestureLeft;
        public final int systemGestureRight;
        public final int tappableBottom;
        public final int aospNavigationMode;
        public final int oemGestureFlag;
        public final int resourceInteractionMode;

        public Signals(boolean hasWindowInsets,
                       int systemGestureLeft,
                       int systemGestureRight,
                       int tappableBottom,
                       int aospNavigationMode,
                       int oemGestureFlag,
                       int resourceInteractionMode) {
            this.hasWindowInsets = hasWindowInsets;
            this.systemGestureLeft = systemGestureLeft;
            this.systemGestureRight = systemGestureRight;
            this.tappableBottom = tappableBottom;
            this.aospNavigationMode = aospNavigationMode;
            this.oemGestureFlag = oemGestureFlag;
            this.resourceInteractionMode = resourceInteractionMode;
        }
    }

    private BackNavigationPolicy() {
    }

    /**
     * Resolves the active navigation mode with live WindowInsets taking highest priority,
     * falling back to AOSP {@code navigation_mode}, OEM gesture flags, and the framework
     * {@code config_navBarInteractionMode} integer resource.
     */
    public static Mode detect(Signals signals) {
        if (signals == null) return Mode.BUTTONS;

        // 1. Live WindowInsets (API 29+): edge-swipe gesture zones are the runtime ground truth.
        if (signals.hasWindowInsets) {
            if (signals.systemGestureLeft > 0 || signals.systemGestureRight > 0) {
                return Mode.GESTURE;
            }
            if (signals.tappableBottom > 0) {
                return Mode.BUTTONS;
            }
        }

        // 2. Standard AOSP Settings.Secure "navigation_mode".
        if (signals.aospNavigationMode == NAV_MODE_GESTURAL) {
            return Mode.GESTURE;
        }
        if (signals.aospNavigationMode == NAV_MODE_THREE_BUTTON
                || signals.aospNavigationMode == NAV_MODE_TWO_BUTTON) {
            return Mode.BUTTONS;
        }

        // 3. OEM-specific gesture settings (MIUI/HyperOS, Huawei/Honor, ColorOS, vivo, Samsung).
        if (signals.oemGestureFlag == OEM_GESTURE) {
            return Mode.GESTURE;
        }
        if (signals.oemGestureFlag == OEM_BUTTONS) {
            return Mode.BUTTONS;
        }

        // 4. Framework overlay integer resource "config_navBarInteractionMode".
        if (signals.resourceInteractionMode == NAV_MODE_GESTURAL) {
            return Mode.GESTURE;
        }
        if (signals.resourceInteractionMode == NAV_MODE_THREE_BUTTON
                || signals.resourceInteractionMode == NAV_MODE_TWO_BUTTON) {
            return Mode.BUTTONS;
        }

        return Mode.BUTTONS;
    }

    /**
     * Normalizes vendor-specific navigation settings into {@link #OEM_GESTURE},
     * {@link #OEM_BUTTONS}, or {@link #OEM_UNKNOWN}.
     *
     * @param miuiFsg                   Xiaomi MIUI/HyperOS {@code Global.force_fsg_nav_bar} (1=gesture, 0=buttons)
     * @param huaweiGesture             Huawei/Honor {@code Secure.secure_gesture_navigation} (1=gesture, 0=buttons)
     * @param colorOsHideNav            OPPO/OnePlus ColorOS {@code Secure.hide_navigationbar_enable} (2/3=gesture, 0=buttons)
     * @param vivoGesture               vivo/OriginOS {@code Secure.navigation_gesture_on} (2=gesture, 0=buttons)
     * @param samsungGestureWhileHidden Samsung One UI {@code Global.navigation_bar_gesture_while_hidden} (1=gesture)
     */
    public static int normalizeOemGestureFlag(int miuiFsg,
                                              int huaweiGesture,
                                              int colorOsHideNav,
                                              int vivoGesture,
                                              int samsungGestureWhileHidden) {
        if (miuiFsg == 1 || huaweiGesture == 1
                || colorOsHideNav == 2 || colorOsHideNav == 3
                || vivoGesture == 2
                || samsungGestureWhileHidden == 1) {
            return OEM_GESTURE;
        }
        if (miuiFsg == 0 || huaweiGesture == 0 || colorOsHideNav == 0 || vivoGesture == 0) {
            return OEM_BUTTONS;
        }
        return OEM_UNKNOWN;
    }
}
