// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Project › Data: archive or unarchive the open project (project
// admins; server routes_projectarchive.go).  An archived project is
// read-only, leaves the project picker's main grid for its "Archived"
// section and runs no agent sessions or scheduled tasks; all data is kept.

import { h } from "../dom.js";
import { icon } from "../icons.js";
import { t } from "../i18n.js";
import { api } from "../api.js";
import { confirmDialog } from "../components.js";
import { mergeProjectSummary, withArchivedFlag } from "../project-picker-model.js";
import { isProjectAdmin } from "../capabilities.js";

/**
 * Whether this person may archive the open project (the tutorial: never).
 * Admin-only, not manage_project (T-0571): archive/unarchive is intentionally
 * not covered by a capability.
 */
export function canArchiveProject(S) {
  const project = S?.project;
  if (!project?.id || project.demo || project.id === "ark-demo") return false;
  return isProjectAdmin(S?.session);
}

/** What the panel shows, or null when the person cannot archive. */
export function archivePanelModel(S) {
  if (!canArchiveProject(S)) return null;
  const archived = S.project.archived === true;
  const name = S.project.name || S.project.id;
  return {
    archived,
    lead: t(archived ? "settings.archive.lead_archived" : "settings.archive.lead"),
    button: t(archived ? "settings.archive.unarchive" : "settings.archive.button"),
    confirm: t(archived ? "settings.archive.confirm_unarchive" : "settings.archive.confirm", { name }),
  };
}

/** The toast after a successful reply. */
export function archiveToast(archive, name, data = {}) {
  if (!archive) return t("settings.archive.undone", { name });
  const n = Number(data?.sessions_closed) || 0;
  return n > 0 ? t("settings.archive.done_sessions", { name, n }) : t("settings.archive.done", { name });
}

/** Applies an archive / unarchive reply to the app state. */
export function applyArchiveReply(S, archive, data = {}) {
  S.project = mergeProjectSummary(S.project, data?.summary || {});
  if (archive) S.project.archived = true;
  else delete S.project.archived;
  S.projects = withArchivedFlag(S.projects, S.project.id, archive);
}

/** section.panel.settings-panel, or null for people who cannot archive. */
export function archivePanel(ctx) {
  const model = archivePanelModel(ctx.S);
  if (!model) return null;
  const { archived } = model;
  const button = h("button", {
    class: "btn", type: "button",
    onclick: async () => {
      const name = ctx.S.project?.name || ctx.S.project?.id || "";
      const ok = await confirmDialog(model.confirm, {
        title: t(archived ? "settings.archive.unarchive" : "settings.archive.title"),
        confirmLabel: model.button,
      });
      if (!ok) return;
      button.disabled = true;
      try {
        const data = archived ? await api.unarchiveProject() : await api.archiveProject();
        applyArchiveReply(ctx.S, !archived, data);
        ctx.toast?.(archiveToast(!archived, name, data), "ok");
        ctx.renderTopbar?.();
        ctx.refresh?.();
      } catch (err) {
        button.disabled = false;
        ctx.toast?.(err?.message || String(err), "err");
      }
    },
  }, icon("archive", "sm"), model.button);
  return h("section", { class: "panel settings-panel archive-project-panel", "data-archived": archived ? "true" : "false" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.archive.title")),
      archived ? h("span", { class: "pill project-archived-pill" }, t("project.archived")) : null),
    h("p", { class: "settings-lead" }, model.lead),
    h("div", { class: "assistant-api-actions" }, button));
}
