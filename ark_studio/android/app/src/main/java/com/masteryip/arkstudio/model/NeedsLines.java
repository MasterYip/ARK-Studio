/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import java.util.*;

/** Line ownership and roll-ups used by both Needs You surfaces. */
public final class NeedsLines {
    public static final class Line {
        public final String path;
        public final List<Line> children = new ArrayList<>();
        public final JSONArray items = new JSONArray();
        public int total;
        public String status = "", last = "";
        Line(String path) { this.path = path; }
    }

    public final List<Line> roots = new ArrayList<>();
    public final Line loose = new Line("");
    private final Map<String, Line> nodes = new HashMap<>();

    public static List<String> names(JSONObject item) {
        Set<String> names = new LinkedHashSet<>();
        JSONArray lines = item.optJSONArray("branches");
        boolean legacy = lines == null;
        if (legacy) lines = item.optJSONArray("tags");
        for (int i = 0; lines != null && i < lines.length(); i++) {
            Object value = lines.opt(i);
            if (!(value instanceof String)) continue;
            String name = (String)value;
            if (legacy && !name.startsWith("branch:")) continue;
            if (legacy) name = name.substring(7);
            if (!name.isEmpty()) names.add(name);
        }
        return new ArrayList<>(names);
    }

    private static String at(JSONObject item) {
        String since = item.optString("review_since", "");
        return since.isEmpty() || "null".equals(since) ? item.optString("updated_at", "") : since;
    }

    private static String latest(String a, String b) { return a.compareTo(b) > 0 ? a : b; }

    private Line node(String path, Map<String, JSONObject> info) {
        Line n = nodes.get(path);
        if (n != null) return n;
        n = new Line(path);
        nodes.put(path, n);
        JSONObject meta = info.get(path);
        if (meta != null) {
            n.status = meta.optString("status", "");
            n.last = meta.optString("last_activity", "");
        }
        int slash = path.lastIndexOf('/');
        if (slash <= 0) roots.add(n);
        else node(path.substring(0, slash), info).children.add(n);
        return n;
    }

    public NeedsLines(JSONArray items, JSONArray branches) {
        Map<String, JSONObject> info = new HashMap<>();
        for (int i = 0; branches != null && i < branches.length(); i++) {
            JSONObject branch = branches.optJSONObject(i);
            if (branch != null) info.put(branch.optString("name"), branch);
        }
        Map<String, String> newest = new HashMap<>();
        for (int i = 0; items != null && i < items.length(); i++) {
            JSONObject item = items.optJSONObject(i);
            if (item == null) continue;
            for (String name : names(item)) newest.merge(name, at(item), NeedsLines::latest);
        }
        Comparator<String> order = Comparator.<String>comparingInt(name -> info.containsKey(name)
                && "stalled".equals(info.get(name).optString("status")) ? 0 : 1)
                .thenComparing(newest::get, Comparator.reverseOrder()).thenComparing(Comparator.naturalOrder());
        for (int i = 0; items != null && i < items.length(); i++) {
            JSONObject item = items.optJSONObject(i);
            if (item == null) continue;
            List<String> names = names(item);
            Line line = names.isEmpty() ? loose : node(Collections.min(names, order), info);
            line.items.put(item);
            line.last = latest(line.last, at(item));
        }
        loose.total = loose.items.length();
        for (Line root : roots) roll(root);
        roots.sort(ORDER);
    }

    private static final List<String> STATES = Arrays.asList("stalled", "active", "quiet", "done");
    private static final Comparator<Line> ORDER = Comparator.<Line>comparingInt(n -> STATES.indexOf(n.status))
            .thenComparing(n -> n.last, Comparator.reverseOrder()).thenComparing(n -> n.path);

    private static void roll(Line n) {
        n.total = n.items.length();
        int rank = STATES.indexOf(n.status);
        if (rank < 0) rank = n.total > 0 ? 1 : STATES.size();
        for (Line child : n.children) {
            roll(child);
            n.total += child.total;
            n.last = latest(n.last, child.last);
            rank = Math.min(rank, STATES.indexOf(child.status));
        }
        n.status = STATES.get(rank == STATES.size() ? 1 : rank);
        n.children.sort(ORDER);
    }
}
