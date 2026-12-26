/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatActivity;
import androidx.appcompat.app.AppCompatDelegate;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.AppAnalytics;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Dedicated App Settings screen opened from the Server Switcher top bar (T-0273 R13).
 *
 * <p>Uses the Zhihu/Simple Mode visual design system: clean 48dp chrome top bar with hairline,
 * grouped rounded surface card with inline pill toggles for Interface Mode and App Mode, theme
 * ActionSheet picker, language picker, notification settings, and app updates.
 */
public class AppSettingsActivity extends AppCompatActivity {
    private static final String PREFS_APPEARANCE = "appearance";
    private static final String KEY_NIGHT = "night";

    private LinearLayout content;
    private int createdNightPref;
    private int createdNightMask;
    private int createdFontSize;
    private boolean themeRecreating;

    public static Intent intent(Context c) {
        return new Intent(c, AppSettingsActivity.class);
    }

    @Override
    protected void attachBaseContext(Context newBase) {
        super.attachBaseContext(UiModeStore.wrapFontScale(newBase));
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        ThemeGuard.applySavedNightMode(this);
        super.onCreate(savedInstanceState);
        createdNightPref = ThemeGuard.savedNightMode(this);
        createdNightMask = ThemeGuard.currentNightMask(this);
        createdFontSize = UiModeStore.getFontSize(this);

        int chrome = ZhihuReviewCardView.zhihuChrome(this);
        getWindow().setStatusBarColor(chrome);
        getWindow().setNavigationBarColor(chrome);
        WindowInsetsControllerCompat bars =
                WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (bars != null) {
            boolean lightBars = !Ui.isDark(this);
            bars.setAppearanceLightStatusBars(lightBars);
            bars.setAppearanceLightNavigationBars(lightBars);
        }

        LinearLayout root = Ui.column(this);
        root.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));

        // 48dp top chrome bar
        LinearLayout topBar = Ui.row(this);
        topBar.setGravity(Gravity.CENTER_VERTICAL);
        topBar.setBackgroundColor(chrome);
        topBar.setMinimumHeight(Ui.dp(this, 48));
        topBar.setPadding(Ui.dp(this, 4), Ui.dp(this, 2), Ui.dp(this, 12), Ui.dp(this, 2));

        ImageView back = new ImageView(this);
        back.setImageResource(R.drawable.ic_web_back);
        back.setColorFilter(ZhihuReviewCardView.zhihuTitle(this));
        back.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int pad = Ui.dp(this, 10);
        back.setPadding(pad, pad, pad, pad);
        back.setContentDescription(getString(R.string.back));
        back.setTooltipText(getString(R.string.back));
        Ui.clickable(back, com.masteryip.arkstudio.ui.Async.finish(this));
        topBar.addView(back, Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));

        TextView title = Ui.oneLine(Ui.label(this, getString(R.string.app_settings), 16.5f,
                ZhihuReviewCardView.zhihuTitle(this), true));
        topBar.addView(title, Ui.margins(this, 0, Ui.WRAP, 4, 0, 0, 0));
        ((LinearLayout.LayoutParams) title.getLayoutParams()).weight = 1f;

        root.addView(topBar, Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(Ui.divider(this));

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        content = Ui.column(this);
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 12), Ui.dp(this, 12), Ui.dp(this, 24));
        scroll.addView(content, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        root.addView(scroll, Ui.lp(Ui.MATCH, 0, 1f));

        setContentView(root);
        render();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (themeRecreating || isFinishing()) return;
        if (createdFontSize != UiModeStore.getFontSize(this)) {
            themeRecreating = true;
            recreate();
            overridePendingTransition(0, 0);
            return;
        }
        int currentPref = ThemeGuard.savedNightMode(this);
        int expectedMask = ThemeGuard.expectedNightMask(currentPref, ThemeGuard.systemNightMask(this));
        if (ThemeGuard.shouldRecreate(createdNightPref, currentPref, createdNightMask, expectedMask)) {
            themeRecreating = true;
            ThemeGuard.applySavedNightMode(this);
            recreate();
            overridePendingTransition(0, 0);
            return;
        }
        render();
    }

    private void render() {
        if (content == null) return;
        content.removeAllViews();

        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 14));
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 4), Ui.dp(this, 14), Ui.dp(this, 4));

        // 1. 使用模式 (默认 / 高级 / Web unified 3-way inline segmented pills)
        int expMode = UiModeStore.getExperienceMode(this);
        addTriModeRow(card, false,
                getString(R.string.ui_mode_label),
                new String[]{
                        getString(R.string.ui_mode_default),
                        getString(R.string.ui_mode_advanced),
                        getString(R.string.ui_mode_web)
                },
                expMode,
                selected -> {
                    if (UiModeStore.getExperienceMode(this) != selected) {
                        UiModeStore.setExperienceMode(this, Accounts.active(this), selected);
                        render();
                    }
                });

        // 3. 外观与主题 (Theme ActionSheet picker)
        addNavRow(card,
                getString(R.string.simple_me_appearance),
                currentThemeLabel(),
                v -> showThemePicker());

        // 4. 字体大小 (Device-local Font Size ActionSheet picker)
        addNavRow(card,
                getString(R.string.font_size_label),
                UiModeStore.fontSizeLabel(this, UiModeStore.getFontSize(this)),
                v -> UiModeStore.showFontSizePicker(this));

        // 4. 语言
        addNavRow(card,
                getString(R.string.language),
                AppLanguage.displayLabel(this),
                v -> AppLanguage.showPicker(this, mode -> {
                    AppLanguage.setMode(this, mode);
                    render();
                }));

        // 5. 消息通知
        boolean notifyOn = Accounts.notificationsEnabled(this) && Notifications.permitted(this);
        addNavRow(card,
                getString(R.string.notify_settings),
                getString(notifyOn ? R.string.notify_state_on : R.string.notify_state_off),
                com.masteryip.arkstudio.ui.Async.startClick(this, NotifySettingsActivity.intent(this)));

        // 6. 匿名使用统计
        boolean analyticsOn = AppAnalytics.isEnabled(this);
        addTriModeRow(card, true,
                getString(R.string.analytics_setting_title),
                new String[]{
                        getString(R.string.notify_state_on),
                        getString(R.string.notify_state_off)
                },
                analyticsOn ? 0 : 1,
                selected -> {
                    boolean next = selected == 0;
                    if (AppAnalytics.isEnabled(this) != next) {
                        AppAnalytics.setEnabled(this, next);
                        render();
                    }
                });
        TextView analyticsHint = Ui.label(this, getString(R.string.analytics_setting_hint),
                11.5f, ZhihuReviewCardView.zhihuMuted(this), false);
        analyticsHint.setPadding(Ui.dp(this, 2), 0, Ui.dp(this, 2), Ui.dp(this, 10));
        card.addView(analyticsHint, Ui.lp(Ui.MATCH, Ui.WRAP));

        // 7. 关于与更新
        String pendingUpdate = com.masteryip.arkstudio.update.Updater.pendingVersionLabel(this);
        Intent updateIntent = new Intent(this, com.masteryip.arkstudio.update.UpdateActivity.class);
        if (!pendingUpdate.isEmpty()) {
            addNavRowWithBadge(card,
                    getString(R.string.update_title),
                    getString(R.string.update_badge_new, pendingUpdate),
                    com.masteryip.arkstudio.ui.Async.startClick(this, updateIntent));
        } else {
            addNavRow(card,
                    getString(R.string.update_title),
                    getString(R.string.version_short, BuildConfig.VERSION_NAME),
                    com.masteryip.arkstudio.ui.Async.startClick(this, updateIntent));
        }

        content.addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Centered muted version footer
        TextView version = Ui.label(this,
                getString(R.string.version_line, BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE),
                11.5f, ZhihuReviewCardView.zhihuMuted(this), false);
        version.setGravity(Gravity.CENTER);
        version.setPadding(0, Ui.dp(this, 16), 0, Ui.dp(this, 4));
        content.addView(version, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private String currentThemeLabel() {
        int mode = ThemeGuard.savedNightMode(this);
        if (mode == AppCompatDelegate.MODE_NIGHT_NO) return getString(R.string.prefs_light);
        if (mode == AppCompatDelegate.MODE_NIGHT_YES) return getString(R.string.prefs_dark);
        return getString(R.string.language_follow_system);
    }

    private void showThemePicker() {
        showLocalThemePicker(this, () -> themeRecreating = true);
    }

    /** Device-local Light/Dark/System theme picker (never syncs to Desktop server preferences). */
    static void showLocalThemePicker(AppCompatActivity activity) {
        showLocalThemePicker(activity, null);
    }

    static void showLocalThemePicker(AppCompatActivity activity, Runnable beforeRecreate) {
        if (activity == null) return;
        int current = ThemeGuard.savedNightMode(activity);
        ActionSheet.with(activity)
                .title(activity.getString(R.string.simple_me_appearance))
                .add(ActionSheet.Item.of(
                                "system",
                                activity.getString(R.string.language_follow_system),
                                R.drawable.ic_web_smartphone,
                                0,
                                () -> applyLocalNightMode(activity, AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM, beforeRecreate))
                        .withBadge(current == AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM ? "✓" : ""))
                .add(ActionSheet.Item.of(
                                "light",
                                activity.getString(R.string.prefs_light),
                                R.drawable.ic_web_sun,
                                0,
                                () -> applyLocalNightMode(activity, AppCompatDelegate.MODE_NIGHT_NO, beforeRecreate))
                        .withBadge(current == AppCompatDelegate.MODE_NIGHT_NO ? "✓" : ""))
                .add(ActionSheet.Item.of(
                                "dark",
                                activity.getString(R.string.prefs_dark),
                                R.drawable.ic_web_moon,
                                0,
                                () -> applyLocalNightMode(activity, AppCompatDelegate.MODE_NIGHT_YES, beforeRecreate))
                        .withBadge(current == AppCompatDelegate.MODE_NIGHT_YES ? "✓" : ""))
                .show();
    }

    private static void applyLocalNightMode(AppCompatActivity activity, int mode, Runnable beforeRecreate) {
        if (ThemeGuard.savedNightMode(activity) == mode) return;
        activity.getSharedPreferences(PREFS_APPEARANCE, 0).edit().putInt(KEY_NIGHT, mode).apply();
        AppCompatDelegate.setDefaultNightMode(mode);
        if (beforeRecreate != null) beforeRecreate.run();
        activity.recreate();
        activity.overridePendingTransition(0, 0);
    }

    private void addTriModeRow(
            LinearLayout card,
            boolean withDivider,
            String label,
            String[] options,
            int activeIndex,
            java.util.function.IntConsumer onSelect) {
        if (withDivider) card.addView(Ui.divider(this));
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(this, 2), Ui.dp(this, 11), Ui.dp(this, 2), Ui.dp(this, 11));
        TextView lbl = Ui.label(this, label, 14.5f, ZhihuReviewCardView.zhihuTitle(this), false);
        row.addView(lbl, Ui.lp(0, Ui.WRAP, 1f));
        LinearLayout box = Ui.row(this);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        int pad = Ui.dp(this, 2.5f);
        box.setPadding(pad, pad, pad, pad);
        for (int i = 0; i < options.length; i++) {
            final int idx = i;
            box.addView(inlineTogglePill(options[i], i == activeIndex, () -> onSelect.accept(idx)));
        }
        row.addView(box, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View inlineTogglePill(String text, boolean active, Runnable onTap) {
        TextView btn = Ui.oneLine(Ui.label(this, text, 12f,
                active ? Color.WHITE : ZhihuReviewCardView.zhihuMuted(this), active));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(this, 10), Ui.dp(this, 5f), Ui.dp(this, 10), Ui.dp(this, 5f));
        btn.setBackground(active
                ? Ui.rounded(Ui.primaryBtn(this), 0, this, 999)
                : null);
        Ui.clickable(btn, com.masteryip.arkstudio.ui.Async.click(onTap));
        return btn;
    }

    private void addNavRow(LinearLayout card, String label, String value, View.OnClickListener open) {
        card.addView(Ui.divider(this));
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(this, 2), Ui.dp(this, 13), Ui.dp(this, 2), Ui.dp(this, 13));
        row.addView(Ui.label(this, label, 14.5f, ZhihuReviewCardView.zhihuTitle(this), false),
                Ui.lp(0, Ui.WRAP, 1f));
        if (value != null && !value.isEmpty()) {
            row.addView(Ui.oneLine(Ui.label(this, value, 13f,
                    ZhihuReviewCardView.zhihuMuted(this), false)),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        }
        row.addView(Ui.label(this, "  ›", 19f, Ui.faint(this), false));
        Ui.clickable(row, open);
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void addNavRowWithBadge(LinearLayout card, String label, String badgeText, View.OnClickListener open) {
        card.addView(Ui.divider(this));
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(this, 2), Ui.dp(this, 13), Ui.dp(this, 2), Ui.dp(this, 13));
        row.addView(Ui.label(this, label, 14.5f, ZhihuReviewCardView.zhihuTitle(this), false),
                Ui.lp(0, Ui.WRAP, 1f));
        int accent = Ui.primaryBtn(this);
        TextView pill = Ui.oneLine(Ui.label(this, badgeText, 11.5f, accent, true));
        pill.setBackground(Ui.rounded(
                androidx.core.graphics.ColorUtils.setAlphaComponent(accent, Ui.isDark(this) ? 44 : 24),
                androidx.core.graphics.ColorUtils.setAlphaComponent(accent, Ui.isDark(this) ? 105 : 65),
                this, 999));
        pill.setPadding(Ui.dp(this, 8), Ui.dp(this, 2.5f), Ui.dp(this, 8), Ui.dp(this, 2.5f));
        row.addView(pill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        row.addView(Ui.label(this, "  ›", 19f, Ui.faint(this), false));
        Ui.clickable(row, open);
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }
}
