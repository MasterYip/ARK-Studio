/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;
import static org.junit.Assert.*;

public class NeedsLinesTest {
    @Test public void multiLineUsesPriorityBeforeGroupingAndCountsOnceThroughAncestors() throws Exception {
        JSONArray rows = new JSONArray()
                .put(new JSONObject("{uid:'D-1',branches:['general','graphics/physics'],updated_at:'2026-07-21'}"))
                .put(new JSONObject("{uid:'T-2',branches:['general'],updated_at:'2026-07-22'}"))
                .put(new JSONObject("{uid:'T-3',tags:['branch:graphics/style']}"))
                .put(new JSONObject("{uid:'D-4'}"));
        NeedsLines tree = new NeedsLines(rows, new JSONArray("[{name:'graphics/physics',status:'stalled'}]"));
        assertEquals(2,tree.roots.size());
        NeedsLines.Line graphics=tree.roots.get(0);
        assertEquals("graphics",graphics.path);
        assertEquals("stalled",graphics.status);
        assertEquals(2,graphics.total);
        assertEquals("D-1",graphics.children.get(0).items.getJSONObject(0).getString("uid"));
        assertEquals(1,tree.roots.get(1).total);
        assertEquals(1,tree.loose.total);
        assertEquals(2,NeedsLines.names(rows.getJSONObject(0)).size());
    }

    @Test public void newestWinsWhenMetadataIsUnavailableAndEmptyBranchesAreAuthoritative() throws Exception {
        JSONArray rows=new JSONArray("[{uid:'A',branches:['z','a'],updated_at:'1'},{uid:'B',branches:['z'],updated_at:'2'},{uid:'C',branches:[],tags:['branch:z']}]");
        NeedsLines tree=new NeedsLines(rows,null);
        assertEquals(1,tree.roots.size());
        assertEquals("z",tree.roots.get(0).path);
        assertEquals(2,tree.roots.get(0).total);
        assertEquals(1,tree.loose.total);
    }
}
