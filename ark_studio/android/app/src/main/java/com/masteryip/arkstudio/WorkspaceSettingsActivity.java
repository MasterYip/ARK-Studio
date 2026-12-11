/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.text.InputFilter;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.function.Consumer;

/** Native Settings workspace with full tab/section parity against web/js/settings-tabs.js. */
public final class WorkspaceSettingsActivity extends BaseActivity {
    static final int AVATAR_PICK = 2308;

    String tab;
    String agentsView;
    int generation;
    SessionDialogs dialogs;
    private String settingsQuery = "";
    private SettingsNavigation nav;
    private String previousQuery = "";
    boolean adminAccount;
    boolean manageMembers;

    private SettingsGraphSection graphSection;

    static final String[] PAGES = {
        "common",
        "profile",
        "display",
        "graphs",
        "notifications",
        "input",
        "plugins",
        "projects",
        "tokens",
        "mobile",
        "project",
        "lines",
        "schedules",
        "agents",
        "data",
        "trash",
        "members",
        "resources",
        "admin",
        "storage",
        "health",
        "providers",
        "gpu",
        "remoteAccess",
        "tunnel",
        "app",
        "browser",
        "about",
        // Direct sub-section routes kept for deep links and backward compatibility
        "notifyPermission",
        "othersReviews",
        "homeFilter",
        "guidance",
        "experimental",
        "markers",
        "projectAgents",
        "projectAssistant",
        "projectModelAccounts",
        "skills",
        "worktrees",
        "archiveProject",
        "deleteProject"
    };

    private static final int[] TITLES = {
        R.string.web_settings_tab_common,
        R.string.web_settings_tab_profile,
        R.string.web_settings_tab_display,
        R.string.web_settings_tab_graphs,
        R.string.web_settings_tab_notifications,
        R.string.setp_tab_input,
        R.string.setp_tab_plugins,
        R.string.switch_project,
        R.string.setp_tab_tokens,
        R.string.web_settings_tab_mobile,
        R.string.prefs_project,
        R.string.prefs_lines,
        R.string.prefs_schedules,
        R.string.setp_tab_agents,
        R.string.prefs_data,
        R.string.prefs_trash,
        R.string.web_settings_tab_members,
        R.string.shell_resources,
        R.string.prefs_org,
        R.string.setp_tab_storage,
        R.string.web_settings_tab_health,
        R.string.setp_tab_providers,
        R.string.nav_gpu,
        R.string.setp_tab_remote_access,
        R.string.setp_tab_tunnel,
        R.string.prefs_device,
        R.string.setp_tab_browser,
        R.string.prefs_about,
        // Direct sub-section titles
        R.string.notify_settings,
        R.string.prefs_other_reviews,
        R.string.prefs_home_filter,
        R.string.guide_tour_title,
        R.string.prefs_experiments,
        R.string.prefs_markers,
        R.string.prefs_project_agents,
        R.string.prefs_project_assistant,
        R.string.prefs_model_accounts,
        R.string.prefs_skills,
        R.string.prefs_worktrees,
        R.string.prefs_archive,
        R.string.prefs_delete_project
    };

    public static Intent intent(Context context, String route) {
        if ("notifyPermission".equals(tabOf(route))) {
            return NotifySettingsActivity.intent(context);
        }
        return new Intent(context, WorkspaceSettingsActivity.class).putExtra("route", route);
    }

    private static String rawIdOf(String route) {
        String value = route == null ? "" : route.trim();
        int query = value.indexOf('?');
        String path = query < 0 ? value : value.substring(0, query);
        String queryValue = "";
        if (query >= 0) {
            for (String pair : value.substring(query + 1).split("&")) {
                String[] parts = pair.split("=", 2);
                if (parts.length == 2 && "settings".equals(parts[0])) {
                    try {
                        queryValue = java.net.URLDecoder.decode(parts[1], "UTF-8");
                    } catch (java.io.UnsupportedEncodingException
                            | IllegalArgumentException ignored) {
                        queryValue = "";
                    }
                    break;
                }
            }
        }
        return queryValue.isEmpty() ? path.replaceFirst("^#?/settings/?", "") : queryValue;
    }

    static String viewOf(String route) {
        switch (rawIdOf(route)) {
            case "assistant":
            case "personalAI":
            case "personalAgents":
            case "personalAgentRules":
            case "assistantAccess":
                return "mine";
            default:
                return "";
        }
    }

    static String tabOf(String route) {
        String value = rawIdOf(route);
        switch (value) {
            case "overview":
                return "common";
            case "account":
            case "environment":
                return "profile";
            case "uiTheme":
            case "appearanceOverride":
            case "appearance":
            case "browserTheme":
            case "myOverrides":
                return "display";
            case "graph":
            case "graphOverride":
                return "graphs";
            case "shortcuts":
                return "input";
            case "advanced":
                return "experimental";
            case "myProjects":
                return "projects";
            case "agentAccess":
            case "tokenAccess":
                return "tokens";
            case "access":
                return "mobile";
            case "agentRules":
            case "assistant":
            case "personalAI":
            case "personalAgents":
            case "personalAgentRules":
            case "assistantAccess":
                return "agents";
            case "sessionUploads":
            case "blackbox":
                return "data";
            case "setup":
            case "setupResources":
                return "resources";
            case "organization":
            case "inviteSignup":
                return "admin";
            case "projectStorage":
            case "allProjects":
                return "storage";
            case "serverEnv":
            case "globalAssistant":
            case "serverAssistant":
                return "health";
            case "device":
                return "app";
            case "cache":
            case "remote":
                return "browser";
        }
        for (String page : PAGES) {
            if (page.equals(value)) return page;
        }
        return "common";
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        String initialRoute = getIntent().getStringExtra("route");
        if (state == null) {
            tab = tabOf(initialRoute);
            String initialView = viewOf(initialRoute);
            agentsView = initialView.isEmpty() ? null : initialView;
        } else {
            tab = state.getString("tab", "common");
            agentsView = state.getString("agentsView");
            settingsQuery = state.getString("settingsQuery", "");
            previousQuery = state.getString("previousQuery", "");
        }
        dialogs = new SessionDialogs(this);
        graphSection = new SettingsGraphSection(this);
        buildWorkspaceFrame(getString(R.string.web_settings), MobileWorkspaceBar.Workspace.SETTINGS);
        getOnBackPressedDispatcher().addCallback(this, new androidx.activity.OnBackPressedCallback(true) {
            @Override public void handleOnBackPressed() { handleSettingsBack(); }
        });
        nav = new SettingsNavigation(this);
        root.addView(nav.strip, root.indexOfChild(stage), Ui.lp(Ui.MATCH, Ui.WRAP));
        root.setFocusableInTouchMode(true);
        content.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 10), Ui.dp(this, 24));
        manageMembers = !session.isReadOnly() && "admin".equals(session.projectAccess);
        Async.run(
                this,
                () -> api.get("/api/bootstrap"),
                data -> {
                    JSONObject actor = data.optJSONObject("session");
                    JSONObject org = data.optJSONObject("org");
                    adminAccount =
                            (org != null
                                            && (org.optBoolean("is_admin")
                                                    || "owner".equals(org.optString("role"))))
                                    || (actor != null
                                            && (actor.optBoolean("is_admin")
                                                    || actor.optBoolean("local")
                                                    || "owner".equals(actor.optString("role"))));
                    manageMembers |=
                            !session.isReadOnly()
                                    && actor != null
                                    && "admin".equals(actor.optString("project_permission"));
                    nav.render(tab, settingsQuery, false);
                    if ("common".equals(tab) && settingsQuery.isEmpty()) reload();
                },
                e -> {});
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (ready() && tab != null) reload();
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putString("tab", tab);
        if (agentsView != null) out.putString("agentsView", agentsView);
        out.putString("settingsQuery", settingsQuery);
        out.putString("previousQuery", previousQuery);
    }

    @Override
    public boolean onKeyDown(int keyCode, android.view.KeyEvent event) {
        if (event.isCtrlPressed() && keyCode == android.view.KeyEvent.KEYCODE_F) {
            nav.strip.scrollTo(0, 0);
            nav.search.requestFocus();
            nav.search.selectAll();
            return true;
        }
        if (keyCode == android.view.KeyEvent.KEYCODE_ESCAPE) {
            getOnBackPressedDispatcher().onBackPressed();
            return true;
        }
        return super.onKeyDown(keyCode, event);
    }

    private void handleSettingsBack() {
        if (!settingsQuery.isEmpty()) { resetServerListBackGate(); searchSettings(""); }
        else if (!previousQuery.isEmpty()) {
            resetServerListBackGate(); settingsQuery = previousQuery; previousQuery = ""; tab = "common"; reload();
        } else if (!"common".equals(tab)) { resetServerListBackGate(); show("common"); }
        else if (isWorkspaceFrame()) handleBackToServerList();
        else finish();
    }

    @Override
    boolean reopenActiveWorkspace() {
        return !"common".equals(tab);
    }

    @Override
    protected String workspaceWebRoute() {
        return "#/settings/" + tab;
    }

    void show(String next) {
        tab = next;
        scroll.scrollTo(0, 0);
        reload();
    }

    int title(String page) {
        for (int i = 0; i < PAGES.length; i++) {
            if (PAGES[i].equals(page)) return TITLES[i];
        }
        return R.string.web_settings;
    }

    @Override
    protected void reload() {
        generation++;
        doneRefreshing();
        content.removeAllViews();
        titleView.setText(R.string.web_settings);
        nav.render(tab, settingsQuery, false);
        if (!settingsQuery.trim().isEmpty()) {
            nav.results(settingsQuery);
            return;
        }
        settingsHeading(tab);
        switch (tab) {
            case "profile":
                new SettingsPersonalSections(this).renderProfile();
                break;
            case "display":
                new SettingsAppearanceSection(this).renderAll();
                break;
            case "graphs":
                graphSection.load();
                break;
            case "notifications":
                notifications();
                break;
            case "input":
                new SettingsPersonalSections(this).renderInput();
                break;
            case "plugins":
                new SettingsPersonalSections(this).renderPlugins();
                break;
            case "projects":
                load(
                        "/api/projects",
                        data ->
                                new SettingsPersonalSections(this)
                                        .renderProjects(data.optJSONArray("projects"), false));
                break;
            case "tokens":
                new SettingsPersonalSections(this).renderTokens();
                break;
            case "mobile":
                new SettingsPersonalSections(this).renderMobile();
                break;
            case "project":
                load("/api/project", this::project);
                break;
            case "lines":
                new SettingsProjectSections(this).renderLinesAndMarkers();
                break;
            case "markers":
                load(
                        "/api/project/settings",
                        data ->
                                new SettingsProjectSections(this)
                                        .renderMarkersCard(data.optJSONObject("settings")));
                break;
            case "schedules":
                load(
                        "/api/project/schedules",
                        data -> new ScheduleSettings(this, data).render(data));
                break;
            case "agents":
                String view =
                        agentsView != null
                                ? agentsView
                                : (manageMembers || adminAccount ? "project" : "mine");
                new SettingsAgentSections(this).renderAgentsTab(view);
                break;
            case "projectAgents":
                load(
                        "/api/project/settings",
                        data ->
                                new SettingsAgentSections(this)
                                        .renderProjectAgentsCard(data.optJSONObject("settings")));
                break;
            case "projectAssistant":
                load(
                        "/api/project/settings",
                        data ->
                                new SettingsAgentSections(this)
                                        .renderProjectAssistantCard(
                                                data.optJSONObject("settings")));
                break;
            case "projectModelAccounts":
                load(
                        "/api/project/model-accounts",
                        data -> new SettingsAgentSections(this).renderModelAccountsCard(data));
                break;
            case "skills":
                load(
                        "/api/skills",
                        data -> new SettingsAgentSections(this).renderSkillsCard(data));
                break;
            case "worktrees":
                load(
                        "/api/worktrees",
                        data -> new SettingsAgentSections(this).renderWorktreesCard(data));
                break;
            case "data":
                new SettingsProjectSections(this).renderData();
                break;
            case "archiveProject":
            case "deleteProject":
                load("/api/bootstrap", this::projectLifecycle);
                break;
            case "trash":
                load(
                        "/api/trash",
                        data ->
                                new SettingsProjectSections(this)
                                        .renderTrash(data.optJSONArray("units")));
                break;
            case "members":
                new SettingsProjectSections(this).renderMembers();
                break;
            case "resources":
                new SettingsProjectSections(this).renderResources();
                break;
            case "admin":
                new SettingsAdminSections(this).renderAdmin();
                break;
            case "storage":
                new SettingsAdminSections(this).renderStorage();
                break;
            case "health":
                new SettingsAdminSections(this).renderHealth();
                break;
            case "providers":
                new SettingsAdminSections(this).renderProviders();
                break;
            case "gpu":
                new SettingsAdminSections(this).renderGpu();
                break;
            case "remoteAccess":
                new SettingsAdminSections(this).renderRemoteAccess();
                break;
            case "tunnel":
                new SettingsAdminSections(this).renderTunnel();
                break;
            case "app":
                new SettingsDeviceSections(this).renderApp();
                break;
            case "browser":
                new SettingsDeviceSections(this).renderBrowser();
                break;
            case "about":
                new SettingsDeviceSections(this).renderAbout();
                break;
            case "guidance":
                NativeGuide.settings(this);
                break;
            case "othersReviews":
                load("/api/me", data -> othersReviewsOnly(data.optJSONObject("profile")));
                break;
            case "homeFilter":
                load(
                        "/api/me",
                        data ->
                                new SettingsAppearanceSection(this)
                                        .renderHomeFilterOnly(data.optJSONObject("profile")));
                break;
            case "experimental":
                load(
                        "/api/me",
                        data ->
                                new SettingsPersonalSections(this)
                                        .renderExperimentalOnly(data.optJSONObject("profile")));
                break;
            default:
                common();
        }
    }

    void searchSettings(String query) {
        settingsQuery = query;
        scroll.scrollTo(0, 0);
        reload();
    }

    void openSetting(String page) {
        if ("notifyPermission".equals(page)) {
            startActivity(intent(this, page));
            return;
        }
        if (!settingsQuery.isEmpty()) previousQuery = settingsQuery;
        settingsQuery = "";
        show(page);
        nav.render(tab, "", true);
    }

    String hint(String page) {
        switch (page) {
            case "common":
                return getString(R.string.web_settings_tab_common_hint);
            case "profile":
                return getString(R.string.web_settings_tab_profile_hint);
            case "display":
                return getString(R.string.web_settings_tab_display_hint);
            case "graphs":
                return getString(R.string.web_settings_tab_graphs_hint);
            case "notifications":
                return getString(R.string.web_settings_tab_notifications_hint);
            case "input":
                return getString(R.string.setp_tab_input_hint);
            case "plugins":
                return getString(R.string.setp_tab_plugins_hint);
            case "projects":
                return getString(R.string.setp_tab_projects_hint);
            case "tokens":
                return getString(R.string.setp_tab_tokens_hint);
            case "mobile":
                return getString(R.string.web_settings_tab_mobile_hint);
            case "lines":
                return getString(R.string.setp_tab_lines_hint);
            case "schedules":
                return getString(R.string.setp_tab_schedules_hint);
            case "agents":
                return getString(R.string.setp_tab_agents_hint);
            case "data":
                return getString(R.string.setp_tab_data_hint);
            case "trash":
                return getString(R.string.web_trash_hint);
            case "members":
                return getString(R.string.web_settings_tab_members_hint);
            case "resources":
                return getString(R.string.setp_tab_resources_hint);
            case "admin":
                return getString(R.string.setp_tab_admin_hint);
            case "storage":
                return getString(R.string.setp_tab_storage_hint);
            case "health":
                return getString(R.string.web_settings_tab_health_hint);
            case "providers":
                return getString(R.string.setp_tab_providers_hint);
            case "gpu":
                return getString(R.string.setp_tab_gpu_hint);
            case "remoteAccess":
                return getString(R.string.setp_tab_remote_access_hint);
            case "tunnel":
                return getString(R.string.setp_tab_tunnel_hint);
            case "app":
                return getString(R.string.setp_tab_app_hint);
            case "browser":
                return getString(R.string.setp_tab_browser_hint);
            case "about":
                return getString(R.string.setp_tab_about_hint);
            default:
                return "";
        }
    }

    void settingsHeading(String page) {
        int scope = nav.scopeOf(page);
        String context = getString(scope);
        if (scope == R.string.prefs_project) context += " · " + session.projectName;
        else if (scope == R.string.prefs_personal)
            context += " · " + android.net.Uri.parse(session.serverUrl).getAuthority();
        content.addView(Ui.small(this, context));
        content.addView(Ui.label(this, getString(title(page)), 20, Ui.text(this), true));
        if (!hint(page).isEmpty())
            content.addView(
                    Ui.label(this, hint(page), 13, Ui.muted(this), false),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 5));
        content.addView(
                Ui.divider(this), Ui.margins(this, Ui.MATCH, Ui.dp(this, 1), 0, 9, 0, 12));
    }

    private void common() {
        LinearLayout list = Ui.column(this);
        list.setBackground(Ui.rounded(Ui.cardColor(this), Ui.border(this), this, 10));
        list.setClipToOutline(true);
        content.addView(list);
        boolean dark =
                (getResources().getConfiguration().uiMode
                                & android.content.res.Configuration.UI_MODE_NIGHT_MASK)
                        == android.content.res.Configuration.UI_MODE_NIGHT_YES;
        String language = AppLanguage.displayLabel(this);
        settingsLink(
                list,
                R.drawable.ic_web_sun,
                getString(R.string.web_settings_overview_language_theme),
                language + " · " + getString(dark ? R.string.prefs_dark : R.string.prefs_light),
                () -> openSetting("display"));
        if (!session.projectId.isEmpty())
            settingsLink(
                    list,
                    R.drawable.ic_web_message,
                    getString(R.string.web_settings_common_assistant),
                    getString(R.string.web_settings_common_assistant_hint),
                    () -> {
                        agentsView = "mine";
                        openSetting("agents");
                    });
        if (manageMembers)
            settingsLink(
                    list,
                    R.drawable.ic_web_user,
                    getString(R.string.web_settings_common_invite),
                    getString(R.string.web_settings_common_invite_hint),
                    () -> openSetting("members"));
        if (adminAccount)
            settingsLink(
                    list,
                    R.drawable.ic_web_activity,
                    getString(title("health")),
                    hint("health"),
                    () -> openSetting("health"));
        settingsLink(
                list,
                R.drawable.ic_web_smartphone,
                getString(R.string.web_settings_common_mobile),
                hint("mobile"),
                () -> openSetting("mobile"));
        settingsLink(
                list,
                R.drawable.ic_web_key,
                getString(R.string.web_settings_overview_agent_access),
                getString(R.string.web_settings_overview_agent_access_hint),
                () -> openSetting("tokens"));
        settingsLink(
                list,
                R.drawable.ic_web_command,
                getString(R.string.web_settings_shortcuts),
                getString(R.string.web_settings_common_shortcuts_hint),
                () -> openSetting("input"));
        if (!session.isReadOnly() && !session.projectId.isEmpty())
            settingsLink(
                    list,
                    R.drawable.ic_web_trash,
                    getString(R.string.web_trash_title),
                    getString(R.string.web_trash_hint),
                    () -> openSetting("trash"));
        settingsLink(
                list,
                R.drawable.ic_web_play,
                getString(R.string.guide_tour_title),
                getString(R.string.guide_settings_overview_guide_hint),
                () -> openSetting("guidance"));
        settingsLink(
                list,
                R.drawable.ic_web_settings,
                getString(R.string.setp_tab_browser),
                getString(R.string.setp_tab_browser_hint),
                () -> openSetting("browser"));
        settingsLink(
                list,
                R.drawable.ic_web_smartphone,
                getString(R.string.prefs_device),
                getString(R.string.prefs_mobile_panel),
                () -> openSetting("app"));
        settingsLink(
                list,
                R.drawable.ic_web_overview,
                getString(R.string.prefs_about),
                BuildConfig.VERSION_NAME,
                () -> openSetting("about"));
    }

    void settingsLink(
            LinearLayout list, int icon, String label, String detail, Runnable action) {
        if (list.getChildCount() > 0) list.addView(Ui.divider(this));
        LinearLayout line = Ui.row(this);
        line.setGravity(android.view.Gravity.CENTER_VERTICAL);
        line.setPadding(Ui.dp(this, 14), Ui.dp(this, 11), Ui.dp(this, 14), Ui.dp(this, 11));
        line.setMinimumHeight(Ui.dp(this, 55));
        if (icon != 0) {
            android.widget.ImageView img = new android.widget.ImageView(this);
            img.setImageResource(icon);
            img.setColorFilter(Ui.accent(this));
            line.addView(img, Ui.margins(this, Ui.dp(this, 16), Ui.dp(this, 16), 0, 0, 12, 0));
        }
        LinearLayout copy = Ui.column(this);
        copy.addView(Ui.label(this, label, 14, Ui.text(this), true));
        if (!detail.isEmpty()) {
            TextView summary = Ui.label(this, detail, 12, Ui.muted(this), false);
            summary.setSingleLine(false);
            summary.setEllipsize(null);
            copy.addView(summary, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        line.addView(copy, Ui.lp(0, Ui.WRAP, 1));
        line.addView(Ui.label(this, "›", 19, Ui.muted(this), false));
        Ui.clickable(line, v -> action.run());
        list.addView(line);
    }

    /** Index translated keywords for every settings page so Search finds all sections. */
    String[] searchEntries(String page) {
        int[] labels;
        switch (page) {
            case "profile":
                labels =
                        new int[] {
                            R.string.prefs_name,
                            R.string.prefs_bio,
                            R.string.prefs_email,
                            R.string.prefs_avatar,
                            R.string.setp_account_title,
                            R.string.setp_env_title,
                            R.string.sign_out
                        };
                break;
            case "display":
                labels =
                        new int[] {
                            R.string.prefs_theme,
                            R.string.prefs_system,
                            R.string.prefs_light,
                            R.string.prefs_dark,
                            R.string.language,
                            R.string.setp_display_high_contrast,
                            R.string.setp_display_dark_soft,
                            R.string.setp_palette_title,
                            R.string.prefs_home_filter,
                            R.string.prefs_home_limit,
                            R.string.prefs_home_days
                        };
                break;
            case "graphs":
                labels =
                        new int[] {
                            R.string.web_settings_repulsion,
                            R.string.web_settings_distance,
                            R.string.web_settings_gravity,
                            R.string.web_settings_damping,
                            R.string.setp_graphs_cluster,
                            R.string.setp_arrows_title,
                            R.string.setp_gd_title,
                            R.string.setp_graphs_mind,
                            R.string.setp_graphs_local
                        };
                break;
            case "notifications":
                labels =
                        new int[] {
                            R.string.notify_settings,
                            R.string.prefs_done,
                            R.string.prefs_error,
                            R.string.prefs_waiting,
                            R.string.prefs_other_reviews
                        };
                break;
            case "input":
                labels =
                        new int[] {
                            R.string.setp_editor_title,
                            R.string.setp_editor_view_first,
                            R.string.setp_shortcuts_title,
                            R.string.guide_tour_title,
                            R.string.prefs_experiments,
                            R.string.prefs_agent_messages
                        };
                break;
            case "plugins":
                labels =
                        new int[] {
                            R.string.setp_plugins_builtin,
                            R.string.setp_plugins_mine,
                            R.string.setp_plugins_opt_in
                        };
                break;
            case "projects":
                labels =
                        new int[] {
                            R.string.switch_project,
                            R.string.setp_projects_export,
                            R.string.prefs_archive
                        };
                break;
            case "tokens":
                labels =
                        new int[] {
                            R.string.setp_tokens_agent_title,
                            R.string.setp_tokens_inbox_title,
                            R.string.web_settings_overview_agent_access
                        };
                break;
            case "mobile":
                labels =
                        new int[] {
                            R.string.setp_mobile_session_title,
                            R.string.setp_mobile_apps_title,
                            R.string.update_title,
                            R.string.prefs_mobile_panel
                        };
                break;
            case "project":
                labels = new int[] {R.string.prefs_name, R.string.prefs_description};
                break;
            case "lines":
                labels =
                        new int[] {
                            R.string.prefs_lines,
                            R.string.prefs_markers,
                            R.string.setp_markers_add_group
                        };
                break;
            case "schedules":
                labels = new int[] {R.string.prefs_schedules, R.string.sc_templates};
                break;
            case "agents":
                labels =
                        new int[] {
                            R.string.prefs_project_agents,
                            R.string.prefs_model_accounts,
                            R.string.setp_agents_rules_project,
                            R.string.setp_agents_rules_personal,
                            R.string.prefs_project_assistant,
                            R.string.setp_agents_personal_assistant,
                            R.string.prefs_skills,
                            R.string.prefs_worktrees
                        };
                break;
            case "data":
                labels =
                        new int[] {
                            R.string.prefs_uploads,
                            R.string.menu_export,
                            R.string.setp_data_blackbox_title,
                            R.string.prefs_trash,
                            R.string.prefs_archive,
                            R.string.prefs_delete_project
                        };
                break;
            case "trash":
                labels =
                        new int[] {
                            R.string.prefs_restore,
                            R.string.prefs_purge,
                            R.string.prefs_empty_trash
                        };
                break;
            case "members":
                labels =
                        new int[] {
                            R.string.prefs_members, R.string.setp_members_invites_title
                        };
                break;
            case "resources":
                labels =
                        new int[] {
                            R.string.setp_res_project_layer,
                            R.string.setp_res_mine_layer,
                            R.string.setp_res_devices,
                            R.string.setp_res_open_graph
                        };
                break;
            case "admin":
                labels =
                        new int[] {
                            R.string.prefs_role,
                            R.string.prefs_members,
                            R.string.setp_admin_users_title,
                            R.string.setp_admin_invite_signup
                        };
                break;
            case "storage":
                labels =
                        new int[] {
                            R.string.setp_storage_root_title, R.string.setp_storage_all_projects
                        };
                break;
            case "health":
                labels =
                        new int[] {
                            R.string.setp_health_live,
                            R.string.setp_health_checks_title,
                            R.string.setp_health_server_env,
                            R.string.setp_health_global_assistant
                        };
                break;
            case "providers":
                labels =
                        new int[] {
                            R.string.setp_tab_providers,
                            R.string.setp_providers_presets_title,
                            R.string.prefs_model_accounts
                        };
                break;
            case "gpu":
                labels = new int[] {R.string.nav_gpu, R.string.setp_gpu_open_board};
                break;
            case "remoteAccess":
                labels =
                        new int[] {
                            R.string.setp_tab_remote_access, R.string.setp_remote_access_conn
                        };
                break;
            case "tunnel":
                labels = new int[] {R.string.setp_tab_tunnel, R.string.setp_tunnel_relink};
                break;
            case "app":
                labels =
                        new int[] {
                            R.string.app_mode_label,
                            R.string.app_mode_web,
                            R.string.app_mode_native,
                            R.string.account,
                            R.string.prefs_mobile_panel,
                            R.string.notify_settings,
                            R.string.update_title
                        };
                break;
            case "browser":
                labels =
                        new int[] {
                            R.string.setp_browser_notify_title,
                            R.string.setp_browser_cache_title,
                            R.string.setp_browser_cache_clear,
                            R.string.setp_browser_remote_title,
                            R.string.setp_browser_test_conn
                        };
                break;
            case "about":
                labels =
                        new int[] {
                            R.string.prefs_about,
                            R.string.setp_about_license,
                            R.string.setp_about_repo,
                            R.string.setp_about_affiliations
                        };
                break;
            default:
                return new String[0];
        }
        String[] entries = new String[labels.length];
        for (int i = 0; i < labels.length; i++) entries[i] = getString(labels[i]);
        return entries;
    }

    void load(String path, Consumer<JSONObject> render) {
        int current = generation;
        if (content.getChildCount() == 0) showLoading();
        Async.run(
                this,
                () -> api.get(path),
                data -> {
                    if (current != generation) return;
                    content.removeAllViews();
                    settingsHeading(tab);
                    doneRefreshing();
                    render.accept(data);
                },
                err -> {
                    if (current == generation) showError(err);
                });
    }

    void note(String text) {
        TextView body = Ui.body(this, text);
        body.setTextIsSelectable(true);
        content.addView(body);
    }

    void row(String label, String detail, Runnable action) {
        LinearLayout row = Ui.card(this);
        row.addView(Ui.label(this, label, 15, Ui.text(this), true));
        if (!detail.isEmpty()) row.addView(Ui.small(this, detail));
        if (action != null) Ui.clickable(row, v -> action.run());
        content.addView(row);
    }

    void button(int label, Runnable action) {
        row(getString(label), "", action);
    }

    EditText field(LinearLayout form, int label, String initial, int max) {
        form.addView(Ui.small(this, getString(label)));
        EditText field = Ui.multiline(this, getString(label));
        field.setText(initial);
        field.setFilters(new InputFilter[] {new InputFilter.LengthFilter(max)});
        field.setEnabled(!session.isReadOnly());
        form.addView(field);
        return field;
    }

    void save(LinearLayout form, String path, Async.Work<JSONObject> fields) {
        if (session.isReadOnly()) return;
        Button save = Ui.button(this, getString(R.string.prefs_save), true, false);
        save.setOnClickListener(
                v -> {
                    save.setEnabled(false);
                    JSONObject body;
                    try {
                        body = fields.run();
                    } catch (Exception error) {
                        save.setEnabled(true);
                        toast(error.getMessage());
                        return;
                    }
                    Async.run(
                            this,
                            () -> api.patch(path, body),
                            ok -> {
                                save.setEnabled(true);
                                toast(getString(R.string.setp_saved));
                                reload();
                            },
                            err -> {
                                save.setEnabled(true);
                                toastError(err);
                            });
                });
        form.addView(save);
    }

    void changePref(String key, Object value, Runnable apply) {
        if (session.isReadOnly()) {
            apply.run();
            return;
        }
        call(
                () ->
                        api.patch(
                                "/api/me",
                                new JSONObject().put("prefs", new JSONObject().put(key, value))),
                ok -> apply.run());
    }

    void toggle(int label, boolean enabled, Runnable change) {
        row(
                getString(label),
                getString(enabled ? R.string.notify_state_on : R.string.notify_state_off),
                session.isReadOnly() ? null : change);
    }

    @Override
    protected void onActivityResult(int request, int result, Intent intent) {
        super.onActivityResult(request, result, intent);
        if (request != AVATAR_PICK
                || result != RESULT_OK
                || intent == null
                || intent.getData() == null
                || session.isReadOnly()) return;
        android.net.Uri uri = intent.getData();
        if (!"content".equals(uri.getScheme())) return;
        call(
                () -> {
                    android.graphics.BitmapFactory.Options options =
                            new android.graphics.BitmapFactory.Options();
                    options.inJustDecodeBounds = true;
                    try (java.io.InputStream stream = getContentResolver().openInputStream(uri)) {
                        android.graphics.BitmapFactory.decodeStream(stream, null, options);
                    }
                    if (options.outWidth <= 0 || options.outHeight <= 0)
                        throw new IllegalArgumentException(
                                getString(R.string.session_attach_invalid));
                    options.inJustDecodeBounds = false;
                    options.inSampleSize = 1;
                    while (Math.max(options.outWidth, options.outHeight) / options.inSampleSize
                            > 1024) options.inSampleSize *= 2;
                    android.graphics.Bitmap source;
                    try (java.io.InputStream stream = getContentResolver().openInputStream(uri)) {
                        source = android.graphics.BitmapFactory.decodeStream(stream, null, options);
                    }
                    if (source == null)
                        throw new IllegalArgumentException(
                                getString(R.string.session_attach_invalid));
                    int side = Math.min(source.getWidth(), source.getHeight()),
                            size = Math.min(side, 256);
                    android.graphics.Bitmap square =
                            android.graphics.Bitmap.createBitmap(
                                    source,
                                    (source.getWidth() - side) / 2,
                                    (source.getHeight() - side) / 2,
                                    side,
                                    side);
                    android.graphics.Bitmap image =
                            android.graphics.Bitmap.createScaledBitmap(square, size, size, true);
                    java.io.ByteArrayOutputStream bytes = new java.io.ByteArrayOutputStream();
                    boolean encoded =
                            image.compress(android.graphics.Bitmap.CompressFormat.JPEG, 88, bytes);
                    if (image != square) image.recycle();
                    if (square != source) square.recycle();
                    source.recycle();
                    if (!encoded || bytes.size() > 200 * 1024)
                        throw new IllegalArgumentException(
                                getString(R.string.session_attach_invalid));
                    String data =
                            "data:image/jpeg;base64,"
                                    + android.util.Base64.encodeToString(
                                            bytes.toByteArray(), android.util.Base64.NO_WRAP);
                    return api.post(
                            "/api/me/avatar",
                            new JSONObject().put("content_type", "image/jpeg").put("data", data));
                },
                ok -> reload());
    }

    private void notifications() {
        notificationControls(content);
        doneRefreshing();
    }

    void notificationControls(LinearLayout parent) {
        int current = generation;
        LinearLayout box = Ui.card(this);
        parent.addView(box);
        box.addView(
                Ui.label(
                        this,
                        getString(R.string.web_settings_notify_title),
                        15,
                        Ui.text(this),
                        true));
        box.addView(Ui.small(this, getString(R.string.web_settings_notify_lead)));
        final String[] keys = {"done_unread", "show_done_unread", "done", "error", "waiting"};
        final boolean[] defaults = {false, false, true, true, true};
        final int[] labels = {
            R.string.web_settings_notify_done_unread,
            R.string.web_settings_notify_show_done_unread,
            R.string.web_settings_notify_done,
            R.string.web_settings_notify_error,
            R.string.web_settings_notify_waiting
        };
        final int[] hints = {
            R.string.web_settings_notify_done_unread_hint,
            R.string.web_settings_notify_show_done_unread_hint,
            R.string.web_settings_notify_done_hint,
            R.string.web_settings_notify_error_hint,
            R.string.web_settings_notify_waiting_hint
        };
        Async.run(
                this,
                () -> api.get("/api/agent-sessions/notices"),
                data -> {
                    if (current != generation) return;
                    JSONObject prefs = data.optJSONObject("prefs");
                    final android.widget.CheckBox[] boxes = new android.widget.CheckBox[keys.length];
                    for (int i = 0; i < keys.length; i++) {
                        final int idx = i;
                        final String key = keys[i];
                        boolean checked = prefs == null ? defaults[i] : prefs.optBoolean(key, defaults[i]);
                        boxes[i] = notificationToggle(
                                box,
                                labels[i],
                                hints[i],
                                checked,
                                value -> {
                                    JSONObject patch = new JSONObject().put(key, value);
                                    if ("done_unread".equals(key) && !value) {
                                        patch.put("show_done_unread", false);
                                    } else if ("show_done_unread".equals(key) && value) {
                                        patch.put("done_unread", true);
                                    }
                                    JSONObject resp = api.post(
                                            "/api/agent-sessions/notices",
                                            new JSONObject().put("prefs", patch));
                                    BadgeStore.get().invalidate();
                                    SimpleFeedCache.invalidate();
                                    return resp;
                                },
                                ok -> {
                                    JSONObject updated = ok == null ? null : ok.optJSONObject("prefs");
                                    if (updated != null) {
                                        for (int k = 0; k < keys.length; k++) {
                                            if (boxes[k] != null && updated.has(keys[k])) {
                                                boxes[k].setChecked(updated.optBoolean(keys[k], defaults[k]));
                                            }
                                        }
                                    } else if (idx == 0 && !boxes[0].isChecked() && boxes[1] != null) {
                                        boxes[1].setChecked(false);
                                    } else if (idx == 1 && boxes[1].isChecked() && boxes[0] != null) {
                                        boxes[0].setChecked(true);
                                    }
                                });
                    }
                },
                err -> {
                    if (current == generation) box.addView(Ui.small(this, err.getMessage()));
                });
        LinearLayout account = Ui.card(this);
        parent.addView(account);
        Async.run(
                this,
                () -> api.get("/api/me"),
                data -> {
                    if (current != generation) return;
                    JSONObject profile = data.optJSONObject("profile");
                    JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
                    notificationToggle(
                            account,
                            R.string.prefs_other_reviews,
                            0,
                            prefs != null && prefs.optBoolean("highlight_others_reviews"),
                            value ->
                                    api.patch(
                                            "/api/me",
                                            new JSONObject()
                                                    .put(
                                                            "prefs",
                                                            new JSONObject()
                                                                    .put(
                                                                            "highlight_others_reviews",
                                                                            value))));
                },
                err -> {
                    if (current == generation) account.addView(Ui.small(this, err.getMessage()));
                });
        settingsLink(
                parent,
                R.drawable.ic_web_smartphone,
                getString(R.string.notify_settings),
                getString(R.string.prefs_device),
                () -> startActivity(NotifySettingsActivity.intent(this)));
    }

    private void othersReviewsOnly(JSONObject profile) {
        JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
        boolean on = prefs != null && prefs.optBoolean("highlight_others_reviews", false);
        toggle(
                R.string.prefs_other_reviews,
                on,
                () -> changePref("highlight_others_reviews", !on, this::reload));
    }

    private interface SaveFlag {
        JSONObject save(boolean enabled) throws Exception;
    }

    private android.widget.CheckBox notificationToggle(
            LinearLayout group, int label, int hint, boolean enabled, SaveFlag save) {
        return notificationToggle(group, label, hint, enabled, save, null);
    }

    private android.widget.CheckBox notificationToggle(
            LinearLayout group,
            int label,
            int hint,
            boolean enabled,
            SaveFlag save,
            java.util.function.Consumer<JSONObject> onSaved) {
        android.widget.CheckBox item = new android.widget.CheckBox(this);
        item.setText(label);
        item.setTextColor(Ui.text(this));
        item.setTextSize(14);
        item.setMinHeight(Ui.dp(this, 44));
        item.setChecked(enabled);
        item.setEnabled(!session.isReadOnly());
        group.addView(item);
        if (hint != 0) group.addView(Ui.small(this, getString(hint)));
        item.setOnClickListener(
                v -> {
                    boolean next = item.isChecked();
                    item.setEnabled(false);
                    Async.run(
                            this,
                            () -> save.save(next),
                            ok -> {
                                item.setEnabled(true);
                                if (onSaved != null) onSaved.accept(ok);
                            },
                            err -> {
                                item.setChecked(!next);
                                item.setEnabled(true);
                                toastError(err);
                            });
                });
        return item;
    }

    private void project(JSONObject result) {
        JSONObject p = result.optJSONObject("manifest");
        if (p == null) p = result.optJSONObject("project");
        if (p == null) p = result;
        LinearLayout form = Ui.card(this);
        content.addView(form);
        EditText name =
                field(form, R.string.prefs_name, p.optString("name", session.projectName), 120);
        EditText desc = field(form, R.string.prefs_description, p.optString("description"), 4000);
        save(
                form,
                "/api/project",
                () ->
                        new JSONObject()
                                .put("name", name.getText().toString().trim())
                                .put("description", desc.getText().toString().trim()));
    }

    private void projectLifecycle(JSONObject data) {
        JSONObject account = data.optJSONObject("session");
        if (session.isReadOnly()
                || account == null
                || !"admin".equals(account.optString("project_permission", session.projectAccess))
                || "ark-demo".equals(session.projectId)) {
            note(getString(R.string.prefs_restricted));
            return;
        }
        if ("deleteProject".equals(tab)) {
            row(
                    getString(R.string.prefs_delete_project),
                    session.projectName,
                    () ->
                            dialogs.prompt(
                                    R.string.prefs_confirm_name,
                                    "",
                                    name -> {
                                        if (!session.projectName.equals(name)) {
                                            toast(getString(R.string.prefs_confirm_name));
                                            return;
                                        }
                                        call(
                                                () ->
                                                        api.request(
                                                                "DELETE",
                                                                "/api/project",
                                                                new JSONObject().put("name", name)),
                                                ok -> {
                                                    startActivity(
                                                            ShellActivity.intent(
                                                                    this, ShellActivity.TAB_HOME));
                                                    finish();
                                                });
                                    }));
        } else {
            JSONObject summary = data.optJSONObject("summary");
            boolean archived = summary != null && summary.optBoolean("archived");
            int label = archived ? R.string.prefs_unarchive : R.string.prefs_archive;
            row(
                    getString(label),
                    session.projectName,
                    () ->
                            dialogs.confirm(
                                    label,
                                    getString(R.string.prefs_archive_confirm, session.projectName),
                                    () ->
                                            call(
                                                    () ->
                                                            api.post(
                                                                    archived
                                                                            ? "/api/project/unarchive"
                                                                            : "/api/project/archive",
                                                                    new JSONObject()),
                                                    ok -> reload())));
        }
    }
}
