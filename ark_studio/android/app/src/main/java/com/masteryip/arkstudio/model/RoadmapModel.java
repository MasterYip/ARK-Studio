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
 * Pure data model and layout engine for the project Roadmap
 * ({@code GET /api/project/roadmap}, aligned with web {@code graph-roadmap-model.js},
 * including T-0897 / T-0899 unfinished lane &amp; branch stalled markers).
 */
public final class RoadmapModel {
    public static final int MAX_BANDS = 8;

    private RoadmapModel() {}

    public static final class RoadmapDocument {
        public final long revision;
        public final String goal;
        public final String updatedAt;
        public final List<Lane> lanes;
        public final List<Point> points;
        public final Map<String, Lane> laneById;
        public final Map<String, Point> pointById;
        public final boolean hasOwner;
        public final boolean hasUnlinked;

        public RoadmapDocument(long revision, String goal, List<Lane> lanes, List<Point> points) {
            this(revision, goal, "", lanes, points);
        }

        public RoadmapDocument(long revision, String goal, String updatedAt, List<Lane> lanes, List<Point> points) {
            this.revision = revision;
            this.goal = goal;
            this.updatedAt = safe(updatedAt);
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

    public static final class BranchDecl {
        public final String id, name, purpose, status, parent;
        public final boolean stalled;
        public final int stalledDays;

        public BranchDecl(String id, String name, String purpose, String status, String parent,
                          boolean stalled, int stalledDays) {
            this.id = safe(id);
            this.name = safe(name);
            this.purpose = safe(purpose);
            this.status = safe(status);
            this.parent = safe(parent);
            this.stalled = stalled;
            this.stalledDays = Math.max(0, stalledDays);
        }
    }

    public static final class Lane {
        public final String id, name, question, purpose, now, next;
        public final int colorIndex;
        public final boolean stalled;
        public final int stalledDays;
        public final List<BranchDecl> branches;
        public final Map<String, BranchDecl> branchById;

        public Lane(String id, String name, String question, String now, String next, int colorIndex) {
            this(id, name, question, "", now, next, colorIndex, false, 0, Collections.emptyList());
        }

        public Lane(String id, String name, String question, String purpose, String now, String next,
                    int colorIndex, boolean stalled, int stalledDays, List<BranchDecl> branches) {
            this.id = id;
            this.name = name;
            this.question = question;
            this.purpose = safe(purpose);
            this.now = now;
            this.next = next;
            this.colorIndex = colorIndex;
            this.stalled = stalled;
            this.stalledDays = Math.max(0, stalledDays);
            List<BranchDecl> list = branches == null ? Collections.emptyList() : branches;
            this.branches = Collections.unmodifiableList(list);
            Map<String, BranchDecl> map = new LinkedHashMap<>();
            for (BranchDecl b : list) {
                if (b != null && !b.id.isEmpty()) map.put(b.id, b);
            }
            this.branchById = Collections.unmodifiableMap(map);
        }

        public String subtitle() {
            return !purpose.isEmpty() ? purpose : question;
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
        public final boolean owner, isMerge;
        public final String branchId, branchName, branchPurpose, branchStatus, branchKey;
        public final boolean branchStalled;
        public final List<SourceUnit> units;
        public final List<String> from;
        public final Set<String> linked;

        public Point(
                String id, String lane, int branch, String date, String kind,
                String label, String note, boolean owner,
                List<SourceUnit> units, List<String> from, Set<String> linked) {
            this(id, lane, branch, date, kind, label, note, owner, units, from, linked,
                    "", "", "", "", false);
        }

        public Point(
                String id, String lane, int branch, String date, String kind,
                String label, String note, boolean owner,
                List<SourceUnit> units, List<String> from, Set<String> linked,
                String branchId, String branchName, String branchPurpose,
                String branchStatus, boolean branchStalled) {
            this.id = id;
            this.lane = lane;
            this.branch = Math.max(0, branch);
            this.date = date;
            this.kind = kind;
            this.label = label;
            this.note = note;
            this.owner = owner;
            this.units = units;
            this.from = from;
            this.linked = linked;
            this.isMerge = "merge".equals(kind) || (from != null && from.size() >= 2);
            this.branchId = safe(branchId);
            this.branchName = safe(branchName);
            this.branchPurpose = safe(branchPurpose);
            this.branchStatus = safe(branchStatus);
            this.branchStalled = branchStalled;
            this.branchKey = RoadmapStalled.branchKeyOf(this.branchId, this.branchName, this.branch);
        }

        public String displayKind() {
            return isMerge ? "merge" : kind;
        }
    }

    public static final class BranchState {
        public final String key, id, laneId, name, purpose, status, parentId;
        public final boolean named, stalled;
        public final int track, idleDays, stalledDays;
        public final String lastDate, firstPointId, lastPointId;
        public final List<String> pointIds;

        public BranchState(String key, String id, String laneId, boolean named,
                           String name, String purpose, String status, String parentId,
                           int track, String lastDate, int idleDays, boolean stalled, int stalledDays,
                           String firstPointId, String lastPointId, List<String> pointIds) {
            this.key = key;
            this.id = id;
            this.laneId = laneId;
            this.named = named;
            this.name = name;
            this.purpose = purpose;
            this.status = status;
            this.parentId = parentId;
            this.track = track;
            this.lastDate = lastDate;
            this.idleDays = idleDays;
            this.stalled = stalled;
            this.stalledDays = stalledDays;
            this.firstPointId = firstPointId;
            this.lastPointId = lastPointId;
            this.pointIds = pointIds;
        }

        public String displayName() {
            return !name.isEmpty() ? name : purpose;
        }
    }

    public static final class LaneState {
        public final Lane lane;
        public final boolean active, stalled;
        public final String lastDate;
        public final int idleDays, stalledDays;
        public final List<BranchState> branches;
        public final Map<String, BranchState> branchByPointId;
        public final Map<Integer, BranchState> branchByTrack;

        public LaneState(Lane lane, boolean active, String lastDate, int idleDays,
                         boolean stalled, int stalledDays, List<BranchState> branches,
                         Map<String, BranchState> branchByPointId,
                         Map<Integer, BranchState> branchByTrack) {
            this.lane = lane;
            this.active = active;
            this.lastDate = lastDate;
            this.idleDays = idleDays;
            this.stalled = stalled;
            this.stalledDays = stalledDays;
            this.branches = branches;
            this.branchByPointId = branchByPointId;
            this.branchByTrack = branchByTrack;
        }
    }

    public static final class TailSegment {
        public final String laneId, branchId, lastDate;
        public final PlacedPoint lastPoint;
        public final int colorIndex, stalledDays;
        public final boolean branch, stalled;

        public TailSegment(String laneId, String branchId, PlacedPoint lastPoint,
                           int colorIndex, boolean branch, boolean stalled,
                           int stalledDays, String lastDate) {
            this.laneId = laneId;
            this.branchId = branchId;
            this.lastPoint = lastPoint;
            this.colorIndex = colorIndex;
            this.branch = branch;
            this.stalled = stalled;
            this.stalledDays = stalledDays;
            this.lastDate = lastDate;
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

        /** Label ordered newest-to-oldest for the upward-flowing mobile timeline. */
        public String labelDescending() {
            String f = shortDate(from), t = shortDate(to);
            return f.equals(t) ? f : t + " – " + f;
        }
    }

    public static final class PlacedPoint {
        public final Point point;
        public final Lane lane;
        public final int rowIndex, bandIndex, trackIndex, branchOffset, branchTrack, colorIndex;
        public final LaneState laneState;
        public final BranchState branchState;

        public PlacedPoint(Point point, Lane lane, int rowIndex, int bandIndex,
                           int trackIndex, int branchOffset, int colorIndex) {
            this(point, lane, rowIndex, bandIndex, trackIndex, branchOffset, branchOffset, colorIndex, null, null);
        }

        public PlacedPoint(Point point, Lane lane, int rowIndex, int bandIndex,
                           int trackIndex, int branchOffset, int branchTrack, int colorIndex,
                           LaneState laneState, BranchState branchState) {
            this.point = point;
            this.lane = lane;
            this.rowIndex = rowIndex;
            this.bandIndex = bandIndex;
            this.trackIndex = trackIndex;
            this.branchOffset = branchOffset;
            this.branchTrack = branchTrack;
            this.colorIndex = colorIndex;
            this.laneState = laneState;
            this.branchState = branchState;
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
        public final String referenceDate;
        public final List<Lane> visibleLanes;
        public final List<DateBand> bands;
        public final List<PlacedPoint> points;
        public final List<PlacedEdge> edges;
        public final List<PlacedPoint> tails;
        public final List<TailSegment> tailSegments;
        public final List<BranchState> branches;
        public final Map<String, LaneState> laneStates;
        public final Map<String, PlacedPoint> byId;
        public final List<RoadmapLanePack.LaneTrack> laneTracks;
        public final Map<String, Integer> laneTrackIndex;
        public final Map<String, RoadmapLanePack.LaneSpan> laneSpans;
        public final boolean hasStalled;
        public final boolean hasActiveBranchTail;

        public PortraitLayout(boolean singleLaneMode, int trackCount, String referenceDate,
                              List<Lane> visibleLanes, List<DateBand> bands,
                              List<PlacedPoint> points, List<PlacedEdge> edges,
                              List<PlacedPoint> tails, List<TailSegment> tailSegments,
                              List<BranchState> branches, Map<String, LaneState> laneStates,
                              Map<String, PlacedPoint> byId,
                              boolean hasStalled, boolean hasActiveBranchTail) {
            this(singleLaneMode, trackCount, referenceDate, visibleLanes, bands, points, edges,
                    tails, tailSegments, branches, laneStates, byId, Collections.emptyList(),
                    Collections.emptyMap(), Collections.emptyMap(), hasStalled, hasActiveBranchTail);
        }

        public PortraitLayout(boolean singleLaneMode, int trackCount, String referenceDate,
                              List<Lane> visibleLanes, List<DateBand> bands,
                              List<PlacedPoint> points, List<PlacedEdge> edges,
                              List<PlacedPoint> tails, List<TailSegment> tailSegments,
                              List<BranchState> branches, Map<String, LaneState> laneStates,
                              Map<String, PlacedPoint> byId,
                              List<RoadmapLanePack.LaneTrack> laneTracks,
                              Map<String, Integer> laneTrackIndex,
                              Map<String, RoadmapLanePack.LaneSpan> laneSpans,
                              boolean hasStalled, boolean hasActiveBranchTail) {
            this.singleLaneMode = singleLaneMode; this.trackCount = trackCount;
            this.referenceDate = safe(referenceDate); this.visibleLanes = visibleLanes;
            this.bands = bands; this.points = points; this.edges = edges;
            this.tails = tails; this.tailSegments = tailSegments; this.branches = branches;
            this.laneStates = laneStates; this.byId = byId;
            this.laneTracks = laneTracks; this.laneTrackIndex = laneTrackIndex; this.laneSpans = laneSpans;
            this.hasStalled = hasStalled; this.hasActiveBranchTail = hasActiveBranchTail;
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
        String updatedAt = safe(doc.optString("updated_at", ""));
        if (updatedAt.isEmpty()) updatedAt = safe(root.optString("updated_at", ""));
        List<Lane> lanes = new ArrayList<>();
        JSONArray rawLanes = doc.optJSONArray("lanes");
        for (int i = 0; rawLanes != null && i < rawLanes.length(); i++) {
            JSONObject o = rawLanes.optJSONObject(i);
            if (o == null) continue;
            String id = safe(o.optString("id", ""));
            if (id.isEmpty()) continue;
            List<BranchDecl> bDecls = parseLaneBranches(o.optJSONArray("branches"));
            int stalledDays = o.optInt("stalled_days", o.optInt("stalledDays", 0));
            lanes.add(new Lane(id, safe(o.optString("name", id)),
                    safe(o.optString("question", "")), safe(o.optString("purpose", "")),
                    safe(o.optString("now", "")), safe(o.optString("next", "")),
                    lanes.size(), o.optBoolean("stalled", false), stalledDays, bDecls));
        }
        List<Point> points = new ArrayList<>();
        JSONArray rawPoints = doc.optJSONArray("points");
        for (int i = 0; rawPoints != null && i < rawPoints.length(); i++) {
            JSONObject o = rawPoints.optJSONObject(i);
            if (o == null) continue;
            String id = safe(o.optString("id", "")), lane = safe(o.optString("lane", ""));
            if (id.isEmpty() || lane.isEmpty()) continue;
            String k = safe(o.optString("kind", "ok"));
            if (!"start".equals(k) && !"fail".equals(k) && !"turn".equals(k) && !"merge".equals(k)) k = "ok";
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
                    units, stringList(o.optJSONArray("from")), new HashSet<>(stringList(o.optJSONArray("linked"))),
                    safe(o.optString("branch_id", "")), safe(o.optString("branch_name", "")),
                    safe(o.optString("branch_purpose", "")), safe(o.optString("branch_status", "")),
                    o.optBoolean("branch_stalled", false)));
        }
        return (lanes.isEmpty() && points.isEmpty()) ? null : new RoadmapDocument(revision, goal, updatedAt, lanes, points);
    }

    private static List<BranchDecl> parseLaneBranches(JSONArray raw) {
        if (raw == null || raw.length() == 0) return Collections.emptyList();
        List<BranchDecl> out = new ArrayList<>(raw.length());
        for (int i = 0; i < raw.length(); i++) {
            JSONObject o = raw.optJSONObject(i);
            if (o == null) continue;
            String id = safe(o.optString("id", ""));
            if (id.isEmpty()) continue;
            int sd = o.optInt("stalled_days", o.optInt("stalledDays", 0));
            out.add(new BranchDecl(id, safe(o.optString("name", "")),
                    safe(o.optString("purpose", "")), safe(o.optString("status", "")),
                    safe(o.optString("parent", "")), o.optBoolean("stalled", false), sd));
        }
        return out;
    }

    /** Exact port of web {@code dateBands(dates, max)}: merges sparsest adjacent bands down to {@code max}. */
    public static List<DateBand> dateBands(List<String> dates, int max) {
        if (dates == null || dates.isEmpty()) return Collections.emptyList();
        List<String> sorted = new ArrayList<>();
        for (String d : dates) {
            if (d == null || d.isEmpty()) continue;
            sorted.add(d.length() >= 10 ? d.substring(0, 10) : d);
        }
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
        return layoutPortrait(doc, filterLaneId, null, RoadmapStalled.DEFAULT_ROADMAP_STALLED_DAYS);
    }

    public static PortraitLayout layoutPortrait(
            RoadmapDocument doc, String filterLaneId, String referenceDateOverride, int stalledDays) {
        if (doc == null) {
            return new PortraitLayout(false, 1, "", Collections.emptyList(), Collections.emptyList(),
                    Collections.emptyList(), Collections.emptyList(), Collections.emptyList(),
                    Collections.emptyList(), Collections.emptyList(), Collections.emptyMap(),
                    Collections.emptyMap(), false, false);
        }
        String refDate = RoadmapStalled.resolveReferenceDate(doc.updatedAt, doc.points, referenceDateOverride);
        Map<String, LaneState> allLaneStates = RoadmapStalled.evaluateLanes(doc, refDate, stalledDays);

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
        // The mobile roadmap reads upward in time. Keep the newest point at row 0 so
        // the default viewport opens on the latest work while causal edges still identify
        // their source and destination by id.
        List<Point> ordered = sortLatestFirst(visible, origIdx);
        List<String> dates = new ArrayList<>(ordered.size());
        int maxBranch = 0;
        for (Point p : ordered) {
            dates.add(p.date);
            LaneState ls = allLaneStates.get(p.lane);
            BranchState bs = ls == null ? null : ls.branchByPointId.get(p.id);
            int brTrack = bs != null ? bs.track : p.branch;
            if (brTrack > maxBranch) maxBranch = brTrack;
        }
        List<DateBand> bands = dateBands(dates, MAX_BANDS);
        Collections.reverse(bands);
        boolean single = visibleLanes.size() == 1;
        RoadmapLanePack.Result pack = single
                ? new RoadmapLanePack.Result(Collections.emptyList(), Collections.emptyMap(), Collections.emptyMap())
                : RoadmapLanePack.pack(visibleLanes, ordered, allLaneStates);
        int trackCount = single ? Math.max(1, maxBranch + 1) : Math.max(1, pack.tracks.size());

        List<PlacedPoint> placed = new ArrayList<>(ordered.size());
        Map<String, PlacedPoint> byId = new LinkedHashMap<>();
        for (int row = 0; row < ordered.size(); row++) {
            Point p = ordered.get(row);
            Lane l = doc.laneById.get(p.lane);
            LaneState ls = allLaneStates.get(p.lane);
            BranchState bs = ls == null ? null : ls.branchByPointId.get(p.id);
            int brTrack = bs != null ? bs.track : p.branch;
            int bIdx = Math.max(0, bands.size() - 1);
            String pointDate = RoadmapStalled.isoDate(p.date);
            if (pointDate.isEmpty()) pointDate = p.date.length() >= 10 ? p.date.substring(0, 10) : p.date;
            for (int i = 0; i < bands.size(); i++) {
                DateBand band = bands.get(i);
                String from = band.from.length() >= 10 ? band.from.substring(0, 10) : band.from;
                String to = band.to.length() >= 10 ? band.to.substring(0, 10) : band.to;
                if (pointDate.compareTo(from) >= 0 && pointDate.compareTo(to) <= 0) { bIdx = i; break; }
            }
            int tIdx = single ? brTrack : pack.trackByLaneId.getOrDefault(p.lane, laneTrack.getOrDefault(p.lane, 0));
            PlacedPoint pp = new PlacedPoint(p, l, row, bIdx, tIdx, single ? 0 : brTrack, brTrack,
                    l == null ? 0 : l.colorIndex, ls, bs);
            placed.add(pp);
            byId.put(p.id, pp);
        }

        List<PlacedEdge> edges = new ArrayList<>();
        for (PlacedPoint to : placed) {
            for (String fid : to.point.from) {
                PlacedPoint from = byId.get(fid);
                if (from == null) continue;
                boolean main = from.point.lane.equals(to.point.lane) && from.branchTrack == 0 && to.branchTrack == 0;
                edges.add(new PlacedEdge(from, to, from.colorIndex, main, to.point.linked.contains(fid)));
            }
        }
        // Unlinked/inferred edges first so confirmed edges draw on top.
        List<PlacedEdge> sortedEdges = new ArrayList<>(edges.size());
        for (PlacedEdge e : edges) if (!e.linked) sortedEdges.add(e);
        for (PlacedEdge e : edges) if (e.linked) sortedEdges.add(e);

        List<PlacedPoint> tails = new ArrayList<>();
        List<TailSegment> tailSegments = new ArrayList<>();
        List<BranchState> visibleBranches = new ArrayList<>();
        boolean hasStalled = false;
        boolean hasActiveBranchTail = false;
        for (Lane l : visibleLanes) {
            LaneState ls = allLaneStates.get(l.id);
            boolean laneActive = ls == null || ls.active;
            boolean laneStalled = ls != null && ls.stalled;
            if (laneStalled) hasStalled = true;
            PlacedPoint lastMain = null;
            String lastMainDate = "";
            for (PlacedPoint pp : placed) {
                if (!pp.point.lane.equals(l.id) || pp.branchTrack != 0) continue;
                String d = RoadmapStalled.isoDate(pp.point.date);
                if (lastMain == null || d.compareTo(lastMainDate) > 0
                        || (d.equals(lastMainDate) && pp.rowIndex < lastMain.rowIndex)) {
                    lastMain = pp;
                    lastMainDate = d;
                }
            }
            if (laneActive && lastMain != null) {
                tails.add(lastMain);
                tailSegments.add(new TailSegment(l.id, "", lastMain, l.colorIndex, false,
                        laneStalled, ls == null ? 0 : ls.stalledDays, ls == null ? "" : ls.lastDate));
            }
            if (ls != null) {
                for (BranchState bs : ls.branches) {
                    visibleBranches.add(bs);
                    if (bs.stalled) hasStalled = true;
                    if ("active".equals(bs.status)) {
                        PlacedPoint lastBr = byId.get(bs.lastPointId);
                        if (lastBr != null) {
                            tailSegments.add(new TailSegment(l.id, bs.id, lastBr, l.colorIndex, true,
                                    bs.stalled, bs.stalledDays, bs.lastDate));
                            if (!bs.stalled) hasActiveBranchTail = true;
                        }
                    }
                }
            }
        }
        return new PortraitLayout(single, trackCount, refDate, visibleLanes, bands, placed, sortedEdges,
                tails, tailSegments, visibleBranches, allLaneStates, byId,
                pack.tracks, pack.trackByLaneId, pack.spanByLaneId, hasStalled, hasActiveBranchTail);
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

    static List<Point> sortTopToBottom(List<Point> points, Map<String, Integer> origIdx) {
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

    /**
     * Orders the display from newest to oldest while keeping each child above its
     * causal predecessor. This is the reverse topological order of {@link #sortTopToBottom}.
     */
    static List<Point> sortLatestFirst(List<Point> points, Map<String, Integer> origIdx) {
        if (points.size() <= 1) return new ArrayList<>(points);
        Map<String, Point> map = new HashMap<>();
        Map<String, Integer> childCount = new HashMap<>();
        Map<String, List<String>> parents = new HashMap<>();
        for (Point p : points) {
            map.put(p.id, p);
            childCount.put(p.id, 0);
            parents.put(p.id, new ArrayList<>());
        }
        for (Point child : points) {
            for (String parentId : child.from) {
                if (!map.containsKey(parentId)) continue;
                childCount.put(parentId, childCount.get(parentId) + 1);
                parents.get(child.id).add(parentId);
            }
        }
        Comparator<Point> cmp = (a, b) -> {
            int c = b.date.compareTo(a.date);
            return c != 0 ? c : Integer.compare(origIdx.getOrDefault(b.id, 0), origIdx.getOrDefault(a.id, 0));
        };
        List<Point> ready = new ArrayList<>();
        for (Point p : points) if (childCount.get(p.id) == 0) ready.add(p);
        ready.sort(cmp);

        List<Point> out = new ArrayList<>(points.size());
        Set<String> seen = new HashSet<>();
        while (!ready.isEmpty()) {
            Point cur = ready.remove(0);
            if (!seen.add(cur.id)) continue;
            out.add(cur);
            boolean added = false;
            for (String parentId : parents.get(cur.id)) {
                int count = childCount.get(parentId) - 1;
                childCount.put(parentId, count);
                if (count == 0) { ready.add(map.get(parentId)); added = true; }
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
