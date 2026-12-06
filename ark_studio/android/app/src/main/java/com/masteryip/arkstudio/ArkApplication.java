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
    }
}
