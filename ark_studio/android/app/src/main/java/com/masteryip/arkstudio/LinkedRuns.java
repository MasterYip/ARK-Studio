package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.widget.Button;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.model.Transcript;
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
            Async.run(a, () -> a.api.get("/api/agent-sessions"), result -> {
                button.setEnabled(true);
                List<JSONObject> matches = Transcript.sortSessions(result.optJSONArray("sessions"));
                matches.removeIf(s -> !Transcript.linkedTo(s, uid) || s.optString("id").isEmpty());
                AlertDialog.Builder dialog = new ArkDialogs.Platform(a)
                        .setTitle(R.string.linked_sessions).setNegativeButton(R.string.cancel, null);
                if (matches.isEmpty()) {
                    dialog.setMessage(R.string.no_linked_sessions);
                } else {
                    String[] titles = new String[matches.size()];
                    for (int i = 0; i < titles.length; i++) {
                        JSONObject s = matches.get(i);
                        titles[i] = s.optString("title", s.optString("id")) + "\n"
                                + RunActivity.statusLabel(a, s.optString("status")) + " · " + s.optString("id");
                    }
                    dialog.setItems(titles, (d, i) -> {
                        JSONObject s = matches.get(i);
                        a.startActivity(RunActivity.intent(a, s.optString("id"), s.optString("title")));
                    });
                }
                dialog.show();
            }, error -> {
                button.setEnabled(true);
                a.toastError(error);
            });
        });
        return button;
    }
}
