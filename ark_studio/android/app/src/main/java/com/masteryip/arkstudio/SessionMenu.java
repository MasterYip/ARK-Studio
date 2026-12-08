/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.View;
import android.widget.CheckBox;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * Modern {@link ActionSheet} context menu for agent sessions (replacing old {@code PopupMenu} in
 * {@link SessionDialogs#listMenu}), used on RunsPage, SessionRail, RunActivity header, Home, and
 * Global MyBoard (T-0258).
 */
public final class SessionMenu {
    public static final String ID_OPEN = "open";
    public static final String ID_OPEN_TASK = "open_task";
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

        Runnable reload = onChanged != null ? onChanged : a::reload;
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
                                            () -> {
                                                if (onOpenOverride != null) onOpenOverride.run();
                                                else dialogs.open(run);
                                            }));
                    break;
                case ID_OPEN_TASK:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_tasks)
                                    .withLabel(a.getString(R.string.run_show_task))
                                    .withSubtitle(taskRef)
                                    .withAction(
                                            () -> a.startActivity(TaskActivity.intent(a, taskRef))));
                    break;
                case ID_HISTORY:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_history)
                                    .withLabel(a.getString(R.string.cm_view_transcript))
                                    .withAction(() -> dialogs.historyActions(context)));
                    break;
                case ID_RENAME:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_edit)
                                    .withLabel(a.getString(R.string.session_rename))
                                    .withAction(
                                            () ->
                                                    dialogs.prompt(
                                                            R.string.session_rename,
                                                            title,
                                                            name ->
                                                                    a.call(
                                                                            () ->
                                                                                    a.api.patch(
                                                                                            path,
                                                                                            new JSONObject()
                                                                                                    .put(
                                                                                                            "title",
                                                                                                            name)),
                                                                            ok -> reload.run()))));
                    break;
                case ID_STOP:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_pause)
                                    .withLabel(a.getString(R.string.cm_stop_session))
                                    .withAction(
                                            () ->
                                                    new ArkDialogs.Platform(a)
                                                            .setTitle(R.string.stop_run)
                                                            .setMessage(R.string.stop_run_message)
                                                            .setNegativeButton(
                                                                    R.string.cancel, null)
                                                            .setPositiveButton(
                                                                    R.string.stop,
                                                                    (d, w) ->
                                                                            a.call(
                                                                                    () ->
                                                                                            a.api.post(
                                                                                                    path
                                                                                                            + "/stop",
                                                                                                    new JSONObject()),
                                                                                    ok -> {
                                                                                        a.toast(
                                                                                                a.getString(
                                                                                                        R.string
                                                                                                                .stopping));
                                                                                        reload.run();
                                                                                    }))
                                                            .show()));
                    break;
                case ID_RELAUNCH:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_play)
                                    .withLabel(a.getString(R.string.session_relaunch))
                                    .withAction(
                                            () ->
                                                    dialogs.confirm(
                                                            R.string.session_relaunch,
                                                            title,
                                                            () ->
                                                                    a.call(
                                                                            () ->
                                                                                    a.api.post(
                                                                                            path
                                                                                                    + "/relaunch",
                                                                                            new JSONObject()),
                                                                            ok -> {
                                                                                JSONObject next =
                                                                                        ok.optJSONObject(
                                                                                                "session");
                                                                                if (next != null
                                                                                        && !id.equals(
                                                                                                next.optString(
                                                                                                        "id"))) {
                                                                                    dialogs.open(
                                                                                            next);
                                                                                } else {
                                                                                    reload.run();
                                                                                }
                                                                            }))));
                    break;
                case ID_COPY_ID:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.sw_copy_id))
                                    .withAction(
                                            () -> {
                                                ActionSheet.copyToClipboard(a, "Session ID", id);
                                                a.toast(a.getString(R.string.cm_copied, id));
                                            }));
                    break;
                case ID_CLOSE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_fold)
                                    .withLabel(a.getString(R.string.run_close))
                                    .withAction(
                                            () ->
                                                    dialogs.confirm(
                                                            R.string.run_close,
                                                            title,
                                                            () ->
                                                                    a.call(
                                                                            () ->
                                                                                    a.api.patch(
                                                                                            path,
                                                                                            new JSONObject()
                                                                                                    .put(
                                                                                                            "closed",
                                                                                                            true)),
                                                                            ok -> reload.run()))));
                    break;
                case ID_DELETE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_trash)
                                    .withLabel(a.getString(R.string.run_delete))
                                    .withAction(
                                            () ->
                                                    confirmDelete(
                                                            a, title, path, afterDelete)));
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

        ActionSheet.Builder builder =
                ActionSheet.with(a)
                        .pill(id, Ui.muted(a), Ui.codeBg(a), true)
                        .title(title.equals(id) ? "" : title);
        builder.add(
                ActionSheet.Item.of(
                        ID_HISTORY,
                        a.getString(R.string.cm_view_transcript),
                        R.drawable.ic_web_history,
                        1,
                        onOpenActions != null
                                ? onOpenActions
                                : () -> dialogs.historyActions(record)));
        if (!taskRef.isEmpty()) {
            builder.add(
                    ActionSheet.Item.of(
                                    ID_OPEN_TASK,
                                    a.getString(R.string.run_show_task),
                                    R.drawable.ic_pulse_tasks,
                                    1,
                                    () -> a.startActivity(TaskActivity.intent(a, taskRef)))
                            .withSubtitle(taskRef));
        }
        builder.add(
                ActionSheet.Item.of(
                        ID_COPY_ID,
                        a.getString(R.string.sw_copy_id),
                        R.drawable.ic_web_copy,
                        2,
                        () -> {
                            ActionSheet.copyToClipboard(a, "Session ID", id);
                            a.toast(a.getString(R.string.cm_copied, id));
                        }));
        if (!a.session.isReadOnly()
                && record.optBoolean("can_manage")
                && !record.optBoolean("active")) {
            builder.add(
                    ActionSheet.Item.danger(
                            ID_DELETE,
                            a.getString(R.string.session_delete_history),
                            R.drawable.ic_web_trash,
                            3,
                            () ->
                                    dialogs.confirm(
                                            R.string.session_delete_history,
                                            title,
                                            () ->
                                                    a.call(
                                                            () -> a.api.delete(ctxPath),
                                                            ok -> {
                                                                if (onReload != null)
                                                                    onReload.run();
                                                            }))));
        }
        builder.show();
    }

    /** Context sheet for cross-project Global MyBoard session rows. */
    static void showCrossProject(
            BaseActivity a, JSONObject project, JSONObject run, Runnable onOpen) {
        if (a == null || run == null) return;
        String id = run.optString("id", "");
        if (id.isEmpty()) return;
        String projectId = project == null ? "" : project.optString("id", "");
        String projectName = project == null ? "" : project.optString("name", projectId);
        String title = SessionDialogs.title(run);
        String taskRef = taskRefOf(run);
        String state = run.has("status")
                ? Transcript.shownStatus(run) : run.optString("state", "");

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

        builder.add(
                ActionSheet.Item.of(
                        ID_OPEN,
                        projectName.isEmpty()
                                ? a.getString(R.string.cm_open_session)
                                : a.getString(R.string.cm_open_in_project, projectName),
                        R.drawable.ic_web_external,
                        1,
                        onOpen));
        if (!taskRef.isEmpty()) {
            builder.add(
                    ActionSheet.Item.of(
                                    ID_OPEN_TASK,
                                    a.getString(R.string.run_show_task),
                                    R.drawable.ic_pulse_tasks,
                                    1,
                                    () ->
                                            a.openProjectDestination(
                                                    projectId,
                                                    projectName,
                                                    TaskActivity.intent(a, taskRef)))
                            .withSubtitle(taskRef));
        }
        if (!"read_only".equals(a.session.permission)
                && (projectId.isEmpty() || projectId.equals(a.session.projectId))) {
            builder.add(
                    ActionSheet.Item.of(
                            "mark_read",
                            a.getString(R.string.badge_mark_read),
                            R.drawable.ic_pulse_check,
                            1,
                            () -> {
                                BadgeStore.get().markSessionSeen(a.session, a.api, id);
                                a.toast(a.getString(R.string.badge_marked_read));
                                a.reload();
                            }));
        }
        builder.add(
                ActionSheet.Item.of(
                        ID_COPY_ID,
                        a.getString(R.string.sw_copy_id),
                        R.drawable.ic_web_copy,
                        2,
                        () -> {
                            ActionSheet.copyToClipboard(a, "Session ID", id);
                            a.toast(a.getString(R.string.cm_copied, id));
                        }));
        builder.show();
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
                        (dialog, which) -> {
                            boolean withFiles = files.isChecked();
                            a.call(
                                    () ->
                                            withFiles
                                                    ? a.api.delete(path + "?end=1")
                                                    : a.api.post(
                                                            path + "/archive",
                                                            new JSONObject().put("end", true)),
                                    ok -> afterDelete.run());
                        })
                .show();
    }
}
