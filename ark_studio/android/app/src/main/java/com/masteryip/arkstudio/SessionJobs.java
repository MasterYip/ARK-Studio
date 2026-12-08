/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import org.json.JSONArray;
import org.json.JSONObject;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/** Background commands in the transcript, including task records emitted after the call. */
final class SessionJobs {
    final String id;
    String title, detail, status;
    SessionJobs(String id, String title, String detail, String status) {
        this.id = id;
        this.title = title;
        this.detail = detail;
        this.status = status;
    }

    static String text(JSONObject row, String... keys) {
        if (row != null) for (String key : keys) {
            if (!row.isNull(key) && !row.optString(key).isEmpty()) return row.optString(key);
        }
        return "";
    }

    static List<SessionJobs> background(JSONObject transcript, boolean active) {
        List<SessionJobs> jobs = new ArrayList<>();
        if (transcript == null) return jobs;
        JSONArray source = transcript.optJSONArray("activity");
        if (source == null) source = transcript.optJSONArray("items");
        Map<String,SessionJobs> byId = new LinkedHashMap<>();
        for (JSONObject item : SessionThread.objects(source)) {
            JSONObject task = item.optJSONObject("task"), input = item.optJSONObject("input"), meta = item.optJSONObject("meta");
            String type = item.optString("type"), name = text(item, "name").toLowerCase(Locale.ROOT);
            String target = text(input, "shell_id", "bash_id", "task_id", "agent_id", "id");
            if (target.isEmpty()) target = text(item, "task_id");
            SessionJobs previous = byId.get(target);
            if (name.matches("killshell|killbash|taskstop|kill_shell|stop_task")) {
                if (previous != null && !"error".equals(text(item,"status"))) previous.status = "stopped";
                continue;
            }
            if (type.equals("notice") || name.matches("bashoutput|taskoutput|bash_output|task_output")) {
                if (previous != null) {
                    String status = text(item, "task_status");
                    if (!status.isEmpty()) previous.status = status;
                    String line = text(item, "summary", "output", "text");
                    if (!line.isEmpty()) previous.detail = line;
                }
                continue;
            }
            if ((!type.equals("task") && !type.equals("tool")) || SessionThread.agentTool(item)
                    || "agent".equalsIgnoreCase(text(task,"type"))) continue;
            if (!type.equals("task") && (task == null || !task.optBoolean("background"))
                    && (input == null || !input.optBoolean("run_in_background"))
                    && (meta == null || !meta.optBoolean("isAsync"))) continue;
            String id = text(task, "id");
            if (id.isEmpty()) id = text(meta,"taskId","task_id","shellId");
            if (id.isEmpty()) id = item.optString("id");
            String label = text(task,"description");
            if (label.isEmpty()) label = text(input,"description","command");
            if (label.isEmpty()) label = text(item,"name","id");
            String detail = text(task,"summary","last");
            if (detail.isEmpty()) detail = text(input,"command");
            String status = text(task,"status");
            if (status.isEmpty()) status = "error".equals(text(item,"status")) ? "failed" : "running";
            SessionJobs job = byId.get(id);
            if (job == null) {
                job = new SessionJobs(id,label,detail,status);
                byId.put(id,job);
                jobs.add(job);
            } else {
                if (!label.isEmpty()) job.title = label;
                if (!detail.isEmpty()) job.detail = detail;
                job.status = status;
            }
        }
        if (!active) for (SessionJobs job : jobs) if ("running".equals(job.status)) job.status = "stopped";
        return jobs;
    }
}
