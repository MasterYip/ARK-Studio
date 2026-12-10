/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;

import android.animation.Animator;
import android.animation.AnimatorSet;
import android.animation.ObjectAnimator;
import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.drawable.GradientDrawable;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.model.search.AiSearchHelper;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;

/**
 * T-0497 fast-streaming AI Search summary card renderer for {@link SimpleSearchActivity}
 * (parity with web {@code simple-home.js}): localized phase badge, live elapsed timer,
 * Stop/Retry header controls, immediate markdown answer body, and default-collapsed
 * compact tool-call summary bar below the answer.
 */
public final class SimpleSearchAiCard {
    private SimpleSearchAiCard() {}

    static final class State {
        final String query;
        final boolean allowClamp;
        final boolean streaming;
        final boolean stopped;
        final boolean answerExpanded;
        final boolean toolsExpanded;
        final String phaseLabel;
        final String elapsedText;
        final String answerMarkdown;
        final String errorMessage;
        final LinkedHashMap<String, JSONObject> tools;
        final boolean isChinese;
        final boolean readOnly;

        State(String query, boolean allowClamp, boolean streaming, boolean stopped,
              boolean answerExpanded, boolean toolsExpanded, String phaseLabel,
              String elapsedText, String answerMarkdown, String errorMessage,
              LinkedHashMap<String, JSONObject> tools, boolean isChinese) {
            this(query, allowClamp, streaming, stopped, answerExpanded, toolsExpanded,
                    phaseLabel, elapsedText, answerMarkdown, errorMessage, tools, isChinese, false);
        }

        State(String query, boolean allowClamp, boolean streaming, boolean stopped,
              boolean answerExpanded, boolean toolsExpanded, String phaseLabel,
              String elapsedText, String answerMarkdown, String errorMessage,
              LinkedHashMap<String, JSONObject> tools, boolean isChinese, boolean readOnly) {
            this.query = query == null ? "" : query;
            this.allowClamp = allowClamp;
            this.streaming = streaming;
            this.stopped = stopped;
            this.answerExpanded = answerExpanded;
            this.toolsExpanded = toolsExpanded;
            this.phaseLabel = phaseLabel == null ? "" : phaseLabel;
            this.elapsedText = elapsedText == null ? "" : elapsedText;
            this.answerMarkdown = answerMarkdown == null ? "" : answerMarkdown;
            this.errorMessage = errorMessage == null ? "" : errorMessage;
            this.tools = tools;
            this.isChinese = isChinese;
            this.readOnly = readOnly;
        }
    }

    interface Callbacks {
        void onStop();
        void onRetry();
        void onToggleAnswerExpand();
        void onToggleToolsExpand();
        void onFollowUp();
        void onOpenLink(String href);
        void onElapsedViewCreated(TextView elapsedTv);
    }

    static String localizePhase(Context c, String rawPhase) {
        String key = AiSearchHelper.normalizePhaseKey(rawPhase);
        switch (key) {
            case AiSearchHelper.PHASE_SEARCHING:
                return c.getString(R.string.simple_search_ai_phase_searching);
            case AiSearchHelper.PHASE_ANSWERING:
                return c.getString(R.string.simple_search_ai_phase_answering);
            case AiSearchHelper.PHASE_WORKING:
                return c.getString(R.string.simple_search_ai_phase_working);
            case AiSearchHelper.PHASE_THINKING:
                return c.getString(R.string.simple_search_ai_phase_thinking);
            default: {
                String trimmed = rawPhase == null ? "" : rawPhase.trim();
                return trimmed.isEmpty() ? c.getString(R.string.simple_search_ai_thinking) : trimmed;
            }
        }
    }

    /**
     * Persistent in-place view holder that keeps the AI card header, pulse dot animators,
     * elapsed timer, and body slots mounted across streaming ticks without full-tree rebuilds.
     */
    static final class Holder {
        final LinearLayout root;
        private final TextView elapsedTv;
        private final TextView actionBtn;
        private final TextView qBubble;
        private final LinearLayout statusRow;
        private final LinearLayout pulseDotsHost;
        private final TextView phaseTv;
        private final LinearLayout answerContainer;
        private final LinearLayout expandRow;
        private final TextView expandPill;
        private final TextView statusBanner;
        private final LinearLayout toolsContainer;
        private final LinearLayout foot;

        private final List<Animator> pulseAnimators = new ArrayList<>();
        private Callbacks callbacks;
        private boolean streamingNow;
        private String lastQuery;
        private String lastPhase;
        private String lastRenderedAnswer;
        private boolean lastRenderedStreaming;
        private String lastToolsFingerprint;

        Holder(Context c) {
            root = Ui.column(c);
            root.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(c));
            root.setPadding(Ui.dp(c, 16), Ui.dp(c, 12), Ui.dp(c, 16), Ui.dp(c, 12));

            // Header row: sparkles + title + elapsed + Stop/Retry button
            LinearLayout top = Ui.row(c);
            top.setGravity(Gravity.CENTER_VERTICAL);
            ImageView star = new ImageView(c);
            star.setImageDrawable(new SessionIcons(c, SPARKLES, 0xFF7C3AED, 15));
            top.addView(star, Ui.margins(c, Ui.dp(c, 18), Ui.dp(c, 18), 0, 0, 6, 0));
            top.addView(Ui.oneLine(Ui.mediumLabel(c, c.getString(R.string.simple_search_ai_header),
                    12.5f, ZhihuReviewCardView.zhihuMuted(c))), Ui.lp(0, Ui.WRAP, 1f));

            elapsedTv = Ui.oneLine(Ui.label(c, "", 11.5f, ZhihuReviewCardView.zhihuMuted(c), false));
            elapsedTv.setVisibility(View.GONE);
            top.addView(elapsedTv, Ui.margins(c, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));

            actionBtn = Ui.mediumLabel(c, c.getString(R.string.simple_search_ai_retry),
                    11.5f, ZhihuReviewCardView.zhihuBlue(c));
            actionBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(c), Ui.border(c), c, 999));
            actionBtn.setPadding(Ui.dp(c, 10), Ui.dp(c, 3), Ui.dp(c, 10), Ui.dp(c, 3));
            Ui.clickable(actionBtn, v -> {
                if (callbacks == null) return;
                if (streamingNow) callbacks.onStop();
                else callbacks.onRetry();
            });
            top.addView(actionBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
            root.addView(top, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

            // Right-aligned query bubble
            LinearLayout qRow = Ui.row(c);
            qRow.setGravity(Gravity.END);
            qBubble = Ui.label(c, "", 13.5f, ZhihuReviewCardView.zhihuTitle(c), false);
            qBubble.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(c), 0, c, 12));
            qBubble.setPadding(Ui.dp(c, 12), Ui.dp(c, 7), Ui.dp(c, 12), Ui.dp(c, 7));
            qRow.addView(qBubble, Ui.lp(Ui.WRAP, Ui.WRAP));
            root.addView(qRow, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

            // Streaming status indicator row (pulse dots + localized phase)
            statusRow = Ui.row(c);
            statusRow.setGravity(Gravity.CENTER_VERTICAL);
            pulseDotsHost = Ui.row(c);
            pulseDotsHost.setGravity(Gravity.CENTER_VERTICAL);
            statusRow.addView(pulseDotsHost, Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
            phaseTv = Ui.oneLine(Ui.mediumLabel(c, "", 12.5f, ZhihuReviewCardView.zhihuBlue(c)));
            statusRow.addView(phaseTv, Ui.lp(0, Ui.WRAP, 1f));
            statusRow.setVisibility(View.GONE);
            root.addView(statusRow, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

            // Mounted answer container
            answerContainer = Ui.column(c);
            answerContainer.setVisibility(View.GONE);
            root.addView(answerContainer, Ui.lp(Ui.MATCH, Ui.WRAP));

            // Expand / collapse pill
            expandRow = Ui.row(c);
            expandRow.setGravity(Gravity.CENTER);
            expandRow.setPadding(0, Ui.dp(c, 8), 0, Ui.dp(c, 2));
            expandPill = Ui.mediumLabel(c, "", 12f, ZhihuReviewCardView.zhihuBlue(c));
            expandPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(c), Ui.border(c), c, 999));
            expandPill.setPadding(Ui.dp(c, 14), Ui.dp(c, 5), Ui.dp(c, 14), Ui.dp(c, 5));
            Ui.clickable(expandPill, v -> {
                if (callbacks != null) callbacks.onToggleAnswerExpand();
            });
            expandRow.addView(expandPill, Ui.lp(Ui.WRAP, Ui.WRAP));
            expandRow.setVisibility(View.GONE);
            root.addView(expandRow, Ui.lp(Ui.MATCH, Ui.WRAP));

            // Non-exclusive error / stopped / empty-result status banner below answer
            statusBanner = Ui.label(c, "", 13f, ZhihuReviewCardView.zhihuMuted(c), false);
            statusBanner.setVisibility(View.GONE);
            root.addView(statusBanner, Ui.lp(Ui.MATCH, Ui.WRAP));

            // Compact collapsible tools summary bar below answer
            toolsContainer = Ui.column(c);
            toolsContainer.setVisibility(View.GONE);
            root.addView(toolsContainer, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

            // Bottom follow-up action -> opens AssistantActivity
            foot = Ui.row(c);
            foot.setGravity(Gravity.END);
            foot.setPadding(0, Ui.dp(c, 8), 0, 0);
            TextView followUp = Ui.mediumLabel(c, c.getString(R.string.simple_search_ai_followup),
                    12.5f, ZhihuReviewCardView.zhihuBlue(c));
            followUp.setPadding(Ui.dp(c, 8), Ui.dp(c, 4), Ui.dp(c, 2), Ui.dp(c, 4));
            Ui.clickable(followUp, v -> {
                if (callbacks != null) callbacks.onFollowUp();
            });
            foot.addView(followUp, Ui.lp(Ui.WRAP, Ui.WRAP));
            root.addView(foot, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        static Holder bindInto(Context c, LinearLayout slot, Holder existing,
                               State st, Callbacks cb, List<Animator> liveAnimators) {
            Holder holder = existing;
            if (holder == null || holder.root.getParent() != slot) {
                slot.removeAllViews();
                holder = new Holder(c);
                slot.addView(holder.root, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
            holder.bind(c, st, cb, liveAnimators);
            return holder;
        }

        void bind(Context c, State st, Callbacks cb, List<Animator> liveAnimators) {
            this.callbacks = cb;
            this.streamingNow = st.streaming;

            elapsedTv.setText(st.elapsedText);
            elapsedTv.setVisibility(st.streaming || !st.elapsedText.isEmpty() ? View.VISIBLE : View.GONE);
            if (cb != null) cb.onElapsedViewCreated(st.streaming ? elapsedTv : null);

            if (st.readOnly && !st.streaming) {
                actionBtn.setVisibility(View.GONE);
            } else {
                actionBtn.setVisibility(View.VISIBLE);
                actionBtn.setText(c.getString(st.streaming
                        ? R.string.simple_search_ai_stop
                        : R.string.simple_search_ai_retry));
                actionBtn.setTextColor(st.streaming ? Ui.danger(c) : ZhihuReviewCardView.zhihuBlue(c));
            }

            if (!st.query.equals(lastQuery)) {
                lastQuery = st.query;
                qBubble.setText(st.query);
            }

            if (st.streaming) {
                statusRow.setVisibility(View.VISIBLE);
                if (!arePulseAnimatorsRunning()) {
                    stopPulseAnimators(liveAnimators);
                    pulseDotsHost.removeAllViews();
                    pulseDotsHost.addView(buildPulseDots(c, 0xFF7C3AED, 4, pulseAnimators),
                            Ui.lp(Ui.WRAP, Ui.WRAP));
                    if (liveAnimators != null) liveAnimators.addAll(pulseAnimators);
                }
                String phaseText = st.phaseLabel.isEmpty()
                        ? c.getString(R.string.simple_search_ai_thinking)
                        : st.phaseLabel;
                if (!phaseText.equals(lastPhase)) {
                    lastPhase = phaseText;
                    phaseTv.setText(phaseText);
                }
            } else {
                stopPulseAnimators(liveAnimators);
                statusRow.setVisibility(View.GONE);
                lastPhase = null;
            }

            if (!st.answerMarkdown.isEmpty()) {
                boolean shouldClamp = st.allowClamp && !st.answerExpanded && st.answerMarkdown.length() > 320;
                String displayText = shouldClamp
                        ? clampMarkdownSafely(st.answerMarkdown, 320)
                        : st.answerMarkdown;
                if (!displayText.equals(lastRenderedAnswer)
                        || st.streaming != lastRenderedStreaming
                        || answerContainer.getChildCount() == 0) {
                    lastRenderedAnswer = displayText;
                    lastRenderedStreaming = st.streaming;
                    answerContainer.removeAllViews();
                    MarkdownView.LinkHandler linkHandler = href -> {
                        if (callbacks != null) callbacks.onOpenLink(href);
                    };
                    View mdView = st.streaming
                            ? MarkdownView.renderNative(c, Markdown.prepareStreamingMarkdown(displayText), linkHandler)
                            : MarkdownView.render(c, displayText, linkHandler);
                    answerContainer.addView(mdView, Ui.lp(Ui.MATCH, Ui.WRAP));
                }
                answerContainer.setVisibility(View.VISIBLE);

                boolean showExpand = st.allowClamp && st.answerMarkdown.length() > 320;
                expandRow.setVisibility(showExpand ? View.VISIBLE : View.GONE);
                if (showExpand) {
                    expandPill.setText(st.answerExpanded
                            ? ("⌃ " + c.getString(R.string.simple_search_ai_collapse))
                            : ("⌄ " + c.getString(R.string.simple_search_ai_expand)));
                }
            } else {
                if (answerContainer.getChildCount() > 0) answerContainer.removeAllViews();
                lastRenderedAnswer = null;
                lastRenderedStreaming = st.streaming;
                answerContainer.setVisibility(View.GONE);
                expandRow.setVisibility(View.GONE);
            }

            // Render error/stopped/empty banner BELOW answerMarkdown independently of partial answer
            int bannerTopPad = st.answerMarkdown.isEmpty() ? 0 : Ui.dp(c, 8);
            if (!st.errorMessage.isEmpty()) {
                statusBanner.setVisibility(View.VISIBLE);
                statusBanner.setPadding(0, bannerTopPad, 0, 0);
                statusBanner.setTextColor(Ui.danger(c));
                statusBanner.setText(st.errorMessage);
            } else if (st.stopped) {
                statusBanner.setVisibility(View.VISIBLE);
                statusBanner.setPadding(0, bannerTopPad, 0, 0);
                statusBanner.setTextColor(ZhihuReviewCardView.zhihuMuted(c));
                statusBanner.setText(c.getString(R.string.simple_search_ai_stopped));
            } else if (!st.streaming && st.answerMarkdown.isEmpty()) {
                statusBanner.setVisibility(View.VISIBLE);
                statusBanner.setPadding(0, 0, 0, 0);
                statusBanner.setTextColor(ZhihuReviewCardView.zhihuMuted(c));
                statusBanner.setText(emptyFallbackText(st.isChinese, st.readOnly));
            } else {
                statusBanner.setVisibility(View.GONE);
            }

            if (st.tools != null && !st.tools.isEmpty()) {
                String fp = toolsFingerprint(st.tools, st.toolsExpanded);
                if (!fp.equals(lastToolsFingerprint) || toolsContainer.getChildCount() == 0) {
                    lastToolsFingerprint = fp;
                    toolsContainer.removeAllViews();
                    toolsContainer.addView(buildCollapsibleToolsBar(c, st, cb),
                            Ui.lp(Ui.MATCH, Ui.WRAP));
                }
                toolsContainer.setVisibility(View.VISIBLE);
            } else {
                if (toolsContainer.getChildCount() > 0) toolsContainer.removeAllViews();
                lastToolsFingerprint = null;
                toolsContainer.setVisibility(View.GONE);
            }

            foot.setVisibility(st.readOnly ? View.GONE : View.VISIBLE);
        }

        private boolean arePulseAnimatorsRunning() {
            if (pulseAnimators.isEmpty()) return false;
            for (Animator anim : pulseAnimators) {
                if (anim != null && anim.isStarted()) return true;
            }
            return false;
        }

        private void stopPulseAnimators(List<Animator> liveAnimators) {
            for (Animator anim : pulseAnimators) {
                if (anim != null) anim.cancel();
                if (liveAnimators != null) liveAnimators.remove(anim);
            }
            pulseAnimators.clear();
        }
    }

    static String emptyFallbackText(boolean isChinese, boolean readOnly) {
        if (readOnly) {
            return isChinese ? "暂无回答。" : "No answer available.";
        }
        return isChinese ? "未生成回答，请点击重试。" : "No answer generated. Tap Retry to try again.";
    }

    private static String toolsFingerprint(LinkedHashMap<String, JSONObject> tools, boolean expanded) {
        StringBuilder sb = new StringBuilder();
        sb.append(expanded ? '1' : '0').append('|').append(tools.size());
        for (JSONObject t : tools.values()) {
            if (t == null) continue;
            sb.append('|')
                    .append(t.optString("name", ""))
                    .append(':')
                    .append(t.optString("state", ""))
                    .append(':')
                    .append(t.has("ok") ? (t.optBoolean("ok", true) ? '1' : '0') : '?');
        }
        return sb.toString();
    }

    static View build(Context c, State st, Callbacks cb, List<Animator> liveAnimators) {
        Holder holder = new Holder(c);
        holder.bind(c, st, cb, liveAnimators);
        return holder.root;
    }

    /** Updates the persistent AI card slot in-place without touching sibling result slots. */
    static Holder updateSlot(Context c, LinearLayout slot, View gap, Holder existing,
                             boolean hideAll, boolean showTrigger, boolean allowClamp,
                             State st, Callbacks cb, List<Animator> liveAnimators,
                             Runnable stopAnimations) {
        if (hideAll) {
            if (stopAnimations != null) stopAnimations.run();
            if (cb != null) cb.onElapsedViewCreated(null);
            slot.setVisibility(View.GONE);
            gap.setVisibility(View.GONE);
            return existing;
        }
        if (showTrigger) {
            if (stopAnimations != null) stopAnimations.run();
            if (cb != null) cb.onElapsedViewCreated(null);
            slot.removeAllViews();
            if (!st.readOnly) {
                slot.addView(buildAiTriggerBanner(c, st.query, () -> {
                    if (cb != null) cb.onRetry();
                }), Ui.lp(Ui.MATCH, Ui.WRAP));
                slot.setVisibility(View.VISIBLE);
                gap.setVisibility(View.VISIBLE);
            } else {
                slot.setVisibility(View.GONE);
                gap.setVisibility(View.GONE);
            }
            return null;
        }
        slot.setVisibility(View.VISIBLE);
        gap.setVisibility(allowClamp ? View.VISIBLE : View.GONE);
        return Holder.bindInto(c, slot, existing, st, cb, liveAnimators);
    }

    static View buildAiTriggerBanner(Context c, String query, Runnable onClick) {
        LinearLayout card = Ui.row(c);
        card.setGravity(Gravity.CENTER_VERTICAL);
        card.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(c));
        card.setPadding(Ui.dp(c, 16), Ui.dp(c, 12), Ui.dp(c, 16), Ui.dp(c, 12));

        ImageView star = new ImageView(c);
        star.setImageDrawable(new SessionIcons(c, SPARKLES, 0xFF7C3AED, 16));
        card.addView(star, Ui.margins(c, Ui.dp(c, 18), Ui.dp(c, 18), 0, 0, 8, 0));

        TextView tv = Ui.oneLine(Ui.mediumLabel(c,
                c.getString(R.string.simple_search_ai_trigger_banner, query == null ? "" : query),
                13.5f, ZhihuReviewCardView.zhihuBlue(c)));
        card.addView(tv, Ui.lp(0, Ui.WRAP, 1f));

        Ui.clickable(card, v -> {
            if (onClick != null) onClick.run();
        });
        return card;
    }

    static JSONObject mergeToolEvent(JSONObject prev, JSONObject next) {
        if (prev == null) return next;
        JSONObject out = new JSONObject();
        copyJsonFields(prev, out);
        copyJsonFields(next, out);
        return out;
    }

    private static void copyJsonFields(JSONObject src, JSONObject dst) {
        if (src == null) return;
        java.util.Iterator<String> it = src.keys();
        while (it.hasNext()) {
            String k = it.next();
            try {
                Object v = src.opt(k);
                if (v != null && v != JSONObject.NULL) dst.put(k, v);
            } catch (Exception ignored) {}
        }
    }

    private static View buildCollapsibleToolsBar(Context c, State st, Callbacks cb) {
        LinearLayout wrap = Ui.column(c);
        AiSearchHelper.ToolSummary summary = AiSearchHelper.summarizeTools(st.tools.values());
        String activeLabel = AiSearchHelper.toolDisplayName(summary.activeToolName, st.isChinese);
        String summaryText = summary.hasRunning() && !activeLabel.isEmpty()
                ? c.getString(R.string.simple_search_ai_tools_running, activeLabel, summary.total)
                : c.getString(R.string.simple_search_ai_tools_summary, summary.total);
        String toggleAction = c.getString(st.toolsExpanded
                ? R.string.simple_search_ai_tools_collapse
                : R.string.simple_search_ai_tools_expand);
        String statusGlyph = summary.hasRunning() ? "⏳ " : (summary.hasError() ? "⚠ " : "✓ ");

        LinearLayout togglePill = Ui.row(c);
        togglePill.setGravity(Gravity.CENTER_VERTICAL);
        togglePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(c), 0, c, 8));
        togglePill.setPadding(Ui.dp(c, 9), Ui.dp(c, 5), Ui.dp(c, 9), Ui.dp(c, 5));

        TextView summaryTv = Ui.oneLine(Ui.label(c, statusGlyph + summaryText, 11.5f,
                summary.hasRunning() ? ZhihuReviewCardView.zhihuBlue(c) : ZhihuReviewCardView.zhihuMuted(c),
                false));
        togglePill.addView(summaryTv, Ui.lp(Ui.WRAP, Ui.WRAP));

        TextView actionTv = Ui.oneLine(Ui.mediumLabel(c, " · " + toggleAction, 11.5f,
                ZhihuReviewCardView.zhihuBlue(c)));
        togglePill.addView(actionTv, Ui.lp(Ui.WRAP, Ui.WRAP));

        Ui.clickable(togglePill, v -> {
            if (cb != null) cb.onToggleToolsExpand();
        });
        wrap.addView(togglePill, Ui.lp(Ui.WRAP, Ui.WRAP));

        if (st.toolsExpanded) {
            LinearLayout list = Ui.column(c);
            list.setPadding(Ui.dp(c, 4), Ui.dp(c, 6), 0, 0);
            for (JSONObject tool : st.tools.values()) {
                if (tool == null) continue;
                boolean running = "running".equals(tool.optString("state"));
                boolean failed = tool.has("ok") && !tool.optBoolean("ok", true);
                String label = AiSearchHelper.toolDisplayName(tool.optString("name", "tool"), st.isChinese);
                String arg = extractToolArg(tool);
                String prefix = running ? "⏳ " : (failed ? "⚠ " : "✓ ");
                String line = arg.isEmpty() ? (prefix + label) : (prefix + label + " · " + arg);
                TextView row = Ui.oneLine(Ui.label(c, line, 11.5f,
                        failed ? Ui.danger(c) : ZhihuReviewCardView.zhihuMuted(c), false));
                row.setEllipsize(TextUtils.TruncateAt.END);
                row.setPadding(0, Ui.dp(c, 2), 0, Ui.dp(c, 2));
                list.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
            wrap.addView(list, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        return wrap;
    }

    private static String extractToolArg(JSONObject tool) {
        JSONObject args = tool.optJSONObject("args");
        if (args == null) return "";
        String[] keys = {"ref", "query", "q", "title"};
        for (String k : keys) {
            String v = args.optString(k, "").trim();
            if (!v.isEmpty()) {
                return v.length() > 32 ? v.substring(0, 32) + "…" : v;
            }
        }
        return "";
    }

    /** Clamps markdown preview at a clean line/word boundary without splitting UTF-16 surrogates or leaving broken fences/inline formatting. */
    public static String clampMarkdownSafely(String md, int maxChars) {
        if (md == null || maxChars <= 0) return "";
        if (md.length() <= maxChars) return md;
        int cut = md.lastIndexOf('\n', maxChars);
        if (cut < maxChars / 2) {
            cut = md.lastIndexOf('。', maxChars);
            if (cut > maxChars / 2) cut++;
        }
        if (cut < maxChars / 2) {
            cut = md.lastIndexOf(' ', maxChars);
        }
        if (cut < maxChars / 3) {
            cut = maxChars;
        }
        if (cut > 0 && Character.isHighSurrogate(md.charAt(cut - 1))) {
            cut--;
        }
        String sub = md.substring(0, cut).trim();
        String prepared = Markdown.prepareStreamingMarkdown(sub);
        int lastNl = prepared.lastIndexOf('\n');
        String lastLine = (lastNl >= 0 ? prepared.substring(lastNl + 1) : prepared).trim();
        if (lastLine.startsWith("```") || lastLine.startsWith("~~~")) {
            return prepared + "\n…";
        }
        return prepared + "…";
    }

    static LinearLayout buildPulseDots(Context c, int color, int dotDp, List<Animator> liveAnimators) {
        LinearLayout dots = Ui.row(c);
        dots.setGravity(Gravity.CENTER_VERTICAL);
        int size = Ui.dp(c, dotDp);
        for (int i = 0; i < 3; i++) {
            View dot = new View(c);
            GradientDrawable gd = new GradientDrawable();
            gd.setShape(GradientDrawable.OVAL);
            gd.setColor(color);
            dot.setBackground(gd);
            dots.addView(dot, Ui.margins(c, size, size, i == 0 ? 0 : 3, 0, 0, 0));

            ObjectAnimator alpha = ObjectAnimator.ofFloat(dot, View.ALPHA, 0.28f, 1f);
            alpha.setDuration(550L);
            alpha.setStartDelay(i * 150L);
            alpha.setRepeatMode(ValueAnimator.REVERSE);
            alpha.setRepeatCount(ValueAnimator.INFINITE);

            ObjectAnimator sx = ObjectAnimator.ofFloat(dot, View.SCALE_X, 0.78f, 1.16f);
            sx.setDuration(550L);
            sx.setStartDelay(i * 150L);
            sx.setRepeatMode(ValueAnimator.REVERSE);
            sx.setRepeatCount(ValueAnimator.INFINITE);

            ObjectAnimator sy = ObjectAnimator.ofFloat(dot, View.SCALE_Y, 0.78f, 1.16f);
            sy.setDuration(550L);
            sy.setStartDelay(i * 150L);
            sy.setRepeatMode(ValueAnimator.REVERSE);
            sy.setRepeatCount(ValueAnimator.INFINITE);

            AnimatorSet set = new AnimatorSet();
            set.playTogether(alpha, sx, sy);
            set.start();
            if (liveAnimators != null) liveAnimators.add(set);
        }
        return dots;
    }
}
