/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashSet;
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

    /** Counts and id-based additions/removals between current and proposed roadmaps. */
    public static JSONObject summary(JSONObject preview) {
        JSONObject current = document(preview, false);
        JSONObject proposed = document(preview, true);
        JSONArray curLanes = array(current, "lanes");
        JSONArray propLanes = array(proposed, "lanes");
        JSONArray curPoints = array(current, "points");
        JSONArray propPoints = array(proposed, "points");
        Set<String> curLaneIds = ids(curLanes);
        Set<String> propLaneIds = ids(propLanes);
        Set<String> curPointIds = ids(curPoints);
        Set<String> propPointIds = ids(propPoints);
        JSONObject out = new JSONObject();
        try {
            out.put("currentLanes", curLanes.length());
            out.put("currentPoints", curPoints.length());
            out.put("proposedLanes", propLanes.length());
            out.put("proposedPoints", propPoints.length());
            out.put("addedLanes", added(propLaneIds, curLaneIds));
            out.put("removedLanes", added(curLaneIds, propLaneIds));
            out.put("addedPoints", added(propPointIds, curPointIds));
            out.put("removedPoints", added(curPointIds, propPointIds));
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

    private static Set<String> ids(JSONArray list) {
        Set<String> out = new HashSet<>();
        for (int i = 0; list != null && i < list.length(); i++) {
            JSONObject o = list.optJSONObject(i);
            if (o == null) continue;
            String id = o.optString("id", "");
            if (!id.isEmpty()) out.add(id);
        }
        return out;
    }

    private static int added(Set<String> to, Set<String> from) {
        int n = 0;
        for (String id : to) if (!from.contains(id)) n++;
        return n;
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
