/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;
import android.content.Context;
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
import com.masteryip.arkstudio.model.RoadmapClarity;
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
            int[] res = {R.string.simple_map_mode_roadmap, R.string.graph_map, R.string.roadmap_view_timeline};
            String[] tags = {"tab_roadmap", "tab_graph", "tab_gantt"};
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
            int activeIdx = mode == GraphModel.Mode.ROADMAP ? 0 : (mode == GraphModel.Mode.GANTT ? 2 : 1);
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
    private final BaseActivity owner;
    private final Consumer<RoadmapModel.SourceUnit> onOpenUnit;
    private final FrameLayout contentSlot;
    private final FrameLayout detailSlot;
    private final OnBackPressedCallback detailBack;
    private RoadmapProposalPanel proposalPanel;
    private RoadmapScheduleRunUi scheduleRunUi;
    private boolean proposalShowing;
    private String preferredProposal = "";
    private RoadmapProposal.Highlight activeHighlight;
    private RoadmapModel.RoadmapDocument doc;
    private RoadmapModel.PortraitLayout currentLayout;
    private RoadmapCanvasView canvasView;
    private String loadedProjectId = "", loadedScope = "", selectedLaneId = "", selectedPointId = "";
    private boolean goalExpanded;
    private String scope = "";
    private long loadedRevision = -1L, loadedProjectRevision = -1L;
    private int fetchGen, detailMaxH;
    private boolean loading, derived, released, lastCompact = true;
    private MapGuidanceUi.EmptyHost emptyHost;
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
        scheduleRunUi = new RoadmapScheduleRunUi(owner, this);
        proposalPanel = new RoadmapProposalPanel(owner, this);
        proposalPanel.setScheduleRunUi(scheduleRunUi);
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
        if (scheduleRunUi != null) scheduleRunUi.setVisible(visibility == VISIBLE);
        syncBackCallback();
    }
    private void syncBackCallback() {
        if (detailBack != null && detailSlot != null) detailBack.setEnabled(getVisibility() == VISIBLE && detailSlot.getVisibility() == VISIBLE);
    }
    @Override
    protected void onConfigurationChanged(android.content.res.Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        if (doc != null && canvasView != null && phoneCompact(newConfig) != lastCompact) renderBody(false);
    }
    @Override
    public void onClick(View v) {
        Object tag = v.getTag();
        if ("refresh".equals(tag)) load(true);
        else if ("close".equals(tag)) clearSelection();
        else if ("info".equals(tag)) showInfoSheet();
        else if ("goal_toggle".equals(tag)) { goalExpanded = !goalExpanded; renderBody(); }
        else if ("zoom_in".equals(tag)) { if (canvasView != null) canvasView.zoomIn(); }
        else if ("zoom_out".equals(tag)) { if (canvasView != null) canvasView.zoomOut(); }
        else if ("zoom_fit".equals(tag)) { if (canvasView != null) canvasView.resetZoom(); }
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
        if (canvasView != null) canvasView.post(() -> { if (canvasView != null) canvasView.revealPoint(point.id); });
    }
    @Override
    public void onLayoutChange(View v, int l, int t, int r, int b, int ol, int ot, int or, int ob) {
        if (detailMaxH > 0 && b - t > detailMaxH) {
            LayoutParams lp = (LayoutParams) v.getLayoutParams();
            if (lp.height != detailMaxH) { lp.height = detailMaxH; v.setLayoutParams(lp); }
        }
    }
    void setEmptyHost(MapGuidanceUi.EmptyHost host) { emptyHost = host; }
    void refreshEmptyIfNeeded() { if (doc == null && !loading && contentSlot.getChildCount() > 0) showEmpty(); }
    private void showEmpty() {
        if (emptyHost != null) replaceChild(contentSlot, MapGuidanceUi.buildEmptyRoadmapCard(owner, scope, emptyHost, this));
        else showState(true, emptyTitle(), emptyHelp(), R.string.refresh);
    }
    /** Changes the roadmap scope; a different scope reloads from scratch. */
    void setScope(String next) {
        String normalized = normalizeScope(next);
        if (normalized.equals(scope)) return;
        scope = normalized;
        reset();
    }
    void reset() {
        proposalShowing = false; preferredProposal = ""; activeHighlight = null;
        if (proposalPanel != null) proposalPanel.reset();
        if (scheduleRunUi != null) scheduleRunUi.reset();
        ++fetchGen;
        loading = false;
        doc = null;
        currentLayout = null;
        canvasView = null;
        derived = false;
        loadedProjectId = loadedScope = selectedLaneId = selectedPointId = "";
        goalExpanded = false;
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
        if (scheduleRunUi != null) scheduleRunUi.release();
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
        if (forceRefresh) { proposalShowing = false; activeHighlight = null; }
        String projectId = owner.session.projectId == null ? "" : owner.session.projectId;
        boolean sameScope = scope.equals(loadedScope);
        if (!forceRefresh && loading && projectId.equals(loadedProjectId) && sameScope) return;
        if (!forceRefresh && doc != null && projectId.equals(loadedProjectId) && sameScope) {
            if (contentSlot.getChildCount() == 0) renderBody();
            if (proposalPanel != null && scope.isEmpty() && withProposals) proposalPanel.load(forceRefresh);
            if (scheduleRunUi != null) scheduleRunUi.load(forceRefresh);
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
        if (scheduleRunUi != null) scheduleRunUi.load(forceRefresh);
    }

    /** Preferred pending scheduled run to auto-show from a Home/Needs card (T-0822). */
    void setPreferredProposal(String run) {
        preferredProposal = run == null ? "" : run.trim();
        if (proposalPanel != null) proposalPanel.setPreferredRun(preferredProposal);
    }

    /** Clears preferred proposal run so post-acceptance reloads never resurrect accepted suggestions. */
    void clearPreferredProposal() { preferredProposal = ""; }

    void clearProposalPreview() {
        proposalShowing = false; activeHighlight = null;
        if (canvasView != null) canvasView.setHighlight(null);
    }

    /** Shows a pending proposal's document directly (preserving viewport zoom/pan when toggling views). */
    void showProposalDocument(JSONObject roadmapDoc, RoadmapProposal.Highlight hl, boolean preserveViewport) {
        if (roadmapDoc == null) return;
        proposalShowing = true; activeHighlight = hl; ++fetchGen; loading = false;
        handleLoaded(fetchGen, true, RoadmapModel.parseReply(RoadmapProposal.documentReply(roadmapDoc)), preserveViewport);
    }

    private void handleLoaded(int gen, boolean forceRefresh, RoadmapModel.Reply reply) {
        handleLoaded(gen, forceRefresh, reply, false);
    }

    private void handleLoaded(int gen, boolean forceRefresh, RoadmapModel.Reply reply, boolean preserveViewport) {
        if (gen != fetchGen || released || owner.isFinishing() || owner.isDestroyed()) return;
        loading = false;
        long revision = reply == null ? 0L : reply.revision;
        long projectRevision = reply == null ? 0L : reply.projectRevision;
        RoadmapModel.RoadmapDocument nextDoc = reply == null ? null : reply.document;
        boolean own = reply == null || reply.own;
        if (!forceRefresh && doc != null && revision == loadedRevision
                && projectRevision == loadedProjectRevision
                && nextDoc != null && contentSlot.getChildCount() > 0) return;
        loadedRevision = revision; loadedProjectRevision = projectRevision;
        doc = nextDoc; derived = !scope.isEmpty() && doc != null && !own;
        if (doc == null) { selectedLaneId = selectedPointId = ""; closeDetail(); showEmpty(); return; }
        if (!selectedLaneId.isEmpty() && !doc.laneById.containsKey(selectedLaneId)) selectedLaneId = "";
        if (!selectedPointId.isEmpty() && !doc.pointById.containsKey(selectedPointId)) { selectedPointId = ""; closeDetail(); }
        renderBody(preserveViewport);
        if (!selectedPointId.isEmpty() && doc.pointById.containsKey(selectedPointId)) showDetail(doc.pointById.get(selectedPointId));
    }

    private void handleError(int gen, ApiException err) {
        if (gen != fetchGen || released || owner.isFinishing() || owner.isDestroyed()) return;
        loading = false;
        if (err.isSignedOut()) { owner.signedOut(); return; }
        if (err.getStatus() == 404) {
            doc = null;
            closeDetail();
            showState(true, str(R.string.roadmap_unsupported_title),
                    str(R.string.roadmap_unsupported_help), R.string.refresh);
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

    private void renderBody() { renderBody(false); }

    private void renderBody(boolean preserveViewport) {
        if (doc == null) { showEmpty(); return; }
        boolean keep = preserveViewport && canvasView != null;
        float savedZoom = keep ? canvasView.getZoom() : RoadmapClarity.DEFAULT_ZOOM;
        float savedPanX = keep ? canvasView.getPanX() : 0f;
        float savedPanY = keep ? canvasView.getPanY() : 0f;
        currentLayout = RoadmapModel.layoutPortrait(doc, selectedLaneId);
        boolean compact = phoneCompact();
        lastCompact = compact;
        LinearLayout col = Ui.column(owner);
        col.setPadding(0, dp(4), 0, 0);
        col.addView(buildCompactHeader(), mar(Ui.MATCH, Ui.WRAP, 10, 0, 10, 4));
        if (doc.lanes.size() > 1) col.addView(buildLaneFilterBar(), mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        canvasView = new RoadmapCanvasView(owner, this);
        canvasView.setCompact(compact);
        canvasView.setHighlight(activeHighlight);
        canvasView.setLayoutData(currentLayout, selectedPointId, false);
        if (keep) canvasView.restoreViewport(savedZoom, savedPanX, savedPanY);
        FrameLayout host = new FrameLayout(owner);
        host.addView(canvasView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        LinearLayout bar = RoadmapZoomBar.build(owner, this);
        FrameLayout.LayoutParams zlp = new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        zlp.setMargins(0, 0, dp(8), dp(10));
        host.addView(bar, zlp);
        col.addView(host, Ui.lp(Ui.MATCH, 0, 1f));
        replaceChild(contentSlot, col);
    }

    private boolean phoneCompact() { return phoneCompact(owner.getResources().getConfiguration()); }
    private static boolean phoneCompact(android.content.res.Configuration c) {
        return RoadmapClarity.useCompactLayout(c.screenWidthDp, c.screenHeightDp, c.smallestScreenWidthDp);
    }

    private LinearLayout buildCompactHeader() {
        LinearLayout card = Ui.column(owner);
        card.setBackground(Ui.rounded(Ui.cardColor(owner), Ui.border(owner), owner, 10));
        card.setPadding(dp(10), dp(5), dp(10), dp(5));
        LinearLayout row = Ui.row(owner);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.addView(Ui.label(owner, str(R.string.roadmap_goal), 12f, Ui.accent(owner), true),
                mar(Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
        row.addView(Ui.oneLine(Ui.label(owner, doc.goal.isEmpty() ? "—" : doc.goal, 12.5f, Ui.text(owner), false)),
                Ui.lp(0, Ui.WRAP, 1f));
        if (!doc.goal.isEmpty()) row.addView(Ui.label(owner, goalExpanded ? "▴" : "▾", 11.5f, Ui.muted(owner), false),
                mar(Ui.WRAP, Ui.WRAP, 4, 0, 4, 0));
        if (scheduleRunUi != null) scheduleRunUi.attachHeaderTrigger(row);
        TextView info = Ui.label(owner, str(R.string.roadmap_info), 11.5f, Ui.accent(owner), true);
        info.setPadding(dp(8), dp(3), dp(8), dp(3));
        info.setBackground(Ui.rounded(Ui.accentSoft(owner), 0, owner, 999));
        info.setTag("info");
        Ui.clickable(info, this);
        row.addView(info);
        if (!doc.goal.isEmpty()) { row.setTag("goal_toggle"); Ui.clickable(row, this); }
        card.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (goalExpanded && !doc.goal.isEmpty()) {
            TextView full = Ui.label(owner, doc.goal, 13f, Ui.text(owner), false);
            full.setLineSpacing(0f, 1.3f);
            card.addView(full, mar(Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        if (derived) {
            TextView note = Ui.label(owner, str(R.string.roadmap_derived), 11.5f, Ui.muted(owner), false);
            note.setLineSpacing(0f, 1.3f);
            card.addView(note, mar(Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        return card;
    }

    private void showInfoSheet() {
        if (doc == null) return;
        LinearLayout container = Ui.column(owner);
        container.setBackgroundColor(Ui.cardColor(owner));
        container.setElevation(dp(6));
        container.addView(Ui.divider(owner));
        LinearLayout head = Ui.row(owner);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.setPadding(dp(14), dp(8), dp(14), dp(4));
        head.addView(Ui.label(owner, str(R.string.roadmap_info_title), 15f, Ui.text(owner), true),
                Ui.lp(0, Ui.WRAP, 1f));
        TextView close = Ui.label(owner, "×", 20f, Ui.muted(owner), false);
        close.setGravity(Gravity.CENTER);
        close.setContentDescription(str(R.string.roadmap_close));
        close.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(owner), 0, owner, 999));
        close.setTag("close");
        Ui.clickable(close, this);
        head.addView(close, Ui.lp(dp(30), dp(30)));
        container.addView(head, Ui.lp(Ui.MATCH, Ui.WRAP));
        ScrollView scroll = new ScrollView(owner);
        LinearLayout body = Ui.column(owner);
        body.setPadding(dp(14), dp(4), dp(14), dp(12));
        body.addView(buildHeaderCard(), mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        if (currentLayout.visibleLanes.size() == 1) {
            RoadmapModel.Lane lane = currentLayout.visibleLanes.get(0);
            if (!lane.subtitle().isEmpty()) body.addView(buildLaneCard(lane, false), mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        body.addView(buildNowNextSection(currentLayout.visibleLanes), mar(Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        scroll.addView(body);
        container.addView(scroll, new LayoutParams(Ui.MATCH, Ui.WRAP));
        detailMaxH = Math.min(dp(420), Math.round(owner.getResources().getDisplayMetrics().heightPixels * 0.55f));
        scroll.addOnLayoutChangeListener(this);
        replaceChild(detailSlot, container);
        detailSlot.setVisibility(VISIBLE);
        syncBackCallback();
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

        if (currentLayout != null && currentLayout.hasActiveBranchTail) {
            card.addView(legendItem("active_branch", str(R.string.roadmap_active_tail_legend), m),
                    mar(Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        if (currentLayout != null && currentLayout.hasStalled) {
            card.addView(legendItem("stalled", str(R.string.roadmap_stalled_legend), RoadmapStalledUi.errorFg(owner)),
                    mar(Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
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
        RoadmapDiffUi.appendLegend(owner, card, activeHighlight);
        return card;
    }

    private LinearLayout legendItem(String kind, String label, int tint) {
        LinearLayout item = Ui.row(owner);
        item.setGravity(Gravity.CENTER_VERTICAL);
        int wDp = ("stalled".equals(kind) ? 24 : ("faint".equals(kind) || "active_branch".equals(kind) ? 18 : 14));
        item.addView(new RoadmapStalledUi.MarkerGlyphView(owner, kind, tint),
                mar(dp(wDp), dp(14), 0, 0, 3, 0));
        item.addView(Ui.oneLine(Ui.label(owner, label, 11f,
                "stalled".equals(kind) ? RoadmapStalledUi.errorFg(owner) : Ui.muted(owner), "stalled".equals(kind))),
                mar(Ui.WRAP, Ui.WRAP, 0, 0, 10, 0));
        return item;
    }

    private HorizontalScrollView buildLaneFilterBar() {
        HorizontalScrollView hsv = new HorizontalScrollView(owner);
        hsv.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(owner);
        row.setPadding(dp(10), dp(1), dp(10), dp(1));
        row.addView(laneChip(owner.getString(R.string.roadmap_all_lanes, doc.lanes.size()),
                0, selectedLaneId.isEmpty(), false, RoadmapProposal.Highlight.NONE, "lane_all"));
        for (RoadmapModel.Lane lane : doc.lanes) {
            RoadmapModel.LaneState ls = currentLayout == null ? null : currentLayout.laneStates.get(lane.id);
            int lDiff = activeHighlight == null ? RoadmapProposal.Highlight.NONE : activeHighlight.laneDiff(lane.id);
            row.addView(laneChip(lane.name, RoadmapCanvasView.laneColor(owner, lane.colorIndex),
                    lane.id.equals(selectedLaneId), ls != null && ls.stalled, lDiff, "lane:" + lane.id));
        }
        hsv.addView(row);
        return hsv;
    }

    private LinearLayout laneChip(String label, int dotColor, boolean active, boolean stalled, int diff, String tag) {
        LinearLayout chip = Ui.row(owner);
        chip.setGravity(Gravity.CENTER_VERTICAL);
        chip.setPadding(dp(8), dp(3), dp(8), dp(3));
        int accent = dotColor != 0 ? dotColor : Ui.accent(owner);
        boolean hasDiff = diff != RoadmapProposal.Highlight.NONE;
        int bg = active ? RoadmapCanvasView.withAlpha(accent, Ui.isDark(owner) ? 52 : 28)
                : (hasDiff ? RoadmapDiffUi.laneHeaderFill(owner, diff) : (stalled ? RoadmapStalledUi.laneTint(owner) : Ui.cardColor(owner)));
        int strokeCol = active ? accent : (hasDiff ? RoadmapDiffUi.laneHeaderBorder(owner, diff) : (stalled ? RoadmapStalledUi.badgeBorder(owner) : Ui.border(owner)));
        chip.setBackground(Ui.rounded(bg, strokeCol, owner, 999));
        if (dotColor != 0) chip.addView(dotView(dotColor, 7), mar(dp(7), dp(7), 0, 0, 4, 0));
        chip.addView(Ui.oneLine(Ui.label(owner, label, 11.5f, active ? accent : Ui.text(owner), active)));
        if (hasDiff) {
            chip.addView(Ui.oneLine(Ui.mediumLabel(owner, diff == RoadmapProposal.Highlight.ADDED ? "+" : "−",
                    11f, RoadmapDiffUi.accentColor(owner, diff))), mar(Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
        } else if (stalled) {
            chip.addView(RoadmapStalledUi.stalledBadgeView(owner, 9.5f), mar(Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
        }
        chip.setTag(tag);
        Ui.clickable(chip, this);
        chip.setLayoutParams(mar(Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
        return chip;
    }

    private LinearLayout buildLaneCard(RoadmapModel.Lane lane, boolean includeNowNext) {
        int hue = RoadmapCanvasView.laneColor(owner, lane.colorIndex);
        RoadmapModel.LaneState ls = currentLayout == null ? null : currentLayout.laneStates.get(lane.id);
        boolean stalled = ls != null && ls.stalled;
        LinearLayout card = Ui.row(owner);
        card.setBackground(Ui.rounded(stalled ? RoadmapStalledUi.laneTint(owner) : Ui.cardColor(owner),
                stalled ? RoadmapStalledUi.badgeBorder(owner) : Ui.border(owner), owner, 10));
        card.setPadding(0, dp(9), dp(12), dp(9));

        View strip = new View(owner);
        strip.setBackgroundColor(stalled ? RoadmapStalledUi.errorFg(owner) : hue);
        card.addView(strip, mar(dp(4), Ui.MATCH, 0, 0, 10, 0));

        LinearLayout body = Ui.column(owner);
        LinearLayout nameRow = Ui.row(owner);
        nameRow.setGravity(Gravity.CENTER_VERTICAL);
        nameRow.addView(Ui.oneLine(Ui.label(owner, lane.name, 13.5f, hue, true)), Ui.lp(0, Ui.WRAP, 1f));
        if (stalled) {
            nameRow.addView(RoadmapStalledUi.stalledBadgeView(owner, 10f), mar(Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        body.addView(nameRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (stalled) {
            TextView hint = Ui.label(owner, RoadmapStalledUi.stalledHint(owner, ls.stalledDays, ls.lastDate),
                    11.5f, RoadmapStalledUi.errorFg(owner), false);
            hint.setLineSpacing(0f, 1.2f);
            body.addView(hint, mar(Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        String subtitle = lane.subtitle();
        if (!subtitle.isEmpty() && (!includeNowNext || currentLayout.visibleLanes.size() > 1)) {
            TextView q = Ui.label(owner, subtitle, includeNowNext ? 11.5f : 12.5f, Ui.muted(owner), false);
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
        RoadmapModel.PlacedPoint placed = currentLayout == null ? null : currentLayout.byId.get(point.id);
        RoadmapModel.LaneState ls = placed != null ? placed.laneState
                : (currentLayout == null ? null : currentLayout.laneStates.get(point.lane));
        RoadmapModel.BranchState bs = placed == null ? null : placed.branchState;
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
        boolean compact = phoneCompact();
        TextView title = Ui.label(owner, point.label, 14.5f, Ui.text(owner), true);
        title.setLineSpacing(0f, 1.25f);
        LayoutParams titleLp = mar(0, Ui.WRAP, 0, 2, 8, 0);
        titleLp.weight = 1f;
        head.addView(title, titleLp);
        TextView diffBadge = activeHighlight == null ? null : RoadmapDiffUi.badgeView(owner, activeHighlight.pointDiff(point));
        if (diffBadge != null) head.addView(diffBadge, mar(Ui.WRAP, Ui.WRAP, 0, 2, 6, 0));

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
        meta.append(kindLabel(point.displayKind()));
        if (point.owner) meta.append(" · ").append(str(R.string.roadmap_owner));

        LinearLayout metaRow = Ui.row(owner);
        metaRow.setGravity(Gravity.CENTER_VERTICAL);
        metaRow.addView(dotView(hue, 7), mar(dp(7), dp(7), 0, 0, 6, 0));
        metaRow.addView(Ui.label(owner, meta.toString(), 12f,
                point.owner ? Ui.semComment(owner) : Ui.muted(owner), point.owner), Ui.lp(0, Ui.WRAP, 1f));
        body.addView(metaRow, mar(Ui.MATCH, Ui.WRAP, 0, 4, 0, 6));

        RoadmapStalledUi.appendDetailStatus(owner, body, ls, bs, hue);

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
        detailMaxH = Math.min(dp(compact ? 340 : 260), Math.round(owner.getResources().getDisplayMetrics().heightPixels * (compact ? 0.50f : 0.40f)));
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
        return str("merge".equals(kind) ? R.string.roadmap_kind_merge : R.string.roadmap_kind_ok);
    }

    private String emptyTitle() { return str(scope.isEmpty() ? R.string.roadmap_empty : R.string.roadmap_empty_scoped); }
    private String emptyHelp() { return str(scope.isEmpty() ? R.string.roadmap_empty_help : R.string.roadmap_empty_scoped_help); }
    private static String normalizeScope(String value) { return value == null ? "" : value.trim(); }
    private String str(int res) { return owner.getString(res); }
    private int dp(int v) { return Ui.dp(owner, v); }
    private LayoutParams mar(int w, int h, int l, int t, int r, int b) { return Ui.margins(owner, w, h, l, t, r, b); }
    private static void replaceChild(FrameLayout slot, View next) {
        while (slot.getChildCount() > 0) slot.removeViewAt(slot.getChildCount() - 1);
        if (next != null) slot.addView(next, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
    }
}
