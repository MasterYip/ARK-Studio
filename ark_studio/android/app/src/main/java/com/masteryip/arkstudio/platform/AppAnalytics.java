/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.Build;

import com.masteryip.arkstudio.BuildConfig;
import com.masteryip.arkstudio.ui.Async;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.IOException;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.UUID;

/**
 * Privacy-preserving anonymous usage analytics via GA4 Measurement Protocol
 * (pure HTTPS JSON over {@link HttpURLConnection}, zero third-party SDKs,
 * zero extra permissions, T-1019 / D-0878 / D-0879).
 *
 * <p>Credentials are injected strictly at build time via
 * {@code ARK_GA4_MEASUREMENT_ID} and {@code ARK_GA4_API_SECRET}. Unconfigured
 * builds perform zero network requests. Store builds strictly respect
 * {@link PrivacyConsent#isPending(Context)} and never send traffic before
 * explicit consent.</p>
 */
public final class AppAnalytics {
    public static final String GA4_ENDPOINT = "https://www.google-analytics.com/mp/collect";
    public static final long THROTTLE_MS = 24L * 60L * 60L * 1000L;
    private static final int TIMEOUT_MS = 5000;

    private static final String PREFS = "ark_usage_analytics";
    private static final String KEY_ENABLED = "analytics_enabled";
    private static final String KEY_CLIENT_ID = "analytics_client_id";
    private static final String KEY_LAST_SENT_MS = "analytics_last_sent_ms";

    private AppAnalytics() {
    }

    /** Pure helper: credentials must both be non-blank. */
    public static boolean isConfigured(String measurementId, String apiSecret) {
        return measurementId != null && !measurementId.trim().isEmpty()
                && apiSecret != null && !apiSecret.trim().isEmpty();
    }

    /** Pure helper: opt-in, privacy-consented, and 24h-throttled gate. */
    public static boolean shouldReport(
            boolean enabled,
            boolean consentPending,
            long lastSentMs,
            long nowMs) {
        if (!enabled || consentPending) return false;
        return lastSentMs <= 0L || (nowMs - lastSentMs) >= THROTTLE_MS;
    }

    /** Pure helper: constructs the Measurement Protocol request URL. */
    public static String buildEndpointUrl(String baseEndpoint, String measurementId, String apiSecret) {
        String ep = baseEndpoint == null ? "" : baseEndpoint.trim();
        String mid = measurementId == null ? "" : measurementId.trim();
        String sec = apiSecret == null ? "" : apiSecret.trim();
        if (ep.isEmpty() || mid.isEmpty() || sec.isEmpty()) return "";
        try {
            String sep = ep.contains("?") ? "&" : "?";
            return ep + sep
                    + "measurement_id=" + URLEncoder.encode(mid, "UTF-8")
                    + "&api_secret=" + URLEncoder.encode(sec, "UTF-8");
        } catch (IOException e) {
            return "";
        }
    }

    /**
     * Pure helper: builds strictly allowlisted anonymous GA4 JSON payload.
     * Never includes server URLs, project names, paths, prompts, or user IDs.
     */
    public static String buildLaunchPayloadJson(
            String clientId,
            String appVersion,
            int versionCode,
            String flavor,
            int androidSdk,
            String locale) {
        try {
            JSONObject params = new JSONObject();
            params.put("app_version", safe(appVersion));
            params.put("version_code", versionCode);
            params.put("platform", "android");
            params.put("flavor", safe(flavor));
            params.put("android_sdk", androidSdk);
            params.put("locale", safe(locale));
            params.put("engagement_time_msec", 100);

            JSONObject event = new JSONObject();
            event.put("name", "app_launch");
            event.put("params", params);

            JSONArray events = new JSONArray();
            events.put(event);

            JSONObject root = new JSONObject();
            root.put("client_id", safe(clientId));
            root.put("non_personalized_ads", true);
            root.put("events", events);
            return root.toString();
        } catch (JSONException e) {
            return "";
        }
    }

    /** Sends the JSON body over HTTP(S). Runs strictly on background threads. */
    public static boolean sendPayload(String endpointUrl, String jsonBody) {
        if (endpointUrl == null || endpointUrl.isEmpty() || jsonBody == null || jsonBody.isEmpty()) {
            return false;
        }
        HttpURLConnection conn = null;
        try {
            byte[] bytes = jsonBody.getBytes(StandardCharsets.UTF_8);
            conn = (HttpURLConnection) new URL(endpointUrl).openConnection();
            conn.setRequestMethod("POST");
            conn.setConnectTimeout(TIMEOUT_MS);
            conn.setReadTimeout(TIMEOUT_MS);
            conn.setDoOutput(true);
            conn.setRequestProperty("Content-Type", "application/json; charset=utf-8");
            conn.setFixedLengthStreamingMode(bytes.length);
            try (OutputStream out = conn.getOutputStream()) {
                out.write(bytes);
            }
            int code = conn.getResponseCode();
            return code >= 200 && code < 300;
        } catch (IOException ignored) {
            return false;
        } finally {
            if (conn != null) conn.disconnect();
        }
    }

    public static boolean isEnabled(Context c) {
        if (c == null) return true;
        return prefs(c).getBoolean(KEY_ENABLED, true);
    }

    public static void setEnabled(Context c, boolean enabled) {
        if (c == null) return;
        prefs(c).edit().putBoolean(KEY_ENABLED, enabled).apply();
    }

    /** Clears locally stored random analytics ID and throttle timestamp (e.g. consent withdrawal). */
    public static void resetLocalData(Context c) {
        if (c == null) return;
        prefs(c).edit().remove(KEY_CLIENT_ID).remove(KEY_LAST_SENT_MS).apply();
    }

    /**
     * Fire-and-forget daily launch ping. Always off main thread and strictly
     * gated on build credentials, user preference, and PrivacyConsent.
     */
    public static void maybeReportLaunch(Context c) {
        if (c == null) return;
        final String mid = BuildConfig.GA4_MEASUREMENT_ID;
        final String sec = BuildConfig.GA4_API_SECRET;
        if (!isConfigured(mid, sec)) return;
        final Context app = c.getApplicationContext();
        Async.runBackground(() -> {
            if (PrivacyConsent.isPending(app)) return;
            SharedPreferences sp = prefs(app);
            boolean enabled = sp.getBoolean(KEY_ENABLED, true);
            long lastSent = sp.getLong(KEY_LAST_SENT_MS, 0L);
            long now = System.currentTimeMillis();
            if (!shouldReport(enabled, false, lastSent, now)) return;

            String cid = sp.getString(KEY_CLIENT_ID, "");
            if (cid == null || cid.trim().isEmpty()) {
                cid = UUID.randomUUID().toString();
            }
            sp.edit()
                    .putString(KEY_CLIENT_ID, cid)
                    .putLong(KEY_LAST_SENT_MS, now)
                    .apply();

            String lang = Locale.getDefault().getLanguage();
            String coarseLocale = "zh".equalsIgnoreCase(lang) ? "zh" : "en";
            String flavor = BuildConfig.STORE_BUILD ? "store" : "direct";
            String url = buildEndpointUrl(GA4_ENDPOINT, mid, sec);
            String body = buildLaunchPayloadJson(
                    cid,
                    BuildConfig.VERSION_NAME,
                    BuildConfig.VERSION_CODE,
                    flavor,
                    Build.VERSION.SDK_INT,
                    coarseLocale);
            // Re-check consent & opt-out right before network send to avoid a
            // narrow race with concurrent consent withdrawal or settings toggle.
            if (PrivacyConsent.isPending(app) || !isEnabled(app)) return;
            sendPayload(url, body);
        });
    }

    private static SharedPreferences prefs(Context c) {
        return c.getApplicationContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}
