/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Typeface;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Set;
import java.util.function.IntConsumer;

/**
 * Shared native Queue job cards, external-watch badges, and filter controls (T-0936 / T-0952 / T-0970).
 */
final class GpuQueueUi {
    private static final int[] SOURCE_LABELS = {
        R.string.graph_all,
        R.string.gpu_filter_source_local,
        R.string.gpu_filter_source_external
    };

    private static final String[] DETAIL_KEYS = {
        "execution_mode", "provider", "external_id", "external_state", "status_detail",
        "created_at", "started_at", "ended_at", "pid", "cwd", "command",
        "gpu_count", "timeout_minutes", "min_free_memory_mb", "max_utilization_pct"
    };

    private GpuQueueUi() {}

    static Button sourceFilterButton(
            BaseActivity a, JSONArray jobs, int currentSource, IntConsumer onSelect) {
        int[] counts = new int[SOURCE_LABELS.length];
        for (JSONObject job : SessionThread.objects(jobs)) {
            counts[GpuDashboardModel.SOURCE_ALL]++;
            if (GpuDashboardModel.isExternalWatch(job)) {
                counts[GpuDashboardModel.SOURCE_EXTERNAL]++;
            } else {
                counts[GpuDashboardModel.SOURCE_LOCAL]++;
            }
        }
        int safe =
                currentSource >= 0 && currentSource < SOURCE_LABELS.length ? currentSource : 0;
        Button btn =
                Ui.button(a, a.getString(SOURCE_LABELS[safe]) + " · " + counts[safe], false, false);
        btn.setOnClickListener(
                v -> {
                    String[] opts = new String[SOURCE_LABELS.length];
                    for (int i = 0; i < SOURCE_LABELS.length; i++) {
                        opts[i] = a.getString(SOURCE_LABELS[i]) + " · " + counts[i];
                    }
                    ActionSheet.choose(a, R.string.gpu_filter_source, opts, safe, onSelect);
                });
        return btn;
    }

    static String jobCountsSummary(BaseActivity a, JSONArray jobs, int sourceFilter) {
        int running = 0;
        int queued = 0;
        int ended = 0;
        for (JSONObject job : SessionThread.objects(jobs)) {
            if (!GpuDashboardModel.matchesSource(job, sourceFilter)) continue;
            int cat = GpuDashboardModel.category(job);
            if (cat == GpuDashboardModel.CATEGORY_ACTIVE) running++;
            else if (cat == GpuDashboardModel.CATEGORY_WAITING) queued++;
            else ended++;
        }
        ArrayList<String> parts = new ArrayList<>();
        if (running > 0) parts.add(a.getString(R.string.gpu_count_running, running));
        if (queued > 0) parts.add(a.getString(R.string.gpu_count_queued, queued));
        if (ended > 0) parts.add(a.getString(R.string.gpu_count_completed, ended));
        return TextUtils.join(" · ", parts);
    }

    static TextView sectionTogglePill(BaseActivity a, boolean collapsed) {
        String label =
                (collapsed ? "▸ " : "▾ ")
                        + a.getString(
                                collapsed
                                        ? R.string.gpu_section_expand
                                        : R.string.gpu_section_collapse);
        TextView pill = Ui.oneLine(Ui.mediumLabel(a, label, 11.5f, Ui.accent(a)));
        pill.setPadding(Ui.dp(a, 8), Ui.dp(a, 3), Ui.dp(a, 8), Ui.dp(a, 3));
        pill.setBackground(
                collapsed
                        ? Ui.rounded(Ui.accentSoft(a), 0, a, 999)
                        : Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 999));
        return pill;
    }

    static View buildCollapsibleSectionHeader(
            BaseActivity a, String title, String summary, boolean collapsed, Runnable onToggle) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 12), Ui.dp(a, 9), Ui.dp(a, 10), Ui.dp(a, 9));
        row.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 10));

        LinearLayout titleCol = Ui.column(a);
        titleCol.addView(
                Ui.oneLine(
                        Ui.label(a, title, 14.5f, ZhihuReviewCardView.zhihuTitle(a), true)));
        if (summary != null && !summary.isEmpty()) {
            titleCol.addView(
                    Ui.oneLine(Ui.small(a, summary)),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        row.addView(titleCol, Ui.lp(0, Ui.WRAP, 1f));
        row.addView(
                sectionTogglePill(a, collapsed),
                Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        row.setContentDescription(
                title
                        + " "
                        + a.getString(
                                collapsed
                                        ? R.string.gpu_section_expand
                                        : R.string.gpu_section_collapse));
        Ui.clickable(row, v -> onToggle.run());
        return row;
    }

    static View buildEndedJobsToggleBar(
            BaseActivity a, int endedCount, boolean expanded, Runnable onToggle) {
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        bar.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 10));

        String header = a.getString(R.string.gpu_completed_jobs_header, endedCount);
        bar.addView(
                Ui.oneLine(
                        Ui.mediumLabel(
                                a,
                                (expanded ? "▾ " : "▸ ") + header,
                                13.5f,
                                ZhihuReviewCardView.zhihuTitle(a))),
                Ui.lp(0, Ui.WRAP, 1f));
        String action =
                a.getString(
                        expanded
                                ? R.string.gpu_section_collapse
                                : R.string.gpu_section_expand);
        bar.addView(
                Ui.oneLine(Ui.mediumLabel(a, action, 12f, Ui.accent(a))),
                Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        bar.setContentDescription(header + " " + action);
        Ui.clickable(bar, v -> onToggle.run());
        return bar;
    }

    static void appendQueueJobs(
            BaseActivity a,
            LinearLayout target,
            JSONArray jobs,
            int sourceFilter,
            int categoryFilter,
            Set<String> expandedJobs,
            boolean endedExpanded,
            Runnable onToggleEnded,
            boolean simpleMode) {
        GpuDashboardModel.PartitionedJobs part =
                GpuDashboardModel.partitionJobs(jobs, sourceFilter, categoryFilter);
        if (part.total() == 0) {
            target.addView(
                    Ui.small(a, a.getString(R.string.gpu_queue_empty)),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 4, 6, 4, 6));
            return;
        }
        for (JSONObject job : part.active) {
            target.addView(buildJobCard(a, job, expandedJobs, simpleMode));
        }
        if (!part.ended.isEmpty()) {
            if (GpuDashboardModel.shouldFoldEndedGroup(categoryFilter, part.ended.size())) {
                if (part.active.isEmpty()) {
                    target.addView(
                            Ui.small(a, a.getString(R.string.gpu_no_active_jobs)),
                            Ui.margins(a, Ui.MATCH, Ui.WRAP, 4, 4, 4, 6));
                }
                target.addView(
                        buildEndedJobsToggleBar(a, part.ended.size(), endedExpanded, onToggleEnded),
                        Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
                if (endedExpanded) {
                    for (JSONObject job : part.ended) {
                        target.addView(buildJobCard(a, job, expandedJobs, simpleMode));
                    }
                }
            } else {
                for (JSONObject job : part.ended) {
                    target.addView(buildJobCard(a, job, expandedJobs, simpleMode));
                }
            }
        }
    }

    static void bindExternalBadgesAndMeta(
            BaseActivity a, LinearLayout card, JSONObject job, ArrayList<String> meta) {
        if (!GpuDashboardModel.isExternalWatch(job)) return;
        LinearLayout badges = Ui.row(a);
        badges.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 2));
        String provider = GpuDashboardModel.providerLabel(job);
        if (!provider.isEmpty()) {
            View pChip = Ui.chip(a, provider, Ui.accent(a), Ui.accentSoft(a));
            badges.addView(pChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        View extChip =
                Ui.chip(
                        a,
                        a.getString(R.string.gpu_badge_external_watch),
                        Ui.warn(a),
                        Ui.codeBg(a));
        badges.addView(extChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        if (GpuDashboardModel.hasCallback(job)) {
            badges.addView(Ui.chip(a, "Webhook", Ui.ok(a), Ui.okSoft(a)));
        }
        card.addView(badges);

        String extSummary = GpuDashboardModel.externalSummary(job);
        if (!extSummary.isEmpty()) meta.add(extSummary);
        String detail = GpuDashboardModel.text(job, "status_detail").trim();
        if (!detail.isEmpty()) meta.add(detail);
    }

    static View buildJobCard(
            BaseActivity a, JSONObject job, Set<String> expandedJobs, boolean simpleMode) {
        LinearLayout card = Ui.card(a);
        String status = job.optString("status");
        LinearLayout row = Ui.row(a);
        row.addView(
                Ui.chip(
                        a,
                        Labels.of(a, status),
                        Ui.statusColor(a, status),
                        Ui.statusSoft(a, status)));
        String id = GpuDashboardModel.text(job, "id");
        String name = GpuDashboardModel.text(job, "job");
        String label = name.isEmpty() ? id : name;
        row.addView(Ui.label(a, label, 14, Ui.text(a), true), Ui.lp(0, Ui.WRAP, 1));
        card.addView(row);

        ArrayList<String> meta = new ArrayList<>();
        bindExternalBadgesAndMeta(a, card, job, meta);
        String server = GpuDashboardModel.text(job, "server");
        if (!server.isEmpty()) meta.add(server);
        JSONArray indices = job.optJSONArray("gpu_indices");
        if (indices != null && indices.length() > 0) {
            ArrayList<String> gpus = new ArrayList<>();
            for (int i = 0; i < indices.length(); i++) gpus.add(indices.optString(i));
            meta.add("GPU " + TextUtils.join(", ", gpus));
        }
        String owner = GpuDashboardModel.text(job, "owner");
        if (!owner.isEmpty()) meta.add(owner);
        String task = GpuDashboardModel.text(job, "task");
        if (!task.isEmpty()) meta.add(task);
        if (!meta.isEmpty()) card.addView(Ui.small(a, TextUtils.join(" · ", meta)));

        String session = GpuDashboardModel.text(job, "session");
        if (!session.isEmpty()) {
            Ui.clickable(card, Async.startClick(a, RunActivity.intent(a, session, label)));
        }
        if (id.isEmpty()) return card;
        Button toggle = Ui.button(a, "", false, false);
        card.addView(toggle, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        LinearLayout details = Ui.column(a);
        card.addView(details);
        bindJobDetails(a, job, toggle, details, expandedJobs, simpleMode);
        toggle.setOnClickListener(
                v -> {
                    if (!expandedJobs.remove(id)) expandedJobs.add(id);
                    bindJobDetails(a, job, toggle, details, expandedJobs, simpleMode);
                });
        return card;
    }

    private static void bindJobDetails(
            BaseActivity a,
            JSONObject job,
            Button toggle,
            LinearLayout details,
            Set<String> expandedJobs,
            boolean simpleMode) {
        String id = GpuDashboardModel.text(job, "id");
        boolean expanded = expandedJobs.contains(id);
        toggle.setText(expanded ? R.string.review_collapse : R.string.gpu_job_details);
        details.setVisibility(expanded ? View.VISIBLE : View.GONE);
        if (!expanded || details.getChildCount() > 0) return;
        details.addView(Ui.small(a, id));
        if (GpuDashboardModel.isExternalWatch(job)) {
            details.addView(Ui.small(a, a.getString(R.string.gpu_external_telemetry_note)));
        }
        for (String key : DETAIL_KEYS) {
            String value = GpuDashboardModel.text(job, key);
            if (!value.isEmpty()) {
                TextView fact = Ui.small(a, key + " · " + value);
                fact.setTextIsSelectable(true);
                details.addView(fact);
            }
        }
        if (!job.isNull("exit_code")) {
            details.addView(
                    Ui.small(a, a.getString(R.string.gpu_exit_code, job.optString("exit_code"))));
        }
        String error = GpuDashboardModel.text(job, "error");
        if (!error.isEmpty()) details.addView(Ui.label(a, error, 14, Ui.danger(a), false));
        details.addView(Ui.heading(a, a.getString(R.string.gpu_recent_output)));
        String tail = GpuDashboardModel.text(job, "log_tail");
        TextView output = Ui.small(a, tail.isEmpty() ? a.getString(R.string.gpu_no_output) : tail);
        if (!tail.isEmpty()) {
            output.setTypeface(Typeface.MONOSPACE);
            output.setTextIsSelectable(true);
        }
        details.addView(output);
        String log = GpuDashboardModel.output(job);
        if (!log.isEmpty()) {
            Button logs = Ui.button(a, a.getString(R.string.gpu_view_log), false, false);
            logs.setOnClickListener(v -> new SessionDialogs(a).message(id, log));
            details.addView(logs);
        }
        String task = GpuDashboardModel.text(job, "task");
        if (task.matches("(?:[A-Z]{1,6}-)?[0-9]+")) {
            Button open = Ui.button(a, a.getString(R.string.gpu_open_task, task), false, false);
            Intent target =
                    simpleMode && a.session != null
                            ? SimpleFeedDetailActivity.intentForUnit(
                                    a,
                                    a.session.projectId,
                                    a.session.projectName,
                                    task,
                                    task,
                                    task.startsWith("T-") ? "task" : "")
                            : (task.startsWith("T-")
                                    ? TaskActivity.intent(a, task)
                                    : NodeActivity.intent(a, task));
            open.setOnClickListener(Async.startClick(a, target));
            details.addView(open, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        String session = GpuDashboardModel.text(job, "session");
        if (!session.isEmpty()) {
            Button open = Ui.button(a, a.getString(R.string.gpu_open_session), false, false);
            open.setOnClickListener(
                    Async.startClick(
                            a, RunActivity.intent(a, session, GpuDashboardModel.text(job, "job"))));
            details.addView(open, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
    }
}
