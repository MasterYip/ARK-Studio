/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.Map;
import java.util.Set;

/**
 * Unit tests for {@link SessionFamilyModel} (T-1119 / T-1120):
 * verifies subagent, side-chat, and fork folding, cycle/orphan safety, transitive sorting,
 * and aggregated child alert roll-ups aligned with Web {@code foldChildSessions()} and Go
 * {@code runtime_pulse.go}.
 */
public class SessionFamilyModelTest {

    private static JSONObject session(
            String id,
            String status,
            String lastActivityAt,
            String parentId,
            String sideChatOf,
            String forkedFrom,
            String relation,
            int pendingApprovals) throws Exception {
        JSONObject o = new JSONObject();
        o.put("id", id);
        o.put("title", "Title " + id);
        o.put("status", status);
        o.put("last_activity_at", lastActivityAt);
        if (parentId != null) o.put("parent_id", parentId);
        if (sideChatOf != null) o.put("side_chat_of", sideChatOf);
        if (forkedFrom != null) o.put("forked_from", forkedFrom);
        if (relation != null) o.put("relation", relation);
        if (pendingApprovals > 0) {
            o.put("approvals", new JSONObject().put("pending", pendingApprovals));
        }
        return o;
    }

    @Test
    public void foldsSubagentsSideChatsAndGoForksBeneathTopRoot() throws Exception {
        JSONObject root = session("s_root", "running", "2026-12-28T05:00:00Z", "", "", "", "", 0);
        JSONObject sub1 = session("s_sub1", "running", "2026-12-28T05:10:00Z", "s_root", "", "", "", 0);
        JSONObject grand = session("s_grand", "done", "2026-12-28T05:12:00Z", "s_sub1", "", "", "", 0);
        JSONObject fork = session("s_fork", "done", "2026-12-28T05:08:00Z", "s_root", "s_root", "s_root", "fork", 0);
        JSONObject side = session("s_side", "done", "2026-12-28T05:09:00Z", "s_root", "s_root", "s_root", "side_chat", 0);

        SessionFamilyModel.FoldResult res = SessionFamilyModel.fold(Arrays.asList(grand, fork, side, sub1, root));
        assertEquals(1, res.families.size());
        assertEquals(5, res.totalSessionCount);
        assertEquals(2, res.totalRunningCount);
        assertEquals(4, res.totalChildCount);

        SessionFamilyModel.Family fam = res.families.get(0);
        assertEquals("s_root", fam.rootId);
        assertFalse(fam.isOrphanChildRoot);
        assertEquals(SessionFamilyModel.REL_NONE, fam.rootRelation);
        assertEquals(4, fam.children.size());
        assertEquals(1, fam.runningChildCount);
        assertEquals(2, fam.totalRunningCount);
        assertEquals("2026-12-28T05:12:00Z", fam.effectiveLastActivityAt);

        assertEquals("s_sub1", fam.children.get(0).optString("id"));
        assertEquals(SessionFamilyModel.REL_SUBAGENT, SessionFamilyModel.childRelation(fam.children.get(0)));
        assertEquals(1, fam.childDepths[0]);

        assertEquals("s_grand", fam.children.get(1).optString("id"));
        assertEquals(SessionFamilyModel.REL_SUBAGENT, SessionFamilyModel.childRelation(fam.children.get(1)));
        assertEquals(2, fam.childDepths[1]);

        assertEquals("s_side", fam.children.get(2).optString("id"));
        assertEquals(SessionFamilyModel.REL_SIDE_CHAT, SessionFamilyModel.childRelation(fam.children.get(2)));

        assertEquals("s_fork", fam.children.get(3).optString("id"));
        assertEquals(SessionFamilyModel.REL_FORK, SessionFamilyModel.childRelation(fam.children.get(3)));
    }

    @Test
    public void relationOfHandlesLegacyFieldsWithoutExplicitRelation() throws Exception {
        assertEquals(SessionFamilyModel.REL_NONE, SessionFamilyModel.relationOf(null));
        assertEquals(SessionFamilyModel.REL_NONE,
                SessionFamilyModel.relationOf(session("s_main", "running", "", "", "", "", "", 0)));
        assertEquals(SessionFamilyModel.REL_SUBAGENT,
                SessionFamilyModel.relationOf(session("s_sub", "running", "", "s_main", "", "", "", 0)));
        assertEquals(SessionFamilyModel.REL_SIDE_CHAT,
                SessionFamilyModel.relationOf(session("s_sc", "done", "", "", "s_main", "", "", 0)));
        assertEquals(SessionFamilyModel.REL_FORK,
                SessionFamilyModel.relationOf(session("s_fk", "done", "", "", "", "s_main", "", 0)));
        assertEquals(SessionFamilyModel.REL_FORK,
                SessionFamilyModel.relationOf(session("s_fk2", "done", "", "s_main", "s_main", "s_main", "fork", 0)));
    }

    @Test
    public void orphanChildrenStayAtTopLevelWithRoleTag() throws Exception {
        JSONObject orphanSub = session("s_orphan_sub", "running", "2026-12-28T05:00:00Z", "s_missing", "", "", "", 0);
        JSONObject orphanFork = session("s_orphan_fk", "done", "2026-12-28T05:05:00Z", "", "", "s_missing2", "fork", 0);

        SessionFamilyModel.FoldResult res = SessionFamilyModel.fold(Arrays.asList(orphanFork, orphanSub));
        assertEquals(2, res.families.size());
        assertEquals(0, res.totalChildCount);

        SessionFamilyModel.Family f0 = res.families.get(0);
        assertEquals("s_orphan_sub", f0.rootId);
        assertTrue(f0.isOrphanChildRoot);
        assertEquals(SessionFamilyModel.REL_SUBAGENT, f0.rootRelation);

        SessionFamilyModel.Family f1 = res.families.get(1);
        assertEquals("s_orphan_fk", f1.rootId);
        assertTrue(f1.isOrphanChildRoot);
        assertEquals(SessionFamilyModel.REL_FORK, f1.rootRelation);
    }

    @Test
    public void breaksCyclesDeterministicallyWithoutInfiniteLoopOrDataLoss() throws Exception {
        JSONObject a = session("s_a", "done", "2026-12-28T05:00:00Z", "s_b", "", "", "", 0);
        JSONObject b = session("s_b", "running", "2026-12-28T05:01:00Z", "s_a", "", "", "", 0);
        JSONObject c = session("s_c", "done", "2026-12-28T05:02:00Z", "s_a", "", "", "", 0);
        JSONObject d = session("s_d", "done", "2026-12-28T04:00:00Z", "s_d", "", "", "", 0);

        SessionFamilyModel.FoldResult res = SessionFamilyModel.fold(Arrays.asList(c, b, a, d));
        assertEquals(2, res.families.size());
        assertEquals(4, res.totalSessionCount);
        assertEquals(2, res.totalChildCount);

        SessionFamilyModel.Family cyc = res.families.get(0);
        assertEquals("s_a", cyc.rootId);
        assertFalse(cyc.isOrphanChildRoot);
        assertEquals(2, cyc.children.size());
        assertEquals(1, cyc.runningChildCount);

        SessionFamilyModel.Family self = res.families.get(1);
        assertEquals("s_d", self.rootId);
        assertEquals(0, self.children.size());
    }

    @Test
    public void sortsFamiliesTransitivelyByChildStatusApprovalsAndLatestActivity() throws Exception {
        JSONObject r1 = session("s_r1", "done", "2026-12-28T01:00:00Z", "", "", "", "", 0);
        JSONObject c1 = session("s_c1", "running", "2026-12-28T02:00:00Z", "s_r1", "", "", "", 0);

        JSONObject r2 = session("s_r2", "done", "2026-12-28T01:30:00Z", "", "", "", "", 0);
        JSONObject c2 = session("s_c2", "done", "2026-12-28T01:35:00Z", "s_r2", "", "", "", 2);

        JSONObject r3 = session("s_r3", "done", "2026-12-28T04:00:00Z", "", "", "", "", 0);

        SessionFamilyModel.FoldResult res = SessionFamilyModel.fold(Arrays.asList(r3, r2, c2, r1, c1));
        assertEquals(3, res.families.size());
        assertEquals("s_r1", res.families.get(0).rootId);
        assertEquals("s_r2", res.families.get(1).rootId);
        assertEquals(2, res.families.get(1).pendingChildApprovals);
        assertTrue(res.families.get(1).hasWaitingChild);
        assertEquals("s_r3", res.families.get(2).rootId);
    }

    @Test
    public void summarizesAggregatedChildAlertsAcrossPendingErrorWaitingUnread() throws Exception {
        JSONObject root = session("s_r", "done", "2026-12-28T05:00:00Z", "", "", "", "", 0);
        JSONObject cApproval = session("s_c_app", "waiting", "2026-12-28T05:04:00Z", "s_r", "", "", "", 2);
        JSONObject cErr = session("s_c_err", "errored", "2026-12-28T05:03:00Z", "s_r", "", "", "", 0);
        JSONObject cWait = session("s_c_wait", "done", "2026-12-28T05:02:00Z", "s_r", "", "", "", 0);
        JSONObject cUnread = session("s_c_unread", "done", "2026-12-28T05:01:00Z", "s_r", "", "", "", 0);

        SessionFamilyModel.FoldResult res = SessionFamilyModel.fold(Arrays.asList(root, cApproval, cErr, cWait, cUnread));
        SessionFamilyModel.Family fam = res.families.get(0);

        Map<String, String> unseen = new HashMap<>();
        unseen.put("s_c_wait", "waiting");
        Set<String> doneUnread = new HashSet<>(Collections.singletonList("s_c_unread"));

        int[] summary = SessionFamilyModel.summarizeChildBadges(
                fam, sid -> unseen.getOrDefault(sid, ""), null, doneUnread);

        assertTrue(SessionFamilyModel.hasAnyAlert(summary));
        assertEquals(2, summary[SessionFamilyModel.ALERT_PENDING]);
        assertEquals(1, summary[SessionFamilyModel.ALERT_ERRORED]);
        assertEquals(2, summary[SessionFamilyModel.ALERT_WAITING]);
        assertEquals(1, summary[SessionFamilyModel.ALERT_UNREAD]);
    }

    @Test
    public void handlesEmptyNullAndDuplicateIdsGracefully() throws Exception {
        SessionFamilyModel.FoldResult empty = SessionFamilyModel.fold(Collections.emptyList());
        assertEquals(0, empty.families.size());
        assertEquals(0, empty.totalSessionCount);
        assertFalse(SessionFamilyModel.hasAnyAlert(SessionFamilyModel.summarizeChildBadges(null, null, null, null)));

        JSONObject s1 = session("s_dup", "running", "2026-12-28T05:00:00Z", "", "", "", "", 0);
        JSONObject s2 = session("s_dup", "done", "2026-12-28T04:00:00Z", "", "", "", "", 0);
        SessionFamilyModel.FoldResult dedup = SessionFamilyModel.fold(Arrays.asList(null, s1, s2));
        assertEquals(1, dedup.families.size());
        assertEquals(1, dedup.totalSessionCount);
        assertEquals(1, dedup.totalRunningCount);
    }
}
