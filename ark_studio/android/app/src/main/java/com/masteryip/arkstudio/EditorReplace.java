/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.app.AlertDialog;
import android.widget.*;

import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

/**
 * A replace is applied only to files the user reviewed, guarded by the hashes from that preview.
 */
final class EditorReplace {
    private EditorReplace() {}

    static void show(
            EditorActivity editor,
            String initial,
            java.util.function.Consumer<List<String>> onWritten) {
        if (editor.session.isReadOnly()) return;
        LinearLayout form = Ui.card(editor);
        EditText search = input(editor, form, R.string.node_search, initial);
        EditText replacement = input(editor, form, R.string.er_replacement, "");
        EditText include = input(editor, form, R.string.er_include, ""),
                exclude = input(editor, form, R.string.er_exclude, "");
        CheckBox exact = option(editor, form, R.string.search_case),
                word = option(editor, form, R.string.search_word),
                regex = option(editor, form, R.string.search_regex);
        ScrollView scroll = new ScrollView(editor);
        scroll.addView(form);
        AlertDialog dialog =
                new ArkDialogs.Platform(editor)
                        .setTitle(R.string.er_replace)
                        .setView(scroll)
                        .setPositiveButton(R.string.er_preview, null)
                        .setNegativeButton(android.R.string.cancel, null)
                        .show();
        dialog.getButton(-1)
                .setOnClickListener(
                        v -> {
                            if (search.getText().toString().trim().isEmpty()) {
                                search.setError(editor.getString(R.string.required));
                                return;
                            }
                            JSONObject request;
                            try {
                                request =
                                        new JSONObject()
                                                .put("q", search.getText().toString())
                                                .put("replace", replacement.getText().toString())
                                                .put("include", include.getText().toString())
                                                .put("exclude", exclude.getText().toString())
                                                .put("case", exact.isChecked())
                                                .put("word", word.isChecked())
                                                .put("regex", regex.isChecked());
                            } catch (JSONException e) {
                                editor.toast(e.getMessage());
                                return;
                            }
                            dialog.getButton(-1).setEnabled(false);
                            Async.run(
                                    editor,
                                    com.masteryip.arkstudio.ui.Async.post(editor.api, "/api/workspace/replace", request),
                                    result -> {
                                        dialog.getButton(-1).setEnabled(true);
                                        if (rows(result.optJSONArray("files")).isEmpty()) {
                                            editor.toast(
                                                    editor.getString(R.string.node_no_results));
                                            return;
                                        }
                                        preview(editor, request, result, onWritten, dialog);
                                    },
                                    e -> {
                                        dialog.getButton(-1).setEnabled(true);
                                        editor.toastError(e);
                                    });
                        });
    }

    private static CheckBox option(EditorActivity e, LinearLayout form, int label) {
        CheckBox b = new CheckBox(e);
        b.setText(label);
        form.addView(b);
        return b;
    }

    private static EditText input(EditorActivity e, LinearLayout form, int label, String initial) {
        form.addView(Ui.small(e, e.getString(label)));
        EditText field = Ui.input(e, e.getString(label), 1);
        field.setText(initial);
        form.addView(field);
        return field;
    }

    static JSONArray guardedFiles(List<JSONObject> files, Set<String> selected)
            throws JSONException {
        JSONArray refs = new JSONArray();
        for (JSONObject file : files) {
            String path = text(file, "path"), hash = text(file, "hash");
            if (!path.isEmpty() && !hash.isEmpty() && selected.contains(path))
                refs.put(new JSONObject().put("path", path).put("hash", hash));
        }
        return refs;
    }

    private static void preview(
            EditorActivity e,
            JSONObject request,
            JSONObject result,
            java.util.function.Consumer<List<String>> onWritten,
            AlertDialog form) {
        LinearLayout container = Ui.card(e);
        ScrollView scroll = new ScrollView(e);
        scroll.addView(container);
        List<JSONObject> files = rows(result.optJSONArray("files"));
        Set<String> selected = new LinkedHashSet<>();
        for (JSONObject file : files) {
            String path = text(file, "path");
            selected.add(path);
            CheckBox chosen = new CheckBox(e);
            chosen.setChecked(true);
            chosen.setText(path + "  ·  " + file.optInt("count"));
            chosen.setOnCheckedChangeListener(
                    (b, on) -> {
                        if (on) selected.add(path);
                        else selected.remove(path);
                    });
            container.addView(chosen);
            for (JSONObject match : rows(file.optJSONArray("samples"))) {
                container.addView(
                        Ui.small(e, "− " + match.optInt("line") + "  " + text(match, "before")));
                container.addView(Ui.body(e, "+ " + text(match, "after")));
            }
        }
        if (result.optBoolean("truncated"))
            container.addView(Ui.small(e, e.getString(R.string.er_limited)));
        for (JSONObject skipped : rows(result.optJSONArray("skipped")))
            container.addView(Ui.small(e, text(skipped, "path") + " · " + text(skipped, "reason")));
        AlertDialog dialog =
                new ArkDialogs.Platform(e)
                        .setTitle(R.string.er_preview)
                        .setView(scroll)
                        .setNegativeButton(android.R.string.cancel, null)
                        .setPositiveButton(R.string.er_apply, null)
                        .show();
        dialog.getButton(-1)
                .setOnClickListener(
                        v -> {
                            final JSONObject write;
                            try {
                                JSONArray refs = guardedFiles(files, selected);
                                if (refs.length() == 0) return;
                                write =
                                        new JSONObject(request.toString())
                                                .put("apply", true)
                                                .put("files", refs);
                            } catch (JSONException ex) {
                                e.toast(ex.getMessage());
                                return;
                            }
                            dialog.getButton(-1).setEnabled(false);
                            Async.run(
                                    e,
                                    com.masteryip.arkstudio.ui.Async.post(e.api, "/api/workspace/replace", write),
                                    answer -> {
                                        dialog.dismiss();
                                        form.dismiss();
                                        List<String> changed = new ArrayList<>();
                                        for (JSONObject file :
                                                rows(answer.optJSONArray("replaced")))
                                            changed.add(text(file, "path"));
                                        onWritten.accept(changed);
                                        StringBuilder summary =
                                                new StringBuilder(
                                                        e.getString(
                                                                R.string.er_result,
                                                                answer.optInt("total"),
                                                                changed.size()));
                                        for (JSONObject c : rows(answer.optJSONArray("conflicts")))
                                            summary.append("\n")
                                                    .append(text(c, "path"))
                                                    .append(" · ")
                                                    .append(text(c, "reason"));
                                        new ArkDialogs.Platform(e)
                                                .setTitle(R.string.er_replace)
                                                .setMessage(summary)
                                                .setPositiveButton(android.R.string.ok, null)
                                                .show();
                                    },
                                    err -> {
                                        dialog.getButton(-1).setEnabled(true);
                                        e.toastError(err);
                                    });
                        });
    }
}
