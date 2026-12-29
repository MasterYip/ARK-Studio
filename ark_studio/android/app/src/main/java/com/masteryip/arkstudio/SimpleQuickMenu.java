/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.res.ColorStateList;
import android.graphics.Color;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.CheckBox;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDelegate;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Set;

/**
 * Unified Simple Mode top-left {@code ≡} Quick-Settings & Scope Menu (T-0273 R12):
 * lets the user switch active project, multi-select which projects appear in the Home feed
 * with instant live updates, toggle feed layout / UI mode, and jump directly to Appearance
 * or full Workspace Settings.
 */
final class SimpleQuickMenu {
    private SimpleQuickMenu() {}

    static void show(ShellActivity a) {
        if (a == null || a.isFinishing() || a.isDestroyed() || a.session == null) return;

        WorkspaceSheet sheet = new WorkspaceSheet(a, R.string.simple_quick_menu_title);
        int screenHeightDp = a.getResources().getConfiguration().screenHeightDp;
        int maxHeightDp = screenHeightDp > 0
                ? Math.min(500, Math.round(screenHeightDp * 0.68f))
                : 500;
        final int maxHeightPx = Math.min(
                Ui.dp(a, maxHeightDp),
                (int) (a.getResources().getDisplayMetrics().heightPixels * 0.68f));

        ScrollView scroll = new ScrollView(a) {
            @Override
            protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
                super.onMeasure(
                        widthMeasureSpec,
                        MeasureSpec.makeMeasureSpec(maxHeightPx, MeasureSpec.AT_MOST));
            }
        };
        scroll.setVerticalScrollBarEnabled(true);
        scroll.setClipToPadding(false);

        LinearLayout container = Ui.column(a);
        container.setPadding(Ui.dp(a, 2), Ui.dp(a, 2), Ui.dp(a, 2), Ui.dp(a, 8));

        // -------------------------------- 1. 当前工作工程
        container.addView(sectionHeading(a, a.getString(R.string.simple_scope_current_project)),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 2, 2, 6));
        container.addView(buildCurrentProjectCard(a, sheet),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 14));

        // -------------------------------- 2. 首页工程筛选（可折叠）
        LinearLayout scopeHeader = Ui.row(a);
        scopeHeader.setGravity(Gravity.CENTER_VERTICAL);
        scopeHeader.addView(sectionHeading(a, a.getString(R.string.simple_scope_feed_projects)),
                Ui.lp(0, Ui.WRAP, 1f));

        TextView toggleAllChip = Ui.oneLine(Ui.label(a,
                a.getString(R.string.simple_scope_clear_all),
                12f, ZhihuReviewCardView.zhihuBlue(a), true));
        toggleAllChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
        toggleAllChip.setPadding(Ui.dp(a, 10), Ui.dp(a, 4f), Ui.dp(a, 10), Ui.dp(a, 4f));
        scopeHeader.addView(toggleAllChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        container.addView(scopeHeader, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 6));

        LinearLayout projectCard = roundedCard(a);
        container.addView(projectCard, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        final List<SimpleFeedModel.ProjectOption> projects = new ArrayList<>(resolveProjects(a));
        final List<SimpleFeedModel.FeedItem> allFeedItems = a.simpleFeedAllItems();
        final boolean[] scopeDirty = {false};
        final boolean[] projectsExpanded = {projects.size() <= 3};
        final Runnable[] renderAssigneesRef = new Runnable[1];
        Runnable syncScopeHeader = () -> {
            boolean allSelected = isAllProjectsSelected(a, projects);
            if (projects.isEmpty()) {
                toggleAllChip.setVisibility(View.GONE);
                return;
            }
            toggleAllChip.setVisibility(View.VISIBLE);
            if (allSelected) {
                toggleAllChip.setText(R.string.simple_scope_clear_all);
                toggleAllChip.setTextColor(ZhihuReviewCardView.zhihuMuted(a));
                toggleAllChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
            } else {
                toggleAllChip.setText(R.string.simple_scope_select_all);
                toggleAllChip.setTextColor(ZhihuReviewCardView.zhihuBlue(a));
                toggleAllChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
            }
        };
        final Runnable[] renderProjectListRef = new Runnable[1];
        renderProjectListRef[0] = () -> {
            populateCollapsibleProjects(a, projectCard, projects, projectsExpanded,
                    () -> {
                        scopeDirty[0] = true;
                        syncScopeHeader.run();
                        if (renderAssigneesRef[0] != null) renderAssigneesRef[0].run();
                    },
                    renderProjectListRef[0]);
            syncScopeHeader.run();
        };
        Ui.clickable(toggleAllChip, v -> {
            if (isAllProjectsSelected(a, projects)) {
                UiModeStore.hideAllFeedProjects(a, a.session, projects);
            } else {
                UiModeStore.clearHiddenFeedProjects(a, a.session);
            }
            scopeDirty[0] = true;
            renderProjectListRef[0].run();
            if (renderAssigneesRef[0] != null) renderAssigneesRef[0].run();
        });
        renderProjectListRef[0].run();
        // If cache was cold/partial (<= 1 project), hydrate the full multi-project list asynchronously
        // so the Quick Menu never stays stuck on only the current project.
        if (projects.size() <= 1 && a.api != null && a.session != null) {
            final com.masteryip.arkstudio.data.AccountSession snapSession = a.session;
            com.masteryip.arkstudio.ui.Async.run(a,
                    () -> SimpleFeedCache.fetchKnownProjects(a.api, snapSession),
                    fetched -> {
                        if (fetched == null || fetched.size() <= projects.size()) return;
                        if (a.isFinishing() || a.isDestroyed() || !projectCard.isAttachedToWindow()) return;
                        projects.clear();
                        projects.addAll(mergeWithCurrentProject(a, fetched));
                        if (projects.size() > 3) projectsExpanded[0] = false;
                        renderProjectListRef[0].run();
                        if (renderAssigneesRef[0] != null) renderAssigneesRef[0].run();
                    }, com.masteryip.arkstudio.ui.Async.ignoreErr());
        }

        // -------------------------------- 2b. 负责人筛选（可折叠，按已选工程实时联动计数）
        final String currentUser = a.session != null && a.session.user != null ? a.session.user : "";
        final String unassignedLabel = a.getString(R.string.label_assign);
        final List<SimpleFeedModel.AssigneeOption> initialAssignees = computeScopedAssignees(
                a, projects, allFeedItems, currentUser, unassignedLabel);
        if (!initialAssignees.isEmpty() || UiModeStore.hasActiveFeedAssigneeFilter(a, a.session)) {
            LinearLayout assigneeHeader = Ui.row(a);
            assigneeHeader.setGravity(Gravity.CENTER_VERTICAL);
            assigneeHeader.addView(sectionHeading(a, a.getString(R.string.simple_scope_assignees)),
                    Ui.lp(0, Ui.WRAP, 1f));

            TextView resetAssigneeChip = Ui.oneLine(Ui.label(a,
                    a.getString(R.string.simple_scope_reset),
                    12f, ZhihuReviewCardView.zhihuBlue(a), true));
            resetAssigneeChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
            resetAssigneeChip.setPadding(Ui.dp(a, 10), Ui.dp(a, 4f), Ui.dp(a, 10), Ui.dp(a, 4f));
            assigneeHeader.addView(resetAssigneeChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

            container.addView(assigneeHeader, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 6));

            LinearLayout assigneeCard = roundedCard(a);
            container.addView(assigneeCard, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

            final boolean[] assigneesExpanded = {
                    UiModeStore.hasActiveFeedAssigneeFilter(a, a.session) || initialAssignees.size() <= 3
            };
            Runnable syncAssigneeReset = () -> resetAssigneeChip.setVisibility(
                    UiModeStore.hasActiveFeedAssigneeFilter(a, a.session) ? View.VISIBLE : View.GONE);
            renderAssigneesRef[0] = () -> {
                List<SimpleFeedModel.AssigneeOption> liveAssignees = computeScopedAssignees(
                        a, projects, allFeedItems, currentUser, unassignedLabel);
                populateCollapsibleAssignees(a, assigneeCard, liveAssignees, assigneesExpanded,
                        () -> {
                            scopeDirty[0] = true;
                            syncAssigneeReset.run();
                        },
                        renderAssigneesRef[0]);
                syncAssigneeReset.run();
            };
            Ui.clickable(resetAssigneeChip, v -> {
                UiModeStore.clearSelectedFeedAssignees(a, a.session);
                scopeDirty[0] = true;
                renderAssigneesRef[0].run();
            });
            renderAssigneesRef[0].run();
        }

        sheet.setOnDismissListener(d -> {
            if (scopeDirty[0]) {
                a.notifySimpleScopeOrLayoutChanged();
            }
        });

        // -------------------------------- 3. 显示与模式
        container.addView(sectionHeading(a, a.getString(R.string.simple_quick_display)),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 6));
        container.addView(buildDisplayCard(a, sheet),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));

        scroll.addView(container, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        sheet.body.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));
        sheet.show();
    }

    private static View buildCurrentProjectCard(ShellActivity a, WorkspaceSheet sheet) {
        LinearLayout card = roundedCard(a);
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 14), Ui.dp(a, 12), Ui.dp(a, 12), Ui.dp(a, 12));

        boolean allProjects = UiModeStore.isAllProjectsScope(a, a.session);
        String projectName = a.session.projectName == null || a.session.projectName.trim().isEmpty()
                ? a.session.projectId
                : a.session.projectName.trim();
        String label = allProjects
                ? a.getString(R.string.picker_all_projects)
                : ("#" + projectName);
        TextView nameView = Ui.oneLine(Ui.label(a, label, 15f,
                ZhihuReviewCardView.zhihuTitle(a), true));
        nameView.setEllipsize(TextUtils.TruncateAt.END);
        row.addView(nameView, Ui.lp(0, Ui.WRAP, 1f));

        TextView switchPill = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.simple_me_switch_project) + " ›",
                12f, ZhihuReviewCardView.zhihuBlue(a)));
        switchPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
        switchPill.setPadding(Ui.dp(a, 10), Ui.dp(a, 4.5f), Ui.dp(a, 10), Ui.dp(a, 4.5f));
        row.addView(switchPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 10, 0, 0, 0));

        Ui.clickable(row, v -> {
            sheet.dismiss();
            a.openProjectSwitcher();
        });
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }

    private static boolean isAllProjectsSelected(ShellActivity a, List<SimpleFeedModel.ProjectOption> projects) {
        Set<String> hidden = UiModeStore.getHiddenFeedProjectIds(a, a.session);
        if (hidden == null || hidden.isEmpty()) return true;
        for (SimpleFeedModel.ProjectOption opt : projects) {
            if (opt != null && !opt.id.isEmpty() && hidden.contains(opt.id)) {
                return false;
            }
        }
        return true;
    }

    private static List<SimpleFeedModel.AssigneeOption> computeScopedAssignees(
            ShellActivity a,
            List<SimpleFeedModel.ProjectOption> projects,
            List<SimpleFeedModel.FeedItem> allFeedItems,
            String currentUser,
            String unassignedLabel) {
        Set<String> hidden = UiModeStore.getHiddenFeedProjectIds(a, a.session);
        Set<String> visibleProjIds = UiModeStore.resolveVisibleProjectIds(projects, hidden);
        int visibleCount = 0;
        for (SimpleFeedModel.ProjectOption opt : projects) {
            if (opt != null && !opt.id.isEmpty() && (hidden == null || !hidden.contains(opt.id))) {
                visibleCount++;
            }
        }
        boolean allHidden = !projects.isEmpty() && visibleCount == 0;
        String feedScope = UiModeStore.getFeedScope(a, a.session);
        List<SimpleFeedModel.AssigneeOption> scoped = new ArrayList<>(
                SimpleFeedModel.extractAssignees(
                        allFeedItems, visibleProjIds, allHidden, feedScope, currentUser, unassignedLabel));

        // Keep any currently checked assignee visible (with 0 items) so the user can always uncheck it
        Set<String> selected = UiModeStore.getSelectedFeedAssignees(a, a.session);
        if (!selected.isEmpty()) {
            java.util.Set<String> present = new java.util.LinkedHashSet<>();
            for (SimpleFeedModel.AssigneeOption opt : scoped) present.add(opt.key);
            java.util.Map<String, String> allLabels = new java.util.LinkedHashMap<>();
            for (SimpleFeedModel.AssigneeOption opt : SimpleFeedModel.extractAssignees(
                    allFeedItems, null, false, feedScope, currentUser, unassignedLabel)) {
                allLabels.putIfAbsent(opt.key, opt.label);
            }
            for (String selKey : selected) {
                if (!present.contains(selKey)) {
                    String lbl = SimpleFeedModel.UNASSIGNED_ASSIGNEE_KEY.equals(selKey)
                            ? unassignedLabel
                            : allLabels.getOrDefault(selKey, selKey);
                    scoped.add(new SimpleFeedModel.AssigneeOption(selKey, lbl, 0));
                }
            }
        }
        return scoped;
    }

    private static List<SimpleFeedModel.ProjectOption> resolveProjects(ShellActivity a) {
        List<SimpleFeedModel.ProjectOption> live = a.simpleFeedProjectOptions();
        List<SimpleFeedModel.ProjectOption> known = SimpleFeedCache.knownProjects(a.session);
        java.util.Map<String, SimpleFeedModel.ProjectOption> merged = new java.util.LinkedHashMap<>();
        if (live != null) {
            for (SimpleFeedModel.ProjectOption opt : live) {
                if (opt != null && !opt.id.isEmpty()) merged.put(opt.id, opt);
            }
        }
        if (known != null) {
            for (SimpleFeedModel.ProjectOption opt : known) {
                if (opt != null && !opt.id.isEmpty() && !merged.containsKey(opt.id)) {
                    merged.put(opt.id, opt);
                }
            }
        }
        return mergeWithCurrentProject(a, new ArrayList<>(merged.values()));
    }

    private static List<SimpleFeedModel.ProjectOption> mergeWithCurrentProject(
            ShellActivity a, List<SimpleFeedModel.ProjectOption> source) {
        List<SimpleFeedModel.ProjectOption> out = new ArrayList<>();
        boolean hasCur = false;
        String curId = (a != null && a.session != null && a.session.projectId != null)
                ? a.session.projectId : "";
        if (source != null) {
            for (SimpleFeedModel.ProjectOption opt : source) {
                if (opt == null || opt.id.isEmpty()) continue;
                out.add(opt);
                if (opt.id.equals(curId)) hasCur = true;
            }
        }
        if (!curId.isEmpty() && !hasCur) {
            out.add(new SimpleFeedModel.ProjectOption(
                    curId, a.session.projectName, 0, 0, 0));
        }
        return out;
    }

    private static void populateCollapsibleProjects(
            ShellActivity a,
            LinearLayout card,
            List<SimpleFeedModel.ProjectOption> projects,
            boolean[] expandedRef,
            Runnable onSelectionChanged,
            Runnable onToggleExpand) {
        card.removeAllViews();
        Set<String> hidden = UiModeStore.getHiddenFeedProjectIds(a, a.session);
        int totalCount = 0;
        int checkedCount = 0;
        for (SimpleFeedModel.ProjectOption opt : projects) {
            if (opt == null || opt.id.isEmpty()) continue;
            totalCount++;
            if (hidden == null || !hidden.contains(opt.id)) checkedCount++;
        }

        // Collapsible summary header row so long project lists never overwhelm the sheet
        final boolean hasSummary = totalCount > 2;
        if (hasSummary) {
            boolean expanded = expandedRef[0];
            String summaryText = checkedCount == totalCount
                    ? a.getString(R.string.simple_scope_projects_all_summary, totalCount)
                    : a.getString(R.string.simple_scope_projects_selected_summary, checkedCount, totalCount);
            card.addView(buildCollapsibleSummaryRow(a, summaryText, expanded,
                    toggleExpandAction(expandedRef, onToggleExpand)), Ui.lp(Ui.MATCH, Ui.WRAP));
            if (!expanded) return;
        }

        ColorStateList tint = checkBoxTint(a);
        for (int i = 0; i < projects.size(); i++) {
            final SimpleFeedModel.ProjectOption opt = projects.get(i);
            if (opt == null || opt.id.isEmpty()) continue;
            if (card.getChildCount() > 0) {
                card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 12, 0, 12, 0));
            }
            boolean checked = hidden == null || !hidden.contains(opt.id);

            LinearLayout row = Ui.row(a);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setPadding(Ui.dp(a, 8), Ui.dp(a, 7), Ui.dp(a, 12), Ui.dp(a, 7));

            CheckBox cb = new CheckBox(a);
            cb.setButtonTintList(tint);
            cb.setChecked(checked);
            row.addView(cb, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

            LinearLayout textCol = Ui.column(a);
            TextView nameTv = Ui.oneLine(Ui.mediumLabel(a, "#" + opt.name, 14f,
                    checked ? ZhihuReviewCardView.zhihuTitle(a) : ZhihuReviewCardView.zhihuMuted(a)));
            nameTv.setEllipsize(TextUtils.TruncateAt.END);
            textCol.addView(nameTv, Ui.lp(Ui.MATCH, Ui.WRAP));

            TextView subTv = Ui.oneLine(Ui.label(a,
                    a.getString(R.string.simple_me_project_summary, opt.itemCount, opt.runningAgents),
                    11.5f, ZhihuReviewCardView.zhihuMuted(a), false));
            subTv.setEllipsize(TextUtils.TruncateAt.END);
            textCol.addView(subTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 1, 0, 0));

            row.addView(textCol, Ui.lp(0, Ui.WRAP, 1f));

            bindCheckRow(row, cb, () -> {
                boolean nextChecked = cb.isChecked();
                nameTv.setTextColor(nextChecked
                        ? ZhihuReviewCardView.zhihuTitle(a)
                        : ZhihuReviewCardView.zhihuMuted(a));
                UiModeStore.setProjectVisibleInFeed(a, a.session, opt.id, nextChecked);
                if (onSelectionChanged != null) onSelectionChanged.run();
                if (hasSummary && onToggleExpand != null) onToggleExpand.run();
            });
            card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    private static void populateCollapsibleAssignees(
            ShellActivity a,
            LinearLayout card,
            List<SimpleFeedModel.AssigneeOption> assignees,
            boolean[] expandedRef,
            Runnable onSelectionChanged,
            Runnable onToggleExpand) {
        card.removeAllViews();
        Set<String> selected = UiModeStore.getSelectedFeedAssignees(a, a.session);
        boolean expanded = expandedRef[0];
        if (assignees.size() > 2) {
            String summaryText = selected.isEmpty()
                    ? a.getString(R.string.simple_scope_all_assignees)
                    : a.getString(R.string.simple_scope_selected_assignees, selected.size());
            card.addView(buildCollapsibleSummaryRow(a, summaryText, expanded,
                    toggleExpandAction(expandedRef, onToggleExpand)), Ui.lp(Ui.MATCH, Ui.WRAP));
            if (!expanded) return;
        }

        ColorStateList tint = checkBoxTint(a);
        for (int i = 0; i < assignees.size(); i++) {
            final SimpleFeedModel.AssigneeOption opt = assignees.get(i);
            if (opt == null || opt.key.isEmpty()) continue;
            if (card.getChildCount() > 0) {
                card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 12, 0, 12, 0));
            }
            boolean checked = selected.contains(opt.key);

            LinearLayout row = Ui.row(a);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setPadding(Ui.dp(a, 8), Ui.dp(a, 6.5f), Ui.dp(a, 12), Ui.dp(a, 6.5f));

            CheckBox cb = new CheckBox(a);
            cb.setButtonTintList(tint);
            cb.setChecked(checked);
            row.addView(cb, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

            TextView nameTv = Ui.oneLine(Ui.mediumLabel(a, opt.label, 14f,
                    checked || selected.isEmpty()
                            ? ZhihuReviewCardView.zhihuTitle(a)
                            : ZhihuReviewCardView.zhihuMuted(a)));
            nameTv.setEllipsize(TextUtils.TruncateAt.END);
            row.addView(nameTv, Ui.lp(0, Ui.WRAP, 1f));

            TextView countTv = Ui.oneLine(Ui.label(a,
                    a.getString(R.string.simple_scope_assignee_count, opt.count),
                    11.5f, ZhihuReviewCardView.zhihuMuted(a), false));
            row.addView(countTv, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

            bindCheckRow(row, cb, () -> {
                UiModeStore.toggleFeedAssignee(a, a.session, opt.key, cb.isChecked());
                if (onSelectionChanged != null) onSelectionChanged.run();
                if (onToggleExpand != null) onToggleExpand.run();
            });
            card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    private static Runnable toggleExpandAction(boolean[] expandedRef, Runnable onToggleExpand) {
        return () -> {
            expandedRef[0] = !expandedRef[0];
            if (onToggleExpand != null) onToggleExpand.run();
        };
    }

    private static void bindCheckRow(View row, CheckBox cb, Runnable applyChange) {
        cb.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(applyChange));
        Ui.clickable(row, v -> {
            cb.setChecked(!cb.isChecked());
            applyChange.run();
        });
    }

    private static View buildCollapsibleSummaryRow(
            ShellActivity a,
            String summaryText,
            boolean expanded,
            Runnable onTap) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 14), Ui.dp(a, 11), Ui.dp(a, 12), Ui.dp(a, 11));

        TextView summaryTv = Ui.oneLine(Ui.mediumLabel(a, summaryText, 13.5f,
                ZhihuReviewCardView.zhihuTitle(a)));
        row.addView(summaryTv, Ui.lp(0, Ui.WRAP, 1f));

        String cue = a.getString(expanded ? R.string.review_collapse : R.string.myboard_unfold)
                + (expanded ? " ▴" : " ▾");
        TextView cueTv = Ui.oneLine(Ui.mediumLabel(a, cue, 12f, ZhihuReviewCardView.zhihuBlue(a)));
        row.addView(cueTv, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(onTap));
        return row;
    }

    private static View buildDisplayCard(ShellActivity a, WorkspaceSheet sheet) {
        LinearLayout card = roundedCard(a);
        card.setPadding(Ui.dp(a, 12), Ui.dp(a, 2), Ui.dp(a, 12), Ui.dp(a, 2));

        // Row 0: 首页内容范围 (待处理 | 仅未读 | 全部节点) — default 待处理
        boolean initialWaterfall = UiModeStore.LAYOUT_WATERFALL.equals(
                UiModeStore.getFeedLayout(a, a.session));
        String initialScope = UiModeStore.getFeedScope(a, a.session);
        LinearLayout scopeRow = Ui.row(a);
        scopeRow.setGravity(Gravity.CENTER_VERTICAL);
        scopeRow.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));
        scopeRow.addView(Ui.label(a, a.getString(R.string.simple_feed_scope_label), 14f,
                ZhihuReviewCardView.zhihuTitle(a), false), Ui.lp(0, Ui.WRAP, 1f));

        LinearLayout scopeGroup = pillContainer(a);
        TextView pendingPill = createTogglePill(a, a.getString(R.string.simple_feed_scope_pending));
        TextView unreadPill = createTogglePill(a, a.getString(R.string.simple_feed_scope_unread));
        TextView allNodesPill = createTogglePill(a, a.getString(R.string.simple_feed_scope_all));
        styleTogglePill(a, pendingPill, UiModeStore.FEED_SCOPE_PENDING.equals(initialScope));
        styleTogglePill(a, unreadPill, UiModeStore.FEED_SCOPE_UNREAD.equals(initialScope));
        styleTogglePill(a, allNodesPill, UiModeStore.FEED_SCOPE_ALL.equals(initialScope));
        TextView[] scopePills = {pendingPill, unreadPill, allNodesPill};
        Ui.clickable(pendingPill, new QuickOp(QuickOp.SCOPE, a, sheet, UiModeStore.FEED_SCOPE_PENDING, scopePills, 0));
        Ui.clickable(unreadPill, new QuickOp(QuickOp.SCOPE, a, sheet, UiModeStore.FEED_SCOPE_UNREAD, scopePills, 1));
        Ui.clickable(allNodesPill, new QuickOp(QuickOp.SCOPE, a, sheet, UiModeStore.FEED_SCOPE_ALL, scopePills, 2));
        scopeGroup.addView(pendingPill);
        scopeGroup.addView(unreadPill);
        scopeGroup.addView(allNodesPill);
        scopeRow.addView(scopeGroup, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(scopeRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 1: 动态页布局 (阅读流 | 瀑布流)
        card.addView(Ui.divider(a));
        LinearLayout layoutRow = Ui.row(a);
        layoutRow.setGravity(Gravity.CENTER_VERTICAL);
        layoutRow.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));
        layoutRow.addView(Ui.label(a, a.getString(R.string.ui_mode_feed_layout), 14f,
                ZhihuReviewCardView.zhihuTitle(a), false), Ui.lp(0, Ui.WRAP, 1f));

        LinearLayout layoutGroup = pillContainer(a);
        TextView zhihuPill = createTogglePill(a, a.getString(R.string.simple_me_layout_zhihu_short));
        TextView waterfallPill = createTogglePill(a, a.getString(R.string.simple_me_layout_waterfall_short));
        styleTogglePill(a, zhihuPill, !initialWaterfall);
        styleTogglePill(a, waterfallPill, initialWaterfall);
        TextView[] layoutPills = {zhihuPill, waterfallPill};
        Ui.clickable(zhihuPill, new QuickOp(QuickOp.LAYOUT, a, sheet, UiModeStore.LAYOUT_ZHIHU, layoutPills, 0));
        Ui.clickable(waterfallPill, new QuickOp(QuickOp.LAYOUT, a, sheet, UiModeStore.LAYOUT_WATERFALL, layoutPills, 1));
        layoutGroup.addView(zhihuPill);
        layoutGroup.addView(waterfallPill);
        layoutRow.addView(layoutGroup, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(layoutRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 2: 使用模式 (默认 | 高级 | Web)
        card.addView(Ui.divider(a));
        LinearLayout modeRow = Ui.row(a);
        modeRow.setGravity(Gravity.CENTER_VERTICAL);
        modeRow.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));
        modeRow.addView(Ui.label(a, a.getString(R.string.ui_mode_label), 14f,
                ZhihuReviewCardView.zhihuTitle(a), false), Ui.lp(0, Ui.WRAP, 1f));

        LinearLayout modeGroup = pillContainer(a);
        TextView defaultPill = createTogglePill(a, a.getString(R.string.ui_mode_default));
        TextView advPill = createTogglePill(a, a.getString(R.string.ui_mode_advanced));
        TextView webPill = createTogglePill(a, a.getString(R.string.ui_mode_web));
        styleTogglePill(a, defaultPill, true);
        styleTogglePill(a, advPill, false);
        styleTogglePill(a, webPill, false);
        Ui.clickable(advPill, new QuickOp(QuickOp.EXP_MODE, a, sheet, null, null, UiModeStore.EXPERIENCE_ADVANCED));
        Ui.clickable(webPill, new QuickOp(QuickOp.EXP_MODE, a, sheet, null, null, UiModeStore.EXPERIENCE_WEB));
        modeGroup.addView(defaultPill);
        modeGroup.addView(advPill);
        modeGroup.addView(webPill);
        modeRow.addView(modeGroup, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(modeRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 3: 外观与主题 (device-local Light/Dark/System picker — stays in Simple Mode)
        addNavRow(a, card,
                a.getString(R.string.simple_me_appearance),
                currentThemeLabel(a),
                new QuickOp(QuickOp.THEME, a, sheet, null, null, 0));

        // Row 3b: 字体大小 (device-local Compact / Small / Standard / Large picker)
        addNavRow(a, card,
                a.getString(R.string.font_size_label),
                UiModeStore.fontSizeLabel(a, UiModeStore.getFontSize(a)),
                new QuickOp(QuickOp.FONT, a, sheet, null, null, 0));

        // Row 4: 常用设置 -> jumps to 「我的」 settings tab (only 「我的」 has 全部工作台设置)
        addNavRow(a, card,
                a.getString(R.string.simple_me_settings_heading),
                "",
                new QuickOp(QuickOp.ME_TAB, a, sheet, null, null, 0));

        return card;
    }

    private static void addNavRow(
            ShellActivity a,
            LinearLayout card,
            String label,
            String value,
            View.OnClickListener onClick) {
        card.addView(Ui.divider(a));
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 2), Ui.dp(a, 11), Ui.dp(a, 2), Ui.dp(a, 11));
        row.addView(Ui.label(a, label, 14f, ZhihuReviewCardView.zhihuTitle(a), false),
                Ui.lp(0, Ui.WRAP, 1f));
        if (value != null && !value.isEmpty()) {
            row.addView(Ui.oneLine(Ui.label(a, value, 12.5f,
                    ZhihuReviewCardView.zhihuMuted(a), false)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        }
        row.addView(Ui.label(a, "  ›", 18f, Ui.faint(a), false));
        Ui.clickable(row, onClick);
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private static LinearLayout pillContainer(ShellActivity a) {
        LinearLayout box = Ui.row(a);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        int pad = Ui.dp(a, 2.5f);
        box.setPadding(pad, pad, pad, pad);
        return box;
    }

    private static TextView createTogglePill(ShellActivity a, String text) {
        TextView btn = Ui.oneLine(Ui.label(a, text, 12f, ZhihuReviewCardView.zhihuMuted(a), false));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(a, 10), Ui.dp(a, 4.5f), Ui.dp(a, 10), Ui.dp(a, 4.5f));
        return btn;
    }

    private static void styleTogglePill(ShellActivity a, TextView btn, boolean active) {
        btn.setTextColor(active ? Color.WHITE : ZhihuReviewCardView.zhihuMuted(a));
        btn.setTypeface(active ? Ui.bold(a) : Ui.regular(a));
        btn.setBackground(active
                ? Ui.rounded(Ui.primaryBtn(a), 0, a, 999)
                : null);
    }

    private static TextView sectionHeading(ShellActivity a, String text) {
        return Ui.oneLine(Ui.mediumLabel(a, text, 12f, ZhihuReviewCardView.zhihuMuted(a)));
    }

    private static LinearLayout roundedCard(ShellActivity a) {
        LinearLayout card = Ui.column(a);
        card.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 12));
        return card;
    }

    private static ColorStateList checkBoxTint(ShellActivity a) {
        int[][] states = new int[][]{
                new int[]{android.R.attr.state_checked},
                new int[]{-android.R.attr.state_checked}
        };
        int[] colors = new int[]{
                ZhihuReviewCardView.zhihuBlue(a),
                ZhihuReviewCardView.zhihuMuted(a)
        };
        return new ColorStateList(states, colors);
    }

    private static String currentThemeLabel(ShellActivity a) {
        int mode = ThemeGuard.savedNightMode(a);
        if (mode == AppCompatDelegate.MODE_NIGHT_NO) return a.getString(R.string.prefs_light);
        if (mode == AppCompatDelegate.MODE_NIGHT_YES) return a.getString(R.string.prefs_dark);
        return a.getString(R.string.language_follow_system);
    }

    private static final class QuickOp implements View.OnClickListener {
        static final int SCOPE = 1, LAYOUT = 2, EXP_MODE = 3, THEME = 4, FONT = 5, ME_TAB = 6;
        final int kind, idx;
        final ShellActivity a;
        final WorkspaceSheet sheet;
        final String val;
        final TextView[] pills;

        QuickOp(int kind, ShellActivity a, WorkspaceSheet sheet, String val, TextView[] pills, int idx) {
            this.kind = kind;
            this.a = a;
            this.sheet = sheet;
            this.val = val;
            this.pills = pills;
            this.idx = idx;
        }

        @Override
        public void onClick(View v) {
            if (kind == SCOPE) {
                if (val.equals(UiModeStore.getFeedScope(a, a.session))) return;
                UiModeStore.setFeedScope(a, a.session, val);
                for (int i = 0; i < pills.length; i++) styleTogglePill(a, pills[i], i == idx);
                a.notifySimpleScopeOrLayoutChanged();
            } else if (kind == LAYOUT) {
                if (val.equals(UiModeStore.getFeedLayout(a, a.session))) return;
                UiModeStore.setFeedLayout(a, a.session, val);
                for (int i = 0; i < pills.length; i++) styleTogglePill(a, pills[i], i == idx);
                a.notifySimpleScopeOrLayoutChanged();
            } else if (kind == EXP_MODE) {
                sheet.dismiss();
                UiModeStore.applyExperienceModeChange(a, idx);
            } else if (kind == THEME) {
                sheet.dismiss();
                AppSettingsActivity.showLocalThemePicker(a);
            } else if (kind == FONT) {
                sheet.dismiss();
                UiModeStore.showFontSizePicker(a);
            } else if (kind == ME_TAB) {
                sheet.dismiss();
                a.select(ShellActivity.SIMPLE_TAB_ME);
            }
        }
    }
}
