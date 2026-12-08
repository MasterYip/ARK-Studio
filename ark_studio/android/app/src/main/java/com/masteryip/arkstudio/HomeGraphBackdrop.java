/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RadialGradient;
import android.graphics.Shader;
import android.view.View;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.HashMap;
import java.util.Map;

/** The web Home hero's graph paper, indigo wash and sample of actual project nodes. */
final class HomeGraphBackdrop extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final JSONArray edges;
    private final Map<Long, float[]> positions = new HashMap<>();
    private final float step;
    private final int accent, base, border;
    private RadialGradient wash, violet;

    HomeGraphBackdrop(Context context, JSONObject graph) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
        step = Ui.dp(context, 28);
        accent = Ui.accent(context);
        base = Ui.cardColor(context);
        border = Ui.border(context);
        JSONArray nodes = graph == null ? null : graph.optJSONArray("nodes");
        edges = graph == null ? null : graph.optJSONArray("edges");
        for (int i = 0; nodes != null && i < nodes.length(); i++) {
            JSONObject n = nodes.optJSONObject(i);
            if (n == null) continue;
            double angle = i * 2.3999632297;
            float radius = (float)Math.sqrt((i + 0.5) / nodes.length());
            positions.put(n.optLong("id"), new float[]{
                    .82f + .30f * radius * (float)Math.cos(angle),
                    .50f + .60f * radius * (float)Math.sin(angle),
                    n.optInt("degree")});
        }
    }

    // This decorative layer fills the measured hero. While the parent is finding its
    // wrap-content height, only the foreground text and controls should contribute.
    @Override protected void onMeasure(int widthSpec, int heightSpec) {
        int height = MeasureSpec.getMode(heightSpec) == MeasureSpec.EXACTLY
                ? MeasureSpec.getSize(heightSpec) : 0;
        setMeasuredDimension(MeasureSpec.getSize(widthSpec), height);
    }

    @Override
    protected void onSizeChanged(int w, int h, int oldw, int oldh) {
        if (w <= 0 || h <= 0) return;
        wash = new RadialGradient(w, 0, w * .82f,
                ColorUtils.blendARGB(base, accent, .24f), base, Shader.TileMode.CLAMP);
        violet = new RadialGradient(0, h, w * .6f,
                ColorUtils.setAlphaComponent(0xff8b5cf6, 43), 0x008b5cf6, Shader.TileMode.CLAMP);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        int w = getWidth(), h = getHeight();
        paint.setStyle(Paint.Style.FILL);
        paint.setColor(base);
        paint.setShader(wash);
        canvas.drawRect(0, 0, w, h, paint);
        paint.setShader(violet);
        canvas.drawRect(0, 0, w, h, paint);
        paint.setShader(null);
        paint.setStrokeWidth(1);
        paint.setColor(ColorUtils.setAlphaComponent(Ui.muted(getContext()), 24));
        for (float x = 0; x < w; x += step) canvas.drawLine(x, 0, x, h, paint);
        for (float y = 0; y < h; y += step) canvas.drawLine(0, y, w, y, paint);
        paint.setColor(ColorUtils.setAlphaComponent(accent, 45));
        for (int i = 0; edges != null && i < edges.length(); i++) {
            JSONObject edge = edges.optJSONObject(i);
            if (edge == null) continue;
            float[] start = positions.get(edge.optLong("source")), end = positions.get(edge.optLong("target"));
            if (start != null && end != null) canvas.drawLine(start[0]*w, start[1]*h, end[0]*w, end[1]*h, paint);
        }
        for (float[] point : positions.values()) {
            float r = Ui.dp(getContext(), 2 + Math.min(3, point[2]));
            paint.setColor(ColorUtils.setAlphaComponent(accent, 22));
            canvas.drawCircle(point[0]*w, point[1]*h, r + Ui.dp(getContext(), 3), paint);
            paint.setColor(ColorUtils.setAlphaComponent(accent, 77));
            canvas.drawCircle(point[0]*w, point[1]*h, r, paint);
        }
        paint.setColor(border);
        paint.setStyle(Paint.Style.STROKE);
        int corner = Ui.dp(getContext(), 14);
        canvas.drawRoundRect(.5f, .5f, w-.5f, h-.5f, corner, corner, paint);
    }
}
