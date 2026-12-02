package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.NeedsInbox;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/** Project-scoped assignments, replies and waiting sessions from the same inbox as Web Home. */
final class HomeMessages {
    static JSONArray entries(ArkClient api, String project, JSONArray needs, boolean fresh)
            throws Exception {
        return entries(api::get, project, needs, fresh);
    }

    interface Source {
        JSONObject get(String path) throws ApiException;
    }

    static JSONArray entries(Source source, String project, JSONArray needs, boolean fresh)
            throws Exception {
        String boardPath =
                "/api/me/board?project=" + ArkClient.enc(project) + (fresh ? "&fresh=1" : "");
        Feeds feeds = new Feeds(source);
        JSONObject groups = null;
        JSONObject board = feeds.get(boardPath);
        for (JSONObject entry :
                SessionThread.objects(board == null ? null : board.optJSONArray("projects"))) {
            if (project.equals(entry.optString("id"))) {
                groups = entry.optJSONObject("groups");
                break;
            }
        }
        JSONArray assigned = feeds.field("/api/needs/assigned", "items");
        JSONArray replies = feeds.field("/api/needs/replies", "items");
        if (groups == null && assigned == null && replies == null && feeds.failure != null)
            throw feeds.failure;
        JSONArray unread = feeds.field("/api/needs/new", "new_keys");
        JSONArray entries = NeedsInbox.merge(needs, groups, assigned, replies, unread);
        List<String> missing = new ArrayList<>(NeedsInbox.missingLines(entries));
        for (int start = 0; start < missing.size(); start += 100) {
            List<String> part = missing.subList(start, Math.min(missing.size(), start + 100));
            String path = "/api/units/batch?units=" + ArkClient.enc(String.join(",", part));
            JSONArray units = feeds.field(path, "units");
            if (units == null) break;
            NeedsInbox.enrichLines(entries, units);
        }
        return entries;
    }

    private static final class Feeds {
        final Source source;
        ApiException failure;

        Feeds(Source source) {
            this.source = source;
        }

        JSONArray field(String path, String name) throws ApiException {
            JSONObject response = get(path);
            return response == null ? null : response.optJSONArray(name);
        }

        JSONObject get(String path) throws ApiException {
            try {
                return source.get(path);
            } catch (ApiException error) {
                if (error.getStatus() == 401 || "MOBILE_PROJECT_CHANGED".equals(error.getCode()))
                    throw error;
                if (failure == null || failure.getStatus() == 404) failure = error;
                return null;
            }
        }
    }

    static android.view.View entry(BaseActivity a, String kind, JSONObject item, Runnable refresh) {
        LinearLayout group = Ui.column(a);
        if ("session".equals(kind) && "waiting".equals(item.optString("state")))
            RunQuestions.render(a, group, new JSONArray().put(item), refresh);
        else card(a, group, kind, item, refresh);
        return group;
    }

    private static void card(
            BaseActivity a, LinearLayout group, String kind, JSONObject item, Runnable refresh) {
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
                if ("agent_reply".equals(item.optString("kind")) && !item.optString("target").isEmpty()) {
                    Ui.clickable(card, v -> AgentConversationActivity.open(a,item));
                } else Ui.clickable(card, v -> replyDialog(a, item, name, refresh));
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

    private static void replyDialog(
            BaseActivity a, JSONObject item, String title, Runnable refresh) {
        String uid = ReviewUi.str(item, "uid");
        boolean agent = "agent_reply".equals(item.optString("kind"));
        EditText draft = Ui.multiline(a, a.getString(R.string.home_reply));
        AlertDialog.Builder dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(title)
                        .setMessage(ReviewUi.str(item, "body"))
                        .setNegativeButton(android.R.string.cancel, null);
        if (!uid.isEmpty())
            dialog.setNeutralButton(
                    R.string.open, (d, w) -> ReviewUi.openUnit(a, uid, item.optString("type")));
        boolean canReply = !a.session.isReadOnly() && (agent || !uid.isEmpty());
        if (canReply) dialog.setView(draft).setPositiveButton(R.string.send, null);
        AlertDialog editor = dialog.show();
        if (!canReply) return;
        Button send = editor.getButton(AlertDialog.BUTTON_POSITIVE);
        send.setOnClickListener(
                v -> {
                    String text = draft.getText().toString().trim();
                    if (text.isEmpty()) {
                        draft.setError(a.getString(R.string.required));
                        return;
                    }
                    draft.setEnabled(false);
                    send.setEnabled(false);
                    editor.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(false);
                    if (!uid.isEmpty())
                        editor.getButton(AlertDialog.BUTTON_NEUTRAL).setEnabled(false);
                    editor.setCancelable(false);
                    ArkClient api = a.api;
                    Async.run(
                            a,
                            () -> {
                                JSONObject body = new JSONObject().put("body", text);
                                if (agent) {
                                    body.put("target", item.optString("target", "mine"));
                                    if (!uid.isEmpty()) body.put("unit", uid);
                                    return api.post("/api/agent-messages", body);
                                }
                                body.put("kind", "comment").put("reply_to", item.get("id"));
                                return api.post(
                                        "/api/units/" + ArkClient.enc(uid) + "/comments", body);
                            },
                            ok -> {
                                editor.dismiss();
                                a.toast(a.getString(R.string.home_reply_sent));
                                Async.run(
                                        a,
                                        () ->
                                                api.post(
                                                        "/api/needs/seen",
                                                        new JSONObject()
                                                                .put(
                                                                        "items",
                                                                        new JSONArray()
                                                                                .put(
                                                                                        item
                                                                                                .getString(
                                                                                                        "key")))),
                                        seen -> refresh.run(),
                                        a::toastError);
                            },
                            error -> {
                                draft.setEnabled(true);
                                send.setEnabled(true);
                                editor.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(true);
                                if (!uid.isEmpty())
                                    editor.getButton(AlertDialog.BUTTON_NEUTRAL).setEnabled(true);
                                editor.setCancelable(true);
                                a.toastError(error);
                            });
                });
    }

    private HomeMessages() {}
}
