/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.annotation.SuppressLint;
import android.content.res.ColorStateList;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.Typeface;
import android.net.http.SslError;
import android.os.Message;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.webkit.CookieManager;
import android.webkit.DownloadListener;
import android.webkit.SslErrorHandler;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.TextView;
import android.widget.Toast;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.model.HtmlPreview;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.PinchZoomView;
import com.masteryip.arkstudio.ui.Ui;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;

/**
 * Isolated HTML preview stage mounted inside {@link AttachmentActivity} (T-0998).
 *
 * <p>Defaults to rendered webpage mode inside a hardened sandbox {@link WebView} (zero
 * {@code JavascriptInterface}, no file/content access, no HTTP cache, strict request allowlist,
 * opaque-origin CSP) and provides a segmented {@code Preview / Source} toggle at the top.
 */
final class HtmlPreviewStage implements View.OnClickListener, DownloadListener,
        Async.Work<String>, Async.Done<String>, Async.Failed {
    final LinearLayout root;
    private final AttachmentActivity activity;
    private final TextView badge;
    private final TextView previewTab;
    private final TextView sourceTab;
    private final WebView web;
    private final ProgressBar webSpinner;
    private final PinchZoomView sourceZoom;
    private final ProgressBar sourceSpinner;

    private boolean tokenMode;
    private String serverUrl = "";
    private String allowedPathPrefix = "";
    private byte[] localHtmlBytes = new byte[0];
    private String cachedSource;
    private final boolean[] sourceTrunc = new boolean[1];
    private boolean loadingSource;
    private boolean showingSource;
    private boolean destroyed;

    @SuppressLint("SetJavaScriptEnabled")
    @SuppressWarnings("deprecation")
    HtmlPreviewStage(AttachmentActivity activity) {
        this.activity = activity;
        this.root = Ui.column(activity);
        this.root.setBackgroundColor(Ui.bg(activity));

        LinearLayout bar = Ui.row(activity);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setBackgroundColor(Ui.color(activity, R.color.ark_bar));
        bar.setPadding(Ui.dp(activity, 12), Ui.dp(activity, 7), Ui.dp(activity, 12), Ui.dp(activity, 7));

        badge = Ui.oneLine(Ui.mediumLabel(
                activity, activity.getString(R.string.html_sandbox_badge), 11.5f, Ui.ok(activity)));
        badge.setBackground(Ui.rounded(Ui.okSoft(activity), 0, activity, 999));
        badge.setPadding(Ui.dp(activity, 9), Ui.dp(activity, 3.5f), Ui.dp(activity, 9), Ui.dp(activity, 3.5f));
        badge.setContentDescription(activity.getString(R.string.html_sandbox_hint));
        Ui.clickable(badge, this);
        bar.addView(badge, Ui.lp(Ui.WRAP, Ui.WRAP));
        bar.addView(new View(activity), Ui.lp(0, 1, 1));

        LinearLayout seg = Ui.row(activity);
        seg.setGravity(Gravity.CENTER_VERTICAL);
        seg.setBackground(Ui.rounded(Ui.cardColor(activity), Ui.border(activity), activity, 999));
        int segPad = Ui.dp(activity, 2);
        seg.setPadding(segPad, segPad, segPad, segPad);

        int padH = Ui.dp(activity, 11);
        int padV = Ui.dp(activity, 4.5f);
        previewTab = Ui.oneLine(Ui.mediumLabel(activity, activity.getString(R.string.html_mode_preview), 12f, Ui.muted(activity)));
        previewTab.setGravity(Gravity.CENTER);
        previewTab.setPadding(padH, padV, padH, padV);
        Ui.clickable(previewTab, this);

        sourceTab = Ui.oneLine(Ui.mediumLabel(activity, activity.getString(R.string.html_mode_source), 12f, Ui.muted(activity)));
        sourceTab.setGravity(Gravity.CENTER);
        sourceTab.setPadding(padH, padV, padH, padV);
        Ui.clickable(sourceTab, this);

        seg.addView(previewTab, Ui.lp(Ui.WRAP, Ui.WRAP));
        seg.addView(sourceTab, Ui.lp(Ui.WRAP, Ui.WRAP));
        bar.addView(seg, Ui.lp(Ui.WRAP, Ui.WRAP));

        root.addView(bar, Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(Ui.divider(activity));

        FrameLayout bodyFrame = new FrameLayout(activity);
        bodyFrame.setBackgroundColor(Ui.bg(activity));

        web = new WebView(activity);
        ThemeGuard.afterWebViewCreated(activity);
        web.setBackgroundColor(Color.WHITE);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setAllowFileAccessFromFileURLs(false);
        s.setAllowUniversalAccessFromFileURLs(false);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        s.setCacheMode(WebSettings.LOAD_NO_CACHE);
        s.setDomStorageEnabled(false);
        s.setDatabaseEnabled(false);
        s.setJavaScriptCanOpenWindowsAutomatically(false);
        s.setSupportMultipleWindows(true);
        s.setSupportZoom(true);
        s.setBuiltInZoomControls(true);
        s.setDisplayZoomControls(false);
        s.setUseWideViewPort(true);
        s.setLoadWithOverviewMode(true);
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, false);
        web.setDownloadListener(this);
        web.setWebViewClient(new SandboxClient());
        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onCreateWindow(WebView view, boolean isDialog, boolean isUserGesture, Message resultMsg) {
                return isUserGesture && ExternalLinks.catchPopup(activity, resultMsg, popupUrl -> {
                    int nav = HtmlPreview.classifyNavigation(serverUrl, allowedPathPrefix, web.getUrl(), popupUrl, tokenMode);
                    if (nav == HtmlPreview.NAV_EXTERNAL) ExternalLinks.browser(activity, popupUrl);
                    else if (nav == HtmlPreview.NAV_MAIL) ExternalLinks.mail(activity, popupUrl);
                });
            }
        });
        bodyFrame.addView(web, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        webSpinner = new ProgressBar(activity);
        webSpinner.setIndeterminateTintList(ColorStateList.valueOf(Ui.accent(activity)));
        bodyFrame.addView(webSpinner, new FrameLayout.LayoutParams(
                Ui.dp(activity, 32), Ui.dp(activity, 32), Gravity.CENTER));

        sourceZoom = new PinchZoomView(activity);
        sourceZoom.setBackgroundColor(Ui.bg(activity));
        sourceZoom.setVisibility(View.GONE);
        bodyFrame.addView(sourceZoom, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        sourceSpinner = new ProgressBar(activity);
        sourceSpinner.setIndeterminateTintList(ColorStateList.valueOf(Ui.accent(activity)));
        sourceSpinner.setVisibility(View.GONE);
        bodyFrame.addView(sourceSpinner, new FrameLayout.LayoutParams(
                Ui.dp(activity, 32), Ui.dp(activity, 32), Gravity.CENTER));

        root.addView(bodyFrame, Ui.lp(Ui.MATCH, 0, 1));
        setSourceMode(false);
    }

    @Override
    public void onClick(View v) {
        if (v == badge) {
            Toast.makeText(activity, R.string.html_sandbox_hint, Toast.LENGTH_SHORT).show();
        } else if (v == previewTab) {
            setSourceMode(false);
        } else if (v == sourceTab) {
            setSourceMode(true);
        }
    }

    @Override
    public void onDownloadStart(String url, String ua, String cd, String mime, long len) {
        // Sandboxed HTML documents cannot initiate silent downloads; users use the top-bar button.
    }

    void loadTokenPreview(String serverUrl, HtmlPreview.TokenTarget target) {
        if (destroyed || target == null) return;
        this.tokenMode = true;
        this.serverUrl = serverUrl == null ? "" : serverUrl;
        this.allowedPathPrefix = target.allowedPathPrefix;
        this.localHtmlBytes = new byte[0];
        this.cachedSource = null;
        setSourceMode(false);
        webSpinner.setVisibility(View.VISIBLE);
        web.loadUrl(target.absoluteUrl);
    }

    void loadLocalHtml(String serverUrl, String htmlText, boolean truncated) {
        if (destroyed) return;
        String safe = htmlText == null ? "" : htmlText;
        this.tokenMode = false;
        this.serverUrl = serverUrl == null ? "" : serverUrl;
        this.allowedPathPrefix = "";
        this.localHtmlBytes = safe.getBytes(StandardCharsets.UTF_8);
        this.cachedSource = safe;
        bindSourceContent(safe, truncated);
        setSourceMode(false);
        webSpinner.setVisibility(View.VISIBLE);
        web.loadUrl(HtmlPreview.LOCAL_PAGE_URL);
    }

    boolean handleBack() {
        if (!destroyed && !showingSource && web.canGoBack()) {
            web.goBack();
            return true;
        }
        return false;
    }

    void destroy() {
        if (destroyed) return;
        destroyed = true;
        web.stopLoading();
        web.setWebChromeClient(null);
        web.setWebViewClient(new WebViewClient());
        web.loadUrl("about:blank");
        web.clearHistory();
        ViewGroup parent = (ViewGroup) web.getParent();
        if (parent != null) parent.removeView(web);
        web.destroy();
    }

    private void setSourceMode(boolean source) {
        showingSource = source;
        previewTab.setSelected(!source);
        previewTab.setTextColor(!source ? Color.WHITE : Ui.muted(activity));
        previewTab.setBackground(!source ? Ui.rounded(Ui.accent(activity), 0, activity, 999) : null);
        sourceTab.setSelected(source);
        sourceTab.setTextColor(source ? Color.WHITE : Ui.muted(activity));
        sourceTab.setBackground(source ? Ui.rounded(Ui.accent(activity), 0, activity, 999) : null);
        if (!source) {
            sourceZoom.setVisibility(View.GONE);
            sourceSpinner.setVisibility(View.GONE);
            web.setVisibility(View.VISIBLE);
            return;
        }
        web.setVisibility(View.GONE);
        webSpinner.setVisibility(View.GONE);
        if (cachedSource != null) {
            sourceSpinner.setVisibility(View.GONE);
            sourceZoom.setVisibility(View.VISIBLE);
            return;
        }
        if (loadingSource) {
            sourceSpinner.setVisibility(View.VISIBLE);
            return;
        }
        loadingSource = true;
        sourceTrunc[0] = false;
        sourceSpinner.setVisibility(View.VISIBLE);
        Async.run(activity, this, this, this);
    }

    @Override
    public String run() throws Exception {
        return activity.fetchHtmlSourceForToggle(sourceTrunc);
    }

    @Override
    public void ok(String text) {
        loadingSource = false;
        if (destroyed) return;
        sourceSpinner.setVisibility(View.GONE);
        cachedSource = text == null ? "" : text;
        bindSourceContent(cachedSource, sourceTrunc[0]);
        if (showingSource) sourceZoom.setVisibility(View.VISIBLE);
    }

    @Override
    public void error(ApiException error) {
        loadingSource = false;
        if (destroyed) return;
        sourceSpinner.setVisibility(View.GONE);
        if (showingSource) {
            Toast.makeText(activity, error.getMessage(), Toast.LENGTH_SHORT).show();
            setSourceMode(false);
        }
    }

    private void bindSourceContent(String source, boolean truncated) {
        LinearLayout box = Ui.column(activity);
        int pad = Ui.dp(activity, 16);
        box.setPadding(pad, pad, pad, Ui.dp(activity, 28));
        TextView code = Ui.body(activity, source.isEmpty() ? activity.getString(R.string.text_preview_empty) : source);
        code.setTypeface(Typeface.MONOSPACE);
        code.setTextSize(13f);
        code.setTextIsSelectable(true);
        code.setLineSpacing(0f, 1.18f);
        box.addView(code, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (truncated) {
            box.addView(Ui.small(activity, activity.getString(R.string.text_preview_truncated)),
                    Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));
        }
        sourceZoom.setContentView(box);
    }

    private static final int MAX_PREVIEW_ASSET_BYTES = 16 * 1024 * 1024;
    private static final String[] SAFE_PREVIEW_HEADERS = {
            "Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options",
            "Cache-Control", "Referrer-Policy", "Access-Control-Allow-Origin", "Vary"
    };

    private static WebResourceResponse fetchTokenAssetWithoutAuth(String rawUrl, String method) {
        String safeMethod = "HEAD".equalsIgnoreCase(method) ? "HEAD" : "GET";
        if (method != null && !method.isEmpty() && !"GET".equalsIgnoreCase(method) && !"HEAD".equalsIgnoreCase(method)) {
            return new WebResourceResponse("text/plain", "UTF-8", 405, "Method Not Allowed",
                    Collections.singletonMap("Cache-Control", "no-store"), new ByteArrayInputStream(new byte[0]));
        }
        HttpURLConnection conn = null;
        try {
            conn = (HttpURLConnection) new URL(rawUrl).openConnection();
            conn.setRequestMethod(safeMethod);
            conn.setInstanceFollowRedirects(false);
            conn.setUseCaches(false);
            conn.setConnectTimeout(10_000);
            conn.setReadTimeout(20_000);
            int code = conn.getResponseCode();
            if (code >= 300 && code < 400) {
                return new WebResourceResponse("text/plain", "UTF-8", 403, "Forbidden",
                        Collections.singletonMap("Cache-Control", "no-store"), new ByteArrayInputStream(new byte[0]));
            }
            String reason = conn.getResponseMessage();
            if (reason == null || reason.trim().isEmpty()) reason = code >= 400 ? "Error" : "OK";
            String ct = conn.getHeaderField("Content-Type");
            String mime = "application/octet-stream";
            String charset = "";
            if (ct != null && !ct.trim().isEmpty()) {
                int semi = ct.indexOf(';');
                mime = (semi >= 0 ? ct.substring(0, semi) : ct).trim().toLowerCase(Locale.ROOT);
                if (mime.isEmpty()) mime = "application/octet-stream";
                if (semi >= 0) {
                    String rest = ct.substring(semi + 1).toLowerCase(Locale.ROOT);
                    int cs = rest.indexOf("charset=");
                    if (cs >= 0) {
                        String val = rest.substring(cs + 8).trim();
                        int nextSemi = val.indexOf(';');
                        if (nextSemi >= 0) val = val.substring(0, nextSemi).trim();
                        if (val.startsWith("\"") && val.endsWith("\"") && val.length() >= 2) {
                            val = val.substring(1, val.length() - 1).trim();
                        }
                        charset = val;
                    }
                }
            }
            Map<String, String> headers = new HashMap<>();
            for (String hName : SAFE_PREVIEW_HEADERS) {
                String hv = conn.getHeaderField(hName);
                if (hv != null && !hv.isEmpty()) headers.put(hName, hv);
            }
            if (!headers.containsKey("Cache-Control")) headers.put("Cache-Control", "no-store");
            if (!headers.containsKey("X-Content-Type-Options")) headers.put("X-Content-Type-Options", "nosniff");
            if (("text/html".equals(mime) || "application/xhtml+xml".equals(mime))
                    && !headers.containsKey("Content-Security-Policy")) {
                headers.put("Content-Security-Policy", HtmlPreview.LOCAL_CSP);
            }
            byte[] body = new byte[0];
            if (!"HEAD".equals(safeMethod)) {
                InputStream in = code >= 400 ? conn.getErrorStream() : conn.getInputStream();
                if (in != null) {
                    try (InputStream stream = in) {
                        ByteArrayOutputStream out = new ByteArrayOutputStream();
                        byte[] buf = new byte[8192];
                        int n;
                        int total = 0;
                        while ((n = stream.read(buf)) >= 0) {
                            total += n;
                            if (total > MAX_PREVIEW_ASSET_BYTES) {
                                return new WebResourceResponse("text/plain", "UTF-8", 413, "Payload Too Large",
                                        Collections.singletonMap("Cache-Control", "no-store"), new ByteArrayInputStream(new byte[0]));
                            }
                            out.write(buf, 0, n);
                        }
                        body = out.toByteArray();
                    }
                }
            }
            return new WebResourceResponse(mime, charset.isEmpty() ? null : charset, code, reason, headers,
                    new ByteArrayInputStream(body));
        } catch (IOException ignored) {
            return new WebResourceResponse("text/plain", "UTF-8", 502, "Bad Gateway",
                    Collections.singletonMap("Cache-Control", "no-store"), new ByteArrayInputStream(new byte[0]));
        } finally {
            if (conn != null) conn.disconnect();
        }
    }

    private final class SandboxClient extends WebViewClient {
        @Override
        public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
            String url = request == null || request.getUrl() == null ? "" : request.getUrl().toString();
            if (!tokenMode) {
                if (HtmlPreview.isLocalPageDocumentUrl(url)) {
                    Map<String, String> headers = new HashMap<>();
                    headers.put("Content-Security-Policy", HtmlPreview.LOCAL_CSP);
                    headers.put("Cache-Control", "no-store");
                    headers.put("X-Content-Type-Options", "nosniff");
                    return new WebResourceResponse(
                            "text/html", "UTF-8", 200, "OK", headers, new ByteArrayInputStream(localHtmlBytes));
                }
                if (HtmlPreview.isAllowedLocalPreviewRequest(url)) return null;
            } else if (HtmlPreview.isAllowedTokenPreviewRequest(serverUrl, allowedPathPrefix, url)) {
                if (PairingLink.sameOrigin(serverUrl, url)) {
                    return fetchTokenAssetWithoutAuth(url, request.getMethod());
                }
                return null;
            }
            return new WebResourceResponse("text/plain", "UTF-8", 403, "Forbidden",
                    Collections.singletonMap("Cache-Control", "no-store"), new ByteArrayInputStream(new byte[0]));
        }

        @Override
        public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
            String url = request == null || request.getUrl() == null ? "" : request.getUrl().toString();
            int nav = HtmlPreview.classifyNavigation(serverUrl, allowedPathPrefix, view.getUrl(), url, tokenMode);
            if (nav == HtmlPreview.NAV_STAY) return false;
            if (nav == HtmlPreview.NAV_EXTERNAL) ExternalLinks.browser(activity, url);
            else if (nav == HtmlPreview.NAV_MAIL) ExternalLinks.mail(activity, url);
            return true;
        }

        @Override
        public void onPageStarted(WebView view, String url, Bitmap favicon) {
            if (!destroyed && !showingSource) webSpinner.setVisibility(View.VISIBLE);
        }

        @Override
        public void onPageFinished(WebView view, String url) {
            if (!destroyed) webSpinner.setVisibility(View.GONE);
        }

        @Override
        public void onReceivedSslError(WebView view, SslErrorHandler handler, SslError error) {
            handler.cancel();
            if (!destroyed) Toast.makeText(activity, R.string.error_ssl_detail, Toast.LENGTH_LONG).show();
        }
    }
}
