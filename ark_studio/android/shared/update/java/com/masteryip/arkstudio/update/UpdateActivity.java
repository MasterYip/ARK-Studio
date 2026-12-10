/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import android.Manifest;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.PorterDuff;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.SystemClock;
import android.provider.Settings;
import android.text.TextUtils;
import android.text.format.DateUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import androidx.appcompat.app.AppCompatActivity;
import androidx.appcompat.widget.SwitchCompat;
import androidx.core.graphics.ColorUtils;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.masteryip.arkstudio.ArkDialogs;
import com.masteryip.arkstudio.BuildConfig;
import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.ThemeGuard;
import com.masteryip.arkstudio.UiModeStore;
import com.masteryip.arkstudio.ZhihuReviewCardView;
import com.masteryip.arkstudio.ui.Ui;

import java.io.File;
import java.util.List;

/**
 * ARK-styled About & Updates screen (aligned with Desktop Settings › About):
 * official ARK lockup hero card, version/channel/baseline metadata pills,
 * interactive update checker with release notes & download speed/progress bar,
 * auto-check & install permission controls, author/licence/affiliations
 * (RoboParty Lab, HIT, SII, SFTR), and open-source project resource links.
 */
public final class UpdateActivity extends AppCompatActivity {
    public static final String EXTRA_AUTO_INSTALL = "auto_install";

    private static final String WEBSITE = "https://masteryip.github.io/ark-studio-site/";
    private static final String GITHUB_BASE = "https://github.com/MasterYip";
    private static final String AUTHOR_URL = GITHUB_BASE;
    private static final String REPO_URL = GITHUB_BASE + "/ARK-Studio";
    private static final String LICENSE_URL = REPO_URL + "/blob/main/LICENSE";
    private static final String RELEASES_URL = REPO_URL + "/releases/latest";
    private static final String DOCS_URL = REPO_URL + "/blob/main/docs/README.md";
    private static final String ISSUES_URL = REPO_URL + "/issues";
    private static final String ACKNOWLEDGEMENTS_URL = REPO_URL + "/blob/main/ACKNOWLEDGEMENTS.md";

    private LinearLayout updatedNoticeSlot;
    private View statusDot;
    private TextView lastCheckView;
    private TextView statusTitleView;
    private TextView statusMetaView;
    private TextView channelNoteView;
    private LinearLayout highlightsBox;
    private LinearLayout progressBox;
    private FrameLayout progressTrack;
    private View progressFill;
    private TextView progressSizeView;
    private TextView progressSpeedView;
    private Button checkButton;
    private Button primaryActionButton;
    private TextView permStatusView;

    private Updater.Check last;
    private boolean busy;
    private boolean resumeInstall;
    private boolean pendingAutoInstall;
    private boolean installFailed;
    private int createdNightPref;
    private int createdNightMask;
    private int createdFontSize;
    private boolean themeRecreating;

    public static Intent intent(Context c, boolean autoInstall) {
        return new Intent(c, UpdateActivity.class).putExtra(EXTRA_AUTO_INSTALL, autoInstall);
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

        Updater.ensureChannel(this);
        Updater.recordVersionSeen(this);
        UpdateWorker.sync(this);
        pendingAutoInstall = getIntent().getBooleanExtra(EXTRA_AUTO_INSTALL, false);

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

        root.addView(buildTopBar(chrome), Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(Ui.divider(this));

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        LinearLayout page = Ui.column(this);
        page.setPadding(Ui.dp(this, 12), Ui.dp(this, 12), Ui.dp(this, 12), Ui.dp(this, 28));

        updatedNoticeSlot = Ui.column(this);
        page.addView(updatedNoticeSlot, Ui.lp(Ui.MATCH, Ui.WRAP));
        renderUpdatedNotice();

        page.addView(buildHeroCard(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        page.addView(buildUpdateCard(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        page.addView(buildPreferencesCard(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        page.addView(buildCreditsAndAffiliationsCard(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        page.addView(buildResourcesCard(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));
        page.addView(buildFooter(), Ui.lp(Ui.MATCH, Ui.WRAP));

        scroll.addView(page, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        root.addView(scroll, Ui.lp(Ui.MATCH, 0, 1f));
        setContentView(root);

        refreshPermissionLabel();
        refreshLastCheckLabel();

        Updater.Check cached = Updater.cachedCheck(this);
        if (cached != null) {
            showCheck(cached);
            if (pendingAutoInstall
                    && cached.decision == UpdateModel.NEWER
                    && UpdatePromptPolicy.canSelfInstallInPlace(getPackageName(), cached.entry, Updater.isPreviewBuild())) {
                pendingAutoInstall = false;
                startInstall();
                return;
            }
        }
        runCheck();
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
        refreshPermissionLabel();
        if (resumeInstall && Updater.mayInstall(this)) {
            resumeInstall = false;
            startInstall();
        }
    }

    // --------------------------------------------------------- Top Chrome Bar

    private View buildTopBar(int chrome) {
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
        back.setContentDescription(getString(R.string.update_back));
        back.setTooltipText(getString(R.string.update_back));
        Ui.clickable(back, v -> finish());
        topBar.addView(back, Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));

        TextView title = Ui.oneLine(Ui.label(this, getString(R.string.update_title), 16.5f,
                ZhihuReviewCardView.zhihuTitle(this), true));
        topBar.addView(title, Ui.margins(this, 0, Ui.WRAP, 4, 0, 0, 0));
        ((LinearLayout.LayoutParams) title.getLayoutParams()).weight = 1f;
        return topBar;
    }

    // --------------------------------------------------- Updated Notice Banner

    private void renderUpdatedNotice() {
        if (updatedNoticeSlot == null) return;
        updatedNoticeSlot.removeAllViews();
        String[] notice = Updater.updatedNotice(this);
        if (notice == null) return;

        boolean dark = Ui.isDark(this);
        int okColor = Ui.semOk(this);
        LinearLayout banner = Ui.row(this);
        banner.setGravity(Gravity.CENTER_VERTICAL);
        banner.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(okColor, dark ? 34 : 20),
                ColorUtils.setAlphaComponent(okColor, dark ? 96 : 60),
                this, 12));
        banner.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 10), Ui.dp(this, 10));

        View dot = new View(this);
        GradientDrawable dotBg = new GradientDrawable();
        dotBg.setShape(GradientDrawable.OVAL);
        dotBg.setColor(okColor);
        dot.setBackground(dotBg);
        banner.addView(dot, Ui.margins(this, Ui.dp(this, 8), Ui.dp(this, 8), 0, 0, 10, 0));

        LinearLayout textCol = Ui.column(this);
        textCol.addView(Ui.label(this, getString(R.string.update_updated_title, "v" + notice[1]),
                13.5f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(Ui.MATCH, Ui.WRAP));
        if (notice[0] != null && !notice[0].isEmpty()) {
            textCol.addView(Ui.label(this, getString(R.string.update_updated_from, "v" + notice[0]),
                    11.5f, ZhihuReviewCardView.zhihuMuted(this), false), Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        banner.addView(textCol, Ui.lp(0, Ui.WRAP, 1f));

        TextView close = Ui.oneLine(Ui.label(this, getString(R.string.update_dismiss), 12f, okColor, true));
        close.setPadding(Ui.dp(this, 10), Ui.dp(this, 5), Ui.dp(this, 10), Ui.dp(this, 5));
        close.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(okColor, dark ? 44 : 24), 0, this, 999));
        Ui.clickable(close, v -> {
            Updater.dismissUpdatedNotice(this);
            renderUpdatedNotice();
        });
        banner.addView(close, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        updatedNoticeSlot.addView(banner, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
    }

    // --------------------------------------------------- 1. ARK Brand Hero Card

    private View buildHeroCard() {
        boolean dark = Ui.isDark(this);
        int surface = ZhihuReviewCardView.zhihuSurface(this);
        int accent = Ui.primaryBtn(this);

        LinearLayout card = Ui.column(this);
        card.setGravity(Gravity.CENTER_HORIZONTAL);
        int topTint = dark ? Color.parseColor("#132038") : Color.parseColor("#EFF5FF");
        GradientDrawable bg = new GradientDrawable(
                GradientDrawable.Orientation.TOP_BOTTOM, new int[]{topTint, surface});
        bg.setCornerRadius(Ui.dp(this, 16));
        bg.setStroke(Ui.dp(this, 1), ColorUtils.setAlphaComponent(accent, dark ? 76 : 44));
        card.setBackground(bg);
        card.setPadding(Ui.dp(this, 16), Ui.dp(this, 22), Ui.dp(this, 16), Ui.dp(this, 18));

        // Official ARK Studio vector lockup (dark / light variants)
        ImageView lockup = new ImageView(this);
        lockup.setImageResource(dark ? R.drawable.ic_ark_lockup_dark : R.drawable.ic_ark_lockup_light);
        lockup.setScaleType(ImageView.ScaleType.FIT_CENTER);
        lockup.setContentDescription(getString(R.string.app_name));
        card.addView(lockup, Ui.margins(this, Ui.dp(this, 194), Ui.dp(this, 42), 0, 0, 0, 10));

        TextView tagline = Ui.label(this, getString(R.string.about_description),
                13f, ZhihuReviewCardView.zhihuMuted(this), false);
        tagline.setGravity(Gravity.CENTER);
        tagline.setLineSpacing(Ui.dp(this, 2.5f), 1f);
        card.addView(tagline, Ui.margins(this, Ui.MATCH, Ui.WRAP, 6, 0, 6, 14));

        // Metadata pills row: version/build, channel, ARK release baseline
        LinearLayout pills = Ui.row(this);
        pills.setGravity(Gravity.CENTER);

        String verPill = getString(R.string.about_build_pill, BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE);
        View verBadge = metaPill(verPill, accent, dark);
        Ui.clickable(verBadge, v -> copyDiagnostics());
        pills.addView(verBadge, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

        boolean preview = Updater.isPreviewBuild();
        int chanColor = preview ? Ui.semWarnSolid(this) : Ui.semOk(this);
        String chanLabel = getString(preview ? R.string.about_channel_preview : R.string.about_channel_release);
        pills.addView(metaPill(chanLabel, chanColor, dark),
                Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, BuildConfig.ARK_RELEASE.isEmpty() ? 0 : 6, 0));

        if (!BuildConfig.ARK_RELEASE.isEmpty()) {
            pills.addView(metaPill(getString(R.string.about_base_pill, BuildConfig.ARK_RELEASE),
                    ZhihuReviewCardView.zhihuMuted(this), dark), Ui.lp(Ui.WRAP, Ui.WRAP));
        }

        card.addView(pills, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }

    private View metaPill(String text, int color, boolean dark) {
        TextView tv = Ui.oneLine(Ui.label(this, text, 11.5f, color, true));
        tv.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(color, dark ? 38 : 20),
                ColorUtils.setAlphaComponent(color, dark ? 95 : 52),
                this, 999));
        tv.setPadding(Ui.dp(this, 9), Ui.dp(this, 3.5f), Ui.dp(this, 9), Ui.dp(this, 3.5f));
        return tv;
    }

    // --------------------------------------------------- 2. Update Status Card

    private View buildUpdateCard() {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 13), Ui.dp(this, 14), Ui.dp(this, 14));

        // Header row: title + last checked relative timestamp
        LinearLayout head = Ui.row(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.addView(Ui.label(this, getString(R.string.about_section_update),
                14.5f, ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(0, Ui.WRAP, 1f));
        lastCheckView = Ui.oneLine(Ui.label(this, "", 11.5f, ZhihuReviewCardView.zhihuMuted(this), false));
        head.addView(lastCheckView, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(head, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // Status row
        LinearLayout statusRow = Ui.row(this);
        statusRow.setGravity(Gravity.CENTER_VERTICAL);
        statusDot = new View(this);
        setStatusDotColor(Ui.primaryBtn(this));
        statusRow.addView(statusDot, Ui.margins(this, Ui.dp(this, 8), Ui.dp(this, 8), 0, 0, 9, 0));

        LinearLayout statusTexts = Ui.column(this);
        statusTitleView = Ui.label(this, getString(R.string.update_checking),
                14f, ZhihuReviewCardView.zhihuTitle(this), true);
        statusTexts.addView(statusTitleView, Ui.lp(Ui.MATCH, Ui.WRAP));
        statusMetaView = Ui.label(this, "", 12f, ZhihuReviewCardView.zhihuMuted(this), false);
        statusMetaView.setVisibility(View.GONE);
        statusTexts.addView(statusMetaView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        statusRow.addView(statusTexts, Ui.lp(0, Ui.WRAP, 1f));
        card.addView(statusRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Preview cross-channel explanatory note (hidden unless needed)
        channelNoteView = Ui.label(this, getString(R.string.update_preview_channel),
                12f, ZhihuReviewCardView.zhihuMuted(this), false);
        channelNoteView.setLineSpacing(Ui.dp(this, 2), 1f);
        channelNoteView.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(Ui.semWarnSolid(this), Ui.isDark(this) ? 30 : 18),
                ColorUtils.setAlphaComponent(Ui.semWarnSolid(this), Ui.isDark(this) ? 85 : 50),
                this, 10));
        channelNoteView.setPadding(Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 10), Ui.dp(this, 8));
        channelNoteView.setVisibility(View.GONE);
        card.addView(channelNoteView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 10));

        // Release notes highlights container (hidden unless update available with notes)
        highlightsBox = Ui.column(this);
        highlightsBox.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuPillBg(this),
                ColorUtils.setAlphaComponent(Ui.border(this), 110), this, 10));
        highlightsBox.setPadding(Ui.dp(this, 11), Ui.dp(this, 9), Ui.dp(this, 11), Ui.dp(this, 9));
        highlightsBox.setVisibility(View.GONE);
        card.addView(highlightsBox, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 10));

        // Custom Desktop-parity 6dp rounded download progress bar + size/speed meta row
        progressBox = Ui.column(this);
        progressBox.setVisibility(View.GONE);
        progressTrack = new FrameLayout(this);
        progressTrack.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(Ui.primaryBtn(this), Ui.isDark(this) ? 40 : 28),
                0, this, 999));
        progressFill = new View(this);
        progressFill.setBackground(Ui.rounded(Ui.primaryBtn(this), 0, this, 999));
        progressTrack.addView(progressFill, new FrameLayout.LayoutParams(0, Ui.MATCH));
        progressBox.addView(progressTrack, Ui.lp(Ui.MATCH, Ui.dp(this, 6)));

        LinearLayout progressMeta = Ui.row(this);
        progressMeta.setGravity(Gravity.CENTER_VERTICAL);
        progressSizeView = Ui.oneLine(Ui.label(this, "", 11.5f, ZhihuReviewCardView.zhihuMuted(this), false));
        progressSpeedView = Ui.oneLine(Ui.label(this, "", 11.5f, ZhihuReviewCardView.zhihuMuted(this), false));
        progressMeta.addView(progressSizeView, Ui.lp(0, Ui.WRAP, 1f));
        progressMeta.addView(progressSpeedView, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        progressBox.addView(progressMeta, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 5, 0, 0));
        card.addView(progressBox, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 10));

        // Action buttons row
        LinearLayout actions = Ui.row(this);
        actions.setGravity(Gravity.CENTER_VERTICAL);

        checkButton = Ui.button(this, getString(R.string.update_check), false, false);
        checkButton.setOnClickListener(v -> runCheck());
        actions.addView(checkButton, Ui.lp(0, Ui.WRAP, 1f));

        primaryActionButton = Ui.button(this, getString(R.string.update_install), true, false);
        primaryActionButton.setVisibility(View.GONE);
        primaryActionButton.setOnClickListener(v -> onPrimaryUpdateAction());
        actions.addView(primaryActionButton, Ui.margins(this, 0, Ui.WRAP, 8, 0, 0, 0));
        ((LinearLayout.LayoutParams) primaryActionButton.getLayoutParams()).weight = 1.25f;

        card.addView(actions, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
        return card;
    }

    // --------------------------------------------------- 3. Preferences Card

    private View buildPreferencesCard() {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 4), Ui.dp(this, 14), Ui.dp(this, 4));

        // Row 1: Auto-check switch
        LinearLayout autoRow = Ui.row(this);
        autoRow.setGravity(Gravity.CENTER_VERTICAL);
        autoRow.setPadding(Ui.dp(this, 2), Ui.dp(this, 11), Ui.dp(this, 2), Ui.dp(this, 11));

        LinearLayout autoCol = Ui.column(this);
        autoCol.addView(Ui.label(this, getString(R.string.update_auto),
                14.5f, ZhihuReviewCardView.zhihuTitle(this), false), Ui.lp(Ui.MATCH, Ui.WRAP));
        TextView detail = Ui.label(this, getString(R.string.update_auto_detail),
                12f, ZhihuReviewCardView.zhihuMuted(this), false);
        detail.setLineSpacing(Ui.dp(this, 1.5f), 1f);
        autoCol.addView(detail, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        autoRow.addView(autoCol, Ui.lp(0, Ui.WRAP, 1f));

        SwitchCompat autoSwitch = new SwitchCompat(this);
        autoSwitch.setChecked(Updater.autoCheck(this));
        autoSwitch.setContentDescription(getString(R.string.update_auto));
        styleSwitch(autoSwitch);
        autoSwitch.setOnCheckedChangeListener((v, on) -> {
            Updater.setAutoCheck(this, on);
            if (on && Build.VERSION.SDK_INT >= 33
                    && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 43);
            }
        });
        autoRow.addView(autoSwitch, Ui.margins(this, Ui.WRAP, Ui.WRAP, 10, 0, 0, 0));
        card.addView(autoRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 2: Install unknown apps permission status
        card.addView(Ui.divider(this));
        LinearLayout permRow = Ui.row(this);
        permRow.setGravity(Gravity.CENTER_VERTICAL);
        permRow.setPadding(Ui.dp(this, 2), Ui.dp(this, 12), Ui.dp(this, 2), Ui.dp(this, 12));
        permRow.addView(Ui.label(this, getString(R.string.about_install_perm_label),
                14.5f, ZhihuReviewCardView.zhihuTitle(this), false), Ui.lp(0, Ui.WRAP, 1f));
        permStatusView = Ui.oneLine(Ui.label(this, "", 12.5f, ZhihuReviewCardView.zhihuMuted(this), true));
        permRow.addView(permStatusView, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        permRow.addView(Ui.label(this, "  ›", 19f, Ui.faint(this), false));
        Ui.clickable(permRow, v -> {
            if (Build.VERSION.SDK_INT >= 26) {
                try {
                    startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                            Uri.parse("package:" + getPackageName())));
                } catch (Exception ignored) {
                }
            }
        });
        card.addView(permRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 3: Update source info
        card.addView(Ui.divider(this));
        LinearLayout srcRow = Ui.row(this);
        srcRow.setGravity(Gravity.CENTER_VERTICAL);
        srcRow.setPadding(Ui.dp(this, 2), Ui.dp(this, 12), Ui.dp(this, 2), Ui.dp(this, 12));
        srcRow.addView(Ui.label(this, getString(R.string.about_source_label),
                14.5f, ZhihuReviewCardView.zhihuTitle(this), false), Ui.lp(0, Ui.WRAP, 1f));
        srcRow.addView(Ui.oneLine(Ui.label(this, getString(R.string.about_source_value),
                12.5f, ZhihuReviewCardView.zhihuMuted(this), false)), Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(srcRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        return card;
    }

    private void styleSwitch(SwitchCompat sw) {
        int accent = Ui.primaryBtn(this);
        int muted = ZhihuReviewCardView.zhihuMuted(this);
        int[][] states = new int[][]{new int[]{android.R.attr.state_checked}, new int[]{}};
        sw.setThumbTintList(new ColorStateList(states, new int[]{Color.WHITE, Color.WHITE}));
        sw.setTrackTintList(new ColorStateList(states, new int[]{
                accent, ColorUtils.setAlphaComponent(muted, Ui.isDark(this) ? 95 : 70)
        }));
    }

    // ---------------------------------------- 4. Author, Licence & Affiliations

    private View buildCreditsAndAffiliationsCard() {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 13), Ui.dp(this, 14), Ui.dp(this, 14));

        card.addView(Ui.label(this, getString(R.string.about_section_credits),
                14.5f, ZhihuReviewCardView.zhihuTitle(this), true),
                Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        addCreditRow(card, false, getString(R.string.about_author_label),
                getString(R.string.about_author_value), AUTHOR_URL);
        addCreditRow(card, true, getString(R.string.about_license_label),
                getString(R.string.about_license_value), LICENSE_URL);
        addCreditRow(card, true, getString(R.string.about_website_label),
                getString(R.string.about_website_host), WEBSITE);

        card.addView(Ui.divider(this), Ui.margins(this, Ui.MATCH, Ui.dp(this, 1), 0, 6, 0, 10));

        TextView affilHeader = Ui.label(this, getString(R.string.about_affiliations),
                12f, ZhihuReviewCardView.zhihuMuted(this), true);
        card.addView(affilHeader, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // 4 Desktop-parity affiliation logo cards (same logos, aspect ratios, links as settings.js)
        card.addView(buildAffiliationTile(
                R.drawable.ic_affil_roboparty, 20, 1320f / 254f,
                getString(R.string.about_af_rp), "https://lab.roboparty.com/"),
                Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        card.addView(buildAffiliationTile(
                R.drawable.ic_affil_hit, 24, 2914f / 678f,
                getString(R.string.about_af_hit), "https://www.hit.edu.cn/"),
                Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        card.addView(buildAffiliationTile(
                R.drawable.ic_affil_sii, 24, 285.364f / 80f,
                getString(R.string.about_af_sii), "https://www.sii.edu.cn/"),
                Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        card.addView(buildAffiliationTile(
                R.drawable.ic_affil_sftr, 17, 262.1774f / 96.8297f,
                getString(R.string.about_af_sftr), ""),
                Ui.lp(Ui.MATCH, Ui.WRAP));

        card.addView(Ui.divider(this), Ui.margins(this, Ui.MATCH, Ui.dp(this, 1), 0, 12, 0, 10));

        TextView ackHeader = Ui.label(this, getString(R.string.about_acknowledgements),
                12f, ZhihuReviewCardView.zhihuMuted(this), true);
        card.addView(ackHeader, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView ackSummary = Ui.label(this, getString(R.string.about_acknowledgements_summary),
                12.5f, ZhihuReviewCardView.zhihuMuted(this), false);
        ackSummary.setLineSpacing(Ui.dp(this, 3), 1f);
        card.addView(ackSummary, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView ackLink = Ui.label(this, getString(R.string.about_acknowledgements_link),
                12.5f, Ui.primaryBtn(this), true);
        ackLink.setPadding(0, Ui.dp(this, 4), 0, Ui.dp(this, 2));
        Ui.clickable(ackLink, v -> openUrl(ACKNOWLEDGEMENTS_URL));
        card.addView(ackLink, Ui.lp(Ui.WRAP, Ui.WRAP));

        return card;
    }

    private void addCreditRow(LinearLayout card, boolean withDivider, String label, String value, String url) {
        if (withDivider) card.addView(Ui.divider(this));
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(this, 2), Ui.dp(this, 10), Ui.dp(this, 2), Ui.dp(this, 10));
        row.addView(Ui.label(this, label, 13.5f, ZhihuReviewCardView.zhihuMuted(this), false),
                Ui.lp(Ui.WRAP, Ui.WRAP));
        TextView valTv = Ui.oneLine(Ui.label(this, value, 13.5f, Ui.primaryBtn(this), true));
        valTv.setGravity(Gravity.END);
        valTv.setEllipsize(TextUtils.TruncateAt.END);
        row.addView(valTv, Ui.margins(this, 0, Ui.WRAP, 12, 0, 2, 0));
        ((LinearLayout.LayoutParams) valTv.getLayoutParams()).weight = 1f;
        row.addView(Ui.label(this, "  ›", 18f, Ui.faint(this), false));
        Ui.clickable(row, v -> openUrl(url));
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View buildAffiliationTile(int logoRes, int heightDp, float aspectRatio, String name, String url) {
        boolean dark = Ui.isDark(this);
        LinearLayout tile = Ui.row(this);
        tile.setGravity(Gravity.CENTER_VERTICAL);
        tile.setMinimumHeight(Ui.dp(this, 52));
        tile.setBackground(Ui.rounded(
                dark ? ColorUtils.setAlphaComponent(Color.WHITE, 9) : Color.parseColor("#F8FAFC"),
                ColorUtils.setAlphaComponent(Ui.border(this), dark ? 155 : 130),
                this, 10));
        tile.setPadding(Ui.dp(this, 14), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));

        ImageView logo = new ImageView(this);
        logo.setImageResource(logoRes);
        logo.setScaleType(ImageView.ScaleType.FIT_START);
        logo.setColorFilter(ZhihuReviewCardView.zhihuTitle(this), PorterDuff.Mode.SRC_IN);
        logo.setAlpha(dark ? 0.88f : 0.84f);
        logo.setContentDescription(name);
        int logoH = Ui.dp(this, heightDp);
        int logoW = Math.min(Ui.dp(this, 152), Math.round(logoH * aspectRatio));
        tile.addView(logo, Ui.lp(logoW, logoH));

        TextView nameTv = Ui.oneLine(Ui.label(this, name, 12f, ZhihuReviewCardView.zhihuMuted(this), false));
        nameTv.setGravity(Gravity.END);
        nameTv.setEllipsize(TextUtils.TruncateAt.END);
        tile.addView(nameTv, Ui.margins(this, 0, Ui.WRAP, 10, 0, 0, 0));
        ((LinearLayout.LayoutParams) nameTv.getLayoutParams()).weight = 1f;

        if (url != null && !url.isEmpty()) {
            tile.addView(Ui.label(this, " ›", 16f, Ui.faint(this), false));
            Ui.clickable(tile, v -> openUrl(url));
        }
        return tile;
    }

    // --------------------------------------------------- 5. Resources Card

    private View buildResourcesCard() {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 4), Ui.dp(this, 14), Ui.dp(this, 4));

        addLinkRow(card, false, getString(R.string.about_link_repository), "MasterYip/ARK-Studio", v -> openUrl(REPO_URL));
        addLinkRow(card, true, getString(R.string.about_link_releases), "", v -> openUrl(RELEASES_URL));
        addLinkRow(card, true, getString(R.string.about_link_docs), "", v -> openUrl(DOCS_URL));
        addLinkRow(card, true, getString(R.string.about_link_issues), "", v -> openUrl(ISSUES_URL));
        addLinkRow(card, true, getString(R.string.about_link_attribution), "ACKNOWLEDGEMENTS.md", v -> openUrl(ACKNOWLEDGEMENTS_URL));
        addLinkRow(card, true, getString(R.string.about_copy_diag), "", v -> copyDiagnostics());

        return card;
    }

    private void addLinkRow(LinearLayout card, boolean withDivider, String label, String value, View.OnClickListener click) {
        if (withDivider) card.addView(Ui.divider(this));
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(this, 2), Ui.dp(this, 12), Ui.dp(this, 2), Ui.dp(this, 12));
        row.addView(Ui.label(this, label, 14.5f, ZhihuReviewCardView.zhihuTitle(this), false),
                Ui.lp(0, Ui.WRAP, 1f));
        if (value != null && !value.isEmpty()) {
            row.addView(Ui.oneLine(Ui.label(this, value, 12.5f, ZhihuReviewCardView.zhihuMuted(this), false)),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        }
        row.addView(Ui.label(this, "  ›", 19f, Ui.faint(this), false));
        Ui.clickable(row, click);
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View buildFooter() {
        String text = getString(R.string.version_line, BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE)
                + " · AGPL-3.0";
        TextView footer = Ui.label(this, text, 11.5f, ZhihuReviewCardView.zhihuMuted(this), false);
        footer.setGravity(Gravity.CENTER);
        footer.setPadding(0, Ui.dp(this, 6), 0, Ui.dp(this, 4));
        return footer;
    }

    // --------------------------------------------------- Update Check & Install

    private void setBusy(boolean on) {
        busy = on;
        if (checkButton != null) checkButton.setEnabled(!on);
        if (primaryActionButton != null) primaryActionButton.setEnabled(!on);
    }

    private void setStatusDotColor(int color) {
        if (statusDot == null) return;
        GradientDrawable d = new GradientDrawable();
        d.setShape(GradientDrawable.OVAL);
        d.setColor(color);
        statusDot.setBackground(d);
    }

    private void refreshLastCheckLabel() {
        if (lastCheckView == null) return;
        long when = Updater.lastCheck(this);
        if (when > 0) {
            lastCheckView.setText(getString(R.string.update_last_check,
                    DateUtils.getRelativeTimeSpanString(when, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS)));
        } else {
            lastCheckView.setText(R.string.update_never_checked);
        }
    }

    private void refreshPermissionLabel() {
        if (permStatusView == null) return;
        boolean ok = Updater.mayInstall(this);
        permStatusView.setText(ok ? R.string.about_install_perm_granted : R.string.about_install_perm_needed);
        permStatusView.setTextColor(ok ? Ui.semOk(this) : Ui.semWarnSolid(this));
    }

    private void runCheck() {
        if (busy) return;
        installFailed = false;
        setBusy(true);
        setStatusDotColor(Ui.primaryBtn(this));
        statusTitleView.setText(R.string.update_checking);
        statusMetaView.setVisibility(View.GONE);
        highlightsBox.setVisibility(View.GONE);
        channelNoteView.setVisibility(View.GONE);
        progressBox.setVisibility(View.GONE);
        primaryActionButton.setVisibility(View.GONE);
        new Thread(() -> {
            Updater.Check check = Updater.check(this);
            runOnUiThread(() -> showCheck(check));
        }, "ark-update-check").start();
    }

    private void showCheck(Updater.Check check) {
        if (isFinishing() || isDestroyed()) return;
        setBusy(false);
        last = check;
        refreshLastCheckLabel();
        progressBox.setVisibility(View.GONE);
        highlightsBox.setVisibility(View.GONE);
        channelNoteView.setVisibility(View.GONE);
        primaryActionButton.setVisibility(View.GONE);

        if (check == null || check.entry == null) {
            setStatusDotColor(Ui.semWarnSolid(this));
            boolean hasErr = check != null && check.error != null && !check.error.isEmpty();
            statusTitleView.setText(hasErr ? R.string.update_offline : R.string.update_none_found);
            statusMetaView.setVisibility(View.GONE);
            return;
        }

        UpdateModel.Entry entry = check.entry;
        String from = getString("github".equals(entry.source) ? R.string.update_from_github : R.string.update_from_server);
        String meta = entry.size > 0 ? from + " · " + UpdatePromptPolicy.formatBytes(entry.size) : from;
        statusMetaView.setText(meta);
        statusMetaView.setVisibility(View.VISIBLE);

        boolean canSelfInstall = UpdatePromptPolicy.canSelfInstallInPlace(
                getPackageName(), entry, Updater.isPreviewBuild());

        if (check.decision == UpdateModel.NEWER) {
            setStatusDotColor(Ui.primaryBtn(this));
            statusTitleView.setText(getString(R.string.update_available, UpdateModel.label(entry)));
            renderHighlights(entry);
            primaryActionButton.setText(canSelfInstall
                    ? (installFailed ? R.string.update_retry : R.string.update_install)
                    : R.string.update_prompt_open_release);
            primaryActionButton.setVisibility(View.VISIBLE);
            if (!canSelfInstall && Updater.isPreviewBuild()) {
                channelNoteView.setText(R.string.update_preview_cross_channel_note);
                channelNoteView.setVisibility(View.VISIBLE);
            }
        } else if (check.decision == UpdateModel.CURRENT) {
            setStatusDotColor(Ui.semOk(this));
            statusTitleView.setText(R.string.update_latest);
            if (Updater.isPreviewBuild()) {
                channelNoteView.setText(R.string.update_preview_channel);
                channelNoteView.setVisibility(View.VISIBLE);
            }
        } else {
            setStatusDotColor(Ui.primaryBtn(this));
            statusTitleView.setText(getString(R.string.update_unknown, UpdateModel.label(entry)));
            renderHighlights(entry);
            primaryActionButton.setText(canSelfInstall
                    ? (installFailed ? R.string.update_retry : R.string.update_install)
                    : R.string.update_prompt_open_release);
            primaryActionButton.setVisibility(View.VISIBLE);
            if (!canSelfInstall && Updater.isPreviewBuild()) {
                channelNoteView.setText(R.string.update_preview_channel);
                channelNoteView.setVisibility(View.VISIBLE);
            }
        }

        if (pendingAutoInstall && check.decision == UpdateModel.NEWER && canSelfInstall) {
            pendingAutoInstall = false;
            startInstall();
        }
    }

    private void renderHighlights(UpdateModel.Entry entry) {
        highlightsBox.removeAllViews();
        List<String> items = UpdatePromptPolicy.extractReleaseHighlights(entry.releaseNotes, 5);
        if (items.isEmpty()) {
            highlightsBox.setVisibility(View.GONE);
            return;
        }
        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.addView(Ui.label(this, getString(R.string.update_prompt_highlights),
                12f, ZhihuReviewCardView.zhihuMuted(this), true), Ui.lp(0, Ui.WRAP, 1f));
        TextView link = Ui.oneLine(Ui.label(this, getString(R.string.about_open_release_notes) + " ›",
                12f, Ui.primaryBtn(this), true));
        Ui.clickable(link, v -> openUrl(UpdatePromptPolicy.resolveReleaseUrl(entry)));
        header.addView(link, Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        highlightsBox.addView(header, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        int accent = Ui.primaryBtn(this);
        int ink = ZhihuReviewCardView.zhihuTitle(this);
        for (int i = 0; i < items.size(); i++) {
            LinearLayout row = Ui.row(this);
            row.setGravity(Gravity.TOP);
            TextView bullet = Ui.label(this, "•", 12.5f, accent, true);
            bullet.setPadding(0, 0, Ui.dp(this, 6), 0);
            row.addView(bullet, Ui.lp(Ui.WRAP, Ui.WRAP));
            TextView line = Ui.label(this, items.get(i), 12.5f, ink, false);
            line.setLineSpacing(Ui.dp(this, 2), 1f);
            row.addView(line, Ui.lp(0, Ui.WRAP, 1f));
            highlightsBox.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, i == items.size() - 1 ? 0 : 4));
        }
        highlightsBox.setVisibility(View.VISIBLE);
    }

    private void onPrimaryUpdateAction() {
        if (busy || last == null || last.entry == null) return;
        boolean canSelfInstall = UpdatePromptPolicy.canSelfInstallInPlace(
                getPackageName(), last.entry, Updater.isPreviewBuild());
        if (!canSelfInstall) {
            openUrl(UpdatePromptPolicy.resolveReleaseUrl(last.entry));
            return;
        }
        startInstall();
    }

    private void startInstall() {
        if (busy || last == null || last.entry == null) return;
        if (!Updater.mayInstall(this)) {
            new ArkDialogs.Platform(this)
                    .setTitle(R.string.update_permission_title)
                    .setMessage(R.string.update_permission_body)
                    .setNegativeButton(android.R.string.cancel, null)
                    .setPositiveButton(R.string.update_permission_go, (d, w) -> {
                        resumeInstall = true;
                        startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:" + getPackageName())));
                    })
                    .show();
            return;
        }
        if (last.entry.sha256.isEmpty()) {
            showFailure(getString(R.string.update_failed, getString(R.string.update_no_checksum)), false);
            return;
        }
        installFailed = false;
        setBusy(true);
        setStatusDotColor(Ui.primaryBtn(this));
        statusTitleView.setText(R.string.update_downloading_indeterminate);
        progressBox.setVisibility(View.VISIBLE);
        setProgressRatio(0f);
        progressSizeView.setText("");
        progressSpeedView.setText("");

        Updater.Check check = last;
        new Thread(() -> {
            final long startMs = SystemClock.elapsedRealtime();
            final long[] lastUiMs = {0L};
            final long[] prevBytes = {0L};
            final long[] prevTime = {startMs};
            final double[] emaSpeed = {0.0};
            try {
                File apk = Updater.download(this, check, (done, total) -> {
                    long now = SystemClock.elapsedRealtime();
                    if (now - lastUiMs[0] < 120L && (total <= 0 || done < total)) return;
                    long dt = Math.max(1L, now - prevTime[0]);
                    double inst = ((done - prevBytes[0]) * 1000.0) / dt;
                    emaSpeed[0] = emaSpeed[0] <= 0 ? inst : (emaSpeed[0] * 0.65 + inst * 0.35);
                    prevBytes[0] = done;
                    prevTime[0] = now;
                    lastUiMs[0] = now;
                    long speed = Math.round(emaSpeed[0]);
                    runOnUiThread(() -> {
                        if (isFinishing() || isDestroyed()) return;
                        if (total > 0) {
                            float ratio = Math.max(0f, Math.min(1f, (float) done / (float) total));
                            setProgressRatio(ratio);
                            int pct = Math.min(100, (int) (done * 100L / total));
                            statusTitleView.setText(getString(R.string.update_downloading, pct));
                            progressSizeView.setText(UpdatePromptPolicy.formatBytes(done)
                                    + " / " + UpdatePromptPolicy.formatBytes(total));
                        } else {
                            statusTitleView.setText(R.string.update_downloading_indeterminate);
                            progressSizeView.setText(UpdatePromptPolicy.formatBytes(done));
                        }
                        progressSpeedView.setText(UpdatePromptPolicy.formatSpeed(speed));
                    });
                });
                runOnUiThread(() -> {
                    if (isFinishing() || isDestroyed()) return;
                    setProgressRatio(1f);
                    statusTitleView.setText(R.string.update_verifying);
                    progressSpeedView.setText("");
                });
                if (!UpdateModel.checksumMatches(check.entry.sha256, Updater.sha256(apk))) {
                    //noinspection ResultOfMethodCallIgnored
                    apk.delete();
                    showFailure(getString(R.string.update_bad_checksum), false);
                    return;
                }
                Updater.Archive archive = Updater.inspect(this, apk);
                int verdict = UpdateModel.checkArchive(getPackageName(), Updater.installedCode(),
                        Updater.installedSigners(this), archive.packageName, archive.versionCode, archive.signers);
                switch (verdict) {
                    case UpdateModel.OK:
                        runOnUiThread(() -> {
                            if (isFinishing() || isDestroyed()) return;
                            statusTitleView.setText(R.string.update_installing);
                        });
                        Updater.install(this, apk);
                        finishInstallStep();
                        return;
                    case UpdateModel.SIGNATURE_MISMATCH:
                        showFailure(getString(R.string.update_mismatch_body, archive.versionName), true);
                        return;
                    case UpdateModel.NOT_NEWER:
                        showFailure(getString(R.string.update_not_newer, archive.versionCode, Updater.installedCode()), false);
                        return;
                    case UpdateModel.WRONG_PACKAGE:
                        showFailure(getString(R.string.update_wrong_package, archive.packageName), false);
                        return;
                    default:
                        showFailure(getString(R.string.update_unreadable), false);
                }
            } catch (Exception failed) {
                showFailure(getString(R.string.update_failed, String.valueOf(failed.getMessage())), false);
            }
        }, "ark-update-install").start();
    }

    private void setProgressRatio(float ratio) {
        if (progressTrack == null || progressFill == null) return;
        int w = progressTrack.getWidth();
        if (w <= 0) {
            progressTrack.post(() -> setProgressRatio(ratio));
            return;
        }
        int fillW = Math.round(w * Math.max(0f, Math.min(1f, ratio)));
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) progressFill.getLayoutParams();
        if (lp.width != fillW) {
            lp.width = fillW;
            progressFill.setLayoutParams(lp);
        }
    }

    private void finishInstallStep() {
        runOnUiThread(() -> {
            if (isFinishing() || isDestroyed()) return;
            setBusy(false);
            progressBox.setVisibility(View.GONE);
        });
    }

    private void showFailure(String problem, boolean signature) {
        runOnUiThread(() -> {
            if (isFinishing() || isDestroyed()) return;
            installFailed = true;
            setBusy(false);
            progressBox.setVisibility(View.GONE);
            setStatusDotColor(Ui.semErrorSolid(this));
            statusTitleView.setText(problem);
            if (last != null && last.entry != null) {
                primaryActionButton.setText(R.string.update_retry);
                primaryActionButton.setVisibility(View.VISIBLE);
            }
            if (signature) {
                new ArkDialogs.Platform(this)
                        .setTitle(R.string.update_mismatch_title)
                        .setMessage(problem)
                        .setPositiveButton(android.R.string.ok, null)
                        .show();
            }
        });
    }

    // --------------------------------------------------- Helpers

    private LinearLayout surfaceCard() {
        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 14));
        return card;
    }

    private void openUrl(String url) {
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)));
        } catch (Exception e) {
            Toast.makeText(this, R.string.about_open_failed, Toast.LENGTH_SHORT).show();
        }
    }

    private void copyDiagnostics() {
        StringBuilder sb = new StringBuilder();
        sb.append("ARK Studio Android ").append(BuildConfig.VERSION_NAME)
                .append(" (Build ").append(BuildConfig.VERSION_CODE).append(")\n");
        sb.append("Channel: ").append(BuildConfig.BUILD_TYPE).append('\n');
        sb.append("Package: ").append(getPackageName()).append('\n');
        if (!BuildConfig.ARK_RELEASE.isEmpty()) {
            sb.append("ARK Release: ").append(BuildConfig.ARK_RELEASE).append('\n');
        }
        sb.append("Device: ").append(Build.MANUFACTURER).append(' ').append(Build.MODEL)
                .append(" (Android ").append(Build.VERSION.RELEASE)
                .append(" / API ").append(Build.VERSION.SDK_INT).append(')');
        ClipboardManager cm = (ClipboardManager) getSystemService(CLIPBOARD_SERVICE);
        if (cm != null) {
            cm.setPrimaryClip(ClipData.newPlainText("ARK Studio diagnostics", sb.toString()));
            Toast.makeText(this, R.string.about_diag_copied, Toast.LENGTH_SHORT).show();
        }
    }
}
