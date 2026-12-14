/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.widget.LinearLayout;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.data.ServerEntry;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.List;

/** Admin scope sections: Organization/Admin, Storage, Server status/Health, Providers, GPU, Remote Access, Tunnel. */
final class SettingsAdminSections {
    private final WorkspaceSettingsActivity a;

    SettingsAdminSections(WorkspaceSettingsActivity activity) {
        this.a = activity;
    }

    // ------------------------------------------------------------- Admin / Organization + Invite Signup

    void renderAdmin() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    try {
                        bundle.put("org", a.api.get("/api/org"));
                    } catch (Exception e) {
                        bundle.put("org_error", e.getMessage());
                    }
                    try {
                        bundle.put("users", a.api.get("/api/org/users"));
                    } catch (ApiException e) {
                        bundle.put("users_mobile_scope", SettingsUi.isMobileScopeError(e));
                    } catch (Exception ignored) {
                    }
                    try {
                        bundle.put("invite_settings", a.api.get("/api/org/invite-settings"));
                    } catch (ApiException e) {
                        bundle.put("invite_mobile_scope", SettingsUi.isMobileScopeError(e));
                    } catch (Exception ignored) {
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    JSONObject orgResp = bundle.optJSONObject("org");
                    LinearLayout orgCard =
                            SettingsUi.sectionCard(a, a.getString(R.string.prefs_org), null);
                    if (orgResp != null) {
                        JSONObject org = orgResp.optJSONObject("org");
                        if (org != null) {
                            SettingsUi.factRow(a, orgCard, a.getString(R.string.prefs_name), org.optString("name"));
                            SettingsUi.factRow(a, orgCard, "ID", org.optString("id"));
                        }
                        SettingsUi.factRow(a, orgCard, a.getString(R.string.prefs_role), orgResp.optString("role"));
                        for (JSONObject project :
                                SessionThread.objects(orgResp.optJSONArray("projects"))) {
                            String id = project.optString("id");
                            String name = project.optString("name", id);
                            SettingsUi.selectRow(
                                    a,
                                    orgCard,
                                    name,
                                    project.optString("description", id),
                                    true,
                                    () -> {
                                        if (id.equals(a.session.projectId)) a.openSetting("project");
                                        else
                                            a.openProjectDestination(
                                                    id,
                                                    name,
                                                    WorkspaceSettingsActivity.intent(a, "project"));
                                    });
                        }
                        SettingsUi.actionButton(
                                a,
                                orgCard,
                                a.getString(R.string.prefs_members),
                                false,
                                false,
                                SettingsUi.showTab(a, "members"));
                    } else {
                        SettingsUi.infoNote(
                                a,
                                orgCard,
                                bundle.optString("org_error", a.getString(R.string.session_empty)));
                    }

                    // Organization users & roles
                    LinearLayout usersCard =
                            SettingsUi.sectionCard(
                                    a, a.getString(R.string.setp_admin_users_title), null);
                    JSONObject usersResp = bundle.optJSONObject("users");
                    if (usersResp != null) {
                        for (JSONObject u : SessionThread.objects(usersResp.optJSONArray("users"))) {
                            SettingsUi.factRow(
                                    a,
                                    usersCard,
                                    u.optString("display_name", u.optString("username")),
                                    u.optString("role"));
                        }
                    } else {
                        SettingsUi.desktopScopeNote(
                                a, usersCard, a.getString(R.string.setp_admin_users_mobile_note));
                    }

                    // Invite signup policy
                    LinearLayout inviteCard =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.setp_admin_invite_signup),
                                    a.getString(R.string.setp_admin_invite_signup_note));
                    JSONObject invResp = bundle.optJSONObject("invite_settings");
                    if (invResp != null) {
                        boolean allowed =
                                SettingsContractHelpers.parseInviteSignupEnabled(invResp);
                        SettingsUi.checkRow(
                                a,
                                inviteCard,
                                a.getString(R.string.setp_admin_invite_signup),
                                null,
                                allowed,
                                !a.caps.isDeviceReadOnly(),
                                on -> {
                                    try {
                                        SettingsUi.callApi(
                                                a,
                                                "POST",
                                                "/api/org/invite-settings",
                                                SettingsContractHelpers.buildInviteSignupBody(on),
                                                0,
                                                true);
                                    } catch (Exception err) {
                                        a.toast(err.getMessage());
                                    }
                                });
                    } else {
                        SettingsUi.desktopScopeNote(
                                a,
                                inviteCard,
                                a.getString(R.string.setp_admin_invite_signup_note));
                    }
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- Storage & All Projects

    void renderStorage() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    try {
                        bundle.put("projects", a.api.get("/api/projects"));
                    } catch (Exception e) {
                        bundle.put("projects_error", e.getMessage());
                    }
                    try {
                        bundle.put("storage", a.api.get("/api/org/project-storage"));
                    } catch (ApiException e) {
                        bundle.put("storage_mobile_scope", SettingsUi.isMobileScopeError(e));
                    } catch (Exception ignored) {
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    LinearLayout storageCard =
                            SettingsUi.sectionCard(
                                    a, a.getString(R.string.setp_storage_root_title), null);
                    SettingsContractHelpers.StorageSummary summary =
                            SettingsContractHelpers.parseStorage(bundle.optJSONObject("storage"));
                    if (summary != null) {
                        SettingsUi.factRow(
                                a,
                                storageCard,
                                a.getString(R.string.setp_storage_default),
                                summary.defaultPath);
                        if (!summary.builtinPath.isEmpty()
                                && !summary.builtinPath.equals(summary.defaultPath)) {
                            SettingsUi.factRow(
                                    a,
                                    storageCard,
                                    a.getString(R.string.setp_storage_builtin),
                                    summary.builtinPath);
                        }
                        if (summary.freeBytes >= 0) {
                            SettingsUi.factRow(
                                    a,
                                    storageCard,
                                    a.getString(R.string.setp_storage_free),
                                    SettingsUi.formatBytes(summary.freeBytes));
                        }
                        if (summary.fallback) {
                            SettingsUi.infoNote(
                                    a,
                                    storageCard,
                                    a.getString(R.string.setp_storage_fallback));
                        }
                        if (!summary.folders.isEmpty()) {
                            storageCard.addView(
                                    Ui.heading(a, a.getString(R.string.setp_storage_folders)));
                            for (JSONObject folder : summary.folders) {
                                String fPath = folder.optString("path");
                                int count = folder.optInt("projects", 0);
                                SettingsUi.factRow(
                                        a,
                                        storageCard,
                                        fPath,
                                        a.getString(R.string.setp_storage_projects_count, count));
                            }
                        }
                    } else {
                        SettingsUi.desktopScopeNote(
                                a, storageCard, a.getString(R.string.setp_storage_mobile_note));
                    }

                    a.content.addView(
                            Ui.heading(a, a.getString(R.string.setp_storage_all_projects)));
                    JSONObject projResp = bundle.optJSONObject("projects");
                    if (projResp != null) {
                        new SettingsPersonalSections(a)
                                .renderProjects(projResp.optJSONArray("projects"), true);
                    } else {
                        a.note(
                                bundle.optString(
                                        "projects_error", a.getString(R.string.session_empty)));
                    }
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- Server Status / Health

    void renderHealth() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    bundle.put("health", a.api.getFresh("/api/health"));
                    try {
                        bundle.put("setup_status", a.api.get("/api/setup/status"));
                    } catch (ApiException e) {
                        bundle.put("status_mobile_scope", SettingsUi.isMobileScopeError(e));
                    } catch (Exception ignored) {
                    }
                    try {
                        bundle.put("server_settings", a.api.get("/api/server/settings"));
                    } catch (ApiException e) {
                        bundle.put("server_mobile_scope", SettingsUi.isMobileScopeError(e));
                    } catch (Exception ignored) {
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    JSONObject health = bundle.optJSONObject("health");
                    boolean ok = health != null && health.optBoolean("ok", true);
                    LinearLayout liveCard =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.setp_health_live),
                                    null,
                                    ok
                                            ? a.getString(R.string.setp_status_ok)
                                            : a.getString(R.string.setp_status_warn),
                                    ok ? Ui.ok(a) : Ui.warn(a),
                                    ok ? Ui.okSoft(a) : Ui.warnSoft(a));
                    if (health != null) {
                        SettingsUi.factRow(a, liveCard, "status", health.optString("status", ok ? "ok" : "error"));
                        SettingsUi.factRow(a, liveCard, "version", health.optString("version"));
                        SettingsUi.factRow(a, liveCard, "service", health.optString("service"));
                        SettingsUi.factRow(a, liveCard, "server", a.session.serverUrl);
                    }

                    // Dependency checks
                    LinearLayout checksCard =
                            SettingsUi.sectionCard(
                                    a, a.getString(R.string.setp_health_checks_title), null);
                    JSONObject status = bundle.optJSONObject("setup_status");
                    if (status != null) {
                        JSONArray checks = status.optJSONArray("checks");
                        for (JSONObject c : SessionThread.objects(checks)) {
                            boolean pass = c.optBoolean("ok");
                            SettingsUi.factRow(
                                    a,
                                    checksCard,
                                    c.optString("label", c.optString("id")),
                                    (pass ? "✓ " : "⚠ ") + c.optString("detail", pass ? "OK" : ""));
                        }
                    } else {
                        SettingsUi.desktopScopeNote(
                                a, checksCard, a.getString(R.string.setp_health_mobile_note));
                    }

                    // Server environment & global assistant
                    JSONObject ss = bundle.optJSONObject("server_settings");
                    if (ss != null) {
                        JSONObject env = ss.optJSONObject("environment");
                        if (env != null) {
                            LinearLayout envCard =
                                    SettingsUi.sectionCard(
                                            a, a.getString(R.string.setp_health_server_env), null);
                            SettingsUi.factRow(a, envCard, "mode", env.optString("mode"));
                            SettingsUi.factRow(a, envCard, "platform", env.optString("platform"));
                            SettingsUi.factRow(a, envCard, "version", env.optString("version"));
                            SettingsUi.factRow(a, envCard, "projects_root", env.optString("projects_root"));
                        }
                        JSONObject ast = ss.optJSONObject("assistant");
                        if (ast != null) {
                            LinearLayout astCard =
                                    SettingsUi.sectionCard(
                                            a,
                                            a.getString(R.string.setp_health_global_assistant),
                                            null);
                            SettingsUi.factRow(a, astCard, a.getString(R.string.prefs_base_url), ast.optString("base_url"));
                            SettingsUi.factRow(a, astCard, a.getString(R.string.prefs_model), ast.optString("model"));
                            SettingsUi.factRow(a, astCard, a.getString(R.string.prefs_effort), ast.optString("reasoning_effort"));
                            SettingsUi.factRow(
                                    a,
                                    astCard,
                                    a.getString(R.string.setp_agents_api_key),
                                    ast.optBoolean("has_key") ? ast.optString("key_source", "set") : "none");
                        }
                    }
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- Providers

    void renderProviders() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    try {
                        bundle.put("presets", a.api.get("/api/agent-sessions/presets"));
                    } catch (Exception ignored) {
                    }
                    try {
                        bundle.put("providers", a.api.get("/api/providers"));
                    } catch (ApiException e) {
                        bundle.put("prov_mobile_scope", SettingsUi.isMobileScopeError(e));
                    } catch (Exception ignored) {
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    JSONObject provResp = bundle.optJSONObject("providers");
                    JSONObject presetsResp = bundle.optJSONObject("presets");
                    LinearLayout card =
                            SettingsUi.sectionCard(
                                    a, a.getString(R.string.setp_providers_presets_title), null);
                    JSONArray list =
                            provResp != null
                                    ? provResp.optJSONArray("providers")
                                    : (presetsResp == null
                                            ? null
                                            : presetsResp.optJSONArray("presets"));
                    List<JSONObject> items = SessionThread.objects(list);
                    if (items.isEmpty()) {
                        card.addView(Ui.small(a, a.getString(R.string.session_empty)));
                    }
                    for (JSONObject p : items) {
                        String id = p.optString("id");
                        String name = p.optString("label", Labels.of(a, id));
                        boolean avail =
                                p.has("installed")
                                        ? p.optBoolean("installed")
                                        : p.optBoolean("available");
                        String model = p.optString("default_model", p.optString("version", ""));
                        String status =
                                a.getString(
                                                avail
                                                        ? R.string.setp_providers_available
                                                        : R.string.setp_providers_unavailable)
                                        + (model.isEmpty() ? "" : " · " + model);
                        SettingsUi.factRow(a, card, name, status);
                    }

                    if (provResp == null) {
                        SettingsUi.desktopScopeNote(
                                a, card, a.getString(R.string.setp_providers_server_note));
                    }
                    SettingsUi.actionButton(
                            a,
                            card,
                            a.getString(R.string.prefs_model_accounts),
                            false,
                            false,
                            SettingsUi.openTab(a, "projectModelAccounts"));
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- GPU

    void renderGpu() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    try {
                        bundle.put("dashboard", a.api.get("/api/gpu/dashboard"));
                    } catch (Exception e) {
                        bundle.put("dash_error", e.getMessage());
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    JSONObject dash = bundle.optJSONObject("dashboard");
                    List<JSONObject> servers =
                            SessionThread.objects(
                                    dash == null ? null : dash.optJSONArray("servers"));
                    List<JSONObject> jobs =
                            SessionThread.objects(dash == null ? null : dash.optJSONArray("jobs"));
                    int totalGpus = 0;
                    for (JSONObject s : servers) {
                        JSONArray gpus = s.optJSONArray("gpus");
                        if (gpus != null) totalGpus += gpus.length();
                    }
                    int activeJobs = 0;
                    for (JSONObject j : jobs) {
                        String st = j.optString("status");
                        if ("queued".equals(st) || "starting".equals(st) || "running".equals(st)) {
                            activeJobs++;
                        }
                    }

                    LinearLayout card =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.nav_gpu),
                                    dash == null
                                            ? bundle.optString("dash_error")
                                            : a.getString(
                                                    R.string.setp_gpu_servers_summary,
                                                    servers.size(),
                                                    totalGpus,
                                                    activeJobs));

                    for (JSONObject s : servers) {
                        String name = s.optString("name", s.optString("server"));
                        String host = s.optString("host");
                        int gCount = s.optJSONArray("gpus") == null ? 0 : s.optJSONArray("gpus").length();
                        SettingsUi.factRow(
                                a, card, name, (host.isEmpty() ? "" : host + " · ") + gCount + " GPU");
                    }

                    SettingsUi.actionButton(
                            a,
                            card,
                            a.getString(R.string.setp_gpu_open_board),
                            true,
                            false,
                            Async.start(a, 
                                            ShellActivity.intent(a, ShellActivity.TAB_GPU)
                                                    .setFlags(0)));
                    SettingsUi.desktopScopeNote(a, card, a.getString(R.string.setp_gpu_host_note));
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- Remote Access

    void renderRemoteAccess() {
        a.load(
                "/api/mobile/session",
                ms -> {
                    LinearLayout card =
                            SettingsUi.sectionCard(
                                    a, a.getString(R.string.setp_remote_access_conn), null);
                    SettingsUi.factRow(a, card, a.getString(R.string.setp_account_server), a.session.serverUrl);
                    JSONObject conn = ms.optJSONObject("connection");
                    if (conn != null) {
                        SettingsUi.factRow(a, card, "Mode", conn.optString("mode"));
                        SettingsUi.factRow(
                                a,
                                card,
                                "HTTPS",
                                PairingLink.isHttps(a.session.serverUrl) ? "Yes" : "No");
                        SettingsUi.factRow(
                                a,
                                card,
                                "Auth required",
                                conn.optBoolean("auth_required") ? "Yes" : "No");
                        if (!conn.optString("public_url").isEmpty()
                                && !"null".equals(conn.optString("public_url"))) {
                            SettingsUi.factRow(a, card, "Public URL", conn.optString("public_url"));
                        }
                    }
                    SettingsUi.desktopScopeNote(
                            a, card, a.getString(R.string.setp_remote_access_mobile_note));
                });
    }

    // ------------------------------------------------------------- Cloudflare Tunnel

    void renderTunnel() {
        ServerEntry entry = Accounts.servers(a).get(a.session.serverUrl);
        boolean isTunnel = entry != null && entry.isTunnel();
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_tab_tunnel),
                        a.getString(
                                isTunnel
                                        ? R.string.setp_tunnel_active_note
                                        : R.string.setp_tunnel_not_tunnel),
                        isTunnel ? "Tunnel" : null,
                        Ui.ok(a),
                        Ui.okSoft(a));
        SettingsUi.factRow(a, card, a.getString(R.string.setp_account_server), a.session.serverUrl);
        if (isTunnel) {
            SettingsUi.actionButton(
                    a,
                    card,
                    a.getString(R.string.setp_tunnel_relink),
                    false,
                    false,
                    () -> {
                        a.startActivity(MainActivity.relink(a, entry.getUrl()));
                        a.finish();
                    });
        }
        SettingsUi.desktopScopeNote(a, card, a.getString(R.string.setp_tunnel_mobile_note));
    }
}
