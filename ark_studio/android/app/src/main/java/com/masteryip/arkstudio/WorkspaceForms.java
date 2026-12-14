/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.ArrayAdapter;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.CompoundButton;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Spinner;
import android.widget.TextView;

import androidx.appcompat.app.AlertDialog;

import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

final class WorkspaceForms implements View.OnClickListener, CompoundButton.OnCheckedChangeListener {
    private static final String[] TYPES = {
        "idea", "question", "claim", "task", "topic", "decision",
        "experiment", "artifact", "milestone", "outreach", "note",
        "production", "resource", "source", "host", "agent"
    };

    private final BaseActivity a;
    private final Runnable done;
    private final Spinner type;
    private final EditText title, body, tags;
    private final CheckBox dispatchBox;
    private final TextView tagsToggle;
    private final AlertDialog dialog;
    private final Button positive;

    private WorkspaceForms(BaseActivity a, String initialType, Runnable done) {
        this.a = a;
        this.done = done;
        boolean isIdea = "idea".equals(initialType);
        boolean quick = isIdea || "task".equals(initialType);
        String[] labels = new String[TYPES.length];
        int initIdx = 0;
        for (int i = 0; i < TYPES.length; i++) {
            labels[i] = Labels.of(a, TYPES[i]);
            if (TYPES[i].equals(initialType)) initIdx = i;
        }

        LinearLayout fields = Ui.column(a);
        int gap = Ui.dp(a, 16);
        fields.setPadding(gap, Ui.dp(a, 6), gap, gap);

        type = new Spinner(a);
        type.setAdapter(new ArrayAdapter<>(a, android.R.layout.simple_spinner_dropdown_item, labels));
        type.setSelection(initIdx);

        if (quick) {
            LinearLayout meta = Ui.row(a);
            meta.setGravity(Gravity.CENTER_VERTICAL);
            String proj = a.session.projectName == null ? "" : a.session.projectName.trim();
            if (!proj.isEmpty()) {
                TextView chip = Ui.oneLine(Ui.mediumLabel(a, proj, 11.5f, ZhihuReviewCardView.zhihuBlue(a)));
                chip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
                chip.setPadding(Ui.dp(a, 10), Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 4));
                meta.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
            }
            TextView badge = Ui.oneLine(Ui.mediumLabel(a,
                    a.getString(R.string.quick_capture_type_badge, labels[initIdx]),
                    11.5f, ZhihuReviewCardView.zhihuMuted(a)));
            badge.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
            badge.setPadding(Ui.dp(a, 10), Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 4));
            type.setVisibility(View.GONE);
            badge.setTag(1);
            Ui.clickable(badge, this);
            meta.addView(badge, Ui.lp(Ui.WRAP, Ui.WRAP));
            fields.addView(meta, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        fields.addView(type);

        title = Ui.input(a, a.getString(R.string.field_title), 1);
        body = Ui.multiline(a, a.getString(
                isIdea ? R.string.simple_add_idea_sub : quick ? R.string.simple_add_task_sub : R.string.field_body));
        tags = Ui.input(a, a.getString(R.string.field_tags), 1);
        fields.addView(title);
        fields.addView(body);

        if (quick) {
            tagsToggle = Ui.mediumLabel(a, a.getString(R.string.quick_capture_add_tags),
                    12.5f, ZhihuReviewCardView.zhihuMuted(a));
            tagsToggle.setPadding(Ui.dp(a, 2), Ui.dp(a, 6), Ui.dp(a, 2), Ui.dp(a, 4));
            tags.setVisibility(View.GONE);
            tagsToggle.setTag(2);
            Ui.clickable(tagsToggle, this);
            fields.addView(tagsToggle, Ui.lp(Ui.WRAP, Ui.WRAP));
        } else {
            tagsToggle = null;
        }
        fields.addView(tags);

        if (quick) {
            LinearLayout card = Ui.column(a);
            card.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 12));
            card.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 10));
            dispatchBox = new CheckBox(a);
            dispatchBox.setText(R.string.quick_capture_dispatch_agent);
            dispatchBox.setTextSize(13.5f);
            dispatchBox.setTextColor(ZhihuReviewCardView.zhihuTitle(a));
            dispatchBox.setChecked(isIdea && UiModeStore.isSimpleMode(a, a.session));
            card.addView(dispatchBox, Ui.lp(Ui.MATCH, Ui.WRAP));
            card.addView(Ui.label(a, a.getString(R.string.quick_capture_dispatch_hint),
                    11.5f, ZhihuReviewCardView.zhihuMuted(a), false),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 30, 2, 0, 0));
            fields.addView(card, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));
        } else {
            dispatchBox = null;
        }

        ScrollView scroll = new ScrollView(a);
        scroll.addView(fields);
        int titleRes = isIdea ? R.string.simple_add_idea : quick ? R.string.simple_add_task : R.string.new_unit;
        int posRes = !quick ? R.string.new_unit
                : (dispatchBox.isChecked() ? R.string.quick_capture_create_and_dispatch : R.string.share_save);

        dialog = new ArkDialogs.Compat(a)
                .setTitle(titleRes).setView(scroll)
                .setPositiveButton(posRes, null).setNegativeButton(R.string.cancel, null).create();
        dialog.show();
        positive = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        if (dispatchBox != null) dispatchBox.setOnCheckedChangeListener(this);
        positive.setTag(3);
        positive.setOnClickListener(this);
    }

    static void create(BaseActivity a, String initialType, Runnable done) {
        if (!a.session.isReadOnly()) new WorkspaceForms(a, initialType, done);
    }

    @Override
    public void onCheckedChanged(CompoundButton b, boolean checked) {
        positive.setText(checked ? R.string.quick_capture_create_and_dispatch : R.string.share_save);
    }

    @Override
    public void onClick(View v) {
        int tag = (Integer) v.getTag();
        if (tag == 1) {
            boolean show = type.getVisibility() != View.VISIBLE;
            type.setVisibility(show ? View.VISIBLE : View.GONE);
            if (show) type.performClick();
        } else if (tag == 2) {
            if (tagsToggle != null) tagsToggle.setVisibility(View.GONE);
            tags.setVisibility(View.VISIBLE);
        } else if (tag == 3) {
            submit();
        }
    }

    private void submit() {
        String name = title.getText().toString().trim();
        if (name.isEmpty()) { title.setError(a.getString(R.string.field_title)); return; }
        int pos = Math.max(0, Math.min(TYPES.length - 1, type.getSelectedItemPosition()));
        String text = body.getText().toString(), selected = TYPES[pos];
        boolean handOff = dispatchBox != null && dispatchBox.isChecked();
        org.json.JSONArray tagArr = new org.json.JSONArray();
        for (String t : tags.getText().toString().split("[,，]")) if (!t.trim().isEmpty()) tagArr.put(t.trim());
        positive.setEnabled(false);
        com.masteryip.arkstudio.ui.Async.run(a,
                () -> a.api.post("/api/units", new JSONObject()
                        .put("type", selected).put("title", name).put("body", text).put("tags", tagArr)),
                result -> {
                    dialog.dismiss();
                    done.run();
                    JSONObject unit = result.optJSONObject("unit");
                    if (unit != null) {
                        String uid = unit.optString("uid");
                        if (handOff && !uid.isEmpty()) new SessionDialogs(a).launch(uid);
                        else if (UiModeStore.isSimpleMode(a, a.session)) {
                            a.startActivity(SimpleFeedDetailActivity.intentForUnit(
                                    a, a.session.projectId, a.session.projectName, uid, name, selected));
                        } else ReviewUi.openUnit(a, uid, selected);
                    }
                },
                error -> { positive.setEnabled(true); a.toastError(error); });
    }
}
