/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * Pure JSON contract helpers for Android Settings parity with Go server & Web UI (T-0593 Batch A).
 * Kept free of Android framework dependencies so every contract can be verified in JVM unit tests.
 */
final class SettingsContractHelpers {
    static final String DEFAULT_ASSISTANT_BASE_URL = "https://tokenhub.tencentmaas.com/v1";
    static final String DEFAULT_ASSISTANT_MODEL = "deepseek-v4.1-flash-1017";
    static final String DEFAULT_ASSISTANT_EFFORT = "high";

    private static final String[] EDITOR_SWITCH_KEYS = {
        "view_first", "auto_reveal", "sync_scroll"
    };

    private SettingsContractHelpers() {}

    // ------------------------------------------------------------- 1. Invite signup policy

    static boolean parseInviteSignupEnabled(JSONObject resp) {
        if (resp == null) return false;
        JSONObject settings = resp.optJSONObject("settings");
        if (settings != null && settings.has("signup_enabled")) {
            return settings.optBoolean("signup_enabled", false);
        }
        return resp.optBoolean("signup_enabled", false);
    }

    static JSONObject buildInviteSignupBody(boolean signupEnabled) throws JSONException {
        return new JSONObject().put("signup_enabled", signupEnabled);
    }

    // ------------------------------------------------------------- 2. Project storage display

    static final class StorageSummary {
        final String defaultPath;
        final String configuredPath;
        final String builtinPath;
        final boolean fallback;
        final long freeBytes;
        final List<JSONObject> folders;

        StorageSummary(
                String defaultPath,
                String configuredPath,
                String builtinPath,
                boolean fallback,
                long freeBytes,
                List<JSONObject> folders) {
            this.defaultPath = defaultPath;
            this.configuredPath = configuredPath;
            this.builtinPath = builtinPath;
            this.fallback = fallback;
            this.freeBytes = freeBytes;
            this.folders = folders;
        }
    }

    static JSONObject unwrapStorage(JSONObject resp) {
        if (resp == null) return null;
        JSONObject inner = resp.optJSONObject("storage");
        return inner != null ? inner : resp;
    }

    static StorageSummary parseStorage(JSONObject resp) {
        JSONObject storage = unwrapStorage(resp);
        if (storage == null) return null;
        String builtin = nonEmpty(storage.optString("builtin", ""));
        String configured = nonEmpty(storage.optString("configured", ""));
        String def = firstNonEmpty(
                storage.optString("default", ""),
                builtin,
                storage.optString("projects_root", ""),
                storage.optString("root", ""));
        boolean fallback = storage.optBoolean("fallback", false);
        long freeBytes = -1L;
        if (storage.has("free_bytes") && !storage.isNull("free_bytes")) {
            freeBytes = storage.optLong("free_bytes", -1L);
        }
        List<JSONObject> folders = new ArrayList<>();
        JSONArray arr = storage.optJSONArray("folders");
        for (int i = 0; arr != null && i < arr.length(); i++) {
            JSONObject item = arr.optJSONObject(i);
            if (item != null) folders.add(item);
        }
        return new StorageSummary(def, configured, builtin, fallback, freeBytes, folders);
    }

    // ------------------------------------------------------------- 3. Worktree management

    static boolean isMainWorktree(JSONObject tree) {
        return tree != null && tree.optBoolean("main", false);
    }

    static boolean isRemovableWorktree(JSONObject tree) {
        return tree != null && !isMainWorktree(tree) && tree.optBoolean("managed", true);
    }

    static String worktreeBranchName(JSONObject tree) {
        if (tree == null) return "";
        return firstNonEmpty(
                tree.optString("branch", ""),
                tree.optString("main_branch", ""),
                tree.optString("name", ""),
                tree.optString("head", ""));
    }

    static String worktreeDisplayLabel(JSONObject tree) {
        String name = worktreeBranchName(tree);
        return isMainWorktree(tree) ? (name.isEmpty() ? "(main)" : name + " (main)") : name;
    }

    static JSONObject buildWorktreeRemoveBody(String path) throws JSONException {
        return new JSONObject().put("path", path == null ? "" : path).put("confirm", true);
    }

    // ------------------------------------------------------------- 4. Setup resource preservation

    /**
     * Builds the {@code resource} payload for {@code POST /api/skills/setup/resource}. When
     * editing an existing resource, clones it first so {@code details} and any extension fields
     * are preserved intact.
     */
    static JSONObject buildSetupResourcePayload(
            JSONObject existing,
            String id,
            String kind,
            String name,
            String purpose,
            String pathOrRef)
            throws JSONException {
        JSONObject res =
                existing != null ? new JSONObject(existing.toString()) : new JSONObject();
        res.put("id", id == null ? "" : id);
        res.put("kind", kind == null ? "" : kind);
        res.put("name", name == null ? "" : name);
        res.put("purpose", purpose == null ? "" : purpose);
        String trimmedPath = nonEmpty(pathOrRef);
        if (!trimmedPath.isEmpty()) {
            res.put("path_or_ref", trimmedPath);
        }
        return res;
    }

    // ------------------------------------------------------------- 5. Editor prefs sync (/api/me)

    /**
     * Builds the {@code PATCH /api/me} payload for {@code prefs.editor}, preserving existing valid
     * editor switch keys (such as {@code sync_scroll}) so replacing {@code prefs.editor} on the
     * server never drops switches set on another device.
     */
    static JSONObject buildEditorPrefsPatch(
            JSONObject existingEditorPrefs,
            String changedKey,
            boolean changedValue,
            boolean currentViewFirst,
            boolean currentAutoReveal)
            throws JSONException {
        JSONObject editor = new JSONObject();
        if (existingEditorPrefs != null) {
            for (String key : EDITOR_SWITCH_KEYS) {
                if (existingEditorPrefs.has(key)) {
                    Object raw = existingEditorPrefs.opt(key);
                    if (raw instanceof Boolean) {
                        editor.put(key, (Boolean) raw);
                    }
                }
            }
        }
        editor.put("view_first", currentViewFirst);
        editor.put("auto_reveal", currentAutoReveal);
        if (isValidEditorSwitch(changedKey)) {
            editor.put(changedKey, changedValue);
        }
        return new JSONObject().put("prefs", new JSONObject().put("editor", editor));
    }

    private static boolean isValidEditorSwitch(String key) {
        for (String valid : EDITOR_SWITCH_KEYS) {
            if (valid.equals(key)) return true;
        }
        return false;
    }

    // ------------------------------------------------------------- 6. Personal assistant inheritance

    static final class AssistantFieldState {
        final String ownValue;
        final String inheritedValue;
        final String inheritedSource;

        AssistantFieldState(String ownValue, String inheritedValue, String inheritedSource) {
            this.ownValue = ownValue;
            this.inheritedValue = inheritedValue;
            this.inheritedSource = inheritedSource;
        }
    }

    static final class PersonalAssistantState {
        final AssistantFieldState baseUrl;
        final AssistantFieldState model;
        final AssistantFieldState reasoningEffort;
        final boolean ownHasKey;
        final String ownKeyHint;
        final boolean inheritedHasKey;
        final String inheritedKeySource;
        final String inheritedKeyHint;

        PersonalAssistantState(
                AssistantFieldState baseUrl,
                AssistantFieldState model,
                AssistantFieldState reasoningEffort,
                boolean ownHasKey,
                String ownKeyHint,
                boolean inheritedHasKey,
                String inheritedKeySource,
                String inheritedKeyHint) {
            this.baseUrl = baseUrl;
            this.model = model;
            this.reasoningEffort = reasoningEffort;
            this.ownHasKey = ownHasKey;
            this.ownKeyHint = ownKeyHint;
            this.inheritedHasKey = inheritedHasKey;
            this.inheritedKeySource = inheritedKeySource;
            this.inheritedKeyHint = inheritedKeyHint;
        }
    }

    static PersonalAssistantState parsePersonalAssistant(JSONObject payload) {
        JSONObject root = payload == null ? new JSONObject() : payload;
        JSONObject personal = root.optJSONObject("personal");
        JSONObject ownValues =
                personal != null && personal.optJSONObject("values") != null
                        ? personal.optJSONObject("values")
                        : personal;
        JSONObject cfg = root.optJSONObject("config");
        JSONObject effective = root.optJSONObject("effective");
        JSONObject projSettings =
                effective == null ? null : effective.optJSONObject("project_settings");
        JSONObject projectAssistant =
                projSettings == null ? null : projSettings.optJSONObject("assistant");

        AssistantFieldState baseUrl =
                resolveAssistantField(
                        "base_url", DEFAULT_ASSISTANT_BASE_URL, ownValues, projectAssistant, cfg);
        AssistantFieldState model =
                resolveAssistantField(
                        "model", DEFAULT_ASSISTANT_MODEL, ownValues, projectAssistant, cfg);
        AssistantFieldState effort =
                resolveAssistantField(
                        "reasoning_effort",
                        DEFAULT_ASSISTANT_EFFORT,
                        ownValues,
                        projectAssistant,
                        cfg);

        boolean ownHasKey = personal != null && personal.optBoolean("has_key", false);
        String ownKeyHint = personal == null ? "" : nonEmpty(personal.optString("key_hint", ""));

        JSONObject sources = cfg == null ? null : cfg.optJSONObject("sources");
        String effKeySource =
                sources != null
                        ? nonEmpty(sources.optString("api_key", ""))
                        : (cfg == null ? "" : nonEmpty(cfg.optString("source", "")));
        boolean effHasKey = cfg != null && cfg.optBoolean("has_key", false);
        String effKeyHint = cfg == null ? "" : nonEmpty(cfg.optString("key_hint", ""));
        boolean inheritedHasKey =
                !ownHasKey
                        && effHasKey
                        && ("project".equals(effKeySource) || "global".equals(effKeySource));
        String inheritedKeySource = inheritedHasKey ? effKeySource : "none";
        String inheritedKeyHint = inheritedHasKey ? effKeyHint : "";

        return new PersonalAssistantState(
                baseUrl,
                model,
                effort,
                ownHasKey,
                ownKeyHint,
                inheritedHasKey,
                inheritedKeySource,
                inheritedKeyHint);
    }

    private static AssistantFieldState resolveAssistantField(
            String field,
            String fallbackDefault,
            JSONObject ownValues,
            JSONObject projectAssistant,
            JSONObject cfg) {
        String ownValue = ownValues == null ? "" : nonEmpty(ownValues.optString(field, ""));
        String projVal =
                projectAssistant == null ? "" : nonEmpty(projectAssistant.optString(field, ""));
        if (!projVal.isEmpty()) {
            return new AssistantFieldState(ownValue, projVal, "project");
        }
        JSONObject sources = cfg == null ? null : cfg.optJSONObject("sources");
        String cfgSrc = sources == null ? "" : nonEmpty(sources.optString(field, ""));
        String cfgVal = cfg == null ? "" : nonEmpty(cfg.optString(field, ""));
        if (!cfgVal.isEmpty()
                && ("project".equals(cfgSrc)
                        || "global".equals(cfgSrc)
                        || "default".equals(cfgSrc))) {
            return new AssistantFieldState(ownValue, cfgVal, cfgSrc);
        }
        if (ownValue.isEmpty() && !cfgVal.isEmpty()) {
            return new AssistantFieldState(
                    ownValue, cfgVal, cfgSrc.isEmpty() ? "global" : cfgSrc);
        }
        return new AssistantFieldState(ownValue, fallbackDefault, "default");
    }

    static JSONObject buildPersonalAssistantSaveBody(
            String baseUrl, String model, String reasoningEffort, String apiKey)
            throws JSONException {
        JSONObject body =
                new JSONObject()
                        .put("base_url", nonEmpty(baseUrl))
                        .put("model", nonEmpty(model))
                        .put("reasoning_effort", nonEmpty(reasoningEffort));
        String key = nonEmpty(apiKey);
        if (!key.isEmpty()) {
            body.put("api_key", key);
        }
        return body;
    }

    // ------------------------------------------------------------- 7. Terminal account & member count

    static final class TerminalAccountState {
        final String account;
        final String status;
        final boolean supported;
        final boolean terminalEnabled;
        final boolean signinAvailable;
        final String signinUnavailable;
        final long lockedSeconds;

        TerminalAccountState(
                String account,
                String status,
                boolean supported,
                boolean terminalEnabled,
                boolean signinAvailable,
                String signinUnavailable,
                long lockedSeconds) {
            this.account = account;
            this.status = status;
            this.supported = supported;
            this.terminalEnabled = terminalEnabled;
            this.signinAvailable = signinAvailable;
            this.signinUnavailable = signinUnavailable;
            this.lockedSeconds = lockedSeconds;
        }

        /** {@code "none"}, {@code "pending"}, or {@code "linked"}. */
        String statusKind() {
            if (account.isEmpty()) return "none";
            if ("pending".equals(status)) return "pending";
            return "linked";
        }
    }

    static TerminalAccountState parseTerminalAccount(JSONObject resp) {
        if (resp == null) return null;
        JSONObject ta = resp.optJSONObject("terminal_account");
        if (ta == null) ta = resp;
        return new TerminalAccountState(
                nonEmpty(ta.optString("account", "")),
                nonEmpty(ta.optString("status", "")),
                ta.optBoolean("supported", true),
                ta.optBoolean("terminal_enabled", true),
                ta.optBoolean("signin_available", true),
                nonEmpty(ta.optString("signin_unavailable", "")),
                ta.optLong("locked_seconds", 0L));
    }

    static JSONObject buildTerminalAccountBody(String account) throws JSONException {
        return new JSONObject().put("account", nonEmpty(account));
    }

    /**
     * Computes a project's member count as {@code grants.length() + team_grants.length()}
     * (matching {@code web/js/projects-list-model.js}), falling back to {@code members_count} /
     * {@code member_count} when grant arrays are absent. Returns {@code -1} when hidden.
     */
    static int projectMemberCount(JSONObject project) {
        if (project == null) return -1;
        JSONArray grants = project.optJSONArray("grants");
        JSONArray teamGrants = project.optJSONArray("team_grants");
        if (grants != null || teamGrants != null) {
            return (grants == null ? 0 : grants.length())
                    + (teamGrants == null ? 0 : teamGrants.length());
        }
        return project.optInt("members_count", project.optInt("member_count", -1));
    }

    private static String nonEmpty(String s) {
        return s == null ? "" : s.trim();
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            String trimmed = nonEmpty(v);
            if (!trimmed.isEmpty()) return trimmed;
        }
        return "";
    }
}
