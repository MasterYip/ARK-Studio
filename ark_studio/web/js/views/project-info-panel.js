// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Project › Project Info (T-0489): editable project name and
// description plus path/updated metadata, available in both Full and Simple
// modes alongside Archive & Delete project lifecycle controls.

import { h, relativeTime } from "../dom.js";
import { icon } from "../icons.js";
import { t } from "../i18n.js";
import { api } from "../api.js";

/** Whether the current viewer may rename / edit the open project's metadata. */
export function canEditProjectInfo(S) {
  const project = S?.project;
  if (!project?.id || project.demo || project.id === "ark-demo" || project.archived) return false;
  if (S?.session?.local) return true;
  const caps = S?.session?.project_capabilities;
  if (caps && typeof caps.manage_project === "boolean") return caps.manage_project;
  return S?.session?.project_permission === "admin";
}

/** section.panel.settings-panel.settings-project for Project › Project Info. */
export function projectInfoPanel(ctx) {
  const project = ctx.S?.project || {};
  const editable = canEditProjectInfo(ctx.S);
  let savedName = String(project.name || "");
  let savedDesc = String(project.description || "");

  const nameInput = h("input", {
    class: "input",
    type: "text",
    value: savedName,
    disabled: !editable,
    autocomplete: "off",
    "data-project-info-name": "1",
    placeholder: t("project.name"),
  });
  const descInput = h("textarea", {
    class: "textarea",
    style: { minHeight: "76px" },
    value: savedDesc,
    disabled: !editable,
    "data-project-info-desc": "1",
    placeholder: t("project.desc"),
  });
  const statusEl = h("span", { class: "settings-status" });
  const saveBtn = h("button", {
    class: "primary-btn sm",
    type: "button",
    disabled: true,
    "data-project-info-save": "1",
  }, icon("check", "sm"), t("action.save"));

  const syncDirty = () => {
    const dirty = nameInput.value.trim() !== savedName.trim() || descInput.value.trim() !== savedDesc.trim();
    saveBtn.disabled = !editable || !dirty;
    if (dirty && statusEl.textContent) statusEl.textContent = "";
  };
  nameInput.addEventListener("input", syncDirty);
  descInput.addEventListener("input", syncDirty);

  saveBtn.onclick = async () => {
    const nextName = nameInput.value.trim();
    const nextDesc = descInput.value.trim();
    if (!nextName) {
      ctx.toast?.(t("settings.project_info.name_required"), "err");
      nameInput.focus();
      return;
    }
    saveBtn.disabled = true;
    statusEl.textContent = t("node.saving");
    try {
      const data = await api.updateProject({ name: nextName, description: nextDesc });
      savedName = nextName;
      savedDesc = nextDesc;
      ctx.applyProject?.(data);
      ctx.renderTopbar?.();
      statusEl.textContent = t("toast.saved");
      ctx.toast?.(t("toast.saved"), "ok");
    } catch (err) {
      statusEl.textContent = "";
      ctx.toast?.(err?.message || String(err), "err");
      syncDirty();
    }
  };

  return h("section", { class: "panel settings-panel settings-project", "data-project-info-panel": "1" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.tab.project_info")),
      h("span", { class: "pill" }, t("settings.travels"))),
    h("p", { class: "settings-lead" }, t(editable ? "settings.project_info.lead" : "settings.project_info.readonly_hint")),
    h("div", { class: "field" }, h("label", null, t("project.name")), nameInput),
    h("div", { class: "field" }, h("label", null, t("project.desc")), descInput),
    editable ? h("div", { class: "assistant-api-actions" }, saveBtn, statusEl) : null,
    h("div", { class: "settings-kv", style: { marginTop: "12px" } },
      h("span", { class: "settings-kv-k" }, t("setupres.path_or_ref")),
      h("span", { class: "settings-kv-v mono", title: project.path || "" }, project.path || "—"),
      h("span", { class: "settings-kv-k" }, t("common.updated")),
      h("span", { class: "settings-kv-v" }, relativeTime(project.updated))),
    h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("settings.travels_hint"))));
}
