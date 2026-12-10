/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.time.Instant;
import java.time.LocalDateTime;
import java.time.OffsetDateTime;
import java.time.ZoneId;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.regex.Pattern;

/**
 * Pure-Java streaming state machine, tool-call target summarizer, reasoning preview extractor,
 * and elapsed-timer formatter for Android ARK Assistant (aligned with web T-0442 / Android T-0443).
 */
public final class AssistantStreamModel {
    public static final int DEFAULT_REASONING_PREVIEW_MAX = 110;
    public static final int DEFAULT_TARGET_MAX = 72;
    private static final Pattern WHITESPACE = Pattern.compile("\\s+");

    private AssistantStreamModel() {}

    /** Canonical streaming phase for the Assistant live status bar and activity rows. */
    public enum Phase {
        IDLE,
        THINKING,
        TOOL,
        WRITING,
        STOPPING
    }

    /** Localized string provider so formatting logic stays 100% pure Java and JVM-testable. */
    public interface Labels {
        String thinking();

        String writing();

        String stopping();

        String reasoning();

        String toolRunning(String toolLabel);

        String toolRunningWithTarget(String toolLabel, String target);

        String toolSteps(int count);

        String toolStepBadge(int stepNumber);

        String toolFailedCount(int failedCount);

        String listSeparator();

        String toolName(String rawName);
    }

    /** Computed header state for the Session-style Assistant tool activity row. */
    public static final class ToolHeader {
        public final boolean empty;
        public final boolean running;
        public final int totalCount;
        public final int failedCount;
        public final String label;
        public final String preview;
        public final String stepBadge;
        public final String failBadge;

        public ToolHeader(
                boolean empty,
                boolean running,
                int totalCount,
                int failedCount,
                String label,
                String preview,
                String stepBadge,
                String failBadge) {
            this.empty = empty;
            this.running = running;
            this.totalCount = totalCount;
            this.failedCount = failedCount;
            this.label = label == null ? "" : label;
            this.preview = preview == null ? "" : preview;
            this.stepBadge = stepBadge == null ? "" : stepBadge;
            this.failBadge = failBadge == null ? "" : failBadge;
        }
    }

    /**
     * Mutable live-run state owned by {@code AssistantThread} during active streaming or reattach.
     * Kept pure Java so full event sequences can be verified in JVM unit tests.
     */
    public static final class LiveState {
        public final StringBuilder answer = new StringBuilder();
        public final StringBuilder reasoning = new StringBuilder();
        public final LinkedHashMap<String, JSONObject> steps = new LinkedHashMap<>();

        private Phase phase = Phase.IDLE;
        private String statusText = "";
        private long startedAtMs;
        private boolean stopping;
        private int reasoningVersion;
        private int toolsVersion;
        private int answerVersion;
        private int statusVersion;

        public Phase phase() {
            return phase;
        }

        public String statusText() {
            return statusText;
        }

        public long startedAtMs() {
            return startedAtMs;
        }

        public boolean isStopping() {
            return stopping;
        }

        public int reasoningVersion() {
            return reasoningVersion;
        }

        public int toolsVersion() {
            return toolsVersion;
        }

        public int answerVersion() {
            return answerVersion;
        }

        public int statusVersion() {
            return statusVersion;
        }

        /** Begins a brand-new locally initiated stream turn. */
        public void startNew(long nowMs) {
            clearBuffers();
            phase = Phase.THINKING;
            statusText = "";
            stopping = false;
            startedAtMs = nowMs > 0L ? nowMs : System.currentTimeMillis();
            statusVersion++;
        }

        /** Begins attaching to an existing server {@code active_run}, preferring {@code started_at}. */
        public void startAttach(Object rawStartedAt, boolean isStopping, long nowMs) {
            clearBuffers();
            startedAtMs = resolveStartedAtMs(rawStartedAt, nowMs);
            stopping = isStopping;
            phase = isStopping ? Phase.STOPPING : Phase.THINKING;
            statusText = "";
            statusVersion++;
        }

        /**
         * Clears replayed buffers before an automatic SSE reattach while preserving
         * {@link #startedAtMs} so the live elapsed timer never jumps back to {@code 0:00}.
         */
        public void resetForReattach() {
            clearBuffers();
            statusText = "";
            phase = stopping ? Phase.STOPPING : Phase.THINKING;
            statusVersion++;
        }

        /** Clears all live state after turn completion, error, clear, or account switch. */
        public void reset() {
            clearBuffers();
            phase = Phase.IDLE;
            statusText = "";
            startedAtMs = 0L;
            stopping = false;
            statusVersion++;
        }

        public void markStopping(String stoppingLabel) {
            stopping = true;
            phase = Phase.STOPPING;
            if (stoppingLabel != null && !stoppingLabel.trim().isEmpty()) {
                statusText = stoppingLabel.trim();
            }
            statusVersion++;
        }

        public void cancelStopping() {
            stopping = false;
            statusText = "";
            if (hasRunningTool()) {
                phase = Phase.TOOL;
            } else if (answer.length() > 0) {
                phase = Phase.WRITING;
            } else {
                phase = Phase.THINKING;
            }
            statusVersion++;
        }

        /** Applies one parsed `/api/chat/stream` JSON event into the live state machine. */
        public void applyEvent(JSONObject event) {
            if (event == null) return;
            String type = event.optString("type", "");
            switch (type) {
                case "stream_start": {
                    long parsed = parseStartedAtMs(event.opt("started_at"));
                    if (parsed > 0L && (startedAtMs <= 0L || parsed < startedAtMs)) {
                        startedAtMs = parsed;
                        statusVersion++;
                    }
                    if (phase == Phase.IDLE) {
                        phase = stopping ? Phase.STOPPING : Phase.THINKING;
                        statusVersion++;
                    }
                    return;
                }
                case "status": {
                    String rawPhase = event.optString("phase", "").trim().toLowerCase(Locale.ROOT);
                    if ("stopping".equals(rawPhase)) {
                        stopping = true;
                        phase = Phase.STOPPING;
                    } else if (!stopping) {
                        if ("writing".equals(rawPhase)) {
                            phase = Phase.WRITING;
                        } else if ("tool".equals(rawPhase)) {
                            phase = Phase.TOOL;
                        } else {
                            phase = Phase.THINKING;
                        }
                    }
                    statusText = event.optString("text", "").trim();
                    statusVersion++;
                    return;
                }
                case "reasoning": {
                    String delta = event.optString("text", "");
                    if (!delta.isEmpty()) {
                        reasoning.append(delta);
                        reasoningVersion++;
                    }
                    if (!stopping) {
                        if (phase != Phase.THINKING || !statusText.isEmpty()) {
                            phase = Phase.THINKING;
                            statusText = "";
                            statusVersion++;
                        }
                    }
                    return;
                }
                case "content": {
                    String delta = event.optString("text", "");
                    if (!delta.isEmpty()) {
                        answer.append(delta);
                        answerVersion++;
                    }
                    if (!stopping) {
                        if (phase != Phase.WRITING || !statusText.isEmpty()) {
                            phase = Phase.WRITING;
                            statusText = "";
                            statusVersion++;
                        }
                    }
                    return;
                }
                case "tool": {
                    String id = event.optString("id", "").trim();
                    if (id.isEmpty()) return;
                    JSONObject existing = steps.get(id);
                    if (existing == null) {
                        steps.put(id, shallowCopy(event));
                    } else {
                        mergeInto(existing, event);
                    }
                    toolsVersion++;
                    if (!stopping) {
                        String st = event.optString("state", "");
                        if ("running".equals(st) || hasRunningTool()) {
                            phase = Phase.TOOL;
                        } else if (answer.length() > 0) {
                            phase = Phase.WRITING;
                        } else {
                            phase = Phase.THINKING;
                        }
                        statusText = "";
                    }
                    statusVersion++;
                    return;
                }
                case "steer_queued": {
                    if (!stopping) {
                        phase = hasRunningTool() ? Phase.TOOL : Phase.THINKING;
                        statusVersion++;
                    }
                    return;
                }
                case "steer_applied": {
                    if (!stopping) {
                        phase = hasRunningTool() ? Phase.TOOL : Phase.THINKING;
                        String applied = event.optString("text", "").trim();
                        if (!applied.isEmpty()) statusText = applied;
                        statusVersion++;
                    }
                    return;
                }
                default:
                    return;
            }
        }

        public boolean hasRunningTool() {
            for (JSONObject step : steps.values()) {
                if (step != null && "running".equals(step.optString("state"))) return true;
            }
            return false;
        }

        public List<JSONObject> stepList() {
            if (steps.isEmpty()) return Collections.emptyList();
            return new ArrayList<>(steps.values());
        }

        /** True when reasoning is actively streaming (including after a mid-turn steer). */
        public boolean isThinkingLive() {
            return !stopping
                    && phase == Phase.THINKING
                    && !hasRunningTool();
        }

        public String reasoningPreview() {
            return summarizeReasoning(reasoning.toString(), DEFAULT_REASONING_PREVIEW_MAX);
        }

        public ToolHeader toolHeader(boolean streaming, String currentProjectId, Labels labels) {
            return buildToolHeader(stepList(), streaming, currentProjectId, labels);
        }

        public String livePhaseText(String currentProjectId, Labels labels) {
            return buildLivePhaseText(
                    phase, stopping, statusText, stepList(), answer.length() > 0, currentProjectId, labels);
        }

        public String formattedElapsed(long nowMs) {
            return formatElapsed(startedAtMs, nowMs);
        }

        /** Builds a fallback persisted assistant message when a stream stops or aborts mid-turn. */
        public JSONObject buildFallbackMessage(boolean interrupted, String errorMessage, String harnessLabel) {
            if (answer.length() == 0 && reasoning.length() == 0 && steps.isEmpty()) return null;
            JSONObject msg = new JSONObject();
            try {
                msg.put("role", "assistant");
                msg.put("content", answer.toString());
                JSONObject meta = new JSONObject();
                if (interrupted) meta.put("interrupted", true);
                if (errorMessage != null && !errorMessage.trim().isEmpty()) {
                    meta.put("error", errorMessage.trim());
                }
                if (reasoning.length() > 0) meta.put("reasoning", reasoning.toString());
                if (harnessLabel != null && !harnessLabel.trim().isEmpty()) {
                    meta.put("harness", harnessLabel.trim());
                }
                msg.put("meta", meta);
                if (!steps.isEmpty()) {
                    JSONArray tools = new JSONArray();
                    for (JSONObject s : steps.values()) tools.put(s);
                    msg.put("tools", tools);
                }
            } catch (JSONException ignored) {}
            return msg;
        }

        private void clearBuffers() {
            if (answer.length() > 0) {
                answer.setLength(0);
                answerVersion++;
            }
            if (reasoning.length() > 0) {
                reasoning.setLength(0);
                reasoningVersion++;
            }
            if (!steps.isEmpty()) {
                steps.clear();
                toolsVersion++;
            }
        }
    }

    /** Parses an ISO-8601 string or numeric epoch seconds/millis into epoch milliseconds, else {@code 0L}. */
    public static long parseStartedAtMs(Object raw) {
        if (raw == null || raw == JSONObject.NULL) return 0L;
        if (raw instanceof Number) {
            double v = ((Number) raw).doubleValue();
            if (!Double.isFinite(v) || v <= 0.0) return 0L;
            return v > 1e11 ? (long) v : (long) (v * 1000.0);
        }
        String clean = String.valueOf(raw).trim();
        if (clean.isEmpty() || "null".equalsIgnoreCase(clean)) return 0L;
        if (clean.matches("\\d{10,13}(\\.\\d+)?")) {
            try {
                double v = Double.parseDouble(clean);
                return v > 1e11 ? (long) v : (long) (v * 1000.0);
            } catch (NumberFormatException ignored) {
                return 0L;
            }
        }
        String normalized = (clean.length() >= 19 && clean.charAt(10) == ' ')
                ? (clean.substring(0, 10) + "T" + clean.substring(11))
                : clean;
        try {
            return OffsetDateTime.parse(normalized).toInstant().toEpochMilli();
        } catch (DateTimeParseException notOffset) {
            try {
                return Instant.parse(normalized).toEpochMilli();
            } catch (DateTimeParseException notInstant) {
                try {
                    return LocalDateTime.parse(normalized).atZone(ZoneId.systemDefault())
                            .toInstant().toEpochMilli();
                } catch (DateTimeParseException failed) {
                    return 0L;
                }
            }
        }
    }

    /** Prefers server {@code active_run.started_at} when valid, falling back to {@code fallbackNowMs}. */
    public static long resolveStartedAtMs(Object rawStartedAt, long fallbackNowMs) {
        long parsed = parseStartedAtMs(rawStartedAt);
        if (parsed > 0L) return parsed;
        return fallbackNowMs > 0L ? fallbackNowMs : System.currentTimeMillis();
    }

    /** Formats elapsed duration since {@code startedAtMs} as compact tabular {@code m:ss} / {@code h:mm:ss}. */
    public static String formatElapsed(long startedAtMs, long nowMs) {
        if (startedAtMs <= 0L) return "";
        long secs = Math.max(0L, (nowMs - startedAtMs) / 1000L);
        long hrs = secs / 3600L;
        long mins = (secs % 3600L) / 60L;
        long rem = secs % 60L;
        if (hrs > 0L) {
            return String.format(Locale.US, "%d:%02d:%02d", hrs, mins, rem);
        }
        return String.format(Locale.US, "%d:%02d", mins, rem);
    }

    /** Extracts a clean single-line preview of the latest non-empty reasoning line. */
    public static String summarizeReasoning(String text) {
        return summarizeReasoning(text, DEFAULT_REASONING_PREVIEW_MAX);
    }

    public static String summarizeReasoning(String text, int maxLen) {
        if (text == null || text.isEmpty()) return "";
        int cap = Math.max(1, maxLen);
        int end = text.length() - 1;
        while (end >= 0) {
            while (end >= 0 && Character.isWhitespace(text.charAt(end))) end--;
            if (end < 0) return "";
            int start = end;
            while (start > 0 && text.charAt(start - 1) != '\n' && text.charAt(start - 1) != '\r') start--;
            String line = text.substring(start, end + 1).trim();
            int prefix = 0;
            while (prefix < line.length()) {
                char ch = line.charAt(prefix);
                if (ch == '-' || ch == '*' || ch == '#' || ch == '>' || Character.isWhitespace(ch)) prefix++;
                else break;
            }
            StringBuilder sb = new StringBuilder(Math.min(line.length() - prefix, cap + 1));
            for (int i = prefix; i < line.length(); i++) {
                char ch = line.charAt(i);
                if (ch != '*' && ch != '_' && ch != '`') sb.append(ch);
            }
            String clean = sb.toString().trim();
            if (!clean.isEmpty()) return clean.length() > cap ? (clean.substring(0, cap) + "…") : clean;
            end = start - 1;
        }
        return "";
    }

    /**
     * Builds a concise human-readable target summary for one Assistant tool call
     * (checks {@code ref}, {@code query}, {@code session_id}, {@code path}, {@code target_id},
     * {@code title}, {@code source -> target}, {@code unit}, {@code type}, and cross-project {@code project}).
     */
    public static String describeToolTarget(JSONObject tool, String currentProjectId) {
        if (tool == null) return "";
        String name = tool.optString("name", "");
        JSONObject args = tool.optJSONObject("args");
        JSONObject result = tool.optJSONObject("result");

        boolean isAgentSess = "message_agent_session".equals(name) || "get_agent_session_status".equals(name);
        String base;
        if (isAgentSess) {
            String title = firstNonEmpty(
                    optClean(result, "session_title"),
                    optClean(result, "title"));
            String sid = firstNonEmpty(
                    optClean(result, "session_id"),
                    optClean(result, "id"),
                    optClean(args, "session_id"));
            base = !title.isEmpty() ? title : sid;
        } else {
            String src = optClean(args, "source");
            String dst = optClean(args, "target");
            String pair = (!src.isEmpty() && !dst.isEmpty()) ? (src + " → " + dst) : "";
            base = firstNonEmpty(
                    optClean(args, "ref"),
                    optClean(args, "query"),
                    optClean(args, "session_id"),
                    optClean(args, "path"),
                    optClean(args, "target_id"),
                    optClean(args, "title"),
                    pair,
                    optClean(args, "unit"),
                    optClean(args, "type"),
                    optClean(result, "uid"));
        }

        String where = resolveToolProjectLabel(tool, currentProjectId);
        String combined;
        if (!base.isEmpty() && !where.isEmpty()) {
            combined = where + " · " + base;
        } else {
            combined = !base.isEmpty() ? base : where;
        }
        return clipSingleLine(combined, DEFAULT_TARGET_MAX);
    }

    /** Computes the Session-style summary header state for the Assistant tool activity row. */
    public static ToolHeader buildToolHeader(
            List<JSONObject> toolsList,
            boolean streaming,
            String currentProjectId,
            Labels labels) {
        if (toolsList == null || toolsList.isEmpty()) {
            return new ToolHeader(true, false, 0, 0, "", "", "", "");
        }
        int count = 0;
        int failed = 0;
        JSONObject runningTool = null;
        JSONObject latest = null;
        for (JSONObject item : toolsList) {
            if (item == null) continue;
            count++;
            latest = item;
            boolean isRun = "running".equals(item.optString("state"));
            if (isRun) {
                runningTool = item;
            } else if (!item.optBoolean("ok", true)) {
                failed++;
            }
        }
        if (count == 0) {
            return new ToolHeader(true, false, 0, 0, "", "", "", "");
        }
        if (streaming && runningTool != null) {
            String activeLabel = labels.toolName(runningTool.optString("name", ""));
            String activeTarget = describeToolTarget(runningTool, currentProjectId);
            String stepBadge = count > 1 ? labels.toolStepBadge(count) : "";
            return new ToolHeader(
                    false,
                    true,
                    count,
                    failed,
                    labels.toolRunning(activeLabel),
                    activeTarget,
                    stepBadge,
                    "");
        }
        String preview;
        if (streaming && latest != null) {
            String latestLabel = labels.toolName(latest.optString("name", ""));
            String latestTarget = describeToolTarget(latest, currentProjectId);
            preview = latestTarget.isEmpty() ? latestLabel : (latestLabel + " · " + latestTarget);
        } else {
            List<String> unique = new ArrayList<>(3);
            for (JSONObject item : toolsList) {
                if (item == null) continue;
                String lbl = labels.toolName(item.optString("name", ""));
                if (!lbl.isEmpty() && !unique.contains(lbl)) {
                    unique.add(lbl);
                    if (unique.size() >= 3) break;
                }
            }
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < unique.size(); i++) {
                if (i > 0) sb.append(labels.listSeparator());
                sb.append(unique.get(i));
            }
            if (count > unique.size() && unique.size() >= 3) sb.append("…");
            preview = sb.toString();
        }
        String failBadge = failed > 0 ? labels.toolFailedCount(failed) : "";
        return new ToolHeader(
                false,
                false,
                count,
                failed,
                labels.toolSteps(count),
                preview,
                "",
                failBadge);
    }

    /** Computes the bottom live status bar phase text while streaming. */
    public static String buildLivePhaseText(
            Phase phase,
            boolean stopping,
            String statusText,
            List<JSONObject> toolsList,
            boolean hasContent,
            String currentProjectId,
            Labels labels) {
        if (stopping || phase == Phase.STOPPING) {
            return labels.stopping();
        }
        JSONObject runningTool = null;
        if (toolsList != null) {
            for (int i = toolsList.size() - 1; i >= 0; i--) {
                JSONObject item = toolsList.get(i);
                if (item != null && "running".equals(item.optString("state"))) {
                    runningTool = item;
                    break;
                }
            }
        }
        if (runningTool != null) {
            String toolLabel = labels.toolName(runningTool.optString("name", ""));
            String target = describeToolTarget(runningTool, currentProjectId);
            return target.isEmpty()
                    ? labels.toolRunning(toolLabel)
                    : labels.toolRunningWithTarget(toolLabel, target);
        }
        if (phase == Phase.WRITING || (phase == Phase.IDLE && hasContent)) {
            return labels.writing();
        }
        if (statusText != null && !statusText.trim().isEmpty()) {
            return statusText.trim();
        }
        return labels.thinking();
    }

    /**
     * Computes a fast structural fingerprint of the Assistant history + harness metadata so
     * {@code onResume} reloads skip tearing down and rebuilding the view tree when nothing changed.
     */
    public static String historySignature(JSONArray messages, JSONObject harness) {
        StringBuilder sb = new StringBuilder(128);
        if (harness != null) {
            sb.append(harness.optBoolean("available", true) ? '1' : '0').append(':').append(harness.optString("label", "")).append('|');
        }
        int len = messages == null ? 0 : messages.length();
        sb.append(len).append('|');
        for (int i = 0; i < len; i++) {
            JSONObject item = messages.optJSONObject(i);
            if (item == null) continue;
            String body = item.optString("content", "");
            JSONObject meta = item.optJSONObject("meta");
            JSONArray tools = item.optJSONArray("tools");
            int tLen = tools == null ? 0 : tools.length();
            sb.append(item.optString("id", "")).append(':').append(item.optString("role", "")).append(':')
                    .append(item.optString("at", "")).append(':').append(body.length()).append(':').append(body.hashCode())
                    .append(':').append(tLen);
            for (int j = 0; j < tLen; j++) {
                JSONObject t = tools.optJSONObject(j);
                if (t == null) continue;
                JSONObject r = t.optJSONObject("result");
                JSONObject rp = r == null ? null : r.optJSONObject("project");
                String proj = rp != null ? (rp.optString("id", "") + "/" + rp.optString("name", "")) : (r == null ? "" : r.optString("project", ""));
                sb.append('[').append(t.optString("id", "")).append(',').append(t.optString("name", "")).append(',')
                        .append(t.optString("state", "")).append(',').append(t.optBoolean("ok", true) ? '1' : '0')
                        .append(',').append(r == null ? "" : r.optString("uid", "")).append(',').append(proj).append(']');
            }
            if (meta != null) {
                String reasoning = meta.optString("reasoning", "");
                JSONArray atts = meta.optJSONArray("attachments");
                int aLen = atts == null ? 0 : atts.length();
                sb.append(':').append(reasoning.length()).append(':').append(reasoning.hashCode())
                        .append(':').append(meta.optString("harness", ""))
                        .append(':').append(meta.optBoolean("steer", false) ? '1' : '0')
                        .append(':').append(meta.optBoolean("interrupted", false) ? '1' : '0')
                        .append(':').append(meta.optString("error", "")).append(':').append(aLen);
                for (int j = 0; j < aLen; j++) {
                    JSONObject a = atts.optJSONObject(j);
                    if (a != null) sb.append('<').append(a.optString("raw_url", "")).append(',').append(a.optString("name", "")).append('>');
                }
            }
            sb.append(';');
        }
        return sb.toString();
    }

    /** Maps server tool names to canonical i18n keys matching web {@code TOOL_KEYS}. */
    public static String toolLabelKey(String rawName) {
        if (rawName == null) return "";
        switch (rawName.trim()) {
            case "create_unit": return "create_unit";
            case "update_unit": return "update_unit";
            case "link_units": return "link_units";
            case "search_units": return "search_units";
            case "dispatch_task": return "dispatch_task";
            case "get_unit": return "get_unit";
            case "list_units": return "list_units";
            case "get_context": return "get_context";
            case "get_infohub_context":
            case "search_infohub":
            case "get_infohub_unit": return "infohub";
            case "list_projects": return "list_projects";
            case "get_neighbors": return "get_neighbors";
            case "search_ark_docs": return "search_docs";
            case "read_ark_doc": return "read_doc";
            case "search_ui_targets": return "search_ui";
            case "locate_ui": return "locate_ui";
            case "list_agent_sessions": return "agent_sessions";
            case "get_agent_session_status": return "agent_status";
            case "message_agent_session": return "agent_message";
            default: return "";
        }
    }

    /** Extracts a human-readable cross-project label when a tool targets another project. */
    private static String resolveToolProjectLabel(JSONObject tool, String currentProjectId) {
        JSONObject result = tool.optJSONObject("result");
        JSONObject args = tool.optJSONObject("args");
        String cur = currentProjectId == null ? "" : currentProjectId.trim();

        JSONObject resProj = result == null ? null : result.optJSONObject("project");
        String resProjId = firstNonEmpty(
                optClean(resProj, "id"),
                optClean(result, "project_id"));
        String resProjName = optClean(resProj, "name");
        if (!resProjId.isEmpty() || !resProjName.isEmpty()) {
            if (!cur.isEmpty() && cur.equals(resProjId)) return "";
            return !resProjName.isEmpty() ? resProjName : resProjId;
        }
        String argProj = optClean(args, "project");
        if (!argProj.isEmpty() && !argProj.equals(cur)) {
            return argProj;
        }
        return "";
    }

    private static String optClean(JSONObject obj, String key) {
        if (obj == null || obj.isNull(key)) return "";
        Object val = obj.opt(key);
        if (val == null || val == JSONObject.NULL) return "";
        if (val instanceof JSONObject || val instanceof JSONArray) return "";
        String s = String.valueOf(val).trim();
        return "null".equalsIgnoreCase(s) ? "" : s;
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.isEmpty()) return v;
        }
        return "";
    }

    private static String clipSingleLine(String raw, int maxLen) {
        if (raw == null || raw.isEmpty()) return "";
        String oneLine = WHITESPACE.matcher(raw).replaceAll(" ").trim();
        return oneLine.length() > maxLen ? (oneLine.substring(0, maxLen) + "…") : oneLine;
    }

    private static JSONObject shallowCopy(JSONObject src) {
        JSONObject copy = new JSONObject();
        mergeInto(copy, src);
        return copy;
    }

    private static void mergeInto(JSONObject dst, JSONObject src) {
        Iterator<String> keys = src.keys();
        while (keys.hasNext()) {
            String key = keys.next();
            try {
                dst.put(key, src.get(key));
            } catch (JSONException ignored) {}
        }
    }
}
