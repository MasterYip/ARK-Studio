package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ArkClient;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * The tail/known protocol used by the web session stream. A changed tail or agent needs a fresh
 * page.
 */
final class SessionThread {
    /** Initial tail size kept lightweight (16 items) so tapping into a session paints immediately. */
    static final int INITIAL_TAIL = 16;
    /** Number of additional older items fetched on each upward scroll or "Load older" tap. */
    static final int PAGE = 30;
    private String agent = "";
    private int tail = INITIAL_TAIL;
    private JSONObject page;

    String agent() {
        return agent;
    }

    JSONObject page() {
        return page;
    }

    void select(String item) {
        agent = item;
        tail = INITIAL_TAIL;
        page = null;
    }

    void older() {
        tail += PAGE;
        page = null;
    }

    String query() {
        String path = "/transcript?tail=" + tail;
        if (!agent.isEmpty()) path += "&agent=" + ArkClient.enc(agent);
        if (page != null && !page.optString("signature").isEmpty())
            path += "&known=" + ArkClient.enc(page.optString("signature"));
        return path;
    }

    JSONObject accept(JSONObject response) {
        if (!response.optBoolean("unchanged") || page == null) page = response;
        return page;
    }

    static List<JSONObject> objects(JSONArray values) {
        List<JSONObject> result = new ArrayList<>();
        for (int i = 0; values != null && i < values.length(); i++) {
            JSONObject value = values.optJSONObject(i);
            if (value != null) result.add(value);
        }
        return result;
    }

    static boolean agentTool(JSONObject tool) {
        String name = tool.optString("name").toLowerCase(Locale.ROOT);
        return name.equals("agent")
                || name.equals("task")
                || name.equals("spawn_agent")
                || name.equals("subagent")
                || name.equals("dispatch_agent");
    }

    static List<String> forkModes(JSONObject run, JSONObject preset) {
        JSONArray raw = preset == null ? null : preset.optJSONArray("permission_modes");
        if (raw == null) raw = run.optJSONArray("permission_modes");
        JSONObject capabilities = run.optJSONObject("capabilities");
        if (raw == null && capabilities != null) raw = capabilities.optJSONArray("permission_modes");
        if (raw == null && capabilities != null) raw = capabilities.optJSONArray("access_modes");
        if (raw == null) raw = new JSONArray().put("read_only").put("full_access");
        List<String> known = java.util.Arrays.asList("read_only", "plan", "ask", "accept_edits", "full_access");
        List<String> modes = new ArrayList<>();
        for (int i = 0; i < raw.length(); i++) {
            String mode = raw.optString(i);
            if (known.contains(mode) && !modes.contains(mode)) modes.add(mode);
        }
        return modes;
    }

    static List<JSONObject> pendingSteers(JSONArray queue) {
        List<JSONObject> pending = new ArrayList<>();
        for (JSONObject row : objects(queue)) {
            String status = row.optString("status");
            if ("queued".equals(status) || "failed".equals(status)) pending.add(row);
        }
        return pending;
    }

    static JSONArray reordered(JSONArray queue, String id, int delta) {
        List<String> ids = new ArrayList<>();
        for (JSONObject row : objects(queue)) {
            if (!"delivered".equals(row.optString("status"))) ids.add(row.optString("id"));
        }
        int index = ids.indexOf(id);
        if (index < 0 || index + delta < 0 || index + delta >= ids.size()) return null;
        java.util.Collections.swap(ids, index, index + delta);
        return new JSONArray(ids);
    }

    SessionThread() {}
}
