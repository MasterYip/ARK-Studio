/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.annotation.SuppressLint;
import android.content.Context;
import android.content.res.Configuration;
import android.net.Uri;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.ViewConfiguration;
import android.webkit.WebMessage;
import android.webkit.WebMessagePort;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;
import android.webkit.WebViewClient;

import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.zip.GZIPInputStream;

/**
 * Auto-sizing offline WebView surface for Markdown blocks containing LaTeX math (KaTeX)
 * or Mermaid diagrams, blending seamlessly inside native cards and ScrollViews.
 */
final class RichDocumentView extends WebView {
    private static final String HOST = "ark-document.invalid";
    private static final String ORIGIN = "https://" + HOST;
    private static final String PAGE_URL = ORIGIN + "/index.html";

    private final String source;
    private final boolean dark;
    private WebMessagePort port;
    private boolean released;
    private boolean readyReceived;
    private int lastHeightPx;
    private float touchDownX;
    private float touchDownY;
    private boolean touchDirectionLocked;
    private final int touchSlop;

    static View create(Context c, String source, MarkdownView.LinkHandler links) {
        try {
            return new RichDocumentView(c, source, links);
        } catch (RuntimeException webViewUnavailable) {
            return null;
        }
    }

    static String paletteCss(Context c, boolean embedded) {
        boolean dark = (c.getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
        int bg = embedded ? Ui.cardColor(c) : Ui.bg(c);
        int text = Ui.text(c);
        int muted = Ui.muted(c);
        int border = Ui.border(c);
        int codeBg = Ui.codeBg(c);
        int altBg = Ui.color(c, R.color.ark_secondary_bg);
        int link = Ui.color(c, R.color.ark_link);
        int accent = Ui.accent(c);
        int accentSoft = Ui.accentSoft(c);
        float fontPx = 15.0f * UiModeStore.fontScaleMultiplier(c);
        return String.format(Locale.ROOT,
                ":root{color-scheme:%s;"
                        + "--doc-bg:#%06x;--doc-text:#%06x;--doc-muted:#%06x;--doc-border:#%06x;"
                        + "--doc-code-bg:#%06x;--doc-alt-bg:#%06x;--doc-link:#%06x;"
                        + "--doc-accent:#%06x;--doc-accent-soft:#%06x;"
                        + "background:#%06x;color:#%06x}html,body{font-size:%.2fpx;line-height:1.28}a{color:#%06x}",
                dark ? "dark" : "light",
                bg & 0xffffff, text & 0xffffff, muted & 0xffffff, border & 0xffffff,
                codeBg & 0xffffff, altBg & 0xffffff, link & 0xffffff,
                accent & 0xffffff, accentSoft & 0xffffff,
                bg & 0xffffff, text & 0xffffff, fontPx, link & 0xffffff);
    }

    static InputStream openDocumentAsset(Context c, String path) throws IOException {
        try {
            return c.getAssets().open("document" + path);
        } catch (IOException primary) {
            if (!path.endsWith(".gz")) {
                return new GZIPInputStream(c.getAssets().open("document" + path + ".gz"));
            }
            throw primary;
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    private RichDocumentView(Context c, String source, MarkdownView.LinkHandler links) {
        super(c);
        ThemeGuard.afterWebViewCreated(c);
        this.source = source == null ? "" : source;
        this.dark = (c.getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
        this.touchSlop = ViewConfiguration.get(c).getScaledTouchSlop();

        setBackgroundColor(Ui.cardColor(c));
        // Do NOT force LAYER_TYPE_HARDWARE: tall Markdown/Mermaid documents exceed GL_MAX_TEXTURE_SIZE
        // on mobile GPUs and silently drop rendering; Chromium's default GPU tile compositor handles any height.
        setVerticalScrollBarEnabled(false);
        setHorizontalScrollBarEnabled(false);
        setOverScrollMode(OVER_SCROLL_NEVER);
        setMinimumHeight(Ui.dp(c, 48));

        getSettings().setAllowFileAccess(false);
        getSettings().setAllowContentAccess(false);
        getSettings().setJavaScriptEnabled(true);
        // Never reuse Chromium's HTTP cache for synthetic /inline/{id} URLs across projects.
        getSettings().setCacheMode(android.webkit.WebSettings.LOAD_NO_CACHE);

        final String palette = paletteCss(c, true);
        final BaseActivity activity = c instanceof BaseActivity ? (BaseActivity) c : null;
        final String mediaProjectId = activity != null ? activity.activeMediaProjectId() : "";

        setWebViewClient(new WebViewClient() {
            @Override
            public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest req) {
                Uri uri = req.getUrl();
                String path = uri.getPath();
                if (!HOST.equals(uri.getHost())
                        || !"https".equals(uri.getScheme())
                        || path == null
                        || !path.matches("/[a-zA-Z0-9_./-]+")
                        || path.contains("..")) return missing();
                if ("/palette.css".equals(path)) {
                    return new WebResourceResponse("text/css", "utf-8",
                            new ByteArrayInputStream(palette.getBytes(StandardCharsets.UTF_8)));
                }
                if (path.matches("/inline/[0-9]{1,18}") && activity != null) {
                    String asset = "/api/media/" + uri.getLastPathSegment() + "/raw";
                    String proj = !mediaProjectId.isEmpty() ? mediaProjectId : activity.activeMediaProjectId();
                    try {
                        WebResourceResponse preview = Images.raster(activity.api, asset, 1024, proj);
                        return preview == null ? missing() : preview;
                    } catch (Exception unavailable) {
                        return missing();
                    }
                }
                String mime = path.endsWith(".js") ? "text/javascript"
                        : path.endsWith(".css") ? "text/css"
                        : path.endsWith(".html") ? "text/html"
                        : path.endsWith(".woff2") ? "font/woff2"
                        : path.endsWith(".woff") ? "font/woff"
                        : path.endsWith(".ttf") ? "font/ttf"
                        : "application/octet-stream";
                try {
                    return new WebResourceResponse(
                            mime,
                            mime.startsWith("text/") ? "utf-8" : null,
                            openDocumentAsset(c, path));
                } catch (IOException e) {
                    return missing();
                }
            }

            private WebResourceResponse missing() {
                return new WebResourceResponse("text/plain", "utf-8", 404, "Not Found", null,
                        new ByteArrayInputStream(new byte[0]));
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) {
                if (req.isForMainFrame() && req.hasGesture()) {
                    Uri uri = req.getUrl();
                    String target = null;
                    if (HOST.equals(uri.getHost())) {
                        if ("/open".equals(uri.getPath())) {
                            target = uri.getQueryParameter("ref");
                        } else if ("/index.html".equals(uri.getPath()) && uri.getFragment() != null) {
                            target = "#" + uri.getFragment();
                        }
                    } else {
                        target = uri.toString();
                    }
                    if (target != null && !target.isEmpty()) {
                        if (links != null) links.open(target);
                        else if (activity != null) Links.open(activity, target);
                    }
                }
                return true;
            }

            @Override
            public void onPageFinished(WebView view, String url) {
                if (released || !PAGE_URL.equals(url)) return;
                connectAndRender();
                postDelayed(() -> {
                    if (!released && !readyReceived) {
                        connectAndRender();
                        postDelayed(() -> {
                            if (!released && !readyReceived) {
                                fallbackDirectRender();
                            }
                        }, 600);
                    }
                }, 450);
            }
        });

        setOnLongClickListener(v -> {
            if (activity == null) return false;
            HitTestResult hit = getHitTestResult();
            if (hit == null) return false;
            int hitType = hit.getType();
            if (hitType != HitTestResult.IMAGE_TYPE && hitType != HitTestResult.SRC_IMAGE_ANCHOR_TYPE) return false;
            String extra = hit.getExtra();
            if (extra == null || extra.isEmpty()) return false;
            Uri hitUri = Uri.parse(extra);
            String hitPath = hitUri.getPath();
            String targetUrl = extra;
            String ref = "";
            if (HOST.equals(hitUri.getHost()) && hitPath != null && hitPath.matches("/inline/[0-9]{1,18}")) {
                String id = hitUri.getLastPathSegment();
                targetUrl = Links.absolute(activity, "/api/media/" + id + "/raw");
                ref = "media:" + id;
            }
            v.performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS);
            final String openUrl = targetUrl;
            final String openRef = ref;
            final String proj = !mediaProjectId.isEmpty() ? mediaProjectId : activity.activeMediaProjectId();
            MediaMenu.show(activity, new MediaMenu.Item(
                    openUrl, openRef, "image", openRef, true,
                    com.masteryip.arkstudio.ui.Async.start(activity, MediaActivity.intent(activity, openUrl, openRef, "image", proj)),
                    null, proj));
            return true;
        });

        loadUrl(PAGE_URL);
    }

    private void connectAndRender() {
        if (released) return;
        if (port != null) {
            try { port.close(); } catch (RuntimeException ignored) {}
        }
        WebMessagePort[] pair = createWebMessageChannel();
        final WebMessagePort local = pair[0];
        port = local;
        local.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
            @Override
            public void onMessage(WebMessagePort channel, WebMessage message) {
                if (released || port != local || message.getData() == null) return;
                try {
                    JSONObject event = new JSONObject(message.getData());
                    String type = event.optString("type");
                    if ("ready".equals(type)) {
                        readyReceived = true;
                        JSONObject cmd = new JSONObject()
                                .put("type", "render")
                                .put("source", source)
                                .put("dark", dark)
                                .put("embedded", true);
                        local.postMessage(new WebMessage(cmd.toString()));
                    } else if ("height".equals(type)) {
                        int cssHeight = event.optInt("height", 0);
                        if (cssHeight > 0) {
                            int px = Math.max(Ui.dp(getContext(), 36),
                                    Math.round(cssHeight * getResources().getDisplayMetrics().density) + Ui.dp(getContext(), 4));
                            if (Math.abs(px - lastHeightPx) >= 2) {
                                lastHeightPx = px;
                                post(() -> applyMeasuredHeight(px));
                            }
                        }
                    } else if ("diagram".equals(type)) {
                        String svg = event.optString("svg", "");
                        boolean diagramDark = event.optBoolean("dark", dark);
                        if (!svg.isEmpty()) {
                            post(() -> showDiagramZoomDialog(getContext(), svg, diagramDark));
                        }
                    }
                } catch (JSONException ignored) {}
            }
        });
        postWebMessage(new WebMessage("ark-doc-connect", new WebMessagePort[]{pair[1]}), Uri.parse(ORIGIN));
    }

    private void fallbackDirectRender() {
        if (released) return;
        String data = JSONObject.quote(source)
                .replace("\u2028", "\\u2028")
                .replace("\u2029", "\\u2029");
        String js = "window.arkNoteDark=" + dark
                + ";document.body.classList.add('embedded');"
                + "if(window.renderArkNote){window.renderArkNote(" + data + ");}";
        evaluateJavascript(js, value -> postDelayed(() -> {
            if (released) return;
            evaluateJavascript("(function(){var m=document.querySelector('main');return m?Math.ceil(Math.max(m.offsetHeight,m.getBoundingClientRect().height,24)):0;})()", hVal -> {
                if (released || hVal == null) return;
                try {
                    int cssH = Math.round(Float.parseFloat(hVal.replace("\"", "").trim()));
                    if (cssH > 0) {
                        int px = Math.max(Ui.dp(getContext(), 36),
                                Math.round(cssH * getResources().getDisplayMetrics().density) + Ui.dp(getContext(), 4));
                        if (Math.abs(px - lastHeightPx) >= 2) {
                            lastHeightPx = px;
                            applyMeasuredHeight(px);
                        }
                    }
                } catch (NumberFormatException ignored) {}
            });
        }, 350));
    }

    /** Opens a full-screen interactive pinch-to-zoom preview dialog for a rendered Mermaid SVG. */
    static void showDiagramZoomDialog(Context c, String svgHtml, boolean dark) {
        if (c == null || svgHtml == null || svgHtml.trim().isEmpty()) return;
        android.app.Dialog dialog = new android.app.Dialog(c, android.R.style.Theme_Black_NoTitleBar_Fullscreen);
        android.widget.LinearLayout root = Ui.column(c);
        int bg = dark ? 0xFF0D1117 : 0xFFFFFFFF;
        int fg = dark ? 0xFFE6EDF3 : 0xFF1A2231;
        root.setBackgroundColor(bg);

        android.widget.LinearLayout bar = Ui.row(c);
        bar.setGravity(android.view.Gravity.CENTER_VERTICAL);
        bar.setPadding(Ui.dp(c, 16), Ui.dp(c, 12), Ui.dp(c, 12), Ui.dp(c, 10));
        bar.addView(Ui.label(c, "Mermaid", 16f, fg, true), Ui.lp(0, Ui.WRAP, 1f));
        android.widget.TextView closeBtn = Ui.mediumLabel(c, "✕", 18f, fg);
        closeBtn.setPadding(Ui.dp(c, 10), Ui.dp(c, 6), Ui.dp(c, 10), Ui.dp(c, 6));
        Ui.clickable(closeBtn, com.masteryip.arkstudio.ui.Async.dismiss(dialog));
        bar.addView(closeBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        root.addView(bar, Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(Ui.divider(c));

        WebView zoomView = new WebView(c);
        ThemeGuard.afterWebViewCreated(c);
        zoomView.setBackgroundColor(bg);
        zoomView.getSettings().setAllowFileAccess(false);
        zoomView.getSettings().setAllowContentAccess(false);
        zoomView.getSettings().setJavaScriptEnabled(false);
        zoomView.getSettings().setBuiltInZoomControls(true);
        zoomView.getSettings().setDisplayZoomControls(false);
        zoomView.getSettings().setSupportZoom(true);
        zoomView.getSettings().setUseWideViewPort(true);
        zoomView.getSettings().setLoadWithOverviewMode(true);
        String bgHex = String.format(Locale.ROOT, "#%06x", bg & 0xffffff);
        String html = "<!doctype html><html><head><meta charset='utf-8'>"
                + "<meta name='viewport' content='width=device-width,initial-scale=1,minimum-scale=0.25,maximum-scale=6,user-scalable=yes'>"
                + "<meta http-equiv='Content-Security-Policy' content=\"default-src 'none'; style-src 'unsafe-inline'; img-src data:;\">"
                + "<style>html,body{margin:0;padding:16px;background:" + bgHex + ";display:flex;align-items:center;justify-content:center;min-height:100vh;box-sizing:border-box;}"
                + "svg{display:block;max-width:none;height:auto;}</style>"
                + "</head><body>" + svgHtml + "</body></html>";
        zoomView.loadDataWithBaseURL(ORIGIN + "/", html, "text/html", "utf-8", null);
        root.addView(zoomView, Ui.lp(Ui.MATCH, 0, 1f));

        dialog.setOnDismissListener(d -> {
            try { zoomView.destroy(); } catch (RuntimeException ignored) {}
        });
        dialog.setContentView(root);
        dialog.show();
    }

    private void applyMeasuredHeight(int px) {
        if (released) return;
        ViewGroup.LayoutParams lp = getLayoutParams();
        if (lp == null) {
            setLayoutParams(new ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, px));
        } else if (lp.height != px) {
            lp.height = px;
            setLayoutParams(lp);
        }
    }

    @Override
    public boolean onTouchEvent(MotionEvent event) {
        // Let the outer ScrollView own vertical drags while retaining horizontal table scrolling.
        final int action = event.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN) {
            touchDownX = event.getX();
            touchDownY = event.getY();
            touchDirectionLocked = false;
            if (getParent() != null) getParent().requestDisallowInterceptTouchEvent(false);
        } else if (action == MotionEvent.ACTION_MOVE && !touchDirectionLocked) {
            float dx = event.getX() - touchDownX;
            float dy = event.getY() - touchDownY;
            float absDx = Math.abs(dx);
            float absDy = Math.abs(dy);
            if (Math.max(absDx, absDy) >= touchSlop) {
                touchDirectionLocked = true;
                if (getParent() != null) {
                    getParent().requestDisallowInterceptTouchEvent(absDx > absDy);
                }
            }
        } else if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
            if (getParent() != null) getParent().requestDisallowInterceptTouchEvent(false);
            touchDirectionLocked = false;
        }
        return super.onTouchEvent(event);
    }

    /**
     * Resolves an in-document heading/section anchor (e.g. {@code overview}, {@code arm_d1})
     * inside the rendered WebView DOM and reports its vertical pixel offset relative to this view,
     * or {@code -1} if not found.
     */
    void findAnchorOffsetPx(String anchorId, java.util.function.IntConsumer onOffsetPx) {
        if (released || anchorId == null || anchorId.trim().isEmpty() || onOffsetPx == null) {
            if (onOffsetPx != null) onOffsetPx.accept(-1);
            return;
        }
        String quoted = JSONObject.quote(anchorId.trim());
        String js = "(function(id){"
                + "var el=document.getElementById(id);"
                + "if(!el){var low=id.toLowerCase();var all=document.querySelectorAll('[id]');"
                + "for(var i=0;i<all.length;i++){if((all[i].id||'').toLowerCase()===low){el=all[i];break;}}}"
                + "if(!el) return -1;"
                + "var r=el.getBoundingClientRect();"
                + "return Math.max(0, Math.round(r.top + (window.scrollY||0)));"
                + "})(" + quoted + ");";
        evaluateJavascript(js, value -> {
            if (released || value == null) {
                onOffsetPx.accept(-1);
                return;
            }
            try {
                float cssTop = Float.parseFloat(value.replace("\"", "").trim());
                if (cssTop < 0f) {
                    onOffsetPx.accept(-1);
                    return;
                }
                int px = Math.round(cssTop * getResources().getDisplayMetrics().density);
                onOffsetPx.accept(px);
            } catch (NumberFormatException ignored) {
                onOffsetPx.accept(-1);
            }
        });
    }

    /** Opens a bottom sheet rendering {@code source} on demand (Mermaid/KaTeX) without embedding a WebView in chat scroll. */
    static void showMarkdownSheet(BaseActivity activity, String source, MarkdownView.LinkHandler links) {
        if (activity == null || activity.isFinishing() || activity.isDestroyed()) return;
        if (source == null || source.trim().isEmpty()) return;
        WorkspaceSheet sheet = new WorkspaceSheet(activity, R.string.assistant_rich_preview_title);
        android.widget.ScrollView pane = new android.widget.ScrollView(activity);
        View rich = create(activity, source, links);
        if (rich != null) {
            pane.addView(rich, new ViewGroup.LayoutParams(Ui.MATCH, Ui.WRAP));
        } else {
            pane.addView(MarkdownView.renderNative(activity, source, links),
                    new ViewGroup.LayoutParams(Ui.MATCH, Ui.WRAP));
        }
        sheet.body.addView(pane, Ui.lp(Ui.MATCH, Ui.WRAP));
        sheet.setOnDismissListener(d -> {
            if (rich instanceof WebView) {
                pane.removeView(rich);
                try { ((WebView) rich).destroy(); } catch (RuntimeException ignored) {}
            }
        });
        sheet.show();
    }

    @Override
    protected void onDetachedFromWindow() {
        released = true;
        if (port != null) {
            try { port.close(); } catch (RuntimeException ignored) {}
            port = null;
        }
        super.onDetachedFromWindow();
    }
}
