/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.List;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

public class RoadmapProposalTest {
    @Test
    public void readsProposalRunFromAllCardShapes() throws Exception {
        JSONObject direct = new JSONObject().put("roadmap_proposal", new JSONObject().put("run", "sr_1"));
        JSONObject meta = new JSONObject().put("meta", new JSONObject().put("roadmap_proposal", new JSONObject().put("run", "sr_2")));
        JSONObject unit = new JSONObject().put("unit", new JSONObject().put("meta", new JSONObject().put("roadmap_proposal", new JSONObject().put("run", "sr_3"))));
        JSONObject raw = new JSONObject().put("rawItem", new JSONObject().put("roadmap_proposal", new JSONObject().put("run", "sr_4")));
        assertEquals("sr_1", RoadmapProposal.runOf(direct));
        assertEquals("sr_2", RoadmapProposal.runOf(meta));
        assertEquals("sr_3", RoadmapProposal.runOf(unit));
        assertEquals("sr_4", RoadmapProposal.runOf(raw));
        assertEquals("", RoadmapProposal.runOf(new JSONObject().put("title", "normal")));
        assertEquals("", RoadmapProposal.runOf(null));
        assertTrue(RoadmapProposal.isCard(direct));
        assertTrue(RoadmapProposal.isCard(meta));
        assertTrue(RoadmapProposal.isCard(unit));
        assertTrue(RoadmapProposal.isCard(raw));
        assertFalse(RoadmapProposal.isCard(new JSONObject().put("title", "normal")));
        assertFalse(RoadmapProposal.isCard(null));
    }

    @Test
    public void filtersPendingRunsAndStates() throws Exception {
        JSONArray runs = new JSONArray()
                .put(new JSONObject().put("id", "sr_a").put("mode", "suggest").put("status", "ok")
                        .put("can_apply_roadmap", true).put("applied_at", JSONObject.NULL).put("review", "F-1"))
                .put(new JSONObject().put("id", "sr_b").put("mode", "apply").put("status", "ok")
                        .put("can_apply_roadmap", true).put("review", "F-2"))
                .put(new JSONObject().put("id", "sr_c").put("mode", "suggest").put("status", "ok")
                        .put("can_apply_roadmap", true).put("applied_at", "2026-12-19T00:00:00Z").put("review", "F-3"))
                .put(new JSONObject().put("id", "sr_d").put("mode", "suggest").put("status", "failed")
                        .put("can_apply_roadmap", true).put("review", "F-4"));
        List<JSONObject> pending = RoadmapProposal.pendingRuns(new JSONObject().put("runs", runs));
        assertEquals(1, pending.size());
        assertEquals("sr_a", pending.get(0).optString("id"));

        JSONObject preview = preview("sr_a", null, false, "review", 3, 4);
        assertEquals(RoadmapProposal.STATE_PENDING, RoadmapProposal.state(preview));
        assertTrue(RoadmapProposal.isPending(preview));
        assertTrue(RoadmapProposal.canAccept(preview));
        preview.put("stale", true);
        assertEquals(RoadmapProposal.STATE_STALE, RoadmapProposal.state(preview));
        assertTrue(RoadmapProposal.canAccept(preview));
        preview.put("review_status", "done");
        assertEquals(RoadmapProposal.STATE_RETIRED, RoadmapProposal.state(preview));
        assertFalse(RoadmapProposal.canAccept(preview));
        JSONObject applied = preview("sr_a", "2026-12-19T00:00:00Z", false, "review", 3, 4);
        assertEquals(RoadmapProposal.STATE_APPLIED, RoadmapProposal.state(applied));
        assertFalse(RoadmapProposal.isPending(applied));
    }

    @Test
    public void selectsPreferredThenProjectThenFirstPending() throws Exception {
        JSONObject scoped = preview("sr_s", null, false, "review", 3, 4);
        scoped.put("scope", "line:branch:x");
        JSONObject project = preview("sr_p", null, false, "review", 3, 4);
        project.put("scope", "");
        List<JSONObject> list = Arrays.asList(scoped, project);
        assertEquals("sr_s", RoadmapProposal.selectPreview(list, "sr_s").optString("run"));
        assertEquals("sr_p", RoadmapProposal.selectPreview(list, "").optString("run"));
        assertEquals("sr_p", RoadmapProposal.selectPreview(list, "sr_missing").optString("run"));
        assertNull(RoadmapProposal.selectPreview(Arrays.asList(), "sr_s"));
    }

    @Test
    public void comparesCurrentAndProposedRoadmap() throws Exception {
        JSONObject preview = preview("sr_a", null, false, "review", 2, 3);
        JSONObject proposed = preview.getJSONObject("proposed").getJSONObject("roadmap");
        proposed.put("goal", "new goal");
        proposed.getJSONArray("lanes").put(new JSONObject().put("id", "speed2"));
        proposed.getJSONArray("points").put(new JSONObject().put("id", "P3"));
        JSONObject summary = RoadmapProposal.summary(preview);
        assertEquals(1, summary.getInt("currentLanes"));
        assertEquals(2, summary.getInt("proposedLanes"));
        assertEquals(1, summary.getInt("addedLanes"));
        assertEquals(0, summary.getInt("removedLanes"));
        assertEquals(1, summary.getInt("addedPoints"));
        assertTrue(summary.getBoolean("goalChanged"));
        assertTrue(summary.getBoolean("changed"));
        assertNotNull(RoadmapProposal.document(preview, true));
        assertNotNull(RoadmapProposal.document(preview, false));
    }

    @Test
    public void buildsAcceptBodyAndDocumentReply() throws Exception {
        JSONObject body = RoadmapProposal.acceptBody(" sr_9 ", " F-0009 ");
        assertEquals("accept_roadmap", body.getString("action"));
        assertEquals("sr_9", body.getString("run"));
        assertEquals("F-0009", body.getString("unit"));
        assertEquals("accept_roadmap", RoadmapProposal.acceptBody("sr_9", "").getString("action"));
        JSONObject reply = RoadmapProposal.documentReply(new JSONObject().put("goal", "g"));
        assertTrue(reply.getBoolean("own"));
        assertEquals("g", reply.getJSONObject("roadmap").getString("goal"));
    }

    @Test
    public void computesDiffAndViewHighlightsWithFallbackKeys() throws Exception {
        JSONObject cur = new JSONObject()
                .put("goal", "old")
                .put("lanes", new JSONArray()
                        .put(new JSONObject().put("id", "core"))
                        .put(new JSONObject().put("id", "legacy")))
                .put("points", new JSONArray()
                        .put(new JSONObject().put("id", "P1").put("lane", "core").put("date", "2026-12-01").put("label", "Keep"))
                        .put(new JSONObject().put("id", "P2").put("lane", "legacy").put("date", "2026-12-05").put("label", "Drop"))
                        .put(new JSONObject().put("lane", "core").put("date", "2026-12-07").put("label", "NoIdRemoved")));
        JSONObject prop = new JSONObject()
                .put("goal", "new")
                .put("lanes", new JSONArray()
                        .put(new JSONObject().put("id", "core"))
                        .put(new JSONObject().put("id", "next")))
                .put("points", new JSONArray()
                        .put(new JSONObject().put("id", "P1").put("lane", "core").put("date", "2026-12-01").put("label", "Keep"))
                        .put(new JSONObject().put("id", "P3").put("lane", "next").put("date", "2026-12-10").put("label", "Add"))
                        .put(new JSONObject().put("lane", "next").put("date", "2026-12-12").put("label", "NoIdAdded")));
        JSONObject pv = new JSONObject()
                .put("run", "sr_diff")
                .put("review_status", "review")
                .put("applied_at", JSONObject.NULL)
                .put("current", new JSONObject().put("roadmap", cur))
                .put("proposed", new JSONObject().put("roadmap", prop));

        RoadmapProposal.Diff d = RoadmapProposal.diff(pv);
        assertTrue(d.hasChanges);
        assertTrue(d.addedLaneIds.contains("next"));
        assertTrue(d.removedLaneIds.contains("legacy"));
        assertTrue(d.addedPointIds.contains("P3"));
        assertTrue(d.addedPointIds.contains("next|2026-12-12|NoIdAdded"));
        assertTrue(d.removedPointIds.contains("P2"));
        assertTrue(d.removedPointIds.contains("core|2026-12-07|NoIdRemoved"));

        RoadmapModel.RoadmapDocument propDoc = RoadmapModel.parseReply(RoadmapProposal.documentReply(prop)).document;
        RoadmapModel.RoadmapDocument curDoc = RoadmapModel.parseReply(RoadmapProposal.documentReply(cur)).document;

        RoadmapProposal.Highlight propHl = RoadmapProposal.highlightForView(pv, true);
        assertNotNull(propHl);
        assertTrue(propHl.hasAdded());
        assertFalse(propHl.hasRemoved());
        assertEquals(RoadmapProposal.Highlight.ADDED, propHl.laneDiff("next"));
        assertEquals(RoadmapProposal.Highlight.NONE, propHl.laneDiff("core"));
        assertEquals(RoadmapProposal.Highlight.ADDED, propHl.pointDiff(propDoc.pointById.get("P3")));
        assertEquals(RoadmapProposal.Highlight.NONE, propHl.pointDiff(propDoc.pointById.get("P1")));

        RoadmapProposal.Highlight curHl = RoadmapProposal.highlightForView(pv, false);
        assertNotNull(curHl);
        assertFalse(curHl.hasAdded());
        assertTrue(curHl.hasRemoved());
        assertEquals(RoadmapProposal.Highlight.REMOVED, curHl.laneDiff("legacy"));
        assertEquals(RoadmapProposal.Highlight.REMOVED, curHl.pointDiff(curDoc.pointById.get("P2")));
        assertEquals(RoadmapProposal.Highlight.NONE, curHl.pointDiff(curDoc.pointById.get("P1")));

        // Applied or retired proposals must not display or highlight
        assertTrue(RoadmapProposal.shouldDisplay(pv));
        pv.put("applied_at", "2026-12-24T04:00:00Z");
        assertFalse(RoadmapProposal.shouldDisplay(pv));
        assertNull(RoadmapProposal.highlightForView(pv, true));
        assertNull(RoadmapProposal.highlightForView(pv, false));
    }

    private static JSONObject preview(String run, String appliedAt, boolean stale, String reviewStatus,
                                      int curPoints, int propPoints) throws Exception {
        JSONObject cur = new JSONObject()
                .put("goal", "old goal")
                .put("lanes", new JSONArray().put(new JSONObject().put("id", "text")))
                .put("points", points("P", curPoints));
        JSONObject prop = new JSONObject()
                .put("goal", "old goal")
                .put("lanes", new JSONArray().put(new JSONObject().put("id", "text")))
                .put("points", points("P", propPoints));
        JSONObject pv = new JSONObject()
                .put("run", run)
                .put("scope", "")
                .put("stale", stale)
                .put("review_status", reviewStatus)
                .put("review_unit", "F-9")
                .put("base_revision", 2)
                .put("current_revision", 3)
                .put("current", new JSONObject().put("roadmap", cur))
                .put("proposed", new JSONObject().put("roadmap", prop));
        pv.put("applied_at", appliedAt == null ? JSONObject.NULL : appliedAt);
        return pv;
    }

    private static JSONArray points(String prefix, int count) throws Exception {
        JSONArray arr = new JSONArray();
        for (int i = 1; i <= count; i++) arr.put(new JSONObject().put("id", prefix + i));
        return arr;
    }
}
