/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import com.masteryip.arkstudio.api.ApiException;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class HomeMessagesTest {
    @Test
    public void directRepliesSurviveUnavailableBoardAndAssignments() throws Exception {
        JSONObject full =
                new JSONObject("{items:[{key:'c:61',new:true,uid:'T-3',title:'New reply'}]}");
        JSONObject units = new JSONObject("{units:[{uid:'T-3',tags:['branch:quality']}] }");
        JSONArray rows =
                HomeMessages.entries(
                        path -> {
                            if ("/api/needs/replies".equals(path)) return full;
                            if (path.startsWith("/api/units/batch")) return units;
                            throw new ApiException(404, "NOT_FOUND", "Unavailable");
                        },
                        "project",
                        new JSONArray(),
                        true);
        assertEquals(1, rows.length());
        assertEquals("quality", rows.getJSONObject(0).getJSONArray("branches").getString(0));
    }

    @Test
    public void authenticationAndProjectChangesAlwaysAbort() throws Exception {
        for (ApiException error :
                new ApiException[] {
                    new ApiException(401, "AUTH_REQUIRED", "Sign in"),
                    new ApiException(409, "MOBILE_PROJECT_CHANGED", "Changed project")
                }) {
            try {
                HomeMessages.entries(
                        path -> {
                            throw error;
                        },
                        "project",
                        new JSONArray(),
                        false);
                fail("A switched or signed-out account must not combine feeds");
            } catch (ApiException actual) {
                assertSame(error, actual);
            }
        }
    }
}
