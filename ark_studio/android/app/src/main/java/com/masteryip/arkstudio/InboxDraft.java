/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.text;

import org.json.*;

import java.util.*;

/** The same defaults and changed-fields contract used by Web Inbox's accept form. */
final class InboxDraft {
    static final String[] TYPES = {
        "task", "idea", "note", "question", "milestone", "decision", "resource"
    };
    static final String[] KEYS = {
        "project", "parent", "line", "type", "title", "agent", "session", "provider"
    };

    private InboxDraft() {}

    static Map<String, String> baseline(JSONObject item) {
        JSONObject proposal = item.optJSONObject("proposal");
        Map<String, String> values = new LinkedHashMap<>();
        for (String key : KEYS) values.put(key, text(proposal, key));
        if (values.get("project").isEmpty()) values.put("project", text(item, "project"));
        if (values.get("title").isEmpty()) values.put("title", text(item, "title"));
        if (values.get("type").isEmpty()) {
            String kind = text(item, "kind");
            values.put(
                    "type",
                    "event".equals(kind)
                            ? "milestone"
                            : "link".equals(kind)
                                    ? "resource"
                                    : Arrays.asList(TYPES).contains(kind) ? kind : "note");
        }
        return values;
    }

    static JSONObject changes(Map<String, String> base, Map<String, String> current)
            throws JSONException {
        JSONObject result = new JSONObject();
        for (String key : KEYS) {
            String value = current.getOrDefault(key, "").trim();
            if (!base.get(key).equals(value)) result.put(key, value);
        }
        return result;
    }

    static String target(JSONObject item) {
        String id = baseline(item).get("project");
        return id.isEmpty() ? text(item, "filed_project") : id;
    }

    static boolean matches(JSONObject item, String project, String source, String needle) {
        if (!project.isEmpty() && !target(item).equals(project)) return false;
        if (!source.isEmpty() && !text(item, "source").equals(source)) return false;
        return (text(item, "title")
                        + " "
                        + text(item, "body")
                        + " "
                        + text(item, "sender")
                        + " "
                        + text(item, "channel")
                        + " "
                        + text(item, "source"))
                .toLowerCase(Locale.ROOT)
                .contains(needle.trim().toLowerCase(Locale.ROOT));
    }
}
