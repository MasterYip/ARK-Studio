/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertSame;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

public class TopicLocalGraphTest {
    private static JSONObject node(Object id, String uid) throws Exception {
        return new JSONObject().put("id", id).put("uid", uid).put("title", uid);
    }

    private static JSONObject edge(Object source, Object target, String relation) throws Exception {
        return new JSONObject().put("source", source).put("target", target).put("relation", relation);
    }

    /** TP-1 <- T-2 <- F-3 <- F-4 (part_of chain), T-5 unrelated, T-6 a manual member. */
    private static JSONObject snapshot() throws Exception {
        return new JSONObject()
                .put("nodes", new JSONArray().put(node(1, "TP-1")).put(node(2, "T-2")).put(node(3, "F-3"))
                        .put(node(4, "F-4")).put(node(5, "T-5")).put(node(6, "T-6")))
                .put("edges", new JSONArray()
                        .put(edge(2, 1, "part_of"))
                        .put(edge(3, 2, "part_of"))
                        .put(edge(4, 3, "part_of"))
                        .put(edge(5, 2, "supports"))
                        .put(edge(3, 6, "derived_from"))
                        .put(edge(6, 2, "supports"))
                        .put(edge(2, 4, "part_of"))
                        .put(edge(1, 4, "part_of")));
    }

    private static JSONObject members() throws Exception {
        return new JSONObject()
                .put("topic", new JSONObject().put("uid", "TP-1"))
                .put("members", new JSONArray()
                        .put(node(6, "T-6").put("member", new JSONObject().put("step", 1)))
                        .put(node(2, "T-2").put("title", "member record")))
                .put("edges", new JSONArray().put(edge(6, 2, "supports").put("hidden", true)));
    }

    private static List<String> uids(JSONArray rows) {
        List<String> out = new ArrayList<>();
        for (int i = 0; i < rows.length(); i++) out.add(rows.optJSONObject(i).optString("uid"));
        return out;
    }

    private static List<String> edgeKeys(JSONArray rows) {
        List<String> out = new ArrayList<>();
        for (int i = 0; i < rows.length(); i++) {
            JSONObject e = rows.optJSONObject(i);
            out.add(e.optString("source") + ">" + e.optString("target") + ":" + e.optString("relation"));
        }
        return out;
    }

    @Test
    public void membersPlusEveryPartOfDescendantWithoutTheTopicOrUnrelatedUnits() throws Exception {
        JSONObject out = TopicLocalGraph.build("TP-1", members(), snapshot());
        assertEquals(Arrays.asList("T-6", "T-2", "F-3", "F-4"), uids(out.getJSONArray("members")));
        assertEquals("member record", out.getJSONArray("members").getJSONObject(1).getString("title"));
        assertEquals(1, out.getJSONArray("members").getJSONObject(0).getJSONObject("member").getInt("step"));
        assertEquals("TP-1", out.getJSONObject("topic").getString("uid"));
    }

    @Test
    public void edgesAreOnlyThoseBetweenKeptUnitsAndAppearOnce() throws Exception {
        JSONObject out = TopicLocalGraph.build("TP-1", members(), snapshot());
        JSONArray edges = out.getJSONArray("edges");
        assertEquals(Arrays.asList("6>2:supports", "3>2:part_of", "4>3:part_of", "3>6:derived_from", "2>4:part_of"),
                edgeKeys(edges));
        assertTrue("member edge keeps its hidden flag", edges.getJSONObject(0).getBoolean("hidden"));
    }

    @Test
    public void partOfCyclesTerminateAndVisitEachUnitOnce() throws Exception {
        JSONArray cyclic = new JSONArray()
                .put(edge(2, 1, "part_of")).put(edge(3, 2, "part_of")).put(edge(2, 3, "part_of"))
                .put(edge(1, 3, "part_of")).put(edge(3, 3, "part_of"));
        assertEquals(Arrays.asList("2", "3"), TopicLocalGraph.descendants("1", cyclic));
    }

    @Test
    public void topicWithOnlyPartOfLinksIsNotEmpty() throws Exception {
        JSONObject empty = new JSONObject().put("members", new JSONArray()).put("edges", new JSONArray());
        JSONObject out = TopicLocalGraph.build("tp-1", empty, snapshot());
        assertEquals(Arrays.asList("T-2", "F-3", "F-4"), uids(out.getJSONArray("members")));
        assertEquals(Arrays.asList("3>2:part_of", "4>3:part_of", "2>4:part_of"), edgeKeys(out.getJSONArray("edges")));
    }

    @Test
    public void idsMatchWhetherReadAsIntegersOrDecimals() throws Exception {
        JSONObject snap = new JSONObject()
                .put("nodes", new JSONArray().put(node(1L, "TP-1")).put(node(2.0, "T-2")))
                .put("edges", new JSONArray().put(edge(2, 1.0, "part_of")));
        JSONObject out = TopicLocalGraph.build("TP-1", new JSONObject(), snap);
        assertEquals(Arrays.asList("T-2"), uids(out.getJSONArray("members")));
    }

    @Test
    public void withoutSnapshotOrTopicTheMembersPayloadIsReturnedAsIs() throws Exception {
        JSONObject m = members();
        assertSame(m, TopicLocalGraph.build("TP-1", m, null));
        assertSame(m, TopicLocalGraph.build("TP-1", m, new JSONObject()));
        assertSame(m, TopicLocalGraph.build("TP-9", m, snapshot()));
        assertSame(m, TopicLocalGraph.build("", m, snapshot()));
    }

    @Test
    public void nodesKeyedPayloadIsAcceptedAndReturnedAsMembers() throws Exception {
        JSONObject m = new JSONObject().put("nodes", new JSONArray().put(node(6, "T-6")));
        JSONObject out = TopicLocalGraph.build("TP-1", m, snapshot());
        assertTrue(!out.has("nodes"));
        assertEquals(Arrays.asList("T-6", "T-2", "F-3", "F-4"), uids(out.getJSONArray("members")));
    }
}