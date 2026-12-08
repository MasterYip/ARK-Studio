/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Pure-Java port of Desktop {@code web/js/session-activity-model.js} (including T-0274 Antigravity
 * subagent/task state reconciliation) for accurate running subagent counts & statuses (T-0387).
 */
public final class SessionActivityModel {
    private static final Set<String> AGENT_TOOLS = new HashSet<>(Arrays.asList(
            "task", "agent", "spawn_agent", "subagent", "dispatch_agent", "invoke_subagent"));
    private static final Set<String> KILL_TOOLS = new HashSet<>(Arrays.asList(
            "killshell", "killbash", "taskstop", "kill_shell", "stop_task"));
    private static final Set<String> OUTPUT_TOOLS = new HashSet<>(Arrays.asList(
            "bashoutput", "taskoutput", "bash_output", "task_output"));

    private static final Set<String> COMPLETED_STATES = new HashSet<>(Arrays.asList(
            "completed", "complete", "done", "success", "succeeded", "ok", "finished", "exited"));
    private static final Set<String> FAILED_STATES = new HashSet<>(Arrays.asList(
            "failed", "error", "errored", "failure", "timeout", "timed_out"));
    private static final Set<String> STOPPED_STATES = new HashSet<>(Arrays.asList(
            "killed", "stopped", "cancelled", "canceled", "interrupted", "aborted"));
    private static final Set<String> RUNNING_STATES = new HashSet<>(Arrays.asList(
            "running", "started", "in_progress", "pending", "queued", "async_launched", "launched"));

    private static final Pattern WITH_TASK_ID_RE = Pattern.compile(
            "\\bwith task id:\\s*([A-Za-z0-9_./:-]+?)[.,]?(?:\\s|$)", Pattern.CASE_INSENSITIVE);
    private static final Pattern LINE_TASK_RE = Pattern.compile(
            "(?:^|\\n)Task:\\s*([A-Za-z0-9_./:-]+?)[.,]?(?:\\s|$)", Pattern.CASE_INSENSITIVE);
    private static final Pattern WITH_ID_RE = Pattern.compile(
            "\\bwith ID:\\s*([A-Za-z0-9_./:-]+?)[.,]?(?:\\s|$)", Pattern.CASE_INSENSITIVE);
    private static final Pattern AGENT_ID_RE = Pattern.compile(
            "\\bagentId:\\s*([A-Za-z0-9_./:-]+)", Pattern.CASE_INSENSITIVE);
    private static final Pattern SHELL_TASK_ID_RE = Pattern.compile(
            "\\b(?:shell|task) id:\\s*([A-Za-z0-9_./:-]+?)[.,]?(?:\\s|$)", Pattern.CASE_INSENSITIVE);
    private static final Pattern JSON_CONV_ID_RE = Pattern.compile(
            "\"conversation(?:Id|_id)\"\\s*:\\s*\"([A-Za-z0-9_.-]+)\"", Pattern.CASE_INSENSITIVE);
    private static final Pattern PLAIN_CONV_ID_RE = Pattern.compile(
            "\\bconversation[_ ]?id:\\s*([A-Za-z0-9_.-]+)", Pattern.CASE_INSENSITIVE);

    private static final Pattern STATUS_TAG_RE = Pattern.compile(
            "<status>\\s*([a-z_]+)\\s*</status>", Pattern.CASE_INSENSITIVE);
    private static final Pattern STATUS_FIELD_RE = Pattern.compile(
            "\"status\"\\s*:\\s*\"([a-z_]+)\"|\\bstatus:\\s*([a-z_]+)", Pattern.CASE_INSENSITIVE);

    private static final Pattern AGY_TASK_NOTICE_RE = Pattern.compile(
            "Task id \"([^\"]+)\" (finished with result:|was cancel+ed(?:\\s+with result:)?)",
            Pattern.CASE_INSENSITIVE);
    private static final Pattern AGY_NONZERO_EXIT_RE = Pattern.compile(
            "Command exited with code\\s+(?!0\\b)-?\\d+", Pattern.CASE_INSENSITIVE);
    private static final Pattern BG_TASK_OUT_RE = Pattern.compile(
            "\\bbackground task with task id:", Pattern.CASE_INSENSITIVE);

    private SessionActivityModel() {}

    /** Normalized sub-agent entry derived from transcript activity or an ARK child session. */
    public static final class Entry {
        public final String key;
        public final String id;
        public final String itemId;
        public final String sessionId;
        public final String label;
        public String status; // running | completed | failed | stopped

        Entry(String key, String id, String itemId, String sessionId, String label, String status) {
            this.key = key;
            this.id = id;
            this.itemId = itemId;
            this.sessionId = sessionId;
            this.label = label;
            this.status = status;
        }
    }

    /** Aggregated sub-agent activity summary for one session. */
    public static final class Summary {
        public final List<Entry> subagents;
        public final int runningSubagents;
        public final int runningArkChildren;

        Summary(List<Entry> subagents, int runningSubagents, int runningArkChildren) {
            this.subagents = Collections.unmodifiableList(subagents);
            this.runningSubagents = runningSubagents;
            this.runningArkChildren = runningArkChildren;
        }
    }

    /** Returns {@code true} if {@code name} is a sub-agent launch tool (aligned with Desktop). */
    public static boolean isAgentTool(JSONObject item) {
        if (item == null) return false;
        String name = lower(item.optString("name", ""));
        if (AGENT_TOOLS.contains(name)) return true;
        JSONObject task = item.optJSONObject("task");
        return task != null && "agent".equals(lower(task.optString("type", "")));
    }

    /** Normalizes raw task/subagent statuses onto {@code running|completed|failed|stopped} or {@code ""}. */
    public static String normalizeTaskStatus(String raw) {
        String s = lower(raw);
        if (s.isEmpty()) return "";
        if (COMPLETED_STATES.contains(s)) return "completed";
        if (FAILED_STATES.contains(s)) return "failed";
        if (STOPPED_STATES.contains(s)) return "stopped";
        if (RUNNING_STATES.contains(s)) return "running";
        return "";
    }

    /**
     * Unified priority rank for subagent & child-session lists (T-0404):
     * {@code 0 = running/starting/active}, {@code 1 = failed/errored},
     * {@code 2 = idle/queued/stopping}, {@code 3 = completed/done}, {@code 4 = stopped/other}.
     */
    public static int statusSortRank(String raw) {
        String s = lower(raw);
        if (s.isEmpty()) return 4;
        if ("running".equals(s) || "starting".equals(s) || "active".equals(s)
                || "in_progress".equals(s) || "launched".equals(s) || "async_launched".equals(s)) {
            return 0;
        }
        if (FAILED_STATES.contains(s) || "blocked".equals(s)) return 1;
        if ("idle".equals(s) || "queued".equals(s) || "pending".equals(s)
                || "stopping".equals(s) || "review".equals(s)) {
            return 2;
        }
        if (COMPLETED_STATES.contains(s)) return 3;
        return 4;
    }

    /** True when {@code raw} represents a live actively executing subagent or child session. */
    public static boolean isRunningStatus(String raw) {
        return statusSortRank(raw) == 0;
    }

    /**
     * Sorts subagent or child-session rows so actively running entries appear first, followed by
     * failed, idle/queued, completed, and stopped entries; within each status tier, newer entries
     * (later in the original chronological list) appear first.
     */
    public static <T> List<T> sortByStatus(List<T> items, java.util.function.Function<T, String> statusOf) {
        if (items == null || items.isEmpty()) return Collections.emptyList();
        int n = items.size();
        List<Integer> indices = new ArrayList<>(n);
        for (int i = 0; i < n; i++) indices.add(i);
        indices.sort((ia, ib) -> {
            T a = items.get(ia);
            T b = items.get(ib);
            int ra = statusSortRank(a == null ? "" : statusOf.apply(a));
            int rb = statusSortRank(b == null ? "" : statusOf.apply(b));
            if (ra != rb) return Integer.compare(ra, rb);
            return Integer.compare(ib, ia);
        });
        List<T> out = new ArrayList<>(n);
        for (int idx : indices) out.add(items.get(idx));
        return out;
    }

    /** Convenience overload sorting {@link Entry} rows with running-first, newest-first order. */
    public static List<Entry> sortSubagentEntries(List<Entry> entries) {
        return sortByStatus(entries, e -> e.status);
    }

    /**
     * Maps {@code manage_subagents(Action="list")} states onto ARK's four states:
     * {@code "idle"} means the sub-agent finished its turn and is waiting ({@code "completed"}).
     */
    public static String mapSubagentListState(String raw) {
        String s = lower(raw);
        if ("idle".equals(s)) return "completed";
        return normalizeTaskStatus(s);
    }

    /**
     * Returns {@code true} only when an ARK child session is genuinely executing right now
     * ({@code running} / {@code starting}, or {@code idle} while its own background work is busy).
     * Plain {@code idle} and {@code stopping} child sessions are excluded.
     */
    public static boolean isRunningChildSession(JSONObject child) {
        if (child == null) return false;
        String st = lower(child.optString("status", ""));
        if ("running".equals(st) || "starting".equals(st)) return true;
        if ("idle".equals(st)) {
            JSONObject busy = child.optJSONObject("busy");
            if (busy != null && (busy.optInt("subagents", 0) > 0 || busy.optInt("background", 0) > 0)) {
                return true;
            }
        }
        return false;
    }

    /**
     * Computes accurate running sub-agent count for {@code session}, reconciling
     * {@code transcript.activity} / {@code transcript.items} (with Antigravity {@code manage_subagents}
     * updates) and live ARK child sessions. Returns {@code 0} whenever the parent session has ended.
     */
    public static int countRunningSubagents(
            JSONObject transcript, JSONObject session, List<JSONObject> allSessions) {
        if (session != null && !Transcript.isActive(session)) return 0;

        JSONArray source = extractTranscriptActivity(transcript);
        Summary summary = summarize(source, session, allSessions);
        if (source != null) {
            return summary.runningSubagents;
        }
        // Before the first transcript page arrives, fall back to live running child sessions / busy count.
        int busySubagents = 0;
        if (session != null) {
            JSONObject busy = session.optJSONObject("busy");
            if (busy != null) busySubagents = Math.max(0, busy.optInt("subagents", 0));
        }
        return Math.max(summary.runningArkChildren, busySubagents);
    }

    /** Derives the full sub-agent entry list and running counts from {@code transcript} + {@code allSessions}. */
    public static Summary summarize(
            JSONObject transcript, JSONObject session, List<JSONObject> allSessions) {
        return summarize(extractTranscriptActivity(transcript), session, allSessions);
    }

    private static JSONArray extractTranscriptActivity(JSONObject transcript) {
        if (transcript == null) return null;
        JSONArray activity = transcript.optJSONArray("activity");
        if (activity != null) return activity;
        return transcript.optJSONArray("items");
    }

    private static Summary summarize(
            JSONArray items, JSONObject session, List<JSONObject> allSessions) {
        List<Entry> entries = new ArrayList<>();
        Map<String, Entry> byTask = new LinkedHashMap<>();
        boolean sessionActive = session == null || Transcript.isActive(session);

        if (items != null) {
            for (int i = 0; i < items.length(); i++) {
                JSONObject item = items.optJSONObject(i);
                if (item == null) continue;
                String type = lower(item.optString("type", ""));

                if ("task".equals(type)) {
                    JSONObject task = item.optJSONObject("task");
                    if (task == null) continue;
                    String id = safe(task.optString("id", ""));
                    Entry existing = id.isEmpty() ? null : byTask.get(id);
                    String norm = normalizeTaskStatus(task.optString("status", ""));
                    if (existing != null) {
                        if (!norm.isEmpty()) existing.status = norm;
                        continue;
                    }
                    if (!"agent".equals(lower(task.optString("type", "")))) continue;
                    String label = firstLine(firstNonEmpty(
                            task.optString("description", ""),
                            task.optString("summary", ""),
                            id));
                    Entry e = new Entry(
                            "task:" + (id.isEmpty() ? item.optString("id", String.valueOf(i)) : id),
                            id,
                            safe(item.optString("id", "")),
                            "",
                            label,
                            norm.isEmpty() ? "running" : norm);
                    entries.add(e);
                    if (!id.isEmpty()) byTask.put(id, e);
                    continue;
                }

                if ("notice".equals(type) && "task".equals(lower(item.optString("level", "")))) {
                    String tid = safe(item.optString("task_id", ""));
                    Entry existing = tid.isEmpty() ? null : byTask.get(tid);
                    String norm = normalizeTaskStatus(item.optString("task_status", ""));
                    if (existing != null && !norm.isEmpty()) {
                        existing.status = norm;
                    } else if (existing == null) {
                        applySystemTaskNotices(firstNonEmpty(
                                textOf(item.opt("text")), textOf(item.opt("summary"))), byTask);
                    }
                    continue;
                }

                if ("user".equals(type) || "notice".equals(type) || "system".equals(type)
                        || ("message".equals(type)
                        && ("user".equals(lower(item.optString("role", "")))
                        || "system".equals(lower(item.optString("role", "")))))) {
                    applySystemTaskNotices(firstNonEmpty(
                            textOf(item.opt("text")),
                            textOf(item.opt("content")),
                            textOf(item.opt("summary"))), byTask);
                    continue;
                }

                if (!"tool".equals(type)) continue;
                String name = lower(item.optString("name", ""));
                JSONObject input = Transcript.inputObject(item);
                String itemStatus = lower(item.optString("status", ""));

                if (KILL_TOOLS.contains(name)) {
                    if (!"error".equals(itemStatus)) {
                        Entry e = byTask.get(targetId(input));
                        if (e != null) e.status = "stopped";
                    }
                    continue;
                }

                if ("manage_subagents".equals(name)) {
                    if (!"error".equals(itemStatus)) {
                        String action = lower(firstNonEmpty(
                                input.optString("Action", ""), input.optString("action", "")));
                        if ("kill".equals(action)) {
                            for (String cid : collectConversationIds(input)) {
                                Entry e = byTask.get(cid);
                                if (e != null) e.status = "stopped";
                            }
                        } else if ("kill_all".equals(action)) {
                            for (Entry e : entries) {
                                if ("running".equals(e.status)) e.status = "stopped";
                            }
                        } else if ("list".equals(action) || action.isEmpty()) {
                            JSONArray rows = extractJsonArray(item.opt("output"));
                            for (int r = 0; r < rows.length(); r++) {
                                JSONObject row = rows.optJSONObject(r);
                                if (row == null) continue;
                                String cid = firstNonEmpty(
                                        row.optString("conversationId", ""),
                                        row.optString("conversation_id", ""),
                                        row.optString("id", ""));
                                if (cid.isEmpty()) continue;
                                String mapped = mapSubagentListState(firstNonEmpty(
                                        row.optString("state", ""), row.optString("status", "")));
                                Entry e = byTask.get(cid);
                                if (e != null && !mapped.isEmpty()) {
                                    e.status = mapped;
                                }
                            }
                        }
                    }
                    continue;
                }

                if (OUTPUT_TOOLS.contains(name)) {
                    Entry e = byTask.get(targetId(input));
                    if (e != null && item.has("output")) {
                        String outSt = outputStatus(item.opt("output"));
                        if (!outSt.isEmpty()) e.status = outSt;
                    }
                    continue;
                }

                if (!isAgentTool(item)) continue;
                JSONObject task = item.optJSONObject("task");
                boolean background = isBackgroundTool(item, input, task);
                String toolStatus = "error".equals(itemStatus) ? "failed"
                        : "running".equals(itemStatus) ? "running" : "completed";
                String taskStatus = task == null ? "" : normalizeTaskStatus(task.optString("status", ""));
                String status;
                if (!taskStatus.isEmpty()) {
                    status = taskStatus;
                } else if (background) {
                    status = "failed".equals(toolStatus) ? "failed" : "running";
                } else {
                    status = toolStatus;
                }
                String taskId = backgroundId(item, input, task);
                String label = firstLine(firstNonEmpty(
                        input.optString("description", ""),
                        task == null ? "" : task.optString("description", ""),
                        input.optString("Role", ""),
                        input.optString("role", ""),
                        input.optString("prompt", ""),
                        input.optString("Prompt", ""),
                        input.optString("TypeName", ""),
                        input.optString("type_name", ""),
                        item.optString("name", "")));
                Entry e = new Entry(
                        "tool:" + item.optString("id", String.valueOf(i)),
                        taskId,
                        safe(item.optString("id", "")),
                        "",
                        label,
                        status);
                entries.add(e);
                if (!taskId.isEmpty()) byTask.put(taskId, e);
            }
        }

        if (!sessionActive) {
            for (Entry e : entries) {
                if ("running".equals(e.status)) e.status = "stopped";
            }
        }

        int runningArkChildren = 0;
        String parentId = session == null ? "" : safe(session.optString("id", ""));
        if (!parentId.isEmpty() && allSessions != null) {
            for (JSONObject child : allSessions) {
                if (child == null) continue;
                if (!parentId.equals(safe(child.optString("parent_id", "")))) continue;
                String cid = safe(child.optString("id", ""));
                String childSt = lower(child.optString("status", ""));
                String mapped;
                if (isRunningChildSession(child)) {
                    mapped = "running";
                    runningArkChildren++;
                } else if ("errored".equals(childSt)) {
                    mapped = "failed";
                } else if ("stopped".equals(childSt) && child.has("exit_code")
                        && !child.isNull("exit_code") && child.optInt("exit_code", 0) != 0) {
                    mapped = "stopped";
                } else {
                    mapped = "completed";
                }
                entries.add(new Entry(
                        "session:" + cid,
                        cid,
                        "",
                        cid,
                        firstNonEmpty(child.optString("title", ""), cid),
                        mapped));
            }
        }

        int runningSubagents = 0;
        for (Entry e : entries) {
            if ("running".equals(e.status)) runningSubagents++;
        }
        return new Summary(entries, runningSubagents, runningArkChildren);
    }

    private static boolean isBackgroundTool(JSONObject item, JSONObject input, JSONObject task) {
        if (task != null && task.optBoolean("background", false)) return true;
        if (input != null && (input.optBoolean("run_in_background", false)
                || input.optBoolean("IsDaemon", false)
                || input.optBoolean("is_daemon", false))) {
            return true;
        }
        JSONObject meta = item.optJSONObject("meta");
        if (meta != null && meta.optBoolean("isAsync", false)) return true;
        String name = lower(item.optString("name", ""));
        if ("invoke_subagent".equals(name)) return true;
        String out = textOf(item.opt("output"));
        return !out.isEmpty() && BG_TASK_OUT_RE.matcher(out).find();
    }

    private static String backgroundId(JSONObject item, JSONObject input, JSONObject task) {
        JSONObject meta = item.optJSONObject("meta");
        String direct = firstNonEmpty(
                task == null ? "" : task.optString("id", ""),
                meta == null ? "" : meta.optString("backgroundTaskId", ""),
                meta == null ? "" : meta.optString("background_task_id", ""),
                meta == null ? "" : meta.optString("shellId", ""),
                meta == null ? "" : meta.optString("bash_id", ""),
                meta == null ? "" : meta.optString("task_id", ""),
                meta == null ? "" : meta.optString("agentId", ""),
                meta == null ? "" : meta.optString("agent_id", ""),
                meta == null ? "" : meta.optString("conversationId", ""),
                meta == null ? "" : meta.optString("conversation_id", ""),
                input == null ? "" : input.optString("conversation_id", ""),
                input == null ? "" : input.optString("conversationId", ""));
        if (!direct.isEmpty()) return direct;
        String output = textOf(item.opt("output"));
        if (output.isEmpty()) return "";
        for (Pattern p : new Pattern[]{
                WITH_TASK_ID_RE, LINE_TASK_RE, WITH_ID_RE, AGENT_ID_RE,
                SHELL_TASK_ID_RE, JSON_CONV_ID_RE, PLAIN_CONV_ID_RE}) {
            Matcher m = p.matcher(output);
            if (m.find()) return safe(m.group(1));
        }
        return "";
    }

    private static String targetId(JSONObject input) {
        if (input == null) return "";
        return firstNonEmpty(
                input.optString("shell_id", ""),
                input.optString("bash_id", ""),
                input.optString("task_id", ""),
                input.optString("TaskId", ""),
                input.optString("taskId", ""),
                input.optString("agent_id", ""),
                input.optString("conversation_id", ""),
                input.optString("conversationId", ""),
                input.optString("ConversationId", ""),
                input.optString("id", ""));
    }

    private static List<String> collectConversationIds(JSONObject input) {
        List<String> ids = new ArrayList<>();
        if (input == null) return ids;
        for (String key : new String[]{"ConversationIds", "conversation_ids", "conversationIds"}) {
            JSONArray arr = input.optJSONArray(key);
            for (int i = 0; arr != null && i < arr.length(); i++) {
                String v = safe(arr.optString(i, ""));
                if (!v.isEmpty()) ids.add(v);
            }
        }
        String single = targetId(input);
        if (!single.isEmpty()) ids.add(single);
        return ids;
    }

    private static void applySystemTaskNotices(String text, Map<String, Entry> byTask) {
        if (text == null || !text.contains("Task")) return;
        Matcher m = AGY_TASK_NOTICE_RE.matcher(text);
        List<int[]> spans = new ArrayList<>();
        List<String> ids = new ArrayList<>();
        List<String> kinds = new ArrayList<>();
        while (m.find()) {
            spans.add(new int[]{m.start(), m.end()});
            ids.add(m.group(1));
            kinds.add(m.group(2));
        }
        for (int i = 0; i < spans.size(); i++) {
            Entry e = byTask.get(ids.get(i));
            if (e == null) continue;
            int bodyStart = spans.get(i)[1];
            int bodyEnd = i + 1 < spans.size() ? spans.get(i + 1)[0] : text.length();
            String body = text.substring(bodyStart, bodyEnd);
            if (lower(kinds.get(i)).startsWith("was cancel")) {
                e.status = "stopped";
            } else {
                e.status = AGY_NONZERO_EXIT_RE.matcher(body).find() ? "failed" : "completed";
            }
        }
    }

    private static String outputStatus(Object output) {
        String text = textOf(output);
        if (text.isEmpty()) return "";
        Matcher tag = STATUS_TAG_RE.matcher(text);
        if (tag.find()) return normalizeTaskStatus(tag.group(1));
        Matcher field = STATUS_FIELD_RE.matcher(text);
        if (field.find()) {
            String v = field.group(1) != null ? field.group(1) : field.group(2);
            return normalizeTaskStatus(v);
        }
        return "";
    }

    private static JSONArray extractJsonArray(Object value) {
        String text = textOf(value).trim();
        if (text.isEmpty()) return new JSONArray();
        try {
            if (text.startsWith("[")) return new JSONArray(text);
        } catch (Exception ignored) {}
        int start = text.indexOf('[');
        int end = text.lastIndexOf(']');
        if (start >= 0 && end > start) {
            try {
                return new JSONArray(text.substring(start, end + 1));
            } catch (Exception ignored) {}
        }
        return new JSONArray();
    }

    private static String textOf(Object value) {
        if (value == null || value == JSONObject.NULL) return "";
        if (value instanceof String) return (String) value;
        if (value instanceof JSONArray) {
            JSONArray arr = (JSONArray) value;
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < arr.length(); i++) {
                Object part = arr.opt(i);
                if (i > 0) sb.append('\n');
                if (part instanceof String) sb.append((String) part);
                else if (part instanceof JSONObject) sb.append(((JSONObject) part).optString("text", ""));
            }
            return sb.toString();
        }
        if (value instanceof JSONObject) {
            JSONObject obj = (JSONObject) value;
            if (obj.has("text") && obj.opt("text") instanceof String) return obj.optString("text", "");
            return obj.toString();
        }
        return String.valueOf(value);
    }

    private static String firstLine(String s) {
        if (s == null) return "";
        for (String line : s.split("\\r?\\n")) {
            String trimmed = line.trim();
            if (!trimmed.isEmpty()) {
                return trimmed.length() > 120 ? trimmed.substring(0, 119) + "…" : trimmed;
            }
        }
        return "";
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            String s = safe(v);
            if (!s.isEmpty()) return s;
        }
        return "";
    }

    private static String lower(String s) {
        return safe(s).toLowerCase(Locale.ROOT);
    }

    private static String safe(String s) {
        if (s == null) return "";
        String t = s.trim();
        return "null".equalsIgnoreCase(t) ? "" : t;
    }
}
