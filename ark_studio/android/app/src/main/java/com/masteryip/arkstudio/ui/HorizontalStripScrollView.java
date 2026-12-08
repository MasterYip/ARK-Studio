/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.view.MotionEvent;
import android.view.ViewConfiguration;
import android.view.ViewParent;
import android.widget.HorizontalScrollView;

import java.util.function.IntConsumer;

/**
 * Silky-smooth horizontal strip / snap-pager container that cleanly arbitrates horizontal vs
 * vertical touch intent when nested inside {@link android.widget.ScrollView} and
 * {@link androidx.swiperefreshlayout.widget.SwipeRefreshLayout}.
 *
 * <p>In free-scroll mode (project chips, channel tabs, thumbnail strips), locks parent touch
 * interception as soon as horizontal drag dominates so sideways scrolling never stalls or triggers
 * accidental pull-to-refresh. In snap-pager mode ({@link #enablePageSnapping}), adds velocity-aware
 * and low-threshold (18% width) page snapping just like a native gallery ViewPager.
 */
public class HorizontalStripScrollView extends HorizontalScrollView {
    private final int touchSlop;
    private float downX;
    private float downY;
    private int dragStartScrollX;
    private boolean horizontalLocked;
    private boolean verticalLocked;

    // Optional snap-pager mode
    private int pageWidthPx;
    private int pageCount;
    private int currentPage;
    private boolean flungThisGesture;
    private IntConsumer onPageChanged;

    public HorizontalStripScrollView(Context context) {
        super(context);
        this.touchSlop = Math.max(8, ViewConfiguration.get(context).getScaledTouchSlop());
        setHorizontalScrollBarEnabled(false);
        setOverScrollMode(OVER_SCROLL_IF_CONTENT_SCROLLS);
        setSmoothScrollingEnabled(true);
    }

    /** Enables responsive page-by-page snapping (18% drag threshold or gentle horizontal fling). */
    public void enablePageSnapping(int pageWidthPx, int pageCount, IntConsumer onPageChanged) {
        this.pageWidthPx = Math.max(1, pageWidthPx);
        this.pageCount = Math.max(1, pageCount);
        this.currentPage = 0;
        this.onPageChanged = onPageChanged;
    }

    public int getCurrentPage() {
        return currentPage;
    }

    public void snapToPage(int index, boolean smooth) {
        if (pageWidthPx <= 0 || pageCount <= 0) return;
        int clamped = Math.max(0, Math.min(pageCount - 1, index));
        int targetX = clamped * pageWidthPx;
        if (smooth) smoothScrollTo(targetX, 0);
        else scrollTo(targetX, 0);
        if (clamped != currentPage) {
            currentPage = clamped;
            if (onPageChanged != null) onPageChanged.accept(currentPage);
        }
    }

    @Override
    public boolean dispatchTouchEvent(MotionEvent ev) {
        switch (ev.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                downX = ev.getX();
                downY = ev.getY();
                dragStartScrollX = getScrollX();
                horizontalLocked = false;
                verticalLocked = false;
                flungThisGesture = false;
                // Claim initial down so ancestor SwipeRefreshLayout/ScrollView doesn't pre-steal
                requestAncestorsDisallow(true);
                break;

            case MotionEvent.ACTION_MOVE: {
                float dx = Math.abs(ev.getX() - downX);
                float dy = Math.abs(ev.getY() - downY);
                if (!horizontalLocked && !verticalLocked) {
                    if (dx > touchSlop * 0.45f && dx >= dy * 0.65f) {
                        horizontalLocked = true;
                        requestAncestorsDisallow(true);
                    } else if (dy > touchSlop * 0.85f && dy > dx * 1.25f) {
                        verticalLocked = true;
                        requestAncestorsDisallow(false);
                    }
                } else if (horizontalLocked) {
                    requestAncestorsDisallow(true);
                }
                break;
            }

            case MotionEvent.ACTION_UP:
            case MotionEvent.ACTION_CANCEL:
                requestAncestorsDisallow(false);
                boolean handled = super.dispatchTouchEvent(ev);
                if (pageWidthPx > 0 && pageCount > 1 && !flungThisGesture && !verticalLocked) {
                    snapAfterDragRelease();
                }
                horizontalLocked = false;
                verticalLocked = false;
                return handled;

            default:
                break;
        }
        return super.dispatchTouchEvent(ev);
    }

    @Override
    public void fling(int velocityX) {
        if (pageWidthPx > 0 && pageCount > 1) {
            flungThisGesture = true;
            int threshold = Math.max(280, Ui.dp(getContext(), 120));
            int target = currentPage;
            if (velocityX > threshold) {
                target = Math.min(pageCount - 1, currentPage + 1);
            } else if (velocityX < -threshold) {
                target = Math.max(0, currentPage - 1);
            } else {
                target = computeDragReleasePage();
            }
            final int finalTarget = target;
            post(() -> snapToPage(finalTarget, true));
            return;
        }
        super.fling(velocityX);
    }

    private void snapAfterDragRelease() {
        int target = computeDragReleasePage();
        post(() -> snapToPage(target, true));
    }

    private int computeDragReleasePage() {
        int deltaX = getScrollX() - dragStartScrollX;
        float trigger = pageWidthPx * 0.18f;
        if (deltaX > trigger) {
            return Math.min(pageCount - 1, currentPage + 1);
        }
        if (deltaX < -trigger) {
            return Math.max(0, currentPage - 1);
        }
        return Math.max(0, Math.min(pageCount - 1, Math.round(getScrollX() / (float) pageWidthPx)));
    }

    private void requestAncestorsDisallow(boolean disallow) {
        ViewParent p = getParent();
        while (p != null) {
            p.requestDisallowInterceptTouchEvent(disallow);
            p = p.getParent();
        }
    }
}
