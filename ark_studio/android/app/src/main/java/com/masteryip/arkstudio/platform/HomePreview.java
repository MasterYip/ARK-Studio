/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import android.content.Context;
import android.content.SharedPreferences;
import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.SessionStatus;
import org.json.JSONArray;
import org.json.JSONObject;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** Stores only the project caption and aggregate counters of a verified mobile session. */
public final class HomePreview {
    private static final String FILE = "home_preview";
    private static final long MAX_AGE = 10 * 60_000L;
    private static final ExecutorService WRITER = Executors.newSingleThreadExecutor();
    private static long generation;
    private static String lastValue;
    private static long lastAt;

    private HomePreview() {}

    public static AccountSession verified(AccountSession old, JSONObject status) throws ApiException {
        if (status == null || !status.has("authenticated"))
            throw new ApiException(502, "INVALID_SESSION_STATUS", "Missing mobile session status.");
        if (!SessionStatus.signedIn(status))
            throw new ApiException(401, "MOBILE_TOKEN_INVALID", "Sign in again.");
        JSONObject project = status.optJSONObject("project");
        String permission = status.optString("permission");
        if (project == null || project.optString("id").isEmpty()
                || !("read_only".equals(permission) || "full".equals(permission)))
            throw new ApiException(403, "NO_PROJECT_ACCESS", "Project access is unavailable.");
        if ((status.isNull("user") || status.optString("user").isEmpty()) && !old.user.isEmpty())
            throw new ApiException(401, "AUTH_REQUIRED", "Sign in again.");
        return SessionStatus.apply(old, status).withProject(project.optString("id"),
                project.optString("name"), permission, status.isNull("access") ? "" : status.optString("access"));
    }

    public static boolean sameScope(AccountSession a, AccountSession b) {
        return a != null && b != null && a.serverUrl.equals(b.serverUrl) && a.token.equals(b.token)
                && a.signedInAt == b.signedInAt && a.user.equals(b.user) && a.projectId.equals(b.projectId)
                && a.permission.equals(b.permission) && a.projectAccess.equals(b.projectAccess);
    }

    private static String scope(AccountSession s) throws Exception {
        byte[] digest = MessageDigest.getInstance("SHA-256").digest(s.token.getBytes(StandardCharsets.UTF_8));
        return new JSONArray().put(s.serverUrl).put(s.user).put(s.projectId).put(s.signedInAt)
                .put(s.permission).put(s.projectAccess)
                .put(android.util.Base64.encodeToString(digest, android.util.Base64.NO_WRAP)).toString();
    }

    public static synchronized void clear(Context c) {
        generation++;
        lastValue = null;
        lastAt = 0;
        c.getSharedPreferences(FILE, 0).edit().clear().apply();
    }

    public static JSONObject read(Context c, AccountSession session) {
        try {
            SharedPreferences prefs = c.getSharedPreferences(FILE, 0);
            long at = prefs.getLong("at", 0);
            long age = System.currentTimeMillis() - at;
            String encrypted = prefs.getString("value", null);
            if (age < 0 || age >= MAX_AGE || encrypted == null) return null;
            String plain = new SecureStorage.KeystoreCipher().decrypt(encrypted);
            JSONObject value = new JSONObject(plain);
            if (!scope(session).equals(value.optString("scope"))) return null;
            synchronized (HomePreview.class) {
                if (!encrypted.equals(prefs.getString("value", null))) return null;
                lastValue = plain;
                lastAt = at;
            }
            return value;
        } catch (Exception ignored) {
            return null;
        }
    }

    /** Called only after the verified result is accepted by the current screen. */
    public static synchronized void save(Context context, AccountSession session, JSONObject boot, JSONObject dashboard) {
        Context app = context.getApplicationContext();
        long request = ++generation;
        WRITER.execute(() -> {
            try {
                JSONObject value = new JSONObject().put("scope", scope(session));
                JSONObject summary = boot.optJSONObject("summary");
                if (summary != null)
                    value.put("summary", new JSONObject().put("name", summary.optString("name", session.projectName))
                            .put("description", summary.optString("description")));
                value.put("stats", boot.optJSONObject("stats"));
                if (dashboard != null) {
                    JSONObject metrics = new JSONObject().put("kpis", dashboard.optJSONObject("kpis"));
                    com.masteryip.arkstudio.model.HomePulseModel pulse =
                            com.masteryip.arkstudio.model.HomePulseModel.fromOverview(dashboard);
                    if (pulse != null) metrics.put("runtime_pulse", pulse.toCompactCacheJson());
                    value.put("metrics", metrics);
                }
                String plain = value.toString();
                if (plain.length() > 96 * 1024) return;
                long now = System.currentTimeMillis();
                synchronized (HomePreview.class) {
                    if (request != generation || (plain.equals(lastValue) && now >= lastAt && now - lastAt < MAX_AGE / 2)) return;
                }
                String sealed = new SecureStorage.KeystoreCipher().encrypt(plain);
                synchronized (HomePreview.class) {
                    if (request != generation) return;
                    app.getSharedPreferences(FILE, 0).edit().putLong("at", now).putString("value", sealed).apply();
                    lastValue = plain;
                    lastAt = now;
                }
            } catch (Exception ignored) {
                // Live content does not depend on the encrypted preview.
            }
        });
    }
}
