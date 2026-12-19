/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import com.masteryip.arkstudio.ui.Images;
import android.os.Bundle;
import android.webkit.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.io.*;

/** Native node reader with an isolated, offline typesetting surface for rich documents. */
public final class DocumentActivity extends BaseActivity {
    private static final String HOST = "ark-document.invalid";
    private String uid, body;
    private WebView page;

    static Intent intent(Context c, String uid) {
        return new Intent(c, DocumentActivity.class).putExtra("uid", uid);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        uid = getIntent().getStringExtra("uid");
        buildFrame(uid, true);
        addAction(
                getString(R.string.web_editor), Async.startClick(this, EditorActivity.unit(this, uid)));
        reload();
    }

    @Override
    protected void reload() {
        com.masteryip.arkstudio.ui.Async.run(
                this,
                com.masteryip.arkstudio.ui.Async.get(api, "/api/units/" + ArkClient.enc(uid)),
                result -> {
                    doneRefreshing();
                    JSONObject unit = result.optJSONObject("unit");
                    if (unit == null) unit = result;
                    titleView.setText(unit.optString("title", uid));
                    setSubtitle(uid);
                    body = unit.optString("body", "");
                    if (page == null) attachReader();
                    page.loadUrl("https://" + HOST + "/index.html");
                },
                err -> {
                    doneRefreshing();
                    if (err.isSignedOut()) signedOut();
                    else toastError(err);
                });
    }

    @android.annotation.SuppressLint("SetJavaScriptEnabled")
    private void attachReader() {
        page = new WebView(this);
        ThemeGuard.afterWebViewCreated(this);
        page.setBackgroundColor(Ui.bg(this));
        boolean dark = (getResources().getConfiguration().uiMode
                & android.content.res.Configuration.UI_MODE_NIGHT_MASK) == android.content.res.Configuration.UI_MODE_NIGHT_YES;
        String palette = RichDocumentView.paletteCss(this, false);
        page.getSettings().setAllowFileAccess(false);
        page.getSettings().setAllowContentAccess(false);
        page.getSettings().setJavaScriptEnabled(true);
        page.getSettings().setCacheMode(WebSettings.LOAD_NO_CACHE);
        page.getSettings().setSupportZoom(true);
        page.getSettings().setBuiltInZoomControls(true);
        page.getSettings().setDisplayZoomControls(false);
        page.setWebViewClient(
                new WebViewClient() {
                    @Override
                    public WebResourceResponse shouldInterceptRequest(
                            WebView view, WebResourceRequest req) {
                        Uri uri = req.getUrl();
                        String path = uri.getPath();
                        if (!HOST.equals(uri.getHost())
                                || !"https".equals(uri.getScheme())
                                || path == null
                                || !path.matches("/[a-zA-Z0-9_./-]+")
                                || path.contains("..")) return missing();
                        if ("/palette.css".equals(path)) {
                            return new WebResourceResponse("text/css", "utf-8", new ByteArrayInputStream(
                                    palette.getBytes(java.nio.charset.StandardCharsets.UTF_8)));
                        }
                        if (path.matches("/inline/[0-9]{1,18}")) {
                            String asset = "/api/media/" + uri.getLastPathSegment() + "/raw";
                            try {
                                WebResourceResponse preview = Images.raster(api, asset, 1024, activeMediaProjectId());
                                return preview == null ? missing() : preview;
                            } catch (Exception unavailable) {
                                return missing();
                            }
                        }
                        String mime =
                                path.endsWith(".js")
                                        ? "text/javascript"
                                        : path.endsWith(".css")
                                                ? "text/css"
                                                : path.endsWith(".html")
                                                        ? "text/html"
                                                        : path.endsWith(".woff2")
                                                                ? "font/woff2"
                                                                : path.endsWith(".woff")
                                                                        ? "font/woff"
                                                                        : "application/octet-stream";
                        try {
                            return new WebResourceResponse(
                                    mime,
                                    mime.startsWith("text/") ? "utf-8" : null,
                                    RichDocumentView.openDocumentAsset(DocumentActivity.this, path));
                        } catch (IOException e) {
                            return missing();
                        }
                    }

                    private WebResourceResponse missing() {
                        return new WebResourceResponse(
                                "text/plain",
                                "utf-8",
                                404,
                                "Not Found",
                                null,
                                new ByteArrayInputStream(new byte[0]));
                    }

                    @Override
                    public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) {
                        if (req.isForMainFrame() && req.hasGesture()) {
                            Uri uri = req.getUrl();
                            if (HOST.equals(uri.getHost())) {
                                if ("/open".equals(uri.getPath())) {
                                    String ref = uri.getQueryParameter("ref");
                                    if (ref != null) Links.open(DocumentActivity.this, ref);
                                } else if ("/index.html".equals(uri.getPath())
                                        && uri.getFragment() != null) {
                                    return false;
                                }
                            } else Links.open(DocumentActivity.this, uri.toString());
                        }
                        return true;
                    }

                    @Override
                    public void onPageFinished(WebView v, String url) {
                        if (!("https://" + HOST + "/index.html").equals(url)) return;
                        String data =
                                JSONObject.quote(body)
                                        .replace("\u2028", "\\u2028")
                                        .replace("\u2029", "\\u2029");
                        v.evaluateJavascript(
                                "window.arkNoteDark=" + dark
                                        + ";window.arkNoteSource="
                                        + data
                                        + ";if(window.renderArkNote)window.renderArkNote(window.arkNoteSource);else"
                                        + " document.querySelector('main').textContent=window.arkNoteSource",
                                null);
                    }
                });
        stage.removeAllViews();
        stage.addView(page, new android.widget.FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
    }

    @Override
    protected void onDestroy() {
        if (page != null) {
            stage.removeView(page);
            page.destroy();
        }
        super.onDestroy();
    }
}
