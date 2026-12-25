/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Iterator;
import java.util.List;
import java.util.Locale;

/**
 * Compact collapsible scheduled roadmap suggestion bar above {@link RoadmapPanel} (T-0822 / T-0955):
 * 1-line Current/Proposed toggle with diff counts &amp; quick accept, expandable details drawer,
 * in-memory viewport-preserving switching, diff highlights, and immediate dismissal on acceptance.
 */
final class RoadmapProposalPanel extends LinearLayout {
    private final BaseActivity owner;
    private final RoadmapPanel roadmap;
    private final LinearLayout content;
    private RoadmapScheduleRunUi scheduleRunUi;
    private final List<JSONObject> previews = new ArrayList<>();
    private String selectedRun = "", preferredRun = "", error = "";
    private boolean viewProposed, expanded, loading, busy, loaded, released;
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

    void setScheduleRunUi(RoadmapScheduleRunUi ui) {
        this.scheduleRunUi = ui;
        if (ui != null) ui.setOnStateChanged(() -> { if (expanded && loaded) render(); });
    }

    void setPreferredRun(String run) {
        String next = safe(run);
        if (next.equals(preferredRun)) return;
        preferredRun = next;
        if (!next.isEmpty()) {
            selectedRun = "";
            viewProposed = false;
            expanded = false;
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
        expanded = false;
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
                    if (!fetched.retiredNotice.isEmpty()) {
                        preferredRun = "";
                        roadmap.clearPreferredProposal();
                        owner.toast(fetched.retiredNotice);
                    }
                    choose(preferredRun);
                    render();
                    applyDocument(true);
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
        final String retiredNotice;

        Fetched(List<JSONObject> previews, String error, String retiredNotice) {
            this.previews = previews;
            this.error = error == null ? "" : error;
            this.retiredNotice = retiredNotice == null ? "" : retiredNotice;
        }
    }

    private Fetched fetch(String preferred) {
        List<JSONObject> out = new ArrayList<>();
        String err = "";
        String retiredNotice = "";
        try {
            JSONObject schedules = owner.api.getFresh("/api/project/schedules");
            List<String> ids = new ArrayList<>();
            if (!preferred.isEmpty()) ids.add(preferred);
            for (JSONObject run : RoadmapProposal.pendingRuns(schedules)) {
                String id = run == null ? "" : run.optString("id", "").trim();
                if (!id.isEmpty() && !ids.contains(id) && ids.size() < 6) ids.add(id);
            }
            for (String id : ids) {
                try {
                    JSONObject pv = owner.api.getFresh(
                            "/api/project/schedules?action=roadmap_preview&run=" + ArkClient.enc(id));
                    if (RoadmapProposal.shouldDisplay(pv)) {
                        out.add(pv);
                    } else if (id.equals(preferred) && pv != null) {
                        retiredNotice = fmt(RoadmapProposal.STATE_APPLIED.equals(RoadmapProposal.state(pv))
                                ? R.string.roadmap_proposal_accepted
                                : R.string.roadmap_proposal_not_pending);
                    }
                } catch (ApiException e) {
                    if (id.equals(preferred)) err = e.getMessage() == null ? "" : e.getMessage();
                }
            }
        } catch (ApiException e) {
            err = e.getMessage() == null ? "" : e.getMessage();
        }
        return new Fetched(out, err, retiredNotice);
    }

    private void choose(String preferred) {
        JSONObject chosen = RoadmapProposal.selectPreview(previews, preferred);
        if (chosen == null || !RoadmapProposal.shouldDisplay(chosen)) {
            selectedRun = "";
            viewProposed = false;
            expanded = false;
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
            if (p != null && selectedRun.equals(p.optString("run", "")) && RoadmapProposal.shouldDisplay(p)) {
                return p;
            }
        }
        for (JSONObject p : previews) {
            if (RoadmapProposal.shouldDisplay(p)) return p;
        }
        return null;
    }

    private void applyDocument(boolean preserveViewport) {
        JSONObject p = current();
        if (p == null) {
            roadmap.clearProposalPreview();
            return;
        }
        JSONObject doc = RoadmapProposal.document(p, viewProposed);
        RoadmapProposal.Highlight hl = RoadmapProposal.highlightForView(p, viewProposed);
        if (doc != null) {
            roadmap.showProposalDocument(doc, hl, preserveViewport);
        } else if (!viewProposed) {
            roadmap.clearProposalPreview();
        }
    }

    private void setView(boolean proposed) {
        if (viewProposed == proposed) return;
        JSONObject p = current();
        if (p == null) return;
        if (proposed) {
            JSONObject propDoc = RoadmapProposal.document(p, true);
            if (!RoadmapProposal.isPending(p) || propDoc == null) return;
            viewProposed = true;
            roadmap.showProposalDocument(propDoc, RoadmapProposal.highlightForView(p, true), true);
            render();
        } else {
            viewProposed = false;
            JSONObject curDoc = RoadmapProposal.document(p, false);
            if (curDoc != null) {
                roadmap.showProposalDocument(curDoc, RoadmapProposal.highlightForView(p, false), true);
            } else {
                roadmap.clearProposalPreview();
                roadmap.loadCurrent(false);
            }
            render();
        }
    }

    private void selectRun(String run) {
        if (run == null || run.isEmpty() || run.equals(selectedRun)) return;
        selectedRun = run;
        viewProposed = false;
        applyDocument(true);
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
                    removePreview(run);
                    viewProposed = false;
                    expanded = false;
                    preferredRun = "";
                    loaded = false;
                    roadmap.clearPreferredProposal();
                    roadmap.clearProposalPreview();
                    choose("");
                    render();
                    RoadmapScheduleRunUi.invalidateHomeCaches(owner, unit, true);
                    owner.toast(fmt(R.string.roadmap_proposal_accepted));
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

    private void removePreview(String run) {
        Iterator<JSONObject> it = previews.iterator();
        while (it.hasNext()) {
            JSONObject pv = it.next();
            if (pv == null || run.equals(pv.optString("run", ""))) it.remove();
        }
        if (run.equals(selectedRun)) selectedRun = "";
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
        card.setPadding(Ui.dp(owner, 6), Ui.dp(owner, 5), Ui.dp(owner, 6), Ui.dp(owner, expanded ? 8 : 5));

        String state = RoadmapProposal.state(p);
        RoadmapProposal.Diff diff = RoadmapProposal.diff(p);
        boolean canProposed = RoadmapProposal.isPending(p) && RoadmapProposal.document(p, true) != null;
        boolean canAccept = RoadmapProposal.canAccept(p) && !busy;

        // Compact 1-line comparison toolbar (default collapsed so roadmap stays full-size)
        HorizontalScrollView barScroll = new HorizontalScrollView(owner);
        barScroll.setHorizontalScrollBarEnabled(false);
        barScroll.setFillViewport(true);
        LinearLayout bar = Ui.row(owner);
        bar.setGravity(Gravity.CENTER_VERTICAL);

        LinearLayout track = Ui.row(owner);
        track.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(owner), 0, owner, 999));
        int tp = Ui.dp(owner, 2);
        track.setPadding(tp, tp, tp, tp);
        track.addView(toggleSegment(fmt(R.string.roadmap_proposal_toggle_current),
                !viewProposed, false, v -> setView(false)));
        track.addView(toggleSegment(fmt(R.string.roadmap_proposal_toggle_proposed),
                viewProposed, !canProposed, v -> setView(true)));
        bar.addView(track, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 4, 0));

        int addCount = diff.addedPointIds.size() > 0 ? diff.addedPointIds.size() : diff.addedLaneIds.size();
        int remCount = diff.removedPointIds.size() > 0 ? diff.removedPointIds.size() : diff.removedLaneIds.size();
        if (addCount > 0) {
            TextView addChip = diffPill("+" + addCount, RoadmapProposal.Highlight.ADDED);
            if (canProposed) Ui.clickable(addChip, v -> setView(true));
            bar.addView(addChip, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 3, 0));
        }
        if (remCount > 0) {
            TextView remChip = diffPill("−" + remCount, RoadmapProposal.Highlight.REMOVED);
            Ui.clickable(remChip, v -> setView(false));
            bar.addView(remChip, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 3, 0));
        }
        if (RoadmapProposal.STATE_STALE.equals(state)) {
            TextView staleChip = Ui.oneLine(Ui.chip(owner, fmt(R.string.roadmap_proposal_badge_stale),
                    Ui.warn(owner), Ui.warnSoft(owner)));
            bar.addView(staleChip, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 3, 0));
        }

        bar.addView(new View(owner), Ui.lp(0, 1, 1f));

        if (RoadmapProposal.canAccept(p)) {
            bar.addView(compactPrimary(fmt(busy ? R.string.roadmap_proposal_accepting
                            : R.string.roadmap_proposal_accept_short), canAccept, v -> accept(p)),
                    Ui.margins(owner, Ui.WRAP, Ui.WRAP, 2, 0, 3, 0));
        }
        bar.addView(compactGhost(
                fmt(expanded ? R.string.review_collapse : R.string.roadmap_proposal_details)
                        + (expanded ? "▴" : "▾"),
                v -> {
                    expanded = !expanded;
                    render();
                }));
        barScroll.addView(bar, Ui.lp(Ui.MATCH, Ui.WRAP));
        card.addView(barScroll, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (!expanded && !error.isEmpty()) {
            TextView err = Ui.oneLine(Ui.small(owner, fmt(R.string.roadmap_proposal_error, error)));
            err.setTextColor(Ui.semError(owner));
            card.addView(err, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 2, 4, 2, 0));
        }

        if (expanded) {
            appendDetails(card, p, state, diff, canAccept);
        }
        content.addView(card, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 6, 6, 6, 4));
    }

    private void appendDetails(LinearLayout card, JSONObject p, String state,
                               RoadmapProposal.Diff diff, boolean canAccept) {
        card.addView(Ui.divider(owner), Ui.margins(owner, Ui.MATCH, 1, 0, 6, 0, 6));
        LinearLayout head = Ui.row(owner);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.addView(Ui.label(owner, fmt(R.string.roadmap_proposal_title), 13.5f, Ui.text(owner), true),
                Ui.lp(0, Ui.WRAP, 1f));
        TextView badge = Ui.oneLine(Ui.chip(owner,
                fmt(RoadmapProposal.STATE_STALE.equals(state) ? R.string.roadmap_proposal_badge_stale
                        : R.string.roadmap_proposal_badge_pending),
                RoadmapProposal.STATE_STALE.equals(state) ? Ui.warn(owner) : Ui.accent(owner),
                RoadmapProposal.STATE_STALE.equals(state) ? Ui.warnSoft(owner) : Ui.accentSoft(owner)));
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

        if (RoadmapProposal.STATE_STALE.equals(state)) {
            String warn = fmt(R.string.roadmap_proposal_stale,
                    p.optInt("base_revision", 0), p.optInt("current_revision", 0));
            TextView stale = Ui.small(owner, warn);
            stale.setTextColor(Ui.warn(owner));
            stale.setBackground(Ui.rounded(Ui.warnSoft(owner), 0, owner, 8));
            stale.setPadding(Ui.dp(owner, 8), Ui.dp(owner, 6), Ui.dp(owner, 8), Ui.dp(owner, 6));
            card.addView(stale, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }

        JSONObject sum = RoadmapProposal.summary(p);
        String counts = fmt(R.string.roadmap_proposal_summary,
                sum.optInt("currentLanes", 0), sum.optInt("currentPoints", 0),
                sum.optInt("proposedLanes", 0), sum.optInt("proposedPoints", 0));
        card.addView(Ui.small(owner, counts), Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 2));
        if (sum.optBoolean("changed", false)) {
            String diffText = fmt(R.string.roadmap_proposal_diff,
                    sum.optInt("addedLanes", 0), sum.optInt("addedPoints", 0),
                    sum.optInt("removedLanes", 0), sum.optInt("removedPoints", 0));
            card.addView(Ui.small(owner, diffText), Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 2));
        }
        if (sum.optBoolean("goalChanged", false)) {
            card.addView(Ui.small(owner, fmt(R.string.roadmap_proposal_goal_changed)),
                    Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 2));
        }
        if (diff.hasChanges) {
            RoadmapDiffUi.appendLegend(owner, card, new RoadmapProposal.Highlight(
                    diff.addedPointIds, diff.removedPointIds, diff.addedLaneIds, diff.removedLaneIds));
        }
        if (!error.isEmpty()) {
            TextView err = Ui.small(owner, fmt(R.string.roadmap_proposal_error, error));
            err.setTextColor(Ui.semError(owner));
            card.addView(err, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
        }

        HorizontalScrollView actionScroll = new HorizontalScrollView(owner);
        actionScroll.setHorizontalScrollBarEnabled(false);
        LinearLayout actions = Ui.row(owner);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        actions.addView(primaryButton(fmt(busy ? R.string.roadmap_proposal_accepting
                : R.string.roadmap_proposal_accept), canAccept, v -> accept(p)),
                Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 6, 6, 0));
        String reviewUnit = p.optString("review_unit", "").trim();
        if (!reviewUnit.isEmpty()) {
            actions.addView(ghostButton(fmt(R.string.roadmap_proposal_review_unit),
                    v -> openReviewUnit(reviewUnit)), Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 6, 6, 0));
        }
        if (scheduleRunUi != null && scheduleRunUi.isAvailable()) {
            String rerunLabel = fmt(scheduleRunUi.isRunning()
                    ? R.string.roadmap_updating_btn : R.string.roadmap_rerun_now);
            actions.addView(ghostButton(rerunLabel,
                    v -> scheduleRunUi.triggerRerun(p.optString("task", ""))),
                    Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 6, 6, 0));
        }
        actions.addView(ghostButton(fmt(R.string.refresh),
                v -> load(true)), Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 6, 0, 0));
        actionScroll.addView(actions, Ui.lp(Ui.WRAP, Ui.WRAP));
        card.addView(actionScroll, Ui.lp(Ui.MATCH, Ui.WRAP));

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
                others.addView(ghostButton(label, v -> selectRun(run)),
                        Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 3, 0, 0));
            }
            card.addView(others, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    private void openReviewUnit(String unit) {
        if (UiModeStore.isSimpleMode(owner, owner.session)) {
            owner.startActivity(SimpleFeedDetailActivity.intentForUnit(owner, owner.session.projectId,
                    owner.session.projectName, unit, unit, "artifact"));
        } else {
            ReviewUi.openUnit(owner, unit, "artifact");
        }
    }

    private TextView toggleSegment(String label, boolean active, boolean disabled, View.OnClickListener click) {
        TextView tv = Ui.oneLine(Ui.mediumLabel(owner, label, 11f,
                active ? Ui.accent(owner) : Ui.muted(owner)));
        tv.setGravity(Gravity.CENTER);
        tv.setPadding(Ui.dp(owner, 7), Ui.dp(owner, 4), Ui.dp(owner, 7), Ui.dp(owner, 4));
        tv.setBackground(active ? Ui.rounded(Ui.cardColor(owner), Ui.accent(owner), owner, 999) : null);
        tv.setAlpha(disabled ? 0.45f : 1f);
        if (!disabled) Ui.clickable(tv, click);
        return tv;
    }

    private TextView diffPill(String label, int diff) {
        TextView tv = Ui.oneLine(Ui.label(owner, label, 10.5f, RoadmapDiffUi.accentColor(owner, diff), true));
        tv.setGravity(Gravity.CENTER);
        tv.setPadding(Ui.dp(owner, 5), Ui.dp(owner, 2), Ui.dp(owner, 5), Ui.dp(owner, 2));
        tv.setBackground(Ui.rounded(
                RoadmapDiffUi.pointFill(owner, diff),
                RoadmapDiffUi.pointBorder(owner, diff),
                owner, 999));
        return tv;
    }

    private TextView compactPrimary(String label, boolean enabled, View.OnClickListener click) {
        TextView tv = Ui.oneLine(Ui.mediumLabel(owner, label, 11f,
                enabled ? android.graphics.Color.WHITE : Ui.muted(owner)));
        tv.setPadding(Ui.dp(owner, 8), Ui.dp(owner, 4), Ui.dp(owner, 8), Ui.dp(owner, 4));
        tv.setBackground(Ui.rounded(enabled ? Ui.accent(owner) : Ui.codeBg(owner), 0, owner, 999));
        if (enabled) Ui.clickable(tv, click);
        return tv;
    }

    private TextView compactGhost(String label, View.OnClickListener click) {
        TextView tv = Ui.oneLine(Ui.mediumLabel(owner, label, 11f, Ui.muted(owner)));
        tv.setPadding(Ui.dp(owner, 6), Ui.dp(owner, 4), Ui.dp(owner, 6), Ui.dp(owner, 4));
        tv.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(owner), 0, owner, 999));
        Ui.clickable(tv, click);
        return tv;
    }

    private TextView primaryButton(String label, boolean enabled, View.OnClickListener click) {
        TextView tv = Ui.oneLine(Ui.mediumLabel(owner, label, 12.5f,
                enabled ? android.graphics.Color.WHITE : Ui.muted(owner)));
        tv.setPadding(Ui.dp(owner, 12), Ui.dp(owner, 7), Ui.dp(owner, 12), Ui.dp(owner, 7));
        tv.setBackground(Ui.rounded(enabled ? Ui.accent(owner) : Ui.codeBg(owner), 0, owner, 999));
        if (enabled) Ui.clickable(tv, click);
        return tv;
    }

    private TextView ghostButton(String label, View.OnClickListener click) {
        TextView tv = Ui.oneLine(Ui.mediumLabel(owner, label, 12f, Ui.accent(owner)));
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
