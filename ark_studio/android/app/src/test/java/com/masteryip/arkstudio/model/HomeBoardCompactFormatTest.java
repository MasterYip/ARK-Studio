/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public final class HomeBoardCompactFormatTest {

    @Test
    public void needsColumnsAndRatiosMatchCompactBoardRules() {
        assertEquals(3, HomeBoardCompactFormat.needsColumns(true, 360));
        assertEquals(2, HomeBoardCompactFormat.needsColumns(false, 390));
        assertEquals(3, HomeBoardCompactFormat.needsColumns(false, 800));

        assertEquals("0", HomeBoardCompactFormat.formatRatio(0, 0));
        assertEquals("40", HomeBoardCompactFormat.formatRatio(0, 40));
        assertEquals("40", HomeBoardCompactFormat.formatRatio(40, 40));
        assertEquals("3/40", HomeBoardCompactFormat.formatRatio(3, 40));
    }

    @Test
    public void compactTelemetryKpisFormatCleanlyAcrossDomains() throws Exception {
        JSONObject pulseJson = new JSONObject()
                .put("agents", new JSONObject().put("running", 3).put("waiting", 1).put("errored", 0).put("total", 6))
                .put("token_series", new JSONObject()
                        .put("window_min", 60)
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "s1").put("title", "A").put("tokens_1h", 26_800_000L))))
                .put("gpu", new JSONObject().put("configured", true).put("running", 6).put("queued", 0)
                        .put("free_gpus", 99).put("total_gpus", 256))
                .put("devices", new JSONObject().put("online", 4).put("stale", 1).put("offline", 0).put("total", 39));
        HomePulseModel pulse = HomePulseModel.parse(pulseJson);

        assertEquals("3 跑 · 1 待 · 26.8M",
                HomeBoardCompactFormat.agentsKpi(pulse.agents, pulse.tokenSeries, true));
        assertEquals("3 run · 1 wait · 26.8M",
                HomeBoardCompactFormat.agentsKpi(pulse.agents, pulse.tokenSeries, false));
        assertEquals("跑 6 · 空 99/256",
                HomeBoardCompactFormat.gpuKpi(pulse.gpu, true));
        assertEquals("4/39 在线 · 1 滞",
                HomeBoardCompactFormat.devicesKpi(pulse.devices, true));
    }

    @Test
    public void filtersOutGpuServersWithoutOccupiedTasks() throws Exception {
        JSONObject gpuJson = new JSONObject()
                .put("configured", true)
                .put("running", 2)
                .put("queued", 1)
                .put("servers", new JSONArray()
                        .put(new JSONObject().put("name", "gpu-node-3").put("occupied_by_us", true)
                                .put("ours_gpus", 4).put("avg_util_pct", 38).put("own_util_pct", 18))
                        .put(new JSONObject().put("name", "gpu-node-1").put("occupied_by_us", false)
                                .put("ours_gpus", 0).put("avg_util_pct", 88).put("own_util_pct", 0))
                        .put(new JSONObject().put("name", "gpu-node-2").put("occupied_by_us", false)
                                .put("ours_gpus", 0).put("avg_util_pct", 34).put("own_util_pct", 0)
                                .put("slots", new JSONArray()
                                        .put(new JSONObject().put("index", 0).put("ours", false).put("tasks", new JSONArray()))))
                        .put(new JSONObject().put("name", "gpu-node-5").put("occupied_by_us", false)
                                .put("ours_gpus", 0).put("avg_util_pct", 12).put("own_util_pct", 0)
                                .put("slots", new JSONArray()
                                        .put(new JSONObject().put("index", 0).put("ours", false)
                                                .put("tasks", new JSONArray().put("T-0228")))))
                        .put(new JSONObject().put("name", "gpu-node-6").put("occupied_by_us", false)
                                .put("ours_gpus", 0).put("avg_util_pct", 5).put("own_util_pct", 0)))
                .put("items", new JSONArray()
                        .put(new JSONObject().put("name", "job-a").put("state", "running").put("server_name", "gpu-node-3"))
                        .put(new JSONObject().put("name", "job-b").put("state", "queued").put("server_name", "gpu-node-6"))
                        .put(new JSONObject().put("name", "job-old").put("state", "done").put("server_name", "gpu-node-1")));

        HomePulseModel.GpuSummary gp = HomePulseModel.GpuSummary.parse(gpuJson);
        java.util.List<HomePulseModel.GpuServer> occupied = HomeBoardCompactFormat.filterOccupiedGpuServers(gp);

        assertEquals(3, occupied.size());
        assertEquals("gpu-node-3", occupied.get(0).name);
        assertEquals("gpu-node-5", occupied.get(1).name);
        assertEquals("gpu-node-6", occupied.get(2).name);
    }

    @Test
    public void cleansPlaceholderTaskRefs() {
        assertEquals("", HomeBoardCompactFormat.cleanTaskRef(null));
        assertEquals("", HomeBoardCompactFormat.cleanTaskRef(""));
        assertEquals("", HomeBoardCompactFormat.cleanTaskRef("None"));
        assertEquals("", HomeBoardCompactFormat.cleanTaskRef(" null "));
        assertEquals("", HomeBoardCompactFormat.cleanTaskRef("N/A"));
        assertEquals("T-0228", HomeBoardCompactFormat.cleanTaskRef(" T-0228 "));
    }

    @Test
    public void runningGpuJobAndAgentStateFiltersExcludeNonRunningAndFailedStates() throws Exception {
        for (String s : new String[]{"running", " Running ", "STARTING", "active", "in_progress"}) {
            assertTrue(s, HomeBoardCompactFormat.isRunningGpuJobState(s));
            assertTrue(s, HomeBoardCompactFormat.isRunningAgentState(s));
        }
        assertTrue(HomeBoardCompactFormat.isRunningAgentState(" working "));
        assertFalse(HomeBoardCompactFormat.isRunningGpuJobState("working"));

        for (String s : new String[]{
                null, "", "   ", "failed", "errored", "error", "queued", "pending",
                "done", "completed", "canceled", "cancelled", "stopped", "killed", "aborted", "timeout"
        }) {
            assertFalse(String.valueOf(s), HomeBoardCompactFormat.isRunningGpuJobState(s));
            assertFalse(String.valueOf(s), HomeBoardCompactFormat.isRunningAgentState(s));
        }
        for (String s : new String[]{"archived", "idle", "standby", "waiting"}) {
            assertFalse(s, HomeBoardCompactFormat.isRunningAgentState(s));
        }

        for (String s : new String[]{"error", " ERRORED ", "failed", "TIMEOUT", "killed", "aborted"}) {
            assertTrue(s, HomeBoardCompactFormat.isFailedState(s));
        }
        for (String s : new String[]{null, "", "running", "working", "waiting", "queued", "done"}) {
            assertFalse(String.valueOf(s), HomeBoardCompactFormat.isFailedState(s));
        }

        assertTrue(HomeBoardCompactFormat.filterRunningGpuJobs(null).isEmpty());
        HomePulseModel.GpuSummary gp = HomePulseModel.GpuSummary.parse(new JSONObject()
                .put("configured", true)
                .put("items", new JSONArray()
                        .put(new JSONObject().put("name", "j-run").put("state", "running"))
                        .put(new JSONObject().put("name", "j-start").put("state", "STARTING"))
                        .put(new JSONObject().put("name", "j-prog").put("state", "in_progress"))
                        .put(new JSONObject().put("name", "j-queue").put("state", "queued"))
                        .put(new JSONObject().put("name", "j-fail").put("state", "failed"))
                        .put(new JSONObject().put("name", "j-done").put("state", "done"))));
        java.util.List<HomePulseModel.GpuJob> runJobs = HomeBoardCompactFormat.filterRunningGpuJobs(gp);
        assertEquals(3, runJobs.size());
        assertEquals("j-run", runJobs.get(0).name);
        assertEquals("j-start", runJobs.get(1).name);
        assertEquals("j-prog", runJobs.get(2).name);

        assertTrue(HomeBoardCompactFormat.filterRunningAgents(null).isEmpty());
        HomePulseModel.AgentsSummary ag = HomePulseModel.AgentsSummary.parse(new JSONObject()
                .put("items", new JSONArray()
                        .put(new JSONObject().put("id", "a1").put("title", "Run").put("state", "running"))
                        .put(new JSONObject().put("id", "a2").put("title", "Work").put("state", "working"))
                        .put(new JSONObject().put("id", "a3").put("title", "Wait").put("state", "waiting"))
                        .put(new JSONObject().put("id", "a4").put("title", "Err").put("state", "errored"))
                        .put(new JSONObject().put("id", "a5").put("title", "Fail").put("state", "failed"))
                        .put(new JSONObject().put("id", "a6").put("title", "Done").put("state", "done"))));
        java.util.List<HomePulseModel.AgentItem> runAgents = HomeBoardCompactFormat.filterRunningAgents(ag);
        assertEquals(2, runAgents.size());
        assertEquals("a1", runAgents.get(0).id);
        assertEquals("a2", runAgents.get(1).id);
    }

    @Test
    public void agentsKpiOmitsErroredWhenNoRunningAgentsAndFiltersTokenSeriesToRunning() throws Exception {
        JSONObject pulseJson = new JSONObject()
                .put("agents", new JSONObject().put("running", 0).put("waiting", 0).put("errored", 2).put("total", 2))
                .put("token_series", new JSONObject()
                        .put("window_min", 60)
                        .put("bucket_min", 5)
                        .put("buckets", new JSONArray().put(1000).put(2000))
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "err-1").put("title", "Failed").put("state", "errored")
                                        .put("tokens_1h", 3000L).put("buckets", new JSONArray().put(1000).put(2000)))));
        HomePulseModel pulse = HomePulseModel.parse(pulseJson);

        assertEquals("0 运行中", HomeBoardCompactFormat.agentsKpi(pulse.agents, null, true));
        assertEquals("0 running", HomeBoardCompactFormat.agentsKpi(pulse.agents, null, false));
        assertFalse(HomeBoardCompactFormat.agentsKpi(pulse.agents, null, false).contains("err"));
        assertFalse(HomeBoardCompactFormat.agentsKpi(pulse.agents, null, true).contains("错"));

        HomePulseModel.TokenSeries filtered = HomeBoardCompactFormat.filterRunningTokenSeries(pulse.tokenSeries);
        assertTrue(filtered.sessions.isEmpty());
        assertFalse(filtered.hasTraffic());

        // T-0588: full window TokenSeries passed to agentsKpi counts historical/non-running traffic too.
        assertEquals("3.0k", HomeBoardCompactFormat.agentsKpi(pulse.agents, pulse.tokenSeries, true));
        assertEquals("3.0k", HomeBoardCompactFormat.agentsKpi(pulse.agents, pulse.tokenSeries, false));
    }
}
