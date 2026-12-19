/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;

public class FeedMapTargetTest {
    @Test
    public void unitPageLocatesItsOwnUnitFirst() throws Exception {
        JSONArray members = new JSONArray().put(new JSONObject().put("uid", "F-0264"));
        List<String> c = FeedMapTarget.locateCandidates("T-0786", members, null);
        assertEquals(Arrays.asList("T-0786", "F-0264"), c);
        assertEquals("T-0786", FeedMapTarget.firstIn(c, new HashSet<>(Arrays.asList("F-0264", "T-0786"))));
    }

    @Test
    public void reviewGroupLocatesTheFirstMemberTheMapHolds() throws Exception {
        JSONArray members = new JSONArray()
                .put(new JSONObject().put("uid", "F-1"))
                .put(new JSONObject().put("unit_uid", "F-2"))
                .put(new JSONObject().put("uid", "F-1"));
        JSONArray loaded = new JSONArray().put(new JSONObject().put("uid", "F-3")).put(new JSONObject().put("uid", "F-2"));
        List<String> c = FeedMapTarget.locateCandidates("", members, loaded);
        assertEquals(Arrays.asList("F-1", "F-2", "F-3"), c);
        assertEquals("F-2", FeedMapTarget.firstIn(c, new HashSet<>(Arrays.asList("F-3", "F-2", "T-9"))));
    }

    @Test
    public void nothingToLocateWhenTheMapHoldsNoCandidate() {
        assertEquals("", FeedMapTarget.firstIn(Arrays.asList("F-1"), new HashSet<>(Arrays.asList("T-9"))));
        assertEquals("", FeedMapTarget.firstIn(null, Collections.singleton("F-1")));
        assertTrue(FeedMapTarget.locateCandidates(null, null, null).isEmpty());
        assertTrue(FeedMapTarget.locateCandidates(" null ", new JSONArray(), null).isEmpty());
    }
}