/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.rows;
import static com.masteryip.arkstudio.ResearchModel.text;

import android.app.AlertDialog;
import android.net.Uri;
import android.widget.EditText;

import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.LinkedHashSet;

final class ResearchLineMove {
    private static final String PATH = "/api/project/branches/rename";
    private final BaseActivity owner;
    private final String prefix;
    private final String source;
    private final EditText path;
    private final AlertDialog input;

    static void edit(BaseActivity owner, String tag) {
        int colon = tag.indexOf(':');
        if (colon >= 0)
            new ResearchLineMove(owner, tag.substring(0, colon + 1), tag.substring(colon + 1));
    }

    private ResearchLineMove(BaseActivity owner, String prefix, String source) {
        this.owner = owner;
        this.prefix = prefix;
        this.source = source;
        path = Ui.input(owner, owner.getString(R.string.rs_new_path), 1);
        path.setText(source);
        path.selectAll();
        input =
                new ArkDialogs.Platform(owner)
                        .setTitle(R.string.rs_rename)
                        .setView(path)
                        .setNegativeButton(android.R.string.cancel, null)
                        .setPositiveButton(R.string.rs_preview, null)
                        .show();
        input.getButton(-1).setOnClickListener(v -> preview());
    }

    private void preview() {
        String target = path.getText().toString().trim();
        if (target.isEmpty() || target.equals(source)) {
            path.setError(owner.getString(R.string.rs_new_path));
            return;
        }
        input.getButton(-1).setEnabled(false);
        Async.run(
                owner,
                () ->
                        owner.api.post(
                                PATH,
                                new JSONObject()
                                        .put("from", source)
                                        .put("to", target)
                                        .put("dry_run", true)),
                result -> {
                    if (!input.isShowing()) return;
                    input.getButton(-1).setEnabled(true);
                    confirm(target, result);
                },
                error -> {
                    input.getButton(-1).setEnabled(true);
                    owner.toastError(error);
                });
    }

    private void confirm(String target, JSONObject result) {
        JSONArray changes = result.optJSONArray("changes"), topics = result.optJSONArray("topics");
        StringBuilder summary =
                new StringBuilder(
                        owner.getString(
                                R.string.rs_move_count,
                                result.optInt("units"),
                                changes == null ? 0 : changes.length(),
                                topics == null ? 0 : topics.length()));
        int count = 0;
        for (JSONObject row : rows(changes)) {
            if (++count > 200) break;
            summary.append("\n")
                    .append(text(row, "uid"))
                    .append(" · ")
                    .append(text(row, "from"))
                    .append(" → ")
                    .append(text(row, "to"));
        }
        new ArkDialogs.Platform(owner)
                .setTitle(source + " → " + target)
                .setMessage(summary.toString())
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(
                        R.string.rs_rename,
                        (d, i) -> {
                            input.dismiss();
                            owner.call(
                                    () ->
                                            owner.api.post(
                                                    PATH,
                                                    new JSONObject()
                                                            .put("from", source)
                                                            .put("to", target)),
                                    done -> offerUndo(target, done));
                        })
                .show();
    }

    private void offerUndo(String target, JSONObject done) {
        update(source, target);
        LinkedHashSet<String> ids = new LinkedHashSet<>();
        for (JSONObject change : rows(done.optJSONArray("changes"))) ids.add(text(change, "uid"));
        JSONArray topics = done.optJSONArray("topics");
        for (int i = 0; topics != null && i < topics.length(); i++) ids.add(topics.optString(i));
        ids.remove("");
        if (ids.isEmpty()) return;
        new ArkDialogs.Platform(owner)
                .setTitle(source + " → " + target)
                .setMessage(owner.getString(R.string.rs_moved, ids.size()))
                .setPositiveButton(android.R.string.ok, null)
                .setNeutralButton(
                        R.string.rs_undo,
                        (d, i) ->
                                owner.call(
                                        () ->
                                                owner.api.post(
                                                        PATH,
                                                        new JSONObject()
                                                                .put("from", target)
                                                                .put("to", source)
                                                                .put("units", new JSONArray(ids))),
                                        restored -> update(target, source)))
                .show();
    }

    private void update(String from, String to) {
        if (owner instanceof ResearchActivity && ((ResearchActivity) owner).ref.equals(prefix + from)) {
            ResearchActivity research = (ResearchActivity) owner;
            research.ref = prefix + to;
            research.getIntent().putExtra("route", "#/research/topic/" + Uri.encode(research.ref));
        }
        owner.reload();
    }
}
