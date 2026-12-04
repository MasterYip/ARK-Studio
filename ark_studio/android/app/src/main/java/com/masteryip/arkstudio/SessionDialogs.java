package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.Editable;
import android.text.TextWatcher;
import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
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
        ListView list = new ListView(a);
        ArrayAdapter<Choice> adapter =
                new ArrayAdapter<>(a, android.R.layout.simple_list_item_1, new ArrayList<>(items));
        list.setAdapter(adapter);
        if (search) {
            EditText field =
                    Ui.input(
                            a,
                            a.getString(R.string.session_search),
                            android.text.InputType.TYPE_CLASS_TEXT);
            field.setSingleLine(true);
            field.setHint(R.string.session_search);
            layout.addView(field);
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
        empty.setGravity(android.view.Gravity.CENTER);
        layout.addView(empty);
        list.setEmptyView(empty);
        layout.addView(list);
        android.app.Dialog dialog;
        if (sheet) {
            WorkspaceSheet drawer = new WorkspaceSheet(a, title);
            drawer.body.addView(layout);
            dialog = drawer;
        } else
            dialog =
                    new ArkDialogs.Platform(a)
                            .setTitle(title)
                            .setView(layout)
                            .setNegativeButton(R.string.cancel, null)
                            .create();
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
                () -> a.api.get("/api/session-contexts"),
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
                                        () -> a.api.get(path + "/transcript"),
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
                                        () -> a.api.get(path + "/context"),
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
                                                                () -> a.api.delete(path),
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
                () -> a.api.get("/api/agent-sessions/presets"),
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
                                                            ok -> afterClose.run()))));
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
                                                        ok -> afterDelete.run());
                                            })
                                    .show();
                        }));
    }

    void sideChat(JSONObject run, String path) {
        a.call(() -> a.api.get("/api/agent-sessions/presets"), result -> {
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
