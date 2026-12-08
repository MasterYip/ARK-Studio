/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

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
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;

/**
 * Simple Mode Tab 3 — Zhihu-style Messages & Sessions hub (T-0273 R13):
 * top 3-column shortcut bar ({@code 评论回复 / @我的 / 等待回答}), active waiting/error direct-jump
 * rows, and the live agent conversation list with inline unread badges.
 */
final class SimpleMessagesPage extends ShellActivity.Page {

    private static final class Payload {
        final JSONObject runs;
        final JSONObject board;

        Payload(JSONObject runs, JSONObject board) {
            this.runs = runs;
            this.board = board;
        }
    }

    private static final int SESSION_PAGE_SIZE = 15;
    private JSONObject lastRuns;
    private JSONObject lastBoard;
    private JSONObject lastRenderedRunsRef;
    private JSONObject lastRenderedBoardRef;
    private long lastRenderedReadVer = -1L;
    private boolean lastRenderedAllProjects = false;
    private UnreadBadges.SessionBadge lastRenderedSessionsBadge;
    private UnreadBadges.AssistantBadge lastRenderedAssistantBadge;
    private View assistantShortcutDot;
    private long seenLocalReadVersion = -1L;
    private boolean forceFreshBoardOnce = false;
    private volatile int streamGeneration = 0;
    private String lastRenderSignature = "";
    private LinearLayout activeListSurface;
    private TextView loadMoreSessionsBtn;
    private List<JSONObject> paginatedSessions = Collections.emptyList();
    private SimpleFeedModel.MessageQueues paginatedQueues = SimpleFeedModel.MessageQueues.EMPTY;
    private int renderedSessionCount = 0;

    SimpleMessagesPage(ShellActivity activity) {
        super(activity);
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        scroll.setClipToPadding(false);
        content.setPadding(0, 0, 0, Ui.dp(a, 32));
        scroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
            if (sy > osy && renderedSessionCount < paginatedSessions.size() && activeListSurface != null) {
                int maxScroll = Math.max(0, content.getHeight() - scroll.getHeight());
                if (maxScroll - sy <= Ui.dp(a, 180)) {
                    appendNextSessionPage();
                }
            }
        });
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.simple_nav_sessions);
    }

    @Override
    long periodMs() {
        return 8000;
    }

    @Override
    void invalidate() {
        super.invalidate();
        streamGeneration++;
        lastRuns = null;
        lastBoard = null;
        lastRenderedRunsRef = null;
        lastRenderedBoardRef = null;
        lastRenderedReadVer = -1L;
        lastRenderedSessionsBadge = null;
        lastRenderedAssistantBadge = null;
        assistantShortcutDot = null;
        lastRenderSignature = "";
        renderedSessionCount = 0;
    }

    @Override
    boolean shouldReloadOnShow() {
        return forceFreshBoardOnce || super.shouldReloadOnShow();
    }

    @Override
    void show() {
        long curReadVer = SimpleFeedCache.localReadVersion();
        if (seenLocalReadVersion != curReadVer) {
            seenLocalReadVersion = curReadVer;
            SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(a.session);
            if (snap != null && snap.board != null) {
                lastBoard = snap.board;
            }
            forceFreshBoardOnce = true;
        }
        if (loaded && (lastRuns != null || lastBoard != null)) {
            boolean allProj = UiModeStore.isAllProjectsScope(a, a.session);
            UnreadBadges.SessionBadge sessBadge = BadgeStore.get().sessions();
            UnreadBadges.AssistantBadge asstBadge = BadgeStore.get().assistant();
            boolean unchanged = content.getChildCount() > 0
                    && lastRuns == lastRenderedRunsRef
                    && lastBoard == lastRenderedBoardRef
                    && curReadVer == lastRenderedReadVer
                    && allProj == lastRenderedAllProjects
                    && java.util.Objects.equals(sessBadge, lastRenderedSessionsBadge)
                    && java.util.Objects.equals(asstBadge, lastRenderedAssistantBadge);
            if (!unchanged) {
                render(lastRuns, lastBoard, false);
            }
        }
        super.show();
    }

    void refreshFromScope() {
        lastRenderSignature = "";
        if (loaded && (lastRuns != null || lastBoard != null)) {
            render(lastRuns, lastBoard, false);
        }
    }

    @Override
    void loading() {
        SimpleFeedCache.init(a);
        SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(a.session);
        boolean allProjects = UiModeStore.isAllProjectsScope(a, a.session);
        JSONObject warmRuns = allProjects
                ? SimpleFeedCache.peekAllRunsFast(a.session)
                : SimpleFeedCache.peekRunsFast(a.session);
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
        final boolean allProjects = UiModeStore.isAllProjectsScope(a, snapSession);
        if (!user && !loaded) {
            SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(snapSession);
            JSONObject warmRuns = allProjects
                    ? SimpleFeedCache.peekAllRunsFast(snapSession)
                    : SimpleFeedCache.peekRunsFast(snapSession);
            JSONObject warmBoard = snap != null ? snap.board : null;
            if (warmRuns != null || warmBoard != null) {
                lastRuns = warmRuns;
                lastBoard = warmBoard;
                render(warmRuns, warmBoard, true);
            }
        }
        final boolean silentRefresh = !user && (loaded || lastRuns != null || lastBoard != null);
        final boolean requestFreshBoard = user || forceFreshBoardOnce;
        forceFreshBoardOnce = false;
        final int myStreamGen = ++streamGeneration;
        fetch(() -> {
            final ArkClient bounded = api.copyWithTimeouts(5000, 9000);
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
                    // Never nest SimpleFeedCache.fetchParallel() inside SimpleFeedCache.submit()
                    // (same fixed 8-thread pool -> starvation deadlock when pool is busy).
                    JSONObject b = bounded.get(requestFreshBoard ? "/api/me/board?fresh=1" : "/api/me/board");
                    if (b != null) SimpleFeedCache.saveBoard(bounded, snapSession, b);
                    return b;
                } catch (ApiException error) {
                    if (error.isSignedOut()) throw error;
                    return null;
                }
            });

            JSONObject runs;
            JSONObject board;
            if (allProjects) {
                Future<JSONObject> projectsFut = SimpleFeedCache.submit(() -> {
                    try {
                        return bounded.copyWithTimeouts(3500, 6000).get("/api/projects");
                    } catch (ApiException error) {
                        if (error.isSignedOut()) throw error;
                        return null;
                    }
                });
                // Use warm cached board immediately to know priority projects without blocking on /api/me/board
                SimpleFeedCache.Snapshot warmSnap = SimpleFeedCache.peekFast(snapSession);
                JSONObject seedBoard = warmSnap != null && warmSnap.board != null ? warmSnap.board : lastBoard;
                JSONObject projectsRes = awaitOptional(projectsFut);
                // Only emit incremental partial updates on true cold start (no sessions visible yet);
                // when warm sessions are already displayed, never replace them with a partial subset!
                JSONArray warmSessionsArr = lastRuns == null ? null : lastRuns.optJSONArray("sessions");
                final boolean hasWarmSessions = warmSessionsArr != null && warmSessionsArr.length() > 0;
                PartialRunsCallback partialCb = hasWarmSessions ? null : partial -> {
                    if (myStreamGen != streamGeneration || a.isFinishing() || a.isDestroyed()) return;
                    a.runOnUiThread(() -> {
                        if (myStreamGen != streamGeneration || a.isFinishing() || a.isDestroyed()) return;
                        lastRuns = partial;
                        render(lastRuns, lastBoard != null ? lastBoard : seedBoard, false);
                    });
                };
                runs = fetchAllProjectSessionsStreaming(bounded, snapSession, projectsRes, seedBoard, partialCb);
                board = awaitOptional(boardFut);
                if (board == null) {
                    SimpleFeedCache.Snapshot cachedSnap = SimpleFeedCache.peek(snapSession);
                    board = cachedSnap != null ? cachedSnap.board : lastBoard;
                }
                appendBoardSessions(runs, board);
                JSONObject convs = awaitOptional(convsFut);
                if (convs != null) {
                    runs.put("conversations", convs.optJSONArray("conversations"));
                }
                SimpleFeedCache.saveAllRuns(snapSession, runs);
            } else {
                Future<JSONObject> sessionsFut = SimpleFeedCache.submit(() -> bounded.get("/api/agent-sessions"));
                runs = awaitRequired(sessionsFut);
                JSONObject convs = awaitOptional(convsFut);
                if (convs != null) {
                    runs.put("conversations", convs.optJSONArray("conversations"));
                }
                SimpleFeedCache.saveRuns(snapSession, runs);

                board = awaitOptional(boardFut);
                if (board == null) {
                    SimpleFeedCache.Snapshot cachedSnap = SimpleFeedCache.peek(snapSession);
                    board = cachedSnap != null ? cachedSnap.board : lastBoard;
                }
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
        }, !silentRefresh, user);
    }

    private static final int MAX_ALL_PROJECT_SESSION_FANOUT = 16;

    private interface PartialRunsCallback {
        void onPartial(JSONObject partialRuns);
    }

    /**
     * Streams {@code /api/agent-sessions} across all non-archived projects in parallel, prioritizing
     * the current working project and board-active projects first and emitting incremental snapshots
     * as projects respond so the UI never waits on the slowest project.
     */
    private static JSONObject fetchAllProjectSessionsStreaming(
            ArkClient bounded,
            AccountSession snapSession,
            JSONObject projectsRes,
            JSONObject board,
            PartialRunsCallback onPartial) throws Exception {
        Map<String, String> projectNames = new LinkedHashMap<>();
        // 1. Prioritize active working project first
        if (snapSession != null && !snapSession.projectId.isEmpty()) {
            projectNames.put(snapSession.projectId,
                    snapSession.projectName.isEmpty() ? snapSession.projectId : snapSession.projectName);
        }
        // 2. Projects with active board items next
        if (board != null) {
            JSONArray bp = board.optJSONArray("projects");
            for (int i = 0; bp != null && i < bp.length(); i++) {
                JSONObject p = bp.optJSONObject(i);
                if (p == null) continue;
                String id = p.optString("id", "").trim();
                String name = p.optString("name", "").trim();
                if (!id.isEmpty() && !projectNames.containsKey(id)) {
                    projectNames.put(id, name.isEmpty() ? id : name);
                }
            }
        }
        // 3. Remaining accessible non-archived projects
        if (projectsRes != null) {
            JSONArray ap = projectsRes.optJSONArray("projects");
            for (int i = 0; ap != null && i < ap.length(); i++) {
                JSONObject p = ap.optJSONObject(i);
                if (p == null || p.optBoolean("archived", false)) continue;
                String id = p.optString("id", "").trim();
                String name = p.optString("name", "").trim();
                if (!id.isEmpty() && !projectNames.containsKey(id)) {
                    projectNames.put(id, name.isEmpty() ? id : name);
                }
            }
        }
        for (SimpleFeedModel.ProjectOption opt : SimpleFeedCache.knownProjects(snapSession)) {
            if (opt != null && !opt.id.isEmpty() && !projectNames.containsKey(opt.id)) {
                projectNames.put(opt.id, opt.name.isEmpty() ? opt.id : opt.name);
            }
        }

        List<Map.Entry<String, String>> targets = new ArrayList<>(projectNames.entrySet());
        if (targets.size() > MAX_ALL_PROJECT_SESSION_FANOUT) {
            targets = targets.subList(0, MAX_ALL_PROJECT_SESSION_FANOUT);
        }

        final ArkClient fastClient = bounded.copyWithTimeouts(3200, 6000);
        final Map<String, JSONObject> byId = new LinkedHashMap<>();
        final java.util.concurrent.LinkedBlockingQueue<JSONObject> doneQueue =
                new java.util.concurrent.LinkedBlockingQueue<>();
        final java.util.concurrent.atomic.AtomicReference<ApiException> signedOutErr =
                new java.util.concurrent.atomic.AtomicReference<>();
        final JSONObject EMPTY_MARKER = new JSONObject();

        List<Future<?>> pendingTasks = new ArrayList<>(targets.size());
        for (final Map.Entry<String, String> entry : targets) {
            final String pid = entry.getKey();
            final String pname = entry.getValue();
            pendingTasks.add(SimpleFeedCache.submitBackground(() -> {
                try {
                    JSONObject res = fastClient.forProject(pid).get("/api/agent-sessions");
                    if (res != null) {
                        res.put("_project_id", pid);
                        res.put("_project_name", pname);
                        doneQueue.offer(res);
                    } else {
                        doneQueue.offer(EMPTY_MARKER);
                    }
                } catch (ApiException err) {
                    if (err.isSignedOut()) signedOutErr.compareAndSet(null, err);
                    doneQueue.offer(EMPTY_MARKER);
                } catch (Exception err) {
                    doneQueue.offer(EMPTY_MARKER);
                }
                return null;
            }));
        }

        long lastEmitMs = 0L;
        final long deadlineNs = System.nanoTime() + java.util.concurrent.TimeUnit.SECONDS.toNanos(10);
        try {
            for (int completed = 0; completed < targets.size(); completed++) {
                long remMs = java.util.concurrent.TimeUnit.NANOSECONDS.toMillis(deadlineNs - System.nanoTime());
                if (remMs <= 0L) break;
                JSONObject res = doneQueue.poll(remMs, java.util.concurrent.TimeUnit.MILLISECONDS);
                if (signedOutErr.get() != null) throw signedOutErr.get();
                if (res == null) break;
                if (res == EMPTY_MARKER) continue;
                String pid = res.optString("_project_id", "");
                String pname = res.optString("_project_name", "");
                JSONArray arr = res.optJSONArray("sessions");
                boolean added = false;
                for (int i = 0; arr != null && i < arr.length(); i++) {
                    JSONObject s = arr.optJSONObject(i);
                    if (s == null) continue;
                    String sid = s.optString("id", "").trim();
                    if (sid.isEmpty() || byId.containsKey(sid)) continue;
                    JSONObject copy = new JSONObject(s.toString());
                    if (!pid.isEmpty()) copy.put("_project_id", pid);
                    if (!pname.isEmpty()) copy.put("_project_name", pname);
                    byId.put(sid, copy);
                    added = true;
                }
                long now = System.currentTimeMillis();
                if (added && onPartial != null && (lastEmitMs == 0L || now - lastEmitMs >= 350L)) {
                    lastEmitMs = now;
                    JSONArray snapArr = new JSONArray();
                    for (JSONObject s : byId.values()) snapArr.put(s);
                    JSONObject snap = new JSONObject().put("sessions", snapArr).put("_all_projects", true);
                    onPartial.onPartial(snap);
                }
            }
        } finally {
            for (Future<?> f : pendingTasks) {
                if (!f.isDone()) f.cancel(true);
            }
        }

        JSONArray mergedArr = new JSONArray();
        for (JSONObject s : byId.values()) mergedArr.put(s);
        JSONObject out = new JSONObject()
                .put("sessions", mergedArr)
                .put("_all_projects", true);
        appendBoardSessions(out, board);
        return out;
    }

    private static void appendBoardSessions(JSONObject runs, JSONObject board) {
        if (runs == null || board == null) return;
        JSONArray existingArr = runs.optJSONArray("sessions");
        if (existingArr == null) existingArr = new JSONArray();
        java.util.Set<String> seen = new java.util.HashSet<>();
        for (int i = 0; i < existingArr.length(); i++) {
            JSONObject s = existingArr.optJSONObject(i);
            if (s != null) seen.add(s.optString("id", "").trim());
        }
        JSONArray bp = board.optJSONArray("projects");
        for (int i = 0; bp != null && i < bp.length(); i++) {
            JSONObject p = bp.optJSONObject(i);
            if (p == null) continue;
            String pid = p.optString("id", "").trim();
            String pname = p.optString("name", pid).trim();
            JSONObject groups = p.optJSONObject("groups");
            JSONArray bs = groups == null ? null : groups.optJSONArray("session");
            for (int j = 0; bs != null && j < bs.length(); j++) {
                JSONObject item = bs.optJSONObject(j);
                if (item == null) continue;
                String sid = item.optString("id", "").trim();
                if (sid.isEmpty() || !seen.add(sid)) continue;
                try {
                    JSONObject stub = new JSONObject();
                    stub.put("id", sid);
                    stub.put("title", item.optString("title", sid));
                    stub.put("status", item.optString("state", "waiting"));
                    stub.put("last_activity_at", item.optString("at", ""));
                    stub.put("platform", item.optString("platform", ""));
                    stub.put("task_ref", item.optString("task_ref", ""));
                    stub.put("error", item.optString("reason", ""));
                    if (!pid.isEmpty()) stub.put("_project_id", pid);
                    if (!pname.isEmpty()) stub.put("_project_name", pname);
                    existingArr.put(stub);
                } catch (Exception ignored) {}
            }
        }
        try { runs.put("sessions", existingArr); } catch (Exception ignored) {}
    }

    private static JSONObject awaitRequired(Future<JSONObject> fut) throws Exception {
        try {
            return fut.get(20, java.util.concurrent.TimeUnit.SECONDS);
        } catch (java.util.concurrent.TimeoutException e) {
            fut.cancel(true);
            throw new ApiException(0, ApiException.NETWORK, "Request timed out", 0, e);
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof Exception) throw (Exception) cause;
            throw e;
        }
    }

    private static JSONObject awaitOptional(Future<JSONObject> fut) throws Exception {
        try {
            return fut.get(15, java.util.concurrent.TimeUnit.SECONDS);
        } catch (java.util.concurrent.TimeoutException e) {
            fut.cancel(true);
            return null;
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw (ApiException) cause;
            }
            return null;
        }
    }

    private void render(JSONObject runs, JSONObject board, boolean markRendered) {
        SimpleFeedModel.MessageQueues parsed = SimpleFeedModel.parseMessageQueues(board);
        SimpleFeedModel.MessageQueues queues = parsed != null ? parsed : SimpleFeedModel.MessageQueues.EMPTY;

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
        List<JSONObject> conversations = runs != null
                ? SessionThread.objects(runs.optJSONArray("conversations"))
                : Collections.emptyList();

        boolean allProjects = UiModeStore.isAllProjectsScope(a, a.session);
        lastRenderedRunsRef = runs;
        lastRenderedBoardRef = board;
        lastRenderedReadVer = SimpleFeedCache.localReadVersion();
        lastRenderedAllProjects = allProjects;
        lastRenderedSessionsBadge = BadgeStore.get().sessions();
        lastRenderedAssistantBadge = BadgeStore.get().assistant();

        String nextSig = computeRenderSignature(runs != null, allProjects, queues, visibleSessions, conversations);
        if (nextSig.equals(lastRenderSignature) && content.getChildCount() > 0) {
            a.applyBadges();
            if (markRendered) {
                rendered();
            }
            return;
        }
        lastRenderSignature = nextSig;

        final int prevScrollY = scroll.getScrollY();
        final int targetSessionCount = Math.max(SESSION_PAGE_SIZE, renderedSessionCount);

        content.removeAllViews();
        scroll.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        content.setPadding(0, 0, 0, Ui.dp(a, 32));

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

        listSurface.addView(buildSessionsHeader(activeCount, visibleSessions.size()), Ui.lp(Ui.MATCH, Ui.WRAP));
        listSurface.addView(Ui.divider(a));

        activeListSurface = listSurface;
        loadMoreSessionsBtn = null;
        paginatedSessions = visibleSessions;
        paginatedQueues = queues;
        renderedSessionCount = 0;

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
            appendSessionsUpTo(targetSessionCount);
        }
        content.addView(listSurface, Ui.lp(Ui.MATCH, Ui.WRAP));

        // 4. External agent conversations if present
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

        if (prevScrollY > 0) {
            scroll.post(() -> scroll.scrollTo(0, prevScrollY));
        }
        a.applyBadges();
        if (markRendered) {
            rendered();
        }
    }

    private String computeRenderSignature(
            boolean hasRuns,
            boolean allProjects,
            SimpleFeedModel.MessageQueues queues,
            List<JSONObject> visibleSessions,
            List<JSONObject> conversations) {
        StringBuilder sb = new StringBuilder(512);
        sb.append(hasRuns ? '1' : '0').append('|')
                .append(allProjects ? "ALL" : (a.session == null ? "" : a.session.projectId)).append('|')
                .append(queues.unreadReplyCount()).append(',')
                .append(queues.unreadMentionCount()).append(',')
                .append(queues.waitingCount()).append(',')
                .append(queues.errors.size()).append('|');
        for (SimpleFeedModel.MessageItem it : queues.waiting) {
            sb.append('W').append(it.key).append(':').append(it.updatedAt).append(';');
        }
        for (SimpleFeedModel.MessageItem it : queues.errors) {
            sb.append('E').append(it.key).append(':').append(it.updatedAt).append(';');
        }
        sb.append('|').append(visibleSessions.size()).append('|');
        BadgeStore store = BadgeStore.get();
        int cap = Math.min(visibleSessions.size(), Math.max(SESSION_PAGE_SIZE, renderedSessionCount) + 5);
        for (int i = 0; i < cap; i++) {
            JSONObject s = visibleSessions.get(i);
            String sid = s.optString("id", "");
            sb.append(sid).append(',')
                    .append(Transcript.shownStatus(s)).append(',')
                    .append(s.optString("title", "")).append(',')
                    .append(s.optString("last_activity_at", "")).append(',')
                    .append(s.optString("_project_id", "")).append(',')
                    .append(store.sessionUnseen(sid)).append(',')
                    .append(queues.unseenDoneSessionIds.contains(sid) ? '1' : '0').append(',')
                    .append(queues.sessionBoardState.getOrDefault(sid, "")).append(';');
        }
        sb.append('|').append(conversations.size());
        for (JSONObject c : conversations) {
            sb.append(',').append(c.optString("target", "")).append(':').append(c.optString("last_at", ""));
        }
        sb.append("|asst:").append(store.assistant().state.name());
        return sb.toString();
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
                () -> openCategory(SimpleFeedModel.MSG_CATEGORY_REPLY, queues)),
                Ui.lp(0, Ui.WRAP, 1f));

        bar.addView(buildShortcutTile(
                R.drawable.ic_zhihu_at,
                a.getString(R.string.simple_msg_mentions),
                queues.unreadMentionCount(),
                () -> openCategory(SimpleFeedModel.MSG_CATEGORY_MENTION, queues)),
                Ui.lp(0, Ui.WRAP, 1f));

        bar.addView(buildShortcutTile(
                R.drawable.ic_zhihu_waiting,
                a.getString(R.string.simple_msg_waiting),
                queues.waitingCount(),
                () -> onTapWaitingShortcut(queues)),
                Ui.lp(0, Ui.WRAP, 1f));

        bar.addView(buildAssistantShortcutTile(
                R.drawable.ic_web_bulb,
                a.getString(R.string.simple_msg_assistant),
                BadgeStore.get().assistant(),
                () -> a.startActivity(new Intent(a, AssistantActivity.class))),
                Ui.lp(0, Ui.WRAP, 1f));

        return bar;
    }

    /** Updates the ARK Assistant shortcut unread/error dot in-place in 0ms when BadgeStore changes. */
    void syncAssistantDot(UnreadBadges.AssistantBadge badge) {
        lastRenderedAssistantBadge = badge;
        applyAssistantDotView(assistantShortcutDot, badge);
    }

    private View buildAssistantShortcutTile(
            int iconRes, String label, UnreadBadges.AssistantBadge badge, Runnable onClick) {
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

        View dot = new View(a);
        FrameLayout.LayoutParams dLp = new FrameLayout.LayoutParams(
                Ui.dp(a, 10), Ui.dp(a, 10), Gravity.TOP | Gravity.END);
        dLp.setMargins(0, Ui.dp(a, 1), Ui.dp(a, 8), 0);
        iconWrap.addView(dot, dLp);
        assistantShortcutDot = dot;
        applyAssistantDotView(dot, badge);

        tile.addView(iconWrap, Ui.lp(Ui.dp(a, 48), Ui.dp(a, 34)));

        TextView text = Ui.oneLine(Ui.mediumLabel(a, label, 12.5f, ZhihuReviewCardView.zhihuTitle(a)));
        text.setGravity(Gravity.CENTER);
        tile.addView(text, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 5, 0, 0));

        Ui.clickable(tile, v -> {
            if (onClick != null) onClick.run();
        });
        return tile;
    }

    private void applyAssistantDotView(View dot, UnreadBadges.AssistantBadge badge) {
        if (dot == null) return;
        if (badge == null || !badge.hasDot()) {
            dot.setVisibility(View.GONE);
            return;
        }
        GradientDrawable bg = new GradientDrawable();
        bg.setShape(GradientDrawable.OVAL);
        bg.setColor(badge.isError() ? Ui.semErrorSolid(a) : Ui.semUnreadSolid(a));
        bg.setStroke(Ui.dp(a, 1.5f), ZhihuReviewCardView.zhihuSurface(a));
        dot.setBackground(bg);
        dot.setContentDescription(a.getString(
                badge.isError() ? R.string.assistant_badge_error : R.string.assistant_badge_unread));
        dot.setVisibility(View.VISIBLE);
    }

    private void appendNextSessionPage() {
        appendSessionsUpTo(renderedSessionCount + SESSION_PAGE_SIZE);
    }

    private void appendSessionsUpTo(int targetCount) {
        if (activeListSurface == null || paginatedSessions == null) return;
        if (loadMoreSessionsBtn != null) {
            activeListSurface.removeView(loadMoreSessionsBtn);
            loadMoreSessionsBtn = null;
        }
        int start = renderedSessionCount;
        int end = Math.min(paginatedSessions.size(), Math.max(start, targetCount));
        for (int i = start; i < end; i++) {
            if (i > 0) {
                activeListSurface.addView(insetDivider(14));
            }
            activeListSurface.addView(buildSessionRow(paginatedSessions.get(i), paginatedQueues),
                    Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        renderedSessionCount = end;
        int remaining = paginatedSessions.size() - renderedSessionCount;
        if (remaining > 0) {
            TextView more = Ui.mediumLabel(a,
                    a.getString(R.string.simple_msg_load_more_sessions, remaining),
                    13f, ZhihuReviewCardView.zhihuBlue(a));
            more.setGravity(Gravity.CENTER);
            more.setPadding(Ui.dp(a, 14), Ui.dp(a, 13), Ui.dp(a, 14), Ui.dp(a, 13));
            Ui.clickable(more, v -> appendNextSessionPage());
            activeListSurface.addView(more, Ui.lp(Ui.MATCH, Ui.WRAP));
            loadMoreSessionsBtn = more;
        }
    }

    /** Broom action next to refresh: marks all unread replies, mentions, and done sessions read. */
    void markAllRead() {
        SimpleFeedModel.MessageQueues queues = SimpleFeedModel.parseMessageQueues(lastBoard);
        java.util.Map<String, java.util.LinkedHashSet<String>> keysByProject = new java.util.LinkedHashMap<>();
        java.util.LinkedHashSet<String> seenSessionIds = new java.util.LinkedHashSet<>();

        for (SimpleFeedModel.MessageItem it : queues.replies) {
            collectMarkReadKey(keysByProject, it);
        }
        for (SimpleFeedModel.MessageItem it : queues.mentions) {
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

        // Optimistically update local board JSON, SWR cache & BadgeStore so red bubbles vanish in 0ms
        SimpleFeedCache.mutateBoardRepliesRead(lastBoard, "", null, null, true);
        SimpleFeedCache.markAllBoardMessagesRead(a.session);
        BadgeStore.get().markAssistantUnreadRead(a.session);
        seenLocalReadVersion = SimpleFeedCache.localReadVersion();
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
                    org.json.JSONArray itemsArr = new org.json.JSONArray();
                    org.json.JSONArray openedArr = new org.json.JSONArray();
                    for (String k : entry.getValue()) {
                        if (!SimpleFeedCache.isValidNeedsKey(k)) continue;
                        itemsArr.put(k);
                        if (!SimpleFeedCache.isReplyNeedsKey(k)) openedArr.put(k);
                    }
                    if (itemsArr.length() == 0) continue;
                    JSONObject body = new JSONObject().put("items", itemsArr);
                    if (openedArr.length() > 0) body.put("opened", openedArr);
                    ArkClient scoped = entry.getKey().isEmpty() ? client : client.forProject(entry.getKey());
                    scoped.post("/api/needs/seen", body);
                } catch (Exception ignored) {}
            }
            if (!seenSessionIds.isEmpty()) {
                try {
                    org.json.JSONArray arr = new org.json.JSONArray();
                    for (String sid : seenSessionIds) arr.put(sid);
                    client.post("/api/agent-sessions/notices", new JSONObject().put("seen", arr));
                } catch (Exception ignored) {}
            }
            ArkClient.clearReadCache();
            SimpleFeedCache.markStale();
            BadgeStore.get().invalidate();
            BadgeStore.get().refresh(snapSession, client, true);
            return null;
        });
    }

    private static void collectMarkReadKey(
            java.util.Map<String, java.util.LinkedHashSet<String>> keysByProject,
            SimpleFeedModel.MessageItem it) {
        List<String> keys = SimpleFeedCache.validMessageSeenKeys(it);
        if (keys.isEmpty()) return;
        String pid = safe(it.projectId);
        keysByProject.computeIfAbsent(pid, k -> new java.util.LinkedHashSet<>()).addAll(keys);
    }

    private void openCategory(String category, SimpleFeedModel.MessageQueues queues) {
        SimpleMessageCategoryActivity.preload(a.session, lastBoard, queues);
        a.startActivity(SimpleMessageCategoryActivity.intent(a, category));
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
        openCategory(SimpleFeedModel.MSG_CATEGORY_WAITING, queues);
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
            TextView badge = Ui.label(a, UnreadBadges.cap(badgeCount), 10f, Ui.semOnUnread(a), true);
            badge.setGravity(Gravity.CENTER);
            badge.setSingleLine(true);
            badge.setMinWidth(Ui.dp(a, 17));
            badge.setMinHeight(Ui.dp(a, 17));
            badge.setPadding(Ui.dp(a, 4.5f), 0, Ui.dp(a, 4.5f), 0);
            GradientDrawable bg = new GradientDrawable();
            bg.setColor(Ui.semUnreadSolid(a));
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
                    CharSequence sub = !item.body.isEmpty()
                            ? MarkdownView.spannedSingleLinePreview(a, item.body)
                            : formatBannerSub(R.string.simple_msg_waiting_sub, 1);
                    int pillFg = Ui.semWarn(a);
                    int pillBg = Ui.semWarnBg(a);
                    View waitRow = buildHighlightRow(
                            buildIconCircle(Ui.semWarnSolid(a), R.drawable.ic_zhihu_waiting, 20),
                            title,
                            sub,
                            ZhihuReviewCardView.zhihuMuted(a),
                            Fmt.ago(a, item.updatedAt),
                            a.getString(R.string.simple_msg_badge_waiting),
                            pillFg,
                            pillBg,
                            () -> openHighlightedItem(item));
                    NodeMenu.attachFeedItem(a, waitRow, item.toFeedItem(),
                            () -> openHighlightedItem(item), () -> load(true));
                    host.addView(waitRow, Ui.lp(Ui.MATCH, Ui.WRAP));
                }
            } else {
                host.addView(insetDivider(16));
                String sub = formatBannerSub(R.string.simple_msg_waiting_sub, waiting.size());
                host.addView(buildHighlightRow(
                        buildIconCircle(Ui.semWarnSolid(a), R.drawable.ic_zhihu_waiting, 20),
                        a.getString(R.string.simple_msg_waiting),
                        sub,
                        ZhihuReviewCardView.zhihuMuted(a),
                        Fmt.ago(a, waiting.get(0).updatedAt),
                        UnreadBadges.cap(waiting.size()),
                        Ui.semOnUnread(a),
                        Ui.semUnreadSolid(a),
                        () -> openCategory(SimpleFeedModel.MSG_CATEGORY_WAITING, queues)),
                        Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        }

        // Error rows: ONLY when non-empty; up to 2 direct rows, or 1 grouped row if >2
        if (!errors.isEmpty()) {
            if (errors.size() <= 2) {
                for (SimpleFeedModel.MessageItem item : errors) {
                    host.addView(insetDivider(16));
                    String title = formatBannerTitle(R.string.simple_msg_error_banner, R.string.simple_msg_errors, item.title);
                    CharSequence sub = !item.body.isEmpty()
                            ? MarkdownView.spannedSingleLinePreview(a, item.body)
                            : formatBannerSub(R.string.simple_msg_error_sub, 1);
                    int redFg = Ui.semError(a);
                    int redBg = Ui.semErrorBg(a);
                    View errRow = buildHighlightRow(
                            buildTextCircle(Ui.semErrorSolid(a), "!", 19f),
                            title,
                            sub,
                            Ui.semError(a),
                            Fmt.ago(a, item.updatedAt),
                            a.getString(R.string.simple_msg_badge_error),
                            redFg,
                            redBg,
                            () -> openHighlightedItem(item));
                    NodeMenu.attachFeedItem(a, errRow, item.toFeedItem(),
                            () -> openHighlightedItem(item), () -> load(true));
                    host.addView(errRow, Ui.lp(Ui.MATCH, Ui.WRAP));
                }
            } else {
                host.addView(insetDivider(16));
                String sub = formatBannerSub(R.string.simple_msg_error_sub, errors.size());
                host.addView(buildHighlightRow(
                        buildTextCircle(Ui.semErrorSolid(a), "!", 19f),
                        a.getString(R.string.simple_msg_errors),
                        sub,
                        Ui.semError(a),
                        Fmt.ago(a, errors.get(0).updatedAt),
                        UnreadBadges.cap(errors.size()),
                        Ui.semOnError(a),
                        Ui.semErrorSolid(a),
                        () -> openCategory(SimpleFeedModel.MSG_CATEGORY_ERROR, queues)),
                        Ui.lp(Ui.MATCH, Ui.WRAP));
            }
        }
    }

    private void openHighlightedItem(SimpleFeedModel.MessageItem item) {
        if (item == null) return;
        if (item.isSessionTarget()) {
            SimpleFeedPage.openSessionDirectly(a, item.projectId, item.projectName, item.sessionId, item.title);
        } else if (SimpleFeedModel.MSG_CATEGORY_REPLY.equals(item.category)
                || SimpleFeedModel.MSG_CATEGORY_MENTION.equals(item.category)) {
            a.startActivity(SimpleFeedDetailActivity.intentWithAction(a, item.toFeedItem(), "", true, item.commentId()));
        } else {
            a.startActivity(SimpleFeedDetailActivity.intent(a, item.toFeedItem()));
        }
    }

    private View buildHighlightRow(
            View leadingCircle,
            String titleText,
            CharSequence subText,
            int subColor,
            String agoText,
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
        LinearLayout titleLine = Ui.row(a);
        titleLine.setGravity(Gravity.CENTER_VERTICAL);
        TextView title = Ui.oneLine(Ui.label(a, titleText, 15f, ZhihuReviewCardView.zhihuTitle(a), true));
        titleLine.addView(title, Ui.lp(0, Ui.WRAP, 1f));
        if (agoText != null && !agoText.isEmpty()) {
            titleLine.addView(Ui.oneLine(Ui.label(a, agoText, 11f, ZhihuReviewCardView.zhihuMuted(a), false)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        center.addView(titleLine, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (subText != null && subText.length() > 0) {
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

        boolean allProjects = UiModeStore.isAllProjectsScope(a, a.session);
        String scopeLabel = allProjects
                ? a.getString(R.string.picker_all_projects) + " ▾"
                : ((a.session.projectName == null || a.session.projectName.isEmpty()
                        ? a.session.projectId : "#" + a.session.projectName) + " ▾");
        TextView scopePill = Ui.oneLine(Ui.mediumLabel(a, scopeLabel, 12f,
                ZhihuReviewCardView.zhihuBlue(a)));
        scopePill.setMaxWidth(Ui.dp(a, 132));
        scopePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
        scopePill.setPadding(Ui.dp(a, 9), Ui.dp(a, 4.5f), Ui.dp(a, 9), Ui.dp(a, 4.5f));
        Ui.clickable(scopePill, v -> a.openProjectSwitcher());
        header.addView(scopePill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));

        TextView title = Ui.oneLine(Ui.mediumLabel(a, formatSessionsHeader(active, total), 12.5f,
                ZhihuReviewCardView.zhihuMuted(a)));
        header.addView(title, Ui.lp(0, Ui.WRAP, 1f));

        SessionDialogs dialogs = new SessionDialogs(a);
        if (!a.session.isReadOnly()) {
            Runnable onLaunch = allProjects
                    ? () -> a.pickProjectThen(R.string.picker_choose_target, dialogs::launch)
                    : dialogs::launch;
            header.addView(headerPill(
                    "+ " + a.getString(R.string.session_new),
                    ZhihuReviewCardView.zhihuBlue(a),
                    ZhihuReviewCardView.zhihuBlueSoft(a),
                    true,
                    onLaunch),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        Runnable onHistory = allProjects
                ? () -> a.pickProjectThen(R.string.picker_choose_target, dialogs::history)
                : dialogs::history;
        header.addView(headerPill(
                a.getString(R.string.session_history),
                ZhihuReviewCardView.zhihuMuted(a),
                ZhihuReviewCardView.zhihuPillBg(a),
                false,
                onHistory),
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
        String status = Transcript.shownStatus(s);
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
                || "waiting".equals(status) || "waiting".equals(unseen) || "waiting".equals(boardState));
        boolean isDoneOrStandby = !isError && !isWaiting && ("done".equals(status) || "standby".equals(status));
        boolean isActive = !isError && !isWaiting && !isDoneOrStandby && Transcript.isActiveStatus(status);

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

        String ago = Fmt.updatedAgo(a, s);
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
            dotColor = Ui.semWarn(a);
            statusText = a.getString(R.string.approvals_pending, pendingApprovals);
        } else if (isError) {
            dotColor = Ui.semError(a);
            statusText = a.getString(R.string.simple_msg_badge_error);
        } else if (isWaiting) {
            dotColor = Ui.semWarn(a);
            statusText = a.getString(R.string.run_waiting);
        } else {
            dotColor = Ui.statusColor(a, status);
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
                (isError || isWaiting || isActive || isDoneOrStandby || pendingApprovals > 0)
                        ? dotColor : ZhihuReviewCardView.zhihuMuted(a)));
        line2.addView(statusView, Ui.lp(Ui.WRAP, Ui.WRAP));

        String sessProjId = s.optString("_project_id", s.optString("project_id", "")).trim();
        String sessProjName = s.optString("_project_name", "").trim();
        boolean allProjects = UiModeStore.isAllProjectsScope(a, a.session);
        boolean crossProject = !sessProjId.isEmpty() && !sessProjId.equals(a.session.projectId);

        StringBuilder extra = new StringBuilder();
        if (allProjects && !sessProjName.isEmpty()) {
            extra.append(" · #").append(sessProjName);
        }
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

        Runnable openRun = crossProject
                ? () -> SimpleFeedPage.openSessionDirectly(a, sessProjId, sessProjName, sessionId, title)
                : () -> a.startActivity(RunActivity.intent(a, sessionId, title));
        Ui.clickable(row, v -> openRun.run());
        ActionSheet.bindLongPress(row, () -> {
            if (crossProject) {
                try {
                    JSONObject projObj = new JSONObject()
                            .put("id", sessProjId)
                            .put("name", sessProjName.isEmpty() ? sessProjId : sessProjName);
                    SessionMenu.showCrossProject(a, projObj, s, openRun);
                } catch (org.json.JSONException ignored) {
                    openRun.run();
                }
            } else {
                SessionMenu.show(a, s, null, true, () -> load(true), () -> load(true));
            }
        });
        return row;
    }

    private View buildSessionUnreadBadge(int pendingApprovals, String unseen, String boardState, boolean doneUnread) {
        if (pendingApprovals > 0) {
            TextView pill = Ui.label(a, UnreadBadges.cap(pendingApprovals), 10.5f, Ui.semOnUnread(a), true);
            pill.setGravity(Gravity.CENTER);
            pill.setMinWidth(Ui.dp(a, 18));
            pill.setMinHeight(Ui.dp(a, 18));
            pill.setPadding(Ui.dp(a, 5.5f), 0, Ui.dp(a, 5.5f), 0);
            pill.setBackground(Ui.rounded(Ui.semUnreadSolid(a), 0, a, 999));
            return pill;
        }
        if ("error".equals(unseen) || "error".equals(boardState)) {
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_msg_badge_error),
                    10f, Ui.semOnError(a), true));
            pill.setBackground(Ui.rounded(Ui.semErrorSolid(a), 0, a, 999));
            pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 2), Ui.dp(a, 6.5f), Ui.dp(a, 2));
            return pill;
        }
        if ("waiting".equals(unseen) || "waiting".equals(boardState)) {
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_msg_badge_waiting),
                    10f, Ui.semOnWarn(a), true));
            pill.setBackground(Ui.rounded(Ui.semWarnSolid(a), 0, a, 999));
            pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 2), Ui.dp(a, 6.5f), Ui.dp(a, 2));
            return pill;
        }
        if (!unseen.isEmpty() || doneUnread) {
            TextView pill = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_msg_badge_unread),
                    10f, Ui.semOnUnread(a), true));
            pill.setBackground(Ui.rounded(Ui.semUnreadSolid(a), 0, a, 999));
            pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 2), Ui.dp(a, 6.5f), Ui.dp(a, 2));
            return pill;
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
