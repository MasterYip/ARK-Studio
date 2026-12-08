/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.graphics.*;
import android.view.Gravity;
import android.view.View;
import android.widget.*;

import com.masteryip.arkstudio.ui.*;

import org.json.JSONObject;

import java.time.LocalDate;
import java.time.format.*;
import java.util.*;

/**
 * One date axis for all member bars, with fixed node titles and a horizontally scrollable calendar.
 */
final class TopicTimeline {
    private final ResearchActivity a;
    private final List<JSONObject> members = new ArrayList<>();
    private long first = Long.MAX_VALUE, last = Long.MIN_VALUE;
    private int width;
    private static final int HEIGHT = 40, HEADER = 41;

    static void render(ResearchActivity a, List<JSONObject> members) {
        new TopicTimeline(a, members).render();
    }

    private TopicTimeline(ResearchActivity a, List<JSONObject> input) {
        this.a = a;
        for (JSONObject item : input) {
            if (!matches(item, a.query)) continue;
            try {
                long start = day(item, false), end = day(item, true);
                first = Math.min(first, start);
                last = Math.max(last, Math.max(start, end));
                members.add(item);
            } catch (DateTimeParseException ignored) {
            }
        }
        members.sort(Comparator.comparing(m -> date(m, false)));
    }

    private long day(JSONObject item, boolean end) {
        return LocalDate.parse(date(item, end)).toEpochDay();
    }

    private int dp(int n) {
        return Ui.dp(a, n);
    }

    private void render() {
        if (members.isEmpty()) {
            a.content.addView(Ui.small(a, a.getString(R.string.node_no_results)));
            return;
        }
        first--;
        last = Math.max(first + 6, last + 1);
        int label =
                Math.max(
                        104,
                        Math.min(
                                164,
                                Math.round(
                                        a.getResources().getConfiguration().screenWidthDp * .34f)));
        width = Math.max(174, Math.min(1200, (int) Math.min(1200, (last - first + 1) * 25)));
        LinearLayout panel = Ui.row(a);
        panel.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 7));
        a.content.addView(panel);
        LinearLayout names = Ui.column(a);
        panel.addView(names, Ui.lp(dp(label), Ui.WRAP));
        names.addView(
                Ui.small(a, a.getString(R.string.tp_members)),
                Ui.margins(a, Ui.MATCH, dp(HEADER), 5, 0, 0, 0));
        HorizontalScrollView viewport = new HorizontalScrollView(a);
        viewport.setFillViewport(true);
        panel.addView(viewport, Ui.lp(0, Ui.WRAP, 1));
        LinearLayout chart = Ui.column(a);
        viewport.addView(chart, Ui.lp(dp(width), Ui.WRAP));
        chart.addView(new Track(null), Ui.lp(Ui.MATCH, dp(HEADER)));
        a.clamp(members.size());
        for (int i = a.offset;
                i < Math.min(a.offset + ResearchActivity.PAGE, members.size());
                i++) {
            JSONObject item = members.get(i);
            TextView title = Ui.label(a, text(item, "title"), 12, Ui.text(a), false);
            title.setGravity(Gravity.CENTER_VERTICAL);
            title.setPadding(dp(5), 0, dp(3), 0);
            title.setMaxLines(2);
            title.setEllipsize(android.text.TextUtils.TruncateAt.END);
            Ui.clickable(title, v -> a.unit(item));
            NodeMenu.attach(a, title, item);
            names.addView(title, Ui.lp(Ui.MATCH, dp(HEIGHT)));
            names.addView(Ui.divider(a));
            Track bar = new Track(item);
            bar.setContentDescription(
                    text(item, "title") + " · " + date(item, false) + " – " + date(item, true));
            Ui.clickable(bar, v -> a.unit(item));
            NodeMenu.attach(a, bar, item);
            chart.addView(bar, Ui.lp(Ui.MATCH, dp(HEIGHT)));
            chart.addView(Ui.divider(a));
        }
        a.paging(members.size(), false);
    }

    private final class Track extends View {
        private final JSONObject unit;
        private final Paint p = new Paint(Paint.ANTI_ALIAS_FLAG);

        Track(JSONObject unit) {
            super(a);
            this.unit = unit;
        }

        private float at(long day) {
            return (float) (day - first) / (last - first + 1) * getWidth();
        }

        @Override
        protected void onDraw(Canvas c) {
            super.onDraw(c);
            int h = getHeight();
            long span = last - first + 1,
                    step = Math.max(1, (long) Math.ceil(span / (double) Math.max(3, width / 37)));
            p.setTextSize(dp(10));
            p.setStrokeWidth(dp(1));
            for (long d = first; d <= last; d += step) {
                float x = at(d);
                p.setColor(Ui.border(a));
                c.drawLine(x, unit == null ? dp(18) : 0, x, h, p);
                if (unit == null) {
                    p.setColor(Ui.muted(a));
                    c.drawText(
                            String.valueOf(LocalDate.ofEpochDay(d).getDayOfMonth()),
                            x + dp(3),
                            h - dp(5),
                            p);
                }
            }
            if (unit == null) {
                p.setColor(Ui.text(a));
                String range =
                        LocalDate.ofEpochDay(first)
                                .format(
                                        DateTimeFormatter.ofPattern(
                                                "MMM yyyy",
                                                a.getResources()
                                                        .getConfiguration()
                                                        .getLocales()
                                                        .get(0)));
                c.drawText(range, dp(3), dp(13), p);
            } else {
                long d = day(unit, false), e = Math.max(d, day(unit, true));
                float x = at(d), right = Math.max(x + dp(14), at(e + 1));
                int barColor = Ui.statusColor(a, text(unit, "status"));
                p.setColor(barColor);
                c.drawRoundRect(x, dp(10), right, dp(29), dp(4), dp(4), p);
                c.save();
                c.clipRect(x, dp(10), right, dp(29));
                int darkInk = android.graphics.Color.BLACK, lightInk = android.graphics.Color.WHITE;
                p.setColor(
                        androidx.core.graphics.ColorUtils.calculateContrast(darkInk, barColor)
                                        > androidx.core.graphics.ColorUtils.calculateContrast(
                                                lightInk, barColor)
                                ? darkInk
                                : lightInk);
                p.setTextSize(dp(10));
                c.drawText(text(unit, "title"), x + dp(3), dp(23), p);
                c.restore();
            }
            long today = LocalDate.now().toEpochDay();
            if (today >= first && today <= last) {
                p.setColor(0xffdf6370);
                float x = at(today);
                c.drawLine(x, 0, x, h, p);
            }
        }
    }
}
