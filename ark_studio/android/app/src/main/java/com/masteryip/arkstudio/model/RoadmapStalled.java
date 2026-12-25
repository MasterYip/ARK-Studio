/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.time.DateTimeException;
import java.time.LocalDate;
import java.time.temporal.ChronoUnit;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * Pure stalled-line and side-branch status calculation for the Android Roadmap,
 * aligned with web {@code graph-roadmap-model.js} (T-0897 @ {@code c277e505} / T-0899).
 */
public final class RoadmapStalled {
    public static final int DEFAULT_ROADMAP_STALLED_DAYS = 14;

    private RoadmapStalled() {}

    /** Extracts a validated {@code YYYY-MM-DD} prefix, or empty string on invalid input. */
    public static String isoDate(String value) {
        if (value == null) return "";
        String trimmed = value.trim();
        if (trimmed.length() < 10) return "";
        String s = trimmed.substring(0, 10);
        if (s.charAt(4) != '-' || s.charAt(7) != '-') return "";
        for (int i = 0; i < 10; i++) {
            if (i == 4 || i == 7) continue;
            char c = s.charAt(i);
            if (c < '0' || c > '9') return "";
        }
        return parseUtcDate(s) != null ? s : "";
    }

    private static LocalDate parseUtcDate(String s) {
        if (s == null || s.length() != 10) return null;
        try {
            int y = Integer.parseInt(s.substring(0, 4));
            int m = Integer.parseInt(s.substring(5, 7));
            int d = Integer.parseInt(s.substring(8, 10));
            return LocalDate.of(y, m, d);
        } catch (NumberFormatException | DateTimeException e) {
            return null;
        }
    }

    /** Whole UTC calendar days from {@code fromDate} to {@code toDate} (0 on invalid dates). */
    public static int daysBetweenDates(String fromDate, String toDate) {
        String aStr = isoDate(fromDate);
        String bStr = isoDate(toDate);
        if (aStr.isEmpty() || bStr.isEmpty()) return 0;
        LocalDate a = parseUtcDate(aStr);
        LocalDate b = parseUtcDate(bStr);
        if (a == null || b == null) return 0;
        return (int) ChronoUnit.DAYS.between(a, b);
    }

    /**
     * Resolves the reference date: explicit override if valid, otherwise
     * {@code max(docUpdatedAt, latestPointDate)}.
     */
    public static String resolveReferenceDate(
            String docUpdatedAt, List<RoadmapModel.Point> points, String referenceDateOverride) {
        String optRef = isoDate(referenceDateOverride);
        if (!optRef.isEmpty()) return optRef;
        String latest = "";
        if (points != null) {
            for (RoadmapModel.Point p : points) {
                String d = isoDate(p == null ? null : p.date);
                if (!d.isEmpty() && (latest.isEmpty() || d.compareTo(latest) > 0)) latest = d;
            }
        }
        String docUpdated = isoDate(docUpdatedAt);
        if (!docUpdated.isEmpty() && !latest.isEmpty()) {
            return docUpdated.compareTo(latest) >= 0 ? docUpdated : latest;
        }
        return !docUpdated.isEmpty() ? docUpdated : latest;
    }

    /** Stable logical branch key matching web {@code branchKeyOf(point)}. */
    public static String branchKeyOf(String branchId, String branchName, int branchSlot) {
        String id = branchId == null ? "" : branchId.trim();
        if (!id.isEmpty()) return "id:" + id;
        String name = branchName == null ? "" : branchName.trim();
        if (!name.isEmpty() && branchSlot > 0) return "name:" + name;
        if (branchSlot > 0) return "slot:" + branchSlot;
        if (!name.isEmpty()) return "name:" + name;
        return "";
    }

    private static final class BranchDraft {
        final String key, id, laneId;
        boolean named;
        String name, purpose, explicitStatus, parentId;
        boolean explicitStalled;
        int explicitStalledDays, explicitBranch, track;
        final List<RoadmapModel.Point> points = new ArrayList<>();

        BranchDraft(String key, String id, String laneId, boolean named,
                    RoadmapModel.BranchDecl bm, int explicitBranch) {
            this.key = key;
            this.id = id;
            this.laneId = laneId;
            this.named = named;
            this.name = bm != null ? bm.name : "";
            this.purpose = bm != null ? bm.purpose : "";
            this.explicitStatus = bm != null ? bm.status : "";
            this.explicitStalled = bm != null && bm.stalled;
            this.explicitStalledDays = bm != null ? bm.stalledDays : 0;
            this.parentId = bm != null ? bm.parent : "";
            this.explicitBranch = explicitBranch;
        }
    }

    /**
     * Evaluates completion and stalled status for every lane and side branch in {@code doc}.
     * Always runs on the full document so single-lane filtering keeps identical stalled results.
     */
    static Map<String, RoadmapModel.LaneState> evaluateLanes(
            RoadmapModel.RoadmapDocument doc, String refDate, int stalledDays) {
        if (doc == null || doc.lanes.isEmpty()) return Collections.emptyMap();
        int threshold = stalledDays > 0 ? stalledDays : DEFAULT_ROADMAP_STALLED_DAYS;

        Map<String, Integer> origIdx = new HashMap<>();
        Map<String, List<RoadmapModel.Point>> outgoing = new HashMap<>();
        for (int i = 0; i < doc.points.size(); i++) {
            RoadmapModel.Point p = doc.points.get(i);
            origIdx.put(p.id, i);
        }
        List<RoadmapModel.Point> orderedAll = RoadmapModel.sortTopToBottom(doc.points, origIdx);
        for (RoadmapModel.Point p : orderedAll) {
            for (String fid : p.from) {
                if (!doc.pointById.containsKey(fid)) continue;
                outgoing.computeIfAbsent(fid, k -> new ArrayList<>()).add(p);
            }
        }

        Map<String, RoadmapModel.LaneState> result = new LinkedHashMap<>();
        for (RoadmapModel.Lane lane : doc.lanes) {
            List<RoadmapModel.Point> own = new ArrayList<>();
            for (RoadmapModel.Point p : orderedAll) {
                if (lane.id.equals(p.lane)) own.add(p);
            }

            Map<String, BranchDraft> draftsMap = new LinkedHashMap<>();
            for (RoadmapModel.Point p : own) {
                if (p.branchKey.isEmpty()) continue;
                BranchDraft g = draftsMap.get(p.branchKey);
                if (g == null) {
                    String rawId = p.branchKey.startsWith("id:") ? p.branchKey.substring(3)
                            : (p.branchKey.startsWith("name:") ? p.branchKey.substring(5) : p.branchKey);
                    RoadmapModel.BranchDecl bm = lane.branchById.get(rawId);
                    g = new BranchDraft(p.branchKey, rawId, lane.id, !p.branchKey.startsWith("slot:"), bm, p.branch);
                    draftsMap.put(p.branchKey, g);
                }
                g.points.add(p);
                if (g.name.isEmpty() && !p.branchName.isEmpty()) g.name = p.branchName;
                if (g.purpose.isEmpty() && !p.branchPurpose.isEmpty()) g.purpose = p.branchPurpose;
                if (!g.name.isEmpty() || !g.purpose.isEmpty()) g.named = true;
                if (!p.branchStatus.isEmpty()) g.explicitStatus = p.branchStatus;
                if (p.branchStalled) g.explicitStalled = true;
                if (g.explicitBranch == 0 && p.branch > 0) g.explicitBranch = p.branch;
            }

            List<BranchDraft> drafts = new ArrayList<>(draftsMap.values());
            Set<Integer> usedTracks = new HashSet<>();
            for (BranchDraft g : drafts) {
                if (!g.named || g.explicitBranch > 0) {
                    int candidate = Math.max(1, g.explicitBranch);
                    while (usedTracks.contains(candidate)) candidate++;
                    g.track = candidate;
                    usedTracks.add(candidate);
                }
            }
            for (BranchDraft g : drafts) {
                if (g.track > 0) continue;
                int candidate = 1;
                while (usedTracks.contains(candidate)) candidate++;
                g.track = candidate;
                usedTracks.add(candidate);
            }

            List<RoadmapModel.BranchState> branches = new ArrayList<>(drafts.size());
            Map<String, RoadmapModel.BranchState> branchByPointId = new HashMap<>();
            Map<Integer, RoadmapModel.BranchState> branchByTrack = new LinkedHashMap<>();
            boolean hasActiveBranch = false;

            for (BranchDraft g : drafts) {
                RoadmapModel.Point first = g.points.get(0);
                RoadmapModel.Point last = g.points.get(g.points.size() - 1);
                if (g.parentId.isEmpty()) {
                    for (String fid : first.from) {
                        RoadmapModel.Point parentPt = doc.pointById.get(fid);
                        if (parentPt != null && lane.id.equals(parentPt.lane)
                                && !parentPt.branchKey.isEmpty() && !parentPt.branchKey.equals(g.key)) {
                            BranchDraft pg = draftsMap.get(parentPt.branchKey);
                            if (pg != null) { g.parentId = pg.id; break; }
                        }
                    }
                }
                boolean feedsConvergence = false;
                for (RoadmapModel.Point p : g.points) {
                    List<RoadmapModel.Point> outs = outgoing.get(p.id);
                    if (outs == null) continue;
                    for (RoadmapModel.Point to : outs) {
                        if (!lane.id.equals(to.lane)) { feedsConvergence = true; continue; }
                        if (g.key.equals(to.branchKey)) continue;
                        boolean toParent = !g.parentId.isEmpty()
                                && (("id:" + g.parentId).equals(to.branchKey)
                                || ("name:" + g.parentId).equals(to.branchKey));
                        if (to.isMerge || to.branchKey.isEmpty() || toParent) {
                            feedsConvergence = true;
                        }
                    }
                }
                String status = !g.explicitStatus.isEmpty()
                        ? g.explicitStatus
                        : ("fail".equals(last.kind) ? "dropped" : (feedsConvergence ? "merged" : "active"));
                String branchLastDate = isoDate(last.date);
                int branchIdleDays = (!branchLastDate.isEmpty() && !refDate.isEmpty())
                        ? Math.max(0, daysBetweenDates(branchLastDate, refDate)) : 0;
                boolean branchStalled = "active".equals(status)
                        && (g.explicitStalled || branchIdleDays >= threshold);
                int branchStalledDays = branchStalled
                        ? (g.explicitStalledDays > 0 ? g.explicitStalledDays
                        : (branchIdleDays > 0 ? branchIdleDays : threshold))
                        : 0;
                if ("active".equals(status)) hasActiveBranch = true;

                List<String> pointIds = new ArrayList<>(g.points.size());
                for (RoadmapModel.Point p : g.points) pointIds.add(p.id);
                RoadmapModel.BranchState bs = new RoadmapModel.BranchState(
                        g.key, g.id, lane.id, g.named, g.name, g.purpose, status, g.parentId,
                        g.track, branchLastDate, branchIdleDays, branchStalled, branchStalledDays,
                        first.id, last.id, Collections.unmodifiableList(pointIds));
                branches.add(bs);
                branchByTrack.put(g.track, bs);
                for (RoadmapModel.Point p : g.points) branchByPointId.put(p.id, bs);
            }

            boolean active = true;
            String lastDate = "";
            if (!own.isEmpty()) {
                RoadmapModel.Point last = own.get(own.size() - 1);
                lastDate = isoDate(last.date);
                boolean mergesOut = false;
                for (RoadmapModel.Point p : own) {
                    if (!last.date.equals(p.date)) continue;
                    List<RoadmapModel.Point> outs = outgoing.get(p.id);
                    if (outs == null) continue;
                    for (RoadmapModel.Point to : outs) {
                        if (to.isMerge || "merge".equals(to.kind)) { mergesOut = true; break; }
                    }
                    if (mergesOut) break;
                }
                RoadmapModel.BranchState lastBr = branchByPointId.get(last.id);
                String lastBrStatus = lastBr == null ? "" : lastBr.status;
                boolean terminal = last.isMerge || "merge".equals(last.kind) || "fail".equals(last.kind)
                        || "merged".equals(lastBrStatus) || "dropped".equals(lastBrStatus) || mergesOut;
                active = hasActiveBranch || !terminal;
            }
            int idleDays = (!lastDate.isEmpty() && !refDate.isEmpty())
                    ? Math.max(0, daysBetweenDates(lastDate, refDate)) : 0;
            boolean stalled = active && (lane.stalled || idleDays >= threshold);
            int laneStalledDays = stalled
                    ? (lane.stalledDays > 0 ? lane.stalledDays : (idleDays > 0 ? idleDays : threshold))
                    : 0;
            result.put(lane.id, new RoadmapModel.LaneState(
                    lane, active, lastDate, idleDays, stalled, laneStalledDays,
                    Collections.unmodifiableList(branches),
                    Collections.unmodifiableMap(branchByPointId),
                    Collections.unmodifiableMap(branchByTrack)));
        }
        return Collections.unmodifiableMap(result);
    }
}
