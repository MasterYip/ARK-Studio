/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.graphics.Typeface;
import android.text.SpannableStringBuilder;
import android.text.Spanned;
import android.text.style.ForegroundColorSpan;
import android.view.View;
import android.widget.*;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.*;
import org.json.JSONObject;
import java.util.ArrayList;
import java.util.List;

/** Uses the server's version diff and its expected hash for every change to live text. */
final class NodeHistory {
    final BaseActivity a;
    final ArkClient client;
    final String path;
    final String uid;
    final LinearLayout box;
    final AlertDialog dialog;
    String from="", to="";
    int offset, sequence;
    boolean preview;
    JSONObject state;
    LinearLayout controls, report;

    NodeHistory(BaseActivity owner, String uid) {
        this(owner, null, uid);
    }

    NodeHistory(BaseActivity owner, String projectId, String uid) {
        a=owner;
        this.client=(projectId==null || projectId.trim().isEmpty()
                || (owner.session!=null && projectId.equals(owner.session.projectId)))
                ? owner.api : owner.api.forProject(projectId);
        this.uid=uid;
        path="/api/units/"+ArkClient.enc(uid)+"/history";
        box=Ui.column(a);
        ScrollView scroll=new ScrollView(a);
        scroll.addView(box);
        dialog=new ArkDialogs.Platform(a).setTitle(a.getString(R.string.graph_history_for,uid))
                .setView(scroll).setNegativeButton(R.string.cancel,null).show();
        reload();
    }

    private void reload() {
        int request=++sequence;
        box.removeAllViews();
        box.addView(new ProgressBar(a));
        Async.run(a,()->client.getFresh(path+"?limit=50&offset="+offset), value->{
            if (!current(request)) return;
            state=value;
            paint();
        }, e->{ if (current(request)) { box.removeAllViews();box.addView(Ui.body(a,e.getMessage()));button(box,R.string.refresh,this::reload); } });
    }

    private boolean current(int id) { return dialog.isShowing() && id==sequence; }
    private Button button(LinearLayout row,int label,Runnable action) {
        Button b=Ui.button(a,a.getString(label),false,false);
        b.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(action));
        row.addView(b);
        return b;
    }
    private LinearLayout strip(LinearLayout parent) {
        HorizontalScrollView scroll=new HorizontalScrollView(a);
        LinearLayout row=Ui.row(a);
        scroll.addView(row);
        parent.addView(scroll);
        return row;
    }

    private void paint() {
        box.removeAllViews();
        boolean available=state.optBoolean("available"), enabled=state.optBoolean("enabled");
        CheckBox track=new CheckBox(a);
        track.setText(R.string.ni_history_enable);
        track.setChecked(enabled);
        track.setEnabled(available && !a.session.isReadOnly());
        box.addView(track);
        track.setOnCheckedChangeListener((view,on) -> change(path,new JSONObject(), "enabled", on));
        if (!available) {
            box.addView(Ui.body(a,a.getString(R.string.graph_history_unavailable)));
            return;
        }
        LinearLayout toolbar=strip(box);
        button(toolbar,R.string.refresh,this::reload);
        if (enabled && !a.session.isReadOnly()) button(toolbar,R.string.ni_checkpoint,
                ()->change(path+"/checkpoint",new JSONObject(),"expected_hash",state.optString("current_hash")));
        if(offset>0) button(toolbar,R.string.node_previous,()->{offset-=50;from=to="";reload();});
        if(state.optBoolean("has_more")) button(toolbar,R.string.node_next,()->{offset+=50;from=to="";reload();});
        List<JSONObject> versions=SessionThread.objects(state.optJSONArray("versions"));
        if(versions.isEmpty()) {
            box.addView(Ui.small(a,a.getString(R.string.graph_no_versions)));
            return;
        }
        List<String> ids=new ArrayList<>(),names=new ArrayList<>();
        for(JSONObject r:versions) {
            String id=r.optString("id");
            ids.add(id);
            names.add(r.optString("created_at")+" · "+r.optString("author")+" · "+id.substring(0,Math.min(8,id.length())));
        }
        if(!ids.contains(to)) to=ids.get(0);
        if(!ids.contains(from)) from="";
        selector(R.string.ni_from,from,ids,names,true);
        selector(R.string.ni_to,to,ids,names,false);
        LinearLayout modes=strip(box);
        button(modes,R.string.ni_diff,()->{preview=false; loadSelection();});
        button(modes,R.string.ni_preview,()->{preview=true; loadSelection();});
        controls=Ui.column(a);
        report=Ui.column(a);
        box.addView(controls);
        box.addView(report);
        loadSelection();
    }

    private void selector(int label,String value,List<String> ids,List<String> names,boolean before) {
        List<String> keys=new ArrayList<>(ids), labels=new ArrayList<>(names);
        if(before){keys.add(0,"");labels.add(0,a.getString(R.string.ni_previous_revision));}
        int selected=keys.indexOf(value);
        Button b=Ui.button(a,a.getString(label)+" · "+labels.get(selected),false,false);
        box.addView(b);
        b.setOnClickListener(v -> ActionSheet.choose(a, label, labels.toArray(new String[0]), selected,
                index -> {
                    if (before) from = keys.get(index); else to = keys.get(index);
                    paint();
                }));
    }

    private void loadSelection() {
        controls.removeAllViews();report.removeAllViews();
        report.addView(new ProgressBar(a));
        int request=++sequence;
        boolean revision=preview;
        String endpoint=revision?path+"/"+ArkClient.enc(to):path+"/diff?from="+ArkClient.enc(from)+"&to="+ArkClient.enc(to);
        Async.run(a,()->client.getFresh(endpoint),result->{
            if(!current(request))return;
            report.removeAllViews();
            boolean writable=!a.session.isReadOnly() && state.optBoolean("enabled");
            if(writable && hasDraft()) controls.addView(Ui.small(a,a.getString(R.string.ni_save_draft)));
            if(writable)button(controls,R.string.ni_restore,()->confirm(R.string.ni_restore, to,()->{
                JSONObject body=new JSONObject();put(body,"revision",to);
                change(path+"/restore",body,"expected_hash",state.optString("current_hash"));
            })).setEnabled(!hasDraft());
            if(revision){
                JSONObject version=result.optJSONObject("revision");
                if(version!=null) {
                    report.addView(Ui.heading(a,version.optString("title",uid)));
                    report.addView(MarkdownView.render(a,version.optString("body"),href->Links.open(a,href)));
                }
            }else drawDiff(result,writable && result.optBoolean("can_apply"));
        },error->{if(current(request)){report.removeAllViews();report.addView(Ui.body(a,error.getMessage()));}});
    }

    private void drawDiff(JSONObject diff,boolean editable) {
        String source=diff.optString("diff");
        if(source.isEmpty()){report.addView(Ui.small(a,a.getString(R.string.ni_no_diff)));return;}
        SpannableStringBuilder text=new SpannableStringBuilder();
        String file="";
        List<String> files=new ArrayList<>();
        List<Integer> indexes=new ArrayList<>();
        List<String> labels=new ArrayList<>();
        int block=0;
        boolean hunk=false, changing=false;
        for(String line:source.split("\n",-1)){
            int split=line.indexOf(" b/");
            if(line.startsWith("diff --git ") && split>=0){
                file=line.substring(split+3);block=0;hunk=changing=false;
                files.add(file);indexes.add(-1);labels.add(file);
            }else if(line.startsWith("@@")){hunk=true;changing=false;}
            boolean edit=hunk && (line.startsWith("+") || line.startsWith("-"));
            if(edit && !changing && !file.isEmpty()){
                files.add(file);indexes.add(block);labels.add(a.getString(R.string.ni_change_no,file,++block));
            }
            if(!line.startsWith("\\ No newline"))changing=edit;
            int start=text.length();text.append(line).append("\n");
            if(edit)text.setSpan(new ForegroundColorSpan(line.startsWith("+")?Ui.ok(a):Ui.danger(a)),start,text.length(),Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        if(editable && !files.isEmpty())button(controls,R.string.ni_apply,()->ActionSheet.pick(a,R.string.ni_apply,
                labels.toArray(new String[0]),i->confirm(R.string.ni_apply,labels.get(i),()->{
                    JSONObject body=new JSONObject();put(body,"from",diff.optString("from"));put(body,"to",diff.optString("to"));
                    put(body,"file",files.get(i));if(indexes.get(i)>=0)put(body,"change",indexes.get(i));
                    change(path+"/apply",body,"expected_hash",diff.optString("current_hash"));
                }))).setEnabled(!hasDraft());
        TextView view=Ui.body(a,text);
        view.setTypeface(Typeface.MONOSPACE);view.setTextIsSelectable(true);report.addView(view);
    }

    private void confirm(int label,String target,Runnable yes){
        new ArkDialogs.Platform(a).setTitle(label).setMessage(a.getString(R.string.ni_confirm_revision,uid,target))
                .setNegativeButton(R.string.cancel,null).setPositiveButton(label,(d,w)->yes.run()).show();
    }
    private static void put(JSONObject data,String key,Object value){
        try{data.put(key,value);}catch(org.json.JSONException e){throw new IllegalArgumentException(e);}
    }
    private boolean hasDraft() {
        return a instanceof EditorActivity && ((EditorActivity)a).hasDraft(uid);
    }

    private void change(String endpoint,JSONObject body,String key,Object value){
        if(a.session.isReadOnly())return;
        boolean editsText = endpoint.endsWith("/restore") || endpoint.endsWith("/apply");
        if(editsText && hasDraft()){a.toast(a.getString(R.string.ni_save_draft));return;}
        int request=++sequence;
        box.removeAllViews();box.addView(new ProgressBar(a));
        Async.run(a,()->client.post(endpoint,body.put(key,value)),ok->{
            if (editsText || !(a instanceof EditorActivity)) a.reload();
            if(current(request)){offset=0;from=to="";reload();}
        },error->{if(current(request)){a.toastError(error);reload();}});
    }
}
