package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/** Project-scoped assignments, replies and waiting sessions from the same inbox as Web Home. */
final class HomeMessages {
    private static final int FIRST = 6;

    static void load(ShellActivity a, LinearLayout section, String project) {
        load(a, section, project, false);
    }

    private static void load(ShellActivity a, LinearLayout section, String project, boolean fresh) {
        ArkClient api = a.api;
        String path = "/api/me/board?project=" + ArkClient.enc(project) + (fresh ? "&fresh=1" : "");
        Async.run(a, () -> api.get(path), result -> {
            if (!section.isAttachedToWindow()) return;
            section.removeAllViews();
            JSONArray projects = result.optJSONArray("projects");
            for (int i = 0; projects != null && i < projects.length(); i++) {
                JSONObject entry = projects.optJSONObject(i);
                if (entry == null || !project.equals(entry.optString("id"))) continue;
                JSONObject groups = entry.optJSONObject("groups");
                if (groups == null) return;
                Runnable refresh = () -> load(a, section, project, true);
                group(a, section, groups.optJSONArray("assigned"), "assigned", R.string.notify_kind_assigned, refresh);
                group(a, section, groups.optJSONArray("reply"), "reply", R.string.home_replies, refresh);
                group(a, section, groups.optJSONArray("session"), "session", R.string.nav_runs, refresh);
                return;
            }
        }, error -> {
            if (!section.isAttachedToWindow() || error.getStatus() == 404) return;
            section.removeAllViews();
            section.addView(BaseActivity.stateView(a, error, () -> load(a, section, project)));
        });
    }

    private static void group(ShellActivity a, LinearLayout section, JSONArray items, String kind,
                              int heading, Runnable refresh) {
        JSONArray questions = new JSONArray();
        List<JSONObject> list = new ArrayList<>();
        for (int i = 0; items != null && i < items.length(); i++) {
            JSONObject item = items.optJSONObject(i);
            if (item == null || ("reply".equals(kind) && !item.optBoolean("new"))) continue;
            if ("session".equals(kind) && "waiting".equals(item.optString("state"))) questions.put(item);
            else list.add(item);
        }
        if (questions.length() > 0) RunQuestions.render(a, section, questions, refresh);
        if (list.isEmpty()) return;
        section.addView(HomePulse.caption(a, heading), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 10, 0, 3));
        LinearLayout cards = Ui.column(a);
        section.addView(cards);
        for (int i = 0; i < Math.min(FIRST, list.size()); i++) card(a, cards, kind, list.get(i), refresh);
        if (list.size() > FIRST) {
            Button more = Ui.button(a, a.getString(R.string.needs_show_all, list.size()), false, false);
            cards.addView(more);
            more.setOnClickListener(v -> {
                cards.removeView(more);
                for (int i = FIRST; i < list.size(); i++) card(a, cards, kind, list.get(i), refresh);
            });
        }
    }

    private static void card(ShellActivity a, LinearLayout group, String kind, JSONObject item, Runnable refresh) {
        String uid = ReviewUi.str(item, "uid");
        String title = ReviewUi.str(item, "title");
        String name = title.isEmpty() ? item.optString("author_name", uid) : title;
        LinearLayout card = Ui.column(a);
        int pad = Ui.dp(a, 7);
        card.setPadding(0, pad, 0, pad);
        card.setMinimumHeight(Ui.dp(a, 48));
        card.addView(Ui.label(a, name, 14, Ui.text(a), true));
        switch (kind) {
            case "assigned":
                if (uid.isEmpty()) return;
                card.addView(Ui.small(a, uid + " · " + Labels.of(a, item.optString("status"))));
                Ui.clickable(card, v -> ReviewUi.openUnit(a, uid, item.optString("type")));
                break;
            case "reply":
                TextView preview = Ui.small(a, ReviewUi.str(item, "body"));
                preview.setMaxLines(3);
                preview.setEllipsize(android.text.TextUtils.TruncateAt.END);
                card.addView(preview);
                Ui.clickable(card, v -> replyDialog(a, item, name, refresh));
                break;
            case "session":
                String id = ReviewUi.str(item, "id");
                if (id.isEmpty()) return;
                String reason = ReviewUi.str(item, "reason");
                if (!reason.isEmpty()) card.addView(Ui.small(a, reason));
                Ui.clickable(card, v -> a.startActivity(RunActivity.intent(a, id, name)));
                break;
        }
        group.addView(card);
        group.addView(Ui.divider(a));
    }

    private static void replyDialog(ShellActivity a, JSONObject item, String title, Runnable refresh) {
        String uid = ReviewUi.str(item, "uid");
        boolean agent = "agent_reply".equals(item.optString("kind"));
        EditText draft = Ui.multiline(a, a.getString(R.string.home_reply));
        AlertDialog.Builder dialog = new AlertDialog.Builder(a).setTitle(title).setMessage(ReviewUi.str(item, "body"))
                .setNegativeButton(android.R.string.cancel, null);
        if (!uid.isEmpty()) dialog.setNeutralButton(R.string.open,
                (d, w) -> ReviewUi.openUnit(a, uid, item.optString("type")));
        boolean canReply = !a.session.isReadOnly() && (agent || !uid.isEmpty());
        if (canReply) dialog.setView(draft).setPositiveButton(R.string.send, null);
        AlertDialog editor = dialog.show();
        if (!canReply) return;
        Button send = editor.getButton(AlertDialog.BUTTON_POSITIVE);
        send.setOnClickListener(v -> {
            String text = draft.getText().toString().trim();
            if (text.isEmpty()) {
                draft.setError(a.getString(R.string.required));
                return;
            }
            draft.setEnabled(false);
            send.setEnabled(false);
            editor.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(false);
            if (!uid.isEmpty()) editor.getButton(AlertDialog.BUTTON_NEUTRAL).setEnabled(false);
            editor.setCancelable(false);
            ArkClient api = a.api;
            Async.run(a, () -> {
                JSONObject body = new JSONObject().put("body", text);
                if (agent) {
                    body.put("target", item.optString("target", "mine"));
                    if (!uid.isEmpty()) body.put("unit", uid);
                    return api.post("/api/agent-messages", body);
                }
                body.put("kind", "comment").put("reply_to", item.get("id"));
                return api.post("/api/units/" + ArkClient.enc(uid) + "/comments", body);
            }, ok -> {
                editor.dismiss();
                a.toast(a.getString(R.string.home_reply_sent));
                Async.run(a, () -> api.post("/api/needs/seen", new JSONObject().put("items",
                        new JSONArray().put(item.getString("key")))), seen -> refresh.run(), a::toastError);
            }, error -> {
                draft.setEnabled(true);
                send.setEnabled(true);
                editor.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(true);
                if (!uid.isEmpty()) editor.getButton(AlertDialog.BUTTON_NEUTRAL).setEnabled(true);
                editor.setCancelable(true);
                a.toastError(error);
            });
        });
    }

    private HomeMessages() {}
}
