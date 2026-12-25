/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * Scheduled roadmap suggestion acceptance (T-0822): reads roadmap_proposal metadata from Home/Needs
 * cards, finds pending same-project runs, and summarizes/compares a preview reply.
 */
public final class RoadmapProposal {
    public static final String STATE_PENDING = "pending";
    public static final String STATE_STALE = "stale";
    public static final String STATE_APPLIED = "applied";
    public static final String STATE_RETIRED = "retired";

    private RoadmapProposal() {}

    /** The scheduled run id carried by a card/item ({@code meta.roadmap_proposal.run}), or "". */
    public static String runOf(JSONObject source) {
        if (source == null) return "";
        String run = propRun(source.optJSONObject("roadmap_proposal"));
        if (run.isEmpty()) run = propRun(source.optJSONObject("roadmapProposal"));
        if (run.isEmpty()) {
            JSONObject meta = source.optJSONObject("meta");
            if (meta != null) run = propRun(meta.optJSONObject("roadmap_proposal"));
        }
        if (run.isEmpty()) {
            JSONObject unit = source.optJSONObject("unit");
            if (unit != null) run = runOf(unit);
        }
        if (run.isEmpty()) {
            JSONObject raw = source.optJSONObject("rawItem");
            if (raw != null) run = runOf(raw);
        }
        return run;
    }

    private static String propRun(JSONObject proposal) {
        if (proposal == null) return "";
        return proposal.optString("run", "").trim();
    }

    /** Whether a Home/Needs/feed card is a roadmap proposal acceptance card. */
    public static boolean isCard(JSONObject source) {
        return !runOf(source).isEmpty();
    }

    /** Runs in GET /api/project/schedules that still wait for roadmap acceptance. */
    public static List<JSONObject> pendingRuns(JSONObject payload) {
        List<JSONObject> out = new ArrayList<>();
        if (payload == null) return out;
        JSONArray runs = payload.optJSONArray("runs");
        if (runs == null) return out;
        for (int i = 0; i < runs.length(); i++) {
            JSONObject run = runs.optJSONObject(i);
            if (run == null) continue;
            if (!"suggest".equals(run.optString("mode", ""))) continue;
            if (!"ok".equals(run.optString("status", ""))) continue;
            if (!run.optBoolean("can_apply_roadmap", false)) continue;
            if (!blank(run.opt("applied_at"))) continue;
            if (run.optString("review", "").trim().isEmpty()) continue;
            out.add(run);
        }
        return out;
    }

    /** Whether a roadmap_preview reply still waits for acceptance. */
    public static boolean isPending(JSONObject preview) {
        if (preview == null) return false;
        if (!blank(preview.opt("applied_at"))) return false;
        String status = preview.optString("review_status", "").trim().toLowerCase(java.util.Locale.ROOT);
        if (!status.isEmpty() && !"review".equals(status)) return false;
        JSONObject proposed = preview.optJSONObject("proposed");
        return proposed != null && proposed.optJSONObject("roadmap") != null;
    }

    /** Pick the preview to show: preferred run, then project scope, then first pending. */
    public static JSONObject selectPreview(List<JSONObject> previews, String preferredRun) {
        if (previews == null || previews.isEmpty()) return null;
        String preferred = preferredRun == null ? "" : preferredRun.trim();
        if (!preferred.isEmpty()) {
            for (JSONObject p : previews) {
                if (p != null && preferred.equals(p.optString("run", ""))) return p;
            }
        }
        for (JSONObject p : previews) {
            if (p != null && p.optString("scope", "").trim().isEmpty() && isPending(p)) return p;
        }
        for (JSONObject p : previews) if (p != null && isPending(p)) return p;
        for (JSONObject p : previews) if (p != null && p.optString("scope", "").trim().isEmpty()) return p;
        return previews.get(0);
    }

    /** The roadmap document shown by the current/proposed toggle. */
    public static JSONObject document(JSONObject preview, boolean proposed) {
        if (preview == null) return null;
        JSONObject side = preview.optJSONObject(proposed ? "proposed" : "current");
        return side == null ? null : side.optJSONObject("roadmap");
    }

    /** Applied / stale / retired / pending state of a preview. */
    public static String state(JSONObject preview) {
        if (preview == null) return STATE_RETIRED;
        if (!blank(preview.opt("applied_at"))) return STATE_APPLIED;
        String status = preview.optString("review_status", "").trim().toLowerCase(java.util.Locale.ROOT);
        if (!status.isEmpty() && !"review".equals(status)) return STATE_RETIRED;
        if (preview.optBoolean("stale", false)) return STATE_STALE;
        return STATE_PENDING;
    }

    public static boolean canAccept(JSONObject preview) {
        String st = state(preview);
        return STATE_PENDING.equals(st) || STATE_STALE.equals(st);
    }

    /** Point &amp; lane diff sets between current and proposed roadmaps (T-0886 / T-0955). */
    public static final class Diff {
        public final boolean hasChanges;
        public final Set<String> addedPointIds;
        public final Set<String> removedPointIds;
        public final Set<String> addedLaneIds;
        public final Set<String> removedLaneIds;

        Diff(Set<String> addedPointIds, Set<String> removedPointIds,
             Set<String> addedLaneIds, Set<String> removedLaneIds) {
            this.addedPointIds = Collections.unmodifiableSet(addedPointIds);
            this.removedPointIds = Collections.unmodifiableSet(removedPointIds);
            this.addedLaneIds = Collections.unmodifiableSet(addedLaneIds);
            this.removedLaneIds = Collections.unmodifiableSet(removedLaneIds);
            this.hasChanges = !addedPointIds.isEmpty() || !removedPointIds.isEmpty()
                    || !addedLaneIds.isEmpty() || !removedLaneIds.isEmpty();
        }
    }

    /** Active-view highlight sets (proposed view -> added green; current view -> removed red). */
    public static final class Highlight {
        public static final int NONE = 0;
        public static final int ADDED = 1;
        public static final int REMOVED = 2;

        public final Set<String> addedPointIds;
        public final Set<String> removedPointIds;
        public final Set<String> addedLaneIds;
        public final Set<String> removedLaneIds;

        public Highlight(Set<String> addedPointIds, Set<String> removedPointIds,
                         Set<String> addedLaneIds, Set<String> removedLaneIds) {
            this.addedPointIds = addedPointIds == null ? Collections.emptySet() : Collections.unmodifiableSet(addedPointIds);
            this.removedPointIds = removedPointIds == null ? Collections.emptySet() : Collections.unmodifiableSet(removedPointIds);
            this.addedLaneIds = addedLaneIds == null ? Collections.emptySet() : Collections.unmodifiableSet(addedLaneIds);
            this.removedLaneIds = removedLaneIds == null ? Collections.emptySet() : Collections.unmodifiableSet(removedLaneIds);
        }

        public boolean hasAdded() { return !addedPointIds.isEmpty() || !addedLaneIds.isEmpty(); }
        public boolean hasRemoved() { return !removedPointIds.isEmpty() || !removedLaneIds.isEmpty(); }
        public boolean isEmpty() { return !hasAdded() && !hasRemoved(); }

        public int pointDiff(RoadmapModel.Point p) {
            if (p == null) return NONE;
            String id = p.id == null ? "" : p.id.trim();
            String fb = pointFallbackKey(p.lane, p.date, p.label);
            if ((!id.isEmpty() && addedPointIds.contains(id)) || (!fb.isEmpty() && addedPointIds.contains(fb))) return ADDED;
            if ((!id.isEmpty() && removedPointIds.contains(id)) || (!fb.isEmpty() && removedPointIds.contains(fb))) return REMOVED;
            return NONE;
        }

        public int laneDiff(String laneId) {
            String id = laneId == null ? "" : laneId.trim();
            if (id.isEmpty()) return NONE;
            if (addedLaneIds.contains(id)) return ADDED;
            if (removedLaneIds.contains(id)) return REMOVED;
            return NONE;
        }
    }

    /** Computes added/removed point &amp; lane key sets (id with lane|date|label fallback, matching Web). */
    public static Diff diff(JSONObject preview) {
        JSONObject proposed = document(preview, true);
        if (proposed == null) {
            return new Diff(Collections.emptySet(), Collections.emptySet(),
                    Collections.emptySet(), Collections.emptySet());
        }
        JSONObject current = document(preview, false);
        Set<String> curLanes = itemKeys(array(current, "lanes"), false);
        Set<String> propLanes = itemKeys(array(proposed, "lanes"), false);
        Set<String> curPoints = itemKeys(array(current, "points"), true);
        Set<String> propPoints = itemKeys(array(proposed, "points"), true);
        return new Diff(
                diffSet(propPoints, curPoints),
                diffSet(curPoints, propPoints),
                diffSet(propLanes, curLanes),
                diffSet(curLanes, propLanes));
    }

    /** Highlight sets for the active toggle view (proposed -> green added; current -> red removed). */
    public static Highlight highlightForView(JSONObject preview, boolean proposed) {
        if (!isPending(preview)) return null;
        Diff d = diff(preview);
        if (!d.hasChanges) return null;
        if (proposed) {
            if (d.addedPointIds.isEmpty() && d.addedLaneIds.isEmpty()) return null;
            return new Highlight(d.addedPointIds, Collections.emptySet(), d.addedLaneIds, Collections.emptySet());
        }
        if (d.removedPointIds.isEmpty() && d.removedLaneIds.isEmpty()) return null;
        return new Highlight(Collections.emptySet(), d.removedPointIds, Collections.emptySet(), d.removedLaneIds);
    }

    /** Whether a preview should be shown in the proposal bar (hides already-applied or retired runs). */
    public static boolean shouldDisplay(JSONObject preview) {
        return isPending(preview);
    }

    /** Counts and id-based additions/removals between current and proposed roadmaps. */
    public static JSONObject summary(JSONObject preview) {
        JSONObject current = document(preview, false);
        JSONObject proposed = document(preview, true);
        JSONArray curLanes = array(current, "lanes");
        JSONArray propLanes = array(proposed, "lanes");
        JSONArray curPoints = array(current, "points");
        JSONArray propPoints = array(proposed, "points");
        Diff d = diff(preview);
        JSONObject out = new JSONObject();
        try {
            out.put("currentLanes", curLanes.length());
            out.put("currentPoints", curPoints.length());
            out.put("proposedLanes", propLanes.length());
            out.put("proposedPoints", propPoints.length());
            out.put("addedLanes", d.addedLaneIds.size());
            out.put("removedLanes", d.removedLaneIds.size());
            out.put("addedPoints", d.addedPointIds.size());
            out.put("removedPoints", d.removedPointIds.size());
            String curGoal = current == null ? "" : current.optString("goal", "");
            String propGoal = proposed == null ? "" : proposed.optString("goal", "");
            out.put("goalChanged", proposed != null && current != null && !curGoal.equals(propGoal));
            out.put("changed", proposed != null && (current == null || !current.toString().equals(proposed.toString())));
        } catch (Exception ignored) {}
        return out;
    }

    private static JSONArray array(JSONObject doc, String key) {
        JSONArray arr = doc == null ? null : doc.optJSONArray(key);
        return arr == null ? new JSONArray() : arr;
    }

    private static Set<String> itemKeys(JSONArray list, boolean pointFallback) {
        Set<String> out = new LinkedHashSet<>();
        for (int i = 0; list != null && i < list.length(); i++) {
            JSONObject o = list.optJSONObject(i);
            if (o == null) continue;
            String id = o.optString("id", "").trim();
            if (!id.isEmpty()) {
                out.add(id);
            } else if (pointFallback) {
                String fb = pointFallbackKey(o.optString("lane", ""), o.optString("date", ""), o.optString("label", ""));
                if (!fb.isEmpty()) out.add(fb);
            }
        }
        return out;
    }

    static String pointFallbackKey(String lane, String date, String label) {
        String a = lane == null ? "" : lane.trim();
        String b = date == null ? "" : date.trim();
        String c = label == null ? "" : label.trim();
        return (a.isEmpty() && b.isEmpty() && c.isEmpty()) ? "" : (a + "|" + b + "|" + c);
    }

    private static Set<String> diffSet(Set<String> to, Set<String> from) {
        Set<String> out = new LinkedHashSet<>();
        for (String id : to) if (!from.contains(id)) out.add(id);
        return out;
    }

    /** POST /api/project/schedules body accepting a roadmap suggestion. */
    public static JSONObject acceptBody(String run, String unit) {
        JSONObject body = new JSONObject();
        try {
            body.put("action", "accept_roadmap");
            body.put("run", run == null ? "" : run.trim());
            if (unit != null && !unit.trim().isEmpty()) body.put("unit", unit.trim());
        } catch (Exception ignored) {}
        return body;
    }

    /** Minimal roadmap reply for RoadmapModel.parseReply when showing the proposed document. */
    public static JSONObject documentReply(JSONObject roadmapDoc) {
        JSONObject reply = new JSONObject();
        try {
            reply.put("roadmap", roadmapDoc);
            reply.put("own", true);
            reply.put("revision", 0);
        } catch (Exception ignored) {}
        return reply;
    }

    private static boolean blank(Object value) {
        if (value == null || value == JSONObject.NULL) return true;
        return String.valueOf(value).trim().isEmpty();
    }
}
