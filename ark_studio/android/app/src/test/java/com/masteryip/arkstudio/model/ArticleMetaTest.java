/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.ui.Fmt;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

/** Unit tests for {@link SimpleFeedModel#extractArticleMeta} and {@link Fmt#shortDateTime}. */
public class ArticleMetaTest {

    @Test
    public void extractsRoundOutcomeEditCountAndNewestTimestampAfterSendBack() throws Exception {
        JSONObject unit = new JSONObject()
                .put("uid", "F-0037")
                .put("status", "active")
                .put("created_at", "2026-12-05T15:45:27+00:00")
                .put("updated_at", "2026-12-06T01:22:11+00:00")
                .put("tags", new JSONArray().put("needs:sent-back"))
                .put("activity", new JSONArray()
                        .put(new JSONObject().put("action", "unit.update")
                                .put("detail", new JSONObject().put("fields", new JSONArray().put("body").put("status"))))
                        .put(new JSONObject().put("action", "unit.update")
                                .put("detail", new JSONObject().put("fields", new JSONArray().put("body"))))
                        .put(new JSONObject().put("action", "unit.update")
                                .put("detail", new JSONObject().put("fields", new JSONArray().put("tags")))));

        JSONObject review = new JSONObject()
                .put("in_review", false)
                .put("rounds", new JSONArray()
                        .put(new JSONObject()
                                .put("round", 1)
                                .put("outcome", "sent-back")
                                .put("opened_at", "2026-12-05T15:45:28+00:00")
                                .put("closed_at", "2026-12-06T01:22:11+00:00"))
                        .put(new JSONObject()
                                .put("round", 2)
                                .put("outcome", "")
                                .put("opened_at", "2026-12-06T02:00:00+00:00")));

        SimpleFeedModel.ArticleMeta meta = SimpleFeedModel.extractArticleMeta(
                unit, review, null, null, "2026-12-05T15:00:00+00:00");
        assertEquals(2, meta.round);
        assertEquals("sent-back", meta.roundOutcome);
        assertEquals(2, meta.editCount); // counts content-touching body/title edits
        assertEquals("2026-12-06T02:00:00+00:00", meta.updatedAt);
        assertEquals("2026-12-05T15:45:27+00:00", meta.createdAt);
    }

    @Test
    public void extractsReviewGroupRoundAndShortDateTimeFormats() throws Exception {
        JSONObject rg = new JSONObject()
                .put("round", 3)
                .put("status", "sent-back")
                .put("opened_at", "2026-12-05T10:00:00+00:00")
                .put("updated_at", "2026-12-06T01:30:00+00:00");

        SimpleFeedModel.ArticleMeta meta = SimpleFeedModel.extractArticleMeta(
                null, null, rg, null, "");
        assertEquals(3, meta.round);
        assertEquals("sent-back", meta.roundOutcome);
        assertEquals("2026-12-06T01:30:00+00:00", meta.updatedAt);

        long now = Fmt.parseIso("2026-12-06T09:30:00+08:00");
        long sameDay = Fmt.parseIso("2026-12-06T08:15:00+08:00");
        long earlierMonth = Fmt.parseIso("2026-11-28T20:05:00+08:00");
        long prevYear = Fmt.parseIso("2025-10-01T14:20:00+08:00");

        String sSame = Fmt.shortDateTime(sameDay, now);
        String sMonth = Fmt.shortDateTime(earlierMonth, now);
        String sYear = Fmt.shortDateTime(prevYear, now);
        assertFalse(sSame.isEmpty());
        assertTrue(sSame.contains(":"));
        assertTrue(sMonth.contains("-"));
        assertTrue(sYear.startsWith("2025-"));
    }
}
