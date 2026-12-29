/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.annotation.SuppressLint;
import android.content.Context;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.Ui;

/**
 * Coordinates transcript scrolling for {@link RunActivity}: keeps the viewport pinned to the
 * bottom across post-layout rebuilds, keyboard resizes, and composer input; suppresses focus
 * top-snaps on tall selectable text blocks; distinguishes user drags from layout clamps; and
 * manages the floating jump-to-bottom pill button.
 */
final class SessionScrollController {
    static final int NEAR_BOTTOM_DP = 48;
    static final int SHOW_JUMP_DP = 180;
    static final int LOAD_OLDER_TOP_DP = 140;
    static final int TOP_OVERSCROLL_PULL_DP = 36;
    static final int MAX_POST_LAYOUT_RETRIES = 6;

    static final class State {
        enum PendingAction {
            NONE,
            SCROLL_TO_BOTTOM,
            SMOOTH_TO_BOTTOM,
            PRESERVE_Y,
            PRESERVE_OLDER_ANCHOR
        }

        final int nearBottomPx;
        final int showJumpPx;
        final int loadOlderTopPx;

        boolean pinnedToBottom = true;
        boolean rawMode = false;
        boolean scrolledFarUp = false;
        boolean userTouchActive = false;
        boolean userScrollInitiated = false;
        boolean programmaticScroll = false;
        boolean smoothScrollingToBottom = false;
        boolean rebuilding = false;
        boolean pendingUserToggle = false;
        boolean topPullTriggered = false;

        PendingAction pendingAction = PendingAction.NONE;
        int preservedY = 0;
        int olderBaseHeight = 0;
        int olderBaseScrollY = 0;

        int lastContentHeight = 0;
        int lastViewportHeight = 0;
        int lastScrollY = 0;

        State(int nearBottomPx, int showJumpPx, int loadOlderTopPx) {
            this.nearBottomPx = Math.max(0, nearBottomPx);
            this.showJumpPx = Math.max(this.nearBottomPx, showJumpPx);
            this.loadOlderTopPx = Math.max(0, loadOlderTopPx);
        }

        static int maxScroll(int contentHeight, int viewportHeight) {
            return Math.max(0, contentHeight - viewportHeight);
        }

        static int distanceFromBottom(int scrollY, int contentHeight, int viewportHeight) {
            return Math.max(0, maxScroll(contentHeight, viewportHeight) - Math.max(0, scrollY));
        }

        boolean isJumpButtonVisible() {
            return !rawMode && scrolledFarUp;
        }

        void onUserTouchDown() {
            if (!userTouchActive) {
                topPullTriggered = false;
            }
            userTouchActive = true;
            userScrollInitiated = true;
            smoothScrollingToBottom = false;
            if (pendingAction == PendingAction.SCROLL_TO_BOTTOM
                    || pendingAction == PendingAction.SMOOTH_TO_BOTTOM
                    || pendingAction == PendingAction.PRESERVE_Y) {
                pendingAction = PendingAction.NONE;
            }
        }

        void onUserTouchUp() {
            userTouchActive = false;
            topPullTriggered = false;
        }

        /**
         * Detects a deliberate downward pull while already at (or near) the top of the transcript,
         * where {@code scrollY} remains {@code 0} and {@code onScrollChanged} never fires.
         */
        boolean onTopPullMove(float rawY, float downRawY, int scrollY, int pullThresholdPx) {
            if (rebuilding || programmaticScroll || !userTouchActive || topPullTriggered) {
                return false;
            }
            if (scrollY <= loadOlderTopPx && (rawY - downRawY) >= Math.max(1, pullThresholdPx)) {
                topPullTriggered = true;
                pinnedToBottom = false;
                return true;
            }
            return false;
        }

        boolean onScrollChanged(int scrollY, int oldScrollY, int contentHeight, int viewportHeight) {
            int max = maxScroll(contentHeight, viewportHeight);
            int dist = Math.max(0, max - Math.max(0, scrollY));
            boolean viewportStable = lastViewportHeight == 0 || viewportHeight == lastViewportHeight;
            boolean contentShrank = lastContentHeight > 0 && contentHeight < lastContentHeight;
            boolean sizeStable = viewportStable && !contentShrank;

            if (rebuilding || programmaticScroll) {
                if (!rebuilding) {
                    updateDistanceState(scrollY, contentHeight, viewportHeight);
                }
                lastScrollY = scrollY;
                lastContentHeight = contentHeight;
                lastViewportHeight = viewportHeight;
                return false;
            }

            if (smoothScrollingToBottom) {
                if (dist <= nearBottomPx) {
                    smoothScrollingToBottom = false;
                    pinnedToBottom = true;
                    scrolledFarUp = false;
                }
                lastScrollY = scrollY;
                lastContentHeight = contentHeight;
                lastViewportHeight = viewportHeight;
                return false;
            }

            boolean userMoved = userScrollInitiated && sizeStable;
            if (userMoved && scrollY < oldScrollY && dist > nearBottomPx) {
                pinnedToBottom = false;
            }
            if (dist <= nearBottomPx) {
                pinnedToBottom = true;
                if (!userTouchActive) {
                    userScrollInitiated = false;
                }
            }

            updateDistanceState(scrollY, contentHeight, viewportHeight);
            boolean shouldLoadOlder = userMoved && scrollY < oldScrollY && scrollY <= loadOlderTopPx;
            lastScrollY = scrollY;
            lastContentHeight = contentHeight;
            lastViewportHeight = viewportHeight;
            return shouldLoadOlder;
        }

        int onLayoutChanged(int contentHeight, int viewportHeight, int currentScrollY) {
            boolean sizeChanged = contentHeight != lastContentHeight || viewportHeight != lastViewportHeight;
            int max = maxScroll(contentHeight, viewportHeight);
            int target = -1;

            if (rebuilding) {
                lastContentHeight = contentHeight;
                lastViewportHeight = viewportHeight;
                return -1;
            }

            if (pendingAction == PendingAction.PRESERVE_OLDER_ANCHOR) {
                int delta = Math.max(0, contentHeight - olderBaseHeight);
                target = Math.min(max, Math.max(0, olderBaseScrollY + delta));
                pendingAction = PendingAction.NONE;
            } else if (pendingAction == PendingAction.PRESERVE_Y) {
                target = Math.min(max, Math.max(0, preservedY));
                pendingAction = PendingAction.NONE;
            } else if (pendingAction == PendingAction.SCROLL_TO_BOTTOM) {
                target = max;
                pendingAction = PendingAction.NONE;
                smoothScrollingToBottom = false;
            } else if (pendingAction == PendingAction.SMOOTH_TO_BOTTOM) {
                if (sizeChanged && pinnedToBottom && !userTouchActive) {
                    target = max;
                    smoothScrollingToBottom = false;
                }
                pendingAction = PendingAction.NONE;
            } else if (pinnedToBottom && !userTouchActive && sizeChanged) {
                target = max;
                smoothScrollingToBottom = false;
            }

            lastContentHeight = contentHeight;
            lastViewportHeight = viewportHeight;
            int effectiveY = target >= 0 ? target : Math.min(max, Math.max(0, currentScrollY));
            updateDistanceState(effectiveY, contentHeight, viewportHeight);
            lastScrollY = effectiveY;
            return target;
        }

        void onComposerInteraction() {
            pinnedToBottom = true;
            scrolledFarUp = false;
            userScrollInitiated = false;
            smoothScrollingToBottom = false;
            pendingUserToggle = false;
            pendingAction = PendingAction.SCROLL_TO_BOTTOM;
        }

        void onMessageSent() {
            onComposerInteraction();
        }

        void onJumpToBottomClick() {
            pinnedToBottom = true;
            scrolledFarUp = false;
            userScrollInitiated = false;
            smoothScrollingToBottom = true;
            pendingUserToggle = false;
            pendingAction = PendingAction.SMOOTH_TO_BOTTOM;
        }

        void onRawModeChanged(boolean open) {
            rawMode = open;
        }

        void captureOlderAnchor(int contentHeight, int scrollY) {
            olderBaseHeight = Math.max(0, contentHeight);
            olderBaseScrollY = Math.max(0, scrollY);
            pinnedToBottom = false;
        }

        void markUserToggle() {
            pendingUserToggle = true;
        }

        /**
         * Preserves the current scroll offset across an in-place visibility toggle (no tree rebuild)
         * without polluting {@link #pendingUserToggle} for future rebuilds (T-0548).
         */
        void markInPlaceToggle(int currentScrollY) {
            preservedY = Math.max(0, currentScrollY);
            pendingAction = PendingAction.PRESERVE_Y;
            smoothScrollingToBottom = false;
            pendingUserToggle = false;
        }

        void beginRebuild() {
            rebuilding = true;
        }

        void endRebuild(boolean wasLoadingOlder, int previousY) {
            rebuilding = false;
            boolean userToggled = pendingUserToggle;
            pendingUserToggle = false;
            if (wasLoadingOlder) {
                pinnedToBottom = false;
                pendingAction = PendingAction.PRESERVE_OLDER_ANCHOR;
            } else if (userToggled) {
                preservedY = Math.max(0, previousY);
                pendingAction = PendingAction.PRESERVE_Y;
            } else if (pinnedToBottom) {
                pendingAction = PendingAction.SCROLL_TO_BOTTOM;
            } else {
                preservedY = Math.max(0, previousY);
                pendingAction = PendingAction.PRESERVE_Y;
            }
        }

        void resetToBottom() {
            pinnedToBottom = true;
            scrolledFarUp = false;
            userScrollInitiated = false;
            smoothScrollingToBottom = false;
            pendingUserToggle = false;
            pendingAction = PendingAction.SCROLL_TO_BOTTOM;
        }

        private void updateDistanceState(int scrollY, int contentHeight, int viewportHeight) {
            int max = maxScroll(contentHeight, viewportHeight);
            int dist = Math.max(0, max - Math.max(0, scrollY));
            if (max <= nearBottomPx || dist <= nearBottomPx) {
                scrolledFarUp = false;
            } else if (dist >= showJumpPx) {
                scrolledFarUp = true;
            }
        }
    }

    private final ScrollView scroll;
    private final LinearLayout content;
    private final TextView jumpButton;
    private final State state;
    private final Runnable onLoadOlder;
    private final int topPullPx;
    private boolean touchDownRecorded = false;
    private float touchDownRawY = 0f;
    private final Runnable postLayoutCheck = this::runPostLayoutCheck;
    private int postLayoutRetries = 0;

    @SuppressLint("ClickableViewAccessibility")
    SessionScrollController(Context host, FrameLayout stage, ScrollView scroll,
                            LinearLayout content, EditText composer, Runnable onLoadOlder) {
        this.scroll = scroll;
        this.content = content;
        this.onLoadOlder = onLoadOlder;
        this.topPullPx = Ui.dp(host, TOP_OVERSCROLL_PULL_DP);
        this.state = new State(
                Ui.dp(host, NEAR_BOTTOM_DP),
                Ui.dp(host, SHOW_JUMP_DP),
                Ui.dp(host, LOAD_OLDER_TOP_DP));

        jumpButton = Ui.mediumLabel(host, host.getString(R.string.simple_scroll_to_bottom),
                12.5f, Ui.accent(host));
        jumpButton.setGravity(Gravity.CENTER);
        jumpButton.setBackground(Ui.rounded(Ui.cardColor(host), Ui.accent(host), host, 999));
        jumpButton.setElevation(Ui.dp(host, 4));
        jumpButton.setPadding(Ui.dp(host, 13), Ui.dp(host, 8), Ui.dp(host, 13), Ui.dp(host, 8));
        jumpButton.setVisibility(View.GONE);
        Ui.clickable(jumpButton, v -> jumpToBottom());
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        lp.setMargins(0, 0, Ui.dp(host, 16), Ui.dp(host, 16));
        stage.addView(jumpButton, lp);

        scroll.setOnTouchListener((v, event) -> {
            int action = event.getActionMasked();
            if (action == MotionEvent.ACTION_DOWN) {
                touchDownRecorded = true;
                touchDownRawY = event.getRawY();
                state.onUserTouchDown();
            } else if (action == MotionEvent.ACTION_MOVE) {
                if (!touchDownRecorded) {
                    touchDownRecorded = true;
                    touchDownRawY = event.getRawY();
                }
                state.onUserTouchDown();
                if (this.onLoadOlder != null
                        && state.onTopPullMove(event.getRawY(), touchDownRawY, scroll.getScrollY(), topPullPx)) {
                    this.onLoadOlder.run();
                }
            } else if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
                touchDownRecorded = false;
                state.onUserTouchUp();
            }
            return false;
        });

        scroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
            boolean shouldLoadOlder = state.onScrollChanged(sy, osy, content.getHeight(), scroll.getHeight());
            syncJumpButton();
            if (shouldLoadOlder && this.onLoadOlder != null) {
                this.onLoadOlder.run();
            }
        });

        View.OnLayoutChangeListener layoutListener = (v, l, t, r, b, ol, ot, or, ob) -> handleLayoutChange();
        content.addOnLayoutChangeListener(layoutListener);
        scroll.addOnLayoutChangeListener(layoutListener);

        if (composer != null) {
            composer.setOnFocusChangeListener((v, hasFocus) -> {
                if (hasFocus) onComposerInteraction();
            });
            composer.setOnClickListener(v -> onComposerInteraction());
        }
    }

    void syncAfterIncrementalUpdate(boolean appendedTail) {
        if (appendedTail && state.pinnedToBottom && !state.userTouchActive) {
            state.pendingAction = State.PendingAction.SCROLL_TO_BOTTOM;
        }
        schedulePostLayoutCheck();
    }

    void beginRebuild() {
        clearContentFocus();
        content.setDescendantFocusability(ViewGroup.FOCUS_BLOCK_DESCENDANTS);
        state.beginRebuild();
    }

    void endRebuild(boolean wasLoadingOlder, int previousY) {
        clearContentFocus();
        content.setDescendantFocusability(ViewGroup.FOCUS_BEFORE_DESCENDANTS);
        state.endRebuild(wasLoadingOlder, previousY);
        schedulePostLayoutCheck();
    }

    void captureOlderAnchor() {
        state.captureOlderAnchor(content.getHeight(), scroll.getScrollY());
    }

    void markUserToggle() {
        state.markUserToggle();
    }

    void markInPlaceToggle() {
        state.markInPlaceToggle(scroll.getScrollY());
        schedulePostLayoutCheck();
    }

    void onMessageSent() {
        state.onMessageSent();
        flushScrollToBottomIfReady();
    }

    void onComposerInteraction() {
        state.onComposerInteraction();
        flushScrollToBottomIfReady();
    }

    void onRawModeChanged(boolean open) {
        state.onRawModeChanged(open);
        syncJumpButton();
    }

    void resetToBottom() {
        state.resetToBottom();
        syncJumpButton();
        schedulePostLayoutCheck();
    }

    private void jumpToBottom() {
        state.onJumpToBottomClick();
        syncJumpButton();
        int max = State.maxScroll(content.getHeight(), scroll.getHeight());
        applyScrollTo(max, true);
        if (State.distanceFromBottom(scroll.getScrollY(), content.getHeight(), scroll.getHeight()) <= state.nearBottomPx) {
            state.smoothScrollingToBottom = false;
            state.pendingAction = State.PendingAction.NONE;
        }
    }

    private void flushScrollToBottomIfReady() {
        syncJumpButton();
        if (!state.rebuilding && !content.isLayoutRequested() && !scroll.isLayoutRequested()
                && content.getHeight() > 0 && scroll.getHeight() > 0) {
            int max = State.maxScroll(content.getHeight(), scroll.getHeight());
            state.pendingAction = State.PendingAction.NONE;
            if (scroll.getScrollY() != max) {
                applyScrollTo(max, false);
            }
            syncJumpButton();
        } else {
            schedulePostLayoutCheck();
        }
    }

    private void handleLayoutChange() {
        int ch = content.getHeight();
        int vh = scroll.getHeight();
        if (ch <= 0 || vh <= 0) return;
        if (state.pendingAction == State.PendingAction.PRESERVE_OLDER_ANCHOR && content.isLayoutRequested()) {
            return;
        }
        int target = state.onLayoutChanged(ch, vh, scroll.getScrollY());
        if (target >= 0) {
            applyScrollTo(target, false);
        }
        syncJumpButton();
    }

    private void schedulePostLayoutCheck() {
        postLayoutRetries = 0;
        scroll.removeCallbacks(postLayoutCheck);
        scroll.postOnAnimation(postLayoutCheck);
    }

    private void runPostLayoutCheck() {
        if (!scroll.isAttachedToWindow()) {
            postLayoutRetries = 0;
            return;
        }
        if (content.isLayoutRequested() || scroll.isLayoutRequested()) {
            if (postLayoutRetries < MAX_POST_LAYOUT_RETRIES) {
                postLayoutRetries++;
                scroll.postOnAnimation(postLayoutCheck);
            } else {
                postLayoutRetries = 0;
            }
            return;
        }
        postLayoutRetries = 0;
        if (state.pendingAction != State.PendingAction.NONE) {
            handleLayoutChange();
        } else {
            syncJumpButton();
        }
    }

    private void applyScrollTo(int targetY, boolean smooth) {
        clearContentFocus();
        state.programmaticScroll = true;
        if (smooth) {
            scroll.smoothScrollTo(0, targetY);
        } else {
            // Abort any active OverScroller fling/smoothScroll before instant positioning (T-0548/T-0575).
            // AOSP ScrollView.smoothScrollBy(0, 0) calls mScroller.startScroll(x, oldY, 0, 0) when
            // >250ms have elapsed since mLastScroll, which would otherwise snap scrollTo(0, targetY)
            // back to oldY on the next computeScroll() frame. Calling it twice guarantees the second
            // call enters the <=250ms branch and runs mScroller.abortAnimation().
            scroll.smoothScrollBy(0, 0);
            scroll.smoothScrollBy(0, 0);
            scroll.scrollTo(0, targetY);
        }
        state.programmaticScroll = false;
    }

    private void clearContentFocus() {
        if (!content.hasFocus()) return;
        View focused = content.findFocus();
        if (focused != null) focused.clearFocus();
    }

    private void syncJumpButton() {
        int vis = jumpButtonSuppressed ? View.GONE : (state.isJumpButtonVisible() ? View.VISIBLE : View.GONE);
        if (jumpButton.getVisibility() != vis) {
            jumpButton.setVisibility(vis);
        }
    }

    private boolean jumpButtonSuppressed;

    void setJumpButtonSuppressed(boolean suppressed) {
        jumpButtonSuppressed = suppressed;
        syncJumpButton();
    }
}
