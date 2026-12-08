/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Spinner;

import androidx.appcompat.app.AlertDialog;

import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

final class WorkspaceForms {
    private WorkspaceForms() {}

    static void create(BaseActivity a, String initialType, Runnable done) {
        if (a.session.isReadOnly()) return;
        String[] types = {
            "idea",
            "question",
            "claim",
            "task",
            "topic",
            "decision",
            "experiment",
            "artifact",
            "milestone",
            "outreach",
            "note",
            "production",
            "resource",
            "source",
            "host",
            "agent"
        };
        LinearLayout fields = Ui.column(a);
        int gap = Ui.dp(a, 16);
        fields.setPadding(gap, 0, gap, gap);
        Spinner type = new Spinner(a);
        type.setAdapter(
                new ArrayAdapter<>(a, android.R.layout.simple_spinner_dropdown_item, types));
        for (int i = 0; i < types.length; i++)
            if (types[i].equals(initialType)) type.setSelection(i);
        fields.addView(type);
        EditText title = Ui.input(a, a.getString(R.string.field_title), 1);
        EditText body = Ui.multiline(a, a.getString(R.string.field_body));
        EditText tags = Ui.input(a, a.getString(R.string.field_tags), 1);
        fields.addView(title);
        fields.addView(body);
        fields.addView(tags);
        ScrollView scroll = new ScrollView(a);
        scroll.addView(fields);
        AlertDialog dialog =
                new ArkDialogs.Compat(a)
                        .setTitle(R.string.new_unit)
                        .setView(scroll)
                        .setPositiveButton(R.string.new_unit, null)
                        .setNegativeButton(R.string.cancel, null)
                        .create();
        dialog.show();
        dialog.getButton(-1)
                .setOnClickListener(
                        v -> {
                            String name = title.getText().toString().trim();
                            if (name.isEmpty()) {
                                title.setError(a.getString(R.string.field_title));
                                return;
                            }
                            String text = body.getText().toString(),
                                    selected = type.getSelectedItem().toString();
                            org.json.JSONArray labels = new org.json.JSONArray();
                            for (String t : tags.getText().toString().split("[,，]"))
                                if (!t.trim().isEmpty()) labels.put(t.trim());
                            dialog.getButton(-1).setEnabled(false);
                            com.masteryip.arkstudio.ui.Async.run(
                                    a,
                                    () ->
                                            a.api.post(
                                                    "/api/units",
                                                    new JSONObject()
                                                            .put("type", selected)
                                                            .put("title", name)
                                                            .put("body", text)
                                                            .put("tags", labels)),
                                    result -> {
                                        dialog.dismiss();
                                        done.run();
                                        JSONObject unit = result.optJSONObject("unit");
                                        if (unit != null) {
                                            String createdUid = unit.optString("uid");
                                            if (UiModeStore.isSimpleMode(a, a.session)) {
                                                a.startActivity(SimpleFeedDetailActivity.intentForUnit(
                                                        a, a.session.projectId, a.session.projectName,
                                                        createdUid, name, selected));
                                            } else {
                                                ReviewUi.openUnit(a, createdUid, selected);
                                            }
                                        }
                                    },
                                    error -> {
                                        dialog.getButton(-1).setEnabled(true);
                                        a.toastError(error);
                                    });
                        });
    }
}
