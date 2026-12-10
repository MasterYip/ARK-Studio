/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.model.AssistantAttachments;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.Collection;
import java.util.List;

/** Pure JSON message builders for optimistic and fallback entries in {@link AssistantThread}. */
final class AssistantMessageBuilders {
    private AssistantMessageBuilders() {}

    static JSONObject buildLocalUserMessage(
            String content, List<AssistantAttachments.Draft> drafts, boolean steer) {
        JSONObject msg = new JSONObject();
        try {
            msg.put("role", "user");
            msg.put("content", content == null ? "" : content);
            JSONObject meta = new JSONObject();
            if (steer) meta.put("steer", true);
            if (drafts != null && !drafts.isEmpty()) {
                meta.put("attachments", AssistantAttachments.toMetaArray(drafts));
            }
            msg.put("meta", meta);
        } catch (JSONException ignored) {}
        return msg;
    }

    static void ensureSteerMeta(JSONObject msg, JSONArray metaAtts) {
        try {
            JSONObject meta = msg.optJSONObject("meta");
            if (meta == null) {
                meta = new JSONObject();
                msg.put("meta", meta);
            }
            meta.put("steer", true);
            if (metaAtts != null && metaAtts.length() > 0
                    && (meta.optJSONArray("attachments") == null || meta.optJSONArray("attachments").length() == 0)) {
                meta.put("attachments", metaAtts);
            }
        } catch (JSONException ignored) {}
    }

    static void mergeAttachmentsIntoMeta(JSONObject msg, JSONArray metaAtts) {
        if (msg == null || metaAtts == null || metaAtts.length() == 0) return;
        try {
            JSONObject meta = msg.optJSONObject("meta");
            if (meta == null) {
                meta = new JSONObject();
                msg.put("meta", meta);
            }
            if (meta.optJSONArray("attachments") == null || meta.optJSONArray("attachments").length() == 0) {
                meta.put("attachments", metaAtts);
            }
        } catch (JSONException ignored) {}
    }

    static JSONObject buildPartialAssistantFallback(
            CharSequence answer,
            CharSequence reasoning,
            JSONObject harness,
            Collection<JSONObject> steps,
            boolean interrupted,
            ApiException error) {
        if (answer.length() == 0 && reasoning.length() == 0 && (steps == null || steps.isEmpty())) {
            return null;
        }
        JSONObject msg = new JSONObject();
        try {
            msg.put("role", "assistant");
            msg.put("content", answer.toString());
            JSONObject meta = new JSONObject();
            if (interrupted) {
                meta.put("interrupted", true);
            } else if (error != null && error.getMessage() != null && !error.getMessage().trim().isEmpty()) {
                meta.put("error", error.getMessage().trim());
            }
            if (reasoning.length() > 0) meta.put("reasoning", reasoning.toString());
            if (harness != null && !harness.optString("label").isEmpty()) {
                meta.put("harness", harness.optString("label"));
            }
            msg.put("meta", meta);
            if (steps != null && !steps.isEmpty()) {
                JSONArray tools = new JSONArray();
                for (JSONObject s : steps) tools.put(s);
                msg.put("tools", tools);
            }
        } catch (JSONException ignored) {}
        return msg;
    }
}
