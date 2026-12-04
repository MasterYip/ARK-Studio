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
}
