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
    public void portraitLayoutPlacesNewestAtTopAndKeepsSameDayChildAboveParent() throws Exception {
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

        // Same-day causal order now flows upward: p2b depends on p2a and appears above it.
        int idx2a = layout.byId.get("p2a").rowIndex;
        int idx2b = layout.byId.get("p2b").rowIndex;
        assertTrue("Child p2b must appear above parent p2a", idx2b < idx2a);

        // Overall date order runs newest-to-oldest from the top.
        for (int i = 1; i < layout.points.size(); i++) {
            String prevDate = layout.points.get(i - 1).point.date;
            String curDate = layout.points.get(i).point.date;
            assertTrue(prevDate.compareTo(curDate) >= 0);
        }
        assertEquals("q1", layout.points.get(0).point.id);
        assertEquals("p1", layout.points.get(layout.points.size() - 1).point.id);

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
    public void portraitLayoutNormalizesTimestampBandsAndKeepsPointsInTheirDateRange() throws Exception {
        JSONObject raw = new JSONObject()
                .put("ok", true)
                .put("revision", 1)
                .put("roadmap", new JSONObject()
                        .put("lanes", new JSONArray().put(new JSONObject().put("id", "lane").put("name", "Lane")))
                        .put("points", new JSONArray()
                                .put(pt("old", "lane", "2026-12-01T09:00:00Z", "start", new String[]{}))
                                .put(pt("new", "lane", "2026-12-03T18:30:00Z", "ok", new String[]{"old"}))));

        RoadmapModel.PortraitLayout layout = RoadmapModel.layoutPortrait(
                RoadmapModel.parseResponse(raw), "");
        assertEquals("2026-12-03", layout.bands.get(0).from);
        assertEquals("2026-12-01", layout.bands.get(layout.bands.size() - 1).to);
        assertEquals(0, layout.byId.get("new").bandIndex);
        assertEquals(layout.bands.size() - 1, layout.byId.get("old").bandIndex);
        assertEquals("12-03 – 12-01", new RoadmapModel.DateBand("2026-12-01", "2026-12-03", 2).labelDescending());
    }

    @Test
    public void packLaneTracksReusesFinishedSwimlanesLikeDesktopWeb() throws Exception {
        JSONObject raw = new JSONObject()
                .put("ok", true)
                .put("revision", 2)
                .put("updated_at", "2026-12-28T00:00:00Z")
                .put("roadmap", new JSONObject()
                        .put("lanes", new JSONArray()
                                .put(new JSONObject().put("id", "compute").put("name", "GPU 基础设施"))
                                .put(new JSONObject().put("id", "clients").put("name", "移动端与桌面端"))
                                .put(new JSONObject().put("id", "infohub").put("name", "InfoHub 重写")))
                        .put("points", new JSONArray()
                                .put(pt("c1", "compute", "2026-11-16", "start", new String[]{}))
                                .put(pt("c2", "compute", "2026-12-24", "fail", new String[]{"c1"}))
                                .put(pt("m1", "clients", "2026-11-16", "start", new String[]{}))
                                .put(pt("m2", "clients", "2026-12-28", "ok", new String[]{"m1"}))
                                .put(pt("i1", "infohub", "2026-12-26", "start", new String[]{}))));

        RoadmapModel.PortraitLayout layout = RoadmapModel.layoutPortrait(
                RoadmapModel.parseResponse(raw), "");
        assertEquals("Finished compute lane and later infohub lane must reuse one swimlane track",
                2, layout.trackCount);
        assertEquals(2, layout.laneTracks.size());
        assertEquals(layout.laneTrackIndex.get("compute"), layout.laneTrackIndex.get("infohub"));
        assertTrue(layout.laneTracks.get(layout.laneTrackIndex.get("compute")).shared);
        assertEquals("infohub", layout.laneTracks.get(layout.laneTrackIndex.get("compute")).nowLane.id);

        // Exact CSS position:sticky math across all 3 scroll phases (before / stuck / push-out).
        assertEquals(100f, RoadmapLanePack.stickyCardPos(20f, 100f, 300f, 50f), 0.01f);
        assertEquals(180f, RoadmapLanePack.stickyCardPos(180f, 100f, 300f, 50f), 0.01f);
        assertEquals(250f, RoadmapLanePack.stickyCardPos(270f, 100f, 300f, 50f), 0.01f);
        // Wide canvas reverses newest-first bands back to chronological left-to-right order.
        assertEquals(3, RoadmapLanePack.chronologicalBandIndex(0, 4));
        assertEquals(0, RoadmapLanePack.chronologicalBandIndex(3, 4));
        // Continuous zero-gap sticky span packing keeps header anchored at 0 and eliminates dead gap.
        float[][] spans = RoadmapLanePack.packStickySpans(
                new float[]{12f, 240f}, new float[]{180f, 600f}, 66f, 0f, 0f, 700f);
        assertEquals(0f, spans[0][0], 0.01f);
        assertEquals(240f, spans[0][1], 0.01f);
        assertEquals(240f, spans[1][0], 0.01f);
        assertEquals(600f, spans[1][1], 0.01f);
        // Tight/overlapping segments push start forward to preserve full card height with zero overlap.
        float[][] tight = RoadmapLanePack.packStickySpans(
                new float[]{0f, 40f}, new float[]{120f, 200f}, 66f, 0f, 0f, 250f);
        assertEquals(0f, tight[0][0], 0.01f);
        assertEquals(66f, tight[0][1], 0.01f);
        assertEquals(66f, tight[1][0], 0.01f);
        assertEquals(200f, tight[1][1], 0.01f);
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

    @Test
    public void daysBetweenDatesComputesWholeUtcCalendarDaysAndRejectsInvalidInputs() {
        assertEquals(14, RoadmapStalled.DEFAULT_ROADMAP_STALLED_DAYS);
        assertEquals(14, RoadmapStalled.daysBetweenDates("2026-12-01", "2026-12-15"));
        assertEquals(21, RoadmapStalled.daysBetweenDates("2026-12-01T08:30:00Z", "2026-12-22T23:59:59Z"));
        assertEquals(-14, RoadmapStalled.daysBetweenDates("2026-12-15", "2026-12-01"));
        assertEquals(0, RoadmapStalled.daysBetweenDates("2026-12-01", "2026-12-01"));
        assertEquals(0, RoadmapStalled.daysBetweenDates("not-a-date", "2026-12-15"));
        assertEquals(0, RoadmapStalled.daysBetweenDates("2026-02-30", "2026-03-01"));
        assertEquals(0, RoadmapStalled.daysBetweenDates("", "2026-12-15"));
    }

    @Test
    public void stalledMarksOnlyUnfinishedLanesAndBranchesIdleAtLeast14Days() throws Exception {
        JSONObject raw = new JSONObject()
                .put("ok", true)
                .put("revision", 9)
                .put("updated_at", "2026-12-22T00:00:00Z")
                .put("roadmap", new JSONObject()
                        .put("goal", "Stalled detection parity")
                        .put("lanes", new JSONArray()
                                .put(new JSONObject().put("id", "stalled-main").put("name", "停滞主线").put("purpose", "长期未推进").put("now", "等待评测").put("next", "补实验"))
                                .put(new JSONObject()
                                        .put("id", "active-main").put("name", "活跃主线").put("purpose", "持续推进但含停滞支线")
                                        .put("branches", new JSONArray()
                                                .put(new JSONObject().put("id", "stale-branch").put("name", "停滞支线").put("purpose", "14天以上无更新"))
                                                .put(new JSONObject().put("id", "fresh-branch").put("name", "活跃支线").put("purpose", "近期有进展"))
                                                .put(new JSONObject().put("id", "merged-branch").put("name", "已合流旧支线").put("stalled", true))
                                                .put(new JSONObject().put("id", "dropped-branch").put("name", "已放弃旧支线").put("stalled", true))))
                                .put(new JSONObject().put("id", "done-merged").put("name", "已合流旧主线").put("stalled", true))
                                .put(new JSONObject().put("id", "done-failed").put("name", "已终止旧主线").put("stalled", true)))
                        .put("points", new JSONArray()
                                // Completed old lanes must never be stalled even with explicit stalled=true.
                                .put(pt("dm1", "done-merged", "2026-10-10", "start", new String[]{}))
                                .put(pt("dm2", "done-merged", "2026-10-20", "merge", new String[]{"dm1"}))
                                .put(pt("df1", "done-failed", "2026-10-12", "start", new String[]{}))
                                .put(pt("df2", "done-failed", "2026-10-22", "fail", new String[]{"df1"}))
                                // Unfinished main lane idle 20 days.
                                .put(pt("sm1", "stalled-main", "2026-11-20", "start", new String[]{}))
                                .put(pt("sm2", "stalled-main", "2026-12-02", "ok", new String[]{"sm1"}))
                                // Active main lane with 4 side branches (branch_id-only, no numeric branch).
                                .put(pt("am1", "active-main", "2026-10-01", "start", new String[]{}))
                                .put(pt("mb1", "active-main", "2026-10-15", "ok", new String[]{"am1"}).put("branch_id", "merged-branch"))
                                .put(pt("db1", "active-main", "2026-10-16", "fail", new String[]{"am1"}).put("branch_id", "dropped-branch"))
                                .put(pt("am2", "active-main", "2026-10-25", "merge", new String[]{"am1", "mb1"}))
                                .put(pt("sb1", "active-main", "2026-12-01", "ok", new String[]{"am2"}).put("branch_id", "stale-branch"))
                                .put(pt("sb2", "active-main", "2026-12-05", "ok", new String[]{"sb1"}).put("branch_id", "stale-branch"))
                                .put(pt("fb1", "active-main", "2026-12-15", "ok", new String[]{"am2"}).put("branch_id", "fresh-branch"))
                                .put(pt("am3", "active-main", "2026-12-20", "ok", new String[]{"am2"}))));

        RoadmapModel.RoadmapDocument doc = RoadmapModel.parseResponse(raw);
        assertNotNull(doc);
        assertEquals("2026-12-22T00:00:00Z", doc.updatedAt);

        RoadmapModel.PortraitLayout out = RoadmapModel.layoutPortrait(doc, "", "2026-12-22", 14);
        assertEquals("2026-12-22", out.referenceDate);
        assertTrue(out.hasStalled);
        assertTrue(out.hasActiveBranchTail);

        RoadmapModel.LaneState stalledMain = out.laneStates.get("stalled-main");
        RoadmapModel.LaneState activeMain = out.laneStates.get("active-main");
        RoadmapModel.LaneState doneMerged = out.laneStates.get("done-merged");
        RoadmapModel.LaneState doneFailed = out.laneStates.get("done-failed");

        assertTrue(stalledMain.active);
        assertTrue(stalledMain.stalled);
        assertEquals(20, stalledMain.stalledDays);
        assertEquals("2026-12-02", stalledMain.lastDate);

        assertTrue(activeMain.active);
        assertFalse(activeMain.stalled);
        assertEquals(0, activeMain.stalledDays);
        assertEquals("2026-12-20", activeMain.lastDate);

        assertFalse(doneMerged.active);
        assertFalse(doneMerged.stalled);
        assertEquals(0, doneMerged.stalledDays);

        assertFalse(doneFailed.active);
        assertFalse(doneFailed.stalled);
        assertEquals(0, doneFailed.stalledDays);

        // Finished lanes produce no tails; active main lanes (2) + active branches (2) = 4 tail segments.
        assertEquals(2, out.tails.size());
        assertEquals(4, out.tailSegments.size());

        RoadmapModel.BranchState staleBr = findBranch(out.branches, "stale-branch");
        RoadmapModel.BranchState freshBr = findBranch(out.branches, "fresh-branch");
        RoadmapModel.BranchState mergedBr = findBranch(out.branches, "merged-branch");
        RoadmapModel.BranchState droppedBr = findBranch(out.branches, "dropped-branch");
        assertNotNull(staleBr);
        assertEquals("active", staleBr.status);
        assertTrue(staleBr.stalled);
        assertEquals(17, staleBr.stalledDays);
        assertEquals("2026-12-05", staleBr.lastDate);
        assertTrue("branch_id-only branches must receive track >= 1", staleBr.track >= 1);

        assertNotNull(freshBr);
        assertEquals("active", freshBr.status);
        assertFalse(freshBr.stalled);
        assertEquals(0, freshBr.stalledDays);

        assertNotNull(mergedBr);
        assertEquals("merged", mergedBr.status);
        assertFalse(mergedBr.stalled);

        assertNotNull(droppedBr);
        assertEquals("dropped", droppedBr.status);
        assertFalse(droppedBr.stalled);

        // Filtering to a single lane preserves identical stalled calculation and assigns branch tracks.
        RoadmapModel.PortraitLayout singleStalled = RoadmapModel.layoutPortrait(doc, "stalled-main", "2026-12-22", 14);
        assertTrue(singleStalled.hasStalled);
        assertTrue(singleStalled.laneStates.get("stalled-main").stalled);
        assertEquals(20, singleStalled.laneStates.get("stalled-main").stalledDays);

        RoadmapModel.PortraitLayout singleDone = RoadmapModel.layoutPortrait(doc, "done-merged", "2026-12-22", 14);
        assertFalse(singleDone.hasStalled);
        assertEquals(0, singleDone.tailSegments.size());
    }

    @Test
    public void referenceDateUsesMaxOfUpdatedAtAndLatestPointDate() throws Exception {
        // Historical fixture without updated_at: both lanes within 5 days of latest point -> not stalled.
        JSONObject histRaw = new JSONObject()
                .put("ok", true)
                .put("revision", 1)
                .put("roadmap", new JSONObject()
                        .put("goal", "Historical snapshot")
                        .put("lanes", new JSONArray()
                                .put(new JSONObject().put("id", "a").put("name", "Line A"))
                                .put(new JSONObject().put("id", "b").put("name", "Line B")))
                        .put("points", new JSONArray()
                                .put(pt("a1", "a", "2025-01-01", "start", new String[]{}))
                                .put(pt("b1", "b", "2025-01-06", "start", new String[]{}))));
        RoadmapModel.PortraitLayout hist = RoadmapModel.layoutPortrait(RoadmapModel.parseResponse(histRaw), "");
        assertEquals("2025-01-06", hist.referenceDate);
        assertFalse(hist.hasStalled);
        assertFalse(hist.laneStates.get("a").stalled);
        assertFalse(hist.laneStates.get("b").stalled);

        // Live roadmap with updated_at 24 days after lane A marks lane A stalled, lane B active.
        histRaw.put("updated_at", "2025-01-25T10:00:00Z");
        histRaw.getJSONObject("roadmap").getJSONArray("points").getJSONObject(1).put("date", "2025-01-18");
        RoadmapModel.PortraitLayout live = RoadmapModel.layoutPortrait(RoadmapModel.parseResponse(histRaw), "");
        assertEquals("2025-01-25", live.referenceDate);
        assertTrue(live.hasStalled);
        assertTrue(live.laneStates.get("a").stalled);
        assertEquals(24, live.laneStates.get("a").stalledDays);
        assertFalse(live.laneStates.get("b").stalled);
    }

    private static JSONObject pt(String id, String lane, String date, String kind, String[] from) throws Exception {
        JSONArray arr = new JSONArray();
        for (String f : from) arr.put(f);
        return new JSONObject()
                .put("id", id).put("lane", lane).put("date", date).put("kind", kind)
                .put("label", "Step " + id).put("from", arr).put("linked", arr);
    }

    private static RoadmapModel.BranchState findBranch(List<RoadmapModel.BranchState> list, String id) {
        for (RoadmapModel.BranchState b : list) if (id.equals(b.id)) return b;
        return null;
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
