/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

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

    static void graphChecks(BaseActivity a) {
        GraphChecks.show(a);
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
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.simple_add_task)
                .setView(scroll).setPositiveButton(R.string.simple_add_task, null)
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
            Async.run(a, Async.postKv(api, "/api/units", "type", "task", "status", "open",
                    "title", name, "body", text), res -> {
                dialog.dismiss();
                JSONObject u = res == null ? null : res.optJSONObject("unit");
                String uid = u == null ? "" : u.optString("uid");
                if (a.api == api && !uid.isEmpty()) a.startActivity(TaskActivity.intent(a, uid));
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
