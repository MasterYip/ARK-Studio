/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.json.*;
import org.junit.Test;

import java.util.*;

public class InboxDraftTest {
    @Test
    public void acceptPreservesOtherProjectAndExistingSessionUnlessUserEditsThem()
            throws Exception {
        JSONObject item =
                new JSONObject(
                        "{title:'Original',kind:'idea',project:'A',proposal:{project:'B',title:'Plan',session:'s1',agent:'mine',parent:'T-0010'}}");
        Map<String, String> base = InboxDraft.baseline(item);
        assertEquals("B", base.get("project"));
        assertEquals(0, InboxDraft.changes(base, base).length());
        Map<String, String> edited = new LinkedHashMap<>(base);
        edited.put("title", "Updated ");
        edited.put("session", "");
        JSONObject patch = InboxDraft.changes(base, edited);
        assertEquals(2, patch.length());
        assertEquals("", patch.getString("session"));
        assertEquals("Updated", patch.getString("title"));
    }

    @Test
    public void filedDestinationAndMessageSourceAreFilterable() throws Exception {
        JSONObject item =
                new JSONObject("{kind:'event',filed_project:'B',sender:'Pat',source:'chat'}");
        assertEquals("milestone", InboxDraft.baseline(item).get("type"));
        assertTrue(InboxDraft.matches(item, "B", "chat", "pat"));
        assertFalse(InboxDraft.matches(item, "A", "chat", "pat"));
    }

    @Test
    public void replacementIncludesOnlySelectedFilesWithPreviewedHash() throws Exception {
        List<JSONObject> files =
                Arrays.asList(
                        new JSONObject("{path:'a',hash:'old'}"),
                        new JSONObject("{path:'b',hash:'222'}"),
                        new JSONObject("{path:'c'}"));
        JSONArray keys = EditorReplace.guardedFiles(files, new HashSet<>(Arrays.asList("a", "c")));
        assertEquals(1, keys.length());
        assertEquals("old", keys.getJSONObject(0).getString("hash"));
    }
}
