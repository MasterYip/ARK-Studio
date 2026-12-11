/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.BackGate;
import com.masteryip.arkstudio.model.BackNavigationPolicy;
import com.masteryip.arkstudio.platform.NavigationMode;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Cohesive controller for root-tab "back again to return to server list" behavior.
 *
 * <p>Detects whether the phone is currently in Back-key mode or edge-swipe gesture mode,
 * displays a non-blocking text-only floating hint pill on the first back action, and returns to
 * {@link MainActivity#serverList} (preserving the active sign-in) on the second back action
 * within {@link BackGate#WINDOW_MS}.
 */
final class BackToServerListController {
    private final BackGate gate = new BackGate();
    private FrameLayout hostStage;
    private TextView pill;
    private final Runnable hideTask = this::hide;

    boolean handle(BaseActivity activity) {
        if (activity == null || activity.isFinishing() || activity.isDestroyed()) return false;
        if (gate.press(System.currentTimeMillis())) {
            hide();
            activity.onLeaveToServerList();
            activity.startActivity(MainActivity.serverList(activity));
            activity.finish();
            return true;
        }
        showHint(activity, NavigationMode.detect(activity));
        return false;
    }

    void reset() {
        gate.reset();
        hide();
    }

    private void showHint(BaseActivity a, BackNavigationPolicy.Mode mode) {
        String prompt = NavigationMode.backToServerListPrompt(a, mode);
        FrameLayout stage = a.stage;
        if (stage == null) {
            a.toast(prompt);
            return;
        }
        if (pill == null) {
            boolean dark = Ui.isDark(a);
            int pillBg = dark ? 0xF2253244 : 0xEE18212F;
            int pillStroke = dark ? 0x33FFFFFF : 0x22FFFFFF;

            TextView label = Ui.mediumLabel(a, "", 13f, Color.WHITE);
            label.setGravity(Gravity.CENTER);
            label.setMaxLines(2);
            label.setClickable(false);
            label.setFocusable(false);
            label.setElevation(Ui.dp(a, 6));
            label.setPadding(Ui.dp(a, 16), Ui.dp(a, 9), Ui.dp(a, 16), Ui.dp(a, 9));
            label.setBackground(Ui.rounded(pillBg, pillStroke, a, 999));

            pill = label;
        }
        if (pill.getParent() != stage) {
            if (pill.getParent() instanceof ViewGroup) {
                ((ViewGroup) pill.getParent()).removeView(pill);
            }
            int bottomMarginDp = a.isWorkspaceFrame() ? 14 : 28;
            FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
            lp.setMargins(Ui.dp(a, 16), 0, Ui.dp(a, 16), Ui.dp(a, bottomMarginDp));
            stage.addView(pill, lp);
        }
        hostStage = stage;
        pill.setText(prompt);
        pill.setVisibility(View.VISIBLE);
        pill.bringToFront();
        pill.announceForAccessibility(prompt);
        stage.removeCallbacks(hideTask);
        stage.postDelayed(hideTask, BackGate.WINDOW_MS);
    }

    private void hide() {
        if (hostStage != null) {
            hostStage.removeCallbacks(hideTask);
        }
        if (pill != null) {
            pill.setVisibility(View.GONE);
        }
    }
}
