/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.LineMenu;
import com.masteryip.arkstudio.NodeMenu;
import com.masteryip.arkstudio.SessionMenu;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/** Pure-Java JVM unit tests for ActionSheet, NodeMenu, SessionMenu, and LineMenu (T-0258). */
public class ContextMenusTest {

    private static List<String> idsOf(List<ActionSheet.Item> items) {
        List<String> out = new ArrayList<>(items.size());
        for (ActionSheet.Item item : items) out.add(item.id);
        return out;
    }

    private static ActionSheet.Item find(List<ActionSheet.Item> items, String id) {
        for (ActionSheet.Item item : items) {
            if (id.equals(item.id)) return item;
        }
        return null;
    }

    // ------------------------------------------------------------- ActionSheet

    @Test
    public void actionSheetGroupsItemsAndPreservesMetadata() {
        ActionSheet.Item a = ActionSheet.Item.of("a", "Open", 0, 1, null).withSubtitle("sub").withBadge("NEW");
        ActionSheet.Item b = ActionSheet.Item.of("b", "Edit", 0, 1, null).withEnabled(false);
        ActionSheet.Item c = ActionSheet.Item.danger("c", "Delete", 0, 2, null);

        assertEquals("sub", a.subtitle);
        assertEquals("NEW", a.badge);
        assertTrue(a.enabled);
        assertFalse(a.danger);
        assertFalse(b.enabled);
        assertTrue(c.danger);

        List<List<ActionSheet.Item>> groups = ActionSheet.groupItems(Arrays.asList(a, null, b, c));
        assertEquals(2, groups.size());
        assertEquals(Arrays.asList("a", "b"), idsOf(groups.get(0)));
        assertEquals(Collections.singletonList("c"), idsOf(groups.get(1)));
        assertTrue(ActionSheet.groupItems(Collections.emptyList()).isEmpty());
        assertTrue(ActionSheet.groupItems(null).isEmpty());
    }

    // ---------------------------------------------------------------- NodeMenu

    @Test
    public void nodeMenuWritableTaskIncludesDispatchAndMutations() throws Exception {
        JSONObject task = new JSONObject()
                .put("uid", "T-101")
                .put("type", "task")
                .put("status", "active")
                .put("title", "Wire context menus")
                .put("new", true);

        List<ActionSheet.Item> items = NodeMenu.buildItems(task, true, false, true, null);
        List<String> ids = idsOf(items);

        assertTrue(ids.contains(NodeMenu.ID_DETAILS));
        assertFalse(ids.contains(NodeMenu.ID_OPEN_TOPIC));
        assertTrue(ids.contains(NodeMenu.ID_EDITOR));
        assertTrue(ids.contains(NodeMenu.ID_LOCATE));
        assertTrue(ids.contains(NodeMenu.ID_HISTORY));
        assertTrue(ids.contains(NodeMenu.ID_MARK_READ));
        assertFalse(ids.contains(NodeMenu.ID_MARK_UNREAD));
        assertTrue(ids.contains(NodeMenu.ID_STATUS));
        assertTrue(ids.contains(NodeMenu.ID_DISPATCH));
        assertTrue(ids.contains(NodeMenu.ID_MARKERS));
        assertTrue(ids.contains(NodeMenu.ID_ASSIGNEE));
        assertTrue(ids.contains(NodeMenu.ID_ADD_TOPIC));
        assertTrue(ids.contains(NodeMenu.ID_EXPORT_BUNDLE));
        assertTrue(ids.contains(NodeMenu.ID_COPY_UID));
        assertTrue(ids.contains(NodeMenu.ID_TRASH));
        assertTrue(find(items, NodeMenu.ID_TRASH).danger);
        assertEquals(4, ActionSheet.groupItems(items).size());
    }

    @Test
    public void nodeMenuReadOnlyAndNonTaskOmitsMutationsAndDispatch() throws Exception {
        JSONObject note = new JSONObject()
                .put("uid", "N-42")
                .put("type", "note")
                .put("status", "open")
                .put("title", "Architecture note")
                .put("new", false);

        List<ActionSheet.Item> ro = NodeMenu.buildItems(note, false, true, false, null);
        List<String> roIds = idsOf(ro);

        assertFalse(roIds.contains(NodeMenu.ID_DETAILS));
        assertFalse(roIds.contains(NodeMenu.ID_MARK_READ));
        assertFalse(roIds.contains(NodeMenu.ID_MARK_UNREAD));
        assertFalse(roIds.contains(NodeMenu.ID_STATUS));
        assertFalse(roIds.contains(NodeMenu.ID_DISPATCH));
        assertFalse(roIds.contains(NodeMenu.ID_MARKERS));
        assertFalse(roIds.contains(NodeMenu.ID_ASSIGNEE));
        assertFalse(roIds.contains(NodeMenu.ID_ADD_TOPIC));
        assertFalse(roIds.contains(NodeMenu.ID_TRASH));
        assertTrue(roIds.contains(NodeMenu.ID_EDITOR));
        assertTrue(roIds.contains(NodeMenu.ID_LOCATE));
        assertTrue(roIds.contains(NodeMenu.ID_EXPORT_BUNDLE));
        assertTrue(roIds.contains(NodeMenu.ID_COPY_UID));

        // Writable note still omits dispatch, whereas idea/question/claim include dispatch (D-0770)
        List<ActionSheet.Item> rw = NodeMenu.buildItems(note, true, false, true, null);
        List<String> rwIds = idsOf(rw);
        assertFalse(rwIds.contains(NodeMenu.ID_DISPATCH));
        assertTrue(rwIds.contains(NodeMenu.ID_MARK_UNREAD));
        assertTrue(rwIds.contains(NodeMenu.ID_STATUS));

        for (String kind : new String[]{"idea", "question", "claim"}) {
            JSONObject u = new JSONObject().put("uid", "U-1").put("type", kind).put("status", "open");
            assertTrue("Expected dispatch for " + kind,
                    idsOf(NodeMenu.buildItems(u, true, false, false, null)).contains(NodeMenu.ID_DISPATCH));
        }
        JSONObject archivedTask = new JSONObject().put("uid", "T-9").put("type", "task").put("status", "archived");
        assertFalse(idsOf(NodeMenu.buildItems(archivedTask, true, false, false, null)).contains(NodeMenu.ID_DISPATCH));
        JSONObject doneTask = new JSONObject().put("uid", "T-10").put("type", "task").put("status", "done");
        assertFalse(idsOf(NodeMenu.buildItems(doneTask, true, false, false, null)).contains(NodeMenu.ID_DISPATCH));
        JSONObject activeTask = new JSONObject().put("uid", "T-11").put("type", "task").put("status", "active");
        List<ActionSheet.Item> activeItems = NodeMenu.buildItems(activeTask, true, false, false, null);
        assertEquals("Reassign to another agent", find(activeItems, NodeMenu.ID_DISPATCH).label);
    }

    @Test
    public void nodeMenuOffersOpenTopicAndDeduplicatesExtraUnread() throws Exception {
        JSONObject member = new JSONObject()
                .put("uid", "C-7")
                .put("type", "claim")
                .put("new", true)
                .put("topics", new JSONArray().put(new JSONObject().put("uid", "TP-1").put("title", "Core")));

        ActionSheet.Item extraRead = ActionSheet.Item.of(NodeMenu.ID_MARK_READ, "Mark read", 0, 0, null);
        ActionSheet.Item extraRemove = ActionSheet.Item.danger("remove_from_topic", "Remove", 0, 0, null);
        List<ActionSheet.Item> items = NodeMenu.buildItems(
                member, true, false, true, Arrays.asList(extraRead, extraRemove));
        List<String> ids = idsOf(items);

        assertEquals(NodeMenu.ID_MARK_READ, ids.get(0));
        assertEquals("remove_from_topic", ids.get(1));
        assertTrue(ids.contains(NodeMenu.ID_OPEN_TOPIC));
        // Unread toggle must not be duplicated in group 1
        assertEquals(1, Collections.frequency(ids, NodeMenu.ID_MARK_READ));

        JSONObject topicUnit = new JSONObject().put("uid", "TP-9").put("type", "topic");
        assertTrue(idsOf(NodeMenu.buildItems(topicUnit, true, true, false, null))
                .contains(NodeMenu.ID_OPEN_TOPIC));
    }

    @Test
    public void nodeMenuReviewGroupAndCrossProjectItems() throws Exception {
        JSONObject rg = new JSONObject()
                .put("id", "rg-12")
                .put("title", "Batch review")
                .put("new", true);
        List<ActionSheet.Item> rgItems = NodeMenu.buildReviewGroupItems(rg, true);
        assertEquals(
                Arrays.asList(NodeMenu.ID_MARK_READ, NodeMenu.ID_GROUP_OPEN, NodeMenu.ID_GROUP_COPY_ID),
                idsOf(rgItems));

        List<ActionSheet.Item> rgRo = NodeMenu.buildReviewGroupItems(rg, false);
        assertEquals(Arrays.asList(NodeMenu.ID_GROUP_OPEN, NodeMenu.ID_GROUP_COPY_ID), idsOf(rgRo));

        JSONObject crossUnit = new JSONObject()
                .put("uid", "T-99")
                .put("title", "Cross-project task")
                .put("new", false);
        List<ActionSheet.Item> cpWritable =
                NodeMenu.buildCrossProjectItems(crossUnit, "Alpha", false, true);
        assertEquals(
                Arrays.asList(
                        NodeMenu.ID_OPEN_IN_PROJECT,
                        NodeMenu.ID_MARK_UNREAD,
                        NodeMenu.ID_STATUS,
                        NodeMenu.ID_COPY_UID,
                        NodeMenu.ID_COPY_TITLE),
                idsOf(cpWritable));

        List<ActionSheet.Item> cpReadOnly =
                NodeMenu.buildCrossProjectItems(crossUnit, "Alpha", true, false);
        assertEquals(
                Arrays.asList(NodeMenu.ID_OPEN_IN_PROJECT, NodeMenu.ID_COPY_UID, NodeMenu.ID_COPY_TITLE),
                idsOf(cpReadOnly));
    }

    // ------------------------------------------------------------- SessionMenu

    @Test
    public void sessionMenuRunningVsStoppedLinkedTaskAndReadOnly() throws Exception {
        JSONObject running = new JSONObject()
                .put("id", "s_run_1")
                .put("title", "Build Android")
                .put("status", "running")
                .put("task_ref", "T-258");

        List<ActionSheet.Item> runningItems = SessionMenu.buildItems(running, true, false, true);
        List<String> runIds = idsOf(runningItems);
        assertTrue(runIds.contains(SessionMenu.ID_OPEN));
        assertTrue(runIds.contains(SessionMenu.ID_OPEN_TASK));
        assertTrue(runIds.contains(SessionMenu.ID_HISTORY));
        assertTrue(runIds.contains(SessionMenu.ID_RENAME));
        assertTrue(runIds.contains(SessionMenu.ID_STOP));
        assertFalse(runIds.contains(SessionMenu.ID_RELAUNCH));
        assertTrue(runIds.contains(SessionMenu.ID_COPY_ID));
        assertTrue(runIds.contains(SessionMenu.ID_CLOSE));
        assertTrue(runIds.contains(SessionMenu.ID_DELETE));
        assertTrue(find(runningItems, SessionMenu.ID_DELETE).danger);

        JSONObject stopped = new JSONObject()
                .put("id", "s_done_2")
                .put("status", "stopped")
                .put("closed", true)
                .put("task_ref", new JSONObject().put("uid", "T-300"));
        assertEquals("T-300", SessionMenu.taskRefOf(stopped));

        List<ActionSheet.Item> stoppedItems = SessionMenu.buildItems(stopped, false, false, false);
        List<String> stopIds = idsOf(stoppedItems);
        assertFalse(stopIds.contains(SessionMenu.ID_OPEN));
        assertTrue(stopIds.contains(SessionMenu.ID_OPEN_TASK));
        assertFalse(stopIds.contains(SessionMenu.ID_HISTORY));
        assertFalse(stopIds.contains(SessionMenu.ID_STOP));
        assertTrue(stopIds.contains(SessionMenu.ID_RELAUNCH));
        assertFalse(stopIds.contains(SessionMenu.ID_CLOSE));
        assertTrue(stopIds.contains(SessionMenu.ID_DELETE));

        List<ActionSheet.Item> roItems = SessionMenu.buildItems(running, true, true, true);
        assertEquals(
                Arrays.asList(
                        SessionMenu.ID_OPEN,
                        SessionMenu.ID_OPEN_TASK,
                        SessionMenu.ID_HISTORY,
                        SessionMenu.ID_COPY_ID),
                idsOf(roItems));
    }

    @Test
    public void sessionMenuCrossProjectIncludesRenameAndHidesWhenReadOnly() throws Exception {
        JSONObject run = new JSONObject()
                .put("id", "s_other_1")
                .put("title", "Cross Project Session")
                .put("status", "running")
                .put("task_ref", "T-0907");

        // Different project, writable: includes open, open_task, rename, copy_id (no mark_read)
        List<ActionSheet.Item> crossRw =
                SessionMenu.buildCrossProjectItems(run, "prj_other", "prj_cur", false);
        assertEquals(
                Arrays.asList(
                        SessionMenu.ID_OPEN,
                        SessionMenu.ID_OPEN_TASK,
                        SessionMenu.ID_RENAME,
                        SessionMenu.ID_COPY_ID),
                idsOf(crossRw));

        // Same project, writable: also includes mark_read
        List<ActionSheet.Item> sameRw =
                SessionMenu.buildCrossProjectItems(run, "prj_cur", "prj_cur", false);
        assertEquals(
                Arrays.asList(
                        SessionMenu.ID_OPEN,
                        SessionMenu.ID_OPEN_TASK,
                        SessionMenu.ID_MARK_READ,
                        SessionMenu.ID_RENAME,
                        SessionMenu.ID_COPY_ID),
                idsOf(sameRw));

        // Read-only account: omits rename and mark_read
        List<ActionSheet.Item> crossRo =
                SessionMenu.buildCrossProjectItems(run, "prj_other", "prj_cur", true);
        assertEquals(
                Arrays.asList(
                        SessionMenu.ID_OPEN,
                        SessionMenu.ID_OPEN_TASK,
                        SessionMenu.ID_COPY_ID),
                idsOf(crossRo));
    }

    @Test
    public void sessionMenuHistoryRenameAndDeleteRespectManageAndReadOnly() throws Exception {
        JSONObject inactiveManaged = new JSONObject()
                .put("id", "ctx_1")
                .put("title", "Saved Context")
                .put("task_ref", "T-0907")
                .put("can_manage", true)
                .put("active", false);
        List<ActionSheet.Item> managedItems = SessionMenu.buildHistoryItems(inactiveManaged, false);
        assertEquals(
                Arrays.asList(
                        SessionMenu.ID_HISTORY,
                        SessionMenu.ID_OPEN_TASK,
                        SessionMenu.ID_RENAME,
                        SessionMenu.ID_COPY_ID,
                        SessionMenu.ID_DELETE),
                idsOf(managedItems));
        assertTrue(find(managedItems, SessionMenu.ID_DELETE).danger);

        JSONObject activeManaged = new JSONObject()
                .put("id", "ctx_2")
                .put("can_manage", true)
                .put("active", true);
        assertEquals(
                Arrays.asList(
                        SessionMenu.ID_HISTORY,
                        SessionMenu.ID_RENAME,
                        SessionMenu.ID_COPY_ID),
                idsOf(SessionMenu.buildHistoryItems(activeManaged, false)));

        JSONObject unmanaged = new JSONObject()
                .put("id", "ctx_3")
                .put("can_manage", false)
                .put("active", false);
        assertEquals(
                Arrays.asList(SessionMenu.ID_HISTORY, SessionMenu.ID_COPY_ID),
                idsOf(SessionMenu.buildHistoryItems(unmanaged, false)));

        // Read-only omits both rename and delete even when can_manage is true
        assertEquals(
                Arrays.asList(
                        SessionMenu.ID_HISTORY,
                        SessionMenu.ID_OPEN_TASK,
                        SessionMenu.ID_COPY_ID),
                idsOf(SessionMenu.buildHistoryItems(inactiveManaged, true)));
    }

    // ---------------------------------------------------------------- LineMenu

    @Test
    public void lineMenuNormalizationPermissionsAndMerge() {
        assertEquals("exp/v2", LineMenu.normalizeName("exp/v2", ""));
        assertEquals("branch:exp/v2", LineMenu.normalizeTag("exp/v2", ""));
        assertEquals("exp/v2", LineMenu.normalizeName("", "line:exp/v2"));
        assertEquals("line:exp/v2", LineMenu.normalizeTag("", "line:exp/v2"));

        ActionSheet.Item extra = ActionSheet.Item.of("select_line", "Select", 0, 0, null);
        List<ActionSheet.Item> rw = LineMenu.buildItems(
                "exp/v2", "branch:exp/v2", false, true, true, Collections.singletonList(extra));
        assertEquals(
                Arrays.asList(
                        "select_line",
                        LineMenu.ID_OPEN,
                        LineMenu.ID_COPY_NAME,
                        LineMenu.ID_COPY_TAG,
                        LineMenu.ID_RENAME,
                        LineMenu.ID_MERGE),
                idsOf(rw));

        List<ActionSheet.Item> ro = LineMenu.buildItems("exp/v2", "", true, true, false, null);
        assertEquals(Arrays.asList(LineMenu.ID_COPY_NAME, LineMenu.ID_COPY_TAG), idsOf(ro));

        assertTrue(LineMenu.buildItems("", "", false, false, true, null).isEmpty());
    }

    @Test
    public void nodeMenuBuildsDesktopParityPayloadFromSimpleFeedItem() throws Exception {
        JSONObject raw = new JSONObject()
                .put("uid", "T-0321")
                .put("type", "task")
                .put("status", "review")
                .put("title", "Long press context menu")
                .put("topics", new JSONArray().put(new JSONObject().put("uid", "TP-0014").put("title", "Android")));
        com.masteryip.arkstudio.model.SimpleFeedModel.FeedItem item =
                new com.masteryip.arkstudio.model.SimpleFeedModel.FeedItem(
                        "T-0321",
                        com.masteryip.arkstudio.model.SimpleFeedModel.TargetKind.UNIT,
                        "T-0321",
                        "",
                        "",
                        "prj_other",
                        "OtherProject",
                        "Long press context menu",
                        "",
                        "",
                        "",
                        com.masteryip.arkstudio.model.SimpleFeedModel.KIND_ACCEPTANCE,
                        "review",
                        "task",
                        "review",
                        true,
                        Collections.emptyList(),
                        "MasterYip",
                        "2026-12-05T18:00:00Z",
                        2,
                        1,
                        raw,
                        null);
        JSONObject built = NodeMenu.buildUnitJsonFromFeedItem(item);
        assertEquals("T-0321", built.getString("uid"));
        assertEquals("task", built.getString("type"));
        assertEquals("review", built.getString("status"));
        assertTrue(built.getBoolean("new"));

        List<String> ids = idsOf(NodeMenu.buildItems(built, true, false, true, null));
        assertTrue(ids.contains(NodeMenu.ID_DETAILS));
        assertTrue(ids.contains(NodeMenu.ID_OPEN_TOPIC));
        assertTrue(ids.contains(NodeMenu.ID_EDITOR));
        assertTrue(ids.contains(NodeMenu.ID_LOCATE));
        assertTrue(ids.contains(NodeMenu.ID_HISTORY));
        assertTrue(ids.contains(NodeMenu.ID_MARK_READ));
        assertTrue(ids.contains(NodeMenu.ID_STATUS));
        assertTrue(ids.contains(NodeMenu.ID_DISPATCH));
        assertTrue(ids.contains(NodeMenu.ID_MARKERS));
        assertTrue(ids.contains(NodeMenu.ID_ASSIGNEE));
        assertTrue(ids.contains(NodeMenu.ID_ADD_TOPIC));
        assertTrue(ids.contains(NodeMenu.ID_EXPORT_BUNDLE));
        assertTrue(ids.contains(NodeMenu.ID_COPY_UID));
        assertTrue(ids.contains(NodeMenu.ID_TRASH));
    }
}
