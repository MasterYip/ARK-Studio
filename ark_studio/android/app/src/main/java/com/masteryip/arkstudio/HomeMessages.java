/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.NeedsInbox;
import com.masteryip.arkstudio.ui.ActionSheet;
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
        boolean allowDoneSessions = com.masteryip.arkstudio.model.SimpleFeedModel.isBoardDoneUnreadEnabled(board);
        JSONArray entries = NeedsInbox.merge(needs, groups, assigned, replies, unread, allowDoneSessions);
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
        LinearLayout titleRow = Ui.row(a);
        if (item.optBoolean("new", false)) {
            titleRow.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        }
        titleRow.addView(Ui.oneLine(Ui.label(a, name, 14, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
        card.addView(titleRow);
        switch (kind) {
            case "assigned":
                if (uid.isEmpty()) return;
                card.addView(Ui.small(a, uid + " · " + Labels.of(a, item.optString("status"))));
                Ui.clickable(card, v -> ReviewUi.openUnit(a, uid, item.optString("type")));
                String assignedKey = ReviewUi.str(item, "key");
                if (assignedKey.isEmpty()) assignedKey = "a:" + uid;
                final String targetAssignedKey = assignedKey;
                List<ActionSheet.Item> assignedExtra = new ArrayList<>();
                if (!"read_only".equals(a.session.permission)) {
                    boolean assignedNew = item.optBoolean("new", false);
                    assignedExtra.add(ActionSheet.Item.of(
                            assignedNew ? NodeMenu.ID_MARK_READ : NodeMenu.ID_MARK_UNREAD,
                            a.getString(assignedNew ? R.string.badge_mark_read : R.string.badge_mark_unread),
                            R.drawable.ic_pulse_check, 0,
                            () -> BadgeStore.get().setUnitUnread(a, targetAssignedKey, !assignedNew, () -> {
                                a.toast(a.getString(assignedNew ? R.string.badge_marked_read : R.string.badge_marked_unread));
                                refresh.run();
                            })));
                }
                if (!a.session.isReadOnly()) {
                    assignedExtra.add(ActionSheet.Item.of("clear_assigned", a.getString(R.string.needs_clear),
                            R.drawable.ic_pulse_check, 0, () -> Async.run(a, () -> a.api.post("/api/needs/seen",
                                    new JSONObject().put("clear", new JSONArray().put(targetAssignedKey))), ok -> {
                                a.toast(a.getString(R.string.needs_cleared));
                                BadgeStore.get().invalidate();
                                BadgeStore.get().refresh(a.session, a.api, true);
                                refresh.run();
                            }, a::toastError)));
                    List<ReviewUi.Action> actions = new ArrayList<>();
                    actions.add(new ReviewUi.Action(R.drawable.ic_pulse_check,
                            a.getString(R.string.needs_clear), false, v -> {
                        v.setEnabled(false);
                        Async.run(a, () -> a.api.post("/api/needs/seen",
                                new JSONObject().put("clear", new JSONArray().put(targetAssignedKey))), ok -> {
                            a.toast(a.getString(R.string.needs_cleared));
                            BadgeStore.get().invalidate();
                            BadgeStore.get().refresh(a.session, a.api, true);
                            refresh.run();
                        }, err -> {
                            v.setEnabled(true);
                            a.toastError(err);
                        });
                    }));
                    card.addView(ReviewUi.actionBar(a, actions));
                }
                NodeMenu.attach(a, card, item, assignedExtra);
                break;
            case "reply":
                String replyBody = ReviewUi.str(item, "body");
                TextView preview = Ui.small(a, replyBody);
                preview.setMaxLines(3);
                preview.setEllipsize(android.text.TextUtils.TruncateAt.END);
                card.addView(preview);
                boolean agentReply = "agent_reply".equals(item.optString("kind")) && !item.optString("target").isEmpty();
                if (agentReply) {
                    Ui.clickable(card, v -> AgentConversationActivity.open(a, item));
                } else Ui.clickable(card, v -> replyDialog(a, item, name, refresh));
                ActionSheet.bindLongPress(card, () -> {
                    ActionSheet.Builder sheet = ActionSheet.with(a)
                            .title(name)
                            .subtitle(replyBody);
                    if (agentReply) {
                        sheet.add(ActionSheet.Item.of("open_conv", a.getString(R.string.cm_open_conversation),
                                R.drawable.ic_web_message, 1,
                                () -> AgentConversationActivity.open(a, item)));
                    } else if (!a.session.isReadOnly()) {
                        sheet.add(ActionSheet.Item.of("reply", a.getString(R.string.cm_reply),
                                R.drawable.ic_web_reply, 1,
                                () -> replyDialog(a, item, name, refresh)));
                    }
                    if (!uid.isEmpty()) {
                        sheet.add(ActionSheet.Item.of("open_unit", a.getString(R.string.ni_details),
                                R.drawable.ic_web_overview, 1,
                                () -> ReviewUi.openUnit(a, uid, item.optString("type"))));
                        sheet.add(ActionSheet.Item.of("node_actions", a.getString(R.string.ni_actions),
                                R.drawable.ic_web_more, 1,
                                () -> NodeMenu.show(a, card, item, true)));
                    }
                    if (!replyBody.isEmpty()) {
                        sheet.add(ActionSheet.Item.of("copy_text", a.getString(R.string.cm_copy_text),
                                R.drawable.ic_web_copy, 2, () -> {
                                    ActionSheet.copyToClipboard(a, "Reply", replyBody);
                                    a.toast(a.getString(R.string.cm_copied_plain));
                                }));
                    }
                    sheet.show();
                });
                break;
            case "session":
                String id = ReviewUi.str(item, "id");
                if (id.isEmpty()) return;
                String state = ReviewUi.str(item, "state");
                if (!state.isEmpty()) {
                    titleRow.addView(Ui.chip(a, Labels.of(a, state),
                            Ui.statusColor(a, state), Ui.statusSoft(a, state)));
                }
                String reason = ReviewUi.str(item, "reason");
                String previewText = ReviewUi.str(item, "preview");
                String summary = !reason.isEmpty() ? reason : previewText;
                if (!summary.isEmpty()) {
                    TextView sub = Ui.small(a, summary);
                    sub.setMaxLines(2);
                    sub.setEllipsize(android.text.TextUtils.TruncateAt.END);
                    card.addView(sub);
                }
                Ui.clickable(card, v -> a.startActivity(RunActivity.intent(a, id, name)));
                SessionMenu.attach(a, card, item, null, true, refresh, refresh);
                List<ReviewUi.Action> sessionActions = new ArrayList<>();
                JSONArray approvals = item.optJSONArray("approvals");
                JSONObject firstApproval = approvals != null && approvals.length() > 0 ? approvals.optJSONObject(0) : null;
                if (firstApproval != null && !a.session.isReadOnly()) {
                    String approvalId = ReviewUi.str(firstApproval, "id");
                    if (!approvalId.isEmpty()) {
                        sessionActions.add(new ReviewUi.Action(R.drawable.ic_pulse_check,
                                a.getString(R.string.needs_approve), true, v -> {
                            v.setEnabled(false);
                            Async.run(a, () -> a.api.post(
                                    "/api/agent-sessions/" + ArkClient.enc(id) + "/approvals/" + ArkClient.enc(approvalId),
                                    new JSONObject().put("decision", "allow").put("message", "")), ok -> {
                                a.toast(a.getString(R.string.needs_approved));
                                BadgeStore.get().refresh(a.session, a.api, true);
                                refresh.run();
                            }, err -> {
                                v.setEnabled(true);
                                a.toastError(err);
                            });
                        }));
                    }
                }
                if (!a.session.isReadOnly()) {
                    sessionActions.add(new ReviewUi.Action(R.drawable.ic_web_send,
                            a.getString(R.string.needs_continue), false,
                            v -> continueSessionDialog(a, id, name, refresh)));
                }
                if (!"read_only".equals(a.session.permission)) {
                    sessionActions.add(new ReviewUi.Action(R.drawable.ic_pulse_check,
                            a.getString(R.string.badge_mark_read), false, v -> {
                        v.setEnabled(false);
                        BadgeStore.get().markSessionSeen(a.session, a.api, id);
                        refresh.run();
                    }));
                }
                if (!sessionActions.isEmpty()) {
                    card.addView(ReviewUi.actionBar(a, sessionActions));
                }
                break;
        }
        group.addView(card);
        group.addView(Ui.divider(a));
    }

    private static void continueSessionDialog(BaseActivity a, String id, String title, Runnable refresh) {
        EditText draft = Ui.multiline(a, a.getString(R.string.composer_hint));
        AlertDialog dialog = new ArkDialogs.Platform(a)
                .setTitle(title)
                .setView(draft)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.send, null)
                .create();
        dialog.show();
        Button send = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        send.setOnClickListener(v -> {
            String text = draft.getText().toString().trim();
            if (text.isEmpty()) {
                draft.setError(a.getString(R.string.required));
                return;
            }
            send.setEnabled(false);
            draft.setEnabled(false);
            dialog.setCancelable(false);
            Async.run(a, () -> a.api.replyToSession(id, text), result -> {
                dialog.dismiss();
                a.toast(a.getString(R.string.run_answer_sent));
                BadgeStore.get().markSessionSeen(a.session, a.api, id);
                refresh.run();
            }, err -> {
                draft.setEnabled(true);
                send.setEnabled(true);
                dialog.setCancelable(true);
                a.toastError(err);
            });
        });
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
