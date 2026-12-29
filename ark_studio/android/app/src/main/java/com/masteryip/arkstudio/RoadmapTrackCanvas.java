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
import android.graphics.RectF;
import android.text.StaticLayout;
import android.text.TextPaint;

import com.masteryip.arkstudio.model.RoadmapClarity;
import com.masteryip.arkstudio.model.RoadmapLanePack;
import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Phone vertical Roadmap (newest at top, oldest at bottom) in Desktop/Web visual language (T-1181):
 * reuses swimlane columns across sequential non-overlapping lanes via {@link RoadmapLanePack},
 * keeps readable column widths with subway-style parallel branch rails (never splitting 92dp per
 * branch), pins descending date-band labels while scrolling, and draws per-column Now/Next above
 * the top NOW rail with upward arrows / stalled pause bars and terminal stop bars.
 */
final class RoadmapTrackCanvas {
    private static final class NodeGeom {
        final RoadmapModel.PlacedPoint placed;
        final float x, y, labelLeft, labelTop, labelW;
        final boolean centered;
        final RectF hit;
        final List<String> labelLines;
        final float lineH;

        NodeGeom(RoadmapModel.PlacedPoint placed, float x, float y, float labelLeft, float labelTop,
                 float labelW, boolean centered, RectF hit, List<String> labelLines, float lineH) {
            this.placed = placed; this.x = x; this.y = y;
            this.labelLeft = labelLeft; this.labelTop = labelTop; this.labelW = labelW;
            this.centered = centered; this.hit = hit; this.labelLines = labelLines; this.lineH = lineH;
        }
    }

    private static final class BandGeom {
        final float topY;
        float bottomY;
        final String label;
        BandGeom(float topY, String label) { this.topY = topY; this.bottomY = topY; this.label = label; }
    }

    private static final class LaneSegGeom {
        final RoadmapModel.Lane lane;
        final int colorIndex;
        final boolean active, stalled, dropped, merged;
        final StaticLayout nameLayout, subLayout;
        float topY, bottomY, cardH;
        boolean hasPoints;

        LaneSegGeom(RoadmapModel.Lane lane, boolean active, boolean stalled, boolean dropped,
                    boolean merged, StaticLayout nameLayout, StaticLayout subLayout) {
            this.lane = lane; this.colorIndex = lane.colorIndex;
            this.active = active; this.stalled = stalled; this.dropped = dropped; this.merged = merged;
            this.nameLayout = nameLayout; this.subLayout = subLayout;
            this.topY = Float.MAX_VALUE; this.bottomY = 0f;
        }
    }

    private static final class ColGeom {
        final int trackIndex;
        final float left, right, width;
        final int routeCount;
        final boolean shared;
        final RoadmapModel.Lane headerLane;
        final int headerColorIndex;
        final boolean headerStalled;
        final StaticLayout headerName, nowNext;
        final List<Integer> sortedRouteTracks;
        final Map<Integer, Integer> routeSlotByBranch;
        final List<LaneSegGeom> segments = new ArrayList<>();

        ColGeom(int trackIndex, float left, float right, int routeCount, boolean shared,
                RoadmapModel.Lane headerLane, int headerColorIndex, boolean headerStalled,
                StaticLayout headerName, StaticLayout nowNext,
                List<Integer> sortedRouteTracks, Map<Integer, Integer> routeSlotByBranch) {
            this.trackIndex = trackIndex; this.left = left; this.right = right; this.width = right - left;
            this.routeCount = Math.max(1, routeCount); this.shared = shared;
            this.headerLane = headerLane; this.headerColorIndex = headerColorIndex; this.headerStalled = headerStalled;
            this.headerName = headerName; this.nowNext = nowNext;
            this.sortedRouteTracks = sortedRouteTracks; this.routeSlotByBranch = routeSlotByBranch;
        }

        float railX(int branchTrack, float density) {
            if (routeCount <= 1) return left + width * 0.5f;
            int slot = routeSlotByBranch.getOrDefault(branchTrack, 0);
            return left + 18f * density + slot * RoadmapClarity.BRANCH_RAIL_STEP_DP * density;
        }
    }

    private static final class BranchBadgeGeom {
        final RoadmapModel.BranchState branch;
        final int colorIndex;
        final float x, y, maxW;
        BranchBadgeGeom(RoadmapModel.BranchState branch, int colorIndex, float x, float y, float maxW) {
            this.branch = branch; this.colorIndex = colorIndex; this.x = x; this.y = y; this.maxW = maxW;
        }
    }

    private final Context context;
    private final float density;
    private final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint stroke = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint edge = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint dashed = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint stalledDash = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint guide = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint labelPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint laneNamePaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint laneSubPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint badgePaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint branchNamePaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint datePaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint nowPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint ownerPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final Path path = new Path();
    private final RectF r = new RectF();

    private RoadmapModel.PortraitLayout layout;
    private RoadmapProposal.Highlight highlight;
    private final List<NodeGeom> nodes = new ArrayList<>();
    private final Map<String, NodeGeom> byId = new HashMap<>();
    private final List<BandGeom> bands = new ArrayList<>();
    private final List<ColGeom> cols = new ArrayList<>();
    private final List<BranchBadgeGeom> branchBadges = new ArrayList<>();
    private final Map<String, Integer> branchColors = new HashMap<>();
    private boolean branchColorsValid, branchColorsDark;
    private int measuredViewport, contentWidthPx, totalHeightPx;
    private float axisW, plotLeft, plotRight, headerH, summaryY, summaryH, tailY, gridBottomY;

    RoadmapTrackCanvas(Context context) {
        this.context = context;
        density = context.getResources().getDisplayMetrics().density;
        fill.setStyle(Paint.Style.FILL);
        stroke.setStyle(Paint.Style.STROKE);
        stroke.setStrokeCap(Paint.Cap.ROUND); stroke.setStrokeJoin(Paint.Join.ROUND);
        edge.setStyle(Paint.Style.STROKE);
        edge.setStrokeCap(Paint.Cap.ROUND); edge.setStrokeJoin(Paint.Join.ROUND);
        dashed.setStyle(Paint.Style.STROKE);
        dashed.setStrokeCap(Paint.Cap.ROUND); dashed.setStrokeJoin(Paint.Join.ROUND);
        dashed.setPathEffect(new DashPathEffect(new float[]{dp(4f), dp(4f)}, 0f));
        stalledDash.setStyle(Paint.Style.STROKE);
        stalledDash.setStrokeCap(Paint.Cap.ROUND); stalledDash.setStrokeJoin(Paint.Join.ROUND);
        stalledDash.setPathEffect(new DashPathEffect(new float[]{dp(5f), dp(4f)}, 0f));
        guide.setStyle(Paint.Style.STROKE);
        labelPaint.setTypeface(Ui.regular(context));
        labelPaint.setTextSize(sp(RoadmapClarity.NODE_LABEL_SP));
        laneNamePaint.setTypeface(Ui.bold(context));
        laneNamePaint.setTextSize(sp(RoadmapClarity.LANE_NAME_SP));
        laneSubPaint.setTypeface(Ui.regular(context));
        laneSubPaint.setTextSize(sp(8.6f));
        badgePaint.setTypeface(Ui.bold(context)); badgePaint.setTextSize(sp(8.5f));
        branchNamePaint.setTypeface(Ui.medium(context)); branchNamePaint.setTextSize(sp(8.8f));
        datePaint.setTypeface(Ui.regular(context)); datePaint.setTextSize(sp(9.5f));
        nowPaint.setTypeface(Ui.regular(context)); nowPaint.setTextSize(sp(9.5f));
        ownerPaint.setTypeface(Ui.medium(context)); ownerPaint.setTextSize(sp(8.8f));
    }

    void setHighlight(RoadmapProposal.Highlight next) { highlight = next; }

    void setLayout(RoadmapModel.PortraitLayout next) {
        layout = next; measuredViewport = 0; branchColorsValid = false;
        nodes.clear(); byId.clear(); bands.clear(); cols.clear(); branchBadges.clear();
        totalHeightPx = 0;
    }

    int measure(int viewportWidth) {
        if (viewportWidth <= 0) viewportWidth = measuredViewport;
        if (viewportWidth == measuredViewport && totalHeightPx > 0) return totalHeightPx;
        rebuild(viewportWidth);
        return totalHeightPx;
    }

    int contentWidth() { return contentWidthPx; }
    float axisWidth() { return axisW; }
    float headerHeight() { return headerH; }

    private void rebuild(int viewportWidth) {
        measuredViewport = viewportWidth;
        nodes.clear(); byId.clear(); bands.clear(); cols.clear(); branchBadges.clear();
        if (layout == null || layout.points.isEmpty()) {
            totalHeightPx = dpInt(96f); contentWidthPx = viewportWidth; tailY = gridBottomY = 0f;
            return;
        }
        float pad = dp(6f);
        axisW = dp(44f);
        plotLeft = axisW;
        int trackCount = Math.max(1, layout.trackCount);

        // Collect parallel branch rails per packed column (never dividing 92dp per branch).
        List<List<Integer>> routesPerCol = new ArrayList<>(trackCount);
        for (int t = 0; t < trackCount; t++) {
            List<Integer> list = new ArrayList<>();
            list.add(0);
            routesPerCol.add(list);
        }
        if (!layout.singleLaneMode) {
            for (RoadmapModel.PlacedPoint pp : layout.points) {
                int t = Math.max(0, Math.min(trackCount - 1, pp.trackIndex));
                List<Integer> list = routesPerCol.get(t);
                if (!list.contains(pp.branchTrack)) list.add(pp.branchTrack);
            }
            for (List<Integer> list : routesPerCol) Collections.sort(list);
        }

        float[] colWidths = new float[trackCount];
        float sumW = 0f;
        for (int t = 0; t < trackCount; t++) {
            colWidths[t] = dp(RoadmapClarity.railColumnWidthDp(routesPerCol.get(t).size()));
            sumW += colWidths[t];
        }
        float availW = Math.max(0f, viewportWidth - pad - plotLeft);
        if (sumW < availW) {
            float extra = (availW - sumW) / trackCount;
            for (int t = 0; t < trackCount; t++) colWidths[t] += extra;
            sumW = availW;
        }
        plotRight = plotLeft + sumW;
        contentWidthPx = Math.round(plotRight + pad);

        RoadmapModel.Lane singleLane = layout.singleLaneMode && !layout.visibleLanes.isEmpty()
                ? layout.visibleLanes.get(0) : null;
        RoadmapModel.LaneState singleState = singleLane == null ? null : layout.laneStates.get(singleLane.id);

        float maxHeaderContentH = 0f;
        float maxSummaryH = dp(32f);
        float cursorX = plotLeft;
        for (int t = 0; t < trackCount; t++) {
            float cw = colWidths[t];
            RoadmapLanePack.LaneTrack lt = !layout.singleLaneMode && t < layout.laneTracks.size()
                    ? layout.laneTracks.get(t) : null;
            RoadmapModel.Lane headerLane;
            String nameText;
            int colorIdx;
            boolean stalled;
            boolean shared = lt != null && lt.shared;
            if (layout.singleLaneMode) {
                headerLane = t == 0 ? singleLane : null;
                colorIdx = singleLane == null ? 0 : singleLane.colorIndex;
                if (t == 0) {
                    nameText = singleLane != null ? singleLane.name : "";
                    stalled = singleState != null && singleState.stalled;
                } else {
                    RoadmapModel.BranchState bs = singleState == null ? null : singleState.branchByTrack.get(t);
                    String bName = bs == null ? "" : bs.displayName();
                    nameText = !bName.isEmpty() ? bName : context.getString(R.string.roadmap_branch_n, t);
                    stalled = bs != null && bs.stalled;
                }
            } else {
                headerLane = lt != null && lt.nowLane != null ? lt.nowLane
                        : (t < layout.visibleLanes.size() ? layout.visibleLanes.get(t) : null);
                nameText = headerLane != null ? headerLane.name : "";
                colorIdx = headerLane != null ? headerLane.colorIndex : t;
                RoadmapModel.LaneState ls = headerLane == null ? null : layout.laneStates.get(headerLane.id);
                stalled = ls != null && ls.stalled;
            }
            StaticLayout nameLayout = RoadmapTrackPrimitives.textLayout(nameText, laneNamePaint, Math.round(cw - dp(10f)), 2, dpInt(28f));
            maxHeaderContentH = Math.max(maxHeaderContentH, nameLayout.getHeight() + (stalled ? dp(18f) : 0f));

            String nowText = "";
            if (headerLane != null) {
                if (!headerLane.now.isEmpty()) nowText += context.getString(R.string.roadmap_now, headerLane.now);
                if (!headerLane.next.isEmpty()) {
                    nowText += (nowText.isEmpty() ? "" : "\n") + context.getString(R.string.roadmap_next, headerLane.next);
                }
            }
            StaticLayout nowLayout = RoadmapTrackPrimitives.textLayout(nowText, nowPaint, Math.round(cw - dp(10f)), 0, dpInt(28f));
            if (!nowText.isEmpty()) maxSummaryH = Math.max(maxSummaryH, nowLayout.getHeight() + dp(12f));

            Map<Integer, Integer> slotMap = new HashMap<>();
            List<Integer> rList = routesPerCol.get(t);
            for (int si = 0; si < rList.size(); si++) slotMap.put(rList.get(si), si);

            ColGeom col = new ColGeom(t, cursorX, cursorX + cw, rList.size(), shared,
                    headerLane, colorIdx, stalled, nameLayout, nowLayout, rList, slotMap);
            if (lt != null) {
                for (RoadmapModel.Lane lane : lt.lanes) {
                    RoadmapModel.LaneState ls = layout.laneStates.get(lane.id);
                    RoadmapLanePack.LaneSpan sp = layout.laneSpans.get(lane.id);
                    boolean active = sp == null || sp.active;
                    boolean lStalled = ls != null && ls.stalled;
                    boolean dropped = !active && isDroppedLane(lane.id);
                    boolean merged = !active && !dropped;
                    StaticLayout segName = RoadmapTrackPrimitives.textLayout(lane.name, laneNamePaint, Math.round(cw - dp(14f)), 2, dpInt(28f));
                    String sub = lane.subtitle();
                    StaticLayout segSub = sub.isEmpty() ? null
                            : RoadmapTrackPrimitives.textLayout(sub, laneSubPaint, Math.round(cw - dp(14f)), 2, dpInt(28f));
                    LaneSegGeom seg = new LaneSegGeom(lane, active, lStalled, dropped, merged, segName, segSub);
                    seg.cardH = segName.getHeight() + (segSub != null ? segSub.getHeight() + dp(1.5f) : 0f)
                            + (lStalled ? dp(17f) : 0f) + dp(8f);
                    maxHeaderContentH = Math.max(maxHeaderContentH, seg.cardH - dp(10f));
                    col.segments.add(seg);
                }
            }
            cols.add(col);
            cursorX += cw;
        }
        headerH = maxHeaderContentH + dp(10f);
        summaryY = headerH;
        summaryH = maxSummaryH;
        tailY = summaryY + summaryH + dp(3f);

        // Identify topmost (newest) point of each named/stalled side branch for badge clearance.
        Map<String, String> branchTopPointId = new HashMap<>();
        Map<String, RoadmapModel.BranchState> branchByTopPoint = new HashMap<>();
        if (!layout.singleLaneMode) {
            for (RoadmapModel.BranchState bs : layout.branches) {
                if (!bs.named && !bs.stalled) continue;
                String bestId = "";
                int bestRow = Integer.MAX_VALUE;
                for (String pid : bs.pointIds) {
                    RoadmapModel.PlacedPoint pp = layout.byId.get(pid);
                    if (pp != null && pp.rowIndex < bestRow) { bestRow = pp.rowIndex; bestId = pid; }
                }
                if (!bestId.isEmpty()) {
                    branchTopPointId.put(bestId, bs.id);
                    branchByTopPoint.put(bestId, bs);
                }
            }
        }

        // Compute wrapped labels using FULL readable column width (never dividing laneW / routeCount).
        Map<String, Integer> slotById = RoadmapClarity.assignBandSlots(layout);
        int bandCount = Math.max(1, layout.bands.size());
        int[] maxSlot = new int[bandCount];
        boolean[] bandHasPoints = new boolean[bandCount];
        Map<String, List<String>> wrappedById = new HashMap<>(layout.points.size() * 2);
        float lineH = sp(RoadmapClarity.NODE_LABEL_SP) * 1.26f;
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            int b = Math.max(0, Math.min(bandCount - 1, pp.bandIndex));
            int s = slotById.getOrDefault(pp.point.id, 0);
            bandHasPoints[b] = true;
            if (s > maxSlot[b]) maxSlot[b] = s;
            int colIdx = Math.max(0, Math.min(trackCount - 1, pp.trackIndex));
            float wrapW = Math.max(dp(RoadmapClarity.MIN_LABEL_DP), cols.get(colIdx).width - dp(12f));
            wrappedById.put(pp.point.id, RoadmapTrackPrimitives.wrapLabel(pp.point.label, labelPaint, wrapW));
        }

        // Determine the newest point per lane in shared columns so its header card gets room.
        Map<String, String> laneTopPointId = new HashMap<>();
        for (ColGeom col : cols) {
            if (!col.shared) continue;
            for (LaneSegGeom seg : col.segments) {
                int bestRow = Integer.MAX_VALUE;
                String bestId = "";
                for (RoadmapModel.PlacedPoint pp : layout.points) {
                    if (seg.lane.id.equals(pp.point.lane) && pp.rowIndex < bestRow) {
                        bestRow = pp.rowIndex; bestId = pp.point.id;
                    }
                }
                if (!bestId.isEmpty()) laneTopPointId.put(seg.lane.id, bestId);
            }
        }

        float baseTopPad = dp(10f);
        float labelGap = dp(8.5f);
        float bottomPad = dp(8f);
        float minBandH = dp(30f);
        float y = tailY + dp(20f);
        for (int b = 0; b < bandCount; b++) {
            if (!bandHasPoints[b]) continue;
            float bandStart = y;
            BandGeom bg = new BandGeom(bandStart, b < layout.bands.size() ? layout.bands.get(b).labelDescending() : "");
            bands.add(bg);
            y += dp(4f);
            for (int s = 0; s <= maxSlot[b]; s++) {
                float slotH = 0f;
                for (RoadmapModel.PlacedPoint pp : layout.points) {
                    if (Math.max(0, Math.min(bandCount - 1, pp.bandIndex)) != b
                            || slotById.getOrDefault(pp.point.id, 0) != s) continue;
                    float h = baseTopPad + extraTopForPoint(pp, branchTopPointId, laneTopPointId, trackCount)
                            + labelGap + wrappedById.get(pp.point.id).size() * lineH + bottomPad;
                    if (h > slotH) slotH = h;
                }
                if (slotH <= 0f) continue;
                for (RoadmapModel.PlacedPoint pp : layout.points) {
                    if (Math.max(0, Math.min(bandCount - 1, pp.bandIndex)) != b
                            || slotById.getOrDefault(pp.point.id, 0) != s) continue;
                    ColGeom col = cols.get(Math.max(0, Math.min(trackCount - 1, pp.trackIndex)));
                    float nodeY = y + baseTopPad + extraTopForPoint(pp, branchTopPointId, laneTopPointId, trackCount);
                    List<String> lines = wrappedById.get(pp.point.id);
                    float x = col.railX(pp.branchTrack, density);
                    float labelTop = nodeY + labelGap, labelH = lines.size() * lineH;
                    RectF hit = new RectF(col.left + dp(2f), nodeY - dp(11f), col.right - dp(2f), labelTop + labelH + dp(5f));
                    NodeGeom geom = new NodeGeom(pp, x, nodeY, col.left + dp(6f), labelTop,
                            col.width - dp(12f), col.routeCount <= 1, hit, lines, lineH);
                    nodes.add(geom); byId.put(pp.point.id, geom);
                    if (branchByTopPoint.containsKey(pp.point.id)) {
                        float bx = Math.max(col.left + dp(4f), x - dp(6f));
                        branchBadges.add(new BranchBadgeGeom(branchByTopPoint.get(pp.point.id),
                                pp.colorIndex, bx, nodeY - dp(23f), col.right - bx - dp(4f)));
                    }
                    LaneSegGeom seg = findSeg(col, pp.point.lane);
                    if (seg != null) {
                        seg.hasPoints = true;
                        seg.topY = Math.min(seg.topY, nodeY - dp(14f));
                        seg.bottomY = Math.max(seg.bottomY, labelTop + labelH + dp(8f));
                    }
                }
                y += slotH;
            }
            if (y < bandStart + minBandH) y = bandStart + minBandH;
            bg.bottomY = y;
        }
        gridBottomY = y + dp(6f);
        for (ColGeom col : cols) {
            if (col.shared) {
                col.segments.sort((a, b) -> Float.compare(a.topY, b.topY));
                int sc = col.segments.size();
                float[] rawS = new float[sc], rawE = new float[sc];
                for (int si = 0; si < sc; si++) {
                    LaneSegGeom seg = col.segments.get(si);
                    if (!seg.hasPoints) { rawS[si] = tailY; rawE[si] = gridBottomY; continue; }
                    float ch = Math.max(headerH, seg.cardH);
                    rawS[si] = si == 0 ? 0f : Math.max(tailY + dp(2f), seg.topY - ch - dp(4f));
                    rawE[si] = Math.max(rawS[si] + ch, seg.bottomY);
                }
                float[][] packed = RoadmapLanePack.packStickySpans(rawS, rawE, headerH, 0f, 0f, gridBottomY);
                for (int si = 0; si < sc; si++) {
                    col.segments.get(si).topY = packed[si][0];
                    col.segments.get(si).bottomY = packed[si][1];
                }
            } else {
                for (LaneSegGeom seg : col.segments) {
                    seg.topY = seg.hasPoints && !seg.active ? Math.max(tailY + dp(2f), seg.topY - seg.cardH) : tailY;
                    if (!seg.hasPoints) seg.bottomY = gridBottomY;
                }
            }
        }
        totalHeightPx = Math.round(gridBottomY + dp(14f));
    }

    private float extraTopForPoint(
            RoadmapModel.PlacedPoint pp, Map<String, String> branchTopPointId,
            Map<String, String> laneTopPointId, int trackCount) {
        boolean hasBranchBadge = branchTopPointId.containsKey(pp.point.id);
        float extra = pp.point.owner ? dp(10f) : 0f;
        if (hasBranchBadge) extra = Math.max(extra, dp(18f));
        if (pp.point.id.equals(laneTopPointId.get(pp.point.lane))) {
            LaneSegGeom seg = findSeg(cols.get(Math.max(0, Math.min(trackCount - 1, pp.trackIndex))), pp.point.lane);
            if (seg != null && !seg.active) {
                float drawH = Math.max(headerH, seg.cardH);
                extra = Math.max(extra, drawH + (hasBranchBadge ? dp(28f) : dp(18f)));
            }
        }
        return extra;
    }

    private boolean isDroppedLane(String laneId) {
        RoadmapModel.PlacedPoint latest = null;
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            if (laneId.equals(pp.point.lane) && (latest == null || pp.rowIndex < latest.rowIndex)) {
                latest = pp;
            }
        }
        return latest != null && "fail".equals(latest.point.kind);
    }

    private static LaneSegGeom findSeg(ColGeom col, String laneId) {
        for (LaneSegGeom s : col.segments) if (s.lane.id.equals(laneId)) return s;
        return null;
    }

    void draw(Canvas canvas, String selectedId, boolean dark, float visLeft, float visTop) {
        if (layout == null || nodes.isEmpty()) return;
        if (!branchColorsValid || branchColorsDark != dark) {
            RoadmapTrackPrimitives.fillBranchColors(context, layout, dark, branchColors);
            branchColorsDark = dark; branchColorsValid = true;
        }
        int chromeBg = ZhihuReviewCardView.zhihuChrome(context);
        int cardBg = Ui.cardColor(context);
        int border = Ui.border(context);
        int text = Ui.text(context);
        int muted = Ui.muted(context);
        int accent = Ui.accent(context);
        int err = Ui.semError(context);
        int ownerFg = Ui.semComment(context);
        String stalledText = context.getString(R.string.status_stalled);

        // 1. Neutral swimlane columns (matching Desktop Web) + kinship-tinted subway branch rails.
        for (ColGeom col : cols) {
            int colHue = RoadmapCanvasView.laneColor(context, col.headerColorIndex);
            int lDiff = highlight == null || col.headerLane == null
                    ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(col.headerLane.id);
            fill.setColor(lDiff != RoadmapProposal.Highlight.NONE
                    ? RoadmapDiffUi.laneFill(context, lDiff)
                    : RoadmapCanvasView.withAlpha(text, dark ? 11 : 5));
            canvas.drawRect(col.left, headerH, col.right, gridBottomY, fill);
            if (col.shared) {
                for (LaneSegGeom seg : col.segments) {
                    int sDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(seg.lane.id);
                    if (sDiff != RoadmapProposal.Highlight.NONE) {
                        fill.setColor(RoadmapDiffUi.laneFill(context, sDiff));
                        canvas.drawRect(col.left, seg.topY, col.right, seg.bottomY, fill);
                    }
                    if (seg.topY > tailY + dp(1f)) {
                        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 130 : 145));
                        guide.setStrokeWidth(dp(1f));
                        canvas.drawLine(col.left, seg.topY, col.right, seg.topY, guide);
                    }
                }
            }
            for (int rIdx = 0; rIdx < col.sortedRouteTracks.size(); rIdx++) {
                int br = col.sortedRouteTracks.get(rIdx);
                float rx = col.railX(br, density);
                int rHue = br == 0 ? colHue : railBranchColor(col, br, colHue);
                guide.setColor(RoadmapCanvasView.withAlpha(rHue, br == 0 ? (dark ? 52 : 34) : (dark ? 48 : 30)));
                guide.setStrokeWidth(dp(br == 0 ? 1.5f : 1.0f));
                canvas.drawLine(rx, tailY, rx, gridBottomY, guide);
            }
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 130 : 145));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(col.left, 0f, col.left, gridBottomY, guide);
        }
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 150 : 165));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(cols.get(cols.size() - 1).right, 0f, cols.get(cols.size() - 1).right, gridBottomY, guide);

        // 2. Per-column Now/Next summary at the top (matching desktop row.nowLane).
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 150 : 165));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(plotLeft, summaryY, plotRight, summaryY, guide);
        canvas.drawLine(plotLeft, summaryY + summaryH, plotRight, summaryY + summaryH, guide);
        for (ColGeom col : cols) {
            nowPaint.setColor(muted);
            canvas.save();
            canvas.translate(col.left + dp(6f), summaryY + dp(5f));
            col.nowNext.draw(canvas);
            canvas.restore();
        }

        // 3. Date-band grid rules.
        for (BandGeom bh : bands) {
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 155 : 185));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(plotLeft, bh.topY, plotRight, bh.topY, guide);
        }

        // 4. Top NOW rail + upward active tails / pause bars / terminal stop bars.
        guide.setColor(RoadmapCanvasView.withAlpha(muted, dark ? 190 : 170));
        guide.setStrokeWidth(dp(1.1f));
        guide.setPathEffect(new DashPathEffect(new float[]{dp(4f), dp(4f)}, 0f));
        canvas.drawLine(plotLeft, tailY, plotRight, tailY, guide);
        guide.setPathEffect(null);
        drawTailSegments(canvas);
        drawTerminalStopBars(canvas);

        // 5. Causal edges: thick main backbone, thinner kinship-tinted early-fork/late-merge branches.
        for (RoadmapModel.PlacedEdge e : layout.edges) {
            NodeGeom from = byId.get(e.from.point.id), to = byId.get(e.to.point.id);
            if (from == null || to == null) continue;
            int hue = RoadmapTrackPrimitives.edgeColor(context, e, branchColors);
            int cKind = RoadmapTrackPrimitives.edgeCurveKind(e);
            Paint p = e.linked ? edge : dashed;
            p.setColor(RoadmapCanvasView.withAlpha(hue, e.linked ? (dark ? 235 : 225) : (dark ? 105 : 90)));
            p.setStrokeWidth(dp(e.main ? 4.2f : (cKind == RoadmapTrackPrimitives.CURVE_CROSS && !from.placed.point.lane.equals(to.placed.point.lane) ? 2.0f : 2.3f)));
            RoadmapTrackPrimitives.drawCurveKind(canvas, path, from.x, from.y, to.x, to.y, cKind, p, density);
        }

        // 6. Side-branch pills with Desktop Web analogous branch colors.
        for (BranchBadgeGeom bb : branchBadges) {
            int hue = RoadmapTrackPrimitives.branchColor(context, bb.branch, bb.colorIndex, branchColors);
            String stateText = bb.branch.stalled ? stalledText : RoadmapTrackPrimitives.branchStateLabel(context, bb.branch.status);
            RoadmapStalledUi.drawBranchPill(context, canvas, bb.branch.displayName(), stateText,
                    bb.branch.stalled, "dropped".equals(bb.branch.status), hue,
                    bb.x, bb.y, bb.maxW, branchNamePaint, badgePaint, fill, stroke, r, density);
        }

        // 8. Markers + full-width halo labels.
        labelPaint.setTextSize(sp(RoadmapClarity.NODE_LABEL_SP));
        for (NodeGeom n : nodes) {
            int hue = RoadmapTrackPrimitives.pointColor(context, n.placed, branchColors);
            int pDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.pointDiff(n.placed.point);
            if (pDiff != RoadmapProposal.Highlight.NONE) {
                RoadmapDiffUi.drawPointHighlight(context, canvas, n.hit, pDiff, fill, stroke, badgePaint, r, density);
            }
            boolean selected = n.placed.point.id.equals(selectedId);
            if (selected) {
                fill.setColor(RoadmapCanvasView.withAlpha(accent, dark ? 70 : 48));
                canvas.drawCircle(n.x, n.y, dp(8.8f), fill);
            }
            int haloBg = pDiff != RoadmapProposal.Highlight.NONE ? RoadmapDiffUi.pointFill(context, pDiff) : cardBg;
            RoadmapTrackPrimitives.drawWebMarker(canvas, fill, stroke, path, n.placed.point.displayKind(), n.x, n.y, density, hue, haloBg, err);
            if (n.placed.point.owner) {
                ownerPaint.setColor(ownerFg);
                String ow = context.getString(R.string.roadmap_owner_short);
                float owW = ownerPaint.measureText(ow);
                float tx = n.centered ? n.x - owW * 0.5f : n.x + dp(8f);
                tx = Math.max(n.hit.left + dp(2f), Math.min(n.hit.right - dp(2f) - owW, tx));
                canvas.drawText(ow, tx, n.y - (n.centered ? dp(7.5f) : dp(3.5f)), ownerPaint);
            }
            for (int li = 0; li < n.labelLines.size(); li++) {
                String line = n.labelLines.get(li);
                float lx = n.centered
                        ? n.labelLeft + Math.max(0f, (n.labelW - labelPaint.measureText(line)) * 0.5f)
                        : n.labelLeft;
                float baseline = n.labelTop + n.lineH * li - labelPaint.ascent();
                labelPaint.setStyle(Paint.Style.STROKE);
                labelPaint.setStrokeWidth(dp(2.8f));
                labelPaint.setStrokeJoin(Paint.Join.ROUND);
                labelPaint.setColor(haloBg);
                canvas.drawText(line, lx, baseline, labelPaint);
                labelPaint.setStyle(Paint.Style.FILL);
                labelPaint.setColor(selected ? accent : text);
                canvas.drawText(line, lx, baseline, labelPaint);
            }
        }

        float hdrTop = Math.max(0f, Math.min(visTop, Math.max(0f, gridBottomY - headerH)));
        // 9. Sticky left descending date axis with pinned in-band label.
        float axLeft = Math.max(0f, Math.min(visLeft, Math.max(0f, plotRight - axisW)));
        fill.setColor(chromeBg);
        canvas.drawRect(axLeft, 0f, axLeft + axisW, totalHeightPx, fill);
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 175 : 195));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(axLeft + axisW, 0f, axLeft + axisW, totalHeightPx, guide);
        for (BandGeom bh : bands) {
            if (bh.bottomY <= hdrTop + headerH + dp(4f)) continue;
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 165 : 195));
            canvas.drawLine(axLeft + axisW - dp(4f), bh.topY, axLeft + axisW, bh.topY, guide);
            datePaint.setColor(muted);
            int sep = bh.label.indexOf(" – ");
            float lblH = sep > 0 ? dp(22f) : dp(12f);
            float pinY = Math.max(bh.topY + dp(3f), hdrTop + headerH + dp(3f));
            float top = Math.min(pinY, Math.max(bh.topY + dp(3f), bh.bottomY - lblH - dp(2f)));
            if (sep > 0) {
                drawAxisDate(canvas, axLeft, bh.label.substring(0, sep), top + dp(9f));
                drawAxisDate(canvas, axLeft, bh.label.substring(sep + 3), top + dp(20f));
            } else {
                drawAxisDate(canvas, axLeft, bh.label, top + dp(10f));
            }
        }

        // 10. Sticky top column headers + smooth push-scroll segmented lane cards on shared columns.
        fill.setColor(chromeBg);
        canvas.drawRect(plotLeft, hdrTop, plotRight, hdrTop + headerH, fill);
        for (ColGeom col : cols) {
            if (col.shared) {
                canvas.save();
                canvas.clipRect(col.left, hdrTop, col.right, gridBottomY);
                for (LaneSegGeom seg : col.segments) {
                    float cardH = Math.max(headerH, seg.cardH);
                    float cardTop = RoadmapLanePack.stickyCardPos(hdrTop, seg.topY, seg.bottomY, cardH);
                    if (cardTop > gridBottomY) continue;
                    drawLaneHeaderCard(canvas, col.left, cardTop, col.width, cardH, seg.lane.id,
                            seg.colorIndex, seg.stalled, seg.nameLayout, seg.subLayout,
                            chromeBg, border, text, muted, stalledText, dark);
                }
                canvas.restore();
                continue;
            }
            String laneId = col.headerLane == null ? "" : col.headerLane.id;
            drawLaneHeaderCard(canvas, col.left, hdrTop, col.width, headerH, laneId,
                    col.headerColorIndex, col.headerStalled, col.headerName, null,
                    chromeBg, border, text, muted, stalledText, dark);
        }
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 175 : 190));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(plotLeft, hdrTop + headerH, plotRight, hdrTop + headerH, guide);

        // 11. Top-left sticky corner cap.
        fill.setColor(chromeBg);
        canvas.drawRect(axLeft, hdrTop, axLeft + axisW, hdrTop + headerH, fill);
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 175 : 195));
        canvas.drawLine(axLeft + axisW, hdrTop, axLeft + axisW, hdrTop + headerH, guide);
        canvas.drawLine(axLeft, hdrTop + headerH, axLeft + axisW, hdrTop + headerH, guide);
    }

    private void drawLaneHeaderCard(Canvas canvas, float left, float top, float width, float height,
                                    String laneId, int colorIndex, boolean stalled,
                                    StaticLayout nameLayout, StaticLayout subLayout,
                                    int chromeBg, int border, int text, int muted, String stalledText, boolean dark) {
        int hue = RoadmapCanvasView.laneColor(context, colorIndex);
        int lDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(laneId);
        int bg = lDiff != RoadmapProposal.Highlight.NONE ? RoadmapDiffUi.laneHeaderFill(context, lDiff)
                : (stalled ? RoadmapStalledUi.laneTint(context) : chromeBg);
        int tint = lDiff != RoadmapProposal.Highlight.NONE || stalled
                ? 0 : RoadmapCanvasView.withAlpha(hue, dark ? 24 : 13);
        int fg = lDiff != RoadmapProposal.Highlight.NONE ? RoadmapDiffUi.accentColor(context, lDiff)
                : (stalled ? RoadmapStalledUi.errorFg(context) : RoadmapCanvasView.withAlpha(hue, dark ? 200 : 170));
        RoadmapTrackPrimitives.drawSegmentedLaneCard(
                context, canvas, left, top, width, height,
                bg, tint, fg, RoadmapCanvasView.withAlpha(border, dark ? 140 : 155),
                text, muted, stalledText, stalled, nameLayout, subLayout,
                laneNamePaint, laneSubPaint, badgePaint, fill, stroke, guide, r, density);
    }

    private void drawTailSegments(Canvas canvas) {
        for (RoadmapModel.TailSegment tail : layout.tailSegments) {
            NodeGeom last = byId.get(tail.lastPoint.point.id);
            if (last == null) continue;
            float tx = last.x;
            float startY = last.y - dp(6f);
            if (tail.stalled) {
                float endY = Math.min(startY, tailY + dp(12f));
                stalledDash.setColor(RoadmapStalledUi.tailStroke(context));
                stalledDash.setStrokeWidth(dp(tail.branch ? 2.1f : 3.0f));
                canvas.drawLine(tx, startY, tx, endY, stalledDash);
                RoadmapStalledUi.drawPauseBars(context, canvas, tx, tailY + dp(5.5f),
                        tail.branch, stroke, density);
            } else if (tail.branch) {
                int hue = RoadmapTrackPrimitives.tailColor(context, tail, branchColors);
                dashed.setColor(RoadmapCanvasView.withAlpha(hue, 200));
                dashed.setStrokeWidth(dp(2.0f));
                canvas.drawLine(tx, startY, tx, Math.min(startY, tailY + dp(4f)), dashed);
                stroke.setPathEffect(null);
                stroke.setColor(RoadmapCanvasView.withAlpha(hue, 215));
                stroke.setStrokeWidth(dp(1.8f));
                path.reset();
                path.moveTo(tx - dp(3.8f), tailY + dp(7.5f));
                path.lineTo(tx, tailY + dp(1.5f));
                path.lineTo(tx + dp(3.8f), tailY + dp(7.5f));
                canvas.drawPath(path, stroke);
            } else {
                int hue = RoadmapCanvasView.laneColor(context, tail.colorIndex);
                edge.setColor(RoadmapCanvasView.withAlpha(hue, 230));
                edge.setStrokeWidth(dp(3.8f));
                canvas.drawLine(tx, startY, tx, tailY + dp(4f), edge);
                path.reset();
                path.moveTo(tx, tailY + dp(1f));
                path.lineTo(tx - dp(4.8f), tailY + dp(8f));
                path.lineTo(tx + dp(4.8f), tailY + dp(8f));
                path.close();
                fill.setColor(hue);
                canvas.drawPath(path, fill);
            }
        }
    }

    private void drawTerminalStopBars(Canvas canvas) {
        for (ColGeom col : cols) {
            for (LaneSegGeom seg : col.segments) {
                if (!seg.dropped) continue;
                NodeGeom topNode = null;
                for (NodeGeom n : nodes) {
                    if (seg.lane.id.equals(n.placed.point.lane) && (topNode == null || n.y < topNode.y)) {
                        topNode = n;
                    }
                }
                if (topNode == null) continue;
                int hue = RoadmapCanvasView.laneColor(context, seg.colorIndex);
                float barY = topNode.y - dp(12f);
                stroke.setPathEffect(null);
                stroke.setColor(RoadmapCanvasView.withAlpha(hue, 215));
                stroke.setStrokeWidth(dp(2.0f));
                canvas.drawLine(topNode.x, topNode.y - dp(5f), topNode.x, barY, stroke);
                canvas.drawLine(topNode.x - dp(7f), barY, topNode.x + dp(7f), barY, stroke);
            }
        }
    }

    RoadmapModel.Point hitTest(float x, float y) {
        for (NodeGeom n : nodes) if (n.hit.contains(x, y)) return n.placed.point;
        return null;
    }

    float nodeX(String pointId) { NodeGeom n = byId.get(pointId); return n == null ? 0f : n.x; }
    float nodeY(String pointId) { NodeGeom n = byId.get(pointId); return n == null ? 0f : n.y; }

    private int railBranchColor(ColGeom col, int branchTrack, int fallback) {
        if (col.headerLane != null) {
            RoadmapModel.LaneState ls = layout.laneStates.get(col.headerLane.id);
            RoadmapModel.BranchState bs = ls == null ? null : ls.branchByTrack.get(branchTrack);
            if (bs != null) return RoadmapTrackPrimitives.branchColor(context, bs, col.headerColorIndex, branchColors);
        }
        return fallback;
    }

    private void drawAxisDate(Canvas canvas, float axLeft, String text, float baseline) {
        float tw = datePaint.measureText(text);
        float x = axLeft + Math.max(dp(2f), (axisW - tw) * 0.5f);
        canvas.drawText(text, x, baseline, datePaint);
    }

    private float dp(float v) { return v * density; }
    private int dpInt(float v) { return Math.round(v * density); }
    private float sp(float v) { return v * context.getResources().getDisplayMetrics().scaledDensity; }
}
