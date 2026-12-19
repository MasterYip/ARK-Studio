/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.ReviewHistoryModel;
import com.masteryip.arkstudio.ui.HorizontalStripScrollView;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;

/** Cohesive UI pill and member-strip builders for {@link SimpleReviewHistoryActivity}. */
final class SimpleReviewHistoryUi {
    interface OnMemberClick {
        void onClick(ReviewHistoryModel.MemberInfo member);
    }

    private SimpleReviewHistoryUi() {}

    static TextView buildKindPill(Context ctx, String kind, boolean isReviewGroup) {
        if (isReviewGroup) {
            return pill(ctx, ctx.getString(R.string.simple_history_kind_review_group),
                    ZhihuReviewCardView.zhihuBlue(ctx),
                    ZhihuReviewCardView.zhihuBlueSoft(ctx));
        }
        boolean dark = Ui.isDark(ctx);
        String label;
        int fg;
        int bg;
        switch (kind == null ? "review" : kind) {
            case "decision":
                label = ctx.getString(R.string.simple_history_kind_decision);
                fg = dark ? 0xFFA78BFA : 0xFF7C3AED;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            case "assigned":
                label = ctx.getString(R.string.simple_history_kind_assigned);
                fg = dark ? 0xFF38BDF8 : 0xFF0284C7;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            case "mention":
                label = ctx.getString(R.string.simple_history_kind_mention);
                fg = dark ? 0xFFF472B6 : 0xFFDB2777;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            case "reply":
                label = ctx.getString(R.string.simple_history_kind_reply);
                fg = dark ? 0xFF34D399 : 0xFF059669;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            default:
                label = ctx.getString(R.string.simple_history_kind_review);
                fg = ZhihuReviewCardView.zhihuBlue(ctx);
                bg = ZhihuReviewCardView.zhihuBlueSoft(ctx);
                break;
        }
        return pill(ctx, label, fg, bg);
    }

    static TextView buildOutcomePill(Context ctx, String outcome, String reviewKind) {
        String label;
        int fg;
        int bg;
        switch (outcome == null ? "" : outcome) {
            case "accepted":
                boolean isApproval = "approval".equals(reviewKind);
                label = ctx.getString(isApproval
                        ? R.string.simple_history_outcome_approved
                        : R.string.simple_history_outcome_accepted);
                fg = Ui.ok(ctx);
                bg = Ui.okSoft(ctx);
                break;
            case "sent-back":
                label = ctx.getString(R.string.simple_history_outcome_sent_back);
                fg = Ui.warn(ctx);
                bg = Ui.warnSoft(ctx);
                break;
            case "partial":
                label = ctx.getString(R.string.simple_history_outcome_partial);
                fg = Ui.warn(ctx);
                bg = Ui.warnSoft(ctx);
                break;
            case "decided":
                label = ctx.getString(R.string.simple_history_outcome_decided);
                fg = ZhihuReviewCardView.zhihuBlue(ctx);
                bg = ZhihuReviewCardView.zhihuBlueSoft(ctx);
                break;
            case "dismissed":
                label = ctx.getString(R.string.simple_history_outcome_dismissed);
                fg = ZhihuReviewCardView.zhihuMuted(ctx);
                bg = ZhihuReviewCardView.zhihuPillBg(ctx);
                break;
            case "answered":
                label = ctx.getString(R.string.simple_history_outcome_answered);
                fg = ZhihuReviewCardView.zhihuBlue(ctx);
                bg = ZhihuReviewCardView.zhihuBlueSoft(ctx);
                break;
            case "resolved":
                label = ctx.getString(R.string.simple_history_outcome_resolved);
                fg = Ui.ok(ctx);
                bg = Ui.okSoft(ctx);
                break;
            case "done":
                label = ctx.getString(R.string.simple_history_outcome_done);
                fg = Ui.ok(ctx);
                bg = Ui.okSoft(ctx);
                break;
            case "read":
                label = ctx.getString(R.string.simple_history_outcome_read);
                fg = ZhihuReviewCardView.zhihuMuted(ctx);
                bg = ZhihuReviewCardView.zhihuPillBg(ctx);
                break;
            case "cleared":
                label = ctx.getString(R.string.simple_history_outcome_cleared);
                fg = ZhihuReviewCardView.zhihuMuted(ctx);
                bg = ZhihuReviewCardView.zhihuPillBg(ctx);
                break;
            default:
                label = Labels.of(ctx, outcome);
                fg = ZhihuReviewCardView.zhihuMuted(ctx);
                bg = ZhihuReviewCardView.zhihuPillBg(ctx);
                break;
        }
        return pill(ctx, label, fg, bg);
    }

    static View buildGroupMembersStrip(Context ctx, List<ReviewHistoryModel.MemberInfo> members, OnMemberClick onMemberClick) {
        HorizontalStripScrollView strip = new HorizontalStripScrollView(ctx);
        LinearLayout row = Ui.row(ctx);
        row.setPadding(0, Ui.dp(ctx, 6), 0, Ui.dp(ctx, 2));
        for (ReviewHistoryModel.MemberInfo m : members) {
            boolean warn = "sent-back".equals(m.outcome);
            boolean ok = "accepted".equals(m.outcome);
            String mark = warn ? " ↩" : (ok ? " ✓" : "");
            int fg = warn ? Ui.warn(ctx) : ZhihuReviewCardView.zhihuTitle(ctx);
            int bg = warn ? Ui.warnSoft(ctx) : ZhihuReviewCardView.zhihuPillBg(ctx);
            TextView mp = Ui.oneLine(Ui.mediumLabel(ctx, m.uid + mark, 11.5f, fg));
            mp.setBackground(Ui.rounded(bg, ZhihuReviewCardView.zhihuHairline(ctx), ctx, 999));
            mp.setPadding(Ui.dp(ctx, 9), Ui.dp(ctx, 3.5f), Ui.dp(ctx, 9), Ui.dp(ctx, 3.5f));
            Ui.clickable(mp, new MemberClick(onMemberClick, m));
            row.addView(mp, Ui.margins(ctx, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        strip.addView(row);
        return strip;
    }

    private static final class MemberClick implements View.OnClickListener {
        private final OnMemberClick handler;
        private final ReviewHistoryModel.MemberInfo member;

        MemberClick(OnMemberClick handler, ReviewHistoryModel.MemberInfo member) {
            this.handler = handler;
            this.member = member;
        }

        @Override
        public void onClick(View v) {
            if (handler != null) handler.onClick(member);
        }
    }

    private static TextView pill(Context ctx, String text, int fg, int bg) {
        TextView tv = Ui.oneLine(Ui.mediumLabel(ctx, text, 11f, fg));
        tv.setBackground(Ui.rounded(bg, 0, ctx, 999));
        tv.setPadding(Ui.dp(ctx, 7), Ui.dp(ctx, 2), Ui.dp(ctx, 7), Ui.dp(ctx, 2));
        return tv;
    }
}
