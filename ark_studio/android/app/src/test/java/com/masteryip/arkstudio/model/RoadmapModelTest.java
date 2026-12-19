/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

public class RoadmapModelTest {

    @Test
    public void parseNullRoadmapResponse() throws Exception {
        JSONObject raw = new JSONObject()
                .put("ok", true)
                .put("revision", 0)
                .put("roadmap", JSONObject.NULL)
                .put("limits", new JSONObject().put("lanes", 7).put("points", 40));

        assertEquals(0L, RoadmapModel.parseRevision(raw));
        assertNull(RoadmapModel.parseResponse(raw));
    }

    @Test
    public void parseReplyReadsOwnershipAndDerivedProjectRevision() throws Exception {
        JSONObject raw = sampleRoadmapResponse()
                .put("own", false)
                .put("revision", 0)
                .put("project_revision", 7)
                .put("scope", "topic:T-0001");

        RoadmapModel.Reply reply = RoadmapModel.parseReply(raw);
        assertNotNull(reply);
        assertFalse(reply.own);
        assertEquals(0L, reply.revision);
        assertEquals(7L, reply.projectRevision);
        assertEquals("0:7", reply.cacheKey());
        assertNotNull(reply.document);
        assertEquals("训练一个控制人形机器人的模型", reply.document.goal);

        RoadmapModel.Reply project = RoadmapModel.parseReply(sampleRoadmapResponse());
        assertNotNull(project);
        assertTrue(project.own);
        assertEquals(4L, project.revision);
        assertEquals(0L, project.projectRevision);
        assertEquals("4:0", project.cacheKey());
        assertTrue(project.document.hasOwner);
    }

    @Test
    public void parseReplyKeepsEmptyScopedRoadmapDistinct() throws Exception {
        JSONObject raw = new JSONObject()
                .put("ok", true)
                .put("scope", "line:branch:alpha")
                .put("revision", 0)
                .put("own", false)
                .put("roadmap", JSONObject.NULL);

        RoadmapModel.Reply reply = RoadmapModel.parseReply(raw);
        assertNotNull(reply);
        assertFalse(reply.own);
        assertNull(reply.document);

        JSONObject legacy = sampleRoadmapResponse();
        legacy.remove("own");
        RoadmapModel.Reply fallback = RoadmapModel.parseReply(legacy);
        assertNotNull(fallback);
        assertTrue(fallback.own);
    }

    @Test
    public void dateBandsMergeSparsestNeighboursToCap() {
        List<String> dates = new ArrayList<>();
        for (int i = 1; i <= 12; i++) {
            String d = String.format("2026-12-%02d", i);
            dates.add(d);
            if (i == 3 || i == 9) {
                dates.add(d);
                dates.add(d);
            }
        }
        List<RoadmapModel.DateBand> bands = RoadmapModel.dateBands(dates, RoadmapModel.MAX_BANDS);
        assertEquals(RoadmapModel.MAX_BANDS, bands.size());
        assertEquals("2026-12-01", bands.get(0).from);
        assertEquals("2026-12-12", bands.get(bands.size() - 1).to);
        int total = 0;
        for (RoadmapModel.DateBand b : bands) total += b.count;
        assertEquals(dates.size(), total);
    }

    @Test
    public void portraitLayoutOrdersTopToBottomRespectingSameDayDependencies() throws Exception {
        JSONObject raw = sampleRoadmapResponse();
        RoadmapModel.RoadmapDocument doc = RoadmapModel.parseResponse(raw);
        assertNotNull(doc);
        assertEquals(4L, doc.revision);
        assertTrue(doc.hasOwner);
        assertTrue(doc.hasUnlinked);

        RoadmapModel.PortraitLayout layout = RoadmapModel.layoutPortrait(doc, "");
        assertFalse(layout.singleLaneMode);
        assertEquals(2, layout.visibleLanes.size());
        assertEquals(2, layout.trackCount);
        assertEquals(5, layout.points.size());

        // Same-day causal order: p2b depends on p2a even though p2b appeared first in JSON.
        int idx2a = layout.byId.get("p2a").rowIndex;
        int idx2b = layout.byId.get("p2b").rowIndex;
        assertTrue("Parent p2a must appear above child p2b", idx2a < idx2b);

        // Overall date order runs strictly top-to-bottom.
        for (int i = 1; i < layout.points.size(); i++) {
            String prevDate = layout.points.get(i - 1).point.date;
            String curDate = layout.points.get(i).point.date;
            assertTrue(prevDate.compareTo(curDate) <= 0);
        }

        // Unlinked/inferred edges are sorted before confirmed/linked edges for rendering priority.
        assertFalse(layout.edges.isEmpty());
        boolean sawLinked = false;
        for (RoadmapModel.PlacedEdge edge : layout.edges) {
            if (edge.linked) sawLinked = true;
            else assertFalse("Unlinked edges must precede linked edges", sawLinked);
        }

        // Each lane gets a tail arrow from its last main-line (branch == 0) point.
        assertEquals(2, layout.tails.size());
        assertEquals("p3", layout.tails.get(0).point.id);
        assertEquals("q1", layout.tails.get(1).point.id);

        // Inferred-from labels match unlinked predecessors.
        List<String> inferred = RoadmapModel.inferredFromLabels(doc.pointById.get("q1"), doc);
        assertEquals(Arrays.asList("改用 DAgger 扩增动作数据"), inferred);
    }

    @Test
    public void singleLaneFilterUsesBranchTracksAndPreservesUnits() throws Exception {
        RoadmapModel.RoadmapDocument doc = RoadmapModel.parseResponse(sampleRoadmapResponse());
        assertNotNull(doc);

        RoadmapModel.PortraitLayout single = RoadmapModel.layoutPortrait(doc, "text");
        assertTrue(single.singleLaneMode);
        assertEquals(1, single.visibleLanes.size());
        assertEquals(2, single.trackCount); // branch 0 + branch 1
        assertEquals(4, single.points.size());
        assertEquals(0, single.byId.get("p1").trackIndex);
        assertEquals(1, single.byId.get("p2b").trackIndex);
        assertEquals(0, single.byId.get("p2b").branchOffset);

        RoadmapModel.Point p2a = doc.pointById.get("p2a");
        assertNotNull(p2a);
        assertEquals(2, p2a.units.size());
        assertTrue(p2a.units.get(0).found);
        assertEquals("D-0168", p2a.units.get(0).uid);
        assertFalse(p2a.units.get(1).found);
        assertEquals("X-0999", p2a.units.get(1).uid);
    }

    @Test
    public void shortDateFormatsIsoDatesCleanly() {
        assertEquals("12-03", RoadmapModel.shortDate("2026-12-03"));
        assertEquals("12-03", RoadmapModel.shortDate("2026-12-03T10:00:00Z"));
        assertEquals("", RoadmapModel.shortDate(null));
    }

    private static JSONObject sampleRoadmapResponse() throws Exception {
        JSONArray lanes = new JSONArray()
                .put(new JSONObject()
                        .put("id", "text")
                        .put("name", "文字控制")
                        .put("question", "怎样让模型听懂更多文字指令？")
                        .put("now", "400k 步训练已完成")
                        .put("next", "与上一版对比"))
                .put(new JSONObject()
                        .put("id", "speed")
                        .put("name", "推理提速")
                        .put("question", "怎样压到 20ms 以内？")
                        .put("now", "工作站已达标")
                        .put("next", "机载电脑实测"));

        // Deliberately place p2b before p2a on the same date to verify topological sort.
        JSONArray points = new JSONArray()
                .put(new JSONObject()
                        .put("id", "p1")
                        .put("lane", "text")
                        .put("branch", 0)
                        .put("date", "2026-11-25")
                        .put("kind", "start")
                        .put("label", "开始扩大文字控制训练规模")
                        .put("note", "排查模型与数据瓶颈")
                        .put("owner", false)
                        .put("sources", new JSONArray().put("Q-0014"))
                        .put("units", new JSONArray()
                                .put(new JSONObject().put("uid", "Q-0014").put("title", "文字控制主问题").put("found", true)))
                        .put("from", new JSONArray())
                        .put("linked", new JSONArray()))
                .put(new JSONObject()
                        .put("id", "p2b")
                        .put("lane", "text")
                        .put("branch", 1)
                        .put("date", "2026-12-03")
                        .put("kind", "fail")
                        .put("label", "仅改网络宽度无效")
                        .put("note", "通过率停在一半")
                        .put("owner", false)
                        .put("sources", new JSONArray().put("C-0075"))
                        .put("units", new JSONArray()
                                .put(new JSONObject().put("uid", "C-0075").put("title", "网络宽度消融").put("found", true)))
                        .put("from", new JSONArray().put("p2a"))
                        .put("linked", new JSONArray().put("p2a")))
                .put(new JSONObject()
                        .put("id", "p2a")
                        .put("lane", "text")
                        .put("branch", 0)
                        .put("date", "2026-12-03")
                        .put("kind", "turn")
                        .put("label", "改用 DAgger 扩增动作数据")
                        .put("note", "负责人决定改用 DAgger 并将数据扩至 4 千段")
                        .put("owner", true)
                        .put("sources", new JSONArray().put("D-0168").put("X-0999"))
                        .put("units", new JSONArray()
                                .put(new JSONObject().put("uid", "D-0168").put("title", "DAgger 决策").put("found", true))
                                .put(new JSONObject().put("uid", "X-0999").put("title", "").put("found", false)))
                        .put("from", new JSONArray().put("p1"))
                        .put("linked", new JSONArray().put("p1")))
                .put(new JSONObject()
                        .put("id", "p3")
                        .put("lane", "text")
                        .put("branch", 0)
                        .put("date", "2026-12-10")
                        .put("kind", "ok")
                        .put("label", "4 千段数据训练通过 108/310")
                        .put("note", "成为对照基准")
                        .put("owner", false)
                        .put("sources", new JSONArray().put("X-0164"))
                        .put("units", new JSONArray()
                                .put(new JSONObject().put("uid", "X-0164").put("title", "基准评测").put("found", true)))
                        .put("from", new JSONArray().put("p2a"))
                        .put("linked", new JSONArray().put("p2a")))
                .put(new JSONObject()
                        .put("id", "q1")
                        .put("lane", "speed")
                        .put("branch", 0)
                        .put("date", "2026-12-12")
                        .put("kind", "ok")
                        .put("label", "TensorRT 半精度推理降至 14ms")
                        .put("note", "工作站实测达标")
                        .put("owner", false)
                        .put("sources", new JSONArray().put("X-0201"))
                        .put("units", new JSONArray()
                                .put(new JSONObject().put("uid", "X-0201").put("title", "推理延迟测试").put("found", true)))
                        .put("from", new JSONArray().put("p2a"))
                        .put("linked", new JSONArray()));

        return new JSONObject()
                .put("ok", true)
                .put("revision", 4)
                .put("updated_by", "agent:MasterYip")
                .put("updated_at", "2026-12-17T10:00:00Z")
                .put("limits", new JSONObject().put("lanes", 7).put("points", 40))
                .put("roadmap", new JSONObject()
                        .put("goal", "训练一个控制人形机器人的模型")
                        .put("lanes", lanes)
                        .put("points", points));
    }
}
