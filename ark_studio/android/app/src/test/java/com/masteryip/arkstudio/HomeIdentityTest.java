/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.platform.HomePreview;
import org.json.JSONObject;
import org.junit.Test;

public class HomeIdentityTest {
    private AccountSession session() {
        return new AccountSession("https://qa.example", "device-a", "user", "full", "p1", "One", "password", 1)
                .withProject("p1", "One", "full", "owner");
    }

    private JSONObject accepted() throws Exception {
        return new JSONObject().put("authenticated", true).put("user", "user").put("permission", "full")
                .put("access", "owner").put("project", new JSONObject().put("id", "p1").put("name", "One"));
    }

    @Test public void signedOutOrUnboundStatusCannotAuthorizeStoredContent() throws Exception {
        for (JSONObject rejected : new JSONObject[]{new JSONObject().put("authenticated", false),
                accepted().put("project", JSONObject.NULL), accepted().put("permission", "unknown"),
                accepted().put("user", JSONObject.NULL)}) {
            try { HomePreview.verified(session(), rejected); fail("Rejected identity was accepted"); }
            catch (ApiException e) { assertTrue(e.getStatus() == 401 || e.getStatus() == 403); }
        }
    }

    @Test public void userProjectDeviceAndBothPermissionChangesSeparatePreviews() throws Exception {
        AccountSession a = session();
        assertTrue(HomePreview.sameScope(a, HomePreview.verified(a, accepted())));
        for (JSONObject changed : new JSONObject[]{accepted().put("user","someone"),
                accepted().put("access","write"), accepted().put("permission","read_only"),
                accepted().put("project",new JSONObject().put("id", "p2").put("name","Two"))})
            assertFalse(HomePreview.sameScope(a, HomePreview.verified(a, changed)));
        assertFalse(HomePreview.sameScope(a, new AccountSession(a.serverUrl,"other-device",a.user,
                a.permission,a.projectId,a.projectName,a.source,a.signedInAt).withProject("p1","One","full","owner")));
    }

    @Test public void localPairingCanKeepAnAnonymousVerifiedIdentity() throws Exception {
        AccountSession local = new AccountSession("https://qa.example", "local-device", "", "full",
                "p1", "One", "qr", 1);
        JSONObject status = accepted().put("user", JSONObject.NULL).put("access", JSONObject.NULL);
        assertTrue(HomePreview.sameScope(local, HomePreview.verified(local, status)));
    }

    @Test public void unchangedCountersKeepCardsWhileNewActivityOrRenderingInputsChangeThem() throws Exception {
        JSONObject boot = new JSONObject().put("activity", "first"), dashboard = new JSONObject().put("generated_ms", 10);
        String signature = HomePage.signature(boot, null, dashboard, null, 2);
        assertEquals(signature, HomePage.signature(boot, null, dashboard.put("generated_ms", 25), null, 2));
        assertNotEquals(signature, HomePage.signature(boot, null, dashboard.put("kpis", "new totals"), null, 2));
        assertNotEquals(signature, HomePage.signature(boot.put("activity","second"), null, null, null, 2));
    }
}
