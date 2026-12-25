/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.os.Handler;
import android.os.Looper;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.RoadmapScheduleModel;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.Collections;
import java.util.List;

/**
 * One-click "Update roadmap" scheduled task trigger controller for {@link RoadmapPanel} and
 * {@link RoadmapProposalPanel} (T-0964 / T-0971). Visible only when the project has at least one
 * configured roadmap scheduled task and the current session can edit.
 */
final class RoadmapScheduleRunUi {
    private static final long POLL_MS = 4_000L;

    private final BaseActivity owner;
    private final Runnable onCompleted;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final Runnable pollTick = this::onPollTick;

    private List<RoadmapScheduleModel.TaskItem> tasks = Collections.emptyList();
    private TextView headerBtn;
    private Runnable onStateChanged;
    private String loadedProjectId = "";
    private String trackedTaskId = "";
    private String trackedTaskName = "";
    private String trackedRunId = "";
    private String prevLastRunId = "";
    private boolean trackedPending;
    private boolean serverCanEdit;
    private boolean fetching;
    private boolean triggering;
    private boolean visible = true;
    private boolean released;
    private int generation;

    RoadmapScheduleRunUi(BaseActivity owner, Runnable onCompleted) {
        this.owner = owner;
        this.onCompleted = onCompleted;
    }

    void setOnStateChanged(Runnable listener) {
        this.onStateChanged = listener;
    }

    boolean isAvailable() {
        return !released && canManage() && serverCanEdit && !tasks.isEmpty();
    }

    boolean isRunning() {
        return triggering || trackedPending || RoadmapScheduleModel.isAnyRoadmapTaskRunning(tasks);
    }

    void setVisible(boolean nextVisible) {
        visible = nextVisible;
        if (!visible) stopPolling();
        else if (isRunning()) startPolling();
    }

    void reset() {
        ++generation;
        stopPolling();
        fetching = false;
        triggering = false;
        trackedPending = false;
        serverCanEdit = false;
        trackedTaskId = "";
        trackedTaskName = "";
        trackedRunId = "";
        prevLastRunId = "";
        loadedProjectId = "";
        tasks = Collections.emptyList();
        syncTrigger();
    }

    void release() {
        released = true;
        ++generation;
        stopPolling();
        headerBtn = null;
        onStateChanged = null;
    }

    void load(boolean force) {
        if (released || owner.api == null || owner.session == null) return;
        if (!canManage()) {
            serverCanEdit = false;
            tasks = Collections.emptyList();
            syncTrigger();
            return;
        }
        String pid = owner.session.projectId == null ? "" : owner.session.projectId;
        if (!force && fetching && pid.equals(loadedProjectId)) return;
        if (!force && !loadedProjectId.isEmpty() && pid.equals(loadedProjectId)) {
            syncTrigger();
            return;
        }
        loadedProjectId = pid;
        fetchSchedules(false);
    }

    void attachHeaderTrigger(LinearLayout row) {
        TextView btn = Ui.oneLine(Ui.mediumLabel(owner, "", 11.5f, Ui.accent(owner)));
        btn.setPadding(Ui.dp(owner, 8), Ui.dp(owner, 3), Ui.dp(owner, 8), Ui.dp(owner, 3));
        btn.setBackground(Ui.rounded(Ui.cardColor(owner), Ui.accent(owner), owner, 999));
        Ui.clickable(btn, v -> onTriggerClick());
        headerBtn = btn;
        row.addView(btn, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
        syncTrigger();
    }

    void triggerRerun(String preferredTaskId) {
        if (!isAvailable()) return;
        if (isRunning()) {
            notifyAlreadyRunning();
            return;
        }
        RoadmapScheduleModel.TaskItem matched =
                RoadmapScheduleModel.findTaskById(tasks, preferredTaskId);
        if (matched != null) {
            runTask(matched);
            return;
        }
        onTriggerClick();
    }

    private boolean canManage() {
        return owner.session != null
                && !owner.session.isReadOnly()
                && !owner.session.projectId.isEmpty();
    }

    private void onTriggerClick() {
        if (!isAvailable()) return;
        if (isRunning()) {
            notifyAlreadyRunning();
            return;
        }
        if (tasks.size() == 1) {
            runTask(tasks.get(0));
            return;
        }
        String blockedTag = owner.getString(R.string.roadmap_update_key_blocked);
        String[] labels = new String[tasks.size()];
        for (int i = 0; i < tasks.size(); i++) {
            RoadmapScheduleModel.TaskItem t = tasks.get(i);
            labels[i] = t.canRun ? t.name : (t.name + " · " + blockedTag);
        }
        ActionSheet.choose(
                owner,
                R.string.roadmap_update_menu_heading,
                labels,
                0,
                idx -> {
                    if (idx >= 0 && idx < tasks.size()) runTask(tasks.get(idx));
                });
    }

    private void notifyAlreadyRunning() {
        String name = trackedTaskName;
        if (name.isEmpty()) {
            for (RoadmapScheduleModel.TaskItem t : tasks) {
                if (t.running) {
                    name = t.name;
                    break;
                }
            }
        }
        if (name.isEmpty() && !tasks.isEmpty()) name = tasks.get(0).name;
        owner.toast(owner.getString(R.string.roadmap_update_already_running, name));
    }

    private void runTask(RoadmapScheduleModel.TaskItem task) {
        if (task == null || released || owner.api == null) return;
        if (!task.canRun) {
            owner.toast(blockedToastMessage(task));
            return;
        }
        final int gen = generation;
        triggering = true;
        trackedTaskId = task.id;
        trackedTaskName = task.name;
        trackedRunId = "";
        prevLastRunId = task.lastRunId;
        trackedPending = true;
        syncTrigger();

        JSONObject body = new JSONObject();
        try {
            body.put("action", "run");
            body.put("id", task.id);
        } catch (JSONException ignored) {}

        Async.run(
                owner,
                Async.post(owner.api, "/api/project/schedules", body),
                res -> {
                    if (gen != generation || released) return;
                    triggering = false;
                    JSONObject runObj = res == null ? null : res.optJSONObject("run");
                    if (runObj != null && !runObj.optString("id", "").trim().isEmpty()) {
                        trackedRunId = runObj.optString("id", "").trim();
                    }
                    if (res != null && res.has("tasks")) {
                        applySchedules(res, false);
                    } else {
                        syncTrigger();
                        startPolling();
                        fetchSchedules(true);
                    }
                },
                err -> {
                    if (gen != generation || released) return;
                    triggering = false;
                    if (RoadmapScheduleModel.isAlreadyRunningError(err.getStatus(), err.getMessage())) {
                        notifyAlreadyRunning();
                        syncTrigger();
                        startPolling();
                        fetchSchedules(true);
                        return;
                    }
                    clearTracking();
                    syncTrigger();
                    showErrorToast(err);
                });
    }

    private String blockedToastMessage(RoadmapScheduleModel.TaskItem task) {
        String kind = RoadmapScheduleModel.blockedMessageKind(task);
        if (RoadmapScheduleModel.BLOCKED_MSG_OVERRIDE.equals(kind)) {
            return task.blockedHint;
        }
        if (RoadmapScheduleModel.BLOCKED_MSG_UNSET_ENV.equals(kind)) {
            return owner.getString(R.string.roadmap_update_key_unset, task.blockedEnv);
        }
        if (RoadmapScheduleModel.BLOCKED_MSG_UNSET.equals(kind)) {
            return owner.getString(R.string.roadmap_update_key_unset_generic);
        }
        if (RoadmapScheduleModel.BLOCKED_MSG_NOT_ALLOWED_ENV.equals(kind)) {
            return owner.getString(R.string.roadmap_update_key_not_allowed, task.blockedEnv);
        }
        if (RoadmapScheduleModel.BLOCKED_MSG_NOT_ALLOWED.equals(kind)) {
            return owner.getString(R.string.roadmap_update_key_not_allowed_generic);
        }
        return owner.getString(R.string.roadmap_update_key_no_env);
    }

    private void showErrorToast(ApiException err) {
        String msg = err == null || err.getMessage() == null ? "" : err.getMessage().trim();
        owner.toast(
                msg.isEmpty()
                        ? owner.getString(R.string.roadmap_update_failed_generic)
                        : owner.getString(R.string.roadmap_update_failed, msg));
    }

    private void onPollTick() {
        if (released || !visible || !isRunning()) {
            stopPolling();
            return;
        }
        fetchSchedules(true);
    }

    private void startPolling() {
        handler.removeCallbacks(pollTick);
        if (!released && visible) handler.postDelayed(pollTick, POLL_MS);
    }

    private void stopPolling() {
        handler.removeCallbacks(pollTick);
    }

    private void clearTracking() {
        trackedPending = false;
        trackedTaskId = "";
        trackedTaskName = "";
        trackedRunId = "";
        prevLastRunId = "";
        stopPolling();
    }

    private void fetchSchedules(boolean fromPoll) {
        if (released || owner.api == null || fetching) return;
        final int gen = generation;
        fetching = true;
        Async.run(
                owner,
                Async.getFresh(owner.api, "/api/project/schedules"),
                data -> {
                    if (gen != generation || released) return;
                    fetching = false;
                    applySchedules(data, fromPoll);
                },
                err -> {
                    if (gen != generation || released) return;
                    fetching = false;
                    if (fromPoll && isRunning() && visible) startPolling();
                });
    }

    private void applySchedules(JSONObject data, boolean fromPoll) {
        if (data != null && data.has("can_edit")) {
            serverCanEdit = RoadmapScheduleModel.canEditSchedules(data);
        }
        tasks = RoadmapScheduleModel.configuredRoadmapTasks(data);
        boolean completedNow = false;
        JSONObject completedRun = null;
        RoadmapScheduleModel.TaskItem completedTask = null;
        String fallbackStatus = "";

        if (trackedPending && !trackedTaskId.isEmpty()) {
            RoadmapScheduleModel.TaskItem trackedTask =
                    RoadmapScheduleModel.findTaskById(tasks, trackedTaskId);
            JSONObject matchedRun =
                    !trackedRunId.isEmpty()
                            ? RoadmapScheduleModel.findRunById(data, trackedRunId)
                            : RoadmapScheduleModel.findLatestRoadmapRun(data, trackedTaskId);
            if (trackedRunId.isEmpty() && matchedRun != null) {
                String rid = matchedRun.optString("id", "").trim();
                String rSt = matchedRun.optString("status", "").trim();
                if ("running".equalsIgnoreCase(rSt) || (!rid.isEmpty() && !rid.equals(prevLastRunId))) {
                    trackedRunId = rid;
                }
            }
            boolean stillRunning =
                    (trackedTask != null && trackedTask.running)
                            || (matchedRun != null
                                    && "running".equalsIgnoreCase(matchedRun.optString("status", "")));
            boolean hasNewTerminalRun =
                    matchedRun != null
                            && !"running".equalsIgnoreCase(matchedRun.optString("status", ""))
                            && ((!trackedRunId.isEmpty()
                                            && trackedRunId.equals(matchedRun.optString("id", "")))
                                    || (!matchedRun.optString("id", "").isEmpty()
                                            && !matchedRun.optString("id", "").equals(prevLastRunId)));
            boolean stateAdvanced =
                    trackedTask != null
                            && !trackedTask.lastRunId.isEmpty()
                            && !trackedTask.lastRunId.equals(prevLastRunId);

            if (!stillRunning && (hasNewTerminalRun || stateAdvanced || (fromPoll && !triggering))) {
                completedNow = true;
                completedRun = matchedRun;
                completedTask = trackedTask;
                fallbackStatus = trackedTask != null ? trackedTask.lastStatus : "ok";
                clearTracking();
            }
        }

        syncTrigger();
        if (completedNow) {
            showCompletionToast(completedRun, completedTask, fallbackStatus);
            String reviewUid = completedRun == null ? "" : completedRun.optString("review", "").trim();
            invalidateHomeCaches(owner, reviewUid, false);
            if (onCompleted != null) onCompleted.run();
        } else if (isRunning() && visible) {
            startPolling();
        } else {
            stopPolling();
        }
    }

    /**
     * Invalidates HTTP read cache, Simple Home feed SWR cache, and badge cache after a roadmap
     * schedule run completes or a roadmap proposal is accepted (T-0987) so returning to Home
     * immediately reflects the updated or cleared review card.
     */
    static void invalidateHomeCaches(BaseActivity owner, String reviewUnitUid, boolean accepted) {
        AccountSession session = owner == null ? null : owner.session;
        ArkClient api = owner == null ? null : owner.api;
        invalidateHomeCaches(session, api, reviewUnitUid, accepted);
        if (owner != null) owner.applyBadges();
    }

    static void invalidateHomeCaches(
            AccountSession session, ArkClient api, String reviewUnitUid, boolean accepted) {
        ArkClient.clearReadCache();
        String uid = reviewUnitUid == null ? "" : reviewUnitUid.trim();
        if (accepted) {
            if (!uid.isEmpty() && session != null) {
                SimpleFeedCache.removeFeedItem(session, session.projectId, uid, "");
            }
        } else if (!uid.isEmpty()) {
            SimpleFeedCache.clearOptimisticReadKey(uid);
        }
        SimpleFeedCache.markStale();
        BadgeStore.get().invalidate();
        SimpleFeedDetailActivity.mutationVersion++;
        if (session != null && api != null) {
            BadgeStore.get().refresh(session, api, true);
        }
    }

    private void showCompletionToast(
            JSONObject run, RoadmapScheduleModel.TaskItem task, String fallbackStatus) {
        String outcome = RoadmapScheduleModel.classifyOutcome(run, task, fallbackStatus);
        String name =
                task != null && !task.name.isEmpty()
                        ? task.name
                        : (!trackedTaskName.isEmpty() ? trackedTaskName : "");
        if (RoadmapScheduleModel.OUTCOME_FAILED.equals(outcome)) {
            String err = run == null ? "" : run.optString("error", "").trim();
            owner.toast(
                    err.isEmpty()
                            ? owner.getString(R.string.roadmap_update_failed_generic)
                            : owner.getString(R.string.roadmap_update_failed, err));
        } else if (RoadmapScheduleModel.OUTCOME_STOPPED.equals(outcome)) {
            owner.toast(owner.getString(R.string.roadmap_update_done_stopped));
        } else if (RoadmapScheduleModel.OUTCOME_SKIPPED.equals(outcome)) {
            owner.toast(owner.getString(R.string.roadmap_update_done_skipped));
        } else if (RoadmapScheduleModel.OUTCOME_QUEUED.equals(outcome)) {
            owner.toast(owner.getString(R.string.roadmap_update_done_queued, name));
        } else if (RoadmapScheduleModel.OUTCOME_SESSION.equals(outcome)) {
            owner.toast(owner.getString(R.string.roadmap_update_done_session, name));
        } else if (RoadmapScheduleModel.OUTCOME_APPLIED.equals(outcome)) {
            owner.toast(owner.getString(R.string.roadmap_update_done_applied));
        } else if (RoadmapScheduleModel.OUTCOME_NO_CHANGES.equals(outcome)) {
            owner.toast(owner.getString(R.string.roadmap_update_done_no_changes));
        } else {
            owner.toast(owner.getString(R.string.roadmap_update_done_proposal));
        }
    }

    private void syncTrigger() {
        if (headerBtn != null) {
            boolean show = isAvailable();
            headerBtn.setVisibility(show ? View.VISIBLE : View.GONE);
            if (show) {
                boolean running = isRunning();
                headerBtn.setText(
                        running
                                ? R.string.roadmap_updating_btn
                                : R.string.roadmap_update_btn);
                headerBtn.setAlpha(running ? 0.6f : 1f);
            }
        }
        if (onStateChanged != null) onStateChanged.run();
    }
}
