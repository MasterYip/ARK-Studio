/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.DialogInterface;
import android.view.View;
import android.widget.CheckBox;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

/**
 * Modern {@link ActionSheet} context menu for agent sessions (replacing old {@code PopupMenu} in
 * {@link SessionDialogs#listMenu}), used on RunsPage, SessionRail, RunActivity header, Home, and
 * Global MyBoard (T-0258).
 */
public final class SessionMenu {
    public static final String ID_OPEN = "open";
    public static final String ID_OPEN_TASK = "open_task";
    public static final String ID_MARK_READ = "mark_read";
    public static final String ID_RENAME = "rename";
    public static final String ID_HISTORY = "history";
    public static final String ID_COPY_ID = "copy_id";
    public static final String ID_STOP = "stop";
    public static final String ID_RELAUNCH = "relaunch";
    public static final String ID_CLOSE = "close";
    public static final String ID_DELETE = "delete";

    private SessionMenu() {}

    /** Extracts linked task UID from either string {@code task_ref} or nested object form. */
    public static String taskRefOf(JSONObject run) {
        if (run == null || run.isNull("task_ref")) return "";
        JSONObject obj = run.optJSONObject("task_ref");
        if (obj != null) {
            String uid = obj.optString("uid", "");
            return "null".equals(uid) ? "" : uid;
        }
        String raw = run.optString("task_ref", "");
        return "null".equals(raw) ? "" : raw.trim();
    }

    /** Returns {@code true} if this session is actively running / alive. */
    public static boolean isRunning(JSONObject run) {
        if (run == null) return false;
        String status = run.optString("status", "");
        if (!status.isEmpty()) return Transcript.isActiveStatus(status);
        String state = run.optString("state", "");
        return "running".equals(state) || "starting".equals(state) || "waiting".equals(state);
    }

    /** Pure-Java item builder for session context menus (unit-testable on JVM). */
    public static List<ActionSheet.Item> buildItems(
            JSONObject run, boolean offerOpen, boolean readOnly, boolean hasContext) {
        List<ActionSheet.Item> out = new ArrayList<>();
        if (run == null) return out;
        String id = run.optString("id", "");
        if (id.isEmpty()) return out;
        String taskRef = taskRefOf(run);
        boolean running = isRunning(run);
        boolean closed = run.optBoolean("closed", false);

        // Group 1: Navigation & transcript
        if (offerOpen) {
            out.add(ActionSheet.Item.of(ID_OPEN, "Open session", 0, 1, null));
        }
        if (!taskRef.isEmpty()) {
            out.add(ActionSheet.Item.of(ID_OPEN_TASK, "Open linked task", 0, 1, null));
        }
        if (hasContext) {
            out.add(ActionSheet.Item.of(ID_HISTORY, "View transcript", 0, 1, null));
        }

        // Group 2: Manage & Copy
        if (!readOnly) {
            out.add(ActionSheet.Item.of(ID_RENAME, "Rename session", 0, 2, null));
            if (running) {
                out.add(ActionSheet.Item.of(ID_STOP, "Stop session", 0, 2, null));
            } else {
                out.add(ActionSheet.Item.of(ID_RELAUNCH, "Relaunch session", 0, 2, null));
            }
        }
        out.add(ActionSheet.Item.of(ID_COPY_ID, "Copy session ID", 0, 2, null));

        // Group 3: Destructive
        if (!readOnly) {
            if (!closed) {
                out.add(ActionSheet.Item.danger(ID_CLOSE, "End session", 0, 3, null));
            }
            out.add(ActionSheet.Item.danger(ID_DELETE, "Delete session", 0, 3, null));
        }
        return out;
    }

    /** Pure-Java item builder for saved session-context history menus (unit-testable on JVM). */
    public static List<ActionSheet.Item> buildHistoryItems(JSONObject record, boolean readOnly) {
        List<ActionSheet.Item> out = new ArrayList<>();
        if (record == null) return out;
        String id = record.optString("id", "");
        if (id.isEmpty()) return out;
        String taskRef = taskRefOf(record);
        boolean canManage = !readOnly && record.optBoolean("can_manage");

        out.add(ActionSheet.Item.of(ID_HISTORY, "View transcript", 0, 1, null));
        if (!taskRef.isEmpty()) {
            out.add(ActionSheet.Item.of(ID_OPEN_TASK, "Open linked task", 0, 1, null));
        }
        if (canManage) {
            out.add(ActionSheet.Item.of(ID_RENAME, "Rename session", 0, 2, null));
        }
        out.add(ActionSheet.Item.of(ID_COPY_ID, "Copy session ID", 0, 2, null));
        if (canManage && !record.optBoolean("active")) {
            out.add(ActionSheet.Item.danger(ID_DELETE, "Delete history", 0, 3, null));
        }
        return out;
    }

    /** Pure-Java item builder for cross-project session context menus (unit-testable on JVM). */
    public static List<ActionSheet.Item> buildCrossProjectItems(
            JSONObject run, String projectId, String currentProjectId, boolean readOnly) {
        List<ActionSheet.Item> out = new ArrayList<>();
        if (run == null) return out;
        String id = run.optString("id", "");
        if (id.isEmpty()) return out;
        String pid = projectId == null ? "" : projectId.trim();
        String curPid = currentProjectId == null ? "" : currentProjectId.trim();
        String taskRef = taskRefOf(run);

        out.add(ActionSheet.Item.of(ID_OPEN, "Open session", 0, 1, null));
        if (!taskRef.isEmpty()) {
            out.add(ActionSheet.Item.of(ID_OPEN_TASK, "Open linked task", 0, 1, null));
        }
        if (!readOnly && (pid.isEmpty() || pid.equals(curPid))) {
            out.add(ActionSheet.Item.of(ID_MARK_READ, "Mark read", 0, 1, null));
        }
        if (!readOnly) {
            out.add(ActionSheet.Item.of(ID_RENAME, "Rename session", 0, 2, null));
        }
        out.add(ActionSheet.Item.of(ID_COPY_ID, "Copy session ID", 0, 2, null));
        return out;
    }

    // ------------------------------------------------------------- Android UI

    static void attach(
            BaseActivity a,
            View view,
            JSONObject run,
            JSONObject context,
            boolean offerOpen,
            Runnable onChanged,
            Runnable onDeleted) {
        if (view == null || run == null || run.optString("id", "").isEmpty()) return;
        ActionSheet.bindLongPress(
                view, () -> show(a, run, context, offerOpen, null, onChanged, onDeleted));
    }

    static void show(
            BaseActivity a,
            JSONObject run,
            JSONObject context,
            boolean offerOpen,
            Runnable onChanged,
            Runnable onDeleted) {
        show(a, run, context, offerOpen, null, onChanged, onDeleted);
    }

    static void show(
            BaseActivity a,
            JSONObject run,
            JSONObject context,
            boolean offerOpen,
            Runnable onOpenOverride,
            Runnable onChanged,
            Runnable onDeleted) {
        if (a == null || run == null) return;
        String id = run.optString("id", "");
        if (id.isEmpty()) return;
        String title = SessionDialogs.title(run);
        String status = run.has("status")
                ? Transcript.shownStatus(run) : run.optString("state", "");
        String taskRef = taskRefOf(run);
        String path = "/api/agent-sessions/" + ArkClient.enc(id);
        boolean readOnly = a.session.isReadOnly();
        SessionDialogs dialogs = new SessionDialogs(a);

        Runnable reload = onChanged != null ? onChanged : Links.reloadRun(a);
        Runnable afterDelete = onDeleted != null ? onDeleted : reload;

        List<ActionSheet.Item> specs = buildItems(run, offerOpen, readOnly, context != null);
        List<ActionSheet.Item> hydrated = new ArrayList<>(specs.size());
        for (ActionSheet.Item spec : specs) {
            switch (spec.id) {
                case ID_OPEN:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_external)
                                    .withLabel(a.getString(R.string.cm_open_session))
                                    .withAction(
                                            onOpenOverride != null
                                                    ? onOpenOverride
                                                    : new MenuOp(MenuOp.OPEN_RUN, a, dialogs, run, id, title, path, null, null, null, reload, null)));
                    break;
                case ID_OPEN_TASK:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_tasks)
                                    .withLabel(a.getString(R.string.run_show_task))
                                    .withSubtitle(taskRef)
                                    .withAction(Async.start(a, TaskActivity.intent(a, taskRef))));
                    break;
                case ID_HISTORY:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_history)
                                    .withLabel(a.getString(R.string.cm_view_transcript))
                                    .withAction(new MenuOp(MenuOp.HISTORY, a, dialogs, context, id, title, path, null, null, null, reload, null)));
                    break;
                case ID_RENAME:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_edit)
                                    .withLabel(a.getString(R.string.session_rename))
                                    .withAction(new MenuOp(MenuOp.RENAME_PROMPT, a, dialogs, run, id, title, path, null, null, null, reload, null)));
                    break;
                case ID_STOP:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_pause)
                                    .withLabel(a.getString(R.string.cm_stop_session))
                                    .withAction(new MenuOp(MenuOp.STOP_CONFIRM, a, dialogs, run, id, title, path, null, null, null, reload, null)));
                    break;
                case ID_RELAUNCH:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_play)
                                    .withLabel(a.getString(R.string.session_relaunch))
                                    .withAction(new MenuOp(MenuOp.RELAUNCH_CONFIRM, a, dialogs, run, id, title, path, null, null, null, reload, null)));
                    break;
                case ID_COPY_ID:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.sw_copy_id))
                                    .withAction(ActionSheet.copyAction(a, "Session ID", id, a.getString(R.string.media_copied_ref, id))));
                    break;
                case ID_CLOSE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_fold)
                                    .withLabel(a.getString(R.string.run_close))
                                    .withAction(new MenuOp(MenuOp.CLOSE_CONFIRM, a, dialogs, run, id, title, path, null, null, null, reload, null)));
                    break;
                case ID_DELETE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_trash)
                                    .withLabel(a.getString(R.string.run_delete))
                                    .withAction(new MenuOp(MenuOp.DELETE_CONFIRM, a, dialogs, run, id, title, path, null, null, null, afterDelete, null)));
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        ActionSheet.Builder builder = ActionSheet.with(a);
        if (!status.isEmpty()) {
            builder.pill(
                    "● " + RunActivity.statusLabel(a, status),
                    Ui.statusColor(a, status),
                    Ui.statusSoft(a, status),
                    false);
        }
        builder.pill(id, Ui.muted(a), Ui.codeBg(a), true);
        if (!title.equals(id)) builder.title(title);
        String platform = run.optString("platform_label", run.optString("platform", ""));
        if (!platform.isEmpty()) builder.subtitle(platform);
        builder.addAll(hydrated).show();
    }

    /** Context sheet for saved session-context history rows in {@link SessionRail}. */
    static void showForHistory(
            BaseActivity a, JSONObject record, Runnable onOpenActions, Runnable onReload) {
        if (a == null || record == null) return;
        String id = record.optString("id", "");
        if (id.isEmpty()) return;
        String title = SessionDialogs.title(record);
        String taskRef = taskRefOf(record);
        String ctxPath = "/api/session-contexts/" + ArkClient.enc(id);
        SessionDialogs dialogs = new SessionDialogs(a);

        List<ActionSheet.Item> specs = buildHistoryItems(record, a.session.isReadOnly());
        List<ActionSheet.Item> hydrated = new ArrayList<>(specs.size());
        for (ActionSheet.Item spec : specs) {
            switch (spec.id) {
                case ID_HISTORY:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_history)
                                    .withLabel(a.getString(R.string.cm_view_transcript))
                                    .withAction(
                                            onOpenActions != null
                                                    ? onOpenActions
                                                    : new MenuOp(MenuOp.HISTORY, a, dialogs, record, id, title, ctxPath, null, null, null, onReload, null)));
                    break;
                case ID_OPEN_TASK:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_tasks)
                                    .withLabel(a.getString(R.string.run_show_task))
                                    .withSubtitle(taskRef)
                                    .withAction(Async.start(a, TaskActivity.intent(a, taskRef))));
                    break;
                case ID_RENAME:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_edit)
                                    .withLabel(a.getString(R.string.session_rename))
                                    .withAction(new MenuOp(MenuOp.RENAME_PROMPT, a, dialogs, record, id, title, ctxPath, null, null, null, onReload, null)));
                    break;
                case ID_COPY_ID:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.sw_copy_id))
                                    .withAction(ActionSheet.copyAction(a, "Session ID", id, a.getString(R.string.media_copied_ref, id))));
                    break;
                case ID_DELETE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_trash)
                                    .withLabel(a.getString(R.string.session_delete_history))
                                    .withAction(new MenuOp(MenuOp.DELETE_HISTORY_CONFIRM, a, dialogs, record, id, title, ctxPath, null, null, null, onReload, null)));
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        ActionSheet.with(a)
                .pill(id, Ui.muted(a), Ui.codeBg(a), true)
                .title(title.equals(id) ? "" : title)
                .addAll(hydrated)
                .show();
    }

    /** Context sheet for cross-project Global MyBoard and All-Projects session rows. */
    static void showCrossProject(
            BaseActivity a, JSONObject project, JSONObject run, Runnable onOpen) {
        showCrossProject(a, project, run, onOpen, null);
    }

    /** Context sheet for cross-project session rows with a refresh callback after mutations. */
    static void showCrossProject(
            BaseActivity a, JSONObject project, JSONObject run, Runnable onOpen, Runnable onChanged) {
        if (a == null || run == null) return;
        String id = run.optString("id", "");
        if (id.isEmpty()) return;
        String projectId = project == null ? "" : project.optString("id", "");
        String projectName = project == null ? "" : project.optString("name", projectId);
        String title = SessionDialogs.title(run);
        String taskRef = taskRefOf(run);
        String state = run.has("status")
                ? Transcript.shownStatus(run) : run.optString("state", "");
        String path = "/api/agent-sessions/" + ArkClient.enc(id);
        SessionDialogs dialogs = new SessionDialogs(a);
        Runnable reload = onChanged != null ? onChanged : Links.reloadRun(a);

        List<ActionSheet.Item> specs =
                buildCrossProjectItems(run, projectId, a.session.projectId, a.session.isReadOnly());
        List<ActionSheet.Item> hydrated = new ArrayList<>(specs.size());
        for (ActionSheet.Item spec : specs) {
            switch (spec.id) {
                case ID_OPEN:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_external)
                                    .withLabel(
                                            projectName.isEmpty()
                                                    ? a.getString(R.string.cm_open_session)
                                                    : a.getString(R.string.cm_open_in_project, projectName))
                                    .withAction(onOpen));
                    break;
                case ID_OPEN_TASK:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_tasks)
                                    .withLabel(a.getString(R.string.run_show_task))
                                    .withSubtitle(taskRef)
                                    .withAction(new MenuOp(MenuOp.OPEN_CROSS_TASK, a, dialogs, run, id, title, path, projectId, projectName, taskRef, reload, null)));
                    break;
                case ID_MARK_READ:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_check)
                                    .withLabel(a.getString(R.string.badge_mark_read))
                                    .withAction(new MenuOp(MenuOp.MARK_READ, a, dialogs, run, id, title, path, projectId, projectName, taskRef, reload, null)));
                    break;
                case ID_RENAME:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_edit)
                                    .withLabel(a.getString(R.string.session_rename))
                                    .withAction(new MenuOp(MenuOp.RENAME_PROMPT, a, dialogs, run, id, title, path, projectId, projectName, taskRef, reload, null)));
                    break;
                case ID_COPY_ID:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.sw_copy_id))
                                    .withAction(ActionSheet.copyAction(a, "Session ID", id, a.getString(R.string.media_copied_ref, id))));
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        ActionSheet.Builder builder = ActionSheet.with(a);
        if (!projectName.isEmpty()) {
            builder.pill(projectName, Ui.accent(a), Ui.accentSoft(a), false);
        }
        if (!state.isEmpty()) {
            builder.pill(
                    "● " + RunActivity.statusLabel(a, state),
                    Ui.statusColor(a, state),
                    Ui.statusSoft(a, state),
                    false);
        }
        builder.pill(id, Ui.muted(a), Ui.codeBg(a), true);
        if (!title.equals(id)) builder.title(title);
        builder.addAll(hydrated).show();
    }

    private static void confirmDelete(
            BaseActivity a, String title, String path, Runnable afterDelete) {
        LinearLayout form = Ui.column(a);
        form.addView(Ui.body(a, a.getString(R.string.run_delete_note)));
        CheckBox files = new CheckBox(a);
        files.setText(R.string.run_delete_files);
        form.addView(files);
        new ArkDialogs.Platform(a)
                .setTitle(title)
                .setView(form)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        R.string.delete,
                        new MenuOp(MenuOp.DELETE_EXEC, a, null, null, null, title, path, null, null, null, afterDelete, files))
                .show();
    }

    private static final class MenuOp
            implements Runnable, DialogInterface.OnClickListener, Consumer<String>, Async.Done<JSONObject> {
        static final int OPEN_RUN = 1;
        static final int HISTORY = 2;
        static final int RENAME_PROMPT = 3;
        static final int STOP_CONFIRM = 4;
        static final int RELAUNCH_CONFIRM = 5;
        static final int RELAUNCH_EXEC = 6;
        static final int CLOSE_CONFIRM = 7;
        static final int CLOSE_EXEC = 8;
        static final int DELETE_CONFIRM = 9;
        static final int DELETE_EXEC = 10;
        static final int DELETE_HISTORY_CONFIRM = 11;
        static final int DELETE_HISTORY_EXEC = 12;
        static final int OPEN_CROSS_TASK = 13;
        static final int MARK_READ = 14;
        static final int DONE_INVALIDATE = 15;
        static final int DONE_STOP = 16;
        static final int DONE_RELAUNCH = 17;

        final int kind;
        final BaseActivity a;
        final SessionDialogs dialogs;
        final JSONObject obj;
        final String id, title, path, projectId, projectName, taskRef;
        final Runnable done;
        final CheckBox files;

        MenuOp(int kind, BaseActivity a, SessionDialogs dialogs, JSONObject obj, String id,
               String title, String path, String projectId, String projectName, String taskRef,
               Runnable done, CheckBox files) {
            this.kind = kind;
            this.a = a;
            this.dialogs = dialogs;
            this.obj = obj;
            this.id = id;
            this.title = title;
            this.path = path;
            this.projectId = projectId;
            this.projectName = projectName;
            this.taskRef = taskRef;
            this.done = done;
            this.files = files;
        }

        private MenuOp next(int nextKind) {
            return new MenuOp(nextKind, a, dialogs, obj, id, title, path, projectId, projectName, taskRef, done, files);
        }

        @Override
        public void run() {
            switch (kind) {
                case OPEN_RUN:
                    dialogs.open(obj);
                    break;
                case HISTORY:
                    dialogs.historyActions(obj);
                    break;
                case RENAME_PROMPT:
                    dialogs.prompt(R.string.session_rename, title, this);
                    break;
                case STOP_CONFIRM:
                    new ArkDialogs.Platform(a)
                            .setTitle(R.string.stop_run)
                            .setMessage(R.string.stop_run_message)
                            .setNegativeButton(R.string.cancel, null)
                            .setPositiveButton(R.string.stop, this)
                            .show();
                    break;
                case RELAUNCH_CONFIRM:
                    dialogs.confirm(R.string.session_relaunch, title, next(RELAUNCH_EXEC));
                    break;
                case RELAUNCH_EXEC:
                    a.call(Async.post(a.api, path + "/relaunch", null), next(DONE_RELAUNCH));
                    break;
                case CLOSE_CONFIRM:
                    dialogs.confirm(R.string.run_close, title, next(CLOSE_EXEC));
                    break;
                case CLOSE_EXEC:
                    a.call(Async.patchKv(a.api, path, "closed", true), Async.then(done));
                    break;
                case DELETE_CONFIRM:
                    confirmDelete(a, title, path, done);
                    break;
                case DELETE_HISTORY_CONFIRM:
                    dialogs.confirm(R.string.session_delete_history, title, next(DELETE_HISTORY_EXEC));
                    break;
                case DELETE_HISTORY_EXEC:
                    a.call(Async.delete(a.api, path), Async.then(done));
                    break;
                case OPEN_CROSS_TASK:
                    a.openProjectDestination(projectId, projectName, TaskActivity.intent(a, taskRef));
                    break;
                case MARK_READ:
                    BadgeStore.get().markSessionSeen(a.session, a.api, id);
                    a.toast(a.getString(R.string.badge_marked_read));
                    if (done != null) done.run();
                    break;
                default:
                    break;
            }
        }

        @Override
        public void onClick(DialogInterface dialog, int which) {
            if (kind == STOP_CONFIRM) {
                a.call(Async.post(a.api, path + "/stop", null), next(DONE_STOP));
            } else if (kind == DELETE_EXEC) {
                boolean withFiles = files != null && files.isChecked();
                a.call(
                        withFiles
                                ? Async.delete(a.api, path + "?end=1")
                                : Async.post(a.api, path + "/archive", archiveBody()),
                        Async.then(done));
            }
        }

        @Override
        public void accept(String name) {
            ArkClient targetApi = (projectId == null || projectId.isEmpty())
                    ? a.api : a.api.forProject(projectId);
            a.call(Async.patchKv(targetApi, path, "title", name), next(DONE_INVALIDATE));
        }

        @Override
        public void ok(JSONObject ok) {
            if (kind == DONE_INVALIDATE) {
                SimpleFeedCache.invalidate();
                if (done != null) done.run();
            } else if (kind == DONE_STOP) {
                a.toast(a.getString(R.string.stopping));
                if (done != null) done.run();
            } else if (kind == DONE_RELAUNCH) {
                JSONObject nextSession = ok == null ? null : ok.optJSONObject("session");
                if (nextSession != null && !id.equals(nextSession.optString("id"))) {
                    dialogs.open(nextSession);
                } else if (done != null) {
                    done.run();
                }
            }
        }

        private static JSONObject archiveBody() {
            JSONObject body = new JSONObject();
            try { body.put("end", true); } catch (Exception ignored) {}
            return body;
        }
    }
}
