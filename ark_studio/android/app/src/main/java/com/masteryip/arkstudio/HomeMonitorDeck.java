/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewParent;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.model.HomeBoardCompactFormat;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.model.TokenCurveScale;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;
import java.util.Locale;

/**
 * Live Runtime Monitor Deck for New Home (T-0257 Phase 2):
 * <ul>
 *   <li>Phone ({@code <= 760dp}): collapsible tabbed card (Agents | GPU | Devices) with live
 *       counts, variant switchers, compact 3-4 row caps and "View all" links.</li>
 *   <li>Tablet ({@code > 760dp}): side-by-side multi-column monitor cards.</li>
 * </ul>
 */
final class HomeMonitorDeck extends LinearLayout {
    private static final String PREFS = "home_pulse_prefs";
    private static final String KEY_TAB = "deck_tab";
    private static final String KEY_COLLAPSED = "deck_collapsed";
    private static final String KEY_VAR_AGENTS = "var_agents";
    private static final String KEY_VAR_GPU = "var_gpu";
    private static final String KEY_VAR_DEVICES = "var_devices";

    private static final int TAB_AGENTS = 0;
    private static final int TAB_GPU = 1;
    private static final int TAB_DEVICES = 2;

    private static final int MONITOR_SCROLL_MAX_DP = 252;
    private static final int MONITOR_SLOTS_SCROLL_MAX_DP = 268;
    private static final int TOKEN_LEGEND_SCROLL_MAX_DP = 148;

    private final ShellActivity a;
    private HomePulseModel pulse;
    private final SharedPreferences prefs;
    private final boolean embedded;

    private int activeTab;
    private boolean collapsed, curveLoading;
    private String varAgents, varGpu, varDevices, curveScope;
    private int curveFetchSeq;
    private TokenCurveView activeCurveView;
    private TextView agentKpiView, curveSummaryView;
    private ScrollView curveLegendScroll;

    HomeMonitorDeck(ShellActivity a, HomePulseModel pulse) {
        this(a, pulse, false);
    }

    HomeMonitorDeck(ShellActivity a, HomePulseModel pulse, boolean embedded) {
        super(a);
        this.a = a;
        this.embedded = embedded;
        this.prefs = a.getSharedPreferences(PREFS, 0);
        this.activeTab = prefs.getInt(KEY_TAB, TAB_AGENTS);
        this.collapsed = prefs.getBoolean(KEY_COLLAPSED, false);
        this.varAgents = prefs.getString(KEY_VAR_AGENTS, "list");
        this.varGpu = prefs.getString(KEY_VAR_GPU, "queue-list");
        this.varDevices = prefs.getString(KEY_VAR_DEVICES, "device-list");
        this.curveScope = PulseWindowStore.currentScope(a);
        this.pulse = PulseWindowStore.adoptOrRemember(a, pulse, embedded, this.curveScope);
        setOrientation(VERTICAL);
        paint();
        if (this.pulse != null && "token-curve".equals(varAgents)
                && !TokenCurveScale.isExpectedWindow(this.pulse.tokenSeries, curveScope)) {
            requestCurveScope(curveScope, false, false);
        } else if (this.pulse != null) {
            PulseWindowStore.prefetchScopesAsync(a, embedded, curveScope);
        }
        if (this.pulse != null && a.session != null) {
            boolean allProj = UiModeStore.isBoardAllProjects(a, a.session);
            String scope = allProj
                    ? a.getString(R.string.picker_all_projects)
                    : (a.session.projectName.isEmpty() ? a.getString(R.string.simple_me_simple_board) : "#" + a.session.projectName);
            BoardWidgetProvider.pushPulse(a, this.pulse, scope);
        }
    }

    private boolean isZh() {
        Locale loc = a.getResources().getConfiguration().getLocales().get(0);
        return loc != null && "zh".equalsIgnoreCase(loc.getLanguage());
    }

    void updatePulseInPlace(HomePulseModel incoming) {
        if (incoming == null || curveLoading || PulseWindowStore.isCurveInteractionRecent()) return;
        this.pulse = PulseWindowStore.reconcileIncoming(a, this.pulse, incoming, embedded, curveScope);
        if (activeCurveView != null && "token-curve".equals(varAgents)) {
            refreshCurveInPlace(false);
        } else {
            paint();
        }
    }

    private void paint() {
        activeCurveView = null;
        agentKpiView = null;
        curveSummaryView = null;
        curveLegendScroll = null;
        removeAllViews();
        if (pulse == null) return;
        boolean tablet = a.getResources().getConfiguration().screenWidthDp > 760;
        if (tablet) {
            paintTablet();
        } else {
            paintPhone();
        }
    }

    // ------------------------------------------------------------- Phone layout

    private void paintPhone() {
        LinearLayout card;
        if (embedded) {
            card = Ui.column(a);
            card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 0, 7, 0, 7));
        } else {
            card = Ui.card(a);
            card.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        }

        // Tab header row + collapse chevron (in embedded mode, unified segmented track eliminates truncation)
        LinearLayout tabRow = Ui.row(a);
        tabRow.setGravity(Gravity.CENTER_VERTICAL);
        LinearLayout segHost = embedded ? Ui.row(a) : tabRow;
        if (embedded) {
            segHost.setGravity(Gravity.CENTER_VERTICAL);
            segHost.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 9));
            segHost.setPadding(Ui.dp(a, 2), Ui.dp(a, 2), Ui.dp(a, 2), Ui.dp(a, 2));
        }
        int runningAgents = !pulse.agents.items.isEmpty()
                ? HomeBoardCompactFormat.filterRunningAgents(pulse.agents).size() : pulse.agents.running;
        segHost.addView(phoneTab(TAB_AGENTS, R.string.pulse_kind_agent,
                runningAgents,
                runningAgents > 0 ? Ui.ok(a) : Ui.muted(a)),
                Ui.lp(0, Ui.WRAP, embedded ? 1.15f : 1f));
        LinearLayout.LayoutParams gpuLp = embedded
                ? Ui.margins(a, 0, Ui.WRAP, 2, 0, 2, 0)
                : Ui.margins(a, 0, Ui.WRAP, 4, 0, 4, 0);
        gpuLp.weight = 1f;
        segHost.addView(phoneTab(TAB_GPU, R.string.nav_gpu,
                pulse.gpu.running,
                pulse.gpu.running > 0 ? Ui.accent(a) : Ui.muted(a)),
                gpuLp);
        segHost.addView(phoneTab(TAB_DEVICES, R.string.pulse_tab_devices,
                pulse.devices.online,
                pulse.devices.offline > 0 ? Ui.danger(a)
                        : pulse.devices.stale > 0 ? Ui.warn(a)
                        : pulse.devices.online > 0 ? Ui.ok(a) : Ui.muted(a)),
                Ui.lp(0, Ui.WRAP, 1f));
        if (embedded) {
            tabRow.addView(segHost, Ui.lp(0, Ui.WRAP, 1f));
        }

        int foldW = Ui.dp(a, embedded ? 28 : 34);
        int foldH = Ui.dp(a, embedded ? 32 : 38);
        TextView foldBtn = Ui.label(a, collapsed ? "▸" : "▾", 13.5f, Ui.muted(a), true);
        foldBtn.setGravity(Gravity.CENTER);
        foldBtn.setMinimumWidth(foldW);
        foldBtn.setMinimumHeight(foldH);
        foldBtn.setContentDescription(a.getString(collapsed ? R.string.myboard_unfold : R.string.myboard_fold));
        Ui.clickable(foldBtn, v -> {
            collapsed = !collapsed;
            prefs.edit().putBoolean(KEY_COLLAPSED, collapsed).apply();
            paint();
        });
        tabRow.addView(foldBtn, Ui.margins(a, foldW, foldH, 2, 0, 0, 0));
        card.addView(tabRow);

        if (!collapsed) {
            if (!embedded) card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 0, 8, 0, 8));
            else card.addView(new View(a), Ui.lp(Ui.MATCH, Ui.dp(a, 6)));
            if (activeTab == TAB_AGENTS) populateAgents(card, false);
            else if (activeTab == TAB_GPU) populateGpu(card, false);
            else populateDevices(card, false);
        }
        addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View phoneTab(int index, int labelRes, int count, int dotColor) {
        boolean active = !collapsed && activeTab == index;
        LinearLayout tab = Ui.row(a);
        tab.setGravity(Gravity.CENTER);
        tab.setMinimumHeight(Ui.dp(a, embedded ? 30 : 38));
        int hp = Ui.dp(a, embedded ? 4 : 6), vp = Ui.dp(a, embedded ? 3 : 4);
        tab.setPadding(hp, vp, hp, vp);
        tab.setBackground(embedded
                ? (active ? Ui.rounded(Ui.accentSoft(a), Ui.accent(a), a, 7) : Ui.rounded(Color.TRANSPARENT, 0, a, 7))
                : Ui.rounded(active ? Ui.accentSoft(a) : Ui.codeBg(a), active ? Ui.accent(a) : Ui.border(a), a, 8));
        View dot = Ui.unreadDot(a, dotColor, false);
        if (embedded && dot.getLayoutParams() instanceof LinearLayout.LayoutParams) {
            LinearLayout.LayoutParams dlp = (LinearLayout.LayoutParams) dot.getLayoutParams();
            dlp.width = dlp.height = Ui.dp(a, 6);
            dlp.rightMargin = Ui.dp(a, 4);
        }
        tab.addView(dot);
        TextView txt = Ui.oneLine(Ui.label(a, a.getString(labelRes) + " " + count,
                embedded ? 11.5f : 12f, active ? Ui.color(a, R.color.ark_link) : Ui.text(a), active));
        txt.setEllipsize(TextUtils.TruncateAt.END);
        tab.addView(txt);
        Ui.clickable(tab, v -> {
            if (collapsed) collapsed = false;
            activeTab = index;
            prefs.edit().putInt(KEY_TAB, activeTab).putBoolean(KEY_COLLAPSED, collapsed).apply();
            paint();
        });
        return tab;
    }

    // ------------------------------------------------------------ Tablet layout

    private void paintTablet() {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.TOP);

        LinearLayout agCard = Ui.card(a);
        agCard.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        populateAgents(agCard, true);

        LinearLayout gpuCard = Ui.card(a);
        gpuCard.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        populateGpu(gpuCard, true);

        LinearLayout devCard = Ui.card(a);
        devCard.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        populateDevices(devCard, true);

        boolean threeCol = a.getResources().getConfiguration().screenWidthDp >= 1040;
        row.addView(agCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, 8, 4));
        ((LinearLayout.LayoutParams) agCard.getLayoutParams()).weight = 1f;
        row.addView(gpuCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, threeCol ? 8 : 0, 4));
        ((LinearLayout.LayoutParams) gpuCard.getLayoutParams()).weight = 1f;
        if (threeCol) {
            row.addView(devCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, 0, 4));
            ((LinearLayout.LayoutParams) devCard.getLayoutParams()).weight = 1f;
            addView(row);
        } else {
            addView(row);
            addView(devCard, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        }
    }

    // --------------------------------------------------------- Widget headers

    private TextView widgetHeader(LinearLayout host, int titleRes, String badgeText, int badgeFg, int badgeBg,
                                  String[] varIds, int[] varLabels, String currentVar,
                                  java.util.function.Consumer<String> onVar, Runnable onViewAll, boolean showTitle,
                                  String inlineKpi, int inlineKpiFg, int inlineKpiBg) {
        if (showTitle) {
            LinearLayout titleRow = Ui.row(a);
            titleRow.addView(HomePulse.caption(a, titleRes));
            if (badgeText != null && !badgeText.isEmpty()) {
                titleRow.addView(Ui.chip(a, badgeText, badgeFg, badgeBg),
                        Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
            }
            titleRow.addView(new View(a), Ui.lp(0, 1, 1));
            titleRow.addView(viewAllLink(onViewAll));
            host.addView(titleRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        HorizontalScrollView scroll = new HorizontalScrollView(a);
        scroll.setHorizontalScrollBarEnabled(false);
        LinearLayout chips = Ui.row(a);
        chips.setGravity(Gravity.CENTER_VERTICAL);
        for (int i = 0; i < varIds.length; i++) {
            final String id = varIds[i];
            boolean on = id.equals(currentVar);
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(varLabels[i]),
                    embedded ? 11f : 11.5f,
                    on ? Ui.color(a, R.color.ark_link) : Ui.muted(a), on));
            pill.setGravity(Gravity.CENTER);
            pill.setMinHeight(Ui.dp(a, embedded ? 25 : 30));
            pill.setPadding(Ui.dp(a, embedded ? 8 : 9), Ui.dp(a, embedded ? 2.5f : 4),
                    Ui.dp(a, embedded ? 8 : 9), Ui.dp(a, embedded ? 2.5f : 4));
            pill.setBackground(Ui.rounded(on ? Ui.accentSoft(a) : Ui.codeBg(a),
                    on ? Ui.accent(a) : Ui.border(a), a, 999));
            Ui.clickable(pill, v -> { if (!on) onVar.accept(id); });
            chips.addView(pill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, embedded ? 4 : 6, 0));
        }
        scroll.addView(chips);
        bar.addView(scroll, Ui.lp(0, Ui.WRAP, 1));
        TextView kpiChip = null;
        if (embedded && !showTitle && inlineKpi != null && !inlineKpi.isEmpty()) {
            kpiChip = Ui.oneLine(Ui.mediumLabel(a, inlineKpi, 11f, inlineKpiFg));
            kpiChip.setBackground(Ui.rounded(inlineKpiBg, 0, a, 999));
            kpiChip.setPadding(Ui.dp(a, 7), Ui.dp(a, 2.5f), Ui.dp(a, 7), Ui.dp(a, 2.5f));
            bar.addView(kpiChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        } else if (!showTitle && onViewAll != null) {
            bar.addView(viewAllLink(onViewAll));
        }
        host.addView(bar, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, embedded ? 6 : 8));
        return kpiChip;
    }

    private View viewAllLink(Runnable action) {
        if (action == null) return new View(a);
        TextView link = Ui.oneLine(Ui.label(a, a.getString(R.string.pulse_view_all) + " ›",
                12f, Ui.accent(a), true));
        link.setGravity(Gravity.CENTER);
        link.setMinHeight(Ui.dp(a, 34));
        link.setPadding(Ui.dp(a, 6), 0, Ui.dp(a, 2), 0);
        Ui.clickable(link, com.masteryip.arkstudio.ui.Async.click(action));
        return link;
    }

    // -------------------------------------------------------------- Agents

    private void populateAgents(LinearLayout host, boolean showTitle) {
        HomePulseModel.AgentsSummary ag = pulse.agents;
        int runCount = !ag.items.isEmpty() ? HomeBoardCompactFormat.filterRunningAgents(ag).size() : ag.running;
        String badge = runCount > 0 ? a.getString(R.string.pulse_agents_running, runCount) : "0";
        int fg = runCount > 0 ? Ui.ok(a) : Ui.muted(a);
        int bg = runCount > 0 ? Ui.okSoft(a) : Ui.codeBg(a);

        int[] labels = embedded
                ? new int[]{R.string.pulse_var_dev_list_short, R.string.pulse_var_token_curve_short, R.string.pulse_var_timeline_short}
                : new int[]{R.string.pulse_var_agent_list, R.string.pulse_var_token_curve, R.string.pulse_var_timeline};
        String inlineKpi = embedded ? HomeBoardCompactFormat.agentsKpi(ag, pulse.tokenSeries, isZh()) : null;
        agentKpiView = widgetHeader(host, R.string.pulse_kind_agent, badge, fg, bg,
                new String[]{"list", "token-curve", "timeline"}, labels, varAgents, next -> {
                    varAgents = next;
                    prefs.edit().putString(KEY_VAR_AGENTS, next).apply();
                    paint();
                    if ("token-curve".equals(next) && pulse != null
                            && !TokenCurveScale.isExpectedWindow(pulse.tokenSeries, curveScope)) {
                        requestCurveScope(curveScope, false, false);
                    }
                }, null, showTitle, inlineKpi, fg, bg);

        // Status summary chips (merged into Row 2 KPI chip in embedded compact mode)
        if (!embedded) {
            LinearLayout summary = Ui.row(a);
            if (runCount > 0) summary.addView(Ui.chip(a, a.getString(R.string.pulse_agents_running, runCount), Ui.ok(a), Ui.okSoft(a)));
            if (ag.waiting > 0) summary.addView(Ui.chip(a, a.getString(R.string.pulse_agents_waiting, ag.waiting), Ui.warn(a), Ui.warnSoft(a)));
            if (ag.stalled > 0) summary.addView(Ui.chip(a, a.getString(R.string.pulse_agents_stalled, ag.stalled), Ui.warn(a), Ui.warnSoft(a)));
            if (summary.getChildCount() > 0) {
                host.addView(summary, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
            }
        }

        if ("token-curve".equals(varAgents)) {
            renderAgentTokenCurve(host);
        } else if ("timeline".equals(varAgents)) {
            renderAgentTimeline(host);
        } else {
            renderAgentList(host);
        }
    }

    private void renderAgentList(LinearLayout host) {
        List<HomePulseModel.AgentItem> items = HomeBoardCompactFormat.filterRunningAgents(pulse.agents);
        if (items.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_agents_empty)));
            return;
        }
        boolean dark = Ui.isDark(a);
        LinearLayout list = Ui.column(a);
        for (int i = 0; i < items.size(); i++) {
            HomePulseModel.AgentItem it = items.get(i);
            LinearLayout row = Ui.column(a);
            row.setPadding(Ui.dp(a, 4), Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6));
            row.setMinimumHeight(Ui.dp(a, 44));

            LinearLayout top = Ui.row(a);
            top.addView(Ui.unreadDot(a, HomePulseModel.seriesColor(it.colorIndex, dark), false));
            top.addView(Ui.oneLine(Ui.label(a, it.title, 13.5f, Ui.text(a), true)),
                    Ui.lp(0, Ui.WRAP, 1));
            top.addView(Ui.chip(a, RunActivity.statusLabel(a, it.state),
                    Ui.statusColor(a, it.state), Ui.statusSoft(a, it.state)));
            row.addView(top);

            StringBuilder meta = new StringBuilder();
            if (!it.provider.isEmpty()) meta.append(it.provider);
            if (!it.model.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(it.model);
            if (it.tokens > 0) meta.append(meta.length() > 0 ? " · " : "").append(HomePulseModel.fmtTokens(it.tokens));
            if (it.childSessions > 0) meta.append(" · ").append(a.getString(R.string.pulse_agents_children, it.childSessions));
            if (it.subagentsRunning > 0) meta.append(" · ").append(a.getString(R.string.pulse_agents_sub, it.subagentsRunning));
            if (it.bgTasksRunning > 0) meta.append(" · ").append(a.getString(R.string.pulse_agents_bg, it.bgTasksRunning));
            String ago = Fmt.ago(a, it.lastAt);
            if (!ago.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(ago);
            if (meta.length() > 0) {
                row.addView(Ui.oneLine(Ui.small(a, meta.toString())),
                        Ui.margins(a, Ui.MATCH, Ui.WRAP, 13, 2, 0, 0));
            }
            if (!it.id.isEmpty()) {
                String projectId = it.projectId.isEmpty() ? a.session.projectId : it.projectId;
                Runnable openSession = com.masteryip.arkstudio.ui.Async.start(
                        a, RunActivity.intent(a, it.id, it.title, projectId));
                Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(openSession));
                try {
                    org.json.JSONObject stub = new org.json.JSONObject()
                            .put("id", it.id)
                            .put("title", it.title)
                            .put("status", it.state);
                    com.masteryip.arkstudio.ui.ActionSheet.bindLongPress(row, () -> SessionMenu.show(
                            a, stub, null, true, openSession, Links.reloadRun(a), Links.reloadRun(a)));
                } catch (org.json.JSONException ignored) {}
            }
            list.addView(row);
            if (i < items.size() - 1) list.addView(Ui.divider(a));
        }
        addBoundedScroll(host, list, MONITOR_SCROLL_MAX_DP);
    }

    private String formatCurveScopeSummary(HomePulseModel.TokenSeries ts) {
        String tok = HomePulseModel.fmtTokens(ts == null ? 0L : ts.totalInWindow());
        int sc = ts == null ? 0 : Math.max(ts.sessionCount, ts.sessions.size());
        return sc > 0
                ? a.getString(R.string.pulse_token_window_scope_sessions, curveScope, tok, sc)
                : a.getString(R.string.pulse_token_window_scope, curveScope, tok);
    }

    private void renderAgentTokenCurve(LinearLayout host) {
        HomePulseModel.TokenSeries ts = TokenCurveScale.selectCurveSeries(pulse.tokenSeries, embedded);
        if (!embedded) {
            curveSummaryView = Ui.small(a, formatCurveScopeSummary(ts));
            host.addView(curveSummaryView, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        }
        TokenCurveView chart = new TokenCurveView(a, ts, curveScope, curveLoading, embedded, this::onCycleCurveScope);
        activeCurveView = chart;
        host.addView(chart, Ui.lp(Ui.MATCH, Ui.dp(a, embedded ? 118 : 134)));

        curveLegendScroll = addBoundedScroll(host, TokenCurveView.buildLegend(a, ts, embedded),
                embedded ? TOKEN_LEGEND_SCROLL_MAX_DP : TOKEN_LEGEND_SCROLL_MAX_DP + 20);
        curveLegendScroll.setVisibility(ts.sessions.isEmpty() ? GONE : VISIBLE);
    }

    private void refreshCurveInPlace(boolean loading) {
        if (pulse == null || activeCurveView == null) {
            paint();
            return;
        }
        HomePulseModel.TokenSeries ts = TokenCurveScale.selectCurveSeries(pulse.tokenSeries, embedded);
        activeCurveView.update(ts, curveScope, loading);
        if (agentKpiView != null) {
            agentKpiView.setText(HomeBoardCompactFormat.agentsKpi(pulse.agents, pulse.tokenSeries, isZh()));
        }
        if (curveSummaryView != null) {
            curveSummaryView.setText(formatCurveScopeSummary(ts));
        }
        if (curveLegendScroll != null) {
            if (curveLegendScroll.getChildCount() > 0) curveLegendScroll.removeViewAt(0);
            curveLegendScroll.addView(TokenCurveView.buildLegend(a, ts, embedded),
                    new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
            curveLegendScroll.scrollTo(0, 0);
            curveLegendScroll.setVisibility(ts.sessions.isEmpty() ? GONE : VISIBLE);
        }
    }

    private void onCycleCurveScope() {
        String next = PulseWindowStore.cycleScope(a);
        curveScope = next;
        ++curveFetchSeq;
        boolean allProj = PulseWindowStore.isAllProjects(a, embedded);
        HomePulseModel.TokenSeries warm = PulseWindowStore.peekCachedSeries(a.session, allProj, next);
        if (warm != null) {
            if (pulse != null) pulse = pulse.withTokenSeries(warm);
            curveLoading = false;
            refreshCurveInPlace(false);
            if (!PulseWindowStore.isFresh(a.session, allProj, next)) {
                requestCurveScope(next, false, true);
            }
            return;
        }
        requestCurveScope(next, false, false);
    }

    private void requestCurveScope(String targetScope, boolean forceFresh, boolean silent) {
        final int seq = ++curveFetchSeq;
        if (!silent) {
            curveLoading = true;
            if (activeCurveView != null) {
                HomePulseModel.TokenSeries cur = pulse == null ? null
                        : TokenCurveScale.selectCurveSeries(pulse.tokenSeries, embedded);
                activeCurveView.update(cur, targetScope, true);
            }
        }
        PulseWindowStore.fetchScopeAsync(a, embedded, targetScope, forceFresh, fetched -> {
            if (seq != curveFetchSeq) return;
            curveLoading = false;
            if (fetched != null && pulse != null) pulse = pulse.withTokenSeries(fetched);
            if (a.isFinishing() || a.isDestroyed()) return;
            if (isAttachedToWindow()) refreshCurveInPlace(false);
            else if (activeCurveView != null && pulse != null) activeCurveView.update(TokenCurveScale.selectCurveSeries(pulse.tokenSeries, embedded), curveScope, false);
        });
    }

    private void renderAgentTimeline(LinearLayout host) {
        List<HomePulseModel.TokenSessionSeries> sessions = TokenCurveScale.selectTimelineSessions(pulse.tokenSeries);
        if (sessions.isEmpty()) {
            renderAgentList(host);
            return;
        }
        boolean dark = Ui.isDark(a);
        int count = sessions.size();
        long[][] sampled = new long[count][];
        long peak = 1L;
        for (int i = 0; i < count; i++) {
            sampled[i] = HomePulseModel.downsampleBuckets(sessions.get(i).buckets, 18);
            for (long v : sampled[i]) {
                if (v > peak) peak = v;
            }
        }
        LinearLayout list = Ui.column(a);
        for (int i = 0; i < count; i++) {
            HomePulseModel.TokenSessionSeries s = sessions.get(i);
            LinearLayout lane = Ui.column(a);
            lane.setPadding(Ui.dp(a, 2), Ui.dp(a, 5), Ui.dp(a, 2), Ui.dp(a, 5));

            LinearLayout head = Ui.row(a);
            int color = HomePulseModel.seriesColor(s.colorIndex, dark);
            head.addView(Ui.unreadDot(a, color, false));
            head.addView(Ui.oneLine(Ui.label(a, s.title, 12.5f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
            head.addView(Ui.label(a, HomePulseModel.fmtTokens(s.tokens1h), 11.5f, Ui.muted(a), false));
            lane.addView(head);

            LinearLayout strip = Ui.row(a);
            strip.setPadding(0, Ui.dp(a, 4), 0, 0);
            long[] cells = sampled[i];
            int len = cells.length;
            if (len > 0) {
                for (int b = 0; b < len; b++) {
                    View cell = new View(a);
                    float ratio = cells[b] / (float) peak;
                    int alpha = ratio <= 0f ? 28 : Math.min(255, Math.round(70 + ratio * 185));
                    int fill = ratio <= 0f ? Ui.codeBg(a)
                            : androidx.core.graphics.ColorUtils.setAlphaComponent(color, alpha);
                    cell.setBackground(Ui.rounded(fill, 0, a, 2));
                    LinearLayout.LayoutParams lp = Ui.lp(0, Ui.dp(a, 10), 1f);
                    lp.setMargins(0, 0, b < len - 1 ? Ui.dp(a, 2) : 0, 0);
                    strip.addView(cell, lp);
                }
            }
            lane.addView(strip, Ui.lp(Ui.MATCH, Ui.WRAP));
            if (!s.id.isEmpty()) {
                Ui.clickable(lane, com.masteryip.arkstudio.ui.Async.startClick(a, RunActivity.intent(a, s.id, s.title)));
            }
            list.addView(lane);
            if (i < count - 1) list.addView(Ui.divider(a));
        }
        addBoundedScroll(host, list, MONITOR_SCROLL_MAX_DP);
    }

    // ---------------------------------------------------------------- GPU

    private void populateGpu(LinearLayout host, boolean showTitle) {
        HomePulseModel.GpuSummary gp = pulse.gpu;
        String badge = gp.freeGpus != null && gp.totalGpus != null
                ? gp.freeGpus + "/" + gp.totalGpus
                : String.valueOf(gp.running);
        int fg = gp.running > 0 ? Ui.accent(a) : Ui.muted(a);
        int bg = gp.running > 0 ? Ui.accentSoft(a) : Ui.codeBg(a);

        boolean simple = UiModeStore.isSimpleMode(a, a.session);
        int[] gpuLabels = embedded
                ? new int[]{R.string.pulse_var_gpu_list_short, R.string.pulse_var_gpu_curve_short, R.string.pulse_var_gpu_slots_short}
                : new int[]{R.string.pulse_var_gpu_list, R.string.pulse_var_gpu_curve, R.string.pulse_var_gpu_slots};
        String gpuKpi = embedded ? HomeBoardCompactFormat.gpuKpi(gp, isZh()) : null;
        widgetHeader(host, R.string.nav_gpu, badge, fg, bg,
                new String[]{"queue-list", "gpu-curve", "gpu-slots"},
                gpuLabels,
                varGpu,
                next -> { varGpu = next; prefs.edit().putString(KEY_VAR_GPU, next).apply(); paint(); },
                simple ? null : () -> a.select(ShellActivity.TAB_GPU),
                showTitle,
                gpuKpi, fg, bg);

        if (!gp.configured && gp.servers.isEmpty() && gp.items.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_gpu_unconfigured)));
            return;
        }
        if (!embedded) {
            String summaryText = gp.freeGpus != null && gp.totalGpus != null
                    ? a.getString(R.string.pulse_gpu_summary, gp.running, gp.queued, gp.freeGpus, gp.totalGpus)
                    : a.getString(R.string.pulse_gpu_summary_simple, gp.running, gp.queued);
            host.addView(Ui.small(a, summaryText), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }

        if ("gpu-curve".equals(varGpu)) {
            renderGpuBars(host, gp);
        } else if ("gpu-slots".equals(varGpu)) {
            renderGpuSlots(host, gp);
        } else {
            renderGpuJobs(host, gp);
        }
    }

    private void renderGpuJobs(LinearLayout host, HomePulseModel.GpuSummary gp) {
        List<HomePulseModel.GpuJob> jobs = HomeBoardCompactFormat.filterRunningGpuJobs(gp);
        if (jobs.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_gpu_no_jobs)));
            return;
        }
        LinearLayout list = Ui.column(a);
        for (int i = 0; i < jobs.size(); i++) {
            HomePulseModel.GpuJob job = jobs.get(i);
            String cleanRef = HomeBoardCompactFormat.cleanTaskRef(job.taskRef);
            LinearLayout row = Ui.column(a);
            row.setPadding(Ui.dp(a, 4), Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6));
            row.setMinimumHeight(Ui.dp(a, 44));

            LinearLayout top = Ui.row(a);
            top.addView(Ui.oneLine(Ui.label(a, job.name, 13.5f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
            top.addView(Ui.chip(a, Labels.of(a, job.state),
                    Ui.statusColor(a, job.state), Ui.statusSoft(a, job.state)));
            row.addView(top);

            StringBuilder meta = new StringBuilder();
            if (!job.serverName.isEmpty()) meta.append(job.serverName);
            if (job.gpus > 0) meta.append(meta.length() > 0 ? " · " : "").append(job.gpus).append(" GPU");
            if (!cleanRef.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(cleanRef);
            String jobAgo = Fmt.ago(a, job.updatedAt);
            if (!jobAgo.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(jobAgo);
            if (!job.commandSummary.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(job.commandSummary);
            if (meta.length() > 0) {
                row.addView(Ui.oneLine(Ui.small(a, meta.toString())),
                        Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
            }
            Runnable openJob = () -> {
                if (UiModeStore.isSimpleMode(a, a.session)) {
                    if (!cleanRef.isEmpty()) {
                        a.startActivity(SimpleFeedDetailActivity.intentForUnit(
                                a, a.session.projectId, a.session.projectName, cleanRef, job.name, "task"));
                    }
                    return;
                }
                if (!cleanRef.isEmpty()) ReviewUi.openUnit(a, cleanRef, "task");
                else a.select(ShellActivity.TAB_GPU);
            };
            Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(openJob));
            com.masteryip.arkstudio.ui.ActionSheet.bindLongPress(row, () -> {
                if (!cleanRef.isEmpty()) {
                    try {
                        org.json.JSONObject taskStub = new org.json.JSONObject()
                                .put("uid", cleanRef)
                                .put("type", "task")
                                .put("title", job.name)
                                .put("status", job.state);
                        NodeMenu.showForProject(a, a.session.projectId, a.session.projectName,
                                taskStub, true, openJob, null, Links.reloadRun(a));
                        return;
                    } catch (org.json.JSONException ignored) {}
                }
                com.masteryip.arkstudio.ui.ActionSheet.Builder sheet = com.masteryip.arkstudio.ui.ActionSheet.with(a)
                        .title(job.name)
                        .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of("open", a.getString(R.string.open),
                                R.drawable.ic_web_external, 1, openJob));
                String copyVal = !cleanRef.isEmpty() ? cleanRef : job.name;
                if (!copyVal.isEmpty()) {
                    sheet.add(com.masteryip.arkstudio.ui.ActionSheet.Item.of("copy", a.getString(R.string.cm_copy_id),
                            R.drawable.ic_web_copy, 2,
                            com.masteryip.arkstudio.ui.ActionSheet.copyAction(a, "GPU Job", copyVal, a.getString(R.string.media_copied_ref, copyVal))));
                }
                sheet.show();
            });
            list.addView(row);
            if (i < jobs.size() - 1) list.addView(Ui.divider(a));
        }
        addBoundedScroll(host, list, MONITOR_SCROLL_MAX_DP);
    }

    private void renderGpuBars(LinearLayout host, HomePulseModel.GpuSummary gp) {
        List<HomePulseModel.GpuServer> occupied = HomeBoardCompactFormat.filterOccupiedGpuServers(gp);
        if (occupied.isEmpty()) {
            host.addView(Ui.small(a, a.getString(
                    gp.servers.isEmpty() ? R.string.pulse_gpu_no_jobs : R.string.pulse_gpu_no_occupied)));
            return;
        }
        LinearLayout list = Ui.column(a);
        for (int i = 0; i < occupied.size(); i++) {
            HomePulseModel.GpuServer srv = occupied.get(i);
            LinearLayout box = Ui.column(a);
            box.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 6));
            LinearLayout head = Ui.row(a);
            head.addView(Ui.oneLine(Ui.label(a, srv.name, 13f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
            head.addView(Ui.small(a, a.getString(R.string.pulse_gpu_util_mem,
                    Math.round(srv.avgUtilPct), Math.round(srv.avgMemPct))));
            box.addView(head);
            box.addView(Ui.bar(a, srv.avgUtilPct, srv.ownUtilPct, Ui.ok(a)));
            box.addView(Ui.bar(a, srv.avgMemPct, srv.ownMemPct, Ui.warn(a)));
            if (!UiModeStore.isSimpleMode(a, a.session)) {
                Ui.clickable(box, v -> a.select(ShellActivity.TAB_GPU));
            }
            list.addView(box);
        }
        addBoundedScroll(host, list, MONITOR_SCROLL_MAX_DP);
    }

    private void renderGpuSlots(LinearLayout host, HomePulseModel.GpuSummary gp) {
        List<HomePulseModel.GpuServer> occupied = HomeBoardCompactFormat.filterOccupiedGpuServers(gp);
        if (occupied.isEmpty()) {
            host.addView(Ui.small(a, a.getString(
                    gp.servers.isEmpty() ? R.string.pulse_gpu_no_jobs : R.string.pulse_gpu_no_occupied)));
            return;
        }
        LinearLayout list = Ui.column(a);
        for (int i = 0; i < occupied.size(); i++) {
            HomePulseModel.GpuServer srv = occupied.get(i);
            LinearLayout head = Ui.row(a);
            head.addView(Ui.oneLine(Ui.label(a, srv.name, 13f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
            head.addView(Ui.small(a, a.getString(R.string.pulse_gpu_slots_count,
                    srv.freeGpus, srv.totalGpus, srv.oursGpus)));
            list.addView(head, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));

            int perRow = 4;
            LinearLayout row = null;
            for (int j = 0; j < srv.slots.size(); j++) {
                if (j % perRow == 0) {
                    row = Ui.row(a);
                    list.addView(row);
                }
                HomePulseModel.GpuSlot slot = srv.slots.get(j);
                int fill = slot.ours ? Ui.accentSoft(a) : slot.free ? Ui.okSoft(a) : Ui.warnSoft(a);
                int stroke = slot.ours ? Ui.accent(a) : slot.free ? Ui.ok(a) : Ui.warn(a);
                LinearLayout tile = Ui.column(a);
                tile.setGravity(Gravity.CENTER);
                tile.setPadding(Ui.dp(a, 4), Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6));
                tile.setBackground(Ui.rounded(fill, stroke, a, 7));
                tile.addView(Ui.label(a, "G" + slot.index, 11f, stroke, true));
                tile.addView(Ui.label(a, Math.round(slot.utilPct) + "%", 10.5f, Ui.text(a), false));
                LinearLayout.LayoutParams lp = Ui.lp(0, Ui.WRAP, 1f);
                lp.setMargins(0, Ui.dp(a, 2), (j % perRow == perRow - 1) ? 0 : Ui.dp(a, 4), Ui.dp(a, 4));
                if (!UiModeStore.isSimpleMode(a, a.session)) {
                    Ui.clickable(tile, v -> a.select(ShellActivity.TAB_GPU));
                }
                row.addView(tile, lp);
            }
            if (row != null) {
                int rem = srv.slots.size() % perRow;
                if (rem != 0) {
                    for (int k = rem; k < perRow; k++) row.addView(new View(a), Ui.lp(0, 1, 1f));
                }
            }
        }
        addBoundedScroll(host, list, MONITOR_SLOTS_SCROLL_MAX_DP);
    }

    // ------------------------------------------------------------- Devices

    private void populateDevices(LinearLayout host, boolean showTitle) {
        HomePulseModel.DevicesSummary dev = pulse.devices;
        String badge = dev.online + "/" + dev.total;
        int fg = dev.offline > 0 ? Ui.danger(a) : dev.stale > 0 ? Ui.warn(a) : Ui.ok(a);
        int bg = dev.offline > 0 ? Ui.dangerSoft(a) : dev.stale > 0 ? Ui.warnSoft(a) : Ui.okSoft(a);

        boolean simple = UiModeStore.isSimpleMode(a, a.session);
        int[] devLabels = embedded
                ? new int[]{R.string.pulse_var_dev_list_short, R.string.pulse_var_dev_grid_short}
                : new int[]{R.string.pulse_var_dev_list, R.string.pulse_var_dev_grid};
        String devKpi = embedded ? HomeBoardCompactFormat.devicesKpi(dev, isZh()) : null;
        widgetHeader(host, R.string.pulse_tab_devices, badge, fg, bg,
                new String[]{"device-list", "device-grid"},
                devLabels,
                varDevices,
                next -> { varDevices = next; prefs.edit().putString(KEY_VAR_DEVICES, next).apply(); paint(); },
                simple ? null : WorkspaceMenu.openRun(a, "#/execute/resources"),
                showTitle,
                devKpi, fg, bg);

        if (dev.total == 0 && dev.items.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_dev_empty)));
            return;
        }
        if (!embedded) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_dev_summary, dev.online, dev.stale, dev.offline)),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }

        if ("device-grid".equals(varDevices)) {
            renderDeviceGrid(host, dev);
        } else {
            renderDeviceList(host, dev);
        }
    }

    private void renderDeviceList(LinearLayout host, HomePulseModel.DevicesSummary dev) {
        LinearLayout list = Ui.column(a);
        for (int i = 0; i < dev.items.size(); i++) {
            HomePulseModel.DeviceItem d = dev.items.get(i);
            LinearLayout row = Ui.column(a);
            row.setPadding(Ui.dp(a, 4), Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6));
            row.setMinimumHeight(Ui.dp(a, 44));

            LinearLayout top = Ui.row(a);
            int dotColor = "online".equals(d.state) ? Ui.ok(a)
                    : "stale".equals(d.state) ? Ui.warn(a)
                    : "offline".equals(d.state) ? Ui.danger(a) : Ui.muted(a);
            top.addView(Ui.unreadDot(a, dotColor, false));
            top.addView(Ui.oneLine(Ui.label(a, d.label, 13.5f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
            top.addView(Ui.small(a, Labels.of(a, d.state)));
            row.addView(top);

            StringBuilder meta = new StringBuilder();
            if (!d.kind.isEmpty()) meta.append(d.kind);
            if (!d.platform.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(d.platform);
            if (d.cpuPct != null) meta.append(meta.length() > 0 ? " · " : "").append("CPU ").append(Math.round(d.cpuPct)).append("%");
            if (d.ramPct != null) meta.append(meta.length() > 0 ? " · " : "").append("RAM ").append(Math.round(d.ramPct)).append("%");
            if (d.runningJobs > 0) meta.append(" · ").append(d.runningJobs).append(" jobs");
            if (meta.length() > 0) {
                row.addView(Ui.oneLine(Ui.small(a, meta.toString())),
                        Ui.margins(a, Ui.MATCH, Ui.WRAP, 13, 2, 0, 0));
            }
            if (!UiModeStore.isSimpleMode(a, a.session)) {
                Ui.clickable(row, WorkspaceMenu.openClick(a, "#/execute/resources"));
            }
            list.addView(row);
            if (i < dev.items.size() - 1) list.addView(Ui.divider(a));
        }
        addBoundedScroll(host, list, MONITOR_SCROLL_MAX_DP);
    }

    private void renderDeviceGrid(LinearLayout host, HomePulseModel.DevicesSummary dev) {
        LinearLayout r1 = Ui.row(a);
        r1.addView(metricBox(R.string.pulse_dev_online, dev.online, Ui.ok(a), Ui.okSoft(a)),
                Ui.margins(a, 0, Ui.WRAP, 0, 2, 6, 4));
        ((LinearLayout.LayoutParams) r1.getChildAt(0).getLayoutParams()).weight = 1f;
        r1.addView(metricBox(R.string.pulse_dev_stale, dev.stale, Ui.warn(a), Ui.warnSoft(a)),
                Ui.margins(a, 0, Ui.WRAP, 0, 2, 0, 4));
        ((LinearLayout.LayoutParams) r1.getChildAt(1).getLayoutParams()).weight = 1f;
        host.addView(r1);

        LinearLayout r2 = Ui.row(a);
        r2.addView(metricBox(R.string.pulse_dev_offline, dev.offline, Ui.danger(a), Ui.dangerSoft(a)),
                Ui.margins(a, 0, Ui.WRAP, 0, 2, 6, 2));
        ((LinearLayout.LayoutParams) r2.getChildAt(0).getLayoutParams()).weight = 1f;
        r2.addView(metricBox(R.string.pulse_dev_workers, dev.workers, Ui.accent(a), Ui.accentSoft(a)),
                Ui.margins(a, 0, Ui.WRAP, 0, 2, 0, 2));
        ((LinearLayout.LayoutParams) r2.getChildAt(1).getLayoutParams()).weight = 1f;
        host.addView(r2);
    }

    private View metricBox(int labelRes, int count, int fg, int bg) {
        LinearLayout box = Ui.column(a);
        box.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        box.setBackground(Ui.rounded(count > 0 ? bg : Ui.codeBg(a), Ui.border(a), a, 8));
        box.addView(Ui.label(a, String.valueOf(count), 18f, count > 0 ? fg : Ui.muted(a), true));
        box.addView(Ui.oneLine(Ui.small(a, a.getString(labelRes))));
        if (!UiModeStore.isSimpleMode(a, a.session)) {
            Ui.clickable(box, WorkspaceMenu.openClick(a, "#/execute/resources"));
        }
        return box;
    }

    // ----------------------------------------- Bounded secondary vertical scroll

    private ScrollView addBoundedScroll(LinearLayout host, LinearLayout inner, int maxHeightDp) {
        BoundedMonitorScrollView scroller = new BoundedMonitorScrollView(a, Ui.dp(a, maxHeightDp));
        scroller.addView(inner, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        host.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));
        return scroller;
    }

    /**
     * Bounded-height vertical scroll container with persistent thin scrollbar when overflowing
     * and boundary-aware nested touch handoff back to the outer page {@link ScrollView}.
     */
    private static final class BoundedMonitorScrollView extends ScrollView {
        private final int maxHeightPx;
        private float lastY;

        BoundedMonitorScrollView(Context context, int maxHeightPx) {
            super(context);
            this.maxHeightPx = maxHeightPx;
            setVerticalScrollBarEnabled(true);
            setScrollBarStyle(View.SCROLLBARS_INSIDE_INSET);
            setScrollbarFadingEnabled(true);
            setVerticalFadingEdgeEnabled(true);
            setFadingEdgeLength(Ui.dp(context, 14));
            setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
            setPadding(0, 0, Ui.dp(context, 4), 0);
            setClipToPadding(false);
        }

        @Override
        protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
            int boundedHeight = MeasureSpec.makeMeasureSpec(maxHeightPx, MeasureSpec.AT_MOST);
            super.onMeasure(widthMeasureSpec, boundedHeight);
        }

        @Override
        protected void onLayout(boolean changed, int l, int t, int r, int b) {
            super.onLayout(changed, l, t, r, b);
            boolean scrollable = canScrollVertically(1) || canScrollVertically(-1);
            // Keep scrollbar visibly anchored when content overflows so the user knows more items exist.
            setScrollbarFadingEnabled(!scrollable);
            if (scrollable) {
                awakenScrollBars();
            }
        }

        @Override
        public boolean dispatchTouchEvent(MotionEvent ev) {
            ViewParent parent = getParent();
            if (parent != null) {
                int action = ev.getActionMasked();
                if (action == MotionEvent.ACTION_DOWN) {
                    lastY = ev.getY();
                    if (canScrollVertically(-1) || canScrollVertically(1)) {
                        parent.requestDisallowInterceptTouchEvent(true);
                    }
                } else if (action == MotionEvent.ACTION_MOVE) {
                    float dy = ev.getY() - lastY;
                    lastY = ev.getY();
                    boolean atTopPullingDown = dy > 0f && !canScrollVertically(-1);
                    boolean atBottomPullingUp = dy < 0f && !canScrollVertically(1);
                    if (atTopPullingDown || atBottomPullingUp) {
                        parent.requestDisallowInterceptTouchEvent(false);
                    } else if (canScrollVertically(-1) || canScrollVertically(1)) {
                        parent.requestDisallowInterceptTouchEvent(true);
                    }
                } else if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
                    parent.requestDisallowInterceptTouchEvent(false);
                }
            }
            return super.dispatchTouchEvent(ev);
        }
    }
}
