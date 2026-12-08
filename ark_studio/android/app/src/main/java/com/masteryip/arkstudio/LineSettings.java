/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.InputType;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;
import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;

final class LineSettings {
    private final WorkspaceSettingsActivity a;
    private final boolean write;

    LineSettings(WorkspaceSettingsActivity a) {
        this.a = a;
        write = !a.session.isReadOnly() && ("write".equals(a.session.projectAccess) || "admin".equals(a.session.projectAccess));
    }

    static boolean validPrefix(String s) {
        return s.matches("[a-z][a-z0-9_-]{0,23}") && !s.matches("type|status|importance|needs|marker");
    }

    void render(JSONObject data) {
        String prefix = data.optString("prefix","branch");
        LinearLayout config = Ui.card(a);
        a.content.addView(config);
        config.addView(Ui.label(a,a.getString(R.string.ls_prefix),14,Ui.text(a),true));
        EditText field = Ui.input(a,a.getString(R.string.ls_prefix),InputType.TYPE_CLASS_TEXT);
        field.setText(prefix);
        config.addView(field);
        boolean admin = write && "admin".equals(a.session.projectAccess);
        field.setEnabled(admin);
        config.addView(Ui.small(a,a.getString(admin ? R.string.ls_prefix_hint : R.string.ls_prefix_admin)));
        if (admin) {
            Button save = Ui.button(a,a.getString(R.string.prefs_save),true,false);
            config.addView(save);
            save.setOnClickListener(v -> {
                String proposed = field.getText().toString().trim();
                if (!validPrefix(proposed)) {
                    field.setError(a.getString(R.string.ls_prefix_invalid));
                    return;
                }
                save.setEnabled(false);
                Async.run(a, () -> a.api.patch("/api/project/settings", new JSONObject().put("branches",
                        "branch".equals(proposed) ? JSONObject.NULL : new JSONObject().put("prefix",proposed))),
                        ok -> a.reload(), error -> {save.setEnabled(true); a.toastError(error);});
            });
        }
        List<JSONObject> branches = new ArrayList<>(SessionThread.objects(data.optJSONArray("items")));
        branches.sort(Comparator.comparing(line -> line.optString("name")));
        if (branches.isEmpty()) a.content.addView(Ui.small(a,a.getString(R.string.ls_none,prefix)));
        for (JSONObject line : branches) {
            String name = line.optString("name"), tag = line.optString("tag",prefix+":"+name);
            LinearLayout card = Ui.card(a);
            a.content.addView(card);
            card.addView(Ui.label(a,name,15,Ui.text(a),true));
            String stats = a.getString(R.string.ls_units,line.optInt("units"));
            if (line.optInt("pending")>0) stats += " · "+a.getString(R.string.ls_pending,line.optInt("pending"));
            card.addView(Ui.small(a,stats));
            Ui.clickable(card,v -> a.startActivity(ResearchActivity.topic(a,tag)));
            LineMenu.attach(a, card, name, tag, true, !write,
                    () -> a.startActivity(ResearchActivity.topic(a, tag)), null, null);
            if (write) {
                Button rename = Ui.button(a,a.getString(R.string.rs_rename),false,false);
                rename.setOnClickListener(v -> ResearchLineMove.edit(a,tag));
                card.addView(rename);
            }
        }
        if (write) a.button(R.string.ls_suggest,() -> a.call(
                () -> a.api.getFresh("/api/project/branches/suggest?limit=400"), this::suggestions));
        a.button(R.string.ls_schedules,() -> a.openSetting("schedules"));
    }

    static final class Suggestion {
        final String label;
        final String reason;
        final List<String> units;
        final List<String> tags;
        Suggestion(String label,String reason,Collection<String> units,List<String> tags) {
            this.label=label; this.reason=reason; this.units=new ArrayList<>(units); this.tags=tags;
        }
    }

    static List<Suggestion> suggestionsOf(JSONObject data) {
        List<Suggestion> result=new ArrayList<>();
        for (JSONObject row:SessionThread.objects(data.optJSONArray("inherit"))) {
            String uid=row.optString("uid");
            List<String> tags=strings(row.optJSONArray("tags"));
            if (!uid.isEmpty() && !tags.isEmpty()) result.add(new Suggestion(uid+" · "+row.optString("title"),
                    join(strings(row.optJSONArray("via"))),Collections.singletonList(uid),tags));
        }
        for (JSONObject line:SessionThread.objects(data.optJSONArray("new_lines"))) {
            String tag=line.optString("tag");
            List<String> children=strings(line.optJSONArray("units"));
            if (tag.isEmpty() || children.isEmpty()) continue;
            LinkedHashSet<String> ids=new LinkedHashSet<>(strings(line.optJSONArray("include_root")));
            ids.addAll(children);
            JSONObject root=line.optJSONObject("root");
            String label=root==null ? tag : root.optString("uid")+" · "+root.optString("title");
            result.add(new Suggestion(label,tag,ids,Collections.singletonList(tag)));
        }
        return result;
    }

    private static List<String> strings(JSONArray values) {
        List<String> out=new ArrayList<>();
        for(int i=0;values!=null && i<values.length();i++) {
            String v=values.optString(i);
            if(!v.isEmpty()) out.add(v);
        }
        return out;
    }

    private static String join(List<String> values) {return String.join(", ",values);}

    static List<JSONArray> batches(List<Suggestion> items) throws JSONException {
        LinkedHashMap<String,LinkedHashSet<String>> tags=new LinkedHashMap<>();
        for (Suggestion item:items) for (String id:item.units)
            tags.computeIfAbsent(id,unused -> new LinkedHashSet<>()).addAll(item.tags);
        List<JSONArray> result=new ArrayList<>();
        JSONArray batch=null;
        for(Map.Entry<String,LinkedHashSet<String>> entry:tags.entrySet()) {
            if(batch==null || batch.length()==400) {batch=new JSONArray();result.add(batch);}
            batch.put(new JSONObject().put("unit",entry.getKey()).put("tags_add",new JSONArray(entry.getValue())));
        }
        return result;
    }

    private void suggestions(JSONObject data) {
        List<Suggestion> rows=suggestionsOf(data);
        if(rows.isEmpty()) {a.toast(a.getString(R.string.ls_no_suggestions));return;}
        List<Suggestion> picked=new ArrayList<>(rows);
        LinearLayout body=Ui.column(a);
        AlertDialog dialog=new ArkDialogs.Platform(a).setTitle(R.string.ls_suggest)
                .setView(body).setNegativeButton(R.string.cancel,null).setPositiveButton(R.string.ls_apply,null).create();
        for(Suggestion row:rows) {
            LinearLayout card=Ui.card(a);
            body.addView(card);
            CheckBox check=new CheckBox(a);
            check.setText(row.label);check.setChecked(true);card.addView(check);
            card.addView(Ui.small(a,join(row.tags)+" · "+row.reason+" · "+a.getString(R.string.ls_units,row.units.size())));
            LinearLayout actions=Ui.row(a);
            card.addView(actions);
            Button open=Ui.button(a,a.getString(R.string.open),false,false);
            open.setOnClickListener(v -> a.startActivity(NodeActivity.intent(a,row.units.get(0))));
            actions.addView(open);
            Button apply=Ui.button(a,a.getString(R.string.ls_apply),false,false);
            apply.setOnClickListener(v -> confirm(dialog,Collections.singletonList(row)));actions.addView(apply);
            check.setOnCheckedChangeListener((v,on) -> {
                if(on) picked.add(row); else picked.remove(row);
                dialog.getButton(-1).setEnabled(!picked.isEmpty());
                dialog.getButton(-1).setText(a.getString(R.string.ls_selected,picked.size()));
            });
        }
        dialog.show();
        dialog.getButton(-1).setText(a.getString(R.string.ls_selected,picked.size()));
        dialog.getButton(-1).setOnClickListener(v -> confirm(dialog,new ArrayList<>(picked)));
    }

    private void confirm(AlertDialog suggestions,List<Suggestion> selected) {
        LinkedHashSet<String> ids=new LinkedHashSet<>();
        for(Suggestion row:selected) ids.addAll(row.units);
        new ArkDialogs.Platform(a).setTitle(R.string.ls_apply)
                .setMessage(a.getString(R.string.ls_confirm,ids.size()))
                .setNegativeButton(R.string.cancel,null)
                .setPositiveButton(R.string.ls_apply,(d,w) -> {
                    suggestions.dismiss();
                    a.call(() -> {
                        for(JSONArray batch:batches(selected)) a.api.post("/api/units/batch",new JSONObject().put("updates",batch));
                        return true;
                    },ok -> a.reload());
                }).show();
    }
}
