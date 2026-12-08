// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Admin › GPU: server ownership & sharing policy modal and badges (T-0495).

import { h } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { openModal } from "../components.js";
import { resolveGpuServerScope } from "../gpu-model.js";

export { resolveGpuServerScope };

/** Pill describing a GPU server's ownership / sharing scope. */
export function gpuScopeBadge(server, { defaultScope = "", authRequired = false } = {}) {
  const pill = (text, kind = "") => h("span", { class: `pill ${kind}`.trim() }, text);
  const eff = resolveGpuServerScope(server, { defaultScope, authRequired });
  if (eff === "owner") {
    const owner = String(server?.owner || "").trim();
    return pill(owner ? t("settings.gpu.scope_owner_named", { owner }) : t("settings.gpu.scope_owner"), "accent");
  }
  if (eff === "users") {
    const n = (server?.allowed_users?.length || 0) + (server?.allowed_teams?.length || 0);
    return pill(t("settings.gpu.scope_users", { n }), "warn");
  }
  if (eff === "projects") {
    return pill(t("settings.gpu.scope_projects", { n: (server?.projects || []).length }), "warn");
  }
  if (eff === "project") return pill(t("settings.gpu.scope_project"));
  return pill(t("settings.gpu.scope_all"), "ok");
}

function checkboxGrid(items, selectedSet, attr) {
  const box = h("div", { class: "gpu-picker-grid" });
  const inputs = [];
  for (const item of items) {
    const cb = h("input", { type: "checkbox", value: item.value, [attr]: item.value });
    cb.checked = selectedSet.has(String(item.value).toLowerCase());
    inputs.push(cb);
    box.append(h("label", { class: "gpu-form-check" }, cb, h("span", null, item.label)));
  }
  return { box, inputs, values: () => inputs.filter((cb) => cb.checked).map((cb) => cb.value) };
}

/** Open the Admin › GPU server create/edit modal with 5-scope access controls. */
export function openGpuServerModal(ctx, gpuState, existing, { onSaved }) {
  const isEdit = Boolean(existing?.name);
  const authRequired = Boolean(ctx.S.session && !ctx.S.session.local);
  const initBackend = existing?.backend || "ssh_gpu";
  const initScope = isEdit
    ? resolveGpuServerScope(existing, { defaultScope: gpuState.defaultScope, authRequired })
    : (authRequired ? "owner" : (gpuState.defaultScope || "all"));
  const bc = existing?.backend_config || {};

  const nameIn = h("input", { class: "input", value: existing?.name || "", placeholder: t("settings.gpu.field_name_placeholder"), "data-gpu-field": "name" });
  const backendSel = h("select", { class: "select", "data-gpu-field": "backend" },
    h("option", { value: "ssh_gpu" }, t("settings.gpu.backend_ssh_gpu")),
    h("option", { value: "ssh_exec" }, t("settings.gpu.backend_ssh_exec")),
    h("option", { value: "slurm" }, t("settings.gpu.backend_slurm")),
    h("option", { value: "local_exec" }, t("settings.gpu.backend_local_exec")),
    h("option", { value: "external_script" }, t("settings.gpu.backend_external_script")));
  backendSel.value = initBackend;

  const scopeSel = h("select", { class: "select", "data-gpu-field": "scope" },
    h("option", { value: "owner" }, t("settings.gpu.scope_opt_owner")),
    h("option", { value: "users" }, t("settings.gpu.scope_opt_users")),
    h("option", { value: "projects" }, t("settings.gpu.scope_opt_projects")),
    h("option", { value: "project" }, t("settings.gpu.scope_opt_project")),
    h("option", { value: "all" }, t("settings.gpu.scope_opt_all")));
  scopeSel.value = initScope;

  const ownerIn = h("input", {
    class: "input",
    value: existing?.owner || ctx.S.session?.user || "",
    placeholder: ctx.S.session?.user || "owner", // i18n-ignore: placeholder username
    "data-gpu-field": "owner",
  });
  const ownerField = h("div", { class: "field full" },
    h("label", null, t("settings.gpu.field_owner")),
    ownerIn,
    h("div", { class: "physics-hint" }, t("settings.gpu.field_owner_hint")));

  const allowedUsersIn = h("input", {
    class: "input",
    value: Array.isArray(existing?.allowed_users) ? existing.allowed_users.join(", ") : "",
    placeholder: t("settings.gpu.field_allowed_users_placeholder"),
    "data-gpu-field": "allowed_users",
  });
  const allowedTeamsIn = h("input", {
    class: "input",
    value: Array.isArray(existing?.allowed_teams) ? existing.allowed_teams.join(", ") : "",
    placeholder: t("settings.gpu.field_allowed_teams_placeholder"),
    "data-gpu-field": "allowed_teams",
  });
  const usersPickerHost = h("div", { class: "stack" });
  const usersField = h("div", { class: "field full" },
    h("label", null, t("settings.gpu.field_allowed_users")),
    usersPickerHost,
    allowedUsersIn,
    h("label", { style: { marginTop: "6px" } }, t("settings.gpu.field_allowed_teams")),
    allowedTeamsIn);

  const selectedProjects = new Set((Array.isArray(existing?.projects) ? existing.projects : (ctx.S.project?.id ? [ctx.S.project.id] : []))
    .map((p) => String(p || "").toLowerCase()));
  const projectList = (ctx.S.projects || []).filter((p) => p?.id && !p.demo && p.id !== "ark-demo");
  const projPicker = checkboxGrid(
    projectList.map((p) => ({ value: p.id, label: `${p.name || p.id} (${p.id})` })),
    selectedProjects,
    "data-gpu-project-pick",
  );
  const projectsExtraIn = h("input", {
    class: "input",
    value: (Array.isArray(existing?.projects) ? existing.projects : [])
      .filter((id) => !projectList.some((p) => p.id.toLowerCase() === String(id).toLowerCase()))
      .join(", "),
    placeholder: ctx.S.project?.id || "prj_...", // i18n-ignore: project id sample
    "data-gpu-field": "projects",
  });
  const projectsField = h("div", { class: "field full" },
    h("label", null, t("settings.gpu.field_projects")),
    projectList.length ? projPicker.box : null,
    projectsExtraIn,
    ctx.S.project?.id ? h("div", { class: "physics-hint" }, t("settings.gpu.field_projects_hint", { id: ctx.S.project.id })) : null);

  const allWarnBox = h("div", { class: "settings-note warn" }, icon("shield", "sm"),
    h("div", null, t("settings.gpu.scope_all_warn")));

  // Async populate org users & teams checkboxes for the "users" scope.
  let userGrid = null;
  let teamGrid = null;
  if (authRequired) {
    Promise.all([
      api.orgUsers?.().catch(() => null),
      api.orgTeams?.().catch(() => null),
    ]).then(([uData, tData]) => {
      const users = (uData?.users || []).filter((u) => !u.disabled);
      const teams = tData?.teams || [];
      const uSel = new Set((existing?.allowed_users || []).map((x) => String(x).toLowerCase()));
      const tSel = new Set((existing?.allowed_teams || []).map((x) => String(x).toLowerCase()));
      if (users.length) {
        userGrid = checkboxGrid(users.map((u) => ({ value: u.username, label: u.display_name ? `${u.display_name} (${u.username})` : u.username })), uSel, "data-gpu-user-pick");
        usersPickerHost.append(userGrid.box);
      }
      if (teams.length) {
        teamGrid = checkboxGrid(teams.map((tm) => ({ value: tm.name || tm.id, label: tm.name || tm.id })), tSel, "data-gpu-team-pick");
        usersPickerHost.append(h("div", { class: "physics-hint", style: { marginTop: "4px" } }, t("settings.gpu.field_allowed_teams")), teamGrid.box);
      }
    }).catch(() => {});
  }

  const hostIn = h("input", { class: "input", value: existing?.host && existing.host !== "localhost" ? existing.host : "", placeholder: "10.0.0.10", "data-gpu-field": "host" });
  const portIn = h("input", { class: "input", type: "number", min: "1", max: "65535", value: existing?.port ? String(existing.port) : "", placeholder: String(gpuState.status?.defaults?.port || 22), "data-gpu-field": "port" });
  const userIn = h("input", { class: "input", value: existing?.user || "", placeholder: gpuState.status?.defaults?.user || "", "data-gpu-field": "user" });
  const hostField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_host")), hostIn);
  const portField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_port")), portIn);
  const userField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_user")), userIn);

  const scriptIn = h("input", { class: "input", value: bc.script || "", placeholder: t("settings.gpu.field_script_placeholder"), "data-gpu-field": "script" });
  const scriptTimeoutIn = h("input", { class: "input", type: "number", min: "1", max: "300", value: bc.timeout_seconds ? String(bc.timeout_seconds) : "30", "data-gpu-field": "script_timeout" });
  const injectEnvIn = h("input", { type: "checkbox", checked: bc.inject_ark_env !== false, "data-gpu-field": "inject_ark_env" });
  injectEnvIn.checked = bc.inject_ark_env !== false;
  const scriptField = h("div", { class: "field full" }, h("label", null, t("settings.gpu.field_script")), scriptIn);
  const scriptTimeoutField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_script_timeout")), scriptTimeoutIn);
  const injectEnvField = h("div", { class: "field full" },
    h("label", { class: "gpu-form-check" }, injectEnvIn, h("span", null, t("settings.gpu.field_inject_env"))));

  const slurmPartIn = h("input", { class: "input", value: bc.partition || "", placeholder: "gpu" }); // i18n-ignore: slurm partition sample
  const slurmAcctIn = h("input", { class: "input", value: bc.account || "" });
  const slurmQosIn = h("input", { class: "input", value: bc.qos || "" });
  const slurmLocalIn = h("input", { type: "checkbox", checked: Boolean(bc.local) });
  slurmLocalIn.checked = Boolean(bc.local);
  const slurmPartField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_slurm_partition")), slurmPartIn);
  const slurmAcctField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_slurm_account")), slurmAcctIn);
  const slurmQosField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_slurm_qos")), slurmQosIn);
  const slurmLocalField = h("div", { class: "field full" },
    h("label", { class: "gpu-form-check" }, slurmLocalIn, h("span", null, t("settings.gpu.field_slurm_local"))));

  const tagsIn = h("input", { class: "input", value: (existing?.tags || []).join(", "), placeholder: t("settings.gpu.field_tags_placeholder"), "data-gpu-field": "tags" });
  const noteIn = h("input", { class: "input", value: existing?.note || "", "data-gpu-field": "note" });
  const enabledIn = h("input", { type: "checkbox", checked: existing ? existing.enabled !== false : true, "data-gpu-field": "enabled" });
  enabledIn.checked = existing ? existing.enabled !== false : true;

  const errBox = h("div", { class: "settings-note warn", hidden: true });
  const syncVisibility = () => {
    const bk = backendSel.value;
    const isExt = bk === "external_script";
    const isSlurm = bk === "slurm";
    const needsSSH = bk === "ssh_gpu" || bk === "ssh_exec" || (isSlurm && !slurmLocalIn.checked);
    hostField.hidden = !needsSSH;
    portField.hidden = !needsSSH;
    userField.hidden = !needsSSH;
    scriptField.hidden = !isExt;
    scriptTimeoutField.hidden = !isExt;
    injectEnvField.hidden = !isExt;
    slurmPartField.hidden = !isSlurm;
    slurmAcctField.hidden = !isSlurm;
    slurmQosField.hidden = !isSlurm;
    slurmLocalField.hidden = !isSlurm;
    ownerField.hidden = scopeSel.value !== "owner" && scopeSel.value !== "users";
    usersField.hidden = scopeSel.value !== "users";
    projectsField.hidden = scopeSel.value !== "projects";
    allWarnBox.hidden = scopeSel.value !== "all";
  };
  backendSel.addEventListener("change", syncVisibility);
  scopeSel.addEventListener("change", syncVisibility);
  slurmLocalIn.addEventListener("change", syncVisibility);
  syncVisibility();

  const saveBtn = h("button", { class: "primary-btn", type: "button", "data-gpu-save": "" },
    icon("check", "sm"), t("settings.gpu.save_server"));
  const cancelBtn = h("button", { class: "ghost-btn", type: "button" }, t("action.cancel"));
  const modal = openModal({
    title: t(isEdit ? "settings.gpu.edit_server" : "settings.gpu.add_server"),
    wide: true,
    body: h("div", { class: "stack" },
      h("div", { class: "assistant-api-grid" },
        h("div", { class: "field" }, h("label", null, t("settings.gpu.field_name")), nameIn),
        h("div", { class: "field" }, h("label", null, t("settings.gpu.field_backend")), backendSel),
        h("div", { class: "field full" }, h("label", null, t("settings.gpu.field_scope")), scopeSel),
        ownerField,
        usersField,
        projectsField,
        allWarnBox,
        hostField, portField, userField,
        scriptField, scriptTimeoutField, injectEnvField,
        slurmPartField, slurmAcctField, slurmQosField, slurmLocalField,
        h("div", { class: "field" }, h("label", null, t("settings.gpu.field_tags")), tagsIn),
        h("div", { class: "field" }, h("label", null, t("settings.gpu.field_note")), noteIn),
        h("div", { class: "field full" },
          h("label", { class: "gpu-form-check" }, enabledIn, h("span", null, t("settings.gpu.field_enabled"))))),
      errBox,
      h("div", { class: "assistant-api-actions" }, saveBtn, cancelBtn)),
  });
  cancelBtn.addEventListener("click", () => modal.close(false));
  const mergeList = (...lists) => [...new Set(lists.flat().map((s) => String(s || "").trim()).filter(Boolean))];
  saveBtn.addEventListener("click", async () => {
    errBox.hidden = true;
    const name = nameIn.value.trim();
    const bk = backendSel.value;
    const needsSSH = bk === "ssh_gpu" || bk === "ssh_exec" || (bk === "slurm" && !slurmLocalIn.checked);
    if (!name) { errBox.hidden = false; errBox.textContent = t("settings.gpu.name_required"); return; }
    if (bk === "external_script" && !scriptIn.value.trim().startsWith("/")) { errBox.hidden = false; errBox.textContent = t("settings.gpu.script_required"); return; }
    if (needsSSH && !hostIn.value.trim()) { errBox.hidden = false; errBox.textContent = t("settings.gpu.host_required"); return; }
    const payload = {
      name, backend: bk, scope: scopeSel.value,
      tags: tagsIn.value.split(",").map((s) => s.trim()).filter(Boolean),
      note: noteIn.value.trim(), enabled: enabledIn.checked,
    };
    if (isEdit && existing.name !== name) payload.original_name = existing.name;
    if (scopeSel.value === "owner" || scopeSel.value === "users") {
      payload.owner = ownerIn.value.trim();
    }
    if (scopeSel.value === "users") {
      payload.allowed_users = mergeList(userGrid ? userGrid.values() : [], allowedUsersIn.value.split(","));
      payload.allowed_teams = mergeList(teamGrid ? teamGrid.values() : [], allowedTeamsIn.value.split(","));
    }
    if (scopeSel.value === "projects") {
      payload.projects = mergeList(projPicker.values(), projectsExtraIn.value.split(","));
    }
    if (needsSSH) {
      payload.host = hostIn.value.trim();
      if (portIn.value.trim()) payload.port = Number(portIn.value.trim());
      payload.user = userIn.value.trim();
    }
    if (bk === "external_script") {
      const cfg = { script: scriptIn.value.trim(), inject_ark_env: injectEnvIn.checked };
      if (scriptTimeoutIn.value.trim()) cfg.timeout_seconds = Number(scriptTimeoutIn.value.trim());
      payload.backend_config = cfg;
    } else if (bk === "slurm") {
      const cfg = {};
      if (slurmPartIn.value.trim()) cfg.partition = slurmPartIn.value.trim();
      if (slurmAcctIn.value.trim()) cfg.account = slurmAcctIn.value.trim();
      if (slurmQosIn.value.trim()) cfg.qos = slurmQosIn.value.trim();
      if (slurmLocalIn.checked) cfg.local = true;
      payload.backend_config = Object.keys(cfg).length ? cfg : null;
    }
    saveBtn.disabled = true;
    try {
      await api.gpuServerUpsert(payload);
      ctx.toast(t("settings.gpu.saved_toast", { name }), "ok");
      modal.close(true);
      await onSaved?.();
    } catch (err) {
      errBox.hidden = false;
      errBox.textContent = err.message;
    } finally {
      saveBtn.disabled = false;
    }
  });
}
