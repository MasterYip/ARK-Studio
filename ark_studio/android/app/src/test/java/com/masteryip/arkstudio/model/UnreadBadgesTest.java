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
}
