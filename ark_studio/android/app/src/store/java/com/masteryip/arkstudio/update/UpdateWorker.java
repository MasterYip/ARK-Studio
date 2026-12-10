/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import android.content.Context;

import androidx.work.WorkManager;

/**
 * Store-flavor no-op {@code UpdateWorker}.
 *
 * <p>Cancels any leftover periodic updater job (for example if a device
 * upgraded from a direct-distribution APK to a store build) and never schedules
 * background APK update checks.</p>
 */
public final class UpdateWorker {
    private static final String UNIQUE = "ark_update_check";

    private UpdateWorker() {
    }

    public static void sync(Context c) {
        try {
            WorkManager.getInstance(c.getApplicationContext()).cancelUniqueWork(UNIQUE);
        } catch (RuntimeException ignored) {
        }
    }
}
