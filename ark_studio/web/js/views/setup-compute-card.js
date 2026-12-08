// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Splits visible compute servers between Project-open scopes (projects/project/all)
// and Personal/Admin scopes (owner/users) for Settings › Resources.

import { h } from "../dom.js";
import { t, hasKey } from "../i18n.js";
import { icon } from "../icons.js";

const PROJECT_SCOPES = new Set(["projects", "project", "all"]);

export function serverScopeOf(srv) {
  return String(srv?.visibility || srv?.effective_scope || srv?.scope || "").trim().toLowerCase();
}

/**
 * Separates enabled GPU servers into:
 * - `project`: truly open to this project (`projects`, registered `project`, or `all`)
 * - `personal`: visible only to owner/admin or explicit user allowlist (`owner`, `users`)
 */
export function splitComputeServersByScope(servers) {
  const project = [];
  const personal = [];
  for (const srv of Array.isArray(servers) ? servers : []) {
    if (!srv || srv.enabled === false) continue;
    const vis = serverScopeOf(srv);
    if (PROJECT_SCOPES.has(vis)) project.push(srv);
    else personal.push(srv);
  }
  return { project, personal };
}

function scopeBadge(srv) {
  const vis = serverScopeOf(srv) || "owner";
  const key = `setupres.compute_scope.${vis}`;
  const label = hasKey(key) ? t(key) : vis;
  const tone = vis === "all" ? "ok" : (vis === "projects" || vis === "project" ? "" : "warn");
  return h("span", { class: `pill ${tone}`.trim() }, label);
}

export function renderAutoComputeCard({
  servers = [],
  mode = "project",
  isOrgAdmin = false,
  onManage = null,
} = {}) {
  if (!servers.length) return null;
  const titleKey = mode === "personal" ? "setupres.personal_compute_title" : "setupres.auto_compute_title";
  const hintKey = mode === "personal" ? "setupres.personal_compute_hint" : "setupres.auto_compute_hint";
  const manageBtn = isOrgAdmin && typeof onManage === "function"
    ? h("button", { class: "ghost-btn sm", type: "button", onclick: onManage }, icon("cpu", "sm"), " ", t("setupres.auto_compute_manage"))
    : null;
  return h("div", {
    class: "setupres-auto-compute",
    "data-setup-auto-compute": mode,
  },
    h("div", { class: "setupres-auto-compute-head" }, h("b", null, t(titleKey)), manageBtn),
    h("div", { class: "physics-hint" }, t(hintKey)),
    h("div", { class: "setupres-auto-compute-chips" },
      ...servers.map((srv) => h("span", { class: "setupres-auto-chip" },
        icon("cpu", "sm"),
        h("b", null, srv.name),
        scopeBadge(srv),
        srv.backend ? h("span", { class: "pill" }, srv.backend) : null,
        ...(srv.tags || []).slice(0, 2).map((tag) => h("span", { class: "pill" }, tag))))));
}
