/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import com.masteryip.arkstudio.model.MediaFormat;

import org.junit.Test;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;
import static org.junit.Assert.fail;

/**
 * Loopback HTTP regression tests for {@link AttachmentHttpLoader} (T-0994, D-0861): verifies
 * 302 redirect handling, same-origin credential retention, cross-origin credential stripping,
 * User-Agent/Device-Id headers, and redirect-loop / bad-scheme guards.
 */
public class AttachmentHttpLoaderTest {
    @Test
    public void sameOrigin302PreservesAuthHeadersAndReturnsPdfBytes() throws Exception {
        AtomicReference<MiniHttpServer.Request> hop1 = new AtomicReference<>();
        AtomicReference<MiniHttpServer.Request> hop2 = new AtomicReference<>();
        MiniHttpServer server = new MiniHttpServer(req -> {
            if ("/api/media/5/raw".equals(req.path())) {
                hop1.set(req);
                return new MiniHttpServer.Response(302, "")
                        .header("Location", "/blob/paper.pdf");
            }
            hop2.set(req);
            return new MiniHttpServer.Response(200, "%PDF-1.7\n%ok\n")
                    .header("Content-Type", "application/pdf");
        });
        try {
            String base = "http://127.0.0.1:" + server.port();
            HttpURLConnection conn = AttachmentHttpLoader.openWithRedirects(
                    base, base + "/api/media/5/raw",
                    "tok-secret", "dev-abc", "prj_test", 5000, 5000);
            try {
                byte[] body = readAll(conn.getInputStream());
                assertEquals(MediaFormat.Kind.PDF, MediaFormat.detectByMagic(body));
            } finally {
                conn.disconnect();
            }
            assertNotNull(hop1.get());
            assertNotNull(hop2.get());
            assertEquals("tok-secret", hop1.get().header(ArkClient.TOKEN_HEADER));
            assertEquals("dev-abc", hop1.get().header(ArkClient.DEVICE_HEADER));
            assertEquals("prj_test", hop1.get().header("X-ARK-Project"));
            assertEquals(ArkClient.USER_AGENT, hop1.get().header("User-Agent"));
            assertEquals("tok-secret", hop2.get().header(ArkClient.TOKEN_HEADER));
            assertEquals("dev-abc", hop2.get().header(ArkClient.DEVICE_HEADER));
            assertEquals("prj_test", hop2.get().header("X-ARK-Project"));
        } finally {
            server.stop();
        }
    }

    @Test
    public void crossOrigin302StripsAllArkCredentialsAndLoadsOffsetPdf() throws Exception {
        AtomicReference<MiniHttpServer.Request> extReq = new AtomicReference<>();
        MiniHttpServer externalCdn = new MiniHttpServer(req -> {
            extReq.set(req);
            // Leading whitespace preamble before %PDF-1.7 (within 1024B spec window)
            return new MiniHttpServer.Response(200, "   \r\n%PDF-1.7\n%cdn\n")
                    .header("Content-Type", "application/octet-stream");
        });
        MiniHttpServer arkServer = new MiniHttpServer(req ->
                new MiniHttpServer.Response(302, "")
                        .header("Location", "http://127.0.0.1:" + externalCdn.port() + "/signed/report.pdf"));
        try {
            String base = "http://127.0.0.1:" + arkServer.port();
            HttpURLConnection conn = AttachmentHttpLoader.openWithRedirects(
                    base, base + "/api/media/9/raw",
                    "tok-secret", "dev-abc", "prj_test", 5000, 5000);
            try {
                byte[] body = readAll(conn.getInputStream());
                assertEquals(MediaFormat.Kind.PDF, MediaFormat.detectByMagic(body));
            } finally {
                conn.disconnect();
            }
            assertNotNull(extReq.get());
            assertNull("Must strip X-ARK-Token cross-origin", extReq.get().header(ArkClient.TOKEN_HEADER));
            assertNull("Must strip X-ARK-Device-Id cross-origin", extReq.get().header(ArkClient.DEVICE_HEADER));
            assertNull("Must strip X-ARK-Project cross-origin", extReq.get().header("X-ARK-Project"));
            assertEquals(ArkClient.USER_AGENT, extReq.get().header("User-Agent"));
        } finally {
            arkServer.stop();
            externalCdn.stop();
        }
    }

    @Test
    public void rejectsRedirectLoopsAndMissingLocationAndNonHttpSchemes() throws Exception {
        MiniHttpServer loop = new MiniHttpServer(req -> {
            if ("/missing".equals(req.path())) {
                return new MiniHttpServer.Response(302, "");
            }
            if ("/bad-scheme".equals(req.path())) {
                return new MiniHttpServer.Response(302, "").header("Location", "file:///etc/hosts");
            }
            return new MiniHttpServer.Response(302, "").header("Location", "/loop");
        });
        try {
            String base = "http://127.0.0.1:" + loop.port();
            try {
                AttachmentHttpLoader.openWithRedirects(base, base + "/loop", "t", "d", "p", 5000, 5000);
                fail("Expected too-many-redirects IOException");
            } catch (IOException expected) {
                assertTrue(expected.getMessage().contains("Too many redirects"));
            }
            try {
                AttachmentHttpLoader.openWithRedirects(base, base + "/missing", "t", "d", "p", 5000, 5000);
                fail("Expected ApiException for 302 without Location");
            } catch (ApiException expected) {
                assertEquals(302, expected.getStatus());
            }
            try {
                AttachmentHttpLoader.openWithRedirects(base, base + "/bad-scheme", "t", "d", "p", 5000, 5000);
                fail("Expected ApiException for file:// redirect");
            } catch (ApiException expected) {
                assertEquals("BAD_SCHEME", expected.getCode());
            }
        } finally {
            loop.stop();
        }
    }

    private static byte[] readAll(InputStream in) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] buf = new byte[1024];
        int n;
        while ((n = in.read(buf)) != -1) {
            out.write(buf, 0, n);
        }
        return out.toByteArray();
    }
}
