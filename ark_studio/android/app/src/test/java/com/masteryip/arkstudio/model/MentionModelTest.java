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

/** Pure-Java unit tests for {@link MentionModel} (parity with T-0327 mention-model.js &amp; routes_mentions.go). */
public class MentionModelTest {

    @Test
    public void mentionQueryDetectsStartWhitespaceChineseAndSkipsCodeSpans() {
        MentionModel.Query q0 = MentionModel.mentionQuery("@", 1);
        assertNotNull(q0);
        assertEquals(0, q0.start);
        assertEquals("", q0.query);

        MentionModel.Query q1 = MentionModel.mentionQuery("请看一下 @mas", 9);
        assertNotNull(q1);
        assertEquals(5, q1.start);
        assertEquals("mas", q1.query);

        MentionModel.Query q2 = MentionModel.mentionQuery("收到，@宣传片", 7);
        assertNotNull(q2);
        assertEquals(3, q2.start);
        assertEquals("宣传片", q2.query);

        // Email address & inline/fenced code spans must NOT trigger mention picker
        assertNull(MentionModel.mentionQuery("test@example.com", 16));
        assertNull(MentionModel.mentionQuery("hello @alice done", 17));
        assertNull(MentionModel.mentionQuery("inline `@agent", 14));
        assertNull(MentionModel.mentionQuery("```\n@s_20261205", 15));
        assertNotNull(MentionModel.mentionQuery("`code` @agent", 13));
    }

    @Test
    public void parseProjectMentionsMatchesT0327RankingAndDistinctSessionHandles() throws Exception {
        JSONObject mentionsResp = new JSONObject()
                .put("me", "MasterYip")
                .put("users", new JSONArray()
                        .put(new JSONObject().put("username", "MasterYip").put("display_name", "Master Yip"))
                        .put(new JSONObject().put("username", "alice").put("display_name", "Alice Chen")))
                .put("agents", new JSONArray()
                        .put(new JSONObject()
                                .put("handle", "agent")
                                .put("label", "Agent")
                                .put("kind", "generic")
                                .put("online", true))
                        .put(new JSONObject()
                                .put("handle", "s_20261130114140658bb8")
                                .put("label", "ARK_Android_APK")
                                .put("session", "s_20261130114140658bb8")
                                .put("platform", "antigravity")
                                .put("status", "running")
                                .put("online", true)
                                .put("kind", "session"))
                        .put(new JSONObject()
                                .put("handle", "s_20261205120000112233")
                                .put("label", "宣传片 v16 渲染")
                                .put("session", "s_20261205120000112233")
                                .put("platform", "claude")
                                .put("status", "done")
                                .put("online", false)
                                .put("kind", "session"))
                        .put(new JSONObject()
                                .put("handle", "coder")
                                .put("label", "coder")
                                .put("actor", "agent:MasterYip/coder")
                                .put("host_name", "gpu-node-3")
                                .put("online", true)
                                .put("kind", "external")));

        List<MentionModel.Member> candidates = MentionModel.parseProjectMentions(
                mentionsResp, "所有 Agent", "提醒在线智能体");
        assertTrue(MentionModel.hasOtherMembers(candidates, "MasterYip"));

        // Empty query order: People FIRST -> Agents SECOND (online generic -> session -> external -> offline)
        List<MentionModel.Member> all = MentionModel.filterMembers(candidates, "", 12, "MasterYip");
        assertEquals(5, all.size());
        assertEquals("alice", all.get(0).username);
        assertFalse(all.get(0).isAgent());
        assertEquals("agent", all.get(1).username);
        assertTrue(all.get(1).isAgent());
        assertEquals("s_20261130114140658bb8", all.get(2).username);
        assertEquals("@s_…658bb8", all.get(2).shortHandle());
        assertEquals("coder", all.get(3).username);
        assertEquals("s_20261205120000112233", all.get(4).username);
        assertFalse(all.get(4).online);

        // Cross-group query ("a" matches person "alice" AND agents "agent"/"antigravity"): People stay before Agents
        List<MentionModel.Member> prefixA = MentionModel.filterMembers(candidates, "a", 12, "MasterYip");
        assertTrue(prefixA.size() >= 2);
        assertEquals("alice", prefixA.get(0).username);
        assertFalse(prefixA.get(0).isAgent());
        assertTrue(prefixA.get(1).isAgent());

        // Balanced truncation when limit is tight: neither People nor Agents get starved
        List<MentionModel.Member> capped = MentionModel.filterMembers(candidates, "", 2, "MasterYip");
        assertEquals(2, capped.size());
        assertFalse(capped.get(0).isAgent());
        assertTrue(capped.get(1).isAgent());

        // Chinese session title query matches exact session handle s_20261205120000112233
        List<MentionModel.Member> cjk = MentionModel.filterMembers(candidates, "宣传片", 12, "MasterYip");
        assertEquals(1, cjk.size());
        assertEquals("s_20261205120000112233", cjk.get(0).username);

        // Platform query "claude" finds the claude session
        List<MentionModel.Member> claude = MentionModel.filterMembers(candidates, "claude", 12, "MasterYip");
        assertEquals(1, claude.size());
        assertEquals("s_20261205120000112233", claude.get(0).username);

        // Inserting a CJK query replaces @宣传片 with the routable @s_... handle
        MentionModel.Insertion ins = MentionModel.insertMention("请看 @宣传片，谢谢", 3, 7, cjk.get(0).username);
        assertEquals("请看 @s_20261205120000112233 ，谢谢", ins.text);
    }

    @Test
    public void fallbackParseAgentsUsesSessionIdsAndPreservesTrailingPunctuation() throws Exception {
        JSONObject sessions = new JSONObject().put("sessions", new JSONArray()
                .put(new JSONObject()
                        .put("id", "s_20261205090000abcdef")
                        .put("title", "前端联调")
                        .put("platform", "codex")
                        .put("status", "running")));
        List<MentionModel.Member> agents = MentionModel.parseAgents(
                null, null, sessions, "All agents", "Notify watching agents");
        assertEquals(2, agents.size());
        assertEquals("agent", agents.get(0).username);
        assertEquals("s_20261205090000abcdef", agents.get(1).username);
        assertEquals("前端联调", agents.get(1).displayName);
        assertEquals("@s_…abcdef", agents.get(1).shortHandle());

        // Preserves trailing sentence punctuation (. and ,)
        MentionModel.Insertion ins = MentionModel.insertMention("hi @al.", 3, 6, "alice");
        assertEquals("hi @alice .", ins.text);
    }
}
