/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import android.content.Intent;

import com.masteryip.arkstudio.api.ArkClient;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

public class GraphPluginsParityTest {
    @Test
    public void snapshotSignatureUsesCursorWhenPresentAndDeterministicHashOtherwise() throws Exception {
        JSONObject withCursor = new JSONObject()
                .put("cursor", "log1.42")
                .put("nodes", new JSONArray())
                .put("edges", new JSONArray());
        assertEquals("cursor:log1.42", GraphActivity.snapshotSignature(withCursor));

        JSONObject topicA = new JSONObject()
                .put("topic", new JSONObject().put("uid", "TOP-1").put("title", "Story").put("updated_at", "2026-12-01T00:00:00Z"))
                .put("members", new JSONArray()
                        .put(new JSONObject().put("id", 1).put("uid", "N-1").put("title", "Intro").put("status", "open").put("type", "note").put("updated_at", "2026-12-01T01:00:00Z")))
                .put("edges", new JSONArray()
                        .put(new JSONObject().put("id", 7).put("source", 1).put("target", 2).put("relation", "part_of")));
        JSONObject topicSame = new JSONObject(topicA.toString());
        String sigA = GraphActivity.snapshotSignature(topicA);
        assertTrue(sigA.startsWith("hash:"));
        assertEquals(sigA, GraphActivity.snapshotSignature(topicSame));

        JSONObject topicChanged = new JSONObject(topicA.toString());
        topicChanged.getJSONArray("members").getJSONObject(0).put("title", "Updated intro");
        assertNotEquals(sigA, GraphActivity.snapshotSignature(topicChanged));

        assertTrue(GraphActivity.shouldSkipReload(true, true, sigA, sigA));
        assertFalse(GraphActivity.shouldSkipReload(false, true, sigA, sigA));
        assertFalse(GraphActivity.shouldSkipReload(true, false, sigA, sigA));
        assertFalse(GraphActivity.shouldSkipReload(true, true, "", sigA));
        assertFalse(GraphActivity.shouldSkipReload(true, true, sigA, GraphActivity.snapshotSignature(topicChanged)));
    }

    @Test
    public void workspaceTabFlagsPreserveLiveMapWhileClearTabFlagsKeepClearTop() {
        int expectedReorder =
                Intent.FLAG_ACTIVITY_REORDER_TO_FRONT
                        | Intent.FLAG_ACTIVITY_SINGLE_TOP
                        | Intent.FLAG_ACTIVITY_NO_ANIMATION;
        assertEquals(expectedReorder, WorkspaceMapActivity.OPEN_FLAGS);
        assertEquals(0, WorkspaceMapActivity.OPEN_FLAGS & Intent.FLAG_ACTIVITY_CLEAR_TOP);
        assertNotEquals(0, WorkspaceMapActivity.OPEN_FLAGS & Intent.FLAG_ACTIVITY_NO_ANIMATION);
        assertEquals(expectedReorder, ShellActivity.WORKSPACE_TAB_FLAGS);
        assertEquals(0, ShellActivity.WORKSPACE_TAB_FLAGS & Intent.FLAG_ACTIVITY_CLEAR_TOP);
        assertNotEquals(0, ShellActivity.WORKSPACE_TAB_FLAGS & Intent.FLAG_ACTIVITY_NO_ANIMATION);
        assertEquals(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP, ShellActivity.CLEAR_TAB_FLAGS);
    }

    @Test
    public void forceSurfaceEscapesLineSeparatorsAndIgnoresVolatilePresenceInSignature() throws Exception {
        JSONObject data = new JSONObject().put("text", "a\u2028b\u2029c");
        String escaped = ForceSurface.safeJson(data);
        assertFalse(escaped.contains("\u2028"));
        assertFalse(escaped.contains("\u2029"));
        assertTrue(escaped.contains("\\u2028"));
        assertTrue(escaped.contains("\\u2029"));

        JSONObject env1 = new JSONObject()
                .put("settings", new JSONObject().put("palette", "default"))
                .put("vocab", new JSONObject().put("types", new JSONArray()))
                .put("users", new JSONArray().put(new JSONObject().put("username", "alice")))
                .put("presence", new JSONObject().put("entries", new JSONArray()));
        JSONObject env2 = new JSONObject(env1.toString())
                .put("presence", new JSONObject().put("entries", new JSONArray().put("live-agent")));
        assertEquals(ForceSurface.appearanceSignature(env1), ForceSurface.appearanceSignature(env2));

        JSONObject env3 = new JSONObject(env1.toString())
                .put("settings", new JSONObject().put("palette", "warm"));
        assertNotEquals(ForceSurface.appearanceSignature(env1), ForceSurface.appearanceSignature(env3));
    }

    @Test
    public void graphEditsRoutesFilterDisplayAndTopicOperationsAndEnforcesReadOnly() throws Exception {
        List<String> calls = Collections.synchronizedList(new ArrayList<>());
        List<String> bodies = Collections.synchronizedList(new ArrayList<>());
        try (ServerSocket server = new ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"))) {
            Thread loop = new Thread(() -> {
                while (!server.isClosed()) {
                    try (Socket socket = server.accept()) {
                        BufferedReader in = new BufferedReader(
                                new InputStreamReader(socket.getInputStream(), StandardCharsets.UTF_8));
                        String requestLine = in.readLine();
                        if (requestLine == null) continue;
                        String[] parts = requestLine.split(" ");
                        int contentLength = 0;
                        for (String line; (line = in.readLine()) != null && !line.isEmpty(); ) {
                            if (line.toLowerCase(java.util.Locale.ROOT).startsWith("content-length:")) {
                                contentLength = Integer.parseInt(line.substring("content-length:".length()).trim());
                            }
                        }
                        char[] bodyChars = new char[contentLength];
                        int read = 0;
                        while (read < contentLength) {
                            int n = in.read(bodyChars, read, contentLength - read);
                            if (n < 0) break;
                            read += n;
                        }
                        calls.add(parts[0] + " " + parts[1]);
                        bodies.add(new String(bodyChars, 0, read));
                        byte[] reply = "{\"ok\":true}".getBytes(StandardCharsets.UTF_8);
                        OutputStream out = socket.getOutputStream();
                        out.write(("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: "
                                + reply.length + "\r\nConnection: close\r\n\r\n").getBytes(StandardCharsets.UTF_8));
                        out.write(reply);
                        out.flush();
                    } catch (Exception ignored) {
                    }
                }
            });
            loop.setDaemon(true);
            loop.start();

            ArkClient.clearReadCache();
            ArkClient client = new ArkClient("http://127.0.0.1:" + server.getLocalPort(), "tok", "proj-1");

            GraphEdits.execute(client, op("graphBodies", new JSONArray()), true);
            GraphEdits.execute(client, op("graphActivity", new JSONArray().put(14)), true);
            GraphEdits.execute(client, op("graphActivity", new JSONArray().put(999)), true);
            GraphEdits.execute(client, op("presence", new JSONArray()), true);
            GraphEdits.execute(client, op("units", new JSONArray().put(new JSONObject().put("q", "hello world").put("limit", 40).put("facets", 0))), true);
            GraphEdits.execute(client, op("topic", new JSONArray().put("TOP-1").put(new JSONObject().put("full", true))), true);
            GraphEdits.execute(client, op("topic", new JSONArray().put("branch:alpha branch:beta").put(new JSONObject().put("exact", true))), true);

            try {
                GraphEdits.execute(client, op("updateMe", new JSONArray().put(new JSONObject())), true);
                fail("Expected read-only guard for updateMe");
            } catch (IllegalStateException expected) {
                assertTrue(expected.getMessage().contains("Read-only"));
            }

            GraphEdits.execute(client, op("createUnit", new JSONArray().put(
                    new JSONObject().put("type", "topic").put("title", "Filtered").put("design", new JSONObject().put("rule", new JSONObject().put("q", "test"))))), false);
            GraphEdits.execute(client, op("updateMe", new JSONArray().put(
                    new JSONObject().put("prefs", new JSONObject().put("appearance", new JSONObject().put("graph_display", new JSONObject()))))), false);
            GraphEdits.execute(client, op("updateSettings", new JSONArray().put(new JSONObject().put("graph_display", new JSONObject()))), false);
            GraphEdits.execute(client, op("uploadProjectMedia", new JSONArray().put(new JSONObject().put("filename", "a.png"))), false);

            assertEquals("GET /api/graph/bodies", calls.get(0));
            assertEquals("GET /api/graph/activity?days=14", calls.get(1));
            assertEquals("GET /api/graph/activity?days=365", calls.get(2));
            assertEquals("GET /api/presence", calls.get(3));
            assertEquals("GET /api/units?q=hello%20world&limit=40&facets=0", calls.get(4));
            assertEquals("GET /api/units/TOP-1/members?full=1", calls.get(5));
            assertEquals("GET /api/project/branch-topic?name=alpha&name=beta&exact=1", calls.get(6));
            assertEquals("POST /api/units", calls.get(7));
            assertTrue(bodies.get(7).contains("\"design\""));
            assertEquals("PATCH /api/me", calls.get(8));
            assertEquals("PATCH /api/project/settings", calls.get(9));
            assertEquals("POST /api/media/project/upload", calls.get(10));
        }
    }

    private static JSONObject op(String operation, JSONArray args) throws Exception {
        return new JSONObject().put("operation", operation).put("args", args);
    }
}
