/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Board;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

/** Task detail: status change ({@code PATCH /api/units/{uid}}) and notes linked to the task. */
public class TaskActivity extends NodeActivity {
    public static Intent intent(Context c, String uid) {
        return new Intent(c, TaskActivity.class).putExtra(EXTRA_UID, uid);
    }

    @Override
    protected void render() {
        titleView.setText(uid + " · " + getString(R.string.task));
        setSubtitle(session.projectName);
        header(this, content, unit);
        LinearLayout actions = Ui.row(this);
        content.addView(actions, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
        Button status = Ui.button(this, getString(R.string.change_status), true, false);
        status.setEnabled(!session.isReadOnly());
        status.setOnClickListener(v -> chooseStatus());
        actions.addView(status, Ui.margins(this, 0, Ui.WRAP, 0, 0, 6, 0));
        ((LinearLayout.LayoutParams) status.getLayoutParams()).weight = 1;
        Button edit = editButton();
        actions.addView(edit, Ui.margins(this, 0, Ui.WRAP, 0, 0, 6, 0));
        ((LinearLayout.LayoutParams) edit.getLayoutParams()).weight = 1;
        Button runs = LinkedRuns.addButton(this, actions, uid);
        runs.setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
        if (session.isReadOnly()) content.addView(Ui.small(this, getString(R.string.read_only_hint)));
        ReviewUi.unitReview(this, content, unit);
        LinkedRuns.attachAutoResearch(this, content, uid, "task");
        factsGrid(this, content, unit);
        provenance(this, content, unit);
        body(this, content, unit);
        ReviewUi.commentBox(this, content, unit, this::changed);
        if (!session.isReadOnly()) noteComposer();
        metadataSections(this, content, unit);
        links(this, content, unit);
        media(this, content, unit);
        activitySection(this, content, unit);
    }

    private void chooseStatus() {
        String currentStatus = unit.optString("status", "inbox");
        String[] labels = new String[Board.STATUSES.size()];
        int checked = -1;
        for (int i = 0; i < labels.length; i++) {
            labels[i] = TasksPage.statusLabel(this, Board.STATUSES.get(i));
            if (Board.STATUSES.get(i).equals(currentStatus)) checked = i;
        }
        ActionSheet.choose(this, R.string.change_status, labels, checked, which -> {
            String next = Board.STATUSES.get(which);
            if (!next.equals(currentStatus)) setStatus(next);
        });
    }

    private void setStatus(String status) {
        call(com.masteryip.arkstudio.ui.Async.patchKv(api, "/api/units/" + ArkClient.enc(uid), "status", status),
                result -> {
                    toast(getString(R.string.status_changed, TasksPage.statusLabel(this, status)));
                    reload();
                });
    }

    private void noteComposer() {
        content.addView(Ui.heading(this, getString(R.string.add_note)));
        EditText note = Ui.multiline(this, getString(R.string.note_hint));
        content.addView(note);
        Button save = Ui.button(this, getString(R.string.add_note), false, false);
        save.setOnClickListener(v -> {
            String text = note.getText().toString().trim();
            if (text.isEmpty()) return;
            save.setEnabled(false);
            call(com.masteryip.arkstudio.ui.Async.post(api, "/api/units", Board.noteFor(unit, text)), result -> {
                note.setText("");
                save.setEnabled(true);
                toast(getString(R.string.note_added));
                reload();
            });
            save.postDelayed(() -> save.setEnabled(true), 4000);
        });
        content.addView(save, Ui.lp(Ui.MATCH, Ui.WRAP));
        content.addView(Ui.small(this, getString(R.string.note_explainer)));
    }
}
