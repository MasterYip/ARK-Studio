/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Application;

/** Applies the saved day/night preference at process start before any Activity or WebView runs. */
public final class ArkApplication extends Application {
    @Override
    public void onCreate() {
        super.onCreate();
        BadgeStore.init(this);
        ThemeGuard.applySavedNightMode(this);
        AppLanguage.applySaved(this);
        com.masteryip.arkstudio.ui.MarkdownView.setRichRenderer(RichDocumentView::create);
        com.masteryip.arkstudio.ui.Images.setWebViewHook(ThemeGuard::afterWebViewCreated);
    }
}
