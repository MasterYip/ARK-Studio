/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import java.util.List;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONObject;

/** Topic membership actions available directly from a node. */
final class NodeTopics {
    private NodeTopics() {}

    static void display(BaseActivity a, LinearLayout content, JSONObject unit) {
        List<JSONObject> topics = ResearchModel.rows(unit.optJSONArray("topics"));
        if (topics.isEmpty() && a.session.isReadOnly()) return;
        android.widget.HorizontalScrollView scroller = new android.widget.HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(a);
        scroller.addView(row);
        content.addView(scroller, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 2));
        for (JSONObject topic : topics) {
            String uid = ResearchModel.text(topic, "uid");
            if (uid.isEmpty()) continue;
            String title = topic.optString("title", uid);
            Ui.IconButton chip = Ui.iconButton(a, R.drawable.ic_web_layers, title, title + " · " + uid, false, false);
            chip.setOnClickListener(v -> a.startActivity(ResearchActivity.topic(a, uid)));
            row.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 2, 6, 2));
        }
        if (!a.session.isReadOnly()) {
            Ui.IconButton add = Ui.iconButton(a, R.drawable.ic_web_plus,
                    a.getString(R.string.ni_add_topic), a.getString(R.string.ni_add_topic), false, false);
            add.setOnClickListener(v -> choose(a, unit.optString("uid")));
            row.addView(add, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 2, 0, 2));
        }
    }

    static void choose(BaseActivity a, String uid) {
        choose(a, null, uid, null);
    }

    static void choose(BaseActivity a, String projectId, String uid, Runnable onChanged) {
        String pid = (projectId == null || projectId.trim().isEmpty()) ? a.session.projectId : projectId.trim();
        ArkClient client = pid.equals(a.session.projectId) ? a.api : a.api.forProject(pid);
        a.call(() -> client.getFresh("/api/topics"), result -> {
            List<JSONObject> topics = ResearchModel.rows(result.optJSONArray("items"));
            LinearLayout form = Ui.column(a), list = Ui.column(a);
            EditText search = Ui.input(a, a.getString(R.string.ni_topic_search), InputType.TYPE_CLASS_TEXT);
            form.addView(search);
            ScrollView scroll = new ScrollView(a);
            scroll.addView(list);
            form.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));
            AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.ni_add_topic).setView(form)
                    .setNeutralButton(R.string.rs_new_topic, (d,w) -> create(a, pid, uid, onChanged))
                    .setNegativeButton(R.string.cancel, null).create();
            Runnable refresh = () -> {
                list.removeAllViews();
                String q = search.getText().toString().trim().toLowerCase(Locale.ROOT);
                for (JSONObject topic : topics) {
                    String key = ResearchModel.text(topic, "uid"), name = ResearchModel.text(topic, "title");
                    if (key.isEmpty() || key.equals(uid) || !(name + " " + key).toLowerCase(Locale.ROOT).contains(q)) continue;
                    Button row = Ui.button(a, name + " · " + key + " · "
                            + a.getString(R.string.rs_members_n, topic.optInt("member_count")), false, false);
                    row.setOnClickListener(v -> {
                        row.setEnabled(false);
                        Async.run(a, () -> client.post("/api/units/" + ArkClient.enc(key) + "/members",
                                new JSONObject().put("add", new JSONArray().put(uid))), ok -> {
                            dialog.dismiss();
                            if (onChanged != null) onChanged.run();
                            else a.reload();
                        }, error -> { row.setEnabled(true); a.toastError(error); });
                    });
                    list.addView(row);
                }
                if (list.getChildCount() == 0) list.addView(Ui.small(a, a.getString(R.string.node_no_results)));
            };
            search.addTextChangedListener(new TextWatcher() {
                public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
                public void onTextChanged(CharSequence s, int start, int before, int count) { refresh.run(); }
                public void afterTextChanged(Editable s) {}
            });
            refresh.run();
            dialog.show();
        });
    }

    private static void create(BaseActivity a, String projectId, String uid, Runnable onChanged) {
        ArkClient client = (projectId == null || projectId.equals(a.session.projectId))
                ? a.api : a.api.forProject(projectId);
        LinearLayout form = Ui.column(a);
        EditText title = Ui.input(a, a.getString(R.string.ni_topic_title), InputType.TYPE_CLASS_TEXT);
        EditText body = Ui.input(a, a.getString(R.string.body), InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE);
        form.addView(title);
        form.addView(body);
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.ni_new_topic).setView(form)
                .setPositiveButton(R.string.rs_new_topic, null).setNegativeButton(R.string.cancel, null).create();
        dialog.setOnShowListener(ignored -> {
            Button save = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            save.setOnClickListener(v -> {
                String name = title.getText().toString().trim(), description = body.getText().toString();
                if (name.isEmpty()) { title.setError(a.getString(R.string.required)); return; }
                save.setEnabled(false);
                Async.run(a, () -> client.post("/api/units", new JSONObject().put("type","topic")
                        .put("title", name).put("body", description).put("members", new JSONArray().put(uid)))
                        .getJSONObject("unit"), result -> {
                            dialog.dismiss();
                            if (onChanged != null) onChanged.run();
                            else a.reload();
                            if (projectId == null || projectId.equals(a.session.projectId)) {
                                a.startActivity(ResearchActivity.topic(a, result.optString("uid")));
                            }
                        }, error -> { save.setEnabled(true); a.toastError(error); });
            });
        });
        dialog.show();
    }
}
