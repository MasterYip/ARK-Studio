/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.widget.LinearLayout;

import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * 3-pool Model Accounts settings cards (T-0590, D-0402 / D-0403):
 * Project › Agents & AI (effective resolution, project defaults, bound server accounts,
 * project-owned accounts) and Personal › My coding agents (personal accounts summary).
 */
final class SettingsModelAccountsSection {
    private final WorkspaceSettingsActivity a;

    SettingsModelAccountsSection(WorkspaceSettingsActivity activity) {
        this.a = activity;
    }

    void renderProjectModelAccountsCard(JSONObject data) {
        LinearLayout card =
                SettingsUi.sectionCard(a, a.getString(R.string.prefs_model_accounts), null);
        if (data == null) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
            return;
        }
        boolean canEdit = !a.session.isReadOnly() && data.optBoolean("can_edit");
        JSONObject effective = data.optJSONObject("effective_resolution");
        JSONObject defaults = data.optJSONObject("defaults");
        JSONArray boundRaw = data.optJSONArray("bound_server_accounts");
        if (boundRaw == null) boundRaw = data.optJSONArray("project_accounts");
        List<JSONObject> bound = SessionThread.objects(boundRaw);
        List<JSONObject> owned = SessionThread.objects(data.optJSONArray("project_owned_accounts"));
        List<JSONObject> availableServer =
                SessionThread.objects(data.optJSONArray("available_server_accounts"));
        List<JSONObject> allChoices = SessionThread.objects(data.optJSONArray("choices"));

        Set<String> harnesses = new LinkedHashSet<>();
        JSONArray harnessArr = data.optJSONArray("harnesses");
        for (int i = 0; harnessArr != null && i < harnessArr.length(); i++) {
            addIfNonEmpty(harnesses, harnessArr.optString(i));
        }
        if (effective != null) {
            for (Iterator<String> it = effective.keys(); it.hasNext(); ) harnesses.add(it.next());
        }
        if (defaults != null) {
            for (Iterator<String> it = defaults.keys(); it.hasNext(); ) harnesses.add(it.next());
        }
        for (JSONObject item : owned) addIfNonEmpty(harnesses, item.optString("harness"));
        for (JSONObject item : bound) addIfNonEmpty(harnesses, item.optString("harness"));
        for (JSONObject item : allChoices) addIfNonEmpty(harnesses, item.optString("harness"));

        Map<String, JSONObject> byId = new LinkedHashMap<>();
        for (JSONObject item : owned) indexAccount(byId, item, "project");
        for (JSONObject item : bound) indexAccount(byId, item, "server");
        for (JSONObject item : allChoices) indexAccount(byId, item, "server");

        // 1. Live Effective Resolution
        if (effective != null && effective.length() > 0) {
            card.addView(Ui.heading(a, a.getString(R.string.setp_ma_effective_title)));
            for (String harness : harnesses) {
                JSONObject entry = effective.optJSONObject(harness);
                if (entry == null) continue;
                SettingsUi.factRow(
                        a,
                        card,
                        Labels.of(a, harness),
                        formatEffectiveResolution(harness, entry, defaults, byId));
            }
        }

        // 2. Project Defaults
        card.addView(Ui.heading(a, a.getString(R.string.setp_ma_defaults_title)));
        int defaultCount = 0;
        for (String harness : harnesses) {
            List<JSONObject> eligible = new ArrayList<>();
            Set<String> seen = new LinkedHashSet<>();
            collectDefaultOptions(eligible, seen, harness, owned, "project");
            collectDefaultOptions(eligible, seen, harness, bound, "server");
            collectDefaultOptions(eligible, seen, harness, allChoices, "server");
            String selected = defaults == null ? "" : defaults.optString(harness);
            if (eligible.isEmpty() && selected.isEmpty()) continue;
            defaultCount++;
            List<SessionDialogs.Choice> pickerChoices = new ArrayList<>();
            java.util.function.BiConsumer<String, String> addChoice =
                    (id, label) ->
                            pickerChoices.add(
                                    new SessionDialogs.Choice(
                                            label,
                                            SettingsUi.apiRun(
                                                    a,
                                                    "POST",
                                                    "/api/project/model-accounts",
                                                    SettingsUi.obj(
                                                            "defaults",
                                                            SettingsUi.obj(harness, id)),
                                                    0,
                                                    true)));
            addChoice.accept("", a.getString(R.string.setp_ma_no_default));
            if ("cursor".equals(harness) || "dsh".equals(harness)) {
                addChoice.accept("server", a.getString(R.string.prefs_server));
            }
            String display =
                    selected.isEmpty()
                            ? a.getString(R.string.setp_ma_no_default)
                            : ("server".equals(selected)
                                    ? a.getString(R.string.prefs_server)
                                    : selected);
            for (JSONObject opt : eligible) {
                String oid = opt.optString("id");
                String oLabel = opt.optString("label", oid);
                String oScope = opt.optString("scope", "server");
                String text = oLabel + " (" + poolLabel(oScope) + ")";
                addChoice.accept(oid, text);
                if (selected.equals(oid)) display = text;
            }
            SettingsUi.selectRow(
                    a,
                    card,
                    Labels.of(a, harness),
                    display,
                    canEdit,
                    () -> a.dialogs.choices(R.string.setp_ma_defaults_title, pickerChoices, false));
        }
        if (defaultCount == 0) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
        }

        // 3. Bound Server Accounts
        card.addView(Ui.heading(a, a.getString(R.string.setp_ma_bound_title)));
        List<String> boundIds = new ArrayList<>();
        for (JSONObject item : bound) {
            String id = item.optString("id");
            if (!id.isEmpty()) boundIds.add(id);
        }
        if (bound.isEmpty()) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
        } else {
            for (JSONObject acc : bound) {
                String id = acc.optString("id");
                String label = acc.optString("label", id);
                String detail = formatAccountDetail(acc);
                if (canEdit) {
                    SettingsUi.selectRow(
                            a,
                            card,
                            label,
                            detail,
                            true,
                            () ->
                                    a.dialogs.confirm(
                                            R.string.setp_ma_unlink,
                                            label,
                                            () -> {
                                                List<String> next = new ArrayList<>();
                                                for (String cur : boundIds) {
                                                    if (!cur.equals(id)) next.add(cur);
                                                }
                                                saveBoundServerAccounts(next);
                                            }));
                } else {
                    SettingsUi.factRow(a, card, label, detail);
                }
            }
        }
        if (canEdit) {
            List<SessionDialogs.Choice> bindChoices = new ArrayList<>();
            for (JSONObject candidate : availableServer) {
                String cid = candidate.optString("id");
                if (cid.isEmpty() || candidate.optBoolean("bound") || boundIds.contains(cid)) {
                    continue;
                }
                String title =
                        Labels.of(a, candidate.optString("harness"))
                                + " · "
                                + candidate.optString("label", cid);
                bindChoices.add(
                        new SessionDialogs.Choice(
                                title,
                                () -> {
                                    List<String> next = new ArrayList<>(boundIds);
                                    next.add(cid);
                                    saveBoundServerAccounts(next);
                                }));
            }
            if (!bindChoices.isEmpty()) {
                SettingsUi.actionButton(
                        a,
                        card,
                        a.getString(R.string.setp_ma_bind_server),
                        false,
                        false,
                        () -> a.dialogs.choices(R.string.setp_ma_bind_server, bindChoices, false));
            }
        }

        // 4. Project-Owned Accounts
        card.addView(Ui.heading(a, a.getString(R.string.setp_ma_owned_title)));
        if (owned.isEmpty()) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
        } else {
            for (JSONObject acc : owned) {
                SettingsUi.factRow(
                        a,
                        card,
                        acc.optString("label", acc.optString("id")),
                        formatAccountDetail(acc));
            }
        }
    }

    void renderPersonalModelAccountsCard(JSONObject bundle) {
        LinearLayout card =
                SettingsUi.sectionCard(a, a.getString(R.string.setp_ma_personal_title), null);
        JSONObject pma = bundle.optJSONObject("personal_model_accounts");
        if (pma == null) {
            if (bundle.optBoolean("pma_mobile_scope")) {
                SettingsUi.desktopScopeNote(a, card, a.getString(R.string.setp_ma_personal_note));
            } else {
                SettingsUi.infoNote(
                        a,
                        card,
                        bundle.optString("pma_error", a.getString(R.string.prefs_restricted)));
            }
            return;
        }
        JSONObject effective = pma.optJSONObject("effective_resolution");
        if (effective != null && effective.length() > 0) {
            card.addView(Ui.heading(a, a.getString(R.string.setp_ma_effective_title)));
            for (Iterator<String> it = effective.keys(); it.hasNext(); ) {
                String harness = it.next();
                JSONObject entry = effective.optJSONObject(harness);
                if (entry == null) continue;
                SettingsUi.factRow(
                        a,
                        card,
                        Labels.of(a, harness),
                        formatEffectiveResolution(harness, entry, null, new LinkedHashMap<>()));
            }
        }
        List<JSONObject> accounts = SessionThread.objects(pma.optJSONArray("accounts"));
        if (accounts.isEmpty()) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
            return;
        }
        for (JSONObject acc : accounts) {
            SettingsUi.factRow(
                    a,
                    card,
                    acc.optString("label", acc.optString("id")),
                    formatAccountDetail(acc));
        }
    }

    private void saveBoundServerAccounts(List<String> ids) {
        a.call(
                () -> {
                    JSONArray arr = new JSONArray();
                    for (String id : ids) arr.put(id);
                    JSONObject body =
                            new JSONObject().put("project_accounts", arr).put("accounts", arr);
                    return a.api.post("/api/project/model-accounts", body);
                },
                Links.reloadDone(a));
    }

    private String formatEffectiveResolution(
            String harness,
            JSONObject entry,
            JSONObject defaults,
            Map<String, JSONObject> byId) {
        String accId = entry.optString("account_id", entry.optString("id"));
        String label = entry.optString("label");
        String scope = entry.optString("scope");
        String reason = entry.optString("reason");
        boolean serverEnv =
                accId.isEmpty()
                        && label.isEmpty()
                        && "server_env".equals(reason)
                        && "server".equals(scope);
        if (accId.isEmpty() && label.isEmpty() && !serverEnv) {
            return a.getString(R.string.setp_ma_no_default);
        }
        String name =
                serverEnv
                        ? a.getString(R.string.prefs_server)
                        : (label.isEmpty() ? accId : label);
        String pool = poolLabel(scope);
        String overLabel = entry.optString("overrides_label");
        String overScope = entry.optString("overrides_scope");
        if (overLabel.isEmpty() && "personal".equals(scope) && defaults != null) {
            String pDefId = defaults.optString(harness);
            if (!pDefId.isEmpty() && !pDefId.equals(accId)) {
                if ("server".equals(pDefId)) {
                    overLabel = a.getString(R.string.prefs_server);
                    overScope = "server";
                } else {
                    JSONObject pAcc = byId.get(pDefId);
                    overLabel = pAcc != null ? pAcc.optString("label", pDefId) : pDefId;
                    overScope = pAcc != null ? pAcc.optString("scope", "project") : "project";
                }
            }
        }
        String overPool = poolLabel(overScope.isEmpty() ? "project" : overScope);
        if (!overLabel.isEmpty() && (!overLabel.equals(name) || !overPool.equals(pool))) {
            return a.getString(R.string.setp_ma_overrides, name, pool, overLabel, overPool);
        }
        return a.getString(R.string.setp_ma_active, name, pool);
    }

    private String poolLabel(String scope) {
        if ("personal".equals(scope)) return a.getString(R.string.setp_ma_pool_personal);
        if ("project".equals(scope)) return a.getString(R.string.setp_ma_pool_project);
        return a.getString(R.string.setp_ma_pool_server);
    }

    private String formatAccountDetail(JSONObject acc) {
        StringBuilder sb = new StringBuilder();
        String harness = acc.optString("harness");
        if (!harness.isEmpty()) sb.append(Labels.of(a, harness));
        String who = acc.optString("who");
        if (who.isEmpty()) who = acc.optString("key_hint", acc.optString("api_key_hint"));
        if (!who.isEmpty()) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(who);
        }
        return sb.toString();
    }

    private static void addIfNonEmpty(Set<String> out, String value) {
        if (value != null && !value.isEmpty()) out.add(value);
    }

    private static void indexAccount(
            Map<String, JSONObject> byId, JSONObject item, String fallbackScope) {
        if (item == null) return;
        String id = item.optString("id");
        if (id.isEmpty() || byId.containsKey(id)) return;
        JSONObject copy = new JSONObject();
        putSafe(copy, "id", id);
        putSafe(copy, "label", item.optString("label", id));
        String scope = item.optString("scope");
        putSafe(copy, "scope", scope.isEmpty() ? fallbackScope : scope);
        byId.put(id, copy);
    }

    private static void collectDefaultOptions(
            List<JSONObject> out,
            Set<String> seen,
            String harness,
            List<JSONObject> source,
            String fallbackScope) {
        for (JSONObject item : source) {
            if (item == null || !harness.equals(item.optString("harness"))) continue;
            String id = item.optString("id");
            String scope = item.optString("scope");
            if (scope.isEmpty()) scope = fallbackScope;
            if (id.isEmpty() || "personal".equals(scope) || seen.contains(id)) continue;
            seen.add(id);
            JSONObject entry = new JSONObject();
            putSafe(entry, "id", id);
            putSafe(entry, "label", item.optString("label", id));
            putSafe(entry, "scope", scope);
            out.add(entry);
        }
    }

    private static void putSafe(JSONObject obj, String k, Object v) {
        try {
            obj.put(k, v);
        } catch (JSONException ignored) {
        }
    }
}
