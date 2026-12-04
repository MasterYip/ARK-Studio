package com.masteryip.arkstudio;

import android.annotation.SuppressLint;
import android.content.Context;
import android.content.res.Configuration;
import android.net.Uri;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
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
import java.nio.charset.StandardCharsets;
import java.util.Locale;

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
    private int lastHeightPx;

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

    @SuppressLint("SetJavaScriptEnabled")
    private RichDocumentView(Context c, String source, MarkdownView.LinkHandler links) {
        super(c);
        ThemeGuard.afterWebViewCreated(c);
        this.source = source == null ? "" : source;
        this.dark = (c.getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;

        setBackgroundColor(Ui.cardColor(c));
        setLayerType(LAYER_TYPE_HARDWARE, null);
        setVerticalScrollBarEnabled(false);
        setHorizontalScrollBarEnabled(false);
        setOverScrollMode(OVER_SCROLL_NEVER);
        setMinimumHeight(Ui.dp(c, 48));

        getSettings().setAllowFileAccess(false);
        getSettings().setAllowContentAccess(false);
        getSettings().setJavaScriptEnabled(true);

        final String palette = paletteCss(c, true);
        final BaseActivity activity = c instanceof BaseActivity ? (BaseActivity) c : null;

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
                    try {
                        WebResourceResponse preview = Images.raster(
                                activity.api, asset, 1024, activity.session.projectId);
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
                            c.getAssets().open("document" + path));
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
            MediaMenu.show(activity, new MediaMenu.Item(
                    openUrl, openRef, "image", openRef, true,
                    () -> activity.startActivity(MediaActivity.intent(activity, openUrl, openRef, "image")), null));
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
                    }
                } catch (JSONException ignored) {}
            }
        });
        postWebMessage(new WebMessage("ark-doc-connect", new WebMessagePort[]{pair[1]}), Uri.parse(ORIGIN));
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
        // Allow horizontal scrolling inside wide equations/diagrams/tables without trapping vertical ScrollView.
        if (event.getActionMasked() == MotionEvent.ACTION_DOWN) {
            if (getParent() != null) getParent().requestDisallowInterceptTouchEvent(false);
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
