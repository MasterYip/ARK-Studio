/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.app.AlertDialog;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.widget.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

final class TopicMembers {
    static void show(ResearchActivity a) {
        new TopicMembers(a).open();
    }

    private final ResearchActivity a;
    private final Set<String> excluded = new HashSet<>();
    private final Set<String> chosen = new LinkedHashSet<>();
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final Runnable search = this::load;
    private final JSONObject topic;
    private final String ref;
    private final LinearLayout results;
    private final EditText keyword;
    private final AlertDialog dialog;
    private Button add;
    private int generation;
    private boolean saving;

    private TopicMembers(ResearchActivity a) {
        this.a = a;
        topic = a.detail.optJSONObject("topic");
        ref = text(topic, "uid");
        excluded.add(ref);
        for (JSONObject node : rows(a.detail.optJSONArray("members")))
            excluded.add(text(node, "uid"));
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, 0);
        form.addView(Ui.small(a, a.getString(R.string.tp_add_hint)));
        keyword =
                Ui.input(
                        a,
                        a.getString(R.string.tp_filter_nodes),
                        android.text.InputType.TYPE_CLASS_TEXT);
        keyword.setSingleLine();
        form.addView(keyword);
        ScrollView scroll = new ScrollView(a);
        results = Ui.column(a);
        scroll.addView(results);
        form.addView(
                scroll,
                Ui.lp(
                        Ui.MATCH,
                        Ui.dp(
                                a,
                                Math.min(
                                        320,
                                        a.getResources().getConfiguration().screenHeightDp / 2))));
        dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(a.getString(R.string.tp_add_title, text(topic, "title")))
                        .setView(form)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.tp_add_nodes, null)
                        .create();
    }

    private void open() {
        dialog.setOnDismissListener(
                d -> {
                    generation++;
                    handler.removeCallbacks(search);
                });
        dialog.show();
        add = dialog.getButton(-1);
        sync();
        add.setOnClickListener(v -> save());
        TopicWorkspace.watch(
                keyword,
                q -> {
                    generation++;
                    handler.removeCallbacks(search);
                    handler.postDelayed(search, 200);
                });
        load();
    }

    private void sync() {
        add.setEnabled(!saving && !chosen.isEmpty());
        add.setText(a.getString(R.string.tp_add_count, chosen.size()));
    }

    private void save() {
        if (saving || chosen.isEmpty()) return;
        saving = true;
        add.setEnabled(false);
        keyword.setEnabled(false);
        results.setEnabled(false);
        JSONArray ids = new JSONArray(chosen);
        Async.run(
                a,
                () -> ResearchDetail.changeMembers(a.api, ref, a.branches, ids, true),
                result -> {
                    dialog.dismiss();
                    a.reload();
                },
                e -> {
                    saving = false;
                    keyword.setEnabled(true);
                    results.setEnabled(true);
                    sync();
                    a.toastError(e);
                });
    }

    private void load() {
        int request = ++generation;
        String query = keyword.getText().toString().trim();
        Async.run(
                a,
                com.masteryip.arkstudio.ui.Async.get(a.api, 
                                "/api/units?facets=0&limit=40&sort=updated&q="
                                        + ArkClient.enc(query)),
                data -> {
                    if (request != generation || !dialog.isShowing()) return;
                    results.removeAllViews();
                    for (JSONObject item : rows(data.optJSONArray("items"))) {
                        String uid = text(item, "uid");
                        if (excluded.contains(uid)) continue;
                        LinearLayout row = Ui.row(a);
                        row.setGravity(Gravity.CENTER_VERTICAL);
                        CheckBox box = new CheckBox(a);
                        box.setChecked(chosen.contains(uid));
                        String title = text(item, "title");
                        box.setContentDescription(title + " · " + uid);
                        box.setOnCheckedChangeListener(
                                (v, on) -> {
                                    if (on) chosen.add(uid);
                                    else chosen.remove(uid);
                                    sync();
                                });
                        row.addView(box);
                        row.addView(
                                Ui.label(a, title, 14, Ui.text(a), false), Ui.lp(0, Ui.WRAP, 1));
                        String mAgo = com.masteryip.arkstudio.ui.Fmt.updatedAgo(a, item);
                        row.addView(Ui.small(a, uid + " · " + Labels.of(a, text(item, "type"))
                                + (mAgo.isEmpty() ? "" : (" · " + mAgo))));
                        Ui.clickable(row, v -> box.toggle());
                        results.addView(row);
                        results.addView(Ui.divider(a));
                    }
                    if (results.getChildCount() == 0)
                        results.addView(Ui.small(a, a.getString(R.string.node_no_results)));
                },
                e -> {
                    if (request == generation && dialog.isShowing()) a.toastError(e);
                });
    }
}
