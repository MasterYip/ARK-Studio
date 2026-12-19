// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Reusable Assistant API List/Summary card, hierarchy strip, autocomplete & probe (T-0727).
// Implements 3-layer hierarchy clarity (Server Global -> Project -> Personal),
// dry-run /models probe helper, and searchable model autocomplete combobox
// across Personal, Project, and Server settings.

import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { projectRequest, tabProjectId } from "./api.js";
import {
  normalizeModelName,
  normalizeModelList,
  buildAutocompleteOptions,
} from "./assistant-models-model.js";

export function probeAssistantModels({ layer = "personal", base_url = "", api_key = "", api_key_env = "", protocol = "auto" } = {}) {
  const body = { protocol: protocol || "auto" };
  if (String(base_url || "").trim()) body.base_url = String(base_url).trim();
  if (String(api_key || "").trim()) body.api_key = String(api_key).trim();
  if (String(api_key_env || "").trim()) body.api_key_env = String(api_key_env).trim();
  if (layer === "global") {
    return projectRequest("", "/api/server/settings/assistant/models", { method: "POST", body });
  }
  return projectRequest(tabProjectId() || "", "/api/assistant/config/models", { method: "POST", body });
}

export function sourceLabelFor(src) {
  if (src === "personal") return t("settings.source_personal");
  if (src === "project") return t("settings.source_project");
  if (src === "global" || src === "file" || src === "env") return t("settings.source_global");
  if (src === "default") return t("settings.source_default");
  return t("settings.source_none");
}

export function makeSourceBadge({ own = false, ownSource = "personal", inheritedSource = "none", customText = "" } = {}) {
  if (customText) return h("span", { class: `inherit-source-tag${own ? " is-own" : ""}` }, customText);
  if (own) return h("span", { class: "inherit-source-tag is-own" }, sourceLabelFor(ownSource));
  if (inheritedSource && inheritedSource !== "none") {
    return h("span", { class: "inherit-source-tag" }, t("settings.inherit_badge", { source: sourceLabelFor(inheritedSource) }));
  }
  return h("span", { class: "inherit-source-tag" }, sourceLabelFor("none"));
}

export function renderHierarchyStrip(activeLayer = "personal") {
  const steps = [
    { id: "global", label: t("settings.api.layer_global") },
    { id: "project", label: t("settings.api.layer_project") },
    { id: "personal", label: t("settings.api.layer_personal") },
  ];
  const nodes = [];
  steps.forEach((step, idx) => {
    if (idx > 0) nodes.push(h("span", { class: "am-hierarchy-sep", "aria-hidden": "true" }, "→"));
    const isCur = step.id === activeLayer;
    nodes.push(h("span", {
      class: `am-hierarchy-step${isCur ? " is-current" : ""}`,
      "data-layer-step": step.id,
    }, step.label));
  });
  return h("div", { class: "am-hierarchy-strip", "aria-label": t("settings.api.hierarchy_label") },
    h("span", { class: "am-hierarchy-caption" }, icon("layers", "sm"), t("settings.api.hierarchy_label")),
    h("div", { class: "am-hierarchy-chain" }, ...nodes));
}

/**
 * Searchable model autocomplete combobox backed by detected models, enabled
 * models, curated provider presets, and manual fallback entry.
 */
export function createModelAutocompleteInput({
  initialValue = "",
  placeholder = "",
  getBaseUrl = () => "",
  getDetected = () => [],
  getEnabled = () => [],
  onSelect = null,
  onInput = null,
  addMode = false,
  dataAttr = "",
} = {}) {
  const inputProps = {
    class: "input am-ac-input",
    type: "text",
    autocomplete: "off",
    spellcheck: "false",
    value: initialValue || "",
    placeholder: placeholder || "",
    role: "combobox",
    "aria-autocomplete": "list",
    "aria-expanded": "false",
  };
  if (dataAttr) inputProps[dataAttr] = "";
  const input = h("input", inputProps);
  const dropdown = h("div", { class: "am-ac-dropdown", role: "listbox", hidden: true });
  const wrap = h("div", { class: "am-ac-wrap" }, input, dropdown);

  let open = false;
  let items = [];
  let activeIdx = -1;

  const close = () => {
    open = false;
    activeIdx = -1;
    dropdown.hidden = true;
    input.setAttribute("aria-expanded", "false");
  };

  const commit = (id) => {
    const clean = normalizeModelName(id);
    if (!clean) return;
    if (addMode) input.value = "";
    else input.value = clean;
    close();
    onSelect?.(clean);
    onInput?.(input.value);
  };

  const sourceTagText = (src) => {
    if (src === "detected") return t("settings.api.ac_detected");
    if (src === "enabled") return t("settings.api.ac_enabled");
    return t("settings.api.ac_preset");
  };

  const paintDropdown = () => {
    const q = input.value.trim();
    const opts = buildAutocompleteOptions({
      detected: getDetected(),
      enabled: getEnabled(),
      baseUrl: getBaseUrl(),
      query: q,
    }).slice(0, 40);
    items = opts.map((o) => ({ ...o, manual: false }));
    const cleanQ = normalizeModelName(q);
    if (cleanQ && !items.some((it) => it.id === cleanQ)) {
      items.push({ id: cleanQ, source: "manual", selected: false, manual: true });
    }
    if (activeIdx >= items.length) activeIdx = items.length ? 0 : -1;
    clear(dropdown);
    if (!items.length) {
      dropdown.append(h("div", { class: "am-ac-empty muted small" }, t("settings.api.ac_empty")));
      return;
    }
    items.forEach((item, idx) => {
      const btn = h("button", {
        type: "button",
        class: `am-ac-option${idx === activeIdx ? " is-active" : ""}${item.selected ? " is-selected" : ""}`,
        role: "option",
        "aria-selected": String(item.selected),
        onmousedown: (e) => {
          e.preventDefault();
          commit(item.id);
        },
      },
      h("span", { class: "am-ac-id mono" }, item.manual ? t("settings.api.ac_use_custom", { model: item.id }) : item.id),
      h("span", { class: `am-ac-badge is-${item.source}` }, item.manual ? t("settings.api.ac_custom") : sourceTagText(item.source)));
      dropdown.append(btn);
    });
  };

  const openList = () => {
    open = true;
    input.setAttribute("aria-expanded", "true");
    paintDropdown();
    dropdown.hidden = false;
  };

  input.addEventListener("focus", openList);
  input.addEventListener("click", openList);
  input.addEventListener("input", () => {
    activeIdx = 0;
    onInput?.(input.value);
    if (!open) openList();
    else paintDropdown();
  });
  input.addEventListener("blur", () => {
    setTimeout(() => { if (open) close(); }, 120);
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (!open) openList();
      if (items.length) {
        activeIdx = (activeIdx + 1) % items.length;
        paintDropdown();
      }
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (!open) openList();
      if (items.length) {
        activeIdx = (activeIdx - 1 + items.length) % items.length;
        paintDropdown();
      }
    } else if (e.key === "Enter") {
      if (open && activeIdx >= 0 && items[activeIdx]) {
        e.preventDefault();
        commit(items[activeIdx].id);
      } else if (addMode && input.value.trim()) {
        e.preventDefault();
        commit(input.value.trim());
      }
    } else if (e.key === "Escape" && open) {
      e.preventDefault();
      e.stopPropagation();
      close();
    }
  });

  return {
    el: wrap,
    input,
    refresh() { if (open) paintDropdown(); },
    close,
  };
}

/**
 * Render the compact Assistant API & Models List/Summary card on Settings pages.
 */
export function renderAssistantSummaryCard({
  layer = "personal",
  configured = false,
  statusLabel = "",
  summaryRows = [], // [{ label, value, mono?, badge }]
  models = [],
  ownModels = [],
  defaultModel = "",
  modelsSourceBadge = null,
  blockedByBaseUrl = false,
  canClearKey = false,
  keyLabel = "",
  footnote = null,
  warningNode = null,
  getBaseUrl = () => "",
  onEdit = null,
  onManageModels = null,
  onTest = null,
  onClearKey = null,
  onSetDefaultModel = null,
  onAddModel = null,
  onRemoveModel = null,
} = {}) {
  const card = h("div", { class: "am-summary-card", "data-assistant-summary": layer });
  card.append(renderHierarchyStrip(layer));

  // Compact endpoint overview rows
  const grid = h("div", { class: "am-summary-grid" });
  for (const row of summaryRows) {
    grid.append(h("div", { class: "am-summary-item" },
      h("div", { class: "am-summary-item-head" },
        h("span", { class: "am-summary-label" }, row.label),
        row.badge || null),
      h("div", { class: `am-summary-value${row.mono ? " mono" : ""}`, title: row.value || "" }, row.value || "—")));
  }
  card.append(grid);

  if (warningNode) card.append(warningNode);

  // Compact enabled models list + inline quick-add toggle
  const ownSet = new Set(normalizeModelList(ownModels));
  const quickAddWrap = h("div", { class: "am-quick-add-row", hidden: true });
  let quickAc = null;
  if (typeof onAddModel === "function") {
    const submitQuick = async (val) => {
      const clean = normalizeModelName(val || quickAc?.input.value || "");
      if (!clean) return;
      await onAddModel(clean);
      quickAddWrap.hidden = true;
    };
    quickAc = createModelAutocompleteInput({
      placeholder: t("settings.api.add_model_placeholder"),
      getBaseUrl,
      getEnabled: () => models,
      addMode: true,
      dataAttr: "data-assistant-quick-model-input",
      onSelect: (id) => { submitQuick(id); },
    });
    const quickBtn = h("button", {
      class: "btn sm primary", type: "button",
      onclick: () => submitQuick(quickAc.input.value),
    }, icon("plus", "sm"), t("settings.api.add_model_btn"));
    quickAddWrap.append(quickAc.el, quickBtn);
  }

  const addToggleBtn = typeof onAddModel === "function"
    ? h("button", {
      class: "btn sm ghost", type: "button", "data-assistant-quick-add-toggle": "",
      onclick: () => {
        quickAddWrap.hidden = !quickAddWrap.hidden;
        if (!quickAddWrap.hidden) quickAc?.input.focus();
      },
    }, icon("plus", "sm"), t("settings.api.add_model_btn"))
    : null;

  const manageBtn = typeof onManageModels === "function"
    ? h("button", {
      class: "btn sm ghost", type: "button", "data-assistant-manage-models": "",
      onclick: () => onManageModels(),
    }, icon("sparkles", "sm"), t("settings.api.detect_manage_models"))
    : null;

  const modelRows = h("div", { class: "am-model-list", "data-assistant-model-list": "" });
  const visibleModels = normalizeModelList(models, defaultModel, { includeDefaultWhenEmpty: Boolean(defaultModel) });
  if (!visibleModels.length) {
    modelRows.append(h("div", { class: "am-model-empty muted small" }, t("settings.api.models_empty")));
  } else {
    for (const m of visibleModels) {
      const isDef = m === defaultModel;
      const isOwn = ownSet.has(m);
      const rowActions = h("div", { class: "am-model-row-actions" });
      if (!isDef && typeof onSetDefaultModel === "function") {
        rowActions.append(h("button", {
          class: "btn xs ghost", type: "button", "data-set-default-model": m,
          onclick: () => onSetDefaultModel(m),
        }, t("settings.api.set_default")));
      }
      if (isOwn && typeof onRemoveModel === "function") {
        rowActions.append(h("button", {
          class: "btn xs ghost danger", type: "button", title: t("action.remove"),
          "aria-label": `${t("action.remove")} ${m}`,
          "data-remove-model": m,
          onclick: () => onRemoveModel(m),
        }, icon("x", "sm")));
      }
      modelRows.append(h("div", { class: `am-model-row${isDef ? " is-default" : ""}`, "data-model-row": m },
        h("div", { class: "am-model-row-main" },
          h("span", { class: "am-model-id mono" }, m),
          isDef ? h("span", { class: "pill ok am-default-pill" }, t("settings.api.default_badge")) : null),
        rowActions));
    }
  }

  const modelsBlock = h("div", { class: "am-models-section" },
    h("div", { class: "am-models-head" },
      h("div", { class: "am-models-title-group" },
        h("span", { class: "am-models-title" }, t("settings.api.models_list_title", { count: visibleModels.length })),
        modelsSourceBadge || null),
      h("div", { class: "am-models-head-actions" }, addToggleBtn, manageBtn)),
    blockedByBaseUrl
      ? h("div", { class: "am-inline-hint muted small" }, icon("info", "sm"), h("span", null, t("settings.api.models_isolated_hint")))
      : null,
    quickAddWrap,
    modelRows);
  card.append(modelsBlock);

  // Action bar
  const actions = h("div", { class: "assistant-api-actions am-summary-actions" });
  if (typeof onEdit === "function") {
    actions.append(h("button", {
      class: "btn sm primary", type: "button", "data-assistant-open-modal": layer,
      onclick: () => onEdit(),
    }, icon("edit", "sm"), t(configured ? "settings.api.edit_config" : "settings.api.configure_cta")));
  }
  if (typeof onTest === "function") {
    const testBtn = h("button", {
      class: "btn sm ghost", type: "button", "data-assistant-test-btn": layer,
      onclick: async () => {
        testBtn.disabled = true;
        try { await onTest(); } finally { testBtn.disabled = false; }
      },
    }, icon("check", "sm"), t("settings.api.test"));
    actions.append(testBtn);
  }
  if (canClearKey && typeof onClearKey === "function") {
    actions.append(h("button", {
      class: "btn sm ghost danger", type: "button", "data-assistant-clear-key": layer,
      onclick: () => onClearKey(),
    }, keyLabel || t("settings.api.clear_key")));
  }
  if (statusLabel) actions.append(h("span", { class: "muted small" }, statusLabel));
  card.append(actions);
  if (footnote) card.append(footnote);
  return card;
}
