/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.model.SessionActivityModel;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.function.Consumer;

final class SessionDialogs {
    final BaseActivity a;

    SessionDialogs(BaseActivity owner) {
        a = owner;
    }

    static final class Choice {
        final String label;
        final Runnable open;

        Choice(String label, Runnable open) {
            this.label = label;
            this.open = open;
        }

        @Override
        public String toString() {
            return label;
        }
    }

    static final class SubagentRow {
        final String label;
        final String status;
        final String statusLabel;
        final Runnable open;

        SubagentRow(String label, String status, String statusLabel, Runnable open) {
            this.label = label == null ? "" : label.trim();
            this.status = status == null ? "" : status.trim().toLowerCase(Locale.ROOT);
            this.statusLabel = statusLabel == null ? "" : statusLabel.trim();
            this.open = open;
        }
    }

    /**
     * Compact, unified-color subagent picker sheet (T-0404):
     * running subagents sorted to top, semantic status dots & pills, single-line 13.5sp titles,
     * quick All / Running filter chips, and live search.
     */
    void subagents(List<SubagentRow> rawRows) {
        if (rawRows == null || rawRows.isEmpty()) {
            message(a.getString(R.string.session_agent), a.getString(R.string.session_empty));
            return;
        }
        final List<SubagentRow> sorted = SessionActivityModel.sortByStatus(rawRows, r -> r.status);
        int runningCount = 0;
        int completedCount = 0;
        int stoppedCount = 0;
        for (SubagentRow r : sorted) {
            int rank = SessionActivityModel.statusSortRank(r.status);
            if (rank == 0) runningCount++;
            else if (rank == 3) completedCount++;
            else if (rank >= 4) stoppedCount++;
        }

        LinearLayout layout = Ui.column(a);
        layout.setFocusableInTouchMode(true);
        layout.setPadding(Ui.dp(a, 12), Ui.dp(a, 6), Ui.dp(a, 12), Ui.dp(a, 8));

        // Compact summary + All / Running quick filter strip
        LinearLayout filterRow = Ui.row(a);
        filterRow.setGravity(Gravity.CENTER_VERTICAL);
        final boolean[] runningOnly = {false};
        TextView allChip = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.subagent_filter_all, sorted.size()), 11.5f, Ui.text(a)));
        allChip.setPadding(Ui.dp(a, 9), Ui.dp(a, 4), Ui.dp(a, 9), Ui.dp(a, 4));
        filterRow.addView(allChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

        TextView runChip = null;
        if (runningCount > 0) {
            runChip = Ui.oneLine(Ui.mediumLabel(a,
                    "● " + a.getString(R.string.subagent_filter_running, runningCount),
                    11.5f, Ui.semRunning(a)));
            runChip.setPadding(Ui.dp(a, 9), Ui.dp(a, 4), Ui.dp(a, 9), Ui.dp(a, 4));
            filterRow.addView(runChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        if (completedCount > 0) {
            TextView doneStat = Ui.oneLine(Ui.mediumLabel(a,
                    Labels.of(a, "completed") + " " + completedCount, 11f, Ui.semOk(a)));
            doneStat.setBackground(Ui.rounded(Ui.semOkBg(a), 0, a, 999));
            doneStat.setPadding(Ui.dp(a, 7), Ui.dp(a, 3), Ui.dp(a, 7), Ui.dp(a, 3));
            filterRow.addView(doneStat, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        if (stoppedCount > 0) {
            TextView stopStat = Ui.oneLine(Ui.mediumLabel(a,
                    Labels.of(a, "stopped") + " " + stoppedCount, 11f, Ui.semSeen(a)));
            stopStat.setBackground(Ui.rounded(Ui.semSeenBg(a), 0, a, 999));
            stopStat.setPadding(Ui.dp(a, 7), Ui.dp(a, 3), Ui.dp(a, 7), Ui.dp(a, 3));
            filterRow.addView(stopStat, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 0, 0));
        }
        layout.addView(filterRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Compact search input
        EditText field = Ui.input(a, a.getString(R.string.session_search),
                android.text.InputType.TYPE_CLASS_TEXT);
        field.setSingleLine(true);
        field.setTextSize(13f);
        field.setPadding(Ui.dp(a, 10), Ui.dp(a, 7), Ui.dp(a, 10), Ui.dp(a, 7));
        field.setHint(R.string.session_search);
        layout.addView(field, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        // Display item: either a lightweight section header or a clickable SubagentRow
        final class DisplayItem {
            final String headerTitle;
            final int headerDotColor;
            final SubagentRow row;

            DisplayItem(String headerTitle, int headerDotColor) {
                this.headerTitle = headerTitle;
                this.headerDotColor = headerDotColor;
                this.row = null;
            }

            DisplayItem(SubagentRow row) {
                this.headerTitle = null;
                this.headerDotColor = 0;
                this.row = row;
            }
        }

        final List<DisplayItem> shown = new ArrayList<>();
        ListView list = new ListView(a);
        Ui.styleCompactListView(a, list);
        ArrayAdapter<DisplayItem> adapter = new ArrayAdapter<DisplayItem>(a, 0, shown) {
            @Override
            public boolean isEnabled(int position) {
                DisplayItem item = getItem(position);
                return item != null && item.row != null;
            }

            @Override
            public View getView(int position, View convertView, ViewGroup parent) {
                DisplayItem item = getItem(position);
                if (item == null) return new View(a);
                if (item.row == null) {
                    LinearLayout hdr = Ui.row(a);
                    hdr.setGravity(Gravity.CENTER_VERTICAL);
                    hdr.setPadding(Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 4));
                    if (item.headerDotColor != 0) {
                        View d = new View(a);
                        d.setBackground(Ui.rounded(item.headerDotColor, 0, a, 999));
                        hdr.addView(d, Ui.margins(a, Ui.dp(a, 6), Ui.dp(a, 6), 0, 0, 6, 0));
                    }
                    TextView tv = Ui.mediumLabel(a, item.headerTitle, 11.5f,
                            item.headerDotColor != 0 ? item.headerDotColor : Ui.muted(a));
                    hdr.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));
                    return hdr;
                }
                SubagentRow r = item.row;
                int rank = SessionActivityModel.statusSortRank(r.status);
                boolean isRunning = rank == 0;
                boolean isStopped = rank >= 4;
                int fg = Ui.statusColor(a, r.status);
                int bg = Ui.statusSoft(a, r.status);
                return Ui.compactPickerRow(
                        a,
                        r.label,
                        null,
                        r.statusLabel,
                        fg,
                        fg,
                        bg,
                        isRunning,
                        isStopped,
                        true);
            }
        };
        list.setAdapter(adapter);

        TextView empty = Ui.small(a, a.getString(R.string.session_empty));
        empty.setGravity(Gravity.CENTER);
        empty.setPadding(0, Ui.dp(a, 24), 0, Ui.dp(a, 24));
        layout.addView(empty);
        list.setEmptyView(empty);
        int maxListHeight = Math.round(a.getResources().getDisplayMetrics().heightPixels * 0.54f);
        layout.addView(list, Ui.lp(Ui.MATCH, maxListHeight));

        final TextView finalRunChip = runChip;
        Runnable updateFilterChips = () -> {
            boolean ro = runningOnly[0];
            allChip.setBackground(Ui.rounded(
                    !ro ? Ui.accentSoft(a) : Ui.color(a, R.color.ark_secondary_bg),
                    !ro ? Ui.accent(a) : 0, a, 999));
            allChip.setTextColor(!ro ? Ui.accent(a) : Ui.muted(a));
            if (finalRunChip != null) {
                finalRunChip.setBackground(Ui.rounded(
                        ro ? Ui.semRunningBg(a) : Ui.color(a, R.color.ark_secondary_bg),
                        ro ? Ui.semRunning(a) : 0, a, 999));
                finalRunChip.setTextColor(ro ? Ui.semRunning(a) : Ui.muted(a));
            }
        };
        Runnable rebuild = () -> {
            String needle = field.getText().toString().trim().toLowerCase(Locale.ROOT);
            List<SubagentRow> activeList = new ArrayList<>();
            List<SubagentRow> historyList = new ArrayList<>();
            for (SubagentRow r : sorted) {
                boolean isRun = SessionActivityModel.isRunningStatus(r.status);
                if (runningOnly[0] && !isRun) continue;
                if (!needle.isEmpty()
                        && !r.label.toLowerCase(Locale.ROOT).contains(needle)
                        && !r.statusLabel.toLowerCase(Locale.ROOT).contains(needle)
                        && !r.status.contains(needle)) {
                    continue;
                }
                if (isRun) activeList.add(r);
                else historyList.add(r);
            }
            shown.clear();
            boolean showHeaders = !activeList.isEmpty() && !historyList.isEmpty();
            if (showHeaders) {
                shown.add(new DisplayItem(
                        a.getString(R.string.subagent_section_running) + " (" + activeList.size() + ")",
                        Ui.semRunning(a)));
            }
            for (SubagentRow r : activeList) shown.add(new DisplayItem(r));
            if (showHeaders) {
                shown.add(new DisplayItem(
                        a.getString(R.string.subagent_section_history) + " (" + historyList.size() + ")",
                        0));
            }
            for (SubagentRow r : historyList) shown.add(new DisplayItem(r));
            adapter.notifyDataSetChanged();
        };

        Ui.clickable(allChip, v -> {
            if (runningOnly[0]) {
                runningOnly[0] = false;
                updateFilterChips.run();
                rebuild.run();
            }
        });
        if (finalRunChip != null) {
            Ui.clickable(finalRunChip, v -> {
                runningOnly[0] = !runningOnly[0];
                updateFilterChips.run();
                rebuild.run();
            });
        }
        field.addTextChangedListener(new TextWatcher() {
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            public void afterTextChanged(Editable s) {}
            public void onTextChanged(CharSequence s, int start, int before, int count) {
                rebuild.run();
            }
        });
        updateFilterChips.run();
        rebuild.run();

        WorkspaceSheet drawer = new WorkspaceSheet(a, R.string.session_agent);
        drawer.body.addView(layout);
        list.setOnItemClickListener((parent, view, position, itemId) -> {
            DisplayItem chosen = adapter.getItem(position);
            if (chosen == null || chosen.row == null) return;
            drawer.dismiss();
            if (chosen.row.open != null) chosen.row.open.run();
        });
        drawer.show();
    }

    void choices(int title, List<Choice> items, boolean search) {
        boolean sheet = title == R.string.session_approvals;
        if (items.isEmpty() && !sheet) {
            message(a.getString(title), a.getString(R.string.session_empty));
            return;
        }
        if (!search && !sheet) {
            ActionSheet.Builder b = ActionSheet.with(a).title(title);
            for (int i = 0; i < items.size(); i++) {
                Choice choice = items.get(i);
                String raw = choice.label == null ? "" : choice.label;
                boolean checked = raw.startsWith("✓  ") || raw.startsWith("✓ ");
                if (checked) raw = raw.substring(1).trim();
                String[] parts = raw.split("\n", 2);
                ActionSheet.Item item =
                        ActionSheet.Item.of("c_" + i, parts[0], 0, 0, choice.open);
                if (parts.length > 1) item = item.withSubtitle(parts[1]);
                if (checked) item = item.withBadge("✓");
                b.add(item);
            }
            b.show();
            return;
        }
        LinearLayout layout = Ui.column(a);
        layout.setFocusableInTouchMode(true);
        layout.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));
        ListView list = new ListView(a);
        Ui.styleCompactListView(a, list);
        ArrayAdapter<Choice> adapter =
                new ArrayAdapter<Choice>(a, 0, new ArrayList<>(items)) {
                    @Override
                    public View getView(int position, View convertView, ViewGroup parent) {
                        Choice choice = getItem(position);
                        String raw = choice == null || choice.label == null ? "" : choice.label;
                        boolean checked = raw.startsWith("✓  ") || raw.startsWith("✓ ");
                        if (checked) raw = raw.substring(1).trim();
                        String[] parts = raw.split("\n", 2);
                        String primary = parts[0].trim();
                        String subtitle = parts.length > 1 ? parts[1].trim() : null;
                        return Ui.compactPickerRow(
                                a,
                                primary,
                                subtitle,
                                checked ? "✓" : null,
                                checked ? Ui.accent(a) : 0,
                                Ui.accent(a),
                                Ui.accentSoft(a),
                                checked,
                                false,
                                !checked);
                    }
                };
        list.setAdapter(adapter);
        if (search) {
            EditText field =
                    Ui.input(
                            a,
                            a.getString(R.string.session_search),
                            android.text.InputType.TYPE_CLASS_TEXT);
            field.setSingleLine(true);
            field.setTextSize(13f);
            field.setPadding(Ui.dp(a, 10), Ui.dp(a, 7), Ui.dp(a, 10), Ui.dp(a, 7));
            field.setHint(R.string.session_search);
            layout.addView(field, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
            field.addTextChangedListener(
                    new TextWatcher() {
                        public void beforeTextChanged(
                                CharSequence s, int start, int count, int after) {}

                        public void afterTextChanged(Editable s) {}

                        public void onTextChanged(
                                CharSequence s, int start, int before, int count) {
                            String needle = s.toString().toLowerCase(Locale.ROOT);
                            adapter.clear();
                            for (Choice row : items)
                                if (row.label.toLowerCase(Locale.ROOT).contains(needle))
                                    adapter.add(row);
                        }
                    });
        }
        TextView empty = Ui.small(a, a.getString(R.string.session_empty));
        empty.setGravity(Gravity.CENTER);
        empty.setPadding(0, Ui.dp(a, 20), 0, Ui.dp(a, 20));
        layout.addView(empty);
        list.setEmptyView(empty);
        int maxListHeight = Math.round(a.getResources().getDisplayMetrics().heightPixels * 0.52f);
        layout.addView(list, Ui.lp(Ui.MATCH, maxListHeight));
        android.app.Dialog dialog;
        if (sheet) {
            WorkspaceSheet drawer = new WorkspaceSheet(a, title);
            drawer.body.addView(layout);
            dialog = drawer;
        } else {
            WorkspaceSheet drawer = new WorkspaceSheet(a, title);
            drawer.body.addView(layout);
            dialog = drawer;
        }
        list.setOnItemClickListener(
                (parent, view, position, itemId) -> {
                    Choice chosen = adapter.getItem(position);
                    dialog.dismiss();
                    if (chosen != null) chosen.open.run();
                });
        dialog.show();
    }

    void prompt(int title, String initial, Consumer<String> submit) {
        EditText text = Ui.multiline(a, a.getString(title));
        text.setText(initial);
        text.setSelection(initial.length());
        AlertDialog dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(title)
                        .setView(text)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(android.R.string.ok, null)
                        .create();
        dialog.show();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE)
                .setOnClickListener(
                        v -> {
                            String value = text.getText().toString().trim();
                            if (value.isEmpty()) {
                                text.setError(a.getString(title));
                                return;
                            }
                            dialog.dismiss();
                            submit.accept(value);
                        });
    }

    void message(String title, String value) {
        TextView text = Ui.body(a, value);
        text.setTextIsSelectable(true);
        int pad = Ui.dp(a, 16);
        text.setPadding(pad, pad, pad, pad);
        ScrollView area = new ScrollView(a);
        area.addView(text);
        new ArkDialogs.Platform(a)
                .setTitle(title)
                .setView(area)
                .setPositiveButton(android.R.string.ok, null)
                .show();
    }

    void confirm(int title, String detail, Runnable yes) {
        new ArkDialogs.Platform(a)
                .setTitle(title)
                .setMessage(detail)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(android.R.string.ok, (d, w) -> yes.run())
                .show();
    }

    Choice choice(int label, Runnable open) {
        return new Choice(a.getString(label), open);
    }

    static String title(JSONObject item) {
        String name = item.optString("title");
        return name.isEmpty() || "null".equals(name) ? item.optString("id") : name;
    }

    void open(JSONObject item) {
        if (item != null && !item.optString("id").isEmpty())
            a.startActivity(RunActivity.intent(a, item.optString("id"), title(item)));
    }

    void sessions(String parent) {
        new SessionRail(this, parent).show();
    }

    void history() {
        a.call(
                com.masteryip.arkstudio.ui.Async.get(a.api, "/api/session-contexts"),
                result -> {
                    List<Choice> rows = new ArrayList<>();
                    for (JSONObject s : SessionThread.objects(result.optJSONArray("sessions"))) {
                        String label =
                                title(s)
                                        + " · "
                                        + s.optString("source")
                                        + " · "
                                        + s.optString("agent");
                        rows.add(new Choice(label, () -> historyActions(s)));
                    }
                    choices(R.string.session_history, rows, true);
                });
    }

    void historyActions(JSONObject s) {
        String path =
                "/api/session-contexts/"
                        + com.masteryip.arkstudio.api.ArkClient.enc(s.optString("id"));
        List<Choice> items = new ArrayList<>();
        items.add(
                choice(
                        R.string.session_transcript,
                        () ->
                                a.call(
                                        com.masteryip.arkstudio.ui.Async.get(a.api, path + "/transcript"),
                                        data -> {
                                            StringBuilder thread = new StringBuilder();
                                            for (JSONObject item :
                                                    SessionThread.objects(
                                                            data.optJSONArray("items"))) {
                                                String text =
                                                        "tool".equals(item.optString("type"))
                                                                ? Transcript.toolTitle(item)
                                                                        + "\n"
                                                                        + Transcript.outputText(
                                                                                item)
                                                                : item.optString("text");
                                                thread.append(
                                                                item.optString(
                                                                        "role",
                                                                        item.optString("type")))
                                                        .append(" · ")
                                                        .append(item.optString("at"))
                                                        .append("\n")
                                                        .append(text)
                                                        .append("\n\n");
                                            }
                                            message(
                                                    title(s),
                                                    thread.length() == 0
                                                            ? a.getString(R.string.session_empty)
                                                            : thread.toString());
                                        })));
        items.add(
                choice(
                        R.string.session_summary,
                        () ->
                                a.call(
                                        com.masteryip.arkstudio.ui.Async.get(a.api, path + "/context"),
                                        data -> message(title(s), data.optString("summary")))));
        if (!a.session.isReadOnly() && !s.optBoolean("active")) {
            JSONObject resume = s.optJSONObject("resume");
            if ("internal".equals(s.optString("source"))
                    && s.optBoolean("can_manage", true)
                    && resume != null
                    && resume.optBoolean("native"))
                items.add(
                        choice(
                                R.string.continue_run,
                                () -> continueContext(path, "resume", s.optString("agent"))));
            items.add(
                    choice(
                            R.string.session_seed,
                            () -> provider(provider -> continueContext(path, "seed", provider))));
        }
        if (!a.session.isReadOnly() && s.optBoolean("can_manage")) {
            boolean shared = s.optBoolean("shared");
            int label = shared ? R.string.session_private : R.string.session_share;
            items.add(
                    choice(
                            label,
                            () ->
                                    confirm(
                                            label,
                                            title(s),
                                            () ->
                                                    a.call(
                                                            () ->
                                                                    a.api.patch(
                                                                            path,
                                                                            new JSONObject()
                                                                                    .put(
                                                                                            "shared",
                                                                                            !shared)),
                                                            ok -> history()))));
            if (!s.optBoolean("active"))
                items.add(
                        choice(
                                R.string.session_delete_history,
                                () ->
                                        confirm(
                                                R.string.session_delete_history,
                                                title(s),
                                                () ->
                                                        a.call(
                                                                com.masteryip.arkstudio.ui.Async.delete(a.api, path),
                                                                ok -> history()))));
        }
        choices(R.string.session_history, items, false);
    }

    private void continueContext(String path, String mode, String platform) {
        prompt(
                R.string.composer_hint,
                "",
                text ->
                        a.call(
                                () ->
                                        a.api.post(
                                                path + "/continue",
                                                new JSONObject()
                                                        .put("mode", mode)
                                                        .put("text", text)
                                                        .put("platform", platform)),
                                result -> open(result.optJSONObject("session"))));
    }

    private void provider(Consumer<String> next) {
        a.call(
                com.masteryip.arkstudio.ui.Async.get(a.api, "/api/agent-sessions/presets"),
                data -> {
                    List<Choice> choices = new ArrayList<>();
                    for (JSONObject preset : SessionThread.objects(data.optJSONArray("presets"))) {
                        if (!preset.optBoolean("available")) continue;
                        String id = preset.optString("id");
                        choices.add(
                                new Choice(preset.optString("label", id), () -> next.accept(id)));
                    }
                    choices(R.string.session_provider, choices, false);
                });
    }

    void listMenu(android.view.View anchor, JSONObject run, JSONObject context, Runnable reload) {
        SessionMenu.show(a, run, context, true, reload, reload);
    }

    void managementMenu(ActionSheet.Builder sheet, JSONObject run, Runnable afterClose, Runnable afterDelete) {
        if (a.session.isReadOnly()) return;
        String path = "/api/agent-sessions/" + com.masteryip.arkstudio.api.ArkClient.enc(run.optString("id"));
        if (!run.optBoolean("closed")) {
            sheet.add(
                    ActionSheet.Item.of(
                            "close",
                            a.getString(R.string.run_close),
                            0,
                            3,
                            () ->
                                    confirm(
                                            R.string.run_close,
                                            title(run),
                                            () ->
                                                    a.call(
                                                            () ->
                                                                    a.api.patch(
                                                                            path,
                                                                            new JSONObject()
                                                                                    .put(
                                                                                            "closed",
                                                                                            true)),
                                                            com.masteryip.arkstudio.ui.Async.then(afterClose)))));
        }
        sheet.add(
                ActionSheet.Item.danger(
                        "delete",
                        a.getString(R.string.run_delete),
                        0,
                        3,
                        () -> {
                            LinearLayout form = Ui.column(a);
                            form.addView(Ui.body(a, a.getString(R.string.run_delete_note)));
                            android.widget.CheckBox files = new android.widget.CheckBox(a);
                            files.setText(R.string.run_delete_files);
                            form.addView(files);
                            new ArkDialogs.Platform(a)
                                    .setTitle(title(run))
                                    .setView(form)
                                    .setNegativeButton(R.string.cancel, null)
                                    .setPositiveButton(
                                            R.string.delete,
                                            (dialog, which) -> {
                                                boolean withFiles = files.isChecked();
                                                a.call(
                                                        () ->
                                                                withFiles
                                                                        ? a.api.delete(
                                                                                path + "?end=1")
                                                                        : a.api.post(
                                                                                path + "/archive",
                                                                                new JSONObject()
                                                                                        .put(
                                                                                                "end",
                                                                                                true)),
                                                        com.masteryip.arkstudio.ui.Async.then(afterDelete));
                                            })
                                    .show();
                        }));
    }

    void sideChat(JSONObject run, String path) {
        a.call(com.masteryip.arkstudio.ui.Async.get(a.api, "/api/agent-sessions/presets"), result -> {
            JSONObject preset = null;
            for (JSONObject entry : SessionThread.objects(result.optJSONArray("presets"))) {
                if (entry.optString("id").equals(run.optString("platform"))) preset = entry;
            }
            List<String> values = SessionThread.forkModes(run, preset);
            if (values.isEmpty()) return;
            LinearLayout form = Ui.column(a);
            form.addView(Ui.body(a, title(run)));
            EditText prompt = Ui.multiline(a, a.getString(R.string.run_fork_prompt));
            form.addView(prompt);
            String provider = run.optString("platform_label", run.optString("platform"));
            if (!run.isNull("model") && !run.optString("model").isEmpty()) provider += " · " + run.optString("model");
            form.addView(Ui.small(a, provider));
            form.addView(Ui.heading(a, a.getString(R.string.sw_access)));
            List<String> labels = new ArrayList<>();
            for (String mode : values) labels.add(com.masteryip.arkstudio.ui.Labels.of(a, mode));
            android.widget.Spinner access = new android.widget.Spinner(a);
            access.setAdapter(new ArrayAdapter<>(a, android.R.layout.simple_spinner_dropdown_item, labels));
            access.setSelection(Math.max(0, values.indexOf(run.optString("access_mode"))));
            form.addView(access);
            form.addView(Ui.small(a,a.getString(R.string.sp_mode_hint)));
            form.addView(Ui.small(a,a.getString(R.string.sp_side_notice)));
            AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.sw_side_chat).setView(form)
                    .setPositiveButton(R.string.run_start_side, null).setNegativeButton(R.string.cancel, null).show();
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
                String text = prompt.getText().toString().trim();
                if (text.isEmpty()) { prompt.setError(a.getString(R.string.run_fork_prompt)); return; }
                String mode = values.get(access.getSelectedItemPosition());
                v.setEnabled(false);
                com.masteryip.arkstudio.ui.Async.run(a, () -> a.api.post(path + "/fork", new JSONObject()
                        .put("prompt", text).put("access_mode", mode)), ok -> {
                    dialog.dismiss();
                    JSONObject child = ok.optJSONObject("session");
                    if (child != null) open(child);
                }, e -> { v.setEnabled(true); a.toastError(e); });
            });
        });
    }

    void launch() {
        launch("");
    }

    void launch(String taskUid) { launch(taskUid,""); }

    void launch(String taskUid,String parentId) {
        new SessionLaunch(this,taskUid,parentId).open();
    }
}
