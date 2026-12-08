/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.json.JSONObject;
import org.junit.Test;

public class EditorBufferTest {
    @Test
    public void fileGuardTracksMostRecentlySavedHashAndOriginalModificationTime() throws Exception {
        EditorBuffer buffer =
                new EditorBuffer(
                        "lab/readme.md",
                        false,
                        new JSONObject(
                                "{name:'readme.md',hash:'abc',mtime_ns:1764560000123456789,content:'v1'}"));
        buffer.body = "v2";
        JSONObject write = buffer.patch();
        assertEquals("abc", write.getString("base_hash"));
        assertEquals(1764560000123456789L, write.getLong("base_mtime"));
        buffer.saved(
                new JSONObject("{hash:'next',mtime_ns:1764560000123456790}"), buffer.title, "v2");
        assertFalse(buffer.dirty());
        buffer.body = "v3";
        assertEquals("next", buffer.patch().getString("base_hash"));
    }

    @Test
    public void nodeWritesOnlyChangedFieldsAndGuardsOriginalText() throws Exception {
        EditorBuffer buffer =
                new EditorBuffer("N-0011", true, new JSONObject("{title:'Original',body:'Text'}"));
        buffer.body = "My draft";
        JSONObject write = buffer.patch();
        assertFalse(write.has("title"));
        assertFalse(write.has("expected_title"));
        assertEquals("Text", write.getString("expected_body"));
        assertEquals("My draft", write.getString("body"));
    }

    @Test
    public void metadataPatchKeepsTextAndOtherServerChanges() throws Exception {
        JSONObject node = new JSONObject("{title:'X',body:'Body',status:'open',importance:'p2',tags:['type:note','branch:sea']}");
        EditorBuffer buffer = new EditorBuffer("N-0001", true, node);
        assertFalse(buffer.dirty());
        buffer.fields.put("status", "active");
        buffer.fields.put("end_at", "2027-01-01");
        assertEquals("active", buffer.patch().getString("status"));
        assertFalse(buffer.patch().has("tags"));
        assertFalse(buffer.patch().has("title"));
        assertFalse(buffer.metadataConflict(new JSONObject(node.toString()).put("importance", "p1")));
        assertTrue(buffer.metadataConflict(new JSONObject(node.toString()).put("status", "done")));
        buffer.fields.put("tags", "branch:sea, stage:work");
        assertEquals(2, buffer.patch().getJSONArray("tags").length());
        buffer.saved(new JSONObject(), "X", "Body");
        assertFalse(buffer.dirty());
        buffer.fields.put("end_at", "");
        assertTrue(buffer.patch().isNull("end_at"));
    }

    @Test
    public void outputKeepsCustomChannelAndSurfacesExternalRiskOnCompletedOutreach()
            throws Exception {
        JSONObject node =
                new JSONObject(
                        "{type:'outreach',status:'done',tags:['risk:external','channel:seminar']}");
        assertEquals("seminar", OutputCatalog.tag(node, "channel", "other"));
        assertTrue(OutputCatalog.pending(node));
        node.put("type", "milestone");
        assertFalse(OutputCatalog.pending(node));
    }
}
