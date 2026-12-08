/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

import static org.junit.Assert.*;

public class BoardLinesTest {
    private static JSONObject task(String uid, Object... tags) throws Exception {
        return new JSONObject().put("uid", uid).put("tags", new JSONArray(Arrays.asList(tags)));
    }

    @Test public void missingTagsAndFirstBranchDetermineExactlyOneLane() throws Exception {
        JSONObject multi = task("T-2", "review", "branch:zeta/child", "branch:alpha");
        JSONObject child = task("T-3", JSONObject.NULL, "branch:zeta/child");
        JSONObject noTags = new JSONObject().put("uid", "T-4");
        JSONObject emptyBranch = task("T-5", "branch:", "branch:unused");
        JSONObject alpha = task("T-1", "branch:alpha");
        Map<String, List<JSONObject>> columns = new LinkedHashMap<>();
        columns.put("todo", Arrays.asList(noTags, alpha));
        columns.put("done", Arrays.asList(multi, emptyBranch));
        columns.put("review", Collections.singletonList(child));

        List<Board.LineRow> rows = Board.lineRows(columns);
        assertEquals(3, rows.size());
        assertEquals("alpha", rows.get(0).line);
        assertEquals("zeta/child", rows.get(1).line);
        assertEquals("", rows.get(2).line);
        assertEquals(Collections.singletonList(alpha), rows.get(0).cells.get("todo"));
        assertEquals(Collections.singletonList(multi), rows.get(1).cells.get("done"));
        assertEquals(Collections.singletonList(child), rows.get(1).cells.get("review"));
        assertEquals(2, rows.get(1).total);
        assertEquals(Collections.singletonList(noTags), rows.get(2).cells.get("todo"));
        assertEquals(Collections.singletonList(emptyBranch), rows.get(2).cells.get("done"));
        for (Board.LineRow row : rows) {
            assertEquals(Board.LANES, Arrays.asList(row.cells.keySet().toArray()));
            assertTrue(row.cells.get("blocked").isEmpty());
        }
    }

    @Test public void emptyBoardHasNoPhantomLine() {
        assertTrue(Board.lineRows(Collections.emptyMap()).isEmpty());
    }
}
