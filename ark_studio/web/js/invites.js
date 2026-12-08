// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear, fmtDate, copyText } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { confirmDialog, openModal } from "./components.js";
import { userBadge } from "./users.js";
import {
  INVITE_PERMISSIONS, INVITE_EXPIRY_DAYS, INVITE_MAX_USES, INVITE_DEFAULTS,
  CAPABILITY_KEYS, resolvePresetCapabilities, diffCapabilitiesFromPreset, capabilityBadges,
  permissionKey, maxUsesKey, expiryKey, inviteSummaryParts, sortInvites, joinModel,
  grantRowRules, grantablePermissions, grantCandidates,
} from "./invites-model.js";

// Project invite links: Settings › Project › Members (project admins) and
// the "Join project" dialog for <server>/#/join/<token>.  The server checks
// every action again (routes_invites.go); the token is only ever sent in a
// request body, never in a URL the server sees.

export { parseJoinHash } from "./invites-model.js";

const tk = ([key, params]) => (key ? t(key, params) : params.text || "");

/** Human label of a project permission. */
export function permissionLabel(permission) { return tk(permissionKey(permission)); }
const maxUsesLabel = (n) => tk(maxUsesKey(n));
const expiryLabel = (days) => tk(expiryKey(days));

/** One line describing an invite row of the list. */
function inviteSummary(invite) {
  return inviteSummaryParts(invite).map(([key, params]) => (key === "invite.expires_on"
    ? t(key, { date: fmtDate(params.date) }) : tk([key, params]))).join(" · ");
}

function pill(text, kind = "") {
  return h("span", { class: `pill ${kind}`.trim() }, text);
}

function selectOf(values, selected, label) {
  return h("select", { class: "select" }, ...values.map((value) => h("option", {
    value: String(value), selected: String(value) === String(selected),
  }, label(value))));
}

/** Settings › Project › Members: who has access, their grants and the invite links. */
export function renderMembersPanel(ctx) {
  const projectId = ctx.S.project?.id || "";
  const root = h("div", { class: "stack", "data-members-panel": "" });
  const membersHost = h("div", { class: "stack" });
  const listHost = h("div", { class: "settings-list", "data-invite-list": "" });
  const createdHost = h("div", { "data-invite-created": "" });
  const signupNote = h("div");
  const state = { invites: [], settings: null };

  const permission = selectOf(INVITE_PERMISSIONS, INVITE_DEFAULTS.permission, permissionLabel);
  permission.dataset.invitePermission = "";
  const expires = selectOf(INVITE_EXPIRY_DAYS, INVITE_DEFAULTS.expires_days, expiryLabel);
  expires.dataset.inviteExpires = "";
  const maxUses = selectOf(INVITE_MAX_USES, INVITE_DEFAULTS.max_uses, maxUsesLabel);
  maxUses.dataset.inviteMaxUses = "";
  const allowSignup = h("input", { type: "checkbox", checked: INVITE_DEFAULTS.allow_signup, "data-invite-signup": "" });
  const label = h("input", { class: "input", maxlength: 80, placeholder: t("invite.label_placeholder"), "data-invite-label": "" });
  const createButton = h("button", { class: "primary-btn", type: "button", "data-invite-create": "" },
    icon("plus", "sm"), t("invite.create"));

  function renderCapBadges(perm, caps) {
    const list = capabilityBadges(perm, caps);
    if (!list.length) return null;
    return h("span", { class: "cap-badges" }, ...list.map(([key, params, kind]) => pill(t(key, params), kind)));
  }

  function buildCapEditor({ initialPerm, initialCaps = null, disabled = false, summaryKey = "cap.customize", onSave = null }) {
    let currentPerm = initialPerm;
    const boxes = new Map();
    const serversIn = h("input", {
      class: "input sm",
      disabled,
      placeholder: t("cap.allowed_gpu_placeholder"),
      "data-cap-gpu-servers": "",
    });
    const serversField = h("div", { class: "field cap-gpu-field" },
      h("label", null, t("cap.allowed_gpu_label")),
      serversIn,
      h("div", { class: "physics-hint" }, t("cap.allowed_gpu_hint")));
    const syncGpuVisibility = () => {
      const useGpu = Boolean(boxes.get("use_gpu")?.checked);
      serversField.hidden = !useGpu;
    };
    const grid = h("div", { class: "cap-grid" }, ...CAPABILITY_KEYS.map((key) => {
      const cb = h("input", { type: "checkbox", disabled, "data-cap-key": key });
      if (key === "use_gpu") cb.addEventListener("change", syncGpuVisibility);
      boxes.set(key, cb);
      return h("label", { class: "gpu-form-check", title: t(`cap.${key}_hint`) }, cb, h("span", null, t(`cap.${key}`)));
    }));
    const applyState = (perm, caps = null) => {
      currentPerm = perm;
      const eff = resolvePresetCapabilities(perm, caps);
      for (const key of CAPABILITY_KEYS) {
        const cb = boxes.get(key);
        if (cb) cb.checked = Boolean(eff[key]);
      }
      serversIn.value = (eff.allowed_gpu_servers || []).join(", ");
      syncGpuVisibility();
    };
    applyState(initialPerm, initialCaps);
    const readCaps = () => {
      const stateObj = {};
      for (const key of CAPABILITY_KEYS) stateObj[key] = Boolean(boxes.get(key)?.checked);
      stateObj.allowed_gpu_servers = serversIn.value.split(",").map((s) => s.trim()).filter(Boolean);
      return stateObj;
    };
    const readOverrides = () => diffCapabilitiesFromPreset(currentPerm, readCaps());
    const saveBtn = onSave ? h("button", {
      class: "primary-btn sm", type: "button", disabled, "data-cap-save": "",
      onclick: () => onSave(readCaps()),
    }, icon("check", "sm"), t("action.save")) : null;
    const details = h("details", { class: "cap-editor" },
      h("summary", null, t(summaryKey)),
      grid,
      serversField,
      saveBtn ? h("div", { class: "assistant-api-actions" }, saveBtn) : null);
    return { el: details, applyPreset: (perm) => applyState(perm, null), readCaps, readOverrides };
  }

  const inviteCaps = buildCapEditor({ initialPerm: INVITE_DEFAULTS.permission, summaryKey: "cap.invite_customize" });
  permission.addEventListener("change", () => inviteCaps.applyPreset(permission.value));

  const field = (text, control) => h("div", { class: "field" }, h("label", null, text), control);

  function showCreated(url) {
    clear(createdHost);
    if (!url) return;
    const input = h("input", { class: "input", readonly: true, value: url, "data-invite-url": "",
      onfocus: (e) => e.target.select() });
    createdHost.append(h("div", { class: "invite-created-box" },
      h("div", { class: "invite-created-title" }, t("invite.created_title")),
      h("div", { class: "physics-hint" }, t("invite.created_hint")),
      h("div", { class: "invite-created-row" }, input,
        h("button", {
          class: "primary-btn sm", type: "button", "data-invite-copy": "",
          onclick: async () => {
            const ok = await copyText(url);
            ctx.toast(t(ok ? "invite.copied" : "invite.copy_failed"), ok ? "ok" : "err");
          },
        }, icon("copy", "sm"), t("invite.copy")))));
  }

  function renderList() {
    clear(listHost);
    const invites = sortInvites(state.invites);
    if (!invites.length) {
      listHost.append(h("div", { class: "empty sm" }, t("invite.none")));
      return;
    }
    for (const invite of invites) {
      const usable = invite.state === "valid";
      listHost.append(h("div", { class: "invite-row", "data-invite-id": invite.id },
        h("div", { class: "invite-row-main" },
          h("div", { class: "invite-row-title" },
            invite.label || t("invite.hint_label", { hint: invite.hint || "" })),
          h("div", { class: "physics-hint" }, inviteSummary(invite)),
          renderCapBadges(invite.permission, invite.capabilities)),
        pill(t(`invite.state.${invite.state}`), usable ? "ok" : "warn"),
        usable ? h("button", {
          class: "ghost-btn sm", type: "button", "data-invite-revoke": invite.id,
          onclick: async () => {
            if (!await confirmDialog(t("invite.revoke_confirm"), { title: t("invite.revoke"),
              confirmLabel: t("invite.revoke"), danger: true })) return;
            try {
              apply(await api.revokeProjectInvite(projectId, invite.id));
              ctx.toast(t("invite.revoked_toast"), "ok");
            } catch (err) { ctx.toast(err.message, "err"); }
          },
        }, icon("ban", "sm"), t("invite.revoke")) : null));
    }
  }

  function renderSignupNote() {
    clear(signupNote);
    const off = state.settings && state.settings.signup_enabled === false;
    allowSignup.disabled = off;
    if (off) {
      signupNote.append(h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null, t("invite.signup_off_org"))));
    }
  }

  function apply(data) {
    state.invites = data?.invites || [];
    state.settings = data?.settings || state.settings;
    renderList();
    renderSignupNote();
  }

  // Who has access, and (D-0048) the project's grants: a project admin
  // changes them here, an organization admin here or in Settings ›
  // Organization.  The server checks every change again (org/admin.go).
  const session = ctx.S.session || {};
  function renderGrants(detail) {
    clear(membersHost);
    const grants = detail?.grants || [];
    const teams = detail?.team_grants || [];
    const members = detail?.members || [];
    const roleOf = new Map(members.map((member) => [String(member.username || "").toLowerCase(), member.role]));
    const allowed = grantablePermissions(session);
    const change = async (body, revoke = false) => {
      try {
        const data = revoke ? await api.revokeProjectGrant(projectId, body) : await api.grantProject(projectId, body);
        renderGrants(data.project);
        ctx.toast(t(revoke ? "members.grant.revoked" : "members.grant.saved"), "ok");
      } catch (err) {
        ctx.toast(err.message, "err");
        loadMembers();
      }
    };
    const permSelect = (current, onChange, disabled) => {
      const values = allowed.includes(current) ? allowed : [...allowed, current];
      const select = selectOf(values, current, permissionLabel);
      select.disabled = disabled;
      select.classList.add("sm");
      select.setAttribute("aria-label", t("invite.access"));
      select.addEventListener("change", () => onChange(select.value));
      return select;
    };
    const row = (...children) => h("div", { class: "members-grant-row" }, ...children);
    const grantList = h("div", { class: "members-grant-list" });
    if (!grants.length && !teams.length) membersHost.append(h("div", { class: "empty sm" }, t("admin.none")));
    for (const grant of grants) {
      const role = roleOf.get(String(grant.username || "").toLowerCase()) || "";
      const rules = grantRowRules(session, grant.username, role);
      const revoke = h("button", { class: "ghost-btn sm", type: "button", disabled: !rules.editable,
        "data-grant-revoke": grant.username,
        onclick: async () => {
          if (!await confirmDialog(t("members.grant.revoke_confirm", { name: grant.display_name || grant.username }),
            { title: t("admin.revoke"), confirmLabel: t("admin.revoke"), danger: true })) return;
          change({ user: grant.username }, true);
        } }, icon("trash", "sm"), t("admin.revoke"));
      const isViewer = role === "viewer";
      const capEd = !isViewer && rules.editable ? buildCapEditor({
        initialPerm: grant.permission,
        initialCaps: grant.capabilities,
        onSave: (caps) => change({ user: grant.username, permission: grant.permission, capabilities: caps }),
      }) : null;
      grantList.append(h("div", { class: "members-grant-item" },
        row(
          h("span", { class: "members-grant-who" }, userBadge(grant.username, { size: "xs", showUsername: true })),
          role === "owner" || role === "admin" ? pill(t(`admin.role.${role}`)) : null,
          isViewer ? pill(t("cap.viewer_ceiling_badge"), "warn") : null,
          renderCapBadges(isViewer ? "read" : grant.permission, isViewer ? null : grant.capabilities),
          h("span", { "data-grant-user": grant.username },
            permSelect(grant.permission, (permission) => change({ user: grant.username, permission }), !rules.editable)),
          revoke,
          rules.reason ? h("span", { class: "physics-hint", style: { margin: 0 } }, t(`members.grant.locked_${rules.reason}`)) : null),
        capEd ? capEd.el : null));
    }
    for (const grant of teams) {
      const capEd = buildCapEditor({
        initialPerm: grant.permission,
        initialCaps: grant.capabilities,
        onSave: (caps) => change({ team: grant.team_id, permission: grant.permission, capabilities: caps }),
      });
      grantList.append(h("div", { class: "members-grant-item" },
        row(
          h("span", { class: "members-grant-who" }, icon("user", "sm"), h("span", null, grant.name)),
          renderCapBadges(grant.permission, grant.capabilities),
          h("span", { "data-grant-team": grant.team_id },
            permSelect(grant.permission, (permission) => change({ team: grant.team_id, permission }), false)),
          h("button", { class: "ghost-btn sm", type: "button", "data-grant-revoke-team": grant.team_id,
            onclick: async () => {
              if (!await confirmDialog(t("members.grant.revoke_confirm", { name: grant.name }),
                { title: t("admin.revoke"), confirmLabel: t("admin.revoke"), danger: true })) return;
              change({ team: grant.team_id }, true);
            } }, icon("trash", "sm"), t("admin.revoke"))),
        capEd.el));
    }
    if (grants.length || teams.length) membersHost.append(grantList);
    // Add a person or a team.
    const candidates = grantCandidates(session, members, grants);
    const grantedTeams = new Set(teams.map((grant) => grant.team_id));
    const teamChoices = (detail?.teams || []).filter((team) => !grantedTeams.has(team.id));
    if (candidates.length || teamChoices.length) {
      const target = h("select", { class: "select", "data-grant-target": "", "aria-label": t("members.grant.who") },
        ...candidates.map((member) => h("option", { value: `user:${member.username}` },
          t("members.grant.user_option", { name: member.display_name || member.username }))),
        ...teamChoices.map((team) => h("option", { value: `team:${team.id}` }, t("members.grant.team_option", { name: team.name }))));
      const permission = selectOf(allowed, allowed.includes("write") ? "write" : allowed[0], permissionLabel);
      permission.dataset.grantPermission = "";
      const addCaps = buildCapEditor({ initialPerm: permission.value, summaryKey: "cap.add_customize" });
      permission.addEventListener("change", () => addCaps.applyPreset(permission.value));
      membersHost.append(h("div", { class: "stack" },
        h("div", { class: "members-grant-add" },
          h("div", { class: "field" }, h("label", null, t("members.grant.who")), target),
          h("div", { class: "field" }, h("label", null, t("invite.access")), permission),
          h("button", { class: "primary-btn", type: "button", "data-grant-add": "",
            onclick: () => {
              const value = target.value || "";
              const body = value.startsWith("team:") ? { team: value.slice(5) } : { user: value.slice(5) };
              const caps = addCaps.readOverrides();
              change({ ...body, permission: permission.value, ...(caps ? { capabilities: caps } : {}) });
            } }, icon("plus", "sm"), t("admin.grant"))),
        addCaps.el));
    }
    membersHost.append(h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("members.grant.org_note"))));
  }

  async function loadMembers() {
    try {
      const data = await api.orgProject(projectId);
      renderGrants(data.project);
    } catch (err) {
      clear(membersHost);
      membersHost.append(h("div", { class: "settings-note" }, icon("alert", "sm"), h("div", null, err.message)));
    }
  }

  async function load() {
    try {
      apply(await api.projectInvites(projectId));
    } catch (err) {
      clear(listHost);
      listHost.append(h("div", { class: "settings-note" }, icon("alert", "sm"), h("div", null, err.message)));
    }
  }

  createButton.addEventListener("click", async () => {
    createButton.disabled = true;
    try {
      const caps = inviteCaps.readOverrides();
      const data = await api.createProjectInvite(projectId, {
        permission: permission.value,
        expires_days: Number(expires.value),
        max_uses: Number(maxUses.value),
        allow_signup: allowSignup.checked && !allowSignup.disabled,
        label: label.value.trim(),
        ...(caps ? { capabilities: caps } : {}),
      });
      apply(data);
      showCreated(data.url);
      label.value = "";
    } catch (err) {
      ctx.toast(err.message, "err");
    } finally {
      createButton.disabled = false;
    }
  });

  root.append(
    h("section", { class: "panel settings-panel" },
      h("div", { class: "panel-head" }, h("h3", null, t("invite.members_title"))),
      h("p", { class: "settings-lead" }, t("invite.members_lead")),
      membersHost),
    h("section", { class: "panel settings-panel", "data-invite-panel": "" },
      h("div", { class: "panel-head" }, h("h3", null, t("invite.panel_title"))),
      h("p", { class: "settings-lead" }, t("invite.panel_lead")),
      h("div", { class: "settings-grid-3" },
        field(t("invite.access"), permission),
        field(t("invite.expires"), expires),
        field(t("invite.max_uses"), maxUses)),
      h("div", { class: "field", style: { marginTop: "8px" } }, h("label", null, t("invite.label")), label),
      inviteCaps.el,
      h("label", { class: "settings-toggle-row", style: { padding: "6px 0" } },
        allowSignup,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("invite.allow_signup")))),
      signupNote,
      h("div", { class: "assistant-api-actions" }, createButton),
      createdHost,
      h("div", { class: "settings-sub" }, t("invite.links")),
      listHost));
  loadMembers();
  load();
  return root;
}

/** Organization admin: the invite sign-up switch (owners change it). */
export function renderInviteSignupSetting(ctx) {
  const box = h("input", { type: "checkbox", "data-invite-signup-org": "" });
  const note = h("div", { class: "settings-footnote" });
  const section = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("admin.invite_signup"))),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row" },
        box,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("admin.invite_signup_toggle")),
          h("span", { class: "settings-toggle-desc" }, t("admin.invite_signup_hint"))))),
    note);
  api.inviteSettings().then((data) => {
    const settings = data.settings || {};
    box.checked = settings.signup_enabled !== false;
    box.disabled = !settings.can_change;
    note.textContent = settings.can_change ? "" : t("admin.invite_signup_owner");
  }).catch(() => { section.classList.add("hidden"); });
  box.addEventListener("change", async () => {
    try {
      const data = await api.saveInviteSettings({ signup_enabled: box.checked });
      box.checked = data.settings?.signup_enabled !== false;
      ctx.toast(t("admin.invite_signup_saved"), "ok");
    } catch (err) {
      box.checked = !box.checked;
      ctx.toast(err.message, "err");
    }
  });
  return section;
}

/**
 * The Join project dialog for `#/join/<token>` in a signed-in workbench.
 * onJoined(project) opens the project.  Resolves when the dialog closes.
 */
export async function openJoinDialog(token, { onJoined, onDone } = {}) {
  let preview;
  try {
    preview = await api.invitePreview(token);
  } catch (err) {
    preview = { state: "invalid", error: err.message };
  }
  const model = joinModel(preview);
  const body = h("div", { class: "stack", "data-join-dialog": model.kind, style: { gap: "8px" } });
  const actions = [];
  if (model.kind === "unusable") {
    body.append(h("p", { class: "settings-lead" }, preview.error || t(model.message)));
    actions.push({ label: t("action.close"), primary: true, onClick: () => onDone?.() });
  } else {
    body.append(...[
      h("p", { style: { fontSize: "var(--fs-body)", margin: "0" } }, t("join.invited", { name: model.inviter, project: model.project })),
      h("div", { class: "row tight" }, pill(t("join.access", { perm: permissionLabel(model.permission) }), "ok")),
      model.user ? h("div", { class: "muted", style: { fontSize: "var(--fs-sm)" } }, t("join.signed_in_as", { user: model.user })) : null,
      model.kind === "member" ? h("p", { class: "settings-lead" }, t("join.member")) : null].filter(Boolean));
    actions.push({ label: t("action.cancel"), ghost: true, onClick: () => onDone?.() });
    actions.push({
      label: model.kind === "member" ? t("join.open") : t("join.button"),
      primary: true,
      onClick: async () => {
        try {
          const result = model.kind === "member" ? { project: { id: model.projectId, name: model.project } }
            : await api.acceptInvite(token);
          await onJoined?.(result.project || { id: model.projectId, name: model.project }, result);
          onDone?.();
          return true;
        } catch (err) {
          clear(body);
          body.append(h("p", { class: "settings-lead" }, err.message));
          return false;
        }
      },
    });
  }
  openModal({
    title: model.kind === "unusable" ? t("join.unavailable_title") : t("join.title"),
    body,
    actions,
    onClose: () => onDone?.(),
  });
  return model;
}
