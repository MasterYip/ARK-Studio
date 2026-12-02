package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.SharedPreferences;
import android.text.InputType;
import android.view.View;
import android.view.ViewGroup;
import android.widget.*;
import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import com.masteryip.arkstudio.ui.Labels;
import java.io.InputStream;
import java.util.*;
import org.json.*;

final class SessionLaunch {
    private final SessionDialogs dialogs;
    private final BaseActivity a;
    private final String parentId, suggestedTask, requestId=UUID.randomUUID().toString();
    private final SharedPreferences remembered;
    private LinearLayout form, advanced;
    private AlertDialog dialog;
    private Picker platform,account,model,effort,access,tree,agent,start;
    private EditText customModel,prompt,title,cwd;
    private AutoCompleteTextView task;
    private Button advancedButton;
    private TextView preview,worktreeNote;
    private Map<String,LaunchCatalog.Start> templates;
    private final Map<String,String> taskTitles=new LinkedHashMap<>();
    private boolean selectedStart;
    private int taskRequest;
    private JSONObject facts,parent;
    private String s(int id){return a.getString(id);}

    SessionLaunch(SessionDialogs dialogs,String task,String parentId) {
        this.dialogs=dialogs;
        a=dialogs.a;
        suggestedTask=task;
        this.parentId=parentId;
        remembered=a.getSharedPreferences("session-launch-"+android.net.Uri.encode(a.session.serverUrl+"|"+a.session.user+"|"+a.session.projectId),0);
    }

    private JSONObject optional(String path) throws ApiException {
        try {return a.api.get(path);}
        catch(ApiException error){if(error.isSignedOut())throw error;return new JSONObject();}
    }

    void open() {
        if(a.session.isReadOnly() || "read".equals(a.session.projectAccess))return;
        a.call(() -> {
            JSONObject catalog=a.api.getFresh("/api/agent-sessions/presets");
            JSONObject gate=catalog.optJSONObject("launch");
            if(gate!=null && !gate.optBoolean("allowed",true))throw new ApiException(403,gate.optString("code"),gate.optString("message",s(R.string.sl_blocked)));
            if("ark-demo".equals(a.session.projectId))throw new ApiException(403,"DEMO_PROJECT",s(R.string.sl_demo));
            JSONObject boot=optional("/api/bootstrap").optJSONObject("project");
            if(boot!=null && boot.optBoolean("demo"))throw new ApiException(403,"DEMO_PROJECT",s(R.string.sl_demo));
            try(InputStream in=a.getAssets().open("session-start.json");Scanner reader=new Scanner(in,"UTF-8").useDelimiter("\\A")){
                catalog.put("builtins",new JSONObject(reader.next()));
            }
            catalog.put("trees",optional("/api/worktrees")).put("library",optional("/api/prompts"))
                    .put("units",optional("/api/units?limit=400&facets=0"))
                    .put("facts",optional("/api/agent-sessions/start?task="+ArkClient.enc(suggestedTask)));
            if(!parentId.isEmpty()) catalog.put("parent",optional("/api/agent-sessions/"+ArkClient.enc(parentId)).optJSONObject("session"));
            return catalog;
        },this::render);
    }

    private static LaunchCatalog.Option opt(String id,String label){return new LaunchCatalog.Option(id,label);}
    private static List<LaunchCatalog.Option> rows(JSONArray data,boolean requireAvailable) {
        List<LaunchCatalog.Option> list=new ArrayList<>();
        for(JSONObject row:SessionThread.objects(data)){
            String id=LaunchCatalog.text(row,"id");
            if(!id.isEmpty() && (!requireAvailable || row.optBoolean("available")))list.add(new LaunchCatalog.Option(id,row.optString("label",id),true,row));
        }
        return list;
    }

    private final class Picker {
        final LinearLayout host;
        final Button button;
        final int name;
        List<LaunchCatalog.Option> options=Collections.emptyList();
        LaunchCatalog.Option selected=opt("","");
        Runnable change=()->{};
        Picker(LinearLayout container,int name){
            this.name=name;
            host=Ui.column(a);container.addView(host);
            host.addView(Ui.small(a,s(name)));button=Ui.button(a,"",false,false);host.addView(button);
            button.setOnClickListener(v -> choose());
        }
        void reset(List<LaunchCatalog.Option> list,String... defaults){
            options=list;
            host.setVisibility(list.isEmpty()?View.GONE:View.VISIBLE);
            LaunchCatalog.Option first=null;
            for(LaunchCatalog.Option row:list) if(row.enabled){first=row;break;}
            selected=first==null?opt("",""):first;
            outer:for(String id:defaults) if(id!=null) for(LaunchCatalog.Option row:list)
                if(row.enabled && row.id.equals(id)){selected=row;break outer;}
            button.setText(selected.label);button.setEnabled(first!=null);
        }
        void choose(){
            ArrayAdapter<LaunchCatalog.Option> adapter=new ArrayAdapter<LaunchCatalog.Option>(a,android.R.layout.simple_list_item_single_choice,options){
                @Override public boolean areAllItemsEnabled(){return false;}
                @Override public boolean isEnabled(int pos){return getItem(pos).enabled;}
                @Override public View getView(int pos,View existing,ViewGroup parent){
                    View v=super.getView(pos,existing,parent);v.setEnabled(isEnabled(pos));v.setAlpha(isEnabled(pos)?1f:.5f);return v;
                }
            };
            new ArkDialogs.Platform(a).setTitle(name).setSingleChoiceItems(adapter,options.indexOf(selected),(d,i)->{
                if(!options.get(i).enabled)return;
                selected=options.get(i);button.setText(selected.label);d.dismiss();change.run();
            }).setNegativeButton(R.string.cancel,null).show();
        }
        String id(){return selected.id;}
    }

    private EditText input(LinearLayout container,int label,boolean multiline) {
        container.addView(Ui.small(a,s(label)));
        EditText value=Ui.input(a,s(label),InputType.TYPE_CLASS_TEXT|(multiline?InputType.TYPE_TEXT_FLAG_MULTI_LINE:0));
        if(multiline)value.setMinLines(2);else value.setSingleLine(true);
        container.addView(value);return value;
    }

    private void render(JSONObject catalog){
        List<LaunchCatalog.Option> providers=rows(catalog.optJSONArray("presets"),true);
        if(providers.isEmpty()){new ArkDialogs.Platform(a).setTitle(R.string.session_new).setMessage(R.string.sl_no_providers).setPositiveButton(android.R.string.ok,null).show();return;}
        List<String> order=Arrays.asList("claude","codex","gemini","antigravity","dsh","opencode","cursor","custom","shell","echo");
        providers.sort(Comparator.comparing((LaunchCatalog.Option p)->p.data.optBoolean("demo"))
                .thenComparing(p->"unauthenticated".equals(p.data.optString("provider_status")))
                .thenComparingInt(p->{int rank=order.indexOf(p.id);return rank<0?order.indexOf("custom"):rank;}));
        JSONObject library=catalog.optJSONObject("library");
        String language="zh".equals(a.getResources().getConfiguration().getLocales().get(0).getLanguage())?"zh":"en";
        templates=LaunchCatalog.starts(catalog.optJSONObject("builtins"),library,language,s(R.string.sl_free));
        facts=catalog.optJSONObject("facts");parent=catalog.optJSONObject("parent");
        form=Ui.column(a);form.setFocusableInTouchMode(true);
        platform=new Picker(form,R.string.session_provider);account=new Picker(form,R.string.sl_account);
        model=new Picker(form,R.string.sw_model_name);
        customModel=Ui.input(a,s(R.string.sl_custom),InputType.TYPE_CLASS_TEXT);
        customModel.setSingleLine(true);form.addView(customModel);
        effort=new Picker(form,R.string.sw_effort);access=new Picker(form,R.string.sw_access);
        form.addView(Ui.small(a,s(R.string.sl_task)));
        task=Ui.autoCompleteInput(a,s(R.string.sl_task));task.setSingleLine(true);form.addView(task);
        for(JSONObject unit:SessionThread.objects(catalog.optJSONObject("units").optJSONArray("items"))) {
            String uid=unit.optString("uid");
            if(!uid.isEmpty() && !unit.optBoolean("archived") && !"agent".equals(unit.optString("type"))) taskTitles.put(uid,unit.optString("title"));
        }
        List<String> suggestions=new ArrayList<>();
        for(Map.Entry<String,String> item:taskTitles.entrySet())suggestions.add(item.getKey()+" · "+item.getValue());
        task.setAdapter(new ArrayAdapter<>(a,android.R.layout.simple_dropdown_item_1line,suggestions));task.setThreshold(1);
        task.setText(suggestedTask.isEmpty()?LaunchCatalog.text(parent,"task_ref"):suggestedTask,false);
        start=new Picker(form,R.string.sl_start);
        preview=Ui.small(a,"");form.addView(preview);
        prompt=input(form,R.string.sl_message,true);
        advancedButton=Ui.button(a,s(R.string.sl_advanced),false,false);form.addView(advancedButton);
        advanced=Ui.column(a);form.addView(advanced);advanced.setVisibility(View.GONE);
        advancedButton.setOnClickListener(v->advanced.setVisibility(advanced.getVisibility()==View.VISIBLE?View.GONE:View.VISIBLE));
        title=input(advanced,R.string.sl_title,false);title.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(160)});
        if(parent!=null)title.setText(a.getString(R.string.sl_child_title,SessionDialogs.title(parent)));
        tree=new Picker(advanced,R.string.sl_tree);
        worktreeNote=Ui.small(a,"");advanced.addView(worktreeNote);
        cwd=input(advanced,R.string.sl_cwd,false);
        String parentCwd=LaunchCatalog.text(parent,"cwd");if(!".".equals(parentCwd))cwd.setText(parentCwd);
        agent=new Picker(advanced,R.string.sl_agent);
        tree.reset(LaunchCatalog.worktrees(catalog.optJSONObject("trees"),s(R.string.sl_private),s(R.string.sl_busy),s(R.string.sl_dirty)),remembered.getString("worktree",""));
        platform.reset(providers,LaunchCatalog.text(parent,"platform").isEmpty()?null:parent.optString("platform"),remembered.getString("platform",""));
        platform.change=this::providerChanged;
        account.change=()->models("");
        tree.change=this::treeChanged;
        model.change=()->modelChanged("");
        start.change=()->{selectedStart=true;updateStart();};
        task.setOnItemClickListener((l,v,i,id)->refreshFacts());
        task.setOnFocusChangeListener((v,focus)->{if(!focus)refreshFacts();});
        providerChanged();treeChanged();updateStart();
        dialog=new ArkDialogs.Platform(a).setTitle(R.string.session_new).setView(form).setNegativeButton(R.string.cancel,null)
                .setPositiveButton(R.string.sl_launch,null).show();
        dialog.getButton(-1).setOnClickListener(v->submit());
    }

    private String taskId(){return task.getText().toString().split(" · ",2)[0].trim().toUpperCase(Locale.ROOT);}
    private void refreshFacts(){
        int revision=++taskRequest;String uid=taskId();
        Async.run(a,()->optional("/api/agent-sessions/start?task="+ArkClient.enc(uid)),res->{
            if(revision==taskRequest && dialog!=null && dialog.isShowing()){facts=res;updateStart();}
        },e->{if(e.isSignedOut())a.toastError(e);});
    }
    private void updateStart(){
        String selected=selectedStart?start.id():LaunchCatalog.initialStart(templates,LaunchCatalog.text(facts,"mode"),taskId(),remembered.getString("start",""));
        List<LaunchCatalog.Option> options=new ArrayList<>();for(LaunchCatalog.Start row:templates.values())options.add(opt(row.id,row.title));
        start.reset(options,selected);
        LaunchCatalog.Start selectedTemplate=templates.get(start.id());
        if(selectedTemplate.needsUnit&&taskId().isEmpty())preview.setText(R.string.sl_need_unit);
        else if(start.id().equals(LaunchCatalog.text(facts,"mode")))preview.setText(LaunchCatalog.text(facts,"summary"));
        else if(start.id().equals("free"))preview.setText(R.string.sl_free_hint);
        else {
            try {
                String summary=startBody(selectedTemplate,taskId()).optString("text").trim();
                if(selectedTemplate.custom && summary.indexOf('\n')>=0)summary=summary.substring(summary.indexOf('\n')+1).trim();
                preview.setText(summary.length()>180?summary.substring(0,180)+"…":summary);
            } catch(JSONException invalid) {preview.setText("");}
        }
    }

    private void providerChanged(){
        JSONObject p=platform.selected.data;
        boolean same=platform.id().equals(remembered.getString("platform",""));
        account.reset(LaunchCatalog.accounts(p,s(R.string.sl_server),s(R.string.sl_unavailable)),same?remembered.getString("account",""):null,p.optString("default_account"),"server");
        List<LaunchCatalog.Option> modes=new ArrayList<>();
        JSONArray permissions=p.optJSONArray("permission_modes");if(permissions==null)permissions=p.optJSONArray("access_modes");
        for(String key:Arrays.asList("read_only","full_access"))
            if(permissions==null || LaunchCatalog.strings(permissions).contains(key))modes.add(opt(key,Labels.of(a,key)));
        if(modes.isEmpty())modes.add(opt("read_only",Labels.of(a,"read_only")));
        access.reset(modes,remembered.getString("access","read_only"),"read_only");
        String parentModel=platform.id().equals(LaunchCatalog.text(parent,"platform"))?LaunchCatalog.text(parent,"model"):"";
        models(!parentModel.isEmpty()?parentModel:same?remembered.getString("model",""):"");agents();
    }

    private void models(String wanted){
        List<LaunchCatalog.Option> list=LaunchCatalog.models(platform.selected.data,account.selected.data);
        list.add(0,opt("",s(R.string.sw_default)));list.add(opt("__custom",s(R.string.sl_custom)));
        boolean known=false;for(LaunchCatalog.Option row:list)if(row.id.equals(wanted))known=true;
        model.reset(list,known?wanted:"__custom");customModel.setText(known?"":wanted);
        modelChanged(platform.id().equals(remembered.getString("platform",""))?remembered.getString("effort",""):"");
    }
    private void modelChanged(String wanted){
        customModel.setVisibility("__custom".equals(model.id())?View.VISIBLE:View.GONE);
        List<LaunchCatalog.Option> choices=new ArrayList<>();
        JSONArray available=model.selected.data.optJSONArray("efforts");
        if(available==null || available.length()==0)available=platform.selected.data.optJSONArray("efforts");
        if(available!=null&&available.length()>0){choices.add(opt("",s(R.string.sw_default))); for(String e:LaunchCatalog.strings(available))choices.add(opt(e,e));}
        effort.reset(choices,wanted);
    }

    private void treeChanged(){
        boolean privateDir=tree.id().isEmpty();cwd.setEnabled(privateDir);
        worktreeNote.setText(privateDir?s(R.string.sl_private_hint):tree.id());agents();
    }
    private void agents(){
        List<LaunchCatalog.Option> options=new ArrayList<>();
        for(LaunchCatalog.Option row:rows(platform.selected.data.optJSONArray("agent_options"),false))
            if(!"project".equals(row.data.optString("scope"))||!tree.id().isEmpty())options.add(row);
        if(!options.isEmpty())options.add(0,opt("",s(R.string.sw_default)));
        agent.reset(options,platform.id().equals(remembered.getString("platform",""))?remembered.getString("agent",""):"");
    }

    private JSONObject startBody(LaunchCatalog.Start start,String uid)throws JSONException {
        return LaunchCatalog.startBody(start,a.session.projectId,a.session.projectName,a.session.user,
                uid.isEmpty()?s(R.string.sl_unit_hint):uid);
    }

    private void submit(){
        String uid=taskId(), modelName="__custom".equals(model.id())?customModel.getText().toString().trim():model.id();
        if("__custom".equals(model.id()) && modelName.isEmpty()){customModel.setError(s(R.string.sl_required));return;}
        LaunchCatalog.Start begin=templates.get(start.id());
        if(begin.needsUnit&&uid.isEmpty()){task.setError(s(R.string.sl_need_unit));return;}
        String message=prompt.getText().toString().trim(), sessionTitle=title.getText().toString().trim();
        if(sessionTitle.isEmpty()){
            sessionTitle=taskTitles.getOrDefault(uid,message.split("\n",2)[0]);
            if(sessionTitle.length()>60)sessionTitle=sessionTitle.substring(0,60);
        }
        JSONObject body;
        try {
            body=new JSONObject().put("platform",platform.id()).put("task",uid).put("parent_id",parentId)
                .put("title",sessionTitle).put("model",modelName).put("effort",effort.id()).put("access_mode",access.id())
                .put("worktree",tree.id()).put("cwd",tree.id().isEmpty()?cwd.getText().toString().trim():"")
                .put("agent",agent.id()).put("model_account",account.id()).put("prompt",message)
                .put("start",startBody(begin,uid))
                .put("client_request_id",requestId);
        }catch(JSONException invalid){a.toast(invalid.getMessage());return;}
        Button save=dialog.getButton(-1);save.setEnabled(false);
        Async.run(a,()->{
            if(!uid.isEmpty()&&!taskTitles.containsKey(uid))a.api.getFresh("/api/units/"+ArkClient.enc(uid));
            return a.api.post("/api/agent-sessions",body);
        },result->{
            SharedPreferences.Editor pref=remembered.edit();
            for(String key:new String[]{"platform","model","effort","worktree","agent"})pref.putString(key,body.optString(key));
            pref.putString("account",body.optString("model_account")).putString("access",body.optString("access_mode")).putString("start",begin.id).apply();
            dialog.dismiss();dialogs.open(result.optJSONObject("session"));
        },error->{save.setEnabled(true);a.toastError(error);});
    }
}
