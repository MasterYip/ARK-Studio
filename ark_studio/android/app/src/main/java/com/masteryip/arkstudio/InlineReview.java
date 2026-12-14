/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.SharedPreferences;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.KeyEvent;
import android.widget.Button;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONArray;
import org.json.JSONObject;
import java.util.ArrayList;
import java.util.List;

/** Editable note and quick choices inside a single Needs You card. */
final class InlineReview {
    private static final java.util.Set<String> submitting =
            java.util.Collections.newSetFromMap(new java.util.concurrent.ConcurrentHashMap<>());
    private final BaseActivity a;
    private final ArkClient api;
    private final String uid, draftKey;
    private final SharedPreferences drafts;
    private final EditText note;
    private final List<ReviewUi.Action> actions = new ArrayList<>();
    private final List<Button> picks = new ArrayList<>();
    private final ReviewUi.Done refresh;

    InlineReview(BaseActivity a, LinearLayout parent, JSONObject item, boolean decision, ReviewUi.Done refresh) {
        this.a = a;
        this.api = a.api;
        this.refresh = refresh;
        uid = item.optString("uid");
        draftKey = new JSONArray().put(a.session.serverUrl).put(a.session.user).put(a.session.projectId).put(uid).toString();
        drafts = a.getSharedPreferences("inline-review",0);
        LinearLayout choicesHost = Ui.column(a);
        parent.addView(choicesHost);
        note = Ui.multiline(a, a.getString(decision ? R.string.inline_decision_hint : R.string.inline_review_hint));
        note.setMinLines(1);
        note.setTextSize(13);
        note.setText(drafts.getString(draftKey,""));
        note.addTextChangedListener(new TextWatcher() {
            public void beforeTextChanged(CharSequence s,int start,int count,int after) {}
            public void onTextChanged(CharSequence s,int start,int before,int count) {
                drafts.edit().putString(draftKey,s.toString()).apply();
            }
            public void afterTextChanged(Editable value) {}
        });
        parent.addView(note);
        MentionPicker.attach(a, note, a.session.projectId);
        if (decision) {
            String body = ReviewUi.str(item,"body");
            if (!body.isEmpty()) addOptions(choicesHost,body);
            else Async.run(a, Async.get(api, "/api/units/"+ArkClient.enc(uid)), data -> {
                JSONObject unit = data.optJSONObject("unit");
                if (unit != null) addOptions(choicesHost, ReviewUi.str(unit,"body"));
            }, error -> { /* A typed decision is still available. */ });
        }
        ReviewUi.Action primary = action(R.drawable.ic_pulse_check,
                decision ? R.string.needs_decide : R.string.needs_accept, true,
                () -> submit(decision ? "decided" : "accepted", "done"));
        if (!decision) action(R.drawable.ic_web_undo, R.string.needs_send_back, false, () -> submit("sent_back","active"));
        action(R.drawable.ic_web_message, R.string.needs_comment, false, () -> submit("comment",null));
        action(R.drawable.ic_web_external, R.string.needs_open, false, () -> ReviewUi.openUnit(a,uid,item.optString("type")));
        parent.addView(ReviewUi.actionBar(a, actions));
        note.setOnKeyListener((v,key,event) -> {
            if (key != KeyEvent.KEYCODE_ENTER || !(event.isCtrlPressed() || event.isMetaPressed())) return false;
            if (event.getAction() == KeyEvent.ACTION_DOWN && event.getRepeatCount() == 0 && primary.view != null) {
                primary.view.performClick();
            }
            return true;
        });
    }

    private ReviewUi.Action action(int icon, int title, boolean primary, Runnable run) {
        ReviewUi.Action item = new ReviewUi.Action(icon, a.getString(title), primary, Async.click(run));
        actions.add(item);
        return item;
    }

    static List<String> options(String body) {
        List<String> out = new ArrayList<>();
        boolean inside = false;
        for (String raw : body.split("\\r?\\n")) {
            String s = raw.trim();
            if (!inside) {
                inside = s.matches("(?i)(?:#{1,6}\\s*|\\*\\*)?(?:options?|选项|可选项)(?:\\*\\*)?\\s*[:：]?\\s*");
            } else if (s.matches("^(?:#{1,6}\\s+|\\*\\*[^*]+\\*\\*[:：]?).*")) {
                break;
            } else {
                String text = s.replaceFirst("^(?:[-*+]|\\d+[.)])\\s+","");
                if (!text.equals(s) && !text.isEmpty()) {
                    String clean = cleanOptionText(text);
                    if (!clean.isEmpty()) out.add(clean);
                }
                if (out.size()==6) break;
            }
        }
        return out;
    }

    /** Strips inline markdown emphasis/code delimiters from extracted decision option labels. */
    static String cleanOptionText(String raw) {
        if (raw == null) return "";
        String clean = raw.replaceAll("\\*\\*([^*]+)\\*\\*", "$1")
                .replaceAll("__([^_]+)__", "$1")
                .replaceAll("`([^`]+)`", "$1")
                .trim();
        return clean;
    }

    private void addOptions(LinearLayout host, String body) {
        List<String> values = options(body);
        if (values.isEmpty()) return;
        boolean stackVertically = false;
        for (String value : values) {
            if (value.length() > 16) {
                stackVertically = true;
                break;
            }
        }
        if (stackVertically) {
            for (String value : values) {
                Button choice = Ui.segment(a, value, false);
                choice.setSingleLine(false);
                choice.setMaxLines(2);
                choice.setEllipsize(android.text.TextUtils.TruncateAt.END);
                choice.setGravity(android.view.Gravity.START | android.view.Gravity.CENTER_VERTICAL);
                choice.setLineSpacing(0, 1.2f);
                choice.setTextSize(12.5f);
                choice.setPadding(Ui.dp(a, 12), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 8));
                choice.setOnClickListener(v -> {
                    note.setText(value);
                    note.setSelection(value.length());
                    note.requestFocus();
                });
                picks.add(choice);
                host.addView(choice, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
            }
            return;
        }
        HorizontalScrollView scroller = new HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        scroller.setHorizontalFadingEdgeEnabled(true);
        scroller.setFadingEdgeLength(Ui.dp(a, 16));
        LinearLayout row = Ui.row(a);
        scroller.addView(row);
        host.addView(scroller, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        for (String value : values) {
            Button choice = Ui.segment(a, value, false);
            choice.setOnClickListener(v -> {
                note.setText(value);
                note.setSelection(value.length());
                note.requestFocus();
            });
            picks.add(choice);
            row.addView(choice, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
    }

    private void submit(String kind,String status) {
        String text=note.getText().toString().trim();
        if (text.isEmpty() && !"accepted".equals(kind)) {
            note.setError(a.getString(R.string.required));
            note.requestFocus();
            return;
        }
        if (!submitting.add(draftKey)) return;
        for (ReviewUi.Action item : actions) if (item.view != null) item.view.setEnabled(false);
        for (Button b : picks) b.setEnabled(false);
        note.setEnabled(false);
        String receipt=draftKey+":posted";
        String value=new JSONArray().put(kind).put(text).toString();
        Async.run(a, () -> {
            try {
                String path="/api/units/"+ArkClient.enc(uid);
                if (!text.isEmpty() && !value.equals(drafts.getString(receipt,""))) {
                    api.post(path+"/comments",new JSONObject().put("body",text).put("kind",kind));
                    if (status!=null) drafts.edit().putString(receipt,value).apply();
                }
                if (status!=null) api.patch(path,new JSONObject().put("status",status));
                drafts.edit().remove(draftKey).remove(receipt).apply();
                return true;
            } finally {
                submitting.remove(draftKey);
            }
        }, ok -> {
            if (refresh!=null) refresh.run();
        }, error -> {
            for (ReviewUi.Action item : actions) if (item.view != null) item.view.setEnabled(true);
            for (Button b:picks) b.setEnabled(true);
            note.setEnabled(true);
            a.toastError(error);
        });
    }
}
