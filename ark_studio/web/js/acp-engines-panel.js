// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// P0-3: Declarative Generic ACP Engines Registry panel (Settings -> Providers).

import { projectRequest, tabProjectId } from "./api.js";
import { toast } from "./components.js";
import { h } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";

const request = (path, opts) => projectRequest(tabProjectId(), path, opts);

function fieldBox(labelText, inputEl, id) {
  inputEl.id = id;
  return h("div", { class: "field acp-field" },
    h("label", { for: id }, labelText),
    inputEl);
}

/**
 * Renders the Generic ACP Engines settings section, listing built-in & custom
 * ACP stdio CLIs with live PATH availability and an inline registration form.
 */
export function renderACPEnginesSection() {
  const statusEl = h("span", { class: "settings-status" },
    h("span", { class: "provider-count t-tabular" }, t("action.loading")));
  const refreshBtn = h("button", { class: "ghost-btn sm", type: "button" },
    icon("refresh", "sm"), t("action.refresh"));
  const grid = h("div", { class: "acp-engines-grid" });

  const idInput = h("input", { class: "input t-mono", type: "text", placeholder: "my-agent", autocomplete: "off" });
  const labelInput = h("input", { class: "input", type: "text", placeholder: "My ACP Agent", autocomplete: "off" }); // i18n-ignore: example label
  const cmdInput = h("input", { class: "input t-mono", type: "text", placeholder: "my-agent-cli", autocomplete: "off" });
  const argsInput = h("input", { class: "input t-mono", type: "text", placeholder: "--acp", autocomplete: "off" });
  const blockInput = h("input", { class: "input t-mono", type: "text", placeholder: "SECRET_KEY", autocomplete: "off" });
  const addBtn = h("button", { class: "primary-btn acp-submit-btn", type: "submit" },
    icon("plus", "sm"), t("acp_engines.add_btn"));

  function paint(data) {
    const engines = Array.isArray(data?.engines) ? data.engines : [];
    const avail = Number(data?.available_count || 0);
    statusEl.replaceChildren(
      h("span", { class: `provider-count t-tabular ${avail > 0 ? "ready" : "missing"}`.trim() },
        t("acp_engines.summary", { a: avail, n: engines.length })));
    grid.replaceChildren(...engines.map((eng) => {
      const cmdLine = [eng.command, ...(eng.args || [])].filter(Boolean).join(" ");
      const stateClass = eng.available ? "ready" : "missing";
      return h("article", {
        class: `acp-engine-card ${eng.available ? "available" : "missing"}`.trim(),
        dataset: { acpEngine: eng.id, acpAvailable: String(Boolean(eng.available)) },
      },
      h("div", { class: "acp-engine-top" },
        h("div", { class: "acp-engine-title" },
          h("span", { class: `provider-dot ${stateClass}`.trim() }),
          h("b", { class: "acp-engine-name" }, eng.label || eng.id)),
        h("span", { class: `provider-status ${stateClass}`.trim() },
          h("i"), t(eng.available ? "acp_engines.installed" : "acp_engines.missing"))),
      h("div", { class: "acp-engine-cmd" },
        h("code", { class: "acp-engine-id" }, eng.platform_id),
        cmdLine ? h("code", { class: "acp-engine-bin", title: eng.resolved_path || cmdLine }, cmdLine) : null),
      eng.description ? h("p", { class: "acp-engine-desc" }, eng.description) : null,
      !eng.builtin ? h("div", { class: "acp-engine-actions" },
        h("span", { class: "acp-engine-custom-tag" }, t("acp_engines.custom_badge")),
        h("button", {
          class: "btn sm ghost danger",
          type: "button",
          onclick: async () => {
            try {
              await request(`/api/providers/acp-engines/${encodeURIComponent(eng.id)}`, { method: "DELETE" });
              toast(t("acp_engines.deleted", { id: eng.id }), "ok");
              reload();
            } catch (err) {
              toast(err.message, "err");
            }
          },
        }, t("action.delete"))) : null);
    }));
  }

  async function reload() {
    refreshBtn.disabled = true;
    try {
      const data = await request("/api/providers/acp-engines");
      paint(data);
    } catch (err) {
      statusEl.replaceChildren(h("span", { class: "pill err" }, err.message));
    } finally {
      refreshBtn.disabled = false;
    }
  }
  refreshBtn.onclick = () => reload();

  const form = h("form", { class: "acp-engine-form-box", novalidate: true },
    h("div", { class: "acp-engine-form-head" },
      h("span", { class: "acp-engine-form-title" }, t("acp_engines.form_title"))),
    h("div", { class: "acp-engine-form-fields" },
      fieldBox(t("acp_engines.field.id"), idInput, "acp-eng-id"),
      fieldBox(t("acp_engines.field.label"), labelInput, "acp-eng-label"),
      fieldBox(t("acp_engines.field.command"), cmdInput, "acp-eng-cmd"),
      fieldBox(t("acp_engines.field.args"), argsInput, "acp-eng-args"),
      fieldBox(t("acp_engines.field.env_blocklist"), blockInput, "acp-eng-block")),
    h("div", { class: "acp-engine-form-foot" },
      h("span", { class: "acp-engine-form-hint" }, t("acp_engines.form_hint")),
      addBtn));

  form.onsubmit = async (ev) => {
    ev.preventDefault();
    const id = idInput.value.trim();
    const command = cmdInput.value.trim();
    if (!id || !command) {
      toast(t("acp_engines.required_err"), "err");
      return;
    }
    addBtn.disabled = true;
    try {
      await request("/api/providers/acp-engines", {
        method: "POST",
        body: {
          id,
          label: labelInput.value.trim() || id,
          command,
          args: argsInput.value.trim(),
          env_blocklist: blockInput.value.trim(),
        },
      });
      idInput.value = "";
      labelInput.value = "";
      cmdInput.value = "";
      argsInput.value = "";
      blockInput.value = "";
      toast(t("acp_engines.saved", { id }), "ok");
      reload();
    } catch (err) {
      toast(err.message, "err");
    } finally {
      addBtn.disabled = false;
    }
  };

  const section = h("section", { class: "panel settings-panel acp-engines-section", dataset: { acpEnginesSection: "" } },
    h("div", { class: "panel-head" },
      h("h3", null, t("acp_engines.title")),
      h("div", { class: "panel-head-actions" }, statusEl, refreshBtn)),
    h("p", { class: "settings-lead" }, t("acp_engines.subtitle")),
    grid,
    form);

  reload();
  return section;
}
