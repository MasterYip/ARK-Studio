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
import android.text.TextPaint;

import com.masteryip.arkstudio.model.RoadmapClarity;
import com.masteryip.arkstudio.model.RoadmapLanePack;
import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Wide-screen horizontal Roadmap in the exact Desktop/Web visual language (T-0844 / T-0899 / T-1181):
 * chronological left-to-right date bands, packed shared swimlane rows with segmented sticky lane cards
 * that push each other smoothly off the left rail edge (matching Web {@code rm-lane-card}),
 * sticky top date axis, sticky corner cap, stalled badges, and terminal stop bars.
 */
final class RoadmapWideCanvas {
    private static final int COL_W_DP = 118;
    private static final int LABEL_W_DP = 136;
    private static final int NOW_W_DP = 176;
    private static final int AXIS_H_DP = 28;

    private static final class NodeGeom {
        final RoadmapModel.PlacedPoint placed;
        final float x, y, labelLeft, labelTop;
        final RectF hit;
        final List<String> lines;
        final float lineH;

        NodeGeom(RoadmapModel.PlacedPoint placed, float x, float y, float labelLeft, float labelTop,
                 RectF hit, List<String> lines, float lineH) {
            this.placed = placed; this.x = x; this.y = y;
            this.labelLeft = labelLeft; this.labelTop = labelTop;
            this.hit = hit; this.lines = lines; this.lineH = lineH;
        }
    }

    private static final class BandGeom {
        final float x;
        final String label;
        BandGeom(float x, String label) { this.x = x; this.label = label; }
    }

    private static final class RowLaneCard {
        final RoadmapModel.Lane lane;
        final boolean active, stalled, dropped;
        final List<String> nameLines, subLines;
        float startX, endX, spanLeft, spanRight, cardW;

        RowLaneCard(RoadmapModel.Lane lane, boolean active, boolean stalled, boolean dropped,
                    List<String> nameLines, List<String> subLines) {
            this.lane = lane; this.active = active; this.stalled = stalled; this.dropped = dropped;
            this.nameLines = nameLines; this.subLines = subLines;
        }
    }

    private static final class LaneGeom {
        final String laneId;
        final float y, h, labelH;
        final int colorIndex;
        final boolean stalled, shared;
        final List<String> nameLines, questionLines, nowLines;
        final List<RowLaneCard> cards;
        final float lineH;

        LaneGeom(String laneId, float y, float h, float labelH, int colorIndex, boolean stalled,
                 boolean shared, List<String> nameLines, List<String> questionLines,
                 List<String> nowLines, List<RowLaneCard> cards, float lineH) {
            this.laneId = laneId == null ? "" : laneId;
            this.y = y; this.h = h; this.labelH = labelH;
            this.colorIndex = colorIndex; this.stalled = stalled; this.shared = shared;
            this.nameLines = nameLines; this.questionLines = questionLines;
            this.nowLines = nowLines; this.cards = cards; this.lineH = lineH;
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
    private final TextPaint laneQuestionPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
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
    private final List<LaneGeom> lanes = new ArrayList<>();
    private final List<BranchBadgeGeom> branchBadges = new ArrayList<>();
    private final Map<String, Integer> branchColors = new HashMap<>();
    private boolean branchColorsValid, branchColorsDark;
    private int contentW, contentH;
    private float labelW, axisH, nowW, plotLeft, nowX;

    RoadmapWideCanvas(Context context) {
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
        stalledDash.setPathEffect(new DashPathEffect(new float[]{dp(5.5f), dp(4.5f)}, 0f));
        guide.setStyle(Paint.Style.STROKE);
        labelPaint.setTypeface(Ui.regular(context));
        labelPaint.setTextSize(sp(RoadmapClarity.NODE_LABEL_SP));
        laneNamePaint.setTypeface(Ui.bold(context));
        laneNamePaint.setTextSize(sp(RoadmapClarity.LANE_NAME_SP));
        laneQuestionPaint.setTypeface(Ui.regular(context));
        laneQuestionPaint.setTextSize(sp(10f));
        badgePaint.setTypeface(Ui.bold(context)); badgePaint.setTextSize(sp(8.5f));
        branchNamePaint.setTypeface(Ui.medium(context)); branchNamePaint.setTextSize(sp(9.2f));
        datePaint.setTypeface(Ui.regular(context)); datePaint.setTextSize(sp(10f));
        nowPaint.setTypeface(Ui.regular(context)); nowPaint.setTextSize(sp(10f));
        ownerPaint.setTypeface(Ui.medium(context)); ownerPaint.setTextSize(sp(9.5f));
    }

    void setHighlight(RoadmapProposal.Highlight next) { highlight = next; }

    void setLayout(RoadmapModel.PortraitLayout next) {
        layout = next; contentW = contentH = 0;
        nodes.clear(); byId.clear(); bands.clear(); lanes.clear(); branchBadges.clear();
        branchColorsValid = false;
    }

    float labelWidth() { return labelW; }
    float axisHeight() { return axisH; }
    int contentWidth() { return contentW; }
    int contentHeight() { return contentH; }

    void measure() {
        nodes.clear(); byId.clear(); bands.clear(); lanes.clear(); branchBadges.clear();
        branchColorsValid = false;
        if (layout == null || layout.points.isEmpty()) {
            contentW = dpInt(240f); contentH = dpInt(96f);
            return;
        }
        labelW = dp(LABEL_W_DP); axisH = dp(AXIS_H_DP); nowW = dp(NOW_W_DP);
        plotLeft = labelW;
        float lineH = sp(RoadmapClarity.NODE_LABEL_SP) * 1.32f;
        float colW = dp(COL_W_DP);
        float laneGap = dp(6f);

        List<RoadmapModel.Lane> visible = layout.visibleLanes;
        boolean usePacked = !layout.singleLaneMode && !layout.laneTracks.isEmpty();
        int nRows = Math.max(1, usePacked ? layout.laneTracks.size() : visible.size());
        Map<String, Integer> laneIndex = new HashMap<>();
        RoadmapModel.Lane[] nowLanes = new RoadmapModel.Lane[nRows];
        boolean[] rowShared = new boolean[nRows];
        boolean[] rowStalled = new boolean[nRows];
        List<List<String>> names = new ArrayList<>(), questions = new ArrayList<>(), nows = new ArrayList<>();
        List<List<RowLaneCard>> rowCards = new ArrayList<>(nRows);
        List<Float> rowLabelH = new ArrayList<>(nRows);
        List<Float> rowHeights = new ArrayList<>(nRows);

        for (int i = 0; i < nRows; i++) {
            List<RowLaneCard> cards = new ArrayList<>();
            RoadmapModel.Lane headerLane;
            if (usePacked) {
                RoadmapLanePack.LaneTrack lt = layout.laneTracks.get(i);
                rowShared[i] = lt.shared;
                headerLane = lt.nowLane != null ? lt.nowLane : lt.lanes.get(0);
                for (RoadmapModel.Lane m : lt.lanes) {
                    laneIndex.put(m.id, i);
                    RoadmapModel.LaneState mState = layout.laneStates.get(m.id);
                    RoadmapLanePack.LaneSpan sp = layout.laneSpans.get(m.id);
                    boolean active = sp == null || sp.active;
                    boolean st = mState != null && mState.stalled;
                    boolean dropped = !active && isDroppedLane(m.id);
                    List<String> nm = RoadmapTrackPrimitives.wrapLabel(m.name, laneNamePaint, labelW - dp(18f));
                    String sub = m.subtitle();
                    List<String> sb = sub.isEmpty() ? Collections.emptyList()
                            : RoadmapTrackPrimitives.wrapLabel(sub, laneQuestionPaint, labelW - dp(18f));
                    cards.add(new RowLaneCard(m, active, st, dropped, nm, sb));
                }
            } else {
                headerLane = i < visible.size() ? visible.get(i) : null;
                if (headerLane != null) laneIndex.put(headerLane.id, i);
            }
            nowLanes[i] = headerLane;
            rowCards.add(cards);
            RoadmapModel.LaneState ls = headerLane == null ? null : layout.laneStates.get(headerLane.id);
            rowStalled[i] = ls != null && ls.stalled;
            names.add(RoadmapTrackPrimitives.wrapLabel(headerLane == null ? "" : headerLane.name, laneNamePaint, labelW - dp(18f)));
            String sub = headerLane == null ? "" : headerLane.subtitle();
            questions.add(sub.isEmpty() ? Collections.emptyList()
                    : RoadmapTrackPrimitives.wrapLabel(sub, laneQuestionPaint, labelW - dp(18f)));
            String nowText = "";
            if (headerLane != null) {
                if (!headerLane.now.isEmpty()) nowText += context.getString(R.string.roadmap_now, headerLane.now);
                if (!headerLane.next.isEmpty()) nowText += (nowText.isEmpty() ? "" : "\n") + context.getString(R.string.roadmap_next, headerLane.next);
            }
            List<String> nl = nowText.isEmpty() ? Collections.emptyList()
                    : RoadmapTrackPrimitives.wrapLabel(nowText, nowPaint, nowW - dp(18f));
            nows.add(nl);
            float lblH = 0f;
            if (rowShared[i]) {
                lblH = dp(48f);
                for (RowLaneCard c : cards) {
                    float ch = c.nameLines.size() * lineH + (c.stalled ? dp(18f) : 0f)
                            + Math.min(2, c.subLines.size()) * lineH + dp(14f);
                    lblH = Math.max(lblH, ch);
                }
            }
            rowLabelH.add(lblH);
            float textH = names.get(i).size() * lineH + (rowStalled[i] ? dp(20f) : 0f)
                    + questions.get(i).size() * lineH + dp(14f);
            rowHeights.add(Math.max(dp(68f), Math.max(textH, nl.size() * lineH + dp(16f))));
        }

        // Map reversed (newest-first) bands back to chronological left-to-right order matching Web.
        int bandCount = Math.max(1, layout.bands.size());
        Map<String, Integer> nextFree = new HashMap<>();
        Map<String, Integer> pointCol = new HashMap<>();
        float[] bandCols = new float[bandCount];
        for (int idx = layout.points.size() - 1; idx >= 0; idx--) {
            RoadmapModel.PlacedPoint pp = layout.points.get(idx);
            int wb = RoadmapLanePack.chronologicalBandIndex(pp.bandIndex, bandCount);
            int rowIdx = laneIndex.getOrDefault(pp.point.lane, 0);
            String key = rowIdx + ":" + pp.branchTrack + ":" + wb;
            int col = nextFree.getOrDefault(key, 0);
            nextFree.put(key, col + 1);
            pointCol.put(pp.point.id, col);
            bandCols[wb] = Math.max(bandCols[wb], col + 1);
        }
        float x = plotLeft + dp(12f);
        float[] bandX = new float[bandCount];
        for (int wb = 0; wb < bandCount; wb++) {
            bandX[wb] = x;
            int srcIdx = RoadmapLanePack.chronologicalBandIndex(wb, bandCount);
            if (srcIdx < layout.bands.size()) bands.add(new BandGeom(x, layout.bands.get(srcIdx).label()));
            x += Math.max(1f, bandCols[wb]) * colW;
        }
        nowX = x + dp(12f);
        contentW = Math.round(nowX + nowW);

        float y = axisH + dp(4f);
        float[] laneY = new float[nRows];
        int[] laneRowCount = new int[nRows];
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            int li = laneIndex.getOrDefault(pp.point.lane, 0);
            laneRowCount[li] = Math.max(laneRowCount[li], pp.branchTrack + 1);
        }
        Map<String, Boolean> trackHasBadge = new HashMap<>();
        for (RoadmapModel.BranchState bs : layout.branches) {
            if (bs.named || bs.stalled) trackHasBadge.put(bs.laneId + ":" + bs.track, true);
        }

        List<float[]> laneRowOffsets = new ArrayList<>(nRows);
        for (int i = 0; i < nRows; i++) {
            laneY[i] = y;
            int rows = Math.max(1, laneRowCount[i]);
            float[] offsets = new float[rows];
            float rowsH = 0f;
            for (int br = 0; br < rows; br++) {
                boolean hasBadge = br > 0 && hasBadgeOnRowTrack(i, br, laneIndex, trackHasBadge);
                float badgePad = hasBadge ? dp(19f) : 0f;
                float rh = dp(42f) + badgePad;
                for (RoadmapModel.PlacedPoint pp : layout.points) {
                    if (laneIndex.getOrDefault(pp.point.lane, 0) == i && pp.branchTrack == br) {
                        List<String> lines = RoadmapTrackPrimitives.wrapLabel(pp.point.label, labelPaint, colW - dp(14f));
                        rh = Math.max(rh, badgePad + dp(22f) + lines.size() * lineH + dp(8f));
                    }
                }
                offsets[br] = rowsH;
                rowsH += rh;
            }
            laneRowOffsets.add(offsets);
            float totalRowH = rowShared[i]
                    ? Math.max(rowLabelH.get(i) + rowsH + dp(8f), nows.get(i).size() * lineH + dp(16f))
                    : Math.max(rowHeights.get(i), rowsH + dp(8f));
            rowHeights.set(i, totalRowH);
            y += totalRowH + laneGap;
        }

        for (int i = 0; i < nRows; i++) {
            int rows = Math.max(1, laneRowCount[i]);
            float[] offsets = laneRowOffsets.get(i);
            float contentOff = rowLabelH.get(i);
            for (RoadmapModel.PlacedPoint pp : layout.points) {
                if (laneIndex.getOrDefault(pp.point.lane, 0) != i) continue;
                int br = Math.max(0, Math.min(rows - 1, pp.branchTrack));
                boolean hasBadge = br > 0 && Boolean.TRUE.equals(trackHasBadge.get(pp.point.lane + ":" + br));
                float badgePad = hasBadge ? dp(19f) : 0f;
                int wb = RoadmapLanePack.chronologicalBandIndex(pp.bandIndex, bandCount);
                float px = bandX[wb] + pointCol.getOrDefault(pp.point.id, 0) * colW + dp(20f);
                float py = laneY[i] + contentOff + offsets[br] + badgePad + dp(14f);
                List<String> lines = RoadmapTrackPrimitives.wrapLabel(pp.point.label, labelPaint, colW - dp(14f));
                float ltop = py + dp(11f);
                float lleft = px - dp(8f);
                float lhPx = lines.size() * lineH;
                RectF hit = new RectF(px - dp(16f), py - dp(16f),
                        Math.max(px + colW - dp(24f), px + dp(28f)), ltop + lhPx + dp(8f));
                NodeGeom g = new NodeGeom(pp, px, py, lleft, ltop, hit, lines, lineH);
                nodes.add(g);
                byId.put(pp.point.id, g);
            }
        }

        // Compute horizontal sticky spans for shared-row lane cards (exact Web graph-roadmap-model.js rule).
        for (int i = 0; i < nRows; i++) {
            if (!rowShared[i]) continue;
            List<RowLaneCard> cards = rowCards.get(i);
            for (RowLaneCard card : cards) {
                float minX = Float.MAX_VALUE, maxX = 0f;
                for (NodeGeom n : nodes) {
                    if (!card.lane.id.equals(n.placed.point.lane)) continue;
                    if (n.x < minX) minX = n.x;
                    if (n.x > maxX) maxX = n.x;
                }
                if (minX == Float.MAX_VALUE) { card.startX = plotLeft + dp(4f); card.endX = nowX - dp(6f); }
                else { card.startX = minX; card.endX = card.active ? nowX : maxX; }
            }
            cards.sort(Comparator.comparing((RowLaneCard c) -> c.startX).thenComparing(c -> c.lane.id));
            for (int ci = 0; ci < cards.size(); ci++) {
                RowLaneCard c = cards.get(ci);
                RowLaneCard next = ci + 1 < cards.size() ? cards.get(ci + 1) : null;
                c.spanLeft = Math.max(plotLeft + dp(4f), c.startX - dp(12f));
                float maxRight = next != null ? next.startX - dp(12f) : nowX - dp(6f);
                // Extend non-active segments right up to the next lane start so push-scroll has zero dead gap.
                float naturalRight = c.active ? nowX - dp(6f) : (next != null ? maxRight : c.endX + colW - dp(12f));
                c.spanRight = Math.max(c.spanLeft + dp(48f), Math.min(Math.min(naturalRight, maxRight), nowX - dp(6f)));
                c.cardW = Math.min(labelW - dp(2f), c.spanRight - c.spanLeft);
            }
        }

        for (RoadmapModel.BranchState bs : layout.branches) {
            if (!bs.named && !bs.stalled) continue;
            NodeGeom first = byId.get(bs.firstPointId);
            if (first == null) continue;
            float bx = Math.max(plotLeft + dp(4f), first.x - dp(10f));
            branchBadges.add(new BranchBadgeGeom(bs, first.placed.colorIndex, bx, first.y - dp(24f),
                    Math.max(dp(80f), nowX - bx - dp(8f))));
        }

        for (int i = 0; i < nRows; i++) {
            String laneId = nowLanes[i] == null ? "" : nowLanes[i].id;
            int colorIndex = nowLanes[i] == null ? i : nowLanes[i].colorIndex;
            lanes.add(new LaneGeom(laneId, laneY[i], rowHeights.get(i), rowLabelH.get(i), colorIndex,
                    rowStalled[i], rowShared[i], names.get(i), questions.get(i), nows.get(i), rowCards.get(i), lineH));
        }
        contentH = Math.round(y + dp(6f));
    }

    private boolean hasBadgeOnRowTrack(int rowIdx, int br, Map<String, Integer> laneIndex, Map<String, Boolean> map) {
        for (Map.Entry<String, Boolean> e : map.entrySet()) {
            if (!Boolean.TRUE.equals(e.getValue())) continue;
            int sep = e.getKey().lastIndexOf(':');
            if (sep <= 0) continue;
            if (laneIndex.getOrDefault(e.getKey().substring(0, sep), -1) == rowIdx
                    && e.getKey().substring(sep + 1).equals(String.valueOf(br))) return true;
        }
        return false;
    }

    private boolean isDroppedLane(String laneId) {
        RoadmapModel.PlacedPoint latest = null;
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            if (laneId.equals(pp.point.lane) && (latest == null || pp.rowIndex < latest.rowIndex)) latest = pp;
        }
        return latest != null && "fail".equals(latest.point.kind);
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
        String stalledLabel = context.getString(R.string.status_stalled);

        // 1. Horizontal swimlane bands.
        for (LaneGeom lane : lanes) {
            int lDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(lane.laneId);
            fill.setColor(lDiff != RoadmapProposal.Highlight.NONE
                    ? RoadmapDiffUi.laneFill(context, lDiff)
                    : RoadmapCanvasView.withAlpha(text, dark ? 12 : 6));
            canvas.drawRect(plotLeft, lane.y, contentW, lane.y + lane.h, fill);
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 140 : 150));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(plotLeft, lane.y, contentW, lane.y, guide);
            canvas.drawLine(plotLeft, lane.y + lane.h, contentW, lane.y + lane.h, guide);
        }

        // 2. Vertical date gridlines.
        for (BandGeom b : bands) {
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 150 : 165));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(b.x, axisH, b.x, contentH, guide);
        }

        // 3. Now/Next summary column on the right.
        guide.setColor(RoadmapCanvasView.withAlpha(muted, dark ? 190 : 170));
        guide.setStrokeWidth(dp(1.2f));
        guide.setPathEffect(new DashPathEffect(new float[]{dp(4f), dp(4f)}, 0f));
        canvas.drawLine(nowX, axisH, nowX, contentH, guide);
        guide.setPathEffect(null);
        nowPaint.setColor(muted);
        for (LaneGeom lane : lanes) {
            float base = lane.y + dp(14f) - nowPaint.ascent();
            for (String line : lane.nowLines) {
                canvas.drawText(line, nowX + dp(10f), base, nowPaint);
                base += lane.lineH;
            }
        }

        // 4. Unfinished tails into Now column + horizontal stop bars for dropped terminal lanes.
        for (RoadmapModel.TailSegment tail : layout.tailSegments) {
            NodeGeom last = byId.get(tail.lastPoint.point.id);
            if (last == null) continue;
            if (tail.stalled) {
                stalledDash.setColor(RoadmapStalledUi.tailStroke(context));
                stalledDash.setStrokeWidth(dp(tail.branch ? 2.4f : 3.5f));
                canvas.drawLine(last.x + dp(6f), last.y, Math.max(last.x + dp(6f), nowX - dp(10f)), last.y, stalledDash);
                RoadmapStalledUi.drawPauseBars(context, canvas, nowX - dp(3.5f), last.y, tail.branch, stroke, density);
            } else if (tail.branch) {
                int hue = RoadmapTrackPrimitives.tailColor(context, tail, branchColors);
                dashed.setColor(RoadmapCanvasView.withAlpha(hue, 200));
                dashed.setStrokeWidth(dp(2.3f));
                canvas.drawLine(last.x + dp(6f), last.y, Math.max(last.x + dp(6f), nowX - dp(2f)), last.y, dashed);
                stroke.setPathEffect(null); stroke.setColor(RoadmapCanvasView.withAlpha(hue, 215)); stroke.setStrokeWidth(dp(1.9f));
                path.reset(); path.moveTo(nowX - dp(6.5f), last.y - dp(4.2f)); path.lineTo(nowX + dp(1f), last.y); path.lineTo(nowX - dp(6.5f), last.y + dp(4.2f));
                canvas.drawPath(path, stroke);
            } else {
                int hue = RoadmapCanvasView.laneColor(context, tail.colorIndex);
                edge.setColor(RoadmapCanvasView.withAlpha(hue, 235)); edge.setStrokeWidth(dp(4.4f));
                canvas.drawLine(last.x, last.y, nowX - dp(4f), last.y, edge);
                path.reset(); path.moveTo(nowX + dp(2f), last.y); path.lineTo(nowX - dp(7f), last.y - dp(5.5f)); path.lineTo(nowX - dp(7f), last.y + dp(5.5f)); path.close();
                fill.setColor(hue); canvas.drawPath(path, fill);
            }
        }
        for (LaneGeom lane : lanes) {
            if (!lane.shared) continue;
            for (RowLaneCard card : lane.cards) {
                if (!card.dropped) continue;
                NodeGeom end = null;
                for (NodeGeom n : nodes) {
                    if (card.lane.id.equals(n.placed.point.lane) && (end == null || n.x > end.x)) end = n;
                }
                if (end == null) continue;
                int hue = RoadmapCanvasView.laneColor(context, card.lane.colorIndex);
                float bx = end.x + dp(16f);
                stroke.setPathEffect(null); stroke.setColor(RoadmapCanvasView.withAlpha(hue, 215)); stroke.setStrokeWidth(dp(2.2f));
                canvas.drawLine(end.x + dp(5f), end.y, bx, end.y, stroke);
                canvas.drawLine(bx, end.y - dp(6.5f), bx, end.y + dp(6.5f), stroke);
            }
        }

        // 5. Causal edges matching Desktop Web thick main + kinship-tinted early-fork/late-merge branches.
        List<RoadmapModel.PlacedEdge> sorted = new ArrayList<>(layout.edges);
        sorted.sort((a, b) -> Boolean.compare(a.linked, b.linked));
        for (RoadmapModel.PlacedEdge e : sorted) {
            NodeGeom from = byId.get(e.from.point.id), to = byId.get(e.to.point.id);
            if (from == null || to == null) continue;
            int hue = RoadmapTrackPrimitives.edgeColor(context, e, branchColors);
            int cKind = RoadmapTrackPrimitives.edgeCurveKind(e);
            Paint p = e.linked ? edge : dashed;
            p.setColor(RoadmapCanvasView.withAlpha(hue, e.linked ? (dark ? 235 : 225) : (dark ? 105 : 90)));
            p.setStrokeWidth(dp(e.main ? 4.2f : 2.3f));
            RoadmapTrackPrimitives.drawWideCurveKind(canvas, path, from.x, from.y, to.x, to.y, cKind, p, density);
        }

        // 6. Side-branch start pills.
        for (BranchBadgeGeom bb : branchBadges) {
            int hue = RoadmapTrackPrimitives.branchColor(context, bb.branch, bb.colorIndex, branchColors);
            String stateText = bb.branch.stalled ? stalledLabel : RoadmapTrackPrimitives.branchStateLabel(context, bb.branch.status);
            RoadmapStalledUi.drawBranchPill(context, canvas, bb.branch.displayName(), stateText,
                    bb.branch.stalled, "dropped".equals(bb.branch.status), hue,
                    bb.x, bb.y, bb.maxW, branchNamePaint, badgePaint, fill, stroke, r, density);
        }

        // 7. Web markers + halo labels.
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
                canvas.drawCircle(n.x, n.y, dp(9.5f), fill);
            }
            int haloBg = pDiff != RoadmapProposal.Highlight.NONE ? RoadmapDiffUi.pointFill(context, pDiff) : cardBg;
            RoadmapTrackPrimitives.drawWebMarker(canvas, fill, stroke, path, n.placed.point.displayKind(), n.x, n.y, density, hue, haloBg, err);
            if (n.placed.point.owner) {
                ownerPaint.setColor(ownerFg);
                canvas.drawText(context.getString(R.string.roadmap_owner_short), n.x + dp(9f), n.y - dp(7f), ownerPaint);
            }
            for (int li = 0; li < n.lines.size(); li++) {
                String line = n.lines.get(li);
                float baseline = n.labelTop + n.lineH * li - labelPaint.ascent();
                labelPaint.setStyle(Paint.Style.STROKE); labelPaint.setStrokeWidth(dp(3f));
                labelPaint.setStrokeJoin(Paint.Join.ROUND); labelPaint.setColor(haloBg);
                canvas.drawText(line, n.labelLeft, baseline, labelPaint);
                labelPaint.setStyle(Paint.Style.FILL); labelPaint.setColor(selected ? accent : text);
                canvas.drawText(line, n.labelLeft, baseline, labelPaint);
            }
        }

        // 8. Sticky left lane rail + smooth push-scroll segmented lane cards on shared rows (exact Web parity!).
        float railX = Math.max(0f, Math.min(visLeft, Math.max(0f, nowX - labelW)));
        fill.setColor(chromeBg);
        canvas.drawRect(railX, 0f, railX + labelW, contentH, fill);
        for (LaneGeom lane : lanes) {
            if (lane.shared) continue;
            int hue = RoadmapCanvasView.laneColor(context, lane.colorIndex);
            int lDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(lane.laneId);
            if (lDiff != RoadmapProposal.Highlight.NONE) {
                fill.setColor(RoadmapDiffUi.laneHeaderFill(context, lDiff));
                canvas.drawRect(railX + dp(3f), lane.y, railX + labelW, lane.y + lane.h, fill);
            } else if (lane.stalled) {
                fill.setColor(RoadmapStalledUi.laneTint(context));
                canvas.drawRect(railX + dp(3f), lane.y, railX + labelW, lane.y + lane.h, fill);
            }
            fill.setColor(lDiff != RoadmapProposal.Highlight.NONE ? RoadmapDiffUi.accentColor(context, lDiff)
                    : (lane.stalled ? RoadmapStalledUi.errorFg(context) : RoadmapCanvasView.withAlpha(hue, dark ? 200 : 175)));
            canvas.drawRect(railX, lane.y, railX + dp(3f), lane.y + lane.h, fill);
            drawCardText(canvas, railX + dp(8f), lane.y + dp(8f), labelW - dp(14f), lane.lineH,
                    hue, text, muted, stalledLabel, lane.stalled, lane.nameLines, lane.questionLines, 99);
        }
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 180 : 190));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(railX + labelW, 0f, railX + labelW, contentH, guide);

        // Shared-row segmented cards slide past each other and stick smoothly against railX (exact image.png effect).
        for (LaneGeom lane : lanes) {
            if (!lane.shared) continue;
            canvas.save();
            canvas.clipRect(railX, lane.y, nowX, lane.y + lane.labelH + dp(2f));
            for (RowLaneCard card : lane.cards) {
                float cardX = RoadmapLanePack.stickyCardPos(railX, card.spanLeft, card.spanRight, card.cardW);
                int hue = RoadmapCanvasView.laneColor(context, card.lane.colorIndex);
                int lDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(card.lane.id);
                fill.setColor(lDiff != RoadmapProposal.Highlight.NONE
                        ? RoadmapDiffUi.laneHeaderFill(context, lDiff)
                        : (card.stalled ? RoadmapStalledUi.laneTint(context) : chromeBg));
                canvas.drawRect(cardX, lane.y, cardX + card.cardW, lane.y + lane.labelH, fill);
                fill.setColor(lDiff != RoadmapProposal.Highlight.NONE ? RoadmapDiffUi.accentColor(context, lDiff)
                        : (card.stalled ? RoadmapStalledUi.errorFg(context) : hue));
                canvas.drawRect(cardX, lane.y, cardX + dp(3f), lane.y + lane.labelH, fill);
                guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 120 : 135));
                guide.setStrokeWidth(dp(0.8f));
                canvas.drawLine(cardX, lane.y + lane.labelH - dp(0.5f), cardX + card.cardW, lane.y + lane.labelH - dp(0.5f), guide);
                canvas.save();
                canvas.clipRect(cardX, lane.y, cardX + card.cardW, lane.y + lane.labelH);
                drawCardText(canvas, cardX + dp(8f), lane.y + dp(6f), card.cardW - dp(12f), lane.lineH,
                        hue, text, muted, stalledLabel, card.stalled, card.nameLines, card.subLines, 2);
                canvas.restore();
            }
            canvas.restore();
        }

        // 9. Sticky top date axis + Now/Next header.
        float axisTop = Math.max(0f, Math.min(visTop, Math.max(0f, contentH - axisH)));
        fill.setColor(chromeBg);
        canvas.drawRect(railX, axisTop, contentW, axisTop + axisH, fill);
        for (BandGeom b : bands) {
            if (b.x < railX + labelW - dp(6f)) continue;
            datePaint.setColor(muted);
            canvas.drawText(b.label, b.x + dp(5f), axisTop + dp(18f), datePaint);
        }
        datePaint.setColor(accent);
        canvas.drawText(context.getString(R.string.roadmap_now_next), nowX + dp(10f), axisTop + dp(18f), datePaint);
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 175 : 190));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(railX, axisTop + axisH, contentW, axisTop + axisH, guide);

        // 10. Top-left opaque corner cap.
        fill.setColor(chromeBg);
        canvas.drawRect(railX, axisTop, railX + labelW, axisTop + axisH, fill);
        canvas.drawLine(railX + labelW, axisTop, railX + labelW, axisTop + axisH, guide);
        canvas.drawLine(railX, axisTop + axisH, railX + labelW, axisTop + axisH, guide);
    }

    private void drawCardText(Canvas canvas, float left, float top, float maxW, float lineH,
                              int hue, int text, int muted, String stalledLabel, boolean stalled,
                              List<String> nameLines, List<String> subLines, int maxSubLines) {
        float base = top;
        laneNamePaint.setColor(RoadmapTrackPrimitives.mix(hue, text, 0.28f));
        for (String line : nameLines) {
            canvas.drawText(line, left, base - laneNamePaint.ascent(), laneNamePaint);
            base += lineH;
        }
        if (stalled) {
            RoadmapStalledUi.drawStalledPill(context, canvas, stalledLabel,
                    left, base + dp(1f), maxW, badgePaint, fill, stroke, r, density);
            base += dp(18f);
        }
        laneQuestionPaint.setColor(muted);
        int drawn = 0;
        for (String line : subLines) {
            if (drawn++ >= maxSubLines) break;
            canvas.drawText(line, left, base - laneQuestionPaint.ascent(), laneQuestionPaint);
            base += lineH;
        }
    }

    RoadmapModel.Point hitTest(float x, float y) {
        for (NodeGeom n : nodes) if (n.hit.contains(x, y)) return n.placed.point;
        return null;
    }

    float nodeX(String id) { NodeGeom n = byId.get(id); return n == null ? 0f : n.x; }
    float nodeY(String id) { NodeGeom n = byId.get(id); return n == null ? 0f : n.y; }

    private float dp(float v) { return v * density; }
    private int dpInt(float v) { return Math.round(v * density); }
    private float sp(float v) { return v * context.getResources().getDisplayMetrics().scaledDensity; }
}
