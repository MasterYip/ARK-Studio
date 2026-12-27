/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONObject;

import java.util.Locale;

/**
 * Classifies the action verb, parent-quote label, and primary footer action for cards in
 * {@code SimpleMessageCategoryActivity} so {@code owner_notice} (decided/accepted/sent_back),
 * {@code agent_reply}, and {@code mention} items are never mislabeled as comment replies (T-1042).
 */
public final class MessageActionLabels {
    public enum PrefixKind {
        REPLY,
        MENTION,
        AGENT_REPLY,
        WAITING,
        ERROR,
        OWNER_DECIDED,
        OWNER_ACCEPTED,
        OWNER_APPROVED,
        OWNER_AUTO_ACCEPTED,
        OWNER_AUTO_APPROVED,
        OWNER_SENT_BACK,
        OWNER_SENT_BACK_APPROVAL,
        OWNER_ACTED;

        public boolean isViewOnlyAction() {
            return this == OWNER_DECIDED
                    || this == OWNER_ACCEPTED
                    || this == OWNER_APPROVED
                    || this == OWNER_AUTO_ACCEPTED
                    || this == OWNER_AUTO_APPROVED;
        }

        public boolean quotesDirectMessage() {
            return this == AGENT_REPLY;
        }
    }

    private MessageActionLabels() {}

    public static PrefixKind classify(SimpleFeedModel.MessageItem item) {
        if (item == null) return PrefixKind.REPLY;
        JSONObject raw = item.rawItem;
        String action = raw == null ? "" : raw.optString("action", "");
        String reviewKind = raw == null ? "" : raw.optString("review_kind", "");
        boolean byAssistant = raw != null && raw.optBoolean("by_assistant", false);
        return classify(item.category, item.rawKind, action, reviewKind, byAssistant);
    }

    public static PrefixKind classify(
            String category,
            String rawKind,
            String action,
            String reviewKind,
            boolean byAssistant) {
        String cat = norm(category);
        if (SimpleFeedModel.MSG_CATEGORY_MENTION.equals(cat)) {
            return PrefixKind.MENTION;
        }
        if (SimpleFeedModel.MSG_CATEGORY_WAITING.equals(cat)) {
            return PrefixKind.WAITING;
        }
        if (SimpleFeedModel.MSG_CATEGORY_ERROR.equals(cat)) {
            return PrefixKind.ERROR;
        }
        String rk = norm(rawKind);
        if ("owner_notice".equals(rk)) {
            String act = norm(action);
            String rvk = norm(reviewKind);
            if ("decided".equals(act)) {
                return PrefixKind.OWNER_DECIDED;
            }
            if ("accepted".equals(act)) {
                if ("approval".equals(rvk)) {
                    return byAssistant ? PrefixKind.OWNER_AUTO_APPROVED : PrefixKind.OWNER_APPROVED;
                }
                return byAssistant ? PrefixKind.OWNER_AUTO_ACCEPTED : PrefixKind.OWNER_ACCEPTED;
            }
            if ("sent_back".equals(act)) {
                return "approval".equals(rvk)
                        ? PrefixKind.OWNER_SENT_BACK_APPROVAL
                        : PrefixKind.OWNER_SENT_BACK;
            }
            return PrefixKind.OWNER_ACTED;
        }
        if ("agent_reply".equals(rk)) {
            return PrefixKind.AGENT_REPLY;
        }
        if ("mention".equals(rk)) {
            return PrefixKind.MENTION;
        }
        return PrefixKind.REPLY;
    }

    private static String norm(String s) {
        return s == null ? "" : s.trim().toLowerCase(Locale.ROOT);
    }
}
