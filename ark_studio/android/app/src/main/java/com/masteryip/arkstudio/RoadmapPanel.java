/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.DashPathEffect;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.drawable.GradientDrawable;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.activity.OnBackPressedCallback;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.model.RoadmapScope;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.GraphLoadingView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.List;
import java.util.function.Consumer;

/**
 * Self-contained native portrait Roadmap panel ({@code GET /api/project/roadmap}, T-0768 / D-0639).
 * Shared by both Simple Mode ({@link SimpleMapPage}) and Full Mode ({@link GraphActivity}).
 */
final class RoadmapPanel extends LinearLayout
        implements View.OnClickListener, RoadmapCanvasView.Listener, View.OnLayoutChangeListener, Runnable {

    static final class ViewBar {
        final LinearLayout root;
        private final TextView[] tabs = new TextView[3];
        private final Context ctx;

        ViewBar(Context c, View.OnClickListener listener) {
            this.ctx = c;
            root = Ui.row(c);
            root.setGravity(Gravity.CENTER_VERTICAL);
            root.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(c));
            root.setPadding(Ui.dp(c, 10), Ui.dp(c, 4), Ui.dp(c, 10), Ui.dp(c, 5));

            LinearLayout track = Ui.row(c);
            track.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(c), 0, c, 10));
            int p = Ui.dp(c, 3);
            track.setPadding(p, p, p, p);

            int[] res = {R.string.graph_map, R.string.simple_map_mode_roadmap, R.string.roadmap_view_timeline};
            String[] tags = {"tab_graph", "tab_roadmap", "tab_gantt"};
            for (int i = 0; i < 3; i++) {
                TextView tv = Ui.oneLine(Ui.mediumLabel(c, c.getString(res[i]), 12.5f, ZhihuReviewCardView.zhihuMuted(c)));
                tv.setGravity(Gravity.CENTER);
                tv.setPadding(Ui.dp(c, 8), 0, Ui.dp(c, 8), 0);
                tv.setTag(tags[i]);
                Ui.clickable(tv, listener);
                tabs[i] = tv;
                track.addView(tv, Ui.lp(0, Ui.dp(c, 28), 1f));
            }
            root.addView(track, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        void sync(GraphModel.Mode mode) {
            int activeIdx = mode == GraphModel.Mode.ROADMAP ? 1 : (mode == GraphModel.Mode.GANTT ? 2 : 0);
            for (int i = 0; i < 3; i++) {
                boolean active = i == activeIdx;
                TextView tv = tabs[i];
                tv.setTextColor(active ? ZhihuReviewCardView.zhihuTitle(ctx) : ZhihuReviewCardView.zhihuMuted(ctx));
                tv.setTypeface(active ? Ui.bold(ctx) : Ui.medium(ctx));
                tv.setBackground(active ? Ui.rounded(Ui.cardColor(ctx), Ui.border(ctx), ctx, 8) : null);
                tv.setElevation(active ? Ui.dp(ctx, 1) : 0f);
            }
        }
    }

    private static final class MarkerGlyphView extends View {
        private final String kind;
        private final int tint;
        private final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Paint stroke = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Path path = new Path();

        MarkerGlyphView(Context c, String kind, int tint) {
            super(c);
            this.kind = kind;
            this.tint = tint;
            fill.setStyle(Paint.Style.FILL);
            stroke.setStyle(Paint.Style.STROKE);
            stroke.setStrokeCap(Paint.Cap.ROUND);
            stroke.setStrokeJoin(Paint.Join.ROUND);
        }

        @Override
        protected void onDraw(Canvas canvas) {
            float cx = getWidth() * 0.5f, cy = getHeight() * 0.5f;
            float d = getResources().getDisplayMetrics().density;
            stroke.setPathEffect(null);
            if ("faint".equals(kind)) {
                stroke.setColor(RoadmapCanvasView.withAlpha(tint, 130));
                stroke.setStrokeWidth(2.2f * d);
                stroke.setPathEffect(new DashPathEffect(new float[]{3.5f * d, 2.5f * d}, 0f));
                canvas.drawLine(1.5f * d, cy, getWidth() - 1.5f * d, cy, stroke);
                return;
            }
            RoadmapCanvasView.drawMarker(canvas, fill, stroke, path, kind, cx, cy, d, 0.72f,
                    tint, Ui.cardColor(getContext()), Ui.semError(getContext()));
        }
    }

    private final BaseActivity owner;
    private final Consumer<RoadmapModel.SourceUnit> onOpenUnit;
    private final FrameLayout contentSlot;
    private final FrameLayout detailSlot;
    private final OnBackPressedCallback detailBack;
    private RoadmapProposalPanel proposalPanel;
    private boolean proposalShowing;
    private String preferredProposal = "";

    private RoadmapModel.RoadmapDocument doc;
    private RoadmapModel.PortraitLayout currentLayout;
    private RoadmapCanvasView canvasView;
    private String loadedProjectId = "", loadedScope = "", selectedLaneId = "", selectedPointId = "";
    private String scope = "";
    private long loadedRevision = -1L, loadedProjectRevision = -1L;
    private int fetchGen, detailMaxH;
    private boolean loading, derived, released;

    RoadmapPanel(BaseActivity owner, Consumer<RoadmapModel.SourceUnit> onOpenUnit) {
        this(owner, onOpenUnit, "");
    }

    RoadmapPanel(BaseActivity owner, Consumer<RoadmapModel.SourceUnit> onOpenUnit, String scope) {
        super(owner);
        this.owner = owner;
        this.onOpenUnit = onOpenUnit;
        this.scope = normalizeScope(scope);
        setOrientation(VERTICAL);
        setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(owner));

        contentSlot = new FrameLayout(owner);
        addView(contentSlot, Ui.lp(Ui.MATCH, 0, 1f));
        detailSlot = new FrameLayout(owner);
        detailSlot.setVisibility(GONE);
        addView(detailSlot, Ui.lp(Ui.MATCH, Ui.WRAP));
        proposalPanel = new RoadmapProposalPanel(owner, this);
        addView(proposalPanel, 0, Ui.lp(Ui.MATCH, Ui.WRAP));

        detailBack = new OnBackPressedCallback(false) {
            @Override
            public void handleOnBackPressed() {
                clearSelection();
            }
        };
        owner.getOnBackPressedDispatcher().addCallback(owner, detailBack);
    }

    @Override
    public void run() {
        load(true);
    }

    @Override
    public void setVisibility(int visibility) {
        super.setVisibility(visibility);
        syncBackCallback();
    }

    private void syncBackCallback() {
        if (detailBack != null && detailSlot != null) {
            detailBack.setEnabled(getVisibility() == VISIBLE && detailSlot.getVisibility() == VISIBLE);
        }
    }

    @Override
    public void onClick(View v) {
        Object tag = v.getTag();
        if ("refresh".equals(tag)) load(true);
        else if ("close".equals(tag)) clearSelection();
        else if ("lane_all".equals(tag)) selectLane("");
        else if (tag instanceof String && ((String) tag).startsWith("lane:")) {
            String lid = ((String) tag).substring(5);
            selectLane(lid.equals(selectedLaneId) ? "" : lid);
        } else if (tag instanceof RoadmapModel.SourceUnit && onOpenUnit != null) {
            onOpenUnit.accept((RoadmapModel.SourceUnit) tag);
        }
    }

    @Override
    public void onSelectPoint(RoadmapModel.Point point) {
        if (point == null) return;
        selectedPointId = point.id;
        if (canvasView != null) canvasView.setSelectedPointId(selectedPointId);
        showDetail(point);
    }

    @Override
    public void onLayoutChange(View v, int l, int t, int r, int b, int ol, int ot, int or, int ob) {
        if (detailMaxH > 0 && b - t > detailMaxH) {
            LayoutParams lp = (LayoutParams) v.getLayoutParams();
            if (lp.height != detailMaxH) {
                lp.height = detailMaxH;
                v.setLayoutParams(lp);
            }
        }
    }

    /** Changes the roadmap scope; a different scope reloads from scratch. */
    void setScope(String next) {
        String normalized = normalizeScope(next);
        if (normalized.equals(scope)) return;
        scope = normalized;
        reset();
    }

    void reset() {
        proposalShowing = false;
        preferredProposal = "";
        if (proposalPanel != null) proposalPanel.reset();
        ++fetchGen;
        loading = false;
        doc = null;
        currentLayout = null;
        canvasView = null;
        derived = false;
        loadedProjectId = loadedScope = selectedLaneId = selectedPointId = "";
        loadedRevision = -1L;
        loadedProjectRevision = -1L;
        closeDetail();
        replaceChild(contentSlot, null);
    }

    /** Stops pending loads and drops the back-press callback when its screen is gone. */
    void release() {
        if (released) return;
        released = true;
        if (proposalPanel != null) proposalPanel.release();
        ++fetchGen;
        loading = false;
        doc = null;
        currentLayout = null;
        canvasView = null;
        closeDetail();
        detailBack.remove();
    }

    void load(boolean forceRefresh) {
        load(forceRefresh, true);
    }

    /** Loads the official current roadmap without re-fetching pending proposals. */
    void loadCurrent(boolean forceRefresh) {
        load(forceRefresh, false);
    }

    private void load(boolean forceRefresh, boolean withProposals) {
        if (released || owner.api == null || owner.session == null) return;
        if (proposalShowing && !forceRefresh) return;
        if (forceRefresh) proposalShowing = false;
        String projectId = owner.session.projectId == null ? "" : owner.session.projectId;
        boolean sameScope = scope.equals(loadedScope);
        if (!forceRefresh && loading && projectId.equals(loadedProjectId) && sameScope) return;
        if (!forceRefresh && doc != null && projectId.equals(loadedProjectId) && sameScope) {
            if (contentSlot.getChildCount() == 0) renderBody();
            if (proposalPanel != null && scope.isEmpty() && withProposals) proposalPanel.load(forceRefresh);
            return;
        }
        int gen = ++fetchGen;
        loading = true;
        loadedProjectId = projectId;
        loadedScope = scope;
        if (doc == null || forceRefresh) {
            replaceChild(contentSlot, new GraphLoadingView(
                    owner, str(R.string.roadmap_loading), str(R.string.roadmap_loading_hint)).withRetry(this));
        }
        String path = RoadmapScope.path(scope);
        ArkClient api = owner.api;
        Async.run(owner,
                forceRefresh ? Async.getFresh(api, path) : Async.get(api, path),
                raw -> handleLoaded(gen, forceRefresh, RoadmapModel.parseReply(raw)),
                err -> handleError(gen, err));
        if (proposalPanel != null) {
            if (scope.isEmpty()) {
                proposalPanel.setPreferredRun(preferredProposal);
                if (withProposals) proposalPanel.load(forceRefresh);
            } else {
                proposalPanel.setScopeVisible(false);
            }
        }
    }

    /** Preferred pending scheduled run to auto-show from a Home/Needs card (T-0822). */
    void setPreferredProposal(String run) {
        preferredProposal = run == null ? "" : run.trim();
        if (proposalPanel != null) proposalPanel.setPreferredRun(preferredProposal);
    }

    /** Shows a pending proposal's document directly (proposed/other-run preview), cancelling in-flight loads. */
    void showProposalDocument(JSONObject roadmapDoc) {
        if (roadmapDoc == null) return;
        proposalShowing = true;
        ++fetchGen;
        loading = false;
        RoadmapModel.Reply reply = RoadmapModel.parseReply(RoadmapProposal.documentReply(roadmapDoc));
        handleLoaded(fetchGen, true, reply);
    }

    private void handleLoaded(int gen, boolean forceRefresh, RoadmapModel.Reply reply) {
        if (gen != fetchGen || released || owner.isFinishing() || owner.isDestroyed()) return;
        loading = false;
        long revision = reply == null ? 0L : reply.revision;
        long projectRevision = reply == null ? 0L : reply.projectRevision;
        RoadmapModel.RoadmapDocument nextDoc = reply == null ? null : reply.document;
        boolean own = reply == null || reply.own;
        if (!forceRefresh && doc != null && revision == loadedRevision
                && projectRevision == loadedProjectRevision
                && nextDoc != null && contentSlot.getChildCount() > 0) return;
        loadedRevision = revision;
        loadedProjectRevision = projectRevision;
        doc = nextDoc;
        derived = !scope.isEmpty() && doc != null && !own;
        if (doc == null) {
            selectedLaneId = selectedPointId = "";
            closeDetail();
            showState(true, emptyTitle(), emptyHelp(), R.string.graph_refresh);
            return;
        }
        if (!selectedLaneId.isEmpty() && !doc.laneById.containsKey(selectedLaneId)) selectedLaneId = "";
        if (!selectedPointId.isEmpty() && !doc.pointById.containsKey(selectedPointId)) {
            selectedPointId = "";
            closeDetail();
        }
        renderBody();
        if (!selectedPointId.isEmpty() && doc.pointById.containsKey(selectedPointId)) {
            showDetail(doc.pointById.get(selectedPointId));
        }
    }

    private void handleError(int gen, ApiException err) {
        if (gen != fetchGen || released || owner.isFinishing() || owner.isDestroyed()) return;
        loading = false;
        if (err.isSignedOut()) { owner.signedOut(); return; }
        if (err.getStatus() == 404) {
            doc = null;
            closeDetail();
            showState(true, str(R.string.roadmap_unsupported_title),
                    str(R.string.roadmap_unsupported_help), R.string.graph_refresh);
            return;
        }
        if (doc != null) {
            owner.toastError(err);
            renderBody();
            return;
        }
        String msg = err.getMessage() == null ? str(R.string.retry) : err.getMessage();
        showState(false, null, msg, R.string.retry);
    }

    private void showState(boolean withIcon, String title, String message, int btnRes) {
        LinearLayout box = Ui.column(owner);
        box.setGravity(Gravity.CENTER);
        box.setPadding(dp(26), dp(34), dp(26), dp(34));
        if (withIcon) {
            ImageView icon = new ImageView(owner);
            icon.setImageResource(R.drawable.ic_web_route);
            icon.setColorFilter(Ui.muted(owner));
            box.addView(icon, mar(dp(34), dp(34), 0, 0, 0, 12));
        }
        if (title != null) {
            TextView tv = Ui.label(owner, title, 16f, Ui.text(owner), true);
            tv.setGravity(Gravity.CENTER);
            box.addView(tv, mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        TextView help = Ui.body(owner, message);
        help.setTextColor(Ui.muted(owner));
        help.setGravity(Gravity.CENTER);
        box.addView(help, mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 16));

        TextView btn = Ui.mediumLabel(owner, str(btnRes), 13f, Ui.accent(owner));
        btn.setPadding(dp(16), dp(8), dp(16), dp(8));
        btn.setBackground(Ui.rounded(Ui.accentSoft(owner), 0, owner, 999));
        btn.setTag("refresh");
        Ui.clickable(btn, this);
        box.addView(btn, Ui.lp(Ui.WRAP, Ui.WRAP));
        replaceChild(contentSlot, box);
    }

    private void renderBody() {
        if (doc == null) {
            showState(true, emptyTitle(), emptyHelp(), R.string.graph_refresh);
            return;
        }
        currentLayout = RoadmapModel.layoutPortrait(doc, selectedLaneId);

        ScrollView scroll = new ScrollView(owner);
        scroll.setFillViewport(true);
        LinearLayout col = Ui.column(owner);
        col.setPadding(0, dp(8), 0, dp(18));

        col.addView(buildHeaderCard(), mar(Ui.MATCH, Ui.WRAP, 12, 0, 12, 8));
        if (doc.lanes.size() > 1) col.addView(buildLaneFilterBar(), mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        if (currentLayout.visibleLanes.size() == 1) {
            RoadmapModel.Lane lane = currentLayout.visibleLanes.get(0);
            if (!lane.question.isEmpty()) {
                col.addView(buildLaneCard(lane, false), mar(Ui.MATCH, Ui.WRAP, 12, 2, 12, 6));
            }
        }
        canvasView = new RoadmapCanvasView(owner, this);
        canvasView.setLayoutData(currentLayout, selectedPointId);
        col.addView(canvasView, Ui.lp(Ui.MATCH, Ui.WRAP));
        col.addView(buildNowNextSection(currentLayout.visibleLanes), mar(Ui.MATCH, Ui.WRAP, 12, 2, 12, 6));

        scroll.addView(col, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        replaceChild(contentSlot, scroll);
    }

    private LinearLayout buildHeaderCard() {
        LinearLayout card = Ui.column(owner);
        card.setBackground(Ui.rounded(Ui.cardColor(owner), Ui.border(owner), owner, 12));
        card.setPadding(dp(12), dp(10), dp(12), dp(10));

        if (!doc.goal.isEmpty()) {
            LinearLayout row = Ui.row(owner);
            row.addView(Ui.label(owner, str(R.string.roadmap_goal), 13f, Ui.accent(owner), true),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
            TextView g = Ui.label(owner, doc.goal, 13f, Ui.text(owner), false);
            g.setLineSpacing(0f, 1.3f);
            row.addView(g, Ui.lp(0, Ui.WRAP, 1f));
            card.addView(row, mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        if (derived) {
            TextView note = Ui.label(owner, str(R.string.roadmap_derived), 11.5f, Ui.muted(owner), false);
            note.setLineSpacing(0f, 1.3f);
            card.addView(note, mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }

        LinearLayout l1 = Ui.row(owner);
        l1.setGravity(Gravity.CENTER_VERTICAL);
        int m = Ui.muted(owner);
        l1.addView(legendItem("start", str(R.string.roadmap_kind_start), m));
        l1.addView(legendItem("ok", str(R.string.roadmap_kind_ok), m));
        l1.addView(legendItem("fail", str(R.string.roadmap_kind_fail), Ui.semError(owner)));
        l1.addView(legendItem("turn", str(R.string.roadmap_kind_turn), m));
        card.addView(l1, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (doc.hasOwner || doc.hasUnlinked) {
            LinearLayout l2 = Ui.row(owner);
            l2.setGravity(Gravity.CENTER_VERTICAL);
            if (doc.hasOwner) {
                TextView p = Ui.label(owner, str(R.string.roadmap_owner_short), 10.5f, Ui.semComment(owner), true);
                p.setBackground(Ui.rounded(Ui.semCommentBg(owner), 0, owner, 6));
                p.setPadding(dp(5), dp(1), dp(5), dp(1));
                l2.addView(p, mar(Ui.WRAP, Ui.WRAP, 0, 0, 4, 0));
                l2.addView(Ui.oneLine(Ui.label(owner, str(R.string.roadmap_owner_legend), 11f, m, false)),
                        mar(Ui.WRAP, Ui.WRAP, 0, 0, 12, 0));
            }
            if (doc.hasUnlinked) l2.addView(legendItem("faint", str(R.string.roadmap_faint_short), m));
            card.addView(l2, mar(Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        return card;
    }

    private LinearLayout legendItem(String kind, String label, int tint) {
        LinearLayout item = Ui.row(owner);
        item.setGravity(Gravity.CENTER_VERTICAL);
        item.addView(new MarkerGlyphView(owner, kind, tint),
                mar(dp("faint".equals(kind) ? 18 : 14), dp(14), 0, 0, 3, 0));
        item.addView(Ui.oneLine(Ui.label(owner, label, 11f, Ui.muted(owner), false)),
                mar(Ui.WRAP, Ui.WRAP, 0, 0, 10, 0));
        return item;
    }

    private HorizontalScrollView buildLaneFilterBar() {
        HorizontalScrollView hsv = new HorizontalScrollView(owner);
        hsv.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(owner);
        row.setPadding(dp(12), dp(2), dp(12), dp(2));
        row.addView(laneChip(owner.getString(R.string.roadmap_all_lanes, doc.lanes.size()),
                0, selectedLaneId.isEmpty(), "lane_all"));
        for (RoadmapModel.Lane lane : doc.lanes) {
            row.addView(laneChip(lane.name, RoadmapCanvasView.laneColor(owner, lane.colorIndex),
                    lane.id.equals(selectedLaneId), "lane:" + lane.id));
        }
        hsv.addView(row);
        return hsv;
    }

    private LinearLayout laneChip(String label, int dotColor, boolean active, String tag) {
        LinearLayout chip = Ui.row(owner);
        chip.setGravity(Gravity.CENTER_VERTICAL);
        chip.setPadding(dp(10), dp(5), dp(10), dp(5));
        int accent = dotColor != 0 ? dotColor : Ui.accent(owner);
        chip.setBackground(Ui.rounded(
                active ? RoadmapCanvasView.withAlpha(accent, Ui.isDark(owner) ? 52 : 28) : Ui.cardColor(owner),
                active ? accent : Ui.border(owner), owner, 999));
        if (dotColor != 0) chip.addView(dotView(dotColor, 8), mar(dp(8), dp(8), 0, 0, 5, 0));
        chip.addView(Ui.oneLine(Ui.label(owner, label, 12f, active ? accent : Ui.text(owner), active)));
        chip.setTag(tag);
        Ui.clickable(chip, this);
        chip.setLayoutParams(mar(Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        return chip;
    }

    private LinearLayout buildLaneCard(RoadmapModel.Lane lane, boolean includeNowNext) {
        int hue = RoadmapCanvasView.laneColor(owner, lane.colorIndex);
        LinearLayout card = Ui.row(owner);
        card.setBackground(Ui.rounded(Ui.cardColor(owner), Ui.border(owner), owner, 10));
        card.setPadding(0, dp(9), dp(12), dp(9));

        View strip = new View(owner);
        strip.setBackgroundColor(hue);
        card.addView(strip, mar(dp(4), Ui.MATCH, 0, 0, 10, 0));

        LinearLayout body = Ui.column(owner);
        body.addView(Ui.oneLine(Ui.label(owner, lane.name, 13.5f, hue, true)), Ui.lp(Ui.MATCH, Ui.WRAP));
        if (!lane.question.isEmpty() && (!includeNowNext || currentLayout.visibleLanes.size() > 1)) {
            TextView q = Ui.label(owner, lane.question, includeNowNext ? 11.5f : 12.5f, Ui.muted(owner), false);
            q.setLineSpacing(0f, 1.25f);
            body.addView(q, mar(Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        if (includeNowNext) {
            if (!lane.now.isEmpty()) {
                TextView nowTv = Ui.label(owner, owner.getString(R.string.roadmap_now, lane.now), 12.5f, Ui.text(owner), false);
                nowTv.setLineSpacing(0f, 1.25f);
                body.addView(nowTv, mar(Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
            }
            if (!lane.next.isEmpty()) {
                TextView nextTv = Ui.label(owner, owner.getString(R.string.roadmap_next, lane.next), 12.5f, Ui.text(owner), true);
                nextTv.setLineSpacing(0f, 1.25f);
                body.addView(nextTv, mar(Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));
            }
            if (doc.lanes.size() > 1) {
                card.setTag("lane:" + lane.id);
                Ui.clickable(card, this);
            }
        }
        card.addView(body, Ui.lp(0, Ui.WRAP, 1f));
        return card;
    }

    private LinearLayout buildNowNextSection(List<RoadmapModel.Lane> visibleLanes) {
        LinearLayout wrap = Ui.column(owner);
        LinearLayout titleRow = Ui.row(owner);
        titleRow.setGravity(Gravity.CENTER_VERTICAL);
        titleRow.addView(Ui.label(owner, str(R.string.roadmap_now_next), 12.5f, Ui.muted(owner), true),
                mar(Ui.WRAP, Ui.WRAP, 2, 0, 8, 0));
        titleRow.addView(Ui.divider(owner), Ui.lp(0, Ui.hairline(owner), 1f));
        wrap.addView(titleRow, mar(Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));
        for (RoadmapModel.Lane lane : visibleLanes) {
            wrap.addView(buildLaneCard(lane, true), mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        return wrap;
    }

    private void selectLane(String laneId) {
        String next = laneId == null ? "" : laneId;
        if (next.equals(selectedLaneId)) return;
        selectedLaneId = next;
        renderBody();
        if (!selectedPointId.isEmpty() && currentLayout != null && !currentLayout.byId.containsKey(selectedPointId)) {
            selectedPointId = "";
            closeDetail();
        }
    }

    private void clearSelection() {
        selectedPointId = "";
        if (canvasView != null) canvasView.setSelectedPointId("");
        closeDetail();
    }

    private void closeDetail() {
        detailSlot.setVisibility(GONE);
        replaceChild(detailSlot, null);
        syncBackCallback();
    }

    private void showDetail(RoadmapModel.Point point) {
        if (point == null || doc == null) { closeDetail(); return; }
        RoadmapModel.Lane lane = doc.laneById.get(point.lane);
        int hue = RoadmapCanvasView.laneColor(owner, lane == null ? 0 : lane.colorIndex);

        LinearLayout container = Ui.column(owner);
        container.setBackgroundColor(Ui.cardColor(owner));
        container.setElevation(dp(6));
        container.addView(Ui.divider(owner));

        ScrollView scroll = new ScrollView(owner);
        LinearLayout body = Ui.column(owner);
        body.setPadding(dp(14), dp(10), dp(14), dp(12));

        LinearLayout head = Ui.row(owner);
        head.setGravity(Gravity.TOP);
        TextView title = Ui.label(owner, point.label, 14.5f, Ui.text(owner), true);
        title.setLineSpacing(0f, 1.25f);
        LayoutParams titleLp = mar(0, Ui.WRAP, 0, 2, 8, 0);
        titleLp.weight = 1f;
        head.addView(title, titleLp);

        TextView closeBtn = Ui.label(owner, "×", 20f, Ui.muted(owner), false);
        closeBtn.setGravity(Gravity.CENTER);
        closeBtn.setContentDescription(str(R.string.roadmap_close));
        closeBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(owner), 0, owner, 999));
        closeBtn.setTag("close");
        Ui.clickable(closeBtn, this);
        head.addView(closeBtn, Ui.lp(dp(30), dp(30)));
        body.addView(head, Ui.lp(Ui.MATCH, Ui.WRAP));

        StringBuilder meta = new StringBuilder();
        if (lane != null && !lane.name.isEmpty()) meta.append(lane.name).append(" · ");
        if (!point.date.isEmpty()) meta.append(point.date).append(" · ");
        meta.append(kindLabel(point.kind));
        if (point.owner) meta.append(" · ").append(str(R.string.roadmap_owner));

        LinearLayout metaRow = Ui.row(owner);
        metaRow.setGravity(Gravity.CENTER_VERTICAL);
        metaRow.addView(dotView(hue, 7), mar(dp(7), dp(7), 0, 0, 6, 0));
        metaRow.addView(Ui.label(owner, meta.toString(), 12f,
                point.owner ? Ui.semComment(owner) : Ui.muted(owner), point.owner), Ui.lp(0, Ui.WRAP, 1f));
        body.addView(metaRow, mar(Ui.MATCH, Ui.WRAP, 0, 4, 0, 6));

        if (!point.note.isEmpty()) {
            TextView noteTv = Ui.label(owner, point.note, 13.5f, Ui.text(owner), false);
            noteTv.setLineSpacing(0f, 1.35f);
            noteTv.setTextIsSelectable(true);
            body.addView(noteTv, mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        List<String> inferred = RoadmapModel.inferredFromLabels(point, doc);
        if (!inferred.isEmpty()) {
            TextView warnTv = Ui.label(owner,
                    owner.getString(R.string.roadmap_unlinked, TextUtils.join(" / ", inferred)),
                    12f, Ui.muted(owner), false);
            warnTv.setLineSpacing(0f, 1.25f);
            body.addView(warnTv, mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        if (!point.units.isEmpty()) {
            body.addView(Ui.label(owner, str(R.string.roadmap_sources), 11.5f, Ui.muted(owner), true),
                    mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 5));
            for (RoadmapModel.SourceUnit unit : point.units) {
                body.addView(buildSourceRow(unit), mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 5));
            }
        }

        scroll.addView(body);
        detailMaxH = Math.min(dp(260), Math.round(owner.getResources().getDisplayMetrics().heightPixels * 0.40f));
        container.addView(scroll, new LayoutParams(Ui.MATCH, Ui.WRAP));
        scroll.addOnLayoutChangeListener(this);

        replaceChild(detailSlot, container);
        detailSlot.setVisibility(VISIBLE);
        syncBackCallback();
    }

    private View buildSourceRow(RoadmapModel.SourceUnit unit) {
        if (!unit.found) {
            TextView missing = Ui.label(owner, owner.getString(R.string.roadmap_missing, unit.uid), 12.5f, Ui.muted(owner), false);
            missing.setPadding(dp(10), dp(7), dp(10), dp(7));
            missing.setBackground(Ui.rounded(Ui.codeBg(owner), Ui.border(owner), owner, 8));
            return missing;
        }
        LinearLayout row = Ui.row(owner);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(dp(10), dp(7), dp(10), dp(7));
        row.setBackground(Ui.rounded(Ui.accentSoft(owner), Ui.border(owner), owner, 8));
        row.addView(Ui.label(owner, unit.uid, 12.5f, Ui.accent(owner), true), mar(Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        row.addView(Ui.oneLine(Ui.label(owner, unit.title.isEmpty() ? str(R.string.graph_open) : unit.title,
                12.5f, Ui.text(owner), false)), Ui.lp(0, Ui.WRAP, 1f));
        row.addView(Ui.label(owner, "›", 16f, Ui.accent(owner), false), mar(Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        row.setTag(unit);
        Ui.clickable(row, this);
        return row;
    }

    private View dotView(int color, int sizeDp) {
        View dot = new View(owner);
        GradientDrawable gd = new GradientDrawable();
        gd.setShape(GradientDrawable.OVAL);
        gd.setColor(color);
        dot.setBackground(gd);
        dot.setMinimumWidth(dp(sizeDp));
        return dot;
    }

    private String kindLabel(String kind) {
        if ("start".equals(kind)) return str(R.string.roadmap_kind_start);
        if ("fail".equals(kind)) return str(R.string.roadmap_kind_fail);
        if ("turn".equals(kind)) return str(R.string.roadmap_kind_turn);
        return str(R.string.roadmap_kind_ok);
    }

    private String emptyTitle() {
        return str(scope.isEmpty() ? R.string.roadmap_empty : R.string.roadmap_empty_scoped);
    }

    private String emptyHelp() {
        return str(scope.isEmpty() ? R.string.roadmap_empty_help : R.string.roadmap_empty_scoped_help);
    }

    private static String normalizeScope(String value) {
        return value == null ? "" : value.trim();
    }

    private String str(int res) { return owner.getString(res); }
    private int dp(int v) { return Ui.dp(owner, v); }
    private LayoutParams mar(int w, int h, int l, int t, int r, int b) { return Ui.margins(owner, w, h, l, t, r, b); }

    private static void replaceChild(FrameLayout slot, View next) {
        while (slot.getChildCount() > 0) slot.removeViewAt(slot.getChildCount() - 1);
        if (next != null) slot.addView(next, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
    }
}
