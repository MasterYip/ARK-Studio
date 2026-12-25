/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.AdaptiveLayout;
import com.masteryip.arkstudio.ui.AdaptiveWidth;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.ShimmerSkeletonView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;

/**
 * Lightweight standalone Unified Queue screen for Simple Mode (Default UI, T-0936 / T-0970).
 * Keeps users inside Default UI without leaking Advanced Mode tabs, showing a compact cluster
 * summary above the unified local + external-watch job queue.
 */
public final class SimpleQueueActivity extends BaseActivity {
    private static final long POLL_MS = 15_000L;
    private static final int[] CATEGORY_LABELS = {
        R.string.gpu_all_jobs,
        R.string.gpu_waiting_jobs,
        R.string.gpu_active_jobs,
        R.string.gpu_ended_jobs
    };

    private final Handler pollHandler = new Handler(Looper.getMainLooper());
    private final Runnable pollTick = this::onPollTick;

    private final Set<String> expandedJobs = new HashSet<>();
    private JSONObject latest;
    private int category;
    private int sourceFilter;
    private boolean gpuListCollapsed;
    private boolean queueListCollapsed;
    private boolean endedJobsExpanded;
    private int generation;
    private boolean resumed;
    private boolean fetching;
    private String refreshNotice = "";

    static Intent intent(Context c) {
        return new Intent(c, SimpleQueueActivity.class);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        if (state != null) {
            category = state.getInt("queueCategory", 0);
            sourceFilter = state.getInt("queueSource", 0);
            gpuListCollapsed = state.getBoolean("gpuListCollapsed", false);
            queueListCollapsed = state.getBoolean("queueListCollapsed", false);
            endedJobsExpanded = state.getBoolean("endedJobsExpanded", false);
            ArrayList<String> ids = state.getStringArrayList("queueExpanded");
            if (ids != null) expandedJobs.addAll(ids);
        }
        buildFrame(getString(R.string.gpu_queue), true);
        if (session != null && !session.projectName.isEmpty()) {
            setSubtitle("#" + session.projectName);
        }
        addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), v -> reload());
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        AdaptiveLayout.centerScrollContent(scroll, AdaptiveWidth.Column.GRID);
        showSkeleton();
        loadDashboard(true);
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putInt("queueCategory", category);
        out.putInt("queueSource", sourceFilter);
        out.putBoolean("gpuListCollapsed", gpuListCollapsed);
        out.putBoolean("queueListCollapsed", queueListCollapsed);
        out.putBoolean("endedJobsExpanded", endedJobsExpanded);
        out.putStringArrayList("queueExpanded", new ArrayList<>(expandedJobs));
    }

    @Override
    protected void onResume() {
        super.onResume();
        resumed = true;
        if (latest != null && !fetching) schedulePoll();
    }

    @Override
    protected void onPause() {
        resumed = false;
        pollHandler.removeCallbacks(pollTick);
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        pollHandler.removeCallbacksAndMessages(null);
        ++generation;
        super.onDestroy();
    }

    @Override
    protected void reload() {
        loadDashboard(true);
    }

    private void onPollTick() {
        if (resumed && !isFinishing() && !fetching) loadDashboard(false);
    }

    private static void clearViews(LinearLayout box) {
        while (box.getChildCount() > 0) box.removeViewAt(box.getChildCount() - 1);
    }

    private void schedulePoll() {
        pollHandler.removeCallbacks(pollTick);
        if (resumed && !isFinishing()) pollHandler.postDelayed(pollTick, POLL_MS);
    }

    private void showSkeleton() {
        clearViews(content);
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 24));
        content.addView(ShimmerSkeletonView.listRows(this, 5), Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void loadDashboard(boolean userInitiated) {
        if (session == null) return;
        final int gen = ++generation;
        fetching = true;
        pollHandler.removeCallbacks(pollTick);
        if (userInitiated && refresher != null) refresher.setRefreshing(true);
        ArkClient client = Accounts.client(session).withTimeouts(8000, 120000);
        Async.run(
                this,
                Async.getFresh(client, "/api/gpu/dashboard"),
                dash -> {
                    if (gen != generation || isFinishing()) return;
                    fetching = false;
                    refreshNotice = "";
                    latest = dash;
                    if (refresher != null) refresher.setRefreshing(false);
                    paint();
                    schedulePoll();
                },
                err -> {
                    if (gen != generation || isFinishing()) return;
                    fetching = false;
                    if (refresher != null) refresher.setRefreshing(false);
                    handleError(err);
                });
    }

    private void handleError(ApiException error) {
        if (latest != null && GpuDashboardModel.canKeepSnapshot(error)) {
            refreshNotice = getString(R.string.gpu_refresh_failed, error.getMessage());
            paint();
            schedulePoll();
            return;
        }
        latest = null;
        if (error.isSignedOut()) {
            signedOut();
            return;
        }
        clearViews(content);
        content.setPadding(Ui.dp(this, 14), Ui.dp(this, 14), Ui.dp(this, 14), Ui.dp(this, 24));
        content.addView(Ui.heading(this, getString(R.string.gpu_unavailable)));
        content.addView(Ui.body(this, error.getMessage()));
        Button retry = Ui.button(this, getString(R.string.retry), false, false);
        retry.setOnClickListener(v -> {
            showSkeleton();
            loadDashboard(true);
        });
        content.addView(retry, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 10, 0, 0));
    }

    private void paint() {
        if (latest == null) return;
        clearViews(content);
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        content.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 28));

        if (!refreshNotice.isEmpty()) {
            TextView warn = Ui.small(this, refreshNotice);
            warn.setTextColor(Ui.warn(this));
            warn.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 10), Ui.dp(this, 6));
            warn.setBackground(Ui.rounded(Ui.warnSoft(this), 0, this, 8));
            Ui.clickable(warn, v -> reload());
            content.addView(warn, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }

        JSONObject probe = latest.optJSONObject("probe");
        JSONArray servers = probe == null ? null : probe.optJSONArray("servers");
        JSONArray jobs = latest.optJSONArray("jobs");

        content.addView(buildClusterSummaryCard(servers, GpuDashboardModel.text(latest, "checked_at")),
                Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        boolean hasExt = GpuDashboardModel.hasExternalJobs(jobs);
        if (!hasExt) sourceFilter = GpuDashboardModel.SOURCE_ALL;

        content.addView(
                GpuQueueUi.buildCollapsibleSectionHeader(
                        this,
                        getString(R.string.gpu_queue),
                        GpuQueueUi.jobCountsSummary(this, jobs, sourceFilter),
                        queueListCollapsed,
                        () -> {
                            queueListCollapsed = !queueListCollapsed;
                            paint();
                        }),
                Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        if (!queueListCollapsed) {
            int[] counts = new int[CATEGORY_LABELS.length];
            for (JSONObject job : SessionThread.objects(jobs)) {
                if (!GpuDashboardModel.matchesSource(job, sourceFilter)) continue;
                counts[0]++;
                int cat = GpuDashboardModel.category(job);
                if (cat >= 1 && cat < counts.length) counts[cat]++;
            }
            int safeCat = category >= 0 && category < CATEGORY_LABELS.length ? category : 0;
            Button catBtn = Ui.button(this, getString(CATEGORY_LABELS[safeCat]) + " · " + counts[safeCat], false, false);
            catBtn.setOnClickListener(v -> {
                String[] opts = new String[CATEGORY_LABELS.length];
                for (int i = 0; i < CATEGORY_LABELS.length; i++) {
                    opts[i] = getString(CATEGORY_LABELS[i]) + " · " + counts[i];
                }
                ActionSheet.choose(this, R.string.gpu_queue, opts, safeCat, idx -> {
                    category = idx;
                    paint();
                });
            });

            if (hasExt) {
                LinearLayout filterRow = Ui.row(this);
                filterRow.addView(catBtn, Ui.margins(this, 0, Ui.WRAP, 0, 0, 6, 0));
                ((LinearLayout.LayoutParams) catBtn.getLayoutParams()).weight = 1f;
                Button srcBtn = GpuQueueUi.sourceFilterButton(this, jobs, sourceFilter, idx -> {
                    sourceFilter = idx;
                    paint();
                });
                filterRow.addView(srcBtn, Ui.lp(0, Ui.WRAP, 1f));
                content.addView(filterRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));
            } else {
                content.addView(catBtn, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));
            }

            GpuQueueUi.appendQueueJobs(
                    this,
                    content,
                    jobs,
                    sourceFilter,
                    safeCat,
                    expandedJobs,
                    endedJobsExpanded,
                    () -> {
                        endedJobsExpanded = !endedJobsExpanded;
                        paint();
                    },
                    true);
        }
        TextView note = Ui.small(this, getString(R.string.gpu_read_only_note));
        note.setPadding(Ui.dp(this, 2), Ui.dp(this, 10), Ui.dp(this, 2), 0);
        content.addView(note);
    }

    private View buildClusterSummaryCard(JSONArray servers, String checkedAt) {
        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 12));
        card.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));

        int totalServers = 0;
        int onlineServers = 0;
        int totalGpus = 0;
        for (JSONObject srv : SessionThread.objects(servers)) {
            totalServers++;
            if (srv.optBoolean("ok")) {
                onlineServers++;
                JSONArray gpus = srv.optJSONArray("gpus");
                if (gpus != null) totalGpus += gpus.length();
            }
        }

        LinearLayout head = Ui.row(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        String summaryText = totalServers == 0
                ? getString(R.string.gpu_no_servers)
                : getString(R.string.gpu_servers_heading)
                        + " · "
                        + getString(R.string.gpu_servers_summary, onlineServers, totalServers, totalGpus);
        LinearLayout titleCol = Ui.column(this);
        titleCol.addView(Ui.oneLine(Ui.label(this, summaryText, 13.5f,
                ZhihuReviewCardView.zhihuTitle(this), true)));
        if (!checkedAt.isEmpty() && totalServers > 0) {
            titleCol.addView(
                    Ui.oneLine(Ui.label(this, Fmt.ago(this, checkedAt), 11.5f,
                            ZhihuReviewCardView.zhihuMuted(this), false)),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        head.addView(titleCol, Ui.lp(0, Ui.WRAP, 1f));
        if (totalServers > 0) {
            head.addView(
                    GpuQueueUi.sectionTogglePill(this, gpuListCollapsed),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
            head.setContentDescription(
                    summaryText
                            + " "
                            + getString(
                                    gpuListCollapsed
                                            ? R.string.gpu_section_expand
                                            : R.string.gpu_section_collapse));
            Ui.clickable(head, v -> {
                gpuListCollapsed = !gpuListCollapsed;
                paint();
            });
        } else if (!checkedAt.isEmpty()) {
            head.addView(Ui.oneLine(Ui.label(this, Fmt.ago(this, checkedAt), 11.5f,
                    ZhihuReviewCardView.zhihuMuted(this), false)),
                    Ui.margins(this, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        }
        card.addView(head, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (gpuListCollapsed) return card;

        for (JSONObject srv : SessionThread.objects(servers)) {
            card.addView(Ui.divider(this), Ui.margins(this, Ui.MATCH, 1, 0, 7, 0, 7));
            LinearLayout row = Ui.row(this);
            row.setGravity(Gravity.CENTER_VERTICAL);
            String name = GpuDashboardModel.text(srv, "server");
            if (name.isEmpty()) name = GpuDashboardModel.text(srv, "host");
            row.addView(Ui.oneLine(Ui.label(this, name, 13f, Ui.text(this), true)),
                    Ui.lp(0, Ui.WRAP, 1f));
            boolean ok = srv.optBoolean("ok");
            if (ok) {
                JSONObject sys = srv.optJSONObject("system");
                double cpu = sys == null ? Double.NaN
                        : sys.optDouble("cpu_percent", sys.optDouble("cpu_load_pct"));
                JSONArray gpus = srv.optJSONArray("gpus");
                int gCount = gpus == null ? 0 : gpus.length();
                String stats = (Double.isFinite(cpu) ? String.format(Locale.ROOT, "CPU %.0f%%", cpu) : "")
                        + (gCount > 0 ? (Double.isFinite(cpu) ? " · " : "") + gCount + " GPU" : "");
                if (!stats.isEmpty()) {
                    row.addView(Ui.oneLine(Ui.label(this, stats, 11.5f, Ui.muted(this), false)),
                            Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));
                }
            }
            row.addView(Ui.chip(
                    this,
                    getString(ok ? R.string.gpu_online : R.string.gpu_offline),
                    ok ? Ui.ok(this) : Ui.danger(this),
                    ok ? Ui.okSoft(this) : Ui.dangerSoft(this)));
            card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        return card;
    }
}
