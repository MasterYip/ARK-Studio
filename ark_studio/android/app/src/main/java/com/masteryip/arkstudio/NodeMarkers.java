/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.graphics.Color;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.style.ForegroundColorSpan;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Scanner;
import org.json.JSONArray;
import org.json.JSONObject;

/** Applies marker deltas so concurrent edits to status, body and unrelated tags survive. */
final class NodeMarkers {
    private NodeMarkers() {}

    static void section(BaseActivity a, LinearLayout content, JSONObject unit) {
        List<String> tags = markerTags(unit);
        if (tags.isEmpty() && a.session.isReadOnly()) return;
        android.widget.HorizontalScrollView scroller = new android.widget.HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(a);
        scroller.addView(row);
        content.addView(scroller, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 2));
        LinearLayout chips = Ui.row(a);
        row.addView(chips);
        if (!tags.isEmpty()) {
            Async.run(a, () -> groups(a), groups -> {
                chips.removeAllViews();
                java.util.Set<String> shownBuiltIns = new java.util.HashSet<>();
                for (JSONObject group : ResearchModel.rows(groups)) {
                    for (JSONObject marker : ResearchModel.rows(group.optJSONArray("markers"))) {
                        String key = tag(marker);
                        if (tags.contains(key)) {
                            shownBuiltIns.add(key);
                            android.widget.TextView chip = Ui.chip(a, label(a, marker), Ui.text(a), Ui.codeBg(a));
                            chip.setTextSize(12);
                            chips.addView(chip);
                        }
                    }
                }
                for (String t : tags) {
                    if (t.startsWith("marker:") && !shownBuiltIns.contains(t)) {
                        String folderName = t.substring("marker:".length()).trim();
                        if (!folderName.isEmpty()) {
                            android.widget.TextView chip = Ui.chip(a, "📁 " + folderName,
                                    0xFF6366F1, Ui.codeBg(a));
                            chip.setTextSize(12);
                            chips.addView(chip);
                        }
                    }
                }
            }, a);
        }
        if (!a.session.isReadOnly()) {
            Ui.IconButton button = Ui.iconButton(a, R.drawable.ic_web_plus,
                    a.getString(R.string.prefs_markers), a.getString(R.string.prefs_markers), false, false);
            button.setOnClickListener(v -> choose(a, unit.optString("uid")));
            row.addView(button, Ui.margins(a, Ui.WRAP, Ui.WRAP, 2, 0, 0, 0));
        }
    }

    static void choose(BaseActivity a, String uid) {
        if (a == null || uid == null || uid.trim().isEmpty()) return;
        String pid = a.session == null ? "" : a.session.projectId;
        MarkerPickerSheet.show(a, pid, uid, null, nextTags -> a.reload());
    }

    private static void show(BaseActivity a, String uid, JSONArray groups, List<String> selected) {
        LinearLayout list = Ui.column(a);
        ScrollView scroll = new ScrollView(a);
        scroll.addView(list);
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(R.string.prefs_markers).setView(scroll)
                .setNegativeButton(R.string.cancel,null).create();
        for (JSONObject group : ResearchModel.rows(groups)) {
            list.addView(Ui.heading(a, name(a,group,"name")));
            List<JSONObject> choices = ResearchModel.rows(group.optJSONArray("markers"));
            for (JSONObject marker : choices) {
                String key = tag(marker);
                boolean assigned = selected.contains(key);
                Button row = Ui.button(a,"",assigned,false);
                CharSequence label = label(a,marker);
                if (assigned) row.setText(android.text.TextUtils.concat("✓  ",label));
                else row.setText(label);
                row.setOnClickListener(v -> {
                    List<String> remove = new ArrayList<>();
                    if (assigned) remove.add(key);
                    else if (group.optBoolean("exclusive")) {
                        for (JSONObject other : choices) if (!key.equals(tag(other))) remove.add(tag(other));
                    }
                    apply(a, dialog, uid, assigned ? "" : key, remove);
                });
                list.addView(row);
            }
        }
        if (!selected.isEmpty()) {
            Button clear = Ui.button(a,a.getString(R.string.ni_clear_markers),false,true);
            clear.setOnClickListener(v -> apply(a,dialog,uid,"",selected));
            list.addView(clear);
        }
        dialog.show();
    }

    private static void apply(BaseActivity a, AlertDialog dialog, String uid, String add, List<String> remove) {
        dialog.dismiss();
        a.call(com.masteryip.arkstudio.ui.Async.postKv(a.api, "/api/units/batch",
                "units", new JSONArray().put(uid),
                "tags_add", add.isEmpty() ? new JSONArray() : new JSONArray().put(add),
                "tags_remove", new JSONArray(remove)), reply -> {
            JSONArray skipped = reply.optJSONArray("skipped");
            if (skipped != null && skipped.length() > 0) a.toast(skipped.toString());
            a.reload();
        });
    }

    private static List<String> markerTags(JSONObject unit) {
        List<String> tags = new ArrayList<>();
        JSONArray all = unit == null ? null : unit.optJSONArray("tags");
        for (int i = 0; all != null && i < all.length(); i++) {
            String tag = all.optString(i);
            if (tag.startsWith("marker:")) tags.add(tag);
        }
        return tags;
    }

    private static JSONArray groups(BaseActivity a) throws Exception {
        JSONObject settings = a.api.get("/api/project/settings").optJSONObject("settings");
        JSONObject markerSettings = settings == null ? null : settings.optJSONObject("markers");
        JSONArray custom = markerSettings == null ? null : markerSettings.optJSONArray("groups");
        try (InputStream stream = a.getAssets().open("force/markers.json");
             Scanner reader = new Scanner(stream,"UTF-8").useDelimiter("\\A")) {
            JSONArray defaults = new JSONArray(reader.next());
            if (custom == null || custom.length() == 0) return defaults;
            java.util.Map<String,JSONObject> builtins = new java.util.HashMap<>();
            for (JSONObject group : ResearchModel.rows(defaults)) {
                builtins.put("group/" + group.optString("id"),group);
                for (JSONObject marker : ResearchModel.rows(group.optJSONArray("markers"))) builtins.put(tag(marker),marker);
            }
            for (JSONObject group : ResearchModel.rows(custom)) {
                fallback(group,builtins.get("group/" + group.optString("id")));
                for (JSONObject marker : ResearchModel.rows(group.optJSONArray("markers"))) fallback(marker,builtins.get(tag(marker)));
            }
            return custom;
        }
    }

    private static void fallback(JSONObject value, JSONObject builtin) throws Exception {
        if (builtin != null) value.put("en",builtin.optString("en")).put("zh",builtin.optString("zh"));
    }

    private static String tag(JSONObject marker) { return "marker:" + marker.optString("id"); }

    private static String name(BaseActivity a, JSONObject object, String property) {
        String custom = ResearchModel.text(object,property);
        String language = a.getResources().getConfiguration().getLocales().get(0).getLanguage();
        return custom.isEmpty() ? object.optString(language.equals("zh") ? "zh" : "en",object.optString("id")) : custom;
    }

    private static CharSequence label(BaseActivity a, JSONObject marker) {
        String glyph = marker.optString("glyph");
        SpannableString title = new SpannableString(glyph + "  " + name(a,marker,"label"));
        try {
            title.setSpan(new ForegroundColorSpan(Color.parseColor(marker.optString("color"))),0,glyph.length(),Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        } catch (IllegalArgumentException ignored) { }
        return title;
    }
}
