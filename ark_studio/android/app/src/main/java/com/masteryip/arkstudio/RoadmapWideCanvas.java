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
import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Wide-screen Roadmap in the desktop/Web horizontal swimlane style (T-0844 / T-0899),
 * rendering stalled badges on unfinished lanes &amp; side branches and red dashed pause-bar tails.
 */
final class RoadmapWideCanvas {
    private static final int COL_W_DP = 118;
    private static final int LABEL_W_DP = 112;
    private static final int NOW_W_DP = 168;
    private static final int AXIS_H_DP = 28;

    private static final class NodeGeom {
        final RoadmapModel.PlacedPoint placed;
        final float x, y, labelLeft, labelTop;
        final RectF hit;
        final List<String> lines;
        final float lineH;

        NodeGeom(RoadmapModel.PlacedPoint placed, float x, float y, float labelLeft, float labelTop,
                 RectF hit, List<String> lines, float lineH) {
            this.placed = placed;
            this.x = x;
            this.y = y;
            this.labelLeft = labelLeft;
            this.labelTop = labelTop;
            this.hit = hit;
            this.lines = lines;
            this.lineH = lineH;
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
    private int contentW, contentH;
    private float labelW, axisH, nowW, plotLeft, nowX;

    private static final class BandGeom {
        final float x;
        final String label;
        BandGeom(float x, String label) { this.x = x; this.label = label; }
    }

    private static final class LaneGeom {
        final String laneId;
        final float y, h;
        final int colorIndex;
        final boolean stalled;
        final List<String> nameLines, questionLines, nowLines;
        final float lineH;

        LaneGeom(String laneId, float y, float h, int colorIndex, boolean stalled, List<String> nameLines,
                 List<String> questionLines, List<String> nowLines, float lineH) {
            this.laneId = laneId == null ? "" : laneId;
            this.y = y;
            this.h = h;
            this.colorIndex = colorIndex;
            this.stalled = stalled;
            this.nameLines = nameLines;
            this.questionLines = questionLines;
            this.nowLines = nowLines;
            this.lineH = lineH;
        }
    }

    private static final class BranchBadgeGeom {
        final RoadmapModel.BranchState branch;
        final int colorIndex;
        final float x, y, maxW;

        BranchBadgeGeom(RoadmapModel.BranchState branch, int colorIndex, float x, float y, float maxW) {
            this.branch = branch;
            this.colorIndex = colorIndex;
            this.x = x;
            this.y = y;
            this.maxW = maxW;
        }
    }

    RoadmapWideCanvas(Context context) {
        this.context = context;
        density = context.getResources().getDisplayMetrics().density;
        fill.setStyle(Paint.Style.FILL);
        stroke.setStyle(Paint.Style.STROKE);
        stroke.setStrokeCap(Paint.Cap.ROUND);
        stroke.setStrokeJoin(Paint.Join.ROUND);
        edge.setStyle(Paint.Style.STROKE);
        edge.setStrokeCap(Paint.Cap.ROUND);
        edge.setStrokeJoin(Paint.Join.ROUND);
        dashed.setStyle(Paint.Style.STROKE);
        dashed.setStrokeCap(Paint.Cap.ROUND);
        dashed.setStrokeJoin(Paint.Join.ROUND);
        dashed.setPathEffect(new DashPathEffect(new float[]{dp(4f), dp(4f)}, 0f));
        stalledDash.setStyle(Paint.Style.STROKE);
        stalledDash.setStrokeCap(Paint.Cap.ROUND);
        stalledDash.setStrokeJoin(Paint.Join.ROUND);
        stalledDash.setPathEffect(new DashPathEffect(new float[]{dp(5.5f), dp(4.5f)}, 0f));
        guide.setStyle(Paint.Style.STROKE);
        labelPaint.setTypeface(Ui.regular(context));
        labelPaint.setTextSize(sp(RoadmapClarity.NODE_LABEL_SP));
        laneNamePaint.setTypeface(Ui.bold(context));
        laneNamePaint.setTextSize(sp(RoadmapClarity.LANE_NAME_SP));
        laneQuestionPaint.setTypeface(Ui.regular(context));
        laneQuestionPaint.setTextSize(sp(10f));
        badgePaint.setTypeface(Ui.bold(context));
        badgePaint.setTextSize(sp(8.5f));
        branchNamePaint.setTypeface(Ui.medium(context));
        branchNamePaint.setTextSize(sp(9.2f));
        datePaint.setTypeface(Ui.regular(context));
        datePaint.setTextSize(sp(10f));
        nowPaint.setTypeface(Ui.regular(context));
        nowPaint.setTextSize(sp(10f));
        ownerPaint.setTypeface(Ui.medium(context));
        ownerPaint.setTextSize(sp(9.5f));
    }

    void setHighlight(RoadmapProposal.Highlight next) {
        highlight = next;
    }

    void setLayout(RoadmapModel.PortraitLayout next) {
        layout = next;
        contentW = contentH = 0;
        nodes.clear(); byId.clear(); bands.clear(); lanes.clear(); branchBadges.clear();
    }

    void measure() {
        nodes.clear(); byId.clear(); bands.clear(); lanes.clear(); branchBadges.clear();
        if (layout == null || layout.points.isEmpty()) {
            contentW = dpInt(240f); contentH = dpInt(96f);
            return;
        }
        labelW = dp(LABEL_W_DP); axisH = dp(AXIS_H_DP); nowW = dp(NOW_W_DP);
        plotLeft = labelW;
        float lineH = sp(RoadmapClarity.NODE_LABEL_SP) * 1.34f;
        float colW = dp(COL_W_DP);
        float laneGap = dp(6f);

        List<RoadmapModel.Lane> visible = layout.visibleLanes;
        int nLanes = Math.max(1, visible.size());
        List<List<String>> names = new ArrayList<>(), questions = new ArrayList<>(), nows = new ArrayList<>();
        List<Float> laneHeights = new ArrayList<>();
        boolean[] laneStalled = new boolean[nLanes];
        Map<String, Integer> laneIndex = new HashMap<>();
        for (int i = 0; i < nLanes; i++) {
            RoadmapModel.Lane lane = i < visible.size() ? visible.get(i) : null;
            String lid = lane == null ? "" : lane.id;
            laneIndex.put(lid, i);
            RoadmapModel.LaneState ls = layout.laneStates.get(lid);
            laneStalled[i] = ls != null && ls.stalled;
            names.add(wrapLabel(lane == null ? "" : lane.name, laneNamePaint, labelW - dp(14f)));
            String sub = lane == null ? "" : lane.subtitle();
            questions.add(sub.isEmpty() ? new ArrayList<>() : wrapLabel(sub, laneQuestionPaint, labelW - dp(14f)));
            String nowText = "";
            if (lane != null) {
                if (!lane.now.isEmpty()) nowText += context.getString(R.string.roadmap_now, lane.now);
                if (!lane.next.isEmpty()) nowText += (nowText.isEmpty() ? "" : "\n") + context.getString(R.string.roadmap_next, lane.next);
            }
            List<String> nl = nowText.isEmpty() ? new ArrayList<>() : wrapLabel(nowText, nowPaint, nowW - dp(18f));
            nows.add(nl);
            float textH = names.get(i).size() * lineH + (laneStalled[i] ? dp(20f) : 0f)
                    + questions.get(i).size() * lineH + dp(14f);
            laneHeights.add(Math.max(dp(68f), Math.max(textH, nl.size() * lineH + dp(16f))));
        }

        // Place points in time bands (column per lane/branchTrack inside a band).
        Map<String, Integer> nextFree = new HashMap<>();
        Map<String, Integer> pointCol = new HashMap<>();
        float[] bandCols = new float[Math.max(1, layout.bands.size())];
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            int b = Math.max(0, Math.min(bandCols.length - 1, pp.bandIndex));
            String key = pp.point.lane + ":" + pp.branchTrack + ":" + b;
            int col = nextFree.getOrDefault(key, 0);
            nextFree.put(key, col + 1);
            pointCol.put(pp.point.id, col);
            bandCols[b] = Math.max(bandCols[b], col + 1);
        }
        float x = plotLeft + dp(10f);
        float[] bandX = new float[bandCols.length];
        for (int b = 0; b < bandCols.length; b++) {
            bandX[b] = x;
            if (b < layout.bands.size()) bands.add(new BandGeom(x, layout.bands.get(b).label()));
            x += Math.max(1f, bandCols[b]) * colW;
        }
        nowX = x + dp(10f);
        contentW = Math.round(nowX + nowW);

        float y = axisH + dp(4f);
        float[] laneY = new float[nLanes];
        int[] laneRowCount = new int[nLanes];
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            int li = laneIndex.getOrDefault(pp.point.lane, 0);
            laneRowCount[li] = Math.max(laneRowCount[li], pp.branchTrack + 1);
        }
        Map<String, Boolean> trackHasBadge = new HashMap<>();
        for (RoadmapModel.BranchState bs : layout.branches) {
            if (bs.named || bs.stalled) trackHasBadge.put(bs.laneId + ":" + bs.track, true);
        }

        List<float[]> laneRowOffsets = new ArrayList<>(nLanes);
        for (int i = 0; i < nLanes; i++) {
            laneY[i] = y;
            String lid = i < visible.size() ? visible.get(i).id : "";
            int rows = Math.max(1, laneRowCount[i]);
            float[] offsets = new float[rows];
            float rowsH = 0f;
            for (int br = 0; br < rows; br++) {
                boolean hasBadge = br > 0 && Boolean.TRUE.equals(trackHasBadge.get(lid + ":" + br));
                float badgePad = hasBadge ? dp(19f) : 0f;
                float rh = dp(42f) + badgePad;
                for (RoadmapModel.PlacedPoint pp : layout.points) {
                    if (laneIndex.getOrDefault(pp.point.lane, 0) == i && pp.branchTrack == br) {
                        List<String> lines = wrapLabel(pp.point.label, labelPaint, colW - dp(14f));
                        rh = Math.max(rh, badgePad + dp(22f) + lines.size() * lineH + dp(8f));
                    }
                }
                offsets[br] = rowsH;
                rowsH += rh;
            }
            laneRowOffsets.add(offsets);
            laneHeights.set(i, Math.max(laneHeights.get(i), rowsH + dp(8f)));
            y += laneHeights.get(i) + laneGap;
        }

        for (int i = 0; i < nLanes; i++) {
            String lid = i < visible.size() ? visible.get(i).id : "";
            int rows = Math.max(1, laneRowCount[i]);
            float[] offsets = laneRowOffsets.get(i);
            for (RoadmapModel.PlacedPoint pp : layout.points) {
                if (laneIndex.getOrDefault(pp.point.lane, 0) != i) continue;
                int br = Math.max(0, Math.min(rows - 1, pp.branchTrack));
                boolean hasBadge = br > 0 && Boolean.TRUE.equals(trackHasBadge.get(lid + ":" + br));
                float badgePad = hasBadge ? dp(19f) : 0f;
                int b = Math.max(0, Math.min(bandX.length - 1, pp.bandIndex));
                float px = bandX[b] + pointCol.getOrDefault(pp.point.id, 0) * colW + dp(20f);
                float py = laneY[i] + offsets[br] + badgePad + dp(14f);
                List<String> lines = wrapLabel(pp.point.label, labelPaint, colW - dp(14f));
                float ltop = py + dp(11f);
                float lleft = px - dp(8f);
                float lhPx = lines.size() * lineH;
                RectF hit = new RectF(px - dp(16f), py - dp(16f), Math.max(px + colW - dp(24f), px + dp(28f)), ltop + lhPx + dp(8f));
                NodeGeom g = new NodeGeom(pp, px, py, lleft, ltop, hit, lines, lineH);
                nodes.add(g);
                byId.put(pp.point.id, g);
            }
        }

        for (RoadmapModel.BranchState bs : layout.branches) {
            if (!bs.named && !bs.stalled) continue;
            NodeGeom first = byId.get(bs.firstPointId);
            if (first == null) continue;
            float bx = Math.max(plotLeft + dp(4f), first.x - dp(10f));
            float by = first.y - dp(24f);
            float maxW = Math.max(dp(80f), nowX - bx - dp(8f));
            branchBadges.add(new BranchBadgeGeom(bs, first.placed.colorIndex, bx, by, maxW));
        }

        for (int i = 0; i < nLanes; i++) {
            String laneId = i < visible.size() ? visible.get(i).id : "";
            int colorIndex = i < visible.size() ? visible.get(i).colorIndex : 0;
            lanes.add(new LaneGeom(laneId, laneY[i], laneHeights.get(i), colorIndex, laneStalled[i],
                    names.get(i), questions.get(i), nows.get(i), lineH));
        }
        contentH = Math.round(y + dp(6f));
    }

    private List<String> wrapLabel(String text, TextPaint paint, float maxWidth) {
        List<String> lines = new ArrayList<>();
        String s = text == null ? "" : text;
        StringBuilder line = new StringBuilder();
        int i = 0;
        while (i < s.length()) {
            int j = i; char c = s.charAt(i);
            if (c < 128 && c > ' ') {
                while (j < s.length() && s.charAt(j) < 128 && s.charAt(j) > ' ') j++;
            } else j = i + 1;
            String tok = s.substring(i, j); i = j;
            if (tok.trim().isEmpty() && line.length() == 0) continue;
            float tw = paint.measureText(tok), lw = paint.measureText(line.toString());
            if (line.length() > 0 && lw + tw > maxWidth) {
                lines.add(line.toString().trim()); line.setLength(0);
                if (tok.trim().isEmpty()) continue;
            }
            if (tw > maxWidth && line.length() == 0) {
                for (int k = 0; k < tok.length(); k++) {
                    String ch = tok.substring(k, k + 1);
                    if (line.length() > 0 && paint.measureText(line + ch) > maxWidth) { lines.add(line.toString()); line.setLength(0); }
                    line.append(ch);
                }
                continue;
            }
            line.append(tok);
        }
        if (line.length() > 0) lines.add(line.toString().trim());
        if (lines.isEmpty()) lines.add("");
        return lines;
    }

    int contentWidth() { return contentW; }
    int contentHeight() { return contentH; }

    void draw(Canvas canvas, String selectedId, boolean dark) {
        if (layout == null || nodes.isEmpty()) return;
        int chromeBg = ZhihuReviewCardView.zhihuChrome(context);
        int cardBg = Ui.cardColor(context);
        int border = Ui.border(context);
        int text = Ui.text(context);
        int muted = Ui.muted(context);
        int accent = Ui.accent(context);
        int err = Ui.semError(context);
        int ownerFg = Ui.semComment(context);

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

        // 2. Left lane label rail (with subtle red tint & stalled badge when stalled).
        fill.setColor(chromeBg);
        canvas.drawRect(0f, 0f, labelW, contentH, fill);
        String stalledLabel = context.getString(R.string.status_stalled);
        for (LaneGeom lane : lanes) {
            int hue = RoadmapCanvasView.laneColor(context, lane.colorIndex);
            int lDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(lane.laneId);
            if (lDiff != RoadmapProposal.Highlight.NONE) {
                fill.setColor(RoadmapDiffUi.laneHeaderFill(context, lDiff));
                canvas.drawRect(dp(3f), lane.y, labelW, lane.y + lane.h, fill);
            } else if (lane.stalled) {
                fill.setColor(RoadmapStalledUi.laneTint(context));
                canvas.drawRect(dp(3f), lane.y, labelW, lane.y + lane.h, fill);
            }
            fill.setColor(lDiff != RoadmapProposal.Highlight.NONE
                    ? RoadmapDiffUi.accentColor(context, lDiff)
                    : (lane.stalled
                            ? RoadmapStalledUi.errorFg(context)
                            : RoadmapCanvasView.withAlpha(hue, dark ? 180 : 150)));
            canvas.drawRect(0f, lane.y, dp(3f), lane.y + lane.h, fill);
            drawLaneText(canvas, lane, hue, text, muted, stalledLabel);
        }
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 180 : 190));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(labelW, 0f, labelW, contentH, guide);

        // 3. Date axis on top.
        for (BandGeom b : bands) {
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 150 : 165));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(b.x, axisH, b.x, contentH, guide);
            datePaint.setColor(muted);
            canvas.drawText(b.label, b.x + dp(5f), dp(18f), datePaint);
        }
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 160 : 175));
        canvas.drawLine(0f, axisH, contentW, axisH, guide);

        // 4. Now column on the right.
        guide.setColor(RoadmapCanvasView.withAlpha(muted, dark ? 190 : 170));
        guide.setStrokeWidth(dp(1.2f));
        guide.setPathEffect(new DashPathEffect(new float[]{dp(4f), dp(4f)}, 0f));
        canvas.drawLine(nowX, axisH, nowX, contentH, guide);
        guide.setPathEffect(null);
        datePaint.setColor(accent);
        canvas.drawText(context.getString(R.string.roadmap_now_next), nowX + dp(10f), dp(18f), datePaint);
        nowPaint.setColor(muted);
        for (LaneGeom lane : lanes) {
            float base = lane.y + dp(14f) - nowPaint.ascent();
            for (String line : lane.nowLines) {
                canvas.drawText(line, nowX + dp(10f), base, nowPaint);
                base += lane.lineH;
            }
        }

        // 5. Unfinished main & side-branch tails into Now column (active arrows vs red dashed pause bars).
        for (RoadmapModel.TailSegment tail : layout.tailSegments) {
            NodeGeom last = byId.get(tail.lastPoint.point.id);
            if (last == null) continue;
            if (tail.stalled) {
                stalledDash.setColor(RoadmapStalledUi.tailStroke(context));
                stalledDash.setStrokeWidth(dp(tail.branch ? 2.4f : 3.5f));
                canvas.drawLine(last.x + dp(6f), last.y, Math.max(last.x + dp(6f), nowX - dp(10f)), last.y, stalledDash);
                RoadmapStalledUi.drawPauseBars(context, canvas, nowX - dp(3.5f), last.y,
                        tail.branch, stroke, density);
            } else if (tail.branch) {
                int hue = RoadmapCanvasView.laneColor(context, tail.colorIndex);
                dashed.setColor(RoadmapCanvasView.withAlpha(hue, 200));
                dashed.setStrokeWidth(dp(2.3f));
                canvas.drawLine(last.x + dp(6f), last.y, Math.max(last.x + dp(6f), nowX - dp(2f)), last.y, dashed);
                stroke.setPathEffect(null);
                stroke.setColor(RoadmapCanvasView.withAlpha(hue, 215));
                stroke.setStrokeWidth(dp(1.9f));
                path.reset();
                path.moveTo(nowX - dp(6.5f), last.y - dp(4.2f));
                path.lineTo(nowX + dp(1f), last.y);
                path.lineTo(nowX - dp(6.5f), last.y + dp(4.2f));
                canvas.drawPath(path, stroke);
            } else {
                int hue = RoadmapCanvasView.laneColor(context, tail.colorIndex);
                edge.setColor(RoadmapCanvasView.withAlpha(hue, 235));
                edge.setStrokeWidth(dp(4.2f));
                canvas.drawLine(last.x, last.y, nowX - dp(4f), last.y, edge);
                path.reset();
                path.moveTo(nowX + dp(2f), last.y);
                path.lineTo(nowX - dp(7f), last.y - dp(5.5f));
                path.lineTo(nowX - dp(7f), last.y + dp(5.5f));
                path.close();
                fill.setColor(hue);
                canvas.drawPath(path, fill);
            }
        }

        // 6. Causal edges (unlinked faint first).
        List<RoadmapModel.PlacedEdge> sorted = new ArrayList<>(layout.edges);
        sorted.sort((a, b) -> Boolean.compare(a.linked, b.linked));
        for (RoadmapModel.PlacedEdge e : sorted) {
            NodeGeom from = byId.get(e.from.point.id), to = byId.get(e.to.point.id);
            if (from == null || to == null) continue;
            int hue = RoadmapCanvasView.laneColor(context, e.colorIndex);
            Paint p = e.linked ? edge : dashed;
            p.setColor(RoadmapCanvasView.withAlpha(hue, e.linked ? (dark ? 235 : 225) : (dark ? 105 : 90)));
            p.setStrokeWidth(dp(e.main ? 3.4f : 2.1f));
            drawCurve(canvas, from.x, from.y, to.x, to.y, p);
        }

        // 7. Side-branch start pills (including stalled / merged / dropped state).
        for (BranchBadgeGeom bb : branchBadges) {
            int hue = RoadmapCanvasView.laneColor(context, bb.colorIndex);
            String stateText = bb.branch.stalled
                    ? stalledLabel
                    : branchStateLabel(bb.branch.status);
            RoadmapStalledUi.drawBranchPill(context, canvas, bb.branch.displayName(), stateText,
                    bb.branch.stalled, "dropped".equals(bb.branch.status), hue,
                    bb.x, bb.y, bb.maxW, branchNamePaint, badgePaint, fill, stroke, r, density);
        }

        // 8. Web markers + halo labels.
        labelPaint.setTextSize(sp(RoadmapClarity.NODE_LABEL_SP));
        for (NodeGeom n : nodes) {
            int hue = RoadmapCanvasView.laneColor(context, n.placed.colorIndex);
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
            drawWebMarker(canvas, n.placed.point.displayKind(), n.x, n.y, hue, haloBg, err);
            if (n.placed.point.owner) {
                ownerPaint.setColor(ownerFg);
                canvas.drawText(context.getString(R.string.roadmap_owner_short), n.x + dp(9f), n.y - dp(7f), ownerPaint);
            }
            for (int li = 0; li < n.lines.size(); li++) {
                String line = n.lines.get(li);
                float baseline = n.labelTop + n.lineH * li - labelPaint.ascent();
                labelPaint.setStyle(Paint.Style.STROKE);
                labelPaint.setStrokeWidth(dp(3f));
                labelPaint.setStrokeJoin(Paint.Join.ROUND);
                labelPaint.setColor(haloBg);
                canvas.drawText(line, n.labelLeft, baseline, labelPaint);
                labelPaint.setStyle(Paint.Style.FILL);
                labelPaint.setColor(selected ? accent : text);
                canvas.drawText(line, n.labelLeft, baseline, labelPaint);
            }
        }
    }

    private String branchStateLabel(String status) {
        if ("dropped".equals(status)) return context.getString(R.string.roadmap_branch_dropped);
        if ("merged".equals(status)) return context.getString(R.string.roadmap_branch_merged);
        if ("active".equals(status)) return context.getString(R.string.roadmap_branch_active);
        return "";
    }

    private void drawLaneText(Canvas canvas, LaneGeom lane, int hue, int text, int muted, String stalledLabel) {
        float base = lane.y + dp(8f);
        laneNamePaint.setColor(mix(hue, text, 0.28f));
        for (String line : lane.nameLines) {
            canvas.drawText(line, dp(8f), base - laneNamePaint.ascent(), laneNamePaint);
            base += lane.lineH;
        }
        if (lane.stalled) {
            RoadmapStalledUi.drawStalledPill(context, canvas, stalledLabel,
                    dp(8f), base + dp(1f), labelW - dp(14f),
                    badgePaint, fill, stroke, r, density);
            base += dp(19f);
        }
        laneQuestionPaint.setColor(muted);
        for (String line : lane.questionLines) {
            canvas.drawText(line, dp(8f), base - laneQuestionPaint.ascent(), laneQuestionPaint);
            base += lane.lineH;
        }
    }

    private void drawWebMarker(Canvas canvas, String kind, float x, float y, int hue, int bg, int err) {
        float s = density;
        if ("turn".equals(kind)) {
            float rad = 6.2f * s;
            path.reset();
            path.moveTo(x, y - rad); path.lineTo(x + rad, y); path.lineTo(x, y + rad); path.lineTo(x - rad, y); path.close();
            fill.setColor(hue); canvas.drawPath(path, fill);
            stroke.setColor(bg); stroke.setStrokeWidth(dp(1.8f)); canvas.drawPath(path, stroke);
            return;
        }
        if ("merge".equals(kind)) {
            fill.setColor(bg); canvas.drawCircle(x, y, 5.8f * s, fill);
            stroke.setColor(hue); stroke.setStrokeWidth(dp(2.0f)); canvas.drawCircle(x, y, 5.8f * s, stroke);
            fill.setColor(hue); canvas.drawCircle(x, y, 2.6f * s, fill);
            return;
        }
        float rad = 5.2f * s;
        if ("start".equals(kind)) {
            fill.setColor(bg); canvas.drawCircle(x, y, rad, fill);
            stroke.setColor(hue); stroke.setStrokeWidth(dp(2.2f)); canvas.drawCircle(x, y, rad, stroke);
            return;
        }
        if ("fail".equals(kind)) {
            fill.setColor(bg); canvas.drawCircle(x, y, rad, fill);
            stroke.setColor(err); stroke.setStrokeWidth(dp(1.8f)); canvas.drawCircle(x, y, rad, stroke);
            float c = dp(2.3f);
            canvas.drawLine(x - c, y - c, x + c, y + c, stroke);
            canvas.drawLine(x + c, y - c, x - c, y + c, stroke);
            return;
        }
        fill.setColor(hue); canvas.drawCircle(x, y, rad, fill);
        stroke.setColor(bg); stroke.setStrokeWidth(dp(1.8f)); canvas.drawCircle(x, y, rad, stroke);
    }

    RoadmapModel.Point hitTest(float x, float y) {
        for (NodeGeom n : nodes) if (n.hit.contains(x, y)) return n.placed.point;
        return null;
    }

    float nodeX(String id) { NodeGeom n = byId.get(id); return n == null ? 0f : n.x; }
    float nodeY(String id) { NodeGeom n = byId.get(id); return n == null ? 0f : n.y; }

    private void drawCurve(Canvas canvas, float x1, float y1, float x2, float y2, Paint p) {
        if (Math.abs(y1 - y2) < 1f) { canvas.drawLine(x1, y1, x2, y2, p); return; }
        float dx = x2 - x1;
        float bend = Math.min(dp(52f), Math.max(dp(24f), Math.abs(dx) * 0.35f));
        float midX = x1 + (dx >= 0 ? bend : -bend);
        path.reset();
        path.moveTo(x1, y1);
        path.cubicTo(midX, y1, x2 - (dx >= 0 ? bend : -bend), y2, x2, y2);
        canvas.drawPath(path, p);
    }

    private static int mix(int a, int b, float t) {
        float u = 1f - t;
        int rr = Math.round(((a >> 16) & 0xFF) * u + ((b >> 16) & 0xFF) * t);
        int gg = Math.round(((a >> 8) & 0xFF) * u + ((b >> 8) & 0xFF) * t);
        int bb = Math.round((a & 0xFF) * u + (b & 0xFF) * t);
        return 0xFF000000 | (rr << 16) | (gg << 8) | bb;
    }

    private float dp(float v) { return v * density; }
    private int dpInt(float v) { return Math.round(v * density); }
    private float sp(float v) { return v * context.getResources().getDisplayMetrics().scaledDensity; }
}
