/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.function.Consumer;

/** The phone session list combines active runs, grouping and saved session contexts. */
final class SessionRail {
    private final SessionDialogs dialogs;
    private final BaseActivity a;
    private final WorkspaceSheet sheet;
    private final LinearLayout live, history, filters, sources;
    private final String parent;
    private final Set<String> collapsed = new HashSet<>();
    private List<JSONObject> runs = Collections.emptyList(), contexts = Collections.emptyList();
    private List<JSONObject> conversations = Collections.emptyList();
    private String query = "", historyQuery = "", historyError = "";
    private int filter, group, source;
    private boolean contextsReady;

    SessionRail(SessionDialogs dialogs, String parent) {
        this.dialogs = dialogs;
        a = dialogs.a;
        this.parent = parent;
        sheet = new WorkspaceSheet(a, R.string.session_switch);
        LinearLayout body = Ui.column(a);
        body.setFocusableInTouchMode(true);
        ScrollView viewport = new ScrollView(a);
        viewport.addView(body);
        viewport.setMinimumHeight(Ui.dp(a, 650));
        sheet.body.addView(viewport, Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout tools = Ui.row(a);
        TextView title = Ui.label(a, a.getString(R.string.nav_runs), 15, Ui.text(a), true);
        tools.addView(title, Ui.lp(0, Ui.WRAP, 1));
        if (!a.session.isReadOnly())
            tools.addView(
                    action(
                            "+",
                            a.getString(R.string.session_new),
                            () -> {
                                sheet.dismiss();
                                dialogs.launch();
                            }));
        tools.addView(action("↻", a.getString(R.string.graph_refresh), this::load));
        body.addView(tools);
        search(
                body,
                R.string.rail_search,
                s -> {
                    query = s;
                    renderRuns();
                });
        filters = strip(body);
        String[] groups = a.getResources().getStringArray(R.array.rail_groups);
        Button grouping = Ui.button(a, groups[group] + " ▾", false, false);
        grouping.setContentDescription(a.getString(R.string.rail_group));
        grouping.setOnClickListener(
                v ->
                        ActionSheet.choose(
                                a,
                                R.string.rail_group,
                                groups,
                                group,
                                position -> {
                                    group = position;
                                    grouping.setText(groups[position] + " ▾");
                                    renderRuns();
                                }));
        body.addView(grouping, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        live = Ui.column(a);
        body.addView(live);
        body.addView(Ui.divider(a));
        body.addView(Ui.heading(a, a.getString(R.string.rail_context)));
        search(
                body,
                R.string.session_search,
                s -> {
                    historyQuery = s;
                    renderHistory();
                });
        sources = strip(body);
        history = Ui.column(a);
        body.addView(history);
    }

    void show() {
        sheet.show();
        load();
    }

    private void load() {
        Async.run(
                a,
                Async.get(a.api, "/api/agent-sessions"),
                result -> {
                    if (!sheet.isShowing()) return;
                    runs = Transcript.sortSessions(result.optJSONArray("sessions"));
                    renderRuns();
                },
                error -> {
                    if (sheet.isShowing()) a.toastError(error);
                });
        Async.run(a, Async.get(a.api, "/api/agent-conversations"), result -> {
            if (!sheet.isShowing()) return;
            conversations = SessionThread.objects(result.optJSONArray("conversations"));
            renderRuns();
        }, error -> { if (sheet.isShowing()) a.toastError(error); });
        Async.run(
                a,
                Async.get(a.api, "/api/session-contexts"),
                result -> {
                    if (!sheet.isShowing()) return;
                    contexts = SessionThread.objects(result.optJSONArray("sessions"));
                    contextsReady = true;
                    historyError = "";
                    renderHistory();
                },
                error -> {
                    if (sheet.isShowing()) {
                        historyError = error.getMessage();
                        renderHistory();
                    }
                });
    }

    private TextView action(String label, String description, Runnable run) {
        TextView item = Ui.label(a, label, 14, Ui.text(a), true);
        item.setContentDescription(description);
        item.setGravity(Gravity.CENTER);
        item.setMinimumWidth(Ui.dp(a, 44));
        item.setMinimumHeight(Ui.dp(a, 44));
        item.setPadding(Ui.dp(a, 8), 0, Ui.dp(a, 8), 0);
        Ui.clickable(item, Async.click(run));
        return item;
    }

    private void search(LinearLayout parent, int hint, Consumer<String> change) {
        EditText field = Ui.input(a, a.getString(hint), android.text.InputType.TYPE_CLASS_TEXT);
        field.setSingleLine();
        parent.addView(field);
        field.addTextChangedListener(
                new TextWatcher() {
                    public void beforeTextChanged(
                            CharSequence s, int start, int count, int after) {}

                    public void onTextChanged(CharSequence s, int start, int before, int count) {
                        change.accept(s.toString().trim().toLowerCase(Locale.ROOT));
                    }

                    public void afterTextChanged(Editable s) {}
                });
    }

    private LinearLayout strip(LinearLayout parent) {
        LinearLayout row = Ui.row(a);
        HorizontalScrollView scroller = new HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        scroller.addView(row);
        parent.addView(scroller);
        return row;
    }

    private void chips(LinearLayout row, int labels, int current, Consumer<Integer> choose) {
        row.removeAllViews();
        String[] titles = a.getResources().getStringArray(labels);
        for (int i = 0; i < titles.length; i++) {
            final int index = i;
            TextView chip = action(titles[i], titles[i], () -> choose.accept(index));
            chip.setSelected(i == current);
            chip.setBackground(
                    Ui.rounded(
                            i == current ? Ui.accentSoft(a) : Ui.cardColor(a), Ui.border(a), a, 8));
            row.addView(chip);
        }
    }

    private void renderRuns() {
        if (live == null) return;
        chips(
                filters,
                R.array.rail_filters,
                filter,
                value -> {
                    filter = value;
                    renderRuns();
                });
        live.removeAllViews();
        Map<String, List<JSONObject>> groups =
                group == 0 ? new LinkedHashMap<>() : new TreeMap<>(String.CASE_INSENSITIVE_ORDER);
        for (JSONObject run : runs) {
            if (parent != null && !parent.equals(value(run, "parent_id"))) continue;
            boolean active = Transcript.isActive(run);
            if (filter == 1 && !active
                    || filter == 2 && active
                    || filter == 3 && value(run, "parent_id").isEmpty()) continue;
            String title = SessionDialogs.title(run);
            String shown = Transcript.shownStatus(run);
            String status = RunActivity.statusLabel(a, shown);
            String worktree = fields(run.optJSONObject("worktree"), "branch", "path");
            String searchable =
                    (title
                                    + " "
                                    + status
                                    + " "
                                    + worktree
                                    + " "
                                    + fields(
                                            run,
                                            "id",
                                            "task_ref",
                                            "agent",
                                            "model",
                                            "platform_label",
                                            "platform",
                                            "parent_id",
                                            "error"))
                            .toLowerCase(Locale.ROOT);
            if (!searchable.contains(query)) continue;
            String key;
            switch (group) {
                case 1:
                    key =
                            first(
                                    run.optJSONObject("worktree"),
                                    R.string.rail_no_worktree,
                                    "branch",
                                    "path");
                    break;
                case 2:
                    key = first(run, R.string.rail_unassigned, "agent", "platform_label");
                    break;
                case 3:
                    key = first(run, R.string.rail_no_task, "task_ref");
                    break;
                default:
                    key =
                            a.getString(
                                    active
                                            ? R.string.status_active
                                            : "errored".equals(shown)
                                                    ? R.string.run_errored
                                                    : R.string.label_completed);
            }
            groups.computeIfAbsent(key, k -> new ArrayList<>()).add(run);
        }
        for (Map.Entry<String, List<JSONObject>> entry : groups.entrySet()) {
            String key = group + "/" + entry.getKey();
            boolean folded = collapsed.contains(key);
            String label = entry.getKey() + " (" + entry.getValue().size() + ")";
            TextView heading =
                    action(
                            (folded ? "▸  " : "▾  ") + label,
                            label,
                            () -> {
                                if (!collapsed.add(key)) collapsed.remove(key);
                                renderRuns();
                            });
            heading.setGravity(Gravity.CENTER_VERTICAL);
            live.addView(heading);
            if (!folded)
                for (JSONObject run : entry.getValue())
                    item(
                            live,
                            run,
                            RunActivity.statusLabel(a, Transcript.shownStatus(run))
                                    + " · "
                                    + fields(run, "platform_label", "task_ref"),
                            () -> dialogs.open(run));
        }
        boolean external = false;
        for (JSONObject conversation : conversations) {
            if (!AgentConversationActivity.matches(conversation, AgentConversationActivity.label(a,conversation), query, filter)) continue;
            if (!external) live.addView(Ui.heading(a,a.getString(R.string.ext_agents)));
            external = true;
            View row = AgentConversationActivity.addRow(a,live,conversation);
            row.setOnClickListener(v -> { sheet.dismiss(); AgentConversationActivity.open(a,conversation); });
        }
        if (groups.isEmpty() && !external) live.addView(Ui.small(a, a.getString(R.string.session_empty)));
    }

    private void renderHistory() {
        if (history == null) return;
        chips(
                sources,
                R.array.rail_sources,
                source,
                index -> {
                    source = index;
                    renderHistory();
                });
        history.removeAllViews();
        if (!historyError.isEmpty()) {
            history.addView(Ui.small(a, historyError));
            return;
        }
        for (JSONObject record : contexts) {
            String src = value(record, "source");
            if (source == 1 && !"internal".equals(src) || source == 2 && !"external".equals(src))
                continue;
            if (!(SessionDialogs.title(record)
                            + " "
                            + fields(record, "id", "agent", "source", "task_ref"))
                    .toLowerCase(Locale.ROOT)
                    .contains(historyQuery)) continue;
            item(
                    history,
                    record,
                    fields(record, "agent", "task_ref"),
                    () -> dialogs.historyActions(record));
        }
        if (history.getChildCount() == 0)
            history.addView(
                    Ui.small(
                            a,
                            a.getString(
                                    contextsReady ? R.string.session_empty : R.string.loading)));
    }

    private void item(LinearLayout list, JSONObject record, String detail, Runnable open) {
        LinearLayout row = Ui.card(a);
        row.setMinimumHeight(Ui.dp(a, 44));
        LinearLayout titleLine = Ui.row(a);
        if (list == live) {
            String unseenOutcome = BadgeStore.get().sessionUnseen(record.optString("id"));
            if (!unseenOutcome.isEmpty()) {
                boolean errDot = "error".equals(unseenOutcome);
                boolean waitRing = "waiting".equals(unseenOutcome);
                titleLine.addView(Ui.unreadDot(a, Ui.unreadBadge(a), waitRing));
            }
        }
        titleLine.addView(Ui.oneLine(Ui.label(a, SessionDialogs.title(record), 14, Ui.text(a), true)),
                Ui.lp(0, Ui.WRAP, 1));
        row.addView(titleLine);
        if (!detail.isEmpty()) row.addView(Ui.small(a, detail));
        Ui.clickable(
                row,
                v -> {
                    sheet.dismiss();
                    open.run();
                });
        if (list == live) {
            ActionSheet.bindLongPress(row, () -> {
                JSONObject saved = null;
                for (JSONObject c : contexts) {
                    if (record.optString("id").equals(c.optString("id"))) { saved = c; break; }
                }
                SessionMenu.show(a, record, saved, true, () -> {
                    sheet.dismiss();
                    open.run();
                }, this::load, this::load);
            });
        } else {
            ActionSheet.bindLongPress(row, () -> SessionMenu.showForHistory(
                    a, record, () -> {
                        sheet.dismiss();
                        open.run();
                    }, this::load));
        }
        list.addView(row);
    }

    private static String value(JSONObject record, String key) {
        return record == null || record.isNull(key) ? "" : record.optString(key).trim();
    }

    private static String fields(JSONObject record, String... keys) {
        List<String> parts = new ArrayList<>();
        for (String key : keys) {
            String item = value(record, key);
            if (!item.isEmpty()) parts.add(item);
        }
        return android.text.TextUtils.join(" ", parts);
    }

    private String first(JSONObject record, int fallback, String... keys) {
        for (String key : keys) {
            String name = value(record, key);
            if (!name.isEmpty()) return name;
        }
        return a.getString(fallback);
    }
}
