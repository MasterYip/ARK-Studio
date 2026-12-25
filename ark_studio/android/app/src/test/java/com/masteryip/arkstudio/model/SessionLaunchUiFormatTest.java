/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.List;

public final class SessionLaunchUiFormatTest {

    @Test
    public void parsesSortsAndPicksOnlineWorkers() throws Exception {
        JSONObject resp = new JSONObject().put("workers", new JSONArray()
                .put(new JSONObject().put("id", "w_off").put("name", "AlphaPC")
                        .put("os", "windows").put("arch", "amd64").put("online", false))
                .put(new JSONObject().put("id", "w_z").put("name", "ZetaMac")
                        .put("os", "darwin").put("arch", "arm64").put("root_name", "proj")
                        .put("online", true).put("synced_files", 42).put("allow_exec", true))
                .put(new JSONObject().put("id", "w_b").put("name", "BetaLinux")
                        .put("os", "linux").put("arch", "amd64").put("online", true)));

        List<SessionLaunchUiFormat.WorkerInfo> workers = SessionLaunchUiFormat.parseWorkers(resp);
        assertEquals(3, workers.size());
        // Online workers first, sorted alphabetically
        assertEquals("BetaLinux", workers.get(0).name);
        assertEquals("ZetaMac", workers.get(1).name);
        assertEquals("AlphaPC", workers.get(2).name);
        assertEquals(2, SessionLaunchUiFormat.countOnline(workers));

        SessionLaunchUiFormat.WorkerInfo picked = SessionLaunchUiFormat.pickOnlineWorker(workers, "w_z");
        assertNotNull(picked);
        assertEquals("w_z", picked.id);
        assertEquals("ZetaMac · darwin/arm64 · proj · 在线",
                SessionLaunchUiFormat.formatWorkerOptionLabel(picked, "在线", "离线"));

        // Offline preferred falls back to first online
        SessionLaunchUiFormat.WorkerInfo fallback = SessionLaunchUiFormat.pickOnlineWorker(workers, "w_off");
        assertNotNull(fallback);
        assertEquals("w_b", fallback.id);

        assertNull(SessionLaunchUiFormat.pickOnlineWorker(workers.subList(2, 3), "w_off"));
    }

    @Test
    public void buildsCleanWorkerCommandAndValidatesTarget() {
        assertEquals(
                "ark-server worker --server https://ark.example.com --dir . --token \"$ARK_TOKEN\" --name MyLaptop",
                SessionLaunchUiFormat.buildWorkerCommand("https://ark.example.com/#/home", ""));
        assertEquals(
                "ark-server worker --server https://ark.example.org --dir . --token \"tok_123\" --name MyLaptop",
                SessionLaunchUiFormat.buildWorkerCommand("https://ark.example.org/", "tok_123"));

        assertTrue(SessionLaunchUiFormat.isRemoteTargetValid(false, ""));
        assertFalse(SessionLaunchUiFormat.isRemoteTargetValid(true, ""));
        assertTrue(SessionLaunchUiFormat.isRemoteTargetValid(true, "w_1"));
    }

    @Test
    public void formatsCompactAdvancedSummary() {
        assertEquals("专属工作区", SessionLaunchUiFormat.advancedSummary(
                false, "", "", "", "", "", "", "专属工作区", "远程电脑工作区"));
        assertEquals("feat/ui · custom-agent · 调试任务", SessionLaunchUiFormat.advancedSummary(
                false, "调试任务", "/wt/1", "feat/ui · 2 处改动", "", "a1", "custom-agent", "专属工作区", "远程电脑工作区"));
        assertEquals("远程电脑工作区", SessionLaunchUiFormat.advancedSummary(
                true, "", "/wt/1", "feat/ui", "sub", "", "", "专属工作区", "远程电脑工作区"));
    }

    @Test
    public void parsesGenericDevicesNormalizesPreferredAndBuildsTunnelCommand() throws Exception {
        JSONObject devicesResp = new JSONObject().put("devices", new JSONArray()
                .put(new JSONObject().put("id", "dev_off").put("name", "LabBox")
                        .put("os", "linux").put("arch", "amd64").put("mode", "tunnel")
                        .put("scope", "org").put("online", false))
                .put(new JSONObject().put("id", "dev_gpu").put("name", "RP4090")
                        .put("os", "linux").put("arch", "amd64").put("mode", "tunnel")
                        .put("scope", "personal").put("online", true)
                        .put("telemetry", new JSONObject().put("has_gpu", true)
                                .put("gpus", new JSONArray().put(new JSONObject()).put(new JSONObject())))));
        List<SessionLaunchUiFormat.DeviceInfo> devices = SessionLaunchUiFormat.parseDevices(devicesResp);
        assertEquals(2, devices.size());
        assertEquals("RP4090", devices.get(0).name);
        assertTrue(devices.get(0).online);
        assertEquals(2, devices.get(0).gpuCount);
        assertEquals(1, SessionLaunchUiFormat.countOnlineDevices(devices));
        assertEquals("● RP4090 · 2 GPU", SessionLaunchUiFormat.formatDeviceChipLabel(devices.get(0), "离线"));
        assertEquals("○ LabBox (离线)", SessionLaunchUiFormat.formatDeviceChipLabel(devices.get(1), "离线"));

        // Falls back cleanly to legacy workers payload
        JSONObject legacyResp = new JSONObject().put("workers", new JSONArray()
                .put(new JSONObject().put("id", "w1").put("name", "LegacyPC").put("online", true)));
        List<SessionLaunchUiFormat.DeviceInfo> fallback = SessionLaunchUiFormat.parseDevices(legacyResp);
        assertEquals(1, fallback.size());
        assertEquals("LegacyPC", fallback.get(0).name);

        List<String> normalized = SessionLaunchUiFormat.normalizePreferredDevices(
                java.util.Arrays.asList(" dev_gpu ", "", "dev_off", "dev_gpu", null));
        assertEquals(java.util.Arrays.asList("dev_gpu", "dev_off"), normalized);

        assertEquals(
                "ark-server tunnel --server https://ark.example.com --token \"$ARK_TOKEN\" --name MyDevice",
                SessionLaunchUiFormat.buildTunnelCommand("https://ark.example.com/#/home", ""));
        assertEquals(
                "ark-server tunnel --server https://ark.example.org --token \"tok_9\" --name MyDevice",
                SessionLaunchUiFormat.buildTunnelCommand("https://ark.example.org/", "tok_9"));
    }
}
