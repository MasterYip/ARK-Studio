/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;
import java.util.Arrays;
import java.util.List;
import static org.junit.Assert.*;

public class SessionActionsTest {
    @Test public void sideChatHonorsProviderModesAndFallbacks() throws Exception {
        JSONObject session = new JSONObject("{\"capabilities\":{\"access_modes\":[\"read_only\",\"plan\"]}}");
        assertEquals(Arrays.asList("read_only","plan"), SessionThread.forkModes(session,null));
        JSONObject preset = new JSONObject("{\"permission_modes\":[\"plan\",\"other\",\"plan\",\"ask\"]}");
        assertEquals(Arrays.asList("plan","ask"),SessionThread.forkModes(session,preset));
        assertEquals(Arrays.asList("read_only","full_access"),SessionThread.forkModes(new JSONObject(),null));
    }

    @Test public void backgroundCombinesStandaloneUpdatesAndHonorsStop() throws Exception {
        JSONObject result = new JSONObject().put("activity",new JSONArray()
                .put(new JSONObject("{\"type\":\"tool\",\"name\":\"Bash\",\"task\":{\"id\":\"bg-1\",\"background\":true,\"description\":\"run survey\",\"status\":\"running\"}}"))
                .put(new JSONObject("{\"type\":\"task\",\"task\":{\"id\":\"bg-1\",\"description\":\"survey\",\"summary\":\"first output\",\"status\":\"running\"}}"))
                .put(new JSONObject("{\"type\":\"tool\",\"name\":\"TaskStop\",\"input\":{\"task_id\":\"bg-1\"}}"))
                .put(new JSONObject("{\"type\":\"tool\",\"name\":\"Bash\",\"task\":{\"id\":\"fg-1\",\"type\":\"command\",\"background\":false}}"))
                .put(new JSONObject("{\"type\":\"tool\",\"name\":\"spawn_agent\",\"id\":\"child\"}")));
        List<SessionJobs> rows = SessionJobs.background(result,true);
        assertEquals(1,rows.size());
        assertEquals("stopped",rows.get(0).status);
        assertEquals("first output",rows.get(0).detail);
    }

    @Test public void externalFiltersMatchUnreadAndAwaitingReply() throws Exception {
        JSONObject row = new JSONObject("{\"target\":\"mine\",\"agents\":[\"agent:qa\"]}");
        row.put("last",new JSONObject().put("from","person").put("status","delivered").put("body","Coastal readings"));
        assertTrue(AgentConversationActivity.matches(row,"Any of my agents","coastal",1));
        assertFalse(AgentConversationActivity.matches(row,"Any of my agents","",2));
        row.getJSONObject("last").put("status","answered");
        assertTrue(AgentConversationActivity.matches(row,"Any of my agents","qa",2));
        row.put("unread",1);
        assertTrue(AgentConversationActivity.matches(row,"Any of my agents","",1));
        assertFalse(AgentConversationActivity.matches(row,"Any of my agents","",3));
    }

    @Test public void rawOutputPreservesServerLinesIncludingBlankOnes() throws Exception {
        JSONObject page = new JSONObject("{\"entries\":[{\"line\":\"one\",\"text\":\"ignored\"},{\"line\":\"\"},\"three\"]}");
        assertEquals(Arrays.asList("one","","three"),SessionRawLog.entries(page));
    }
}
