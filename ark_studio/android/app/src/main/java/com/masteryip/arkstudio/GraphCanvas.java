/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.os.Bundle;
import android.text.TextPaint;
import android.text.TextUtils;
import android.view.GestureDetector;
import android.view.HapticFeedbackConstants;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.View;

import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.List;

/** Native graph surface; coordinates in the camera are world-space and survive density changes. */
final class GraphCanvas extends View {
    interface Listener {
        void select(GraphModel.Node node);

        void open(GraphModel.Node node);

        void menu(GraphModel.Node node);
    }

    private final Listener listener;
    private final GestureDetector gesture;
    private final ScaleGestureDetector pinch;
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint text = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final Path path = new Path();
    private final RectF rect = new RectF(), visible = new RectF();
    private final float density;
    private final int ink, muted, border, accent, card;
    private final List<GraphModel.Box> drawn = new ArrayList<>();
    private GraphModel.Scene scene;
    private String selected = "";
    private float cx, cy, zoom = 1;
    private boolean pendingFit = true, pinched;

    GraphCanvas(Context c, Listener listener) {
        super(c);
        this.listener = listener;
        density = getResources().getDisplayMetrics().density;
        ink = Ui.text(c);
        muted = Ui.muted(c);
        border = Ui.border(c);
        accent = Ui.accent(c);
        card = Ui.cardColor(c);
        setBackgroundColor(Ui.bg(c));
        setLayerType(LAYER_TYPE_HARDWARE, null);
        setFocusable(true);
        setClickable(true);
        setContentDescription(c.getString(R.string.graph_surface));
        text.setTypeface(Ui.medium(c));
        pinch =
                new ScaleGestureDetector(
                        c,
                        new ScaleGestureDetector.SimpleOnScaleGestureListener() {
                            @Override
                            public boolean onScaleBegin(ScaleGestureDetector d) {
                                pinched = true;
                                return true;
                            }

                            @Override
                            public boolean onScale(ScaleGestureDetector d) {
                                zoomAt(d.getScaleFactor(), d.getFocusX(), d.getFocusY());
                                return true;
                            }
                        });
        gesture =
                new GestureDetector(
                        c,
                        new GestureDetector.SimpleOnGestureListener() {
                            @Override
                            public boolean onDown(MotionEvent e) {
                                return true;
                            }

                            @Override
                            public boolean onScroll(
                                    MotionEvent a, MotionEvent b, float dx, float dy) {
                                if (!pinch.isInProgress() && !pinched) {
                                    cx += dx / unit();
                                    cy += dy / unit();
                                    invalidate();
                                }
                                return true;
                            }

                            @Override
                            public boolean onSingleTapConfirmed(MotionEvent e) {
                                performClick();
                                GraphModel.Box b = hit(e.getX(), e.getY());
                                listener.select(b == null ? null : b.node);
                                return true;
                            }

                            @Override
                            public boolean onDoubleTap(MotionEvent e) {
                                GraphModel.Box b = hit(e.getX(), e.getY());
                                if (b == null) zoomAt(1.8f, e.getX(), e.getY());
                                else listener.open(b.node);
                                return true;
                            }

                            @Override
                            public void onLongPress(MotionEvent e) {
                                if (!pinched) {
                                    GraphModel.Box b = hit(e.getX(), e.getY());
                                    if (b != null) {
                                        performHapticFeedback(HapticFeedbackConstants.LONG_PRESS);
                                        listener.select(b.node);
                                        listener.menu(b.node);
                                    }
                                }
                            }
                        });
    }

    @Override
    public boolean performClick() {
        super.performClick();
        return true;
    }

    private float unit() {
        return density * zoom;
    }

    private float wx(float x) {
        return cx + (x - getWidth() / 2f) / unit();
    }

    private float wy(float y) {
        return cy + (y - getHeight() / 2f) / unit();
    }

    void zoom(float factor) {
        zoomAt(factor, getWidth() / 2f, getHeight() / 2f);
    }

    private void zoomAt(float factor, float x, float y) {
        float worldX = wx(x), worldY = wy(y);
        zoom = Math.max(.003f, Math.min(5f, zoom * factor));
        cx += worldX - wx(x);
        cy += worldY - wy(y);
        invalidate();
    }

    @Override
    public boolean onTouchEvent(MotionEvent e) {
        if (e.getActionMasked() == MotionEvent.ACTION_DOWN) pinched = false;
        pinch.onTouchEvent(e);
        gesture.onTouchEvent(e);
        return true;
    }

    Bundle camera() {
        Bundle b = new Bundle();
        b.putFloat("cx", cx);
        b.putFloat("cy", cy);
        b.putFloat("zoom", zoom);
        return b;
    }

    void restore(Bundle b) {
        if (b == null) return;
        cx = b.getFloat("cx");
        cy = b.getFloat("cy");
        zoom = b.getFloat("zoom", 1);
        pendingFit = false;
        invalidate();
    }

    void scene(GraphModel.Scene next, boolean fit) {
        scene = next;
        drawn.clear();
        if (fit) pendingFit = true;
        if (pendingFit) fit();
        invalidate();
    }

    void select(String uid, boolean center) {
        selected = uid;
        GraphModel.Box b = scene == null ? null : scene.byUid.get(uid);
        if (center && b != null) {
            cx = b.x;
            cy = b.y;
            zoom = Math.max(zoom, .9f);
        }
        invalidate();
    }

    void fit() {
        if (scene == null || getWidth() <= 0 || getHeight() <= 0) {
            pendingFit = true;
            return;
        }
        cx = (scene.left + scene.right) / 2;
        cy = (scene.top + scene.bottom) / 2;
        zoom =
                Math.max(
                        .003f,
                        Math.min(
                                1.25f,
                                Math.min(
                                        getWidth() / density / (scene.right - scene.left + 48),
                                        getHeight() / density / (scene.bottom - scene.top + 52))));
        pendingFit = false;
        invalidate();
    }

    @Override
    protected void onSizeChanged(int w, int h, int oldW, int oldH) {
        if (pendingFit) fit();
    }

    private GraphModel.Box hit(float x, float y) {
        float gx = wx(x), gy = wy(y), tolerance = Math.min(12, 4 / zoom);
        for (int i = drawn.size() - 1; i >= 0; i--) {
            GraphModel.Box b = drawn.get(i);
            if (Math.abs(gx - b.x) < b.w / 2 + tolerance
                    && Math.abs(gy - b.y) < b.h / 2 + tolerance) return b;
        }
        return null;
    }

    private static int typeColor(String type) {
        switch (type) {
            case "topic":
                return 0xff8566bc;
            case "task":
                return 0xff408abe;
            case "claim":
                return 0xffb57934;
            case "decision":
                return 0xffa55f89;
            case "experiment":
                return 0xff4f9982;
            case "question":
                return 0xffac745b;
            default:
                return 0xff6c8397;
        }
    }

    @Override
    protected void onDraw(Canvas c) {
        super.onDraw(c);
        if (scene == null) return;
        c.save();
        c.translate(getWidth() / 2f, getHeight() / 2f);
        c.scale(unit(), unit());
        c.translate(-cx, -cy);
        visible.set(wx(0), wy(0), wx(getWidth()), wy(getHeight()));
        boolean overview = zoom < .25f;
        for (GraphModel.Edge e : scene.links) {
            GraphModel.Box a = scene.byUid.get(e.source.uid), b = scene.byUid.get(e.target.uid);
            if (a == b
                    || Math.max(a.x, b.x) + 100 < visible.left
                    || Math.min(a.x, b.x) - 100 > visible.right
                    || Math.max(a.y, b.y) + 36 < visible.top
                    || Math.min(a.y, b.y) - 36 > visible.bottom) continue;
            boolean emphasis = e.source.uid.equals(selected) || e.target.uid.equals(selected);
            paint.setStyle(Paint.Style.STROKE);
            paint.setColor(emphasis ? accent : muted);
            paint.setAlpha(emphasis ? 230 : 95);
            paint.setStrokeWidth(Math.min(8, (emphasis ? 2f : 1f) / zoom));
            float dx = b.x - a.x, dy = b.y - a.y;
            float out = Math.max(Math.abs(dx) / (a.w / 2), Math.abs(dy) / (a.h / 2));
            float in = Math.max(Math.abs(dx) / (b.w / 2), Math.abs(dy) / (b.h / 2));
            if (out < 1 || in < 1) continue;
            float sx = a.x + dx / out, sy = a.y + dy / out, tx = b.x - dx / in, ty = b.y - dy / in;
            path.reset();
            path.moveTo(sx, sy);
            float angle = (float) Math.atan2(dy, dx);
            if ((scene.mode == GraphModel.Mode.MIND || scene.mode == GraphModel.Mode.NODE)
                    && Math.abs(tx - sx) > 24) {
                float mid = (sx + tx) / 2;
                path.cubicTo(mid, sy, mid, ty, tx, ty);
                angle = tx > sx ? 0 : (float) Math.PI;
            } else path.lineTo(tx, ty);
            c.drawPath(path, paint);
            if (!overview || emphasis) {
                float arrow = Math.min(16, 7 / zoom);
                path.reset();
                path.moveTo(tx, ty);
                path.lineTo(
                        tx - arrow * (float) Math.cos(angle - .46),
                        ty - arrow * (float) Math.sin(angle - .46));
                path.lineTo(
                        tx - arrow * (float) Math.cos(angle + .46),
                        ty - arrow * (float) Math.sin(angle + .46));
                path.close();
                paint.setStyle(Paint.Style.FILL);
                c.drawPath(path, paint);
            }
        }
        paint.setAlpha(255);
        drawn.clear();
        text.setColor(muted);
        text.setTextSize(12);
        for (GraphModel.Guide g : scene.guides)
            if (g.y + 15 > visible.top
                    && g.y - 15 < visible.bottom
                    && g.x + 180 > visible.left
                    && g.x < visible.right) c.drawText(g.text, g.x, g.y, text);
        for (GraphModel.Box b : scene.boxes) {
            rect.set(b.x - b.w / 2, b.y - b.h / 2, b.x + b.w / 2, b.y + b.h / 2);
            if (!RectF.intersects(visible, rect)) continue;
            drawn.add(b);
            boolean active = b.node.uid.equals(selected);
            int color = typeColor(b.node.type);
            paint.setStyle(Paint.Style.FILL);
            paint.setColor(overview ? color : card);
            c.drawRoundRect(rect, 8, 8, paint);
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(active ? 3 / zoom : 1);
            paint.setColor(active ? accent : border);
            c.drawRoundRect(rect, 8, 8, paint);
            if (!overview) {
                paint.setStyle(Paint.Style.FILL);
                paint.setColor(color);
                c.drawRoundRect(
                        rect.left + 1, rect.top + 5, rect.left + 4, rect.bottom - 5, 2, 2, paint);
                if (b.w > 42) {
                    text.setColor(color);
                    text.setTextSize(10);
                    c.drawText(
                            TextUtils.ellipsize(
                                            b.node.uid, text, b.w - 14, TextUtils.TruncateAt.END)
                                    .toString(),
                            rect.left + 9,
                            b.y - 5,
                            text);
                    text.setTextSize(12);
                    text.setColor(ink);
                    c.drawText(
                            TextUtils.ellipsize(
                                            b.node.title, text, b.w - 15, TextUtils.TruncateAt.END)
                                    .toString(),
                            rect.left + 9,
                            b.y + 12,
                            text);
                }
            }
        }
        c.restore();
    }
}
