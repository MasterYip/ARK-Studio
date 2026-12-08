/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

/** Home's waiting-session cards use the same questions and open decision links as the web board. */
final class RunQuestions {
    static void render(BaseActivity a, LinearLayout parent, JSONArray items, Runnable refresh) {
        boolean heading = false;
        for (int i = 0; items != null && i < items.length(); i++) {
            JSONObject item = items.optJSONObject(i);
            if (item == null || !"waiting".equals(item.optString("state", item.optString("outcome")))) continue;
            String id = item.optString("id");
            if (id.isEmpty()) continue;
            if (!heading) parent.addView(Ui.heading(a, a.getString(R.string.run_questions)));
            heading = true;
            String title = item.optString("title", id);
            LinearLayout card = Ui.card(a);
            LinearLayout head = Ui.row(a);
            if (item.optBoolean("new", true)) {
                head.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
            }
            TextView name = Ui.label(a, title, 16, Ui.accent(a), true);
            name.setOnClickListener(v -> a.startActivity(RunActivity.intent(a, id, title)));
            head.addView(name, Ui.lp(0, Ui.WRAP, 1));
            card.addView(head);
            if (!decisionLinks(a, card, item.optJSONArray("decisions"))) {
                JSONArray questions = item.optJSONArray("questions");
                if (questions == null || questions.length() == 0) card.addView(Ui.body(a, item.optString("reason")));
                for (int q = 0; questions != null && q < Math.min(5, questions.length()); q++) {
                    card.addView(Ui.body(a, questions.optString(q)));
                }
            }
            LinearLayout actions = Ui.row(a);
            Button reply = Ui.button(a, a.getString(R.string.run_reply), true, false);
            reply.setEnabled(!a.session.isReadOnly());
            reply.setOnClickListener(v -> reply(a, id, title, refresh));
            actions.addView(reply, Ui.lp(0, Ui.WRAP, 1));
            Button handled = Ui.button(a, a.getString(R.string.run_handled), false, false);
            handled.setEnabled(!"read_only".equals(a.session.permission));
            handled.setOnClickListener(v -> {
                handled.setEnabled(false);
                Async.run(a, () -> a.api.post("/api/agent-sessions/notices",
                        new JSONObject().put("seen", new JSONArray().put(id))), ok -> {
                    BadgeStore.get().markSessionSeen(a.session, a.api, id);
                    card.setVisibility(View.GONE);
                    refresh.run();
                }, err -> {
                    handled.setEnabled(true);
                    a.toastError(err);
                });
            });
            actions.addView(handled, Ui.lp(0, Ui.WRAP, 1));
            card.addView(actions);
            SessionMenu.attach(a, card, item, null, true, refresh, refresh);
            parent.addView(card);
        }
    }

    private static boolean decisionLinks(BaseActivity a, LinearLayout card, JSONArray decisions) {
        boolean added = false;
        for (int i = 0; decisions != null && i < decisions.length(); i++) {
            JSONObject d = decisions.optJSONObject(i);
            if (d == null || d.optString("uid").isEmpty() || !d.optBoolean("open", true)) continue;
            String uid = d.optString("uid");
            TextView link = Ui.label(a, uid + " · " + d.optString("title"), 14, Ui.accent(a), false);
            link.setMinHeight(Ui.dp(a, 44));
            Ui.clickable(link, v -> a.startActivity(NodeActivity.intent(a, uid)));
            NodeMenu.attach(a, link, d);
            card.addView(link);
            added = true;
        }
        return added;
    }

    private static void reply(BaseActivity a, String id, String title, Runnable refresh) {
        EditText draft = Ui.multiline(a, a.getString(R.string.composer_hint));
        AlertDialog dialog = new ArkDialogs.Platform(a).setTitle(title).setView(draft)
                .setNegativeButton(R.string.cancel, null).setPositiveButton(R.string.send, null).create();
        dialog.show();
        Button send = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        send.setOnClickListener(v -> {
            String text = draft.getText().toString().trim();
            if (text.isEmpty()) return;
            send.setEnabled(false);
            draft.setEnabled(false);
            dialog.setCancelable(false);
            dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(false);
            Async.run(a, () -> a.api.replyToSession(id, text), result -> {
                dialog.dismiss();
                JSONObject steer = result.optJSONObject("steer");
                boolean queued = steer != null && "queued".equals(steer.optString("status"));
                a.toast(a.getString(queued ? R.string.run_answer_queued : R.string.run_answer_sent));
                refresh.run();
            }, err -> {
                draft.setEnabled(true);
                send.setEnabled(true);
                dialog.setCancelable(true);
                dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(true);
                a.toastError(err);
            });
        });
    }
}
