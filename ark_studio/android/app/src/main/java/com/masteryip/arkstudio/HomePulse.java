/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.style.StyleSpan;
import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.LocalDate;
import java.time.format.DateTimeFormatter;
import java.time.format.DateTimeParseException;

/** Web Home's six pulse metrics and the 14-day trend, including their Map filters. */
final class HomePulse {
    enum Metric {
        ACTIVE("active", R.string.home_pulse_active, R.drawable.ic_web_play),
        BLOCKED("blocked", R.string.home_pulse_blocked, R.drawable.ic_pulse_alert),
        OVERDUE("overdue", R.string.home_pulse_overdue, R.drawable.ic_pulse_clock),
        REVIEW("review", R.string.home_pulse_review, R.drawable.ic_pulse_check),
        OPEN("open", R.string.home_pulse_open, R.drawable.ic_pulse_tasks),
        NODES("nodes", R.string.home_pulse_nodes, R.drawable.ic_pulse_node),
        TASKS("tasks", R.string.count_open_tasks, R.drawable.ic_pulse_tasks),
        IDEAS("ideas", R.string.count_ideas, R.drawable.ic_web_bulb),
        LATE_TASKS("late_tasks", R.string.home_overdue_tasks, R.drawable.ic_pulse_clock),
        LINKS("links", R.string.count_links, R.drawable.ic_web_map),
        MEDIA("media", R.string.count_media, R.drawable.ic_web_overview);

        final String key;
        final int label, icon;
        Metric(String key, int label, int icon) {
            this.key = key;
            this.label = label;
            this.icon = icon;
        }
    }

    private static final Metric[] PULSE = {
            Metric.ACTIVE, Metric.BLOCKED, Metric.OVERDUE, Metric.REVIEW, Metric.OPEN, Metric.NODES};
    private static final Metric[] LEGACY = {
            Metric.NODES, Metric.TASKS, Metric.IDEAS, Metric.LATE_TASKS, Metric.LINKS, Metric.MEDIA};

    static TextView caption(Context context, int label) {
        TextView text = Ui.label(context, context.getString(label), 11, Ui.muted(context), true);
        text.setIncludeFontPadding(false);
        text.setAllCaps(true);
        text.setLetterSpacing(.1f);
        return text;
    }

    static LinearLayout panel(ShellActivity a, JSONObject dashboard, JSONObject stats) {
        LinearLayout panel = tiles(a, dashboard, stats);
        JSONArray days = dashboard == null ? null : dashboard.optJSONArray("days");
        if (days != null && days.length() > 0) panel.addView(trend(a, days));
        return panel;
    }

    static LinearLayout tiles(ShellActivity a, JSONObject dashboard, JSONObject stats) {
        LinearLayout panel = Ui.column(a);
        JSONObject kpis = dashboard == null ? null : dashboard.optJSONObject("kpis");
        LinearLayout row = null;
        int columns = a.getResources().getConfiguration().screenWidthDp >= 760 ? 3 : 2;
        Metric[] metrics = kpis == null ? LEGACY : PULSE;
        for (int i = 0; i < metrics.length; i++) {
            Metric metric = metrics[i];
            int col = i % columns;
            if (col == 0) {
                row = Ui.row(a);
                row.setGravity(Gravity.TOP);
                panel.addView(row);
            }
            JSONObject data = kpis == null ? null : kpis.optJSONObject(metric.key);
            int value = count(metric, data, stats);
            LinearLayout.LayoutParams position = Ui.lp(0, Ui.MATCH, 1);
            position.setMargins(0, Ui.dp(a, 4), col == columns-1 ? 0 : Ui.dp(a, 8), Ui.dp(a, 4));
            row.addView(tile(a, metric, value, data, stats), position);
        }
        return panel;
    }

    // Bootstrap counts overdue tasks only and includes topics in by_status. Keep
    // legacy labels and query scopes rather than substituting those for overview's work KPIs.
    static int count(Metric metric, JSONObject kpi, JSONObject stats) {
        if (kpi != null && !kpi.isNull("now")) return kpi.optInt("now", -1);
        if (stats == null) return -1;
        switch (metric) {
            case NODES: return stats.optInt("total", -1);
            case LINKS: case MEDIA: return stats.optInt(metric.key, -1);
            case LATE_TASKS: return stats.optInt("overdue", -1);
            case IDEAS:
                JSONObject types = stats.optJSONObject("by_type");
                return types == null ? -1 : types.optInt("idea");
            case TASKS:
                JSONObject tasks = stats.optJSONObject("tasks");
                return tasks == null ? -1 : tasks.optInt("open", -1);
            default: return -1;
        }
    }

    private static LinearLayout tile(ShellActivity a, Metric metric, int value, JSONObject data, JSONObject stats) {
        LinearLayout card = Ui.card(a);
        int side = Ui.dp(a, 11), top = Ui.dp(a, 7);
        card.setPadding(side, top, side, top);
        LinearLayout label = Ui.row(a);
        ImageView icon = new ImageView(a);
        icon.setImageResource(metric.icon);
        icon.setColorFilter(Ui.muted(a));
        label.addView(icon, Ui.margins(a, Ui.dp(a, 12), Ui.dp(a, 12), 0, 0, 5, 0));
        label.addView(caption(a, metric.label), Ui.lp(0, Ui.WRAP, 1));
        card.addView(label);
        int color = metric == Metric.BLOCKED && value > 0 ? Ui.warn(a)
                : metric == Metric.OVERDUE && value > 0 ? Ui.danger(a) : Ui.text(a);
        TextView number = Ui.label(a, value < 0 ? "—" : String.valueOf(value), 24, color, true);
        number.setIncludeFontPadding(false);
        card.addView(number);
        CharSequence sub = "";
        if (metric == Metric.OPEN) sub = a.getString(R.string.home_open_hint);
        else if (metric == Metric.NODES && stats != null && stats.has("links"))
            sub = a.getString(R.string.home_node_links, stats.optInt("links"));
        else if (data != null && !data.isNull("delta")) {
            int delta = data.optInt("delta");
            String sign = delta == 0 ? "±0" : (delta > 0 ? "+" : "−") + Math.abs(delta);
            String line = a.getString(R.string.home_week_delta, sign);
            SpannableString styled = new SpannableString(line);
            int start = line.indexOf(sign);
            if (start >= 0) styled.setSpan(new StyleSpan(android.graphics.Typeface.BOLD),
                    start, start + sign.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
            sub = styled;
        }
        if (sub.length() > 0) card.addView(Ui.label(a, sub, 12, Ui.muted(a), false));
        switch (metric) {
            case NODES: case IDEAS:
                Ui.clickable(card, WorkspaceMenu.openClick(a, metric == Metric.NODES ? WebRoutes.MAP : WebRoutes.IDEAS));
                break;
            case TASKS:
                Ui.clickable(card, v -> a.select(ShellActivity.TAB_TASKS));
                break;
            case LINKS: case MEDIA:
                break; // Bootstrap totals have no corresponding list.
            default:
                Ui.clickable(card, com.masteryip.arkstudio.ui.Async.startClick(a, NodeBrowserActivity.filteredMap(a, metric.key, a.getString(metric.label))));
        }
        return card;
    }

    static View trend(ShellActivity a, JSONArray days) {
        LinearLayout card = Ui.card(a);
        card.setPadding(Ui.dp(a, 12), Ui.dp(a, 6), Ui.dp(a, 12), Ui.dp(a, 5));
        card.addView(caption(a, R.string.home_trend));
        LinearLayout legend = Ui.row(a);
        int created = 0, completed = 0, peak = 1;
        for (int i = 0; i < days.length(); i++) {
            JSONObject day = days.optJSONObject(i);
            if (day == null) continue;
            int c = day.optInt("created"), d = day.optInt("completed");
            created += c;
            completed += d;
            peak = Math.max(peak, Math.max(c, d));
        }
        legend(a, legend, R.string.home_created, created, Ui.accent(a));
        legend(a, legend, R.string.home_completed, completed, Ui.ok(a));
        card.addView(legend);
        LinearLayout bars = Ui.row(a);
        bars.setGravity(Gravity.BOTTOM);
        for (int i = 0; i < days.length(); i++) {
            JSONObject day = days.optJSONObject(i);
            LinearLayout pair = Ui.row(a);
            pair.setGravity(Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
            if (day != null) {
                bar(a, pair, day.optInt("created"), peak, Ui.accent(a));
                bar(a, pair, day.optInt("completed"), peak, Ui.ok(a));
            }
            bars.addView(pair, Ui.lp(0, Ui.MATCH, 1));
        }
        card.addView(bars, Ui.lp(Ui.MATCH, Ui.dp(a, 21)));
        card.addView(Ui.divider(a));
        LinearLayout axis = Ui.row(a);
        JSONObject first = days.optJSONObject(0);
        String date = first == null ? "" : first.optString("date");
        try {
            date = LocalDate.parse(date).format(DateTimeFormatter.ofPattern("MMM d",
                    a.getResources().getConfiguration().getLocales().get(0)));
        } catch (DateTimeParseException ignored) { /* Show the server's date. */ }
        axis.addView(Ui.label(a, date, 10, Ui.muted(a), false), Ui.lp(0, Ui.WRAP, 1));
        axis.addView(Ui.label(a, a.getString(R.string.home_today), 10, Ui.muted(a), false));
        card.addView(axis);
        Ui.clickable(card, com.masteryip.arkstudio.ui.Async.startClick(a, NodeBrowserActivity.filteredMap(a, "trend", a.getString(R.string.home_trend))));
        return card;
    }

    private static void legend(Context c, LinearLayout row, int name, int count, int color) {
        View swatch = new View(c);
        swatch.setBackground(Ui.rounded(color, 0, c, 2));
        row.addView(swatch, Ui.margins(c, Ui.dp(c, 8), Ui.dp(c, 8), 0, 0, 4, 0));
        row.addView(Ui.label(c, c.getString(name), 12, Ui.muted(c), false));
        row.addView(Ui.label(c, String.valueOf(count), 12, Ui.text(c), true),
                Ui.margins(c, Ui.WRAP, Ui.WRAP, 4, 0, 6, 0));
    }

    private static void bar(Context c, LinearLayout pair, int value, int peak, int color) {
        View bar = new View(c);
        bar.setBackground(Ui.rounded(color, 0, c, 2));
        int height = value > 0 ? Math.max(Ui.dp(c, 2), Math.round(Ui.dp(c, 19) * (float)value / peak)) : 0;
        pair.addView(bar, Ui.margins(c, Ui.dp(c, 5), height, 0, 0, 1, 0));
    }

    private HomePulse() {}
}
