/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class GpuDashboardModelTest {
    @Test
    public void occupancyRequiresMatchingProcessOnRunningProjectServer() throws Exception {
        JSONObject process =
                new JSONObject().put("gpu_index", 0).put("job_id", "mine").put("memory_mb", 5);
        JSONObject server =
                new JSONObject()
                        .put("server", "workstation")
                        .put("gpus", new JSONArray().put(new JSONObject().put("index", 0)))
                        .put(
                                "system",
                                new JSONObject().put("processes", new JSONArray().put(process)));
        JSONObject job =
                new JSONObject()
                        .put("id", "mine")
                        .put("server", "workstation")
                        .put("status", "running")
                        .put("gpu_indices", new JSONArray().put(0));
        JSONArray jobs = new JSONArray().put(job);
        assertTrue(GpuDashboardModel.occupied(server, jobs));
        job.put("server", "other");
        assertFalse(GpuDashboardModel.occupied(server, jobs));
        job.put("server", "workstation").put("status", "completed");
        assertFalse(GpuDashboardModel.occupied(server, jobs));
    }

    @Test
    public void queueCategoriesAndLogFallbackMatchAvailableDashboard() throws Exception {
        JSONObject job = new JSONObject().put("status", "queued").put("log_tail", "tail");
        assertEquals(1, GpuDashboardModel.category(job));
        assertEquals("tail", GpuDashboardModel.output(job));
        job.put("status", "starting").put("log", "entire log");
        assertEquals(2, GpuDashboardModel.category(job));
        assertEquals("entire log", GpuDashboardModel.output(job));
        job.put("status", "failed");
        assertEquals(3, GpuDashboardModel.category(job));
    }
}
