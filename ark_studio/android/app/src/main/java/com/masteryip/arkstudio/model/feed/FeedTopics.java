/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * Topics ({@code TP-…}) a feed item belongs to. A unit is in a topic either through the
 * topic's rule or manual members ({@code topics} on the unit payload) or through a
 * {@code part_of} link to it ({@code parents} entries of type {@code topic}); both count.
 * Review groups union their members' topics.
 */
public final class FeedTopics {
    private FeedTopics() {}

    public static final class Topic {
        public final String uid;
        public final String title;

        Topic(String uid, String title) {
            this.uid = uid;
            this.title = title;
        }

        public String label() {
            return title.isEmpty() ? uid : title;
        }
    }

    /** Topics of one unit / raw feed item, then of its {@code members}. */
    public static List<Topic> fromItem(JSONObject raw) {
        Map<String, Topic> out = new LinkedHashMap<>();
        collectWithMembers(raw, out);
        return freeze(out);
    }

    /** Detail-page union: loaded unit, the feed item it was opened from, members, and extra member units. */
    public static List<Topic> forDetail(JSONObject unit, JSONObject rawItem, JSONArray members, JSONArray memberUnits) {
        Map<String, Topic> out = new LinkedHashMap<>();
        collectWithMembers(unit, out);
        collectWithMembers(rawItem, out);
        collectAll(members, out);
        collectAll(memberUnits, out);
        return freeze(out);
    }

    /** Pill text: the first topic, plus {@code +N} when there are more. Empty when there are none. */
    public static String pillLabel(List<Topic> topics) {
        if (topics == null || topics.isEmpty()) return "";
        String first = topics.get(0).label();
        return topics.size() > 1 ? first + "  +" + (topics.size() - 1) : first;
    }

    private static void collectWithMembers(JSONObject raw, Map<String, Topic> out) {
        if (raw == null) return;
        collect(raw, out);
        collectAll(raw.optJSONArray("members"), out);
    }

    private static void collectAll(JSONArray items, Map<String, Topic> out) {
        for (int i = 0; items != null && i < items.length(); i++) collect(items.optJSONObject(i), out);
    }

    private static void collect(JSONObject raw, Map<String, Topic> out) {
        if (raw == null) return;
        add(raw.optJSONArray("topics"), false, out);
        add(raw.optJSONArray("parents"), true, out);
    }

    private static void add(JSONArray refs, boolean onlyTopics, Map<String, Topic> out) {
        for (int i = 0; refs != null && i < refs.length(); i++) {
            JSONObject ref = refs.optJSONObject(i);
            if (ref == null) continue;
            String uid = clean(ref.optString("uid", ""));
            if (uid.isEmpty()) continue;
            if (onlyTopics && !isTopic(ref, uid)) continue;
            String title = clean(ref.optString("title", ""));
            Topic known = out.get(uid);
            if (known == null || (known.title.isEmpty() && !title.isEmpty())) out.put(uid, new Topic(uid, title));
        }
    }

    private static boolean isTopic(JSONObject ref, String uid) {
        String type = clean(ref.optString("type", ""));
        if (!type.isEmpty()) return "topic".equalsIgnoreCase(type);
        return uid.toUpperCase(Locale.ROOT).startsWith("TP-");
    }

    private static String clean(String raw) {
        String s = raw == null ? "" : raw.trim();
        return "null".equals(s) ? "" : s;
    }

    private static List<Topic> freeze(Map<String, Topic> topics) {
        return topics.isEmpty() ? Collections.emptyList()
                : Collections.unmodifiableList(new ArrayList<>(topics.values()));
    }
}
