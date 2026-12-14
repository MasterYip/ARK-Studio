/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.View;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Board;
import com.masteryip.arkstudio.model.SimpleFeedModel;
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
        showForProject(a, null, null, unit, offerDetails, null, extraTop, null);
    }

    /**
     * Attaches the full desktop-parity long-press context menu ({@code unit-menu.js}) to any
     * {@link SimpleFeedModel.FeedItem} view (unit, review group, or agent session) across projects.
     */
    static void attachFeedItem(
            BaseActivity a,
            View view,
            SimpleFeedModel.FeedItem item,
            Runnable onOpen,
            Runnable onChanged) {
        if (a == null || view == null || item == null) return;
        ActionSheet.bindLongPress(view, () -> showForFeedItem(a, item, onOpen, onChanged));
    }

    /**
     * Opens the full desktop-parity long-press context menu for a {@link SimpleFeedModel.FeedItem}
     * (supporting units, review groups, and agent sessions across both current and other projects).
     */
    static void showForFeedItem(
            BaseActivity a,
            SimpleFeedModel.FeedItem item,
            Runnable onOpen,
            Runnable onChanged) {
        if (a == null || item == null) return;
        Runnable refresh = () -> {
            BadgeStore.get().invalidate();
            SimpleFeedCache.invalidate();
            if (onChanged != null) onChanged.run();
            else a.reload();
        };
        if (item.isSession()) {
            JSONObject stub = new JSONObject();
            try {
                stub.put("id", item.sessionId);
                stub.put("title", item.title);
                stub.put("status", item.status.isEmpty() ? "running" : item.status);
                if (!item.unitUid.isEmpty()) stub.put("task_ref", item.unitUid);
            } catch (org.json.JSONException ignored) {}
            if (isSameProject(a, item.projectId)) {
                SessionMenu.show(a, stub, null, true, onOpen, refresh, refresh);
            } else {
                JSONObject proj = new JSONObject();
                try {
                    proj.put("id", item.projectId);
                    proj.put("name", item.projectName);
                } catch (org.json.JSONException ignored) {}
                SessionMenu.showCrossProject(a, proj, stub, onOpen);
            }
            return;
        }
        if (item.isReviewGroup()) {
            JSONObject rg = buildUnitJsonFromFeedItem(item);
            try {
                if (!item.reviewGroupId.isEmpty()) {
                    rg.put("id", item.reviewGroupId);
                    rg.put("uid", item.reviewGroupId);
                }
            } catch (org.json.JSONException ignored) {}
            showForReviewGroup(a, item.projectId, item.projectName, rg, onOpen, refresh);
            return;
        }
        if (item.isAutoGroup()) {
            showForAutoGroup(a, item, onOpen, refresh);
            return;
        }
        JSONObject unit = buildUnitJsonFromFeedItem(item);
        showForProject(a, item.projectId, item.projectName, unit, true, onOpen, AutoApprovalDialogs.feedMenuItems(a, item, refresh), refresh);
    }

    private static void showForAutoGroup(
            BaseActivity a,
            SimpleFeedModel.FeedItem item,
            Runnable onOpen,
            Runnable refresh) {
        if (a == null || item == null) return;
        boolean isApproval = SimpleFeedModel.KIND_APPROVAL.equals(item.kind);
        int count = Math.max(2, item.batchCount());
        String pillText = ZhihuReviewCardView.kindLabel(a, item);
        String subtitle = android.text.TextUtils.join(" · ", item.groupMemberUids);
        ActionSheet.Builder sheet = ActionSheet.with(a)
                .pill(pillText, ZhihuReviewCardView.kindColor(a, item.kind),
                        ZhihuReviewCardView.kindSoft(a, item.kind), false)
                .title(item.title)
                .subtitle(subtitle.isEmpty() ? item.projectName : subtitle);
        AutoApprovalDialogs.prependMenuItem(a, sheet, item, refresh);
        if (onOpen != null) {
            sheet.add(ActionSheet.Item.of("open", a.getString(R.string.ni_details),
                    R.drawable.ic_web_overview, 1, onOpen));
        }
        if (!"read_only".equals(a.session.permission)) {
            final boolean unread = item.unread;
            final List<String> seenKeys = SimpleFeedCache.collectSeenKeys(item);
            if (!seenKeys.isEmpty()) {
                sheet.add(ActionSheet.Item.of(
                        unread ? ID_MARK_READ : ID_MARK_UNREAD,
                        a.getString(unread ? R.string.badge_mark_read : R.string.badge_mark_unread),
                        R.drawable.ic_pulse_check, 1, () -> {
                            ArkClient client = scopedClient(a, item.projectId);
                            a.call(() -> {
                                JSONArray arr = new JSONArray();
                                for (String k : seenKeys) arr.put(k);
                                JSONObject body = new JSONObject();
                                if (unread) body.put("items", arr).put("opened", arr);
                                else body.put("unopened", arr);
                                return client.post("/api/needs/seen", body);
                            }, ok -> {
                                if (unread) SimpleFeedCache.markFeedItemRead(a.session, item);
                                else SimpleFeedCache.markStale();
                                BadgeStore.get().invalidate();
                                a.toast(a.getString(unread ? R.string.badge_marked_read : R.string.badge_marked_unread));
                                if (refresh != null) refresh.run();
                            });
                        }));
            }
        }
        if (!a.session.isReadOnly()) {
            sheet.add(ActionSheet.Item.of("batch_accept",
                    a.getString(isApproval ? R.string.simple_action_approve_all : R.string.review_accept_all),
                    R.drawable.ic_pulse_check, 2,
                    com.masteryip.arkstudio.ui.Async.start(a, SimpleFeedDetailActivity.intentWithAction(
                            a, item, isApproval ? SimpleFeedDetailActivity.ACTION_APPROVE
                                    : SimpleFeedDetailActivity.ACTION_ACCEPT, false))));
            sheet.add(ActionSheet.Item.of("batch_send_back",
                    a.getString(R.string.needs_send_back),
                    R.drawable.ic_web_undo, 2,
                    com.masteryip.arkstudio.ui.Async.start(a, SimpleFeedDetailActivity.intentWithAction(
                            a, item, SimpleFeedDetailActivity.ACTION_SEND_BACK, false))));
        }
        if (!item.groupMemberUids.isEmpty()) {
            String joined = android.text.TextUtils.join(", ", item.groupMemberUids);
            sheet.add(ActionSheet.Item.of("copy_uid", a.getString(R.string.ni_copy),
                    R.drawable.ic_web_copy, 3, () -> {
                        ActionSheet.copyToClipboard(a, "UIDs", joined);
                        a.toast(a.getString(R.string.ni_copied_uid, count + " items"));
                    }));
        }
        sheet.show();
    }

    public static JSONObject buildUnitJsonFromFeedItem(SimpleFeedModel.FeedItem item) {
        JSONObject obj = new JSONObject();
        if (item == null) return obj;
        if (item.rawItem != null) {
            java.util.Iterator<String> it = item.rawItem.keys();
            while (it.hasNext()) {
                String k = it.next();
                try {
                    obj.put(k, item.rawItem.opt(k));
                } catch (org.json.JSONException ignored) {}
            }
        }
        try {
            if (obj.optString("uid", "").isEmpty() && !item.unitUid.isEmpty()) {
                obj.put("uid", item.unitUid);
            }
            if (obj.optString("uid", "").isEmpty() && !item.uid.isEmpty()) {
                obj.put("uid", item.uid);
            }
            if (obj.optString("title", "").isEmpty() && !item.title.isEmpty()) {
                obj.put("title", item.title);
            }
            if (obj.optString("type", "").isEmpty() && !item.unitType.isEmpty()) {
                obj.put("type", item.unitType);
            }
            if (obj.optString("status", "").isEmpty() && !item.status.isEmpty()) {
                obj.put("status", item.status);
            }
            obj.put("new", item.unread);
        } catch (org.json.JSONException ignored) {}
        return obj;
    }

    private static boolean isSameProject(BaseActivity a, String projectId) {
        if (projectId == null || projectId.trim().isEmpty()) return true;
        return a != null && a.session != null && projectId.trim().equals(a.session.projectId);
    }

    private static ArkClient scopedClient(BaseActivity a, String projectId) {
        if (isSameProject(a, projectId)) return a.api;
        return a.api.forProject(projectId.trim());
    }

    /**
     * Full desktop-parity unit context menu ({@code unit-menu.js}) with cross-project support.
     * Navigation actions targeting another project use {@link BaseActivity#openProjectDestination};
     * mutations (status, markers, assignee, topics, unread, history, export, trash) send
     * {@code X-ARK-Project} directly via {@link ArkClient#forProject(String)}.
     */
    static void showForProject(
            BaseActivity a,
            String projectId,
            String projectName,
            JSONObject unit,
            boolean offerDetails,
            Runnable onOpenDetails,
            List<ActionSheet.Item> extraTop,
            Runnable onChanged) {
        if (a == null || unit == null) return;
        String uid = ResearchModel.text(unit, "uid");
        if (uid.isEmpty()) return;
        String type = ResearchModel.text(unit, "type");
        String status = ResearchModel.text(unit, "status");
        String title = ResearchModel.text(unit, "title");
        if (title.isEmpty()) title = uid;

        final String targetProjId = isSameProject(a, projectId)
                ? (a.session == null ? "" : a.session.projectId)
                : projectId.trim();
        final String targetProjName = (projectName == null || projectName.trim().isEmpty())
                ? (isSameProject(a, projectId) && a.session != null ? a.session.projectName : targetProjId)
                : projectName.trim();
        final boolean sameProject = isSameProject(a, targetProjId);
        final Runnable done = onChanged != null ? onChanged : a::reload;

        boolean readOnly = a.session.isReadOnly();
        boolean canToggleUnread = !"read_only".equals(a.session.permission);
        boolean isNew = unit.optBoolean("new", false);
        String seenKey = ResearchModel.text(unit, "key");
        if (seenKey.isEmpty()) seenKey = "u:" + uid;
        final String targetSeenKey = seenKey;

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
                                    .withAction(() -> {
                                        if (onOpenDetails != null) {
                                            onOpenDetails.run();
                                        } else if (sameProject) {
                                            a.startActivity("task".equals(type)
                                                    ? TaskActivity.intent(a, uid)
                                                    : NodeActivity.intent(a, uid));
                                        } else {
                                            a.openProjectDestination(targetProjId, targetProjName,
                                                    "task".equals(type)
                                                            ? TaskActivity.intent(a, uid)
                                                            : NodeActivity.intent(a, uid));
                                        }
                                    }));
                    break;
                case ID_OPEN_TOPIC:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_layers)
                                    .withLabel(a.getString(R.string.cm_open_topic))
                                    .withAction(() -> openTopic(a, targetProjId, targetProjName, unit)));
                    break;
                case ID_EDITOR:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_edit)
                                    .withLabel(a.getString(R.string.web_editor))
                                    .withAction(() -> {
                                        android.content.Intent ed = EditorActivity.unit(a, uid);
                                        if (sameProject) a.startActivity(ed);
                                        else a.openProjectDestination(targetProjId, targetProjName, ed);
                                    }));
                    break;
                case ID_LOCATE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_map)
                                    .withLabel(a.getString(R.string.ni_locate))
                                    .withAction(() -> {
                                        android.content.Intent mapIntent =
                                                WorkspaceMapActivity.open(a).putExtra("locate", uid);
                                        if (sameProject) {
                                            a.startActivity(mapIntent);
                                            a.overridePendingTransition(0, 0);
                                        } else {
                                            a.openProjectDestination(targetProjId, targetProjName, mapIntent);
                                        }
                                    }));
                    break;
                case ID_HISTORY:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_history)
                                    .withLabel(a.getString(R.string.rs_history))
                                    .withAction(() -> GraphNodeActions.history(a, targetProjId, uid)));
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
                                    .withAction(() -> toggleUnread(
                                            a, targetProjId, targetSeenKey, uid, isNew, done)));
                    break;
                case ID_STATUS:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_pulse_check)
                                    .withLabel(a.getString(R.string.change_status))
                                    .withAction(() -> chooseStatus(
                                            a, uid, status, sameProject ? null : targetProjId, done)));
                    break;
                case ID_DISPATCH:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_play)
                                    .withLabel(a.getString(R.string.board_dispatch_session))
                                    .withAction(() -> {
                                        if (sameProject) {
                                            new SessionDialogs(a).launch(uid);
                                        } else {
                                            a.openProjectDestination(targetProjId, targetProjName,
                                                    TaskActivity.intent(a, uid));
                                        }
                                    }));
                    break;
                case ID_MARKERS:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_tag)
                                    .withLabel(a.getString(R.string.prefs_markers))
                                    .withAction(() -> {
                                        if (sameProject) {
                                            NodeMarkers.choose(a, uid);
                                        } else {
                                            MarkerPickerSheet.show(a, targetProjId, uid, null, tags -> done.run());
                                        }
                                    }));
                    break;
                case ID_ASSIGNEE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_user)
                                    .withLabel(a.getString(R.string.oe_assignee))
                                    .withAction(() -> assign(a, targetProjId, uid, done)));
                    break;
                case ID_ADD_TOPIC:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_layers)
                                    .withLabel(a.getString(R.string.ni_add_topic))
                                    .withAction(() -> NodeTopics.choose(a, targetProjId, uid, done)));
                    break;
                case ID_EXPORT_BUNDLE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_download)
                                    .withLabel(a.getString(R.string.graph_export_bundle))
                                    .withAction(
                                            () ->
                                                    ActionSheet.pick(
                                                            a,
                                                            R.string.graph_export_bundle,
                                                            new String[] {
                                                                a.getString(
                                                                        R.string.ni_bundle_node),
                                                                a.getString(
                                                                        R.string
                                                                                .ni_bundle_neighbors)
                                                            },
                                                            depth ->
                                                                    GraphNodeActions.export(
                                                                            a,
                                                                            targetProjId,
                                                                            Collections
                                                                                    .singletonList(
                                                                                            uid),
                                                                            depth))));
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
                    if (!title.isEmpty() && !title.equals(uid)) {
                        final String copyTitle = title;
                        hydrated.add(
                                ActionSheet.Item.of(
                                        ID_COPY_TITLE,
                                        a.getString(R.string.cm_copy_title),
                                        R.drawable.ic_web_copy,
                                        3,
                                        () -> {
                                            ActionSheet.copyToClipboard(a, "Title", copyTitle);
                                            a.toast(a.getString(R.string.cm_copied_plain));
                                        }));
                    }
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
                                                                                            scopedClient(a, targetProjId).post(
                                                                                                    "/api/units/"
                                                                                                            + ArkClient
                                                                                                                    .enc(
                                                                                                                            uid)
                                                                                                            + "/archive",
                                                                                                    new JSONObject()),
                                                                                    ok -> {
                                                                                        SimpleFeedCache.removeFeedItem(
                                                                                                a.session, targetProjId, uid, "");
                                                                                        if (!offerDetails)
                                                                                            a.finish();
                                                                                        else
                                                                                            done.run();
                                                                                    }))
                                                            .show()));
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        ActionSheet.Builder builder = ActionSheet.with(a);
        if (!sameProject && !targetProjName.isEmpty()) {
            builder.pill(targetProjName, Ui.accent(a), Ui.accentSoft(a), false);
        }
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

    private static void toggleUnread(
            BaseActivity a,
            String projectId,
            String targetKey,
            String uidForSameProject,
            boolean currentlyNew,
            Runnable onDone) {
        if (targetKey == null || targetKey.isEmpty()) return;
        final boolean nextUnread = !currentlyNew;
        final String effectivePid = (projectId == null || projectId.trim().isEmpty())
                ? (a.session == null ? "" : a.session.projectId)
                : projectId.trim();
        SimpleFeedCache.setFeedItemUnread(a.session, effectivePid, targetKey, uidForSameProject, nextUnread);
        SimpleFeedDetailActivity.mutationVersion++;
        if (a instanceof ShellActivity) {
            ((ShellActivity) a).refreshHomeFeedAfterUnreadToggle();
        } else {
            a.applyBadges();
        }
        if (isSameProject(a, projectId)) {
            BadgeStore.get().setUnitUnread(
                    a,
                    uidForSameProject != null && !uidForSameProject.isEmpty() ? uidForSameProject : targetKey,
                    nextUnread,
                    () -> {
                        if (a instanceof ShellActivity) {
                            ((ShellActivity) a).refreshHomeFeedAfterUnreadToggle();
                        } else {
                            a.applyBadges();
                        }
                        a.toast(a.getString(currentlyNew
                                ? R.string.badge_marked_read : R.string.badge_marked_unread));
                        if (onDone != null) onDone.run();
                    });
        } else {
            a.call(
                    () -> {
                        JSONObject body = new JSONObject();
                        JSONArray arr = new JSONArray().put(targetKey);
                        if (nextUnread) body.put("unopened", arr);
                        else body.put("items", arr).put("opened", arr);
                        return scopedClient(a, projectId).post("/api/needs/seen", body);
                    },
                    ok -> {
                        BadgeStore.get().invalidate();
                        if (a instanceof ShellActivity) {
                            ((ShellActivity) a).refreshHomeFeedAfterUnreadToggle();
                        } else {
                            a.applyBadges();
                        }
                        a.toast(a.getString(currentlyNew
                                ? R.string.badge_marked_read : R.string.badge_marked_unread));
                        if (onDone != null) onDone.run();
                    });
        }
    }

    /** Context sheet for review group cards (Mark read/unread, Open group, Copy group ID). */
    static void showForReviewGroup(
            BaseActivity a, JSONObject group, Runnable onOpen, Runnable onChanged) {
        showForReviewGroup(a, null, null, group, onOpen, onChanged);
    }

    static void showForReviewGroup(
            BaseActivity a,
            String projectId,
            String projectName,
            JSONObject group,
            Runnable onOpen,
            Runnable onChanged) {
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
        final boolean sameProject = isSameProject(a, projectId);
        final Runnable done = onChanged != null ? onChanged : a::reload;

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
                                    .withAction(() -> toggleUnread(
                                            a, projectId, targetKey, targetKey, isNew, done)));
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
                    if (!title.isEmpty() && !title.equals(id)) {
                        final String copyTitle = title;
                        hydrated.add(
                                ActionSheet.Item.of(
                                        ID_COPY_TITLE,
                                        a.getString(R.string.cm_copy_title),
                                        R.drawable.ic_web_copy,
                                        2,
                                        () -> {
                                            ActionSheet.copyToClipboard(a, "Title", copyTitle);
                                            a.toast(a.getString(R.string.cm_copied_plain));
                                        }));
                    }
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        AutoApprovalDialogs.prependReviewGroupMenuItem(a, hydrated, projectId, group, done);
        ActionSheet.Builder sheet = ActionSheet.with(a);
        if (!sameProject && projectName != null && !projectName.trim().isEmpty()) {
            sheet.pill(projectName.trim(), Ui.accent(a), Ui.accentSoft(a), false);
        }
        sheet.pill(a.getString(R.string.review_group), Ui.ok(a), Ui.okSoft(a), false)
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
                                            () -> toggleUnread(
                                                    a,
                                                    projectId,
                                                    targetKey,
                                                    targetKey,
                                                    isNew,
                                                    onChanged)));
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

    private static void openTopic(BaseActivity a, String projectId, String projectName, JSONObject unit) {
        boolean sameProject = isSameProject(a, projectId);
        String uid = ResearchModel.text(unit, "uid");
        if ("topic".equals(ResearchModel.text(unit, "type"))) {
            android.content.Intent intent = ResearchActivity.topic(a, uid);
            if (sameProject) a.startActivity(intent);
            else a.openProjectDestination(projectId, projectName, intent);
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
            android.content.Intent intent = ResearchActivity.topic(a, refs.get(0));
            if (sameProject) a.startActivity(intent);
            else a.openProjectDestination(projectId, projectName, intent);
            return;
        }
        ActionSheet.pick(
                a,
                R.string.ni_topics,
                labels.toArray(new String[0]),
                which -> {
                    android.content.Intent intent = ResearchActivity.topic(a, refs.get(which));
                    if (sameProject) a.startActivity(intent);
                    else a.openProjectDestination(projectId, projectName, intent);
                });
    }

    private static void chooseStatus(
            BaseActivity a, String uid, String current, String projectId, Runnable onDone) {
        String[] labels = new String[Board.STATUSES.size()];
        int checked = -1;
        for (int i = 0; i < labels.length; i++) {
            labels[i] = TasksPage.statusLabel(a, Board.STATUSES.get(i));
            if (Board.STATUSES.get(i).equals(current)) checked = i;
        }
        String path = "/api/units/" + ArkClient.enc(uid);
        ArkClient client = scopedClient(a, projectId);
        ActionSheet.choose(
                a,
                R.string.change_status,
                labels,
                checked,
                which -> {
                    String next = Board.STATUSES.get(which);
                    if (!next.equals(current)) {
                        a.call(
                                () ->
                                        client.patch(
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
                });
    }

    private static void assign(BaseActivity a, String projectId, String uid, Runnable onDone) {
        String path = "/api/units/" + ArkClient.enc(uid);
        ArkClient client = scopedClient(a, projectId);
        a.call(
                () ->
                        new JSONObject()
                                .put("member", client.getFresh(path).getJSONObject("unit"))
                                .put("directory", client.get("/api/project/assignees")),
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
                    ActionSheet.choose(
                            a,
                            R.string.oe_assignee,
                            labels.toArray(new String[0]),
                            names.indexOf(current),
                            index -> {
                                String next = names.get(index);
                                if (!current.equals(next))
                                    a.call(
                                            () ->
                                                    client.patch(
                                                            path,
                                                            new JSONObject()
                                                                    .put(
                                                                            "assignee",
                                                                            next.isEmpty()
                                                                                    ? JSONObject
                                                                                            .NULL
                                                                                    : next)),
                                            result -> {
                                                if (onDone != null) onDone.run();
                                                else a.reload();
                                            });
                            });
                });
    }
}
