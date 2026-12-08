/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** Combines the launch catalog with project-scoped choices, as the Web Run form does. */
final class LaunchCatalog {
    static final class Option {
        final String id, label;
        final boolean enabled;
        final JSONObject data;
        Option(String id,String label,boolean enabled,JSONObject data) {
            this.id=id; this.label=label; this.enabled=enabled; this.data=data==null?new JSONObject():data;
        }
        Option(String id,String label) { this(id,label,true,null); }
        public String toString() { return label; }
    }

    static String text(JSONObject o,String k) { return o==null || o.isNull(k) ? "" : o.optString(k); }
    static List<String> strings(JSONArray a) {
        List<String> items=new ArrayList<>();
        for(int i=0;a!=null && i<a.length();i++) {
            String s=a.optString(i);
            if(!s.isEmpty()) items.add(s);
        }
        return items;
    }
    static List<Option> worktrees(JSONObject result,String none,String busy,String dirty) {
        List<Option> items=new ArrayList<>();
        items.add(new Option("",none));
        for(JSONObject row:SessionThread.objects(result.optJSONArray("worktrees"))) {
            String path=text(row,"path");
            if(path.isEmpty() || !row.optBoolean("managed") || row.optBoolean("main")) continue;
            int n=row.optInt("active_count");
            String label=row.optString("branch",row.optString("name",path));
            if(!row.optBoolean("clean")) label+=" · "+String.format(dirty,row.optInt("dirty"));
            if(n>0) label+=" · "+String.format(busy,n);
            items.add(new Option(path,label,n==0,row));
        }
        return items;
    }
    static List<Option> accounts(JSONObject preset,String server,String unavailable) {
        List<Option> items=new ArrayList<>();
        for(JSONObject row:SessionThread.objects(preset.optJSONArray("account_options"))) {
            String id=text(row,"id");
            if(id.isEmpty()) continue;
            if(items.isEmpty()) items.add(new Option("server",server));
            boolean ready=row.optBoolean("ready");
            String label=row.optString("label",row.optString("name",id));
            items.add(new Option(id, ready ? label : label+" · "+unavailable,ready,row));
        }
        return items;
    }
    static final class Start {
        final String id,title,text;
        final boolean needsUnit,custom;
        Start(String id,String title,String text,boolean unit,boolean custom){this.id=id;this.title=title;this.text=text;needsUnit=unit;this.custom=custom;}
    }
    static Map<String,Start> starts(JSONObject builtins,JSONObject library,String lang,String free) {
        Map<String,Start> available=new LinkedHashMap<>(), ordered=new LinkedHashMap<>();
        for(JSONObject entry:SessionThread.objects(builtins.optJSONArray("entries"))) {
            JSONObject local=entry.optJSONObject(lang);
            if(local==null) continue;
            String id=text(entry,"id");
            available.put(id,new Start(id,text(local,"title"),text(local,"text"),entry.optBoolean("unit"),false));
        }
        for(String scope:new String[]{"personal","project"}) for(JSONObject entry:SessionThread.objects(library.optJSONArray(scope))) {
            String id=text(entry,"id"),title=text(entry,"title"),body=text(entry,"body");
            String head="zh".equals(lang) ? "任务（"+title+"）：" : "TASK ("+title+"):";
            if(!id.isEmpty()) available.put(id,new Start(id,title,head+"\n"+body,body.contains("{unit}"),true));
        }
        JSONArray pins=library.optJSONArray("pins");
        if(pins==null) pins=builtins.optJSONArray("pins");
        for(String id:strings(pins)) if(available.containsKey(id)) ordered.put(id,available.get(id));
        ordered.putAll(available);
        ordered.put("free",new Start("free",free,"",false,false));
        return ordered;
    }
    static String initialStart(Map<String,Start> options,String server,String task,String remembered) {
        if((server.equals("setup")||server.equals("device-setup"))&&options.containsKey(server))return server;
        if(!task.isEmpty()&&options.containsKey("continue"))return "continue";
        if(options.containsKey(remembered)&&!java.util.Arrays.asList("setup","device-setup","continue").contains(remembered))return remembered;
        return "free";
    }
    static JSONObject startBody(Start start,String project,String projectName,String user,String unit)throws JSONException {
        JSONObject body=new JSONObject().put("id",start.id);
        if(start.id.equals("free")) return body;
        java.util.regex.Pattern tokens=start.custom
                ? java.util.regex.Pattern.compile("\\{(project|unit|user)\\}")
                : java.util.regex.Pattern.compile("\\{\\{(project_id|project_name|unit)\\}\\}");
        java.util.regex.Matcher match=tokens.matcher(start.text);
        StringBuffer text=new StringBuffer();
        while(match.find()){
            String key=match.group(1), value;
            switch(key){
                case "project": value=project.isEmpty()?projectName:projectName+" ("+project+")";break;
                case "project_name": value=projectName;break;
                case "project_id": value=project;break;
                case "user": value=user;break;
                default: value=unit;
            }
            match.appendReplacement(text,java.util.regex.Matcher.quoteReplacement(value));
        }
        match.appendTail(text);
        return body.put("title",start.title).put("text",text.toString());
    }
    static List<Option> models(JSONObject preset,JSONObject account) {
        LinkedHashMap<String,Option> options=new LinkedHashMap<>();
        for(String id:strings(preset.optJSONArray("models"))) options.put(id,new Option(id,id));
        JSONObject caps=preset.optJSONObject("provider_capabilities");
        if(caps!=null) for(JSONObject row:SessionThread.objects(caps.optJSONArray("model_options"))) {
            String id=text(row,"id");
            if(!id.isEmpty())options.put(id,new Option(id,row.optString("label",id),true,row));
        }
        JSONObject models=account==null ? null : account.optJSONObject("models");
        if(models!=null) {
            List<JSONObject> listed=SessionThread.objects(models.optJSONArray("listed"));
            if(models.optBoolean("replace")&&!listed.isEmpty()){
                Map<String,Option> base=new LinkedHashMap<>(options);options.clear();
                for(JSONObject row:listed){String id=text(row,"id");if(!id.isEmpty())options.put(id,base.getOrDefault(id,new Option(id,row.optString("label",id),true,row)));}
            }
            for(String id:strings(models.optJSONArray("extra")))options.putIfAbsent(id,new Option(id,id));
        }
        return new ArrayList<>(options.values());
    }
}
