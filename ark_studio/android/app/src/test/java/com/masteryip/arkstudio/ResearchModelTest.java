/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.json.*;
import org.junit.Test;

import java.util.List;

public class ResearchModelTest {
    @Test
    public void combinedLinesRepeatNameWithoutSplittingCommas() {
        assertEquals(
                "/api/project/branch-topic?full=1&name=one%2Fa%2Cb&name=two&exact=1",
                ResearchModel.detailPath("track:one/a,b track:two track:two", true));
        assertEquals(
                "/api/units/TP-0030/members?full=1", ResearchModel.detailPath("TP-0030", false));
    }

    @Test
    public void implicitParentKeepsCustomNamespace() throws Exception {
        JSONObject branches =
                new JSONObject(
                        "{prefix:'track',items:[{name:'a/b',tag:'track:a/b',subtree_units:2}]}");
        List<ResearchModel.Row> lines = ResearchModel.lineTree(branches);
        assertEquals(2, lines.size());
        assertEquals("track:a", lines.get(0).key);
        assertTrue(lines.get(0).children);
        assertEquals(1, lines.get(1).depth);
    }

    @Test
    public void compactDirectoryKeepsEveryRealLineAndServerUnionCount() throws Exception {
        JSONObject lines =
                new JSONObject(
                        "{prefix:'track',items:[{name:'lab/survey/east',tag:'track:lab/survey/east',subtree:2,units:1},{name:'lab/survey/east/tides',tag:'track:lab/survey/east/tides',units:2},{name:'lab/survey/west',tag:'track:lab/survey/west',units:1}]}");
        List<ResearchModel.Row> rows = ResearchModel.compactLineTree(lines, false);
        assertEquals(4, rows.size());
        assertEquals("lab/survey", rows.get(0).label);
        assertEquals("east", rows.get(1).label);
        assertEquals(1, rows.get(1).depth);
        assertEquals("tides", rows.get(2).label);
        assertEquals(2, rows.get(2).depth);
        assertEquals(2, ResearchModel.lineMemberCount(rows.get(1), lines));
        assertEquals(5, ResearchModel.compactLineTree(lines, true).size());
    }

    @Test
    public void nestingHandlesCyclesAndOutOfOrderParents() throws Exception {
        JSONArray topics =
                new JSONArray(
                        "[{uid:'B',parents:[{uid:'A'}]},{uid:'A',parents:[{uid:'B'}]},{uid:'C',parents:[{uid:'A'}]}]");
        List<ResearchModel.Row> rows = ResearchModel.topicTree(topics);
        assertEquals(3, rows.size());
        assertEquals("B", rows.get(0).key);
        assertEquals("C", rows.get(2).key);
        assertEquals(2, rows.get(2).depth);
    }

    @Test
    public void plannedDatesWinAndCreationIsAnActivityFallback() throws Exception {
        JSONObject unit =
                new JSONObject(
                        "{end_at:'2026-06-12',created_at:'2026-06-01T09:00:00Z',updated_at:'2026-06-04T08:00:00Z'}");
        assertEquals("2026-06-12", ResearchModel.date(unit, false));
        unit.remove("end_at");
        assertEquals("2026-06-01", ResearchModel.date(unit, false));
        assertEquals("2026-06-04", ResearchModel.date(unit, true));
    }

    @Test
    public void lineStatusAndLastActivityRollUpMatchingDesktopRules() throws Exception {
        assertEquals("stalled", ResearchModel.combineLineStatus(java.util.Arrays.asList("done", "stalled", "active")));
        assertEquals("done", ResearchModel.combineLineStatus(java.util.Arrays.asList("done", "done")));
        assertEquals("active", ResearchModel.combineLineStatus(java.util.Arrays.asList("done", "active", "quiet")));
        assertEquals("quiet", ResearchModel.combineLineStatus(java.util.Arrays.asList("done", "quiet")));
        assertEquals("active", ResearchModel.combineLineStatus(java.util.Collections.emptyList()));

        JSONObject branches = new JSONObject(
                "{prefix:'branch',items:["
                        + "{name:'lab/sub-a',tag:'branch:lab/sub-a',units:5,status:'done',last:'2026-12-01T10:00:00Z'},"
                        + "{name:'lab/sub-b',tag:'branch:lab/sub-b',units:3,status:'stalled',last:'2026-12-05T18:30:00Z'},"
                        + "{name:'solo',tag:'branch:solo',units:2,status:'quiet',last:'2026-11-20T09:00:00Z'}"
                        + "]}");
        List<ResearchModel.Row> rows = ResearchModel.compactLineTree(branches, false);
        // rows: lab (implicit parent), sub-a, sub-b, solo
        assertEquals("lab", rows.get(0).label);
        assertNull(rows.get(0).data);
        assertEquals("stalled", ResearchModel.lineStatus(rows.get(0), branches));
        assertEquals("2026-12-05T18:30:00Z", ResearchModel.lineLastActivity(rows.get(0), branches));

        assertEquals("done", ResearchModel.lineStatus(rows.get(1), branches));
        assertEquals("2026-12-01T10:00:00Z", ResearchModel.lineLastActivity(rows.get(1), branches));

        assertEquals("quiet", ResearchModel.lineStatus(rows.get(3), branches));
        assertEquals("2026-11-20T09:00:00Z", ResearchModel.lineLastActivity(rows.get(3), branches));
    }
}
