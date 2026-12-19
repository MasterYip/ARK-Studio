/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.LinearLayout;

/** Applies {@link AdaptiveWidth} to existing views without changing how pages build them. */
public final class AdaptiveLayout {
    private AdaptiveLayout() {
    }

    /** Current width of {@code v} in dp, falling back to the window width before the first layout. */
    public static int widthDp(View v) {
        int dp = AdaptiveWidth.toDp(v.getWidth(), density(v));
        return dp > 0 ? dp : v.getResources().getConfiguration().screenWidthDp;
    }

    /**
     * Centers the single child of a scroll container in a capped column by giving it side margins.
     * Margins rather than padding keep the scroll view's own padding free for page code (sticky
     * header offsets reset it), and touches in the side gutters still scroll the page.
     */
    public static void centerScrollContent(ViewGroup scroll, AdaptiveWidth.Column kind) {
        int initial = scroll.getWidth() > 0 ? scroll.getWidth()
                : Math.round(scroll.getResources().getConfiguration().screenWidthDp * density(scroll));
        applyScrollInsets(scroll, kind, initial);
        scroll.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> {
            if (r - l != or - ol) {
                int width = r - l;
                // Changing margins inside a layout pass would be dropped; apply on the next frame.
                scroll.post(() -> applyScrollInsets(scroll, kind, width));
            }
        });
    }

    private static void applyScrollInsets(ViewGroup scroll, AdaptiveWidth.Column kind, int widthPx) {
        if (scroll.getChildCount() == 0 || widthPx <= 0) return;
        View child = scroll.getChildAt(0);
        ViewGroup.LayoutParams raw = child.getLayoutParams();
        if (!(raw instanceof ViewGroup.MarginLayoutParams)) return;
        ViewGroup.MarginLayoutParams lp = (ViewGroup.MarginLayoutParams) raw;
        int inset = AdaptiveWidth.sideInsetPx(widthPx, density(scroll), kind);
        if (lp.leftMargin == inset && lp.rightMargin == inset) return;
        lp.leftMargin = inset;
        lp.rightMargin = inset;
        child.setLayoutParams(lp);
    }

    /**
     * Wraps a full-width bar so its contents line up with the centered column. The side gutters
     * reuse the bar's solid background color so the bar still reads as edge to edge.
     */
    public static View centered(View bar, AdaptiveWidth.Column kind) {
        CenteredFrame frame = new CenteredFrame(bar.getContext(), kind);
        Drawable bg = bar.getBackground();
        if (bg instanceof ColorDrawable) frame.setBackgroundColor(((ColorDrawable) bg).getColor());
        frame.addView(bar, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        return frame;
    }

    /**
     * Returns {left, right} containers for a page body: both are {@code content} below the wide
     * breakpoint, two top-aligned columns added to {@code content} at or above it.
     */
    public static LinearLayout[] panes(LinearLayout content, int windowDp, int gapPx) {
        if (AdaptiveWidth.columns(windowDp) < 2) return new LinearLayout[]{content, content};
        Context c = content.getContext();
        LinearLayout row = Ui.row(c);
        row.setGravity(Gravity.TOP);
        LinearLayout left = Ui.column(c);
        LinearLayout right = Ui.column(c);
        LinearLayout.LayoutParams leftLp = Ui.lp(0, Ui.WRAP, 1f);
        leftLp.setMarginEnd(gapPx / 2);
        LinearLayout.LayoutParams rightLp = Ui.lp(0, Ui.WRAP, 1f);
        rightLp.setMarginStart(gapPx - gapPx / 2);
        row.addView(left, leftLp);
        row.addView(right, rightLp);
        content.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        return new LinearLayout[]{left, right};
    }

    private static float density(View v) {
        return v.getResources().getDisplayMetrics().density;
    }

    /** Measures its children at the capped column width and centers them. */
    static final class CenteredFrame extends FrameLayout {
        private final AdaptiveWidth.Column kind;

        CenteredFrame(Context c, AdaptiveWidth.Column kind) {
            super(c);
            this.kind = kind;
        }

        @Override
        protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
            int width = MeasureSpec.getSize(widthMeasureSpec);
            if (MeasureSpec.getMode(widthMeasureSpec) == MeasureSpec.UNSPECIFIED || width <= 0) {
                super.onMeasure(widthMeasureSpec, heightMeasureSpec);
                return;
            }
            int inner = AdaptiveWidth.contentWidthPx(width, density(this), kind);
            super.onMeasure(MeasureSpec.makeMeasureSpec(inner, MeasureSpec.EXACTLY), heightMeasureSpec);
            setMeasuredDimension(width, getMeasuredHeight());
        }

        @Override
        protected void onLayout(boolean changed, int left, int top, int right, int bottom) {
            super.onLayout(changed, left, top, right, bottom);
            int inset = AdaptiveWidth.sideInsetPx(right - left, density(this), kind);
            if (inset <= 0) return;
            for (int i = 0; i < getChildCount(); i++) {
                getChildAt(i).offsetLeftAndRight(inset);
            }
        }
    }
}
