// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Server: the ARK health check (GET /api/setup/status) as a
// compact list, Check again, and Copy of the "ARK & dependency config"
// prompt that an external agent runs to fix what is not ready (shown only
// while something is).  The check answers only local mode and
// organization admins and owners; for everyone else the card stays hidden.
// Data and wording: ../setup-health-model.js; prompt: ../starter-prompts.js.
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { arkConfigEntry } from "../starter-prompts.js";
import { orderedRows, healthSummary, offerArkConfig, serverStatus } from "../setup-health-model.js";
import { copyPromptWithToken } from "./agent-tokens.js";
import { entryPromptText } from "./onboarding.js";

const TONE_ICON = { ok: "check", warn: "alert", "": "circle" };

function rowView(row) {
  const label = row.labelKey ? t(row.labelKey) : row.label;
  const hint = row.ok ? "" : row.fixKey ? t(row.fixKey, row.fixVars) : row.fix;
  return h("li", { class: `settings-health-row ${row.tone}`.trim(), "data-health-check": row.id,
    "data-health-ok": row.ok ? "1" : "0", title: row.detail },
  h("span", { class: "settings-health-mark" }, icon(TONE_ICON[row.tone] || "circle", "sm")),
  h("span", { class: "settings-health-text" },
    h("b", null, label),
    h("small", null, row.ok ? t("setup.health.ok") : row.tone === "warn" ? t("setup.health.not_ready") : t("setup.health.optional"))),
  hint ? h("small", { class: "settings-health-hint" }, hint) : null);
}

/** The health card; `ctx` gives the project and person for the prompt token. */
export function setupHealthCard(ctx) {
  const project = ctx.S.project || {};
  const summary = h("span", { class: "start-chip settings-health-summary", "data-health-summary": "" });
  const list = h("ul", { class: "settings-health-list" });
  const readyLine = h("p", { class: "settings-health-ready", "data-health-ready": "" });
  const note = h("p", { class: "muted small settings-health-note" });
  let busy = false;
  let mode = "local";

  const render = (status) => {
    clear(list);
    clear(readyLine);
    const sum = healthSummary(status);
    summary.className = `start-chip settings-health-summary ${sum.ready && !sum.failing ? "ok" : "info"}`;
    summary.textContent = sum.failing ? t("setup.health.failing", { count: sum.failing })
      : sum.ready ? t("setup.health.all_ready") : t("setup.health.not_ready");
    // What is not ready gets a row with its hint; what is ready is one line.
    const rows = orderedRows(status);
    for (const row of rows.filter((r) => !r.ok)) list.appendChild(rowView(row));
    const ready = rows.filter((r) => r.ok);
    if (ready.length) {
      readyLine.append(h("span", { class: "settings-health-ready-head" }, icon("check", "sm"), t("setup.health.ok")),
        ...ready.map((r) => h("span", { class: "settings-health-chip", "data-health-check": r.id, "data-health-ok": "1",
          title: r.detail }, r.labelKey ? t(r.labelKey) : r.label)));
    }
    mode = status?.mode === "server" ? "server" : "local";
    title.textContent = t(mode === "server" ? "setup.health.title_server" : "setup.health.title");
    note.textContent = t(mode === "server" ? "setup.health.where_server" : "setup.health.where_local");
    copyBtn.hidden = !offerArkConfig(status);
    lead.textContent = t(copyBtn.hidden ? "setup.health.lead_ready" : "setup.health.lead");
    card.hidden = false;
  };
  const load = async (refresh = false) => {
    if (busy) return;
    busy = true;
    again.disabled = true;
    try {
      // Only the machine: the Assistant key and the project setup have
      // their own places (Personal › Assistant, Project › Resources).
      render(serverStatus(await api.setupStatus(refresh)));
    } catch {
      card.hidden = true; // not an operator of this ARK, or an older server
    } finally {
      busy = false;
      again.disabled = false;
    }
  };
  const copy = () => copyPromptWithToken(
    (token) => entryPromptText(arkConfigEntry(mode), project, { token, user: ctx.S.session?.user || "local" }),
    { projectId: project.id || "", user: ctx.S.session?.user || "local" });
  const again = h("button", { class: "btn sm ghost", type: "button", "data-health-refresh": "", onclick: () => load(true) },
    icon("refresh", "sm"), t("setup.health.check_again"));

  const title = h("b", null, t("setup.health.title"));
  const lead = h("p", { class: "muted small settings-health-lead" });
  const copyBtn = h("button", { class: "btn sm primary", type: "button", "data-health-copy": "", hidden: true, onclick: copy },
    icon("copy", "sm"), t("setup.health.copy"));
  const card = h("div", { class: "settings-health", "data-setup-health": "", hidden: true },
    h("div", { class: "settings-health-head" },
      icon("activity", "sm"),
      title,
      summary,
      h("span", { class: "settings-health-actions" },
        again,
        copyBtn)),
    lead,
    list,
    readyLine,
    note);
  load(false);
  return card;
}
