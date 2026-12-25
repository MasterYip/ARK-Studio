/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.Instant;
import java.time.LocalDate;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * Pure-Java scheduled roadmap task filtering, running-state detection, and completion
 * classification mirroring Web {@code schedules-model.js} and {@code roadmap-run-ui.js} (T-0964 / T-0971).
 */
public final class RoadmapScheduleModel {
    public static final String OUTCOME_PROPOSAL = "proposal";
    public static final String OUTCOME_APPLIED = "applied";
    public static final String OUTCOME_NO_CHANGES = "no_changes";
    public static final String OUTCOME_SESSION = "session";
    public static final String OUTCOME_QUEUED = "queued";
    public static final String OUTCOME_FAILED = "failed";
    public static final String OUTCOME_STOPPED = "stopped";
    public static final String OUTCOME_SKIPPED = "skipped";

    public static final String KEY_REASON_NO_ENV = "no_env";
    public static final String KEY_REASON_NOT_ALLOWED = "not_allowed";
    public static final String KEY_REASON_UNSET = "unset";

    public static final String BLOCKED_MSG_OVERRIDE = "override";
    public static final String BLOCKED_MSG_UNSET_ENV = "unset_env";
    public static final String BLOCKED_MSG_UNSET = "unset";
    public static final String BLOCKED_MSG_NOT_ALLOWED_ENV = "not_allowed_env";
    public static final String BLOCKED_MSG_NOT_ALLOWED = "not_allowed";
    public static final String BLOCKED_MSG_NO_ENV = "no_env";

    public static final class TaskItem {
        public final String id;
        public final String name;
        public final String template;
        public final String targetKind;
        public final String mode;
        public final boolean enabled;
        public final boolean running;
        public final boolean canRun;
        public final String blockedReason;
        public final String blockedEnv;
        public final String blockedHint;
        public final String lastRunId;
        public final String lastStatus;
        final int order;

        TaskItem(
                String id,
                String name,
                String template,
                String targetKind,
                String mode,
                boolean enabled,
                boolean running,
                boolean canRun,
                String blockedReason,
                String blockedEnv,
                String blockedHint,
                String lastRunId,
                String lastStatus,
                int order) {
            this.id = id;
            this.name = name;
            this.template = template;
            this.targetKind = targetKind;
            this.mode = mode;
            this.enabled = enabled;
            this.running = running;
            this.canRun = canRun;
            this.blockedReason = blockedReason;
            this.blockedEnv = blockedEnv;
            this.blockedHint = blockedHint;
            this.lastRunId = lastRunId;
            this.lastStatus = lastStatus;
            this.order = order;
        }

        int rank() {
            if (!enabled) return 2;
            return canRun ? 0 : 1;
        }
    }

    private RoadmapScheduleModel() {}

    public static boolean isRoadmapTemplate(String raw) {
        String s = safe(raw).toLowerCase(Locale.ROOT);
        return "roadmap".equals(s) || "roadmap-heartbeat".equals(s) || "line-roadmaps".equals(s);
    }

    public static boolean needsProjectKey(String targetKind) {
        return !"session".equalsIgnoreCase(safe(targetKind));
    }

    /** Whether the schedules payload allows the current caller to trigger roadmap tasks. */
    public static boolean canEditSchedules(JSONObject schedules) {
        return schedules != null && schedules.optBoolean("can_edit", false);
    }

    /** Normalizes a non-ready {@code project_key.reason} to a known key reason (mirroring Web {@code projectKeyState}). */
    public static String normalizeProjectKeyReason(String rawReason) {
        String r = safe(rawReason).toLowerCase(Locale.ROOT);
        if (KEY_REASON_UNSET.equals(r)) return KEY_REASON_UNSET;
        if (KEY_REASON_NOT_ALLOWED.equals(r)) return KEY_REASON_NOT_ALLOWED;
        return KEY_REASON_NO_ENV;
    }

    /**
     * Resolves which localized message variant to display when a roadmap task is blocked by
     * {@code project_key}. Honors a non-empty {@link TaskItem#blockedHint} override first, then
     * maps normalized {@link TaskItem#blockedReason} + {@link TaskItem#blockedEnv}.
     */
    public static String blockedMessageKind(TaskItem task) {
        if (task == null) return BLOCKED_MSG_NO_ENV;
        if (!safe(task.blockedHint).isEmpty()) return BLOCKED_MSG_OVERRIDE;
        String reason = normalizeProjectKeyReason(task.blockedReason);
        boolean hasEnv = !safe(task.blockedEnv).isEmpty();
        if (KEY_REASON_UNSET.equals(reason)) {
            return hasEnv ? BLOCKED_MSG_UNSET_ENV : BLOCKED_MSG_UNSET;
        }
        if (KEY_REASON_NOT_ALLOWED.equals(reason)) {
            return hasEnv ? BLOCKED_MSG_NOT_ALLOWED_ENV : BLOCKED_MSG_NOT_ALLOWED;
        }
        return BLOCKED_MSG_NO_ENV;
    }

    /** Extracts configured roadmap scheduled tasks sorted enabled+runnable, enabled, then disabled. */
    public static List<TaskItem> configuredRoadmapTasks(JSONObject schedules) {
        if (schedules == null) return Collections.emptyList();
        JSONArray tasks = schedules.optJSONArray("tasks");
        if (tasks == null || tasks.length() == 0) return Collections.emptyList();
        JSONArray runs = schedules.optJSONArray("runs");
        JSONObject pk = schedules.optJSONObject("project_key");
        boolean keyReady = pk == null || pk.optBoolean("ready", true);
        String keyReason = keyReady ? "" : normalizeProjectKeyReason(pk.optString("reason", ""));
        String keyEnv = keyReady ? "" : safe(pk.optString("env", ""));
        String keyHint = keyReady ? "" : safe(pk.optString("hint", ""));

        Set<String> runningRunTasks = new HashSet<>();
        if (runs != null) {
            for (int i = 0; i < runs.length(); i++) {
                JSONObject r = runs.optJSONObject(i);
                if (r != null && "running".equalsIgnoreCase(safe(r.optString("status", "")))) {
                    String tid = safe(r.optString("task", ""));
                    if (!tid.isEmpty()) runningRunTasks.add(tid);
                }
            }
        }

        List<TaskItem> matched = new ArrayList<>();
        for (int i = 0; i < tasks.length(); i++) {
            JSONObject t = tasks.optJSONObject(i);
            if (t == null) continue;
            String template = safe(t.optString("template", "")).toLowerCase(Locale.ROOT);
            if (!isRoadmapTemplate(template)) continue;
            String id = safe(t.optString("id", ""));
            String name = safe(t.optString("name", ""));
            if (name.isEmpty()) name = id;
            boolean enabled = t.optBoolean("enabled", false);
            String targetKind =
                    "session".equalsIgnoreCase(safe(t.optString("target_kind", "assistant")))
                            ? "session"
                            : "assistant";
            String mode = safe(t.optString("mode", "suggest")).toLowerCase(Locale.ROOT);
            if (mode.isEmpty()) mode = "suggest";
            JSONObject st = t.optJSONObject("state");
            boolean running =
                    !safe(t.optString("running_since", "")).isEmpty()
                            || (st != null && !safe(st.optString("running_since", "")).isEmpty())
                            || "running".equalsIgnoreCase(safe(t.optString("status", "")))
                            || (st != null && "running".equalsIgnoreCase(safe(st.optString("status", ""))))
                            || (!id.isEmpty() && runningRunTasks.contains(id));
            boolean keyBlocked = needsProjectKey(targetKind) && !keyReady;
            String lastRunId = st == null ? "" : safe(st.optString("last_run_id", ""));
            String lastStatus = st == null ? "" : safe(st.optString("last_status", ""));
            matched.add(
                    new TaskItem(
                            id,
                            name,
                            template,
                            targetKind,
                            mode,
                            enabled,
                            running,
                            !keyBlocked,
                            keyBlocked ? keyReason : "",
                            keyBlocked ? keyEnv : "",
                            keyBlocked ? keyHint : "",
                            lastRunId,
                            lastStatus,
                            i));
        }
        Collections.sort(
                matched,
                Comparator.comparingInt(TaskItem::rank).thenComparingInt(a -> a.order));
        return matched;
    }

    public static boolean isAnyRoadmapTaskRunning(List<TaskItem> tasks) {
        if (tasks == null) return false;
        for (TaskItem item : tasks) {
            if (item != null && item.running) return true;
        }
        return false;
    }

    public static TaskItem findTaskById(List<TaskItem> tasks, String taskId) {
        String wanted = safe(taskId);
        if (tasks == null || wanted.isEmpty()) return null;
        for (TaskItem item : tasks) {
            if (item != null && wanted.equals(item.id)) return item;
        }
        return null;
    }

    /** Finds the latest logged run for {@code taskId} (or across all roadmap tasks if empty). */
    public static JSONObject findLatestRoadmapRun(JSONObject schedules, String taskId) {
        if (schedules == null) return null;
        JSONArray runs = schedules.optJSONArray("runs");
        if (runs == null || runs.length() == 0) return null;
        Set<String> targetIds = new HashSet<>();
        String wanted = safe(taskId);
        if (!wanted.isEmpty()) {
            targetIds.add(wanted);
        } else {
            for (TaskItem item : configuredRoadmapTasks(schedules)) {
                if (!item.id.isEmpty()) targetIds.add(item.id);
            }
        }
        if (targetIds.isEmpty()) return null;

        JSONObject best = null;
        long bestTs = Long.MIN_VALUE;
        for (int i = 0; i < runs.length(); i++) {
            JSONObject r = runs.optJSONObject(i);
            if (r == null || !targetIds.contains(safe(r.optString("task", "")))) continue;
            long ts = runTimestampMs(r);
            boolean rRunning = "running".equalsIgnoreCase(safe(r.optString("status", "")));
            boolean bestRunning =
                    best != null && "running".equalsIgnoreCase(safe(best.optString("status", "")));
            if (best == null || ts > bestTs || (ts == bestTs && rRunning && !bestRunning)) {
                best = r;
                bestTs = ts;
            }
        }
        return best;
    }

    public static JSONObject findRunById(JSONObject schedules, String runId) {
        String wanted = safe(runId);
        if (schedules == null || wanted.isEmpty()) return null;
        JSONArray runs = schedules.optJSONArray("runs");
        if (runs == null) return null;
        for (int i = 0; i < runs.length(); i++) {
            JSONObject r = runs.optJSONObject(i);
            if (r != null && wanted.equals(safe(r.optString("id", "")))) return r;
        }
        return null;
    }

    public static String classifyOutcome(JSONObject run, TaskItem task, String fallbackStatus) {
        String status =
                run != null && !safe(run.optString("status", "")).isEmpty()
                        ? safe(run.optString("status", "")).toLowerCase(Locale.ROOT)
                        : safe(fallbackStatus).toLowerCase(Locale.ROOT);
        if ("failed".equals(status) || "error".equals(status)) return OUTCOME_FAILED;
        if ("stopped".equals(status)) return OUTCOME_STOPPED;
        if ("skipped".equals(status)) return OUTCOME_SKIPPED;
        if ("queued".equals(status)) return OUTCOME_QUEUED;
        String targetKind =
                run != null && !safe(run.optString("target_kind", "")).isEmpty()
                        ? safe(run.optString("target_kind", ""))
                        : (task != null ? task.targetKind : "assistant");
        if ("session".equalsIgnoreCase(targetKind)) return OUTCOME_SESSION;
        boolean hasProposal =
                run != null
                        && (run.optBoolean("can_apply_roadmap", false)
                                || !safe(run.optString("review", "")).isEmpty()
                                || run.optInt("proposals", 0) > 0);
        if (hasProposal) return OUTCOME_PROPOSAL;
        String mode =
                run != null && !safe(run.optString("mode", "")).isEmpty()
                        ? safe(run.optString("mode", ""))
                        : (task != null ? task.mode : "suggest");
        if ("apply".equalsIgnoreCase(mode)) return OUTCOME_APPLIED;
        if (run != null && run.has("proposals") && run.optInt("proposals", -1) == 0) {
            return OUTCOME_NO_CHANGES;
        }
        return OUTCOME_PROPOSAL;
    }

    public static boolean isAlreadyRunningError(int httpStatus, String message) {
        return httpStatus == 409 && safe(message).toLowerCase(Locale.ROOT).contains("running already");
    }

    static long runTimestampMs(JSONObject run) {
        if (run == null) return Long.MIN_VALUE;
        String raw = safe(run.optString("started_at", ""));
        if (raw.isEmpty()) raw = safe(run.optString("finished_at", ""));
        if (raw.isEmpty()) return Long.MIN_VALUE;
        try {
            return Instant.parse(raw).toEpochMilli();
        } catch (Exception ignored) {}
        try {
            return OffsetDateTime.parse(raw.replace(' ', 'T')).toInstant().toEpochMilli();
        } catch (Exception ignored) {}
        try {
            if (raw.length() >= 10) {
                return LocalDate.parse(raw.substring(0, 10)).atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli();
            }
        } catch (Exception ignored) {}
        return Long.MIN_VALUE;
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}
