/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Temporal-interval swimlane track packing for Roadmap layouts (exact port of Web
 * {@code packLaneRows} in {@code graph-roadmap-model.js}, T-1181): finished/terminal
 * research lines release their column/row at {@code endRank}, allowing later lines
 * to reuse the same swimlane track without wasting horizontal/vertical space.
 */
public final class RoadmapLanePack {
    private RoadmapLanePack() {}

    public static final class LaneSpan {
        public final String laneId;
        public final int startRank;
        public final int endRank;
        public final boolean active;

        public LaneSpan(String laneId, int startRank, int endRank, boolean active) {
            this.laneId = laneId == null ? "" : laneId;
            this.startRank = Math.max(0, startRank);
            this.endRank = Math.max(this.startRank, endRank);
            this.active = active;
        }

        int effectiveEnd() {
            return active ? Integer.MAX_VALUE : endRank;
        }
    }

    public static final class LaneTrack {
        public final int trackIndex;
        public final boolean shared;
        public final List<RoadmapModel.Lane> lanes;
        public final RoadmapModel.Lane nowLane;

        public LaneTrack(int trackIndex, List<RoadmapModel.Lane> lanes, RoadmapModel.Lane nowLane) {
            this.trackIndex = trackIndex;
            this.lanes = Collections.unmodifiableList(new ArrayList<>(lanes));
            this.shared = this.lanes.size() > 1;
            this.nowLane = nowLane;
        }
    }

    public static final class Result {
        public final List<LaneTrack> tracks;
        public final Map<String, Integer> trackByLaneId;
        public final Map<String, LaneSpan> spanByLaneId;

        public Result(
                List<LaneTrack> tracks,
                Map<String, Integer> trackByLaneId,
                Map<String, LaneSpan> spanByLaneId) {
            this.tracks = Collections.unmodifiableList(tracks);
            this.trackByLaneId = Collections.unmodifiableMap(trackByLaneId);
            this.spanByLaneId = Collections.unmodifiableMap(spanByLaneId);
        }
    }

    private static final class Entry {
        final int index;
        final int start;
        final int end;

        Entry(int index, int start, int end) {
            this.index = index;
            this.start = start;
            this.end = end;
        }
    }

    /**
     * Greedy interval packing matching Web {@code packLaneRows(spans)}.
     * Ties keep input order so track assignment is deterministic.
     */
    public static int[] packLaneTracks(List<LaneSpan> spans) {
        if (spans == null || spans.isEmpty()) return new int[0];
        List<Entry> entries = new ArrayList<>(spans.size());
        for (int i = 0; i < spans.size(); i++) {
            LaneSpan s = spans.get(i);
            entries.add(new Entry(i, s.startRank, s.effectiveEnd()));
        }
        entries.sort(Comparator.comparingInt((Entry e) -> e.start).thenComparingInt(e -> e.index));
        List<List<Entry>> rows = new ArrayList<>();
        int[] result = new int[entries.size()];
        for (Entry entry : entries) {
            int row = 0;
            while (row < rows.size()) {
                boolean free = true;
                for (Entry other : rows.get(row)) {
                    if (!(entry.start > other.end)) {
                        free = false;
                        break;
                    }
                }
                if (free) break;
                row++;
            }
            if (row == rows.size()) rows.add(new ArrayList<>());
            rows.get(row).add(entry);
            result[entry.index] = row;
        }
        return result;
    }

    /** Computes temporal spans and packed swimlane tracks for {@code visibleLanes}. */
    public static Result pack(
            List<RoadmapModel.Lane> visibleLanes,
            List<RoadmapModel.Point> points,
            Map<String, RoadmapModel.LaneState> laneStates) {
        if (visibleLanes == null || visibleLanes.isEmpty()) {
            return new Result(Collections.emptyList(), Collections.emptyMap(), Collections.emptyMap());
        }
        Map<String, Integer> dateRank = new HashMap<>();
        List<String> dates = new ArrayList<>();
        for (RoadmapModel.Point p : points) {
            String d = RoadmapStalled.isoDate(p.date);
            if (!d.isEmpty() && !dateRank.containsKey(d)) {
                dateRank.put(d, 0);
                dates.add(d);
            }
        }
        Collections.sort(dates);
        for (int i = 0; i < dates.size(); i++) dateRank.put(dates.get(i), i);
        int dateEnd = dates.size();

        Map<String, RoadmapModel.Point> byId = new HashMap<>();
        Map<String, List<RoadmapModel.Point>> outgoing = new HashMap<>();
        for (RoadmapModel.Point p : points) byId.put(p.id, p);
        for (RoadmapModel.Point p : points) {
            for (String fid : p.from) {
                if (!byId.containsKey(fid)) continue;
                outgoing.computeIfAbsent(fid, k -> new ArrayList<>()).add(p);
            }
        }

        List<LaneSpan> spans = new ArrayList<>(visibleLanes.size());
        Map<String, LaneSpan> spanByLane = new HashMap<>();
        for (RoadmapModel.Lane lane : visibleLanes) {
            int minR = Integer.MAX_VALUE;
            int maxR = -1;
            int mergeEndR = -1;
            for (RoadmapModel.Point p : points) {
                if (!lane.id.equals(p.lane)) continue;
                String d = RoadmapStalled.isoDate(p.date);
                int r = dateRank.getOrDefault(d, 0);
                if (r < minR) minR = r;
                if (r > maxR) maxR = r;
                List<RoadmapModel.Point> outs = outgoing.get(p.id);
                if (outs != null) {
                    for (RoadmapModel.Point to : outs) {
                        if (!lane.id.equals(to.lane) && (to.isMerge || "merge".equals(to.kind))) {
                            int tr = dateRank.getOrDefault(RoadmapStalled.isoDate(to.date), r);
                            if (tr > mergeEndR) mergeEndR = tr;
                        }
                    }
                }
            }
            RoadmapModel.LaneState ls = laneStates == null ? null : laneStates.get(lane.id);
            boolean active = ls == null || ls.active;
            int startRank = maxR < 0 ? 0 : minR;
            int endRank = maxR < 0 ? dateEnd : (active ? dateEnd : Math.max(maxR, mergeEndR));
            LaneSpan span = new LaneSpan(lane.id, startRank, endRank, active);
            spans.add(span);
            spanByLane.put(lane.id, span);
        }

        int[] packed = packLaneTracks(spans);
        int maxTrack = 0;
        for (int t : packed) if (t > maxTrack) maxTrack = t;
        List<List<RoadmapModel.Lane>> groups = new ArrayList<>();
        for (int i = 0; i <= maxTrack; i++) groups.add(new ArrayList<>());
        Map<String, Integer> trackByLane = new HashMap<>();
        for (int i = 0; i < visibleLanes.size(); i++) {
            RoadmapModel.Lane lane = visibleLanes.get(i);
            groups.get(packed[i]).add(lane);
            trackByLane.put(lane.id, packed[i]);
        }

        List<LaneTrack> tracks = new ArrayList<>(groups.size());
        for (int t = 0; t < groups.size(); t++) {
            List<RoadmapModel.Lane> group = groups.get(t);
            // Sort earliest-to-latest inside shared track; nowLane prefers active, else latest endRank.
            group.sort(Comparator.comparingInt((RoadmapModel.Lane l) -> spanByLane.get(l.id).startRank)
                    .thenComparing(l -> l.id));
            RoadmapModel.Lane nowLane = null;
            for (RoadmapModel.Lane l : group) {
                if (spanByLane.get(l.id).active) { nowLane = l; break; }
            }
            if (nowLane == null && !group.isEmpty()) {
                nowLane = group.get(0);
                for (RoadmapModel.Lane l : group) {
                    if (spanByLane.get(l.id).endRank > spanByLane.get(nowLane.id).endRank) {
                        nowLane = l;
                    }
                }
            }
            tracks.add(new LaneTrack(t, group, nowLane));
        }
        return new Result(tracks, trackByLane, spanByLane);
    }

    /**
     * Exact CSS {@code position: sticky} coordinate for a segmented lane card inside its
     * temporal span {@code [spanStart, spanEnd]} when the viewport leading edge is {@code viewLead}.
     * Cards stick at {@code viewLead} while scrolling through their span, wait at {@code spanStart}
     * before entering, and ride smoothly off at {@code spanEnd - cardSize} when the next lane arrives.
     */
    public static float stickyCardPos(float viewLead, float spanStart, float spanEnd, float cardSize) {
        float maxStart = Math.max(spanStart, spanEnd - Math.max(0f, cardSize));
        return Math.max(spanStart, Math.min(viewLead, maxStart));
    }

    /** Maps a reversed (newest-first) band index back to chronological left-to-right order. */
    public static int chronologicalBandIndex(int reversedIndex, int bandCount) {
        if (bandCount <= 1) return 0;
        int clamped = Math.max(0, Math.min(bandCount - 1, reversedIndex));
        return (bandCount - 1) - clamped;
    }

    /**
     * Normalizes sorted (leading-to-trailing) sticky card spans on one shared swimlane track:
     * anchors the first segment at {@code minLead} (never leaving a blank header bar), enforces
     * {@code end >= start + cardSize} with no overlap, and extends each outgoing span right up
     * to {@code next.start - gap} so the incoming card smoothly pushes it off with zero dead gap.
     */
    public static float[][] packStickySpans(
            float[] rawStarts, float[] rawEnds, float cardSize, float gap, float minLead, float maxTrail) {
        int n = rawStarts == null ? 0 : rawStarts.length;
        float[][] out = new float[n][2];
        if (n == 0) return out;
        float safeCard = Math.max(0f, cardSize);
        float safeGap = Math.max(0f, gap);
        for (int i = 0; i < n; i++) {
            float start = i == 0 ? minLead : Math.max(minLead, rawStarts[i]);
            float end = Math.max(start + safeCard, rawEnds[i]);
            if (i > 0) {
                float minStart = out[i - 1][0] + safeCard + safeGap;
                if (start < minStart) start = minStart;
                out[i - 1][1] = Math.max(out[i - 1][0] + safeCard, start - safeGap);
                if (end < start + safeCard) end = start + safeCard;
            }
            out[i][0] = start;
            out[i][1] = end;
        }
        if (maxTrail > out[n - 1][0]) {
            out[n - 1][1] = Math.max(out[n - 1][0] + safeCard, Math.min(out[n - 1][1], maxTrail));
        }
        return out;
    }
}
