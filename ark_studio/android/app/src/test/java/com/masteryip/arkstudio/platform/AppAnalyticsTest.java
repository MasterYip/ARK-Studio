/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.json.JSONObject;
import org.junit.Test;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.Iterator;
import java.util.TreeSet;
import java.util.concurrent.atomic.AtomicReference;

public class AppAnalyticsTest {
    @Test
    public void isConfiguredRejectsEmptyCredentials() {
        assertFalse(AppAnalytics.isConfigured("", "secret"));
        assertFalse(AppAnalytics.isConfigured("G-TEST1234", "  "));
        assertFalse(AppAnalytics.isConfigured(null, null));
        assertTrue(AppAnalytics.isConfigured("G-TEST1234", "sec_123"));
    }

    @Test
    public void shouldReportRespectsToggleConsentAndThrottle() {
        long t0 = 1_700_000_000_000L;
        assertFalse(AppAnalytics.shouldReport(false, false, 0L, t0));
        assertFalse(AppAnalytics.shouldReport(true, true, 0L, t0));
        assertTrue(AppAnalytics.shouldReport(true, false, 0L, t0));
        assertFalse(AppAnalytics.shouldReport(true, false, t0, t0 + AppAnalytics.THROTTLE_MS - 1L));
        assertTrue(AppAnalytics.shouldReport(true, false, t0, t0 + AppAnalytics.THROTTLE_MS));
    }

    @Test
    public void buildLaunchPayloadJsonUsesStrictAllowlist() throws Exception {
        String raw = AppAnalytics.buildLaunchPayloadJson("cid-9", "2.5.2", 148, "direct", 33, "zh");
        JSONObject root = new JSONObject(raw);
        assertEquals("cid-9", root.getString("client_id"));
        assertTrue(root.getBoolean("non_personalized_ads"));
        JSONObject ev = root.getJSONArray("events").getJSONObject(0);
        assertEquals("app_launch", ev.getString("name"));
        JSONObject params = ev.getJSONObject("params");
        TreeSet<String> keys = new TreeSet<>();
        Iterator<String> it = params.keys();
        while (it.hasNext()) keys.add(it.next());
        assertEquals(
                "[android_sdk, app_version, engagement_time_msec, flavor, locale, platform, version_code]",
                keys.toString());
        assertEquals("android", params.getString("platform"));
        assertEquals("2.5.2", params.getString("app_version"));
        assertEquals(148, params.getInt("version_code"));
    }

    @Test
    public void sendPayloadPostsToLocalHttpEndpoint() throws Exception {
        AtomicReference<String> requestLine = new AtomicReference<>("");
        AtomicReference<String> requestBody = new AtomicReference<>("");
        try (ServerSocket server = new ServerSocket(0, 1, InetAddress.getByName("127.0.0.1"))) {
            int port = server.getLocalPort();
            Thread t = new Thread(() -> {
                try (Socket sock = server.accept()) {
                    BufferedReader br = new BufferedReader(
                            new InputStreamReader(sock.getInputStream(), StandardCharsets.UTF_8));
                    requestLine.set(br.readLine());
                    int contentLen = 0;
                    String line;
                    while ((line = br.readLine()) != null && !line.isEmpty()) {
                        if (line.toLowerCase().startsWith("content-length:")) {
                            contentLen = Integer.parseInt(line.substring("content-length:".length()).trim());
                        }
                    }
                    char[] buf = new char[contentLen];
                    int read = 0;
                    while (read < contentLen) {
                        int n = br.read(buf, read, contentLen - read);
                        if (n < 0) break;
                        read += n;
                    }
                    requestBody.set(new String(buf, 0, read));
                    OutputStream out = sock.getOutputStream();
                    out.write("HTTP/1.1 204 No Content\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
                            .getBytes(StandardCharsets.UTF_8));
                    out.flush();
                } catch (Exception ignored) {
                }
            });
            t.start();

            String url = AppAnalytics.buildEndpointUrl(
                    "http://127.0.0.1:" + port + "/mp/collect", "G-TEST0001", "sec-abc");
            String json = AppAnalytics.buildLaunchPayloadJson("cid-77", "2.5.2", 148, "store", 33, "en");
            assertTrue(AppAnalytics.sendPayload(url, json));
            t.join(3000);
        }
        assertTrue(requestLine.get().startsWith("POST /mp/collect?measurement_id=G-TEST0001&api_secret=sec-abc "));
        assertTrue(requestBody.get().contains("\"app_launch\""));
        assertTrue(requestBody.get().contains("\"cid-77\""));
    }
}
