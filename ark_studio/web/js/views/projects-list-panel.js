// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Personal › My projects (everyone) and Admin › Project storage
// (organization admins: every project, with its folder).  One row per
// project: name, state, the person's permission, last activity, members;
// actions only where the person may act: open, export, archive/unarchive.
// Model: ../projects-list-model.js; archive: ./archive-panel.js strings.
import { h, clear, relativeTime } from "../dom.js";
import { t } from "../i18n.js";
import { api, projectRequest, exportUrl } from "../api.js";
import { confirmDialog } from "../components.js";
import { exportFileName } from "../download-link.js";
import { formatBytes, projectRows } from "../projects-list-model.js";

export function projectsListPanel(ctx, { admin = false } = {}) {
  const list = h("div", { class: "projects-list", "data-projects-list": admin ? "all" : "mine" });
  const count = h("span", { class: "pill" });
  const panel = h("section", { class: "panel settings-panel", "data-projects-panel": admin ? "all" : "mine" },
    h("div", { class: "panel-head" }, h("h3", null, t(admin ? "projects_list.title_all" : "projects_list.title_mine")), count),
    h("p", { class: "settings-lead" }, t(admin ? "projects_list.lead_all" : "projects_list.lead_mine")),
    list);
  const local = Boolean(ctx.S.session?.local);

  async function setArchived(row, archive) {
    const ok = await confirmDialog(t(archive ? "settings.archive.confirm" : "settings.archive.confirm_unarchive", { name: row.name }),
      { title: t(archive ? "settings.archive.title" : "settings.archive.unarchive"),
        confirmLabel: t(archive ? "settings.archive.button" : "settings.archive.unarchive") });
    if (!ok) return;
    const path = archive ? "/api/project/archive" : "/api/project/unarchive";
    try {
      const data = row.open
        ? await (archive ? api.archiveProject() : api.unarchiveProject())
        : await projectRequest(row.id, path, { method: "POST", body: {} });
      const n = Number(data?.sessions_closed) || 0;
      ctx.toast(archive
        ? (n > 0 ? t("settings.archive.done_sessions", { name: row.name, n }) : t("settings.archive.done", { name: row.name }))
        : t("settings.archive.undone", { name: row.name }), "ok");
      if (row.open) await ctx.refresh?.();
      await load();
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  function render(rows) {
    clear(list);
    count.textContent = String(rows.length);
    if (!rows.length) { list.appendChild(h("p", { class: "agent-empty" }, t("projects_list.empty"))); return; }
    list.appendChild(h("div", { class: "projects-row head", role: "row" },
      h("span", { class: "projects-col-name" }, t("projects_list.col.name")),
      h("span", { class: "projects-col-perm" }, t("projects_list.col.permission")),
      h("span", { class: "projects-col-active" }, t("projects_list.col.last_active")),
      h("span", { class: "projects-col-members" }, t("projects_list.col.members")),
      h("span", { class: "projects-col-size" }, t("projects_list.col.size")),
      h("span", { class: "projects-col-actions" }, t("projects_list.col.actions"))));
    for (const row of rows) {
      const name = row.actions.open
        ? h("button", { class: "projects-name link", type: "button", "data-open-project": row.id,
          onclick: () => ctx.switchProject?.({ id: row.id, name: row.name }) }, row.name)
        : h("b", { class: "projects-name" }, row.name);
      const actions = h("span", { class: "projects-actions" },
        row.actions.export ? h("a", { class: "ghost-btn sm", href: exportUrl("project", row.id),
          download: exportFileName(row.name, "project"), "data-project-export": row.id }, t("projects_list.export")) : null,
        row.actions.archive ? h("button", { class: "ghost-btn sm", type: "button", "data-project-archive": row.id,
          onclick: () => setArchived(row, row.status !== "archived") },
        t(row.status === "archived" ? "settings.archive.unarchive" : "projects_list.archive")) : null);
      const hasSize = row.sizeBytes !== null;
      const dbStr = row.dbBytes !== null ? formatBytes(row.dbBytes) : "0 B";
      const attachStr = row.attachmentsBytes !== null ? formatBytes(row.attachmentsBytes) : "0 B";
      const breakdown = hasSize ? t("projects_list.size_breakdown", { db: dbStr, attachments: attachStr }) : "";
      const sizeCell = hasSize
        ? h("span", { class: "projects-cell-size", title: breakdown },
          h("span", { class: "projects-size-total" }, formatBytes(row.sizeBytes)),
          h("span", { class: "projects-size-sub" }, breakdown))
        : h("span", { class: "projects-cell-size muted" }, "—");
      list.appendChild(h("div", { class: `projects-row ${row.status}`, role: "row", "data-project-row": row.id },
        h("span", { class: "projects-cell-name" }, name,
          row.open ? h("span", { class: "pill ok" }, t("projects_list.open_now")) : null,
          row.status !== "active" ? h("span", { class: "pill" }, t(`projects_list.status.${row.status}`)) : null,
          row.location ? h("code", { class: "projects-location", title: row.location }, row.location) : null),
        h("span", { class: "projects-col-perm" }, t(`projects_list.permission.${row.permission}`)),
        h("span", { class: "projects-col-active", title: row.lastActive }, row.lastActive ? relativeTime(row.lastActive) : "—"),
        h("span", { class: "projects-col-members" }, row.members === null ? "—" : String(row.members)),
        sizeCell,
        actions));
    }
  }

  async function load() {
    try {
      const data = await api.projects();
      render(projectRows(data?.projects || [], { admin, local, openId: ctx.S.project?.id || "" }));
    } catch (err) {
      clear(list);
      list.appendChild(h("p", { class: "agent-empty" }, err.message));
    }
  }
  load();
  return panel;
}
