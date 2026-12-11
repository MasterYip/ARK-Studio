/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.annotation.SuppressLint;
import android.content.res.Configuration;
import android.net.Uri;
import android.webkit.WebChromeClient;
import android.webkit.WebMessage;
import android.webkit.WebMessagePort;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

import androidx.activity.OnBackPressedCallback;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;
import java.util.function.Consumer;

/** A packaged graph canvas. Only the app's own document receives the native action port. */
final class ForceSurface extends WebView {
    private static final String ORIGIN = "https://appassets.androidplatform.net";
    private static final long APPEARANCE_CACHE_TTL_MS = 60_000L;
    private static final java.util.concurrent.ConcurrentHashMap<String, CachedAppearance> APPEARANCE_CACHE =
            new java.util.concurrent.ConcurrentHashMap<>();

    private static final class CachedAppearance {
        final JSONObject data;
        final String signature;
        final long fetchedAtMs;

        CachedAppearance(JSONObject data, String signature, long fetchedAtMs) {
            this.data = data;
            this.signature = signature;
            this.fetchedAtMs = fetchedAtMs;
        }
    }

    private final String pageUrl;
    private final boolean simpleMapChrome;
    private final Consumer<JSONObject> events;
    private final OnBackPressedCallback graphBack;
    private WebMessagePort port;
    private JSONObject pending, latest, environment;
    private String environmentSignature = "";
    private boolean ready, released, threeOpen, filtersOpen, overlayBackEnabled, hostActive = true;

    ForceSurface(BaseActivity owner, Consumer<JSONObject> events) {
        this(owner, events, false, false);
    }

    ForceSurface(BaseActivity owner, Consumer<JSONObject> events, boolean resources) {
        this(owner, events, resources, false);
    }

    @SuppressLint("SetJavaScriptEnabled")
    ForceSurface(BaseActivity owner, Consumer<JSONObject> events, boolean resources, boolean simpleMapChrome) {
        super(owner);
        this.simpleMapChrome = simpleMapChrome;
        ThemeGuard.afterWebViewCreated(owner);
        setLayerType(LAYER_TYPE_HARDWARE, null);
        setBackgroundColor(Ui.bg(owner));
        final boolean initialDark = (owner.getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
        this.events = events;
        pageUrl = ORIGIN + (resources ? "/assets/force/resources.html" : "/assets/force/index.html");
        graphBack = new OnBackPressedCallback(false) {
            @Override public void handleOnBackPressed() {
                if (ready && !released && isShown()) {
                    evaluateJavascript("window.arkForce.back()", result -> {
                        if ("true".equals(result)) {
                            owner.resetServerListBackGate();
                            return;
                        }
                        if (released) return;
                        threeOpen = false;
                        filtersOpen = false;
                        overlayBackEnabled = false;
                        syncBackCallback();
                        owner.getOnBackPressedDispatcher().onBackPressed();
                    });
                } else {
                    setEnabled(false);
                    try {
                        owner.getOnBackPressedDispatcher().onBackPressed();
                    } finally {
                        syncBackCallback();
                    }
                }
            }
        };
        if (!resources) owner.getOnBackPressedDispatcher().addCallback(owner, graphBack);
        WebSettings config = getSettings();
        config.setAllowFileAccess(false);
        config.setAllowContentAccess(false);
        config.setJavaScriptEnabled(true);
        config.setDomStorageEnabled(true);
        config.setCacheMode(WebSettings.LOAD_NO_CACHE);
        setHorizontalScrollBarEnabled(false);
        setVerticalScrollBarEnabled(false);
        setWebChromeClient(new WebChromeClient());
        setWebViewClient(new WebViewClient() {
            @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                Uri uri = request.getUrl();
                String path = uri.getPath();
                if (!"https".equals(uri.getScheme()) || !"appassets.androidplatform.net".equals(uri.getAuthority())
                        || path == null || !path.matches("/assets/force/[a-zA-Z0-9_./-]+") || path.contains(".."))
                    return missing();
                if (path.startsWith("/assets/force/inline/")) {
                    if (!path.matches("/assets/force/inline/(unit|project)/[0-9]{1,18}")) return missing();
                    String id = uri.getLastPathSegment();
                    String source = "/api/media/" + (path.contains("/inline/project/") ? "project/" : "") + id + "/raw";
                    try {
                        WebResourceResponse image = Images.raster(owner.api, source, 768, owner.activeMediaProjectId());
                        return image == null ? missing() : image;
                    } catch (Exception unavailable) { return missing(); }
                }
                String mime = path.endsWith(".html") ? "text/html" : path.endsWith(".js") ? "text/javascript"
                        : path.endsWith(".css") ? "text/css" : path.endsWith(".svg") ? "image/svg+xml"
                        : path.endsWith(".woff2") ? "font/woff2" : "application/octet-stream";
                try {
                    java.io.InputStream stream = owner.getAssets().open(path.substring("/assets/".length()));
                    if ("text/html".equals(mime) && (initialDark || simpleMapChrome)) {
                        try (java.io.BufferedReader reader = new java.io.BufferedReader(
                                new java.io.InputStreamReader(stream, java.nio.charset.StandardCharsets.UTF_8))) {
                            StringBuilder html = new StringBuilder();
                            for (String line; (line = reader.readLine()) != null;) html.append(line).append('\n');
                            String patched = html.toString();
                            if (initialDark) {
                                patched = patched.replace("data-theme=\"light\"", "data-theme=\"dark\"");
                            }
                            if (simpleMapChrome) {
                                patched = patched.replace("<html ", "<html class=\"ark-simple-map\" ");
                            }
                            stream = new java.io.ByteArrayInputStream(patched.getBytes(java.nio.charset.StandardCharsets.UTF_8));
                        }
                    }
                    return new WebResourceResponse(mime, mime.startsWith("text/") ? "utf-8" : null, stream);
                } catch (IOException ignored) { return missing(); }
            }

            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return true;
            }

            @Override public void onPageFinished(WebView view, String url) {
                if (released || !pageUrl.equals(url)) return;
                if (port != null) port.close();
                WebMessagePort[] pair = createWebMessageChannel();
                WebMessagePort localPort = pair[0];
                port = localPort;
                localPort.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
                    @Override public void onMessage(WebMessagePort channel, WebMessage message) {
                        if (released || port != localPort || message.getData() == null) return;
                        try {
                            JSONObject event = new JSONObject(message.getData());
                            if ("layout".equals(event.optString("type")) && latest != null
                                    && GraphModel.fromWebLayout(event.optString("layout")) != null)
                                latest.put("layout", event.getString("layout"));
                            if (!resources && "dimension".equals(event.optString("type"))) {
                                threeOpen = event.optBoolean("three");
                                syncBackCallback();
                                return;
                            }
                            if (!resources && "backState".equals(event.optString("type"))) {
                                overlayBackEnabled = event.optBoolean("enabled");
                                syncBackCallback();
                                return;
                            }
                            if (!resources && "filtersOpen".equals(event.optString("type"))) {
                                filtersOpen = event.optBoolean("open");
                                syncBackCallback();
                                events.accept(event);
                                return;
                            }
                            if ("ready".equals(event.optString("type"))) {
                                ready = true;
                                flush();
                            } else if (!resources && "graphOperation".equals(event.optString("type"))) {
                                int id = event.getInt("id");
                                boolean readOnly = owner.session.isReadOnly() || latest == null || latest.optBoolean("readOnly");
                                Async.run(owner, () -> GraphEdits.execute(owner.api, event, readOnly),
                                        value -> graphReply(localPort, id, value, null),
                                        error -> graphReply(localPort, id, null, error.getMessage()));
                            } else if (!resources && "activity".equals(event.optString("type"))) {
                                int days = Math.min(365, Math.max(1, event.optInt("days", 7)));
                                Async.run(owner, () -> owner.api.get("/api/graph/activity?days=" + days),
                                        reply -> activity(days, reply), error -> activity(days, new JSONObject()));
                            } else events.accept(event);
                        } catch (JSONException ignored) { /* A malformed event has no action. */ }
                    }
                });
                postWebMessage(new WebMessage("ark-force-connect", new WebMessagePort[] {pair[1]}), Uri.parse(ORIGIN));
            }
        });
        loadUrl(pageUrl);
        refreshAppearance(owner);
    }

    private void graphReply(WebMessagePort channel, int id, JSONObject data, String error) {
        if (released || channel != port) return;
        try {
            JSONObject reply = new JSONObject().put("id", id).put("result", data).put("error", error);
            channel.postMessage(new WebMessage(reply.toString()));
        } catch (JSONException ignored) { }
    }

    private static JSONObject optional(ArkClient api, String path) throws ApiException {
        try {
            return api.get(path);
        } catch (ApiException e) {
            if (e.isSignedOut()) throw e;
            return new JSONObject();
        }
    }

    private static JSONObject awaitOptional(Future<JSONObject> fut) throws Exception {
        if (fut == null) return new JSONObject();
        try {
            JSONObject out = fut.get(15, java.util.concurrent.TimeUnit.SECONDS);
            return out == null ? new JSONObject() : out;
        } catch (java.util.concurrent.TimeoutException e) {
            fut.cancel(true);
            return new JSONObject();
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw (ApiException) cause;
            }
            return new JSONObject();
        }
    }

    void setHostActive(boolean active) {
        if (hostActive == active) return;
        hostActive = active;
        syncBackCallback();
    }

    private void syncBackCallback() {
        graphBack.setEnabled(hostActive && (threeOpen || filtersOpen || overlayBackEnabled));
    }

    static String safeJson(JSONObject data) {
        return (data == null ? "{}" : data.toString())
                .replace("\u2028", "\\u2028")
                .replace("\u2029", "\\u2029");
    }

    static String appearanceSignature(JSONObject data) {
        if (data == null) return "";
        JSONArray fields = new JSONArray();
        for (String key : new String[] {"displayPrefs", "settings", "personalAppearance", "vocab", "users"}) {
            fields.put(data.opt(key));
        }
        return fields.toString();
    }

    void resetEnvironment() {
        if (ready && !released) {
            evaluateJavascript("window.arkForce && window.arkForce.exitThreeD && window.arkForce.exitThreeD()", null);
        }
        environment = null;
        environmentSignature = "";
        latest = null;
        pending = null;
        threeOpen = false;
        filtersOpen = false;
        overlayBackEnabled = false;
        syncBackCallback();
    }

    private String appearanceCacheKey(BaseActivity owner) {
        if (owner == null || owner.session == null) return "";
        return (pageUrl.endsWith("/resources.html") ? "res|" : "map|")
                + owner.session.serverUrl + "|" + owner.session.user + "|" + owner.session.projectId;
    }

    void refreshAppearance(BaseActivity owner) {
        ArkClient client = owner.api;
        final String cacheKey = appearanceCacheKey(owner);
        CachedAppearance cached = cacheKey.isEmpty() ? null : APPEARANCE_CACHE.get(cacheKey);
        if (cached != null) {
            environment = cached.data;
            environmentSignature = cached.signature;
            if (System.currentTimeMillis() - cached.fetchedAtMs < APPEARANCE_CACHE_TTL_MS) {
                return;
            }
        }
        final boolean isResources = pageUrl.endsWith("/resources.html");
        Async.run(owner, () -> {
            Future<JSONObject> meFut = SimpleFeedCache.submit(() -> optional(client, "/api/me"));
            Future<JSONObject> settingsFut = SimpleFeedCache.submit(() -> optional(client, "/api/project/settings"));
            Future<JSONObject> bootFut = isResources ? null
                    : SimpleFeedCache.submit(() -> optional(client, "/api/bootstrap"));
            Future<JSONObject> activityFut = isResources ? null
                    : SimpleFeedCache.submit(() -> optional(client, "/api/graph/activity?days=7"));
            Future<JSONObject> presenceFut = isResources ? null
                    : SimpleFeedCache.submit(() -> optional(client, "/api/presence"));

            JSONObject meResp = awaitOptional(meFut);
            JSONObject settingsResp = awaitOptional(settingsFut);
            JSONObject prefs = meResp.optJSONObject("profile");
            prefs = prefs == null ? null : prefs.optJSONObject("prefs");
            JSONObject appearance = new JSONObject()
                    .put("displayPrefs", prefs == null ? null : prefs.optJSONObject("display"))
                    .put("settings", settingsResp.optJSONObject("settings"))
                    .put("personalAppearance", prefs == null ? null : prefs.optJSONObject("appearance"));
            if (isResources) return appearance;
            JSONObject boot = awaitOptional(bootFut);
            return appearance.put("vocab", boot.optJSONObject("vocabulary"))
                    .put("users", boot.optJSONArray("users"))
                    .put("activity", awaitOptional(activityFut))
                    .put("presence", awaitOptional(presenceFut));
        }, data -> {
            if (released || client != owner.api) return;
            String nextSignature = appearanceSignature(data);
            boolean unchanged = !environmentSignature.isEmpty() && environmentSignature.equals(nextSignature);
            environment = data;
            environmentSignature = nextSignature;
            if (!cacheKey.isEmpty()) {
                APPEARANCE_CACHE.put(cacheKey, new CachedAppearance(data, nextSignature, System.currentTimeMillis()));
            }
            if (latest == null) return;
            if (unchanged) {
                JSONObject livePresence = data.optJSONObject("presence");
                if (livePresence != null) presence(livePresence);
            } else {
                render(latest);
            }
        }, error -> { if (!released && error.isSignedOut()) owner.toastError(error); });
    }

    private static WebResourceResponse missing() {
        return new WebResourceResponse("text/plain", "utf-8", 404, "Not Found", null,
                new ByteArrayInputStream(new byte[0]));
    }

    static JSONObject payload(GraphModel model, GraphModel.Scene scene, String key, String selected,
            boolean compact, JSONObject settings, JSONObject vocab) {
        JSONArray nodes = new JSONArray(), edges = new JSONArray();
        for (GraphModel.Node n : model.nodes.values())
            if (scene.byUid.containsKey(n.uid)) nodes.put(n.record);
        for (GraphModel.Edge edge : scene.links) edges.put(edge.record);
        JSONObject result = new JSONObject();
        try {
            result.put("nodes", nodes).put("edges", edges).put("key", key).put("selected", selected)
                    .put("compact", compact).put("settings", settings).put("vocab", vocab);
        } catch (JSONException invalid) { throw new IllegalStateException(invalid); }
        return result;
    }

    void render(JSONObject payload) {
        if (released) return;
        latest = payload;
        Configuration conf = getResources().getConfiguration();
        BaseActivity owner = (BaseActivity) getContext();
        try {
            if (environment != null) {
                java.util.Iterator<String> keys = environment.keys();
                while (keys.hasNext()) {
                    String key = keys.next();
                    payload.put(key, environment.get(key));
                }
            }
            payload.put("windowHeightDp", owner.getWindow().getDecorView().getHeight() / getResources().getDisplayMetrics().density)
                    .put("lang", conf.getLocales().get(0).getLanguage())
                    .put("dark", (conf.uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES)
                    .put("user", owner.session == null ? "" : owner.session.user)
                    .put("project", owner.session == null ? "" : owner.session.projectId)
                    .put("readOnly", payload.optBoolean("readOnly") || (owner.session != null && owner.session.isReadOnly()));
        } catch (JSONException invalid) { throw new IllegalStateException(invalid); }
        pending = payload;
        flush();
    }

    private void flush() {
        if (ready && pending != null) {
            evaluateJavascript("window.arkForce.render(" + safeJson(pending) + ")", null);
            pending = null;
        }
    }

    private void activity(int days, JSONObject data) {
        if (released || !ready) return;
        evaluateJavascript("window.arkForce.activity(" + days + "," + safeJson(data) + ")", null);
    }

    void presence(JSONObject data) {
        if (released || !ready || data == null) return;
        evaluateJavascript("window.arkForce.presence && window.arkForce.presence(" + safeJson(data) + ")", null);
    }

    void openFilters() {
        if (ready && !released) evaluateJavascript("window.arkForce.openFilters && window.arkForce.openFilters()", null);
    }

    void closeFilters() {
        if (ready && !released) evaluateJavascript("window.arkForce.closeFilters && window.arkForce.closeFilters()", null);
    }

    void toggleFilters() {
        if (ready && !released) evaluateJavascript("window.arkForce.toggleFilters && window.arkForce.toggleFilters()", null);
    }

    void setLayoutMode(String layout) {
        if (layout == null) return;
        if (latest != null) try { latest.put("layout", layout); } catch (JSONException ignored) { }
        if (ready && !released) {
            evaluateJavascript("window.arkForce.setLayout(" + JSONObject.quote(layout) + ")", null);
        }
    }

    void fit() {
        if (ready && !released) evaluateJavascript("window.arkForce.fit()", null);
    }

    void locate(String uid) {
        if (ready && !released) evaluateJavascript("window.arkForce.locate(" + JSONObject.quote(uid) + ")", null);
    }

    boolean isThreeOpen() {
        return threeOpen;
    }

    void exitThreeD() {
        if (ready && !released) {
            evaluateJavascript("(function(){if(window.arkForce&&window.arkForce.exitThreeD){return window.arkForce.exitThreeD();}var b=document.querySelector('.graph-3d-btn.on');if(b){b.click();return true;}return false;})()", null);
        }
        threeOpen = false;
        syncBackCallback();
    }

    void release() {
        released = true;
        graphBack.remove();
        pending = null;
        if (port != null) port.close();
        if (getParent() instanceof android.view.ViewGroup) ((android.view.ViewGroup)getParent()).removeView(this);
        destroy();
    }
}
