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

    static JSONArray serverJobs(String name, JSONArray jobs) {
        JSONArray result = new JSONArray();
        if (name == null || name.isEmpty()) return result;
        for (JSONObject job : SessionThread.objects(jobs))
            if (name.equals(text(job, "server"))) result.put(job);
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

    static int category(JSONObject job) {
        String status = text(job, "status");
        if ("queued".equals(status)) return 1;
        if ("starting".equals(status) || "running".equals(status)) return 2;
        return 3;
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
