/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.SessionFamilyModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.Set;
import java.util.function.Function;

/**
 * Shared collapsible child-session family renderer for Android session lists
 * ({@link SimpleMessagesPage}, {@link RunsPage}, {@link SessionRail}) aligned with D-0960.
 * Toggles child visibility in-place via lazy single-population with zero container rebuilds.
 */
final class SessionFamilyUi {
    private SessionFamilyUi() {}

    static View buildFamilyBlock(
            BaseActivity a,
            SessionFamilyModel.Family family,
            View parentRow,
            Set<String> expandedFamilyIds,
            SimpleFeedModel.MessageQueues queues,
            boolean flatZhihuStyle,
            Function<JSONObject, View> childRowBuilder) {
        if (family == null || !family.hasChildren()) return parentRow;

        LinearLayout block = Ui.column(a);
        if (flatZhihuStyle) block.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        block.addView(parentRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        final boolean[] isOpen = {expandedFamilyIds != null && expandedFamilyIds.contains(family.rootId)};
        final boolean[] populated = {false};

        LinearLayout toggleRow = Ui.row(a);
        toggleRow.setGravity(Gravity.CENTER_VERTICAL);
        toggleRow.setMinimumHeight(Ui.dp(a, 34));
        int stripBg = flatZhihuStyle ? ZhihuReviewCardView.zhihuPillBg(a) : Ui.color(a, R.color.ark_secondary_bg);
        toggleRow.setBackground(Ui.rounded(stripBg, 0, a, 8));
        toggleRow.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));

        TextView chevron = Ui.label(a, isOpen[0] ? "▾" : "▸", 12f,
                flatZhihuStyle ? ZhihuReviewCardView.zhihuMuted(a) : Ui.muted(a), true);
        toggleRow.addView(chevron, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

        if (family.runningChildCount > 0) {
            View activeDot = new View(a);
            GradientDrawable dotBg = new GradientDrawable();
            dotBg.setShape(GradientDrawable.OVAL);
            dotBg.setColor(Ui.semRunning(a));
            activeDot.setBackground(dotBg);
            int dotSz = Ui.dp(a, 6.5f);
            toggleRow.addView(activeDot, Ui.margins(a, dotSz, dotSz, 0, 0, 6, 0));
        }

        String labelText = formatToggleLabel(a, family.children.size(), family.runningChildCount);
        int labelColor = family.runningChildCount > 0
                ? (flatZhihuStyle ? ZhihuReviewCardView.zhihuTitle(a) : Ui.text(a))
                : (flatZhihuStyle ? ZhihuReviewCardView.zhihuMuted(a) : Ui.muted(a));
        toggleRow.addView(Ui.oneLine(Ui.mediumLabel(a, labelText, 12f, labelColor)), Ui.lp(0, Ui.WRAP, 1f));
        toggleRow.setContentDescription(labelText);

        int[] alerts = SessionFamilyModel.summarizeChildBadges(
                family,
                BadgeStore.get()::sessionUnseen,
                queues != null ? queues.sessionBoardState : null,
                queues != null ? queues.unseenDoneSessionIds : null);
        View collapsedAlertPill = buildAggregatedAlertPill(a, alerts);
        if (collapsedAlertPill != null) {
            collapsedAlertPill.setVisibility(isOpen[0] ? View.GONE : View.VISIBLE);
            toggleRow.addView(collapsedAlertPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        }

        int hInset = flatZhihuStyle ? 14 : 6;
        block.addView(toggleRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, hInset, flatZhihuStyle ? 0 : 4, hInset, flatZhihuStyle ? 8 : 6));

        LinearLayout childrenWrap = Ui.row(a);
        childrenWrap.setBaselineAligned(false);
        childrenWrap.setGravity(Gravity.TOP);
        childrenWrap.setVisibility(isOpen[0] ? View.VISIBLE : View.GONE);
        childrenWrap.setPadding(Ui.dp(a, flatZhihuStyle ? 18 : 10), 0, Ui.dp(a, flatZhihuStyle ? 0 : 4), Ui.dp(a, 6));

        View guideLine = new View(a);
        guideLine.setBackgroundColor(family.runningChildCount > 0 ? Ui.semRunning(a) : Ui.border(a));
        guideLine.setAlpha(family.runningChildCount > 0 ? 0.45f : 0.75f);
        childrenWrap.addView(guideLine, Ui.margins(a, Ui.dp(a, 2), Ui.MATCH, 0, 2, 10, 4));

        LinearLayout childList = Ui.column(a);
        childrenWrap.addView(childList, Ui.lp(0, Ui.WRAP, 1f));
        block.addView(childrenWrap, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (isOpen[0]) {
            populated[0] = true;
            populateChildren(a, childList, family, flatZhihuStyle, childRowBuilder);
        }

        Ui.clickable(toggleRow, v -> {
            isOpen[0] = !isOpen[0];
            if (expandedFamilyIds != null) {
                if (isOpen[0]) expandedFamilyIds.add(family.rootId);
                else expandedFamilyIds.remove(family.rootId);
            }
            if (isOpen[0] && !populated[0]) {
                populated[0] = true;
                populateChildren(a, childList, family, flatZhihuStyle, childRowBuilder);
            }
            chevron.setText(isOpen[0] ? "▾" : "▸");
            childrenWrap.setVisibility(isOpen[0] ? View.VISIBLE : View.GONE);
            if (collapsedAlertPill != null) {
                collapsedAlertPill.setVisibility(isOpen[0] ? View.GONE : View.VISIBLE);
            }
        });
        return block;
    }

    private static void populateChildren(
            BaseActivity a,
            LinearLayout childList,
            SessionFamilyModel.Family family,
            boolean flatZhihuStyle,
            Function<JSONObject, View> childRowBuilder) {
        for (int i = 0; i < family.children.size(); i++) {
            if (i > 0 && flatZhihuStyle) {
                View div = Ui.divider(a);
                div.setLayoutParams(new LinearLayout.LayoutParams(Ui.MATCH, Math.max(1, Ui.dp(a, 1) / 2)));
                childList.addView(div);
            }
            View childView = childRowBuilder.apply(family.children.get(i));
            if (childView != null) childList.addView(childView, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    static TextView relationBadgeView(BaseActivity a, int relation) {
        if (relation == SessionFamilyModel.REL_NONE) return null;
        int labelRes;
        int fg;
        int bg;
        if (relation == SessionFamilyModel.REL_SIDE_CHAT) {
            labelRes = R.string.sw_side_chat;
            fg = Ui.accent(a);
            bg = Ui.accentSoft(a);
        } else if (relation == SessionFamilyModel.REL_FORK) {
            labelRes = R.string.run_branch;
            fg = ZhihuReviewCardView.zhihuMuted(a);
            bg = ZhihuReviewCardView.zhihuPillBg(a);
        } else {
            labelRes = R.string.run_subagents;
            fg = ZhihuReviewCardView.zhihuBlue(a);
            bg = ZhihuReviewCardView.zhihuBlueSoft(a);
        }
        TextView badge = Ui.oneLine(Ui.mediumLabel(a, a.getString(labelRes), 10.5f, fg));
        badge.setBackground(Ui.rounded(bg, 0, a, 5));
        badge.setPadding(Ui.dp(a, 5.5f), Ui.dp(a, 1.5f), Ui.dp(a, 5.5f), Ui.dp(a, 1.5f));
        return badge;
    }

    static String formatToggleLabel(BaseActivity a, int totalChildren, int runningChildren) {
        String base = a.getString(R.string.session_family_toggle, totalChildren);
        if (runningChildren > 0) {
            return base + " · " + a.getString(R.string.pulse_agents_running, runningChildren);
        }
        return base;
    }

    private static View buildAggregatedAlertPill(BaseActivity a, int[] alerts) {
        if (!SessionFamilyModel.hasAnyAlert(alerts)) return null;
        String text;
        int fg;
        int bg;
        int pending = alerts[SessionFamilyModel.ALERT_PENDING];
        int errored = alerts[SessionFamilyModel.ALERT_ERRORED];
        int waiting = alerts[SessionFamilyModel.ALERT_WAITING];
        int unread = alerts[SessionFamilyModel.ALERT_UNREAD];
        if (pending > 0) {
            text = a.getString(R.string.approvals_pending, pending);
            fg = Ui.semOnUnread(a);
            bg = Ui.semUnreadSolid(a);
        } else if (errored > 0) {
            text = countLabel(a.getString(R.string.simple_msg_badge_error), errored);
            fg = Ui.semOnError(a);
            bg = Ui.semErrorSolid(a);
        } else if (waiting > 0) {
            text = countLabel(a.getString(R.string.simple_msg_waiting), waiting);
            fg = Ui.semOnWarn(a);
            bg = Ui.semWarnSolid(a);
        } else {
            text = countLabel(a.getString(R.string.simple_unread_badge), unread);
            fg = Ui.semOnUnread(a);
            bg = Ui.semUnreadSolid(a);
        }
        TextView pill = Ui.oneLine(Ui.label(a, text, 10f, fg, true));
        pill.setBackground(Ui.rounded(bg, 0, a, 999));
        pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 2), Ui.dp(a, 6.5f), Ui.dp(a, 2));
        return pill;
    }

    private static String countLabel(String label, int n) {
        return n > 1 ? label + " " + UnreadBadges.cap(n) : label;
    }
}
