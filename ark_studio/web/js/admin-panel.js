// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { upsertUsers, userBadge, userLabel } from "./users.js";
import { confirmDialog } from "./components.js";

// Organization administration: users, teams, project grants and Linux-account
// mappings.  Every action calls the existing /api/org/* endpoints; the server
// enforces the owner/admin role even if this panel is bypassed.
export function renderAdminPanel(ctx) {
  const state = {
    org: null, users: [], teams: [], linux: {},
    projects: [], selectedProject: "", detail: null, capability: null,
  };
  const root = h("div", { class: "stack" });
  const status = h("span", { class: "settings-status" });
  const errorNote = h("div", { class: "settings-note" });
  const usersHost = h("div", { class: "stack" });
  const teamsHost = h("div", { class: "stack" });
  const grantsHost = h("div", { class: "stack" });
  const isolationHost = h("div", { class: "stack" });
  const terminalHost = h("div", { class: "stack" });
  const projectSelect = h("select", { class: "select" });

  const row = (...children) => h("div", { class: "admin-item-row" }, ...children);
  const pill = (text, kind = "") => h("span", { class: `pill ${kind}`.trim() }, text);

  function fail(err) {
    clear(errorNote);
    errorNote.append(icon("alert", "sm"), h("div", null, err.message || String(err)));
  }
  async function run(action) {
    try {
      clear(errorNote);
      await action();
      await loadAll();
    } catch (err) { fail(err); }
  }

  function roleSelect(user) {
    return h("select", { class: "select", style: { width: "auto" } },
      ...["owner", "admin", "member", "viewer"].map((role) => h("option", { // i18n-ignore: option values; labels via t()
        value: role, selected: user.role === role,
      }, t(`admin.role.${role}`))));
  }

  const sectionButtons = new Map();
  const nav = h("div", { class: "admin-tabs admin-tabs-bar", role: "tablist" });
  for (const [id, label, iconName] of [
    ["users", t("admin.users"), "user"],
    ["teams", t("admin.teams"), "users"],
    ["grants", t("admin.grants"), "folder"],
  ]) {
    const button = h("button", {
      class: "admin-tab-btn", type: "button", role: "tab",
      onclick: () => selectSection(id),
    }, icon(iconName, "sm"), label);
    sectionButtons.set(id, button);
    nav.appendChild(button);
  }
  function selectSection(id) {
    const active = ["users", "teams", "grants"].includes(id) ? id : "users";
    for (const [key, button] of sectionButtons) {
      const on = key === active;
      button.classList.toggle("active", on);
      button.setAttribute("aria-selected", on ? "true" : "false");
    }
    usersHost.classList.toggle("hidden", active !== "users");
    teamsHost.classList.toggle("hidden", active !== "teams");
    grantsHost.classList.toggle("hidden", active !== "grants");
  }

  function renderUsers() {
    clear(usersHost);
    const createName = h("input", { class: "input", placeholder: t("admin.username") });
    const createPassword = h("input", { class: "input", type: "password",
      autocomplete: "new-password", placeholder: t("admin.password") });
    const createRole = h("select", { class: "select" },
      ...["member", "viewer", "admin", "owner"].map((role) => // i18n-ignore: option values; labels via t()
        h("option", { value: role }, t(`admin.role.${role}`))));
    usersHost.append(h("section", { class: "panel settings-panel" },
      h("div", { class: "panel-head" }, h("h3", null, t("admin.users"))),
      h("p", { class: "settings-lead" }, t("admin.users_hint")),
      h("div", { class: "settings-footnote", style: { marginBottom: "8px" } }, icon("shield", "sm"), h("span", null, t("cap.viewer_ceiling_note"))),
      row(createName, createPassword, createRole,
        h("button", {
          class: "primary-btn", type: "button",
          onclick: () => run(() => api.createOrgUser({
            username: createName.value.trim(),
            password: createPassword.value,
            role: createRole.value,
          })),
        }, icon("plus", "sm"), t("admin.create_user")))));
    // The server refuses to disable or delete yourself or the last owner;
    // say so up front instead of offering the buttons.  Local mode has no
    // passwords, so Reset password is hidden there.
    const me = ctx.S.session?.user || "";
    const owners = state.users.filter((item) => item.role === "owner" && !item.disabled).length;
    const local = Boolean(ctx.S.session?.local);
    for (const user of state.users) {
      const role = roleSelect(user);
      const self = user.username === me;
      const lastOwner = user.role === "owner" && owners <= 1;
      const lockReason = self ? t("admin.self_locked") : lastOwner ? t("admin.last_owner_locked") : "";
      const linux = state.linux[user.username] || [];
      const assignInput = h("input", {
        class: "input", placeholder: t("admin.linux_account"),
        style: { width: "150px" },
      });
      const capability = state.capability;
      const linuxDetails = h("details", { class: "admin-user-linux" },
        h("summary", null, `${t("admin.linux_account")}: `,
          linux.length ? linux.join(", ") : t("admin.none")),
        capability?.linux === false
          ? h("div", { class: "settings-note" }, icon("info", "sm"),
            h("div", null, t("admin.linux_only")))
          : h("div", { class: "stack", style: { gap: "6px", marginTop: "8px" } },
            linux.length ? h("div", { class: "row tight" }, ...linux.map((account) =>
              h("button", {
                class: "ghost-btn sm", type: "button",
                onclick: () => run(() => api.revokeLinuxAccount(user.id, account)),
              }, `${account} ×`))) : null,
            row(assignInput,
              h("button", {
                class: "ghost-btn sm", type: "button",
                onclick: () => run(() => api.assignLinuxAccount(user.id,
                  assignInput.value.trim())),
              }, icon("plus", "sm"), t("admin.assign_linux")))));
      usersHost.append(h("div", { class: "admin-item-card" },
        h("div", { class: "admin-item-card-head" },
          h("div", { class: "admin-item-card-title admin-user-title" },
            userBadge(user.username, { size: "md", showUsername: true })),
          h("div", { class: "row tight" },
            pill(t(`admin.role.${user.role}`), user.role === "owner" ? "ok" : ""),
            user.disabled ? pill(t("admin.disabled"), "warn") : null)),
        h("div", { class: "admin-item-card-controls" }, role,
          h("button", {
            class: "ghost-btn sm", type: "button",
            onclick: () => run(() => api.updateOrgUser(user.id, { role: role.value })),
          }, icon("save", "sm"), t("admin.save_role")),
          h("button", {
            class: "ghost-btn sm", type: "button",
            disabled: Boolean(lockReason) && !user.disabled, title: !user.disabled ? lockReason || undefined : undefined,
            onclick: async () => {
              if (!user.disabled && !await confirmDialog(t("admin.disable_confirm", { name: user.username }),
                { title: t("admin.disable"), confirmLabel: t("admin.disable"), danger: true })) return;
              run(() => api.updateOrgUser(user.id, { disabled: !user.disabled }));
            },
          }, icon(user.disabled ? "check" : "ban", "sm"),
          user.disabled ? t("admin.enable") : t("admin.disable")),
          local ? null : h("button", {
            class: "ghost-btn sm", type: "button",
            onclick: () => {
              const value = window.prompt(t("admin.new_password_for") + " " + user.username);
              if (value) run(() => api.resetOrgPassword(user.id, { new_password: value }));
            },
          }, icon("shield", "sm"), t("admin.reset_password")),
          h("button", {
            class: "ghost-btn sm danger", type: "button",
            disabled: Boolean(lockReason), title: lockReason || undefined,
            onclick: async () => {
              if (await confirmDialog(t("admin.delete_confirm", { name: user.username }),
                { title: t("admin.delete_title"), confirmLabel: t("admin.delete"), danger: true })) {
                run(() => api.deleteOrgUser(user.id));
              }
            },
          }, icon("trash", "sm"), t("admin.delete")),
          lockReason ? h("span", { class: "muted", style: { fontSize: "var(--fs-xs)" } }, lockReason) : null),
        linuxDetails));
    }
  }

  function renderTeams() {
    clear(teamsHost);
    const teamName = h("input", { class: "input", placeholder: t("admin.team_name") });
    teamsHost.append(h("section", { class: "panel settings-panel" },
      h("div", { class: "panel-head" }, h("h3", null, t("admin.teams"))),
      row(teamName, h("button", {
        class: "primary-btn", type: "button",
        onclick: () => run(() => api.createOrgTeam({ name: teamName.value.trim() })),
      }, icon("plus", "sm"), t("admin.create_team")))));
    for (const team of state.teams) {
      const members = team.members || [];
      const memberIds = new Set(members.map((member) => member.id));
      const candidates = state.users.filter((user) => !memberIds.has(user.id));
      const addSelect = h("select", { class: "select" },
        ...candidates.map((user) => h("option", { value: user.username,
          dataset: { userOption: user.username } }, userLabel(user.username))));
      teamsHost.append(h("div", { class: "admin-item-card" },
        h("div", { class: "admin-item-card-head" },
          h("div", { class: "admin-item-card-title" }, team.name),
          h("div", { class: "row tight" },
            pill(`${members.length} ${t("admin.members")}`),
            h("button", {
              class: "ghost-btn sm danger", type: "button",
              onclick: () => {
                if (window.confirm(`${t("admin.delete")} ${team.name}?`)) {
                  run(() => api.deleteOrgTeam(team.id));
                }
              },
            }, icon("trash", "sm"), t("admin.delete")))),
        members.length ? h("div", { class: "row tight", style: { flexWrap: "wrap" } },
          ...members.map((member) => h("button", {
            class: "ghost-btn sm", type: "button",
            title: t("admin.remove_member"),
            onclick: () => run(() => api.removeTeamMember(team.id, member.id)),
          }, userBadge(member.username, { size: "xs" }), " ×"))) : null,
        candidates.length
          ? h("div", { class: "admin-item-card-controls" }, addSelect, h("button", {
            class: "ghost-btn sm", type: "button",
            onclick: () => run(() => api.addTeamMember(team.id, addSelect.value)),
          }, icon("plus", "sm"), t("admin.add_member")))
          : null));
    }
  }

  async function loadProject() {
    state.detail = null;
    if (!state.selectedProject) { renderGrants(); return; }
    try {
      const data = await api.orgProject(state.selectedProject);
      state.detail = data.project;
    } catch (err) { fail(err); }
    renderGrants();
  }

  function renderGrants() {
    clear(grantsHost);
    const projects = state.projects || [];
    clear(projectSelect);
    for (const project of projects) {
      projectSelect.append(h("option", {
        value: project.id, selected: project.id === state.selectedProject,
      }, project.name || project.id));
    }
    projectSelect.onchange = () => {
      state.selectedProject = projectSelect.value;
      loadProject();
    };
    const detail = state.detail;
    const grantTarget = h("select", { class: "select" },
      ...state.users.map((user) => h("option", { value: user.id },
        `${t("admin.user")}: ${user.username}`)),
      ...state.teams.map((team) => h("option", { value: `team:${team.id}` },
        `${t("admin.team")}: ${team.name}`)));
    const grantPermission = h("select", { class: "select" },
      ...["read", "write", "admin"].map((permission) => // i18n-ignore: option values; labels via t()
        h("option", { value: permission }, t(`admin.permission.${permission}`))));
    grantsHost.append(h("section", { class: "panel settings-panel" },
      h("div", { class: "panel-head" }, h("h3", null, t("admin.grants"))),
      h("p", { class: "settings-lead" }, t("admin.grants_hint")),
      row(projectSelect)));
    if (!detail) {
      grantsHost.append(h("div", { class: "empty sm" }, t("admin.select_project")));
      return;
    }
    grantsHost.append(h("section", { class: "panel settings-panel" },
      h("div", { class: "panel-head" },
        h("h3", null, detail.name || detail.id),
        pill(detail.permission || "")),
      h("div", { class: "settings-sub" }, t("admin.direct_grants")),
      ...(detail.grants || []).map((grant) => row(
        userBadge(grant.username, { size: "xs", showUsername: true }), pill(grant.permission, "ok"),
        h("span", { class: "spacer" }),
        h("button", {
          class: "ghost-btn sm", type: "button",
          onclick: () => run(() => api.revokeProjectGrant(detail.id,
            { user: grant.username })),
        }, icon("trash", "sm"), t("admin.revoke")))),
      (detail.grants || []).length ? null : h("div", { class: "empty sm" },
        t("admin.none")),
      h("div", { class: "settings-sub" }, t("admin.team_grants")),
      ...(detail.team_grants || []).map((grant) => row(
        h("span", null, grant.name), pill(grant.permission, "ok"),
        h("span", { class: "spacer" }),
        h("button", {
          class: "ghost-btn sm", type: "button",
          onclick: () => run(() => api.revokeProjectGrant(detail.id,
            { team: grant.team_id })),
        }, icon("trash", "sm"), t("admin.revoke")))),
      (detail.team_grants || []).length ? null : h("div", { class: "empty sm" },
        t("admin.none")),
      row(grantTarget, grantPermission, h("button", {
        class: "primary-btn", type: "button",
        onclick: () => {
          const value = grantTarget.value || "";
          const body = value.startsWith("team:")
            ? { team: value.slice(5), permission: grantPermission.value }
            : { user: value, permission: grantPermission.value };
          run(() => api.grantProject(detail.id, body));
        },
      }, icon("plus", "sm"), t("admin.grant")))));
  }

  // Agent sessions and Linux accounts (D-0043/D-0044): the switch, who runs
  // as the server account, and who cannot start sessions yet.
  function renderIsolation(data) {
    clear(isolationHost);
    if (!data) return;
    const members = data.members || [];
    const serverCount = Number(data.server_account_count || 0);
    const blockedCount = Number(data.blocked_count || 0);
    const toggle = h("input", {
      type: "checkbox", checked: Boolean(data.enforced), "data-session-isolation": "",
      onchange: () => run(() => api.saveSessionIsolation({ enforced: toggle.checked })),
    });
    const memberRow = (member) => {
      const runsAs = member.runs_as === "linux"
        ? pill(t("admin.isolation.runs_linux", { account: member.linux_account }), "ok")
        : member.runs_as === "blocked"
          ? pill(t("admin.isolation.runs_blocked"), "warn")
          : pill(t("admin.isolation.runs_server"), "");
      const reason = member.reason && member.runs_as === "server"
        ? h("span", { class: "muted", style: { fontSize: "var(--fs-xs)" } }, t(`admin.isolation.reason.${member.reason}`)) : null;
      const canMap = member.role !== "owner" && member.runs_as !== "linux";
      const mapButton = canMap ? h("button", {
        class: "ghost-btn sm", type: "button",
        onclick: () => run(() => api.saveSessionIsolation({ username: member.username, server_account: !member.server_account })),
      }, t(member.server_account ? "admin.isolation.unmap" : "admin.isolation.map")) : null;
      return row(userBadge(member.username), runsAs, reason, mapButton);
    };
    isolationHost.append(h("section", { class: "panel settings-panel", "data-admin-isolation": "" },
      h("div", { class: "panel-head" }, h("h3", null, t("admin.isolation.title"))),
      h("div", { class: "settings-list" },
        h("label", { class: "settings-toggle-row" }, toggle,
          h("div", { class: "settings-toggle-copy" },
            h("span", { class: "settings-toggle-title" }, t("admin.isolation.enforce")),
            h("span", { class: "settings-toggle-desc" }, t("admin.isolation.enforce_hint"))))),
      serverCount ? h("div", { class: "settings-note warn" }, icon("alert", "sm"),
        h("div", null, t("admin.isolation.server_warning", { count: serverCount }))) : null,
      blockedCount ? h("div", { class: "settings-note warn" }, icon("alert", "sm"),
        h("div", null, t("admin.isolation.blocked_note", { count: blockedCount }))) : null,
      members.length ? h("div", { class: "stack", style: { marginTop: "6px" } }, ...members.map(memberRow)) : null));
  }

  // Terminals (terminal_settings.go): off until an admin turns them on;
  // the Linux account for members without their own.
  function renderTerminal(data) {
    clear(terminalHost);
    if (!data) return;
    const toggle = h("input", {
      type: "checkbox", checked: Boolean(data.enabled), "data-terminal-enabled": "",
      onchange: () => run(() => api.saveTerminalSettings({ enabled: toggle.checked })),
    });
    const account = h("input", {
      class: "input", type: "text", value: data.account || "", spellcheck: false, autocomplete: "off",
      placeholder: t("admin.terminal.account_placeholder"), "aria-label": t("admin.terminal.account"),
      style: { width: "220px" }, "data-terminal-account": "",
    });
    const accountRow = data.accounts_supported ? h("div", { class: "settings-row" },
      h("div", { class: "settings-row-main" },
        h("div", { class: "settings-row-title" }, t("admin.terminal.account")),
        h("div", { class: "settings-row-desc" }, t("admin.terminal.account_hint"))),
      h("div", { class: "settings-row-control" }, account, h("button", {
        class: "ghost-btn sm", type: "button",
        onclick: () => run(() => api.saveTerminalSettings({ account: account.value.trim() })),
      }, t("admin.terminal.save")))) : null;
    terminalHost.append(h("section", { class: "panel settings-panel", "data-admin-terminal": "" },
      h("div", { class: "panel-head" }, h("h3", null, t("admin.terminal.title"))),
      h("div", { class: "settings-list" },
        h("label", { class: "settings-toggle-row" }, toggle,
          h("div", { class: "settings-toggle-copy" },
            h("span", { class: "settings-toggle-title" }, t("admin.terminal.enable")),
            h("span", { class: "settings-toggle-desc" }, t("admin.terminal.enable_hint")))),
        accountRow),
      data.server_is_root ? h("div", { class: "settings-note warn" }, icon("alert", "sm"),
        h("div", null, t("admin.terminal.root_warning"))) : null,
      !data.server_is_root && data.server_can_sudo ? h("div", { class: "settings-note warn" }, icon("alert", "sm"),
        h("div", null, t("admin.terminal.sudo_warning"))) : null,
      ...terminalLinks(data.links || [])));
  }

  // Members' own Linux accounts (terminal_account.go): a name another
  // member already uses waits here for an approval.
  function terminalLinks(links) {
    if (!links.length) return [];
    const decide = (link, approve) => run(() => api.saveTerminalSettings({
      link: { username: link.username, account: link.account, approve },
    }));
    return [
      h("div", { class: "settings-sub" }, t("admin.terminal.links")),
      h("p", { class: "settings-lead" }, t("admin.terminal.links_hint")),
      ...links.map((link) => row(
        h("b", null, userLabel(link.username)),
        h("code", null, link.account),
        link.status === "pending"
          ? pill(t("admin.terminal.link_pending", { names: (link.claimed_by || []).map(userLabel).join(", ") }), "warn")
          : pill(t("admin.terminal.link_linked"), "ok"),
        h("span", { class: "spacer" }),
        link.status === "pending" ? h("button", {
          class: "ghost-btn sm", type: "button", "data-terminal-approve": link.username,
          onclick: () => decide(link, true),
        }, t("admin.terminal.link_approve")) : null,
        h("button", {
          class: "ghost-btn sm", type: "button", "data-terminal-remove": link.username,
          onclick: () => decide(link, false),
        }, t(link.status === "pending" ? "admin.terminal.link_reject" : "admin.terminal.link_remove")))),
    ];
  }

  async function loadAll() {
    status.textContent = t("admin.loading");
    try {
      const [overview, usersData, teamsData, environment, isolation, terminal] = await Promise.all([
        api.orgOverview(), api.orgUsers(), api.orgTeams(),
        api.personalEnvironment().catch(() => null),
        api.sessionIsolation().catch(() => null),
        api.terminalSettings().catch(() => null),
      ]);
      renderIsolation(isolation?.isolation || null);
      renderTerminal(terminal?.terminal || null);
      state.org = overview;
      state.users = usersData.users || [];
      upsertUsers(state.users);
      state.linux = usersData.linux_accounts || {};
      state.teams = teamsData.teams || [];
      state.capability = environment?.settings?.capability || null;
      state.projects = overview.all_projects || overview.projects || [];
      if (!state.selectedProject || !state.projects.some(
        (project) => project.id === state.selectedProject)) {
        state.selectedProject = state.projects[0]?.id || "";
      }
      renderUsers();
      renderTeams();
      await loadProject();
      status.textContent = "";
    } catch (err) {
      status.textContent = "";
      fail(err);
    }
  }

  root.append(
    h("section", { class: "panel settings-panel" },
      h("div", { class: "panel-head" },
        h("h3", null, t("admin.title")),
        h("div", { class: "row tight" }, status,
          h("button", {
            class: "ghost-btn", type: "button", onclick: () => loadAll(),
          }, icon("refresh", "sm"), t("admin.refresh")))),
      h("p", { class: "settings-lead" }, t("admin.hint")),
      h("div", { class: "settings-footnote" }, icon("shield", "sm"),
        h("span", null, t("admin.guard_hint")))),
    errorNote, isolationHost, terminalHost, nav, usersHost, teamsHost, grantsHost);
  selectSection("users");
  loadAll();
  return root;
}
