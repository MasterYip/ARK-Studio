/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import com.masteryip.arkstudio.data.LinkPolicy;
import com.masteryip.arkstudio.data.PairingLink;

import java.io.IOException;
import java.net.HttpURLConnection;
import java.net.URL;

/**
 * Redirect-aware HTTP opener for authenticated attachments (e.g. {@code AttachmentActivity}) that
 * follows up to {@link #MAX_REDIRECTS} 3xx hops while strictly stripping ARK credentials whenever
 * a redirect leaves the paired server's origin (T-0994).
 */
public final class AttachmentHttpLoader {
    public static final int MAX_REDIRECTS = 5;

    private AttachmentHttpLoader() {}

    /**
     * Opens {@code initialUrl} following 301/302/303/307/308 redirects. ARK auth headers
     * ({@code X-ARK-Token}, {@code X-ARK-Device-Id}, {@code X-ARK-Project}) are attached ONLY when
     * the hop URL matches {@code serverUrl}'s origin via {@link PairingLink#sameOrigin}.
     */
    public static HttpURLConnection openWithRedirects(
            String serverUrl,
            String initialUrl,
            String token,
            String deviceId,
            String projectId,
            int connectTimeoutMs,
            int readTimeoutMs) throws IOException, ApiException {
        if (initialUrl == null || initialUrl.trim().isEmpty()) {
            throw new IOException("Empty attachment URL");
        }
        String current = initialUrl.trim();
        for (int hop = 0; hop <= MAX_REDIRECTS; hop++) {
            String scheme = LinkPolicy.scheme(current);
            if (!"http".equals(scheme) && !"https".equals(scheme)) {
                throw new ApiException(0, "BAD_SCHEME", "Unsupported URL scheme");
            }
            HttpURLConnection conn = (HttpURLConnection) new URL(current).openConnection();
            conn.setInstanceFollowRedirects(false);
            conn.setConnectTimeout(connectTimeoutMs);
            conn.setReadTimeout(readTimeoutMs);
            conn.setRequestProperty("User-Agent", ArkClient.USER_AGENT);
            if (serverUrl != null && !serverUrl.trim().isEmpty()
                    && PairingLink.sameOrigin(serverUrl, current)) {
                if (token != null && !token.isEmpty()) {
                    conn.setRequestProperty(ArkClient.TOKEN_HEADER, token);
                }
                if (deviceId != null && !deviceId.isEmpty()) {
                    conn.setRequestProperty(ArkClient.DEVICE_HEADER, deviceId);
                }
                if (projectId != null && !projectId.trim().isEmpty()) {
                    conn.setRequestProperty("X-ARK-Project", projectId.trim());
                }
            }
            int code = conn.getResponseCode();
            if (code == 301 || code == 302 || code == 303 || code == 307 || code == 308) {
                String loc = conn.getHeaderField("Location");
                conn.disconnect();
                if (loc == null || loc.trim().isEmpty()) {
                    throw new ApiException(code, "HTTP_" + code, "Redirect without location");
                }
                current = new URL(new URL(current), loc.trim()).toString();
                continue;
            }
            if (code != 200) {
                String msg = conn.getResponseMessage();
                conn.disconnect();
                throw new ApiException(code, "HTTP_" + code, msg == null ? ("HTTP " + code) : msg);
            }
            return conn;
        }
        throw new IOException("Too many redirects");
    }
}
