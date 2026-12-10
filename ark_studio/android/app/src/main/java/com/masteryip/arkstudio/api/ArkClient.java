/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import com.masteryip.arkstudio.model.Transcript;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.lang.reflect.Field;
import java.net.HttpURLConnection;
import java.net.ProtocolException;
import java.net.URL;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/**
 * Minimal JSON client for the ARK HTTP API.
 *
 * Every call carries the device token in {@code X-ARK-Mobile-Token} (never in
 * the URL). The client sends no {@code Origin}/{@code Referer}, which the
 * server's same-origin check treats as a non-browser caller. Plain Java so it
 * runs in JVM unit tests against an in-process HTTP server.
 */
public final class ArkClient {
    public static final String TOKEN_HEADER = "X-ARK-Mobile-Token";
    public static final String USER_AGENT = "ARKStudioAndroid/3.0";
    /** The phone's hashed device id ({@code data.DeviceId}), sent with every request. */
    public static final String DEVICE_HEADER = "X-ARK-Device";

    private static volatile String deviceId = "";
    private static final ReadCache READS = new ReadCache(() -> System.nanoTime()/1_000_000L);
    public static void clearReadCache() { READS.clear(); }

    /** Set once at start-up ({@code Accounts}); empty until then. */
    public static void setDeviceId(String id) {
        deviceId = id == null ? "" : id;
    }

    public static String deviceId() {
        return deviceId;
    }

    private final String base;
    private final String token;
    private final String expectedProject;
    private final String targetProject;
    private final int connectTimeoutMs;
    private final int readTimeoutMs;

    public ArkClient(String baseUrl, String token) {
        this(baseUrl, token, "", "", 8000, 20000);
    }

    public ArkClient(String baseUrl, String token, String expectedProject) {
        this(baseUrl, token, expectedProject, "", 8000, 20000);
    }

    private ArkClient(String baseUrl, String token, String expectedProject, String targetProject,
                      int connectTimeoutMs, int readTimeoutMs) {
        this.expectedProject = expectedProject == null ? "" : expectedProject;
        this.targetProject = targetProject == null ? "" : targetProject;
        this.base = normalizeBase(baseUrl);
        this.token = token == null ? "" : token;
        this.connectTimeoutMs = connectTimeoutMs;
        this.readTimeoutMs = readTimeoutMs;
    }

    /**
     * Returns a client scoped to {@code projectId} via {@code X-ARK-Project} (matching web
     * {@code projectRequest}), allowing cross-project reads/writes without switching active project.
     */
    public ArkClient forProject(String projectId) {
        String pid = projectId == null ? "" : projectId.trim();
        if (pid.isEmpty() || pid.equals(expectedProject)) return this;
        return new ArkClient(base, token, "", pid, connectTimeoutMs, readTimeoutMs);
    }

    /** Returns an immutable copy with custom timeouts (never mutates shared client instances). */
    public ArkClient withTimeouts(int connectMs, int readMs) {
        if (connectMs == this.connectTimeoutMs && readMs == this.readTimeoutMs) return this;
        return new ArkClient(base, token, expectedProject, targetProject, connectMs, readMs);
    }

    /** Returns a copy sharing the same credentials/project scope with custom timeouts. */
    public ArkClient copyWithTimeouts(int connectMs, int readMs) {
        return withTimeouts(connectMs, readMs);
    }

    public String getBase() {
        return base;
    }

    public String getToken() {
        return token;
    }

    /** Returns the active project header scope ({@code targetProject} if set, else {@code expectedProject}). */
    public String getProjectScope() {
        return !targetProject.isEmpty() ? targetProject : expectedProject;
    }

    /** Base URL with exactly one trailing slash and no query/fragment. */
    public static String normalizeBase(String raw) {
        String value = raw == null ? "" : raw.trim();
        int cut = value.indexOf('#');
        if (cut >= 0) value = value.substring(0, cut);
        cut = value.indexOf('?');
        if (cut >= 0) value = value.substring(0, cut);
        while (value.endsWith("/")) value = value.substring(0, value.length() - 1);
        return value + "/";
    }

    /** Absolute URL for an API path such as {@code /api/bootstrap}. */
    public String url(String path) {
        String p = path == null ? "" : path;
        while (p.startsWith("/")) p = p.substring(1);
        return base + p;
    }

    public static String enc(String value) {
        try {
            return URLEncoder.encode(value == null ? "" : value, "UTF-8").replace("+", "%20");
        } catch (java.io.UnsupportedEncodingException impossible) {
            throw new IllegalStateException(impossible);
        }
    }

    public JSONObject get(String path) throws ApiException {
        long ttl = ReadCache.lifetime(path);
        if (ttl == 0 || token.isEmpty() || expectedProject.isEmpty()) return getFresh(path);
        String key = base + "\n" + token + "\n" + expectedProject + "\n" + path;
        return READS.get(key, ttl, () -> getFresh(path));
    }

    public JSONObject getFresh(String path) throws ApiException {
        return request("GET", path, null);
    }

    public JSONObject post(String path, JSONObject body) throws ApiException {
        return request("POST", path, body == null ? new JSONObject() : body);
    }

    /**
     * Posts a lightweight side-effect (such as marking a unit/session seen) without wiping the
     * shared read cache for {@code /api/me/board}, {@code /api/bootstrap}, {@code /api/topics},
     * or {@code /api/graph/snapshot}.
     */
    public JSONObject postNoInvalidate(String path, JSONObject body) throws ApiException {
        return request("POST", path, body == null ? new JSONObject() : body, null, false);
    }

    /** Choose steer or continue using the current state, even when the displayed card is stale. */
    public JSONObject replyToSession(String id, String text) throws ApiException, JSONException {
        String path = "/api/agent-sessions/" + enc(id);
        JSONObject run = get(path).getJSONObject("session");
        return post(path + "/" + Transcript.composerMode(run), new JSONObject().put("text", text));
    }

    public JSONObject patch(String path, JSONObject body) throws ApiException {
        return request("PATCH", path, body == null ? new JSONObject() : body);
    }

    public JSONObject delete(String path) throws ApiException {
        return request("DELETE", path, null);
    }

    // ------------------------------------------------------------- sign-in

    /** {@code POST /api/mobile/login}: password in, device token out (password never kept). */
    public static JSONObject login(String baseUrl, String username, String password,
                                   boolean readOnly, String device) throws ApiException {
        JSONObject body = new JSONObject();
        try {
            body.put("username", username == null ? "" : username.trim());
            body.put("password", password == null ? "" : password);
            body.put("permission", readOnly ? "read_only" : "full");
            if (device != null && !device.isEmpty()) body.put("device", device);
            if (!deviceId.isEmpty()) body.put("device_id", deviceId);
        } catch (JSONException impossible) {
            throw new IllegalStateException(impossible);
        }
        return new ArkClient(baseUrl, null).request("POST", "/api/mobile/login", body);
    }

    /**
     * {@code POST /api/mobile/pair/claim}: one-time QR code in, device token out.
     * Through a Cloudflare Tunnel the server answers 202 with {@code pending},
     * {@code claim_id}, {@code claim_secret} and {@code confirm_code} instead
     * (see {@link #isPending}); the phone then polls {@link #claimStatus}.
     */
    public static JSONObject claim(String baseUrl, String code) throws ApiException {
        return claim(baseUrl, code, null);
    }

    public static JSONObject claim(String baseUrl, String code, String device) throws ApiException {
        JSONObject body = new JSONObject();
        try {
            body.put("token", code == null ? "" : code);
            if (device != null && !device.isEmpty()) body.put("device", device);
            if (!deviceId.isEmpty()) body.put("device_id", deviceId);
        } catch (JSONException impossible) {
            throw new IllegalStateException(impossible);
        }
        return new ArkClient(baseUrl, null).request("POST", "/api/mobile/pair/claim", body);
    }

    /**
     * {@code POST /api/mobile/pair/claim/status}: still pending (202, same shape
     * without the secret), the claim result with {@code mobile_token} once the
     * computer confirmed, 403 {@code PAIRING_REJECTED} or 401
     * {@code PAIRING_CONFIRM_EXPIRED}.
     */
    public static JSONObject claimStatus(String baseUrl, String code, String claimId, String claimSecret)
            throws ApiException {
        JSONObject body = new JSONObject();
        try {
            body.put("code", code == null ? "" : code);
            body.put("claim_id", claimId == null ? "" : claimId);
            body.put("claim_secret", claimSecret == null ? "" : claimSecret);
        } catch (JSONException impossible) {
            throw new IllegalStateException(impossible);
        }
        return new ArkClient(baseUrl, null).withTimeouts(10000, 15000)
                .request("POST", "/api/mobile/pair/claim/status", body);
    }

    /** Withdraws a claim that waits for the computer (the phone cancelled). */
    public static JSONObject cancelClaim(String baseUrl, String claimId, String claimSecret) throws ApiException {
        JSONObject body = new JSONObject();
        try {
            body.put("claim_id", claimId == null ? "" : claimId);
            body.put("claim_secret", claimSecret == null ? "" : claimSecret);
            body.put("cancel", true);
        } catch (JSONException impossible) {
            throw new IllegalStateException(impossible);
        }
        return new ArkClient(baseUrl, null).withTimeouts(10000, 15000)
                .request("POST", "/api/mobile/pair/claim/status", body);
    }

    /** A claim waiting for the computer's confirmation (no token yet). */
    public static boolean isPending(JSONObject response) {
        return response != null && response.optBoolean("pending", false)
                && response.optString("mobile_token", "").isEmpty();
    }

    /**
     * {@code GET /api/mobile/identity?nonce=…} without the device token: a new
     * address is checked before the token is sent there.
     */
    public static JSONObject identity(String baseUrl, String nonce) throws ApiException {
        return new ArkClient(baseUrl, null).withTimeouts(10000, 15000)
                .get("/api/mobile/identity?nonce=" + enc(nonce));
    }

    // ------------------------------------------------------------- transport

    public JSONObject request(String method, String path, JSONObject body) throws ApiException {
        return request(method, path, body, null);
    }

    /**
     * Cancellable transport handle for long-lived streaming HTTP requests (T-0548).
     * Calling {@link #cancel()} marks the stream cancelled and immediately invokes
     * {@link HttpURLConnection#disconnect()} on any active socket so blocked reads unblock.
     */
    public static final class StreamCancelHandle {
        private volatile boolean cancelled;
        private volatile HttpURLConnection activeConnection;

        public boolean isCancelled() {
            return cancelled;
        }

        void attach(HttpURLConnection conn) {
            activeConnection = conn;
            if (cancelled && conn != null) {
                try { conn.disconnect(); } catch (Throwable ignored) {}
            }
        }

        void detach(HttpURLConnection conn) {
            if (activeConnection == conn) activeConnection = null;
        }

        public void cancel() {
            cancelled = true;
            HttpURLConnection conn = activeConnection;
            if (conn != null) {
                try { conn.disconnect(); } catch (Throwable ignored) {}
            }
        }
    }

    /** The server persists the exchange before emitting the terminal done event. */
    public JSONObject chatStream(JSONObject body, java.util.function.Consumer<JSONObject> onEvent) throws ApiException {
        return chatStream(body, onEvent, null);
    }

    /** Cancellable variant of {@link #chatStream(JSONObject, java.util.function.Consumer)}. */
    public JSONObject chatStream(JSONObject body, java.util.function.Consumer<JSONObject> onEvent,
                                 StreamCancelHandle cancel) throws ApiException {
        return request("POST", "/api/chat/stream", body, onEvent, true, cancel);
    }

    /**
     * Attaches to an in-flight detached Assistant run (T-0415) and replays buffered + live events.
     * Emits terminal {@code done} if completed during attach, or {@code idle} if no run is active.
     */
    public JSONObject chatAttachStream(String streamId, java.util.function.Consumer<JSONObject> onEvent) throws ApiException {
        return chatAttachStream(streamId, onEvent, null);
    }

    /** Cancellable variant of {@link #chatAttachStream(String, java.util.function.Consumer)}. */
    public JSONObject chatAttachStream(String streamId, java.util.function.Consumer<JSONObject> onEvent,
                                       StreamCancelHandle cancel) throws ApiException {
        String id = streamId == null ? "" : streamId.trim();
        String path = id.isEmpty() ? "/api/chat/stream" : "/api/chat/stream?stream_id=" + enc(id);
        return request("GET", path, null, onEvent, false, cancel);
    }

    /** Requests server-side cancellation of the active Assistant run (T-0397/T-0415). */
    public JSONObject chatStop(String streamId) throws ApiException {
        JSONObject body = new JSONObject();
        String id = streamId == null ? "" : streamId.trim();
        if (!id.isEmpty()) {
            try { body.put("stream_id", id); } catch (JSONException ignored) {}
        }
        return request("POST", "/api/chat/stop", body, null, false);
    }

    /** Sends a mid-turn steering message (with optional attachments) into the active Assistant run (T-0397/T-0415). */
    public JSONObject chatSteer(JSONObject body) throws ApiException {
        return request("POST", "/api/chat/steer", body == null ? new JSONObject() : body, null, false);
    }

    static JSONObject readChatStream(InputStream stream, java.util.function.Consumer<JSONObject> onEvent)
            throws IOException, ApiException {
        return readChatStream(stream, onEvent, null);
    }

    static JSONObject readChatStream(InputStream stream, java.util.function.Consumer<JSONObject> onEvent,
                                     StreamCancelHandle cancel)
            throws IOException, ApiException {
        try (java.io.BufferedReader reader = new java.io.BufferedReader(
                new java.io.InputStreamReader(stream, StandardCharsets.UTF_8))) {
            String line;
            while (true) {
                if (cancel != null && cancel.isCancelled()) {
                    throw new ApiException(0, "STREAM_CANCELLED", "Stream cancelled");
                }
                line = reader.readLine();
                if (line == null) break;
                if (cancel != null && cancel.isCancelled()) {
                    throw new ApiException(0, "STREAM_CANCELLED", "Stream cancelled");
                }
                if (line.trim().isEmpty()) continue;
                JSONObject event = parse(line);
                if (event == null) throw new ApiException(-1, "INVALID_STREAM", "Invalid assistant response");
                switch (event.optString("type")) {
                    case "error": {
                        String code = event.optString("code", "").trim();
                        if (code.isEmpty()) code = "CHAT_ERROR";
                        String msg = event.optString("message", "").trim();
                        if (msg.isEmpty()) msg = event.optString("error", "").trim();
                        if (msg.isEmpty()) msg = "Assistant API error";
                        int status = event.optInt("status", -1);
                        throw new ApiException(status, code, msg);
                    }
                    case "done":
                        if (event.optJSONObject("assistant") == null) throw new ApiException(-1, "INVALID_STREAM", "Missing assistant response");
                        return event;
                    case "idle":
                        return event;
                    default:
                        if (onEvent != null) onEvent.accept(event);
                }
            }
            if (cancel != null && cancel.isCancelled()) {
                throw new ApiException(0, "STREAM_CANCELLED", "Stream cancelled");
            }
            throw new ApiException(-1, "STREAM_INTERRUPTED", "The assistant response was interrupted");
        }
    }

    private JSONObject request(String method, String path, JSONObject body,
                               java.util.function.Consumer<JSONObject> onEvent) throws ApiException {
        boolean mutation = !("GET".equals(method) || "HEAD".equals(method));
        return request(method, path, body, onEvent, mutation, null);
    }

    private JSONObject request(String method, String path, JSONObject body,
                               java.util.function.Consumer<JSONObject> onEvent,
                               boolean invalidateCache) throws ApiException {
        return request(method, path, body, onEvent, invalidateCache, null);
    }

    private JSONObject request(String method, String path, JSONObject body,
                               java.util.function.Consumer<JSONObject> onEvent,
                               boolean invalidateCache,
                               StreamCancelHandle cancel) throws ApiException {
        if (cancel != null && cancel.isCancelled()) {
            throw new ApiException(0, "STREAM_CANCELLED", "Stream cancelled");
        }
        if (invalidateCache) clearReadCache();
        HttpURLConnection connection = null;
        try {
            connection = (HttpURLConnection) new URL(url(path)).openConnection();
            if (cancel != null) {
                cancel.attach(connection);
                if (cancel.isCancelled()) {
                    throw new ApiException(0, "STREAM_CANCELLED", "Stream cancelled");
                }
            }
            connection.setConnectTimeout(connectTimeoutMs);
            connection.setReadTimeout(readTimeoutMs);
            connection.setInstanceFollowRedirects(false);
            connection.setUseCaches(false);
            setMethod(connection, method);
            connection.setRequestProperty("Accept", "application/json");
            connection.setRequestProperty("User-Agent", USER_AGENT);
            if (!token.isEmpty()) connection.setRequestProperty(TOKEN_HEADER, token);
            if (!expectedProject.isEmpty()) connection.setRequestProperty("X-ARK-Expected-Project", expectedProject);
            if (!targetProject.isEmpty()) connection.setRequestProperty("X-ARK-Project", targetProject);
            if (!deviceId.isEmpty()) connection.setRequestProperty(DEVICE_HEADER, deviceId);
            if (body != null) {
                byte[] bytes = body.toString().getBytes(StandardCharsets.UTF_8);
                connection.setDoOutput(true);
                connection.setRequestProperty("Content-Type", "application/json; charset=utf-8");
                // Stream only large uploads; buffered small bodies keep error
                // bodies readable for 401 responses on every HTTP stack.
                if (bytes.length > 256 * 1024) connection.setFixedLengthStreamingMode(bytes.length);
                try (OutputStream out = connection.getOutputStream()) {
                    out.write(bytes);
                }
            }
            int status = connection.getResponseCode();
            InputStream stream = status >= 400 ? connection.getErrorStream() : connection.getInputStream();
            if (onEvent != null && status >= 200 && status < 300 && stream != null)
                return readChatStream(stream, onEvent, cancel);
            String text = stream == null ? "" : readAll(stream);
            if (status >= 300 && status < 400) {
                // The login gate redirects browsers; for the API it means "sign in".
                throw new ApiException(401, "AUTH_REQUIRED", "Sign in again.");
            }
            JSONObject json = parse(text);
            if (json == null && cloudflareDown(status, connection.getHeaderField("Server"), text)) {
                throw new ApiException(status, ApiException.TUNNEL_DOWN,
                        "Cloudflare could not reach this server (HTTP " + status + ").");
            }
            if (status >= 400) {
                throw errorFrom(status, json, connection.getHeaderField("Retry-After"));
            }
            return json == null ? new JSONObject() : json;
        } catch (ApiException failed) {
            if (failed.getStatus() == 401 || failed.getStatus() == 403 || "MOBILE_PROJECT_CHANGED".equals(failed.getCode())) clearReadCache();
            throw failed;
        } catch (IOException failed) {
            if (cancel != null && cancel.isCancelled()) {
                throw new ApiException(0, "STREAM_CANCELLED", "Stream cancelled", 0, failed);
            }
            throw new ApiException(0, ApiException.NETWORK,
                    failed.getMessage() == null ? failed.getClass().getSimpleName() : failed.getMessage(),
                    0, failed);
        } finally {
            if (cancel != null) cancel.detach(connection);
            if (invalidateCache) clearReadCache();
            if (connection != null) connection.disconnect();
        }
    }

    /**
     * A Cloudflare error page instead of ARK's JSON: the tunnel behind the
     * address is gone (530 / error 1033 when a quick tunnel stopped) or
     * cloudflared cannot reach ARK (502, 504, 52x).
     */
    public static boolean cloudflareDown(int status, String serverHeader, String body) {
        if (status < 400) return false;
        String server = serverHeader == null ? "" : serverHeader.toLowerCase(java.util.Locale.ROOT);
        String text = body == null ? "" : body.toLowerCase(java.util.Locale.ROOT);
        boolean cloudflare = server.contains("cloudflare") || text.contains("cloudflare");
        if (status == 530) return true;
        if (!cloudflare) return false;
        return status == 502 || status == 503 || status == 504 || (status >= 520 && status <= 527)
                || status == 404 && (text.contains("error 1033") || text.contains("tunnel"))
                || text.contains("error 1033") || text.contains("error code: 1033");
    }

    static ApiException errorFrom(int status, JSONObject json, String retryAfter) {
        String code = "HTTP_" + status;
        String message = "HTTP " + status;
        if (json != null) {
            JSONObject error = json.optJSONObject("error");
            if (error != null) {
                code = error.optString("code", code);
                message = error.optString("message", message);
            } else if (json.has("error")) {
                message = json.optString("error", message);
            }
        }
        int retry = 0;
        try {
            retry = retryAfter == null ? 0 : Integer.parseInt(retryAfter.trim());
        } catch (NumberFormatException ignored) {
            retry = 0;
        }
        return new ApiException(status, code, message, retry, null);
    }

    private static JSONObject parse(String text) {
        if (text == null || text.trim().isEmpty()) return null;
        try {
            return new JSONObject(text);
        } catch (JSONException notJson) {
            return null;
        }
    }

    static String readAll(InputStream stream) throws IOException {
        try (InputStream in = stream) {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buffer = new byte[8192];
            int read;
            while ((read = in.read(buffer)) != -1) out.write(buffer, 0, read);
            return new String(out.toByteArray(), StandardCharsets.UTF_8);
        }
    }

    /**
     * Android's HttpURLConnection accepts PATCH; the desktop JDK used by unit
     * tests does not, so fall back to setting the field directly.
     */
    private static void setMethod(HttpURLConnection connection, String method) throws ProtocolException {
        try {
            connection.setRequestMethod(method);
        } catch (ProtocolException unsupported) {
            try {
                Field field = HttpURLConnection.class.getDeclaredField("method");
                field.setAccessible(true);
                field.set(connection, method);
            } catch (ReflectiveOperationException | RuntimeException failed) {
                throw unsupported;
            }
        }
    }
}
