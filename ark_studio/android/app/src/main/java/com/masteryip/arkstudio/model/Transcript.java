/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Port of the Runs thread model in {@code web/js/session-model.js}: the server
 * already merges tool results into their calls, so the client only groups
 * consecutive tools, inserts turn separators and classifies items.
 */
public final class Transcript {
    public static final List<String> ACTIVE = Arrays.asList("starting", "running", "idle", "stopping");

    private Transcript() {
    }

    /** One rendered block of the thread. */
    public static final class Block {
        public final String kind;
        public final String key;
        public final JSONObject item;
        public final List<JSONObject> items;
        public final String at;

        Block(String kind, String key, JSONObject item, List<JSONObject> items, String at) {
            this.kind = kind;
            this.key = key;
            this.item = item;
            this.items = items;
            this.at = at;
        }
    }

    public static boolean isActive(JSONObject session) {
        return session != null && ACTIVE.contains(session.optString("status", ""));
    }

    public static boolean isActiveStatus(String status) {
        return ACTIVE.contains(status);
    }

    /**
     * Port of {@code sessionPhase()} in {@code web/js/session-model.js} (T-0475):
     * distinguishes a running turn ({@code "turn"}) from a long-lived stream session between
     * turns ({@code "waiting"}), {@code "starting"}, {@code "stopping"}, or non-live status.
     */
    public static String sessionPhase(JSONObject session) {
        if (session == null) return "stopped";
        String raw = session.optString("status", "");
        if (!isActive(session)) return raw.isEmpty() ? "stopped" : raw;
        if ("starting".equals(raw) || "stopping".equals(raw)) return raw;
        JSONObject cap = session.optJSONObject("capabilities");
        if (cap != null && cap.optBoolean("stream_input", false) && "idle".equals(raw)) {
            return "waiting";
        }
        return "turn";
    }

    /** Reports whether a person explicitly stopped or closed this session (T-0475). */
    public static boolean isManuallyStopped(JSONObject session) {
        if (session == null) return false;
        return session.optBoolean("closed", false)
                || session.optBoolean("user_ended", false)
                || session.optBoolean("manually_stopped", false);
    }

    /** Extracts {@code turn_end.outcome} ({@code "done"}, {@code "waiting"}, {@code "error"}, or {@code ""}). */
    public static String finishOutcome(JSONObject session) {
        if (session == null) return "";
        JSONObject turnEnd = session.optJSONObject("turn_end");
        if (turnEnd == null) return "";
        String outcome = turnEnd.optString("outcome", "");
        return ("done".equals(outcome) || "error".equals(outcome) || "waiting".equals(outcome))
                ? outcome : "";
    }

    private static String finishedStatus(String outcome) {
        if ("error".equals(outcome)) return "errored";
        if ("waiting".equals(outcome)) return "waiting";
        return "done";
    }

    /**
     * Port of {@code shownStatus()} in {@code web/js/session-model.js} (T-0475):
     * {@code "running"} while a turn or background work runs; {@code "done"}/{@code "waiting"}/
     * {@code "standby"} when a turn ended cleanly without manual stop; {@code "errored"} on failure;
     * {@code "stopped"} only when manually stopped/closed (or legacy non-zero/null exit).
     */
    public static String shownStatus(JSONObject session) {
        if (session == null) return "stopped";
        JSONObject busy = session.optJSONObject("busy");
        int subagents = busy == null ? 0 : Math.max(0, busy.optInt("subagents", 0));
        int background = busy == null ? 0 : Math.max(0, busy.optInt("background", 0));
        return shownStatus(session, subagents, background);
    }

    /** Overload accepting fresher live subagent/background task counts. */
    public static String shownStatus(JSONObject session, int liveSubagents, int liveBackground) {
        if (session == null) return "stopped";
        String phase = sessionPhase(session);
        if ("turn".equals(phase)) return "running";
        String outcome = finishOutcome(session);
        if ("waiting".equals(phase)) {
            return (Math.max(0, liveSubagents) + Math.max(0, liveBackground) > 0)
                    ? "running" : finishedStatus(outcome);
        }
        String raw = session.optString("status", "");
        if ("stopped".equals(raw) && !isManuallyStopped(session)) {
            if (!outcome.isEmpty()) return finishedStatus(outcome);
            if (!session.isNull("exit_code") && session.optInt("exit_code", -1) == 0) {
                return "standby";
            }
        }
        return raw.isEmpty() ? "stopped" : raw;
    }

    /** running &lt; starting &lt; stopping &lt; idle &lt; waiting &lt; errored &lt; done &lt; standby &lt; stopped &lt; archived. */
    public static int sortRank(String status) {
        switch (status == null ? "" : status) {
            case "running": return 0;
            case "starting": return 1;
            case "stopping": return 2;
            case "idle": return 3;
            case "waiting": return 4;
            case "errored": return 5;
            case "done": return 6;
            case "standby": return 7;
            case "stopped": return 8;
            case "archived": return 9;
            default: return 10;
        }
    }

    public static List<JSONObject> sortSessions(JSONArray sessions) {
        List<JSONObject> out = new ArrayList<>();
        for (int i = 0; sessions != null && i < sessions.length(); i++) {
            JSONObject s = sessions.optJSONObject(i);
            if (s != null) out.add(s);
        }
        out.sort((a, b) -> {
            int rank = sortRank(shownStatus(a)) - sortRank(shownStatus(b));
            if (rank != 0) return rank;
            return b.optString("last_activity_at", "").compareTo(a.optString("last_activity_at", ""));
        });
        return out;
    }

    public static boolean linkedTo(JSONObject session, String uid) {
        if (uid == null || uid.isEmpty()) return false;
        if (uid.equals(session.optString("task_ref"))) return true;
        JSONArray refs = session.optJSONArray("linked_units");
        for (int i = 0; refs != null && i < refs.length(); i++) {
            Object ref = refs.opt(i);
            if (uid.equals(ref instanceof JSONObject ? ((JSONObject) ref).optString("uid") : ref)) return true;
        }
        return false;
    }

    public static List<Block> threadBlocks(JSONArray items) {
        List<Block> blocks = new ArrayList<>();
        List<JSONObject> tools = null;
        for (int index = 0; items != null && index < items.length(); index++) {
            JSONObject item = items.optJSONObject(index);
            if (item == null) continue;
            String type = item.optString("type", "");
            String rawId = item.optString("id", "").trim();
            String id = !rawId.isEmpty() ? rawId
                    : ("error".equals(type) ? stableErrorKey(item) : String.valueOf(index));
            if (type.equals("tool")) {
                if (tools == null) {
                    tools = new ArrayList<>();
                    if (index == 0) separator(blocks, item);
                    blocks.add(new Block("tools", "tools-" + id, null, tools, null));
                }
                tools.add(item);
                continue;
            }
            tools = null;
            if (type.equals("message") && "user".equals(item.optString("role"))) {
                separator(blocks, item);
                blocks.add(new Block("user", id, item, null, null));
                continue;
            }
            if (index == 0) separator(blocks, item);
            String kind;
            if (type.equals("message")) kind = "assistant";
            else if (type.equals("error")) kind = "error";
            else if (type.equals("permission")) kind = "permission";
            else if (type.equals("notice") && "reasoning".equals(item.optString("level"))) kind = "reasoning";
            else kind = "notice";
            blocks.add(new Block(kind, id, item, null, null));
        }
        return blocks;
    }

    private static String stableErrorKey(JSONObject item) {
        String at = item.optString("at", "");
        String text = item.optString("text", "");
        long h = 0xcbf29ce484222325L;
        for (int i = 0; i < at.length(); i++) { h ^= at.charAt(i); h *= 0x100000001b3L; }
        h ^= 0xffL; h *= 0x100000001b3L;
        for (int i = 0; i < text.length(); i++) { h ^= text.charAt(i); h *= 0x100000001b3L; }
        return "err-" + Long.toHexString(h) + "-" + text.length();
    }

    private static void separator(List<Block> blocks, JSONObject item) {
        String at = item.optString("at", "");
        if (at.isEmpty()) return;
        if (!blocks.isEmpty() && blocks.get(blocks.size() - 1).kind.equals("separator")) return;
        blocks.add(new Block("separator", "sep-" + item.optString("id"), null, null, at));
    }

    // ---------------------------------------------------------------- tools

    static JSONObject inputObject(JSONObject item) {
        Object input = item.opt("input");
        if (input instanceof JSONObject) return (JSONObject) input;
        if (input instanceof String) {
            String text = ((String) input).trim();
            if (text.startsWith("{")) {
                try {
                    return new JSONObject(text);
                } catch (JSONException plain) {
                    return new JSONObject();
                }
            }
        }
        return new JSONObject();
    }

    private static final Pattern SHELL_NAME = Pattern.compile(
            "^(shell|bash|exec|command|run|terminal|powershell|sh)$", Pattern.CASE_INSENSITIVE);

    public static String toolCommand(JSONObject item) {
        JSONObject input = inputObject(item);
        Object value = input.has("command") ? input.opt("command")
                : input.has("cmd") ? input.opt("cmd")
                : input.has("script") ? input.opt("script") : input.opt("argv");
        if (value instanceof JSONArray) {
            JSONArray array = (JSONArray) value;
            StringBuilder out = new StringBuilder();
            for (int i = 0; i < array.length(); i++) {
                if (i > 0) out.append(' ');
                out.append(array.opt(i));
            }
            return out.toString();
        }
        if (value instanceof String) return (String) value;
        Object raw = item.opt("input");
        if (raw instanceof String && SHELL_NAME.matcher(item.optString("name", "")).matches()) return (String) raw;
        return "";
    }

    private static final Pattern EDIT = Pattern.compile(
            "(apply_?patch|edit|write|patch|str_replace|create_file|multiedit|notebookedit|file_change)");
    private static final Pattern SEARCH = Pattern.compile(
            "(grep|search|glob|find|ripgrep|^rg$|^ls$|list_dir|web_search|websearch)");
    private static final Pattern READ = Pattern.compile("(read|view|^cat$|open_file|fetch|webfetch)");
    private static final Pattern COMMAND = Pattern.compile(
            "(shell|bash|exec|command|^run|terminal|powershell|^sh$|local_shell)");

    public static String toolKind(JSONObject item) {
        String name = item.optString("name", "").toLowerCase(Locale.ROOT);
        if (EDIT.matcher(name).find()) return "edit";
        if (SEARCH.matcher(name).find()) return "search";
        if (READ.matcher(name).find()) return "read";
        if (COMMAND.matcher(name).find() || !toolCommand(item).isEmpty()) return "command";
        return "other";
    }

    private static final Pattern PATCH_FILE = Pattern.compile(
            "^\\*\\*\\* (?:Update|Add|Delete) File: (.+)$", Pattern.MULTILINE);

    public static List<String> toolPaths(JSONObject item) {
        JSONObject input = inputObject(item);
        LinkedHashSet<String> out = new LinkedHashSet<>();
        for (String key : new String[]{"path", "file_path", "filePath", "file", "target_file"}) {
            Object value = input.opt(key);
            if (value instanceof String && !((String) value).isEmpty()) out.add((String) value);
        }
        String patch = input.optString("patch", input.optString("input", ""));
        if (patch.isEmpty() && item.opt("input") instanceof String) patch = item.optString("input");
        Matcher m = PATCH_FILE.matcher(patch);
        while (m.find()) out.add(m.group(1).trim());
        return new ArrayList<>(out);
    }

    /** One-line title for a collapsed tool row, e.g. {@code $ git status} or a file path. */
    public static String toolTitle(JSONObject item) {
        String command = toolCommand(item);
        if (!command.isEmpty()) return "$ " + firstLine(command);
        List<String> paths = toolPaths(item);
        String name = item.optString("name", "tool");
        if (!paths.isEmpty()) return name + " " + paths.get(0);
        JSONObject input = inputObject(item);
        for (String key : new String[]{"pattern", "query", "url", "description"}) {
            String value = input.optString(key, "");
            if (!value.isEmpty()) return name + " " + firstLine(value);
        }
        Object raw = item.opt("input");
        if (raw instanceof String) {
            String summary = firstLine((String) raw);
            if (!summary.isEmpty() && !summary.startsWith("{")) return name + " " + summary;
        }
        return name;
    }

    /** Group header such as "2 commands · 1 search · 1 running". */
    public static String toolSummary(List<JSONObject> tools) {
        int command = 0, edit = 0, search = 0, read = 0, other = 0, running = 0, failed = 0;
        for (JSONObject tool : tools) {
            switch (toolKind(tool)) {
                case "command": command++; break;
                case "edit": edit++; break;
                case "search": search++; break;
                case "read": read++; break;
                default: other++;
            }
            if ("running".equals(tool.optString("status"))) running++;
            if ("error".equals(tool.optString("status"))) failed++;
        }
        List<String> parts = new ArrayList<>();
        if (edit > 0) parts.add(edit + (edit == 1 ? " edit" : " edits"));
        if (command > 0) parts.add(command + (command == 1 ? " command" : " commands"));
        if (search > 0) parts.add(search + (search == 1 ? " search" : " searches"));
        if (read > 0) parts.add(read + (read == 1 ? " read" : " reads"));
        if (other > 0) parts.add(other + (other == 1 ? " tool" : " tools"));
        if (running > 0) parts.add(running + " running");
        if (failed > 0) parts.add(failed + " failed");
        return String.join(" · ", parts);
    }

    /** Tool output as display text (strings verbatim, JSON pretty-ish). */
    public static String outputText(JSONObject item) {
        Object output = item.opt("output");
        if (output == null || output == JSONObject.NULL) return "";
        if (output instanceof String) return (String) output;
        try {
            if (output instanceof JSONObject) return ((JSONObject) output).toString(2);
            if (output instanceof JSONArray) return ((JSONArray) output).toString(2);
        } catch (JSONException ignored) {
            // fall through
        }
        return String.valueOf(output);
    }

    private static String firstLine(String text) {
        String trimmed = text.trim();
        int nl = trimmed.indexOf('\n');
        return nl < 0 ? trimmed : trimmed.substring(0, nl) + " …";
    }

    /** "steer" while the run is active (POST …/steer), otherwise "continue" (POST …/continue). */
    public static String composerMode(JSONObject session) {
        if (session == null) return "none";
        return isActive(session) ? "steer" : "continue";
    }
}
