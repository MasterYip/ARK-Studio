/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.TaskHandoffModel;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.Collections;
import java.util.List;
import java.util.UUID;

/**
 * Reusable horizontal target-session chip rail for D-0770 Option A, shared by
 * {@link QuickDispatchSheet}, {@link TaskHandoffSheet}, and {@link ShareActivity}.
 * Queries {@code GET /api/task-handoff?include_stopped=1}, highlights the best-matching
 * active/resumable session, offers Queue vs Steer Now for running sessions, and degrades
 * cleanly when talking to older servers without extended {@code /api/task-handoff}.
 */
final class HandoffTargetRail extends LinearLayout {
    private static final long RELOAD_DEBOUNCE_MS = 320L;

    private final BaseActivity a;
    private final boolean includeSaveOnly;
    private final Runnable onSelectionChanged;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final LinearLayout chipStrip;
    private final LinearLayout modeRow;
    private final TextView queueBtn;
    private final TextView nowBtn;
    private final TextView hintView;

    private ArkClient client;
    private List<TaskHandoffModel.SessionCandidate> sessions = Collections.emptyList();
    private TaskHandoffModel.DefaultLaunch defaultLaunch = TaskHandoffModel.DefaultLaunch.empty();
    private TaskHandoffModel.TargetChoice selected =
            new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_NEW_CUSTOM, "", null);
    private String deliveryMode = TaskHandoffModel.MODE_QUEUE;
    private boolean userPicked;
    private boolean loading;
    private boolean legacyServer;
    private int requestSeq;
    private Runnable pendingReload;

    HandoffTargetRail(BaseActivity activity, boolean includeSaveOnly, Runnable onSelectionChanged) {
        super(activity);
        this.a = activity;
        this.client = activity.api;
        this.includeSaveOnly = includeSaveOnly;
        this.onSelectionChanged = onSelectionChanged;
        setOrientation(VERTICAL);

        TextView label = Ui.mediumLabel(a, a.getString(R.string.dispatch_target_label),
                12f, ZhihuReviewCardView.zhihuMuted(a));
        addView(label, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        HorizontalScrollView scroll = new HorizontalScrollView(a);
        scroll.setHorizontalScrollBarEnabled(false);
        chipStrip = Ui.row(a);
        chipStrip.setGravity(Gravity.CENTER_VERTICAL);
        scroll.addView(chipStrip, new LayoutParams(Ui.WRAP, Ui.WRAP));
        addView(scroll, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        modeRow = Ui.row(a);
        modeRow.setGravity(Gravity.CENTER_VERTICAL);
        modeRow.setVisibility(GONE);
        queueBtn = modePill(a.getString(R.string.dispatch_mode_queue), TaskHandoffModel.MODE_QUEUE);
        nowBtn = modePill(a.getString(R.string.dispatch_mode_now), TaskHandoffModel.MODE_NOW);
        modeRow.addView(queueBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        modeRow.addView(nowBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        addView(modeRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 4));

        hintView = Ui.small(a, a.getString(R.string.loading));
        hintView.setLineSpacing(0f, 1.2f);
        addView(hintView, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 2));
        render();
    }

    void setClient(ArkClient nextClient) {
        if (nextClient != null) this.client = nextClient;
        this.userPicked = false;
        this.legacyServer = false;
    }

    void resetUserPick() {
        this.userPicked = false;
    }

    void cancelPending() {
        if (pendingReload != null) {
            handler.removeCallbacks(pendingReload);
            pendingReload = null;
        }
        ++requestSeq;
    }

    void load(String unitUid, List<String> tags, String query, String type) {
        cancelPending();
        if (client == null) return;
        final int seq = ++requestSeq;
        final ArkClient targetClient = client;
        final String path = TaskHandoffModel.buildQueryPath(unitUid, tags, query, type, true);
        loading = true;
        render();
        Async.run(a, () -> targetClient.getFresh(path), raw -> {
            if (seq != requestSeq || a.isFinishing() || a.isDestroyed()) return;
            loading = false;
            legacyServer = false;
            TaskHandoffModel.HandoffQuery parsed = TaskHandoffModel.parseResponse(raw);
            sessions = parsed.sessions;
            defaultLaunch = parsed.defaultLaunch;
            reconcileSelection();
            render();
        }, err -> {
            if (seq != requestSeq || a.isFinishing() || a.isDestroyed()) return;
            loading = false;
            if (err.isSignedOut()) {
                a.signedOut();
                return;
            }
            sessions = Collections.emptyList();
            defaultLaunch = TaskHandoffModel.DefaultLaunch.empty();
            legacyServer = TaskHandoffModel.isLegacyServerFallbackStatus(err.getStatus());
            reconcileSelection();
            render();
        });
    }

    void scheduleReload(String unitUid, List<String> tags, String query, String type) {
        if (pendingReload != null) handler.removeCallbacks(pendingReload);
        pendingReload = () -> load(unitUid, tags, query, type);
        handler.postDelayed(pendingReload, RELOAD_DEBOUNCE_MS);
    }

    TaskHandoffModel.TargetChoice selectedTarget() {
        return selected;
    }

    String selectedMode() {
        return TaskHandoffModel.normalizeMode(selected, deliveryMode);
    }

    TaskHandoffModel.DefaultLaunch defaultLaunch() {
        return defaultLaunch;
    }

    boolean isLegacyServer() {
        return legacyServer;
    }

    private void reconcileSelection() {
        if (userPicked && selected != null) {
            if (selected.isSession()) {
                for (TaskHandoffModel.SessionCandidate s : sessions) {
                    if (s.id.equals(selected.sessionId)) {
                        selected = new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_SESSION, s.id, s);
                        return;
                    }
                }
            } else if (selected.isSaveOnly() && includeSaveOnly) {
                return;
            } else if (selected.isNewCustom()) {
                return;
            } else if (selected.isNewDefault() && defaultLaunch.canLaunch) {
                return;
            }
        }
        selected = TaskHandoffModel.pickDefaultTarget(sessions, defaultLaunch.canLaunch);
        if (legacyServer && includeSaveOnly && !defaultLaunch.canLaunch) {
            selected = new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_NEW_CUSTOM, "", null);
        }
    }

    private void selectChoice(TaskHandoffModel.TargetChoice choice) {
        userPicked = true;
        selected = choice;
        render();
    }

    private void render() {
        for (int i = chipStrip.getChildCount() - 1; i >= 0; i--) {
            chipStrip.removeViewAt(i);
        }
        for (TaskHandoffModel.SessionCandidate s : sessions) {
            boolean active = selected.isSession() && s.id.equals(selected.sessionId);
            chipStrip.addView(sessionChip(s, active), Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }
        if (defaultLaunch.canLaunch) {
            String lbl = defaultLaunch.providerLabel.isEmpty()
                    ? a.getString(R.string.session_new)
                    : a.getString(R.string.session_new) + " · " + defaultLaunch.providerLabel;
            chipStrip.addView(actionChip(lbl, selected.isNewDefault(),
                    () -> selectChoice(new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_NEW_DEFAULT, "", null))),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }
        chipStrip.addView(actionChip(a.getString(R.string.dispatch_new_custom), selected.isNewCustom(),
                () -> selectChoice(new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_NEW_CUSTOM, "", null))),
                Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, includeSaveOnly ? 8 : 0, 0));
        if (includeSaveOnly) {
            chipStrip.addView(actionChip(a.getString(R.string.dispatch_save_only), selected.isSaveOnly(),
                    () -> selectChoice(new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_SAVE_ONLY, "", null))),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
        }

        boolean showMode = selected.isRunningSession();
        modeRow.setVisibility(showMode ? VISIBLE : GONE);
        if (showMode) {
            styleModePill(queueBtn, !TaskHandoffModel.MODE_NOW.equals(deliveryMode));
            styleModePill(nowBtn, TaskHandoffModel.MODE_NOW.equals(deliveryMode));
        }

        String hint = buildHintText();
        hintView.setText(hint);
        hintView.setVisibility(hint.isEmpty() ? GONE : VISIBLE);
        if (onSelectionChanged != null) onSelectionChanged.run();
    }

    private String buildHintText() {
        if (loading && sessions.isEmpty()) return a.getString(R.string.loading);
        if (selected.isSession() && selected.session != null) {
            TaskHandoffModel.SessionCandidate s = selected.session;
            String match = matchLabel(s);
            String modeHint = s.running
                    ? a.getString(TaskHandoffModel.MODE_NOW.equals(deliveryMode)
                            ? R.string.dispatch_mode_hint_now : R.string.dispatch_mode_hint_queue)
                    : a.getString(R.string.dispatch_mode_hint_wake);
            return match.isEmpty() ? modeHint : (match + " · " + modeHint);
        }
        if (legacyServer) return a.getString(R.string.dispatch_legacy_hint);
        if (sessions.isEmpty() && !selected.isSaveOnly()) return a.getString(R.string.dispatch_no_sessions_hint);
        return "";
    }

    private String matchLabel(TaskHandoffModel.SessionCandidate s) {
        if ("task".equals(s.match)) return a.getString(R.string.dispatch_match_task);
        if ("line".equals(s.match)) return a.getString(R.string.dispatch_match_line);
        if ("query".equals(s.match)) return a.getString(R.string.dispatch_match_query);
        if (s.resumable) return a.getString(R.string.dispatch_resumable_hint);
        return "";
    }

    private View sessionChip(TaskHandoffModel.SessionCandidate s, boolean chosen) {
        int blue = ZhihuReviewCardView.zhihuBlue(a);
        LinearLayout box = Ui.column(a);
        box.setPadding(Ui.dp(a, 11), Ui.dp(a, 7), Ui.dp(a, 11), Ui.dp(a, 7));
        box.setBackground(Ui.rounded(
                chosen ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a),
                chosen ? blue : Ui.border(a), a, 12));

        LinearLayout top = Ui.row(a);
        top.setGravity(Gravity.CENTER_VERTICAL);
        View dot = new View(a);
        int dotColor = s.running ? Ui.semRunning(a) : (s.active ? blue : Ui.muted(a));
        dot.setBackground(Ui.rounded(dotColor, 0, a, 999));
        top.addView(dot, Ui.margins(a, Ui.dp(a, 7), Ui.dp(a, 7), 0, 0, 6, 0));

        TextView title = Ui.oneLine(Ui.label(a, s.title, 12.5f,
                chosen ? blue : ZhihuReviewCardView.zhihuTitle(a), chosen || s.suggested));
        title.setMaxWidth(Ui.dp(a, 170));
        top.addView(title, Ui.lp(Ui.WRAP, Ui.WRAP));
        box.addView(top, Ui.lp(Ui.WRAP, Ui.WRAP));

        String match = matchLabel(s);
        String subText = s.platformLabel;
        if (!match.isEmpty()) subText = subText.isEmpty() ? match : (subText + " · " + match);
        if (!subText.isEmpty()) {
            TextView sub = Ui.oneLine(Ui.label(a, subText, 10.5f,
                    chosen ? blue : Ui.muted(a), false));
            sub.setMaxWidth(Ui.dp(a, 185));
            box.addView(sub, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 2, 0, 0));
        }
        Ui.clickable(box, v -> selectChoice(new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_SESSION, s.id, s)));
        return box;
    }

    private View actionChip(String label, boolean chosen, Runnable onTap) {
        int blue = ZhihuReviewCardView.zhihuBlue(a);
        TextView tv = Ui.oneLine(Ui.label(a, label, 12.5f,
                chosen ? blue : ZhihuReviewCardView.zhihuTitle(a), chosen));
        tv.setGravity(Gravity.CENTER);
        tv.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        tv.setBackground(Ui.rounded(
                chosen ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a),
                chosen ? blue : Ui.border(a), a, 12));
        Ui.clickable(tv, v -> onTap.run());
        return tv;
    }

    private TextView modePill(String text, String modeVal) {
        TextView tv = Ui.oneLine(Ui.label(a, text, 11.5f, Ui.muted(a), false));
        tv.setPadding(Ui.dp(a, 10), Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 4));
        Ui.clickable(tv, v -> {
            deliveryMode = modeVal;
            render();
        });
        return tv;
    }

    private void styleModePill(TextView tv, boolean active) {
        int blue = ZhihuReviewCardView.zhihuBlue(a);
        tv.setTextColor(active ? Color.WHITE : ZhihuReviewCardView.zhihuMuted(a));
        tv.setTypeface(active ? Ui.bold(a) : Ui.medium(a));
        tv.setBackground(Ui.rounded(active ? blue : ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
    }

    /** Formats a localized completion toast from a POST /api/task-handoff response. */
    static String formatHandoffToast(BaseActivity a, JSONObject resp, String fallbackSessionTitle) {
        JSONObject h = resp == null ? null : resp.optJSONObject("handoff");
        String title = h == null ? "" : h.optString("session_title", h.optString("session", "")).trim();
        if (title.isEmpty()) title = fallbackSessionTitle == null ? "" : fallbackSessionTitle;
        boolean queued = h != null && "queued".equalsIgnoreCase(h.optString("status", ""));
        return a.getString(queued ? R.string.dispatch_toast_queued : R.string.dispatch_toast_done, title);
    }

    /** Launches a new session using server default_launch settings for a created/existing unit. */
    static void launchDefaultSession(
            BaseActivity a,
            ArkClient targetClient,
            String targetProjectId,
            String targetProjectName,
            TaskHandoffModel.DefaultLaunch dl,
            String uid,
            String title,
            String note,
            Runnable onFinished,
            Runnable onFallbackCustom) {
        if (targetClient == null || dl == null || dl.provider.isEmpty()) {
            if (onFallbackCustom != null) onFallbackCustom.run();
            return;
        }
        Async.run(a, () -> {
            String sessionTitle = (title == null || title.trim().isEmpty()) ? uid : title.trim();
            if (sessionTitle.length() > 60) sessionTitle = sessionTitle.substring(0, 60);
            JSONObject body = new JSONObject()
                    .put("platform", dl.provider)
                    .put("task", uid)
                    .put("title", sessionTitle)
                    .put("prompt", note == null ? "" : note.trim())
                    .put("client_request_id", UUID.randomUUID().toString());
            if (!dl.model.isEmpty()) body.put("model", dl.model);
            if (!dl.accessMode.isEmpty()) body.put("access_mode", dl.accessMode);
            return targetClient.post("/api/agent-sessions", body);
        }, res -> {
            if (onFinished != null) onFinished.run();
            JSONObject sess = res == null ? null : res.optJSONObject("session");
            if (sess != null && !sess.optString("id").isEmpty()) {
                boolean sameProj = targetProjectId == null || targetProjectId.isEmpty()
                        || (a.session != null && targetProjectId.equals(a.session.projectId));
                if (sameProj) {
                    new SessionDialogs(a).open(sess);
                } else {
                    a.openProjectDestination(targetProjectId, targetProjectName,
                            RunActivity.intent(a, sess.optString("id"), SessionDialogs.title(sess)));
                }
            } else if (onFallbackCustom != null) {
                onFallbackCustom.run();
            }
        }, err -> {
            if (err.isSignedOut()) {
                a.signedOut();
            } else if (err instanceof ApiException && TaskHandoffModel.isLegacyServerFallbackStatus(err.getStatus())) {
                if (onFallbackCustom != null) onFallbackCustom.run();
            } else {
                a.toastError(err);
                if (onFinished != null) onFinished.run();
            }
        });
    }
}
