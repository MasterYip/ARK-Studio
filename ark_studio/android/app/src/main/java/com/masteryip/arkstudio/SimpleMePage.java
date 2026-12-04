package com.masteryip.arkstudio;

import android.content.Intent;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.List;

/**
 * Simple Mode Tab 5 — "我的 (Me)": profile & metrics strip, embedded 「我的看板」
 * ({@link GlobalBoardView} & {@link HomeMonitorDeck}) via a clean segmented switch
 * ({@code 我的概览 | 总看板 | 工程监控}), project switcher, Simple/Full mode toggle,
 * settings, and server switcher (T-0273).
 */
final class SimpleMePage extends ShellActivity.Page {
    private static final int SEG_OVERVIEW = 0;
    private static final int SEG_GLOBAL_BOARD = 1;
    private static final int SEG_PROJECT_MONITOR = 2;

    private int activeSegment = SEG_OVERVIEW;
    private JSONObject meProfile;
    private JSONObject boardJson;
    private JSONObject overviewJson;
    private JSONObject bootJson;
    private String boardKindFilter = "";
    private boolean boardUnreadOnly = false;

    SimpleMePage(ShellActivity activity) {
        super(activity);
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.simple_nav_me);
    }

    @Override
    void invalidate() {
        super.invalidate();
        boardJson = null;
        overviewJson = null;
        bootJson = null;
    }

    private static final class MeBundle {
        JSONObject me;
        JSONObject board;
        JSONObject overview;
        JSONObject boot;
    }

    @Override
    void load(boolean user) {
        final ArkClient api = a.api;
        fetch(() -> {
            MeBundle out = new MeBundle();
            try { out.me = api.get("/api/me"); } catch (ApiException e) { if (e.isSignedOut()) throw e; }
            try { out.board = api.get(user ? "/api/me/board?fresh=1" : "/api/me/board"); } catch (ApiException e) { if (e.isSignedOut()) throw e; }
            try { out.overview = api.get("/api/project/overview?graph_limit=32"); } catch (ApiException e) { if (e.isSignedOut()) throw e; }
            try { out.boot = api.get("/api/bootstrap"); } catch (ApiException e) { if (e.isSignedOut()) throw e; }
            return out;
        }, data -> {
            meProfile = data.me == null ? null : data.me.optJSONObject("profile");
            boardJson = data.board;
            overviewJson = data.overview;
            bootJson = data.boot;
            paint();
            rendered();
        }, error -> {
            // Even offline, render the account & mode switcher cleanly
            paint();
            rendered();
            if (error.isSignedOut()) a.signedOut();
        });
    }

    private void paint() {
        content.removeAllViews();
        content.setPadding(Ui.dp(a, 12), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 24));

        // 1. User profile + quick metrics card
        content.addView(buildProfileAndMetricsCard());

        // 2. Segmented switch: 我的概览 | 总看板 | 工程监控
        content.addView(buildSegmentBar(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 8));

        // 3. Segment body
        if (activeSegment == SEG_GLOBAL_BOARD) {
            renderEmbeddedGlobalBoard();
        } else if (activeSegment == SEG_PROJECT_MONITOR) {
            renderEmbeddedProjectMonitor();
        } else {
            renderOverviewSection();
        }
    }

    private View buildProfileAndMetricsCard() {
        AccountSession s = a.session;
        LinearLayout card = Ui.card(a);
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 12), Ui.dp(a, 14), Ui.dp(a, 12));

        LinearLayout top = Ui.row(a);
        UserAvatar avatar = new UserAvatar(a, MainActivity.displayUser(s), 44);
        if (meProfile != null) avatar.bind(MainActivity.displayUser(s), meProfile);
        top.addView(avatar, Ui.margins(a, Ui.dp(a, 44), Ui.dp(a, 44), 0, 0, 12, 0));

        LinearLayout info = Ui.column(a);
        info.addView(Ui.oneLine(Ui.label(a, MainActivity.displayUser(s), 17.5f, Ui.text(a), true)));
        info.addView(Ui.oneLine(Ui.small(a, s.serverUrl)));
        LinearLayout chips = Ui.row(a);
        chips.setPadding(0, Ui.dp(a, 5), 0, 0);
        chips.addView(Ui.chip(a, a.getString(s.isReadOnly() ? R.string.perm_read_only : R.string.perm_full),
                s.isReadOnly() ? Ui.warn(a) : Ui.ok(a), s.isReadOnly() ? Ui.warnSoft(a) : Ui.okSoft(a)));
        if (!s.projectName.isEmpty()) {
            chips.addView(Ui.chip(a, s.projectName, Ui.accent(a), Ui.accentSoft(a)));
        }
        info.addView(chips);
        top.addView(info, Ui.lp(0, Ui.WRAP, 1));
        card.addView(top);

        // Quick metrics strip: 待我处理 / 运行中 Agent / 工程数
        int pendingCount = computePendingCount();
        int runningAgents = computeRunningAgents();
        int projectCount = computeProjectCount();

        LinearLayout metrics = Ui.row(a);
        metrics.setPadding(0, Ui.dp(a, 12), 0, 0);
        metrics.addView(metricTile(
                String.valueOf(pendingCount),
                a.getString(R.string.simple_me_metric_pending),
                pendingCount > 0 ? Ui.warn(a) : Ui.text(a),
                () -> { activeSegment = SEG_GLOBAL_BOARD; paint(); }),
                Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0));
        ((LinearLayout.LayoutParams) metrics.getChildAt(0).getLayoutParams()).weight = 1f;

        metrics.addView(metricTile(
                String.valueOf(runningAgents),
                a.getString(R.string.simple_me_metric_agents),
                runningAgents > 0 ? Ui.ok(a) : Ui.text(a),
                () -> { activeSegment = SEG_PROJECT_MONITOR; paint(); }),
                Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0));
        ((LinearLayout.LayoutParams) metrics.getChildAt(1).getLayoutParams()).weight = 1f;

        metrics.addView(metricTile(
                String.valueOf(projectCount),
                a.getString(R.string.simple_me_metric_projects),
                Ui.accent(a),
                a::openProjectSwitcher),
                Ui.lp(0, Ui.WRAP, 1f));
        card.addView(metrics);
        return card;
    }

    private View metricTile(String value, String label, int valueColor, Runnable onTap) {
        LinearLayout tile = Ui.column(a);
        tile.setGravity(Gravity.CENTER);
        tile.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 10));
        tile.setPadding(Ui.dp(a, 8), Ui.dp(a, 9), Ui.dp(a, 8), Ui.dp(a, 9));
        tile.addView(Ui.label(a, value, 18f, valueColor, true));
        TextView lbl = Ui.oneLine(Ui.label(a, label, 11f, Ui.muted(a), false));
        lbl.setPadding(0, Ui.dp(a, 2), 0, 0);
        tile.addView(lbl);
        Ui.clickable(tile, v -> onTap.run());
        return tile;
    }

    private View buildSegmentBar() {
        LinearLayout bar = Ui.row(a);
        bar.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 10));
        bar.setPadding(Ui.dp(a, 4), Ui.dp(a, 4), Ui.dp(a, 4), Ui.dp(a, 4));
        bar.addView(segmentBtn(SEG_OVERVIEW, R.string.simple_me_tab_overview), Ui.lp(0, Ui.WRAP, 1f));
        bar.addView(segmentBtn(SEG_GLOBAL_BOARD, R.string.simple_me_tab_global_board),
                Ui.margins(a, 0, Ui.WRAP, 4, 0, 4, 0));
        ((LinearLayout.LayoutParams) bar.getChildAt(1).getLayoutParams()).weight = 1f;
        bar.addView(segmentBtn(SEG_PROJECT_MONITOR, R.string.simple_me_tab_project_monitor), Ui.lp(0, Ui.WRAP, 1f));
        return bar;
    }

    private View segmentBtn(int seg, int labelRes) {
        boolean active = activeSegment == seg;
        TextView btn = Ui.oneLine(Ui.mediumLabel(a, a.getString(labelRes), 12.5f,
                active ? Ui.color(a, R.color.ark_on_accent) : Ui.muted(a)));
        btn.setGravity(Gravity.CENTER);
        btn.setMinHeight(Ui.dp(a, 36));
        btn.setPadding(Ui.dp(a, 8), Ui.dp(a, 7), Ui.dp(a, 8), Ui.dp(a, 7));
        btn.setBackground(active ? Ui.rounded(Ui.accent(a), 0, a, 7) : null);
        Ui.clickable(btn, v -> {
            if (activeSegment != seg) {
                activeSegment = seg;
                paint();
            }
        });
        return btn;
    }

    // --------------------------------------------------- Segment 0: Overview

    private void renderOverviewSection() {
        // My Boards entry card (embedded right inside 「我的」!)
        LinearLayout boardCard = Ui.card(a);
        boardCard.addView(Ui.label(a, a.getString(R.string.simple_me_board_heading), 15f, Ui.text(a), true));
        boardCard.addView(Ui.small(a, a.getString(R.string.simple_me_board_desc)),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 10));
        LinearLayout boardBtns = Ui.row(a);
        Button globalBtn = Ui.button(a, a.getString(R.string.simple_me_open_global_board), true, false);
        globalBtn.setOnClickListener(v -> {
            activeSegment = SEG_GLOBAL_BOARD;
            paint();
        });
        boardBtns.addView(globalBtn, Ui.margins(a, 0, Ui.WRAP, 0, 0, 8, 0));
        ((LinearLayout.LayoutParams) globalBtn.getLayoutParams()).weight = 1f;

        Button monitorBtn = Ui.button(a, a.getString(R.string.simple_me_open_monitor), false, false);
        monitorBtn.setOnClickListener(v -> {
            activeSegment = SEG_PROJECT_MONITOR;
            paint();
        });
        boardBtns.addView(monitorBtn, Ui.lp(0, Ui.WRAP, 1f));
        boardCard.addView(boardBtns);
        content.addView(boardCard);

        // Mode switcher card: 简单版 / 完整版
        LinearLayout modeCard = Ui.card(a);
        modeCard.addView(Ui.label(a, a.getString(R.string.ui_mode_label), 15f, Ui.text(a), true));
        modeCard.addView(Ui.small(a, a.getString(R.string.ui_mode_simple_desc)),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 10));
        LinearLayout modeRow = Ui.row(a);
        Button simpleBtn = Ui.segment(a, a.getString(R.string.ui_mode_simple), true);
        simpleBtn.setOnClickListener(v -> {});
        Button fullBtn = Ui.segment(a, a.getString(R.string.ui_mode_full), false);
        fullBtn.setOnClickListener(v -> UiModeStore.applyModeChange(a, false));
        modeRow.addView(simpleBtn, Ui.margins(a, 0, Ui.WRAP, 0, 0, 8, 0));
        ((LinearLayout.LayoutParams) simpleBtn.getLayoutParams()).weight = 1f;
        modeRow.addView(fullBtn, Ui.lp(0, Ui.WRAP, 1f));
        modeCard.addView(modeRow);
        content.addView(modeCard);

        // Project & Settings list
        LinearLayout settingsCard = Ui.card(a);
        addRow(settingsCard, a.getString(R.string.simple_me_switch_project), a.session.projectName,
                v -> a.openProjectSwitcher());
        addRow(settingsCard, a.getString(R.string.web_settings), "",
                v -> a.startActivity(WorkspaceSettingsActivity.intent(a, "#/settings")));
        boolean notifyOn = Accounts.notificationsEnabled(a) && Notifications.permitted(a);
        addRow(settingsCard, a.getString(R.string.notify_settings),
                a.getString(notifyOn ? R.string.notify_state_on : R.string.notify_state_off),
                v -> a.startActivity(NotifySettingsActivity.intent(a)));
        addRow(settingsCard, a.getString(R.string.update_title),
                a.getString(R.string.version_short, BuildConfig.VERSION_NAME),
                v -> a.startActivity(new Intent(a, com.masteryip.arkstudio.update.UpdateActivity.class)));
        content.addView(settingsCard);

        // Account actions
        LinearLayout buttons = Ui.column(a);
        buttons.setPadding(0, Ui.dp(a, 6), 0, 0);
        Button switchServer = Ui.button(a, a.getString(R.string.switch_server), false, false);
        switchServer.setOnClickListener(v -> a.startActivity(
                new Intent(a, MainActivity.class).setAction(MainActivity.ACTION_SETUP)));
        buttons.addView(switchServer, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));

        Button signOut = Ui.button(a, a.getString(R.string.sign_out), false, true);
        signOut.setOnClickListener(v -> confirmSignOut());
        buttons.addView(signOut, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        content.addView(buttons);

        TextView version = Ui.small(a, a.getString(R.string.version_line,
                BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE));
        version.setPadding(Ui.dp(a, 4), Ui.dp(a, 12), 0, 0);
        content.addView(version);
    }

    // ------------------------------------------- Segment 1: Embedded Global Board

    private void renderEmbeddedGlobalBoard() {
        if (boardJson == null) {
            LinearLayout empty = Ui.card(a);
            empty.addView(Ui.small(a, a.getString(R.string.loading)));
            content.addView(empty);
            return;
        }
        LinearLayout boardHost = Ui.column(a);
        content.addView(boardHost, Ui.lp(Ui.MATCH, Ui.WRAP));
        new GlobalBoardView(a, boardHost, boardJson, boardKindFilter, boardUnreadOnly,
                new GlobalBoardView.Callbacks() {
                    @Override
                    public void onOpenItem(JSONObject project, JSONObject item, String kind) {
                        openGlobalBoardItem(project, item, kind);
                    }

                    @Override
                    public void onEnterProject(JSONObject project) {
                        HomePage.switchProject(a, project, a::sessionChanged);
                    }

                    @Override
                    public void onFilterChanged(String kind, boolean unreadOnly) {
                        boardKindFilter = kind;
                        boardUnreadOnly = unreadOnly;
                    }
                });
    }

    private void openGlobalBoardItem(JSONObject project, JSONObject item, String kind) {
        SimpleFeedModel.FeedItem feedItem = SimpleFeedModel.fromBoardItem(project, item, kind);
        if (feedItem != null) {
            SimpleFeedPage.openFeedItem(a, feedItem);
        }
    }

    // ----------------------------------------- Segment 2: Embedded Project Monitor

    private void renderEmbeddedProjectMonitor() {
        // Project header strip with quick switch + open Full mode
        LinearLayout header = Ui.card(a);
        LinearLayout row = Ui.row(a);
        LinearLayout left = Ui.column(a);
        left.addView(Ui.small(a, a.getString(R.string.home_workspace)));
        left.addView(Ui.oneLine(Ui.label(a, a.session.projectName, 16.5f, Ui.text(a), true)));
        row.addView(left, Ui.lp(0, Ui.WRAP, 1));
        Button switchBtn = Ui.button(a, a.getString(R.string.simple_me_switch_project), false, false);
        switchBtn.setOnClickListener(v -> a.openProjectSwitcher());
        row.addView(switchBtn);
        header.addView(row);
        content.addView(header);

        HomePulseModel pulse = HomePulseModel.fromOverview(overviewJson);
        JSONObject stats = bootJson == null ? null : bootJson.optJSONObject("stats");
        if (pulse != null) {
            content.addView(new HomeCommandStrip(a, pulse, overviewJson, stats, true, kind -> {
                a.select(ShellActivity.SIMPLE_TAB_REVIEW);
            }));
            content.addView(new HomeMonitorDeck(a, pulse));
        } else if (overviewJson != null || stats != null) {
            content.addView(HomePulse.panel(a, overviewJson, stats));
        } else {
            LinearLayout empty = Ui.card(a);
            empty.addView(Ui.small(a, a.getString(R.string.pulse_agents_empty)));
            content.addView(empty);
        }

        LinearLayout footer = Ui.row(a);
        footer.setPadding(0, Ui.dp(a, 6), 0, 0);
        Button fullBtn = Ui.button(a, a.getString(R.string.simple_me_open_full_home), true, false);
        fullBtn.setOnClickListener(v -> UiModeStore.applyModeChange(a, false));
        footer.addView(fullBtn, Ui.lp(Ui.MATCH, Ui.WRAP));
        content.addView(footer);
    }

    // -------------------------------------------------------- Metric helpers

    private int computePendingCount() {
        List<SimpleFeedModel.FeedItem> items = SimpleFeedModel.parseBoard(boardJson);
        if (!items.isEmpty()) {
            int n = 0;
            for (SimpleFeedModel.FeedItem it : items) {
                if (it.isReviewable()) n++;
            }
            return n;
        }
        JSONArray needs = bootJson == null ? null : bootJson.optJSONArray("needs_you");
        return needs == null ? 0 : needs.length();
    }

    private int computeRunningAgents() {
        int total = 0;
        if (boardJson != null) {
            JSONArray projects = boardJson.optJSONArray("projects");
            for (int i = 0; projects != null && i < projects.length(); i++) {
                JSONObject p = projects.optJSONObject(i);
                HomePulseModel pulse = p == null ? null : HomePulseModel.parse(p.optJSONObject("pulse"));
                if (pulse != null) total += pulse.agents.running;
            }
            if (total > 0) return total;
        }
        HomePulseModel local = HomePulseModel.fromOverview(overviewJson);
        return local == null ? 0 : local.agents.running;
    }

    private int computeProjectCount() {
        if (boardJson != null) {
            JSONArray projects = boardJson.optJSONArray("projects");
            if (projects != null && projects.length() > 0) return projects.length();
        }
        return a.session.projectId.isEmpty() ? 0 : 1;
    }

    private void addRow(LinearLayout card, String label, String value, View.OnClickListener open) {
        if (card.getChildCount() > 0) card.addView(Ui.divider(a));
        LinearLayout row = Ui.row(a);
        row.setPadding(Ui.dp(a, 2), Ui.dp(a, 11), Ui.dp(a, 2), Ui.dp(a, 11));
        row.addView(Ui.body(a, label), Ui.lp(0, Ui.WRAP, 1));
        if (value != null && !value.isEmpty()) row.addView(Ui.oneLine(Ui.small(a, value)));
        row.addView(Ui.label(a, "  ›", 20, Ui.faint(a), false));
        Ui.clickable(row, open);
        card.addView(row);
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
        AccountSession s = a.session;
        Async.run(a, () -> Accounts.client(s).withTimeouts(5000, 8000).delete("/api/mobile/session"),
                ok -> {
                    Accounts.forget(a, s.serverUrl);
                    a.toServers(a.getString(R.string.signed_out));
                },
                error -> {
                    Accounts.forget(a, s.serverUrl);
                    a.toServers(a.getString(error.isUnreachable()
                            ? R.string.signed_out_offline : R.string.signed_out));
                });
    }
}
