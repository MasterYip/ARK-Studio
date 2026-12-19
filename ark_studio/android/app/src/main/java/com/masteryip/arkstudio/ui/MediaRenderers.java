/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.ImageDecoder;
import android.graphics.drawable.BitmapDrawable;
import android.graphics.drawable.Drawable;
import android.os.Build;
import android.util.Base64;
import android.util.Size;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.widget.FrameLayout;
import android.widget.ImageView;

import java.nio.ByteBuffer;
import java.util.function.Consumer;

/**
 * Multi-format image decoding and offline SVG WebView rendering helpers shared by {@link Images}
 * and {@code MediaActivity} (animated GIF/WebP, HEIF/AVIF/BMP/ICO, and inert SVG display).
 */
public final class MediaRenderers {
    private static final String INLINE_SVG_TAG_PREFIX = "ark_inline_svg:";
    private static volatile Consumer<Context> webViewHook;

    private static final class PassiveSvgWebView extends WebView {
        PassiveSvgWebView(Context context) {
            super(context);
        }

        @Override
        public boolean onTouchEvent(MotionEvent event) {
            return false;
        }
    }

    private MediaRenderers() {}

    /** Registers a hook invoked right after creating any WebView (e.g. {@code ThemeGuard::afterWebViewCreated}). */
    public static void setWebViewHook(Consumer<Context> hook) {
        webViewHook = hook;
    }

    /** Creates an offline, script-disabled WebView displaying SVG bytes via an inert {@code <img>} tag. */
    public static WebView createSvgWebView(Context ctx, byte[] svgBytes, boolean interactiveZoom, boolean lightBackdrop) {
        WebView view = interactiveZoom ? new WebView(ctx) : new PassiveSvgWebView(ctx);
        Consumer<Context> hook = webViewHook;
        if (hook != null) hook.accept(ctx);
        view.setBackgroundColor(lightBackdrop ? 0xFFF8FAFC : Color.TRANSPARENT);
        view.setVerticalScrollBarEnabled(false);
        view.setHorizontalScrollBarEnabled(false);
        view.setOverScrollMode(View.OVER_SCROLL_NEVER);
        if (!interactiveZoom) {
            view.setClickable(false);
            view.setFocusable(false);
            view.setFocusableInTouchMode(false);
        }
        WebSettings settings = view.getSettings();
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setBlockNetworkLoads(true);
        settings.setJavaScriptEnabled(false);
        settings.setSupportZoom(interactiveZoom);
        settings.setBuiltInZoomControls(interactiveZoom);
        settings.setDisplayZoomControls(false);
        settings.setUseWideViewPort(interactiveZoom);
        settings.setLoadWithOverviewMode(interactiveZoom);

        String b64 = Base64.encodeToString(svgBytes, Base64.NO_WRAP);
        String pad = interactiveZoom ? "12px" : "4px";
        String bgCss = lightBackdrop ? "background:#F8FAFC;" : "background:transparent;";
        String viewport = interactiveZoom
                ? "width=device-width,initial-scale=1,minimum-scale=0.5,maximum-scale=6,user-scalable=yes"
                : "width=device-width,initial-scale=1,user-scalable=no";
        String overflowCss = interactiveZoom ? "overflow:auto;" : "overflow:hidden;";
        String html = "<!doctype html><html><head><meta charset='utf-8'>"
                + "<meta name='viewport' content='" + viewport + "'>"
                + "<meta http-equiv='Content-Security-Policy' content=\"default-src 'none'; img-src data:; style-src 'unsafe-inline'\">"
                + "<style>html,body{width:100%;height:100%;margin:0;padding:" + pad
                + ";box-sizing:border-box;" + bgCss
                + "display:flex;align-items:center;justify-content:center;" + overflowCss + "}"
                + "img{width:100%;height:100%;object-fit:contain;display:block;}</style>"
                + "</head><body><img src='data:image/svg+xml;base64," + b64 + "'></body></html>";
        view.loadDataWithBaseURL(null, html, "text/html", "utf-8", null);
        return view;
    }

    static boolean mountInlineSvg(ImageView target, String key, byte[] svgBytes, int maxPx) {
        if (target == null || !(target.getParent() instanceof FrameLayout)) return false;
        FrameLayout parent = (FrameLayout) target.getParent();
        String tag = INLINE_SVG_TAG_PREFIX + key;
        for (int i = 0; i < parent.getChildCount(); i++) {
            View child = parent.getChildAt(i);
            if (tag.equals(child.getTag())) {
                target.setVisibility(View.INVISIBLE);
                return true;
            }
        }
        clearInlineSvg(target);
        try {
            Context ctx = target.getContext();
            WebView svgView = createSvgWebView(ctx, svgBytes, false, true);
            svgView.setTag(tag);
            svgView.setContentDescription(target.getContentDescription());
            int idx = Math.max(0, parent.indexOfChild(target));
            ViewGroup.LayoutParams pLp = parent.getLayoutParams();
            int height = (pLp != null && pLp.height == ViewGroup.LayoutParams.WRAP_CONTENT)
                    ? Ui.dp(ctx, maxPx >= 480 ? 190 : 48)
                    : ViewGroup.LayoutParams.MATCH_PARENT;
            parent.addView(svgView, idx + 1, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, height));
            target.setVisibility(View.INVISIBLE);
            return true;
        } catch (RuntimeException webViewUnavailable) {
            return false;
        }
    }

    static void clearInlineSvg(ImageView target) {
        if (target == null || !(target.getParent() instanceof FrameLayout)) return;
        FrameLayout parent = (FrameLayout) target.getParent();
        for (int i = parent.getChildCount() - 1; i >= 0; i--) {
            View child = parent.getChildAt(i);
            Object tag = child.getTag();
            if (tag instanceof String && ((String) tag).startsWith(INLINE_SVG_TAG_PREFIX)) {
                parent.removeViewAt(i);
                if (child instanceof WebView) {
                    try { ((WebView) child).destroy(); } catch (RuntimeException ignored) {}
                }
            }
        }
    }

    /** Decodes animated GIF/WebP or modern raster (HEIF/AVIF/WebP/PNG/JPEG/BMP/ICO) into a Drawable. */
    public static Drawable decodeDrawable(byte[] data, int maxPx) {
        if (data == null || data.length == 0) return null;
        if (Build.VERSION.SDK_INT >= 28) {
            try {
                ImageDecoder.Source src = ImageDecoder.createSource(ByteBuffer.wrap(data));
                return ImageDecoder.decodeDrawable(src, (decoder, info, source) -> {
                    Size size = info.getSize();
                    int longest = Math.max(size.getWidth(), size.getHeight());
                    if (maxPx > 0 && longest > maxPx) {
                        float scale = (float) maxPx / longest;
                        decoder.setTargetSize(
                                Math.max(1, Math.round(size.getWidth() * scale)),
                                Math.max(1, Math.round(size.getHeight() * scale)));
                    }
                });
            } catch (Exception ignored) {
                // Fall back to BitmapFactory.
            }
        }
        Bitmap bm = Images.decodeBitmap(data, maxPx);
        return bm == null ? null : new BitmapDrawable(null, bm);
    }

    /** API 28+ ImageDecoder bitmap fallback for modern formats (HEIF/AVIF) not handled by BitmapFactory. */
    static Bitmap decodeModernBitmap(byte[] data, int maxPx) {
        if (Build.VERSION.SDK_INT < 28 || data == null || data.length == 0) return null;
        try {
            ImageDecoder.Source src = ImageDecoder.createSource(ByteBuffer.wrap(data));
            return ImageDecoder.decodeBitmap(src, (decoder, info, source) -> {
                decoder.setAllocator(ImageDecoder.ALLOCATOR_SOFTWARE);
                Size size = info.getSize();
                int longest = Math.max(size.getWidth(), size.getHeight());
                if (maxPx > 0 && longest > maxPx) {
                    float scale = (float) maxPx / longest;
                    decoder.setTargetSize(
                            Math.max(1, Math.round(size.getWidth() * scale)),
                            Math.max(1, Math.round(size.getHeight() * scale)));
                }
            });
        } catch (Exception ignored) {
            return null;
        }
    }
}
