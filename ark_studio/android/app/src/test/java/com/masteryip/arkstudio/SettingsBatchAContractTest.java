/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.data.AccountSession;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

/**
 * JVM unit tests covering all 8 T-0593 Batch A Android Settings backend contracts, JSON models,
 * and T-0571 fine-grained capability resolution.
 */
public class SettingsBatchAContractTest {

    // ------------------------------------------------------------- 1. Invite signup toggle

    @Test
    public void inviteSignupReadsNestedSettingsAndPostsSignupEnabled() throws Exception {
        JSONObject resp =
                new JSONObject()
                        .put("ok", true)
                        .put(
                                "settings",
                                new JSONObject()
                                        .put("signup_enabled", true)
                                        .put("updated_at", "2026-12-12T00:00:00Z"));
        assertTrue(SettingsContractHelpers.parseInviteSignupEnabled(resp));

        JSONObject disabled =
                new JSONObject()
                        .put("ok", true)
                        .put("settings", new JSONObject().put("signup_enabled", false));
        assertFalse(SettingsContractHelpers.parseInviteSignupEnabled(disabled));

        // Legacy wrong key must not silently read true.
        JSONObject legacyOnly = new JSONObject().put("allow_invite_signup", true);
        assertFalse(SettingsContractHelpers.parseInviteSignupEnabled(legacyOnly));
        assertFalse(SettingsContractHelpers.parseInviteSignupEnabled(null));

        JSONObject bodyTrue = SettingsContractHelpers.buildInviteSignupBody(true);
        assertTrue(bodyTrue.getBoolean("signup_enabled"));
        assertFalse(bodyTrue.has("allow_invite_signup"));

        JSONObject bodyFalse = SettingsContractHelpers.buildInviteSignupBody(false);
        assertFalse(bodyFalse.getBoolean("signup_enabled"));
        assertFalse(bodyFalse.has("allow_invite_signup"));
    }

    // ------------------------------------------------------------- 2. Project storage display

    @Test
    public void projectStorageUnwrapsOuterStorageObject() throws Exception {
        JSONObject folderA =
                new JSONObject()
                        .put("path", "/srv/ark/projects")
                        .put("builtin", true)
                        .put("default", false)
                        .put("projects", 3);
        JSONObject folderB =
                new JSONObject()
                        .put("path", "/srv/custom-projects")
                        .put("builtin", false)
                        .put("default", true)
                        .put("projects", 7);
        JSONObject resp =
                new JSONObject()
                        .put("ok", true)
                        .put(
                                "storage",
                                new JSONObject()
                                        .put("default", "/srv/custom-projects")
                                        .put("configured", "/srv/custom-projects")
                                        .put("builtin", "/srv/ark/projects")
                                        .put("fallback", false)
                                        .put("free_bytes", 1024L * 1024L * 512L)
                                        .put(
                                                "folders",
                                                new JSONArray().put(folderA).put(folderB)));

        SettingsContractHelpers.StorageSummary summary = SettingsContractHelpers.parseStorage(resp);
        assertNotNull(summary);
        assertEquals("/srv/custom-projects", summary.defaultPath);
        assertEquals("/srv/custom-projects", summary.configuredPath);
        assertEquals("/srv/ark/projects", summary.builtinPath);
        assertFalse(summary.fallback);
        assertEquals(1024L * 1024L * 512L, summary.freeBytes);
        assertEquals(2, summary.folders.size());
        assertEquals("/srv/custom-projects", summary.folders.get(1).getString("path"));

        // Flat / legacy fallback still works when outer "storage" wrapper is absent.
        JSONObject flat =
                new JSONObject()
                        .put("builtin", "/srv/builtin")
                        .put("fallback", true)
                        .put("free_bytes", JSONObject.NULL);
        SettingsContractHelpers.StorageSummary flatSummary =
                SettingsContractHelpers.parseStorage(flat);
        assertNotNull(flatSummary);
        assertEquals("/srv/builtin", flatSummary.defaultPath);
        assertTrue(flatSummary.fallback);
        assertEquals(-1L, flatSummary.freeBytes);
        assertNull(SettingsContractHelpers.parseStorage(null));
    }

    // ------------------------------------------------------------- 3. Worktree management

    @Test
    public void worktreeDetectsMainKeyAndIncludesConfirmOnRemove() throws Exception {
        JSONObject mainTree =
                new JSONObject()
                        .put("path", "/repo")
                        .put("name", "repo")
                        .put("branch", "")
                        .put("main_branch", "main")
                        .put("head", "abc1234")
                        .put("main", true)
                        .put("managed", false);
        assertTrue(SettingsContractHelpers.isMainWorktree(mainTree));
        assertFalse(SettingsContractHelpers.isRemovableWorktree(mainTree));
        assertEquals("main", SettingsContractHelpers.worktreeBranchName(mainTree));
        assertEquals("main (main)", SettingsContractHelpers.worktreeDisplayLabel(mainTree));

        JSONObject managedTree =
                new JSONObject()
                        .put("path", "/repo/.worktrees/T-0593")
                        .put("branch", "feat/T-0593")
                        .put("main", false)
                        .put("managed", true);
        assertFalse(SettingsContractHelpers.isMainWorktree(managedTree));
        assertTrue(SettingsContractHelpers.isRemovableWorktree(managedTree));
        assertEquals("feat/T-0593", SettingsContractHelpers.worktreeDisplayLabel(managedTree));

        // Unmanaged non-main worktree is not removable via managed remove endpoint.
        JSONObject unmanagedTree =
                new JSONObject()
                        .put("path", "/other/tree")
                        .put("branch", "external")
                        .put("main", false)
                        .put("managed", false);
        assertFalse(SettingsContractHelpers.isRemovableWorktree(unmanagedTree));

        // Legacy is_main does not substitute for main.
        JSONObject legacyKeyOnly = new JSONObject().put("is_main", true).put("main", false);
        assertFalse(SettingsContractHelpers.isMainWorktree(legacyKeyOnly));

        JSONObject removeBody =
                SettingsContractHelpers.buildWorktreeRemoveBody("/repo/.worktrees/T-0593");
        assertEquals("/repo/.worktrees/T-0593", removeBody.getString("path"));
        assertTrue(removeBody.getBoolean("confirm"));
    }

    // ------------------------------------------------------------- 4. Setup resource details

    @Test
    public void editingSetupResourceClonesExistingAndPreservesDetails() throws Exception {
        JSONObject details =
                new JSONObject()
                        .put("branch", "main")
                        .put("remote", "origin")
                        .put("gpu_count", 4);
        JSONObject existing =
                new JSONObject()
                        .put("id", "main-repo")
                        .put("kind", "repository")
                        .put("name", "Old Name")
                        .put("purpose", "Old Purpose")
                        .put("details", details)
                        .put("tags", new JSONArray().put("core"))
                        .put("custom_ext", "keep-me");

        JSONObject updated =
                SettingsContractHelpers.buildSetupResourcePayload(
                        existing, "main-repo", "repository", "New Name", "New Purpose", "");

        assertEquals("main-repo", updated.getString("id"));
        assertEquals("New Name", updated.getString("name"));
        assertEquals("New Purpose", updated.getString("purpose"));
        assertEquals("origin", updated.getJSONObject("details").getString("remote"));
        assertEquals(4, updated.getJSONObject("details").getInt("gpu_count"));
        assertEquals("core", updated.getJSONArray("tags").getString(0));
        assertEquals("keep-me", updated.getString("custom_ext"));
        assertFalse(updated.has("path_or_ref"));
        // Original object must not be mutated in place.
        assertEquals("Old Name", existing.getString("name"));

        // Creating a new resource with a path sets path_or_ref cleanly.
        JSONObject created =
                SettingsContractHelpers.buildSetupResourcePayload(
                        null, "data-dir", "storage", "Dataset", "Training data", "/data/ds");
        assertEquals("/data/ds", created.getString("path_or_ref"));
        assertFalse(created.has("details"));
    }

    // ------------------------------------------------------------- 5. Editor prefs sync

    @Test
    public void editorPrefsPatchPreservesSyncScrollAndDropsUnknownKeys() throws Exception {
        JSONObject existing =
                new JSONObject()
                        .put("view_first", false)
                        .put("auto_reveal", true)
                        .put("sync_scroll", false)
                        .put("unknown_key", "drop-me");

        JSONObject patch =
                SettingsContractHelpers.buildEditorPrefsPatch(
                        existing, "view_first", true, true, true);
        JSONObject editor = patch.getJSONObject("prefs").getJSONObject("editor");
        assertTrue(editor.getBoolean("view_first"));
        assertTrue(editor.getBoolean("auto_reveal"));
        assertFalse(editor.getBoolean("sync_scroll"));
        assertFalse(editor.has("unknown_key"));

        // Toggling auto_reveal next preserves view_first=true and sync_scroll=false.
        JSONObject second =
                SettingsContractHelpers.buildEditorPrefsPatch(
                        editor, "auto_reveal", false, true, false);
        JSONObject editor2 = second.getJSONObject("prefs").getJSONObject("editor");
        assertTrue(editor2.getBoolean("view_first"));
        assertFalse(editor2.getBoolean("auto_reveal"));
        assertFalse(editor2.getBoolean("sync_scroll"));
    }

    // ------------------------------------------------------------- 6. Personal assistant inheritance

    @Test
    public void personalAssistantKeepsInheritedFieldsEmptyAndGatesClearKey() throws Exception {
        JSONObject payload =
                new JSONObject()
                        .put(
                                "config",
                                new JSONObject()
                                        .put("base_url", "https://proj.example/v1")
                                        .put("model", "global-model")
                                        .put("reasoning_effort", "high")
                                        .put("has_key", true)
                                        .put("key_hint", "…9999")
                                        .put(
                                                "sources",
                                                new JSONObject()
                                                        .put("base_url", "project")
                                                        .put("model", "global")
                                                        .put("reasoning_effort", "default")
                                                        .put("api_key", "project")))
                        .put(
                                "personal",
                                new JSONObject()
                                        .put("values", new JSONObject())
                                        .put("has_key", false)
                                        .put("key_hint", ""))
                        .put(
                                "effective",
                                new JSONObject()
                                        .put(
                                                "project_settings",
                                                new JSONObject()
                                                        .put(
                                                                "assistant",
                                                                new JSONObject()
                                                                        .put(
                                                                                "base_url",
                                                                                "https://proj.example/v1"))));

        SettingsContractHelpers.PersonalAssistantState st =
                SettingsContractHelpers.parsePersonalAssistant(payload);
        assertEquals("", st.baseUrl.ownValue);
        assertEquals("https://proj.example/v1", st.baseUrl.inheritedValue);
        assertEquals("project", st.baseUrl.inheritedSource);

        assertEquals("", st.model.ownValue);
        assertEquals("global-model", st.model.inheritedValue);
        assertEquals("global", st.model.inheritedSource);

        assertEquals("", st.reasoningEffort.ownValue);
        assertEquals("high", st.reasoningEffort.inheritedValue);
        assertEquals("default", st.reasoningEffort.inheritedSource);

        assertFalse(st.ownHasKey);
        assertTrue(st.inheritedHasKey);
        assertEquals("project", st.inheritedKeySource);
        assertEquals("…9999", st.inheritedKeyHint);

        // Saving blank fields does not freeze inherited values into personal overrides.
        JSONObject saveBlank =
                SettingsContractHelpers.buildPersonalAssistantSaveBody("", "", "", "");
        assertEquals("", saveBlank.getString("base_url"));
        assertEquals("", saveBlank.getString("model"));
        assertEquals("", saveBlank.getString("reasoning_effort"));
        assertFalse(saveBlank.has("api_key"));

        // Explicit personal override and personal key populate ownValue & show Clear key.
        JSONObject personalSet =
                new JSONObject(payload.toString())
                        .put(
                                "personal",
                                new JSONObject()
                                        .put(
                                                "values",
                                                new JSONObject().put("model", "my-custom-model"))
                                        .put("has_key", true)
                                        .put("key_hint", "…1234"));
        SettingsContractHelpers.PersonalAssistantState stOwn =
                SettingsContractHelpers.parsePersonalAssistant(personalSet);
        assertEquals("", stOwn.baseUrl.ownValue);
        assertEquals("my-custom-model", stOwn.model.ownValue);
        assertTrue(stOwn.ownHasKey);
        assertEquals("…1234", stOwn.ownKeyHint);
    }

    // ------------------------------------------------------------- 7. Terminal account & members

    @Test
    public void terminalAccountParsesStatusAndBuildsLinkUnlinkBodies() throws Exception {
        JSONObject linkedResp =
                new JSONObject()
                        .put("ok", true)
                        .put(
                                "terminal_account",
                                new JSONObject()
                                        .put("account", "alice")
                                        .put("status", "linked")
                                        .put("supported", true)
                                        .put("terminal_enabled", true)
                                        .put("signin_available", true)
                                        .put("locked_seconds", 0));
        SettingsContractHelpers.TerminalAccountState linked =
                SettingsContractHelpers.parseTerminalAccount(linkedResp);
        assertNotNull(linked);
        assertEquals("alice", linked.account);
        assertEquals("linked", linked.statusKind());

        JSONObject pendingResp =
                new JSONObject()
                        .put(
                                "terminal_account",
                                new JSONObject()
                                        .put("account", "shared")
                                        .put("status", "pending")
                                        .put("locked_seconds", 120));
        SettingsContractHelpers.TerminalAccountState pending =
                SettingsContractHelpers.parseTerminalAccount(pendingResp);
        assertEquals("pending", pending.statusKind());
        assertEquals(120L, pending.lockedSeconds);

        JSONObject emptyResp =
                new JSONObject()
                        .put("terminal_account", new JSONObject().put("account", ""));
        assertEquals("none", SettingsContractHelpers.parseTerminalAccount(emptyResp).statusKind());

        assertEquals("bob", SettingsContractHelpers.buildTerminalAccountBody(" bob ").getString("account"));
        assertEquals("", SettingsContractHelpers.buildTerminalAccountBody("").getString("account"));

        // Mobile scope error detection covers MOBILE_SCOPE and MOBILE_*_BLOCKED.
        assertTrue(SettingsUi.isMobileScopeError(new ApiException(403, "MOBILE_SCOPE", "blocked")));
        assertTrue(SettingsUi.isMobileScopeError(new ApiException(403, "MOBILE_ADMIN_BLOCKED", "blocked")));
        assertTrue(SettingsUi.isMobileScopeError(new ApiException(403, "MOBILE_STORAGE_BLOCKED", "blocked")));
        assertFalse(SettingsUi.isMobileScopeError(new ApiException(403, "MOBILE_READ_ONLY", "ro")));
        assertFalse(SettingsUi.isMobileScopeError(new ApiException(400, "TERMINAL_ACCOUNT_LOCAL", "local")));
    }

    @Test
    public void projectMemberCountSumsGrantsAndTeamGrants() throws Exception {
        JSONObject proj =
                new JSONObject()
                        .put("id", "p1")
                        .put(
                                "grants",
                                new JSONArray()
                                        .put(new JSONObject().put("username", "alice"))
                                        .put(new JSONObject().put("username", "bob")))
                        .put(
                                "team_grants",
                                new JSONArray().put(new JSONObject().put("team_id", "t1")));
        assertEquals(3, SettingsContractHelpers.projectMemberCount(proj));

        JSONObject emptyGrants =
                new JSONObject()
                        .put("grants", new JSONArray())
                        .put("team_grants", new JSONArray());
        assertEquals(0, SettingsContractHelpers.projectMemberCount(emptyGrants));

        JSONObject hidden = new JSONObject().put("id", "p2");
        assertEquals(-1, SettingsContractHelpers.projectMemberCount(hidden));
    }

    // ------------------------------------------------------------- 8. T-0571 Capabilities

    @Test
    public void capabilitiesRespectFineGrainedFlagsFallbacksLocalAndReadOnly() throws Exception {
        AccountSession fullWrite =
                new AccountSession("https://ark.test", "arkm_1", "alice", "full", "p1", "P1", "qr", 1L)
                        .withProject("p1", "P1", "full", "write");

        // Custom fine-grained capabilities: write user granted manage_project, denied edit_files.
        JSONObject customBoot =
                new JSONObject()
                        .put(
                                "session",
                                new JSONObject()
                                        .put("local", false)
                                        .put("required", true)
                                        .put("project_permission", "write")
                                        .put(
                                                "project_capabilities",
                                                new JSONObject()
                                                        .put("edit_graph", true)
                                                        .put("edit_files", false)
                                                        .put("run_agents", true)
                                                        .put("use_gpu", false)
                                                        .put("manage_project", true)
                                                        .put("manage_members", false)));
        SettingsCapabilities custom = SettingsCapabilities.fromBootstrap(fullWrite, customBoot);
        assertTrue(custom.canEditGraph());
        assertFalse(custom.canEditFiles());
        assertTrue(custom.canManageProject());
        assertFalse(custom.canManageMembers());
        assertTrue(custom.canRestoreTrash());
        assertFalse(custom.canPermanentDeleteTrash());
        // Archive/delete stay admin-only even when manage_project is true.
        assertFalse(custom.isProjectAdmin());
        assertFalse(custom.canEditProjectLifecycle("p1"));

        // Paired mobile admin with manage_project/manage_members clamped false by server (D-0366).
        JSONObject mobileClampedBoot =
                new JSONObject()
                        .put(
                                "session",
                                new JSONObject()
                                        .put("local", false)
                                        .put("project_permission", "admin")
                                        .put(
                                                "project_capabilities",
                                                new JSONObject()
                                                        .put("edit_graph", true)
                                                        .put("edit_files", true)
                                                        .put("manage_project", false)
                                                        .put("manage_members", false)));
        SettingsCapabilities clamped = SettingsCapabilities.fromBootstrap(fullWrite, mobileClampedBoot);
        assertTrue(clamped.canEditGraph());
        assertTrue(clamped.canPermanentDeleteTrash());
        assertFalse(clamped.canManageProject());
        assertFalse(clamped.canManageMembers());
        assertTrue(clamped.isProjectAdmin());
        assertTrue(clamped.canEditProjectLifecycle("p1"));
        assertFalse(clamped.canEditProjectLifecycle("ark-demo"));

        // Legacy server without project_capabilities falls back to permission rank.
        JSONObject legacyWrite =
                new JSONObject()
                        .put(
                                "session",
                                new JSONObject()
                                        .put("local", false)
                                        .put("project_permission", "write"));
        SettingsCapabilities fallbackWrite =
                SettingsCapabilities.fromBootstrap(fullWrite, legacyWrite);
        assertTrue(fallbackWrite.canEditGraph());
        assertTrue(fallbackWrite.canEditFiles());
        assertTrue(fallbackWrite.canPermanentDeleteTrash());
        assertFalse(fallbackWrite.canManageProject());
        assertFalse(fallbackWrite.canManageMembers());

        // Single-user / local no-auth server grants all capabilities.
        JSONObject localBoot =
                new JSONObject()
                        .put("session", new JSONObject().put("local", true).put("required", false));
        SettingsCapabilities localCaps = SettingsCapabilities.fromBootstrap(fullWrite, localBoot);
        assertTrue(localCaps.canManageProject());
        assertTrue(localCaps.canManageMembers());
        assertTrue(localCaps.canEditGraph());
        assertTrue(localCaps.canPermanentDeleteTrash());
        assertTrue(localCaps.canEditProjectLifecycle("p1"));

        // Read-only paired device blocks all mutations even on local/admin sessions.
        AccountSession readOnlyDev =
                new AccountSession("https://ark.test", "arkm_2", "alice", "read_only", "p1", "P1", "qr", 1L)
                        .withProject("p1", "P1", "read_only", "admin");
        SettingsCapabilities roCaps = SettingsCapabilities.fromBootstrap(readOnlyDev, localBoot);
        assertTrue(roCaps.isDeviceReadOnly());
        assertFalse(roCaps.canEditGraph());
        assertFalse(roCaps.canManageProject());
        assertFalse(roCaps.canManageMembers());
        assertFalse(roCaps.isProjectAdmin());

        // Project response capabilities override/merge cleanly.
        JSONObject projResp =
                new JSONObject()
                        .put(
                                "capabilities",
                                new JSONObject().put("manage_project", true).put("edit_graph", false));
        SettingsCapabilities merged =
                SettingsCapabilities.fromProjectResponse(fallbackWrite, fullWrite, projResp);
        assertTrue(merged.canManageProject());
        assertFalse(merged.canEditGraph());
    }
}
