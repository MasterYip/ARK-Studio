/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.InputType;
import android.view.View;
import android.widget.AdapterView;
import android.widget.ArrayAdapter;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.Spinner;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONObject;
import java.text.DateFormatSymbols;
import java.util.Locale;
import java.util.TimeZone;

final class ScheduleSettings {
    private static final String PATH = "/api/project/schedules";
    private final WorkspaceSettingsActivity a;
    private final boolean edit;
    private final JSONObject key;
    private final boolean ready;
    private final String[] week;
    private final String[] kinds;
    private final String[] modes;
    private final Async.Done<JSONObject> reloadDone;

    ScheduleSettings(WorkspaceSettingsActivity owner, JSONObject payload) {
        this.reloadDone = Links.reloadDone(owner);
        a = owner;
        key = payload.optJSONObject("project_key");
        ready = key == null || key.optBoolean("ready", true);
        edit = !a.session.isReadOnly() && payload.optBoolean("can_edit");
        Locale locale = a.getResources().getConfiguration().getLocales().get(0);
        String[] dayNames = new DateFormatSymbols(locale).getWeekdays();
        week = java.util.Arrays.copyOfRange(dayNames, 1, 8);
        kinds = new String[]{s(R.string.sc_daily), s(R.string.sc_weekly), s(R.string.sc_hours)};
        modes = new String[]{s(R.string.sc_suggest), s(R.string.sc_apply)};
    }

    private String s(int id) { return a.getString(id); }

    void render(JSONObject data) {
        if (!ready) {
            String reason = key.optString("reason");
            int hint = "unset".equals(reason) ? R.string.sc_unset
                    : "not_allowed".equals(reason) ? R.string.sc_not_allowed : R.string.sc_no_env;
            a.content.addView(Ui.body(a, a.getString(hint, key.optString("env"))));
            a.button(R.string.sc_project_assistant, () -> a.openSetting("projectAssistant"));
        }
        for (JSONObject fail : SessionThread.objects(data.optJSONArray("failing")))
            a.content.addView(Ui.body(a, fail.optString("name") + " · " + fail.optString("error")));
        if (edit) {
            boolean zh = "zh".equals(a.getResources().getConfiguration().getLocales().get(0).getLanguage());
            a.content.addView(Ui.heading(a, s(R.string.sc_templates)));
            for (JSONObject tpl : SessionThread.objects(data.optJSONArray("templates"))) {
                String title = zh ? tpl.optString("name") : tpl.optString("name_en", tpl.optString("name"));
                button(a.content, title, () -> form(tpl, title, false));
            }
            a.button(R.string.sc_blank, () -> form(new JSONObject(), "", false));
        } else {
            a.content.addView(Ui.small(a, s(R.string.sc_admin)));
        }
        JSONArray tasks = data.optJSONArray("tasks");
        if (tasks == null || tasks.length() == 0) a.content.addView(Ui.small(a, s(R.string.sc_none)));
        for (JSONObject task : SessionThread.objects(tasks)) task(task);
        JSONArray runs = data.optJSONArray("runs");
        if (runs != null && runs.length() > 0) a.content.addView(Ui.heading(a, s(R.string.sc_log)));
        for (JSONObject run : SessionThread.objects(runs)) run(run);
    }

    private Button button(LinearLayout host, String title, Runnable click) {
        Button b = Ui.button(a, title, false, false);
        b.setOnClickListener(Async.click(click));
        host.addView(b);
        return b;
    }

    private static String value(JSONObject obj, String key) {
        return obj == null || obj.isNull(key) ? "" : obj.optString(key);
    }

    private void task(JSONObject t) {
        LinearLayout card = Ui.card(a);
        a.content.addView(card);
        String name = t.optString("name"), id = t.optString("id");
        card.addView(Ui.label(a, name, 15, Ui.text(a), true));
        JSONObject spec = t.optJSONObject("schedule");
        if (spec != null) {
            String kind = spec.optString("kind");
            int offset = spec.optInt("tz_offset");
            String zone = String.format(Locale.ROOT, "UTC%s%02d:%02d",
                    offset < 0 ? "-" : "+", Math.abs(offset) / 60, Math.abs(offset) % 60);
            String when = "hours".equals(kind) ? a.getString(R.string.sc_every, spec.optInt("every", 1))
                    : ("weekly".equals(kind) ? week[Math.max(0, Math.min(6, spec.optInt("weekday")))] : kinds[0])
                    + " " + spec.optString("at") + " " + zone;
            card.addView(Ui.small(a, when + " · " + modes["apply".equals(t.optString("mode")) ? 1 : 0]));
        }
        JSONObject state = t.optJSONObject("state");
        boolean running = !value(state, "running_since").isEmpty();
        String status = running ? "running" : value(state, "last_status");
        boolean enabled = t.optBoolean("enabled");
        boolean blocked = "no_project_key".equals(t.optString("blocked"));
        String shownStatus = blocked ? s(R.string.sc_blocked) : statusLabel(status);
        if (!enabled) shownStatus = s(R.string.sc_off) + " · " + shownStatus;
        card.addView(Ui.small(a, shownStatus));
        String next = value(t,"next_at"), previous = value(state,"last_run_at"), owner = value(t,"owner");
        if (enabled && !blocked && !next.isEmpty())
            card.addView(Ui.small(a, a.getString(R.string.sc_next, dateTime(next))));
        if (!previous.isEmpty()) card.addView(Ui.small(a, a.getString(R.string.sc_last, Fmt.ago(a, previous))));
        if (!owner.isEmpty()) card.addView(Ui.small(a, a.getString(R.string.sc_saved_by, owner)));
        String lastError = value(state,"last_error");
        if ("failed".equals(status) && !lastError.isEmpty()) card.addView(Ui.body(a,lastError));
        if (!edit) return;
        CheckBox toggle = new CheckBox(a);
        toggle.setText(R.string.sc_enabled);
        toggle.setChecked(enabled);
        toggle.setEnabled(enabled || ready);
        card.addView(toggle);
        toggle.setOnClickListener(v -> {
            boolean requested = toggle.isChecked();
            toggle.setEnabled(false);
            JSONObject copy = new JSONObject();
            try { copy = new JSONObject(t.toString()).put("enabled", requested); } catch (Exception ignore) {}
            Async.run(a, Async.postKv(a.api, PATH, "action", "save", "task", copy),
                    reloadDone, error -> {
                        toggle.setChecked(enabled);
                        toggle.setEnabled(enabled || ready);
                        a.toastError(error);
                    });
        });
        LinearLayout actions = Ui.row(a);
        card.addView(actions);
        Button start = Ui.button(a, s(R.string.sc_run_now), false, false);
        actions.addView(start);
        start.setOnClickListener(v -> {
            start.setEnabled(false);
            Async.run(a, Async.postKv(a.api, PATH, "action", "run", "id", id),
                    reloadDone, Async.enableOnFail(start, a));
        });
        start.setEnabled(ready && !running);
        button(actions, s(R.string.sc_edit), () -> form(t, name, true));
        button(actions, s(R.string.delete), () -> new ArkDialogs.Platform(a).setTitle(R.string.delete)
                .setMessage(a.getString(R.string.sc_delete, name)).setNegativeButton(R.string.cancel,null)
                .setPositiveButton(R.string.delete,(d,w) -> post("delete",id)).show());
    }

    private String dateTime(String iso) {
        long at = Fmt.parseIso(iso);
        if (at == 0) return iso;
        return android.text.format.DateUtils.formatDateTime(a, at,
                android.text.format.DateUtils.FORMAT_SHOW_DATE | android.text.format.DateUtils.FORMAT_SHOW_TIME);
    }

    private String statusLabel(String status) {
        switch (status) {
            case "running": return s(R.string.sc_running);
            case "ok": return s(R.string.sc_ok);
            case "failed": return s(R.string.sc_failed);
            case "stopped": return s(R.string.sc_stopped);
            default: return s(R.string.sc_never);
        }
    }

    private void post(String action, String id) {
        a.call(Async.postKv(a.api, PATH, "action", action, "id", id), reloadDone);
    }

    private void run(JSONObject run) {
        LinearLayout card = Ui.card(a);
        a.content.addView(card);
        card.addView(Ui.label(a, run.optString("name"), 14, Ui.text(a), true));
        card.addView(Ui.small(a, statusLabel(run.optString("status")) + " · " + Fmt.ago(a,run.optString("started_at"))));
        JSONArray touched = run.optJSONArray("touched");
        card.addView(Ui.small(a, a.getString(R.string.sc_stats, run.optInt("steps"), run.optInt("tokens"),
                touched == null ? 0 : touched.length())));
        for (String field : new String[]{"summary", "error"}) {
            String text = value(run,field);
            if (!text.isEmpty()) card.addView(Ui.body(a,text));
        }
        String review = value(run,"review");
        if (!review.isEmpty()) node(card, review);
        for (int i = 0; touched != null && i < Math.min(20,touched.length()); i++) node(card,touched.optString(i));
        button(card, s(R.string.sc_transcript), () -> a.call(
                Async.getFresh(a.api, PATH + "/transcript?run=" + ArkClient.enc(run.optString("id"))),
                data -> transcript(run.optString("name")+" · "+dateTime(run.optString("started_at")), data.optJSONArray("transcript"))));
    }

    private void node(LinearLayout host, String uid) {
        button(host, uid, Async.start(a, NodeActivity.intent(a,uid)));
    }

    private void transcript(String title, JSONArray rows) {
        StringBuilder text = new StringBuilder();
        for (JSONObject msg : SessionThread.objects(rows)) {
            if ("system".equals(msg.optString("role"))) continue;
            text.append(msg.optString("role")).append("\n").append(value(msg,"content")).append("\n");
            for (JSONObject tool : SessionThread.objects(msg.optJSONArray("tool_calls"))) {
                JSONObject fn = tool.optJSONObject("function");
                if (fn != null) text.append("→ ").append(fn.optString("name")).append("(")
                        .append(fn.optString("arguments")).append(")\n");
            }
            text.append("\n");
        }
        new ArkDialogs.Platform(a).setTitle(title).setMessage(text.toString().trim()).setPositiveButton(android.R.string.ok,null).show();
    }

    private EditText input(LinearLayout host, int label, String value, int type) {
        host.addView(Ui.small(a, s(label)));
        EditText field = Ui.input(a, s(label),type);
        field.setText(value);
        host.addView(field);
        return field;
    }

    private Spinner choices(LinearLayout host, String[] labels, int pos) {
        Spinner spinner = new Spinner(a);
        ArrayAdapter<String> adapter = new ArrayAdapter<>(a,android.R.layout.simple_spinner_item,labels);
        adapter.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        spinner.setAdapter(adapter);
        spinner.setSelection(pos);
        host.addView(spinner);
        return spinner;
    }

    private void form(JSONObject source, String title, boolean existing) {
        LinearLayout fields = Ui.column(a);
        EditText name = input(fields,R.string.sc_name,title,InputType.TYPE_CLASS_TEXT);
        name.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(80)});
        EditText prompt = input(fields,R.string.sc_prompt,source.optString("prompt"),
                InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE);
        prompt.setMinLines(2);
        JSONObject spec = source.optJSONObject("schedule");
        if (spec == null) spec = new JSONObject();
        String k = spec.optString("kind");
        fields.addView(Ui.small(a,s(R.string.sc_when)));
        Spinner kind = choices(fields,kinds,"weekly".equals(k) ? 1 : "hours".equals(k) ? 2 : 0);
        Spinner day = choices(fields,week,Math.max(0,Math.min(6,spec.optInt("weekday"))));
        LinearLayout timeBox = Ui.column(a), everyBox = Ui.column(a);
        fields.addView(timeBox); fields.addView(everyBox);
        EditText at = input(timeBox,R.string.sc_time,spec.optString("at","07:00"),InputType.TYPE_CLASS_DATETIME);
        EditText every = input(everyBox,R.string.sc_hours,String.valueOf(spec.optInt("every",6)),InputType.TYPE_CLASS_NUMBER);
        kind.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener() {
            @Override public void onItemSelected(AdapterView<?> v, View item, int pos, long id) {
                day.setVisibility(pos == 1 ? View.VISIBLE : View.GONE);
                timeBox.setVisibility(pos == 2 ? View.GONE : View.VISIBLE);
                everyBox.setVisibility(pos == 2 ? View.VISIBLE : View.GONE);
            }
            @Override public void onNothingSelected(AdapterView<?> v) {}
        });
        fields.addView(Ui.small(a,s(R.string.sc_mode)));
        Spinner mode = choices(fields,modes,"apply".equals(source.optString("mode")) ? 1 : 0);
        String[] keys = {"max_steps","max_writes","max_tokens"};
        int[] labels = {R.string.sc_steps,R.string.sc_writes,R.string.sc_tokens};
        EditText[] limits = new EditText[keys.length];
        for (int i=0; i<keys.length; i++) limits[i]=input(fields,labels[i],source.optInt(keys[i])==0 ? "" : source.optString(keys[i]),InputType.TYPE_CLASS_NUMBER);
        CheckBox enabled = new CheckBox(a);
        enabled.setText(R.string.sc_enabled); enabled.setChecked(ready && source.optBoolean("enabled",true));
        enabled.setEnabled(ready); fields.addView(enabled);
        if (!ready) fields.addView(Ui.small(a,s(R.string.sc_blocked)));
        int offset = existing ? spec.optInt("tz_offset") : TimeZone.getDefault().getOffset(System.currentTimeMillis())/60000;
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(existing ? R.string.sc_edit_title : R.string.sc_new_title)
                .setView(fields).setNegativeButton(R.string.cancel,null).setPositiveButton(R.string.prefs_save,null).show();
        Button save = dialog.getButton(-1);
        save.setOnClickListener(v -> {
            String taskName=name.getText().toString().trim(), instruction=prompt.getText().toString().trim();
            if (taskName.isEmpty() || instruction.isEmpty()) {
                EditText missing=taskName.isEmpty()?name:prompt;
                missing.setError(s(R.string.sc_required)); missing.requestFocus(); return;
            }
            int pos=kind.getSelectedItemPosition();
            String time=at.getText().toString().trim();
            if (pos!=2 && !time.matches("([01][0-9]|2[0-3]):[0-5][0-9]")) {at.setError("HH:mm"); return;}
            int hours=pos==2 ? number(every,1,168,false) : 0;
            if (hours<0) return;
            int[] values={number(limits[0],1,24,true),number(limits[1],1,100,true),number(limits[2],1000,400000,true)};
            for (int value:values) if (value<0) return;
            save.setEnabled(false);
            String frequency = new String[]{"daily","weekly","hours"}[pos];
            int weekday = day.getSelectedItemPosition();
            String selectedMode = mode.getSelectedItemPosition()==1?"apply":"suggest";
            boolean on=enabled.isChecked();
            Async.run(a, () -> {
                JSONObject when=new JSONObject().put("kind",frequency).put("tz_offset",offset);
                if (pos==2) when.put("every",hours); else when.put("at",time);
                if (pos==1) when.put("weekday",weekday);
                JSONObject task=new JSONObject().put("name",taskName).put("prompt",instruction)
                        .put("mode",selectedMode).put("enabled",on).put("schedule",when)
                        .put("template",source.optString(existing?"template":"id"));
                if (existing) task.put("id",source.getString("id"));
                for (int i=0;i<keys.length;i++) task.put(keys[i],values[i]);
                return a.api.post(PATH,new JSONObject().put("action","save").put("task",task));
            }, ok -> {dialog.dismiss(); a.reload();}, Async.enableOnFail(save, a));
        });
    }

    private int number(EditText field, int min, int max, boolean optional) {
        String text=field.getText().toString().trim();
        if (optional && text.isEmpty()) return 0;
        try {
            int n=Integer.parseInt(text);
            if (n>=min && n<=max) return n;
        } catch (NumberFormatException ignored) { }
        field.setError(min+" – "+max);
        return -1;
    }
}
