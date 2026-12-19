/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * Pending scheduled roadmap suggestion panel above {@link RoadmapPanel} (T-0822): current/proposed
 * toggle, change summary, stale warning, accept_roadmap and a link to the review unit.
 */
final class RoadmapProposalPanel extends LinearLayout {
    private final BaseActivity owner;
    private final RoadmapPanel roadmap;
    private final LinearLayout content;
    private final List<JSONObject> previews = new ArrayList<>();
    private String selectedRun = "", preferredRun = "", error = "";
    private boolean viewProposed, loading, busy, loaded, released;
    private int generation;

    RoadmapProposalPanel(BaseActivity owner, RoadmapPanel roadmap) {
        super(owner);
        this.owner = owner;
        this.roadmap = roadmap;
        setOrientation(VERTICAL);
        setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(owner));
        content = Ui.column(owner);
        addView(content, Ui.lp(Ui.MATCH, Ui.WRAP));
        setVisibility(GONE);
    }

    void setPreferredRun(String run) {
        String next = safe(run);
        if (next.equals(preferredRun)) return;
        preferredRun = next;
        if (!next.isEmpty()) {
            selectedRun = "";
            viewProposed = false;
            loaded = false;
        }
    }

    void setScopeVisible(boolean visible) {
        if (!visible) setVisibility(GONE);
    }

    void reset() {
        ++generation;
        loading = false;
        busy = false;
        loaded = false;
        previews.clear();
        selectedRun = "";
        preferredRun = "";
        viewProposed = false;
        error = "";
        clearContent();
        setVisibility(GONE);
    }

    void release() {
        released = true;
        ++generation;
    }

    void load(boolean force) {
        if (released || owner.api == null || owner.session == null) return;
        if (loading) return;
        if (loaded && !force) {
            render();
            return;
        }
        final int gen = ++generation;
        loading = true;
        error = "";
        final String preferred = preferredRun;
        Async.run(owner, () -> fetch(preferred),
                fetched -> {
                    if (gen != generation || released) return;
                    loading = false;
                    loaded = true;
                    previews.clear();
                    if (fetched.previews != null) previews.addAll(fetched.previews);
                    if (!fetched.error.isEmpty()) error = fetched.error;
                    choose(preferred);
                    render();
                    applyDocument();
                },
                failed -> {
                    if (gen != generation || released) return;
                    loading = false;
                    error = failed.getMessage() == null ? "" : failed.getMessage();
                    render();
                });
    }

    private static final class Fetched {
        final List<JSONObject> previews;
        final String error;

        Fetched(List<JSONObject> previews, String error) {
            this.previews = previews;
            this.error = error == null ? "" : error;
        }
    }

    private Fetched fetch(String preferred) {
        List<JSONObject> out = new ArrayList<>();
        String err = "";
        try {
            JSONObject schedules = owner.api.get("/api/project/schedules");
            List<String> ids = new ArrayList<>();
            if (!preferred.isEmpty()) ids.add(preferred);
            for (JSONObject run : RoadmapProposal.pendingRuns(schedules)) {
                String id = run == null ? "" : run.optString("id", "").trim();
                if (!id.isEmpty() && !ids.contains(id) && ids.size() < 6) ids.add(id);
            }
            for (String id : ids) {
                try {
                    JSONObject pv = owner.api.get(
                            "/api/project/schedules?action=roadmap_preview&run=" + ArkClient.enc(id));
                    if (pv != null && (RoadmapProposal.isPending(pv) || preferred.equals(pv.optString("run", "")))) {
                        out.add(pv);
                    }
                } catch (ApiException e) {
                    if (id.equals(preferred)) err = e.getMessage() == null ? "" : e.getMessage();
                }
            }
        } catch (ApiException e) {
            err = e.getMessage() == null ? "" : e.getMessage();
        }
        return new Fetched(out, err);
    }

    private void choose(String preferred) {
        JSONObject chosen = RoadmapProposal.selectPreview(previews, preferred);
        if (chosen == null) {
            selectedRun = "";
            viewProposed = false;
            return;
        }
        String run = chosen.optString("run", "");
        if (!run.equals(selectedRun)) {
            selectedRun = run;
            viewProposed = !preferred.isEmpty() && preferred.equals(run) && RoadmapProposal.isPending(chosen);
        } else if (viewProposed && !RoadmapProposal.isPending(chosen)) {
            viewProposed = false;
        }
    }

    private JSONObject current() {
        for (JSONObject p : previews) {
            if (p != null && selectedRun.equals(p.optString("run", ""))) return p;
        }
        return previews.isEmpty() ? null : previews.get(0);
    }

    private void applyDocument() {
        JSONObject p = current();
        if (p == null) return;
        if (viewProposed && RoadmapProposal.isPending(p)) {
            JSONObject doc = RoadmapProposal.document(p, true);
            if (doc != null) roadmap.showProposalDocument(doc);
        }
    }

    private void setView(boolean proposed) {
        if (viewProposed == proposed) return;
        JSONObject p = current();
        if (proposed && p != null && RoadmapProposal.isPending(p)
                && RoadmapProposal.document(p, true) != null) {
            viewProposed = true;
            roadmap.showProposalDocument(RoadmapProposal.document(p, true));
            render();
        } else if (!proposed) {
            viewProposed = false;
            roadmap.loadCurrent(true);
            render();
        }
    }

    private void selectRun(String run) {
        if (run == null || run.isEmpty() || run.equals(selectedRun)) return;
        selectedRun = run;
        viewProposed = false;
        JSONObject p = current();
        if (p != null && RoadmapProposal.isPending(p)) {
            JSONObject doc = RoadmapProposal.document(p, false);
            if (doc != null) roadmap.showProposalDocument(doc);
        }
        render();
    }

    private void accept(JSONObject preview) {
        if (busy || preview == null || !RoadmapProposal.canAccept(preview)) return;
        final String run = preview.optString("run", "");
        final String unit = preview.optString("review_unit", "");
        busy = true;
        error = "";
        render();
        Async.run(owner,
                () -> owner.api.post("/api/project/schedules", RoadmapProposal.acceptBody(run, unit)),
                result -> {
                    if (released) return;
                    busy = false;
                    viewProposed = false;
                    preferredRun = "";
                    owner.toast(fmt(R.string.roadmap_proposal_accepted));
                    loaded = false;
                    roadmap.load(true);
                },
                failed -> {
                    if (released) return;
                    busy = false;
                    error = failed.getMessage() == null ? "" : failed.getMessage();
                    owner.toastError(failed);
                    loaded = false;
                    roadmap.load(true);
                });
    }

    private void clearContent() {
        while (content.getChildCount() > 0) content.removeViewAt(0);
    }

    private void render() {
        clearContent();
        JSONObject p = current();
        if (p == null) {
            setVisibility(GONE);
            return;
        }
        setVisibility(VISIBLE);
        LinearLayout card = Ui.column(owner);
        card.setBackground(Ui.rounded(Ui.cardColor(owner), Ui.border(owner), owner, 12));
        int pad = Ui.dp(owner, 12);
        card.setPadding(pad, pad, pad, pad);
        LinearLayout head = Ui.row(owner);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.addView(Ui.label(owner, fmt(R.string.roadmap_proposal_title), 14.5f, Ui.text(owner), true),
                Ui.lp(0, Ui.WRAP, 1f));
        String state = RoadmapProposal.state(p);
        TextView badge = Ui.chip(owner,
                fmt(RoadmapProposal.STATE_STALE.equals(state) ? R.string.roadmap_proposal_badge_stale
                        : R.string.roadmap_proposal_badge_pending),
                RoadmapProposal.STATE_STALE.equals(state) ? Ui.warn(owner) : Ui.accent(owner),
                RoadmapProposal.STATE_STALE.equals(state) ? Ui.warnSoft(owner) : Ui.accentSoft(owner));
        head.addView(badge);
        card.addView(head, Ui.lp(Ui.MATCH, Ui.WRAP));
        String task = p.optString("task_name", p.optString("task", "")).trim();
        String scope = p.optString("scope", "").trim();
        String meta = task;
        if (!scope.isEmpty()) meta = meta.isEmpty() ? scope : (meta + " · " + scope);
        if (!meta.isEmpty()) {
            card.addView(Ui.small(owner, meta), Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));
        }
        card.addView(Ui.small(owner, fmt(R.string.roadmap_proposal_subtitle)),
                Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 3, 0, 6));

        LinearLayout toggle = Ui.row(owner);
        toggle.setGravity(Gravity.CENTER_VERTICAL);
        toggle.addView(toggleButton(fmt(R.string.roadmap_proposal_toggle_current),
                !viewProposed, false, v -> setView(false)), Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        boolean canProposed = RoadmapProposal.isPending(p) && RoadmapProposal.document(p, true) != null;
        toggle.addView(toggleButton(fmt(R.string.roadmap_proposal_toggle_proposed),
                viewProposed, !canProposed, v -> setView(true)));
        card.addView(toggle, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        if (RoadmapProposal.STATE_STALE.equals(state)) {
            String warn = fmt(R.string.roadmap_proposal_stale,
                    p.optInt("base_revision", 0), p.optInt("current_revision", 0));
            TextView stale = Ui.small(owner, warn);
            stale.setTextColor(Ui.warn(owner));
            stale.setBackground(Ui.rounded(Ui.warnSoft(owner), 0, owner, 8));
            stale.setPadding(Ui.dp(owner, 8), Ui.dp(owner, 6), Ui.dp(owner, 8), Ui.dp(owner, 6));
            card.addView(stale, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        } else if (!RoadmapProposal.isPending(p)) {
            TextView retired = Ui.small(owner, fmt(R.string.roadmap_proposal_not_pending));
            retired.setTextColor(Ui.muted(owner));
            card.addView(retired, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }

        JSONObject sum = RoadmapProposal.summary(p);
        String counts = fmt(R.string.roadmap_proposal_summary,
                sum.optInt("currentLanes", 0), sum.optInt("currentPoints", 0),
                sum.optInt("proposedLanes", 0), sum.optInt("proposedPoints", 0));
        TextView countsTv = Ui.small(owner, counts);
        card.addView(countsTv, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 2));
        if (sum.optBoolean("changed", false)) {
            String diff = fmt(R.string.roadmap_proposal_diff,
                    sum.optInt("addedLanes", 0), sum.optInt("addedPoints", 0),
                    sum.optInt("removedLanes", 0), sum.optInt("removedPoints", 0));
            card.addView(Ui.small(owner, diff), Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 2));
        }
        if (sum.optBoolean("goalChanged", false)) {
            card.addView(Ui.small(owner, fmt(R.string.roadmap_proposal_goal_changed)),
                    Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 2));
        }
        if (!error.isEmpty()) {
            TextView err = Ui.small(owner, fmt(R.string.roadmap_proposal_error, error));
            err.setTextColor(Ui.semError(owner));
            card.addView(err, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
        }

        LinearLayout actions = Ui.row(owner);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        boolean canAccept = RoadmapProposal.canAccept(p) && !busy;
        actions.addView(primaryButton(fmt(busy ? R.string.roadmap_proposal_accepting
                : R.string.roadmap_proposal_accept), canAccept, v -> accept(p)),
                Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 4, 6, 0));
        String reviewUnit = p.optString("review_unit", "").trim();
        if (!reviewUnit.isEmpty()) {
            actions.addView(ghostButton(fmt(R.string.roadmap_proposal_review_unit),
                    v -> openReviewUnit(reviewUnit)), Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 4, 6, 0));
        }
        actions.addView(ghostButton(fmt(R.string.roadmap_proposal_refresh),
                v -> load(true)), Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 4, 0, 0));
        card.addView(actions, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (previews.size() > 1) {
            LinearLayout others = Ui.column(owner);
            others.addView(Ui.small(owner, fmt(R.string.roadmap_proposal_more, previews.size() - 1)),
                    Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 6, 0, 2));
            for (JSONObject other : previews) {
                if (other == null) continue;
                String run = other.optString("run", "");
                if (run.isEmpty() || run.equals(selectedRun)) continue;
                String sc = other.optString("scope", "").trim();
                String label = (sc.isEmpty() ? fmt(R.string.roadmap_proposal_scope_project) : sc)
                        + " · " + other.optString("task_name", other.optString("task", run));
                TextView btn = ghostButton(label, v -> selectRun(run));
                others.addView(btn, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 3, 0, 0));
            }
            card.addView(others, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        content.addView(card, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 8, 8, 8, 4));
    }

    private void openReviewUnit(String unit) {
        if (UiModeStore.isSimpleMode(owner, owner.session)) {
            owner.startActivity(SimpleFeedDetailActivity.intentForUnit(owner, owner.session.projectId,
                    owner.session.projectName, unit, unit, "artifact"));
        } else {
            ReviewUi.openUnit(owner, unit, "artifact");
        }
    }

    private TextView toggleButton(String label, boolean active, boolean disabled, View.OnClickListener click) {
        TextView tv = Ui.mediumLabel(owner, label, 12.5f,
                active ? Ui.accent(owner) : Ui.muted(owner));
        tv.setGravity(Gravity.CENTER);
        tv.setPadding(Ui.dp(owner, 12), Ui.dp(owner, 6), Ui.dp(owner, 12), Ui.dp(owner, 6));
        tv.setBackground(Ui.rounded(active ? Ui.accentSoft(owner) : Ui.cardColor(owner),
                active ? Ui.accent(owner) : Ui.border(owner), owner, 999));
        tv.setAlpha(disabled ? 0.45f : 1f);
        if (!disabled) Ui.clickable(tv, click);
        return tv;
    }

    private TextView primaryButton(String label, boolean enabled, View.OnClickListener click) {
        TextView tv = Ui.mediumLabel(owner, label, 13f,
                enabled ? android.graphics.Color.WHITE : Ui.muted(owner));
        tv.setPadding(Ui.dp(owner, 14), Ui.dp(owner, 8), Ui.dp(owner, 14), Ui.dp(owner, 8));
        tv.setBackground(Ui.rounded(enabled ? Ui.accent(owner) : Ui.codeBg(owner), 0, owner, 999));
        if (enabled) Ui.clickable(tv, click);
        return tv;
    }

    private TextView ghostButton(String label, View.OnClickListener click) {
        TextView tv = Ui.mediumLabel(owner, label, 12.5f, Ui.accent(owner));
        tv.setPadding(Ui.dp(owner, 10), Ui.dp(owner, 6), Ui.dp(owner, 10), Ui.dp(owner, 6));
        tv.setBackground(Ui.rounded(Ui.cardColor(owner), Ui.border(owner), owner, 999));
        Ui.clickable(tv, click);
        return tv;
    }

    private String fmt(int res, Object... args) {
        return args == null || args.length == 0 ? owner.getString(res)
                : String.format(Locale.ROOT, owner.getString(res), args);
    }

    private static String safe(String value) {
        return value == null ? "" : value.trim();
    }
}
