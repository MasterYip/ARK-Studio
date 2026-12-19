/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.LocalActivityManager;
import android.content.Intent;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.TabletSplit;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Tablet master-detail host for ShellActivity (T-0835): keeps the Home/Sessions list in a fixed
 * left pane and embeds the clicked detail/session activity in the right pane via the framework's
 * LocalActivityManager. Phones never construct this controller.
 */
final class TabletSplitController {
    private final ShellActivity shell;
    private final FrameLayout stage;
    private final int leftPx;
    private final LocalActivityManager activities;
    private final FrameLayout rightPane;
    private final View divider;
    private final String pendingId;
    private final Intent pendingIntent;
    private String rightId = "";
    private Intent rightIntent;
    private int lastTab = -1;

    private TabletSplitController(ShellActivity shell, FrameLayout stage, int leftPx, Bundle state) {
        this.shell = shell;
        this.stage = stage;
        this.leftPx = leftPx;
        this.activities = new LocalActivityManager(shell, false);
        activities.dispatchCreate(null);
        int index = shell.root.indexOfChild(stage);
        rootRemove(stage);
        LinearLayout row = Ui.row(shell);
        stage.setLayoutParams(new LinearLayout.LayoutParams(leftPx, Ui.MATCH));
        row.addView(stage);
        divider = new View(shell);
        divider.setBackgroundColor(Ui.border(shell));
        row.addView(divider, new LinearLayout.LayoutParams(1, Ui.MATCH));
        rightPane = new FrameLayout(shell);
        rightPane.setBackgroundColor(Ui.bg(shell));
        row.addView(rightPane, new LinearLayout.LayoutParams(0, Ui.MATCH, 1f));
        if (index < 0) index = shell.root.getChildCount();
        shell.root.addView(row, index, Ui.lp(Ui.MATCH, 0, 1f));
        String id = state == null ? "" : state.getString("split_right_id", "");
        Intent intent = state == null ? null : state.getParcelable("split_right_intent");
        pendingId = id == null ? "" : id;
        pendingIntent = intent;
        showPlaceholder();
    }

    private void rootRemove(View v) {
        if (v.getParent() instanceof ViewGroup) ((ViewGroup) v.getParent()).removeView(v);
    }

    static TabletSplitController attach(ShellActivity shell, FrameLayout stage, Bundle state) {
        int dp = shell.getResources().getConfiguration().screenWidthDp;
        if (!TabletSplit.isSplit(dp)) return null;
        try {
            return new TabletSplitController(shell, stage, Ui.dp(shell, TabletSplit.leftWidthDp(dp)), state);
        } catch (Throwable ignored) {
            return null;
        }
    }

    void onTabSelected(int index) {
        boolean listTab = TabletSplit.keepsListAndDetail(index == ShellActivity.SIMPLE_TAB_FEED,
                index == ShellActivity.SIMPLE_TAB_SESSIONS);
        if (lastTab != -1 && lastTab != index) closeRightPane();
        lastTab = index;
        if (listTab) {
            stage.getLayoutParams().width = leftPx;
            rightPane.setVisibility(View.VISIBLE);
            divider.setVisibility(View.VISIBLE);
            if (rightId.isEmpty()) showPlaceholder();
        } else {
            closeRightPane();
            stage.getLayoutParams().width = LinearLayout.LayoutParams.MATCH_PARENT;
            rightPane.setVisibility(View.GONE);
            divider.setVisibility(View.GONE);
        }
        stage.requestLayout();
    }

    void restoreRight() {
        if (!pendingId.isEmpty() && pendingIntent != null) open(pendingId, pendingIntent);
    }

    boolean open(String key, Intent intent) {
        if (key == null || key.isEmpty() || intent == null) return false;
        try {
            if (key.equals(rightId) && activities.getActivity(key) != null) {
                activities.dispatchResume();
                return true;
            }
            if (!rightId.isEmpty()) {
                try { activities.destroyActivity(rightId, true); } catch (Throwable ignored) {}
                rightId = "";
            }
            Window window = activities.startActivity(key, intent);
            if (window == null) return fallback(intent);
            View decor = window.getDecorView();
            rootRemove(decor);
            clearChildren(rightPane);
            rightPane.addView(decor, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            rightId = key;
            rightIntent = new Intent(intent);
            activities.dispatchResume();
            return true;
        } catch (Throwable ignored) {
            return fallback(intent);
        }
    }

    private boolean fallback(Intent intent) {
        try {
            if (!rightId.isEmpty()) { try { activities.destroyActivity(rightId, true); } catch (Throwable ignored) {} rightId = ""; }
        } catch (Throwable ignored) {}
        showPlaceholder();
        shell.startActivity(intent);
        return true;
    }

    void closeRightPane() {
        if (!rightId.isEmpty()) {
            try { activities.destroyActivity(rightId, true); } catch (Throwable ignored) {}
            rightId = "";
            rightIntent = null;
        }
        if (rightPane != null) showPlaceholder();
        try { activities.dispatchResume(); } catch (Throwable ignored) {}
    }

    boolean closeOnBack() {
        return TabletSplit.closesRightOnBack(true, !rightId.isEmpty()) && closeAndReturn();
    }

    private boolean closeAndReturn() {
        closeRightPane();
        return true;
    }

    void save(Bundle state) {
        if (state == null) return;
        state.putString("split_right_id", rightId);
        state.putParcelable("split_right_intent", rightIntent);
    }

    void release() {
        try { closeRightPane(); activities.dispatchDestroy(true); } catch (Throwable ignored) {}
        if (rightPane != null) clearChildren(rightPane);
    }

    private static void clearChildren(ViewGroup group) {
        while (group != null && group.getChildCount() > 0) group.removeViewAt(0);
    }

    private void showPlaceholder() {
        clearChildren(rightPane);
        LinearLayout box = Ui.column(shell);
        box.setGravity(Gravity.CENTER);
        box.setPadding(Ui.dp(shell, 24), Ui.dp(shell, 24), Ui.dp(shell, 24), Ui.dp(shell, 24));
        TextView title = Ui.label(shell, shell.getString(R.string.tablet_split_placeholder), 15f, Ui.text(shell), true);
        title.setGravity(Gravity.CENTER);
        box.addView(title, Ui.lp(Ui.MATCH, Ui.WRAP));
        TextView hint = Ui.small(shell, shell.getString(R.string.tablet_split_placeholder_hint));
        hint.setGravity(Gravity.CENTER);
        box.addView(hint, Ui.margins(shell, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        rightPane.addView(box, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH, Gravity.CENTER));
    }
}
