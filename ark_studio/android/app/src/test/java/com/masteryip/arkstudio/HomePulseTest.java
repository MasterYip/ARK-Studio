/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import org.json.JSONObject;
import org.junit.Test;

import static org.junit.Assert.assertEquals;

public class HomePulseTest {
    @Test public void projectKpisExcludeContainersAndUseScopeFromOverview() throws Exception {
        JSONObject stats = new JSONObject("{\"total\":11,\"by_status\":{\"active\":4},\"overdue\":2}");
        assertEquals(0, HomePulse.count(HomePulse.Metric.ACTIVE, new JSONObject().put("now", 0), stats));
        assertEquals(3, HomePulse.count(HomePulse.Metric.OVERDUE, new JSONObject().put("now", 3), stats));
        assertEquals(-1, HomePulse.count(HomePulse.Metric.ACTIVE, null, stats));
        assertEquals(11, HomePulse.count(HomePulse.Metric.NODES, null, stats));
    }

    @Test public void bootstrapOnlyServersRetainTaskScopeAndDistinguishMissingCounts() throws Exception {
        JSONObject stats = new JSONObject("{\"overdue\":2,\"tasks\":{\"open\":4},\"by_type\":{},\"links\":0}");
        assertEquals(2, HomePulse.count(HomePulse.Metric.LATE_TASKS, null, stats));
        assertEquals(4, HomePulse.count(HomePulse.Metric.TASKS, null, stats));
        assertEquals(0, HomePulse.count(HomePulse.Metric.IDEAS, null, stats));
        assertEquals(0, HomePulse.count(HomePulse.Metric.LINKS, null, stats));
        assertEquals(-1, HomePulse.count(HomePulse.Metric.MEDIA, null, stats));
    }
}
