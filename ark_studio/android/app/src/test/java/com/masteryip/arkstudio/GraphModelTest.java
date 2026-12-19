/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class GraphModelTest {
    private JSONObject unit(int id, String uid, String type, String date) throws Exception {
        return new JSONObject()
                .put("id", id)
                .put("uid", uid)
                .put("type", type)
                .put("title", "Field " + uid)
                .put("status", "open")
                .put("tags", new JSONArray().put("track:survey"))
                .put("created_at", date);
    }

    private JSONObject edge(int from, int to, String kind) throws Exception {
        return new JSONObject().put("source", from).put("target", to).put("relation", kind);
    }

    private GraphModel fixture() throws Exception {
        JSONArray nodes =
                new JSONArray()
                        .put(unit(10, "TP-1", "topic", "2026-04-02"))
                        .put(
                                unit(13, "T-1", "task", "2026-04-04")
                                        .put("start_at", "2026-05-05")
                                        .put("end_at", "2026-05-07"))
                        .put(unit(25, "Q-1", "question", "2026-05-01"))
                        .put(unit(88, "T-2", "task", "2026-05-01"));
        JSONArray edges =
                new JSONArray()
                        .put(edge(13, 10, "part_of"))
                        .put(edge(25, 13, "derived_from"))
                        .put(edge(88, 13, "depends_on").put("hidden", true))
                        .put(edge(9, 8, "part_of"));
        return new GraphModel(new JSONObject().put("members", nodes).put("edges", edges), "track");
    }

    private GraphModel.Scene layout(GraphModel g, GraphModel.Mode mode) {
        return g.layout(mode, "", "", "", "", "", GraphModel.Direction.ALL);
    }

    @Test
    public void readsTopicMembersAndDropsHiddenAndDanglingLinks() throws Exception {
        GraphModel g = fixture();
        assertEquals(4, g.nodes.size());
        assertEquals(2, g.edges.size());
        assertEquals("survey", g.nodes.get("T-1").line);
        assertEquals("TP-1", g.edges.get(0).target.uid);
    }

    @Test
    public void fourLayoutsProduceDifferentFiniteGeometryAndCalendarUsesScheduledDate()
            throws Exception {
        GraphModel g = fixture();
        GraphModel.Scene mind = layout(g, GraphModel.Mode.MIND),
                node = layout(g, GraphModel.Mode.NODE);
        assertTrue(mind.byUid.get("TP-1").x < mind.byUid.get("T-1").x);
        assertTrue(node.byUid.get("TP-1").x > node.byUid.get("T-1").x);
        GraphModel.Scene time = layout(g, GraphModel.Mode.TIME_NODE),
                force = layout(g, GraphModel.Mode.FORCE);
        assertTrue(time.byUid.get("Q-1").x < time.byUid.get("T-1").x);
        assertEquals(time.byUid.get("Q-1").x, time.byUid.get("T-2").x, 0);
        assertNotEquals(time.byUid.get("Q-1").y, time.byUid.get("T-2").y, 0);
        for (GraphModel.Box b : force.boxes) {
            assertTrue(Float.isFinite(b.x));
            assertTrue(Float.isFinite(b.y));
        }
        assertNotEquals(force.byUid.get("Q-1").x, force.byUid.get("T-2").x, 0);
    }

    @Test
    public void filtersDirectionAndRelationsAndHandlesEmptyGraph() throws Exception {
        GraphModel g = fixture();
        GraphModel.Scene out =
                g.layout(
                        GraphModel.Mode.NODE, "", "", "", "", "T-1", GraphModel.Direction.OUTGOING);
        assertTrue(out.byUid.containsKey("TP-1"));
        assertFalse(out.byUid.containsKey("Q-1"));
        GraphModel.Scene in =
                g.layout(
                        GraphModel.Mode.NODE,
                        "",
                        "",
                        "",
                        "derived_from",
                        "T-1",
                        GraphModel.Direction.INCOMING);
        assertTrue(in.byUid.containsKey("Q-1"));
        assertFalse(in.byUid.containsKey("TP-1"));
        assertEquals(1, in.links.size());
        assertEquals(
                2,
                g.layout(
                                GraphModel.Mode.NODE,
                                "track:survey",
                                "task",
                                "open",
                                "",
                                "",
                                GraphModel.Direction.ALL)
                        .boxes
                        .size());
        assertEquals(
                0,
                g.layout(GraphModel.Mode.FORCE, "nomatch", "", "", "", "", GraphModel.Direction.ALL)
                        .boxes
                        .size());
    }

    @Test
    public void ganttOnlyIncludesScheduledUnitsAndDoesNotUseActivityDates() throws Exception {
        GraphModel.Scene s = layout(fixture(), GraphModel.Mode.GANTT);
        assertEquals(1, s.boxes.size());
        assertTrue(s.byUid.get("T-1").w > 100);
        assertTrue(s.links.isEmpty());
    }

    @Test
    public void cyclesDoNotHideOrRepeatNodes() throws Exception {
        GraphModel g =
                new GraphModel(
                        new JSONObject()
                                .put(
                                        "nodes",
                                        new JSONArray()
                                                .put(unit(1, "A", "task", ""))
                                                .put(unit(2, "B", "task", ""))
                                                .put(unit(3, "C", "task", "")))
                                .put(
                                        "edges",
                                        new JSONArray()
                                                .put(edge(1, 2, "part_of"))
                                                .put(edge(2, 1, "part_of"))
                                                .put(edge(1, 3, "part_of"))),
                        "branch");
        for (GraphModel.Mode m :
                new GraphModel.Mode[] {GraphModel.Mode.MIND, GraphModel.Mode.NODE}) {
            GraphModel.Scene s = layout(g, m);
            assertEquals(3, s.boxes.size());
            assertTrue(s.right > s.left);
        }
    }

    @Test
    public void filtersMixedCjkAsciiMultiTermQuery() throws Exception {
        JSONArray nodes =
                new JSONArray()
                        .put(unit(1, "T-522", "task", "2026-12-09").put("title", "含最新 APK vc83 构建"))
                        .put(unit(2, "T-523", "task", "2026-12-09").put("title", "最新文档整理"));
        GraphModel g = new GraphModel(new JSONObject().put("nodes", nodes).put("edges", new JSONArray()), "branch");
        GraphModel.Scene s = g.layout(GraphModel.Mode.NODE, "最新apk", "", "", "", "", GraphModel.Direction.ALL);
        assertEquals(1, s.boxes.size());
        assertTrue(s.byUid.containsKey("T-522"));
    }

    @Test
    public void mapsRoadmapWebLayoutToNativeMode() {
        assertEquals(GraphModel.Mode.ROADMAP, GraphModel.fromWebLayout("roadmap"));
        assertEquals(null, GraphModel.webLayout(GraphModel.Mode.ROADMAP));
    }
}
