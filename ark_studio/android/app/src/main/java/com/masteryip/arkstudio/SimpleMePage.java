/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Color;
import android.net.Uri;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDelegate;
import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.ui.AdaptiveLayout;
import com.masteryip.arkstudio.ui.AdaptiveWidth;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.ShimmerSkeletonView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

/**
 * Simple Mode Tab 4 — "我的 (Me)": streamlined around a compact profile header,
 * 「历史 / 收藏夹」 shortcut bar, glanceable 「看板」 (live Project Monitor),
 * and grouped 「常用设置」 with inline mode/layout toggles (T-0273).
 */
final class SimpleMePage extends ShellActivity.Page implements View.OnClickListener {
    private JSONObject meProfile;
    private JSONObject boardJson;
    private JSONObject overviewJson;
    private JSONObject bootJson;
    private boolean overviewFetching;
    private long seenLocalReadVersion = -1L;
    private String lastRenderSignature = "";
    private String lastNeedsFingerprint = "";
    private HomeMonitorDeck activeMonitorDeck;

    SimpleMePage(ShellActivity activity) {
        super(activity);
        AdaptiveLayout.centerScrollContent(scroll, AdaptiveWidth.Column.GRID);
        hydrateProfileFromCache();
    }

    private void hydrateProfileFromCache() {
        JSONObject warmProfile = SimpleFeedCache.peekMeProfileFast(a.session);
        if (warmProfile != null) {
            meProfile = warmProfile;
            a.applyProfileAvatar(warmProfile);
        }
    }

    void refreshFromScopeOrLayout() {
        lastRenderSignature = "";
        if (loaded || boardJson != null || content.getChildCount() > 0) {
            paint();
        }
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.simple_nav_me);
    }

    @Override
    long periodMs() {
        return 20_000L;
    }

    @Override
    void show() {
        if (meProfile == null) {
            hydrateProfileFromCache();
        }
        long curVer = SimpleFeedCache.localReadVersion();
        SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(a.session);
        if (warm != null && (seenLocalReadVersion != curVer || warm.board != boardJson)) {
            seenLocalReadVersion = curVer;
            applySnapshot(warm);
        }
        if (loaded) {
            paintIfChanged();
        }
        super.show();
    }

    @Override
    void loading() {
        // Never flash a blank "加载中…" screen or block on disk I/O: paint immediately from RAM + shimmer board.
        hydrateProfileFromCache();
        SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(a.session);
        if (warm != null) {
            applySnapshot(warm);
        }
        paint();
    }

    @Override
    void invalidate() {
        super.invalidate();
        boardJson = null;
        overviewJson = null;
        bootJson = null;
        overviewFetching = false;
        lastRenderSignature = "";
        lastNeedsFingerprint = "";
        activeMonitorDeck = null;
        meProfile = SimpleFeedCache.peekMeProfileFast(a.session);
        if (meProfile != null) {
            a.applyProfileAvatar(meProfile);
        }
    }

    @Override
    void load(boolean user) {
        final ArkClient api = a.api;
        final AccountSession snapSession = a.session;
        hydrateProfileFromCache();
        if (!user) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(snapSession);
            if (warm != null) {
                applySnapshot(warm);
                paint();
                loaded = true;
            }
        }
        overviewFetching = true;
        final boolean silentTick = !user && loaded;
        fetch(() -> SimpleFeedCache.fetchParallel(api, snapSession, user, true, true),
                data -> {
                    overviewFetching = false;
                    int savedY = scroll.getScrollY();
                    applySnapshot(data);
                    if (silentTick && content.getChildCount() > 0) {
                        if (PulseWindowStore.isCurveInteractionRecent()) {
                            rendered();
                            return;
                        }
                        if (activeMonitorDeck != null && activeMonitorDeck.isAttachedToWindow()) {
                            HomePulseModel nextPulse = resolveProjectPulse();
                            if (nextPulse != null && lastNeedsFingerprint.equals(needsFingerprint(nextPulse))) {
                                activeMonitorDeck.updatePulseInPlace(nextPulse);
                                rendered();
                                return;
                            }
                        }
                    }
                    paint();
                    if (savedY > 0) {
                        scroll.post(() -> scroll.scrollTo(0, savedY));
                    }
                    rendered();
                }, error -> {
                    overviewFetching = false;
                    if (!silentTick) {
                        paint();
                        rendered();
                    }
                    if (error.isSignedOut()) a.signedOut();
                }, !silentTick);
    }

    private void applySnapshot(SimpleFeedCache.Snapshot data) {
        if (data == null) return;
        if (data.me != null) {
            JSONObject profile = data.me.optJSONObject("profile");
            if (profile != null) {
                meProfile = profile;
                a.applyProfileAvatar(profile);
            }
        }
        if (meProfile == null) {
            hydrateProfileFromCache();
        }
        if (data.board != null) boardJson = data.board;
        if (data.overview != null) overviewJson = data.overview;
        if (data.boot != null) bootJson = data.boot;
    }

    private String computeMeRenderSignature() {
        AccountSession s = a.session;
        StringBuilder sb = new StringBuilder(160);
        if (s != null) {
            sb.append(s.serverUrl).append('|').append(s.user).append('|')
                    .append(s.projectId).append('|').append(s.projectName).append('|')
                    .append(s.isReadOnly() ? 'R' : 'W').append('|');
        }
        sb.append(UiModeStore.isAllProjectsScope(a, s) ? 'A' : 'S').append('|')
                .append(UiModeStore.getFeedLayout(a, s)).append('|')
                .append(UiModeStore.getFeedScope(a, s)).append('|')
                .append(UiModeStore.getFontSize(a)).append('|')
                .append(UiModeStore.getContentSortMode(a).name()).append('|')
                .append(ThemeGuard.savedNightMode(a)).append('|')
                .append(Ui.isDark(a) ? 'D' : 'L').append('|')
                .append(Accounts.notificationsEnabled(a) ? 'N' : 'n').append('|')
                .append(com.masteryip.arkstudio.update.Updater.pendingVersionLabel(a)).append('|')
                .append(overviewFetching ? '1' : '0').append('|')
                .append(SimpleFeedCache.localReadVersion()).append('|')
                .append(System.identityHashCode(meProfile)).append('|')
                .append(System.identityHashCode(boardJson)).append('|')
                .append(System.identityHashCode(overviewJson)).append('|')
                .append(System.identityHashCode(bootJson));
        return sb.toString();
    }

    private void paintIfChanged() {
        String sig = computeMeRenderSignature();
        if (sig.equals(lastRenderSignature) && content.getChildCount() > 0) {
            return;
        }
        paint(sig);
    }

    private void paint() {
        paint(computeMeRenderSignature());
    }

    private void paint(String sig) {
        lastRenderSignature = sig;
        activeMonitorDeck = null;
        content.removeAllViews();
        scroll.setClipToPadding(false);
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        content.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        content.setPadding(Ui.dp(a, 12), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 32));

        // 1. Compact Profile Header Card
        LinearLayout[] panes = AdaptiveLayout.panes(content, AdaptiveLayout.widthDp(scroll), Ui.dp(a, 12));
        panes[0].addView(buildCompactProfileCard(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // 2. History & Bookmarks 2-column horizontal shortcut card
        panes[0].addView(buildHistoryAndBookmarksBar(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // 3. 「看板」 Card (live Project Monitor)
        panes[0].addView(buildSimpleBoardCard(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // 4. 「常用设置」 Card (grouped Zhihu/iOS-style rows with inline toggles)
        panes[1].addView(buildCommonSettingsCard(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        // 5. Compact Account Footer Row + centered version
        content.addView(buildAccountFooter());
    }

    // ------------------------------------------------- 1. Compact Profile Card

    private View buildCompactProfileCard() {
        AccountSession s = a.session;
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 12), Ui.dp(a, 14), Ui.dp(a, 12));

        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);

        UserAvatar avatar = new UserAvatar(a, MainActivity.displayUser(s), 40);
        if (meProfile != null) avatar.bind(MainActivity.displayUser(s), meProfile);
        LinearLayout info = Ui.column(a);
        TextView nameTv = Ui.oneLine(Ui.label(a, MainActivity.displayUser(s) + " ▾", 16.5f,
                ZhihuReviewCardView.zhihuTitle(a), true));
        nameTv.setEllipsize(TextUtils.TruncateAt.END);
        info.addView(nameTv, Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout metaLine = Ui.row(a);
        metaLine.setGravity(Gravity.CENTER_VERTICAL);
        String host = compactServerLabel(s.serverUrl);
        if (!host.isEmpty()) {
            TextView hostTv = Ui.oneLine(Ui.label(a, host, 11.5f,
                    ZhihuReviewCardView.zhihuMuted(a), false));
            hostTv.setEllipsize(TextUtils.TruncateAt.END);
            metaLine.addView(hostTv, Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0));
            ((LinearLayout.LayoutParams) hostTv.getLayoutParams()).weight = 1f;
        }
        TextView permPill = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(s.isReadOnly() ? R.string.perm_read_only : R.string.perm_full),
                10.5f, s.isReadOnly() ? Ui.warn(a) : Ui.ok(a)));
        permPill.setBackground(Ui.rounded(
                s.isReadOnly() ? Ui.warnSoft(a) : Ui.okSoft(a), 0, a, 999));
        permPill.setPadding(Ui.dp(a, 6), Ui.dp(a, 1.5f), Ui.dp(a, 6), Ui.dp(a, 1.5f));
        metaLine.addView(permPill, Ui.lp(Ui.WRAP, Ui.WRAP));
        info.addView(metaLine, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));

        LinearLayout profileTap = Ui.row(a);
        profileTap.setGravity(Gravity.CENTER_VERTICAL);
        profileTap.addView(avatar, Ui.margins(a, Ui.dp(a, 40), Ui.dp(a, 40), 0, 0, 11, 0));
        profileTap.addView(info, Ui.lp(0, Ui.WRAP, 1f));
        Ui.clickable(profileTap, v -> AccountSwitcher.show(a));
        row.addView(profileTap, Ui.lp(0, Ui.WRAP, 1f));

        boolean allProjects = UiModeStore.isAllProjectsScope(a, s);
        String projLabel = allProjects
                ? a.getString(R.string.picker_all_projects) + " ▾"
                : (s.projectName.isEmpty()
                        ? a.getString(R.string.simple_me_switch_project)
                        : "#" + s.projectName + " ▾");
        TextView projPill = Ui.oneLine(Ui.mediumLabel(a, projLabel, 12f,
                ZhihuReviewCardView.zhihuBlue(a)));
        projPill.setMaxWidth(Ui.dp(a, 132));
        projPill.setEllipsize(TextUtils.TruncateAt.END);
        projPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
        projPill.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));
        Ui.clickable(projPill, this);
        row.addView(projPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }

    private static String compactServerLabel(String url) {
        if (url == null || url.trim().isEmpty()) return "";
        try {
            Uri u = Uri.parse(url.trim());
            String authority = u.getAuthority();
            if (authority != null && !authority.isEmpty()) return authority;
        } catch (Exception ignored) {}
        return url.trim();
    }

    // --------------------------------------------------- 2. History, Bookmarks & Queue Bar

    private View buildHistoryAndBookmarksBar() {
        LinearLayout card = surfaceCard();
        int pad = Ui.dp(a, 9);
        card.setPadding(pad, pad, pad, pad);

        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBaselineAligned(false);

        int blue = ZhihuReviewCardView.zhihuBlue(a);
        View historyBtn = buildShortcutTile(
                R.drawable.ic_zhihu_history, blue, ZhihuReviewCardView.zhihuBlueSoft(a),
                a.getString(R.string.session_history_short),
                a.getString(R.string.simple_me_history_sub),
                Async.startClick(a, SimpleReviewHistoryActivity.intent(a)));
        LinearLayout.LayoutParams lp1 = Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0);
        lp1.weight = 1f;
        row.addView(historyBtn, lp1);

        int starColor = 0xFFF59E0B;
        int starBg = ColorUtils.setAlphaComponent(starColor, Ui.isDark(a) ? 46 : 28);
        View bookmarksBtn = buildShortcutTile(
                R.drawable.ic_zhihu_star_filled, starColor, starBg,
                a.getString(R.string.simple_me_bookmarks_title),
                a.getString(R.string.simple_me_bookmarks_sub),
                Async.startClick(a, SimpleBookmarksActivity.intent(a)));
        LinearLayout.LayoutParams lp2 = Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0);
        lp2.weight = 1f;
        row.addView(bookmarksBtn, lp2);

        int queueColor = 0xFF0D9488;
        int queueBg = ColorUtils.setAlphaComponent(queueColor, Ui.isDark(a) ? 46 : 28);
        View queueBtn = buildShortcutTile(
                R.drawable.ic_nav_gpu, queueColor, queueBg,
                a.getString(R.string.gpu_queue),
                a.getString(R.string.simple_me_queue_sub),
                Async.startClick(a, SimpleQueueActivity.intent(a)));
        row.addView(queueBtn, Ui.lp(0, Ui.WRAP, 1f));

        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }

    private View buildShortcutTile(
            int iconRes,
            int iconTint,
            int iconBgColor,
            String title,
            String subtitle,
            View.OnClickListener onClick) {
        LinearLayout tile = Ui.column(a);
        tile.setGravity(Gravity.CENTER_HORIZONTAL);
        tile.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 10));
        tile.setPadding(Ui.dp(a, 6), Ui.dp(a, 9), Ui.dp(a, 6), Ui.dp(a, 9));

        FrameLayout badge = new FrameLayout(a);
        badge.setBackground(Ui.rounded(iconBgColor, 0, a, 999));
        ImageView iv = new ImageView(a);
        iv.setImageResource(iconRes);
        iv.setColorFilter(iconTint);
        iv.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        iv.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        int iconSize = Ui.dp(a, 18);
        badge.addView(iv, new FrameLayout.LayoutParams(iconSize, iconSize, Gravity.CENTER));
        int badgeSize = Ui.dp(a, 34);
        tile.addView(badge, Ui.margins(a, badgeSize, badgeSize, 0, 0, 0, 6));

        TextView titleTv = Ui.oneLine(Ui.label(a, title, 13.5f,
                ZhihuReviewCardView.zhihuTitle(a), true));
        titleTv.setGravity(Gravity.CENTER);
        tile.addView(titleTv, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView subTv = Ui.oneLine(Ui.label(a, subtitle, 10.5f,
                ZhihuReviewCardView.zhihuMuted(a), false));
        subTv.setGravity(Gravity.CENTER);
        tile.addView(subTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));

        Ui.clickable(tile, onClick);
        return tile;
    }

    // --------------------------------------------------- 3. 「看板」 Card

    private View buildSimpleBoardCard() {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));

        // Top header row: 「看板」 + compact current-project pill
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.addView(Ui.label(a, a.getString(R.string.simple_me_simple_board), 15f,
                ZhihuReviewCardView.zhihuTitle(a), true), Ui.lp(0, Ui.WRAP, 1f));

        boolean allProjects = UiModeStore.isBoardAllProjects(a, a.session);
        String projLabel = allProjects
                ? a.getString(R.string.picker_all_projects) + " ▾"
                : (a.session.projectName.isEmpty()
                        ? a.getString(R.string.simple_me_switch_project)
                        : "#" + a.session.projectName + " ▾");
        TextView projPill = Ui.oneLine(Ui.mediumLabel(a, projLabel, 11.5f,
                ZhihuReviewCardView.zhihuBlue(a)));
        projPill.setMaxWidth(Ui.dp(a, 156));
        projPill.setEllipsize(TextUtils.TruncateAt.END);
        projPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
        projPill.setPadding(Ui.dp(a, 9), Ui.dp(a, 4), Ui.dp(a, 9), Ui.dp(a, 4));
        Ui.clickable(projPill, this);
        header.addView(projPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        card.addView(header, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        appendProjectMonitor(card);
        return card;
    }

    private HomePulseModel resolveProjectPulse() {
        String curProjId = a == null || a.session == null ? "" : a.session.projectId;
        if (UiModeStore.isBoardAllProjects(a, a.session)) {
            HomePulseModel agg = HomePulseModel.aggregateAll(boardJson, overviewJson, curProjId);
            if (agg != null) return agg;
        }
        HomePulseModel pulse = HomePulseModel.fromOverview(overviewJson);
        if (pulse != null) {
            return HomePulseModel.reconcileWithBoardProject(pulse, boardJson, curProjId);
        }
        // Fallback to /api/me/board's per-project runtime_pulse so the modern monitor deck renders at 0ms
        // and NEVER regresses to the legacy 6-tile HomePulse grid while /api/project/overview is loading.
        if (boardJson != null && !curProjId.isEmpty()) {
            org.json.JSONArray projects = boardJson.optJSONArray("projects");
            for (int i = 0; projects != null && i < projects.length(); i++) {
                JSONObject p = projects.optJSONObject(i);
                if (p == null) continue;
                if (curProjId.equals(p.optString("id", ""))) {
                    JSONObject projPulse = p.optJSONObject("pulse");
                    if (projPulse != null) {
                        HomePulseModel parsed = HomePulseModel.parse(projPulse);
                        if (parsed != null) {
                            return HomePulseModel.reconcileWithBoardProject(parsed, boardJson, curProjId);
                        }
                    }
                    break;
                }
            }
        }
        return null;
    }

    private void appendProjectMonitor(LinearLayout card) {
        HomePulseModel pulse = resolveProjectPulse();
        JSONObject stats = bootJson == null ? null : bootJson.optJSONObject("stats");
        if (pulse != null) {
            card.addView(new HomeCommandStrip(a, pulse, overviewJson, stats, true, kind -> {
                if ("session".equals(kind) || "reply".equals(kind) || "replies".equals(kind)) {
                    a.select(ShellActivity.SIMPLE_TAB_SESSIONS);
                } else {
                    a.openSimpleFeedChannel(kind);
                }
            }));
            lastNeedsFingerprint = needsFingerprint(pulse);
            activeMonitorDeck = new HomeMonitorDeck(a, pulse, true);
            card.addView(activeMonitorDeck);
        } else if (!loaded || overviewFetching) {
            card.addView(ShimmerSkeletonView.listRows(a, 3), Ui.lp(Ui.MATCH, Ui.WRAP));
        } else {
            TextView retry = Ui.label(a, a.getString(R.string.pulse_agents_empty) + " · " + a.getString(R.string.retry),
                    13f, ZhihuReviewCardView.zhihuBlue(a), false);
            retry.setGravity(Gravity.CENTER);
            retry.setPadding(0, Ui.dp(a, 14), 0, Ui.dp(a, 10));
            Ui.clickable(retry, v -> load(true));
            card.addView(retry, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    // --------------------------------------------------- 4. 「常用设置」 Card

    private View buildCommonSettingsCard() {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 12), Ui.dp(a, 14), Ui.dp(a, 6));

        card.addView(Ui.label(a, a.getString(R.string.simple_me_settings_heading), 15f,
                ZhihuReviewCardView.zhihuTitle(a), true),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));

        // Row 1: 使用模式 (inline 默认 / 高级 / Web 3-way segmented pills)
        addInlineSegmentedRow(card, false,
                a.getString(R.string.ui_mode_label),
                new String[]{
                        a.getString(R.string.ui_mode_default),
                        a.getString(R.string.ui_mode_advanced),
                        a.getString(R.string.ui_mode_web)
                },
                UiModeStore.EXPERIENCE_DEFAULT,
                idx -> {
                    if (idx != UiModeStore.EXPERIENCE_DEFAULT) {
                        UiModeStore.applyExperienceModeChange(a, idx);
                    }
                });

        // Row 2: 动态页布局 (inline 阅读流 / 瀑布流 toggle pills)
        boolean isWaterfall = UiModeStore.LAYOUT_WATERFALL.equals(
                UiModeStore.getFeedLayout(a, a.session));
        addInlineToggleRow(card, true,
                a.getString(R.string.ui_mode_feed_layout),
                a.getString(R.string.simple_me_layout_zhihu_short),
                a.getString(R.string.simple_me_layout_waterfall_short),
                !isWaterfall,
                () -> {
                    if (isWaterfall) {
                        UiModeStore.setFeedLayout(a, a.session, UiModeStore.LAYOUT_ZHIHU);
                        a.notifySimpleScopeOrLayoutChanged();
                    }
                },
                () -> {
                    if (!isWaterfall) {
                        UiModeStore.setFeedLayout(a, a.session, UiModeStore.LAYOUT_WATERFALL);
                        a.notifySimpleScopeOrLayoutChanged();
                    }
                });

        // Row 3: 外观与主题 (device-local Light/Dark/System picker — never jumps to WorkspaceSettingsActivity)
        addNavRow(card, a.getString(R.string.simple_me_appearance), currentThemeLabel(), this)
                .setTag("theme");

        // Row 3b: 字体大小 (device-local 紧凑 / 偏小 / 标准 / 偏大)
        addNavRow(card, a.getString(R.string.font_size_label),
                UiModeStore.fontSizeLabel(a, UiModeStore.getFontSize(a)), this)
                .setTag("font");

        // Row 3c: Token 曲线设置 (account-synced prefs.token_curve, T-1059)
        addNavRow(card, AutoApprovalUi.isZh(a) ? "Token 曲线" : "Token curve",
                PulseWindowStore.curvePrefsSummary(a), this).setTag("token_curve");

        // Row 4: 全部工作台设置 (ONLY row in Simple Mode that opens WorkspaceSettingsActivity)
        addNavRow(card,
                a.getString(R.string.simple_me_all_settings),
                "",
                Async.startClick(a, WorkspaceSettingsActivity.intent(a, "#/settings")));

        // Row 5: 消息通知
        boolean notifyOn = Accounts.notificationsEnabled(a) && Notifications.permitted(a);
        addNavRow(card,
                a.getString(R.string.notify_settings),
                a.getString(notifyOn ? R.string.notify_state_on : R.string.notify_state_off),
                Async.startClick(a, NotifySettingsActivity.intent(a)));

        // Row 6: 关于与更新 (shows highlighted New vX.Y.Z badge pill when an update is pending)
        String pendingUpdate = com.masteryip.arkstudio.update.Updater.pendingVersionLabel(a);
        Intent updateIntent = new Intent(a, com.masteryip.arkstudio.update.UpdateActivity.class);
        if (!pendingUpdate.isEmpty()) {
            addNavRowWithBadge(card,
                    a.getString(R.string.update_title),
                    a.getString(R.string.update_badge_new, pendingUpdate),
                    Async.startClick(a, updateIntent));
        } else {
            addNavRow(card,
                    a.getString(R.string.update_title),
                    a.getString(R.string.version_short, BuildConfig.VERSION_NAME),
                    Async.startClick(a, updateIntent));
        }

        return card;
    }

    private String currentThemeLabel() {
        int mode = ThemeGuard.savedNightMode(a);
        if (mode == AppCompatDelegate.MODE_NIGHT_NO) return a.getString(R.string.prefs_light);
        if (mode == AppCompatDelegate.MODE_NIGHT_YES) return a.getString(R.string.prefs_dark);
        return a.getString(R.string.language_follow_system);
    }

    private void addInlineSegmentedRow(
            LinearLayout card,
            boolean withDivider,
            String label,
            String[] options,
            int activeIndex,
            java.util.function.IntConsumer onSelect) {
        if (withDivider) card.addView(Ui.divider(a));
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));
        row.addView(Ui.label(a, label, 14.5f, ZhihuReviewCardView.zhihuTitle(a), false),
                Ui.lp(0, Ui.WRAP, 1f));
        LinearLayout box = Ui.row(a);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        int pad = Ui.dp(a, 2.5f);
        box.setPadding(pad, pad, pad, pad);
        for (int i = 0; i < options.length; i++) {
            final int idx = i;
            box.addView(inlineTogglePill(options[i], i == activeIndex, () -> onSelect.accept(idx)));
        }
        row.addView(box, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void addInlineToggleRow(
            LinearLayout card,
            boolean withDivider,
            String label,
            String leftOption,
            String rightOption,
            boolean leftActive,
            Runnable onLeft,
            Runnable onRight) {
        if (withDivider) card.addView(Ui.divider(a));
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));
        row.addView(Ui.label(a, label, 14.5f, ZhihuReviewCardView.zhihuTitle(a), false),
                Ui.lp(0, Ui.WRAP, 1f));
        row.addView(inlineToggleGroup(leftOption, rightOption, leftActive, onLeft, onRight),
                Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View inlineToggleGroup(
            String leftLabel,
            String rightLabel,
            boolean leftActive,
            Runnable onLeft,
            Runnable onRight) {
        LinearLayout box = Ui.row(a);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        int pad = Ui.dp(a, 2.5f);
        box.setPadding(pad, pad, pad, pad);
        box.addView(inlineTogglePill(leftLabel, leftActive, onLeft));
        box.addView(inlineTogglePill(rightLabel, !leftActive, onRight));
        return box;
    }

    private View inlineTogglePill(String text, boolean active, Runnable onTap) {
        TextView btn = Ui.oneLine(Ui.label(a, text, 12f,
                active ? Color.WHITE : ZhihuReviewCardView.zhihuMuted(a), active));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(a, 10), Ui.dp(a, 4.5f), Ui.dp(a, 10), Ui.dp(a, 4.5f));
        btn.setBackground(active
                ? Ui.rounded(Ui.primaryBtn(a), 0, a, 999)
                : null);
        Ui.clickable(btn, Async.click(onTap));
        return btn;
    }

    private View addNavRow(LinearLayout card, String label, String value, View.OnClickListener open) {
        card.addView(Ui.divider(a));
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 2), Ui.dp(a, 12), Ui.dp(a, 2), Ui.dp(a, 12));
        row.addView(Ui.label(a, label, 14.5f, ZhihuReviewCardView.zhihuTitle(a), false),
                Ui.lp(0, Ui.WRAP, 1f));
        if (value != null && !value.isEmpty()) {
            row.addView(Ui.oneLine(Ui.label(a, value, 13f,
                    ZhihuReviewCardView.zhihuMuted(a), false)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        }
        row.addView(Ui.label(a, "  ›", 19f, Ui.faint(a), false));
        Ui.clickable(row, open);
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        return row;
    }

    private void addNavRowWithBadge(LinearLayout card, String label, String badgeText, View.OnClickListener open) {
        card.addView(Ui.divider(a));
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 2), Ui.dp(a, 12), Ui.dp(a, 2), Ui.dp(a, 12));
        row.addView(Ui.label(a, label, 14.5f, ZhihuReviewCardView.zhihuTitle(a), false),
                Ui.lp(0, Ui.WRAP, 1f));
        int accent = Ui.primaryBtn(a);
        TextView pill = Ui.oneLine(Ui.label(a, badgeText, 11.5f, accent, true));
        pill.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(accent, Ui.isDark(a) ? 44 : 24),
                ColorUtils.setAlphaComponent(accent, Ui.isDark(a) ? 105 : 65),
                a, 999));
        pill.setPadding(Ui.dp(a, 8), Ui.dp(a, 2.5f), Ui.dp(a, 8), Ui.dp(a, 2.5f));
        row.addView(pill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        row.addView(Ui.label(a, "  ›", 19f, Ui.faint(a), false));
        Ui.clickable(row, open);
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    // --------------------------------------------------- 4. Compact Footer

    private View buildAccountFooter() {
        LinearLayout footer = Ui.column(a);

        Button switchAccount = Ui.button(a, a.getString(R.string.switch_account), false, false);
        switchAccount.setOnClickListener(v -> AccountSwitcher.show(a));
        footer.addView(switchAccount, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        LinearLayout btnRow = Ui.row(a);
        Button switchServer = Ui.button(a, a.getString(R.string.switch_server), false, false);
        switchServer.setOnClickListener(Async.startClick(a, 
                new Intent(a, MainActivity.class).setAction(MainActivity.ACTION_SETUP)));
        btnRow.addView(switchServer, Ui.margins(a, 0, Ui.WRAP, 0, 0, 8, 0));
        ((LinearLayout.LayoutParams) switchServer.getLayoutParams()).weight = 1f;

        Button signOut = Ui.button(a, a.getString(R.string.sign_out), false, true);
        signOut.setTag("sign_out");
        signOut.setOnClickListener(this);
        btnRow.addView(signOut, Ui.lp(0, Ui.WRAP, 1f));
        footer.addView(btnRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView version = Ui.label(a, a.getString(R.string.version_line,
                BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE),
                11.5f, ZhihuReviewCardView.zhihuMuted(a), false);
        version.setGravity(Gravity.CENTER);
        version.setPadding(0, Ui.dp(a, 12), 0, Ui.dp(a, 4));
        footer.addView(version, Ui.lp(Ui.MATCH, Ui.WRAP));
        return footer;
    }

    // ------------------------------------------------------- UI & Data Helpers

    private static String needsFingerprint(HomePulseModel pulse) {
        if (pulse == null || pulse.needs == null) return "";
        HomePulseModel.NeedsBreakdown n = pulse.needs;
        return n.approval + ":" + n.approvalUnread + "|"
                + n.acceptance + ":" + n.acceptanceUnread + "|"
                + n.decision + ":" + n.decisionUnread + "|"
                + n.repliesTotal + ":" + n.repliesUnread + "|"
                + n.assigned + ":" + n.assignedUnread + "|"
                + n.agent + ":" + n.agentUnread;
    }

    private LinearLayout surfaceCard() {
        LinearLayout card = Ui.column(a);
        card.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 12));
        return card;
    }

    @Override
    public void onClick(View v) {
        Object t = v.getTag();
        if ("sign_out".equals(t)) confirmSignOut();
        else if ("theme".equals(t)) AppSettingsActivity.showLocalThemePicker(a);
        else if ("font".equals(t)) UiModeStore.showFontSizePicker(a);
        else if ("token_curve".equals(t)) PulseWindowStore.showCurveSettingsDialog(a, this::paint);
        else a.openProjectSwitcher();
    }

    private void confirmSignOut() {
        new ArkDialogs.Platform(a)
                .setTitle(R.string.sign_out)
                .setMessage(a.getString(R.string.sign_out_confirm, a.session.serverUrl))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.sign_out, (d, w) -> signOut())
                .show();
    }

    private void signOut() {
        AccountSwitcher.revokeAndRemoveAccount(a, a.session);
    }
}
