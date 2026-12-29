/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.text.Layout;
import android.text.StaticLayout;
import android.text.TextPaint;
import android.text.TextUtils;

import com.masteryip.arkstudio.model.RoadmapModel;

import java.util.ArrayList;
import java.util.List;

/**
 * Shared text-wrapping, marker-drawing, curve-drawing, and color helpers extracted from
 * {@link RoadmapTrackCanvas} so vertical/horizontal renderers stay well under the 800-line ceiling.
 */
final class RoadmapTrackPrimitives {
    private RoadmapTrackPrimitives() {}

    /** Web-style wrap: keep ASCII runs whole, break CJK per character, never ellipsize. */
    static List<String> wrapLabel(String text, TextPaint paint, float maxWidth) {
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

    static StaticLayout textLayout(String text, TextPaint paint, int width, int maxLines, int minWidthPx) {
        String safe = text == null ? "" : text;
        StaticLayout.Builder b = StaticLayout.Builder.obtain(
                        safe, 0, safe.length(), paint, Math.max(minWidthPx, width))
                .setAlignment(Layout.Alignment.ALIGN_NORMAL)
                .setLineSpacing(0f, 1.22f)
                .setIncludePad(false);
        if (maxLines > 0) b.setMaxLines(maxLines).setEllipsize(TextUtils.TruncateAt.END);
        return b.build();
    }

    static String branchStateLabel(Context context, String status) {
        if ("dropped".equals(status)) return context.getString(R.string.roadmap_branch_dropped);
        if ("merged".equals(status)) return context.getString(R.string.roadmap_branch_merged);
        if ("active".equals(status)) return context.getString(R.string.roadmap_branch_active);
        return "";
    }

    static void drawWebMarker(Canvas canvas, Paint fill, Paint stroke, Path path,
                              String kind, float x, float y, float d, int hue, int bg, int err) {
        if ("turn".equals(kind)) {
            float rad = 5.8f * d;
            path.reset();
            path.moveTo(x, y - rad);
            path.lineTo(x + rad, y);
            path.lineTo(x, y + rad);
            path.lineTo(x - rad, y);
            path.close();
            fill.setColor(hue);
            canvas.drawPath(path, fill);
            stroke.setColor(bg);
            stroke.setStrokeWidth(1.8f * d);
            canvas.drawPath(path, stroke);
            return;
        }
        float rad = 4.8f * d;
        if ("merge".equals(kind)) {
            fill.setColor(bg);
            canvas.drawCircle(x, y, 5.4f * d, fill);
            stroke.setColor(hue);
            stroke.setStrokeWidth(1.9f * d);
            canvas.drawCircle(x, y, 5.4f * d, stroke);
            fill.setColor(hue);
            canvas.drawCircle(x, y, 2.4f * d, fill);
            return;
        }
        if ("start".equals(kind)) {
            fill.setColor(bg);
            canvas.drawCircle(x, y, rad, fill);
            stroke.setColor(hue);
            stroke.setStrokeWidth(2f * d);
            canvas.drawCircle(x, y, rad, stroke);
            return;
        }
        if ("fail".equals(kind)) {
            fill.setColor(bg);
            canvas.drawCircle(x, y, rad, fill);
            stroke.setColor(err);
            stroke.setStrokeWidth(1.7f * d);
            canvas.drawCircle(x, y, rad, stroke);
            float c = 2.1f * d;
            canvas.drawLine(x - c, y - c, x + c, y + c, stroke);
            canvas.drawLine(x + c, y - c, x - c, y + c, stroke);
            return;
        }
        fill.setColor(hue);
        canvas.drawCircle(x, y, rad, fill);
        stroke.setColor(bg);
        stroke.setStrokeWidth(1.7f * d);
        canvas.drawCircle(x, y, rad, stroke);
    }

    static final int CURVE_CROSS = 0;
    static final int CURVE_FORK = 1;
    static final int CURVE_MERGE = 2;

    static int edgeCurveKind(RoadmapModel.PlacedEdge e) {
        if (!e.from.point.lane.equals(e.to.point.lane)) return CURVE_CROSS;
        if (e.from.branchTrack == e.to.branchTrack) return CURVE_CROSS;
        return e.to.branchTrack > e.from.branchTrack ? CURVE_FORK : CURVE_MERGE;
    }

    static void drawCurve(Canvas canvas, Path path, float x1, float y1, float x2, float y2, Paint p, float d) {
        drawCurveKind(canvas, path, x1, y1, x2, y2, CURVE_CROSS, p, d);
    }

    /**
     * Vertical causal curve matching Desktop Web fork/merge rhythm (T-1181):
     * forks leave the main rail early and ride straight along the branch rail;
     * merges ride straight along the branch rail and join the main rail late.
     */
    static void drawCurveKind(Canvas canvas, Path path, float x1, float y1, float x2, float y2,
                              int kind, Paint p, float d) {
        if (Math.abs(x1 - x2) < 1f) { canvas.drawLine(x1, y1, x2, y2, p); return; }
        float dy = y2 - y1;
        float absDy = Math.abs(dy);
        float bend = Math.min(36f * d, Math.max(16f * d, absDy * 0.48f));
        float dir = dy >= 0f ? 1f : -1f;
        path.reset();
        path.moveTo(x1, y1);
        if (kind == CURVE_FORK && absDy > 4f * d) {
            float endY = y1 + dir * Math.min(absDy, bend);
            float c1y = y1 + (endY - y1) * 0.52f, c2y = y1 + (endY - y1) * 0.48f;
            path.cubicTo(x1, c1y, x2, c2y, x2, endY);
            if (Math.abs(y2 - endY) > 0.5f) path.lineTo(x2, y2);
        } else if (kind == CURVE_MERGE && absDy > 4f * d) {
            float startY = y2 - dir * Math.min(absDy, bend);
            if (Math.abs(startY - y1) > 0.5f) path.lineTo(x1, startY);
            float c1y = startY + (y2 - startY) * 0.52f, c2y = startY + (y2 - startY) * 0.48f;
            path.cubicTo(x1, c1y, x2, c2y, x2, y2);
        } else {
            float midY = y2 - dir * Math.min(34f * d, Math.max(14f * d, absDy * 0.45f));
            path.cubicTo(x1, midY, x2, midY, x2, y2);
        }
        canvas.drawPath(path, p);
    }

    /** Horizontal causal curve matching Desktop Web {@code curve()} in {@code graph-roadmap-model.js}. */
    static void drawWideCurveKind(Canvas canvas, Path path, float x1, float y1, float x2, float y2,
                                  int kind, Paint p, float d) {
        if (Math.abs(y1 - y2) < 1f) { canvas.drawLine(x1, y1, x2, y2, p); return; }
        float dx = x2 - x1;
        float absDx = Math.abs(dx);
        float bend = Math.min(54f * d, Math.max(24f * d, absDx * 0.52f));
        float dir = dx >= 0f ? 1f : -1f;
        path.reset();
        path.moveTo(x1, y1);
        if (kind == CURVE_FORK && absDx > 4f * d) {
            float endX = x1 + dir * Math.min(absDx, bend);
            path.cubicTo(x1 + (endX - x1) * 0.52f, y1, x1 + (endX - x1) * 0.48f, y2, endX, y2);
            if (Math.abs(x2 - endX) > 0.5f) path.lineTo(x2, y2);
        } else if (kind == CURVE_MERGE && absDx > 4f * d) {
            float startX = x2 - dir * Math.min(absDx, bend);
            if (Math.abs(startX - x1) > 0.5f) path.lineTo(startX, y1);
            path.cubicTo(startX + (x2 - startX) * 0.52f, y1, startX + (x2 - startX) * 0.48f, y2, x2, y2);
        } else {
            float r = Math.min(64f * d, Math.max(26f * d, absDx * 0.42f));
            path.cubicTo(x1 + dir * r, y1, x2 - dir * r, y2, x2, y2);
        }
        canvas.drawPath(path, p);
    }

    static int mix(int a, int b, float t) {
        float u = 1f - t;
        int rr = Math.round(((a >> 16) & 0xFF) * u + ((b >> 16) & 0xFF) * t);
        int gg = Math.round(((a >> 8) & 0xFF) * u + ((b >> 8) & 0xFF) * t);
        int bb = Math.round((a & 0xFF) * u + (b & 0xFF) * t);
        return 0xFF000000 | (rr << 16) | (gg << 8) | bb;
    }

    /**
     * Renders a sticky segmented lane card styled identically to ordinary headers in the same axis:
     * vertical phone headers use a faint tinted fill over opaque {@code cardBg} with a {@code 2.5dp}
     * TOP accent bar (no vertical side bar), matching Desktop Web rotated 90 degrees.
     */
    static void drawSegmentedLaneCard(
            Context context, Canvas canvas,
            float left, float top, float width, float height,
            int cardBg, int tintOverlay, int accentColor, int borderColor, int textColor, int mutedColor,
            String stalledText, boolean stalled,
            StaticLayout nameLayout, StaticLayout subLayout,
            TextPaint namePaint, TextPaint subPaint, TextPaint badgePaint,
            Paint fill, Paint stroke, Paint guide, android.graphics.RectF tmp, float d) {
        fill.setColor(cardBg);
        canvas.drawRect(left, top, left + width, top + height, fill);
        if (tintOverlay != 0) {
            fill.setColor(tintOverlay);
            canvas.drawRect(left, top, left + width, top + height, fill);
        }
        fill.setColor(accentColor);
        canvas.drawRect(left + 0.5f * d, top, left + width - 0.5f * d, top + 2.5f * d, fill);
        guide.setColor(borderColor);
        guide.setStrokeWidth(1f * d);
        canvas.drawLine(left, top, left, top + height, guide);
        canvas.drawLine(left, top + height, left + width, top + height, guide);
        namePaint.setColor(mix(accentColor, textColor, 0.24f));
        canvas.save();
        canvas.translate(left + 5f * d, top + 5f * d);
        nameLayout.draw(canvas);
        canvas.restore();
        float subY = top + 5f * d + nameLayout.getHeight() + 1.5f * d;
        if (stalled) {
            RoadmapStalledUi.drawStalledPill(context, canvas, stalledText,
                    left + 5f * d, subY, width - 10f * d, badgePaint, fill, stroke, tmp, d);
            subY += 17f * d;
        }
        if (subLayout != null) {
            canvas.save();
            canvas.translate(left + 5f * d, subY);
            subPaint.setColor(mutedColor);
            subLayout.draw(canvas);
            canvas.restore();
        }
    }

    /** Populates {@code out} with Desktop-Web derived kinship ARGB colors for every branch id. */
    static void fillBranchColors(Context context, RoadmapModel.PortraitLayout layout,
                                 boolean dark, java.util.Map<String, Integer> out) {
        out.clear();
        if (layout == null) return;
        for (RoadmapModel.Lane lane : layout.visibleLanes) {
            int base = RoadmapCanvasView.laneColor(context, lane.colorIndex);
            RoadmapModel.LaneState ls = layout.laneStates.get(lane.id);
            out.putAll(com.masteryip.arkstudio.model.RoadmapBranchPalette.buildBranchColors(base, ls, dark));
        }
    }

    static int pointColor(Context context, RoadmapModel.PlacedPoint pp,
                          java.util.Map<String, Integer> branchColors) {
        if (pp.branchTrack > 0 && pp.branchState != null) {
            Integer bc = branchColors.get(pp.branchState.id);
            if (bc != null) return bc;
        }
        return RoadmapCanvasView.laneColor(context, pp.colorIndex);
    }

    static int edgeColor(Context context, RoadmapModel.PlacedEdge e,
                         java.util.Map<String, Integer> branchColors) {
        if (edgeCurveKind(e) == CURVE_FORK) return pointColor(context, e.to, branchColors);
        return pointColor(context, e.from, branchColors);
    }

    static int branchColor(Context context, RoadmapModel.BranchState bs, int fallbackColorIdx,
                           java.util.Map<String, Integer> branchColors) {
        if (bs != null) {
            Integer bc = branchColors.get(bs.id);
            if (bc != null) return bc;
        }
        return RoadmapCanvasView.laneColor(context, fallbackColorIdx);
    }

    static int tailColor(Context context, RoadmapModel.TailSegment tail,
                         java.util.Map<String, Integer> branchColors) {
        if (tail.branch && tail.branchId != null && !tail.branchId.isEmpty()) {
            Integer bc = branchColors.get(tail.branchId);
            if (bc != null) return bc;
        }
        return RoadmapCanvasView.laneColor(context, tail.colorIndex);
    }
}
