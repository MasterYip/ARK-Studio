/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.ColorFilter;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.PixelFormat;
import android.graphics.drawable.Drawable;

import androidx.core.graphics.PathParser;

import com.masteryip.arkstudio.ui.Ui;

/** Native draws of the session controls in web/js/icons.js, in its 24-unit coordinate system. */
final class SessionIcons extends Drawable {
    enum Shape {
        LIST("M8 6h13", "M8 12h13", "M8 18h13", "M3 6h.01", "M3 12h.01", "M3 18h.01"),
        SHIELD("M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10Z"),
        MORE(
                "M12 13a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z",
                "M19 13a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z",
                "M5 13a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z"),
        PLUS("M12 5v14", "M5 12h14"),
        IMAGE("M3 3h18v18H3z", "M8.5 10a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3Z", "m21 15-5-5L5 21"),
        EYE(
                "M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z",
                "M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z"),
        SEND("m22 2-7 20-4-9-9-4 20-7Z", "M22 2 11 13"),
        COPY("M8 8h12v12H8z", "M16 8V4H4v12h4"),
        EDIT("M12 20h9", "M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5Z"),
        ARROW_UP("M12 19V5", "m5 12 7-7 7 7"),
        ARROW_DOWN("M12 5v14", "m19 12-7 7-7-7"),
        X("M18 6 6 18", "M6 6l12 12"),
        STOP("M7 7h10v10H7z"),
        TERMINAL("m4 17 6-6-6-6", "M12 19h8"),
        SEARCH("M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Z", "m21 21-4.3-4.3"),
        FILE("M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8Z", "M14 2v6h6", "M16 13H8", "M16 17H8"),
        SPARKLES(
                "m12 3 1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3Z",
                "M19 15l.9 2.1L22 18l-2.1.9L19 21l-.9-2.1L16 18l2.1-.9L19 15Z",
                "M5 3l.6 1.4L7 5l-1.4.6L5 7l-.6-1.4L3 5l1.4-.6L5 3Z"),
        ARROW_RIGHT("M5 12h14", "m12 5 7 7-7 7"),
        CHEVRON_RIGHT("m9 18 6-6-6-6");
        final Path[] paths;

        Shape(String... data) {
            paths = new Path[data.length];
            for (int i = 0; i < data.length; i++)
                paths[i] = PathParser.createPathFromPathData(data[i]);
        }
    }

    private final Shape shape;
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final int size;

    SessionIcons(Context context, Shape shape, int color, int dp) {
        this.shape = shape;
        size = Ui.dp(context, dp);
        paint.setStyle(shape == Shape.STOP ? Paint.Style.FILL : Paint.Style.STROKE);
        paint.setStrokeWidth(1.8f);
        paint.setStrokeCap(Paint.Cap.ROUND);
        paint.setStrokeJoin(Paint.Join.ROUND);
        paint.setColor(color);
        setBounds(0, 0, size, size);
    }

    @Override
    public void draw(Canvas canvas) {
        int saved = canvas.save();
        canvas.translate(getBounds().left, getBounds().top);
        canvas.scale(getBounds().width() / 24f, getBounds().height() / 24f);
        for (Path path : shape.paths) canvas.drawPath(path, paint);
        canvas.restoreToCount(saved);
    }

    @Override
    public int getIntrinsicWidth() {
        return size;
    }

    @Override
    public int getIntrinsicHeight() {
        return size;
    }

    @Override
    public void setAlpha(int alpha) {
        paint.setAlpha(alpha);
        invalidateSelf();
    }

    @Override
    public void setColorFilter(ColorFilter filter) {
        paint.setColorFilter(filter);
        invalidateSelf();
    }

    @Override
    public int getOpacity() {
        return PixelFormat.TRANSLUCENT;
    }
}
