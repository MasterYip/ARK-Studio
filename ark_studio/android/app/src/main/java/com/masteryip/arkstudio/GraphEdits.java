/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ArkClient;
import org.json.JSONArray;
import org.json.JSONObject;

/** Closed set of operations used by the packaged map editor. The Android client owns account and project scope. */
final class GraphEdits {
    private GraphEdits() {}

    static JSONObject execute(ArkClient client, JSONObject event, boolean readOnly) throws Exception {
        String method = event.getString("operation");
        JSONArray args = event.getJSONArray("args");
        switch (method) {
            case "unit": return client.getFresh(unit(args));
            case "units": return client.get(unitsPath(args.length() > 0 ? args.optJSONObject(0) : null));
            case "topics": return client.getFresh("/api/topics");
            case "topic": return client.getFresh(topicPath(args));
            case "assignees": return client.getFresh("/api/project/assignees");
            case "graphBodies": return client.get("/api/graph/bodies");
            case "graphActivity": {
                int days = args.length() > 0 ? args.optInt(0, 7) : 7;
                days = Math.min(365, Math.max(1, days));
                return client.get("/api/graph/activity?days=" + days);
            }
            case "presence": return client.getFresh("/api/presence");
            case "unitsBatch": {
                JSONArray input = args.getJSONArray(0);
                java.util.List<String> ids = new java.util.ArrayList<>();
                for (int i = 0; i < input.length(); i++) ids.add(input.getString(i));
                return client.getFresh("/api/units/batch?units=" + ArkClient.enc(String.join(",", ids)));
            }
        }
        if (readOnly) throw new IllegalStateException("Read-only graph");
        switch (method) {
            case "createUnit": return client.post("/api/units", args.getJSONObject(0));
            case "updateUnit": return client.patch(unit(args), args.getJSONObject(1));
            case "archiveUnit": return client.post(unit(args) + "/archive", new JSONObject());
            case "restoreUnit": return client.post(unit(args) + "/restore", new JSONObject());
            case "insertBetween": return client.post(unit(args) + "/insert-between", args.getJSONObject(1));
            case "groupUnits": return client.post("/api/units/group", args.getJSONObject(0));
            case "ungroupUnit": return client.post(unit(args) + "/ungroup", args.getJSONObject(1));
            case "batchUpdate": return client.post("/api/units/batch", args.getJSONObject(0));
            case "createLink": return client.post("/api/links", args.getJSONObject(0));
            case "updateLink": return client.patch("/api/links/" + args.getLong(0), args.getJSONObject(1));
            case "deleteLink": return client.delete("/api/links/" + args.getLong(0));
            case "addTopicMembers": return client.post(unit(args) + "/members", new JSONObject().put("add", args.getJSONArray(1)));
            case "designTopic": return client.patch(unit(args) + "/members", args.getJSONObject(1));
            case "uploadMedia": return client.post("/api/media/upload", args.getJSONObject(0));
            case "uploadProjectMedia": return client.post("/api/media/project/upload", args.getJSONObject(0));
            case "infoHubImport": return client.post("/api/infohub/import", args.getJSONObject(0));
            case "updateSettings": return client.patch("/api/project/settings", args.getJSONObject(0));
            case "updateMe": return client.patch("/api/me", args.getJSONObject(0));
            default: throw new IllegalArgumentException("Unknown graph action");
        }
    }

    static String unitsPath(JSONObject params) {
        if (params == null || params.length() == 0) return "/api/units";
        StringBuilder out = new StringBuilder("/api/units");
        String[] allowed = {"q", "limit", "offset", "facets", "sort", "types", "statuses", "slim"};
        for (String key : allowed) {
            if (!params.has(key) || params.isNull(key)) continue;
            String value = params.optString(key, "");
            if (value.isEmpty()) continue;
            out.append(out.indexOf("?") < 0 ? '?' : '&')
                    .append(key).append('=').append(ArkClient.enc(value));
        }
        return out.toString();
    }

    static String topicPath(JSONArray args) throws Exception {
        String ref = args.getString(0);
        JSONObject opts = args.length() > 1 ? args.optJSONObject(1) : null;
        boolean full = opts != null && opts.optBoolean("full");
        boolean exact = opts != null && opts.optBoolean("exact");
        if (ref.contains(":")) {
            StringBuilder path = new StringBuilder("/api/project/branch-topic?");
            for (String tag : ref.trim().split("\\s+")) {
                int colon = tag.indexOf(':');
                if (colon <= 0 || colon == tag.length() - 1) continue;
                if (path.charAt(path.length() - 1) != '?') path.append('&');
                path.append("name=").append(ArkClient.enc(tag.substring(colon + 1)));
            }
            if (path.charAt(path.length() - 1) == '?') throw new IllegalArgumentException("Invalid topic");
            if (full) path.append("&full=1");
            if (exact) path.append("&exact=1");
            return path.toString();
        }
        return unit(args) + "/members" + (full ? "?full=1" : "");
    }

    private static String unit(JSONArray args) throws Exception {
        String ref = args.getString(0);
        if (!ref.matches("[a-zA-Z0-9_-]{1,100}")) throw new IllegalArgumentException("Invalid unit");
        return "/api/units/" + ArkClient.enc(ref);
    }
}
