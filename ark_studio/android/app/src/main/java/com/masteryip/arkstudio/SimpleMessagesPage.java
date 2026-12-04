package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;

/**
 * Simple Mode Tab 3 — Zhihu-style Messages & Sessions hub (T-0273 R13):
 * top 3-column shortcut bar ({@code 评论回复 / @我的 / 等待回答}), active waiting/error direct-jump
 * rows, and the live agent conversation list with inline unread badges.
 */
final class SimpleMessagesPage extends ShellActivity.Page {
    private static final int COLOR_BADGE_RED = 0xFFEF4444;
    private static final int COLOR_RUN_GREEN = 0xFF10B981;
    private static final int COLOR_WAIT_AMBER = 0xFFF59E0B;
    private static final int COLOR_ZHIHU_BLUE = 0xFF0066FF;

    private static final class Payload {
        final JSONObject runs;
        final JSONObject board;

        Payload(JSONObject runs, JSONObject board) {
            this.runs = runs;
            this.board = board;
        }
    }

    private JSONObject lastRuns;
    private JSONObject lastBoard;

    SimpleMessagesPage(ShellActivity activity) {
        super(activity);
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        scroll.setClipToPadding(false);
        content.setPadding(0, 0, 0, Ui.dp(a, 32));
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.simple_nav_sessions);
    }

    @Override
    long periodMs() {
        return 5000;
    }

    @Override
    void invalidate() {
        super.invalidate();
        lastRuns = null;
        lastBoard = null;
    }

    @Override
    void show() {
        if (loaded && (lastRuns != null || lastBoard != null)) {
            render(lastRuns, lastBoard, false);
        }
        super.show();
    }

    void refreshFromScope() {
        if (loaded && (lastRuns != null || lastBoard != null)) {
            render(lastRuns, lastBoard, false);
        }
    }

    @Override
    void loading() {
        SimpleFeedCache.init(a);
        SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(a.session);
        JSONObject warmRuns = SimpleFeedCache.peekRunsFast(a.session);
        JSONObject warmBoard = snap != null ? snap.board : null;
        if (warmRuns != null || warmBoard != null) {
            lastRuns = warmRuns;
            lastBoard = warmBoard;
            render(warmRuns, warmBoard, true);
            return;
        }
        content.removeAllViews();
        content.setPadding(0, 0, 0, Ui.dp(a, 24));
        content.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.listRows(a, 6),
                Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    @Override
    void load(boolean user) {
        SimpleFeedCache.init(a);
        final ArkClient api = a.api;
        final AccountSession snapSession = a.session;
        if (!user && !loaded) {
            SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(snapSession);
            JSONObject warmRuns = SimpleFeedCache.peekRunsFast(snapSession);
            JSONObject warmBoard = snap != null ? snap.board : null;
            if (warmRuns != null || warmBoard != null) {
                lastRuns = warmRuns;
                lastBoard = warmBoard;
                render(warmRuns, warmBoard, true);
            }
        }
        final boolean silentRefresh = !user && (loaded || lastRuns != null || lastBoard != null);
        fetch(() -> {
            final ArkClient bounded = api.copyWithTimeouts(6000, 12000);
            Future<JSONObject> sessionsFut = SimpleFeedCache.submit(() -> bounded.get("/api/agent-sessions"));
            Future<JSONObject> convsFut = SimpleFeedCache.submit(() -> {
                try {
                    return bounded.get("/api/agent-conversations");
                } catch (ApiException error) {
                    if (error.isSignedOut()) throw error;
                    return null;
                }
            });
            Future<JSONObject> boardFut = SimpleFeedCache.submit(() -> {
                try {
                    if (user) {
                        SimpleFeedCache.Snapshot freshSnap =
                                SimpleFeedCache.fetchParallel(api, snapSession, true, false, false);
                        return freshSnap != null ? freshSnap.board : null;
                    }
                    return bounded.get("/api/me/board");
                } catch (ApiException error) {
                    if (error.isSignedOut()) throw error;
                    return null;
                }
            });

            JSONObject runs = awaitRequired(sessionsFut);
            JSONObject convs = awaitOptional(convsFut);
            if (convs != null) {
                runs.put("conversations", convs.optJSONArray("conversations"));
            }
            SimpleFeedCache.saveRuns(snapSession, runs);

            JSONObject board = awaitOptional(boardFut);
            if (board == null) {
                SimpleFeedCache.Snapshot cachedSnap = SimpleFeedCache.peek(snapSession);
                board = cachedSnap != null ? cachedSnap.board : lastBoard;
            }
            return new Payload(runs, board);
        }, payload -> {
            lastRuns = payload.runs;
            if (payload.board != null) {
                lastBoard = payload.board;
            }
            render(lastRuns, lastBoard, true);
        }, err -> {
            if (silentRefresh) {
                a.setTopRefreshSpinning(false);
                refresher.setRefreshing(false);
                if (err.isSignedOut()) a.signedOut();
            } else {
                failed(err);
            }
        }, !silentRefresh);
    }

    private static JSONObject awaitRequired(Future<JSONObject> fut) throws Exception {
        try {
            return fut.get();
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof Exception) throw (Exception) cause;
            throw e;
        }
    }

    private static JSONObject awaitOptional(Future<JSONObject> fut) throws Exception {
        try {
            return fut.get();
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw (ApiException) cause;
            }
            return null;
        }
    }

    private void render(JSONObject runs, JSONObject board, boolean markRendered) {
        content.removeAllViews();
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        content.setPadding(0, 0, 0, Ui.dp(a, 32));

        SimpleFeedModel.MessageQueues parsed = SimpleFeedModel.parseMessageQueues(board);
        SimpleFeedModel.MessageQueues queues = parsed != null ? parsed : SimpleFeedModel.MessageQueues.EMPTY;

        // 1. Top Zhihu Surface: 3-column shortcut bar + highlighted waiting/error rows
        LinearLayout topSurface = Ui.column(a);
        topSurface.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));

        topSurface.addView(buildShortcutBar(queues), Ui.lp(Ui.MATCH, Ui.WRAP));
        addHighlightedActionRows(topSurface, queues);
        content.addView(topSurface, Ui.lp(Ui.MATCH, Ui.WRAP));

        // 2. 8dp canvas separator band (Zhihu Fig 1 rhythm)
        content.addView(Ui.space(a, 8));

        // 3. Main Conversation List Surface
        LinearLayout listSurface = Ui.column(a);
        listSurface.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));

        List<JSONObject> allSessions = runs != null
                ? Transcript.sortSessions(runs.optJSONArray("sessions"))
                : Collections.emptyList();
        List<JSONObject> visibleSessions = new ArrayList<>();
        int activeCount = 0;
        for (JSONObject s : allSessions) {
            if ("archived".equals(s.optString("status"))) continue;
            visibleSessions.add(s);
            if (Transcript.isActive(s)) activeCount++;
        }

        listSurface.addView(buildSessionsHeader(activeCount, visibleSessions.size()), Ui.lp(Ui.MATCH, Ui.WRAP));
        listSurface.addView(Ui.divider(a));

        if (runs == null) {
            TextView loadingRow = Ui.label(a, a.getString(R.string.loading), 13.5f,
                    ZhihuReviewCardView.zhihuMuted(a), false);
            loadingRow.setGravity(Gravity.CENTER);
            loadingRow.setPadding(Ui.dp(a, 16), Ui.dp(a, 28), Ui.dp(a, 16), Ui.dp(a, 28));
            listSurface.addView(loadingRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        } else if (visibleSessions.isEmpty()) {
            TextView emptyRow = Ui.label(a, a.getString(R.string.no_runs), 13.5f,
                    ZhihuReviewCardView.zhihuMuted(a), false);
            emptyRow.setGravity(Gravity.CENTER);
            emptyRow.setPadding(Ui.dp(a, 16), Ui.dp(a, 32), Ui.dp(a, 16), Ui.dp(a, 32));
            listSurface.addView(emptyRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        } else {
            for (int i = 0; i < visibleSessions.size(); i++) {
                if (i > 0) {
                    listSurface.addView(insetDivider(14));
                }
                listSurface.addView(buildSessionRow(visibleSessions.get(i), queues), Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        }
        content.addView(listSurface, Ui.lp(Ui.MATCH, Ui.WRAP));

        // 4. External agent conversations if present
        List<JSONObject> conversations = runs != null
                ? SessionThread.objects(runs.optJSONArray("conversations"))
                : Collections.emptyList();
        if (!conversations.isEmpty()) {
            content.addView(Ui.space(a, 8));
            LinearLayout extSurface = Ui.column(a);
            extSurface.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
            extSurface.setPadding(Ui.dp(a, 14), Ui.dp(a, 10), Ui.dp(a, 14), Ui.dp(a, 12));
            TextView extHeader = Ui.mediumLabel(a, a.getString(R.string.ext_agents), 13f,
                    ZhihuReviewCardView.zhihuMuted(a));
            extHeader.setPadding(0, 0, 0, Ui.dp(a, 6));
            extSurface.addView(extHeader, Ui.lp(Ui.MATCH, Ui.WRAP));
            for (JSONObject conv : conversations) {
                AgentConversationActivity.addRow(a, extSurface, conv);
            }
            content.addView(extSurface, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        if (markRendered) {
            rendered();
        }
    }

    // --------------------------------------------------------- Top 4-Column Shortcut Bar

    private View buildShortcutBar(SimpleFeedModel.MessageQueues queues) {
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER);
        bar.setPadding(Ui.dp(a, 6), Ui.dp(a, 12), Ui.dp(a, 6), Ui.dp(a, 14));

        bar.addView(buildShortcutTile(
                R.drawable.ic_zhihu_comment,
                a.getString(R.string.simple_msg_replies),
                queues.unreadReplyCount(),
                () -> a.startActivity(SimpleMessageCategoryActivity.intent(a, SimpleFeedModel.MSG_CATEGORY_REPLY))),
                Ui.lp(0, Ui.WRAP, 1f));

        bar.addView(buildShortcutTile(
                R.drawable.ic_zhihu_at,
                a.getString(R.string.simple_msg_mentions),
                queues.unreadMentionCount(),
                () -> a.startActivity(SimpleMessageCategoryActivity.intent(a, SimpleFeedModel.MSG_CATEGORY_MENTION))),
                Ui.lp(0, Ui.WRAP, 1f));

        bar.addView(buildShortcutTile(
                R.drawable.ic_zhihu_waiting,
                a.getString(R.string.simple_msg_waiting),
                queues.waitingCount(),
                () -> onTapWaitingShortcut(queues)),
                Ui.lp(0, Ui.WRAP, 1f));

        bar.addView(buildShortcutTile(
                R.drawable.ic_web_bulb,
                a.getString(R.string.simple_msg_assistant),
                0,
                () -> a.startActivity(new Intent(a, AssistantActivity.class))),
                Ui.lp(0, Ui.WRAP, 1f));

        return bar;
    }

    /** Broom action next to refresh: marks all unread replies, mentions, and done sessions read. */
    void markAllRead() {
        SimpleFeedModel.MessageQueues queues = SimpleFeedModel.parseMessageQueues(lastBoard);
        java.util.Map<String, java.util.LinkedHashSet<String>> keysByProject = new java.util.LinkedHashMap<>();
        java.util.LinkedHashSet<String> seenSessionIds = new java.util.LinkedHashSet<>();

        for (SimpleFeedModel.MessageItem it : queues.replies) {
            if (!it.unread) continue;
            collectMarkReadKey(keysByProject, it);
        }
        for (SimpleFeedModel.MessageItem it : queues.mentions) {
            if (!it.unread) continue;
            collectMarkReadKey(keysByProject, it);
        }
        seenSessionIds.addAll(queues.unseenDoneSessionIds);
        if (lastRuns != null) {
            List<JSONObject> sessions = Transcript.sortSessions(lastRuns.optJSONArray("sessions"));
            for (JSONObject s : sessions) {
                String sid = safe(s.optString("id", ""));
                if (sid.isEmpty()) continue;
                String unseen = BadgeStore.get().sessionUnseen(sid);
                if (!unseen.isEmpty() && !"waiting".equals(unseen)) {
                    seenSessionIds.add(sid);
                }
            }
        }

        // Optimistically update local board JSON & SWR cache so badges vanish instantaneously
        SimpleFeedCache.mutateBoardRepliesRead(lastBoard, "", null, null, true);
        SimpleFeedCache.markAllBoardMessagesRead(a.session);
        for (String sid : seenSessionIds) {
            BadgeStore.get().markSessionSeen(a.session, a.api, sid);
        }
        render(lastRuns, lastBoard, false);
        a.toast(a.getString(R.string.simple_msg_marked_all_read));

        if (keysByProject.isEmpty() && seenSessionIds.isEmpty()) return;
        final ArkClient client = a.api.copyWithTimeouts(6000, 12000);
        final AccountSession snapSession = a.session;
        SimpleFeedCache.submit(() -> {
            for (java.util.Map.Entry<String, java.util.LinkedHashSet<String>> entry : keysByProject.entrySet()) {
                try {
                    org.json.JSONArray arr = new org.json.JSONArray();
                    for (String k : entry.getValue()) arr.put(k);
                    JSONObject body = new JSONObject().put("items", arr).put("opened", arr);
                    String path = entry.getKey().isEmpty()
                            ? "/api/needs/seen"
                            : "/api/needs/seen?project=" + ArkClient.enc(entry.getKey());
                    client.postNoInvalidate(path, body);
                } catch (Exception ignored) {}
            }
            if (!seenSessionIds.isEmpty()) {
                try {
                    org.json.JSONArray arr = new org.json.JSONArray();
                    for (String sid : seenSessionIds) arr.put(sid);
                    client.postNoInvalidate("/api/agent-sessions/notices", new JSONObject().put("seen", arr));
                } catch (Exception ignored) {}
            }
            BadgeStore.get().invalidate();
            BadgeStore.get().refresh(snapSession, client, true);
            return null;
        });
    }

    private static void collectMarkReadKey(
            java.util.Map<String, java.util.LinkedHashSet<String>> keysByProject,
            SimpleFeedModel.MessageItem it) {
        String pid = safe(it.projectId);
        java.util.LinkedHashSet<String> set = keysByProject.computeIfAbsent(pid, k -> new java.util.LinkedHashSet<>());
        if (!safe(it.key).isEmpty()) set.add(it.key.trim());
        if (!safe(it.unitUid).isEmpty()) set.add("u:" + it.unitUid.trim());
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }

    private void onTapWaitingShortcut(SimpleFeedModel.MessageQueues queues) {
        if (queues.waiting != null && queues.waiting.size() == 1) {
            SimpleFeedModel.MessageItem only = queues.waiting.get(0);
            if (only != null && only.isSessionTarget()) {
                SimpleFeedPage.openSessionDirectly(a, only.projectId, only.projectName, only.sessionId, only.title);
                return;
            }
        }
        a.startActivity(SimpleMessageCategoryActivity.intent(a, SimpleFeedModel.MSG_CATEGORY_WAITING));
    }

    private View buildShortcutTile(int iconRes, String label, int badgeCount, Runnable onClick) {
        LinearLayout tile = Ui.column(a);
        tile.setGravity(Gravity.CENTER_HORIZONTAL);
        tile.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 10));
        tile.setPadding(Ui.dp(a, 6), Ui.dp(a, 6), Ui.dp(a, 6), Ui.dp(a, 6));

        FrameLayout iconWrap = new FrameLayout(a);
        iconWrap.setClipChildren(false);
        iconWrap.setClipToPadding(false);

        ImageView icon = new ImageView(a);
        icon.setImageResource(iconRes);
        icon.setColorFilter(ZhihuReviewCardView.zhihuTitle(a));
        icon.setScaleType(ImageView.ScaleType.FIT_CENTER);
        iconWrap.addView(icon, new FrameLayout.LayoutParams(
                Ui.dp(a, 26), Ui.dp(a, 26), Gravity.CENTER));

        if (badgeCount > 0) {
            TextView badge = Ui.label(a, UnreadBadges.cap(badgeCount), 10f, Color.WHITE, true);
            badge.setGravity(Gravity.CENTER);
            badge.setSingleLine(true);
            badge.setMinWidth(Ui.dp(a, 17));
            badge.setMinHeight(Ui.dp(a, 17));
            badge.setPadding(Ui.dp(a, 4.5f), 0, Ui.dp(a, 4.5f), 0);
            GradientDrawable bg = new GradientDrawable();
            bg.setColor(COLOR_BADGE_RED);
            bg.setCornerRadius(Ui.dp(a, 999));
            bg.setStroke(Ui.dp(a, 1.5f), ZhihuReviewCardView.zhihuSurface(a));
            badge.setBackground(bg);
            FrameLayout.LayoutParams bLp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.dp(a, 17), Gravity.TOP | Gravity.END);
            bLp.setMargins(0, 0, Ui.dp(a, 2), 0);
            iconWrap.addView(badge, bLp);
        }

        tile.addView(iconWrap, Ui.lp(Ui.dp(a, 48), Ui.dp(a, 34)));

        TextView text = Ui.oneLine(Ui.mediumLabel(a, label, 12.5f, ZhihuReviewCardView.zhihuTitle(a)));
        text.setGravity(Gravity.CENTER);
        tile.addView(text, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 5, 0, 0));

        Ui.clickable(tile, v -> {
            if (onClick != null) onClick.run();
        });
        return tile;
    }

    // --------------------------------------------------------- Highlighted Waiting & Error Rows

    private void addHighlightedActionRows(LinearLayout host, SimpleFeedModel.MessageQueues queues) {
        List<SimpleFeedModel.MessageItem> waiting = queues.waiting != null ? queues.waiting : Collections.emptyList();
        List<SimpleFeedModel.MessageItem> errors = queues.errors != null ? queues.errors : Collections.emptyList();
        if (waiting.isEmpty() && errors.isEmpty()) return;

        // Waiting rows: up to 2 direct rows, or 1 grouped row if >2
        if (!waiting.isEmpty()) {
            if (waiting.size() <= 2) {
                for (SimpleFeedModel.MessageItem item : waiting) {
                    host.addView(insetDivider(16));
                    String title = formatBannerTitle(R.string.simple_msg_waiting_banner, R.string.simple_msg_waiting, item.title);
                    String sub = !item.body.isEmpty()
                            ? item.body
                            : formatBannerSub(R.string.simple_msg_waiting_sub, 1);
                    int pillFg = Ui.isDark(a) ? 0xFFFBBF24 : 0xFFD97706;
                    int pillBg = ColorUtils.setAlphaComponent(pillFg, Ui.isDark(a) ? 44 : 26);
                    host.addView(buildHighlightRow(
                            buildIconCircle(COLOR_ZHIHU_BLUE, R.drawable.ic_zhihu_waiting, 20),
                            title,
                            sub,
                            ZhihuReviewCardView.zhihuMuted(a),
                            a.getString(R.string.simple_msg_badge_waiting),
                            pillFg,
                            pillBg,
                            () -> openHighlightedItem(item)),
                            Ui.lp(Ui.MATCH, Ui.WRAP));
                }
            } else {
                host.addView(insetDivider(16));
                String sub = formatBannerSub(R.string.simple_msg_waiting_sub, waiting.size());
                host.addView(buildHighlightRow(
                        buildIconCircle(COLOR_ZHIHU_BLUE, R.drawable.ic_zhihu_waiting, 20),
                        a.getString(R.string.simple_msg_waiting),
                        sub,
                        ZhihuReviewCardView.zhihuMuted(a),
                        UnreadBadges.cap(waiting.size()),
                        Color.WHITE,
                        COLOR_BADGE_RED,
                        () -> a.startActivity(SimpleMessageCategoryActivity.intent(a, SimpleFeedModel.MSG_CATEGORY_WAITING))),
                        Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        }

        // Error rows: ONLY when non-empty; up to 2 direct rows, or 1 grouped row if >2
        if (!errors.isEmpty()) {
            if (errors.size() <= 2) {
                for (SimpleFeedModel.MessageItem item : errors) {
                    host.addView(insetDivider(16));
                    String title = formatBannerTitle(R.string.simple_msg_error_banner, R.string.simple_msg_errors, item.title);
                    String sub = !item.body.isEmpty()
                            ? item.body
                            : formatBannerSub(R.string.simple_msg_error_sub, 1);
                    int redFg = Ui.isDark(a) ? 0xFFF87171 : COLOR_BADGE_RED;
                    int redBg = ColorUtils.setAlphaComponent(COLOR_BADGE_RED, Ui.isDark(a) ? 46 : 24);
                    host.addView(buildHighlightRow(
                            buildTextCircle(COLOR_BADGE_RED, "!", 19f),
                            title,
                            sub,
                            Ui.danger(a),
                            a.getString(R.string.simple_msg_badge_error),
                            redFg,
                            redBg,
                            () -> openHighlightedItem(item)),
                            Ui.lp(Ui.MATCH, Ui.WRAP));
                }
            } else {
                host.addView(insetDivider(16));
                String sub = formatBannerSub(R.string.simple_msg_error_sub, errors.size());
                host.addView(buildHighlightRow(
                        buildTextCircle(COLOR_BADGE_RED, "!", 19f),
                        a.getString(R.string.simple_msg_errors),
                        sub,
                        Ui.danger(a),
                        UnreadBadges.cap(errors.size()),
                        Color.WHITE,
                        COLOR_BADGE_RED,
                        () -> a.startActivity(SimpleMessageCategoryActivity.intent(a, SimpleFeedModel.MSG_CATEGORY_ERROR))),
                        Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        }
    }

    private void openHighlightedItem(SimpleFeedModel.MessageItem item) {
        if (item == null) return;
        if (item.isSessionTarget()) {
            SimpleFeedPage.openSessionDirectly(a, item.projectId, item.projectName, item.sessionId, item.title);
        } else {
            a.startActivity(SimpleFeedDetailActivity.intent(a, item.toFeedItem()));
        }
    }

    private View buildHighlightRow(
            View leadingCircle,
            String titleText,
            String subText,
            int subColor,
            String pillText,
            int pillFg,
            int pillBg,
            Runnable onClick) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        row.setPadding(Ui.dp(a, 14), Ui.dp(a, 12), Ui.dp(a, 14), Ui.dp(a, 12));

        row.addView(leadingCircle, Ui.margins(a, Ui.dp(a, 40), Ui.dp(a, 40), 0, 0, 12, 0));

        LinearLayout center = Ui.column(a);
        TextView title = Ui.oneLine(Ui.label(a, titleText, 15f, ZhihuReviewCardView.zhihuTitle(a), true));
        center.addView(title, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (subText != null && !subText.isEmpty()) {
            TextView sub = Ui.oneLine(Ui.label(a, subText, 13f, subColor, false));
            center.addView(sub, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));
        }
        row.addView(center, Ui.lp(0, Ui.WRAP, 1f));

        if (pillText != null && !pillText.isEmpty()) {
            TextView pill = Ui.oneLine(Ui.label(a, pillText, 11f, pillFg, true));
            pill.setGravity(Gravity.CENTER);
            pill.setBackground(Ui.rounded(pillBg, 0, a, 999));
            pill.setPadding(Ui.dp(a, 8), Ui.dp(a, 3), Ui.dp(a, 8), Ui.dp(a, 3));
            row.addView(pill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 10, 0, 0, 0));
        }

        Ui.clickable(row, v -> {
            if (onClick != null) onClick.run();
        });
        return row;
    }

    private View buildIconCircle(int circleColor, int iconRes, int iconDp) {
        FrameLayout frame = new FrameLayout(a);
        GradientDrawable bg = new GradientDrawable();
        bg.setShape(GradientDrawable.OVAL);
        bg.setColor(circleColor);
        frame.setBackground(bg);

        ImageView icon = new ImageView(a);
        icon.setImageResource(iconRes);
        icon.setColorFilter(Color.WHITE);
        icon.setScaleType(ImageView.ScaleType.FIT_CENTER);
        frame.addView(icon, new FrameLayout.LayoutParams(
                Ui.dp(a, iconDp), Ui.dp(a, iconDp), Gravity.CENTER));
        return frame;
    }

    private View buildTextCircle(int circleColor, String symbol, float textSp) {
        TextView view = Ui.label(a, symbol, textSp, Color.WHITE, true);
        view.setGravity(Gravity.CENTER);
        GradientDrawable bg = new GradientDrawable();
        bg.setShape(GradientDrawable.OVAL);
        bg.setColor(circleColor);
        view.setBackground(bg);
        return view;
    }

    // --------------------------------------------------------- Sessions List Header & Rows

    private View buildSessionsHeader(int active, int total) {
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(Ui.dp(a, 14), Ui.dp(a, 10), Ui.dp(a, 14), Ui.dp(a, 8));

        TextView title = Ui.oneLine(Ui.mediumLabel(a, formatSessionsHeader(active, total), 13f,
                ZhihuReviewCardView.zhihuMuted(a)));
        header.addView(title, Ui.lp(0, Ui.WRAP, 1f));

        SessionDialogs dialogs = new SessionDialogs(a);
        if (!a.session.isReadOnly()) {
            header.addView(headerPill(
                    "+ " + a.getString(R.string.session_new),
                    ZhihuReviewCardView.zhihuBlue(a),
                    ZhihuReviewCardView.zhihuBlueSoft(a),
                    true,
                    dialogs::launch),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        }
        header.addView(headerPill(
                a.getString(R.string.session_history),
                ZhihuReviewCardView.zhihuMuted(a),
                ZhihuReviewCardView.zhihuPillBg(a),
                false,
                dialogs::history),
                Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));

        return header;
    }

    private View headerPill(String text, int fg, int bg, boolean bold, Runnable onClick) {
        TextView tv = Ui.oneLine(Ui.label(a, text, 12f, fg, bold));
        if (!bold) tv.setTypeface(Ui.medium(a));
        tv.setBackground(Ui.rounded(bg, 0, a, 999));
        tv.setPadding(Ui.dp(a, 10), Ui.dp(a, 4.5f), Ui.dp(a, 10), Ui.dp(a, 4.5f));
        Ui.clickable(tv, v -> {
            if (onClick != null) onClick.run();
        });
        return tv;
    }

    private View buildSessionRow(JSONObject s, SimpleFeedModel.MessageQueues queues) {
        String sessionId = s.optString("id", "");
        String rawTitle = s.optString("title", "");
        String title = rawTitle.isEmpty() ? sessionId : rawTitle;
        String status = s.optString("status", "");
        JSONObject approvals = s.optJSONObject("approvals");
        int pendingApprovals = approvals != null ? approvals.optInt("pending", 0) : 0;
        String error = s.optString("error", "");
        if ("null".equals(error)) error = "";

        String unseen = BadgeStore.get().sessionUnseen(sessionId);
        if (unseen == null) unseen = "";
        boolean doneUnread = queues.unseenDoneSessionIds != null
                && queues.unseenDoneSessionIds.contains(sessionId);
        String boardStateRaw = queues.sessionBoardState != null
                ? queues.sessionBoardState.get(sessionId) : null;
        String boardState = boardStateRaw == null ? "" : boardStateRaw;

        boolean isError = "errored".equals(status) || "failed".equals(status)
                || "error".equals(unseen) || "error".equals(boardState);
        boolean isWaiting = !isError && (pendingApprovals > 0
                || "waiting".equals(unseen) || "waiting".equals(boardState));
        boolean isActive = !isError && !isWaiting && Transcript.isActive(s);

        JSONObject busy = s.optJSONObject("busy");
        int subagents = busy != null ? Math.max(0, busy.optInt("subagents", 0)) : 0;
        int bgTasks = busy != null ? Math.max(0, busy.optInt("background", 0)) : 0;

        LinearLayout row = Ui.column(a);
        row.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        row.setPadding(Ui.dp(a, 14), Ui.dp(a, 11), Ui.dp(a, 14), Ui.dp(a, 11));

        // Line 1: Full-width session title (no avatar to maximize reading space) + relative timestamp
        LinearLayout line1 = Ui.row(a);
        line1.setGravity(Gravity.CENTER_VERTICAL);
        TextView titleView = Ui.oneLine(Ui.label(a, title, 15.5f, ZhihuReviewCardView.zhihuTitle(a), true));
        line1.addView(titleView, Ui.lp(0, Ui.WRAP, 1f));

        String ago = Fmt.ago(a, s.optString("last_activity_at", s.optString("started_at", "")));
        if (!ago.isEmpty()) {
            TextView timeView = Ui.oneLine(Ui.label(a, ago, 11.5f, ZhihuReviewCardView.zhihuMuted(a), false));
            line1.addView(timeView, Ui.margins(a, Ui.WRAP, Ui.WRAP, 10, 0, 0, 0));
        }
        row.addView(line1, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Line 2: Status dot + live status / subagents / background tasks / task_ref + unread badge
        LinearLayout line2 = Ui.row(a);
        line2.setGravity(Gravity.CENTER_VERTICAL);

        int dotColor;
        String statusText;
        if (pendingApprovals > 0) {
            dotColor = COLOR_WAIT_AMBER;
            statusText = a.getString(R.string.approvals_pending, pendingApprovals);
        } else if (isError) {
            dotColor = COLOR_BADGE_RED;
            statusText = a.getString(R.string.simple_msg_badge_error);
        } else if (isWaiting) {
            dotColor = COLOR_WAIT_AMBER;
            statusText = a.getString(R.string.simple_msg_badge_waiting);
        } else if (isActive) {
            dotColor = COLOR_RUN_GREEN;
            statusText = RunActivity.statusLabel(a, status);
        } else {
            dotColor = Ui.muted(a);
            statusText = RunActivity.statusLabel(a, status);
        }

        View statusDot = new View(a);
        GradientDrawable dotBg = new GradientDrawable();
        dotBg.setShape(GradientDrawable.OVAL);
        dotBg.setColor(dotColor);
        statusDot.setBackground(dotBg);
        int dotSize = Ui.dp(a, 7);
        line2.addView(statusDot, Ui.margins(a, dotSize, dotSize, 0, 0, 6, 0));

        TextView statusView = Ui.oneLine(Ui.mediumLabel(a, statusText, 12.5f,
                (isError || isWaiting || isActive || pendingApprovals > 0)
                        ? dotColor : ZhihuReviewCardView.zhihuMuted(a)));
        line2.addView(statusView, Ui.lp(Ui.WRAP, Ui.WRAP));

        StringBuilder extra = new StringBuilder();
        if (subagents > 0) {
            extra.append(" · ").append(a.getString(R.string.simple_msg_subagents_n, subagents));
        }
        if (bgTasks > 0) {
            extra.append(" · ").append(a.getString(R.string.simple_msg_bg_tasks_n, bgTasks));
        }
        if (!error.isEmpty()) {
            extra.append(" · ").append(error);
        } else {
            String task = "";
            JSONObject taskObj = s.optJSONObject("task_ref");
            if (taskObj != null) {
                task = taskObj.optString("uid", taskObj.optString("title", ""));
            } else {
                task = s.optString("task_ref", "");
            }
            if (!task.isEmpty() && !"null".equals(task)) {
                extra.append(" · ").append(task);
            }
            if (subagents == 0 && bgTasks == 0) {
                String platform = s.optString("platform_label", s.optString("platform", ""));
                if (!platform.isEmpty() && !"null".equals(platform)) {
                    extra.append(" · ").append(platform);
                }
            }
        }

        if (extra.length() > 0) {
            TextView extraView = Ui.oneLine(Ui.label(a, extra.toString(), 12.5f,
                    !error.isEmpty() ? Ui.danger(a) : ZhihuReviewCardView.zhihuMuted(a), false));
            line2.addView(extraView, Ui.lp(0, Ui.WRAP, 1f));
        } else {
            line2.addView(new View(a), Ui.lp(0, 1, 1f));
        }

        View unreadBadge = buildSessionUnreadBadge(pendingApprovals, unseen, boardState, doneUnread);
        if (unreadBadge != null) {
            line2.addView(unreadBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        }
        row.addView(line2, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 5, 0, 0));

        Ui.clickable(row, v -> a.startActivity(RunActivity.intent(a, sessionId, title)));
        ActionSheet.bindLongPress(row, () -> SessionMenu.show(a, s, null, true, () -> load(true), () -> load(true)));
        return row;
    }

    private View buildSessionUnreadBadge(int pendingApprovals, String unseen, String boardState, boolean doneUnread) {
        if (pendingApprovals > 0) {
            TextView pill = Ui.label(a, UnreadBadges.cap(pendingApprovals), 10.5f, Color.WHITE, true);
            pill.setGravity(Gravity.CENTER);
            pill.setMinWidth(Ui.dp(a, 18));
            pill.setMinHeight(Ui.dp(a, 18));
            pill.setPadding(Ui.dp(a, 5.5f), 0, Ui.dp(a, 5.5f), 0);
            pill.setBackground(Ui.rounded(COLOR_BADGE_RED, 0, a, 999));
            return pill;
        }
        if ("error".equals(unseen) || "error".equals(boardState)) {
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_msg_badge_error),
                    10f, Color.WHITE, true));
            pill.setBackground(Ui.rounded(COLOR_BADGE_RED, 0, a, 999));
            pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 2), Ui.dp(a, 6.5f), Ui.dp(a, 2));
            return pill;
        }
        if ("waiting".equals(unseen) || "waiting".equals(boardState)) {
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_msg_badge_waiting),
                    10f, Color.WHITE, true));
            pill.setBackground(Ui.rounded(COLOR_WAIT_AMBER, 0, a, 999));
            pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 2), Ui.dp(a, 6.5f), Ui.dp(a, 2));
            return pill;
        }
        if (!unseen.isEmpty() || doneUnread) {
            LinearLayout wrap = Ui.row(a);
            wrap.setGravity(Gravity.CENTER_VERTICAL);
            View dot = new View(a);
            GradientDrawable d = new GradientDrawable();
            d.setShape(GradientDrawable.OVAL);
            d.setColor(COLOR_BADGE_RED);
            dot.setBackground(d);
            int size = Ui.dp(a, 8);
            wrap.addView(dot, Ui.margins(a, size, size, 0, 0, 4, 0));

            int redFg = Ui.isDark(a) ? 0xFFF87171 : COLOR_BADGE_RED;
            int redBg = ColorUtils.setAlphaComponent(COLOR_BADGE_RED, Ui.isDark(a) ? 44 : 22);
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_msg_badge_unread),
                    10f, redFg, true));
            pill.setBackground(Ui.rounded(redBg, 0, a, 999));
            pill.setPadding(Ui.dp(a, 5.5f), Ui.dp(a, 1.5f), Ui.dp(a, 5.5f), Ui.dp(a, 1.5f));
            wrap.addView(pill, Ui.lp(Ui.WRAP, Ui.WRAP));
            return wrap;
        }
        return null;
    }

    // --------------------------------------------------------- Helpers

    private View insetDivider(int startDp) {
        View line = Ui.divider(a);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(Ui.MATCH, Math.max(1, Ui.dp(a, 1) / 2));
        lp.setMarginStart(Ui.dp(a, startDp));
        line.setLayoutParams(lp);
        return line;
    }

    private static String platformInitial(JSONObject s, String fallbackTitle) {
        String p = s.optString("platform_label", s.optString("platform", "")).trim();
        if (p.isEmpty()) p = fallbackTitle == null ? "" : fallbackTitle.trim();
        if (p.isEmpty()) return "A";
        return p.substring(0, 1).toUpperCase(Locale.ROOT);
    }

    private static String buildSessionMeta(JSONObject s) {
        StringBuilder meta = new StringBuilder();
        String platform = s.optString("platform_label", s.optString("platform", ""));
        if (!platform.isEmpty() && !"null".equals(platform)) meta.append(platform);
        String model = s.optString("model", "");
        if (!model.isEmpty() && !"null".equals(model)) {
            if (meta.length() > 0) meta.append(" · ");
            meta.append(model);
        }
        String task;
        JSONObject taskObj = s.optJSONObject("task_ref");
        if (taskObj != null) {
            task = taskObj.optString("uid", taskObj.optString("title", ""));
        } else {
            task = s.optString("task_ref", "");
        }
        if (!task.isEmpty() && !"null".equals(task)) {
            if (meta.length() > 0) meta.append(" · ");
            meta.append(task);
        }
        return meta.toString();
    }

    private String formatBannerTitle(int bannerRes, int fallbackLabelRes, String itemTitle) {
        String cleanTitle = itemTitle == null ? "" : itemTitle.trim();
        String raw = a.getString(bannerRes);
        if (raw.contains("%1$s") || raw.contains("%s")) {
            return a.getString(bannerRes, cleanTitle);
        }
        String prefix = raw.contains("%") ? a.getString(fallbackLabelRes) : raw;
        return cleanTitle.isEmpty() ? prefix : (prefix + " · " + cleanTitle);
    }

    private String formatBannerSub(int subRes, int count) {
        String raw = a.getString(subRes);
        if (raw.contains("%1$d") || raw.contains("%d")) {
            return a.getString(subRes, count);
        }
        if (raw.contains("%1$s") || raw.contains("%s")) {
            return a.getString(subRes, String.valueOf(count));
        }
        return raw;
    }

    private String formatSessionsHeader(int active, int total) {
        try {
            return a.getString(R.string.simple_msg_sessions_header, active, total);
        } catch (RuntimeException ignored) {
            return a.getString(R.string.runs_summary, active, total);
        }
    }
}
