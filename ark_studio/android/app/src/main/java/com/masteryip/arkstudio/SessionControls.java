package com.masteryip.arkstudio;

import android.content.Intent;
import android.widget.PopupMenu;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Transcript;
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

    JSONObject send(String text) throws Exception {
        JSONObject run = a.api.get(path).getJSONObject("session");
        String mode = Transcript.composerMode(run);
        JSONObject body = new JSONObject().put("text", text).put("context", context.payload());
        if ("continue".equals(mode)) {
            a.applyOptions(run, body);
        }
        return a.api.post(path + "/" + mode, body);
    }

    private void menu(PopupMenu menu, int label, Runnable run) {
        menu.getMenu()
                .add(label)
                .setOnMenuItemClickListener(
                        item -> {
                            run.run();
                            return true;
                        });
    }

    void switchSession() {
        dialogs.sessions(null);
    }

    void populate(PopupMenu menu, JSONObject run, JSONObject transcript) {
        if (run == null) return;
        menu(menu, R.string.sw_props, () -> new SessionProperties(a, run, transcript,this).show());
        if (!run.isNull("task_ref")&&!run.optString("task_ref").isEmpty())
            menu.getMenu().add(run.optString("task_ref")+" · "+a.getString(R.string.task)).setOnMenuItemClickListener(it->{
                a.startActivity(TaskActivity.intent(a, run.optString("task_ref")));return true;
            });
        menu(menu,R.string.sw_copy_id,()->a.copyText(id));
        menu(menu,R.string.sw_copy_replies,()->{
            List<String> replies=new ArrayList<>();
            for(JSONObject item:SessionThread.objects(transcript==null?null:transcript.optJSONArray("items")))
                if("message".equals(item.optString("type"))&&!"user".equals(item.optString("role"))&&!item.optString("text").isEmpty())replies.add(item.optString("text"));
            if(replies.isEmpty()) a.toast(a.getString(R.string.session_empty));else a.copyText(android.text.TextUtils.join("\n\n",replies));
        });
        menu(menu, R.string.web_files, () -> a.startActivity(WorkspaceFilesActivity.forRun(a, id)));
        menu(menu, R.string.session_switch, () -> dialogs.sessions(null));
        menu(menu, R.string.session_history, dialogs::history);
        menu(menu, R.string.session_agent, () -> agents(transcript));
        menu(menu, R.string.session_queue, () -> queue(run));
        menu(menu, R.string.session_approvals, () -> approvals(run));
        menu(menu, a.rawMode() ? R.string.run_chat_view : R.string.run_raw, a::toggleRaw);
        if (a.session.isReadOnly()) return;
        menu(
                menu,
                R.string.session_rename,
                () ->
                        dialogs.prompt(
                                R.string.session_rename,
                                SessionDialogs.title(run),
                                name ->
                                        a.call(
                                                () ->
                                                        a.api.patch(
                                                                path,
                                                                new JSONObject()
                                                                        .put("title", name)),
                                                ok -> {
                                                    a.setSessionTitle(name);
                                                    a.reload();
                                                })));
        menu(menu,R.string.session_fork,()->dialogs.confirm(R.string.session_fork,SessionDialogs.title(run),
                ()->a.call(()->a.api.post(path+"/fork",new JSONObject().put("mode","fork")),result->dialogs.open(result.optJSONObject("session")))));
        menu(menu, R.string.sw_side_chat, () -> dialogs.sideChat(run, path));
        dialogs.managementMenu(menu, run, a::reload, a::finish);
        if (!Transcript.isActive(run)) {
            menu(
                    menu,
                    R.string.session_relaunch,
                    () ->
                            dialogs.confirm(
                                    R.string.session_relaunch,
                                    SessionDialogs.title(run),
                                    () ->
                                            a.call(
                                                    () ->
                                                            a.api.post(
                                                                    path + "/relaunch",
                                                                    new JSONObject()),
                                                    ok -> {
                                                        JSONObject next =
                                                                ok.optJSONObject("session");
                                                        if (next != null
                                                                && !id.equals(next.optString("id")))
                                                            dialogs.open(next);
                                                        else a.reload();
                                                    })));
            if (!"archived".equals(run.optString("status")))
                menu(
                        menu,
                        R.string.session_archive,
                        () ->
                                dialogs.confirm(
                                        R.string.session_archive,
                                        SessionDialogs.title(run),
                                        () ->
                                                a.call(
                                                        () ->
                                                                a.api.post(
                                                                        path + "/archive",
                                                                        new JSONObject()),
                                                        ok -> a.finish())));
        }
    }

    void agents(JSONObject transcript) {
        List<SessionDialogs.Choice> rows = new ArrayList<>();
        JSONArray activity = transcript == null ? null : transcript.optJSONArray("activity");
        if (activity == null && transcript != null) activity = transcript.optJSONArray("items");
        for (JSONObject item : SessionThread.objects(activity)) {
            if (!"tool".equals(item.optString("type")) || !SessionThread.agentTool(item)) continue;
            rows.add(
                    new SessionDialogs.Choice(
                            Transcript.toolTitle(item) + " · " + item.optString("status"),
                            () -> a.selectAgent(item.optString("id"))));
        }
        a.call(
                () -> a.api.get("/api/agent-sessions"),
                data -> {
                    for (JSONObject child : SessionThread.objects(data.optJSONArray("sessions"))) {
                        if (id.equals(child.optString("parent_id")))
                            rows.add(
                                    new SessionDialogs.Choice(
                                            SessionDialogs.title(child)
                                                    + " · "
                                                    + child.optString("status"),
                                            () -> dialogs.open(child)));
                    }
                    dialogs.choices(R.string.session_agent, rows, true);
                });
    }

    void queue(JSONObject run) {
        JSONArray items = run.optJSONArray("steer_queue");
        List<SessionDialogs.Choice> rows = new ArrayList<>();
        for (JSONObject item : SessionThread.pendingSteers(items)) {
            String label = Labels.of(a, item.optString("status")) + " · " + item.optString("text");
            rows.add(new SessionDialogs.Choice(label, () -> queueItem(items, item)));
        }
        dialogs.choices(R.string.session_queue, rows, false);
    }

    private void queueItem(JSONArray queue, JSONObject item) {
        if (a.session.isReadOnly()) {
            dialogs.message(a.getString(R.string.session_queue), item.optString("text"));
            return;
        }
        dialogs.choices(
                R.string.session_queue, queueActions(queue, item, this::queueChanged), false);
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
        rows.add(
                dialogs.choice(
                        sendLabel,
                        () ->
                                dialogs.confirm(
                                        sendLabel,
                                        text,
                                        () ->
                                                a.call(
                                                        () ->
                                                                a.api.post(
                                                                        url,
                                                                        new JSONObject()
                                                                                .put(
                                                                                        "action",
                                                                                        "send_now")),
                                                        changed))));
        rows.add(
                dialogs.choice(
                        R.string.session_edit,
                        () ->
                                dialogs.prompt(
                                        R.string.session_edit,
                                        text,
                                        next ->
                                                a.call(
                                                        () ->
                                                                a.api.patch(
                                                                        url,
                                                                        new JSONObject()
                                                                                .put("text", next)),
                                                        changed))));
        for (int direction : new int[] {-1, 1}) {
            JSONArray order = SessionThread.reordered(queue, key, direction);
            if (order != null)
                rows.add(
                        dialogs.choice(
                                direction < 0 ? R.string.session_up : R.string.session_down,
                                () ->
                                        a.call(
                                                () ->
                                                        a.api.post(
                                                                path + "/steer/reorder",
                                                                new JSONObject()
                                                                        .put("order", order)),
                                                changed)));
        }
        rows.add(
                dialogs.choice(
                        R.string.session_remove,
                        () ->
                                dialogs.confirm(
                                        R.string.session_remove,
                                        text,
                                        () -> a.call(() -> a.api.delete(url), changed))));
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
        for (JSONObject req :
                SessionThread.objects(approvals == null ? null : approvals.optJSONArray("items"))) {
            String detail =
                    req.optString("description", req.optString("tool"))
                            + "\n"
                            + req.optString(
                                    "command", req.optString("input", req.optString("path")));
            String key = req.optString("request_id", req.optString("id"));
            rows.add(
                    new SessionDialogs.Choice(
                            req.optString("status") + " · " + detail,
                            () -> {
                                if (!"pending".equals(req.optString("status"))
                                        || !Transcript.isActive(run)
                                        || a.session.isReadOnly()) {
                                    dialogs.message(
                                            a.getString(R.string.session_approvals), detail);
                                    return;
                                }
                                List<SessionDialogs.Choice> actions = new ArrayList<>();
                                for (String decision : new String[] {"allow", "deny", "always"}) {
                                    int title =
                                            "allow".equals(decision)
                                                    ? R.string.run_allow_once
                                                    : "deny".equals(decision)
                                                            ? R.string.run_deny
                                                            : R.string.session_always;
                                    actions.add(
                                            dialogs.choice(
                                                    title,
                                                    () ->
                                                            dialogs.confirm(
                                                                    title,
                                                                    detail,
                                                                    () ->
                                                                            a.call(
                                                                                    () ->
                                                                                            a.api
                                                                                                    .post(
                                                                                                            path
                                                                                                                    + "/approvals/"
                                                                                                                    + ArkClient
                                                                                                                            .enc(
                                                                                                                                    key),
                                                                                                            new JSONObject()
                                                                                                                    .put(
                                                                                                                            "decision",
                                                                                                                            decision)),
                                                                                    ok ->
                                                                                            a
                                                                                                    .reload()))));
                                }
                                dialogs.choices(R.string.session_approvals, actions, false);
                            }));
        }
        dialogs.choices(R.string.session_approvals, rows, false);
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
        a.call(
                () ->
                        a.api.get(
                                path
                                        + "/transcript?item="
                                        + ArkClient.enc(item)
                                        + "&agent="
                                        + ArkClient.enc(agent)),
                data -> {
                    JSONObject tool = data.optJSONObject("item");
                    if (tool != null)
                        dialogs.message(Transcript.toolTitle(tool), Transcript.outputText(tool));
                });
    }
}
