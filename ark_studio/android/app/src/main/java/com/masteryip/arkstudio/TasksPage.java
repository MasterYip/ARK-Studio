package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.os.Bundle;
import android.graphics.Typeface;
import android.text.TextUtils;
import android.widget.HorizontalScrollView;
import com.masteryip.arkstudio.ui.Fmt;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.widget.Button;
import android.widget.EditText;
import android.widget.Spinner;
import android.widget.ArrayAdapter;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Board;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;

import java.util.LinkedHashMap;

import java.util.StringJoiner;

/** Native counterpart of the mobile Web task summary, status columns and line lanes. */
final class TasksPage extends ShellActivity.Page {
    private static final int PAGE_SIZE = 12;
    private static final List<String> LANES = Board.LANES;
    private String column = "";
    private String query = "";
    private boolean byLine;
    private final Bundle limits = new Bundle();
    private Map<String, List<JSONObject>> columns;

    TasksPage(ShellActivity activity) {
        super(activity);
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.nav_tasks);
    }

    @Override
    long periodMs() {
        return 30000;
    }

    @Override
    void load(boolean user) {
        ArkClient api = a.api;
        fetch(() -> {
            JSONArray all = new JSONArray();
            int offset = 0;
            JSONObject result;
            do {
                result = api.get("/api/units?type=task&sort=created&limit=1000&facets=0&slim=1&offset=" + offset);
                JSONArray items = result.getJSONArray("items");
                if (items.length() == 0) break;
                for (int i = 0; i < items.length(); i++) all.put(items.get(i));
                offset += items.length();
            } while (offset < result.optInt("total", offset));
            return Board.columns(all);
        }, grouped -> {
            columns = grouped;
            render();
        }, this::failed);
    }

    @Override
    void invalidate() {
        super.invalidate();
        columns = null;
        column = "";
        query = "";
        limits.clear();
        byLine = false;
    }

    @Override
    void saveState(Bundle state) {
        super.saveState(state);
        state.putString("column", column);
        state.putString("query", query);
        state.putBundle("limits", new Bundle(limits));
        state.putBoolean("byLine", byLine);
    }

    @Override
    void restoreState(Bundle state) {
        super.restoreState(state);
        column = state.getString("column", "");
        query = state.getString("query", "");
        Bundle saved = state.getBundle("limits");
        if (saved != null) limits.putAll(saved);
        byLine = state.getBoolean("byLine");
    }

    private void render() {
        content.removeAllViews();
        Map<String, List<JSONObject>> groups = new LinkedHashMap<>();
        for (String lane : LANES) groups.put(lane, new ArrayList<>());
        String needle = query.toLowerCase(Locale.ROOT);
        for (String status : Board.COLUMNS) {
            if (!column.isEmpty() && !column.equals(status)) continue;
            String lane = "open".equals(status) || "inbox".equals(status) ? "todo" : status;
            for (JSONObject task : columns.get(status)) {
                String text = task.optString("uid") + " " + task.optString("title");
                if (text.toLowerCase(Locale.ROOT).contains(needle)) groups.get(lane).add(task);
            }
        }
        for (List<JSONObject> tasks : groups.values()) {
            tasks.sort((x, y) -> {
                int date = Long.compare(Fmt.parseIso(y.optString("updated_at")), Fmt.parseIso(x.optString("updated_at")));
                return date != 0 ? date : Integer.compare(Board.importanceRank(x.optString("importance")),
                        Board.importanceRank(y.optString("importance")));
            });
        }
        toolbar();
        summary(groups);
        boolean filtered = !column.isEmpty() || !query.isEmpty();
        int matches = 0;
        for (List<JSONObject> list : groups.values()) matches += list.size();
        List<View> lanes = new ArrayList<>();
        if (matches == 0 && filtered) content.addView(Ui.small(a, a.getString(R.string.board_no_matches)));
        else if (byLine) {
            long cutoff = System.currentTimeMillis() - 14L * 24 * 60 * 60 * 1000;
            groups.get("done").removeIf(task -> Fmt.parseIso(task.optString("updated_at")) < cutoff);
            lineMatrix(groups);
        } else {
            for (String lane : LANES) {
                if (!filtered || !groups.get(lane).isEmpty()) lanes.add(laneView(laneName(lane), lane, groups.get(lane)));
            }
        }
        int width = a.getResources().getConfiguration().screenWidthDp;
        int perRow = Math.max(1, Math.min(5, width / 270));
        for (int i = 0; i < lanes.size(); i += perRow) {
            LinearLayout row = Ui.row(a);
            row.setGravity(Gravity.TOP);
            content.addView(row);
            for (int j = 0; j < perRow; j++) {
                View tile = i + j < lanes.size() ? lanes.get(i + j) : new View(a);
                LinearLayout.LayoutParams cell = Ui.lp(0, Ui.WRAP, 1);
                cell.setMargins(0, dp(5), j + 1 < perRow ? dp(8) : 0, dp(4));
                row.addView(tile, cell);
            }
        }
        rendered();
    }

    private void toolbar() {
        String filter = query.isEmpty() ? column.isEmpty() ? a.getString(R.string.board_filter) : statusLabel(a, column) : query;
        HorizontalScrollView bar = new HorizontalScrollView(a);
        bar.setFillViewport(true);
        bar.setHorizontalScrollBarEnabled(false);
        LinearLayout actions = Ui.row(a);
        bar.addView(actions);
        action(actions, a.getString(R.string.board_graph_checks), false, v -> TaskBoardActions.graphChecks(a));
        action(actions, filter, false, v -> filterDialog());
        Button create = action(actions, a.getString(R.string.board_new_task), true, v -> TaskBoardActions.newTask(a));
        create.setEnabled(!a.session.isReadOnly());
        content.addView(bar, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 5));
    }

    private Button action(LinearLayout row, String text, boolean primary, View.OnClickListener click) {
        Button b = Ui.button(a, text, primary, false);
        b.setMinWidth(0);
        b.setMinimumWidth(0);
        b.setTextSize(13);
        b.setPadding(dp(10), 0, dp(10), 0);
        b.setOnClickListener(click);
        row.addView(b, Ui.margins(a, Ui.WRAP, Ui.WRAP, row.getChildCount() == 0 ? 0 : 5, 0, 0, 0));
        return b;
    }

    private int dp(int value) { return Ui.dp(a, value); }

    private String laneName(String lane) {
        return "todo".equals(lane) ? a.getString(R.string.board_todo) : statusLabel(a, lane);
    }

    private int laneColor(String lane) {
        switch (lane) {
            case "todo": case "open": case "inbox": return Ui.color(a, R.color.board_todo);
            case "review": return Ui.color(a, R.color.board_review);
            case "blocked": return Ui.warn(a);
            case "done": return Ui.ok(a);
            default: return Ui.accent(a);
        }
    }

    private void summary(Map<String, List<JSONObject>> groups) {
        LinearLayout box = Ui.card(a);
        int total = 0;
        for (List<JSONObject> list : groups.values()) total += list.size();
        int done = groups.get("done").size();
        LinearLayout top = Ui.row(a);
        box.addView(top);
        top.addView(Ui.label(a, a.getString(R.string.nav_tasks) + "  " + total, 14, Ui.text(a), true));
        TextView complete = Ui.label(a, a.getString(R.string.board_completed, done,
                total == 0 ? 0 : Math.round(100f * done / total)), 12, Ui.muted(a), false);
        top.addView(complete, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        LinearLayout modes = Ui.row(a);
        modes.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 7));
        mode(modes, R.string.board_by_status, false);
        mode(modes, R.string.board_by_line, true);
        // Keep both controls and counts readable when Android's font scale increases.
        int available = content.getWidth() > 0 ? content.getWidth() : a.getResources().getDisplayMetrics().widthPixels;
        int width = available - content.getPaddingLeft() - content.getPaddingRight() - box.getPaddingLeft() - box.getPaddingRight();
        top.measure(0, 0);
        modes.measure(0, 0);
        if (width > 0 && top.getMeasuredWidth() + modes.getMeasuredWidth() + dp(6) <= width) {
            top.addView(new View(a), Ui.lp(0, 1, 1));
            top.addView(modes);
        } else box.addView(modes, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 4, 0, 0));
        LinearLayout bar = Ui.row(a);
        bar.setBackground(Ui.rounded(Ui.codeBg(a), 0, a, 5));
        bar.setClipToOutline(true);
        bar.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS);
        box.addView(bar, Ui.margins(a, Ui.MATCH, dp(15), 0, 7, 0, 4));
        LinearLayout legend = Ui.row(a);
        box.addView(legend);
        int used = 0;
        for (String lane : LANES) {
            int count = groups.get(lane).size();
            if (count > 0) {
                TextView segment = Ui.label(a, String.valueOf(count), 10, android.graphics.Color.BLACK, true);
                segment.setTextColor(android.graphics.Color.luminance(laneColor(lane)) > 0.18f
                        ? android.graphics.Color.BLACK : android.graphics.Color.WHITE);
                segment.setGravity(Gravity.CENTER);
                segment.setIncludeFontPadding(false);
                if ((long) width * count / total < segment.getPaint().measureText(segment.getText().toString()) + dp(4)) segment.setText("");
                segment.setBackgroundColor(laneColor(lane));
                LinearLayout.LayoutParams weight = Ui.lp(0, Ui.MATCH, count);
                weight.setMarginEnd(dp(1));
                bar.addView(segment, weight);
            }
            LinearLayout key = Ui.row(a);
            View marker = new View(a);
            marker.setBackground(Ui.rounded(laneColor(lane), 0, a, 2));
            key.addView(marker, Ui.margins(a, dp(8), dp(8), 0, 0, 4, 0));
            key.addView(Ui.label(a, laneName(lane) + " " + count, 11, Ui.muted(a), false));
            key.measure(0, 0);
            int size = key.getMeasuredWidth() + dp(9);
            if (width > 0 && used > 0 && used + size > width) {
                legend = Ui.row(a);
                box.addView(legend);
                used = 0;
            }
            legend.addView(key, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 3, 9, 1));
            used += size;
        }
        content.addView(box);
    }

    private void mode(LinearLayout modes, int text, boolean lines) {
        TextView v = Ui.label(a, a.getString(text), 12, lines == byLine ? Ui.text(a) : Ui.muted(a), lines == byLine);
        v.setPadding(dp(9), dp(7), dp(9), dp(7));
        v.setMinHeight(dp(36));
        v.setGravity(Gravity.CENTER);
        v.setSelected(lines == byLine);
        if (lines == byLine) v.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 6));
        Ui.clickable(v, view -> {
            if (byLine != lines) { byLine = lines; render(); }
        });
        modes.addView(v);
    }

    private View laneView(String title, String status, List<JSONObject> tasks) {
        String key = status == null ? "line/" + title : status;
        int limit = limits.getInt(key, PAGE_SIZE);
        LinearLayout lane = Ui.column(a);
        int color = status == null ? Ui.color(a, R.color.board_review) : laneColor(status);
        lane.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 10));
        lane.setClipToOutline(true);
        View stripe = new View(a);
        stripe.setBackgroundColor(color);
        lane.addView(stripe, Ui.lp(Ui.MATCH, dp(3)));
        LinearLayout head = Ui.row(a);
        head.setPadding(dp(10), dp(7), dp(10), dp(7));
        View dot = new View(a);
        dot.setBackground(Ui.rounded(color, 0, a, 4));
        head.addView(dot, Ui.margins(a, dp(7), dp(7), 0, 0, 6, 0));
        head.addView(Ui.label(a, title, 14, Ui.text(a), true), Ui.lp(0, Ui.WRAP, 1));
        head.addView(Ui.label(a, String.valueOf(tasks.size()), 12, Ui.muted(a), false));
        lane.addView(head);
        lane.addView(Ui.divider(a));
        if (tasks.isEmpty()) lane.addView(Ui.small(a, a.getString(R.string.column_empty, title)),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 10, 8, 10, 9));
        for (int i = 0; i < Math.min(limit, tasks.size()); i++) {
            lane.addView(card(tasks.get(i)), Ui.margins(a, Ui.MATCH, Ui.WRAP, 7, 5, 7, 2));
        }
        if (limit < tasks.size()) {
            Button more = Ui.button(a, a.getString(R.string.board_more_tasks), false, false);
            more.setOnClickListener(v -> { limits.putInt(key, limit + PAGE_SIZE); render(); });
            lane.addView(more, Ui.margins(a, Ui.MATCH, Ui.WRAP, 7, 4, 7, 2));
        }
        lane.addView(Ui.space(a, 5));
        return lane;
    }

    private List<String> statuses() {
        List<String> names = new ArrayList<>();
        names.add(""); // all
        names.addAll(Board.COLUMNS);
        return names;
    }

    private String columnLabel(String name) {
        if (name.isEmpty()) return a.getString(R.string.board_all_tasks);
        return a.getString(R.string.board_status_count, statusLabel(a, name), columns.get(name).size());
    }

    private void filterDialog() {
        List<String> names = statuses();
        String[] labels = new String[names.size()];
        for (int i = 0; i < labels.length; i++) labels[i] = columnLabel(names.get(i));
        LinearLayout body = Ui.column(a);
        int pad = Ui.dp(a, 20);
        body.setPadding(pad, 0, pad, 0);
        body.setFocusableInTouchMode(true);
        EditText input = Ui.input(a, a.getString(R.string.board_search_hint), InputType.TYPE_CLASS_TEXT);
        input.setSingleLine(true);
        input.setText(query);
        Spinner status = new Spinner(a, Spinner.MODE_DROPDOWN);
        ArrayAdapter<String> choices = new ArrayAdapter<>(a, android.R.layout.simple_spinner_item, labels);
        choices.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        status.setAdapter(choices);
        status.setSelection(names.indexOf(column));
        status.setMinimumHeight(Ui.dp(a, 48));
        body.addView(status);
        body.addView(input);
        AlertDialog picker = new ArkDialogs.Platform(a)
                .setTitle(R.string.board_filter)
                .setView(body)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(android.R.string.ok, (dialog, which) -> {
                    int index = status.getSelectedItemPosition();
                    applyFilter(names.get(index), input.getText().toString().trim());
                }).create();
        picker.show();
        Window window = picker.getWindow();
        if (window != null && a.getResources().getConfiguration().screenWidthDp < 720) {
            window.setGravity(Gravity.BOTTOM);
            window.setLayout(Ui.MATCH, Ui.WRAP);
        }
    }

    private void applyFilter(String name, String text) {
        column = name;
        query = text;
        limits.clear();
        scroll.scrollTo(0, 0);
        render();
    }

    static String statusLabel(android.content.Context c, String status) {
        switch (status == null ? "" : status) {
            case "inbox": return c.getString(R.string.status_inbox);
            case "open": return c.getString(R.string.status_open);
            case "active": return c.getString(R.string.status_active);
            case "review": return c.getString(R.string.status_review);
            case "blocked": return c.getString(R.string.status_blocked);
            case "done": return c.getString(R.string.status_done);
            case "archived": return c.getString(R.string.status_archived);
            default: return Labels.of(c, status);
        }
    }

    private void lineMatrix(Map<String, List<JSONObject>> groups) {
        LinearLayout heads = matrixRow();
        matrixCell(heads, new View(a), true);
        for (String lane : LANES) {
            LinearLayout head = Ui.column(a);
            head.setPadding(dp(2), dp(2), dp(2), dp(3));
            View stripe = new View(a);
            stripe.setBackgroundColor(laneColor(lane));
            head.addView(stripe, Ui.lp(Ui.MATCH, dp(3)));
            head.addView(Ui.label(a, laneName(lane), 11, Ui.text(a), true));
            head.addView(Ui.label(a, Integer.toString(groups.get(lane).size()), 10, Ui.muted(a), false));
            matrixCell(heads, head, false);
        }
        List<Board.LineRow> lines = Board.lineRows(groups);
        if (lines.isEmpty()) content.addView(Ui.small(a, a.getString(R.string.board_no_matches)));
        for (Board.LineRow line : lines) {
            LinearLayout row = matrixRow();
            String name = line.line.isEmpty() ? a.getString(R.string.board_without_line) : line.line.replace("/", " › ");
            LinearLayout label = Ui.column(a);
            label.setPadding(dp(4), dp(5), dp(4), dp(5));
            label.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 8));
            label.addView(Ui.label(a, name, 12, Ui.text(a), true));
            int done = line.cells.get("done").size();
            label.addView(Ui.label(a, a.getString(R.string.board_line_done, done, line.total), 10, Ui.muted(a), false));
            android.widget.ProgressBar progress = new android.widget.ProgressBar(a, null, android.R.attr.progressBarStyleHorizontal);
            progress.setMax(line.total);
            progress.setProgress(done);
            label.addView(progress, Ui.lp(Ui.MATCH, dp(4)));
            matrixCell(row, label, true);
            for (String lane : LANES) {
                LinearLayout cell = Ui.column(a);
                cell.setPadding(dp(2), dp(3), dp(2), dp(3));
                cell.setMinimumHeight(dp(40));
                cell.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 7));
                cell.setContentDescription(name + " · " + laneName(lane));
                List<JSONObject> tasks = line.cells.get(lane);
                String key = "matrix:" + lane + ":" + line.line;
                int limit = limits.getInt(key, 4);
                for (int i = 0; i < Math.min(tasks.size(), limit); i++)
                    cell.addView(matrixTask(tasks.get(i)), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 1, 0, 2));
                if (tasks.size() > limit) {
                    TextView more = Ui.label(a, "+" + (tasks.size() - limit), 12, Ui.accent(a), true);
                    more.setContentDescription(a.getString(R.string.board_more_tasks));
                    more.setMinHeight(dp(40));
                    more.setGravity(Gravity.CENTER);
                    Ui.clickable(more, v -> { limits.putInt(key, limit + 4); render(); });
                    cell.addView(more);
                }
                if (!a.session.isReadOnly()) cell.setOnDragListener((v, event) -> {
                    if (!(event.getLocalState() instanceof JSONObject)) return false;
                    if (event.getAction() == android.view.DragEvent.ACTION_DROP) {
                        JSONObject task = (JSONObject)event.getLocalState();
                        String status = "todo".equals(lane) ? "open" : lane;
                        if (!status.equals(task.optString("status"))) {
                            if ("review".equals(status)) new SessionDialogs(a).prompt(R.string.board_review_note, "",
                                    note -> updateStatus(task, status, note));
                            else updateStatus(task, status, "");
                        }
                    }
                    return true;
                });
                matrixCell(row, cell, false);
            }
        }
    }

    private LinearLayout matrixRow() {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.TOP);
        content.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
        return row;
    }

    private void matrixCell(LinearLayout row, View view, boolean name) {
        int width = Math.min(150, Math.max(90, a.getResources().getConfiguration().screenWidthDp / 6));
        LinearLayout.LayoutParams params = name ? Ui.lp(dp(width), Ui.WRAP) : Ui.lp(0, Ui.WRAP, 1);
        if (!name) params.leftMargin = dp(3);
        row.addView(view, params);
    }

    private View matrixTask(JSONObject task) {
        LinearLayout card = Ui.column(a);
        card.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 6));
        card.setPadding(dp(3), dp(3), dp(3), dp(4));
        String uid = task.optString("uid");
        TextView id = Ui.oneLine(Ui.label(a, uid, 9, Ui.muted(a), false));
        card.addView(id);
        TextView title = Ui.label(a, task.optString("title"), 11, Ui.text(a), true);
        title.setMaxLines(4);
        title.setEllipsize(TextUtils.TruncateAt.END);
        card.addView(title);
        card.setMinimumHeight(dp(44));
        Ui.clickable(card, v -> a.startActivity(TaskActivity.intent(a, uid)));
        card.setOnLongClickListener(v -> { taskActions(task); return true; });
        if (!a.session.isReadOnly()) {
            id.setOnClickListener(v -> a.startActivity(TaskActivity.intent(a, uid)));
            id.setOnLongClickListener(v -> card.startDragAndDrop(android.content.ClipData.newPlainText("uid", uid),
                    new View.DragShadowBuilder(card), task, 0));
        }
        return card;
    }

    private View card(JSONObject task) {
        LinearLayout card = Ui.card(a);
        card.setPadding(dp(11), dp(8), dp(8), dp(9));
        String status = task.optString("status");
        LinearLayout meta = Ui.row(a);
        meta.setGravity(Gravity.CENTER_VERTICAL);
        TextView uid = Ui.chip(a, task.optString("uid"), Ui.muted(a), Ui.codeBg(a));
        uid.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
        meta.addView(uid);
        if (!status.isEmpty()) {
            meta.addView(Ui.chip(a, "● " + statusLabel(a, status),
                    Ui.statusColor(a, status), Ui.statusSoft(a, status)));
        }
        TextView line = Ui.oneLine(Ui.label(a, Board.unitLine(task), 11, Ui.color(a, R.color.board_review), false));
        line.setPadding(dp(2), 0, dp(4), 0);
        meta.addView(line, Ui.lp(0, Ui.WRAP, 1));
        String assignee = ReviewUi.str(task, "assignee_effective");
        if (assignee.isEmpty()) assignee = ReviewUi.str(task, "assignee");
        JSONArray assigned = task.optJSONArray("assignees");
        if (assigned != null && assigned.length() > 0) {
            StringJoiner names = new StringJoiner(", ");
            for (int i = 0; i < assigned.length(); i++) {
                JSONObject person = assigned.optJSONObject(i);
                String name = person == null ? assigned.optString(i, "") : person.optString("name", person.optString("username", ""));
                if (!name.isEmpty()) names.add(name);
            }
            if (names.length() > 0) assignee = names.toString();
        }
        if (!assignee.isEmpty()) {
            TextView who = Ui.label(a, assignee.substring(0, assignee.offsetByCodePoints(0, 1)).toUpperCase(Locale.ROOT), 10.5f,
                    Ui.color(a, R.color.ark_on_accent), true);
            who.setGravity(Gravity.CENTER);
            who.setBackground(Ui.rounded(Ui.ok(a), 0, a, 12));
            who.setContentDescription(assignee);
            meta.addView(who, Ui.margins(a, dp(20), dp(20), 2, 0, 4, 0));
        }
        String priority = ReviewUi.str(task, "importance");
        if (!priority.isEmpty() && !"normal".equalsIgnoreCase(priority) && !"medium".equalsIgnoreCase(priority)) {
            meta.addView(Ui.chip(a, priority.toUpperCase(Locale.ROOT),
                    Ui.importanceColor(a, priority), Ui.importanceSoft(a, priority)));
        }
        android.widget.ImageView more = new android.widget.ImageView(a);
        more.setImageResource(R.drawable.ic_web_more);
        more.setColorFilter(Ui.muted(a));
        more.setScaleType(android.widget.ImageView.ScaleType.CENTER_INSIDE);
        int pad = dp(8);
        more.setPadding(pad, pad, pad, pad);
        more.setContentDescription(a.getString(R.string.board_task_actions, task.optString("uid")));
        more.setTooltipText(a.getString(R.string.board_task_actions, task.optString("uid")));
        Ui.clickable(more, v -> NodeMenu.show(a, v, task, true));
        meta.addView(more, Ui.lp(dp(34), dp(34)));
        card.addView(meta);
        TextView title = Ui.label(a, task.optString("title"), 14.5f, Ui.text(a), true);
        title.setMaxLines(3);
        title.setEllipsize(TextUtils.TruncateAt.END);
        card.addView(title, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        LinearLayout progress = Ui.row(a);
        progress.setBackground(Ui.rounded(Ui.codeBg(a), 0, a, 3));
        progress.setClipToOutline(true);
        progress.setContentDescription(statusLabel(a, status));
        int step = "done".equals(status) ? 3 : "review".equals(status) ? 2
                : "blocked".equals(status) || "active".equals(status) ? 1 : 0;
        if (step > 0) {
            View fill = new View(a);
            fill.setBackgroundColor(Ui.statusColor(a, status));
            progress.addView(fill, Ui.lp(0, Ui.MATCH, step));
        }
        if (step < 3) progress.addView(new View(a), Ui.lp(0, Ui.MATCH, 3 - step));
        card.addView(progress, Ui.margins(a, Ui.MATCH, dp(3), 0, 5, 0, 4));
        String excerpt = ReviewUi.str(task, "excerpt");
        if (!excerpt.isEmpty()) card.addView(Ui.oneLine(Ui.small(a, excerpt)));
        String ago = Fmt.ago(a, ReviewUi.str(task, "updated_at"));
        String due = ReviewUi.str(task, "end_at");
        List<String> footer = new ArrayList<>();
        if (!ago.isEmpty()) footer.add(ago);
        if (!due.isEmpty()) footer.add(due.substring(0, Math.min(10, due.length())));
        if (!footer.isEmpty()) card.addView(Ui.label(a, TextUtils.join("  ·  ", footer), 11, Ui.faint(a), false));
        Ui.clickable(card, v -> a.startActivity(TaskActivity.intent(a, task.optString("uid"))));
        card.setOnLongClickListener(v -> { NodeMenu.show(a, card, task, true); return true; });
        return card;
    }

    private void taskActions(JSONObject task) {
        String uid = task.optString("uid");
        SessionDialogs dialogs = new SessionDialogs(a);
        List<SessionDialogs.Choice> options = new ArrayList<>();
        options.add(new SessionDialogs.Choice(uid + " · " + task.optString("title"), () -> a.startActivity(TaskActivity.intent(a, uid))));
        options.add(dialogs.choice(R.string.web_editor, () -> a.startActivity(EditorActivity.unit(a,uid))));
        options.add(dialogs.choice(R.string.web_map, () -> a.startActivity(GraphActivity.local(a,uid))));
        if (!a.session.isReadOnly()) {
            options.add(dialogs.choice(R.string.change_status, () -> moveTask(dialogs,task)));
            options.add(dialogs.choice(R.string.board_dispatch_session, () -> dialogs.launch(uid)));
        }
        dialogs.choices(R.string.board_actions, options, false);
    }

    private void moveTask(SessionDialogs dialogs, JSONObject task) {
        List<SessionDialogs.Choice> choices = new ArrayList<>();
        for (String status : Board.STATUSES) {
            if (status.equals(task.optString("status"))) continue;
            choices.add(new SessionDialogs.Choice(statusLabel(a,status), () -> {
                if ("review".equals(status)) dialogs.prompt(R.string.board_review_note,"",note -> updateStatus(task,status,note));
                else updateStatus(task,status,"");
            }));
        }
        dialogs.choices(R.string.change_status,choices,false);
    }

    private void updateStatus(JSONObject task,String status,String note) {
        a.call(() -> {
            JSONObject update = new JSONObject().put("status",status);
            if (!note.isEmpty()) update.put("review_note",note);
            return a.api.patch("/api/units/"+ArkClient.enc(task.getString("uid")),update);
        },result -> load(true));
    }
}
