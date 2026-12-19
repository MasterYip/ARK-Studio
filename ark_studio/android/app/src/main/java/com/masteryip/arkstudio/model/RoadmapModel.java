/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * Pure data model and portrait top-to-bottom layout engine for the project Roadmap
 * ({@code GET /api/project/roadmap}, aligned with web T-0754 {@code graph-roadmap-model.js}).
 */
public final class RoadmapModel {
    public static final int MAX_BANDS = 8;

    private RoadmapModel() {}

    public static final class RoadmapDocument {
        public final long revision;
        public final String goal;
        public final List<Lane> lanes;
        public final List<Point> points;
        public final Map<String, Lane> laneById;
        public final Map<String, Point> pointById;
        public final boolean hasOwner;
        public final boolean hasUnlinked;

        public RoadmapDocument(long revision, String goal, List<Lane> lanes, List<Point> points) {
            this.revision = revision;
            this.goal = goal;
            this.lanes = lanes;
            this.points = points;
            Map<String, Lane> lMap = new LinkedHashMap<>();
            for (Lane l : lanes) lMap.put(l.id, l);
            this.laneById = lMap;
            Map<String, Point> pMap = new LinkedHashMap<>();
            boolean ownerAny = false;
            for (Point p : points) {
                pMap.put(p.id, p);
                if (p.owner) ownerAny = true;
            }
            this.pointById = pMap;
            boolean unlinkedAny = false;
            for (Point p : points) {
                for (String fid : p.from) {
                    if (pMap.containsKey(fid) && !p.linked.contains(fid)) {
                        unlinkedAny = true;
                        break;
                    }
                }
                if (unlinkedAny) break;
            }
            this.hasOwner = ownerAny;
            this.hasUnlinked = unlinkedAny;
        }
    }

    public static final class Lane {
        public final String id, name, question, now, next;
        public final int colorIndex;

        public Lane(String id, String name, String question, String now, String next, int colorIndex) {
            this.id = id;
            this.name = name;
            this.question = question;
            this.now = now;
            this.next = next;
            this.colorIndex = colorIndex;
        }
    }

    public static final class SourceUnit {
        public final String uid, title;
        public final boolean found;

        public SourceUnit(String uid, String title, boolean found) {
            this.uid = uid;
            this.title = title;
            this.found = found;
        }
    }

    public static final class Point {
        public final String id, lane, date, kind, label, note;
        public final int branch;
        public final boolean owner;
        public final List<SourceUnit> units;
        public final List<String> from;
        public final Set<String> linked;

        public Point(
                String id, String lane, int branch, String date, String kind,
                String label, String note, boolean owner,
                List<SourceUnit> units, List<String> from, Set<String> linked) {
            this.id = id;
            this.lane = lane;
            this.branch = branch;
            this.date = date;
            this.kind = kind;
            this.label = label;
            this.note = note;
            this.owner = owner;
            this.units = units;
            this.from = from;
            this.linked = linked;
        }
    }

    public static final class DateBand {
        public final String from, to;
        public final int count;

        public DateBand(String from, String to, int count) {
            this.from = from;
            this.to = to;
            this.count = count;
        }

        public String label() {
            String f = shortDate(from), t = shortDate(to);
            return f.equals(t) ? f : f + " – " + t;
        }
    }

    public static final class PlacedPoint {
        public final Point point;
        public final Lane lane;
        public final int rowIndex, bandIndex, trackIndex, branchOffset, colorIndex;

        public PlacedPoint(Point point, Lane lane, int rowIndex, int bandIndex,
                           int trackIndex, int branchOffset, int colorIndex) {
            this.point = point;
            this.lane = lane;
            this.rowIndex = rowIndex;
            this.bandIndex = bandIndex;
            this.trackIndex = trackIndex;
            this.branchOffset = branchOffset;
            this.colorIndex = colorIndex;
        }
    }

    public static final class PlacedEdge {
        public final PlacedPoint from, to;
        public final int colorIndex;
        public final boolean main, linked;

        public PlacedEdge(PlacedPoint from, PlacedPoint to, int colorIndex, boolean main, boolean linked) {
            this.from = from;
            this.to = to;
            this.colorIndex = colorIndex;
            this.main = main;
            this.linked = linked;
        }
    }

    public static final class PortraitLayout {
        public final boolean singleLaneMode;
        public final int trackCount;
        public final List<Lane> visibleLanes;
        public final List<DateBand> bands;
        public final List<PlacedPoint> points;
        public final List<PlacedEdge> edges;
        public final List<PlacedPoint> tails;
        public final Map<String, PlacedPoint> byId;

        public PortraitLayout(boolean singleLaneMode, int trackCount, List<Lane> visibleLanes,
                              List<DateBand> bands, List<PlacedPoint> points,
                              List<PlacedEdge> edges, List<PlacedPoint> tails,
                              Map<String, PlacedPoint> byId) {
            this.singleLaneMode = singleLaneMode;
            this.trackCount = trackCount;
            this.visibleLanes = visibleLanes;
            this.bands = bands;
            this.points = points;
            this.edges = edges;
            this.tails = tails;
            this.byId = byId;
        }
    }

    /**
     * A roadmap reply: the revision of its scope, the document (null when
     * there is none), whether it is the scope's own roadmap and, for a part
     * of the project's, the project's revision it was derived from.
     */
    public static final class Reply {
        public final long revision, projectRevision;
        public final boolean own;
        public final RoadmapDocument document;

        public Reply(long revision, boolean own, long projectRevision, RoadmapDocument document) {
            this.revision = revision;
            this.own = own;
            this.projectRevision = projectRevision;
            this.document = document;
        }

        /** Changes when the reply's roadmap changes, also for a derived part. */
        public String cacheKey() {
            return revision + ":" + projectRevision;
        }
    }

    public static long parseRevision(JSONObject root) {
        return root == null ? 0L : root.optLong("revision", 0L);
    }

    public static Reply parseReply(JSONObject root) {
        if (root == null) return null;
        return new Reply(
                root.optLong("revision", 0L),
                root.optBoolean("own", true),
                root.optLong("project_revision", 0L),
                parseResponse(root));
    }

    public static RoadmapDocument parseResponse(JSONObject root) {
        if (root == null) return null;
        JSONObject doc = root.optJSONObject("roadmap");
        if (doc == null) return null;
        long revision = root.optLong("revision", 0L);
        String goal = safe(doc.optString("goal", ""));
        List<Lane> lanes = new ArrayList<>();
        JSONArray rawLanes = doc.optJSONArray("lanes");
        for (int i = 0; rawLanes != null && i < rawLanes.length(); i++) {
            JSONObject o = rawLanes.optJSONObject(i);
            if (o == null) continue;
            String id = safe(o.optString("id", ""));
            if (id.isEmpty()) continue;
            lanes.add(new Lane(id, safe(o.optString("name", id)), safe(o.optString("question", "")),
                    safe(o.optString("now", "")), safe(o.optString("next", "")), lanes.size()));
        }
        List<Point> points = new ArrayList<>();
        JSONArray rawPoints = doc.optJSONArray("points");
        for (int i = 0; rawPoints != null && i < rawPoints.length(); i++) {
            JSONObject o = rawPoints.optJSONObject(i);
            if (o == null) continue;
            String id = safe(o.optString("id", "")), lane = safe(o.optString("lane", ""));
            if (id.isEmpty() || lane.isEmpty()) continue;
            String k = safe(o.optString("kind", "ok"));
            if (!"start".equals(k) && !"fail".equals(k) && !"turn".equals(k)) k = "ok";
            List<SourceUnit> units = new ArrayList<>();
            JSONArray rawUnits = o.optJSONArray("units");
            if (rawUnits != null && rawUnits.length() > 0) {
                for (int u = 0; u < rawUnits.length(); u++) {
                    JSONObject uo = rawUnits.optJSONObject(u);
                    if (uo == null) continue;
                    String uid = safe(uo.optString("uid", ""));
                    if (!uid.isEmpty()) units.add(new SourceUnit(uid, safe(uo.optString("title", "")), uo.optBoolean("found", true)));
                }
            } else {
                for (String uid : stringList(o.optJSONArray("sources"))) units.add(new SourceUnit(uid, "", true));
            }
            points.add(new Point(id, lane, Math.max(0, o.optInt("branch", 0)),
                    safe(o.optString("date", "")), k, safe(o.optString("label", id)),
                    safe(o.optString("note", "")), o.optBoolean("owner", false),
                    units, stringList(o.optJSONArray("from")), new HashSet<>(stringList(o.optJSONArray("linked")))));
        }
        return (lanes.isEmpty() && points.isEmpty()) ? null : new RoadmapDocument(revision, goal, lanes, points);
    }

    /** Exact port of web {@code dateBands(dates, max)}: merges sparsest adjacent bands down to {@code max}. */
    public static List<DateBand> dateBands(List<String> dates, int max) {
        if (dates == null || dates.isEmpty()) return Collections.emptyList();
        List<String> sorted = new ArrayList<>();
        for (String d : dates) if (d != null && !d.isEmpty()) sorted.add(d);
        if (sorted.isEmpty()) return Collections.emptyList();
        Collections.sort(sorted);

        List<DateBand> bands = new ArrayList<>();
        for (String date : sorted) {
            if (!bands.isEmpty() && bands.get(bands.size() - 1).to.equals(date)) {
                DateBand last = bands.get(bands.size() - 1);
                bands.set(bands.size() - 1, new DateBand(last.from, last.to, last.count + 1));
            } else {
                bands.add(new DateBand(date, date, 1));
            }
        }
        int cap = Math.max(1, max);
        while (bands.size() > cap) {
            int best = 0, bestSum = bands.get(0).count + bands.get(1).count;
            for (int i = 1; i < bands.size() - 1; i++) {
                int sum = bands.get(i).count + bands.get(i + 1).count;
                if (sum < bestSum) { best = i; bestSum = sum; }
            }
            DateBand a = bands.get(best), b = bands.get(best + 1);
            bands.set(best, new DateBand(a.from, b.to, a.count + b.count));
            bands.remove(best + 1);
        }
        return bands;
    }

    public static PortraitLayout layoutPortrait(RoadmapDocument doc, String filterLaneId) {
        if (doc == null) {
            return new PortraitLayout(false, 1, Collections.emptyList(), Collections.emptyList(),
                    Collections.emptyList(), Collections.emptyList(), Collections.emptyList(), Collections.emptyMap());
        }
        String target = safe(filterLaneId);
        List<Lane> visibleLanes = new ArrayList<>();
        Map<String, Integer> laneTrack = new HashMap<>();
        for (Lane l : doc.lanes) {
            if (target.isEmpty() || l.id.equals(target)) {
                laneTrack.put(l.id, visibleLanes.size());
                visibleLanes.add(l);
            }
        }
        if (visibleLanes.isEmpty()) {
            for (Lane l : doc.lanes) {
                laneTrack.put(l.id, visibleLanes.size());
                visibleLanes.add(l);
            }
        }

        List<Point> visible = new ArrayList<>();
        Map<String, Integer> origIdx = new HashMap<>();
        for (int i = 0; i < doc.points.size(); i++) {
            Point p = doc.points.get(i);
            if (laneTrack.containsKey(p.lane)) { visible.add(p); origIdx.put(p.id, i); }
        }
        List<Point> ordered = sortTopToBottom(visible, origIdx);
        List<String> dates = new ArrayList<>(ordered.size());
        int maxBranch = 0;
        for (Point p : ordered) {
            dates.add(p.date);
            if (p.branch > maxBranch) maxBranch = p.branch;
        }
        List<DateBand> bands = dateBands(dates, MAX_BANDS);
        boolean single = visibleLanes.size() == 1;
        int trackCount = single ? Math.max(1, maxBranch + 1) : Math.max(1, visibleLanes.size());

        List<PlacedPoint> placed = new ArrayList<>(ordered.size());
        Map<String, PlacedPoint> byId = new LinkedHashMap<>();
        for (int row = 0; row < ordered.size(); row++) {
            Point p = ordered.get(row);
            Lane l = doc.laneById.get(p.lane);
            int bIdx = 0;
            for (int i = 0; i < bands.size(); i++) {
                bIdx = i;
                if (p.date.compareTo(bands.get(i).to) <= 0) break;
            }
            int tIdx = single ? p.branch : laneTrack.getOrDefault(p.lane, 0);
            PlacedPoint pp = new PlacedPoint(p, l, row, bIdx, tIdx, single ? 0 : p.branch, l == null ? 0 : l.colorIndex);
            placed.add(pp);
            byId.put(p.id, pp);
        }

        List<PlacedEdge> edges = new ArrayList<>();
        for (PlacedPoint to : placed) {
            for (String fid : to.point.from) {
                PlacedPoint from = byId.get(fid);
                if (from == null) continue;
                boolean main = from.point.lane.equals(to.point.lane) && from.point.branch == 0 && to.point.branch == 0;
                edges.add(new PlacedEdge(from, to, from.colorIndex, main, to.point.linked.contains(fid)));
            }
        }
        // Unlinked/inferred edges first so confirmed edges draw on top.
        List<PlacedEdge> sortedEdges = new ArrayList<>(edges.size());
        for (PlacedEdge e : edges) if (!e.linked) sortedEdges.add(e);
        for (PlacedEdge e : edges) if (e.linked) sortedEdges.add(e);

        List<PlacedPoint> tails = new ArrayList<>();
        for (Lane l : visibleLanes) {
            PlacedPoint lastMain = null;
            for (PlacedPoint pp : placed) if (pp.point.lane.equals(l.id) && pp.point.branch == 0) lastMain = pp;
            if (lastMain != null) tails.add(lastMain);
        }
        return new PortraitLayout(single, trackCount, visibleLanes, bands, placed, sortedEdges, tails, byId);
    }

    public static List<String> inferredFromLabels(Point point, RoadmapDocument doc) {
        if (point == null || doc == null || point.from.isEmpty()) return Collections.emptyList();
        List<String> out = new ArrayList<>();
        for (String id : point.from) {
            if (!point.linked.contains(id)) {
                Point prev = doc.pointById.get(id);
                if (prev != null && !prev.label.isEmpty()) out.add(prev.label);
            }
        }
        return out;
    }

    public static String shortDate(String date) {
        if (date == null) return "";
        String d = date.trim();
        return d.length() >= 10 ? d.substring(5, 10) : d;
    }

    private static List<Point> sortTopToBottom(List<Point> points, Map<String, Integer> origIdx) {
        if (points.size() <= 1) return new ArrayList<>(points);
        Map<String, Point> map = new HashMap<>();
        Map<String, Integer> inDeg = new HashMap<>();
        Map<String, List<String>> kids = new HashMap<>();
        for (Point p : points) { map.put(p.id, p); inDeg.put(p.id, 0); kids.put(p.id, new ArrayList<>()); }
        for (Point p : points) {
            for (String pid : p.from) {
                if (map.containsKey(pid)) {
                    kids.get(pid).add(p.id);
                    inDeg.put(p.id, inDeg.get(p.id) + 1);
                }
            }
        }
        Comparator<Point> cmp = (a, b) -> {
            int c = a.date.compareTo(b.date);
            return c != 0 ? c : Integer.compare(origIdx.getOrDefault(a.id, 0), origIdx.getOrDefault(b.id, 0));
        };
        List<Point> ready = new ArrayList<>();
        for (Point p : points) if (inDeg.get(p.id) == 0) ready.add(p);
        ready.sort(cmp);

        List<Point> out = new ArrayList<>(points.size());
        Set<String> seen = new HashSet<>();
        while (!ready.isEmpty()) {
            Point cur = ready.remove(0);
            if (!seen.add(cur.id)) continue;
            out.add(cur);
            boolean added = false;
            for (String cid : kids.get(cur.id)) {
                int d = inDeg.get(cid) - 1;
                inDeg.put(cid, d);
                if (d == 0) { ready.add(map.get(cid)); added = true; }
            }
            if (added) ready.sort(cmp);
        }
        if (out.size() < points.size()) {
            List<Point> rem = new ArrayList<>();
            for (Point p : points) if (!seen.contains(p.id)) rem.add(p);
            rem.sort(cmp);
            out.addAll(rem);
        }
        return out;
    }

    private static List<String> stringList(JSONArray arr) {
        if (arr == null || arr.length() == 0) return Collections.emptyList();
        List<String> out = new ArrayList<>(arr.length());
        for (int i = 0; i < arr.length(); i++) {
            String s = safe(arr.optString(i, ""));
            if (!s.isEmpty()) out.add(s);
        }
        return out;
    }

    private static String safe(String s) { return s == null ? "" : s.trim(); }
}
