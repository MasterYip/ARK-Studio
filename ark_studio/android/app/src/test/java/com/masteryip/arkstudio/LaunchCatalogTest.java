/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;
import java.util.Arrays;
import java.util.List;
import java.util.Map;
import java.util.stream.Collectors;
import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class LaunchCatalogTest {
    @Test public void listsManagedNonMainWorktreesAndMarksOccupiedOnes() throws Exception {
        JSONArray rows=new JSONArray();
        rows.put(new JSONObject().put("path","head").put("managed",true).put("main",true));
        rows.put(new JSONObject().put("path","unmanaged"));
        rows.put(new JSONObject().put("path","available").put("managed",true).put("clean",true));
        rows.put(new JSONObject().put("path","busy").put("managed",true).put("active_count",1));
        List<LaunchCatalog.Option> picks=LaunchCatalog.worktrees(new JSONObject().put("worktrees",rows),"Private","%d busy","%d changed");
        assertEquals(Arrays.asList("","available","busy"),picks.stream().map(r->r.id).collect(Collectors.toList()));
        assertTrue(picks.get(1).enabled);
        assertFalse(picks.get(2).enabled);
    }

    @Test public void accountReadinessAndRelayModelCatalogAreHonored() throws Exception {
        JSONObject relay=new JSONObject().put("id","account-A").put("ready",true)
                .put("models",new JSONObject().put("replace",true)
                        .put("listed",new JSONArray().put(new JSONObject().put("id","relay-only")))
                        .put("extra",new JSONArray().put("manual").put("relay-only")));
        JSONObject preset=new JSONObject().put("models",new JSONArray().put("server-model"))
                .put("account_options",new JSONArray().put(relay).put(new JSONObject().put("id","account-B").put("ready",false)));
        List<LaunchCatalog.Option> accounts=LaunchCatalog.accounts(preset,"Server","Unavailable");
        assertEquals("server",accounts.get(0).id);
        assertTrue(accounts.get(1).enabled);
        assertFalse(accounts.get(2).enabled);
        assertEquals(Arrays.asList("relay-only","manual"),LaunchCatalog.models(preset,relay).stream().map(r->r.id).collect(Collectors.toList()));
        assertEquals("server-model",LaunchCatalog.models(preset,new JSONObject()).get(0).id);
        assertTrue(LaunchCatalog.accounts(new JSONObject(),"Server","Unavailable").isEmpty());
    }

    @Test public void pinnedPromptsDefaultsTaskRequirementAndSubstitutionsMatchWeb() throws Exception {
        JSONObject builtin=new JSONObject().put("id","continue").put("unit",true)
                .put("en",new JSONObject().put("title","Continue").put("text","Use {{unit}}, keep literal {user}."));
        JSONObject custom=new JSONObject().put("id","my-start").put("title","Brief").put("body","{user} • {project} • {unit}");
        JSONObject library=new JSONObject().put("personal",new JSONArray().put(custom)).put("pins",new JSONArray().put("my-start"));
        Map<String,LaunchCatalog.Start> options=LaunchCatalog.starts(new JSONObject().put("entries",new JSONArray().put(builtin)),library,"en","Free");
        assertEquals(Arrays.asList("my-start","continue","free"),new java.util.ArrayList<>(options.keySet()));
        assertTrue(options.get("my-start").needsUnit);
        assertEquals("continue",LaunchCatalog.initialStart(options,"","T-2","my-start"));
        assertEquals("my-start",LaunchCatalog.initialStart(options,"","","my-start"));
        assertEquals("Use T-2, keep literal {user}.",LaunchCatalog.startBody(options.get("continue"),"prj","Lab","test","T-2").getString("text"));
        assertEquals("TASK (Brief):\ntest • Lab (prj) • T-2",LaunchCatalog.startBody(options.get("my-start"),"prj","Lab","test","T-2").getString("text"));
        assertEquals(1,LaunchCatalog.startBody(options.get("free"),"prj","Lab","test","").length());
    }
}
