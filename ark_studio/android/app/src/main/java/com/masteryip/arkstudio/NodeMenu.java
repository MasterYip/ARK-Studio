package com.masteryip.arkstudio;

import android.view.View;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Board;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Modern bottom action sheet for ARK units — mobile equivalent of Desktop Web's right-click
 * {@code unit-menu.js} menu, shared across inspector headers, Needs You, Tasks, Research,
 * Global MyBoard, Search, Graph, and links (T-0258).
 */
public final class NodeMenu {
    public static final String ID_DETAILS = "details";
    public static final String ID_OPEN_TOPIC = "open_topic";
    public static final String ID_EDITOR = "editor";
    public static final String ID_LOCATE = "locate";
    public static final String ID_HISTORY = "history";
    public static final String ID_MARK_READ = "mark_read";
    public static final String ID_MARK_UNREAD = "mark_unread";
    public static final String ID_STATUS = "status";
    public static final String ID_DISPATCH = "dispatch";
    public static final String ID_MARKERS = "markers";
    public static final String ID_ASSIGNEE = "assignee";
    public static final String ID_ADD_TOPIC = "add_topic";
    public static final String ID_EXPORT_BUNDLE = "export_bundle";
    public static final String ID_COPY_UID = "copy_uid";
    public static final String ID_COPY_TITLE = "copy_title";
    public static final String ID_TRASH = "trash";

    public static final String ID_GROUP_OPEN = "open_group";
    public static final String ID_GROUP_COPY_ID = "copy_group_id";
    public static final String ID_OPEN_IN_PROJECT = "open_in_project";

    private NodeMenu() {}

    /** Pure-Java item builder for standard project-scoped unit menus. */
    public static List<ActionSheet.Item> buildItems(
            JSONObject unit,
            boolean offerDetails,
            boolean readOnly,
            boolean canToggleUnread,
            List<ActionSheet.Item> extraTop) {
        List<ActionSheet.Item> out = new ArrayList<>();
        if (unit == null) return out;
        String uid = ResearchModel.text(unit, "uid");
        if (uid.isEmpty()) return out;
        String type = ResearchModel.text(unit, "type");
        boolean isNew = unit.optBoolean("new", false);
        boolean hasExtraUnread = false;

        if (extraTop != null) {
            for (ActionSheet.Item extra : extraTop) {
                if (extra == null) continue;
                out.add(extra.withGroup(0));
                if (ID_MARK_READ.equals(extra.id) || ID_MARK_UNREAD.equals(extra.id)) {
                    hasExtraUnread = true;
                }
            }
        }

        // Group 1: Navigation & read actions
        if (offerDetails) {
            out.add(ActionSheet.Item.of(ID_DETAILS, "Open details", 0, 1, null));
        }
        if (hasTopicTarget(unit)) {
            out.add(ActionSheet.Item.of(ID_OPEN_TOPIC, "Open topic…", 0, 1, null));
        }
        out.add(ActionSheet.Item.of(ID_EDITOR, "Editor", 0, 1, null));
        out.add(ActionSheet.Item.of(ID_LOCATE, "Locate on map", 0, 1, null));
        out.add(ActionSheet.Item.of(ID_HISTORY, "History", 0, 1, null));
        if (canToggleUnread && !hasExtraUnread) {
            out.add(
                    ActionSheet.Item.of(
                            isNew ? ID_MARK_READ : ID_MARK_UNREAD,
                            isNew ? "Mark as read" : "Mark as unread",
                            0,
                            1,
                            null));
        }

        // Group 2: Writable mutations
        if (!readOnly) {
            out.add(ActionSheet.Item.of(ID_STATUS, "Change status", 0, 2, null));
            if ("task".equals(type)) {
                out.add(ActionSheet.Item.of(ID_DISPATCH, "Dispatch session", 0, 2, null));
            }
            out.add(ActionSheet.Item.of(ID_MARKERS, "Markers", 0, 2, null));
            out.add(ActionSheet.Item.of(ID_ASSIGNEE, "Assignee", 0, 2, null));
            out.add(ActionSheet.Item.of(ID_ADD_TOPIC, "Add to topic", 0, 2, null));
        }

        // Group 3: Export & Copy
        out.add(ActionSheet.Item.of(ID_EXPORT_BUNDLE, "Save Markdown bundle", 0, 3, null));
        out.add(ActionSheet.Item.of(ID_COPY_UID, "Copy node ID", 0, 3, null));

        // Group 4: Destructive
        if (!readOnly) {
            out.add(ActionSheet.Item.danger(ID_TRASH, "Move to trash", 0, 4, null));
        }
        return out;
    }

    /** Pure-Java item builder for review group cards. */
    public static List<ActionSheet.Item> buildReviewGroupItems(
            JSONObject group, boolean canToggleUnread) {
        List<ActionSheet.Item> out = new ArrayList<>();
        if (group == null) return out;
        String id = reviewGroupId(group);
        if (id.isEmpty()) return out;
        boolean isNew = group.optBoolean("new", false);
        if (canToggleUnread) {
            out.add(
                    ActionSheet.Item.of(
                            isNew ? ID_MARK_READ : ID_MARK_UNREAD,
                            isNew ? "Mark as read" : "Mark as unread",
                            0,
                            1,
                            null));
        }
        out.add(ActionSheet.Item.of(ID_GROUP_OPEN, "Open review group", 0, 1, null));
        out.add(ActionSheet.Item.of(ID_GROUP_COPY_ID, "Copy review group ID", 0, 2, null));
        return out;
    }

    /** Pure-Java item builder for cross-project Global MyBoard node rows. */
    public static List<ActionSheet.Item> buildCrossProjectItems(
            JSONObject unit, String projectName, boolean readOnly, boolean canToggleUnread) {
        List<ActionSheet.Item> out = new ArrayList<>();
        if (unit == null) return out;
        String uid = ResearchModel.text(unit, "uid");
        String title = ResearchModel.text(unit, "title");
        if (uid.isEmpty() && title.isEmpty()) return out;
        boolean isNew = unit.optBoolean("new", false);
        String openLabel =
                projectName == null || projectName.isEmpty()
                        ? "Open in project"
                        : "Open in " + projectName;
        out.add(ActionSheet.Item.of(ID_OPEN_IN_PROJECT, openLabel, 0, 1, null));
        if (canToggleUnread) {
            out.add(
                    ActionSheet.Item.of(
                            isNew ? ID_MARK_READ : ID_MARK_UNREAD,
                            isNew ? "Mark as read" : "Mark as unread",
                            0,
                            1,
                            null));
        }
        if (!readOnly && !uid.isEmpty()) {
            out.add(ActionSheet.Item.of(ID_STATUS, "Change status", 0, 2, null));
        }
        if (!uid.isEmpty()) {
            out.add(ActionSheet.Item.of(ID_COPY_UID, "Copy node ID", 0, 3, null));
        }
        if (!title.isEmpty() && !title.equals(uid)) {
            out.add(ActionSheet.Item.of(ID_COPY_TITLE, "Copy title", 0, 3, null));
        }
        return out;
    }

    static boolean hasTopicTarget(JSONObject unit) {
        if (unit == null) return false;
        if ("topic".equals(ResearchModel.text(unit, "type"))) return true;
        JSONArray topics = unit.optJSONArray("topics");
        if (topics != null) {
            for (int i = 0; i < topics.length(); i++) {
                JSONObject t = topics.optJSONObject(i);
                if (t != null && !ResearchModel.text(t, "uid").isEmpty()) return true;
                String raw = topics.optString(i, "");
                if (t == null && !raw.isEmpty()) return true;
            }
        }
        return !ResearchModel.text(unit, "topic_uid").isEmpty();
    }

    private static String reviewGroupId(JSONObject group) {
        String id = ResearchModel.text(group, "id");
        if (id.isEmpty()) id = ResearchModel.text(group, "uid");
        return id;
    }

    // ------------------------------------------------------------- Android UI

    static void attach(BaseActivity a, View row, JSONObject unit) {
        attach(a, row, unit, null);
    }

    static void attach(
            BaseActivity a, View row, JSONObject unit, List<ActionSheet.Item> extraTop) {
        if (row == null || unit == null || ResearchModel.text(unit, "uid").isEmpty()) return;
        ActionSheet.bindLongPress(row, () -> show(a, row, unit, true, extraTop));
    }

    static void show(BaseActivity a, View anchor, JSONObject unit, boolean offerDetails) {
        show(a, anchor, unit, offerDetails, null);
    }

    static void show(
            BaseActivity a,
            View anchor,
            JSONObject unit,
            boolean offerDetails,
            List<ActionSheet.Item> extraTop) {
        if (a == null || unit == null) return;
        String uid = ResearchModel.text(unit, "uid");
        if (uid.isEmpty()) return;
        String type = ResearchModel.text(unit, "type");
        String status = ResearchModel.text(unit, "status");
        String title = ResearchModel.text(unit, "title");
        if (title.isEmpty()) title = uid;

        boolean readOnly = a.session.isReadOnly();
        boolean canToggleUnread = !"read_only".equals(a.session.permission);
        boolean isNew = unit.optBoolean("new", false);

        List<ActionSheet.Item> specs =
                buildItems(unit, offerDetails, readOnly, canToggleUnread, extraTop);
        List<ActionSheet.Item> hydrated = new ArrayList<>(specs.size());
        for (ActionSheet.Item spec : specs) {
            if (spec.group == 0 && spec.action != null) {
                hydrated.add(spec);
                continue;
            }
            switch (spec.id) {
                case ID_DETAILS:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_overview)
                                    .withLabel(a.getString(R.string.ni_details))
                                    .withAction(
                                            () ->
                                                    a.startActivity(
                                                            "task".equals(type)
                                                                    ? TaskActivity.intent(a, uid)
                                                                    : NodeActivity.intent(a, uid))));
                    break;
                case ID_OPEN_TOPIC:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_layers)
                                    .withLabel(a.getString(R.string.cm_open_topic))
                                    .withAction(() -> openTopic(a, unit)));
                    break;
                case ID_EDITOR:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_edit)
                                    .withLabel(a.getString(R.string.web_editor))
                                    .withAction(() -> a.startActivity(EditorActivity.unit(a, uid))));
                    break;
                case ID_LOCATE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_map)
                                    .withLabel(a.getString(R.string.ni_locate))
                                    .withAction(
                                            () -> {
                                                a.startActivity(
                                                        WorkspaceMapActivity.open(a)
                                                                .putExtra("locate", uid));
                                                a.overridePendingTransition(0, 0);
                                            }));
                    break;
                case ID_HISTORY:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_history)
                                    .withLabel(a.getString(R.string.rs_history))
                                    .withAction(() -> GraphNodeActions.history(a, uid)));
                    break;
                case ID_MARK_READ:
                case ID_MARK_UNREAD:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_check)
                                    .withLabel(
                                            a.getString(
                                                    isNew
                                                            ? R.string.badge_mark_read
                                                            : R.string.badge_mark_unread))
                                    .withAction(
                                            () ->
                                                    BadgeStore.get()
                                                            .setUnitUnread(
                                                                    a,
                                                                    uid,
                                                                    !isNew,
                                                                    () -> {
                                                                        a.toast(
                                                                                a.getString(
                                                                                        isNew
                                                                                                ? R.string
                                                                                                        .badge_marked_read
                                                                                                : R.string
                                                                                                        .badge_marked_unread));
                                                                        a.reload();
                                                                    })));
                    break;
                case ID_STATUS:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_check)
                                    .withLabel(a.getString(R.string.change_status))
                                    .withAction(() -> chooseStatus(a, uid, status, null, a::reload)));
                    break;
                case ID_DISPATCH:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_play)
                                    .withLabel(a.getString(R.string.board_dispatch_session))
                                    .withAction(() -> new SessionDialogs(a).launch(uid)));
                    break;
                case ID_MARKERS:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_tag)
                                    .withLabel(a.getString(R.string.prefs_markers))
                                    .withAction(() -> NodeMarkers.choose(a, uid)));
                    break;
                case ID_ASSIGNEE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_user)
                                    .withLabel(a.getString(R.string.oe_assignee))
                                    .withAction(() -> assign(a, uid)));
                    break;
                case ID_ADD_TOPIC:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_layers)
                                    .withLabel(a.getString(R.string.ni_add_topic))
                                    .withAction(() -> NodeTopics.choose(a, uid)));
                    break;
                case ID_EXPORT_BUNDLE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_download)
                                    .withLabel(a.getString(R.string.graph_export_bundle))
                                    .withAction(
                                            () ->
                                                    new ArkDialogs.Platform(a)
                                                            .setTitle(R.string.graph_export_bundle)
                                                            .setItems(
                                                                    new String[] {
                                                                        a.getString(
                                                                                R.string
                                                                                        .ni_bundle_node),
                                                                        a.getString(
                                                                                R.string
                                                                                        .ni_bundle_neighbors)
                                                                    },
                                                                    (d, depth) ->
                                                                            GraphNodeActions.export(
                                                                                    a,
                                                                                    Collections
                                                                                            .singletonList(
                                                                                                    uid),
                                                                                    depth))
                                                            .setNegativeButton(
                                                                    R.string.cancel, null)
                                                            .show()));
                    break;
                case ID_COPY_UID:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.ni_copy))
                                    .withAction(
                                            () -> {
                                                ActionSheet.copyToClipboard(a, "UID", uid);
                                                a.toast(a.getString(R.string.ni_copied_uid, uid));
                                            }));
                    break;
                case ID_TRASH:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_trash)
                                    .withLabel(a.getString(R.string.ni_trash))
                                    .withAction(
                                            () ->
                                                    new ArkDialogs.Platform(a)
                                                            .setTitle(R.string.ni_trash)
                                                            .setMessage(
                                                                    a.getString(
                                                                            R.string
                                                                                    .ni_trash_question,
                                                                            uid))
                                                            .setNegativeButton(
                                                                    R.string.cancel, null)
                                                            .setPositiveButton(
                                                                    R.string.ni_trash,
                                                                    (d, w) ->
                                                                            a.call(
                                                                                    () ->
                                                                                            a.api.post(
                                                                                                    "/api/units/"
                                                                                                            + ArkClient
                                                                                                                    .enc(
                                                                                                                            uid)
                                                                                                            + "/archive",
                                                                                                    new JSONObject()),
                                                                                    ok -> {
                                                                                        if (!offerDetails)
                                                                                            a.finish();
                                                                                        else
                                                                                            a.reload();
                                                                                    }))
                                                            .show()));
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        ActionSheet.Builder builder = ActionSheet.with(a);
        if (!type.isEmpty()) {
            builder.pill(Labels.of(a, type), Ui.typeColor(a, type), Ui.typeSoft(a, type), false);
        }
        builder.pill(uid, Ui.muted(a), Ui.codeBg(a), true);
        if (!status.isEmpty()) {
            builder.pill(
                    "● " + TasksPage.statusLabel(a, status),
                    Ui.statusColor(a, status),
                    Ui.statusSoft(a, status),
                    false);
        }
        if (!title.equals(uid)) builder.title(title);
        builder.addAll(hydrated).show();
    }

    /** Context sheet for review group cards (Mark read/unread, Open group, Copy group ID). */
    static void showForReviewGroup(
            BaseActivity a, JSONObject group, Runnable onOpen, Runnable onChanged) {
        if (a == null || group == null) return;
        String id = reviewGroupId(group);
        if (id.isEmpty()) return;
        String title = ResearchModel.text(group, "title");
        if (title.isEmpty()) title = id;
        boolean isNew = group.optBoolean("new", false);
        boolean canToggleUnread = !"read_only".equals(a.session.permission);
        String seenKey = ResearchModel.text(group, "key");
        if (seenKey.isEmpty()) seenKey = "rg:" + id;
        final String targetKey = seenKey;

        List<ActionSheet.Item> specs = buildReviewGroupItems(group, canToggleUnread);
        List<ActionSheet.Item> hydrated = new ArrayList<>(specs.size());
        for (ActionSheet.Item spec : specs) {
            switch (spec.id) {
                case ID_MARK_READ:
                case ID_MARK_UNREAD:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_check)
                                    .withLabel(
                                            a.getString(
                                                    isNew
                                                            ? R.string.badge_mark_read
                                                            : R.string.badge_mark_unread))
                                    .withAction(
                                            () ->
                                                    BadgeStore.get()
                                                            .setUnitUnread(
                                                                    a,
                                                                    targetKey,
                                                                    !isNew,
                                                                    () -> {
                                                                        a.toast(
                                                                                a.getString(
                                                                                        isNew
                                                                                                ? R.string
                                                                                                        .badge_marked_read
                                                                                                : R.string
                                                                                                        .badge_marked_unread));
                                                                        if (onChanged != null)
                                                                            onChanged.run();
                                                                        else a.reload();
                                                                    })));
                    break;
                case ID_GROUP_OPEN:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_overview)
                                    .withLabel(a.getString(R.string.cm_open_review_group))
                                    .withAction(
                                            () -> {
                                                if (onOpen != null) onOpen.run();
                                                else
                                                    a.startActivity(
                                                            ResearchActivity.intent(
                                                                    a, "#/research/review"));
                                            }));
                    break;
                case ID_GROUP_COPY_ID:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.cm_copy_group_id))
                                    .withAction(
                                            () -> {
                                                ActionSheet.copyToClipboard(a, "Review Group", id);
                                                a.toast(a.getString(R.string.cm_copied, id));
                                            }));
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        ActionSheet.with(a)
                .pill(a.getString(R.string.review_group), Ui.ok(a), Ui.okSoft(a), false)
                .pill(id, Ui.muted(a), Ui.codeBg(a), true)
                .title(title)
                .addAll(hydrated)
                .show();
    }

    /** Context sheet for cross-project Global MyBoard rows. */
    static void showCrossProject(
            BaseActivity a,
            JSONObject project,
            JSONObject unit,
            Runnable onOpen,
            Runnable onChanged) {
        if (a == null || unit == null) return;
        String projectId = project == null ? "" : project.optString("id", "");
        String projectName =
                project == null ? "" : project.optString("name", projectId);
        String uid = ResearchModel.text(unit, "uid");
        String title = ResearchModel.text(unit, "title");
        String type = ResearchModel.text(unit, "type");
        String status = ResearchModel.text(unit, "status");
        boolean isNew = unit.optBoolean("new", false);
        boolean readOnly = a.session.isReadOnly();
        boolean canToggleUnread = !"read_only".equals(a.session.permission);
        String seenKey = ResearchModel.text(unit, "key");
        if (seenKey.isEmpty() && !uid.isEmpty()) seenKey = "u:" + uid;
        final String targetKey = seenKey;

        List<ActionSheet.Item> specs =
                buildCrossProjectItems(unit, projectName, readOnly, canToggleUnread);
        List<ActionSheet.Item> hydrated = new ArrayList<>(specs.size());
        for (ActionSheet.Item spec : specs) {
            switch (spec.id) {
                case ID_OPEN_IN_PROJECT:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_external)
                                    .withLabel(
                                            projectName.isEmpty()
                                                    ? a.getString(R.string.open)
                                                    : a.getString(
                                                            R.string.cm_open_in_project,
                                                            projectName))
                                    .withAction(onOpen));
                    break;
                case ID_MARK_READ:
                case ID_MARK_UNREAD:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_check)
                                    .withLabel(
                                            a.getString(
                                                    isNew
                                                            ? R.string.badge_mark_read
                                                            : R.string.badge_mark_unread))
                                    .withAction(
                                            () -> {
                                                if (targetKey.isEmpty()) return;
                                                if (projectId.isEmpty()
                                                        || projectId.equals(a.session.projectId)) {
                                                    BadgeStore.get()
                                                            .setUnitUnread(
                                                                    a,
                                                                    targetKey,
                                                                    !isNew,
                                                                    () -> {
                                                                        a.toast(
                                                                                a.getString(
                                                                                        isNew
                                                                                                ? R.string
                                                                                                        .badge_marked_read
                                                                                                : R.string
                                                                                                        .badge_marked_unread));
                                                                        if (onChanged != null)
                                                                            onChanged.run();
                                                                    });
                                                } else {
                                                    a.call(
                                                            () -> {
                                                                JSONObject body = new JSONObject();
                                                                JSONArray arr =
                                                                        new JSONArray()
                                                                                .put(targetKey);
                                                                if (!isNew)
                                                                    body.put("unopened", arr);
                                                                else
                                                                    body.put("items", arr)
                                                                            .put("opened", arr);
                                                                return a.api.post(
                                                                        "/api/needs/seen?project="
                                                                                + ArkClient.enc(
                                                                                        projectId),
                                                                        body);
                                                            },
                                                            ok -> {
                                                                BadgeStore.get().invalidate();
                                                                a.toast(
                                                                        a.getString(
                                                                                isNew
                                                                                        ? R.string
                                                                                                .badge_marked_read
                                                                                        : R.string
                                                                                                .badge_marked_unread));
                                                                if (onChanged != null)
                                                                    onChanged.run();
                                                            });
                                                }
                                            }));
                    break;
                case ID_STATUS:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_check)
                                    .withLabel(a.getString(R.string.change_status))
                                    .withAction(
                                            () ->
                                                    chooseStatus(
                                                            a,
                                                            uid,
                                                            status,
                                                            projectId.equals(a.session.projectId)
                                                                    ? null
                                                                    : projectId,
                                                            onChanged != null
                                                                    ? onChanged
                                                                    : a::reload)));
                    break;
                case ID_COPY_UID:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.ni_copy))
                                    .withAction(
                                            () -> {
                                                ActionSheet.copyToClipboard(a, "UID", uid);
                                                a.toast(a.getString(R.string.ni_copied_uid, uid));
                                            }));
                    break;
                case ID_COPY_TITLE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.cm_copy_title))
                                    .withAction(
                                            () -> {
                                                ActionSheet.copyToClipboard(a, "Title", title);
                                                a.toast(a.getString(R.string.cm_copied_plain));
                                            }));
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
        if (!type.isEmpty()) {
            builder.pill(Labels.of(a, type), Ui.typeColor(a, type), Ui.typeSoft(a, type), false);
        }
        if (!uid.isEmpty()) {
            builder.pill(uid, Ui.muted(a), Ui.codeBg(a), true);
        }
        builder.title(title.isEmpty() ? uid : title).addAll(hydrated).show();
    }

    private static void openTopic(BaseActivity a, JSONObject unit) {
        String uid = ResearchModel.text(unit, "uid");
        if ("topic".equals(ResearchModel.text(unit, "type"))) {
            a.startActivity(ResearchActivity.topic(a, uid));
            return;
        }
        List<String> refs = new ArrayList<>();
        List<String> labels = new ArrayList<>();
        JSONArray topics = unit.optJSONArray("topics");
        if (topics != null) {
            for (int i = 0; i < topics.length(); i++) {
                JSONObject t = topics.optJSONObject(i);
                if (t != null) {
                    String ref = ResearchModel.text(t, "uid");
                    if (!ref.isEmpty()) {
                        refs.add(ref);
                        String name = ResearchModel.text(t, "title");
                        labels.add(name.isEmpty() ? ref : name + " · " + ref);
                    }
                } else {
                    String raw = topics.optString(i, "");
                    if (!raw.isEmpty()) {
                        refs.add(raw);
                        labels.add(raw);
                    }
                }
            }
        }
        String single = ResearchModel.text(unit, "topic_uid");
        if (refs.isEmpty() && !single.isEmpty()) {
            refs.add(single);
            labels.add(single);
        }
        if (refs.isEmpty()) return;
        if (refs.size() == 1) {
            a.startActivity(ResearchActivity.topic(a, refs.get(0)));
            return;
        }
        new ArkDialogs.Platform(a)
                .setTitle(R.string.ni_topics)
                .setItems(
                        labels.toArray(new String[0]),
                        (d, which) -> a.startActivity(ResearchActivity.topic(a, refs.get(which))))
                .setNegativeButton(R.string.cancel, null)
                .show();
    }

    private static void chooseStatus(
            BaseActivity a, String uid, String current, String projectId, Runnable onDone) {
        String[] labels = new String[Board.STATUSES.size()];
        int checked = -1;
        for (int i = 0; i < labels.length; i++) {
            labels[i] = TasksPage.statusLabel(a, Board.STATUSES.get(i));
            if (Board.STATUSES.get(i).equals(current)) checked = i;
        }
        String path =
                "/api/units/"
                        + ArkClient.enc(uid)
                        + (projectId == null || projectId.isEmpty()
                                ? ""
                                : "?project=" + ArkClient.enc(projectId));
        new ArkDialogs.Platform(a)
                .setTitle(R.string.change_status)
                .setSingleChoiceItems(
                        labels,
                        checked,
                        (d, which) -> {
                            d.dismiss();
                            String next = Board.STATUSES.get(which);
                            if (!next.equals(current)) {
                                a.call(
                                        () ->
                                                a.api.patch(
                                                        path,
                                                        new JSONObject().put("status", next)),
                                        result -> {
                                            a.toast(
                                                    a.getString(
                                                            R.string.status_changed,
                                                            TasksPage.statusLabel(a, next)));
                                            if (onDone != null) onDone.run();
                                        });
                            }
                        })
                .setNegativeButton(R.string.cancel, null)
                .show();
    }

    private static void assign(BaseActivity a, String uid) {
        String path = "/api/units/" + ArkClient.enc(uid);
        a.call(
                () ->
                        new JSONObject()
                                .put("member", a.api.getFresh(path).getJSONObject("unit"))
                                .put("directory", a.api.get("/api/project/assignees")),
                values -> {
                    JSONObject unit = values.optJSONObject("member");
                    String current = ResearchModel.text(unit, "assignee");
                    List<String> names = new ArrayList<>(), labels = new ArrayList<>();
                    names.add("");
                    labels.add(a.getString(R.string.oe_unassigned));
                    for (JSONObject account :
                            ResearchModel.rows(
                                    values.optJSONObject("directory").optJSONArray("users"))) {
                        String name = ResearchModel.text(account, "username");
                        if (name.isEmpty()) continue;
                        names.add(name);
                        String display = ResearchModel.text(account, "display_name");
                        labels.add(
                                display.isEmpty() || display.equals(name)
                                        ? name
                                        : display + " (" + name + ")");
                    }
                    new ArkDialogs.Platform(a)
                            .setTitle(R.string.oe_assignee)
                            .setSingleChoiceItems(
                                    labels.toArray(new String[0]),
                                    names.indexOf(current),
                                    (d, index) -> {
                                        d.dismiss();
                                        String next = names.get(index);
                                        if (!current.equals(next))
                                            a.call(
                                                    () ->
                                                            a.api.patch(
                                                                    path,
                                                                    new JSONObject()
                                                                            .put(
                                                                                    "assignee",
                                                                                    next.isEmpty()
                                                                                            ? JSONObject
                                                                                                    .NULL
                                                                                            : next)),
                                                    result -> a.reload());
                                    })
                            .setNegativeButton(R.string.cancel, null)
                            .show();
                });
    }
}
