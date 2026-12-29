/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.view.GestureDetector;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.View;
import android.view.ViewConfiguration;

import com.masteryip.arkstudio.model.RoadmapClarity;
import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Viewport canvas host for the Android Roadmap (T-0844): phones use the vertical Web-style
 * {@link RoadmapTrackCanvas}; wide screens use the horizontal desktop/Web {@link RoadmapWideCanvas}.
 * Handles one-finger drag pan, two-finger pinch zoom + pan together, double-tap focus and taps.
 */
final class RoadmapCanvasView extends View {
    interface Listener {
        void onSelectPoint(RoadmapModel.Point point);
    }

    private final float density;
    private final float touchSlop;
    private final Listener listener;
    private final RoadmapTrackCanvas trackCanvas;
    private final RoadmapWideCanvas wideCanvas;
    private final ScaleGestureDetector scaleDetector;
    private final GestureDetector gestureDetector;

    private RoadmapModel.PortraitLayout layout;
    private RoadmapProposal.Highlight highlight;
    private String selectedId = "";
    private boolean compact = true;
    private float zoom = RoadmapClarity.DEFAULT_ZOOM;
    private float panX, panY;
    private int viewportW, viewportH, contentW, contentH;
    private float downX, downY, lastX, lastY;
    private float lastFocusX, lastFocusY;
    private boolean moved;
    private boolean pendingWideScrollToNow;


    // Shared lane palette + marker path used by the vertical/horizontal renderers and legends.
    private static final int[] LIGHT_HUES = {
            0xFF2563EB, 0xFF0D9488, 0xFF7C3AED, 0xFFD97706,
            0xFFE11D48, 0xFF0284C7, 0xFF059669
    };
    private static final int[] DARK_HUES = {
            0xFF60A5FA, 0xFF2DD4BF, 0xFFA78BFA, 0xFFFBBF24,
            0xFFFB7185, 0xFF38BDF8, 0xFF34D399
    };

    static int laneColor(Context context, int colorIndex) {
        int[] hues = Ui.isDark(context) ? DARK_HUES : LIGHT_HUES;
        return hues[Math.abs(colorIndex) % hues.length];
    }

    static int withAlpha(int color, int alpha) {
        return (color & 0x00FFFFFF) | ((alpha & 0xFF) << 24);
    }

    static void drawMarker(Canvas canvas, Paint fill, Paint stroke, Path path,
                           String kind, float x, float y, float d, float scale,
                           int hue, int bgColor, int errColor) {
        float s = d * scale;
        if ("turn".equals(kind)) {
            float r = 7.6f * s;
            path.reset();
            path.moveTo(x, y - r);
            path.lineTo(x + r, y);
            path.lineTo(x, y + r);
            path.lineTo(x - r, y);
            path.close();
            fill.setColor(hue);
            canvas.drawPath(path, fill);
            if (scale >= 0.9f) {
                stroke.setColor(bgColor);
                stroke.setStrokeWidth(1.8f * s);
                canvas.drawPath(path, stroke);
            }
            return;
        }
        if ("start".equals(kind)) {
            float r = 6.2f * s;
            fill.setColor(bgColor);
            canvas.drawCircle(x, y, r, fill);
            stroke.setColor(hue);
            stroke.setStrokeWidth(2.6f * s);
            canvas.drawCircle(x, y, r, stroke);
            return;
        }
        if ("fail".equals(kind)) {
            float r = 6.8f * s;
            fill.setColor(bgColor);
            canvas.drawCircle(x, y, r, fill);
            stroke.setColor(errColor);
            stroke.setStrokeWidth(1.9f * s);
            canvas.drawCircle(x, y, r, stroke);
            float c = 2.8f * s;
            canvas.drawLine(x - c, y - c, x + c, y + c, stroke);
            canvas.drawLine(x + c, y - c, x - c, y + c, stroke);
            return;
        }
        if ("merge".equals(kind)) {
            float r = 7.0f * s;
            fill.setColor(bgColor);
            canvas.drawCircle(x, y, r, fill);
            stroke.setColor(hue);
            stroke.setStrokeWidth(2.2f * s);
            canvas.drawCircle(x, y, r, stroke);
            fill.setColor(hue);
            canvas.drawCircle(x, y, 3.2f * s, fill);
            return;
        }
        float r = 6.4f * s;
        fill.setColor(hue);
        canvas.drawCircle(x, y, r, fill);
        if (scale >= 0.9f) {
            stroke.setColor(bgColor);
            stroke.setStrokeWidth(1.8f * s);
            canvas.drawCircle(x, y, r, stroke);
        }
    }

    RoadmapCanvasView(Context context, Listener listener) {
        super(context);
        this.listener = listener;
        density = context.getResources().getDisplayMetrics().density;
        touchSlop = ViewConfiguration.get(context).getScaledTouchSlop();
        trackCanvas = new RoadmapTrackCanvas(context);
        wideCanvas = new RoadmapWideCanvas(context);
        setFocusable(true);
        setClickable(true);
        scaleDetector = new ScaleGestureDetector(context, new ScaleGestureDetector.SimpleOnScaleGestureListener() {
            @Override public boolean onScaleBegin(ScaleGestureDetector detector) {
                lastFocusX = detector.getFocusX();
                lastFocusY = detector.getFocusY();
                return true;
            }

            @Override public boolean onScale(ScaleGestureDetector detector) {
                float oldZoom = zoom;
                float next = RoadmapClarity.clampZoom(zoom * detector.getScaleFactor());
                float fx = detector.getFocusX(), fy = detector.getFocusY();
                if (viewportW > 0 && viewportH > 0 && oldZoom > 0f) {
                    float[] p = RoadmapClarity.panForZoom(panX, panY, oldZoom, next,
                            lastFocusX, lastFocusY, fx, fy, viewportW, viewportH, contentW, contentH);
                    panX = p[0];
                    panY = p[1];
                    zoom = next;
                    lastFocusX = fx;
                    lastFocusY = fy;
                    invalidate();
                } else {
                    setZoomAt(next, fx, fy);
                }
                return true;
            }
        });
        gestureDetector = new GestureDetector(context, new GestureDetector.SimpleOnGestureListener() {
            @Override public boolean onDoubleTap(MotionEvent e) {
                handleDoubleTap(e.getX(), e.getY());
                return true;
            }
        });
    }

    void setCompact(boolean next) {
        if (compact == next) return;
        compact = next;
        bindHelper();
        resetView();
        requestLayout();
    }

    void setLayoutData(RoadmapModel.PortraitLayout nextLayout, String nextSelectedId) {
        setLayoutData(nextLayout, nextSelectedId, false);
    }

    void setLayoutData(RoadmapModel.PortraitLayout nextLayout, String nextSelectedId, boolean preserveViewport) {
        layout = nextLayout;
        selectedId = nextSelectedId == null ? "" : nextSelectedId;
        bindHelper();
        if (preserveViewport) {
            remeasureContentIfReady();
            clampPan();
            invalidate();
        } else {
            resetView();
        }
        requestLayout();
    }

    void setHighlight(RoadmapProposal.Highlight nextHighlight) {
        highlight = nextHighlight;
        trackCanvas.setHighlight(highlight);
        wideCanvas.setHighlight(highlight);
        invalidate();
    }

    float getZoom() { return zoom; }
    float getPanX() { return panX; }
    float getPanY() { return panY; }

    void restoreViewport(float nextZoom, float nextPanX, float nextPanY) {
        zoom = RoadmapClarity.clampZoom(nextZoom);
        panX = nextPanX;
        panY = nextPanY;
        remeasureContentIfReady();
        clampPan();
        invalidate();
    }

    private void remeasureContentIfReady() {
        if (layout == null || viewportW <= 0) return;
        if (compact) {
            contentH = trackCanvas.measure(viewportW);
            contentW = Math.max(viewportW, trackCanvas.contentWidth());
        } else {
            wideCanvas.measure();
            contentW = wideCanvas.contentWidth();
            contentH = wideCanvas.contentHeight();
        }
    }

    private void bindHelper() {
        trackCanvas.setHighlight(highlight);
        wideCanvas.setHighlight(highlight);
        if (layout == null) return;
        if (compact) trackCanvas.setLayout(layout);
        else {
            wideCanvas.setLayout(layout);
            wideCanvas.measure();
        }
    }

    void setSelectedPointId(String nextSelectedId) {
        String clean = nextSelectedId == null ? "" : nextSelectedId;
        if (clean.equals(selectedId)) return;
        selectedId = clean;
        invalidate();
    }

    void zoomIn() { setZoomAt(zoom * 1.25f, viewportW * 0.5f, viewportH * 0.5f); }

    void zoomOut() { setZoomAt(zoom / 1.25f, viewportW * 0.5f, viewportH * 0.5f); }

    void resetZoom() { resetView(); }

    private void resetView() {
        zoom = RoadmapClarity.DEFAULT_ZOOM;
        panY = 0f;
        if (!compact && viewportW > 0 && contentW > 0) {
            panX = Math.min(0f, viewportW - contentW * zoom);
            pendingWideScrollToNow = false;
        } else {
            panX = 0f;
            pendingWideScrollToNow = !compact;
        }
        clampPan();
        invalidate();
    }

    private void setZoomAt(float next, float fx, float fy) {
        next = RoadmapClarity.clampZoom(next);
        if (Math.abs(next - zoom) < 0.001f) return;
        if (viewportW > 0 && viewportH > 0 && zoom > 0f) {
            float[] p = RoadmapClarity.panForZoom(panX, panY, zoom, next, fx, fy, fx, fy,
                    viewportW, viewportH, contentW, contentH);
            panX = p[0];
            panY = p[1];
            zoom = next;
            invalidate();
        } else {
            zoom = next;
            invalidate();
        }
    }

    private void handleDoubleTap(float x, float y) {
        RoadmapModel.Point pt = hitPoint(x, y);
        if (pt == null) {
            if (zoom > 1.02f) resetZoom();
            return;
        }
        performClick();
        if (listener != null) listener.onSelectPoint(pt);
        float next = zoom < 1.3f ? 1.6f : 1f;
        if (next == 1f) {
            resetView();
            return;
        }
        zoom = next;
        panX = viewportW * 0.5f - nodeX(pt.id) * zoom;
        panY = viewportH * 0.35f - nodeY(pt.id) * zoom;
        clampPan();
        invalidate();
    }

    /** Brings the selected point into view after the detail drawer shrinks the canvas. */
    void revealPoint(String pointId) {
        if (layout == null) return;
        float nx = nodeX(pointId), ny = nodeY(pointId);
        float sx = nx * zoom + panX, sy = ny * zoom + panY;
        float marginLeft = compact ? trackCanvas.axisWidth() * zoom + dp(18f) : wideCanvas.labelWidth() * zoom + dp(18f);
        float marginTop = compact ? trackCanvas.headerHeight() * zoom + dp(18f) : wideCanvas.axisHeight() * zoom + dp(18f);
        float marginRight = dp(46f);
        if (sx < marginLeft || sx > viewportW - marginRight || sy < marginTop || sy > viewportH - dp(80f)) {
            panX = (viewportW + (compact ? trackCanvas.axisWidth() * zoom : 0f)) * 0.5f - nx * zoom;
            panY = Math.max(marginTop + dp(10f), viewportH * 0.34f) - ny * zoom;
            clampPan();
            invalidate();
        }
    }

    private void clampPan() {
        if (contentW <= 0 || contentH <= 0) return;
        int vw = viewportW > 0 ? viewportW : getWidth();
        int vh = viewportH > 0 ? viewportH : getHeight();
        if (vw <= 0 || vh <= 0) return;
        float minX = Math.min(0f, vw - contentW * zoom);
        float minY = Math.min(0f, vh - contentH * zoom);
        panX = Math.max(minX, Math.min(0f, panX));
        panY = Math.max(minY, Math.min(0f, panY));
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int width = MeasureSpec.getSize(widthMeasureSpec);
        if (width <= 0) width = getResources().getDisplayMetrics().widthPixels;
        if (compact) {
            trackCanvas.setLayout(layout);
            contentH = trackCanvas.measure(width);
            contentW = Math.max(width, trackCanvas.contentWidth());
        } else {
            wideCanvas.setLayout(layout);
            wideCanvas.measure();
            contentW = wideCanvas.contentWidth();
            contentH = wideCanvas.contentHeight();
        }
        if (layout == null) contentH = Math.max(contentH, dpInt(96f));
        int height = MeasureSpec.getSize(heightMeasureSpec);
        if (height <= 0) height = Math.max(dpInt(160f), Math.min(contentH, getResources().getDisplayMetrics().heightPixels / 2));
        viewportW = width;
        viewportH = height;
        if (pendingWideScrollToNow && !compact && contentW > 0) {
            panX = Math.min(0f, width - contentW * zoom);
            pendingWideScrollToNow = false;
        }
        clampPan();
        setMeasuredDimension(width, height);
    }

    @Override
    protected void onSizeChanged(int w, int h, int oldw, int oldh) {
        super.onSizeChanged(w, h, oldw, oldh);
        viewportW = w;
        viewportH = h;
        clampPan();
        invalidate();
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (layout == null) return;
        canvas.save();
        canvas.translate(panX, panY);
        canvas.scale(zoom, zoom);
        float z = Math.max(0.001f, zoom);
        float visLeft = Math.max(0f, -panX / z);
        float visTop = Math.max(0f, -panY / z);
        if (compact) {
            trackCanvas.draw(canvas, selectedId, Ui.isDark(getContext()), visLeft, visTop);
        } else {
            wideCanvas.draw(canvas, selectedId, Ui.isDark(getContext()), visLeft, visTop);
        }
        canvas.restore();
    }

    @Override
    public boolean onTouchEvent(MotionEvent event) {
        scaleDetector.onTouchEvent(event);
        gestureDetector.onTouchEvent(event);
        switch (event.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                downX = lastX = event.getX();
                downY = lastY = event.getY();
                moved = false;
                return true;
            case MotionEvent.ACTION_POINTER_DOWN:
                moved = true;
                return true;
            case MotionEvent.ACTION_MOVE: {
                if (scaleDetector.isInProgress() || event.getPointerCount() > 1) {
                    moved = true;
                    return true;
                }
                float x = event.getX(), y = event.getY();
                float dx = x - lastX, dy = y - lastY;
                lastX = x;
                lastY = y;
                if (Math.hypot(x - downX, y - downY) > touchSlop) moved = true;
                if (moved) {
                    panX += dx;
                    panY += dy;
                    clampPan();
                    invalidate();
                }
                return true;
            }
            case MotionEvent.ACTION_UP:
                if (!moved && !scaleDetector.isInProgress()) {
                    RoadmapModel.Point pt = hitPoint(event.getX(), event.getY());
                    if (pt != null) {
                        performClick();
                        if (listener != null) listener.onSelectPoint(pt);
                    }
                }
                moved = false;
                return true;
            case MotionEvent.ACTION_CANCEL:
                moved = false;
                return super.onTouchEvent(event);
            default:
                return super.onTouchEvent(event);
        }
    }

    @Override
    public boolean performClick() {
        return super.performClick();
    }

    private RoadmapModel.Point hitPoint(float x, float y) {
        if (compact && (x < trackCanvas.axisWidth() * zoom || y < trackCanvas.headerHeight() * zoom)) {
            return null;
        }
        if (!compact && (x < wideCanvas.labelWidth() * zoom || y < wideCanvas.axisHeight() * zoom)) {
            return null;
        }
        float cx = (x - panX) / zoom;
        float cy = (y - panY) / zoom;
        return compact ? trackCanvas.hitTest(cx, cy) : wideCanvas.hitTest(cx, cy);
    }

    private float nodeX(String pointId) {
        return compact ? trackCanvas.nodeX(pointId) : wideCanvas.nodeX(pointId);
    }

    private float nodeY(String pointId) {
        return compact ? trackCanvas.nodeY(pointId) : wideCanvas.nodeY(pointId);
    }

    private float dp(float v) { return v * density; }
    private int dpInt(float v) { return Math.round(v * density); }
}
