/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import android.app.Activity;

/** Store-flavor no-op {@code UpdatePromptSheet}: app-store builds never prompt for APK sideloading. */
public final class UpdatePromptSheet {
    private UpdatePromptSheet() {
    }

    public static void show(Activity activity, Updater.Check check) {
    }
}
