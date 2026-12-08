/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.view.View;

import com.masteryip.arkstudio.ui.Ui;

/** One inclusive date range on the shared scale of a topic or distribution calendar. */
final class ResearchTimeBar extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final float left, right;
    private final int status;

    ResearchTimeBar(Context context, long first, long days, long start, long end, String state) {
        super(context);
        left = (float) (start - first) / days;
        right = (float) (Math.max(start, end) - first + 1) / days;
        status = Ui.statusColor(context, state);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        paint.setColor(Ui.border(getContext()));
        canvas.drawRoundRect(0, 0, getWidth(), getHeight(), 4, 4, paint);
        paint.setColor(status);
        canvas.drawRoundRect(
                left * getWidth(),
                0,
                Math.max(left * getWidth() + 2, right * getWidth()),
                getHeight(),
                4,
                4,
                paint);
    }
}
