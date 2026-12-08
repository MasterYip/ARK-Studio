/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.InputType;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Project -> Agents (both "Project" and "Just me" views): Project agents, Model accounts,
 * interactive Agent rules (project & personal), Project/Personal assistant, Skills, Worktrees.
 */
final class SettingsAgentSections {
    private static final String[] PROVIDERS = {
        "dsh", "claude", "codex", "opencode", "cursor", "gemini", "antigravity"
    };

    private final WorkspaceSettingsActivity a;

    SettingsAgentSections(WorkspaceSettingsActivity activity) {
        this.a = activity;
    }

    // ------------------------------------------------------------- Unified Agents Tab

    void renderAgentsTab(String view) {
        boolean mine = "mine".equals(view);
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    try {
                        bundle.put("rules", a.api.get("/api/agent-rules"));
                    } catch (Exception e) {
                        bundle.put("rules_error", e.getMessage());
                    }
                    if (!mine) {
                        try {
                            bundle.put("settings", a.api.get("/api/project/settings"));
                        } catch (Exception ignored) {
                        }
                        try {
                            bundle.put("model_accounts", a.api.get("/api/project/model-accounts"));
                        } catch (Exception ignored) {
                        }
                        try {
                            bundle.put("skills", a.api.get("/api/skills"));
                        } catch (Exception ignored) {
                        }
                        try {
                            bundle.put("worktrees", a.api.get("/api/worktrees"));
                        } catch (Exception ignored) {
                        }
                    } else {
                        try {
                            bundle.put("personal_assistant", a.api.get("/api/assistant/config"));
                        } catch (ApiException e) {
                            bundle.put(
                                    "pa_mobile_scope", SettingsUi.isMobileScopeError(e));
                            bundle.put("pa_error", e.getMessage());
                        } catch (Exception e) {
                            bundle.put("pa_error", e.getMessage());
                        }
                        try {
                            bundle.put(
                                    "personal_agents",
                                    a.api.get("/api/personal/settings?scope=agents"));
                        } catch (ApiException e) {
                            bundle.put(
                                    "pagents_mobile_scope", SettingsUi.isMobileScopeError(e));
                            bundle.put("pagents_error", e.getMessage());
                        } catch (Exception e) {
                            bundle.put("pagents_error", e.getMessage());
                        }
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    // Project / Just me view switcher
                    LinearLayout viewSwitch = Ui.row(a);
                    viewSwitch.setPadding(0, 0, 0, Ui.dp(a, 8));
                    Button projBtn =
                            Ui.segment(a, a.getString(R.string.setp_agents_view_project), !mine);
                    Button mineBtn =
                            Ui.segment(a, a.getString(R.string.setp_agents_view_mine), mine);
                    projBtn.setOnClickListener(
                            v -> {
                                a.agentsView = "project";
                                a.reload();
                            });
                    mineBtn.setOnClickListener(
                            v -> {
                                a.agentsView = "mine";
                                a.reload();
                            });
                    LinearLayout.LayoutParams lp1 = Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0);
                    lp1.weight = 1;
                    viewSwitch.addView(projBtn, lp1);
                    viewSwitch.addView(mineBtn, Ui.lp(0, Ui.WRAP, 1));
                    a.content.addView(viewSwitch);

                    if (!mine) {
                        JSONObject projSettingsResp = bundle.optJSONObject("settings");
                        JSONObject settings =
                                projSettingsResp == null
                                        ? null
                                        : projSettingsResp.optJSONObject("settings");
                        renderProjectAgentsCard(settings);
                        renderModelAccountsCard(bundle.optJSONObject("model_accounts"));
                        renderAgentRulesCard(bundle.optJSONObject("rules"), "project");
                        renderProjectAssistantCard(settings);
                        renderSkillsCard(bundle.optJSONObject("skills"));
                        renderWorktreesCard(bundle.optJSONObject("worktrees"));
                    } else {
                        renderPersonalAssistantCard(bundle);
                        renderPersonalAgentsCard(bundle);
                        renderAgentRulesCard(bundle.optJSONObject("rules"), "personal");
                    }
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- Project Agents

    void renderProjectAgentsCard(JSONObject settings) {
        LinearLayout card =
                SettingsUi.sectionCard(a, a.getString(R.string.prefs_project_agents), null);
        boolean admin =
                !a.session.isReadOnly()
                        && "admin".equals(a.session.projectAccess)
                        && !"ark-demo".equals(a.session.projectId);
        JSONObject agents = settings == null ? null : settings.optJSONObject("agents");
        JSONObject providers = agents == null ? null : agents.optJSONObject("providers");
        for (String id : PROVIDERS) {
            JSONObject old = providers == null ? null : providers.optJSONObject(id);
            boolean enabled = old == null || old.optBoolean("enabled", true);
            String envSummary = joinStrings(old == null ? null : old.optJSONArray("env_names"));
            String detail =
                    a.getString(enabled ? R.string.notify_state_on : R.string.notify_state_off)
                            + (envSummary.isEmpty() ? "" : " · " + envSummary);
            SettingsUi.selectRow(
                    a,
                    card,
                    Labels.of(a, id),
                    detail,
                    admin,
                    () -> editProjectProvider(id, old, enabled, envSummary));
        }
    }

    private void editProjectProvider(
            String id, JSONObject old, boolean enabled, String envSummary) {
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, pad);
        CheckBox toggle = new CheckBox(a);
        toggle.setText(R.string.setp_enabled);
        toggle.setTextColor(Ui.text(a));
        toggle.setChecked(enabled);
        form.addView(toggle);
        form.addView(Ui.small(a, a.getString(R.string.setp_agents_env_vars)));
        EditText envInput = Ui.input(a, "API_KEY_ENV", InputType.TYPE_CLASS_TEXT);
        envInput.setText(envSummary);
        form.addView(envInput);
        new ArkDialogs.Platform(a)
                .setTitle(Labels.of(a, id))
                .setView(form)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        R.string.prefs_save,
                        (d, w) ->
                                a.call(
                                        () -> {
                                            JSONObject entry =
                                                    old == null
                                                            ? new JSONObject()
                                                            : new JSONObject(old.toString());
                                            entry.put("enabled", toggle.isChecked());
                                            JSONArray envs = new JSONArray();
                                            for (String tok :
                                                    envInput.getText()
                                                            .toString()
                                                            .trim()
                                                            .split("[,，\\s]+")) {
                                                if (!tok.isEmpty()) envs.put(tok);
                                            }
                                            if (envs.length() > 0) entry.put("env_names", envs);
                                            else entry.remove("env_names");
                                            return a.api.patch(
                                                    "/api/project/settings",
                                                    new JSONObject()
                                                            .put(
                                                                    "agents",
                                                                    new JSONObject()
                                                                            .put(
                                                                                    "providers",
                                                                                    new JSONObject()
                                                                                            .put(
                                                                                                    id,
                                                                                                    entry))));
                                        },
                                        ok -> a.reload()))
                .show();
    }

    // ------------------------------------------------------------- Project Model Accounts

    void renderModelAccountsCard(JSONObject data) {
        LinearLayout card =
                SettingsUi.sectionCard(a, a.getString(R.string.prefs_model_accounts), null);
        if (data == null) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
            return;
        }
        for (JSONObject account : SessionThread.objects(data.optJSONArray("accounts"))) {
            SettingsUi.factRow(
                    a,
                    card,
                    account.optString("label", account.optString("id")),
                    account.optString("harness"));
        }
        JSONObject available = data.optJSONObject("server_defaults");
        JSONObject defaults = data.optJSONObject("defaults");
        if (available == null || available.length() == 0) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
            return;
        }
        boolean canEdit = !a.session.isReadOnly() && data.optBoolean("can_edit");
        for (Iterator<String> it = available.keys(); it.hasNext(); ) {
            String harness = it.next();
            List<SessionDialogs.Choice> choices = new ArrayList<>();
            java.util.function.BiConsumer<String, String> add =
                    (id, label) ->
                            choices.add(
                                    new SessionDialogs.Choice(
                                            label,
                                            () ->
                                                    a.call(
                                                            () ->
                                                                    a.api.post(
                                                                            "/api/project/model-accounts",
                                                                            new JSONObject()
                                                                                    .put(
                                                                                            "defaults",
                                                                                            new JSONObject()
                                                                                                    .put(
                                                                                                            harness,
                                                                                                            id))),
                                                            ok -> a.reload())));
            add.accept("", a.getString(R.string.prefs_inherit));
            add.accept("server", a.getString(R.string.prefs_server));
            String selected = defaults == null ? "" : defaults.optString(harness);
            String display = selected.isEmpty() ? a.getString(R.string.prefs_inherit) : selected;
            for (JSONObject c : SessionThread.objects(data.optJSONArray("choices"))) {
                if (harness.equals(c.optString("harness"))) {
                    add.accept(c.optString("id"), c.optString("label"));
                    if (selected.equals(c.optString("id"))) display = c.optString("label");
                }
            }
            SettingsUi.selectRow(
                    a,
                    card,
                    harness,
                    display,
                    canEdit,
                    () -> a.dialogs.choices(R.string.prefs_model_accounts, choices, false));
        }
    }

    // ------------------------------------------------------------- Interactive Agent Rules Editor

    void renderAgentRulesCard(JSONObject reply, String scope) {
        boolean isPersonal = "personal".equals(scope);
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(
                                isPersonal
                                        ? R.string.setp_agents_rules_personal
                                        : R.string.setp_agents_rules_project),
                        null);
        if (reply == null) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
            return;
        }
        String lang =
                "zh".equals(a.getResources().getConfiguration().getLocales().get(0).getLanguage())
                        ? "zh"
                        : "en";
        boolean editable =
                !a.session.isReadOnly() && (isPersonal || reply.optBoolean("can_edit_project"));

        JSONObject catalog = reply.optJSONObject("catalog");
        JSONArray allRules = catalog == null ? null : catalog.optJSONArray("rules");
        List<JSONObject> required = new ArrayList<>();
        List<JSONObject> preferences = new ArrayList<>();
        for (JSONObject rule : SessionThread.objects(allRules)) {
            String kind = rule.optString("kind");
            if ("required".equals(kind)) required.add(rule);
            else if ("preference".equals(kind)) {
                String rScope = rule.optString("scope");
                if (scope.equals(rScope) || "both".equals(rScope)) preferences.add(rule);
            }
        }

        // Effective preview summary + view full
        JSONObject effective = reply.optJSONObject("effective");
        if (effective != null) {
            JSONObject langs = effective.optJSONObject("lines");
            JSONArray lines = langs == null ? null : langs.optJSONArray(lang);
            StringBuilder fullText = new StringBuilder();
            for (int i = 0; lines != null && i < lines.length(); i++) {
                if (i > 0) fullText.append('\n');
                fullText.append(lines.optString(i));
            }
            String fullStr = fullText.toString();
            int estTokens = Math.max(1, fullStr.length() / 3);
            card.addView(
                    Ui.small(
                            a,
                            a.getString(
                                    R.string.setp_agents_rules_version,
                                    effective.optString("version"),
                                    estTokens)));
            LinearLayout previewRow = Ui.row(a);
            SettingsUi.actionButton(
                    a,
                    previewRow,
                    a.getString(R.string.setp_agents_rules_preview),
                    false,
                    false,
                    () -> a.dialogs.message(a.getString(R.string.setp_agents_rules_preview), fullStr));
            SettingsUi.actionButton(
                    a,
                    previewRow,
                    a.getString(R.string.setp_copy),
                    false,
                    false,
                    () -> SettingsUi.copyToClipboard(a, "ARK Agent Rules", fullStr));
            card.addView(previewRow);
        }

        // Required protocol viewer button
        if (!required.isEmpty()) {
            SettingsUi.selectRow(
                    a,
                    card,
                    a.getString(R.string.setp_agents_rules_required, required.size()),
                    a.getString(R.string.setp_read_only),
                    true,
                    () -> {
                        StringBuilder sb = new StringBuilder();
                        int n = 1;
                        for (JSONObject r : required) {
                            sb.append(n++)
                                    .append(". ")
                                    .append(pickText(r.optJSONObject("title"), lang))
                                    .append("\n")
                                    .append(pickText(r.optJSONObject("text"), lang))
                                    .append("\n\n");
                        }
                        a.dialogs.message(
                                a.getString(R.string.setp_agents_rules_required, required.size()),
                                sb.toString().trim());
                    });
        }

        // Clone stored draft for this scope
        JSONObject stored = reply.optJSONObject(scope);
        JSONObject draft = cloneRulesDraft(stored);
        LinearLayout editorHost = Ui.column(a);
        card.addView(editorHost);
        renderRulesEditor(editorHost, preferences, draft, scope, lang, editable);

        if (!editable && !isPersonal) {
            SettingsUi.infoNote(a, card, a.getString(R.string.setp_agents_rules_admin_only));
        }
    }

    private void renderRulesEditor(
            LinearLayout host,
            List<JSONObject> preferences,
            JSONObject draft,
            String scope,
            String lang,
            boolean editable) {
        host.removeAllViews();
        JSONObject draftRules = draft.optJSONObject("rules");
        if (draftRules == null) {
            draftRules = new JSONObject();
            putSafe(draft, "rules", draftRules);
        }
        final JSONObject rulesMap = draftRules;

        if (!preferences.isEmpty()) {
            host.addView(Ui.heading(a, a.getString(R.string.setp_agents_rules_prefs)));
        }
        for (JSONObject rule : preferences) {
            String id = rule.optString("id");
            boolean defOn = rule.optBoolean("default", false);
            JSONObject entry = rulesMap.optJSONObject(id);
            boolean on = entry != null && entry.has("enabled") ? entry.optBoolean("enabled") : defOn;
            String title = pickText(rule.optJSONObject("title"), lang);
            JSONObject textObj =
                    !on && rule.optJSONObject("off_text") != null
                            ? rule.optJSONObject("off_text")
                            : rule.optJSONObject("text");
            String desc = pickText(textObj, lang);

            SettingsUi.checkRow(
                    a,
                    host,
                    title.isEmpty() ? id : title,
                    desc,
                    on,
                    editable && !rule.optBoolean("silent", false),
                    checked -> {
                        JSONObject e = rulesMap.optJSONObject(id);
                        if (e == null) e = new JSONObject();
                        if (checked == defOn) e.remove("enabled");
                        else putSafe(e, "enabled", checked);
                        if (e.length() == 0) rulesMap.remove(id);
                        else putSafe(rulesMap, id, e);
                        renderRulesEditor(host, preferences, draft, scope, lang, editable);
                    });

            // Rule parameters (choices or free text)
            for (JSONObject param : SessionThread.objects(rule.optJSONArray("params"))) {
                String pid = param.optString("id");
                String plabel = pickText(param.optJSONObject("label"), lang);
                String pdef = param.optString("default");
                JSONObject eParams = entry == null ? null : entry.optJSONObject("params");
                String curVal =
                        eParams != null && eParams.has(pid) ? eParams.optString(pid) : pdef;
                JSONArray choices = param.optJSONArray("choices");
                if (choices != null && choices.length() > 0) {
                    String[] opts = new String[choices.length()];
                    for (int i = 0; i < choices.length(); i++) opts[i] = choices.optString(i);
                    SettingsUi.selectRow(
                            a,
                            host,
                            "  " + (plabel.isEmpty() ? pid : plabel),
                            curVal,
                            editable,
                            () ->
                                    ActionSheet.choose(
                                            a,
                                            plabel.isEmpty() ? pid : plabel,
                                            opts,
                                            java.util.Arrays.asList(opts).indexOf(curVal),
                                            which -> {
                                                setRuleParam(
                                                        rulesMap, id, pid, pdef, opts[which]);
                                                renderRulesEditor(
                                                        host,
                                                        preferences,
                                                        draft,
                                                        scope,
                                                        lang,
                                                        editable);
                                            }));
                } else {
                    SettingsUi.selectRow(
                            a,
                            host,
                            "  " + (plabel.isEmpty() ? pid : plabel),
                            curVal.isEmpty() ? "—" : curVal,
                            editable,
                            () ->
                                    promptText(
                                            plabel.isEmpty() ? pid : plabel,
                                            curVal,
                                            nextVal -> {
                                                setRuleParam(rulesMap, id, pid, pdef, nextVal);
                                                renderRulesEditor(
                                                        host,
                                                        preferences,
                                                        draft,
                                                        scope,
                                                        lang,
                                                        editable);
                                            }));
                }
            }
        }

        // Custom rules
        host.addView(Ui.heading(a, a.getString(R.string.setp_agents_rules_custom)));
        JSONArray customArr = draft.optJSONArray("custom");
        if (customArr == null) {
            customArr = new JSONArray();
            putSafe(draft, "custom", customArr);
        }
        final JSONArray custom = customArr;
        if (custom.length() == 0) {
            host.addView(Ui.small(a, a.getString(R.string.session_empty)));
        }
        for (int i = 0; i < custom.length(); i++) {
            final int idx = i;
            JSONObject item = custom.optJSONObject(i);
            if (item == null) continue;
            String cid = item.optString("id", "custom-" + (i + 1));
            boolean cOn = item.optBoolean("enabled", true);
            String cText = pickText(item.optJSONObject("text"), lang);

            LinearLayout cBox = Ui.column(a);
            cBox.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
            cBox.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
            SettingsUi.checkRow(
                    a,
                    cBox,
                    cid,
                    cText.isEmpty() ? "—" : cText,
                    cOn,
                    editable,
                    checked -> putSafe(item, "enabled", checked));
            if (editable) {
                LinearLayout cActions = Ui.row(a);
                SettingsUi.actionButton(
                        a,
                        cActions,
                        a.getString(R.string.setp_edit),
                        false,
                        false,
                        () ->
                                promptText(
                                        cid,
                                        cText,
                                        updated -> {
                                            JSONObject tObj = item.optJSONObject("text");
                                            if (tObj == null) {
                                                tObj = new JSONObject();
                                                putSafe(item, "text", tObj);
                                            }
                                            putSafe(tObj, lang, updated);
                                            if (tObj.optString("en").isEmpty())
                                                putSafe(tObj, "en", updated);
                                            renderRulesEditor(
                                                    host, preferences, draft, scope, lang, editable);
                                        }));
                SettingsUi.actionButton(
                        a,
                        cActions,
                        a.getString(R.string.setp_remove),
                        false,
                        true,
                        () -> {
                            custom.remove(idx);
                            renderRulesEditor(host, preferences, draft, scope, lang, editable);
                        });
                cBox.addView(cActions);
            }
            host.addView(cBox, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        }

        if (editable) {
            LinearLayout actions = Ui.row(a);
            actions.setPadding(0, Ui.dp(a, 8), 0, 0);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_agents_rules_add_custom),
                    false,
                    false,
                    () ->
                            promptText(
                                    a.getString(R.string.setp_agents_rules_add_custom),
                                    "",
                                    text -> {
                                        if (text.isEmpty()) return;
                                        int nextId = custom.length() + 1;
                                        JSONObject obj = new JSONObject();
                                        putSafe(obj, "id", "custom-" + nextId);
                                        putSafe(obj, "enabled", true);
                                        JSONObject tObj = new JSONObject();
                                        putSafe(tObj, lang, text);
                                        putSafe(tObj, "en", text);
                                        putSafe(obj, "text", tObj);
                                        custom.put(obj);
                                        renderRulesEditor(
                                                host, preferences, draft, scope, lang, editable);
                                    }));
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.prefs_save),
                    true,
                    false,
                    () ->
                            a.call(
                                    () ->
                                            a.api.post(
                                                    "/api/agent-rules",
                                                    new JSONObject()
                                                            .put("scope", scope)
                                                            .put("settings", draft)),
                                    ok -> {
                                        a.toast(a.getString(R.string.setp_saved));
                                        a.reload();
                                    }));
            host.addView(actions);
        }
    }

    private void setRuleParam(
            JSONObject rulesMap, String ruleId, String paramId, String defVal, String val) {
        String cleaned = val == null ? "" : val.replaceAll("[\\r\\n]+", " ").trim();
        JSONObject entry = rulesMap.optJSONObject(ruleId);
        if (entry == null) entry = new JSONObject();
        JSONObject params = entry.optJSONObject("params");
        if (params == null) params = new JSONObject();
        if (cleaned.isEmpty() || cleaned.equals(defVal)) params.remove(paramId);
        else putSafe(params, paramId, cleaned);
        if (params.length() == 0) entry.remove("params");
        else putSafe(entry, "params", params);
        if (entry.length() == 0) rulesMap.remove(ruleId);
        else putSafe(rulesMap, ruleId, entry);
    }

    private static JSONObject cloneRulesDraft(JSONObject stored) {
        JSONObject out = new JSONObject();
        try {
            if (stored != null && stored.optJSONObject("rules") != null) {
                out.put("rules", new JSONObject(stored.optJSONObject("rules").toString()));
            } else {
                out.put("rules", new JSONObject());
            }
            if (stored != null && stored.optJSONArray("custom") != null) {
                out.put("custom", new JSONArray(stored.optJSONArray("custom").toString()));
            } else {
                out.put("custom", new JSONArray());
            }
        } catch (JSONException ignored) {
        }
        return out;
    }

    // ------------------------------------------------------------- Project Assistant

    void renderProjectAssistantCard(JSONObject settings) {
        boolean admin = !a.session.isReadOnly() && "admin".equals(a.session.projectAccess);
        JSONObject options = settings == null ? null : settings.optJSONObject("assistant");
        LinearLayout card =
                SettingsUi.sectionCard(a, a.getString(R.string.prefs_project_assistant), null);
        Map<String, EditText> controls = new LinkedHashMap<>();
        String[] keys = {"base_url", "model", "reasoning_effort", "api_key_env"};
        int[] labels = {
            R.string.prefs_base_url,
            R.string.prefs_model,
            R.string.prefs_effort,
            R.string.prefs_env_name
        };
        for (int i = 0; i < keys.length; i++) {
            EditText input =
                    a.field(
                            card,
                            labels[i],
                            options == null ? "" : options.optString(keys[i]),
                            2048);
            input.setEnabled(admin);
            controls.put(keys[i], input);
        }
        if (admin) {
            a.save(
                    card,
                    "/api/project/settings",
                    () -> {
                        JSONObject patch = new JSONObject();
                        for (String key : keys) {
                            patch.put(key, controls.get(key).getText().toString().trim());
                        }
                        return new JSONObject().put("assistant", patch);
                    });
        }
    }

    // ------------------------------------------------------------- Personal Assistant & Agents ("Just me")

    private void renderPersonalAssistantCard(JSONObject bundle) {
        LinearLayout card =
                SettingsUi.sectionCard(
                        a, a.getString(R.string.setp_agents_personal_assistant), null);
        JSONObject pa = bundle.optJSONObject("personal_assistant");
        if (pa == null) {
            if (bundle.optBoolean("pa_mobile_scope")) {
                SettingsUi.desktopScopeNote(
                        a, card, a.getString(R.string.setp_agents_personal_assistant_note));
            } else {
                SettingsUi.infoNote(
                        a,
                        card,
                        bundle.optString("pa_error", a.getString(R.string.prefs_restricted)));
            }
            return;
        }
        JSONObject cfg = pa.optJSONObject("config");
        if (cfg == null) cfg = new JSONObject();
        EditText base = a.field(card, R.string.prefs_base_url, cfg.optString("base_url"), 2048);
        EditText model = a.field(card, R.string.prefs_model, cfg.optString("model"), 256);
        EditText effort =
                a.field(card, R.string.prefs_effort, cfg.optString("reasoning_effort", "high"), 32);
        EditText apiKey = a.field(card, R.string.setp_agents_api_key, "", 512);
        apiKey.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        if (cfg.optBoolean("has_key")) {
            apiKey.setHint(cfg.optString("key_hint", "••••••••"));
        }
        if (!a.session.isReadOnly()) {
            LinearLayout actions = Ui.row(a);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.prefs_save),
                    true,
                    false,
                    () ->
                            a.call(
                                    () -> {
                                        JSONObject body =
                                                new JSONObject()
                                                        .put("base_url", base.getText().toString().trim())
                                                        .put("model", model.getText().toString().trim())
                                                        .put(
                                                                "reasoning_effort",
                                                                effort.getText().toString().trim());
                                        String keyVal = apiKey.getText().toString().trim();
                                        if (!keyVal.isEmpty()) body.put("api_key", keyVal);
                                        return a.api.post("/api/assistant/config", body);
                                    },
                                    ok -> {
                                        a.toast(a.getString(R.string.setp_saved));
                                        a.reload();
                                    }));
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_agents_test),
                    false,
                    false,
                    () ->
                            a.call(
                                    () ->
                                            a.api.post(
                                                    "/api/assistant/config/test", new JSONObject()),
                                    ok ->
                                            a.toast(
                                                    "OK · "
                                                            + ok.optString("model")
                                                            + " · "
                                                            + ok.optInt("latency_ms")
                                                            + " ms")));
            if (cfg.optBoolean("has_key")) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.setp_agents_clear_key),
                        false,
                        true,
                        () ->
                                a.call(
                                        () ->
                                                a.api.post(
                                                        "/api/assistant/config",
                                                        new JSONObject().put("clear_key", true)),
                                        ok -> a.reload()));
            }
            card.addView(actions);
        }
    }

    private void renderPersonalAgentsCard(JSONObject bundle) {
        LinearLayout card =
                SettingsUi.sectionCard(
                        a, a.getString(R.string.setp_agents_personal_agents), null);
        JSONObject pagents = bundle.optJSONObject("personal_agents");
        if (pagents == null) {
            if (bundle.optBoolean("pagents_mobile_scope")) {
                SettingsUi.desktopScopeNote(
                        a, card, a.getString(R.string.setp_agents_personal_agents_note));
            } else {
                SettingsUi.infoNote(
                        a,
                        card,
                        bundle.optString("pagents_error", a.getString(R.string.prefs_restricted)));
            }
            return;
        }
        JSONObject settings = pagents.optJSONObject("settings");
        JSONObject providers = settings == null ? null : settings.optJSONObject("providers");
        if (providers == null || providers.length() == 0) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
            return;
        }
        for (Iterator<String> it = providers.keys(); it.hasNext(); ) {
            String id = it.next();
            JSONObject p = providers.optJSONObject(id);
            String cmd = p == null ? "" : p.optString("command");
            SettingsUi.factRow(a, card, Labels.of(a, id), cmd.isEmpty() ? a.getString(R.string.prefs_inherit) : cmd);
        }
    }

    // ------------------------------------------------------------- Skills

    void renderSkillsCard(JSONObject payload) {
        LinearLayout card = SettingsUi.sectionCard(a, a.getString(R.string.prefs_skills), null);
        JSONArray items = payload == null ? null : payload.optJSONArray("skills");
        if (items == null || items.length() == 0) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
            return;
        }
        for (JSONObject skill : SessionThread.objects(items)) {
            String name = skill.optString("name", skill.optString("id"));
            SettingsUi.selectRow(
                    a,
                    card,
                    name,
                    skill.optString("summary"),
                    true,
                    () ->
                            a.call(
                                    () ->
                                            a.api.get(
                                                    "/api/skills/"
                                                            + ArkClient.enc(skill.optString("id"))),
                                    data ->
                                            a.dialogs.message(
                                                    name,
                                                    data.optString(
                                                            "agent_prompt",
                                                            data.optString("description", name)))));
            for (JSONObject template : SessionThread.objects(skill.optJSONArray("templates"))) {
                if (!a.session.isReadOnly()) {
                    SettingsUi.selectRow(
                            a,
                            card,
                            "  ↳ " + template.optString("title", template.optString("id")),
                            "",
                            true,
                            () ->
                                    a.call(
                                            () ->
                                                    a.api.post(
                                                            "/api/skills/"
                                                                    + ArkClient.enc(
                                                                            skill.optString("id"))
                                                                    + "/render",
                                                            new JSONObject()
                                                                    .put(
                                                                            "template",
                                                                            template.optString(
                                                                                    "id"))
                                                                    .put(
                                                                            "context",
                                                                            new JSONObject())),
                                            data ->
                                                    a.dialogs.message(
                                                            template.optString("title"),
                                                            data.optString("text"))));
                }
            }
        }
    }

    // ------------------------------------------------------------- Worktrees

    void renderWorktreesCard(JSONObject payload) {
        LinearLayout card = SettingsUi.sectionCard(a, a.getString(R.string.prefs_worktrees), null);
        if (payload == null || !payload.optBoolean("available")) {
            card.addView(
                    Ui.small(
                            a,
                            payload == null
                                    ? a.getString(R.string.session_empty)
                                    : payload.optString(
                                            "reason", a.getString(R.string.session_empty))));
            return;
        }
        boolean admin = !a.session.isReadOnly() && "admin".equals(a.session.projectAccess);
        JSONObject repository = payload.optJSONObject("repository");
        if (repository != null) {
            SettingsUi.factRow(
                    a, card, repository.optString("main_branch", "repo"), repository.optString("root"));
        }
        for (JSONObject tree : SessionThread.objects(payload.optJSONArray("worktrees"))) {
            String branch = tree.optString("branch", tree.optString("head"));
            String path = tree.optString("path");
            boolean isMain = tree.optBoolean("is_main", false);
            SettingsUi.selectRow(
                    a,
                    card,
                    branch + (isMain ? " (main)" : ""),
                    path,
                    admin && !isMain,
                    () ->
                            a.dialogs.confirm(
                                    R.string.setp_worktrees_remove,
                                    a.getString(R.string.setp_worktrees_remove_confirm, branch),
                                    () ->
                                            a.call(
                                                    () ->
                                                            a.api.post(
                                                                    "/api/worktrees/remove",
                                                                    new JSONObject()
                                                                            .put("path", path)),
                                                    ok -> a.reload())));
        }
        if (admin) {
            SettingsUi.actionButton(
                    a,
                    card,
                    a.getString(R.string.setp_worktrees_create),
                    false,
                    false,
                    this::createWorktreeDialog);
        }
    }

    private void createWorktreeDialog() {
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, pad);
        form.addView(Ui.small(a, a.getString(R.string.setp_worktrees_branch)));
        EditText branch = Ui.input(a, "feat/my-branch", InputType.TYPE_CLASS_TEXT);
        form.addView(branch);
        form.addView(Ui.small(a, a.getString(R.string.setp_worktrees_base)));
        EditText base = Ui.input(a, "HEAD", InputType.TYPE_CLASS_TEXT);
        form.addView(base);
        AlertDialog dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(R.string.setp_worktrees_create)
                        .setView(form)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.setp_add, null)
                        .create();
        dialog.show();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE)
                .setOnClickListener(
                        v -> {
                            String b = branch.getText().toString().trim();
                            if (b.isEmpty()) {
                                branch.setError(a.getString(R.string.setp_worktrees_branch));
                                return;
                            }
                            dialog.dismiss();
                            a.call(
                                    () -> {
                                        JSONObject body = new JSONObject().put("branch", b);
                                        String ref = base.getText().toString().trim();
                                        if (!ref.isEmpty()) body.put("base", ref);
                                        return a.api.post("/api/worktrees/create", body);
                                    },
                                    ok -> a.reload());
                        });
    }

    private void promptText(String title, String initial, java.util.function.Consumer<String> onOk) {
        EditText input = Ui.multiline(a, title);
        input.setText(initial == null ? "" : initial);
        new ArkDialogs.Platform(a)
                .setTitle(title)
                .setView(input)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        android.R.string.ok,
                        (d, w) -> onOk.accept(input.getText().toString().trim()))
                .show();
    }

    private static String pickText(JSONObject text, String lang) {
        if (text == null) return "";
        String v = "zh".equals(lang) ? text.optString("zh") : text.optString("en");
        if (v.isEmpty()) v = text.optString("en");
        if (v.isEmpty()) v = text.optString("zh");
        return v;
    }

    private static String joinStrings(JSONArray arr) {
        if (arr == null || arr.length() == 0) return "";
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < arr.length(); i++) {
            String s = arr.optString(i);
            if (s.isEmpty()) continue;
            if (sb.length() > 0) sb.append(", ");
            sb.append(s);
        }
        return sb.toString();
    }

    private static void putSafe(JSONObject obj, String k, Object v) {
        try {
            obj.put(k, v);
        } catch (JSONException ignored) {
        }
    }
}
