package com.masteryip.arkstudio;

import android.content.SharedPreferences;
import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;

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

    private final ShellActivity a;
    private final HomePulseModel pulse;
    private final SharedPreferences prefs;

    private int activeTab;
    private boolean collapsed;
    private String varAgents;
    private String varGpu;
    private String varDevices;

    HomeMonitorDeck(ShellActivity a, HomePulseModel pulse) {
        super(a);
        this.a = a;
        this.pulse = pulse;
        this.prefs = a.getSharedPreferences(PREFS, 0);
        this.activeTab = prefs.getInt(KEY_TAB, TAB_AGENTS);
        this.collapsed = prefs.getBoolean(KEY_COLLAPSED, false);
        this.varAgents = prefs.getString(KEY_VAR_AGENTS, "list");
        this.varGpu = prefs.getString(KEY_VAR_GPU, "queue-list");
        this.varDevices = prefs.getString(KEY_VAR_DEVICES, "device-list");
        setOrientation(VERTICAL);
        paint();
        if (pulse != null && a.session != null) {
            boolean allProj = UiModeStore.isBoardAllProjects(a, a.session);
            String scope = allProj
                    ? a.getString(R.string.picker_all_projects)
                    : (a.session.projectName.isEmpty() ? a.getString(R.string.simple_me_simple_board) : "#" + a.session.projectName);
            BoardWidgetProvider.pushPulse(a, pulse, scope);
        }
    }

    private void paint() {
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
        LinearLayout card = Ui.card(a);
        card.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));

        // Tab header row + collapse chevron
        LinearLayout tabRow = Ui.row(a);
        tabRow.addView(phoneTab(TAB_AGENTS, R.string.pulse_tab_agents,
                pulse.agents.running > 0 ? pulse.agents.running : pulse.agents.total,
                pulse.agents.errored > 0 ? Ui.danger(a)
                        : pulse.agents.waiting > 0 ? Ui.warn(a)
                        : pulse.agents.running > 0 ? Ui.ok(a) : Ui.muted(a)),
                Ui.lp(0, Ui.WRAP, 1));
        tabRow.addView(phoneTab(TAB_GPU, R.string.pulse_tab_gpu,
                pulse.gpu.running + pulse.gpu.queued,
                pulse.gpu.failed > 0 ? Ui.danger(a)
                        : pulse.gpu.running > 0 ? Ui.accent(a) : Ui.muted(a)),
                Ui.margins(a, 0, Ui.WRAP, 4, 0, 4, 0));
        ((LinearLayout.LayoutParams) tabRow.getChildAt(1).getLayoutParams()).weight = 1f;
        tabRow.addView(phoneTab(TAB_DEVICES, R.string.pulse_tab_devices,
                pulse.devices.online,
                pulse.devices.offline > 0 ? Ui.danger(a)
                        : pulse.devices.stale > 0 ? Ui.warn(a)
                        : pulse.devices.online > 0 ? Ui.ok(a) : Ui.muted(a)),
                Ui.lp(0, Ui.WRAP, 1));

        TextView foldBtn = Ui.label(a, collapsed ? "▸" : "▾", 14, Ui.muted(a), true);
        foldBtn.setGravity(Gravity.CENTER);
        foldBtn.setMinimumWidth(Ui.dp(a, 34));
        foldBtn.setMinimumHeight(Ui.dp(a, 38));
        foldBtn.setContentDescription(a.getString(collapsed ? R.string.myboard_unfold : R.string.myboard_fold));
        Ui.clickable(foldBtn, v -> {
            collapsed = !collapsed;
            prefs.edit().putBoolean(KEY_COLLAPSED, collapsed).apply();
            paint();
        });
        tabRow.addView(foldBtn, Ui.margins(a, Ui.dp(a, 34), Ui.dp(a, 38), 2, 0, 0, 0));
        card.addView(tabRow);

        if (!collapsed) {
            card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 0, 8, 0, 8));
            if (activeTab == TAB_AGENTS) {
                populateAgents(card, false);
            } else if (activeTab == TAB_GPU) {
                populateGpu(card, false);
            } else {
                populateDevices(card, false);
            }
        }
        addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private View phoneTab(int index, int labelRes, int count, int dotColor) {
        boolean active = !collapsed && activeTab == index;
        LinearLayout tab = Ui.row(a);
        tab.setGravity(Gravity.CENTER);
        tab.setMinimumHeight(Ui.dp(a, 38));
        tab.setPadding(Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6), Ui.dp(a, 4));
        tab.setBackground(Ui.rounded(active ? Ui.accentSoft(a) : Ui.codeBg(a),
                active ? Ui.accent(a) : Ui.border(a), a, 8));
        tab.addView(Ui.unreadDot(a, dotColor, false));
        TextView txt = Ui.oneLine(Ui.label(a, a.getString(labelRes) + " " + count, 12f,
                active ? Ui.color(a, R.color.ark_link) : Ui.text(a), active));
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
        if (threeCol) {
            row.addView(agCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, 8, 4));
            ((LinearLayout.LayoutParams) agCard.getLayoutParams()).weight = 1f;
            row.addView(gpuCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, 8, 4));
            ((LinearLayout.LayoutParams) gpuCard.getLayoutParams()).weight = 1f;
            row.addView(devCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, 0, 4));
            ((LinearLayout.LayoutParams) devCard.getLayoutParams()).weight = 1f;
            addView(row);
        } else {
            row.addView(agCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, 8, 4));
            ((LinearLayout.LayoutParams) agCard.getLayoutParams()).weight = 1f;
            row.addView(gpuCard, Ui.margins(a, 0, Ui.WRAP, 0, 4, 0, 4));
            ((LinearLayout.LayoutParams) gpuCard.getLayoutParams()).weight = 1f;
            addView(row);
            addView(devCard, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        }
    }

    // --------------------------------------------------------- Widget headers

    private void widgetHeader(LinearLayout host, int titleRes, String badgeText, int badgeFg, int badgeBg,
                              String[] varIds, int[] varLabels, String currentVar,
                              java.util.function.Consumer<String> onVar, Runnable onViewAll, boolean showTitle) {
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
        HorizontalScrollView scroll = new HorizontalScrollView(a);
        scroll.setHorizontalScrollBarEnabled(false);
        LinearLayout chips = Ui.row(a);
        for (int i = 0; i < varIds.length; i++) {
            final String id = varIds[i];
            boolean on = id.equals(currentVar);
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(varLabels[i]), 11.5f,
                    on ? Ui.color(a, R.color.ark_link) : Ui.muted(a), on));
            pill.setGravity(Gravity.CENTER);
            pill.setMinHeight(Ui.dp(a, 30));
            pill.setPadding(Ui.dp(a, 9), Ui.dp(a, 4), Ui.dp(a, 9), Ui.dp(a, 4));
            pill.setBackground(Ui.rounded(on ? Ui.accentSoft(a) : Ui.codeBg(a),
                    on ? Ui.accent(a) : Ui.border(a), a, 999));
            Ui.clickable(pill, v -> {
                if (!on) onVar.accept(id);
            });
            chips.addView(pill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        scroll.addView(chips);
        bar.addView(scroll, Ui.lp(0, Ui.WRAP, 1));
        if (!showTitle && onViewAll != null) {
            bar.addView(viewAllLink(onViewAll));
        }
        host.addView(bar, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
    }

    private View viewAllLink(Runnable action) {
        if (action == null) return new View(a);
        TextView link = Ui.oneLine(Ui.label(a, a.getString(R.string.pulse_view_all) + " ›",
                12f, Ui.accent(a), true));
        link.setGravity(Gravity.CENTER);
        link.setMinHeight(Ui.dp(a, 34));
        link.setPadding(Ui.dp(a, 6), 0, Ui.dp(a, 2), 0);
        Ui.clickable(link, v -> action.run());
        return link;
    }

    // -------------------------------------------------------------- Agents

    private void populateAgents(LinearLayout host, boolean showTitle) {
        HomePulseModel.AgentsSummary ag = pulse.agents;
        String badge = ag.running > 0 ? a.getString(R.string.pulse_agents_running, ag.running)
                : String.valueOf(ag.total);
        int fg = ag.errored > 0 ? Ui.danger(a) : ag.running > 0 ? Ui.ok(a) : Ui.muted(a);
        int bg = ag.errored > 0 ? Ui.dangerSoft(a) : ag.running > 0 ? Ui.okSoft(a) : Ui.codeBg(a);

        widgetHeader(host, R.string.pulse_tab_agents, badge, fg, bg,
                new String[]{"list", "token-curve", "timeline"},
                new int[]{R.string.pulse_var_agent_list, R.string.pulse_var_token_curve, R.string.pulse_var_timeline},
                varAgents,
                next -> { varAgents = next; prefs.edit().putString(KEY_VAR_AGENTS, next).apply(); paint(); },
                null,
                showTitle);

        // Status summary chips
        LinearLayout summary = Ui.row(a);
        if (ag.running > 0) summary.addView(Ui.chip(a, a.getString(R.string.pulse_agents_running, ag.running), Ui.ok(a), Ui.okSoft(a)));
        if (ag.waiting > 0) summary.addView(Ui.chip(a, a.getString(R.string.pulse_agents_waiting, ag.waiting), Ui.warn(a), Ui.warnSoft(a)));
        if (ag.errored > 0) summary.addView(Ui.chip(a, a.getString(R.string.pulse_agents_errored, ag.errored), Ui.danger(a), Ui.dangerSoft(a)));
        if (ag.stalled > 0) summary.addView(Ui.chip(a, a.getString(R.string.pulse_agents_stalled, ag.stalled), Ui.warn(a), Ui.warnSoft(a)));
        if (summary.getChildCount() > 0) {
            host.addView(summary, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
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
        List<HomePulseModel.AgentItem> items = pulse.agents.items;
        if (items.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_agents_empty)));
            return;
        }
        boolean dark = Ui.isDark(a);
        int cap = Math.min(4, items.size());
        for (int i = 0; i < cap; i++) {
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
                Runnable openSession = () -> a.startActivity(RunActivity.intent(a, it.id, it.title));
                Ui.clickable(row, v -> openSession.run());
                try {
                    org.json.JSONObject stub = new org.json.JSONObject()
                            .put("id", it.id)
                            .put("title", it.title)
                            .put("status", it.state);
                    com.masteryip.arkstudio.ui.ActionSheet.bindLongPress(row, () -> SessionMenu.show(
                            a, stub, null, true, openSession, a::reload, a::reload));
                } catch (org.json.JSONException ignored) {}
            }
            host.addView(row);
            if (i < cap - 1) host.addView(Ui.divider(a));
        }
    }

    private void renderAgentTokenCurve(LinearLayout host) {
        HomePulseModel.TokenSeries ts = pulse.tokenSeries;
        if (!ts.hasTraffic()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_token_empty)));
            return;
        }
        host.addView(Ui.small(a, a.getString(R.string.pulse_token_window,
                ts.windowMin, HomePulseModel.fmtTokens(ts.totalInWindow()))),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        host.addView(new TokenCurveView(a, ts), Ui.lp(Ui.MATCH, Ui.dp(a, 92)));

        boolean dark = Ui.isDark(a);
        int cap = Math.min(4, ts.sessions.size());
        for (int i = 0; i < cap; i++) {
            HomePulseModel.TokenSessionSeries s = ts.sessions.get(i);
            LinearLayout leg = Ui.row(a);
            leg.setMinimumHeight(Ui.dp(a, 34));
            leg.setPadding(Ui.dp(a, 2), Ui.dp(a, 3), Ui.dp(a, 2), Ui.dp(a, 3));
            leg.addView(Ui.unreadDot(a, HomePulseModel.seriesColor(s.colorIndex, dark), false));
            leg.addView(Ui.oneLine(Ui.label(a, s.title, 12.5f, Ui.text(a), false)),
                    Ui.lp(0, Ui.WRAP, 1));
            String suffix = HomePulseModel.fmtTokens(s.tokens1h);
            if (s.childSessions > 0) suffix += " · " + a.getString(R.string.pulse_agents_children, s.childSessions);
            leg.addView(Ui.label(a, suffix, 11.5f, Ui.muted(a), true));
            if (!s.id.isEmpty()) {
                Ui.clickable(leg, v -> a.startActivity(RunActivity.intent(a, s.id, s.title)));
            }
            host.addView(leg);
        }
    }

    private void renderAgentTimeline(LinearLayout host) {
        HomePulseModel.TokenSeries ts = pulse.tokenSeries;
        List<HomePulseModel.TokenSessionSeries> sessions = ts.sessions;
        if (sessions.isEmpty()) {
            renderAgentList(host);
            return;
        }
        boolean dark = Ui.isDark(a);
        int cap = Math.min(4, sessions.size());
        long[][] sampled = new long[cap][];
        long peak = 1L;
        for (int i = 0; i < cap; i++) {
            sampled[i] = HomePulseModel.downsampleBuckets(sessions.get(i).buckets, 18);
            for (long v : sampled[i]) {
                if (v > peak) peak = v;
            }
        }
        for (int i = 0; i < cap; i++) {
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
                Ui.clickable(lane, v -> a.startActivity(RunActivity.intent(a, s.id, s.title)));
            }
            host.addView(lane);
            if (i < cap - 1) host.addView(Ui.divider(a));
        }
    }

    // ---------------------------------------------------------------- GPU

    private void populateGpu(LinearLayout host, boolean showTitle) {
        HomePulseModel.GpuSummary gp = pulse.gpu;
        String badge = gp.freeGpus != null && gp.totalGpus != null
                ? gp.freeGpus + "/" + gp.totalGpus
                : String.valueOf(gp.running + gp.queued);
        int fg = gp.failed > 0 ? Ui.danger(a) : gp.running > 0 ? Ui.accent(a) : Ui.muted(a);
        int bg = gp.failed > 0 ? Ui.dangerSoft(a) : gp.running > 0 ? Ui.accentSoft(a) : Ui.codeBg(a);

        boolean simple = UiModeStore.isSimpleMode(a, a.session);
        widgetHeader(host, R.string.pulse_tab_gpu, badge, fg, bg,
                new String[]{"queue-list", "gpu-curve", "gpu-slots"},
                new int[]{R.string.pulse_var_gpu_list, R.string.pulse_var_gpu_curve, R.string.pulse_var_gpu_slots},
                varGpu,
                next -> { varGpu = next; prefs.edit().putString(KEY_VAR_GPU, next).apply(); paint(); },
                simple ? null : () -> a.select(ShellActivity.TAB_GPU),
                showTitle);

        if (!gp.configured && gp.servers.isEmpty() && gp.items.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_gpu_unconfigured)));
            return;
        }
        String summaryText = gp.freeGpus != null && gp.totalGpus != null
                ? a.getString(R.string.pulse_gpu_summary, gp.running, gp.queued, gp.freeGpus, gp.totalGpus)
                : a.getString(R.string.pulse_gpu_summary_simple, gp.running, gp.queued);
        host.addView(Ui.small(a, summaryText), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        if ("gpu-curve".equals(varGpu)) {
            renderGpuBars(host, gp);
        } else if ("gpu-slots".equals(varGpu)) {
            renderGpuSlots(host, gp);
        } else {
            renderGpuJobs(host, gp);
        }
    }

    private void renderGpuJobs(LinearLayout host, HomePulseModel.GpuSummary gp) {
        if (gp.items.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_gpu_no_jobs)));
            return;
        }
        int cap = Math.min(4, gp.items.size());
        for (int i = 0; i < cap; i++) {
            HomePulseModel.GpuJob job = gp.items.get(i);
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
            if (!job.taskRef.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(job.taskRef);
            String jobAgo = Fmt.ago(a, job.updatedAt);
            if (!jobAgo.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(jobAgo);
            if (!job.commandSummary.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(job.commandSummary);
            if (meta.length() > 0) {
                row.addView(Ui.oneLine(Ui.small(a, meta.toString())),
                        Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
            }
            Runnable openJob = () -> {
                if (UiModeStore.isSimpleMode(a, a.session)) {
                    if (!job.taskRef.isEmpty()) {
                        a.startActivity(SimpleFeedDetailActivity.intentForUnit(
                                a, a.session.projectId, a.session.projectName, job.taskRef, job.name, "task"));
                    }
                    return;
                }
                if (!job.taskRef.isEmpty()) ReviewUi.openUnit(a, job.taskRef, "task");
                else a.select(ShellActivity.TAB_GPU);
            };
            Ui.clickable(row, v -> openJob.run());
            com.masteryip.arkstudio.ui.ActionSheet.bindLongPress(row, () -> {
                if (!job.taskRef.isEmpty()) {
                    try {
                        org.json.JSONObject taskStub = new org.json.JSONObject()
                                .put("uid", job.taskRef)
                                .put("type", "task")
                                .put("title", job.name)
                                .put("status", job.state);
                        NodeMenu.showForProject(a, a.session.projectId, a.session.projectName,
                                taskStub, true, openJob, null, a::reload);
                        return;
                    } catch (org.json.JSONException ignored) {}
                }
                com.masteryip.arkstudio.ui.ActionSheet.Builder sheet = com.masteryip.arkstudio.ui.ActionSheet.with(a)
                        .title(job.name)
                        .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of("open", a.getString(R.string.open),
                                R.drawable.ic_web_external, 1, openJob));
                String copyVal = !job.taskRef.isEmpty() ? job.taskRef : job.name;
                if (!copyVal.isEmpty()) {
                    sheet.add(com.masteryip.arkstudio.ui.ActionSheet.Item.of("copy", a.getString(R.string.cm_copy_id),
                            R.drawable.ic_web_copy, 2, () -> {
                                com.masteryip.arkstudio.ui.ActionSheet.copyToClipboard(a, "GPU Job", copyVal);
                                a.toast(a.getString(R.string.cm_copied, copyVal));
                            }));
                }
                sheet.show();
            });
            host.addView(row);
            if (i < cap - 1) host.addView(Ui.divider(a));
        }
    }

    private void renderGpuBars(LinearLayout host, HomePulseModel.GpuSummary gp) {
        if (gp.servers.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_gpu_no_jobs)));
            return;
        }
        int cap = Math.min(4, gp.servers.size());
        for (int i = 0; i < cap; i++) {
            HomePulseModel.GpuServer srv = gp.servers.get(i);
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
            host.addView(box);
        }
    }

    private void renderGpuSlots(LinearLayout host, HomePulseModel.GpuSummary gp) {
        if (gp.servers.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_gpu_no_jobs)));
            return;
        }
        int cap = Math.min(3, gp.servers.size());
        for (int i = 0; i < cap; i++) {
            HomePulseModel.GpuServer srv = gp.servers.get(i);
            LinearLayout head = Ui.row(a);
            head.addView(Ui.oneLine(Ui.label(a, srv.name, 13f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
            head.addView(Ui.small(a, a.getString(R.string.pulse_gpu_slots_count,
                    srv.freeGpus, srv.totalGpus, srv.oursGpus)));
            host.addView(head, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));

            int perRow = 4;
            LinearLayout row = null;
            for (int j = 0; j < srv.slots.size(); j++) {
                if (j % perRow == 0) {
                    row = Ui.row(a);
                    host.addView(row);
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
    }

    // ------------------------------------------------------------- Devices

    private void populateDevices(LinearLayout host, boolean showTitle) {
        HomePulseModel.DevicesSummary dev = pulse.devices;
        String badge = dev.online + "/" + dev.total;
        int fg = dev.offline > 0 ? Ui.danger(a) : dev.stale > 0 ? Ui.warn(a) : Ui.ok(a);
        int bg = dev.offline > 0 ? Ui.dangerSoft(a) : dev.stale > 0 ? Ui.warnSoft(a) : Ui.okSoft(a);

        boolean simple = UiModeStore.isSimpleMode(a, a.session);
        widgetHeader(host, R.string.pulse_tab_devices, badge, fg, bg,
                new String[]{"device-list", "device-grid"},
                new int[]{R.string.pulse_var_dev_list, R.string.pulse_var_dev_grid},
                varDevices,
                next -> { varDevices = next; prefs.edit().putString(KEY_VAR_DEVICES, next).apply(); paint(); },
                simple ? null : () -> WorkspaceMenu.open(a, "#/execute/resources"),
                showTitle);

        if (dev.total == 0 && dev.items.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.pulse_dev_empty)));
            return;
        }
        host.addView(Ui.small(a, a.getString(R.string.pulse_dev_summary, dev.online, dev.stale, dev.offline)),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        if ("device-grid".equals(varDevices)) {
            renderDeviceGrid(host, dev);
        } else {
            renderDeviceList(host, dev);
        }
    }

    private void renderDeviceList(LinearLayout host, HomePulseModel.DevicesSummary dev) {
        int cap = Math.min(4, dev.items.size());
        for (int i = 0; i < cap; i++) {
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
                Ui.clickable(row, v -> WorkspaceMenu.open(a, "#/execute/resources"));
            }
            host.addView(row);
            if (i < cap - 1) host.addView(Ui.divider(a));
        }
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
            Ui.clickable(box, v -> WorkspaceMenu.open(a, "#/execute/resources"));
        }
        return box;
    }
}
