/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class UnreadBadgesTest {

    @Test
    public void capFormatsBoundariesAnd99Plus() {
        assertEquals("", UnreadBadges.cap(-3));
        assertEquals("", UnreadBadges.cap(0));
        assertEquals("1", UnreadBadges.cap(1));
        assertEquals("99", UnreadBadges.cap(99));
        assertEquals("99+", UnreadBadges.cap(100));
        assertEquals("99+", UnreadBadges.cap(999));
    }

    @Test
    public void needsBadgeTransitionsBetweenNoneSeenAndNew() {
        UnreadBadges.NeedsBadge empty = new UnreadBadges.NeedsBadge(0, 0);
        assertEquals(UnreadBadges.NeedsBadge.State.NONE, empty.state);
        assertEquals("", empty.label);

        UnreadBadges.NeedsBadge seen = new UnreadBadges.NeedsBadge(7, 0);
        assertEquals(UnreadBadges.NeedsBadge.State.SEEN, seen.state);
        assertEquals("7", seen.label);

        UnreadBadges.NeedsBadge fresh = new UnreadBadges.NeedsBadge(120, 105);
        assertEquals(UnreadBadges.NeedsBadge.State.NEW, fresh.state);
        assertEquals("99+", fresh.label);
        assertEquals(120, fresh.total);
        assertEquals(105, fresh.unseen);

        // Unseen is clamped to total and non-negative
        UnreadBadges.NeedsBadge clamped = new UnreadBadges.NeedsBadge(3, 8);
        assertEquals(3, clamped.unseen);
        assertEquals("3", clamped.label);

        UnreadBadges.NeedsBadge dec = new UnreadBadges.NeedsBadge(3, 1).decrementUnseen();
        assertEquals(UnreadBadges.NeedsBadge.State.SEEN, dec.state);
        assertEquals("3", dec.label);
    }

    @Test
    public void sessionBadgeParsesOutcomesAndClearsOnViewRules() throws Exception {
        JSONObject notices = new JSONObject()
                .put("items", new JSONArray()
                        .put(new JSONObject().put("id", "s_1").put("outcome", "done"))
                        .put(new JSONObject().put("id", "s_2").put("outcome", "waiting"))
                        .put(new JSONObject().put("id", "s_3").put("outcome", "error")))
                .put("done", 1)
                .put("waiting", 1)
                .put("errors", 1);

        UnreadBadges.SessionBadge badge = UnreadBadges.SessionBadge.fromNotices(notices);
        assertEquals(3, badge.count);
        assertEquals(1, badge.done);
        assertEquals(1, badge.waiting);
        assertEquals(1, badge.errors);
        assertEquals(UnreadBadges.SessionBadge.State.ERROR, badge.state);
        assertEquals("3", badge.label);
        assertEquals("done", badge.outcomeOf("s_1"));
        assertEquals("waiting", badge.outcomeOf("s_2"));
        assertEquals("error", badge.outcomeOf("s_3"));
        assertEquals("", badge.outcomeOf("s_missing"));

        // clearsOnView: done and error clear automatically; waiting stays until replied/handled
        assertTrue(UnreadBadges.SessionBadge.clearsOnView("done"));
        assertTrue(UnreadBadges.SessionBadge.clearsOnView("error"));
        assertFalse(UnreadBadges.SessionBadge.clearsOnView("waiting"));

        // Optimistic removal of the error session downgrades ERROR -> NEW
        UnreadBadges.SessionBadge afterErr = badge.withoutSession("s_3");
        assertEquals(2, afterErr.count);
        assertEquals(0, afterErr.errors);
        assertEquals(UnreadBadges.SessionBadge.State.NEW, afterErr.state);
        assertEquals("", afterErr.outcomeOf("s_3"));

        UnreadBadges.SessionBadge afterAll = afterErr.withoutSession("s_1").withoutSession("s_2");
        assertEquals(0, afterAll.count);
        assertEquals(UnreadBadges.SessionBadge.State.NONE, afterAll.state);
        assertEquals("", afterAll.label);
    }

    @Test
    public void sessionBadgeHandlesNullAndCountsOnlyFallback() throws Exception {
        UnreadBadges.SessionBadge empty = UnreadBadges.SessionBadge.fromNotices(null);
        assertEquals(UnreadBadges.SessionBadge.State.NONE, empty.state);
        assertEquals(0, empty.count);

        JSONObject countsOnly = new JSONObject().put("done", 2).put("errors", 0).put("waiting", 1);
        UnreadBadges.SessionBadge badge = UnreadBadges.SessionBadge.fromNotices(countsOnly);
        assertEquals(3, badge.count);
        assertEquals(UnreadBadges.SessionBadge.State.NEW, badge.state);
    }

    @Test
    public void sessionBadgeRespectsDoneUnreadPref() throws Exception {
        JSONObject offResp = new JSONObject()
                .put("prefs", new JSONObject().put("done_unread", false).put("show_done_unread", false))
                .put("items", new JSONArray()
                        .put(new JSONObject().put("id", "s_done").put("outcome", "done"))
                        .put(new JSONObject().put("id", "s_wait").put("outcome", "waiting"))
                        .put(new JSONObject().put("id", "s_err").put("outcome", "error")))
                .put("done", 1).put("waiting", 1).put("errors", 1);
        UnreadBadges.SessionBadge off = UnreadBadges.SessionBadge.fromNotices(offResp);
        assertEquals(2, off.count);
        assertEquals(0, off.done);
        assertEquals(1, off.waiting);
        assertEquals(1, off.errors);
        assertEquals("", off.outcomeOf("s_done"));

        JSONObject countsOnlyOff = new JSONObject()
                .put("prefs", new JSONObject().put("done_unread", false))
                .put("done", 5).put("waiting", 1).put("errors", 0);
        UnreadBadges.SessionBadge offCounts = UnreadBadges.SessionBadge.fromNotices(countsOnlyOff);
        assertEquals(1, offCounts.count);
        assertEquals(0, offCounts.done);

        JSONObject onResp = new JSONObject(offResp.toString())
                .put("prefs", new JSONObject().put("done_unread", true).put("show_done_unread", true));
        UnreadBadges.SessionBadge on = UnreadBadges.SessionBadge.fromNotices(onResp);
        assertEquals(3, on.count);
        assertEquals(1, on.done);
        assertEquals("done", on.outcomeOf("s_done"));
    }

    @Test
    public void inboxBadgeDistinguishesNewSeenAndNone() throws Exception {
        UnreadBadges.InboxBadge none = UnreadBadges.InboxBadge.fromCount(new JSONObject().put("open", 0).put("unseen", 0));
        assertEquals(UnreadBadges.InboxBadge.State.NONE, none.state);
        assertEquals("", none.label);

        UnreadBadges.InboxBadge seen = UnreadBadges.InboxBadge.fromCount(new JSONObject().put("open", 4).put("unseen", 0));
        assertEquals(UnreadBadges.InboxBadge.State.SEEN, seen.state);
        assertEquals("4", seen.label);

        UnreadBadges.InboxBadge fresh = UnreadBadges.InboxBadge.fromCount(new JSONObject().put("open", 10).put("unseen", 102));
        assertEquals(UnreadBadges.InboxBadge.State.NEW, fresh.state);
        assertEquals("99+", fresh.label);
    }

    @Test
    public void boardBadgeCountsCrossProjectAndPerProjectUnread() throws Exception {
        JSONObject p1 = new JSONObject()
                .put("id", "proj_a")
                .put("groups", new JSONObject()
                        .put("decision", new JSONArray()
                                .put(new JSONObject().put("uid", "D-1").put("new", true))
                                .put(new JSONObject().put("uid", "D-2").put("new", false)))
                        .put("session", new JSONArray()
                                .put(new JSONObject().put("id", "s_1").put("new", true))));
        JSONObject p2 = new JSONObject()
                .put("id", "proj_b")
                .put("groups", new JSONObject()
                        .put("review", new JSONArray()
                                .put(new JSONObject().put("uid", "T-9").put("new", true))));
        JSONObject resp = new JSONObject().put("projects", new JSONArray().put(p1).put(p2));

        UnreadBadges.BoardBadge board = UnreadBadges.BoardBadge.fromBoard(resp);
        assertEquals(3, board.totalNew);
        assertEquals("3", board.label);
        assertEquals(2, board.ofProject("proj_a").unseen);
        assertEquals(3, board.ofProject("proj_a").total);
        assertEquals(1, board.ofProject("proj_b").unseen);
        assertEquals(1, board.ofProject("proj_b").total);
        assertEquals(0, board.ofProject("missing").total);
    }

    @Test
    public void otherProjectsNewSkipsCurrentAndArchived() throws Exception {
        JSONObject resp = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "cur").put("review_new", 5).put("review_total", 9))
                .put(new JSONObject().put("id", "other1").put("review_new", 3))
                .put(new JSONObject().put("id", "other2").put("review_new", 4))
                .put(new JSONObject().put("id", "arch").put("archived", true).put("review_new", 7)));

        assertEquals(7, UnreadBadges.otherProjectsNew(resp, "cur"));
        UnreadBadges.NeedsBadge curFallback = UnreadBadges.projectNeedsFromList(resp, "cur");
        assertNotNull(curFallback);
        assertEquals(9, curFallback.total);
        assertEquals(5, curFallback.unseen);
    }

    @Test
    public void needsBadgeExcludesSessionUnreadWhileOtherProjectsAndLauncherAvoidDoubleCount() throws Exception {
        JSONObject projectsResp = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "cur")
                        .put("review_total", 7)
                        .put("review_new", 5)
                        .put("session_unread", 2))
                .put(new JSONObject()
                        .put("id", "other1")
                        .put("review_total", 4)
                        .put("review_new", 3)
                        .put("session_unread", 2)));

        // NeedsBadge for current project subtracts session_unread (7-2=5 total, 5-2=3 unseen).
        UnreadBadges.NeedsBadge curNeeds = UnreadBadges.projectNeedsFromList(projectsResp, "cur");
        assertNotNull(curNeeds);
        assertEquals(5, curNeeds.total);
        assertEquals(3, curNeeds.unseen);

        // otherProjectsNew keeps full review_new so project picker surfaces waiting/errored sessions in other projects.
        assertEquals(3, UnreadBadges.otherProjectsNew(projectsResp, "cur"));

        // POST /api/needs/seen response also subtracts session_unread and clamps at >= 0.
        JSONObject seenResp = new JSONObject()
                .put("review_total", 4)
                .put("review_new", 2)
                .put("session_unread", 2);
        UnreadBadges.NeedsBadge afterSeen = UnreadBadges.NeedsBadge.fromReviewCounts(seenResp, 7, 5);
        assertEquals(2, afterSeen.total);
        assertEquals(0, afterSeen.unseen);
        assertEquals(UnreadBadges.NeedsBadge.State.SEEN, afterSeen.state);

        JSONObject clampedResp = new JSONObject()
                .put("review_total", 1)
                .put("review_new", 1)
                .put("session_unread", 3);
        UnreadBadges.NeedsBadge clamped = UnreadBadges.NeedsBadge.fromReviewCounts(clampedResp, 0, 0);
        assertEquals(0, clamped.total);
        assertEquals(0, clamped.unseen);
        assertEquals(UnreadBadges.NeedsBadge.State.NONE, clamped.state);

        // Fallback launcherBadgeCount (when BoardBadge is absent) does not double-count session_unread.
        UnreadBadges.SessionBadge sessions = UnreadBadges.SessionBadge.fromNotices(
                new JSONObject().put("waiting", 1).put("errors", 1).put("done", 0));
        UnreadBadges.InboxBadge inbox = UnreadBadges.InboxBadge.fromCount(
                new JSONObject().put("open", 1).put("unseen", 1));
        int other = UnreadBadges.otherProjectsNew(projectsResp, "cur");
        // curNeeds.unseen (3) + sessions.count (2) + inbox.unseen (1) + otherProjectsNew (3) = 9 (NOT 11)
        assertEquals(9, UnreadBadges.launcherBadgeCount(null, curNeeds, sessions, inbox, other));
    }

    @Test
    public void boardBadgeRespectsDoneUnreadAndDeduplicatesReviewGroupBatchReplies() throws Exception {
        JSONObject groups = new JSONObject()
                .put("session", new JSONArray()
                        .put(new JSONObject().put("id", "s_done").put("state", "done").put("new", true))
                        .put(new JSONObject().put("id", "s_wait").put("state", "waiting").put("new", true)))
                .put("reply", new JSONArray()
                        .put(new JSONObject()
                                .put("id", 101)
                                .put("uid", "T-1")
                                .put("review_group", "RG-23")
                                .put("author_name", "MasterYip")
                                .put("body", "Batch review comment")
                                .put("at", "2026-12-05T10:00:00Z")
                                .put("new", true))
                        .put(new JSONObject()
                                .put("id", 102)
                                .put("uid", "T-2")
                                .put("review_group", "RG-23")
                                .put("author_name", "MasterYip")
                                .put("body", "Batch review comment")
                                .put("at", "2026-12-05T10:00:01Z")
                                .put("new", true)));
        JSONObject p1 = new JSONObject().put("id", "proj_a").put("groups", groups);

        JSONObject respOff = new JSONObject()
                .put("session_prefs", new JSONObject().put("done_unread", false).put("show_done_unread", false))
                .put("projects", new JSONArray().put(p1));
        UnreadBadges.BoardBadge off = UnreadBadges.BoardBadge.fromBoard(respOff);
        // Only s_wait + 1 deduplicated RG-23 reply = 2
        assertEquals(2, off.totalNew);
        assertEquals(2, off.ofProject("proj_a").unseen);
        assertEquals(2, off.ofProject("proj_a").total);

        JSONObject respOn = new JSONObject()
                .put("session_prefs", new JSONObject().put("done_unread", true).put("show_done_unread", true))
                .put("projects", new JSONArray().put(p1));
        UnreadBadges.BoardBadge on = UnreadBadges.BoardBadge.fromBoard(respOn);
        // s_done + s_wait + 1 deduplicated RG-23 reply = 3
        assertEquals(3, on.totalNew);
        assertEquals(3, on.ofProject("proj_a").unseen);
        assertEquals(3, on.ofProject("proj_a").total);
    }

    @Test
    public void assistantBadgeTracksUnreadAndErrorWithErrorPriority() throws Exception {
        JSONObject reply1 = new JSONObject()
                .put("id", 101)
                .put("role", "assistant")
                .put("content", "First answer");
        JSONObject userFollowUp = new JSONObject()
                .put("id", 102)
                .put("role", "user")
                .put("content", "Follow up");
        JSONObject chat1 = new JSONObject()
                .put("messages", new JSONArray().put(reply1).put(userFollowUp));

        // First baseline sync must not trigger a false unread dot for historical messages.
        UnreadBadges.AssistantBadge noBase = UnreadBadges.AssistantBadge.evaluate(
                chat1, "", false, false, "");
        assertEquals(UnreadBadges.AssistantBadge.State.NONE, noBase.state);
        assertEquals("id:101", noBase.latestKey);

        // Seen baseline matches server latest -> NONE.
        UnreadBadges.AssistantBadge seen = UnreadBadges.AssistantBadge.evaluate(
                chat1, "id:101", true, false, "");
        assertEquals(UnreadBadges.AssistantBadge.State.NONE, seen.state);

        // Newer server reply after baseline -> UNREAD (warm orange dot).
        JSONObject reply2 = new JSONObject()
                .put("id", 103)
                .put("role", "assistant")
                .put("content", "New reply");
        JSONObject chat2 = new JSONObject()
                .put("messages", new JSONArray().put(reply1).put(reply2));
        UnreadBadges.AssistantBadge unread = UnreadBadges.AssistantBadge.evaluate(
                chat2, "id:101", true, false, "");
        assertEquals(UnreadBadges.AssistantBadge.State.UNREAD, unread.state);
        assertEquals("id:103", unread.latestKey);
        assertTrue(unread.isUnread());
        assertFalse(unread.isError());

        // Newer server reply with meta.error -> ERROR (red dot).
        JSONObject replyErr = new JSONObject()
                .put("id", 104)
                .put("role", "assistant")
                .put("content", "partial")
                .put("meta", new JSONObject().put("error", "429 rate limited"));
        JSONObject chatErr = new JSONObject()
                .put("messages", new JSONArray().put(replyErr));
        UnreadBadges.AssistantBadge serverErr = UnreadBadges.AssistantBadge.evaluate(
                chatErr, "id:103", true, false, "");
        assertEquals(UnreadBadges.AssistantBadge.State.ERROR, serverErr.state);
        assertEquals("429 rate limited", serverErr.errorSummary);
        assertTrue(serverErr.isError());

        // Local background API error takes priority over localUnread and server UNREAD.
        UnreadBadges.AssistantBadge localErr = UnreadBadges.AssistantBadge.evaluate(
                chat2, "id:101", true, true, "HTTP 502 · Upstream failed");
        assertEquals(UnreadBadges.AssistantBadge.State.ERROR, localErr.state);
        assertEquals("HTTP 502 · Upstream failed", localErr.errorSummary);

        // Local unread without error -> UNREAD even if server poll hasn't caught up yet.
        UnreadBadges.AssistantBadge localUnread = UnreadBadges.AssistantBadge.evaluate(
                chat1, "id:101", true, true, "");
        assertEquals(UnreadBadges.AssistantBadge.State.UNREAD, localUnread.state);
    }

    @Test
    public void assistantBadgeKeyComparisonIsMonotonicAndNeverRegresses() throws Exception {
        // Numeric id comparison handles multi-digit transitions (e.g. 99 -> 100) monotonically.
        assertTrue(UnreadBadges.AssistantBadge.isNewerKey("id:100", "id:99"));
        assertFalse(UnreadBadges.AssistantBadge.isNewerKey("id:99", "id:100"));
        assertFalse(UnreadBadges.AssistantBadge.isNewerKey("id:100", "id:100"));
        assertEquals("id:150", UnreadBadges.AssistantBadge.pickNewerKey("id:150", "id:148"));
        assertEquals("id:150", UnreadBadges.AssistantBadge.pickNewerKey("id:148", "id:150"));
        assertEquals("id:150", UnreadBadges.AssistantBadge.pickNewerKey("id:150", ""));
        // Non-id fallback key cannot displace a canonical numeric id key.
        assertFalse(UnreadBadges.AssistantBadge.isNewerKey("at:2026-12-07T22:00:00Z", "id:150"));
        assertEquals("id:150", UnreadBadges.AssistantBadge.pickNewerKey("id:150", "at:2026-12-07T22:00:00Z"));
        // ISO-8601 timestamp keys compare monotonically when both are at:.
        assertTrue(UnreadBadges.AssistantBadge.isNewerKey("at:2026-12-07T22:05:00Z", "at:2026-12-07T22:00:00Z"));
        assertFalse(UnreadBadges.AssistantBadge.isNewerKey("at:2026-12-07T21:55:00Z", "at:2026-12-07T22:00:00Z"));

        // Older cached server response (id:148) must NEVER resurrect unread dot when seen is id:150.
        JSONObject staleChat = new JSONObject().put("messages", new JSONArray()
                .put(new JSONObject().put("id", 148).put("role", "assistant").put("content", "older")));
        UnreadBadges.AssistantBadge afterStalePoll = UnreadBadges.AssistantBadge.evaluate(
                staleChat, "id:150", true, false, "");
        assertEquals(UnreadBadges.AssistantBadge.State.NONE, afterStalePoll.state);
        assertEquals("id:150", afterStalePoll.latestKey);
    }
}
