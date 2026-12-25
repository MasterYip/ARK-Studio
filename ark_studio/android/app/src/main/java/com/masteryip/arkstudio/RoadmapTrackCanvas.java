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
import android.text.Layout;
import android.text.StaticLayout;
import android.text.TextPaint;
import android.text.TextUtils;

import com.masteryip.arkstudio.model.RoadmapClarity;
import com.masteryip.arkstudio.model.RoadmapModel;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Phone vertical Roadmap in the desktop/Web visual language (T-0844 / T-0899):
 * lanes are full-height tinted columns with sticky lane headers (including stalled badges),
 * dates run down the left axis, markers use Web shapes, labels are halo text, and unfinished
 * main/branch tails extend to the bottom Now/Next row (active arrow vs red dashed pause bars).
 */
final class RoadmapTrackCanvas {
    private static final class NodeGeom {
        final RoadmapModel.PlacedPoint placed;
        final float x, y, labelLeft, labelTop;
        final RectF hit;
        final List<String> labelLines;
        final float lineH;

        NodeGeom(RoadmapModel.PlacedPoint placed, float x, float y,
                 float labelLeft, float labelTop, RectF hit, List<String> labelLines, float lineH) {
            this.placed = placed;
            this.x = x;
            this.y = y;
            this.labelLeft = labelLeft;
            this.labelTop = labelTop;
            this.hit = hit;
            this.labelLines = labelLines;
            this.lineH = lineH;
        }
    }

    private static final class BandGeom {
        final float y;
        final String label;

        BandGeom(float y, String label) {
            this.y = y;
            this.label = label;
        }
    }

    private static final class LaneGeom {
        final String laneId;
        final float left, right, x;
        final int colorIndex;
        final boolean stalled;
        final StaticLayout name, nowNext;

        LaneGeom(String laneId, float left, float right, float x, int colorIndex, boolean stalled,
                 StaticLayout name, StaticLayout nowNext) {
            this.laneId = laneId == null ? "" : laneId;
            this.left = left;
            this.right = right;
            this.x = x;
            this.colorIndex = colorIndex;
            this.stalled = stalled;
            this.name = name;
            this.nowNext = nowNext;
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
    private final TextPaint badgePaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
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
    private int measuredViewport, contentWidthPx, totalHeightPx;
    private float axisW, plotLeft, plotRight, headerH, laneW, nowY;

    RoadmapTrackCanvas(Context context) {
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
        stalledDash.setPathEffect(new DashPathEffect(new float[]{dp(5f), dp(4f)}, 0f));
        guide.setStyle(Paint.Style.STROKE);
        labelPaint.setTypeface(Ui.regular(context));
        labelPaint.setTextSize(sp(RoadmapClarity.NODE_LABEL_SP));
        laneNamePaint.setTypeface(Ui.bold(context));
        laneNamePaint.setTextSize(sp(RoadmapClarity.LANE_NAME_SP));
        badgePaint.setTypeface(Ui.bold(context));
        badgePaint.setTextSize(sp(8.5f));
        datePaint.setTypeface(Ui.regular(context));
        datePaint.setTextSize(sp(9.5f));
        nowPaint.setTypeface(Ui.regular(context));
        nowPaint.setTextSize(sp(9.5f));
        ownerPaint.setTypeface(Ui.medium(context));
        ownerPaint.setTextSize(sp(9f));
    }

    void setHighlight(RoadmapProposal.Highlight next) {
        highlight = next;
    }

    void setLayout(RoadmapModel.PortraitLayout next) {
        layout = next;
        measuredViewport = 0;
        nodes.clear();
        byId.clear();
        bands.clear();
        lanes.clear();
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
        nodes.clear();
        byId.clear();
        bands.clear();
        lanes.clear();
        if (layout == null || layout.points.isEmpty()) {
            totalHeightPx = dpInt(96f);
            contentWidthPx = viewportWidth;
            return;
        }
        float pad = dp(6f);
        axisW = dp(34f);
        plotLeft = axisW;
        int tracks = Math.max(1, layout.trackCount);
        float minLane = dp(RoadmapClarity.MIN_LANE_DP);
        laneW = Math.max(minLane, (viewportWidth - pad - plotLeft) / tracks);
        plotRight = plotLeft + laneW * tracks;
        contentWidthPx = Math.round(plotRight + pad);
        StaticLayout[] names = new StaticLayout[tracks];
        StaticLayout[] nowns = new StaticLayout[tracks];
        boolean[] trackStalled = new boolean[tracks];
        float maxHeaderContentH = 0f;
        RoadmapModel.Lane singleLane = layout.singleLaneMode && !layout.visibleLanes.isEmpty()
                ? layout.visibleLanes.get(0) : null;
        RoadmapModel.LaneState singleState = singleLane == null ? null : layout.laneStates.get(singleLane.id);
        for (int i = 0; i < tracks; i++) {
            String nameText;
            if (layout.singleLaneMode) {
                if (i == 0) {
                    nameText = singleLane != null ? singleLane.name : "";
                    trackStalled[i] = singleState != null && singleState.stalled;
                } else {
                    RoadmapModel.BranchState bs = singleState == null ? null : singleState.branchByTrack.get(i);
                    String bName = bs == null ? "" : bs.displayName();
                    nameText = !bName.isEmpty() ? bName : context.getString(R.string.roadmap_branch_n, i);
                    trackStalled[i] = bs != null && bs.stalled;
                }
            } else {
                RoadmapModel.Lane l = i < layout.visibleLanes.size() ? layout.visibleLanes.get(i) : null;
                nameText = l != null ? l.name : "";
                RoadmapModel.LaneState ls = l == null ? null : layout.laneStates.get(l.id);
                trackStalled[i] = ls != null && ls.stalled;
            }
            names[i] = textLayout(nameText, laneNamePaint, Math.round(laneW - dp(6f)), 0, false);
            float h = names[i].getHeight() + (trackStalled[i] ? dp(19f) : 0f);
            maxHeaderContentH = Math.max(maxHeaderContentH, h);
            String nowText = "";
            RoadmapModel.Lane nowLane = layout.singleLaneMode ? (i == 0 ? singleLane : null)
                    : (i < layout.visibleLanes.size() ? layout.visibleLanes.get(i) : null);
            if (nowLane != null) {
                if (!nowLane.now.isEmpty()) nowText += context.getString(R.string.roadmap_now, nowLane.now);
                if (!nowLane.next.isEmpty()) nowText += (nowText.isEmpty() ? "" : "\n") + context.getString(R.string.roadmap_next, nowLane.next);
            }
            nowns[i] = textLayout(nowText, nowPaint, Math.round(laneW - dp(6f)), 0, false);
        }
        headerH = maxHeaderContentH + dp(10f);
        for (int i = 0; i < tracks; i++) {
            float left = plotLeft + i * laneW;
            String laneId = layout.singleLaneMode
                    ? (singleLane == null ? "" : singleLane.id)
                    : (i < layout.visibleLanes.size() ? layout.visibleLanes.get(i).id : "");
            int colorIndex = layout.singleLaneMode
                    ? (singleLane == null ? 0 : singleLane.colorIndex)
                    : (i < layout.visibleLanes.size() ? layout.visibleLanes.get(i).colorIndex : 0);
            lanes.add(new LaneGeom(laneId, left, left + laneW, left + laneW * 0.5f, colorIndex, trackStalled[i], names[i], nowns[i]));
        }

        Map<String, Integer> slotById = RoadmapClarity.assignBandSlots(layout);
        int bandCount = Math.max(1, layout.bands.size());
        int[] maxSlot = new int[bandCount];
        boolean[] bandHasPoints = new boolean[bandCount];
        Map<String, List<String>> wrappedById = new HashMap<>(layout.points.size() * 2);
        float labelMaxW = laneW - dp(6f);
        float lineH = sp(RoadmapClarity.NODE_LABEL_SP) * 1.24f;
        for (RoadmapModel.PlacedPoint pp : layout.points) {
            int b = Math.max(0, Math.min(bandCount - 1, pp.bandIndex));
            int s = slotById.getOrDefault(pp.point.id, 0);
            bandHasPoints[b] = true;
            if (s > maxSlot[b]) maxSlot[b] = s;
            wrappedById.put(pp.point.id, wrapLabel(pp.point.label, labelPaint, labelMaxW));
        }

        float topPad = dp(8.5f);
        float labelGap = dp(7.5f);
        float bottomPad = dp(6.5f);
        float minBandH = dp(26f);
        float y = headerH;
        for (int b = 0; b < bandCount; b++) {
            if (!bandHasPoints[b]) continue;
            float bandStart = y;
            String bandLabel = b < layout.bands.size() ? layout.bands.get(b).label() : "";
            bands.add(new BandGeom(bandStart, bandLabel));
            y += dp(3f);
            for (int s = 0; s <= maxSlot[b]; s++) {
                float slotH = 0f;
                for (RoadmapModel.PlacedPoint pp : layout.points) {
                    int pb = Math.max(0, Math.min(bandCount - 1, pp.bandIndex));
                    if (pb != b || slotById.getOrDefault(pp.point.id, 0) != s) continue;
                    List<String> lines = wrappedById.get(pp.point.id);
                    float h = topPad + labelGap + lines.size() * lineH + bottomPad;
                    if (h > slotH) slotH = h;
                }
                if (slotH <= 0f) continue;
                for (RoadmapModel.PlacedPoint pp : layout.points) {
                    int pb = Math.max(0, Math.min(bandCount - 1, pp.bandIndex));
                    if (pb != b || slotById.getOrDefault(pp.point.id, 0) != s) continue;
                    int track = Math.max(0, Math.min(tracks - 1, pp.trackIndex));
                    LaneGeom lane = lanes.get(track);
                    float x = lane.x;
                    float nodeY = y + topPad;
                    List<String> lines = wrappedById.get(pp.point.id);
                    float labelTop = nodeY + labelGap;
                    float labelLeft = lane.left + dp(3f);
                    float labelH = lines.size() * lineH;
                    RectF hit = new RectF(lane.left + dp(1f), nodeY - dp(10f), lane.right - dp(1f), labelTop + labelH + dp(5f));
                    NodeGeom geom = new NodeGeom(pp, x, nodeY, labelLeft, labelTop, hit, lines, lineH);
                    nodes.add(geom);
                    byId.put(pp.point.id, geom);
                }
                y += slotH;
            }
            if (y < bandStart + minBandH) y = bandStart + minBandH;
        }
        float nowBlockH = dp(32f);
        for (LaneGeom lane : lanes) nowBlockH = Math.max(nowBlockH, lane.nowNext.getHeight() + dp(12f));
        nowY = y + dp(2f);
        totalHeightPx = Math.round(nowY + nowBlockH + dp(6f));
    }

    /** Web-style wrap: keep ASCII runs whole, break CJK per character, never ellipsize. */
    private List<String> wrapLabel(String text, TextPaint paint, float maxWidth) {
        List<String> lines = new ArrayList<>();
        String s = text == null ? "" : text;
        StringBuilder line = new StringBuilder();
        int i = 0;
        while (i < s.length()) {
            int j = i;
            char c = s.charAt(i);
            if (c < 128 && c > ' ') {
                while (j < s.length() && s.charAt(j) < 128 && s.charAt(j) > ' ') j++;
            } else {
                j = i + 1;
            }
            String token = s.substring(i, j);
            i = j;
            if (token.trim().isEmpty() && line.length() == 0) continue;
            float tw = paint.measureText(token);
            float lw = paint.measureText(line.toString());
            if (line.length() > 0 && lw + tw > maxWidth) {
                lines.add(line.toString().trim());
                line.setLength(0);
                if (token.trim().isEmpty()) continue;
            }
            if (tw > maxWidth && line.length() == 0) {
                for (int k = 0; k < token.length(); k++) {
                    String ch = token.substring(k, k + 1);
                    if (line.length() > 0 && paint.measureText(line + ch) > maxWidth) {
                        lines.add(line.toString());
                        line.setLength(0);
                    }
                    line.append(ch);
                }
                continue;
            }
            line.append(token);
        }
        if (line.length() > 0) lines.add(line.toString().trim());
        if (lines.isEmpty()) lines.add("");
        return lines;
    }

    private StaticLayout textLayout(String text, TextPaint paint, int width, int maxLines, boolean center) {
        String safe = text == null ? "" : text;
        StaticLayout.Builder b = StaticLayout.Builder.obtain(safe, 0, safe.length(), paint, Math.max(dpInt(24f), width))
                .setAlignment(center ? Layout.Alignment.ALIGN_CENTER : Layout.Alignment.ALIGN_NORMAL)
                .setLineSpacing(0f, 1.24f)
                .setIncludePad(false);
        if (maxLines > 0) b.setMaxLines(maxLines).setEllipsize(TextUtils.TruncateAt.END);
        return b.build();
    }

    void draw(Canvas canvas, String selectedId, boolean dark, float visLeft, float visTop) {
        if (layout == null || nodes.isEmpty()) return;
        int chromeBg = ZhihuReviewCardView.zhihuChrome(context);
        int cardBg = Ui.cardColor(context);
        int border = Ui.border(context);
        int text = Ui.text(context);
        int muted = Ui.muted(context);
        int accent = Ui.accent(context);
        int err = Ui.semError(context);
        int ownerFg = Ui.semComment(context);

        // 1. Tinted lane columns + vertical dividers + subtle Web center rails.
        for (LaneGeom lane : lanes) {
            int hue = RoadmapCanvasView.laneColor(context, lane.colorIndex);
            int lDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(lane.laneId);
            fill.setColor(lDiff != RoadmapProposal.Highlight.NONE
                    ? RoadmapDiffUi.laneFill(context, lDiff)
                    : RoadmapCanvasView.withAlpha(text, dark ? 11 : 5));
            canvas.drawRect(lane.left, headerH, lane.right, totalHeightPx, fill);
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 130 : 145));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(lane.left, 0f, lane.left, totalHeightPx, guide);
            guide.setColor(RoadmapCanvasView.withAlpha(hue, dark ? 52 : 32));
            guide.setStrokeWidth(dp(1.1f));
            canvas.drawLine(lane.x, headerH, lane.x, nowY, guide);
        }
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 150 : 165));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(lanes.get(lanes.size() - 1).right, 0f, lanes.get(lanes.size() - 1).right, totalHeightPx, guide);

        // 2. Horizontal date band grid rules.
        for (BandGeom bh : bands) {
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 165 : 195));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(plotLeft, bh.y, plotRight, bh.y, guide);
        }

        // 3. Now/Next closing row: dashed rule, per-lane text, unfinished main & branch tails.
        guide.setColor(RoadmapCanvasView.withAlpha(muted, dark ? 190 : 170));
        guide.setStrokeWidth(dp(1.1f));
        guide.setPathEffect(new DashPathEffect(new float[]{dp(4f), dp(4f)}, 0f));
        canvas.drawLine(plotLeft, nowY, plotRight, nowY, guide);
        guide.setPathEffect(null);
        for (LaneGeom lane : lanes) {
            nowPaint.setColor(muted);
            canvas.save();
            canvas.translate(lane.left + dp(3f), nowY + dp(5f));
            lane.nowNext.draw(canvas);
            canvas.restore();
        }
        drawTailSegments(canvas);

        // 4. Causal edges (layout.edges is pre-sorted: unlinked faint first, confirmed on top).
        for (RoadmapModel.PlacedEdge e : layout.edges) {
            NodeGeom from = byId.get(e.from.point.id), to = byId.get(e.to.point.id);
            if (from == null || to == null) continue;
            int hue = RoadmapCanvasView.laneColor(context, e.colorIndex);
            Paint p = e.linked ? edge : dashed;
            p.setColor(RoadmapCanvasView.withAlpha(hue, e.linked ? (dark ? 235 : 225) : (dark ? 105 : 90)));
            p.setStrokeWidth(dp(e.main ? 2.8f : 1.8f));
            drawCurve(canvas, from.x, from.y, to.x, to.y, p);
        }

        // 5. Web-style markers + halo text labels (full text, no truncation).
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
                canvas.drawCircle(n.x, n.y, dp(8.8f), fill);
            }
            int haloBg = pDiff != RoadmapProposal.Highlight.NONE ? RoadmapDiffUi.pointFill(context, pDiff) : cardBg;
            drawWebMarker(canvas, n.placed.point.displayKind(), n.x, n.y, hue, haloBg, err);
            if (n.placed.point.owner) {
                ownerPaint.setColor(ownerFg);
                String ow = context.getString(R.string.roadmap_owner_short);
                float tx = n.x - ownerPaint.measureText(ow) * 0.5f;
                tx = Math.max(n.hit.left + dp(2f), Math.min(n.hit.right - dp(2f) - ownerPaint.measureText(ow), tx));
                canvas.drawText(ow, tx, n.y - dp(7.5f), ownerPaint);
            }
            float labelW = n.hit.right - n.hit.left;
            for (int li = 0; li < n.labelLines.size(); li++) {
                String line = n.labelLines.get(li);
                float lx = n.labelLeft + Math.max(0f, (labelW - labelPaint.measureText(line)) * 0.5f);
                float baseline = n.labelTop + n.lineH * li - labelPaint.ascent();
                labelPaint.setStyle(Paint.Style.STROKE);
                labelPaint.setStrokeWidth(dp(2.6f));
                labelPaint.setStrokeJoin(Paint.Join.ROUND);
                labelPaint.setColor(haloBg);
                canvas.drawText(line, lx, baseline, labelPaint);
                labelPaint.setStyle(Paint.Style.FILL);
                labelPaint.setColor(selected ? accent : text);
                canvas.drawText(line, lx, baseline, labelPaint);
            }
        }

        // 6. Sticky left date axis (remains visible when panning right across many lanes).
        float axLeft = Math.max(0f, Math.min(visLeft, Math.max(0f, plotRight - axisW)));
        fill.setColor(chromeBg);
        canvas.drawRect(axLeft, 0f, axLeft + axisW, totalHeightPx, fill);
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 175 : 195));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(axLeft + axisW, 0f, axLeft + axisW, totalHeightPx, guide);
        for (BandGeom bh : bands) {
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 165 : 195));
            canvas.drawLine(axLeft + axisW - dp(4f), bh.y, axLeft + axisW, bh.y, guide);
            datePaint.setColor(muted);
            int sep = bh.label.indexOf(" – ");
            if (sep > 0) {
                drawAxisDate(canvas, axLeft, bh.label.substring(0, sep), bh.y + dp(10f));
                drawAxisDate(canvas, axLeft, bh.label.substring(sep + 3), bh.y + dp(20f));
            } else {
                drawAxisDate(canvas, axLeft, bh.label, bh.y + dp(12f));
            }
        }
        String nowLabel = context.getString(R.string.widget_curve_now);
        datePaint.setColor(accent);
        float nlw = datePaint.measureText(nowLabel);
        canvas.drawText(nowLabel, axLeft + Math.max(dp(2f), (axisW - nlw) * 0.5f), nowY + dp(11f), datePaint);

        // 7. Sticky top lane headers (remain visible when scrolling down long timelines).
        float hdrTop = Math.max(0f, Math.min(visTop, Math.max(0f, nowY - headerH)));
        fill.setColor(chromeBg);
        canvas.drawRect(plotLeft, hdrTop, plotRight, hdrTop + headerH, fill);
        String stalledText = context.getString(R.string.status_stalled);
        for (LaneGeom lane : lanes) {
            int hue = RoadmapCanvasView.laneColor(context, lane.colorIndex);
            int lDiff = highlight == null ? RoadmapProposal.Highlight.NONE : highlight.laneDiff(lane.laneId);
            fill.setColor(lDiff != RoadmapProposal.Highlight.NONE
                    ? RoadmapDiffUi.laneHeaderFill(context, lDiff)
                    : (lane.stalled
                            ? RoadmapStalledUi.laneTint(context)
                            : RoadmapCanvasView.withAlpha(hue, dark ? 22 : 12)));
            canvas.drawRect(lane.left, hdrTop, lane.right, hdrTop + headerH, fill);
            fill.setColor(lDiff != RoadmapProposal.Highlight.NONE
                    ? RoadmapDiffUi.accentColor(context, lDiff)
                    : (lane.stalled
                            ? RoadmapStalledUi.errorFg(context)
                            : RoadmapCanvasView.withAlpha(hue, dark ? 195 : 165)));
            canvas.drawRect(lane.left + dp(0.5f), hdrTop, lane.right - dp(0.5f), hdrTop + dp(2.4f), fill);
            guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 140 : 155));
            guide.setStrokeWidth(dp(1f));
            canvas.drawLine(lane.left, hdrTop, lane.left, hdrTop + headerH, guide);
            laneNamePaint.setColor(mix(hue, text, 0.24f));
            canvas.save();
            canvas.translate(lane.left + dp(3f), hdrTop + dp(5f));
            lane.name.draw(canvas);
            canvas.restore();
            if (lane.stalled) {
                float pillTop = hdrTop + dp(5f) + lane.name.getHeight() + dp(2f);
                RoadmapStalledUi.drawStalledPill(context, canvas, stalledText,
                        lane.left + dp(3f), pillTop, lane.right - lane.left - dp(6f),
                        badgePaint, fill, stroke, r, density);
            }
        }
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 175 : 190));
        guide.setStrokeWidth(dp(1f));
        canvas.drawLine(plotLeft, hdrTop + headerH, plotRight, hdrTop + headerH, guide);

        // 8. Top-left sticky corner cap so diagonal panning stays clean.
        fill.setColor(chromeBg);
        canvas.drawRect(axLeft, hdrTop, axLeft + axisW, hdrTop + headerH, fill);
        guide.setColor(RoadmapCanvasView.withAlpha(border, dark ? 175 : 195));
        canvas.drawLine(axLeft + axisW, hdrTop, axLeft + axisW, hdrTop + headerH, guide);
        canvas.drawLine(axLeft, hdrTop + headerH, axLeft + axisW, hdrTop + headerH, guide);
    }

    private void drawTailSegments(Canvas canvas) {
        Map<String, Integer> branchSlotCount = new HashMap<>();
        for (RoadmapModel.TailSegment tail : layout.tailSegments) {
            NodeGeom last = byId.get(tail.lastPoint.point.id);
            if (last == null) continue;
            float tx = last.x;
            if (tail.branch && !layout.singleLaneMode) {
                int idx = branchSlotCount.getOrDefault(tail.laneId, 0) + 1;
                branchSlotCount.put(tail.laneId, idx);
                float maxShift = Math.max(dp(8f), laneW * 0.34f);
                float shift = Math.min(maxShift, dp(10f) * idx);
                tx = last.x + (idx % 2 == 1 ? shift : -shift);
            }
            float startY = last.y + dp(6f);
            if (tail.stalled) {
                float endY = Math.max(startY, nowY - dp(12f));
                stalledDash.setColor(RoadmapStalledUi.tailStroke(context));
                stalledDash.setStrokeWidth(dp(tail.branch ? 2.1f : 3.0f));
                if (Math.abs(tx - last.x) < 1f) {
                    canvas.drawLine(tx, startY, tx, endY, stalledDash);
                } else {
                    drawCurve(canvas, last.x, startY, tx, endY, stalledDash);
                }
                RoadmapStalledUi.drawPauseBars(context, canvas, tx, nowY - dp(5.5f),
                        tail.branch, stroke, density);
            } else if (tail.branch) {
                int hue = RoadmapCanvasView.laneColor(context, tail.colorIndex);
                float endY = Math.max(startY, nowY - dp(4f));
                dashed.setColor(RoadmapCanvasView.withAlpha(hue, 200));
                dashed.setStrokeWidth(dp(2.0f));
                if (Math.abs(tx - last.x) < 1f) {
                    canvas.drawLine(tx, startY, tx, endY, dashed);
                } else {
                    drawCurve(canvas, last.x, startY, tx, endY, dashed);
                }
                stroke.setPathEffect(null);
                stroke.setColor(RoadmapCanvasView.withAlpha(hue, 215));
                stroke.setStrokeWidth(dp(1.8f));
                path.reset();
                path.moveTo(tx - dp(3.8f), nowY - dp(7.5f));
                path.lineTo(tx, nowY - dp(1.5f));
                path.lineTo(tx + dp(3.8f), nowY - dp(7.5f));
                canvas.drawPath(path, stroke);
            } else {
                int hue = RoadmapCanvasView.laneColor(context, tail.colorIndex);
                edge.setColor(RoadmapCanvasView.withAlpha(hue, 230));
                edge.setStrokeWidth(dp(3.2f));
                canvas.drawLine(tx, startY, tx, nowY - dp(4f), edge);
                path.reset();
                path.moveTo(tx, nowY - dp(1f));
                path.lineTo(tx - dp(4.8f), nowY - dp(8f));
                path.lineTo(tx + dp(4.8f), nowY - dp(8f));
                path.close();
                fill.setColor(hue);
                canvas.drawPath(path, fill);
            }
        }
    }

    private void drawWebMarker(Canvas canvas, String kind, float x, float y, int hue, int bg, int err) {
        float s = density;
        if ("turn".equals(kind)) {
            float rad = 5.8f * s;
            path.reset();
            path.moveTo(x, y - rad);
            path.lineTo(x + rad, y);
            path.lineTo(x, y + rad);
            path.lineTo(x - rad, y);
            path.close();
            fill.setColor(hue);
            canvas.drawPath(path, fill);
            stroke.setColor(bg);
            stroke.setStrokeWidth(dp(1.8f));
            canvas.drawPath(path, stroke);
            return;
        }
        float rad = 4.8f * s;
        if ("merge".equals(kind)) {
            fill.setColor(bg);
            canvas.drawCircle(x, y, 5.4f * s, fill);
            stroke.setColor(hue);
            stroke.setStrokeWidth(dp(1.9f));
            canvas.drawCircle(x, y, 5.4f * s, stroke);
            fill.setColor(hue);
            canvas.drawCircle(x, y, 2.4f * s, fill);
            return;
        }
        if ("start".equals(kind)) {
            fill.setColor(bg);
            canvas.drawCircle(x, y, rad, fill);
            stroke.setColor(hue);
            stroke.setStrokeWidth(dp(2f));
            canvas.drawCircle(x, y, rad, stroke);
            return;
        }
        if ("fail".equals(kind)) {
            fill.setColor(bg);
            canvas.drawCircle(x, y, rad, fill);
            stroke.setColor(err);
            stroke.setStrokeWidth(dp(1.7f));
            canvas.drawCircle(x, y, rad, stroke);
            float c = dp(2.1f);
            canvas.drawLine(x - c, y - c, x + c, y + c, stroke);
            canvas.drawLine(x + c, y - c, x - c, y + c, stroke);
            return;
        }
        fill.setColor(hue);
        canvas.drawCircle(x, y, rad, fill);
        stroke.setColor(bg);
        stroke.setStrokeWidth(dp(1.7f));
        canvas.drawCircle(x, y, rad, stroke);
    }

    RoadmapModel.Point hitTest(float x, float y) {
        for (NodeGeom n : nodes) {
            if (n.hit.contains(x, y)) return n.placed.point;
        }
        return null;
    }

    float nodeX(String pointId) {
        NodeGeom n = byId.get(pointId);
        return n == null ? 0f : n.x;
    }

    float nodeY(String pointId) {
        NodeGeom n = byId.get(pointId);
        return n == null ? 0f : n.y;
    }

    private void drawAxisDate(Canvas canvas, float axLeft, String text, float baseline) {
        float tw = datePaint.measureText(text);
        float x = axLeft + Math.max(dp(2f), (axisW - tw) * 0.5f);
        canvas.drawText(text, x, baseline, datePaint);
    }

    private void drawCurve(Canvas canvas, float x1, float y1, float x2, float y2, Paint p) {
        if (Math.abs(x1 - x2) < 1f) {
            canvas.drawLine(x1, y1, x2, y2, p);
            return;
        }
        float dy = y2 - y1;
        float bend = Math.min(dp(34f), Math.max(dp(14f), Math.abs(dy) * 0.45f));
        float midY = y2 - (dy >= 0 ? bend : -bend);
        path.reset();
        path.moveTo(x1, y1);
        path.cubicTo(x1, midY, x2, midY, x2, y2);
        canvas.drawPath(path, p);
    }

    private static int mix(int a, int b, float t) {
        float u = 1f - t;
        int r = Math.round(((a >> 16) & 0xFF) * u + ((b >> 16) & 0xFF) * t);
        int g = Math.round(((a >> 8) & 0xFF) * u + ((b >> 8) & 0xFF) * t);
        int bl = Math.round((a & 0xFF) * u + (b & 0xFF) * t);
        return 0xFF000000 | (r << 16) | (g << 8) | bl;
    }

    private float dp(float v) { return v * density; }
    private int dpInt(float v) { return Math.round(v * density); }
    private float sp(float v) { return v * context.getResources().getDisplayMetrics().scaledDensity; }
}
