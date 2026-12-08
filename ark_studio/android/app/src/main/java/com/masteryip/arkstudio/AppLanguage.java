/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;

import androidx.appcompat.app.AppCompatDelegate;
import androidx.core.os.LocaleListCompat;

import com.masteryip.arkstudio.ui.ActionSheet;

import java.util.Locale;

/**
 * In-app language selector supporting Follow system, English, and Simplified Chinese
 * across Android 8–15 without bouncing users out to Android System Settings.
 */
public final class AppLanguage {
    static final String MODE_SYSTEM = "system";
    static final String MODE_EN = "en";
    static final String MODE_ZH = "zh";

    private static final String PREFS = "app_language";
    private static final String KEY_MODE = "mode";

    private AppLanguage() {}

    static String normalize(String raw) {
        if (raw == null) return MODE_SYSTEM;
        String v = raw.trim().toLowerCase(Locale.ROOT);
        if (v.startsWith("zh")) return MODE_ZH;
        if (v.startsWith("en")) return MODE_EN;
        return MODE_SYSTEM;
    }

    static LocaleListCompat toLocaleList(String mode) {
        String norm = normalize(mode);
        if (MODE_ZH.equals(norm)) return LocaleListCompat.forLanguageTags("zh");
        if (MODE_EN.equals(norm)) return LocaleListCompat.forLanguageTags("en");
        return LocaleListCompat.getEmptyLocaleList();
    }

    static String currentMode(Context c) {
        String saved = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY_MODE, null);
        if (saved != null) return normalize(saved);
        LocaleListCompat active = AppCompatDelegate.getApplicationLocales();
        if (active == null || active.isEmpty()) return MODE_SYSTEM;
        Locale first = active.get(0);
        return first == null ? MODE_SYSTEM : normalize(first.getLanguage());
    }

    static void applySaved(Context c) {
        String saved = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY_MODE, null);
        if (saved == null) return;
        AppCompatDelegate.setApplicationLocales(toLocaleList(saved));
    }

    static void setMode(Context c, String mode) {
        String norm = normalize(mode);
        c.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString(KEY_MODE, norm).apply();
        AppCompatDelegate.setApplicationLocales(toLocaleList(norm));
    }

    static String displayLabel(Context c) {
        String mode = currentMode(c);
        if (MODE_ZH.equals(mode)) return "中文";
        if (MODE_EN.equals(mode)) return "English";
        return c.getString(R.string.language_follow_system);
    }

    static int checkedIndex(String mode) {
        String norm = normalize(mode);
        if (MODE_ZH.equals(norm)) return 1;
        if (MODE_EN.equals(norm)) return 2;
        return 0;
    }

    static String modeForIndex(int index) {
        if (index == 1) return MODE_ZH;
        if (index == 2) return MODE_EN;
        return MODE_SYSTEM;
    }

    static String effectiveLanguageTag(Context c, String mode) {
        String norm = normalize(mode);
        if (!MODE_SYSTEM.equals(norm)) return norm;
        Locale sys = Locale.getDefault();
        return sys != null && "zh".equalsIgnoreCase(sys.getLanguage()) ? MODE_ZH : MODE_EN;
    }

    /**
     * Returns a configuration-wrapped {@link Context} honoring the user's saved in-app language
     * for components outside {@link androidx.appcompat.app.AppCompatActivity} (such as Home Screen
     * {@link android.appwidget.AppWidgetProvider} broadcasts and background workers).
     */
    public static Context localizedContext(Context c) {
        if (c == null) return null;
        String mode = currentMode(c);
        if (MODE_SYSTEM.equals(mode)) return c;
        Locale locale = MODE_ZH.equals(mode) ? Locale.SIMPLIFIED_CHINESE : Locale.ENGLISH;
        android.content.res.Configuration cfg = new android.content.res.Configuration(
                c.getResources().getConfiguration());
        cfg.setLocale(locale);
        return c.createConfigurationContext(cfg);
    }

    static void showPicker(Context c, java.util.function.Consumer<String> onSelected) {
        String[] labels = {
                c.getString(R.string.language_follow_system),
                "中文",
                "English"
        };
        int checked = checkedIndex(currentMode(c));
        ActionSheet.choose(
                c,
                R.string.language,
                labels,
                checked,
                which -> {
                    String chosen = modeForIndex(which);
                    if (onSelected != null) onSelected.accept(chosen);
                    else setMode(c, chosen);
                });
    }
}
