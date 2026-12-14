/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;
import static com.masteryip.arkstudio.SessionIcons.Shape.TERMINAL;

import android.animation.Animator;
import android.annotation.SuppressLint;
import android.content.res.ColorStateList;
import android.graphics.Typeface;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.AssistantStreamModel;
import com.masteryip.arkstudio.model.AssistantWindowPolicy;
import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Set;

/**
 * Session-style standalone timeline live streaming UI controller for {@link AssistantActivity}
 * (T-0443 / T-0537, aligned with web T-0442 and {@link RunActivity}):
 * <ul>
 *   <li>Mounts reasoning row, tool-call row, answer card, and bottom live status pill as peer
 *       timeline blocks directly inside the thread container (eliminating nested card clutter).</li>
 *   <li>Strict versioned dirty-checking on every 48ms stream tick so unchanged backgrounds, icons,
 *       previews, and labels never allocate drawables or trigger full-tree relayouts.</li>
 *   <li>Reasoning stays collapsed by default with a live 1-line summary preview; manual expansion
 *       uses a bounded-height scrollable pane so thinking completion never causes viewport jumps.</li>
 *   <li>Deterministic {@link Handler} and {@link Animator} cleanup on detach/pause/destroy.</li>
 * </ul>
 */
final class AssistantLiveUi {
    private static final long LIVE_MARKDOWN_MIN_INTERVAL_MS = 120L;
    private static final int LIVE_REASONING_MAX_HEIGHT_DP = 196;

    interface Host extends AssistantActivityRows.UnitOpener {
        void onUserToggleSection();
    }

    private enum BarTone { NONE, THINKING, ACTIVE, STOPPING }

    private final BaseActivity activity;
    private final Host host;
    private final AssistantStreamModel.Labels labels;
    private final Handler handler = new Handler(Looper.getMainLooper());

    private final List<Animator> barAnimators = new ArrayList<>();
    private final List<Animator> reasoningAnimators = new ArrayList<>();
    private final List<Animator> toolAnimators = new ArrayList<>();

    private AssistantStreamModel.LiveState boundLive;
    private String boundProjectId = "";

    private LinearLayout reasoningBox;
    private TextView reasoningLabel;
    private FrameLayout reasoningPulseSlot;
    private TextView reasoningPreview;
    private TextView reasoningChev;
    private View reasoningDivider;
    private ScrollView reasoningBodyScroll;
    private TextView reasoningBodyText;
    private boolean reasoningPulseActive;
    private int lastReasoningVersion = -1;
    private int lastReasoningLen = -1;
    private Boolean lastThinkingLive;
    private Boolean lastReasoningExpanded;

    private LinearLayout toolBox;
    private FrameLayout toolIconSlot;
    private TextView toolLabel;
    private TextView toolPreview;
    private LinearLayout toolStepPill;
    private TextView toolStepBadgeText;
    private TextView toolFailBadge;
    private TextView toolChev;
    private FrameLayout toolScanBarSlot;
    private LinearLayout toolStepsList;
    private boolean toolRunningUi;
    private Boolean lastToolRunningBg;
    private Boolean lastToolHasFailIcon;
    private int lastToolsVersion = -1;
    private Boolean lastToolsExpanded;
    private String lastToolsSignature = "";

    private LinearLayout liveAnswerCard;
    private LinearLayout liveAnswerBox;
    private int lastAnswerVersion = -1;
    private String renderedLiveAnswer = "";
    private long lastLiveMarkdownAtMs;
    private boolean liveMarkdownPending;

    private LinearLayout liveBar;
    private FrameLayout liveBarPulseSlot;
    private TextView liveBarPhase;
    private TextView liveBarElapsed;
    private BarTone currentBarTone = BarTone.NONE;
    private int lastStatusVersion = -1;
    private String lastPhaseText = "";
    private String lastElapsedText = "";
    private long lastElapsedSec = -1L;
    private boolean timerRunning;

    private boolean showThoughts;
    private boolean showTools;

    private final Runnable flushLiveMarkdown = () -> {
        liveMarkdownPending = false;
        renderLiveAnswerNow();
    };

    private final Runnable elapsedTicker = new Runnable() {
        @Override
        public void run() {
            if (!timerRunning || liveBarElapsed == null || boundLive == null
                    || activity.isFinishing() || activity.isDestroyed()) {
                timerRunning = false;
                return;
            }
            updateElapsedIfNeeded(boundLive);
            handler.postDelayed(this, 1000L);
        }
    };

    AssistantLiveUi(BaseActivity activity, Host host) {
        this.activity = activity;
        this.host = host;
        this.labels = AssistantActivityRows.androidLabels(activity);
    }

    void resetUserTogglesForNewTurn() {
        showThoughts = false;
        showTools = false;
    }

    boolean isMounted() {
        return liveBar != null;
    }

    /** Stops every active animator and removes all pending handler callbacks. */
    void stopAnimationsAndTimer() {
        stopElapsedTimer();
        cancelLiveMarkdownFlush();
        cancelList(barAnimators);
        cancelList(reasoningAnimators);
        cancelList(toolAnimators);
        if (reasoningPulseSlot != null) {
            reasoningPulseSlot.removeAllViews();
            reasoningPulseSlot.setVisibility(View.GONE);
        }
        reasoningPulseActive = false;
        toolRunningUi = false;
        lastThinkingLive = null;
        lastToolRunningBg = null;
        lastToolHasFailIcon = null;
        lastToolsVersion = -1;
        lastToolsExpanded = null;
        currentBarTone = BarTone.NONE;
        lastStatusVersion = -1;
        lastElapsedSec = -1L;
    }

    /** Tears down mounted timeline view references and stops all timers/animations. */
    void detachMount() {
        stopAnimationsAndTimer();
        boundLive = null;

        reasoningBox = null;
        reasoningLabel = null;
        reasoningPulseSlot = null;
        reasoningPreview = null;
        reasoningChev = null;
        reasoningDivider = null;
        reasoningBodyScroll = null;
        reasoningBodyText = null;
        lastReasoningVersion = -1;
        lastReasoningLen = -1;
        lastReasoningExpanded = null;

        toolBox = null;
        toolIconSlot = null;
        toolLabel = null;
        toolPreview = null;
        toolStepPill = null;
        toolStepBadgeText = null;
        toolFailBadge = null;
        toolChev = null;
        toolScanBarSlot = null;
        toolStepsList = null;
        lastToolsSignature = "";

        liveAnswerCard = null;
        liveAnswerBox = null;
        lastAnswerVersion = -1;
        renderedLiveAnswer = "";

        liveBar = null;
        liveBarPulseSlot = null;
        liveBarPhase = null;
        liveBarElapsed = null;
        lastPhaseText = "";
        lastElapsedText = "";
    }

    /**
     * Mounts the Session-style standalone live timeline directly inside {@code timeline}:
     * reasoning row, tool-call row, answer card (hidden until answer text arrives), optional
     * steer error banner, and bottom live status pill.
     */
    void mountLiveTimeline(LinearLayout timeline, LinearLayout answerCard, View steerErrorBanner) {
        detachMount();

        mountReasoningSection(timeline);
        mountToolsSection(timeline);

        liveAnswerCard = answerCard;
        liveAnswerBox = Ui.column(activity);
        liveAnswerCard.addView(liveAnswerBox, Ui.lp(Ui.MATCH, Ui.WRAP));
        liveAnswerCard.setVisibility(View.GONE);
        timeline.addView(liveAnswerCard, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 3, 0, 4));

        if (steerErrorBanner != null) {
            timeline.addView(steerErrorBanner, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        }

        mountBottomStatusBar(timeline);
        liveBar.addOnAttachStateChangeListener(new View.OnAttachStateChangeListener() {
            @Override
            public void onViewAttachedToWindow(View v) {}

            @Override
            public void onViewDetachedFromWindow(View v) {
                if (liveBar == v) {
                    stopAnimationsAndTimer();
                }
            }
        });
    }

    @SuppressLint("ClickableViewAccessibility")
    private void mountReasoningSection(LinearLayout timeline) {
        reasoningBox = Ui.column(activity);
        reasoningBox.setBackground(Ui.rounded(
                Ui.color(activity, R.color.ark_secondary_bg), Ui.border(activity), activity, 10));
        reasoningBox.setPadding(dp(10), dp(4), dp(10), dp(4));
        reasoningBox.setVisibility(View.GONE);

        LinearLayout rHead = Ui.row(activity);
        rHead.setGravity(Gravity.CENTER_VERTICAL);
        rHead.setMinimumHeight(dp(30));
        ImageView rGlyph = new ImageView(activity);
        rGlyph.setImageDrawable(new SessionIcons(activity, SPARKLES, Ui.accent(activity), 14));
        rHead.addView(rGlyph, Ui.margins(activity, dp(16), dp(16), 0, 0, 6, 0));

        reasoningLabel = Ui.mediumLabel(activity, labels.reasoning(), 12f, Ui.muted(activity));
        rHead.addView(reasoningLabel, Ui.lp(Ui.WRAP, Ui.WRAP));

        reasoningPulseSlot = new FrameLayout(activity);
        reasoningPulseSlot.setVisibility(View.GONE);
        rHead.addView(reasoningPulseSlot, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 5, 0, 2, 0));

        reasoningPreview = Ui.oneLine(Ui.label(activity, "", 11.5f, Ui.faint(activity), false));
        rHead.addView(reasoningPreview, Ui.margins(activity, 0, Ui.WRAP, 6, 0, 6, 0));
        ((LinearLayout.LayoutParams) reasoningPreview.getLayoutParams()).weight = 1f;

        reasoningChev = Ui.small(activity, "▸");
        rHead.addView(reasoningChev, Ui.lp(Ui.WRAP, Ui.WRAP));
        Ui.clickable(rHead, v -> {
            host.onUserToggleSection();
            showThoughts = !showThoughts;
            if (boundLive != null) updateReasoning(boundLive);
        });
        reasoningBox.addView(rHead, Ui.lp(Ui.MATCH, Ui.WRAP));

        reasoningDivider = Ui.divider(activity);
        reasoningDivider.setVisibility(View.GONE);
        reasoningBox.addView(reasoningDivider,
                Ui.margins(activity, Ui.MATCH, Math.max(1, dp(1) / 2), 0, 3, 0, 5));

        final int maxHeightPx = dp(LIVE_REASONING_MAX_HEIGHT_DP);
        reasoningBodyScroll = new ScrollView(activity) {
            @Override
            protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
                int capped = MeasureSpec.makeMeasureSpec(maxHeightPx, MeasureSpec.AT_MOST);
                super.onMeasure(widthMeasureSpec, capped);
            }
        };
        reasoningBodyScroll.setVisibility(View.GONE);
        reasoningBodyScroll.setVerticalScrollBarEnabled(true);
        reasoningBodyScroll.setOnTouchListener((v, ev) -> {
            int action = ev.getActionMasked();
            if (action == MotionEvent.ACTION_DOWN || action == MotionEvent.ACTION_MOVE) {
                if (v.canScrollVertically(-1) || v.canScrollVertically(1)) {
                    v.getParent().requestDisallowInterceptTouchEvent(true);
                }
            } else if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
                v.getParent().requestDisallowInterceptTouchEvent(false);
            }
            return false;
        });

        LinearLayout bodyRow = Ui.row(activity);
        View rRail = new View(activity);
        rRail.setBackground(Ui.rounded(Ui.border(activity), 0, activity, 2));
        bodyRow.addView(rRail, Ui.lp(dp(2), Ui.MATCH));
        reasoningBodyText = Ui.body(activity, "");
        reasoningBodyText.setTextSize(12.5f);
        reasoningBodyText.setTextColor(Ui.muted(activity));
        bodyRow.addView(reasoningBodyText, Ui.margins(activity, 0, Ui.WRAP, 8, 0, 0, 4));
        ((LinearLayout.LayoutParams) reasoningBodyText.getLayoutParams()).weight = 1f;
        reasoningBodyScroll.addView(bodyRow, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        reasoningBox.addView(reasoningBodyScroll, Ui.lp(Ui.MATCH, Ui.WRAP));

        timeline.addView(reasoningBox, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
    }

    private void mountToolsSection(LinearLayout timeline) {
        toolBox = Ui.column(activity);
        toolBox.setBackground(Ui.rounded(
                Ui.color(activity, R.color.ark_secondary_bg), Ui.border(activity), activity, 10));
        toolBox.setPadding(dp(10), dp(5), dp(10), dp(5));
        toolBox.setVisibility(View.GONE);

        LinearLayout tHead = Ui.row(activity);
        tHead.setGravity(Gravity.CENTER_VERTICAL);
        tHead.setMinimumHeight(dp(34));

        toolIconSlot = new FrameLayout(activity);
        tHead.addView(toolIconSlot, Ui.margins(activity, dp(22), dp(22), 0, 0, 8, 0));

        LinearLayout tTitles = Ui.column(activity);
        toolLabel = Ui.oneLine(Ui.mediumLabel(activity, "", 12.5f, Ui.text(activity)));
        tTitles.addView(toolLabel, Ui.lp(Ui.MATCH, Ui.WRAP));
        toolPreview = Ui.oneLine(Ui.label(activity, "", 11f, Ui.muted(activity), false));
        toolPreview.setTypeface(Typeface.MONOSPACE);
        toolPreview.setVisibility(View.GONE);
        tTitles.addView(toolPreview, Ui.lp(Ui.MATCH, Ui.WRAP));
        tHead.addView(tTitles, Ui.lp(0, Ui.WRAP, 1f));

        toolStepPill = Ui.row(activity);
        toolStepPill.setGravity(Gravity.CENTER_VERTICAL);
        toolStepPill.setBackground(Ui.rounded(Ui.accentSoft(activity), 0, activity, 999));
        toolStepPill.setPadding(dp(7), dp(2), dp(7), dp(2));
        toolStepPill.setVisibility(View.GONE);
        toolStepBadgeText = Ui.mediumLabel(activity, "", 10.5f, Ui.accent(activity));
        toolStepPill.addView(toolStepBadgeText, Ui.lp(Ui.WRAP, Ui.WRAP));
        tHead.addView(toolStepPill, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));

        toolFailBadge = Ui.chip(activity, "", Ui.danger(activity), Ui.dangerSoft(activity));
        toolFailBadge.setTextSize(10.5f);
        toolFailBadge.setVisibility(View.GONE);
        tHead.addView(toolFailBadge, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));

        toolChev = Ui.small(activity, "▸");
        tHead.addView(toolChev, Ui.lp(Ui.WRAP, Ui.WRAP));
        Ui.clickable(tHead, v -> {
            host.onUserToggleSection();
            showTools = !showTools;
            if (boundLive != null) updateTools(boundLive, boundProjectId, true);
        });
        toolBox.addView(tHead, Ui.lp(Ui.MATCH, Ui.WRAP));

        toolScanBarSlot = new FrameLayout(activity);
        toolScanBarSlot.setVisibility(View.GONE);
        toolBox.addView(toolScanBarSlot, Ui.margins(activity, Ui.MATCH, dp(2), 0, 3, 0, 2));

        toolStepsList = Ui.column(activity);
        toolStepsList.setVisibility(View.GONE);
        toolBox.addView(toolStepsList, Ui.lp(Ui.MATCH, Ui.WRAP));

        timeline.addView(toolBox, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 3, 0, 3));
    }

    private void mountBottomStatusBar(LinearLayout timeline) {
        liveBar = Ui.row(activity);
        liveBar.setGravity(Gravity.CENTER_VERTICAL);
        liveBar.setPadding(dp(12), dp(8), dp(12), dp(8));

        liveBarPulseSlot = new FrameLayout(activity);
        liveBar.addView(liveBarPulseSlot, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 0, 0, 9, 0));

        liveBarPhase = Ui.oneLine(Ui.mediumLabel(activity, "", 12.5f, Ui.accent(activity)));
        liveBar.addView(liveBarPhase, Ui.lp(0, Ui.WRAP, 1f));

        liveBarElapsed = Ui.label(activity, "", 11.5f, Ui.muted(activity), false);
        liveBarElapsed.setTypeface(Typeface.MONOSPACE);
        liveBar.addView(liveBarElapsed, Ui.margins(activity, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        timeline.addView(liveBar, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 5, 0, 6));
    }

    /** Synchronizes all mounted live sections with the current {@link AssistantStreamModel.LiveState}. */
    void updateLive(AssistantStreamModel.LiveState live, String currentProjectId) {
        if (live == null || liveBar == null) return;
        boundLive = live;
        boundProjectId = currentProjectId == null ? "" : currentProjectId;

        updateReasoning(live);
        updateTools(live, boundProjectId, false);
        scheduleLiveAnswerRender();
        updateBottomStatusBar(live, boundProjectId);
    }

    void addCompletedReasoningSection(LinearLayout parent, String reasoningText,
            String sectionKey, Set<String> expandedSections) {
        AssistantActivityRows.addCompletedReasoningSection(
                activity, labels, parent, reasoningText, sectionKey, expandedSections, host::onUserToggleSection);
    }

    void addCompletedToolsSection(LinearLayout parent, JSONArray tools, String currentProjectId,
            String sectionKey, Set<String> expandedSections) {
        AssistantActivityRows.addCompletedToolsSection(
                activity, labels, parent, tools, currentProjectId, sectionKey, expandedSections, host, host::onUserToggleSection);
    }

    private void updateReasoning(AssistantStreamModel.LiveState live) {
        if (reasoningBox == null) return;
        int len = live.reasoning.length();
        if (len == 0) {
            if (reasoningBox.getVisibility() != View.GONE) {
                reasoningBox.setVisibility(View.GONE);
            }
            if (reasoningPulseActive) {
                cancelList(reasoningAnimators);
                reasoningPulseSlot.removeAllViews();
                reasoningPulseSlot.setVisibility(View.GONE);
                reasoningPulseActive = false;
            }
            lastThinkingLive = null;
            lastReasoningVersion = -1;
            lastReasoningLen = -1;
            return;
        }
        if (reasoningBox.getVisibility() != View.VISIBLE) {
            reasoningBox.setVisibility(View.VISIBLE);
        }

        boolean thinkingLive = live.isThinkingLive();
        if (lastThinkingLive == null || thinkingLive != lastThinkingLive) {
            lastThinkingLive = thinkingLive;
            int border = thinkingLive
                    ? ColorUtils.setAlphaComponent(Ui.accent(activity), Ui.isDark(activity) ? 110 : 80)
                    : Ui.border(activity);
            reasoningBox.setBackground(Ui.rounded(
                    Ui.color(activity, R.color.ark_secondary_bg), border, activity, 10));
            reasoningLabel.setText(thinkingLive ? labels.thinking() : labels.reasoning());
            reasoningLabel.setTextColor(thinkingLive ? Ui.accent(activity) : Ui.muted(activity));

            if (thinkingLive && !reasoningPulseActive) {
                reasoningPulseSlot.removeAllViews();
                reasoningPulseSlot.addView(
                        AssistantActivityRows.buildPulseDots(activity, Ui.accent(activity), 4, reasoningAnimators));
                reasoningPulseSlot.setVisibility(View.VISIBLE);
                reasoningPulseActive = true;
            } else if (!thinkingLive && (reasoningPulseActive
                    || (reasoningPulseSlot != null && reasoningPulseSlot.getVisibility() == View.VISIBLE))) {
                cancelList(reasoningAnimators);
                reasoningPulseSlot.removeAllViews();
                reasoningPulseSlot.setVisibility(View.GONE);
                reasoningPulseActive = false;
            }
        }

        int rVer = live.reasoningVersion();
        if (rVer != lastReasoningVersion) {
            lastReasoningVersion = rVer;
            String preview = live.reasoningPreview();
            reasoningPreview.setText(preview);
            int nextVis = preview.isEmpty() ? View.GONE : View.VISIBLE;
            if (reasoningPreview.getVisibility() != nextVis) {
                reasoningPreview.setVisibility(nextVis);
            }
        }

        if (lastReasoningExpanded == null || showThoughts != lastReasoningExpanded) {
            lastReasoningExpanded = showThoughts;
            reasoningChev.setText(showThoughts ? "▾" : "▸");
            int bodyVis = showThoughts ? View.VISIBLE : View.GONE;
            reasoningDivider.setVisibility(bodyVis);
            reasoningBodyScroll.setVisibility(bodyVis);
        }

        if (showThoughts && lastReasoningLen != len) {
            int gap = reasoningBodyScroll.getChildCount() > 0
                    ? reasoningBodyScroll.getChildAt(0).getHeight() - reasoningBodyScroll.getHeight() - reasoningBodyScroll.getScrollY()
                    : 0;
            boolean nearBottom = !reasoningBodyScroll.canScrollVertically(1) || gap <= dp(24);
            reasoningBodyText.setText(live.reasoning.toString());
            lastReasoningLen = len;
            if (nearBottom) {
                reasoningBodyScroll.post(() -> {
                    if (reasoningBodyScroll != null && showThoughts && reasoningBodyScroll.getChildCount() > 0) {
                        int childH = reasoningBodyScroll.getChildAt(0).getHeight();
                        reasoningBodyScroll.scrollTo(0, Math.max(0, childH - reasoningBodyScroll.getHeight()));
                    }
                });
            }
        }
    }

    private void updateTools(AssistantStreamModel.LiveState live, String currentProjectId, boolean force) {
        if (toolBox == null) return;
        int tVer = live.toolsVersion();
        if (!force && tVer == lastToolsVersion && lastToolsExpanded != null && lastToolsExpanded == showTools) {
            return;
        }
        lastToolsVersion = tVer;
        lastToolsExpanded = showTools;

        List<JSONObject> list = live.stepList();
        AssistantStreamModel.ToolHeader header =
                AssistantStreamModel.buildToolHeader(list, true, currentProjectId, labels);
        if (header.empty) {
            if (toolBox.getVisibility() != View.GONE) {
                toolBox.setVisibility(View.GONE);
            }
            if (toolRunningUi) {
                cancelList(toolAnimators);
                toolScanBarSlot.removeAllViews();
                toolScanBarSlot.setVisibility(View.GONE);
                toolRunningUi = false;
            }
            lastToolRunningBg = null;
            lastToolHasFailIcon = null;
            lastToolsSignature = "";
            return;
        }
        if (toolBox.getVisibility() != View.VISIBLE) {
            toolBox.setVisibility(View.VISIBLE);
        }

        boolean running = header.running;
        boolean hasFail = !running && header.failedCount > 0;
        if (lastToolRunningBg == null || running != lastToolRunningBg) {
            lastToolRunningBg = running;
            if (running) {
                int runStroke = ColorUtils.setAlphaComponent(
                        Ui.accent(activity), Ui.isDark(activity) ? 120 : 92);
                toolBox.setBackground(Ui.rounded(Ui.cardColor(activity), runStroke, activity, 10));
            } else {
                toolBox.setBackground(Ui.rounded(
                        Ui.color(activity, R.color.ark_secondary_bg), Ui.border(activity), activity, 10));
            }
        }

        boolean needIconRebuild = running != toolRunningUi
                || (!running && (lastToolHasFailIcon == null || hasFail != lastToolHasFailIcon))
                || toolIconSlot.getChildCount() == 0;
        if (needIconRebuild) {
            cancelList(toolAnimators);
            toolIconSlot.removeAllViews();
            toolScanBarSlot.removeAllViews();
            if (running) {
                toolIconSlot.setBackground(Ui.rounded(Ui.accentSoft(activity), 0, activity, 6));
                ProgressBar spinner = new ProgressBar(activity);
                spinner.setIndeterminate(true);
                spinner.setIndeterminateTintList(ColorStateList.valueOf(Ui.accent(activity)));
                toolIconSlot.addView(spinner, new FrameLayout.LayoutParams(dp(14), dp(14), Gravity.CENTER));

                toolRunningUi = true;
                lastToolHasFailIcon = null;
                toolScanBarSlot.addView(
                        AssistantActivityRows.buildRunningScanBar(
                                activity, Ui.accent(activity), () -> toolRunningUi, toolAnimators),
                        new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                toolScanBarSlot.setVisibility(View.VISIBLE);
            } else {
                int fg = hasFail ? Ui.danger(activity) : Ui.muted(activity);
                int bg = hasFail ? Ui.dangerSoft(activity) : Ui.cardColor(activity);
                toolIconSlot.setBackground(Ui.rounded(bg, 0, activity, 6));
                ImageView badge = new ImageView(activity);
                badge.setImageDrawable(new SessionIcons(activity, TERMINAL, fg, 13));
                badge.setScaleType(ImageView.ScaleType.CENTER);
                toolIconSlot.addView(badge, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                toolScanBarSlot.setVisibility(View.GONE);
                toolRunningUi = false;
                lastToolHasFailIcon = hasFail;
            }
        }

        int titleColor = running ? Ui.accent(activity) : (hasFail ? Ui.danger(activity) : Ui.text(activity));
        toolLabel.setText(header.label);
        toolLabel.setTextColor(titleColor);

        toolPreview.setText(header.preview);
        toolPreview.setVisibility(header.preview.isEmpty() ? View.GONE : View.VISIBLE);

        if (!header.stepBadge.isEmpty()) {
            toolStepBadgeText.setText(header.stepBadge);
            toolStepPill.setVisibility(View.VISIBLE);
        } else {
            toolStepPill.setVisibility(View.GONE);
        }

        if (!header.failBadge.isEmpty()) {
            toolFailBadge.setText(header.failBadge);
            toolFailBadge.setVisibility(View.VISIBLE);
        } else {
            toolFailBadge.setVisibility(View.GONE);
        }

        toolChev.setText(showTools ? "▾" : "▸");
        toolStepsList.setVisibility(showTools ? View.VISIBLE : View.GONE);

        String sig = showTools ? signatureOf(list, currentProjectId) : "0";
        if (force || !sig.equals(lastToolsSignature)) {
            lastToolsSignature = sig;
            toolStepsList.removeAllViews();
            if (showTools) {
                for (JSONObject step : list) {
                    toolStepsList.addView(Ui.divider(activity),
                            Ui.margins(activity, Ui.MATCH, Math.max(1, dp(1) / 2), 0, 4, 0, 4));
                    AssistantActivityRows.appendToolStepRow(
                            activity, labels, toolStepsList, step, currentProjectId, host);
                }
            }
        }
    }

    private void updateBottomStatusBar(AssistantStreamModel.LiveState live, String currentProjectId) {
        if (liveBar == null) return;
        BarTone tone = live.isStopping()
                ? BarTone.STOPPING
                : (live.hasRunningTool() || live.phase() == AssistantStreamModel.Phase.WRITING)
                        ? BarTone.ACTIVE
                        : BarTone.THINKING;

        if (tone != currentBarTone) {
            currentBarTone = tone;
            int fg = tone == BarTone.STOPPING
                    ? Ui.muted(activity)
                    : (tone == BarTone.THINKING ? Ui.ok(activity) : Ui.accent(activity));
            int bg = ColorUtils.setAlphaComponent(fg, Ui.isDark(activity) ? 32 : 18);
            int stroke = ColorUtils.setAlphaComponent(fg, Ui.isDark(activity) ? 88 : 64);
            liveBar.setBackground(Ui.rounded(bg, stroke, activity, 12));
            liveBarPhase.setTextColor(fg);

            cancelList(barAnimators);
            liveBarPulseSlot.removeAllViews();
            liveBarPulseSlot.addView(AssistantActivityRows.buildPulseDots(activity, fg, 5, barAnimators));
        }

        int sVer = live.statusVersion();
        if (sVer != lastStatusVersion) {
            lastStatusVersion = sVer;
            String nextPhase = live.livePhaseText(currentProjectId, labels);
            if (!nextPhase.equals(lastPhaseText)) {
                lastPhaseText = nextPhase;
                liveBarPhase.setText(nextPhase);
            }
        }
        updateElapsedIfNeeded(live);
        ensureElapsedTimer();
    }

    private void updateElapsedIfNeeded(AssistantStreamModel.LiveState live) {
        if (liveBarElapsed == null || live == null) return;
        long started = live.startedAtMs();
        long now = System.currentTimeMillis();
        long elapsedSec = started > 0L ? Math.max(0L, (now - started) / 1000L) : -2L;
        if (elapsedSec == lastElapsedSec) return;
        lastElapsedSec = elapsedSec;
        String safe = live.formattedElapsed(now);
        if (safe == null) safe = "";
        if (!safe.equals(lastElapsedText)) {
            lastElapsedText = safe;
            liveBarElapsed.setText(safe);
        }
    }

    private void ensureElapsedTimer() {
        if (timerRunning || liveBarElapsed == null || boundLive == null) return;
        timerRunning = true;
        handler.removeCallbacks(elapsedTicker);
        handler.postDelayed(elapsedTicker, 1000L);
    }

    private void stopElapsedTimer() {
        timerRunning = false;
        handler.removeCallbacks(elapsedTicker);
    }

    private void cancelLiveMarkdownFlush() {
        handler.removeCallbacks(flushLiveMarkdown);
        liveMarkdownPending = false;
    }

    private void scheduleLiveAnswerRender() {
        if (liveAnswerBox == null || boundLive == null) return;
        int aVer = boundLive.answerVersion();
        if (aVer == lastAnswerVersion) return;
        if (boundLive.answer.length() == 0) {
            lastAnswerVersion = aVer;
            if (!renderedLiveAnswer.isEmpty()) {
                renderedLiveAnswer = "";
                liveAnswerBox.removeAllViews();
            }
            if (liveAnswerCard != null && liveAnswerCard.getVisibility() != View.GONE) {
                liveAnswerCard.setVisibility(View.GONE);
            }
            return;
        }
        long now = SystemClock.uptimeMillis();
        long elapsed = now - lastLiveMarkdownAtMs;
        if (renderedLiveAnswer.isEmpty() || elapsed >= LIVE_MARKDOWN_MIN_INTERVAL_MS) {
            cancelLiveMarkdownFlush();
            renderLiveAnswerNow();
        } else if (!liveMarkdownPending) {
            liveMarkdownPending = true;
            handler.postDelayed(flushLiveMarkdown, Math.max(16L, LIVE_MARKDOWN_MIN_INTERVAL_MS - elapsed));
        }
    }

    private void renderLiveAnswerNow() {
        if (liveAnswerBox == null || boundLive == null
                || activity.isFinishing() || activity.isDestroyed()) {
            return;
        }
        int aVer = boundLive.answerVersion();
        if (aVer == lastAnswerVersion) return;
        lastAnswerVersion = aVer;
        String raw = boundLive.answer.toString();
        if (raw.equals(renderedLiveAnswer)) return;
        renderedLiveAnswer = raw;
        lastLiveMarkdownAtMs = SystemClock.uptimeMillis();
        liveAnswerBox.removeAllViews();
        if (raw.isEmpty()) {
            if (liveAnswerCard != null && liveAnswerCard.getVisibility() != View.GONE) {
                liveAnswerCard.setVisibility(View.GONE);
            }
            return;
        }
        if (liveAnswerCard != null && liveAnswerCard.getVisibility() != View.VISIBLE) {
            liveAnswerCard.setVisibility(View.VISIBLE);
        }
        String safeLive = AssistantWindowPolicy.sanitizeForDisplay(raw, true).text;
        String prepared = Markdown.prepareStreamingMarkdown(SimpleSearchActivity.normalizeAiMarkdown(safeLive));
        liveAnswerBox.addView(
                MarkdownView.renderNative(activity, prepared, Links.opener(activity)),
                Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private static void cancelList(List<Animator> list) {
        for (Animator anim : list) {
            if (anim != null) anim.cancel();
        }
        list.clear();
    }

    private static String signatureOf(List<JSONObject> list, String currentProjectId) {
        StringBuilder sb = new StringBuilder();
        sb.append("1|");
        for (JSONObject s : list) {
            if (s == null) continue;
            sb.append(s.optString("id"))
                    .append(':')
                    .append(s.optString("name"))
                    .append(':')
                    .append(s.optString("state"))
                    .append(':')
                    .append(s.optBoolean("ok", true))
                    .append(':')
                    .append(AssistantStreamModel.describeToolTarget(s, currentProjectId))
                    .append(':')
                    .append(s.optJSONObject("result") == null ? "" : s.optJSONObject("result").optString("uid"))
                    .append(';');
        }
        return sb.toString();
    }

    private int dp(int value) {
        return Ui.dp(activity, value);
    }
}
