/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.view.GestureDetector;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.View;

import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/** Perspective projection of the filtered graph. One finger orbits, two zoom and pan. */
final class GraphOrbitView extends View {
    private static final class Vertex {
        final GraphModel.Node node;
        final float x, y;
        float z, sx, sy, depth, radius;
        final int color;

        Vertex(GraphModel.Box box, float x, float y, int color) {
            this.node = box.node;
            this.x = x;
            this.y = y;
            this.color = color;
            this.z = (float) Math.sin(node.uid.hashCode() * 1.37) * .68f;
        }
    }

    private final List<Vertex> vertices = new ArrayList<>();
    private final List<Vertex[]> edges = new ArrayList<>();
    private final Paint brush = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final GestureDetector gestures;
    private final ScaleGestureDetector scale;
    private final GraphCanvas.Listener listener;
    private float yaw, pitch, zoom = 1, panX, panY, previousX, previousY;
    private boolean multitouch;
    private String selected = "";

    GraphOrbitView(Context c, GraphCanvas.Listener listener) {
        super(c);
        this.listener = listener;
        setContentDescription(c.getString(R.string.graph_orbit));
        setFocusable(true);
        gestures =
                new GestureDetector(
                        c,
                        new GestureDetector.SimpleOnGestureListener() {
                            @Override
                            public boolean onDown(MotionEvent e) {
                                return true;
                            }

                            @Override
                            public boolean onSingleTapConfirmed(MotionEvent e) {
                                Vertex v = pick(e);
                                listener.select(v == null ? null : v.node);
                                performClick();
                                return true;
                            }

                            @Override
                            public boolean onDoubleTap(MotionEvent e) {
                                Vertex v = pick(e);
                                if (v != null) listener.open(v.node);
                                else fit();
                                return true;
                            }

                            @Override
                            public void onLongPress(MotionEvent e) {
                                Vertex v = pick(e);
                                if (v != null) listener.menu(v.node);
                            }

                            @Override
                            public boolean onScroll(
                                    MotionEvent a, MotionEvent b, float dx, float dy) {
                                if (!multitouch && b.getPointerCount() == 1) {
                                    yaw -= dx * .009f;
                                    pitch = Math.max(-1.48f, Math.min(1.48f, pitch - dy * .009f));
                                    invalidate();
                                }
                                return true;
                            }
                        });
        scale =
                new ScaleGestureDetector(
                        c,
                        new ScaleGestureDetector.SimpleOnScaleGestureListener() {
                            @Override
                            public boolean onScale(ScaleGestureDetector e) {
                                zoom(e.getScaleFactor());
                                return true;
                            }
                        });
    }

    void scene(GraphModel.Scene scene) {
        vertices.clear();
        edges.clear();
        Map<String, Vertex> lookup = new HashMap<>();
        float width = Math.max(100, Math.max(scene.right - scene.left, scene.bottom - scene.top));
        float cx = (scene.right + scene.left) / 2f, cy = (scene.bottom + scene.top) / 2f;
        for (GraphModel.Box b : scene.boxes) {
            Vertex v =
                    new Vertex(
                            b,
                            (b.x - cx) * 2 / width,
                            (b.y - cy) * 2 / width,
                            Ui.statusColor(getContext(), b.node.status));
            vertices.add(v);
            lookup.put(v.node.uid, v);
        }
        for (GraphModel.Edge edge : scene.links) {
            Vertex a = lookup.get(edge.source.uid), b = lookup.get(edge.target.uid);
            if (a != null && b != null) edges.add(new Vertex[] {a, b});
        }
        // Coupled depths keep connected nodes near each other without flattening disconnected
        // clusters.
        for (int i = 0; i < 3; i++)
            for (Vertex[] edge : edges) {
                float delta = (edge[1].z - edge[0].z) * .08f;
                edge[0].z += delta;
                edge[1].z -= delta;
            }
        invalidate();
    }

    void selected(String uid) {
        selected = uid;
        invalidate();
    }

    void zoom(float factor) {
        zoom = Math.max(.18f, Math.min(12, zoom * factor));
        invalidate();
    }

    void fit() {
        yaw = .35f;
        pitch = -.18f;
        zoom = 1;
        panX = 0;
        panY = 0;
        invalidate();
    }

    private Vertex pick(MotionEvent e) {
        double best = Double.MAX_VALUE;
        Vertex hit = null;
        for (Vertex v : vertices) {
            double d = Math.hypot(e.getX() - v.sx, e.getY() - v.sy);
            if (d < Math.max(Ui.dp(getContext(), 12), v.radius + 5) && d < best) {
                best = d;
                hit = v;
            }
        }
        return hit;
    }

    @Override
    public boolean performClick() {
        super.performClick();
        return true;
    }

    @Override
    public boolean onTouchEvent(MotionEvent e) {
        if (e.getActionMasked() == MotionEvent.ACTION_DOWN) multitouch = false;
        if (e.getPointerCount() > 1) {
            float x = (e.getX(0) + e.getX(1)) / 2, y = (e.getY(0) + e.getY(1)) / 2;
            if (multitouch && e.getActionMasked() == MotionEvent.ACTION_MOVE) {
                panX += x - previousX;
                panY += y - previousY;
                invalidate();
            }
            multitouch = true;
            previousX = x;
            previousY = y;
        }
        scale.onTouchEvent(e);
        gestures.onTouchEvent(e);
        return true;
    }

    @Override
    protected void onDraw(Canvas c) {
        c.drawColor(Ui.bg(getContext()));
        float size = Math.min(getWidth(), getHeight()) * .43f * zoom;
        double sy = Math.sin(yaw), cy = Math.cos(yaw), sp = Math.sin(pitch), cp = Math.cos(pitch);
        for (Vertex v : vertices) {
            double x = cy * v.x + sy * v.z, z = cy * v.z - sy * v.x;
            v.depth = (float) (z * cp + v.y * sp);
            float perspective = 2.5f / (2.5f - v.depth);
            v.sx = (float) (getWidth() * .5f + panX + x * size * perspective);
            v.sy = (float) (getHeight() * .5f + panY + (v.y * cp - z * sp) * size * perspective);
            v.radius = Math.max(3, Ui.dp(getContext(), 6) * perspective * (float) Math.sqrt(zoom));
        }
        brush.setStrokeWidth(Ui.dp(getContext(), 1));
        for (Vertex[] e : edges) {
            brush.setColor(
                    e[0].node.uid.equals(selected) || e[1].node.uid.equals(selected)
                            ? Ui.accent(getContext())
                            : Ui.border(getContext()));
            c.drawLine(e[0].sx, e[0].sy, e[1].sx, e[1].sy, brush);
        }
        vertices.sort((a, b) -> Float.compare(a.depth, b.depth));
        for (Vertex v : vertices) {
            boolean current = v.node.uid.equals(selected);
            brush.setColor(current ? Ui.accent(getContext()) : v.color);
            c.drawCircle(v.sx, v.sy, v.radius + (current ? 3 : 0), brush);
            if (current || vertices.size() <= 32 || zoom > 2 && v.depth > .25f) {
                brush.setColor(Ui.text(getContext()));
                brush.setTextSize(Ui.dp(getContext(), 12));
                c.drawText(current ? v.node.title : v.node.uid, v.sx + v.radius + 3, v.sy, brush);
            }
        }
    }
}
