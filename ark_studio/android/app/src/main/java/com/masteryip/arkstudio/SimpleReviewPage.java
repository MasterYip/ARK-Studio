/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.HorizontalStripScrollView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.Collections;
import java.util.List;
import java.util.Set;

/**
 * Simple Mode Tab 2 — "审阅 (Review)": focused Needs-You review queue rendered in authentic
 * Zhihu-style folded 3-line cards ({@link ZhihuReviewCardView}) for calm, rapid triage (T-0273).
 */
final class SimpleReviewPage extends ShellActivity.Page {
    private static final String[] REVIEW_PILLS = {
            SimpleFeedModel.FILTER_ALL,
            SimpleFeedModel.FILTER_ACCEPTANCE,
            SimpleFeedModel.FILTER_APPROVAL,
            SimpleFeedModel.FILTER_DECISION,
            SimpleFeedModel.FILTER_QUESTION
    };
    private static final int[] REVIEW_LABELS = {
            R.string.simple_filter_all,
            R.string.simple_filter_acceptance,
            R.string.simple_filter_approval,
            R.string.simple_filter_decision,
            R.string.simple_filter_question
    };

    private List<SimpleFeedModel.FeedItem> reviewItems = Collections.emptyList();
    private String selectedKind = SimpleFeedModel.FILTER_ALL;
    private boolean currentProjectOnly = false;
    private long seenMutationVersion = -1L;

    SimpleReviewPage(ShellActivity activity) {
        super(activity);
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.simple_nav_review);
    }

    @Override
    void show() {
        if (loaded && seenMutationVersion != SimpleFeedDetailActivity.mutationVersion) {
            load(false);
        }
        super.show();
    }

    @Override
    void invalidate() {
        super.invalidate();
        reviewItems = Collections.emptyList();
        seenMutationVersion = -1L;
    }

    @Override
    void load(boolean user) {
        final ArkClient api = a.api;
        final com.masteryip.arkstudio.data.AccountSession snapSession = a.session;
        final String curProjId = snapSession.projectId;
        final String curProjName = snapSession.projectName;

        if (!user) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peek(snapSession);
            if (warm != null && !loaded) {
                applySnapshot(warm, curProjId, curProjName);
                if (SimpleFeedCache.isFresh(snapSession)) {
                    rendered();
                    return;
                }
            }
        }

        fetch(() -> SimpleFeedCache.fetchParallel(api, snapSession, user, false, false),
                data -> {
                    applySnapshot(data, curProjId, curProjName);
                    rendered();
                }, this::failed);
    }

    private void applySnapshot(SimpleFeedCache.Snapshot data, String curProjId, String curProjName) {
        seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
        List<SimpleFeedModel.FeedItem> all =
                SimpleFeedPage.mergeBoardAndBootstrap(data.board, data.boot, curProjId, curProjName);
        reviewItems = SimpleFeedModel.filterReviewQueue(all, null);
        paint();
    }

    private void paint() {
        content.removeAllViews();
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        scroll.setClipToPadding(false);
        content.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        content.setPadding(0, 0, 0, Ui.dp(a, 36));

        Set<String> scope = currentProjectOnly && !a.session.projectId.isEmpty()
                ? Collections.singleton(a.session.projectId) : null;
        List<SimpleFeedModel.FeedItem> scoped =
                SimpleFeedModel.filter(reviewItems, scope, SimpleFeedModel.FILTER_ALL);

        int unreadCount = 0;
        for (SimpleFeedModel.FeedItem it : scoped) {
            if (it.unread) unreadCount++;
        }

        // Clean Zhihu white edge-to-edge header strip
        LinearLayout headerBox = Ui.column(a);
        headerBox.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        headerBox.setPadding(Ui.dp(a, 16), Ui.dp(a, 10), Ui.dp(a, 16), Ui.dp(a, 10));

        LinearLayout head = Ui.row(a);
        head.addView(Ui.label(a, a.getString(R.string.simple_review_count, scoped.size()),
                15f, ZhihuReviewCardView.zhihuTitle(a), true));
        if (unreadCount > 0) {
            head.addView(Ui.chip(a, a.getString(R.string.badge_new_n, unreadCount),
                    android.graphics.Color.WHITE, Ui.unreadBadge(a)), Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        }
        head.addView(new View(a), Ui.lp(0, 1, 1));
        TextView scopeToggle = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(currentProjectOnly
                        ? R.string.simple_review_current_project
                        : R.string.simple_review_all_projects),
                12.5f, ZhihuReviewCardView.zhihuBlue(a)));
        scopeToggle.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
        scopeToggle.setPadding(Ui.dp(a, 11), Ui.dp(a, 5), Ui.dp(a, 11), Ui.dp(a, 5));
        Ui.clickable(scopeToggle, v -> {
            currentProjectOnly = !currentProjectOnly;
            paint();
        });
        head.addView(scopeToggle);
        headerBox.addView(head, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        HorizontalStripScrollView scroller = new HorizontalStripScrollView(a);
        LinearLayout pills = Ui.row(a);
        for (int i = 0; i < REVIEW_PILLS.length; i++) {
            final String key = REVIEW_PILLS[i];
            int count = 0;
            for (SimpleFeedModel.FeedItem it : scoped) {
                if (SimpleFeedModel.matchesStatusPill(it, key)) count++;
            }
            boolean active = key.equals(selectedKind);
            TextView chip = Ui.oneLine(Ui.label(a,
                    a.getString(REVIEW_LABELS[i]) + (count > 0 ? " " + count : ""),
                    13f, active ? ZhihuReviewCardView.zhihuBlue(a) : ZhihuReviewCardView.zhihuMuted(a), active));
            chip.setGravity(Gravity.CENTER);
            chip.setMinHeight(Ui.dp(a, 32));
            chip.setPadding(Ui.dp(a, 12), Ui.dp(a, 5), Ui.dp(a, 12), Ui.dp(a, 5));
            chip.setBackground(Ui.rounded(
                    active ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a),
                    0, a, 999));
            Ui.clickable(chip, v -> {
                selectedKind = key;
                paint();
            });
            pills.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }
        scroller.addView(pills);
        headerBox.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));
        content.addView(headerBox, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        List<SimpleFeedModel.FeedItem> visible =
                SimpleFeedModel.filter(scoped, null, selectedKind);
        if (visible.isEmpty()) {
            LinearLayout empty = Ui.column(a);
            empty.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
            empty.setGravity(Gravity.CENTER_HORIZONTAL);
            empty.setPadding(Ui.dp(a, 24), Ui.dp(a, 36), Ui.dp(a, 24), Ui.dp(a, 36));
            TextView msg = Ui.body(a, a.getString(R.string.simple_review_empty));
            msg.setGravity(Gravity.CENTER);
            msg.setTextColor(ZhihuReviewCardView.zhihuMuted(a));
            empty.addView(msg);
            content.addView(empty);
            return;
        }
        for (SimpleFeedModel.FeedItem it : visible) {
            content.addView(ZhihuReviewCardView.create(a, it, () -> SimpleFeedPage.openFeedItem(a, it)));
        }
    }
}
