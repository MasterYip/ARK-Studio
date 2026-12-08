/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.*;

/** One open document. Compare against the exact revision read by the user. */
final class EditorBuffer {
    final String key;
    final boolean unit;
    String baseTitle = "", baseBody = "", title = "", body = "", hash = "";
    long mtime;
    boolean readOnly, saving, preview, split;
    final Map<String, String> originalFields = new LinkedHashMap<>(), fields = new LinkedHashMap<>();
    final Set<Integer> collapsedOutline = new HashSet<>();
    JSONObject vocabulary, unitInfo;
    String tagInput;


    EditorBuffer(String key, boolean unit, JSONObject payload) {
        this.key = key;
        this.unit = unit;
        baseBody = payload.optString(unit ? "body" : "content");
        body = baseBody;
        baseTitle = unit ? payload.optString("title") : payload.optString("name", key);
        title = baseTitle;
        hash = payload.optString("hash");
        mtime = payload.optLong("mtime_ns");
        readOnly = payload.optBoolean("read_only");
        if (unit) {
            unitInfo = payload;
            originalFields.putAll(nodeFields(payload));
            fields.putAll(originalFields);
            tagInput = fields.get("tags");
            vocabulary = payload.optJSONObject("vocabulary");
        }
    }

    private static Map<String, String> nodeFields(JSONObject node) {
        Map<String, String> fields = new LinkedHashMap<>();
        for (String field : Arrays.asList("type", "status", "importance", "start_at", "end_at"))
            fields.put(field, node.isNull(field) ? "" : node.optString(field));
        JSONArray items = node.optJSONArray("tags");
        List<String> tags = new ArrayList<>();
        for (int i = 0; items != null && i < items.length(); i++) tags.add(items.optString(i));
        fields.put("tags", String.join(", ", editableTags(tags)));
        return fields;
    }

    static Set<String> editableTags(Iterable<String> values) {
        Set<String> tags = new TreeSet<>();
        for (String raw : values) {
            String tag = raw.trim();
            if (!tag.isEmpty() && !tag.startsWith("type:") && !tag.startsWith("status:")
                    && !tag.startsWith("importance:")) tags.add(tag);
        }
        return tags;
    }

    boolean metadataConflict(JSONObject server) {
        Map<String, String> current = nodeFields(server);
        for (String k : fields.keySet()) {
            if (!fields.get(k).equals(originalFields.get(k))
                    && !current.get(k).equals(originalFields.get(k))) return true;
        }
        return false;
    }

    boolean dirty() {
        return !title.equals(baseTitle) || !body.equals(baseBody) || !fields.equals(originalFields);
    }

    JSONObject patch() throws JSONException {
        JSONObject data = new JSONObject();
        if (!unit)
            return data.put("path", key)
                    .put("content", body)
                    .put("base_hash", hash)
                    .put("base_mtime", mtime);
        if (!title.equals(baseTitle)) data.put("title", title).put("expected_title", baseTitle);
        if (!body.equals(baseBody)) data.put("body", body).put("expected_body", baseBody);
        for (Map.Entry<String, String> field : fields.entrySet()) {
            String name = field.getKey(), value = field.getValue();
            if (value.equals(originalFields.get(name))) continue;
            if ("tags".equals(name))
                data.put(name, new JSONArray(editableTags(Arrays.asList(value.split("[,，]")))));
            else data.put(name, value.isEmpty() ? JSONObject.NULL : value);
        }
        return data;
    }

    void saved(JSONObject data, String sentTitle, String sentBody) {
        originalFields.putAll(fields);
        baseTitle = sentTitle;
        baseBody = sentBody;
        hash = data.optString("hash", hash);
        mtime = data.optLong("mtime_ns", mtime);
    }
}
