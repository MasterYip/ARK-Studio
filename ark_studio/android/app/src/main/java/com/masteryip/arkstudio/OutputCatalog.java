/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.LocalDate;
import java.time.format.DateTimeParseException;
import java.util.Arrays;

final class OutputCatalog {
    private OutputCatalog() {}

    static String tag(JSONObject item, String prefix, String fallback) {
        JSONArray tags = item.optJSONArray("tags");
        for (int i = 0; tags != null && i < tags.length(); i++) {
            String tag = tags.optString(i);
            if (tag.startsWith(prefix + ":")) return tag.substring(prefix.length() + 1);
        }
        return fallback;
    }

    static boolean pending(JSONObject u) {
        return "outreach".equals(text(u, "type"))
                && (Arrays.asList("inbox", "open").contains(text(u, "status"))
                        || hasTag(u, "risk:external"));
    }

    /** Undated milestones and outreach have no date range on the distribution calendar. */
    static Long day(JSONObject u, boolean end) {
        String start = text(u, "start_at"), finish = text(u, "end_at");
        String day = end ? finish.isEmpty() ? start : finish : start.isEmpty() ? finish : start;
        if (day.isEmpty()) return null;
        try {
            return LocalDate.parse(day.substring(0, Math.min(day.length(), 10))).toEpochDay();
        } catch (DateTimeParseException ignored) {
            return null;
        }
    }
}
