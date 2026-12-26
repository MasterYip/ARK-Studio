/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import androidx.appcompat.app.AppCompatActivity;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.google.zxing.integration.android.IntentIntegrator;
import com.google.zxing.integration.android.IntentResult;
import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.data.ServerEntry;
import com.masteryip.arkstudio.data.ServerStore;
import com.masteryip.arkstudio.data.ServerUrl;
import com.masteryip.arkstudio.data.SessionStatus;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.platform.PrivacyConsent;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * Launcher: saved servers, QR/account sign-in paths, offline demo preview, and app settings.
 * Saved sessions reopen directly; QR codes claim once via {@code POST /api/mobile/pair/claim},
 * password login trades once for a device token, and tunnel flows use {@link TunnelFlows}.
 */
public class MainActivity extends AppCompatActivity {
    public static final String EXTRA_MESSAGE = "message";
    public static final String ACTION_SETUP = BuildConfig.APPLICATION_ID + ".SETUP";
    public static final String ACTION_SCAN_QR = BuildConfig.APPLICATION_ID + ".SCAN_QR";
    static final String ACTION_DEBUG_PAIR = BuildConfig.APPLICATION_ID + ".DEBUG_PAIR";
    static final String ACTION_RELINK = BuildConfig.APPLICATION_ID + ".RELINK";
    private static final String EXTRA_SERVER = "server";
    private static final long SPLASH_DURATION_MS = 750L;
    private static final long SPLASH_FADE_MS = 220L;

    private FrameLayout rootFrame;
    private LinearLayout list;
    private TextView serverCountPill;
    private boolean busy;
    private boolean refreshedOnOpen;
    private final Set<String> refreshing = new HashSet<>();
    private final Set<String> identityFetches = new HashSet<>();
    private LinearLayout relinkBox;
    private TunnelFlows tunnel;
    /** The next scan re-links this server (Scan QR in the re-link dialog). */
    private boolean relinkScan;
    private String relinkFrom;

    // Splash lifecycle & theme guard state
    private final Handler splashHandler = new Handler(Looper.getMainLooper());
    private NodeSeaBackdropView.SplashOverlay splashOverlay;
    private Runnable splashTimeout;
    private boolean splashDismissed;
    private int createdNightPref;
    private int createdNightMask;
    private boolean themeRecreating;

    /** The server list, shown even when a server is signed in (back from the site). */
    public static Intent serverList(Context c) {
        return new Intent(c, MainActivity.class).setAction(ACTION_SETUP)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
    }

    /** The server list with the re-link dialog open for {@code serverUrl}. */
    public static Intent relink(Context c, String serverUrl) {
        return new Intent(c, MainActivity.class).setAction(ACTION_RELINK).putExtra(EXTRA_SERVER, serverUrl)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        ThemeGuard.applySavedNightMode(this);
        super.onCreate(savedInstanceState);
        createdNightPref = ThemeGuard.savedNightMode(this);
        createdNightMask = ThemeGuard.currentNightMask(this);
        PrivacyConsent.gateLaunch(this, () -> continueOnCreate(savedInstanceState));
    }

    private void continueOnCreate(Bundle savedInstanceState) {
        com.masteryip.arkstudio.platform.AppAnalytics.maybeReportLaunch(this);
        Notifications.sync(this);
        Notifications.checkSoon(this);
        com.masteryip.arkstudio.update.UpdateWorker.sync(this);
        String message = getIntent().getStringExtra(EXTRA_MESSAGE);
        if (message != null) Toast.makeText(this, message, Toast.LENGTH_LONG).show();
        tunnel = new TunnelFlows(this, new TunnelFlows.Host() {
            @Override
            public void paired(String base, JSONObject response) {
                finishSignIn(base, response, AccountSession.SOURCE_QR);
            }

            @Override
            public void scanForRelink(String fromUrl) {
                relinkScan = true;
                relinkFrom = fromUrl;
                launchScanner();
            }

            @Override
            public void changed(String newUrl) {
                if (list != null) render();
                ServerEntry entry = Accounts.servers(MainActivity.this).get(newUrl);
                if (entry != null && Accounts.session(MainActivity.this, newUrl) != null) refresh(entry, false);
            }
        });
        boolean setup = ACTION_SETUP.equals(getIntent().getAction())
                || ACTION_SCAN_QR.equals(getIntent().getAction())
                || message != null
                || ACTION_DEBUG_PAIR.equals(getIntent().getAction())
                || ACTION_RELINK.equals(getIntent().getAction());
        AccountSession active = Accounts.active(this);
        boolean showSplash = savedInstanceState == null && !setup;

        if (showSplash && active != null) {
            warmUpSimpleCache(active);
            showSplashOnly();
            return;
        }
        if (!setup && savedInstanceState == null && active != null) {
            openPreferred();
            return;
        }
        build(showSplash);
        handleDebugPairing(getIntent());
        handleRelinkIntent(getIntent());
        handleScanQrIntent(getIntent());
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (themeRecreating || isFinishing()) return;
        int currentPref = ThemeGuard.savedNightMode(this);
        int expectedMask = ThemeGuard.expectedNightMask(currentPref, ThemeGuard.systemNightMask(this));
        if (ThemeGuard.shouldRecreate(createdNightPref, currentPref, createdNightMask, expectedMask)) {
            themeRecreating = true;
            ThemeGuard.applySavedNightMode(this);
            recreate();
            overridePendingTransition(0, 0);
            return;
        }
        if (list != null) render();
    }

    @Override
    protected void onDestroy() {
        cancelSplashImmediate();
        super.onDestroy();
    }

    // -------------------------------------------------------------- splash

    private void applySystemBarColors(int color) {
        getWindow().setStatusBarColor(color);
        getWindow().setNavigationBarColor(color);
        WindowInsetsControllerCompat bars =
                WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (bars != null) {
            boolean lightBars = !Ui.isDark(this);
            bars.setAppearanceLightStatusBars(lightBars);
            bars.setAppearanceLightNavigationBars(lightBars);
        }
    }

    private void warmUpSimpleCache(AccountSession active) {
        if (active == null) return;
        Context app = getApplicationContext();
        Thread t = new Thread(() -> {
            try {
                SimpleFeedCache.init(app);
                SimpleFeedCache.peek(active);
                SimpleFeedCache.peekMeProfile(active);
            } catch (Exception ignored) {
            }
        }, "ark-splash-warmup");
        t.setDaemon(true);
        t.start();
    }

    private void showSplashOnly() {
        applySystemBarColors(Ui.isDark(this) ? 0xFF0B101B : 0xFFF0F5FC);
        splashDismissed = false;
        splashOverlay = NodeSeaBackdropView.createSplashOverlay(this);
        MainOp skipSplash = new MainOp(this, 0, true, null, null, null);
        splashOverlay.root.setOnClickListener(skipSplash);
        setContentView(splashOverlay.root);
        splashTimeout = skipSplash;
        splashHandler.postDelayed(splashTimeout, SPLASH_DURATION_MS);
    }

    private void finishSplash(boolean openActive) {
        if (splashDismissed || isFinishing() || isDestroyed()) return;
        splashDismissed = true;
        if (splashTimeout != null) {
            splashHandler.removeCallbacks(splashTimeout);
            splashTimeout = null;
        }
        if (openActive) {
            if (splashOverlay != null) splashOverlay.backdrop.stopAnimation();
            openPreferred();
            overridePendingTransition(android.R.anim.fade_in, android.R.anim.fade_out);
            return;
        }
        applySystemBarColors(ZhihuReviewCardView.zhihuChrome(this));
        NodeSeaBackdropView.SplashOverlay overlay = splashOverlay;
        splashOverlay = null;
        if (overlay == null) return;
        overlay.root.setOnClickListener(null);
        overlay.root.animate()
                .alpha(0f)
                .setDuration(SPLASH_FADE_MS)
                .withEndAction(() -> {
                    overlay.backdrop.stopAnimation();
                    if (rootFrame != null) rootFrame.removeView(overlay.root);
                })
                .start();
    }

    private void cancelSplashImmediate() {
        splashDismissed = true;
        if (splashTimeout != null) {
            splashHandler.removeCallbacks(splashTimeout);
            splashTimeout = null;
        }
        if (splashOverlay != null) {
            splashOverlay.root.animate().cancel();
            splashOverlay.backdrop.stopAnimation();
            if (rootFrame != null) rootFrame.removeView(splashOverlay.root);
            splashOverlay = null;
        }
    }

    // ------------------------------------------------------------- switcher

    private void build() {
        build(false);
    }

    private void build(boolean withSplash) {
        applySystemBarColors(withSplash
                ? (Ui.isDark(this) ? 0xFF0B101B : 0xFFF0F5FC)
                : ZhihuReviewCardView.zhihuChrome(this));

        rootFrame = new FrameLayout(this);
        LinearLayout page = Ui.column(this);
        page.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));

        // 1. Fixed Top Header Bar (ARK prism + title/subtitle + compact gray gear icon button)
        LinearLayout header = Ui.row(this);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        header.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 14), Ui.dp(this, 14));

        ImageView logo = new ImageView(this);
        logo.setImageResource(R.drawable.ic_ark_prism);
        logo.setScaleType(ImageView.ScaleType.FIT_CENTER);
        logo.setContentDescription(getString(R.string.app_name));
        header.addView(logo, Ui.lp(Ui.dp(this, 34), Ui.dp(this, 34)));

        LinearLayout names = Ui.column(this);
        names.setPadding(Ui.dp(this, 10), 0, 0, 0);
        names.addView(Ui.oneLine(Ui.label(this, getString(R.string.app_name), 19f,
                ZhihuReviewCardView.zhihuTitle(this), true)));
        TextView sub = Ui.label(this, getString(R.string.servers_subtitle), 12f,
                ZhihuReviewCardView.zhihuMuted(this), false);
        sub.setMaxLines(2);
        names.addView(sub, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        header.addView(names, Ui.lp(0, Ui.WRAP, 1f));

        FrameLayout settingsBtn = new FrameLayout(this);
        settingsBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        settingsBtn.setContentDescription(getString(R.string.app_settings));
        settingsBtn.setTooltipText(getString(R.string.app_settings));
        ImageView gear = new ImageView(this);
        gear.setImageResource(R.drawable.ic_web_settings);
        gear.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
        gear.setScaleType(ImageView.ScaleType.FIT_CENTER);
        settingsBtn.addView(gear, new FrameLayout.LayoutParams(
                Ui.dp(this, 19), Ui.dp(this, 19), Gravity.CENTER));
        Ui.clickable(settingsBtn, Async.startClick(this, AppSettingsActivity.intent(this)));
        header.addView(settingsBtn, Ui.margins(this, Ui.dp(this, 38), Ui.dp(this, 38), 10, 0, 0, 0));

        page.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));
        page.addView(Ui.divider(this));

        // 2. Middle Flexible Server List Region (scrollbar ONLY appears here when server list overflows)
        LinearLayout midSection = Ui.column(this);
        LinearLayout sectionHeader = Ui.row(this);
        sectionHeader.setGravity(Gravity.CENTER_VERTICAL);
        sectionHeader.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 8));
        sectionHeader.addView(Ui.label(this, getString(R.string.change_server), 14.5f,
                ZhihuReviewCardView.zhihuTitle(this), true), Ui.lp(0, Ui.WRAP, 1f));
        serverCountPill = Ui.oneLine(Ui.mediumLabel(this, "0", 11.5f,
                ZhihuReviewCardView.zhihuMuted(this)));
        serverCountPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        serverCountPill.setPadding(Ui.dp(this, 9), Ui.dp(this, 2.5f), Ui.dp(this, 9), Ui.dp(this, 2.5f));
        sectionHeader.addView(serverCountPill, Ui.lp(Ui.WRAP, Ui.WRAP));
        midSection.addView(sectionHeader, Ui.lp(Ui.MATCH, Ui.WRAP));

        ScrollView serverScroll = new ScrollView(this);
        serverScroll.setClipToPadding(false);
        serverScroll.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        list = Ui.column(this);
        list.setPadding(Ui.dp(this, 14), Ui.dp(this, 2), Ui.dp(this, 14), Ui.dp(this, 12));
        serverScroll.addView(list, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        midSection.addView(serverScroll, Ui.lp(Ui.MATCH, 0, 1f));

        page.addView(midSection, Ui.lp(Ui.MATCH, 0, 1f));

        // 3. Fixed Bottom Action Dock
        page.addView(Ui.divider(this));
        LinearLayout dock = Ui.column(this);
        dock.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(this));
        dock.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 14));

        TextView scan = pillButton(getString(R.string.sign_in_scan),
                Ui.primaryBtn(this), Color.WHITE, 14.5f, true, 44);
        Ui.clickable(scan, new MainOp(this, 1, false, null, null, null));
        dock.addView(scan, Ui.lp(Ui.MATCH, Ui.dp(this, 44)));

        TextView account = pillButton(getString(R.string.sign_in_account),
                ZhihuReviewCardView.zhihuBlueSoft(this), ZhihuReviewCardView.zhihuBlue(this),
                14f, false, 42);
        Ui.clickable(account, new MainOp(this, 2, false, null, null, null));
        dock.addView(account, Ui.margins(this, Ui.MATCH, Ui.dp(this, 42), 0, 8, 0, 0));

        relinkBox = Ui.column(this);
        dock.addView(relinkBox, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView tip = Ui.label(this, getString(R.string.pairing_tip), 11.5f,
                ZhihuReviewCardView.zhihuMuted(this), false);
        tip.setGravity(Gravity.CENTER);
        dock.addView(tip, Ui.margins(this, Ui.MATCH, Ui.WRAP, 4, 8, 4, 0));

        page.addView(dock, Ui.lp(Ui.MATCH, Ui.WRAP));

        rootFrame.addView(page, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        if (withSplash) {
            splashDismissed = false;
            splashOverlay = NodeSeaBackdropView.createSplashOverlay(this);
            MainOp skipSplash = new MainOp(this, 0, false, null, null, null);
            splashOverlay.root.setOnClickListener(skipSplash);
            rootFrame.addView(splashOverlay.root, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            splashTimeout = skipSplash;
            splashHandler.postDelayed(splashTimeout, SPLASH_DURATION_MS);
        }

        setContentView(rootFrame);
        render();
        if (!refreshedOnOpen) {
            refreshedOnOpen = true;
            for (ServerEntry entry : Accounts.servers(this).entries()) {
                if (Accounts.session(this, entry.getUrl()) != null) refresh(entry, false);
            }
        }
    }

    private TextView pillButton(String label, int fill, int textColor, float textSp,
                                boolean bold, int heightDp) {
        TextView btn = Ui.oneLine(bold
                ? Ui.label(this, label, textSp, textColor, true)
                : Ui.mediumLabel(this, label, textSp, textColor));
        btn.setGravity(Gravity.CENTER);
        btn.setMinHeight(Ui.dp(this, heightDp));
        btn.setPadding(Ui.dp(this, 14), 0, Ui.dp(this, 14), 0);
        btn.setBackground(Ui.rounded(fill, 0, this, 999));
        return btn;
    }

    private void render() {
        list.removeAllViews();
        ServerStore store = Accounts.servers(this);
        List<ServerEntry> entries = new ArrayList<>(store.entries());
        if (serverCountPill != null) {
            serverCountPill.setText(String.valueOf(entries.size()));
            serverCountPill.setVisibility(entries.isEmpty() ? View.GONE : View.VISIBLE);
        }
        renderRelinkButton(entries);
        entries.sort((a, b) -> Long.compare(b.getLastUsedAt(), a.getLastUsedAt()));
        if (entries.isEmpty()) {
            LinearLayout empty = Ui.column(this);
            empty.setBackground(Ui.rounded(
                    ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 14));
            empty.setPadding(Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18));
            empty.addView(Ui.label(this, getString(R.string.no_servers_title), 15.5f,
                    ZhihuReviewCardView.zhihuTitle(this), true));
            TextView body = Ui.label(this, getString(R.string.no_servers_body), 13f,
                    ZhihuReviewCardView.zhihuMuted(this), false);
            empty.addView(body, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
            TextView demoBtn = pillButton(getString(R.string.offline_demo_entry),
                    ZhihuReviewCardView.zhihuBlueSoft(this), ZhihuReviewCardView.zhihuBlue(this),
                    13.5f, false, 40);
            Ui.clickable(demoBtn, Async.startClick(this, new Intent(this, OfflineDemoActivity.class)));
            empty.addView(demoBtn, Ui.margins(this, Ui.MATCH, Ui.dp(this, 40), 0, 14, 0, 0));
            list.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            return;
        }
        for (ServerEntry entry : entries) list.addView(card(store, entry));
    }

    /** Re-link (scan or short code) once a tunnel server is saved. */
    private void renderRelinkButton(List<ServerEntry> entries) {
        if (relinkBox == null) return;
        relinkBox.removeAllViews();
        for (ServerEntry entry : entries) {
            if (!entry.isTunnel()) continue;
            TextView relink = pillButton(getString(R.string.relink),
                    ZhihuReviewCardView.zhihuPillBg(this), ZhihuReviewCardView.zhihuTitle(this),
                    13.5f, false, 40);
            Ui.clickable(relink, new MainOp(this, 3, false, null, null, null));
            relinkBox.addView(relink, Ui.margins(this, Ui.MATCH, Ui.dp(this, 40), 0, 8, 0, 0));
            return;
        }
    }

    private View card(ServerStore store, ServerEntry entry) {
        AccountSession session = Accounts.session(this, entry.getUrl());
        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 14));
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 13), Ui.dp(this, 14), Ui.dp(this, 13));
        card.setLayoutParams(Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // Top row: status dot + server name + ic_web_more button
        LinearLayout top = Ui.row(this);
        top.setGravity(Gravity.CENTER_VERTICAL);

        View dot = new View(this);
        GradientDrawable dotBg = new GradientDrawable();
        dotBg.setShape(GradientDrawable.OVAL);
        dotBg.setColor(entry.getLastError() != null ? Ui.danger(this)
                : session != null ? Ui.ok(this) : Ui.faint(this));
        dot.setBackground(dotBg);
        top.addView(dot, Ui.margins(this, Ui.dp(this, 8), Ui.dp(this, 8), 0, 0, 8, 0));

        String name = entry.getName().isEmpty() ? ServerUrl.defaultName(entry.getUrl()) : entry.getName();
        top.addView(Ui.oneLine(Ui.label(this, name, 16f, ZhihuReviewCardView.zhihuTitle(this), true)),
                Ui.lp(0, Ui.WRAP, 1f));

        ImageView more = new ImageView(this);
        more.setImageResource(R.drawable.ic_web_more);
        more.setColorFilter(ZhihuReviewCardView.zhihuMuted(this));
        more.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int morePad = Ui.dp(this, 6);
        more.setPadding(morePad, morePad, morePad, morePad);
        more.setBackground(Ui.rounded(Color.TRANSPARENT, 0, this, 999));
        more.setContentDescription(getString(R.string.server_options));
        more.setTooltipText(getString(R.string.server_options));
        Ui.clickable(more, new MainOp(this, 4, false, entry, session, null));
        top.addView(more, Ui.margins(this, Ui.dp(this, 32), Ui.dp(this, 32), 6, 0, 0, 0));
        card.addView(top, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Second row: server URL
        TextView urlView = Ui.oneLine(Ui.label(this, entry.getUrl(), 12.5f,
                ZhihuReviewCardView.zhihuMuted(this), false));
        card.addView(urlView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));

        // Status chips row (horizontally scrollable without scrollbar so 4+ chips never clip)
        LinearLayout chips = Ui.row(this);
        if (store.isSelected(entry) && session != null) {
            chips.addView(Ui.chip(this, getString(R.string.server_active),
                    ZhihuReviewCardView.zhihuBlue(this), ZhihuReviewCardView.zhihuBlueSoft(this)));
        }
        if (session != null) {
            chips.addView(Ui.chip(this, getString(session.isReadOnly() ? R.string.perm_read_only : R.string.perm_full),
                    session.isReadOnly() ? Ui.warn(this) : Ui.ok(this),
                    session.isReadOnly() ? Ui.warnSoft(this) : Ui.okSoft(this)));
        }
        if (PairingLink.isInsecurePublic(entry.getUrl())) {
            chips.addView(Ui.chip(this, getString(R.string.chip_unencrypted), Ui.danger(this), Ui.dangerSoft(this)));
        }
        if (entry.isTunnel()) {
            chips.addView(Ui.chip(this, getString(R.string.chip_tunnel),
                    ZhihuReviewCardView.zhihuBlue(this), ZhihuReviewCardView.zhihuBlueSoft(this)));
        }
        if (entry.getLastError() != null) {
            chips.addView(Ui.chip(this, getString(R.string.server_unreachable), Ui.danger(this), Ui.dangerSoft(this)));
        }
        java.util.List<AccountSession> serverAccounts = Accounts.accountsForServer(this, entry.getUrl());
        if (serverAccounts.size() > 1) {
            TextView acctChip = Ui.chip(this, getString(R.string.account_switcher_count, serverAccounts.size()) + " ▾",
                    ZhihuReviewCardView.zhihuBlue(this), ZhihuReviewCardView.zhihuBlueSoft(this));
            Ui.clickable(acctChip, v -> pickServerAccount(entry, serverAccounts));
            chips.addView(acctChip);
        }
        if (chips.getChildCount() > 0) {
            HorizontalScrollView chipScroll = new HorizontalScrollView(this);
            chipScroll.setHorizontalScrollBarEnabled(false);
            chipScroll.addView(chips);
            card.addView(chipScroll, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));
        }

        // Account line
        TextView who = Ui.label(this, session == null ? getString(R.string.not_signed_in)
                : session.projectName.isEmpty() ? getString(R.string.signed_in_user, displayUser(session))
                : getString(R.string.signed_in_as, displayUser(session), session.projectName,
                getString(AccountSession.SOURCE_PASSWORD.equals(session.source)
                        ? R.string.via_password : R.string.via_qr)),
                12.5f, ZhihuReviewCardView.zhihuBody(this), false);
        card.addView(who, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));

        if (entry.getLastError() != null) {
            TextView error = Ui.oneLine(Ui.label(this, entry.getLastError(), 12f, Ui.danger(this), false));
            card.addView(error, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
            if (entry.isTunnel()) {
                TextView prompt = Ui.label(this, getString(R.string.relink_prompt) + "  ›", 13.5f,
                        ZhihuReviewCardView.zhihuBlue(this), true);
                prompt.setPadding(0, Ui.dp(this, 6), 0, Ui.dp(this, 2));
                Ui.clickable(prompt, new MainOp(this, 3, false, null, null, entry.getUrl()));
                card.addView(prompt);
                TextView note = Ui.label(this, getString(R.string.relink_network_note), 11.5f,
                        ZhihuReviewCardView.zhihuMuted(this), false);
                card.addView(note);
            }
        }

        // Action row: primary Zhihu Blue pill + secondary soft pill
        LinearLayout buttons = Ui.row(this);
        TextView open = pillButton(getString(session != null ? R.string.open : R.string.sign_in),
                Ui.primaryBtn(this), Color.WHITE, 13.5f, true, 38);
        Ui.clickable(open, new MainOp(this, 5, false, entry, session, null));
        buttons.addView(open, Ui.lp(0, Ui.dp(this, 38), 1f));
        if (session != null) {
            boolean busyHere = refreshing.contains(entry.getUrl());
            TextView refresh = pillButton(getString(busyHere ? R.string.refreshing : R.string.refresh),
                    ZhihuReviewCardView.zhihuPillBg(this),
                    busyHere ? ZhihuReviewCardView.zhihuMuted(this) : ZhihuReviewCardView.zhihuTitle(this),
                    13.5f, false, 38);
            refresh.setEnabled(!busyHere);
            if (!busyHere) {
                Ui.clickable(refresh, new MainOp(this, 6, true, entry, null, null));
            }
            LinearLayout.LayoutParams lp = Ui.lp(0, Ui.dp(this, 38), 1f);
            lp.leftMargin = Ui.dp(this, 8);
            buttons.addView(refresh, lp);
        }
        card.addView(buttons, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 11, 0, 0));
        Ui.clickable(card, new MainOp(this, 5, false, entry, session, null));
        return card;
    }

    /** Opens a server with its saved session (cookies included), or asks to sign in. */
    private void openEntry(ServerEntry entry, AccountSession session) {
        if (session != null) {
            Accounts.select(this, entry.getUrl());
            openPreferred();
        } else {
            showSignIn(entry.getUrl(), null);
        }
    }

    private void pickServerAccount(ServerEntry entry, java.util.List<AccountSession> accounts) {
        if (accounts == null || accounts.isEmpty()) return;
        AccountSession current = Accounts.session(this, entry.getUrl());
        ActionSheet.Builder sheet = ActionSheet.with(this)
                .title(getString(R.string.switch_account))
                .subtitle(ServerUrl.displayHost(entry.getUrl()));
        for (int i = 0; i < accounts.size(); i++) {
            final AccountSession acc = accounts.get(i);
            boolean activeHere = AccountSwitcher.sameAccount(current, acc);
            String label = displayUser(acc) + (acc.projectName.isEmpty() ? "" : (" · #" + acc.projectName));
            ActionSheet.Item item = ActionSheet.Item.of("acc_" + i, label, R.drawable.ic_web_user, 1, () -> {
                try {
                    Accounts.switchAccount(this, acc.serverUrl, acc.user);
                    BadgeStore.get().invalidate();
                    SimpleFeedCache.invalidate();
                    Notifications.sync(this);
                    openPreferred();
                } catch (Exception failed) {
                    Toast.makeText(this, getString(R.string.secure_store_failed, failed.getMessage()),
                            Toast.LENGTH_LONG).show();
                }
            });
            if (activeHere) item = item.withBadge("✓");
            sheet.add(item);
        }
        sheet.add(ActionSheet.Item.of("add_pwd", getString(R.string.account_switcher_add_password),
                R.drawable.ic_web_plus, 2, new MainOp(this, 2, false, null, null, entry.getUrl())));
        sheet.show();
    }

    /**
     * Asks the server who this phone is signed in as ({@code GET /api/mobile/session})
     * and updates the card: account, project, reachability. A token the server
     * revoked is dropped (it no longer signs anything in); the server stays.
     */
    private void refresh(ServerEntry entry, boolean user) {
        AccountSession session = Accounts.session(this, entry.getUrl());
        if (session == null || !refreshing.add(entry.getUrl())) return;
        if (list != null) render();
        Async.run(this, () -> Accounts.client(session).withTimeouts(6000, 10000).get("/api/mobile/session"),
                status -> {
                    refreshing.remove(entry.getUrl());
                    ServerStore store = Accounts.servers(this);
                    store.clearError(entry.getUrl());
                    Accounts.save(this, store);
                    if (!SessionStatus.signedIn(status)) {
                        Accounts.forget(this, entry.getUrl());
                        Toast.makeText(this, R.string.signed_out_revoked, Toast.LENGTH_LONG).show();
                    } else {
                        Accounts.update(this, SessionStatus.apply(session, status));
                        if (user) Toast.makeText(this, R.string.server_refreshed, Toast.LENGTH_SHORT).show();
                        ServerEntry saved = store.get(entry.getUrl());
                        if (saved != null && !saved.hasIdentity()) fetchIdentityLater(saved.getUrl());
                    }
                    if (list != null) render();
                },
                error -> {
                    refreshing.remove(entry.getUrl());
                    if (error.isSignedOut()) {
                        Accounts.forget(this, entry.getUrl());
                        Toast.makeText(this, R.string.signed_out_revoked, Toast.LENGTH_LONG).show();
                    } else {
                        ServerStore store = Accounts.servers(this);
                        store.markError(entry.getUrl(), error.isUnreachable() ? getString(R.string.state_offline)
                                : error.getMessage());
                        Accounts.save(this, store);
                    }
                    if (list != null) render();
                });
    }

    /** Stores the server identity when it is missing (servers paired before it existed). */
    private void fetchIdentityLater(String url) {
        if (!identityFetches.add(url)) return;
        Context app = getApplicationContext();
        Async.run(this, () -> TunnelFlows.fetchIdentity(app, url), stored -> {
            if (Boolean.TRUE.equals(stored) && list != null) render();
        }, null);
    }

    static String displayUser(AccountSession session) {
        return session.user.isEmpty() ? "—" : session.user;
    }

        private static final class MainOp implements Runnable, View.OnClickListener {
        private final MainActivity a; private final int op; private final boolean flag; private final ServerEntry entry; private final AccountSession session; private final String url;
        MainOp(MainActivity a, int op, boolean flag, ServerEntry e, AccountSession s, String u) { this.a = a; this.op = op; this.flag = flag; entry = e; session = s; url = u; }
        @Override public void run() { switch (op) {
            case 0: a.finishSplash(flag); break; case 1: a.launchScanner(); break; case 2: a.showSignIn(url, null); break;
            case 3: a.tunnel.showRelink(url, null, null); break; case 4: a.options(entry, session); break; case 5: a.openEntry(entry, session); break;
            case 6: a.refresh(entry, flag); break; case 7: a.signOut(session); break; case 8: a.confirmDelete(entry, session); break; } }
        @Override public void onClick(View v) { run(); } }
    private void options(ServerEntry entry, AccountSession session) {
        String title = entry.getName().isEmpty() ? ServerUrl.displayHost(entry.getUrl()) : entry.getName();
        ActionSheet.Builder sheet = ActionSheet.with(this)
                .title(title)
                .subtitle(entry.getUrl());
        if (session != null) {
            sheet.add(ActionSheet.Item.of("open", getString(R.string.open), R.drawable.ic_web_external, 0, new MainOp(this, 5, false, entry, session, null)));
            sheet.add(ActionSheet.Item.of("refresh", getString(R.string.refresh), R.drawable.ic_web_refresh, 0, new MainOp(this, 6, true, entry, null, null)));
        } else {
            sheet.add(ActionSheet.Item.of("sign_in", getString(R.string.sign_in_account), R.drawable.ic_web_user, 0, new MainOp(this, 2, false, null, null, entry.getUrl())));
        }
        if (entry.isTunnel()) {
            sheet.add(ActionSheet.Item.of("relink", getString(R.string.relink), R.drawable.ic_web_route, 0, new MainOp(this, 3, false, null, null, entry.getUrl())));
        }
        if (session != null) {
            sheet.add(ActionSheet.Item.of("sign_out", getString(R.string.sign_out), R.drawable.ic_web_back, 1, new MainOp(this, 7, false, null, session, null)));
        }
        sheet.add(ActionSheet.Item.danger("delete", getString(R.string.delete), R.drawable.ic_web_trash, 1, new MainOp(this, 8, false, entry, session, null)));
        sheet.show();
    }

    private void confirmDelete(ServerEntry entry, AccountSession session) {
        new ArkDialogs.Platform(this)
                .setTitle(R.string.delete_server_title)
                .setMessage(getString(R.string.delete_server_message, entry.getUrl()))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.delete, (d, w) -> {
                    if (session != null) revokeQuietly(session);
                    Accounts.forget(this, entry.getUrl());
                    ServerStore store = Accounts.servers(this);
                    store.remove(entry.getUrl());
                    Accounts.save(this, store);
                    render();
                })
                .show();
    }

    /** Sign-out revokes the device token on the server ({@code DELETE /api/mobile/session}). */
    private void signOut(AccountSession session) {
        Async.run(this, () -> Accounts.client(session).withTimeouts(5000, 8000).delete("/api/mobile/session"),
                ok -> {
                    Accounts.forget(this, session.serverUrl);
                    Toast.makeText(this, R.string.signed_out, Toast.LENGTH_SHORT).show();
                    render();
                },
                error -> {
                    Accounts.forget(this, session.serverUrl);
                    Toast.makeText(this, error.isUnreachable() ? R.string.signed_out_offline : R.string.signed_out,
                            Toast.LENGTH_LONG).show();
                    render();
                });
    }

    private void revokeQuietly(AccountSession session) {
        Async.run(this, () -> Accounts.client(session).withTimeouts(5000, 8000).delete("/api/mobile/session"),
                null, null);
    }

    // ------------------------------------------------------------- sign-in

    private void showSignIn(String serverUrl, String error) {
        LinearLayout form = Ui.column(this);
        form.setPadding(Ui.dp(this, 20), Ui.dp(this, 8), Ui.dp(this, 20), 0);
        form.addView(Ui.small(this, getString(R.string.server_url_label)));
        EditText url = Ui.input(this, getString(R.string.url_hint), InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_VARIATION_URI);
        if (serverUrl != null) url.setText(serverUrl);
        form.addView(url);
        form.addView(Ui.small(this, getString(R.string.username)));
        EditText user = Ui.input(this, getString(R.string.username), InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        AccountSession known = serverUrl == null ? null : Accounts.session(this, serverUrl);
        if (known != null) user.setText(known.user);
        form.addView(user);
        form.addView(Ui.small(this, getString(R.string.password)));
        EditText password = Ui.input(this, getString(R.string.password), InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        password.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_YES);
        form.addView(password);
        CheckBox readOnly = new CheckBox(this);
        readOnly.setText(R.string.read_only_device);
        readOnly.setTextColor(Ui.text(this));
        form.addView(readOnly);
        TextView note = Ui.small(this, error != null ? error : getString(R.string.password_never_stored));
        if (error != null) note.setTextColor(Ui.danger(this));
        note.setPadding(0, Ui.dp(this, 6), 0, Ui.dp(this, 6));
        form.addView(note);
        ScrollView holder = new ScrollView(this);
        holder.addView(form);

        AlertDialog dialog = new ArkDialogs.Platform(this)
                .setTitle(R.string.sign_in_account)
                .setView(holder)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.sign_in, null)
                .create();
        dialog.setOnShowListener(d -> dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
            String base = ServerUrl.withoutFragment(ServerUrl.normalize(url.getText().toString()));
            if (base == null) {
                url.setError(getString(R.string.invalid_url));
                return;
            }
            if (user.getText().toString().trim().isEmpty()) {
                user.setError(getString(R.string.required));
                return;
            }
            String secret = password.getText().toString();
            password.setText("");
            dialog.dismiss();
            String finalBase = ArkClient.normalizeBase(base);
            Runnable go = () -> passwordLogin(finalBase, user.getText().toString().trim(), secret,
                    readOnly.isChecked());
            if (PairingLink.isInsecurePublic(finalBase)) confirmCleartext(finalBase, go);
            else go.run();
        }));
        dialog.show();
    }

    private void confirmCleartext(String base, Runnable go) {
        new ArkDialogs.Platform(this)
                .setTitle(R.string.cleartext_title)
                .setMessage(getString(R.string.cleartext_message, ServerUrl.displayHost(base)))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.cleartext_continue, (d, w) -> go.run())
                .show();
    }

    private void passwordLogin(String base, String username, String password, boolean readOnly) {
        if (busy) return;
        busy = true;
        Toast.makeText(this, R.string.signing_in, Toast.LENGTH_SHORT).show();
        Async.run(this, () -> ArkClient.login(base, username, password, readOnly, Accounts.deviceName()),
                response -> {
                    busy = false;
                    finishSignIn(base, response, AccountSession.SOURCE_PASSWORD);
                },
                error -> {
                    busy = false;
                    showSignIn(base, signInError(error));
                });
    }

    private String signInError(ApiException error) {
        if (error.isUnreachable()) return getString(R.string.sign_in_unreachable);
        switch (error.getCode()) {
            case "AUTH_INVALID": return getString(R.string.sign_in_invalid);
            case "AUTH_RATE_LIMITED": return getString(R.string.sign_in_rate_limited,
                    Math.max(1, error.getRetryAfter()));
            case "AUTH_NOT_CONFIGURED": return getString(R.string.sign_in_no_accounts);
            case "PAIRING_USED": return getString(R.string.pair_used);
            case "PAIRING_EXPIRED": case "PAIRING_INVALID": return getString(R.string.pair_expired);
            case "HTTP_404": return getString(R.string.sign_in_old_server);
            default: return error.getMessage();
        }
    }

    private void finishSignIn(String base, JSONObject response, String source) {
        AccountSession session = AccountSession.fromLogin(base, response, source, System.currentTimeMillis());
        if (!session.isValid()) {
            Toast.makeText(this, R.string.sign_in_bad_response, Toast.LENGTH_LONG).show();
            return;
        }
        try {
            Accounts.signIn(this, session, "");
        } catch (Exception failed) {
            Toast.makeText(this, getString(R.string.secure_store_failed, failed.getMessage()),
                    Toast.LENGTH_LONG).show();
            return;
        }
        Toast.makeText(this, getString(R.string.signed_in_toast, displayUser(session),
                getString(session.isReadOnly() ? R.string.perm_read_only : R.string.perm_full)),
                Toast.LENGTH_SHORT).show();
        Notifications.sync(this);
        // The server identity (id + public key) lets a later re-link check a
        // new tunnel address. Servers without it open all the same.
        busy = true;
        Context app = getApplicationContext();
        Async.run(this, () -> TunnelFlows.fetchIdentity(app, session.serverUrl), stored -> {
            busy = false;
            openPreferred();
        }, error -> {
            busy = false;
            openPreferred();
        });
    }

    private void openShell() {
        startActivity(ShellActivity.intent(this, ShellActivity.TAB_HOME));
        finish();
    }

    private void openPreferred() {
        if (Accounts.MODE_NATIVE.equals(Accounts.appMode(this))) {
            openShell();
            return;
        }
        startActivity(WebActivity.intent(this, com.masteryip.arkstudio.model.WebRoutes.HOME));
        finish();
    }

    // ------------------------------------------------------------------ QR

    private void launchScanner() {
        IntentIntegrator integrator = new IntentIntegrator(this);
        integrator.setCaptureActivity(PortraitCaptureActivity.class);
        integrator.setDesiredBarcodeFormats(IntentIntegrator.QR_CODE);
        integrator.setPrompt(getString(R.string.scan_prompt));
        integrator.setBeepEnabled(false);
        integrator.setOrientationLocked(true);
        integrator.initiateScan();
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        IntentResult scan = IntentIntegrator.parseActivityResult(requestCode, resultCode, data);
        if (scan == null) return;
        boolean forRelink = relinkScan;
        String from = relinkFrom;
        relinkScan = false;
        relinkFrom = null;
        if (scan.getContents() == null) return;
        if (forRelink) {
            PairingLink link = PairingLink.parseRelinkInput(scan.getContents());
            if (link == null) {
                Toast.makeText(this, R.string.scan_invalid, Toast.LENGTH_LONG).show();
                return;
            }
            tunnel.relink(link, from, null);
            return;
        }
        handleScan(scan.getContents());
    }

    /** Also used by instrumentation/manual testing with a pasted pairing URL. */
    void handleScan(String contents) {
        PairingLink link = PairingLink.parse(contents);
        if (link == null) {
            Toast.makeText(this, R.string.scan_invalid, Toast.LENGTH_LONG).show();
            return;
        }
        if (link.isRelink()) {
            // A re-link QR: the new address of a server this phone paired with.
            tunnel.relink(link, null, null);
            return;
        }
        if (!link.hasCode()) {
            // A plain server URL: continue with the account form.
            showSignIn(link.getBaseUrl(), null);
            return;
        }
        if (busy) return;
        busy = true;
        Toast.makeText(this, R.string.pairing, Toast.LENGTH_SHORT).show();
        String code = link.getCode();
        Async.run(this, () -> ArkClient.claim(link.getBaseUrl(), code, Accounts.deviceName()),
                response -> {
                    busy = false;
                    if (ArkClient.isPending(response)) {
                        // Through a Cloudflare Tunnel: the computer confirms first.
                        tunnel.awaitConfirmation(link.getBaseUrl(), code, response);
                        return;
                    }
                    finishSignIn(link.getBaseUrl(), response, AccountSession.SOURCE_QR);
                },
                error -> {
                    busy = false;
                    new ArkDialogs.Platform(this)
                            .setTitle(R.string.pair_failed)
                            .setMessage(signInError(error))
                            .setPositiveButton(android.R.string.ok, null)
                            .show();
                });
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        cancelSplashImmediate();
        if (list == null) build(false);
        handleDebugPairing(intent);
        handleRelinkIntent(intent);
        handleScanQrIntent(intent);
    }

    /** Launcher icon long-press shortcut "Scan QR" opens the portrait scanner immediately. */
    private void handleScanQrIntent(Intent intent) {
        if (intent == null || !ACTION_SCAN_QR.equals(intent.getAction())) return;
        intent.setAction(ACTION_SETUP);
        launchScanner();
    }

    /** From an unreachable tunnel server in web or native mode: open the re-link dialog. */
    private void handleRelinkIntent(Intent intent) {
        if (intent == null || !ACTION_RELINK.equals(intent.getAction())) return;
        String server = intent.getStringExtra(EXTRA_SERVER);
        intent.setAction(ACTION_SETUP);
        tunnel.showRelink(server, null, null);
    }

    /**
     * Debug builds only: {@code am start -a com.masteryip.arkstudio.DEBUG_PAIR --es url <pairing URL>}
     * feeds a pairing URL through the same path as the camera (emulators have no
     * camera pointed at a screen). Release builds ignore it so other apps cannot
     * push a pairing into the launcher.
     */
    private void handleDebugPairing(Intent intent) {
        if (!BuildConfig.DEBUG || intent == null || !ACTION_DEBUG_PAIR.equals(intent.getAction())) return;
        String url = intent.getStringExtra("url");
        if (url != null) handleScan(url);
    }
}
