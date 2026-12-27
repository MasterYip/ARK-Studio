/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.model.MessageActionLabels.PrefixKind;

import org.json.JSONObject;
import org.junit.Test;

import java.util.Collections;

public class MessageActionLabelsTest {

    @Test
    public void ownerNoticeActionsUseSpecificPrefixesAndButtonSemantics() throws Exception {
        PrefixKind decided = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "decided", "", false);
        assertEquals(PrefixKind.OWNER_DECIDED, decided);
        assertTrue(decided.isViewOnlyAction());
        assertFalse(decided.quotesDirectMessage());

        PrefixKind accepted = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "accepted", "acceptance", false);
        assertEquals(PrefixKind.OWNER_ACCEPTED, accepted);
        assertTrue(accepted.isViewOnlyAction());

        PrefixKind approved = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "accepted", "approval", false);
        assertEquals(PrefixKind.OWNER_APPROVED, approved);
        assertTrue(approved.isViewOnlyAction());

        PrefixKind autoAccepted = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "accepted", "acceptance", true);
        assertEquals(PrefixKind.OWNER_AUTO_ACCEPTED, autoAccepted);
        assertTrue(autoAccepted.isViewOnlyAction());

        PrefixKind autoApproved = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "accepted", "approval", true);
        assertEquals(PrefixKind.OWNER_AUTO_APPROVED, autoApproved);
        assertTrue(autoApproved.isViewOnlyAction());

        PrefixKind sentBack = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "sent_back", "acceptance", false);
        assertEquals(PrefixKind.OWNER_SENT_BACK, sentBack);
        assertFalse(sentBack.isViewOnlyAction());

        PrefixKind sentBackApproval = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "sent_back", "approval", false);
        assertEquals(PrefixKind.OWNER_SENT_BACK_APPROVAL, sentBackApproval);
        assertFalse(sentBackApproval.isViewOnlyAction());

        PrefixKind acted = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "owner_notice", "", "", false);
        assertEquals(PrefixKind.OWNER_ACTED, acted);
        assertFalse(acted.isViewOnlyAction());
    }

    @Test
    public void agentReplyMentionAndCommentReplyAreDistinct() {
        PrefixKind agentReply = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "agent_reply", "", "", false);
        assertEquals(PrefixKind.AGENT_REPLY, agentReply);
        assertTrue(agentReply.quotesDirectMessage());
        assertFalse(agentReply.isViewOnlyAction());

        PrefixKind mentionFallback = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "mention", "", "", false);
        assertEquals(PrefixKind.MENTION, mentionFallback);
        assertFalse(mentionFallback.quotesDirectMessage());

        PrefixKind reply = MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_REPLY, "reply", "", "", false);
        assertEquals(PrefixKind.REPLY, reply);
        assertFalse(reply.quotesDirectMessage());
        assertFalse(reply.isViewOnlyAction());
    }

    @Test
    public void categoryOverridesForMentionWaitingAndError() {
        assertEquals(PrefixKind.MENTION, MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_MENTION, "owner_notice", "decided", "", false));
        assertEquals(PrefixKind.WAITING, MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_WAITING, "reply", "", "", false));
        assertEquals(PrefixKind.ERROR, MessageActionLabels.classify(
                SimpleFeedModel.MSG_CATEGORY_ERROR, "reply", "", "", false));
    }

    @Test
    public void messageItemOverloadReadsRawItemFieldsForD0079Shape() throws Exception {
        JSONObject raw = new JSONObject()
                .put("key", "op:181")
                .put("kind", "owner_notice")
                .put("action", "decided")
                .put("uid", "D-0079");
        SimpleFeedModel.MessageItem item = new SimpleFeedModel.MessageItem(
                "op:181",
                SimpleFeedModel.MSG_CATEGORY_REPLY,
                "owner_notice",
                "prj_18c0c7b672",
                "Envelope_EI4090",
                "D-0079",
                "",
                "",
                "EA4 三维非凸包络最终契约选型",
                "WangZihe",
                "Option A（强烈推荐）",
                "",
                "2026-12-26T19:16:50+00:00",
                true,
                Collections.emptyList(),
                raw,
                null);
        assertEquals(PrefixKind.OWNER_DECIDED, MessageActionLabels.classify(item));
        assertTrue(MessageActionLabels.classify(item).isViewOnlyAction());

        JSONObject autoRaw = new JSONObject()
                .put("key", "op:200")
                .put("kind", "owner_notice")
                .put("action", "accepted")
                .put("review_kind", "approval")
                .put("by_assistant", true);
        SimpleFeedModel.MessageItem autoItem = new SimpleFeedModel.MessageItem(
                "op:200",
                SimpleFeedModel.MSG_CATEGORY_REPLY,
                "owner_notice",
                "prj_4ff3b6973d",
                "ARK_Develop",
                "T-1042",
                "",
                "",
                "Fix reply verbs",
                "Assistant (MasterYip)",
                "Approved",
                "",
                "2026-12-27T00:22:00+00:00",
                true,
                Collections.emptyList(),
                autoRaw,
                null);
        assertEquals(PrefixKind.OWNER_AUTO_APPROVED, MessageActionLabels.classify(autoItem));
        assertEquals(PrefixKind.REPLY, MessageActionLabels.classify(null));
    }
}
