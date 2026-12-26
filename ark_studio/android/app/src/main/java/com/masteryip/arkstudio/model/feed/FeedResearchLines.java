/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * T-0583 / T-0999: research lines ({@code branch:<name>} tags) of a feed item. API payloads
 * deliver them as {@code branches: [name, ...]} ({@code /api/bootstrap}), {@code lines: [name, ...]}
 * ({@code /api/me/board}), or raw {@code branch:} tags. Review groups union their members' lines,
 * and detail views without direct lines fall back to their parent units' lines.
 */
public final class FeedResearchLines {
    private static final String PREFIX = "branch:";

    private FeedResearchLines() {}

    /** Lines of one raw feed item / unit: {@code branches}, {@code lines}, {@code branch:} tags, then members. */
    public static List<String> fromItem(JSONObject raw) {
        Set<String> out = new LinkedHashSet<>();
        collect(raw, out);
        if (raw != null) {
            JSONArray members = raw.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) collect(members.optJSONObject(i), out);
        }
        return freeze(out);
    }

    /** Lines spelled as {@code branch:<name>} tags. */
    public static List<String> fromTags(JSONArray tags) {
        Set<String> out = new LinkedHashSet<>();
        addTags(tags, out);
        return freeze(out);
    }

    /** Lines spelled as {@code branch:<name>} tags from a Java list (e.g. bookmark entries). */
    public static List<String> fromTagList(List<String> tags) {
        if (tags == null || tags.isEmpty()) return Collections.emptyList();
        Set<String> out = new LinkedHashSet<>();
        for (String raw : tags) {
            if (raw == null) continue;
            String tag = raw.trim();
            if (tag.toLowerCase(Locale.ROOT).startsWith(PREFIX)) add(tag, out);
        }
        return freeze(out);
    }

    /** Detail-page union: loaded unit, the feed item it was opened from, and review-group members. */
    public static List<String> forDetail(JSONObject unit, JSONObject rawItem, JSONArray members) {
        return forDetail(unit, rawItem, members, null);
    }

    /**
     * Same, plus review-group members read as full units, falling back to parent units
     * ({@code unit._parent_units} / {@code unit.parents}) when direct lines are absent.
     */
    public static List<String> forDetail(JSONObject unit, JSONObject rawItem, JSONArray members, JSONArray memberUnits) {
        Set<String> out = new LinkedHashSet<>(fromItem(unit));
        out.addAll(fromItem(rawItem));
        for (int i = 0; members != null && i < members.length(); i++) collect(members.optJSONObject(i), out);
        for (int i = 0; memberUnits != null && i < memberUnits.length(); i++) collect(memberUnits.optJSONObject(i), out);
        if (out.isEmpty() && unit != null) {
            JSONArray cachedParents = unit.optJSONArray("_parent_units");
            for (int i = 0; cachedParents != null && i < cachedParents.length(); i++) {
                collect(cachedParents.optJSONObject(i), out);
            }
            JSONArray inlineParents = unit.optJSONArray("parents");
            for (int i = 0; inlineParents != null && i < inlineParents.length(); i++) {
                collect(inlineParents.optJSONObject(i), out);
            }
        }
        return freeze(out);
    }

    /**
     * Merges any research lines carried on {@code rich} into a copy of {@code base} so
     * {@code FeedItem.enrichFrom} preserves lines across {@code /api/me/board} and {@code /api/bootstrap}.
     */
    public static JSONObject mergeLinesIntoRaw(JSONObject base, JSONObject rich) {
        if (rich == null) return base;
        List<String> richLines = fromItem(rich);
        if (richLines.isEmpty()) return base;
        List<String> baseLines = fromItem(base);
        Set<String> merged = new LinkedHashSet<>(baseLines);
        if (!merged.addAll(richLines)) return base;
        JSONObject out = new JSONObject();
        try {
            if (base != null) {
                java.util.Iterator<String> it = base.keys();
                while (it.hasNext()) {
                    String k = it.next();
                    out.put(k, base.opt(k));
                }
            }
            JSONArray arr = new JSONArray();
            for (String line : merged) arr.put(line);
            out.put("branches", arr);
        } catch (Exception ignored) {
            return base;
        }
        return out;
    }

    /** Pill text: the first line, plus {@code +N} when there are more. Empty when there are none. */
    public static String pillLabel(List<String> lines) {
        if (lines == null || lines.isEmpty()) return "";
        return lines.size() > 1 ? lines.get(0) + "  +" + (lines.size() - 1) : lines.get(0);
    }

    private static void collect(JSONObject raw, Set<String> out) {
        if (raw == null) return;
        JSONArray branches = raw.optJSONArray("branches");
        for (int i = 0; branches != null && i < branches.length(); i++) add(branches.optString(i, ""), out);
        JSONArray lines = raw.optJSONArray("lines");
        for (int i = 0; lines != null && i < lines.length(); i++) add(lines.optString(i, ""), out);
        addTags(raw.optJSONArray("tags"), out);
    }

    private static void addTags(JSONArray tags, Set<String> out) {
        for (int i = 0; tags != null && i < tags.length(); i++) {
            String tag = tags.optString(i, "").trim();
            if (tag.toLowerCase(Locale.ROOT).startsWith(PREFIX)) add(tag, out);
        }
    }

    private static void add(String raw, Set<String> out) {
        String clean = raw == null ? "" : raw.trim();
        if (clean.toLowerCase(Locale.ROOT).startsWith(PREFIX)) clean = clean.substring(PREFIX.length()).trim();
        if (!clean.isEmpty() && !"null".equals(clean)) out.add(clean);
    }

    private static List<String> freeze(Set<String> lines) {
        return lines.isEmpty() ? Collections.emptyList() : Collections.unmodifiableList(new ArrayList<>(lines));
    }
}
