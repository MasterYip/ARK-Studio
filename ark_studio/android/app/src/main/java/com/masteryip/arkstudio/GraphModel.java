/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.model.search.FuzzyTextSearch;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.LocalDate;
import java.time.format.DateTimeParseException;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;

/** Geometry is in density-independent world units. Layout runs on the API worker pool. */
final class GraphModel {
    private static final Set<String> TIME_RELATIONS =
            new HashSet<>(
                    Arrays.asList(
                            "derived_from",
                            "depends_on",
                            "part_of",
                            "produces",
                            "validates",
                            "inspires",
                            "supports",
                            "supersedes"));

    enum Mode {
        FORCE,
        MIND,
        NODE,
        TIME_NODE,
        GANTT,
        ROADMAP
    }

    static String webLayout(Mode mode) {
        switch (mode) {
            case FORCE: return "force";
            case MIND: return "mind";
            case NODE: return "node";
            case TIME_NODE: return "timeline";
            default: return null;
        }
    }

    static Mode fromWebLayout(String layout) {
        switch (layout) {
            case "force": return Mode.FORCE;
            case "mind": return Mode.MIND;
            case "node": return Mode.NODE;
            case "timeline": return Mode.TIME_NODE;
            case "roadmap": return Mode.ROADMAP;
            default: return null;
        }
    }

    enum Direction {
        ALL,
        OUTGOING,
        INCOMING,
        BOTH
    }

    static final class Node {
        final String uid, title, type, status, line, date, searchable;
        final String scheduledStart, scheduledEnd;
        final JSONObject record;

        Node(JSONObject value, String namespace) {
            record = value;
            uid = value.optString("uid");
            title = value.optString("title", uid);
            type = value.optString("type");
            status = value.optString("status");
            date = date(value, "start_at", "created_at", "updated_at");
            scheduledStart = date(value, "start_at", "end_at");
            String finish = date(value, "end_at");
            String today = LocalDate.now().toString();
            if (finish.isEmpty()
                    && !scheduledStart.isEmpty()
                    && scheduledStart.compareTo(today) < 0
                    && !Arrays.asList("done", "abandoned", "archived").contains(status))
                finish = today;
            scheduledEnd = finish.isEmpty() ? scheduledStart : finish;
            JSONArray tags = value.optJSONArray("tags");
            String branch = "";
            for (int i = 0; tags != null && i < tags.length(); i++) {
                String tag = tags.optString(i);
                if (tag.startsWith(namespace + ":")) {
                    branch = tag.substring(namespace.length() + 1);
                    break;
                }
            }
            line = branch;
            searchable =
                    (uid + " " + title + " " + (tags == null ? "" : tags)).toLowerCase(Locale.ROOT);
        }
    }

    static String date(JSONObject value, String... keys) {
        for (String key : keys) {
            String s = value.optString(key, "");
            if (s.length() < 10) continue;
            try {
                return LocalDate.parse(s.substring(0, 10)).toString();
            } catch (DateTimeParseException ignored) {
            }
        }
        return "";
    }

    static final class Edge {
        final Node source, target;
        final String kind;
        final long id;
        final JSONObject record;

        Edge(Node source, Node target, JSONObject record) {
            this.record = record;
            this.source = source;
            this.target = target;
            kind = record.optString("relation");
            id = record.optLong("id");
        }
    }

    final Map<String, Node> nodes = new LinkedHashMap<>();
    final List<Edge> edges = new ArrayList<>();

    GraphModel(JSONObject json, String namespace) {
        JSONArray units = json.optJSONArray("nodes");
        if (units == null) units = json.optJSONArray("members");
        Map<String, Node> lookup = new HashMap<>();
        for (int i = 0; units != null && i < units.length(); i++) {
            JSONObject row = units.optJSONObject(i);
            if (row == null || row.optString("uid").isEmpty()) continue;
            Node n = new Node(row, namespace);
            nodes.put(n.uid, n);
            lookup.put(n.uid, n);
            if (row.has("id")) lookup.put(row.optString("id"), n);
        }
        JSONArray links = json.optJSONArray("edges");
        for (int i = 0; links != null && i < links.length(); i++) {
            JSONObject e = links.optJSONObject(i);
            if (e == null || e.optBoolean("hidden")) continue;
            Node a = lookup.get(e.optString("source")), b = lookup.get(e.optString("target"));
            if (a != null && b != null) edges.add(new Edge(a, b, e));
        }
    }

    static final class Box {
        final Node node;
        float x, y, w = 144, h = 44;

        Box(Node node) {
            this.node = node;
        }
    }

    static final class Guide {
        final String text;
        final float x, y;

        Guide(String text, float x, float y) {
            this.text = text;
            this.x = x;
            this.y = y;
        }
    }

    static final class Scene {
        final Mode mode;
        final List<Box> boxes = new ArrayList<>();
        final Map<String, Box> byUid = new LinkedHashMap<>();
        final List<Edge> links = new ArrayList<>();
        final List<Guide> guides = new ArrayList<>();
        float left, top, right, bottom;

        Scene(Mode mode) {
            this.mode = mode;
        }

        void bounds() {
            left = top = Float.MAX_VALUE;
            right = bottom = -Float.MAX_VALUE;
            for (Box b : boxes) {
                left = Math.min(left, b.x - b.w / 2);
                right = Math.max(right, b.x + b.w / 2);
                top = Math.min(top, b.y - b.h / 2);
                bottom = Math.max(bottom, b.y + b.h / 2);
            }
            for (Guide g : guides) {
                left = Math.min(left, g.x);
                right = Math.max(right, g.x + 90);
                top = Math.min(top, g.y - 16);
                bottom = Math.max(bottom, g.y + 4);
            }
            if (boxes.isEmpty()) {
                left = top = 0;
                right = bottom = 1;
            }
        }
    }

    Scene layout(
            Mode mode,
            String query,
            String type,
            String status,
            String relation,
            String focus,
            Direction direction) {
        return layout(mode, query, type, status, relation, focus, direction, true);
    }

    Scene layout(Mode mode, String query, String type, String status, String relation,
            String focus, Direction direction, boolean positionNodes) {
        Scene s = new Scene(mode);
        String match = query == null ? "" : query.trim();
        Set<String> neighbors = new HashSet<>();
        boolean scoped = direction != Direction.ALL && nodes.containsKey(focus);
        if (scoped) {
            neighbors.add(focus);
            for (Edge e : edges) {
                if (!relation.isEmpty() && !relation.equals(e.kind)) continue;
                if (direction != Direction.INCOMING && e.source.uid.equals(focus))
                    neighbors.add(e.target.uid);
                if (direction != Direction.OUTGOING && e.target.uid.equals(focus))
                    neighbors.add(e.source.uid);
            }
        }
        for (Node n : nodes.values()) {
            if (mode == Mode.GANTT && n.scheduledStart.isEmpty()) continue;
            if ((!type.isEmpty() && !type.equals(n.type))
                    || (!status.isEmpty() && !status.equals(n.status))
                    || (!match.isEmpty() && !FuzzyTextSearch.matchesGraphSearch(n.searchable, match))
                    || (scoped && !neighbors.contains(n.uid))) continue;
            Box b = new Box(n);
            s.boxes.add(b);
            s.byUid.put(n.uid, b);
        }
        for (Edge e : edges) {
            boolean visibleRelation =
                    relation.isEmpty()
                            ? mode != Mode.TIME_NODE || TIME_RELATIONS.contains(e.kind)
                            : e.kind.equals(relation);
            if (mode != Mode.GANTT
                    && visibleRelation
                    && s.byUid.containsKey(e.source.uid)
                    && s.byUid.containsKey(e.target.uid)) s.links.add(e);
        }
        s.boxes.sort(Comparator.comparing(b -> b.node.uid));
        if (positionNodes && !s.boxes.isEmpty()) {
            switch (mode) {
                case FORCE:
                    force(s);
                    break;
                case MIND:
                    mind(s);
                    break;
                case NODE:
                    layers(s);
                    break;
                case TIME_NODE:
                    calendar(s);
                    break;
                case GANTT:
                    gantt(s);
                    break;
            }
        }
        s.bounds();
        return s;
    }

    /** Iterative forest traversal keeps cycles and multi-parent nodes from duplicating subtrees. */
    private static void mind(Scene s) {
        Map<Box, List<Box>> children = new LinkedHashMap<>();
        Set<Box> childSet = new HashSet<>();
        for (Box b : s.boxes) children.put(b, new ArrayList<>());
        for (Edge e : s.links)
            if ("part_of".equals(e.kind)) {
                Box child = s.byUid.get(e.source.uid), parent = s.byUid.get(e.target.uid);
                if (child != parent && childSet.add(child)) children.get(parent).add(child);
            }
        List<Box> roots = new ArrayList<>();
        for (Box b : s.boxes) if (!childSet.contains(b)) roots.add(b);
        roots.addAll(
                s.boxes); // Components consisting entirely of cycles still have a visible root.
        Set<Box> visited = new HashSet<>();
        Map<Box, Box> parent = new HashMap<>();
        int row = 0;
        List<Box> singles = new ArrayList<>();
        float forestRight = 0;
        for (Box root : roots) {
            if (!visited.add(root)) continue;
            ArrayDeque<Box> stack = new ArrayDeque<>();
            List<Box> traversal = new ArrayList<>();
            stack.push(root);
            while (!stack.isEmpty()) {
                Box here = stack.pop();
                traversal.add(here);
                for (Box child : children.get(here))
                    if (visited.add(child)) {
                        parent.put(child, here);
                        child.x = here.x + 210;
                        stack.push(child);
                    }
            }
            if (traversal.size() == 1) {
                singles.add(root);
                continue;
            }
            Collections.reverse(traversal);
            for (Box b : traversal) {
                float sum = 0;
                int count = 0;
                for (Box child : children.get(b))
                    if (parent.get(child) == b) {
                        sum += child.y;
                        count++;
                    }
                b.y = count == 0 ? row++ * 66 : sum / count;
                forestRight = Math.max(forestRight, b.x);
            }
            row++;
        }
        // Unparented singleton trees form a separate grid, as in the mobile web Mind overview.
        int cols = Math.max(1, (int) Math.ceil(Math.sqrt(singles.size() / 1.8)));
        for (int i = 0; i < singles.size(); i++) {
            Box b = singles.get(i);
            b.x = (row == 0 ? 0 : forestRight + 214) + (i % cols) * 160;
            b.y = (i / cols) * 62;
        }
    }

    /**
     * Longest-path layering of directed links; a cyclic component is seeded in stable UID order.
     */
    private static void layers(Scene s) {
        Map<Box, List<Box>> next = new HashMap<>();
        Map<Box, Integer> pending = new HashMap<>(), depth = new HashMap<>();
        for (Box b : s.boxes) {
            next.put(b, new ArrayList<>());
            pending.put(b, 0);
        }
        for (Edge e : s.links) {
            Box from = s.byUid.get(e.source.uid), to = s.byUid.get(e.target.uid);
            if (from == to) continue;
            next.get(from).add(to);
            pending.put(to, pending.get(to) + 1);
        }
        ArrayDeque<Box> queue = new ArrayDeque<>();
        for (Box b : s.boxes) if (pending.get(b) == 0) queue.add(b);
        Set<Box> placed = new HashSet<>();
        Map<Integer, Integer> rows = new HashMap<>();
        int fallback = 0;
        while (placed.size() < s.boxes.size()) {
            if (queue.isEmpty()) {
                while (placed.contains(s.boxes.get(fallback))) fallback++;
                queue.add(s.boxes.get(fallback));
            }
            Box b = queue.remove();
            if (!placed.add(b)) continue;
            int rank = depth.getOrDefault(b, 0), row = rows.getOrDefault(rank, 0);
            b.x = rank * 224;
            b.y = row * 74;
            rows.put(rank, row + 1);
            for (Box child : next.get(b))
                if (!placed.contains(child)) {
                    depth.put(child, Math.max(rank + 1, depth.getOrDefault(child, 0)));
                    int remaining = pending.get(child) - 1;
                    pending.put(child, remaining);
                    if (remaining <= 0) queue.add(child);
                }
        }
    }

    private static void force(Scene s) {
        int n = s.boxes.size();
        float[] dx = new float[n], dy = new float[n];
        Map<String, Integer> indices = new HashMap<>();
        for (int i = 0; i < n; i++) {
            Box b = s.boxes.get(i);
            indices.put(b.node.uid, i);
            double angle = i * 2.39996323, radius = 98 * Math.sqrt(i);
            b.x = (float) (radius * Math.cos(angle));
            b.y = (float) (radius * Math.sin(angle));
        }
        // Deterministic sampled repulsion bounds the work per iteration on large projects.
        int samples = Math.min(64, n - 1);
        for (int iteration = 0; iteration < 65; iteration++) {
            Arrays.fill(dx, 0);
            Arrays.fill(dy, 0);
            for (int i = 0; i < n; i++) {
                Box a = s.boxes.get(i);
                for (int k = 0; k < samples; k++) {
                    int j =
                            n <= 65
                                    ? (i + k + 1) % n
                                    : (int)
                                            ((i
                                                            + 1L
                                                            + (k * (n - 1L) / samples
                                                                            + iteration * 17L)
                                                                    % (n - 1))
                                                    % n);
                    Box b = s.boxes.get(j);
                    float x = a.x - b.x, y = a.y - b.y, d2 = Math.max(80, x * x + y * y);
                    float repel = (float) (70000 / (d2 * Math.sqrt(d2)));
                    dx[i] += x * repel;
                    dy[i] += y * repel;
                }
                dx[i] -= a.x * .001f;
                dy[i] -= a.y * .001f;
            }
            for (Edge e : s.links) {
                int i = indices.get(e.source.uid), j = indices.get(e.target.uid);
                Box a = s.boxes.get(i), b = s.boxes.get(j);
                float x = b.x - a.x,
                        y = b.y - a.y,
                        distance = (float) Math.max(1, Math.hypot(x, y));
                float pull = .045f * (distance - 200) / distance;
                dx[i] += x * pull;
                dy[i] += y * pull;
                dx[j] -= x * pull;
                dy[j] -= y * pull;
            }
            for (int i = 0; i < n; i++) {
                float cap = 14f * (1 - iteration / 80f);
                Box b = s.boxes.get(i);
                b.x += Math.max(-cap, Math.min(cap, dx[i]));
                b.y += Math.max(-cap, Math.min(cap, dy[i]));
            }
        }
    }

    private static void calendar(Scene s) {
        Map<String, Integer> days = new TreeMap<>();
        Map<String, Map<String, List<Box>>> lanes = new TreeMap<>();
        for (Box b : s.boxes) {
            days.put(b.node.date, 0);
            lanes.computeIfAbsent(b.node.line, k -> new TreeMap<>())
                    .computeIfAbsent(b.node.date, k -> new ArrayList<>())
                    .add(b);
        }
        int col = 0, row = 0;
        for (String date : days.keySet()) {
            days.put(date, col);
            s.guides.add(new Guide(date.isEmpty() ? "—" : date, col++ * 186 - 72, -52));
        }
        for (Map.Entry<String, Map<String, List<Box>>> lane : lanes.entrySet()) {
            s.guides.add(new Guide(lane.getKey().isEmpty() ? "—" : lane.getKey(), -204, row * 70));
            int height = 1;
            for (Map.Entry<String, List<Box>> day : lane.getValue().entrySet()) {
                int stack = 0;
                for (Box b : day.getValue()) {
                    b.x = days.get(day.getKey()) * 186;
                    b.y = (row + stack++) * 70;
                }
                height = Math.max(height, stack);
            }
            row += height + 1;
        }
    }

    private static void gantt(Scene s) {
        s.boxes.sort(
                Comparator.comparing((Box b) -> b.node.type)
                        .thenComparing(b -> b.node.scheduledStart)
                        .thenComparing(b -> b.node.uid));
        long origin = Long.MAX_VALUE, last = Long.MIN_VALUE;
        for (Box b : s.boxes)
            if (!b.node.scheduledStart.isEmpty()) {
                long start = LocalDate.parse(b.node.scheduledStart).toEpochDay();
                long end =
                        b.node.scheduledEnd.isEmpty()
                                ? start
                                : LocalDate.parse(b.node.scheduledEnd).toEpochDay();
                origin = Math.min(origin, start);
                last = Math.max(last, Math.max(start, end));
            }
        if (origin == Long.MAX_VALUE) origin = last = 0;
        float dayWidth = Math.min(100f, Math.max(.0001f, 4000f / (last - origin + 1)));
        int row = 0;
        String previous = null;
        for (Box b : s.boxes) {
            if (!b.node.type.equals(previous)) {
                s.guides.add(new Guide(b.node.type, -90, row++ * 58));
                previous = b.node.type;
            }
            long start =
                    b.node.scheduledStart.isEmpty()
                            ? origin
                            : LocalDate.parse(b.node.scheduledStart).toEpochDay();
            long end =
                    b.node.scheduledEnd.isEmpty()
                            ? start
                            : LocalDate.parse(b.node.scheduledEnd).toEpochDay();
            b.w = Math.max(15, (Math.max(start, end) - start + 1) * dayWidth);
            b.x = (start - origin) * dayWidth + b.w / 2;
            b.y = row++ * 58;
            s.guides.add(new Guide(b.node.uid, -90, b.y + 5));
        }
        long step = Math.max(1, (long) Math.ceil(168 / dayWidth));
        for (long day = origin; day <= last; day += step)
            s.guides.add(
                    new Guide(
                            LocalDate.ofEpochDay(day).toString(), (day - origin) * dayWidth, -42));
    }
}
