/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Typeface;
import android.net.Uri;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONObject;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;

/** Session raw-output mode. Log offsets come from the server, separately for each stream. */
final class SessionRawLog {
    static final int SAVE = 840;
    private final RunActivity a;
    private final String id, endpoint;
    private final Runnable tick = this::poll;
    private final ArrayDeque<String> lines = new ArrayDeque<>();
    private LinearLayout panel;
    private TextView output;
    private ScrollView scroll;
    private Button stdout, stderr;
    private boolean active, loading;
    boolean following = true;
    String stream = "stdout", saveStream;
    private int offset, generation;

    SessionRawLog(RunActivity owner, String sessionId) {
        a = owner;
        id = sessionId;
        endpoint = "/api/agent-sessions/" + ArkClient.enc(id) + "/logs?stream=";
    }
    boolean open() { return panel != null; }

    void show() {
        if (open()) return;
        panel = Ui.column(a);
        panel.setPadding(Ui.dp(a,8), Ui.dp(a,4), Ui.dp(a,8), Ui.dp(a,4));
        HorizontalScrollView strip = new HorizontalScrollView(a);
        strip.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(a);
        strip.addView(row);
        panel.addView(strip);
        stdout = streamButton(row,"stdout");
        stderr = streamButton(row,"stderr");
        CheckBox follow = new CheckBox(a);
        follow.setText(R.string.run_log_follow);
        follow.setChecked(following);
        follow.setOnCheckedChangeListener((b,v) -> { following = v; if (v) bottom(); });
        row.addView(follow);
        button(row,R.string.run_log_copy, () -> {
            String selected = stream;
            Async.run(a, () -> collect(selected), a::copyText, a::toastError);
        });
        button(row,R.string.run_log_save, () -> {
            saveStream = stream;
            a.startActivityForResult(new Intent(Intent.ACTION_CREATE_DOCUMENT)
                    .setType("text/plain").addCategory(Intent.CATEGORY_OPENABLE)
                    .putExtra(Intent.EXTRA_TITLE, id + "-" + stream + ".log"), SAVE);
        });
        scroll = new ScrollView(a);
        output = Ui.body(a,"");
        output.setTypeface(Typeface.MONOSPACE);
        output.setTextIsSelectable(true);
        scroll.addView(output);
        panel.addView(scroll, Ui.lp(Ui.MATCH,0,1));
        a.refresher.setVisibility(View.GONE);
        a.stage.addView(panel,new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        a.onRawModeChanged(true);
        switchStream(stream);
    }
    void close() {
        if (!open()) return;
        generation++;
        Async.main().removeCallbacks(tick);
        loading = false;
        a.stage.removeView(panel);
        panel = null;
        a.refresher.setVisibility(View.VISIBLE);
        a.onRawModeChanged(false);
    }
    void resume() { active = true; poll(); }
    void pause() { active = false; Async.main().removeCallbacks(tick); }

    void save(Uri uri) {
        String source = saveStream;
        saveStream = null;
        if (uri == null || source == null) return;
        Async.run(a, () -> {
            String log = collect(source);
            try (OutputStream out = a.getContentResolver().openOutputStream(uri,"wt")) {
                if (out == null) throw new IOException("Could not open destination");
                out.write(log.getBytes(StandardCharsets.UTF_8));
            }
            return true;
        }, ok -> a.toast(a.getString(R.string.run_file_saved)), a::toastError);
    }

    private void button(LinearLayout row, int title, Runnable action) {
        Button b = Ui.button(a,a.getString(title),false,false);
        b.setOnClickListener(Async.click(action));
        row.addView(b);
    }
    private Button streamButton(LinearLayout row, String name) {
        Button b = Ui.segment(a,name,stream.equals(name));
        b.setOnClickListener(v -> { if (!name.equals(stream)) switchStream(name); });
        row.addView(b);
        return b;
    }
    private void switchStream(String name) {
        generation++;
        loading = false;
        stream = name;
        offset = 0;
        lines.clear();
        Ui.styleButton(stdout,false,false,"stdout".equals(stream));
        Ui.styleButton(stderr,false,false,"stderr".equals(stream));
        output.setTextColor("stderr".equals(stream) ? Ui.danger(a) : Ui.text(a));
        output.setText(R.string.loading);
        poll();
    }
    private void poll() {
        Async.main().removeCallbacks(tick);
        if (!active || !open() || loading) return;
        int version = generation, start = offset;
        String from = stream;
        loading = true;
        Async.run(a, () -> page(from,start,300), data -> {
            if (version != generation) return;
            loading = false;
            int total = data.optInt("total");
            if (total < start) { switchStream(from); return; }
            List<String> next = entries(data);
            offset = data.optInt("offset",start + next.size());
            if (start == 0 || !next.isEmpty()) {
                lines.addAll(next);
                while (lines.size() > 1600) lines.removeFirst();
                output.setText(lines.isEmpty() ? a.getString(R.string.run_no_items) : android.text.TextUtils.join("\n",lines));
                if (following) bottom();
            }
            if (active) Async.main().postDelayed(tick, offset < total && offset > start ? 50 : 2000);
        }, e -> {
            if (version != generation) return;
            loading = false;
            if (lines.isEmpty()) output.setText(e.getMessage());
            if (active) Async.main().postDelayed(tick,4000);
        });
    }
    private void bottom() {
        if (scroll != null) scroll.post(() -> { if (open()) scroll.fullScroll(View.FOCUS_DOWN); });
    }
    private JSONObject page(String from, int start, int limit) throws Exception {
        return a.api.get(endpoint + from + "&offset=" + start + "&limit=" + limit);
    }
    static List<String> entries(JSONObject response) {
        JSONArray list = response.optJSONArray("entries");
        List<String> lines = new ArrayList<>();
        for (int i = 0; list != null && i < list.length(); i++) {
            JSONObject value = list.optJSONObject(i);
            lines.add(value == null ? list.optString(i) : value.optString("line",value.optString("text")));
        }
        return lines;
    }
    private String collect(String from) throws Exception {
        List<String> result = new ArrayList<>();
        int start = 0;
        for (int i = 0; i < 40; i++) {
            JSONObject page = page(from,start,500);
            List<String> next = entries(page);
            result.addAll(next);
            int end = page.optInt("offset",start + next.size());
            if (next.isEmpty() || end <= start || end >= page.optInt("total")) break;
            start = end;
        }
        return android.text.TextUtils.join("\n",result);
    }
}
