/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

public class HomePulseModelTest {

    @Test
    public void fmtTokensFormatsCompactUnits() {
        assertEquals("0", HomePulseModel.fmtTokens(-5));
        assertEquals("0", HomePulseModel.fmtTokens(0));
        assertEquals("999", HomePulseModel.fmtTokens(999));
        assertEquals("1.0k", HomePulseModel.fmtTokens(1_000));
        assertEquals("12.5k", HomePulseModel.fmtTokens(12_450));
        assertEquals("1.4M", HomePulseModel.fmtTokens(1_420_000));
    }

    @Test
    public void seriesPaletteHasEightDistinctNonRedColorsAndWrapsSafely() {
        int[] light = new int[HomePulseModel.SERIES_COUNT];
        int[] dark = new int[HomePulseModel.SERIES_COUNT];
        for (int i = 0; i < HomePulseModel.SERIES_COUNT; i++) {
            light[i] = HomePulseModel.seriesColor(i, false);
            dark[i] = HomePulseModel.seriesColor(i, true);
            assertNotEquals(0xFFDC2626, light[i]); // No danger red
            assertNotEquals(0xFFF87171, dark[i]);  // No danger red
        }
        // Wraps modulo 8 including negative indices
        assertEquals(light[0], HomePulseModel.seriesColor(8, false));
        assertEquals(light[7], HomePulseModel.seriesColor(-1, false));
        assertEquals(dark[2], HomePulseModel.seriesColor(10, true));
    }

    @Test
    public void legacyFallbackDetectedWhenRuntimePulseAbsent() throws Exception {
        JSONObject legacyOverview = new JSONObject().put("kpis", new JSONObject());
        assertFalse(HomePulseModel.hasRuntimePulse(legacyOverview));
        assertNull(HomePulseModel.fromOverview(legacyOverview));
        assertNull(HomePulseModel.fromOverview(null));
    }

    @Test
    public void parsesFullRuntimePulseWithTokenSeriesGpuAndDevices() throws Exception {
        JSONObject pulseJson = new JSONObject()
                .put("health", "attention")
                .put("health_reason", "2 reviews waiting")
                .put("needs_breakdown", new JSONObject()
                        .put("approval", 1).put("approval_unread", 1)
                        .put("acceptance", 2).put("acceptance_unread", 1)
                        .put("decision", 1).put("decision_unread", 0)
                        .put("replies", 1).put("replies_unread", 1).put("replies_total", 2)
                        .put("assigned", 1).put("assigned_unread", 1)
                        .put("agent", 1).put("agent_unread", 1)
                        .put("unread", 5).put("total", 8))
                .put("agents", new JSONObject()
                        .put("running", 2).put("waiting", 1).put("errored", 0).put("stalled", 0).put("total", 3)
                        .put("items", new JSONArray()
                                .put(new JSONObject()
                                        .put("id", "s_1").put("title", "Train baseline").put("state", "running")
                                        .put("provider", "codex").put("color_index", 2).put("child_sessions", 3)
                                        .put("subagents_running", 1).put("bg_tasks_running", 2).put("tokens", 24000))))
                .put("token_series", new JSONObject()
                        .put("window_min", 60).put("bucket_min", 5)
                        .put("buckets", new JSONArray().put(1000).put(4000).put(2000))
                        .put("sessions", new JSONArray()
                                .put(new JSONObject()
                                        .put("id", "s_1").put("title", "Train baseline").put("color_index", 2)
                                        .put("child_sessions", 3)
                                        .put("buckets", new JSONArray().put(1000).put(3000).put(1500)))))
                .put("gpu", new JSONObject()
                        .put("configured", true).put("enabled", true).put("queue_enabled", true)
                        .put("running", 1).put("queued", 2).put("failed", 0)
                        .put("free_gpus", 3).put("total_gpus", 4)
                        .put("servers", new JSONArray()
                                .put(new JSONObject()
                                        .put("name", "gpu-box-1").put("avg_util_pct", 62.5).put("own_util_pct", 40.0)
                                        .put("slots", new JSONArray()
                                                .put(new JSONObject().put("index", 0).put("util_pct", 88).put("ours", true))
                                                .put(new JSONObject().put("index", 1).put("util_pct", 2).put("mem_pct", 5)))))
                        .put("items", new JSONArray()
                                .put(new JSONObject()
                                        .put("id", "j_1").put("name", "eval-run").put("state", "running")
                                        .put("server_name", "gpu-box-1").put("gpus", 1).put("task_ref", "T-42"))))
                .put("devices", new JSONObject()
                        .put("online", 2).put("stale", 1).put("offline", 0).put("workers", 1).put("total", 3)
                        .put("items", new JSONArray()
                                .put(new JSONObject()
                                        .put("id", "h_1").put("label", "lab-node").put("kind", "gpu-server")
                                        .put("state", "online").put("cpu_pct", 34.0).put("ram_pct", 58.0)
                                        .put("running_jobs", 1))));

        JSONObject overview = new JSONObject().put("runtime_pulse", pulseJson);
        assertTrue(HomePulseModel.hasRuntimePulse(overview));

        HomePulseModel model = HomePulseModel.fromOverview(overview);
        assertNotNull(model);
        assertEquals(HomePulseModel.Health.ATTENTION, model.health);
        assertTrue(model.hasActiveRuntime());

        // Needs breakdown
        assertEquals(1, model.needs.approval);
        assertEquals(2, model.needs.acceptance);
        assertEquals(5, model.needs.unread);
        assertEquals(8, model.needs.total);

        // Agents + child_sessions + color_index
        assertEquals(2, model.agents.running);
        assertEquals(1, model.agents.items.size());
        assertEquals(2, model.agents.items.get(0).colorIndex);
        assertEquals(3, model.agents.items.get(0).childSessions);
        assertEquals(1, model.agents.items.get(0).subagentsRunning);
        assertEquals(2, model.agents.items.get(0).bgTasksRunning);

        // Token series
        assertEquals(60, model.tokenSeries.windowMin);
        assertEquals(7000L, model.tokenSeries.totalInWindow());
        assertEquals(4000L, model.tokenSeries.peakBucket());
        assertEquals(1, model.tokenSeries.sessions.size());
        assertEquals(5500L, model.tokenSeries.sessions.get(0).tokens1h);
        assertEquals(3, model.tokenSeries.sessions.get(0).childSessions);

        // GPU
        assertTrue(model.gpu.configured);
        assertEquals(Integer.valueOf(3), model.gpu.freeGpus);
        assertEquals(Integer.valueOf(4), model.gpu.totalGpus);
        assertEquals(1, model.gpu.servers.size());
        assertEquals(2, model.gpu.servers.get(0).slots.size());
        assertTrue(model.gpu.servers.get(0).slots.get(0).ours);
        assertTrue(model.gpu.servers.get(0).slots.get(1).free);
        assertEquals("T-42", model.gpu.items.get(0).taskRef);

        // Devices
        assertEquals(2, model.devices.online);
        assertEquals(1, model.devices.stale);
        assertEquals("lab-node", model.devices.items.get(0).label);
        assertEquals(Double.valueOf(34.0), model.devices.items.get(0).cpuPct);

        // Compact cache round-trip
        JSONObject cached = model.toCompactCacheJson();
        HomePulseModel restored = HomePulseModel.parse(cached);
        assertNotNull(restored);
        assertEquals(model.health, restored.health);
        assertEquals(model.needs.unread, restored.needs.unread);
        assertEquals(model.agents.running, restored.agents.running);
        assertEquals(model.gpu.running, restored.gpu.running);
        assertEquals(model.devices.online, restored.devices.online);
    }

    @Test
    public void aggregateAllKeepsProjectScopeForCrossProjectSessionRoutes() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray().put(
                new JSONObject().put("id", "proj-b").put("name", "Project B")
                        .put("pulse", new JSONObject()
                                .put("agents", new JSONObject().put("running", 1).put("total", 1)
                                        .put("items", new JSONArray().put(new JSONObject()
                                                .put("id", "session-b").put("title", "Shared title")
                                                .put("state", "running")))))));

        HomePulseModel model = HomePulseModel.aggregateAll(board, null, "");
        assertNotNull(model);
        assertEquals(1, model.agents.items.size());
        assertEquals("proj-b", model.agents.items.get(0).projectId);
    }

    @Test
    public void aggregateAllPreservesEachProjectScopeAfterMergingPulses() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "proj-a").put("pulse", new JSONObject()
                        .put("agents", new JSONObject().put("running", 1).put("total", 1)
                                .put("items", new JSONArray().put(new JSONObject()
                                        .put("id", "session-a").put("title", "A").put("state", "running"))))))
                .put(new JSONObject().put("id", "proj-b").put("pulse", new JSONObject()
                        .put("agents", new JSONObject().put("running", 1).put("total", 1)
                                .put("items", new JSONArray().put(new JSONObject()
                                        .put("id", "session-b").put("title", "B").put("state", "running")))))));

        HomePulseModel model = HomePulseModel.aggregateAll(board, null, "");
        assertNotNull(model);
        assertEquals(2, model.agents.items.size());
        assertEquals("proj-a", model.agents.items.get(0).projectId);
        assertEquals("proj-b", model.agents.items.get(1).projectId);
    }

    @Test
    public void reconcilesNeedsBreakdownWithLiveClientEntries() throws Exception {
        HomePulseModel.NeedsBreakdown base = HomePulseModel.NeedsBreakdown.parse(
                new JSONObject().put("agent", 2).put("agent_unread", 2).put("blocked", 1).put("overdue", 3));

        List<JSONObject> live = Arrays.asList(
                new JSONObject().put("uid", "T-1").put("type", "task").put("review_kind", "approval").put("new", true),
                new JSONObject().put("uid", "T-2").put("type", "task").put("review_kind", "acceptance").put("new", false),
                new JSONObject().put("uid", "D-1").put("type", "decision").put("new", true),
                new JSONObject().put("uid", "T-3").put("_center_kind", "reply").put("new", true),
                new JSONObject().put("uid", "T-4").put("_center_kind", "assigned").put("new", false));

        // Before live sessions load, preserves server agent count
        HomePulseModel.NeedsBreakdown preSessions = base.reconcile(live, false);
        assertEquals(1, preSessions.approval);
        assertEquals(1, preSessions.approvalUnread);
        assertEquals(1, preSessions.acceptance);
        assertEquals(0, preSessions.acceptanceUnread);
        assertEquals(1, preSessions.decision);
        assertEquals(1, preSessions.decisionUnread);
        assertEquals(1, preSessions.repliesUnread);
        assertEquals(1, preSessions.assigned);
        assertEquals(0, preSessions.assignedUnread);
        assertEquals(2, preSessions.agent);
        assertEquals(7, preSessions.total);
        assertEquals(5, preSessions.unread);
        assertEquals(1, preSessions.blocked);
        assertEquals(3, preSessions.overdue);

        // Once live sessions are loaded (empty here), agent count reconciles to 0
        HomePulseModel.NeedsBreakdown withSessions = base.reconcile(live, true);
        assertEquals(0, withSessions.agent);
        assertEquals(5, withSessions.total);
        assertEquals(3, withSessions.unread);

        // Idle pulse has no active runtime
        HomePulseModel idle = HomePulseModel.parse(new JSONObject().put("health", "idle"));
        assertNotNull(idle);
        assertFalse(idle.hasActiveRuntime());
        assertEquals(0, idle.needs.reconcile(Collections.emptyList(), true).total);
    }

    @Test
    public void aggregateAllMergesNeedsAgentsTokensAndDeduplicatesGpusAndDevices() throws Exception {
        JSONObject p1Pulse = new JSONObject()
                .put("health", "attention")
                .put("needs_breakdown", new JSONObject()
                        .put("approval", 1).put("approval_unread", 1)
                        .put("acceptance", 2).put("acceptance_unread", 0)
                        .put("decision", 1).put("decision_unread", 1)
                        .put("agent", 1).put("agent_unread", 1)
                        .put("total", 5).put("unread", 3))
                .put("agents", new JSONObject()
                        .put("running", 1).put("waiting", 1).put("total", 2)
                        .put("items", new JSONArray()
                                .put(new JSONObject().put("id", "s1").put("title", "Agent A").put("state", "running").put("tokens", 1000))
                                .put(new JSONObject().put("id", "s2").put("title", "Agent B").put("state", "waiting").put("tokens", 500))))
                .put("token_series", new JSONObject()
                        .put("window_min", 60).put("bucket_min", 5)
                        .put("buckets", new JSONArray().put(100).put(200))
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "s1").put("title", "Agent A").put("tokens_1h", 300).put("buckets", new JSONArray().put(100).put(200)))))
                .put("gpu", new JSONObject()
                        .put("configured", true).put("enabled", true).put("running", 1)
                        .put("servers", new JSONArray().put(new JSONObject()
                                .put("name", "qz_server").put("total_gpus", 2)
                                .put("slots", new JSONArray()
                                        .put(new JSONObject().put("index", 0).put("ours", true).put("free", false).put("util_pct", 80).put("own_util_pct", 80).put("tasks", new JSONArray().put("T-1")))
                                        .put(new JSONObject().put("index", 1).put("ours", false).put("free", true).put("util_pct", 0)))))
                        .put("items", new JSONArray().put(new JSONObject().put("id", "j1").put("name", "train1").put("state", "running").put("server", "qz_server"))))
                .put("devices", new JSONObject()
                        .put("online", 1).put("workers", 1).put("total", 1)
                        .put("items", new JSONArray().put(new JSONObject().put("id", "host-1").put("label", "qz_server").put("kind", "worker").put("state", "online").put("running_jobs", 1))));

        JSONObject p2Pulse = new JSONObject()
                .put("health", "alert")
                .put("needs_breakdown", new JSONObject()
                        .put("acceptance", 3).put("acceptance_unread", 2)
                        .put("total", 3).put("unread", 2))
                .put("agents", new JSONObject()
                        .put("running", 0).put("errored", 1).put("total", 1)
                        .put("items", new JSONArray()
                                .put(new JSONObject().put("id", "s3").put("title", "Agent C").put("state", "error").put("tokens", 200))))
                .put("token_series", new JSONObject()
                        .put("window_min", 60).put("bucket_min", 5)
                        .put("buckets", new JSONArray().put(50).put(75))
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "s3").put("title", "Agent C").put("tokens_1h", 125).put("buckets", new JSONArray().put(50).put(75)))))
                .put("gpu", new JSONObject()
                        .put("configured", true).put("enabled", true).put("queued", 1)
                        .put("servers", new JSONArray().put(new JSONObject()
                                .put("name", "qz_server").put("total_gpus", 2)
                                .put("slots", new JSONArray()
                                        .put(new JSONObject().put("index", 0).put("ours", false).put("free", false).put("util_pct", 80))
                                        .put(new JSONObject().put("index", 1).put("ours", true).put("free", false).put("util_pct", 60).put("own_util_pct", 60).put("tasks", new JSONArray().put("T-2"))))))
                        .put("items", new JSONArray().put(new JSONObject().put("id", "j2").put("name", "eval2").put("state", "queued").put("server", "qz_server"))))
                .put("devices", new JSONObject()
                        .put("online", 1).put("workers", 1).put("total", 1)
                        .put("items", new JSONArray().put(new JSONObject().put("id", "host-1").put("label", "qz_server").put("kind", "worker").put("state", "online").put("running_jobs", 2))));

        JSONObject p3FallbackNoPulse = new JSONObject()
                .put("id", "p3").put("name", "LegacyProj")
                .put("groups", new JSONObject()
                        .put("decision", new JSONArray().put(new JSONObject().put("uid", "D-9").put("new", true)))
                        .put("session", new JSONArray().put(new JSONObject().put("id", "s4").put("title", "Waiter").put("state", "waiting").put("new", true))));

        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "p1").put("name", "P1").put("pulse", p1Pulse))
                .put(new JSONObject().put("id", "p2").put("name", "P2").put("pulse", p2Pulse))
                .put(p3FallbackNoPulse));

        HomePulseModel agg = HomePulseModel.aggregateAll(board, null, "p1");
        assertNotNull(agg);
        assertEquals(HomePulseModel.Health.ALERT, agg.health);
        // Needs: p1(5/3) + p2(3/2) + p3(2/2) = 10 total, 7 unread
        assertEquals(10, agg.needs.total);
        assertEquals(7, agg.needs.unread);
        assertEquals(5, agg.needs.acceptance);
        assertEquals(2, agg.needs.decision);
        assertEquals(2, agg.needs.agent);
        // Agents: s1(running), s2(waiting), s3(error), s4(waiting)
        assertEquals(4, agg.agents.total);
        assertEquals(1, agg.agents.running);
        assertEquals(2, agg.agents.waiting);
        assertEquals(1, agg.agents.errored);
        // Token buckets summed element-wise: [150, 275]
        assertEquals(2, agg.tokenSeries.buckets.length);
        assertEquals(150L, agg.tokenSeries.buckets[0]);
        assertEquals(275L, agg.tokenSeries.buckets[1]);
        // GPU physical server deduplicated (1 server, 2 GPUs total, both ours across p1+p2, 0 free)
        assertEquals(1, agg.gpu.servers.size());
        assertEquals(Integer.valueOf(2), agg.gpu.totalGpus);
        assertEquals(2, agg.gpu.oursGpus);
        assertEquals(Integer.valueOf(0), agg.gpu.freeGpus);
        assertEquals(1, agg.gpu.running);
        assertEquals(1, agg.gpu.queued);
        // Device deduplicated (1 physical host, runningJobs summed = 3)
        assertEquals(1, agg.devices.total);
        assertEquals(1, agg.devices.online);
        assertEquals(3, agg.devices.items.get(0).runningJobs);
    }

    @Test
    public void downsampleBucketsPreservesTotalAndUsesExactDivisorsForT0332Windows() {
        int[][] cases = {
                {12, 12},   // legacy 1h
                {14, 14},   // legacy 7d
                {60, 15},   // T-0332 1h (1m -> 4m)
                {72, 18},   // T-0332 6h (5m -> 20m)
                {96, 16},   // T-0332 24h (15m -> 90m)
                {84, 14},   // T-0332 7d (2h -> 12h)
                {120, 15},  // T-0332 30d (6h -> 48h)
        };
        for (int[] c : cases) {
            int rawLen = c[0];
            int expectedCells = c[1];
            long[] raw = new long[rawLen];
            long rawSum = 0L;
            for (int i = 0; i < rawLen; i++) {
                raw[i] = (i + 1) * 10L;
                rawSum += raw[i];
            }
            long[] down = HomePulseModel.downsampleBuckets(raw, 18);
            assertEquals("rawLen=" + rawLen, expectedCells, down.length);
            long downSum = 0L;
            for (long v : down) downSum += v;
            assertEquals("sum mismatch for rawLen=" + rawLen, rawSum, downSum);
        }
    }

    @Test
    public void gpuServerOwnShareFallsBackToOursSlotsAndPreservesMixedCrossProjectAggregation() throws Exception {
        // 1. Remote 8-GPU server (H20-96-2) where 2 slots are marked ours=true by queue allocation
        //    but process-level ARK_GPU_JOB_ID attribution returned own_util_pct=0, own_mem_pct=0.
        JSONArray h20Slots = new JSONArray();
        for (int i = 0; i < 8; i++) {
            boolean ours = i < 2;
            h20Slots.put(new JSONObject()
                    .put("index", i)
                    .put("ours", ours)
                    .put("state", ours ? "ours" : "busy")
                    .put("util_pct", ours ? 80 : 60)
                    .put("own_util_pct", 0)
                    .put("mem_pct", ours ? 90 : 78)
                    .put("own_mem_pct", 0));
        }
        JSONObject h20Raw = new JSONObject()
                .put("name", "H20-96-2")
                .put("occupied_by_us", true)
                .put("ours_gpus", 2)
                .put("total_gpus", 8)
                .put("avg_util_pct", 65)
                .put("own_util_pct", 0)
                .put("avg_mem_pct", 81)
                .put("own_mem_pct", 0)
                .put("slots", h20Slots);

        HomePulseModel.GpuServer h20 = HomePulseModel.GpuServer.parse(h20Raw);
        assertEquals(80.0, h20.slots.get(0).ownUtilPct, 0.01);
        assertEquals(90.0, h20.slots.get(0).ownMemPct, 0.01);
        assertEquals(0.0, h20.slots.get(2).ownUtilPct, 0.01);
        assertEquals(0.0, h20.slots.get(2).ownMemPct, 0.01);
        assertEquals(20.0, h20.ownUtilPct, 0.01); // (80 + 80) / 8
        assertEquals(22.5, h20.ownMemPct, 0.01);  // (90 + 90) / 8

        // 2. Non-ours server must stay strictly 0.0 own share (no false blue highlight)
        JSONObject foreignRaw = new JSONObject()
                .put("name", "H20-other")
                .put("occupied_by_us", false)
                .put("ours_gpus", 0)
                .put("total_gpus", 2)
                .put("avg_util_pct", 70)
                .put("avg_mem_pct", 60)
                .put("slots", new JSONArray()
                        .put(new JSONObject().put("index", 0).put("ours", false).put("util_pct", 70).put("mem_pct", 60))
                        .put(new JSONObject().put("index", 1).put("ours", false).put("util_pct", 70).put("mem_pct", 60)));
        HomePulseModel.GpuServer foreign = HomePulseModel.GpuServer.parse(foreignRaw);
        assertEquals(0.0, foreign.ownUtilPct, 0.01);
        assertEquals(0.0, foreign.ownMemPct, 0.01);

        // 3. Summary-only server (no slots array) estimates proportionally from ours_gpus / total_gpus
        JSONObject summaryOnlyRaw = new JSONObject()
                .put("name", "H20-96-3")
                .put("occupied_by_us", true)
                .put("ours_gpus", 2)
                .put("total_gpus", 8)
                .put("avg_util_pct", 40)
                .put("own_util_pct", 0)
                .put("avg_mem_pct", 80)
                .put("own_mem_pct", 0);
        HomePulseModel.GpuServer summaryOnly = HomePulseModel.GpuServer.parse(summaryOnlyRaw);
        assertEquals(10.0, summaryOnly.ownUtilPct, 0.01);
        assertEquals(20.0, summaryOnly.ownMemPct, 0.01);

        // 4. Cross-project aggregateAll mixing slots (Project 1, ours=false) + summary-only (Project 2, own>0)
        JSONObject p1Pulse = new JSONObject().put("gpu", new JSONObject()
                .put("configured", true).put("enabled", true)
                .put("servers", new JSONArray().put(new JSONObject()
                        .put("name", "H20-96-3").put("total_gpus", 4)
                        .put("avg_util_pct", 50).put("avg_mem_pct", 60)
                        .put("slots", new JSONArray()
                                .put(new JSONObject().put("index", 0).put("ours", false).put("util_pct", 50).put("mem_pct", 60))
                                .put(new JSONObject().put("index", 1).put("ours", false).put("util_pct", 50).put("mem_pct", 60))
                                .put(new JSONObject().put("index", 2).put("ours", false).put("util_pct", 50).put("mem_pct", 60))
                                .put(new JSONObject().put("index", 3).put("ours", false).put("util_pct", 50).put("mem_pct", 60))))));
        JSONObject p2Pulse = new JSONObject().put("gpu", new JSONObject()
                .put("configured", true).put("enabled", true)
                .put("servers", new JSONArray().put(new JSONObject()
                        .put("name", "H20-96-3").put("occupied_by_us", true).put("ours_gpus", 1).put("total_gpus", 4)
                        .put("avg_util_pct", 50).put("own_util_pct", 25)
                        .put("avg_mem_pct", 60).put("own_mem_pct", 30))));
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "p1").put("name", "P1").put("pulse", p1Pulse))
                .put(new JSONObject().put("id", "p2").put("name", "P2").put("pulse", p2Pulse)));
        HomePulseModel agg = HomePulseModel.aggregateAll(board, null, "p1");
        assertNotNull(agg);
        assertEquals(1, agg.gpu.servers.size());
        assertEquals(25.0, agg.gpu.servers.get(0).ownUtilPct, 0.01);
        assertEquals(30.0, agg.gpu.servers.get(0).ownMemPct, 0.01);

        // 5. Ui.visibleOwnedBarWeight minimum visibility guard
        assertEquals(0.0f, com.masteryip.arkstudio.ui.Ui.visibleOwnedBarWeight(64, 0), 0.01f);
        assertEquals(2.0f, com.masteryip.arkstudio.ui.Ui.visibleOwnedBarWeight(64, 0.5), 0.01f);
        assertEquals(1.2f, com.masteryip.arkstudio.ui.Ui.visibleOwnedBarWeight(1.2, 0.5), 0.01f);
        assertEquals(20.0f, com.masteryip.arkstudio.ui.Ui.visibleOwnedBarWeight(64, 20), 0.01f);
    }

    @Test
    public void aggregateAllPrefersTopLevelBoardTokenSeriesIncludingHistoricalOnlyProjects() throws Exception {
        JSONObject topTs = new JSONObject()
                .put("window_label", "7d")
                .put("window_min", 10080)
                .put("bucket_min", 120)
                .put("session_count", 2)
                .put("running_count", 1)
                .put("buckets", new JSONArray().put(4_000_000L).put(1_000_000L))
                .put("sessions", new JSONArray()
                        .put(new JSONObject().put("id", "s-hist-proj").put("title", "IntactMimic Hist")
                                .put("state", "done").put("tokens_1h", 4_000_000L)
                                .put("buckets", new JSONArray().put(4_000_000L).put(0L)))
                        .put(new JSONObject().put("id", "s-live-proj").put("title", "Live Runner")
                                .put("state", "running").put("tokens_1h", 1_000_000L)
                                .put("buckets", new JSONArray().put(0L).put(1_000_000L))));
        JSONObject p1Pulse = new JSONObject()
                .put("health", "healthy")
                .put("agents", new JSONObject().put("running", 1).put("total", 1))
                .put("token_series", new JSONObject()
                        .put("window_min", 10080).put("bucket_min", 120)
                        .put("buckets", new JSONArray().put(0L).put(1_000_000L))
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "s-live-proj").put("title", "Live Runner")
                                        .put("state", "running").put("tokens_1h", 1_000_000L)
                                        .put("buckets", new JSONArray().put(0L).put(1_000_000L)))));
        JSONObject board = new JSONObject()
                .put("token_series", topTs)
                .put("projects", new JSONArray()
                        .put(new JSONObject().put("id", "p1").put("name", "P1").put("pulse", p1Pulse)));

        HomePulseModel agg = HomePulseModel.aggregateAll(board, null, "p1");
        assertNotNull(agg);
        assertEquals(10080, agg.tokenSeries.windowMin);
        assertEquals(5_000_000L, agg.tokenSeries.totalInWindow());
        assertEquals(2, agg.tokenSeries.sessionCount);
        assertEquals(1, agg.tokenSeries.runningCount);
        assertEquals("s-hist-proj", agg.tokenSeries.sessions.get(0).id);

        // Even when projects[] is empty (0 running & 0 unread), top-level historical token_series still renders.
        JSONObject histOnlyBoard = new JSONObject()
                .put("token_series", topTs)
                .put("projects", new JSONArray());
        HomePulseModel histAgg = HomePulseModel.aggregateAll(histOnlyBoard, null, "p1");
        assertNotNull(histAgg);
        assertEquals(5_000_000L, histAgg.tokenSeries.totalInWindow());
        assertEquals(2, histAgg.tokenSeries.sessions.size());
    }

    @Test
    public void aggregateAllLegacyFallbackPreventsCrossWindowAliasing() throws Exception {
        // Stale cached overview for p1 at 6h (360 min) must not corrupt 7d (10080 min) board buckets.
        JSONObject staleOverview = new JSONObject().put("runtime_pulse", new JSONObject()
                .put("health", "healthy")
                .put("token_series", new JSONObject()
                        .put("window_min", 360).put("bucket_min", 5)
                        .put("buckets", new JSONArray().put(999_000L).put(999_000L))));
        JSONObject p1Board7d = new JSONObject()
                .put("health", "healthy")
                .put("token_series", new JSONObject()
                        .put("window_min", 10080).put("bucket_min", 120)
                        .put("buckets", new JSONArray().put(100L).put(200L).put(300L)));
        JSONObject p2Board7d = new JSONObject()
                .put("health", "healthy")
                .put("token_series", new JSONObject()
                        .put("window_min", 10080).put("bucket_min", 120)
                        .put("buckets", new JSONArray().put(10L).put(20L).put(30L)));
        JSONObject legacyBoard = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "p1").put("name", "P1").put("pulse", p1Board7d))
                .put(new JSONObject().put("id", "p2").put("name", "P2").put("pulse", p2Board7d)));

        HomePulseModel agg = HomePulseModel.aggregateAll(legacyBoard, staleOverview, "p1");
        assertNotNull(agg);
        assertEquals(10080, agg.tokenSeries.windowMin);
        assertEquals(3, agg.tokenSeries.buckets.length);
        assertEquals(110L, agg.tokenSeries.buckets[0]);
        assertEquals(220L, agg.tokenSeries.buckets[1]);
        assertEquals(330L, agg.tokenSeries.buckets[2]);
    }
}
