/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.net.URLEncoder;

/**
 * Scope of a topic or research-line roadmap (T-0772), matching the web topic
 * page: a line ({@code line:<tag>}) or a stored topic ({@code topic:<uid>}),
 * except that a stored topic linked by a line's rule shares that line's
 * roadmap and several lines shown together have none.
 */
public final class RoadmapScope {
    private RoadmapScope() {}

    /** Scope for a topic/line page; {@code virtual} is the topic's virtual flag. */
    public static String forTopic(String ref, boolean virtual, JSONObject branches) {
        String key = clean(ref);
        if (key.isEmpty() || combined(key)) return "";
        if (virtual) return "line:" + key;
        String tag = linkedRuleTag(key, branches);
        return tag.isEmpty() ? "topic:" + key : "line:" + tag;
    }

    /** Scope inferred from a ref alone, without the project's line list. */
    public static String forRef(String ref) {
        String key = clean(ref);
        if (key.isEmpty() || combined(key)) return "";
        return key.contains(":") ? "line:" + key : "topic:" + key;
    }

    /** API path reading the roadmap of {@code scope} (empty: the project's). */
    public static String path(String scope) {
        String key = clean(scope);
        if (key.isEmpty()) return "/api/project/roadmap";
        try {
            return "/api/project/roadmap?scope="
                    + URLEncoder.encode(key, "UTF-8").replace("+", "%20");
        } catch (java.io.UnsupportedEncodingException impossible) {
            throw new IllegalStateException(impossible);
        }
    }

    /** Whether a ref names several lines joined by spaces (the combined view). */
    public static boolean combined(String ref) {
        String key = clean(ref);
        for (int i = 0; i < key.length(); i++) {
            if (Character.isWhitespace(key.charAt(i))) return true;
        }
        return false;
    }

    private static String linkedRuleTag(String uid, JSONObject branches) {
        if (branches == null) return "";
        JSONArray items = branches.optJSONArray("items");
        if (items == null) return "";
        String prefix = clean(branches.optString("prefix", "branch"));
        if (prefix.isEmpty()) prefix = "branch";
        for (int i = 0; i < items.length(); i++) {
            JSONObject line = items.optJSONObject(i);
            if (line == null) continue;
            JSONObject linked = line.optJSONObject("topic");
            if (linked == null || !uid.equals(clean(linked.optString("uid", "")))) continue;
            if (!"rule".equals(clean(linked.optString("via", "")))) continue;
            String tag = clean(line.optString("tag", ""));
            if (tag.isEmpty()) {
                String name = clean(line.optString("name", ""));
                if (!name.isEmpty()) tag = prefix + ":" + name;
            }
            if (!tag.isEmpty()) return tag;
        }
        return "";
    }

    private static String clean(String value) {
        return value == null ? "" : value.trim();
    }
}
