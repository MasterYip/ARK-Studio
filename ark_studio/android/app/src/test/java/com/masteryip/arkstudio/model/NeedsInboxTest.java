/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class NeedsInboxTest {
    @Test
    public void fullFeedsRetainEveryUnitAndDistinctUnreadReply() throws Exception {
        JSONArray needs =
                new JSONArray(
                        "[{uid:'D-1',kind:'decision'},{uid:'T-1',kind:'review'},{uid:'T-2',kind:'review'}]");
        JSONObject board =
                new JSONObject(
                        "{review:[{uid:'T-1',keys:['u:T-1','u:T-2'],new:true,lines:['graphics']}],assigned:[{uid:'T-3',lines:['sensor']}],reply:[{key:'c:1',uid:'T-3',new:false}],session:[{id:'s1',lines:['graphics']}]"
                            + " }");
        JSONArray units = new JSONArray();
        for (int i = 1; i <= 65; i++) units.put(new JSONObject().put("uid", "T-" + i));
        JSONArray batches =
                new JSONArray().put(new JSONObject().put("by_name", "QA").put("units", units));
        JSONArray replies =
                new JSONArray(
                        "[{key:'c:1',uid:'T-3',new:false},{key:'c:61',uid:'T-3',new:true},{key:'m:62',uid:'T-3',new:true}]");
        JSONArray rows =
                NeedsInbox.merge(needs, board, batches, replies, new JSONArray("['u:T-2']"));
        assertEquals(69, rows.length()); // 3 needs + 63 assignments + 2 replies + session
        assertFalse(rows.getJSONObject(1).getBoolean("new"));
        assertTrue(rows.getJSONObject(2).getBoolean("new"));
        assertFalse(needs.getJSONObject(1).has("new"));
        assertEquals("T-3", rows.getJSONObject(3).getString("uid"));
        assertEquals("QA", rows.getJSONObject(3).getString("by_name"));
        assertEquals("sensor", rows.getJSONObject(3).getJSONArray("branches").getString(0));
        assertEquals("T-65", rows.getJSONObject(65).getString("uid"));
        assertEquals("c:61", rows.getJSONObject(66).getString("key"));
        assertEquals("m:62", rows.getJSONObject(67).getString("key"));
        assertEquals("s1", rows.getJSONObject(68).getString("id"));
    }

    @Test
    public void completeEmptyListOverridesStaleBoardAndMissingListFallsBack() throws Exception {
        JSONObject board =
                new JSONObject("{assigned:[{uid:'T-1'}],reply:[{key:'c:2',uid:'T-1',new:true}]}");
        JSONArray rows = NeedsInbox.merge(null, board, new JSONArray(), null, null);
        assertEquals(1, rows.length());
        assertEquals("reply", rows.getJSONObject(0).getString("_center_kind"));
        assertTrue(NeedsInbox.missingLines(rows).contains("T-1"));
        NeedsInbox.enrichLines(
                rows, new JSONArray("[{uid:'T-1',tags:['branch:x', 'branch:y','other']}]"));
        assertEquals("[\"x\",\"y\"]", rows.getJSONObject(0).getJSONArray("branches").toString());
        assertTrue(NeedsInbox.missingLines(rows).isEmpty());
    }

    @Test
    public void mergeFiltersDoneSessionsWhenDisabledAndDeduplicatesReviewGroupBatchReplies() throws Exception {
        JSONObject board = new JSONObject()
                .put("reply", new JSONArray()
                        .put(new JSONObject()
                                .put("key", "c:101")
                                .put("uid", "T-1")
                                .put("review_group", "RG-23")
                                .put("author_name", "MasterYip")
                                .put("body", "Same RG comment")
                                .put("at", "2026-12-05T10:00:00Z")
                                .put("new", true))
                        .put(new JSONObject()
                                .put("key", "c:102")
                                .put("uid", "T-2")
                                .put("review_group", "RG-23")
                                .put("author_name", "MasterYip")
                                .put("body", "Same RG comment")
                                .put("at", "2026-12-05T10:00:00Z")
                                .put("new", true)))
                .put("session", new JSONArray()
                        .put(new JSONObject().put("id", "s_done").put("state", "done").put("new", true))
                        .put(new JSONObject().put("id", "s_wait").put("state", "waiting").put("new", true)));

        JSONArray rowsOff = NeedsInbox.merge(null, board, new JSONArray(), null, null, false);
        assertEquals(2, rowsOff.length());
        assertEquals("c:101", rowsOff.getJSONObject(0).getString("key"));
        assertEquals("s_wait", rowsOff.getJSONObject(1).getString("id"));

        JSONArray rowsOn = NeedsInbox.merge(null, board, new JSONArray(), null, null, true);
        assertEquals(3, rowsOn.length());
        assertEquals("s_done", rowsOn.getJSONObject(1).getString("id"));
        assertEquals("s_wait", rowsOn.getJSONObject(2).getString("id"));
    }
}
