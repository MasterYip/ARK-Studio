/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import android.content.Context;

/**
 * Store-flavor no-op implementation of {@code Updater}.
 *
 * <p>App-store builds (Google Play and China Mainland Android markets) never
 * download or self-install APKs and never declare
 * {@code REQUEST_INSTALL_PACKAGES}. Updates are delivered exclusively through
 * the respective app store.</p>
 */
public final class Updater {
    public static final class Check {
        public String base = "";
        public String error = "";
        public long checkedAt;
    }

    public interface Listener {
        void onUpdateStateChanged();
    }

    public interface CheckCallback {
        void onResult(Check check);
    }

    private Updater() {
    }

    public static void addListener(Listener listener) {
    }

    public static void removeListener(Listener listener) {
    }

    public static void recordVersionSeen(Context c) {
    }

    public static boolean hasPendingUpdate(Context c) {
        return false;
    }

    public static String pendingVersionLabel(Context c) {
        return "";
    }

    public static boolean shouldShowPrompt(Context c, Check check) {
        return false;
    }

    public static void checkIfDue(Context c, CheckCallback callback) {
        if (callback != null) {
            callback.onResult(new Check());
        }
    }
}
