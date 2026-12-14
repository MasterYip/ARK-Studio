/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.widget.*;
import android.text.Editable;
import android.text.TextWatcher;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONObject;

/** Imports from the project's InfoHub source using the same preview and import endpoints as Web. */
final class WorkspaceImport {
    static void show(BaseActivity a) { new WorkspaceImport(a).open(); }
    private final BaseActivity a;
    private final EditText path;
    private final LinearLayout results;
    private final Button apply, preview;
    private String verifiedPath = "";
    private int generation;
    private boolean writing;

    private WorkspaceImport(BaseActivity a) {
        this.a = a;
        path = Ui.input(a,a.getString(R.string.wi_source),android.text.InputType.TYPE_CLASS_TEXT);
        results = Ui.column(a);
        apply = Ui.button(a,a.getString(R.string.wi_import),true,false);
        preview = Ui.button(a,a.getString(R.string.wi_preview),false,false);
    }

    private void open() {
        LinearLayout form = Ui.column(a);
        form.addView(Ui.body(a,a.getString(R.string.wi_subtitle)));
        form.addView(Ui.heading(a,a.getString(R.string.wi_source)));
        form.addView(path);
        LinearLayout sources = Ui.column(a);
        form.addView(sources);
        form.addView(preview);
        form.addView(Ui.heading(a,a.getString(R.string.wi_mode)));
        Spinner mode = new Spinner(a);
        ArrayAdapter<String> options = new ArrayAdapter<>(a,android.R.layout.simple_spinner_dropdown_item,
                new String[]{a.getString(R.string.wi_topics),a.getString(R.string.wi_all)});
        mode.setAdapter(options);
        form.addView(mode);
        CheckBox update = new CheckBox(a);
        update.setText(R.string.wi_update);
        form.addView(update);
        form.addView(results);
        form.addView(apply);
        apply.setEnabled(false);
        if (a.session.isReadOnly()) form.addView(Ui.small(a,a.getString(R.string.read_only_hint)));
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.wi_title).setView(form)
                .setNegativeButton(android.R.string.cancel,null).create();
        path.addTextChangedListener(new TextWatcher() {
            public void beforeTextChanged(CharSequence t,int s,int c,int n) { }
            public void afterTextChanged(Editable t) { }
            public void onTextChanged(CharSequence t,int s,int before,int count) {
                generation++;
                verifiedPath = "";
                results.removeAllViews();
                apply.setEnabled(false);
                preview.setEnabled(!writing && !t.toString().trim().isEmpty());
            }
        });
        preview.setEnabled(false);
        preview.setOnClickListener(v -> {
            String value = path.getText().toString().trim();
            int ticket = ++generation;
            verifiedPath = "";
            apply.setEnabled(false);
            preview.setEnabled(false);
            results.removeAllViews();
            Async.run(a,Async.get(a.api, "/api/import/infohub/preview?path="+ArkClient.enc(value)),data -> {
                if (!dialog.isShowing() || ticket != generation) return;
                verifiedPath = value;
                preview.setEnabled(true);
                apply.setEnabled(!a.session.isReadOnly());
                results.addView(Ui.body(a,a.getString(R.string.wi_found,data.optInt("units"))+
                        " · "+a.getString(R.string.wi_topics_found,data.optInt("topics"))+
                        " · "+a.getString(R.string.wi_links_found,data.optInt("links"))));
                JSONArray sample = data.optJSONArray("sample");
                for (int i=0;sample!=null && i<sample.length();i++) {
                    JSONObject row = sample.optJSONObject(i);
                    if (row!=null) results.addView(Ui.small(a,row.optString("kind")+" · "+row.optString("title")));
                }
                results.addView(Ui.small(a,a.getString(R.string.wi_tags_preserved)));
            },error -> {
                if (dialog.isShowing() && ticket==generation) {
                    preview.setEnabled(true);
                    results.addView(Ui.small(a,error.getMessage()));
                }
            });
        });
        apply.setOnClickListener(v -> {
            String value=path.getText().toString().trim();
            if (writing || a.session.isReadOnly() || value.isEmpty() || !value.equals(verifiedPath)) return;
            writing=true;
            String selected=mode.getSelectedItemPosition()==0?"topics":"all";
            boolean replace=update.isChecked();
            apply.setEnabled(false);
            preview.setEnabled(false);
            path.setEnabled(false);
            Async.run(a,() -> a.api.post("/api/import/infohub", new JSONObject().put("path",value)
                    .put("mode",selected).put("update",replace)),data -> {
                dialog.dismiss();
                a.toast(a.getString(R.string.wi_done,data.optInt("imported"),data.optInt("skipped"),data.optInt("links")));
                a.refreshNow();
            },error -> {
                writing=false;
                path.setEnabled(true);
                apply.setEnabled(value.equals(verifiedPath));
                preview.setEnabled(true);
                a.toastError(error);
            });
        });
        dialog.show();
        Async.run(a,Async.get(a.api, "/api/import/infohub/sources"),data -> {
            if (!dialog.isShowing()) return;
            JSONArray rows=data.optJSONArray("sources");
            java.util.List<String> choices=new java.util.ArrayList<>();
            for (int i=0;rows!=null && i<rows.length();i++) {
                JSONObject row=rows.optJSONObject(i);
                if (row!=null && !row.optString("path").isEmpty()) choices.add(row.optString("path"));
            }
            if (!choices.isEmpty() && path.length()==0) path.setText(choices.get(0));
            if (choices.size()>1) {
                Button select=Ui.button(a,a.getString(R.string.wi_source),false,false);
                select.setOnClickListener(v -> ActionSheet.choose(a, R.string.wi_source,
                        choices.toArray(new String[0]), choices.indexOf(path.getText().toString().trim()),
                        i -> path.setText(choices.get(i))));
                sources.addView(select);
            }
        },error -> { if (dialog.isShowing()) a.toastError(error); });
    }
}
