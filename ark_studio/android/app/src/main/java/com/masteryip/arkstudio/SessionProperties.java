/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Dialog;
import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import com.masteryip.arkstudio.ui.Images;
import android.widget.Button;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONObject;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/** Phone session properties. All file and session reads use the signed-in project's client. */
final class SessionProperties {
    private final RunActivity a;
    private final JSONObject run, transcript;
    private final String path;
    private final SessionDialogs dialogs;
    private final SessionControls controls;
    private Dialog dialog;
    private LinearLayout tabs, body;
    private ScrollView scroll;
    private int generation;
    private static final int[] TABS = { R.string.run_overview, R.string.run_subagents,
            R.string.run_background, R.string.run_session_media, R.string.run_documents, R.string.run_outputs };

    SessionProperties(RunActivity activity, JSONObject session, JSONObject thread, SessionControls controls) {
        this.controls=controls;
        a = activity;
        run = session;
        transcript = thread;
        dialogs = new SessionDialogs(a);
        path = "/api/agent-sessions/" + ArkClient.enc(session.optString("id"));
    }

    void show() {
        LinearLayout panel = Ui.column(a);
        HorizontalScrollView horizontal = new HorizontalScrollView(a);
        horizontal.setHorizontalScrollBarEnabled(false);
        tabs = Ui.row(a);
        horizontal.addView(tabs);
        LinearLayout identity=Ui.row(a);
        identity.addView(Ui.oneLine(Ui.label(a,SessionDialogs.title(run),16,Ui.text(a),true)),Ui.lp(0,Ui.WRAP,1));
        String status=com.masteryip.arkstudio.model.Transcript.shownStatus(run);
        identity.addView(Ui.chip(a,RunActivity.statusLabel(a,status),Ui.statusColor(a,status),Ui.statusSoft(a,status)));
        panel.addView(identity);
        panel.addView(horizontal);
        scroll = new ScrollView(a);
        body = Ui.column(a);
        body.setPadding(Ui.dp(a,12), Ui.dp(a,4), Ui.dp(a,12), Ui.dp(a,12));
        scroll.addView(body);
        panel.addView(scroll,Ui.lp(Ui.MATCH,0,1));
        WorkspaceSheet sheet=new WorkspaceSheet(a,R.string.sw_props);
        sheet.body.addView(panel,Ui.lp(Ui.MATCH,(int)(a.getResources().getDisplayMetrics().heightPixels*.75f)));
        dialog=sheet;
        sheet.show();
        select(TABS[0]);
    }

    private void select(int section) {
        generation++;
        tabs.removeAllViews();
        for (int id : TABS) {
            Button tab = Ui.segment(a, a.getString(id), id == section);
            tab.setOnClickListener(v -> select(id));
            tabs.addView(tab);
        }
        body.removeAllViews();
        scroll.scrollTo(0,0);
        if (section == R.string.run_overview) overview();
        else if (section == R.string.run_subagents) subagents();
        else if (section == R.string.run_background) background();
        else if (section == R.string.run_outputs) artifacts();
        else files(section);
    }

    private void request(String url, java.util.function.Consumer<JSONObject> display) {
        int version = generation;
        TextView progress = Ui.small(a,a.getString(R.string.loading));
        body.addView(progress);
        Async.run(a, Async.get(a.api, url), data -> {
            if (!dialog.isShowing() || version != generation) return;
            body.removeView(progress);
            display.accept(data);
        }, error -> {
            if (!dialog.isShowing() || version != generation) return;
            progress.setText(error.getMessage());
            action(a.getString(R.string.retry), () -> {
                body.removeView(progress);
                request(url,display);
            }, true);
        });
    }

    private void heading(int label) { body.addView(Ui.heading(a,a.getString(label))); }
    private void line(String value) {
        TextView text = Ui.body(a,value);
        text.setTextIsSelectable(true);
        body.addView(text);
    }
    private void fact(int label, JSONObject item, String... keys) {
        String value = SessionJobs.text(item, keys);
        if (!value.isEmpty()) field(a.getString(label),value);
    }

    private void field(int label,Object value) { field(a.getString(label),String.valueOf(value)); }
    private void field(String label,String value) {
        LinearLayout row=Ui.row(a);
        TextView name=Ui.small(a,label);
        TextView detail=Ui.body(a,value);
        detail.setTextIsSelectable(true);
        row.addView(name,Ui.lp(0,Ui.WRAP,.38f));
        row.addView(detail,Ui.lp(0,Ui.WRAP,.62f));
        row.setPadding(0,Ui.dp(a,4),0,Ui.dp(a,4));
        body.addView(row);
    }
    private void action(String title, Runnable run, boolean once) {
        Button b = Ui.button(a, title, false, false);
        b.setOnClickListener(v -> {
            if (once) body.removeView(b);
            run.run();
        });
        body.addView(b, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void overview() {
        activity();
        String task=SessionJobs.text(run,"task_ref");
        heading(R.string.task);
        if (task.isEmpty()) line(a.getString(R.string.sp_no_task));
        else {
            Button link=Ui.button(a,task,false,false);
            link.setOnClickListener(Async.startClick(a, NodeActivity.intent(a,task)));
            body.addView(link);
            Async.run(a,Async.get(a.api, "/api/units/"+ArkClient.enc(task)),data -> {
                JSONObject record=data.optJSONObject("unit");
                if (record!=null && link.isAttachedToWindow()) link.setText(task+" · "+Labels.of(a,record.optString("status"))+"\n"+record.optString("title"));
            }, Async.ignoreErr());
        }
        heading(R.string.sp_progress);
        field(R.string.run_created,valueOrDash(run,"created_at"));
        field(R.string.run_started,valueOrDash(run,"started_at"));
        field(R.string.run_ended,valueOrDash(run,"ended_at"));
        heading(R.string.run_status);
        String shownStatus=com.masteryip.arkstudio.model.Transcript.shownStatus(run);
        field(R.string.run_status,RunActivity.statusLabel(a,shownStatus));
        JSONObject busy=run.optJSONObject("busy");
        String activity=busy==null?"":SessionJobs.text(busy,"reason","summary","label");
        if(activity.isEmpty()) activity=RunActivity.statusLabel(a,shownStatus);
        if("errored".equals(shownStatus) && !SessionJobs.text(run,"error").isEmpty()) activity=run.optString("error");
        field(R.string.sp_activity,activity);
        long start=com.masteryip.arkstudio.ui.Fmt.parseIso(SessionJobs.text(run,"started_at","created_at"));
        long end=com.masteryip.arkstudio.ui.Fmt.parseIso(SessionJobs.text(run,"ended_at"));
        field(R.string.sp_duration,start==0 ? "—" : android.text.format.DateUtils.formatElapsedTime(Math.max(0,((end>0?end:System.currentTimeMillis())-start)/1000)));
        field(R.string.sp_last,valueOrDash(run,"last_activity_at"));
        JSONObject usage=transcript==null?null:transcript.optJSONObject("usage");
        field(R.string.sp_tokens,usage==null ? "—" : (usage.optBoolean("estimated")?"≈":"")+usage.optLong("total_tokens"));
        field(R.string.sp_exit,valueOrDash(run,"exit_code"));
        JSONObject counts=run.optJSONObject("counts");
        for(String stream:new String[]{"stdout","stderr"})field(stream,a.getString(R.string.sp_format_lines,counts==null?0:counts.optInt(stream)));
        if(run.optInt("pid")>0)field("PID",run.optString("pid"));
        heading(R.string.sp_provider);
        field(R.string.run_session_id,valueOrDash(run,"id"));
        field(R.string.sp_provider,valueOrDash(run,"platform_label","platform"));
        fact(R.string.sw_model_name,run,"model"); fact(R.string.run_effort,run,"effort");
        String mode=SessionJobs.text(run,"permission_mode","access_mode");
        field(R.string.sw_access,Labels.of(a,mode.isEmpty()?"read_only":mode));
        field(R.string.sp_turn,"#"+Math.max(1,run.optInt("turn")));
        JSONObject capabilities=run.optJSONObject("capabilities");
        boolean supported=capabilities!=null && capabilities.optBoolean("supports_approval");
        field(R.string.sp_approvals,a.getString(supported?R.string.sp_supported:R.string.sp_unsupported));
        fact(R.string.ext_agents,run,"agent");
        field(R.string.sp_project,valueOrDash(run.optJSONObject("project"),"name"));
        field(R.string.sp_workspace,valueOrDash(run,"cwd"));
        fact(R.string.run_parent,run,"parent_id");fact(R.string.run_kind,run,"relation");
        permissions(supported);
        String side=SessionJobs.text(run,"side_chat_of");
        if(!side.isEmpty()) action(a.getString(R.string.run_parent)+" · "+side,Async.start(a, RunActivity.intent(a,side,side)),false);
        JSONObject worktree = run.optJSONObject("worktree");
        if(worktree!=null) {
            heading(R.string.run_worktree);
            field(R.string.run_branch,valueOrDash(worktree,"branch"));field(R.string.run_directory,valueOrDash(worktree,"path"));
            fact(R.string.sp_base,worktree,"base");fact(R.string.sp_head,worktree,"head");
            int dirty=worktree.optInt("dirty");
            String state=worktree.optInt("active_count")>1?a.getString(R.string.sp_shared)
                    :dirty>0?a.getString(R.string.sp_dirty)+" · "+dirty:a.getString(R.string.sp_clean);
            field(R.string.sp_state,state);
            if(worktree.optInt("active_count")>0)fact(R.string.sp_sessions,worktree,"active_count");
            fact(R.string.sp_repository,worktree.optJSONObject("repository"),"root");
            if(!SessionJobs.text(worktree,"path").isEmpty())action(a.getString(R.string.run_copy_path),() -> a.copyText(worktree.optString("path")),false);
        }
        heading(R.string.run_usage);
        if (usage==null) line(a.getString(R.string.run_usage_pending));
        else {
            field(R.string.run_total_tokens,(usage.optBoolean("estimated")?"≈":"")+usage.optLong("total_tokens"));
            field(R.string.run_input_tokens,usage.optLong("input_tokens"));field(R.string.run_output_tokens,usage.optLong("output_tokens"));
            if(usage.optLong("reasoning_tokens")>0)fact(R.string.run_reasoning_tokens,usage,"reasoning_tokens");
            if(usage.optLong("cache_read_input_tokens")>0 || usage.optLong("cached_input_tokens")>0)
                fact(R.string.run_cached_tokens,usage,"cache_read_input_tokens","cached_input_tokens");
            line(a.getString(usage.optBoolean("estimated") ? R.string.run_usage_estimated : R.string.run_usage_reported));
            if(!usage.optBoolean("estimated"))field(R.string.sp_events,usage.optInt("reported_events"));
        }
        heading(R.string.run_initial_prompt);
        String initial=SessionJobs.text(run,"prompt");
        if(initial.isEmpty() && transcript!=null)for(JSONObject item:SessionThread.objects(transcript.optJSONArray("items"))) {
            if("user".equals(item.optString("role"))){initial=SessionJobs.text(item,"text");break;}
        }
        final String prompt=initial;
        if(prompt.isEmpty())line(a.getString(R.string.sp_no_prompt));
        else {
            action(a.getString(R.string.sp_prompts),() -> dialogs.message(a.getString(R.string.run_initial_prompt),prompt),false);
            action(a.getString(android.R.string.copy),() -> a.copyText(prompt),false);
        }
        fact(R.string.run_command,run,"command_preview");
        heading(R.string.run_readonly_access);
        line(a.getString("full_access".equals(mode)?R.string.sp_sandbox_full:"plan".equals(mode)?R.string.sp_sandbox_plan
                :"ask".equals(mode)||"accept_edits".equals(mode)?R.string.sp_sandbox_ask:R.string.sp_sandbox_read));
        JSONObject context=run.optJSONObject("context");
        if(context!=null) action(a.getString(R.string.run_context),() -> {
            JSONObject api=context.optJSONObject("api");
            String base=api==null ? "/api/task-agent/v1" : api.optString("base","/api/task-agent/v1");
            String detail=a.getString(R.string.sp_api)+" · "+base+"\n"
                    +a.getString(R.string.sp_snapshot)+" · workspace/ark-context.json\n"
                    +a.getString(R.string.sp_contract)+" · workspace/ARK-TASK.md";
            new ArkDialogs.Platform(a).setTitle(R.string.run_context).setMessage(detail)
                    .setPositiveButton(android.R.string.ok,null)
                    .setNeutralButton(R.string.sp_reveal,(d,w) -> {
                        String token=SessionJobs.text(run,"read_token");
                        if(token.isEmpty()) a.toast(a.getString(R.string.sp_no_token));
                        else new ArkDialogs.Platform(a).setTitle(R.string.sp_reveal).setMessage(token)
                                .setPositiveButton(android.R.string.ok,null)
                                .setNeutralButton(android.R.string.copy,(unused,button) -> a.copyText(token)).show();
                    }).show();
        },false);
    }

    private static String valueOrDash(JSONObject object,String... keys){
        String value=SessionJobs.text(object,keys);return value.isEmpty()?"—":value;
    }

    private void activity() {
        List<JSONObject> items=SessionThread.objects(transcript==null?null:transcript.optJSONArray("items"));
        int commands=0,edits=0,searches=0,reads=0,other=0,errors=0;
        Set<String> files=new java.util.LinkedHashSet<>();
        for(JSONObject item:items){
            if("error".equals(item.optString("type")))errors++;
            if(!"tool".equals(item.optString("type")))continue;
            switch(Transcript.toolKind(item)){
                case "command":commands++;break;
                case "edit":edits++;files.addAll(Transcript.toolPaths(item));break;
                case "search":searches++;break;
                case "read":reads++;break;
                default:other++;
            }
        }
        heading(R.string.sp_activity);
        field(R.string.sp_commands,commands);field(R.string.sp_edits,files.isEmpty()?edits:files.size());
        field(R.string.sp_searches,searches);field(R.string.sp_reads,reads);
        if(other>0)field(R.string.sp_other,other);
        if(errors>0)field(R.string.sp_errors,errors);
        if(!files.isEmpty()){
            heading(R.string.sp_edits);
            int shown=0;
            for(String file:files){if(shown++==12)break;line(file);}
        }
        heading(R.string.sp_sources);
        if(controls.count()==0)line(a.getString(R.string.sp_no_sources));
        else for(int i=0;i<controls.count();i++)line(controls.attachmentLabel(i));
    }

    private void permissions(boolean supported) {
        JSONArray history=run.optJSONArray("permission_history");
        if(history!=null && history.length()>0){
            heading(R.string.sp_last_turn);
            for(int i=Math.max(0,history.length()-8);i<history.length();i++){
                JSONObject entry=history.optJSONObject(i);
                if(entry!=null)line("#"+entry.optString("turn","?")+" · "+Labels.of(a,entry.optString("mode"))+" · "
                        +SessionJobs.text(entry,"source")+" · "+SessionJobs.text(entry,"at"));
            }
        }
        heading(R.string.sp_approvals);
        JSONObject approvals=run.optJSONObject("approvals");
        List<JSONObject> entries=SessionThread.objects(approvals==null?null:approvals.optJSONArray("items"));
        List<JSONObject> rules=SessionThread.objects(approvals==null?null:approvals.optJSONArray("rules"));
        if(!supported && entries.isEmpty()){line(a.getString(R.string.sp_unsupported));return;}
        int pending=0;for(JSONObject row:entries)if("pending".equals(row.optString("status")))pending++;
        field(R.string.sp_approvals,a.getString(supported?R.string.sp_supported:R.string.sp_unsupported));
        field(R.string.sp_protocol,approvals==null?"ark-permission-v1":approvals.optString("protocol","ark-permission-v1"));
        field(R.string.sp_pending,pending);field(R.string.sp_always,rules.size());
        if(entries.isEmpty())line(a.getString(R.string.sp_no_records));
        for(int n=entries.size()-1;n>=Math.max(0,entries.size()-6);n--){
            JSONObject row=entries.get(n);line(SessionJobs.text(row,"title","description","tool","kind","id")+" · "+Labels.of(a,row.optString("status")));
        }
        for(JSONObject rule:rules)line(SessionJobs.text(rule,"kind")+" · "+SessionJobs.text(rule,"tool"));
        action(a.getString(R.string.run_permission_history),() -> controls.approvals(run),false);
    }

    private void subagents() {
        final List<SessionDialogs.SubagentRow> rows = new java.util.ArrayList<>();
        com.masteryip.arkstudio.model.SessionActivityModel.Summary summary =
                com.masteryip.arkstudio.model.SessionActivityModel.summarize(transcript, run, null);
        for (com.masteryip.arkstudio.model.SessionActivityModel.Entry entry : summary.subagents) {
            if (entry.itemId.isEmpty()) continue;
            String label = entry.label.isEmpty() ? entry.itemId : entry.label;
            rows.add(new SessionDialogs.SubagentRow(
                    label,
                    entry.status,
                    Labels.of(a, entry.status),
                    () -> {
                        dialog.dismiss();
                        a.selectAgent(entry.itemId);
                    }));
        }
        request("/api/agent-sessions", data -> {
            List<JSONObject> all = SessionThread.objects(data.optJSONArray("sessions"));
            java.util.Map<String, JSONObject> byId = new java.util.HashMap<>();
            for (JSONObject entry : all) byId.put(entry.optString("id"), entry);
            String id = run.optString("id"), parent = run.optString("parent_id");
            JSONObject ancestor = byId.get(parent);
            if (ancestor != null) {
                String pStatus = ancestor.optString("status", "");
                LinearLayout parentRow = Ui.compactPickerRow(
                        a,
                        a.getString(R.string.run_parent) + " · " + SessionDialogs.title(ancestor),
                        null,
                        Labels.of(a, pStatus),
                        Ui.statusColor(a, pStatus),
                        Ui.statusColor(a, pStatus),
                        Ui.statusSoft(a, pStatus),
                        false,
                        false,
                        true);
                parentRow.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 10));
                Ui.clickable(parentRow, v -> dialogs.open(ancestor));
                body.addView(parentRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
            }
            for (JSONObject entry : all) {
                String next = entry.optString("parent_id");
                Set<String> visited = new HashSet<>();
                while (byId.containsKey(next) && !id.equals(next) && visited.add(next))
                    next = byId.get(next).optString("parent_id");
                if (id.equals(next) && !id.equals(entry.optString("id"))) {
                    String st = entry.optString("status", "");
                    rows.add(new SessionDialogs.SubagentRow(
                            SessionDialogs.title(entry),
                            st,
                            Labels.of(a, st),
                            () -> dialogs.open(entry)));
                }
            }
            List<SessionDialogs.SubagentRow> sorted =
                    com.masteryip.arkstudio.model.SessionActivityModel.sortByStatus(rows, r -> r.status);
            if (sorted.isEmpty()) {
                if (body.getChildCount() == 0) line(a.getString(R.string.run_no_items));
            } else {
                LinearLayout card = Ui.column(a);
                card.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 12));
                for (int i = 0; i < sorted.size(); i++) {
                    SessionDialogs.SubagentRow r = sorted.get(i);
                    int rank = com.masteryip.arkstudio.model.SessionActivityModel.statusSortRank(r.status);
                    int fg = Ui.statusColor(a, r.status);
                    int bg = Ui.statusSoft(a, r.status);
                    LinearLayout rowView = Ui.compactPickerRow(
                            a, r.label, null, r.statusLabel, fg, fg, bg, rank == 0, rank >= 4, true);
                    Ui.clickable(rowView, v -> {
                        if (r.open != null) r.open.run();
                    });
                    card.addView(rowView, Ui.lp(Ui.MATCH, Ui.WRAP));
                    if (i < sorted.size() - 1) card.addView(Ui.divider(a));
                }
                body.addView(card, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
            }
            if (!a.session.isReadOnly()) {
                action(a.getString(R.string.sp_child),
                        () -> dialogs.launch(SessionJobs.text(run, "task_ref"), run.optString("id")),
                        false);
            }
        });
    }

    private void background() {
        List<SessionJobs> jobs = SessionJobs.background(transcript, Transcript.isActive(run));
        for (SessionJobs job : jobs) {
            action(job.title + " · " + Labels.of(a,job.status),
                    () -> dialogs.message(job.title,job.id + "\n" + job.detail),false);
        }
        if (jobs.isEmpty()) line(a.getString(R.string.run_no_items));
        JSONObject busy = run.optJSONObject("busy");
        if (busy != null && (busy.optInt("background") > 0 || busy.optInt("subagents") > 0)
                && !a.session.isReadOnly()) {
            action(a.getString(R.string.run_stop_background), () -> dialogs.confirm(R.string.run_stop_background,
                    SessionDialogs.title(run), () -> a.call(com.masteryip.arkstudio.ui.Async.postKv(a.api,
                            path + "/steer", "text", a.getString(R.string.run_stop_background_prompt)), ok -> {
                        dialog.dismiss();
                        a.reload();
                    })),false);
        }
    }

    private void files(int section) {
        boolean media = section == R.string.run_session_media;
        action(a.getString(R.string.run_rescan), () -> select(section), false);
        request(path + "/media", data -> {
            List<JSONObject> files = SessionThread.objects(data.optJSONArray(media ? "media" : "documents"));
            if (files.isEmpty()) line(a.getString(R.string.run_no_items));
            for (JSONObject file : files) {
                String relative = SessionJobs.text(file,"path");
                if (relative.isEmpty()) continue;
                String name = file.optString("name",relative);
                LinearLayout row = Ui.column(a);
                row.setPadding(0,Ui.dp(a,6),0,Ui.dp(a,6));
                if (media && "image".equals(file.optString("kind"))) {
                    ImageView thumb=new ImageView(a);
                    thumb.setContentDescription(name);
                    thumb.setScaleType(ImageView.ScaleType.FIT_CENTER);
                    thumb.setBackground(Ui.rounded(Ui.codeBg(a),0,a,6));
                    row.addView(thumb,Ui.lp(Ui.dp(a,170),Ui.dp(a,104)));
                    Images.load(a,a.api,a.session,a.api.url(path+"/artifacts/download?path="+ArkClient.enc(relative)),400,thumb);
                }
                LinearLayout meta=Ui.row(a);
                meta.addView(Ui.oneLine(Ui.label(a,name,14,Ui.text(a),false)),Ui.lp(0,Ui.WRAP,1));
                meta.addView(Ui.small(a,android.text.format.Formatter.formatShortFileSize(a,file.optLong("size"))));
                row.addView(meta);
                if (!relative.equals(name)) row.addView(Ui.small(a,relative));
                Ui.clickable(row,v -> openFile(file,relative,name,media));
                body.addView(row);
                body.addView(Ui.divider(a));
            }
            if (data.optBoolean("truncated")) line(a.getString(R.string.run_scan_limit));
        });
    }

    private void openFile(JSONObject file, String relative, String name, boolean media) {
        String mime = file.optString("mime","");
        String kind = mime.split("/",2)[0];
        String download = path + "/artifacts/download?path=" + ArkClient.enc(relative);
        List<SessionDialogs.Choice> choices = new java.util.ArrayList<>();
        choices.add(new SessionDialogs.Choice(name, () -> {
            if (media && ("image".equals(kind) || "video".equals(kind) || "audio".equals(kind)))
                a.startActivity(MediaActivity.intent(a,a.api.url(download),name,kind));
            else if ("application/pdf".equals(mime) || name.toLowerCase(java.util.Locale.ROOT).endsWith(".pdf"))
                a.startActivity(AttachmentActivity.intent(a,download,name));
            else a.startActivity(WorkspaceFilesActivity.forRun(a,run.optString("id")).putExtra("path",relative)
                    .putExtra("preview",true));
        }));
        choices.add(dialogs.choice(R.string.run_save_copy, () -> a.saveSessionFile(download,name)));
        dialogs.choices(media ? R.string.run_session_media : R.string.run_documents,choices,false);
    }

    private void artifacts() {
        action(a.getString(R.string.run_stored_files),
                com.masteryip.arkstudio.ui.Async.start(a, WorkspaceFilesActivity.forRun(a,run.optString("id"))),false);
        String task = SessionJobs.text(run,"task_ref");
        if (task.isEmpty()) return;
        heading(R.string.run_linked_outputs);
        request("/api/units/" + ArkClient.enc(task), data -> {
            JSONObject unit = data.optJSONObject("unit");
            if (unit == null) unit = data;
            Set<String> seen = new HashSet<>();
            for (String direction : new String[]{"links_out","links_in"}) {
                for (JSONObject link : SessionThread.objects(unit.optJSONArray(direction))) {
                    JSONObject other = link.optJSONObject("links_out".equals(direction) ? "target" : "source");
                    if (other == null || !("artifact".equals(other.optString("type")) || "resource".equals(other.optString("type")))) continue;
                    String uid = other.optString("uid");
                    if (!uid.isEmpty() && seen.add(uid))
                        action(uid + " · " + other.optString("title"), Async.start(a, NodeActivity.intent(a,uid)),false);
                }
            }
            if (seen.isEmpty()) line(a.getString(R.string.run_no_items));
        });
    }
}
