/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.LinkedHashSet;
import java.util.Set;

/**
 * Pure-Java research-line scope matching, prefix normalization, and deduplicated subtree counting
 * for Android map views.
 *
 * <p>A selected research line always covers itself AND every descendant sub-line below it
 * ({@code tag == "<prefix>:<line>"} or {@code tag.startsWith("<prefix>:<line>/")}), matching
 * server {@code GET /api/project/branch-topic} ({@code tag_trees}) semantics without colliding
 * with sibling names that merely share a string prefix (e.g. {@code dex} vs {@code dex-track}).
 */
public final class ResearchLineScope {
    public static final String DEFAULT_PREFIX = "branch";

    private ResearchLineScope() {}

    /** Resolves the project's active line-tag namespace from {@code /api/project/branches}. */
    public static String effectivePrefix(JSONObject branches, String fallbackPrefix) {
        if (branches != null) {
            String fromBranches = safe(branches.optString("prefix", ""));
            if (!fromBranches.isEmpty()) return fromBranches;
        }
        String fb = safe(fallbackPrefix);
        return fb.isEmpty() ? DEFAULT_PREFIX : fb;
    }

    /**
     * Normalizes a research-line identifier or tag key into a clean slash-delimited line path
     * (strips leading {@code <prefix>:} case-insensitively on the namespace, trims leading/trailing
     * slashes, and collapses duplicate slashes).
     */
    public static String normalizeLine(String rawLine, String prefix) {
        String s = safe(rawLine);
        if (s.isEmpty()) return "";
        String ns = safe(prefix);
        if (ns.isEmpty()) ns = DEFAULT_PREFIX;
        int colon = s.indexOf(':');
        if (colon > 0) {
            String head = s.substring(0, colon).trim();
            if (head.equalsIgnoreCase(ns)) {
                s = s.substring(colon + 1).trim();
            }
        }
        return normalizeSlashes(s);
    }

    /**
     * Returns whether a unit belongs to {@code line} or any descendant sub-line below it under
     * {@code prefix}. Inspects the unit's full {@code tags} array when available so multi-line
     * units and custom-prefix projects always match accurately; falls back to
     * {@code fallbackNodeLine} only when {@code tags} is absent.
     */
    public static boolean matchesLine(
            JSONObject nodeRecord, String fallbackNodeLine, String prefix, String line) {
        String ns = safe(prefix);
        if (ns.isEmpty()) ns = DEFAULT_PREFIX;
        String target = normalizeLine(line, ns);
        if (target.isEmpty()) return true;

        JSONArray tags = nodeRecord == null ? null : nodeRecord.optJSONArray("tags");
        if (tags != null) {
            for (int i = 0; i < tags.length(); i++) {
                String tag = safe(tags.optString(i, ""));
                int colon = tag.indexOf(':');
                if (colon <= 0 || colon >= tag.length() - 1) continue;
                String tagNs = tag.substring(0, colon).trim();
                if (!tagNs.equalsIgnoreCase(ns)) continue;
                String value = normalizeSlashes(tag.substring(colon + 1).trim());
                if (matchesPath(value, target)) return true;
            }
            return false;
        }

        String fb = normalizeLine(fallbackNodeLine, ns);
        return !fb.isEmpty() && matchesPath(fb, target);
    }

    /**
     * Exact deduplicated count of units in a raw graph snapshot matching {@code line} (including
     * all descendant sub-lines). Returns {@code -1} if {@code snapshot} has no node list yet.
     */
    public static int countMatchingNodes(JSONObject snapshot, String prefix, String line) {
        if (snapshot == null) return -1;
        JSONArray units = snapshot.optJSONArray("nodes");
        if (units == null) units = snapshot.optJSONArray("members");
        if (units == null) return -1;
        Set<String> matchedUids = new LinkedHashSet<>();
        for (int i = 0; i < units.length(); i++) {
            JSONObject row = units.optJSONObject(i);
            if (row == null) continue;
            String uid = safe(row.optString("uid", ""));
            if (uid.isEmpty()) continue;
            if (matchesLine(row, "", prefix, line)) {
                matchedUids.add(uid);
            }
        }
        return matchedUids.size();
    }

    /**
     * Filters a raw graph snapshot to the units matching {@code line} (including all descendant
     * sub-lines) and the edges whose endpoints both remain in the filtered set.
     */
    public static JSONObject filterSnapshotByLine(JSONObject snapshot, String prefix, String line) {
        if (snapshot == null) return new JSONObject();
        String ns = safe(prefix);
        if (ns.isEmpty()) ns = DEFAULT_PREFIX;
        String target = normalizeLine(line, ns);
        if (target.isEmpty()) return snapshot;

        JSONArray units = snapshot.optJSONArray("nodes");
        if (units == null) units = snapshot.optJSONArray("members");
        JSONArray keptNodes = new JSONArray();
        Set<String> keptKeys = new LinkedHashSet<>();
        for (int i = 0; units != null && i < units.length(); i++) {
            JSONObject row = units.optJSONObject(i);
            if (row == null) continue;
            String uid = safe(row.optString("uid", ""));
            if (uid.isEmpty()) continue;
            if (matchesLine(row, "", ns, target)) {
                keptNodes.put(row);
                keptKeys.add(uid);
                if (row.has("id")) {
                    String id = safe(row.optString("id", ""));
                    if (!id.isEmpty()) keptKeys.add(id);
                }
            }
        }

        JSONArray edges = snapshot.optJSONArray("edges");
        JSONArray keptEdges = new JSONArray();
        for (int i = 0; edges != null && i < edges.length(); i++) {
            JSONObject e = edges.optJSONObject(i);
            if (e == null) continue;
            String src = safe(e.optString("source", ""));
            String dst = safe(e.optString("target", ""));
            if (keptKeys.contains(src) && keptKeys.contains(dst)) {
                keptEdges.put(e);
            }
        }

        JSONObject out = new JSONObject();
        try {
            out.put("nodes", keptNodes).put("edges", keptEdges);
        } catch (JSONException ignored) {
        }
        return out;
    }

    /**
     * Filter-store project namespace for the embedded map WebView. Full Map keeps the bare project
     * ID so persisted Full Map filters stay intact; scoped Topic or Research Line views get their
     * own namespace so stale Full Map {@code localStorage} filters (such as a previous tag filter)
     * never silently drop nodes from a selected research line.
     */
    public static String filterScopeProjectId(
            String projectId, String activeTopicRef, String activeLine) {
        String pid = safe(projectId);
        String topic = safe(activeTopicRef);
        String line = safe(activeLine);
        if (topic.isEmpty() && line.isEmpty()) return pid;
        return pid + "/scope/" + topic + "|" + line;
    }

    private static boolean matchesPath(String value, String target) {
        return value.equals(target) || value.startsWith(target + "/");
    }

    private static String normalizeSlashes(String raw) {
        if (raw == null || raw.isEmpty()) return "";
        StringBuilder sb = new StringBuilder(raw.length());
        boolean prevSlash = false;
        for (int i = 0; i < raw.length(); i++) {
            char c = raw.charAt(i);
            if (c == '/') {
                if (sb.length() > 0 && !prevSlash) {
                    sb.append('/');
                    prevSlash = true;
                }
            } else {
                sb.append(c);
                prevSlash = false;
            }
        }
        int end = sb.length();
        while (end > 0 && sb.charAt(end - 1) == '/') end--;
        return sb.substring(0, end);
    }

    private static String safe(String value) {
        return value == null ? "" : value.trim();
    }
}
