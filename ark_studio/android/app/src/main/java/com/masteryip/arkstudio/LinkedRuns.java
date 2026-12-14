/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.widget.Button;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.List;

/** Sessions attached to a unit, including secondary links made after launch. */
final class LinkedRuns {
    static Button addButton(BaseActivity a, LinearLayout content, String uid) {
        Button button = Ui.button(a, a.getString(R.string.linked_sessions), false, false);
        content.addView(button);
        button.setOnClickListener(v -> {
            button.setEnabled(false);
            Async.run(a, Async.get(a.api, "/api/agent-sessions"), result -> {
                button.setEnabled(true);
                List<JSONObject> matches = Transcript.sortSessions(result.optJSONArray("sessions"));
                matches.removeIf(s -> !Transcript.linkedTo(s, uid) || s.optString("id").isEmpty());
                if (matches.isEmpty()) {
                    new ArkDialogs.Platform(a)
                            .setTitle(R.string.linked_sessions)
                            .setMessage(R.string.no_linked_sessions)
                            .setNegativeButton(R.string.cancel, null)
                            .show();
                } else {
                    ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.linked_sessions);
                    for (int i = 0; i < matches.size(); i++) {
                        JSONObject s = matches.get(i);
                        String id = s.optString("id");
                        String title = s.optString("title", id);
                        String sub = RunActivity.statusLabel(a, Transcript.shownStatus(s)) + " · " + id;
                        sheet.add(ActionSheet.Item.of(
                                        "session_" + i,
                                        title,
                                        0,
                                        0,
                                        () -> a.startActivity(RunActivity.intent(a, id, s.optString("title"))))
                                .withSubtitle(sub));
                    }
                    sheet.show();
                }
            }, error -> {
                button.setEnabled(true);
                a.toastError(error);
            });
        });
        return button;
    }
}
