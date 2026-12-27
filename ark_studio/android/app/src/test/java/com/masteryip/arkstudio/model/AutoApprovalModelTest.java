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

    @Test
    public void parsePersonalScopeConfigAssistantAndProjectPolicy() throws Exception {
        JSONObject resp = new JSONObject()
                .put("scope", "personal")
                .put("owner_user", "alice")
                .put("can_edit", true)
                .put("assistant", new JSONObject()
                        .put("ready", true)
                        .put("source", "personal")
                        .put("model", "gpt-5.4-mini")
                        .put("personal_configured", true))
                .put("project_policy", new JSONObject()
                        .put("enabled", false)
                        .put("can_edit", true))
                .put("config", new JSONObject()
                        .put("mode", "shadow")
                        .put("threshold", 80)
                        .put("cooldown_sec", 60)
                        .put("max_consecutive_auto", 10)
                        .put("scope_mode", "assigned_only"));

        AutoApprovalModel.Config cfg = AutoApprovalModel.parseConfigResponse(resp);
        assertEquals("personal", cfg.scope);
        assertEquals("alice", cfg.ownerUser);
        assertEquals(AutoApprovalModel.SCOPE_ASSIGNED_ONLY, cfg.scopeMode);
        assertNotNull(cfg.assistant);
        assertTrue(cfg.assistant.isPersonal());
        assertFalse(cfg.assistant.isGlobal());
        assertEquals("gpt-5.4-mini", cfg.assistant.model);
        assertNotNull(cfg.projectPolicy);
        assertFalse(cfg.projectPolicy.enabled);
        assertTrue(cfg.projectPolicy.canEdit);

        JSONObject patch = cfg.toPatchJson();
        assertEquals(AutoApprovalModel.SCOPE_ASSIGNED_ONLY, patch.getString("scope_mode"));

        JSONObject polResp = new JSONObject()
                .put("can_edit", false)
                .put("project_policy", new JSONObject().put("enabled", true));
        AutoApprovalModel.ProjectPolicy pol = AutoApprovalModel.parseProjectPolicyResponse(polResp);
        assertTrue(pol.enabled);
        assertFalse(pol.canEdit);

        assertEquals(AutoApprovalModel.SCOPE_ASSIGNED_OR_OWNED,
                AutoApprovalModel.normalizeScopeMode("unknown_value"));
    }

    @Test
    public void preSelectionHighlightAndRedlineEscalateHelpers() throws Exception {
        JSONObject resp = new JSONObject().put("records", new JSONArray()
                .put(new JSONObject()
                        .put("id", "aa_dec")
                        .put("owner_user", "alice")
                        .put("project_id", "prj_1")
                        .put("target_kind", "decision")
                        .put("target_ref", "D-0100")
                        .put("decision", "auto_act")
                        .put("action", "decide")
                        .put("chosen_option", "Option B")
                        .put("confidence", 88)
                        .put("status", "shadow"))
                .put(new JSONObject()
                        .put("id", "aa_rl")
                        .put("owner_user", "alice")
                        .put("project_id", "prj_1")
                        .put("target_kind", "unit_review")
                        .put("target_ref", "T-0101")
                        .put("decision", "escalate_human")
                        .put("confidence", 40)
                        .put("status", "shadow")
                        .put("redline_hits", new JSONArray().put("p0_importance").put("high_risk_domain")))
                .put(new JSONObject()
                        .put("id", "aa_esc")
                        .put("owner_user", "alice")
                        .put("project_id", "prj_1")
                        .put("target_kind", "unit_review")
                        .put("target_ref", "T-0102")
                        .put("decision", "escalate_human")
                        .put("confidence", 52)
                        .put("status", "shadow")));

        List<AutoApprovalModel.Record> recs = AutoApprovalModel.parseRecords(resp);
        AutoApprovalModel.Record decRec = recs.get(0);
        AutoApprovalModel.Record rlRec = recs.get(1);
        AutoApprovalModel.Record escRec = recs.get(2);

        assertEquals("alice", decRec.ownerUser);
        assertEquals("prj_1", decRec.projectId);
        assertTrue(decRec.isHighlightable());
        assertEquals("decide", AutoApprovalModel.resolveSuggestedAction(decRec));

        List<String> opts = Arrays.asList(
                "Option A: Keep legacy",
                "Option B (Recommended): Move to personal settings");
        assertEquals(opts.get(1), AutoApprovalModel.matchChosenDecisionOption(opts, decRec));

        assertTrue(rlRec.isRedlineBlocked());
        assertFalse(rlRec.isShadowEscalate());
        assertFalse(rlRec.isHighlightable());
        assertEquals("", AutoApprovalModel.resolveSuggestedAction(rlRec));
        assertEquals("P0 高优 · 高风险操作",
                AutoApprovalModel.formatRedlineHitsShort(rlRec.redlineHits, true));
        assertEquals("P0 priority · High-risk domain",
                AutoApprovalModel.formatRedlineHitsShort(rlRec.redlineHits, false));

        assertTrue(escRec.isShadowEscalate());
        assertFalse(escRec.isRedlineBlocked());
        assertFalse(escRec.isHighlightable());
    }

    @Test
    public void filterVisibleRecordsHidesDisabledKindShadowsAndKeepsAuditHistory() throws Exception {
        JSONObject resp = new JSONObject()
                .put("config", new JSONObject()
                        .put("mode", "shadow")
                        .put("allowed_kinds", new JSONObject()
                                .put("plan_approval", true)
                                .put("decision_recommended", true)
                                .put("delivery_acceptance", false)))
                .put("project_policy", new JSONObject().put("enabled", true))
                .put("records", new JSONArray()
                        .put(new JSONObject().put("id", "r_acc_shadow").put("target_kind", "unit_review")
                                .put("target_ref", "T-0053").put("review_kind", "acceptance")
                                .put("decision", "auto_act").put("confidence", 85).put("status", "shadow"))
                        .put(new JSONObject().put("id", "r_acc_redline").put("target_kind", "review_group")
                                .put("target_ref", "RG-100").put("review_kind", "acceptance")
                                .put("decision", "escalate_human").put("confidence", 0).put("status", "shadow")
                                .put("redline_hits", new JSONArray().put("high_risk_domain")))
                        .put(new JSONObject().put("id", "r_legacy_zero").put("target_kind", "unit_review")
                                .put("target_ref", "T-0054").put("review_kind", "approval")
                                .put("decision", "escalate_human").put("confidence", 0).put("status", "shadow")
                                .put("rationale", "当前策略未开启「acceptance」类型的自动审批，保留人工处理。"))
                        .put(new JSONObject().put("id", "r_plan_shadow").put("target_kind", "unit_review")
                                .put("target_ref", "T-0060").put("review_kind", "approval")
                                .put("decision", "auto_act").put("confidence", 90).put("status", "shadow"))
                        .put(new JSONObject().put("id", "r_dec_shadow").put("target_kind", "decision")
                                .put("target_ref", "D-0010").put("unit_type", "decision")
                                .put("decision", "auto_act").put("confidence", 88).put("status", "shadow"))
                        .put(new JSONObject().put("id", "r_acc_exec").put("target_kind", "unit_review")
                                .put("target_ref", "T-0055").put("review_kind", "acceptance")
                                .put("decision", "auto_act").put("confidence", 92).put("status", "executed"))
                        .put(new JSONObject().put("id", "r_acc_undone").put("target_kind", "unit_review")
                                .put("target_ref", "T-0056").put("review_kind", "acceptance")
                                .put("decision", "auto_act").put("confidence", 90).put("status", "undone")));

        AutoApprovalModel.Config cfg = AutoApprovalModel.parseRecordsConfig(resp);
        AutoApprovalModel.ProjectPolicy pol = AutoApprovalModel.parseRecordsProjectPolicy(resp);
        List<AutoApprovalModel.Record> all = AutoApprovalModel.parseRecords(resp);
        List<AutoApprovalModel.Record> visible = AutoApprovalModel.filterVisibleRecords(all, cfg, pol);

        assertEquals(4, visible.size());
        assertEquals("r_plan_shadow", visible.get(0).id);
        assertEquals("r_dec_shadow", visible.get(1).id);
        assertEquals("r_acc_exec", visible.get(2).id);
        assertEquals("r_acc_undone", visible.get(3).id);

        // When project_policy is disabled or mode=off, all shadow records hide while audit records stay
        AutoApprovalModel.ProjectPolicy offPol = new AutoApprovalModel.ProjectPolicy(false, true);
        List<AutoApprovalModel.Record> projOff = AutoApprovalModel.filterVisibleRecords(all, cfg, offPol);
        assertEquals(2, projOff.size());
        assertEquals("r_acc_exec", projOff.get(0).id);
        assertEquals("r_acc_undone", projOff.get(1).id);

        // Fallback feedKind guard hides legacy acceptance records missing review_kind
        AutoApprovalModel.Record missingKind = new AutoApprovalModel.Record(
                "r_old", "alice", "prj_1", "unit_review", "T-0099", "Old", "", "",
                "auto_act", "accept", "", 85, "low", "ok", "shadow", "", "", "", "", null, null);
        assertFalse(AutoApprovalModel.isRecordVisible(missingKind, cfg, pol, "acceptance"));
        assertTrue(AutoApprovalModel.isRecordVisible(missingKind, cfg, pol, "approval"));

        // T-1060 cross-stage guard: Stage-1 plan approval redline/shadow/executed record must NEVER
        // surface on a Stage-2 delivery acceptance ("待验收") card/detail (e.g. T-1055), while
        // same-stage plan approval and History (fallbackKind="") remain visible.
        AutoApprovalModel.Record planRedline = new AutoApprovalModel.Record(
                "r_t1055_rl", "alice", "prj_1", "unit", "T-1055", "G0-G4", "task", "approval",
                "escalate_human", "", "", 0, "high", "触发硬安全红线（high_risk_domain），必须人工审批。",
                "shadow", "", "", "", "", Arrays.asList("high_risk_domain"), null);
        assertFalse("Stage-1 approval redline must hide on Stage-2 acceptance when delivery_acceptance=false",
                AutoApprovalModel.isRecordVisible(planRedline, cfg, pol, "acceptance"));
        assertFalse("Stage-1 approval redline must hide on delivery alias stage",
                AutoApprovalModel.isRecordVisible(planRedline, cfg, pol, "delivery"));
        assertTrue("Stage-1 approval redline stays visible on Stage-1 approval card",
                AutoApprovalModel.isRecordVisible(planRedline, cfg, pol, "approval"));

        AutoApprovalModel.Record planExecuted = new AutoApprovalModel.Record(
                "r_t1055_exec", "alice", "prj_1", "unit", "T-1055", "G0-G4", "task", "approval",
                "auto_act", "approve", "", 92, "low", "ok", "executed", "", "", "", "", null, null);
        assertFalse("Stage-1 executed plan approval must not masquerade on Stage-2 acceptance card",
                AutoApprovalModel.isRecordVisible(planExecuted, cfg, pol, "acceptance"));
        assertTrue("History (empty liveStage) still preserves Stage-1 executed audit/undo record",
                AutoApprovalModel.isRecordVisible(planExecuted, cfg, pol, ""));

        AutoApprovalModel.Config accEnabledCfg = new AutoApprovalModel.Config(
                AutoApprovalModel.MODE_SHADOW, 75, 60, 10, 0, true, true, true, true, null);
        AutoApprovalModel.Record accShadow = new AutoApprovalModel.Record(
                "r_acc_ok", "alice", "prj_1", "unit", "T-1055", "G0-G4", "task", "acceptance",
                "auto_act", "accept", "", 88, "low", "ok", "shadow", "", "", "", "", null, null);
        assertTrue("Same-stage acceptance shadow shows when delivery_acceptance=true",
                AutoApprovalModel.isRecordVisible(accShadow, accEnabledCfg, pol, "acceptance"));
        assertFalse("Stage-1 approval redline still hides on Stage-2 acceptance even when delivery_acceptance=true",
                AutoApprovalModel.isRecordVisible(planRedline, accEnabledCfg, pol, "acceptance"));
        assertEquals("", AutoApprovalModel.normalizeReviewStage("assigned"));
        assertEquals("acceptance", AutoApprovalModel.normalizeReviewStage("delivery"));
    }
}
