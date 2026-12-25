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

    @Test
    public void externalWatchJobsFormatCleanlyAndDoNotOccupyLocalGpus() throws Exception {
        JSONObject process =
                new JSONObject().put("gpu_index", 0).put("job_id", "ext-1").put("memory_mb", 128);
        JSONObject server =
                new JSONObject()
                        .put("server", "workstation")
                        .put("gpus", new JSONArray().put(new JSONObject().put("index", 0)))
                        .put(
                                "system",
                                new JSONObject().put("processes", new JSONArray().put(process)));
        JSONObject extJob =
                new JSONObject()
                        .put("id", "ext-1")
                        .put("server", "workstation")
                        .put("status", "running")
                        .put("execution_mode", "external_watch")
                        .put("provider", "slurm")
                        .put("external_id", "94210")
                        .put("external_state", "RUNNING")
                        .put("callback_enabled", true)
                        .put("gpu_indices", new JSONArray().put(0));
        JSONObject localJob =
                new JSONObject()
                        .put("id", "loc-1")
                        .put("server", "workstation")
                        .put("status", "queued");
        JSONArray jobs = new JSONArray().put(extJob).put(localJob);

        assertTrue(GpuDashboardModel.isExternalWatch(extJob));
        assertFalse(GpuDashboardModel.isExternalWatch(localJob));
        assertFalse(GpuDashboardModel.occupied(server, jobs));
        assertTrue(GpuDashboardModel.hasExternalJobs(jobs));
        assertTrue(GpuDashboardModel.hasCallback(extJob));
        assertFalse(GpuDashboardModel.hasCallback(localJob));

        assertEquals("Slurm", GpuDashboardModel.providerLabel(extJob));
        assertEquals("K8s", GpuDashboardModel.providerLabel(new JSONObject().put("provider", "k8s")));
        assertEquals("Inspire", GpuDashboardModel.providerLabel(new JSONObject().put("provider", "inspire")));
        assertEquals("Webhook", GpuDashboardModel.providerLabel(new JSONObject().put("provider", "webhook")));
        assertEquals("Ray", GpuDashboardModel.providerLabel(new JSONObject().put("provider", "ray")));
        assertEquals("#94210 (RUNNING)", GpuDashboardModel.externalSummary(extJob));
        assertEquals(
                "#job-7 (PENDING)",
                GpuDashboardModel.externalSummary(
                        new JSONObject().put("external_id", "job-7").put("external_status", "PENDING")));

        assertTrue(GpuDashboardModel.matchesSource(extJob, GpuDashboardModel.SOURCE_ALL));
        assertFalse(GpuDashboardModel.matchesSource(extJob, GpuDashboardModel.SOURCE_LOCAL));
        assertTrue(GpuDashboardModel.matchesSource(extJob, GpuDashboardModel.SOURCE_EXTERNAL));
        assertTrue(GpuDashboardModel.matchesSource(localJob, GpuDashboardModel.SOURCE_LOCAL));
        assertFalse(GpuDashboardModel.matchesSource(localJob, GpuDashboardModel.SOURCE_EXTERNAL));
    }

    @Test
    public void partitionJobsSplitsActiveAndEndedAndFoldsEndedOnlyInAllView() throws Exception {
        JSONArray jobs = new JSONArray()
                .put(new JSONObject().put("id", "j-run").put("status", "running"))
                .put(new JSONObject().put("id", "j-q").put("status", "queued")
                        .put("execution_mode", "external_watch"))
                .put(new JSONObject().put("id", "j-ok").put("status", "completed"))
                .put(new JSONObject().put("id", "j-fail").put("status", "failed")
                        .put("execution_mode", "external_watch"));

        assertFalse(GpuDashboardModel.isEnded(jobs.getJSONObject(0)));
        assertFalse(GpuDashboardModel.isEnded(jobs.getJSONObject(1)));
        assertTrue(GpuDashboardModel.isEnded(jobs.getJSONObject(2)));
        assertTrue(GpuDashboardModel.isEnded(jobs.getJSONObject(3)));

        GpuDashboardModel.PartitionedJobs all = GpuDashboardModel.partitionJobs(
                jobs, GpuDashboardModel.SOURCE_ALL, GpuDashboardModel.CATEGORY_ALL);
        assertEquals(2, all.active.size());
        assertEquals(2, all.ended.size());
        assertEquals(4, all.total());
        assertTrue(GpuDashboardModel.shouldFoldEndedGroup(
                GpuDashboardModel.CATEGORY_ALL, all.ended.size()));
        assertFalse(GpuDashboardModel.shouldFoldEndedGroup(
                GpuDashboardModel.CATEGORY_ALL, 0));

        GpuDashboardModel.PartitionedJobs extOnly = GpuDashboardModel.partitionJobs(
                jobs, GpuDashboardModel.SOURCE_EXTERNAL, GpuDashboardModel.CATEGORY_ALL);
        assertEquals(1, extOnly.active.size());
        assertEquals("j-q", extOnly.active.get(0).getString("id"));
        assertEquals(1, extOnly.ended.size());
        assertEquals("j-fail", extOnly.ended.get(0).getString("id"));

        GpuDashboardModel.PartitionedJobs endedOnly = GpuDashboardModel.partitionJobs(
                jobs, GpuDashboardModel.SOURCE_ALL, GpuDashboardModel.CATEGORY_ENDED);
        assertEquals(0, endedOnly.active.size());
        assertEquals(2, endedOnly.ended.size());
        assertFalse(GpuDashboardModel.shouldFoldEndedGroup(
                GpuDashboardModel.CATEGORY_ENDED, endedOnly.ended.size()));

        GpuDashboardModel.PartitionedJobs activeOnly = GpuDashboardModel.partitionJobs(
                jobs, GpuDashboardModel.SOURCE_ALL, GpuDashboardModel.CATEGORY_ACTIVE);
        assertEquals(1, activeOnly.active.size());
        assertEquals("j-run", activeOnly.active.get(0).getString("id"));
        assertEquals(0, activeOnly.ended.size());
    }
}
