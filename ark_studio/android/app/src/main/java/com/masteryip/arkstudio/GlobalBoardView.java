/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.content.SharedPreferences;
import android.view.Gravity;
import android.view.View;
import android.widget.CheckBox;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * Global MyBoard ({@code #/myboard}) collapsible Project Command Cards consuming
 * {@code project.pulse} from {@code /api/me/board?fresh=1} (T-0257 Phase 3).
 */
final class GlobalBoardView {
    interface Callbacks {
        void onOpenItem(JSONObject project, JSONObject item, String kind);
        void onEnterProject(JSONObject project);
        void onFilterChanged(String kind, boolean unreadOnly);
    }

    private static final String PREFS = "myboard_folds";
    private static final String[] KINDS = {"", "decision", "review", "assigned", "reply", "session"};

    private final BaseActivity a;
    private final LinearLayout host;
    private final JSONObject board;
    private final Callbacks callbacks;
    private final SharedPreferences prefs;
    private final Set<String> runtimeExpanded = new HashSet<>();
    private final Map<String, String> projectKindFilter = new HashMap<>();

    private String globalKind;
    private boolean unreadOnly;

    GlobalBoardView(
            BaseActivity a,
            LinearLayout host,
            JSONObject board,
            String filterKind,
            boolean unreadOnly,
            Callbacks callbacks) {
        this.a = a;
        this.host = host;
        this.board = board;
        this.globalKind = filterKind == null ? "" : filterKind;
        this.unreadOnly = unreadOnly;
        this.callbacks = callbacks;
        this.prefs = a.getSharedPreferences(PREFS, 0);
        paint();
    }

    private static final class ProjectEntry {
        final JSONObject project;
        final String id;
        final String name;
        final HomePulseModel pulse;
        final List<MessageRow> allMessages;
        final int totalCount;
        final int newCount;

        ProjectEntry(JSONObject project, HomePulseModel pulse, List<MessageRow> allMessages, int newCount) {
            this.project = project;
            this.id = project.optString("id", "");
            this.name = project.optString("name", id);
            this.pulse = pulse;
            this.allMessages = allMessages;
            this.totalCount = allMessages.size();
            this.newCount = newCount;
        }
    }

    private static final class MessageRow {
        final String kind;
        final String kindLabel;
        final JSONObject item;
        final boolean isNew;

        MessageRow(String kind, String kindLabel, JSONObject item) {
            this.kind = kind;
            this.kindLabel = kindLabel;
            this.item = item;
            this.isNew = item.optBoolean("new", false);
        }
    }

    private void paint() {
        host.removeAllViews();
        if (board == null) return;

        String[] kindLabels = {
                a.getString(R.string.board_all),
                a.getString(R.string.label_decision),
                a.getString(R.string.review_title),
                a.getString(R.string.notify_ch_assigned),
                a.getString(R.string.home_replies),
                a.getString(R.string.nav_runs)
        };

        // Parse and retain projects with matching items OR active runtime (agents.running > 0 || gpu.running > 0)
        List<ProjectEntry> entries = new ArrayList<>();
        int grandNew = 0;
        boolean allowDoneUnread = com.masteryip.arkstudio.model.SimpleFeedModel.isBoardDoneUnreadEnabled(board);
        JSONArray projects = board.optJSONArray("projects");
        for (int i = 0; projects != null && i < projects.length(); i++) {
            JSONObject proj = projects.optJSONObject(i);
            if (proj == null) continue;
            String projId = proj.optString("id", "").trim();
            HomePulseModel pulse = HomePulseModel.parse(proj.optJSONObject("pulse"));
            JSONObject groups = proj.optJSONObject("groups");
            List<MessageRow> msgs = new ArrayList<>();
            int projNew = 0;
            if (groups != null) {
                for (int j = 1; j < KINDS.length; j++) {
                    String k = KINDS[j];
                    JSONArray items = groups.optJSONArray(k);
                    Set<String> seenRgReplies = "reply".equals(k) ? new LinkedHashSet<>() : null;
                    for (int m = 0; items != null && m < items.length(); m++) {
                        JSONObject item = items.optJSONObject(m);
                        if (item == null) continue;
                        if ("session".equals(k) && !allowDoneUnread) {
                            String st = item.optString("state", item.optString("status", ""))
                                    .trim().toLowerCase(java.util.Locale.ROOT);
                            if ("done".equals(st)) continue;
                        }
                        if (seenRgReplies != null) {
                            String rgDedup = com.masteryip.arkstudio.model.SimpleFeedModel
                                    .reviewGroupReplyDedupKeyForJson(projId, item);
                            if (!rgDedup.isEmpty() && !seenRgReplies.add(rgDedup)) continue;
                        }
                        if (item.optBoolean("new", false)) projNew++;
                        msgs.add(new MessageRow(k, kindLabels[j], item));
                    }
                }
            }
            boolean activeRuntime = pulse != null && pulse.hasActiveRuntime();
            if (msgs.isEmpty() && !activeRuntime) continue;
            grandNew += projNew;
            entries.add(new ProjectEntry(proj, pulse, msgs, projNew));
        }

        // Top summary + Fold All / Unfold All toolbar
        LinearLayout topBar = Ui.row(a);
        topBar.addView(Ui.label(a, a.getString(R.string.myboard_projects_count, entries.size()),
                14.5f, Ui.text(a), true), Ui.lp(0, Ui.WRAP, 1));
        if (grandNew > 0) {
            topBar.addView(Ui.chip(a, a.getString(R.string.badge_new_n, grandNew),
                    Ui.semUnread(a), Ui.semUnreadBg(a)));
        }
        if (entries.size() > 1) {
            Ui.IconButton unfoldAll = Ui.iconButton(a, R.drawable.ic_web_unfold, "",
                    a.getString(R.string.rs_unfold_all), false, false);
            unfoldAll.setOnClickListener(v -> setAllFolded(entries, false));
            topBar.addView(unfoldAll, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 2, 0));

            Ui.IconButton foldAll = Ui.iconButton(a, R.drawable.ic_web_fold, "",
                    a.getString(R.string.rs_fold_all), false, false);
            foldAll.setOnClickListener(v -> setAllFolded(entries, true));
            topBar.addView(foldAll);
        }
        host.addView(topBar, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));

        // Filter row: Unread-only checkbox + Kind filter button
        LinearLayout filters = Ui.row(a);
        CheckBox only = new CheckBox(a);
        only.setText(R.string.board_unread);
        only.setChecked(unreadOnly);
        only.setOnClickListener(v -> {
            unreadOnly = only.isChecked();
            callbacks.onFilterChanged(globalKind, unreadOnly);
            paint();
        });
        filters.addView(only, Ui.lp(0, Ui.WRAP, 1));

        int selected = Math.max(0, Arrays.asList(KINDS).indexOf(globalKind));
        android.widget.Button kindBtn = Ui.button(a, kindLabels[selected] + " ▾", false, false);
        kindBtn.setOnClickListener(v -> ActionSheet.choose(a, null, kindLabels, selected, which -> {
            globalKind = KINDS[which];
            projectKindFilter.clear();
            callbacks.onFilterChanged(globalKind, unreadOnly);
            paint();
        }));
        filters.addView(kindBtn);
        host.addView(filters, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        if (entries.isEmpty()) {
            host.addView(Ui.small(a, a.getString(R.string.shell_empty_inbox)));
            return;
        }

        int shownProjects = 0;
        for (ProjectEntry entry : entries) {
            List<MessageRow> filtered = filterMessages(entry);
            boolean activeRuntime = entry.pulse != null && entry.pulse.hasActiveRuntime();
            if (filtered.isEmpty() && !activeRuntime && (!globalKind.isEmpty() || unreadOnly)) {
                continue;
            }
            shownProjects++;
            host.addView(projectCard(entry, filtered));
        }
        if (shownProjects == 0) {
            host.addView(Ui.small(a, a.getString(R.string.shell_empty_inbox)));
        }
    }

    private List<MessageRow> filterMessages(ProjectEntry entry) {
        String activeKind = projectKindFilter.containsKey(entry.id)
                ? projectKindFilter.get(entry.id) : globalKind;
        List<MessageRow> out = new ArrayList<>();
        for (MessageRow m : entry.allMessages) {
            if (unreadOnly && !m.isNew
                    && !com.masteryip.arkstudio.model.AssistantNoticesModel.isKeptRaw(entry.id, m.item)) continue;
            if (activeKind != null && !activeKind.isEmpty() && !activeKind.equals(m.kind)) continue;
            out.add(m);
        }
        return out;
    }

    private View projectCard(ProjectEntry entry, List<MessageRow> messages) {
        boolean folded = isFolded(entry.id);
        LinearLayout card = Ui.card(a);
        card.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));

        // Header row: fold chevron, health badge, project name, unread/total pill, Enter project
        LinearLayout head = Ui.row(a);
        head.setMinimumHeight(Ui.dp(a, 44));

        TextView chevron = Ui.label(a, folded ? "▸" : "▾", 14, Ui.muted(a), true);
        chevron.setGravity(Gravity.CENTER);
        chevron.setMinimumWidth(Ui.dp(a, 28));
        chevron.setMinimumHeight(Ui.dp(a, 40));
        chevron.setContentDescription(a.getString(folded ? R.string.myboard_unfold : R.string.myboard_fold));
        Ui.clickable(chevron, v -> {
            setFolded(entry.id, !folded);
            paint();
        });
        head.addView(chevron);

        HomePulseModel.Health health = entry.pulse != null ? entry.pulse.health
                : (entry.totalCount > 0 ? HomePulseModel.Health.ATTENTION : HomePulseModel.Health.IDLE);
        head.addView(HomeCommandStrip.healthBadge(a, health));

        LinearLayout nameCol = Ui.row(a);
        if (entry.newCount > 0) {
            nameCol.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        }
        nameCol.addView(Ui.oneLine(Ui.label(a, entry.name, 15f, Ui.text(a), true)),
                Ui.lp(0, Ui.WRAP, 1));
        Ui.clickable(nameCol, v -> {
            setFolded(entry.id, !folded);
            paint();
        });
        ActionSheet.bindLongPress(nameCol, () -> ActionSheet.with(a)
                .pill(entry.id, Ui.muted(a), Ui.codeBg(a), true)
                .title(entry.name)
                .add(ActionSheet.Item.of("enter", a.getString(R.string.myboard_enter_project),
                        R.drawable.ic_web_external, 1, () -> callbacks.onEnterProject(entry.project)))
                .add(ActionSheet.Item.of("fold", a.getString(folded ? R.string.cm_unfold_project : R.string.cm_fold_project),
                        folded ? R.drawable.ic_web_unfold : R.drawable.ic_web_fold, 1, () -> {
                            setFolded(entry.id, !folded);
                            paint();
                        }))
                .add(ActionSheet.Item.of("copy_id", a.getString(R.string.cm_copy_project_id),
                        R.drawable.ic_web_copy, 2,
                        ActionSheet.copyAction(a, "Project ID", entry.id, a.getString(R.string.media_copied_ref, entry.id))))
                .show());
        head.addView(nameCol, Ui.lp(0, Ui.WRAP, 1));

        if (entry.totalCount > 0) {
            String ratio = entry.newCount > 0 && entry.newCount < entry.totalCount
                    ? (entry.newCount + "/" + entry.totalCount)
                    : String.valueOf(entry.newCount > 0 ? entry.newCount : entry.totalCount);
            head.addView(Ui.chip(a, ratio,
                    entry.newCount > 0 ? Ui.warn(a) : Ui.muted(a),
                    entry.newCount > 0 ? Ui.warnSoft(a) : Ui.codeBg(a)));
        }

        card.addView(head);

        // Secondary action line: runtime active chip + Enter project button
        LinearLayout subRow = Ui.row(a);
        if (entry.pulse != null && entry.pulse.hasActiveRuntime()) {
            subRow.addView(Ui.chip(a, "● " + a.getString(R.string.pulse_runtime_active),
                    Ui.ok(a), Ui.okSoft(a)));
        }
        subRow.addView(new View(a), Ui.lp(0, 1, 1));
        android.widget.Button enter = Ui.button(a, a.getString(R.string.myboard_enter_project) + " ›", true, false);
        enter.setOnClickListener(v -> callbacks.onEnterProject(entry.project));
        subRow.addView(enter);
        card.addView(subRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, folded ? 0 : 6));

        if (folded) return card;

        // Compact HomeCommandStrip action pills (when project.pulse is present)
        if (entry.pulse != null) {
            HomeCommandStrip strip = new HomeCommandStrip(a, entry.pulse, null, null, true, rawKind -> {
                String mapped = mapPillKind(rawKind);
                String cur = projectKindFilter.getOrDefault(entry.id, globalKind);
                if (mapped.equals(cur)) projectKindFilter.put(entry.id, "");
                else projectKindFilter.put(entry.id, mapped);
                paint();
            });
            card.addView(strip, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));

            // Expandable compact Agents / GPU runtime summary
            if (hasRuntimeSummary(entry.pulse)) {
                card.addView(runtimeSummaryBar(entry));
            }
        }

        // Message list (or active-runtime empty note)
        if (messages.isEmpty()) {
            card.addView(Ui.small(a, a.getString(
                    entry.pulse != null && entry.pulse.hasActiveRuntime()
                            ? R.string.myboard_no_messages_active
                            : R.string.shell_empty_inbox)),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 4, 2, 2));
        } else {
            card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 0, 4, 0, 4));
            for (int i = 0; i < messages.size(); i++) {
                MessageRow msg = messages.get(i);
                card.addView(messageRow(entry.project, msg));
                if (i < messages.size() - 1) card.addView(Ui.divider(a));
            }
        }
        return card;
    }

    private boolean hasRuntimeSummary(HomePulseModel p) {
        return p.agents.total > 0 || p.gpu.configured || p.gpu.running > 0 || p.gpu.queued > 0;
    }

    private View runtimeSummaryBar(ProjectEntry entry) {
        HomePulseModel p = entry.pulse;
        boolean expanded = runtimeExpanded.contains(entry.id);
        LinearLayout box = Ui.column(a);
        box.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
        box.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));

        LinearLayout bar = Ui.row(a);
        bar.setMinimumHeight(Ui.dp(a, 34));
        StringBuilder summary = new StringBuilder();
        summary.append(a.getString(R.string.pulse_kind_agent)).append(" ")
                .append(a.getString(R.string.pulse_agents_running, p.agents.running));
        if (p.agents.waiting > 0) {
            summary.append(" · ").append(a.getString(R.string.pulse_agents_waiting, p.agents.waiting));
        }
        if (p.gpu.configured || p.gpu.running > 0 || p.gpu.queued > 0) {
            summary.append("  |  GPU ")
                    .append(a.getString(R.string.pulse_gpu_summary_simple, p.gpu.running, p.gpu.queued));
        }
        bar.addView(Ui.oneLine(Ui.mediumLabel(a, summary.toString(), 12f, Ui.text(a))),
                Ui.lp(0, Ui.WRAP, 1));
        bar.addView(Ui.label(a, expanded ? "▾" : "▸", 13f, Ui.muted(a), true));
        Ui.clickable(bar, v -> {
            if (!runtimeExpanded.add(entry.id)) runtimeExpanded.remove(entry.id);
            paint();
        });
        box.addView(bar);

        if (expanded) {
            boolean dark = Ui.isDark(a);
            int agCap = Math.min(3, p.agents.items.size());
            for (int i = 0; i < agCap; i++) {
                HomePulseModel.AgentItem it = p.agents.items.get(i);
                LinearLayout row = Ui.row(a);
                row.setMinimumHeight(Ui.dp(a, 36));
                row.addView(Ui.unreadDot(a, HomePulseModel.seriesColor(it.colorIndex, dark), false));
                row.addView(Ui.oneLine(Ui.label(a, it.title, 12.5f, Ui.text(a), false)),
                        Ui.lp(0, Ui.WRAP, 1));
                String itAgo = Fmt.ago(a, it.lastAt);
                if (!itAgo.isEmpty()) {
                    row.addView(Ui.oneLine(Ui.label(a, itAgo, 11f, Ui.faint(a), false)),
                            Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));
                }
                row.addView(Ui.chip(a, RunActivity.statusLabel(a, it.state),
                        Ui.statusColor(a, it.state), Ui.statusSoft(a, it.state)));
                if (!it.id.isEmpty()) {
                    Runnable openRun = UiModeStore.isSimpleMode(a, a.session)
                            ? () -> SimpleFeedPage.openSessionDirectly(a, entry.id, entry.name, it.id, it.title)
                            : () -> a.openProjectDestination(entry.id, entry.name,
                                    RunActivity.intent(a, it.id, it.title, entry.id));
                    Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(openRun));
                    try {
                        JSONObject stub = new JSONObject()
                                .put("id", it.id)
                                .put("title", it.title)
                                .put("status", it.state);
                        ActionSheet.bindLongPress(row, () -> SessionMenu.showCrossProject(a, entry.project, stub, openRun, Links.reloadRun(a)));
                    } catch (org.json.JSONException ignored) {}
                }
                box.addView(row);
            }
            int gpuCap = Math.min(3, p.gpu.items.size());
            for (int i = 0; i < gpuCap; i++) {
                HomePulseModel.GpuJob job = p.gpu.items.get(i);
                LinearLayout row = Ui.row(a);
                row.setMinimumHeight(Ui.dp(a, 36));
                row.addView(Ui.oneLine(Ui.label(a, "GPU · " + job.name, 12.5f, Ui.text(a), false)),
                        Ui.lp(0, Ui.WRAP, 1));
                String jobAgo = Fmt.ago(a, job.updatedAt);
                if (!jobAgo.isEmpty()) {
                    row.addView(Ui.oneLine(Ui.label(a, jobAgo, 11f, Ui.faint(a), false)),
                            Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));
                }
                row.addView(Ui.chip(a, Labels.of(a, job.state),
                        Ui.statusColor(a, job.state), Ui.statusSoft(a, job.state)));
                Runnable openJob = () -> {
                    if (UiModeStore.isSimpleMode(a, a.session)) {
                        if (!job.taskRef.isEmpty()) {
                            a.startActivity(SimpleFeedDetailActivity.intentForUnit(
                                    a, entry.id, entry.name, job.taskRef, job.name, "task"));
                        }
                        return;
                    }
                    Intent dest = !job.taskRef.isEmpty()
                            ? TaskActivity.intent(a, job.taskRef)
                            : ShellActivity.intent(a, ShellActivity.TAB_GPU);
                    a.openProjectDestination(entry.id, entry.name, dest);
                };
                Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(openJob));
                ActionSheet.bindLongPress(row, () -> {
                    ActionSheet.Builder sheet = ActionSheet.with(a)
                            .pill(entry.name, Ui.accent(a), Ui.accentSoft(a), false)
                            .title(job.name);
                    sheet.add(ActionSheet.Item.of("open", a.getString(R.string.cm_open_in_project, entry.name),
                            R.drawable.ic_web_external, 1, openJob));
                    String copyVal = !job.taskRef.isEmpty() ? job.taskRef : job.name;
                    if (!copyVal.isEmpty()) {
                        sheet.add(ActionSheet.Item.of("copy", a.getString(R.string.cm_copy_id),
                                R.drawable.ic_web_copy, 2,
                                ActionSheet.copyAction(a, "GPU Job", copyVal, a.getString(R.string.media_copied_ref, copyVal))));
                    }
                    sheet.show();
                });
                box.addView(row);
            }
        }
        LinearLayout.LayoutParams lp = Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 4);
        box.setLayoutParams(lp);
        return box;
    }

    private View messageRow(JSONObject project, MessageRow msg) {
        LinearLayout row = Ui.column(a);
        row.setPadding(Ui.dp(a, 2), Ui.dp(a, 7), Ui.dp(a, 2), Ui.dp(a, 7));
        row.setMinimumHeight(Ui.dp(a, 44));

        String title = msg.item.optString("title",
                msg.item.optString("uid", msg.item.optString("id", "")));
        LinearLayout head = Ui.row(a);
        if (msg.isNew) head.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        head.addView(Ui.oneLine(Ui.label(a, title, 14f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
        String rowAgo = Fmt.updatedAgo(a, msg.item);
        if (!rowAgo.isEmpty()) {
            head.addView(Ui.oneLine(Ui.label(a, rowAgo, 11f, Ui.faint(a), false)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));
        }
        boolean byAssistant = "reply".equals(msg.kind)
                && com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(msg.item);
        head.addView(Ui.chip(a, byAssistant ? AssistantNoticesUi.badgeLabel(a, msg.isNew) : msg.kindLabel,
                msg.isNew ? Ui.warn(a) : Ui.muted(a),
                msg.isNew ? Ui.warnSoft(a) : Ui.codeBg(a)));
        row.addView(head);

        java.util.List<String> lines = com.masteryip.arkstudio.model.feed.FeedResearchLines.fromItem(msg.item);
        if (!lines.isEmpty()) {
            TextView linePill = FeedLinePill.card(a, lines, null);
            if (linePill != null) {
                row.addView(linePill, Ui.margins(a, Ui.WRAP, Ui.WRAP, msg.isNew ? 13 : 0, 3, 0, 0));
            }
        }

        String excerpt = msg.item.optString("excerpt",
                msg.item.optString("reason", msg.item.optString("body", "")));
        if (!excerpt.isEmpty()) {
            TextView sub = Ui.small(a, excerpt);
            sub.setMaxLines(2);
            sub.setEllipsize(android.text.TextUtils.TruncateAt.END);
            row.addView(sub, Ui.margins(a, Ui.MATCH, Ui.WRAP, msg.isNew ? 13 : 0, 2, 0, 0));
        }
        if (byAssistant) AssistantNoticesUi.attachGlobalBoardActions(a, row, project, msg.item, Links.reloadRun(a));
        Ui.clickable(row, v -> callbacks.onOpenItem(project, msg.item, msg.kind));
        ActionSheet.bindLongPress(row, () -> {
            Runnable openItem = () -> callbacks.onOpenItem(project, msg.item, msg.kind);
            String projId = project == null ? "" : project.optString("id", "");
            String projName = project == null ? "" : project.optString("name", projId);
            if ("session".equals(msg.kind)) {
                SessionMenu.showCrossProject(a, project, msg.item, openItem, Links.reloadRun(a));
            } else if ("review".equals(msg.kind) && (msg.item.optString("kind").contains("group")
                    || msg.item.optString("uid", "").toUpperCase(java.util.Locale.ROOT).startsWith("RG-"))) {
                NodeMenu.showForReviewGroup(a, projId, projName, msg.item, openItem, Links.reloadRun(a));
            } else if (UiModeStore.isSimpleMode(a, a.session)) {
                NodeMenu.showForProject(a, projId, projName, msg.item, true, openItem, null, Links.reloadRun(a));
            } else {
                NodeMenu.showCrossProject(a, project, msg.item, openItem, Links.reloadRun(a));
            }
        });
        return row;
    }

    private static String mapPillKind(String kind) {
        switch (kind == null ? "" : kind) {
            case "approval":
            case "acceptance":
                return "review";
            case "replies":
                return "reply";
            case "agent":
                return "session";
            default:
                return kind == null ? "" : kind;
        }
    }

    private boolean isFolded(String projectId) {
        return prefs.getBoolean("fold:" + projectId, false);
    }

    private void setFolded(String projectId, boolean folded) {
        prefs.edit().putBoolean("fold:" + projectId, folded).apply();
    }

    private void setAllFolded(List<ProjectEntry> entries, boolean folded) {
        SharedPreferences.Editor edit = prefs.edit();
        for (ProjectEntry e : entries) edit.putBoolean("fold:" + e.id, folded);
        edit.apply();
        paint();
    }
}
