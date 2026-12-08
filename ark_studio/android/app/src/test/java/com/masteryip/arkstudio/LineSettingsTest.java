/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class LineSettingsTest {
    @Test
    public void selectedSuggestionsMergeTagsAndIncludeNewLineRoot() throws Exception {
        JSONObject response = new JSONObject()
                .put("inherit", new JSONArray().put(new JSONObject().put("uid", "T-1")
                        .put("tags", new JSONArray(Arrays.asList("branch:a", "branch:b")))))
                .put("new_lines", new JSONArray().put(new JSONObject().put("tag", "branch:b")
                        .put("root", new JSONObject().put("uid", "TP-1"))
                        .put("include_root", new JSONArray(Collections.singletonList("TP-1")))
                        .put("units", new JSONArray(Arrays.asList("T-1", "T-1")))));
        JSONArray updates = LineSettings.batches(LineSettings.suggestionsOf(response)).get(0);
        assertEquals(2, updates.length());
        assertEquals("T-1", updates.getJSONObject(0).getString("unit"));
        assertEquals("[\"branch:a\",\"branch:b\"]", updates.getJSONObject(0).getJSONArray("tags_add").toString());
        assertEquals("TP-1", updates.getJSONObject(1).getString("unit"));
    }

    @Test
    public void splitUpdatesRespectBatchLimitAtBoundaries() throws Exception {
        List<String> ids = new ArrayList<>();
        for (int i = 0; i < 401; i++) ids.add("T-" + i);
        LineSettings.Suggestion suggestion = new LineSettings.Suggestion("", "", ids, Collections.singletonList("branch:a"));
        List<JSONArray> groups = LineSettings.batches(Collections.singletonList(suggestion));
        assertEquals(2, groups.size());
        assertEquals(400, groups.get(0).length());
        assertEquals("T-400", groups.get(1).getJSONObject(0).getString("unit"));
    }

    @Test
    public void prefixFollowsTagNamespaceRules() {
        assertTrue(LineSettings.validPrefix("branch-work_2"));
        for (String reserved : Arrays.asList("marker", "status", "type", "importance", "needs", "a:b", "2alpha", ""))
            assertFalse(reserved, LineSettings.validPrefix(reserved));
    }
}
