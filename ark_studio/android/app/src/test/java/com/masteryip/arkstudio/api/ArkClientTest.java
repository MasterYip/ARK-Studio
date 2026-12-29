/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;
import static org.junit.Assert.fail;

import com.masteryip.arkstudio.ui.Images;

import org.json.JSONObject;
import org.junit.After;
import org.junit.Before;
import org.junit.Test;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

/** Drives the client against an in-process HTTP server that mimics ARK. */
public class ArkClientTest {
    private MiniHttpServer server;
    private String base;
    private final List<String> seen = new ArrayList<>();

    @Before
    public void start() throws IOException {
        server = new MiniHttpServer(this::handle);
        base = "http://127.0.0.1:" + server.port() + "/";
    }

    @After
    public void stop() {
        server.stop();
    }

    private static MiniHttpServer.Response json(int status, String text) {
        return new MiniHttpServer.Response(status, text);
    }

    private MiniHttpServer.Response handle(MiniHttpServer.Request exchange) throws Exception {
        String path = exchange.path();
        String token = exchange.header(ArkClient.TOKEN_HEADER);
        String origin = exchange.header("Origin");
        String body = exchange.body;
        seen.add(exchange.method + " " + exchange.target + " token=" + token
                + " origin=" + origin + " ctype=" + exchange.header("Content-Type")
                + " device=" + exchange.header(ArkClient.DEVICE_HEADER) + " body=" + body);
        if (path.equals("/api/mobile/login")) {
            JSONObject in = new JSONObject(body);
            if (in.getString("password").equals("right")) {
                return json(200, "{\"ok\":true,\"mobile_token\":\"arkm_x\",\"user\":\"ark\","
                        + "\"permission\":\"" + in.getString("permission") + "\",\"source\":\"password\","
                        + "\"project\":\"Demo\",\"project_id\":\"p1\"}");
            } else if (in.getString("password").equals("spam")) {
                return json(429, "{\"ok\":false,\"error\":{\"code\":\"AUTH_RATE_LIMITED\","
                        + "\"message\":\"Too many\"}}").header("Retry-After", "42");
            }
            return json(401, "{\"ok\":false,\"error\":{\"code\":\"AUTH_INVALID\","
                    + "\"message\":\"Invalid username or password.\"}}");
        }
        if (path.equals("/api/units/u1") && exchange.method.equals("PATCH")) {
            return json(200, "{\"ok\":true,\"unit\":" + body + "}");
        }
        if (path.equals("/api/revoked")) {
            return json(401, "{\"ok\":false,\"error\":{\"code\":\"MOBILE_TOKEN_REVOKED\","
                    + "\"message\":\"This mobile session was revoked.\"}}");
        }
        if (path.equals("/api/redirect")) {
            return json(302, "").header("Location", "/login");
        }
        if (path.equals("/api/html")) {
            return json(500, "<html>boom</html>");
        }
        return json(200, "{\"ok\":true,\"path\":\"" + path + "\"}");
    }

    @Test
    public void loginSendsJsonWithoutOriginAndReturnsToken() throws Exception {
        JSONObject result = ArkClient.login(base + "#pair=ignored", " ark ", "right", true, "Pixel");
        assertEquals("arkm_x", result.getString("mobile_token"));
        assertEquals("read_only", result.getString("permission"));
        String request = seen.get(0);
        assertTrue(request, request.startsWith("POST /api/mobile/login token=null origin=null"));
        assertTrue(request, request.contains("application/json"));
        assertTrue(request, request.contains("\"username\":\"ark\""));
        assertTrue(request, request.contains("\"device\":\"Pixel\""));
    }

    @Test
    public void deviceIdGoesWithSignInAndEveryRequest() throws Exception {
        String id = com.masteryip.arkstudio.data.DeviceId.hash("abc123");
        ArkClient.setDeviceId(id);
        try {
            ArkClient.login(base, "ark", "right", false, "Pixel");
            new ArkClient(base, "arkm_x").get("/api/bootstrap");
            assertTrue(seen.get(0), seen.get(0).contains("\"device_id\":\"" + id + "\""));
            assertTrue(seen.get(1), seen.get(1).contains("device=" + id));
        } finally {
            ArkClient.setDeviceId("");
        }
        new ArkClient(base, "arkm_x").get("/api/bootstrap");
        assertTrue(seen.get(2), seen.get(2).contains("device=null"));
    }

    @Test
    public void wrongPasswordAndRateLimitMapToCodes() {
        try {
            ArkClient.login(base, "ark", "wrong", false, null);
            fail();
        } catch (ApiException expected) {
            assertEquals(401, expected.getStatus());
            assertEquals("AUTH_INVALID", expected.getCode());
            assertEquals("Invalid username or password.", expected.getMessage());
            assertFalse(expected.isNetwork());
        }
        try {
            ArkClient.login(base, "ark", "spam", false, null);
            fail();
        } catch (ApiException expected) {
            assertEquals(429, expected.getStatus());
            assertEquals(42, expected.getRetryAfter());
        }
    }

    @Test
    public void tokenGoesInHeaderNeverInUrl() throws Exception {
        ArkClient client = new ArkClient(base, "arkm_secret");
        client.get("/api/bootstrap");
        assertTrue(seen.get(0).startsWith("GET /api/bootstrap token=arkm_secret"));
        assertFalse(seen.get(0).contains("mobile_token="));
    }

    @Test
    public void patchWorksAndCarriesBody() throws Exception {
        ArkClient client = new ArkClient(base, "arkm_t");
        JSONObject body = new JSONObject().put("status", "done");
        JSONObject result = client.patch("api/units/u1", body);
        assertEquals("done", result.getJSONObject("unit").getString("status"));
        assertTrue(seen.get(0).startsWith("PATCH /api/units/u1"));
    }

    @Test
    public void replyUsesCurrentSessionStateEachTime() throws Exception {
        List<String> requests = new ArrayList<>();
        MiniHttpServer runs = new MiniHttpServer(exchange -> {
            requests.add(exchange.method + " " + exchange.path());
            if (exchange.method.equals("GET")) {
                String status = requests.size() == 1 ? "running" : "stopped";
                return json(200, new JSONObject().put("session", new JSONObject().put("status", status)).toString());
            }
            return json(200, exchange.body);
        });
        try {
            ArkClient client = new ArkClient("http://127.0.0.1:" + runs.port(), "arkm_fixture");
            assertEquals("first", client.replyToSession("s_qa", "first").getString("text"));
            assertEquals("second", client.replyToSession("s_qa", "second").getString("text"));
            assertEquals(java.util.Arrays.asList("GET /api/agent-sessions/s_qa", "POST /api/agent-sessions/s_qa/steer",
                    "GET /api/agent-sessions/s_qa", "POST /api/agent-sessions/s_qa/continue"), requests);
        } finally {
            runs.stop();
        }
    }

    @Test
    public void revokedTokenIsSignedOut() {
        try {
            new ArkClient(base, "arkm_t").get("/api/revoked");
            fail();
        } catch (ApiException expected) {
            assertTrue(expected.isSignedOut());
        }
        try {
            new ArkClient(base, "arkm_t").get("/api/redirect");
            fail();
        } catch (ApiException expected) {
            assertTrue(expected.isSignedOut());
        }
    }

    @Test
    public void nonJsonErrorAndNetworkFailure() throws IOException {
        try {
            new ArkClient(base, "").get("/api/html");
            fail();
        } catch (ApiException expected) {
            assertEquals(500, expected.getStatus());
            assertEquals("HTTP_500", expected.getCode());
        }
        // Reserve a loopback port without listening. No other test can reuse it.
        try (java.net.Socket reserved = new java.net.Socket()) {
            reserved.bind(new java.net.InetSocketAddress("127.0.0.1", 0));
            String offline = "http://127.0.0.1:" + reserved.getLocalPort();
            new ArkClient(offline, "").withTimeouts(500, 500).getFresh("/api/health");
            fail();
        } catch (ApiException expected) {
            assertTrue(expected.isNetwork());
        }
    }

    @Test
    public void baseNormalization() {
        assertEquals("http://h:1/ark/", ArkClient.normalizeBase("http://h:1/ark//?x=1#pair=abc"));
        assertEquals("http://h:1/api/x", new ArkClient("http://h:1", null).url("/api/x"));
        assertEquals("a%20b%2Fc", ArkClient.enc("a b/c"));
        assertNull(null);
    }

    @Test
    public void imageThumbUrlHelpersRewriteMediaRawUrls() {
        assertEquals("https://ark.example/api/media/42/thumb?w=480",
                Images.thumbCandidateUrl("https://ark.example/api/media/42/raw", 360));
        assertEquals("https://ark.example/sub/api/media/42/thumb?w=480",
                Images.thumbCandidateUrl("https://ark.example/sub/api/media/42/raw?project=p1#t=2", 480));
        assertEquals("/api/media/7/thumb?w=320",
                Images.thumbCandidateUrl("/api/media/7/raw?v=1", 200));
        assertEquals("/api/media/7/thumb?w=320",
                Images.thumbCandidateUrl("/api/media/7/raw", 320));
        assertEquals("/api/media/7/thumb?w=160",
                Images.thumbCandidateUrl("/api/media/7/raw", 120));
        assertEquals("/api/media/7/thumb?w=160",
                Images.thumbCandidateUrl("/api/media/7/raw", 160));
        assertEquals("", Images.thumbCandidateUrl("https://ark.example/api/media/42/raw", 520));
        assertEquals("", Images.thumbCandidateUrl("https://ark.example/api/media/42/raw", 0));
        assertEquals("", Images.thumbCandidateUrl("https://ark.example/api/media/42/thumb", 360));
        assertEquals("", Images.thumbCandidateUrl("https://ark.example/api/workspace/file?path=a.png", 360));
        assertEquals("", Images.thumbCandidateUrl(null, 360));

        assertEquals("https://ark.example/sub/api/media/99/thumb",
                Images.videoThumbUrl("https://ark.example/sub/api/media/99/raw?foo=bar"));
        assertEquals("/api/media/99/thumb", Images.videoThumbUrl("/api/media/99/raw"));
        assertEquals("", Images.videoThumbUrl("https://cdn.example/video.mp4"));
        assertEquals("", Images.videoThumbUrl(""));
    }

    @Test
    public void readCacheLifetimesCoverBoardReviewAndSessionsList() {
        assertEquals(12000L, ReadCache.lifetime("/api/me/board"));
        assertEquals(12000L, ReadCache.lifetime("/api/me/board?scope=all"));
        assertEquals(0L, ReadCache.lifetime("/api/me/board?fresh=1"));
        assertEquals(8000L, ReadCache.lifetime("/api/units/T-0209/review"));
        assertEquals(8000L, ReadCache.lifetime("/api/units/T-0209/members"));
        assertEquals(8000L, ReadCache.lifetime("/api/units/T-0209"));
        assertEquals(5000L, ReadCache.lifetime("/api/agent-sessions"));
        assertEquals(5000L, ReadCache.lifetime("/api/agent-sessions?limit=20"));
        assertEquals(0L, ReadCache.lifetime("/api/agent-sessions/s_1"));
        assertEquals(0L, ReadCache.lifetime("/api/agent-sessions/notices"));
    }

    @Test
    public void sequentialRequestsAndImageBytesDrainCleanly() throws Exception {
        ArkClient client = new ArkClient(base, "arkm_keepalive", "p1");
        for (int i = 0; i < 3; i++) {
            JSONObject res = client.getFresh("/api/ping?n=" + i);
            assertTrue(res.getBoolean("ok"));
        }
        byte[] raw = Images.bytes(client, base + "api/media/42/thumb", "p1");
        assertArrayEquals("{\"ok\":true,\"path\":\"/api/media/42/thumb\"}".getBytes(StandardCharsets.UTF_8), raw);
        try {
            Images.bytes(client, base + "api/html", "p1");
            fail();
        } catch (ApiException expected) {
            assertEquals(500, expected.getStatus());
        }
    }

    @Test
    public void postNoInvalidatePreservesReadCacheWhilePostClearsIt() throws Exception {
        ArkClient.clearReadCache();
        ArkClient client = new ArkClient(base, "arkm_cache", "p1");
        seen.clear();

        client.get("/api/me/board");
        client.get("/api/me/board");
        assertEquals("cached read should hit network once", 1, seen.size());

        // Lightweight seen/badge POST must NOT wipe ReadCache.
        client.postNoInvalidate("/api/needs/seen", new JSONObject());
        client.get("/api/me/board");
        assertEquals("postNoInvalidate must preserve cached board", 2, seen.size());

        // copyWithTimeouts must share the same ReadCache key.
        client.copyWithTimeouts(3000, 5000).get("/api/me/board");
        assertEquals("copyWithTimeouts should reuse ReadCache entry", 2, seen.size());

        // Regular mutating POST must still clear ReadCache.
        client.post("/api/units/u1", new JSONObject());
        client.get("/api/me/board");
        assertEquals("regular post must invalidate ReadCache", 4, seen.size());
    }

    @Test
    public void imagesBytesSupportsShortTimeoutOverload() throws Exception {
        ArkClient client = new ArkClient(base, "arkm_img", "p1");
        byte[] raw = Images.bytes(client, base + "api/media/7/thumb", "p1", 4000, 5000);
        assertArrayEquals("{\"ok\":true,\"path\":\"/api/media/7/thumb\"}".getBytes(StandardCharsets.UTF_8), raw);
    }

    @Test
    public void chatAttachStopAndSteerMatchDetachedAssistantProtocol() throws Exception {
        List<String> reqs = new ArrayList<>();
        MiniHttpServer chatServer = new MiniHttpServer(exchange -> {
            reqs.add(exchange.method + " " + exchange.target + " " + exchange.body);
            if ("GET".equals(exchange.method) && "/api/chat/stream".equals(exchange.path())) {
                if (exchange.target.contains("stream_id=idle_1")) {
                    return json(200, "{\"type\":\"idle\"}\n");
                }
                return json(200,
                        "{\"type\":\"stream_start\",\"stream_id\":\"run_42\"}\n"
                        + "{\"type\":\"steer_queued\",\"message\":\"focus gpu\"}\n"
                        + "{\"type\":\"content\",\"text\":\"done\"}\n"
                        + "{\"type\":\"done\",\"interrupted\":true,\"assistant\":{\"role\":\"assistant\",\"content\":\"done\"}}\n");
            }
            if ("/api/chat/stop".equals(exchange.path())) {
                return json(200, "{\"ok\":true,\"stopped\":true}");
            }
            if ("/api/chat/steer".equals(exchange.path())) {
                return json(200, "{\"ok\":true,\"steered\":true}");
            }
            return json(200, "{\"ok\":true}");
        });
        try {
            ArkClient client = new ArkClient("http://127.0.0.1:" + chatServer.port(), "arkm_chat", "p1");
            List<String> types = new ArrayList<>();
            JSONObject done = client.chatAttachStream("run_42", ev -> types.add(ev.optString("type")));
            assertEquals("done", done.optString("type"));
            assertTrue(done.optBoolean("interrupted"));
            assertEquals(java.util.Arrays.asList("stream_start", "steer_queued", "content"), types);

            // Idle attach returns cleanly without throwing STREAM_INTERRUPTED
            JSONObject idle = client.chatAttachStream("idle_1", ev -> {});
            assertEquals("idle", idle.optString("type"));

            assertTrue(client.chatStop("run_42").optBoolean("stopped"));
            assertTrue(client.chatSteer(new JSONObject().put("message", "pivot").put("stream_id", "run_42"))
                    .optBoolean("steered"));
            assertTrue(reqs.get(0).startsWith("GET /api/chat/stream?stream_id=run_42"));
            assertTrue(reqs.get(2).contains("\"stream_id\":\"run_42\""));
            assertTrue(reqs.get(3).contains("\"message\":\"pivot\""));
        } finally {
            chatServer.stop();
        }
    }

    @Test
    public void imagesEnforceProjectIsolationForThumbCacheAndMediaResponses() throws Exception {
        Images.clearThumbUnavailable();
        String url = "https://ark.example/api/media/42/thumb";
        Images.markThumbUnavailable("prj_a", url);
        assertTrue(Images.isThumbUnavailable("prj_a", url));
        assertFalse("404 in prj_a must not poison prj_b", Images.isThumbUnavailable("prj_b", url));

        assertTrue(Images.isProjectMismatch("https://ark.example/api/media/42/raw", "prj_b", "prj_a"));
        assertFalse(Images.isProjectMismatch("https://ark.example/api/media/42/raw", "prj_b", "prj_b"));
        assertFalse(Images.isProjectMismatch("https://ark.example/api/media/42/raw", "prj_b", ""));
        assertFalse(Images.isProjectMismatch("https://ark.example/api/users/u1/avatar", "prj_b", "prj_a"));

        MiniHttpServer mediaServer = new MiniHttpServer(exchange -> {
            String reqProj = exchange.header("x-ark-project");
            MiniHttpServer.Response r = json(200, "img-" + reqProj);
            if ("/api/media/99/raw".equals(exchange.path())) {
                // Simulate a misrouted response serving prj_a when prj_b was requested.
                r.header("X-ARK-Project-Id", "prj_a");
            } else {
                r.header("X-ARK-Project-Id", reqProj);
            }
            return r;
        });
        try {
            String mBase = "http://127.0.0.1:" + mediaServer.port() + "/";
            ArkClient client = new ArkClient(mBase, "arkm_media", "prj_a");
            // Matching project header succeeds even when targeting a cross-project id (prj_b != session prj_a).
            byte[] ok = Images.bytes(client, mBase + "api/media/42/raw", "prj_b");
            assertArrayEquals("img-prj_b".getBytes(StandardCharsets.UTF_8), ok);

            // Mismatched X-ARK-Project-Id must be rejected with 409 PROJECT_MISMATCH.
            try {
                Images.bytes(client, mBase + "api/media/99/raw", "prj_b");
                fail("expected PROJECT_MISMATCH");
            } catch (ApiException expected) {
                assertEquals(409, expected.getStatus());
                assertEquals("PROJECT_MISMATCH", expected.getCode());
            }
        } finally {
            mediaServer.stop();
        }
    }
}
