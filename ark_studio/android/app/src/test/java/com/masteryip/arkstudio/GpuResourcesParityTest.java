/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;
import static org.junit.Assert.fail;

import com.masteryip.arkstudio.api.ApiException;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Set;

public class GpuResourcesParityTest {
    @Test
    public void canKeepSnapshotDistinguishesTransientFromAuthAndConfigErrors() {
        assertTrue(GpuDashboardModel.canKeepSnapshot(new ApiException(0, ApiException.NETWORK, "timeout")));
        assertTrue(GpuDashboardModel.canKeepSnapshot(new ApiException(404, ApiException.TUNNEL_DOWN, "tunnel down")));
        assertTrue(GpuDashboardModel.canKeepSnapshot(new ApiException(408, "TIMEOUT", "request timeout")));
        assertTrue(GpuDashboardModel.canKeepSnapshot(new ApiException(429, "RATE_LIMIT", "slow down")));
        assertTrue(GpuDashboardModel.canKeepSnapshot(new ApiException(502, "BAD_GATEWAY", "bad gateway")));
        assertTrue(GpuDashboardModel.canKeepSnapshot(new ApiException(503, "UNAVAILABLE", "unavailable")));

        assertFalse(GpuDashboardModel.canKeepSnapshot(null));
        assertFalse(GpuDashboardModel.canKeepSnapshot(new ApiException(401, "MOBILE_TOKEN_INVALID", "revoked")));
        assertFalse(GpuDashboardModel.canKeepSnapshot(new ApiException(403, "disabled", "gpu disabled")));
        assertFalse(GpuDashboardModel.canKeepSnapshot(new ApiException(403, "MOBILE_SCOPE", "forbidden")));
        assertFalse(GpuDashboardModel.canKeepSnapshot(new ApiException(404, "NOT_FOUND", "missing")));
        assertFalse(GpuDashboardModel.canKeepSnapshot(new ApiException(409, "config_missing", "no config")));
        assertFalse(GpuDashboardModel.canKeepSnapshot(new ApiException(422, "config_invalid", "invalid")));
    }

    @Test
    public void queueTasksCollectsActiveAndQueuedIdsAndIgnoresEndedOrInvalidRefs() throws Exception {
        JSONArray jobs = new JSONArray()
                .put(new JSONObject().put("status", "running").put("task", "T-0209"))
                .put(new JSONObject().put("status", "queued").put("task", "42"))
                .put(new JSONObject().put("status", "starting").put("task", "F-0012"))
                .put(new JSONObject().put("status", "running").put("task", "T-0209"))
                .put(new JSONObject().put("status", "completed").put("task", "T-0001"))
                .put(new JSONObject().put("status", "failed").put("task", "99"))
                .put(new JSONObject().put("status", "running").put("task", JSONObject.NULL))
                .put(new JSONObject().put("status", "queued").put("task", "bad/ref?x=1"))
                .put(new JSONObject().put("status", "queued"));

        Set<String> ids = GpuDashboardModel.queueTasks(jobs);
        assertEquals(Arrays.asList("T-0209", "42", "F-0012"), new ArrayList<>(ids));
    }

    @Test
    public void serverErrorExtractsNestedMessageOrStringCleanly() throws Exception {
        JSONObject nested = new JSONObject()
                .put("server", "gpu-01")
                .put("ok", false)
                .put("error", new JSONObject().put("kind", "timeout").put("message", "SSH timed out"));
        assertEquals("SSH timed out", GpuDashboardModel.serverError(nested));

        JSONObject kindOnly = new JSONObject()
                .put("error", new JSONObject().put("kind", "ssh_error"));
        assertEquals("ssh_error", GpuDashboardModel.serverError(kindOnly));

        JSONObject plain = new JSONObject().put("error", "Connection refused");
        assertEquals("Connection refused", GpuDashboardModel.serverError(plain));

        JSONObject nullErr = new JSONObject().put("error", JSONObject.NULL);
        assertEquals("", GpuDashboardModel.serverError(nullErr));
        assertEquals("", GpuDashboardModel.serverError(null));
    }

    @Test
    public void readResourcesUsesMobileEndpointFirstWhenAvailable() throws Exception {
        List<String> calls = new ArrayList<>();
        JSONObject graph = new JSONObject().put("devices", new JSONArray().put(new JSONObject().put("id", "ark")));
        JSONObject out = WorkspaceToolsActivity.readResources(route -> {
            calls.add(route);
            if ("/api/mobile/session/resources".equals(route)) return graph;
            throw new AssertionError("Unexpected route: " + route);
        });
        assertEquals(1, out.getJSONArray("devices").length());
        assertEquals(Arrays.asList("/api/mobile/session/resources"), calls);
    }

    @Test
    public void readResourcesFallsBackOn404ToResourcesGraph() throws Exception {
        List<String> calls = new ArrayList<>();
        JSONObject graph = new JSONObject().put("devices", new JSONArray().put(new JSONObject().put("id", "gpu:a")));
        JSONObject out = WorkspaceToolsActivity.readResources(route -> {
            calls.add(route);
            if ("/api/mobile/session/resources".equals(route))
                throw new ApiException(404, "NOT_FOUND", "Not found");
            if ("/api/resources/graph".equals(route)) return graph;
            throw new AssertionError("Unexpected route: " + route);
        });
        assertEquals(1, out.getJSONArray("devices").length());
        assertEquals(Arrays.asList("/api/mobile/session/resources", "/api/resources/graph"), calls);
    }

    @Test
    public void readResourcesFallsBackOn404And403MobileScopeToSupportInventory() throws Exception {
        List<String> calls = new ArrayList<>();
        JSONObject support = new JSONObject()
                .put("hosts", new JSONArray().put(new JSONObject().put("id", "ark").put("kind", "ark")));
        JSONObject out = WorkspaceToolsActivity.readResources(route -> {
            calls.add(route);
            if ("/api/mobile/session/resources".equals(route))
                throw new ApiException(404, "NOT_FOUND", "Not found");
            if ("/api/resources/graph".equals(route))
                throw new ApiException(403, "MOBILE_SCOPE", "Not available to paired device");
            if ("/api/project/support".equals(route)) return support;
            throw new AssertionError("Unexpected route: " + route);
        });
        assertEquals(1, out.getJSONArray("hosts").length());
        assertEquals(
                Arrays.asList("/api/mobile/session/resources", "/api/resources/graph", "/api/project/support"),
                calls);
    }

    @Test
    public void readResourcesPropagatesAuthAndServerErrorsWithoutFallback() {
        for (ApiException expected : new ApiException[] {
            new ApiException(401, "MOBILE_TOKEN_INVALID", "expired"),
            new ApiException(403, "PROJECT_FORBIDDEN", "forbidden"),
            new ApiException(500, "INTERNAL", "boom")
        }) {
            List<String> calls = new ArrayList<>();
            try {
                WorkspaceToolsActivity.readResources(route -> {
                    calls.add(route);
                    throw expected;
                });
                fail("Expected ApiException for status " + expected.getStatus());
            } catch (ApiException actual) {
                assertEquals(expected.getStatus(), actual.getStatus());
                assertEquals(expected.getCode(), actual.getCode());
                assertEquals(Arrays.asList("/api/mobile/session/resources"), calls);
            }
        }
    }

    @Test
    public void readResourcesThrowsWhenSupportInventoryHasNoHosts() {
        try {
            WorkspaceToolsActivity.readResources(route -> {
                if ("/api/mobile/session/resources".equals(route))
                    throw new ApiException(405, "METHOD_NOT_ALLOWED", "method not allowed");
                if ("/api/resources/graph".equals(route))
                    throw new ApiException(403, "MOBILE_SCOPE", "scope");
                return new JSONObject();
            });
            fail("Expected RESOURCE_INVENTORY_MISSING");
        } catch (ApiException error) {
            assertEquals(502, error.getStatus());
            assertEquals("RESOURCE_INVENTORY_MISSING", error.getCode());
        }
    }
}
