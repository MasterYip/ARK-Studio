/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertTrue;

import java.util.List;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

/** Unit tests for {@link BoardWidgetModel} R3 sizing, telemetry/action snapshots, monotone spline, and {@link UnreadBadges#launcherBadgeCount}. */
public class BoardWidgetModelTest {

    @Test
    public void choosesResponsiveLayoutAcrossAllGridSizes() {
        // 4x1 / 2x1 short horizontal strips
        assertEquals(BoardWidgetModel.LayoutMode.STRIP, BoardWidgetModel.chooseLayout(280, 60));
        assertEquals(BoardWidgetModel.LayoutMode.STRIP, BoardWidgetModel.chooseLayout(140, 72));
        // 1x4 / 1x3 narrow vertical columns
        assertEquals(BoardWidgetModel.LayoutMode.COLUMN, BoardWidgetModel.chooseLayout(72, 260));
        assertEquals(BoardWidgetModel.LayoutMode.COLUMN, BoardWidgetModel.chooseLayout(110, 180));
        // 2x2 / 2x3 compact square/small grid
        assertEquals(BoardWidgetModel.LayoutMode.COMPACT_2X2, BoardWidgetModel.chooseLayout(160, 140));
        assertEquals(BoardWidgetModel.LayoutMode.COMPACT_2X2, BoardWidgetModel.chooseLayout(180, 220));
        // 4x2 medium card
        assertEquals(BoardWidgetModel.LayoutMode.MEDIUM_4X2, BoardWidgetModel.chooseLayout(280, 140));
        assertEquals(BoardWidgetModel.LayoutMode.MEDIUM_4X2, BoardWidgetModel.chooseLayout(0, 0));
        // 4x3 / 4x4+ large full board
        assertEquals(BoardWidgetModel.LayoutMode.LARGE_FULL, BoardWidgetModel.chooseLayout(280, 240));
        assertEquals(BoardWidgetModel.LayoutMode.LARGE_FULL, BoardWidgetModel.chooseLayout(340, 320));
    }

    @Test
    public void snapshotFromPulseAndBoardRoundTripsFullR3TelemetryCleanly() throws Exception {
        JSONArray buckets60 = new JSONArray();
        for (int i = 0; i < 60; i++) buckets60.put((i + 1) * 100);

        JSONObject pulseJson = new JSONObject()
                .put("health", "attention")
                .put("needs_breakdown", new JSONObject()
                        .put("total", 6).put("unread", 3)
                        .put("approval", 3).put("acceptance", 2).put("decision", 1))
                .put("token_series", new JSONObject()
                        .put("window_min", 60).put("bucket_min", 1)
                        .put("buckets", buckets60)
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "s1").put("title", "APK Dev")
                                        .put("state", "running").put("tokens_1h", 86000)
                                        .put("buckets", buckets60))))
                .put("agents", new JSONObject()
                        .put("running", 2).put("waiting", 1).put("errored", 0).put("total", 3)
                        .put("items", new JSONArray()
                                .put(new JSONObject().put("id", "s1").put("title", "APK Dev")
                                        .put("state", "running").put("provider", "antigravity").put("tokens", 86000))
                                .put(new JSONObject().put("id", "s2").put("title", "Web Parity")
                                        .put("state", "working").put("provider", "claude").put("tokens", 42000))
                                .put(new JSONObject().put("id", "s3").put("title", "Paused Task")
                                        .put("state", "waiting").put("provider", "claude").put("tokens", 12000))))
                .put("gpu", new JSONObject().put("configured", true).put("running", 1).put("queued", 2)
                        .put("free_gpus", 1).put("total_gpus", 4).put("ours_gpus", 2)
                        .put("avg_util_pct", 78.0).put("avg_mem_pct", 64.0)
                        .put("servers", new JSONArray().put(new JSONObject()
                                .put("name", "gpu-node-3").put("total_gpus", 4).put("occupied_by_us", true)
                                .put("slots", new JSONArray()
                                        .put(new JSONObject().put("index", 0).put("util_pct", 92).put("free", false).put("ours", true))
                                        .put(new JSONObject().put("index", 1).put("util_pct", 78).put("free", false).put("ours", true))
                                        .put(new JSONObject().put("index", 2).put("util_pct", 2).put("free", true))
                                        .put(new JSONObject().put("index", 3).put("util_pct", 41).put("free", false))))))
                .put("devices", new JSONObject().put("online", 3).put("total", 3)
                        .put("items", new JSONArray()
                                .put(new JSONObject().put("label", "gpu-node-3").put("state", "online").put("running_jobs", 2))
                                .put(new JSONObject().put("label", "MacBook").put("state", "online").put("running_jobs", 0))));

        JSONObject boardJson = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "p1").put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject().put("uid", "F-0040").put("title", "Demo Board R3")
                                                .put("review_kind", "acceptance").put("new", true))
                                        .put(new JSONObject().put("uid", "T-0336").put("title", "内置助手引导")
                                                .put("review_kind", "approval").put("new", false)))
                                .put("decision", new JSONArray()
                                        .put(new JSONObject().put("uid", "D-0145").put("title", "暗色配色")
                                                .put("new", true))))));

        HomePulseModel pulse = HomePulseModel.parse(pulseJson);
        BoardWidgetModel.Snapshot snap = BoardWidgetModel.Snapshot.fromPulse(
                pulse, boardJson, "所有工程", 1700000000000L);
        BoardWidgetModel.Snapshot restored = BoardWidgetModel.Snapshot.fromJson(snap.toJson());

        assertNotNull(restored);
        assertTrue(restored.signedIn);
        assertEquals("所有工程", restored.scopeLabel);
        assertEquals("attention", restored.health);
        assertEquals(6, restored.needsTotal);
        assertEquals(3, restored.needsUnread);
        assertEquals(3, restored.needsApproval);
        assertEquals(2, restored.needsAcceptance);
        assertEquals(1, restored.needsDecision);
        assertEquals(2, restored.agentsRunning);
        assertEquals("1/4", restored.gpuValue);
        assertEquals("gpu-node-3", restored.gpuServerName);
        assertEquals(78, restored.gpuUtilPct);
        assertEquals(64, restored.gpuMemPct);
        assertEquals(4, restored.gpuSlots.size());
        assertTrue(restored.gpuSlots.get(0).ours);
        assertTrue(restored.gpuSlots.get(2).free);
        assertEquals(15, restored.tokenBuckets.length);
        assertEquals(2, restored.topDevices.size());
        assertEquals(2, restored.topAgents.size());
        assertEquals("AGY", BoardWidgetModel.shortProviderTag(restored.topAgents.get(0).provider));
        assertEquals("CLD", BoardWidgetModel.shortProviderTag(restored.topAgents.get(1).provider));
        assertEquals(3, restored.topActions.size());
        // Unread actions are prioritized before read ones
        assertTrue(restored.topActions.get(0).unread);
        assertTrue(restored.topActions.get(1).unread);
        assertEquals("acceptance", restored.topActions.get(0).kind);
        assertEquals("decision", restored.topActions.get(1).kind);
        assertEquals("p1", restored.topActions.get(0).projectId);
        assertEquals("ARK_Develop", restored.topActions.get(0).projectName);
        assertEquals("unit", restored.topActions.get(0).targetType);
        assertEquals(1, restored.gpuServers.size());
        assertEquals("gpu-node-3", restored.gpuServers.get(0).name);
        assertEquals(4, restored.gpuServers.get(0).slots.size());
    }

    @Test
    public void actionQueueDeduplicatesSameUnitAndPreservesDeepLinkRouting() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "prj_a").put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject().put("uid", "F-0039").put("title", "APK 交付")
                                                .put("type", "artifact").put("review_kind", "acceptance").put("new", false))
                                        .put(new JSONObject().put("uid", "RG-38").put("title", "第七批验收")
                                                .put("kind", "review_group").put("new", true)))
                                .put("reply", new JSONArray()
                                        .put(new JSONObject().put("uid", "F-0039").put("title", "APK 交付")
                                                .put("type", "artifact").put("new", true))))));
        BoardWidgetModel.Snapshot snap = BoardWidgetModel.Snapshot.fromPulse(null, board, "所有工程", 1L);
        BoardWidgetModel.Snapshot restored = BoardWidgetModel.Snapshot.fromJson(snap.toJson());
        assertNotNull(restored);
        // F-0039 appears once (deduplicated) and promoted to unread=true because reply group is unread
        assertEquals(2, restored.topActions.size());
        assertTrue(restored.topActions.get(0).unread);
        assertTrue(restored.topActions.get(1).unread);
        BoardWidgetModel.ActionRow f39 = "F-0039".equals(restored.topActions.get(0).uid)
                ? restored.topActions.get(0) : restored.topActions.get(1);
        BoardWidgetModel.ActionRow rg38 = "RG-38".equals(restored.topActions.get(0).uid)
                ? restored.topActions.get(0) : restored.topActions.get(1);
        assertEquals("prj_a", f39.projectId);
        assertEquals("ARK_Develop", f39.projectName);
        assertEquals("unit", f39.targetType);
        assertEquals("artifact", f39.unitType);
        assertEquals("review_group", rg38.targetType);
    }

    @Test
    public void multiServerGpuAndAdaptiveCurveCanvasStayProportional() throws Exception {
        JSONArray srvs = new JSONArray();
        // Idle server listed first in JSON, busy ours server second -> should sort ours/busy first
        srvs.put(new JSONObject().put("name", "A100-idle").put("total_gpus", 4).put("free_gpus", 4)
                .put("occupied_by_us", false)
                .put("slots", new JSONArray()
                        .put(new JSONObject().put("index", 0).put("util_pct", 0).put("free", true))
                        .put(new JSONObject().put("index", 1).put("util_pct", 0).put("free", true))));
        JSONArray eightSlots = new JSONArray();
        for (int i = 0; i < 8; i++) {
            eightSlots.put(new JSONObject().put("index", i).put("util_pct", 80).put("free", i >= 6).put("ours", i < 2));
        }
        srvs.put(new JSONObject().put("name", "H100-cluster-1").put("total_gpus", 8).put("free_gpus", 2)
                .put("ours_gpus", 2).put("occupied_by_us", true).put("avg_util_pct", 74.0).put("avg_mem_pct", 68.0)
                .put("slots", eightSlots));
        JSONArray agents = new JSONArray();
        for (int i = 0; i < 8; i++) {
            agents.put(new JSONObject().put("id", "s" + i).put("title", "Agent " + i)
                    .put("state", i < 2 ? "running" : "working").put("provider", "antigravity").put("tokens", 10000L * (i + 1)));
        }
        agents.put(new JSONObject().put("id", "s-err").put("title", "Failed Agent")
                .put("state", "errored").put("provider", "antigravity").put("tokens", 5000L));
        JSONObject pulseJson = new JSONObject()
                .put("health", "healthy")
                .put("agents", new JSONObject().put("running", 8).put("waiting", 0).put("errored", 1).put("total", 9).put("items", agents))
                .put("gpu", new JSONObject().put("configured", true).put("free_gpus", 6).put("total_gpus", 12)
                        .put("ours_gpus", 2).put("servers", srvs));

        HomePulseModel pulse = HomePulseModel.parse(pulseJson);
        BoardWidgetModel.Snapshot snap = BoardWidgetModel.Snapshot.fromPulse(pulse, null, "所有工程", 1700000000000L);
        BoardWidgetModel.Snapshot restored = BoardWidgetModel.Snapshot.fromJson(snap.toJson());
        assertNotNull(restored);
        assertEquals(2, restored.gpuServers.size());
        assertEquals("H100-cluster-1", restored.gpuServers.get(0).name);
        assertEquals(8, restored.gpuServers.get(0).slots.size());
        assertEquals("A100-idle", restored.gpuServers.get(1).name);
        assertEquals(8, restored.topAgents.size());

        // Tall HarmonyOS portrait 4x2 widget (maxHeight=228dp) yields a proportional tall curve canvas
        int[] tallDims = BoardWidgetModel.computeCurveCanvasDp(340, 160, 228, BoardWidgetModel.LayoutMode.MEDIUM_4X2);
        assertEquals(142, tallDims[0]);
        assertEquals(106, tallDims[1]);
        // Aspect ratio is ~1.34 (not 3.35 like old 154x46!), preventing vertical stretching
        assertTrue(tallDims[1] >= 90);
    }

    @Test
    public void monotoneTangentsPreventOvershootAtLocalExtremaAndFlatRegions() {
        float[] xs = {0f, 10f, 20f, 30f, 40f};
        float[] ys = {100f, 20f, 20f, 80f, 10f};
        float[] t = BoardWidgetModel.computeMonotoneTangents(xs, ys);
        assertEquals(5, t.length);
        // Flat segment [1..2] must enforce zero tangent at both endpoints
        assertEquals(0f, t[1], 1e-4f);
        assertEquals(0f, t[2], 1e-4f);
        // Local extremum at index 3 (down then up) must have zero tangent
        assertEquals(0f, t[3], 1e-4f);

        // Mode cycling wraps cleanly
        assertEquals(1, BoardWidgetModel.nextMode(0, 3));
        assertEquals(2, BoardWidgetModel.nextMode(1, 3));
        assertEquals(0, BoardWidgetModel.nextMode(2, 3));
        assertEquals(0, BoardWidgetModel.clampMode(-3, 3));

        // Unread badge formatting caps at 99+ and hides <= 0
        assertEquals("", BoardWidgetModel.formatUnreadBadge(0));
        assertEquals("", BoardWidgetModel.formatUnreadBadge(-2));
        assertEquals("7", BoardWidgetModel.formatUnreadBadge(7));
        assertEquals("99", BoardWidgetModel.formatUnreadBadge(99));
        assertEquals("99+", BoardWidgetModel.formatUnreadBadge(120));

        BoardWidgetModel.Snapshot updated = BoardWidgetModel.Snapshot.fromPulse(null, "所有工程", 1L).withNeedsUnread(5);
        assertEquals(5, updated.needsUnread);
        assertEquals(5, updated.needsTotal);
    }

    @Test
    public void launcherBadgeCountPrefersCrossProjectBoardAndCapsAt999() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "p1").put("name", "P1")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject().put("uid", "F-1").put("new", true))
                                        .put(new JSONObject().put("uid", "F-2").put("new", true)))))
                .put(new JSONObject().put("id", "p2").put("name", "P2")
                        .put("groups", new JSONObject()
                                .put("decision", new JSONArray()
                                        .put(new JSONObject().put("uid", "D-1").put("new", true))))));
        UnreadBadges.BoardBadge bb = UnreadBadges.BoardBadge.fromBoard(board);
        UnreadBadges.InboxBadge ib = new UnreadBadges.InboxBadge(2, 5);
        assertEquals(5, UnreadBadges.launcherBadgeCount(bb, UnreadBadges.NeedsBadge.EMPTY,
                UnreadBadges.SessionBadge.EMPTY, ib, 0));

        // Fallback when board is empty
        assertEquals(7, UnreadBadges.launcherBadgeCount(
                UnreadBadges.BoardBadge.EMPTY,
                new UnreadBadges.NeedsBadge(4, 2),
                UnreadBadges.SessionBadge.ofCount(3, false),
                new UnreadBadges.InboxBadge(1, 2),
                1));
    }

    @Test
    public void computeLoadFiltersOccupiedOnlyServersAndPreservesOwnedPercentages() throws Exception {
        JSONArray srvs = new JSONArray();
        // 1. Unoccupied server (busy by others, not ours) -> must be excluded from occupiedGpuServers
        srvs.put(new JSONObject().put("name", "H20-other").put("total_gpus", 8).put("free_gpus", 2)
                .put("occupied_by_us", false).put("ours_gpus", 0)
                .put("avg_util_pct", 82.0).put("avg_mem_pct", 70.0)
                .put("own_util_pct", 0.0).put("own_mem_pct", 0.0)
                .put("slots", new JSONArray()
                        .put(new JSONObject().put("index", 0).put("util_pct", 82).put("mem_pct", 70)
                                .put("free", false).put("ours", false))));
        // 2. Occupied server with explicit own_util_pct / own_mem_pct (mixed ours + others slots)
        srvs.put(new JSONObject().put("name", "H20-96-2").put("total_gpus", 8).put("free_gpus", 1)
                .put("occupied_by_us", true).put("ours_gpus", 4)
                .put("avg_util_pct", 78.0).put("avg_mem_pct", 64.0)
                .put("own_util_pct", 52.0).put("own_mem_pct", 46.0)
                .put("slots", new JSONArray()
                        .put(new JSONObject().put("index", 0).put("util_pct", 100).put("mem_pct", 92)
                                .put("free", false).put("ours", true))
                        .put(new JSONObject().put("index", 1).put("util_pct", 56).put("mem_pct", 36)
                                .put("free", false).put("ours", false))));
        // 3. Server occupied via active GPU job hostname match (mirrors HomeBoardCompactFormat)
        srvs.put(new JSONObject().put("name", "gpu-node-3").put("total_gpus", 4).put("free_gpus", 1)
                .put("occupied_by_us", false).put("ours_gpus", 0)
                .put("avg_util_pct", 56.0).put("avg_mem_pct", 42.0)
                .put("own_util_pct", 38.0).put("own_mem_pct", 31.0));

        JSONArray jobs = new JSONArray()
                .put(new JSONObject().put("name", "train-4090").put("server", "gpu-node-3").put("state", "running"));

        JSONObject pulseJson = new JSONObject()
                .put("health", "healthy")
                .put("gpu", new JSONObject().put("configured", true)
                        .put("running", 2).put("queued", 0)
                        .put("free_gpus", 4).put("total_gpus", 20).put("ours_gpus", 5)
                        .put("avg_util_pct", 75.0).put("avg_mem_pct", 62.0)
                        .put("servers", srvs)
                        .put("items", jobs));

        HomePulseModel pulse = HomePulseModel.parse(pulseJson);
        BoardWidgetModel.Snapshot snap = BoardWidgetModel.Snapshot.fromPulse(pulse, null, "所有工程", 1700000000000L);
        BoardWidgetModel.Snapshot restored = BoardWidgetModel.Snapshot.fromJson(snap.toJson());
        assertNotNull(restored);

        // Full list keeps all 3 servers (occupied sorted first), while Compute Load filters strictly to occupied
        assertEquals(3, restored.gpuServers.size());
        List<BoardWidgetModel.GpuServerRow> occupied = BoardWidgetModel.occupiedGpuServers(restored.gpuServers);
        assertEquals(2, occupied.size());
        assertEquals("H20-96-2", occupied.get(0).name);
        assertEquals(78, occupied.get(0).utilPct);
        assertEquals(64, occupied.get(0).memPct);
        assertEquals(52, occupied.get(0).ownUtilPct);
        assertEquals(46, occupied.get(0).ownMemPct);
        assertEquals("gpu-node-3", occupied.get(1).name);
        assertTrue(occupied.get(1).occupiedByUs);
        assertEquals(38, occupied.get(1).ownUtilPct);
        assertEquals(31, occupied.get(1).ownMemPct);
        assertFalse(restored.gpuServers.get(2).isOccupiedByCurrentTasks());

        // Aggregate owned percentages propagate cleanly for compact v5 bar
        assertTrue(restored.gpuOwnUtilPct > 0 && restored.gpuOwnUtilPct <= restored.gpuUtilPct);
        assertTrue(restored.gpuOwnMemPct > 0 && restored.gpuOwnMemPct <= restored.gpuMemPct);
    }

    @Test
    public void filtersFailedAndNonRunningSessionsFromTopAgentsAndActions() throws Exception {
        // 1. Primary agents.items keeps only running states; empty board fallback keeps waiting only (not errored)
        JSONObject pulseJson = new JSONObject()
                .put("health", "attention")
                .put("agents", new JSONObject()
                        .put("running", 1).put("waiting", 1).put("errored", 2).put("total", 4)
                        .put("items", new JSONArray()
                                .put(new JSONObject().put("id", "run-1").put("title", "Active Run")
                                        .put("state", "running").put("provider", "antigravity").put("tokens", 5000))
                                .put(new JSONObject().put("id", "wait-1").put("title", "Needs Input")
                                        .put("state", "waiting").put("provider", "claude").put("tokens", 2000))
                                .put(new JSONObject().put("id", "err-1").put("title", "Crashed Run")
                                        .put("state", "error").put("provider", "claude").put("tokens", 1000))
                                .put(new JSONObject().put("id", "err-2").put("title", "Errored Run")
                                        .put("state", "errored").put("provider", "claude").put("tokens", 1000))));
        HomePulseModel pulse = HomePulseModel.parse(pulseJson);
        BoardWidgetModel.Snapshot snap = BoardWidgetModel.Snapshot.fromPulse(pulse, null, "所有工程", 1L);
        assertEquals(1, snap.topAgents.size());
        assertEquals("run-1", snap.topAgents.get(0).id);
        assertEquals(1, snap.topActions.size());
        assertEquals("wait-1", snap.topActions.get(0).uid);

        // 2. Fallback to tokenSeries.sessions also filters to running states only
        JSONObject fallbackPulseJson = new JSONObject()
                .put("health", "healthy")
                .put("token_series", new JSONObject()
                        .put("window_min", 60).put("bucket_min", 1)
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "ts-fail").put("title", "Dead").put("state", "failed").put("tokens_1h", 9000))
                                .put(new JSONObject().put("id", "ts-wait").put("title", "Wait").put("state", "waiting").put("tokens_1h", 8000))
                                .put(new JSONObject().put("id", "ts-run").put("title", "Live").put("state", "in_progress").put("tokens_1h", 7000))));
        BoardWidgetModel.Snapshot fallbackSnap = BoardWidgetModel.Snapshot.fromPulse(
                HomePulseModel.parse(fallbackPulseJson), null, "所有工程", 1L);
        assertEquals(1, fallbackSnap.topAgents.size());
        assertEquals("ts-run", fallbackSnap.topAgents.get(0).id);

        // 3. Board groups.session skips failed sessions (by state or status) while keeping waiting sessions
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "p1").put("name", "ARK")
                        .put("groups", new JSONObject()
                                .put("session", new JSONArray()
                                        .put(new JSONObject().put("session_id", "s-fail-1").put("title", "Bad 1")
                                                .put("state", "failed").put("new", true))
                                        .put(new JSONObject().put("session_id", "s-fail-2").put("title", "Bad 2")
                                                .put("status", "errored").put("new", true))
                                        .put(new JSONObject().put("session_id", "s-wait").put("title", "Waiting Session")
                                                .put("state", "waiting").put("new", true))))));
        BoardWidgetModel.Snapshot boardSnap = BoardWidgetModel.Snapshot.fromPulse(null, board, "所有工程", 1L);
        assertEquals(1, boardSnap.topActions.size());
        assertEquals("s-wait", boardSnap.topActions.get(0).uid);
    }

    @Test
    public void zeroRunningWithErroredAgentsNeverShowsErrorInKpiOrTopAgents() throws Exception {
        JSONObject pulseJson = new JSONObject()
                .put("health", "attention")
                .put("agents", new JSONObject()
                        .put("running", 0).put("waiting", 0).put("errored", 2).put("total", 2)
                        .put("items", new JSONArray()
                                .put(new JSONObject().put("id", "e1").put("title", "Err 1").put("state", "errored"))
                                .put(new JSONObject().put("id", "e2").put("title", "Err 2").put("state", "failed"))));
        HomePulseModel pulse = HomePulseModel.parse(pulseJson);
        BoardWidgetModel.Snapshot snap = BoardWidgetModel.Snapshot.fromPulse(pulse, null, "所有工程", 1L);

        assertEquals(0, snap.agentsRunning);
        assertEquals(2, snap.agentsErrored);
        assertTrue(snap.topAgents.isEmpty());
        assertEquals("0 运行中", HomeBoardCompactFormat.agentsKpi(pulse.agents, null, true));
        assertEquals("0 running", HomeBoardCompactFormat.agentsKpi(pulse.agents, null, false));
    }
}
