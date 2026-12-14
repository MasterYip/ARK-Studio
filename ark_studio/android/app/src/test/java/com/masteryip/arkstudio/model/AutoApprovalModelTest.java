/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.List;
import java.util.Map;

/** Pure-Java unit tests for T-0602 Assistant Auto-Approval model & contracts. */
public class AutoApprovalModelTest {

    @Test
    public void parseConfigAndSerializePatchClampAndPreserveFields() throws Exception {
        JSONObject resp = new JSONObject()
                .put("can_edit", true)
                .put("config", new JSONObject()
                        .put("mode", "auto")
                        .put("threshold", 82)
                        .put("cooldown_sec", 60)
                        .put("max_consecutive_auto", 15)
                        .put("consecutive_auto", 3)
                        .put("allowed_kinds", new JSONObject()
                                .put("plan_approval", true)
                                .put("decision_recommended", true)
                                .put("delivery_acceptance", false)));

        AutoApprovalModel.Config cfg = AutoApprovalModel.parseConfigResponse(resp);
        assertEquals("auto", cfg.mode);
        assertEquals(82, cfg.threshold);
        assertEquals(60, cfg.cooldownSec);
        assertEquals(15, cfg.maxConsecutiveAuto);
        assertEquals(3, cfg.consecutiveAuto);
        assertTrue(cfg.planApproval);
        assertTrue(cfg.decisionRecommended);
        assertFalse(cfg.deliveryAcceptance);
        assertTrue(cfg.canEdit);
        assertEquals(6, cfg.redlines.size());

        JSONObject patch = cfg.toPatchJson();
        assertEquals("auto", patch.getString("mode"));
        assertEquals(82, patch.getInt("threshold"));
        assertEquals(60, patch.getInt("cooldown_sec"));
        assertEquals(15, patch.getInt("max_consecutive_auto"));
        assertFalse(patch.getJSONObject("allowed_kinds").getBoolean("delivery_acceptance"));
    }

    @Test
    public void indexByTargetPrioritizesCooldownOverExecutedOverShadow() throws Exception {
        JSONObject resp = new JSONObject().put("records", new JSONArray()
                .put(new JSONObject()
                        .put("id", "aa_shadow")
                        .put("target_ref", "T-0001")
                        .put("decision", "auto_act")
                        .put("confidence", 85)
                        .put("status", "shadow")
                        .put("updated_at", "2026-12-13T05:00:00Z"))
                .put(new JSONObject()
                        .put("id", "aa_cd")
                        .put("target_ref", "T-0001")
                        .put("decision", "auto_act")
                        .put("confidence", 91)
                        .put("status", "pending_cooldown")
                        .put("execute_at", "2026-12-13T06:01:00Z")
                        .put("updated_at", "2026-12-13T06:00:00Z"))
                .put(new JSONObject()
                        .put("id", "aa_exec")
                        .put("target_ref", "RG-10")
                        .put("decision", "auto_act")
                        .put("confidence", 88)
                        .put("status", "executed")
                        .put("member_uids", new JSONArray().put("T-0010").put("F-0010"))
                        .put("updated_at", "2026-12-13T05:30:00Z")));

        List<AutoApprovalModel.Record> recs = AutoApprovalModel.parseRecords(resp);
        Map<String, AutoApprovalModel.Record> indexed = AutoApprovalModel.indexByTarget(recs);
        assertEquals("aa_cd", indexed.get("T-0001").id);
        assertTrue(indexed.get("T-0001").isPendingCooldown());
        assertEquals("aa_exec", indexed.get("RG-10").id);
        assertEquals("aa_exec", indexed.get("T-0010").id);

        long nowMs = AutoApprovalModel.parseIsoEpochMs("2026-12-13T06:00:18Z");
        assertEquals(42, AutoApprovalModel.remainingCooldownSeconds(indexed.get("T-0001"), nowMs));
        assertEquals("42秒", AutoApprovalModel.formatCooldown(42, true));
        assertEquals("1m 15s", AutoApprovalModel.formatCooldown(75, false));
    }

    @Test
    public void suggestionPreferenceAndRecommendedOptionHelpers() throws Exception {
        String body = "## Context\nPick cache\n## Options\n- Option A (Recommended): Keep LRU\n- Option B: Switch\n";
        assertEquals("Option A (Recommended): Keep LRU",
                AutoApprovalModel.extractRecommendedOption(body));

        String zhBody = "## Options\n- 方案 A（推荐）：放行白名单\n- 方案 B：保持只读\n";
        assertEquals("方案 A（推荐）：放行白名单",
                AutoApprovalModel.extractRecommendedOption(zhBody));

        List<String> csv = AutoApprovalModel.splitCsv("移动端， frontend , 移动端, ");
        assertEquals(Arrays.asList("移动端", "frontend"), csv);
        assertEquals("移动端, frontend", AutoApprovalModel.joinCsv(csv));

        assertTrue(AutoApprovalModel.isUnsupportedStatus(404, ""));
        assertTrue(AutoApprovalModel.isUnsupportedStatus(403, "MOBILE_SCOPE"));
        assertFalse(AutoApprovalModel.isUnsupportedStatus(403, "CAPABILITY_FORBIDDEN"));

        JSONObject prefBody = AutoApprovalModel.buildPreferenceBody(
                "positive", "Auto-approve docs", "T-0009", "task", "approval",
                Arrays.asList("docs"), Arrays.asList("tag:doc"), true);
        assertEquals("positive", prefBody.getString("polarity"));
        assertEquals("T-0009", prefBody.getString("source_uid"));
        assertEquals("approval", prefBody.getJSONObject("match").getString("review_kind"));
    }
}
