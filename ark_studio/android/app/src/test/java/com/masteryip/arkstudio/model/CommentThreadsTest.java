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

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.List;

public class CommentThreadsTest {

    @Test
    public void threadsGroupRepliesUnderRootAndCountOpenUserComments() throws Exception {
        JSONArray comments = new JSONArray()
                .put(new JSONObject().put("id", 10).put("author", "MasterYip").put("author_kind", "user")
                        .put("kind", "sent_back").put("body", "需要修复").put("created_at", "2026-12-02T03:00:00Z")
                        .put("resolved", true))
                .put(new JSONObject().put("id", 11).put("author", "agent:MasterYip").put("author_kind", "agent")
                        .put("author_label", "MasterYip/ARK_Android").put("kind", "agent_reply")
                        .put("body", "已修复").put("reply_to", 10).put("created_at", "2026-12-02T03:05:00Z"))
                .put(new JSONObject().put("id", 12).put("author", "MasterYip").put("author_kind", "user")
                        .put("kind", "comment").put("body", "跟进确认").put("reply_to", 11)
                        .put("created_at", "2026-12-02T03:06:00Z").put("resolved", false))
                .put(new JSONObject().put("id", 13).put("author", "MasterYip").put("author_kind", "user")
                        .put("kind", "comment").put("body", "另一条待处理").put("created_at", "2026-12-02T03:10:00Z")
                        .put("resolved", false));

        List<CommentThreads.Thread> threads = CommentThreads.threadComments(comments);
        assertEquals(2, threads.size());
        assertEquals(10L, threads.get(0).comment.getLong("id"));
        assertEquals(2, threads.get(0).replies.size());
        assertEquals(11L, threads.get(0).replies.get(0).getLong("id"));
        assertEquals(12L, threads.get(0).replies.get(1).getLong("id"));
        assertEquals(13L, threads.get(1).comment.getLong("id"));
        assertEquals(0, threads.get(1).replies.size());

        assertEquals(2, CommentThreads.openUserCount(comments));
        assertEquals("agent", CommentThreads.authorKind(threads.get(0).replies.get(0)));
        assertEquals("MasterYip/ARK_Android", CommentThreads.authorName(threads.get(0).replies.get(0)));
    }

    @Test
    public void replyPayloadAndLongCommentDetectionWorkAsExpected() {
        assertNull(CommentThreads.replyPayload(10, "   "));
        assertNull(CommentThreads.replyPayload(0, "hello"));
        JSONObject payload = CommentThreads.replyPayload(398, "已处理");
        assertNotNull(payload);
        assertEquals("已处理", payload.optString("body"));
        assertEquals("comment", payload.optString("kind"));
        assertEquals(398L, payload.optLong("reply_to"));

        assertFalse(CommentThreads.isLongComment("short comment"));
        assertTrue(CommentThreads.isLongComment("a\nb\nc\nd\ne\nf\ng\nh\ni\nj"));
    }

    @Test
    public void agentCommentWithoutAuthorLabelNeverDegradesToBareOwnerName() throws Exception {
        JSONObject agentWithSession = new JSONObject()
                .put("author", "agent:MasterYip")
                .put("author_kind", "agent")
                .put("session", "s_20261130114140658bb8");
        assertEquals("MasterYip/s_…658bb8", CommentThreads.authorName(agentWithSession));

        JSONObject agentWithoutSession = new JSONObject()
                .put("author", "agent:MasterYip")
                .put("author_kind", "agent");
        assertEquals("MasterYip/Agent", CommentThreads.authorName(agentWithoutSession));

        JSONObject humanComment = new JSONObject()
                .put("author", "MasterYip")
                .put("author_kind", "user");
        assertEquals("MasterYip", CommentThreads.authorName(humanComment));
    }
}
