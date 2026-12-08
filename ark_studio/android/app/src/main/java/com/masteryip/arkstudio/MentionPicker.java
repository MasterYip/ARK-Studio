/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.drawable.ColorDrawable;
import android.os.SystemClock;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.PopupWindow;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.MentionModel;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Future;

/**
 * Interactive {@code @} member &amp; agent picker for Android comment, reply, and review composers
 * — full parity with Desktop Web's {@code mention-picker.js} (T-0327) and Go backend
 * {@code GET /api/project/mentions}.
 *
 * <p>Prefers {@code GET /api/project/mentions} (returning people, universal {@code @agent},
 * active/24h wakeable ARK sessions with stable {@code @s_...} handles, and online/recent external
 * agents) with automatic fallback to {@code assignees + presence + agent-conversations +
 * agent-sessions} on older servers.</p>
 */
final class MentionPicker {
    private static final long CACHE_TTL_MS = 15_000L;
    private static final int MAX_ITEMS = 24;

    private static final class CacheEntry {
        final List<MentionModel.Member> candidates;
        final String me;
        final long fetchedAtMs;

        CacheEntry(List<MentionModel.Member> candidates, String me, long fetchedAtMs) {
            this.candidates = candidates;
            this.me = me;
            this.fetchedAtMs = fetchedAtMs;
        }
    }

    private static final Map<String, CacheEntry> CACHE = new ConcurrentHashMap<>();

    private final BaseActivity a;
    private final EditText input;
    private final String projectId;
    private final LinearLayout inlineHost;

    private PopupWindow popup;
    private LinearLayout popupList;
    private boolean applyingInsert;
    private boolean fetching;
    private int activeStart = -1;

    private MentionPicker(BaseActivity a, EditText input, String projectId, LinearLayout inlineHost) {
        this.a = a;
        this.input = input;
        this.projectId = (projectId == null || projectId.trim().isEmpty())
                ? (a.session == null ? "" : a.session.projectId)
                : projectId.trim();
        this.inlineHost = inlineHost;
    }

    /** Attaches a floating popup {@code @} picker to any standalone {@link EditText}. */
    static MentionPicker attach(BaseActivity a, EditText input, String projectId) {
        return attach(a, input, projectId, null);
    }

    /**
     * Attaches an {@code @} picker to {@code input}. When {@code inlineHost} is non-null, renders
     * the candidate list inside {@code inlineHost} (showing/hiding it smoothly) instead of a
     * {@link PopupWindow}.
     */
    static MentionPicker attach(
            BaseActivity a, EditText input, String projectId, LinearLayout inlineHost) {
        if (a == null || input == null) return null;
        MentionPicker picker = new MentionPicker(a, input, projectId, inlineHost);
        picker.wire();
        return picker;
    }

    /** Triggers re-evaluation immediately (e.g. after programmatic {@code "@"} button insert). */
    void refreshNow() {
        evaluate();
    }

    /**
     * Inserts {@code "@"} (or {@code " @"} when preceded by a word character) at the cursor so
     * tapping a toolbar {@code @} button always opens the member/agent picker immediately.
     */
    static void insertTriggerAtCursor(EditText input) {
        if (input == null) return;
        Editable ed = input.getText();
        if (ed == null) return;
        int start = Math.max(0, input.getSelectionStart());
        int end = Math.max(0, input.getSelectionEnd());
        int left = Math.min(start, end);
        int right = Math.max(start, end);
        boolean needSpace = false;
        if (left > 0) {
            char prev = ed.charAt(left - 1);
            needSpace = Character.isLetterOrDigit(prev) || prev == '_' || prev == '@' || prev == '.';
        }
        String piece = needSpace ? " @" : "@";
        ed.replace(left, right, piece);
        input.setSelection(left + piece.length());
        input.requestFocus();
    }

    void dismiss() {
        activeStart = -1;
        if (inlineHost != null) {
            inlineHost.removeAllViews();
            inlineHost.setVisibility(View.GONE);
        }
        if (popup != null && popup.isShowing()) {
            try {
                popup.dismiss();
            } catch (Exception ignored) {}
        }
    }

    private void wire() {
        if (inlineHost != null) {
            inlineHost.setVisibility(View.GONE);
        }
        ensureLoaded(false);

        input.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
            @Override public void afterTextChanged(Editable s) {
                if (!applyingInsert) evaluate();
            }
        });
        input.setOnClickListener(v -> evaluate());
        input.setOnFocusChangeListener((v, hasFocus) -> {
            if (hasFocus) {
                ensureLoaded(false);
                evaluate();
            } else {
                input.postDelayed(() -> {
                    if (!input.hasFocus()) dismiss();
                }, 140);
            }
        });
        input.addOnAttachStateChangeListener(new View.OnAttachStateChangeListener() {
            @Override public void onViewAttachedToWindow(View v) {}
            @Override public void onViewDetachedFromWindow(View v) { dismiss(); }
        });
    }

    private String cacheKey() {
        String server = (a.session == null || a.session.serverUrl == null) ? "" : a.session.serverUrl;
        return server + "\n" + projectId;
    }

    private CacheEntry cachedFresh() {
        CacheEntry e = CACHE.get(cacheKey());
        if (e != null && (SystemClock.elapsedRealtime() - e.fetchedAtMs) < CACHE_TTL_MS) {
            return e;
        }
        return null;
    }

    private static JSONObject awaitBounded(Future<JSONObject> fut, long timeoutMs) {
        if (fut == null) return null;
        try {
            return fut.get(timeoutMs, java.util.concurrent.TimeUnit.MILLISECONDS);
        } catch (java.util.concurrent.TimeoutException e) {
            fut.cancel(true);
            return null;
        } catch (Exception ignored) {
            return null;
        }
    }

    private static JSONObject safeGet(ArkClient client, String path) {
        try {
            return client.get(path);
        } catch (Exception ignored) {
            return null;
        }
    }

    private boolean pendingEvaluate;

    private void ensureLoaded(boolean evaluateAfter) {
        if (cachedFresh() != null) {
            if (evaluateAfter) evaluate();
            return;
        }
        pendingEvaluate |= evaluateAfter;
        if (fetching || a.isFinishing() || a.isDestroyed() || a.api == null) return;
        fetching = true;
        final String key = cacheKey();
        final ArkClient client = (a.session != null && projectId.equals(a.session.projectId))
                ? a.api : a.api.forProject(projectId);
        final String allAgentsName = a.getString(R.string.mention_agent_all_name);
        final String allAgentsSub = a.getString(R.string.mention_agent_all_sub);
        Async.run(a, () -> {
            ArkClient fast = client.withTimeouts(4000, 6000);
            // Primary T-0327 unified endpoint: GET /api/project/mentions -> {users, agents, me}
            JSONObject unified = safeGet(fast, "/api/project/mentions");
            if (unified != null && (unified.has("agents") || unified.has("users"))) {
                List<MentionModel.Member> merged =
                        MentionModel.parseProjectMentions(unified, allAgentsName, allAgentsSub);
                String me = unified.optString("me", "");
                if (me.isEmpty() && a.session != null) me = a.session.user;
                return new CacheEntry(merged, me, SystemClock.elapsedRealtime());
            }
            // Fallback for older servers without /api/project/mentions
            Future<JSONObject> assigneesFut = SimpleFeedCache.submit(() -> safeGet(fast, "/api/project/assignees"));
            Future<JSONObject> presenceFut = SimpleFeedCache.submit(() -> safeGet(fast, "/api/presence"));
            Future<JSONObject> convsFut = SimpleFeedCache.submit(() -> safeGet(fast, "/api/agent-conversations"));
            Future<JSONObject> sessionsFut = SimpleFeedCache.submit(() -> safeGet(fast, "/api/agent-sessions"));
            JSONObject assignees = awaitBounded(assigneesFut, 8000L);
            JSONObject presence = awaitBounded(presenceFut, 8000L);
            JSONObject convs = awaitBounded(convsFut, 8000L);
            JSONObject sessions = awaitBounded(sessionsFut, 8000L);
            List<MentionModel.Member> people = MentionModel.parseMembers(assignees);
            List<MentionModel.Member> agents = MentionModel.parseAgents(
                    presence, convs, sessions, allAgentsName, allAgentsSub);
            List<MentionModel.Member> merged = MentionModel.mergeCandidates(people, agents);
            String me = assignees == null ? "" : assignees.optString("me", "");
            if (me.isEmpty() && a.session != null) me = a.session.user;
            return new CacheEntry(merged, me, SystemClock.elapsedRealtime());
        }, entry -> {
            fetching = false;
            boolean shouldEval = pendingEvaluate;
            pendingEvaluate = false;
            CACHE.put(key, entry);
            if (shouldEval && input.isAttachedToWindow()) {
                evaluate();
            }
        }, err -> {
            fetching = false;
            boolean shouldEval = pendingEvaluate;
            pendingEvaluate = false;
            if (shouldEval && input.isAttachedToWindow()) {
                CacheEntry stale = CACHE.get(key);
                if (stale != null) evaluate();
            }
        });
    }

    private void evaluate() {
        if (a.isFinishing() || a.isDestroyed() || !input.isAttachedToWindow()) {
            dismiss();
            return;
        }
        Editable ed = input.getText();
        String text = ed == null ? "" : ed.toString();
        int caret = input.getSelectionStart();
        if (caret < 0) caret = text.length();
        MentionModel.Query q = MentionModel.mentionQuery(text, caret);
        if (q == null) {
            dismiss();
            return;
        }
        CacheEntry entry = cachedFresh();
        if (entry == null) {
            CacheEntry stale = CACHE.get(cacheKey());
            ensureLoaded(true);
            if (stale == null) return;
            entry = stale;
        }
        activeStart = q.start;
        String currentUser = (a.session != null && !a.session.user.isEmpty()) ? a.session.user : entry.me;
        String exclude = MentionModel.hasOtherMembers(entry.candidates, currentUser) ? currentUser : "";
        List<MentionModel.Member> matches =
                MentionModel.filterMembers(entry.candidates, q.query, MAX_ITEMS, exclude);
        renderMatches(matches);
    }

    private void renderMatches(List<MentionModel.Member> matches) {
        if (inlineHost != null) {
            renderInline(matches);
        } else {
            renderPopup(matches);
        }
    }

    private void renderInline(List<MentionModel.Member> matches) {
        inlineHost.removeAllViews();
        LinearLayout card = buildSuggestionCard(matches);
        inlineHost.addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));
        inlineHost.setVisibility(View.VISIBLE);
    }

    private void renderPopup(List<MentionModel.Member> matches) {
        if (popup == null) {
            popupList = Ui.column(a);
            popup = new PopupWindow(popupList,
                    Math.max(Ui.dp(a, 240), input.getWidth() > 0 ? input.getWidth() : Ui.dp(a, 280)),
                    ViewGroup.LayoutParams.WRAP_CONTENT,
                    false);
            popup.setBackgroundDrawable(new ColorDrawable(0x00000000));
            popup.setElevation(Ui.dp(a, 8));
            popup.setOutsideTouchable(true);
            popup.setInputMethodMode(PopupWindow.INPUT_METHOD_NEEDED);
            popup.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        }
        int targetW = input.getWidth() > 0
                ? Math.min(input.getWidth(), a.getResources().getDisplayMetrics().widthPixels - Ui.dp(a, 24))
                : Ui.dp(a, 280);
        popup.setWidth(Math.max(Ui.dp(a, 220), targetW));
        popupList.removeAllViews();
        popupList.addView(buildSuggestionCard(matches), Ui.lp(Ui.MATCH, Ui.WRAP));

        popupList.measure(
                View.MeasureSpec.makeMeasureSpec(popup.getWidth(), View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(Ui.dp(a, 280), View.MeasureSpec.AT_MOST));
        int popH = Math.min(popupList.getMeasuredHeight(), Ui.dp(a, 260));
        int[] loc = new int[2];
        input.getLocationOnScreen(loc);
        int spaceAbove = loc[1] - Ui.dp(a, 56);
        int yOff = spaceAbove >= popH
                ? -(input.getHeight() + popH + Ui.dp(a, 6))
                : Ui.dp(a, 4);
        if (popup.isShowing()) {
            popup.update(input, 0, yOff, popup.getWidth(), ViewGroup.LayoutParams.WRAP_CONTENT);
        } else {
            try {
                popup.showAsDropDown(input, 0, yOff, Gravity.START);
            } catch (Exception ignored) {}
        }
    }

    private LinearLayout buildSuggestionCard(List<MentionModel.Member> matches) {
        LinearLayout card = Ui.column(a);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 12));
        card.setElevation(Ui.dp(a, 4));
        card.setPadding(Ui.dp(a, 6), Ui.dp(a, 6), Ui.dp(a, 6), Ui.dp(a, 6));

        TextView header = Ui.label(a, a.getString(R.string.mention_picker_title),
                11f, ZhihuReviewCardView.zhihuMuted(a), true);
        header.setPadding(Ui.dp(a, 8), Ui.dp(a, 2), Ui.dp(a, 8), Ui.dp(a, 4));
        card.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (matches == null || matches.isEmpty()) {
            TextView empty = Ui.label(a, a.getString(R.string.mention_picker_empty),
                    12.5f, ZhihuReviewCardView.zhihuMuted(a), false);
            empty.setPadding(Ui.dp(a, 8), Ui.dp(a, 6), Ui.dp(a, 8), Ui.dp(a, 6));
            card.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            return card;
        }

        ScrollView scroller = new ScrollView(a);
        scroller.setVerticalScrollBarEnabled(false);
        LinearLayout list = Ui.column(a);

        List<MentionModel.Member> people = new ArrayList<>();
        List<MentionModel.Member> agents = new ArrayList<>();
        for (MentionModel.Member m : matches) {
            if (m == null) continue;
            if (m.isAgent()) agents.add(m);
            else people.add(m);
        }

        boolean hasSections = false;
        if (!people.isEmpty()) {
            list.addView(buildSectionHeader(
                    a.getString(R.string.mention_section_people), people.size(), false),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 2, 2, 3));
            appendMemberRows(list, people);
            hasSections = true;
        }
        if (!agents.isEmpty()) {
            if (hasSections) {
                View sep = Ui.divider(a);
                list.addView(sep, Ui.margins(a, Ui.MATCH, Ui.dp(a, 1), 4, 6, 4, 6));
            }
            list.addView(buildSectionHeader(
                    a.getString(R.string.mention_section_agents), agents.size(), true),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 2, 2, 3));
            appendMemberRows(list, agents);
        }

        scroller.addView(list, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        boolean needScroll = matches.size() > 4 || (!people.isEmpty() && !agents.isEmpty() && matches.size() > 3);
        if (needScroll) {
            card.addView(scroller, Ui.lp(Ui.MATCH, Ui.dp(a, 224)));
        } else {
            card.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        return card;
    }

    private LinearLayout buildSectionHeader(String title, int count, boolean isAgentSection) {
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setBackground(Ui.rounded(
                isAgentSection ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a),
                0, a, 8));
        bar.setPadding(Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4));
        TextView label = Ui.mediumLabel(a, title, 11f,
                isAgentSection ? ZhihuReviewCardView.zhihuBlue(a) : ZhihuReviewCardView.zhihuTitle(a));
        bar.addView(label, Ui.lp(0, Ui.WRAP, 1f));
        TextView cnt = Ui.label(a, String.valueOf(count), 10.5f,
                isAgentSection ? ZhihuReviewCardView.zhihuBlue(a) : ZhihuReviewCardView.zhihuMuted(a), false);
        bar.addView(cnt, Ui.lp(Ui.WRAP, Ui.WRAP));
        return bar;
    }

    private void appendMemberRows(LinearLayout list, List<MentionModel.Member> items) {
        for (int i = 0; i < items.size(); i++) {
            final MentionModel.Member m = items.get(i);
            if (i > 0) list.addView(Ui.divider(a));
            LinearLayout row = Ui.row(a);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setPadding(Ui.dp(a, 8), Ui.dp(a, 7), Ui.dp(a, 8), Ui.dp(a, 7));
            row.setMinimumHeight(Ui.dp(a, 42));

            row.addView(ZhihuReviewCardView.monogramAvatar(a, m.isAgent() ? ("AI " + m.displayName) : m.displayName, 26),
                    Ui.margins(a, Ui.dp(a, 26), Ui.dp(a, 26), 0, 0, 9, 0));

            LinearLayout textCol = Ui.column(a);
            LinearLayout nameRow = Ui.row(a);
            nameRow.setGravity(Gravity.CENTER_VERTICAL);
            if (m.isAgent()) {
                nameRow.addView(Ui.unreadDot(a, m.online ? Ui.ok(a) : Ui.faint(a), false),
                        Ui.margins(a, Ui.dp(a, 6), Ui.dp(a, 6), 0, 0, 5, 0));
            }
            TextView nameView = Ui.oneLine(Ui.mediumLabel(a, m.displayName, 13.5f,
                    ZhihuReviewCardView.zhihuTitle(a)));
            nameRow.addView(nameView, Ui.lp(0, Ui.WRAP, 1f));
            if (m.isAgent()) {
                if (!m.platform.isEmpty()) {
                    TextView platBadge = Ui.oneLine(Ui.label(a, m.platform, 10f,
                            ZhihuReviewCardView.zhihuMuted(a), false));
                    platBadge.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
                    platBadge.setPadding(Ui.dp(a, 6), Ui.dp(a, 1.5f), Ui.dp(a, 6), Ui.dp(a, 1.5f));
                    nameRow.addView(platBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
                }
                TextView agentBadge = Ui.oneLine(Ui.mediumLabel(a,
                        a.getString(R.string.mention_badge_agent),
                        10f, ZhihuReviewCardView.zhihuBlue(a)));
                agentBadge.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
                agentBadge.setPadding(Ui.dp(a, 6), Ui.dp(a, 1.5f), Ui.dp(a, 6), Ui.dp(a, 1.5f));
                nameRow.addView(agentBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
            }
            textCol.addView(nameRow, Ui.lp(Ui.MATCH, Ui.WRAP));

            StringBuilder subLine = new StringBuilder(m.shortHandle());
            if (!m.subtitle.isEmpty()) {
                subLine.append(" · ").append(m.subtitle);
            }
            TextView subView = Ui.oneLine(Ui.label(a, subLine.toString(), 11.5f,
                    ZhihuReviewCardView.zhihuMuted(a), false));
            textCol.addView(subView, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 1, 0, 0));

            row.addView(textCol, Ui.lp(0, Ui.WRAP, 1f));

            Ui.clickable(row, v -> applySelection(m));
            list.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    private void applySelection(MentionModel.Member member) {
        if (member == null || activeStart < 0) {
            dismiss();
            return;
        }
        Editable ed = input.getText();
        String current = ed == null ? "" : ed.toString();
        int caret = input.getSelectionStart();
        if (caret < 0) caret = current.length();
        MentionModel.Insertion inserted =
                MentionModel.insertMention(current, activeStart, caret, member.username);
        applyingInsert = true;
        try {
            input.setText(inserted.text);
            int safeCaret = Math.max(0, Math.min(inserted.caret, inserted.text.length()));
            input.setSelection(safeCaret);
        } finally {
            applyingInsert = false;
        }
        dismiss();
        input.requestFocus();
    }
}
