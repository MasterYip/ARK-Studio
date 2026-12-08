/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class SessionThreadTest {
    @Test
    public void unchangedPageRetainsMessagesAndPagingInvalidatesSignature() throws Exception {
        SessionThread thread = new SessionThread();
        JSONObject first =
                new JSONObject().put("signature", "abc").put("items", new JSONArray().put("seen"));
        assertSame(first, thread.accept(first));
        assertTrue(thread.query().contains("&known=abc"));
        assertSame(first, thread.accept(new JSONObject().put("unchanged", true)));
        thread.older();
        assertEquals("/transcript?tail=" + (SessionThread.INITIAL_TAIL + SessionThread.PAGE), thread.query());
        thread.select("tool/1");
        assertEquals("/transcript?tail=" + SessionThread.INITIAL_TAIL + "&agent=tool%2F1", thread.query());
        assertNull(thread.page());
    }

    @Test
    public void reorderOnlyPendingRowsAndRejectBoundaries() throws Exception {
        JSONArray queue = new JSONArray();
        for (String[] item : new String[][] {{"A", "queued"}, {"B", "delivered"}, {"C", "queued"}})
            queue.put(new JSONObject().put("id", item[0]).put("status", item[1]));
        assertEquals("[\"C\",\"A\"]", SessionThread.reordered(queue, "C", -1).toString());
        assertNull(SessionThread.reordered(queue, "B", 1));
        assertNull(SessionThread.reordered(queue, "A", -1));
    }

    @Test
    public void queueShowsOnlyPendingAndFailedAcrossRefreshes() throws Exception {
        JSONArray raw = new JSONArray();
        for (int i = 0; i < 18; i++)
            raw.put(new JSONObject().put("id", "old" + i).put("status", "delivered"));
        JSONObject failed = new JSONObject().put("id", "f").put("status", "failed");
        JSONObject queued = new JSONObject().put("id", "q").put("status", "queued");
        raw.put(failed).put(queued);
        assertEquals(java.util.Arrays.asList(failed, queued), SessionThread.pendingSteers(raw));
        assertEquals("[\"q\",\"f\"]", SessionThread.reordered(raw, "f", 1).toString());
        failed.put("status", "delivered");
        assertEquals(java.util.Collections.singletonList(queued), SessionThread.pendingSteers(raw));
        raw.remove(raw.length() - 1);
        raw.put(JSONObject.NULL).put(new JSONObject().put("status", "withdrawn"));
        assertTrue(SessionThread.pendingSteers(raw).isEmpty());
        assertTrue(SessionThread.pendingSteers(null).isEmpty());
    }

    @Test
    public void subagentToolsExposeOwnConversation() throws Exception {
        assertTrue(SessionThread.agentTool(new JSONObject().put("name", "Agent")));
        assertTrue(SessionThread.agentTool(new JSONObject().put("name", "spawn_agent")));
        assertFalse(SessionThread.agentTool(new JSONObject().put("name", "shell")));
    }
}
