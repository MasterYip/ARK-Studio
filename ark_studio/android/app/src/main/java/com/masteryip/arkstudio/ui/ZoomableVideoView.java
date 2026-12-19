/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.graphics.Matrix;
import android.graphics.SurfaceTexture;
import android.media.AudioAttributes;
import android.media.MediaPlayer;
import android.net.Uri;
import android.view.GestureDetector;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.Surface;
import android.view.TextureView;
import android.view.ViewConfiguration;
import android.widget.FrameLayout;

import java.io.IOException;
import java.util.HashMap;
import java.util.Map;

/**
 * Hardware-accelerated pinch-to-zoom (1x-5x), double-tap zoom (1x<->2.5x), and pan-clamped video
 * player backed by {@link TextureView} + {@link MediaPlayer}. Avoids {@code SurfaceView}
 * punch-through artifacts while supporting authenticated headers, local cache files, and 1x
 * gallery horizontal swipes.
 */
public final class ZoomableVideoView extends FrameLayout implements TextureView.SurfaceTextureListener {
    private static final float MIN_PINCH_SCALE = 0.85f;
    private static final float MAX_SCALE = 5.0f;
    private static final float DOUBLE_TAP_SCALE = 2.5f;

    private final TextureView textureView;
    private final Matrix transformMatrix = new Matrix();
    private final ScaleGestureDetector scaler;
    private final GestureDetector gestures;
    private final int touchSlop;

    private MediaPlayer player;
    private Surface surface;
    private String sourcePath;
    private Uri sourceUri;
    private Map<String, String> sourceHeaders;
    private boolean hasSource;
    private boolean prepared;
    private boolean wantPlaying;
    private int pendingSeekMs;
    private int cachedDuration;
    private int videoWidth;
    private int videoHeight;

    private float currentScale = 1f;
    private float panX = 0f;
    private float panY = 0f;
    private float downRawX, downRawY, lastX, lastY;
    private float lastFocusX, lastFocusY;
    private boolean hasLastFocus;
    private float lastMultiX, lastMultiY;
    private boolean hasLastMulti;
    private long downTimeMs;
    private boolean swipingGallery;
    private boolean gallerySwipeActive;
    private boolean swipeCommitted;
    private boolean multiTouchActive;

    private MediaPlayer.OnPreparedListener preparedListener;
    private MediaPlayer.OnCompletionListener completionListener;
    private MediaPlayer.OnErrorListener errorListener;
    private MediaPlayer.OnInfoListener infoListener;
    private ZoomImageController.OnScaleChange scaleChangeListener;
    private Runnable onSingleTap;
    private Runnable onLongPress;
    private ZoomImageController.CanSwipe canSwipe;
    private ZoomImageController.OnSwipe onSwipe;

    public ZoomableVideoView(Context context) {
        super(context);
        setClipChildren(true);
        setClipToPadding(true);
        setClickable(true);
        this.touchSlop = Math.max(8, ViewConfiguration.get(context).getScaledTouchSlop());

        textureView = new TextureView(context);
        textureView.setSurfaceTextureListener(this);
        addView(textureView, new LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT));

        scaler = new ScaleGestureDetector(context, new ScaleGestureDetector.SimpleOnScaleGestureListener() {
            @Override
            public boolean onScaleBegin(ScaleGestureDetector detector) {
                if (gallerySwipeActive) {
                    swipingGallery = false;
                    gallerySwipeActive = false;
                    textureView.setTranslationX(panX);
                }
                lastFocusX = detector.getFocusX();
                lastFocusY = detector.getFocusY();
                hasLastFocus = true;
                hasLastMulti = false;
                return true;
            }

            @Override
            public boolean onScale(ScaleGestureDetector detector) {
                if (gallerySwipeActive) {
                    swipingGallery = false;
                    gallerySwipeActive = false;
                    textureView.setTranslationX(panX);
                }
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
                hasLastFocus = false;
                hasLastMulti = false;
            }
        });
        gestures = new GestureDetector(context, new GestureDetector.SimpleOnGestureListener() {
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
                    resetZoom();
                } else {
                    zoomTo(DOUBLE_TAP_SCALE, e.getX(), e.getY());
                }
                return true;
            }
        });
    }

    public void setGestures(
            Runnable onSingleTap,
            Runnable onLongPress,
            ZoomImageController.CanSwipe canSwipe,
            ZoomImageController.OnSwipe onSwipe) {
        this.onSingleTap = onSingleTap;
        this.onLongPress = onLongPress;
        this.canSwipe = canSwipe;
        this.onSwipe = onSwipe;
    }

    public void setOnPreparedListener(MediaPlayer.OnPreparedListener listener) {
        this.preparedListener = listener;
    }

    public void setOnCompletionListener(MediaPlayer.OnCompletionListener listener) {
        this.completionListener = listener;
    }

    public void setOnErrorListener(MediaPlayer.OnErrorListener listener) {
        this.errorListener = listener;
    }

    public void setOnInfoListener(MediaPlayer.OnInfoListener listener) {
        this.infoListener = listener;
        if (player != null) player.setOnInfoListener(listener);
    }

    public void setOnScaleChangeListener(ZoomImageController.OnScaleChange listener) {
        this.scaleChangeListener = listener;
    }

    public void setVideoPath(String path) {
        this.sourcePath = path;
        this.sourceUri = null;
        this.sourceHeaders = null;
        this.hasSource = path != null && !path.isEmpty();
        openVideoIfReady();
    }

    public void setVideoURI(Uri uri, Map<String, String> headers) {
        this.sourcePath = null;
        this.sourceUri = uri;
        this.sourceHeaders = headers == null ? null : new HashMap<>(headers);
        this.hasSource = uri != null;
        openVideoIfReady();
    }

    public void start() {
        wantPlaying = true;
        if (player != null && prepared) {
            try {
                player.start();
            } catch (IllegalStateException ignored) {
                // Ignore transient state errors during teardown.
            }
        }
    }

    public void pause() {
        wantPlaying = false;
        if (player != null && prepared) {
            try {
                if (player.isPlaying()) player.pause();
            } catch (IllegalStateException ignored) {
                // Ignore transient state errors during teardown.
            }
        }
    }

    public boolean isPlaying() {
        if (player == null || !prepared) return false;
        try {
            return player.isPlaying();
        } catch (IllegalStateException ignored) {
            return false;
        }
    }

    public int getDuration() {
        if (player != null && prepared) {
            try {
                int dur = player.getDuration();
                if (dur > 0) cachedDuration = dur;
                return dur;
            } catch (IllegalStateException ignored) {
                return cachedDuration;
            }
        }
        return cachedDuration;
    }

    public int getCurrentPosition() {
        if (player != null && prepared) {
            try {
                return player.getCurrentPosition();
            } catch (IllegalStateException ignored) {
                return pendingSeekMs;
            }
        }
        return pendingSeekMs;
    }

    public void seekTo(int ms) {
        int clamped = Math.max(0, ms);
        pendingSeekMs = clamped;
        if (player != null && prepared) {
            try {
                player.seekTo(clamped);
            } catch (IllegalStateException ignored) {
                // Ignore transient state errors during teardown.
            }
        }
    }

    public void stopPlayback() {
        wantPlaying = false;
        hasSource = false;
        releasePlayer();
        releaseSurface();
    }

    public float currentScale() {
        return currentScale;
    }

    public void resetZoom() {
        currentScale = 1f;
        panX = 0f;
        panY = 0f;
        hasLastFocus = false;
        hasLastMulti = false;
        applyTransform();
        notifyScale();
    }

    public void zoomTo(float targetScale, float focusX, float focusY) {
        float clamped = ZoomMath.clampScale(targetScale, 1f, MAX_SCALE);
        setZoomState(clamped, focusX, focusY);
    }

    private void setZoomState(float targetScale, float focusX, float focusY) {
        setPinchZoomState(targetScale, focusX, focusY, focusX, focusY);
    }

    private void setPinchZoomState(
            float targetScale, float prevFocusX, float prevFocusY, float focusX, float focusY) {
        int vw = textureView.getWidth();
        int vh = textureView.getHeight();
        if (vw > 0 && vh > 0) {
            panX = ZoomMath.computeCenteredPinchPan(
                    panX, currentScale, targetScale, prevFocusX, focusX, vw);
            panY = ZoomMath.computeCenteredPinchPan(
                    panY, currentScale, targetScale, prevFocusY, focusY, vh);
        }
        currentScale = targetScale;
        applyTransform();
        notifyScale();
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
        int vw = textureView.getWidth();
        int vh = textureView.getHeight();
        if (vw <= 0 || vh <= 0) return;
        float[] fit = ZoomMath.computeFitSize(vw, vh, videoWidth, videoHeight);
        float[] baseScale = ZoomMath.computeTextureScale(vw, vh, videoWidth, videoHeight, 1f);
        panX = ZoomMath.clampCenteredPan(panX, vw, fit[0], currentScale);
        panY = ZoomMath.clampCenteredPan(panY, vh, fit[1], currentScale);
        transformMatrix.reset();
        transformMatrix.setScale(baseScale[0], baseScale[1], vw * 0.5f, vh * 0.5f);
        textureView.setTransform(transformMatrix);
        textureView.setPivotX(vw * 0.5f);
        textureView.setPivotY(vh * 0.5f);
        textureView.setScaleX(currentScale);
        textureView.setScaleY(currentScale);
        textureView.setTranslationX(panX);
        textureView.setTranslationY(panY);
        textureView.invalidate();
    }

    private void notifyScale() {
        if (scaleChangeListener != null) scaleChangeListener.onScale(currentScale);
    }

    private void openVideoIfReady() {
        if (!hasSource || surface == null) return;
        releasePlayer();
        MediaPlayer mp = new MediaPlayer();
        player = mp;
        prepared = false;
        cachedDuration = 0;
        mp.setSurface(surface);
        mp.setScreenOnWhilePlaying(true);
        mp.setAudioAttributes(new AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(AudioAttributes.CONTENT_TYPE_MOVIE)
                .build());
        mp.setOnVideoSizeChangedListener((p, width, height) -> {
            if (player != p) return;
            if (width > 0 && height > 0) {
                videoWidth = width;
                videoHeight = height;
                applyTransform();
            }
        });
        mp.setOnPreparedListener(p -> {
            if (player != p) return;
            prepared = true;
            if (p.getVideoWidth() > 0 && p.getVideoHeight() > 0) {
                videoWidth = p.getVideoWidth();
                videoHeight = p.getVideoHeight();
            }
            applyTransform();
            if (pendingSeekMs > 0) {
                try { p.seekTo(pendingSeekMs); } catch (IllegalStateException ignored) {}
            }
            if (preparedListener != null) preparedListener.onPrepared(p);
            if (wantPlaying && !p.isPlaying()) {
                try { p.start(); } catch (IllegalStateException ignored) {}
            }
        });
        mp.setOnCompletionListener(p -> {
            if (player != p) return;
            wantPlaying = false;
            if (completionListener != null) completionListener.onCompletion(p);
        });
        mp.setOnErrorListener((p, what, extra) -> {
            if (player != p) return true;
            prepared = false;
            return errorListener != null && errorListener.onError(p, what, extra);
        });
        if (infoListener != null) {
            mp.setOnInfoListener(infoListener);
        }
        try {
            if (sourcePath != null) {
                mp.setDataSource(sourcePath);
            } else if (sourceUri != null) {
                mp.setDataSource(getContext(), sourceUri, sourceHeaders);
            }
            mp.prepareAsync();
        } catch (IOException | IllegalArgumentException | SecurityException | IllegalStateException err) {
            prepared = false;
            if (errorListener != null) {
                errorListener.onError(mp, MediaPlayer.MEDIA_ERROR_UNKNOWN, 0);
            }
        }
    }

    private void releasePlayer() {
        prepared = false;
        if (player != null) {
            MediaPlayer old = player;
            player = null;
            try { old.setOnPreparedListener(null); } catch (Exception ignored) {}
            try { old.setOnCompletionListener(null); } catch (Exception ignored) {}
            try { old.setOnErrorListener(null); } catch (Exception ignored) {}
            try { old.setOnInfoListener(null); } catch (Exception ignored) {}
            try { old.setOnVideoSizeChangedListener(null); } catch (Exception ignored) {}
            try { old.stop(); } catch (Exception ignored) {}
            try { old.release(); } catch (Exception ignored) {}
        }
    }

    private void releaseSurface() {
        if (surface != null) {
            Surface old = surface;
            surface = null;
            try { old.release(); } catch (Exception ignored) {}
        }
    }

    @Override
    public void onSurfaceTextureAvailable(SurfaceTexture st, int width, int height) {
        releaseSurface();
        surface = new Surface(st);
        applyTransform();
        if (player != null) {
            try { player.setSurface(surface); } catch (Exception ignored) {}
        } else {
            openVideoIfReady();
        }
    }

    @Override
    public void onSurfaceTextureSizeChanged(SurfaceTexture st, int width, int height) {
        applyTransform();
    }

    @Override
    public boolean onSurfaceTextureDestroyed(SurfaceTexture st) {
        if (player != null) {
            try { player.setSurface(null); } catch (Exception ignored) {}
        }
        releaseSurface();
        return true;
    }

    @Override
    public void onSurfaceTextureUpdated(SurfaceTexture st) {}

    @Override
    protected void onSizeChanged(int w, int h, int oldw, int oldh) {
        super.onSizeChanged(w, h, oldw, oldh);
        applyTransform();
    }

    @Override
    public boolean onTouchEvent(MotionEvent event) {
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
            android.view.ViewParent parent = getParent();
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
                gallerySwipeActive = false;
                swipeCommitted = false;
                textureView.animate().cancel();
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
                            panX += cx - lastMultiX;
                            panY += cy - lastMultiY;
                            applyTransform();
                        }
                        lastMultiX = cx;
                        lastMultiY = cy;
                        hasLastMulti = true;
                    }
                } else if (!scaler.isInProgress() && event.getPointerCount() == 1) {
                    hasLastMulti = false;
                    if (currentScale > 1.03f) {
                        panX += event.getX() - lastX;
                        panY += event.getY() - lastY;
                        applyTransform();
                    } else if (!multiTouchActive && onSwipe != null && canSwipe != null) {
                        float totalDx = event.getRawX() - downRawX;
                        float totalDy = event.getRawY() - downRawY;
                        if (!swipingGallery && Math.abs(totalDx) > touchSlop
                                && Math.abs(totalDx) > Math.abs(totalDy) * 1.15f) {
                            swipingGallery = true;
                        }
                        if (swipingGallery) {
                            gallerySwipeActive = true;
                            int delta = totalDx < 0 ? 1 : -1;
                            float visualDx = canSwipe.can(delta) ? totalDx : totalDx * 0.25f;
                            textureView.setTranslationX(visualDx);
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
                if (currentScale < 1f) resetZoom();
                if (action == MotionEvent.ACTION_UP
                        && swipingGallery && !swipeCommitted && onSwipe != null && canSwipe != null) {
                    float totalDx = event.getRawX() - downRawX;
                    long dt = Math.max(1L, event.getEventTime() - downTimeMs);
                    float velocityPxPerSec = Math.abs(totalDx) * 1000f / dt;
                    float distThreshold = Math.max(Ui.dp(getContext(), 56), getWidth() * 0.16f);
                    float flingMinDist = Ui.dp(getContext(), 32);
                    int delta = totalDx < 0 ? 1 : -1;
                    boolean commit = (Math.abs(totalDx) >= distThreshold
                            || (Math.abs(totalDx) >= flingMinDist && velocityPxPerSec >= 320f))
                            && canSwipe.can(delta);
                    if (commit) {
                        swipeCommitted = true;
                        onSwipe.swipe(delta);
                    } else {
                        textureView.animate().translationX(0f).setDuration(160).start();
                    }
                } else if (gallerySwipeActive && !swipeCommitted) {
                    textureView.animate().translationX(0f).setDuration(140).start();
                }
                swipingGallery = false;
                gallerySwipeActive = false;
                break;
            default:
                break;
        }
        return true;
    }
}
