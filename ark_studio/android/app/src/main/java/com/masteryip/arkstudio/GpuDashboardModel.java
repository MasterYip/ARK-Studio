/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.model.GpuOwnership;

import org.json.JSONArray;
import org.json.JSONObject;

final class GpuDashboardModel {
    static String text(JSONObject object, String key) {
        return object == null || object.isNull(key) ? "" : object.optString(key, "");
    }

    static String serverError(JSONObject server) {
        if (server == null || server.isNull("error")) return "";
        JSONObject nested = server.optJSONObject("error");
        if (nested != null) {
            String message = text(nested, "message");
            return message.isEmpty() ? text(nested, "kind") : message;
        }
        return text(server, "error");
    }

    static final int SOURCE_ALL = 0;
    static final int SOURCE_LOCAL = 1;
    static final int SOURCE_EXTERNAL = 2;

    static boolean isExternalWatch(JSONObject job) {
        return "external_watch".equals(text(job, "execution_mode"));
    }

    static boolean hasCallback(JSONObject job) {
        return job != null && job.optBoolean("callback_enabled", false);
    }

    static String providerLabel(JSONObject job) {
        String raw = text(job, "provider").trim();
        if (raw.isEmpty()) return "";
        String lower = raw.toLowerCase(java.util.Locale.ROOT);
        if ("k8s".equals(lower)) return "K8s";
        if ("slurm".equals(lower)) return "Slurm";
        if ("inspire".equals(lower)) return "Inspire";
        if ("webhook".equals(lower)) return "Webhook";
        return Character.toUpperCase(raw.charAt(0)) + raw.substring(1);
    }

    static String externalSummary(JSONObject job) {
        String extId = text(job, "external_id").trim();
        String extState = text(job, "external_state").trim();
        if (extState.isEmpty()) extState = text(job, "external_status").trim();
        StringBuilder sb = new StringBuilder();
        if (!extId.isEmpty()) sb.append('#').append(extId);
        if (!extState.isEmpty()) {
            if (sb.length() > 0) sb.append(' ');
            sb.append('(').append(extState).append(')');
        }
        return sb.toString();
    }

    static boolean hasExternalJobs(JSONArray jobs) {
        for (JSONObject job : SessionThread.objects(jobs)) {
            if (isExternalWatch(job)) return true;
        }
        return false;
    }

    static boolean matchesSource(JSONObject job, int sourceFilter) {
        if (sourceFilter == SOURCE_LOCAL) return !isExternalWatch(job);
        if (sourceFilter == SOURCE_EXTERNAL) return isExternalWatch(job);
        return true;
    }

    static JSONArray serverJobs(String name, JSONArray jobs) {
        JSONArray result = new JSONArray();
        if (name == null || name.isEmpty()) return result;
        for (JSONObject job : SessionThread.objects(jobs))
            if (!isExternalWatch(job) && name.equals(text(job, "server"))) result.put(job);
        return result;
    }

    static boolean occupied(JSONObject server, JSONArray jobs) {
        JSONObject system = server == null ? null : server.optJSONObject("system");
        if (system == null) return false;
        JSONArray local = serverJobs(text(server, "server"), jobs);
        for (JSONObject gpu : SessionThread.objects(server.optJSONArray("gpus"))) {
            GpuOwnership ownership =
                    GpuOwnership.compute(
                            gpu,
                            system.optJSONArray("processes"),
                            local,
                            system.optBoolean("process_util_available"));
            if (!ownership.jobIds.isEmpty()) return true;
        }
        return false;
    }

    static final int CATEGORY_ALL = 0;
    static final int CATEGORY_WAITING = 1;
    static final int CATEGORY_ACTIVE = 2;
    static final int CATEGORY_ENDED = 3;

    static final class PartitionedJobs {
        final java.util.List<JSONObject> active;
        final java.util.List<JSONObject> ended;

        PartitionedJobs(java.util.List<JSONObject> active, java.util.List<JSONObject> ended) {
            this.active = active;
            this.ended = ended;
        }

        int total() {
            return active.size() + ended.size();
        }
    }

    static int category(JSONObject job) {
        String status = text(job, "status");
        if ("queued".equals(status)) return CATEGORY_WAITING;
        if ("starting".equals(status) || "running".equals(status)) return CATEGORY_ACTIVE;
        return CATEGORY_ENDED;
    }

    static boolean isEnded(JSONObject job) {
        return category(job) == CATEGORY_ENDED;
    }

    static PartitionedJobs partitionJobs(JSONArray jobs, int sourceFilter, int categoryFilter) {
        java.util.ArrayList<JSONObject> active = new java.util.ArrayList<>();
        java.util.ArrayList<JSONObject> ended = new java.util.ArrayList<>();
        for (JSONObject job : SessionThread.objects(jobs)) {
            if (!matchesSource(job, sourceFilter)) continue;
            int cat = category(job);
            if (categoryFilter != CATEGORY_ALL && categoryFilter != cat) continue;
            if (cat == CATEGORY_ENDED) ended.add(job);
            else active.add(job);
        }
        return new PartitionedJobs(active, ended);
    }

    static boolean shouldFoldEndedGroup(int categoryFilter, int endedCount) {
        return categoryFilter == CATEGORY_ALL && endedCount > 0;
    }

    static boolean canKeepSnapshot(com.masteryip.arkstudio.api.ApiException error) {
        if (error == null) return false;
        int status = error.getStatus();
        return error.isNetwork() || error.isUnreachable() || status == 408 || status == 429 || status >= 500;
    }

    static java.util.Set<String> queueTasks(JSONArray jobs) {
        java.util.Set<String> result = new java.util.LinkedHashSet<>();
        for (JSONObject job : SessionThread.objects(jobs)) {
            String id = text(job, "task").trim();
            if (category(job) != 3 && id.matches("(?:[A-Z]{1,6}-)?[0-9]+")) result.add(id);
        }
        return result;
    }

    static String output(JSONObject job) {
        String log = text(job, "log");
        return log.isEmpty() ? text(job, "log_tail") : log;
    }
}
