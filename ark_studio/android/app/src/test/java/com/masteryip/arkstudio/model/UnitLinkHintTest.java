/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/** JVM unit tests for T-0478 {@link UnitLinkHint} cross-project session capsule hint extraction. */
public class UnitLinkHintTest {

    @Test
    public void extractsAdjacentProjectIdForScreenshotWeeklyReportMessage() {
        String msg = "交付确认\n"
                + "- 新建 Artifact UID: F-0084 （项目 ARK_Develop / prj_4ff3b6973d），标题「三项目周报」\n"
                + "- 关联关系：已建立 F-0084 --part_of--> T-0473 与 F-0084 --derived_from--> T-0473；T-0473 正文已补充。";

        UnitLinkHint.Extraction f84 = UnitLinkHint.analyze(msg, "unit:F-0084");
        assertEquals("prj_4ff3b6973d", f84.preferredProjectId);
        assertTrue(f84.fallbackProjectIds.isEmpty());
        assertEquals(Collections.singletonList("prj_4ff3b6973d"), f84.allHints());

        // T-0473 is on the next line, so prj_4ff3b6973d is ranked as #1 fallback hint on 404
        UnitLinkHint.Extraction t473 = UnitLinkHint.analyze(msg, "unit:T-0473");
        assertEquals("", t473.preferredProjectId);
        assertEquals(Collections.singletonList("prj_4ff3b6973d"), t473.fallbackProjectIds);
        assertEquals(Collections.singletonList("prj_4ff3b6973d"), t473.allHints());
    }

    @Test
    public void ranksNearestProjectFirstAcrossMultiProjectSummary() {
        String report = "1. 项目 Alpha (prj_alpha111): 交付 F-0010\n"
                + "2. 项目 Beta (prj_beta222): 完成 T-0200 并更新 F-0020\n"
                + "3. 项目 Gamma (prj_gamma333): 提交 RG-12\n";

        UnitLinkHint.Extraction beta = UnitLinkHint.analyze(report, "unit:T-0200");
        assertEquals("prj_beta222", beta.preferredProjectId);
        // Nearest to T-0200: prj_beta222 (same line) -> prj_gamma333 (~25 chars after) -> prj_alpha111 (~39 chars before)
        assertEquals(Arrays.asList("prj_beta222", "prj_gamma333", "prj_alpha111"), beta.allHints());

        UnitLinkHint.Extraction gamma = UnitLinkHint.analyze(report, "RG-12");
        assertEquals("prj_gamma333", gamma.preferredProjectId);
        assertEquals("prj_gamma333", gamma.allHints().get(0));
    }

    @Test
    public void explicitCrossProjectHrefTakesDirectPrecedence() {
        UnitLinkHint.Extraction ext = UnitLinkHint.analyze(
                "mentions prj_other999 near F-0084", "unit:prj_explicit123/F-0084#results");
        assertEquals("prj_explicit123", ext.preferredProjectId);
        assertTrue(ext.fallbackProjectIds.isEmpty());
    }

    @Test
    public void extractUnitUidParsesNativeAndApiLinkFormats() {
        assertEquals("F-0084", UnitLinkHint.extractUnitUid("unit:F-0084"));
        assertEquals("T-0473", UnitLinkHint.extractUnitUid("unit:prj_4ff3b6973d/T-0473#anchor"));
        assertEquals("RG-85", UnitLinkHint.extractUnitUid("RG-85"));
        assertEquals("F-0084", UnitLinkHint.extractUnitUid("/api/units/F-0084?project=prj_1#top"));
        assertEquals("RG-85", UnitLinkHint.extractUnitUid("/api/agent/v1/reviews/RG-85"));
        assertEquals("", UnitLinkHint.extractUnitUid("https://example.com"));
        assertEquals("", UnitLinkHint.extractUnitUid(""));
        assertEquals("", UnitLinkHint.extractUnitUid(null));
    }

    @Test
    public void orderCandidateProjectsSkipsAlreadyTriedAndDeduplicates() {
        List<String> ordered = UnitLinkHint.orderCandidateProjects(
                "prj_current",
                Arrays.asList("prj_current", "prj_hint1", "prj_hint2", "prj_hint1"),
                Arrays.asList("prj_a", "prj_hint2", "prj_current", "prj_b", " "));
        assertEquals(Arrays.asList("prj_hint1", "prj_hint2", "prj_a", "prj_b"), ordered);
    }
}
