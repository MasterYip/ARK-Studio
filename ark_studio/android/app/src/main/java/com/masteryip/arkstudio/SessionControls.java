/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Labels;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

final class SessionControls {
    private final RunActivity a;
    private final String path;
    private final String id;
    private final SessionDialogs dialogs;
    private final SessionAttachments context;

    SessionControls(RunActivity activity, String sessionId) {
        a = activity;
        id = sessionId;
        path = "/api/agent-sessions/" + ArkClient.enc(id);
        dialogs = new SessionDialogs(a);
        context = new SessionAttachments(a, dialogs, path);
    }

    void restore(String saved) {
        context.restore(saved);
    }

    String saved() {
        return context.saved();
    }

    void clear() {
        context.clear();
    }

    int count() {
        return context.count();
    }

    void attach() {
        context.choose();
    }

    void pickImage(){context.pickImage();}
    String attachmentLabel(int index){return context.labelAt(index);}
    void removeAttachment(int index){context.removeAt(index);}

    void imageResult(int request, int result, Intent intent) {
        context.imageResult(request, result, intent);
    }

    void addExternalImageUri(android.net.Uri uri) {
        context.addExternalImageUri(uri);
    }

    JSONObject send(String text) throws Exception {
        JSONObject run = a.api.get(path).getJSONObject("session");
        String mode = Transcript.composerMode(run);
        boolean nextTurnOverride = a.shouldUseContinueForOptions(run);
        boolean useContinue = "continue".equals(mode) || nextTurnOverride;
        String endpoint = useContinue ? "continue" : mode;
        JSONObject body = new JSONObject().put("text", text).put("context", context.payload());
        if (useContinue) {
            a.applyOptions(run, body);
        }
        return a.api.post(path + "/" + endpoint, body);
    }

    private void menu(ActionSheet.Builder sheet, int label, int group, Runnable run) {
        sheet.add(ActionSheet.Item.of("m_" + label, a.getString(label), 0, group, run));
    }

    void switchSession() {
        dialogs.sessions(null);
    }

    @SuppressWarnings("unchecked")
    private static com.masteryip.arkstudio.ui.Async.Done<JSONObject> done(Object o) {
        return (com.masteryip.arkstudio.ui.Async.Done<JSONObject>) o;
    }

    private final class MenuOp
            implements Runnable,
                    com.masteryip.arkstudio.ui.Async.Done<JSONObject>,
                    java.util.function.Consumer<String> {
        final int op, arg;
        final Object a1, a2, a3;

        MenuOp(int op, Object a1, Object a2) { this(op, 0, a1, a2, null); }

        MenuOp(int op, int arg, Object a1, Object a2, Object a3) {
            this.op = op; this.arg = arg; this.a1 = a1; this.a2 = a2; this.a3 = a3;
        }

        @Override
        public void run() {
            switch (op) {
                case 0: new SessionProperties(a, (JSONObject) a1, (JSONObject) a2, SessionControls.this).show(); break;
                case 1: a.copyText(id); break;
                case 2: {
                    JSONObject transcript = (JSONObject) a2;
                    List<String> replies = new ArrayList<>();
                    for (JSONObject item : SessionThread.objects(transcript == null ? null : transcript.optJSONArray("items")))
                        if ("message".equals(item.optString("type")) && !"user".equals(item.optString("role")) && !item.optString("text").isEmpty()) replies.add(item.optString("text"));
                    if (replies.isEmpty()) a.toast(a.getString(R.string.session_empty)); else a.copyText(android.text.TextUtils.join("\n\n", replies));
                    break;
                }
                case 3: dialogs.sessions(null); break;
                case 4: dialogs.history(); break;
                case 5: agents((JSONObject) a2); break;
                case 6: queue((JSONObject) a1); break;
                case 7: approvals((JSONObject) a1); break;
                case 8: a.toggleRaw(); break;
                case 9: dialogs.prompt(R.string.session_rename, SessionDialogs.title((JSONObject) a1), new MenuOp(0, null, null)); break;
                case 10: dialogs.confirm(R.string.session_fork, SessionDialogs.title((JSONObject) a1), new MenuOp(14, a1, null)); break;
                case 11: dialogs.sideChat((JSONObject) a1, path); break;
                case 12: dialogs.confirm(R.string.session_relaunch, SessionDialogs.title((JSONObject) a1), new MenuOp(15, a1, null)); break;
                case 13: dialogs.confirm(R.string.session_archive, SessionDialogs.title((JSONObject) a1), new MenuOp(16, a1, null)); break;
                case 14: a.call(com.masteryip.arkstudio.ui.Async.postKv(a.api, path + "/fork", "mode", "fork"), new MenuOp(0, null, null)); break;
                case 15: a.call(com.masteryip.arkstudio.ui.Async.post(a.api, path + "/relaunch", null), new MenuOp(1, null, null)); break;
                case 16: a.call(com.masteryip.arkstudio.ui.Async.post(a.api, path + "/archive", null), new MenuOp(2, null, null)); break;
                case 17: dialogs.confirm(arg, (String) a1, new MenuOp(18, 0, a2, a3, null)); break;
                case 18: a.call(com.masteryip.arkstudio.ui.Async.postKv(a.api, (String) a1, "action", "send_now"), done(a2)); break;
                case 19: dialogs.prompt(R.string.session_edit, (String) a1, new MenuOp(1, 0, a2, a3, null)); break;
                case 20: a.call(com.masteryip.arkstudio.ui.Async.postKv(a.api, path + "/steer/reorder", "order", a1), done(a2)); break;
                case 21: dialogs.confirm(R.string.session_remove, (String) a1, new MenuOp(22, 0, a2, a3, null)); break;
                case 22: a.call(com.masteryip.arkstudio.ui.Async.delete(a.api, (String) a1), done(a2)); break;
                case 23: openApproval((JSONObject) a1, (JSONObject) a2, (String) a3); break;
                case 24: dialogs.confirm(arg, (String) a1, new MenuOp(25, 0, a2, a3, null)); break;
                case 25: a.call(com.masteryip.arkstudio.ui.Async.postKv(a.api, path + "/approvals/" + ArkClient.enc((String) a1), "decision", (String) a2), new MenuOp(3, null, null)); break;
                case 26: queueItem((JSONArray) a1, (JSONObject) a2); break;
                case 27: a.selectAgent((String) a1); break;
                case 28: dialogs.open((JSONObject) a1); break;
                default: break;
            }
        }

        @Override
        public void accept(String text) {
            if (op == 0) a.call(com.masteryip.arkstudio.ui.Async.patchKv(a.api, path, "title", text), new MenuOp(4, text, null));
            else if (op == 1) a.call(com.masteryip.arkstudio.ui.Async.patchKv(a.api, (String) a1, "text", text), done(a2));
        }

        @Override
        @SuppressWarnings("unchecked")
        public void ok(JSONObject data) {
            switch (op) {
                case 0: dialogs.open(data.optJSONObject("session")); break;
                case 1: {
                    JSONObject next = data.optJSONObject("session");
                    if (next != null && !id.equals(next.optString("id"))) dialogs.open(next); else a.reload();
                    break;
                }
                case 2: a.finish(); break;
                case 3: a.reload(); break;
                case 4: a.setSessionTitle((String) a1); a.reload(); break;
                case 5: {
                    JSONObject tool = data.optJSONObject("item");
                    if (tool != null) dialogs.message(Transcript.toolTitle(tool), Transcript.outputText(tool));
                    break;
                }
                case 6: {
                    List<SessionDialogs.SubagentRow> rows = (List<SessionDialogs.SubagentRow>) a1;
                    for (JSONObject child : SessionThread.objects(data.optJSONArray("sessions"))) {
                        if (id.equals(child.optString("parent_id"))) {
                            String st = child.optString("status", "");
                            rows.add(new SessionDialogs.SubagentRow(SessionDialogs.title(child), st, Labels.of(a, st), new MenuOp(28, child, null)));
                        }
                    }
                    dialogs.subagents(rows);
                    break;
                }
                case 7: queueChanged(data); break;
                default: break;
            }
        }
    }

    void populate(ActionSheet.Builder sheet, JSONObject run, JSONObject transcript) {
        if (run == null) return;
        menu(sheet, R.string.sw_props, 0, new MenuOp(0, run, transcript));
        if (!run.isNull("task_ref") && !run.optString("task_ref").isEmpty()) {
            sheet.add(ActionSheet.Item.of("task_ref", run.optString("task_ref") + " · " + a.getString(R.string.task),
                    0, 0, com.masteryip.arkstudio.ui.Async.start(a, TaskActivity.intent(a, run.optString("task_ref")))));
        }
        menu(sheet, R.string.sw_copy_id, 0, new MenuOp(1, run, null));
        menu(sheet, R.string.sw_copy_replies, 0, new MenuOp(2, run, transcript));
        menu(sheet, R.string.web_files, 0, com.masteryip.arkstudio.ui.Async.start(a, WorkspaceFilesActivity.forRun(a, id)));
        menu(sheet, R.string.session_switch, 1, new MenuOp(3, run, null));
        menu(sheet, R.string.session_history, 1, new MenuOp(4, run, null));
        menu(sheet, R.string.run_subagents, 1, new MenuOp(5, run, transcript));
        menu(sheet, R.string.session_queue, 1, new MenuOp(6, run, null));
        menu(sheet, R.string.session_approvals, 1, new MenuOp(7, run, null));
        menu(sheet, a.rawMode() ? R.string.run_chat_view : R.string.run_raw, 1, new MenuOp(8, run, null));
        if (a.session.isReadOnly()) return;
        menu(sheet, R.string.session_rename, 2, new MenuOp(9, run, null));
        menu(sheet, R.string.session_fork, 2, new MenuOp(10, run, null));
        menu(sheet, R.string.sw_side_chat, 2, new MenuOp(11, run, null));
        if (!Transcript.isActive(run)) {
            menu(sheet, R.string.session_relaunch, 2, new MenuOp(12, run, null));
            if (!"archived".equals(run.optString("status"))) menu(sheet, R.string.session_archive, 2, new MenuOp(13, run, null));
        }
        dialogs.managementMenu(sheet, run, Links.reloadRun(a), a::finish);
    }

    void agents(JSONObject transcript) {
        List<SessionDialogs.SubagentRow> rows = new ArrayList<>();
        com.masteryip.arkstudio.model.SessionActivityModel.Summary summary =
                com.masteryip.arkstudio.model.SessionActivityModel.summarize(transcript, null, null);
        for (com.masteryip.arkstudio.model.SessionActivityModel.Entry entry : summary.subagents) {
            if (entry.itemId.isEmpty()) continue;
            String label = entry.label.isEmpty() ? entry.itemId : entry.label;
            rows.add(new SessionDialogs.SubagentRow(label, entry.status, Labels.of(a, entry.status), new MenuOp(27, entry.itemId, null)));
        }
        a.call(com.masteryip.arkstudio.ui.Async.get(a.api, "/api/agent-sessions"), new MenuOp(6, rows, null));
    }

    void queue(JSONObject run) {
        JSONArray items = run.optJSONArray("steer_queue");
        List<SessionDialogs.Choice> rows = new ArrayList<>();
        for (JSONObject item : SessionThread.pendingSteers(items)) {
            String label = Labels.of(a, item.optString("status")) + " · " + item.optString("text");
            rows.add(new SessionDialogs.Choice(label, new MenuOp(26, items, item)));
        }
        dialogs.choices(R.string.session_queue, rows, false);
    }

    private void queueItem(JSONArray queue, JSONObject item) {
        if (a.session.isReadOnly()) {
            dialogs.message(a.getString(R.string.session_queue), item.optString("text"));
            return;
        }
        dialogs.choices(R.string.session_queue, queueActions(queue, item, new MenuOp(7, null, null)), false);
    }

    List<SessionDialogs.Choice> queueActions(
            JSONArray queue,
            JSONObject item,
            com.masteryip.arkstudio.ui.Async.Done<JSONObject> changed) {
        String text = item.optString("text");
        String key = item.optString("id");
        String url = path + "/steer/" + ArkClient.enc(key);
        if (a.session.isReadOnly()) return java.util.Collections.emptyList();
        String status = item.optString("status");
        List<SessionDialogs.Choice> rows = new ArrayList<>();
        if (key.isEmpty() || !("queued".equals(status) || "failed".equals(status))) return rows;
        int sendLabel = "failed".equals(status) ? R.string.retry : R.string.session_now;
        rows.add(dialogs.choice(sendLabel, new MenuOp(17, sendLabel, text, url, changed)));
        rows.add(dialogs.choice(R.string.session_edit, new MenuOp(19, 0, text, url, changed)));
        for (int direction : new int[] {-1, 1}) {
            JSONArray order = SessionThread.reordered(queue, key, direction);
            if (order != null)
                rows.add(dialogs.choice(direction < 0 ? R.string.session_up : R.string.session_down, new MenuOp(20, order, changed)));
        }
        rows.add(dialogs.choice(R.string.session_remove, new MenuOp(21, 0, text, url, changed)));
        return rows;
    }

    private void queueChanged(JSONObject data) {
        a.reload();
        JSONObject run = data.optJSONObject("session");
        if (run != null) queue(run);
    }

    void approvals(JSONObject run) {
        JSONObject approvals = run.optJSONObject("approvals");
        List<SessionDialogs.Choice> rows = new ArrayList<>();
        for (JSONObject req : SessionThread.objects(approvals == null ? null : approvals.optJSONArray("items"))) {
            String detail = req.optString("description", req.optString("tool")) + "\n"
                    + req.optString("command", req.optString("input", req.optString("path")));
            rows.add(new SessionDialogs.Choice(req.optString("status") + " · " + detail, new MenuOp(23, 0, run, req, detail)));
        }
        dialogs.choices(R.string.session_approvals, rows, false);
    }

    private void openApproval(JSONObject run, JSONObject req, String detail) {
        if (!"pending".equals(req.optString("status")) || !Transcript.isActive(run) || a.session.isReadOnly()) {
            dialogs.message(a.getString(R.string.session_approvals), detail);
            return;
        }
        String key = req.optString("request_id", req.optString("id"));
        List<SessionDialogs.Choice> actions = new ArrayList<>();
        for (String decision : new String[] {"allow", "deny", "always"}) {
            int title = "allow".equals(decision) ? R.string.run_allow_once
                    : "deny".equals(decision) ? R.string.run_deny : R.string.session_always;
            actions.add(dialogs.choice(title, new MenuOp(24, title, detail, key, decision)));
        }
        dialogs.choices(R.string.session_approvals, actions, false);
    }

    void toolImage(String id, int index, String agent) {
        a.call(
                () -> {
                    String data =
                            a.api.get(
                                            path
                                                    + "/transcript?item="
                                                    + ArkClient.enc(id)
                                                    + "&image="
                                                    + index
                                                    + "&agent="
                                                    + ArkClient.enc(agent))
                                    .optString("image");
                    int comma = data.indexOf(',');
                    if (!data.startsWith("data:image/") || comma < 0)
                        throw new IllegalArgumentException(
                                a.getString(R.string.session_attach_invalid));
                    byte[] bytes =
                            android.util.Base64.decode(
                                    data.substring(comma + 1), android.util.Base64.DEFAULT);
                    android.graphics.BitmapFactory.Options options =
                            new android.graphics.BitmapFactory.Options();
                    options.inJustDecodeBounds = true;
                    android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.length, options);
                    options.inJustDecodeBounds = false;
                    options.inSampleSize = 1;
                    while (Math.max(options.outWidth, options.outHeight) / options.inSampleSize
                            > 2048) options.inSampleSize *= 2;
                    android.graphics.Bitmap bitmap =
                            android.graphics.BitmapFactory.decodeByteArray(
                                    bytes, 0, bytes.length, options);
                    if (bitmap == null)
                        throw new IllegalArgumentException(
                                a.getString(R.string.session_attach_invalid));
                    return bitmap;
                },
                bitmap -> {
                    android.widget.ImageView view = new android.widget.ImageView(a);
                    view.setAdjustViewBounds(true);
                    view.setImageBitmap(bitmap);
                    view.setContentDescription(a.getString(R.string.session_tool_image, index));
                    new ArkDialogs.Platform(a)
                            .setTitle(a.getString(R.string.session_tool_image, index))
                            .setView(view)
                            .setPositiveButton(android.R.string.ok, null)
                            .show();
                });
    }

    void fullTool(String item, String agent) {
        a.call(com.masteryip.arkstudio.ui.Async.get(a.api, path + "/transcript?item=" + ArkClient.enc(item) + "&agent=" + ArkClient.enc(agent)),
                new MenuOp(5, null, null));
    }
}
