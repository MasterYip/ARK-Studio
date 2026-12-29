/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SessionFamilyModel;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;

/** Agent runs (sessions) list, refreshed while visible like the web Runs view. */
final class RunsPage extends ShellActivity.Page {
    private final Runnable reloadRun = new Runnable() { @Override public void run() { load(true); } };
    private final Set<String> expandedFamilyIds = new HashSet<>();
    static void buildFrame(BaseActivity activity) {
        activity.buildWorkspaceFrame(activity.getString(R.string.nav_runs), MobileWorkspaceBar.Workspace.EXECUTE);
        String[] routes = {WebRoutes.RUNS, WebRoutes.BOARD, WebRoutes.GPU, "#/execute/resources", WebRoutes.EDITOR};
        activity.setWorkspaceTabs(new int[]{R.string.nav_runs, R.string.nav_tasks, R.string.nav_gpu, R.string.shell_resources, R.string.web_editor},
                0, index -> WorkspaceMenu.open(activity, routes[index]));
    }

    RunsPage(ShellActivity activity) {
        super(activity);
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.nav_runs);
    }

    @Override
    long periodMs() {
        return 5000;
    }

    @Override
    void invalidate() {
        super.invalidate();
        expandedFamilyIds.clear();
    }

    @Override
    void loading() {
        SimpleFeedCache.init(a);
        JSONObject warm = SimpleFeedCache.peekRuns(a.session);
        if (warm != null) {
            render(warm);
            return;
        }
        super.loading();
    }

    @Override
    void load(boolean user) {
        SimpleFeedCache.init(a);
        final ArkClient api = a.api;
        final AccountSession snapSession = a.session;
        if (!user && !loaded) {
            JSONObject warm = SimpleFeedCache.peekRuns(snapSession);
            if (warm != null) {
                render(warm);
            }
        }
        final boolean silentRefresh = !user && loaded;
        fetch(() -> {
            Future<JSONObject> sessionsFut = SimpleFeedCache.submit(() -> api.get("/api/agent-sessions"));
            Future<JSONObject> convsFut = SimpleFeedCache.submit(() -> {
                try {
                    return api.get("/api/agent-conversations");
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
            return runs;
        }, this::render, err -> {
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

    private void render(JSONObject result) {
        final int prevScrollY = scroll.getScrollY();
        content.removeAllViews();
        List<JSONObject> sessions = Transcript.sortSessions(result.optJSONArray("sessions"));
        List<JSONObject> visibleSessions = new ArrayList<>();
        for (JSONObject s : sessions) {
            if ("archived".equals(s.optString("status"))) continue;
            visibleSessions.add(s);
        }
        SessionFamilyModel.FoldResult folded = SessionFamilyModel.fold(visibleSessions);
        String summaryText = a.getString(R.string.runs_summary, folded.totalRunningCount, folded.families.size());
        if (folded.totalChildCount > 0) {
            summaryText = summaryText + " (" + a.getString(R.string.pulse_agents_children, folded.totalChildCount) + ")";
        }
        content.addView(Ui.heading(a, summaryText));
        SessionDialogs dialogs = new SessionDialogs(a);
        List<ReviewUi.Action> topActions = new ArrayList<>();
        if (!a.session.isReadOnly()) {
            topActions.add(new ReviewUi.Action(R.drawable.ic_web_plus, a.getString(R.string.session_new), true,
                    new UiOp(UiOp.LAUNCH, dialogs, null, null, 0)));
        }
        topActions.add(new ReviewUi.Action(R.drawable.ic_web_list, a.getString(R.string.session_switch), false,
                new UiOp(UiOp.SWITCH, dialogs, null, null, 0)));
        topActions.add(new ReviewUi.Action(R.drawable.ic_web_history, a.getString(R.string.session_history), false,
                new UiOp(UiOp.HISTORY, dialogs, null, null, 0)));
        content.addView(ReviewUi.actionBar(a, topActions));
        if (folded.families.isEmpty()) {
            TextView empty = Ui.small(a, a.getString(R.string.no_runs));
            empty.setPadding(0, Ui.dp(a, 12), 0, Ui.dp(a, 12));
            content.addView(empty);
        }
        for (SessionFamilyModel.Family family : folded.families) {
            View parentCard = card(family.root, family.isOrphanChildRoot ? family.rootRelation : SessionFamilyModel.REL_NONE, false);
            content.addView(family.hasChildren()
                    ? SessionFamilyUi.buildFamilyBlock(
                            a, family, parentCard, expandedFamilyIds, null, false,
                            child -> card(child, SessionFamilyModel.childRelation(child), true))
                    : parentCard);
        }
        List<JSONObject> conversations = SessionThread.objects(result.optJSONArray("conversations"));
        if (!conversations.isEmpty()) content.addView(Ui.heading(a,a.getString(R.string.ext_agents)));
        for (JSONObject row : conversations) AgentConversationActivity.addRow(a,content,row);
        if (prevScrollY > 0) {
            scroll.post(new UiOp(UiOp.SCROLL, null, null, null, prevScrollY));
        }
        rendered();
    }

    private View card(JSONObject s, int relationTag, boolean compactChild) {
        LinearLayout card = Ui.card(a);
        card.setPadding(
                Ui.dp(a, compactChild ? 9 : 11),
                Ui.dp(a, compactChild ? 6 : 8),
                Ui.dp(a, compactChild ? 6 : 8),
                Ui.dp(a, compactChild ? 7 : 9));
        String status = Transcript.shownStatus(s);
        String sessionId = s.optString("id");
        LinearLayout row = Ui.row(a);
        String unseenOutcome = BadgeStore.get().sessionUnseen(sessionId);
        if (!unseenOutcome.isEmpty()) {
            boolean waitRing = "waiting".equals(unseenOutcome);
            row.addView(Ui.unreadDot(a, Ui.unreadBadge(a), waitRing));
        }
        row.addView(Ui.chip(a, "● " + RunActivity.statusLabel(a, status),
                Ui.statusColor(a, status), Ui.statusSoft(a, status)));
        row.addView(Ui.oneLine(Ui.label(a, s.optString("title", s.optString("id")),
                        compactChild ? 13.5f : 14.5f, Ui.text(a), true)),
                Ui.lp(0, Ui.WRAP, 1));
        {
            SessionDialogs dialogs = new SessionDialogs(a);
            android.widget.ImageView more = new android.widget.ImageView(a);
            more.setImageResource(R.drawable.ic_web_more);
            more.setColorFilter(Ui.muted(a));
            more.setScaleType(android.widget.ImageView.ScaleType.CENTER_INSIDE);
            int pad = Ui.dp(a, 8);
            more.setPadding(pad, pad, pad, pad);
            more.setContentDescription(a.getString(R.string.run_session_actions));
            more.setTooltipText(a.getString(R.string.run_session_actions));
            Ui.clickable(more, new UiOp(UiOp.LIST_MENU, dialogs, s, more, 0));
            row.addView(more, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 34)));
        }
        card.addView(row);
        StringBuilder meta = new StringBuilder();
        String platform = s.optString("platform_label", s.optString("platform", ""));
        if (!platform.isEmpty()) meta.append(platform);
        String model = s.optString("model", "");
        if (!model.isEmpty() && !"null".equals(model)) meta.append(meta.length() > 0 ? " · " : "").append(model);
        String task = "";
        JSONObject taskObj = s.optJSONObject("task_ref");
        if (taskObj != null) {
            task = taskObj.optString("uid", taskObj.optString("title", ""));
        } else {
            task = s.optString("task_ref", "");
        }
        if (!task.isEmpty() && !"null".equals(task)) meta.append(meta.length() > 0 ? " · " : "").append(task);
        String ago = Fmt.ago(a, s.optString("last_activity_at", s.optString("started_at", "")));
        if (!ago.isEmpty()) meta.append(meta.length() > 0 ? " · " : "").append(ago);
        TextView roleBadge = SessionFamilyUi.relationBadgeView(a, relationTag);
        if (roleBadge != null) {
            LinearLayout metaRow = Ui.row(a);
            metaRow.setPadding(0, Ui.dp(a, 3), 0, 0);
            metaRow.addView(roleBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            metaRow.addView(Ui.oneLine(Ui.small(a, meta.toString())), Ui.lp(0, Ui.WRAP, 1));
            card.addView(metaRow);
        } else {
            TextView line = Ui.oneLine(Ui.small(a, meta.toString()));
            line.setPadding(0, Ui.dp(a, 3), 0, 0);
            card.addView(line);
        }
        JSONObject approvals = s.optJSONObject("approvals");
        if (approvals != null && approvals.optInt("pending") > 0) {
            card.addView(Ui.chip(a, "⚠ " + a.getString(R.string.approvals_pending, approvals.optInt("pending")),
                    Ui.warn(a), Ui.warnSoft(a)), Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 5, 0, 0));
        }
        String error = s.optString("error", "");
        if (!error.isEmpty() && !"null".equals(error)) {
            TextView err = Ui.oneLine(Ui.small(a, error));
            err.setTextColor(Ui.danger(a));
            card.addView(err, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));
        }
        Ui.clickable(card, com.masteryip.arkstudio.ui.Async.startClick(a, RunActivity.intent(a, s.optString("id"), s.optString("title"))));
        ActionSheet.bindLongPress(card, new UiOp(UiOp.LONG_MENU, null, s, null, 0));
        return card;
    }

    private final class UiOp implements Runnable, View.OnClickListener {
        static final int LAUNCH = 1, SWITCH = 2, HISTORY = 3, LIST_MENU = 4, LONG_MENU = 5, SCROLL = 6;
        final int kind, scrollY;
        final SessionDialogs dialogs;
        final JSONObject session;
        final View anchor;

        UiOp(int kind, SessionDialogs dialogs, JSONObject session, View anchor, int scrollY) {
            this.kind = kind;
            this.dialogs = dialogs;
            this.session = session;
            this.anchor = anchor;
            this.scrollY = scrollY;
        }

        @Override public void onClick(View v) { run(); }

        @Override public void run() {
            if (kind == LAUNCH) dialogs.launch();
            else if (kind == SWITCH) dialogs.sessions(null);
            else if (kind == HISTORY) dialogs.history();
            else if (kind == LIST_MENU) dialogs.listMenu(anchor, session, null, reloadRun);
            else if (kind == LONG_MENU) SessionMenu.show(a, session, null, true, reloadRun, reloadRun);
            else if (kind == SCROLL) scroll.scrollTo(0, scrollY);
        }
    }
}
