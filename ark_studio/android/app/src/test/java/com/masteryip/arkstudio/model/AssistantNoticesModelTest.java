/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.model.messages.MessageQueueParser;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.After;
import org.junit.Before;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/**
 * Unit tests for T-0717 personal Assistant handled-item notices on Android:
 * channel routing, Messages isolation, kept-in-place read lifecycle, Pro Mode inbox merge, and undo lookup.
 */
public class AssistantNoticesModelTest {

    @Before
    public void setUp() {
        AssistantNoticesModel.clearAll();
    }

    @After
    public void tearDown() {
        AssistantNoticesModel.clearAll();
    }

    private static JSONObject makeReply(
            String key, String uid, String action, String reviewKind,
            boolean byAssistant, boolean isNew, String body) throws Exception {
        JSONObject o = new JSONObject();
        o.put("key", key);
        o.put("kind", "owner_notice");
        o.put("id", 42);
        o.put("uid", uid);
        o.put("title", "Title " + uid);
        o.put("type", "decided".equals(action) ? "decision" : "task");
        o.put("author", byAssistant ? "assistant:MasterYip" : "ana");
        o.put("author_name", byAssistant ? "Assistant (MasterYip)" : "Ana");
        o.put("body", body);
        o.put("at", "2026-12-17T10:00:00+00:00");
        o.put("new", isNew);
        o.put("action", action);
        if (byAssistant) {
            o.put("by_assistant", true);
            o.put("review_kind", reviewKind);
        }
        return o;
    }

    private static JSONObject makeBoard(String projectId, JSONObject... replies) throws Exception {
        JSONArray replyArr = new JSONArray();
        for (JSONObject r : replies) replyArr.put(r);
        JSONObject groups = new JSONObject().put("reply", replyArr);
        JSONObject proj = new JSONObject()
                .put("id", projectId)
                .put("name", "Project " + projectId)
                .put("groups", groups);
        return new JSONObject().put("projects", new JSONArray().put(proj));
    }

    @Test
    public void assistantNoticesRouteToOriginalChannelsAndStayOutOfMessages() throws Exception {
        JSONObject decided = makeReply("op:1", "D-1", "decided", "", true, true, "Chose Option A");
        JSONObject approval = makeReply("op:2", "T-2", "accepted", "approval", true, true, "Plan looks solid");
        JSONObject acceptance = makeReply("op:3", "F-3", "accepted", "acceptance", true, true, "Checks passed");
        JSONObject collaborator = makeReply("op:4", "T-4", "accepted", "", false, true, "Ana accepted");

        JSONObject board = makeBoard("p1", decided, approval, acceptance, collaborator);
        List<SimpleFeedModel.FeedItem> items = SimpleFeedModel.parseBoard(board);
        long now = 1_797_500_000_000L;

        List<SimpleFeedModel.FeedItem> rec = SimpleFeedModel.filterItems(
                items, null, SimpleFeedModel.FILTER_ALL, "", now, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(3, rec.size());

        List<SimpleFeedModel.FeedItem> decList = SimpleFeedModel.filterItems(
                items, null, SimpleFeedModel.FILTER_DECISION, "", now, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(1, decList.size());
        assertEquals("D-1", decList.get(0).unitUid);

        List<SimpleFeedModel.FeedItem> appList = SimpleFeedModel.filterItems(
                items, null, SimpleFeedModel.FILTER_APPROVAL, "", now, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(1, appList.size());
        assertEquals("T-2", appList.get(0).unitUid);

        List<SimpleFeedModel.FeedItem> accList = SimpleFeedModel.filterItems(
                items, null, SimpleFeedModel.FILTER_ACCEPTANCE, "", now, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(1, accList.size());
        assertEquals("F-3", accList.get(0).unitUid);

        // Messages tab & badge only contain the non-assistant collaborator notice
        SimpleFeedModel.MessageQueues mq = MessageQueueParser.parseMessageQueues(board);
        assertEquals(1, mq.replies.size());
        assertEquals("T-4", mq.replies.get(0).unitUid);
        UnreadBadges.SessionBadge msgBadge = MessageQueueParser.computeMessagesBadgeFast(
                board, "p1", true, UnreadBadges.SessionBadge.EMPTY, null);
        assertEquals(1, msgBadge.count);
    }

    @Test
    public void readAssistantNoticeStaysInPlaceUntilClearAndDecrementsUnreadBadge() throws Exception {
        long now = 1_797_500_000_000L;
        JSONObject unreadBoard = makeBoard("p1",
                makeReply("op:10", "D-10", "decided", "", true, true, "Picked B"));
        List<SimpleFeedModel.FeedItem> unreadItems = SimpleFeedModel.parseBoard(unreadBoard);

        UnreadBadges.NeedsBadge b1 = SimpleFeedModel.computeHomeBadge(
                unreadItems, null, null, false, SimpleFeedModel.FEED_SCOPE_PENDING, "");
        assertEquals(1, b1.total);
        assertEquals(1, b1.unseen);
        assertEquals(UnreadBadges.NeedsBadge.State.NEW, b1.state);

        // Mark read on current page -> kept in place, unseen drops to 0
        AssistantNoticesModel.noteRead("p1", "op:10", true);
        JSONObject readBoard = makeBoard("p1",
                makeReply("op:10", "D-10", "decided", "", true, false, "Picked B"));
        List<SimpleFeedModel.FeedItem> readItems = SimpleFeedModel.parseBoard(readBoard);

        List<SimpleFeedModel.FeedItem> keptPending = SimpleFeedModel.filterItems(
                readItems, null, SimpleFeedModel.FILTER_ALL, "", now, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(1, keptPending.size());
        assertFalse(keptPending.get(0).unread);

        List<SimpleFeedModel.FeedItem> keptUnreadScope = SimpleFeedModel.filterItems(
                readItems, null, SimpleFeedModel.FILTER_ALL, "", now, SimpleFeedModel.FEED_SCOPE_UNREAD);
        assertEquals(1, keptUnreadScope.size());

        UnreadBadges.NeedsBadge b2 = SimpleFeedModel.computeHomeBadge(
                readItems, null, null, false, SimpleFeedModel.FEED_SCOPE_PENDING, "");
        assertEquals(1, b2.total);
        assertEquals(0, b2.unseen);
        assertEquals(UnreadBadges.NeedsBadge.State.SEEN, b2.state);

        // Clearing another project keeps p1 intact
        AssistantNoticesModel.clearProject("other");
        assertEquals(1, SimpleFeedModel.filterItems(
                readItems, null, SimpleFeedModel.FILTER_ALL, "", now, SimpleFeedModel.FEED_SCOPE_PENDING).size());

        // Switching page / channel / refreshing clears kept -> read notice disappears
        AssistantNoticesModel.clearAll();
        assertTrue(SimpleFeedModel.filterItems(
                readItems, null, SimpleFeedModel.FILTER_ALL, "", now, SimpleFeedModel.FEED_SCOPE_PENDING).isEmpty());
        assertTrue(SimpleFeedModel.filterItems(
                readItems, null, SimpleFeedModel.FILTER_ALL, "", now, SimpleFeedModel.FEED_SCOPE_UNREAD).isEmpty());
        assertTrue(SimpleFeedModel.filterItems(
                readItems, null, SimpleFeedModel.FILTER_ALL, "", now, SimpleFeedModel.FEED_SCOPE_ALL).isEmpty());
        UnreadBadges.NeedsBadge b3 = SimpleFeedModel.computeHomeBadge(
                readItems, null, null, false, SimpleFeedModel.FEED_SCOPE_PENDING, "");
        assertEquals(0, b3.total);
        assertEquals(UnreadBadges.NeedsBadge.State.NONE, b3.state);
    }

    @Test
    public void proModeNeedsInboxKeepsReadAssistantNoticeUntilPageLeave() throws Exception {
        JSONObject botRead = makeReply("op:21", "D-21", "decided", "", true, false, "Option 1");
        JSONObject anaRead = makeReply("op:22", "T-22", "accepted", "", false, false, "Looks good");
        JSONArray replies = new JSONArray().put(botRead).put(anaRead);

        AssistantNoticesModel.noteRead("p1", "op:21", true);
        JSONArray tagged = AssistantNoticesModel.withKeptReplies("p1", replies);
        JSONArray merged = NeedsInbox.merge(new JSONArray(), new JSONObject(), null, tagged, null, false);
        assertEquals(1, merged.length());
        assertEquals("op:21", merged.getJSONObject(0).getString("key"));
        assertFalse(merged.getJSONObject(0).optBoolean("new", false));

        // After leaving page, read notice is no longer included
        AssistantNoticesModel.clearAll();
        JSONArray afterLeave = NeedsInbox.merge(
                new JSONArray(), new JSONObject(), null, AssistantNoticesModel.withKeptReplies("p1", replies), null, false);
        assertEquals(0, afterLeave.length());
    }

    @Test
    public void findUndoRecordMatchesDirectAndReviewGroupMemberExecutedOnly() {
        AutoApprovalModel.Record shadow = new AutoApprovalModel.Record(
                "aa1", "unit", "T-10", "Title", "auto_act", "accept", "", 90, "low", "ok",
                "shadow", "", "", "", "", Collections.emptyList(), Collections.emptyList());
        AutoApprovalModel.Record undone = new AutoApprovalModel.Record(
                "aa2", "unit", "T-10", "Title", "auto_act", "accept", "", 90, "low", "ok",
                "undone", "", "mistake", "", "", Collections.emptyList(), Collections.emptyList());
        AutoApprovalModel.Record execDirect = new AutoApprovalModel.Record(
                "aa3", "unit", "D-10", "Decision", "auto_act", "decide", "Option A", 92, "low", "ok",
                "executed", "", "", "", "", Collections.emptyList(), Collections.emptyList());
        AutoApprovalModel.Record execGroup = new AutoApprovalModel.Record(
                "aa4", "review_group", "RG-5", "Delivery", "auto_act", "accept", "", 88, "low", "ok",
                "executed", "", "", "", "", Collections.emptyList(), Arrays.asList("F-11", "F-12"));

        List<AutoApprovalModel.Record> all = Arrays.asList(shadow, undone, execDirect, execGroup);
        assertNull(AssistantNoticesModel.findUndoRecord(all, "T-10"));
        AutoApprovalModel.Record foundDirect = AssistantNoticesModel.findUndoRecord(all, "D-10");
        assertNotNull(foundDirect);
        assertEquals("aa3", foundDirect.id);
        AutoApprovalModel.Record foundMember = AssistantNoticesModel.findUndoRecord(all, "F-12");
        assertNotNull(foundMember);
        assertEquals("aa4", foundMember.id);
    }

    @Test
    public void fallbackSummaryAndActionVerbLocalized() {
        assertTrue(AssistantNoticesModel.fallbackSummary("decided", "", true).contains("拍板决定"));
        assertTrue(AssistantNoticesModel.fallbackSummary("accepted", "approval", true).contains("审批通过"));
        assertTrue(AssistantNoticesModel.fallbackSummary("accepted", "acceptance", false).contains("accepted"));
    }
}
