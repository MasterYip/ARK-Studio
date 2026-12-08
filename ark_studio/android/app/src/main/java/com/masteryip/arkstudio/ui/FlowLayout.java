/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.view.View;
import android.view.ViewGroup;

/**
 * Lightweight horizontal wrapping container so metadata pills and timestamps never get truncated
 * or ellipsized under large system/app font sizes.
 */
public final class FlowLayout extends ViewGroup {
    private int hGapPx;
    private int vGapPx;

    public FlowLayout(Context context, int hGapDp, int vGapDp) {
        super(context);
        this.hGapPx = Ui.dp(context, hGapDp);
        this.vGapPx = Ui.dp(context, vGapDp);
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int maxWidth = MeasureSpec.getMode(widthMeasureSpec) == MeasureSpec.UNSPECIFIED
                ? Integer.MAX_VALUE
                : Math.max(0, MeasureSpec.getSize(widthMeasureSpec));
        int availWidth = maxWidth == Integer.MAX_VALUE
                ? Integer.MAX_VALUE
                : Math.max(0, maxWidth - getPaddingLeft() - getPaddingRight());

        int lineWidth = 0;
        int lineHeight = 0;
        int totalHeight = getPaddingTop() + getPaddingBottom();
        int maxLineWidth = 0;

        int childWidthSpec = availWidth == Integer.MAX_VALUE
                ? MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED)
                : MeasureSpec.makeMeasureSpec(availWidth, MeasureSpec.AT_MOST);
        int childHeightSpec = MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED);

        int count = getChildCount();
        for (int i = 0; i < count; i++) {
            View child = getChildAt(i);
            if (child.getVisibility() == GONE) continue;
            child.measure(childWidthSpec, childHeightSpec);
            int cw = child.getMeasuredWidth();
            int ch = child.getMeasuredHeight();
            if (lineWidth > 0 && lineWidth + hGapPx + cw > availWidth) {
                totalHeight += lineHeight + vGapPx;
                maxLineWidth = Math.max(maxLineWidth, lineWidth);
                lineWidth = cw;
                lineHeight = ch;
            } else {
                if (lineWidth > 0) lineWidth += hGapPx;
                lineWidth += cw;
                lineHeight = Math.max(lineHeight, ch);
            }
        }
        if (lineHeight > 0) {
            totalHeight += lineHeight;
            maxLineWidth = Math.max(maxLineWidth, lineWidth);
        }

        int finalWidth = MeasureSpec.getMode(widthMeasureSpec) == MeasureSpec.EXACTLY
                ? maxWidth
                : Math.min(maxWidth, maxLineWidth + getPaddingLeft() + getPaddingRight());
        int finalHeight = resolveSize(totalHeight, heightMeasureSpec);
        setMeasuredDimension(finalWidth, finalHeight);
    }

    @Override
    protected void onLayout(boolean changed, int l, int t, int r, int b) {
        int padLeft = getPaddingLeft();
        int availRight = (r - l) - getPaddingRight();
        int x = padLeft;
        int y = getPaddingTop();
        int lineHeight = 0;
        int count = getChildCount();

        // First pass per line to vertically center items of different heights on the same row.
        int lineStart = 0;
        for (int i = 0; i <= count; i++) {
            boolean endOfChildren = (i == count);
            View child = endOfChildren ? null : getChildAt(i);
            if (!endOfChildren && child.getVisibility() == GONE) continue;
            int cw = endOfChildren ? 0 : child.getMeasuredWidth();
            int ch = endOfChildren ? 0 : child.getMeasuredHeight();
            boolean wraps = !endOfChildren && x > padLeft && (x + hGapPx + cw > availRight);
            if (endOfChildren || wraps) {
                int lx = padLeft;
                for (int j = lineStart; j < i; j++) {
                    View item = getChildAt(j);
                    if (item.getVisibility() == GONE) continue;
                    int iw = item.getMeasuredWidth();
                    int ih = item.getMeasuredHeight();
                    int top = y + Math.max(0, (lineHeight - ih) / 2);
                    item.layout(lx, top, lx + iw, top + ih);
                    lx += iw + hGapPx;
                }
                if (endOfChildren) break;
                y += lineHeight + vGapPx;
                x = padLeft + cw;
                lineHeight = ch;
                lineStart = i;
            } else {
                if (x > padLeft) x += hGapPx;
                x += cw;
                lineHeight = Math.max(lineHeight, ch);
            }
        }
    }
}
