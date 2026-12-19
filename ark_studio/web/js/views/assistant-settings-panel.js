// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Personal & Project Assistant API settings panels (T-0727).
// Renders compact List/Summary cards with 3-layer inheritance badges and opens
// floating modals for editing credentials, detecting /models, and managing models.

import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { confirmDialog } from "../components.js";
import {
  personalAssistantFieldState,
  personalAssistantKeyState,
  projectAssistantFieldState,
} from "../assistant-inherit-model.js";
import {
  addModelToList,
  removeModelFromList,
  resolveLayerModelsState,
} from "../assistant-models-model.js";
import {
  makeSourceBadge,
  sourceLabelFor,
  renderAssistantSummaryCard,
} from "../assistant-models-ui.js";
import { openAssistantConfigModal } from "../assistant-models-modal.js";

function effortDisplay(val) {
  return ["low", "medium", "high", "max"].includes(val) ? t(`settings.api.effort_${val}`) : (val || "");
}

function permModeDisplay(v) {
  return ["read_only", "read_write", "full_access"].includes(v) ? t(`settings.api.permission_${v}`) : (v || "");
}

function notifyAssistantSaved() {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent("ark:assistant-config-saved"));
  }
}

/**
 * Personal Assistant API panel (Settings › Personal › My Assistant).
 */
export function createPersonalAssistantPanel({
  ctx,
  getProjectAssistant = () => null,
  getGlobalAssistant = () => null,
  getEffectiveSettings = () => null,
} = {}) {
  const apiStatus = h("span", { class: "settings-status" });
  const bodyHost = h("div", { class: "am-panel-host", "data-personal-assistant-host": "" },
    h("div", { class: "muted small" }, t("action.loading")));
  let apiConfig = null;
  let apiPersonal = null;

  const layerInputs = () => ({
    personal: apiPersonal,
    projectAssistant: getEffectiveSettings()?.project_settings?.assistant || getProjectAssistant() || null,
    globalAssistant: getGlobalAssistant(),
    effectiveAssistant: apiConfig || getEffectiveSettings()?.assistant || null,
  });

  function renderStatus() {
    clear(apiStatus);
    const source = apiConfig?.sources?.api_key || apiConfig?.source || "none";
    apiStatus.append(h("span", { class: `pill ${apiConfig?.configured ? "ok" : "warn"}` },
      h("i", { class: `status-dot ${apiConfig?.configured ? "" : "idle"}`.trim() }),
      t(apiConfig?.configured ? "settings.api.key_configured" : "settings.api.no_key")));
    apiStatus.append(h("span", { class: "pill" },
      `${t("settings.inherited")}: ${t(`settings.source_${["personal", "project", "global"].includes(source) ? source : "none"}`)}`));
  }

  async function savePersonalPatch(patch) {
    const data = await api.saveAssistantConfig(patch);
    apiConfig = data.config;
    apiPersonal = data.personal || null;
    paint();
    notifyAssistantSaved();
    ctx.toast(t("settings.api.saved"), "ok");
    return data;
  }

  async function testPersonalDraft(draft = {}) {
    // Dry-run test with draft or current effective values without mutating saved config.
    const body = {};
    if (draft.base_url) body.base_url = draft.base_url;
    if (draft.model) body.model = draft.model;
    if (draft.reasoning_effort) body.reasoning_effort = draft.reasoning_effort;
    if (draft.api_key) body.api_key = draft.api_key;
    return api.testAssistantConfig(body);
  }

  function openPersonalModal({ focusModels = false } = {}) {
    const layers = layerInputs();
    const baseSt = personalAssistantFieldState("base_url", layers);
    const modelSt = personalAssistantFieldState("model", layers);
    const effortSt = personalAssistantFieldState("reasoning_effort", layers);
    const permSt = personalAssistantFieldState("permission_mode", layers);
    const keySt = personalAssistantKeyState(layers);
    const ownModels = apiPersonal?.values?.models || [];

    const keyPlaceholder = keySt.ownHasKey
      ? t("settings.api.key_personal_saved", { hint: keySt.ownHint || "••••" })
      : (keySt.inheritedHasKey
        ? (keySt.inheritedHint
          ? t("settings.api.key_inherited", { source: sourceLabelFor(keySt.inheritedSource), hint: keySt.inheritedHint })
          : t("settings.api.key_inherited_no_hint", { source: sourceLabelFor(keySt.inheritedSource) }))
        : t("settings.api.paste_key"));

    openAssistantConfigModal({
      layer: "personal",
      title: t("settings.personal_assistant"),
      focusModels,
      notify: (msg, tone) => ctx.toast(msg, tone),
      initial: {
        base_url: baseSt.ownValue,
        model: modelSt.ownValue,
        models: ownModels,
        reasoning_effort: effortSt.ownValue,
        permission_mode: permSt.ownValue,
      },
      placeholders: {
        base_url: t("settings.inherit_from_value", { source: sourceLabelFor(baseSt.inheritedSource), value: baseSt.inheritedValue }),
        model: t("settings.inherit_from_value", { source: sourceLabelFor(modelSt.inheritedSource), value: modelSt.inheritedValue }),
        effortLabel: t("settings.inherit_from_value", { source: sourceLabelFor(effortSt.inheritedSource), value: effortDisplay(effortSt.inheritedValue) }),
        permLabel: t("settings.inherit_from_value", { source: sourceLabelFor(permSt.inheritedSource), value: permModeDisplay(permSt.inheritedValue) }),
        key: keyPlaceholder,
      },
      sources: {
        base_url: baseSt.inheritedSource,
        model: modelSt.inheritedSource,
        effort: effortSt.inheritedSource,
        permission_mode: permSt.inheritedSource,
        key: keySt.inheritedHasKey ? keySt.inheritedSource : "none",
        keyOwn: keySt.ownHasKey,
      },
      inherited: {
        base_url: baseSt.inheritedValue,
        model: modelSt.inheritedValue,
      },
      onTest: (draft) => testPersonalDraft(draft),
      onSave: async (draft) => {
        try {
          const body = {
            base_url: draft.base_url,
            model: draft.model,
            reasoning_effort: draft.reasoning_effort,
            permission_mode: draft.permission_mode,
          };
          if (draft.api_key) body.api_key = draft.api_key;
          if (draft.models_touched) body.models = draft.models;
          await savePersonalPatch(body);
          return true;
        } catch (err) {
          ctx.toast(err.message, "err");
          return false;
        }
      },
    });
  }

  function paint() {
    renderStatus();
    clear(bodyHost);
    const layers = layerInputs();
    const baseSt = personalAssistantFieldState("base_url", layers);
    const modelSt = personalAssistantFieldState("model", layers);
    const effortSt = personalAssistantFieldState("reasoning_effort", layers);
    const permSt = personalAssistantFieldState("permission_mode", layers);
    const keySt = personalAssistantKeyState(layers);

    const effectiveBase = baseSt.ownValue || baseSt.inheritedValue;
    const effectiveModel = modelSt.ownValue || modelSt.inheritedValue;
    const modelsState = resolveLayerModelsState({
      layer: "personal",
      ownModels: apiPersonal?.values?.models || [],
      ownBaseUrl: baseSt.ownValue,
      projectAssistant: layers.projectAssistant,
      globalAssistant: layers.globalAssistant,
      effectiveAssistant: layers.effectiveAssistant,
      defaultModel: effectiveModel,
    });

    const keyValue = keySt.ownHasKey
      ? t("settings.api.saved_key", { hint: keySt.ownHint || "••••" })
      : (keySt.inheritedHasKey
        ? (keySt.inheritedHint
          ? t("settings.api.saved_key", { hint: keySt.inheritedHint })
          : t("settings.api.key_configured"))
        : t("settings.api.no_key"));

    const warningNode = apiConfig?.personal_config_required
      ? h("div", { class: "settings-note" }, icon("alert", "sm"), h("div", null,
        h("b", null, t("common.sentence_lead", { text: t("settings.personal_config_required") })),
        t("settings.personal_config_required_hint")))
      : null;

    const card = renderAssistantSummaryCard({
      layer: "personal",
      configured: Boolean(apiConfig?.configured),
      summaryRows: [
        {
          label: t("settings.api.base_url"),
          value: effectiveBase,
          mono: true,
          badge: makeSourceBadge({ own: !baseSt.inherited, ownSource: "personal", inheritedSource: baseSt.inheritedSource }),
        },
        {
          label: t("settings.api.key"),
          value: keyValue,
          mono: keySt.ownHasKey || Boolean(keySt.inheritedHint),
          badge: makeSourceBadge({ own: keySt.ownHasKey, ownSource: "personal", inheritedSource: keySt.inheritedHasKey ? keySt.inheritedSource : "none" }),
        },
        {
          label: t("settings.api.default_model_label"),
          value: effectiveModel,
          mono: true,
          badge: makeSourceBadge({ own: !modelSt.inherited, ownSource: "personal", inheritedSource: modelSt.inheritedSource }),
        },
        {
          label: t("settings.api.effort"),
          value: effortDisplay(effortSt.ownValue || effortSt.inheritedValue),
          badge: makeSourceBadge({ own: !effortSt.inherited, ownSource: "personal", inheritedSource: effortSt.inheritedSource }),
        },
        {
          label: t("settings.api.permission_mode"),
          value: permModeDisplay(permSt.ownValue || permSt.inheritedValue),
          badge: makeSourceBadge({ own: !permSt.inherited, ownSource: "personal", inheritedSource: permSt.inheritedSource }),
        },
      ],
      models: modelsState.activeModels,
      ownModels: modelsState.ownModels,
      defaultModel: effectiveModel,
      modelsSourceBadge: makeSourceBadge({
        own: modelsState.ownModels.length > 0,
        ownSource: "personal",
        inheritedSource: modelsState.inheritedSource,
      }),
      blockedByBaseUrl: modelsState.blockedByBaseUrl,
      canClearKey: keySt.ownHasKey,
      warningNode,
      getBaseUrl: () => effectiveBase,
      onEdit: () => openPersonalModal({ focusModels: false }),
      onManageModels: () => openPersonalModal({ focusModels: true }),
      onTest: async () => {
        try {
          const data = await testPersonalDraft({});
          ctx.toast(`API OK · ${data.model} · ${data.latency_ms} ms`, "ok"); // i18n-ignore: status line
        } catch (err) {
          ctx.toast(t("settings.api.test_failed", { error: err.message }), "err");
        }
      },
      onClearKey: async () => {
        if (!(await confirmDialog(t("settings.api.confirm_clear"),
          { title: t("settings.api.clear_key"), confirmLabel: t("settings.api.clear_key"), danger: true }))) return;
        try {
          const data = await api.saveAssistantConfig({ clear_key: true });
          apiConfig = data.config;
          apiPersonal = data.personal || null;
          paint();
          notifyAssistantSaved();
          ctx.toast(t("settings.api.key_cleared"), "ok");
        } catch (err) {
          ctx.toast(err.message, "err");
        }
      },
      onSetDefaultModel: async (m) => {
        try {
          await savePersonalPatch({ model: m });
        } catch (err) {
          ctx.toast(err.message, "err");
        }
      },
      onAddModel: async (m) => {
        const seed = modelsState.ownModels.length ? modelsState.ownModels : modelsState.activeModels;
        const res = addModelToList(seed, m);
        if (!res.valid) {
          ctx.toast(t("settings.api.model_invalid"), "err");
          return;
        }
        try {
          await savePersonalPatch({ models: res.list });
        } catch (err) {
          ctx.toast(err.message, "err");
        }
      },
      onRemoveModel: async (m) => {
        const next = removeModelFromList(modelsState.ownModels, m);
        try {
          await savePersonalPatch({ models: next.length ? next : null });
        } catch (err) {
          ctx.toast(err.message, "err");
        }
      },
    });
    bodyHost.append(card);
  }

  async function load() {
    try {
      const data = await api.assistantConfig();
      apiConfig = data.config;
      apiPersonal = data.personal || null;
      paint();
    } catch (err) {
      apiConfig = { configured: false, path: "", has_key: false };
      apiPersonal = null;
      paint();
      apiStatus.append(h("span", { class: "pill warn" }, err.message));
    }
  }

  const el = h("section", { class: "panel settings-panel", "data-personal-assistant-panel": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.personal_assistant")),
      h("div", { class: "panel-head-actions" }, apiStatus)),
    h("p", { class: "settings-lead" }, t("settings.api.generic_hint")),
    bodyHost);

  return {
    el,
    load,
    sync: paint,
    getConfig: () => apiConfig,
  };
}

/**
 * Project Assistant API summary & modal panel (Settings › Project › Agents & AI).
 */
export function createProjectAssistantPanel({
  ctx,
  getProjectAssistant = () => ({}),
  getGlobalAssistant = () => null,
  getEffectiveSettings = () => null,
  getKeyEnvs = () => [],
  onSaveProjectAssistant = null,
} = {}) {
  const host = h("div", { class: "am-panel-host", "data-project-assistant-host": "" });

  const layerInputs = () => ({
    projectAssistant: getEffectiveSettings()?.project_settings?.assistant || getProjectAssistant() || {},
    globalAssistant: getGlobalAssistant(),
    effectiveAssistant: getEffectiveSettings()?.assistant || null,
  });

  function openProjectModal({ focusModels = false } = {}) {
    const layers = layerInputs();
    const cur = getProjectAssistant() || {};
    const baseSt = projectAssistantFieldState("base_url", layers);
    const modelSt = projectAssistantFieldState("model", layers);
    const effortSt = projectAssistantFieldState("reasoning_effort", layers);
    const globalHasKey = Boolean(layers.globalAssistant?.has_key || layers.effectiveAssistant?.sources?.api_key === "global");

    openAssistantConfigModal({
      layer: "project",
      title: t("settings.project_assistant"),
      focusModels,
      notify: (msg, tone) => ctx.toast(msg, tone),
      keyEnvs: getKeyEnvs(),
      initial: {
        base_url: cur.base_url || "",
        model: cur.model || "",
        models: cur.models || [],
        reasoning_effort: cur.reasoning_effort || "",
        api_key_env: cur.api_key_env || "",
      },
      placeholders: {
        base_url: t("settings.inherit_from_value", { source: sourceLabelFor(baseSt.inheritedSource), value: baseSt.inheritedValue }),
        model: t("settings.inherit_from_value", { source: sourceLabelFor(modelSt.inheritedSource), value: modelSt.inheritedValue }),
        effortLabel: t("settings.inherit_from_value", { source: sourceLabelFor(effortSt.inheritedSource), value: effortDisplay(effortSt.inheritedValue) }),
        env: globalHasKey ? t("settings.api.env_inherited") : t("settings.api.env_placeholder"),
      },
      sources: {
        base_url: baseSt.inheritedSource,
        model: modelSt.inheritedSource,
        effort: effortSt.inheritedSource,
        key: globalHasKey ? "global" : "none",
      },
      inherited: {
        base_url: baseSt.inheritedValue,
        model: modelSt.inheritedValue,
      },
      onSave: async (draft) => {
        const patch = {
          base_url: draft.base_url,
          model: draft.model,
          reasoning_effort: draft.reasoning_effort,
          api_key_env: draft.api_key_env,
        };
        if (draft.models_touched) patch.models = draft.models;
        const ok = await onSaveProjectAssistant?.(patch);
        if (ok) notifyAssistantSaved();
        return ok;
      },
    });
  }

  function paint() {
    clear(host);
    const layers = layerInputs();
    const cur = layers.projectAssistant || {};
    const baseSt = projectAssistantFieldState("base_url", layers);
    const modelSt = projectAssistantFieldState("model", layers);
    const effortSt = projectAssistantFieldState("reasoning_effort", layers);
    const globalHasKey = Boolean(layers.globalAssistant?.has_key || layers.effectiveAssistant?.sources?.api_key === "global");
    const effectiveBase = baseSt.ownValue || baseSt.inheritedValue;
    const effectiveModel = modelSt.ownValue || modelSt.inheritedValue;
    const modelsState = resolveLayerModelsState({
      layer: "project",
      ownModels: cur.models || [],
      ownBaseUrl: baseSt.ownValue,
      globalAssistant: layers.globalAssistant,
      effectiveAssistant: layers.effectiveAssistant,
      defaultModel: effectiveModel,
    });

    const credValue = cur.api_key_env
      ? cur.api_key_env
      : (globalHasKey ? t("settings.api.key_configured") : t("settings.api.no_key"));

    const card = renderAssistantSummaryCard({
      layer: "project",
      configured: Boolean(cur.api_key_env || globalHasKey),
      summaryRows: [
        {
          label: t("settings.api.base_url"),
          value: effectiveBase,
          mono: true,
          badge: makeSourceBadge({ own: !baseSt.inherited, ownSource: "project", inheritedSource: baseSt.inheritedSource }),
        },
        {
          label: t("settings.credential"),
          value: credValue,
          mono: Boolean(cur.api_key_env),
          badge: makeSourceBadge({ own: Boolean(cur.api_key_env), ownSource: "project", inheritedSource: globalHasKey ? "global" : "none" }),
        },
        {
          label: t("settings.api.default_model_label"),
          value: effectiveModel,
          mono: true,
          badge: makeSourceBadge({ own: !modelSt.inherited, ownSource: "project", inheritedSource: modelSt.inheritedSource }),
        },
        {
          label: t("settings.api.effort"),
          value: effortDisplay(effortSt.ownValue || effortSt.inheritedValue),
          badge: makeSourceBadge({ own: !effortSt.inherited, ownSource: "project", inheritedSource: effortSt.inheritedSource }),
        },
      ],
      models: modelsState.activeModels,
      ownModels: modelsState.ownModels,
      defaultModel: effectiveModel,
      modelsSourceBadge: makeSourceBadge({
        own: modelsState.ownModels.length > 0,
        ownSource: "project",
        inheritedSource: modelsState.inheritedSource,
      }),
      blockedByBaseUrl: modelsState.blockedByBaseUrl,
      getBaseUrl: () => effectiveBase,
      onEdit: () => openProjectModal({ focusModels: false }),
      onManageModels: () => openProjectModal({ focusModels: true }),
      onSetDefaultModel: async (m) => {
        const ok = await onSaveProjectAssistant?.({ model: m });
        if (ok) notifyAssistantSaved();
      },
      onAddModel: async (m) => {
        const seed = modelsState.ownModels.length ? modelsState.ownModels : modelsState.activeModels;
        const res = addModelToList(seed, m);
        if (!res.valid) {
          ctx.toast(t("settings.api.model_invalid"), "err");
          return;
        }
        const ok = await onSaveProjectAssistant?.({ models: res.list });
        if (ok) notifyAssistantSaved();
      },
      onRemoveModel: async (m) => {
        const next = removeModelFromList(modelsState.ownModels, m);
        const ok = await onSaveProjectAssistant?.({ models: next.length ? next : null });
        if (ok) notifyAssistantSaved();
      },
      footnote: h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("settings.project_assistant_key_note"))),
    });
    host.append(card);
  }

  const el = h("section", { class: "panel settings-panel", "data-project-assistant-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.project_assistant"))),
    host);

  paint();
  return { el, sync: paint };
}
