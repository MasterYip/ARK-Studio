/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.graphics.Color;
import android.view.GestureDetector;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.VelocityTracker;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.ViewGroup;
import android.view.ViewParent;
import android.widget.FrameLayout;
import android.widget.OverScroller;
import android.widget.TextView;

import com.masteryip.arkstudio.R;

/**
 * Scrollable 2D pinch-to-zoom (1x-4x), double-tap zoom (1x<->2x), and inertial-pan viewport for
 * native document previews (Markdown, Mermaid, code, plain text, JSON/CSV/YAML). Preserves normal
 * vertical scrolling and child taps/links at 1x while keeping RenderNode vector text sharp at any
 * scale.
 */
public final class PinchZoomView extends FrameLayout {
    private static final float MIN_PINCH_SCALE = 0.85f;
    private static final float MAX_SCALE = 4.0f;
    private static final float DOUBLE_TAP_SCALE = 2.0f;

    private final ScaleGestureDetector scaler;
    private final GestureDetector gestures;
    private final OverScroller scroller;
    private final int touchSlop;
    private final int minFlingVelocity;
    private final int maxFlingVelocity;
    private final TextView zoomPill;

    private View contentChild;
    private VelocityTracker velocityTracker;
    private float currentScale = 1f;
    private float offsetX = 0f;
    private float offsetY = 0f;
    private float downX, downY, lastX, lastY;
    private float lastFocusX, lastFocusY;
    private boolean hasLastFocus;
    private float lastMultiX, lastMultiY;
    private boolean hasLastMulti;
    private boolean dragging;
    private boolean scaling;
    private boolean multiTouchActive;

    public PinchZoomView(Context context) {
        super(context);
        setClipChildren(true);
        setClipToPadding(true);
        ViewConfiguration vc = ViewConfiguration.get(context);
        this.touchSlop = Math.max(8, vc.getScaledTouchSlop());
        this.minFlingVelocity = vc.getScaledMinimumFlingVelocity();
        this.maxFlingVelocity = vc.getScaledMaximumFlingVelocity();
        this.scroller = new OverScroller(context);

        scaler = new ScaleGestureDetector(context, new ScaleGestureDetector.SimpleOnScaleGestureListener() {
            @Override
            public boolean onScaleBegin(ScaleGestureDetector detector) {
                scaling = true;
                scroller.abortAnimation();
                disallowParentIntercept();
                lastFocusX = detector.getFocusX();
                lastFocusY = detector.getFocusY();
                hasLastFocus = true;
                hasLastMulti = false;
                return true;
            }

            @Override
            public boolean onScale(ScaleGestureDetector detector) {
                float focusX = detector.getFocusX();
                float focusY = detector.getFocusY();
                float prevFocusX = hasLastFocus ? lastFocusX : focusX;
                float prevFocusY = hasLastFocus ? lastFocusY : focusY;
                float next = ZoomMath.clampScale(
                        currentScale * detector.getScaleFactor(), MIN_PINCH_SCALE, MAX_SCALE);
                setPinchZoomState(next, prevFocusX, prevFocusY, focusX, focusY);
                lastFocusX = focusX;
                lastFocusY = focusY;
                hasLastFocus = true;
                return true;
            }

            @Override
            public void onScaleEnd(ScaleGestureDetector detector) {
                scaling = false;
                hasLastFocus = false;
                hasLastMulti = false;
            }
        });

        gestures = new GestureDetector(context, new GestureDetector.SimpleOnGestureListener() {
            @Override
            public boolean onDoubleTap(MotionEvent e) {
                if (currentScale > 1.25f) {
                    resetZoom();
                } else {
                    zoomTo(DOUBLE_TAP_SCALE, e.getX(), e.getY());
                }
                return true;
            }
        });

        zoomPill = Ui.oneLine(Ui.mediumLabel(context, "", 12f, Color.WHITE));
        zoomPill.setBackground(Ui.rounded(0xCC0F172A, 0x33FFFFFF, context, 999));
        zoomPill.setPadding(Ui.dp(context, 12), Ui.dp(context, 6), Ui.dp(context, 12), Ui.dp(context, 6));
        zoomPill.setVisibility(View.GONE);
        Ui.clickable(zoomPill, v -> resetZoom());
        LayoutParams pillLp = new LayoutParams(
                LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT, Gravity.BOTTOM | Gravity.END);
        pillLp.setMargins(0, 0, Ui.dp(context, 16), Ui.dp(context, 16));
        super.addView(zoomPill, pillLp);
    }

    /** Replaces the zoomable document child inside this viewport. */
    public void setContentView(View child) {
        if (contentChild != null) {
            removeView(contentChild);
        }
        contentChild = child;
        currentScale = 1f;
        offsetX = 0f;
        offsetY = 0f;
        scroller.abortAnimation();
        if (child != null) {
            child.setPivotX(0f);
            child.setPivotY(0f);
            super.addView(child, 0, new LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.WRAP_CONTENT));
            applyTransform();
        }
        syncZoomPill();
    }

    public float currentScale() {
        return currentScale;
    }

    public int getDocumentScrollY() {
        return Math.max(0, Math.round(-offsetY));
    }

    public void scrollDocumentToY(int y) {
        scroller.abortAnimation();
        offsetY = -Math.max(0, y);
        applyTransform();
    }

    public void zoomTo(float targetScale, float focusX, float focusY) {
        scroller.abortAnimation();
        float clamped = ZoomMath.clampScale(targetScale, 1f, MAX_SCALE);
        setZoomState(clamped, focusX, focusY);
    }

    public void resetZoom() {
        scroller.abortAnimation();
        float prevScale = Math.max(1f, currentScale);
        currentScale = 1f;
        offsetX = 0f;
        offsetY = offsetY / prevScale;
        hasLastFocus = false;
        hasLastMulti = false;
        applyTransform();
        syncZoomPill();
    }

    private void setZoomState(float targetScale, float focusX, float focusY) {
        setPinchZoomState(targetScale, focusX, focusY, focusX, focusY);
    }

    private void setPinchZoomState(
            float targetScale, float prevFocusX, float prevFocusY, float focusX, float focusY) {
        offsetX = ZoomMath.computeOriginPinchOffset(
                offsetX, currentScale, targetScale, prevFocusX, focusX);
        offsetY = ZoomMath.computeOriginPinchOffset(
                offsetY, currentScale, targetScale, prevFocusY, focusY);
        currentScale = targetScale;
        applyTransform();
        syncZoomPill();
    }

    private static float pointerCenterX(MotionEvent event) {
        int count = event.getPointerCount();
        if (count <= 0) return 0f;
        float sum = 0f;
        for (int i = 0; i < count; i++) sum += event.getX(i);
        return sum / count;
    }

    private static float pointerCenterY(MotionEvent event) {
        int count = event.getPointerCount();
        if (count <= 0) return 0f;
        float sum = 0f;
        for (int i = 0; i < count; i++) sum += event.getY(i);
        return sum / count;
    }

    private void applyTransform() {
        if (contentChild == null) return;
        int vw = getWidth();
        int vh = getHeight();
        int cw = contentChild.getMeasuredWidth();
        int ch = contentChild.getMeasuredHeight();
        if (vw > 0 && cw > 0) {
            offsetX = ZoomMath.clampOriginOffset(offsetX, vw, cw * currentScale, false);
        }
        if (vh > 0 && ch > 0) {
            offsetY = ZoomMath.clampOriginOffset(offsetY, vh, ch * currentScale, false);
        }
        contentChild.setPivotX(0f);
        contentChild.setPivotY(0f);
        contentChild.setScaleX(currentScale);
        contentChild.setScaleY(currentScale);
        contentChild.setTranslationX(offsetX);
        contentChild.setTranslationY(offsetY);
    }

    private void syncZoomPill() {
        if (currentScale > 1.08f) {
            int pct = Math.round(currentScale * 100f);
            zoomPill.setText(getContext().getString(R.string.pdf_zoom_reset, pct));
            zoomPill.setVisibility(View.VISIBLE);
        } else {
            zoomPill.setVisibility(View.GONE);
        }
    }

    private void disallowParentIntercept() {
        ViewParent parent = getParent();
        if (parent != null) parent.requestDisallowInterceptTouchEvent(true);
    }

    private boolean isTouchOnPill(MotionEvent ev) {
        if (zoomPill.getVisibility() != View.VISIBLE) return false;
        float x = ev.getX();
        float y = ev.getY();
        return x >= zoomPill.getLeft() && x <= zoomPill.getRight()
                && y >= zoomPill.getTop() && y <= zoomPill.getBottom();
    }

    private static boolean canChildScrollHorizontally(View v, float dx, float x, float y) {
        if (v instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) v;
            for (int i = vg.getChildCount() - 1; i >= 0; i--) {
                View child = vg.getChildAt(i);
                if (child.getVisibility() != View.VISIBLE) continue;
                if (x >= child.getLeft() && x < child.getRight()
                        && y >= child.getTop() && y < child.getBottom()) {
                    if (canChildScrollHorizontally(child, dx, x - child.getLeft(), y - child.getTop())) {
                        return true;
                    }
                }
            }
        }
        return v.canScrollHorizontally(dx > 0 ? -1 : 1);
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int width = MeasureSpec.getSize(widthMeasureSpec);
        int height = MeasureSpec.getSize(heightMeasureSpec);
        setMeasuredDimension(width, height);
        if (contentChild != null) {
            int childWSpec = MeasureSpec.makeMeasureSpec(
                    Math.max(0, width - getPaddingLeft() - getPaddingRight()), MeasureSpec.EXACTLY);
            int childHSpec = MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED);
            contentChild.measure(childWSpec, childHSpec);
        }
        measureChildWithMargins(zoomPill, widthMeasureSpec, 0, heightMeasureSpec, 0);
    }

    @Override
    protected void onLayout(boolean changed, int left, int top, int right, int bottom) {
        int w = right - left;
        int h = bottom - top;
        if (contentChild != null) {
            int cw = contentChild.getMeasuredWidth();
            int ch = contentChild.getMeasuredHeight();
            contentChild.layout(getPaddingLeft(), getPaddingTop(),
                    getPaddingLeft() + cw, getPaddingTop() + ch);
        }
        int pw = zoomPill.getMeasuredWidth();
        int ph = zoomPill.getMeasuredHeight();
        int margin = Ui.dp(getContext(), 16);
        zoomPill.layout(w - margin - pw, h - margin - ph, w - margin, h - margin);
        applyTransform();
    }

    @Override
    public boolean dispatchTouchEvent(MotionEvent ev) {
        int action = ev.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN) {
            multiTouchActive = false;
            hasLastFocus = false;
            hasLastMulti = false;
        } else if (action == MotionEvent.ACTION_POINTER_DOWN || action == MotionEvent.ACTION_POINTER_UP) {
            multiTouchActive = true;
            hasLastFocus = false;
            hasLastMulti = false;
        } else if (ev.getPointerCount() >= 2) {
            multiTouchActive = true;
        }
        if (!isTouchOnPill(ev)) {
            scaler.onTouchEvent(ev);
            gestures.onTouchEvent(ev);
        }
        return super.dispatchTouchEvent(ev);
    }

    @Override
    public boolean onInterceptTouchEvent(MotionEvent ev) {
        if (isTouchOnPill(ev)) return false;
        if (ev.getPointerCount() >= 2 || scaling || scaler.isInProgress()) {
            dragging = false;
            disallowParentIntercept();
            return true;
        }
        switch (ev.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                scroller.abortAnimation();
                downX = lastX = ev.getX();
                downY = lastY = ev.getY();
                dragging = false;
                if (currentScale > 1.03f) disallowParentIntercept();
                break;
            case MotionEvent.ACTION_MOVE:
                float dx = ev.getX() - downX;
                float dy = ev.getY() - downY;
                if (Math.hypot(dx, dy) > touchSlop) {
                    if (currentScale <= 1.03f && Math.abs(dx) > Math.abs(dy)
                            && contentChild != null
                            && canChildScrollHorizontally(contentChild, dx, ev.getX() - offsetX, ev.getY() - offsetY)) {
                        return false;
                    }
                    dragging = true;
                    lastX = ev.getX();
                    lastY = ev.getY();
                    disallowParentIntercept();
                    return true;
                }
                break;
            case MotionEvent.ACTION_UP:
            case MotionEvent.ACTION_CANCEL:
                dragging = false;
                break;
            default:
                break;
        }
        return false;
    }

    @Override
    public boolean onTouchEvent(MotionEvent ev) {
        if (velocityTracker == null) velocityTracker = VelocityTracker.obtain();
        velocityTracker.addMovement(ev);
        switch (ev.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                scroller.abortAnimation();
                downX = lastX = ev.getX();
                downY = lastY = ev.getY();
                break;
            case MotionEvent.ACTION_POINTER_DOWN:
                disallowParentIntercept();
                dragging = false;
                break;
            case MotionEvent.ACTION_POINTER_UP:
                if (ev.getPointerCount() == 2) {
                    int remainIdx = ev.getActionIndex() == 0 ? 1 : 0;
                    lastX = ev.getX(remainIdx);
                    lastY = ev.getY(remainIdx);
                }
                break;
            case MotionEvent.ACTION_MOVE:
                if (ev.getPointerCount() >= 2) {
                    if (scaler.isInProgress() || scaling) {
                        hasLastMulti = false;
                    } else {
                        float cx = pointerCenterX(ev);
                        float cy = pointerCenterY(ev);
                        if (hasLastMulti) {
                            if (currentScale > 1.03f) {
                                offsetX += cx - lastMultiX;
                            }
                            offsetY += cy - lastMultiY;
                            applyTransform();
                        }
                        lastMultiX = cx;
                        lastMultiY = cy;
                        hasLastMulti = true;
                    }
                } else if (!scaler.isInProgress() && !scaling && ev.getPointerCount() == 1) {
                    hasLastMulti = false;
                    float dx = ev.getX() - lastX;
                    float dy = ev.getY() - lastY;
                    if (currentScale > 1.03f) {
                        offsetX += dx;
                    }
                    offsetY += dy;
                    applyTransform();
                    lastX = ev.getX();
                    lastY = ev.getY();
                }
                break;
            case MotionEvent.ACTION_UP:
            case MotionEvent.ACTION_CANCEL:
                hasLastFocus = false;
                hasLastMulti = false;
                if (currentScale < 1f) {
                    resetZoom();
                } else if (ev.getActionMasked() == MotionEvent.ACTION_UP
                        && !scaling && !multiTouchActive && contentChild != null) {
                    velocityTracker.computeCurrentVelocity(1000, maxFlingVelocity);
                    float vx = currentScale > 1.03f ? velocityTracker.getXVelocity() : 0f;
                    float vy = velocityTracker.getYVelocity();
                    if (Math.hypot(vx, vy) >= minFlingVelocity) {
                        int minX = Math.min(0, Math.round(getWidth() - contentChild.getMeasuredWidth() * currentScale));
                        int minY = Math.min(0, Math.round(getHeight() - contentChild.getMeasuredHeight() * currentScale));
                        scroller.fling(
                                Math.round(offsetX), Math.round(offsetY),
                                Math.round(vx), Math.round(vy),
                                minX, 0, minY, 0);
                        postInvalidateOnAnimation();
                    }
                }
                if (velocityTracker != null) {
                    velocityTracker.recycle();
                    velocityTracker = null;
                }
                dragging = false;
                break;
            default:
                break;
        }
        return true;
    }

    @Override
    public void computeScroll() {
        if (scroller.computeScrollOffset()) {
            offsetX = scroller.getCurrX();
            offsetY = scroller.getCurrY();
            applyTransform();
            postInvalidateOnAnimation();
        }
    }
}
