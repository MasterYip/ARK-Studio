/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.graphics.Matrix;
import android.graphics.RectF;
import android.graphics.drawable.Drawable;
import android.view.GestureDetector;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.ViewConfiguration;
import android.widget.ImageView;

/**
 * Reusable fit-to-screen, pinch zoom (1x-5x), pan, double-tap zoom toggle, long-press, and
 * optional horizontal swipe controller for {@link ImageView} surfaces (lightbox images, animated
 * GIF/WebP drawables, and in-app PDF pages).
 */
public final class ZoomImageController {
    public interface CanSwipe {
        boolean can(int delta);
    }

    public interface OnSwipe {
        void swipe(int delta);
    }

    public interface OnScaleChange {
        void onScale(float scale);
    }

    private final ImageView view;
    private final Matrix matrix = new Matrix();
    private final ScaleGestureDetector scaler;
    private final GestureDetector gestures;
    private final CanSwipe canSwipe;
    private final OnSwipe onSwipe;
    private final OnScaleChange onScaleChange;
    private final int touchSlop;
    private float currentScale = 1f;
    private float downRawX, downRawY, lastX, lastY;
    private float lastFocusX, lastFocusY;
    private boolean hasLastFocus;
    private float lastMultiX, lastMultiY;
    private boolean hasLastMulti;
    private long downTimeMs;
    private boolean swipingGallery;
    private boolean swipeCommitted;
    private boolean multiTouchActive;

    public ZoomImageController(
            ImageView view,
            Runnable onSingleTap,
            Runnable onLongPress,
            CanSwipe canSwipe,
            OnSwipe onSwipe) {
        this(view, onSingleTap, onLongPress, canSwipe, onSwipe, null);
    }

    public ZoomImageController(
            ImageView view,
            Runnable onSingleTap,
            Runnable onLongPress,
            CanSwipe canSwipe,
            OnSwipe onSwipe,
            OnScaleChange onScaleChange) {
        this.view = view;
        this.canSwipe = canSwipe;
        this.onSwipe = onSwipe;
        this.onScaleChange = onScaleChange;
        this.touchSlop = Math.max(8, ViewConfiguration.get(view.getContext()).getScaledTouchSlop());
        view.setScaleType(ImageView.ScaleType.MATRIX);
        scaler = new ScaleGestureDetector(view.getContext(), new ScaleGestureDetector.SimpleOnScaleGestureListener() {
            @Override
            public boolean onScaleBegin(ScaleGestureDetector detector) {
                swipingGallery = false;
                if (view.getTranslationX() != 0f) view.setTranslationX(0f);
                lastFocusX = detector.getFocusX();
                lastFocusY = detector.getFocusY();
                hasLastFocus = true;
                hasLastMulti = false;
                return true;
            }

            @Override
            public boolean onScale(ScaleGestureDetector detector) {
                swipingGallery = false;
                if (view.getTranslationX() != 0f) view.setTranslationX(0f);
                float focusX = detector.getFocusX();
                float focusY = detector.getFocusY();
                float prevFocusX = hasLastFocus ? lastFocusX : focusX;
                float prevFocusY = hasLastFocus ? lastFocusY : focusY;
                float factor = detector.getScaleFactor();
                float next = ZoomMath.clampScale(currentScale * factor, 0.8f, 5f);
                float applied = next / currentScale;
                currentScale = next;
                matrix.postScale(applied, applied, prevFocusX, prevFocusY);
                matrix.postTranslate(focusX - prevFocusX, focusY - prevFocusY);
                clampAndApplyMatrix();
                notifyScale();
                lastFocusX = focusX;
                lastFocusY = focusY;
                hasLastFocus = true;
                return true;
            }

            @Override
            public void onScaleEnd(ScaleGestureDetector detector) {
                hasLastFocus = false;
                hasLastMulti = false;
            }
        });
        gestures = new GestureDetector(view.getContext(), new GestureDetector.SimpleOnGestureListener() {
            @Override
            public boolean onSingleTapConfirmed(MotionEvent e) {
                if (onSingleTap != null) onSingleTap.run();
                return true;
            }

            @Override
            public void onLongPress(MotionEvent e) {
                if (!multiTouchActive && !scaler.isInProgress() && !swipingGallery && onLongPress != null) {
                    onLongPress.run();
                }
            }

            @Override
            public boolean onDoubleTap(MotionEvent e) {
                if (currentScale > 1.25f) {
                    fit();
                } else {
                    float applied = 2.5f / currentScale;
                    currentScale = 2.5f;
                    matrix.postScale(applied, applied, e.getX(), e.getY());
                    clampAndApplyMatrix();
                    notifyScale();
                }
                return true;
            }
        });
        view.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> {
            if (currentScale <= 1.05f) fit();
        });
        view.setOnTouchListener((v, event) -> {
            int action = event.getActionMasked();
            if (action == MotionEvent.ACTION_DOWN) {
                multiTouchActive = false;
                hasLastFocus = false;
                hasLastMulti = false;
            } else if (action == MotionEvent.ACTION_POINTER_DOWN || action == MotionEvent.ACTION_POINTER_UP) {
                multiTouchActive = true;
                hasLastFocus = false;
                hasLastMulti = false;
            } else if (event.getPointerCount() >= 2) {
                multiTouchActive = true;
            }
            if (currentScale > 1.03f || multiTouchActive) {
                android.view.ViewParent parent = view.getParent();
                if (parent != null) parent.requestDisallowInterceptTouchEvent(true);
            }
            scaler.onTouchEvent(event);
            gestures.onTouchEvent(event);
            switch (action) {
                case MotionEvent.ACTION_DOWN:
                    downRawX = event.getRawX();
                    downRawY = event.getRawY();
                    downTimeMs = event.getEventTime();
                    lastX = event.getX();
                    lastY = event.getY();
                    swipingGallery = false;
                    swipeCommitted = false;
                    view.animate().cancel();
                    break;
                case MotionEvent.ACTION_POINTER_UP:
                    if (event.getPointerCount() == 2) {
                        int remainIdx = event.getActionIndex() == 0 ? 1 : 0;
                        lastX = event.getX(remainIdx);
                        lastY = event.getY(remainIdx);
                    }
                    break;
                case MotionEvent.ACTION_MOVE:
                    if (event.getPointerCount() >= 2) {
                        if (scaler.isInProgress()) {
                            hasLastMulti = false;
                        } else if (currentScale > 1.03f) {
                            float cx = pointerCenterX(event);
                            float cy = pointerCenterY(event);
                            if (hasLastMulti) {
                                matrix.postTranslate(cx - lastMultiX, cy - lastMultiY);
                                clampAndApplyMatrix();
                            }
                            lastMultiX = cx;
                            lastMultiY = cy;
                            hasLastMulti = true;
                        }
                    } else if (!scaler.isInProgress() && event.getPointerCount() == 1) {
                        hasLastMulti = false;
                        if (currentScale > 1.03f) {
                            matrix.postTranslate(event.getX() - lastX, event.getY() - lastY);
                            clampAndApplyMatrix();
                        } else if (!multiTouchActive && onSwipe != null && canSwipe != null) {
                            float totalDx = event.getRawX() - downRawX;
                            float totalDy = event.getRawY() - downRawY;
                            if (!swipingGallery && Math.abs(totalDx) > touchSlop
                                    && Math.abs(totalDx) > Math.abs(totalDy) * 1.1f) {
                                swipingGallery = true;
                            }
                            if (swipingGallery) {
                                int delta = totalDx < 0 ? 1 : -1;
                                float visualDx = canSwipe.can(delta) ? totalDx : totalDx * 0.25f;
                                view.setTranslationX(visualDx);
                            }
                        }
                        lastX = event.getX();
                        lastY = event.getY();
                    }
                    break;
                case MotionEvent.ACTION_UP:
                case MotionEvent.ACTION_CANCEL:
                    hasLastFocus = false;
                    hasLastMulti = false;
                    if (currentScale < 1f) fit();
                    if (action == MotionEvent.ACTION_UP
                            && swipingGallery && !swipeCommitted && onSwipe != null && canSwipe != null) {
                        float totalDx = event.getRawX() - downRawX;
                        long dt = Math.max(1L, event.getEventTime() - downTimeMs);
                        float velocityPxPerSec = Math.abs(totalDx) * 1000f / dt;
                        float distThreshold = Math.max(Ui.dp(view.getContext(), 56), view.getWidth() * 0.16f);
                        float flingMinDist = Ui.dp(view.getContext(), 32);
                        int delta = totalDx < 0 ? 1 : -1;
                        boolean commit = (Math.abs(totalDx) >= distThreshold
                                || (Math.abs(totalDx) >= flingMinDist && velocityPxPerSec >= 320f))
                                && canSwipe.can(delta);
                        if (commit) {
                            swipeCommitted = true;
                            onSwipe.swipe(delta);
                        } else {
                            view.animate().translationX(0f).setDuration(160).start();
                        }
                    } else if (!swipeCommitted && view.getTranslationX() != 0f) {
                        view.animate().translationX(0f).setDuration(140).start();
                    }
                    swipingGallery = false;
                    break;
                default:
                    break;
            }
            return true;
        });
    }

    public void fit() {
        Drawable d = view.getDrawable();
        if (d == null || view.getWidth() == 0 || view.getHeight() == 0) return;
        int dw = d.getIntrinsicWidth();
        int dh = d.getIntrinsicHeight();
        if (dw <= 0 || dh <= 0) return;
        currentScale = 1f;
        matrix.setRectToRect(
                new RectF(0, 0, dw, dh),
                new RectF(0, 0, view.getWidth(), view.getHeight()),
                Matrix.ScaleToFit.CENTER);
        view.setImageMatrix(matrix);
        notifyScale();
    }

    public float currentScale() {
        return currentScale;
    }

    private void clampAndApplyMatrix() {
        Drawable d = view.getDrawable();
        if (d != null && view.getWidth() > 0 && view.getHeight() > 0) {
            int dw = d.getIntrinsicWidth();
            int dh = d.getIntrinsicHeight();
            if (dw > 0 && dh > 0) {
                RectF bounds = new RectF(0, 0, dw, dh);
                matrix.mapRect(bounds);
                float targetLeft = ZoomMath.clampOriginOffset(
                        bounds.left, view.getWidth(), bounds.width(), true);
                float targetTop = ZoomMath.clampOriginOffset(
                        bounds.top, view.getHeight(), bounds.height(), true);
                float dx = targetLeft - bounds.left;
                float dy = targetTop - bounds.top;
                if (Math.abs(dx) > 0.5f || Math.abs(dy) > 0.5f) {
                    matrix.postTranslate(dx, dy);
                }
            }
        }
        view.setImageMatrix(matrix);
    }

    private void notifyScale() {
        if (onScaleChange != null) onScaleChange.onScale(currentScale);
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
}
