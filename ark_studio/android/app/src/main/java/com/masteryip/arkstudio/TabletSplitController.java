/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Activity;
import android.app.LocalActivityManager;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Rect;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.Gravity;
import android.view.HapticFeedbackConstants;
import android.view.MotionEvent;
import android.view.TouchDelegate;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.ViewGroup;
import android.view.Window;
import android.widget.FrameLayout;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.ui.TabletSplit;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Tablet master-detail host for ShellActivity (T-0835 / T-0852): keeps single-pane full width when
 * there is no right-pane content, splits 50/50 by default with a draggable/persisted divider once a
 * detail/session opens, and forwards embedded child activity results and finish requests.
 */
final class TabletSplitController {
    private static final String PREF_FILE = "ark_ui";
    private static final String PREF_SPLIT_RATIO = "tablet_split_ratio_v1";
    private static final String STATE_RIGHT_ID = "split_right_id";
    private static final String STATE_RIGHT_INTENT = "split_right_intent";
    private static final String STATE_SPLIT_RATIO = "split_ratio";
    private static final long DOUBLE_TAP_MS = 400L;

    private final ShellActivity shell;
    private final FrameLayout stage;
    private final LinearLayout row;
    private final LocalActivityManager activities;
    private final FrameLayout rightPane;
    private final FrameLayout dividerHandle;
    private final View dividerLine;
    private final View dividerGrip;
    private final int dividerWidthPx;
    private final int touchExpandPx;
    private final int touchSlop;
    private final String pendingId;
    private final Intent pendingIntent;

    private String rightId = "";
    private Intent rightIntent;
    private String pendingResultKey = "";
    private int pendingResultCode = -1;
    private int lastTab = -1;
    private boolean listTab = false;
    private float splitRatio;
    private float dragStartRawX;
    private int dragStartLeftPx;
    private boolean dragging;
    private long lastTapUpMs;

    private TabletSplitController(ShellActivity shell, FrameLayout stage, Bundle state) {
        this.shell = shell;
        this.stage = stage;
        this.dividerWidthPx = Ui.dp(shell, 12);
        this.touchExpandPx = Ui.dp(shell, 8);
        this.touchSlop = ViewConfiguration.get(shell).getScaledTouchSlop();
        this.splitRatio = loadInitialRatio(state);
        this.activities = new LocalActivityManager(shell, false);
        activities.dispatchCreate(null);

        int index = shell.root.indexOfChild(stage);
        rootRemove(stage);
        row = Ui.row(shell);
        stage.setLayoutParams(new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, Ui.MATCH));
        row.addView(stage);

        dividerHandle = new FrameLayout(shell);
        dividerHandle.setContentDescription(shell.getString(R.string.tablet_split_divider_desc));
        dividerHandle.setBackgroundColor(Ui.bg(shell));
        dividerLine = new View(shell);
        dividerLine.setBackgroundColor(Ui.border(shell));
        dividerHandle.addView(dividerLine,
                new FrameLayout.LayoutParams(Math.max(1, Ui.hairline(shell)), Ui.MATCH, Gravity.CENTER_HORIZONTAL));
        dividerGrip = new View(shell);
        applyGripStyle(false);
        dividerHandle.addView(dividerGrip,
                new FrameLayout.LayoutParams(Ui.dp(shell, 3), Ui.dp(shell, 36), Gravity.CENTER));
        dividerHandle.setVisibility(View.GONE);
        bindDividerDrag();
        row.addView(dividerHandle, new LinearLayout.LayoutParams(dividerWidthPx, Ui.MATCH));

        rightPane = new FrameLayout(shell);
        rightPane.setBackgroundColor(Ui.bg(shell));
        rightPane.setVisibility(View.GONE);
        row.addView(rightPane, new LinearLayout.LayoutParams(0, Ui.MATCH, 1f));

        row.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> {
            if (r - l != or - ol) {
                row.post(this::applyLayout);
            } else if (!dragging) {
                updateDividerTouchDelegate();
            }
        });

        if (index < 0) index = shell.root.getChildCount();
        shell.root.addView(row, index, Ui.lp(Ui.MATCH, 0, 1f));

        String id = state == null ? "" : state.getString(STATE_RIGHT_ID, "");
        Intent intent = state == null ? null : state.getParcelable(STATE_RIGHT_INTENT);
        pendingId = id == null ? "" : id;
        pendingIntent = intent;
        applyLayout();
    }

    private float loadInitialRatio(Bundle state) {
        int dp = windowDp();
        if (state != null && state.containsKey(STATE_SPLIT_RATIO)) {
            return TabletSplit.clampRatio(state.getFloat(STATE_SPLIT_RATIO, TabletSplit.DEFAULT_RATIO), dp);
        }
        SharedPreferences prefs = shell.getSharedPreferences(PREF_FILE, Activity.MODE_PRIVATE);
        float saved = prefs.getFloat(PREF_SPLIT_RATIO, TabletSplit.DEFAULT_RATIO);
        return TabletSplit.clampRatio(saved, dp);
    }

    private void persistRatio() {
        shell.getSharedPreferences(PREF_FILE, Activity.MODE_PRIVATE)
                .edit()
                .putFloat(PREF_SPLIT_RATIO, splitRatio)
                .apply();
    }

    private int windowDp() {
        float d = shell.getResources().getDisplayMetrics().density;
        int rowW = row != null ? row.getWidth() : 0;
        if (rowW > 0 && d > 0f) return Math.round(rowW / d);
        return shell.getResources().getConfiguration().screenWidthDp;
    }

    private void applyGripStyle(boolean active) {
        int color = active ? Ui.accent(shell) : Ui.muted(shell);
        dividerGrip.setAlpha(active ? 1f : 0.45f);
        dividerGrip.setBackground(Ui.rounded(color, 0, shell, 999));
        dividerLine.setBackgroundColor(active ? Ui.accent(shell) : Ui.border(shell));
    }

    private void bindDividerDrag() {
        dividerHandle.setOnTouchListener((v, e) -> {
            if (dividerHandle.getVisibility() != View.VISIBLE) return false;
            switch (e.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                    if (v.getParent() != null) v.getParent().requestDisallowInterceptTouchEvent(true);
                    dragStartRawX = e.getRawX();
                    dragStartLeftPx = stage.getWidth();
                    dragging = false;
                    applyGripStyle(true);
                    return true;
                case MotionEvent.ACTION_MOVE: {
                    float dx = e.getRawX() - dragStartRawX;
                    if (!dragging && Math.abs(dx) >= touchSlop * 0.5f) {
                        dragging = true;
                    }
                    if (dragging) {
                        int avail = Math.max(1, row.getWidth() - dividerWidthPx);
                        splitRatio = TabletSplit.ratioForPositionPx(dragStartLeftPx + dx, avail, windowDp());
                        applyLayout();
                    }
                    return true;
                }
                case MotionEvent.ACTION_UP:
                    applyGripStyle(false);
                    if (!dragging && Math.abs(e.getRawX() - dragStartRawX) >= touchSlop * 0.5f) {
                        dragging = true;
                    }
                    if (dragging) {
                        int avail = Math.max(1, row.getWidth() - dividerWidthPx);
                        splitRatio = TabletSplit.ratioForPositionPx(
                                dragStartLeftPx + (e.getRawX() - dragStartRawX), avail, windowDp());
                        dragging = false;
                        persistRatio();
                        applyLayout();
                    } else {
                        long now = SystemClock.uptimeMillis();
                        if (now - lastTapUpMs <= DOUBLE_TAP_MS) {
                            lastTapUpMs = 0L;
                            splitRatio = TabletSplit.DEFAULT_RATIO;
                            persistRatio();
                            applyLayout();
                            v.performHapticFeedback(HapticFeedbackConstants.KEYBOARD_TAP);
                            shell.toast(shell.getString(R.string.tablet_split_ratio_reset));
                        } else {
                            lastTapUpMs = now;
                        }
                    }
                    return true;
                case MotionEvent.ACTION_CANCEL:
                    applyGripStyle(false);
                    if (dragging) {
                        dragging = false;
                        persistRatio();
                        row.post(this::updateDividerTouchDelegate);
                    }
                    return true;
                default:
                    return false;
            }
        });
    }

    private void updateDividerTouchDelegate() {
        if (dividerHandle.getVisibility() != View.VISIBLE || dividerHandle.getWidth() <= 0) {
            row.setTouchDelegate(null);
            return;
        }
        Rect hit = new Rect();
        dividerHandle.getHitRect(hit);
        hit.left = Math.max(0, hit.left - touchExpandPx);
        hit.right = Math.min(row.getWidth(), hit.right + touchExpandPx);
        row.setTouchDelegate(new TouchDelegate(hit, dividerHandle));
    }

    private void applyLayout() {
        boolean splitVisible = TabletSplit.shouldShowSplit(true, listTab, !rightId.isEmpty());
        LinearLayout.LayoutParams stageLp = (LinearLayout.LayoutParams) stage.getLayoutParams();
        LinearLayout.LayoutParams rightLp = (LinearLayout.LayoutParams) rightPane.getLayoutParams();
        if (!splitVisible) {
            dividerHandle.setVisibility(View.GONE);
            rightPane.setVisibility(View.GONE);
            row.setTouchDelegate(null);
            if (stageLp.width != LinearLayout.LayoutParams.MATCH_PARENT || stageLp.weight != 0f) {
                stageLp.width = LinearLayout.LayoutParams.MATCH_PARENT;
                stageLp.weight = 0f;
                stage.setLayoutParams(stageLp);
            }
            return;
        }
        int rowW = row.getWidth();
        int avail = rowW - dividerWidthPx;
        int dp = windowDp();
        if (avail > 1) {
            int leftPx = TabletSplit.leftWidthPx(avail, dp, splitRatio);
            if (stageLp.width != leftPx || stageLp.weight != 0f) {
                stageLp.width = leftPx;
                stageLp.weight = 0f;
                stage.setLayoutParams(stageLp);
            }
            if (rightLp.width != 0 || rightLp.weight != 1f) {
                rightLp.width = 0;
                rightLp.weight = 1f;
                rightPane.setLayoutParams(rightLp);
            }
        } else {
            float clamped = TabletSplit.clampRatio(splitRatio, dp);
            stageLp.width = 0;
            stageLp.weight = clamped;
            stage.setLayoutParams(stageLp);
            rightLp.width = 0;
            rightLp.weight = 1f - clamped;
            rightPane.setLayoutParams(rightLp);
        }
        dividerHandle.setVisibility(View.VISIBLE);
        rightPane.setVisibility(View.VISIBLE);
        if (!dragging) row.post(this::updateDividerTouchDelegate);
    }

    private void rootRemove(View v) {
        if (v.getParent() instanceof ViewGroup) ((ViewGroup) v.getParent()).removeView(v);
    }

    static TabletSplitController attach(ShellActivity shell, FrameLayout stage, Bundle state) {
        int dp = shell.getResources().getConfiguration().screenWidthDp;
        if (!TabletSplit.isSplit(dp)) return null;
        try {
            return new TabletSplitController(shell, stage, state);
        } catch (Throwable ignored) {
            return null;
        }
    }

    void onTabSelected(int index) {
        listTab = TabletSplit.keepsListAndDetail(index == ShellActivity.SIMPLE_TAB_FEED,
                index == ShellActivity.SIMPLE_TAB_SESSIONS);
        if (lastTab != -1 && lastTab != index) closeRightPane();
        lastTab = index;
        if (!listTab) closeRightPane();
        applyLayout();
    }

    void restoreRight() {
        if (listTab && !pendingId.isEmpty() && pendingIntent != null) open(pendingId, pendingIntent);
    }

    boolean open(String key, Intent intent) {
        if (key == null || key.isEmpty() || intent == null || !listTab) return false;
        try {
            if (key.equals(rightId) && activities.getActivity(key) != null) {
                applyLayout();
                activities.dispatchResume();
                return true;
            }
            if (!rightId.isEmpty()) {
                try { activities.destroyActivity(rightId, true); } catch (Throwable ignored) {}
                rightId = "";
                pendingResultKey = "";
                pendingResultCode = -1;
            }
            Window window = activities.startActivity(key, intent);
            if (window == null) return fallback(intent);
            View decor = window.getDecorView();
            rootRemove(decor);
            clearChildren(rightPane);
            rightPane.addView(decor, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            rightId = key;
            rightIntent = new Intent(intent);
            applyLayout();
            activities.dispatchResume();
            return true;
        } catch (Throwable ignored) {
            return fallback(intent);
        }
    }

    private boolean fallback(Intent intent) {
        try {
            if (!rightId.isEmpty()) {
                try { activities.destroyActivity(rightId, true); } catch (Throwable ignored) {}
                rightId = "";
                rightIntent = null;
            }
        } catch (Throwable ignored) {}
        clearChildren(rightPane);
        applyLayout();
        shell.startActivity(intent);
        return true;
    }

    void closeRightPane() {
        if (!rightId.isEmpty()) {
            try { activities.destroyActivity(rightId, true); } catch (Throwable ignored) {}
            rightId = "";
            rightIntent = null;
        }
        pendingResultKey = "";
        pendingResultCode = -1;
        clearChildren(rightPane);
        applyLayout();
        try { activities.dispatchResume(); } catch (Throwable ignored) {}
    }

    boolean closeOnBack() {
        return TabletSplit.closesRightOnBack(true, !rightId.isEmpty()) && closeAndReturn();
    }

    private boolean closeAndReturn() {
        closeRightPane();
        return true;
    }

    boolean isEmbedded(Activity child) {
        return child != null && !rightId.isEmpty() && child == activities.getActivity(rightId);
    }

    boolean finishChild(Activity child) {
        if (!isEmbedded(child)) return false;
        closeRightPane();
        return true;
    }

    boolean startFromChild(Activity child, Intent intent, int requestCode, Bundle options) {
        if (!isEmbedded(child) || intent == null) return false;
        if (requestCode >= 0) {
            pendingResultKey = rightId;
            pendingResultCode = requestCode;
        }
        shell.startEmbeddedForResult(intent, requestCode, options);
        return true;
    }

    boolean dispatchActivityResult(int requestCode, int resultCode, Intent data) {
        String key = "";
        if (!pendingResultKey.isEmpty() && pendingResultCode == requestCode) {
            key = pendingResultKey;
            pendingResultKey = "";
            pendingResultCode = -1;
        } else if (!rightId.isEmpty()) {
            key = rightId;
        }
        if (key.isEmpty()) return false;
        Activity child = activities.getActivity(key);
        if (child instanceof BaseActivity) {
            ((BaseActivity) child).dispatchEmbeddedActivityResult(requestCode, resultCode, data);
            return true;
        }
        return false;
    }

    void onResume() {
        if (!rightId.isEmpty()) {
            try { activities.dispatchResume(); } catch (Throwable ignored) {}
        }
    }

    void onPause() {
        if (!rightId.isEmpty()) {
            try { activities.dispatchPause(false); } catch (Throwable ignored) {}
        }
    }

    void save(Bundle state) {
        if (state == null) return;
        state.putString(STATE_RIGHT_ID, rightId);
        state.putParcelable(STATE_RIGHT_INTENT, rightIntent);
        state.putFloat(STATE_SPLIT_RATIO, splitRatio);
    }

    void release() {
        try { closeRightPane(); activities.dispatchDestroy(true); } catch (Throwable ignored) {}
        if (rightPane != null) clearChildren(rightPane);
    }

    private static void clearChildren(ViewGroup group) {
        while (group != null && group.getChildCount() > 0) group.removeViewAt(0);
    }
}
