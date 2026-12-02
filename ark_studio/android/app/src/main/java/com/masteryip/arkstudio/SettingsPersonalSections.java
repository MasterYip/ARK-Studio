package com.masteryip.arkstudio;

import android.content.Intent;
import android.content.SharedPreferences;
import android.text.InputType;
import android.widget.EditText;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.List;

/** Personal scope sections: Profile/Account/Environment, Input, Plugins, Projects, Tokens, Mobile. */
final class SettingsPersonalSections {
    private static final String[][] BUILTIN_PLUGINS = {
        {"filters", "left", "Filters"},
        {"explorer", "left", "Explorer"},
        {"search", "left", "Search"},
        {"changes", "left", "Source Control"},
        {"topics", "left", "Topics & Lines"},
        {"details", "right", "Node Details"},
        {"localgraph", "right", "Local Graph"},
        {"sessions", "left", "Agent Sessions"},
        {"sessionprops", "right", "Session Properties"},
        {"assistant", "bottom", "Assistant"},
        {"terminal", "bottom", "Terminal"}
    };

    private final WorkspaceSettingsActivity a;

    SettingsPersonalSections(WorkspaceSettingsActivity activity) {
        this.a = activity;
    }

    // ------------------------------------------------------------- Profile, Account & Environment

    void renderProfile() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject me = a.api.get("/api/me");
                    JSONObject boot = null;
                    try {
                        boot = a.api.get("/api/bootstrap");
                    } catch (Exception ignored) {
                    }
                    JSONObject env = null;
                    boolean envMobileScope = false;
                    try {
                        env = a.api.get("/api/personal/settings?scope=environment");
                    } catch (ApiException e) {
                        if (SettingsUi.isMobileScopeError(e)) envMobileScope = true;
                    } catch (Exception ignored) {
                    }
                    JSONObject out = new JSONObject();
                    out.put("me", me);
                    if (boot != null) out.put("bootstrap", boot);
                    if (env != null) out.put("env", env);
                    out.put("env_mobile_scope", envMobileScope);
                    return out;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();
                    JSONObject me = bundle.optJSONObject("me");
                    JSONObject p = me == null ? null : me.optJSONObject("profile");
                    renderProfileCard(p);
                    renderAccountCard(bundle.optJSONObject("bootstrap"));
                    renderEnvironmentCard(
                            bundle.optJSONObject("env"), bundle.optBoolean("env_mobile_scope"));
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    private void renderProfileCard(JSONObject p) {
        a.applyProfileAvatar(p);
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.prefs_profile),
                        null);
        if (p == null) {
            card.addView(Ui.body(a, a.session.user));
            return;
        }
        LinearLayout identity = Ui.row(a);
        identity.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 8));
        UserAvatar avatarPreview = new UserAvatar(a, a.session.user, 42);
        avatarPreview.bind(a.session.user, p);
        identity.addView(
                avatarPreview, Ui.margins(a, Ui.dp(a, 42), Ui.dp(a, 42), 0, 0, 10, 0));
        LinearLayout idCopy = Ui.column(a);
        idCopy.addView(
                Ui.label(
                        a,
                        p.optString("display_name", p.optString("username", a.session.user)),
                        15,
                        Ui.text(a),
                        true));
        idCopy.addView(Ui.small(a, "@" + p.optString("username", a.session.user)));
        identity.addView(idCopy);
        card.addView(identity);

        EditText name = a.field(card, R.string.prefs_name, p.optString("display_name"), 80);
        EditText bio = a.field(card, R.string.prefs_bio, p.optString("bio"), 160);
        EditText email = a.field(card, R.string.prefs_email, p.optString("email"), 254);
        email.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS);
        a.save(
                card,
                "/api/me",
                () ->
                        new JSONObject()
                                .put("display_name", name.getText().toString().trim())
                                .put("bio", bio.getText().toString().trim())
                                .put("email", email.getText().toString().trim()));

        if (!a.session.isReadOnly()) {
            LinearLayout avatarActions = Ui.row(a);
            avatarActions.setPadding(0, Ui.dp(a, 6), 0, 0);
            SettingsUi.actionButton(
                    a,
                    avatarActions,
                    a.getString(R.string.prefs_avatar_upload),
                    false,
                    false,
                    () ->
                            a.startActivityForResult(
                                    new Intent(Intent.ACTION_OPEN_DOCUMENT)
                                            .addCategory(Intent.CATEGORY_OPENABLE)
                                            .setType("image/*")
                                            .putExtra(
                                                    Intent.EXTRA_MIME_TYPES,
                                                    new String[] {
                                                        "image/png", "image/jpeg", "image/webp"
                                                    }),
                                    WorkspaceSettingsActivity.AVATAR_PICK));
            SettingsUi.actionButton(
                    a,
                    avatarActions,
                    a.getString(R.string.prefs_avatar),
                    false,
                    false,
                    () -> {
                        String[] swatches = {
                            "#475569", "#2563eb", "#7c3aed", "#db2777", "#dc2626", "#d97706",
                            "#059669", "#0891b2"
                        };
                        new ArkDialogs.Platform(a)
                                .setTitle(R.string.prefs_avatar)
                                .setItems(
                                        swatches,
                                        (dlg, i) ->
                                                a.call(
                                                        () ->
                                                                a.api.patch(
                                                                        "/api/me",
                                                                        new JSONObject()
                                                                                .put(
                                                                                        "avatar",
                                                                                        new JSONObject()
                                                                                                .put(
                                                                                                        "kind",
                                                                                                        "initials")
                                                                                                .put(
                                                                                                        "color",
                                                                                                        swatches[
                                                                                                                i]))),
                                                        ok -> a.reload()))
                                .show();
                    });
            card.addView(avatarActions);

            JSONObject avatar = p.optJSONObject("avatar");
            if (avatar != null && "image".equals(avatar.optString("kind"))) {
                SettingsUi.actionButton(
                        a,
                        card,
                        a.getString(R.string.prefs_avatar_remove),
                        false,
                        true,
                        () ->
                                a.dialogs.confirm(
                                        R.string.prefs_avatar_remove,
                                        a.session.user,
                                        () ->
                                                a.call(
                                                        () -> a.api.delete("/api/me/avatar"),
                                                        ok -> a.reload())));
            }
        }
    }

    private void renderAccountCard(JSONObject boot) {
        JSONObject actor = boot == null ? null : boot.optJSONObject("session");
        JSONObject org = boot == null ? null : boot.optJSONObject("org");
        String role = actor == null ? "" : actor.optString("role");
        if (role.isEmpty() && org != null) role = org.optString("role");

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_account_title),
                        null,
                        role.isEmpty() ? null : role,
                        Ui.ok(a),
                        Ui.okSoft(a));
        SettingsUi.factRow(a, card, a.getString(R.string.account), a.session.user);
        if (org != null && !org.optString("name").isEmpty()) {
            SettingsUi.factRow(a, card, a.getString(R.string.setp_account_org), org.optString("name"));
        }
        String perm =
                actor != null && !actor.optString("project_permission").isEmpty()
                        ? actor.optString("project_permission")
                        : a.session.projectAccess;
        if (!perm.isEmpty()) {
            SettingsUi.factRow(
                    a,
                    card,
                    a.getString(R.string.setp_account_project_perm),
                    a.session.projectName + " (" + perm + ")");
        }
        SettingsUi.factRow(a, card, a.getString(R.string.setp_account_server), a.session.serverUrl);
        SettingsUi.factRow(
                a,
                card,
                a.getString(R.string.setp_mobile_session_perm),
                a.getString(a.session.isReadOnly() ? R.string.perm_read_only : R.string.perm_full));
        SettingsUi.desktopScopeNote(a, card, a.getString(R.string.setp_account_password_note));

        LinearLayout actions = Ui.row(a);
        actions.setPadding(0, Ui.dp(a, 6), 0, 0);
        SettingsUi.actionButton(
                a,
                actions,
                a.getString(R.string.switch_server),
                false,
                false,
                () ->
                        a.startActivity(
                                new Intent(a, MainActivity.class)
                                        .setAction(MainActivity.ACTION_SETUP)));
        SettingsUi.actionButton(
                a, actions, a.getString(R.string.sign_out), false, true, this::confirmSignOut);
        card.addView(actions);
    }

    private void renderEnvironmentCard(JSONObject env, boolean mobileScope) {
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_env_title),
                        a.getString(R.string.setp_env_lead));
        if (mobileScope || env == null) {
            SettingsUi.desktopScopeNote(a, card, a.getString(R.string.setp_env_mobile_note));
            return;
        }
        JSONObject settings = env.optJSONObject("settings");
        String selected = settings == null ? "" : settings.optString("selected");
        SettingsUi.factRow(
                a,
                card,
                a.getString(R.string.setp_env_linux_account),
                selected.isEmpty() ? a.getString(R.string.setp_env_not_selected) : selected);
        JSONArray assigned = settings == null ? null : settings.optJSONArray("assigned");
        if (assigned != null && assigned.length() > 0 && !a.session.isReadOnly()) {
            String[] accounts = new String[assigned.length()];
            for (int i = 0; i < assigned.length(); i++) accounts[i] = assigned.optString(i);
            SettingsUi.selectRow(
                    a,
                    card,
                    a.getString(R.string.setp_env_linux_account),
                    selected.isEmpty() ? a.getString(R.string.setp_env_not_selected) : selected,
                    true,
                    () ->
                            new ArkDialogs.Platform(a)
                                    .setTitle(R.string.setp_env_linux_account)
                                    .setItems(
                                            accounts,
                                            (d, idx) ->
                                                    a.call(
                                                            () ->
                                                                    a.api.post(
                                                                            "/api/personal/settings?scope=environment",
                                                                            new JSONObject()
                                                                                    .put(
                                                                                            "linux_account",
                                                                                            accounts[
                                                                                                    idx])),
                                                            ok -> a.reload()))
                                    .show());
            SettingsUi.actionButton(
                    a,
                    card,
                    a.getString(R.string.setp_env_test),
                    false,
                    false,
                    () ->
                            a.call(
                                    () ->
                                            a.api.post(
                                                    "/api/personal/settings?scope=environment",
                                                    new JSONObject()
                                                            .put("test", true)
                                                            .put("linux_account", selected)),
                                    ok -> a.toast(a.getString(R.string.setp_status_ok))));
        }
    }

    void confirmSignOut() {
        new ArkDialogs.Platform(a)
                .setTitle(R.string.sign_out)
                .setMessage(a.getString(R.string.sign_out_confirm, a.session.serverUrl))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        R.string.sign_out,
                        (d, w) -> {
                            AccountSession s = a.session;
                            Async.run(
                                    a,
                                    () ->
                                            Accounts.client(s)
                                                    .withTimeouts(5000, 8000)
                                                    .delete("/api/mobile/session"),
                                    ok -> {
                                        Accounts.forget(a, s.serverUrl);
                                        a.toServers(a.getString(R.string.signed_out));
                                    },
                                    err -> {
                                        Accounts.forget(a, s.serverUrl);
                                        a.toServers(
                                                a.getString(
                                                        err.isUnreachable()
                                                                ? R.string.signed_out_offline
                                                                : R.string.signed_out));
                                    });
                        })
                .show();
    }

    // ------------------------------------------------------------- Input, Shortcuts, Guidance, Experiments

    void renderInput() {
        a.load(
                "/api/me",
                data -> {
                    JSONObject profile = data.optJSONObject("profile");
                    JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
                    renderEditorPrefsCard(prefs);
                    renderShortcutsCard();
                    renderGuidanceCard();
                    renderExperimentalCard(prefs);
                });
    }

    void renderExperimentalOnly(JSONObject profile) {
        JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
        renderExperimentalCard(prefs);
    }

    private void renderEditorPrefsCard(JSONObject prefs) {
        SharedPreferences local = a.getSharedPreferences("editor_prefs", 0);
        boolean viewFirst = local.getBoolean("view_first", false);
        boolean autoReveal = local.getBoolean("auto_reveal", true);
        if (prefs != null) {
            JSONObject ed = prefs.optJSONObject("editor");
            if (ed != null) {
                if (ed.has("view_first")) viewFirst = ed.optBoolean("view_first", viewFirst);
                if (ed.has("auto_reveal")) autoReveal = ed.optBoolean("auto_reveal", autoReveal);
            }
        }
        LinearLayout card =
                SettingsUi.sectionCard(a, a.getString(R.string.setp_editor_title), null);
        SettingsUi.checkRow(
                a,
                card,
                a.getString(R.string.setp_editor_view_first),
                a.getString(R.string.setp_editor_view_first_hint),
                viewFirst,
                true,
                on -> {
                    local.edit().putBoolean("view_first", on).apply();
                    a.toast(a.getString(R.string.setp_saved));
                });
        SettingsUi.checkRow(
                a,
                card,
                a.getString(R.string.setp_editor_auto_reveal),
                null,
                autoReveal,
                true,
                on -> {
                    local.edit().putBoolean("auto_reveal", on).apply();
                    a.toast(a.getString(R.string.setp_saved));
                });
    }

    private void renderShortcutsCard() {
        LinearLayout card =
                SettingsUi.sectionCard(a, a.getString(R.string.setp_shortcuts_title), null);
        addShortcutGroup(
                card,
                a.getString(R.string.setp_shortcuts_group_app),
                new String[][] {
                    {"Ctrl+K", "Command palette"},
                    {"Ctrl+F", "Search settings"},
                    {"Esc", "Back / close search"}
                });
        addShortcutGroup(
                card,
                a.getString(R.string.setp_shortcuts_group_global),
                new String[][] {
                    {"Ctrl+K", "Open command palette"},
                    {"Ctrl+/", "Toggle Assistant chat"},
                    {"N", "Create new unit"},
                    {"Esc", "Close dialog / panel"}
                });
        addShortcutGroup(
                card,
                a.getString(R.string.setp_shortcuts_group_graph_nav),
                new String[][] {
                    {"R / E", "Switch read / edit mode"},
                    {"← ↑ ↓ →", "Move node selection"},
                    {"F", "Fit graph to view"},
                    {"Space / Enter", "Edit title / sibling node"}
                });
        addShortcutGroup(
                card,
                a.getString(R.string.setp_shortcuts_group_graph_edit),
                new String[][] {
                    {"Shift+Enter / Tab", "Sibling above / child node"},
                    {"Delete", "Delete selected nodes"},
                    {"Ctrl+C / Ctrl+V", "Copy / paste node"},
                    {"Ctrl+Z", "Undo"}
                });
        addShortcutGroup(
                card,
                a.getString(R.string.setp_shortcuts_group_mind),
                new String[][] {
                    {"+ / -", "Expand / collapse one level"},
                    {"* / /", "Expand / collapse subtree"},
                    {"Ctrl+A", "Select all"}
                });
        SettingsUi.infoNote(a, card, a.getString(R.string.setp_shortcuts_note));
    }

    private void addShortcutGroup(LinearLayout card, String groupTitle, String[][] pairs) {
        card.addView(Ui.heading(a, groupTitle));
        for (String[] pair : pairs) {
            SettingsUi.factRow(a, card, pair[1], pair[0]);
        }
    }

    private void renderGuidanceCard() {
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.guide_tour_title),
                        a.getString(R.string.guide_tour_loop_settings_hint));
        SettingsUi.actionButton(
                a, card, a.getString(R.string.guide_tour_title), false, false, () -> a.openSetting("guidance"));
    }

    private void renderExperimentalCard(JSONObject prefs) {
        JSONObject experiments = prefs == null ? null : prefs.optJSONObject("experiments");
        boolean on = experiments == null || experiments.optBoolean("agent_messages", true);
        LinearLayout card =
                SettingsUi.sectionCard(
                        a, a.getString(R.string.prefs_experiments), null);
        SettingsUi.checkRow(
                a,
                card,
                a.getString(R.string.prefs_agent_messages),
                a.getString(R.string.setp_exp_messages_hint),
                on,
                !a.session.isReadOnly(),
                next ->
                        a.call(
                                () ->
                                        a.api.patch(
                                                "/api/me",
                                                new JSONObject()
                                                        .put(
                                                                "prefs",
                                                                new JSONObject()
                                                                        .put(
                                                                                "experiments",
                                                                                new JSONObject()
                                                                                        .put(
                                                                                                "agent_messages",
                                                                                                next)))),
                                ok -> {
                                    a.toast(a.getString(R.string.setp_saved));
                                    a.reload();
                                }));
    }

    // ------------------------------------------------------------- Plugins

    void renderPlugins() {
        LinearLayout builtinCard =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_plugins_builtin),
                        a.getString(R.string.setp_tab_plugins_hint),
                        String.valueOf(BUILTIN_PLUGINS.length),
                        Ui.accent(a),
                        Ui.accentSoft(a));
        for (String[] item : BUILTIN_PLUGINS) {
            String loc =
                    "left".equals(item[1])
                            ? a.getString(R.string.setp_plugins_loc_left)
                            : "right".equals(item[1])
                                    ? a.getString(R.string.setp_plugins_loc_right)
                                    : a.getString(R.string.setp_plugins_loc_bottom);
            SettingsUi.factRow(
                    a,
                    builtinCard,
                    item[2] + " (" + item[0] + ")",
                    loc + " · " + a.getString(R.string.setp_plugins_builtin_badge));
        }

        SharedPreferences prefs = a.getSharedPreferences("plugins_prefs", 0);
        boolean optIn = prefs.getBoolean("user_plugins_enabled", false);
        LinearLayout userCard =
                SettingsUi.sectionCard(a, a.getString(R.string.setp_plugins_mine), null);
        SettingsUi.checkRow(
                a,
                userCard,
                a.getString(R.string.setp_plugins_opt_in),
                null,
                optIn,
                true,
                on -> {
                    prefs.edit().putBoolean("user_plugins_enabled", on).apply();
                    a.toast(a.getString(R.string.setp_saved));
                });
        SettingsUi.infoNote(
                a,
                userCard,
                a.getString(R.string.setp_plugins_perms_title)
                        + ": "
                        + a.getString(R.string.setp_plugins_perms_summary));
        SettingsUi.infoNote(a, userCard, a.getString(R.string.setp_plugins_web_note));
        SettingsUi.actionButton(
                a,
                userCard,
                a.getString(R.string.setp_open_web),
                false,
                false,
                () -> a.openWeb("#/settings/plugins"));
    }

    // ------------------------------------------------------------- Projects List

    void renderProjects(JSONArray items, boolean adminView) {
        List<JSONObject> list = SessionThread.objects(items);
        if (list.isEmpty()) {
            a.note(a.getString(R.string.session_empty));
        }
        for (JSONObject p : list) {
            String id = p.optString("id");
            String name = p.optString("name", id);
            boolean isOpen = id.equals(a.session.projectId);
            boolean archived = p.optBoolean("archived", false);
            String perm = p.optString("permission", p.optString("access", ""));
            String pill =
                    isOpen
                            ? a.getString(R.string.setp_projects_open_now)
                            : archived ? a.getString(R.string.setp_projects_archived) : perm;
            int pillColor = isOpen ? Ui.ok(a) : archived ? Ui.warn(a) : Ui.muted(a);
            int pillFill = isOpen ? Ui.okSoft(a) : archived ? Ui.warnSoft(a) : Ui.codeBg(a);

            LinearLayout card =
                    SettingsUi.sectionCard(
                            a, name, p.optString("description"), pill, pillColor, pillFill);

            StringBuilder meta = new StringBuilder();
            if (!perm.isEmpty()) meta.append(perm);
            int members = p.optInt("members_count", p.optInt("member_count", -1));
            if (members >= 0) {
                if (meta.length() > 0) meta.append(" · ");
                meta.append(a.getString(R.string.setp_projects_members_count, members));
            }
            String updated = p.optString("updated", p.optString("last_active", ""));
            if (!updated.isEmpty()) {
                if (meta.length() > 0) meta.append(" · ");
                meta.append(Fmt.ago(a, updated));
            }
            if (meta.length() > 0) card.addView(Ui.small(a, meta.toString()));
            if (adminView && !p.optString("path").isEmpty()) {
                SettingsUi.factRow(a, card, "Path", p.optString("path"));
            }

            LinearLayout actions = Ui.row(a);
            actions.setPadding(0, Ui.dp(a, 6), 0, 0);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(isOpen ? R.string.prefs_project : R.string.open),
                    isOpen,
                    false,
                    () -> {
                        if (isOpen) a.openSetting("project");
                        else
                            a.openProjectDestination(
                                    id, name, WorkspaceSettingsActivity.intent(a, "project"));
                    });
            if (isOpen) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.setp_projects_export),
                        false,
                        false,
                        () -> a.startActivity(WorkspaceToolsActivity.intent(a, "#/export")));
            }
            if (isOpen
                    && !a.session.isReadOnly()
                    && "admin".equals(a.session.projectAccess)
                    && !"ark-demo".equals(id)) {
                int label = archived ? R.string.prefs_unarchive : R.string.prefs_archive;
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(label),
                        false,
                        false,
                        () ->
                                a.dialogs.confirm(
                                        label,
                                        a.getString(R.string.prefs_archive_confirm, name),
                                        () ->
                                                a.call(
                                                        () ->
                                                                a.api.post(
                                                                        archived
                                                                                ? "/api/project/unarchive"
                                                                                : "/api/project/archive",
                                                                        new JSONObject()),
                                                        ok -> a.reload())));
            }
            card.addView(actions);
        }
        a.button(R.string.switch_project, a::openProjectSwitcher);
    }

    // ------------------------------------------------------------- Tokens / Agent Access

    void renderTokens() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject result = new JSONObject();
                    try {
                        result.put("agent", a.api.get("/api/personal/agent-tokens"));
                    } catch (ApiException e) {
                        result.put("agent_mobile_scope", SettingsUi.isMobileScopeError(e));
                        result.put("agent_error", e.getMessage());
                    } catch (Exception e) {
                        result.put("agent_error", e.getMessage());
                    }
                    try {
                        result.put("inbox", a.api.get("/api/personal/inbox-tokens"));
                    } catch (ApiException e) {
                        result.put("inbox_mobile_scope", SettingsUi.isMobileScopeError(e));
                        result.put("inbox_error", e.getMessage());
                    } catch (Exception e) {
                        result.put("inbox_error", e.getMessage());
                    }
                    return result;
                },
                data -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();
                    renderAgentTokensCard(data);
                    renderInboxTokensCard(data);
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    private void renderAgentTokensCard(JSONObject data) {
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_tokens_agent_title),
                        a.getString(R.string.setp_tokens_agent_lead));
        JSONObject agentData = data.optJSONObject("agent");
        if (agentData == null) {
            if (data.optBoolean("agent_mobile_scope")) {
                SettingsUi.desktopScopeNote(
                        a, card, a.getString(R.string.setp_tokens_agent_mobile_note));
            } else {
                SettingsUi.infoNote(a, card, data.optString("agent_error", a.getString(R.string.prefs_restricted)));
            }
            return;
        }
        JSONArray tokens = agentData.optJSONArray("tokens");
        List<JSONObject> list = SessionThread.objects(tokens);
        if (list.isEmpty()) {
            card.addView(Ui.small(a, a.getString(R.string.setp_tokens_empty)));
        }
        for (JSONObject item : list) {
            String label = item.optString("label", item.optString("id"));
            String prefix = item.optString("prefix") + "… · " + item.optString("scope");
            SettingsUi.selectRow(
                    a,
                    card,
                    label,
                    prefix,
                    !a.session.isReadOnly(),
                    () ->
                            a.dialogs.confirm(
                                    R.string.setp_tokens_revoke,
                                    label,
                                    () ->
                                            a.call(
                                                    () ->
                                                            a.api.delete(
                                                                    "/api/personal/agent-tokens/"
                                                                            + ArkClient.enc(
                                                                                    item.optString(
                                                                                            "id"))),
                                                    ok -> a.reload())));
        }
        if (!a.session.isReadOnly()) {
            SettingsUi.actionButton(
                    a,
                    card,
                    a.getString(R.string.setp_tokens_create),
                    true,
                    false,
                    () ->
                            a.dialogs.prompt(
                                    R.string.setp_tokens_label,
                                    "",
                                    label ->
                                            a.call(
                                                    () ->
                                                            a.api.post(
                                                                    "/api/personal/agent-tokens",
                                                                    new JSONObject()
                                                                            .put("label", label)
                                                                            .put("scope", "write")
                                                                            .put(
                                                                                    "expires_days",
                                                                                    90)),
                                                    created -> {
                                                        String secret = created.optString("token");
                                                        if (!secret.isEmpty()) {
                                                            SettingsUi.copyToClipboard(
                                                                    a, "ARK Agent Token", secret);
                                                            a.dialogs.message(
                                                                    a.getString(
                                                                            R.string
                                                                                    .setp_tokens_created_once),
                                                                    secret);
                                                        }
                                                        a.reload();
                                                    })));
        }
    }

    private void renderInboxTokensCard(JSONObject data) {
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_tokens_inbox_title),
                        a.getString(R.string.setp_tokens_inbox_lead));
        String endpoint = "POST " + a.api.url("/api/inbox/v1/items");
        SettingsUi.factRow(a, card, a.getString(R.string.setp_tokens_endpoint), endpoint);

        JSONObject inboxData = data.optJSONObject("inbox");
        if (inboxData == null) {
            if (data.optBoolean("inbox_mobile_scope")) {
                SettingsUi.desktopScopeNote(
                        a, card, a.getString(R.string.setp_tokens_inbox_mobile_note));
            } else {
                SettingsUi.infoNote(
                        a,
                        card,
                        data.optString("inbox_error", a.getString(R.string.prefs_restricted)));
            }
        } else {
            List<JSONObject> list = SessionThread.objects(inboxData.optJSONArray("tokens"));
            if (list.isEmpty()) {
                card.addView(Ui.small(a, a.getString(R.string.setp_tokens_empty)));
            }
            for (JSONObject item : list) {
                String label = item.optString("label", item.optString("id"));
                String detail = item.optString("prefix") + "…";
                SettingsUi.selectRow(
                        a,
                        card,
                        label,
                        detail,
                        !a.session.isReadOnly(),
                        () ->
                                a.dialogs.confirm(
                                        R.string.setp_tokens_revoke,
                                        label,
                                        () ->
                                                a.call(
                                                        () ->
                                                                a.api.delete(
                                                                        "/api/personal/inbox-tokens/"
                                                                                + ArkClient.enc(
                                                                                        item.optString(
                                                                                                "id"))),
                                                        ok -> a.reload())));
            }
            if (!a.session.isReadOnly()) {
                SettingsUi.actionButton(
                        a,
                        card,
                        a.getString(R.string.setp_tokens_create),
                        true,
                        false,
                        () ->
                                a.dialogs.prompt(
                                        R.string.setp_tokens_label,
                                        "",
                                        label ->
                                                a.call(
                                                        () ->
                                                                a.api.post(
                                                                        "/api/personal/inbox-tokens",
                                                                        new JSONObject()
                                                                                .put(
                                                                                        "label",
                                                                                        label)),
                                                        created -> {
                                                            String secret =
                                                                    created.optString("token");
                                                            if (!secret.isEmpty()) {
                                                                SettingsUi.copyToClipboard(
                                                                        a,
                                                                        "ARK Inbox Token",
                                                                        secret);
                                                                a.dialogs.message(
                                                                        a.getString(
                                                                                R.string
                                                                                        .setp_tokens_created_once),
                                                                        secret);
                                                            }
                                                            a.reload();
                                                        })));
            }
        }

        LinearLayout actions = Ui.row(a);
        actions.setPadding(0, Ui.dp(a, 6), 0, 0);
        SettingsUi.actionButton(
                a,
                actions,
                a.getString(R.string.setp_tokens_open_inbox),
                false,
                false,
                () -> a.startActivity(new Intent(a, InboxActivity.class)));
        SettingsUi.actionButton(
                a,
                actions,
                a.getString(R.string.setp_copy),
                false,
                false,
                () -> SettingsUi.copyToClipboard(a, "Inbox Endpoint", endpoint));
        card.addView(actions);
    }

    // ------------------------------------------------------------- Mobile / Phone

    void renderMobile() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject out = new JSONObject();
                    try {
                        out.put("session", a.api.get("/api/mobile/session"));
                    } catch (Exception ignored) {
                    }
                    try {
                        out.put("apps", a.api.get("/api/mobile/apps"));
                    } catch (Exception ignored) {
                    }
                    return out;
                },
                data -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    JSONObject ms = data.optJSONObject("session");
                    LinearLayout sessionCard =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.setp_mobile_session_title),
                                    a.getString(R.string.web_settings_mobile_paired_device),
                                    a.getString(
                                            a.session.isReadOnly()
                                                    ? R.string.perm_read_only
                                                    : R.string.perm_full),
                                    a.session.isReadOnly() ? Ui.warn(a) : Ui.ok(a),
                                    a.session.isReadOnly() ? Ui.warnSoft(a) : Ui.okSoft(a));

                    SettingsUi.factRow(a, sessionCard, a.getString(R.string.account), a.session.user);
                    SettingsUi.factRow(
                            a,
                            sessionCard,
                            a.getString(R.string.setp_account_server),
                            a.session.serverUrl);
                    SettingsUi.factRow(
                            a,
                            sessionCard,
                            a.getString(R.string.setp_mobile_auth_source),
                            a.getString(
                                    AccountSession.SOURCE_PASSWORD.equals(a.session.source)
                                            ? R.string.via_password
                                            : R.string.via_qr));
                    String devId = Accounts.deviceId(a);
                    if (!devId.isEmpty()) {
                        SettingsUi.factRow(
                                a,
                                sessionCard,
                                a.getString(R.string.setp_mobile_device_id),
                                devId.length() > 14 ? devId.substring(0, 14) + "…" : devId);
                    }
                    String expires = ms == null ? "" : ms.optString("expires_at");
                    SettingsUi.factRow(
                            a,
                            sessionCard,
                            a.getString(R.string.setp_mobile_session_expiry),
                            expires.isEmpty() || "null".equals(expires)
                                    ? a.getString(R.string.setp_mobile_permanent)
                                    : expires);
                    if (!PairingLink.isHttps(a.session.serverUrl)) {
                        boolean lan = PairingLink.isPrivateHost(a.session.serverUrl);
                        SettingsUi.infoNote(
                                a,
                                sessionCard,
                                a.getString(
                                        lan ? R.string.chip_http_lan : R.string.chip_unencrypted));
                    }

                    // Apps / updates card
                    JSONObject appsResp = data.optJSONObject("apps");
                    JSONObject appsObj = appsResp == null ? null : appsResp.optJSONObject("apps");
                    JSONObject nativeApp =
                            appsObj == null ? null : appsObj.optJSONObject("native");
                    String releaseVer =
                            appsResp == null
                                    ? ""
                                    : appsResp.optString(
                                            "version",
                                            nativeApp == null ? "" : nativeApp.optString("version"));
                    String downloadUrl =
                            nativeApp != null && !nativeApp.optString("url").isEmpty()
                                    ? nativeApp.optString("url")
                                    : (appsResp == null
                                            ? "https://github.com/MasterYip/ARK-Studio/releases/latest"
                                            : appsResp.optString(
                                                    "release_url",
                                                    "https://github.com/MasterYip/ARK-Studio/releases/latest"));

                    LinearLayout appsCard =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.setp_mobile_apps_title),
                                    releaseVer.isEmpty()
                                            ? a.getString(
                                                    R.string.version_short,
                                                    BuildConfig.VERSION_NAME)
                                            : a.getString(
                                                    R.string.setp_mobile_latest_version,
                                                    releaseVer));
                    LinearLayout actions = Ui.row(a);
                    SettingsUi.actionButton(
                            a,
                            actions,
                            a.getString(R.string.update_title),
                            true,
                            false,
                            () ->
                                    a.startActivity(
                                            new Intent(
                                                    a,
                                                    com.masteryip.arkstudio.update.UpdateActivity
                                                            .class)));
                    SettingsUi.actionButton(
                            a,
                            actions,
                            a.getString(
                                    nativeApp != null && nativeApp.optBoolean("direct")
                                            ? R.string.setp_mobile_download_apk
                                            : R.string.setp_mobile_open_release),
                            false,
                            false,
                            () -> SettingsUi.openExternalUrl(a, downloadUrl));
                    appsCard.addView(actions);

                    a.settingsLink(
                            a.content,
                            R.drawable.ic_web_settings,
                            a.getString(R.string.prefs_mobile_panel),
                            a.session.user,
                            () -> a.show("app"));
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }
}
