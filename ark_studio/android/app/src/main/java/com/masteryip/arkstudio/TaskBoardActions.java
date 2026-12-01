package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.InputType;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

/** Board actions share the same scoped endpoints as Web. */
final class TaskBoardActions {
    private TaskBoardActions() {}

    static void graphChecks(ShellActivity a) {
        ArkClient api = a.api;
        a.call(() -> api.get("/api/assistant/insights"), response -> {
            if (api != a.api) return;
            JSONArray checks = response.optJSONArray("insights");
            AlertDialog.Builder box = new AlertDialog.Builder(a).setTitle(R.string.board_graph_checks)
                    .setNegativeButton(android.R.string.ok, null);
            if (checks == null || checks.length() == 0) {
                box.setMessage(R.string.board_no_insights).show();
                return;
            }
            ScrollView scroll = new ScrollView(a);
            LinearLayout list = Ui.column(a);
            int pad = Ui.dp(a, 14);
            list.setPadding(pad, pad, pad, pad);
            scroll.addView(list);
            for (int i = 0; i < checks.length(); i++) {
                JSONObject check = checks.optJSONObject(i);
                if (check == null) continue;
                LinearLayout card = Ui.card(a);
                card.addView(Ui.label(a, check.optString("title"), 14, Ui.text(a), true));
                String detail = ReviewUi.str(check, "detail");
                if (!detail.isEmpty()) card.addView(Ui.small(a, detail));
                JSONArray ids = check.optJSONArray("unit_ids");
                String id = ids == null ? "" : ids.optString(0, "");
                if (!id.isEmpty()) {
                    Button open = Ui.button(a, a.getString(R.string.open), false, false);
                    open.setOnClickListener(v -> a.startActivity(NodeActivity.intent(a, id)));
                    card.addView(open);
                }
                list.addView(card);
            }
            box.setView(scroll).show();
        });
    }

    static void newTask(ShellActivity a) {
        if (a.session.isReadOnly()) return;
        ArkClient api = a.api;
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 18);
        form.setPadding(pad, pad, pad, 0);
        EditText title = Ui.input(a, a.getString(R.string.share_title_label),
                InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
        title.setSingleLine();
        form.addView(title);
        EditText body = Ui.multiline(a, a.getString(R.string.body));
        form.addView(body);
        ScrollView scroll = new ScrollView(a);
        scroll.addView(form);
        AlertDialog dialog = new AlertDialog.Builder(a).setTitle(R.string.board_new_task)
                .setView(scroll).setPositiveButton(R.string.board_new_task, null)
                .setNegativeButton(R.string.cancel, null).create();
        dialog.show();
        Button create = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        Button cancel = dialog.getButton(AlertDialog.BUTTON_NEGATIVE);
        create.setOnClickListener(v -> {
            String name = title.getText().toString().trim();
            if (name.isEmpty()) { title.setError(a.getString(R.string.required)); return; }
            String text = body.getText().toString();
            create.setEnabled(false);
            cancel.setEnabled(false);
            title.setEnabled(false);
            body.setEnabled(false);
            dialog.setCancelable(false);
            Async.run(a, () -> api.post("/api/units", new JSONObject().put("type", "task").put("status", "open")
                    .put("title", name).put("body", text)).getJSONObject("unit").getString("uid"), uid -> {
                dialog.dismiss();
                if (a.api == api) a.startActivity(TaskActivity.intent(a, uid));
            }, error -> {
                create.setEnabled(true);
                cancel.setEnabled(true);
                title.setEnabled(true);
                body.setEnabled(true);
                dialog.setCancelable(true);
                a.toastError(error);
            });
        });
    }
}
